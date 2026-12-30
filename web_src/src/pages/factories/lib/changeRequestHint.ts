import type { FactoriesFactoryPrFeedbackHandler, FactoriesFactoryPullRequest } from "@/api-client";

/**
 * Tells a reviewer that a comment on the pull request starts a run. Returns
 * undefined when no automation reads the comments, because then the sentence
 * is not true.
 */
export function changeRequestHint(
  handlers: readonly FactoriesFactoryPrFeedbackHandler[],
  pullRequests: readonly FactoriesFactoryPullRequest[],
): string | undefined {
  const readers = pullRequests.map((pullRequest) => handlers.find((handler) => readsComments(handler, pullRequest)));
  const [first] = readers;
  if (!first || readers.includes(undefined)) {
    return undefined;
  }
  const mentions = new Set(readers.map((handler) => handler?.settings?.discussion?.mention?.trim() ?? ""));
  if (mentions.size > 1) {
    return undefined;
  }
  const [mention] = mentions;
  return mention
    ? `To ask for changes, comment on the pull request and mention ${mention}.`
    : "To ask for changes, comment on the pull request.";
}

function readsComments(handler: FactoriesFactoryPrFeedbackHandler, pullRequest: FactoriesFactoryPullRequest): boolean {
  if (handler.healthy === false || handler.source === "SOURCE_PULL_REQUEST_CHECKS") {
    return false;
  }
  const watched = handler.settings?.subject?.repository?.trim().toLowerCase();
  const repository = pullRequest.repository?.trim().toLowerCase();
  return !watched || !repository || watched === repository;
}
