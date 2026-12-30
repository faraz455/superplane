import type { ReactNode } from "react";

import type { FactoriesFactoryPullRequest, FactoriesWorkOrderArtifact } from "@/api-client";

import { CONFIDENCE_CHECK_KEY, CONFIDENCE_CHECK_NAME, isScoreCheckName } from "../../../lib/confidenceScore";
import { isMergeConfidenceMetric, mergeConfidencePanelFacts } from "../../../lib/mergeConfidenceScore";
import { isPlanningReviewMetric } from "../../../lib/planningReviewScore";
import { VERIFICATION_KEY, verificationGap } from "../../../lib/verificationResult";
import { splitRunDecisionTone } from "../splitRunFooter";
import type { SplitRunFixture } from "../splitRunMocks";
import { attentionToneClassName } from "../splitRunNoteActionStyle";
import { splitRunPanelArtifacts } from "../splitRunPopupModel";
import { isPullRequestReviewFooter, openReviewPullRequests, pullRequestReviewNote } from "../splitRunPullRequestReview";
import type { SplitRunSource } from "../splitRunSource";
import type { AutomationStage, outcomeSummary } from "./automationsViewModel";

/** What the task summary shows, on the desktop panel and on the phone task page. */
export function consolePanelFacts({
  fixture,
  outcome,
  stages,
  pullRequests,
  artifacts,
  source,
  panelReview,
}: {
  fixture: SplitRunFixture;
  outcome: ReturnType<typeof outcomeSummary>;
  stages: AutomationStage[];
  pullRequests?: FactoriesFactoryPullRequest[];
  artifacts?: FactoriesWorkOrderArtifact[];
  source?: SplitRunSource;
  panelReview?: ReactNode;
}) {
  const hasDecision = Boolean(fixture.footer.attentionCard && fixture.footer.note);
  const liveStage = stages.find((stage) => stage.status === "running");
  const isLive = fixture.footer.kind === "running" || Boolean(liveStage);
  const taskPullRequests = pullRequests?.length ? pullRequests : outcome.pullRequests;
  const repositories = mergeConfidencePanelFacts(fixture.checks, taskPullRequests);
  const reviewedHrefs = panelReview ? reviewStripPullRequestHrefs(fixture, repositories.reviewPullRequests) : [];
  const panelPullRequests = withoutPullRequests(taskPullRequests, reviewedHrefs);
  const hasPullRequest = panelPullRequests.length > 0 || reviewedHrefs.length > 0;
  const taskArtifacts = artifacts ?? [];
  const taskArtifactIds = new Set(taskArtifacts.map((artifact) => artifact.id).filter(Boolean));
  const stageArtifacts = stages
    .flatMap((stage) => stage.outputs.artifacts)
    .filter((artifact) => !artifact.id || !taskArtifactIds.has(artifact.id));
  const panelArtifacts = splitRunPanelArtifacts([...taskArtifacts, ...stageArtifacts], source).filter(
    (artifact) => !(hasPullRequest && isBranchArtifact(artifact)),
  );
  const gap = verificationGap(fixture.checks);
  return {
    verification: gap && {
      gap,
      report: panelArtifacts.find((artifact) => artifact.key === VERIFICATION_KEY),
    },
    hasDecision,
    liveStage,
    isLive,
    showsStrip: hasDecision ? Boolean(panelReview) : true,
    decisionClassName: hasDecision
      ? attentionToneClassName(
          isPullRequestReviewFooter(fixture.footer) ? "done" : splitRunDecisionTone(fixture.footer),
        )
      : undefined,
    panelPullRequests,
    reviewedPullRequests: onlyPullRequests(taskPullRequests, reviewedHrefs),
    showsPullRequestRepository: repositories.showsPullRequestRepository,
    panelArtifacts,
    // Each pull request row shows its own merge checks. The list keeps the
    // rest. Other non-planning checks stay reachable here when no verify
    // card copied them.
    pullRequestChecks: repositories.mergeChecks.byRepository,
    failedRepositories: repositories.failedRepositories,
    mergeAssessmentFailed: repositories.assessmentFailed,
    showsMergeChecks: showsTaskMergeChecks(repositories),
    mergeChecks: repositories.mergeChecks.unattached,
    otherChecks: fixture.checks.filter(
      (check) =>
        !isMergeConfidenceMetric(check) &&
        !isPlanningReviewMetric(check) &&
        !isScoreCheckName(check.name) &&
        check.key !== CONFIDENCE_CHECK_KEY &&
        check.name !== CONFIDENCE_CHECK_NAME,
    ),
    duration: /\d/.test(outcome.duration) ? outcome.duration : undefined,
  };
}

/**
 * The task list shows merge checks that belong to no pull request row. A
 * failed assessment without scores shows here only when no pull request row
 * owns merge checks, so multi-repo tasks report it on each pull request.
 */
function showsTaskMergeChecks(repositories: ReturnType<typeof mergeConfidencePanelFacts>): boolean {
  if (repositories.mergeChecks.unattached.length > 0) return true;
  return repositories.assessmentFailed && repositories.mergeChecks.byRepository == null;
}

/** The pull requests the decision strip already shows. The panel lists each only once. */
function reviewStripPullRequestHrefs(fixture: SplitRunFixture, pullRequests: FactoriesFactoryPullRequest[]): string[] {
  if (!fixture.footer.note || !isPullRequestReviewFooter(fixture.footer)) {
    return [];
  }
  const open = openReviewPullRequests(pullRequests);
  if (open.length > 1) {
    return open.map((pullRequest) => pullRequest.url ?? "");
  }
  const href = pullRequestReviewNote(fixture.footer.note)?.href;
  return href ? [href] : [];
}

function withoutPullRequests(
  pullRequests: FactoriesFactoryPullRequest[],
  hrefs: string[],
): FactoriesFactoryPullRequest[] {
  if (hrefs.length === 0) {
    return pullRequests;
  }
  const shown = new Set(hrefs.map(normalizedPullRequestUrl));
  return pullRequests.filter((pullRequest) => !shown.has(normalizedPullRequestUrl(pullRequest.url ?? "")));
}

function onlyPullRequests(pullRequests: FactoriesFactoryPullRequest[], hrefs: string[]): FactoriesFactoryPullRequest[] {
  const shown = new Set(hrefs.map(normalizedPullRequestUrl));
  return pullRequests.filter((pullRequest) => shown.has(normalizedPullRequestUrl(pullRequest.url ?? "")));
}

function normalizedPullRequestUrl(url: string): string {
  return url.replace(/\/$/, "");
}

/** The pull request supersedes its branch, so a listed branch would repeat it. */
function isBranchArtifact(artifact: FactoriesWorkOrderArtifact): boolean {
  return (artifact.type ?? "").replace(/^TYPE_/i, "").toLowerCase() === "branch";
}
