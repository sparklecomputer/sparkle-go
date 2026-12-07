package sparkle

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	mathrand "math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// A longer Retry-After fails the call instead of holding it for minutes.
const maxRetryAfter = time.Minute

type requestOptions struct {
	idempotencyKey string
	timeout        time.Duration
	noTimeoutRetry bool
}

// RequestOption configures one call.
type RequestOption func(*requestOptions)

// WithIdempotencyKey sets the Idempotency-Key of a call that writes, a random one by default. Every
// retry of the call sends the same key, so the API runs it once; your own key makes the call safe to
// repeat across restarts too. Calls that read or delete ignore it.
func WithIdempotencyKey(key string) RequestOption {
	return func(o *requestOptions) { o.idempotencyKey = key }
}

// WithRequestTimeout sets how long one attempt of this call may take, in place of the client's
// [WithTimeout].
func WithRequestTimeout(d time.Duration) RequestOption {
	return func(o *requestOptions) { o.timeout = d }
}

// endpoint joins the segments of an operation's path, escaping each.
func endpoint(segments ...string) string {
	var b strings.Builder
	for _, s := range segments {
		b.WriteByte('/')
		b.WriteString(url.PathEscape(s))
	}
	return b.String()
}

// url is the address of an endpoint. An empty ID would address the collection, or another operation,
// instead of failing.
func (c *Client) url(path string, query url.Values) (string, error) {
	if strings.Contains(path+"/", "//") {
		return "", fmt.Errorf("sparkle: empty ID in %s", path)
	}
	u := c.baseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	return u, nil
}

// do sends a request, retrying it as the client is configured to, and decodes the response into out,
// which is nil for an operation that answers without a body.
func (c *Client) do(
	ctx context.Context, method, path string, query url.Values, in, out any, opts []RequestOption,
) error {
	o := requestOptions{timeout: c.timeout}
	for _, opt := range opts {
		opt(&o)
	}
	u, err := c.url(path, query)
	if err != nil {
		return err
	}
	header := c.header("application/json")
	var payload []byte
	if in != nil {
		if payload, err = json.Marshal(in); err != nil {
			return fmt.Errorf("sparkle: encode request: %w", err)
		}
		header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet && method != http.MethodDelete {
		if o.idempotencyKey == "" {
			o.idempotencyKey = rand.Text()
		}
		header.Set("Idempotency-Key", o.idempotencyKey)
	}

	for retry := 0; ; retry++ {
		err := c.attempt(ctx, o.timeout, method, u, header, payload, out)
		var apiErr *Error
		if !errors.As(err, &apiErr) {
			return err
		}
		delay := retryDelay(apiErr, retry)
		if !apiErr.Retryable() || retry >= c.maxRetries || delay > maxRetryAfter ||
			o.noTimeoutRetry && apiErr.Code == CodeTimeout {
			return apiErr
		}
		if err := sleep(ctx, delay); err != nil {
			return err
		}
	}
}

func (c *Client) header(accept string) http.Header {
	header := http.Header{
		"X-Api-Key":  {c.apiKey},
		"Accept":     {accept},
		"User-Agent": {"sparkle-go"},
	}
	if c.organizationID != "" {
		header.Set("X-Organization-ID", c.organizationID)
	}
	return header
}

func (c *Client) attempt(
	ctx context.Context, timeout time.Duration, method, u string, header http.Header, payload []byte, out any,
) error {
	attemptCtx := ctx
	if timeout > 0 {
		var cancel context.CancelFunc
		attemptCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(attemptCtx, method, u, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("sparkle: %w", err)
	}
	req.Header = header.Clone()
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return transportError(ctx, attemptCtx.Err() != nil, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return transportError(ctx, attemptCtx.Err() != nil, err)
	}
	if !succeeded(resp) {
		return responseError(resp, body)
	}
	if out == nil {
		if len(body) == 0 {
			return nil
		}
		out = new(json.RawMessage)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return invalidJSON(resp.StatusCode, resp.Header.Get("X-Request-ID"), err)
	}
	return nil
}

func succeeded(resp *http.Response) bool {
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}

// transportError is what a request that got no whole response returns: the caller's context error
// when that is why, otherwise a retryable [*Error].
func transportError(ctx context.Context, timedOut bool, cause error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// A transport or http.Client of the caller's can have timeouts of its own.
	var netErr net.Error
	if timedOut || errors.As(cause, &netErr) && netErr.Timeout() {
		return &Error{Type: "about:blank", Title: "Timeout", Code: CodeTimeout, Detail: "The request timed out.", cause: cause}
	}
	return &Error{
		Type: "about:blank", Title: "Network error", Code: CodeNetworkError, Detail: "The request got no response.",
		cause: cause,
	}
}

// retryDelay is the Retry-After the API sent, otherwise exponential backoff with jitter, up to 8
// seconds.
func retryDelay(err *Error, retry int) time.Duration {
	if err != nil && err.hasRetryAfter {
		return err.RetryAfter
	}
	backoff := 8 * time.Second
	if retry < 4 {
		backoff = 500 * time.Millisecond << retry
	}
	return time.Duration(float64(backoff) * (0.75 + 0.25*mathrand.Float64()))
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return ctx.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}
