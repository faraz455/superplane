package runner

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/superplanehq/superplane/pkg/core"
	"github.com/superplanehq/superplane/pkg/database"
	"github.com/superplanehq/superplane/pkg/models"
)

// FactoryImaginedLimitPrompt tells a factory coding agent not to invent a
// budget or a remaining context size. The application does not set one
// unless the task text sets one. The run does have a time limit, which
// runTimeLimitPrompt names.
const FactoryImaginedLimitPrompt = "Do not invent a token budget, a step limit, or a remaining context size. The application does not set one unless the task text sets one. Do not stop early, skip work, or change the setup because of an imagined limit. If the task text or this step sets a limit, follow that limit."

// AppendFactoryImaginedLimitPrompt returns a copy of steps with
// FactoryImaginedLimitPrompt added to each prompt step. A canvas that is
// not a factory app, and a planning session, are left unchanged. The
// original steps remain suitable for live-log previews and saved prompts.
func AppendFactoryImaginedLimitPrompt(ctx core.ExecutionContext, steps []AgentStep) []AgentStep {
	if !shouldAppendFactoryImaginedLimitPrompt(ctx) {
		return steps
	}
	return appendImaginedLimitPrompt(steps, runTimeLimitPrompt(ctx.Configuration))
}

// runTimeLimitPrompt names the time after which the runner stops the agent.
// An agent that does not know it can lose its work.
func runTimeLimitPrompt(configuration any) string {
	config, _ := configuration.(map[string]any)
	seconds, ok := asInt(config["executionTimeoutSeconds"])
	if !ok || seconds < 60 {
		return ""
	}
	return fmt.Sprintf("The run stops %d minutes after its start. All steps share this time. Use the date command when you need to know the time.", seconds/60)
}

func shouldAppendFactoryImaginedLimitPrompt(ctx core.ExecutionContext) bool {
	if !canvasBelongsToFactory(ctx) {
		return false
	}
	return !runBelongsToPlanningSession(ctx)
}

func runBelongsToPlanningSession(ctx core.ExecutionContext) bool {
	if ctx.RunID == uuid.Nil {
		return false
	}
	_, err := models.FindPlanningSessionByRun(database.DB(context.Background()), ctx.RunID)
	return err == nil
}

func appendImaginedLimitPrompt(steps []AgentStep, timeLimit string) []AgentStep {
	result := append([]AgentStep(nil), steps...)
	for i := range result {
		if NormalizeAgentStepType(result[i].Type) != AgentStepPrompt || result[i].Prompt == nil {
			continue
		}
		parts := []string{}
		if prompt := strings.TrimSpace(*result[i].Prompt); prompt != "" {
			parts = append(parts, prompt)
		}
		for _, text := range []string{FactoryImaginedLimitPrompt, timeLimit} {
			if text != "" && !strings.Contains(*result[i].Prompt, text) {
				parts = append(parts, text)
			}
		}
		combined := strings.Join(parts, "\n\n")
		result[i].Prompt = &combined
	}
	return result
}
