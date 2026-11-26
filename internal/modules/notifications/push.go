package notifications

import (
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	webpush "github.com/SherClockHolmes/webpush-go"

	"trackcore/internal/core/config"
	"trackcore/internal/core/egress"
)

// WebPush delivers notifications with the Web Push protocol (RFC 8030/8291)
// and VAPID (RFC 8292) through the egress policy.
type WebPush struct {
	cfg    config.WebPushConfig
	pol    egress.Policy
	client *http.Client
}

// NewWebPush creates the push channel.
func NewWebPush(cfg config.WebPushConfig, pol egress.Policy) *WebPush {
	return &WebPush{cfg: cfg, pol: pol, client: pol.Client()}
}

// Configured reports whether VAPID keys are set.
func (w *WebPush) Configured() bool {
	return w.cfg.VAPIDPublicKey != "" && w.cfg.VAPIDPrivateKey.Get() != ""
}

// PublicKey is handed to browsers for PushManager.subscribe.
func (w *WebPush) PublicKey() string { return w.cfg.VAPIDPublicKey }

func decodeKey(s string) ([]byte, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "=")
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(s)
}

// ValidateSubscription checks endpoint (https, egress policy) and keys
// (P-256 uncompressed public key, 16-byte auth secret).
func (w *WebPush) ValidateSubscription(endpoint, p256dh, auth string) error {
	if len(endpoint) > 2048 {
		return errors.New("endpoint too long")
	}
	u, err := w.pol.ValidateURL(endpoint)
	if err != nil {
		return errors.New("endpoint not allowed")
	}
	if u.Scheme != "https" && !w.pol.AllowPrivate {
		return errors.New("endpoint must use https")
	}
	pk, err := decodeKey(p256dh)
	if err != nil || len(pk) != 65 || pk[0] != 4 {
		return errors.New("keys.p256dh must be an uncompressed P-256 public key")
	}
	if _, err := ecdh.P256().NewPublicKey(pk); err != nil {
		return errors.New("keys.p256dh is not a valid P-256 point")
	}
	a, err := decodeKey(auth)
	if err != nil || len(a) != 16 {
		return errors.New("keys.auth must be 16 bytes")
	}
	return nil
}

// pushMessage is the JSON payload delivered to the service worker.
type pushMessage struct {
	Title    string `json:"title"`
	Body     string `json:"body"`
	Type     string `json:"type"`
	EventID  string `json:"eventId,omitempty"`
	DeviceID string `json:"deviceId,omitempty"`
	URL      string `json:"url,omitempty"`
}

// errGone marks an expired subscription (404/410): it must be deleted.
var errGone = errors.New("push subscription expired")

// Send encrypts and posts one message.
func (w *WebPush) Send(ctx context.Context, sub PushSubscription, msg pushMessage, priority bool) (int, error) {
	if !w.Configured() {
		return 0, &sendError{Err: errors.New("web push is not configured"), Permanent: true}
	}
	if err := w.ValidateSubscription(sub.Endpoint, sub.P256dh, sub.Auth); err != nil {
		return 0, &sendError{Err: err, Permanent: true}
	}
	if len(msg.Body) > 1000 {
		msg.Body = msg.Body[:1000]
	}
	b, _ := json.Marshal(msg)
	urg := webpush.UrgencyNormal
	if priority {
		urg = webpush.UrgencyHigh
	}
	subject := w.cfg.Subject
	if subject == "" {
		subject = "mailto:admin@localhost"
	}
	resp, err := webpush.SendNotificationWithContext(ctx, b, &webpush.Subscription{Endpoint: sub.Endpoint,
		Keys: webpush.Keys{P256dh: sub.P256dh, Auth: sub.Auth}}, &webpush.Options{HTTPClient: w.client, Subscriber: subject,
		VAPIDPublicKey: w.cfg.VAPIDPublicKey, VAPIDPrivateKey: w.cfg.VAPIDPrivateKey.Get(), TTL: 3600, Urgency: urg})
	if err != nil {
		e := redact(err)
		var se *sendError
		if errors.As(e, &se) {
			return 0, se
		}
		return 0, &sendError{Err: e}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return resp.StatusCode, &sendError{Err: errGone, Status: resp.StatusCode, Permanent: true}
	case resp.StatusCode/100 != 2:
		return resp.StatusCode, &sendError{Err: errors.New("push service rejected the message"), Status: resp.StatusCode,
			Permanent: permanentStatus(resp.StatusCode)}
	}
	return resp.StatusCode, nil
}
