package wialon

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.WialonProtocolDecoder@45ae7321.
// Modifications: replies are returned in Result.Responses (AckAfterCommit)
// instead of being written by the decoder; exceptions upstream (number
// conversions of removed attributes) reject the frame with an error.

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupb"
)

var patternAny = groupb.NewPattern().
	Number("d.d;").Optional().
	Expression("([^#]+)?"). // imei
	Text("#").              // start byte
	Expression("([^#]+)").  // type
	Text("#").              // separator
	Expression("(.*)").     // message
	Compile()

var patternParam = groupb.CompileJava("(.*):[1-3]:(.*)", false)

var pattern = groupb.NewPattern().
	Number("(?:NA|(dd)(dd)(dd));"). // date (ddmmyy)
	Number("(?:NA|(dd)(dd)(dd));"). // time (hhmmss)
	Number("(?:NA|(d+)(dd.d+));").  // latitude
	Expression("(?:NA|([NS]));").   //
	Number("(?:NA|(d+)(dd.d+));").  // longitude
	Expression("(?:NA|([EW]));").   //
	Number("(?:NA|(d+.?d*))?;").    // speed
	Number("(?:NA|(d+.?d*))?;").    // course
	Number("(?:NA|(-?d+.?d*));").   // altitude
	Number("(?:NA|(d+))").          // satellites
	GroupBegin().Text(";").         //
	Number("(?:NA|(d+.?d*));").     // hdop
	Number("(?:NA|(d+));").         // inputs
	Number("(?:NA|(d+));").         // outputs
	Expression("(?:NA|([^;]*));").  // adc
	Expression("(?:NA|([^;]*));").  // ibutton
	Expression("(?:NA|([^;]*))").   // params
	GroupEndQ("?").
	Any().
	Compile()

var errFrame = fmt.Errorf("%w: wialon", protocol.ErrInvalidFrame)

// sentence converts a frame to the upstream String: the TCP line delimiter
// is stripped (LineBasedFrameDecoder), bytes are decoded as ISO-8859-1 or,
// with option utf8, UTF-8 (StringDecoder).
func sentence(frame []byte, s *protocol.Session) string {
	if s == nil || s.Transport != protocol.UDP {
		if n := len(frame); n > 0 && frame[n-1] == '\n' {
			frame = frame[:n-1]
			if n > 1 && frame[n-2] == '\r' {
				frame = frame[:n-2]
			}
		}
	}
	if s.BoolOption("utf8", false) {
		if utf8.Valid(frame) {
			return string(frame)
		}
		return strings.ToValidUTF8(string(frame), "�")
	}
	return groupb.Latin1(frame)
}

func response(typ string, number int, hasNumber bool) []byte {
	r := "#A" + typ + "#"
	if hasNumber {
		r += fmt.Sprint(number)
	}
	return []byte(r + "\r\n")
}

func decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	msg := sentence(frame, s)
	parser := groupb.NewParser(patternAny, msg)
	if !parser.Matches() {
		return nil, nil
	}
	id := parser.Next()
	typ := parser.Next()
	data := parser.Next()
	res := &protocol.Result{AckPolicy: protocol.AckAfterCommit}

	switch typ {
	case "L":
		values := groupb.Split(data, ";")
		if len(values) == 0 {
			return nil, fmt.Errorf("%w: empty login", errFrame) // values[0] throws upstream
		}
		imei := values[0]
		if strings.IndexByte(values[0], '.') >= 0 {
			if len(values) < 2 {
				return nil, fmt.Errorf("%w: login without imei", errFrame)
			}
			imei = values[1]
		}
		if imei == "" {
			return nil, nil // getDeviceSession(null/"") finds no device
		}
		res.Identify = imei
		res.Responses = append(res.Responses, response(typ, 1, true))
		return res, nil
	case "P":
		res.Responses = append(res.Responses, response(typ, 0, false)) // heartbeat
		return res, nil
	case "D", "SD":
		if !identify(res, s, id) {
			return nil, protocol.ErrNotIdentified
		}
		p, err := decodePosition(data, s)
		if err != nil {
			return nil, err
		}
		if p == nil {
			return res, nil
		}
		res.Positions = append(res.Positions, *p)
		res.Responses = append(res.Responses, response("D", 1, true))
		return res, nil
	case "B":
		messages := groupb.Split(data, "|")
		identified := identify(res, s, id)
		for _, m := range messages {
			if !identified {
				break
			}
			p, err := decodePosition(m, s)
			if err != nil {
				return nil, err
			}
			if p != nil {
				p.Set(protocol.KeyArchive, true)
				res.Positions = append(res.Positions, *p)
			}
		}
		res.Responses = append(res.Responses, response(typ, len(messages), true))
		return res, nil
	case "M":
		if !identify(res, s, id) {
			return nil, protocol.ErrNotIdentified
		}
		p := protocol.Position{Attributes: map[string]any{}}
		now := s.Time()
		groupb.LastLocation(&p, &now)
		p.Valid = false
		groupb.SetString(&p, protocol.KeyResult, data)
		res.Positions = append(res.Positions, p)
		res.Responses = append(res.Responses, response(typ, 1, true))
		return res, nil
	}
	return nil, nil
}

// identify mirrors getDeviceSession(channel, remoteAddress, id): an id in
// the message identifies the device, otherwise the session's device is used.
func identify(res *protocol.Result, s *protocol.Session, id string) bool {
	if id != "" {
		res.Identify = id
		return true
	}
	return s.UniqueID != ""
}

func decodePosition(substring string, s *protocol.Session) (*protocol.Position, error) {
	parser := groupb.NewParser(pattern, substring)
	if !parser.Matches() {
		return nil, nil
	}
	p := &protocol.Position{Attributes: map[string]any{}}

	if parser.HasNextN(6) {
		t := parser.NextDateTime(groupb.DMYHMS, "")
		p.FixTime, p.DeviceTime = t, t
	} else {
		t := s.Time()
		p.FixTime, p.DeviceTime = t, t
	}

	if parser.HasNextAny(9) {
		p.Latitude = parser.NextCoordinate(groupb.DegMinHem)
		p.Longitude = parser.NextCoordinate(groupb.DegMinHem)
		p.Speed = protocol.MpsFromKph(parser.NextDoubleOr(0))
		p.Course = parser.NextDoubleOr(0)
		p.Altitude = parser.NextDoubleOr(0)
	} else {
		dt := p.DeviceTime
		groupb.LastLocation(p, &dt)
	}

	if parser.HasNext() {
		satellites := parser.NextIntOr(0)
		p.Valid = satellites >= 3
		p.Set(protocol.KeySatellites, satellites)
	}

	if v, ok := parser.NextDouble(); ok {
		p.Set(protocol.KeyHDOP, v)
	}
	groupb.SetString(p, protocol.KeyInput, parser.Next())
	groupb.SetString(p, protocol.KeyOutput, parser.Next())

	if parser.HasNext() {
		for i, v := range groupb.Split(parser.Next(), ",") {
			groupb.SetString(p, fmt.Sprintf("%s%d", protocol.PrefixADC, i+1), v)
		}
	}

	groupb.SetString(p, protocol.KeyDriverUniqueID, parser.Next())

	if parser.HasNext() {
		for _, param := range groupb.Split(parser.Next(), ",") {
			pp := groupb.NewParser(patternParam, param)
			if !pp.Matches() {
				continue
			}
			key := strings.ToLower(pp.Next())
			value := pp.Next()
			if d, err := groupb.ParseDouble(value); err == nil {
				p.Set(key, d)
			} else if strings.EqualFold(value, "true") {
				p.Set(key, true)
			} else if strings.EqualFold(value, "false") {
				p.Set(key, false)
			} else {
				groupb.SetString(p, key, value)
			}
		}
		if p.Has("accuracy") {
			v, err := removeDouble(p, "accuracy")
			if err != nil {
				return nil, err
			}
			p.Accuracy = v
		}
		if p.Has("bat") {
			v, err := removeInteger(p, "bat")
			if err != nil {
				return nil, err
			}
			p.Set(protocol.KeyBatteryLevel, v)
		}
		if p.Has("temp") {
			v, err := removeInteger(p, "temp")
			if err != nil {
				return nil, err
			}
			p.Set(protocol.KeyDeviceTemp, v)
		}

		network := &protocol.Network{}
		if _, err := decodeCellData(p, network, ""); err != nil {
			return nil, err
		}
		for i := 1; i <= 9; i++ {
			ok, err := decodeCellData(p, network, fmt.Sprint(i))
			if err != nil {
				return nil, err
			}
			if !ok {
				break
			}
		}
		if len(network.CellTowers) > 0 {
			p.Network = network
		}
	}
	if err := parser.Err(); err != nil {
		return nil, err
	}
	return p, nil
}

