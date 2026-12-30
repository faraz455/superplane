import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "bun:test";

import { BoardMatchNotice, WorkOrdersTrueEmptyState } from "./WorkOrdersEmptyStates";

describe("WorkOrdersTrueEmptyState", () => {
  it("opens the create dialog in place instead of changing the path", async () => {
    const user = userEvent.setup();
    const onCreateWorkOrder = vi.fn();

    render(<WorkOrdersTrueEmptyState onCreateWorkOrder={onCreateWorkOrder} canCreate permissionsLoading={false} />);

    await user.click(screen.getByTestId("work-orders-empty-create"));

    expect(onCreateWorkOrder).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("work-orders-empty-create")).not.toHaveAttribute("href");
  });
});

describe("BoardMatchNotice", () => {
  const page = (hasNextPage: boolean) => ({
    hasNextPage,
    isFetching: false,
    isFetchingNextPage: false,
    isFetchNextPageError: false,
    fetchNextPage: vi.fn(),
  });
  const search = { isSearching: false, isComplete: false, hasNextPage: false, isFetchingNextPage: false };
  const renderNotice = (hasMatch: boolean, state?: Partial<typeof search>) => {
    const fetchNextPage = vi.fn();
    render(
      <BoardMatchNotice
        matches={{
          hasMatch,
          backlog: page(true),
          open: page(false),
          done: page(false),
          search: state ? { ...search, ...state, fetchNextPage } : undefined,
        }}
        onShowAll={vi.fn()}
      />,
    );
    return fetchNextPage;
  };

  it.each([
    { name: "a filter reads only the loaded tasks", state: undefined, text: "loaded tasks" },
    { name: "the server search failed", state: {}, text: "loaded tasks" },
    { name: "the server search runs", state: { isSearching: true }, text: "Searching all tasks" },
    { name: "the server searched all tasks", state: { isComplete: true }, text: "titles and keys of all tasks" },
  ])("says what the empty board covers when $name", ({ state, text }) => {
    renderNotice(false, state);
    expect(screen.getByRole("status")).toHaveTextContent(text);
  });

  it("stays away while the board shows matches", () => {
    renderNotice(true, { isComplete: true });
    expect(screen.queryByTestId("board-no-match-notice")).not.toBeInTheDocument();
  });

  it("loads more matches when the server has more", async () => {
    const user = userEvent.setup();
    const fetchNextPage = renderNotice(true, { hasNextPage: true });
    await user.click(screen.getByRole("button", { name: "Load more tasks" }));
    expect(fetchNextPage).toHaveBeenCalledTimes(1);
  });
});
