package common

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/go-github/v84/github"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/superplanehq/superplane/pkg/core"
)

type recordingHTTP struct {
	core.HTTPContext
	requests []*http.Request
}

func (h *recordingHTTP) Do(request *http.Request) (*http.Response, error) {
	h.requests = append(h.requests, request)
	return &http.Response{
		StatusCode: http.StatusCreated,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`{"number": 7}`)),
		Request:    request,
	}, nil
}

func TestWithUserTokenOpensPullRequestsAsTheUser(t *testing.T) {
	app := &Client{authMethod: AuthMethodApp, owner: "acme", ownerType: OwnerTypeUser, host: DotCom()}
	httpCtx := &recordingHTTP{}

	client, err := app.WithUserToken(httpCtx, "user-token")
	require.NoError(t, err)
	pullRequest, _, err := client.CreatePullRequest(t.Context(), "acme/api", &github.NewPullRequest{Title: github.Ptr("Change")})

	require.NoError(t, err)
	assert.Equal(t, 7, pullRequest.GetNumber())
	require.Len(t, httpCtx.requests, 1)
	assert.Equal(t, "Bearer user-token", httpCtx.requests[0].Header.Get("Authorization"))
	assert.Equal(t, "https://api.github.com/repos/acme/api/pulls", httpCtx.requests[0].URL.String())
}

func TestWithUserTokenRequiresToken(t *testing.T) {
	_, err := (&Client{owner: "acme"}).WithUserToken(&recordingHTTP{}, " ")

	assert.Error(t, err)
}
