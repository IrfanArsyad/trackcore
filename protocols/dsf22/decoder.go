package dsf22

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Dsf22ProtocolDecoder@45ae7321.

import (
	"fmt"
	"strconv"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/protocols/internal/groupc"
)

// Decode decodes one frame or datagram.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	res := &protocol.Result{AckPolicy: protocol.AckNone}
	r := binary.NewReader(frame)
	r.Skip(2) // header
	id := strconv.Itoa(int(r.U16LE()))
	if r.Err() != nil {
		return nil, fmt.Errorf("%w: dsf22: %v", protocol.ErrInvalidFrame, r.Err())
	}
	res.Identify = id
	s.UniqueID = id

	count := int(r.U8())
	for i := 0; i < count && r.Err() == nil; i++ {
		p := groupc.NewPosition()
		p.Valid = true
		p.Latitude = float64(r.I32LE()) / 10000000.0
		p.Longitude = float64(r.I32LE()) / 10000000.0
		groupc.SetTime(p, time.Unix(int64(r.U32LE()), 0).UTC())
		p.Speed = protocol.MpsFromKph(float64(r.U8()))
		p.Set(protocol.KeyFuel, float64(r.U16LE())/1000.0)

		status := int64(r.U8())
		p.Set(protocol.KeyIgnition, groupc.BitCheck(status, 0))
		p.Set(protocol.PrefixIn+"1", groupc.BitCheck(status, 1))
		p.Set(protocol.PrefixOut+"1", groupc.BitCheck(status, 4))
		if groupc.BitCheck(status, 6) {
			p.AddAlarm(protocol.AlarmJamming)
		}
		p.Set(protocol.KeyStatus, int(status))
		res.Positions = append(res.Positions, *p)
	}
	if r.Err() != nil {
		return nil, fmt.Errorf("%w: dsf22: %v", protocol.ErrInvalidFrame, r.Err())
	}
	res.Responses = append(res.Responses, []byte{0x01})
	res.AckPolicy = protocol.AckAfterCommit
	return res, nil
}
