package sparkle

import (
	"context"
	"iter"
	"net/http"
	"time"
)

// ConnectionStatus is whether a connection takes calls.
type ConnectionStatus string

// The connection statuses.
const (
	ConnectionActive ConnectionStatus = "active"
	// ConnectionDisabled answers the vendor and drops its calls.
	ConnectionDisabled ConnectionStatus = "disabled"
	// ConnectionDisconnected is a Zoom connection whose grant was revoked.
	ConnectionDisconnected ConnectionStatus = "disconnected"
)

// ConnectionMode is what each request to a webhook connection carries.
type ConnectionMode string

// The connection modes.
const (
	// ConnectionModeTranscript imports each request as a conversation of its own.
	ConnectionModeTranscript ConnectionMode = "transcript"
	// ConnectionModeTurns appends each request to the live call its call ID names.
	ConnectionModeTurns ConnectionMode = "turns"
)

// ConnectionErrorCode is why a connection did not take a request.
type ConnectionErrorCode string

// The connection error codes.
const (
	ConnectionErrorPlanLimit          ConnectionErrorCode = "plan_limit"
	ConnectionErrorSuspended          ConnectionErrorCode = "suspended"
	ConnectionErrorInvalidSignature   ConnectionErrorCode = "invalid_signature"
	ConnectionErrorFailed             ConnectionErrorCode = "failed"
	ConnectionErrorUnrecognizedFormat ConnectionErrorCode = "unrecognized_format"
	ConnectionErrorInvalidPayload     ConnectionErrorCode = "invalid_payload"
	ConnectionErrorReconnectRequired  ConnectionErrorCode = "reconnect_required"
)

// Connection turns every call a transcript vendor sends to its URL into a conversation.
type Connection struct {
	ID             string     `json:"id"`
	TenantID       string     `json:"tenant_id"`
	OrganizationID string     `json:"organization_id"`
	Vendor         SourceKind `json:"vendor"`
	Name           string     `json:"name"`
	// Environment is that of the conversations its calls create.
	Environment Environment `json:"environment"`
	// MomentTypes are the kinds its conversations detect; empty detects every type.
	MomentTypes []string         `json:"moment_types"`
	Status      ConnectionStatus `json:"status"`
	// Mode is nil for every vendor but SourceWebhook.
	Mode *ConnectionMode `json:"mode"`
	// HasCredentials reports whether the vendor's credentials are set, or for a webhook connection
	// whether its requests must be signed.
	HasCredentials bool `json:"has_credentials"`
	// LastEventAt is when a call's event last went through, to the minute; nil before the first.
	LastEventAt *time.Time `json:"last_event_at"`
	// LastErrorCode is why the latest event was not taken; nil once one goes through.
	LastErrorCode *ConnectionErrorCode `json:"last_error_code"`
	CreatedAt     time.Time            `json:"created_at"`
	UpdatedAt     time.Time            `json:"updated_at"`
}

// CreatedConnection is a connection with the credentials shown only once.
type CreatedConnection struct {
	Connection
	// ReceiverURL is the URL to give the vendor. Its token is the connection's credential.
	ReceiverURL string `json:"receiver_url,omitzero"`
	// SigningSecret is a signed webhook connection's: sign each request's raw body with it in the
	// Sparkle-Source-Signature header.
	SigningSecret string `json:"signing_secret,omitzero"`
}

// ConnectionCredentials are a vendor's credentials. They are never returned.
type ConnectionCredentials struct {
	// VerificationSecret is your Recall.ai workspace's, whsec_….
	VerificationSecret string `json:"verification_secret,omitzero"`
}

