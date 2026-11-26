package notifications

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/egress"
)

// sendError classifies a delivery failure.
type sendError struct {
	Err       error
	Status    int
	Permanent bool
}

func (e *sendError) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("HTTP %d: %v", e.Status, e.Err)
	}
	return e.Err.Error()
}
func (e *sendError) Unwrap() error { return e.Err }

// permanentStatus: client errors are not retried except timeout/rate limit.
func permanentStatus(code int) bool {
	return code >= 400 && code < 500 && code != http.StatusRequestTimeout && code != http.StatusTooManyRequests
}

// redact strips URLs (which may embed tokens) from transport errors.
func redact(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		if errors.Is(ue.Err, egress.ErrBlocked) {
			return &sendError{Err: errors.New("destination blocked by egress policy"), Permanent: true}
		}
		return errors.New(ue.Op + ": " + ue.Err.Error())
	}
	if errors.Is(err, egress.ErrBlocked) {
		return &sendError{Err: err, Permanent: true}
	}
	return err
}

// httpPost performs an outbound request through the egress policy and
// classifies the response.
func httpPost(ctx context.Context, pol egress.Policy, client *http.Client, method, rawURL string, hdr http.Header, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bytes.NewReader(body))
	if err != nil {
		return 0, nil, &sendError{Err: errors.New("invalid request URL"), Permanent: true}
	}
	if body == nil {
		req.Body = http.NoBody
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "TrackCore-Notifications/1.0")
	}
	resp, err := pol.Do(client, req)
	if err != nil {
		e := redact(err)
		var se *sendError
		if errors.As(e, &se) {
			return 0, nil, se
		}
		return 0, nil, &sendError{Err: e}
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		msg := strings.TrimSpace(string(b))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return resp.StatusCode, b, &sendError{Err: fmt.Errorf("unexpected response %q", msg), Status: resp.StatusCode,
			Permanent: permanentStatus(resp.StatusCode)}
	}
	return resp.StatusCode, b, nil
}

// ------------------------------------------------------------ Telegram

// Telegram sends Bot API messages (port of NotificatorTelegram).
type Telegram struct {
	cfg    config.TelegramConfig
	pol    egress.Policy
	client *http.Client
	// proxy (optional) returns notificator.telegram.proxy.url.
	proxy   func(context.Context) string
	proxies *proxyClients
}

// NewTelegram creates the Telegram channel.
func NewTelegram(cfg config.TelegramConfig, pol egress.Policy) *Telegram {
	if cfg.APIURL == "" {
		cfg.APIURL = "https://api.telegram.org"
	}
	cfg.APIURL = strings.TrimRight(cfg.APIURL, "/")
	return &Telegram{cfg: cfg, pol: pol, client: pol.Client(), proxies: &proxyClients{pol: pol}}
}

// Configured reports whether a bot token is set.
func (t *Telegram) Configured() bool { return t.cfg.Token.Get() != "" }

// ChatID resolves the chat: user attribute telegramChatId, else the
// configured default chat (upstream behaviour).
func (t *Telegram) ChatID(u contracts.UserInfo) string {
	if s := attrString(u.Attributes, "telegramChatId"); s != "" {
		return s
	}
	return strings.TrimSpace(t.cfg.ChatID)
}

// SendLocation resolves the per-user override (attribute
// telegramSendLocation) of notifications.telegram.sendLocation.
func (t *Telegram) SendLocation(u contracts.UserInfo) bool {
	if b, ok := u.Attributes["telegramSendLocation"].(bool); ok {
		return b
	}
	return t.cfg.SendLocation
}

func attrString(m map[string]any, k string) string {
	switch v := m[k].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatInt(int64(v), 10)
	}
	return ""
}

func (t *Telegram) call(ctx context.Context, method string, body any) (int, error) {
	b, _ := json.Marshal(body)
	u := t.cfg.APIURL + "/bot" + t.cfg.Token.Get() + "/" + method
	client := t.client
	if t.proxy != nil {
		if pu := t.proxy(ctx); pu != "" {
			c, err := t.proxies.get(pu)
			if err != nil {
				return 0, err
			}
			client = c
		}
	}
	status, resp, err := httpPost(ctx, t.pol, client, http.MethodPost, u, http.Header{"Content-Type": {"application/json"}}, b)
	if err != nil {
		return status, err
	}
	var r struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	if json.Unmarshal(resp, &r) != nil || !r.OK {
		return status, &sendError{Err: fmt.Errorf("telegram rejected the request: %s", r.Description), Status: status, Permanent: true}
	}
	return status, nil
}

