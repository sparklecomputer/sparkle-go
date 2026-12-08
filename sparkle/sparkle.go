// Package sparkle is the Go SDK for the Sparkle API: send a live transcript, get a typed event the
// moment something happens in the conversation, such as a decision, a request or a knowledge gap.
//
// Create a [Client], start a conversation, send it turns and range over its events:
//
//	client, err := sparkle.New() // reads SPARKLE_API_KEY
//	created, err := client.Conversations.Create(ctx, sparkle.CreateConversationParams{Title: "Renewal"})
//	err = client.Conversations.Turns.Send(ctx, created.Conversation.ID, turns)
//	for event, err := range client.Conversations.Stream(ctx, created.Conversation.ID, nil) {
//		// ...
//	}
//
// # Parameters
//
// A field left at its zero value is not sent, with nil and empty told apart: a nil slice or map is
// left out, an empty one is sent. Where a scalar's zero is itself a value, the field is a pointer;
// [Ptr] makes one from a literal. Parameters that may be left out altogether are passed as pointers:
// nil sends none.
//
// # Errors
//
// A failed call returns an [*Error], except when its context ended: it then returns the context's
// error.
//
// # Compatibility
//
// The API adds fields, enum values, moment kinds and event types over time. The SDK ignores fields
// it doesn't know, keeps unknown enum values and kinds as they are, and hands over the data of an
// unknown event type as JSON, so give a switch on any of them a default.
package sparkle

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// DefaultBaseURL is where requests go unless [WithBaseURL] or SPARKLE_BASE_URL says otherwise.
const DefaultBaseURL = "https://api.sparkle.ai/public/v1"

// Client calls the Sparkle API. Create it with [New]. It is safe for concurrent use.
type Client struct {
	Conversations *ConversationService
	// Moments holds the custom moments: moment types written in plain English. The moments detected in
	// a conversation are under Conversations.Moments.
	Moments  *MomentService
	Webhooks *WebhookService
	// Destinations send moments to Slack, Zapier, n8n or any API that takes JSON.
	Destinations *DestinationService
	Connections  *ConnectionService
	// Events follows every test conversation of the organization at once, for development.
	Events        *EventService
	Me            *MeService
	Organizations *OrganizationService
	Plan          *PlanService

	apiKey         string
	organizationID string
	baseURL        string
	httpClient     *http.Client
	timeout        time.Duration
	maxRetries     int
}

// ClientOption configures a [Client].
type ClientOption func(*Client)

// WithAPIKey sets the API key, spk_test_… or spk_live_…, or a personal access token, instead of the
// SPARKLE_API_KEY environment variable.
func WithAPIKey(key string) ClientOption {
	return func(c *Client) { c.apiKey = key }
}

// WithOrganizationID sets the organization to act in. Only a personal access token needs it, when you
// have several organizations; [OrganizationService.List] finds the ID.
func WithOrganizationID(id string) ClientOption {
	return func(c *Client) { c.organizationID = id }
}

// WithBaseURL sets the API's base URL, /public/v1 included, instead of the SPARKLE_BASE_URL
// environment variable. An empty one changes nothing.
func WithBaseURL(baseURL string) ClientOption {
	return func(c *Client) { c.baseURL = cmp.Or(baseURL, c.baseURL) }
}

// WithHTTPClient sends requests through a copy of hc. Set timeouts with [WithTimeout], not on hc,
// whose Timeout would also cut event streams. Redirects are not followed unless hc has a
// CheckRedirect, because Go would pass the API key on to the redirect's host.
func WithHTTPClient(hc *http.Client) ClientOption {
	return func(c *Client) { c.httpClient = hc }
}

// WithTimeout sets how long one attempt of a call may take, response body included; a minute by
// default, no limit at 0. A retried call can take longer: bound the whole call with its context. For
// a stream it covers connecting only.
func WithTimeout(d time.Duration) ClientOption {
	return func(c *Client) { c.timeout = d }
}

// WithMaxRetries sets how often a call that fails with a retryable [*Error] is tried again; 2 by
// default. Streams don't use it: they reconnect until their context ends.
func WithMaxRetries(n int) ClientOption {
	return func(c *Client) { c.maxRetries = n }
}

// New returns a client for the API. It fails without an API key, from [WithAPIKey] or the
// SPARKLE_API_KEY environment variable.
func New(opts ...ClientOption) (*Client, error) {
	c := &Client{
		apiKey:     os.Getenv("SPARKLE_API_KEY"),
		baseURL:    cmp.Or(os.Getenv("SPARKLE_BASE_URL"), DefaultBaseURL),
		httpClient: &http.Client{},
		timeout:    time.Minute,
		maxRetries: 2,
	}
	for _, opt := range opts {
		opt(c)
	}
	if c.apiKey == "" {
		return nil, errors.New("sparkle: missing API key: use WithAPIKey or set SPARKLE_API_KEY")
	}
	base, err := url.Parse(c.baseURL)
	if err != nil {
		return nil, fmt.Errorf("sparkle: base URL: %w", err)
	}
	if base.Scheme != "https" && base.Scheme != "http" || base.Host == "" {
		return nil, fmt.Errorf("sparkle: base URL %q is not an http or https URL", c.baseURL)
	}
	c.baseURL = strings.TrimRight(c.baseURL, "/")

	hc := *c.httpClient
	if hc.CheckRedirect == nil {
		hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	c.httpClient = &hc

	c.Conversations = &ConversationService{
		Turns:      &TurnService{c},
		Moments:    &ConversationMomentService{c},
		Audio:      &AudioService{c},
		Deliveries: &ConversationDeliveryService{c},
		client:     c,
	}
	c.Moments = &MomentService{
		Templates: &MomentTemplateService{c},
		Packs:     &MomentPackService{c},
		Versions:  &MomentVersionService{c},
		Fires:     &MomentFireService{c},
		client:    c,
	}
	c.Webhooks = &WebhookService{Deliveries: &WebhookDeliveryService{c}, client: c}
	c.Destinations = &DestinationService{Deliveries: &DestinationDeliveryService{c}, client: c}
	c.Connections = &ConnectionService{
		Events:   &ConnectionEventService{c},
		Payloads: &ConnectionPayloadService{c},
		client:   c,
	}
	c.Events = &EventService{c}
	c.Me = &MeService{c}
	c.Organizations = &OrganizationService{c}
	c.Plan = &PlanService{c}
	return c, nil
}

// Ptr returns a pointer to v, for parameters that tell a zero value from an absent one:
//
//	sparkle.UpdateWebhookParams{IsActive: sparkle.Ptr(false)}
func Ptr[T any](v T) *T { return &v }
