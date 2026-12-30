package workers

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	log "github.com/sirupsen/logrus"

	"github.com/superplanehq/superplane/pkg/crypto"
	"github.com/superplanehq/superplane/pkg/database"
	factoryactions "github.com/superplanehq/superplane/pkg/grpc/actions/factories"
	"github.com/superplanehq/superplane/pkg/models"
	"github.com/superplanehq/superplane/pkg/registry"
)

const (
	pullRequestSyncEvery = 3 * time.Minute

	// Pull requests read per tick, over all workspaces. The next tick
	// continues after the last one, so a long list takes several ticks.
	pullRequestSyncLimit = 30

	// How long a workspace waits after GitHub refused or limited a request.
	pullRequestSyncPause = 30 * time.Minute

	pullRequestSyncTimeout = 2 * time.Minute
)

// FactoryPullRequestSyncWorker makes up for GitHub webhooks that did not
// arrive, for example because the computer slept or the tunnel was down.
// GitHub does not send a failed webhook again. Without this worker, a task
// stays in Verify after the merge of its pull request.
type FactoryPullRequestSyncWorker struct {
	logger *log.Entry
	sync   func(context.Context, *models.Factory, []models.FactoryPullRequest) error
	now    func() time.Time

	// after is the last pull request that the worker read.
	after       uuid.UUID
	pausedUntil map[uuid.UUID]time.Time
}

func NewFactoryPullRequestSyncWorker(encryptor crypto.Encryptor, reg *registry.Registry) *FactoryPullRequestSyncWorker {
	deps := factoryactions.IntakeDependencies{Registry: reg, Encryptor: encryptor}
	return &FactoryPullRequestSyncWorker{
		logger: log.WithFields(log.Fields{"worker": "FactoryPullRequestSyncWorker"}),
		sync: func(ctx context.Context, factory *models.Factory, pullRequests []models.FactoryPullRequest) error {
			return factoryactions.SyncGitHubPullRequests(ctx, deps, factory, pullRequests)
		},
		now:         time.Now,
		pausedUntil: map[uuid.UUID]time.Time{},
	}
}

func (w *FactoryPullRequestSyncWorker) Start(ctx context.Context) {
	w.tick(ctx)

	ticker := time.NewTicker(pullRequestSyncEvery)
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

func (w *FactoryPullRequestSyncWorker) tick(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, pullRequestSyncTimeout)
	defer cancel()

	pullRequests, err := w.nextPullRequests(ctx)
	if err != nil {
		w.logger.WithError(err).Error("Error listing pull requests to sync")
		return
	}

	byFactory := map[uuid.UUID][]models.FactoryPullRequest{}
	for _, pullRequest := range pullRequests {
		byFactory[pullRequest.FactoryID] = append(byFactory[pullRequest.FactoryID], pullRequest)
	}
	for factoryID, group := range byFactory {
		if w.now().Before(w.pausedUntil[factoryID]) {
			continue
		}
		delete(w.pausedUntil, factoryID)
		w.syncFactory(ctx, group)
	}
}

// nextPullRequests starts again at the beginning after the end of the list.
func (w *FactoryPullRequestSyncWorker) nextPullRequests(ctx context.Context) ([]models.FactoryPullRequest, error) {
	pullRequests, err := models.ListGitHubPullRequestsToSync(database.DB(ctx), w.after, pullRequestSyncLimit)
	if err != nil {
		return nil, err
	}
	w.after = uuid.Nil
	if len(pullRequests) == pullRequestSyncLimit {
		w.after = pullRequests[len(pullRequests)-1].ID
	}
	return pullRequests, nil
}

func (w *FactoryPullRequestSyncWorker) syncFactory(ctx context.Context, pullRequests []models.FactoryPullRequest) {
	factoryID := pullRequests[0].FactoryID
	logger := w.logger.WithField("factory", factoryID)
	factory, err := models.FindFactory(database.DB(ctx), pullRequests[0].OrganizationID, factoryID)
	if err != nil {
		logger.WithError(err).Error("Error finding the workspace of pull requests")
		return
	}

	err = w.sync(ctx, factory, pullRequests)
	if errors.Is(err, factoryactions.ErrGitHubPullRequestSyncDenied) {
		w.pausedUntil[factoryID] = w.now().Add(pullRequestSyncPause)
		logger.WithError(err).Warnf("Pull request sync pauses for %s", pullRequestSyncPause)
		return
	}
	if err != nil {
		logger.WithError(err).Warn("Pull request sync failed, the next tick tries again")
	}
}
