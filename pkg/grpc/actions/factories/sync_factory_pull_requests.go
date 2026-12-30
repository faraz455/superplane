package factories

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/go-github/v84/github"
	log "github.com/sirupsen/logrus"
	"github.com/superplanehq/superplane/pkg/database"
	ghcommon "github.com/superplanehq/superplane/pkg/integrations/github/common"
	"github.com/superplanehq/superplane/pkg/models"
)

// ErrGitHubPullRequestSyncDenied says that GitHub refuses or limits requests
// of the workspace. More requests now would fail too.
var ErrGitHubPullRequestSyncDenied = errors.New("GitHub refuses or limits requests of the workspace")

// SyncGitHubPullRequests compares stored pull requests of one workspace with
// GitHub and applies what a webhook did not deliver: a merge, a close, a draft
// change, new commits, and finished checks. It is safe to run it at the same
// time as a webhook or in several processes.
//
// It reads each pull request once. It stops at the first error that also
// affects the next pull request.
func SyncGitHubPullRequests(
	ctx context.Context,
	deps IntakeDependencies,
	factory *models.Factory,
	pullRequests []models.FactoryPullRequest,
) error {
	db := database.DB(ctx)
	client, err := newFactoryGitHubAPI(db, deps, factory)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrGitHubPullRequestSyncDenied, err)
	}

	for i := range pullRequests {
		pullRequest := &pullRequests[i]
		remote, _, err := client.GetPullRequest(ctx, pullRequest.Repository, int(pullRequest.Number))
		if ghcommon.StatusCode(err) == http.StatusNotFound {
			log.Warnf("pull request sync: GitHub does not show pull request %s", pullRequest.URL)
			continue
		}
		if err != nil && isDeniedOrLimitedGitHubMergeabilityError(err) {
			return fmt.Errorf("%w: %w", ErrGitHubPullRequestSyncDenied, err)
		}
		if err != nil {
			return fmt.Errorf("get pull request %s: %w", pullRequest.URL, err)
		}
		if remote == nil || !gitHubPullRequestNeedsSync(pullRequest, remote) {
			continue
		}
		if err := refreshFactoryPullRequestMergeability(ctx, db, deps, factory, pullRequest); err != nil {
			log.WithError(err).Warnf("pull request sync: failed to refresh pull request %s", pullRequest.ID)
		}
	}
	return nil
}

// gitHubPullRequestNeedsSync keeps the number of GitHub requests small. A
// refresh reads the checks and the repository too, so it runs only when the
// stored state can be old.
func gitHubPullRequestNeedsSync(pullRequest *models.FactoryPullRequest, remote *github.PullRequest) bool {
	if strings.EqualFold(remote.GetState(), "closed") {
		return true
	}
	storedDraft := pullRequest.State == models.FactoryPullRequestStateDraft
	if remote.GetDraft() != storedDraft {
		return true
	}
	if storedDraft {
		return false
	}
	if !pullRequest.Mergeable || isConflictingPullRequest(remote) {
		return true
	}
	return !strings.EqualFold(remote.GetHead().GetSHA(), pullRequest.MergeableHeadSHA)
}
