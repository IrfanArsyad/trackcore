package notifications

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
)

func TestDefaultTemplatesCoverEveryTypeAndLanguage(t *testing.T) {
	r := &renderer{}
	for _, lang := range Languages {
		for _, typ := range TemplateTypes() {
			d := sampleData(typ)
			d.Language = lang
			msg, err := r.Render(uuid.Nil, d)
			if err != nil {
				t.Fatalf("%s/%s: %v", typ, lang, err)
			}
			if msg.Subject == "" || msg.Subject == typ || msg.Digest == "" || msg.Digest == typ || !strings.Contains(msg.Body, "<html>") {
				t.Fatalf("%s/%s: missing default template: %+v", typ, lang, msg)
			}
			if _, ok := DefaultTemplate(typ, lang); !ok {
				t.Fatalf("%s/%s: DefaultTemplate source missing", typ, lang)
			}
		}
	}
	// Indonesian is really translated
	d := sampleData(contracts.EventDeviceOnline)
	d.Language = "id"
	msg, _ := r.Render(uuid.Nil, d)
	if !strings.Contains(msg.Digest, "pada") || !strings.Contains(msg.Body, "Perangkat") {
		t.Fatalf("id template: %+v", msg)
	}
	// unknown languages fall back to English; legacy "in" maps to Indonesian
	d.Language = "xx"
	if msg, _ := r.Render(uuid.Nil, d); !strings.Contains(msg.Digest, " at ") {
		t.Fatalf("fallback: %+v", msg)
	}
	if normLang("in-ID") != "id" || normLang("EN_us") != "en" {
		t.Fatal("language normalization")
	}
}

func TestAlarmSubtypeNames(t *testing.T) {
	for _, lang := range Languages {
		for _, a := range contracts.AlarmTypes {
			if _, ok := alarmNames[lang][a]; !ok {
				t.Fatalf("alarm %s has no %s name", a, lang)
			}
		}
	}
	if AlarmName("sos,lowBattery", "id") != "SOS, Baterai Lemah" || AlarmName("hardBraking", "en") != "Hard Braking" {
		t.Fatalf("names: %q %q", AlarmName("sos,lowBattery", "id"), AlarmName("hardBraking", "en"))
	}
	if AlarmName("vendorSpecific", "en") != "vendorSpecific" {
		t.Fatal("unknown alarm must be verbatim")
	}
	r := &renderer{}
	d := sampleData(contracts.EventAlarm)
	d.Alarm = AlarmName("fallDown", "en")
	msg, _ := r.Render(uuid.Nil, d)
	if msg.Digest != "Sample alarm: Fall Down at 2026-01-02 03:04:05" {
		t.Fatalf("alarm digest: %q", msg.Digest)
	}
}

func TestOverridesPrecedenceAndEscaping(t *testing.T) {
	tenant := uuid.New()
	overrides := map[string]TemplateInput{
		"alarm.sos|en": {Subject: "SOS from {{.Device.Name}}", Digest: "HELP {{.Device.Name}}"},
		"alarm|en":     {Subject: "Alarm {{.Alarm}}", Digest: "alarm digest", Body: "<p>{{.Digest}} {{.Device.Name}}</p>"},
	}
	r := &renderer{load: func(tn uuid.UUID, typ, lang string) (*TemplateInput, time.Time, error) {
		if tn != tenant {
			return nil, time.Time{}, nil
		}
		if in, ok := overrides[typ+"|"+lang]; ok {
			return &in, time.Unix(1, 0), nil
		}
		return nil, time.Time{}, nil
	}}
	d := sampleData(contracts.EventAlarm)
	d.Device.Name = `<script>x</script>`
	msg, err := r.Render(tenant, d)
	if err != nil || msg.Subject != "SOS from <script>x</script>" {
		t.Fatalf("subtype override: %+v %v", msg, err)
	}
	if strings.Contains(msg.Body, "<script>") || !strings.Contains(msg.Body, "&lt;script&gt;") {
		t.Fatalf("default body must escape: %s", msg.Body)
	}
	d = sampleData(contracts.EventAlarm)
	d.Event.Attributes["alarm"] = "tow"
	d.Device.Name = `A&B`
	msg, _ = r.Render(tenant, d)
	if msg.Subject != "Alarm SOS" || msg.Body != "<p>alarm digest A&amp;B</p>" {
		t.Fatalf("type override: %+v", msg)
	}
	// other tenants use defaults
	msg, _ = r.Render(uuid.New(), sampleData(contracts.EventAlarm))
	if msg.Subject != "Sample: alarm!" {
		t.Fatalf("other tenant: %+v", msg)
	}
	// subjects are single-line (mail header safety)
	r2 := &renderer{load: func(uuid.UUID, string, string) (*TemplateInput, time.Time, error) {
		return &TemplateInput{Subject: "a\r\nBcc: evil@example.com", Digest: "d"}, time.Unix(2, 0), nil
	}}
	msg, _ = r2.Render(tenant, sampleData(contracts.EventDeviceOnline))
	if strings.ContainsAny(msg.Subject, "\r\n") {
		t.Fatalf("subject not single line: %q", msg.Subject)
	}
}

