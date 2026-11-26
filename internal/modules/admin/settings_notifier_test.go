package admin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// Keys and secret flags read by the notifications module
// (internal/modules/notifications SettingKeys); kept in sync here because
// modules must not import each other outside tests of the wiring layer.
var notifierKeys = map[string]bool{
	"notificator.types": false, "notificator.pushover.user": false, "notificator.pushover.token": true,
	"notificator.pushover.url": false, "notificator.firebase.serviceAccount": true, "notificator.firebase.mode": false,
	"notificator.firebase.url": false, "notificator.traccar.key": true, "notificator.traccar.url": false,
	"notificator.whatsapp.token": true, "notificator.whatsapp.phoneNumberId": false, "notificator.whatsapp.templateName": false,
	"notificator.whatsapp.templateLanguage": false, "notificator.whatsapp.url": false, "notificator.telegram.proxy.url": true,
	"sms.aws.access": false, "sms.aws.secret": true, "sms.aws.region": false, "sms.aws.endpoint": false,
}

func TestNotifierSettingsSchema(t *testing.T) {
	e := newEnv(t, nil)
	defs, err := e.m.Settings.Schema(serverAdmin(e.ta))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]SettingDef{}
	for _, d := range defs {
		got[d.Key] = d
	}
	for k, secret := range notifierKeys {
		d, ok := got[k]
		if !ok {
			t.Fatalf("schema misses %s", k)
		}
		if d.Secret != secret || d.Scope != ScopeAdmin || d.Group != "notifications" {
			t.Fatalf("%s: secret=%v scope=%s group=%s", k, d.Secret, d.Scope, d.Group)
		}
	}
	// secrets never reach the unauthenticated server info
	pub, err := e.m.Settings.PublicSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for k := range notifierKeys {
		if _, ok := pub[k]; ok {
			t.Fatalf("%s exposed publicly", k)
		}
	}
	// validation
	invalid := map[string]json.RawMessage{
		"notificator.pushover.url":              raw(`"ftp://x"`),
		"notificator.firebase.mode":             raw(`"push"`),
		"notificator.firebase.serviceAccount":   raw(`"{not json"`),
		"notificator.telegram.proxy.url":        raw(`"file:///etc/passwd"`),
		"notificator.whatsapp.templateLanguage": raw(`"English!"`),
		"sms.aws.secret":                        raw(`42`),
	}
	_, err = e.m.Settings.Update(serverAdmin(e.ta), invalid)
	var he *httpx.Error
	if !errors.As(err, &he) || he.Code != "validation_failed" {
		t.Fatalf("want validation error, got %v", err)
	}
	if fields, _ := he.Details.([]httpx.FieldError); len(fields) != len(invalid) {
		t.Fatalf("want %d field errors, got %+v", len(invalid), he.Details)
	}
}

