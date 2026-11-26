package h02

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.H02ProtocolDecoder@45ae7321.
// Method and branch order follow upstream. Modifications: responses are
// returned in Result.Responses (upstream writes them only with a channel);
// Java exceptions drop the frame with ErrInvalidFrame; an empty id (V1 with
// "*HQ,,V1,...") uses the session identity.

import (
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/protocols/internal/groupc"
)

var pattern = groupc.NewBuilder().
	Text("*").
	Expression("..,"). // manufacturer
	Number("(d+)?,").  // imei
	GroupBegin().
	Text("V4,").
	Expression("(.*),"). // response
	Or().
	Expression("(V[^,]*),").
	GroupEnd().
	Number("(?:(dd)(dd)(dd))?,"). // time (hhmmss)
	GroupBegin().
	Expression("([ABV])?,"). // validity
	Or().
	Number("(d+),"). // coding scheme
	GroupEnd().
	GroupBegin().
	Number("-(d+)-(d+.d+),([NS]),"). // latitude
	Or().
	Number("(d*?)(d?d.d+),([NS]),"). // latitude
	Or().
	Number("(d+)(dd)(d{4}),([NS]),"). // latitude
	GroupEnd().
	GroupBegin().
	Number("-(d+)-(d+.d+),([EW]),"). // longitude
	Or().
	Number("(d*?)(d?d.d+),([EW]),"). // longitude
	Or().
	Number("(d+)(dd)(d{4}),([EW]),"). // longitude
	GroupEnd().
	Number(" *(d+.?d*),").       // speed
	Number("(d+.?d*)?,").        // course
	Number("(?:d+,)?").          // battery
	Number("(?:(dd)(dd)(dd))?"). // date (ddmmyy)
	GroupBegin().
	Text(",,").
	Expression("[^,]*,"). // phone or ip
	Number("(d+)").       // iccid
	Expression("[^,]*").  // padding
	GroupEndSuffix("?").
	GroupBegin().
	Number(",(x{8})").
	GroupBegin().
	Number(",(d+),").   // odometer
	Number("(-?d+),").  // temperature
	Number("(d+.d+),"). // fuel
	Number("(-?d+),").  // altitude
	Number("(x+),").    // lac
	Number("(x+)").     // cid
	Or().
	Text(",").
	Expression("(.*)"). // data
	Or().
	GroupEnd().
	Or().
	GroupEnd().
	Text("#").
	Compile()

var patternNBR = groupc.NewBuilder().
	Text("*").
	Expression("..,"). // manufacturer
	Number("(d+),").   // imei
	Text("NBR,").
	Number("(dd)(dd)(dd),").      // time (hhmmss)
	Number("(d+),").              // mcc
	Number("(d+),").              // mnc
	Number("d+,").                // gsm delay time
	Number("d+,").                // count
	Number("((?:d+,d+,-?d+,)+)"). // cells
	Number("(dd)(dd)(dd),").      // date (ddmmyy)
	Number("(x{8})").             // status
	Any().
	Compile()

var patternLink = groupc.NewBuilder().
	Text("*").
	Expression("..,"). // manufacturer
	Number("(d+),").   // imei
	Text("LINK,").
	Number("(dd)(dd)(dd),"). // time (hhmmss)
	Number("(d+),").         // rssi
	Number("(d+),").         // satellites
	Number("(d+),").         // battery
	Number("(d+),").         // steps
	Number("(d+),").         // turnovers
	Number("(dd)(dd)(dd),"). // date (ddmmyy)
	Number("(x{8})").        // status
	Any().
	Compile()

var patternV3 = groupc.NewBuilder().
	Text("*").
	Expression("..,"). // manufacturer
	Number("(d+),").   // imei
	Text("V3,").
	Number("(dd)(dd)(dd),"). // time (hhmmss)
	Number("(ddd)").         // mcc
	Number("(d+),").         // mnc
	Number("(d+),").         // count
	Expression("(.*),").     // cell info
	Number("(x{4}),").       // battery
	Number("d+,").           // reboot info
	Text("X,").
	Number("(dd)(dd)(dd),"). // date (ddmmyy)
	Number("(x{8})").        // status
	Text("#").Optional().
	Compile()

