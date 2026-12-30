package workers

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"

	"github.com/superplanehq/superplane/pkg/database"
	factoryactions "github.com/superplanehq/superplane/pkg/grpc/actions/factories"
	"github.com/superplanehq/superplane/pkg/models"
	"github.com/superplanehq/superplane/test/support"
)

func Test__FactoryPullRequestSyncWorker(t *testing.T) {
	r := support.Setup(t)
	db := database.DB(t.Context())

	integration, err := models.CreateIntegration(uuid.New(), r.Organization.ID, "github", support.RandomName("github"), map[string]any{})
	require.NoError(t, err)
	setIntegrationState := func(state string) {
		require.NoError(t, db.Model(integration).Update("state", state).Error)
	}
	setIntegrationState(models.IntegrationStateReady)

	factory, err := models.CreateFactory(db, r.Organization.ID, support.RandomName("factory"), "", "")
	require.NoError(t, err)
	require.NoError(t, db.Model(factory).Update("onboarding_config", datatypes.NewJSONType(models.FactoryOnboardingConfig{
		VCSIntegrationID: integration.ID.String(),
	})).Error)
	order, err := factory.CreateWorkOrder(db, "Tracked", "", &r.User, nil, nil)
	require.NoError(t, err)
	createPullRequest := func(number int, state string) {
		_, err := order.CreatePullRequest(db, models.FactoryPullRequestParams{
			URL: fmt.Sprintf("https://github.com/acme/app/pull/%d", number), State: state,
		})
		require.NoError(t, err)
	}
	createPullRequest(1, models.FactoryPullRequestStateOpen)
	createPullRequest(2, models.FactoryPullRequestStateDraft)
	createPullRequest(3, models.FactoryPullRequestStateMerged)

	now := time.Now()
	var synced []int64
	var syncErr error
	worker := NewFactoryPullRequestSyncWorker(r.Encryptor, r.Registry)
	worker.now = func() time.Time { return now }
	worker.sync = func(_ context.Context, _ *models.Factory, pullRequests []models.FactoryPullRequest) error {
		for _, pullRequest := range pullRequests {
			synced = append(synced, pullRequest.Number)
		}
		return syncErr
	}
	tick := func() []int64 {
		synced = nil
		worker.tick(t.Context())
		return synced
	}

	assert.ElementsMatch(t, []int64{1, 2}, tick(), "only open and draft pull requests")

	setIntegrationState(models.IntegrationStateError)
	assert.Empty(t, tick(), "a broken integration is skipped")
	setIntegrationState(models.IntegrationStateReady)

	require.NoError(t, r.Organization.Suspend(db, uuid.New(), "test"))
	assert.Empty(t, tick(), "a suspended organization is skipped")
	require.NoError(t, db.Model(&models.Organization{}).Where("id = ?", r.Organization.ID).Update("suspended_at", nil).Error)

	syncErr = fmt.Errorf("rate limit: %w", factoryactions.ErrGitHubPullRequestSyncDenied)
	assert.Len(t, tick(), 2)
	now = now.Add(pullRequestSyncEvery)
	assert.Empty(t, tick(), "a refused workspace pauses")
	now = now.Add(pullRequestSyncPause)
	syncErr = nil
	assert.Len(t, tick(), 2)

	for number := 10; number < 10+pullRequestSyncLimit; number++ {
		createPullRequest(number, models.FactoryPullRequestStateOpen)
	}
	first, second := tick(), tick()
	assert.Len(t, first, pullRequestSyncLimit)
	assert.Len(t, append(first, second...), pullRequestSyncLimit+2, "the next tick continues after the last one")
	assert.Len(t, tick(), pullRequestSyncLimit, "the worker starts again at the beginning")
}
