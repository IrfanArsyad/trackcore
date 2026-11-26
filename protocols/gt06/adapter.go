package gt06

import (
	"bytes"

	"trackcore/internal/protocol"
)

// Frame ports upstream Gt06FrameDecoder.decode: a frame is
// 0x7878 len(1) ... 0x0d0a or 0x7979 len(2) ... 0x0d0a. When the declared
// length does not end in CRLF the decoder falls back to the first CRLF
// (upstream behaviour for devices with wrong length fields, e.g. login
// frames whose length counts more bytes than are sent).
//
// Fragmentation hardening (TrackCore): while fewer bytes than the declared
// length are buffered, upstream would cut at any CRLF inside the partial
// data, splitting a fragmented frame whose payload contains 0x0d0a. Here the
// CRLF fallback is used before the declared length is reached only when the
// buffered data itself ends in CRLF (a device write ended there) and fewer
// than 6 declared bytes are missing (devices that over-count the length by a
// few bytes, e.g. the upstream Gt06FrameDecoderTest login vector); otherwise
// more data is awaited. Frames that over-declare by 6 or more bytes are
// delivered once more data (the next message) arrives. On complete buffers the result is identical to
// upstream. Buffered data is bounded by MaxFrame (32 KiB, upstream
// MAX_FRAME_LENGTH_LARGE): framing.Next reports ErrFrameTooLarge once that
// much data is buffered without a complete frame, before any allocation.
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	return frameLength(buf)
}

func frameLength(buf []byte) (int, error) {
	if len(buf) >= 2 && !isHeader(buf) {
		// TrackCore resync: upstream treats any non-0x7878 header as 0x7979 and
		// decodes noise as a frame; here noise before the next header is skipped.
		for i := 1; i+1 < len(buf); i++ {
			if isHeader(buf[i:]) {
				return 0, protocol.Skip(i)
			}
		}
		if last := buf[len(buf)-1]; last == 0x78 || last == 0x79 {
			return 0, protocol.Skip(len(buf) - 1)
		}
		return 0, protocol.Skip(len(buf))
	}
	if len(buf) < 5 {
		return 0, protocol.ErrNeedMore
	}
	length := 2 + 2 // head and tail
	if buf[0] == 0x78 {
		length += 1 + int(buf[2])
	} else {
		length += 2 + (int(buf[2])<<8 | int(buf[3]))
	}
	if len(buf) >= length && buf[length-2] == 0x0d && buf[length-1] == 0x0a {
		return length, nil
	}
	if len(buf) < length && length <= MaxFrame {
		// A genuine frame still needs at least index(2)+crc(2)+CRLF(2) after an
		// embedded CRLF, so an early CRLF cut is only plausible when the
		// buffered data ends in CRLF and fewer than 6 declared bytes are missing.
		endsCRLF := buf[len(buf)-2] == 0x0d && buf[len(buf)-1] == 0x0a
		if !endsCRLF || length-len(buf) >= 6 {
			return 0, protocol.ErrNeedMore
		}
	}
	if n := firstCRLF(buf); n > 0 {
		return n, nil
	}
	return 0, protocol.ErrNeedMore
}

func isHeader(b []byte) bool {
	return (b[0] == 0x78 && b[1] == 0x78) || (b[0] == 0x79 && b[1] == 0x79)
}

// firstCRLF returns the length of buf up to and including the first CRLF
// whose CR is not at index 0 (upstream "endIndex > 0" loop), or 0.
func firstCRLF(buf []byte) int {
	end := -1
	for {
		i := bytes.IndexByte(buf[end+1:], 0x0d)
		if i < 0 {
			return 0
		}
		end = end + 1 + i
		if end <= 0 {
			return 0
		}
		if len(buf) > end+1 && buf[end+1] == 0x0a {
			return end + 2
		}
	}
}
