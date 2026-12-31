package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/superplanehq/superplane/pkg/runners/api"
)

const tokenFileEnvironment = "SUPERPLANE_RUNNER_TOKEN_FILE"
const dockerCredentialMount = "/superplane-credentials"

// Renewal reads the wall clock at this interval. A timer alone is late after
// the host slept, because timers do not count the time of the sleep.
const credentialCheckInterval = 5 * time.Second

var errCredentialRenewal = errors.New(api.CredentialRenewalError)

func (a *Agent) requestTaskAccessToken(ctx context.Context, taskID string) (*api.RunnerAccessToken, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(a.Config.BaseURL, "/")+"/runner/v1/tasks/"+taskID+"/access-token", nil)
	if err != nil {
		return nil, false, errCredentialRenewal
	}
	request.Header.Set("Authorization", "Bearer "+a.Config.Registration.AccessToken)
	client := a.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	// Runner credentials must never follow a redirect to another origin.
	bounded := *client
	bounded.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := bounded.Do(request)
	if err != nil {
		return nil, true, errCredentialRenewal
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		retry := response.StatusCode >= 500 || response.StatusCode == http.StatusTooManyRequests
		return nil, retry, errCredentialRenewal
	}
	var credential api.RunnerAccessToken
	if json.NewDecoder(io.LimitReader(response.Body, 64*1024)).Decode(&credential) != nil ||
		(credential.Token == "" && credential.ClaudeSubscriptionToken == "" && credential.CursorSubscriptionToken == "") {
		return nil, false, errCredentialRenewal
	}
	if !credential.ExpiresAt.After(time.Now()) {
		// The host can sleep while the response is on its way.
		return nil, !deadlinePassed(&credential), credentialExpiryError(&credential)
	}
	return &credential, false, nil
}

func deadlinePassed(credential *api.RunnerAccessToken) bool {
	return !credential.ExecutionDeadline.IsZero() && !time.Now().Before(credential.ExecutionDeadline)
}

func credentialExpiryError(credential *api.RunnerAccessToken) error {
	if deadlinePassed(credential) {
		return context.DeadlineExceeded
	}
	return errCredentialRenewal
}

