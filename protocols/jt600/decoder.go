package jt600

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Jt600ProtocolDecoder@45ae7321.
// Method and branch order follow upstream. Modifications: "(" frames are
// unescaped here (upstream Jt600FrameDecoder); responses are returned in
// Result.Responses; Java exceptions (buffer underflow, number format) drop
// the frame with ErrInvalidFrame.

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/protocols/internal/groupc"
)

type decoder struct {
	s   *protocol.Session
	res *protocol.Result
}

func (d *decoder) identify(id string) {
	d.res.Identify = id
	d.s.UniqueID = id
}

func (d *decoder) respond(msg string) {
	d.res.Responses = append(d.res.Responses, []byte(msg))
	d.res.AckPolicy = protocol.AckAfterCommit
}

func convertCoordinate(raw int) float64 {
	degrees := raw / 1000000
	minutes := float64(raw%1000000) / 10000.0
	return float64(degrees) + minutes/60
}

func decodeStatus(p *protocol.Position, r *binary.Reader) {
	value := int64(r.U8())
	p.Set(protocol.KeyIgnition, groupc.BitCheck(value, 0))
	p.Set(protocol.KeyDoor, groupc.BitCheck(value, 6))

	value = int64(r.U8())
	p.Set(protocol.KeyCharge, groupc.BitCheck(value, 0))
	p.Set(protocol.KeyBlocked, groupc.BitCheck(value, 1))
	if groupc.BitCheck(value, 2) {
		p.AddAlarm(protocol.AlarmSOS)
	}
	if groupc.BitCheck(value, 3) || groupc.BitCheck(value, 4) {
		p.AddAlarm(protocol.AlarmGPSAntennaCut)
	}
	if groupc.BitCheck(value, 4) {
		p.AddAlarm(protocol.AlarmOverspeed)
	}

	value = int64(r.U8())
	if groupc.BitCheck(value, 2) {
		p.AddAlarm(protocol.AlarmFatigueDriving)
	}
	if groupc.BitCheck(value, 3) {
		p.AddAlarm(protocol.AlarmTow)
	}
	r.U8() // reserved
}

func decodeBinaryLocation(r *binary.Reader, p *protocol.Position) {
	date := groupc.NewDateBuilder(nil).
		SetDay(groupc.BcdInt(r, 2)).
		SetMonth(groupc.BcdInt(r, 2)).
		SetYear(groupc.BcdInt(r, 2)).
		SetHour(groupc.BcdInt(r, 2)).
		SetMinute(groupc.BcdInt(r, 2)).
		SetSecond(groupc.BcdInt(r, 2))
	groupc.SetTime(p, date.Date())

	latitude := convertCoordinate(groupc.BcdInt(r, 8))
	longitude := convertCoordinate(groupc.BcdInt(r, 9))

	flags := int64(r.U8())
	p.Valid = groupc.BitCheck(flags, 0)
	if groupc.BitCheck(flags, 1) {
		p.Latitude = latitude
	} else {
		p.Latitude = -latitude
	}
	if groupc.BitCheck(flags, 2) {
		p.Longitude = longitude
	} else {
		p.Longitude = -longitude
	}

	groupc.SpeedKnots(p, float64(groupc.BcdInt(r, 2)))
	p.Course = float64(r.U8()) * 2.0
}

func addAlarmIf(p *protocol.Position, cond bool, alarm string) {
	if cond {
		p.AddAlarm(alarm)
	}
}

