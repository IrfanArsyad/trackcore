package startek

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.StartekProtocolDecoder@45ae7321.
// Modifications: Java exceptions (number parsing, array bounds) drop the
// frame with a decode error.

import (
	"fmt"
	"strconv"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

var pattern = groupc.NewBuilder().
	Text("&&").
	Expression(".").    // index
	Number("d+,").      // length
	Number("(d+),").    // imei
	Number("(xxx),").   // type
	Expression("(.+)"). // content
	Number("xx").       // checksum
	Text("\r\n").
	Compile()

var patternPosition = groupc.NewBuilder().
	Number("(d+),").         // event
	Expression("([^,]+)?,"). // event data
	Number("(dd)(dd)(dd)").  // date (yymmdd)
	Number("(dd)(dd)(dd),"). // time (hhmmss)
	Expression("([AV]),").   // valid
	Number("(-?d+.d+),").    // latitude
	Number("(-?d+.d+),").    // longitude
	Number("(d+),").         // satellites
	Number("(d+.d+),").      // hdop
	Number("(d+),").         // speed
	Number("(d+),").         // course
	Number("(-?d+),").       // altitude
	Number("(d+),").         // odometer
	Number("(d+)|").         // mcc
	Number("(d+)|").         // mnc
	Number("(x+)|").         // lac
	Number("(x+),").         // cid
	Number("(d+),").         // rssi
	Number("(x+),").         // status
	Number("(x+),").         // inputs
	Number("(x+),").         // outputs
	Number("(x+)|").         // power
	Number("(x+)").          // battery
	Expression("([^,]+)?").  // adc
	GroupBegin().
	Number(",d+").           // extended
	Expression(",([^,]+)?"). // fuel
	GroupBegin().
	Expression(",([^,]+)?"). // temperature
	GroupBegin().
	Text(",").
	GroupBegin().
	Number("(d+)?|").              // rpm
	Number("(d+)?|").              // engine load
	Number("(d+)?|").              // maf flow
	Number("(d+)?|").              // intake pressure
	Number("(d+)?|").              // intake temperature
	Number("(d+)?|").              // throttle
	Number("(d+)?|").              // coolant temperature
	Number("(d+)?|").              // instant fuel
	Number("(d+)[%L]").Optional(). // fuel level
	GroupEndSuffix("?").
	Expression(",([^,]{20,})").Optional(). // driver id
	Number(",(d+)").Optional().            // hours
	GroupEndSuffix("?").
	GroupEndSuffix("?").
	GroupEndSuffix("?").
	Any().
	Compile()

func decodeAlarm(value int) string {
	switch value {
	case 1:
		return protocol.AlarmSOS
	case 5, 6:
		return protocol.AlarmDoor
	case 17:
		return protocol.AlarmLowPower
	case 18:
		return protocol.AlarmPowerCut
	case 19:
		return protocol.AlarmPowerRestored
	case 39:
		return protocol.AlarmAcceleration
	case 40:
		return protocol.AlarmBraking
	case 41:
		return protocol.AlarmCornering
	}
	return ""
}

// Decode implements protocol.Adapter.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	res := &protocol.Result{AckPolicy: protocol.AckNone}
	parser := pattern.Matches(string(frame))
	if parser == nil {
		return res, nil
	}
	res.Identify = parser.Next()
	s.UniqueID = res.Identify

	typ := parser.Next()
	content := parser.Next()
	var p *protocol.Position
	var err error
	switch typ {
	case "000":
		p, err = decodePosition(content)
	case "710":
		p, err = decodeSerial(content)
	default:
		p = groupc.NewPosition()
		groupc.LastLocation(p, nil)
		groupc.SetString(p, protocol.KeyType, typ)
		groupc.SetString(p, protocol.KeyResult, content)
	}
	if err != nil {
		return nil, err
	}
	if p != nil {
		res.Positions = append(res.Positions, *p)
	}
	return res, nil
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: startek "+format, append([]any{protocol.ErrInvalidFrame}, args...)...)
}

