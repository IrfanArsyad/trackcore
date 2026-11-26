package groupc

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.helper.BcdUtil@45ae7321.

import "trackcore/internal/protocol/binary"

// BcdInt is BcdUtil.readInteger(buf, digits): digits/2 bytes are consumed;
// an odd final digit is the high nibble of the next byte, which is peeked
// (not consumed). Underflow is recorded in the reader.
func BcdInt(r *binary.Reader, digits int) int {
	result := 0
	for i := 0; i < digits/2; i++ {
		b := int(r.U8())
		result = result*10 + b>>4
		result = result*10 + b&0x0f
	}
	if digits%2 != 0 {
		b := int(r.PeekU8())
		result = result*10 + b>>4
	}
	return result
}

// BcdCoordinate is BcdUtil.readCoordinate(buf).
func BcdCoordinate(r *binary.Reader) float64 {
	b1, b2, b3, b4 := int(r.U8()), int(r.U8()), int(r.U8()), int(r.U8())
	value := float64((b2&0xf)*10 + (b3 >> 4))
	value += float64(((b3&0xf)*10+(b4>>4))*10+(b4&0xf)) / 1000.0
	value /= 60
	value += float64(((b1>>4&0x7)*10+(b1&0xf))*10 + (b2 >> 4))
	if b1&0x80 != 0 {
		value = -value
	}
	return value
}

// BitBuffer is org.traccar.helper.BitBuffer (reading): MSB-first bit reads
// over a byte reader.
type BitBuffer struct {
	r         *binary.Reader
	readByte  int
	readCount int
}

// NewBitBuffer wraps r.
func NewBitBuffer(r *binary.Reader) *BitBuffer { return &BitBuffer{r: r} }

// ReadUnsigned reads length bits (BitBuffer.readUnsigned).
func (b *BitBuffer) ReadUnsigned(length int) int {
	result := 0
	for length > 0 {
		if b.readCount == 0 {
			b.readByte = int(b.r.U8())
			b.readCount = 8
		}
		if b.readCount >= length {
			result <<= length
			result |= b.readByte >> (b.readCount - length)
			b.readByte &= (1 << (b.readCount - length)) - 1
			b.readCount -= length
			length = 0
		} else {
			result <<= b.readCount
			result |= b.readByte
			length -= b.readCount
			b.readByte = 0
			b.readCount = 0
		}
	}
	return result
}

// ReadSigned reads a two's complement value of length bits.
func (b *BitBuffer) ReadSigned(length int) int {
	result := b.ReadUnsigned(length)
	signBit := 1 << (length - 1)
	if result&signBit == 0 {
		return result
	}
	result &= signBit - 1
	return result - signBit
}
