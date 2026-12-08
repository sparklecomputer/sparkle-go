package sparkle

import (
	"context"
	"fmt"
	"iter"
	"net/http"
	"time"
)

// The API's cap on one request's turns.
const turnsPerRequest = 500

// Environment separates test data, which is never billed, from live data.
type Environment string

// The environments.
const (
	EnvironmentTest Environment = "test"
	EnvironmentLive Environment = "live"
)

// SourceKind is where a conversation's turns come from.
type SourceKind string

// The source kinds. SourceTurns is turns sent with the API.
const (
	SourceTurns    SourceKind = "turns"
	SourceRecall   SourceKind = "recall"
	SourceDeepgram SourceKind = "deepgram"
	SourceWebhook  SourceKind = "webhook"
	SourceZoom     SourceKind = "zoom"
)

// ConversationStatus is where a conversation is in its life.
type ConversationStatus string

// The conversation statuses.
const (
	ConversationLive ConversationStatus = "live"
	// ConversationProcessing lasts while an imported transcript is read.
	ConversationProcessing ConversationStatus = "processing"
	ConversationHasEnded   ConversationStatus = "ended"
)

// ConversationOrigin is how a conversation was created.
type ConversationOrigin string

// The conversation origins.
const (
	OriginAPI        ConversationOrigin = "api"
	OriginPlayground ConversationOrigin = "playground"
	OriginImport     ConversationOrigin = "import"
	OriginConnection ConversationOrigin = "connection"
)

// Conversation is one call or meeting.
type Conversation struct {
	ID             string             `json:"id"`
	TenantID       string             `json:"tenant_id"`
	OrganizationID string             `json:"organization_id"`
	Environment    Environment        `json:"environment"`
	Origin         ConversationOrigin `json:"origin"`
	Status         ConversationStatus `json:"status"`
	Title          string             `json:"title"`
	// Metadata is your own data. Its numbers are float64, so keep 64-bit IDs in it as strings.
	Metadata map[string]any `json:"metadata"`
	// MomentTypes are the kinds it detects, custom moments' names among them; empty detects every
	// built-in kind and every live custom moment.
	MomentTypes  []string `json:"moment_types"`
	MomentsCount int      `json:"moments_count"`
	// Usage is what it has used so far of the month's minutes.
	Usage ConversationUsage `json:"usage"`
	// StartedAt is time zero of the conversation's clock: turn times are seconds from it.
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at,omitzero"`
	// Progress is how far an imported transcript has been read; nil on a live conversation.
	Progress *ImportProgress `json:"progress,omitzero"`
	// Bot is the meeting bot sent to its call, if one was.
	Bot *ConversationBot `json:"bot,omitzero"`
	// Webhook is its own webhook, when created with a WebhookURL.
	Webhook   *ConversationWebhook `json:"webhook,omitzero"`
	CreatedAt time.Time            `json:"created_at"`
	UpdatedAt time.Time            `json:"updated_at"`
}

// ConversationListItem is a conversation as a listing has it.
type ConversationListItem struct {
	Conversation
	// MomentsByKind leaves out the kinds with no moment.
	MomentsByKind map[string]int `json:"moments_by_kind"`
}

// ConversationUsage is what a conversation counts toward the month's allowances. A test
// conversation's is never billed.
type ConversationUsage struct {
	// MeteredSeconds is the longest of its final turns' span, their words at 150 a minute, and the audio
	// its longer stream sent.
	MeteredSeconds int `json:"metered_seconds"`
	// TranscriptionSeconds is the audio Sparkle transcribed for it, each stream counted.
	TranscriptionSeconds float64 `json:"transcription_seconds"`
}

// ImportProgress is how far an imported transcript has been read.
type ImportProgress struct {
	TurnsDone  int `json:"turns_done"`
	TurnsTotal int `json:"turns_total"`
}

// ConversationWebhook is a conversation's own webhook, a subscription that receives only its events.
type ConversationWebhook struct {
	// ID is the subscription, whose deliveries Webhooks.Deliveries lists.
	ID  string `json:"id"`
	URL string `json:"url"`
}

// CreatedConversationWebhook is a conversation's own webhook with its signing secret.
type CreatedConversationWebhook struct {
	ConversationWebhook
	// Secret signs the deliveries. It is shown only once, so store it.
	Secret string `json:"secret,omitzero"`
}

