package h02

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.H02FrameDecoder@45ae7321.

import (
	"bytes"
	"strconv"

	"trackcore/internal/protocol"
)

const (
	messageShort = 32
	messageLong  = 45
	keyLength    = "h02.messageLength"
)

func isMarker(c byte) bool { return c == '*' || c == '$' || c == 'X' }

// Frame returns the next H02 frame.
func (a *Adapter) Frame(buf []byte, s *protocol.Session) (int, error) {
	if len(buf) == 0 {
		return 0, protocol.ErrNeedMore
	}
	if !isMarker(buf[0]) {
		for i := 1; i < len(buf); i++ {
			if isMarker(buf[i]) {
				return 0, protocol.Skip(i)
			}
		}
		return 0, protocol.Skip(len(buf))
	}
	switch buf[0] {
	case '*':
		if i := bytes.IndexByte(buf, 0x23); i >= 0 {
			if i+1 > MaxFrame {
				return 0, protocol.ErrFrameTooLarge
			}
			return i + 1, nil
		}
	case '$':
		length := messageLength(s, len(buf))
		if len(buf) >= length {
			return length, nil
		}
	case 'X':
		if len(buf) >= messageShort {
			return messageShort, nil
		}
	}
	return 0, protocol.ErrNeedMore
}

// messageLength returns the per-connection binary length, fixing it on first
// use like the upstream messageLength field.
func messageLength(s *protocol.Session, buffered int) int {
	if s != nil {
		if v, ok := s.Value(keyLength); ok {
			if n, ok := v.(int); ok && n > 0 {
				return n
			}
		}
	}
	length := 0
	if s != nil {
		if n, err := strconv.Atoi(s.Option("messageLength", "")); err == nil && n > 0 && n <= MaxFrame {
			length = n
		}
	}
	if length == 0 {
		if buffered == messageLong {
			length = messageLong
		} else {
			length = messageShort
		}
	}
	if s != nil {
		s.SetValue(keyLength, length)
	}
	return length
}
