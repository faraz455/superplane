import { WorkOrderPersonMention } from "@/pages/app/markdownMentions";
import type { SplitRunFooterNote } from "./splitRunFooter";

/** A note headline, with the person who stopped the task when there is one. */
export function StoppedHeadline({ note }: { note: SplitRunFooterNote }) {
  if (!note.actor) {
    return note.headline;
  }
  return (
    <span className="inline-flex flex-wrap items-center gap-x-1">
      <WorkOrderPersonMention person={note.actor} />
      <span>{note.headline}</span>
    </span>
  );
}
