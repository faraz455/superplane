package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	log "github.com/sirupsen/logrus"
	"github.com/superplanehq/superplane/pkg/core"
	"github.com/superplanehq/superplane/pkg/database"
	"github.com/superplanehq/superplane/pkg/models"
	"gorm.io/gorm"
)

const (
	executionKVPushedBranch   = "pushed_branch"
	executionKVAttemptFailure = "attempt_failure"

	// An index covers the stored values, so PostgreSQL limits their size.
	maxAttemptFailureBytes = 2000
)

// The branch name goes into shell commands of the prompt.
var pushedBranchPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._/+-]*$`)

type pushedBranch struct {
	Repository string `json:"repository"`
	Branch     string `json:"branch"`
}

// RecordPushedBranch remembers a branch that the agent pushed, so another
// attempt of the same task can continue it.
func RecordPushedBranch(db *gorm.DB, scope *RunnerScope, repository, branch string) error {
	repository = strings.TrimSpace(repository)
	branch = strings.TrimPrefix(strings.TrimSpace(branch), "refs/heads/")
	if scope.NodeExecutionID == uuid.Nil || !pushedBranchPattern.MatchString(branch) || strings.Contains(branch, "..") {
		return nil
	}
	value, err := json.Marshal(pushedBranch{Repository: repository, Branch: branch})
	if err != nil {
		return err
	}
	return models.CreateNodeExecutionKVInTransaction(db, scope.CanvasID, scope.NodeID, scope.NodeExecutionID, executionKVPushedBranch, string(value))
}

// recordAttemptFailure remembers why an attempt failed. A successful attempt
// clears the reason, because it says nothing about the next attempt.
func recordAttemptFailure(ctx core.ActionHookContext, task *core.RunnerTask, finishedEventType string) error {
	if configuredRecoveryAttempts(ctx.Configuration) == 0 || ctx.ExecutionState.IsFinished() || ctx.ExecutionState.IsCancelling() {
		return nil
	}
	if isAnalysisSessionExecution(ctx.ExecutionState) {
		return nil
	}
	message := ""
	if !taskSucceeded(task) {
		if reason := taskFailureReason(task, finishedEventType, ctx.Configuration); reason != nil {
			message = reason.Message()
		}
	}
	message = strings.ReplaceAll(message, "\x00", "")
	if len(message) > maxAttemptFailureBytes {
		message = message[:maxAttemptFailureBytes]
	}
	return ctx.ExecutionState.SetKV(executionKVAttemptFailure, strings.ToValidUTF8(message, ""))
}

// AppendEarlierAttemptPrompt tells the agent what an earlier attempt of the
// same task left behind. Without it, the agent does the pushed work again on
// a new branch.
func AppendEarlierAttemptPrompt(ctx core.ExecutionContext, steps []AgentStep) []AgentStep {
	if ctx.RunID == uuid.Nil {
		return steps
	}
	text, err := earlierAttemptPrompt(database.DB(context.Background()), ctx.RunID)
	if err != nil {
		// The task can still run without this information.
		if ctx.Logger != nil {
			ctx.Logger.WithError(err).Warn("runner: could not read the earlier attempts of the task")
		} else {
			log.WithError(err).Warn("runner: could not read the earlier attempts of the task")
		}
		return steps
	}
	if text == "" {
		return steps
	}
	result := append([]AgentStep(nil), steps...)
	for i := range result {
		if NormalizeAgentStepType(result[i].Type) != AgentStepPrompt || result[i].Prompt == nil {
			continue
		}
		combined := strings.TrimSpace(*result[i].Prompt) + "\n\n" + text
		result[i].Prompt = &combined
		break
	}
	return result
}

func earlierAttemptPrompt(db *gorm.DB, runID uuid.UUID) (string, error) {
	orders, err := models.ListWorkOrderIDsByExecutionRunIDs(db, []uuid.UUID{runID})
	if err != nil {
		return "", err
	}
	orderID, linked := orders[runID]
	if !linked {
		return "", nil
	}
	values, err := models.ListWorkOrderExecutionKVs(db, orderID, []string{executionKVPushedBranch, executionKVAttemptFailure})
	if err != nil || len(values) == 0 {
		return "", err
	}
	pullRequests, err := models.ListPullRequestsByWorkOrderIDs(db, []uuid.UUID{orderID})
	if err != nil {
		return "", err
	}

	failure, failureKnown := "", false
	branches := []pushedBranch{}
	seen := map[pushedBranch]bool{}
	for _, value := range values {
		if value.Key == executionKVAttemptFailure {
			if !failureKnown {
				failure, failureKnown = value.Value, true
			}
			continue
		}
		var branch pushedBranch
		if json.Unmarshal([]byte(value.Value), &branch) != nil || seen[branch] || branchIsDone(value, branch, pullRequests[orderID]) {
			continue
		}
		seen[branch] = true
		branches = append(branches, branch)
	}
	return formatEarlierAttempt(failure, branches), nil
}

// branchIsDone is true when a pull request of the repository closed after the
// push. The task was opened again after that, so it needs a new branch.
func branchIsDone(value models.CanvasNodeExecutionKV, branch pushedBranch, pullRequests []models.FactoryPullRequest) bool {
	for _, pullRequest := range pullRequests {
		if !strings.EqualFold(pullRequest.Repository, branch.Repository) || value.CreatedAt == nil {
			continue
		}
		if pullRequest.MergedAt != nil && pullRequest.MergedAt.After(*value.CreatedAt) {
			return true
		}
		if pullRequest.ClosedAt != nil && pullRequest.ClosedAt.After(*value.CreatedAt) {
			return true
		}
	}
	return false
}

func formatEarlierAttempt(failure string, branches []pushedBranch) string {
	if failure == "" && len(branches) == 0 {
		return ""
	}
	parts := []string{"Earlier attempt:\n\nAn earlier attempt worked on this task."}
	if failure != "" {
		parts = append(parts, "It stopped with the error below. The cause can be solved already. If your work caused the error, do not repeat it.\n\n<earlier_error>\n"+failure+"\n</earlier_error>")
	}
	if len(branches) == 0 {
		return strings.Join(append(parts, "It did not push a branch. Start from the default branch."), "\n\n")
	}
	parts = append(parts, "It pushed the work below. Continue this work on the same branch. Do not start again on a new branch.")
	for _, branch := range branches {
		parts = append(parts, fmt.Sprintf("Repository %s, branch %s. Run these commands in the directory of the repository before you change it:\n\n%s",
			branch.Repository, branch.Branch, continueBranchCommands(branch.Branch)))
	}
	parts = append(parts, "The merge brings in the current default branch, which the push check needs. Then compare the commits with the task, keep what is correct, and finish the rest. Do not rebase and do not force a push. If a branch does not exist anymore, create a new branch. When you open the pull requests, call open_pull_request for each repository also when its work was already complete.")
	return strings.Join(parts, "\n\n")
}

// continueBranchCommands work in the shallow clone of the runner. The push
// check accepts only commits that descend from the checked-out commit, so the
// branch gets that commit first.
func continueBranchCommands(branch string) string {
	return fmt.Sprintf(`git rev-parse --is-shallow-repository | grep -qx false || git fetch --unshallow origin
git fetch origin "+refs/heads/%[1]s:refs/remotes/origin/%[1]s"
git checkout -b "%[1]s" "origin/%[1]s"
git merge --no-edit "$(cat "$(git rev-parse --git-path superplane-checkout-head)")"`, branch)
}