// Send posts the message and, when requested, the position.
func (t *Telegram) Send(ctx context.Context, chatID, text string, p payload) (int, error) {
	if !t.Configured() {
		return 0, &sendError{Err: errors.New("telegram is not configured"), Permanent: true}
	}
	if chatID == "" {
		return 0, &sendError{Err: errors.New("no telegram chat id"), Permanent: true}
	}
	if len(text) > 4096 {
		text = text[:4096]
	}
	status, err := t.call(ctx, "sendMessage", map[string]any{"chat_id": chatID, "text": text})
	if err != nil || !p.SendLocation || !p.HasPosition {
		return status, err
	}
	loc := map[string]any{"chat_id": chatID, "latitude": p.Latitude, "longitude": p.Longitude}
	if p.Accuracy > 0 {
		loc["horizontal_accuracy"] = math.Min(p.Accuracy, 1500)
	}
	if h := int(math.Ceil(p.Course)); h >= 1 && h <= 360 {
		loc["heading"] = h
	}
	return t.call(ctx, "sendLocation", loc)
}

// ------------------------------------------------------------ SMS

var phoneRe = regexp.MustCompile(`^\+?[0-9]{3,20}$`)

// NormalizePhone strips formatting characters and validates the number.
func NormalizePhone(p string) (string, bool) {
	p = strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-', '(', ')', '.':
			return -1
		}
		return r
	}, strings.TrimSpace(p))
	return p, phoneRe.MatchString(p)
}

// HTTPSMS implements contracts.SMSSender for a generic HTTP SMS gateway
// (port of org.traccar.sms.HttpSmsClient): the template's {phone} and
// {message} placeholders are escaped for the payload type, which is
// derived from the template (XML '<', JSON '{'/'[', otherwise form).
type HTTPSMS struct {
	cfg    config.SMSConfig
	pol    egress.Policy
	client *http.Client
}

var _ contracts.SMSSender = (*HTTPSMS)(nil)

// NewHTTPSMS creates the SMS channel.
func NewHTTPSMS(cfg config.SMSConfig, pol egress.Policy) *HTTPSMS {
	if cfg.Method == "" {
		cfg.Method = http.MethodPost
	}
	cfg.Method = strings.ToUpper(cfg.Method)
	cfg.Template = strings.TrimSpace(cfg.Template)
	if cfg.Template == "" {
		if strings.Contains(cfg.ContentType, "form") {
			cfg.Template = "to={phone}&message={message}"
		} else {
			cfg.Template = `{"to":"{phone}","message":"{message}"}`
		}
	}
	return &HTTPSMS{cfg: cfg, pol: pol, client: pol.Client()}
}

// Configured reports whether a gateway URL is set.
func (s *HTTPSMS) Configured() bool { return s.cfg.URL != "" }

func (s *HTTPSMS) mediaType() string {
	switch s.cfg.Template[0] {
	case '<':
		return "application/xml"
	case '{', '[':
		return "application/json"
	}
	return "application/x-www-form-urlencoded"
}

func (s *HTTPSMS) escape(v string) string {
	switch s.mediaType() {
	case "application/x-www-form-urlencoded":
		return url.QueryEscape(v)
	case "application/json":
		b, _ := json.Marshal(v)
		return string(b[1 : len(b)-1])
	default:
		var buf bytes.Buffer
		_ = xmlEscape(&buf, v)
		return buf.String()
	}
}

func xmlEscape(w *bytes.Buffer, s string) error {
	for _, r := range s {
		switch r {
		case '<':
			w.WriteString("&lt;")
		case '>':
			w.WriteString("&gt;")
		case '&':
			w.WriteString("&amp;")
		case '"':
			w.WriteString("&quot;")
		case '\'':
			w.WriteString("&apos;")
		default:
			w.WriteRune(r)
		}
	}
	return nil
}

// SendSMS implements contracts.SMSSender.
func (s *HTTPSMS) SendSMS(ctx context.Context, phone, text string) error {
	_, err := s.send(ctx, phone, text)
	return err
}

