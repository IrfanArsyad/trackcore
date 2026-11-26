package notifications

// Upstream notificator ports configured through admin server settings
// (contracts.Settings) under the upstream key names. Provenance (Traccar
// v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562, Apache-2.0):
// notificators/NotificatorPushover, NotificatorFirebase, NotificatorTraccar,
// NotificatorWhatsapp, NotificatorTelegram (proxy) and sms/SnsSmsClient.

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/egress"
)

// Settings keys (mirroring upstream config keys; "url"/"endpoint" keys are
// TrackCore extensions for self-hosted relays and tests).
const (
	KeyNotificatorTypes   = "notificator.types"
	KeyPushoverUser       = "notificator.pushover.user"
	KeyPushoverToken      = "notificator.pushover.token" // secret
	KeyPushoverURL        = "notificator.pushover.url"
	KeyFirebaseAccount    = "notificator.firebase.serviceAccount" // secret (JSON)
	KeyFirebaseMode       = "notificator.firebase.mode"           // ""|data|direct
	KeyFirebaseURL        = "notificator.firebase.url"
	KeyTraccarKey         = "notificator.traccar.key" // secret
	KeyTraccarURL         = "notificator.traccar.url"
	KeyWhatsappToken      = "notificator.whatsapp.token" // secret
	KeyWhatsappPhoneID    = "notificator.whatsapp.phoneNumberId"
	KeyWhatsappTemplate   = "notificator.whatsapp.templateName"
	KeyWhatsappLanguage   = "notificator.whatsapp.templateLanguage"
	KeyWhatsappURL        = "notificator.whatsapp.url"
	KeyTelegramProxy      = "notificator.telegram.proxy.url" // secret (may embed credentials)
	KeySMSAWSAccess       = "sms.aws.access"
	KeySMSAWSSecret       = "sms.aws.secret" // secret
	KeySMSAWSRegion       = "sms.aws.region"
	KeySMSAWSEndpoint     = "sms.aws.endpoint"
	defaultPushoverURL    = "https://api.pushover.net/1/messages.json"
	defaultFirebaseURL    = "https://fcm.googleapis.com"
	defaultTraccarPushURL = "https://www.traccar.org/push/"
	defaultWhatsappURL    = "https://graph.facebook.com/v22.0"
	firebaseScope         = "https://www.googleapis.com/auth/firebase.messaging"
	defaultGoogleTokenURI = "https://oauth2.googleapis.com/token"
)

// SettingKeys documents every settings key with its secret flag (for the
// admin settings schema; secrets must be redacted on output).
var SettingKeys = map[string]bool{
	KeyNotificatorTypes: false, KeyPushoverUser: false, KeyPushoverToken: true, KeyPushoverURL: false,
	KeyFirebaseAccount: true, KeyFirebaseMode: false, KeyFirebaseURL: false, KeyTraccarKey: true, KeyTraccarURL: false,
	KeyWhatsappToken: true, KeyWhatsappPhoneID: false, KeyWhatsappTemplate: false, KeyWhatsappLanguage: false,
	KeyWhatsappURL: false, KeyTelegramProxy: true, KeySMSAWSAccess: false, KeySMSAWSSecret: true, KeySMSAWSRegion: false,
	KeySMSAWSEndpoint: false,
}

// settings reads string values from contracts.Settings (nil-safe).
type settings struct{ s contracts.Settings }

func (r settings) str(ctx context.Context, key string) string {
	if r.s == nil {
		return ""
	}
	var v any
	ok, err := r.s.Get(ctx, key, &v)
	if err != nil || !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		b, _ := json.Marshal(x) // e.g. a service account stored as an object
		return string(b)
	}
}

func (r settings) list(ctx context.Context, key string) []string {
	out, _ := stringList(r.str(ctx, key))
	return out
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return strings.TrimRight(v, "/")
}

// splitTokens parses upstream user attribute notificationTokens ("[, ]").
func splitTokens(v string) []string {
	var out []string
	for _, t := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' }) {
		if t = strings.TrimSpace(t); t != "" && len(t) <= 4096 {
			out = append(out, t)
		}
	}
	return out
}

// ------------------------------------------------------------ Pushover

// Pushover posts to the Pushover messages API (port of NotificatorPushover).
type Pushover struct {
	pol    egress.Policy
	client *http.Client
}

