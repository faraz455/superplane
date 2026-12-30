import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "bun:test";

import * as apiClient from "@/api-client";

import { ArchivedTasksDialog } from "./ArchivedTasksDialog";

const RESPONSE = { request: new Request("http://localhost/tasks"), response: new Response() };
const TASK: apiClient.FactoriesWorkOrderSummary = { id: "task-1", key: "NEST-7", title: "Remove the old page" };

function renderDialog(canRestore = true) {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ArchivedTasksDialog
        open
        onOpenChange={() => {}}
        organizationId="org-1"
        factoryId="factory-1"
        canRestore={canRestore}
      />
    </QueryClientProvider>,
  );
}

afterEach(() => vi.restoreAllMocks());

describe("ArchivedTasksDialog", () => {
  it("restores an archived task to the Backlog without changing its pull requests", async () => {
    let restored = false;
    const list = vi.spyOn(apiClient, "factoriesListWorkOrders").mockImplementation(async () => ({
      ...RESPONSE,
      data: { orders: restored ? [] : [TASK] },
    }));
    const restore = vi.spyOn(apiClient, "factoriesSendWorkOrderToBacklog").mockImplementation(async () => {
      restored = true;
      return { ...RESPONSE, data: { order: { id: "task-1", state: "STATE_DRAFT" as const } } };
    });
    const user = userEvent.setup();
    renderDialog();

    await user.click(await screen.findByRole("button", { name: "Restore Remove the old page" }));

    await waitFor(() => expect(screen.getByText("No archived tasks.")).toBeInTheDocument());
    expect(list.mock.calls[0]?.[0].query).toMatchObject({ results: ["RESULT_ARCHIVED"], includeArchived: true });
    expect(restore.mock.calls[0]?.[0]).toMatchObject({
      path: { factoryId: "factory-1", orderId: "task-1" },
      body: { closePullRequests: false, clearArtifacts: false },
    });
  });

  it("lists archived tasks without Restore for a person who cannot change tasks", async () => {
    vi.spyOn(apiClient, "factoriesListWorkOrders").mockResolvedValue({ ...RESPONSE, data: { orders: [TASK] } });
    renderDialog(false);

    expect(await screen.findByText("Remove the old page")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Restore/ })).not.toBeInTheDocument();
  });

  it("offers another attempt when the list does not load", async () => {
    vi.spyOn(apiClient, "factoriesListWorkOrders").mockRejectedValue(new Error("offline"));
    renderDialog();

    expect(await screen.findByRole("button", { name: "Try again" })).toBeInTheDocument();
  });
});
