package public

import (
	"errors"
	"net/http"
	"strings"

	runneraction "github.com/superplanehq/superplane/pkg/components/runner"
	"github.com/superplanehq/superplane/pkg/database"
	"github.com/superplanehq/superplane/pkg/models"
	factoryevents "github.com/superplanehq/superplane/pkg/models/factory"
)

const runnerOutcomeBodyMaxBytes = 16 * 1024

type runnerOutcomeRequest struct {
	Outcome string `json:"outcome"`
	Reason  string `json:"reason"`
}

var runnerOutcomeHeadlines = map[string]string{
	"no_change": "No change is necessary",
	"blocked":   "The agent cannot complete this task",
}

// handleRunnerReportOutcome shows on the task why the agent finished without
// a change. The note asks a person to decide.
func (s *Server) handleRunnerReportOutcome(w http.ResponseWriter, r *http.Request) {
	target, ok := s.runnerOwnerTarget(runneraction.ScopeArtifactsWrite)(w, r)
	if !ok {
		return
	}
	var request runnerOutcomeRequest
	if err := decodeRunnerJSON(w, r, &request, runnerOutcomeBodyMaxBytes); err != nil {
		return
	}
	headline, known := runnerOutcomeHeadlines[request.Outcome]
	if !known || strings.TrimSpace(request.Reason) == "" {
		http.Error(w, "outcome must be no_change or blocked, and reason is required", http.StatusBadRequest)
		return
	}
	_, err := target.order.SetStatusNote(database.DB(r.Context()), models.FactoryWorkOrderStatusNoteParams{
		Key:                 models.FactoryWorkOrderOutcomeNoteKey,
		Headline:            headline,
		Body:                request.Reason,
		ShowOnlyWhenWaiting: true,
		Run:                 &factoryevents.RunRef{ID: target.canvasRunID},
	})
	if errors.Is(err, models.ErrFactoryWorkOrderStatusNoteInvalid) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		writeRunnerTaskError(w, err)
		return
	}
	publishRunnerTaskUpdate(target.factory, target.order, factoryevents.EventTypeOrderStatusNoteUpdated)
	_ = writeJSON(w, http.StatusOK, map[string]any{"outcome": request.Outcome})
}

func (s *Server) handleRunnerClearOutcome(w http.ResponseWriter, r *http.Request) {
	target, ok := s.runnerOwnerTarget(runneraction.ScopeArtifactsWrite)(w, r)
	if !ok {
		return
	}
	if err := target.order.ClearStatusNote(database.DB(r.Context()), models.FactoryWorkOrderOutcomeNoteKey); err != nil {
		writeRunnerTaskError(w, err)
		return
	}
	publishRunnerTaskUpdate(target.factory, target.order, factoryevents.EventTypeOrderStatusNoteUpdated)
	_ = writeJSON(w, http.StatusOK, map[string]any{})
}
