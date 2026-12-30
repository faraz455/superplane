package factories

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/superplanehq/superplane/pkg/authentication"
	"github.com/superplanehq/superplane/pkg/database"
	"github.com/superplanehq/superplane/pkg/models"
	factoryevents "github.com/superplanehq/superplane/pkg/models/factory"
	pb "github.com/superplanehq/superplane/pkg/protos/factories"
	"github.com/superplanehq/superplane/test/support"
	"gorm.io/gorm"
)

func Test__UpdateWorkOrderStatus__ConcurrentClosesRecordOneEvent(t *testing.T) {
	r := support.Setup(t)
	ctx := authentication.SetUserIdInMetadata(context.Background(), r.User.String())
	db := database.DB(t.Context())
	factory, err := models.CreateFactory(db, r.Organization.ID, support.RandomName("factory"), "", "")
	require.NoError(t, err)
	order, err := factory.CreateWorkOrder(db, "Ship it", "", &r.User, nil, nil)
	require.NoError(t, err)
	_, err = order.UpdateStatus(db, models.FactoryWorkOrderStatusUpdate{ToState: models.FactoryWorkOrderStateOpen, Actor: &r.User})
	require.NoError(t, err)

	statusEvents := func() int {
		events, err := order.ListEvents(db, 0, nil)
		require.NoError(t, err)
		count := 0
		for _, event := range events {
			if event.Type == factoryevents.EventTypeOrderStatusUpdated {
				count++
			}
		}
		return count
	}
	eventsBefore := statusEvents()

	results := make(chan error, 2)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, order.LockForUpdate(tx))
		for range 2 {
			go func() {
				_, err := UpdateWorkOrderStatus(ctx, r.Organization.ID.String(), &pb.UpdateWorkOrderStatusRequest{
					FactoryId: factory.ID.String(),
					OrderId:   order.ID.String(),
					State:     pb.WorkOrder_STATE_CLOSED,
					Result:    pb.WorkOrder_RESULT_COMPLETED,
				})
				results <- err
			}()
		}
		require.Eventually(t, func() bool {
			var waiting int64
			err := db.Raw("SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting).Error
			return err == nil && waiting == 2
		}, 10*time.Second, 20*time.Millisecond)
		return nil
	}))

	failed := 0
	for range 2 {
		if err := <-results; err != nil {
			failed++
		}
	}
	assert.Equal(t, 1, failed, "the second close must see that the task is closed")
	assert.Equal(t, eventsBefore+1, statusEvents())
}
