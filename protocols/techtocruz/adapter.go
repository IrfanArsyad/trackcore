package techtocruz

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.TechtoCruzFrameDecoder@45ae7321.

import (
	"bytes"
	"fmt"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// Frame returns 3 + the decimal length between offset 3 and the first ','.
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	if len(buf) <= 3 {
		return 0, protocol.ErrNeedMore
	}
	end := bytes.IndexByte(buf[3:], ',')
	if end < 0 {
		return 0, protocol.ErrNeedMore
	}
	n, err := groupc.ParseJavaInt(string(buf[3:3+end]), 10)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%w: techtocruz length %q", protocol.ErrInvalidFrame, buf[3:3+end])
	}
	length := 3 + n
	if length > MaxFrame {
		return 0, protocol.ErrFrameTooLarge
	}
	if len(buf) < length {
		return 0, protocol.ErrNeedMore
	}
	return length, nil
}

// Encode: TechtoCruz declares no commands upstream.
func (a *Adapter) Encode(cmd protocol.Command, _ *protocol.Session) ([]byte, error) {
	return nil, groupc.Unsupported(cmd)
}
