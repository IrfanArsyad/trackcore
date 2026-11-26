package meitrack

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.MeitrackProtocolDecoder@45ae7321.
// Modifications: replies are returned in Result.Responses (AckAfterCommit);
// photo chunks are reassembled in a bounded per-session buffer and the
// completed photo is returned as Result.Media (upstream writes a media
// file); upstream runtime exceptions (out-of-range reads, number formats)
// reject the frame with an error wrapping protocol.ErrInvalidFrame.

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/protocols/internal/groupb"
)

var pattern = groupb.NewPattern().
	Text("$$").Expression("."). // flag
	Number("d+,").              // length
	Number("(d+),").            // imei
	Number("xxx,").             // command
	Number("d+,").Optional().
	Number("(d+),").                    // event
	Number("(-?d+.d+),").               // latitude
	Number("(-?d+.d+),").               // longitude
	Number("(dd)(dd)(dd)").             // date (yymmdd)
	Number("(dd)(dd)(dd),").            // time (hhmmss)
	Number("([AV]),").                  // validity
	Number("(d+),").                    // satellites
	Number("(d+),").                    // rssi
	Number("(d+.?d*),").                // speed
	Number("(d+),").                    // course
	Number("(d+.?d*),").                // hdop
	Number("(-?d+),").                  // altitude
	Number("(d+),").                    // odometer
	Number("(d+),").                    // runtime
	Number("(d+)|").                    // mcc
	Number("(d+)|").                    // mnc
	Number("(x+)?|").                   // lac
	Number("(x+)?,").                   // cid
	Number("(xx)").                     // input
	Number("(xx),").                    // output
	GroupBegin().                       //
	Number("(d+.d+)|").                 // battery
	Number("(d+.d+)|").                 // power
	Number("d+.d+|").                   // rtc voltage
	Number("d+.d+|").                   // mcu voltage
	Number("d+.d+,").                   // gps voltage
	Or().                               //
	Number("(x+)?|").                   // adc1
	Number("(x+)?|").                   // adc2
	Number("(x+)?|").                   // adc3
	Number("(x+)|").                    // battery
	Number("(x+)?,").                   // power
	GroupEnd().                         //
	GroupBegin().                       //
	Expression("([^,]+)?,").Optional(). // event specific
	Expression("[^,]*,").               // reserved
	Number("(d+)?,").                   // protocol
	Number("(x{4})?").                  // fuel
	GroupBegin().                       //
	Number(",(x{6}(?:|x{6})*)?").       // temperature
	GroupBegin().                       //
	Number(",(d+)").                    // data count
	Expression(",([^*]*)").             // data
	GroupEndQ("?").                     //
	GroupEndQ("?").                     //
	Or().                               //
	Any().                              //
	GroupEnd().                         //
	Text("*").                          //
	Number("xx").                       //
	Text("\r\n").Optional().            //
	Compile()

var errFrame = fmt.Errorf("%w: meitrack", protocol.ErrInvalidFrame)

const keyMedia = "meitrack.media"

type decoder struct {
	s   *protocol.Session
	buf []byte
	res *protocol.Result
}

func decodeAlarm(event int) string {
	switch event {
	case 1:
		return protocol.AlarmSOS
	case 17:
		return protocol.AlarmLowBattery
	case 18:
		return protocol.AlarmLowPower
	case 19:
		return protocol.AlarmOverspeed
	case 20:
		return protocol.AlarmGeofenceEnter
	case 21:
		return protocol.AlarmGeofenceExit
	case 22:
		return protocol.AlarmPowerRestored
	case 23:
		return protocol.AlarmPowerCut
	case 36:
		return protocol.AlarmTow
	case 44:
		return protocol.AlarmJamming
	case 78:
		return protocol.AlarmAccident
	case 90, 91:
		return protocol.AlarmCornering
	case 129:
		return protocol.AlarmBraking
	case 130:
		return protocol.AlarmAcceleration
	case 135:
		return protocol.AlarmFatigueDriving
	}
	return ""
}

