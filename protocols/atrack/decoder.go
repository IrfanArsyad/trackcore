package atrack

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.AtrackProtocolDecoder@45ae7321.
// Modifications: exceptions become errors (never panics); responses are
// returned in Result.Responses (AckAfterCommit; keep-alive echo
// AckImmediate); a record that fails after the ACK was produced keeps the
// ACK and drops the records (upstream sent the ACK before throwing);
// photos are returned as Result.Media; configuration comes from session
// options.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/protocols/internal/groupb"
)

const minDataLength = 40

const keyMedia = "atrack.media"

type options struct {
	longDate    bool
	decimalFuel bool
	custom      bool
	frameMask   int
	form        string
	hasForm     bool
	alarmMap    map[int]string
	mediaMax    int
}

// loadOptions mirrors AtrackProtocolDecoder.init (config keys
// atrack.longDate, decimalFuel, custom, frameMask, form, alarmMap).
func loadOptions(s *protocol.Session) options {
	o := options{
		longDate:    s.BoolOption("longDate", false),
		decimalFuel: s.BoolOption("decimalFuel", false),
		custom:      s.BoolOption("custom", false),
		mediaMax:    DefaultMediaBufferSize,
	}
	if v, err := strconv.Atoi(s.Option("frameMask", "")); err == nil {
		o.frameMask = v
	}
	if f := s.Option("form", ""); f != "" {
		o.form, o.hasForm, o.custom = f, true, true
	}
	if m := s.Option("alarmMap", ""); m != "" {
		o.alarmMap = map[int]string{}
		for _, pair := range groupb.Split(m, ",") {
			eq := strings.IndexByte(pair, '=')
			if pair == "" || eq < 0 {
				continue
			}
			if k, err := groupb.ParseInt(pair[:eq]); err == nil {
				o.alarmMap[k] = pair[eq+1:]
			}
		}
	}
	if v, err := strconv.Atoi(s.Option("mediaBufferSize", "")); err == nil && v > 0 {
		o.mediaMax = v
	}
	return o
}

type decoder struct {
	s    *protocol.Session
	opts options
}

func errf(format string, args ...any) error {
	return fmt.Errorf("%w: atrack: %s", protocol.ErrInvalidFrame, fmt.Sprintf(format, args...))
}

func newPosition() *protocol.Position { return &protocol.Position{Attributes: map[string]any{}} }

// javaTrim is String.trim(): strips chars <= U+0020 at both ends.
func javaTrim(s string) string { return strings.TrimFunc(s, func(r rune) bool { return r <= ' ' }) }

func (d *decoder) decode(frame []byte) (*protocol.Result, error) {
	if len(frame) < 2 {
		return nil, errf("frame of %d bytes", len(frame))
	}
	if frame[0] == 0xfe && frame[1] == 0x02 {
		// keep-alive: echoed back as is
		return &protocol.Result{Responses: [][]byte{append([]byte(nil), frame...)}, AckPolicy: protocol.AckImmediate}, nil
	}
	if frame[0] == '$' {
		return d.decodeInfo(javaTrim(binary.ASCII(frame)))
	}
	if len(frame) < 3 {
		return nil, errf("frame of %d bytes", len(frame))
	}
	if frame[2] == ',' {
		return d.decodeText(javaTrim(binary.ASCII(frame)))
	}
	r := binary.NewReader(frame)
	prefix := r.ASCII(2)
	r.U16() // checksum
	r.U16() // length
	index := r.U16()
	id := int64(r.U64())
	if err := r.Err(); err != nil {
		return nil, err
	}
	uid := strconv.FormatInt(id, 10)
	res := &protocol.Result{Identify: uid, AckPolicy: protocol.AckAfterCommit,
		Responses: [][]byte{response(id, int(index))}}
	var err error
	if prefix == "@R" {
		err = d.decodePhoto(res, r, id)
	} else {
		var positions []protocol.Position
		positions, err = d.decodeBinary(r)
		res.Positions = positions
	}
	if err != nil {
		// upstream already wrote the ACK before the exception
		res.Positions, res.Media = nil, nil
	}
	return res, nil
}

