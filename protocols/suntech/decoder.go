package suntech

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.SuntechProtocolDecoder@45ae7321.
// Method and branch order follow the upstream source. Java value types are
// preserved in attributes (Integer/Short/Byte -> int, Long -> int64,
// Double -> float64). Material modifications: exceptions (array index,
// NumberFormatException, DateTimeParseException, buffer underflow) become an
// error wrapping protocol.ErrInvalidFrame; decoder state (universal flag,
// last prefix, crash-report reassembly) lives in protocol.Session.Values;
// crash-report reassembly is bounded by maxCrash and reset on failure; a
// trailing frame delimiter '\r' (kept by Adapter.Frame) is stripped before
// decoding text messages.

import (
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/protocols/internal/groupb"
)

// Session value keys.
const (
	valUniversal = "suntech.universal" // bool: device speaks the universal protocol
	valPrefix    = "suntech.prefix"    // string: last text message prefix
	valCrash     = "suntech.crash"     // []byte: crash report reassembly buffer
)

// maxCrash bounds the crash report reassembly buffer (upstream unbounded;
// a complete report is 6 + 4*612 bytes).
const maxCrash = 64 << 10

var errField = fmt.Errorf("%w: suntech field", protocol.ErrInvalidFrame)

// cursor walks a split message like the upstream values[index++] idiom with
// a sticky error instead of exceptions.
type cursor struct {
	v   []string
	i   int
	err error
}

func (c *cursor) fail(what string) {
	if c.err == nil {
		c.err = fmt.Errorf("%w: %s at field %d", errField, what, c.i)
	}
}

func (c *cursor) peek() string {
	if c.i < 0 || c.i >= len(c.v) {
		c.fail("missing field")
		return ""
	}
	return c.v[c.i]
}

func (c *cursor) next() string {
	s := c.peek()
	c.i++
	return s
}

func (c *cursor) atoi(s string) int {
	v, err := groupb.ParseInt(s)
	if err != nil {
		c.fail("int " + strconv.Quote(s))
	}
	return v
}

func (c *cursor) atoiRadix(s string, radix int) int {
	v, err := groupb.ParseIntRadix(s, radix)
	if err != nil {
		c.fail("int " + strconv.Quote(s))
	}
	return v
}

func (c *cursor) atol16(s string) int64 {
	v, err := groupb.ParseLongRadix(s, 16)
	if err != nil {
		c.fail("long " + strconv.Quote(s))
	}
	return v
}

func (c *cursor) atof(s string) float64 {
	v, err := groupb.ParseDouble(s)
	if err != nil {
		c.fail("double " + strconv.Quote(s))
	}
	return v
}

func (c *cursor) nextInt() int        { return c.atoi(c.next()) }
func (c *cursor) nextDouble() float64 { return c.atof(c.next()) }

// parseDate is DateUtil.parse(DATE_FORMAT "yyyyMMddHH:mm:ss" UTC, date+time)
// with java.time SMART resolution (day clamped to the month length).
func (c *cursor) parseDate(date, tm string) time.Time {
	s := date + tm
	if len(s) != 16 || s[10] != ':' || s[13] != ':' {
		c.fail("date " + strconv.Quote(s))
		return time.Time{}
	}
	num := func(a, b int) int {
		v := 0
		for i := a; i < b; i++ {
			if s[i] < '0' || s[i] > '9' {
				c.fail("date " + strconv.Quote(s))
				return 0
			}
			v = v*10 + int(s[i]-'0')
		}
		return v
	}
	y, mo, d := num(0, 4), num(4, 6), num(6, 8)
	h, mi, sec := num(8, 10), num(11, 13), num(14, 16)
	if c.err != nil {
		return time.Time{}
	}
	if mo < 1 || mo > 12 || d < 1 || d > 31 || h > 23 || mi > 59 || sec > 59 {
		c.fail("date " + strconv.Quote(s))
		return time.Time{}
	}
	if last := time.Date(y, time.Month(mo)+1, 0, 0, 0, 0, 0, time.UTC).Day(); d > last {
		d = last
	}
	return time.Date(y, time.Month(mo), d, h, mi, sec, 0, time.UTC)
}

func setTime(p *protocol.Position, t time.Time) {
	p.FixTime = t
	p.DeviceTime = t
}

func newPosition() *protocol.Position {
	return &protocol.Position{Attributes: map[string]any{}}
}

