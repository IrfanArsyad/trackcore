package naviset

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.NavisetProtocolDecoder@45ae7321.
// Modifications: the reply is returned in Result.Responses (AckAfterCommit)
// instead of being written before decoding; buffer underflow (upstream
// IndexOutOfBoundsException) returns an error wrapping
// protocol.ErrInvalidFrame; data on an unidentified connection returns
// protocol.ErrNotIdentified (upstream returns null).

import (
	"fmt"
	"strconv"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
)

// Message types (bits 14-15 of the length word).
const (
	msgHeader   = 0b00
	msgData     = 0b01
	msgResponse = 0b10
	msgReserve  = 0b11
)

func check(v uint8, i int) bool { return binary.Check(uint64(v), i) }

func decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	if len(frame) < 2 {
		return nil, fmt.Errorf("%w: naviset: short frame", protocol.ErrInvalidFrame)
	}
	if s == nil {
		s = &protocol.Session{}
	}
	response := []byte{0x01, frame[len(frame)-2], frame[len(frame)-1]}
	res := &protocol.Result{AckPolicy: protocol.AckAfterCommit, Responses: [][]byte{response}}

	r := binary.NewReader(frame)
	length := uint64(r.U16LE())
	typ := int(binary.Between(length, 14, 16))
	r.U16LE() // device number
	if err := r.Err(); err != nil {
		return nil, fmt.Errorf("naviset: %w", err)
	}

	switch typ {
	case msgHeader:
		id := binary.ASCII(r.Read(15))
		if err := r.Err(); err != nil {
			return nil, fmt.Errorf("naviset: %w", err)
		}
		res.Identify = id
		return res, nil
	case msgData:
		if s.UniqueID == "" {
			return nil, protocol.ErrNotIdentified
		}
		positions, err := decodeData(r)
		if err != nil {
			return nil, err
		}
		res.Positions = positions
		return res, nil
	case msgResponse, msgReserve:
	}
	return res, nil // reply only
}