// response is AtrackProtocolDecoder.sendResponse.
func response(id int64, index int) []byte {
	w := binary.NewWriter(12)
	w.U16(0xfe02)
	w.U64(uint64(id))
	w.U16(uint16(index))
	b, _ := w.Result()
	return append([]byte(nil), b...)
}

// readString reads a NUL-terminated string; ok=false is upstream null.
// Without a terminator one byte is consumed like upstream readByte().
func readString(r *binary.Reader) (string, bool) {
	rest := r.Rest()
	idx := -1
	for i, b := range rest {
		if b == 0 {
			idx = i
			break
		}
	}
	var s string
	ok := false
	if idx > 0 {
		s, ok = binary.ASCII(r.Read(idx)), true
	}
	r.U8()
	return s, ok
}

var patternInfo = groupb.NewPattern().
	Text("$INFO=").
	Number("(d+),").        // unit id
	Expression("([^,]+),"). // model
	Expression("([^,]+),"). // firmware version
	Number("d+,").          // imei
	Number("d+,").          // imsi
	Number("d+,").          // sim card id
	Number("(d+),").        // power
	Number("(d+),").        // battery
	Number("(d+),").        // satellites
	Number("d+,").          // gsm status
	Number("(d+),").        // rssi
	Number("d+,").          // connection status
	Number("d+").           // antenna status
	Any().
	Compile()

func (d *decoder) decodeInfo(sentence string) (*protocol.Result, error) {
	p := newPosition()
	groupb.LastLocation(p, nil)
	res := &protocol.Result{AckPolicy: protocol.AckAfterCommit}
	if strings.HasPrefix(sentence, "$INFO") {
		parser := groupb.NewParser(patternInfo, sentence)
		if !parser.Matches() {
			return &protocol.Result{AckPolicy: protocol.AckNone}, nil
		}
		res.Identify = parser.Next()
		groupb.SetString(p, "model", parser.Next())
		groupb.SetString(p, protocol.KeyVersionFw, parser.Next())
		p.Set(protocol.KeyPower, float64(parser.NextIntReq())/10.0)
		p.Set(protocol.KeyBattery, float64(parser.NextIntReq())/10.0)
		p.Set(protocol.KeySatellites, parser.NextIntReq())
		p.Set(protocol.KeyRSSI, parser.NextIntReq())
		if err := parser.Err(); err != nil {
			return nil, err
		}
	} else {
		if d.s.UniqueID == "" {
			return nil, protocol.ErrNotIdentified
		}
		groupb.SetString(p, protocol.KeyResult, sentence)
	}
	res.Positions = []protocol.Position{*p}
	return res, nil
}

var pattern = groupb.NewPattern().
	Number("(d+),").      // date and time
	Number("d+,").        // rtc date and time
	Number("d+,").        // device date and time
	Number("(-?d+),").    // longitude
	Number("(-?d+),").    // latitude
	Number("(d+),").      // course
	Number("(d+),").      // report id
	Number("(d+.?d*),").  // odometer
	Number("(d+),").      // hdop
	Number("(d+),").      // inputs
	Number("(d+),").      // speed
	Number("(d+),").      // outputs
	Number("(d+),").      // adc
	Number("([^,]+)?,").  // driver
	Number("(d+),").      // temp1
	Number("(d+),").      // temp2
	Expression("[^,]*,"). // text message
	Expression("(.*)").   // custom data
	OptionalN(2).
	Compile()

var patternFuls = groupb.CompileJava(`FULS:F=(\p{XDigit}+) t=(\p{XDigit}+) N=(\p{XDigit}+)`, false)

// indexOf is Java String.indexOf(ch, fromIndex).
func indexOf(s string, ch byte, from int) int {
	if from < 0 {
		from = 0
	}
	if from >= len(s) {
		return -1
	}
	if i := strings.IndexByte(s[from:], ch); i >= 0 {
		return from + i
	}
	return -1
}

