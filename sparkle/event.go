package sparkle

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"
)

// EventType is what an [Event] reports.
type EventType string

// The event types. A conversation's stream sends moment.detected and conversation.ended; webhooks and
// the organization's stream get the rest too.
const (
	EventMomentDetected      EventType = "moment.detected"
	EventConversationCreated EventType = "conversation.created"
	EventConversationEnded   EventType = "conversation.ended"
	EventConversationDeleted EventType = "conversation.deleted"
	// EventWebhookPing checks a webhook's URL. It is always sent and can't be subscribed to.
	EventWebhookPing EventType = "webhook.ping"
	// EventStreamReset comes only on the organization's stream, when events before the next one were
	// missed and are no longer held. It has nothing but its type: no ID to drop repeats by.
	EventStreamReset EventType = "stream.reset"
	// EventAll subscribes a webhook to every event, those added later included. It goes alone in the
	// list, and no event has it as its type.
	EventAll EventType = "*"
)

// Event is one event, the same on the organization's stream and as a webhook's body. A conversation's own
// stream, which you may relay to a web page, leaves out your metadata: [Moment] has no Conversation there,
// and [ConversationEnded] has its Conversation's Metadata empty.
type Event struct {
	// ID stays the same on every retry and replay, and on the stream and webhooks alike: use it to drop
	// repeats.
	ID     string    `json:"id"`
	Object string    `json:"object"`
	Type   EventType `json:"type"`
	// Livemode reports whether the event belongs to the live environment.
	Livemode  bool      `json:"livemode"`
	CreatedAt time.Time `json:"created_at"`
	// Data depends on Type:
	//
	//	moment.detected       *Moment
	//	conversation.created  *Conversation
	//	conversation.ended    *ConversationEnded
	//	conversation.deleted  *DeletedConversation
	//	webhook.ping          *WebhookPing
	//	stream.reset          *StreamReset
	//
	// A type this version of the SDK doesn't know has a json.RawMessage.
	Data any `json:"data"`

	// Raw is the event's JSON as it arrived, fields the SDK doesn't know included. Store or forward it
	// rather than a re-encoded Event.
	Raw json.RawMessage `json:"-"`
	// StreamID is the event's position on the stream it came from, to resume after with [StreamParams]
	// LastEventID. Empty on a webhook's event.
	StreamID string `json:"-"`
}

// ConversationEnded is the data of conversation.ended, sent after the conversation's last moment.
type ConversationEnded struct {
	// Conversation has empty Metadata on the conversation's own stream.
	Conversation Conversation        `json:"conversation"`
	Summary      ConversationSummary `json:"summary"`
	Reason       EndReason           `json:"reason"`
}

// EndReason is why a conversation ended. Treat a value you don't know as EndRequested.
type EndReason string

// The end reasons.
const (
	// EndRequested is a call to End, the dashboard, or the vendor ending a connection's call.
	EndRequested EndReason = "requested"
	// EndIdle is an hour without a turn or an open audio socket.
	EndIdle EndReason = "idle"
	// EndCompleted is an imported transcript read to its end.
	EndCompleted EndReason = "completed"
	// EndFailed is an imported transcript that could not be read to its end.
	EndFailed EndReason = "failed"
	// EndPlanLimit is Free or test usage reaching 120% of a monthly allowance.
	EndPlanLimit EndReason = "plan_limit"
)

// ConversationSummary is what an ended conversation produced.
type ConversationSummary struct {
	MomentsCount int `json:"moments_count"`
	// MomentsByKind leaves out the kinds with no moment.
	MomentsByKind map[string]int `json:"moments_by_kind"`
	// DurationS is the seconds from StartedAt to EndedAt.
	DurationS float64 `json:"duration_s"`
	// TurnsCount counts final turns only.
	TurnsCount int `json:"turns_count"`
}

// DeletedConversation is the data of conversation.deleted.
type DeletedConversation struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Deleted bool   `json:"deleted"`
}

// WebhookPing is the data of webhook.ping, always empty.
type WebhookPing struct{}

// StreamReset is the data of stream.reset, always empty.
type StreamReset struct{}

// UnmarshalJSON decodes the event with the Data its Type has.
func (e *Event) UnmarshalJSON(b []byte) error {
	// The local type drops this method, and its shallower Data takes the place of the event's.
	type plain Event
	event := struct {
		*plain
		Data json.RawMessage `json:"data"`
	}{plain: &plain{}}
	if err := json.Unmarshal(b, &event); err != nil {
		return err
	}

	var data any
	switch event.Type {
	case EventMomentDetected:
		data = new(Moment)
	case EventConversationCreated:
		data = new(Conversation)
	case EventConversationEnded:
		data = new(ConversationEnded)
	case EventConversationDeleted:
		data = new(DeletedConversation)
	case EventWebhookPing:
		data = new(WebhookPing)
	case EventStreamReset:
		data = new(StreamReset)
	}
	if data == nil {
		data = event.Data
	} else if len(event.Data) > 0 {
		if err := json.Unmarshal(event.Data, data); err != nil {
			return fmt.Errorf("%s data: %w", event.Type, err)
		}
	}

	*e = Event(*event.plain)
	e.Data = data
	e.Raw = bytes.Clone(b)
	return nil
}
