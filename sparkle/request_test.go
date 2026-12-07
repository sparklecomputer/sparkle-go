package sparkle

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

const conversationJSON = `{"id":"cnv_1","status":"live"}`

func TestRetriesKeepTheIdempotencyKey(t *testing.T) {
	// Retry-After keeps the test fast; the API sends none with this 409, so a real retry backs off.
	inProgress := reply(409, `{"status":409,"code":"conflict.idempotency_key"}`, "Retry-After", "0")
	c, tr := newTestClient(t, []http.RoundTripper{unavailable(), inProgress, reply(200, conversationJSON)})

	ended, err := c.Conversations.End(t.Context(), "cnv_1")
	if err != nil {
		t.Fatal(err)
	}

	keys := tr.headers("Idempotency-Key")
	if ended.ID != "cnv_1" || len(keys) != 3 || keys[0] == "" || keys[0] != keys[1] || keys[0] != keys[2] {
		t.Errorf("got conversation %q with keys %q", ended.ID, keys)
	}
}

func TestIdempotencyKeys(t *testing.T) {
	ok := reply(200, conversationJSON)
	c, tr := newTestClient(t, []http.RoundTripper{ok, ok, ok, ok, reply(204, "")})
	ctx := t.Context()

	_, err1 := c.Conversations.End(ctx, "cnv_1", WithIdempotencyKey("end-cnv_1"))
	_, err2 := c.Conversations.End(ctx, "cnv_1")
	_, err3 := c.Connections.Update(ctx, "con_1", UpdateConnectionParams{})
	_, err4 := c.Conversations.Get(ctx, "cnv_1")
	err5 := c.Conversations.Delete(ctx, "cnv_1")
	if err := errors.Join(err1, err2, err3, err4, err5); err != nil {
		t.Fatal(err)
	}

	keys := tr.headers("Idempotency-Key")
	if keys[0] != "end-cnv_1" {
		t.Errorf("the caller's key was sent as %q", keys[0])
	}
	if keys[1] == "" || keys[2] == "" || keys[1] == keys[2] {
		t.Errorf("each write needs a key of its own, got %q", keys[1:3])
	}
	if keys[3] != "" || keys[4] != "" {
		t.Errorf("a GET and a DELETE take no key, got %q", keys[3:])
	}
}

func TestFailuresThatAreNotRetried(t *testing.T) {
	problem := `{"type":"https://sparkle.ai/errors/validation","title":"Validation failed","status":422,
		"detail":"title is too long","code":"validation.max_length","request_id":"req_1","suggestion":"Shorten it",
		"errors":[{"field":"title","message":"too long","code":"max_length"}]}`
	tests := []struct {
		name  string
		reply http.RoundTripper
		want  Error
	}{
		{"a validation problem", reply(422, problem), Error{
			Type: "https://sparkle.ai/errors/validation", Title: "Validation failed", Status: 422,
			Detail: "title is too long", Code: "validation.max_length", RequestID: "req_1",
		}},
		{"a 409 of another kind", reply(409, `{"code":"conflict.custom_moment_name","detail":"taken"}`), Error{
			Type: "about:blank", Title: "Conflict", Status: 409, Detail: "taken", Code: "conflict.custom_moment_name",
		}},
		{"a deployment without audio", reply(503, `{"code":"audio.not_configured"}`, "Retry-After", "0"), Error{
			Type: "about:blank", Title: "Service Unavailable", Status: 503, Detail: `{"code":"audio.not_configured"}`,
			Code: "audio.not_configured",
		}},
		{"a Retry-After over a minute", reply(429, "slow down", "Retry-After", "120", "X-Request-ID", "req_9"), Error{
			Type: "about:blank", Title: "Too Many Requests", Status: 429, Detail: "slow down", Code: "http.429",
			RequestID: "req_9", RetryAfter: 2 * time.Minute,
		}},
		{"a retry_after over a minute in the body", reply(429, `{"detail":"slow down","retry_after":61}`), Error{
			Type: "about:blank", Title: "Too Many Requests", Status: 429, Detail: "slow down", Code: "http.429",
			RetryAfter: 61 * time.Second,
		}},
		{"a success that isn't JSON", reply(200, "<html>gateway</html>", "X-Request-ID", "req_3"), Error{
			Type: "about:blank", Title: "Invalid response", Status: 200,
			Detail: "The response isn't the JSON the SDK expects.", Code: CodeInvalidJSON, RequestID: "req_3",
		}},
		{"a success without its body", reply(200, ""), Error{
			Type: "about:blank", Title: "Invalid response", Status: 200,
			Detail: "The response isn't the JSON the SDK expects.", Code: CodeInvalidJSON,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, tr := newTestClient(t, []http.RoundTripper{tt.reply})

			_, err := c.Conversations.Create(t.Context(), CreateConversationParams{Title: "x"})

			e := asError(t, err)
			got := Error{
				Type: e.Type, Title: e.Title, Status: e.Status, Detail: e.Detail, Code: e.Code,
				RequestID: e.RequestID, RetryAfter: e.RetryAfter,
			}
			if got.Error() != tt.want.Error() || got.Type != tt.want.Type || got.Title != tt.want.Title ||
				got.RetryAfter != tt.want.RetryAfter {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
			if len(tr.sent) != 1 {
				t.Errorf("sent %d requests", len(tr.sent))
			}
			if tt.want.Status == 422 && (len(e.Errors) != 1 || e.Errors[0].Field != "title" || string(e.Body) != problem) {
				t.Errorf("got field errors %+v and body %s", e.Errors, e.Body)
			}
		})
	}
}

func TestNetworkFailureIsRetriedUpToMaxRetries(t *testing.T) {
	refused := errors.New("connection refused")
	c, tr := newTestClient(t, []http.RoundTripper{unavailable(), fail(refused)}, WithMaxRetries(1))

	_, err := c.Conversations.Get(t.Context(), "cnv_1")

	e := asError(t, err)
	if e.Status != 0 || e.Code != CodeNetworkError || !e.Retryable() || !errors.Is(err, refused) {
		t.Errorf("got %v", err)
	}
	if len(tr.sent) != 2 {
		t.Errorf("sent %d requests", len(tr.sent))
	}
}

func TestTimeouts(t *testing.T) {
	t.Run("the client's", func(t *testing.T) {
		c, _ := newTestClient(t, []http.RoundTripper{hang()}, WithTimeout(5*time.Millisecond), WithMaxRetries(0))
		_, err := c.Conversations.Get(t.Context(), "cnv_1")
		if e := asError(t, err); e.Status != 0 || e.Code != CodeTimeout || !e.Retryable() {
			t.Errorf("got %v", e)
		}
	})

	t.Run("the request's", func(t *testing.T) {
		c, _ := newTestClient(t, []http.RoundTripper{hang()}, WithMaxRetries(0))
		_, err := c.Conversations.Get(t.Context(), "cnv_1", WithRequestTimeout(5*time.Millisecond))
		if e := asError(t, err); e.Code != CodeTimeout {
			t.Errorf("got %v", e)
		}
	})

	t.Run("the caller's context", func(t *testing.T) {
		c, tr := newTestClient(t, []http.RoundTripper{hang()})
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Millisecond)
		defer cancel()
		_, err := c.Conversations.Get(ctx, "cnv_1")
		var apiErr *Error
		if !errors.Is(err, context.DeadlineExceeded) || errors.As(err, &apiErr) || len(tr.sent) != 1 {
			t.Errorf("got %v after %d requests", err, len(tr.sent))
		}
	})

	t.Run("the caller's context, between retries", func(t *testing.T) {
		c, tr := newTestClient(t, []http.RoundTripper{reply(429, "", "Retry-After", "30")})
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Millisecond)
		defer cancel()
		_, err := c.Conversations.Get(ctx, "cnv_1")
		if !errors.Is(err, context.DeadlineExceeded) || len(tr.sent) != 1 {
			t.Errorf("got %v after %d requests", err, len(tr.sent))
		}
	})
}

