package apel

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.ApelProtocol@45ae7321
// (pipeline frame decoder; the protocol declares no commands, so Encode
// rejects every command type).

import (
	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
	"trackcore/protocols/internal/groupc"
)

var spec = framing.LengthSpec{Offset: 2, Size: 2, LittleEndian: true, Adjust: 4, Max: MaxFrame}

// Frame is LengthFieldBasedFrameDecoder(LITTLE_ENDIAN, MAX_FRAME_LENGTH, 2, 2, 4, 0).
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	return framing.LengthField(buf, spec)
}

// Encode: Apel declares no commands upstream.
func (a *Adapter) Encode(cmd protocol.Command, _ *protocol.Session) ([]byte, error) {
	return nil, groupc.Unsupported(cmd)
}
