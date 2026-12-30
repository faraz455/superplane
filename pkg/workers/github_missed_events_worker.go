package workers

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	log "github.com/sirupsen/logrus"
	"gorm.io/gorm"

	"github.com/superplanehq/superplane/pkg/crypto"
	"github.com/superplanehq/superplane/pkg/database"
	"github.com/superplanehq/superplane/pkg/integrations/github"
	"github.com/superplanehq/superplane/pkg/models"
	"github.com/superplanehq/superplane/pkg/registry"
	"github.com/superplanehq/superplane/pkg/workers/contexts"
)

const (
	missedEventsEvery   = 5 * time.Minute
	missedEventsTimeout = 2 * time.Minute

	// Webhooks read per tick. The next tick continues after the last one.
	missedEventsLimit = 50

	// How long a webhook waits after GitHub refused or limited a request.
	missedEventsPause = 30 * time.Minute

	// Only one process at a time asks for redeliveries. Two processes would
	// send the same comment to an agent twice.
	missedEventsLock = "github-missed-events"
)

// GitHubMissedEventsWorker asks GitHub to send comments, reviews, issues, and
// new pull requests again that did not arrive, for example because the
// computer slept or the tunnel was down.
type GitHubMissedEventsWorker struct {
	logger    *log.Entry
	redeliver func(context.Context, *models.Webhook) (int, error)
	now       func() time.Time

	// after is the last webhook that the worker read.
	after       uuid.UUID
	pausedUntil map[uuid.UUID]time.Time
}

func NewGitHubMissedEventsWorker(encryptor crypto.Encryptor, reg *registry.Registry) *GitHubMissedEventsWorker {
	w := &GitHubMissedEventsWorker{
		logger:      log.WithFields(log.Fields{"worker": "GitHubMissedEventsWorker"}),
		now:         time.Now,
		pausedUntil: map[uuid.UUID]time.Time{},
	}
	w.redeliver = func(ctx context.Context, webhook *models.Webhook) (int, error) {
		db := database.DB(ctx)
		instance, err := models.FindUnscopedIntegrationInTransaction(db, *webhook.AppInstallationID)
		if err != nil {
			return 0, err
		}
		integration := contexts.NewIntegrationContext(db, nil, instance, encryptor, reg, nil)
		return github.RedeliverMissedEvents(ctx, integration, reg.HTTPContext(), webhook, w.now())
	}
	return w
}

func (w *GitHubMissedEventsWorker) Start(ctx context.Context) {
	w.tick(ctx)

	ticker := time.NewTicker(missedEventsEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.tick(ctx)
		}
	}
}

func (w *GitHubMissedEventsWorker) tick(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, missedEventsTimeout)
	defer cancel()

	// The lock belongs to one connection, so it needs no open transaction
	// during the requests to GitHub.
	err := database.DB(ctx).Connection(func(conn *gorm.DB) error {
		locked := false
		if err := conn.Raw("SELECT pg_try_advisory_lock(hashtextextended(?, 0))", missedEventsLock).Scan(&locked).Error; err != nil {
			return err
		}
		if !locked {
			return nil
		}
		defer conn.WithContext(context.WithoutCancel(ctx)).Exec("SELECT pg_advisory_unlock(hashtextextended(?, 0))", missedEventsLock)
		return w.redeliverMissedEvents(ctx)
	})
	if err != nil {
		w.logger.WithError(err).Error("Error looking for missed GitHub events")
	}
}

func (w *GitHubMissedEventsWorker) redeliverMissedEvents(ctx context.Context) error {
	webhooks, err := models.ListReadyGitHubWebhooks(database.DB(ctx), w.after, missedEventsLimit)
	if err != nil {
		return err
	}
	w.after = uuid.Nil
	if len(webhooks) == missedEventsLimit {
		w.after = webhooks[len(webhooks)-1].ID
	}

	for i := range webhooks {
		webhook := &webhooks[i]
		if w.now().Before(w.pausedUntil[webhook.ID]) {
			continue
		}
		delete(w.pausedUntil, webhook.ID)
		w.redeliverWebhook(ctx, webhook)
	}
	return nil
}

func (w *GitHubMissedEventsWorker) redeliverWebhook(ctx context.Context, webhook *models.Webhook) {
	logger := w.logger.WithField("webhook_id", webhook.ID)
	count, err := w.redeliver(ctx, webhook)
	if count > 0 {
		logger.Infof("Asked GitHub to send %d missed event(s) again", count)
	}
	if errors.Is(err, github.ErrMissedEventsDenied) {
		w.pausedUntil[webhook.ID] = w.now().Add(missedEventsPause)
		logger.WithError(err).Warnf("The search for missed events pauses for %s", missedEventsPause)
		return
	}
	if err != nil {
		logger.WithError(err).Warn("The search for missed events failed, the next tick tries again")
	}
}