// ConversationReceiver is where a vendor posts a conversation's transcript.
type ConversationReceiver struct {
	Kind SourceKind `json:"kind"`
	// Path is under the API's origin, for the vendor. It carries the receiver's token and is shown only
	// once.
	Path string `json:"path,omitzero"`
}

// CreatedConversation is a new conversation with the credentials shown only once.
type CreatedConversation struct {
	// Conversation is always set.
	Conversation *Conversation          `json:"conversation"`
	Receivers    []ConversationReceiver `json:"receivers"`
	// Webhook is set when the conversation was created with a WebhookURL.
	Webhook *CreatedConversationWebhook `json:"webhook,omitzero"`
}

// ImportedConversation is a conversation created from a transcript.
type ImportedConversation struct {
	// Conversation is always set.
	Conversation *Conversation `json:"conversation"`
	// Webhook is set when the conversation was imported with a WebhookURL.
	Webhook *CreatedConversationWebhook `json:"webhook,omitzero"`
}

// CreateConversationParams starts a conversation. Every field may be left out.
type CreateConversationParams struct {
	Title string `json:"title,omitzero"`
	// MomentTypes are the kinds to detect, custom moments' names among them; empty detects every type.
	MomentTypes []string `json:"moment_types,omitzero"`
	// Metadata is your own data, returned as sent; up to 16 KB as JSON.
	Metadata map[string]any `json:"metadata,omitzero"`
	// WebhookURL is an https URL on the public internet that receives this conversation's events.
	WebhookURL string `json:"webhook_url,omitzero"`
	// Receivers are the vendors that will post the transcript, SourceRecall or SourceDeepgram.
	Receivers []SourceKind `json:"receivers,omitzero"`
	// StartedAt is time zero of the conversation's clock; now when left out.
	StartedAt time.Time `json:"started_at,omitzero"`
}

// ImportConversationParams creates a conversation from a transcript.
type ImportConversationParams struct {
	// Turns is the whole transcript, up to 5,000 turns in any order, with times in seconds from its
	// start. Only final turns are read.
	Turns []TurnInput `json:"turns"`
	Title string      `json:"title,omitzero"`
	// MomentTypes are the kinds to detect, custom moments' names among them; empty detects every type.
	MomentTypes []string `json:"moment_types,omitzero"`
	// Metadata is your own data, returned as sent; up to 16 KB as JSON.
	Metadata map[string]any `json:"metadata,omitzero"`
	// WebhookURL is an https URL on the public internet that receives this conversation's events.
	WebhookURL string `json:"webhook_url,omitzero"`
}

// BotState is where a meeting bot is.
type BotState string

// The bot states.
const (
	BotJoining BotState = "joining"
	// BotWaitingRoom waits for someone to admit it.
	BotWaitingRoom BotState = "waiting_room"
	BotInCall      BotState = "in_call"
	// BotDone left after joining.
	BotDone BotState = "done"
	// BotFailed left without ever joining.
	BotFailed BotState = "failed"
)

// ConversationBot is the meeting bot sent to a conversation's call.
type ConversationBot struct {
	State BotState `json:"state"`
}

// SendBotParams sends a meeting bot.
type SendBotParams struct {
	// MeetingURL is the https link of a Zoom, Google Meet or Microsoft Teams meeting.
	MeetingURL string `json:"meeting_url"`
	// Name is what the bot joins as, which everyone in the call sees; Sparkle Notetaker when empty.
	Name string `json:"name,omitzero"`
}

// ConversationService calls the conversation operations.
type ConversationService struct {
	Turns      *TurnService
	Moments    *ConversationMomentService
	Audio      *AudioService
	Deliveries *ConversationDeliveryService
	client     *Client
}

// Create starts a live conversation in the API key's environment. Its receivers' paths and its
// webhook's signing secret are shown only in this response.
func (s *ConversationService) Create(
	ctx context.Context, params CreateConversationParams, opts ...RequestOption,
) (*CreatedConversation, error) {
	return call[CreatedConversation](ctx, s.client, http.MethodPost, endpoint("conversations"), nil, params, opts)
}

