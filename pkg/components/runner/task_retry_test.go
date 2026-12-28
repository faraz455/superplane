package runner

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/superplanehq/superplane/pkg/core"
	"github.com/superplanehq/superplane/test/support/contexts"
)

type noteFactory struct {
	core.FactoryContext
	headline, body string
}

func (f *noteFactory) SetRunStatusNote(_, headline, body string) error {
	f.headline, f.body = headline, body
	return nil
}

type retryCase struct {
	state    *contexts.ExecutionStateContext
	requests *contexts.RequestContext
}

func pollFailedTask(t *testing.T, task *core.RunnerTask, state *contexts.ExecutionStateContext, attempts any) retryCase {
	t.Helper()
	task.ID = "task-1"
	requests := &contexts.RequestContext{}
	require.NoError(t, pollTask(core.ActionHookContext{
		RunnerTasks:    &contexts.RunnerTaskContext{Task: task},
		ExecutionState: state,
		Requests:       requests,
		Configuration:  map[string]any{"recoveryAttempts": attempts},
		Parameters:     map[string]any{"task_id": "task-1"},
	}, claudeFinishedEventType))
	return retryCase{state: state, requests: requests}
}

func (c retryCase) assertRetries(t *testing.T, after time.Duration) {
	t.Helper()
	assert.False(t, c.state.Finished, "the run must not fail while a retry waits")
	assert.Equal(t, HookRetry, c.requests.Action)
	assert.InDelta(t, after.Seconds(), c.requests.Duration.Seconds(), 2)
}

func (c retryCase) assertFails(t *testing.T) {
	t.Helper()
	assert.Equal(t, FailedOutputChannel, c.state.Channel)
	assert.Empty(t, c.requests.Action)
}

func agentError(t *testing.T, message string, fields map[string]any) *core.RunnerTask {
	failure := map[string]any{"source": "agent", "message": message}
	for key, value := range fields {
		failure[key] = value
	}
	return failedClaudeTask(t, failure)
}

func TestPollTaskRetriesALostRunnerTwice(t *testing.T) {
	state := &contexts.ExecutionStateContext{}
	for _, interval := range []time.Duration{30 * time.Second, 2 * time.Minute} {
		pollFailedTask(t, &core.RunnerTask{State: "lost"}, state, 2).assertRetries(t, interval)
	}
	pollFailedTask(t, &core.RunnerTask{State: "lost"}, state, 2).assertFails(t)
}

func TestPollTaskWaitsForTheUsageLimit(t *testing.T) {
	limit := func(reset time.Duration) *core.RunnerTask {
		return agentError(t, "You've hit your session limit", map[string]any{"limit_resets_at": time.Now().Add(reset).Unix()})
	}
	pollFailedTask(t, limit(3*time.Hour), &contexts.ExecutionStateContext{}, 2).assertRetries(t, 3*time.Hour+time.Minute)
	pollFailedTask(t, limit(-time.Hour), &contexts.ExecutionStateContext{}, 2).assertRetries(t, 30*time.Second)

	weekly := pollFailedTask(t, limit(50*time.Hour), &contexts.ExecutionStateContext{}, 2)
	weekly.assertFails(t)
	assert.Contains(t, weekly.state.Payloads[0].(map[string]any)["data"].(map[string]any)["error"], "Retry the run after the limit resets on")

	pollFailedTask(t, agentError(t, "You've hit your session limit", nil), &contexts.ExecutionStateContext{}, 2).assertFails(t)
}

func TestPollTaskCountsTheRetriesOfTheAgent(t *testing.T) {
	overloaded := func(retries int) *core.RunnerTask {
		return agentError(t, "API Error: 529 Overloaded", map[string]any{"retries": retries})
	}
	pollFailedTask(t, overloaded(1), &contexts.ExecutionStateContext{}, 2).assertRetries(t, 2*time.Minute)
	pollFailedTask(t, overloaded(2), &contexts.ExecutionStateContext{}, 2).assertFails(t)
}

func TestPollTaskDoesNotRetryOtherFailures(t *testing.T) {
	step := func(message string) *core.RunnerTask {
		return failedClaudeTask(t, map[string]any{"source": "step", "step": "Check", "exit_code": 1, "message": message})
	}
	for name, task := range map[string]*core.RunnerTask{
		"access":      step("Resource not accessible by personal access token"),
		"failed step": step("lint failed"),
		"sign-in":     agentError(t, "API Error: 401 authentication_error", nil),
		"timeout":     {State: "failed", ErrorMessage: "execution timed out", ExitCode: intPtr(124)},
		"canceled":    {State: "canceled", ExitCode: intPtr(130)},
	} {
		t.Run(name, func(t *testing.T) {
			pollFailedTask(t, task, &contexts.ExecutionStateContext{}, 2).assertFails(t)
		})
	}
	t.Run("recovery is off", func(t *testing.T) {
		pollFailedTask(t, &core.RunnerTask{State: "lost"}, &contexts.ExecutionStateContext{}, nil).assertFails(t)
	})
	t.Run("the user cancels the run", func(t *testing.T) {
		pollFailedTask(t, &core.RunnerTask{State: "lost"}, &contexts.ExecutionStateContext{Cancelling: true}, 2).assertFails(t)
	})
}

func TestRetryTask(t *testing.T) {
	state := &contexts.ExecutionStateContext{}
	require.NoError(t, RetryTask(core.ActionHookContext{ExecutionState: state}))
	assert.True(t, state.Restarted)

	for _, state := range []*contexts.ExecutionStateContext{{Finished: true}, {Cancelling: true}} {
		require.NoError(t, RetryTask(core.ActionHookContext{ExecutionState: state}))
		assert.False(t, state.Restarted)
	}
}

func TestTheTaskShowsThatARetryWaits(t *testing.T) {
	factory := &noteFactory{}
	wait := func() {
		_, err := scheduleTaskRetry(core.ActionHookContext{
			ExecutionState: &contexts.ExecutionStateContext{},
			Requests:       &contexts.RequestContext{},
			Configuration:  map[string]any{"recoveryAttempts": 2},
			Factory:        factory,
		}, &core.RunnerTask{ID: "task-1", State: "lost"}, claudeFinishedEventType)
		require.NoError(t, err)
		assert.Contains(t, factory.headline, "The agent starts again on ")
		assert.Contains(t, factory.body, "You do not have to do anything.")
	}

	wait()
	require.NoError(t, RetryTask(core.ActionHookContext{ExecutionState: &contexts.ExecutionStateContext{}, Factory: factory}))
	assert.Empty(t, factory.headline, "the new attempt runs")

	wait()
	CancelRetry(core.ExecutionContext{Factory: factory})
	assert.Empty(t, factory.headline, "the user canceled the run")
}