func (p *Pushover) send(ctx context.Context, apiURL, token, userKey, devices, title, message string) (int, error) {
	if token == "" || userKey == "" {
		return 0, &sendError{Err: errors.New("pushover is not configured"), Permanent: true}
	}
	body := map[string]string{"token": token, "user": userKey, "title": title, "message": message}
	if devices != "" {
		body["device"] = devices
	}
	b, _ := json.Marshal(body)
	status, _, err := httpPost(ctx, p.pol, p.client, http.MethodPost, apiURL, http.Header{"Content-Type": {"application/json"}}, b)
	return status, err
}

// normalizeDeviceNames mirrors upstream replaceAll(" *, *", ",").
func normalizeDeviceNames(s string) string {
	parts := strings.Split(s, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return strings.Join(parts, ",")
}

// ------------------------------------------------------------ Firebase (FCM HTTP v1)

type serviceAccount struct {
	Type         string `json:"type"`
	ProjectID    string `json:"project_id"`
	PrivateKeyID string `json:"private_key_id"`
	PrivateKey   string `json:"private_key"`
	ClientEmail  string `json:"client_email"`
	TokenURI     string `json:"token_uri"`
}

func parseServiceAccount(raw string) (*serviceAccount, *rsa.PrivateKey, error) {
	var sa serviceAccount
	if err := json.Unmarshal([]byte(raw), &sa); err != nil {
		return nil, nil, errors.New("firebase service account is not valid JSON")
	}
	if sa.ClientEmail == "" || sa.ProjectID == "" || sa.PrivateKey == "" {
		return nil, nil, errors.New("firebase service account lacks client_email, project_id or private_key")
	}
	if sa.TokenURI == "" {
		sa.TokenURI = defaultGoogleTokenURI
	}
	block, _ := pem.Decode([]byte(sa.PrivateKey))
	if block == nil {
		return nil, nil, errors.New("firebase private key is not PEM")
	}
	var key *rsa.PrivateKey
	if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		rk, ok := k.(*rsa.PrivateKey)
		if !ok {
			return nil, nil, errors.New("firebase private key is not RSA")
		}
		key = rk
	} else if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		key = k
	} else {
		return nil, nil, errors.New("firebase private key cannot be parsed")
	}
	return &sa, key, nil
}

func b64url(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// signJWT builds the RS256 OAuth 2.0 JWT bearer assertion (RFC 7523).
func signJWT(sa *serviceAccount, key *rsa.PrivateKey, now time.Time) (string, error) {
	hdr := map[string]string{"alg": "RS256", "typ": "JWT"}
	if sa.PrivateKeyID != "" {
		hdr["kid"] = sa.PrivateKeyID
	}
	hb, _ := json.Marshal(hdr)
	cb, _ := json.Marshal(map[string]any{"iss": sa.ClientEmail, "scope": firebaseScope, "aud": sa.TokenURI,
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix()})
	unsigned := b64url(hb) + "." + b64url(cb)
	h := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, h[:])
	if err != nil {
		return "", err
	}
	return unsigned + "." + b64url(sig), nil
}

type cachedToken struct {
	token string
	exp   time.Time
}

// Firebase sends FCM HTTP v1 messages (port of NotificatorFirebase; one
// request per registration token since v1 has no multicast).
type Firebase struct {
	pol    egress.Policy
	client *http.Client
	now    func() time.Time
	mu     sync.Mutex
	tokens map[string]cachedToken
}

func (f *Firebase) accessToken(ctx context.Context, sa *serviceAccount, key *rsa.PrivateKey) (string, error) {
	ck := sa.ClientEmail + "|" + sa.TokenURI + "|" + sa.PrivateKeyID
	now := f.now()
	f.mu.Lock()
	if t, ok := f.tokens[ck]; ok && now.Before(t.exp) {
		f.mu.Unlock()
		return t.token, nil
	}
	f.mu.Unlock()
	assertion, err := signJWT(sa, key, now)
	if err != nil {
		return "", &sendError{Err: err, Permanent: true}
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	_, resp, err := httpPost(ctx, f.pol, f.client, http.MethodPost, sa.TokenURI,
		http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}, []byte(form.Encode()))
	if err != nil {
		var se *sendError
		if errors.As(err, &se) {
			return "", &sendError{Err: fmt.Errorf("oauth token exchange: %w", se.Err), Status: se.Status, Permanent: se.Permanent}
		}
		return "", err
	}
	var tr struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if json.Unmarshal(resp, &tr) != nil || tr.AccessToken == "" {
		return "", &sendError{Err: errors.New("oauth token response without access_token")}
	}
	if tr.ExpiresIn <= 0 {
		tr.ExpiresIn = 3600
	}
	f.mu.Lock()
	if f.tokens == nil || len(f.tokens) > 100 {
		f.tokens = map[string]cachedToken{}
	}
	f.tokens[ck] = cachedToken{token: tr.AccessToken, exp: now.Add(time.Duration(tr.ExpiresIn)*time.Second - time.Minute)}
	f.mu.Unlock()
	return tr.AccessToken, nil
}

