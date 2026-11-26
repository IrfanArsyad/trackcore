package gt06

// Port of org.traccar.protocol.Gt06ProtocolDecoder (Traccar v6.17.0, commit
// 45ae7321fe56688ca26f2f5b62e6dbb7a4737562, Apache-2.0, (c) Anton Tananaev).
// Method and branch order follow the upstream source so behaviour can be
// diffed line by line; Java value types are preserved in attributes
// (Integer/Short/Byte -> int, Long -> int64, Double/Float -> float64).

import (
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/internal/protocol/checksum"
)

// Message types (Gt06ProtocolDecoder.MSG_*).
const (
	msgLogin           = 0x01
	msgGPS             = 0x10
	msgGPSLBS6         = 0x11
	msgGPSLBS1         = 0x12
	msgGPSLBS2         = 0x22
	msgGPSLBSDriver    = 0x25 // XT40
	msgGPSLBS3         = 0x37
	msgGPSLBS4         = 0x2D
	msgStatus          = 0x13
	msgSatellite       = 0x14
	msgString          = 0x15
	msgGPSLBSStatus1   = 0x16
	msgWifi            = 0x17
	msgGPSLBSRFID      = 0x17
	msgGPSLBSStatus2   = 0x26
	msgGPSLBSStatus3   = 0x27
	msgLBSMultiple1    = 0x28
	msgLBSMultiple2    = 0x2E
	msgLBSMultiple3    = 0x24
	msgLBSWifi         = 0x2C
	msgLBSExtend       = 0x18
	msgLBSStatus       = 0x19
	msgGPSPhone        = 0x1A
	msgGPSLBSExtend    = 0x1E // JI09
	msgHeartbeat       = 0x23 // GK310
	msgAddressRequest  = 0x2A // GK310
	msgAddressResponse = 0x97 // GK310
	msgGPSLBS5         = 0x31 // AZ735 & SL4X
	msgGPSLBSStatus4   = 0x32 // AZ735 & SL4X
	msgWifi5           = 0x33 // AZ735 & SL4X
	msgLBS3            = 0x34 // SL4X
	msgAZ735GPS        = 0x32 // AZ735 (extended)
	msgAZ735Alarm      = 0x33 // AZ735 (only extended)
	msgX1GPS           = 0x34
	msgX1PhotoInfo     = 0x35
	msgX1PhotoData     = 0x36
	msgLocationRFID    = 0x36 // TRX16i
	msgStatus2         = 0x36 // Jimi IoT 4G
	msgAlarmModule     = 0x39 // Jimi IoT 4G
	msgWifiAlarm       = 0xA9 // Jimi IoT 4G
	msgAttendance      = 0xB0 // Jimi IoT 4G
	msgBluetoothClock  = 0xB2 // Jimi IoT 4G
	msgDeviceStatus    = 0xF1 // Jimi IoT 4G
	msgWifi2           = 0x69
	msgGPSModular      = 0x70
	msgWifi4           = 0xF3
	msgCommand0        = 0x80
	msgCommand1        = 0x81
	msgCommand2        = 0x82
	msgTimeRequest     = 0x8A // GK310
	msgInfo            = 0x94
	msgSerial          = 0x9B
	msgStringInfo      = 0x21
	msgGPSLBS7         = 0xA0 // GK310 & JM-VL03
	msgLBS2            = 0xA1 // GK310
	msgWifi3           = 0xA2 // GK310
	msgGPSLBSStatus5   = 0xA2 // LWxG
	msgFenceSingle     = 0xA3 // GK310
	msgFenceMulti      = 0xA4 // GK310 & JM-LL301
	msgLBSAlarm        = 0xA5 // GK310 & JM-LL301
	msgLBSAddress      = 0xA7 // GK310
	msgOBD             = 0x8C // FM08ABC
	msgDTC             = 0x65 // FM08ABC
	msgPID             = 0x66 // FM08ABC
	msgBMS             = 0x40 // WD-209
	msgMultimedia      = 0x41 // WD-209
	msgAlarm           = 0x95 // JC100
	msgPeripheral      = 0xF2 // VL842
	msgStatus3         = 0xA3 // GL21L
	msgGPSLBS8         = 0x38
	msgIButton         = 0x61
)

var (
	ntModels = map[string]bool{"NT11": true, "NT20": true, "NT26": true, "NT40": true, "NT46": true, "VL100": true, "XT40": true}
	vlModels = map[string]bool{"VL103": true, "LL303": true, "VL512": true, "G18": true}
)

type variant int

const (
	variantStandard variant = iota
	variantVXT01
	variantWanwayS20
	variantSR411Mini
	variantGT06ECard
	variantBenway
	variantS5
	variantSpace10X
	variantOBD6
	variantWetrust
	variantJC400
	variantSL4X
	variantSeeworld
	variantRFID
	variantLW4G
	variantTRX16I
)

// PATTERN_FUEL and PATTERN_LOCATION translated from upstream PatternBuilder.
var (
	patternFuel     = regexp.MustCompile(`(?s)^!AIOIL,\d+,\d+\.\d+,(\d+\.\d+),[^,]+,\d{2}\d\d,(\d+\.\d+),[01],\d+,[0-9a-fA-F]{2}$`)
	patternLocation = regexp.MustCompile(`(?s)^Current position!Lat:([NS])(\d+\.\d+),Lon:([EW])(\d+\.\d+),Course:(\d+\.\d+),Speed:(\d+\.\d+),DateTime:(\d{4})-(\d{2})-(\d{2}) +(\d{2}):(\d{2}):(\d{2})$`)
)

// Session value keys.
const (
	keyTimezone = "gt06.timezone" // *time.Location from the login extension
	keyMedia    = "gt06.media"    // *mediaBuffer
)

// DefaultMediaBufferSize bounds photo reassembly per session.
const DefaultMediaBufferSize = 4 << 20

type mediaBuffer struct {
	data     []byte
	capacity int // initial capacity (Netty writableBytes = capacity - writerIndex)
}

func (m *mediaBuffer) writable() int {
	if w := m.capacity - len(m.data); w > 0 {
		return w
	}
	return 0
}

type decoder struct {
	s        *protocol.Session
	r        *binary.Reader
	frame    []byte
	variant  variant
	extended bool
	length   int
	typ      int
	res      *protocol.Result
	model    string
	modelLW  bool
	modelSW  bool
	modelNT  bool
	modelVL  bool
	loc      *time.Location
}

// Decode implements protocol.Adapter (Gt06ProtocolDecoder.decode).
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	if len(frame) < 5 {
		return nil, fmt.Errorf("%w: gt06 frame too short", protocol.ErrInvalidFrame)
	}
	if s.BoolOption("checksum", false) {
		if err := verifyCRC(frame); err != nil {
			return nil, err
		}
	}
	d := &decoder{s: s, r: binary.NewReader(frame), frame: frame, res: &protocol.Result{AckPolicy: protocol.AckAfterCommit}}
	pos, err := d.decode()
	if err == nil {
		err = d.r.Err()
	}
	if err != nil {
		return nil, err
	}
	if pos != nil {
		d.res.Positions = append(d.res.Positions, *pos)
		if res, ok := pos.Attributes[protocol.KeyResult].(string); ok {
			d.res.CommandResults = append(d.res.CommandResults, protocol.CommandResult{Result: res, Time: s.Time()})
		}
	}
	return d.res, nil
}

func verifyCRC(frame []byte) error {
	if len(frame) < 9 {
		return protocol.ErrChecksum
	}
	start := 2
	body := frame[start : len(frame)-4]
	want := uint16(frame[len(frame)-4])<<8 | uint16(frame[len(frame)-3])
	if checksum.CRC16X25.Sum16(body) != want {
		return fmt.Errorf("%w: gt06 crc16-x25", protocol.ErrChecksum)
	}
	return nil
}

// timezone returns the session decoding zone (DeviceSession.KEY_TIMEZONE).
func (d *decoder) timezone() *time.Location {
	if v, ok := d.s.Value(keyTimezone); ok {
		if loc, ok := v.(*time.Location); ok && loc != nil {
			return loc
		}
	}
	if loc := optionZone(d.s); loc != nil {
		return loc
	}
	return time.UTC
}

// optionZone resolves the decoder.timezone option (upstream getTimeZone).
func optionZone(s *protocol.Session) *time.Location {
	name := s.Option("timezone", "")
	if name == "" {
		return nil
	}
	if loc, err := time.LoadLocation(name); err == nil {
		return loc
	}
	// GMT+HH:MM / +HH:MM forms
	n := strings.TrimPrefix(strings.TrimPrefix(name, "GMT"), "UTC")
	if len(n) >= 2 && (n[0] == '+' || n[0] == '-') {
		parts := strings.SplitN(n[1:], ":", 2)
		h, err := strconv.Atoi(parts[0])
		if err == nil && h <= 18 {
			m := 0
			if len(parts) == 2 {
				m, _ = strconv.Atoi(parts[1])
			}
			off := (h*60 + m) * 60
			if n[0] == '-' {
				off = -off
			}
			return time.FixedZone(name, off)
		}
	}
	return nil
}

