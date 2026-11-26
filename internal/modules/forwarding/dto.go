package forwarding

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/egress"
	"trackcore/internal/core/httpx"
)

// Optional distinguishes "absent" from "null" in partial updates.
type Optional[T any] struct {
	Set   bool
	Value *T
}

// UnmarshalJSON marks the field present; JSON null yields Value == nil.
func (o *Optional[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Value = &v
	return nil
}

func some[T any](v T) Optional[T] { return Optional[T]{Set: true, Value: &v} }

// Input is used for create (all fields) and update (present fields only).
// authSecret and signingSecret are write-only: absent keeps the stored
// value, "" or null clears it.
type Input struct {
	Name          Optional[string]         `json:"name"`
	Type          Optional[string]         `json:"type"`
	Data          Optional[string]         `json:"data"`
	URL           Optional[string]         `json:"url"`
	Address       Optional[string]         `json:"address"`
	Enabled       Optional[bool]           `json:"enabled"`
	DeviceIDs     Optional[[]uuid.UUID]    `json:"deviceIds"`
	GroupIDs      Optional[[]uuid.UUID]    `json:"groupIds"`
	EventTypes    Optional[[]string]       `json:"eventTypes"`
	AuthType      Optional[string]         `json:"authType"`
	AuthUsername  Optional[string]         `json:"authUsername"`
	AuthSecret    Optional[string]         `json:"authSecret"`
	SigningSecret Optional[string]         `json:"signingSecret"`
	TimeoutMs     Optional[int]            `json:"timeoutMs"`
	MaxQueue      Optional[int]            `json:"maxQueue"`
	Attributes    Optional[map[string]any] `json:"attributes"`
}

// Limits.
const (
	maxURLLen        = 2048
	maxSecretLen     = 4096
	maxFilterIDs     = 1000
	maxAttributes    = 16 << 10
	maxQueueCeiling  = 1_000_000
	defaultTimeoutMs = 10_000
)

func strv(o Optional[string]) string {
	if o.Value == nil {
		return ""
	}
	return strings.TrimSpace(*o.Value)
}

// apply copies present fields into f.
func (in *Input) apply(f *Forwarder) {
	if in.Name.Set {
		f.Name = strv(in.Name)
	}
	if in.Type.Set {
		f.Type = strings.ToLower(strv(in.Type))
	}
	if in.Data.Set {
		f.Data = strings.ToLower(strv(in.Data))
	}
	if in.URL.Set {
		f.URL = strv(in.URL)
	}
	if in.Address.Set {
		f.Address = strv(in.Address)
	}
	if in.Enabled.Set && in.Enabled.Value != nil {
		f.Enabled = *in.Enabled.Value
	}
	if in.DeviceIDs.Set {
		f.DeviceIDs = nil
		if in.DeviceIDs.Value != nil {
			f.DeviceIDs = *in.DeviceIDs.Value
		}
	}
	if in.GroupIDs.Set {
		f.GroupIDs = nil
		if in.GroupIDs.Value != nil {
			f.GroupIDs = *in.GroupIDs.Value
		}
	}
	if in.EventTypes.Set {
		f.EventTypes = nil
		if in.EventTypes.Value != nil {
			f.EventTypes = *in.EventTypes.Value
		}
	}
	if in.AuthType.Set {
		f.AuthType = strings.ToLower(strv(in.AuthType))
	}
	if in.AuthUsername.Set {
		f.AuthUsername = strv(in.AuthUsername)
	}
	if in.AuthSecret.Set {
		f.AuthSecret = ""
		if in.AuthSecret.Value != nil {
			f.AuthSecret = *in.AuthSecret.Value
		}
	}
	if in.SigningSecret.Set {
		f.SigningSecret = ""
		if in.SigningSecret.Value != nil {
			f.SigningSecret = *in.SigningSecret.Value
		}
	}
	if in.TimeoutMs.Set && in.TimeoutMs.Value != nil {
		f.TimeoutMs = *in.TimeoutMs.Value
	}
	if in.MaxQueue.Set && in.MaxQueue.Value != nil {
		f.MaxQueue = *in.MaxQueue.Value
	}
	if in.Attributes.Set {
		f.Attributes = map[string]any{}
		if in.Attributes.Value != nil {
			f.Attributes = *in.Attributes.Value
		}
	}
}

var headerName = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*+.^_` + "`" + `|~-]{1,128}$`)

// forbiddenHeaders may not be overridden by static header auth.
var forbiddenHeaders = map[string]bool{"host": true, "content-length": true, "transfer-encoding": true,
	"connection": true, "x-trackcore-signature": true, "x-trackcore-event-id": true}

// ParseHeaderLines parses upstream forward.header syntax: one "Name: value"
// per line (\n or \r\n separated). Ported from Traccar v6.17.0 (Apache-2.0)
// src/main/java/org/traccar/forward/PositionForwarderUrl.java@45ae7321
// (header.split("\\r?\\n") then split(":", 2)), with validation added.
func ParseHeaderLines(s string) ([][2]string, error) {
	var out [][2]string
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if !ok || !headerName.MatchString(name) {
			return nil, httpx.Invalid("authSecret", "each header line must be \"Name: value\"")
		}
		if forbiddenHeaders[strings.ToLower(name)] {
			return nil, httpx.Invalid("authSecret", "header "+name+" cannot be overridden")
		}
		if strings.ContainsAny(value, "\r\n\x00") {
			return nil, httpx.Invalid("authSecret", "invalid header value")
		}
		out = append(out, [2]string{name, value})
	}
	return out, nil
}

