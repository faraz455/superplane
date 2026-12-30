package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/go-github/v84/github"
	"github.com/mitchellh/mapstructure"
	"github.com/superplanehq/superplane/pkg/core"
	"github.com/superplanehq/superplane/pkg/integrations/github/common"
	"github.com/superplanehq/superplane/pkg/models"
)

const (
	// GitHub keeps deliveries for three days.
	missedEventWindow = 3 * 24 * time.Hour

	// The wait after the first failed attempt. It doubles after each attempt,
	// so an event that never arrives gets about ten attempts.
	missedEventFirstWait = 5 * time.Minute

	missedEventPageSize = 100
	missedEventMaxPages = 10

	// Redeliveries per hook and call. The next call continues.
	missedEventMaxRedeliveries = 20
)

// ErrMissedEventsDenied says that GitHub refuses or limits these requests.
// More requests now would fail too.
var ErrMissedEventsDenied = errors.New("GitHub refuses or limits requests for webhook deliveries")

// recoverableEvents are the events that nothing else makes up for. Checks and
// commits of open pull requests have their own sync.
var recoverableEvents = []string{
	"issue_comment",
	"issues",
	"pull_request",
	"pull_request_review",
	"pull_request_review_comment",
}

// replacedPullRequestActions describe a state that can be old now. The pull
// request sync reads the current state instead. An old "closed" could close a
// pull request that somebody opened again.
var replacedPullRequestActions = []string{"closed", "converted_to_draft", "synchronize"}

// unreachedStatusCodes prove that the event did not reach SuperPlane. A
// timeout or an internal error does not prove it, and a second delivery could
// do the work twice.
var unreachedStatusCodes = []int{
	http.StatusNotFound,
	http.StatusBadGateway,
	http.StatusServiceUnavailable,
	530, // The tunnel has no connection to the server.
}

// RedeliverMissedEvents asks GitHub to send the events again that did not
// reach the webhook. GitHub does not do this itself. It returns the number of
// requested redeliveries.
//
// GitHub lists each attempt, so SuperPlane does not store any state.
func RedeliverMissedEvents(
	ctx context.Context,
	integration core.IntegrationContext,
	httpContext core.HTTPContext,
	webhook *models.Webhook,
	now time.Time,
) (int, error) {
	hooks, err := hooksWithRecoverableEvents(webhook)
	if err != nil || len(hooks) == 0 {
		return 0, err
	}
	client, err := common.NewClient(integration, httpContext)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrMissedEventsDenied, err)
	}

	total := 0
	for _, hook := range hooks {
		count, err := redeliverMissedHookEvents(ctx, client, hook, now)
		total += count
		if err != nil {
			return total, fmt.Errorf("hook %d in %s: %w", hook.ID, hook.Repository, missedEventsError(err))
		}
	}
	return total, nil
}

func hooksWithRecoverableEvents(webhook *models.Webhook) ([]RepositoryWebhook, error) {
	config := struct {
		common.WebhookConfiguration `mapstructure:",squash"`
		FactoryMergeability         bool `mapstructure:"factoryMergeability"`
	}{}
	if err := mapstructure.Decode(webhook.Configuration.Data(), &config); err != nil {
		return nil, fmt.Errorf("decode webhook configuration: %w", err)
	}
	// The pull request sync covers everything that a mergeability webhook does.
	if config.Type != "" || config.FactoryMergeability {
		return nil, nil
	}
	events := config.EventTypes
	if len(events) == 0 {
		events = []string{config.EventType}
	}
	if !slices.ContainsFunc(events, func(event string) bool { return slices.Contains(recoverableEvents, event) }) {
		return nil, nil
	}

	metadata := Webhook{}
	if err := mapstructure.Decode(webhook.Metadata.Data(), &metadata); err != nil {
		return nil, fmt.Errorf("decode webhook metadata: %w", err)
	}
	if len(metadata.Hooks) > 0 {
		return metadata.Hooks, nil
	}
	if metadata.ID == 0 || config.Repository == "" {
		return nil, nil
	}
	return []RepositoryWebhook{{Repository: config.Repository, ID: metadata.ID}}, nil
}

