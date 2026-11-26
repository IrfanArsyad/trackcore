package v680

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.V680ProtocolDecoder@45ae7321.

import (
	"fmt"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

var pattern = groupc.NewBuilder().
	GroupBegin().
	Number("#(d+)#").       // imei
	Expression("([^#]*)#"). // user
	GroupEndSuffix("?").
	Number("(d+)#").          // fix
	Expression("([^#]+)#").   // password
	Expression("([^#]+)#").   // event
	Number("(d+)#").          // packet number
	Expression("([^#]+)?#?"). // gsm base station
	Expression("(?:[^#]+#)?").
	Number("(d+.d+),([EW]),"). // longitude
	Number("(d+.d+),([NS]),"). // latitude
	Number("(d+.d+),").        // speed
	Number("(d+.?d*)?#").      // course
	Number("(dd)(dd)(dd)#").   // date (ddmmyy)
	Number("(dd)(dd)(dd)").    // time (hhmmss)
	Any().
	Compile()

// Decode decodes one frame or datagram.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	res := &protocol.Result{AckPolicy: protocol.AckNone}
	sentence := groupc.JavaTrim(string(framer.Payload(frame, s)))

	if len(sentence) == 16 {
		res.Identify = sentence[1:]
		s.UniqueID = res.Identify
		return res, nil
	}

	parser := pattern.Matches(sentence)
	if parser == nil {
		return res, nil
	}
	p := groupc.NewPosition()
	if parser.HasNext() {
		res.Identify = parser.Next()
		s.UniqueID = res.Identify
	} else if s.UniqueID == "" {
		return nil, protocol.ErrNotIdentified
	}

	parser.SetString(p, "user")
	p.Valid = parser.NextIntDef(0) > 0
	parser.SetString(p, "password")
	parser.SetString(p, protocol.KeyEvent)
	parser.SetString(p, "packet")
	parser.SetString(p, "lbsData")

	lon := parser.NextDoubleDef(0)
	west := parser.Next() == "W"
	lat := parser.NextDoubleDef(0)
	south := parser.Next() == "S"

	if lat > 90 || lon > 180 {
		lonDegrees := int(lon / 100.0)
		lon = (lon - float64(lonDegrees*100)) / 60.0
		lon += float64(lonDegrees)
		latDegrees := int(lat / 100.0)
		lat = (lat - float64(latDegrees*100)) / 60.0
		lat += float64(latDegrees)
	}
	if west {
		lon = -lon
	}
	if south {
		lat = -lat
	}
	p.Longitude = lon
	p.Latitude = lat

	groupc.SpeedKnots(p, parser.NextDoubleDef(0))
	p.Course = parser.NextDoubleDef(0)

	day := parser.NextIntDef(0)
	month := parser.NextIntDef(0)
	if day == 0 && month == 0 {
		return res, nil // invalid date
	}
	date := groupc.NewDateBuilder(nil).
		SetDate(parser.NextIntDef(0), month, day).
		SetTime(parser.NextIntDef(0), parser.NextIntDef(0), parser.NextIntDef(0))
	groupc.SetTime(p, date.Date())

	if err := parser.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}
	res.Positions = append(res.Positions, *p)
	return res, nil
}
