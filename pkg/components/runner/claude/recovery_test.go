package claude

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/superplanehq/superplane/pkg/components/runner"
	"github.com/superplanehq/superplane/pkg/core"
	"github.com/superplanehq/superplane/test/support/contexts"
)

type taskRun struct {
	dir    string
	output string
	err    error
}

func (r taskRun) read(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(r.dir, name))
	require.NoError(t, err, r.output)
	return string(content)
}

func (r taskRun) failure(t *testing.T) map[string]any {
	t.Helper()
	var result struct {
		Failure map[string]any `json:"failure"`
	}
	require.NoError(t, json.Unmarshal([]byte(r.read(t, "result.json")), &result))
	return result.Failure
}

// runTaskWithFakeCLI runs the commands that Execute sends to a runner in one
// shell, as the runner does. The fake CLI adds its arguments to claude-calls
// and then runs cli.
func runTaskWithFakeCLI(t *testing.T, cli string, config map[string]any, env ...string) taskRun {
	t.Helper()
	config["machineType"] = testRunnerMachineType
	config["credentials"] = map[string]any{"source": runner.CredentialsSourceSecret, "secret": map[string]any{"secret": "anthropic", "key": "api_key"}}
	tasks := &contexts.RunnerTaskContext{}
	require.NoError(t, (&RunClaudeCode{}).Execute(core.ExecutionContext{
		OrganizationID: uuid.NewString(),
		BaseURL:        "http://127.0.0.1:1",
		RunnerTasks:    tasks,
		Configuration:  config,
		HTTP:           &contexts.HTTPContext{},
		Secrets:        &contexts.SecretsContext{Values: map[string][]byte{"anthropic/api_key": []byte("sk-test-key")}},
		Webhook:        &contexts.NodeWebhookContext{},
		ExecutionState: &contexts.ExecutionStateContext{KVs: map[string]string{}},
		Requests:       &contexts.RequestContext{},
	}))
	var request createTaskRequest
	require.NoError(t, json.Unmarshal(tasks.Payload, &request))

	run := taskRun{dir: t.TempDir()}
	write := func(name, content string, mode os.FileMode) {
		path := filepath.Join(run.dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte(content), mode))
	}
	for _, file := range request.Files {
		write(file.Path, file.Content, 0o600)
	}
	write("bin/claude", "#!/bin/bash\n[ \"$1\" != --version ] || exit 0\nprintf '%s\\n' \"--- call\" \"$@\" >>\"$SUPERPLANE_TASK_DIR/claude-calls\"\n"+cli+"\n", 0o700)
	driver := "shopt -s expand_aliases; alias exit=return\n"
	for i, command := range request.Commands {
		name := fmt.Sprintf("driver/%d.sh", i)
		// The runner makes each command fail fast in the same way.
		write(name, `set +e
trap 'trap - ERR RETURN; set +e' RETURN
trap '_sp_runner_err=$?; trap - ERR; set +e; return "$_sp_runner_err"' ERR
set -e
`+command.Command+`
trap - ERR RETURN
set +e
`, 0o600)
		driver += fmt.Sprintf("source \"$SUPERPLANE_TASK_DIR/%s\"; status=$?; set +e; [ $status -eq 0 ] || builtin exit $status\n", name)
	}
	write("driver.sh", driver, 0o600)

	cmd := exec.Command("bash", "--noprofile", "--norc", filepath.Join(run.dir, "driver.sh"))
	cmd.Dir = run.dir
	cmd.Env = append(append(os.Environ(),
		"PATH="+filepath.Join(run.dir, "bin")+":"+os.Getenv("PATH"),
		"SUPERPLANE_TASK_DIR="+run.dir,
		"SUPERPLANE_RESULT_FILE="+filepath.Join(run.dir, "result.json"),
	), env...)
	output, err := cmd.CombinedOutput()
	run.output, run.err = string(output), err
	return run
}

const claudeSuccess = `echo '{"type":"result","is_error":false,"session_id":"session-1","result":"Done."}'`

func recoverySteps(check string) map[string]any {
	return map[string]any{
		"recoveryAttempts": 2,
		"steps": []map[string]any{
			{"name": "Before", "type": "bash", "command": "echo before"},
			{"name": "Implement", "type": "prompt", "prompt": "Do the task."},
			{"name": "Check", "type": "bash", "command": check},
			{"name": "After", "type": "bash", "command": "echo everything-passed"},
		},
	}
}

