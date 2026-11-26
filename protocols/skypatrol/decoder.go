package skypatrol

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.SkypatrolProtocolDecoder@45ae7321.

import (
	"fmt"
	"strconv"
	"strings"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/protocols/internal/groupc"
)

func convertCoordinate(coordinate int64) float64 {
	sign := 1.0
	if coordinate > 0x7fffffff {
		sign = -1
		coordinate = 0xffffffff - coordinate
	}
	degrees := coordinate / 1000000
	minutes := float64(coordinate%1000000) / 10000.0
	return sign * (float64(degrees) + minutes/60)
}

// asciiTrim is ByteBuf.toString(US_ASCII).trim().
func asciiTrim(b []byte) string {
	var sb strings.Builder
	for _, c := range b {
		if c >= 0x80 {
			sb.WriteRune('�')
		} else {
			sb.WriteByte(c)
		}
	}
	return groupc.JavaTrim(sb.String())
}

// Decode decodes one datagram.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	res := &protocol.Result{AckPolicy: protocol.AckNone}
	r := binary.NewReader(frame)

	apiNumber := int(r.U16())
	commandType := int(r.U8())
	messageType := int(r.U8()) >> 4
	mask := int64(0)
	if v, err := strconv.ParseInt(s.Option("mask", "0"), 10, 32); err == nil {
		mask = v
	}
	if r.U8() == 4 {
		mask = int64(r.U32())
	}
	if r.Err() != nil {
		return nil, fmt.Errorf("%w: skypatrol header: %v", protocol.ErrInvalidFrame, r.Err())
	}

	// Binary position report
	if !(apiNumber == 5 && commandType == 2 && messageType == 1 && groupc.BitCheck(mask, 0)) {
		return res, nil
	}
	p := groupc.NewPosition()
	bit := func(i uint) bool { return groupc.BitCheck(mask, i) }

	if bit(1) {
		p.Set(protocol.KeyStatus, int64(r.U32()))
	}

	var id string
	switch {
	case bit(23):
		id = asciiTrim(r.Read(8))
	case bit(2):
		id = asciiTrim(r.Read(22))
	default:
		return res, nil // no device id field
	}
	if r.Err() != nil {
		return nil, fmt.Errorf("%w: skypatrol id: %v", protocol.ErrInvalidFrame, r.Err())
	}
	res.Identify = id
	s.UniqueID = id

	if bit(3) {
		p.Set(protocol.PrefixIO+"1", int(r.U16()))
	}
	if bit(4) {
		p.Set(protocol.PrefixADC+"1", int(r.U16()))
	}
	if bit(5) {
		p.Set(protocol.PrefixADC+"2", int(r.U16()))
	}
	if bit(7) {
		r.U8() // function category
	}

	date := groupc.NewDateBuilder(nil)
	if bit(8) {
		day, month, year := int(r.U8()), int(r.U8()), int(r.U8())
		date.SetDateReverse(day, month, year)
	}
	if bit(9) {
		p.Valid = r.U8() == 1 // gps status
	}
	if bit(10) {
		p.Latitude = convertCoordinate(int64(r.U32()))
	}
	if bit(11) {
		p.Longitude = convertCoordinate(int64(r.U32()))
	}
	if bit(12) {
		groupc.SpeedKnots(p, float64(r.U16())/10.0)
	}
	if bit(13) {
		p.Course = float64(r.U16()) / 10.0
	}
	if bit(14) {
		h, m, sec := int(r.U8()), int(r.U8()), int(r.U8())
		date.SetTime(h, m, sec)
	}
	groupc.SetTime(p, date.Date())

	if bit(15) {
		p.Altitude = float64(r.I24())
	}
	if bit(16) {
		p.Set(protocol.KeySatellites, int(r.U8()))
	}
	if bit(17) {
		p.Set(protocol.KeyBattery, int(r.U16()))
	}
	if bit(20) {
		p.Set(protocol.KeyOdometerTrip, int64(r.U32()))
	}
	if bit(21) {
		p.Set(protocol.KeyOdometer, int64(r.U32()))
	}
	if bit(22) {
		r.Skip(6) // time of message generation
	}
	if bit(24) {
		p.Set(protocol.KeyPower, float64(r.U16())/1000.0)
	}
	if bit(25) {
		r.Skip(18) // gps overspeed
	}
	if bit(26) {
		r.Skip(54) // cell information
	}
	if bit(28) {
		p.Set(protocol.KeyIndex, int(r.U16()))
	}
	if r.Err() != nil {
		return nil, fmt.Errorf("%w: skypatrol: %v", protocol.ErrInvalidFrame, r.Err())
	}
	res.Positions = append(res.Positions, *p)
	return res, nil
}
