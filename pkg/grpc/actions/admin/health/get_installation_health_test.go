package health

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/superplanehq/superplane/pkg/authentication"
	"github.com/superplanehq/superplane/pkg/crypto"
	"github.com/superplanehq/superplane/pkg/database"
	"github.com/superplanehq/superplane/pkg/models"
	pb "github.com/superplanehq/superplane/pkg/protos/admin/health"
	"github.com/superplanehq/superplane/test/support"
)

func getHealth(t *testing.T, r *support.ResourceRegistry) *pb.GetInstallationHealthResponse {
	t.Helper()
	response, err := GetInstallationHealth(authentication.SetAccountIDInMetadata(t.Context(), r.Account.ID.String()))
	require.NoError(t, err)
	return response
}

func Test__GetInstallationHealth__ReportsNoProblemForUnknownDetails(t *testing.T) {
	r := support.Setup(t)
	t.Setenv("BLOB_STORAGE_PROVIDER", "gcs")

	response := getHealth(t, r)

	assert.Empty(t, response.Problems)
	assert.True(t, response.DatabaseAvailable)
	assert.True(t, response.MessageBrokerAvailable)
	assert.Nil(t, response.FleetManagerLastContactAt)
	assert.Nil(t, response.FilesFreeBytes)
	assert.Nil(t, response.ClaudeTokenExpiresAt)
}

func Test__GetInstallationHealth__ReportsASilentFleetManager(t *testing.T) {
	r := support.Setup(t)
	db := database.DB(t.Context())
	token := models.NewUserAPIToken(r.User, models.LocalFleetManagerTokenName, crypto.HashToken("fleet-manager"))
	require.NoError(t, models.CreateUserAPIToken(db, token))

	require.NoError(t, models.TouchUserAPITokenLastUsed(db, token.ID, time.Now()))
	response := getHealth(t, r)
	assert.NotContains(t, response.Problems, pb.HealthProblem_HEALTH_PROBLEM_FLEET_MANAGER_SILENT)

	lastContact := time.Now().Add(-10 * time.Minute)
	require.NoError(t, models.TouchUserAPITokenLastUsed(db, token.ID, lastContact))
	response = getHealth(t, r)
	assert.Contains(t, response.Problems, pb.HealthProblem_HEALTH_PROBLEM_FLEET_MANAGER_SILENT)
	assert.WithinDuration(t, lastContact, response.FleetManagerLastContactAt.AsTime(), time.Second)
}

func Test__GetInstallationHealth__ReportsAnUnavailableBrokerWithoutItsPassword(t *testing.T) {
	r := support.Setup(t)
	t.Setenv("RABBITMQ_URL", "amqp://guest:guest@127.0.0.1:1/")

	response := getHealth(t, r)

	assert.False(t, response.MessageBrokerAvailable)
	assert.Contains(t, response.Problems, pb.HealthProblem_HEALTH_PROBLEM_MESSAGE_BROKER_UNAVAILABLE)
}

func Test__GetInstallationHealth__ReportsTheClaudeExpiryOfTheSignedInAccount(t *testing.T) {
	r := support.Setup(t)
	db := database.DB(t.Context())
	connection := models.NewClaudeConnection(r.Organization.ID, r.User, time.Now())
	connection.Status = models.ClaudeConnectionStatusReady
	expiresAt := time.Now().Add(30 * 24 * time.Hour)
	connection.ExpiresAt = &expiresAt
	connection.TokenCiphertext = []byte("ciphertext")
	connection.CredentialVersion = 1
	require.NoError(t, db.Create(connection).Error)

	response := getHealth(t, r)
	assert.NotContains(t, response.Problems, pb.HealthProblem_HEALTH_PROBLEM_CLAUDE_TOKEN_EXPIRES)
	assert.WithinDuration(t, expiresAt, response.ClaudeTokenExpiresAt.AsTime(), time.Second)

	expired := time.Now().Add(-time.Hour)
	require.NoError(t, db.Model(connection).Update("expires_at", expired).Error)
	response = getHealth(t, r)
	assert.Contains(t, response.Problems, pb.HealthProblem_HEALTH_PROBLEM_CLAUDE_TOKEN_EXPIRES)

	otherAccount, err := models.CreateAccount("Other", "other-admin@example.com")
	require.NoError(t, err)
	other, err := GetInstallationHealth(authentication.SetAccountIDInMetadata(t.Context(), otherAccount.ID.String()))
	require.NoError(t, err)
	assert.Nil(t, other.ClaudeTokenExpiresAt)
}

func Test__GetInstallationHealth__ReadsTheFreeSpaceOfLocalFiles(t *testing.T) {
	r := support.Setup(t)
	t.Setenv("BLOB_STORAGE_PROVIDER", "filesystem")
	t.Setenv("BLOB_STORAGE_LOCAL_PATH", t.TempDir())

	response := getHealth(t, r)

	require.NotNil(t, response.FilesFreeBytes)
	assert.Positive(t, *response.FilesFreeBytes)
}

func Test__DiskSpace__IsLowOnlyWhenBothLimitsAreReached(t *testing.T) {
	const gigabyte = 1_000_000_000
	assert.True(t, diskSpace{free: 2 * gigabyte, total: 100 * gigabyte}.low())
	assert.False(t, diskSpace{free: 1 * gigabyte, total: 2 * gigabyte}.low(), "a small volume with free space")
	assert.False(t, diskSpace{free: 20 * gigabyte, total: 1000 * gigabyte}.low(), "a large disk with free space")
}