func (d *decoder) decodeText(sentence string) (*protocol.Result, error) {
	positionIndex := -1
	for i := 0; i < 5; i++ {
		positionIndex = indexOf(sentence, ',', positionIndex+1)
	}
	if positionIndex < 0 {
		return nil, errf("text header incomplete")
	}
	headers := groupb.Split(sentence[:positionIndex], ",")
	if len(headers) < 5 {
		return nil, errf("text header has %d fields", len(headers))
	}
	id, err := groupb.ParseLong(headers[2])
	if err != nil {
		return nil, errf("text id %q", headers[2])
	}
	index, err := groupb.ParseInt(headers[3])
	if err != nil {
		return nil, errf("text index %q", headers[3])
	}
	if headers[4] == "" {
		return &protocol.Result{AckPolicy: protocol.AckNone}, nil
	}
	res := &protocol.Result{Identify: headers[4], AckPolicy: protocol.AckAfterCommit,
		Responses: [][]byte{response(id, index)}}
	var positions []protocol.Position
	for _, line := range groupb.Split(sentence[positionIndex+1:], "\r\n") {
		p, err := d.decodeTextLine(line)
		if err != nil {
			return res, nil // upstream exception after the ACK: records lost
		}
		if p != nil {
			positions = append(positions, *p)
		}
	}
	res.Positions = positions
	return res, nil
}

// parseDateTime is DateUtil.parse("yyyyMMddHHmmss", UTC) with the SMART
// resolver (day clamped to the month, 24:00:00 rolls over).
func parseDateTime(s string) (time.Time, error) {
	if len(s) != 14 {
		return time.Time{}, errf("date %q", s)
	}
	n := func(a, b int) int { v, _ := strconv.Atoi(s[a:b]); return v }
	y, mo, dd, h, mi, sec := n(0, 4), n(4, 6), n(6, 8), n(8, 10), n(10, 12), n(12, 14)
	if mo < 1 || mo > 12 || dd < 1 || dd > 31 || h > 24 || mi > 59 || sec > 59 || (h == 24 && (mi != 0 || sec != 0)) {
		return time.Time{}, errf("date %q", s)
	}
	if last := time.Date(y, time.Month(mo)+1, 0, 0, 0, 0, 0, time.UTC).Day(); dd > last {
		dd = last
	}
	return time.Date(y, time.Month(mo), dd, h, mi, sec, 0, time.UTC), nil
}

func (d *decoder) decodeTextLine(sentence string) (*protocol.Position, error) {
	parser := groupb.NewParser(pattern, sentence)
	if !parser.Matches() {
		return nil, nil
	}
	p := newPosition()
	p.Valid = true
	ts := parser.Next()
	if len(ts) >= 14 {
		t, err := parseDateTime(ts)
		if err != nil {
			return nil, err
		}
		p.FixTime, p.DeviceTime = t, t
	} else {
		sec, err := groupb.ParseLong(ts)
		if err != nil {
			return nil, errf("time %q", ts)
		}
		t := time.UnixMilli(sec * 1000).UTC()
		p.FixTime, p.DeviceTime = t, t
	}
	p.Longitude = float64(parser.NextIntReq()) / 1000000.0
	p.Latitude = float64(parser.NextIntReq()) / 1000000.0
	p.Course = float64(parser.NextIntReq())
	p.Set(protocol.KeyEvent, parser.NextIntReq())
	p.Set(protocol.KeyOdometer, parser.NextDoubleReq()*100)
	p.Set(protocol.KeyHDOP, float64(parser.NextIntReq())/10.0)
	p.Set(protocol.KeyInput, parser.NextIntReq())
	p.Speed = protocol.MpsFromKph(float64(parser.NextIntReq()))
	p.Set(protocol.KeyOutput, parser.NextIntReq())
	p.Set(protocol.PrefixADC+"1", parser.NextIntReq())
	if parser.HasNext() {
		groupb.SetString(p, protocol.KeyDriverUniqueID, parser.Next())
	}
	p.Set(protocol.PrefixTemp+"1", parser.NextIntReq())
	p.Set(protocol.PrefixTemp+"2", parser.NextIntReq())
	if err := parser.Err(); err != nil {
		return nil, err
	}
	if d.opts.custom {
		data, ok := parser.NextNullable()
		if !ok {
			return nil, errf("custom data missing")
		}
		form := d.opts.form
		if !d.opts.hasForm {
			c := strings.IndexByte(data, ',')
			if c < 0 || c < 3 {
				return nil, errf("custom form missing")
			}
			form = data[3:c]
			data = data[c+1:]
		}
		if err := d.readTextCustomData(p, data, form); err != nil {
			return nil, err
		}
	}
	return p, nil
}

