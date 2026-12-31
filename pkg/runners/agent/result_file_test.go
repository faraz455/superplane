package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/superplanehq/superplane/pkg/runners/api"
)

func TestReadTaskResultFileSizeLimit(t *testing.T) {
	const resultJSON = `{"ok":true}`
	const limit = len(resultJSON)
	padding := strings.Repeat(" \n\t", 16*1024)
	for _, tc := range []struct {
		name     string
		contents string
		tooLarge bool
	}{
		{name: "exact limit with newline", contents: resultJSON + "\n"},
		{name: "exact limit with large surrounding padding", contents: padding + resultJSON + padding},
		{name: "exact limit with Unicode padding across buffer boundary", contents: strings.Repeat(" ", 4095) + "\u2003" + resultJSON + "\u00a0"},
		{name: "extra content after padding", contents: resultJSON + padding + "0", tooLarge: true},
		{name: "internal whitespace counts", contents: `{"ok": true}`, tooLarge: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "result.json")
			require.NoError(t, os.WriteFile(path, []byte(tc.contents), 0o600))
			result, tooLarge := readTaskResultFile(path, limit, nil)
			require.Equal(t, tc.tooLarge, tooLarge)
			if tc.tooLarge {
				require.Nil(t, result)
				return
			}
			require.JSONEq(t, resultJSON, string(result))
		})
	}
}

// TestSetResultEnvRegressionPTYPath documents the production bug: runHostShellDirectives sets
// cmd.Env from the task, then runShellPTYSession calls setResultEnv. Replacing cmd.Env with
// os.Environ() dropped task variables whenever a result file path was set.
func TestSetResultEnvRegressionPTYPath(t *testing.T) {
	taskEnv, err := processEnvironment([]api.EnvironmentVariable{
		{Name: "RUNNER_TEST_ENV", Value: "from-task"},
	})
	if err != nil {
		t.Fatal(err)
	}
	shellCmd := exec.Command("true")
	shellCmd.Env = taskEnv
	setResultEnv(shellCmd, "/tmp/superplane-result-task.json")

	if !envContains(shellCmd.Env, "RUNNER_TEST_ENV=from-task") {
		t.Fatalf("task env missing after setResultEnv: %#v", shellCmd.Env)
	}
	if !envHasPrefix(shellCmd.Env, envSuperplaneResultFile+"=") {
		t.Fatalf("result file env missing: %#v", shellCmd.Env)
	}
}

func TestSetResultEnvAppendsToExistingEnv(t *testing.T) {
	cmd := exec.Command("true")
	cmd.Env = []string{"ONLY_TASK=1"}
	setResultEnv(cmd, "/var/result.json")
	if len(cmd.Env) != 2 {
		t.Fatalf("len = %d, want 2: %#v", len(cmd.Env), cmd.Env)
	}
	if cmd.Env[0] != "ONLY_TASK=1" {
		t.Fatalf("first entry = %q", cmd.Env[0])
	}
	if cmd.Env[1] != envSuperplaneResultFile+"=/var/result.json" {
		t.Fatalf("second entry = %q", cmd.Env[1])
	}
}

func TestSetResultEnvKeepsDaemonEnvironmentOutWhenUnset(t *testing.T) {
	t.Setenv("RUNNER_SETRESULTENV_PROBE", "probe-value")
	cmd := exec.Command("true")
	setResultEnv(cmd, "/tmp/result.json")
	joined := strings.Join(cmd.Env, "\n")
	if strings.Contains(joined, "RUNNER_SETRESULTENV_PROBE=") {
		t.Fatal("result file helper inherited the daemon environment")
	}
	if !strings.Contains(joined, envSuperplaneResultFile+"=/tmp/result.json") {
		t.Fatalf("expected result env: %#v", cmd.Env)
	}
}

func TestSetResultEnvNoopOnEmptyPath(t *testing.T) {
	cmd := exec.Command("true")
	cmd.Env = []string{"KEEP=1"}
	setResultEnv(cmd, "  ")
	if len(cmd.Env) != 1 || cmd.Env[0] != "KEEP=1" {
		t.Fatalf("cmd.Env = %#v", cmd.Env)
	}
}

func TestApplyCmdEnvArgvAndPipePaths(t *testing.T) {
	taskEnv, err := processEnvironment([]api.EnvironmentVariable{
		{Name: "COMMIT_AUTHOR", Value: "alice@example.com"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("true")
	applyCmdEnv(cmd, taskEnv, "/data/result.json")

	if !envContains(cmd.Env, "COMMIT_AUTHOR=alice@example.com") {
		t.Fatalf("task env missing: %#v", cmd.Env)
	}
	if !envContains(cmd.Env, envSuperplaneResultFile+"=/data/result.json") {
		t.Fatalf("result env missing: %#v", cmd.Env)
	}
}

func envContains(env []string, want string) bool {
	for _, pair := range env {
		if pair == want {
			return true
		}
	}
	return false
}

func envHasPrefix(env []string, prefix string) bool {
	for _, pair := range env {
		if strings.HasPrefix(pair, prefix) {
			return true
		}
	}
	return false
}

func TestReadTaskResultFileDropsTurnsBeforeItRejectsTheResult(t *testing.T) {
	turns := `[{"turn":1,"tools":[{"text":"` + strings.Repeat("c", 2000) + `"}]}]`
	result := `{"result":"done","total_cost_usd":1.25,"modelCallOutcomes":[{"model":"m"}],"telemetry":{"prompts":[` +
		`{"name":"a","telemetry":{"num_turns":1,"turns":` + turns + `}},{"name":"b","telemetry":{"num_turns":12345678901234567,"turns":` + turns + `}}]}}`
	path := filepath.Join(t.TempDir(), "result.json")
	if err := os.WriteFile(path, []byte(result), 0o600); err != nil {
		t.Fatal(err)
	}

	small, tooLarge := readTaskResultFile(path, 1000, nil)
	want := `{"modelCallOutcomes":[{"model":"m"}],"result":"done","telemetry":{"prompts":[` +
		`{"name":"a","telemetry":{"num_turns":1,"turns":[]}},{"name":"b","telemetry":{"num_turns":12345678901234567,"turns":[]}}]},"total_cost_usd":1.25}`
	if tooLarge || string(small) != want {
		t.Fatalf("tooLarge = %v, result = %s", tooLarge, small)
	}
	if full, tooLarge := readTaskResultFile(path, 10_000, nil); tooLarge || string(full) != result {
		t.Fatalf("a result within the limit changed: %s", full)
	}
	if _, tooLarge := readTaskResultFile(path, 100, nil); !tooLarge {
		t.Fatal("a result that is still too large must be rejected")
	}
}