func (f *Firebase) invalidate() { f.mu.Lock(); f.tokens = nil; f.mu.Unlock() }

// fcmMessage builds the v1 message body following upstream modes:
// "" = notification + data, "data" = data only, "direct" = no event JSON.
func fcmMessage(token, mode string, p payload, eventID string) map[string]any {
	android := map[string]any{"notification": map[string]any{"sound": "default"}}
	apns := map[string]any{"payload": map[string]any{"aps": map[string]any{"sound": "default"}}}
	if p.Priority {
		android["priority"] = "HIGH"
		apns["headers"] = map[string]string{"apns-priority": "10"}
	}
	msg := map[string]any{"token": token, "android": android, "apns": apns}
	if mode != "data" {
		msg["notification"] = map[string]string{"title": p.Subject, "body": p.Digest}
	}
	data := map[string]string{}
	if eventID != "" {
		data["eventId"] = eventID
		if mode != "direct" {
			if p.EventJSON != "" {
				data["event"] = p.EventJSON
			}
			if p.PositionJSON != "" {
				data["position"] = p.PositionJSON
			}
		}
	}
	if len(data) > 0 {
		msg["data"] = data
	}
	return map[string]any{"message": msg}
}

func (f *Firebase) send(ctx context.Context, rawAccount, mode, baseURL, token string, p payload, eventID string) (int, error) {
	if rawAccount == "" {
		return 0, &sendError{Err: errors.New("firebase is not configured"), Permanent: true}
	}
	sa, key, err := parseServiceAccount(rawAccount)
	if err != nil {
		return 0, &sendError{Err: err, Permanent: true}
	}
	at, err := f.accessToken(ctx, sa, key)
	if err != nil {
		return 0, err
	}
	b, _ := json.Marshal(fcmMessage(token, mode, p, eventID))
	u := orDefault(baseURL, defaultFirebaseURL) + "/v1/projects/" + url.PathEscape(sa.ProjectID) + "/messages:send"
	status, _, err := httpPost(ctx, f.pol, f.client, http.MethodPost, u,
		http.Header{"Content-Type": {"application/json"}, "Authorization": {"Bearer " + at}}, b)
	if status == http.StatusUnauthorized {
		f.invalidate() // token revoked/expired early: refresh on retry
		return status, &sendError{Err: errors.New("FCM rejected the access token"), Status: status}
	}
	return status, err
}

// ------------------------------------------------------------ Traccar push relay

// TraccarPush posts to the upstream push relay (port of NotificatorTraccar).
type TraccarPush struct {
	pol    egress.Policy
	client *http.Client
}

func (t *TraccarPush) send(ctx context.Context, relayURL, key string, tokens []string, p payload) (int, error) {
	if key == "" {
		return 0, &sendError{Err: errors.New("traccar push is not configured"), Permanent: true}
	}
	if len(tokens) == 0 {
		return 0, &sendError{Err: errors.New("no notification tokens"), Permanent: true}
	}
	body := map[string]any{"type": "manager", "registration_ids": tokens, "priority": p.Priority,
		"notification": map[string]string{"title": p.Subject, "body": p.Digest, "sound": "default"}}
	b, _ := json.Marshal(body)
	status, resp, err := httpPost(ctx, t.pol, t.client, http.MethodPost, orDefault(relayURL, defaultTraccarPushURL),
		http.Header{"Content-Type": {"application/json"}, "Authorization": {"key=" + key}}, b)
	if err != nil {
		return status, err
	}
	var r struct {
		Responses []struct {
			Success bool `json:"success"`
			Error   struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		} `json:"responses"`
	}
	if json.Unmarshal(resp, &r) != nil || len(r.Responses) == 0 {
		return status, nil
	}
	failed, invalid := 0, 0
	var last string
	for _, x := range r.Responses {
		if !x.Success {
			failed++
			last = x.Error.Code
			if x.Error.Code == "messaging/invalid-argument" || x.Error.Code == "messaging/registration-token-not-registered" {
				invalid++
			}
		}
	}
	if failed == len(r.Responses) {
		return status, &sendError{Err: fmt.Errorf("all tokens failed (%s)", last), Status: status, Permanent: invalid == failed}
	}
	return status, nil
}

