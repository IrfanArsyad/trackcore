package atrack

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.AtrackFrameDecoder@45ae7321.
// Modifications: a declared frame longer than MaxFrame is rejected with
// ErrFrameTooLarge before buffering (upstream BaseFrameDecoder limit); a
// non-numeric ASCII length field is ErrInvalidFrame (upstream
// NumberFormatException closes the channel); a CRLF at the start of the
// buffer is skipped (upstream would stall until the frame limit).

import (
	"bytes"
	"fmt"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupb"
)

const keepAliveLength = 12

// Frame implements protocol.Adapter (AtrackFrameDecoder.decode).
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) { return frameLength(buf) }

func frameLength(buf []byte) (int, error) {
	if len(buf) < 2 {
		return 0, protocol.ErrNeedMore
	}
	if buf[0] == 0xfe && buf[1] == 0x02 {
		if len(buf) >= keepAliveLength {
			return keepAliveLength, nil
		}
		return 0, protocol.ErrNeedMore
	}
	if buf[0] == 0x40 {
		if len(buf) < 3 {
			return 0, protocol.ErrNeedMore
		}
		if buf[2] != ',' {
			if len(buf) > 6 {
				length := int(buf[4])<<8 | int(buf[5]) + 4 + 2
				if length > MaxFrame {
					return 0, protocol.ErrFrameTooLarge
				}
				if len(buf) >= length {
					return length, nil
				}
			}
			return 0, protocol.ErrNeedMore
		}
	}
	lengthStart := -1
	if len(buf) > 3 {
		if i := bytes.IndexByte(buf[3:], ','); i >= 0 {
			lengthStart = 3 + i + 1
		}
	}
	if lengthStart > 0 {
		i := bytes.IndexByte(buf[lengthStart:], ',')
		if i < 0 {
			if len(buf) > MaxFrame {
				return 0, protocol.ErrFrameTooLarge
			}
			return 0, protocol.ErrNeedMore
		}
		lengthEnd := lengthStart + i
		n, err := groupb.ParseInt(string(buf[lengthStart:lengthEnd]))
		if err != nil {
			return 0, fmt.Errorf("%w: atrack length field %q", protocol.ErrInvalidFrame, truncate(buf[lengthStart:lengthEnd]))
		}
		length := lengthEnd + n
		if length <= 0 {
			return 0, fmt.Errorf("%w: atrack length %d", protocol.ErrInvalidFrame, n)
		}
		if length > MaxFrame {
			return 0, protocol.ErrFrameTooLarge
		}
		if len(buf) > length && buf[length] == '\n' {
			length++
		}
		if len(buf) >= length {
			return length, nil
		}
		return 0, protocol.ErrNeedMore
	}
	end := bytes.Index(buf, []byte("\r\n"))
	if end == 0 {
		return 0, protocol.Skip(2)
	}
	if end > 0 {
		return end + 2, nil
	}
	return 0, protocol.ErrNeedMore
}

func truncate(b []byte) string {
	if len(b) > 16 {
		b = b[:16]
	}
	return groupb.Latin1(b)
}

// Decode implements protocol.Adapter.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	d := &decoder{s: s, opts: loadOptions(s)}
	return d.decode(frame)
}

// Encode implements protocol.Adapter (AtrackProtocolEncoder).
func (a *Adapter) Encode(cmd protocol.Command, _ *protocol.Session) ([]byte, error) {
	return encode(cmd)
}
