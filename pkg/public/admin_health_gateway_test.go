package public

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/superplanehq/superplane/pkg/models"
	"github.com/superplanehq/superplane/test/support"
)

func TestAdminHealthGatewayPermitsOnlyInstallationAdmins(t *testing.T) {
	server, resource, accountToken := setupAdminTestServer(t)
	registerTestGRPCGateway(
		t,
		server,
		resource.AuthService,
		resource.Registry,
		resource.Encryptor,
		support.NewOIDCProvider(),
	)
	request := requestParams{method: http.MethodGet, path: "/admin/api/installation/health", authCookie: accountToken}

	response := execRequest(server, request)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), `"databaseAvailable":true`)

	require.NoError(t, models.DemoteFromInstallationAdmin(resource.Account.ID.String()))
	response = execRequest(server, request)
	assert.Equal(t, http.StatusNotFound, response.Code)

	response = execRequest(server, requestParams{method: http.MethodGet, path: "/admin/api/installation/health"})
	assert.Equal(t, http.StatusUnauthorized, response.Code)
}
