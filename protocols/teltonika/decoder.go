package teltonika

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/internal/protocol/checksum"
)

// Decoder ported from upstream org.traccar.protocol.TeltonikaProtocolDecoder
// (Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562,
// Apache-2.0). The connectionless (UDP) variant is selected by
// Session.Transport == protocol.UDP.

// Codec identifiers (TeltonikaProtocolDecoder.CODEC_*).
const (
	CodecGH3000 = 0x07
	Codec8      = 0x08
	Codec8Ext   = 0x8E
	Codec12     = 0x0C
	Codec13     = 0x0D
	Codec16     = 0x10
)

const (
	imagePacketMax = 2048 // IMAGE_PACKET_MAX
	// gh3000Epoch is 2007-01-01T00:00:00Z.
	gh3000Epoch = 1167609600

	valuePhoto = "teltonika.photo"
)

// ErrCRC is returned when the AVL packet CRC-16/IBM does not match.
var ErrCRC = fmt.Errorf("%w: teltonika AVL CRC-16", protocol.ErrChecksum)

// photoState tracks an in-progress camera transfer (codec 12, type 0x0D).
type photoState struct {
	id   uint32
	size int
	data []byte
}

func (a *Adapter) decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	if len(frame) == 1 && frame[0] == 0xff {
		return &protocol.Result{AckPolicy: protocol.AckNone}, nil // keep-alive ping
	}
	if s.Transport == protocol.UDP {
		return a.decodeUDP(frame, s)
	}
	return a.decodeTCP(frame, s)
}