func TestTemplateValidation(t *testing.T) {
	bad := map[string]TemplateInput{
		"empty":      {Subject: "", Digest: "x"},
		"parse":      {Subject: "{{.Device.Name", Digest: "x"},
		"exec field": {Subject: "{{.Nope}}", Digest: "x"},
		"html parse": {Subject: "s", Digest: "d", Body: "{{if}}"},
		"too large":  {Subject: strings.Repeat("x", maxSubject+1), Digest: "d"},
		"func":       {Subject: `{{call .Device.Name}}`, Digest: "d"},
		"recursion":  {Subject: `{{define "a"}}{{template "a" .}}{{end}}{{template "a" .}}`, Digest: "d"},
		"output":     {Subject: "s", Digest: strings.Repeat("{{.Device.UniqueID}}", 400)},
	}
	for name, in := range bad {
		if err := ValidateTemplate(contracts.EventDeviceOnline, in); err == nil {
			t.Fatalf("%s: expected validation error", name)
		}
	}
	if err := ValidateTemplate("alarm.sos", TemplateInput{Subject: "{{.Device.Name}} {{.Alarm}}", Digest: "{{attr .Event.Attributes \"alarm\"}}",
		Body: "<b>{{.Digest}}</b>"}); err != nil {
		t.Fatalf("valid template rejected: %v", err)
	}
	if !validTemplateType("alarm.sos") || validTemplateType("alarm.nuke") || validTemplateType("bogus") || !validTemplateType(TypeTest) {
		t.Fatal("template type validation")
	}
}

func TestFormatting(t *testing.T) {
	if formatSpeed(10, "kmh") != "36.0 km/h" || formatSpeed(10, "mph") != "22.4 mph" || formatSpeed(10, "kn") != "19.4 kn" {
		t.Fatal("speed units")
	}
	u := contracts.UserInfo{Preferences: map[string]any{"timezone": "Asia/Jakarta", "language": "id-ID", "speedUnit": "mph"}}
	loc, tz := userLocation(u)
	if tz != "Asia/Jakarta" || formatTime(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), loc) != "2026-01-01 07:00:00" {
		t.Fatal("timezone")
	}
	if userLanguage(u, "en") != "id" || userSpeedUnit(u) != "mph" {
		t.Fatal("preferences")
	}
	if userLanguage(contracts.UserInfo{}, "id") != "id" {
		t.Fatal("default language")
	}
}

// The media digest names the kind the device sent (media event attribute
// "media" = image|video|audio, upstream MediaEventHandler) in the language.
func TestMediaDigestNamesKind(t *testing.T) {
	r := &renderer{}
	for _, c := range []struct{ kind, lang, want string }{
		{"image", "id", "Sample mengirim foto pada 2026-01-02 03:04:05"},
		{"audio", "id", "Sample mengirim rekaman suara pada 2026-01-02 03:04:05"},
		{"video", "en", "Sample has sent a video at 2026-01-02 03:04:05"},
		{"", "en", "Sample has sent media at 2026-01-02 03:04:05"},
	} {
		d := sampleData(contracts.EventMedia)
		d.Language = c.lang
		d.Event.Attributes = map[string]any{"media": c.kind, "file": "x.jpg"}
		msg, err := r.Render(uuid.Nil, d)
		if err != nil || msg.Digest != c.want {
			t.Fatalf("%s/%s: %q %v", c.kind, c.lang, msg.Digest, err)
		}
	}
}