func decodePosition(content string) (*protocol.Position, error) {
	parser := patternPosition.Matches(content)
	if parser == nil {
		return nil, nil
	}
	p := groupc.NewPosition()

	event := parser.NextIntDef(0)
	eventData := parser.Next()
	p.Set(protocol.KeyEvent, event)
	if event == 53 {
		groupc.SetString(p, protocol.KeyDriverUniqueID, eventData)
	} else {
		p.AddAlarm(decodeAlarm(event))
	}

	groupc.SetTime(p, parser.NextDateTimeDefault())
	p.Valid = parser.Next() == "A"
	p.Latitude = parser.NextDoubleDef(0)
	p.Longitude = parser.NextDoubleDef(0)

	parser.SetInt(p, protocol.KeySatellites)
	parser.SetDouble(p, protocol.KeyHDOP)

	p.Speed = protocol.MpsFromKph(float64(parser.NextIntDef(0)))
	p.Course = float64(parser.NextIntDef(0))
	p.Altitude = float64(parser.NextIntDef(0))

	parser.SetLong(p, protocol.KeyOdometer)

	mcc := parser.NextIntDef(0)
	mnc := parser.NextIntDef(0)
	lac := parser.NextHexIntDef(0)
	cid := parser.NextHexIntDef(0)
	rssi := parser.NextIntDef(0)
	p.Network = groupc.NetworkOf(protocol.CellTower{
		MCC: mcc, MNC: mnc, LAC: int64(lac), CellID: int64(cid), Signal: groupc.SignalStrength(rssi),
	})

	parser.SetHexInt(p, protocol.KeyStatus)

	input := parser.NextHexIntDef(0)
	output := parser.NextHexIntDef(0)
	p.Set(protocol.KeyIgnition, groupc.BitCheck(int64(input), 1))
	p.Set(protocol.KeyDoor, groupc.BitCheck(int64(input), 2))
	p.Set(protocol.KeyInput, input)
	p.Set(protocol.KeyOutput, output)

	p.Set(protocol.KeyPower, float64(parser.NextHexIntDef(0))/100.0)
	p.Set(protocol.KeyBattery, float64(parser.NextHexIntDef(0))/100.0)

	if parser.HasNext() {
		adc := groupc.Split(parser.Next(), "|")
		for i := 1; i < len(adc); i++ {
			v, err := groupc.ParseJavaInt(adc[i], 16)
			if err != nil {
				return nil, invalid("adc %q", adc[i])
			}
			p.Set(protocol.PrefixADC+strconv.Itoa(i+1), float64(v)/100.0)
		}
	}

	if parser.HasNext() {
		for _, fuel := range groupc.Split(parser.Next(), "|") {
			index, value, err := indexedHex(fuel)
			if err != nil {
				return nil, invalid("fuel %q", fuel)
			}
			p.Set("fuel"+strconv.Itoa(index), float64(value)/10.0)
		}
	}

	if parser.HasNext() {
		for _, temperature := range groupc.Split(parser.Next(), "|") {
			index, value, err := indexedHex(temperature)
			if err != nil {
				return nil, invalid("temperature %q", temperature)
			}
			converted := float64(groupc.BitTo(int64(value), 15))
			if groupc.BitCheck(int64(value), 15) {
				converted = -converted
			}
			p.Set(protocol.PrefixTemp+strconv.Itoa(index), converted/10.0)
		}
	}

	if parser.HasNextAny(9) {
		parser.SetInt(p, protocol.KeyRPM)
		parser.SetInt(p, protocol.KeyEngineLoad)
		parser.SetInt(p, "airFlow")
		parser.SetInt(p, "airPressure")
		if parser.HasNext() {
			p.Set("airTemp", parser.NextIntDef(0)-40)
		}
		parser.SetInt(p, protocol.KeyThrottle)
		if parser.HasNext() {
			p.Set(protocol.KeyCoolantTemp, parser.NextIntDef(0)-40)
		}
		if parser.HasNext() {
			p.Set(protocol.KeyFuelConsumption, float64(parser.NextIntDef(0))/10.0)
		}
		parser.SetInt(p, protocol.KeyFuel)
	}

	if parser.HasNext() {
		groupc.SetString(p, protocol.KeyDriverUniqueID, parser.Next())
	}

	if parser.HasNext() {
		p.Set(protocol.KeyHours, int64(parser.NextIntDef(0))*1000)
	}

	if err := parser.Err(); err != nil {
		return nil, invalid("%v", err)
	}
	return p, nil
}

