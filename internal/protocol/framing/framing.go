// Package framing implements the stream framing strategies used by protocol
// adapters (length-field, delimiter, fixed-length and escape/marker based)
// with maximum-length checks performed before any allocation, plus Next,
// the bounded driver used by the gateway and fixture runner.
//
// Semantics follow protocol.Adapter.Frame: a helper returns the length of
// the first complete frame at the start of buf, protocol.ErrNeedMore when
// more bytes are required, protocol.ErrFrameTooLarge when the declared or
// observed length exceeds the bound, or protocol.ErrInvalidFrame when the
// stream cannot be a frame. The Netty equivalents referenced in upstream
// Traccar (v6.17.0) are LengthFieldBasedFrameDecoder,
// DelimiterBasedFrameDecoder, FixedLengthFrameDecoder and the per-protocol
// escape decoders.
package framing

import (
	"bytes"
	"errors"
	"fmt"

	"trackcore/internal/protocol"
)

// LengthSpec describes a length-prefixed frame:
//
//	frame = buf[0 : Offset+Size+value+Adjust]
//
// where value is the unsigned integer at buf[Offset:Offset+Size]. This is
// Netty's LengthFieldBasedFrameDecoder(max, Offset, Size, Adjust, 0).
type LengthSpec struct {
	Offset       int
	Size         int // 1, 2, 3, 4 or 8 bytes
	LittleEndian bool
	Adjust       int
	// Min is the minimum valid total frame length (0 = Offset+Size).
	Min int
	// Max is the maximum total frame length (required, > 0).
	Max int
}

// LengthField frames buf according to spec.
func LengthField(buf []byte, spec LengthSpec) (int, error) {
	if spec.Size < 1 || spec.Size > 8 || spec.Offset < 0 || spec.Max <= 0 {
		return 0, fmt.Errorf("%w: invalid length spec", protocol.ErrInvalidFrame)
	}
	hdr := spec.Offset + spec.Size
	if len(buf) < hdr {
		return 0, protocol.ErrNeedMore
	}
	var v uint64
	field := buf[spec.Offset:hdr]
	if spec.LittleEndian {
		for i := len(field) - 1; i >= 0; i-- {
			v = v<<8 | uint64(field[i])
		}
	} else {
		for _, b := range field {
			v = v<<8 | uint64(b)
		}
	}
	if v > uint64(spec.Max) {
		return 0, protocol.ErrFrameTooLarge
	}
	total := hdr + int(v) + spec.Adjust
	min := spec.Min
	if min < hdr {
		min = hdr
	}
	if total < min {
		return 0, fmt.Errorf("%w: length %d below minimum %d", protocol.ErrInvalidFrame, total, min)
	}
	if total > spec.Max {
		return 0, protocol.ErrFrameTooLarge
	}
	if len(buf) < total {
		return 0, protocol.ErrNeedMore
	}
	return total, nil
}

// Delimited returns the length of the first frame terminated by delim
// (including the delimiter). When no delimiter is present within max bytes
// it reports ErrFrameTooLarge; otherwise ErrNeedMore.
func Delimited(buf []byte, delim []byte, max int) (int, error) {
	return DelimitedAny(buf, [][]byte{delim}, max)
}

// DelimitedAny is Delimited with several candidate delimiters; the earliest
// match wins (DelimiterBasedFrameDecoder semantics).
func DelimitedAny(buf []byte, delims [][]byte, max int) (int, error) {
	if max <= 0 || len(delims) == 0 {
		return 0, fmt.Errorf("%w: invalid delimiter spec", protocol.ErrInvalidFrame)
	}
	window := buf
	longest := 0
	for _, d := range delims {
		if len(d) > longest {
			longest = len(d)
		}
	}
	if limit := max + longest; len(window) > limit {
		window = window[:limit]
	}
	best, bestLen := -1, 0
	for _, d := range delims {
		if len(d) == 0 {
			continue
		}
		if i := bytes.Index(window, d); i >= 0 && (best < 0 || i < best) {
			best, bestLen = i, len(d)
		}
	}
	if best >= 0 {
		if best > max {
			return 0, protocol.ErrFrameTooLarge
		}
		return best + bestLen, nil
	}
	if len(buf) > max {
		return 0, protocol.ErrFrameTooLarge
	}
	return 0, protocol.ErrNeedMore
}

// Fixed frames exactly n bytes.
func Fixed(buf []byte, n int) (int, error) {
	if n <= 0 {
		return 0, fmt.Errorf("%w: invalid fixed length", protocol.ErrInvalidFrame)
	}
	if len(buf) < n {
		return 0, protocol.ErrNeedMore
	}
	return n, nil
}

