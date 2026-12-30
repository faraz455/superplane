"use strict";

// Preload in the adapter and task CLI. Keep Git, tool dispatch and the runner
// client real, with no requests to either Cursor or SuperPlane.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { execFileSync } = require("node:child_process");
const Module = require("node:module");
const task = process.env.SUPERPLANE_TASK_DIR;
const published = path.join(task, "published.json");
const tools = JSON.parse(process.env.TEST_TOOLS);
const reportURLs = ["markdown", "checks"].map((name) => `http://127.0.0.1:1/api/v1/runner/task/${name}`);

// The work of each prompt step, by the first words of its prompt.
const steps = {
  "You are implementing a SuperPlane task": ({ cwd }) => {
    execFileSync("git", ["switch", "-c", "feature"], { cwd });
    fs.writeFileSync(path.join(cwd, "proof.txt"), "proof-of-edit");
    execFileSync("git", ["add", "proof.txt"], { cwd });
    execFileSync("git", ["commit", "-qm", "Change"], { cwd });
  },
  "Verify the work of this task": ({ callTool }) => {
    const result = { requirement: "Proof exists", check: "cat proof.txt", result: "passed", evidence: "proof-of-edit" };
    return callTool("report_verification", { results: [result] });
  },
  "The work of this task is complete": ({ callTool }) => callTool("open_pull_request", { title: "Change" }),
};

global.fetch = async (url, { headers, method, body }) => {
  assert.equal(headers.Authorization, "Bearer test-token");
  if (url === "http://127.0.0.1:1/api/v1/runner/tools") return Response.json({ tools });
  if (url === "http://127.0.0.1:1/api/v1/runner/task/pull-requests/access") return Response.json({ allowed: true });
  if (reportURLs.includes(url)) return Response.json({});
  assert.equal(url, "http://127.0.0.1:1/api/v1/runner/task/pull-requests");
  if (method === "POST") {
    fs.writeFileSync(published, body);
    return Response.json(JSON.parse(body));
  }
  assert.equal(method, "GET");
  assert.ok(tools.includes("list_pull_requests"));
  return Response.json({ pull_requests: [JSON.parse(fs.readFileSync(published, "utf8"))] });
};

async function createAgent({ model, local, tools, mcpServers }) {
  const expected = { id: "native", params: [], maxMode: false };
  assert.deepEqual(model, expected);
  return {
    model, agentId: "fixture",
    async send(prompt, options) {
      assert.deepEqual(options.model, expected);
      assert.ok(tools.includes("shell") && tools.includes("mcp") && !local.fs);
      const server = mcpServers.superplane_global;
      const client = require(path.join(task, "superplane_mcp/client")).createClient(server.env);
      const handle = require(server.args[0]).createHandler({ client });
      const callTool = (name, input) =>
        handle({ id: 1, method: "tools/call", params: { name, arguments: input } }, {
          sendError(id, code, message) { assert.fail(message); },
          sendResult(id, result) { assert.ok(!result.isError, result.content[0].text); },
        });
      const step = Object.keys(steps).find((start) => prompt.includes(start));
      assert.ok(step, "The prompt matches no step");
      await steps[step]({ cwd: local.cwd, callTool });
      return { async *stream() {}, wait: async () => ({ status: "finished", model }) };
    },
  };
}

const load = Module._load;
Module._load = function (id, ...args) {
  if (id !== "/opt/cursor-sdk/node_modules/@cursor/sdk") return load.call(this, id, ...args);
  return {
    Cursor: { configure() {}, models: { list: async () => [{ id: "native", variants: [
      { isDefault: true, isMaxMode: true, params: [{ id: "thinking", value: "high" }] },
    ] }] } },
    JsonlLocalAgentStore: class {},
    createAgentPlatform: async () => ({ createAgent, resumeAgent: (_id, options) => createAgent(options) }),
  };
};
