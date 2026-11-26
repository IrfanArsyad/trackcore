package tk103

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Tk103ProtocolDecoder@45ae7321.
// Method and branch order follow upstream. Modifications: responses are
// returned in Result.Responses; Java exceptions (short sentences, number
// format, buffer underflow) drop the frame with ErrInvalidFrame.

import (
	"fmt"
	"strconv"
	"strings"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/protocols/internal/groupc"
)

var pattern = groupc.NewBuilder().
	Text("(").Optional().
	GroupBegin().
	Expression("(.{12})"). // device id
	Or().
	Expression("([^,]+),"). // device id
	GroupEnd().
	Expression("(.{4}),?"). // command
	GroupBegin().
	Number("(d*)").
	Or().
	Text(",ALARM,").
	Number("(d),"). // alarm type
	Number("d+,").
	GroupEnd().
	Number("(dd)(dd)(dd),?"). // date (mmddyy if comma-delimited, otherwise yyddmm)
	Expression("([AV]),?").   // validity
	Number(" *(d*)(dd.d+)").  // latitude
	Expression("([NS]),?").
	Number(" *(d*)(dd.d+)"). // longitude
	Expression("([EW]),?").
	Number("([ d.]{1,5})(?:d*,)?"). // speed
	Number("(dd)(dd)(dd),?").       // time (hhmmss)
	GroupBegin().
	Number("(?:([ d.]{6})|(dd)),?"). // course
	Number("([01])").                // charge
	Number("([01])").                // ignition
	Number("(x)").                   // io
	Number("(x)").                   // io
	Number("(x)").                   // io
	Number("(xxx)").                 // fuel
	Number("L(x+)").                 // odometer
	Or().
	Number("(d+.d+)"). // course
	GroupEnd().
	Any().
	Number("([+-]ddd.d)?"). // temperature
	Text(")").Optional().
	Compile()

var patternBattery = groupc.NewBuilder().
	Text("(").Optional().
	Number("(d+),"). // device id
	Text("ZC20,").
	Number("(dd)(dd)(dd),"). // date (ddmmyy)
	Number("(dd)(dd)(dd),"). // time (hhmmss)
	Number("(d+),").         // battery level
	Number("(d+),").         // battery voltage
	Number("(d+),").         // power voltage
	Number("d+").            // installed
	Any().
	Compile()

var patternCell = groupc.NewBuilder().
	Text("(").
	Number("(d{12})").     // device id
	Expression(".{4}").    // type
	Number("(?:d{15})?,"). // imei
	Expression("(.+),").   // cell
	Number("(d{8})").      // odometer
	Text(")").
	Compile()

var patternNetwork = groupc.NewBuilder().
	Text("(").Optional().
	Number("(d{12})"). // device id
	Text("BZ00,").
	Number("(d+),"). // mcc
	Number("(d+),"). // mnc
	Number("(x+),"). // lac
	Number("(x+),"). // cid
	Any().
	Compile()

var patternLbsWifi = groupc.NewBuilder().
	Text("(").Optional().
	Number("(d+),").       // device id
	Expression("(.{4}),"). // command
	Number("(d+),").       // mcc
	Number("(d+),").       // mnc
	Number("(d+),").       // lac
	Number("(d+),").       // cid
	Number("(d+),").       // number of wifi macs
	Number(`((?:(?:xx:){5}(?:xx)\*[-+]?d+\*d+,)*)`).
	Number("(dd)(dd)(dd),"). // date (ddmmyy)
	Number("(dd)(dd)(dd)").  // time (hhmmss)
	Any().
	Compile()

var patternCommandResult = groupc.NewBuilder().
	Text("(").Optional().
	Number("(d+),"). // device id
	Expression(".{4},").
	Number("(dd)(dd)(dd),").            // date (ddmmyy)
	Number("(dd)(dd)(dd),").            // time (hhmmss)
	Expression(`\$([\s\S]*?)(?:\$|$)`). // message
	Any().
	Compile()

