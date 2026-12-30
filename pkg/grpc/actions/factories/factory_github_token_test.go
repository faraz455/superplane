package factories

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/superplanehq/superplane/pkg/core"
	"github.com/superplanehq/superplane/pkg/database"
	githubcommon "github.com/superplanehq/superplane/pkg/integrations/github/common"
	"github.com/superplanehq/superplane/pkg/models"
	"github.com/superplanehq/superplane/pkg/workers/contexts"
	"github.com/superplanehq/superplane/test/support"
	"gorm.io/datatypes"
)

func TestFreshGitHubTokenComesFromTheConnectionOfTheWorkspace(t *testing.T) {
	r := support.Setup(t)
	db := database.DB(t.Context())
	deps := IntakeDependencies{Registry: r.Registry, Encryptor: r.Encryptor}
	factory, err := models.CreateFactory(db, r.Organization.ID, support.RandomName("factory"), "", "")
	require.NoError(t, err)

	_, err = FreshGitHubToken(db, deps, factory)
	require.ErrorIs(t, err, ErrTaskPullRequestGitHubNotConnected)

	integration, err := models.CreateIntegration(uuid.New(), r.Organization.ID, models.ProviderGitHub, support.RandomName("github"), nil)
	require.NoError(t, err)
	integration.State = models.IntegrationStateReady
	setup := datatypes.NewJSONType(models.SetupState{})
	integration.SetupState = &setup
	integration.Properties = datatypes.JSONSlice[core.IntegrationPropertyDefinition]{
		{Name: githubcommon.PropertyAuthMethod, Value: githubcommon.AuthMethodPAT},
	}
	require.NoError(t, db.Save(integration).Error)
	require.NoError(t, contexts.NewIntegrationSecretStorage(db, r.Encryptor, integration).Create(core.IntegrationSecretDefinition{
		Name: githubcommon.SecretPAT, Value: "current-token",
	}))
	integrationID, provider := integration.ID.String(), models.ProviderGitHub
	require.NoError(t, factory.UpdateOnboarding(db, models.FactoryOnboardingPatch{VCSIntegrationID: &integrationID, VCSProvider: &provider}))

	token, err := FreshGitHubToken(db, deps, factory)
	require.NoError(t, err)
	assert.Equal(t, "current-token", token)
}