// Import creates a conversation from a whole transcript and detects its moments as a live run would
// have. It returns at once, with the conversation processing: the moments arrive on the stream and
// the webhooks, and the conversation ends by itself.
func (s *ConversationService) Import(
	ctx context.Context, params ImportConversationParams, opts ...RequestOption,
) (*ImportedConversation, error) {
	return call[ImportedConversation](
		ctx, s.client, http.MethodPost, endpoint("conversations", "import"), nil, params, opts)
}

// Get returns one conversation.
func (s *ConversationService) Get(ctx context.Context, id string, opts ...RequestOption) (*Conversation, error) {
	return call[Conversation](ctx, s.client, http.MethodGet, endpoint("conversations", id), nil, nil, opts)
}

// List yields the organization's conversations, newest first.
func (s *ConversationService) List(
	ctx context.Context, params *ListParams, opts ...RequestOption,
) iter.Seq2[ConversationListItem, error] {
	return listAll[ConversationListItem](ctx, s.client, endpoint("conversations"), params.query(), opts)
}

// ListPage returns one page of List.
func (s *ConversationService) ListPage(
	ctx context.Context, params *ListParams, opts ...RequestOption,
) (*Page[ConversationListItem], error) {
	return listPage[ConversationListItem](ctx, s.client, endpoint("conversations"), params.query(), opts)
}

// End stops the conversation taking turns. The moments still pending arrive on the stream and the
// webhooks within seconds, then conversation.ended.
func (s *ConversationService) End(ctx context.Context, id string, opts ...RequestOption) (*Conversation, error) {
	return call[Conversation](ctx, s.client, http.MethodPost, endpoint("conversations", id, "end"), nil, nil, opts)
}

// Delete erases the conversation with its turns, its moments and the webhook deliveries carrying them.
func (s *ConversationService) Delete(ctx context.Context, id string, opts ...RequestOption) error {
	return s.client.do(ctx, http.MethodDelete, endpoint("conversations", id), nil, nil, nil, opts)
}

// SendBot sends a meeting bot that transcribes the call into the conversation, which must be live and
// have had no bot. Someone in the meeting has to admit it, and the conversation ends once it leaves.
// Getting consent to record is up to you.
func (s *ConversationService) SendBot(
	ctx context.Context, id string, params SendBotParams, opts ...RequestOption,
) (*ConversationBot, error) {
	return call[ConversationBot](ctx, s.client, http.MethodPost, endpoint("conversations", id, "bot"), nil, params, opts)
}

// Channel is which side of a call a turn was heard on.
type Channel string

// The channels.
const (
	// ChannelMic is whoever runs the capture.
	ChannelMic Channel = "mic"
	// ChannelRemote is everyone else.
	ChannelRemote Channel = "remote"
)