// optInt reads an integer option (upstream Integer config/device attribute;
// unparsable values fall back to 0, the decoder default).
func optInt(s *protocol.Session, key string) int {
	v, err := strconv.Atoi(strings.TrimSpace(s.Option(key, "0")))
	if err != nil {
		return 0
	}
	return v
}

func protocolType(s *protocol.Session) int { return optInt(s, "protocolType") }
func hbmOption(s *protocol.Session) int    { return optInt(s, "hbm") }

// identify records the device id (upstream getDeviceSession); an empty id
// finds no device session.
func identify(res *protocol.Result, id string) bool {
	if id == "" {
		return false
	}
	res.Identify = id
	return true
}

func (a *Adapter) decode9(res *protocol.Result, s *protocol.Session, values []string) (*protocol.Position, error) {
	c := &cursor{v: values, i: 1}
	typ := c.next()
	if typ != "Location" && typ != "Emergency" && typ != "Alert" {
		return nil, nil
	}
	if !identify(res, c.next()) || c.err != nil {
		return nil, c.err
	}
	p := newPosition()
	if typ == "Emergency" || typ == "Alert" {
		p.AddAlarm(protocol.AlarmGeneral)
	}
	pt := protocolType(s)
	if typ != "Alert" || pt == 0 {
		groupb.SetString(p, protocol.KeyVersionFw, c.next())
	}
	setTime(p, c.parseDate(c.next(), c.next()))
	if pt == 1 {
		c.i++ // cell
	}
	p.Latitude = c.nextDouble()
	p.Longitude = c.nextDouble()
	p.Speed = protocol.MpsFromKph(c.nextDouble())
	p.Course = c.nextDouble()
	p.Valid = c.next() == "1"
	if pt == 1 {
		p.Set(protocol.KeyOdometer, c.nextInt())
	}
	return finish(c, p)
}

func decodeEmergency(v int) string {
	switch v {
	case 1:
		return protocol.AlarmSOS
	case 2:
		return protocol.AlarmParking
	case 3:
		return protocol.AlarmPowerCut
	case 5, 6:
		return protocol.AlarmDoor
	case 7:
		return protocol.AlarmMovement
	case 8:
		return protocol.AlarmVibration
	}
	return ""
}

func decodeAlert(v int) string {
	switch v {
	case 1:
		return protocol.AlarmOverspeed
	case 5:
		return protocol.AlarmGeofenceExit
	case 6:
		return protocol.AlarmGeofenceEnter
	case 14:
		return protocol.AlarmLowBattery
	case 15:
		return protocol.AlarmVibration
	case 16:
		return protocol.AlarmAccident
	case 40:
		return protocol.AlarmPowerRestored
	case 41:
		return protocol.AlarmPowerCut
	case 42:
		return protocol.AlarmSOS
	case 46:
		return protocol.AlarmAcceleration
	case 47:
		return protocol.AlarmBraking
	case 50:
		return protocol.AlarmJamming
	case 132:
		return protocol.AlarmDoor
	}
	return ""
}

func (a *Adapter) decode4(res *protocol.Result, s *protocol.Session, values []string) (*protocol.Position, error) {
	c := &cursor{v: values}
	first := c.next()
	if len(first) < 5 {
		return nil, nil
	}
	typ := first[5:]
	if typ != "STT" && typ != "ALT" {
		return nil, nil
	}
	if !identify(res, c.next()) || c.err != nil {
		return nil, c.err
	}
	p := newPosition()
	p.Set(protocol.KeyType, typ)
	groupb.SetString(p, protocol.KeyVersionFw, c.next())
	model := c.nextInt()
	if model == 41 {
		c.i++ // variant
	}
	network := &protocol.Network{}
	for i := 0; i < 7; i++ {
		cid := c.nextInt()
		mcc := c.nextInt()
		mnc := c.nextInt()
		var lac, rssi int
		if i == 0 {
			rssi = c.nextInt()
			lac = c.nextInt()
		} else {
			lac = c.nextInt()
			rssi = c.nextInt()
		}
		c.i++ // timing advance
		if cid > 0 {
			network.CellTowers = append(network.CellTowers, protocol.CellTower{
				MCC: mcc, MNC: mnc, LAC: int64(lac), CellID: int64(cid), Signal: rssi})
		}
	}
	p.Network = network
	p.Set(protocol.KeyBattery, c.nextDouble())
	if c.next() == "0" {
		p.Set(protocol.KeyArchive, true)
	}
	p.Set(protocol.KeyIndex, c.nextInt())
	p.Set(protocol.KeyStatus, c.nextInt())
	if len(c.peek()) == 3 {
		c.i++ // collaborative network
	}
	if model == 41 {
		c.i++ // collaborative network
		c.i++ // temperature
		p.Set(protocol.KeyMotion, c.nextInt() == 2)
	}
	if c.peek() == "" {
		groupb.LastLocation(p, nil)
	} else {
		setTime(p, c.parseDate(c.next(), c.next()))
		p.Latitude = c.nextDouble()
		p.Longitude = c.nextDouble()
		p.Speed = protocol.MpsFromKph(c.nextDouble())
		p.Course = c.nextDouble()
		p.Set(protocol.KeySatellites, c.nextInt())
		p.Valid = c.next() == "1"
	}
	return finish(c, p)
}

