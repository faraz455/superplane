import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "bun:test";

import type { FactoriesFactoryPullRequest, FactoriesWorkOrderArtifact, FactoriesWorkOrderCheck } from "@/api-client";

import { OPEN_WORK_ORDER } from "../../../__fixtures__/factoryPageResponses";
import { WaitingPullRequestReview } from "../SplitRunPullRequestReviewNote";
import { splitRunFixtureForWorkOrder } from "../splitRunMocks";
import { outcomeSummary } from "./automationsViewModel";
import { ConsoleSummaryPanel } from "./ConsoleSummaryPanel";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

const PULL_REQUEST: FactoriesFactoryPullRequest = {
  id: "pr-482",
  workOrderId: OPEN_WORK_ORDER.id,
  repository: "acme/payments",
  number: "482",
  url: "https://github.com/acme/payments/pull/482",
  title: "Fix duplicate refund on retry",
  state: "STATE_OPEN",
};
const SECOND_PULL_REQUEST = { ...PULL_REQUEST, id: "pr-9", number: "9", url: "https://github.com/acme/web/pull/9" };
const REPORT: FactoriesWorkOrderArtifact = {
  id: "report",
  key: "verification",
  type: "TYPE_MARKDOWN",
  data: { title: "Verification report", body: "HTTP 500 after a restart" },
};

function verification(score: number): FactoriesWorkOrderCheck {
  return { id: "verification", key: "verification", name: "Verification", score, maxScore: 3, level: "LEVEL_CRITICAL" };
}

function renderPanel(score: number, pullRequests = [PULL_REQUEST]) {
  const fixture = splitRunFixtureForWorkOrder(OPEN_WORK_ORDER, {
    checks: [verification(score)],
    demoArtifacts: false,
  });
  const note = {
    headline: "Pull request is ready",
    text: "",
    cta: { label: "Review PR #482", href: PULL_REQUEST.url ?? "" },
  };
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ConsoleSummaryPanel
        fixture={{ ...fixture, footer: { ...fixture.footer, kind: "waiting", attentionCard: true, note } }}
        outcome={outcomeSummary(fixture)}
        stages={[]}
        pullRequests={pullRequests}
        artifacts={[REPORT]}
        panelReview={
          <WaitingPullRequestReview
            note={note}
            tone="waiting"
            actions={[]}
            actionBusy={false}
            compact
            pullRequests={pullRequests}
          />
        }
      />
    </QueryClientProvider>,
  );
}

describe("ConsoleSummaryPanel verification", () => {
  it("warns in the review strip and opens the report", () => {
    renderPanel(2);

    const strip = screen.getByTestId("split-run-attention-note");
    expect(within(strip).getByRole("heading")).toHaveTextContent("The pull request needs a careful review");
    expect(strip).toHaveTextContent("Verification passed 2 of 3 requirements. Read the report before you merge.");

    fireEvent.click(within(strip).getByRole("button", { name: "Verification report" }));
    expect(screen.getByRole("dialog")).toHaveTextContent("HTTP 500 after a restart");
  });

  it("warns when a task has several pull requests", () => {
    renderPanel(0, [PULL_REQUEST, SECOND_PULL_REQUEST]);

    const strip = screen.getByTestId("split-run-attention-note");
    expect(within(strip).getByRole("heading")).toHaveTextContent("2 pull requests need a careful review");
    expect(strip).toHaveTextContent("Verification passed 0 of 3 requirements.");
  });

  it("keeps the ready message when each requirement passed", () => {
    renderPanel(3);

    const strip = screen.getByTestId("split-run-attention-note");
    expect(within(strip).getByRole("heading")).toHaveTextContent("The pull request is ready for review");
    expect(screen.queryByTestId("split-run-verification-gap")).not.toBeInTheDocument();
  });
});