var patternVP1 = groupc.NewBuilder().
	Text("*hq,").
	Number("(d{15}),"). // imei
	Text("VP1,").
	GroupBegin().
	Text("V,").
	Number("(d+),").       // mcc
	Number("(d+),").       // mnc
	Expression("([^#]+)"). // cells
	Or().
	Expression("[AB],").    // validity
	Number("(d+)(dd.d+),"). // latitude
	Expression("([NS]),").
	Number("(d+)(dd.d+),"). // longitude
	Expression("([EW]),").
	Number("(d+.d+),").     // speed
	Number("(d+.d+),").     // course
	Number("(dd)(dd)(dd)"). // date (ddmmyy)
	GroupEnd().
	Any().
	Compile()

var patternHTBT = groupc.NewBuilder().
	Text("*HQ,").
	Number("(d{15}),"). // imei
	Text("HTBT,").
	Number("(d+)"). // battery
	Any().
	Compile()

var patternSMS = groupc.NewBuilder().
	Text("*HQ,").
	Number("(d+),"). // id
	Text("SMS,").
	Expression("(.+)").
	Text("#").
	Compile()

type decoder struct {
	s   *protocol.Session
	res *protocol.Result
}

func (d *decoder) identify(id string) error {
	if id == "" {
		if d.s.UniqueID == "" {
			return protocol.ErrNotIdentified
		}
		return nil
	}
	d.res.Identify = id
	d.s.UniqueID = id
	return nil
}

func (d *decoder) respond(policy protocol.AckPolicy, msg string) {
	d.res.Responses = append(d.res.Responses, []byte(msg))
	if d.res.AckPolicy == protocol.AckNone || policy == protocol.AckAfterCommit {
		d.res.AckPolicy = policy
	}
}

// sendResponse is H02ProtocolDecoder.sendResponse (requires an id).
func (d *decoder) sendResponse(id, typ string) {
	if id == "" {
		return
	}
	now := d.s.Time()
	if typ == "R12" {
		d.respond(protocol.AckAfterCommit, fmt.Sprintf("*HQ,%s,%s,%s#", id, typ, now.Format("150405")))
	} else {
		d.respond(protocol.AckAfterCommit, fmt.Sprintf("*HQ,%s,V4,%s,%s#", id, typ, now.Format("20060102150405")))
	}
}

func parseErr(p *groupc.Parser) error {
	if err := p.Err(); err != nil {
		return fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}
	return nil
}

func processStatus(p *protocol.Position, status int64) {
	switch {
	case !groupc.BitCheck(status, 0):
		p.AddAlarm(protocol.AlarmVibration)
	case !groupc.BitCheck(status, 1) || !groupc.BitCheck(status, 18):
		p.AddAlarm(protocol.AlarmSOS)
	case !groupc.BitCheck(status, 2):
		p.AddAlarm(protocol.AlarmOverspeed)
	case !groupc.BitCheck(status, 19):
		p.AddAlarm(protocol.AlarmPowerCut)
	}
	p.Set(protocol.KeyIgnition, groupc.BitCheck(status, 10))
	p.Set(protocol.KeyStatus, status)
}

func decodeBattery(value int) (int, bool) {
	switch {
	case value == 0:
		return 0, false
	case value <= 3:
		return (value - 1) * 10, true
	case value <= 6:
		return (value - 1) * 20, true
	case value <= 100:
		return value, true
	case value >= 0xF1 && value <= 0xF6:
		return value - 0xF0, true
	}
	return 0, false
}

func readCoordinate(r *binary.Reader, lon bool) float64 {
	degrees := groupc.BcdInt(r, 2)
	if lon {
		degrees = degrees*10 + int(r.PeekU8()>>4)
	}
	result := 0.0
	if lon {
		result = float64(r.U8() & 0x0f)
	}
	length := 6
	if lon {
		length = 5
	}
	result = result*10 + float64(groupc.BcdInt(r, length))/10000.0
	result /= 60
	result += float64(degrees)
	return result
}

