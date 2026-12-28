package workers

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/superplanehq/superplane/pkg/core"
	"github.com/superplanehq/superplane/pkg/database"
	"github.com/superplanehq/superplane/pkg/models"
	"github.com/superplanehq/superplane/test/support"
	"github.com/superplanehq/superplane/test/support/impl"
	"gorm.io/datatypes"
)

func Test__NodeExecution_RestartsFromAHook(t *testing.T) {
	r := support.Setup(t)
	defer r.Close()
	db := database.DB(t.Context())
	componentName := "restart_" + uuid.NewString()
	attempts := []string{}
	r.Registry.Actions[componentName] = impl.NewDummyAction(impl.DummyActionOptions{
		Name:  componentName,
		Hooks: []core.Hook{{Name: "retry", Type: core.HookTypeInternal}},
		ExecuteFunc: func(ctx core.ExecutionContext) error {
			previous, err := ctx.ExecutionState.GetKV("attempt")
			if err != nil {
				previous = "none"
			}
			attempts = append(attempts, previous)
			require.NoError(t, ctx.ExecutionState.SetKV("attempt", "first"))
			return ctx.Requests.ScheduleActionCall("retry", nil, time.Second)
		},
		HandleHookFunc: func(ctx core.ActionHookContext) error { return ctx.ExecutionState.Restart() },
	})
	canvas, _ := support.CreateCanvas(t, r.Organization.ID, r.User, []models.CanvasNode{{
		NodeID: "agent", Type: models.NodeTypeComponent,
		Ref: datatypes.NewJSONType(models.NodeRef{Component: &models.ComponentRef{Name: componentName}}),
	}}, nil)
	event := support.EmitCanvasEventForNode(t, canvas.ID, "agent", "default", nil)
	execution := support.CreateNodeExecutionWithConfiguration(t, canvas.ID, "agent", event.ID, event.ID, map[string]any{})
	nodes := NewNodeExecutor(r.Encryptor, r.Registry, nil, "http://localhost", "http://localhost", "", r.AuthService)
	requests := NewNodeRequestExecutor(r.Encryptor, r.Registry, "", r.AuthService)
	state := func() string {
		current, err := models.FindNodeExecutionInTransaction(db, canvas.ID, execution.ID)
		require.NoError(t, err)
		return current.State
	}
	retry := func() error {
		var request models.CanvasNodeRequest
		require.NoError(t, db.Where("execution_id = ? AND state = ?", execution.ID, models.NodeExecutionRequestStatePending).First(&request).Error)
		require.NoError(t, db.Model(&request).Update("run_at", time.Now().Add(-time.Second)).Error)
		return requests.Execute(request)
	}

	require.NoError(t, nodes.LockAndProcessNodeExecution(execution.ID))
	assert.Equal(t, models.CanvasNodeExecutionStateStarted, state())

	require.NoError(t, retry())
	assert.Equal(t, models.CanvasNodeExecutionStatePending, state())

	require.NoError(t, nodes.LockAndProcessNodeExecution(execution.ID))
	assert.Equal(t, models.CanvasNodeExecutionStateStarted, state())
	assert.Equal(t, []string{"none", "first"}, attempts, "stored values stay for the next attempt")

	// A run that the user cancels while it waits does not start again.
	require.NoError(t, db.Model(&models.CanvasNodeExecution{}).Where("id = ?", execution.ID).
		Update("state", models.CanvasNodeExecutionStateCancelling).Error)
	require.NoError(t, retry())
	assert.Equal(t, models.CanvasNodeExecutionStateCancelling, state())
	current, err := models.FindNodeExecutionInTransaction(db, canvas.ID, execution.ID)
	require.NoError(t, err)
	require.Error(t, current.Restart(db))
}
