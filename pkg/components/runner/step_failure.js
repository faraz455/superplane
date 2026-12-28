#!/usr/bin/env node
"use strict";

/**
 * Save why a step of an agent task failed in the task result.
 *
 *   node step_failure.js record <step> <exit-code> <error-output-file>
 *
 * SuperPlane reads the "failure" field to show the cause on the task.
 *
 *   node step_failure.js prompt [<script>]
 *
 * Print the prompt that asks the agent to fix the recorded failure. Exit
 * with 3 when the agent cannot fix it.
 */

const fs = require("node:fs");
const path = require("node:path");

const MAX_MESSAGE_CHARS = 2000;

function redact(text) {
  return require(path.join(__dirname, "activity_stream.js")).sanitizeLogText(text);
}

// failureMessage keeps the end of the output, because a command reports its
// error last.
function failureMessage(output) {
  const text = redact(output).trim();
  return text.length > MAX_MESSAGE_CHARS ? `…${text.slice(-MAX_MESSAGE_CHARS)}` : text;
}

function readText(file) {
  try {
    return fs.readFileSync(file, "utf8");
  } catch {
    return "";
  }
}

function readResult(file) {
  try {
    const parsed = JSON.parse(fs.readFileSync(file, "utf8"));
    return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? parsed : {};
  } catch {
    return {};
  }
}

function recordStepFailure(resultFile, step, exitCode, output) {
  const failure = {
    source: "step",
    step: String(step || "").trim(),
    exit_code: Number.parseInt(exitCode, 10) || 1,
    message: failureMessage(output),
  };
  fs.writeFileSync(resultFile, `${JSON.stringify({ ...readResult(resultFile), failure })}\n`);
  return failure;
}

// recoveryPrompt is empty when only a person can fix the failure. The task
// tools say so with this sentence, for example when a token has no access.
function recoveryPrompt(failure, script) {
  if (!failure || /a retry will not help/i.test(failure.message)) return "";
  return [
    `The step "${failure.step}" of this run failed with exit code ${failure.exit_code}.`,
    ...(script ? ["", "The step runs this script:", "", script] : []),
    ...(failure.message ? ["", "The end of its error output:", "", failure.message] : []),
    "",
    "Find the cause and fix it. Follow all the instructions that you already have. Do not change the step or work around its check.",
    "The step runs again after you finish. If you cannot fix the cause, explain why.",
  ].join("\n");
}

function main(argv, env) {
  const [command, ...args] = argv;
  const resultFile = env.SUPERPLANE_RESULT_FILE;
  if (!resultFile) return 2;
  if (command === "record") {
    const [step, exitCode, outputFile] = args;
    recordStepFailure(resultFile, step, exitCode, readText(outputFile));
    return 0;
  }
  if (command === "prompt") {
    const prompt = recoveryPrompt(readResult(resultFile).failure, args[0]);
    if (!prompt) return 3;
    process.stdout.write(`${prompt}\n`);
    return 0;
  }
  return 2;
}

if (require.main === module) {
  process.exitCode = main(process.argv.slice(2), process.env);
}

module.exports = { failureMessage, recordStepFailure };
