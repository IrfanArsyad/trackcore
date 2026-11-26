package notifications

import (
	"bufio"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/egress"
)

// ------------------------------------------------------------ fake SMTP server

type smtpServer struct {
	ln       net.Listener
	tlsConf  *tls.Config
	implicit bool
	startTLS bool
	user, pw string
	mu       sync.Mutex
	messages []string
	rcpts    []string
	authed   bool
	sawTLS   bool
	rejectTo string
	failData bool
}

func selfSigned(t *testing.T) (tls.Certificate, *x509.CertPool) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "127.0.0.1"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

func newSMTPServer(t *testing.T, implicit, startTLS bool) (*smtpServer, *x509.CertPool) {
	cert, pool := selfSigned(t)
	s := &smtpServer{tlsConf: &tls.Config{Certificates: []tls.Certificate{cert}}, implicit: implicit, startTLS: startTLS,
		user: "mailer", pw: "s3cret"}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if implicit {
		ln = tls.NewListener(ln, s.tlsConf)
	}
	s.ln = ln
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return s, pool
}

func (s *smtpServer) set(reject string, fail bool) {
	s.mu.Lock()
	s.rejectTo, s.failData = reject, fail
	s.mu.Unlock()
}

func (s *smtpServer) port() int { return s.ln.Addr().(*net.TCPAddr).Port }

func (s *smtpServer) serve(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	isTLS := s.implicit
	r := bufio.NewReader(c)
	w := func(line string) { _, _ = io.WriteString(c, line+"\r\n") }
	w("220 fake ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		cmd := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
			w("250-fake")
			if s.startTLS && !isTLS {
				w("250-STARTTLS")
			}
			w("250 AUTH PLAIN")
		case cmd == "STARTTLS":
			w("220 go ahead")
			tc := tls.Server(c, s.tlsConf)
			if err := tc.Handshake(); err != nil {
				return
			}
			c, r, isTLS = tc, bufio.NewReader(tc), true
			w = func(line string) { _, _ = io.WriteString(c, line+"\r\n") }
			s.mu.Lock()
			s.sawTLS = true
			s.mu.Unlock()
		case strings.HasPrefix(cmd, "AUTH PLAIN"):
			b, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(line[len("AUTH PLAIN"):]))
			parts := strings.Split(string(b), "\x00")
			if len(parts) == 3 && parts[1] == s.user && parts[2] == s.pw {
				s.mu.Lock()
				s.authed = true
				s.mu.Unlock()
				w("235 ok")
			} else {
				w("535 bad credentials")
			}
		case strings.HasPrefix(cmd, "MAIL FROM"):
			w("250 ok")
		case strings.HasPrefix(cmd, "RCPT TO"):
			s.mu.Lock()
			reject := s.rejectTo
			s.mu.Unlock()
			if reject != "" && strings.Contains(line, reject) {
				w("550 no such user")
				continue
			}
			s.mu.Lock()
			s.rcpts = append(s.rcpts, line)
			s.mu.Unlock()
			w("250 ok")
		case cmd == "DATA":
			s.mu.Lock()
			fail := s.failData
			s.mu.Unlock()
			if fail {
				w("451 try later")
				continue
			}
			w("354 go")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			s.mu.Lock()
			s.messages = append(s.messages, b.String())
			s.mu.Unlock()
			w("250 queued")
		case cmd == "QUIT":
			w("221 bye")
			return
		default:
			w("250 ok")
		}
	}
}

