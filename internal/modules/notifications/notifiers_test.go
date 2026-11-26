package notifications

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
	"trackcore/internal/testutil/pgtest"
)

type fakeSettings struct {
	mu sync.Mutex
	m  map[string]any
}

func (f *fakeSettings) Get(_ context.Context, key string, dst any) (bool, error) {
	f.mu.Lock()
	v, ok := f.m[key]
	f.mu.Unlock()
	if !ok {
		return false, nil
	}
	b, _ := json.Marshal(v)
	return true, json.Unmarshal(b, dst)
}
func (f *fakeSettings) All(context.Context) (map[string]any, error) { return f.m, nil }
func (f *fakeSettings) set(k string, v any)                         { f.mu.Lock(); f.m[k] = v; f.mu.Unlock() }

func TestSigV4Vectors(t *testing.T) {
	// AWS documentation "Derive a signing key" example.
	k := sigV4SigningKey("wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY", "20120215", "us-east-1", "iam")
	if hex.EncodeToString(k) != "f4780e2d9f65fa895f9c67b32ce1baf0b0d8a43505a000a1a9e090d414db404d" {
		t.Fatalf("signing key: %x", k)
	}
	// AWS SigV4 test suite "get-vanilla".
	req, _ := http.NewRequest(http.MethodGet, "https://example.amazonaws.com/", nil)
	canonical, _ := signV4(req, nil, "AKIDEXAMPLE", "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY", "us-east-1", "service",
		time.Date(2015, 8, 30, 12, 36, 0, 0, time.UTC))
	wantCanonical := "GET\n/\n\nhost:example.amazonaws.com\nx-amz-date:20150830T123600Z\n\nhost;x-amz-date\n" + emptyBodySHA256
	if canonical != wantCanonical {
		t.Fatalf("canonical request:\n%q\nwant\n%q", canonical, wantCanonical)
	}
	want := "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20150830/us-east-1/service/aws4_request, SignedHeaders=host;x-amz-date, " +
		"Signature=5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31"
	if got := req.Header.Get("Authorization"); got != want {
		t.Fatalf("authorization:\n%s\nwant\n%s", got, want)
	}
	if awsURIEncode("a b/c~*", true) != "a%20b%2Fc~%2A" {
		t.Fatal("uri encoding")
	}
}

func TestSNSPublish(t *testing.T) {
	var mu sync.Mutex
	var got url.Values
	var auth string
	status, respBody := 200, `<PublishResponse><PublishResult><MessageId>1</MessageId></PublishResult></PublishResponse>`
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		// re-sign the received request: signature must match
		chk, _ := http.NewRequest(r.Method, "http://"+r.Host+r.URL.RequestURI(), strings.NewReader(string(b)))
		chk.Header.Set("Content-Type", r.Header.Get("Content-Type"))
		signV4(chk, b, "AKID", "SECRET", "ap-southeast-3", "sns", now)
		mu.Lock()
		got, _ = url.ParseQuery(string(b))
		auth = r.Header.Get("Authorization")
		ok := auth == chk.Header.Get("Authorization")
		st, rb := status, respBody
		mu.Unlock()
		if !ok {
			w.WriteHeader(403)
			_, _ = io.WriteString(w, `<ErrorResponse><Error><Code>SignatureDoesNotMatch</Code></Error></ErrorResponse>`)
			return
		}
		w.WriteHeader(st)
		_, _ = io.WriteString(w, rb)
	}))
	defer srv.Close()
	fs := &fakeSettings{m: map[string]any{KeySMSAWSAccess: "AKID", KeySMSAWSSecret: "SECRET", KeySMSAWSRegion: "ap-southeast-3",
		KeySMSAWSEndpoint: srv.URL + "/"}}
	s := NewService(Deps{Egress: testPolicy, Settings: fs, Now: func() time.Time { return now }})
	if !s.configured(context.Background(), ChannelSMS) {
		t.Fatal("SNS should make sms configured")
	}
	if err := s.SendSMS(context.Background(), "+62 812 3456", "Alarm & SOS"); err != nil {
		t.Fatal(err)
	}
	if got.Get("Action") != "Publish" || got.Get("PhoneNumber") != "+628123456" || got.Get("Message") != "Alarm & SOS" ||
		got.Get("MessageAttributes.entry.2.Value.StringValue") != "Transactional" || got.Get("MessageAttributes.entry.1.Value.StringValue") != "SNS" {
		t.Fatalf("publish form: %v", got)
	}
	if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=AKID/20260301/ap-southeast-3/sns/aws4_request, SignedHeaders=content-type;host;x-amz-date") ||
		strings.Contains(auth, "SECRET") {
		t.Fatalf("authorization: %s", auth)
	}
	mu.Lock()
	status, respBody = 400, `<ErrorResponse><Error><Code>InvalidParameter</Code></Error></ErrorResponse>`
	mu.Unlock()
	_, err := s.sendSMS(context.Background(), "+628123456", "x")
	var se *sendError
	if !errors.As(err, &se) || !se.Permanent || !strings.Contains(err.Error(), "InvalidParameter") {
		t.Fatalf("SNS 400: %v", err)
	}
	mu.Lock()
	status, respBody = 400, `<ErrorResponse><Error><Code>Throttling</Code></Error></ErrorResponse>`
	mu.Unlock()
	if _, err = s.sendSMS(context.Background(), "+628123456", "x"); !errors.As(err, &se) || se.Permanent {
		t.Fatalf("throttling must be transient: %v", err)
	}
	fs.set(KeySMSAWSSecret, "WRONG")
	if err := s.SendSMS(context.Background(), "+628123456", "x"); err == nil {
		t.Fatal("bad signature accepted")
	}
}

