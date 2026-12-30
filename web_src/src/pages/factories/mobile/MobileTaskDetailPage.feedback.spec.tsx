import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router";
import { beforeAll, beforeEach, describe, expect, it, vi } from "bun:test";

import type { FactoriesFactoryPullRequest, FactoriesWorkOrder, FactoriesWorkOrderArtifact } from "@/api-client";
import { ThemeProvider } from "@/contexts/ThemeProvider";
import { TooltipProvider } from "@/ui/tooltip";

import {
  PRIMARY_FACTORY_ID,
  PRIMARY_FACTORY_KEY,
  PRIMARY_FACTORY_ROUTE_SEGMENT,
  REFUND_FACTORY,
  REFUND_LINE_PLAN_ID,
  DRAFT_WORK_ORDER,
  OPEN_WORK_ORDER,
  RUNNING_WORK_ORDER,
} from "../__fixtures__/factoryPageResponses";
import { PR_DISCUSSION_HANDLER } from "../__fixtures__/columnAutomationsFixture";
import { FactoriesLayoutContext } from "../layout/factoriesLayoutContext";
import { MOBILE_TASK_COPY } from "./mobileCopy";
import { MobileTaskDetailPage } from "./MobileTaskDetailPage";

const useWorkOrder = vi.fn((): { data: FactoriesWorkOrder | undefined; isLoading: boolean; isError: boolean } => ({
  data: undefined,
  isLoading: true,
  isError: false,
}));

const { artifacts, closeTask, findPlanningSession, liveCanvas } = vi.hoisted(() => ({
  artifacts: { current: [] as FactoriesWorkOrderArtifact[] },
  closeTask: vi.fn(),
  findPlanningSession: vi.fn(),
  liveCanvas: { current: undefined as unknown },
}));

vi.mock("../pages/planningSessionClient", () => ({
  findPlanningSessionByWorkOrder: (...args: unknown[]) => findPlanningSession(...args),
  sendPlanningSessionMessage: vi.fn(),
  answerPlanningSessionSurvey: vi.fn(),
}));

vi.mock("../pages/usePlanningSessionLiveRun", () => ({
  usePlanningSessionLiveRun: (_organizationId: string, view: unknown) => ({ view, run: undefined }),
}));

vi.mock("../pages/work-order-split-run/useSplitRunLiveCanvas", () => ({
  useSplitRunLiveCanvas: () =>
    liveCanvas.current ?? { enabled: false, isError: false, isLoading: false, canvas: undefined, stream: [] },
}));

vi.mock("@/hooks/useFactoryData", () => ({
  useWorkOrder: () => useWorkOrder(),
  useWorkOrderArtifacts: () => ({ data: artifacts.current }),
  useFactoryAutomations: () => ({ data: [] }),
  useWorkOrderEvents: () => ({ data: { pages: [] } }),
  useCloseWorkOrder: () => ({ mutateAsync: closeTask, isPending: false }),
  useDispatchWorkOrder: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useUpdateWorkOrderStatus: () => ({ mutateAsync: vi.fn(), isPending: false }),
}));

vi.mock("@/hooks/useFactoryPRFeedbackData", () => ({
  useFactoryPRFeedbackHandlers: () => ({ data: [PR_DISCUSSION_HANDLER] }),
}));

vi.mock("@/hooks/useWorkOrderCardActions", () => ({
  useWorkOrderCardActions: () => ({
    dispatchingOrderIds: new Set<string>(),
    isAssigneesSaving: false,
    onDispatch: vi.fn(),
    onAssigneesSave: vi.fn(),
  }),
}));

vi.mock("@/contexts/usePermissions", () => ({
  usePermissions: () => ({ canAct: () => true, currentUserId: "user-1", isLoading: false }),
}));

vi.mock("@/hooks/useFactoryLineRunnerModels", () => ({
  useFactoryLineRunnerModels: () => ({ data: { models: [] }, isLoading: false }),
}));

vi.mock("@/hooks/useOrganizationData", () => ({
  useOrganizationUsers: () => ({ data: [], isLoading: false }),
}));

vi.mock("@/hooks/useFactoryIntakeData", () => ({
  useFactoryIntakes: () => ({ data: [] }),
}));

beforeAll(() => {
  Element.prototype.scrollIntoView ??= () => {};
});

function renderTask(entry: string) {
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ThemeProvider>
        <TooltipProvider>
          <MemoryRouter initialEntries={[entry]}>
            <FactoriesLayoutContext.Provider
              value={{
                organizationId: "org-1",
                factoryId: PRIMARY_FACTORY_ID,
                factoryKey: PRIMARY_FACTORY_KEY,
                routeSegment: PRIMARY_FACTORY_ROUTE_SEGMENT,
                factory: REFUND_FACTORY,
                factories: [REFUND_FACTORY],
                openCreateWorkOrder: vi.fn(),
              }}
            >
              <Routes>
                <Route path="/org-1/workspaces/:factoryKey/task/:orderNumber" element={<MobileTaskDetailPage />} />
              </Routes>
            </FactoriesLayoutContext.Provider>
          </MemoryRouter>
        </TooltipProvider>
      </ThemeProvider>
    </QueryClientProvider>,
  );
}

function renderRunningTask() {
  useWorkOrder.mockReturnValue({ data: RUNNING_WORK_ORDER, isLoading: false, isError: false });
  renderTask(
    `/org-1/workspaces/${PRIMARY_FACTORY_ROUTE_SEGMENT}/task/${RUNNING_WORK_ORDER.number}?lineId=${REFUND_LINE_PLAN_ID}`,
  );
}

