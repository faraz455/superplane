package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/superplanehq/superplane/pkg/cursor"
	"github.com/superplanehq/superplane/pkg/runners/api"
	"github.com/superplanehq/superplane/pkg/runners/protocol"
)

func credentialResponse(status int, credential api.RunnerAccessToken) *http.Response {
	body, _ := json.Marshal(credential)
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(body))}
}

func TestRunnerRenewsCredentialsAfterAnOutageLongerThanTheirLife(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		deadline := start.Add(time.Hour)
		backUp := start.Add(20 * time.Minute)
		var calls atomic.Int32
		client := &http.Client{Transport: cursorTestTransport(func(r *http.Request) (*http.Response, error) {
			require.Equal(t, "/runner/v1/tasks/task/access-token", r.URL.Path)
			require.Equal(t, "Bearer runner-process-credential", r.Header.Get("Authorization"))
			now := time.Now()
			switch {
			case calls.Add(1) == 1:
				return credentialResponse(http.StatusOK, api.RunnerAccessToken{Token: "first", ExpiresAt: now.Add(5 * time.Minute), ExecutionDeadline: deadline}), nil
			case now.Before(start.Add(10 * time.Minute)):
				return nil, errors.New("connection refused")
			case now.Before(backUp):
				return credentialResponse(http.StatusServiceUnavailable, api.RunnerAccessToken{}), nil
			}
			expires := now.Add(5 * time.Minute)
			if deadline.Before(expires) {
				expires = deadline
			}
			return credentialResponse(http.StatusOK, api.RunnerAccessToken{Token: "second", ExpiresAt: expires, ExecutionDeadline: deadline}), nil
		})}
		agent := &Agent{HTTP: client, Config: Config{BaseURL: "http://api.test", Registration: protocol.Registration{AccessToken: "runner-process-credential"}}}
		task := &api.TaskPayload{ID: "task", Authorization: json.RawMessage(`{}`)}
		execution, cleanup, failures, err := agent.taskCredentials(t.Context(), task)
		require.NoError(t, err)
		directory := task.CredentialDirectory
		require.Equal(t, "first", string(mustReadAccessToken(t, directory)))
		require.NotContains(t, task.Environment, api.EnvironmentVariable{Name: "SUPERPLANE_RUNNER_TOKEN", Value: "first"})

		time.Sleep(time.Until(backUp) + credentialCheckInterval)
		synctest.Wait()
		require.NoError(t, execution.Err(), "the task must survive the outage")
		require.Equal(t, "second", string(mustReadAccessToken(t, directory)))

		require.ErrorIs(t, <-failures, context.DeadlineExceeded)
		require.False(t, time.Now().Before(deadline))
		cleanup()
		require.Error(t, execution.Err())
		require.NoDirExists(t, directory)
	})
}

func TestRunnerStopsWhenSuperPlaneRejectsTheRenewal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		client := &http.Client{Transport: cursorTestTransport(func(*http.Request) (*http.Response, error) {
			if calls.Add(1) > 1 {
				return credentialResponse(http.StatusForbidden, api.RunnerAccessToken{}), nil
			}
			return credentialResponse(http.StatusOK, api.RunnerAccessToken{Token: "first", ExpiresAt: time.Now().Add(5 * time.Minute), ExecutionDeadline: time.Now().Add(time.Hour)}), nil
		})}
		agent := &Agent{HTTP: client, Config: Config{BaseURL: "http://api.test"}}
		execution, cleanup, failures, err := agent.taskCredentials(t.Context(), &api.TaskPayload{ID: "task", Authorization: json.RawMessage(`{}`)})
		require.NoError(t, err)
		defer cleanup()
		require.ErrorIs(t, <-failures, errCredentialRenewal)
		require.EqualValues(t, 2, calls.Load())
		<-execution.Done()
	})
}

// Claude Code stops at 404 but repeats a request after 503.
func TestSubscriptionProxiesAskForARetryWhileTheGrantIsExpired(t *testing.T) {
	agent := &Agent{Config: Config{BaseURL: "http://api.test", TaskIsolation: &TaskIsolation{}}}
	expired := &api.RunnerAccessToken{ClaudeSubscriptionToken: "claude", CursorSubscriptionToken: "cursor", ExpiresAt: time.Now().Add(-time.Second)}
	status := func(proxy *subscriptionProxy, path, session string) int {
		request := httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}"))
		request.Header.Set("Authorization", "Bearer "+session)
		response := httptest.NewRecorder()
		proxy.server.Handler.ServeHTTP(response, request)
		return response.Code
	}

	claude, err := agent.startClaudeSubscriptionProxy(expired)
	require.NoError(t, err)
	defer claude.close()
	address, err := url.Parse(claude.url)
	require.NoError(t, err)
	require.Equal(t, http.StatusServiceUnavailable, status(claude, address.Path+"/v1/messages", ""))
	require.Equal(t, http.StatusNotFound, status(claude, address.Path+"/credentials", ""))

	cursorProxy, err := agent.startCursorProxy(expired)
	require.NoError(t, err)
	defer cursorProxy.close()
	var session struct{ Credential string }
	require.NoError(t, json.Unmarshal([]byte(cursorProxy.url), &session))
	require.Equal(t, http.StatusServiceUnavailable, status(cursorProxy, cursor.Bidi, session.Credential))
	require.Equal(t, http.StatusNotFound, status(cursorProxy, cursor.Bidi, "wrong"))
}

