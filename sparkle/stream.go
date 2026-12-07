package sparkle

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Three of the API's 30-second heartbeats.
const defaultIdleTimeout = 90 * time.Second

// StreamParams configures an event stream.
type StreamParams struct {
	// LastEventID resumes after an event: its [Event.StreamID], saved from an earlier stream.
	LastEventID string
	// IdleTimeout reconnects when not even a heartbeat arrives for this long, which catches a
	// connection that died without closing; 90 seconds when 0, off when negative.
	IdleTimeout time.Duration
	// KeepOpen goes on after conversation.ended, until the context ends.
	KeepOpen bool
	// OnConnection, when set, is called with nil each time the stream connects, and with the reason each
	// time it is about to connect again: an [*Error] when the API couldn't be reached or refused for now,
	// another error when an open connection dropped. The stream waits for it to return.
	OnConnection func(error)
}

var errDropped = errors.New("sparkle: the connection dropped")

// Stream follows the conversation's events as they happen, the moments already detected first. The
// loop ends after conversation.ended; leaving it earlier closes the connection.
//
// When the connection drops or goes idle, or a connection fails with a retryable [*Error], the stream
// reconnects and resumes after the last event, for as long as ctx lasts. Any other failure, and ctx
// ending, is yielded once, last. Ranging over the result again starts over.
func (s *ConversationService) Stream(ctx context.Context, id string, params *StreamParams) iter.Seq2[*Event, error] {
	var p StreamParams
	if params != nil {
		p = *params
	}
	return s.client.stream(ctx, endpoint("conversations", id, "stream"), p)
}

// EventStreamParams configures the development event stream.
type EventStreamParams struct {
	// LastEventID resumes after an event: its [Event.StreamID], saved from an earlier stream.
	LastEventID string
	// IdleTimeout and OnConnection are as for [StreamParams].
	IdleTimeout  time.Duration
	OnConnection func(error)
}

// EventService follows the organization's test events.
type EventService struct{ client *Client }

// Stream follows the events of every test conversation in the organization, as a test webhook subscribed
// to [EventAll] would get them, from now on and until ctx ends. It is for development, and is what
// `sparkle listen` uses: in production, use webhooks. A live API key is refused with a 403, code
// forbidden.event_stream_live_key.
//
// It reconnects as [ConversationService.Stream] does. The API holds events for up to 15 minutes after a
// connection drops. When some after the last one received are gone, or the loop falls that far behind,
// an event of type [EventStreamReset] says so and the stream goes on. Events can be lost without one too,
// as in a long outage.
func (s *EventService) Stream(ctx context.Context, params *EventStreamParams) iter.Seq2[*Event, error] {
	var p EventStreamParams
	if params != nil {
		p = *params
	}
	return s.client.stream(ctx, endpoint("events", "stream"), StreamParams{
		LastEventID: p.LastEventID, IdleTimeout: p.IdleTimeout, OnConnection: p.OnConnection, KeepOpen: true,
	})
}

func (c *Client) stream(ctx context.Context, path string, p StreamParams) iter.Seq2[*Event, error] {
	if p.IdleTimeout == 0 {
		p.IdleTimeout = defaultIdleTimeout
	}
	if p.OnConnection == nil {
		p.OnConnection = func(error) {}
	}
	return func(yield func(*Event, error) bool) {
		st := &eventStream{client: c, path: path, StreamParams: p, retry: -1}
		if err := st.run(ctx, yield); err != nil {
			yield(nil, err)
		}
	}
}

type eventStream struct {
	client *Client
	path   string
	// LastEventID moves with each event received.
	StreamParams
	// retry is the reconnect delay the server asked for; negative until it does.
	retry time.Duration
	// failures counts the connections since the last event.
	failures int
}

