package carscop

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.CarscopProtocolDecoder@45ae7321.

import (
	"fmt"
	"strings"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

var pattern = groupc.NewBuilder().
	Text("*").
	Any().
	Number("(dd)(dd)(dd)").  // time (hhmmss)
	Expression("([AV])").    // validity
	Number("(dd)(dd.dddd)"). // latitude
	Expression("([NS])").
	Number("(ddd)(dd.dddd)"). // longitude
	Expression("([EW])").
	Number("(ddd.d)").      // speed
	Number("(dd)(dd)(dd)"). // date (yymmdd)
	Number("(ddd.dd)").     // course
	GroupBegin().
	Number("(d{8})").  // state
	Number("L(d{6})"). // odometer
	GroupEndSuffix("?").
	Compile()

// Decode decodes one frame.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	res := &protocol.Result{AckPolicy: protocol.AckNone}
	sentence := string(framer.Payload(frame, s))

	if index := strings.Index(sentence, "UB05"); index != -1 {
		if len(sentence) < index+4+15 {
			// upstream: String.substring throws
			return nil, fmt.Errorf("%w: carscop UB05 without imei", protocol.ErrInvalidFrame)
		}
		res.Identify = sentence[index+4 : index+4+15]
		s.UniqueID = res.Identify
	} else if s.UniqueID == "" {
		return nil, protocol.ErrNotIdentified
	}

	parser := pattern.Matches(sentence)
	if parser == nil {
		return res, nil
	}
	p := groupc.NewPosition()

	date := groupc.NewDateBuilder(nil).SetTime(parser.NextIntDef(0), parser.NextIntDef(0), parser.NextIntDef(0))
	p.Valid = parser.Next() == "A"
	p.Latitude = parser.NextCoordinateDefault()
	p.Longitude = parser.NextCoordinateDefault()
	groupc.SpeedKnots(p, parser.NextDoubleDef(0))

	date.SetDate(parser.NextIntDef(0), parser.NextIntDef(0), parser.NextIntDef(0))
	groupc.SetTime(p, date.Date())
	p.Course = parser.NextDoubleDef(0)

	if parser.HasNextN(2) {
		parser.SetString(p, protocol.KeyStatus)
		p.Set(protocol.KeyOdometer, parser.NextIntDef(0))
	}
	if err := parser.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}
	res.Positions = append(res.Positions, *p)
	return res, nil
}
