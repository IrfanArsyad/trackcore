package apel

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.ApelProtocolDecoder@45ae7321.
// The decoder fields lastIndex/newIndex are per-connection session values.

import (
	"fmt"
	"hash/crc32"
	"strconv"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/protocols/internal/groupc"
)

// Message types (ApelProtocolDecoder.MSG_*).
const (
	msgTrackerID           = 11
	msgTrackerIDExt        = 12
	msgStateFullInfoT104   = 92
	msgCurrentGPSData      = 101
	msgRequestLastLogIndex = 120
	msgLastLogIndex        = 121
	msgRequestLogRecords   = 130
	msgLogRecords          = 131
	msgAckAlarm            = 160
)

const (
	keyLastIndex = "apel.lastIndex"
	keyNewIndex  = "apel.newIndex"
)

func value(s *protocol.Session, key string) int64 {
	if v, ok := s.Value(key); ok {
		if n, ok := v.(int64); ok {
			return n
		}
	}
	return 0
}

type decoder struct {
	s   *protocol.Session
	res *protocol.Result
}

func (d *decoder) send(b []byte) {
	d.res.Responses = append(d.res.Responses, b)
	d.res.AckPolicy = protocol.AckAfterCommit
}

// withCRC appends Checksum.crc32(CRC32_STANDARD) little-endian.
func withCRC(b []byte) []byte {
	c := crc32.ChecksumIEEE(b)
	return append(b, byte(c), byte(c>>8), byte(c>>16), byte(c>>24))
}

func (d *decoder) sendSimpleMessage(typ int) {
	d.send(withCRC([]byte{byte(typ), byte(typ >> 8), 0, 0}))
}

func (d *decoder) requestArchive() {
	last, next := value(d.s, keyLastIndex), value(d.s, keyNewIndex)
	if last == 0 {
		d.s.SetValue(keyLastIndex, next)
	} else if next > last {
		i := uint32(last)
		d.send(withCRC([]byte{byte(msgRequestLogRecords), 0, 6, 0,
			byte(i), byte(i >> 8), byte(i >> 16), byte(i >> 24), 0x00, 0x02}))
	}
}

// Decode decodes one frame.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	d := &decoder{s: s, res: &protocol.Result{AckPolicy: protocol.AckNone}}
	r := binary.NewReader(frame)
	typ := int(r.U16LE())
	alarm := typ&0x8000 != 0
	typ &= 0x7FFF
	r.U16LE() // length
	if r.Err() != nil {
		return nil, fmt.Errorf("%w: apel header: %v", protocol.ErrInvalidFrame, r.Err())
	}

	if alarm {
		d.sendSimpleMessage(msgAckAlarm)
	}

	switch typ {
	case msgTrackerID:
		return d.res, nil // unsupported authentication type
	case msgTrackerIDExt:
		r.U32LE() // id
		r.Skip(int(r.U16LE()))
		id := r.Read(int(r.U16LE()))
		if r.Err() != nil {
			return nil, fmt.Errorf("%w: apel tracker id: %v", protocol.ErrInvalidFrame, r.Err())
		}
		d.res.Identify = asciiString(id)
		s.UniqueID = d.res.Identify
		return d.res, nil
	case msgLastLogIndex:
		index := int64(r.U32LE())
		if r.Err() != nil {
			return nil, fmt.Errorf("%w: apel log index: %v", protocol.ErrInvalidFrame, r.Err())
		}
		if index > 0 {
			s.SetValue(keyNewIndex, index)
			d.requestArchive()
		}
		return d.res, nil
	case msgCurrentGPSData, msgStateFullInfoT104, msgLogRecords:
	default:
		return d.res, nil
	}

	if s.UniqueID == "" {
		return nil, protocol.ErrNotIdentified
	}

	recordCount := 1
	if typ == msgLogRecords {
		recordCount = int(r.U16LE())
	}
	for j := 0; j < recordCount && r.Err() == nil; j++ {
		p := groupc.NewPosition()
		subtype := typ
		if typ == msgLogRecords {
			p.Set(protocol.KeyArchive, true)
			last := int64(r.U32LE()) + 1
			s.SetValue(keyLastIndex, last)
			p.Set(protocol.KeyIndex, last)
			subtype = int(r.U16LE())
			if subtype != msgCurrentGPSData && subtype != msgStateFullInfoT104 {
				r.Skip(int(r.U16LE()))
				continue
			}
			r.U16LE() // length
		}

		groupc.SetTime(p, time.Unix(int64(r.U32LE()), 0).UTC())
		p.Latitude = float64(r.I32LE()) * 180.0 / 0x7FFFFFFF
		p.Longitude = float64(r.I32LE()) * 180.0 / 0x7FFFFFFF

		if subtype == msgStateFullInfoT104 {
			speed := int(r.U8())
			p.Valid = speed != 255
			p.Speed = protocol.MpsFromKph(float64(speed))
			p.Set(protocol.KeyHDOP, int(r.I8()))
		} else {
			speed := int(r.I16LE())
			p.Valid = speed != -1
			p.Speed = protocol.MpsFromKph(float64(speed) / 100.0)
		}

		p.Course = float64(r.I16LE()) / 100.0
		p.Altitude = float64(r.I16LE())

		if subtype == msgStateFullInfoT104 {
			p.Set(protocol.KeySatellites, int(r.U8()))
			p.Set(protocol.KeyRSSI, int(r.U8()))
			p.Set(protocol.KeyEvent, int(r.U16LE()))
			p.Set(protocol.KeyOdometer, int64(r.U32LE()))
			p.Set(protocol.KeyInput, int(r.U8()))
			p.Set(protocol.KeyOutput, int(r.U8()))
			for i := 1; i <= 8; i++ {
				p.Set(protocol.PrefixADC+strconv.Itoa(i), int(r.U16LE()))
			}
			p.Set(protocol.PrefixCount+"1", int64(r.U32LE()))
			p.Set(protocol.PrefixCount+"2", int64(r.U32LE()))
			p.Set(protocol.PrefixCount+"3", int64(r.U32LE()))
		}
		d.res.Positions = append(d.res.Positions, *p)
	}

	r.U32LE() // crc
	if r.Err() != nil {
		return nil, fmt.Errorf("%w: apel records: %v", protocol.ErrInvalidFrame, r.Err())
	}

	if typ == msgLogRecords {
		d.requestArchive()
	} else {
		d.sendSimpleMessage(msgRequestLastLogIndex)
	}
	return d.res, nil
}

// asciiString is ByteBuf.toString(US_ASCII).
func asciiString(b []byte) string {
	out := make([]rune, 0, len(b))
	for _, c := range b {
		if c >= 0x80 {
			out = append(out, 0xFFFD)
		} else {
			out = append(out, rune(c))
		}
	}
	return string(out)
}
