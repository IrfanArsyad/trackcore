package manpower

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.ManPowerProtocolDecoder@45ae7321.

import (
	"fmt"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

var pattern = groupc.NewBuilder().
	Text("simei:").
	Number("(d+),"). // imei
	Expression("[^,]*,[^,]*,").
	Expression("([^,]*),"). // status
	Number("d+,d+,d+.?d*,").
	Number("(dd)(dd)(dd)").   // date (yymmdd)
	Number("(dd)(dd)(dd),").  // time (hhmmss)
	Expression("([AV]),").    // validity
	Number("(dd)(dd.dddd),"). // latitude
	Expression("([NS]),").
	Number("(ddd)(dd.dddd),"). // longitude
	Expression("([EW])?,").
	Number("(d+.?d*),"). // speed
	Any().
	Compile()

// Decode decodes one frame.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	res := &protocol.Result{AckPolicy: protocol.AckNone}
	parser := pattern.Matches(string(framer.Payload(frame, s)))
	if parser == nil {
		return res, nil
	}
	p := groupc.NewPosition()
	res.Identify = parser.Next()
	s.UniqueID = res.Identify

	parser.SetString(p, protocol.KeyStatus)
	groupc.SetTime(p, parser.NextDateTimeDefault())
	p.Valid = parser.Next() == "A"
	p.Latitude = parser.NextCoordinateDefault()
	p.Longitude = parser.NextCoordinateDefault()
	groupc.SpeedKnots(p, parser.NextDoubleDef(0))
	if err := parser.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}
	res.Positions = append(res.Positions, *p)
	return res, nil
}
