// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.GalileoProtocolDecoder@45ae7321
// (modifications: ACK after commit; bounded photo reassembly returned as
// Result.Media; unknown tags and truncated packets are reported as
// protocol.ErrInvalidFrame instead of exceptions; speed converted to m/s).

package galileo

import (
	"fmt"
	"strconv"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
)

// Packet headers.
const (
	headerMain       = 0x01
	headerMainAck    = 0x02
	headerPhoto      = 0x07
	headerCompressed = 0x08
)

const valuePhoto = "galileo.photo"

// tagLength is GalileoProtocolDecoder.TAG_LENGTH_MAP (fixed-size tags that
// are skipped when not decoded explicitly).
var tagLength = func() [256]int8 {
	var m [256]int8
	add := func(length int8, tags ...int) {
		for _, t := range tags {
			m[t] = length
		}
	}
	add(1,
		0x01, 0x02, 0x35, 0x43, 0xc4, 0xc5, 0xc6, 0xc7,
		0xc8, 0xc9, 0xca, 0xcb, 0xcc, 0xcd, 0xce, 0xcf,
		0xd0, 0xd1, 0xd2, 0xd5, 0x88, 0x89, 0x8a, 0x8b, 0x8c,
		0xa0, 0xaf, 0xa1, 0xa2, 0xa3, 0xa4, 0xa5, 0xa6,
		0xa7, 0xa8, 0xa9, 0xaa, 0xab, 0xac, 0xad, 0xae)
	add(2,
		0x04, 0x10, 0x34, 0x40, 0x41, 0x42, 0x45, 0x46,
		0x54, 0x55, 0x56, 0x57, 0x58, 0x59, 0x60, 0x61,
		0x62, 0x70, 0x71, 0x72, 0x73, 0x74, 0x75, 0x76,
		0x77, 0xb0, 0xb1, 0xb2, 0xb3, 0xb4, 0xb5, 0xb6,
		0xb7, 0xb8, 0xb9, 0xd6, 0xd7, 0xd8, 0xd9, 0xda)
	add(3,
		0x63, 0x64, 0x6f, 0x5d, 0x65, 0x66, 0x67, 0x68,
		0x69, 0x6a, 0x6b, 0x6c, 0x6d, 0x6e, 0xfa,
		0x80, 0x81, 0x82, 0x83, 0x84, 0x85, 0x86, 0x87)
	add(4,
		0x20, 0x33, 0x44, 0x90, 0xc0, 0xc2, 0xc3, 0xd3,
		0xd4, 0xdb, 0xdc, 0xdd, 0xde, 0xdf, 0xf0, 0xf9,
		0x5a, 0x47, 0xf1, 0xf2, 0xf3, 0xf4, 0xf5, 0xf6,
		0xf7, 0xf8, 0xe2, 0xe9)
	m[0x5b] = 7 // variable length upstream; fixed skip of 7
	m[0x5c] = 68
	m[0xfd] = 8
	return m
}()

// errUnknownTag mirrors the upstream IllegalArgumentException("Unknown tag").
func errUnknownTag(tag int) error {
	return fmt.Errorf("%w: galileo unknown tag 0x%02x", protocol.ErrInvalidFrame, tag)
}

// Decode implements protocol.Adapter (GalileoProtocolDecoder.decode).
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	r := binary.NewReader(frame)
	header := r.U8()
	if r.Err() != nil {
		return nil, r.Err()
	}
	switch header {
	case headerMain:
		if isIridium(frame) {
			return a.decodeIridium(r, s)
		}
		return a.decodePositions(r, s)
	case headerPhoto:
		return a.decodePhoto(r, s)
	case headerCompressed:
		return a.decodeCompressed(r, s)
	}
	return &protocol.Result{AckPolicy: protocol.AckNone}, nil
}

func newPosition() protocol.Position { return protocol.Position{} }

func setTime(p *protocol.Position, t time.Time) {
	p.FixTime = t
	p.DeviceTime = t
}

// lastLocation mirrors BaseProtocolDecoder.getLastLocation(position, null).
func lastLocation(p *protocol.Position) { p.Outdated = true }