func TestPushoverWhatsAppTraccar(t *testing.T) {
	c := &capture{}
	ok := httptest.NewServer(c.handler(200, `{"status":1}`))
	defer ok.Close()
	po := &Pushover{pol: testPolicy, client: testPolicy.Client()}
	if _, err := po.send(context.Background(), ok.URL, "apptok", "userkey", normalizeDeviceNames("phone , tablet"), "Title", "Body"); err != nil {
		t.Fatal(err)
	}
	var pb map[string]string
	_ = json.Unmarshal([]byte(c.bods[0]), &pb)
	if pb["token"] != "apptok" || pb["user"] != "userkey" || pb["device"] != "phone,tablet" || pb["title"] != "Title" || pb["message"] != "Body" {
		t.Fatalf("pushover body: %v", pb)
	}
	bad := httptest.NewServer(c.handler(400, `{"status":0,"errors":["user key is invalid"]}`))
	defer bad.Close()
	_, err := po.send(context.Background(), bad.URL, "apptok", "nope", "", "t", "b")
	var se *sendError
	if !errors.As(err, &se) || !se.Permanent {
		t.Fatalf("pushover 400: %v", err)
	}
	if _, err := po.send(context.Background(), ok.URL, "", "u", "", "t", "b"); !errors.As(err, &se) || !se.Permanent {
		t.Fatal("unconfigured pushover")
	}

	wa := &WhatsApp{pol: testPolicy, client: testPolicy.Client()}
	if _, err := wa.send(context.Background(), ok.URL, "watok", "12345", "alert", "id", "62811", "Truk SOS"); err != nil {
		t.Fatal(err)
	}
	r := c.reqs[2]
	var wb map[string]any
	_ = json.Unmarshal([]byte(c.bods[2]), &wb)
	tmpl, _ := wb["template"].(map[string]any)
	comps, _ := tmpl["components"].([]any)
	params := comps[0].(map[string]any)["parameters"].([]any)
	if r.URL.Path != "/12345/messages" || r.Header.Get("Authorization") != "Bearer watok" || wb["messaging_product"] != "whatsapp" ||
		wb["to"] != "62811" || wb["type"] != "template" || tmpl["name"] != "alert" || tmpl["language"].(map[string]any)["code"] != "id" ||
		params[0].(map[string]any)["text"] != "Truk SOS" {
		t.Fatalf("whatsapp request: %s %v", r.URL.Path, wb)
	}
	if _, err := wa.send(context.Background(), ok.URL, "", "1", "t", "en", "1", "x"); !errors.As(err, &se) || !se.Permanent {
		t.Fatal("missing whatsapp configuration")
	}

	tp := &TraccarPush{pol: testPolicy, client: testPolicy.Client()}
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		if r.Header.Get("Authorization") != "key=relaykey" || m["type"] != "manager" {
			w.WriteHeader(401)
			return
		}
		ids := m["registration_ids"].([]any)
		var resp []map[string]any
		for _, id := range ids {
			if id == "bad" {
				resp = append(resp, map[string]any{"success": false, "error": map[string]string{"code": "messaging/registration-token-not-registered", "message": "gone"}})
			} else {
				resp = append(resp, map[string]any{"success": true})
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"responses": resp})
	}))
	defer relay.Close()
	p := payload{Subject: "s", Digest: "d", Priority: true}
	if _, err := tp.send(context.Background(), relay.URL, "relaykey", []string{"good", "bad"}, p); err != nil {
		t.Fatalf("partial success: %v", err)
	}
	if _, err := tp.send(context.Background(), relay.URL, "relaykey", []string{"bad"}, p); !errors.As(err, &se) || !se.Permanent {
		t.Fatalf("all invalid tokens: %v", err)
	}
	if _, err := tp.send(context.Background(), relay.URL, "wrong", []string{"good"}, p); !errors.As(err, &se) || !se.Permanent {
		t.Fatalf("wrong key: %v", err)
	}
	if splitTokens("a, b c,,") == nil || len(splitTokens("a, b c,,")) != 3 {
		t.Fatal("token parsing")
	}
}

