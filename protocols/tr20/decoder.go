package tr20

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Tr20ProtocolDecoder@45ae7321.

import (
	"fmt"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

var patternPing = groupc.NewBuilder().
	Text("%%").
	Expression("[^,]+,").
	Number("(d+)").
	Compile()

var patternData = groupc.NewBuilder().
	Text("%%").
	Expression("([^,]+),").  // id
	Expression("([AL]),").   // validity
	Number("(dd)(dd)(dd)").  // date (yymmdd)
	Number("(dd)(dd)(dd),"). // time (hhmmss)
	Expression("([NS])").
	Number("(dd)(dd.d+)"). // latitude
	Expression("([EW])").
	Number("(ddd)(dd.d+),").             // longitude
	Number("(d+),").                     // speed
	Number("(d+),").                     // course
	Number("(?:NA|[BFC]?(-?d+)[^,]*),"). // temperature
	Number("(x{8}),").                   // status
	Number("(d+)").                      // event
	Any().
	Compile()

// Decode decodes one line or datagram.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	res := &protocol.Result{AckPolicy: protocol.AckNone}
	msg := string(framer.Payload(frame, s))

	if parser := patternPing.Matches(msg); parser != nil {
		res.Responses = append(res.Responses, []byte("&&"+parser.Next()+"\r\n")) // keep-alive response
		res.AckPolicy = protocol.AckImmediate
		return res, nil
	}

	parser := patternData.Matches(msg)
	if parser == nil {
		return res, nil
	}
	p := groupc.NewPosition()
	res.Identify = parser.Next()
	s.UniqueID = res.Identify

	p.Valid = parser.Next() == "A"
	groupc.SetTime(p, parser.NextDateTimeDefault())
	p.Latitude = parser.NextCoordinate(groupc.HemDegMin)
	p.Longitude = parser.NextCoordinate(groupc.HemDegMin)
	speed, _ := parser.NextDouble()
	p.Speed = protocol.MpsFromKph(speed)
	p.Course, _ = parser.NextDouble()

	parser.SetInt(p, protocol.PrefixTemp+"1")
	if v, ok := parser.NextHexLong(); ok {
		p.Set(protocol.KeyStatus, v)
	}
	parser.SetInt(p, protocol.KeyEvent)
	if err := parser.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}
	res.Positions = append(res.Positions, *p)
	return res, nil
}