// javaTrim is String.trim (removes chars <= ' ').
func javaTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r <= ' ' })
}

// charAt is String.charAt on a Java string of UTF-16 units; the decoded
// texts here contain only ASCII and U+FFFD, which are single units.
func charAt(c *cursor, s string, i int) rune {
	n := 0
	for _, r := range s {
		if n == i {
			return r
		}
		n++
	}
	c.fail("charAt")
	return 0
}

func decodeSerialData(c *cursor, p *protocol.Position) {
	remaining := c.nextInt()
	totalFuel := 0.0
	for remaining > 0 && c.err == nil {
		attribute := c.next()
		switch {
		case strings.HasPrefix(attribute, "CabAVL"):
			data := groupb.Split(attribute, ",")
			if len(data) < 4 {
				c.fail("CabAVL")
				return
			}
			if fuel1 := c.atof(data[2]); fuel1 > 0 {
				totalFuel += fuel1
				p.Set("fuel1", fuel1)
			}
			if fuel2 := c.atof(data[3]); fuel2 > 0 {
				totalFuel += fuel2
				p.Set("fuel2", fuel2)
			}
		case strings.HasPrefix(attribute, "GTSL"):
			parts := groupb.Split(attribute, "|")
			if len(parts) < 5 {
				c.fail("GTSL")
				return
			}
			groupb.SetString(p, protocol.KeyDriverUniqueID, parts[4])
		case strings.Contains(attribute, "="):
			pair := groupb.Split(attribute, "=")
			if len(pair) >= 2 {
				value := javaTrim(pair[1])
				if i := strings.IndexByte(value, '.'); i >= 0 {
					value = value[:i]
				}
				switch charAt(c, pair[0], 0) {
				case 't':
					p.Set(protocol.PrefixTemp+string(charAt(c, pair[0], 2)), c.atoiRadix(value, 16))
				case 'N':
					fuel := c.atoiRadix(value, 16)
					totalFuel += float64(fuel)
					p.Set("fuel"+string(charAt(c, pair[0], 2)), fuel)
				case 'Q':
					p.Set("drivingQuality", c.atoiRadix(value, 16))
				}
			}
		default:
			groupb.SetString(p, "serial", javaTrim(attribute))
		}
		remaining -= utf8.RuneCountInString(attribute) + 1
	}
	if totalFuel > 0 {
		p.Set(protocol.KeyFuel, totalFuel)
	}
	c.i++ // checksum
}

