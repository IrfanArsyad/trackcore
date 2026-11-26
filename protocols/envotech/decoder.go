package envotech

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.EnvotechProtocolDecoder@45ae7321.

import (
	"fmt"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

var pattern = groupc.NewBuilder().
	Text("$").
	Number("dd").            // mode
	Expression("...,").      // hardware
	Number("(x+),").         // event
	Number("x+,").           // group
	Number("(x+),").         // device id
	Number("(dd)(dd)(dd)").  // date (ddmmyy)
	Number("(dd)(dd)(dd),"). // time (hhmmss)
	Number("xx").            // connection status
	Number("(dd)").          // rssi
	Number("d{5},").         // mcc
	Number("(ddd)").         // power
	Number("(ddd),").        // battery
	Number("(xx)").          // inputs
	Number("(xx),").         // outputs
	Number("(xxx)?").        // fuel
	Number("(xxx)?,").       // weight
	Number("(x{8}),").       // status
	Expression("[^']*'").
	Number("(dd)(dd)(dd)").     // date (ddmmyy)
	Number("(dd)(dd)(dd)").     // time (hhmmss)
	Number("(d)").              // fix
	Number("(d+)(d{5})([NS])"). // latitude
	Number("(d+)(d{5})([EW])"). // longitude
	Number("(ddd)").            // speed
	Number("(ddd)").            // course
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

	event, _ := parser.NextHexInt()
	switch event {
	case 0x60:
		p.AddAlarm(protocol.AlarmLock)
	case 0x61:
		p.AddAlarm(protocol.AlarmUnlock)
	}
	p.Set(protocol.KeyEvent, event)

	res.Identify = parser.Next()
	s.UniqueID = res.Identify

	p.DeviceTime = parser.NextDateTime(groupc.DMYHMS, nil, s.Time())
	parser.SetInt(p, protocol.KeyRSSI)
	power, _ := parser.NextInt()
	p.Set(protocol.KeyPower, float64(power)/100.0)
	battery, _ := parser.NextInt()
	p.Set(protocol.KeyBattery, float64(battery)/100.0)
	parser.SetHexInt(p, protocol.KeyInput)
	parser.SetHexInt(p, protocol.PrefixOut)
	parser.SetHexInt(p, protocol.KeyFuel)
	parser.SetHexInt(p, "weight")
	if v, ok := parser.NextHexLong(); ok {
		p.Set(protocol.KeyStatus, v)
	}

	p.FixTime = parser.NextDateTime(groupc.DMYHMS, nil, s.Time())
	fix, _ := parser.NextInt()
	p.Valid = fix > 0
	p.Latitude = parser.NextCoordinate(groupc.DegDegHem)
	p.Longitude = parser.NextCoordinate(groupc.DegDegHem)
	speed, _ := parser.NextInt()
	groupc.SpeedKnots(p, float64(speed))
	course, _ := parser.NextInt()
	p.Course = float64(course)

	if err := parser.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}
	res.Positions = append(res.Positions, *p)
	return res, nil
}