// TurnInput is one stretch of one person speaking, as you send it.
type TurnInput struct {
	// ID is your own. Sending it again replaces the turn.
	ID string `json:"id"`
	// Final marks a finished turn. Only final turns are read for moments.
	Final bool `json:"final"`
	// Speaker is a stable key for who is speaking: the same key is the same person.
	Speaker string `json:"speaker"`
	// Name is the speaker's name, when you know it.
	Name    string  `json:"name,omitzero"`
	Channel Channel `json:"channel"`
	// Start and End are seconds from the conversation's StartedAt.
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

// Turn is a stored turn.
type Turn struct {
	// ID is Sparkle's own; ClientTurnID is the one it was sent with, which moments name it by.
	ID             string     `json:"id"`
	ClientTurnID   string     `json:"client_turn_id"`
	ConversationID string     `json:"conversation_id"`
	SourceID       string     `json:"source_id"`
	SourceKind     SourceKind `json:"source_kind"`
	SpeakerKey     string     `json:"speaker_key"`
	SpeakerName    string     `json:"speaker_name"`
	Channel        Channel    `json:"channel"`
	// StartS and EndS are seconds from its source's start.
	StartS float64 `json:"start_s"`
	EndS   float64 `json:"end_s"`
	Text   string  `json:"text"`
	Final  bool    `json:"final"`
	// Revision is 1, plus one for each time the turn was replaced.
	Revision  int       `json:"revision"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TurnService calls the operations on a conversation's turns.
type TurnService struct{ client *Client }

// Send stores turns, in requests of up to 500, one after another. A turn sent again under the same ID
// replaces it, so sending a batch twice is safe. With [WithIdempotencyKey], the requests after the
// first add :1, :2 and so on to the key.
func (s *TurnService) Send(ctx context.Context, conversationID string, turns []TurnInput, opts ...RequestOption) error {
	var o requestOptions
	for _, opt := range opts {
		opt(&o)
	}
	for batch := 0; batch*turnsPerRequest < len(turns); batch++ {
		batchOpts := opts
		if o.idempotencyKey != "" && batch > 0 {
			batchOpts = append(opts[:len(opts):len(opts)], WithIdempotencyKey(fmt.Sprintf("%s:%d", o.idempotencyKey, batch)))
		}
		rest := turns[batch*turnsPerRequest:]
		body := struct {
			Turns []TurnInput `json:"turns"`
		}{rest[:min(len(rest), turnsPerRequest)]}
		path := endpoint("conversations", conversationID, "turns")
		if err := s.client.do(ctx, http.MethodPost, path, nil, body, nil, batchOpts); err != nil {
			return err
		}
	}
	return nil
}

// List yields the stored turns, partial ones included, in start order.
func (s *TurnService) List(
	ctx context.Context, conversationID string, params *ListParams, opts ...RequestOption,
) iter.Seq2[Turn, error] {
	return listAll[Turn](ctx, s.client, endpoint("conversations", conversationID, "turns"), params.query(), opts)
}

// ListPage returns one page of List.
func (s *TurnService) ListPage(
	ctx context.Context, conversationID string, params *ListParams, opts ...RequestOption,
) (*Page[Turn], error) {
	return listPage[Turn](ctx, s.client, endpoint("conversations", conversationID, "turns"), params.query(), opts)
}

// The built-in moment kinds. A [Moment] can also have a custom moment's name as its kind.
const (
	KindQuestionOpen     = "question.open"
	KindQuestionDirected = "question.directed"
	KindKnowledgeGap     = "knowledge_gap"
	KindReference        = "reference"
	KindRequestFind      = "request.find"
	KindRequestDo        = "request.do"
	KindDecision         = "decision"
	KindWorkItem         = "work_item"
	KindNextSteps        = "next_steps"
	KindIdeasWanted      = "ideas_wanted"
)

// Moment is something that happened in a conversation.
type Moment struct {
	ID             string `json:"id"`
	Object         string `json:"object"`
	ConversationID string `json:"conversation_id"`
	// Kind is a built-in kind, such as KindDecision, or a custom moment's name.
	Kind string `json:"kind"`
	// Title is a short line saying what happened, after who said it; nil when none was written in time.
	Title *string `json:"title"`
	// Text is the turn that set it off, consecutive turns of one speaker merged.
	Text    string        `json:"text"`
	Speaker MomentSpeaker `json:"speaker"`
	// At is when that turn ended, in seconds from the conversation's StartedAt.
	At float64 `json:"at"`
	// Confidence is the classifier's probability for it, from 0 to 1.
	Confidence float64 `json:"confidence"`
	// TurnIDs are your IDs of the turns in Text.
	TurnIDs []string `json:"turn_ids"`
	// SettledMS is how long after the turn ended the moment was let go, in conversation time.
	SettledMS  int    `json:"settled_ms"`
	Classifier string `json:"classifier"`
	// Definition is the custom moment it was detected as; nil for a built-in kind.
	Definition *MomentDefinition `json:"definition"`
	// Conversation is the call it is from, on webhooks and the organization's stream. It is nil on the
	// conversation's own stream, which you may relay to a web page, and in listings.
	Conversation *MomentConversation `json:"conversation,omitzero"`
	CreatedAt    time.Time           `json:"created_at"`
}

// MomentConversation is what a moment.detected event says about the moment's conversation.
type MomentConversation struct {
	// Title is empty when the conversation was created without one.
	Title string `json:"title"`
	// Metadata is your own data. Its numbers are float64, so keep 64-bit IDs in it as strings.
	Metadata map[string]any `json:"metadata"`
	// URL is its page in the dashboard, for people signed in to your organization.
	URL string `json:"url"`
}

// MomentSpeaker is who said a moment.
type MomentSpeaker struct {
	Key string `json:"key"`
	// Name is nil when the turn was sent without one.
	Name *string `json:"name"`
}

// String returns the speaker's name, or the key when there is none.
func (s MomentSpeaker) String() string {
	if s.Name != nil {
		return *s.Name
	}
	return s.Key
}

// MomentDefinition is the custom moment a [Moment] was detected as, as it was then.
type MomentDefinition struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	Label   string `json:"label"`
	Color   Color  `json:"color"`
}

// ConversationMomentService lists the moments detected in a conversation.
type ConversationMomentService struct{ client *Client }

// List yields the conversation's moments in the order they were let go.
func (s *ConversationMomentService) List(
	ctx context.Context, conversationID string, params *ListParams, opts ...RequestOption,
) iter.Seq2[Moment, error] {
	return listAll[Moment](ctx, s.client, endpoint("conversations", conversationID, "moments"), params.query(), opts)
}

// ListPage returns one page of List.
func (s *ConversationMomentService) ListPage(
	ctx context.Context, conversationID string, params *ListParams, opts ...RequestOption,
) (*Page[Moment], error) {
	return listPage[Moment](ctx, s.client, endpoint("conversations", conversationID, "moments"), params.query(), opts)
}

// AudioSource is which of a conversation's two audio streams a session is for.
type AudioSource string

// The audio sources.
const (
	// AudioLocal is the capturing person's microphone.
	AudioLocal AudioSource = "local"
	// AudioRemote is everyone else.
	AudioRemote AudioSource = "remote"
)

// CreateAudioSessionParams opens an audio session.
type CreateAudioSessionParams struct {
	Source AudioSource `json:"source"`
	// SampleRate is the audio's samples per second: 16000, 24000, 44100 or 48000.
	SampleRate int `json:"sample_rate"`
	// Language is a language code such as en or pt-BR, or multi to detect it; en when empty.
	Language string `json:"language,omitzero"`
	// Encoding is linear16, raw 16-bit little-endian mono PCM, when empty: the only one there is.
	Encoding string `json:"encoding"`
}

// AudioSession is a WebSocket that takes one source of a conversation's audio.
type AudioSession struct {
	// URL opens the socket once, until ExpiresAt, with no API key. Token is already in it.
	URL       string    `json:"url,omitzero"`
	Token     string    `json:"token,omitzero"`
	ExpiresAt time.Time `json:"expires_at"`
}

// AudioService opens audio sessions.
type AudioService struct{ client *Client }

// CreateSession grants a WebSocket that transcribes one source of the conversation's audio into its
// turns, for your backend to hand to the browser that captures it. The URL works once, within a
// minute, so create one for every connection, reconnects included. A source already streaming is a
// 409 with the code conflict.audio_source_streaming. No audio is stored.
func (s *AudioService) CreateSession(
	ctx context.Context, conversationID string, params CreateAudioSessionParams, opts ...RequestOption,
) (*AudioSession, error) {
	if params.Encoding == "" {
		params.Encoding = "linear16"
	}
	path := endpoint("conversations", conversationID, "audio-sessions")
	return call[AudioSession](ctx, s.client, http.MethodPost, path, nil, params, opts)
}

// ConversationDelivery is a delivery of one of a conversation's events.
type ConversationDelivery struct {
	WebhookDelivery
	// URLHost is the host of the webhook's or destination's URL, with its port when it names one.
	URLHost string `json:"url_host"`
}

// ConversationDeliveryService lists the deliveries of a conversation's events.
type ConversationDeliveryService struct{ client *Client }

// List yields the deliveries of the conversation's events, newest first, to the organization's webhooks
// and http destinations, and to its own webhook.
func (s *ConversationDeliveryService) List(
	ctx context.Context, conversationID string, params *ListParams, opts ...RequestOption,
) iter.Seq2[ConversationDelivery, error] {
	path := endpoint("conversations", conversationID, "deliveries")
	return listAll[ConversationDelivery](ctx, s.client, path, params.query(), opts)
}

// ListPage returns one page of List.
func (s *ConversationDeliveryService) ListPage(
	ctx context.Context, conversationID string, params *ListParams, opts ...RequestOption,
) (*Page[ConversationDelivery], error) {
	path := endpoint("conversations", conversationID, "deliveries")
	return listPage[ConversationDelivery](ctx, s.client, path, params.query(), opts)
}