func TestSMTPStartTLSAuthMultipartAttachments(t *testing.T) {
	srv, pool := newSMTPServer(t, false, true)
	m := NewSMTPMailer(config.SMTPConfig{Host: "127.0.0.1", Port: srv.port(), From: "TrackCore <noreply@example.com>",
		Username: "mailer", Password: config.SecretRef{Value: "s3cret"}, StartTLS: true}, &tls.Config{RootCAs: pool}, 5*time.Second)
	err := m.SendMail(context.Background(), contracts.Mail{To: []string{"ops@example.com"}, Subject: "Laporan harian ✓",
		Text: "plain body", HTML: "<b>html body</b>", Attachments: []contracts.Attachment{{Name: "report.csv", ContentType: "text/csv", Data: []byte("a,b\n1,2\n")}}})
	if err != nil {
		t.Fatal(err)
	}
	if !srv.sawTLS || !srv.authed || len(srv.messages) != 1 {
		t.Fatalf("tls=%v auth=%v msgs=%d", srv.sawTLS, srv.authed, len(srv.messages))
	}
	msg := srv.messages[0]
	for _, want := range []string{"multipart/mixed", "multipart/alternative", "text/plain; charset=utf-8", "text/html; charset=utf-8",
		`filename=report.csv`, base64.StdEncoding.EncodeToString([]byte("a,b\n1,2\n")), "=?utf-8?q?", "Message-ID: <"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("message lacks %q:\n%s", want, msg)
		}
	}
	// bad credentials are a permanent failure
	m2 := NewSMTPMailer(config.SMTPConfig{Host: "127.0.0.1", Port: srv.port(), From: "noreply@example.com",
		Username: "mailer", Password: config.SecretRef{Value: "wrong"}, StartTLS: true}, &tls.Config{RootCAs: pool}, 5*time.Second)
	err = m2.SendMail(context.Background(), contracts.Mail{To: []string{"a@example.com"}, Subject: "x", Text: "y"})
	var se *smtpError
	if !errors.As(err, &se) || !se.Permanent() {
		t.Fatalf("bad auth: %v", err)
	}
	// rejected recipient is permanent, 4xx on DATA is transient
	srv.set("nobody@", false)
	err = m.SendMail(context.Background(), contracts.Mail{To: []string{"nobody@example.com"}, Subject: "x", Text: "y"})
	if !errors.As(err, &se) || !se.Permanent() {
		t.Fatalf("rejected rcpt: %v", err)
	}
	srv.set("", true)
	err = m.SendMail(context.Background(), contracts.Mail{To: []string{"a@example.com"}, Subject: "x", Text: "y"})
	if !errors.As(err, &se) || se.Permanent() {
		t.Fatalf("transient data failure: %v", err)
	}
	// header injection and invalid addresses are rejected before connecting
	for _, to := range []string{"a@example.com\r\nBcc: x@evil.com", "not an address"} {
		if err := m.SendMail(context.Background(), contracts.Mail{To: []string{to}, Subject: "x"}); !errors.As(err, &se) || !se.Permanent() {
			t.Fatalf("invalid recipient %q: %v", to, err)
		}
	}
	if err := NewSMTPMailer(config.SMTPConfig{}, nil, time.Second).SendMail(context.Background(), contracts.Mail{To: []string{"a@b.c"}}); err == nil {
		t.Fatal("unconfigured mailer must fail")
	}
}

func TestSMTPImplicitTLSAndFailClosed(t *testing.T) {
	srv, pool := newSMTPServer(t, true, false)
	m := NewSMTPMailer(config.SMTPConfig{Host: "127.0.0.1", Port: srv.port(), From: "noreply@example.com", TLS: true,
		Username: "mailer", Password: config.SecretRef{Value: "s3cret"}}, &tls.Config{RootCAs: pool}, 5*time.Second)
	if err := m.SendMail(context.Background(), contracts.Mail{To: []string{"a@example.com"}, Subject: "s", HTML: "<p>x</p>"}); err != nil {
		t.Fatal(err)
	}
	if !srv.authed || len(srv.messages) != 1 || !strings.Contains(srv.messages[0], "multipart/alternative") {
		t.Fatal("implicit TLS delivery")
	}
	// server without STARTTLS: credentials are never sent in clear text
	plain, _ := newSMTPServer(t, false, false)
	m = NewSMTPMailer(config.SMTPConfig{Host: "127.0.0.1", Port: plain.port(), From: "noreply@example.com", StartTLS: true,
		Username: "mailer", Password: config.SecretRef{Value: "s3cret"}}, &tls.Config{RootCAs: pool}, 5*time.Second)
	if err := m.SendMail(context.Background(), contracts.Mail{To: []string{"a@example.com"}, Subject: "s", Text: "t"}); err == nil || plain.authed {
		t.Fatalf("must fail closed without STARTTLS: %v", err)
	}
	// untrusted certificate is rejected
	m = NewSMTPMailer(config.SMTPConfig{Host: "127.0.0.1", Port: srv.port(), From: "noreply@example.com", TLS: true}, nil, 5*time.Second)
	if err := m.SendMail(context.Background(), contracts.Mail{To: []string{"a@example.com"}, Subject: "s", Text: "t"}); err == nil {
		t.Fatal("untrusted certificate accepted")
	}
}

// ------------------------------------------------------------ HTTP channels

var testPolicy = egress.Policy{AllowPrivate: true, Timeout: 5 * time.Second}

