"use strict";

/**
 * The outcome of a task that ends without a pull request. An agent that has
 * no honest way to end without a change invents work. report_outcome gives it
 * two: the repository already does what the task asks, or a person must act
 * first.
 */

const fs = require("node:fs");
const path = require("node:path");

const { taskDirectory, writeJSONAtomically } = require("./files");
const { NO_RETRY, changedRepositories } = require("./pull_requests");

const OUTCOME_FILE = "outcome.json";
const OUTCOME_KEY = "outcome";
const OUTCOME_ROUTE = "/api/v1/runner/task/outcome";
const TITLES = { no_change: "No change is necessary", blocked: "The task is blocked" };
const MAX_REASON_LENGTH = 1000;
const MAX_EVIDENCE_LENGTH = 10000;

function requiredText(input, name, limit) {
  const value = String((input && input[name]) || "").trim();
  if (!value) throw new Error(`${name} is required`);
  if (value.length > limit) throw new Error(`${name} must be at most ${limit} characters`);
  return value;
}

function outcomePath(env) {
  return path.join(taskDirectory(env), OUTCOME_FILE);
}

function readOutcome(env) {
  try {
    return JSON.parse(fs.readFileSync(outcomePath(env), "utf8"));
  } catch (_error) {
    return null;
  }
}

async function reportOutcome(input, client) {
  const outcome = String((input && input.outcome) || "").trim();
  if (!TITLES[outcome]) throw new Error("outcome must be no_change or blocked");
  const reason = requiredText(input, "reason", MAX_REASON_LENGTH);
  const evidence = requiredText(input, "evidence", MAX_EVIDENCE_LENGTH);
  if (outcome === "no_change") {
    const changed = await changedRepositories(client.env);
    if (changed.length) {
      throw new Error(`${changed.map(({ name }) => name).join(", ")} has new commits. Remove them, or finish the task with a pull request.`);
    }
  }
  await client.request("POST", "/api/v1/runner/task/markdown", {
    body: `${TITLES[outcome]}.\n\n${reason}\n\n## Evidence\n\n${evidence}`,
    title: "Outcome",
    key: OUTCOME_KEY,
  });
  await client.request("POST", OUTCOME_ROUTE, { outcome, reason });
  writeJSONAtomically(outcomePath(client.env), { outcome, reason });
  return { status: "reported", outcome };
}

/**
 * checkOutcome stops the run when the agent reported that a person must act
 * first. The agent cannot fix that, so the step does not ask it again.
 */
function checkOutcome(env) {
  const reported = readOutcome(env);
  if (reported && reported.outcome === "blocked") {
    throw new Error(`${TITLES.blocked}. ${reported.reason}\n${NO_RETRY}`);
  }
  return reported;
}

// clearOutcome removes a report that is not true anymore, because a later
// step found work and did it.
async function clearOutcome(client) {
  if (!readOutcome(client.env)) return;
  fs.rmSync(outcomePath(client.env), { force: true });
  await client.request("DELETE", OUTCOME_ROUTE);
}

const REPORT_OUTCOME = {
  definition: {
    name: "report_outcome",
    description:
      "Report that this task ends without a change. Use no_change when the repository already does what the task asks. Use blocked only when a person must act first, for example when an access right or a service is missing, or when the task contradicts itself. An unclear or difficult task is not blocked. Do not make an unnecessary change to have a pull request.",
    inputSchema: {
      type: "object",
      properties: {
        outcome: { type: "string", enum: Object.keys(TITLES) },
        reason: {
          type: "string",
          maxLength: MAX_REASON_LENGTH,
          description: "Two or three sentences for the owner of the task: why there is no change, and what to do next.",
        },
        evidence: {
          type: "string",
          maxLength: MAX_EVIDENCE_LENGTH,
          description: "Markdown. What you checked for each requirement and what you saw: files, commands, and results.",
        },
      },
      required: ["outcome", "reason", "evidence"],
      additionalProperties: false,
    },
  },
  handler: reportOutcome,
};

module.exports = {
  checkOutcome,
  clearOutcome,
  tools: [REPORT_OUTCOME],
};
