package skypatrol

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.SkypatrolProtocol@45ae7321
// (pipeline frame decoder; the protocol declares no commands, so Encode
// rejects every command type).

import (
	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// Frame treats the buffer as one datagram (UDP only).
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	if len(buf) == 0 {
		return 0, protocol.ErrNeedMore
	}
	if len(buf) > MaxFrame {
		return 0, protocol.ErrFrameTooLarge
	}
	return len(buf), nil
}

// Encode: Skypatrol declares no commands upstream.
func (a *Adapter) Encode(cmd protocol.Command, _ *protocol.Session) ([]byte, error) {
	return nil, groupc.Unsupported(cmd)
}