func (s *HTTPSMS) send(ctx context.Context, phone, text string) (int, error) {
	if !s.Configured() {
		return 0, &sendError{Err: errors.New("SMS gateway is not configured"), Permanent: true}
	}
	p, ok := NormalizePhone(phone)
	if !ok {
		return 0, &sendError{Err: errors.New("invalid phone number"), Permanent: true}
	}
	if len(text) > 1600 {
		text = text[:1600]
	}
	u := strings.NewReplacer("{phone}", url.QueryEscape(p), "{message}", url.QueryEscape(text)).Replace(s.cfg.URL)
	hdr := http.Header{}
	if a := s.cfg.Authorization.Get(); a != "" {
		hdr.Set("Authorization", a)
	}
	var body []byte
	if s.cfg.Method != http.MethodGet {
		body = []byte(strings.NewReplacer("{phone}", s.escape(p), "{message}", s.escape(text)).Replace(s.cfg.Template))
		hdr.Set("Content-Type", s.mediaType()+"; charset=utf-8")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	status, _, err := httpPost(ctx, s.pol, s.client, s.cfg.Method, u, hdr, body)
	return status, err
}

// ------------------------------------------------------------ webhook

// SignatureHeader carries the webhook HMAC signature.
const SignatureHeader = "X-TrackCore-Signature"

// Sign returns the signature header value "t=<unix>,v1=<hex>" where v1 is
// HMAC-SHA256(secret, "<unix>.<body>").
func Sign(secret []byte, t time.Time, body []byte) string {
	ts := strconv.FormatInt(t.Unix(), 10)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(ts))
	mac.Write([]byte("."))
	mac.Write(body)
	return "t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

// Errors returned by VerifySignature.
var (
	ErrSignatureFormat  = errors.New("webhook: malformed signature header")
	ErrSignatureExpired = errors.New("webhook: signature timestamp outside the replay window")
	ErrSignatureInvalid = errors.New("webhook: signature mismatch")
)

// VerifySignature checks a received webhook (for receivers and tests):
// the timestamp must be within tolerance of now (replay window) and one of
// the v1 signatures must match in constant time.
func VerifySignature(secret []byte, header string, body []byte, now time.Time, tolerance time.Duration) error {
	var ts int64 = -1
	var sigs []string
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			return ErrSignatureFormat
		}
		switch k {
		case "t":
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				return ErrSignatureFormat
			}
			ts = n
		case "v1":
			sigs = append(sigs, v)
		}
	}
	if ts < 0 || len(sigs) == 0 {
		return ErrSignatureFormat
	}
	if d := now.Sub(time.Unix(ts, 0)); d > tolerance || d < -tolerance {
		return ErrSignatureExpired
	}
	want := Sign(secret, time.Unix(ts, 0), body)
	want = want[strings.Index(want, "v1=")+3:]
	for _, s := range sigs {
		if hmac.Equal([]byte(s), []byte(want)) {
			return nil
		}
	}
	return ErrSignatureInvalid
}

// Webhook posts signed JSON payloads to rule-configured URLs.
type Webhook struct {
	secret []byte
	pol    egress.Policy
	client *http.Client
	now    func() time.Time
}

// NewWebhook creates the webhook channel.
func NewWebhook(cfg config.WebhookConfig, pol egress.Policy, now func() time.Time) *Webhook {
	return &Webhook{secret: []byte(cfg.SigningSecret.Get()), pol: pol, client: pol.Client(), now: now}
}

// Configured reports whether a signing secret is set (unsigned webhooks
// are never sent).
func (w *Webhook) Configured() bool { return len(w.secret) > 0 }

// ValidateURL statically checks a webhook URL against the egress policy.
func (w *Webhook) ValidateURL(raw string) error {
	if len(raw) > 2048 {
		return errors.New("URL too long")
	}
	u, err := w.pol.ValidateURL(raw)
	if err != nil {
		return errors.New("URL not allowed: " + strings.TrimPrefix(err.Error(), "egress: "))
	}
	if u.User != nil {
		return errors.New("credentials in URL are not allowed")
	}
	return nil
}

// Send posts body to rawURL with the signature (fresh timestamp per attempt).
func (w *Webhook) Send(ctx context.Context, rawURL, deliveryID, eventType string, body []byte) (int, error) {
	return w.SendWithSecret(ctx, w.secret, rawURL, deliveryID, eventType, body)
}

// SendWithSecret signs with an explicit secret (per-rule attributes.webhookSecret).
func (w *Webhook) SendWithSecret(ctx context.Context, secret []byte, rawURL, deliveryID, eventType string, body []byte) (int, error) {
	if len(secret) == 0 {
		return 0, &sendError{Err: errors.New("webhook signing secret is not configured"), Permanent: true}
	}
	if err := w.ValidateURL(rawURL); err != nil {
		return 0, &sendError{Err: err, Permanent: true}
	}
	hdr := http.Header{"Content-Type": {"application/json"}, "User-Agent": {"TrackCore-Webhook/1.0"}}
	hdr.Set(SignatureHeader, Sign(secret, w.now(), body))
	hdr.Set("X-TrackCore-Delivery", deliveryID)
	hdr.Set("X-TrackCore-Event", eventType)
	status, _, err := httpPost(ctx, w.pol, w.client, http.MethodPost, rawURL, hdr, body)
	return status, err
}