type capture struct {
	mu   sync.Mutex
	reqs []*http.Request
	bods []string
}

func (c *capture) handler(status int, resp string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		c.reqs = append(c.reqs, r)
		c.bods = append(c.bods, string(b))
		c.mu.Unlock()
		w.WriteHeader(status)
		_, _ = io.WriteString(w, resp)
	}
}

func TestTelegram(t *testing.T) {
	c := &capture{}
	srv := httptest.NewServer(c.handler(200, `{"ok":true}`))
	defer srv.Close()
	tg := NewTelegram(config.TelegramConfig{Token: config.SecretRef{Value: "123:SECRET"}, ChatID: "999", APIURL: srv.URL, SendLocation: true}, testPolicy)
	u := contracts.UserInfo{Attributes: map[string]any{"telegramChatId": "42"}}
	if tg.ChatID(u) != "42" || tg.ChatID(contracts.UserInfo{}) != "999" || !tg.SendLocation(u) {
		t.Fatal("chat resolution")
	}
	if tg.SendLocation(contracts.UserInfo{Attributes: map[string]any{"telegramSendLocation": false}}) {
		t.Fatal("per-user sendLocation override")
	}
	_, err := tg.Send(context.Background(), "42", "hello", payload{HasPosition: true, SendLocation: true, Latitude: -6.2, Longitude: 106.8, Course: 90.2, Accuracy: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.reqs) != 2 || c.reqs[0].URL.Path != "/bot123:SECRET/sendMessage" || c.reqs[1].URL.Path != "/bot123:SECRET/sendLocation" {
		t.Fatalf("requests: %+v", c.reqs)
	}
	var loc map[string]any
	_ = json.Unmarshal([]byte(c.bods[1]), &loc)
	if loc["chat_id"] != "42" || loc["latitude"] != -6.2 || loc["heading"] != 91.0 {
		t.Fatalf("location body: %v", loc)
	}
	// API errors: 400 permanent, 429 transient; token never leaks into errors
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "sendMessage") && r.URL.Query().Get("x") == "" {
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `{"ok":false,"description":"chat not found"}`)
		}
	}))
	defer bad.Close()
	tg2 := NewTelegram(config.TelegramConfig{Token: config.SecretRef{Value: "123:SECRET"}, APIURL: bad.URL}, testPolicy)
	_, err = tg2.Send(context.Background(), "1", "x", payload{})
	var se *sendError
	if !errors.As(err, &se) || !se.Permanent || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("400: %v", err)
	}
	down := NewTelegram(config.TelegramConfig{Token: config.SecretRef{Value: "123:SECRET"}, APIURL: "http://127.0.0.1:1"}, testPolicy)
	_, err = down.Send(context.Background(), "1", "x", payload{})
	if err == nil || strings.Contains(err.Error(), "SECRET") || (errors.As(err, &se) && se.Permanent) {
		t.Fatalf("connection error must be transient and redacted: %v", err)
	}
	if _, err := NewTelegram(config.TelegramConfig{}, testPolicy).Send(context.Background(), "1", "x", payload{}); err == nil {
		t.Fatal("unconfigured telegram")
	}
}

