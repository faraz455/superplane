import { ArrowUpRight } from "lucide-react";
import { useContext } from "react";

import { Button } from "@/components/ui/button";

import { verificationGapText } from "../../lib/verificationResult";
import { toArtifactDataRecord } from "../../lib/workOrderArtifact";
import { WorkOrderArtifactInline } from "../../WorkOrderArtifactInline";
import { STAGE_REVIEW_BUTTON } from "./redesign/stageBoardTone";
import { VerificationGapContext } from "./verificationGapContext";

export function ReviewNoteCopy({ copy }: { copy: { headline: string; closing: string } }) {
  return (
    <>
      <h3 className="text-[15px] leading-5 font-semibold text-foreground">{copy.headline}</h3>
      <p className="mt-1 text-[13px] leading-5 text-muted-foreground">{copy.closing}</p>
      <VerificationGapNotice />
    </>
  );
}

function VerificationGapNotice() {
  const verification = useContext(VerificationGapContext);
  if (!verification) return null;
  const { gap, report } = verification;
  return (
    <div className="mt-2 text-[13px] leading-5" data-testid="split-run-verification-gap">
      <p className="text-amber-800 dark:text-amber-300">
        {verificationGapText(gap)}. Read the report before you merge.
      </p>
      {report ? (
        <WorkOrderArtifactInline
          artifact={{ id: report.id, type: report.type ?? "", data: toArtifactDataRecord(report.data) }}
          className="mt-1"
        />
      ) : null}
    </div>
  );
}

/** The review link. The stage board shows it as a full-width green bar. */
export function ReviewLinkButton({ href, label, ariaLabel }: { href: string; label: string; ariaLabel?: string }) {
  return (
    <Button asChild size="sm" className={STAGE_REVIEW_BUTTON}>
      <a href={href} target="_blank" rel="noreferrer" aria-label={ariaLabel} data-testid="split-run-pull-request-cta">
        {label}
        <ArrowUpRight className="size-3.5" aria-hidden />
      </a>
    </Button>
  );
}
