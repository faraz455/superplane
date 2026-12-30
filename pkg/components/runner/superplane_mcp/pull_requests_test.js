"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const fs = require("node:fs");
const http = require("node:http");
const os = require("node:os");
const path = require("node:path");

const registry = require("./registry");
const { checkPublished, openPullRequest, saveWork } = require("./modules/pull_requests");

function call(name, input, client) {
  return registry.findTool(name).handler(input, client);
}

function gitEnv(root, extra = {}) {
  return {
    PATH: process.env.PATH,
    HOME: root,
    GIT_CONFIG_NOSYSTEM: "1",
    GIT_AUTHOR_NAME: "Agent",
    GIT_AUTHOR_EMAIL: "agent@example.com",
    GIT_COMMITTER_NAME: "Agent",
    GIT_COMMITTER_EMAIL: "agent@example.com",
    SUPERPLANE_TASK_DIR: root,
    ...extra,
  };
}

function run(directory, args, env) {
  return execFileSync("git", args, { cwd: directory, env, encoding: "utf8", stdio: "pipe" }).trim();
}

// workspace creates a bare origin with one commit on main and clones it to
// the given directory under the task root.
function workspace(directory, extra) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "sp-pr-")));
  const env = gitEnv(root, extra);
  const origin = path.join(root, "origins", "acme", `${path.basename(directory)}.git`);
  fs.mkdirSync(origin, { recursive: true });
  run(origin, ["init", "--bare", "--initial-branch=main"], env);
  const seed = path.join(root, "seed");
  run(root, ["clone", origin, seed], env);
  fs.writeFileSync(path.join(seed, "README.md"), "hello\n");
  run(seed, ["add", "-A"], env);
  run(seed, ["commit", "-m", "init"], env);
  run(seed, ["push", "origin", "HEAD:main"], env);
  const checkout = path.join(root, directory);
  fs.mkdirSync(path.dirname(checkout), { recursive: true });
  run(root, ["clone", origin, checkout], env);
  return { root, env, origin, checkout };
}

function recordingClient(env) {
  const requests = [];
  return {
    env,
    requests,
    request: async (method, requestPath, body) => {
      requests.push({ method, path: requestPath, body });
      return { url: "https://github.com/acme/repo/pull/1" };
    },
  };
}

test("open_pull_request commits leftovers, pushes the branch, and opens the pull request", async () => {
  const { env, origin, checkout } = workspace("repo", { BASE: "main" });
  run(checkout, ["checkout", "-b", "feature"], env);
  fs.writeFileSync(path.join(checkout, "change.txt"), "change\n");
  const client = recordingClient(env);

  await call("open_pull_request", { title: " Add change ", body: "Why", draft: true }, client);

  assert.equal(run(origin, ["rev-parse", "feature"], env), run(checkout, ["rev-parse", "HEAD"], env));
  assert.equal(run(checkout, ["status", "--porcelain"], env), "");
  assert.deepEqual(client.requests, [
    {
      method: "POST",
      path: "/api/v1/runner/task/pull-requests",
      body: { repository: "acme/repo", head: "feature", base: "main", title: "Add change", body: "Why", draft: true },
    },
  ]);
});

test("open_pull_request uses the default branch of a context repository", async () => {
  const { env, checkout } = workspace(path.join("context", "acme", "web"), { BASE: "develop" });
  run(checkout, ["checkout", "-b", "feature"], env);
  fs.writeFileSync(path.join(checkout, "change.txt"), "change\n");
  run(checkout, ["add", "-A"], env);
  run(checkout, ["commit", "-m", "change"], env);
  const client = recordingClient(env);

  await call("open_pull_request", { directory: "context/acme/web", title: "Change web" }, client);

  assert.equal(client.requests[0].body.repository, "acme/web");
  assert.equal(client.requests[0].body.base, "main");
  assert.equal(client.requests[0].body.draft, false);
});

for (const [setting, requested, expected] of [
  ["false", true, true],
  ["false", undefined, false],
  ["true", false, true],
  [undefined, true, true],
  [undefined, false, false],
  [undefined, undefined, false],
]) {
  test(`open_pull_request resolves workspace draft ${setting} and requested ${requested}`, async () => {
    const { env, checkout } = workspace("repo", {
      BASE: "main",
      ...(setting === undefined ? {} : { DRAFT_PULL_REQUESTS: setting }),
    });
    run(checkout, ["checkout", "-b", "feature"], env);
    fs.writeFileSync(path.join(checkout, "change.txt"), "change\n");
    const client = recordingClient(env);

    await call("open_pull_request", { title: "Change", draft: requested }, client);

    assert.equal(client.requests[0].body.draft, expected);
  });
}