var patternVin = groupc.NewBuilder().
	Text("(").
	Number("(d+)"). // device id
	Expression("BV00").
	Expression("(.{17})"). // vin
	Text(")").
	Compile()

var patternHandshake = groupc.NewBuilder().
	Text("(").
	Expression("(.{12})"). // device id
	Text("BP00").
	Number("(?:d{15})?"). // imei
	Text("HSOP").
	Number("(xx)"). // battery level
	Text(")").
	Compile()

func decodeAlarm(value int) string {
	switch value {
	case 1:
		return protocol.AlarmAccident
	case 2:
		return protocol.AlarmSOS
	case 3:
		return protocol.AlarmVibration
	case 4:
		return protocol.AlarmLowSpeed
	case 5:
		return protocol.AlarmOverspeed
	case 6:
		return protocol.AlarmGeofenceExit
	}
	return ""
}

// decodeType is Tk103ProtocolDecoder.decodeType; data may be null (ok=false).
func decodeType(p *protocol.Position, typ, data string, dataOK bool) error {
	switch typ {
	case "BQ81":
		if !dataOK {
			return fmt.Errorf("%w: tk103 BQ81 without data", protocol.ErrInvalidFrame)
		}
		v, err := groupc.ParseJavaInt(data, 10)
		if err != nil {
			return fmt.Errorf("%w: tk103 BQ81: %v", protocol.ErrInvalidFrame, err)
		}
		switch v {
		case 0:
			p.AddAlarm(protocol.AlarmLowBattery)
		case 1:
			p.AddAlarm(protocol.AlarmOverspeed)
		case 2:
			p.AddAlarm(protocol.AlarmIdle)
		case 3:
			p.AddAlarm(protocol.AlarmAcceleration)
		case 4:
			p.AddAlarm(protocol.AlarmBraking)
		case 5:
			p.AddAlarm(protocol.AlarmTemperature)
		}
	case "BO01":
		if !dataOK || data == "" {
			return fmt.Errorf("%w: tk103 BO01 without data", protocol.ErrInvalidFrame)
		}
		p.AddAlarm(decodeAlarm(int(data[0]) - '0'))
	case "ZC11", "DW31", "DW51":
		p.AddAlarm(protocol.AlarmMovement)
	case "ZC12", "DW32", "DW52":
		p.AddAlarm(protocol.AlarmLowBattery)
	case "ZC13", "DW33", "DW53":
		p.AddAlarm(protocol.AlarmPowerCut)
	case "ZC15", "DW35", "DW55":
		p.Set(protocol.KeyIgnition, true)
	case "ZC16", "DW36", "DW56":
		p.Set(protocol.KeyIgnition, false)
	case "ZC29", "DW42", "DW62":
		p.Set(protocol.KeyIgnition, true)
	case "ZC17", "DW37", "DW57":
		p.AddAlarm(protocol.AlarmRemoving)
	case "ZC25", "DW3E", "DW5E":
		p.AddAlarm(protocol.AlarmSOS)
	case "ZC26", "DW3F", "DW5F":
		p.AddAlarm(protocol.AlarmTampering)
	case "ZC27", "DW40", "DW60":
		p.AddAlarm(protocol.AlarmLowPower)
	}
	return nil
}

func decodeBatteryLevel(value int) (int, bool) {
	switch value {
	case 6:
		return 100, true
	case 5:
		return 80, true
	case 4:
		return 50, true
	case 3:
		return 20, true
	case 2:
		return 10, true
	}
	return 0, false
}

type decoder struct {
	s   *protocol.Session
	res *protocol.Result
}

func (d *decoder) identify(id string) {
	d.res.Identify = id
	d.s.UniqueID = id
}

func parseErr(p *groupc.Parser) error {
	if err := p.Err(); err != nil {
		return fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}
	return nil
}

