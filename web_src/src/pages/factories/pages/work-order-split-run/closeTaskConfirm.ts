import type { FactoriesFactoryPullRequest } from "@/api-client";

import { workOrderHasCloseablePullRequests } from "../../lib/sendWorkOrderToBacklog";
import { pullRequestLabel } from "../../lib/workOrderPullRequest";

export type CloseTaskChoice = "approve" | "reject" | "archive";

type CloseTaskConfirmCopy = {
  title: string;
  description: string;
  confirm: string;
  cancel: string;
};

/** Closing a task never changes its pull requests, so the dialog says that they stay open. */
function openPullRequestSentence(pullRequests: FactoriesFactoryPullRequest[] | undefined, verb: string): string {
  const open = (pullRequests ?? []).filter((pullRequest) => workOrderHasCloseablePullRequests([pullRequest]));
  if (open.length === 0) {
    return "";
  }
  if (open.length === 1) {
    return ` Pull request ${pullRequestLabel(open[0])} stays open. SuperPlane does not ${verb} it.`;
  }
  return ` ${open.length} pull requests stay open. SuperPlane does not ${verb} them.`;
}

export function closeTaskConfirmCopy(
  choice: CloseTaskChoice,
  pullRequests?: FactoriesFactoryPullRequest[],
): CloseTaskConfirmCopy {
  if (choice === "approve") {
    return {
      title: "Mark this task as done?",
      description: `The task closes as completed.${openPullRequestSentence(
        pullRequests,
        "approve or merge",
      )} You can reopen the task later.`,
      confirm: "Mark as done",
      cancel: "Keep task open",
    };
  }
  if (choice === "archive") {
    return {
      title: "Archive this task?",
      description: `The task leaves the board and its link stops working.${openPullRequestSentence(
        pullRequests,
        "close",
      )} To restore it, open Archived tasks in the board menu.`,
      confirm: "Archive task",
      cancel: "Keep task",
    };
  }
  return {
    title: "Close this task as not done?",
    description: `The task closes as rejected.${openPullRequestSentence(
      pullRequests,
      "close",
    )} You can reopen the task later.`,
    confirm: "Close as not done",
    cancel: "Keep task open",
  };
}
