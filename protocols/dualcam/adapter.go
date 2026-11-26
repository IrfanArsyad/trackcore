package dualcam

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.DualcamFrameDecoder@45ae7321.
// Modification: declared lengths above MaxFrame are rejected before any
// buffering (upstream throws TooLongFrameException only once more than
// 32 KiB are buffered without a complete frame).

import (
	"fmt"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupb"
)

const messageMinimumLength = 4

// Frame implements protocol.Adapter (DualcamFrameDecoder.decode): INIT
// frames (type 0) are 16 bytes, every other frame is 4 + the 16-bit length
// at offset 2.
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	if len(buf) < messageMinimumLength {
		return 0, protocol.ErrNeedMore
	}
	length := 16
	if buf[0] != 0 || buf[1] != 0 {
		length = 4 + (int(buf[2])<<8 | int(buf[3]))
	}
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
	return nil, fmt.Errorf("%w: dualcam %q", protocol.ErrUnsupportedCommand, cmd.Type)
}