// CreateConnectionParams sets up a connection.
type CreateConnectionParams struct {
	// Vendor is any SourceKind but SourceTurns.
	Vendor SourceKind `json:"vendor"`
	Name   string     `json:"name"`
	// Environment is that of the conversations its calls create: live ones bill.
	Environment Environment `json:"environment"`
	// Mode is for SourceWebhook only, which requires it.
	Mode ConnectionMode `json:"mode,omitzero"`
	// Signed is for SourceWebhook only: Sparkle generates a signing secret and refuses requests not
	// signed with it.
	Signed      bool                   `json:"signed,omitzero"`
	Credentials *ConnectionCredentials `json:"credentials,omitzero"`
	// MomentTypes are the kinds its conversations detect; empty detects every type.
	MomentTypes []string `json:"moment_types,omitzero"`
}

// UpdateConnectionParams changes the fields that are set.
type UpdateConnectionParams struct {
	Name *string `json:"name,omitzero"`
	// Status is ConnectionActive or ConnectionDisabled.
	Status ConnectionStatus `json:"status,omitzero"`
	Mode   ConnectionMode   `json:"mode,omitzero"`
	// Credentials replace the stored ones. An empty struct removes them, and with them a webhook
	// connection's signing secret, so its requests need no signature.
	Credentials *ConnectionCredentials `json:"credentials,omitzero"`
	// MomentTypes apply to the calls that start from then on. An empty list detects every type.
	MomentTypes []string `json:"moment_types,omitzero"`
}

// ConnectionTestResult is what came of a call sent through a connection.
type ConnectionTestResult struct {
	// ConversationID is nil when the call was refused, and ErrorCode then says why.
	ConversationID *string              `json:"conversation_id"`
	ErrorCode      *ConnectionErrorCode `json:"error_code"`
}

// ConnectionService calls the connection operations.
type ConnectionService struct {
	Events   *ConnectionEventService
	Payloads *ConnectionPayloadService
	client   *Client
}

// Create sets up a connection to a transcript vendor. Its receiver URL is shown only in this response.
func (s *ConnectionService) Create(
	ctx context.Context, params CreateConnectionParams, opts ...RequestOption,
) (*CreatedConnection, error) {
	return call[CreatedConnection](ctx, s.client, http.MethodPost, endpoint("connections"), nil, params, opts)
}

// Get returns one connection.
func (s *ConnectionService) Get(ctx context.Context, id string, opts ...RequestOption) (*Connection, error) {
	return call[Connection](ctx, s.client, http.MethodGet, endpoint("connections", id), nil, nil, opts)
}

// List yields the organization's connections, newest first.
func (s *ConnectionService) List(
	ctx context.Context, params *ListParams, opts ...RequestOption,
) iter.Seq2[Connection, error] {
	return listAll[Connection](ctx, s.client, endpoint("connections"), params.query(), opts)
}

// ListPage returns one page of List.
func (s *ConnectionService) ListPage(
	ctx context.Context, params *ListParams, opts ...RequestOption,
) (*Page[Connection], error) {
	return listPage[Connection](ctx, s.client, endpoint("connections"), params.query(), opts)
}

// Update changes a connection.
func (s *ConnectionService) Update(
	ctx context.Context, id string, params UpdateConnectionParams, opts ...RequestOption,
) (*Connection, error) {
	return call[Connection](ctx, s.client, http.MethodPatch, endpoint("connections", id), nil, params, opts)
}

// Delete deletes a connection, its event log and its credentials. Its URL stops at once; the
// conversations its calls created stay.
func (s *ConnectionService) Delete(ctx context.Context, id string, opts ...RequestOption) error {
	return s.client.do(ctx, http.MethodDelete, endpoint("connections", id), nil, nil, nil, opts)
}

// RotateURL gives the connection a new receiver URL, shown only in this response. The old one stops at
// once, so update it in the vendor's settings.
func (s *ConnectionService) RotateURL(
	ctx context.Context, id string, opts ...RequestOption,
) (*CreatedConnection, error) {
	path := endpoint("connections", id, "rotate-url")
	return call[CreatedConnection](ctx, s.client, http.MethodPost, path, nil, nil, opts)
}

// Test sends a sample call through the connection, signed as its vendor signs. The call becomes a test
// conversation, whatever the connection's environment. A refused call is a result, not an error.
func (s *ConnectionService) Test(
	ctx context.Context, id string, opts ...RequestOption,
) (*ConnectionTestResult, error) {
	return call[ConnectionTestResult](ctx, s.client, http.MethodPost, endpoint("connections", id, "test"), nil, nil, opts)
}