func newPosition() *protocol.Position {
	return &protocol.Position{Attributes: map[string]any{}}
}

// getLastLocation mirrors BaseProtocolDecoder.getLastLocation.
func getLastLocation(p *protocol.Position, deviceTime *time.Time) {
	p.Outdated = true
	if deviceTime != nil {
		p.DeviceTime = *deviceTime
	}
}

func setTime(p *protocol.Position, t time.Time) {
	p.FixTime = t
	p.DeviceTime = t
}

// setString mirrors ExtendedModel.set(String, String): empty values are ignored.
func setString(p *protocol.Position, key, v string) {
	if v != "" {
		p.Set(key, v)
	}
}

// dateBuilder mirrors upstream DateBuilder (lenient calendar, 2-digit years).
func dateBuilder(loc *time.Location, year, month, day, hour, minute, second int) time.Time {
	if year < 100 {
		year += 2000
	}
	return time.Date(year, time.Month(month), day, hour, minute, second, 0, loc).UTC()
}

func (d *decoder) decodeDate() time.Time {
	r := d.r
	y, mo, da := int(r.U8()), int(r.U8()), int(r.U8())
	h, mi, se := int(r.U8()), int(r.U8()), int(r.U8())
	return dateBuilder(d.timezone(), y, mo, da, h, mi, se)
}

// DecodeGPS ports the static Gt06ProtocolDecoder.decodeGps used by several
// upstream decoders (GT06 GPS block: date, satellites, lat, lon, speed,
// course/status flags). It returns false when hasLength is set and the GPS
// block length is zero.
func DecodeGPS(p *protocol.Position, r *binary.Reader, hasLength, hasSatellites, hasSpeed, longSpeed, swapFlags bool, loc *time.Location) bool {
	if loc == nil {
		loc = time.UTC
	}
	y, mo, da := int(r.U8()), int(r.U8()), int(r.U8())
	h, mi, se := int(r.U8()), int(r.U8()), int(r.U8())
	setTime(p, dateBuilder(loc, y, mo, da, h, mi, se))

	if hasLength && r.U8() == 0 {
		return false
	}
	if hasSatellites {
		p.Set(protocol.KeySatellites, int(binary.To(uint64(r.U8()), 4)))
	}
	latitude := float64(r.U32()) / 60.0 / 30000.0
	longitude := float64(r.U32()) / 60.0 / 30000.0

	flags := 0
	if swapFlags {
		flags = int(r.U16())
	}
	if hasSpeed {
		var v int
		if longSpeed {
			v = int(r.U16())
		} else {
			v = int(r.U8())
		}
		p.Speed = protocol.MpsFromKnots(protocol.KnotsFromKph(float64(v)))
	}
	if !swapFlags {
		flags = int(r.U16())
	}
	p.Course = float64(binary.To(uint64(flags), 10))
	p.Valid = binary.Check(uint64(flags), 12)
	if !binary.Check(uint64(flags), 10) {
		latitude = -latitude
	}
	if binary.Check(uint64(flags), 11) {
		longitude = -longitude
	}
	p.Latitude = latitude
	p.Longitude = longitude
	if binary.Check(uint64(flags), 14) {
		p.Set(protocol.KeyIgnition, binary.Check(uint64(flags), 15))
	}
	return true
}

func (d *decoder) decodeGps(p *protocol.Position, hasLength bool) bool {
	return DecodeGPS(p, d.r, hasLength, true, true, false, false, d.timezone())
}

func (d *decoder) isSupported(typ int) bool {
	return d.hasGps(typ) || d.hasLbs(typ) || d.hasStatus(typ)
}

func (d *decoder) hasGps(typ int) bool {
	switch typ {
	case msgGPS, msgGPSLBS1, msgGPSLBS2, msgGPSLBSDriver, msgGPSLBS3, msgGPSLBS4, msgGPSLBS5, msgGPSLBS6,
		msgGPSLBSStatus1, msgGPSLBSStatus2, msgGPSLBSStatus3, msgGPSLBSStatus4, msgGPSLBSStatus5,
		msgGPSPhone, msgGPSLBSExtend, msgGPSLBS7, msgGPSLBSRFID, msgFenceMulti, msgAlarmModule:
		return true
	case 0xA3:
		return d.variant != variantSeeworld
	}
	return false
}

func (d *decoder) hasLbs(typ int) bool {
	switch typ {
	case msgLBSStatus, msgGPSLBS1, msgGPSLBS2, msgGPSLBSDriver, msgGPSLBS3, msgGPSLBS4, msgGPSLBS5, msgGPSLBS6,
		msgGPSLBSStatus1, msgGPSLBSStatus2, msgGPSLBSStatus3, msgGPSLBSStatus4, msgGPSLBSStatus5,
		msgGPSLBS7, msgGPSLBSRFID, msgFenceMulti, msgAlarmModule, msgLBSAlarm, msgLBSAddress:
		return true
	case 0xA3:
		return d.variant != variantSeeworld
	}
	return false
}

func (d *decoder) hasStatus(typ int) bool {
	switch typ {
	case msgStatus, msgStatus2, msgLBSStatus, msgGPSLBSStatus1, msgGPSLBSStatus2, msgGPSLBSStatus3,
		msgGPSLBSStatus4, msgGPSLBSStatus5, msgFenceMulti, msgAlarmModule, msgLBSAlarm:
		return true
	case msgGPSLBS2, msgGPSLBSDriver:
		return d.model != "" && ntModels[strings.ToUpper(d.model)]
	case 0xA3:
		return d.variant == variantSeeworld
	}
	return false
}

// response builds a sendResponse frame.
func response(extended bool, typ int, index uint16, content []byte) []byte {
	length := 5 + len(content)
	w := binary.NewWriter(len(content) + 16)
	if extended {
		w.U16(0x7979)
		w.U16(uint16(length))
	} else {
		w.U16(0x7878)
		w.U8(uint8(length))
	}
	w.U8(uint8(typ))
	w.Write(content)
	w.U16(index)
	w.U16(checksum.CRC16X25.Sum16(w.Bytes()[2:]))
	w.U8('\r')
	w.U8('\n')
	return append([]byte(nil), w.Bytes()...)
}

func (d *decoder) respond(extended bool, typ int, index uint16, content []byte) {
	d.res.Responses = append(d.res.Responses, response(extended, typ, index, content))
}

// trailingIndex is buf.getShort(buf.writerIndex() - 6) (serial number).
func (d *decoder) trailingIndex() uint16 { return d.r.GetU16(len(d.frame) - 6) }

func (d *decoder) sendPhotoRequest(m *mediaBuffer, pictureID int32) {
	w := binary.NewWriter(16)
	w.I32(pictureID)
	w.U32(uint32(len(m.data)))
	n := m.writable()
	if n > 1024 {
		n = 1024
	}
	w.U16(uint16(n))
	d.respond(false, msgX1PhotoData, 0, w.Bytes())
}

func (d *decoder) mediaLimit() int {
	if v, err := strconv.Atoi(d.s.Option("mediaBufferSize", "")); err == nil && v > 0 {
		return v
	}
	return DefaultMediaBufferSize
}

func (d *decoder) newMediaBuffer(size int) (*mediaBuffer, error) {
	if size < 0 || size > d.mediaLimit() {
		d.s.SetValue(keyMedia, nil)
		delete(d.s.Values, keyMedia)
		return nil, fmt.Errorf("%w: gt06 media size %d outside 0..%d", protocol.ErrFrameTooLarge, size, d.mediaLimit())
	}
	m := &mediaBuffer{capacity: size}
	d.s.SetValue(keyMedia, m)
	return m, nil
}

func (d *decoder) mediaBuffer() *mediaBuffer {
	if v, ok := d.s.Value(keyMedia); ok {
		if m, ok := v.(*mediaBuffer); ok {
			return m
		}
	}
	return nil
}

// appendMedia is ByteBuf.readBytes(photo, n) bounded by the media limit.
func (d *decoder) appendMedia(m *mediaBuffer, n int) error {
	b := d.r.Read(n)
	if b == nil && n > 0 {
		return d.r.Err()
	}
	if len(m.data)+len(b) > d.mediaLimit() {
		delete(d.s.Values, keyMedia)
		return fmt.Errorf("%w: gt06 media exceeds %d bytes", protocol.ErrFrameTooLarge, d.mediaLimit())
	}
	m.data = append(m.data, b...)
	return nil
}

func (d *decoder) finishMedia(m *mediaBuffer, at time.Time, posIndex int) string {
	name := fmt.Sprintf("%s-%d.jpg", d.s.UniqueID, at.Unix())
	d.res.Media = append(d.res.Media, protocol.Media{UniqueID: d.s.UniqueID, ContentType: "image/jpeg", Name: name,
		Data: m.data, Time: at, PositionIndex: posIndex})
	delete(d.s.Values, keyMedia)
	return name
}

