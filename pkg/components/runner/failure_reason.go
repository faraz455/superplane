package runner

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/superplanehq/superplane/pkg/core"
	"github.com/superplanehq/superplane/pkg/runners/api"
)

const claudeFinishedEventType = "runnerClaudeCode.finished"

// failureKind groups the causes that need the same action.
type failureKind string

const (
	failureAccess     failureKind = "access"
	failureUsageLimit failureKind = "usage_limit"
	failureSignIn     failureKind = "sign_in"
	failureTimeout    failureKind = "timeout"
	failureRunnerLost failureKind = "runner_lost"
	failureTemporary  failureKind = "temporary"
	failureStep       failureKind = "step"
	failureOther      failureKind = "other"
)

const maxFailureDetailRunes = 1000

// recordedFailure is the "failure" field that step_failure.js and run.js
// write to the task result.
type recordedFailure struct {
	Source        string `json:"source"`
	Step          string `json:"step"`
	ExitCode      int    `json:"exit_code"`
	Message       string `json:"message"`
	LimitResetsAt int64  `json:"limit_resets_at"`
	// Retries is how many times the agent already continued its session
	// after this failure.
	Retries int `json:"retries"`
}

// failureReason says why a task failed and what the user can do about it.
// Summary and Advice are fixed texts. Detail is output from the task, so it
// can contain private text.
type failureReason struct {
	Kind     failureKind
	Summary  string
	Detail   string
	Advice   string
	ResetsAt time.Time
	Retries  int
}

func (r failureReason) Message() string {
	detail := r.Detail
	if detail != "" {
		detail = "\n" + detail + "\n"
	}
	return joinSentences(r.Summary, detail, r.Advice)
}

// SafeMessage leaves out the task output.
func (r failureReason) SafeMessage() string {
	return joinSentences(r.Summary, "", r.Advice)
}

func joinSentences(summary, detail, advice string) string {
	if detail == "" {
		return strings.TrimSpace(summary + " " + advice)
	}
	return strings.TrimSpace(summary + detail + advice)
}

var (
	accessFailurePattern = regexp.MustCompile(`(?i)resource not accessible by|bad credentials|could not authenticate to the remote|authentication failed for|permission to \S+ denied|returned error: 40[13]\b|github does not allow|could not read (username|password)|terminal prompts disabled`)

	usageLimitPattern = regexp.MustCompile(`(?i)(usage|session|weekly|5-hour|five-hour|opus|sonnet) limit|hit your [^.\n]*limit`)
	signInPattern     = regexp.MustCompile(`(?i)oauth token (has )?(expired|been revoked|revoked)|authentication_error|invalid (api key|oauth token|bearer token)|please run /login|not logged in`)

	providerTemporaryPattern = regexp.MustCompile(`(?i)\b(429|500|502|503|504|529)\b|overloaded|too many requests|rate limit|internal server error|service unavailable|bad gateway|connection error|request timed out|fetch failed|socket hang up|econnreset|etimedout|eai_again|econnrefused`)

	// A step can run tests, and their output can contain almost any word. Only
	// match messages from the network and from the tools that load the work.
	networkTemporaryPattern = regexp.MustCompile(`(?i)could not resolve host|temporary failure in name resolution|connection (reset by peer|refused|timed out)|econnreset|etimedout|eai_again|the remote end hung up unexpectedly|returned error: (429|5\d\d)\b|superplane (could|did) not answer|did not answer in time`)
)

// taskFailureReason explains a failed Claude task. Other agents keep their
// own provider errors.
func taskFailureReason(task *core.RunnerTask, finishedEventType string, configuration any) *failureReason {
	if finishedEventType != claudeFinishedEventType || taskCanceled(task) {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(task.State), "lost") {
		return &failureReason{
			Kind:    failureRunnerLost,
			Summary: "The runner stopped before the agent finished.",
			Advice:  "Retry the run.",
		}
	}
	if strings.Contains(task.ErrorMessage, "timed out") {
		return timeoutFailure(configuration)
	}

	if strings.Contains(task.ErrorMessage, api.CredentialRenewalError) {
		return &failureReason{
			Kind:    failureTemporary,
			Summary: "The runner lost its connection to SuperPlane.",
			Advice:  "Retry the run.",
		}
	}

	failure := recordedTaskFailure(task.Result)
	if failure == nil {
		return unrecordedFailure(task)
	}
	reason := stepFailure(failure)
	if failure.Source == "agent" {
		reason = agentFailure(failure)
	}
	reason.Retries = failure.Retries
	return reason
}