// indexOf is ByteBuf.indexOf(from, writerIndex, c).
func indexOf(b []byte, from int, c byte) int {
	if from < 0 {
		from = 0
	}
	for i := from; i < len(b); i++ {
		if b[i] == c {
			return i
		}
	}
	return -1
}

// str is ByteBuf.toString(index, length, US_ASCII); out-of-range reads
// throw IndexOutOfBoundsException upstream.
func str(b []byte, index, length int) (string, error) {
	if index < 0 || length < 0 || index+length > len(b) {
		return "", fmt.Errorf("%w: field at %d+%d outside %d bytes", errFrame, index, length, len(b))
	}
	return binary.ASCII(b[index : index+length]), nil
}

// asciiSum is Checksum.sum(String): byte sum of the US-ASCII encoding
// (unmappable characters become '?') as two upper-case hex digits.
func asciiSum(s string) string {
	var sum byte
	for _, r := range s {
		if r > 0x7f {
			r = '?'
		}
		sum += byte(r)
	}
	return fmt.Sprintf("%02X", sum)
}

func newPosition() protocol.Position { return protocol.Position{Attributes: map[string]any{}} }

func setTime(p *protocol.Position, t time.Time) {
	p.FixTime, p.DeviceTime = t, t
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func (d *decoder) decode() (*protocol.Result, error) {
	buf := d.buf
	index := indexOf(buf, 0, ',')
	imei, err := str(buf, index+1, 15)
	if err != nil {
		return nil, err
	}
	index = indexOf(buf, index+1, ',')
	typ, err := str(buf, index+1, 3)
	if err != nil {
		return nil, err
	}
	switch typ {
	case "AAC":
		if allDigits(imei) {
			d.res.Identify = imei // TrackCore: bind the session so the reply is written
		}
		response := fmt.Sprintf("@@z27,%s,AAC,1*", imei)
		d.respond(response + asciiSum(response) + "\r\n")
		return d.res, nil
	case "D00":
		return d.decodePhoto(index, typ, imei)
	case "D03":
		if allDigits(imei) {
			d.res.Identify = imei
		}
		d.newMedia()
		d.requestPhotoPacket(imei, "camera_picture.jpg", 0)
		return d.res, nil
	case "D82":
		d.res.Identify = imei
		p := newPosition()
		groupb.LastLocation(&p, nil)
		result, err := str(buf, index+1, len(buf)-index-4)
		if err != nil {
			return nil, err
		}
		groupb.SetString(&p, protocol.KeyResult, result)
		d.res.Positions = append(d.res.Positions, p)
		return d.res, nil
	case "CCC":
		return d.decodeBinaryC()
	case "CCE":
		return d.decodeBinaryE()
	}
	return d.decodeRegular()
}

func (d *decoder) respond(s string) {
	d.res.Responses = append(d.res.Responses, []byte(s))
}

func (d *decoder) requestPhotoPacket(imei, file string, index int) {
	content := "D00," + file + "," + strconv.Itoa(index)
	length := 1 + len(imei) + 1 + len(content) + 5
	response := fmt.Sprintf("@@O%02d,%s,%s*", length, imei, content)
	d.respond(response + asciiSum(response) + "\r\n")
}

// ---------------------------------------------------------------- photos

type mediaBuffer struct{ data []byte }

func (d *decoder) mediaLimit() int {
	if v, err := strconv.Atoi(d.s.Option("mediaBufferSize", "")); err == nil && v > 0 {
		return v
	}
	return DefaultMediaBufferSize
}

func (d *decoder) media() *mediaBuffer {
	if v, ok := d.s.Value(keyMedia); ok {
		if m, ok := v.(*mediaBuffer); ok {
			return m
		}
	}
	return nil
}

func (d *decoder) newMedia() *mediaBuffer {
	m := &mediaBuffer{}
	d.s.SetValue(keyMedia, m)
	return m
}

func (d *decoder) dropMedia() {
	if d.s.Values != nil {
		delete(d.s.Values, keyMedia)
	}
}

func (d *decoder) decodePhoto(index int, typ, imei string) (*protocol.Result, error) {
	buf := d.buf
	m := d.media()
	if m == nil {
		m = d.newMedia()
	}
	index = index + 1 + len(typ) + 1
	field := func() (string, error) {
		end := indexOf(buf, index, ',')
		v, err := str(buf, index, end-index)
		if err != nil {
			return "", err
		}
		index = end + 1
		return v, nil
	}
	file, err := field()
	if err != nil {
		return nil, err
	}
	totalS, err := field()
	if err != nil {
		return nil, err
	}
	total, err := groupb.ParseInt(totalS)
	if err != nil {
		return nil, fmt.Errorf("%w: photo total %q", errFrame, totalS)
	}
	currentS, err := field()
	if err != nil {
		return nil, err
	}
	current, err := groupb.ParseInt(currentS)
	if err != nil {
		return nil, fmt.Errorf("%w: photo index %q", errFrame, currentS)
	}
	n := len(buf) - index - 1 - 2 - 2
	if n < 0 {
		return nil, fmt.Errorf("%w: photo chunk too short", errFrame)
	}
	if len(m.data)+n > d.mediaLimit() {
		d.dropMedia()
		return nil, fmt.Errorf("%w: meitrack photo exceeds %d bytes", protocol.ErrFrameTooLarge, d.mediaLimit())
	}
	m.data = append(m.data, buf[index:index+n]...)
	if current == total-1 {
		d.res.Identify = imei
		p := newPosition()
		groupb.LastLocation(&p, nil)
		at := d.s.Time()
		name := fmt.Sprintf("%s-%d.jpg", imei, at.Unix())
		p.Set(protocol.KeyImage, name)
		d.res.Positions = append(d.res.Positions, p)
		d.res.Media = append(d.res.Media, protocol.Media{UniqueID: imei, ContentType: "image/jpeg", Name: name,
			Data: m.data, Time: at, PositionIndex: 0})
		d.dropMedia()
		return d.res, nil
	}
	if (current+1)%8 == 0 {
		d.requestPhotoPacket(imei, file, current+1)
	}
	return d.res, nil
}

// ---------------------------------------------------------------- text reports

func (d *decoder) decodeRegular() (*protocol.Result, error) {
	parser := groupb.NewParser(pattern, binary.ASCII(d.buf))
	if !parser.Matches() {
		return nil, nil
	}
	p := newPosition()
	d.res.Identify = parser.Next()

	event := parser.NextIntReq()
	p.Set(protocol.KeyEvent, event)
	p.AddAlarm(decodeAlarm(event))

	p.Latitude = parser.NextDoubleReq()
	p.Longitude = parser.NextDoubleReq()
	setTime(&p, parser.NextDateTimeDefault())
	p.Valid = parser.Next() == "A"
	if v, ok := parser.NextInt(); ok {
		p.Set(protocol.KeySatellites, v)
	}
	rssi := parser.NextIntReq()
	p.Speed = protocol.MpsFromKph(parser.NextDoubleReq())
	p.Course = parser.NextDoubleReq()
	if v, ok := parser.NextDouble(); ok {
		p.Set(protocol.KeyHDOP, v)
	}
	p.Altitude = parser.NextDoubleReq()
	if v, ok := parser.NextInt(); ok {
		p.Set(protocol.KeyOdometer, v)
	}
	groupb.SetString(&p, "runtime", parser.Next())

	mcc := parser.NextIntReq()
	mnc := parser.NextIntReq()
	lac := parser.NextHexIntOr(0)
	cid := parser.NextHexIntOr(0)
	if mcc != 0 && mnc != 0 {
		p.Network = &protocol.Network{CellTowers: []protocol.CellTower{{MCC: mcc, MNC: mnc, LAC: int64(lac), CellID: int64(cid), Signal: rssi}}}
	}

	if v, ok := parser.NextHexInt(); ok {
		p.Set(protocol.KeyInput, v)
	}
	if v, ok := parser.NextHexInt(); ok {
		p.Set(protocol.KeyOutput, v)
	}

	if parser.HasNextN(2) {
		if v, ok := parser.NextDouble(); ok {
			p.Set(protocol.KeyBattery, v)
		}
		if v, ok := parser.NextDouble(); ok {
			p.Set(protocol.KeyPower, v)
		}
	} else {
		for i := 1; i <= 3; i++ {
			if v, ok := parser.NextHexInt(); ok {
				p.Set(fmt.Sprintf("%s%d", protocol.PrefixADC, i), v)
			}
		}
		switch strings.ToUpper(d.s.Model) {
		case "MVT340", "MVT380":
			p.Set(protocol.KeyBattery, float64(parser.NextHexIntReq())*3.0*2.0/1024.0)
			p.Set(protocol.KeyPower, float64(parser.NextHexIntOr(0))*3.0*16.0/1024.0)
		case "MT90":
			p.Set(protocol.KeyBattery, float64(parser.NextHexIntReq())*3.3*2.0/4096.0)
			p.Set(protocol.KeyPower, parser.NextHexIntOr(0))
		case "MT90G":
			p.Set(protocol.KeyBattery, float64(parser.NextHexIntReq())*3.0*2.0/4096.0)
			p.Set(protocol.KeyPower, parser.NextHexIntOr(0))
		case "T1", "T3", "MVT100", "MVT600", "MVT800", "TC68", "TC68S":
			p.Set(protocol.KeyBattery, float64(parser.NextHexIntReq())*3.3*2.0/4096.0)
			p.Set(protocol.KeyPower, float64(parser.NextHexIntOr(0))*3.3*16.0/4096.0)
		default:
			p.Set(protocol.KeyBattery, float64(parser.NextHexIntReq())/100.0)
			p.Set(protocol.KeyPower, float64(parser.NextHexIntOr(0))/100.0)
		}
	}

	if eventData := parser.Next(); eventData != "" {
		switch event {
		case 37:
			p.Set(protocol.KeyDriverUniqueID, eventData)
		default:
			p.Set("eventData", eventData)
		}
	}

	proto := parser.NextIntOr(0)

	if parser.HasNext() {
		fuel := parser.Next() // x{4}
		hi, err1 := groupb.ParseIntRadix(fuel[:2], 16)
		lo, err2 := groupb.ParseIntRadix(fuel[2:], 16)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("%w: fuel %q", errFrame, fuel)
		}
		p.Set(protocol.KeyFuel, float64(hi)+float64(lo)/100.0)
	}

	if parser.HasNext() {
		for _, temp := range groupb.Split(parser.Next(), "|") {
			if len(temp) < 4 {
				return nil, fmt.Errorf("%w: temperature %q", errFrame, temp)
			}
			index, err := groupb.ParseIntRadix(temp[:2], 16)
			if err != nil {
				return nil, fmt.Errorf("%w: temperature %q", errFrame, temp)
			}
			key := fmt.Sprintf("%s%d", protocol.PrefixTemp, index)
			if proto >= 3 {
				v, err := groupb.ParseIntRadix(temp[2:], 16)
				if err != nil {
					return nil, fmt.Errorf("%w: temperature %q", errFrame, temp)
				}
				p.Set(key, float64(int16(v))/100.0)
			} else {
				b, err := groupb.ParseIntRadix(temp[2:4], 16)
				if err != nil || b < -128 || b > 127 { // Byte.parseByte range
					return nil, fmt.Errorf("%w: temperature %q", errFrame, temp)
				}
				value := float64(b)
				frac, err := groupb.ParseIntRadix(temp[4:], 16)
				if err != nil {
					return nil, fmt.Errorf("%w: temperature %q", errFrame, temp)
				}
				if value < 0 {
					value += -0.01 * float64(frac)
				} else {
					value += 0.01 * float64(frac)
				}
				p.Set(key, value)
			}
		}
	}

	if parser.HasNextN(2) {
		parser.NextInt() // count
		if err := decodeDataFields(&p, groupb.Split(parser.Next(), ",")); err != nil {
			return nil, err
		}
	}

	if err := parser.Err(); err != nil {
		return nil, err
	}
	d.res.Positions = append(d.res.Positions, p)
	return d.res, nil
}

