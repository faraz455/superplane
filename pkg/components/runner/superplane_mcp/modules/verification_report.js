"use strict";

/**
 * The verification results that report_verification keeps in the task
 * directory for the later steps of the run.
 */

const fs = require("node:fs");
const path = require("node:path");

const { taskDirectory, writeJSONAtomically } = require("./files");

const REPORT_FILE = "verification.json";

function saveReport(env, report) {
  writeJSONAtomically(path.join(taskDirectory(env), REPORT_FILE), report);
}

function readReport(env) {
  try {
    return JSON.parse(fs.readFileSync(path.join(taskDirectory(env), REPORT_FILE), "utf8"));
  } catch (_error) {
    return null;
  }
}

// needsDraft is true when the results do not support a merge: a requirement
// failed, or no requirement passed. A task without a report has no opinion.
function needsDraft(env) {
  const report = readReport(env);
  if (!report) return false;
  const has = (result) => report.results.some((item) => item.result === result);
  return has("failed") || !has("passed");
}

module.exports = { needsDraft, readReport, saveReport };
