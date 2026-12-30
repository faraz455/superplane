"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const { execFileSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

const registry = require("./registry");
const { checkOutcome, clearOutcome } = require("./modules/outcome");
const { main } = require("../task_cli");

const REPORT = { outcome: "no_change", reason: "The page already has the filter.", evidence: "- filter.js:12 has it" };

function workspace() {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "sp-outcome-")));
  const env = { ...process.env, SUPERPLANE_TASK_DIR: root, BASE: "main", SUPERPLANE_BASE_URL: "http://superplane.test", SUPERPLANE_RUNNER_TOKEN: "token" };
  const git = (directory, ...args) =>
    execFileSync("git", ["-c", "user.name=Agent", "-c", "user.email=agent@example.com", ...args], { cwd: directory, stdio: "pipe" });
  const origin = path.join(root, "origin", "acme", "repo.git");
  fs.mkdirSync(origin, { recursive: true });
  git(origin, "init", "--bare", "--initial-branch=main");
  const repo = path.join(root, "repo");
  git(root, "clone", "--quiet", origin, repo);
  git(repo, "checkout", "-B", "main");
  git(repo, "commit", "--allow-empty", "-m", "first");
  git(repo, "push", "--quiet", "origin", "main");
  const requests = [];
  const client = { env, request: async (method, url, body) => { requests.push({ method, url, body }); return {}; } };
  return { env, repo, git, client, requests, report: (input) => registry.findTool("report_outcome").handler(input, client) };
}

test("report_outcome shows the reason on the task and keeps the evidence", async () => {
  const { env, requests, report } = workspace();

  assert.deepEqual(await report(REPORT), { status: "reported", outcome: "no_change" });

  assert.equal(requests[0].url, "/api/v1/runner/task/markdown");
  assert.equal(requests[0].body.key, "outcome");
  assert.match(requests[0].body.body, /^No change is necessary\.\n\nThe page already has the filter\.\n\n## Evidence\n\n- filter\.js:12 has it$/);
  assert.deepEqual(requests[1], { method: "POST", url: "/api/v1/runner/task/outcome", body: { outcome: "no_change", reason: REPORT.reason } });
  assert.equal(checkOutcome(env).outcome, "no_change");
});

test("report_outcome refuses no_change when a repository has new commits", async () => {
  const { repo, git, report, requests } = workspace();
  git(repo, "checkout", "-b", "feature");
  git(repo, "commit", "--allow-empty", "-m", "change");

  await assert.rejects(report(REPORT), /repo has new commits/);
  await assert.rejects(report({ ...REPORT, evidence: " " }), /evidence is required/);
  await assert.rejects(report({ ...REPORT, outcome: "done" }), /no_change or blocked/);
  assert.deepEqual(requests, []);
});

test("a blocked task stops the run and does not go back to the agent", async () => {
  const { env, report } = workspace();
  await report({ ...REPORT, outcome: "blocked", reason: "The registry token is missing." });

  assert.throws(() => checkOutcome(env), /^Error: The task is blocked\. The registry token is missing\.\nA retry will not help/);
});

test("the last step accepts a verified task without a change only after a report", async () => {
  const { env, repo, git, client, requests, report } = workspace();
  const check = async () => {
    let output = "";
    const stream = { write: (chunk) => { output += chunk; } };
    const fetchImpl = async (url, { method }) => {
      requests.push({ method, url: new URL(url).pathname });
      return { ok: true, status: 200, text: async () => "{}" };
    };
    return { code: await main(["task", "work", "check"], env, fetchImpl, stream, stream), output };
  };
  const verify = () => registry.findTool("report_verification").handler(
    { results: [{ requirement: "Filter works", check: "Used it", result: "passed", evidence: "3 notes" }] }, client);

  await verify();
  let result = await check();
  assert.equal(result.code, 1);
  assert.match(result.output, /call report_outcome with no_change/);

  await report(REPORT);
  result = await check();
  assert.deepEqual(result, { code: 0, output: "The task needs no change.\n" });

  git(repo, "checkout", "-b", "feature");
  git(repo, "commit", "--allow-empty", "-m", "change");
  await verify();
  await registry.findTool("open_pull_request").handler({ title: "Change" }, client);
  requests.length = 0;
  result = await check();
  assert.equal(result.code, 0, result.output);
  assert.match(result.output, /pull requests show the verified work: repo/);
  assert.deepEqual(requests, [{ method: "DELETE", url: "/api/v1/runner/task/outcome" }], "the old outcome is not true anymore");
  await clearOutcome(client);
  assert.equal(requests.length, 1);
});