func TestClaudeFixesAFailedStepInTheSameSession(t *testing.T) {
	// The second call, which is the recovery, makes the check pass.
	cli := `[ "$(grep -c -- '--- call' "$SUPERPLANE_TASK_DIR/claude-calls")" -lt 2 ] || touch "$SUPERPLANE_TASK_DIR/fixed"
` + claudeSuccess
	run := runTaskWithFakeCLI(t, cli, recoverySteps(`if [ ! -f "$SUPERPLANE_TASK_DIR/fixed" ]; then echo "lint: unused variable" >&2; exit 4; fi`))

	require.NoError(t, run.err, run.output)
	assert.Contains(t, run.output, "everything-passed")
	calls := strings.Split(run.read(t, "claude-calls"), "--- call\n")[1:]
	require.Len(t, calls, 2)
	assert.NotContains(t, calls[0], "--resume")
	assert.Contains(t, calls[1], "--resume\nsession-1\n")
	assert.Contains(t, calls[1], `The step "Check" of this run failed with exit code 4.`)
	assert.Contains(t, calls[1], "lint: unused variable")
	assert.Nil(t, run.failure(t), "a fixed step leaves no failure")
}

func TestClaudeStopsAfterTheRecoveryAttempts(t *testing.T) {
	run := runTaskWithFakeCLI(t, claudeSuccess, recoverySteps(`echo "still broken" >&2; exit 4`))

	var exitErr *exec.ExitError
	require.ErrorAs(t, run.err, &exitErr)
	assert.Equal(t, 4, exitErr.ExitCode())
	assert.Equal(t, 3, strings.Count(run.read(t, "claude-calls"), "--- call"))
	assert.NotContains(t, run.output, "everything-passed")
	assert.Equal(t, "still broken", run.failure(t)["message"])
}

func TestClaudeDoesNotTryToFixWhatOnlyAPersonCanFix(t *testing.T) {
	run := runTaskWithFakeCLI(t, claudeSuccess, recoverySteps(`echo "Resource not accessible. A retry will not help." >&2; exit 1`))

	require.Error(t, run.err)
	assert.Equal(t, 1, strings.Count(run.read(t, "claude-calls"), "--- call"))
	assert.Contains(t, run.failure(t)["message"], "Resource not accessible")
}

func TestClaudeDoesNotFixAStepBeforeTheFirstPrompt(t *testing.T) {
	config := recoverySteps("true")
	config["steps"].([]map[string]any)[0]["command"] = `echo "no access" >&2; exit 5`
	run := runTaskWithFakeCLI(t, claudeSuccess, config)

	require.Error(t, run.err)
	assert.NoFileExists(t, filepath.Join(run.dir, "claude-calls"))
	assert.Equal(t, "no access", run.failure(t)["message"])
}

func TestClaudeReportsItsOwnFailureDuringRecovery(t *testing.T) {
	cli := `if [ "$(grep -c -- '--- call' "$SUPERPLANE_TASK_DIR/claude-calls")" -ge 2 ]; then
  echo '{"type":"result","is_error":true,"session_id":"session-1","result":"You have hit your session limit"}'; exit 1
fi
` + claudeSuccess
	run := runTaskWithFakeCLI(t, cli, recoverySteps(`echo broken >&2; exit 4`))

	require.Error(t, run.err)
	assert.Equal(t, 2, strings.Count(run.read(t, "claude-calls"), "--- call"))
	assert.Equal(t, "You have hit your session limit", run.failure(t)["message"])
}

func TestRecoveryIsOffByDefault(t *testing.T) {
	config := recoverySteps(`echo broken >&2; exit 4`)
	delete(config, "recoveryAttempts")
	run := runTaskWithFakeCLI(t, claudeSuccess, config)

	require.Error(t, run.err)
	assert.Equal(t, 1, strings.Count(run.read(t, "claude-calls"), "--- call"))
}

func TestRecoveryAttemptsHaveALimit(t *testing.T) {
	for attempts, valid := range map[int]bool{-1: false, 0: true, 5: true, 6: false} {
		prompt := "hello"
		err := validateRunClaudeCodeSpec(RunClaudeCodeSpec{
			MachineType: testRunnerMachineType, RecoveryAttempts: attempts,
			Steps:       []ClaudeCodeStep{{Name: "Hello", Type: "prompt", Prompt: &prompt}},
			Credentials: runner.AgentCredentials{Source: runner.CredentialsSourceSubscription},
		})
		assert.Equal(t, valid, err == nil, "attempts %d: %v", attempts, err)
	}
}

func TestClaudeContinuesItsSessionAfterATemporaryProviderError(t *testing.T) {
	cli := `if [ "$(grep -c -- '--- call' "$SUPERPLANE_TASK_DIR/claude-calls")" -lt 3 ]; then
  echo '{"type":"result","is_error":true,"session_id":"session-1","result":"API Error: 529 Overloaded"}'; exit 1
fi
` + claudeSuccess
	run := runTaskWithFakeCLI(t, cli, recoverySteps("true"), "SUPERPLANE_RECOVERY_DELAY_MS=10", "SUPERPLANE_RECOVERY_ATTEMPTS=2")

	require.NoError(t, run.err, run.output)
	calls := strings.Split(run.read(t, "claude-calls"), "--- call\n")[1:]
	require.Len(t, calls, 3)
	assert.Contains(t, calls[0], "Do the task.")
	for _, call := range calls[1:] {
		assert.Contains(t, call, "--resume\nsession-1\n")
		assert.Contains(t, call, "Continue from where you stopped.")
		assert.NotContains(t, call, "Do the task.")
	}
	assert.Nil(t, run.failure(t))
}

