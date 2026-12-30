"use strict";

const { spawn } = require("node:child_process");
const fs = require("node:fs");
const path = require("node:path");
const { SuperPlaneError } = require("../errors");
const { writeJSONAtomically } = require("./files");
const { needsDraft } = require("./verification_report");

const LEFTOVER_COMMIT_MESSAGE = "chore: include remaining changes";
const MAX_TITLE_LENGTH = 256;
const NO_RETRY = "A retry will not help. Report this failure to the user.";
const AUTHENTICATION_FAILURE =
  /terminal prompts disabled|could not read (username|password)|authentication failed|permission to .* denied|returned error: 40[13]/i;

// The server's whole tool call must end before the agent stops waiting for
// it, so every git command has its own limit.
const DEFAULT_TIMEOUTS = { local: 30000, fetch: 60000, push: 90000 };

function text(input, name) {
  return String((input && input[name]) || "").trim();
}

// Git must never wait for input. The server shares the agent's terminal
// session, and a credential prompt there stops the whole server process group.
function nonInteractiveEnv(env) {
  const result = { ...env, GIT_TERMINAL_PROMPT: "0", GCM_INTERACTIVE: "never" };
  if (!result.GIT_SSH_COMMAND) result.GIT_SSH_COMMAND = "ssh -o BatchMode=yes";
  return result;
}

// Git commands that are still running. They run outside the process group of
// the server, so stopGitCommands must end them when the server stops.
const running = new Set();

// git runs in its own session, without a controlling terminal. A timeout
// kills the whole process group, so a git-remote-https helper cannot stay
// behind.
function git(directory, args, env, timeoutMs) {
  return new Promise((resolve, reject) => {
    let settled = false;
    const settle = (fn, value) => {
      running.delete(child);
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      fn(value);
    };
    const child = spawn("git", args, {
      cwd: directory,
      env: nonInteractiveEnv(env),
      detached: true,
      stdio: ["ignore", "pipe", "pipe"],
    });
    running.add(child);
    let stdout = "";
    let stderr = "";
    child.stdout.setEncoding("utf8").on("data", (chunk) => (stdout += chunk));
    child.stderr.setEncoding("utf8").on("data", (chunk) => (stderr += chunk));
    const timer = setTimeout(() => {
      killProcessGroup(child);
      settle(reject, new SuperPlaneError("timeout", `git ${args[0]} did not finish in ${timeoutMs / 1000}s and was stopped`));
    }, timeoutMs);
    child.on("error", (error) => settle(reject, new SuperPlaneError("provider_error", `git ${args[0]} failed: ${error.message}`, { cause: error })));
    child.on("close", (status) => settle(resolve, { status, stdout: stdout.trim(), stderr: stderr.trim() }));
  });
}

function killProcessGroup(child) {
  try {
    process.kill(-child.pid, "SIGKILL");
  } catch (_error) {
    child.kill("SIGKILL");
  }
}

// stopGitCommands kills every running git command, for example when the task
// is cancelled and the agent stops the server.
function stopGitCommands() {
  for (const child of running) killProcessGroup(child);
  running.clear();
}

async function gitOutput(directory, args, env, timeoutMs) {
  return checkedOutput(args, await git(directory, args, env, timeoutMs));
}

function checkedOutput(args, result) {
  if (result.status === 0) return result.stdout;
  if (AUTHENTICATION_FAILURE.test(result.stderr)) {
    throw new SuperPlaneError("provider_error",
      `git ${args[0]} could not authenticate to the remote. No usable credential is available to the SuperPlane tool. ${NO_RETRY}`,
    );
  }
  throw new SuperPlaneError("provider_error", `git ${args.join(" ")} failed: ${result.stderr || `exit ${result.status}`}`);
}

// remoteGit tries again with a new token when the Git host refuses the
// sign-in. The token of a run is valid for one hour, and a run can take longer.
async function remoteGit(directory, args, client, timeoutMs) {
  const first = await git(directory, args, client.env, timeoutMs);
  if (first.status !== 0 && AUTHENTICATION_FAILURE.test(first.stderr)) {
    const token = await freshGitToken(client);
    if (token) return gitOutput(directory, args, { ...client.env, ...token }, timeoutMs);
  }
  return checkedOutput(args, first);
}

