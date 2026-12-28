package runner_test

import (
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
	"github.com/superplanehq/superplane/test/support/contexts"
)

func startPlanning(t *testing.T) (*models.FactoryPlanningSession, core.ExecutionContext) {
	t.Helper()
	t.Setenv("JWT_SECRET", "test")
	r := support.Setup(t)
	db := database.DB(t.Context())
	factory, err := models.CreateFactory(db, r.Organization.ID, support.RandomName("factory"), "", "")
	require.NoError(t, err)
	canvas := support.CreateFactoryCanvas(t, r, factory.ID, "Backlog")
	runID, now := uuid.New(), time.Now()
	session := &models.FactoryPlanningSession{
		ID: uuid.New(), OrganizationID: r.Organization.ID, FactoryID: factory.ID, CreatedByUserID: &r.User,
		Repository: "acme/api", Kind: models.PlanningSessionKindWorkOrderAnalysis, State: models.PlanningSessionStateRunning,
		CanvasID: &canvas.ID, CanvasRunID: &runID, HeartbeatAt: now, CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, db.Create(session).Error)
	ctx := core.ExecutionContext{
		ID: uuid.New(), RunID: runID, WorkflowID: canvas.ID.String(), OrganizationID: r.Organization.ID.String(),
		NodeID: "analyze", BaseURL: "http://app.test", ExecutionState: &contexts.ExecutionStateContext{},
	}
	runner.AttachPlanningSessionEnv(ctx, nil, 60)
	return session, ctx
}

func loseRunner(t *testing.T, ctx core.ExecutionContext) (*contexts.ExecutionStateContext, *contexts.RequestContext) {
	t.Helper()
	state, requests := ctx.ExecutionState.(*contexts.ExecutionStateContext), &contexts.RequestContext{}
	require.NoError(t, runner.PollTask(core.ActionHookContext{
		RunnerTasks:    &contexts.RunnerTaskContext{Task: &core.RunnerTask{ID: "task-1", State: "lost"}},
		ExecutionState: state,
		Requests:       requests,
		Configuration:  map[string]any{"recoveryAttempts": 2},
		Parameters:     map[string]any{"task_id": "task-1"},
	}, "runnerClaudeCode.finished"))
	return state, requests
}

func TestPlanningContinuesOnANewRunner(t *testing.T) {
	session, ctx := startPlanning(t)
	db := database.DB(t.Context())
	state, requests := loseRunner(t, ctx)
	assert.False(t, state.Finished)
	assert.Equal(t, runner.HookRetry, requests.Action)

	require.NoError(t, session.SendUserMessage(db, "Also cover the empty state.", uuid.Nil))
	file := runner.PlanningSessionContinuationFile(ctx)
	require.NotNil(t, file)
	assert.Contains(t, file.Content, "Also cover the empty state.")

	require.NoError(t, session.BeginWait(db))
	assert.Equal(t, models.PlanningWaitPending, session.WaitState, "the new agent already read the message")
}

func TestPlanningDoesNotRepeatAFinishedTurn(t *testing.T) {
	session, ctx := startPlanning(t)
	require.NoError(t, session.BeginWait(database.DB(t.Context())))
	state, requests := loseRunner(t, ctx)
	assert.Equal(t, runner.FailedOutputChannel, state.Channel)
	assert.Empty(t, requests.Action)
}
