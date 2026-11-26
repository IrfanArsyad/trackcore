package osmand

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"trackcore/internal/protocol"
)

// Decoder ported from upstream org.traccar.protocol.OsmAndProtocolDecoder
// (Traccar v6.17.0, Apache-2.0) with Netty QueryStringDecoder parameter
// semantics (ordered keys, '&' and ';' separators, '+' as space, strict
// percent decoding, at most 1024 parameters).

const maxParams = 1024

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: osmand: %s", protocol.ErrInvalidFrame, fmt.Sprintf(format, args...))
}

// DecodeHTTP implements protocol.HTTPAdapter.
func (a *Adapter) DecodeHTTP(r *http.Request, s *protocol.Session) (*protocol.Result, error) {
	body, err := readBody(r)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return decodeJSON(body, s)
	}
	return decodeQuery(r, body, s)
}

func readBody(r *http.Request) ([]byte, error) {
	if r.Body == nil {
		return nil, nil
	}
	if r.ContentLength > MaxBody {
		return nil, protocol.ErrFrameTooLarge
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, MaxBody+1))
	if err != nil {
		return nil, invalid("read body: %v", err)
	}
	if len(b) > MaxBody {
		return nil, protocol.ErrFrameTooLarge
	}
	return b, nil
}

// param is one key with its values in arrival order.
type param struct {
	key    string
	values []string
}

// parseParams ports Netty QueryStringDecoder.decodeParams.
func parseParams(s string) ([]param, error) {
	var out []param
	index := map[string]int{}
	limit := maxParams
	add := func(nameStart, valueStart, valueEnd int) (bool, error) {
		if nameStart >= valueEnd {
			return false, nil
		}
		if valueStart <= nameStart {
			valueStart = valueEnd + 1
		}
		name, err := decodeComponent(s[nameStart : valueStart-1])
		if err != nil {
			return false, err
		}
		value := ""
		if valueStart <= valueEnd {
			if value, err = decodeComponent(s[valueStart:valueEnd]); err != nil {
				return false, err
			}
		}
		if i, ok := index[name]; ok {
			out[i].values = append(out[i].values, value)
		} else {
			index[name] = len(out)
			out = append(out, param{key: name, values: []string{value}})
		}
		return true, nil
	}
	nameStart, valueStart := 0, -1
	i := 0
loop:
	for ; i < len(s); i++ {
		switch s[i] {
		case '=':
			if nameStart == i {
				nameStart = i + 1
			} else if valueStart < nameStart {
				valueStart = i + 1
			}
		case '&', ';':
			ok, err := add(nameStart, valueStart, i)
			if err != nil {
				return nil, err
			}
			if ok {
				limit--
				if limit == 0 {
					return out, nil
				}
			}
			nameStart = i + 1
		case '#':
			break loop
		}
	}
	if _, err := add(nameStart, valueStart, i); err != nil {
		return nil, err
	}
	return out, nil
}

// decodeComponent ports QueryStringDecoder.decodeComponent (UTF-8, '+' = space).
func decodeComponent(s string) (string, error) {
	if !strings.ContainsAny(s, "%+") {
		return s, nil
	}
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '+':
			b = append(b, ' ')
		case '%':
			if i+3 > len(s) {
				return "", invalid("unterminated escape sequence")
			}
			h, ok1 := unhex(s[i+1])
			l, ok2 := unhex(s[i+2])
			if !ok1 || !ok2 {
				return "", invalid("invalid hex escape")
			}
			b = append(b, h<<4|l)
			i += 2
		default:
			b = append(b, c)
		}
	}
	return utf8String(b), nil
}

func unhex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

func utf8String(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError && n <= 1 {
			sb.WriteRune(utf8.RuneError)
			b = b[1:]
			continue
		}
		sb.WriteRune(r)
		b = b[n:]
	}
	return sb.String()
}

