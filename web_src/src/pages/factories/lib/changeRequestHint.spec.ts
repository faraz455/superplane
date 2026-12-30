import { describe, expect, it } from "bun:test";

import type { FactoriesFactoryPrFeedbackHandler } from "@/api-client";

import { changeRequestHint } from "./changeRequestHint";

const PULL_REQUEST = { id: "pr-1", repository: "acme/payments" };

function handler(
  mention: string,
  overrides: FactoriesFactoryPrFeedbackHandler = {},
): FactoriesFactoryPrFeedbackHandler {
  return {
    id: "comments",
    source: "SOURCE_PULL_REQUEST_DISCUSSION",
    healthy: true,
    settings: { subject: { repository: "Acme/payments" }, discussion: { mention } },
    ...overrides,
  };
}

describe("changeRequestHint", () => {
  it("names the mention only when the automation needs it", () => {
    expect(changeRequestHint([handler("@superplaneagent")], [PULL_REQUEST])).toBe(
      "To ask for changes, comment on the pull request and mention @superplaneagent.",
    );
    expect(changeRequestHint([handler("")], [PULL_REQUEST])).toBe("To ask for changes, comment on the pull request.");
  });

  it("stays silent when no automation reads the comments", () => {
    expect(changeRequestHint([], [PULL_REQUEST])).toBeUndefined();
    expect(changeRequestHint([handler("", { healthy: false })], [PULL_REQUEST])).toBeUndefined();
    expect(changeRequestHint([handler("", { source: "SOURCE_PULL_REQUEST_CHECKS" })], [PULL_REQUEST])).toBeUndefined();
  });

  it("stays silent when a pull request is in a repository without the automation", () => {
    const other = { id: "pr-2", repository: "acme/docs" };
    expect(changeRequestHint([handler("")], [other])).toBeUndefined();
    expect(changeRequestHint([handler("")], [PULL_REQUEST, other])).toBeUndefined();
  });
});
