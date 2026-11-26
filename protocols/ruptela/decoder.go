// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.RuptelaProtocolDecoder@45ae7321
// (modifications: ACK after commit; optional CRC verification; bounded file
// transfer returned as Result.Media; command replies also returned as
// command results; truncated packets reported as protocol.ErrInvalidFrame;
// speed converted to m/s).

package ruptela

import (
	gobinary "encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/internal/protocol/checksum"
)

// Message types (RuptelaProtocolDecoder.MSG_*).
const (
	msgRecords             = 1
	msgDeviceConfiguration = 2
	msgDeviceVersion       = 3
	msgFirmwareUpdate      = 4
	msgSetConnection       = 5
	msgSetOdometer         = 6
	msgSMSViaGPRSResponse  = 7
	msgSMSViaGPRS          = 8
	msgDTCs                = 9
	msgIdentification      = 15
	msgHeartbeat           = 16
	msgSetIO               = 17
	msgFiles               = 37
	msgExtendedRecords     = 68
)

const valueFile = "ruptela.file"

var (
	ackRecords = []byte{0x00, 0x02, 0x64, 0x01, 0x13, 0xbc}
	ackDTCs    = []byte{0x00, 0x02, 0x6d, 0x01, 0xc4, 0xa4}
)

// Decode implements protocol.Adapter (RuptelaProtocolDecoder.decode).
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	if s.BoolOption("verifyCrc", false) {
		if len(frame) < 4 {
			return nil, protocol.ErrInvalidFrame
		}
		want := gobinary.BigEndian.Uint16(frame[len(frame)-2:])
		if checksum.CRC16Kermit.Sum16(frame[2:len(frame)-2]) != want {
			return nil, protocol.ErrChecksum
		}
	}
	r := binary.NewReader(frame)
	r.U16() // data length
	imei := fmt.Sprintf("%015d", r.I64())
	typ := int(r.U8())
	if err := r.Err(); err != nil {
		return nil, err
	}
	var (
		res *protocol.Result
		err error
	)
	switch typ {
	case msgRecords, msgExtendedRecords:
		res, err = decodeRecords(r, typ)
	case msgDTCs:
		res, err = decodeDTCs(r)
	case msgFiles:
		res, err = a.decodeFiles(r, s, imei, typ)
	case msgIdentification, msgHeartbeat:
		res = &protocol.Result{Responses: [][]byte{encodeContent(typ, []byte{1})}}
	default:
		res, err = decodeCommandResponse(r, typ)
		if res != nil {
			for _, p := range res.Positions {
				if v, ok := p.Attributes[protocol.KeyResult].(string); ok {
					res.CommandResults = append(res.CommandResults, protocol.CommandResult{UniqueID: imei, Result: v, Time: s.Time()})
				}
			}
		}
	}
	if err != nil {
		return nil, err
	}
	res.Identify = imei
	res.AckPolicy = protocol.AckAfterCommit
	return res, nil
}

// lastLocation mirrors BaseProtocolDecoder.getLastLocation(position, null).
func lastLocation(p *protocol.Position) { p.Outdated = true }

func setTime(p *protocol.Position, t time.Time) {
	p.FixTime = t
	p.DeviceTime = t
}

func decodeCommandResponse(r *binary.Reader, typ int) (*protocol.Result, error) {
	p := protocol.Position{}
	lastLocation(&p)
	p.Set(protocol.KeyType, typ)
	switch typ {
	case msgDeviceConfiguration, msgDeviceVersion, msgFirmwareUpdate, msgSMSViaGPRSResponse:
		n := r.Remaining() - 2
		if n < 0 {
			return nil, fmt.Errorf("%w: ruptela truncated response", protocol.ErrInvalidFrame)
		}
		p.Set(protocol.KeyResult, javaTrim(binary.ASCII(r.Rest()[:n])))
	case msgSetIO:
		v := r.U8()
		if err := r.Err(); err != nil {
			return nil, err
		}
		p.Set(protocol.KeyResult, strconv.Itoa(int(v)))
	default:
		return &protocol.Result{}, nil
	}
	return &protocol.Result{Positions: []protocol.Position{p}}, nil
}

// readValue is RuptelaProtocolDecoder.readValue.
func readValue(r *binary.Reader, length int, signed bool) int64 {
	switch length {
	case 1:
		if signed {
			return int64(r.I8())
		}
		return int64(r.U8())
	case 2:
		if signed {
			return int64(r.I16())
		}
		return int64(r.U16())
	case 4:
		if signed {
			return int64(r.I32())
		}
		return int64(r.U32())
	default:
		return r.I64()
	}
}

