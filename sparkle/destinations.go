package sparkle

import (
	"context"
	"iter"
	"net/http"
	"time"
)

// DestinationKind is what a destination sends.
type DestinationKind string

// The destination kinds.
const (
	// DestinationWebhook sends signed events to your backend. Create and change one with Client.Webhooks.
	DestinationWebhook DestinationKind = "webhook"
	// DestinationHTTP sends the moments you choose, in the JSON another system expects.
	DestinationHTTP DestinationKind = "http"
)

// DestinationPreset is the system an http destination sends to. It also sets how long a failed delivery
// is retried.
type DestinationPreset string

// The destination presets. Slack and custom retry for about 15 minutes, Zapier and n8n for about a day.
const (
	DestinationPresetCustom DestinationPreset = "custom"
	DestinationPresetSlack  DestinationPreset = "slack"
	DestinationPresetZapier DestinationPreset = "zapier"
	DestinationPresetN8N    DestinationPreset = "n8n"
)

// Destination is where an organization's moments are sent: an http destination, or a webhook.
type Destination struct {
	// ID is the subscription's on a webhook.
	ID             string          `json:"id"`
	TenantID       string          `json:"tenant_id"`
	OrganizationID string          `json:"organization_id"`
	Kind           DestinationKind `json:"kind"`
	// Preset and Name are empty on a webhook.
	Preset DestinationPreset `json:"preset,omitzero"`
	Name   string            `json:"name"`
	// Environment is whose moments it takes. It never changes.
	Environment Environment `json:"environment"`
	// URL shows only the scheme and host of an http destination's, since whoever holds the whole URL can
	// post to it. Don't send it back in an update.
	URL string `json:"url"`
	// Events is always EventMomentDetected alone on an http destination.
	Events []EventType `json:"events"`
	// MomentKinds are the kinds it takes, custom moments' names among them. Empty, on a webhook only, is
	// every kind.
	MomentKinds []string `json:"moment_kinds"`
	// MinConfidence is the lowest confidence a moment needs to be sent.
	MinConfidence float64 `json:"min_confidence"`
	// IncludeImports reports whether moments from imported calls are sent too.
	IncludeImports bool `json:"include_imports"`
	// HeaderNames are the headers you added to each request. Their values are never returned.
	HeaderNames []string `json:"header_names"`
	// Body is the JSON it sends, with your placeholders; empty when it sends the standard moment.detected
	// event.
	Body string `json:"body,omitzero"`
	// IsActive is false when the destination was switched off, or paused by Sparkle.
	IsActive bool `json:"is_active"`
	// FailingSince is when its deliveries started failing with none succeeding since; nil while they
	// succeed.
	FailingSince *time.Time `json:"failing_since,omitzero"`
	// PausedAt is when Sparkle paused it, after three days of failures. Its moments are recorded as
	// skipped deliveries until it is active again.
	PausedAt  *time.Time `json:"paused_at,omitzero"`
	CreatedBy string     `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// CreateDestinationParams sets up an http destination.
type CreateDestinationParams struct {
	// URL is an https URL that gets a POST for each matching moment.
	URL string `json:"url"`
	// MomentKinds are the kinds to send, at least one, custom moments' names among them.
	MomentKinds []string `json:"moment_kinds"`
	// Kind is DestinationHTTP, also when empty.
	Kind DestinationKind `json:"kind,omitzero"`
	// Preset is DestinationPresetCustom when empty. It can't change later.
	Preset DestinationPreset `json:"preset,omitzero"`
	// Name is up to 100 characters; the preset's name when empty.
	Name string `json:"name,omitzero"`
	// Environment is the API key's when empty, and can't be the other one. A personal access token has
	// to name it.
	Environment Environment `json:"environment,omitzero"`
	// MinConfidence keeps back moments less sure than this, from 0 to 1.
	MinConfidence float64 `json:"min_confidence,omitzero"`
	// IncludeImports also sends moments from imported calls, so importing old calls sends old moments.
	IncludeImports bool `json:"include_imports,omitzero"`
	// Headers go on each request, up to 20, such as Authorization. Their values are never returned.
	Headers map[string]string `json:"headers,omitzero"`
	// Body is the JSON to send, up to 16 KB, with placeholders inside its text values, such as
	// {{moment.title}}, {{moment.speaker.name}}, {{conversation.title}} and
	// {{conversation.metadata.lead_id}}. When a call lacks a piece of metadata it uses, nothing is sent
	// and the delivery says what was missing. Empty sends the standard moment.detected event, or a
	// ready-made message on Slack.
	Body string `json:"body,omitzero"`
	// IsActive is whether it starts switched on; true when nil.
	IsActive *bool `json:"is_active,omitzero"`
}

// UpdateDestinationParams changes the fields that are set.
type UpdateDestinationParams struct {
	URL *string `json:"url,omitzero"`
	// MomentKinds replace the current ones, and can't be empty.
	MomentKinds []string `json:"moment_kinds,omitzero"`
	// Name goes back to the preset's when it points to an empty string.
	Name           *string  `json:"name,omitzero"`
	MinConfidence  *float64 `json:"min_confidence,omitzero"`
	IncludeImports *bool    `json:"include_imports,omitzero"`
	// Headers replace all the current ones, whose values can't be read back: send every header to keep.
	// An empty map removes them all; nil leaves them as they are.
	Headers map[string]string `json:"headers,omitzero"`
	// Body goes back to the standard event, or to Slack's ready-made message, when it points to an empty
	// string. Deliveries already being retried keep the body they were first sent with.
	Body *string `json:"body,omitzero"`
	// IsActive turns deliveries on or off. True re-enables a paused destination; its skipped deliveries
	// stay skipped until Deliveries.ReplaySkipped.
	IsActive *bool `json:"is_active,omitzero"`
}

// DestinationService calls the destination operations. A destination sends moments to Slack, Zapier, n8n
// or any API that takes JSON, with no server of yours in between.
type DestinationService struct {
	Deliveries *DestinationDeliveryService
	client     *Client
}

// Create sets up an http destination. Nothing is sent until a moment matches; Test tries it.
//
// Its requests are not signed. Each carries your headers and an Idempotency-Key, the same on every
// attempt, to drop repeats by.
func (s *DestinationService) Create(
	ctx context.Context, params CreateDestinationParams, opts ...RequestOption,
) (*Destination, error) {
	return call[Destination](ctx, s.client, http.MethodPost, endpoint("destinations"), nil, params, opts)
}

// Get returns one destination, http or webhook.
func (s *DestinationService) Get(ctx context.Context, id string, opts ...RequestOption) (*Destination, error) {
	return call[Destination](ctx, s.client, http.MethodGet, endpoint("destinations", id), nil, nil, opts)
}

// List yields the organization's destinations, webhooks included, newest first.
func (s *DestinationService) List(
	ctx context.Context, params *ListParams, opts ...RequestOption,
) iter.Seq2[Destination, error] {
	return listAll[Destination](ctx, s.client, endpoint("destinations"), params.query(), opts)
}

// ListPage returns one page of List.
func (s *DestinationService) ListPage(
	ctx context.Context, params *ListParams, opts ...RequestOption,
) (*Page[Destination], error) {
	return listPage[Destination](ctx, s.client, endpoint("destinations"), params.query(), opts)
}

// Update changes an http destination.
func (s *DestinationService) Update(
	ctx context.Context, id string, params UpdateDestinationParams, opts ...RequestOption,
) (*Destination, error) {
	return call[Destination](ctx, s.client, http.MethodPut, endpoint("destinations", id), nil, params, opts)
}

// Delete deletes an http destination, its headers and its deliveries. Pending deliveries are no longer
// sent.
func (s *DestinationService) Delete(ctx context.Context, id string, opts ...RequestOption) error {
	return s.client.do(ctx, http.MethodDelete, endpoint("destinations", id), nil, nil, nil, opts)
}

// Test sends an http destination a made-up moment now, switched on or not, and returns what it answered.
// On Slack, a message appears in the channel. A failed delivery is a result, not an error.
func (s *DestinationService) Test(ctx context.Context, id string, opts ...RequestOption) (*WebhookTestResult, error) {
	return call[WebhookTestResult](ctx, s.client, http.MethodPost, endpoint("destinations", id, "test"), nil, nil, opts)
}

// DestinationDeliveryService calls the operations on an http destination's deliveries.
type DestinationDeliveryService struct{ client *Client }

// List yields what an http destination was sent, newest first.
func (s *DestinationDeliveryService) List(
	ctx context.Context, destinationID string, params *ListParams, opts ...RequestOption,
) iter.Seq2[WebhookDelivery, error] {
	path := endpoint("destinations", destinationID, "deliveries")
	return listAll[WebhookDelivery](ctx, s.client, path, params.query(), opts)
}

// ListPage returns one page of List.
func (s *DestinationDeliveryService) ListPage(
	ctx context.Context, destinationID string, params *ListParams, opts ...RequestOption,
) (*Page[WebhookDelivery], error) {
	path := endpoint("destinations", destinationID, "deliveries")
	return listPage[WebhookDelivery](ctx, s.client, path, params.query(), opts)
}

// Replay sends a delivery's JSON again, to the destination's current URL, as a new delivery whose ReplayOf
// names the original. One that was never sent, as when a piece of metadata was missing, uses the
// destination's current body. It is sent even while the destination is off.
func (s *DestinationDeliveryService) Replay(
	ctx context.Context, destinationID, deliveryID string, opts ...RequestOption,
) (*WebhookDelivery, error) {
	path := endpoint("destinations", destinationID, "deliveries", deliveryID, "replay")
	return call[WebhookDelivery](ctx, s.client, http.MethodPost, path, nil, nil, opts)
}

// ReplaySkipped replays, oldest first, up to 500 of the deliveries skipped while Sparkle had the
// destination paused. Call it again while HasMore: a delivery already replayed is left out.
func (s *DestinationDeliveryService) ReplaySkipped(
	ctx context.Context, destinationID string, opts ...RequestOption,
) (*ReplayedDeliveries, error) {
	path := endpoint("destinations", destinationID, "deliveries", "replay-skipped")
	return call[ReplayedDeliveries](ctx, s.client, http.MethodPost, path, nil, nil, opts)
}