func TestNotifierSecretsWriteOnlyAndRedacted(t *testing.T) {
	e := newEnv(t, nil)
	s := e.m.Settings
	sa := serverAdmin(e.ta)
	ctx := context.Background()
	const token, awsSecret, proxy = "po-token-123456", "aws-SECRET-abcdef", "http://user:pw@proxy.lan:3128"
	account := `{"type":"service_account","project_id":"demo","private_key":"-----BEGIN PRIVATE KEY-----\nMIIB\n-----END PRIVATE KEY-----\n"}`
	view, err := s.Update(sa, map[string]json.RawMessage{
		"notificator.pushover.token":          raw(`"` + token + `"`),
		"notificator.pushover.user":           raw(`"user-key"`),
		"notificator.types":                   raw(`"pushover,firebase"`),
		"notificator.firebase.serviceAccount": raw(account), // object form
		"notificator.telegram.proxy.url":      raw(`"` + proxy + `"`),
		"sms.aws.secret":                      raw(`"` + awsSecret + `"`),
		"sms.aws.region":                      raw(`"ap-southeast-3"`),
	})
	if err != nil {
		t.Fatal(err)
	}
	// API view: secrets masked, plain values shown
	for k, want := range map[string]any{"notificator.pushover.token": SecretSetMarker, "notificator.firebase.serviceAccount": SecretSetMarker,
		"notificator.telegram.proxy.url": SecretSetMarker, "sms.aws.secret": SecretSetMarker, "notificator.traccar.key": "",
		"notificator.pushover.user": "user-key", "sms.aws.region": "ap-southeast-3", "notificator.types": "pushover,firebase"} {
		if view.Values[k] != want {
			t.Fatalf("view %s = %v, want %v", k, view.Values[k], want)
		}
	}
	b, _ := json.Marshal(view)
	for _, leak := range []string{token, awsSecret, "pw@proxy", "PRIVATE KEY"} {
		if strings.Contains(string(b), leak) {
			t.Fatalf("secret %q in admin view", leak)
		}
	}
	got, err := s.View(sa)
	if err != nil || got.Values["sms.aws.secret"] != SecretSetMarker {
		t.Fatalf("GET view: %v %v", got.Values["sms.aws.secret"], err)
	}
	// server-side modules read the real values
	var v string
	if ok, err := s.Get(ctx, "notificator.pushover.token", &v); !ok || err != nil || v != token {
		t.Fatalf("Get token: %q %v", v, err)
	}
	var acct map[string]any
	if ok, _ := s.Get(ctx, "notificator.firebase.serviceAccount", &acct); !ok || acct["project_id"] != "demo" {
		t.Fatalf("Get service account: %v", acct)
	}
	all, _ := s.All(ctx)
	if all["sms.aws.secret"] != awsSecret || all["notificator.telegram.proxy.url"] != proxy {
		t.Fatalf("All: %v %v", all["sms.aws.secret"], all["notificator.telegram.proxy.url"])
	}
	// round trip of the masked GET value keeps the stored secret
	if _, err := s.Update(sa, map[string]json.RawMessage{"sms.aws.secret": raw(`"set"`), "sms.aws.region": raw(`"us-east-1"`)}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.Get(ctx, "sms.aws.secret", &v); !ok || v != awsSecret {
		t.Fatalf("masked round trip overwrote secret: %q", v)
	}
	// string form of the service account, then reset clears it
	if _, err := s.Update(sa, map[string]json.RawMessage{"notificator.firebase.serviceAccount": raw(`"{\"type\":\"service_account\"}"`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(sa, map[string]json.RawMessage{"notificator.pushover.token": raw(`null`)}); err != nil {
		t.Fatal(err)
	}
	if view, _ := s.View(sa); view.Values["notificator.pushover.token"] != "" {
		t.Fatalf("reset secret still shown as %v", view.Values["notificator.pushover.token"])
	}
	// audit: secret values redacted, plain values kept
	var details []string
	err = e.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT object_id, details::text FROM audit_log WHERE action='settings.update' ORDER BY id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k, d string
			if err := rows.Scan(&k, &d); err != nil {
				return err
			}
			details = append(details, k+" "+d)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(details, "\n")
	for _, leak := range []string{token, awsSecret, "pw@proxy", "PRIVATE KEY", "service_account"} {
		if strings.Contains(joined, leak) {
			t.Fatalf("secret %q in audit log:\n%s", leak, joined)
		}
	}
	if !strings.Contains(joined, `[REDACTED]`) || !strings.Contains(joined, "ap-southeast-3") {
		t.Fatalf("audit details:\n%s", joined)
	}
	// authorization unchanged: tenant admin cannot read or write notifier settings
	if _, err := s.View(tenantAdmin(e.ta)); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("tenant admin view: %v", err)
	}
	if _, err := s.Update(tenantAdmin(e.ta), map[string]json.RawMessage{"sms.aws.secret": raw(`"x"`)}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("tenant admin update: %v", err)
	}
}
