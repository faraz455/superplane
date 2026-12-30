import type { FilesFile } from "@/api-client";
import { Frame, FrameHeader, FramePanel, FrameTitle } from "@/components/reui/frame";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/ui/collapsible";
import { ChevronRight } from "lucide-react";
import { useState } from "react";

import type { CreateWithAgentView } from "../createWithAgentTypes";
import { STAGE_OUTLINE_CARD } from "./redesign/stageBoardTone";
import type { SplitRunFixture } from "./splitRunMocks";
import { WorkOrderIntentTranscript } from "./WorkOrderIntentTranscript";

const PLANNING_CONVERSATION_COPY = {
  title: "Planning conversation",
  toggle: "Toggle planning conversation",
  unanswered: "Questions without an answer",
} as const;

type PlanningConversationView = Pick<CreateWithAgentView, "messages" | "activities" | "survey">;

/**
 * The planning chat of a task that left planning, to read only. A draft
 * shows the live chat instead. A task without a conversation shows nothing.
 */
export function PlanningConversation({
  footerKind,
  view,
  organizationId,
  files,
}: {
  footerKind: SplitRunFixture["footer"]["kind"];
  view: PlanningConversationView;
  organizationId: string;
  files?: FilesFile[];
}) {
  const [open, setOpen] = useState(false);
  const unanswered = view.survey?.questions ?? [];
  const hasConversation = view.messages.some((message) => message.kind !== "plan") || unanswered.length > 0;
  if (footerKind === "draft" || !hasConversation) {
    return null;
  }
  return (
    <Frame variant="default" spacing="sm" stacked className={STAGE_OUTLINE_CARD} data-testid="planning-conversation">
      <Collapsible open={open} onOpenChange={setOpen} className="group/collapsible">
        <FrameHeader className="relative flex flex-row items-center justify-between gap-2">
          <CollapsibleTrigger
            className="absolute inset-0 z-10 cursor-pointer rounded-[inherit] outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
            aria-label={PLANNING_CONVERSATION_COPY.toggle}
          />
          <FrameTitle className="text-[13px] font-medium">{PLANNING_CONVERSATION_COPY.title}</FrameTitle>
          <ChevronRight
            className="size-4 shrink-0 text-muted-foreground transition-transform duration-200 group-data-[state=open]/collapsible:rotate-90"
            aria-hidden
          />
        </FrameHeader>
        <CollapsibleContent>
          <FramePanel>
            <WorkOrderIntentTranscript
              messages={view.messages}
              activities={view.activities}
              organizationId={organizationId}
              files={files}
            />
            {unanswered.length > 0 ? (
              <section className="mt-3 text-[13px]">
                <h4 className="font-medium text-foreground">{PLANNING_CONVERSATION_COPY.unanswered}</h4>
                <ul className="mt-1 list-disc space-y-1 pl-4 text-muted-foreground">
                  {unanswered.map((question) => (
                    <li key={question.prompt}>{question.prompt}</li>
                  ))}
                </ul>
              </section>
            ) : null}
          </FramePanel>
        </CollapsibleContent>
      </Collapsible>
    </Frame>
  );
}
