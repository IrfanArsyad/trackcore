package protocoltest

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"trackcore/internal/protocol"
)

// Check asserts a step outcome against its expectations.
func Check(t testing.TB, m protocol.Manifest, f *File, st Step, out Outcome) {
	t.Helper()
	for _, p := range Problems(m, st, out) {
		t.Error(p)
	}
}

// Problems returns assertion failures (empty = pass). Exposed for the
// differential report tool.
func Problems(m protocol.Manifest, st Step, out Outcome) []string {
	var p []string
	add := func(format string, args ...any) { p = append(p, fmt.Sprintf(format, args...)) }
	e := st.Expect
	if !errorMatches(e.Error, out.Err) {
		if e.Error == "" {
			add("unexpected error: %v", out.Err)
		} else {
			add("expected error %q, got %v", e.Error, out.Err)
		}
		return p
	}
	mode := st.mode()
	switch mode {
	case "decode", "stream", "http":
		if e.Error == "" || out.Err == nil {
			if len(out.Positions) != len(e.Positions) {
				add("positions.count: expected %d, got %d", len(e.Positions), len(out.Positions))
			} else {
				for i := range e.Positions {
					p = append(p, checkPosition(fmt.Sprintf("position[%d]", i), e.Positions[i], out.Positions[i])...)
				}
			}
		}
	}
	if e.Responses != nil {
		got := hexList(out.Responses)
		if !equalHexList(*e.Responses, got) {
			add("responses: expected %v, got %v", *e.Responses, got)
		}
	}
	if e.ResponseTexts != nil {
		var got []string
		for _, r := range out.Responses {
			got = append(got, string(r))
		}
		if !reflect.DeepEqual(nonNil(*e.ResponseTexts), nonNil(got)) {
			add("responseTexts: expected %q, got %q", *e.ResponseTexts, got)
		}
	}
	if e.Identify != nil && *e.Identify != out.Identify {
		add("identify: expected %q, got %q", *e.Identify, out.Identify)
	}
	if e.CommandResults != nil {
		if len(*e.CommandResults) != len(out.CommandResults) {
			add("commandResults.count: expected %d, got %d", len(*e.CommandResults), len(out.CommandResults))
		} else {
			for i, c := range *e.CommandResults {
				g := out.CommandResults[i]
				if c.Result != g.Result || (c.Correlation != "" && c.Correlation != g.Correlation) ||
					(c.UniqueID != "" && c.UniqueID != g.UniqueID) {
					add("commandResults[%d]: expected %+v, got %+v", i, c, g)
				}
			}
		}
	}
	if e.MediaCount != nil && *e.MediaCount != out.Media {
		add("media.count: expected %d, got %d", *e.MediaCount, out.Media)
	}
	if e.Close != nil && *e.Close != out.Close {
		add("close: expected %v, got %v", *e.Close, out.Close)
	}
	if e.AckPolicy != nil && *e.AckPolicy != AckPolicyName(out.AckPolicy) {
		add("ackPolicy: expected %s, got %s", *e.AckPolicy, AckPolicyName(out.AckPolicy))
	}
	if e.Frames != nil {
		got := hexList(out.Frames)
		if !equalHexList(*e.Frames, got) {
			add("frames: expected %v, got %v", *e.Frames, got)
		}
	}
	if e.Remainder != nil && !strings.EqualFold(*e.Remainder, hex.EncodeToString(out.Remainder)) {
		add("remainder: expected %s, got %s", *e.Remainder, hex.EncodeToString(out.Remainder))
	}
	if e.Output != nil && !strings.EqualFold(*e.Output, hex.EncodeToString(out.Output)) {
		add("output: expected %s, got %s", *e.Output, hex.EncodeToString(out.Output))
	}
	if e.OutputText != nil && *e.OutputText != string(out.Output) {
		add("outputText: expected %q, got %q", *e.OutputText, string(out.Output))
	}
	if e.HTTPStatus != 0 && e.HTTPStatus != out.HTTPStatus {
		add("httpStatus: expected %d, got %d", e.HTTPStatus, out.HTTPStatus)
	}
	if e.HTTPBody != nil && *e.HTTPBody != out.HTTPBody {
		add("httpBody: expected %q, got %q", *e.HTTPBody, out.HTTPBody)
	}
	return p
}