func (a *Agent) issueInitialTaskAccessToken(ctx context.Context, taskID string) (*api.RunnerAccessToken, error) {
	const maxAttempts = 3
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		credential, retry, err := a.requestTaskAccessToken(ctx, taskID)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !retry || attempt == maxAttempts {
			return credential, err
		}
		timer := time.NewTimer(time.Duration(attempt) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

func writeAccessToken(directory, token string, isolation *TaskIsolation) error {
	file, err := os.CreateTemp(directory, ".token-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if isolation != nil {
		if err := file.Chown(-1, taskUID); err != nil {
			_ = file.Close()
			return err
		}
		if err := file.Chmod(0o640); err != nil { // #nosec G302 -- the sandbox group reads the token through a read-only mount.
			_ = file.Close()
			return err
		}
	}
	if _, err = file.WriteString(token); err != nil {
		_ = file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(directory, "token"))
}

// Renewal runs in the trusted runner. Child processes receive only the current access token.
func (a *Agent) taskCredentials(ctx context.Context, task *api.TaskPayload) (context.Context, func(), <-chan error, error) {
	failures := make(chan error, 1)
	if len(task.Authorization) == 0 && !task.ClaudeSubscription && !task.CursorSubscription {
		return ctx, func() {}, failures, nil
	}
	credential, err := a.issueInitialTaskAccessToken(ctx, task.ID)
	if err != nil {
		return ctx, func() {}, failures, err
	}
	var proxy *subscriptionProxy
	if task.CursorSubscription {
		if task.ClaudeSubscription || task.ExecutionMode != "host" || !a.Config.Registration.Ephemeral || credential.CursorSubscriptionToken == "" {
			return ctx, func() {}, failures, errCredentialRenewal
		}
		proxy, err = a.startCursorProxy(credential)
		if err != nil {
			return ctx, func() {}, failures, err
		}
		task.Environment = append(task.Environment, api.EnvironmentVariable{Name: api.CursorSubscriptionProxyEnvironment, Value: proxy.url})
	}
	if task.ClaudeSubscription {
		if task.ExecutionMode != "host" || credential.ClaudeSubscriptionToken == "" {
			return ctx, func() {}, failures, errCredentialRenewal
		}
		proxy, err = a.startClaudeSubscriptionProxy(credential)
		if err != nil {
			return ctx, func() {}, failures, err
		}
		task.Environment = append(task.Environment, api.EnvironmentVariable{Name: api.ClaudeSubscriptionProxyEnvironment, Value: proxy.url})
	}
	var directory string
	if len(task.Authorization) > 0 {
		directory, err = prepareToolCredentials(task, credential.Token, a.Config.TaskIsolation)
		if err != nil {
			proxy.close()
			return ctx, func() {}, failures, err
		}
	}
	accessContext, cancel := context.WithCancel(ctx)
	networkCleanup := func() {}
	if a.Config.TaskIsolation != nil && proxy != nil {
		accessContext, networkCleanup, err = a.Config.TaskIsolation.network(accessContext, task.ID, proxy.server.Handler)
		if err != nil {
			cancel()
			proxy.close()
			if directory != "" {
				_ = os.RemoveAll(directory)
			}
			return ctx, func() {}, failures, err
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := a.renewTaskCredentials(accessContext, task.ID, directory, proxy, credential); err != nil {
			failures <- err
			cancel()
		}
	}()
	cleanup := func() {
		cancel()
		networkCleanup()
		proxy.close()
		<-done
		if directory != "" {
			_ = os.RemoveAll(directory)
		}
	}
	return accessContext, cleanup, failures, nil
}

func prepareToolCredentials(task *api.TaskPayload, token string, isolation *TaskIsolation) (string, error) {
	if token == "" {
		return "", errCredentialRenewal
	}
	parent := ""
	if isolation != nil {
		parent = "/run/superplane-runner"
		if _, err := os.Stat(parent); err != nil {
			return "", errors.New("EC2 runner credential directory is unavailable")
		}
	}
	directory, err := os.MkdirTemp(parent, "superplane-credentials-*")
	if err == nil && isolation != nil {
		err = configureTaskCredentials(directory)
	}
	if err == nil {
		err = writeAccessToken(directory, token, isolation)
	}
	if err != nil {
		if directory != "" {
			_ = os.RemoveAll(directory)
		}
		return "", errors.New("SuperPlane runner credentials could not be stored")
	}
	task.CredentialDirectory = directory
	task.Environment = append(task.Environment, api.EnvironmentVariable{Name: tokenFileEnvironment, Value: filepath.Join(directory, "token")})
	return directory, nil
}

// renewTaskCredentials keeps the credentials of the task valid until the
// execution deadline. An expired credential is not the end of the task. The
// runner authenticates the renewal with its own credential, so renewal works
// again after the host slept or the API was unavailable.
func (a *Agent) renewTaskCredentials(ctx context.Context, taskID, directory string, proxy *subscriptionProxy, credential *api.RunnerAccessToken) error {
	next := renewalTime(credential)
	for {
		if !waitForWallClock(ctx, next) {
			return nil
		}
		if deadlinePassed(credential) {
			return credentialExpiryError(credential)
		}
		renewed, retry, err := a.requestTaskAccessToken(ctx, taskID)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			if !retry {
				return credentialExpiryError(credential)
			}
			next = beforeDeadline(credential, time.Now().Add(credentialCheckInterval))
			continue
		}
		if directory != "" {
			if renewed.Token == "" {
				return errCredentialRenewal
			}
			if err := writeAccessToken(directory, renewed.Token, a.Config.TaskIsolation); err != nil {
				return errors.New("SuperPlane runner credentials could not be stored")
			}
		}
		if proxy != nil {
			if (proxy.cursor && renewed.CursorSubscriptionToken == "") || (!proxy.cursor && renewed.ClaudeSubscriptionToken == "") {
				return errCredentialRenewal
			}
			proxy.grant.Store(renewed)
		}
		credential = renewed
		next = renewalTime(credential)
	}
}

// renewalTime is after 3/5 of the remaining life. At the task deadline,
// renewal cannot extend the credential, so it is the deadline.
func renewalTime(credential *api.RunnerAccessToken) time.Time {
	if !credential.ExecutionDeadline.IsZero() && !credential.ExpiresAt.Before(credential.ExecutionDeadline) {
		return credential.ExecutionDeadline
	}
	return credential.ExpiresAt.Add(-time.Until(credential.ExpiresAt) * 2 / 5)
}

func beforeDeadline(credential *api.RunnerAccessToken, at time.Time) time.Time {
	if !credential.ExecutionDeadline.IsZero() && at.After(credential.ExecutionDeadline) {
		return credential.ExecutionDeadline
	}
	return at
}

// waitForWallClock is false when the context ends first.
func waitForWallClock(ctx context.Context, at time.Time) bool {
	at = at.Round(0) // Compare the wall clock, not the monotonic clock.
	for {
		timer := time.NewTimer(min(credentialCheckInterval, time.Until(at)))
		select {
		case <-ctx.Done():
			timer.Stop()
			return false
		case <-timer.C:
		}
		if !time.Now().Before(at) {
			return true
		}
	}
}

func (a *Agent) executeWithCredentials(ctx context.Context, executor Executor, task *api.TaskPayload, live io.Writer, resultPath string) (int, error) {

	accessContext, cleanup, failures, err := a.taskCredentials(ctx, task)
	if err != nil {
		return 1, err
	}
	defer cleanup()
	if a.Config.TaskIsolation != nil && taskNetworkFrom(accessContext).sockets == "" {
		accessContext, cleanup, err = a.Config.TaskIsolation.network(accessContext, task.ID, nil)
		if err != nil {
			return 1, err
		}
		defer cleanup()
	}
	exit, _, runErr := executor.Execute(accessContext, task, live, resultPath)
	if _, ok := errors.AsType[*taskMemoryError](runErr); ok {
		return exit, runErr
	}
	select {
	case err := <-failures:
		return 1, err
	default:
		return exit, runErr
	}
}
