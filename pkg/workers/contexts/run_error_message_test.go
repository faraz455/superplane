package contexts_test

import (
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/superplanehq/superplane/pkg/database"
	"github.com/superplanehq/superplane/pkg/workers/contexts"
	"github.com/superplanehq/superplane/pkg/yaml"
)

func TestRunErrorMessageShowsTheCauseOfTheFailure(t *testing.T) {
	for _, provider := range []string{"github", "bitbucket"} {
		raw, err := os.ReadFile("../../grpc/actions/factories/templates/" + provider + "/line-implementation-multi-repo.canvas.yaml")
		require.NoError(t, err)
		canvas, err := yaml.CanvasFromYAML(raw)
		require.NoError(t, err)
		message := func(data map[string]any) any {
			for _, node := range canvas.Nodes() {
				if node.ID != "add-run-error" {
					continue
				}
				builder := contexts.NewNodeConfigurationBuilder(database.Conn(), uuid.New()).
					WithInput(map[string]any{"agent": map[string]any{"data": data}})
				resolved, err := builder.Build(map[string]any{"message": node.Configuration["message"]})
				require.NoError(t, err)
				return resolved["message"]
			}
			return nil
		}
		assert.Equal(t, `GitHub refused "main": {{ x }}`, message(map[string]any{"error": `GitHub refused "main": {{ x }}`}))
		assert.Contains(t, message(map[string]any{"status": "failed"}), "Open the agent logs", "an agent without a recorded cause")
	}
}
