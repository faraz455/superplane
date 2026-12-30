"use strict";

/**
 * The verification report of a task. The agent reports one result for each
 * requirement with report_verification. A later step of the task calls
 * checkVerification and stops the run when a requirement has no result.
 */

const { execFileSync } = require("node:child_process");
const path = require("node:path");

const { repositoryDirectories, workspaceRoot } = require("./pull_requests");
const { readReport, saveReport } = require("./verification_report");

// The report has a fixed key, so a new report replaces the old one and a
// reviewer can find it.
const REPORT_KEY = "verification";
const REPORT_TITLE = "Verification report";

const RESULTS = ["passed", "failed", "not_verified"];
const RESULT_LABELS = { passed: "✅ Passed", failed: "❌ Failed", not_verified: "⚠️ Not verified" };
const MAX_ITEMS = 60;
const MAX_TEXT_LENGTH = 1500;

function requiredText(value, label) {
  const text = optionalText(value, label);
  if (!text) throw new Error(`${label} is required`);
  return text;
}

function optionalText(value, label) {
  const text = String(value == null ? "" : value).trim();
  if (text.length > MAX_TEXT_LENGTH) throw new Error(`${label} must be at most ${MAX_TEXT_LENGTH} characters`);
  return text;
}

function normalizeItem(raw, index) {
  const label = `results[${index}]`;
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) throw new Error(`${label} must be an object`);
  const result = String(raw.result || "").trim().toLowerCase();
  if (!RESULTS.includes(result)) throw new Error(`${label}.result must be passed, failed, or not_verified`);
  const item = {
    requirement: requiredText(raw.requirement, `${label}.requirement`),
    check: requiredText(raw.check, `${label}.check`),
    result,
    evidence: requiredText(raw.evidence, `${label}.evidence`),
    reason: optionalText(raw.reason, `${label}.reason`),
    attempt: optionalText(raw.attempt, `${label}.attempt`),
  };
  if (result === "not_verified" && !item.reason) {
    throw new Error(`${label}.reason is required. Say why the check could not run.`);
  }
  if (result === "not_verified" && !item.attempt) {
    throw new Error(
      `${label}.attempt is required. Give the command that you ran for this check and its error. If you did not try the check, run it now. test-service starts a real mysql, postgres, or redis.`,
    );
  }
  return item;
}

function normalizeResults(input) {
  const raw = input && input.results;
  if (!Array.isArray(raw) || raw.length === 0) throw new Error("results is required");
  if (raw.length > MAX_ITEMS) throw new Error(`results must have at most ${MAX_ITEMS} items`);
  return raw.map(normalizeItem);
}

function git(directory, args) {
  return execFileSync("git", args, { cwd: directory, encoding: "utf8", stdio: ["ignore", "pipe", "ignore"], timeout: 30000 }).trim();
}

function headCommit(directory) {
  try {
    return git(directory, ["rev-parse", "--verify", "--quiet", "HEAD"]);
  } catch (_error) {
    return "";
  }
}

// repositoryStates returns the commit of every workspace repository, so a
// report counts only for the code that it describes. A repository that has no
// commits is not part of the work.
function repositoryStates(env) {
  const root = workspaceRoot(env);
  const states = {};
  for (const name of repositoryDirectories(env)) {
    const directory = path.join(root, name);
    const commit = headCommit(directory);
    if (!commit) continue;
    states[name] = {
      commit,
      dirty: git(directory, ["status", "--porcelain"]) !== "",
    };
  }
  return states;
}

function cell(value) {
  return value.replace(/\\/g, "\\\\").replace(/\|/g, "\\|").replace(/\s*\n\s*/g, "<br>");
}

function count(results, result) {
  return results.filter((item) => item.result === result).length;
}

function headline(results) {
  const parts = [`${count(results, "passed")} of ${results.length} requirements passed`];
  if (count(results, "failed")) parts.push(`${count(results, "failed")} failed`);
  if (count(results, "not_verified")) parts.push(`${count(results, "not_verified")} not verified`);
  return `${parts.join(", ")}.`;
}

