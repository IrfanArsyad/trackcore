package jt600

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Jt600FrameDecoder@45ae7321.
// The "(" frame unescaping is performed by Unescape in Decode.

import (
	"bytes"
	"fmt"

	"trackcore/internal/protocol"
)

func isLongFormat(buf []byte) bool { return buf[8] == 0 }

// Frame delimits the next frame.
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	if len(buf) < 10 {
		return 0, protocol.ErrNeedMore
	}
	switch buf[0] {
	case '$':
		off := 7
		if isLongFormat(buf) {
			off = 8
		}
		length := int(buf[off])<<8 | int(buf[off+1]) + 10
		if length <= len(buf) {
			return length, nil
		}
		return 0, protocol.ErrNeedMore
	case '(':
		if i := bytes.IndexByte(buf, 0x29); i >= 0 {
			if i+1 > MaxFrame {
				return 0, protocol.ErrFrameTooLarge
			}
			return i + 1, nil
		}
		return 0, protocol.ErrNeedMore
	}
	return 0, fmt.Errorf("%w: jt600 unknown message 0x%02x", protocol.ErrInvalidFrame, buf[0])
}

// Unescape is the Jt600FrameDecoder "(" frame transformation: "=" followed
// by 0x15, 0x14, 0x11 or 0x00 becomes "(", ")", "," or "="; "=" with any
// other byte drops both.
func Unescape(frame []byte) []byte {
	if bytes.IndexByte(frame, 0x3d) < 0 {
		return frame
	}
	out := make([]byte, 0, len(frame))
	for i := 0; i < len(frame); i++ {
		b := frame[i]
		if b != 0x3d {
			out = append(out, b)
			continue
		}
		i++
		if i >= len(frame) {
			break // upstream reads the byte after ')' is consumed only within the frame
		}
		switch frame[i] {
		case 0x15:
			out = append(out, 0x28)
		case 0x14:
			out = append(out, 0x29)
		case 0x11:
			out = append(out, 0x2c)
		case 0x00:
			out = append(out, 0x3d)
		}
	}
	return out
}
