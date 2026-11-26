package teltonika

import (
	"fmt"
	"math"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/internal/protocol/checksum"
)

// Simulator traffic builders (protocol.SimBuilder). Records are codec 8E
// AVL records using IO elements that upstream maps for every model:
// 239 ignition, 240 movement, 66 external power (mV), 67 battery (mV),
// 16 odometer (m), 236 general alarm and 253 acceleration/braking/cornering.

const maxSimRecords = 255

// SimLogin implements protocol.SimBuilder.
func (a *Adapter) SimLogin(t protocol.Transport, uniqueID string, _ int) (protocol.SimMessage, error) {
	if t == protocol.UDP {
		return protocol.SimMessage{}, nil
	}
	if uniqueID == "" || len(uniqueID) > 64 {
		return protocol.SimMessage{}, fmt.Errorf("teltonika: invalid IMEI length")
	}
	w := binary.NewWriter(2 + len(uniqueID))
	w.U16(uint16(len(uniqueID)))
	w.String(uniqueID)
	return protocol.SimMessage{Data: w.Bytes(), Acks: 1}, nil
}

// SimHeartbeat implements protocol.SimBuilder: the 0xFF keep-alive byte
// (TCP, no response); UDP has none.
func (a *Adapter) SimHeartbeat(t protocol.Transport, _ string, _ int) (protocol.SimMessage, error) {
	if t == protocol.UDP {
		return protocol.SimMessage{}, nil
	}
	return protocol.SimMessage{Data: []byte{0xff}}, nil
}

// SimPositions implements protocol.SimBuilder.
func (a *Adapter) SimPositions(t protocol.Transport, uniqueID string, seq int, samples []protocol.Sample) (protocol.SimMessage, error) {
	if len(samples) == 0 || len(samples) > maxSimRecords {
		return protocol.SimMessage{}, fmt.Errorf("teltonika: 1..%d samples required", maxSimRecords)
	}
	data := binary.NewWriter(MaxFrame)
	data.U8(Codec8Ext)
	data.U8(uint8(len(samples)))
	for _, s := range samples {
		writeRecord(data, s)
	}
	data.U8(uint8(len(samples)))
	body, err := data.Result()
	if err != nil {
		return protocol.SimMessage{}, err
	}
	if t == protocol.UDP {
		w := binary.NewWriter(MaxFrame)
		w.U16(0) // length, patched below
		w.U16(uint16(seq))
		w.U8(0x01) // packet type (no ACK requested flag clear)
		w.U8(uint8(seq))
		w.U16(uint16(len(uniqueID)))
		w.String(uniqueID)
		w.Write(body)
		w.SetU16(0, uint16(w.Len()-2))
		b, err := w.Result()
		return protocol.SimMessage{Data: b, Acks: 1}, err
	}
	w := binary.NewWriter(MaxFrame)
	w.U32(0)
	w.U32(uint32(len(body)))
	w.Write(body)
	w.U32(checksum.CRC16IBM.Sum(body))
	b, err := w.Result()
	return protocol.SimMessage{Data: b, Acks: 1}, err
}

func writeRecord(w *binary.Writer, s protocol.Sample) {
	w.U64(uint64(s.Time.UnixMilli()))
	w.U8(0) // priority
	w.I32(int32(math.Round(s.Longitude * 1e7)))
	w.I32(int32(math.Round(s.Latitude * 1e7)))
	w.I16(int16(math.Round(s.Altitude)))
	w.U16(uint16(math.Round(math.Mod(s.Course+360, 360))))
	sats := s.Satellites
	if !s.Valid {
		sats = 0
	} else if sats <= 0 {
		sats = 1
	}
	w.U8(uint8(sats))
	w.U16(uint16(math.Round(protocol.KphFromMps(s.Speed))))
	w.U16(0) // event IO id

	type io struct {
		id  uint16
		val uint64
	}
	var one, two, four []io
	one = append(one, io{239, b2u(s.Ignition)}, io{240, b2u(s.Speed > 0.5)})
	switch s.Alarm {
	case protocol.AlarmGeneral, protocol.AlarmSOS:
		one = append(one, io{236, 1})
	case protocol.AlarmAcceleration:
		one = append(one, io{253, 1})
	case protocol.AlarmBraking:
		one = append(one, io{253, 2})
	case protocol.AlarmCornering:
		one = append(one, io{253, 3})
	}
	if s.Power > 0 {
		two = append(two, io{66, uint64(math.Round(s.Power * 1000))})
	}
	if s.Battery > 0 {
		two = append(two, io{67, uint64(math.Round(s.Battery * 1000))})
	}
	if s.Odometer > 0 {
		four = append(four, io{16, uint64(math.Round(s.Odometer))})
	}
	w.U16(uint16(len(one) + len(two) + len(four)))
	w.U16(uint16(len(one)))
	for _, x := range one {
		w.U16(x.id)
		w.U8(uint8(x.val))
	}
	w.U16(uint16(len(two)))
	for _, x := range two {
		w.U16(x.id)
		w.U16(uint16(x.val))
	}
	w.U16(uint16(len(four)))
	for _, x := range four {
		w.U16(x.id)
		w.U32(uint32(x.val))
	}
	w.U16(0) // 8-byte elements
	w.U16(0) // variable-length elements
}

func b2u(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}

// SimSplitResponse implements protocol.SimBuilder. TCP server responses are
// a 1-byte identification ACK (0x01, first byte non-zero), a 4-byte AVL
// record count (00 00 00 nn) or a codec 12 command frame (four zero bytes,
// u32 length, payload, u32 CRC). UDP responses are whole datagrams.
func (a *Adapter) SimSplitResponse(t protocol.Transport, buf []byte) (int, error) {
	if len(buf) == 0 {
		return 0, protocol.ErrNeedMore
	}
	if t == protocol.UDP {
		return len(buf), nil
	}
	if buf[0] != 0 {
		return 1, nil
	}
	if len(buf) < 4 {
		return 0, protocol.ErrNeedMore
	}
	if buf[1] != 0 || buf[2] != 0 || buf[3] != 0 {
		return 4, nil
	}
	if len(buf) < 8 {
		return 0, protocol.ErrNeedMore
	}
	n := int(uint32(buf[4])<<24|uint32(buf[5])<<16|uint32(buf[6])<<8|uint32(buf[7])) + 12
	if n > MaxFrame || n < 12 {
		return 0, protocol.ErrInvalidFrame
	}
	if len(buf) < n {
		return 0, protocol.ErrNeedMore
	}
	return n, nil
}
