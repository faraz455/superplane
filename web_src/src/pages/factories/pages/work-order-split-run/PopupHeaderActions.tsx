import { Archive } from "lucide-react";
import { useState, type ReactNode } from "react";

import type { FactoriesFactoryPullRequest } from "@/api-client";
import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";

import { CopyLinkButton } from "../../CopyLinkButton";
import { CloseTaskConfirmDialog } from "./CloseTaskConfirmDialog";

const HEADER_ICON_BUTTON =
  "flex h-6 w-6 items-center justify-center rounded-full hover:bg-slate-950/5 dark:hover:bg-white/10";

export function PopupHeaderActions({
  copyUrl,
  onArchive,
  archiveBusy = false,
  taskActions,
  pullRequests,
}: {
  copyUrl?: string;
  onArchive?: () => void | Promise<void>;
  archiveBusy?: boolean;
  taskActions?: ReactNode;
  pullRequests?: FactoriesFactoryPullRequest[];
}) {
  return (
    <>
      {taskActions}
      {onArchive ? <PopupArchiveButton onArchive={onArchive} busy={archiveBusy} pullRequests={pullRequests} /> : null}
      <CopyLinkButton
        url={copyUrl}
        className={HEADER_ICON_BUTTON}
        iconClassName="h-4 w-4"
        testId="popup-work-order-copy-link-button"
      />
    </>
  );
}

function PopupArchiveButton({
  onArchive,
  busy,
  pullRequests,
}: {
  onArchive: () => void | Promise<void>;
  busy: boolean;
  pullRequests?: FactoriesFactoryPullRequest[];
}) {
  const [confirmOpen, setConfirmOpen] = useState(false);
  return (
    <>
      <Tooltip>
        <TooltipTrigger asChild>
          <span>
            <Button
              type="button"
              variant="ghost"
              size="icon-xs"
              onClick={() => setConfirmOpen(true)}
              disabled={busy}
              className={HEADER_ICON_BUTTON}
              aria-label="Archive"
              data-testid="popup-work-order-archive-button"
            >
              <Archive className="h-4 w-4" aria-hidden />
            </Button>
          </span>
        </TooltipTrigger>
        <TooltipContent side="bottom">Archive</TooltipContent>
      </Tooltip>
      <CloseTaskConfirmDialog
        choice={confirmOpen ? "archive" : undefined}
        pullRequests={pullRequests}
        onOpenChange={setConfirmOpen}
        onConfirm={() => void onArchive()}
      />
    </>
  );
}
