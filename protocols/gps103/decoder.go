package gps103

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Gps103ProtocolDecoder@45ae7321.
// Method and branch order follow upstream. Modifications: responses are
// returned in Result.Responses (upstream writes them only when a channel
// exists); parse failures that throw upstream drop the frame with an error;
// photo data is bounded (groupc.MediaBuffer).

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

var pattern = groupc.NewBuilder().
	Text("imei:").
	Number("(d+),").        // imei
	Expression("([^,]*),"). // alarm
	GroupBegin().
	Number("(dd)/?(dd)/?(dd) ?"). // local date (yymmdd)
	Number("(dd):?(dd)(?:dd)?,"). // local time (hhmmss)
	Or().
	Number("d*,").
	GroupEnd().
	Expression("([^,]+)?,"). // rfid
	GroupBegin().
	Text("L,").
	GroupBegin().
	Text(",,").
	Number("(x+),,").  // lac
	Number("(x+),,,"). // cid
	GroupEndSuffix("?").
	Or().
	Text("F,").
	GroupBegin().
	Number("(dd)(dd)(dd)(?:.d+)?"). // time utc (hhmmss)
	Or().
	Number("(?:d{1,5}.d+)?").
	GroupEnd().
	Text(",").
	Expression("([AV]),"). // validity
	Expression("([NS]),").Optional().
	Number("(d+)(dd.d+),"). // latitude (ddmm.mmmm)
	Expression("([NS]),").Optional().
	Expression("([EW]),").Optional().
	Number("(d+)(dd.d+),"). // longitude (dddmm.mmmm)
	Expression("([EW])?,").Optional().
	Number("(d+.?d*)?").Optional().    // speed
	Number(",(d+.?d*)?").Optional().   // course
	Number(",(-?d+.?d*)?").Optional(). // altitude
	Number(",([01])?").Optional().     // ignition
	Number(",([01])?").Optional().     // door
	GroupBegin().
	Number(",(?:(d+.d+)%)?").    // fuel 1
	Number(",(?:(d+.d+)%|d+)?"). // fuel 2
	GroupEndSuffix("?").
	Number(",([-+]?d+)?").Optional(). // temperature
	GroupEnd().
	Any().
	Compile()

var patternOBD = groupc.NewBuilder().
	Text("imei:").
	Number("(d+),"). // imei
	Expression("OBD,").
	Number("(dd)(dd)(dd)").         // date (yymmdd)
	Number("(dd)(dd)(dd),").        // time (hhmmss)
	Number("(d+)?,").               // odometer
	Number("(d+.d+)?,").            // fuel instant
	Number("(d+.d+)?,").            // fuel average
	Number("(d+)?,").               // hours
	Number("(d+),").                // speed
	Number("(d+.?d*%),").           // power load
	Number("(?:([-+]?d+)|[-+]?),"). // temperature
	Number("(d+.?d*%),").           // throttle
	Number("(d+),").                // rpm
	Number("(d+.d+),").             // battery
	Number("([^;]*)").              // dtcs
	Any().
	Compile()

var patternAlt = groupc.NewBuilder().
	Text("imei:").
	Number("(d+),"). // imei
	Expression("[^,]+,").
	Expression("(?:-+|(.+)),"). // event
	Expression("(?:-+|(.+)),"). // sensor id
	Expression("(?:-+|(.+)),"). // sensor voltage
	Number("(dd)(dd)(dd),").    // time (hhmmss)
	Number("(dd)(dd)(dd),").    // date (ddmmyy)
	Number("(d+),").            // rssi
	Number("(d),").             // gps status
	Number("(-?d+.d+),").       // latitude
	Number("(-?d+.d+),").       // longitude
	Number("(d+),").            // speed
	Number("(d+),").            // course
	Number("(-?d+),").          // altitude
	Number("(d+.d+),").         // hdop
	Number("(d+),").            // satellites
	Number("([01]),").          // ignition
	Number("([01]),").          // charge
	Expression("(?:-+|(.+))").  // error
	Any().
	Compile()