func (d *decoder) decodeLbs(p *protocol.Position, typ int, hasLength bool) bool {
	r := d.r
	length := 0
	if hasLength {
		length = int(r.U8())
		if length == 0 {
			zeroed := true
			for i := r.Offset() + 9; i < r.Offset()+45 && i < r.Len(); i++ {
				if r.GetU8(i) != 0 {
					zeroed = false
					break
				}
			}
			if zeroed {
				n := r.Remaining()
				if n > 45 {
					n = 45
				}
				r.Skip(n)
			}
			return false
		}
	}
	cellType := 0
	if typ == msgGPSLBS8 || typ == msgAlarmModule {
		cellType = int(r.U8())
	}
	mcc := int(r.U16())
	var mnc int
	if binary.Check(uint64(mcc), 15) || typ == msgGPSLBS6 || d.variant == variantSL4X {
		mnc = int(r.U16())
	} else {
		mnc = int(r.U8())
	}
	var lac int32
	if cellType >= 3 || typ == msgLBSAlarm || typ == msgGPSLBS7 || typ == msgGPSLBSStatus5 {
		lac = r.I32()
	} else {
		lac = int32(r.U16())
	}
	var cid int64
	switch {
	case cellType >= 3 || typ == msgLBSAlarm || typ == msgGPSLBS7 || d.variant == variantSL4X || typ == msgGPSLBSStatus5:
		cid = r.I64()
	case typ == msgGPSLBS6 || typ == msgIButton || typ == msgGPSLBSDriver || d.variant == variantSeeworld ||
		(d.variant == variantTRX16I && typ == msgLocationRFID):
		cid = int64(r.U32())
	default:
		cid = int64(r.U24())
	}
	if cellType >= 3 {
		r.U16() // rssi
	} else if typ == msgGPSLBS8 || typ == msgAlarmModule {
		r.U8() // rssi
	}
	p.Network = &protocol.Network{CellTowers: []protocol.CellTower{{MCC: int(binary.To(uint64(mcc), 15)), MNC: mnc, LAC: int64(lac), CellID: cid}}}
	if length > 9 {
		r.Skip(length - 9)
	}
	return true
}

func (d *decoder) decodeStatus(p *protocol.Position) {
	status := int(d.r.U8())
	p.Set(protocol.KeyStatus, status)
	p.Set(protocol.KeyIgnition, binary.Check(uint64(status), 1))
	p.Set(protocol.KeyCharge, binary.Check(uint64(status), 2))
	p.Set(protocol.KeyBlocked, binary.Check(uint64(status), 7))
	switch binary.Between(uint64(status), 3, 6) {
	case 1:
		p.AddAlarm(protocol.AlarmVibration)
	case 2:
		p.AddAlarm(protocol.AlarmPowerCut)
	case 3:
		p.AddAlarm(protocol.AlarmLowBattery)
	case 4:
		p.AddAlarm(protocol.AlarmSOS)
	case 6:
		p.AddAlarm(protocol.AlarmGeofence)
	case 7:
		if d.variant == variantVXT01 {
			p.AddAlarm(protocol.AlarmOverspeed)
		} else {
			p.AddAlarm(protocol.AlarmRemoving)
		}
	}
}

func (d *decoder) decodeAlarm(value int) string {
	switch value {
	case 0x01:
		return protocol.AlarmSOS
	case 0x02:
		return protocol.AlarmPowerCut
	case 0x03:
		return protocol.AlarmVibration
	case 0x04:
		return protocol.AlarmGeofenceEnter
	case 0x05:
		return protocol.AlarmGeofenceExit
	case 0x06:
		return protocol.AlarmOverspeed
	case 0x09:
		if d.variant == variantTRX16I {
			return protocol.AlarmGeofence
		}
		if d.modelVL {
			return protocol.AlarmTow
		}
		return protocol.AlarmVibration
	case 0x0E:
		if d.variant == variantTRX16I {
			return protocol.AlarmLowPower
		}
		return protocol.AlarmLowBattery
	case 0x0F:
		return protocol.AlarmLowBattery
	case 0x11:
		return protocol.AlarmPowerOff
	case 0x0C, 0x13, 0x25, 0x32:
		return protocol.AlarmTampering
	case 0x14:
		return protocol.AlarmDoor
	case 0x18:
		if d.modelLW {
			return protocol.AlarmAccident
		}
		return protocol.AlarmRemoving
	case 0x19:
		if d.modelLW {
			return protocol.AlarmAcceleration
		}
		return protocol.AlarmLowBattery
	case 0x1A, 0x27, 0xF1:
		return protocol.AlarmBraking
	case 0x1B, 0x2A, 0x2B, 0x2E:
		return protocol.AlarmCornering
	case 0x23:
		return protocol.AlarmFallDown
	case 0x26, 0xF0:
		return protocol.AlarmAcceleration
	case 0x28:
		if d.modelSW {
			return protocol.AlarmCornering
		}
		if d.modelVL {
			return protocol.AlarmPowerOff
		}
		return protocol.AlarmBraking
	case 0x29:
		if d.modelSW {
			return protocol.AlarmAccident
		}
		return protocol.AlarmAcceleration
	case 0x2C, 0xF2:
		return protocol.AlarmAccident
	case 0x30:
		if d.modelVL {
			return protocol.AlarmBraking
		}
		return protocol.AlarmJamming
	case 0x33:
		return protocol.AlarmLock
	case 0x34:
		return protocol.AlarmUnlock
	case 0x53:
		return protocol.AlarmFuelLeak
	case 0x5B, 0x5C:
		return protocol.AlarmTemperature
	case 0xC9:
		return protocol.AlarmIdle
	case 0x0107, 0x010B:
		return protocol.AlarmJamming
	}
	return ""
}

func (d *decoder) decodeVariant() {
	r := d.r
	header := int(r.GetU16(0))
	var length, typ int
	if header == 0x7878 {
		length = int(r.GetU8(2))
		typ = int(r.GetU8(3))
	} else {
		length = int(r.GetU16(2))
		typ = int(r.GetU8(4))
	}
	std := header == 0x7878
	switch {
	case std && typ == msgGPSLBS1 && length == 0x24:
		d.variant = variantVXT01
	case std && typ == msgGPSLBSStatus1 && length == 0x24:
		d.variant = variantVXT01
	case std && typ == msgLBSMultiple3 && length == 0x31:
		d.variant = variantWanwayS20
	case std && typ == msgLBSMultiple3 && length == 0x2e:
		d.variant = variantSR411Mini
	case std && typ == msgGPSLBS1 && length >= 0x71:
		d.variant = variantGT06ECard
	case std && typ == msgGPSLBS1 && length == 0x21:
		d.variant = variantBenway
	case std && typ == msgGPSLBS1 && length == 0x2b:
		d.variant = variantS5
	case std && typ == msgLBSStatus && length >= 0x17:
		d.variant = variantSpace10X
	case std && typ == msgStatus && length == 0x13:
		d.variant = variantOBD6
	case std && typ == msgGPSLBS1 && length == 0x29:
		d.variant = variantWetrust
	case std && typ == msgAlarm && r.GetU16(4) == 0xffff:
		d.variant = variantJC400
	case std && typ == msgLBS3 && length == 0x37:
		d.variant = variantSL4X
	case std && typ == msgGPSLBS5 && length == 0x2a:
		d.variant = variantSL4X
	case std && typ == msgGPSLBSStatus4 && length == 0x27:
		d.variant = variantSL4X
	case std && typ == msgGPSLBSStatus4 && length == 0x29:
		d.variant = variantSL4X
	case std && typ == msgGPSLBS2 && length == 0x2f:
		d.variant = variantSeeworld
	case std && typ == msgGPSLBSStatus1 && length == 0x26:
		d.variant = variantSeeworld
	case std && typ == msgStatus3 && length == 0x0c:
		d.variant = variantSeeworld
	case std && typ == msgStatus3 && length == 0x18:
		d.variant = variantSeeworld
	case std && typ == msgGPSLBSRFID && length == 0x28:
		d.variant = variantRFID
	case std && typ == msgGPSLBSStatus5 && length == 0x40:
		d.variant = variantLW4G
	case std && typ == msgLocationRFID && length == 0x35:
		d.variant = variantTRX16I
	case std && typ == msgGPSLBSStatus1 && length == 0x2D:
		d.variant = variantTRX16I
	default:
		d.variant = variantStandard
	}
}

func isAllZero(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c != '0' {
			return false
		}
	}
	return true
}

