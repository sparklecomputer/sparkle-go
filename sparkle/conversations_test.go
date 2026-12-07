package sparkle

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
)

func TestTurnsAreSentInBatches(t *testing.T) {
	accepted := reply(202, "")
	turns := make([]TurnInput, 1001)
	for i := range turns {
		turns[i].ID = fmt.Sprintf("t_%d", i)
	}

	t.Run("in order, with the caller's key and a suffix", func(t *testing.T) {
		c, tr := newTestClient(t, []http.RoundTripper{accepted, accepted, accepted})
		if err := c.Conversations.Turns.Send(t.Context(), "cnv_1", turns, WithIdempotencyKey("batch")); err != nil {
			t.Fatal(err)
		}
		var sent []TurnInput
		var sizes []int
		for _, r := range tr.sent {
			var body struct{ Turns []TurnInput }
			if err := json.Unmarshal([]byte(r.body), &body); err != nil {
				t.Fatal(err)
			}
			sizes = append(sizes, len(body.Turns))
			sent = append(sent, body.Turns...)
		}
		if !slices.Equal(sizes, []int{500, 500, 1}) || !slices.Equal(sent, turns) {
			t.Errorf("sent batches of %v", sizes)
		}
		if keys := tr.headers("Idempotency-Key"); !slices.Equal(keys, []string{"batch", "batch:1", "batch:2"}) {
			t.Errorf("sent keys %q", keys)
		}
	})

	t.Run("each under a key of its own without one", func(t *testing.T) {
		c, tr := newTestClient(t, []http.RoundTripper{accepted, accepted})
		if err := c.Conversations.Turns.Send(t.Context(), "cnv_1", turns[:501]); err != nil {
			t.Fatal(err)
		}
		if keys := tr.headers("Idempotency-Key"); keys[0] == "" || keys[1] == "" || keys[0] == keys[1] {
			t.Errorf("sent keys %q", keys)
		}
	})

	t.Run("stopping at a failed one", func(t *testing.T) {
		c, tr := newTestClient(t, []http.RoundTripper{accepted, reply(404, "")})
		err := c.Conversations.Turns.Send(t.Context(), "cnv_1", turns)
		if asError(t, err).Status != 404 || len(tr.sent) != 2 {
			t.Errorf("got %v after %d requests", err, len(tr.sent))
		}
	})

	t.Run("none for no turns", func(t *testing.T) {
		c, _ := newTestClient(t, nil)
		if err := c.Conversations.Turns.Send(t.Context(), "cnv_1", nil); err != nil {
			t.Error(err)
		}
	})
}

func TestAudioSessionIsLinear16ByDefault(t *testing.T) {
	c, tr := newTestClient(t, []http.RoundTripper{reply(201, `{"url":"wss://example.com/audio?token=tok"}`)})

	params := CreateAudioSessionParams{Source: AudioLocal, SampleRate: 48000}
	if _, err := c.Conversations.Audio.CreateSession(t.Context(), "cnv_1", params); err != nil {
		t.Fatal(err)
	}

	if want := `{"source":"local","sample_rate":48000,"encoding":"linear16"}`; tr.sent[0].body != want {
		t.Errorf("sent %s, want %s", tr.sent[0].body, want)
	}
}