func TestEvaluateTimeouts(t *testing.T) {
	const evaluation = `{"fires":[],"near_misses":[],"stats":{"turns":1,"fires":0,"ms":30}}`
	draft := EvaluateCustomMomentDraftParams{ConversationID: "cnv_1"}

	t.Run("waits past a shorter client timeout", func(t *testing.T) {
		slow := roundTripper(func(r *http.Request) (*http.Response, error) {
			select {
			case <-time.After(30 * time.Millisecond):
				return reply(200, evaluation).RoundTrip(r)
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		})
		c, _ := newTestClient(t, []http.RoundTripper{slow}, WithTimeout(5*time.Millisecond))
		result, err := c.Moments.Evaluate(t.Context(), "mdef_1", EvaluateCustomMomentParams{ConversationID: "cnv_1"})
		if err != nil || result.Stats.MS != 30 {
			t.Errorf("got %+v, %v", result, err)
		}
	})

	t.Run("never retries a timeout", func(t *testing.T) {
		c, tr := newTestClient(t, []http.RoundTripper{hang()})
		_, err := c.Moments.EvaluateDraft(t.Context(), draft, WithRequestTimeout(5*time.Millisecond))
		if e := asError(t, err); e.Code != CodeTimeout || len(tr.sent) != 1 {
			t.Errorf("got %v after %d requests", e, len(tr.sent))
		}
	})

	t.Run("never retries a timeout of the caller's transport", func(t *testing.T) {
		c, tr := newTestClient(t, []http.RoundTripper{fail(context.DeadlineExceeded)})
		_, err := c.Moments.EvaluateDraft(t.Context(), draft)
		if e := asError(t, err); e.Code != CodeTimeout || len(tr.sent) != 1 {
			t.Errorf("got %v after %d requests", e, len(tr.sent))
		}
	})

	t.Run("retries a 5xx", func(t *testing.T) {
		c, tr := newTestClient(t, []http.RoundTripper{unavailable(), reply(200, evaluation)})
		if _, err := c.Moments.EvaluateDraft(t.Context(), draft); err != nil || len(tr.sent) != 2 {
			t.Errorf("got %v after %d requests", err, len(tr.sent))
		}
	})
}

func TestRetryDelay(t *testing.T) {
	for retry, longest := range []time.Duration{
		500 * time.Millisecond, time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 8 * time.Second,
	} {
		if d := retryDelay(nil, retry); d > longest || d < longest*3/4 {
			t.Errorf("retry %d waits %s, want up to a quarter less than %s", retry, d, longest)
		}
	}
	for header, want := range map[string]time.Duration{
		"7":                             7 * time.Second,
		"Wed, 21 Oct 2015 07:28:00 GMT": 0,
		"99999999999999999":             1<<63 - 1,
	} {
		if d, ok := parseRetryAfter(header); !ok || d != want {
			t.Errorf("Retry-After %q is %s, %v", header, d, ok)
		}
	}
	if _, ok := parseRetryAfter("soon"); ok {
		t.Error(`Retry-After "soon" was accepted`)
	}
}