// decode returns the position to emit (nil = none). Responses are collected in d.res.
func (d *decoder) decode() (*protocol.Position, error) {
	r := d.r
	d.decodeVariant()

	d.extended = r.I16() != 0x7878
	if d.extended {
		d.length = int(r.U16())
	} else {
		d.length = int(r.U8())
	}
	dataLength := d.length - 5
	d.typ = int(r.U8())
	typ, extended, length := d.typ, d.extended, d.length

	p := newPosition()
	if typ != msgLogin {
		if d.s.UniqueID == "" {
			return nil, protocol.ErrNotIdentified
		}
	}
	if typ != msgLogin {
		d.model = strings.ToUpper(d.s.Model)
	}
	model := d.model
	d.modelLW = model != "" && strings.HasPrefix(model, "LW")
	d.modelSW = model == "SEEWORLD"
	d.modelNT = model != "" && ntModels[model]
	d.modelVL = model != "" && vlModels[model]
	modelNT := d.modelNT

	switch {
	case typ == msgLogin:
		imei := hex.EncodeToString(r.Read(8))
		if len(imei) == 16 {
			imei = imei[1:]
		}
		r.U16() // type
		if err := r.Err(); err != nil {
			return nil, err
		}
		loc := optionZone(d.s)
		if loc == nil && dataLength > 10 {
			ext := int(r.U16())
			hours := (ext >> 4) / 100
			minutes := (ext >> 4) % 100
			offset := (hours*60 + minutes) * 60
			if ext&0x8 != 0 {
				offset = -offset
			}
			loc = time.FixedZone("", offset)
		}
		if loc != nil {
			d.s.SetValue(keyTimezone, loc)
		} else {
			delete(d.s.Values, keyTimezone)
		}
		d.res.Identify = imei
		d.respond(false, typ, d.trailingIndex(), nil)
		return nil, nil

	case typ == msgHeartbeat:
		getLastLocation(p, nil)
		status := uint64(r.U8())
		p.Set(protocol.KeyArmed, binary.Check(status, 0))
		p.Set(protocol.KeyIgnition, binary.Check(status, 1))
		p.Set(protocol.KeyCharge, binary.Check(status, 2))
		if r.Remaining() >= 2+6 {
			p.Set(protocol.KeyBattery, float64(r.U16())/100.0)
		}
		if r.Remaining() >= 1+6 {
			p.Set(protocol.KeyRSSI, int(r.U8()))
		}
		d.respond(false, typ, d.trailingIndex(), nil)
		return p, nil

	case typ == msgAddressRequest:
		resp := "NA&&NA&&0##"
		w := binary.NewWriter(64)
		w.U8(uint8(len(resp)))
		w.U32(0)
		w.String(resp)
		d.respond(true, msgAddressResponse, 0, w.Bytes())
		return nil, nil

	case typ == msgTimeRequest:
		now := d.s.Time()
		content := []byte{byte(now.Year() - 2000), byte(now.Month()), byte(now.Day()),
			byte(now.Hour()), byte(now.Minute()), byte(now.Second())}
		d.respond(false, msgTimeRequest, 0, content)
		return nil, nil

	case typ == msgX1GPS && d.variant != variantSL4X:
		r.U32() // data and alarm
		d.decodeGps(p, false)
		r.U16() // terminal info
		p.Set(protocol.KeyOdometer, int64(r.U32()))
		mcc, mnc, lac, cid := int(r.U16()), int(r.U8()), int64(r.U16()), int64(r.U32())
		p.Network = &protocol.Network{CellTowers: []protocol.CellTower{{MCC: mcc, MNC: mnc, LAC: lac, CellID: cid}}}
		if driverID := int64(r.U32()); driverID > 0 {
			p.Set(protocol.KeyDriverUniqueID, strconv.FormatInt(driverID, 10))
		}
		p.Set(protocol.KeyBattery, float64(r.U16())/100.0)
		p.Set(protocol.KeyPower, float64(r.U16())/100.0)
		portInfo := uint64(r.U32())
		p.Set(protocol.KeyInput, int(r.U8()))
		p.Set(protocol.KeyOutput, int(r.U8()))
		for i := 1; i <= int(binary.Between(portInfo, 20, 24)); i++ {
			p.Set(protocol.PrefixADC+strconv.Itoa(i), float64(r.U16())/100.0)
		}
		return p, nil

	case typ == msgX1PhotoInfo:
		r.Skip(6) // time
		r.U8()    // fix status
		r.U32()   // latitude
		r.U32()   // longitude
		r.U8()    // camera id
		r.U8()    // photo source
		r.U8()    // picture format
		size := int(r.I32())
		pictureID := r.I32()
		if err := r.Err(); err != nil {
			return nil, err
		}
		m, err := d.newMediaBuffer(size)
		if err != nil {
			return nil, err
		}
		d.sendPhotoRequest(m, pictureID)
		return nil, nil

	case (typ == msgWifi && d.variant != variantRFID) || typ == msgWifi2 || typ == msgWifi4:
		timeRaw := r.Read(6)
		tr := binary.NewReader(timeRaw)
		y, mo, da := int(tr.BCD(2)), int(tr.BCD(2)), int(tr.BCD(2))
		h, mi, se := int(tr.BCD(2)), int(tr.BCD(2)), int(tr.BCD(2))
		t := dateBuilder(time.UTC, y, mo, da, h, mi, se)
		getLastLocation(p, &t)
		network := &protocol.Network{}
		var wifiCount int
		if typ == msgWifi4 {
			wifiCount = int(r.U8())
		} else {
			wifiCount = int(r.GetU8(2))
		}
		for i := 0; i < wifiCount && r.Err() == nil; i++ {
			if typ == msgWifi4 {
				r.Skip(2)
			}
			mac := fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x", r.U8(), r.U8(), r.U8(), r.U8(), r.U8(), r.U8())
			ap := protocol.WifiAccessPoint{MAC: mac}
			if typ != msgWifi4 {
				ap.Signal = int(r.U8())
			}
			network.WifiPoints = append(network.WifiPoints, ap)
		}
		if typ != msgWifi4 {
			cellCount := int(r.U8())
			mcc := int(r.U16())
			mnc := int(r.U8())
			for i := 0; i < cellCount && r.Err() == nil; i++ {
				lac, cid, sig := int64(r.U16()), int64(r.U16()), int(r.U8())
				network.CellTowers = append(network.CellTowers, protocol.CellTower{MCC: mcc, MNC: mnc, LAC: lac, CellID: cid, Signal: sig})
			}
			if timeRaw != nil {
				resp := []byte{0x78, 0x78, 0x00, byte(typ)}
				resp = append(resp, timeRaw...)
				resp = append(resp, '\r', '\n')
				d.res.Responses = append(d.res.Responses, resp)
			}
		}
		p.Network = network
		return p, nil

	case typ == msgInfo && !extended:
		getLastLocation(p, nil)
		p.Set(protocol.KeyPower, float64(r.I16())/100.0)
		return p, nil

	case typ == msgLBSMultiple3 && d.variant == variantSR411Mini:
		d.decodeGps(p, false)
		d.decodeLbs(p, typ, false)
		p.Set(protocol.KeyIgnition, r.U8() > 0)
		p.Set(protocol.KeyPower, float64(r.U16())/100.0)
		p.Set(protocol.KeyBattery, float64(r.U16())/100.0)
		return p, nil

	case typ == msgLBSMultiple1 || typ == msgLBSMultiple2 || typ == msgLBSMultiple3 ||
		typ == msgLBSExtend || typ == msgLBSWifi || typ == msgLBS2 || typ == msgLBS3 ||
		(typ == msgWifi3 && d.variant != variantLW4G) || (typ == msgWifi5 && !extended) ||
		typ == msgWifiAlarm:
		t := d.decodeDate()
		getLastLocation(p, &t)
		if d.variant == variantWanwayS20 || d.variant == variantSL4X {
			r.U8() // ta
		}
		mcc := int(r.U16())
		var mnc int
		if binary.Check(uint64(mcc), 15) || d.variant == variantSL4X {
			mnc = int(r.U16())
		} else {
			mnc = int(r.U8())
		}
		network := &protocol.Network{}
		cell4g := typ == msgWifiAlarm && r.U8() > 0
		var cellCount int
		switch {
		case d.variant == variantWanwayS20 || typ == msgWifiAlarm:
			cellCount = int(r.U8())
		case typ == msgWifi5:
			cellCount = 6
		default:
			cellCount = 7
		}
		for i := 0; i < cellCount && r.Err() == nil; i++ {
			var lac, cid int32
			switch {
			case typ == msgLBS2 || typ == msgWifi3 || cell4g:
				lac = r.I32()
				cid = int32(r.I64())
			case typ == msgWifi5 || typ == msgLBS3:
				lac = int32(r.U16())
				cid = int32(r.U32())
			default:
				lac = int32(r.U16())
				cid = int32(r.U24())
			}
			rssi := -int(r.U8())
			if lac > 0 {
				network.CellTowers = append(network.CellTowers, protocol.CellTower{MCC: int(binary.To(uint64(mcc), 15)),
					MNC: mnc, LAC: int64(lac), CellID: int64(cid), Signal: rssi})
			}
		}
		if d.variant != variantWanwayS20 && d.variant != variantSL4X {
			r.U8() // ta
		}
		if typ != msgLBSMultiple1 && typ != msgLBSMultiple2 && typ != msgLBSMultiple3 && typ != msgLBS2 && typ != msgLBS3 {
			wifiCount := int(r.U8())
			for i := 0; i < wifiCount && r.Err() == nil; i++ {
				mac := r.Read(6)
				hexs := hex.EncodeToString(mac)
				parts := make([]string, 0, 6)
				for j := 0; j+2 <= len(hexs); j += 2 {
					parts = append(parts, hexs[j:j+2])
				}
				network.WifiPoints = append(network.WifiPoints, protocol.WifiAccessPoint{MAC: strings.Join(parts, ":"), Signal: int(r.U8())})
			}
		}
		p.Network = network
		if typ == msgWifiAlarm {
			alarm := int(r.U8())
			language := int(r.U8())
			p.AddAlarm(d.decodeAlarm((language>>4)<<8 | alarm))
		}

	case typ == msgBluetoothClock:
		t := d.decodeDate()
		getLastLocation(p, &t)
		p.Set(protocol.KeyRSSI, int(r.I8()))
		setString(p, "tagMac", r.Hex(6))
		setString(p, "tagUuid", r.Hex(16))
		p.Set("tagMajor", int(r.U16()))
		p.Set("tagMinor", int(r.U16()))
		p.Set("tagBattery", float64(r.U16())/100.0)
		p.Set("clock", int(binary.Between(uint64(r.U8()), 2, 6)))

	case typ == msgString:
		getLastLocation(p, nil)
		commandLength := int(r.U8())
		if commandLength > 0 {
			r.U32() // server flag (reserved)
			b := r.Read(commandLength - 4)
			if err := r.Err(); err != nil {
				return nil, err
			}
			data := binary.ASCII(b)
			if strings.HasPrefix(data, "<ICCID:") {
				if len(data) < 27 {
					return nil, fmt.Errorf("%w: gt06 short ICCID string", protocol.ErrInvalidFrame)
				}
				setString(p, protocol.KeyICCID, data[7:27])
			} else {
				setString(p, protocol.KeyResult, data)
			}
		}

	case typ == msgBMS:
		r.Skip(8) // serial number
		t := time.Unix(int64(r.U32()), 0).UTC()
		getLastLocation(p, &t)
		p.Set("relativeCapacity", int(r.U8()))
		p.Set("remainingCapacity", int(r.U16()))
		p.Set("absoluteCapacity", int(r.U8()))
		p.Set("fullCapacity", int(r.U16()))
		p.Set("batteryHealth", int(r.U8()))
		p.Set("batteryTemp", float64(r.U16())/10.0-273.1)
		p.Set("current", int(r.U16()))
		p.Set(protocol.KeyBattery, float64(r.U16())/1000.0)
		p.Set("cycleIndex", int(r.U16()))
		for i := 1; i <= 14; i++ {
			p.Set("batteryCell"+strconv.Itoa(i), float64(r.U16())/1000.0)
		}
		p.Set("currentChargeInterval", int(r.U16()))
		p.Set("maxChargeInterval", int(r.U16()))
		setString(p, "barcode", strings.TrimFunc(r.ASCII(16), javaTrim))
		p.Set("batteryVersion", int(r.U16()))
		setString(p, "manufacturer", strings.TrimFunc(r.ASCII(16), javaTrim))
		p.Set("batteryStatus", int64(r.U32()))
		p.Set("controllerStatus", int64(r.U32()))
		p.Set("controllerFault", int64(r.U32()))
		d.respond(false, typ, d.trailingIndex(), nil)
		return p, nil

	case typ == msgStatus && r.Remaining() == 22:
		getLastLocation(p, nil)
		r.U8()  // information content
		r.U16() // satellites
		r.U8()  // alarm
		r.U8()  // language
		p.Set(protocol.KeyBatteryLevel, int(r.U8()))
		r.U8()  // working mode
		r.U16() // working voltage
		r.U8()  // reserved
		r.U16() // working times
		r.U16() // working time
		value := uint64(r.U16())
		temperature := float64(binary.To(value, 15)) / 10.0
		if binary.Check(value, 15) {
			p.Set(protocol.PrefixTemp+"1", temperature)
		} else {
			p.Set(protocol.PrefixTemp+"1", -temperature)
		}

	case typ == msgIButton:
		r.Skip(8) // imei
		d.decodeGps(p, false)
		d.decodeLbs(p, typ, false)
		driver := (int64(r.U32()) << 16) | int64(r.U16())
		setString(p, protocol.KeyDriverUniqueID, strconv.FormatInt(driver, 10))

	case typ == msgLocationRFID && d.variant == variantTRX16I:
		d.decodeGps(p, false)
		d.decodeLbs(p, typ, false)
		p.Set(protocol.KeyIgnition, r.U8() > 0)
		p.Set("uploadMode", int(r.U8()))
		p.Set(protocol.KeyArchive, r.U8() > 0)
		p.Set(protocol.KeyOdometer, int64(r.U32())) // unit unconfirmed
		p.Set(protocol.KeyPower, float64(r.U16())/100.0)
		p.Set(protocol.KeyBattery, float64(r.U8())/10.0)
		p.Set(protocol.KeyHours, int64(r.U24())*60*1000)
		if rfid := r.Hex(8); !isAllZero(rfid) {
			setString(p, protocol.KeyDriverUniqueID, rfid)
		}

	case d.isSupported(typ) && !(extended && (typ == msgGPSLBSStatus4 || typ == msgStatus2)):
		if typ == msgLBSStatus && d.variant == variantSpace10X {
			return nil, nil // multi-lbs message
		}
		if err := d.decodeSupported(p, length, modelNT); err != nil {
			return nil, err
		}

	case typ == msgAlarm:
		jc400 := d.variant == variantJC400
		extendedAlarm := dataLength > 7
		if extendedAlarm {
			if jc400 {
				r.U16() // marker
				r.U8()  // version
			}
			DecodeGPS(p, r, false, jc400, jc400, jc400, jc400, d.timezone())
		} else {
			t := d.decodeDate()
			getLastLocation(p, &t)
		}
		if jc400 {
			p.Set(protocol.KeyPower, float64(r.U16())/10.0)
		}
		event := int(r.U8())
		p.Set(protocol.KeyEvent, event)
		p.Set("eventData", int(r.U16()))
		switch event {
		case 0x01:
			if extendedAlarm {
				p.AddAlarm(protocol.AlarmSOS)
			} else {
				p.AddAlarm(protocol.AlarmGeneral)
			}
		case 0x0E:
			p.AddAlarm(protocol.AlarmLowPower)
		case 0x76:
			p.AddAlarm(protocol.AlarmTemperature)
		case 0x80:
			p.AddAlarm(protocol.AlarmVibration)
		case 0x87:
			p.AddAlarm(protocol.AlarmOverspeed)
		case 0x88:
			p.AddAlarm(protocol.AlarmPowerCut)
		case 0x90:
			p.AddAlarm(protocol.AlarmAcceleration)
		case 0x91:
			p.AddAlarm(protocol.AlarmBraking)
		case 0x92:
			p.AddAlarm(protocol.AlarmCornering)
		case 0x93:
			p.AddAlarm(protocol.AlarmAccident)
		}
		if filesLength := r.Remaining() - 6; filesLength > 0 {
			setString(p, "eventFiles", r.ASCII(filesLength))
		}

	case typ == msgStringInfo:
		r.U32() // server flag
		var data string
		if r.U8() == 1 {
			data = binary.ASCII(r.Read(r.Remaining() - 6))
		} else {
			data = utf16be(r.Read(r.Remaining() - 6))
		}
		if err := r.Err(); err != nil {
			return nil, err
		}
		if m := patternLocation.FindStringSubmatch(data); m != nil {
			p.Valid = true
			p.Latitude = hemDeg(m[1], m[2])
			p.Longitude = hemDeg(m[3], m[4])
			p.Course, _ = strconv.ParseFloat(m[5], 64)
			speed, _ := strconv.ParseFloat(m[6], 64)
			p.Speed = protocol.MpsFromKnots(speed)
			y, _ := strconv.Atoi(m[7])
			mo, _ := strconv.Atoi(m[8])
			da, _ := strconv.Atoi(m[9])
			h, _ := strconv.Atoi(m[10])
			mi, _ := strconv.Atoi(m[11])
			se, _ := strconv.Atoi(m[12])
			setTime(p, dateBuilder(time.UTC, y, mo, da, h, mi, se))
		} else {
			getLastLocation(p, nil)
			setString(p, protocol.KeyResult, data)
		}
		return p, nil

	case typ == msgInfo:
		return d.decodeInfo(p, length)

	case typ == msgX1PhotoData:
		pictureID := r.I32()
		r.U32() // offset
		n := int(r.U16())
		if err := r.Err(); err != nil {
			return nil, err
		}
		m := d.mediaBuffer()
		if m == nil {
			return nil, fmt.Errorf("%w: gt06 photo data without photo info", protocol.ErrInvalidFrame)
		}
		if err := d.appendMedia(m, n); err != nil {
			return nil, err
		}
		if m.writable() > 0 {
			d.sendPhotoRequest(m, pictureID)
		} else {
			d.finishMedia(m, d.s.Time(), -1)
		}
		return nil, nil // upstream returns null even when the photo completed

	case typ == msgAZ735GPS || typ == msgAZ735Alarm:
		if !d.decodeGps(p, true) {
			dt := p.DeviceTime
			getLastLocation(p, &dt)
		}
		if d.decodeLbs(p, typ, true) {
			p.Set(protocol.KeyRSSI, int(r.U8()))
		}
		r.Skip(int(r.U8())) // additional cell towers
		r.Skip(int(r.U8())) // wifi access point
		status := int(r.U8())
		p.Set(protocol.KeyStatus, status)
		if typ == msgAZ735Alarm {
			switch status {
			case 0xA0:
				p.Set(protocol.KeyArmed, true)
			case 0xA1:
				p.Set(protocol.KeyArmed, false)
			case 0xA2, 0xA3:
				p.AddAlarm(protocol.AlarmLowBattery)
			case 0xA4:
				p.AddAlarm(protocol.AlarmGeneral)
			case 0xA5:
				p.AddAlarm(protocol.AlarmDoor)
			}
		}
		r.Skip(int(r.U8())) // reserved extension
		d.respond(true, typ, d.trailingIndex(), nil)
		return p, nil

	case typ == msgOBD:
		t := d.decodeDate()
		getLastLocation(p, &t)
		p.Set(protocol.KeyIgnition, r.U8() > 0)
		data := binary.ASCII(r.Read(r.Remaining() - 18))
		if err := r.Err(); err != nil {
			return nil, err
		}
		for _, pair := range javaSplit(data, ",") {
			values := javaSplit(pair, "=")
			if len(values) < 2 {
				continue
			}
			if len(values[0]) < 2 {
				return nil, fmt.Errorf("%w: gt06 obd key", protocol.ErrInvalidFrame)
			}
			key, err := strconv.ParseInt(values[0][:2], 16, 32)
			if err != nil {
				return nil, fmt.Errorf("%w: gt06 obd key", protocol.ErrInvalidFrame)
			}
			hexValue := func() (float64, error) {
				v, err := strconv.ParseInt(values[1], 16, 32)
				if err != nil {
					return 0, fmt.Errorf("%w: gt06 obd value", protocol.ErrInvalidFrame)
				}
				return float64(v) / 100.0, nil
			}
			var attr string
			switch key {
			case 40:
				attr = protocol.KeyOdometer
			case 43:
				attr = protocol.KeyFuel
			case 45:
				attr = protocol.KeyCoolantTemp
			case 53:
				attr = protocol.KeyOBDSpeed
			case 54:
				attr = protocol.KeyRPM
			case 71:
				attr = protocol.KeyFuelUsed
			case 73:
				attr = protocol.KeyHours
			case 74:
				setString(p, protocol.KeyVIN, values[1])
				continue
			default:
				continue
			}
			v, err := hexValue()
			if err != nil {
				return nil, err
			}
			p.Set(attr, v)
		}
		return p, nil

	case typ == msgGPSModular:
		if err := d.decodeModular(p); err != nil {
			return nil, err
		}
		if p.FixTime.IsZero() {
			getLastLocation(p, nil)
		}
		d.respond(false, msgGPSModular, r.U16(), nil)
		return p, nil

	case typ == msgMultimedia:
		r.Skip(8) // serial number
		timestamp := time.Unix(int64(r.U32()), 0).UTC()
		r.Skip(4 + 4 + 2 + 1 + 1 + 2) // gps
		r.Skip(2 + 2 + 2 + 2)         // cell
		r.I32()                       // media id
		mediaLength := int(r.I32())
		mediaType := r.U8()
		mediaFormat := r.U8()
		if mediaType == 0 && mediaFormat == 0 {
			r.U8() // event
			var m *mediaBuffer
			if r.U16() == 0 {
				if err := r.Err(); err != nil {
					return nil, err
				}
				var err error
				if m, err = d.newMediaBuffer(mediaLength); err != nil {
					return nil, err
				}
			} else {
				m = d.mediaBuffer()
			}
			if m != nil {
				if err := d.appendMedia(m, r.Remaining()-3*2); err != nil {
					return nil, err
				}
				if m.writable() == 0 {
					getLastLocation(p, &timestamp)
					p.Set(protocol.KeyImage, d.finishMedia(m, timestamp, 0))
				}
			}
		}
		if !p.Outdated && p.FixTime.IsZero() {
			// TrackCore: upstream emits a time-less position for incomplete chunks
			getLastLocation(p, &timestamp)
		}
		d.respond(true, typ, d.trailingIndex(), nil)
		return p, nil

	case typ == msgSerial:
		getLastLocation(p, nil)
		r.U8()                            // external device type code
		data := r.Read(r.Remaining() - 6) // index + checksum + footer
		if err := r.Err(); err != nil {
			return nil, err
		}
		dr := binary.NewReader(data)
		if dr.Printable(len(data)) {
			setString(p, protocol.KeyResult, strings.TrimFunc(binary.ASCII(data), javaTrim))
		} else {
			setString(p, protocol.KeyResult, hex.EncodeToString(data))
		}
		return p, nil

	case typ == msgPeripheral || typ == msgDeviceStatus:
		t := time.Unix(int64(r.U32()), 0).UTC()
		getLastLocation(p, &t)
		if err := d.decodePeripheral(p, typ); err != nil {
			return nil, err
		}
		d.respond(false, typ, d.trailingIndex(), nil)
		return p, nil

	case typ == msgGPSLBS8:
		d.decodeGps(p, false)
		r.U8() // data upload mode
		r.U8() // re-upload
		d.decodeLbs(p, typ, false)
		return p, nil

	default:
		if dataLength > 0 {
			r.Skip(dataLength)
		}
		if !extended && typ != msgCommand0 && typ != msgCommand1 && typ != msgCommand2 {
			d.respond(false, typ, d.trailingIndex(), nil)
		}
		return nil, nil
	}

	d.respond(false, typ, d.trailingIndex(), nil)
	return p, nil
}

