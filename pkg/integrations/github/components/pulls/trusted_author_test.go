package pulls

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/superplanehq/superplane/pkg/core"
	"github.com/superplanehq/superplane/test/support/contexts"
	mocks "github.com/superplanehq/superplane/test/support/mocks/github"
)

func TestOnlyTrustedAuthorsStartARun(t *testing.T) {
	type webhookTrigger interface {
		HandleWebhook(core.WebhookRequestContext) (int, *core.WebhookResponseBody, error)
	}
	const pull = `"pull_request":{"number":1,"url":"https://api.github.com/repos/acme/app/pulls/1"}`
	events := []struct {
		event   string
		trigger webhookTrigger
		body    string
	}{
		{"issue_comment", &OnPRComment{}, `{"action":"created","repository":{"full_name":"acme/app"},"issue":{"number":1,` + pull + `},"comment":{"body":"@agent fix it","user":{"login":%q,"type":%q}}}`},
		{"pull_request_review_comment", &OnPRReviewComment{}, `{"action":"created","repository":{"full_name":"acme/app"},` + pull + `,"comment":{"id":2,"body":"@agent fix it","user":{"login":%q,"type":%q}}}`},
		{"pull_request_review", &OnPRReview{}, `{"action":"submitted","repository":{"full_name":"acme/app"},` + pull + `,"review":{"id":3,"state":"commented","body":"@agent fix it","user":{"login":%q,"type":%q}}}`},
	}
	for _, event := range events {
		for _, tc := range []struct {
			name, login, kind string
			status            int
			permission        string
			starts            int
			code              int
		}{
			{"a maintainer", "octocat", "User", 200, `{"permission":"write","role_name":"write"}`, 1, 200},
			{"the triage role", "helper", "User", 200, `{"permission":"read","role_name":"triage"}`, 1, 200},
			{"a stranger on a public repository", "stranger", "User", 200, `{"permission":"read","role_name":"read"}`, 0, 200},
			{"an unknown role", "octocat", "User", 500, `{"message":"error"}`, 0, 500},
			{"an allowed bot", "reviewer[bot]", "Bot", 500, `{}`, 1, 200},
		} {
			t.Run(event.event+" by "+tc.name, func(t *testing.T) {
				body := []byte(fmt.Sprintf(event.body, tc.login, tc.kind))
				require.True(t, json.Valid(body))
				httpCtx := &contexts.HTTPContext{ResponsesByPath: map[string][]*http.Response{
					"/repos/acme/app/collaborators/" + tc.login + "/permission": {mocks.GitHubResponse(tc.status, tc.permission)},
					"/repos/acme/app/pulls/1/reviews/3/comments":                {mocks.GitHubResponse(200, `[]`)},
				}}
				emitted := &contexts.EventContext{}

				code, _, _ := event.trigger.HandleWebhook(core.WebhookRequestContext{
					Body: body, Headers: signedHeaders(body, "test-secret", event.event), Logger: logrus.NewEntry(logrus.New()),
					Configuration: map[string]any{
						"repository": "acme/app", "contentFilter": "@agent", "ignoreBots": true,
						"allowedBots": []string{"reviewer"}, "trustedAuthorsOnly": true,
					},
					Integration: mocks.IntegrationContextForNewSetupFlow(), HTTP: httpCtx,
					Webhook: &contexts.NodeWebhookContext{Secret: "test-secret"}, Events: emitted,
				})

				assert.Equal(t, tc.code, code)
				assert.Equal(t, tc.starts, emitted.Count())
			})
		}
	}
}