describe("MobileTaskDetailPage missing refinement session", () => {
  beforeEach(() => {
    findPlanningSession.mockReset();
    findPlanningSession.mockResolvedValue(null);
    liveCanvas.current = undefined;
  });

  it("keeps the description and explains why replies are not available", async () => {
    useWorkOrder.mockReturnValue({ data: DRAFT_WORK_ORDER, isLoading: false, isError: false });
    renderTask(
      `/org-1/workspaces/${PRIMARY_FACTORY_ROUTE_SEGMENT}/task/${DRAFT_WORK_ORDER.number}?lineId=${REFUND_LINE_PLAN_ID}`,
    );

    expect(await screen.findByText(MOBILE_TASK_COPY.noRefinementSession)).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Description" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Start" })).toBeInTheDocument();
    expect(screen.queryByTestId("split-run-intent-composer")).not.toBeInTheDocument();
  });
});

describe("MobileTaskDetailPage stored phase log", () => {
  beforeEach(() => {
    findPlanningSession.mockReset();
    findPlanningSession.mockResolvedValue(null);
  });

  it.each([
    ["not ready", { enabled: true, isError: false, isLoading: true, stream: [] }],
    ["failed", { enabled: true, isError: true, isLoading: false, stream: [] }],
  ])("keeps the stored summary when the live log is %s", async (_label, canvas) => {
    liveCanvas.current = canvas;
    renderRunningTask();

    const activity = await screen.findByTestId("mobile-task-activity");
    expect(within(activity).getByText("Implementation")).toBeInTheDocument();
    expect(screen.queryByText("Implement From Task Description")).not.toBeInTheDocument();
  });
});

describe("MobileTaskDetailPage archive", () => {
  it("asks before it archives the task and then goes back to the board", async () => {
    findPlanningSession.mockResolvedValue(null);
    liveCanvas.current = undefined;
    closeTask.mockResolvedValue({});
    const user = userEvent.setup();
    renderRunningTask();

    await user.click(screen.getByRole("button", { name: "Archive" }));
    expect(closeTask).not.toHaveBeenCalled();
    await user.click(within(screen.getByTestId("close-task-confirm")).getByRole("button", { name: /Archive/ }));

    await waitFor(() => expect(screen.queryByTestId("mobile-task-page")).not.toBeInTheDocument());
    expect(closeTask.mock.lastCall?.[0]).toMatchObject({ orderId: RUNNING_WORK_ORDER.id });
  });
});

describe("MobileTaskDetailPage pull request decision", () => {
  const pullRequest: FactoriesFactoryPullRequest = {
    id: "pr-6812",
    workOrderId: OPEN_WORK_ORDER.id,
    repository: "superplanehq/superplane",
    number: "6812",
    url: "https://github.com/superplanehq/superplane/pull/6812",
    title: "Reconcile duplicate refunds",
    state: "STATE_OPEN",
  };

  function renderOpenTask(order: Partial<FactoriesWorkOrder>) {
    useWorkOrder.mockReturnValue({ data: { ...OPEN_WORK_ORDER, ...order }, isLoading: false, isError: false });
    renderTask(
      `/org-1/workspaces/${PRIMARY_FACTORY_ROUTE_SEGMENT}/task/${OPEN_WORK_ORDER.number}?lineId=${REFUND_LINE_PLAN_ID}`,
    );
  }

  function verification(score: number): FactoriesWorkOrder["checks"] {
    return [
      { id: "v", key: "verification", name: "Verification", score, maxScore: 3, level: "LEVEL_CRITICAL" },
      { id: "scope", key: "scope", name: "Scope", summary: "The change stays in the ledger.", level: "LEVEL_POSITIVE" },
    ];
  }

  beforeEach(() => {
    findPlanningSession.mockReset();
    findPlanningSession.mockResolvedValue(null);
    liveCanvas.current = undefined;
    artifacts.current = [
      { id: "report", key: "verification", type: "TYPE_MARKDOWN", data: { title: "Verification report", body: "500" } },
    ];
  });

  it("warns about failed requirements and tells how to ask for changes", () => {
    renderOpenTask({ pullRequests: [pullRequest], checks: verification(2) });

    const review = screen.getByTestId("split-run-review");
    expect(review).toHaveTextContent("The pull request needs a careful review");
    expect(review).toHaveTextContent("Verification passed 2 of 3 requirements. Read the report before you merge.");
    expect(within(review).getByRole("button", { name: "Verification report" })).toBeInTheDocument();
    expect(within(review).getByTestId("split-run-change-request-hint")).toHaveTextContent("To ask for changes");
  });

  it("lists the checks", () => {
    renderOpenTask({ pullRequests: [pullRequest], checks: verification(3) });

    expect(screen.queryByTestId("split-run-verification-gap")).not.toBeInTheDocument();
    expect(screen.getByTestId("mobile-task-checks")).toHaveTextContent("The change stays in the ledger.");
  });

  it("says what to do with a draft pull request", () => {
    renderOpenTask({
      pullRequests: [{ ...pullRequest, state: "STATE_DRAFT" }],
      checks: verification(2),
      statusNotes: [],
    });

    const note = screen.getByTestId("mobile-task-draft-note");
    expect(note).toHaveTextContent("The pull request is a draft");
    expect(note).toHaveTextContent("Verification passed 2 of 3 requirements.");
    expect(within(note).getByRole("link", { name: "Open draft #6812" })).toHaveAttribute("href", pullRequest.url);
  });

  it("shows no checks section for a task without checks", () => {
    renderOpenTask({ pullRequests: [pullRequest], checks: [] });

    expect(screen.queryByTestId("mobile-task-checks")).not.toBeInTheDocument();
  });
});