// decodeSupported is the isSupported(type, model) branch.
func (d *decoder) decodeSupported(p *protocol.Position, length int, modelNT bool) error {
	r, typ, model := d.r, d.typ, d.model
	p.Set(protocol.KeyType, typ)

	if typ == msgGPSLBS1 && model == "QH302R" {
		r.Skip(8) // imei
	}
	if (typ == msgGPSLBS2 || typ == msgGPSLBSDriver) && modelNT {
		r.U8()    // location source type
		r.Skip(8) // imei
		p.DeviceTime = d.decodeDate()
	}

	if d.hasGps(typ) {
		d.decodeGps(p, false)
	} else {
		getLastLocation(p, nil)
	}

	if d.hasLbs(typ) && r.Remaining() > 6 {
		hasLength := d.hasStatus(typ) &&
			typ != msgLBSStatus &&
			typ != msgLBSAlarm &&
			typ != msgAlarmModule &&
			(typ != msgGPSLBSStatus1 || d.variant != variantVXT01) &&
			typ != msgGPSLBSStatus5
		d.decodeLbs(p, typ, hasLength)
	}

	if d.hasStatus(typ) {
		if typ == msgGPSLBSStatus5 {
			r.U8() // network indicator
		}
		d.decodeStatus(p)
		switch {
		case d.variant == variantOBD6:
			signal := uint64(r.U16())
			satellites := binary.Between(signal, 10, 15) + binary.Between(signal, 5, 10)
			p.Set(protocol.KeySatellites, int(satellites))
			p.Set(protocol.KeyRSSI, int(binary.To(signal, 5)))
			p.AddAlarm(d.decodeAlarm(int(r.U8())))
			r.U8() // language
			p.Set(protocol.KeyBatteryLevel, int(r.U8()))
			mode := r.U8()
			p.Set(protocol.KeyPower, float64(r.U16())/100.0)
			r.U8()  // reserved
			r.U16() // working time
			if mode == 4 {
				p.Set(protocol.PrefixTemp+"1", float64(r.I16())/10.0)
			}
		case d.variant == variantSeeworld && length == 0x18:
			r.U16() // extension bit status
			r.U8()  // voltage level
			p.Set(protocol.KeyRSSI, int(r.U8()))
			p.Set(protocol.KeyPower, float64(r.U8()))
			r.U8() // language
			r.U8() // sound switch
			r.U8() // light switch
			p.Set(protocol.KeySteps, int64(r.U32()))
			p.Set(protocol.KeyBatteryLevel, int(r.U8()))
			p.Set(protocol.KeyCharge, r.U8() == 1)
			p.Set(protocol.KeyMotion, r.U8() == 1)
		default:
			if typ == msgGPSLBSStatus5 || (modelNT && (typ == msgGPSLBS2 || typ == msgGPSLBSDriver)) {
				p.Set(protocol.KeyPower, float64(r.U16())/100.0)
			}
			if typ == msgStatus && model == "R11" {
				p.Set(protocol.KeyPower, float64(r.U16())/100.0)
			} else {
				battery := int(r.U8())
				switch {
				case modelNT && (typ == msgGPSLBS2 || typ == msgGPSLBSDriver):
					p.Set(protocol.KeyBattery, float64(battery)/10.0)
				case battery <= 6:
					p.Set(protocol.KeyBatteryLevel, battery*100/6)
				case battery <= 100:
					p.Set(protocol.KeyBatteryLevel, battery)
				}
			}
			p.Set(protocol.KeyRSSI, int(r.U8()))
			if typ == msgStatus && d.modelLW {
				p.Set(protocol.KeyPower, float64(binary.To(uint64(r.U16()), 12))/10.0)
			} else {
				extension := int(r.U8())
				if typ == msgGPSLBSStatus3 || typ == msgFenceMulti || typ == msgAlarmModule {
					extension += int(r.GetU8(r.Offset())>>4) << 8
				}
				if typ == msgStatus && d.modelSW {
					p.Set(protocol.KeyPower, float64(extension))
				} else if d.variant != variantVXT01 {
					p.AddAlarm(d.decodeAlarm(extension))
					if d.variant == variantTRX16I {
						p.Set(protocol.KeyEvent, extension)
					}
				}
			}
		}
	}

	if typ == msgStatus2 || typ == msgGPSLBSStatus5 || typ == msgGPSLBSStatus3 ||
		typ == msgFenceMulti || typ == msgAlarmModule ||
		modelNT && (typ == msgGPSLBS2 || typ == msgGPSLBSDriver) {
		r.U8() // language
	}

	if typ == msgGPSLBSStatus1 && d.variant == variantTRX16I {
		r.U8() // language
		if rfid := r.Hex(8); !isAllZero(rfid) {
			setString(p, protocol.KeyDriverUniqueID, rfid)
		}
	}

	if typ == msgStatus2 || typ == msgAlarmModule {
		for r.Remaining() > 6 {
			moduleType := r.U16()
			moduleLength := int(r.U8())
			switch moduleType {
			case 0x0018:
				p.Set(protocol.KeyBattery, float64(r.U16())/100.0)
			case 0x0032:
				p.Set("startupStatus", int(r.U8()))
			case 0x006A:
				p.Set(protocol.KeyBatteryLevel, int(r.U8()))
			default:
				r.Skip(moduleLength)
			}
		}
	}

	if typ == msgGPSLBSStatus5 {
		p.Set(protocol.KeyOdometer, int64(r.U32()))
		p.Set(protocol.KeyHours, int64(r.U32())*1000)
		r.Skip(8) // terminal id
		p.Set(protocol.KeyInput, int(r.U16()))
	}

	if typ == msgGPSLBS1 {
		switch d.variant {
		case variantGT06ECard:
			p.Set(protocol.KeyOdometer, int64(r.U32()))
			data := r.ASCII(int(r.U8()))
			r.U8() // alarm
			r.U8() // swiped
			setString(p, protocol.KeyCard, strings.TrimFunc(data, javaTrim))
		case variantBenway:
			mask := uint64(r.U16())
			p.Set(protocol.KeyIgnition, binary.Check(mask, 8+7))
			p.Set(protocol.PrefixIn+"2", binary.Check(mask, 8+6))
			if binary.Check(mask, 8+4) {
				value := int(binary.To(mask, 8+1))
				if binary.Check(mask, 8+1) {
					value = -value
				}
				p.Set(protocol.PrefixTemp+"1", value)
			} else {
				value := int(binary.To(mask, 8+2))
				if binary.Check(mask, 8+5) {
					p.Set(protocol.PrefixADC+"1", value)
				} else {
					p.Set(protocol.PrefixADC+"1", float64(value)/10.0)
				}
			}
		case variantVXT01:
			d.decodeStatus(p)
			p.Set(protocol.KeyPower, float64(r.U16())/100.0)
			p.Set(protocol.KeyRSSI, int(r.U8()))
			r.U8() // alarm extension
		case variantS5:
			d.decodeStatus(p)
			p.Set(protocol.KeyPower, float64(r.U16())/100.0)
			p.Set(protocol.KeyRSSI, int(r.U8()))
			p.AddAlarm(d.decodeAlarm(int(r.U8())))
			p.Set("oil", int(r.U16()))
			temperature := int(r.U8())
			if binary.Check(uint64(temperature), 7) {
				temperature = -int(binary.To(uint64(temperature), 7))
			}
			p.Set(protocol.PrefixTemp+"1", temperature)
			p.Set(protocol.KeyOdometer, int64(r.U32())*10)
		case variantWetrust:
			p.Set(protocol.KeyOdometer, int64(r.U32()))
			setString(p, protocol.KeyCard, r.ASCII(int(r.U8())))
			if r.U8() > 0 {
				p.AddAlarm(protocol.AlarmGeneral)
			}
			p.Set("cardStatus", int(r.U8()))
			p.Set(protocol.KeyDrivingTime, int(r.U16()))
		}
	}

	if typ == msgGPSLBS2 && d.variant == variantSeeworld {
		p.Set(protocol.KeyIgnition, r.U8() > 0)
		r.U8() // reporting mode
		r.U8() // supplementary transmission
		p.Set(protocol.KeyOdometer, int64(r.U32()))
		r.U32() // travel time
		temperature := int(r.U16())
		if binary.Check(uint64(temperature), 15) {
			temperature = -int(binary.To(uint64(temperature), 15))
		}
		p.Set(protocol.PrefixTemp+"1", float64(temperature)/100.0)
		p.Set(protocol.KeyHumidity, float64(r.U16())/100.0)
	}

	if typ == msgGPSLBSStatus4 && d.variant == variantSL4X {
		p.Altitude = float64(r.I16())
	}

	if (typ == msgGPSLBS2 || typ == msgGPSLBS3 || typ == msgGPSLBS4 || typ == msgGPSLBS5) &&
		r.Remaining() >= 3+6 && !modelNT {
		p.Set(protocol.KeyIgnition, r.U8() > 0)
		p.Set(protocol.KeyEvent, int(r.U8())) // reason
		p.Set(protocol.KeyArchive, r.U8() > 0)
		if d.variant == variantSL4X {
			if r.Remaining() > 2+6 {
				p.Set(protocol.KeyOdometer, int64(r.U32()))
			}
			p.Altitude = float64(r.I16())
		}
	}

	if typ == msgGPSLBS3 {
		module := r.U16()
		subLength := int(r.U8())
		switch module {
		case 0x0027:
			p.Set(protocol.KeyPower, float64(r.U16())/100.0)
		case 0x002E:
			p.Set(protocol.KeyOdometer, int64(r.U32()))
		case 0x003B:
			p.Accuracy = float64(r.U16()) / 100.0
		default:
			r.Skip(subLength)
		}
	}

	if typ == msgGPSLBSRFID {
		setString(p, protocol.KeyDriverUniqueID, r.Hex(8))
		r.U8() // validity
	}

	if modelNT && (typ == msgGPSLBS2 || typ == msgGPSLBSDriver) {
		p.Set(protocol.KeyOdometer, int(r.U24()))
		p.Set(protocol.KeyHours, int64(r.U24())*60*1000)
	}

	if modelNT && typ == msgGPSLBSDriver {
		driverLength := int(r.U8())
		if driverLength > 0 {
			r.U8() // driver identifier type
			setString(p, protocol.KeyDriverUniqueID, r.Hex(driverLength-1))
		}
	}

	if r.Remaining() == 3+6 || r.Remaining() == 3+4+6 {
		p.Set(protocol.KeyIgnition, r.U8() > 0)
		r.U8() // upload mode
		if r.U8() > 0 {
			p.Set(protocol.KeyArchive, true)
		}
	}

	if r.Remaining() == 4+6 {
		p.Set(protocol.KeyOdometer, int64(r.U32()))
	}

	if typ == msgGPSLBSStatus3 || typ == msgFenceMulti {
		p.Set(protocol.KeyGeofence, int(r.U8()))
	}
	return nil
}