// ------------------------------------------------------------ WhatsApp Cloud API

// WhatsApp sends template messages (port of NotificatorWhatsapp).
type WhatsApp struct {
	pol    egress.Policy
	client *http.Client
}

func (w *WhatsApp) send(ctx context.Context, baseURL, token, phoneID, template, lang, to, digest string) (int, error) {
	if token == "" || phoneID == "" || template == "" {
		return 0, &sendError{Err: errors.New("missing WhatsApp configuration"), Permanent: true}
	}
	if len(digest) > 1024 {
		digest = digest[:1024]
	}
	body := map[string]any{"messaging_product": "whatsapp", "to": to, "type": "template",
		"template": map[string]any{"name": template, "language": map[string]string{"code": lang},
			"components": []any{map[string]any{"type": "body", "parameters": []any{map[string]string{"type": "text", "text": digest}}}}}}
	b, _ := json.Marshal(body)
	u := orDefault(baseURL, defaultWhatsappURL) + "/" + url.PathEscape(phoneID) + "/messages"
	status, _, err := httpPost(ctx, w.pol, w.client, http.MethodPost, u,
		http.Header{"Content-Type": {"application/json"}, "Authorization": {"Bearer " + token}}, b)
	return status, err
}

// ------------------------------------------------------------ AWS SNS SMS

// SNS publishes SMS through Amazon SNS with SigV4 (port of SnsSmsClient).
type SNS struct {
	pol    egress.Policy
	client *http.Client
	now    func() time.Time
}

func (s *SNS) send(ctx context.Context, endpoint, region, access, secret, phone, message string) (int, error) {
	if access == "" || secret == "" || region == "" {
		return 0, &sendError{Err: errors.New("SNS is not configured"), Permanent: true}
	}
	if endpoint == "" {
		endpoint = "https://sns." + region + ".amazonaws.com/"
	}
	form := url.Values{"Action": {"Publish"}, "Version": {"2010-03-31"}, "PhoneNumber": {phone}, "Message": {message},
		"MessageAttributes.entry.1.Name": {"AWS.SNS.SMS.SenderID"}, "MessageAttributes.entry.1.Value.DataType": {"String"},
		"MessageAttributes.entry.1.Value.StringValue": {"SNS"}, "MessageAttributes.entry.2.Name": {"AWS.SNS.SMS.SMSType"},
		"MessageAttributes.entry.2.Value.DataType": {"String"}, "MessageAttributes.entry.2.Value.StringValue": {"Transactional"}}
	body := []byte(canonicalQuery(form))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, &sendError{Err: errors.New("invalid SNS endpoint"), Permanent: true}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=utf-8")
	signV4(req, body, access, secret, region, "sns", s.now())
	status, resp, err := httpPost(ctx, s.pol, s.client, http.MethodPost, endpoint, req.Header, body)
	if err != nil {
		var e struct {
			Error struct {
				Code string `xml:"Code"`
			} `xml:"Error"`
		}
		if xml.Unmarshal(resp, &e) == nil && e.Error.Code != "" {
			var se *sendError
			if errors.As(err, &se) {
				se.Err = fmt.Errorf("SNS %s", e.Error.Code)
				if e.Error.Code == "Throttling" {
					se.Permanent = false
				}
			}
		}
		return status, err
	}
	return status, nil
}

// ------------------------------------------------------------ Telegram proxy

// proxyClients caches egress clients routed through an explicit proxy
// (upstream notificator.telegram.proxy.url). The proxy host itself is
// subject to the egress policy (dial-time check) and URL validation.
type proxyClients struct {
	pol egress.Policy
	mu  sync.Mutex
	c   map[string]*http.Client
}

func (p *proxyClients) get(raw string) (*http.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if c, ok := p.c[raw]; ok {
		return c, nil
	}
	u, err := p.pol.ValidateURL(raw)
	if err != nil {
		return nil, &sendError{Err: errors.New("telegram proxy not allowed by egress policy"), Permanent: true}
	}
	c := p.pol.Client()
	tr, ok := c.Transport.(*http.Transport)
	if !ok {
		return nil, &sendError{Err: errors.New("unexpected egress transport"), Permanent: true}
	}
	tr = tr.Clone()
	tr.Proxy = http.ProxyURL(u)
	c.Transport = tr
	if p.c == nil || len(p.c) > 16 {
		p.c = map[string]*http.Client{}
	}
	p.c[raw] = c
	return c, nil
}