func redeliverMissedHookEvents(ctx context.Context, client *common.Client, hook RepositoryWebhook, now time.Time) (int, error) {
	deliveries, err := listHookDeliveries(ctx, client, hook, now.Add(-missedEventWindow))
	if err != nil {
		return 0, err
	}
	missed := missedDeliveries(deliveries, now)
	if len(missed) > missedEventMaxRedeliveries {
		missed = missed[:missedEventMaxRedeliveries]
	}
	for i, delivery := range missed {
		if err := client.RedeliverHookDelivery(ctx, hook.Repository, hook.ID, delivery.GetID()); err != nil {
			return i, err
		}
	}
	return len(missed), nil
}

func listHookDeliveries(ctx context.Context, client *common.Client, hook RepositoryWebhook, since time.Time) ([]*github.HookDelivery, error) {
	deliveries := []*github.HookDelivery{}
	options := &github.ListCursorOptions{PerPage: missedEventPageSize}
	for range missedEventMaxPages {
		page, response, err := client.ListHookDeliveries(ctx, hook.Repository, hook.ID, options)
		if err != nil {
			return nil, err
		}
		deliveries = append(deliveries, page...)
		if len(page) == 0 || page[len(page)-1].GetDeliveredAt().Before(since) || response.Cursor == "" {
			break
		}
		options.Cursor = response.Cursor
	}
	return deliveries, nil
}

// missedDeliveries returns the last attempt of each event that needs one more
// attempt now, the oldest event first.
func missedDeliveries(deliveries []*github.HookDelivery, now time.Time) []*github.HookDelivery {
	type event struct {
		first    time.Time
		last     *github.HookDelivery
		attempts int
		reached  bool
	}
	events := map[string]*event{}
	for _, delivery := range deliveries {
		if !isRecoverableDelivery(delivery) {
			continue
		}
		at := delivery.GetDeliveredAt().Time
		found := events[delivery.GetGUID()]
		if found == nil {
			found = &event{first: at, last: delivery}
			events[delivery.GetGUID()] = found
		}
		found.attempts++
		found.reached = found.reached || !slices.Contains(unreachedStatusCodes, delivery.GetStatusCode())
		if at.Before(found.first) {
			found.first = at
		}
		if at.After(found.last.GetDeliveredAt().Time) {
			found.last = delivery
		}
	}

	due := []*event{}
	for _, found := range events {
		wait := missedEventFirstWait << (found.attempts - 1)
		if found.reached || found.first.Before(now.Add(-missedEventWindow)) || found.last.GetDeliveredAt().Add(wait).After(now) {
			continue
		}
		due = append(due, found)
	}
	slices.SortFunc(due, func(a, b *event) int { return a.first.Compare(b.first) })

	missed := make([]*github.HookDelivery, 0, len(due))
	for _, found := range due {
		missed = append(missed, found.last)
	}
	return missed
}

func isRecoverableDelivery(delivery *github.HookDelivery) bool {
	if delivery.GetGUID() == "" || !slices.Contains(recoverableEvents, delivery.GetEvent()) {
		return false
	}
	return delivery.GetEvent() != "pull_request" || !slices.Contains(replacedPullRequestActions, delivery.GetAction())
}

func missedEventsError(err error) error {
	var rateLimit *github.RateLimitError
	var abuseLimit *github.AbuseRateLimitError
	status := common.StatusCode(err)
	refused := status >= http.StatusBadRequest && status < http.StatusInternalServerError
	if refused || errors.As(err, &rateLimit) || errors.As(err, &abuseLimit) {
		return fmt.Errorf("%w: %w", ErrMissedEventsDenied, err)
	}
	return err
}