func (d *decoder) decodeInfo(p *protocol.Position, length int) (*protocol.Position, error) {
	r := d.r
	subType := r.U8()
	getLastLocation(p, nil)
	switch subType {
	case 0x00:
		p.Set(protocol.PrefixADC+"1", float64(r.U16())/100.0)
		return p, nil
	case 0x04:
		content := r.ASCII(r.Remaining() - 4 - 2)
		if err := r.Err(); err != nil {
			return nil, err
		}
		for _, value := range javaSplit(content, ";") {
			pair := javaSplit(value, "=")
			if len(pair) == 0 {
				return nil, fmt.Errorf("%w: gt06 info pair", protocol.ErrInvalidFrame)
			}
			key := pair[0]
			parseHex := func() (int, error) {
				if len(pair) < 2 {
					return 0, fmt.Errorf("%w: gt06 info value", protocol.ErrInvalidFrame)
				}
				v, err := strconv.ParseInt(pair[1], 16, 32)
				if err != nil {
					return 0, fmt.Errorf("%w: gt06 info value", protocol.ErrInvalidFrame)
				}
				return int(v), nil
			}
			switch key {
			case "ALM1", "ALM2", "ALM3", "ALM4":
				v, err := parseHex()
				if err != nil {
					return nil, err
				}
				p.Set("alarm"+key[3:4]+"Status", v)
			case "STA1":
				v, err := parseHex()
				if err != nil {
					return nil, err
				}
				p.Set("otherStatus", v)
			case "DYD":
				v, err := parseHex()
				if err != nil {
					return nil, err
				}
				p.Set("engineStatus", v)
			}
		}
		return p, nil
	case 0x05:
		if r.Remaining() >= 6+1+6 {
			p.DeviceTime = d.decodeDate()
		}
		flags := uint64(r.U8())
		p.Set(protocol.KeyDoor, binary.Check(flags, 0))
		p.Set(protocol.PrefixIO+"1", binary.Check(flags, 2))
		return p, nil
	case 0x0a:
		r.Skip(8) // imei
		r.Skip(8) // imsi
		setString(p, protocol.KeyICCID, strings.TrimRight(r.Hex(10), "f"))
		return p, nil
	case 0x0b:
		contentLength := length - 6
		if contentLength == 1 {
			if r.I8() > 0 {
				p.Set("networkTechnology", "4G")
			} else {
				p.Set("networkTechnology", "2G")
			}
		} else if contentLength == 2 {
			p.Set(protocol.KeyPower, float64(r.U16())/100.0)
		}
		return p, nil
	case 0x0d:
		if r.PeekU8() != '!' {
			r.Skip(6)
		}
		n := r.Remaining() - 4 - 2
		if n < 0 {
			return nil, fmt.Errorf("%w: gt06 fuel info", protocol.ErrInvalidFrame)
		}
		m := patternFuel.FindStringSubmatch(binary.ASCII(r.Rest()[:n]))
		if m == nil {
			return nil, nil
		}
		temp, _ := strconv.ParseFloat(m[1], 64)
		fuel, _ := strconv.ParseFloat(m[2], 64)
		p.Set(protocol.PrefixTemp+"1", temp)
		p.Set(protocol.KeyFuel, fuel)
		return p, nil
	case 0x15:
		count := int(r.U8())
		for i := 1; i <= count && r.Err() == nil; i++ {
			r.Skip(8) // sensor id
			p.Set(protocol.PrefixTemp+strconv.Itoa(i), float64(r.I16())/100.0)
		}
		return p, nil
	case 0x1b:
		if unicode.IsLetter(rune(r.PeekU8())) {
			data := r.ASCII(r.Remaining() - 6)
			setString(p, "serial", strings.TrimFunc(data, javaTrim))
		} else {
			r.U8() // header
			r.U8() // type
			setString(p, protocol.KeyDriverUniqueID, r.Hex(4))
			r.U8() // checksum
			r.U8() // footer
		}
		return p, nil
	case 0x1e:
		p.Set(protocol.PrefixTemp+"1", float64(r.I32())/10.0)
		p.Set(protocol.KeyHumidity, float64(r.I32())/10.0)
		return p, nil
	}
	return nil, nil
}

