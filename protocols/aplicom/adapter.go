package aplicom

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.AplicomFrameDecoder@45ae7321.
// Modification: the "alive" decimal digits upstream consumes before a frame
// are reported as protocol.Skip so the gateway discards them.

import (
	"fmt"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupb"
)

// Frame implements protocol.Adapter (AplicomFrameDecoder.decode).
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	i := 0
	for i < len(buf) && buf[i] >= '0' && buf[i] <= '9' {
		i++
	}
	if i > 0 {
		return 0, protocol.Skip(i) // alive message
	}
	if len(buf) < 11 {
		return 0, protocol.ErrNeedMore
	}
	version := buf[1]
	offset := 1 + 1 + 3
	if version&0x80 != 0 {
		offset += 4
	}
	length := int(buf[offset])<<8 | int(buf[offset+1])
	offset += 2
	if version&0x40 != 0 {
		offset += 3
	}
	length += offset
	if length > MaxFrame {
		return 0, protocol.ErrFrameTooLarge
	}
	if len(buf) >= length {
		return length, nil
	}
	return 0, protocol.ErrNeedMore
}

// Encode implements protocol.Adapter: upstream declares no data commands,
// so only the BaseProtocol custom fallback (hex payload) is supported.
func (a *Adapter) Encode(cmd protocol.Command, _ *protocol.Session) ([]byte, error) {
	if cmd.Type == protocol.CommandCustom {
		return groupb.CustomHex(cmd)
	}
	return nil, fmt.Errorf("%w: aplicom %q", protocol.ErrUnsupportedCommand, cmd.Type)
}
