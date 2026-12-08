package sparkle

import (
	"encoding/json"
	"testing"
)

func TestMomentDetectedHasItsConversationOnlyWhenSent(t *testing.T) {
	const url = "https://app.sparkle.ai/conversations/cnv_1"
	for _, sent := range []string{
		"", `,"conversation":{"title":"Acme renewal","metadata":{"lead_id":"L-42"},"url":"` + url + `"}`,
	} {
		var event Event
		if err := json.Unmarshal([]byte(`{"type":"moment.detected","data":{"id":"mom_1"`+sent+`}}`), &event); err != nil {
			t.Fatal(err)
		}
		moment, ok := event.Data.(*Moment)
		if !ok {
			t.Fatalf("got data %T", event.Data)
		}
		call := moment.Conversation
		if (call != nil) != (sent != "") ||
			call != nil && (call.Title != "Acme renewal" || call.Metadata["lead_id"] != "L-42" || call.URL != url) {
			t.Errorf("got conversation %+v from %q", call, sent)
		}
	}
}

// The API adds to what it sends without a new version: this SDK must read what it doesn't know yet.
func TestEventsFromANewerAPI(t *testing.T) {
	t.Run("an event type", func(t *testing.T) {
		raw := `{"id":"evt_1","type":"conversation.paused","data":{"id":"cnv_1","n":12345678901234567890},"region":"eu"}`
		var event Event
		if err := json.Unmarshal([]byte(raw), &event); err != nil {
			t.Fatal(err)
		}
		data, ok := event.Data.(json.RawMessage)
		if !ok || string(data) != `{"id":"cnv_1","n":12345678901234567890}` {
			t.Errorf("got data %T %s", event.Data, data)
		}
		if event.ID != "evt_1" || event.Type != "conversation.paused" || string(event.Raw) != raw {
			t.Errorf("got %+v", event)
		}
	})

	t.Run("a moment kind, an enum value and a field", func(t *testing.T) {
		raw := `{"id":"evt_2","type":"moment.detected","data":{"id":"mom_1","kind":"risk","mood":"tense",
			"speaker":{"key":"dana","name":null},"definition":{"id":"mdef_1","color":"indigo"}}}`
		var event Event
		if err := json.Unmarshal([]byte(raw), &event); err != nil {
			t.Fatal(err)
		}
		moment, ok := event.Data.(*Moment)
		if !ok || moment.Kind != "risk" || moment.Definition.Color != "indigo" || moment.Speaker.String() != "dana" {
			t.Errorf("got data %+v", event.Data)
		}
		if string(event.Raw) != raw {
			t.Errorf("got raw %s", event.Raw)
		}
	})
}