var patternHandshake = groupc.MustCompile(`imei:(\d+),`)

const keyPhotoPackets = "gps103.photoPackets"

func decodeAlarm(value string) string {
	if strings.HasPrefix(value, "T:") {
		return protocol.AlarmTemperature
	} else if strings.HasPrefix(value, "oil") {
		return protocol.AlarmFuelLeak
	}
	switch value {
	case "help me":
		return protocol.AlarmSOS
	case "low battery":
		return protocol.AlarmLowBattery
	case "stockade":
		return protocol.AlarmGeofence
	case "move":
		return protocol.AlarmMovement
	case "speed":
		return protocol.AlarmOverspeed
	case "door alarm":
		return protocol.AlarmDoor
	case "ac alarm":
		return protocol.AlarmPowerCut
	case "accident alarm":
		return protocol.AlarmAccident
	case "sensor alarm":
		return protocol.AlarmVibration
	case "bonnet alarm":
		return protocol.AlarmBonnet
	case "footbrake alarm":
		return protocol.AlarmFootBrake
	case "DTC":
		return protocol.AlarmFault
	}
	return ""
}

type decoder struct {
	s   *protocol.Session
	res *protocol.Result
}

func (d *decoder) identify(id string) {
	d.res.Identify = id
	d.s.UniqueID = id
}

func (d *decoder) respond(policy protocol.AckPolicy, msg string) {
	d.res.Responses = append(d.res.Responses, []byte(msg))
	d.res.AckPolicy = policy
}

func (d *decoder) decodeRegular(sentence string) (*protocol.Position, error) {
	parser := pattern.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	imei := parser.Next()
	d.identify(imei)
	p := groupc.NewPosition()

	alarm := parser.Next()
	p.AddAlarm(decodeAlarm(alarm))
	switch {
	case alarm == "help me":
		d.respond(protocol.AckAfterCommit, "**,imei:"+imei+",E;")
	case strings.HasPrefix(alarm, "vt"):
		n, err := groupc.ParseJavaInt(alarm[2:], 10)
		if err != nil {
			return nil, fmt.Errorf("%w: gps103 photo packets: %v", protocol.ErrInvalidFrame, err)
		}
		d.s.SetValue(keyPhotoPackets, n)
		groupc.NewMedia(d.s, ID)
	case alarm == "acc on":
		p.Set(protocol.KeyIgnition, true)
	case alarm == "acc off":
		p.Set(protocol.KeyIgnition, false)
	case strings.HasPrefix(alarm, "T:"):
		v, err := groupc.ParseJavaDouble(alarm[2:])
		if err != nil {
			return nil, fmt.Errorf("%w: gps103 temperature: %v", protocol.ErrInvalidFrame, err)
		}
		p.Set(protocol.PrefixTemp+"1", v)
	case strings.HasPrefix(alarm, "oil "):
		v, err := groupc.ParseJavaDouble(alarm[4:])
		if err != nil {
			return nil, fmt.Errorf("%w: gps103 fuel: %v", protocol.ErrInvalidFrame, err)
		}
		p.Set(protocol.KeyFuel, v)
	case !p.Has(protocol.KeyAlarm) && alarm != "tracker":
		groupc.SetString(p, protocol.KeyEvent, alarm)
	}

	date := groupc.NewDateBuilder(nil).SetDate(parser.NextIntDef(0), parser.NextIntDef(0), parser.NextIntDef(0))
	localHours := parser.NextIntDef(0)
	localMinutes := parser.NextIntDef(0)

	rfid := parser.Next()
	if alarm == "rfid" {
		groupc.SetString(p, protocol.KeyDriverUniqueID, rfid)
	}

	if parser.HasNextN(2) {
		lac := parser.NextHexIntDef(0)
		cid := parser.NextHexIntDef(0)
		p.Network = groupc.NetworkOf(groupc.CellFromLacCid(d.s, lac, int64(cid)))
	}

	if parser.HasNextAny(20) {
		utcHours, hok := parser.NextOK()
		utcMinutes, mok := parser.NextOK()
		date.SetTime(localHours, localMinutes, parser.NextIntDef(0))
		// Timezone calculation
		if hok && mok {
			uh, err1 := groupc.ParseJavaInt(utcHours, 10)
			um, err2 := groupc.ParseJavaInt(utcMinutes, 10)
			if err1 != nil || err2 != nil {
				return nil, fmt.Errorf("%w: gps103 utc time", protocol.ErrInvalidFrame)
			}
			deltaMinutes := (localHours - uh) * 60
			deltaMinutes += localMinutes - um
			if deltaMinutes <= -12*60 {
				deltaMinutes += 24 * 60
			} else if deltaMinutes > 12*60 {
				deltaMinutes -= 24 * 60
			}
			date.AddMinute(-deltaMinutes)
		}
		groupc.SetTime(p, date.Date())
		p.Valid = parser.NextNonNull() == "A"
		p.FixTime = p.DeviceTime
		p.Latitude = parser.NextCoordinate(groupc.HemDegMinHem)
		p.Longitude = parser.NextCoordinate(groupc.HemDegMinHem)
		groupc.SpeedKnots(p, parser.NextDoubleDef(0))
		p.Course = parser.NextDoubleDef(0)
		p.Altitude = parser.NextDoubleDef(0)

		if parser.HasNext() {
			v, _ := parser.NextInt()
			p.Set(protocol.KeyIgnition, v == 1)
		}
		if parser.HasNext() {
			v, _ := parser.NextInt()
			p.Set(protocol.KeyDoor, v == 1)
		}
		parser.SetDouble(p, "fuel1")
		parser.SetDouble(p, "fuel2")
		parser.SetInt(p, protocol.PrefixTemp+"1")
	} else {
		groupc.LastLocation(p, nil)
	}
	if err := parser.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}
	return p, nil
}