func (d *decoder) decodeBinary(buf []byte) (*protocol.Position, error) {
	r := binary.NewReader(buf)
	p := groupc.NewPosition()
	longID := len(buf) == 42
	r.U8() // marker
	var id string
	if longID {
		id = hex.EncodeToString(r.Read(8))
		if len(id) >= 15 {
			id = id[:15]
		}
	} else {
		id = hex.EncodeToString(r.Read(5))
	}
	if r.Err() != nil {
		return nil, fmt.Errorf("%w: h02 binary: %v", protocol.ErrInvalidFrame, r.Err())
	}
	if err := d.identify(id); err != nil {
		return nil, err
	}

	date := groupc.NewDateBuilder(nil).
		SetHour(groupc.BcdInt(r, 2)).
		SetMinute(groupc.BcdInt(r, 2)).
		SetSecond(groupc.BcdInt(r, 2)).
		SetDay(groupc.BcdInt(r, 2)).
		SetMonth(groupc.BcdInt(r, 2)).
		SetYear(groupc.BcdInt(r, 2))
	groupc.SetTime(p, date.Date())

	latitude := readCoordinate(r, false)
	if v, ok := decodeBattery(int(r.U8())); ok {
		p.Set(protocol.KeyBatteryLevel, v)
	}
	longitude := readCoordinate(r, true)

	flags := int(r.U8()) & 0x0f
	p.Valid = flags&0x02 != 0
	if flags&0x04 == 0 {
		latitude = -latitude
	}
	if flags&0x08 == 0 {
		longitude = -longitude
	}
	p.Latitude = latitude
	p.Longitude = longitude

	groupc.SpeedKnots(p, float64(groupc.BcdInt(r, 3)))
	p.Course = float64(int(r.U8())&0x0f)*100.0 + float64(groupc.BcdInt(r, 2))

	processStatus(p, int64(r.U32()))
	if r.Err() != nil {
		return nil, fmt.Errorf("%w: h02 binary: %v", protocol.ErrInvalidFrame, r.Err())
	}
	if d.s.BoolOption("ack", false) {
		d.sendResponse(id, "R12")
	}
	return p, nil
}

func (d *decoder) decodeText(sentence string) (*protocol.Position, error) {
	parser := pattern.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	id := parser.Next()
	if err := d.identify(id); err != nil {
		return nil, err
	}
	p := groupc.NewPosition()

	if parser.HasNext() {
		groupc.SetString(p, protocol.KeyResult, parser.Next())
	}

	if parser.HasNext() && parser.Next() == "V1" {
		d.sendResponse(id, "V1")
	} else if d.s.BoolOption("ack", false) {
		d.sendResponse(id, "R12")
	}

	date := groupc.NewDateBuilder(nil)
	if parser.HasNextN(3) {
		date.SetTime(parser.NextIntDef(0), parser.NextIntDef(0), parser.NextIntDef(0))
	}

	if parser.HasNext() {
		p.Valid = parser.Next() == "A"
	}
	if parser.HasNext() {
		parser.NextInt() // coding scheme
		p.Valid = true
	}

	if parser.HasNextN(3) {
		p.Latitude = parser.NextCoordinateDefault()
	}
	if parser.HasNextAny(3) {
		p.Latitude = parser.NextCoordinateDefault()
	}
	if parser.HasNextN(4) {
		p.Latitude = parser.NextCoordinate(groupc.DegMinMinHem)
	}

	if parser.HasNextN(3) {
		p.Longitude = parser.NextCoordinateDefault()
	}
	if parser.HasNextAny(3) {
		p.Longitude = parser.NextCoordinateDefault()
	}
	if parser.HasNextN(4) {
		p.Longitude = parser.NextCoordinate(groupc.DegMinMinHem)
	}

	groupc.SpeedKnots(p, parser.NextDoubleDef(0))
	p.Course = parser.NextDoubleDef(0)

	if parser.HasNextN(3) {
		date.SetDateReverse(parser.NextIntDef(0), parser.NextIntDef(0), parser.NextIntDef(0))
		groupc.SetTime(p, date.Date())
	} else {
		groupc.SetTime(p, d.s.Time())
	}

	if parser.HasNext() {
		groupc.SetString(p, protocol.KeyICCID, parser.Next())
	}

	if parser.HasNext() {
		processStatus(p, parser.NextLongRadixDef(16, 0))
	}

	if parser.HasNextN(6) {
		p.Set(protocol.KeyOdometer, parser.NextIntDef(0))
		p.Set(protocol.PrefixTemp+"1", parser.NextIntDef(0))
		p.Set(protocol.KeyFuel, parser.NextDoubleDef(0))
		p.Altitude = float64(parser.NextIntDef(0))
		lac, cid := parser.NextHexIntDef(0), parser.NextHexIntDef(0)
		p.Network = groupc.NetworkOf(groupc.CellFromLacCid(d.s, lac, int64(cid)))
	}

	if parser.HasNext() {
		for i, v := range groupc.Split(parser.Next(), ",") {
			groupc.SetString(p, protocol.PrefixIO+strconv.Itoa(i+1), groupc.JavaTrim(v))
		}
	}
	return p, parseErr(parser)
}

