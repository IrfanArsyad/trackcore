package jido

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.JidoProtocolDecoder@45ae7321.

import (
	"fmt"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

var pattern = groupc.NewBuilder().
	Text("*").
	Number("(d+),").                  // imei
	Number("(d+),").                  // command
	Expression("([AV]),").Optional(). // validity
	Number("(dd)(dd)(dd),").          // date (ddmmyy)
	Number("(dd)(dd)(dd),").          // time (hhmmss)
	Number("(d+)(dd.d+),").           // latitude
	Expression("([NS]),").
	Number("(d+)(dd.d+),"). // longitude
	Expression("([EW]),").
	GroupBegin().
	Number("(d+),").        // speed
	Number("(d+),").        // odometer
	Number("(d+),").        // course
	Number("(-?d+),").      // altitude
	Number("(d+),").        // satellites
	Number("d+,").          // gsm 1
	Number("d+,").          // gsm 2
	Number("([01]),").      // charging
	Number("(d+),").        // battery level
	Expression("([YKN]),"). // mode
	Number("([01]),").      // lock
	Number("[^,]+,").       // accelerometer x
	Number("[^,]+,").       // accelerometer y
	Number("[^,]+,").       // accelerometer z
	Or().
	Expression("[^,]*,"). // data
	GroupEnd().
	Number("xx"). // checksum
	Compile()

func decodeAlarm(typ int) string {
	switch typ {
	case 3:
		return protocol.AlarmLowBattery
	case 4:
		return protocol.AlarmTampering
	}
	return ""
}

// Decode decodes one frame.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	res := &protocol.Result{AckPolicy: protocol.AckNone}
	parser := pattern.Matches(string(framer.Payload(frame, s)))
	if parser == nil {
		return res, nil
	}
	res.Identify = parser.Next()
	s.UniqueID = res.Identify
	p := groupc.NewPosition()

	command, _ := parser.NextInt()
	p.AddAlarm(decodeAlarm(command))

	if parser.HasNext() {
		p.Valid = parser.Next() == "A"
	} else {
		p.Valid = true
	}
	groupc.SetTime(p, parser.NextDateTime(groupc.DMYHMS, nil, s.Time()))
	p.Latitude = parser.NextCoordinateDefault()
	p.Longitude = parser.NextCoordinateDefault()

	if parser.HasNextN(9) {
		speed, _ := parser.NextInt()
		p.Speed = protocol.MpsFromKph(float64(speed))
		parser.SetInt(p, protocol.KeyOdometer)
		course, _ := parser.NextInt()
		p.Course = float64(course)
		altitude, _ := parser.NextInt()
		p.Altitude = float64(altitude)
		parser.SetInt(p, protocol.KeySatellites)
		charge, _ := parser.NextInt()
		p.Set(protocol.KeyCharge, charge > 0)
		parser.SetInt(p, protocol.KeyBatteryLevel)
		parser.SetString(p, "mode")
		lock, _ := parser.NextInt()
		p.Set(protocol.KeyBlocked, lock > 0)
	}
	if err := parser.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}
	res.Positions = append(res.Positions, *p)
	return res, nil
}
