package sparkle

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ErrInvalidSignature is a webhook delivery whose Sparkle-Signature is missing, malformed, wrong or
// too old. Match it with [errors.Is].
var ErrInvalidSignature = errors.New("sparkle: invalid webhook signature")

const maxWebhookBytes = 4 << 20

type verifyOptions struct {
	tolerance time.Duration
}

// VerifyOption configures how a webhook delivery is verified.
type VerifyOption func(*verifyOptions)

// WithTolerance sets how far the signature's timestamp may be from this clock; 5 minutes by default.
func WithTolerance(d time.Duration) VerifyOption {
	return func(o *verifyOptions) { o.tolerance = d }
}

// VerifyWebhook reads a delivery's body, up to 4 MB, checks its signature with the webhook's signing
// secret, and returns its event. Call it before anything else reads the body, and answer 400 when it
// fails.
//
// An event can arrive more than once, retried or replayed: drop an [Event.ID] you already handled.
func VerifyWebhook(r *http.Request, secret string, opts ...VerifyOption) (*Event, error) {
	payload, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, maxWebhookBytes))
	if err != nil {
		return nil, fmt.Errorf("sparkle: read webhook: %w", err)
	}
	signature := strings.Join(r.Header.Values("Sparkle-Signature"), ",")
	return VerifyWebhookPayload(payload, signature, secret, opts...)
}

// VerifyWebhookPayload is [VerifyWebhook] for a body already read, such as a serverless function's or
// a queue's. The payload must be the body exactly as it arrived: re-encoded JSON won't match. The
// signature is the Sparkle-Signature header.
func VerifyWebhookPayload(payload []byte, signature, secret string, opts ...VerifyOption) (*Event, error) {
	o := verifyOptions{tolerance: 5 * time.Minute}
	for _, opt := range opts {
		opt(&o)
	}
	// Anyone can sign with an empty key, so an unset variable must not verify.
	if secret == "" {
		return nil, errors.New("sparkle: empty webhook secret")
	}

	var timestamp string
	var signatures [][]byte
	for part := range strings.SplitSeq(signature, ",") {
		key, value, _ := strings.Cut(part, "=")
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "t":
			timestamp = value
		case "v1":
			if sig, err := hex.DecodeString(value); err == nil {
				signatures = append(signatures, sig)
			}
		}
	}
	signedAt, err := strconv.ParseUint(timestamp, 10, 63)
	if err != nil {
		return nil, fmt.Errorf("%w: no valid timestamp", ErrInvalidSignature)
	}
	if time.Since(time.Unix(int64(signedAt), 0)).Abs() > o.tolerance {
		return nil, fmt.Errorf("%w: timestamp outside the %s tolerance", ErrInvalidSignature, o.tolerance)
	}

	expected := webhookMAC(payload, secret, timestamp)
	// A delivery carries one v1 per secret while a rotation's overlap lasts.
	matches := false
	for _, sig := range signatures {
		matches = matches || hmac.Equal(sig, expected)
	}
	if !matches {
		return nil, fmt.Errorf("%w: no v1 signature matches the payload", ErrInvalidSignature)
	}

	event := &Event{}
	if err := json.Unmarshal(payload, event); err != nil {
		return nil, fmt.Errorf("sparkle: decode webhook: %w", err)
	}
	return event, nil
}

// SignWebhook returns the Sparkle-Signature header of a payload signed at t, as Sparkle signs its
// deliveries. Use it to test a webhook handler, or to pass events on to one that verifies them.
func SignWebhook(payload []byte, secret string, t time.Time) string {
	timestamp := strconv.FormatInt(t.Unix(), 10)
	return "t=" + timestamp + ",v1=" + hex.EncodeToString(webhookMAC(payload, secret, timestamp))
}

func webhookMAC(payload []byte, secret, timestamp string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(payload)
	return mac.Sum(nil)
}