func (d *decoder) decodeBinary(buf []byte) error {
	if len(buf) < 9 {
		return fmt.Errorf("%w: jt600 binary too short", protocol.ErrInvalidFrame)
	}
	r := binary.NewReader(buf)
	longFormat := isLongFormat(buf)
	r.U8() // header

	id := strings.TrimLeft(hex.EncodeToString(r.Read(5)), "0")
	d.identify(id)

	protocolVersion := 0
	if longFormat {
		protocolVersion = int(r.U8())
	}
	version := int(r.U8()) >> 4
	r.U16() // length

	responseRequired := false
	for r.Remaining() >= 17 && r.Err() == nil {
		p := groupc.NewPosition()
		decodeBinaryLocation(r, p)

		switch {
		case longFormat:
			p.Set(protocol.KeyOdometer, int64(r.U32())*1000)
			p.Set(protocol.KeySatellites, int(r.U8()))
			r.U32() // vehicle id combined

			status := int64(r.U16())
			addAlarmIf(p, groupc.BitCheck(status, 1), protocol.AlarmGeofenceEnter)
			addAlarmIf(p, groupc.BitCheck(status, 2), protocol.AlarmGeofenceExit)
			addAlarmIf(p, groupc.BitCheck(status, 3), protocol.AlarmPowerCut)
			addAlarmIf(p, groupc.BitCheck(status, 4), protocol.AlarmVibration)
			if groupc.BitCheck(status, 5) {
				responseRequired = true
			}
			p.Set(protocol.KeyBlocked, groupc.BitCheck(status, 7))
			addAlarmIf(p, groupc.BitCheck(status, 8+3), protocol.AlarmLowBattery)
			addAlarmIf(p, groupc.BitCheck(status, 8+6), protocol.AlarmFault)
			p.Set(protocol.KeyStatus, int(status))

			battery := int(r.U8())
			if battery == 0xff {
				p.Set(protocol.KeyCharge, true)
			} else {
				p.Set(protocol.KeyBatteryLevel, battery)
			}

			cid := int64(r.U16())
			lac := int64(r.U16())
			cell := groupc.CellFromLacCid(d.s, int(lac), cid)
			cell.Signal = groupc.SignalStrength(int(r.U8()))
			p.Network = groupc.NetworkOf(cell)

			if protocolVersion == 0x17 || protocolVersion == 0x19 {
				r.U8()    // geofence id
				r.Skip(3) // reserved
				r.Skip(r.Remaining() - 1)
			}
		case version == 1:
			p.Set(protocol.KeySatellites, int(r.U8()))
			p.Set(protocol.KeyPower, int(r.U8()))
			r.U8() // other flags and sensors
			p.Altitude = float64(r.U16())
			cid := int(r.U16())
			lac := int(r.U16())
			rssi := int(r.U8())
			if cid != 0 && lac != 0 {
				cell := groupc.CellFromLacCid(d.s, lac, int64(cid))
				cell.Signal = groupc.SignalStrength(rssi)
				p.Network = groupc.NetworkOf(cell)
			} else {
				p.Set(protocol.KeyRSSI, rssi)
			}
		case version == 2:
			fuel := int(r.U8()) << 8
			decodeStatus(p, r)
			p.Set(protocol.KeyOdometer, int64(r.U32())*1000)
			fuel += int(r.U8())
			p.Set(protocol.KeyFuel, fuel)
		case version == 3:
			bits := groupc.NewBitBuffer(r)
			p.Set("fuel1", bits.ReadUnsigned(12))
			p.Set("fuel2", bits.ReadUnsigned(12))
			p.Set("fuel3", bits.ReadUnsigned(12))
			p.Set(protocol.KeyOdometer, bits.ReadUnsigned(20)*1000)
			status := bits.ReadUnsigned(24)
			p.Set(protocol.KeyIgnition, groupc.BitCheck(int64(status), 0))
			p.Set(protocol.KeyStatus, status)
		}
		if r.Err() != nil {
			break
		}
		d.res.Positions = append(d.res.Positions, *p)
	}

	index := int(r.U8())
	if r.Err() != nil {
		d.res.Positions = nil
		return fmt.Errorf("%w: jt600 binary: %v", protocol.ErrInvalidFrame, r.Err())
	}
	if responseRequired {
		if protocolVersion < 0x19 {
			d.respond("(P35)")
		} else {
			d.respond("(P69,0," + strconv.Itoa(index) + ")")
		}
	}
	return nil
}

var patternW01 = groupc.NewBuilder().
	Text("(").
	Number("(d+),").           // id
	Text("W01,").              // type
	Number("(ddd)(dd.dddd),"). // longitude
	Expression("([EW]),").
	Number("(dd)(dd.dddd),"). // latitude
	Expression("([NS]),").
	Expression("([AV]),").   // validity
	Number("(dd)(dd)(dd),"). // date (ddmmyy)
	Number("(dd)(dd)(dd),"). // time (hhmmss)
	Number("(d+),").         // speed
	Number("(d+),").         // course
	Number("(d+),").         // power
	Number("(d+),").         // gps signal
	Number("(d+),").         // gsm signal
	Number("(d+),").         // alert type
	Any().
	Compile()