// ConnectionEvent is one request to a connection's URL, without its transcript.
type ConnectionEvent struct {
	ID string `json:"id"`
	// EventType is the vendor's.
	EventType string `json:"event_type"`
	// ExternalRef is the vendor's ID of the call.
	ExternalRef *string `json:"external_ref"`
	// ConversationID is the conversation the call feeds; nil when none was created.
	ConversationID *string `json:"conversation_id"`
	// ErrorCode is why it was not taken; nil when it went through.
	ErrorCode  *ConnectionErrorCode `json:"error_code"`
	ReceivedAt time.Time            `json:"received_at"`
}

// ConnectionEventService lists the requests to a connection's URL.
type ConnectionEventService struct{ client *Client }

// List returns the latest 50 requests that carried a call's turns or its end, newest first.
func (s *ConnectionEventService) List(
	ctx context.Context, connectionID string, opts ...RequestOption,
) ([]ConnectionEvent, error) {
	path := endpoint("connections", connectionID, "events")
	// A page with no page_info.
	page, err := listPage[ConnectionEvent](ctx, s.client, path, nil, opts)
	if err != nil {
		return nil, err
	}
	return page.Items, nil
}

// PayloadFormat is what a payload's body was read as.
type PayloadFormat string

// The payload formats.
const (
	PayloadSparkle PayloadFormat = "sparkle"
	PayloadJSON    PayloadFormat = "json"
	PayloadVTT     PayloadFormat = "vtt"
	PayloadSRT     PayloadFormat = "srt"
	PayloadText    PayloadFormat = "text"
)

// ConnectionPayload is what a webhook connection kept of one request to its URL.
type ConnectionPayload struct {
	ID           string `json:"id"`
	ConnectionID string `json:"connection_id"`
	ContentType  string `json:"content_type"`
	// Format is nil when the body was in none Sparkle reads.
	Format *PayloadFormat `json:"format"`
	// CallID is nil when the request was refused before a call was known.
	CallID *string `json:"call_id"`
	// Turns counts the turns read from it.
	Turns int `json:"turns"`
	// Ended reports whether it ended its call.
	Ended bool `json:"ended"`
	// ConversationID is the conversation it fed; nil when none took it.
	ConversationID *string `json:"conversation_id"`
	// ErrorCode is why it was not taken; nil when it went through.
	ErrorCode *ConnectionErrorCode `json:"error_code"`
	// Preview is the start of the body, up to 2 KB; Truncated reports whether there is more.
	Preview    string    `json:"preview"`
	Truncated  bool      `json:"truncated"`
	SizeBytes  int       `json:"size_bytes"`
	ReceivedAt time.Time `json:"received_at"`
}

// ConnectionPayloadService calls the operations on the payloads a webhook connection kept.
type ConnectionPayloadService struct{ client *Client }

// List returns the payloads of the last 24 hours, up to the latest 50, newest first. One whose
// signature failed is never kept.
func (s *ConnectionPayloadService) List(
	ctx context.Context, connectionID string, opts ...RequestOption,
) ([]ConnectionPayload, error) {
	path := endpoint("connections", connectionID, "payloads")
	// A page with no page_info.
	page, err := listPage[ConnectionPayload](ctx, s.client, path, nil, opts)
	if err != nil {
		return nil, err
	}
	return page.Items, nil
}

// Rerun runs a kept payload through the connection again, as if it had just arrived. A whole
// transcript whose call already has a conversation imports nothing again.
func (s *ConnectionPayloadService) Rerun(
	ctx context.Context, connectionID, payloadID string, opts ...RequestOption,
) (*ConnectionTestResult, error) {
	path := endpoint("connections", connectionID, "payloads", payloadID, "rerun")
	return call[ConnectionTestResult](ctx, s.client, http.MethodPost, path, nil, nil, opts)
}