func queryOf(r *http.Request) string {
	raw := r.URL.RawQuery
	if raw == "" && r.URL.ForceQuery {
		return ""
	}
	if i := strings.IndexByte(raw, '#'); i >= 0 {
		raw = raw[:i]
	}
	return raw
}

func decodeQuery(r *http.Request, body []byte, s *protocol.Session) (*protocol.Result, error) {
	params, err := parseParams(queryOf(r))
	if err != nil {
		return nil, err
	}
	if len(params) == 0 {
		// Java: content.toString(US_ASCII)
		params, err = parseParams(asciiString(body))
		if err != nil {
			return nil, err
		}
	}
	p := protocol.Position{Valid: true}
	var network protocol.Network
	var lat, lon *float64
	var uniqueID string
	identified, rejected := false, false
	timeSet := false
	for _, kv := range params {
		for _, value := range kv.values {
			switch kv.key {
			case "id", "deviceid":
				if value == "" {
					rejected = true
				} else {
					uniqueID, identified = value, true
				}
			case "notificationToken":
				// upstream: CommandsManager.updateNotificationToken (not ported)
			case "valid":
				p.Valid = strings.EqualFold(value, "true") || value == "1"
			case "timestamp":
				t, err := parseTimestamp(value, s)
				if err != nil {
					return nil, err
				}
				p.FixTime, p.DeviceTime, timeSet = t, t, true
			case "lat", "lon":
				f, err := parseDouble(value)
				if err != nil {
					return nil, invalid("%s: %v", kv.key, err)
				}
				if kv.key == "lat" {
					lat = &f
				} else {
					lon = &f
				}
			case "location":
				parts := javaSplit(value, ",")
				if len(parts) < 2 {
					return nil, invalid("location")
				}
				la, err1 := parseDouble(parts[0])
				lo, err2 := parseDouble(parts[1])
				if err1 != nil || err2 != nil {
					return nil, invalid("location")
				}
				lat, lon = &la, &lo
			case "cell":
				c, err := parseCell(value)
				if err != nil {
					return nil, err
				}
				network.CellTowers = append(network.CellTowers, c)
			case "wifi":
				parts := javaSplit(value, ",")
				if len(parts) < 2 {
					return nil, invalid("wifi")
				}
				sig, err := parseInt(parts[1])
				if err != nil {
					return nil, invalid("wifi signal")
				}
				network.WifiPoints = append(network.WifiPoints, protocol.WifiAccessPoint{
					MAC: strings.ReplaceAll(parts[0], "-", ":"), Signal: int(sig)})
			case "speed":
				f, err := parseDouble(value)
				if err != nil {
					return nil, invalid("speed")
				}
				p.Speed = protocol.SpeedToMps(f, s.Option("speed", "kn"))
			case "bearing", "heading", "altitude", "accuracy", "hdop", "batt":
				f, err := parseDouble(value)
				if err != nil {
					return nil, invalid("%s", kv.key)
				}
				switch kv.key {
				case "bearing", "heading":
					p.Course = f
				case "altitude":
					p.Altitude = f
				case "accuracy":
					p.Accuracy = f
				case "hdop":
					p.Set(protocol.KeyHDOP, f)
				case "batt":
					p.Set(protocol.KeyBatteryLevel, f)
				}
			case "driverUniqueId":
				setString(&p, protocol.KeyDriverUniqueID, value)
			case "charge":
				p.Set(protocol.KeyCharge, strings.EqualFold(value, "true"))
			default:
				if f, err := parseDouble(value); err == nil {
					p.Set(kv.key, f)
				} else {
					switch value {
					case "true":
						p.Set(kv.key, true)
					case "false":
						p.Set(kv.key, false)
					default:
						setString(&p, kv.key, value)
					}
				}
			}
		}
	}
	if !identified || rejected {
		return nil, fmt.Errorf("%w: osmand request without device id", protocol.ErrNotIdentified)
	}
	if !timeSet {
		now := s.Time()
		p.FixTime, p.DeviceTime = now, now
	}
	if len(network.CellTowers) > 0 || len(network.WifiPoints) > 0 {
		n := network
		p.Network = &n
	}
	if lat != nil && lon != nil {
		p.Latitude, p.Longitude = *lat, *lon
	} else {
		p.Outdated = true // getLastLocation
	}
	p.UniqueID = uniqueID
	return &protocol.Result{Identify: uniqueID, Positions: []protocol.Position{p}, AckPolicy: protocol.AckAfterCommit}, nil
}

