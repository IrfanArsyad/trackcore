// Package binary provides bounded, allocation-conscious byte readers and
// writers plus the bit/BCD helpers used by protocol adapters. It mirrors the
// subset of Netty ByteBuf and upstream org.traccar.helper.{BitUtil, BcdUtil,
// BufferUtil} (Traccar v6.17.0, Apache-2.0) that decoders rely on.
//
// Reader never panics: an out-of-bounds read records a sticky error, moves
// the read offset to the end (so length-driven loops terminate) and returns
// zero values. Decoders check Err() once after parsing a frame.
package binary

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"trackcore/internal/protocol"
)

// ErrUnderflow is recorded when a read exceeds the available bytes. It wraps
// protocol.ErrInvalidFrame so callers can treat it as a malformed frame.
var ErrUnderflow = fmt.Errorf("%w: buffer underflow", protocol.ErrInvalidFrame)

// ErrOffset is recorded for invalid seek/absolute offsets.
var ErrOffset = fmt.Errorf("%w: offset out of range", protocol.ErrInvalidFrame)

// Reader is a bounded cursor over a byte slice.
type Reader struct {
	buf []byte
	off int
	err error
}

// NewReader returns a reader over b (b is not copied).
func NewReader(b []byte) *Reader { return &Reader{buf: b} }

// Err returns the first error encountered (nil when all reads were in bounds).
func (r *Reader) Err() error { return r.err }

// SetErr records err when no error is recorded yet (decoder validation).
func (r *Reader) SetErr(err error) {
	if r.err == nil && err != nil {
		r.err = err
	}
}

// Len returns the total length of the underlying buffer (writerIndex).
func (r *Reader) Len() int { return len(r.buf) }

// Remaining returns the unread byte count (readableBytes).
func (r *Reader) Remaining() int { return len(r.buf) - r.off }

// Offset returns the read offset (readerIndex).
func (r *Reader) Offset() int { return r.off }

// Bytes returns the whole underlying buffer.
func (r *Reader) Bytes() []byte { return r.buf }

// Rest returns the unread bytes without consuming them.
func (r *Reader) Rest() []byte { return r.buf[r.off:] }

// Seek sets the read offset (readerIndex(i)).
func (r *Reader) Seek(off int) {
	if off < 0 || off > len(r.buf) {
		r.fail(ErrOffset)
		return
	}
	r.off = off
}

func (r *Reader) fail(err error) {
	if r.err == nil {
		r.err = err
	}
	r.off = len(r.buf)
}

// Has reports whether n more bytes can be read.
func (r *Reader) Has(n int) bool { return n >= 0 && r.Remaining() >= n }

func (r *Reader) take(n int) []byte {
	if n < 0 || r.Remaining() < n {
		r.fail(ErrUnderflow)
		return nil
	}
	b := r.buf[r.off : r.off+n]
	r.off += n
	return b
}

// Skip advances n bytes (skipBytes).
func (r *Reader) Skip(n int) { r.take(n) }

// Read returns the next n bytes without copying (readSlice).
func (r *Reader) Read(n int) []byte { return r.take(n) }

// Copy returns a copy of the next n bytes (readBytes into a new array).
func (r *Reader) Copy(n int) []byte {
	b := r.take(n)
	if b == nil {
		return nil
	}
	return append([]byte(nil), b...)
}

// Sub returns a reader over the next n bytes and advances past them.
// On underflow the sub-reader is empty and carries the error.
func (r *Reader) Sub(n int) *Reader {
	b := r.take(n)
	if b == nil {
		return &Reader{err: ErrUnderflow}
	}
	return &Reader{buf: b}
}

// U8 reads an unsigned byte.
func (r *Reader) U8() uint8 {
	b := r.take(1)
	if b == nil {
		return 0
	}
	return b[0]
}

// I8 reads a signed byte.
func (r *Reader) I8() int8 { return int8(r.U8()) }

// U16 reads a big-endian uint16.
func (r *Reader) U16() uint16 {
	b := r.take(2)
	if b == nil {
		return 0
	}
	return uint16(b[0])<<8 | uint16(b[1])
}

