package pt502

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Pt502ProtocolDecoder@45ae7321.
// Modifications: the frame decoder payload extraction runs first (see
// payload); responses are returned in Result.Responses; the photo buffer is
// bounded by option mediaBufferSize; Java exceptions drop the frame.

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

const maxChunkSize = 960

var pattern = groupc.NewBuilder().
	Any().Text("$").
	Expression("([^,]+),").        // type
	Number("(d+),").               // id
	Number("(dd)(dd)(dd).(ddd),"). // time (hhmmss.sss)
	Expression("([AV]),").         // validity
	Number("(d+)(dd.dddd),").      // latitude
	Expression("([NS]),").
	Number("(d+)(dd.dddd),"). // longitude
	Expression("([EW]),").
	Number("(d+.d+)?,").        // speed
	Number("(d+.d+)?,").        // course
	Number("(dd)(dd)(dd),,,?"). // date (ddmmyy)
	Expression(".?/").
	Expression("([01]+),").       // input
	Expression("([01]+)/").       // output
	Expression("([^/]+)?/").      // adc
	Number("(d+)").               // odometer
	Expression("/([^/]+)?/").     // rfid
	Number("(xxx)").OptionalN(2). // state
	Any().
	Compile()

func decodeAlarm(value string) string {
	switch value {
	case "IN1":
		return protocol.AlarmSOS
	case "GOF":
		return protocol.AlarmGeofence
	case "TOW":
		return protocol.AlarmTow
	case "HDA":
		return protocol.AlarmAcceleration
	case "HDB":
		return protocol.AlarmBraking
	case "FDA":
		return protocol.AlarmFatigueDriving
	case "SKA":
		return protocol.AlarmVibration
	case "PMA":
		return protocol.AlarmMovement
	case "CPA":
		return protocol.AlarmPowerCut
	}
	return ""
}

// photo emulates the upstream media ByteBuf: initial capacity size, growing
// like Netty's allocator (powers of two from 64) up to the bound.
type photo struct {
	data     []byte
	capacity int
	max      int
}

const keyPhoto = "pt502.photo"

func (p *photo) writable() int { return p.capacity - len(p.data) }

func (p *photo) write(b []byte) error {
	need := len(p.data) + len(b)
	if need > p.max {
		return fmt.Errorf("%w: %d bytes", groupc.ErrMediaOverflow, p.max)
	}
	if need > p.capacity {
		c := 64
		for c < need {
			c <<= 1
		}
		if c > p.max {
			c = p.max
		}
		p.capacity = c
	}
	p.data = append(p.data, b...)
	return nil
}

func getPhoto(s *protocol.Session) *photo {
	if v, ok := s.Value(keyPhoto); ok {
		if p, ok := v.(*photo); ok {
			return p
		}
	}
	return nil
}

type decoder struct {
	s   *protocol.Session
	res *protocol.Result
}

func (d *decoder) requestPhotoFragment(p *photo) {
	size := p.writable()
	if size > maxChunkSize {
		size = maxChunkSize
	}
	d.res.Responses = append(d.res.Responses, []byte("#PHD"+strconv.Itoa(len(p.data))+","+strconv.Itoa(size)+"\r\n"))
	d.res.AckPolicy = protocol.AckImmediate
}

