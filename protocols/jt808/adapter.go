// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Jt808FrameDecoder@45ae7321
// and org.traccar.protocol.Jt808FrameEncoder@45ae7321.
// Material modification: Frame reports the raw frame length (the SDK cannot
// hand a transformed buffer to Decode); unescaping runs at the start of
// Decode with the identical algorithm.

package jt808

import (
	"bytes"

	"trackcore/internal/protocol"
)

const (
	delimStandard    = 0x7e
	delimAlternative = 0xe7
)

func isStart(b byte) bool { return b == '(' || b == delimStandard || b == delimAlternative }

// Frame ports Jt808FrameDecoder.decode: leading bytes that are not '(',
// 0x7e or 0xe7 are skipped; a text frame runs to the first ')', a binary
// frame to the next occurrence of its opening delimiter. Buffered data
// without a complete frame is bounded by MaxFrame through framing.Next.
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	return frameLength(buf)
}

func frameLength(buf []byte) (int, error) {
	if len(buf) > 0 && !isStart(buf[0]) {
		for i := 1; i < len(buf); i++ {
			if isStart(buf[i]) {
				return 0, protocol.Skip(i)
			}
		}
		return 0, protocol.Skip(len(buf))
	}
	if len(buf) < 2 {
		return 0, protocol.ErrNeedMore
	}
	end := byte(')')
	if buf[0] != '(' {
		end = buf[0]
	}
	i := bytes.IndexByte(buf[1:], end)
	if i < 0 {
		if len(buf) > MaxFrame {
			return 0, protocol.ErrFrameTooLarge
		}
		return 0, protocol.ErrNeedMore
	}
	if i+2 > MaxFrame {
		// upstream BaseFrameDecoder throws TooLongFrameException once more than
		// MaxFrame bytes are buffered without a frame; rejecting longer frames
		// outright keeps the result independent of TCP segmentation.
		return 0, protocol.ErrFrameTooLarge
	}
	return i + 2, nil
}

// unescape ports the Jt808FrameDecoder output transformation over one
// complete binary frame (first byte is the delimiter). Unknown escape pairs
// are dropped, like upstream. The result is never longer than frame.
func unescape(frame []byte) []byte {
	if len(frame) == 0 || (frame[0] != delimStandard && frame[0] != delimAlternative) {
		return frame
	}
	alternative := frame[0] == delimAlternative
	out := make([]byte, 0, len(frame))
	for i := 0; i < len(frame); i++ {
		b := frame[i]
		switch {
		case alternative && (b == 0xe6 || b == 0x3e):
			if i+1 >= len(frame) {
				return out // upstream readUnsignedByte would throw; drop the dangling escape
			}
			i++
			ext := frame[i]
			switch {
			case b == 0xe6 && ext == 0x01:
				out = append(out, 0xe6)
			case b == 0xe6 && ext == 0x02:
				out = append(out, 0xe7)
			case b == 0x3e && ext == 0x01:
				out = append(out, 0x3e)
			case b == 0x3e && ext == 0x02:
				out = append(out, 0x3d)
			}
		case !alternative && b == 0x7d:
			if i+1 >= len(frame) {
				return out
			}
			i++
			switch frame[i] {
			case 0x01:
				out = append(out, 0x7d)
			case 0x02:
				out = append(out, 0x7e)
			}
		default:
			out = append(out, b)
		}
	}
	return out
}

// escape ports Jt808FrameEncoder.encode. The output is at most twice the
// input length.
func escape(msg []byte) []byte {
	if len(msg) == 0 {
		return msg
	}
	alternative := msg[0] == delimAlternative
	out := make([]byte, 0, len(msg)+8)
	for i, b := range msg {
		last := i == len(msg)-1
		switch {
		case alternative && (b == 0xe6 || b == 0x3d || b == 0x3e):
			if b == 0xe6 {
				out = append(out, 0xe6)
			} else {
				out = append(out, 0x3e)
			}
			if b == 0x3d {
				out = append(out, 0x02)
			} else {
				out = append(out, 0x01)
			}
		case alternative && b == 0xe7 && i != 0 && !last:
			out = append(out, 0xe6, 0x02)
		case !alternative && b == 0x7d:
			out = append(out, 0x7d, 0x01)
		case !alternative && b == 0x7e && i != 0 && !last:
			out = append(out, 0x7d, 0x02)
		default:
			out = append(out, b)
		}
	}
	return out
}
