// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.GalileoFrameDecoder@45ae7321
// (modification: declared lengths beyond MaxFrame are rejected before buffering).

package galileo

import (
	"trackcore/internal/protocol"
)

// messageMinimumLength is GalileoFrameDecoder.MESSAGE_MINIMUM_LENGTH.
const messageMinimumLength = 6

// Frame implements protocol.Adapter (GalileoFrameDecoder.decode): an Iridium
// SBD packet (0x01, BE length, IEI 0x01001c) spans 3 + length bytes; any
// other packet spans 5 + (LE length & 0x7fff) bytes (header, length,
// payload, checksum).
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	return frameLength(buf)
}

func frameLength(buf []byte) (int, error) {
	if len(buf) < messageMinimumLength {
		return 0, protocol.ErrNeedMore
	}
	var length int
	if isIridium(buf) {
		length = 3 + (int(buf[1])<<8 | int(buf[2]))
	} else {
		length = 5 + ((int(buf[1]) | int(buf[2])<<8) & 0x7fff)
	}
	if length > MaxFrame {
		return 0, protocol.ErrFrameTooLarge
	}
	if len(buf) < length {
		return 0, protocol.ErrNeedMore
	}
	return length, nil
}

// isIridium reports the Iridium SBD header: 0x01 followed (after the
// length) by the MO header IEI 0x01, length 0x001c.
func isIridium(b []byte) bool {
	return len(b) >= 6 && b[0] == 0x01 && b[3] == 0x01 && b[4] == 0x00 && b[5] == 0x1c
}
