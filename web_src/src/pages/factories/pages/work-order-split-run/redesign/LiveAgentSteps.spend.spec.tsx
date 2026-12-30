import { act, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { FactoriesFactoryOnboarding } from "@/api-client";
import type { AgentPromptUsageSeries } from "@/lib/agentRunTelemetry";
import { useLiveLogStream } from "@/ui/CanvasPage/RunnerLiveLogDialog/useLiveLogStream";

import { LiveHeaderSpendProvider } from "../liveHeaderSpendContext";
import { LiveOwnerTimeCostRow } from "../LiveOwnerTimeCostRow";
import { useSplitRunLiveCanvas } from "../useSplitRunLiveCanvas";
import { LiveAgentSteps } from "./LiveAgentSteps";
import { idleStream, implementPhase, implementStage, RUNNING_RUNNER } from "./LiveAgentSteps.testHelpers";

vi.mock("../useSplitRunLiveCanvas", () => ({ useSplitRunLiveCanvas: vi.fn() }));
vi.mock("@/ui/CanvasPage/RunnerLiveLogDialog/useLiveLogStream", () => ({ useLiveLogStream: vi.fn() }));

const TOKENS = {
  input_tokens: 1000,
  output_tokens: 0,
  cache_read_input_tokens: 0,
  cache_creation_input_tokens: 0,
  reasoning_tokens: 0,
};
const USAGE: AgentPromptUsageSeries = {
  name: "Prompt",
  telemetry: {
    num_turns: 1,
    usage: { ...TOKENS, total_cost_usd: 0.5 },
    tool_counts: {},
    turns: [{ turn: 1, usage: TOKENS, tools: [] }],
  },
};

function mockRunner(status: "running" | "passed") {
  vi.mocked(useSplitRunLiveCanvas).mockReturnValue({
    enabled: true,
    isError: false,
    isLoading: false,
    canvas: undefined,
    rootEventId: undefined,
    stream: [{ ...RUNNING_RUNNER, status }],
  });
}

function view(onboarding?: FactoriesFactoryOnboarding, showRun = true) {
  return (
    <LiveHeaderSpendProvider onboarding={onboarding}>
      {showRun ? (
        <LiveAgentSteps stage={implementStage()} phase={{ ...implementPhase() }} organizationId="org-1" />
      ) : null}
      <LiveOwnerTimeCostRow
        fixture={{ owner: { id: "o", name: "Alex", initials: "A" }, costUsd: "$2.00", tokensLabel: "3k tokens" }}
      />
    </LiveHeaderSpendProvider>
  );
}

const row = () => screen.getByTestId("popup-owner-time-cost");

describe("LiveAgentSteps spend", () => {
  beforeEach(() => {
    vi.mocked(useLiveLogStream).mockReturnValue(idleStream({ usageSeries: [USAGE] }));
    mockRunner("running");
  });

  it("adds the active run to the recorded spend, and stops when the run ends", async () => {
    const { rerender } = render(view());
    expect(row()).toHaveTextContent("$2.50 · 4k tokens");

    mockRunner("passed");
    await act(async () => rerender(view()));

    expect(row()).toHaveTextContent("$2.00 · 3k tokens");
  });

  it("drops the live spend of a run that is no longer shown", async () => {
    const { rerender } = render(view());
    await act(async () => rerender(view(undefined, false)));

    expect(row()).toHaveTextContent("$2.00 · 3k tokens");
  });

  it("does not add the list price when a subscription pays for model use", () => {
    render(view({ codexSubscription: true, subscriptionProvider: "claude" }));

    expect(row()).toHaveTextContent("$2.00 · 4k tokens · Claude subscription");
  });
});