test("open_pull_request fails before the backend call when nothing changed", async () => {
  const { env, checkout } = workspace("repo", { BASE: "main" });
  const client = recordingClient(env);

  await assert.rejects(call("open_pull_request", { title: "Nothing" }, client), /create a branch first/);
  run(checkout, ["checkout", "-b", "feature"], env);
  await assert.rejects(call("open_pull_request", { title: "Nothing" }, client), /no commits ahead of main/);
  await assert.rejects(call("open_pull_request", { title: "Outside", directory: "/" }, client), /directory must be repo/);
  await assert.rejects(call("open_pull_request", {}, client), /title is required/);
  assert.deepEqual(client.requests, []);
});

// remoteServer serves the push URL of the checkout and tracks open
// connections, so a test can see when git lets go of the remote.
async function remoteServer(t, checkout, env, respond) {
  const sockets = new Set();
  const server = http.createServer(respond);
  server.on("connection", (socket) => {
    sockets.add(socket);
    socket.on("close", () => sockets.delete(socket));
  });
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  t.after(() => {
    server.closeAllConnections();
    server.close();
  });
  run(checkout, ["remote", "set-url", "--push", "origin", `http://127.0.0.1:${server.address().port}/acme/repo.git`], env);
  return sockets;
}

function featureCommit(checkout, env) {
  run(checkout, ["checkout", "-b", "feature"], env);
  fs.writeFileSync(path.join(checkout, "change.txt"), "change\n");
}

test("saveWork pushes the branches that have commits and records them", async () => {
  const { root, env, origin, checkout } = workspace("repo", { BASE: "main" });
  const client = recordingClient(env);
  assert.deepEqual(await saveWork(client), { saved: [], failed: [] }, "the base branch is not saved");

  run(checkout, ["checkout", "-b", "feature"], env);
  assert.deepEqual(await saveWork(client), { saved: [], failed: [] }, "a branch without commits is not saved");

  fs.writeFileSync(path.join(checkout, "change.txt"), "change\n");
  run(checkout, ["add", "-A"], env);
  run(checkout, ["commit", "-m", "change"], env);
  fs.writeFileSync(path.join(checkout, "scratch.txt"), "not committed\n");
  const broken = path.join(root, "context", "acme", "web");
  fs.mkdirSync(path.dirname(broken), { recursive: true });
  run(root, ["clone", origin, broken], env);
  run(broken, ["checkout", "-b", "feature-web"], env);
  run(broken, ["commit", "--allow-empty", "-m", "change"], env);
  run(broken, ["remote", "set-url", "--push", "origin", path.join(root, "missing")], env);

  const result = await saveWork(client);

  assert.deepEqual(result.saved, [{ directory: "repo", branch: "feature" }]);
  assert.equal(result.failed.length, 1);
  assert.equal(result.failed[0].directory, "context/acme/web");
  assert.equal(run(origin, ["rev-parse", "feature"], env), run(checkout, ["rev-parse", "HEAD"], env));
  assert.equal(run(checkout, ["status", "--porcelain"], env), "?? scratch.txt", "the save does not commit");
  assert.deepEqual(client.requests, [
    { method: "POST", path: "/api/v1/runner/task/branches", body: { repository: "acme/repo", branch: "feature" } },
  ]);
});

test("a push never changes a branch that another task made", async () => {
  const { root, env, origin, checkout } = workspace("repo", { BASE: "main" });
  const other = path.join(root, "other");
  run(root, ["clone", origin, other], env);
  for (const name of ["feature", "feature-2"]) {
    run(other, ["checkout", "-b", name], env);
    run(other, ["commit", "--allow-empty", "-m", "work of another task"], env);
    run(other, ["push", "origin", name], env);
  }
  const foreign = run(origin, ["rev-parse", "feature"], env);
  featureCommit(checkout, env);
  run(checkout, ["add", "-A"], env);
  run(checkout, ["commit", "-m", "change"], env);
  const client = recordingClient(env);

  assert.deepEqual((await saveWork(client)).saved, [{ directory: "repo", branch: "feature-3" }]);
  assert.equal(run(origin, ["rev-parse", "feature"], env), foreign);
  assert.equal(run(checkout, ["rev-parse", "--abbrev-ref", "HEAD"], env), "feature-3");

  await openPullRequest({ title: "Change" }, client);
  assert.deepEqual(client.requests.map(({ body }) => body.branch || body.head), ["feature-3", "feature-3"], "the later push keeps the name");
});

