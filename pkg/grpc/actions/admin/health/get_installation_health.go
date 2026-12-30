package health

import (
	"context"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"
	log "github.com/sirupsen/logrus"
	"github.com/superplanehq/superplane/pkg/authentication"
	"github.com/superplanehq/superplane/pkg/blob"
	"github.com/superplanehq/superplane/pkg/config"
	"github.com/superplanehq/superplane/pkg/database"
	grpcerrors "github.com/superplanehq/superplane/pkg/grpc/errors"
	"github.com/superplanehq/superplane/pkg/models"
	pb "github.com/superplanehq/superplane/pkg/protos/admin/health"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gorm"
)

const (
	brokerTimeout = 3 * time.Second

	// The Fleet Manager asks for work at least every 30 seconds.
	fleetManagerSilence = 3 * time.Minute

	claudeExpiryNotice = 14 * 24 * time.Hour

	// Both limits must be reached. A small volume and a large disk need
	// different values.
	lowDiskBytes   = 5_000_000_000
	lowDiskPercent = 10
)

type diskSpace struct {
	free  uint64
	total uint64
}

func (d diskSpace) low() bool {
	return d.free < lowDiskBytes && d.free < d.total/100*lowDiskPercent
}

// GetInstallationHealth reports the state of the parts that SuperPlane needs.
// The admin router permits only installation administrators.
func GetInstallationHealth(ctx context.Context) (*pb.GetInstallationHealthResponse, error) {
	accountID, ok := authentication.GetAccountIDFromMetadata(ctx)
	if !ok {
		return nil, grpcerrors.Unauthenticated(nil, "Account authentication is required.")
	}
	account, err := uuid.Parse(accountID)
	if err != nil {
		return nil, grpcerrors.InvalidArgument(err, "Invalid account ID.")
	}

	response := &pb.GetInstallationHealthResponse{}
	if err := readDatabase(database.DB(ctx), account, time.Now(), response); err != nil {
		log.WithError(err).Error("installation health: database is not available")
		response.Problems = append(response.Problems, pb.HealthProblem_HEALTH_PROBLEM_DATABASE_UNAVAILABLE)
	}

	response.MessageBrokerAvailable = messageBrokerAvailable()
	if !response.MessageBrokerAvailable {
		response.Problems = append(response.Problems, pb.HealthProblem_HEALTH_PROBLEM_MESSAGE_BROKER_UNAVAILABLE)
	}

	if disk := filesDiskSpace(); disk != nil {
		free := int64(disk.free) // #nosec G115 -- no disk has more than 8 exabytes.
		response.FilesFreeBytes = &free
		if disk.low() {
			response.Problems = append(response.Problems, pb.HealthProblem_HEALTH_PROBLEM_LOW_DISK_SPACE)
		}
	}
	return response, nil
}

func readDatabase(tx *gorm.DB, accountID uuid.UUID, now time.Time, response *pb.GetInstallationHealthResponse) error {
	fleetManager, err := models.FindLocalFleetManagerToken(tx)
	if err != nil {
		return err
	}
	activeRunners, err := models.CountActiveRunners(tx)
	if err != nil {
		return err
	}
	claudeExpiry, err := models.FindFirstClaudeExpiryForAccount(tx, accountID)
	if err != nil {
		return err
	}

	response.DatabaseAvailable = true
	response.ActiveRunners = activeRunners
	if fleetManager != nil && fleetManager.LastUsedAt != nil {
		response.FleetManagerLastContactAt = timestamppb.New(*fleetManager.LastUsedAt)
		if now.Sub(*fleetManager.LastUsedAt) > fleetManagerSilence {
			response.Problems = append(response.Problems, pb.HealthProblem_HEALTH_PROBLEM_FLEET_MANAGER_SILENT)
		}
	}
	if claudeExpiry != nil {
		response.ClaudeTokenExpiresAt = timestamppb.New(*claudeExpiry)
		if claudeExpiry.Sub(now) < claudeExpiryNotice {
			response.Problems = append(response.Problems, pb.HealthProblem_HEALTH_PROBLEM_CLAUDE_TOKEN_EXPIRES)
		}
	}
	return nil
}

func messageBrokerAvailable() bool {
	url, err := config.RabbitMQURL()
	if err != nil {
		return false
	}
	connection, err := amqp.DialConfig(url, amqp.Config{Dial: amqp.DefaultDial(brokerTimeout)})
	if err != nil {
		// The error can contain the address with its password.
		log.Error("installation health: message broker is not available")
		return false
	}
	_ = connection.Close()
	return true
}

// filesDiskSpace returns nil when the uploaded files are not on a local disk.
func filesDiskSpace() *diskSpace {
	path := strings.TrimSpace(os.Getenv("BLOB_STORAGE_LOCAL_PATH"))
	if strings.TrimSpace(os.Getenv("BLOB_STORAGE_PROVIDER")) != blob.ProviderFilesystem || path == "" {
		return nil
	}
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		log.WithError(err).Error("installation health: cannot read the free disk space")
		return nil
	}
	blockSize := uint64(stat.Bsize) // #nosec G115 -- a block size is never negative.
	return &diskSpace{free: stat.Bavail * blockSize, total: stat.Blocks * blockSize}
}
