package progress

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.ProgressProtocolDecoder@45ae7321.
// Modifications: the decoder fields lastIndex/newIndex live in
// Session.Values; responses (alarm ACK, MSG_LOG_SYNC request) are returned
// in Result.Responses; reader underflow is an error instead of an
// exception, and when ACKs were already produced for the message they are
// kept while the records are dropped (upstream wrote them before throwing).

import (
	"encoding/hex"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
)

// Message types (ProgressProtocolDecoder.MSG_*).
const (
	msgNull          = 0
	msgIdent         = 1
	msgIdentFull     = 2
	msgPoint         = 10
	msgLogSync       = 100
	msgLogMsg        = 101
	msgText          = 102
	msgAlarm         = 200
	msgAlarmRecieved = 201
)

const (
	keyLastIndex = "progress.lastIndex"
	keyNewIndex  = "progress.newIndex"
)

func index(s *protocol.Session, key string) int64 {
	if v, ok := s.Value(key); ok {
		switch x := v.(type) {
		case int64:
			return x
		case int:
			return int64(x)
		case float64:
			return int64(x)
		}
	}
	return 0
}

// requestArchive is ProgressProtocolDecoder.requestArchive.
func requestArchive(s *protocol.Session) []byte {
	lastIndex, newIndex := index(s, keyLastIndex), index(s, keyNewIndex)
	if lastIndex == 0 {
		s.SetValue(keyLastIndex, newIndex)
	} else if newIndex > lastIndex {
		w := binary.NewWriter(12)
		w.U16LE(msgLogSync)
		w.U16LE(4)
		w.U32LE(uint32(lastIndex))
		w.U32LE(0)
		b, _ := w.Result()
		return append([]byte(nil), b...)
	}
	return nil
}

var alarmResponse = []byte{0xC9, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}

func decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	buf := binary.NewReader(frame)
	typ := int(buf.U16LE())
	buf.U16LE() // length
	if err := buf.Err(); err != nil {
		return nil, err
	}
	switch typ {
	case msgIdent, msgIdentFull:
		buf.U32LE() // id
		buf.Skip(int(buf.U16LE()))
		buf.Skip(int(buf.U16LE()))
		imei := buf.ASCII(int(buf.U16LE()))
		if err := buf.Err(); err != nil {
			return nil, err
		}
		if imei == "" {
			return &protocol.Result{AckPolicy: protocol.AckNone}, nil
		}
		return &protocol.Result{Identify: imei, AckPolicy: protocol.AckNone}, nil
	case msgPoint, msgAlarm, msgLogMsg:
		if s.UniqueID == "" {
			return nil, protocol.ErrNotIdentified
		}
		return decodePoints(buf, s, typ)
	}
	return nil, nil
}

func decodePoints(buf *binary.Reader, s *protocol.Session, typ int) (*protocol.Result, error) {
	res := &protocol.Result{AckPolicy: protocol.AckAfterCommit}
	recordCount := 1
	if typ == msgLogMsg {
		recordCount = int(buf.U16LE())
	}
	for j := 0; j < recordCount && buf.Err() == nil; j++ {
		p := protocol.Position{Attributes: map[string]any{}}
		if typ == msgLogMsg {
			p.Set(protocol.KeyArchive, true)
			subtype := int(buf.U16LE())
			if subtype == msgAlarm {
				p.AddAlarm(protocol.AlarmGeneral)
			}
			if int(buf.U16LE()) > buf.Remaining() {
				s.SetValue(keyLastIndex, index(s, keyLastIndex)+1)
				break // workaround for device bug
			}
			lastIndex := int64(buf.U32LE())
			s.SetValue(keyLastIndex, lastIndex)
			p.Set(protocol.KeyIndex, lastIndex)
		} else {
			s.SetValue(keyNewIndex, int64(buf.U32LE()))
		}
		t := time.UnixMilli(int64(buf.U32LE()) * 1000).UTC()
		p.FixTime, p.DeviceTime = t, t
		p.Latitude = float64(buf.I32LE()) * 180.0 / 0x7FFFFFFF
		p.Longitude = float64(buf.I32LE()) * 180.0 / 0x7FFFFFFF
		p.Speed = protocol.MpsFromKnots(float64(buf.U32LE()) / 100.0)
		p.Course = float64(buf.U16LE()) / 100.0
		p.Altitude = float64(buf.U16LE()) / 100.0
		satellites := int(buf.U8())
		p.Valid = satellites >= 3
		p.Set(protocol.KeySatellites, satellites)
		p.Set(protocol.KeyRSSI, int(buf.U8()))
		p.Set(protocol.KeyOdometer, int64(buf.U32LE()))
		extraFlags := buf.U64LE()
		if binary.Check(extraFlags, 0) {
			count := int(buf.U16LE())
			for i := 1; i <= count && buf.Err() == nil; i++ {
				p.Set(protocol.PrefixADC+itoa(i), int(buf.U16LE()))
			}
		}
		if binary.Check(extraFlags, 1) {
			size := int(buf.U16LE())
			if can := buf.ASCII(size); buf.Err() == nil {
				p.Set("can", can)
			}
		}
		if binary.Check(extraFlags, 2) {
			if passenger := buf.Read(int(buf.U16LE())); buf.Err() == nil {
				p.Set("passenger", hex.EncodeToString(passenger))
			}
		}
		if buf.Err() != nil {
			break
		}
		if typ == msgAlarm {
			p.AddAlarm(protocol.AlarmGeneral)
			res.Responses = append(res.Responses, append([]byte(nil), alarmResponse...))
		}
		buf.U32LE() // crc
		if buf.Err() != nil {
			break
		}
		res.Positions = append(res.Positions, p)
	}
	if err := buf.Err(); err != nil {
		if len(res.Responses) == 0 {
			return nil, err
		}
		res.Positions = nil // upstream threw after writing the ACKs
		return res, nil
	}
	if r := requestArchive(s); r != nil {
		res.Responses = append(res.Responses, r)
	}
	return res, nil
}

func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return itoa(i/10) + string(rune('0'+i%10))
}
