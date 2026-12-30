import type { FactoriesFactoryPullRequest } from "@/api-client";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/ui/alertDialog";

import { closeTaskConfirmCopy, type CloseTaskChoice } from "./closeTaskConfirm";

/** Asks before a task closes, because the task leaves its column and its automations stop. */
export function CloseTaskConfirmDialog({
  choice,
  pullRequests,
  onOpenChange,
  onConfirm,
}: {
  /** The close action that waits for an answer. The dialog is closed without one. */
  choice?: CloseTaskChoice;
  pullRequests?: FactoriesFactoryPullRequest[];
  onOpenChange: (open: boolean) => void;
  onConfirm: () => void;
}) {
  const copy = choice ? closeTaskConfirmCopy(choice, pullRequests) : undefined;
  return (
    <AlertDialog open={Boolean(copy)} onOpenChange={onOpenChange}>
      {copy ? (
        <AlertDialogContent data-testid="close-task-confirm">
          <AlertDialogHeader>
            <AlertDialogTitle>{copy.title}</AlertDialogTitle>
            <AlertDialogDescription>{copy.description}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{copy.cancel}</AlertDialogCancel>
            <AlertDialogAction onClick={onConfirm}>{copy.confirm}</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      ) : null}
    </AlertDialog>
  );
}
