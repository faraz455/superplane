package workers

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"
	"gorm.io/gorm"

	"github.com/superplanehq/superplane/pkg/database"
	"github.com/superplanehq/superplane/pkg/integrations/github"
	"github.com/superplanehq/superplane/pkg/models"
	"github.com/superplanehq/superplane/test/support"
)

func Test__GitHubMissedEventsWorker(t *testing.T) {
	r := support.Setup(t)
	db := database.DB(t.Context())

	integration, err := models.CreateIntegration(uuid.New(), r.Organization.ID, "github", support.RandomName("github"), map[string]any{})
	require.NoError(t, err)
	setIntegrationState := func(state string) {
		require.NoError(t, db.Model(integration).Update("state", state).Error)
	}
	setIntegrationState(models.IntegrationStateReady)

	createWebhook := func(state string) uuid.UUID {
		webhook := models.Webhook{
			ID: uuid.New(), State: state, Secret: []byte("secret"), AppInstallationID: &integration.ID,
			Configuration: datatypes.NewJSONType[any](map[string]any{"eventType": "issues", "repository": "acme/app"}),
			Metadata:      datatypes.NewJSONType[any](map[string]any{"id": 1}),
		}
		require.NoError(t, db.Create(&webhook).Error)
		return webhook.ID
	}
	ready := createWebhook(models.WebhookStateReady)
	createWebhook(models.WebhookStatePending)

	now := time.Now()
	var seen []uuid.UUID
	var redeliverErr error
	worker := NewGitHubMissedEventsWorker(r.Encryptor, r.Registry)
	worker.now = func() time.Time { return now }
	worker.redeliver = func(_ context.Context, webhook *models.Webhook) (int, error) {
		seen = append(seen, webhook.ID)
		return 0, redeliverErr
	}
	tick := func() []uuid.UUID {
		seen = nil
		worker.tick(t.Context())
		return seen
	}

	assert.Equal(t, []uuid.UUID{ready}, tick(), "only ready webhooks")

	setIntegrationState(models.IntegrationStateError)
	assert.Empty(t, tick(), "a broken integration is skipped")
	setIntegrationState(models.IntegrationStateReady)

	require.NoError(t, r.Organization.Suspend(db, uuid.New(), "test"))
	assert.Empty(t, tick(), "a suspended organization is skipped")
	require.NoError(t, db.Model(&models.Organization{}).Where("id = ?", r.Organization.ID).Update("suspended_at", nil).Error)

	require.NoError(t, db.Connection(func(other *gorm.DB) error {
		require.NoError(t, other.Exec("SELECT pg_advisory_lock(hashtextextended(?, 0))", missedEventsLock).Error)
		assert.Empty(t, tick(), "another process works on it")
		return other.Exec("SELECT pg_advisory_unlock(hashtextextended(?, 0))", missedEventsLock).Error
	}))

	redeliverErr = errors.New("connection reset")
	assert.Len(t, tick(), 1)
	assert.Len(t, tick(), 1, "a short failure does not pause")

	redeliverErr = fmt.Errorf("rate limit: %w", github.ErrMissedEventsDenied)
	assert.Len(t, tick(), 1)
	now = now.Add(missedEventsEvery)
	assert.Empty(t, tick(), "a refused webhook pauses")
	now = now.Add(missedEventsPause)
	redeliverErr = nil
	assert.Len(t, tick(), 1)

	for range missedEventsLimit {
		createWebhook(models.WebhookStateReady)
	}
	first, second := tick(), tick()
	assert.Len(t, first, missedEventsLimit)
	assert.Len(t, second, 1, "the next tick continues after the last one")
	assert.Len(t, tick(), missedEventsLimit, "the worker starts again at the beginning")
}
