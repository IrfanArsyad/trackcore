package xexun2

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Xexun2FrameDecoder@45ae7321.
// Modifications: Frame returns the length of the escaped wire frame and the
// unescaping runs in Decode (SDK frames are sub-slices of the stream);
// leading bytes that are not a 0xFAAF flag are skipped; buffered data is
// bounded by MaxFrame.

import (
	"bytes"

	"trackcore/internal/protocol"
)

// Adapter is the Xexun2 adapter. It is stateless.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)

var flag = []byte{0xfa, 0xaf}

// Frame implements protocol.Adapter: a frame runs from the start flag to
// the next 0xFAAF flag found at offset >= 2 (Xexun2FrameDecoder).
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	if len(buf) >= 2 && !bytes.HasPrefix(buf, flag) {
		// TrackCore resync: skip noise up to the next flag.
		if i := bytes.Index(buf[1:], flag); i >= 0 {
			return 0, protocol.Skip(i + 1)
		}
		if buf[len(buf)-1] == 0xfa {
			return 0, protocol.Skip(len(buf) - 1)
		}
		return 0, protocol.Skip(len(buf))
	}
	if len(buf) < 5 {
		return 0, protocol.ErrNeedMore
	}
	window := buf
	if len(window) > MaxFrame {
		window = window[:MaxFrame]
	}
	if i := bytes.Index(window[2:], flag); i >= 0 {
		return i + 2 + 2, nil
	}
	if len(buf) >= MaxFrame {
		return 0, protocol.ErrFrameTooLarge
	}
	return 0, protocol.ErrNeedMore
}

// unescape reverses the frame escaping exactly like the upstream frame
// decoder loop: 0xFBBF01 -> 0xFAAF, 0xFBBF02 -> 0xFBBF, 0xFBBF<other> is
// dropped. A trailing 0xFBBF without extension byte is dropped (upstream
// would throw reading past the buffer, which cannot happen on a frame that
// ends in the 0xFAAF flag).
func unescape(frame []byte) []byte {
	if bytes.IndexByte(frame, 0xfb) < 0 {
		return frame
	}
	out := make([]byte, 0, len(frame))
	for i := 0; i < len(frame); {
		b := frame[i]
		i++
		if b == 0xfb && i < len(frame) && frame[i] == 0xbf {
			i++ // skip
			if i >= len(frame) {
				break
			}
			ext := frame[i]
			i++
			switch ext {
			case 0x01:
				out = append(out, 0xfa, 0xaf)
			case 0x02:
				out = append(out, 0xfb, 0xbf)
			}
			continue
		}
		out = append(out, b)
	}
	return out
}

// Decode implements protocol.Adapter.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	return decode(unescape(frame), s)
}

// Encode implements protocol.Adapter.
func (a *Adapter) Encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	return encode(cmd, s)
}