// run reads connection after connection until the stream ends, and returns why when that is an error.
func (s *eventStream) run(ctx context.Context, yield func(*Event, error) bool) error {
	for {
		done, err := s.connect(ctx, yield)
		if done {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var apiErr *Error
		if err != nil && (!errors.As(err, &apiErr) || !apiErr.Retryable()) {
			return err
		}
		delay := retryDelay(apiErr, s.failures)
		// The server's retry applies to the first reconnect after a working connection; failures after
		// it back off, so a server that keeps failing isn't hammered.
		if err == nil && s.failures == 0 && s.retry >= 0 {
			delay = s.retry
		}
		s.failures++
		if err == nil {
			err = errDropped
		}
		s.OnConnection(err)
		if err := sleep(ctx, delay); err != nil {
			return err
		}
	}
}

// connect yields the events of one connection. It reports done when the stream is over, and neither
// done nor an error when the connection dropped.
func (s *eventStream) connect(ctx context.Context, yield func(*Event, error) bool) (done bool, err error) {
	connCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	body, err := s.open(ctx, connCtx, cancel)
	if err != nil {
		return false, err
	}
	defer func() { _ = body.Close() }()
	s.OnConnection(nil)

	var r io.Reader = body
	if s.IdleTimeout > 0 {
		idle := time.AfterFunc(s.IdleTimeout, cancel)
		defer idle.Stop()
		r = &idleReader{r: body, timer: idle, timeout: s.IdleTimeout}
	}
	frames := newFrameReader(r, s.LastEventID)
	for {
		frame, err := frames.next()
		if err != nil || ctx.Err() != nil {
			return false, nil
		}
		if frame.retry >= 0 {
			s.retry = frame.retry
		}
		s.LastEventID = frame.id
		if !frame.hasData {
			continue
		}
		s.failures = 0
		event := &Event{}
		if err := json.Unmarshal([]byte(frame.data), event); err != nil {
			return false, invalidJSON(http.StatusOK, "", fmt.Errorf("stream event %s: %w", frame.id, err))
		}
		event.StreamID = frame.id
		if !yield(event, nil) || event.Type == EventConversationEnded && !s.KeepOpen {
			return true, nil
		}
	}
}

// open connects, waiting for the response's headers as long as the client's timeout. The body stays
// open until connCtx, the connection's part of the caller's ctx, ends.
func (s *eventStream) open(ctx, connCtx context.Context, cancel context.CancelFunc) (io.ReadCloser, error) {
	u, err := s.client.url(s.path, nil)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(connCtx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("sparkle: %w", err)
	}
	req.Header = s.client.header("text/event-stream")
	if s.LastEventID != "" {
		req.Header.Set("Last-Event-ID", s.LastEventID)
	}

	var timedOut atomic.Bool
	if s.client.timeout > 0 {
		timer := time.AfterFunc(s.client.timeout, func() {
			timedOut.Store(true)
			cancel()
		})
		defer timer.Stop()
	}
	resp, err := s.client.httpClient.Do(req)
	if err != nil {
		return nil, transportError(ctx, timedOut.Load(), err)
	}
	if !succeeded(resp) {
		defer func() { _ = resp.Body.Close() }()
		text, _ := io.ReadAll(resp.Body)
		return nil, responseError(resp, text)
	}
	return resp.Body, nil
}

// idleReader runs its timer only while a read waits, so a slow consumer isn't taken for a dead
// connection.
type idleReader struct {
	r       io.Reader
	timer   *time.Timer
	timeout time.Duration
}

func (r *idleReader) Read(p []byte) (int, error) {
	r.timer.Reset(r.timeout)
	defer r.timer.Stop()
	return r.r.Read(p)
}

// frame is one block of a server-sent event stream.
type frame struct {
	// id is the stream's last event id, which persists from one block to the next.
	id string
	// hasData is false on a block that only sets fields.
	hasData bool
	data    string
	// retry is negative when the block doesn't set it.
	retry time.Duration
}

// frameReader parses a server-sent event body as the HTML standard does: CRLF, CR and LF line ends,
// multi-line data, comments, a leading byte order mark, and retry. A block cut off by the end of the
// body is dropped, its id included.
type frameReader struct {
	r       *bufio.Reader
	id      string
	started bool
	skipLF  bool
}

// newFrameReader reads r, a stream resumed after lastID.
func newFrameReader(r io.Reader, lastID string) *frameReader {
	return &frameReader{r: bufio.NewReader(r), id: lastID}
}

// next returns the next block that sets any field.
func (f *frameReader) next() (frame, error) {
	block := frame{retry: -1}
	var data []string
	hasFields := false
	for {
		line, err := f.line()
		if err != nil {
			return frame{}, err
		}
		if line == "" {
			if !hasFields {
				continue
			}
			block.id = f.id
			block.hasData = data != nil
			block.data = strings.Join(data, "\n")
			return block, nil
		}
		// A comment is a line whose field name is empty, which no case matches.
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "data":
			data = append(data, value)
		case "id":
			if !strings.Contains(value, "\x00") {
				f.id = value
			}
		case "retry":
			if ms, err := strconv.ParseUint(value, 10, 31); err == nil {
				block.retry = time.Duration(ms) * time.Millisecond
			}
		case "event":
		default:
			continue
		}
		hasFields = true
	}
}

func (f *frameReader) line() (string, error) {
	var line []byte
	for {
		c, err := f.r.ReadByte()
		if err != nil {
			return "", err
		}
		// The second half of a CRLF. The line ended at the CR, so as not to wait for this byte.
		if f.skipLF {
			f.skipLF = false
			if c == '\n' {
				continue
			}
		}
		if c != '\n' && c != '\r' {
			line = append(line, c)
			continue
		}
		f.skipLF = c == '\r'
		text := string(line)
		if !f.started {
			f.started = true
			text = strings.TrimPrefix(text, "\xef\xbb\xbf")
		}
		return text, nil
	}
}