func (a *Adapter) decode2356(res *protocol.Result, s *protocol.Session, proto string, values []string) (*protocol.Position, error) {
	c := &cursor{v: values}
	typ := c.next()[5:]
	result := c.peek() == "Res"
	if result {
		c.i++
	}
	if !identify(res, c.next()) || c.err != nil {
		return nil, c.err
	}
	p := newPosition()
	p.Set(protocol.KeyType, typ)
	if result {
		groupb.LastLocation(p, nil)
		groupb.SetString(p, protocol.KeyResult, strings.Join(values[c.i:], ";"))
		return p, nil
	}
	if typ != "STT" && typ != "EMG" && typ != "EVT" && typ != "ALT" && typ != "UEX" {
		return nil, nil
	}
	if strings.HasPrefix(proto, "ST3") || proto == "ST500" || proto == "ST600" {
		c.i++ // model
	}
	groupb.SetString(p, protocol.KeyVersionFw, c.next())
	setTime(p, c.parseDate(c.next(), c.next()))
	if proto != "ST500" {
		cid := c.atol16(c.next())
		if proto == "ST600" {
			mcc := c.nextInt()
			mnc := c.nextInt()
			lac := c.atoiRadix(c.next(), 16)
			rssi := c.nextInt()
			p.Network = &protocol.Network{CellTowers: []protocol.CellTower{{
				MCC: mcc, MNC: mnc, LAC: int64(lac), CellID: cid, Signal: rssi}}}
		}
	}
	p.Latitude = c.nextDouble()
	p.Longitude = c.nextDouble()
	p.Speed = protocol.MpsFromKph(c.nextDouble())
	p.Course = c.nextDouble()
	p.Set(protocol.KeySatellites, c.nextInt())
	p.Valid = c.next() == "1"
	p.Set(protocol.KeyOdometer, c.nextInt())
	p.Set(protocol.KeyPower, c.nextDouble())
	io := c.next()
	if len(io) >= 6 {
		p.Set(protocol.KeyIgnition, io[0] == '1')
		p.Set(protocol.PrefixIn+"1", io[1] == '1')
		p.Set(protocol.PrefixIn+"2", io[2] == '1')
		p.Set(protocol.PrefixIn+"3", io[3] == '1')
		p.Set(protocol.PrefixOut+"1", io[4] == '1')
		p.Set(protocol.PrefixOut+"2", io[5] == '1')
	}
	switch typ {
	case "STT":
		p.Set(protocol.KeyStatus, c.nextInt())
		p.Set(protocol.KeyIndex, c.nextInt())
	case "EMG":
		p.AddAlarm(decodeEmergency(c.nextInt()))
	case "EVT":
		p.Set(protocol.KeyEvent, c.nextInt())
	case "ALT":
		p.AddAlarm(decodeAlert(c.nextInt()))
	case "UEX":
		decodeSerialData(c, p)
	}
	if c.err != nil {
		return finish(c, p)
	}
	hbm := hbmOption(s)
	if hbm >= 1 {
		if c.i < len(values) {
			p.Set(protocol.KeyHours, protocol.MsFromMinutes(int64(c.nextInt())))
		}
		if c.i < len(values) {
			p.Set(protocol.KeyBattery, c.nextDouble())
		}
		if c.i < len(values) && c.next() == "0" {
			p.Set(protocol.KeyArchive, true)
		}
		if s.BoolOption("includeAdc", false) {
			for i := 1; i <= 3; i++ {
				if c.i < len(values) {
					if v := c.next(); v != "" {
						p.Set(protocol.PrefixADC+strconv.Itoa(i), c.atof(v))
					}
				}
			}
		}
		if s.BoolOption("includeRpm", false) && c.i < len(values) {
			p.Set(protocol.KeyRPM, c.nextInt())
		}
		need := 7
		if hbm == 1 {
			need = 2
		}
		if len(values)-c.i >= need {
			groupb.SetString(p, protocol.KeyDriverUniqueID, c.next())
			c.i++ // registered
		}
		if s.BoolOption("includeTemp", false) {
			for i := 1; i <= 3; i++ {
				temperature := c.next()
				value := temperature[strings.IndexByte(temperature, ':')+1:]
				if value != "" {
					p.Set(protocol.PrefixTemp+strconv.Itoa(i), c.atof(value))
				}
			}
		}
		if hbm >= 2 && len(values)-c.i >= 5 {
			cid := c.nextInt()
			mcc := c.nextInt()
			mnc := c.nextInt()
			rssi := c.nextInt()
			lac := c.nextInt()
			p.Network = &protocol.Network{CellTowers: []protocol.CellTower{{
				MCC: mcc, MNC: mnc, LAC: int64(lac), CellID: int64(cid), Signal: rssi}}}
		}
	}
	return finish(c, p)
}

func check(v, i int) bool { return v&(1<<uint(i)) != 0 }

