package suntech

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.SuntechFrameDecoder@45ae7321
// and SuntechProtocolDecoder.decode (message dispatch). Modifications:
// Frame returns text frames including their CR delimiter (Decode strips
// it); a CR at the start of the buffer is skipped; negative binary lengths
// are rejected; frames are bounded by MaxFrame.

import (
	"bytes"
	"fmt"
	"strings"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
)

// Frame implements protocol.Adapter (SuntechFrameDecoder.decode):
//   - 0x02 zip frames: 1 + 2 + length(int16 at 1) + 1 bytes;
//   - binary universal frames (second byte 0x00): 1 + 2 + length bytes;
//   - text frames: up to the first CR that is not followed by LF (CR LF
//     pairs occur inside UEX serial data). A CR that is the last buffered
//     byte ends the frame, exactly like upstream.
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	if len(buf) == 0 {
		return 0, protocol.ErrNeedMore
	}
	if buf[0] == 0x02 {
		if len(buf) < 3 {
			return 0, protocol.ErrNeedMore
		}
		l := int(int16(uint16(buf[1])<<8 | uint16(buf[2])))
		if l < 0 {
			return 0, fmt.Errorf("%w: suntech negative frame length %d", protocol.ErrInvalidFrame, l)
		}
		n := 1 + 2 + l + 1
		if len(buf) < n {
			return 0, protocol.ErrNeedMore
		}
		return n, nil
	}
	if len(buf) < 2 {
		if buf[0] == '\r' {
			return 0, protocol.Skip(1)
		}
		return 0, protocol.ErrNeedMore
	}
	if buf[1] == 0 {
		if len(buf) < 3 {
			return 0, protocol.ErrNeedMore
		}
		n := 1 + 2 + int(buf[2]) // buf[1] == 0: the int16 length is buf[2]
		if len(buf) < n {
			return 0, protocol.ErrNeedMore
		}
		return n, nil
	}
	window := buf
	if len(window) > MaxFrame+1 {
		window = window[:MaxFrame+1]
	}
	d := bytes.IndexByte(window, '\r')
	if d == 0 {
		// Upstream emits an empty frame (or stalls when the CR is at the
		// cumulation start); the empty frame decodes to nothing: skip it.
		return 0, protocol.Skip(1)
	}
	for d > 0 {
		if d+1 < len(window) && window[d+1] == '\n' {
			i := bytes.IndexByte(window[d+1:], '\r')
			if i < 0 {
				break
			}
			d = d + 1 + i
		} else {
			if d+1 > MaxFrame {
				return 0, protocol.ErrFrameTooLarge
			}
			return d + 1, nil
		}
	}
	if len(buf) > MaxFrame {
		return 0, protocol.ErrFrameTooLarge
	}
	return 0, protocol.ErrNeedMore
}

// Decode implements protocol.Adapter (SuntechProtocolDecoder.decode).
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	res := &protocol.Result{AckPolicy: protocol.AckNone}
	if len(frame) == 0 {
		return nil, fmt.Errorf("%w: empty suntech frame", protocol.ErrInvalidFrame)
	}
	var p *protocol.Position
	var err error
	switch {
	case frame[0] == 0x02:
		p, err = decodeZip(res, s, binary.NewReader(frame))
	case len(frame) >= 2 && frame[1] == 0:
		s.SetValue(valUniversal, true)
		p, err = decodeBinary(res, binary.NewReader(frame))
	default:
		body := frame
		if body[len(body)-1] == '\r' {
			body = body[:len(body)-1] // delimiter kept by Frame
		}
		values := strings.Split(binary.ASCII(body), ";") // split(";", -1)
		prefix := values[0]
		s.SetValue(valPrefix, prefix)
		switch {
		case prefix == "CRR":
			positions, cerr := decodeCrashReport(res, s, body)
			if cerr != nil {
				return nil, cerr
			}
			res.Positions = positions
			return res, nil
		case len(prefix) < 5:
			s.SetValue(valUniversal, true)
			p, err = a.decodeUniversal(res, values)
		case strings.HasSuffix(prefix, "HTE"):
			p, err = decodeTravelReport(res, values)
		case strings.HasPrefix(prefix, "ST9"):
			p, err = a.decode9(res, s, values)
		case strings.HasPrefix(prefix, "ST4"):
			p, err = a.decode4(res, s, values)
		case strings.HasPrefix(prefix, "S"):
			p, err = a.decode2356(res, s, prefix[:5], values)
		}
	}
	if err != nil {
		return nil, err
	}
	if p != nil {
		res.Positions = []protocol.Position{*p}
	}
	return res, nil
}
