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

func TestPullRequestRepairsRecoverWithClaudeOnly(t *testing.T) {
	for component, expected := range map[string]any{runnerClaudeCode: 2, models.SuperPlaneRunnerComponent: nil} {
		request := prFeedbackBuildRequest{Agent: &intakeAgent{Component: component}}
		assert.Equal(t, expected, prFeedbackRunnerConfiguration(request)["recoveryAttempts"], component)
		assert.Equal(t, expected, prFeedbackChecksRunnerConfiguration(request)["recoveryAttempts"], component)
	}
}
