package notifications

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	htmltemplate "html/template"
	"sort"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
)

//go:embed templates/*.tmpl
var templateFS embed.FS

// Languages with embedded default templates.
var Languages = []string{"en", "id"}

// TemplateTypes are the types with default templates: every event type
// plus the synthetic test notification.
func TemplateTypes() []string { return append(append([]string{}, contracts.EventTypes...), TypeTest) }

// TemplateData is the data model available to templates.
type TemplateData struct {
	Event        contracts.Event
	Device       contracts.DeviceInfo
	Position     *contracts.Position
	Geofence     *contracts.GeofenceInfo
	Maintenance  *contracts.MaintenanceInfo
	Driver       *contracts.DriverInfo
	User         contracts.UserInfo
	Notification *Notification
	Language     string
	Timezone     string
	// Precomputed, localized values.
	Time            string // event time in the recipient's timezone
	LastUpdate      string // device last update in the recipient's timezone
	Speed           string // position speed in the recipient's unit
	Alarm           string // localized alarm name
	GeofenceName    string
	MaintenanceName string
	DriverName      string // driver name or reported driverUniqueId
	Point           string // address or "lat°, lon°"
	Link            string // web link to the event
	WebURL          string
	// Rendered subject/digest, available to the body template.
	Subject string
	Digest  string
}

// Message is a rendered notification.
type Message struct {
	Subject string
	Digest  string
	Body    string
}

// Limits for templates and rendered output.
const (
	maxSubject     = 2000
	maxDigest      = 4000
	maxBody        = 64 << 10
	maxRenderBytes = 128 << 10
)

var funcs = template.FuncMap{
	"attr": func(m map[string]any, key string) string {
		if m == nil {
			return ""
		}
		switch v := m[key].(type) {
		case nil:
			return ""
		case string:
			return v
		default:
			return fmt.Sprint(v)
		}
	},
	"upper": strings.ToUpper,
	"lower": strings.ToLower,
}

type langTemplates struct {
	text *template.Template
	html *htmltemplate.Template
}

var (
	defaultsOnce sync.Once
	defaults     map[string]langTemplates
	defaultsErr  error
)

func loadDefaults() (map[string]langTemplates, error) {
	defaultsOnce.Do(func() {
		defaults = map[string]langTemplates{}
		for _, lang := range Languages {
			b, err := templateFS.ReadFile("templates/" + lang + ".tmpl")
			if err != nil {
				defaultsErr = err
				return
			}
			tt, err := template.New(lang).Funcs(funcs).Option("missingkey=zero").Parse(string(b))
			if err != nil {
				defaultsErr = fmt.Errorf("default templates %s: %w", lang, err)
				return
			}
			ht, err := htmltemplate.New(lang).Funcs(htmltemplate.FuncMap(funcs)).Parse(string(b))
			if err != nil {
				defaultsErr = fmt.Errorf("default templates %s (html): %w", lang, err)
				return
			}
			defaults[lang] = langTemplates{text: tt, html: ht}
		}
	})
	return defaults, defaultsErr
}

// DefaultTemplate returns the embedded subject/digest/body sources of a type.
func DefaultTemplate(typ, lang string) (TemplateInput, bool) {
	b, err := templateFS.ReadFile("templates/" + normLang(lang) + ".tmpl")
	if err != nil {
		return TemplateInput{}, false
	}
	src := string(b)
	extract := func(name string) (string, bool) {
		start := `{{define "` + name + `"}}`
		i := strings.Index(src, start)
		if i < 0 {
			return "", false
		}
		rest := src[i+len(start):]
		depth, j := 0, 0
		for j < len(rest) {
			switch {
			case strings.HasPrefix(rest[j:], "{{end}}") && depth == 0:
				return rest[:j], true
			case strings.HasPrefix(rest[j:], "{{end}}"):
				depth--
				j += 7
				continue
			case strings.HasPrefix(rest[j:], "{{if ") || strings.HasPrefix(rest[j:], "{{range ") || strings.HasPrefix(rest[j:], "{{with "):
				depth++
			}
			j++
		}
		return "", false
	}
	sub, ok1 := extract(typ + ".subject")
	dig, ok2 := extract(typ + ".digest")
	body, _ := extract("body")
	return TemplateInput{Subject: sub, Digest: dig, Body: body}, ok1 && ok2
}