// AckPolicyName renders an AckPolicy.
func AckPolicyName(a protocol.AckPolicy) string {
	switch a {
	case protocol.AckImmediate:
		return "immediate"
	case protocol.AckNone:
		return "none"
	default:
		return "afterCommit"
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func errorMatches(want string, err error) bool {
	switch want {
	case "":
		return err == nil
	case "any":
		return err != nil
	case "invalid":
		return errors.Is(err, protocol.ErrInvalidFrame) || errors.Is(err, protocol.ErrChecksum)
	case "checksum":
		return errors.Is(err, protocol.ErrChecksum)
	case "toolarge":
		return errors.Is(err, protocol.ErrFrameTooLarge)
	case "needmore":
		return errors.Is(err, protocol.ErrNeedMore)
	case "unsupported":
		return errors.Is(err, protocol.ErrUnsupportedCommand)
	case "notidentified":
		return errors.Is(err, protocol.ErrNotIdentified)
	}
	return false
}

func hexList(bs [][]byte) []string {
	out := make([]string, 0, len(bs))
	for _, b := range bs {
		out = append(out, hex.EncodeToString(b))
	}
	return out
}

func equalHexList(want, got []string) bool {
	if len(want) != len(got) {
		return false
	}
	for i := range want {
		if !strings.EqualFold(want[i], got[i]) {
			return false
		}
	}
	return true
}

var (
	minFix = time.Date(1999, 1, 1, 0, 0, 0, 0, time.UTC)
	macRe  = regexp.MustCompile(`^[0-9a-fA-F]{2}(:[0-9a-fA-F]{2}){5}$`)
)

// maxSpeedMps is upstream's 869 knot sanity bound.
var maxSpeedMps = protocol.MpsFromKnots(869)

func checkPosition(path string, e PositionExpect, a protocol.Position) []string {
	var p []string
	add := func(format string, args ...any) { p = append(p, path+"."+fmt.Sprintf(format, args...)) }
	tol := e.Tolerance
	if tol == 0 {
		tol = 1e-5
	}
	mode := e.Checks
	if mode == "" {
		mode = "all"
	}
	if mode == "all" {
		if a.FixTime.IsZero() {
			add("fixTime: missing")
		} else {
			if !a.FixTime.After(minFix) {
				add("fixTime: %s not after 1999", a.FixTime)
			}
			if a.FixTime.After(time.Now().Add(25 * time.Hour)) {
				add("fixTime: %s more than 25h in the future", a.FixTime)
			}
		}
		if !(a.Latitude >= -90 && a.Latitude <= 90) {
			add("latitude: %v out of range", a.Latitude)
		}
		if !(a.Longitude >= -180 && a.Longitude <= 180) {
			add("longitude: %v out of range", a.Longitude)
		}
		if !(a.Altitude >= -12262 && a.Altitude <= 18000) {
			add("altitude: %v out of range", a.Altitude)
		}
		if !(a.Speed >= 0 && a.Speed <= maxSpeedMps+1e-9) {
			add("speed: %v m/s out of range", a.Speed)
		}
		if !(a.Course >= 0 && a.Course <= 360) {
			add("course: %v out of range", a.Course)
		}
	}
	if mode != "none" {
		if mode == "attributes" && len(a.Attributes) == 0 {
			add("attributes: empty")
		}
		p = append(p, attributeSanity(path, a)...)
	}
	if e.UniqueID != nil && *e.UniqueID != a.UniqueID {
		add("uniqueId: expected %q, got %q", *e.UniqueID, a.UniqueID)
	}
	if e.FixTime != nil {
		want, err := time.Parse(time.RFC3339Nano, *e.FixTime)
		if err != nil {
			add("fixTime: bad expectation %q", *e.FixTime)
		} else if !want.Equal(a.FixTime) {
			add("fixTime: expected %s, got %s", want.UTC().Format(time.RFC3339Nano), a.FixTime.UTC().Format(time.RFC3339Nano))
		}
	}
	if e.DeviceTime != nil {
		want, err := time.Parse(time.RFC3339Nano, *e.DeviceTime)
		if err != nil {
			add("deviceTime: bad expectation %q", *e.DeviceTime)
		} else if !want.Equal(a.DeviceTime) {
			add("deviceTime: expected %s, got %s", want.UTC().Format(time.RFC3339Nano), a.DeviceTime.UTC().Format(time.RFC3339Nano))
		}
	}
	if e.Valid != nil && *e.Valid != a.Valid {
		add("valid: expected %v, got %v", *e.Valid, a.Valid)
	}
	if e.Outdated != nil && *e.Outdated != a.Outdated {
		add("outdated: expected %v, got %v", *e.Outdated, a.Outdated)
	}
	cmp := func(name string, want *float64, got float64) {
		if want != nil && !(math.Abs(*want-got) <= tol) {
			add("%s: expected %v, got %v", name, *want, got)
		}
	}
	cmp("latitude", e.Latitude, a.Latitude)
	cmp("longitude", e.Longitude, a.Longitude)
	cmp("altitude", e.Altitude, a.Altitude)
	cmp("speed", e.Speed, a.Speed)
	if e.SpeedKnots != nil {
		got := protocol.KnotsFromMps(a.Speed)
		if !(math.Abs(*e.SpeedKnots-got) <= tol) {
			add("speedKnots: expected %v, got %v", *e.SpeedKnots, got)
		}
	}
	cmp("course", e.Course, a.Course)
	cmp("accuracy", e.Accuracy, a.Accuracy)
	for k, want := range e.Attributes {
		got, ok := a.Attributes[k]
		if want == nil {
			if ok {
				add("attributes.%s: expected absent, got %v", k, got)
			}
			continue
		}
		if !ok {
			add("attributes.%s: expected %v, missing", k, want)
			continue
		}
		if msg := compareValue(want, got, tol); msg != "" {
			add("attributes.%s: %s", k, msg)
		}
	}
	for k, typ := range e.AttributeTypes {
		got, ok := a.Attributes[k]
		if !ok {
			continue // reported above when expected
		}
		if msg := checkType(typ, got); msg != "" {
			add("attributes.%s: %s", k, msg)
		}
	}
	if e.Network != nil {
		p = append(p, checkNetwork(path+".network", *e.Network, a.Network)...)
	}
	return p
}

// attributeSanity mirrors upstream ProtocolTest attribute type checks.
func attributeSanity(path string, a protocol.Position) []string {
	var p []string
	numeric := []string{protocol.KeyIndex, protocol.KeyHDOP, protocol.KeyVDOP, protocol.KeyPDOP, protocol.KeySatellites,
		protocol.KeySatellitesVisible, protocol.KeyRSSI, protocol.KeyOdometer, protocol.KeyRPM, protocol.KeyFuel,
		protocol.KeyFuelUsed, protocol.KeyPower, protocol.KeyBattery, protocol.KeySteps, protocol.KeyHours}
	for _, k := range numeric {
		if v, ok := a.Attributes[k]; ok {
			if _, isNum := toFloat(v); !isNum {
				p = append(p, fmt.Sprintf("%s.attributes.%s: %T is not a number", path, k, v))
			}
		}
	}
	for _, k := range []string{protocol.KeyCharge, protocol.KeyIgnition, protocol.KeyMotion, protocol.KeyArchive, protocol.KeyRoaming} {
		if v, ok := a.Attributes[k]; ok {
			if _, isBool := v.(bool); !isBool {
				p = append(p, fmt.Sprintf("%s.attributes.%s: %T is not a boolean", path, k, v))
			}
		}
	}
	for _, k := range []string{protocol.KeyDriverUniqueID, protocol.KeyResult} {
		if v, ok := a.Attributes[k]; ok {
			if _, isStr := v.(string); !isStr {
				p = append(p, fmt.Sprintf("%s.attributes.%s: %T is not a string", path, k, v))
			}
		}
	}
	if v, ok := a.Attributes[protocol.KeyBatteryLevel]; ok {
		f, isNum := toFloat(v)
		if !isNum || int(f) < 0 || int(f) > 100 {
			p = append(p, fmt.Sprintf("%s.attributes.batteryLevel: %v outside 0..100", path, v))
		}
	}
	if n := a.Network; n != nil {
		for i, c := range n.CellTowers {
			if c.MCC < 0 || c.MCC > 999 || c.MNC < 0 || c.MNC > 999 || c.LAC < 1 || c.LAC > 65535 || c.CellID < 0 || c.CellID > 268435455 {
				p = append(p, fmt.Sprintf("%s.network.cellTowers[%d]: out of range %+v", path, i, c))
			}
		}
		for i, w := range n.WifiPoints {
			if !macRe.MatchString(w.MAC) {
				p = append(p, fmt.Sprintf("%s.network.wifiAccessPoints[%d]: bad mac %q", path, i, w.MAC))
			}
		}
	}
	return p
}

func checkNetwork(path string, e NetworkExpect, a *protocol.Network) []string {
	if a == nil {
		return []string{path + ": missing"}
	}
	var p []string
	if len(e.Cells) > 0 {
		if len(e.Cells) != len(a.CellTowers) {
			p = append(p, fmt.Sprintf("%s.cellTowers.count: expected %d, got %d", path, len(e.Cells), len(a.CellTowers)))
		} else {
			for i, c := range e.Cells {
				g := a.CellTowers[i]
				q := fmt.Sprintf("%s.cellTowers[%d]", path, i)
				if c.MCC != nil && *c.MCC != g.MCC {
					p = append(p, fmt.Sprintf("%s.mcc: expected %d, got %d", q, *c.MCC, g.MCC))
				}
				if c.MNC != nil && *c.MNC != g.MNC {
					p = append(p, fmt.Sprintf("%s.mnc: expected %d, got %d", q, *c.MNC, g.MNC))
				}
				if c.LAC != nil && *c.LAC != g.LAC {
					p = append(p, fmt.Sprintf("%s.lac: expected %d, got %d", q, *c.LAC, g.LAC))
				}
				if c.CID != nil && *c.CID != g.CellID {
					p = append(p, fmt.Sprintf("%s.cid: expected %d, got %d", q, *c.CID, g.CellID))
				}
				if c.Signal != nil && *c.Signal != g.Signal {
					p = append(p, fmt.Sprintf("%s.signal: expected %d, got %d", q, *c.Signal, g.Signal))
				}
			}
		}
	}
	if len(e.Wifi) > 0 {
		if len(e.Wifi) != len(a.WifiPoints) {
			p = append(p, fmt.Sprintf("%s.wifiAccessPoints.count: expected %d, got %d", path, len(e.Wifi), len(a.WifiPoints)))
		} else {
			for i, w := range e.Wifi {
				g := a.WifiPoints[i]
				q := fmt.Sprintf("%s.wifiAccessPoints[%d]", path, i)
				if w.MAC != nil && *w.MAC != g.MAC {
					p = append(p, fmt.Sprintf("%s.mac: expected %s, got %s", q, *w.MAC, g.MAC))
				}
				if w.Signal != nil && *w.Signal != g.Signal {
					p = append(p, fmt.Sprintf("%s.signal: expected %d, got %d", q, *w.Signal, g.Signal))
				}
			}
		}
	}
	return p
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	}
	return 0, false
}

func isInteger(v any) bool {
	switch v.(type) {
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return true
	}
	return false
}

func compareValue(want, got any, tol float64) string {
	switch w := want.(type) {
	case json.Number:
		if i, err := w.Int64(); err == nil && isInteger(got) {
			gi, _ := toFloat(got)
			if fmt.Sprint(got) == fmt.Sprint(i) || float64(i) == gi {
				return ""
			}
			return fmt.Sprintf("expected %d, got %v", i, got)
		}
		wf, _ := w.Float64()
		gf, ok := toFloat(got)
		if !ok {
			return fmt.Sprintf("expected number %v, got %T %v", w, got, got)
		}
		if math.Abs(wf-gf) > tol {
			return fmt.Sprintf("expected %v, got %v", wf, gf)
		}
		return ""
	case float64:
		gf, ok := toFloat(got)
		if !ok || math.Abs(w-gf) > tol {
			return fmt.Sprintf("expected %v, got %T %v", w, got, got)
		}
		return ""
	case bool:
		if g, ok := got.(bool); !ok || g != w {
			return fmt.Sprintf("expected %v, got %T %v", w, got, got)
		}
		return ""
	case string:
		if g, ok := got.(string); !ok || g != w {
			return fmt.Sprintf("expected %q, got %T %v", w, got, got)
		}
		return ""
	default:
		if !reflect.DeepEqual(normalizeJSON(want), got) {
			return fmt.Sprintf("expected %v, got %v", want, got)
		}
		return ""
	}
}

func checkType(typ string, v any) string {
	switch typ {
	case "integer", "long", "short", "byte":
		if !isInteger(v) {
			return fmt.Sprintf("expected integer (%s), got %T", typ, v)
		}
	case "double", "float":
		switch v.(type) {
		case float64, float32:
		default:
			return fmt.Sprintf("expected floating point (%s), got %T", typ, v)
		}
	case "string":
		if _, ok := v.(string); !ok {
			return fmt.Sprintf("expected string, got %T", v)
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			return fmt.Sprintf("expected boolean, got %T", v)
		}
	}
	return ""
}
