import type { FactoriesWorkOrderSummary } from "@/api-client";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useArchivedWorkOrders } from "@/hooks/useArchivedWorkOrders";
import { useSendWorkOrderToBacklog } from "@/hooks/useFactoryData";
import { getApiErrorMessage } from "@/lib/errors";
import { showErrorToast, showSuccessToast } from "@/lib/toast";
import { Loader2 } from "lucide-react";

/** The only place that lists archived tasks. Restore puts a task back in the Backlog as a draft. */
export function ArchivedTasksDialog({
  open,
  onOpenChange,
  organizationId,
  factoryId,
  canRestore,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  organizationId: string;
  factoryId: string;
  canRestore: boolean;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg" data-testid="archived-tasks-dialog">
        <DialogHeader>
          <DialogTitle>Archived tasks</DialogTitle>
          <DialogDescription>Restore a task to put it back in the Backlog.</DialogDescription>
        </DialogHeader>
        {open ? (
          <ArchivedTaskList organizationId={organizationId} factoryId={factoryId} canRestore={canRestore} />
        ) : null}
      </DialogContent>
    </Dialog>
  );
}

function ArchivedTaskList({
  organizationId,
  factoryId,
  canRestore,
}: {
  organizationId: string;
  factoryId: string;
  canRestore: boolean;
}) {
  const query = useArchivedWorkOrders(organizationId, factoryId, true);
  const restore = useSendWorkOrderToBacklog(organizationId, factoryId);
  const orders = query.data?.pages.flatMap((page) => page.orders) ?? [];

  const restoreTask = async (orderId: string) => {
    try {
      await restore.mutateAsync({ orderId, closePullRequests: false, clearArtifacts: false });
      showSuccessToast("Task restored to the Backlog.");
      await query.refetch();
    } catch (error) {
      showErrorToast(getApiErrorMessage(error, "SuperPlane could not restore this task."));
    }
  };

  if (query.isLoading) {
    return (
      <p className="flex items-center gap-2 text-[13px] text-muted-foreground" role="status">
        <Loader2 className="size-3.5 animate-spin" aria-hidden />
        Loading archived tasks…
      </p>
    );
  }
  if (query.isError) {
    return (
      <div className="flex items-center justify-between gap-3" role="alert">
        <p className="text-[13px] text-destructive">SuperPlane could not load the archived tasks.</p>
        <Button type="button" size="sm" variant="outline" onClick={() => void query.refetch()}>
          Try again
        </Button>
      </div>
    );
  }
  if (orders.length === 0) {
    return <p className="text-[13px] text-muted-foreground">No archived tasks.</p>;
  }
  return (
    <div className="flex max-h-[60vh] flex-col gap-3 overflow-y-auto">
      <ul className="divide-y divide-border">
        {orders.map((order) => (
          <ArchivedTaskRow
            key={order.id}
            order={order}
            canRestore={canRestore}
            busy={restore.isPending}
            onRestore={() => void restoreTask(order.id ?? "")}
          />
        ))}
      </ul>
      {query.hasNextPage ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="self-center"
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
        >
          {query.isFetchingNextPage ? "Loading…" : "Load more tasks"}
        </Button>
      ) : null}
    </div>
  );
}

function ArchivedTaskRow({
  order,
  canRestore,
  busy,
  onRestore,
}: {
  order: FactoriesWorkOrderSummary;
  canRestore: boolean;
  busy: boolean;
  onRestore: () => void;
}) {
  const title = order.title?.trim() || "Untitled task";
  return (
    <li className="flex items-center justify-between gap-3 py-2">
      <div className="min-w-0">
        <p className="truncate text-[13px] text-foreground">{title}</p>
        {order.key ? <p className="text-[12px] text-muted-foreground">{order.key}</p> : null}
      </div>
      {canRestore ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={busy}
          onClick={onRestore}
          aria-label={`Restore ${title}`}
        >
          Restore
        </Button>
      ) : null}
    </li>
  );
}