func (d *decoder) decodeLbs(sentence string) (*protocol.Position, error) {
	parser := patternNBR.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	id := parser.Next()
	if err := d.identify(id); err != nil {
		return nil, err
	}
	d.sendResponse(id, "NBR")
	p := groupc.NewPosition()

	date := groupc.NewDateBuilder(nil).SetTime(parser.NextIntDef(0), parser.NextIntDef(0), parser.NextIntDef(0))

	network := &protocol.Network{}
	mcc := parser.NextIntDef(0)
	mnc := parser.NextIntDef(0)
	cells := groupc.Split(parser.Next(), ",")
	for i := 0; i < len(cells)/3; i++ {
		lac, err1 := groupc.ParseJavaInt(cells[i*3], 10)
		cid, err2 := groupc.ParseJavaInt(cells[i*3+1], 10)
		rssi, err3 := groupc.ParseJavaInt(cells[i*3+2], 10)
		if err1 != nil || err2 != nil || err3 != nil {
			return nil, fmt.Errorf("%w: h02 NBR cell", protocol.ErrInvalidFrame)
		}
		network.CellTowers = append(network.CellTowers, protocol.CellTower{MCC: mcc, MNC: mnc, LAC: int64(lac),
			CellID: int64(cid), Signal: groupc.SignalStrength(rssi)})
	}
	p.Network = network

	date.SetDateReverse(parser.NextIntDef(0), parser.NextIntDef(0), parser.NextIntDef(0))
	t := date.Date()
	groupc.LastLocation(p, &t)

	processStatus(p, parser.NextLongRadixDef(16, 0))
	return p, parseErr(parser)
}

func (d *decoder) decodeLink(sentence string) (*protocol.Position, error) {
	parser := patternLink.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	if err := d.identify(parser.Next()); err != nil {
		return nil, err
	}
	p := groupc.NewPosition()

	date := groupc.NewDateBuilder(nil).SetTime(parser.NextIntDef(0), parser.NextIntDef(0), parser.NextIntDef(0))

	parser.SetInt(p, protocol.KeyRSSI)
	parser.SetInt(p, protocol.KeySatellites)
	parser.SetInt(p, protocol.KeyBatteryLevel)
	parser.SetInt(p, protocol.KeySteps)
	parser.SetInt(p, "turnovers")

	date.SetDateReverse(parser.NextIntDef(0), parser.NextIntDef(0), parser.NextIntDef(0))
	t := date.Date()
	groupc.LastLocation(p, &t)

	processStatus(p, parser.NextLongRadixDef(16, 0))
	return p, parseErr(parser)
}

func (d *decoder) decodeV3(sentence string) (*protocol.Position, error) {
	parser := patternV3.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	if err := d.identify(parser.Next()); err != nil {
		return nil, err
	}
	p := groupc.NewPosition()

	date := groupc.NewDateBuilder(nil).SetTime(parser.NextIntDef(0), parser.NextIntDef(0), parser.NextIntDef(0))

	mcc, _ := parser.NextInt()
	mnc, _ := parser.NextInt()
	count, _ := parser.NextInt()
	network := &protocol.Network{}
	values := groupc.Split(parser.Next(), ",")
	for i := 0; i < count; i++ {
		if i*4+1 >= len(values) {
			return nil, fmt.Errorf("%w: h02 V3 cell count", protocol.ErrInvalidFrame)
		}
		lac, err1 := groupc.ParseJavaInt(values[i*4], 10)
		cid, err2 := groupc.ParseJavaInt(values[i*4+1], 10)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("%w: h02 V3 cell", protocol.ErrInvalidFrame)
		}
		network.CellTowers = append(network.CellTowers, protocol.CellTower{MCC: mcc, MNC: mnc, LAC: int64(lac), CellID: int64(cid)})
	}
	p.Network = network

	parser.SetHexInt(p, protocol.KeyBattery)

	date.SetDateReverse(parser.NextIntDef(0), parser.NextIntDef(0), parser.NextIntDef(0))
	t := date.Date()
	groupc.LastLocation(p, &t)

	processStatus(p, parser.NextLongRadixDef(16, 0))
	return p, parseErr(parser)
}

func (d *decoder) decodeSms(sentence string) (*protocol.Position, error) {
	parser := patternSMS.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	if err := d.identify(parser.Next()); err != nil {
		return nil, err
	}
	p := groupc.NewPosition()
	groupc.LastLocation(p, nil)
	parser.SetString(p, protocol.KeyResult)
	return p, parseErr(parser)
}