// U16LE reads a little-endian uint16.
func (r *Reader) U16LE() uint16 {
	b := r.take(2)
	if b == nil {
		return 0
	}
	return uint16(b[1])<<8 | uint16(b[0])
}

// I16 reads a big-endian int16.
func (r *Reader) I16() int16 { return int16(r.U16()) }

// I16LE reads a little-endian int16.
func (r *Reader) I16LE() int16 { return int16(r.U16LE()) }

// U24 reads a big-endian unsigned 24-bit value (readUnsignedMedium).
func (r *Reader) U24() uint32 {
	b := r.take(3)
	if b == nil {
		return 0
	}
	return uint32(b[0])<<16 | uint32(b[1])<<8 | uint32(b[2])
}

// U24LE reads a little-endian unsigned 24-bit value.
func (r *Reader) U24LE() uint32 {
	b := r.take(3)
	if b == nil {
		return 0
	}
	return uint32(b[2])<<16 | uint32(b[1])<<8 | uint32(b[0])
}

// I24 reads a big-endian signed 24-bit value (readMedium).
func (r *Reader) I24() int32 {
	v := r.U24()
	if v&0x800000 != 0 {
		return int32(v) - 0x1000000
	}
	return int32(v)
}

// I24LE reads a little-endian signed 24-bit value.
func (r *Reader) I24LE() int32 {
	v := r.U24LE()
	if v&0x800000 != 0 {
		return int32(v) - 0x1000000
	}
	return int32(v)
}

