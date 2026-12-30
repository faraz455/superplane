import { Icon } from "@/components/Icon";
import { PermissionTooltip } from "@/components/PermissionGate";
import { Button } from "@/components/ui/button";
import type { FactoryBoardColumnPage, FactoryBoardWorkOrders } from "@/hooks/useFactoryData";
import { cn } from "@/lib/utils";
import { AlertCircle, ClipboardList, Loader2 } from "lucide-react";

const CARD_CLASSES =
  "flex flex-col items-center justify-center gap-3 rounded-lg border border-dashed border-border bg-card px-6 py-16 text-center";

export function WorkOrdersLoadingState() {
  return (
    <div className={CARD_CLASSES} data-testid="work-orders-loading-state">
      <Loader2 className="size-5 animate-spin text-muted-foreground" aria-hidden />
      <p className="text-[13px] text-muted-foreground">Loading tasks…</p>
    </div>
  );
}

export function WorkOrdersErrorState({ onRetry }: { onRetry: () => void }) {
  return (
    <div className={CARD_CLASSES} data-testid="work-orders-error-state">
      <AlertCircle className="size-5 text-destructive" aria-hidden />
      <div className="space-y-1">
        <p className="text-[13px] font-medium text-foreground">We could not load tasks.</p>
        <p className="text-[12px] text-muted-foreground">Check your network and try again.</p>
      </div>
      <Button type="button" variant="outline" size="sm" onClick={onRetry} data-testid="work-orders-error-retry">
        Retry
      </Button>
    </div>
  );
}

interface WorkOrdersTrueEmptyStateProps {
  onCreateWorkOrder: () => void;
  canCreate: boolean;
  permissionsLoading: boolean;
}

export function WorkOrdersTrueEmptyState({
  onCreateWorkOrder,
  canCreate,
  permissionsLoading,
}: WorkOrdersTrueEmptyStateProps) {
  return (
    <div className={CARD_CLASSES} data-testid="work-orders-empty-state">
      <ClipboardList className="size-6 text-muted-foreground" aria-hidden />
      <div className="space-y-1">
        <p className="text-[14px] font-medium text-foreground">No tasks yet</p>
        <p className="text-[12px] text-muted-foreground">
          Create your first task to plan and dispatch work across factory lines.
        </p>
      </div>
      <PermissionTooltip
        allowed={canCreate || permissionsLoading}
        message="You do not have permission to create tasks."
      >
        <Button type="button" disabled={!canCreate} onClick={onCreateWorkOrder} data-testid="work-orders-empty-create">
          <Icon name="plus" />
          New task
        </Button>
      </PermissionTooltip>
    </div>
  );
}

interface WorkOrdersScopedEmptyStateProps {
  scopeLabel: string;
  onResetScope: () => void;
}

export function WorkOrdersScopedEmptyState({ scopeLabel, onResetScope }: WorkOrdersScopedEmptyStateProps) {
  return (
    <div className={CARD_CLASSES} data-testid="work-orders-scope-empty-state">
      <ClipboardList className="size-5 text-muted-foreground" aria-hidden />
      <div className="space-y-1">
        <p className="text-[14px] font-medium text-foreground">Nothing in {scopeLabel}</p>
        <p className="text-[12px] text-muted-foreground">Switch scope to see other tasks in this workspace.</p>
      </div>
      <Button type="button" variant="outline" size="sm" onClick={onResetScope}>
        Show all tasks
      </Button>
    </div>
  );
}

interface WorkOrdersFilteredEmptyStateProps {
  onClearFilters: () => void;
}

export function WorkOrdersFilteredEmptyState({ onClearFilters }: WorkOrdersFilteredEmptyStateProps) {
  return (
    <div className={CARD_CLASSES} data-testid="work-orders-filtered-empty-state">
      <ClipboardList className="size-5 text-muted-foreground" aria-hidden />
      <div className="space-y-1">
        <p className="text-[14px] font-medium text-foreground">No tasks match these filters</p>
        <p className="text-[12px] text-muted-foreground">
          Try a different search, remove a filter, or widen the scope.
        </p>
      </div>
      <Button type="button" variant="outline" size="sm" onClick={onClearFilters}>
        Clear filters
      </Button>
    </div>
  );
}

interface BoardLoadMore {
  isLoading: boolean;
  onLoadMore: () => void;
}

/** Loads the next page of each page list that has one. Undefined when all tasks are loaded. */
function boardLoadMore(
  pages: Pick<FactoryBoardColumnPage, "hasNextPage" | "isFetching" | "fetchNextPage">[],
): BoardLoadMore | undefined {
  const withMore = pages.filter((page) => page.hasNextPage);
  if (withMore.length === 0) {
    return undefined;
  }
  return {
    isLoading: withMore.some((page) => page.isFetching),
    onLoadMore: () => withMore.forEach((page) => page.fetchNextPage()),
  };
}

type BoardMatches = Pick<FactoryBoardWorkOrders, "backlog" | "open" | "done" | "search"> & { hasMatch: boolean };

/**
 * One line above the board. The columns stay, because their automations are still useful.
 * The filters read only the loaded tasks, so the line must not say "no tasks" while more tasks exist.
 * A text search asks the server, so its answer covers all tasks.
 */
function boardMatchNotice({ hasMatch, backlog, open, done, search }: BoardMatches): {
  text: string;
  loadMore?: BoardLoadMore;
} | null {
  if (search?.hasNextPage) {
    return {
      text: "More tasks match this search.",
      loadMore: { isLoading: search.isFetchingNextPage, onLoadMore: search.fetchNextPage },
    };
  }
  if (hasMatch) {
    return null;
  }
  if (search?.isSearching) {
    return { text: "Searching all tasks…" };
  }
  if (search?.isComplete) {
    return { text: "No tasks match. The search covers the titles and keys of all tasks." };
  }
  const loadMore = boardLoadMore([backlog, open, done]);
  return loadMore
    ? { text: "No match in the loaded tasks. More tasks exist.", loadMore }
    : { text: "No tasks match the current filter." };
}

export function BoardMatchNotice({
  matches,
  onShowAll,
  className,
}: {
  matches: BoardMatches;
  onShowAll: () => void;
  className?: string;
}) {
  const notice = boardMatchNotice(matches);
  if (!notice) {
    return null;
  }
  const { text, loadMore } = notice;
  return (
    <div
      className={cn("flex flex-wrap items-center gap-2 text-[12px] text-muted-foreground", className)}
      data-testid="board-no-match-notice"
    >
      <span role="status">{text}</span>
      {loadMore ? (
        <Button type="button" variant="outline" size="sm" disabled={loadMore.isLoading} onClick={loadMore.onLoadMore}>
          {loadMore.isLoading ? "Loading more tasks" : "Load more tasks"}
        </Button>
      ) : null}
      <Button type="button" variant="outline" size="sm" onClick={onShowAll}>
        Show all tasks
      </Button>
    </div>
  );
}
