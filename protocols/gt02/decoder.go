package gt02

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Gt02ProtocolDecoder@45ae7321.

import (
	"encoding/hex"
	"fmt"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/protocols/internal/groupc"
)

// Message types (Gt02ProtocolDecoder.MSG_*).
const (
	msgData      = 0x10
	msgHeartbeat = 0x1A
	msgResponse  = 0x1C
)

// Decode decodes one frame.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	res := &protocol.Result{AckPolicy: protocol.AckNone}
	r := binary.NewReader(frame)
	r.Skip(2) // header
	r.U8()    // size

	p := groupc.NewPosition()
	power := int(r.U8()) // zero for location messages
	gsm := int(r.U8())
	raw := r.Read(8)
	if r.Err() != nil {
		return nil, fmt.Errorf("%w: gt02: %v", protocol.ErrInvalidFrame, r.Err())
	}
	imei := hex.EncodeToString(raw)[1:]
	res.Identify = imei
	s.UniqueID = imei

	p.Set(protocol.KeyIndex, int(r.U16()))
	switch r.U8() {
	case msgHeartbeat:
		groupc.LastLocation(p, nil)
		p.Set(protocol.KeyPower, power)
		p.Set(protocol.KeyRSSI, gsm)
		res.Responses = append(res.Responses, []byte{0x54, 0x68, 0x1A, 0x0D, 0x0A})
		res.AckPolicy = protocol.AckImmediate
	case msgData:
		year, month, day := int(r.U8()), int(r.U8()), int(r.U8())
		h, m, sec := int(r.U8()), int(r.U8()), int(r.U8())
		groupc.SetTime(p, groupc.NewDateBuilder(nil).SetDate(year, month, day).SetTime(h, m, sec).Date())

		latitude := float64(r.U32()) / (60.0 * 30000.0)
		longitude := float64(r.U32()) / (60.0 * 30000.0)
		p.Speed = protocol.MpsFromKph(float64(r.U8()))
		p.Course = float64(r.U16())
		r.Skip(3) // reserved

		flags := int64(r.U32())
		p.Valid = groupc.BitCheck(flags, 0)
		if !groupc.BitCheck(flags, 1) {
			latitude = -latitude
		}
		if !groupc.BitCheck(flags, 2) {
			longitude = -longitude
		}
		p.Latitude = latitude
		p.Longitude = longitude
	case msgResponse:
		groupc.LastLocation(p, nil)
		n := int(r.U8())
		groupc.SetString(p, protocol.KeyResult, string(r.Read(n)))
	default:
		return res, nil
	}
	if r.Err() != nil {
		return nil, fmt.Errorf("%w: gt02: %v", protocol.ErrInvalidFrame, r.Err())
	}
	res.Positions = append(res.Positions, *p)
	return res, nil
}