func (d *decoder) decodeModular(p *protocol.Position) error {
	r := d.r
	for r.Remaining() > 6 {
		moduleType := r.U16()
		moduleLength := int(r.U16())
		switch moduleType {
		case 0x03:
			setString(p, protocol.KeyICCID, r.Hex(10))
		case 0x09:
			p.Set(protocol.KeySatellites, int(r.U8()))
		case 0x0a:
			p.Set(protocol.KeySatellitesVisible, int(r.U8()))
		case 0x11:
			mcc, mnc, lac, cid, sig := int(r.U16()), int(r.U16()), int64(r.U16()), int64(r.U24()), int(r.U8())
			if cid > 0 {
				p.Network = &protocol.Network{CellTowers: []protocol.CellTower{{MCC: mcc, MNC: mnc, LAC: lac, CellID: cid, Signal: sig}}}
			}
		case 0x18:
			p.Set(protocol.KeyBattery, float64(r.U16())/100.0)
		case 0x28:
			p.Set(protocol.KeyHDOP, float64(r.U8())/10.0)
		case 0x29:
			p.Set(protocol.KeyIndex, int64(r.U32()))
		case 0x2a:
			input := uint64(r.U8())
			p.Set(protocol.KeyDoor, binary.To(input, 4) > 0)
			p.Set("tamper", binary.From(input, 4) > 0)
		case 0x2b:
			p.Set("bootReason", int(r.U8()))
		case 0x2e:
			p.Set(protocol.KeyOdometer, int64(r.U32LE()))
		case 0x33:
			setTime(p, time.Unix(int64(r.U32()), 0).UTC())
			p.Set(protocol.KeySatellites, int(r.U8()))
			p.Altitude = float64(r.I16())
			latitude := float64(r.U32()) / 60.0 / 30000.0
			longitude := float64(r.U32()) / 60.0 / 30000.0
			p.Speed = protocol.MpsFromKnots(protocol.KnotsFromKph(float64(r.U8())))
			flags := uint64(r.U16())
			p.Course = float64(binary.To(flags, 10))
			p.Valid = binary.Check(flags, 12)
			if !binary.Check(flags, 10) {
				latitude = -latitude
			}
			if binary.Check(flags, 11) {
				longitude = -longitude
			}
			p.Latitude = latitude
			p.Longitude = longitude
		case 0x34:
			event := int(r.U8())
			switch event {
			case 0x10:
				p.AddAlarm(protocol.AlarmDoor)
			case 0x12:
				p.AddAlarm(protocol.AlarmRemoving)
			case 0x14:
				p.AddAlarm(protocol.AlarmGeofenceEnter)
			case 0x15:
				p.AddAlarm(protocol.AlarmGeofenceExit)
			case 0x16:
				p.AddAlarm(protocol.AlarmTemperature)
			case 0x1A:
				p.AddAlarm(protocol.AlarmLowBattery)
			case 0x1B:
				p.AddAlarm(protocol.AlarmOverspeed)
			case 0x1C:
				p.AddAlarm(protocol.AlarmPowerOn)
			case 0x1D:
				p.AddAlarm(protocol.AlarmPowerOff)
			case 0x20:
				p.AddAlarm(protocol.AlarmVibration)
			case 0x21:
				p.AddAlarm(protocol.AlarmPowerCut)
			case 0x23:
				p.AddAlarm(protocol.AlarmTampering)
			}
			p.Set(protocol.KeyEvent, event)
			r.U32LE()           // time
			r.Skip(int(r.U8())) // content
		case 0x7f:
			setString(p, "tag1Id", r.Hex(6))
			p.Set("tag1Battery", float64(r.U16())/1000.0)
			p.Set("tag1BatteryLevel", int(r.U8()))
			p.Set("tag1Temp", float64(r.I16())/10.0)
			p.Set("tag1Humidity", int(r.I16()))
			p.Set("tag1Status", int(r.U8()))
		default:
			r.Skip(moduleLength)
		}
	}
	return r.Err()
}

