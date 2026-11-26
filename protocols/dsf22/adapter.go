package dsf22

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Dsf22FrameDecoder@45ae7321.

import (
	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// Frame returns 5 + count * 16 once at least 21 bytes are buffered.
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	if len(buf) < 21 {
		return 0, protocol.ErrNeedMore
	}
	length := 2 + 2 + 1 + int(buf[4])*recordSize
	if len(buf) >= length {
		return length, nil
	}
	return 0, protocol.ErrNeedMore
}

// Encode: DSF22 declares no commands upstream.
func (a *Adapter) Encode(cmd protocol.Command, _ *protocol.Session) ([]byte, error) {
	return nil, groupc.Unsupported(cmd)
}
