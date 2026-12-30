import { Badge } from "@/components/reui/badge";

import type { SplitRunPhase } from "../splitRunMocks";
import type { AutomationStage } from "./automationsViewModel";
import { outputCountLabel } from "./consoleCardText";
import { consolePages } from "./consolePages";
import { STAGE_CHIP } from "./stageBoardTone";

/**
 * Collapsed-card count of agent runs. Badges only — no hover card.
 */
export function StepOutputCounts({
  stage,
  phase,
  runs = [stage],
}: {
  stage: AutomationStage;
  phase?: SplitRunPhase;
  runs?: AutomationStage[];
}) {
  const runCount = consolePages(stage, phase, runs).includes("agent") ? runs.length : 0;
  if (runCount === 0) {
    return null;
  }
  return (
    <div className="flex min-w-0 items-center gap-1.5">
      {/* Not "agent runs": a run can also be without an agent, and the card cannot tell while it is closed. */}
      <CountBadge label={outputCountLabel(runCount, "run", "runs")} />
    </div>
  );
}

function CountBadge({ label }: { label: string }) {
  return (
    <Badge variant="outline" className={STAGE_CHIP}>
      {label}
    </Badge>
  );
}
