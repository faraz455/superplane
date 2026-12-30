package messages

import (
	"errors"

	"github.com/google/uuid"
	log "github.com/sirupsen/logrus"
	"github.com/superplanehq/superplane/pkg/models"
	"github.com/superplanehq/superplane/pkg/models/factory"
	"gorm.io/gorm"
)

// PublishWorkOrderRunFailed tells the people of a task that a line run failed
// and waits for a person. A run that is not part of a task, a run that did not
// fail, and a run of a closed task send nothing.
func PublishWorkOrderRunFailed(tx *gorm.DB, runID uuid.UUID) {
	message, ok, err := workOrderRunFailedMessage(tx, runID)
	if err != nil {
		log.WithError(err).Warnf("Failed to build run-failed notification for run %s", runID)
		return
	}
	if !ok {
		return
	}
	if err := publishWorkOrderNotification(message); err != nil {
		log.WithError(err).Warnf("Failed to publish run-failed notification for run %s", runID)
	}
}

func workOrderRunFailedMessage(tx *gorm.DB, runID uuid.UUID) (FactoryWorkOrderNotificationMessage, bool, error) {
	step, err := models.FindWorkOrderExecutionByRunID(tx, runID)
	if errors.Is(err, models.ErrFactoryWorkOrderExecutionNotFound) {
		return FactoryWorkOrderNotificationMessage{}, false, nil
	}
	if err != nil {
		return FactoryWorkOrderNotificationMessage{}, false, err
	}
	if step.Result != models.CanvasRunResultFailed {
		return FactoryWorkOrderNotificationMessage{}, false, nil
	}

	order, err := models.FindUnscopedWorkOrder(tx, step.WorkOrderID)
	if err != nil {
		return FactoryWorkOrderNotificationMessage{}, false, err
	}
	if order.State != models.FactoryWorkOrderStateOpen {
		return FactoryWorkOrderNotificationMessage{}, false, nil
	}

	nodeName, err := failedNodeName(tx, runID)
	if err != nil {
		return FactoryWorkOrderNotificationMessage{}, false, err
	}
	return FactoryWorkOrderNotificationMessage{
		OrganizationID: order.OrganizationID.String(),
		FactoryID:      order.FactoryID.String(),
		OrderID:        order.ID.String(),
		EventType:      factory.EventTypeOrderRunFailed,
		RunName:        step.StepName,
		FailedNodeName: nodeName,
	}, true, nil
}

// failedNodeName reads the name of the first node that failed. The error text
// of the node stays out: it can contain output of the task.
func failedNodeName(tx *gorm.DB, runID uuid.UUID) (string, error) {
	var names []string
	err := tx.Model(&models.CanvasNodeExecution{}).
		Joins("JOIN workflow_nodes ON workflow_nodes.workflow_id = workflow_node_executions.workflow_id AND workflow_nodes.node_id = workflow_node_executions.node_id").
		Where("workflow_node_executions.run_id = ?", runID).
		Where("workflow_node_executions.result = ?", models.CanvasNodeExecutionResultFailed).
		Where("workflow_node_executions.result_reason = ?", models.CanvasNodeExecutionResultReasonError).
		Order("workflow_node_executions.updated_at").
		Limit(1).
		Pluck("workflow_nodes.name", &names).Error
	if err != nil || len(names) == 0 {
		return "", err
	}
	return names[0], nil
}