func (a *Adapter) decodeTCP(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	r := binary.NewReader(frame)
	if r.GetU16(0) > 0 {
		// identification: length(2) + IMEI
		n := int(r.U16())
		imei := r.ASCII(n)
		if err := r.Err(); err != nil {
			return nil, err
		}
		if imei == "" {
			return nil, fmt.Errorf("%w: empty IMEI", protocol.ErrInvalidFrame)
		}
		// Upstream replies 0x01 when a device session exists and 0x00
		// otherwise; TrackCore's gateway writes 0x01 only after the device
		// is identified and closes the connection for unknown devices.
		return &protocol.Result{Identify: imei, Responses: [][]byte{{0x01}}, AckPolicy: protocol.AckAfterCommit}, nil
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	r.Skip(4) // preamble
	return a.parseData(r, s, 0, "")
}

func (a *Adapter) decodeUDP(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	r := binary.NewReader(frame)
	r.U16() // length
	r.U16() // packet id
	r.U8()  // packet type
	locationPacketID := r.U8()
	imei := r.ASCII(int(r.U16()))
	if err := r.Err(); err != nil {
		return nil, err
	}
	if imei == "" {
		return nil, fmt.Errorf("%w: empty IMEI", protocol.ErrInvalidFrame)
	}
	return a.parseData(r, s, locationPacketID, imei)
}

func (a *Adapter) parseData(r *binary.Reader, s *protocol.Session, locationPacketID uint8, imei string) (*protocol.Result, error) {
	connectionless := s.Transport == protocol.UDP
	if !connectionless {
		dataLength := int(r.U32())
		if r.Err() == nil && a.verifyCRC(s) {
			start := r.Offset()
			if dataLength < 0 || start+dataLength+4 > r.Len() {
				return nil, fmt.Errorf("%w: data length %d exceeds frame", protocol.ErrInvalidFrame, dataLength)
			}
			want := r.GetU32(start + dataLength)
			if got := checksum.CRC16IBM.Sum(r.Bytes()[start : start+dataLength]); got != want {
				return nil, ErrCRC
			}
		}
	}
	codec := int(r.U8())
	count := int(r.U8())
	if err := r.Err(); err != nil {
		return nil, err
	}
	identified := s.UniqueID != "" || imei != ""
	if !identified {
		return nil, protocol.ErrNotIdentified
	}
	uniqueID := s.UniqueID
	if imei != "" {
		uniqueID = imei
	}
	res := &protocol.Result{Identify: imei, AckPolicy: protocol.AckAfterCommit}
	model := s.Model
	for i := 0; i < count; i++ {
		p := protocol.Position{Valid: true}
		switch codec {
		case Codec13:
			r.U8() // type
			length := int(r.I32()) - 4
			t := time.Unix(int64(r.U32()), 0).UTC()
			lastLocation(&p, &t)
			if err := r.Err(); err != nil {
				return nil, err
			}
			if length < 0 {
				return nil, fmt.Errorf("%w: codec 13 length", protocol.ErrInvalidFrame)
			}
			if r.Printable(length) {
				data := javaTrim(r.ASCII(length))
				if strings.HasPrefix(data, "GTSL") {
					parts := javaSplit(data, "|")
					if len(parts) < 5 {
						return nil, fmt.Errorf("%w: GTSL record", protocol.ErrInvalidFrame)
					}
					setString(&p, protocol.KeyDriverUniqueID, parts[4])
				} else {
					setString(&p, protocol.KeyResult, data)
				}
			} else {
				setString(&p, protocol.KeyResult, r.Hex(length))
			}
		case Codec12:
			if err := a.decodeSerial(res, s, uniqueID, &p, r); err != nil {
				return nil, err
			}
		default:
			a.decodeLocation(&p, r, codec, model, s)
		}
		if err := r.Err(); err != nil {
			return nil, err
		}
		if !p.Outdated || len(p.Attributes) > 0 {
			res.Positions = append(res.Positions, p)
		}
	}
	if codec == Codec12 || codec == Codec13 {
		for _, p := range res.Positions {
			if v, ok := p.Attributes[protocol.KeyResult].(string); ok {
				res.CommandResults = append(res.CommandResults, protocol.CommandResult{UniqueID: uniqueID, Result: v, Time: s.Time()})
			}
		}
		if len(res.Responses) == 0 {
			res.AckPolicy = protocol.AckNone
		}
		return res, nil
	}
	if connectionless {
		res.Responses = [][]byte{{0x00, 0x05, 0x00, 0x00, 0x01, locationPacketID, byte(count)}}
	} else {
		res.Responses = [][]byte{{0, 0, 0, byte(count)}}
	}
	return res, nil
}

func (a *Adapter) verifyCRC(s *protocol.Session) bool { return s.BoolOption("verifyCrc", false) }

// lastLocation mirrors BaseProtocolDecoder.getLastLocation: the position is
// outdated (coordinates filled from the last known location downstream).
func lastLocation(p *protocol.Position, deviceTime *time.Time) {
	p.Outdated = true
	if deviceTime != nil {
		p.DeviceTime = *deviceTime
	}
}

func (a *Adapter) decodeSerial(res *protocol.Result, s *protocol.Session, uniqueID string, p *protocol.Position, r *binary.Reader) error {
	lastLocation(p, nil)
	typ := int(r.U8())
	if typ == 0x0D {
		r.I32() // length
		subtype := r.U8()
		switch subtype {
		case 0x01:
			photoID := r.U32()
			size := int(r.I32())
			if err := r.Err(); err != nil {
				return err
			}
			max := a.mediaMax(s)
			if size <= 0 || size > max {
				s.SetValue(valuePhoto, nil)
				return nil // refused: exceeds media bound (upstream: media.bufferSize)
			}
			s.SetValue(valuePhoto, &photoState{id: photoID, size: size})
			res.Responses = append(res.Responses, imageRequest(photoID, 0, min(imagePacketMax, size)))
			res.AckPolicy = protocol.AckImmediate
		case 0x02:
			photoID := r.U32()
			r.I32() // offset
			n := int(r.U16())
			chunk := r.Read(n)
			if err := r.Err(); err != nil {
				return err
			}
			v, _ := s.Value(valuePhoto)
			ph, _ := v.(*photoState)
			if ph == nil {
				return nil // no transfer in progress (upstream: NPE on missing media buffer)
			}
			if len(ph.data)+len(chunk) > ph.size {
				s.SetValue(valuePhoto, nil)
				return fmt.Errorf("%w: photo chunk exceeds announced size", protocol.ErrInvalidFrame)
			}
			ph.data = append(ph.data, chunk...)
			if remaining := ph.size - len(ph.data); remaining > 0 {
				res.Responses = append(res.Responses, imageRequest(photoID, len(ph.data), min(imagePacketMax, remaining)))
				res.AckPolicy = protocol.AckImmediate
			} else {
				name := fmt.Sprintf("%s-%d.jpg", uniqueID, ph.id)
				s.SetValue(valuePhoto, nil)
				p.Set(protocol.KeyImage, name)
				res.Media = append(res.Media, protocol.Media{UniqueID: uniqueID, ContentType: "image/jpeg", Name: name,
					Data: ph.data, Time: s.Time(), PositionIndex: len(res.Positions)})
				res.AckPolicy = protocol.AckAfterCommit
			}
		}
		return r.Err()
	}
	p.Set(protocol.KeyType, typ)
	length := int(r.I32())
	if err := r.Err(); err != nil {
		return err
	}
	if length < 0 || length > r.Remaining() {
		return fmt.Errorf("%w: codec 12 length %d", protocol.ErrInvalidFrame, length)
	}
	if r.Printable(length) {
		data := javaTrim(r.ASCII(length))
		if strings.HasPrefix(data, "UUUUww") && strings.HasSuffix(data, "SSS") && len(data) >= 10 {
			values := javaSplit(data[6:len(data)-4], ";")
			if len(values) < 12 {
				return fmt.Errorf("%w: axle record", protocol.ErrInvalidFrame)
			}
			nums := make([]float64, 12)
			for i := range nums {
				f, err := javaParseDouble(values[i])
				if err != nil {
					return fmt.Errorf("%w: axle value", protocol.ErrInvalidFrame)
				}
				nums[i] = f
			}
			for i := 0; i < 8; i++ {
				p.Set(fmt.Sprintf("axle%d", i+1), nums[i])
			}
			p.Set("loadTruck", nums[8])
			p.Set("loadTrailer", nums[9])
			p.Set("totalTruck", nums[10])
			p.Set("totalTrailer", nums[11])
		} else {
			setString(p, protocol.KeyResult, data)
		}
	} else {
		setString(p, protocol.KeyResult, r.Hex(length))
	}
	return r.Err()
}

func (a *Adapter) mediaMax(s *protocol.Session) int {
	if v, err := strconv.Atoi(s.Option("mediaMaxBytes", "")); err == nil && v > 0 {
		return v
	}
	return DefaultMediaMax
}

// imageRequest builds the codec 12 camera request (sendImageRequest).
func imageRequest(id uint32, offset, size int) []byte {
	w := binary.NewWriter(64)
	w.U32(0)
	w.U16(0)
	w.U16(19) // length
	w.U8(Codec12)
	w.U8(1)    // nod
	w.U8(0x0D) // camera
	w.U32(11)  // payload length
	w.U8(2)    // command
	w.U32(id)
	w.U32(uint32(offset))
	w.U16(uint16(size))
	w.U8(1) // nod
	w.U16(0)
	b := w.Bytes()
	w.U16(checksum.CRC16IBM.Sum16(b[8 : len(b)-2]))
	return w.Bytes()
}

func readExt(r *binary.Reader, codec int, codecs ...int) int {
	for _, c := range codecs {
		if codec == c {
			return int(r.U16())
		}
	}
	return int(r.U8())
}

func readValue(r *binary.Reader, length int) int64 {
	switch length {
	case 1:
		return int64(r.U8())
	case 2:
		return int64(r.U16())
	case 4:
		return int64(r.U32())
	default:
		return r.I64()
	}
}

func decodeGh3000Parameter(p *protocol.Position, id int, r *binary.Reader, length int) {
	switch id {
	case 1:
		p.Set(protocol.KeyBatteryLevel, readValue(r, length))
	case 2:
		p.Set("usbConnected", readValue(r, length) == 1)
	case 5:
		p.Set("uptime", readValue(r, length))
	case 20:
		p.Set(protocol.KeyHDOP, float64(readValue(r, length))/10.0)
	case 21:
		p.Set(protocol.KeyVDOP, float64(readValue(r, length))/10.0)
	case 22:
		p.Set(protocol.KeyPDOP, float64(readValue(r, length))/10.0)
	case 67:
		p.Set(protocol.KeyBattery, float64(readValue(r, length))/1000.0)
	case 221:
		p.Set("button", readValue(r, length))
	case 222:
		if readValue(r, length) == 1 {
			p.AddAlarm(protocol.AlarmSOS)
		}
	case 240:
		p.Set(protocol.KeyMotion, readValue(r, length) == 1)
	case 244:
		p.Set(protocol.KeyRoaming, readValue(r, length) == 1)
	default:
		p.Set(protocol.PrefixIO+strconv.Itoa(id), readValue(r, length))
	}
}

func decodeParameter(p *protocol.Position, id int, r *binary.Reader, length, codec int, model string) {
	if codec == CodecGH3000 {
		decodeGh3000Parameter(p, id, r, length)
		return
	}
	index := r.Offset()
	for _, h := range parameters[id] {
		if h.pred(model) {
			h.fn(p, r)
			if r.Err() == nil {
				r.Seek(index + length)
			}
			return
		}
	}
	p.Set(protocol.PrefixIO+strconv.Itoa(id), readValue(r, length))
}

func cellFrom(mcc, mnc int, lac int64, cid int64) protocol.CellTower {
	return protocol.CellTower{MCC: mcc, MNC: mnc, LAC: lac, CellID: cid}
}

// setOperator mirrors CellTower.setOperator: MCC = first three digits.
func setOperator(c *protocol.CellTower, operator int64) {
	s := strconv.FormatInt(operator, 10)
	if len(s) < 4 {
		return
	}
	mcc, err1 := strconv.Atoi(s[:3])
	mnc, err2 := strconv.Atoi(s[3:])
	if err1 == nil && err2 == nil {
		c.MCC, c.MNC = mcc, mnc
	}
}

func optInt(s *protocol.Session, key string) int {
	v, _ := strconv.Atoi(s.Option(key, "0"))
	return v
}

func removeInt(p *protocol.Position, key string) (int64, bool) {
	v, ok := p.Attributes[key]
	if !ok {
		return 0, false
	}
	delete(p.Attributes, key)
	switch x := v.(type) {
	case int:
		return int64(x), true
	case int64:
		return x, true
	case float64:
		return int64(x), true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case string:
		n, err := strconv.ParseInt(x, 10, 64)
		return n, err == nil
	}
	return 0, false
}

func getInt(p *protocol.Position, key string) int64 {
	switch x := p.Attributes[key].(type) {
	case int:
		return int64(x)
	case int64:
		return int64(int32(x)) // ExtendedModel.getInteger -> Number.intValue()
	}
	return 0
}

func decodeCell(p *protocol.Position, n *protocol.Network, mcc int, mncKey, lacKey, cidKey, rssiKey string) {
	if !p.Has(mncKey) || !p.Has(lacKey) || !p.Has(cidKey) {
		return
	}
	mnc, _ := removeInt(p, mncKey)
	lac, _ := removeInt(p, lacKey)
	cid, _ := removeInt(p, cidKey)
	c := cellFrom(mcc, int(int32(mnc)), int64(int32(lac)), cid)
	if rssi, ok := removeInt(p, rssiKey); ok {
		c.Signal = int(int32(rssi))
	}
	n.CellTowers = append(n.CellTowers, c)
}

func decodeNetwork(p *protocol.Position, model string, s *protocol.Session) {
	mcc := optInt(s, "mcc")
	if model == "TAT100" {
		n := &protocol.Network{}
		decodeCell(p, n, mcc, "io1200", "io287", "io288", "io289")
		decodeCell(p, n, mcc, "io1201", "io290", "io291", "io292")
		decodeCell(p, n, mcc, "io1202", "io293", "io294", "io295")
		decodeCell(p, n, mcc, "io1203", "io296", "io297", "io298")
		if len(n.CellTowers) > 0 {
			p.Network = n
		}
		return
	}
	cid2g, has2g := removeInt(p, "cid2g")
	cid4g, has4g := removeInt(p, "cid4g")
	lac, hasLac := removeInt(p, "lac")
	if hasLac && (has2g || has4g) {
		cid := cid4g
		if has2g {
			cid = cid2g
		}
		c := cellFrom(mcc, optInt(s, "mnc"), int64(int32(lac)), cid)
		if operator := getInt(p, protocol.KeyOperator); operator >= 1000 {
			setOperator(&c, operator)
		}
		// upstream sets radioType "lte" on a discarded Network instance, so
		// the stored network carries no radio type (kept for parity)
		p.Network = &protocol.Network{CellTowers: []protocol.CellTower{c}}
	}
}

func (a *Adapter) decodeLocation(p *protocol.Position, r *binary.Reader, codec int, model string, s *protocol.Session) {
	globalMask := uint64(0x0f)
	if codec == CodecGH3000 {
		t := int64(r.U32()&0x3fffffff) + gh3000Epoch
		globalMask = uint64(r.U8())
		ts := time.Unix(t, 0).UTC()
		if binary.Check(globalMask, 0) {
			p.FixTime, p.DeviceTime = ts, ts
			locationMask := uint64(r.U8())
			if binary.Check(locationMask, 0) {
				p.Latitude = float64(r.F32())
				p.Longitude = float64(r.F32())
			}
			if binary.Check(locationMask, 1) {
				p.Altitude = float64(r.U16())
			}
			if binary.Check(locationMask, 2) {
				p.Course = float64(r.U8()) * 360.0 / 256
			}
			if binary.Check(locationMask, 3) {
				p.Speed = protocol.MpsFromKph(float64(r.U8()))
			}
			if binary.Check(locationMask, 4) {
				p.Set(protocol.KeySatellites, int(r.U8()))
			}
			if binary.Check(locationMask, 5) {
				c := cellFrom(optInt(s, "mcc"), optInt(s, "mnc"), int64(r.U16()), int64(r.U16()))
				if binary.Check(locationMask, 6) {
					c.Signal = int(r.U8())
				}
				if binary.Check(locationMask, 7) {
					setOperator(&c, int64(r.U32()))
				}
				p.Network = &protocol.Network{CellTowers: []protocol.CellTower{c}}
			} else {
				if binary.Check(locationMask, 6) {
					p.Set(protocol.KeyRSSI, int(r.U8()))
				}
				if binary.Check(locationMask, 7) {
					p.Set(protocol.KeyOperator, int64(r.U32()))
				}
			}
		} else {
			lastLocation(p, &ts)
		}
	} else {
		ts := time.UnixMilli(r.I64()).UTC()
		p.FixTime, p.DeviceTime = ts, ts
		p.Set("priority", int(r.U8()))
		p.Longitude = float64(r.I32()) / 10000000.0
		p.Latitude = float64(r.I32()) / 10000000.0
		p.Altitude = float64(r.I16())
		p.Course = float64(r.U16())
		sats := int(r.U8())
		p.Set(protocol.KeySatellites, sats)
		p.Valid = sats != 0
		p.Speed = protocol.MpsFromKph(float64(r.U16()))
		p.Set(protocol.KeyEvent, readExt(r, codec, Codec8Ext, Codec16))
		if codec == Codec16 {
			r.U8() // generation type
		}
		readExt(r, codec, Codec8Ext) // total IO data records
	}
	for _, g := range [][2]int{{1, 1}, {2, 2}, {3, 4}} {
		size := g[1]
		if binary.Check(globalMask, g[0]) {
			cnt := readExt(r, codec, Codec8Ext)
			for j := 0; j < cnt && r.Err() == nil; j++ {
				decodeParameter(p, readExt(r, codec, Codec8Ext, Codec16), r, size, codec, model)
			}
		}
	}
	if codec == Codec8 || codec == Codec8Ext || codec == Codec16 {
		cnt := readExt(r, codec, Codec8Ext)
		for j := 0; j < cnt && r.Err() == nil; j++ {
			decodeParameter(p, readExt(r, codec, Codec8Ext, Codec16), r, 8, codec, model)
		}
	}
	if a.extended(s) {
		cnt := readExt(r, codec, Codec8Ext)
		for j := 0; j < cnt && r.Err() == nil; j++ {
			id := readExt(r, codec, Codec8Ext, Codec16)
			setString(p, protocol.PrefixIO+strconv.Itoa(id), r.Hex(16))
		}
	}
	if codec == Codec8Ext {
		cnt := int(r.U16())
		for j := 0; j < cnt && r.Err() == nil; j++ {
			id := int(r.U16())
			length := int(r.U16())
			switch id {
			case 256, 325:
				setString(p, protocol.KeyVIN, r.ASCII(length))
			case 281:
				setString(p, protocol.KeyDTCs, strings.ReplaceAll(r.ASCII(length), ",", " "))
			case 385:
				decodeBeacons385(p, r.Sub(length), r)
			case 548, 10828, 10829, 10831, 11317:
				decodeTags(p, r.Sub(length), r)
			default:
				setString(p, protocol.PrefixIO+strconv.Itoa(id), r.Hex(length))
			}
		}
	}
	decodeNetwork(p, model, s)
	if fmb6XX(model) {
		msb, ok1 := p.Attributes["io195"].(int64)
		lsb, ok2 := p.Attributes["io196"].(int64)
		if ok1 && ok2 {
			w := binary.NewWriter(16)
			w.U64(uint64(msb))
			w.U64(uint64(lsb))
			setString(p, protocol.KeyDriverUniqueID, javaString(w.Bytes()))
		}
	}
}

func (a *Adapter) extended(s *protocol.Session) bool { return s.BoolOption("extended", false) }

func propagate(parent, sub *binary.Reader) {
	if err := sub.Err(); err != nil {
		parent.SetErr(err)
	}
}

func decodeBeacons385(p *protocol.Position, d, parent *binary.Reader) {
	defer propagate(parent, d)
	d.U8() // data part
	for index := 1; d.Remaining() > 0 && d.Err() == nil; index++ {
		flags := uint64(d.U8())
		k := "beacon" + strconv.Itoa(index)
		if binary.From(flags, 4) > 0 {
			setString(p, k+"Uuid", d.Hex(16))
			p.Set(k+"Major", int(d.U16()))
			p.Set(k+"Minor", int(d.U16()))
		} else {
			setString(p, k+"Namespace", d.Hex(10))
			setString(p, k+"Instance", d.Hex(6))
		}
		p.Set(k+"Rssi", int(d.I8()))
		if binary.Check(flags, 1) {
			p.Set(k+"Battery", float64(d.U16())/100.0)
		}
		if binary.Check(flags, 2) {
			p.Set(k+"Temp", int(d.U16()))
		}
	}
}

func decodeTags(p *protocol.Position, d, parent *binary.Reader) {
	defer propagate(parent, d)
	d.U8() // header
	for i := 1; d.Remaining() > 0 && d.Err() == nil; i++ {
		beacon := d.Sub(int(d.U8()))
		k := "tag" + strconv.Itoa(i)
		for beacon.Remaining() > 0 && beacon.Err() == nil {
			pid := beacon.U8()
			plen := int(beacon.U8())
			switch pid {
			case 0:
				p.Set(k+"Rssi", int(beacon.I8()))
			case 1:
				setString(p, k+"Id", beacon.Hex(plen))
			case 2:
				bd := beacon.Sub(plen)
				flag := uint64(bd.U8())
				if binary.Check(flag, 6) {
					p.Set(k+"LowBattery", true)
				}
				if binary.Check(flag, 7) {
					p.Set(k+"Voltage", int(bd.U8())*10+2000)
				}
				propagate(beacon, bd)
			case 5:
				setString(p, k+"Name", javaString(beacon.Read(plen)))
			case 6:
				p.Set(k+"Temp", int(beacon.I16()))
			case 7:
				p.Set(k+"Humidity", int(beacon.U8()))
			case 8:
				p.Set(k+"Magnet", beacon.U8() > 0)
			case 9:
				p.Set(k+"Motion", beacon.U8() > 0)
			case 10:
				p.Set(k+"MotionCount", int(beacon.U16()))
			case 11:
				p.Set(k+"Pitch", int(beacon.I8()))
			case 12:
				p.Set(k+"AngleRoll", int(beacon.I16()))
			case 13:
				p.Set(k+"LowBattery", int(beacon.U8()))
			case 14:
				p.Set(k+"Battery", int(beacon.U16()))
			case 15:
				setString(p, k+"Mac", beacon.Hex(6))
			default:
				beacon.Skip(plen)
			}
		}
		propagate(d, beacon)
	}
}

// javaString decodes UTF-8 replacing malformed bytes with U+FFFD like
// new String(bytes, UTF_8).
func javaString(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError && n <= 1 {
			sb.WriteRune(utf8.RuneError)
			b = b[1:]
			continue
		}
		sb.WriteRune(r)
		b = b[n:]
	}
	return sb.String()
}

// javaTrim mirrors String.trim (removes leading/trailing chars <= ' ').
func javaTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r <= ' ' })
}

// javaSplit mirrors String.split(literal) incl. removal of trailing empty strings.
func javaSplit(s, sep string) []string {
	parts := strings.Split(s, sep)
	for len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// javaParseDouble accepts the decimal forms of Double.parseDouble.
func javaParseDouble(s string) (float64, error) {
	t := javaTrim(s)
	if t == "" {
		return 0, errors.New("empty number")
	}
	switch t {
	case "NaN", "+NaN", "-NaN":
		return math.NaN(), nil
	case "Infinity", "+Infinity":
		return math.Inf(1), nil
	case "-Infinity":
		return math.Inf(-1), nil
	}
	if c := t[len(t)-1]; c == 'd' || c == 'D' || c == 'f' || c == 'F' {
		t = t[:len(t)-1]
	}
	for _, c := range t {
		if !(c >= '0' && c <= '9') && c != '.' && c != 'e' && c != 'E' && c != '+' && c != '-' {
			return 0, errors.New("invalid number")
		}
	}
	return strconv.ParseFloat(t, 64)
}
