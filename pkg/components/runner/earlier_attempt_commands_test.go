package runner

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/superplanehq/superplane/pkg/core"
	"github.com/superplanehq/superplane/test/support/contexts"
)

func TestPollTaskRemembersWhyTheAttemptFailed(t *testing.T) {
	poll := func(task *core.RunnerTask, attempts any) (string, error) {
		state := &contexts.ExecutionStateContext{}
		pollFailedTask(t, task, state, attempts)
		return state.GetKV(executionKVAttemptFailure)
	}
	failure := func(message string) *core.RunnerTask {
		return failedClaudeTask(t, map[string]any{"source": "step", "step": "Check", "exit_code": 1, "message": message})
	}

	stored, err := poll(failure("lint failed"), 2)
	require.NoError(t, err)
	assert.Contains(t, stored, "lint failed")

	stored, err = poll(failure(strings.Repeat("ä€", 5000)), 2)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(stored), maxAttemptFailureBytes)

	_, err = poll(failure("lint failed"), 0)
	require.Error(t, err, "nothing changes without recovery")
}

// The clone of the runner is shallow, the default branch moved on, and the
// push check is active.
func TestContinueBranchCommandsWorkInTheRunnerClone(t *testing.T) {
	script := `set -euo pipefail
cd "$1"
export HOME="$1" GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=Person GIT_AUTHOR_EMAIL=person@example.com GIT_COMMITTER_NAME=Person GIT_COMMITTER_EMAIL=person@example.com
save() { echo "$1" > "$1.txt"; git add -A; git commit -q -m "$1"; }
git init -q --bare -b main remote.git
git clone -q "file://$1/remote.git" first 2>/dev/null
cd first
git checkout -q -b main
save one; save two; git push -q origin main
git checkout -q -b feature/search; save earlier-work; git push -q origin feature/search
git checkout -q main; save three; save four; git push -q origin main
cd ..
git clone -q --depth 1 "file://$1/remote.git" repo
cd repo
` + FactoryRepoCommitSetup() + `
` + continueBranchCommands("feature/search") + `
save later-work
git push -q origin feature/search
git log --format=%s origin/feature/search
ls`
	output, err := exec.Command("bash", "-c", script, "test", t.TempDir()).CombinedOutput()
	require.NoError(t, err, string(output))
	for _, name := range []string{"earlier-work", "later-work", "four"} {
		assert.Contains(t, string(output), name+".txt")
	}
}