func (d *decoder) decodeVp1(sentence string) (*protocol.Position, error) {
	parser := patternVP1.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	if err := d.identify(parser.Next()); err != nil {
		return nil, err
	}
	p := groupc.NewPosition()

	if parser.HasNextN(3) {
		groupc.LastLocation(p, nil)
		mcc, _ := parser.NextInt()
		mnc, _ := parser.NextInt()
		network := &protocol.Network{}
		for _, cell := range groupc.Split(parser.Next(), "Y") {
			values := groupc.Split(cell, ",")
			if len(values) < 3 {
				return nil, fmt.Errorf("%w: h02 VP1 cell %q", protocol.ErrInvalidFrame, cell)
			}
			lac, err1 := groupc.ParseJavaInt(values[0], 10)
			cid, err2 := groupc.ParseJavaInt(values[1], 10)
			rssi, err3 := groupc.ParseJavaInt(values[2], 10)
			if err1 != nil || err2 != nil || err3 != nil {
				return nil, fmt.Errorf("%w: h02 VP1 cell %q", protocol.ErrInvalidFrame, cell)
			}
			network.CellTowers = append(network.CellTowers, protocol.CellTower{MCC: mcc, MNC: mnc, LAC: int64(lac),
				CellID: int64(cid), Signal: groupc.SignalStrength(rssi)})
		}
		p.Network = network
	} else {
		p.Valid = true
		p.Latitude = parser.NextCoordinateDefault()
		p.Longitude = parser.NextCoordinateDefault()
		speed, _ := parser.NextDouble()
		groupc.SpeedKnots(p, speed)
		p.Course, _ = parser.NextDouble()
		groupc.SetTime(p, groupc.NewDateBuilder(nil).
			SetDateReverse(parser.NextIntDef(0), parser.NextIntDef(0), parser.NextIntDef(0)).Date())
	}
	return p, parseErr(parser)
}

func (d *decoder) decodeHeartbeat(sentence string) (*protocol.Position, error) {
	parser := patternHTBT.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	if err := d.identify(parser.Next()); err != nil {
		return nil, err
	}
	p := groupc.NewPosition()
	groupc.LastLocation(p, nil)
	parser.SetInt(p, protocol.KeyBatteryLevel)
	return p, parseErr(parser)
}

// asciiString is ByteBuf.toString(US_ASCII): bytes >= 0x80 become U+FFFD.
func asciiString(b []byte) string {
	for _, c := range b {
		if c >= 0x80 {
			var sb strings.Builder
			for _, c := range b {
				if c >= 0x80 {
					sb.WriteRune('�')
				} else {
					sb.WriteByte(c)
				}
			}
			return sb.String()
		}
	}
	return string(b)
}

// Decode decodes one frame or datagram.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	d := &decoder{s: s, res: &protocol.Result{AckPolicy: protocol.AckNone}}
	if len(frame) == 0 {
		return nil, fmt.Errorf("%w: h02 empty frame", protocol.ErrInvalidFrame)
	}
	var p *protocol.Position
	var err error
	switch frame[0] {
	case '*':
		sentence := groupc.JavaTrim(asciiString(frame))
		first := strings.IndexByte(sentence, ',')
		typeStart := indexFrom(sentence, ',', first+1) + 1
		typeEnd := indexFrom(sentence, ',', typeStart)
		if typeEnd < 0 {
			typeEnd = indexFrom(sentence, '#', typeStart)
		}
		if typeEnd <= 0 {
			return d.res, nil
		}
		if typeStart > typeEnd {
			// upstream: String.substring throws
			return nil, fmt.Errorf("%w: h02 type", protocol.ErrInvalidFrame)
		}
		switch sentence[typeStart:typeEnd] {
		case "V0", "HTBT":
			d.res.Responses = append(d.res.Responses, []byte(sentence[:typeEnd]+"#"))
			d.res.AckPolicy = protocol.AckImmediate
			p, err = d.decodeHeartbeat(sentence)
		case "NBR":
			p, err = d.decodeLbs(sentence)
		case "LINK":
			p, err = d.decodeLink(sentence)
		case "V3":
			p, err = d.decodeV3(sentence)
		case "VP1":
			p, err = d.decodeVp1(sentence)
		case "SMS":
			p, err = d.decodeSms(sentence)
		default:
			p, err = d.decodeText(sentence)
		}
	case '$':
		p, err = d.decodeBinary(frame)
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

// indexFrom is String.indexOf(ch, from) (from < 0 is treated as 0).
func indexFrom(s string, c byte, from int) int {
	if from < 0 {
		from = 0
	}
	if from >= len(s) {
		return -1
	}
	i := strings.IndexByte(s[from:], c)
	if i < 0 {
		return -1
	}
	return from + i
}
