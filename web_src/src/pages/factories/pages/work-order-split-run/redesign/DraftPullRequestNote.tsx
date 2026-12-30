import type { FactoriesFactoryPullRequest } from "@/api-client";

import { pullRequestLabel } from "../../../lib/workOrderPullRequest";
import { ReviewLinkButton, ReviewNoteCopy } from "../pullRequestReviewParts";

const COPY = {
  headline: "The pull request is a draft",
  closing: "Nobody can merge a draft. Ask for a change, or mark the pull request as ready for review.",
};

/** What a person does next when the agent opened a draft, for example because a requirement failed. */
export function DraftPullRequestNote({
  pullRequest,
  organizationId,
  factoryId,
}: {
  pullRequest: FactoriesFactoryPullRequest;
  organizationId?: string;
  factoryId?: string;
}) {
  return (
    <>
      <ReviewNoteCopy copy={COPY} organizationId={organizationId} factoryId={factoryId} pullRequests={[pullRequest]} />
      <div className="mt-3">
        <ReviewLinkButton href={pullRequest.url ?? ""} label={`Open draft ${pullRequestLabel(pullRequest)}`} />
      </div>
    </>
  );
}
