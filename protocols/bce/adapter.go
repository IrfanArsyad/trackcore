package bce

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.BceFrameDecoder@45ae7321.
//
// Material modifications: the 7-byte connection preamble is skipped only
// when it is the "#BCE#\r\n" handshake (upstream skips the first 7 bytes of
// every connection unconditionally, corrupting a connection that starts with
// data); a declared block chain longer than MaxFrame is rejected before more
// data is buffered (upstream is unbounded).

import (
	"bytes"

	"trackcore/internal/protocol"
)

// handshake is the connection preamble (BceFrameDecoder.HANDSHAKE_LENGTH).
var handshake = []byte("#BCE#\r\n")

// headerDone is the Session.Values key recording that the preamble was
// handled (BceFrameDecoder.header == false).
const headerDone = "bce.headerDone"

// Frame implements protocol.Adapter (BceFrameDecoder.decode). A frame is
// IMEI(8) followed by one or more blocks length(2, LE) data(length), ended
// by a sum8 checksum over everything before it. Like upstream, the block
// chain is extended until the byte after a block equals the running
// checksum.
func (a *Adapter) Frame(buf []byte, s *protocol.Session) (int, error) {
	if s != nil {
		if v, _ := s.Value(headerDone); v != true {
			n := len(buf)
			if n > len(handshake) {
				n = len(handshake)
			}
			if bytes.Equal(buf[:n], handshake[:n]) {
				if n < len(handshake) {
					return 0, protocol.ErrNeedMore
				}
				s.SetValue(headerDone, true)
				return 0, protocol.Skip(len(handshake))
			}
			s.SetValue(headerDone, true)
		}
	}
	return frameLength(buf)
}

func frameLength(buf []byte) (int, error) {
	end := 8 // IMEI
	for len(buf) >= end+2+1+1+1 {
		end += int(buf[end]) | int(buf[end+1])<<8
		end += 2
		if end+1 > MaxFrame {
			return 0, protocol.ErrFrameTooLarge
		}
		if len(buf) > end && sum8(buf[:end]) == buf[end] {
			return end + 1, nil
		}
	}
	return 0, protocol.ErrNeedMore
}

// sum8 is the byte-wise additive checksum (BceFrameDecoder.checksum,
// Checksum.sum).
func sum8(b []byte) byte {
	var r byte
	for _, c := range b {
		r += c
	}
	return r
}