func (d *decoder) decodeBattery(sentence string) (*protocol.Position, error) {
	parser := patternBattery.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	d.identify(parser.Next())
	p := groupc.NewPosition()
	t := parser.NextDateTime(groupc.DMYHMS, nil, d.s.Time())
	groupc.LastLocation(p, &t)

	if level := parser.NextIntDef(0); level != 255 {
		if v, ok := decodeBatteryLevel(level); ok {
			p.Set(protocol.KeyBatteryLevel, v)
		}
	}
	if battery := parser.NextIntDef(0); battery != 65535 {
		p.Set(protocol.KeyBattery, float64(battery)/100.0)
	}
	if power := parser.NextIntDef(0); power != 65535 {
		p.Set(protocol.KeyPower, float64(power)/10.0)
	}
	return p, parseErr(parser)
}

func (d *decoder) decodeCell(sentence string) (*protocol.Position, error) {
	parser := patternCell.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	d.identify(parser.Next())
	p := groupc.NewPosition()
	groupc.LastLocation(p, nil)

	network := &protocol.Network{}
	for _, cell := range groupc.Split(parser.Next(), "\n") {
		if len(cell) < 2 {
			return nil, fmt.Errorf("%w: tk103 cell %q", protocol.ErrInvalidFrame, cell)
		}
		values := groupc.Split(cell[1:len(cell)-1], ",")
		if len(values) < 4 {
			return nil, fmt.Errorf("%w: tk103 cell %q", protocol.ErrInvalidFrame, cell)
		}
		var v [4]int
		for i := range v {
			n, err := groupc.ParseJavaInt(values[i], 10)
			if err != nil {
				return nil, fmt.Errorf("%w: tk103 cell: %v", protocol.ErrInvalidFrame, err)
			}
			v[i] = n
		}
		network.CellTowers = append(network.CellTowers, protocol.CellTower{MCC: v[0], MNC: v[1], LAC: int64(v[2]), CellID: int64(v[3])})
	}
	p.Network = network
	p.Set(protocol.KeyOdometer, parser.NextLongRadixDef(16, 0))
	return p, parseErr(parser)
}

func (d *decoder) decodeNetwork(sentence string) (*protocol.Position, error) {
	parser := patternNetwork.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	d.identify(parser.Next())
	p := groupc.NewPosition()
	groupc.LastLocation(p, nil)
	mcc, mnc := parser.NextIntDef(0), parser.NextIntDef(0)
	lac, cid := parser.NextHexIntDef(0), parser.NextHexIntDef(0)
	p.Network = groupc.NetworkOf(protocol.CellTower{MCC: mcc, MNC: mnc, LAC: int64(lac), CellID: int64(cid)})
	return p, parseErr(parser)
}

func (d *decoder) decodeLbsWifi(sentence string) (*protocol.Position, error) {
	parser := patternLbsWifi.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	d.identify(parser.Next())
	p := groupc.NewPosition()
	if err := decodeType(p, parser.Next(), "0", true); err != nil {
		return nil, err
	}
	groupc.LastLocation(p, nil)

	network := &protocol.Network{}
	mcc, _ := parser.NextInt()
	mnc, _ := parser.NextInt()
	lac, _ := parser.NextInt()
	cid, _ := parser.NextInt()
	network.CellTowers = append(network.CellTowers, protocol.CellTower{MCC: mcc, MNC: mnc, LAC: int64(lac), CellID: int64(cid)})

	wifiCount, _ := parser.NextInt()
	if parser.HasNext() {
		macs := groupc.Split(parser.Next(), ",")
		if len(macs) == wifiCount {
			for i := 0; i < wifiCount; i++ {
				info := groupc.Split(macs[i], "*")
				if len(info) < 3 {
					return nil, fmt.Errorf("%w: tk103 wifi %q", protocol.ErrInvalidFrame, macs[i])
				}
				rssi, err1 := groupc.ParseJavaInt(info[1], 10)
				channel, err2 := groupc.ParseJavaInt(info[2], 10)
				if err1 != nil || err2 != nil {
					return nil, fmt.Errorf("%w: tk103 wifi %q", protocol.ErrInvalidFrame, macs[i])
				}
				network.WifiPoints = append(network.WifiPoints, protocol.WifiAccessPoint{MAC: info[0], Signal: rssi, Channel: channel})
			}
		}
	}
	p.Network = network
	groupc.SetTime(p, parser.NextDateTime(groupc.DMYHMS, nil, d.s.Time()))
	return p, parseErr(parser)
}