func (a *Adapter) decodeUniversal(res *protocol.Result, values []string) (*protocol.Position, error) {
	c := &cursor{v: values}
	typ := c.next()
	if typ != "STT" && typ != "ALT" && typ != "BLE" && typ != "RES" && typ != "UEX" {
		return nil, nil
	}
	if !identify(res, c.next()) || c.err != nil {
		return nil, c.err
	}
	p := newPosition()
	p.Set(protocol.KeyType, typ)
	if typ == "RES" {
		groupb.LastLocation(p, nil)
		groupb.SetString(p, protocol.KeyResult, strings.Join(values[c.i:], ";"))
		return p, nil
	}
	var mask int
	if typ == "BLE" {
		mask = 0b1100000110110
	} else {
		mask = c.atoiRadix(c.next(), 16)
	}
	if check(mask, 1) {
		c.i++ // model
	}
	if check(mask, 2) {
		groupb.SetString(p, protocol.KeyVersionFw, c.next())
	}
	if check(mask, 3) && c.next() == "0" {
		p.Set(protocol.KeyArchive, true)
	}
	if check(mask, 4) && check(mask, 5) {
		setTime(p, c.parseDate(c.next(), c.next()))
	}
	var cell protocol.CellTower
	hasCell := false
	if check(mask, 6) {
		cell.CellID = c.atol16(c.next())
		hasCell = true
	}
	if check(mask, 7) {
		cell.MCC = c.nextInt()
	}
	if check(mask, 8) {
		cell.MNC = c.nextInt()
	}
	if check(mask, 9) {
		cell.LAC = int64(c.atoiRadix(c.next(), 16))
	}
	if hasCell {
		p.Network = &protocol.Network{CellTowers: []protocol.CellTower{cell}}
	}
	if check(mask, 10) {
		p.Set(protocol.KeyRSSI, c.nextInt())
	}
	if check(mask, 11) {
		p.Latitude = c.nextDouble()
	}
	if check(mask, 12) {
		p.Longitude = c.nextDouble()
	}
	if typ == "BLE" {
		p.Valid = true
		count := c.nextInt()
		for i := 1; i <= count && c.err == nil; i++ {
			tag := "tag" + strconv.Itoa(i)
			p.Set(tag+"Rssi", c.nextInt())
			c.i++ // rssi min
			c.i++ // rssi max
			groupb.SetString(p, tag+"Id", c.next())
			p.Set(tag+"Samples", c.nextInt())
			p.Set(tag+"Major", c.nextInt())
			p.Set(tag+"Minor", c.nextInt())
		}
		return finish(c, p)
	}
	if check(mask, 13) {
		p.Speed = protocol.MpsFromKph(c.nextDouble())
	}
	if check(mask, 14) {
		p.Course = c.nextDouble()
	}
	if check(mask, 15) {
		p.Set(protocol.KeySatellites, c.nextInt())
	}
	if check(mask, 16) {
		p.Valid = c.next() == "1"
	}
	if check(mask, 17) {
		input := c.nextInt()
		p.Set(protocol.KeyIgnition, check(input, 0))
		p.Set(protocol.KeyInput, input)
	}
	if check(mask, 18) {
		p.Set(protocol.KeyOutput, c.nextInt())
	}
	switch typ {
	case "ALT":
		if check(mask, 19) {
			p.AddAlarm(decodeAlert(c.nextInt()))
		}
		if check(mask, 20) {
			groupb.SetString(p, "alertModifier", c.next())
		}
		if check(mask, 21) {
			groupb.SetString(p, "alertData", c.next())
		}
	case "UEX":
		decodeSerialData(c, p)
	default:
		if check(mask, 19) {
			p.Set("mode", c.nextInt())
		}
		if check(mask, 20) {
			p.Set("reason", c.nextInt())
		}
		if check(mask, 21) {
			p.Set(protocol.KeyIndex, c.nextInt())
		}
	}
	if check(mask, 22) {
		c.i++ // reserved
	}
	if check(mask, 23) && typ != "UEX" {
		assignMask := c.atoiRadix(c.next(), 16)
		for i := 0; i <= 30; i++ {
			if check(assignMask, i) {
				groupb.SetString(p, protocol.PrefixIO+strconv.Itoa(i+1), c.next())
			}
		}
	}
	for assignIndex := 1; c.i < len(values) && c.err == nil; assignIndex++ {
		groupb.SetString(p, "assign"+strconv.Itoa(assignIndex), c.next())
	}
	return finish(c, p)
}

// finish returns p unless a field error occurred (upstream exception: the
// message yields nothing).
func finish(c *cursor, p *protocol.Position) (*protocol.Position, error) {
	if c.err != nil {
		return nil, c.err
	}
	return p, nil
}

