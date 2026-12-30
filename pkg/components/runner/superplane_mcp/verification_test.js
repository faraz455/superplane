"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const { execFileSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

const registry = require("./registry");
const { checkVerification } = require("./modules/verification");

const PASSED = { requirement: "All endpoints work", check: "Sent 47 requests", result: "passed", evidence: "47 of 47 as before" };

function git(directory, ...args) {
  return execFileSync("git", ["-c", "user.name=Agent", "-c", "user.email=agent@example.com", ...args], {
    cwd: directory,
    encoding: "utf8",
    stdio: "pipe",
  }).trim();
}

function commit(directory, content) {
  fs.writeFileSync(path.join(directory, "app.txt"), content);
  git(directory, "add", "-A");
  git(directory, "commit", "-m", content);
  return git(directory, "rev-parse", "HEAD");
}

// workspace has the primary repository and one repository under context/. The
// task directory is separate, as on a runner.
function workspace() {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "sp-verify-")));
  const taskDir = path.join(root, "task");
  fs.mkdirSync(taskDir);
  fs.writeFileSync(path.join(taskDir, "task_cwd"), `${root}\n`);
  const primary = path.join(root, "repo");
  const other = path.join(root, "context", "acme", "api");
  for (const directory of [primary, other]) {
    fs.mkdirSync(directory, { recursive: true });
    git(directory, "init", "--quiet");
    commit(directory, "first");
  }
  return { primary, other, env: { SUPERPLANE_TASK_DIR: taskDir } };
}

function report(results, env) {
  const requests = [];
  const client = { env, request: async (method, url, body) => requests.push({ method, url, body }) };
  return registry.findTool("report_verification").handler({ results }, client).then((result) => ({ result, requests }));
}

test("a repository without commits does not stop the report", async () => {
  const { env, other } = workspace();
  const empty = path.join(path.dirname(other), "empty");
  fs.mkdirSync(empty);
  git(empty, "init", "--quiet");

  const { result } = await report([PASSED], env);

  assert.equal(result.status, "reported");
  assert.equal(checkVerification(env).status, "verified");
});

test("report_verification publishes a report and a check", async () => {
  const { env, primary } = workspace();
  const head = git(primary, "rev-parse", "HEAD");

  const { result, requests } = await report(
    [
      PASSED,
      { requirement: "No slowdown", check: "Load | 40 users", result: "failed", evidence: "2200 instead of\n3900 req/s", reason: "The new driver causes it." },
      { requirement: "Works on Windows", check: "None", result: "not_verified", evidence: "Not run", reason: "The runner has Linux.", attempt: "uname: Linux" },
    ],
    env,
  );

  assert.equal(result.summary, "1 of 3 requirements passed, 1 failed, 1 not verified.");
  const [markdown, checks] = requests;
  assert.equal(markdown.url, "/api/v1/runner/task/markdown");
  assert.equal(markdown.body.key, "verification");
  const rows = markdown.body.body.split("\n").filter((line) => line.startsWith("| ") && !line.includes("---"));
  assert.match(rows[1], /^\| No slowdown \| ❌ Failed \| Load \\\| 40 users \| 2200 instead of<br>3900 req\/s<br>The new driver causes it\. \|$/);
  assert.match(rows[2], /Works on Windows .* Not verified .*<br>Tried: uname: Linux/);
  assert.match(rows[3], /All endpoints work .* Passed/);
  assert.match(markdown.body.body, new RegExp(`- repo: ${head}`));
  assert.match(markdown.body.body, /- context\/acme\/api: [0-9a-f]{40}/);
  assert.deepEqual(checks.body.checks, [
    { key: "verification", name: "Verification", score: 1, max_score: 3, level: "critical", reason: result.summary },
  ]);
});

test("the level shows the worst result", async () => {
  const { env } = workspace();
  const unverified = { ...PASSED, result: "not_verified", reason: "No access.", attempt: "curl: HTTP 403" };

  assert.equal((await report([PASSED], env)).requests[1].body.checks[0].level, "positive");
  assert.equal((await report([PASSED, unverified], env)).requests[1].body.checks[0].level, "caution");
});

test("report_verification rejects an incomplete report before it publishes", async () => {
  const { env, primary } = workspace();
  const cases = [
    [[], /results is required/],
    [Array.from({ length: 61 }, () => PASSED), /at most 60 items/],
    [[{ ...PASSED, result: "skipped" }], /results\[0\]\.result must be passed, failed, or not_verified/],
    [[{ ...PASSED, evidence: " " }], /results\[0\]\.evidence is required/],
    [[PASSED, { ...PASSED, check: "" }], /results\[1\]\.check is required/],
    [[{ ...PASSED, result: "not_verified" }], /results\[0\]\.reason is required/],
    [[{ ...PASSED, result: "not_verified", reason: "No MySQL." }], /results\[0\]\.attempt is required.*run it now/],
  ];
  for (const [results, error] of cases) await assert.rejects(report(results, env), error);

  fs.writeFileSync(path.join(primary, "left.txt"), "left");
  await assert.rejects(report([PASSED], env), /repo has uncommitted changes/);
  assert.throws(() => checkVerification(env), /no verification report/);
});

test("the check passes only for the reported code", async () => {
  const { env, primary, other } = workspace();
  await report([PASSED], env);
  assert.equal(checkVerification(env).summary, "1 of 1 requirements passed.");

  commit(other, "second");
  assert.throws(() => checkVerification(env), /context\/acme\/api changed after the verification report/);
  await report([PASSED], env);
  checkVerification(env);

  fs.writeFileSync(path.join(primary, "app.txt"), "edited");
  assert.throws(() => checkVerification(env), /repo has uncommitted changes/);
});

test("a failed requirement stops the task until it has a reason", async () => {
  const { env } = workspace();
  const failed = { ...PASSED, result: "failed", evidence: "HTTP 500 after a restart" };

  await report([PASSED, failed], env);
  assert.throws(() => checkVerification(env), /All endpoints work: HTTP 500 after a restart[\s\S]*Fix the cause/);

  await report([PASSED, { ...failed, reason: "The fault is in the database image." }], env);
  assert.equal(checkVerification(env).summary, "1 of 2 requirements passed, 1 failed.");
});
