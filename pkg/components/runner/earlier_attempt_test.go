package runner_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/superplanehq/superplane/pkg/components/runner"
	"github.com/superplanehq/superplane/pkg/core"
	"github.com/superplanehq/superplane/pkg/database"
	"github.com/superplanehq/superplane/pkg/models"
	"github.com/superplanehq/superplane/test/support"
)

type attemptFixture struct {
	t       *testing.T
	r       *support.ResourceRegistry
	factory *models.Factory
	order   *models.FactoryWorkOrder
	canvas  *models.Canvas
}

func newAttemptFixture(t *testing.T) attemptFixture {
	r := support.Setup(t)
	db := database.DB(t.Context())
	factory, err := models.CreateFactory(db, r.Organization.ID, support.RandomName("factory"), "", "")
	require.NoError(t, err)
	order, err := factory.CreateWorkOrder(db, "Implement", "", &r.User, nil, nil)
	require.NoError(t, err)
	canvas, _ := support.CreateCanvas(t, r.Organization.ID, r.User, []models.CanvasNode{{NodeID: "agent", Type: models.NodeTypeComponent}}, nil)
	require.NoError(t, db.Model(canvas).Update("factory_id", factory.ID).Error)
	return attemptFixture{t: t, r: r, factory: factory, order: order, canvas: canvas}
}

func (f attemptFixture) startAttempt() runner.RunnerScope {
	f.t.Helper()
	db := database.DB(f.t.Context())
	event := support.EmitCanvasEventForNode(f.t, f.canvas.ID, "agent", "default", nil)
	run, err := models.FindOrCreateCanvasRunForRootEventInTransaction(db, event)
	require.NoError(f.t, err)
	execution := support.CreateCanvasNodeExecution(f.t, f.canvas.ID, "agent", event.ID, event.ID)
	require.NoError(f.t, db.Model(execution).Update("run_id", run.ID).Error)
	line, err := f.factory.CreateLine(db, support.RandomName("line"), nil)
	require.NoError(f.t, err)
	dispatch := support.CreateFactoryLineDispatch(f.t, f.r.Organization.ID, f.factory.ID, f.order.ID, line.ID, line.Name, nil)
	require.NoError(f.t, db.Create(&models.FactoryWorkOrderExecution{
		ID: uuid.New(), OrganizationID: f.r.Organization.ID, FactoryID: f.factory.ID, WorkOrderID: f.order.ID,
		LineID: line.ID, LineDispatchID: dispatch.ID, RunID: &run.ID, Status: models.FactoryWorkOrderExecutionStatusRunning,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}).Error)
	return runner.RunnerScope{CanvasID: f.canvas.ID, CanvasRunID: run.ID, NodeID: "agent", NodeExecutionID: execution.ID}
}

func (f attemptFixture) fail(scope runner.RunnerScope, message string) {
	f.t.Helper()
	require.NoError(f.t, models.CreateNodeExecutionKVInTransaction(database.DB(f.t.Context()), scope.CanvasID, scope.NodeID, scope.NodeExecutionID, "attempt_failure", message))
}

func (f attemptFixture) push(scope runner.RunnerScope, branch string) {
	f.t.Helper()
	require.NoError(f.t, runner.RecordPushedBranch(database.DB(f.t.Context()), &scope, "acme/api", branch))
}

func (f attemptFixture) prompt(scope runner.RunnerScope) string {
	f.t.Helper()
	command, prompt, second := "true", "Implement the task.", "Describe the work."
	steps := runner.AppendEarlierAttemptPrompt(core.ExecutionContext{RunID: scope.CanvasRunID}, []runner.AgentStep{
		{Type: runner.AgentStepBash, Command: &command}, {Type: runner.AgentStepPrompt, Prompt: &prompt}, {Type: runner.AgentStepPrompt, Prompt: &second},
	})
	assert.Equal(f.t, "Describe the work.", *steps[2].Prompt, "only the first prompt gets the text")
	assert.Equal(f.t, "Implement the task.", prompt, "the saved prompt does not change")
	return *steps[1].Prompt
}

func TestAnotherAttemptContinuesThePushedBranch(t *testing.T) {
	f := newAttemptFixture(t)
	first := f.startAttempt()
	assert.Equal(t, "Implement the task.", f.prompt(first), "the first attempt has nothing to continue")

	f.push(first, "feature/search")
	f.push(first, "feature/search")
	f.fail(first, "GitHub refused the pull request.")
	for name, scope := range map[string]runner.RunnerScope{"the same run starts again": first, "the user retries": f.startAttempt()} {
		prompt := f.prompt(scope)
		assert.Contains(t, prompt, "GitHub refused the pull request.", name)
		assert.Equal(t, 1, strings.Count(prompt, "Repository acme/api, branch feature/search."), name)
	}
}

func TestAnotherAttemptWithoutABranchStartsFromTheDefaultBranch(t *testing.T) {
	f := newAttemptFixture(t)
	f.fail(f.startAttempt(), "The runner stopped.")
	prompt := f.prompt(f.startAttempt())
	assert.Contains(t, prompt, "The runner stopped.")
	assert.Contains(t, prompt, "Start from the default branch.")
}

func TestAReopenedTaskDoesNotContinueAMergedBranch(t *testing.T) {
	f := newAttemptFixture(t)
	first := f.startAttempt()
	f.push(first, "feature/search")
	f.fail(first, "")
	pullRequest, err := f.order.CreatePullRequest(database.DB(t.Context()), models.FactoryPullRequestParams{
		Provider: models.FactoryPullRequestProviderGitHub, ExternalID: "1", Repository: "acme/api", Number: 7,
		URL: "https://github.com/acme/api/pull/7", Title: "Search", State: models.FactoryPullRequestStateOpen,
	})
	require.NoError(t, err)
	assert.Contains(t, f.prompt(first), "branch feature/search.", "an open pull request gets more commits")

	require.NoError(t, database.DB(t.Context()).Model(pullRequest).Updates(map[string]any{
		"state": models.FactoryPullRequestStateMerged, "merged_at": time.Now().Add(time.Second),
	}).Error)
	assert.Equal(t, "Implement the task.", f.prompt(f.startAttempt()))
}

func TestRecordPushedBranchIgnoresNamesThatAreNotSafeInACommand(t *testing.T) {
	f := newAttemptFixture(t)
	scope := f.startAttempt()
	for _, branch := range []string{"", "-f", `a"; rm -rf ~; "`, "a\nb", "a..b", "$(id)"} {
		f.push(scope, branch)
	}
	assert.Equal(t, "Implement the task.", f.prompt(scope))
}