func (d *decoder) decodePeripheral(p *protocol.Position, typ int) error {
	r := d.r
	for r.Remaining() > 6 && r.Err() == nil {
		statusID := r.U16()
		if typ == msgPeripheral {
			switch statusID {
			case 0x000A:
				statusLength := int(r.U16())
				r.U8() // mac address type
				setString(p, "mac", r.Hex(6))
				event := int(r.U8())
				p.Set(protocol.KeyEvent, event)
				eventData := int(r.U8())
				if event > 0 {
					p.Set("eventData", eventData)
				}
				p.Set("dataType", int(r.U8()))
				setString(p, "dataDetails", r.Hex(statusLength-10))
			case 0x000C:
				r.U8() // length
				p.Set("externalBatteryLevel", int(r.U8()))
				if r.U8() > 0 {
					p.Set("externalBatteryCharge", true)
				}
				p.Set("externalBatteryCycles", int(r.U16()))
				r.Skip(6)
			default:
				statusLength := int(r.U8())
				if statusLength == 0 {
					r.Skip(int(r.U8()))
				} else {
					r.Skip(statusLength)
				}
			}
		} else {
			statusLength := int(r.U8())
			switch statusID {
			case 0x0001:
				motion := r.U8()
				p.Set(protocol.KeyMotion, motion == 0x02 || motion == 0x04)
			case 0x0002:
				p.Set(protocol.KeyArmed, r.U8() > 0)
			case 0x0004:
				p.Set(protocol.KeyIgnition, r.U8() > 0)
			case 0x0005:
				p.Set(protocol.KeyPower, float64(r.U16())/100.0)
			case 0x0007:
				p.Set(protocol.KeyCharge, r.U8() > 0)
			case 0x000A:
				p.Set("chargeVoltage", int(r.U16()))
			case 0x000B:
				p.Set("batteryTemp", float64(r.U16())/10.0)
			default:
				r.Skip(statusLength)
			}
		}
	}
	return r.Err()
}

// hemDeg is Parser.nextCoordinate(HEM_DEG).
func hemDeg(hemisphere, value string) float64 {
	v, _ := strconv.ParseFloat(value, 64)
	if hemisphere == "S" || hemisphere == "W" || hemisphere == "-" {
		return -v
	}
	return v
}

// javaTrim matches characters removed by java.lang.String.trim (<= U+0020).
func javaTrim(r rune) bool { return r <= ' ' }

// javaSplit mirrors String.split(regex) for literal separators: trailing
// empty strings are removed.
func javaSplit(s, sep string) []string {
	if !strings.Contains(s, sep) {
		return []string{s}
	}
	parts := strings.Split(s, sep)
	for len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// utf16be decodes like new String(bytes, UTF_16BE) (odd trailing byte -> U+FFFD).
func utf16be(b []byte) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
	}
	s := string(utf16.Decode(u))
	if len(b)%2 == 1 {
		s += string(utf8.RuneError)
	}
	return s
}
