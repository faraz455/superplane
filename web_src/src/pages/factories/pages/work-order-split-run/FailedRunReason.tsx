import { useMemo } from "react";

import { failedNodeErrors } from "./redesign/failedNodeErrors";
import type { SplitRunFooter } from "./splitRunFooter";
import type { SplitRunPhase } from "./splitRunMocks";
import { useSplitRunLiveCanvas } from "./useSplitRunLiveCanvas";

function failedRunPhase(run: NonNullable<SplitRunFooter["run"]>): SplitRunPhase {
  return {
    id: run.runId,
    name: "",
    status: "failed",
    duration: "",
    componentName: "",
    artifacts: [],
    stream: [],
    canvasSteps: [],
    appId: run.appId,
    runId: run.runId,
  };
}

/** The error that stopped the run, as the run card shows it. Empty while it loads or when the run recorded none. */
export function FailedRunReason({
  organizationId,
  run,
}: {
  organizationId: string;
  run: NonNullable<SplitRunFooter["run"]>;
}) {
  const { appId, runId } = run;
  const phase = useMemo(() => failedRunPhase({ appId, runId }), [appId, runId]);
  const { stream } = useSplitRunLiveCanvas(organizationId, phase);
  const error = failedNodeErrors(stream, phase.status).at(-1);
  if (!error) {
    return null;
  }
  return (
    <div className="mt-2 min-w-0" data-testid="split-run-failed-reason">
      <p className="text-[12px] leading-4 font-medium text-foreground">Error in {error.name}</p>
      <pre
        tabIndex={0}
        aria-label={`Error in ${error.name}`}
        className="mt-1 max-h-40 overflow-auto font-mono text-[12px] leading-5 whitespace-pre-wrap break-words text-destructive"
      >
        {error.message}
      </pre>
    </div>
  );
}
