import { render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { useCanvas, useDescribeRun, useEventExecutions } from "@/hooks/useCanvasData";
import { TooltipProvider } from "@/ui/tooltip";

import { SplitRunReview } from "./SplitRunReview";
import { buildSplitRunFooter, SPLIT_RUN_FAILED_NOTE_TEXT, type SplitRunFooterNote } from "./splitRunFooter";

vi.mock("@/hooks/useCanvasData", () => ({
  useCanvas: vi.fn(),
  useDescribeRun: vi.fn(),
  useEventExecutions: vi.fn(),
}));
vi.mock("@/hooks/useCanvasWebsocket", () => ({ useCanvasRuntimeWebsocket: vi.fn() }));

const ERROR = "The repository has no package.json file.";

function mockQuery<T>(data: unknown): T {
  return { data, isLoading: false, isError: false } as unknown as T;
}

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(useCanvas).mockReturnValue(
    mockQuery({
      spec: { nodes: [{ id: "agent", name: "Run Claude", component: "runnerClaudeCode", type: "TYPE_ACTION" }] },
    }),
  );
  vi.mocked(useDescribeRun).mockReturnValue(
    mockQuery({
      run: {
        id: "run-1",
        result: "RESULT_FAILED",
        rootEvent: { id: "event-1" },
        executions: [
          {
            id: "execution-1",
            nodeId: "agent",
            state: "STATE_FINISHED",
            result: "RESULT_FAILED",
            resultMessage: ERROR,
          },
        ],
      },
    }),
  );
  vi.mocked(useEventExecutions).mockReturnValue(mockQuery({ executions: [] }));
});

function renderFailedReview(note: Partial<SplitRunFooterNote> = {}) {
  render(
    <MemoryRouter>
      <TooltipProvider>
        <SplitRunReview
          footer={buildSplitRunFooter({
            kind: "failed",
            note: {
              key: "step-failed",
              headline: "Implement did not pass",
              text: SPLIT_RUN_FAILED_NOTE_TEXT,
              cta: { label: "View run details" },
              ...note,
            },
            run: { appId: "app-1", runId: "run-1" },
          })}
          organizationId="org-1"
          factoryKey="NEST"
          compact="stacked"
        />
      </TooltipProvider>
    </MemoryRouter>,
  );
}

describe("SplitRunReview failed run", () => {
  it("shows the error of the failed run beside Rerun", () => {
    renderFailedReview();

    const note = screen.getByTestId("split-run-attention-note");
    expect(within(note).getByLabelText("Error in Run Claude")).toHaveTextContent(ERROR);
    expect(within(note).getByRole("button", { name: "Rerun" })).toBeInTheDocument();
  });

  it("does not repeat the error under a credit failure that names its reason", () => {
    renderFailedReview({ text: "No credit.", cta: { label: "Add credits", destination: "billing" } });

    expect(screen.getByTestId("split-run-attention-note")).toBeInTheDocument();
    expect(screen.queryByText(ERROR)).not.toBeInTheDocument();
  });
});