func (d *decoder) decodeOBD(sentence string) (*protocol.Position, error) {
	parser := patternOBD.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	d.identify(parser.Next())
	p := groupc.NewPosition()

	t := parser.NextDateTimeDefault()
	groupc.LastLocation(p, &t)

	p.Set(protocol.KeyOdometer, parser.NextIntDef(0))
	parser.NextDoubleDef(0) // instant fuel consumption
	p.Set(protocol.KeyFuelConsumption, parser.NextDoubleDef(0))
	if parser.HasNext() {
		v, _ := parser.NextInt()
		p.Set(protocol.KeyHours, protocol.MsFromHours(float64(v)))
	}
	p.Set(protocol.KeyOBDSpeed, parser.NextIntDef(0))
	parser.SetString(p, protocol.KeyEngineLoad)
	parser.SetInt(p, protocol.KeyCoolantTemp)
	parser.SetString(p, protocol.KeyThrottle)
	p.Set(protocol.KeyRPM, parser.NextIntDef(0))
	p.Set(protocol.KeyBattery, parser.NextDoubleDef(0))
	groupc.SetString(p, protocol.KeyDTCs, strings.TrimFunc(strings.ReplaceAll(parser.NextNonNull(), ",", " "), isJavaTrim))
	if err := parser.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}
	return p, nil
}

func isJavaTrim(r rune) bool { return r <= ' ' }

func (d *decoder) decodeAlternative(sentence string) (*protocol.Position, error) {
	parser := patternAlt.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	d.identify(parser.Next())
	p := groupc.NewPosition()

	parser.SetString(p, protocol.KeyEvent)
	parser.SetString(p, "sensorId")
	parser.SetDouble(p, "sensorVoltage")
	groupc.SetTime(p, parser.NextDateTime(groupc.HMSDMY, nil, d.s.Time()))
	parser.SetInt(p, protocol.KeyRSSI)
	v, _ := parser.NextInt()
	p.Valid = v > 0
	p.Latitude, _ = parser.NextDouble()
	p.Longitude, _ = parser.NextDouble()
	speed, _ := parser.NextInt()
	p.Speed = protocol.MpsFromKph(float64(speed))
	course, _ := parser.NextInt()
	p.Course = float64(course)
	alt, _ := parser.NextInt()
	p.Altitude = float64(alt)
	parser.SetDouble(p, protocol.KeyHDOP)
	parser.SetInt(p, protocol.KeySatellites)
	ign, _ := parser.NextInt()
	p.Set(protocol.KeyIgnition, ign > 0)
	charge, _ := parser.NextInt()
	p.Set(protocol.KeyCharge, charge > 0)
	parser.SetString(p, "error")
	if err := parser.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}
	return p, nil
}