func parseCell(value string) (protocol.CellTower, error) {
	parts := javaSplit(value, ",")
	if len(parts) < 4 {
		return protocol.CellTower{}, invalid("cell")
	}
	n := 4
	if len(parts) > 4 {
		n = 5
	}
	v := make([]int64, n)
	for i := 0; i < n; i++ {
		x, err := parseInt(parts[i])
		if err != nil {
			return protocol.CellTower{}, invalid("cell value")
		}
		v[i] = x
	}
	c := protocol.CellTower{MCC: int(v[0]), MNC: int(v[1]), LAC: v[2], CellID: v[3]}
	if n == 5 {
		c.Signal = int(v[4])
	}
	return c, nil
}

func parseTimestamp(value string, s *protocol.Session) (time.Time, error) {
	if ts, err := parseLong(value); err == nil {
		if ts < math.MaxInt32 {
			ts *= 1000
		}
		return time.UnixMilli(ts).UTC(), nil
	}
	if strings.Contains(value, "T") {
		t, err := parseISOZoned(value)
		if err != nil {
			return time.Time{}, invalid("timestamp")
		}
		return t, nil
	}
	loc := time.UTC
	if tz := s.Option("timezone", ""); tz != "" {
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	t, err := time.ParseInLocation("2006-01-02 15:04:05", value, loc)
	if err != nil {
		return time.Time{}, invalid("timestamp")
	}
	return t.UTC(), nil
}

// parseISOZoned approximates DateTimeFormatter.ISO_ZONED_DATE_TIME.
func parseISOZoned(v string) (time.Time, error) {
	if i := strings.IndexByte(v, '['); i > 0 && strings.HasSuffix(v, "]") {
		v = v[:i]
	}
	for _, layout := range []string{"2006-01-02T15:04:05Z07:00", "2006-01-02T15:04Z07:00"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, errors.New("invalid ISO date-time")
}

func asciiString(b []byte) string {
	for _, c := range b {
		if c >= 0x80 {
			var sb strings.Builder
			for _, c := range b {
				if c >= 0x80 {
					sb.WriteRune(utf8.RuneError)
				} else {
					sb.WriteByte(c)
				}
			}
			return sb.String()
		}
	}
	return string(b)
}

// setString mirrors ExtendedModel.set(String, String): empty values are ignored.
func setString(p *protocol.Position, key, v string) {
	if v != "" {
		p.Set(key, v)
	}
}

// javaSplit mirrors String.split(literal) incl. removal of trailing empty strings.
func javaSplit(s, sep string) []string {
	parts := strings.Split(s, sep)
	for len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

func javaTrim(s string) string { return strings.TrimFunc(s, func(r rune) bool { return r <= ' ' }) }

// parseDouble accepts the decimal forms of Java Double.parseDouble.
func parseDouble(s string) (float64, error) {
	t := javaTrim(s)
	if t == "" {
		return 0, errors.New("empty number")
	}
	switch t {
	case "NaN", "+NaN", "-NaN":
		return math.NaN(), nil
	case "Infinity", "+Infinity":
		return math.Inf(1), nil
	case "-Infinity":
		return math.Inf(-1), nil
	}
	if c := t[len(t)-1]; c == 'd' || c == 'D' || c == 'f' || c == 'F' {
		t = t[:len(t)-1]
	}
	if t == "" {
		return 0, errors.New("invalid number")
	}
	for _, c := range t {
		if !(c >= '0' && c <= '9') && c != '.' && c != 'e' && c != 'E' && c != '+' && c != '-' {
			return 0, errors.New("invalid number")
		}
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil {
		var ne *strconv.NumError
		if errors.As(err, &ne) && errors.Is(ne.Err, strconv.ErrRange) {
			return f, nil // Java returns +/-Infinity or 0 on range errors
		}
		return 0, err
	}
	return f, nil
}

// parseLong mirrors Long.parseLong (optional sign, decimal digits only).
func parseLong(s string) (int64, error) {
	if s == "" || strings.ContainsAny(s, " _") || strings.HasPrefix(s, "0x") {
		return 0, errors.New("invalid long")
	}
	return strconv.ParseInt(s, 10, 64)
}

// parseInt mirrors Integer.parseInt.
func parseInt(s string) (int64, error) {
	if s == "" || strings.ContainsAny(s, " _") {
		return 0, errors.New("invalid int")
	}
	return strconv.ParseInt(s, 10, 32)
}

// ---------------------------------------------------------------- JSON

func decodeJSON(body []byte, s *protocol.Session) (*protocol.Result, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var root map[string]any
	if err := dec.Decode(&root); err != nil {
		return nil, invalid("json: %v", err)
	}
	if root == nil {
		return nil, invalid("json: root must be an object")
	}
	idv, ok := root["device_id"]
	if !ok || idv == nil {
		return nil, fmt.Errorf("%w: osmand json without device_id", protocol.ErrNotIdentified)
	}
	uniqueID, ok := idv.(string)
	if !ok {
		return nil, invalid("device_id must be a string")
	}
	if uniqueID == "" {
		return nil, fmt.Errorf("%w: empty device_id", protocol.ErrNotIdentified)
	}
	location, ok := root["location"].(map[string]any)
	if !ok {
		return nil, invalid("location object required")
	}
	p := protocol.Position{UniqueID: uniqueID}
	tsv, ok := location["timestamp"].(string)
	if !ok {
		return nil, invalid("location.timestamp required")
	}
	t, err := parseISOZoned(tsv)
	if err != nil {
		return nil, invalid("location.timestamp")
	}
	p.FixTime, p.DeviceTime = t, t
	if cv, has := location["coords"]; has {
		coords, ok := cv.(map[string]any)
		if !ok {
			return nil, invalid("coords must be an object")
		}
		num := func(k string) (float64, error) {
			n, ok := coords[k].(json.Number)
			if !ok {
				return 0, invalid("coords.%s must be a number", k)
			}
			return n.Float64()
		}
		vals := map[string]float64{}
		for _, k := range []string{"latitude", "longitude", "speed", "heading", "accuracy", "altitude"} {
			f, err := num(k)
			if err != nil {
				return nil, err
			}
			vals[k] = f
		}
		p.Valid = true
		p.Latitude, p.Longitude = vals["latitude"], vals["longitude"]
		if vals["speed"] >= 0 {
			p.Speed = vals["speed"] // m/s (upstream stores knotsFromMps)
		}
		if vals["heading"] >= 0 {
			p.Course = vals["heading"]
		}
		minAccuracy := 10.0
		if v, err := parseDouble(s.Option("minAccuracy", "")); err == nil {
			minAccuracy = v
		}
		if vals["accuracy"] >= minAccuracy {
			p.Accuracy = vals["accuracy"]
		}
		p.Altitude = vals["altitude"]
	} else {
		p.Outdated = true // getLastLocation(position, null)
	}
	str := func(m map[string]any, k string) (string, bool, error) {
		v, has := m[k]
		if !has {
			return "", false, nil
		}
		x, ok := v.(string)
		if !ok {
			return "", true, invalid("%s must be a string", k)
		}
		return x, true, nil
	}
	boolean := func(m map[string]any, k string) (bool, bool, error) {
		v, has := m[k]
		if !has {
			return false, false, nil
		}
		x, ok := v.(bool)
		if !ok {
			return false, true, invalid("%s must be a boolean", k)
		}
		return x, true, nil
	}
	if v, has, err := str(location, "event"); err != nil {
		return nil, err
	} else if has {
		setString(&p, protocol.KeyEvent, v)
	}
	if v, has, err := boolean(location, "is_moving"); err != nil {
		return nil, err
	} else if has {
		p.Set(protocol.KeyMotion, v)
	}
	if v, has := location["odometer"]; has {
		n, ok := v.(json.Number)
		if !ok {
			return nil, invalid("odometer must be a number")
		}
		p.Set(protocol.KeyOdometer, jsonIntValue(n))
	}
	if v, has, err := boolean(location, "mock"); err != nil {
		return nil, err
	} else if has {
		p.Set("mock", v)
	}
	if av, has := location["activity"]; has {
		act, ok := av.(map[string]any)
		if !ok {
			return nil, invalid("activity must be an object")
		}
		v, has, err := str(act, "type")
		if err != nil || !has {
			return nil, invalid("activity.type required")
		}
		setString(&p, "activity", v)
	}
	if bv, has := location["battery"]; has {
		battery, ok := bv.(map[string]any)
		if !ok {
			return nil, invalid("battery must be an object")
		}
		ln, ok := battery["level"].(json.Number)
		if !ok {
			return nil, invalid("battery.level must be a number")
		}
		level, _ := ln.Float64()
		if level >= 0 {
			p.Set(protocol.KeyBatteryLevel, int(int32(truncToInt64(level*100))))
		}
		charging, has, err := boolean(battery, "is_charging")
		if err != nil || !has {
			return nil, invalid("battery.is_charging required")
		}
		if charging {
			p.Set(protocol.KeyCharge, true)
		}
	}
	_, hasAlarm := location["alarm"]
	if hasAlarm {
		v, _, err := str(location, "alarm")
		if err != nil {
			return nil, err
		}
		setString(&p, protocol.KeyAlarm, v)
	}
	if ev, has := location["extras"]; has {
		extras, ok := ev.(map[string]any)
		if !ok {
			return nil, invalid("extras must be an object")
		}
		for k, v := range extras {
			if k == "alarm" && hasAlarm {
				continue
			}
			switch x := v.(type) {
			case json.Number:
				if integral, i := jsonIntegral(x); integral {
					p.Set(k, i)
				} else {
					f, _ := x.Float64()
					p.Set(k, f)
				}
			case bool:
				p.Set(k, x)
			case string:
				setString(&p, k, x)
			}
		}
	}
	return &protocol.Result{Identify: uniqueID, Positions: []protocol.Position{p}, AckPolicy: protocol.AckAfterCommit}, nil
}

func truncToInt64(f float64) int64 {
	if math.IsNaN(f) || math.Abs(f) >= 9.2e18 {
		return 0
	}
	return int64(f)
}

// jsonIntValue mirrors JsonNumber.intValue (BigDecimal.intValue: truncate, wrap to 32 bits).
func jsonIntValue(n json.Number) int {
	if i, err := n.Int64(); err == nil {
		return int(int32(i))
	}
	f, _ := n.Float64()
	return int(int32(truncToInt64(f)))
}

// jsonIntegral mirrors JsonNumber.isIntegral() (BigDecimal scale == 0) and
// longValue() (two's-complement wrap).
func jsonIntegral(n json.Number) (bool, int64) {
	s := string(n)
	mant, exp := s, 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		mant = s[:i]
		e, err := strconv.Atoi(s[i+1:])
		if err != nil {
			return false, 0
		}
		exp = e
	}
	frac := 0
	if i := strings.IndexByte(mant, '.'); i >= 0 {
		frac = len(mant) - i - 1
		mant = mant[:i] + mant[i+1:]
	}
	if frac-exp != 0 {
		return false, 0
	}
	x, ok := new(big.Int).SetString(mant, 10)
	if !ok {
		return false, 0
	}
	mask := new(big.Int).SetUint64(math.MaxUint64)
	return true, int64(new(big.Int).And(x, mask).Uint64())
}