func (d *decoder) decodeW01(sentence string) (*protocol.Position, error) {
	parser := patternW01.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	d.identify(parser.Next())
	p := groupc.NewPosition()

	p.Longitude = parser.NextCoordinateDefault()
	p.Latitude = parser.NextCoordinateDefault()
	p.Valid = parser.NextNonNull() == "A"
	groupc.SetTime(p, parser.NextDateTime(groupc.DMYHMS, nil, d.s.Time()))
	p.Speed = protocol.MpsFromKph(parser.NextDoubleDef(0))
	p.Course = parser.NextDoubleDef(0)

	p.Set(protocol.KeyPower, parser.NextDoubleDef(0))
	p.Set(protocol.KeyGPS, parser.NextIntDef(0))
	p.Set(protocol.KeyRSSI, parser.NextIntDef(0))
	p.Set("alertType", parser.NextIntDef(0))
	return p, parseErr(parser)
}

var patternU01 = groupc.NewBuilder().
	Text("(").
	Number("(d+),").            // id
	Number("(Udd),").           // type
	Number("d+,").Optional().   // alarm
	Number("(dd)(dd)(dd),").    // date (ddmmyy)
	Number("(dd)(dd)(dd),").    // time (hhmmss)
	Expression("([TF]),").      // validity
	Number("(d+.d+),([NS]),").  // latitude
	Number("(d+.d+),([EW]),").  // longitude
	Number("(d+.?d*),").        // speed
	Number("(d+),").            // course
	Number("(d+),").            // satellites
	Number("(d+)%,").           // battery
	Expression("([01]+),").     // status
	Number("(d+),").            // cid
	Number("(d+),").            // lac
	Number("(d+),").            // gsm signal
	Number("(d+),").            // odometer
	Number("(d+)").             // serial number
	Number(",(xx)").Optional(). // checksum
	Any().
	Compile()

func (d *decoder) decodeU01(sentence string) (*protocol.Position, error) {
	parser := patternU01.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	d.identify(parser.Next())
	typ := parser.Next()
	p := groupc.NewPosition()

	groupc.SetTime(p, parser.NextDateTime(groupc.DMYHMS, nil, d.s.Time()))
	p.Valid = parser.NextNonNull() == "T"
	p.Latitude = parser.NextCoordinate(groupc.DegHem)
	p.Longitude = parser.NextCoordinate(groupc.DegHem)

	p.Speed = protocol.MpsFromMph(parser.NextDoubleDef(0))
	p.Course = parser.NextDoubleDef(0)

	p.Set(protocol.KeySatellites, parser.NextIntDef(0))
	p.Set(protocol.KeyBatteryLevel, parser.NextIntDef(0))
	p.Set(protocol.KeyStatus, parser.NextBinIntDef(0))

	cid := parser.NextIntDef(0)
	lac := parser.NextIntDef(0)
	cell := groupc.CellFromLacCid(d.s, lac, int64(cid))
	cell.Signal = groupc.SignalStrength(parser.NextIntDef(0))
	p.Network = groupc.NetworkOf(cell)

	p.Set(protocol.KeyOdometer, parser.NextLongDef(0)*1000)
	p.Set(protocol.KeyIndex, parser.NextIntDef(0))

	if err := parseErr(parser); err != nil {
		return nil, err
	}
	switch typ {
	case "U01", "U02", "U03":
		d.respond("(S39)")
	case "U06":
		d.respond("(S20)")
	}
	return p, nil
}

var patternP45 = groupc.NewBuilder().
	Text("(").
	Number("(d+),").           // id
	Text("P45,").              // type
	Number("(dd)(dd)(dd),").   // date (ddmmyy)
	Number("(dd)(dd)(dd),").   // time (hhmmss)
	Number("(d+.d+),([NS]),"). // latitude
	Number("(d+.d+),([EW]),"). // longitude
	Expression("([AV]),").     // validity
	Number("(d+),").           // speed
	Number("(d+),").           // course
	Number("(d+),").           // event source
	Number("d+,").             // unlock verification
	Number("(d+),").           // rfid
	Number("d+,").             // password verification
	Number("d+,").             // incorrect password count
	Number("(d+)").            // index
	Any().
	Compile()