type cellTower struct {
	mcc, mnc, lac, signal *int
	cid                   *int64
}

func intp(v int) *int       { return &v }
func int64p(v int64) *int64 { return &v }

func (c *cellTower) apply(p *protocol.Position, requireCid bool) {
	if c.mcc != nil && c.mnc != nil && c.cid != nil && (!requireCid || *c.cid != 0) && c.lac != nil {
		ct := protocol.CellTower{MCC: *c.mcc, MNC: *c.mnc, LAC: int64(*c.lac), CellID: *c.cid}
		if c.signal != nil {
			ct.Signal = *c.signal
		}
		p.Network = &protocol.Network{CellTowers: []protocol.CellTower{ct}}
	} else if c.signal != nil {
		p.Set(protocol.KeyRSSI, *c.signal)
	}
}

var textValueSplit = regexp.MustCompile(",|\r\n")

func (d *decoder) readTextCustomData(p *protocol.Position, data, form string) error {
	if form == "" {
		return errf("empty custom form")
	}
	var err error
	ival := func(s string) int {
		v, e := groupb.ParseInt(s)
		if e != nil && err == nil {
			err = errf("custom value %q", s)
		}
		return v
	}
	var cell cellTower
	keys := groupb.Split(form[1:], "%")
	values := groupb.SplitRegexp(data, textValueSplit)
	for i := 0; i < len(keys) && i < len(values) && err == nil; i++ {
		v := values[i]
		switch keys[i] {
		case "SA":
			p.Set(protocol.KeySatellites, ival(v))
		case "MV":
			p.Set(protocol.KeyPower, float64(ival(v))/10.0)
		case "BV":
			p.Set(protocol.KeyBattery, float64(ival(v))/10.0)
		case "GQ":
			cell.signal = intp(ival(v))
		case "CE":
			c, e := groupb.ParseLong(v)
			if e != nil {
				return errf("cell id %q", v)
			}
			cell.cid = int64p(c)
		case "LC":
			cell.lac = intp(ival(v))
		case "CN":
			if len(v) > 3 {
				cell.mcc = intp(ival(v[:3]))
				cell.mnc = intp(ival(v[3:]))
			}
		case "PC":
			p.Set(protocol.PrefixCount+"1", ival(v))
		case "AT":
			p.Altitude = float64(ival(v))
		case "RP":
			p.Set(protocol.KeyRPM, ival(v))
		case "GS":
			p.Set(protocol.KeyRSSI, ival(v))
		case "DT":
			p.Set(protocol.KeyArchive, ival(v) == 1)
		case "VN":
			groupb.SetString(p, protocol.KeyVIN, v)
		case "TR":
			p.Set(protocol.KeyThrottle, ival(v))
		case "ET":
			p.Set(protocol.KeyCoolantTemp, ival(v))
		case "FL":
			p.Set(protocol.KeyFuel, ival(v))
		case "FC":
			p.Set(protocol.KeyFuelConsumption, ival(v))
		case "AV1":
			p.Set(protocol.PrefixADC+"1", ival(v))
		case "CD":
			groupb.SetString(p, protocol.KeyICCID, v)
		case "EH":
			p.Set(protocol.KeyHours, protocol.MsFromHours(float64(ival(v))/10.0))
		case "IA":
			p.Set("intakeTemp", ival(v))
		case "EL":
			p.Set(protocol.KeyEngineLoad, ival(v))
		case "HA":
			if ival(v) > 0 {
				p.AddAlarm(protocol.AlarmAcceleration)
			}
		case "HB":
			if ival(v) > 0 {
				p.AddAlarm(protocol.AlarmBraking)
			}
		case "HC":
			if ival(v) > 0 {
				p.AddAlarm(protocol.AlarmCornering)
			}
		case "MT":
			p.Set(protocol.KeyMotion, ival(v) > 0)
		case "BC":
			if e := d.decodeBC(p, v); e != nil {
				return e
			}
		}
	}
	if err != nil {
		return err
	}
	cell.apply(p, false)
	return nil
}

