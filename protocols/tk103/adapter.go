package tk103

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Tk103FrameDecoder@45ae7321.

import (
	"bytes"

	"trackcore/internal/protocol"
)

// Frame returns the next "(" ... ")" frame. A ")" ends the frame only when
// an even number of "$" precede it since the "(" (free-text blocks are
// enclosed in "$").
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	if len(buf) < 2 {
		return 0, protocol.ErrNeedMore
	}
	start := bytes.IndexByte(buf, '(')
	if start < 0 {
		return 0, protocol.Skip(len(buf)) // buf.clear()
	}
	if start > 0 {
		return 0, protocol.Skip(start)
	}
	dollars := 0
	from := 0
	for {
		end := bytes.IndexByte(buf[from:], ')')
		if end < 0 {
			break
		}
		end += from
		dollars += bytes.Count(buf[from:end], []byte{'$'})
		if dollars%2 == 0 {
			if end+1 > MaxFrame {
				return 0, protocol.ErrFrameTooLarge
			}
			return end + 1, nil
		}
		from = end + 1
	}
	if len(buf) > discardThreshold {
		if next := bytes.IndexByte(buf[1:], '('); next >= 0 {
			return 0, protocol.Skip(next + 1)
		}
		return 0, protocol.Skip(len(buf))
	}
	return 0, protocol.ErrNeedMore
}
