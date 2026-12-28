#!/usr/bin/env node
"use strict";

/**
 * Save why a step of an agent task failed in the task result.
 *
 *   node step_failure.js record <step> <exit-code> <error-output-file>
 *
 * SuperPlane reads the "failure" field to show the cause on the task.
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

if (require.main === module) {
  const [command, step, exitCode, outputFile] = process.argv.slice(2);
  const resultFile = process.env.SUPERPLANE_RESULT_FILE;
  if (command !== "record" || !resultFile) process.exit(2);
  recordStepFailure(resultFile, step, exitCode, readText(outputFile));
}

module.exports = { failureMessage, recordStepFailure };
