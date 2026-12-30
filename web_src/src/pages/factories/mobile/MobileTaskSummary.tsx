import type { FactoriesFactoryPullRequest, FactoriesWorkOrderArtifact } from "@/api-client";
import { Frame, FramePanel } from "@/components/reui/frame";
import type { ReactNode } from "react";

import { useFactoriesLayout } from "../layout/factoriesLayoutContext";
import {
  allStages,
  outcomeSummary,
  stagesFromFixture,
} from "../pages/work-order-split-run/redesign/automationsViewModel";
import { ConsoleCheckRows, StageReviewConfidence } from "../pages/work-order-split-run/redesign/consoleCheckRows";
import { consolePanelFacts } from "../pages/work-order-split-run/redesign/consolePanelFacts";
import { DraftPullRequestNote } from "../pages/work-order-split-run/redesign/DraftPullRequestNote";
import {
  PullRequestAssessmentFailuresContext,
  PullRequestChecksContext,
} from "../pages/work-order-split-run/redesign/pullRequestChecksContext";
import { STAGE_PANEL } from "../pages/work-order-split-run/redesign/stageBoardTone";
import type { SplitRunFixture } from "../pages/work-order-split-run/splitRunMocks";
import { firstDraftPullRequest } from "../pages/work-order-split-run/splitRunPullRequestReview";
import { VerificationGapContext } from "../pages/work-order-split-run/verificationGapContext";
import { MOBILE_TASK_COPY } from "./mobileCopy";
import { Section } from "./MobileTaskSections";

/**
 * The decision and the checks of the desktop summary panel. The phone page
 * shows owner, spend, pull requests, and files in its own sections.
 */
export function MobileTaskSummary({
  fixture,
  pullRequests,
  artifacts,
  review,
}: {
  fixture: SplitRunFixture;
  pullRequests: FactoriesFactoryPullRequest[];
  artifacts: FactoriesWorkOrderArtifact[];
  review: ReactNode;
}) {
  const { organizationId, factoryId } = useFactoriesLayout();
  const panel = consolePanelFacts({
    fixture,
    outcome: outcomeSummary(fixture),
    stages: allStages(stagesFromFixture(fixture)),
    pullRequests,
    artifacts,
    panelReview: review,
  });
  const draft = panel.hasDecision || panel.isLive ? undefined : firstDraftPullRequest(panel.panelPullRequests);
  return (
    <PullRequestAssessmentFailuresContext.Provider value={panel.failedRepositories}>
      <PullRequestChecksContext.Provider value={panel.pullRequestChecks}>
        <VerificationGapContext.Provider value={panel.verification}>
          {review}
          {draft ? (
            <div className="rounded-lg border border-border bg-card p-3" data-testid="mobile-task-draft-note">
              <DraftPullRequestNote pullRequest={draft} organizationId={organizationId} factoryId={factoryId} />
            </div>
          ) : null}
          <MobileTaskChecks panel={panel} pullRequests={pullRequests} />
        </VerificationGapContext.Provider>
      </PullRequestChecksContext.Provider>
    </PullRequestAssessmentFailuresContext.Provider>
  );
}

function MobileTaskChecks({
  panel,
  pullRequests,
}: {
  panel: ReturnType<typeof consolePanelFacts>;
  pullRequests: FactoriesFactoryPullRequest[];
}) {
  const showsPullRequestChecks = Boolean(panel.pullRequestChecks?.size) || panel.failedRepositories.size > 0;
  if (!showsPullRequestChecks && !panel.showsMergeChecks && panel.otherChecks.length === 0) {
    return null;
  }
  return (
    <Section title={MOBILE_TASK_COPY.checks}>
      <Frame variant="default" spacing="sm" stacked className={STAGE_PANEL} data-testid="mobile-task-checks">
        {showsPullRequestChecks ? (
          <StageReviewConfidence pullRequests={pullRequests} showRepository={panel.showsPullRequestRepository} />
        ) : null}
        {panel.showsMergeChecks ? (
          <FramePanel className="py-3">
            <ConsoleCheckRows
              checks={panel.mergeChecks}
              groupByRepository
              summary={panel.mergeAssessmentFailed ? "Assessment failed" : undefined}
            />
          </FramePanel>
        ) : null}
        {panel.otherChecks.length > 0 ? (
          <FramePanel className="py-3">
            <ConsoleCheckRows
              checks={panel.otherChecks}
              title="Other checks"
              testId="mobile-task-other-checks"
              defaultOpen
            />
          </FramePanel>
        ) : null}
      </Frame>
    </Section>
  );
}