// validate checks a fully-applied forwarder against the egress policy.
func validate(f *Forwarder, pol egress.Policy) error {
	var v httpx.Validation
	v.Check(f.Name != "" && utf8.RuneCountInString(f.Name) <= 200, "name", "required, at most 200 characters")
	switch f.Type {
	case TypeJSON:
		v.Check(f.Data == DataPositions || f.Data == DataEvents, "data", "json forwarders support positions or events")
	case TypeURL:
		v.Check(f.Data == DataPositions, "data", "url forwarders support positions only")
	case TypeTCP, TypeUDP:
		v.Check(f.Data == DataRaw, "data", "tcp/udp forwarders support raw only")
	default:
		v.Add("type", "must be json, url, tcp or udp")
	}
	switch f.Type {
	case TypeJSON, TypeURL:
		if f.URL == "" || len(f.URL) > maxURLLen {
			v.Add("url", "required, at most 2048 characters")
		} else if _, err := pol.ValidateURL(probeURL(f.URL)); err != nil {
			v.Add("url", "destination not allowed: "+err.Error())
		}
		v.Check(f.Address == "", "address", "only used by tcp/udp forwarders")
	case TypeTCP, TypeUDP:
		if err := validateAddress(f.Address, pol); err != nil {
			v.Add("address", err.Error())
		}
		v.Check(f.URL == "", "url", "only used by json/url forwarders")
		v.Check(f.AuthType == AuthNone, "authType", "raw forwarders do not support authentication")
		v.Check(f.SigningSecret == "", "signingSecret", "raw forwarders do not support signing")
	}
	switch f.AuthType {
	case AuthNone:
		v.Check(f.AuthSecret == "", "authSecret", "must be empty when authType is none")
	case AuthHeader:
		if f.AuthSecret == "" {
			v.Add("authSecret", "header lines required")
		} else if _, err := ParseHeaderLines(f.AuthSecret); err != nil {
			return err
		}
	case AuthBasic:
		v.Check(f.AuthUsername != "" && !strings.Contains(f.AuthUsername, ":"), "authUsername", "required, must not contain ':'")
		v.Check(f.AuthSecret != "", "authSecret", "password required")
	case AuthBearer:
		v.Check(f.AuthSecret != "" && !strings.ContainsAny(f.AuthSecret, "\r\n"), "authSecret", "token required")
	default:
		v.Add("authType", "must be none, header, basic or bearer")
	}
	v.Check(len(f.AuthSecret) <= maxSecretLen, "authSecret", "too long")
	v.Check(len(f.SigningSecret) <= maxSecretLen, "signingSecret", "too long")
	v.Check(f.SigningSecret == "" || len(f.SigningSecret) >= 16, "signingSecret", "at least 16 characters")
	v.Check(f.TimeoutMs >= 100 && f.TimeoutMs <= 60000, "timeoutMs", "must be 100..60000")
	v.Check(f.MaxQueue >= 1 && f.MaxQueue <= maxQueueCeiling, "maxQueue", "must be 1..1000000")
	v.Check(len(f.DeviceIDs) <= maxFilterIDs, "deviceIds", "too many")
	v.Check(len(f.GroupIDs) <= maxFilterIDs, "groupIds", "too many")
	if len(f.EventTypes) > 0 {
		v.Check(f.Data == DataEvents, "eventTypes", "only valid for event forwarders")
		for _, t := range f.EventTypes {
			if !knownEventType(t) {
				v.Addf("eventTypes", "unknown event type %q", t)
			}
		}
	}
	if b, _ := json.Marshal(f.Attributes); len(b) > maxAttributes {
		v.Add("attributes", "too large")
	}
	return v.Err()
}

func knownEventType(t string) bool {
	for _, x := range contracts.EventTypes {
		if x == t {
			return true
		}
	}
	return false
}

// probeURL replaces placeholders with a neutral value so URL templates can
// be statically validated (scheme/host checks) before any delivery.
func probeURL(tmpl string) string {
	return placeholderRe.ReplaceAllString(tmpl, "0")
}

var placeholderRe = regexp.MustCompile(`\{[A-Za-z]+\}`)

// validateAddress checks a raw "host:port" destination with the same IP
// policy as HTTP egress (static check; dial-time check repeats it on the
// resolved addresses to defeat DNS rebinding).
func validateAddress(addr string, pol egress.Policy) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return errors.New("must be host:port")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return errors.New("port must be 1-65535")
	}
	if _, err := pol.ValidateURL("http://" + net.JoinHostPort(host, port)); err != nil {
		return fmt.Errorf("destination not allowed: %w", err)
	}
	return nil
}