/**
 * pushBranch pushes the checked out branch and returns its name. Two tasks can
 * choose the same name, and a push must not change the branch of another task.
 * The remote branch belongs to this checkout when the checkout cloned or pushed
 * it, so it has an upstream, or when the work contains its last commit. In
 * other cases, the local branch gets a free name.
 */
async function pushBranch(directory, branch, client, timeouts) {
  const upstream = await git(directory, ["config", "--get", `branch.${branch}.merge`], client.env, timeouts.local);
  const name = upstream.stdout === `refs/heads/${branch}` ? branch : await freeBranchName(directory, branch, client, timeouts);
  if (name !== branch) await gitOutput(directory, ["branch", "-m", branch, name], client.env, timeouts.local);
  await remoteGit(directory, ["push", "-u", "origin", "HEAD"], client, timeouts.push);
  return name;
}

async function freeBranchName(directory, branch, client, timeouts) {
  const ref = `refs/heads/${branch}`;
  const listed = await remoteGit(directory, ["ls-remote", "origin", ref, `${ref}-*`], client, timeouts.local);
  const local = await gitOutput(directory, ["for-each-ref", "--format=x\t%(refname)", `${ref}-*`], client.env, timeouts.local);
  const branches = new Map(`${listed}\n${local}`.split("\n").map((line) => line.split("\t").reverse()));
  const contained = await git(directory, ["merge-base", "--is-ancestor", branches.get(ref) || "HEAD", "HEAD"], client.env, timeouts.local);
  if (contained.status === 0) return branch;
  let name = branch;
  for (let number = 2; branches.has(`refs/heads/${name}`); number++) name = `${branch}-${number}`;
  return name;
}

// freshGitToken is null when SuperPlane has no other token, for example for
// Bitbucket. The push then fails with its first error.
async function freshGitToken(client) {
  if (!client.env.GITHUB_TOKEN) return null;
  try {
    const { token } = await client.request("POST", "/api/v1/runner/task/git-token");
    if (!token) return null;
    return {
      GITHUB_TOKEN: token,
      GH_TOKEN: token,
      ...(client.env.GH_ENTERPRISE_TOKEN ? { GH_ENTERPRISE_TOKEN: token } : {}),
    };
  } catch (_error) {
    return null;
  }
}

// A rejected request does not change on retry. Server errors and timeouts can.
function withRetryAdvice(error) {
  const status = Number(error && error.status);
  if (status >= 400 && status < 500 && status !== 408 && status !== 429) {
    error.message = `${error.message.replace(/\.?$/, ".")} ${NO_RETRY}`;
  }
  return error;
}

// workspaceRoot is the directory that holds repo/ and context/. The checkout
// writes it to task_cwd. Without that file it is the task directory.
function workspaceRoot(env) {
  const taskDir = String(env.SUPERPLANE_TASK_DIR || "").trim();
  if (!taskDir) throw new Error("SUPERPLANE_TASK_DIR is required");
  try {
    const recorded = fs.readFileSync(path.join(taskDir, "task_cwd"), "utf8").trim();
    if (recorded) return fs.realpathSync(recorded);
  } catch (_error) {
    // No task_cwd file. Use the task directory.
  }
  return fs.realpathSync(taskDir);
}

function childDirectories(directory) {
  try {
    return fs
      .readdirSync(directory, { withFileTypes: true })
      .filter((entry) => entry.isDirectory())
      .map((entry) => path.join(directory, entry.name));
  } catch (_error) {
    return [];
  }
}

// repositoryDirectories lists every workspace repository as it is written in
// the directory argument of open_pull_request, for example repo or
// context/acme/web.
function repositoryDirectories(env) {
  const root = workspaceRoot(env);
  return [path.join(root, "repo"), ...childDirectories(path.join(root, "context")).flatMap(childDirectories)]
    .filter((directory) => fs.existsSync(path.join(directory, ".git")))
    .map((directory) => path.relative(root, directory));
}