func (d *decoder) decodeCommandResult(sentence string) (*protocol.Position, error) {
	parser := patternCommandResult.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	d.identify(parser.Next())
	p := groupc.NewPosition()
	t := parser.NextDateTime(groupc.DMYHMS, nil, d.s.Time())
	groupc.LastLocation(p, &t)
	parser.SetString(p, protocol.KeyResult)
	return p, parseErr(parser)
}

func (d *decoder) decodeVin(sentence string) (*protocol.Position, error) {
	parser := patternVin.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	d.identify(parser.Next())
	p := groupc.NewPosition()
	groupc.LastLocation(p, nil)
	parser.SetString(p, protocol.KeyVIN)
	return p, parseErr(parser)
}

func (d *decoder) decodeHandshake(sentence string) (*protocol.Position, error) {
	parser := patternHandshake.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	d.identify(parser.Next())
	p := groupc.NewPosition()
	groupc.LastLocation(p, nil)
	parser.SetHexInt(p, protocol.KeyBatteryLevel)
	return p, parseErr(parser)
}

func (d *decoder) decodeBms(sentence string) (*protocol.Position, error) {
	if len(sentence) < 1+12+4+1 {
		return nil, fmt.Errorf("%w: tk103 BMS too short", protocol.ErrInvalidFrame)
	}
	d.identify(sentence[1:13])
	p := groupc.NewPosition()
	groupc.LastLocation(p, nil)

	payload := sentence[1+12+4 : len(sentence)-1]
	if strings.HasPrefix(sentence[1+12:], "BS50") {
		raw, ok := groupc.ParseHex(payload)
		if !ok {
			return nil, fmt.Errorf("%w: tk103 BMS hex", protocol.ErrInvalidFrame)
		}
		r := binary.NewReader(raw)
		r.U8()
		r.U8()
		r.U8() // header
		batteryCount := int(r.U8())
		for i := 1; i <= 24; i++ {
			voltage := int(r.U16LE())
			if i <= batteryCount {
				p.Set("battery"+strconv.Itoa(i), float64(voltage)/1000.0)
			}
		}
		p.Set(protocol.KeyCharge, r.U8() == 0)
		p.Set("current", float64(r.U16LE())/10.0)
		p.Set(protocol.KeyBattery, float64(r.U16LE())/100.0)
		p.Set(protocol.KeyEnergyLevel, int(r.U8()))
		p.Set("batteryOverheat", r.U8() > 0)
		p.Set("chargeProtection", r.U8() > 0)
		p.Set("dischargeProtection", r.U8() > 0)
		r.U8() // drop line
		r.U8() // balanced
		p.Set("cycles", int(r.U16LE()))
		p.Set("faultAlarm", int(r.U8()))
		r.Skip(6)
		temperatureCount := int(r.U8())
		p.Set("powerTemp", int(r.U8())-40)
		p.Set("equilibriumTemp", int(r.U8())-40)
		for i := 1; i <= 7; i++ {
			temperature := int(r.U8()) - 40
			if i <= temperatureCount {
				p.Set("batteryTemp"+strconv.Itoa(i), temperature)
			}
		}
		p.Set("calibrationCapacity", float64(r.U16LE())/100.0)
		p.Set("dischargeCapacity", int64(r.U32LE()))
		if r.Err() != nil {
			return nil, fmt.Errorf("%w: tk103 BMS: %v", protocol.ErrInvalidFrame, r.Err())
		}
		return p, nil
	}
	for _, value := range groupc.Split(payload, ",") {
		pair := groupc.Split(value, ":")
		if len(pair) < 2 {
			return nil, fmt.Errorf("%w: tk103 BMS pair %q", protocol.ErrInvalidFrame, value)
		}
		key, err := groupc.ParseJavaInt(pair[0], 16)
		if err != nil {
			return nil, fmt.Errorf("%w: tk103 BMS key: %v", protocol.ErrInvalidFrame, err)
		}
		raw, ok := groupc.ParseHex(pair[1])
		if !ok {
			return nil, fmt.Errorf("%w: tk103 BMS hex", protocol.ErrInvalidFrame)
		}
		r := binary.NewReader(raw)
		switch key {
		case 0x90:
			p.Set("cumulativeVoltage", float64(r.U16LE())/10.0)
			p.Set("gatherVoltage", float64(r.U16LE())/10.0)
			p.Set("current", float64(int(r.U16LE())-30000)/10.0)
			p.Set(protocol.KeyEnergyLevel, float64(r.U16LE())/10.0)
		case 0x91:
			p.Set("maxCellVoltage", float64(r.U16LE())/1000.0)
			p.Set("maxCellVoltageCount", int(r.U8()))
			p.Set("minCellVoltage", float64(r.U16LE())/1000.0)
			p.Set("minCellVoltageCount", int(r.U8()))
		case 0x92:
			p.Set("maxTemp", int(r.U8())-40)
			p.Set("maxTempCount", int(r.U8()))
			p.Set("minTemp", int(r.U8())-40)
			p.Set("minTempCount", int(r.U8()))
		case 0x96:
			r.U8() // frame
			for r.Remaining() > 0 && r.Err() == nil {
				idx := r.Offset()
				p.Set("cellTemp"+strconv.Itoa(idx), int(r.U8())-40)
			}
		}
		if r.Err() != nil {
			return nil, fmt.Errorf("%w: tk103 BMS: %v", protocol.ErrInvalidFrame, r.Err())
		}
	}
	return p, nil
}