func (a *Adapter) decodeTag(p *protocol.Position, r *binary.Reader, tag int) error {
	switch {
	case tag >= 0x50 && tag <= 0x57:
		p.Set(protocol.PrefixADC+strconv.Itoa(tag-0x50), int(r.U16LE()))
	case tag >= 0x60 && tag <= 0x62:
		p.Set("fuel"+strconv.Itoa(tag-0x60), int(r.U16LE()))
	case tag >= 0xa0 && tag <= 0xaf:
		p.Set("can8BitR"+strconv.Itoa(tag-0xa0+15), int(r.U8()))
	case tag >= 0xb0 && tag <= 0xb9:
		p.Set("can16BitR"+strconv.Itoa(tag-0xb0+5), int(r.U16LE()))
	case tag >= 0xc4 && tag <= 0xd2:
		p.Set("can8BitR"+strconv.Itoa(tag-0xc4), int(r.U8()))
	case tag >= 0xd6 && tag <= 0xda:
		p.Set("can16BitR"+strconv.Itoa(tag-0xd6), int(r.U16LE()))
	case tag >= 0xdb && tag <= 0xdf:
		p.Set("can32BitR"+strconv.Itoa(tag-0xdb), int64(r.U32LE()))
	case tag >= 0xe2 && tag <= 0xe9:
		p.Set("userData"+strconv.Itoa(tag-0xe2), int64(r.U32LE()))
	case tag >= 0xf0 && tag <= 0xf9:
		p.Set("can32BitR"+strconv.Itoa(tag-0xf0+5), int64(r.U32LE()))
	default:
		return decodeTagOther(p, r, tag)
	}
	return nil
}

func decodeTagOther(p *protocol.Position, r *binary.Reader, tag int) error {
	switch tag {
	case 0x01:
		p.Set(protocol.KeyVersionHw, int(r.U8()))
	case 0x02:
		p.Set(protocol.KeyVersionFw, int(r.U8()))
	case 0x04:
		p.Set("deviceId", int(r.U16LE()))
	case 0x10:
		p.Set(protocol.KeyIndex, int(r.U16LE()))
	case 0x20:
		setTime(p, time.Unix(int64(r.U32LE()), 0).UTC())
	case 0x33:
		p.Speed = protocol.MpsFromKph(float64(r.U16LE()) / 10.0)
		p.Course = float64(r.U16LE()) / 10.0
	case 0x34:
		p.Altitude = float64(r.I16LE())
	case 0x35:
		p.Set(protocol.KeyHDOP, float64(r.U8())/10.0)
	case 0x40:
		p.Set(protocol.KeyStatus, int(r.U16LE()))
	case 0x41:
		p.Set(protocol.KeyPower, float64(r.U16LE())/1000.0)
	case 0x42:
		p.Set(protocol.KeyBattery, float64(r.U16LE())/1000.0)
	case 0x43:
		p.Set(protocol.KeyDeviceTemp, int(r.I8()))
	case 0x44:
		p.Set(protocol.KeyAcceleration, int64(r.U32LE()))
	case 0x45:
		p.Set(protocol.KeyOutput, int(r.U16LE()))
	case 0x46:
		p.Set(protocol.KeyInput, int(r.U16LE()))
	case 0x48:
		p.Set("statusExtended", int(r.U16LE()))
	case 0x58:
		p.Set("rs2320", int(r.U16LE()))
	case 0x59:
		p.Set("rs2321", int(r.U16LE()))
	case 0x90:
		p.Set(protocol.KeyDriverUniqueID, strconv.FormatUint(uint64(r.U32LE()), 10))
	case 0xc0:
		p.Set("fuelTotal", float64(r.U32LE())*0.5)
	case 0xc1:
		p.Set(protocol.KeyFuel, float64(r.U8())*0.4)
		p.Set(protocol.PrefixTemp+"1", int(r.U8())-40)
		p.Set(protocol.KeyRPM, float64(r.U16LE())*0.125)
	case 0xc2:
		p.Set("canB0", int64(r.U32LE()))
	case 0xc3:
		p.Set("canB1", int64(r.U32LE()))
	case 0xd4:
		p.Set(protocol.KeyOdometer, int64(r.U32LE()))
	case 0xe0:
		p.Set(protocol.KeyIndex, int64(r.U32LE()))
	case 0xe1:
		n := int(r.U8())
		p.Set(protocol.KeyResult, r.ASCII(n))
	case 0xea:
		n := int(r.U8())
		p.Set("userDataArray", r.Hex(n))
	case 0xfe:
		r.Skip(int(r.U16LE()))
	default:
		n := tagLength[tag&0xff]
		if n == 0 {
			return errUnknownTag(tag)
		}
		r.Skip(int(n))
	}
	return nil
}