func TestClaudeProxyRenewsItsPrivateGrantWithoutExportingItToTheTask(t *testing.T) {
	var issued atomic.Int32
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/runner/v1/tasks/task/access-token":
			assert.Equal(t, "Bearer runner-process-credential", r.Header.Get("Authorization"))
			grant := "claude-renewed-grant"
			if issued.Add(1) == 1 {
				grant = "claude-initial-grant"
			}
			_ = json.NewEncoder(w).Encode(api.RunnerAccessToken{Token: "shared-tool-token", ClaudeSubscriptionToken: grant, ExpiresAt: time.Now().Add(time.Second)})
		case api.ClaudeSubscriptionPath + "/usage":
			if r.Header.Get("Authorization") == "Bearer claude-renewed-grant" {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			assert.Equal(t, "Bearer claude-initial-grant", r.Header.Get("Authorization"))
			w.WriteHeader(http.StatusConflict)
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer backend.Close()
	agent := &Agent{HTTP: backend.Client(), Config: Config{BaseURL: backend.URL, Registration: protocol.Registration{AccessToken: "runner-process-credential"}}}
	task := &api.TaskPayload{ID: "task", ExecutionMode: "host", ClaudeSubscription: true, Authorization: json.RawMessage(`{}`)}
	_, cleanup, _, err := agent.taskCredentials(t.Context(), task)
	require.NoError(t, err)
	defer cleanup()
	var proxyURL string
	for _, variable := range task.Environment {
		assert.NotContains(t, variable.Value, "claude-initial-grant")
		assert.NotContains(t, variable.Value, "claude-renewed-grant")
		if variable.Name == api.ClaudeSubscriptionProxyEnvironment {
			proxyURL = variable.Value
		}
	}
	assert.Equal(t, "shared-tool-token", string(mustReadAccessToken(t, task.CredentialDirectory)))
	require.NotEmpty(t, proxyURL)
	client := &http.Client{Timeout: time.Second}
	denied, err := client.Post(proxyURL+"/credentials", "application/json", strings.NewReader("{}"))
	require.NoError(t, err)
	denied.Body.Close()
	require.Equal(t, http.StatusNotFound, denied.StatusCode)
	require.Eventually(t, func() bool {
		response, err := client.Post(proxyURL+"/usage", "application/json", strings.NewReader("{}"))
		if err != nil {
			return false
		}
		defer response.Body.Close()
		return response.StatusCode == http.StatusNoContent
	}, 3*time.Second, 20*time.Millisecond)
}

func mustReadAccessToken(t *testing.T, directory string) []byte {
	t.Helper()
	token, err := os.ReadFile(filepath.Join(directory, "token"))
	require.NoError(t, err)
	return token
}

func TestInitialCredentialIssuanceStopsOnRejection(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	agent := &Agent{HTTP: server.Client(), Config: Config{BaseURL: server.URL}}
	_, _, _, err := agent.taskCredentials(t.Context(), &api.TaskPayload{ID: "task", Authorization: json.RawMessage(`{}`)})
	require.ErrorIs(t, err, errCredentialRenewal)
	require.EqualValues(t, 1, calls.Load())
}

func TestRunnerDoesNotFollowCredentialRedirects(t *testing.T) {
	var leaked atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked.Store(true) }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	agent := &Agent{HTTP: server.Client(), Config: Config{BaseURL: server.URL, Registration: protocol.Registration{AccessToken: "runner-process-credential"}}}
	_, retry, err := agent.requestTaskAccessToken(t.Context(), "task")
	require.ErrorIs(t, err, errCredentialRenewal)
	require.False(t, retry)
	require.False(t, leaked.Load())
}

func TestCancellationDuringCredentialIssuanceStaysCancelled(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()
	agent := &Agent{HTTP: server.Client(), Config: Config{BaseURL: server.URL, Registration: protocol.Registration{AccessToken: "runner-process-credential"}}}
	task := &api.TaskPayload{ID: "cancel-issuance", Command: []string{"true"}, Authorization: json.RawMessage(`{}`)}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cancellations := make(chan string, 1)
	completed := make(chan taskExecutionResult, 1)
	go func() { completed <- agent.execute(ctx, task, nil, cancellations) }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("credential request did not start")
	}
	cancellations <- task.ID
	select {
	case result := <-completed:
		require.True(t, result.UserCanceled)
	case <-ctx.Done():
		t.Fatal("cancellation did not stop credential issuance")
	}
}

func TestCredentialDeadlineReportsAnExecutionTimeout(t *testing.T) {
	deadline := time.Now().Add(time.Second)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(api.RunnerAccessToken{Token: "current-token", ExpiresAt: deadline, ExecutionDeadline: deadline})
	}))
	defer server.Close()
	agent := &Agent{HTTP: server.Client(), Config: Config{BaseURL: server.URL, Registration: protocol.Registration{AccessToken: "runner-process-credential"}}}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	_, cleanup, failures, err := agent.taskCredentials(ctx, &api.TaskPayload{ID: "deadline", Authorization: json.RawMessage(`{}`)})
	require.NoError(t, err)
	defer cleanup()
	select {
	case err := <-failures:
		require.ErrorIs(t, err, context.DeadlineExceeded)
	case <-ctx.Done():
		t.Fatal("runner did not stop at the server execution deadline")
	}
}