func decodeZip(res *protocol.Result, s *protocol.Session, r *binary.Reader) (*protocol.Position, error) {
	r.U8()  // header
	r.U16() // length
	if typ := r.U8(); typ != 0x10 || r.Err() != nil {
		return nil, r.Err()
	}
	id := hex.EncodeToString(r.Read(5))
	if len(id) < 9 || !identify(res, id[:9]) {
		return nil, nil
	}
	r.U8()  // model
	r.U16() // software version
	p := newPosition()
	db := groupb.NewDateBuilder()
	db.SetDate(int(r.U8()), int(r.U8()), int(r.U8()))
	db.SetTime(int(r.U8()), int(r.U8()), int(r.U8()))
	setTime(p, db.Date())
	r.U16() // lac
	r.U8()  // cid
	p.Latitude = float64(r.U8()) + float64(r.BCD(6))/1000000.0
	p.Longitude = float64(r.U8()) + float64(r.BCD(6))/1000000.0
	p.Speed = protocol.MpsFromKnots(float64(r.U16()) + float64(r.BCD(2))/100.0)
	p.Course = float64(r.U16()) + float64(r.BCD(2))/100.0
	flags := int(r.U8())
	p.Valid = check(flags, 7)
	if check(flags, 6) {
		p.Latitude = -p.Latitude
	}
	if check(flags, 5) {
		p.Longitude = -p.Longitude
	}
	p.Set(protocol.KeyOdometer, int64(r.U32()))
	p.Set(protocol.KeyPower, float64(r.U8())+float64(r.BCD(2))/100.0)
	io := int(r.U8())
	p.Set(protocol.KeyIgnition, check(io, 0))
	for i := 1; i <= 3; i++ {
		p.Set(protocol.PrefixIn+strconv.Itoa(i), check(io, i))
	}
	for i := 1; i <= 2; i++ {
		p.Set(protocol.PrefixOut+strconv.Itoa(i), check(io, i+3))
	}
	p.Set(protocol.KeyEvent, int(r.U8()))
	hbm := hbmOption(s)
	if hbm == 1 {
		p.Set(protocol.KeyHours, int64(r.U32()))
		p.Set(protocol.KeyBattery, int(r.U16()))
		if r.U8() == 0 {
			p.Set(protocol.KeyArchive, true)
		}
	}
	if hbm == 2 {
		cid := int(r.U16())
		mcc := int(r.U16())
		mnc := int(r.U8())
		rssi := int(r.U16())
		lac := int(r.U16())
		p.Network = &protocol.Network{CellTowers: []protocol.CellTower{{
			MCC: mcc, MNC: mnc, LAC: int64(lac), CellID: int64(cid), Signal: rssi}}}
		r.U8() // timing advance
	}
	r.U8() // footer
	if r.Err() != nil {
		return nil, r.Err()
	}
	return p, nil
}

func decodeBinary(res *protocol.Result, r *binary.Reader) (*protocol.Position, error) {
	typ := r.U8()
	r.U16() // length
	id := r.Read(5)
	if r.Err() != nil || !identify(res, hex.EncodeToString(id)) {
		return nil, r.Err()
	}
	p := newPosition()
	mask := int(r.U24())
	if check(mask, 1) {
		r.U8() // model
	}
	if check(mask, 2) {
		groupb.SetString(p, protocol.KeyVersionFw, fmt.Sprintf("%d.%d.%d", r.U8(), r.U8(), r.U8()))
	}
	if check(mask, 3) && r.U8() == 0 {
		p.Set(protocol.KeyArchive, true)
	}
	if check(mask, 4) && check(mask, 5) {
		db := groupb.NewDateBuilder()
		db.SetDate(int(r.U8()), int(r.U8()), int(r.U8()))
		db.SetTime(int(r.U8()), int(r.U8()), int(r.U8()))
		setTime(p, db.Date())
	}
	if check(mask, 6) {
		r.U32() // cell
	}
	if check(mask, 7) {
		r.U16() // mcc
	}
	if check(mask, 8) {
		r.U16() // mnc
	}
	if check(mask, 9) {
		r.U16() // lac
	}
	if check(mask, 10) {
		p.Set(protocol.KeyRSSI, int(r.U8()))
	}
	if check(mask, 11) {
		p.Latitude = float64(r.SignedMagnitude32()) / 1000000.0
	}
	if check(mask, 12) {
		p.Longitude = float64(r.SignedMagnitude32()) / 1000000.0
	}
	if check(mask, 13) {
		p.Speed = protocol.MpsFromKph(float64(r.U16()) / 100.0)
	}
	if check(mask, 14) {
		p.Course = float64(r.U16()) / 100.0
	}
	if check(mask, 15) {
		p.Set(protocol.KeySatellites, int(r.U8()))
	}
	if check(mask, 16) {
		p.Valid = r.U8() > 0
	}
	if check(mask, 17) {
		input := int(r.U8())
		p.Set(protocol.KeyIgnition, check(input, 0))
		p.Set(protocol.KeyInput, input)
	}
	if check(mask, 18) {
		p.Set(protocol.KeyOutput, int(r.U8()))
	}
	alertID := 0
	if check(mask, 19) {
		alertID = int(r.U8())
		if typ == 0x82 {
			p.AddAlarm(decodeAlert(alertID))
		}
	}
	if check(mask, 20) {
		r.U16() // alert modifier
	}
	if check(mask, 21) && alertID == 59 {
		groupb.SetString(p, protocol.KeyDriverUniqueID, hex.EncodeToString(r.Read(8)))
	}
	if r.Err() != nil {
		return nil, r.Err()
	}
	return p, nil
}