func recordedTaskFailure(result json.RawMessage) *recordedFailure {
	var payload struct {
		Failure *recordedFailure `json:"failure"`
	}
	if len(result) == 0 || json.Unmarshal(result, &payload) != nil || payload.Failure == nil {
		return nil
	}
	return payload.Failure
}

func timeoutFailure(configuration any) *failureReason {
	limit := "its time limit"
	if config, ok := configuration.(map[string]any); ok {
		if seconds, ok := asInt(config["executionTimeoutSeconds"]); ok && seconds >= 60 {
			limit = fmt.Sprintf("its time limit of %d minutes", seconds/60)
		}
	}
	return &failureReason{
		Kind:    failureTimeout,
		Summary: "The agent did not finish in " + limit + ".",
		Advice:  "Split the task into smaller tasks, or increase the execution timeout of the agent.",
	}
}

func unrecordedFailure(task *core.RunnerTask) *failureReason {
	return &failureReason{
		Kind:    failureOther,
		Summary: "The agent task failed.",
		Detail:  limitDetail(task.ErrorMessage),
		Advice:  "Open the agent logs to find the cause.",
	}
}

func agentFailure(failure *recordedFailure) *failureReason {
	detail := limitDetail(failure.Message)
	switch {
	case usageLimitPattern.MatchString(failure.Message) || (failure.LimitResetsAt > 0 && !signInPattern.MatchString(failure.Message)):
		reason := &failureReason{
			Kind:    failureUsageLimit,
			Summary: "Claude reached the usage limit of the subscription.",
			Detail:  detail,
			Advice:  "Retry the run after the limit resets.",
		}
		if failure.LimitResetsAt > 0 {
			reason.ResetsAt = time.Unix(failure.LimitResetsAt, 0).UTC()
			reason.Advice = "Retry the run after the limit resets on " + formatFailureTime(reason.ResetsAt) + "."
		}
		return reason
	case signInPattern.MatchString(failure.Message):
		return &failureReason{
			Kind:    failureSignIn,
			Summary: "Claude did not accept the sign-in.",
			Detail:  detail,
			Advice:  "Reconnect Claude in Settings > Claude Code, then retry the run.",
		}
	case providerTemporaryPattern.MatchString(failure.Message):
		return &failureReason{
			Kind:    failureTemporary,
			Summary: "Claude was temporarily not available.",
			Detail:  detail,
			Advice:  "Retry the run.",
		}
	}
	return &failureReason{
		Kind:    failureOther,
		Summary: "Claude stopped with an error.",
		Detail:  detail,
		Advice:  "Open the agent logs to find the cause.",
	}
}

// The checks of a task repeat text that the agent wrote. That text can name
// any error, so it says nothing about the network or the access of the step.
var (
	blockedTaskPattern = regexp.MustCompile(`(?s)^The task is blocked\.\s*(.*?)\s*(A retry will not help\..*)?$`)
	agentReportPattern = regexp.MustCompile(`call report_verification with all results`)
)

func stepFailure(failure *recordedFailure) *failureReason {
	if blocked := blockedTaskPattern.FindStringSubmatch(strings.TrimSpace(failure.Message)); blocked != nil {
		return &failureReason{
			Kind:    failureStep,
			Summary: "The agent cannot complete this task.",
			Detail:  limitDetail(blocked[1]),
			Advice:  "Solve the cause, then retry the run.",
		}
	}
	reason := &failureReason{
		Kind:    failureStep,
		Summary: fmt.Sprintf("The step %q failed with exit code %d.", failure.Step, failure.ExitCode),
		Detail:  limitDetail(failure.Message),
		Advice:  "Open the agent logs for the full output of the step.",
	}
	switch {
	case agentReportPattern.MatchString(failure.Message):
	case accessFailurePattern.MatchString(failure.Message):
		reason.Kind = failureAccess
		reason.Advice = `Give the GitHub token or GitHub App access to this repository with "Contents: Read and write" and "Pull requests: Read and write", then retry the run.`
	case networkTemporaryPattern.MatchString(failure.Message):
		reason.Kind = failureTemporary
		reason.Advice = "This looks like a temporary network problem. Retry the run."
	}
	return reason
}

// limitDetail keeps the end, because a command reports its error last.
func limitDetail(detail string) string {
	runes := []rune(strings.TrimSpace(detail))
	if len(runes) <= maxFailureDetailRunes {
		return string(runes)
	}
	return "…" + string(runes[len(runes)-maxFailureDetailRunes:])
}

func formatFailureTime(at time.Time) string {
	return at.UTC().Format("2 January at 15:04 UTC")
}