func (d *decoder) decodePhoto(sentence string) (*protocol.Position, error) {
	if len(sentence) < 24 {
		return nil, fmt.Errorf("%w: gps103 photo too short", protocol.ErrInvalidFrame)
	}
	imei := sentence[5 : 5+15]
	d.identify(imei)
	end := len(sentence)
	if strings.HasSuffix(sentence, ";") {
		end--
	}
	if end < 24 {
		return nil, fmt.Errorf("%w: gps103 photo too short", protocol.ErrInvalidFrame)
	}
	buf, ok := groupc.ParseHex(sentence[24:end])
	if !ok || len(buf) < 4 {
		return nil, fmt.Errorf("%w: gps103 photo data", protocol.ErrInvalidFrame)
	}
	index := int(buf[0]) | int(buf[1])<<8
	data := buf[4:]
	media := groupc.Media(d.s, ID)
	if media == nil {
		return nil, fmt.Errorf("%w: gps103 photo without vt header", protocol.ErrInvalidFrame)
	}
	if len(data) < 2 {
		return nil, fmt.Errorf("%w: gps103 photo chunk", protocol.ErrInvalidFrame)
	}
	if err := media.Write(data[:len(data)-2]); err != nil {
		groupc.ReleaseMedia(d.s, ID)
		return nil, fmt.Errorf("%w: %v", protocol.ErrFrameTooLarge, err)
	}
	packets := 0
	if v, ok := d.s.Value(keyPhotoPackets); ok {
		packets, _ = v.(int)
	}
	if index+1 >= packets {
		p := groupc.NewPosition()
		groupc.LastLocation(p, nil)
		now := d.s.Time()
		p.Set(protocol.KeyImage, groupc.FinishMedia(d.res, d.s, ID, imei, "jpg", now, len(d.res.Positions)))
		d.s.SetValue(keyPhotoPackets, 0)
		return p, nil
	}
	return nil, nil
}

// Decode decodes one frame (TCP frame with delimiter or UDP datagram).
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	d := &decoder{s: s, res: &protocol.Result{AckPolicy: protocol.AckNone}}
	sentence := string(frame)

	if strings.Contains(sentence, "imei:") && len(sentence) <= 30 {
		d.respond(protocol.AckImmediate, "LOAD")
		if m := patternHandshake.Find(sentence); m != nil {
			d.identify(m.Group(1))
		}
		return d.res, nil
	}

	if r, _ := utf8.DecodeRuneInString(sentence); sentence != "" && unicode.IsDigit(r) {
		d.respond(protocol.AckImmediate, "ON")
		start := strings.Index(sentence, "imei:")
		if start < 0 {
			return d.res, nil
		}
		sentence = sentence[start:]
	}

	var p *protocol.Position
	var err error
	switch {
	case len(sentence) >= 23 && sentence[21:23] == "vr":
		p, err = d.decodePhoto(sentence)
	case len(sentence) < 24:
		// upstream: String.substring(21, 24) throws
		return d.res, fmt.Errorf("%w: gps103 sentence too short", protocol.ErrInvalidFrame)
	case strings.Contains(sentence[21:24], "OBD"):
		p, err = d.decodeOBD(sentence)
	case strings.HasSuffix(sentence, "*"):
		p, err = d.decodeAlternative(sentence)
	default:
		p, err = d.decodeRegular(sentence)
	}
	if err != nil {
		return d.res, err
	}
	if p != nil {
		d.res.Positions = append(d.res.Positions, *p)
	}
	return d.res, nil
}
