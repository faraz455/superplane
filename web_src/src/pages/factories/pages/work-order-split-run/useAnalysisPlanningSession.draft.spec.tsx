import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

import { findPlanningSessionByWorkOrder, sendPlanningSessionMessage } from "../planningSessionClient";
import { useAnalysisPlanningSession } from "./useAnalysisPlanningSession";

vi.mock("../planningSessionClient", () => ({
  findPlanningSessionByWorkOrder: vi.fn(),
  sendPlanningSessionMessage: vi.fn(),
  answerPlanningSessionSurvey: vi.fn(),
}));

function wrapper({ children }: { children: ReactNode }) {
  return (
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      {children}
    </QueryClientProvider>
  );
}

describe("useAnalysisPlanningSession draft", () => {
  beforeEach(() => {
    window.sessionStorage.clear();
  });

  it("keeps an unsent chat message after the popup closes, until it is sent", async () => {
    vi.mocked(findPlanningSessionByWorkOrder).mockResolvedValue({ id: "session-1", state: "running" });
    const open = (workOrderId: string) =>
      renderHook(
        () =>
          useAnalysisPlanningSession({
            organizationId: "org-1",
            factoryId: "factory-1",
            workOrderId,
            enabled: true,
            canUpdate: true,
          }),
        { wrapper },
      );
    const first = open("order-chat");
    act(() => first.result.current.onComposerChange("Also check the retry path"));
    first.unmount();

    expect(open("order-other").result.current.composer).toBe("");
    const second = open("order-chat");
    expect(second.result.current.composer).toBe("Also check the retry path");
    await waitFor(() => expect(second.result.current.canSend).toBe(true));
    vi.mocked(sendPlanningSessionMessage).mockResolvedValue({ id: "session-1", state: "running" });
    await act(async () => {
      await second.result.current.onSend();
    });
    second.unmount();

    expect(open("order-chat").result.current.composer).toBe("");
  });
});
