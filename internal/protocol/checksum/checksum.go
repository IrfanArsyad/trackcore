// Package checksum implements the CRC and checksum algorithms used by
// protocol adapters. The parameterised CRC engine and every preset are
// ported from upstream org.traccar.helper.Checksum (Traccar v6.17.0, commit
// 45ae7321fe56688ca26f2f5b62e6dbb7a4737562, Apache-2.0); results are
// identical to the reference for all inputs (verified by the Rocksoft
// "123456789" check values in checksum_test.go).
package checksum

import (
	"fmt"
	"strings"
)

// Algorithm is a Rocksoft-model CRC definition with a precomputed table.
type Algorithm struct {
	Name   string
	Width  int // 8, 16 or 32
	Poly   uint32
	Init   uint32
	RefIn  bool
	RefOut bool
	XorOut uint32
	table  [256]uint32
}

// New builds an algorithm; width must be 8, 16 or 32.
func New(name string, width int, poly, init uint32, refIn, refOut bool, xorOut uint32) *Algorithm {
	if width != 8 && width != 16 && width != 32 {
		panic(fmt.Sprintf("checksum: unsupported CRC width %d", width))
	}
	a := &Algorithm{Name: name, Width: width, Poly: poly, Init: init, RefIn: refIn, RefOut: refOut, XorOut: xorOut}
	top := uint32(1) << uint(width-1)
	mask := uint32(1<<uint(width) - 1)
	if width == 32 {
		mask = 0xffffffff
	}
	for i := 0; i < 256; i++ {
		crc := uint32(i) << uint(width-8)
		for j := 0; j < 8; j++ {
			if crc&top != 0 {
				crc = crc<<1 ^ poly
			} else {
				crc <<= 1
			}
		}
		a.table[i] = crc & mask
	}
	return a
}

// Presets from upstream Checksum.java.
var (
	CRC8EGTS   = New("CRC-8/EGTS", 8, 0x31, 0xFF, false, false, 0x00)
	CRC8ROHC   = New("CRC-8/ROHC", 8, 0x07, 0xFF, true, true, 0x00)
	CRC8Dallas = New("CRC-8/DALLAS", 8, 0x31, 0x00, true, true, 0x00)

	CRC16IBM        = New("CRC-16/IBM", 16, 0x8005, 0x0000, true, true, 0x0000) // a.k.a. ARC
	CRC16X25        = New("CRC-16/X25", 16, 0x1021, 0xFFFF, true, true, 0xFFFF)
	CRC16Modbus     = New("CRC-16/MODBUS", 16, 0x8005, 0xFFFF, true, true, 0x0000)
	CRC16CCITTFalse = New("CRC-16/CCITT-FALSE", 16, 0x1021, 0xFFFF, false, false, 0x0000)
	CRC16Kermit     = New("CRC-16/KERMIT", 16, 0x1021, 0x0000, true, true, 0x0000)
	CRC16XModem     = New("CRC-16/XMODEM", 16, 0x1021, 0x0000, false, false, 0x0000)

	CRC32Standard = New("CRC-32", 32, 0x04C11DB7, 0xFFFFFFFF, true, true, 0xFFFFFFFF)
	CRC32MPEG2    = New("CRC-32/MPEG-2", 32, 0x04C11DB7, 0xFFFFFFFF, false, false, 0x00000000)
)

// Aliases for readability at call sites.
var (
	CRC16ARC = CRC16IBM
)

// Presets lists all named algorithms (registry/admin discovery and tests).
func Presets() []*Algorithm {
	return []*Algorithm{CRC8EGTS, CRC8ROHC, CRC8Dallas, CRC16IBM, CRC16X25, CRC16Modbus,
		CRC16CCITTFalse, CRC16Kermit, CRC16XModem, CRC32Standard, CRC32MPEG2}
}

func reverse(v uint32, bits int) uint32 {
	var r uint32
	for i := 0; i < bits; i++ {
		r = r<<1 | v&1
		v >>= 1
	}
	return r
}