func (d *decoder) decodeBC(p *protocol.Position, v string) error {
	if d.opts.frameMask == 1 {
		raw, err := binary.ParseHex(v)
		if err != nil {
			return errf("beacon hex")
		}
		r := binary.NewReader(raw)
		index := 1
		for r.Remaining() > 0 && r.Err() == nil {
			length := int(r.U8())
			id := r.U8()
			r.Skip(6) // mac
			if id == 0xE0 {
				p.Set("tag"+strconv.Itoa(index)+"Temp", float64(r.I16())/100.0)
				r.Skip(length - 1 - 6 - 2)
			} else {
				r.Skip(length - 1 - 6)
			}
			index++
		}
		return r.Err()
	}
	parts := groupb.Split(v, ":")
	if len(parts) < 3 {
		return errf("beacon value %q", v)
	}
	mode, err1 := groupb.ParseInt(parts[0])
	mask, err2 := groupb.ParseInt(parts[1])
	raw, err3 := binary.ParseHex(parts[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return errf("beacon value %q", v)
	}
	return decodeBeaconData(p, mode, mask, binary.NewReader(raw))
}

func check(v, bit int) bool { return binary.Check(uint64(v), bit) }

func decodeBeaconData(p *protocol.Position, mode, mask int, data *binary.Reader) error {
	i := 1
	for data.Remaining() > 0 {
		start := data.Offset()
		tag := "tag" + strconv.Itoa(i)
		if check(mask, 7) {
			p.Set(tag+"Id", data.Hex(6))
		}
		switch mode {
		case 1:
			if check(mask, 6) {
				data.U16() // major
			}
			if check(mask, 5) {
				data.U16() // minor
			}
			if check(mask, 4) {
				data.U8() // tx power
			}
			if check(mask, 3) {
				p.Set(tag+"Rssi", int(data.U8()))
			}
		case 2:
			if check(mask, 6) {
				data.U16() // battery voltage
			}
			if check(mask, 5) {
				p.Set(tag+"Temp", int(data.U16()))
			}
			if check(mask, 4) {
				data.U8() // tx power
			}
			if check(mask, 3) {
				p.Set(tag+"Rssi", int(data.U8()))
			}
		case 3:
			if check(mask, 6) {
				p.Set(tag+"Humidity", int(data.U16()))
			}
			if check(mask, 5) {
				p.Set(tag+"Temp", int(data.U16()))
			}
			if check(mask, 3) {
				p.Set(tag+"Rssi", int(data.U8()))
			}
			if check(mask, 2) {
				data.U16()
			}
		case 4:
			if check(mask, 6) {
				hardwareID := data.U8()
				if check(mask, 5) {
					switch hardwareID {
					case 1, 4:
						data.Skip(11) // fuel
					case 2:
						data.Skip(2) // temperature
					case 3:
						data.Skip(6) // temperature and luminosity
					case 5:
						data.Skip(10) // temperature, humidity, luminosity and pressure
					}
				}
			}
			if check(mask, 4) {
				data.Skip(9) // name
			}
		}
		if err := data.Err(); err != nil {
			return err
		}
		if data.Offset() == start {
			break
		}
		i++
	}
	return nil
}

func (d *decoder) readBinaryCustomData(p *protocol.Position, buf *binary.Reader, form string) error {
	if form == "" {
		return errf("empty custom form")
	}
	var cell cellTower
	str := func(key string) {
		if v, ok := readString(buf); ok {
			groupb.SetString(p, key, v)
		}
	}
	skipString := func() { readString(buf) }
	for _, key := range groupb.Split(form[1:], "%") {
		switch key {
		case "SA":
			p.Set(protocol.KeySatellites, int(buf.U8()))
		case "MT":
			p.Set(protocol.KeyMotion, buf.U8() > 0)
		case "MV":
			p.Set(protocol.KeyPower, float64(buf.U16())/10.0)
		case "BV":
			p.Set(protocol.KeyBattery, float64(buf.U16())/10.0)
		case "GQ":
			cell.signal = intp(int(buf.U8()))
		case "CE":
			cell.cid = int64p(int64(buf.U32()))
		case "LC":
			cell.lac = intp(int(buf.U16()))
		case "CN":
			combined := int(int64(buf.U32()) % 100000) // cccnn
			cell.mcc = intp(combined / 100)
			cell.mnc = intp(combined % 100)
		case "RL":
			buf.U8() // rxlev
		case "PC":
			p.Set(protocol.PrefixCount+"1", int64(buf.U32()))
		case "AT":
			p.Altitude = float64(buf.U32())
		case "RP":
			p.Set(protocol.KeyRPM, int(buf.U16()))
		case "GS":
			p.Set(protocol.KeyRSSI, int(buf.U8()))
		case "DT":
			p.Set(protocol.KeyArchive, buf.U8() == 1)
		case "VN":
			str(protocol.KeyVIN)
		case "MF":
			buf.U16() // mass air flow rate
		case "EL":
			buf.U8() // engine load
		case "TR":
			p.Set(protocol.KeyThrottle, int(buf.U8()))
		case "ET":
			p.Set(protocol.PrefixTemp+"1", int(buf.U16()))
		case "FL":
			p.Set(protocol.KeyFuel, int(buf.U8()))
		case "ML":
			buf.U8() // mil status
		case "FC":
			p.Set(protocol.KeyFuelConsumption, int64(buf.U32()))
		case "CI":
			skipString() // format string
		case "AV1":
			p.Set(protocol.PrefixADC+"1", int(buf.U16()))
		case "NC":
			skipString() // gsm neighbor cell info
		case "SM":
			buf.U16() // max speed between reports
		case "GL":
			skipString() // google link
		case "MA":
			skipString() // mac address
		case "PD":
			buf.U8() // pending code status
		case "CD":
			str(protocol.KeyICCID)
		case "CM":
			buf.U64() // imsi
		case "GN":
			buf.Skip(60) // g sensor data
		case "GV":
			buf.Skip(6) // maximum g force
		case "ME":
			buf.U64() // imei
		case "IA":
			buf.U8() // intake air temperature
		case "MP":
			buf.U8() // manifold absolute pressure
		case "EO":
			p.Set(protocol.KeyOdometer, protocol.MetersFromMiles(float64(buf.U32())))
		case "EH":
			p.Set(protocol.KeyHours, int64(buf.U32())*360000)
		case "ZO1", "ZO2", "ZO3", "ZO5", "ZO7", "ZO8", "ZO11", "ZO12", "ZO13", "ZO15", "ZO16", "ZO17":
			buf.U8()
		case "ZO4":
			p.Set(protocol.KeyThrottle, float64(buf.U8())*0.4)
		case "ZO6":
			p.Set(protocol.KeyOBDSpeed, float64(buf.U8())*0.805)
		case "ZO9":
			p.Set(protocol.KeyEngineLoad, float64(buf.U8())*0.5)
		case "ZO10":
			p.Set(protocol.KeyFuel, float64(buf.U8())*0.5)
		case "ZO14":
			p.Set(protocol.KeyCoolantTemp, int(buf.U8()))
		case "ZH1":
			buf.U16() // cargo weight
		case "ZH2":
			p.Set(protocol.KeyFuelConsumption, float64(buf.U16())*16.428/3600)
		case "ZH3":
			p.Set(protocol.KeyRPM, float64(buf.U16())*0.25)
		case "ZL1", "ZL3":
			buf.U32() // fuel used (natural gas), vehicle hours
		case "ZL2":
			p.Set(protocol.KeyOdometer, int64(buf.U32())*161)
		case "ZL4":
			p.Set(protocol.KeyHours, int64(buf.U32())*5*36000)
		case "ZS1":
			str(protocol.KeyVIN)
		case "JO1", "JO2", "JO3", "JO6", "JO7", "JO8", "JO9", "JO10", "JO12":
			buf.U8()
		case "JO4":
			p.Set(protocol.KeyEngineLoad, int(buf.U8()))
		case "JO5":
			p.Set(protocol.KeyFuel, float64(buf.U8())*0.4)
		case "JO11":
			p.Set(protocol.KeyCoolantTemp, int(buf.U8())-40)
		case "JH1":
			p.Set(protocol.KeyOBDSpeed, float64(buf.U16())/256.0)
		case "JH2":
			p.Set(protocol.KeyRPM, float64(buf.U16())*0.125)
		case "JH3", "JH4", "JH5", "JH6", "JH7":
			index := int(key[2]-'0') - 2
			p.Set("axleWeight"+strconv.Itoa(index), float64(buf.U16())*0.5)
		case "JH8":
			p.Set(protocol.KeyOdometerService, int(buf.U16())*5)
		case "JH9", "JH10", "JH12":
			buf.U16() // tachograph speed, ambient air temperature, fuel economy
		case "JH11":
			p.Set(protocol.KeyFuelConsumption, float64(buf.U16())/20.0)
		case "JL1":
			p.Set(protocol.KeyFuelUsed, float64(buf.U32())*0.5)
		case "JL2":
			p.Set(protocol.KeyHours, int64(buf.U32())*5*36000)
		case "JL3":
			p.Set(protocol.KeyOdometer, int64(buf.U32())*1000)
		case "JL4":
			p.Set(protocol.KeyFuelUsed, float64(buf.U32())/1000.0)
		case "JS1":
			str(protocol.KeyVIN)
		case "JS2":
			skipString() // fms version supported
		case "JS3":
			str("driver1")
		case "JS4":
			str("driver2")
		case "JN1", "JN2", "JN3", "JN4", "JN5":
			buf.U32()
		case "IN0":
			p.Set(protocol.KeyIgnition, buf.U8() > 0)
		case "IN1", "IN2", "IN3":
			p.Set(protocol.PrefixIn+key[2:3], buf.U8() > 0)
		case "HA":
			if buf.U8() > 0 {
				p.AddAlarm(protocol.AlarmAcceleration)
			}
		case "HB":
			if buf.U8() > 0 {
				p.AddAlarm(protocol.AlarmBraking)
			}
		case "HC":
			if buf.U8() > 0 {
				p.AddAlarm(protocol.AlarmCornering)
			}
		}
		if err := buf.Err(); err != nil {
			return err
		}
	}
	cell.apply(p, true)
	return nil
}

type mediaBuffer struct {
	overflow bool
	data     []byte
}

func (d *decoder) decodePhoto(res *protocol.Result, buf *binary.Reader, id int64) error {
	ts := buf.U32()
	index := int(buf.U8())
	count := int(buf.U8())
	n := int(buf.U16())
	chunk := buf.Read(n)
	if err := buf.Err(); err != nil {
		return err
	}
	var m *mediaBuffer
	if v, ok := d.s.Value(keyMedia); ok {
		m, _ = v.(*mediaBuffer)
	}
	if m == nil {
		m = &mediaBuffer{}
		d.s.SetValue(keyMedia, m)
	}
	last := index == count-1
	if m.overflow || len(m.data)+len(chunk) > d.opts.mediaMax {
		// upstream: writes beyond media.bufferSize throw until the transfer
		// ends; the partial image is never written
		m.overflow, m.data = true, nil
		if last {
			delete(d.s.Values, keyMedia)
		}
		return errf("photo exceeds %d bytes", d.opts.mediaMax)
	}
	m.data = append(m.data, chunk...)
	if last {
		delete(d.s.Values, keyMedia)
		t := time.UnixMilli(int64(ts) * 1000).UTC()
		p := newPosition()
		groupb.LastLocation(p, &t)
		name := strconv.FormatInt(id, 10) + ".jpg"
		p.Set(protocol.KeyImage, name)
		res.Positions = append(res.Positions, *p)
		res.Media = append(res.Media, protocol.Media{UniqueID: res.Identify, ContentType: "image/jpeg",
			Name: name, Data: m.data, Time: t, PositionIndex: len(res.Positions) - 1})
	}
	return nil
}

func (d *decoder) decodeBinary(buf *binary.Reader) ([]protocol.Position, error) {
	var positions []protocol.Position
	for buf.Remaining() >= minDataLength {
		p := newPosition()
		if d.opts.longDate {
			db := groupb.NewDateBuilder().
				SetDate(int(buf.U16()), int(buf.U8()), int(buf.U8())).
				SetTime(int(buf.U8()), int(buf.U8()), int(buf.U8()))
			p.FixTime = db.Date()
			p.DeviceTime = p.FixTime
			buf.Skip(7 + 7)
		} else {
			p.FixTime = time.UnixMilli(int64(buf.U32()) * 1000).UTC()
			p.DeviceTime = time.UnixMilli(int64(buf.U32()) * 1000).UTC()
			buf.U32() // send time
		}
		p.Valid = true
		p.Longitude = float64(buf.I32()) / 1000000.0
		p.Latitude = float64(buf.I32()) / 1000000.0
		p.Course = float64(buf.U16())
		typ := int(buf.U8())
		p.Set(protocol.KeyType, typ)
		if d.opts.alarmMap != nil {
			p.AddAlarm(d.opts.alarmMap[typ])
		}
		p.Set(protocol.KeyOdometer, int64(buf.U32())*100)
		p.Set(protocol.KeyHDOP, float64(buf.U16())/10.0)
		p.Set(protocol.KeyInput, int(buf.U8()))
		p.Speed = protocol.MpsFromKph(float64(buf.U16()))
		p.Set(protocol.KeyOutput, int(buf.U8()))
		p.Set(protocol.PrefixADC+"1", float64(buf.U16())/1000.0)
		if v, ok := readString(buf); ok {
			groupb.SetString(p, protocol.KeyDriverUniqueID, v)
		}
		p.Set(protocol.PrefixTemp+"1", float64(buf.I16())/10.0)
		p.Set(protocol.PrefixTemp+"2", float64(buf.I16())/10.0)
		if message, ok := readString(buf); ok && message != "" {
			if m := patternFuls.Regexp().FindStringSubmatch(message); m != nil {
				radix := 16
				if d.opts.decimalFuel {
					radix = 10
				}
				v, err := groupb.ParseIntRadix(m[3], radix)
				if err != nil {
					return nil, errf("fuel %q", m[3])
				}
				p.Set(protocol.KeyFuel, float64(v)/10.0)
			} else {
				p.Set("message", message)
			}
		}
		if err := buf.Err(); err != nil {
			return nil, err
		}
		if d.opts.custom {
			form := d.opts.form
			if !d.opts.hasForm {
				s, ok := readString(buf)
				s = javaTrim(s)
				if !ok || len(s) < 3 {
					return nil, errf("custom form missing")
				}
				form = s[3:]
			}
			if err := d.readBinaryCustomData(p, buf, form); err != nil {
				return nil, err
			}
		}
		positions = append(positions, *p)
	}
	return positions, buf.Err()
}