func decodeCellData(p *protocol.Position, network *protocol.Network, suffix string) (bool, error) {
	if !(p.Has("mnc"+suffix) && p.Has("mcc"+suffix) && p.Has("lac"+suffix) && p.Has("cell_id"+suffix)) {
		return false, nil
	}
	mcc, err := removeInteger(p, "mcc"+suffix)
	if err != nil {
		return false, err
	}
	mnc, err := removeInteger(p, "mnc"+suffix)
	if err != nil {
		return false, err
	}
	lac, err := removeInteger(p, "lac"+suffix)
	if err != nil {
		return false, err
	}
	cid, err := attrLong(p.Attributes["cell_id"+suffix])
	if err != nil {
		return false, err
	}
	network.CellTowers = append(network.CellTowers, protocol.CellTower{MCC: mcc, MNC: mnc, LAC: int64(lac), CellID: cid})
	return true, nil
}

var errAttr = errors.New("wialon: attribute conversion")

// removeDouble is ExtendedModel.removeDouble (Double.parseDouble of a
// non-number throws upstream).
func removeDouble(p *protocol.Position, key string) (float64, error) {
	v := p.Attributes[key]
	delete(p.Attributes, key)
	switch x := v.(type) {
	case float64:
		return x, nil
	case string:
		if d, err := groupb.ParseDouble(x); err == nil {
			return d, nil
		}
	}
	return 0, fmt.Errorf("%w: %w %s", errFrame, errAttr, key)
}

// removeInteger is ExtendedModel.removeInteger (Number.intValue, or
// Integer.parseInt of the string form).
func removeInteger(p *protocol.Position, key string) (int, error) {
	v := p.Attributes[key]
	delete(p.Attributes, key)
	switch x := v.(type) {
	case float64:
		return javaD2I(x), nil
	case string:
		if i, err := groupb.ParseInt(x); err == nil {
			return i, nil
		}
	}
	return 0, fmt.Errorf("%w: %w %s", errFrame, errAttr, key)
}

// attrLong is ExtendedModel.getLong (attribute kept).
func attrLong(v any) (int64, error) {
	switch x := v.(type) {
	case float64:
		return javaD2L(x), nil
	case string:
		if i, err := groupb.ParseLong(x); err == nil {
			return i, nil
		}
	}
	return 0, fmt.Errorf("%w: %w cell_id", errFrame, errAttr)
}

// javaD2I is Java's saturating (int) cast of a double.
func javaD2I(d float64) int {
	switch {
	case math.IsNaN(d):
		return 0
	case d >= math.MaxInt32:
		return math.MaxInt32
	case d <= math.MinInt32:
		return math.MinInt32
	}
	return int(d)
}

// javaD2L is Java's saturating (long) cast of a double.
func javaD2L(d float64) int64 {
	switch {
	case math.IsNaN(d):
		return 0
	case d >= math.MaxInt64:
		return math.MaxInt64
	case d <= math.MinInt64:
		return math.MinInt64
	}
	return int64(d)
}
