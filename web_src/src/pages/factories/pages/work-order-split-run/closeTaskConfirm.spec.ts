import { describe, expect, it } from "bun:test";

import type { FactoriesFactoryPullRequest } from "@/api-client";

import { closeTaskConfirmCopy } from "./closeTaskConfirm";

const OPEN: FactoriesFactoryPullRequest = { number: "11", state: "STATE_OPEN" };
const MERGED: FactoriesFactoryPullRequest = { number: "12", state: "STATE_MERGED" };

describe("closeTaskConfirmCopy", () => {
  it("says that an open pull request stays open", () => {
    expect(closeTaskConfirmCopy("approve", [OPEN, MERGED]).description).toContain(
      "Pull request #11 stays open. SuperPlane does not approve or merge it.",
    );
    expect(closeTaskConfirmCopy("reject", [OPEN, { ...OPEN, number: "13" }]).description).toContain(
      "2 pull requests stay open. SuperPlane does not close them.",
    );
  });

  it("says that Archive leaves an open pull request open and where to restore the task", () => {
    const { description } = closeTaskConfirmCopy("archive", [OPEN]);
    expect(description).toContain("Pull request #11 stays open. SuperPlane does not close it.");
    expect(description).toContain("open Archived tasks in the board menu");
  });

  it("does not mention pull requests when none is open", () => {
    expect(closeTaskConfirmCopy("approve", [MERGED]).description).not.toContain("ull request");
    expect(closeTaskConfirmCopy("reject").description).not.toContain("ull request");
  });
});
