package techtocruz

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.TechtoCruzProtocolDecoder@45ae7321.

import (
	"fmt"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

var pattern = groupc.NewBuilder().
	Text("$$A").
	Number("d+,").             // length
	Number("(d+),").           // imei
	Number("(dd)(dd)(dd)").    // date (yymmdd)
	Number("(dd)(dd)(dd),").   // time (hhmmss)
	Expression("([AV]),").     // valid
	Expression("[^,]+,").      // manufacturer
	Expression("([^,]+),").    // license plate
	Number("(d+.d+),").        // speed
	Number("(d+),").           // odometer
	Number("(-?d+.d+),[NS],"). // latitude
	Number("(-?d+.d+),[WE],"). // longitude
	Number("(-?d+.d+),").      // altitude
	Number("(d+.d+),").        // course
	Number("(d+),").           // satellites
	Number("(d+),").           // rssi
	Number("(d+.d+),").        // power
	Number("(d+.d+),").        // battery
	Number("([01]),").         // charge
	Number("[01],").           // speed sensor
	Number("[01],").           // gps status
	Number("([01]),").         // ignition
	Number("([01]),").         // overspeed
	Any().
	Compile()

// Decode decodes one frame.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	res := &protocol.Result{AckPolicy: protocol.AckNone}
	parser := pattern.Matches(string(frame))
	if parser == nil {
		return res, nil
	}
	res.Identify = parser.Next()
	s.UniqueID = res.Identify
	p := groupc.NewPosition()

	groupc.SetTime(p, parser.NextDateTimeDefault())
	p.Valid = parser.Next() == "A"
	parser.SetString(p, "registration")
	speed, _ := parser.NextDouble()
	p.Speed = protocol.MpsFromKph(speed)
	parser.SetInt(p, protocol.KeyOdometer)
	p.Latitude, _ = parser.NextDouble()
	p.Longitude, _ = parser.NextDouble()
	p.Altitude, _ = parser.NextDouble()
	p.Course, _ = parser.NextDouble()
	parser.SetInt(p, protocol.KeySatellites)
	parser.SetInt(p, protocol.KeyRSSI)
	parser.SetDouble(p, protocol.KeyPower)
	parser.SetDouble(p, protocol.KeyBattery)
	charge, _ := parser.NextInt()
	p.Set(protocol.KeyCharge, charge > 0)
	ignition, _ := parser.NextInt()
	p.Set(protocol.KeyIgnition, ignition > 0)
	if overspeed, _ := parser.NextInt(); overspeed > 0 {
		p.AddAlarm(protocol.AlarmOverspeed)
	}
	if err := parser.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}
	res.Positions = append(res.Positions, *p)
	return res, nil
}
