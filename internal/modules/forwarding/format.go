package forwarding

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"trackcore/internal/core/contracts"
)

// PositionData is the JSON document posted by position forwarders
// (mirrors upstream org.traccar.forward.PositionData {position, device}).
type PositionData struct {
	Position contracts.Position   `json:"position"`
	Device   contracts.DeviceInfo `json:"device"`
}

// EventData is the JSON document posted by event forwarders (mirrors
// upstream org.traccar.forward.EventData {event, position, device}).
// Geofence and maintenance objects are not embedded; their ids are on the event.
type EventData struct {
	Event    contracts.Event      `json:"event"`
	Position *contracts.Position  `json:"position,omitempty"`
	Device   contracts.DeviceInfo `json:"device"`
}

// RawData is the queue payload of raw forwarders.
type RawData struct {
	Hex string `json:"raw"`
}

// knotsPerMps converts SI speed to knots (upstream stores speed in knots).
const knotsPerMps = 1.943844492440605

// FormatURL expands the upstream URL placeholders for one position.
//
// Ported from Traccar v6.17.0 (Apache-2.0)
// src/main/java/org/traccar/forward/PositionForwarderUrl.java@45ae7321
// (formatRequest, formatSentence, calculateStatus). Semantics kept:
// {name}/{address}/{attributes} are form-URL-encoded like java.net.URLEncoder,
// times are epoch milliseconds, numbers use Java Double.toString formatting
// and {speed} is reported in knots like upstream. TrackCore extensions:
// {deviceUuid} (native device id) and {serverTime}. {deviceId} is the
// upstream-compatible numeric legacy id when known, otherwise the UUID.
func FormatURL(tmpl string, pd PositionData) (string, error) {
	p, d := pd.Position, pd.Device
	deviceID := p.DeviceID.String()
	if d.LegacyID > 0 {
		deviceID = strconv.FormatInt(d.LegacyID, 10)
	}
	status := d.Status
	if status == "" {
		status = contracts.StatusUnknown
	}
	r := strings.NewReplacer(
		"{name}", javaURLEncode(d.Name),
		"{uniqueId}", d.UniqueID,
		"{status}", status,
		"{deviceId}", deviceID,
		"{deviceUuid}", p.DeviceID.String(),
		"{protocol}", p.Protocol,
		"{deviceTime}", strconv.FormatInt(p.DeviceTime.UnixMilli(), 10),
		"{fixTime}", strconv.FormatInt(p.FixTime.UnixMilli(), 10),
		"{serverTime}", strconv.FormatInt(p.ServerTime.UnixMilli(), 10),
		"{valid}", strconv.FormatBool(p.Valid),
		"{latitude}", javaDouble(p.Latitude),
		"{longitude}", javaDouble(p.Longitude),
		"{altitude}", javaDouble(p.Altitude),
		"{speed}", javaDouble(p.Speed*knotsPerMps),
		"{course}", javaDouble(p.Course),
		"{accuracy}", javaDouble(p.Accuracy),
		"{statusCode}", statusCode(p),
	)
	out := r.Replace(tmpl)
	if p.Address != nil {
		out = strings.ReplaceAll(out, "{address}", javaURLEncode(*p.Address))
	}
	if strings.Contains(out, "{attributes}") {
		attrs := p.Attributes
		if attrs == nil {
			attrs = map[string]any{}
		}
		b, err := json.Marshal(attrs)
		if err != nil {
			return "", err
		}
		out = strings.ReplaceAll(out, "{attributes}", javaURLEncode(string(b)))
	}
	if strings.Contains(out, "{gprmc}") {
		out = strings.ReplaceAll(out, "{gprmc}", GPRMC(p))
	}
	return out, nil
}

// statusCode returns the OpenGTS status code used by upstream.
func statusCode(p contracts.Position) string {
	if _, ok := p.Attributes["alarm"]; ok {
		return "0xF841" // STATUS_PANIC_ON
	}
	if p.Speed*knotsPerMps < 1.0 {
		return "0xF020" // STATUS_LOCATION
	}
	return "0xF11C" // STATUS_MOTION_MOVING
}

// GPRMC formats an NMEA $GPRMC sentence with checksum (upstream formatSentence).
func GPRMC(p contracts.Position) string {
	t := p.FixTime.UTC()
	var b strings.Builder
	b.WriteString("$GPRMC,")
	fmt.Fprintf(&b, "%02d%02d%02d.%03d,A,", t.Hour(), t.Minute(), t.Second(), t.Nanosecond()/int(time.Millisecond))
	lat, lon := p.Latitude, p.Longitude
	hemi := func(v float64, pos, neg byte) byte {
		if v < 0 {
			return neg
		}
		return pos
	}
	alat, alon := math.Abs(lat), math.Abs(lon)
	fmt.Fprintf(&b, "%02d%07.4f,%c,", int(alat), math.Mod(alat, 1)*60, hemi(lat, 'N', 'S'))
	fmt.Fprintf(&b, "%03d%07.4f,%c,", int(alon), math.Mod(alon, 1)*60, hemi(lon, 'E', 'W'))
	fmt.Fprintf(&b, "%.2f,%.2f,", p.Speed*knotsPerMps, p.Course)
	fmt.Fprintf(&b, "%02d%02d%02d,,", t.Day(), int(t.Month()), t.Year()%100)
	s := b.String()
	var x byte
	for i := 1; i < len(s); i++ {
		x ^= s[i]
	}
	return s + fmt.Sprintf("*%02X", x)
}

// javaDouble mimics java.lang.Double.toString for the value ranges seen in
// positions: plain decimal with at least one fraction digit inside
// [1e-3, 1e7), otherwise computerized scientific notation ("1.0E7").
func javaDouble(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "Infinity"
	case math.IsInf(v, -1):
		return "-Infinity"
	case v == 0:
		if math.Signbit(v) {
			return "-0.0"
		}
		return "0.0"
	}
	a := math.Abs(v)
	if a >= 1e-3 && a < 1e7 {
		s := strconv.FormatFloat(v, 'f', -1, 64)
		if !strings.Contains(s, ".") {
			s += ".0"
		}
		return s
	}
	s := strconv.FormatFloat(v, 'E', -1, 64) // e.g. 1E+07, 1.5E-04
	mant, exp, _ := strings.Cut(s, "E")
	if !strings.Contains(mant, ".") {
		mant += ".0"
	}
	e, _ := strconv.Atoi(exp)
	return mant + "E" + strconv.Itoa(e)
}

// javaURLEncode mimics java.net.URLEncoder.encode(s, UTF_8):
// alphanumerics and ".-*_" are kept, space becomes '+', everything else is
// percent-encoded UTF-8 with upper-case hex.
func javaURLEncode(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '-', c == '*', c == '_':
			b.WriteByte(c)
		case c == ' ':
			b.WriteByte('+')
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String()
}