func decodeDataFields(p *protocol.Position, values []string) error {
	if len(values) > 1 && values[1] != "" {
		p.Set("tempData", values[1])
	}
	if len(values) > 5 && values[5] != "" {
		data := groupb.Split(values[5], "|")
		if len(data) < 2 || len(data[0]) < 2 {
			return fmt.Errorf("%w: taximeter data", errFrame)
		}
		p.Set("taximeterOn", data[0][1] == '0')
		groupb.SetString(p, "taximeterStart", data[1])
		if len(data) > 2 {
			if len(data) < 7 {
				return fmt.Errorf("%w: taximeter data", errFrame)
			}
			distance, err1 := groupb.ParseInt(data[3])
			fare, err2 := groupb.ParseInt(data[4])
			if err1 != nil || err2 != nil {
				return fmt.Errorf("%w: taximeter numbers", errFrame)
			}
			groupb.SetString(p, "taximeterEnd", data[2])
			p.Set("taximeterDistance", distance)
			p.Set("taximeterFare", fare)
			groupb.SetString(p, "taximeterTrip", data[5])
			groupb.SetString(p, "taximeterWait", data[6])
		}
	}
	return nil
}

// ---------------------------------------------------------------- binary reports

// gpsEpoch2000 is 2000-01-01T00:00:00Z (upstream 946684800).
const gpsEpoch2000 = 946684800

