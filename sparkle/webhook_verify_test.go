package sparkle

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	webhookSecret = "whsec_test_secret"
	webhookBody   = `{"id":"evt_1","object":"event","type":"webhook.ping","livemode":false,"created_at":"2026-12-03T15:04:05Z","data":{}}`
)

func sign(payload string, t int64, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = fmt.Fprintf(mac, "%d.%s", t, payload)
	return hex.EncodeToString(mac.Sum(nil))
}

func TestVerifyWebhookPayload(t *testing.T) {
	now := time.Now().Unix()
	valid := fmt.Sprintf("t=%d,v1=%s", now, sign(webhookBody, now, webhookSecret))
	old := fmt.Sprintf("t=%d,v1=%s", now-310, sign(webhookBody, now-310, webhookSecret))
	ahead := fmt.Sprintf("t=%d,v1=%s", now+310, sign(webhookBody, now+310, webhookSecret))
	rotating := fmt.Sprintf("t=%d, v1=%s, v1=nothex, v1=%s", now, sign(webhookBody, now, "other"), sign(webhookBody, now, webhookSecret))

	tests := []struct {
		name      string
		payload   string
		signature string
		opts      []VerifyOption
		valid     bool
	}{
		{"valid", webhookBody, valid, nil, true},
		{"any v1 of several", webhookBody, rotating, nil, true},
		{"tampered", strings.Replace(webhookBody, "evt_1", "evt_2", 1), valid, nil, false},
		{"too old", webhookBody, old, nil, false},
		{"too far ahead", webhookBody, ahead, nil, false},
		{"old within a custom tolerance", webhookBody, old, []VerifyOption{WithTolerance(10 * time.Minute)}, true},
		{"no header", webhookBody, "", nil, false},
		{"no timestamp", webhookBody, "v1=abcd", nil, false},
		{"no signature", webhookBody, fmt.Sprintf("t=%d", now), nil, false},
		{"not a timestamp", webhookBody, "t=soon,v1=" + sign(webhookBody, now, webhookSecret), nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event, err := VerifyWebhookPayload([]byte(tt.payload), tt.signature, webhookSecret, tt.opts...)
			if !tt.valid {
				if !errors.Is(err, ErrInvalidSignature) || event != nil {
					t.Errorf("got %v, %v", event, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if event.ID != "evt_1" || event.Type != EventWebhookPing || string(event.Raw) != webhookBody {
				t.Errorf("got %+v", event)
			}
		})
	}

	t.Run("refuses an empty secret", func(t *testing.T) {
		forged := fmt.Sprintf("t=%d,v1=%s", now, sign(webhookBody, now, ""))
		if _, err := VerifyWebhookPayload([]byte(webhookBody), forged, ""); err == nil {
			t.Error("got no error")
		}
	})
}

// The header the API sends for this body while whsec_new replaces whsec_old. The API's own signer and
// the TypeScript SDK pin the same value.
func TestVerifyWebhookPayloadDuringARotation(t *testing.T) {
	const signature = "t=1764763200," +
		"v1=db7c62a9ca4b2490f760d3833fe8ac2fee7b9cf5963b0aed82427f3ca535ee1e," +
		"v1=192556f48f608757635d34653f5b63dd953e410ef962ea09e3a239a2f9144c6b"
	payload := []byte(`{"type":"webhook.ping"}`)
	anyTime := WithTolerance(math.MaxInt64)

	for _, secret := range []string{"whsec_new", "whsec_old"} {
		if _, err := VerifyWebhookPayload(payload, signature, secret, anyTime); err != nil {
			t.Errorf("%s: %v", secret, err)
		}
	}
	newOnly, _, _ := strings.Cut(signature, ",v1=1925")
	if got := SignWebhook(payload, "whsec_new", time.Unix(1764763200, 0)); got != newOnly {
		t.Errorf("SignWebhook returned %s, want %s", got, newOnly)
	}
	if _, err := VerifyWebhookPayload(payload, signature, "whsec_other", anyTime); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("another secret: got %v", err)
	}
}

func TestVerifyWebhook(t *testing.T) {
	now := time.Now().Unix()
	request := func(body string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/hooks/sparkle", strings.NewReader(body))
		r.Header.Set("Sparkle-Signature", fmt.Sprintf("t=%d,v1=%s", now, sign(body, now, webhookSecret)))
		return r
	}

	event, err := VerifyWebhook(request(webhookBody), webhookSecret)
	if err != nil || event.ID != "evt_1" {
		t.Errorf("got %v, %v", event, err)
	}

	var tooLarge *http.MaxBytesError
	if _, err := VerifyWebhook(request(strings.Repeat(" ", maxWebhookBytes+1)), webhookSecret); !errors.As(err, &tooLarge) {
		t.Errorf("a body over the limit: got %v", err)
	}
}
