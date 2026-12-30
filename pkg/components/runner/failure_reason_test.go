package runner

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/superplanehq/superplane/pkg/core"
	"github.com/superplanehq/superplane/pkg/runners/api"
	"github.com/superplanehq/superplane/test/support/contexts"
)

func failedClaudeTask(t *testing.T, failure map[string]any) *core.RunnerTask {
	t.Helper()
	result, err := json.Marshal(map[string]any{"type": "result", "result": "private text", "failure": failure})
	require.NoError(t, err)
	return &core.RunnerTask{ID: "task-1", State: "failed", ExitCode: intPtr(1), ErrorMessage: "exit code 1", Result: result}
}

func TestTaskFailureReason(t *testing.T) {
	agent := func(message string) map[string]any {
		return map[string]any{"source": "agent", "exit_code": 1, "message": message}
	}
	step := func(message string) map[string]any {
		return map[string]any{"source": "step", "step": "Check pull requests", "exit_code": 1, "message": message}
	}
	for _, tc := range []struct {
		name    string
		failure map[string]any
		kind    failureKind
		advice  string
	}{
		{"token without pull request access", step("GitHub refused: Resource not accessible by personal access token"), failureAccess, "Pull requests: Read and write"},
		{"git push without access", step("remote: Permission to acme/api.git denied to user."), failureAccess, "Contents: Read and write"},
		{"no credential for git", step("fatal: could not read Username for 'https://github.com': terminal prompts disabled"), failureAccess, "GitHub token"},
		{"expired token", step("Bad credentials"), failureAccess, "GitHub token"},
		{"network", step("fatal: unable to access: Could not resolve host: github.com"), failureTemporary, "Retry the run"},
		{"tests that mention a server error", step("expected 200, got 503\nTestTimeout failed"), failureStep, "agent logs"},
		{"evidence of the agent that names a network error", step("These requirements failed:\n- Login: connection refused, returned error: 403\nFix the cause, run the affected checks again, and call report_verification with all results."), failureStep, "agent logs"},
		{"usage limit text", agent("You've hit your session limit · resets 3pm"), failureUsageLimit, "after the limit resets"},
		{"rejected sign-in", agent("API Error: 401 authentication_error"), failureSignIn, "Reconnect Claude"},
		{"overloaded", agent("API Error: 529 Overloaded"), failureTemporary, "Retry the run"},
		{"unknown agent error", agent("Something else"), failureOther, "agent logs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reason := taskFailureReason(failedClaudeTask(t, tc.failure), claudeFinishedEventType, nil)
			require.NotNil(t, reason)
			assert.Equal(t, tc.kind, reason.Kind)
			assert.Contains(t, reason.Message(), tc.failure["message"])
			assert.Contains(t, reason.Message(), tc.advice)
			assert.NotContains(t, reason.SafeMessage(), tc.failure["message"])
			assert.Contains(t, reason.SafeMessage(), tc.advice)
			assert.NotContains(t, reason.Message(), "private text")
		})
	}
}

func TestTaskFailureReasonOfABlockedTask(t *testing.T) {
	reason := taskFailureReason(failedClaudeTask(t, map[string]any{
		"source": "step", "step": "Check outcome", "exit_code": 1,
		"message": "The task is blocked. The payment service answers: connection refused.\nAdd its address.\nA retry will not help. Report this failure to the user.",
	}), claudeFinishedEventType, nil)

	assert.Equal(t, failureStep, reason.Kind, "the task must not start again on its own")
	assert.Equal(t, "The agent cannot complete this task.\nThe payment service answers: connection refused.\nAdd its address.\nSolve the cause, then retry the run.", reason.Message())
}

func TestTaskFailureReasonGivesTheTimeWhenTheUsageLimitResets(t *testing.T) {
	reason := taskFailureReason(failedClaudeTask(t, map[string]any{
		"source": "agent", "message": "Limit reached", "limit_resets_at": 1798477200,
	}), claudeFinishedEventType, nil)

	assert.Equal(t, failureUsageLimit, reason.Kind)
	assert.Equal(t, int64(1798477200), reason.ResetsAt.Unix())
	assert.Contains(t, reason.Message(), "resets on 28 December at 17:00 UTC")
}

func TestTaskFailureReasonWithoutARecordedCause(t *testing.T) {
	lost := taskFailureReason(&core.RunnerTask{State: "lost"}, claudeFinishedEventType, nil)
	assert.Equal(t, failureRunnerLost, lost.Kind)

	timeout := taskFailureReason(&core.RunnerTask{State: "failed", ErrorMessage: "execution timed out"}, claudeFinishedEventType,
		map[string]any{"executionTimeoutSeconds": 3600})
	assert.Equal(t, failureTimeout, timeout.Kind)
	assert.Contains(t, timeout.Message(), "60 minutes")

	connection := taskFailureReason(&core.RunnerTask{State: "failed", ErrorMessage: api.CredentialRenewalError}, claudeFinishedEventType, nil)
	assert.Equal(t, failureTemporary, connection.Kind)

	unknown := taskFailureReason(&core.RunnerTask{State: "failed", ErrorMessage: "exit code 128"}, claudeFinishedEventType, nil)
	assert.Equal(t, failureOther, unknown.Kind)
	assert.Contains(t, unknown.Message(), "exit code 128")

	assert.Nil(t, taskFailureReason(&core.RunnerTask{State: "failed"}, "runnerCodex.finished", nil))
	assert.Nil(t, taskFailureReason(&core.RunnerTask{State: "canceled"}, claudeFinishedEventType, nil))
}

func TestTaskFailureReasonKeepsTheEndOfALongOutput(t *testing.T) {
	reason := taskFailureReason(failedClaudeTask(t, map[string]any{
		"source": "step", "step": "Test", "message": strings.Repeat("noise\n", 1000) + "the cause",
	}), claudeFinishedEventType, nil)

	assert.LessOrEqual(t, len([]rune(reason.Detail)), maxFailureDetailRunes+1)
	assert.True(t, strings.HasSuffix(reason.Detail, "the cause"))
}

func TestPollTaskShowsTheClaudeFailure(t *testing.T) {
	for _, tc := range []struct {
		name     string
		analysis bool
	}{{"implementation", false}, {"planning keeps the task output private", true}} {
		t.Run(tc.name, func(t *testing.T) {
			state := &contexts.ExecutionStateContext{KVs: map[string]string{}}
			if tc.analysis {
				markAnalysisSession(state)
			}
			require.NoError(t, pollTask(core.ActionHookContext{
				RunnerTasks: &contexts.RunnerTaskContext{Task: failedClaudeTask(t, map[string]any{
					"source": "agent", "message": "API Error: 529 Overloaded secret-plan",
				})},
				ExecutionState: state,
				Parameters:     map[string]any{"task_id": "task-1"},
			}, claudeFinishedEventType))

			assert.Equal(t, FailedOutputChannel, state.Channel)
			payload := state.Payloads[0].(map[string]any)["data"].(map[string]any)
			assert.Contains(t, payload["error"], "Claude was temporarily not available.")
			if tc.analysis {
				assert.NotContains(t, payload["error"], "secret-plan")
			} else {
				assert.Contains(t, payload["error"], "secret-plan")
			}
		})
	}
}
