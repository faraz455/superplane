import { render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { describe, expect, it } from "bun:test";

import type { FactoriesFactoryPullRequest } from "@/api-client";

import { OPEN_WORK_ORDER } from "../../../__fixtures__/factoryPageResponses";
import { splitRunFixtureForWorkOrder } from "../splitRunMocks";
import { outcomeSummary } from "./automationsViewModel";
import { ConsoleSummaryPanel } from "./ConsoleSummaryPanel";

const DRAFT: FactoriesFactoryPullRequest = {
  id: "pr-7",
  workOrderId: OPEN_WORK_ORDER.id,
  repository: "acme/payments",
  number: "7",
  url: "https://github.com/acme/payments/pull/7",
  title: "Limit the page size",
  state: "STATE_DRAFT",
};

function renderWaitingPanel(pullRequest: FactoriesFactoryPullRequest) {
  const fixture = splitRunFixtureForWorkOrder(OPEN_WORK_ORDER, {
    checks: [{ id: "v", key: "verification", name: "Verification", score: 6, maxScore: 8, level: "LEVEL_CRITICAL" }],
    demoArtifacts: false,
  });
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ConsoleSummaryPanel
        fixture={{ ...fixture, footer: { ...fixture.footer, kind: "waiting", attentionCard: false, note: undefined } }}
        outcome={outcomeSummary(fixture)}
        stages={[]}
        pullRequests={[pullRequest]}
      />
    </QueryClientProvider>,
  );
}

describe("DraftPullRequestNote", () => {
  it("says why a task with a draft waits and what to do next", () => {
    renderWaitingPanel(DRAFT);

    const note = screen.getByTestId("redesign-console-draft-note");
    expect(note).toHaveTextContent("The pull request is a draft");
    expect(note).toHaveTextContent("Verification passed 6 of 8 requirements.");
    expect(screen.getByRole("link", { name: "Open draft #7" })).toHaveAttribute("href", DRAFT.url ?? "");
    expect(screen.queryByTestId("redesign-console-waiting-note")).not.toBeInTheDocument();
  });

  it("keeps the general note without a draft", () => {
    renderWaitingPanel({ ...DRAFT, state: "STATE_CLOSED" });

    expect(screen.getByTestId("redesign-console-waiting-note")).toBeInTheDocument();
  });
});