function repositoryDirectory(input, env) {
  const root = workspaceRoot(env);
  const requested = text(input, "directory") || "repo";
  const absolute = path.isAbsolute(requested) ? path.resolve(requested) : path.resolve(root, requested);
  let resolved;
  try {
    resolved = fs.realpathSync(absolute);
  } catch (_error) {
    throw new Error(`directory not found: ${requested}`);
  }
  const relative = path.relative(root, resolved);
  if (relative.startsWith("..") || path.isAbsolute(relative)) {
    throw new Error("directory must be repo/ or a repository under context/");
  }
  if (!fs.existsSync(path.join(resolved, ".git"))) throw new Error(`${requested} is not a git repository`);
  return { directory: resolved, primary: relative === "repo" };
}

// remoteRepository reads owner/name from the origin URL, for example
// https://github.com/acme/web.git.
async function remoteRepository(directory, env, timeouts) {
  const url = await gitOutput(directory, ["remote", "get-url", "origin"], env, timeouts.local);
  const match = url.replace(/\.git$/, "").match(/[/:]([^/:]+)\/([^/]+)$/);
  if (!match) throw new Error(`cannot read the repository from the origin URL ${url}`);
  return `${match[1]}/${match[2]}`;
}

async function baseBranch(input, directory, primary, env, timeouts) {
  const requested = text(input, "base");
  if (requested) return requested;
  if (primary && String(env.BASE || "").trim()) return String(env.BASE).trim();
  const head = await git(directory, ["symbolic-ref", "-q", "--short", "refs/remotes/origin/HEAD"], env, timeouts.local);
  const base = head.status === 0 ? head.stdout.replace(/^origin\//, "") : "";
  if (!base) throw new Error("cannot read the default branch; pass base");
  return base;
}

async function ensureRemoteBase(directory, base, env, timeouts) {
  const remoteRef = `refs/remotes/origin/${base}`;
  const local = await git(directory, ["rev-parse", "--verify", "--quiet", remoteRef], env, timeouts.local);
  if (local.status === 0) return;
  await gitOutput(directory, ["fetch", "--depth", "1", "origin", `refs/heads/${base}:${remoteRef}`], env, timeouts.fetch);
}

async function commitLeftovers(directory, env, timeouts) {
  await gitOutput(directory, ["add", "-A"], env, timeouts.local);
  if ((await git(directory, ["diff", "--cached", "--quiet"], env, timeouts.local)).status === 0) return;
  await gitOutput(directory, ["commit", "-s", "-m", LEFTOVER_COMMIT_MESSAGE], env, timeouts.local);
}

const RECORDS_FILE = "pull_requests.json";

function recordsPath(env) {
  return path.join(String(env.SUPERPLANE_TASK_DIR || "").trim(), RECORDS_FILE);
}

function readRecords(env) {
  try {
    return JSON.parse(fs.readFileSync(recordsPath(env), "utf8"));
  } catch (_error) {
    return {};
  }
}

// saveRecord keeps the result of the last attempt for each repository. A
// later step of the task checks that every changed repository has a pull
// request.
function saveRecord(env, repository, record) {
  try {
    writeJSONAtomically(recordsPath(env), { ...readRecords(env), [repository]: record });
  } catch (_error) {
    // The agent still gets the result from the tool.
  }
}

/**
 * openPullRequest pushes the current branch of one workspace repository and
 * asks SuperPlane to open or update its pull request on this task.
 */
async function openPullRequest(input, client, timeouts = DEFAULT_TIMEOUTS) {
  const title = text(input, "title");
  if (!title) throw new Error("title is required");
  if (title.length > MAX_TITLE_LENGTH) throw new Error(`title must be at most ${MAX_TITLE_LENGTH} characters`);
  const { directory, primary } = repositoryDirectory(input, client.env);
  const name = path.relative(workspaceRoot(client.env), directory);
  try {
    const pullRequest = await publishPullRequest({ ...input, title }, { directory, primary }, client, timeouts);
    const commit = await gitOutput(directory, ["rev-parse", "HEAD"], client.env, timeouts.local);
    saveRecord(client.env, name, { commit });
    return pullRequest;
  } catch (error) {
    saveRecord(client.env, name, { error: error.message });
    throw error;
  }
}

async function publishPullRequest(input, { directory, primary }, client, timeouts) {
  const env = client.env;
  const branch = await gitOutput(directory, ["rev-parse", "--abbrev-ref", "HEAD"], env, timeouts.local);
  if (!branch || branch === "HEAD") throw new Error("check out a branch first");
  const base = await baseBranch(input, directory, primary, env, timeouts);
  if (branch === base) throw new Error(`create a branch first; do not commit on ${base}`);

  await commitLeftovers(directory, env, timeouts);
  await ensureRemoteBase(directory, base, env, timeouts);
  const ahead = Number(await gitOutput(directory, ["rev-list", "--count", `origin/${base}..HEAD`], env, timeouts.local));
  if (!ahead) throw new Error(`${branch} has no commits ahead of ${base}`);
  const head = await pushBranch(directory, branch, client, timeouts);
  const repository = await remoteRepository(directory, env, timeouts);

  try {
    return await client.request("POST", "/api/v1/runner/task/pull-requests", {
      repository,
      head,
      base,
      title: input.title,
      body: String(input.body || ""),
      draft: input.draft === true || String(env.DRAFT_PULL_REQUESTS || "").trim() === "true" || needsDraft(env),
    });
  } catch (error) {
    throw withRetryAdvice(error);
  }
}

// The save runs the push hooks of the repository, which can run its tests.
const SAVE_TIMEOUTS = { ...DEFAULT_TIMEOUTS, push: 300000 };

/**
 * saveWork pushes the branch of every repository that has new commits, and
 * SuperPlane remembers the branches. When the run stops later, the next
 * attempt continues them. A repository that cannot be saved does not stop the
 * others, because the work can still finish.
 */
async function saveWork(client, timeouts = SAVE_TIMEOUTS) {
  const saved = [];
  const failed = [];
  for (const directory of repositoryDirectories(client.env)) {
    try {
      const branch = await saveBranch(directory, client, timeouts);
      if (branch) saved.push({ directory, branch });
    } catch (error) {
      failed.push({ directory, error: error.message });
    }
  }
  return { saved, failed };
}

// newCommits counts the commits that the remote base branch does not have. A
// repository without commits has none. The branch is empty when none is
// checked out.
async function newCommits(directory, primary, env, timeouts) {
  const head = await git(directory, ["rev-parse", "--verify", "--quiet", "HEAD"], env, timeouts.local);
  if (head.status !== 0) return { branch: "", base: "", commit: "", ahead: 0 };
  const branch = await git(directory, ["symbolic-ref", "-q", "--short", "HEAD"], env, timeouts.local);
  const base = await baseBranch({}, directory, primary, env, timeouts);
  await ensureRemoteBase(directory, base, env, timeouts);
  const ahead = Number(await gitOutput(directory, ["rev-list", "--count", `origin/${base}..HEAD`], env, timeouts.local));
  return { branch: branch.status === 0 ? branch.stdout : "", base, commit: head.stdout, ahead };
}

// changedRepositories lists every repository that has new commits.
async function changedRepositories(env, timeouts = DEFAULT_TIMEOUTS) {
  const changed = [];
  for (const name of repositoryDirectories(env)) {
    const { directory, primary } = repositoryDirectory({ directory: name }, env);
    const { commit, ahead } = await newCommits(directory, primary, env, timeouts);
    if (ahead) changed.push({ name, commit });
  }
  return changed;
}

/**
 * checkPublished fails when a repository has new commits and its pull request
 * is missing, was refused, or shows an older commit.
 */
async function checkPublished(client, timeouts = DEFAULT_TIMEOUTS) {
  const env = client.env;
  const records = readRecords(env);
  const problems = [];
  const published = [];
  for (const { name, commit } of await changedRepositories(env, timeouts)) {
    const record = records[name];
    if (!record) problems.push(`${name} has new commits but no pull request.`);
    else if (record.error) problems.push(`${name}: ${record.error}`);
    else if (record.commit !== commit) problems.push(`${name} has commits that its pull request does not have.`);
    else published.push(name);
  }
  if (problems.length) {
    throw new Error([...problems, "Call open_pull_request for each of these repositories."].join("\n"));
  }
  return { published };
}

async function saveBranch(requested, client, timeouts) {
  const env = client.env;
  const { directory, primary } = repositoryDirectory({ directory: requested }, env);
  const { branch, base, ahead } = await newCommits(directory, primary, env, timeouts);
  if (!ahead || !branch || branch === base) return "";
  const pushed = await pushBranch(directory, branch, client, timeouts);
  const repository = await remoteRepository(directory, env, timeouts);
  await client.request("POST", "/api/v1/runner/task/branches", { repository, branch: pushed });
  return pushed;
}

async function listPullRequests(_input, client) {
  return client.request("GET", "/api/v1/runner/task/pull-requests");
}

const OPEN_PULL_REQUEST = {
  definition: {
    name: "open_pull_request",
    description:
      "Push the current branch of one workspace repository and open its pull request on this task. If the branch already has an open pull request, SuperPlane updates its title and description. Call it once for each repository that you changed. directory is repo for the primary repository or context/<owner>/<name> for another workspace repository. The tool commits uncommitted changes and fails when the branch has no commits ahead of the base branch. Closing keywords are added to the description automatically. Describe only the work. Do not mention SuperPlane or the task in the title or the description.",
    inputSchema: {
      type: "object",
      properties: {
        directory: { type: "string", description: "Optional. repo (the default) or context/<owner>/<name>." },
        title: { type: "string", maxLength: MAX_TITLE_LENGTH, description: "The pull request title." },
        body: { type: "string", description: "Optional. The pull request description in Markdown." },
        base: { type: "string", description: "Optional. The base branch. The default is the task branch for repo and the repository default branch for other repositories." },
        draft: { type: "boolean", description: "Optional. When the draft setting is false or absent, omit this argument or pass false. Pass true only if the task description or approved specification explicitly requests a draft. Do not infer a draft request from incomplete work, failed checks, repository convention, or agent preference. When DRAFT_PULL_REQUESTS is true, create a draft. The tool creates a draft by itself when the verification report has a failed requirement or no passed requirement. Updating an existing pull request does not change its draft state." },
      },
      required: ["title"],
    },
  },
  handler: openPullRequest,
};

const LIST_PULL_REQUESTS = {
  definition: {
    name: "list_pull_requests",
    description: "List the pull requests on this run's task. Use the returned id as pull_request_id when a tool needs a linked pull request.",
    inputSchema: { type: "object", properties: {} },
  },
  handler: listPullRequests,
};

function linkedPullRequestTool(name, route, description, properties = {}, required = []) {
  return {
    definition: {
      name,
      description,
      inputSchema: {
        type: "object",
        additionalProperties: false,
        properties: {
          pull_request_id: { type: "string", description: "Linked pull request ID. Omit if the run already has a pull request or the task has only one GitHub pull request." },
          ...properties,
        },
        required,
      },
    },
    handler: (input, client) => client.request("POST", `/api/v1/runner/task/pull-requests/${route}`, input),
  };
}

const expectedHead = { type: "string", description: "The expected current head commit SHA." };
const githubTools = [
  linkedPullRequestTool("list_pull_request_review_candidates", "review-candidates", "List eligible human reviewers and the current head SHA."),
  linkedPullRequestTool("ensure_pull_request_reviewers", "reviewers", "Request reviews from eligible users who have no pending request or current-head approval.", {
    reviewers: {
      type: "array", minItems: 1, items: {
        type: "object", additionalProperties: false,
        properties: { id: { type: "integer" }, login: { type: "string" } }, required: ["id", "login"],
      },
    },
    expected_head_sha: expectedHead,
  }, ["reviewers"]),
  linkedPullRequestTool("add_pull_request_comment", "comments", "Add one conversation comment. If the result is unclear, check GitHub before you retry.", {
    body: { type: "string", description: "The comment in Markdown." },
  }, ["body"]),
  linkedPullRequestTool("close_pull_request", "close", "Close the linked pull request without merging it."),
  linkedPullRequestTool("merge_pull_request", "merge", "Merge the linked pull request if Factory checks and GitHub rules permit it.", {
    method: { enum: ["merge", "squash", "rebase"] },
    expected_head_sha: expectedHead,
  }, ["method", "expected_head_sha"]),
];

module.exports = {
  NO_RETRY,
  changedRepositories,
  checkPublished,
  tools: [OPEN_PULL_REQUEST, LIST_PULL_REQUESTS, ...githubTools],
  openPullRequest,
  repositoryDirectories,
  saveWork,
  workspaceRoot,
  stop: stopGitCommands,
};