func decodeParameter(p *protocol.Position, id int, r *binary.Reader, length int) {
	u := func() int64 { return readValue(r, length, false) }
	switch id {
	case 2, 3, 4, 5:
		p.Set(protocol.PrefixIn+strconv.Itoa(id-1), u())
	case 13, 173:
		p.Set(protocol.KeyMotion, u() > 0)
	case 20:
		p.Set(protocol.PrefixADC+"3", u())
	case 21:
		p.Set(protocol.PrefixADC+"4", u())
	case 22:
		p.Set(protocol.PrefixADC+"1", u())
	case 23:
		p.Set(protocol.PrefixADC+"2", u())
	case 29:
		p.Set(protocol.KeyPower, float64(u())/1000.0)
	case 30:
		p.Set(protocol.KeyBattery, float64(u())/1000.0)
	case 32:
		p.Set(protocol.KeyDeviceTemp, readValue(r, length, true))
	case 34:
		p.Set(protocol.KeyDriverUniqueID, r.Hex(length))
	case 39:
		p.Set(protocol.KeyEngineLoad, u())
	case 65:
		p.Set(protocol.KeyOdometer, u())
	case 74:
		p.Set(protocol.PrefixTemp+"3", float64(readValue(r, length, true))/10.0)
	case 78, 79, 80:
		p.Set(protocol.PrefixTemp+strconv.Itoa(id-78), float64(readValue(r, length, true))/10.0)
	case 88:
		if u() > 0 {
			p.AddAlarm(protocol.AlarmJamming)
		}
	case 94:
		p.Set(protocol.KeyRPM, float64(u())*0.25)
	case 95:
		p.Set(protocol.KeyOBDSpeed, u())
	case 98:
		p.Set(protocol.KeyFuel, float64(u()*100)/255.0)
	case 100:
		p.Set(protocol.KeyFuelConsumption, float64(u())/20.0)
	case 134:
		if u() > 0 {
			p.AddAlarm(protocol.AlarmBraking)
		}
	case 136:
		if u() > 0 {
			p.AddAlarm(protocol.AlarmAcceleration)
		}
	case 150:
		p.Set(protocol.KeyOperator, u())
	case 163:
		p.Set(protocol.KeyOdometer, u()*5)
	case 164:
		p.Set(protocol.KeyOdometerTrip, u()*5)
	case 165:
		p.Set(protocol.KeyOBDSpeed, float64(u())/256.0)
	case 166, 197:
		p.Set(protocol.KeyRPM, float64(u())*0.125)
	case 170:
		p.Set(protocol.KeyCharge, u() > 0)
	case 205:
		p.Set(protocol.KeyFuel, u())
	case 207:
		p.Set(protocol.KeyFuelLevel, float64(u())*0.4)
	case 208:
		p.Set(protocol.KeyFuelUsed, float64(u())*0.5)
	case 251, 409:
		p.Set(protocol.KeyIgnition, u() > 0)
	case 410:
		if u() > 0 {
			p.AddAlarm(protocol.AlarmTow)
		}
	case 411:
		if u() > 0 {
			p.AddAlarm(protocol.AlarmAccident)
		}
	case 415:
		if u() == 0 {
			p.AddAlarm(protocol.AlarmGPSAntennaCut)
		}
	case 645:
		p.Set(protocol.KeyOBDOdometer, u()*1000)
	case 758:
		if u() == 1 {
			p.AddAlarm(protocol.AlarmTampering)
		}
	default:
		p.Set(protocol.PrefixIO+strconv.Itoa(id), u())
	}
}

// removeLong mirrors ExtendedModel.removeLong for the io values this
// decoder stores (always int64).
func removeLong(p *protocol.Position, key string) (int64, bool) {
	v, ok := p.Attributes[key]
	if !ok {
		return 0, false
	}
	delete(p.Attributes, key)
	switch x := v.(type) {
	case int64:
		return x, true
	case float64:
		return int64(x), true
	case bool:
		return 0, false
	}
	return 0, false
}

func decodeDriver(p *protocol.Position, part1, part2 string) {
	d1, ok1 := removeLong(p, part1)
	d2, ok2 := removeLong(p, part2)
	if ok1 && ok2 {
		var b [16]byte
		gobinary.BigEndian.PutUint64(b[:8], uint64(d1))
		gobinary.BigEndian.PutUint64(b[8:], uint64(d2))
		p.Set(protocol.KeyDriverUniqueID, binary.ASCII(b[:]))
	}
}

