package binary

import (
	"encoding/hex"
	"fmt"
	"math"

	"trackcore/internal/protocol"
)

// ErrOverflow is recorded when a Writer would exceed its bound. It wraps
// protocol.ErrFrameTooLarge.
var ErrOverflow = fmt.Errorf("%w: writer bound exceeded", protocol.ErrFrameTooLarge)

// Writer builds a bounded output frame (responses, encoded commands). Like
// Reader it records a sticky error instead of panicking.
type Writer struct {
	buf []byte
	max int
	err error
}

// DefaultMaxWrite bounds writers created with max <= 0.
const DefaultMaxWrite = 64 << 10

// NewWriter returns a writer that refuses to grow beyond max bytes.
func NewWriter(max int) *Writer {
	if max <= 0 {
		max = DefaultMaxWrite
	}
	c := 64
	if c > max {
		c = max
	}
	return &Writer{buf: make([]byte, 0, c), max: max}
}

// Err returns the first error.
func (w *Writer) Err() error { return w.err }

// Len returns the written length (writerIndex).
func (w *Writer) Len() int { return len(w.buf) }

// Bytes returns the written bytes (valid until the next write).
func (w *Writer) Bytes() []byte { return w.buf }

// Result returns the bytes or the recorded error.
func (w *Writer) Result() ([]byte, error) {
	if w.err != nil {
		return nil, w.err
	}
	return w.buf, nil
}

func (w *Writer) grow(n int) bool {
	if w.err != nil {
		return false
	}
	if n < 0 || len(w.buf)+n > w.max {
		w.err = ErrOverflow
		return false
	}
	return true
}

// Write appends raw bytes.
func (w *Writer) Write(b []byte) {
	if w.grow(len(b)) {
		w.buf = append(w.buf, b...)
	}
}

// String appends the bytes of s.
func (w *Writer) String(s string) {
	if w.grow(len(s)) {
		w.buf = append(w.buf, s...)
	}
}

// Hex appends a decoded hex literal; invalid hex records an error.
func (w *Writer) Hex(s string) {
	b, err := hex.DecodeString(s)
	if err != nil {
		if w.err == nil {
			w.err = fmt.Errorf("binary: writer hex: %w", err)
		}
		return
	}
	w.Write(b)
}

// Zero appends n zero bytes (writeZero).
func (w *Writer) Zero(n int) {
	if w.grow(n) {
		for i := 0; i < n; i++ {
			w.buf = append(w.buf, 0)
		}
	}
}

// U8 appends a byte.
func (w *Writer) U8(v uint8) {
	if w.grow(1) {
		w.buf = append(w.buf, v)
	}
}

// U16 appends big-endian.
func (w *Writer) U16(v uint16) {
	if w.grow(2) {
		w.buf = append(w.buf, byte(v>>8), byte(v))
	}
}

// U16LE appends little-endian.
func (w *Writer) U16LE(v uint16) {
	if w.grow(2) {
		w.buf = append(w.buf, byte(v), byte(v>>8))
	}
}

// U24 appends a big-endian 24-bit value (writeMedium).
func (w *Writer) U24(v uint32) {
	if w.grow(3) {
		w.buf = append(w.buf, byte(v>>16), byte(v>>8), byte(v))
	}
}

// U32 appends big-endian.
func (w *Writer) U32(v uint32) {
	if w.grow(4) {
		w.buf = append(w.buf, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
	}
}

// U32LE appends little-endian.
func (w *Writer) U32LE(v uint32) {
	if w.grow(4) {
		w.buf = append(w.buf, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
	}
}

// U64 appends big-endian.
func (w *Writer) U64(v uint64) {
	if w.grow(8) {
		for i := 7; i >= 0; i-- {
			w.buf = append(w.buf, byte(v>>(uint(i)*8)))
		}
	}
}

// U64LE appends little-endian.
func (w *Writer) U64LE(v uint64) {
	if w.grow(8) {
		for i := 0; i < 8; i++ {
			w.buf = append(w.buf, byte(v>>(uint(i)*8)))
		}
	}
}

// I8 appends a signed byte.
func (w *Writer) I8(v int8) { w.U8(uint8(v)) }

// I16 appends a big-endian int16.
func (w *Writer) I16(v int16) { w.U16(uint16(v)) }

// I32 appends a big-endian int32.
func (w *Writer) I32(v int32) { w.U32(uint32(v)) }

// I64 appends a big-endian int64.
func (w *Writer) I64(v int64) { w.U64(uint64(v)) }

// F32 appends a big-endian float.
func (w *Writer) F32(v float32) { w.U32(math.Float32bits(v)) }

// F64 appends a big-endian double.
func (w *Writer) F64(v float64) { w.U64(math.Float64bits(v)) }

// BCD appends v as packed BCD with digits digits (even counts only).
func (w *Writer) BCD(v uint64, digits int) {
	if digits <= 0 || digits%2 != 0 || digits > 20 {
		if w.err == nil {
			w.err = fmt.Errorf("binary: invalid BCD digit count %d", digits)
		}
		return
	}
	out := make([]byte, digits/2)
	for i := len(out) - 1; i >= 0; i-- {
		lo := v % 10
		v /= 10
		hi := v % 10
		v /= 10
		out[i] = byte(hi<<4 | lo)
	}
	w.Write(out)
}

// SetU8 overwrites the byte at absolute offset i (setByte).
func (w *Writer) SetU8(i int, v uint8) {
	if i < 0 || i >= len(w.buf) {
		if w.err == nil {
			w.err = ErrOffset
		}
		return
	}
	w.buf[i] = v
}

// SetU16 overwrites a big-endian uint16 at absolute offset i (setShort),
// used to back-patch length fields.
func (w *Writer) SetU16(i int, v uint16) {
	if i < 0 || i+2 > len(w.buf) {
		if w.err == nil {
			w.err = ErrOffset
		}
		return
	}
	w.buf[i], w.buf[i+1] = byte(v>>8), byte(v)
}

// SetU32 overwrites a big-endian uint32 at absolute offset i.
func (w *Writer) SetU32(i int, v uint32) {
	if i < 0 || i+4 > len(w.buf) {
		if w.err == nil {
			w.err = ErrOffset
		}
		return
	}
	w.buf[i], w.buf[i+1], w.buf[i+2], w.buf[i+3] = byte(v>>24), byte(v>>16), byte(v>>8), byte(v)
}
