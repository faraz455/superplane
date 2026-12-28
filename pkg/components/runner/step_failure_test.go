package runner

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runRecordedStep(t *testing.T, script, result string, env ...string) (output string, taskResult map[string]any, err error) {
	t.Helper()
	taskDir := t.TempDir()
	resultFile := filepath.Join(taskDir, "result.json")
	if result != "" {
		require.NoError(t, os.WriteFile(resultFile, []byte(result), 0o600))
	}
	commands, files := RecordStepFailures([]TaskCommand{{
		Name:    "Run the tests",
		Command: WrapAgentStepCommand(script),
		Kind:    LiveLogKindBash,
	}}, []TaskFile{LLMUsageTaskFile(), ActivityStreamTaskFile(), RunnerCredentialFile()}, StepRecovery{})
	for _, file := range files {
		path := filepath.Join(taskDir, file.Path)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte(file.Content), 0o600))
	}

	cmd := exec.Command("bash", "--noprofile", "--norc", "-c", commands[0].Command)
	cmd.Env = append(append(os.Environ(),
		"SUPERPLANE_TASK_DIR="+taskDir,
		"SUPERPLANE_RESULT_FILE="+resultFile,
	), env...)
	raw, err := cmd.CombinedOutput()
	content, readErr := os.ReadFile(resultFile)
	if readErr == nil {
		require.NoError(t, json.Unmarshal(content, &taskResult))
	}
	return string(raw), taskResult, err
}

func TestRecordStepFailuresSavesTheErrorOutput(t *testing.T) {
	output, result, err := runRecordedStep(t,
		`echo "progress"; printf '\033[31mfatal: TOKEN=s3cr3t-value refused\033[0m\n' >&2; (exit 7)`,
		`{"type":"result","result":"Done."}`, "MY_TOKEN=s3cr3t-value")

	var exitErr *exec.ExitError
	require.ErrorAs(t, err, &exitErr)
	assert.Equal(t, 7, exitErr.ExitCode())
	assert.Contains(t, output, "progress")
	assert.Contains(t, output, "refused", "the error output stays in the live log")
	assert.Equal(t, "Done.", result["result"], "the result of an earlier prompt stays")
	assert.Equal(t, map[string]any{
		"source": "step", "step": "Run the tests", "exit_code": float64(7),
		"message": "fatal: TOKEN=[REDACTED] refused",
	}, result["failure"])
}

func TestRecordStepFailuresLeavesAPassedStepAlone(t *testing.T) {
	output, result, err := runRecordedStep(t, `echo "warning" >&2`, "")

	require.NoError(t, err)
	assert.Contains(t, output, "warning")
	assert.Nil(t, result)
}

func TestRecordStepFailuresDoesNotWaitForABackgroundProcess(t *testing.T) {
	_, result, err := runRecordedStep(t, `sleep 20 >/dev/null & echo "no server" >&2; (exit 1)`, "")

	require.Error(t, err)
	assert.Equal(t, "no server", result["failure"].(map[string]any)["message"])
}

func TestRecordStepFailuresKeepsPromptsAndUnwrappedCommands(t *testing.T) {
	commands := []TaskCommand{
		{Name: "Prepare", Command: "set -e\nprepare", Kind: LiveLogKindSetup},
		{Name: "Prompt", Command: WrapAgentStepCommand("node run.js"), Kind: LiveLogKindPrompt},
	}
	recorded, files := RecordStepFailures(commands, nil, StepRecovery{})

	assert.Equal(t, commands, recorded)
	assert.Equal(t, []TaskFile{StepFailureTaskFile()}, files)
}