// indexedHex parses "<2 decimal digits index><hex value>" (fuel and
// temperature sensor entries).
func indexedHex(s string) (int, int, error) {
	if len(s) < 2 {
		return 0, 0, fmt.Errorf("short value")
	}
	index, err := groupc.ParseJavaInt(s[:2], 10)
	if err != nil {
		return 0, 0, err
	}
	value, err := groupc.ParseJavaInt(s[2:], 16)
	if err != nil {
		return 0, 0, err
	}
	return index, value, nil
}

// fields reads comma separated values like the upstream values[index++]
// sequence; the first failure (missing value or parse error) is kept.
type fields struct {
	values []string
	index  int
	err    error
}

func (f *fields) skip(n int) { f.index += n }

func (f *fields) next() string {
	if f.err != nil {
		return ""
	}
	if f.index >= len(f.values) {
		f.err = fmt.Errorf("value %d missing", f.index)
		return ""
	}
	v := f.values[f.index]
	f.index++
	return v
}

func (f *fields) double() float64 {
	v := f.next()
	if f.err != nil {
		return 0
	}
	d, err := groupc.ParseJavaDouble(v)
	if err != nil {
		f.err = err
	}
	return d
}

func (f *fields) int() int {
	v := f.next()
	if f.err != nil {
		return 0
	}
	n, err := groupc.ParseJavaInt(v, 10)
	if err != nil {
		f.err = err
	}
	return n
}

func decodeSerial(content string) (*protocol.Position, error) {
	p := groupc.NewPosition()
	groupc.LastLocation(p, nil)

	for _, frame := range groupc.Split(content, "\r\n") {
		f := &fields{values: groupc.Split(frame, ",")}
		switch f.next() {
		case "T1":
			f.skip(1) // speed
			p.Set(protocol.KeyRPM, f.double())
			f.skip(1) // fuel consumption
			p.Set(protocol.KeyFuel, f.double())
			f.skip(4) // axle weights
			f.skip(1) // turbo pressure
			p.Set(protocol.KeyCoolantTemp, f.int())
			f.skip(1) // accelerator pedal
			p.Set("torque", f.int())
			f.skip(1) // firmware version
			p.Set(protocol.KeyPower, f.double())
			f.skip(1) // coolant level
			p.Set("oilTemp", f.double())
			f.skip(1) // oil level
			p.Set(protocol.KeyThrottle, f.double())
			f.skip(4) // air inlet pressure, fuel tank secondary, current gear, seatbelt
			p.Set("oilPressure", f.int())
			f.skip(2) // wet tank air pressure, pto state
			ignition := f.int()
			if f.err == nil && ignition < 2 {
				p.Set(protocol.KeyIgnition, ignition > 0)
			}
			f.skip(1) // brake pedal
			p.Set("catalystLevel", f.double())
		case "T2":
			p.Set(protocol.KeyOdometer, f.double()*1000)
			f.skip(15) // fuel totals, idle/pto/cruise times, brake and clutch applications
			p.Set(protocol.KeyHours, f.int())
			f.skip(1) // time torque
			p.Set(protocol.KeyFuelConsumption, f.double())
			f.skip(1) // total cruise control distance
			p.Set(protocol.KeyFuelUsed, f.double())
		}
		if f.err != nil {
			return nil, invalid("serial %q: %v", frame, f.err)
		}
	}
	return p, nil
}