func (d *decoder) decodeBinaryC() (*protocol.Result, error) {
	buf := d.buf
	flag, err := str(buf, 2, 1)
	if err != nil {
		return nil, err
	}
	index := indexOf(buf, 0, ',')
	imei, err := str(buf, index+1, 15)
	if err != nil {
		return nil, err
	}
	d.res.Identify = imei
	r := binary.NewReader(buf)
	r.Skip(index + 1 + 15 + 1 + 3 + 1 + 2 + 2 + 4)
	if err := r.Err(); err != nil {
		return nil, err
	}
	for r.Remaining() >= 0x34 {
		p := newPosition()
		p.Set(protocol.KeyEvent, int(r.U8()))
		p.Latitude = float64(r.I32LE()) / 1000000.0
		p.Longitude = float64(r.I32LE()) / 1000000.0
		setTime(&p, time.Unix(gpsEpoch2000+int64(r.U32LE()), 0).UTC())
		p.Valid = r.U8() == 1
		p.Set(protocol.KeySatellites, int(r.U8()))
		rssi := int(r.U8())
		p.Speed = protocol.MpsFromKph(float64(r.U16LE()))
		p.Course = float64(r.U16LE())
		p.Set(protocol.KeyHDOP, float64(r.U16LE())/10.0)
		p.Altitude = float64(r.U16LE())
		p.Set(protocol.KeyOdometer, int64(r.U32LE()))
		p.Set("runtime", int64(r.U32LE()))
		mcc, mnc, lac, cid := int(r.U16LE()), int(r.U16LE()), int64(r.U16LE()), int64(r.U16LE())
		p.Network = &protocol.Network{CellTowers: []protocol.CellTower{{MCC: mcc, MNC: mnc, LAC: lac, CellID: cid, Signal: rssi}}}
		p.Set(protocol.KeyStatus, int(r.U16LE()))
		p.Set(protocol.PrefixADC+"1", int(r.U16LE()))
		p.Set(protocol.KeyBattery, float64(r.U16LE())/100.0)
		p.Set(protocol.KeyPower, int(r.U16LE()))
		r.U32LE() // geo-fence
		d.res.Positions = append(d.res.Positions, p)
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	n := len(d.res.Positions)
	command := "@@" + flag + strconv.Itoa(27+n/10) + "," + imei + ",CCC," + strconv.Itoa(n) + "*"
	d.respond(command + asciiSum(command) + "\r\n")
	return d.res, nil
}

func (d *decoder) decodeBinaryE() (*protocol.Result, error) {
	buf := d.buf
	r := binary.NewReader(buf)
	r.Seek(indexOf(buf, 0, ',') + 1)
	imei := binary.ASCII(r.Read(15))
	r.Skip(1 + 3 + 1)
	if err := r.Err(); err != nil {
		return nil, err
	}
	d.res.Identify = imei

	r.U32LE() // remaining cache
	count := int(r.U16LE())
	for i := 0; i < count && r.Err() == nil; i++ {
		p := newPosition()
		network := &protocol.Network{}
		dataLength := int(r.U16LE())
		dataEnd := r.Offset() + dataLength
		r.U16LE() // index

		id := func() int {
			if r.GetU8(r.Offset()) == 0xFE {
				return int(r.U16())
			}
			return int(r.U8())
		}

		paramCount := int(r.U8())
		for j := 0; j < paramCount && r.Err() == nil; j++ {
			switch id() {
			case 0x01:
				p.Set(protocol.KeyEvent, int(r.U8()))
			case 0x05:
				p.Valid = r.U8() > 0
			case 0x06:
				p.Set(protocol.KeySatellites, int(r.U8()))
			case 0x07:
				p.Set(protocol.KeyRSSI, int(r.U8()))
			case 0x14:
				p.Set(protocol.KeyOutput, int(r.U8()))
			case 0x15:
				p.Set(protocol.KeyInput, int(r.U8()))
			case 0x47:
				if lockState := int(r.U8()); lockState > 0 {
					p.Set(protocol.KeyLock, lockState == 2)
				}
			case 0x97:
				p.Set(protocol.KeyThrottle, int(r.U8()))
			case 0x9D:
				p.Set(protocol.KeyFuel, int(r.U8()))
			case 0xFE69:
				p.Set(protocol.KeyBatteryLevel, int(r.U8()))
			default:
				r.U8()
			}
		}

		paramCount = int(r.U8())
		for j := 0; j < paramCount && r.Err() == nil; j++ {
			switch id() {
			case 0x08:
				p.Speed = protocol.MpsFromKph(float64(r.U16LE()))
			case 0x09:
				p.Course = float64(r.U16LE())
			case 0x0A:
				p.Set(protocol.KeyHDOP, int(r.U16LE()))
			case 0x0B:
				p.Altitude = float64(r.I16LE())
			case 0x16:
				p.Set(protocol.PrefixADC+"1", float64(r.U16LE())/100.0)
			case 0x17:
				p.Set(protocol.PrefixADC+"2", float64(r.U16LE())/100.0)
			case 0x19:
				p.Set(protocol.KeyBattery, float64(r.U16LE())/100.0)
			case 0x1A:
				p.Set(protocol.KeyPower, float64(r.U16LE())/100.0)
			case 0x29:
				p.Set(protocol.KeyFuel, float64(r.U16LE())/100.0)
			case 0x40:
				p.Set(protocol.KeyEvent, int(r.U16LE()))
			case 0x91, 0x92:
				p.Set(protocol.KeyOBDSpeed, int(r.U16LE()))
			case 0x98:
				p.Set(protocol.KeyFuelUsed, int(r.U16LE()))
			case 0x99:
				p.Set(protocol.KeyRPM, int(r.U16LE()))
			case 0x9C:
				p.Set(protocol.KeyCoolantTemp, int(r.U16LE()))
			case 0x9F:
				p.Set(protocol.PrefixTemp+"1", int(r.U16LE()))
			case 0xC9:
				p.Set(protocol.KeyFuelConsumption, int(r.U16LE()))
			default:
				r.U16LE()
			}
		}

		paramCount = int(r.U8())
		for j := 0; j < paramCount && r.Err() == nil; j++ {
			switch id() {
			case 0x02:
				p.Latitude = float64(r.I32LE()) / 1000000.0
			case 0x03:
				p.Longitude = float64(r.I32LE()) / 1000000.0
			case 0x04:
				setTime(&p, time.Unix(gpsEpoch2000+int64(r.U32LE()), 0).UTC())
			case 0x0C:
				p.Set(protocol.KeyOdometer, int64(r.U32LE()))
			case 0x0D:
				p.Set("runtime", int64(r.U32LE()))
			case 0x25:
				p.Set(protocol.KeyDriverUniqueID, strconv.FormatUint(uint64(r.U32LE()), 10))
			case 0x9B:
				p.Set(protocol.KeyOBDOdometer, int64(r.U32LE()))
			case 0xA0:
				p.Set(protocol.KeyFuelUsed, float64(r.U32LE())/1000.0)
			case 0xA2:
				p.Set(protocol.KeyFuelConsumption, float64(r.U32LE())/100.0)
			case 0xFEF4:
				p.Set(protocol.KeyHours, int64(r.U32LE())*60000)
			default:
				r.U32LE()
			}
		}

		paramCount = int(r.U8())
		for j := 0; j < paramCount && r.Err() == nil; j++ {
			pid := id()
			length := int(r.U8())
			switch pid {
			case 0x1D, 0x1E, 0x1F, 0x20, 0x21, 0x22, 0x23, 0x24, 0x25:
				mac := r.Read(6)
				signal := int(r.I16LE())
				if mac != nil {
					parts := make([]string, len(mac))
					for k, b := range mac {
						parts[k] = fmt.Sprintf("%02x", b)
					}
					network.WifiPoints = append(network.WifiPoints, protocol.WifiAccessPoint{MAC: strings.Join(parts, ":"), Signal: signal})
				}
			case 0x0E, 0x0F, 0x10, 0x12, 0x13:
				mcc, mnc, lac := int(r.U16LE()), int(r.U16LE()), int64(r.U16LE())
				cid := int64(r.U32LE())
				signal := int(r.I16LE())
				network.CellTowers = append(network.CellTowers, protocol.CellTower{MCC: mcc, MNC: mnc, LAC: lac, CellID: cid, Signal: signal})
			case 0x2A, 0x2B, 0x2C, 0x2D, 0x2E, 0x2F, 0x30, 0x31:
				r.U8() // label
				p.Set(fmt.Sprintf("%s%d", protocol.PrefixTemp, pid-0x2A), float64(r.I16LE())/100.0)
			case 0x4B:
				r.Skip(length) // network information
			case 0xFE31:
				alarmProtocol := int(r.U8())
				p.Set("alarmType", int(r.U8()))
				if alarmProtocol == 0x02 && length > 3 {
					file := binary.ASCII(r.Read(length - 2))
					if r.Err() == nil {
						if len(file) < 8 {
							return nil, fmt.Errorf("%w: image name %q", errFrame, file)
						}
						p.Set(protocol.KeyImage, imageFolder(file[:8])+"/"+file)
					}
				} else {
					r.Skip(length - 2)
				}
			case 0xFE73:
				r.U8() // version
				nameLength := int(r.U8())
				p.Set("tagName", binary.ASCII(r.Read(nameLength)))
				r.Skip(6) // mac
				p.Set("tagBattery", int(r.U8()))
				p.Set("tagTemp", float64(r.I16LE())/256.0)
				p.Set("tagHumidity", float64(r.I16LE())/256.0)
				r.U16LE() // high temperature threshold
				r.U16LE() // low temperature threshold
				r.U16LE() // high humidity threshold
				r.U16LE() // low humidity threshold
			case 0xFEA8:
				for k := 1; k <= 3; k++ {
					if r.U8() > 0 {
						key := protocol.KeyBatteryLevel
						if k != 1 {
							key = fmt.Sprintf("battery%dLevel", k)
						}
						p.Set(key, int(r.U8()))
					} else {
						r.U8()
					}
				}
				r.U8() // battery alert
			default:
				r.Skip(length)
			}
		}

		r.Seek(dataEnd)
		if len(network.CellTowers) > 0 || len(network.WifiPoints) > 0 {
			p.Network = network
		}
		if r.Err() == nil {
			d.res.Positions = append(d.res.Positions, p)
		}
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	return d.res, nil
}

// imageFolder is replaceAll("(\\d{4})(\\d{2})(\\d{2})", "$1-$2-$3") on
// the first 8 characters of the file name.
func imageFolder(s string) string {
	if allDigits(s) {
		return s[:4] + "-" + s[4:6] + "-" + s[6:8]
	}
	return s
}