func normLang(l string) string {
	l = strings.ToLower(strings.TrimSpace(l))
	if i := strings.IndexAny(l, "-_"); i > 0 {
		l = l[:i]
	}
	if l == "in" {
		l = "id" // legacy Java code for Indonesian
	}
	for _, x := range Languages {
		if x == l {
			return l
		}
	}
	return "en"
}

// limitedWriter fails once more than n bytes are written.
type limitedWriter struct {
	buf bytes.Buffer
	n   int
}

var errTooLong = errors.New("rendered template too large")

func (w *limitedWriter) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > w.n {
		return 0, errTooLong
	}
	return w.buf.Write(p)
}

func execText(t *template.Template, name string, data any, max int) (string, error) {
	w := &limitedWriter{n: max}
	var err error
	if name == "" {
		err = t.Execute(w, data)
	} else {
		err = t.ExecuteTemplate(w, name, data)
	}
	return strings.TrimSpace(w.buf.String()), err
}

func execHTML(t *htmltemplate.Template, name string, data any) (string, error) {
	w := &limitedWriter{n: maxRenderBytes}
	var err error
	if name == "" {
		err = t.Execute(w, data)
	} else {
		err = t.ExecuteTemplate(w, name, data)
	}
	return w.buf.String(), err
}

// singleLine removes line breaks (subjects end up in mail headers).
func singleLine(s string) string {
	s = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ", "\t", " ").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

// compiled is a parsed tenant override.
type compiled struct {
	subject, digest *template.Template
	body            *htmltemplate.Template // nil = default layout
	updated         time.Time
}

// compile parses and validates override sources.
func compile(in TemplateInput) (*compiled, error) {
	if len(in.Subject) > maxSubject || len(in.Digest) > maxDigest || len(in.Body) > maxBody {
		return nil, errors.New("template too large")
	}
	if strings.TrimSpace(in.Subject) == "" || strings.TrimSpace(in.Digest) == "" {
		return nil, errors.New("subject and digest are required")
	}
	c := &compiled{}
	var err error
	if c.subject, err = template.New("subject").Funcs(funcs).Option("missingkey=zero").Parse(in.Subject); err != nil {
		return nil, fmt.Errorf("subject: %w", err)
	}
	if c.digest, err = template.New("digest").Funcs(funcs).Option("missingkey=zero").Parse(in.Digest); err != nil {
		return nil, fmt.Errorf("digest: %w", err)
	}
	if strings.TrimSpace(in.Body) != "" {
		if c.body, err = htmltemplate.New("body").Funcs(htmltemplate.FuncMap(funcs)).Parse(in.Body); err != nil {
			return nil, fmt.Errorf("body: %w", err)
		}
	}
	return c, nil
}

// renderer renders messages with tenant overrides and embedded defaults.
type renderer struct {
	mu    sync.Mutex
	cache map[string]*compiled // tenant|type|lang
	load  func(tenant uuid.UUID, typ, lang string) (*TemplateInput, time.Time, error)
}

func (r *renderer) override(tenant uuid.UUID, typ, lang string) (*compiled, error) {
	if r.load == nil || tenant == uuid.Nil {
		return nil, nil
	}
	in, updated, err := r.load(tenant, typ, lang)
	if err != nil || in == nil {
		return nil, err
	}
	key := tenant.String() + "|" + typ + "|" + lang
	r.mu.Lock()
	if c, ok := r.cache[key]; ok && c.updated.Equal(updated) {
		r.mu.Unlock()
		return c, nil
	}
	r.mu.Unlock()
	c, err := compile(*in)
	if err != nil {
		return nil, err
	}
	c.updated = updated
	r.mu.Lock()
	if r.cache == nil || len(r.cache) > 2000 {
		r.cache = map[string]*compiled{}
	}
	r.cache[key] = c
	r.mu.Unlock()
	return c, nil
}

func (r *renderer) invalidate() {
	r.mu.Lock()
	r.cache = nil
	r.mu.Unlock()
}

// Render produces the message for data.Event.Type in data.Language.
// Precedence: tenant "alarm.<subtype>" override, tenant type override,
// embedded default of the language, embedded English default, and finally
// the bare type name (upstream fallback when no template exists).
func (r *renderer) Render(tenant uuid.UUID, data *TemplateData) (Message, error) {
	typ := data.Event.Type
	lang := normLang(data.Language)
	data.Language = lang
	var ov *compiled
	var err error
	if typ == contracts.EventAlarm {
		if a, _ := data.Event.Attributes["alarm"].(string); a != "" {
			if ov, err = r.override(tenant, "alarm."+a, lang); err != nil {
				return Message{}, err
			}
		}
	}
	if ov == nil {
		if ov, err = r.override(tenant, typ, lang); err != nil {
			return Message{}, err
		}
	}
	defs, err := loadDefaults()
	if err != nil {
		return Message{}, err
	}
	lt, ok := defs[lang]
	if !ok {
		lt = defs["en"]
	}
	var msg Message
	if ov != nil {
		if msg.Subject, err = execText(ov.subject, "", data, maxSubject); err != nil {
			return Message{}, err
		}
		if msg.Digest, err = execText(ov.digest, "", data, maxDigest); err != nil {
			return Message{}, err
		}
	} else if lt.text.Lookup(typ+".subject") != nil {
		if msg.Subject, err = execText(lt.text, typ+".subject", data, maxSubject); err != nil {
			return Message{}, err
		}
		if msg.Digest, err = execText(lt.text, typ+".digest", data, maxDigest); err != nil {
			return Message{}, err
		}
	} else {
		msg.Subject, msg.Digest = typ, typ
	}
	msg.Subject = singleLine(msg.Subject)
	data.Subject, data.Digest = msg.Subject, msg.Digest
	if ov != nil && ov.body != nil {
		msg.Body, err = execHTML(ov.body, "", data)
	} else {
		msg.Body, err = execHTML(lt.html, "body", data)
	}
	return msg, err
}

// sampleData is used to validate templates before saving them.
func sampleData(typ string) *TemplateData {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	pos := &contracts.Position{ID: 1, FixTime: now, Latitude: -6.2, Longitude: 106.8, Speed: 25, Valid: true, Attributes: map[string]any{}}
	return &TemplateData{
		Event:    contracts.Event{ID: uuid.New(), Type: typ, EventTime: now, Attributes: map[string]any{"alarm": "sos", "result": "OK"}},
		Device:   contracts.DeviceInfo{ID: uuid.New(), Name: "Sample", UniqueID: "123456789012345", Attributes: map[string]any{}},
		Position: pos, Geofence: &contracts.GeofenceInfo{Name: "Depot"}, Maintenance: &contracts.MaintenanceInfo{Name: "Oil"},
		Driver: &contracts.DriverInfo{Name: "Driver"}, User: contracts.UserInfo{Name: "User", Attributes: map[string]any{}, Preferences: map[string]any{}},
		Notification: &Notification{Attributes: map[string]any{}}, Language: "en", Timezone: "UTC", Time: "2026-01-02 03:04:05",
		LastUpdate: "2026-01-02 03:04:05", Speed: "90.0 km/h", Alarm: "SOS", GeofenceName: "Depot", MaintenanceName: "Oil",
		DriverName: "Driver", Point: "-6.20000°, 106.80000°", Link: "https://example.com/event/1", WebURL: "https://example.com",
	}
}

// ValidateTemplate compiles and test-renders override sources.
func ValidateTemplate(typ string, in TemplateInput) error {
	if _, err := compile(in); err != nil {
		return err
	}
	r := &renderer{load: func(uuid.UUID, string, string) (*TemplateInput, time.Time, error) { return &in, time.Time{}, nil }}
	base := typ
	if i := strings.IndexByte(typ, '.'); i > 0 {
		base = typ[:i]
	}
	_, err := r.Render(uuid.New(), sampleData(base))
	return err
}

// validTemplateType accepts event types, "test" and "alarm.<subtype>".
func validTemplateType(t string) bool {
	if t == TypeTest || knownEventType(t) {
		return true
	}
	if strings.HasPrefix(t, contracts.EventAlarm+".") {
		return knownAlarm(strings.TrimPrefix(t, contracts.EventAlarm+"."))
	}
	return false
}

// sortedTypes returns template types sorted for listings.
func sortedTypes() []string {
	out := TemplateTypes()
	sort.Strings(out)
	return out
}