func TestHTTPSMS(t *testing.T) {
	c := &capture{}
	srv := httptest.NewServer(c.handler(200, "ok"))
	defer srv.Close()
	s := NewHTTPSMS(config.SMSConfig{URL: srv.URL + "/send", Authorization: config.SecretRef{Value: "Bearer tok"},
		Template: `{"to":"{phone}","text":"{message}"}`}, testPolicy)
	if err := s.SendSMS(context.Background(), "+62 812-3456-7890", `Alarm "SOS"`+"\n"+`at <gate>`); err != nil {
		t.Fatal(err)
	}
	var body map[string]string
	if err := json.Unmarshal([]byte(c.bods[0]), &body); err != nil || body["to"] != "+6281234567890" || body["text"] != "Alarm \"SOS\"\nat <gate>" {
		t.Fatalf("json body %q: %v", c.bods[0], err)
	}
	if c.reqs[0].Header.Get("Authorization") != "Bearer tok" || !strings.HasPrefix(c.reqs[0].Header.Get("Content-Type"), "application/json") {
		t.Fatalf("headers: %v", c.reqs[0].Header)
	}
	form := NewHTTPSMS(config.SMSConfig{URL: srv.URL, Template: "to={phone}&msg={message}"}, testPolicy)
	_ = form.SendSMS(context.Background(), "+628111", "a&b=c d")
	v, _ := url.ParseQuery(c.bods[1])
	if v.Get("msg") != "a&b=c d" || v.Get("to") != "+628111" {
		t.Fatalf("form body %q", c.bods[1])
	}
	get := NewHTTPSMS(config.SMSConfig{URL: srv.URL + "/get?to={phone}&m={message}", Method: "GET"}, testPolicy)
	_ = get.SendSMS(context.Background(), "+628111", "hi there")
	if c.reqs[2].Method != "GET" || c.reqs[2].URL.Query().Get("m") != "hi there" {
		t.Fatalf("GET template: %v", c.reqs[2].URL)
	}
	xml := NewHTTPSMS(config.SMSConfig{URL: srv.URL, Template: "<sms><to>{phone}</to><t>{message}</t></sms>"}, testPolicy)
	_ = xml.SendSMS(context.Background(), "+628111", "<b>&")
	if !strings.Contains(c.bods[3], "<t>&lt;b&gt;&amp;</t>") {
		t.Fatalf("xml escaping: %q", c.bods[3])
	}
	if err := s.SendSMS(context.Background(), "call me", "x"); err == nil {
		t.Fatal("invalid phone accepted")
	}
	rej := httptest.NewServer(c.handler(401, "unauthorized"))
	defer rej.Close()
	_, err := NewHTTPSMS(config.SMSConfig{URL: rej.URL}, testPolicy).send(context.Background(), "+628111", "x")
	var se *sendError
	if !errors.As(err, &se) || !se.Permanent || se.Status != 401 {
		t.Fatalf("401: %v", err)
	}
	busy := httptest.NewServer(c.handler(503, "busy"))
	defer busy.Close()
	_, err = NewHTTPSMS(config.SMSConfig{URL: busy.URL}, testPolicy).send(context.Background(), "+628111", "x")
	if !errors.As(err, &se) || se.Permanent {
		t.Fatalf("503 must be transient: %v", err)
	}
	if err := NewHTTPSMS(config.SMSConfig{}, testPolicy).SendSMS(context.Background(), "+628111", "x"); err == nil {
		t.Fatal("unconfigured SMS")
	}
}

func TestWebhookSigningAndSSRF(t *testing.T) {
	secret := []byte("whsec")
	c := &capture{}
	srv := httptest.NewServer(c.handler(200, ""))
	defer srv.Close()
	now := time.Unix(1_800_000_000, 0)
	wh := NewWebhook(config.WebhookConfig{SigningSecret: config.SecretRef{Value: "whsec"}}, testPolicy, func() time.Time { return now })
	body := []byte(`{"type":"alarm"}`)
	if _, err := wh.Send(context.Background(), srv.URL+"/hook", "d-1", "alarm", body); err != nil {
		t.Fatal(err)
	}
	sig := c.reqs[0].Header.Get(SignatureHeader)
	if !strings.HasPrefix(sig, "t=1800000000,v1=") || c.reqs[0].Header.Get("X-TrackCore-Delivery") != "d-1" || c.bods[0] != string(body) {
		t.Fatalf("headers: %v", c.reqs[0].Header)
	}
	if err := VerifySignature(secret, sig, body, now.Add(time.Minute), 5*time.Minute); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := VerifySignature(secret, sig, []byte(`{"type":"tampered"}`), now, 5*time.Minute); !errors.Is(err, ErrSignatureInvalid) {
		t.Fatalf("tampered: %v", err)
	}
	if err := VerifySignature(secret, sig, body, now.Add(10*time.Minute), 5*time.Minute); !errors.Is(err, ErrSignatureExpired) {
		t.Fatalf("replay: %v", err)
	}
	if err := VerifySignature([]byte("other"), sig, body, now, 5*time.Minute); !errors.Is(err, ErrSignatureInvalid) {
		t.Fatalf("wrong secret: %v", err)
	}
	if err := VerifySignature(secret, "garbage", body, now, time.Minute); !errors.Is(err, ErrSignatureFormat) {
		t.Fatalf("format: %v", err)
	}
	// default policy blocks private / loopback / metadata destinations
	strict := NewWebhook(config.WebhookConfig{SigningSecret: config.SecretRef{Value: "whsec"}}, egress.Policy{Timeout: time.Second}, time.Now)
	for _, u := range []string{srv.URL, "http://169.254.169.254/latest", "http://localhost/x", "ftp://example.com/x", "https://user:pw@example.com/"} {
		if err := strict.ValidateURL(u); err == nil {
			t.Fatalf("%s must be rejected", u)
		}
		_, err := strict.Send(context.Background(), u, "d", "alarm", body)
		var se *sendError
		if !errors.As(err, &se) || !se.Permanent {
			t.Fatalf("send to %s: %v", u, err)
		}
	}
	// DNS names resolving to loopback are blocked at dial time
	_, err := strict.Send(context.Background(), "http://localtest.me:"+srv.URL[strings.LastIndex(srv.URL, ":")+1:]+"/", "d", "alarm", body)
	if err == nil {
		t.Fatal("dial-time SSRF guard bypassed")
	}
	// receiver errors
	gone := httptest.NewServer(c.handler(410, ""))
	defer gone.Close()
	_, err = wh.Send(context.Background(), gone.URL, "d", "alarm", body)
	var se *sendError
	if !errors.As(err, &se) || !se.Permanent {
		t.Fatalf("410: %v", err)
	}
	fail := httptest.NewServer(c.handler(500, ""))
	defer fail.Close()
	if _, err = wh.Send(context.Background(), fail.URL, "d", "alarm", body); !errors.As(err, &se) || se.Permanent {
		t.Fatalf("500 transient: %v", err)
	}
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(2 * time.Second) }))
	defer slow.Close()
	quick := NewWebhook(config.WebhookConfig{SigningSecret: config.SecretRef{Value: "whsec"}}, egress.Policy{AllowPrivate: true, Timeout: 300 * time.Millisecond}, time.Now)
	if _, err := quick.Send(context.Background(), slow.URL, "d", "alarm", body); err == nil {
		t.Fatal("timeout not enforced")
	}
	if _, err := NewWebhook(config.WebhookConfig{}, testPolicy, time.Now).Send(context.Background(), srv.URL, "d", "a", body); err == nil {
		t.Fatal("unsigned webhook must not be sent")
	}
}