func decodeRecords(r *binary.Reader, typ int) (*protocol.Result, error) {
	extended := typ == msgExtendedRecords
	r.U8() // records left
	count := int(r.U8())
	positions := make([]protocol.Position, 0, min(count, 64))
	for i := 0; i < count && r.Err() == nil; i++ {
		p := protocol.Position{}
		setTime(&p, time.Unix(int64(r.U32()), 0).UTC())
		r.U8() // timestamp extension
		if extended {
			ext := int(r.U8())
			merge, current := ext>>4, ext&0x0f
			if current > 0 && current <= merge {
				if len(positions) == 0 {
					lastLocation(&p)
				} else {
					p = positions[len(positions)-1]
					positions = positions[:len(positions)-1]
				}
			}
		}
		r.U8() // priority (reserved)
		lon := r.I32()
		lat := r.I32()
		if lon > -2147483648 && lat > -2147483648 {
			p.Valid = true
			p.Longitude = float64(lon) / 10000000.0
			p.Latitude = float64(lat) / 10000000.0
			p.Altitude = float64(r.U16()) / 10.0
			p.Course = float64(r.U16()) / 100.0
			p.Set(protocol.KeySatellites, int(r.U8()))
			p.Speed = protocol.MpsFromKph(float64(r.U16()))
			p.Set(protocol.KeyHDOP, float64(r.U8())/10.0)
		} else {
			r.Skip(8)
			lastLocation(&p)
		}
		if extended {
			p.Set(protocol.KeyEvent, int(r.U16()))
		} else {
			p.Set(protocol.KeyEvent, int(r.U8()))
		}
		for _, length := range []int{1, 2, 4, 8} {
			n := int(r.U8())
			for j := 0; j < n && r.Err() == nil; j++ {
				var id int
				if extended {
					id = int(r.U16())
				} else {
					id = int(r.U8())
				}
				decodeParameter(&p, id, r, length)
			}
		}
		decodeDriver(&p, protocol.PrefixIO+"126", protocol.PrefixIO+"127") // can driver
		decodeDriver(&p, protocol.PrefixIO+"155", protocol.PrefixIO+"156") // tco driver
		t1, ok1 := removeLong(&p, protocol.PrefixIO+"760")
		t2, ok2 := removeLong(&p, protocol.PrefixIO+"761")
		if ok1 && ok2 {
			p.Set("tagId", strconv.FormatUint(uint64(t1), 16)+strconv.FormatUint(uint64(t2), 16))
		}
		positions = append(positions, p)
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	return &protocol.Result{Positions: positions, Responses: [][]byte{append([]byte(nil), ackRecords...)}}, nil
}

func decodeDTCs(r *binary.Reader) (*protocol.Result, error) {
	count := int(r.U8())
	positions := make([]protocol.Position, 0, min(count, 64))
	for i := 0; i < count && r.Err() == nil; i++ {
		p := protocol.Position{}
		r.U8() // reserved
		setTime(&p, time.Unix(int64(r.U32()), 0).UTC())
		p.Valid = true
		p.Longitude = float64(r.I32()) / 10000000.0
		p.Latitude = float64(r.I32()) / 10000000.0
		if r.U8() == 2 {
			p.Set(protocol.KeyArchive, true)
		}
		p.Set(protocol.KeyDTCs, r.ASCII(5))
		positions = append(positions, p)
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	return &protocol.Result{Positions: positions, Responses: [][]byte{append([]byte(nil), ackDTCs...)}}, nil
}

type fileState struct {
	data     []byte
	overflow bool
}

func (a *Adapter) mediaMax(s *protocol.Session) int {
	if v, err := strconv.Atoi(s.Option("mediaMaxBytes", "")); err == nil && v > 0 {
		return v
	}
	return DefaultMediaMax
}

func (a *Adapter) decodeFiles(r *binary.Reader, s *protocol.Session, imei string, typ int) (*protocol.Result, error) {
	subtype := r.U8()
	source := r.U8()
	if err := r.Err(); err != nil {
		return nil, err
	}
	res := &protocol.Result{}
	if subtype != 2 {
		return res, nil
	}
	filename := r.Read(8)
	total := int(r.U16())
	current := int(r.U16())
	n := r.Remaining() - 2
	if err := r.Err(); err != nil {
		return nil, err
	}
	if n < 0 {
		return nil, fmt.Errorf("%w: ruptela truncated file part", protocol.ErrInvalidFrame)
	}
	chunk := r.Read(n)
	v, _ := s.Value(valueFile)
	st, _ := v.(*fileState)
	if st == nil {
		st = &fileState{}
		s.SetValue(valueFile, st)
	}
	if !st.overflow {
		if len(st.data)+len(chunk) > a.mediaMax(s) {
			st.data, st.overflow = nil, true // refused: exceeds media bound
		} else {
			st.data = append(st.data, chunk...)
		}
	}
	if current < total-1 {
		content := make([]byte, 0, 12)
		content = append(content, subtype, source)
		content = append(content, filename...)
		content = append(content, byte((current+1)>>8), byte(current+1))
		res.Responses = [][]byte{encodeContent(typ, content)}
		return res, nil
	}
	s.SetValue(valueFile, nil)
	if st.overflow {
		return res, nil
	}
	p := protocol.Position{}
	lastLocation(&p)
	name := fmt.Sprintf("%s-%d.jpg", imei, s.Time().UnixMilli())
	p.Set(protocol.KeyImage, name)
	res.Positions = []protocol.Position{p}
	res.Media = []protocol.Media{{UniqueID: imei, ContentType: "image/jpeg", Name: name, Data: st.data, Time: s.Time(), PositionIndex: 0}}
	return res, nil
}

// javaTrim mirrors String.trim (strip chars <= ' ').
func javaTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r <= ' ' })
}
