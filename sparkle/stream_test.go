package sparkle

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func TestFrameReader(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []frame
	}{
		{
			"an id that persists", "id: 1-0\nevent: moment.detected\ndata: {}\n\ndata: café\n\n",
			[]frame{{"1-0", true, "{}", -1}, {"1-0", true, "café", -1}},
		},
		{
			"CRLF, CR and LF line ends", "data: a\r\n\r\ndata: b\r\rdata: c\n\n",
			[]frame{{"", true, "a", -1}, {"", true, "b", -1}, {"", true, "c", -1}},
		},
		{
			"multi-line data, keeping a value's other spaces", "data: {\ndata:  \"a\": 1\ndata\ndata: }\n\n",
			[]frame{{"", true, "{\n \"a\": 1\n\n}", -1}},
		},
		{
			"comments, a byte order mark, unknown fields and blocks without data",
			"\xef\xbb\xbf: connected\n\nid: 7-0\nretry: 250\n\n: heartbeat\n\nmood: calm\n\nretry: soon\ndata: x\n\n",
			[]frame{{"7-0", false, "", 250 * time.Millisecond}, {"7-0", true, "x", -1}},
		},
		{"a byte order mark before a field", "\xef\xbb\xbfdata: x\n\n", []frame{{"", true, "x", -1}}},
		{"a block cut off by the end", "data: done\n\nid: 2-0\ndata: cut off\n", []frame{{"", true, "done", -1}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newFrameReader(iotest.OneByteReader(strings.NewReader(tt.body)), "")
			var got []frame
			for {
				f, err := r.next()
				if err != nil {
					break
				}
				got = append(got, f)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}

	t.Run("a block ending in CR without waiting for more", func(t *testing.T) {
		pr, pw := io.Pipe()
		defer func() { _ = pw.Close() }()
		go func() { _, _ = io.WriteString(pw, "data: x\r\r") }()
		if f, err := newFrameReader(pr, "").next(); err != nil || f.data != "x" {
			t.Errorf("got %+v, %v", f, err)
		}
	})
}

// sse answers with the chunks, then closes, or with keepOpen stays silent until the request ends.
func sse(keepOpen bool, chunks ...string) http.RoundTripper {
	return sseFunc(func(ctx context.Context, w io.Writer) {
		for _, chunk := range chunks {
			_, _ = io.WriteString(w, chunk)
		}
		if keepOpen {
			<-ctx.Done()
		}
	})
}

func sseFunc(write func(context.Context, io.Writer)) http.RoundTripper {
	return roundTripper(func(r *http.Request) (*http.Response, error) {
		pr, pw := io.Pipe()
		go func() {
			write(r.Context(), pw)
			_ = pw.CloseWithError(r.Context().Err())
		}()
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: pr, Request: r}, nil
	})
}

func eventFrame(streamID, id string, typ EventType) string {
	return fmt.Sprintf("id: %s\nevent: %s\ndata: {\"id\":%q,\"type\":%q,\"data\":{}}\n\n", streamID, typ, id, typ)
}

func ping(n int) string {
	return eventFrame(fmt.Sprintf("%d-0", n), fmt.Sprintf("evt_%d", n), EventWebhookPing)
}

// collect reads up to limit events, or every one when limit is 0.
func collect(ctx context.Context, c *Client, params *StreamParams, limit int) (events []*Event, err error) {
	for event, err := range c.Conversations.Stream(ctx, "cnv_1", params) {
		if err != nil {
			return events, err
		}
		if events = append(events, event); len(events) == limit {
			break
		}
	}
	return events, nil
}

func eventIDs(events []*Event) string {
	var ids []string
	for _, event := range events {
		ids = append(ids, event.ID)
	}
	return strings.Join(ids, " ")
}

func TestStreamResumesAfterADrop(t *testing.T) {
	// The first connection drops inside its second event, whose id must not count as received. The
	// last one opens with a block that has no id, which must not lose the position.
	second := ping(2)
	c, tr := newTestClient(t, []http.RoundTripper{
		sse(false, ": connected\n\nretry: 0\n\n", ping(1), second[:len(second)-10]),
		unavailable(),
		sse(false, "retry: 0\n\n"),
		sse(true, ping(2)),
	})

	events, err := collect(t.Context(), c, nil, 2)
	if err != nil {
		t.Fatal(err)
	}

	if got := eventIDs(events); got != "evt_1 evt_2" || events[1].StreamID != "2-0" {
		t.Errorf("got %s, the last at %s", got, events[1].StreamID)
	}
	if got := tr.headers("Last-Event-ID"); !slices.Equal(got, []string{"", "1-0", "1-0", "1-0"}) {
		t.Errorf("resumed after %q", got)
	}
	if r := tr.sent[0]; r.URL.String() != DefaultBaseURL+"/conversations/cnv_1/stream" ||
		r.Header.Get("X-API-Key") != "spk_test_key" || r.Header.Get("Accept") != "text/event-stream" {
		t.Errorf("sent %s with %v", r.URL, r.Header)
	}
	if tr.sent[3].Context().Err() == nil {
		t.Error("leaving the loop left the connection open")
	}
}

func TestStreamResumesFromTheGivenID(t *testing.T) {
	c, tr := newTestClient(t, []http.RoundTripper{sse(true, ping(5))})

	events, err := collect(t.Context(), c, &StreamParams{LastEventID: "4-0"}, 1)

	if err != nil || eventIDs(events) != "evt_5" || tr.sent[0].Header.Get("Last-Event-ID") != "4-0" {
		t.Errorf("got %s, %v, resuming after %q", eventIDs(events), err, tr.sent[0].Header.Get("Last-Event-ID"))
	}
}

func TestStreamStopsWhenRefused(t *testing.T) {
	refused := reply(401, `{"code":"auth.invalid_api_key","detail":"x"}`)

	t.Run("at first", func(t *testing.T) {
		c, _ := newTestClient(t, []http.RoundTripper{refused})
		events, err := collect(t.Context(), c, nil, 0)
		if len(events) != 0 || asError(t, err).Code != "auth.invalid_api_key" {
			t.Errorf("got %s, %v", eventIDs(events), err)
		}
	})

	t.Run("on a reconnect", func(t *testing.T) {
		c, _ := newTestClient(t, []http.RoundTripper{sse(false, "retry: 0\n\n", ping(1)), refused})
		events, err := collect(t.Context(), c, nil, 0)
		if eventIDs(events) != "evt_1" || asError(t, err).Status != 401 {
			t.Errorf("got %s, %v", eventIDs(events), err)
		}
	})

	t.Run("by an event that isn't JSON", func(t *testing.T) {
		c, _ := newTestClient(t, []http.RoundTripper{sse(true, "data: <html>\n\n")})
		if _, err := collect(t.Context(), c, nil, 0); asError(t, err).Code != CodeInvalidJSON {
			t.Errorf("got %v", err)
		}
	})
}

func TestStreamYieldsTheContextError(t *testing.T) {
	c, _ := newTestClient(t, []http.RoundTripper{sse(true, ping(1), ping(2))})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var ids []string
	var errs []error
	for event, err := range c.Conversations.Stream(ctx, "cnv_1", nil) {
		if err != nil {
			errs = append(errs, err)
			continue
		}
		ids = append(ids, event.ID)
		cancel()
	}

	if !slices.Equal(ids, []string{"evt_1"}) || len(errs) != 1 || !errors.Is(errs[0], context.Canceled) {
		t.Errorf("got %v, then %v", ids, errs)
	}
}

func TestStreamConnectTimeout(t *testing.T) {
	c, tr := newTestClient(t, []http.RoundTripper{hang(), sse(true, ping(1))}, WithTimeout(20*time.Millisecond))

	events, err := collect(t.Context(), c, nil, 1)

	if err != nil || eventIDs(events) != "evt_1" || len(tr.sent) != 2 {
		t.Errorf("got %s, %v after %d requests", eventIDs(events), err, len(tr.sent))
	}
}

func TestStreamIdleTimeout(t *testing.T) {
	t.Run("reconnects after silence", func(t *testing.T) {
		c, tr := newTestClient(t, []http.RoundTripper{sse(true, "retry: 0\n\n", ping(1)), sse(true, ping(2))})
		events, err := collect(t.Context(), c, &StreamParams{IdleTimeout: 30 * time.Millisecond}, 2)
		if err != nil || eventIDs(events) != "evt_1 evt_2" || tr.sent[1].Header.Get("Last-Event-ID") != "1-0" {
			t.Errorf("got %s, %v", eventIDs(events), err)
		}
	})

	t.Run("stays connected while heartbeats arrive", func(t *testing.T) {
		c, tr := newTestClient(t, []http.RoundTripper{sseFunc(func(ctx context.Context, w io.Writer) {
			for range 8 {
				time.Sleep(50 * time.Millisecond)
				_, _ = io.WriteString(w, ": heartbeat\n\n")
			}
			_, _ = io.WriteString(w, ping(1))
			<-ctx.Done()
		})})
		events, err := collect(t.Context(), c, &StreamParams{IdleTimeout: 250 * time.Millisecond}, 1)
		if err != nil || eventIDs(events) != "evt_1" || len(tr.sent) != 1 {
			t.Errorf("got %s, %v after %d requests", eventIDs(events), err, len(tr.sent))
		}
	})

	t.Run("doesn't count the time the loop spends on an event", func(t *testing.T) {
		c, tr := newTestClient(t, []http.RoundTripper{
			sse(true, ping(1), eventFrame("2-0", "evt_2", EventConversationEnded)),
		})
		for _, err := range c.Conversations.Stream(t.Context(), "cnv_1", &StreamParams{IdleTimeout: 100 * time.Millisecond}) {
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(200 * time.Millisecond)
		}
		if len(tr.sent) != 1 {
			t.Errorf("sent %d requests", len(tr.sent))
		}
	})
}

func TestStreamEndsWithTheConversation(t *testing.T) {
	frames := []string{ping(1), eventFrame("2-0", "evt_2", EventConversationEnded), ping(3)}
	c, tr := newTestClient(t, []http.RoundTripper{sse(true, frames...), sse(true, frames...)})

	ended, err := collect(t.Context(), c, nil, 0)
	if err != nil || eventIDs(ended) != "evt_1 evt_2" {
		t.Errorf("got %s, %v", eventIDs(ended), err)
	}
	if tr.sent[0].Context().Err() == nil {
		t.Error("the connection was left open")
	}

	kept, err := collect(t.Context(), c, &StreamParams{KeepOpen: true}, 3)
	if err != nil || eventIDs(kept) != "evt_1 evt_2 evt_3" {
		t.Errorf("with KeepOpen, got %s, %v", eventIDs(kept), err)
	}
}

func TestOrganizationStream(t *testing.T) {
	// The API opens with a position and no event, to resume from when nothing has happened yet.
	c, tr := newTestClient(t, []http.RoundTripper{
		sse(false, "retry: 0\n\nid: 4-0\n\n"),
		reply(429, `{"code":"rate_limit.event_streams"}`, "Retry-After", "0"),
		sse(true, "id: 4-1\ndata: {\"type\":\"stream.reset\"}\n\n", eventFrame("5-0", "evt_5", EventConversationEnded), ping(6)),
	})

	var got []EventType
	var connections []string
	params := &EventStreamParams{OnConnection: func(err error) {
		var apiErr *Error
		switch {
		case err == nil:
			connections = append(connections, "connected")
		case errors.As(err, &apiErr):
			connections = append(connections, apiErr.Code)
		default:
			connections = append(connections, "dropped")
		}
	}}
	for event, err := range c.Events.Stream(t.Context(), params) {
		if err != nil {
			t.Fatal(err)
		}
		if got = append(got, event.Type); len(got) == 3 {
			break
		}
	}

	// It goes on after a conversation has ended.
	if want := []EventType{EventStreamReset, EventConversationEnded, EventWebhookPing}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if want := []string{"connected", "dropped", "rate_limit.event_streams", "connected"}; !slices.Equal(connections, want) {
		t.Errorf("reported %q, want %q", connections, want)
	}
	if got := tr.headers("Last-Event-ID"); !slices.Equal(got, []string{"", "4-0", "4-0"}) {
		t.Errorf("resumed after %q", got)
	}
	if want := "GET /events/stream"; tr.requests()[1] != want {
		t.Errorf("sent %s, want %s", tr.requests()[1], want)
	}
}