// Decode decodes one frame (TCP "(...)" frame or UDP datagram).
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	d := &decoder{s: s, res: &protocol.Result{AckPolicy: protocol.AckNone}}
	sentence := string(frame)

	// upstream (channel != null): substring(1, 13) / substring(13, 17)
	if len(sentence) < 17 {
		return nil, fmt.Errorf("%w: tk103 sentence too short", protocol.ErrInvalidFrame)
	}
	id, typ := sentence[1:13], sentence[13:17]
	switch typ {
	case "BP00":
		d.res.Responses = append(d.res.Responses, []byte("("+id+"AP01HSO)"))
		d.res.AckPolicy = protocol.AckImmediate
	case "BP05":
		d.res.Responses = append(d.res.Responses, []byte("("+id+"AP05)"))
		d.res.AckPolicy = protocol.AckImmediate
	}

	var p *protocol.Position
	var err error
	switch {
	case strings.IndexByte(sentence, '{') > 0 && strings.IndexByte(sentence, '}') > 0:
		p, err = d.decodeCell(sentence)
	case strings.Contains(sentence, "ZC20"):
		p, err = d.decodeBattery(sentence)
	case strings.Contains(sentence, "BZ00"):
		p, err = d.decodeNetwork(sentence)
	case strings.Contains(sentence, "ZC03"):
		p, err = d.decodeCommandResult(sentence)
	case strings.Contains(sentence, "DW5"):
		p, err = d.decodeLbsWifi(sentence)
	case strings.Contains(sentence, "BV00"):
		p, err = d.decodeVin(sentence)
	case strings.Contains(sentence, "BS50") || strings.Contains(sentence, "BS51"):
		p, err = d.decodeBms(sentence)
	case strings.Contains(sentence, "BP00"):
		p, err = d.decodeHandshake(sentence)
	default:
		p, err = d.decodeMain(sentence)
	}
	if err != nil {
		return nil, err
	}
	if p != nil {
		d.res.Positions = append(d.res.Positions, *p)
	}
	return d.res, nil
}