func decodeData(r *binary.Reader) ([]protocol.Position, error) {
	var positions []protocol.Position
	blockMask := r.U8()
	for r.Remaining() > 2 && r.Err() == nil {
		p := protocol.Position{Attributes: map[string]any{}}
		p.Set(protocol.KeyIndex, int(r.U16LE()))
		p.Set(protocol.KeyStatus, int(r.U8()))
		p.Valid = true
		t := time.Unix(int64(r.U32LE()), 0).UTC()
		p.FixTime, p.DeviceTime = t, t
		p.Latitude = float64(r.U32LE()) / 1000000.0
		p.Longitude = float64(r.U32LE()) / 1000000.0
		p.Speed = protocol.MpsFromKph(float64(r.U16LE()) / 10.0)

		if check(blockMask, 0) {
			dataMask := r.U8()
			if check(dataMask, 0) {
				satellites := r.U8()
				p.Valid = check(satellites, 7)
				p.Set(protocol.KeySatellites, int(satellites&0x7F))
			}
			if check(dataMask, 1) {
				p.Course = float64(r.U16LE()) / 10.0
			}
			if check(dataMask, 2) {
				p.Altitude = float64(r.I16LE())
			}
			if check(dataMask, 3) {
				p.Set(protocol.KeyHDOP, float64(r.U8())/10.0)
			}
			if check(dataMask, 4) {
				p.Set(protocol.KeyPower, float64(r.U16LE())/1000.0)
				p.Set(protocol.KeyBattery, float64(r.U16LE())/1000.0)
			}
			if check(dataMask, 5) {
				p.Set(protocol.KeyInput, int(r.U8()))
				p.Set(protocol.KeyOutput, int(r.U8()))
			}
			if check(dataMask, 6) {
				p.Set(protocol.KeyOdometer, int64(r.U32LE()))
			}
			if check(dataMask, 7) {
				r.Skip(6) // accelerometer
			}
		}

		if check(blockMask, 1) {
			dataMask := r.U8()
			for i := 0; i < 8; i++ {
				if check(dataMask, i) {
					p.Set(protocol.PrefixADC+strconv.Itoa(i+1), int(r.U16LE()))
				}
			}
		}

		if check(blockMask, 2) {
			dataMask := r.U8()
			if check(dataMask, 0) {
				p.Set(protocol.KeyDeviceTemp, int(r.I8()))
			}
			if check(dataMask, 1) {
				r.Skip(6) // key code
			}
			if check(dataMask, 2) {
				p.Set(protocol.PrefixTemp+"1", int(r.I8()))
				p.Set(protocol.PrefixTemp+"2", int(r.I8()))
			}
			if check(dataMask, 3) {
				p.Set(protocol.PrefixTemp+"3", int(r.I8()))
				p.Set(protocol.PrefixTemp+"4", int(r.I8()))
			}
			if check(dataMask, 4) {
				p.Set(protocol.PrefixTemp+"5", int(r.I8()))
				p.Set(protocol.PrefixTemp+"6", int(r.I8()))
				p.Set(protocol.PrefixTemp+"7", int(r.I8()))
				p.Set(protocol.PrefixTemp+"8", int(r.I8()))
			}
			if check(dataMask, 5) {
				p.Set(protocol.KeyHours, float64(r.U16LE())/60.0)
			}
			if check(dataMask, 6) {
				r.U8() // extra status
			}
			if check(dataMask, 7) {
				r.U8() // geofence
			}
		}

		if check(blockMask, 3) {
			dataMask := r.U8()
			if check(dataMask, 0) {
				p.Set("fuel1", int(r.U16LE()))
			}
			if check(dataMask, 1) {
				p.Set("fuel2", int(r.U16LE()))
			}
			if check(dataMask, 2) {
				p.Set(protocol.KeyFuel, int(r.U16LE()))
			}
			if check(dataMask, 3) {
				r.Skip(18)
			}
			if check(dataMask, 4) {
				r.U8() // fuel 1 temperature
			}
			if check(dataMask, 5) {
				r.U8() // fuel 2 temperature
			}
			if check(dataMask, 6) {
				r.U16LE() // fuel 1 frequency
			}
			if check(dataMask, 7) {
				r.U16LE() // fuel 2 frequency
			}
		}

		if check(blockMask, 4) {
			dataMask := r.U8()
			if check(dataMask, 0) {
				r.U8() // fuel level (percentage)
				p.Set(protocol.KeyRPM, int(r.U16LE()))
				p.Set(protocol.KeyCoolantTemp, int(r.I8()))
			}
			if check(dataMask, 1) {
				r.U32LE() // fuel consumption
			}
			if check(dataMask, 2) {
				p.Set(protocol.KeyOdometer, int64(r.U32LE()))
			}
			for i := 3; i < 8; i++ {
				if check(dataMask, i) {
					r.U16LE() // axle weight
				}
			}
		}

		// upstream checks block bit 4 a second time (reproduced as is)
		if check(blockMask, 4) {
			dataMask := r.U8()
			if check(dataMask, 0) {
				r.U8() // speed
			}
			if check(dataMask, 1) {
				r.U24LE() // prefix S
			}
			if check(dataMask, 2) {
				r.U32LE() // prefix P
			}
			if check(dataMask, 3) {
				r.U32LE() // prefix A or B
			}
			if check(dataMask, 4) {
				r.U16LE() // prefix R
			}
			if check(dataMask, 5) {
				r.Skip(26)
			}
			if check(dataMask, 6) {
				r.U32LE() // reserved
			}
			if check(dataMask, 7) {
				r.U32LE() // reserved
			}
		}

		positions = append(positions, p)
	}
	if err := r.Err(); err != nil {
		return nil, fmt.Errorf("naviset: %w", err)
	}
	return positions, nil
}