// Failed and unverified requirements come first, because they need a person.
function markdown(results, repositories) {
  const order = ["failed", "not_verified", "passed"];
  const sorted = [...results].sort((a, b) => order.indexOf(a.result) - order.indexOf(b.result));
  const rows = sorted.map((item) => {
    const evidence = [item.evidence, item.reason, item.attempt && `Tried: ${item.attempt}`].filter(Boolean).join("\n");
    return `| ${cell(item.requirement)} | ${RESULT_LABELS[item.result]} | ${cell(item.check)} | ${cell(evidence)} |`;
  });
  const commits = Object.entries(repositories).map(([directory, state]) => `- ${directory}: ${state.commit}`);
  return [
    headline(results),
    "",
    "| Requirement | Result | Check | Evidence |",
    "| --- | --- | --- | --- |",
    ...rows,
    ...(commits.length ? ["", "Checked commits:", "", ...commits] : []),
  ].join("\n");
}

function level(results) {
  if (count(results, "failed")) return "critical";
  return count(results, "not_verified") ? "caution" : "positive";
}

async function reportVerification(input, client) {
  const results = normalizeResults(input);
  const repositories = repositoryStates(client.env);
  const dirty = Object.keys(repositories).filter((directory) => repositories[directory].dirty);
  if (dirty.length) {
    throw new Error(`${dirty.join(", ")} has uncommitted changes. Commit or remove them, then report the results of the final code.`);
  }
  const report = { results, repositories };
  await client.request("POST", "/api/v1/runner/task/markdown", {
    body: markdown(results, repositories),
    title: REPORT_TITLE,
    key: REPORT_KEY,
  });
  await client.request("POST", "/api/v1/runner/task/checks", {
    checks: [
      {
        key: REPORT_KEY,
        name: "Verification",
        score: count(results, "passed"),
        max_score: results.length,
        level: level(results),
        reason: headline(results),
      },
    ],
  });
  saveReport(client.env, report);
  return { status: "reported", summary: headline(results) };
}

/**
 * checkVerification fails when the report is missing, when it describes other
 * code, or when a requirement failed without a reason. A failed requirement
 * with a reason passes, so the work is not lost. The task shows the failure.
 */
function checkVerification(env) {
  const report = readReport(env);
  if (!report) {
    throw new Error("The task has no verification report. Run the checks, then call report_verification.");
  }
  const open = report.results.filter((item) => item.result === "failed" && !item.reason);
  if (open.length) {
    throw new Error(
      [
        "These requirements failed:",
        ...open.map((item) => `- ${item.requirement}: ${item.evidence}`),
        "Fix the cause, run the affected checks again, and call report_verification with all results. If this task cannot fix the cause, add a reason that explains why.",
      ].join("\n"),
    );
  }
  for (const [directory, state] of Object.entries(repositoryStates(env))) {
    if (state.dirty) throw new Error(`${directory} has uncommitted changes. Commit or remove them, then verify the final code.`);
    const reported = report.repositories[directory];
    if (!reported || reported.commit !== state.commit) {
      throw new Error(`${directory} changed after the verification report. Run the affected checks again and call report_verification.`);
    }
  }
  return { status: "verified", summary: headline(report.results) };
}

const REPORT_VERIFICATION = {
  definition: {
    name: "report_verification",
    description:
      "Publish the verification report of this task. Call it after the last commit, with one result for each requirement of the task and the spec. A new report replaces the earlier one, so always send all results. Do not report passed for a check that you did not run or that was skipped.",
    inputSchema: {
      type: "object",
      properties: {
        results: {
          type: "array",
          minItems: 1,
          maxItems: MAX_ITEMS,
          items: {
            type: "object",
            properties: {
              requirement: { type: "string", description: "The requirement in the words of the task." },
              check: { type: "string", description: "What you did, for example the command, the request, or the comparison." },
              result: { type: "string", enum: RESULTS },
              evidence: { type: "string", description: "What you saw: numbers, status codes, or the exact error." },
              reason: {
                type: "string",
                description:
                  "Required for not_verified: why the check could not run. For failed: why this task cannot fix the cause.",
              },
              attempt: {
                type: "string",
                description: "Required for not_verified: the command that you ran for this check and its error.",
              },
            },
            required: ["requirement", "check", "result", "evidence"],
            additionalProperties: false,
          },
        },
      },
      required: ["results"],
    },
  },
  handler: reportVerification,
};

module.exports = {
  checkVerification,
  tools: [REPORT_VERIFICATION],
};
