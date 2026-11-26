package naviset

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.NavisetFrameDecoder@45ae7321.

import (
	"fmt"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupb"
)

// Frame implements protocol.Adapter: length = 2 + (LE16 & 0x0FFF) + 2.
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	if len(buf) < 2 {
		return 0, protocol.ErrNeedMore
	}
	length := 2 + (int(buf[0])|int(buf[1])<<8)&0x0FFF + 2
	if len(buf) >= length {
		return length, nil
	}
	return 0, protocol.ErrNeedMore
}

// Decode implements protocol.Adapter.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	return decode(frame, s)
}

// Encode implements protocol.Adapter: only the BaseProtocol custom
// fallback (hex data) exists upstream.
func (a *Adapter) Encode(cmd protocol.Command, _ *protocol.Session) ([]byte, error) {
	if cmd.Type != protocol.CommandCustom {
		return nil, fmt.Errorf("%w: naviset %q", protocol.ErrUnsupportedCommand, cmd.Type)
	}
	b, err := groupb.CustomHex(cmd)
	if err != nil {
		return nil, err
	}
	if len(b) > MaxFrame {
		return nil, fmt.Errorf("%w: naviset command longer than %d bytes", protocol.ErrFrameTooLarge, MaxFrame)
	}
	return b, nil
}