// U32 reads a big-endian uint32.
func (r *Reader) U32() uint32 {
	b := r.take(4)
	if b == nil {
		return 0
	}
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

// U32LE reads a little-endian uint32.
func (r *Reader) U32LE() uint32 {
	b := r.take(4)
	if b == nil {
		return 0
	}
	return uint32(b[3])<<24 | uint32(b[2])<<16 | uint32(b[1])<<8 | uint32(b[0])
}

// I32 reads a big-endian int32.
func (r *Reader) I32() int32 { return int32(r.U32()) }

// I32LE reads a little-endian int32.
func (r *Reader) I32LE() int32 { return int32(r.U32LE()) }

// U64 reads a big-endian uint64.
func (r *Reader) U64() uint64 {
	b := r.take(8)
	if b == nil {
		return 0
	}
	var v uint64
	for _, x := range b {
		v = v<<8 | uint64(x)
	}
	return v
}

// U64LE reads a little-endian uint64.
func (r *Reader) U64LE() uint64 {
	b := r.take(8)
	if b == nil {
		return 0
	}
	var v uint64
	for i := 7; i >= 0; i-- {
		v = v<<8 | uint64(b[i])
	}
	return v
}

// I64 reads a big-endian int64.
func (r *Reader) I64() int64 { return int64(r.U64()) }

// I64LE reads a little-endian int64.
func (r *Reader) I64LE() int64 { return int64(r.U64LE()) }

// F32 reads a big-endian IEEE-754 float.
func (r *Reader) F32() float32 { return math.Float32frombits(r.U32()) }

// F32LE reads a little-endian IEEE-754 float.
func (r *Reader) F32LE() float32 { return math.Float32frombits(r.U32LE()) }

// F64 reads a big-endian IEEE-754 double.
func (r *Reader) F64() float64 { return math.Float64frombits(r.U64()) }

// F64LE reads a little-endian IEEE-754 double.
func (r *Reader) F64LE() float64 { return math.Float64frombits(r.U64LE()) }

// UN reads an n-byte (1..8) big-endian unsigned integer.
func (r *Reader) UN(n int) uint64 {
	if n < 1 || n > 8 {
		r.fail(ErrOffset)
		return 0
	}
	b := r.take(n)
	var v uint64
	for _, x := range b {
		v = v<<8 | uint64(x)
	}
	return v
}

// SignedMagnitude32 reads a 32-bit sign-magnitude integer
// (BufferUtil.readSignedMagnitudeInt).
func (r *Reader) SignedMagnitude32() int32 {
	v := r.U32()
	res := int32(v & 0x7fffffff)
	if v&0x80000000 != 0 {
		return -res
	}
	return res
}

// ---------------------------------------------------------------- peeks

// GetU8 returns the byte at absolute index i without moving (getUnsignedByte).
func (r *Reader) GetU8(i int) uint8 {
	if i < 0 || i >= len(r.buf) {
		r.SetErr(ErrUnderflow)
		return 0
	}
	return r.buf[i]
}

// GetU16 returns the big-endian uint16 at absolute index i.
func (r *Reader) GetU16(i int) uint16 {
	if i < 0 || i+2 > len(r.buf) {
		r.SetErr(ErrUnderflow)
		return 0
	}
	return uint16(r.buf[i])<<8 | uint16(r.buf[i+1])
}

// GetU16LE returns the little-endian uint16 at absolute index i.
func (r *Reader) GetU16LE(i int) uint16 {
	if i < 0 || i+2 > len(r.buf) {
		r.SetErr(ErrUnderflow)
		return 0
	}
	return uint16(r.buf[i+1])<<8 | uint16(r.buf[i])
}

// GetU32 returns the big-endian uint32 at absolute index i.
func (r *Reader) GetU32(i int) uint32 {
	if i < 0 || i+4 > len(r.buf) {
		r.SetErr(ErrUnderflow)
		return 0
	}
	b := r.buf[i:]
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

// PeekU8 returns the next byte without consuming it.
func (r *Reader) PeekU8() uint8 { return r.GetU8(r.off) }

// PeekU16 returns the next big-endian uint16 without consuming it.
func (r *Reader) PeekU16() uint16 { return r.GetU16(r.off) }

// IndexOf returns the absolute index of the first b at or after the read
// offset, or -1 (ByteBuf.indexOf(readerIndex, writerIndex, b)).
func (r *Reader) IndexOf(b byte) int {
	i := bytes.IndexByte(r.buf[r.off:], b)
	if i < 0 {
		return -1
	}
	return r.off + i
}

// IndexOfIn returns the absolute index of b within [from,to), or -1.
func (r *Reader) IndexOfIn(from, to int, b byte) int {
	if from < 0 {
		from = 0
	}
	if to > len(r.buf) {
		to = len(r.buf)
	}
	if from >= to {
		return -1
	}
	i := bytes.IndexByte(r.buf[from:to], b)
	if i < 0 {
		return -1
	}
	return from + i
}

// IndexOfSeq returns the absolute index of needle at or after the read offset.
func (r *Reader) IndexOfSeq(needle []byte) int {
	i := bytes.Index(r.buf[r.off:], needle)
	if i < 0 {
		return -1
	}
	return r.off + i
}

// ---------------------------------------------------------------- text

// Hex reads n bytes as lower-case hex (ByteBufUtil.hexDump).
func (r *Reader) Hex(n int) string {
	b := r.take(n)
	if b == nil {
		return ""
	}
	return hex.EncodeToString(b)
}

// ASCII reads n bytes decoded like Java StandardCharsets.US_ASCII (bytes
// above 0x7f become U+FFFD).
func (r *Reader) ASCII(n int) string { return ASCII(r.take(n)) }

// Latin1 reads n bytes decoded as ISO-8859-1.
func (r *Reader) Latin1(n int) string { return Latin1(r.take(n)) }

// Until reads up to (not including) delim and consumes the delimiter. When
// delim is absent the rest of the buffer is returned.
func (r *Reader) Until(delim byte) []byte {
	i := bytes.IndexByte(r.buf[r.off:], delim)
	if i < 0 {
		b := r.buf[r.off:]
		r.off = len(r.buf)
		return b
	}
	b := r.buf[r.off : r.off+i]
	r.off += i + 1
	return b
}

// DecimalDigits reads byteCount bytes, each rendered as two decimal digits
// (BufferUtil.readDecimalDigits).
func (r *Reader) DecimalDigits(byteCount int) string {
	b := r.take(byteCount)
	var sb strings.Builder
	sb.Grow(len(b) * 2)
	for _, x := range b {
		sb.WriteByte('0' + x/10%10)
		sb.WriteByte('0' + x%10)
	}
	return sb.String()
}

// Printable reports whether the next n bytes contain no control characters
// other than CR/LF (BufferUtil.isPrintable).
func (r *Reader) Printable(n int) bool {
	if n > r.Remaining() {
		n = r.Remaining()
	}
	for _, b := range r.buf[r.off : r.off+n] {
		if int8(b) < 32 && b != '\r' && b != '\n' {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------- BCD

// BCD reads a packed BCD integer of digits digits (BcdUtil.readInteger):
// an odd trailing digit is taken from the high nibble of the next byte
// without consuming it.
func (r *Reader) BCD(digits int) uint64 {
	if digits < 0 || digits > 19 {
		r.fail(ErrOffset)
		return 0
	}
	var v uint64
	for i := 0; i < digits/2; i++ {
		b := r.U8()
		v = v*10 + uint64(b>>4)
		v = v*10 + uint64(b&0x0f)
	}
	if digits%2 != 0 {
		b := r.GetU8(r.off)
		v = v*10 + uint64(b>>4)
	}
	return v
}

// BCDCoordinate reads a 4-byte BCD coordinate (BcdUtil.readCoordinate).
func (r *Reader) BCDCoordinate() float64 {
	raw := r.take(4)
	if raw == nil {
		return 0
	}
	x1, x2, x3, x4 := int(raw[0]), int(raw[1]), int(raw[2]), int(raw[3])
	value := float64((x2&0xf)*10 + (x3 >> 4))
	value += float64(((x3&0xf)*10+(x4>>4))*10+(x4&0xf)) / 1000.0
	value /= 60
	value += float64(((x1>>4&0x7)*10+(x1&0xf))*10 + (x2 >> 4))
	if x1&0x80 != 0 {
		value = -value
	}
	return value
}

// ---------------------------------------------------------------- helpers

// ASCII decodes b like Java US_ASCII (non-ASCII bytes become U+FFFD).
func ASCII(b []byte) string {
	ascii := true
	for _, c := range b {
		if c >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return string(b)
	}
	var sb strings.Builder
	sb.Grow(len(b) + 8)
	for _, c := range b {
		if c >= 0x80 {
			sb.WriteRune(utf8.RuneError)
		} else {
			sb.WriteByte(c)
		}
	}
	return sb.String()
}

// Latin1 decodes b as ISO-8859-1.
func Latin1(b []byte) string {
	var sb strings.Builder
	sb.Grow(len(b))
	for _, c := range b {
		sb.WriteRune(rune(c))
	}
	return sb.String()
}

// ParseHex decodes a hex string (case-insensitive, whitespace ignored), like
// upstream DataConverter.parseHex.
func ParseHex(s string) ([]byte, error) {
	s = strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\n', '\r', '\t':
			return -1
		}
		return r
	}, s)
	if len(s)%2 != 0 {
		return nil, errors.New("binary: odd hex length")
	}
	return hex.DecodeString(s)
}

// MustHex decodes a hex literal; it panics on invalid input and is meant
// for tests and static tables only.
func MustHex(s string) []byte {
	b, err := ParseHex(s)
	if err != nil {
		panic(err)
	}
	return b
}

// ---------------------------------------------------------------- bits

// Check reports whether bit index is set (BitUtil.check).
func Check(v uint64, index int) bool {
	if index < 0 || index > 63 {
		return false
	}
	return v&(1<<uint(index)) != 0
}

// Between returns bits [from,to) of v (BitUtil.between).
func Between(v uint64, from, to int) uint64 {
	if from < 0 || to <= from || from > 63 {
		return 0
	}
	if to-from >= 64 {
		return v >> uint(from)
	}
	return (v >> uint(from)) & ((1 << uint(to-from)) - 1)
}

// From returns v >> from (BitUtil.from).
func From(v uint64, from int) uint64 {
	if from < 0 || from > 63 {
		return 0
	}
	return v >> uint(from)
}

// To returns the low to bits of v (BitUtil.to).
func To(v uint64, to int) uint64 { return Between(v, 0, to) }