func decodeTravelReport(res *protocol.Result, values []string) (*protocol.Position, error) {
	if len(values) < 2 || !identify(res, values[1]) {
		return nil, nil
	}
	p := newPosition()
	groupb.LastLocation(p, nil)
	groupb.SetString(p, protocol.KeyDriverUniqueID, values[len(values)-1])
	return p, nil
}

func decodeCrashReport(res *protocol.Result, s *protocol.Session, buf []byte) ([]protocol.Position, error) {
	if len(buf) < 4 {
		return nil, fmt.Errorf("%w: crash report header", protocol.ErrInvalidFrame)
	}
	if buf[3] != ';' {
		return nil, nil
	}
	if len(buf) < 23 {
		return nil, fmt.Errorf("%w: crash report header", protocol.ErrInvalidFrame)
	}
	values := groupb.Split(binary.ASCII(buf[:23]), ";")
	if len(values) < 4 {
		return nil, fmt.Errorf("%w: crash report header", protocol.ErrInvalidFrame)
	}
	if !identify(res, values[1]) {
		return nil, nil
	}
	c := &cursor{v: values}
	currentIndex := c.atoi(values[2])
	totalIndex := c.atoi(values[3])
	if c.err != nil {
		return nil, c.err
	}
	chunk := buf[23:]
	if len(chunk) < 3 {
		return nil, fmt.Errorf("%w: crash report chunk", protocol.ErrInvalidFrame)
	}
	chunk = chunk[:len(chunk)-3]
	crash, _ := s.Values[valCrash].([]byte)
	if len(crash)+len(chunk) > maxCrash {
		delete(s.Values, valCrash)
		return nil, fmt.Errorf("%w: crash report exceeds %d bytes", protocol.ErrFrameTooLarge, maxCrash)
	}
	crash = append(crash, chunk...)
	if currentIndex != totalIndex {
		s.SetValue(valCrash, crash)
		return nil, nil
	}
	delete(s.Values, valCrash)
	r := binary.NewReader(crash)
	db := groupb.NewDateBuilder()
	db.SetDate(int(r.U8()), int(r.U8()), int(r.U8()))
	db.SetTime(int(r.U8()), int(r.U8()), int(r.U8()))
	crashTime := db.Date()
	times := []time.Time{
		crashTime.Add(-3 * time.Second), crashTime.Add(-2 * time.Second),
		crashTime.Add(-1 * time.Second), crashTime.Add(1 * time.Second),
	}
	var positions []protocol.Position
	for _, t := range times {
		p := newPosition()
		p.Valid = true
		setTime(p, t)
		p.Latitude = float64(r.I32LE()) / 10000000.0
		p.Longitude = float64(r.I32LE()) / 10000000.0
		p.Speed = protocol.MpsFromKph(float64(r.U16()) / 100.0)
		p.Course = float64(r.U16()) / 100.0
		var sb strings.Builder
		sb.WriteByte('[')
		for i := 0; i < 100; i++ {
			if sb.Len() > 1 {
				sb.WriteByte(',')
			}
			fmt.Fprintf(&sb, "[%d,%d,%d]", r.I16LE(), r.I16LE(), r.I16LE())
		}
		sb.WriteByte(']')
		p.Set(protocol.KeyGSensor, sb.String())
		positions = append(positions, *p)
	}
	if r.Err() != nil {
		return nil, r.Err()
	}
	return positions, nil
}
