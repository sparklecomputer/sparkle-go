package sparkle

import (
	"context"
	"encoding/json"
	"iter"
	"net/http"
	"time"
)

// WebhookSubscription is a URL that receives events.
type WebhookSubscription struct {
	ID             string `json:"id"`
	TenantID       string `json:"tenant_id"`
	OrganizationID string `json:"organization_id"`
	// Environment is whose events it receives. It never changes.
	Environment Environment `json:"environment"`
	URL         string      `json:"url"`
	Events      []EventType `json:"events"`
	// MomentKinds are the kinds it receives moment.detected for, custom moments' names among them; empty
	// is every kind, custom moments added later included.
	MomentKinds []string `json:"moment_kinds"`
	// IsActive is false when the subscription was switched off, or paused by Sparkle.
	IsActive bool           `json:"is_active"`
	Metadata map[string]any `json:"metadata,omitzero"`
	// ConversationID is the conversation whose own webhook this is; empty on the organization's
	// subscriptions.
	ConversationID string `json:"conversation_id,omitzero"`
	// FailingSince is when its deliveries started failing with none succeeding since; nil while the
	// endpoint succeeds.
	FailingSince *time.Time `json:"failing_since,omitzero"`
	// PausedAt is when Sparkle paused it, after three days of failures. Its events are recorded as
	// skipped deliveries until it is active again.
	PausedAt  *time.Time `json:"paused_at,omitzero"`
	CreatedBy string     `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// CreateWebhookParams subscribes a URL.
type CreateWebhookParams struct {
	URL string `json:"url"`
	// Events are the events it receives, or EventAll alone.
	Events []EventType `json:"events,omitzero"`
	// MomentKinds limit moment.detected to these kinds, custom moments' names among them; empty sends
	// every kind. They need EventMomentDetected or EventAll in Events, and don't limit the other events.
	MomentKinds []string `json:"moment_kinds,omitzero"`
	// Environment is the API key's when empty, and can't be the other one. A personal access token has
	// to name it.
	Environment Environment    `json:"environment,omitzero"`
	Metadata    map[string]any `json:"metadata,omitzero"`
}

// CreatedWebhook is a new subscription with its signing secret.
type CreatedWebhook struct {
	Webhook WebhookSubscription `json:"webhook"`
	// Secret signs the deliveries. It is shown only once, so store it.
	Secret string `json:"secret,omitzero"`
}

// UpdateWebhookParams changes the fields that are set.
type UpdateWebhookParams struct {
	// URL gets a webhook.ping when it changes.
	URL    *string     `json:"url,omitzero"`
	Events []EventType `json:"events,omitzero"`
	// MomentKinds replace the current ones. An empty list goes back to every kind; nil leaves them as they
	// are.
	MomentKinds []string `json:"moment_kinds,omitzero"`
	// IsActive turns deliveries on or off. True re-enables a paused subscription; its skipped deliveries
	// stay skipped until Deliveries.ReplaySkipped.
	IsActive *bool          `json:"is_active,omitzero"`
	Metadata map[string]any `json:"metadata,omitzero"`
}

// RotateWebhookSecretParams sets how long a replaced secret goes on signing.
type RotateWebhookSecretParams struct {
	// ExpiresIn is how many seconds the old secret keeps signing beside the new one, up to 604800 (7
	// days); a day when nil. 0 retires it at once, as after a leak.
	ExpiresIn *int `json:"expires_in,omitzero"`
}

// WebhookSecret is a new signing secret.
type WebhookSecret struct {
	// Secret is shown only once, so store it.
	Secret string `json:"secret,omitzero"`
}

// WebhookTestResult is what a subscription's URL answered to a webhook.ping, or an http destination's to
// a made-up moment.
type WebhookTestResult struct {
	// Success reports whether it answered 2xx.
	Success bool `json:"success"`
	// HTTPStatus is nil when no response arrived, and Error then says why.
	HTTPStatus *int   `json:"http_status,omitzero"`
	Error      string `json:"error,omitzero"`
	// ResponseBody is the start of the response.
	ResponseBody string `json:"response_body,omitzero"`
	DurationMS   int    `json:"duration_ms"`
}

// WebhookService calls the webhook subscription operations. Verify a delivery with [VerifyWebhook].
type WebhookService struct {
	Deliveries *WebhookDeliveryService
	client     *Client
}

// Create subscribes a URL and sends it a webhook.ping. The signing secret is shown only in this
// response.
func (s *WebhookService) Create(
	ctx context.Context, params CreateWebhookParams, opts ...RequestOption,
) (*CreatedWebhook, error) {
	return call[CreatedWebhook](ctx, s.client, http.MethodPost, endpoint("webhooks"), nil, params, opts)
}

// Get returns one subscription.
func (s *WebhookService) Get(ctx context.Context, id string, opts ...RequestOption) (*WebhookSubscription, error) {
	return call[WebhookSubscription](ctx, s.client, http.MethodGet, endpoint("webhooks", id), nil, nil, opts)
}

// List yields the organization's subscriptions. A conversation's own webhook is not among them.
func (s *WebhookService) List(
	ctx context.Context, params *ListParams, opts ...RequestOption,
) iter.Seq2[WebhookSubscription, error] {
	return listAll[WebhookSubscription](ctx, s.client, endpoint("webhooks"), params.query(), opts)
}

// ListPage returns one page of List.
func (s *WebhookService) ListPage(
	ctx context.Context, params *ListParams, opts ...RequestOption,
) (*Page[WebhookSubscription], error) {
	return listPage[WebhookSubscription](ctx, s.client, endpoint("webhooks"), params.query(), opts)
}

// Update changes a subscription.
func (s *WebhookService) Update(
	ctx context.Context, id string, params UpdateWebhookParams, opts ...RequestOption,
) (*WebhookSubscription, error) {
	return call[WebhookSubscription](ctx, s.client, http.MethodPut, endpoint("webhooks", id), nil, params, opts)
}

// Delete deletes a subscription. Its pending deliveries are no longer sent.
func (s *WebhookService) Delete(ctx context.Context, id string, opts ...RequestOption) error {
	return s.client.do(ctx, http.MethodDelete, endpoint("webhooks", id), nil, nil, nil, opts)
}

// RotateSecret replaces the signing secret. The new one is shown only in this response.
func (s *WebhookService) RotateSecret(
	ctx context.Context, id string, params *RotateWebhookSecretParams, opts ...RequestOption,
) (*WebhookSecret, error) {
	if params == nil {
		params = &RotateWebhookSecretParams{}
	}
	return call[WebhookSecret](ctx, s.client, http.MethodPost, endpoint("webhooks", id, "rotate-secret"), nil, params, opts)
}

// Test delivers a webhook.ping now and returns what the URL answered. A failed delivery is a result,
// not an error.
func (s *WebhookService) Test(ctx context.Context, id string, opts ...RequestOption) (*WebhookTestResult, error) {
	return call[WebhookTestResult](ctx, s.client, http.MethodPost, endpoint("webhooks", id, "test"), nil, nil, opts)
}

// DeliveryStatus is how a delivery went.
type DeliveryStatus string

// The delivery statuses.
const (
	DeliveryPending DeliveryStatus = "pending"
	DeliverySuccess DeliveryStatus = "success"
	DeliveryFailed  DeliveryStatus = "failed"
	// DeliverySkipped was recorded and not sent, because its subscription was paused.
	DeliverySkipped DeliveryStatus = "skipped"
)

// WebhookDelivery is one event sent to one subscription or http destination.
type WebhookDelivery struct {
	ID string `json:"id"`
	// SubscriptionID is the destination's ID on an http destination's delivery.
	SubscriptionID string         `json:"subscription_id"`
	EventType      EventType      `json:"event_type"`
	Status         DeliveryStatus `json:"status"`
	// Payload is an [Event] as JSON: the body a webhook is sent, and what an http destination's Body is
	// filled from.
	Payload json.RawMessage `json:"payload"`
	// Body is the JSON an http destination is sent, its placeholders filled in. Empty on a webhook's
	// delivery, and while nothing could be sent.
	Body         string `json:"body,omitzero"`
	AttemptCount int    `json:"attempt_count"`
	// HTTPStatus and DurationMS are the last attempt's; HTTPStatus is nil when it got no response.
	HTTPStatus *int `json:"http_status,omitzero"`
	DurationMS *int `json:"duration_ms,omitzero"`
	// ResponseBody is what the endpoint answered, or why the last attempt failed.
	ResponseBody string     `json:"response_body,omitzero"`
	NextRetryAt  *time.Time `json:"next_retry_at,omitzero"`
	// ReplayOf is the delivery this one replays, while that delivery is kept.
	ReplayOf  string    `json:"replay_of,omitzero"`
	CreatedAt time.Time `json:"created_at"`
	// CompletedAt is when it succeeded or failed for good.
	CompletedAt *time.Time `json:"completed_at,omitzero"`
}

// ReplayedDeliveries is what one call to ReplaySkipped did.
type ReplayedDeliveries struct {
	Replayed int `json:"replayed"`
	// HasMore reports whether skipped deliveries are left: call again for the next ones.
	HasMore bool `json:"has_more"`
}

// WebhookDeliveryService calls the operations on a subscription's deliveries.
type WebhookDeliveryService struct{ client *Client }

// List yields a subscription's deliveries, newest first.
func (s *WebhookDeliveryService) List(
	ctx context.Context, webhookID string, params *ListParams, opts ...RequestOption,
) iter.Seq2[WebhookDelivery, error] {
	return listAll[WebhookDelivery](ctx, s.client, endpoint("webhooks", webhookID, "deliveries"), params.query(), opts)
}

// ListPage returns one page of List.
func (s *WebhookDeliveryService) ListPage(
	ctx context.Context, webhookID string, params *ListParams, opts ...RequestOption,
) (*Page[WebhookDelivery], error) {
	return listPage[WebhookDelivery](ctx, s.client, endpoint("webhooks", webhookID, "deliveries"), params.query(), opts)
}

// Replay sends a delivery's payload again, to the subscription's current URL, as a new delivery whose
// ReplayOf names the original.
func (s *WebhookDeliveryService) Replay(
	ctx context.Context, webhookID, deliveryID string, opts ...RequestOption,
) (*WebhookDelivery, error) {
	path := endpoint("webhooks", webhookID, "deliveries", deliveryID, "replay")
	return call[WebhookDelivery](ctx, s.client, http.MethodPost, path, nil, nil, opts)
}

// ReplaySkipped replays, oldest first, up to 500 of the deliveries skipped while the subscription was
// paused. Call it again while HasMore: a delivery already replayed is left out. Replays are sent even
// while the subscription is paused, so fix the endpoint and re-enable it first.
func (s *WebhookDeliveryService) ReplaySkipped(
	ctx context.Context, webhookID string, opts ...RequestOption,
) (*ReplayedDeliveries, error) {
	path := endpoint("webhooks", webhookID, "deliveries", "replay-skipped")
	return call[ReplayedDeliveries](ctx, s.client, http.MethodPost, path, nil, nil, opts)
}
