package sparkle

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// sentRequest is a request as the transport got it, with its body read.
type sentRequest struct {
	*http.Request
	body string
}

// transport answers each request with the next of its replies and records what was sent.
type transport struct {
	t       *testing.T
	replies []http.RoundTripper
	mu      sync.Mutex
	sent    []sentRequest
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func (tr *transport) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
	}
	tr.mu.Lock()
	n := len(tr.sent)
	tr.sent = append(tr.sent, sentRequest{r, string(body)})
	tr.mu.Unlock()
	if n >= len(tr.replies) {
		tr.t.Errorf("unexpected request %d: %s %s", n+1, r.Method, r.URL)
		return nil, errors.New("no reply left")
	}
	return tr.replies[n].RoundTrip(r)
}

// requests lists what was sent as "METHOD URL", without the base URL.
func (tr *transport) requests() []string {
	var list []string
	for _, r := range tr.sent {
		list = append(list, r.Method+" "+strings.TrimPrefix(r.URL.String(), DefaultBaseURL))
	}
	return list
}

func (tr *transport) headers(name string) []string {
	var list []string
	for _, r := range tr.sent {
		list = append(list, r.Header.Get(name))
	}
	return list
}

// reply answers with a body and headers given as name, value pairs.
func reply(status int, body string, headers ...string) http.RoundTripper {
	return roundTripper(func(r *http.Request) (*http.Response, error) {
		h := http.Header{}
		for i := 0; i < len(headers); i += 2 {
			h.Set(headers[i], headers[i+1])
		}
		return &http.Response{
			StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r,
		}, nil
	})
}

func fail(err error) http.RoundTripper {
	return roundTripper(func(*http.Request) (*http.Response, error) { return nil, err })
}

// hang never answers on its own.
func hang() http.RoundTripper {
	return roundTripper(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
}

func unavailable() http.RoundTripper {
	return reply(503, `{"title":"Unavailable","status":503}`, "Retry-After", "0")
}

func newTestClient(t *testing.T, replies []http.RoundTripper, opts ...ClientOption) (*Client, *transport) {
	t.Helper()
	t.Setenv("SPARKLE_BASE_URL", "")
	tr := &transport{t: t, replies: replies}
	opts = append([]ClientOption{WithAPIKey("spk_test_key"), WithHTTPClient(&http.Client{Transport: tr})}, opts...)
	c, err := New(opts...)
	if err != nil {
		t.Fatal(err)
	}
	return c, tr
}

func asError(t *testing.T, err error) *Error {
	t.Helper()
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("got error %v, want an *Error", err)
	}
	return apiErr
}