func serviceAccountJSON(t *testing.T, tokenURI string) (string, *rsa.PrivateKey) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	b, _ := json.Marshal(map[string]string{"type": "service_account", "project_id": "tc-proj", "private_key_id": "kid1",
		"private_key": pemKey, "client_email": "fcm@tc-proj.iam.gserviceaccount.com", "token_uri": tokenURI})
	return string(b), key
}

func TestFirebaseFCMv1(t *testing.T) {
	var mu sync.Mutex
	tokenCalls, sends := 0, 0
	var lastMsg map[string]any
	var pub *rsa.PublicKey
	fcmStatus := 200
	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		parts := strings.Split(r.PostForm.Get("assertion"), ".")
		if r.PostForm.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" || len(parts) != 3 {
			w.WriteHeader(400)
			return
		}
		sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
		h := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		mu.Lock()
		k := pub
		tokenCalls++
		mu.Unlock()
		if rsa.VerifyPKCS1v15(k, crypto.SHA256, h[:], sig) != nil {
			w.WriteHeader(401)
			return
		}
		cb, _ := base64.RawURLEncoding.DecodeString(parts[1])
		var claims map[string]any
		_ = json.Unmarshal(cb, &claims)
		hb, _ := base64.RawURLEncoding.DecodeString(parts[0])
		if claims["iss"] != "fcm@tc-proj.iam.gserviceaccount.com" || claims["scope"] != firebaseScope || claims["aud"] != srvURL+"/token" ||
			!strings.Contains(string(hb), `"kid":"kid1"`) {
			w.WriteHeader(400)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "ya29.test", "expires_in": 3600, "token_type": "Bearer"})
	})
	mux.HandleFunc("/v1/projects/tc-proj/messages:send", func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		mu.Lock()
		sends++
		lastMsg = m
		st := fcmStatus
		mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer ya29.test" {
			w.WriteHeader(401)
			return
		}
		w.WriteHeader(st)
		if st == 404 {
			_, _ = io.WriteString(w, `{"error":{"code":404,"status":"NOT_FOUND","details":[{"errorCode":"UNREGISTERED"}]}}`)
			return
		}
		_, _ = io.WriteString(w, `{"name":"projects/tc-proj/messages/1"}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL
	sa, key := serviceAccountJSON(t, srv.URL+"/token")
	mu.Lock()
	pub = &key.PublicKey
	mu.Unlock()
	fb := &Firebase{pol: testPolicy, client: testPolicy.Client(), now: time.Now}
	p := payload{Subject: "Truk: alarm!", Digest: "Truk alarm: SOS", Priority: true, EventJSON: `{"type":"alarm"}`, PositionJSON: `{"latitude":1}`}
	for i := 0; i < 2; i++ {
		if _, err := fb.send(context.Background(), sa, "", srv.URL, "reg-token-1", p, "evt-1"); err != nil {
			t.Fatal(err)
		}
	}
	if tokenCalls != 1 || sends != 2 {
		t.Fatalf("access token must be cached: tokens=%d sends=%d", tokenCalls, sends)
	}
	msg := lastMsg["message"].(map[string]any)
	data := msg["data"].(map[string]any)
	if msg["token"] != "reg-token-1" || msg["notification"].(map[string]any)["title"] != "Truk: alarm!" || data["eventId"] != "evt-1" ||
		data["event"] != `{"type":"alarm"}` || msg["android"].(map[string]any)["priority"] != "HIGH" {
		t.Fatalf("fcm message: %v", msg)
	}
	// data mode: no notification block; direct mode: no event JSON
	_, _ = fb.send(context.Background(), sa, "data", srv.URL, "t", p, "evt-1")
	if _, has := lastMsg["message"].(map[string]any)["notification"]; has {
		t.Fatal("data mode must omit notification")
	}
	_, _ = fb.send(context.Background(), sa, "direct", srv.URL, "t", p, "evt-1")
	if _, has := lastMsg["message"].(map[string]any)["data"].(map[string]any)["event"]; has {
		t.Fatal("direct mode must omit event data")
	}
	mu.Lock()
	fcmStatus = 404
	mu.Unlock()
	_, err := fb.send(context.Background(), sa, "", srv.URL, "dead-token", p, "evt-1")
	var se *sendError
	if !errors.As(err, &se) || !se.Permanent {
		t.Fatalf("unregistered token: %v", err)
	}
	for name, raw := range map[string]string{"empty": "", "json": "{", "fields": `{"project_id":"x"}`,
		"pem": `{"project_id":"x","client_email":"a","private_key":"nope"}`} {
		if _, err := fb.send(context.Background(), raw, "", srv.URL, "t", p, ""); !errors.As(err, &se) || !se.Permanent {
			t.Fatalf("%s service account: %v", name, err)
		}
	}
}

func TestTelegramProxy(t *testing.T) {
	var mu sync.Mutex
	var seenURL, proxyAuth string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seenURL, proxyAuth = r.URL.String(), r.Header.Get("Proxy-Authorization")
		mu.Unlock()
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer proxy.Close()
	pu, _ := url.Parse(proxy.URL)
	pu.User = url.UserPassword("px", "pw")
	fs := &fakeSettings{m: map[string]any{KeyTelegramProxy: pu.String()}}
	s := NewService(Deps{Egress: testPolicy, Settings: fs,
		Config: config.NotificationsConfig{Telegram: config.TelegramConfig{Token: config.SecretRef{Value: "123:TOK"}, APIURL: "http://telegram.example.net"}}})
	if _, err := s.telegram.Send(context.Background(), "42", "via proxy", payload{}); err != nil {
		t.Fatal(err)
	}
	if seenURL != "http://telegram.example.net/bot123:TOK/sendMessage" || !strings.HasPrefix(proxyAuth, "Basic ") {
		t.Fatalf("proxy request: %q auth=%q", seenURL, proxyAuth)
	}
	fs.set(KeyTelegramProxy, "http://169.254.169.254:3128")
	strict := NewService(Deps{Settings: fs,
		Config: config.NotificationsConfig{Telegram: config.TelegramConfig{Token: config.SecretRef{Value: "123:TOK"}, APIURL: "https://api.telegram.org"}}})
	_, err := strict.telegram.Send(context.Background(), "42", "x", payload{})
	var se *sendError
	if !errors.As(err, &se) || !se.Permanent {
		t.Fatalf("proxy must pass the egress policy: %v", err)
	}
}

func TestSettingsChannelsEndToEnd(t *testing.T) {
	e := setup(t)
	c := &capture{}
	api := httptest.NewServer(c.handler(200, `{"status":1}`))
	defer api.Close()
	fs := &fakeSettings{m: map[string]any{KeyNotificatorTypes: "pushover,whatsapp,traccar", KeyPushoverToken: "app", KeyPushoverUser: "default-user",
		KeyPushoverURL: api.URL, KeyWhatsappToken: "wa", KeyWhatsappPhoneID: "99", KeyWhatsappTemplate: "alert", KeyWhatsappURL: api.URL,
		KeyTraccarKey: "rk", KeyTraccarURL: api.URL}}
	d := e.s.d
	d.Settings = fs
	s := NewService(d)
	chans, _ := s.Channels(asAdmin(e.ta))
	state := map[string]ChannelInfo{}
	for _, ci := range chans {
		state[ci.Channel] = ci
	}
	if !state[ChannelPushover].Enabled || !state[ChannelPushover].Configured || !state[ChannelWhatsapp].Configured ||
		state[ChannelFirebase].Enabled || state[ChannelFirebase].Configured {
		t.Fatalf("channel state: %+v", state)
	}
	if b, _ := json.Marshal(chans); strings.Contains(string(b), `"app"`) || strings.Contains(string(b), `"rk"`) {
		t.Fatal("secrets leaked in channel listing")
	}
	if _, err := s.Create(asAdmin(e.ta), NotificationInput{Type: Some("deviceOnline"), Channels: Some([]string{"firebase"})}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("unlisted firebase: %v", err)
	}
	n, err := s.Create(asAdmin(e.ta), NotificationInput{Type: Some("deviceOnline"), Always: Some(true),
		Channels: Some([]string{"pushover", "whatsapp", "traccar"})})
	if err != nil {
		t.Fatal(err)
	}
	e.users.mu.Lock()
	u := e.users.users[e.u1.ID]
	u.Attributes = map[string]any{"pushoverUserKey": "budi-key", "notificationTokens": "tokA,tokB"}
	e.users.users[e.u1.ID] = u
	e.users.mu.Unlock()
	e.users.link(n.ID, e.u1.ID)
	cnt, err := s.ProcessEvent(context.Background(), e.event(contracts.EventDeviceOnline, nil))
	if err != nil || cnt != 3 {
		t.Fatalf("deliveries: %d %v", cnt, err)
	}
	ds := e.deliveries(t, auth.WithPrincipal(context.Background(), pgtest.Admin(e.ta)), DeliveryFilter{Status: StatusSent})
	if len(ds) != 3 {
		t.Fatalf("sent: %+v", ds)
	}
	joined := strings.Join(c.bods, "\n")
	if !strings.Contains(joined, `"user":"budi-key"`) || !strings.Contains(joined, `"to":"62811111"`) || !strings.Contains(joined, `"registration_ids":["tokA","tokB"]`) {
		t.Fatalf("bodies: %s", joined)
	}
}