func (d *decoder) decodePosition(sentence string) (*protocol.Position, error) {
	parser := pattern.Matches(sentence)
	if parser == nil {
		return nil, nil
	}
	p := groupc.NewPosition()
	p.AddAlarm(decodeAlarm(parser.Next()))

	id := parser.Next()
	d.res.Identify = id
	d.s.UniqueID = id

	date := groupc.NewDateBuilder(nil)
	h, _ := parser.NextInt()
	m, _ := parser.NextInt()
	sec, _ := parser.NextInt()
	ms, _ := parser.NextInt()
	date.SetTimeMillis(h, m, sec, ms)

	p.Valid = parser.NextNonNull() == "A"
	p.Latitude = parser.NextCoordinateDefault()
	p.Longitude = parser.NextCoordinateDefault()
	groupc.SpeedKnots(p, parser.NextDoubleDef(0))
	p.Course = parser.NextDoubleDef(0)

	day, _ := parser.NextInt()
	month, _ := parser.NextInt()
	year, _ := parser.NextInt()
	date.SetDateReverse(day, month, year)
	groupc.SetTime(p, date.Date())

	if v, ok := parser.NextBinInt(); ok {
		p.Set(protocol.KeyInput, v)
	}
	if v, ok := parser.NextBinInt(); ok {
		p.Set(protocol.KeyOutput, v)
	}

	if parser.HasNext() {
		for i, v := range groupc.Split(parser.Next(), ",") {
			n, err := groupc.ParseJavaInt(v, 16)
			if err != nil {
				return nil, fmt.Errorf("%w: pt502 adc %q", protocol.ErrInvalidFrame, v)
			}
			p.Set(protocol.PrefixADC+strconv.Itoa(i+1), n)
		}
	}

	p.Set(protocol.KeyOdometer, parser.NextIntDef(0))
	parser.SetString(p, protocol.KeyDriverUniqueID)

	if parser.HasNext() {
		value := parser.NextHexIntDef(0)
		p.Set(protocol.KeyBattery, value>>8)
		p.Set(protocol.KeyRSSI, (value>>4)&0xf)
		p.Set(protocol.KeySatellites, value&0xf)
	}
	if err := parser.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}
	return p, nil
}

// Decode decodes one frame.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	d := &decoder{s: s, res: &protocol.Result{AckPolicy: protocol.AckNone}}
	buf := payload(frame)

	typeEnd := bytes.IndexByte(buf, ',')
	if typeEnd < 0 {
		// upstream: ByteBuf.toString with a negative length throws
		return nil, fmt.Errorf("%w: pt502 frame without type", protocol.ErrInvalidFrame)
	}
	typ := string(buf[:typeEnd])

	if strings.HasPrefix(typ, "$PHD") {
		dataIndex := 0
		if i := bytes.IndexByte(buf[typeEnd+1:], ','); i >= 0 {
			dataIndex = typeEnd + 1 + i + 1
		}
		ph := getPhoto(s)
		if ph == nil {
			return d.res, nil
		}
		if err := ph.write(buf[dataIndex:]); err != nil {
			delete(s.Values, keyPhoto)
			return nil, fmt.Errorf("%w: %v", protocol.ErrFrameTooLarge, err)
		}
		if ph.writable() > 0 {
			d.requestPhotoFragment(ph)
			return d.res, nil
		}
		if s.UniqueID == "" {
			return nil, protocol.ErrNotIdentified
		}
		p := groupc.NewPosition()
		groupc.LastLocation(p, nil)
		delete(s.Values, keyPhoto)
		now := s.Time()
		name := fmt.Sprintf("%s-%d.jpg", s.UniqueID, now.Unix())
		d.res.Media = append(d.res.Media, protocol.Media{UniqueID: s.UniqueID, ContentType: "image/jpeg", Name: name,
			Data: ph.data, Time: now, PositionIndex: 0})
		p.Set(protocol.KeyImage, name)
		d.res.Positions = append(d.res.Positions, *p)
		return d.res, nil
	}

	if strings.HasPrefix(typ, "$PHO") {
		head := groupc.Split(typ, "-")[0]
		size, err := groupc.ParseJavaInt(head[4:], 10)
		if err != nil {
			return nil, fmt.Errorf("%w: pt502 photo size: %v", protocol.ErrInvalidFrame, err)
		}
		if size > 0 {
			max := groupc.DefaultMediaBufferSize
			if v, err := strconv.Atoi(s.Option("mediaBufferSize", "")); err == nil && v > 0 {
				max = v
			}
			if size > max {
				return nil, fmt.Errorf("%w: pt502 photo of %d bytes", protocol.ErrFrameTooLarge, size)
			}
			ph := &photo{capacity: size, max: max}
			s.SetValue(keyPhoto, ph)
			d.requestPhotoFragment(ph)
		}
	}
	p, err := d.decodePosition(string(buf))
	if err != nil {
		return nil, err
	}
	if p != nil {
		d.res.Positions = append(d.res.Positions, *p)
	}
	return d.res, nil
}
