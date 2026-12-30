package factories

import (
	"strings"
	"time"

	"github.com/google/go-github/v84/github"
	log "github.com/sirupsen/logrus"
	"github.com/superplanehq/superplane/pkg/grpc/actions/messages"
	githubcommon "github.com/superplanehq/superplane/pkg/integrations/github/common"
	"github.com/superplanehq/superplane/pkg/models"
	factoryevents "github.com/superplanehq/superplane/pkg/models/factory"
	"github.com/superplanehq/superplane/pkg/productanalytics"
	"gorm.io/gorm"
)

type factoryPullRequestCloseResult struct {
	order      *models.FactoryWorkOrder
	fromState  string
	result     string
	closed     bool
	leftColumn string
	// newlyMerged is true for the one call that changed the pull request to
	// merged.
	newlyMerged bool
}

const (
	githubClosureSourceWebhook = "vcs_webhook"
	githubClosureSourceLookup  = "vcs_lookup"
)

// githubPullRequestClosure says how GitHub closed a pull request.
type githubPullRequestClosure struct {
	merged     bool
	mergedAt   *time.Time
	closedAt   *time.Time
	automation *factoryevents.AutomationRef
	source     string
}

// githubPullRequestClosureFrom reads the closure from a GitHub lookup. GitHub
// names only the user who merged, not the user who closed without a merge.
func githubPullRequestClosureFrom(remote *github.PullRequest) githubPullRequestClosure {
	closure := githubPullRequestClosure{
		merged: remote.GetMerged() || remote.MergedAt != nil,
		source: githubClosureSourceLookup,
	}
	if remote.MergedAt != nil {
		closure.mergedAt = &remote.MergedAt.Time
	}
	if remote.ClosedAt != nil {
		closure.closedAt = &remote.ClosedAt.Time
	}
	if user := remote.GetMergedBy(); closure.merged && user != nil {
		closure.automation = githubUserAutomation(&githubWebhookUser{
			Login:   user.GetLogin(),
			HTMLURL: user.GetHTMLURL(),
			Name:    user.GetName(),
		})
	}
	return closure
}

func closeFactoryWorkOrdersFromGitHubPullRequestClosed(
	db *gorm.DB,
	integration *models.Integration,
	payload githubMergeabilityWebhookPayload,
) {
	if payload.PullRequest == nil || payload.PullRequest.Number <= 0 {
		return
	}

	pullRequests, err := models.ListGitHubFactoryPullRequestsForWebhook(
		db,
		integration.OrganizationID,
		payload.Repository.FullName,
		[]int64{payload.PullRequest.Number},
	)
	if err != nil {
		log.WithError(err).Warn("factory mergeability: failed to list pull requests for closed GitHub event")
		return
	}
	if len(pullRequests) == 0 {
		return
	}

	merged := payload.PullRequest.Merged
	mergedAt := parseGitHubTimestamp(payload.PullRequest.MergedAt)
	closedAt := parseGitHubTimestamp(payload.PullRequest.ClosedAt)

	factoriesByID := map[string]*models.Factory{}
	for i := range pullRequests {
		pullRequest := &pullRequests[i]
		factory := factoriesByID[pullRequest.FactoryID.String()]
		if factory == nil {
			loaded, findErr := models.FindFactory(db, pullRequest.OrganizationID, pullRequest.FactoryID)
			if findErr != nil {
				log.WithError(findErr).Warnf("factory mergeability: factory %s not found", pullRequest.FactoryID)
				continue
			}
			factory = loaded
			factoriesByID[factory.ID.String()] = factory
		}

		if err := closeFactoryWorkOrderFromGitHub(db, factory, pullRequest, githubPullRequestClosure{
			merged:     merged,
			mergedAt:   mergedAt,
			closedAt:   closedAt,
			automation: githubCloseAutomation(payload, merged),
			source:     githubClosureSourceWebhook,
		}); err != nil {
			log.WithError(err).Warnf("factory mergeability: failed to close work order for pull request %s", pullRequest.ID)
		}
	}
}

// closeFactoryWorkOrderFromGitHub records a pull request that GitHub closed.
// It closes the task when all its pull requests are done. A second call for
// the same pull request changes and publishes nothing.
func closeFactoryWorkOrderFromGitHub(
	db *gorm.DB,
	factory *models.Factory,
	pullRequest *models.FactoryPullRequest,
	closure githubPullRequestClosure,
) error {
	outcome, err := applyGitHubPullRequestClosed(
		db,
		factory,
		pullRequest,
		closure.merged,
		closure.mergedAt,
		closure.closedAt,
		closure.automation,
	)
	if err != nil {
		return err
	}
	identity := ""
	if closure.automation != nil {
		identity = closure.automation.AppName
	}
	if outcome.newlyMerged {
		captureExternalFactoryProductEvent(
			db,
			factory,
			pullRequest.WorkOrderID,
			productanalytics.EventFactoryTaskMerged,
			productanalytics.StableEventID(productanalytics.EventFactoryTaskMerged, pullRequest.ID.String()),
			models.ProviderGitHub,
			identity,
			productanalytics.Properties{
				"provider":     models.ProviderGitHub,
				"merge_source": closure.source,
			},
		)
	}
	if !outcome.closed {
		return nil
	}
	if outcome.result == models.FactoryWorkOrderResultPRClosed {
		captureExternalFactoryProductEvent(
			db,
			factory,
			pullRequest.WorkOrderID,
			productanalytics.EventFactoryTaskRejected,
			productanalytics.StableEventID(productanalytics.EventFactoryTaskRejected, pullRequest.WorkOrderID.String(), models.FactoryWorkOrderResultPRClosed),
			models.ProviderGitHub,
			identity,
			productanalytics.Properties{"rejection_source": "pull_request_closed"},
		)
	}
	PublishWorkOrderClosed(
		db,
		factory.OrganizationID,
		factory,
		outcome.order,
		nil,
		outcome.fromState,
		outcome.result,
		false,
		outcome.leftColumn,
	)
	messages.PublishWorkOrderRunCancellations(db, outcome.order)
	return nil
}