func (d *decoder) decodeMain(sentence string) (*protocol.Position, error) {
	parser := pattern.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	id := ""
	alternative := false
	if parser.HasNext() {
		id = parser.Next()
	}
	if parser.HasNext() {
		id = parser.Next()
		alternative = true
	}
	d.identify(id)
	p := groupc.NewPosition()

	typ := parser.Next()
	data, dataOK := "", false
	if parser.HasNext() {
		data, dataOK = parser.Next(), true
	}
	if parser.HasNext() {
		data, dataOK = parser.Next(), true
	}
	if err := decodeType(p, typ, data, dataOK); err != nil {
		return nil, err
	}

	date := groupc.NewDateBuilder(nil)
	if alternative {
		date.SetDateReverse(parser.NextIntDef(0), parser.NextIntDef(0), parser.NextIntDef(0))
	} else {
		date.SetDate(parser.NextIntDef(0), parser.NextIntDef(0), parser.NextIntDef(0))
	}

	p.Valid = parser.NextNonNull() == "A"
	p.Latitude = parser.NextCoordinateDefault()
	p.Longitude = parser.NextCoordinateDefault()
	p.Speed = protocol.SpeedToMps(parser.NextDoubleDef(0), d.s.Option("speed", "kmh"))

	date.SetTime(parser.NextIntDef(0), parser.NextIntDef(0), parser.NextIntDef(0))
	groupc.SetTime(p, date.Date())

	if parser.HasNext() {
		p.Course, _ = parser.NextDouble()
	}
	if parser.HasNext() {
		p.Course, _ = parser.NextDouble()
	}

	if parser.HasNextN(7) {
		decodeLow := d.s.BoolOption("decodeLow", false)
		v, _ := parser.NextInt()
		p.Set(protocol.KeyCharge, v == 0)
		v, _ = parser.NextInt()
		p.Set(protocol.KeyIgnition, v == 1)

		mask1, _ := parser.NextHexInt()
		m1 := int64(mask1)
		p.Set(protocol.PrefixIn+"2", bit(m1, 0))
		p.Set("panic", bit(m1, 1))
		p.Set(protocol.PrefixOut+"2", bit(m1, 2))
		if decodeLow || groupc.BitCheck(m1, 3) {
			p.Set(protocol.KeyBlocked, bit(m1, 3))
		}

		mask2, _ := parser.NextHexInt()
		m2 := int64(mask2)
		for i := 0; i < 3; i++ {
			if decodeLow || groupc.BitCheck(m2, uint(i)) {
				p.Set("hs"+strconv.Itoa(3-i), bit(m2, uint(i)))
			}
		}
		if decodeLow || groupc.BitCheck(m2, 3) {
			p.Set(protocol.KeyDoor, bit(m2, 3))
		}

		mask3, _ := parser.NextHexInt()
		m3 := int64(mask3)
		for i := 1; i <= 3; i++ {
			if decodeLow || groupc.BitCheck(m3, uint(i)) {
				p.Set("ls"+strconv.Itoa(3-i+1), bit(m3, uint(i)))
			}
		}

		parser.SetHexInt(p, protocol.KeyFuel)
		p.Set(protocol.KeyOdometer, parser.NextLongRadixDef(16, 0))
	}

	if parser.HasNext() {
		p.Course, _ = parser.NextDouble()
	}
	if parser.HasNext() {
		p.Set(protocol.PrefixTemp+"1", parser.NextDoubleDef(0))
	}
	return p, parseErr(parser)
}

func bit(v int64, i uint) int {
	if groupc.BitCheck(v, i) {
		return 1
	}
	return 0
}
