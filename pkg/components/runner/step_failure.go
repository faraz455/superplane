package runner

import (
	_ "embed"
	"fmt"
	"strings"
)

//go:embed step_failure.js
var stepFailureScript string

func StepFailureTaskFile() TaskFile {
	return TaskFile{Path: "step_failure.js", Content: stepFailureScript, Mode: "0644"}
}

// RecordStepFailures makes each command that is not a prompt save its exit
// code and the end of its error output in the task result when it fails.
// Without this, SuperPlane only knows the exit code. Each command moves to a
// task file, because it ends with a top-level return.
//
// Only commands from WrapAgentStepCommand are recorded. The other commands
// depend on errexit, which a status handler turns off.
func RecordStepFailures(commands []TaskCommand, files []TaskFile) ([]TaskCommand, []TaskFile) {
	recorded := make([]TaskCommand, len(commands))
	for i, command := range commands {
		recorded[i] = command
		if command.Kind == LiveLogKindPrompt || !strings.HasPrefix(command.Command, agentStepPrologue) {
			continue
		}
		path := fmt.Sprintf("commands/%02d.sh", i+1)
		files = append(files, TaskFile{Path: path, Content: command.Command, Mode: "0644"})
		recorded[i].Command = recordedStepCommand(command.Name, path)
	}
	return recorded, append(files, StepFailureTaskFile())
}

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
  return "$_sp_step_status" 2>/dev/null || exit "$_sp_step_status"
fi`
}
