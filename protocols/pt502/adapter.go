package pt502

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Pt502FrameDecoder@45ae7321.

import (
	"bytes"

	"trackcore/internal/protocol"
)

const binaryHeader = 5

func isBinary(buf []byte) bool {
	return len(buf) >= binaryHeader+4 && buf[0] == 0xbf && string(buf[binaryHeader:binaryHeader+4]) == "$PHD"
}

// Frame delimits the next frame. Text frames exclude the line break, which
// is skipped before the next frame (upstream skips the CR/LF bytes buffered
// after a frame).
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	n := 0
	for n < len(buf) && (buf[n] == '\r' || buf[n] == '\n') {
		n++
	}
	if n > 0 {
		return 0, protocol.Skip(n)
	}
	if len(buf) < 10 {
		return 0, protocol.ErrNeedMore
	}
	if isBinary(buf) {
		length := int(buf[3]) | int(buf[4])<<8
		if length < binaryHeader+2 {
			return 0, protocol.ErrInvalidFrame
		}
		if length > MaxFrame {
			return 0, protocol.ErrFrameTooLarge
		}
		if len(buf) >= length {
			return length, nil
		}
		return 0, protocol.ErrNeedMore
	}
	start := 0
	if buf[0] == 0xbf {
		start = binaryHeader
	}
	index := bytes.IndexByte(buf[start:], '\r')
	if index < 0 {
		index = bytes.IndexByte(buf[start:], '\n')
	}
	if index > 0 {
		if start+index > MaxFrame {
			return 0, protocol.ErrFrameTooLarge
		}
		return start + index, nil
	}
	if index == 0 {
		// header followed directly by a line break: an empty frame that the
		// upstream decoder rejects; consume the header
		return 0, protocol.Skip(start)
	}
	return 0, protocol.ErrNeedMore
}

// payload is the frame decoder output for a frame returned by Frame.
func payload(frame []byte) []byte {
	if isBinary(frame) {
		length := int(frame[3]) | int(frame[4])<<8
		if length == len(frame) && length >= binaryHeader+2 {
			return frame[binaryHeader : length-2]
		}
		return frame[binaryHeader:]
	}
	// text frames already exclude the line break (Frame stops before it)
	if len(frame) >= binaryHeader && frame[0] == 0xbf {
		return frame[binaryHeader:]
	}
	return frame
}