// Sum computes the CRC of data (Checksum.crc8/crc16/crc32).
func (a *Algorithm) Sum(data []byte) uint32 {
	crc := a.Init
	switch a.Width {
	case 8:
		for _, x := range data {
			b := uint32(x)
			if a.RefIn {
				b = reverse(b, 8)
			}
			crc = a.table[(crc&0xff)^b]
		}
		if a.RefOut {
			crc = reverse(crc, 8)
		}
		return (crc ^ a.XorOut) & 0xff
	case 16:
		for _, x := range data {
			b := uint32(x)
			if a.RefIn {
				b = reverse(b, 8)
			}
			crc = (crc << 8) ^ a.table[((crc>>8)&0xff)^b]
		}
		crc &= 0xffff
		if a.RefOut {
			crc = reverse(crc, 16)
		}
		return (crc ^ a.XorOut) & 0xffff
	default:
		for _, x := range data {
			b := uint32(x)
			if a.RefIn {
				b = reverse(b, 8)
			}
			crc = (crc << 8) ^ a.table[((crc>>24)&0xff)^b]
		}
		if a.RefOut {
			crc = reverse(crc, 32)
		}
		return crc ^ a.XorOut
	}
}

// Sum16 is Sum truncated to 16 bits.
func (a *Algorithm) Sum16(data []byte) uint16 { return uint16(a.Sum(data)) }

// Sum8 is Sum truncated to 8 bits.
func (a *Algorithm) Sum8(data []byte) uint8 { return uint8(a.Sum(data)) }

// XOR returns the XOR of all bytes (Checksum.xor(ByteBuffer)). Upstream
// returns a sign-extended Java int; the low byte is identical.
func XOR(data []byte) uint8 {
	var c uint8
	for _, b := range data {
		c ^= b
	}
	return c
}

// XORString is Checksum.xor(String) over US-ASCII bytes.
func XORString(s string) uint8 { return XOR([]byte(s)) }

// NMEA returns "*HH" for s (Checksum.nmea).
func NMEA(s string) string { return fmt.Sprintf("*%02X", XORString(s)) }

// Sum8Add returns the 8-bit wrapping sum of all bytes (Checksum.sum(ByteBuffer)
// low byte; identical to Modulo256).
func Sum8Add(data []byte) uint8 {
	var c uint8
	for _, b := range data {
		c += b
	}
	return c
}

// Modulo256 is Checksum.modulo256.
func Modulo256(data []byte) uint8 { return Sum8Add(data) }

// SumString is Checksum.sum(String): two upper-case hex digits of the 8-bit sum.
func SumString(s string) string { return strings.ToUpper(fmt.Sprintf("%02X", Sum8Add([]byte(s)))) }

// Luhn returns the Luhn check digit for the digits of n (Checksum.luhn),
// e.g. Luhn(35209900176148) appends to a 15-digit IMEI.
func Luhn(n int64) int64 {
	var sum int64
	remain := n
	if remain < 0 {
		remain = -remain
	}
	for i := 0; remain != 0; i++ {
		d := remain % 10
		if i%2 == 0 {
			d *= 2
			if d >= 10 {
				d = 1 + d%10
			}
		}
		sum += d
		remain /= 10
	}
	return (10 - sum%10) % 10
}

// LuhnValid reports whether the decimal string s ends with a valid Luhn digit.
func LuhnValid(s string) bool {
	if len(s) < 2 || len(s) > 18 {
		return false
	}
	var n int64
	for _, c := range s[:len(s)-1] {
		if c < '0' || c > '9' {
			return false
		}
		n = n*10 + int64(c-'0')
	}
	last := s[len(s)-1]
	return last >= '0' && last <= '9' && Luhn(n) == int64(last-'0')
}

// IP reproduces upstream Checksum.ip exactly, including its operator
// precedence in the carry fold ((sum & 0xffff) + sum) >> 16, so adapters that
// verify against devices implementing the same routine stay compatible.
// Use Internet for an RFC 1071 checksum.
func IP(data []byte) uint16 {
	var sum int32
	for _, b := range data {
		sum += int32(b)
		if uint32(sum)&0x80000000 != 0 {
			sum = (sum & 0xffff) + (sum >> 16)
		}
	}
	for (sum >> 16) > 0 {
		sum = ((sum & 0xffff) + sum) >> 16
	}
	if sum == 0xffff {
		return uint16(sum & 0xffff)
	}
	return uint16(^sum & 0xffff)
}

// Internet computes the RFC 1071 ones-complement checksum.
func Internet(data []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(data); i += 2 {
		sum += uint32(data[i])<<8 | uint32(data[i+1])
	}
	if len(data)%2 == 1 {
		sum += uint32(data[len(data)-1]) << 8
	}
	for sum>>16 != 0 {
		sum = sum&0xffff + sum>>16
	}
	return ^uint16(sum)
}