func (d *decoder) decodeP45(sentence string) (*protocol.Position, error) {
	parser := patternP45.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	d.identify(parser.Next())
	p := groupc.NewPosition()

	groupc.SetTime(p, parser.NextDateTime(groupc.DMYHMS, nil, d.s.Time()))
	p.Latitude = parser.NextCoordinate(groupc.DegHem)
	p.Longitude = parser.NextCoordinate(groupc.DegHem)
	p.Valid = parser.NextNonNull() == "A"
	speed, _ := parser.NextDouble()
	p.Speed = protocol.MpsFromMph(speed)
	p.Course, _ = parser.NextDouble()

	parser.SetInt(p, "eventSource")
	if rfid := parser.Next(); rfid != "0000000000" {
		groupc.SetString(p, protocol.KeyDriverUniqueID, rfid)
	}
	index, _ := parser.NextInt()
	if err := parseErr(parser); err != nil {
		return nil, err
	}
	d.respond("(P69,0," + strconv.Itoa(index) + ")")
	return p, nil
}

// indexFrom is Netty ByteBuf.indexOf(from, writerIndex, value) for from >= 0.
func indexFrom(b []byte, from int, c byte) int {
	if from < 0 {
		from = 0
	}
	if from >= len(b) {
		return -1
	}
	i := bytes.IndexByte(b[from:], c)
	if i < 0 {
		return -1
	}
	return from + i
}

func (d *decoder) decodePeripherals(buf []byte) (*protocol.Position, error) {
	if len(buf) < 11 {
		return nil, fmt.Errorf("%w: jt600 peripherals too short", protocol.ErrInvalidFrame)
	}
	d.identify(string(buf[1:11]))
	p := groupc.NewPosition()

	start := 0
	for i := 0; i < 6; i++ {
		start = indexFrom(buf, start+1, ',')
	}
	r := binary.NewReader(buf)
	r.Seek(start + 1)
	decodeBinaryLocation(r, p)
	r.Skip(6) // sensor time
	r.Skip(5) // sensor id
	r.U8()    // sensor index
	p.Set("sensorBattery", float64(r.U16())/100.0)
	p.Set("sensorBatteryLevel", int(r.U8()))
	p.Set("sensorRssi", -int(r.U8()))

	if typ := r.U8(); typ == 1 {
		temperature := int(r.U16())
		if temperature != 0xffff {
			value := temperature & 0xfff
			if temperature&0xf000 > 0 {
				value = -value
			}
			p.Set(protocol.PrefixTemp+"1", float64(value)/10.0)
		}
		p.Set(protocol.KeyHumidity, int(r.U8()))
		r.U16() // data count
		r.U8()  // status
	}
	if r.Err() != nil {
		return nil, fmt.Errorf("%w: jt600 peripherals: %v", protocol.ErrInvalidFrame, r.Err())
	}
	return p, nil
}

func parseErr(p *groupc.Parser) error {
	if err := p.Err(); err != nil {
		return fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}
	return nil
}

// Decode decodes one frame.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	d := &decoder{s: s, res: &protocol.Result{AckPolicy: protocol.AckNone}}
	if len(frame) == 0 {
		return nil, fmt.Errorf("%w: jt600 empty frame", protocol.ErrInvalidFrame)
	}
	var p *protocol.Position
	var err error
	switch frame[0] {
	case '$':
		if err := d.decodeBinary(frame); err != nil {
			return nil, err
		}
		return d.res, nil
	case '(':
		buf := Unescape(frame)
		if i := bytes.Index(buf, []byte("WLNET,5,")); i > 0 {
			p, err = d.decodePeripherals(buf)
			break
		}
		sentence := string(buf)
		switch {
		case strings.Contains(sentence, "W01"):
			p, err = d.decodeW01(sentence)
		case strings.Contains(sentence, "P45"):
			p, err = d.decodeP45(sentence)
		default:
			p, err = d.decodeU01(sentence)
		}
	default:
		return d.res, nil
	}
	if err != nil {
		return nil, err
	}
	if p != nil {
		d.res.Positions = append(d.res.Positions, *p)
	}
	return d.res, nil
}
