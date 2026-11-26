package gl200

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Gl200FrameDecoder
// and Gl200ProtocolDecoder@45ae7321.
//
// Material modifications: a text delimiter at the very start of the buffer
// is skipped (upstream stalls on an absolute index 0 or emits an empty frame
// that throws); a zero binary length is rejected (Netty would fail with
// "decode() did not read anything"); decoder exceptions become
// ErrInvalidFrame; TCP text frames carry their delimiter, which Decode strips
// before the upstream decoder logic runs.

import (
	"bytes"
	"fmt"
	"runtime"
	"time"

	"trackcore/internal/protocol"
)

// minimumLength is Gl200FrameDecoder.MINIMUM_LENGTH.
const minimumLength = 11

var binaryHeaders = map[string]bool{
	"+RSP": true, "+BSP": true, "+EVT": true, "+BVT": true, "+INF": true,
	"+BNF": true, "+HBD": true, "+CRD": true, "+BRD": true, "+LGN": true,
}

// isBinary is Gl200FrameDecoder.isBinary; it throws (panics) when the buffer
// is too short for the bytes it inspects, like the upstream ByteBuf reads.
func isBinary(b []byte) bool {
	if len(b) < 2 {
		throw("IndexOutOfBoundsException")
	}
	if b[1] == 0 {
		return true
	}
	if len(b) < 4 {
		throw("IndexOutOfBoundsException")
	}
	header := string(b[:4])
	if header == "+ACK" {
		if len(b) < 5 {
			throw("IndexOutOfBoundsException")
		}
		return b[4] != ':'
	}
	return binaryHeaders[header]
}

func u16At(b []byte, i int) int { return int(b[i])<<8 | int(b[i+1]) }

// Frame implements protocol.Adapter (Gl200FrameDecoder.decode). UDP
// datagrams are decoded whole (upstream has no frame decoder on UDP).
func (a *Adapter) Frame(buf []byte, s *protocol.Session) (int, error) {
	if s != nil && s.Transport == protocol.UDP {
		if len(buf) == 0 {
			return 0, protocol.ErrNeedMore
		}
		return len(buf), nil
	}
	if len(buf) < minimumLength {
		return 0, protocol.ErrNeedMore
	}
	if isBinary(buf) { // safe: len >= 11
		var length int
		if buf[1] == 0 {
			length = u16At(buf, 2)
		} else {
			switch string(buf[:4]) {
			case "+ACK":
				length = int(buf[6])
			case "+INF", "+BNF":
				length = u16At(buf, 7)
			case "+HBD":
				length = int(buf[5])
			case "+CRD", "+BRD", "+LGN":
				length = u16At(buf, 6)
			default:
				length = u16At(buf, 9)
			}
		}
		if length == 0 {
			return 0, fmt.Errorf("%w: gl200 binary length 0", protocol.ErrInvalidFrame)
		}
		if len(buf) >= length {
			return length, nil
		}
		return 0, protocol.ErrNeedMore
	}
	end := bytes.IndexByte(buf, '$')
	if end < 0 {
		end = bytes.IndexByte(buf, 0)
	}
	switch {
	case end < 0:
		return 0, protocol.ErrNeedMore
	case end == 0:
		return 0, protocol.Skip(1) // empty frame: delimiter only
	}
	return end + 1, nil // frame plus delimiter (stripped by Decode)
}

// frameIsBinary is isBinary without throwing (false when too short). It
// reproduces the frame decoder's decision for every frame Frame emits.
func frameIsBinary(b []byte) bool {
	switch {
	case len(b) < 2:
		return false
	case b[1] == 0:
		return true
	case len(b) < 4:
		return false
	case string(b[:4]) == "+ACK":
		return len(b) >= 5 && b[4] != ':'
	}
	return binaryHeaders[string(b[:4])]
}

// Decode implements protocol.Adapter (Gl200ProtocolDecoder.decode).
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (res *protocol.Result, err error) {
	defer func() {
		if r := recover(); r != nil {
			switch x := r.(type) {
			case javaError, runtime.Error: // upstream: exception thrown by the decoder
				err = fmt.Errorf("%w: gl200: %v", protocol.ErrInvalidFrame, x)
			default:
				panic(r)
			}
			res = nil
		}
	}()
	if s == nil {
		s = &protocol.Session{}
	}
	payload := frame
	if s.Transport != protocol.UDP && len(frame) > 0 && !frameIsBinary(frame) {
		if last := frame[len(frame)-1]; last == '$' || last == 0 {
			payload = frame[:len(frame)-1]
		}
	}
	d := &decoder{s: s, res: &protocol.Result{AckPolicy: protocol.AckAfterCommit},
		ignoreFixTime: s.BoolOption("ignoreFixTime", false), ack: s.BoolOption("ack", false)}
	if isBinary(payload) {
		d.decodeBinaryMessage(payload)
	} else {
		d.decodeText(payload)
	}
	if len(d.res.Responses) == 0 {
		d.res.AckPolicy = protocol.AckNone
	}
	return d.res, nil
}

// decoder holds per-frame state.
type decoder struct {
	s             *protocol.Session
	res           *protocol.Result
	uniqueID      string
	ignoreFixTime bool
	ack           bool
}

// session is BaseProtocolDecoder.getDeviceSession(channel, remote, imei):
// the IMEI identifies the device for this message (an empty IMEI cannot be
// looked up, so the message is dropped like an unknown device upstream).
func (d *decoder) session(imei string) bool {
	if imei == "" {
		return false
	}
	d.uniqueID = javaString(imei)
	d.res.Identify = d.uniqueID
	return true
}

func (d *decoder) newPosition() *protocol.Position {
	return &protocol.Position{UniqueID: d.uniqueID, Attributes: map[string]any{}}
}

func (d *decoder) add(ps ...*protocol.Position) {
	for _, p := range ps {
		d.res.Positions = append(d.res.Positions, *p)
	}
}

// ---- Position helpers (org.traccar.model.Position/ExtendedModel) ----------

func setTime(p *protocol.Position, t time.Time) {
	p.FixTime = t
	p.DeviceTime = t
}

// getLastLocation is BaseProtocolDecoder.getLastLocation (the last stored
// position is applied by the ingest pipeline for outdated positions).
func getLastLocation(p *protocol.Position, deviceTime *time.Time) {
	p.Outdated = true
	if deviceTime != nil {
		p.DeviceTime = *deviceTime
	}
}

func speedKph(p *protocol.Position, kph float64) {
	p.Speed = protocol.MpsFromKnots(protocol.KnotsFromKph(kph))
}

// setString is ExtendedModel.set(String, String): empty values are ignored.
func setString(p *protocol.Position, key, v string) {
	if v != "" {
		p.Set(key, javaString(v))
	}
}

func addCell(p *protocol.Position, c protocol.CellTower) {
	if p.Network == nil {
		p.Network = &protocol.Network{}
	}
	p.Network.CellTowers = append(p.Network.CellTowers, c)
}

func addWifi(p *protocol.Position, mac string, signal int) {
	if p.Network == nil {
		p.Network = &protocol.Network{}
	}
	p.Network.WifiPoints = append(p.Network.WifiPoints, protocol.WifiAccessPoint{MAC: mac, Signal: signal})
}
