package main

import (
	"errors"
	"fmt"
	"math"

	"trackcore/internal/protocol/checksum"
)

// GT06 frame encoding for synthetic positions. Layout follows the public
// Concox GT06 protocol as decoded by protocols/gt06 (port of upstream
// Gt06ProtocolDecoder, Apache-2.0):
//
//	0x78 0x78 | length | protocol | content | serial(2) | crc16-x25(2) | 0x0d 0x0a
//
// length counts protocol..crc; the CRC covers length..serial.

const (
	gt06Login  = 0x01
	gt06GPSLBS = 0x12 // GPS + LBS location
	mccID      = 510  // Indonesia (synthetic cell data)
	mncID      = 10
)

func gt06Frame(protocolNo byte, content []byte, serial uint16) []byte {
	length := 1 + len(content) + 2 + 2
	f := make([]byte, 0, length+5)
	f = append(f, 0x78, 0x78, byte(length), protocolNo)
	f = append(f, content...)
	f = append(f, byte(serial>>8), byte(serial))
	crc := checksum.CRC16X25.Sum16(f[2:])
	f = append(f, byte(crc>>8), byte(crc), 0x0d, 0x0a)
	return f
}

// LoginFrame encodes the login packet carrying the identifier as BCD.
func LoginFrame(uniqueID string, serial uint16) ([]byte, error) {
	if len(uniqueID) == 0 || len(uniqueID) > 16 {
		return nil, errors.New("gt06: identifier must have 1-16 digits")
	}
	digits := uniqueID
	for len(digits) < 16 {
		digits = "0" + digits
	}
	bcd := make([]byte, 8)
	for i := 0; i < 8; i++ {
		hi, lo := digits[2*i]-'0', digits[2*i+1]-'0'
		if hi > 9 || lo > 9 {
			return nil, fmt.Errorf("gt06: identifier %q is not numeric", uniqueID)
		}
		bcd[i] = hi<<4 | lo
	}
	return gt06Frame(gt06Login, bcd, serial), nil
}

// LocationFrame encodes a GPS+LBS (0x12) packet with UTC time.
func LocationFrame(p Point, serial uint16) []byte {
	t := p.Time.UTC()
	c := make([]byte, 0, 26)
	c = append(c, byte(t.Year()-2000), byte(t.Month()), byte(t.Day()), byte(t.Hour()), byte(t.Minute()), byte(t.Second()))
	c = append(c, 0xC0|9) // GPS info length 12, 9 satellites
	lat := uint32(math.Round(math.Abs(p.Lat) * 1800000))
	lon := uint32(math.Round(math.Abs(p.Lon) * 1800000))
	c = append(c, byte(lat>>24), byte(lat>>16), byte(lat>>8), byte(lat))
	c = append(c, byte(lon>>24), byte(lon>>16), byte(lon>>8), byte(lon))
	speed := math.Max(0, math.Min(255, math.Round(p.SpeedKmh)))
	c = append(c, byte(speed))
	flags := uint16(int(p.Course)%360) & 0x03ff
	flags |= 1 << 12 // GPS fixed
	if p.Lat >= 0 {
		flags |= 1 << 10 // north
	}
	if p.Lon < 0 {
		flags |= 1 << 11 // west
	}
	flags |= 1 << 14 // ignition status present (ACC)
	if p.Ignition {
		flags |= 1 << 15
	}
	c = append(c, byte(flags>>8), byte(flags))
	c = append(c, byte(mccID>>8), byte(mccID&0xff), mncID)
	c = append(c, 0x28, 0x7d)       // LAC (synthetic)
	c = append(c, 0x00, 0x1f, 0xb8) // cell id (synthetic)
	return gt06Frame(gt06GPSLBS, c, serial)
}
