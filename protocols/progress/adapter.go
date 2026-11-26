package progress

// Frame ports the ProgressProtocol pipeline frame decoder
// LengthFieldBasedFrameDecoder(LITTLE_ENDIAN, MAX_FRAME_LENGTH, 2, 2, 4, 0,
// true) (Traccar v6.17.0, Apache-2.0, ProgressProtocol@45ae7321): frame =
// type(2) + length(2, LE) + length bytes + crc(4). Encode ports the
// BaseProtocol.sendDataCommand custom-command fallback (hex data).

import (
	"fmt"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
	"trackcore/protocols/internal/groupb"
)

var lengthSpec = framing.LengthSpec{Offset: 2, Size: 2, LittleEndian: true, Adjust: 4, Max: MaxFrame}

// Frame implements protocol.Adapter.
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	return framing.LengthField(buf, lengthSpec)
}

// Decode implements protocol.Adapter.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	return decode(frame, s)
}

// Encode implements protocol.Adapter: only "custom" (hex data) is supported,
// like upstream where ProgressProtocol declares no data commands.
func (a *Adapter) Encode(cmd protocol.Command, _ *protocol.Session) ([]byte, error) {
	if cmd.Type != protocol.CommandCustom {
		return nil, fmt.Errorf("%w: progress %q", protocol.ErrUnsupportedCommand, cmd.Type)
	}
	b, err := groupb.CustomHex(cmd)
	if err != nil {
		return nil, err
	}
	if len(b) > MaxFrame {
		return nil, fmt.Errorf("%w: progress command longer than %d bytes", protocol.ErrFrameTooLarge, MaxFrame)
	}
	return b, nil
}