func TestClaudeSendsALaterPromptAgainAfterATemporaryProviderError(t *testing.T) {
	cli := `if [ "$(grep -c -- '--- call' "$SUPERPLANE_TASK_DIR/claude-calls")" -eq 2 ]; then
  echo '{"type":"result","is_error":true,"session_id":"session-1","result":"API Error: 529 Overloaded"}'; exit 1
fi
` + claudeSuccess
	config := recoverySteps("true")
	config["steps"] = append(config["steps"].([]map[string]any), map[string]any{"name": "Verify", "type": "prompt", "prompt": "Verify the work."})
	run := runTaskWithFakeCLI(t, cli, config, "SUPERPLANE_RECOVERY_DELAY_MS=10", "SUPERPLANE_RECOVERY_ATTEMPTS=2")

	require.NoError(t, run.err, run.output)
	calls := strings.Split(run.read(t, "claude-calls"), "--- call\n")[1:]
	require.Len(t, calls, 3)
	assert.Contains(t, calls[2], "Continue from where you stopped.")
	assert.Contains(t, calls[2], "Verify the work.")
}

func TestClaudeStartsThePromptAgainWithoutASession(t *testing.T) {
	cli := `if [ "$(grep -c -- '--- call' "$SUPERPLANE_TASK_DIR/claude-calls")" -lt 2 ]; then echo "connection error" >&2; exit 1; fi
` + claudeSuccess
	run := runTaskWithFakeCLI(t, cli, recoverySteps("true"), "SUPERPLANE_RECOVERY_DELAY_MS=10", "SUPERPLANE_RECOVERY_ATTEMPTS=2")

	require.NoError(t, run.err, run.output)
	calls := strings.Split(run.read(t, "claude-calls"), "--- call\n")[1:]
	require.Len(t, calls, 2)
	assert.NotContains(t, calls[1], "--resume")
	assert.Contains(t, calls[1], "Do the task.")
}

func TestClaudeStopsAtOnceWhenAPauseDoesNotHelp(t *testing.T) {
	for name, cli := range map[string]string{
		"usage limit": `echo '{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":1798477200}}'
echo '{"type":"result","is_error":true,"session_id":"s","result":"Rate limit reached"}'; exit 1`,
		"sign-in":     `echo '{"type":"result","is_error":true,"session_id":"s","result":"API Error: 401 authentication_error"}'; exit 1`,
		"other error": `echo '{"type":"result","is_error":true,"session_id":"s","result":"Something else"}'; exit 1`,
	} {
		t.Run(name, func(t *testing.T) {
			run := runTaskWithFakeCLI(t, cli, recoverySteps("true"), "SUPERPLANE_RECOVERY_DELAY_MS=10", "SUPERPLANE_RECOVERY_ATTEMPTS=2")
			require.Error(t, run.err)
			assert.Equal(t, 1, strings.Count(run.read(t, "claude-calls"), "--- call"))
			assert.NotContains(t, run.failure(t), "retries")
		})
	}
}

func TestClaudeReportsHowOftenItContinued(t *testing.T) {
	run := runTaskWithFakeCLI(t, `echo '{"type":"result","is_error":true,"session_id":"s","result":"API Error: 529 Overloaded"}'; exit 1`,
		recoverySteps("true"), "SUPERPLANE_RECOVERY_DELAY_MS=10", "SUPERPLANE_RECOVERY_ATTEMPTS=2")

	require.Error(t, run.err)
	assert.Equal(t, 3, strings.Count(run.read(t, "claude-calls"), "--- call"))
	assert.Equal(t, float64(2), run.failure(t)["retries"])
}

func TestExecuteTellsTheAgentHowOftenItCanRecover(t *testing.T) {
	tasks := &contexts.RunnerTaskContext{}
	config := recoverySteps("true")
	config["machineType"] = testRunnerMachineType
	config["credentials"] = map[string]any{"source": runner.CredentialsSourceSecret, "secret": map[string]any{"secret": "anthropic", "key": "api_key"}}
	require.NoError(t, (&RunClaudeCode{}).Execute(core.ExecutionContext{
		OrganizationID: uuid.NewString(), RunnerTasks: tasks, Configuration: config, HTTP: &contexts.HTTPContext{},
		Secrets:        &contexts.SecretsContext{Values: map[string][]byte{"anthropic/api_key": []byte("sk-test-key")}},
		Webhook:        &contexts.NodeWebhookContext{},
		ExecutionState: &contexts.ExecutionStateContext{}, Requests: &contexts.RequestContext{},
	}))
	var request createTaskRequest
	require.NoError(t, json.Unmarshal(tasks.Payload, &request))
	assert.Equal(t, "2", requireEnvironmentValue(t, request.Environment, runner.EnvRecoveryAttempts))
}
