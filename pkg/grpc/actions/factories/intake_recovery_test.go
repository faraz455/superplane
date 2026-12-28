package factories

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/superplanehq/superplane/pkg/models"
)

func TestOnlyClaudePlanningRecovers(t *testing.T) {
	claude := intakeRefinementConfiguration(&intakeAgent{Component: runnerClaudeCode}, "")
	assert.Equal(t, 2, claude["recoveryAttempts"])

	other := intakeRefinementConfiguration(&intakeAgent{Component: models.SuperPlaneRunnerComponent}, "")
	assert.NotContains(t, other, "recoveryAttempts")
}
