package factories

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/go-github/v84/github"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/superplanehq/superplane/pkg/database"
	"github.com/superplanehq/superplane/pkg/models"
	"github.com/superplanehq/superplane/test/support"
)

type countingGitHub struct {
	factoryGitHubAPI
	gets int
}

func (f *countingGitHub) GetPullRequest(ctx context.Context, repository string, number int) (*github.PullRequest, *github.Response, error) {
	f.gets++
	return f.factoryGitHubAPI.GetPullRequest(ctx, repository, number)
}

func TestSyncGitHubPullRequests(t *testing.T) {
	r := support.Setup(t)
	db := database.DB(t.Context())

	openTask := func(t *testing.T, number int64) (*models.Factory, *models.FactoryWorkOrder, models.FactoryPullRequest) {
		t.Helper()
		factory, pullRequest := createOpenGitHubFactoryPullRequest(t, db, r, "acme/app", number)
		order, err := factory.FindWorkOrder(db, pullRequest.WorkOrderID)
		require.NoError(t, err)
		_, err = order.UpdateStatus(db, models.FactoryWorkOrderStatusUpdate{ToState: models.FactoryWorkOrderStateOpen, Actor: &r.User})
		require.NoError(t, err)
		return factory, order, *pullRequest
	}
	closedRemote := func(merged bool) *github.PullRequest {
		now := &github.Timestamp{Time: time.Now().UTC().Truncate(time.Second)}
		remote := mergeableGitHubPullRequest("head")
		remote.State = github.Ptr("closed")
		remote.Merged = github.Ptr(merged)
		remote.Mergeable = nil
		remote.ClosedAt = now
		if merged {
			remote.MergedAt = now
			remote.MergedBy = &github.User{Login: github.Ptr("alex")}
		}
		return remote
	}

	t.Run("completes the task of a merge that no webhook reported", func(t *testing.T) {
		factory, order, pullRequest := openTask(t, 201)
		stubFactoryGitHub(t, &fakeFactoryGitHub{pullRequest: closedRemote(true)})

		require.NoError(t, SyncGitHubPullRequests(t.Context(), IntakeDependencies{}, factory, []models.FactoryPullRequest{pullRequest}))

		stored, err := factory.FindPullRequest(db, models.FactoryPullRequestLookup{ID: pullRequest.ID})
		require.NoError(t, err)
		assert.Equal(t, models.FactoryPullRequestStateMerged, stored.State)
		require.NotNil(t, stored.MergedAt)
		task, err := factory.FindWorkOrder(db, order.ID)
		require.NoError(t, err)
		assert.Equal(t, models.FactoryWorkOrderStateClosed, task.State)
		assert.Equal(t, models.FactoryWorkOrderResultCompleted, task.Result)
	})

	t.Run("closes the task of a pull request closed without a merge", func(t *testing.T) {
		factory, order, pullRequest := openTask(t, 202)
		stubFactoryGitHub(t, &fakeFactoryGitHub{pullRequest: closedRemote(false)})

		require.NoError(t, SyncGitHubPullRequests(t.Context(), IntakeDependencies{}, factory, []models.FactoryPullRequest{pullRequest}))

		task, err := factory.FindWorkOrder(db, order.ID)
		require.NoError(t, err)
		assert.Equal(t, models.FactoryWorkOrderStateClosed, task.State)
		assert.Equal(t, models.FactoryWorkOrderResultPRClosed, task.Result)
	})

	t.Run("records a draft change", func(t *testing.T) {
		factory, _, pullRequest := openTask(t, 203)
		remote := mergeableGitHubPullRequest("head")
		remote.State = github.Ptr("open")
		remote.Draft = github.Ptr(true)
		remote.UpdatedAt = &github.Timestamp{Time: time.Now().UTC().Truncate(time.Second)}
		stubFactoryGitHub(t, &fakeFactoryGitHub{pullRequest: remote})

		require.NoError(t, SyncGitHubPullRequests(t.Context(), IntakeDependencies{}, factory, []models.FactoryPullRequest{pullRequest}))

		stored, err := factory.FindPullRequest(db, models.FactoryPullRequestLookup{ID: pullRequest.ID})
		require.NoError(t, err)
		assert.Equal(t, models.FactoryPullRequestStateDraft, stored.State)
	})

	t.Run("reads an unchanged pull request once", func(t *testing.T) {
		factory, _, pullRequest := openTask(t, 204)
		require.NoError(t, pullRequest.SetMergeability(db, models.FactoryPullRequestMergeabilitySnapshot{
			Mergeable: true, HeadSHA: "head", AllowedMethods: "SQUASH",
		}))
		api := &countingGitHub{factoryGitHubAPI: mergeableFactoryGitHub("head")}
		stubFactoryGitHub(t, api)

		require.NoError(t, SyncGitHubPullRequests(t.Context(), IntakeDependencies{}, factory, []models.FactoryPullRequest{pullRequest}))
		assert.Equal(t, 1, api.gets)
	})

	t.Run("stops after GitHub refuses a request", func(t *testing.T) {
		factory, order, first := openTask(t, 205)
		_, second := createOpenGitHubFactoryPullRequest(t, db, r, "acme/app", 206)
		api := &countingGitHub{factoryGitHubAPI: &fakeFactoryGitHub{
			getPullErr: &github.ErrorResponse{Response: &http.Response{StatusCode: http.StatusForbidden}},
		}}
		stubFactoryGitHub(t, api)

		err := SyncGitHubPullRequests(t.Context(), IntakeDependencies{}, factory, []models.FactoryPullRequest{first, *second})
		require.ErrorIs(t, err, ErrGitHubPullRequestSyncDenied)
		assert.Equal(t, 1, api.gets)
		task, err := factory.FindWorkOrder(db, order.ID)
		require.NoError(t, err)
		assert.Equal(t, models.FactoryWorkOrderStateOpen, task.State)
	})
}