// decodeMinimalDataSet decodes the 10-byte compressed minimal data set.
func decodeMinimalDataSet(p *protocol.Position, r *binary.Reader, now time.Time) {
	bits := newBitReader(r.Read(10))
	bits.read(1)
	yearStart := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
	setTime(p, yearStart.Add(time.Duration(bits.read(25))*time.Second))
	p.Valid = bits.read(1) == 0
	p.Longitude = 360*float64(bits.read(22))/4194304.0 - 180
	p.Latitude = 180*float64(bits.read(21))/2097152.0 - 90
	if bits.read(1) > 0 {
		p.AddAlarm(protocol.AlarmGeneral)
	}
}

func (a *Adapter) compressed(s *protocol.Session) bool {
	if v := s.Option("compressed", ""); v != "" {
		return s.BoolOption("compressed", false)
	}
	return s.BoolOption("extended", false)
}

func (a *Adapter) decodeIridium(r *binary.Reader, s *protocol.Session) (*protocol.Result, error) {
	r.U16()   // length
	r.Skip(3) // identification header
	r.U32()   // index
	imei := r.ASCII(15)
	if err := r.Err(); err != nil {
		return nil, err
	}
	p := newPosition()
	r.U8()    // session status
	r.Skip(4) // reserved
	setTime(&p, time.Unix(int64(r.U32()), 0).UTC())
	r.Skip(3) // coordinates header
	flags := r.U8()
	lat := float64(r.U8()) + float64(r.U16())/60000.0
	lon := float64(r.U8()) + float64(r.U16())/60000.0
	if flags&0x02 != 0 {
		lat = -lat
	}
	if flags&0x01 != 0 {
		lon = -lon
	}
	p.Latitude, p.Longitude = lat, lon
	r.U32() // accuracy
	r.U8()  // data tag header
	data := r.Sub(int(r.U16()))
	if err := r.Err(); err != nil {
		return nil, err
	}
	if a.compressed(s) {
		decodeMinimalDataSet(&p, data, s.Time())
		count := int(data.U8())
		tags := data.Read(count)
		for _, tag := range tags {
			if err := a.decodeTag(&p, data, int(tag)); err != nil {
				return nil, err
			}
		}
	} else {
		for data.Remaining() > 0 && data.Err() == nil {
			tag := int(data.U8())
			if tag == 0x30 {
				p.Valid = data.U8()&0xf0 == 0
				p.Latitude = float64(data.I32LE()) / 1000000.0
				p.Longitude = float64(data.I32LE()) / 1000000.0
			} else if err := a.decodeTag(&p, data, tag); err != nil {
				return nil, err
			}
		}
	}
	if err := data.Err(); err != nil {
		return nil, err
	}
	// upstream sends no response for Iridium packets
	return &protocol.Result{Identify: imei, Positions: []protocol.Position{p}, AckPolicy: protocol.AckNone}, nil
}