test("a later attempt continues its saved branch", async () => {
  const { root, env, origin, checkout } = workspace("repo", { BASE: "main" });
  featureCommit(checkout, env);
  await openPullRequest({ title: "Change" }, recordingClient(env));
  fs.rmSync(checkout, { recursive: true });
  run(root, ["clone", "--branch", "feature", origin, checkout], env);
  run(checkout, ["commit", "--allow-empty", "-m", "continue"], env);

  assert.deepEqual((await saveWork(recordingClient(env))).saved, [{ directory: "repo", branch: "feature" }]);
  assert.equal(run(origin, ["rev-parse", "feature"], env), run(checkout, ["rev-parse", "HEAD"], env));
});

test("a push updates the branch of a pull request that the checkout fetched", async () => {
  const { env, origin, checkout } = workspace("repo", { BASE: "main" });
  featureCommit(checkout, env);
  await openPullRequest({ title: "Change" }, recordingClient(env));
  run(checkout, ["checkout", "main"], env);
  run(checkout, ["branch", "-D", "feature"], env);
  run(checkout, ["fetch", "origin", "feature:feature"], env);
  run(checkout, ["checkout", "feature"], env);
  run(checkout, ["commit", "--allow-empty", "-m", "address feedback"], env);
  const client = recordingClient(env);

  await openPullRequest({ title: "Change" }, client);
  assert.equal(client.requests[0].body.head, "feature");
  assert.equal(run(origin, ["rev-parse", "feature"], env), run(checkout, ["rev-parse", "HEAD"], env));
});

test("checkPublished needs a current pull request for every changed repository", async () => {
  const { root, env, origin, checkout } = workspace("repo", { BASE: "main" });
  const web = path.join(root, "context", "acme", "web");
  fs.mkdirSync(path.dirname(web), { recursive: true });
  run(root, ["clone", origin, web], env);
  const empty = path.join(root, "context", "acme", "empty");
  run(root, ["init", "--quiet", empty], env);
  const client = recordingClient(env);
  assert.deepEqual(await checkPublished(client), { published: [] });

  run(checkout, ["checkout", "-b", "feature"], env);
  run(checkout, ["commit", "--allow-empty", "-m", "change"], env);
  run(web, ["checkout", "-b", "feature-web"], env);
  run(web, ["commit", "--allow-empty", "-m", "change"], env);
  await assert.rejects(checkPublished(client), /repo has new commits but no pull request\.\ncontext\/acme\/web has new commits/);

  const refused = Object.assign(new Error("GitHub rejected the pull request: Resource not accessible"), { status: 403 });
  await assert.rejects(
    call("open_pull_request", { title: "Change" }, { env, request: async () => { throw refused; } }),
    /Resource not accessible\. A retry will not help/,
  );
  await call("open_pull_request", { title: "Change web", directory: "context/acme/web" }, client);
  await assert.rejects(checkPublished(client), /^Error: repo: GitHub rejected the pull request: Resource not accessible\. A retry will not help/);

  await call("open_pull_request", { title: "Change" }, client);
  assert.deepEqual(await checkPublished(client), { published: ["repo", "context/acme/web"] });

  run(checkout, ["commit", "--allow-empty", "-m", "late change"], env);
  await assert.rejects(checkPublished(client), /repo has commits that its pull request does not have/);
});

test("open_pull_request fails at once when git has no credential for the remote", async (t) => {
  const { env, checkout } = workspace("repo", { BASE: "main" });
  featureCommit(checkout, env);
  await remoteServer(t, checkout, env, (_request, response) => {
    response.writeHead(401, { "WWW-Authenticate": 'Basic realm="GitHub"' });
    response.end();
  });
  const client = recordingClient(env);

  await assert.rejects(
    call("open_pull_request", { title: "Change" }, client),
    /git push could not authenticate to the remote\..*A retry will not help/,
  );
  assert.deepEqual(client.requests, []);
});

