// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.RuptelaProtocol@45ae7321
// (Netty LengthFieldBasedFrameDecoder(MAX_FRAME_LENGTH, 0, 2, 2, 0)).

package ruptela

import (
	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
)

var lengthSpec = framing.LengthSpec{Offset: 0, Size: 2, Adjust: 2, Max: MaxFrame}

// Frame implements protocol.Adapter: a packet is a big-endian 2-byte payload
// length, the payload and a 2-byte CRC; packets longer than 1024 bytes are
// rejected like Netty's TooLongFrameException, before buffering.
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	return framing.LengthField(buf, lengthSpec)
}