func (a *Adapter) decodePositions(r *binary.Reader, s *protocol.Session) (*protocol.Result, error) {
	end := int(r.U16LE()&0x7fff) + r.Offset()
	var positions []protocol.Position
	var tags [256]bool
	hasLocation := false
	imei := ""
	p := newPosition()
	for r.Offset() < end && r.Err() == nil {
		tag := int(r.U8())
		if tags[tag] {
			if hasLocation && !p.FixTime.IsZero() {
				positions = append(positions, p)
			}
			tags = [256]bool{}
			hasLocation = false
			p = newPosition() // new position starts
		}
		tags[tag] = true
		switch tag {
		case 0x03:
			imei = r.ASCII(15)
		case 0x30:
			hasLocation = true
			p.Valid = r.U8()&0xf0 == 0
			p.Latitude = float64(r.I32LE()) / 1000000.0
			p.Longitude = float64(r.I32LE()) / 1000000.0
		default:
			if err := a.decodeTag(&p, r, tag); err != nil {
				return nil, err
			}
		}
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	if imei == "" && s.UniqueID == "" {
		return nil, protocol.ErrNotIdentified
	}
	if hasLocation && !p.FixTime.IsZero() {
		positions = append(positions, p)
	} else if p.Has(protocol.KeyResult) {
		lastLocation(&p)
		positions = append(positions, p)
	}
	crc := r.U16LE()
	if err := r.Err(); err != nil {
		return nil, err
	}
	res := &protocol.Result{
		Identify:  imei,
		Positions: positions,
		Responses: [][]byte{response(headerMainAck, crc)},
		AckPolicy: protocol.AckAfterCommit,
	}
	uid := imei
	if uid == "" {
		uid = s.UniqueID
	}
	for _, p := range positions {
		if v, ok := p.Attributes[protocol.KeyResult].(string); ok {
			// tag 0xE1 command replies (upstream: KEY_RESULT -> command result event)
			res.CommandResults = append(res.CommandResults, protocol.CommandResult{UniqueID: uid, Result: v, Time: s.Time()})
		}
	}
	return res, nil
}

type photoState struct {
	data     []byte
	overflow bool
}

func (a *Adapter) mediaMax(s *protocol.Session) int {
	if v, err := strconv.Atoi(s.Option("mediaMaxBytes", "")); err == nil && v > 0 {
		return v
	}
	return DefaultMediaMax
}

func (a *Adapter) decodePhoto(r *binary.Reader, s *protocol.Session) (*protocol.Result, error) {
	length := int(r.U16LE())
	r.U8() // part number
	if err := r.Err(); err != nil {
		return nil, err
	}
	res := &protocol.Result{AckPolicy: protocol.AckAfterCommit}
	v, _ := s.Value(valuePhoto)
	ph, _ := v.(*photoState)
	if length > 1 {
		chunk := r.Read(length - 1)
		if err := r.Err(); err != nil {
			return nil, err
		}
		if ph == nil {
			ph = &photoState{}
			s.SetValue(valuePhoto, ph)
		}
		if !ph.overflow {
			if len(ph.data)+len(chunk) > a.mediaMax(s) {
				ph.data, ph.overflow = nil, true // refused: exceeds media bound
			} else {
				ph.data = append(ph.data, chunk...)
			}
		}
	} else {
		if s.UniqueID == "" {
			return nil, protocol.ErrNotIdentified // upstream: NPE without device session
		}
		s.SetValue(valuePhoto, nil)
		if ph != nil && !ph.overflow && len(ph.data) > 0 {
			p := newPosition()
			lastLocation(&p)
			p.DeviceTime = s.Time()
			name := fmt.Sprintf("%s-%d.jpg", s.UniqueID, s.Time().UnixMilli())
			p.Set(protocol.KeyImage, name)
			res.Media = append(res.Media, protocol.Media{UniqueID: s.UniqueID, ContentType: "image/jpeg", Name: name,
				Data: ph.data, Time: s.Time(), PositionIndex: 0})
			res.Positions = append(res.Positions, p)
		}
	}
	crc := r.U16LE()
	if err := r.Err(); err != nil {
		return nil, err
	}
	res.Responses = [][]byte{response(headerPhoto, crc)}
	return res, nil
}

func (a *Adapter) decodeCompressed(r *binary.Reader, s *protocol.Session) (*protocol.Result, error) {
	r.U16LE() // length
	if err := r.Err(); err != nil {
		return nil, err
	}
	if s.UniqueID == "" {
		return nil, protocol.ErrNotIdentified
	}
	var positions []protocol.Position
	for r.Remaining() > 2 && r.Err() == nil {
		p := newPosition()
		decodeMinimalDataSet(&p, r, s.Time())
		count := int(r.U8())
		tags := r.Read(count)
		for _, tag := range tags {
			if err := a.decodeTag(&p, r, int(tag)); err != nil {
				return nil, err
			}
		}
		positions = append(positions, p)
	}
	crc := r.U16LE()
	if err := r.Err(); err != nil {
		return nil, err
	}
	return &protocol.Result{
		Positions: positions,
		Responses: [][]byte{response(headerMainAck, crc)},
		AckPolicy: protocol.AckAfterCommit,
	}, nil
}

// response is GalileoProtocolDecoder.sendResponse: header + LE checksum.
func response(header byte, crc uint16) []byte {
	return []byte{header, byte(crc), byte(crc >> 8)}
}

// bitReader is upstream helper.BitBuffer.readUnsigned (MSB first).
type bitReader struct {
	buf   []byte
	pos   int
	cur   int
	count int
}

func newBitReader(b []byte) *bitReader { return &bitReader{buf: b} }

func (b *bitReader) read(length int) int {
	result := 0
	for length > 0 {
		if b.count == 0 {
			if b.pos >= len(b.buf) {
				return result << length // truncated input: zero-fill (reader error already recorded)
			}
			b.cur = int(b.buf[b.pos])
			b.pos++
			b.count = 8
		}
		if b.count >= length {
			result <<= length
			result |= b.cur >> (b.count - length)
			b.cur &= (1 << (b.count - length)) - 1
			b.count -= length
			length = 0
		} else {
			result <<= b.count
			result |= b.cur
			length -= b.count
			b.cur = 0
			b.count = 0
		}
	}
	return result
}
