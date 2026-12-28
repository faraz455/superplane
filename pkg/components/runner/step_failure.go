package runner

import (
	_ "embed"
	"fmt"
	"strconv"
	"strings"
)

//go:embed step_failure.js
var stepFailureScript string

func StepFailureTaskFile() TaskFile {
	return TaskFile{Path: "step_failure.js", Content: stepFailureScript, Mode: "0644"}
}

// StepRecovery lets the agent fix a failed step in the session that it
// already has.
type StepRecovery struct {
	// Attempts is how many times the agent can try for each step.
	Attempts int
	// PromptCommand continues the session with the prompt file.
	PromptCommand func(promptName string) string
}

const recoveryPromptName = "recovery.txt"

// EnvRecoveryAttempts tells the agent script how many times it can continue
// its session after a temporary provider error.
const EnvRecoveryAttempts = "SUPERPLANE_RECOVERY_ATTEMPTS"

func AttachRecoveryAttempts(environment []TaskEnvironmentVariable, attempts int) []TaskEnvironmentVariable {
	if attempts <= 0 {
		return environment
	}
	return upsertEnvironment(environment, EnvRecoveryAttempts, strconv.Itoa(attempts))
}

// RecordStepFailures makes each command that is not a prompt save its exit
// code and the end of its error output in the task result when it fails.
// Without this, SuperPlane only knows the exit code. Each command moves to a
// task file, because it ends with a top-level return.
//
// With recovery, a command after a prompt gives its failure to the agent and
// runs again.
//
// Only commands from WrapAgentStepCommand are recorded. The other commands
// depend on errexit, which a status handler turns off.
func RecordStepFailures(commands []TaskCommand, files []TaskFile, recovery StepRecovery) ([]TaskCommand, []TaskFile) {
	recorded := make([]TaskCommand, len(commands))
	afterPrompt := false
	for i, command := range commands {
		recorded[i] = command
		if command.Kind == LiveLogKindPrompt {
			afterPrompt = true
			continue
		}
		if !strings.HasPrefix(command.Command, agentStepPrologue) {
			continue
		}
		path := fmt.Sprintf("commands/%02d.sh", i+1)
		files = append(files, TaskFile{Path: path, Content: command.Command, Mode: "0644"})
		recorded[i].Command = recordedStepCommand(command.Name, path)
		if afterPrompt && recovery.Attempts > 0 {
			recorded[i].Command = recoveredStepCommand(recorded[i].Command, command.Preview, recovery)
		}
		recorded[i].Command += "\n" + stepStatusCommand
	}
	return recorded, append(files, StepFailureTaskFile())
}

const stepStatusCommand = `if [ "$_sp_step_status" -ne 0 ]; then
  return "$_sp_step_status" 2>/dev/null || exit "$_sp_step_status"
fi`

// recordedStepCommand copies the error output to a file and still shows it in
// the live log. It waits for the copy to end, so the last lines are not lost.
// A process that the step left in the background can keep the copy open, so
// the wait has a limit.
func recordedStepCommand(name, path string) string {
	return `_sp_step_log="$SUPERPLANE_TASK_DIR/step_errors.log"
_sp_step_status=0
rm -f "$_sp_step_log" "$_sp_step_log.done"
source "$SUPERPLANE_TASK_DIR/` + path + `" 2> >(tee "$_sp_step_log" >&2; : >"$_sp_step_log.done") || _sp_step_status=$?
for _sp_step_wait in 1 2 3 4 5 6 7 8 9 10; do
  if [ -e "$_sp_step_log.done" ]; then break; fi
  sleep 0.1
done
if [ "$_sp_step_status" -ne 0 ]; then
  node "$SUPERPLANE_TASK_DIR/step_failure.js" record ` + ShellSingleQuote(name) + ` "$_sp_step_status" "$_sp_step_log" || true
fi`
}

// recoveredStepCommand stops when the step passes, when the agent cannot fix
// the failure, or when the agent itself fails. In the last case the task
// result holds the failure of the agent.
func recoveredStepCommand(step, script string, recovery StepRecovery) string {
	prompt := `"$SUPERPLANE_TASK_DIR/prompts/` + recoveryPromptName + `"`
	return `_sp_step_dir="$PWD"
_sp_step_attempt=0
while :; do
cd "$_sp_step_dir"
` + step + `
if [ "$_sp_step_status" -eq 0 ] || [ "$_sp_step_attempt" -ge ` + fmt.Sprint(recovery.Attempts) + ` ]; then break; fi
if ! node "$SUPERPLANE_TASK_DIR/step_failure.js" prompt ` + ShellSingleQuote(script) + ` >` + prompt + `; then break; fi
_sp_step_attempt=$((_sp_step_attempt + 1))
echo "The step failed. The agent gets the error to fix it (attempt $_sp_step_attempt of ` + fmt.Sprint(recovery.Attempts) + `)."
if ! (
` + WithTaskBinOnPath(recovery.PromptCommand(recoveryPromptName)) + `
); then break; fi
done`
}