func applyGitHubPullRequestClosed(
	db *gorm.DB,
	factory *models.Factory,
	pullRequest *models.FactoryPullRequest,
	merged bool,
	mergedAt, closedAt *time.Time,
	automation *factoryevents.AutomationRef,
) (*factoryPullRequestCloseResult, error) {
	var outcome *factoryPullRequestCloseResult
	err := db.Transaction(func(tx *gorm.DB) error {
		// Startup and merge lock the task before the PR.
		if err := models.LockFactoryWorkOrder(tx, pullRequest.WorkOrderID); err != nil {
			return err
		}
		if err := pullRequest.LockForUpdate(tx); err != nil {
			return err
		}
		wasMerged := pullRequest.State == models.FactoryPullRequestStateMerged
		if err := stampFactoryPullRequestClosed(tx, pullRequest, merged, mergedAt, closedAt); err != nil {
			return err
		}
		closed, err := closeFactoryWorkOrderForPullRequest(tx, factory, pullRequest, merged, automation)
		if err != nil {
			return err
		}
		closed.newlyMerged = merged && !wasMerged
		outcome = closed
		return nil
	})
	return outcome, err
}

func stampFactoryPullRequestClosed(
	tx *gorm.DB,
	pullRequest *models.FactoryPullRequest,
	merged bool,
	mergedAt, closedAt *time.Time,
) error {
	if merged {
		if pullRequest.State == models.FactoryPullRequestStateMerged {
			return nil
		}
		state := models.FactoryPullRequestStateMerged
		return pullRequest.Update(tx, models.FactoryPullRequestPatch{
			State:    &state,
			MergedAt: mergedAt,
		})
	}
	if pullRequest.State == models.FactoryPullRequestStateClosed {
		return nil
	}
	state := models.FactoryPullRequestStateClosed
	return pullRequest.Update(tx, models.FactoryPullRequestPatch{
		State:    &state,
		ClosedAt: closedAt,
	})
}

func closeFactoryWorkOrderForPullRequest(
	tx *gorm.DB,
	factory *models.Factory,
	pullRequest *models.FactoryPullRequest,
	merged bool,
	automation *factoryevents.AutomationRef,
) (*factoryPullRequestCloseResult, error) {
	order, err := factory.FindWorkOrder(tx, pullRequest.WorkOrderID)
	if err != nil {
		return nil, err
	}
	if err := order.LockForUpdate(tx); err != nil {
		return nil, err
	}

	outcome := &factoryPullRequestCloseResult{
		order:     order,
		fromState: order.State,
		result:    models.FactoryWorkOrderResultPRClosed,
	}
	if merged {
		outcome.result = models.FactoryWorkOrderResultCompleted
	}
	if !order.IsOpen() {
		return outcome, nil
	}

	result, done, err := order.PullRequestCloseOutcome(tx)
	if err != nil {
		return nil, err
	}
	if !done {
		return outcome, nil
	}
	outcome.result = result
	leftColumn, err := models.WorkOrderBoardColumn(tx, order)
	if err != nil {
		return nil, err
	}
	outcome.leftColumn = leftColumn

	if _, err := order.UpdateStatus(tx, models.FactoryWorkOrderStatusUpdate{
		ToState:    models.FactoryWorkOrderStateClosed,
		Result:     outcome.result,
		Automation: automation,
		SkipSame:   true,
	}); err != nil {
		return nil, err
	}
	outcome.order = order
	outcome.closed = true
	return outcome, nil
}

func githubCloseAutomation(payload githubMergeabilityWebhookPayload, merged bool) *factoryevents.AutomationRef {
	if payload.PullRequest == nil {
		return githubUserAutomation(payload.Sender)
	}
	if merged && payload.PullRequest.MergedBy != nil {
		return githubUserAutomation(payload.PullRequest.MergedBy)
	}
	return githubUserAutomation(payload.Sender)
}

func githubUserAutomation(user *githubWebhookUser) *factoryevents.AutomationRef {
	if user == nil {
		return nil
	}
	login := strings.TrimSpace(user.Login)
	if login == "" {
		return nil
	}
	name := strings.TrimSpace(user.Name)
	if name == "" {
		name = login
	}
	htmlURL := strings.TrimSpace(user.HTMLURL)
	if htmlURL == "" {
		htmlURL = githubcommon.DotCom().ProfileURL(login)
	}
	return &factoryevents.AutomationRef{
		AppName:  login,
		NodeName: name,
		NodeID:   htmlURL,
	}
}

func parseGitHubTimestamp(value string) *time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return &parsed
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return &parsed
	}
	return nil
}