// Marked frames data enclosed between a start and end marker byte, e.g.
// 0x7E...0x7E (JT808) or '['...']' (Watch). Leading bytes before the first
// start marker are reported as a skip (protocol.SkipError). The returned
// length includes both markers.
func Marked(buf []byte, start, end byte, max int) (int, error) {
	if len(buf) == 0 {
		return 0, protocol.ErrNeedMore
	}
	if buf[0] != start {
		i := bytes.IndexByte(buf, start)
		if i < 0 {
			return 0, protocol.Skip(len(buf))
		}
		return 0, protocol.Skip(i)
	}
	window := buf[1:]
	if len(window) > max {
		window = window[:max]
	}
	i := bytes.IndexByte(window, end)
	if i < 0 {
		if len(buf) > max {
			return 0, protocol.ErrFrameTooLarge
		}
		return 0, protocol.ErrNeedMore
	}
	n := i + 2
	if n > max {
		return 0, protocol.ErrFrameTooLarge
	}
	return n, nil
}

// Unescape reverses byte stuffing: every esc byte followed by k is replaced
// by table[k]. Unknown sequences or a trailing escape are invalid. The output
// is never longer than the input.
func Unescape(b []byte, esc byte, table map[byte]byte) ([]byte, error) {
	if bytes.IndexByte(b, esc) < 0 {
		return b, nil
	}
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		c := b[i]
		if c != esc {
			out = append(out, c)
			continue
		}
		if i+1 >= len(b) {
			return nil, fmt.Errorf("%w: trailing escape", protocol.ErrInvalidFrame)
		}
		v, ok := table[b[i+1]]
		if !ok {
			return nil, fmt.Errorf("%w: invalid escape 0x%02x", protocol.ErrInvalidFrame, b[i+1])
		}
		out = append(out, v)
		i++
	}
	return out, nil
}

// Escape applies byte stuffing: each byte present as a value in table is
// written as esc followed by its key. Output is bounded by max.
func Escape(b []byte, esc byte, table map[byte]byte, max int) ([]byte, error) {
	rev := make(map[byte]byte, len(table))
	for k, v := range table {
		rev[v] = k
	}
	out := make([]byte, 0, len(b)+4)
	for _, c := range b {
		if k, ok := rev[c]; ok {
			out = append(out, esc, k)
		} else {
			out = append(out, c)
		}
		if max > 0 && len(out) > max {
			return nil, protocol.ErrFrameTooLarge
		}
	}
	return out, nil
}

// ---------------------------------------------------------------- driver

// ErrFrameLength is returned by Next when an adapter returns a length that
// is outside (0, len(buf)].
var ErrFrameLength = errors.New("framing: adapter returned invalid frame length")

// Next asks the adapter for the next frame in buf, enforcing max (the
// gateway's maxFrameBytes, the adapter manifest MaxFrame, whichever is
// smaller when both are set). It returns (n, 0, nil) for a frame of n bytes,
// (0, k, nil) when the adapter asks to skip k bytes, or an error:
// protocol.ErrNeedMore (wait for more data, unless len(buf) >= max in which
// case ErrFrameTooLarge), ErrFrameTooLarge or ErrInvalidFrame (fatal for
// the stream). Panics inside the adapter are converted to ErrInvalidFrame.
func Next(a protocol.Adapter, buf []byte, s *protocol.Session, max int) (n, skip int, err error) {
	if mf := a.Manifest().MaxFrame; mf > 0 && (max <= 0 || mf < max) {
		max = mf
	}
	defer func() {
		if p := recover(); p != nil {
			n, skip, err = 0, 0, fmt.Errorf("%w: adapter frame panic: %v", protocol.ErrInvalidFrame, p)
		}
	}()
	if len(buf) == 0 {
		return 0, 0, protocol.ErrNeedMore
	}
	n, err = a.Frame(buf, s)
	var se *protocol.SkipError
	switch {
	case errors.As(err, &se):
		if se.N <= 0 || se.N > len(buf) {
			return 0, 0, fmt.Errorf("%w: invalid skip %d", protocol.ErrInvalidFrame, se.N)
		}
		return 0, se.N, nil
	case errors.Is(err, protocol.ErrNeedMore):
		if max > 0 && len(buf) >= max {
			return 0, 0, protocol.ErrFrameTooLarge
		}
		return 0, 0, protocol.ErrNeedMore
	case err != nil:
		return 0, 0, err
	}
	if n <= 0 || n > len(buf) {
		return 0, 0, fmt.Errorf("%w: %w (%d of %d)", protocol.ErrInvalidFrame, ErrFrameLength, n, len(buf))
	}
	if max > 0 && n > max {
		return 0, 0, protocol.ErrFrameTooLarge
	}
	return n, 0, nil
}

// Split frames all complete frames in buf (fixture runner / simulator use).
// It returns the frames (sub-slices of buf), the number of bytes consumed
// (frames plus skips) and the terminal error (nil or ErrNeedMore when the
// remainder is an incomplete frame).
func Split(a protocol.Adapter, buf []byte, s *protocol.Session, max int) (frames [][]byte, consumed int, err error) {
	for consumed < len(buf) {
		n, skip, e := Next(a, buf[consumed:], s, max)
		if e != nil {
			return frames, consumed, e
		}
		if skip > 0 {
			consumed += skip
			continue
		}
		frames = append(frames, buf[consumed:consumed+n])
		consumed += n
	}
	return frames, consumed, nil
}