// browserKeys returns a valid client subscription key pair.
func browserKeys(t *testing.T) (p256dh, auth string) {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	a := make([]byte, 16)
	_, _ = rand.Read(a)
	return base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes()), base64.RawURLEncoding.EncodeToString(a)
}

func vapid(t *testing.T) config.WebPushConfig {
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	return config.WebPushConfig{VAPIDPublicKey: pub, VAPIDPrivateKey: config.SecretRef{Value: config.Secret(priv)}, Subject: "mailto:ops@example.com"}
}

func TestWebPush(t *testing.T) {
	c := &capture{}
	status := 201
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { c.handler(status, "")(w, r) }))
	defer srv.Close()
	wp := NewWebPush(vapid(t), testPolicy)
	p, a := browserKeys(t)
	sub := PushSubscription{Endpoint: srv.URL + "/push/abc", P256dh: p, Auth: a}
	if _, err := wp.Send(context.Background(), sub, pushMessage{Title: "t", Body: "b", Type: "alarm"}, true); err != nil {
		t.Fatal(err)
	}
	r := c.reqs[0]
	if !strings.HasPrefix(r.Header.Get("Authorization"), "vapid t=") || r.Header.Get("Content-Encoding") != "aes128gcm" ||
		r.Header.Get("Urgency") != "high" || len(c.bods[0]) == 0 || strings.Contains(c.bods[0], "alarm") {
		t.Fatalf("push request: %v (body must be encrypted)", r.Header)
	}
	status = 410
	_, err := wp.Send(context.Background(), sub, pushMessage{Title: "t"}, false)
	if !errors.Is(err, errGone) {
		t.Fatalf("410: %v", err)
	}
	for name, s := range map[string][3]string{
		"bad key":  {sub.Endpoint, "AAAA", a},
		"bad auth": {sub.Endpoint, p, "AAAA"},
		"scheme":   {"ftp://x/y", p, a},
	} {
		if err := wp.ValidateSubscription(s[0], s[1], s[2]); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	strict := NewWebPush(vapid(t), egress.Policy{})
	if err := strict.ValidateSubscription(sub.Endpoint, p, a); err == nil {
		t.Fatal("loopback endpoint accepted under strict policy")
	}
	if err := strict.ValidateSubscription("http://push.example.com/x", p, a); err == nil {
		t.Fatal("http endpoint accepted")
	}
	if _, err := NewWebPush(config.WebPushConfig{}, testPolicy).Send(context.Background(), sub, pushMessage{}, false); err == nil {
		t.Fatal("unconfigured push")
	}
}
