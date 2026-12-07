package sparkle

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Codes of the errors the SDK makes itself. Every other [Error.Code] comes from the API, or is
// http.<status> when the response wasn't the API's, such as a proxy's error page.
const (
	// CodeNetworkError is a request that got no response.
	CodeNetworkError = "network.error"
	// CodeTimeout is an attempt that took longer than its timeout.
	CodeTimeout = "network.timeout"
	// CodeInvalidJSON is a success whose body isn't the JSON the SDK expects, such as a proxy's page.
	CodeInvalidJSON = "response.invalid_json"
)

// Error is a failed API call: the API's RFC 9457 problem, or one made for a request that got no
// response. Get it with [errors.As].
type Error struct {
	// Type is the URI of the error type.
	Type  string
	Title string
	// Status is the HTTP status; 0 when no response arrived.
	Status int
	// Detail says what went wrong this time.
	Detail string
	// Code is machine-readable, such as not_found.conversation.
	Code string
	// RequestID identifies the request to support; empty when no response arrived.
	RequestID string
	// RetryAfter is how long the API asked to wait before a retry; 0 when it didn't.
	RetryAfter time.Duration
	// Errors holds the problem with each field of a validation error.
	Errors []FieldError
	// Body is the response as it arrived, with the problem's other fields.
	Body []byte

	hasRetryAfter bool
	cause         error
}

// FieldError is the problem with one field of a request.
type FieldError struct {
	// Field is the field's path, such as settings.timezone.
	Field         string         `json:"field"`
	Message       string         `json:"message"`
	Code          string         `json:"code"`
	Help          string         `json:"help,omitzero"`
	MessageParams map[string]any `json:"message_params,omitzero"`
	Resource      string         `json:"resource,omitzero"`
	Suggestion    string         `json:"suggestion,omitzero"`
	// Value is the value that was sent.
	Value any `json:"value,omitzero"`
}

func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString("sparkle: ")
	if e.Status != 0 {
		fmt.Fprintf(&b, "%d ", e.Status)
	}
	fmt.Fprintf(&b, "%s: %s", e.Code, cmp.Or(e.Detail, e.Title))
	if e.RequestID != "" {
		fmt.Fprintf(&b, " (request %s)", e.RequestID)
	}
	if e.cause != nil {
		fmt.Fprintf(&b, ": %v", e.cause)
	}
	return b.String()
}

// Unwrap returns what stopped a request that got no response, or the decoding error of an invalid
// one; nil for the API's own errors.
func (e *Error) Unwrap() error { return e.cause }

// Retryable reports whether sending the same request again can succeed: no response at all, a 408, a
// 429, a 5xx other than audio.not_configured (the deployment transcribes no audio, which a retry
// won't change), or a 409 because the first request with this Idempotency-Key is still running.
func (e *Error) Retryable() bool {
	switch e.Status {
	case 0, http.StatusRequestTimeout, http.StatusTooManyRequests:
		return true
	case http.StatusConflict:
		return e.Code == "conflict.idempotency_key"
	default:
		return e.Status >= 500 && e.Code != "audio.not_configured"
	}
}

func invalidJSON(status int, requestID string, cause error) *Error {
	return &Error{
		Type:      "about:blank",
		Title:     "Invalid response",
		Status:    status,
		Detail:    "The response isn't the JSON the SDK expects.",
		Code:      CodeInvalidJSON,
		RequestID: requestID,
		cause:     cause,
	}
}

func responseError(resp *http.Response, body []byte) *Error {
	var problem struct {
		Type       string       `json:"type"`
		Title      string       `json:"title"`
		Detail     string       `json:"detail"`
		Code       string       `json:"code"`
		RequestID  string       `json:"request_id"`
		RetryAfter *float64     `json:"retry_after"`
		Errors     []FieldError `json:"errors"`
	}
	// Anything that isn't a problem document, such as a proxy's HTML page, leaves the status to speak
	// for it.
	_ = json.Unmarshal(body, &problem)

	e := &Error{
		Type:      cmp.Or(problem.Type, "about:blank"),
		Title:     cmp.Or(problem.Title, http.StatusText(resp.StatusCode), resp.Status),
		Status:    resp.StatusCode,
		Detail:    cmp.Or(problem.Detail, strings.TrimSpace(strings.ToValidUTF8(string(body[:min(len(body), 200)]), ""))),
		Code:      cmp.Or(problem.Code, fmt.Sprintf("http.%d", resp.StatusCode)),
		RequestID: cmp.Or(problem.RequestID, resp.Header.Get("X-Request-ID")),
		Errors:    problem.Errors,
		Body:      body,
	}
	e.RetryAfter, e.hasRetryAfter = parseRetryAfter(resp.Header.Get("Retry-After"))
	if !e.hasRetryAfter && problem.RetryAfter != nil {
		e.RetryAfter, e.hasRetryAfter = seconds(*problem.RetryAfter), true
	}
	return e
}

// parseRetryAfter reads either form the header takes: seconds or an HTTP date.
func parseRetryAfter(header string) (time.Duration, bool) {
	header = strings.TrimSpace(header)
	if s, err := strconv.ParseUint(header, 10, 64); err == nil {
		return seconds(float64(s)), true
	}
	if at, err := http.ParseTime(header); err == nil {
		return max(0, time.Until(at)), true
	}
	return 0, false
}

// seconds converts without overflowing into a negative wait.
func seconds(s float64) time.Duration {
	if s >= math.MaxInt64/float64(time.Second) {
		return math.MaxInt64
	}
	return time.Duration(max(0, s) * float64(time.Second))
}
