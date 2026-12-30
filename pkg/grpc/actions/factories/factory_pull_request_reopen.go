package factories

import (
	log "github.com/sirupsen/logrus"
	"github.com/superplanehq/superplane/pkg/grpc/actions/messages"
	"github.com/superplanehq/superplane/pkg/models"
	factoryevents "github.com/superplanehq/superplane/pkg/models/factory"
	"gorm.io/gorm"
)

func reopenFactoryPullRequestsFromGitHub(
	db *gorm.DB,
	integration *models.Integration,
	payload githubMergeabilityWebhookPayload,
) {
	pullRequests, err := models.ListGitHubFactoryPullRequestsForWebhook(
		db,
		integration.OrganizationID,
		payload.Repository.FullName,
		[]int64{payload.PullRequest.Number},
	)
	if err != nil {
		log.WithError(err).Warn("factory pull request: failed to list reopened pull requests")
		return
	}
	for i := range pullRequests {
		if err := reopenFactoryPullRequest(db, &pullRequests[i], payload); err != nil {
			log.WithError(err).Warnf("factory pull request: failed to reopen pull request %s", pullRequests[i].ID)
		}
	}
}

func reopenFactoryPullRequest(db *gorm.DB, pullRequest *models.FactoryPullRequest, payload githubMergeabilityWebhookPayload) error {
	factory, err := models.FindFactory(db, pullRequest.OrganizationID, pullRequest.FactoryID)
	if err != nil {
		return err
	}
	order, err := factory.FindWorkOrder(db, pullRequest.WorkOrderID)
	if err != nil {
		return err
	}
	automation := githubUserAutomation(payload.Sender)
	pullRequestOpened, taskOpened, err := pullRequest.Reopen(db, order, models.FactoryPullRequestDraftStateSnapshot{
		Draft:     payload.PullRequest.Draft != nil && *payload.PullRequest.Draft,
		UpdatedAt: payload.PullRequest.UpdatedAt,
	}, automation)
	if err != nil || !pullRequestOpened {
		return err
	}
	if err := publishFactoryWorkOrderUpdated(factory.ID.String(), order.ID.String(), factoryevents.EventTypeOrderPullRequestUpdated); err != nil {
		log.WithError(err).Warnf("factory pull request: failed to publish update for order %s", order.ID)
	}
	if taskOpened {
		publishTaskReopenedFromGitHub(db, factory, order, automation)
	}
	return nil
}

func publishTaskReopenedFromGitHub(
	db *gorm.DB,
	factory *models.Factory,
	order *models.FactoryWorkOrder,
	automation *factoryevents.AutomationRef,
) {
	if err := publishFactoryWorkOrderUpdated(factory.ID.String(), order.ID.String(), factoryevents.EventTypeOrderStatusUpdated); err != nil {
		log.WithError(err).Warnf("factory pull request: failed to publish update for order %s", order.ID)
	}
	if err := StartColumnLeaveCustomAutomations(db, factory, order, models.CanvasColumnKeyDone, ""); err != nil {
		log.WithError(err).Warnf("factory pull request: failed to start Done leave automation for order %s", order.ID)
	}
	notification := messages.FactoryWorkOrderNotificationMessage{
		OrganizationID: factory.OrganizationID.String(),
		FactoryID:      factory.ID.String(),
		OrderID:        order.ID.String(),
		EventType:      factoryevents.EventTypeOrderStatusUpdated,
		FromState:      models.FactoryWorkOrderStateClosed,
		ToState:        order.State,
	}
	if automation != nil {
		notification.ActorName = automation.AppName
	}
	if err := notification.Publish(); err != nil {
		log.WithError(err).Warnf("factory pull request: failed to publish notification for order %s", order.ID)
	}
}
