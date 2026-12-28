package runner

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	log "github.com/sirupsen/logrus"
	"github.com/superplanehq/superplane/pkg/core"
	"github.com/superplanehq/superplane/pkg/database"
	"github.com/superplanehq/superplane/pkg/models"
)

const (
	hookActionRetry = "retry"

	recoveryAttemptsKey        = "recoveryAttempts"
	executionKVRetries         = "task_retries"
	executionKVPlanningRun     = "planning_run"
	retryStatusNoteKey         = "agent-retry"
	usageLimitRetryMargin      = time.Minute
	maxUsageLimitRetryInterval = 6 * time.Hour
)

var retryIntervals = []time.Duration{30 * time.Second, 2 * time.Minute, 5 * time.Minute}

// scheduleTaskRetry starts a failed task again later when the problem is
// temporary. The execution stays active until then, so the run does not fail.
func scheduleTaskRetry(ctx core.ActionHookContext, task *core.RunnerTask, finishedEventType string) (bool, error) {
	if ctx.ExecutionState.IsFinished() || ctx.ExecutionState.IsCancelling() || ctx.Requests == nil || taskSucceeded(task) {
		return false, nil
	}
	reason := taskFailureReason(task, finishedEventType, ctx.Configuration)
	if reason == nil {
		return false, nil
	}
	retries, _ := strconv.Atoi(executionKV(ctx.ExecutionState, executionKVRetries))
	retries += reason.Retries
	interval, ok := retryInterval(reason, retries, time.Now())
	if !ok || retries >= configuredRecoveryAttempts(ctx.Configuration) {
		return false, nil
	}

	if planningAgentWaitsForUser(ctx.ExecutionState) {
		return false, nil
	}

	retries++
	if err := ctx.ExecutionState.SetKV(executionKVRetries, strconv.Itoa(retries)); err != nil {
		return false, fmt.Errorf("store task retries: %w", err)
	}
	if err := ctx.Requests.ScheduleActionCall(hookActionRetry, map[string]any{"task_id": task.ID}, interval); err != nil {
		return false, fmt.Errorf("schedule task retry: %w", err)
	}
	if ctx.Logger != nil {
		ctx.Logger.WithField("task_id", task.ID).WithField("failure", string(reason.Kind)).
			Warnf("runner: task failed, retry %d starts in %s", retries, interval.Round(time.Second))
	}
	showRetryNote(ctx, reason, time.Now().Add(interval))
	return true, nil
}

// planningAgentWaitsForUser is true when the planning agent already finished
// its turn. The next message of the user starts a new agent, so a retry would
// only repeat the turn.
func planningAgentWaitsForUser(state core.ExecutionStateContext) bool {
	if !isAnalysisSessionExecution(state) {
		return false
	}
	runID, err := uuid.Parse(executionKV(state, executionKVPlanningRun))
	if err != nil {
		return true
	}
	session, err := models.FindPlanningSessionByRun(database.DB(context.Background()), runID)
	return err != nil || session.State == models.PlanningSessionStateEnded || session.WaitState == models.PlanningWaitPending
}

// retryInterval is false for problems that a new attempt cannot solve.
func retryInterval(reason *failureReason, retries int, now time.Time) (time.Duration, bool) {
	backoff := retryIntervals[min(max(retries, 0), len(retryIntervals)-1)]
	switch reason.Kind {
	case failureRunnerLost, failureTemporary:
		return backoff, true
	case failureUsageLimit:
		if reason.ResetsAt.IsZero() {
			return 0, false
		}
		wait := reason.ResetsAt.Sub(now)
		if wait > maxUsageLimitRetryInterval {
			return 0, false
		}
		return max(wait+usageLimitRetryMargin, backoff), true
	}
	return 0, false
}

func configuredRecoveryAttempts(configuration any) int {
	config, _ := configuration.(map[string]any)
	attempts, _ := asInt(config[recoveryAttemptsKey])
	return int(min(attempts, MaxRecoveryAttempts))
}

// RetryTask runs the execution again. It creates a new runner task with new
// credentials.
func RetryTask(ctx core.ActionHookContext) error {
	if ctx.ExecutionState.IsFinished() || ctx.ExecutionState.IsCancelling() {
		return nil
	}
	setRetryNote(ctx.Factory, ctx.Logger, "", "")
	return ctx.ExecutionState.Restart()
}

// CancelRetry removes the note when the user cancels a run that waits.
func CancelRetry(ctx core.ExecutionContext) {
	setRetryNote(ctx.Factory, ctx.Logger, "", "")
}

func showRetryNote(ctx core.ActionHookContext, reason *failureReason, at time.Time) {
	setRetryNote(ctx.Factory, ctx.Logger, "The agent starts again on "+formatFailureTime(at), reason.Summary+" You do not have to do anything.")
}

// setRetryNote is only information, so a failure does not stop the retry.
func setRetryNote(factory core.FactoryContext, logger *log.Entry, headline, body string) {
	if factory == nil {
		return
	}
	if err := factory.SetRunStatusNote(retryStatusNoteKey, headline, body); err != nil && logger != nil {
		logger.WithError(err).Warn("runner: could not update the retry note")
	}
}