func TestNew(t *testing.T) {
	t.Run("reads the key and base URL from the environment", func(t *testing.T) {
		_, tr := newTestClient(t, []http.RoundTripper{reply(200, `{}`)})
		t.Setenv("SPARKLE_API_KEY", "spk_test_from_env")
		t.Setenv("SPARKLE_BASE_URL", "http://localhost:8080/public/v1/")
		c, err := New(WithHTTPClient(&http.Client{Transport: tr}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Me.Get(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := tr.sent[0].URL.String(); got != "http://localhost:8080/public/v1/me" {
			t.Errorf("sent to %s", got)
		}
		if got := tr.sent[0].Header.Get("X-API-Key"); got != "spk_test_from_env" {
			t.Errorf("sent key %q", got)
		}
	})

	t.Run("requires a key", func(t *testing.T) {
		t.Setenv("SPARKLE_API_KEY", "")
		if _, err := New(); err == nil || !strings.Contains(err.Error(), "SPARKLE_API_KEY") {
			t.Errorf("got error %v", err)
		}
	})

	t.Run("requires an absolute base URL", func(t *testing.T) {
		if _, err := New(WithAPIKey("k"), WithBaseURL("api.sparkle.ai/public/v1")); err == nil {
			t.Error("got no error")
		}
	})
}

func TestOrganizationID(t *testing.T) {
	tests := []struct {
		name string
		opts []ClientOption
		want []string
	}{
		{"none by default", nil, nil},
		{"empty", []ClientOption{WithOrganizationID("")}, nil},
		{"set", []ClientOption{WithOrganizationID("org_1")}, []string{"org_1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, tr := newTestClient(t, []http.RoundTripper{reply(200, `{}`), sse(true, ping(1))}, tt.opts...)
			if _, err := c.Me.Get(t.Context()); err != nil {
				t.Fatal(err)
			}
			if _, err := collect(t.Context(), c, nil, 1); err != nil {
				t.Fatal(err)
			}
			for i, r := range tr.sent {
				if got := r.Header.Values("X-Organization-ID"); !slices.Equal(got, tt.want) {
					t.Errorf("%s sent %q, want %q", tr.requests()[i], got, tt.want)
				}
			}
		})
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	c, tr := newTestClient(t, []http.RoundTripper{reply(302, "", "Location", "https://elsewhere.example/")})

	_, err := c.Me.Get(t.Context())

	if e := asError(t, err); e.Status != 302 || len(tr.sent) != 1 {
		t.Errorf("got %v after %d requests", e, len(tr.sent))
	}
}

func TestEmptyIDIsNotSent(t *testing.T) {
	c, tr := newTestClient(t, nil)

	if err := c.Conversations.Delete(t.Context(), ""); err == nil {
		t.Error("Delete: got no error")
	}
	for _, err := range c.Conversations.Stream(t.Context(), "", nil) {
		if err == nil {
			t.Error("Stream: got no error")
		}
	}
	if len(tr.sent) != 0 {
		t.Errorf("sent %v", tr.requests())
	}
}

func TestParamsTellAbsentFromZero(t *testing.T) {
	tests := []struct {
		name   string
		params any
		want   string
	}{
		{"nothing to create with", CreateConversationParams{}, `{}`},
		{"a start time", CreateConversationParams{StartedAt: time.Unix(0, 0).UTC()}, `{"started_at":"1970-01-01T00:00:00Z"}`},
		{
			"required zeros", TurnInput{},
			`{"id":"","final":false,"speaker":"","channel":"","start":0,"end":0,"text":""}`,
		},
		{"no connection field", UpdateConnectionParams{}, `{}`},
		{
			"emptied connection fields",
			UpdateConnectionParams{Credentials: &ConnectionCredentials{}, MomentTypes: []string{}},
			`{"credentials":{},"moment_types":[]}`,
		},
		{"no webhook field", UpdateWebhookParams{}, `{}`},
		{
			"emptied webhook fields, and a null of the caller's own",
			UpdateWebhookParams{
				IsActive: Ptr(false), Events: []EventType{}, MomentKinds: []string{}, Metadata: map[string]any{"owner": nil},
			},
			`{"events":[],"moment_kinds":[],"is_active":false,"metadata":{"owner":null}}`,
		},
		{"no destination field, headers left as they are", UpdateDestinationParams{}, `{}`},
		{
			"emptied destination fields, headers removed",
			UpdateDestinationParams{
				Name: Ptr(""), MinConfidence: Ptr(0.0), IncludeImports: Ptr(false), Headers: map[string]string{}, Body: Ptr(""),
			},
			`{"name":"","min_confidence":0,"include_imports":false,"headers":{},"body":""}`,
		},
		{"no custom moment field", UpdateCustomMomentParams{}, `{}`},
		{
			"emptied custom moment fields",
			UpdateCustomMomentParams{NotWhen: Ptr(""), Examples: &MomentExamples{Fire: []string{}}, MinConfidence: Ptr(0.0)},
			`{"not_when":"","examples":{"fire":[]},"min_confidence":0}`,
		},
		{"no expected turns", EvaluateCustomMomentParams{Expected: []string{}}, `{"expected":[]}`},
		{"an unscored evaluation", EvaluateCustomMomentParams{}, `{}`},
		{"the default overlap", RotateWebhookSecretParams{}, `{}`},
		{"no overlap", RotateWebhookSecretParams{ExpiresIn: Ptr(0)}, `{"expires_in":0}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, tr := newTestClient(t, []http.RoundTripper{reply(204, "")})
			if err := c.do(t.Context(), http.MethodPut, "/x", nil, tt.params, nil, nil); err != nil {
				t.Fatal(err)
			}
			if got := tr.sent[0].body; got != tt.want {
				t.Errorf("sent %s, want %s", got, tt.want)
			}
		})
	}
}
