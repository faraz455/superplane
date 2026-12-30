package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"

	"github.com/superplanehq/superplane/pkg/models"
	"github.com/superplanehq/superplane/test/support/contexts"
	mocks "github.com/superplanehq/superplane/test/support/mocks/github"
)

type testDelivery struct {
	ID          int64     `json:"id"`
	GUID        string    `json:"guid"`
	Event       string    `json:"event"`
	Action      string    `json:"action"`
	StatusCode  int       `json:"status_code"`
	DeliveredAt time.Time `json:"delivered_at"`
}

func TestRedeliverMissedEvents(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	commentWebhook := missedEventsWebhook(map[string]any{"eventType": "issue_comment", "repository": "testhq/app"}, map[string]any{"id": 7})
	comment := func(id int64, guid string, status int, age time.Duration) testDelivery {
		return testDelivery{ID: id, GUID: guid, Event: "issue_comment", Action: "created", StatusCode: status, DeliveredAt: now.Add(-age)}
	}

	for _, test := range []struct {
		name       string
		deliveries []testDelivery
		redelivers []int64
	}{
		{"nothing failed", []testDelivery{comment(1, "a", 200, time.Hour)}, nil},
		{"the oldest event goes first", []testDelivery{comment(2, "b", 502, time.Hour), comment(1, "a", 404, 2*time.Hour)}, []int64{1, 2}},
		{"a later attempt arrived", []testDelivery{comment(2, "a", 200, time.Hour), comment(1, "a", 404, 2*time.Hour)}, nil},
		{"a timeout can have reached the server", []testDelivery{comment(2, "a", 504, time.Hour), comment(1, "b", 500, time.Hour)}, nil},
		{"a timeout after a sure failure", []testDelivery{comment(2, "a", 504, time.Hour), comment(1, "a", 404, 2*time.Hour)}, nil},
		{"the first retry waits five minutes", []testDelivery{comment(2, "b", 404, 4*time.Minute), comment(1, "a", 404, 6*time.Minute)}, []int64{1}},
		{"the wait doubles", []testDelivery{
			comment(5, "b", 404, 19*time.Minute), comment(4, "b", 404, 30*time.Minute), comment(3, "b", 404, 40*time.Minute),
			comment(2, "a", 404, 11*time.Minute), comment(1, "a", 404, 20*time.Minute),
		}, []int64{2}},
		{"an old event is lost", []testDelivery{comment(1, "a", 404, missedEventWindow+time.Hour)}, nil},
		{"only events without another sync", []testDelivery{
			{ID: 1, GUID: "a", Event: "check_run", Action: "completed", StatusCode: 404, DeliveredAt: now.Add(-time.Hour)},
			{ID: 2, GUID: "b", Event: "pull_request", Action: "closed", StatusCode: 404, DeliveredAt: now.Add(-time.Hour)},
			{ID: 3, GUID: "c", Event: "pull_request", Action: "reopened", StatusCode: 404, DeliveredAt: now.Add(-time.Hour)},
		}, []int64{3}},
	} {
		t.Run(test.name, func(t *testing.T) {
			httpContext := &contexts.HTTPContext{Responses: []*http.Response{deliveriesResponse(t, test.deliveries)}}
			for range test.redelivers {
				httpContext.Responses = append(httpContext.Responses, mocks.GitHubResponse(http.StatusAccepted, `{}`))
			}

			count, err := RedeliverMissedEvents(context.Background(), mocks.IntegrationContextForNewSetupFlow(), httpContext, commentWebhook, now)
			require.NoError(t, err)
			assert.Equal(t, len(test.redelivers), count)
			require.Len(t, httpContext.Requests, 1+len(test.redelivers))
			assert.Equal(t, "/repos/testhq/app/hooks/7/deliveries", httpContext.Requests[0].URL.Path)
			for i, id := range test.redelivers {
				assert.Equal(t, http.MethodPost, httpContext.Requests[i+1].Method)
				assert.Equal(t, fmt.Sprintf("/repos/testhq/app/hooks/7/deliveries/%d/attempts", id), httpContext.Requests[i+1].URL.Path)
			}
		})
	}

	t.Run("reads the next page", func(t *testing.T) {
		first := deliveriesResponse(t, []testDelivery{comment(2, "b", 200, time.Hour)})
		first.Header.Set("Link", `<https://api.github.com/repos/testhq/app/hooks/7/deliveries?per_page=100&cursor=next1>; rel="next"`)
		httpContext := &contexts.HTTPContext{Responses: []*http.Response{
			first,
			deliveriesResponse(t, []testDelivery{comment(1, "a", 404, 2*time.Hour)}),
			mocks.GitHubResponse(http.StatusAccepted, `{}`),
		}}
		count, err := RedeliverMissedEvents(context.Background(), mocks.IntegrationContextForNewSetupFlow(), httpContext, commentWebhook, now)
		require.NoError(t, err)
		assert.Equal(t, 1, count)
		assert.Equal(t, "next1", httpContext.Requests[1].URL.Query().Get("cursor"))
	})

	t.Run("limits the redeliveries of one call", func(t *testing.T) {
		deliveries := []testDelivery{}
		for i := range missedEventMaxRedeliveries + 5 {
			deliveries = append(deliveries, comment(int64(i+1), fmt.Sprint(i), 404, time.Hour))
		}
		httpContext := &contexts.HTTPContext{Responses: []*http.Response{deliveriesResponse(t, deliveries)}}
		for range missedEventMaxRedeliveries {
			httpContext.Responses = append(httpContext.Responses, mocks.GitHubResponse(http.StatusAccepted, `{}`))
		}
		count, err := RedeliverMissedEvents(context.Background(), mocks.IntegrationContextForNewSetupFlow(), httpContext, commentWebhook, now)
		require.NoError(t, err)
		assert.Equal(t, missedEventMaxRedeliveries, count)
	})

	t.Run("reads each repository of a webhook", func(t *testing.T) {
		webhook := missedEventsWebhook(
			map[string]any{"eventTypes": []string{"issues"}, "repositories": []string{"testhq/app", "testhq/web"}},
			map[string]any{"id": 7, "hooks": []map[string]any{{"repository": "testhq/app", "id": 7}, {"repository": "testhq/web", "id": 8}}},
		)
		httpContext := &contexts.HTTPContext{Responses: []*http.Response{deliveriesResponse(t, nil), deliveriesResponse(t, nil)}}
		_, err := RedeliverMissedEvents(context.Background(), mocks.IntegrationContextForNewSetupFlow(), httpContext, webhook, now)
		require.NoError(t, err)
		require.Len(t, httpContext.Requests, 2)
		assert.Equal(t, "/repos/testhq/web/hooks/8/deliveries", httpContext.Requests[1].URL.Path)
	})

	t.Run("skips webhooks that another sync covers", func(t *testing.T) {
		for _, configuration := range []map[string]any{
			{"eventTypes": []string{"check_run", "status"}, "repository": "testhq/app"},
			{"eventTypes": []string{"check_run", "pull_request"}, "repository": "testhq/app", "factoryMergeability": true},
			{"type": models.WebhookTypeFactoryConfigurationSync, "eventType": "issues"},
		} {
			httpContext := &contexts.HTTPContext{}
			count, err := RedeliverMissedEvents(context.Background(), mocks.IntegrationContextForNewSetupFlow(), httpContext, missedEventsWebhook(configuration, map[string]any{"id": 7}), now)
			require.NoError(t, err)
			assert.Zero(t, count)
			assert.Empty(t, httpContext.Requests)
		}
	})

	t.Run("tells a refusal from a short failure", func(t *testing.T) {
		for status, denied := range map[int]bool{http.StatusForbidden: true, http.StatusNotFound: true, http.StatusBadGateway: false} {
			httpContext := &contexts.HTTPContext{Responses: []*http.Response{mocks.GitHubResponse(status, `{"message":"no"}`)}}
			_, err := RedeliverMissedEvents(context.Background(), mocks.IntegrationContextForNewSetupFlow(), httpContext, commentWebhook, now)
			require.Error(t, err)
			assert.Equal(t, denied, strings.Contains(err.Error(), ErrMissedEventsDenied.Error()), status)
		}
	})
}

func missedEventsWebhook(configuration, metadata map[string]any) *models.Webhook {
	return &models.Webhook{
		Configuration: datatypes.NewJSONType[any](configuration),
		Metadata:      datatypes.NewJSONType[any](metadata),
	}
}

func deliveriesResponse(t *testing.T, deliveries []testDelivery) *http.Response {
	t.Helper()
	if deliveries == nil {
		deliveries = []testDelivery{}
	}
	body, err := json.Marshal(deliveries)
	require.NoError(t, err)
	return mocks.GitHubResponse(http.StatusOK, string(body))
}