test("open_pull_request pushes again with a new token when the first one expired", async (t) => {
  const { root, env, checkout } = workspace("repo", { BASE: "main", GITHUB_TOKEN: "expired" });
  featureCommit(checkout, env);
  const used = [];
  await remoteServer(t, checkout, env, (request, response) => {
    if (request.headers.authorization) used.push(Buffer.from(request.headers.authorization.slice(6), "base64").toString());
    response.writeHead(401, { "WWW-Authenticate": 'Basic realm="GitHub"' });
    response.end();
  });
  // The helper reads the token from the environment, as gh does.
  run(checkout, ["config", "credential.helper", '!f() { echo username=x; echo "password=$GITHUB_TOKEN"; }; f'], env);
  const requests = [];
  const client = { env, request: async (method, url) => { requests.push(url); return { token: "fresh" }; } };

  await assert.rejects(call("open_pull_request", { title: "Change" }, client), /could not authenticate to the remote/);

  assert.deepEqual([...new Set(used)], ["x:expired", "x:fresh"]);
  assert.deepEqual(requests, ["/api/v1/runner/task/git-token"], "one new token, and no pull request without a push");
  assert.ok(!fs.readFileSync(path.join(root, "pull_requests.json"), "utf8").includes("fresh"));
});

test("open_pull_request stops a push that the remote never answers", async (t) => {
  const { env, checkout } = workspace("repo", { BASE: "main" });
  featureCommit(checkout, env);
  const sockets = await remoteServer(t, checkout, env, () => {});
  const client = recordingClient(env);

  await assert.rejects(
    openPullRequest({ title: "Change" }, client, { local: 30000, fetch: 30000, push: 500 }),
    /git push did not finish in 0.5s and was stopped/,
  );
  await waitFor(() => sockets.size === 0);
  assert.deepEqual(client.requests, []);
});

test("the server stops a running push when the agent closes its input", async (t) => {
  const { env, checkout, root } = workspace("repo", { BASE: "main" });
  featureCommit(checkout, env);
  const sockets = await remoteServer(t, checkout, env, () => {});
  const backend = http.createServer((_request, response) => response.end('{"tools":["open_pull_request"]}'));
  await new Promise((resolve) => backend.listen(0, "127.0.0.1", resolve));
  t.after(() => backend.close());
  const server = spawn(process.execPath, [path.join(__dirname, "server.js")], {
    env: {
      ...env,
      SUPERPLANE_BASE_URL: `http://127.0.0.1:${backend.address().port}`,
      SUPERPLANE_RUNNER_TOKEN: "token",
      SUPERPLANE_TASK_DIR: root,
    },
    stdio: ["pipe", "ignore", "ignore"],
  });
  const exited = new Promise((resolve) => server.on("exit", resolve));
  t.after(() => server.kill("SIGKILL"));

  server.stdin.write(
    `${JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "open_pull_request", arguments: { title: "Change" } } })}\n`,
  );
  await waitFor(() => sockets.size > 0);
  server.stdin.end();

  await exited;
  await waitFor(() => sockets.size === 0);
});

async function waitFor(condition, timeoutMs = 30000) {
  const deadline = Date.now() + timeoutMs;
  while (!condition()) {
    if (Date.now() > deadline) throw new Error("condition was not met in time");
    await new Promise((resolve) => setTimeout(resolve, 20));
  }
}

test("open_pull_request opens a draft when the verification does not support a merge", async () => {
  const { root, env, checkout } = workspace("repo", { BASE: "main" });
  featureCommit(checkout, env);
  for (const [results, draft] of [
    [["passed", "not_verified"], false],
    [["passed", "failed"], true],
    [["not_verified"], true],
  ]) {
    const report = { results: results.map((result) => ({ result })), repositories: {} };
    fs.writeFileSync(path.join(root, "verification.json"), JSON.stringify(report));
    const client = recordingClient(env);

    await call("open_pull_request", { title: "Change" }, client);

    assert.equal(client.requests[0].body.draft, draft, results.join(", "));
  }
});

test("list_pull_requests reads the pull requests of the task", async () => {
  const client = recordingClient({});

  await call("list_pull_requests", {}, client);

  assert.deepEqual(client.requests, [{ method: "GET", path: "/api/v1/runner/task/pull-requests", body: undefined }]);
});
