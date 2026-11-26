package navis

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.NavisProtocolDecoder@45ae7321.
// Modifications: Java exceptions (buffer underflow) become an error wrapping
// protocol.ErrInvalidFrame and suppress the reply exactly like the upstream
// exception does; replies are returned in Result.Responses (AckAfterCommit)
// instead of being written by the decoder; messages other than the
// handshake on an unidentified connection return protocol.ErrNotIdentified
// (upstream returns null).

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/internal/protocol/checksum"
	"trackcore/protocols/internal/groupb"
)

var flexFieldsSizes = [...]int{
	4, 2, 4, 1, 1, 1, 1, 1, 4, 4, 4, 4, 4, 2, 4, 4, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 1, 1, 1, 1, 4, 4, 2, 2,
	4, 2, 2, 2, 2, 2, 2, 2, 1, 1, 1, 1, 1, 1, 1, 1, 2, 4, 2, 1, 4, 2, 2, 2, 2, 2, 1, 1, 1, 2, 4, 2, 1,
	/* FLEX 2.0 */
	8, 2, 1, 16, 4, 2, 4, 37, 1, 1, 1, 1, 1, 1, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 6, 12, 24, 48, 1, 1, 1, 1, 4, 4,
	1, 4, 2, 6, 2, 6, 2, 2, 2, 2, 2, 2, 2, 2, 1, 2, 2, 2, 1,
	/* FLEX 3.0 */
	1, 1, 1, 1, 4, 4, 4, 4, 4, 4, 2, 2, 2, 2, 2, 2, 1, 1, 2, 3, 2, 1, 1, 3, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2,
	2, 2, 2, 2, 2, 2, 2, 2, 1, 1, 1, 1, 2, 4, 4, 4, 2, 4, 2, 2, 4, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 4, 4,
	4, 4, 6, 3, 1, 2, 2, 1, 4, 5, 4, 4, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 2, 2, 2, 2, 2, 2, 2, 2,
	2, 2, 2, 2, 2, 2, 2, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 8, 8, 8,
}

// NTCB position formats.
const (
	f10 = 0x01
	f20 = 0x02
	f30 = 0x03
	f40 = 0x04
	f50 = 0x05
	f51 = 0x15
	f52 = 0x25
	f60 = 0x06
)

func isFormat(t int, types ...int) bool {
	for _, x := range types {
		if t == x {
			return true
		}
	}
	return false
}

// pos wraps a position with the upstream "fixTime != null" flag.
type pos struct {
	p       protocol.Position
	hasTime bool
}

func (x *pos) setTime(t time.Time) {
	x.p.FixTime = t
	x.p.DeviceTime = t
	x.hasTime = true
}

func (x *pos) index() int64 {
	if v, ok := x.p.Attributes[protocol.KeyIndex].(int64); ok {
		return v
	}
	return 0
}

func check(v uint64, i int) bool { return binary.Check(v, i) }

// to is BitUtil.to for ints.
func to(v, n int) int { return v & (1<<uint(n) - 1) }

func parseNtcbPosition(r *binary.Reader) *pos {
	x := &pos{p: protocol.Position{Attributes: map[string]any{}}}
	p := &x.p
	var format int
	if r.PeekU8() == 0 {
		format = int(r.U16LE())
	} else {
		format = int(r.U8())
	}
	p.Set("format", format)
	p.Set(protocol.KeyIndex, int64(r.U32LE()))
	p.Set(protocol.KeyEvent, int(r.U16LE()))
	r.Skip(6) // event time

	armedStatus := int(r.U8())
	if isFormat(format, f10, f20, f30, f40, f50, f51, f52) {
		p.Set(protocol.KeyArmed, to(armedStatus, 7))
		if check(uint64(armedStatus), 7) {
			p.AddAlarm(protocol.AlarmGeneral)
		}
	} else if isFormat(format, f60) {
		p.Set(protocol.KeyArmed, check(uint64(armedStatus), 0))
		if check(uint64(armedStatus), 1) {
			p.AddAlarm(protocol.AlarmGeneral)
		}
	}
	p.Set(protocol.KeyStatus, int(r.U8()))
	p.Set(protocol.KeyRSSI, int(r.U8()))

	if isFormat(format, f10, f20, f30) {
		output := int(r.U16LE())
		p.Set(protocol.KeyOutput, output)
		for i := 0; i < 16; i++ {
			p.Set(protocol.PrefixOut+strconv.Itoa(i+1), check(uint64(output), i))
		}
	} else if isFormat(format, f50, f51, f52) {
		extField := int(r.U8())
		p.Set(protocol.KeyOutput, to(extField, 2))
		p.Set(protocol.PrefixOut+"1", check(uint64(extField), 0))
		p.Set(protocol.PrefixOut+"2", check(uint64(extField), 1))
		p.Set(protocol.KeySatellites, extField>>2)
	} else if isFormat(format, f40, f60) {
		output := int(r.U8())
		p.Set(protocol.KeyOutput, to(output, 4))
		for i := 0; i < 4; i++ {
			p.Set(protocol.PrefixOut+strconv.Itoa(i+1), check(uint64(output), i))
		}
	}

	if isFormat(format, f10, f20, f30, f40) {
		input := int(r.U16LE())
		p.Set(protocol.KeyInput, input)
		if !isFormat(format, f40) {
			for i := 0; i < 16; i++ {
				p.Set(protocol.PrefixIn+strconv.Itoa(i+1), check(uint64(input), i))
			}
		} else {
			p.Set(protocol.PrefixIn+"1", check(uint64(input), 0))
			p.Set(protocol.PrefixIn+"2", check(uint64(input), 1))
			p.Set(protocol.PrefixIn+"3", check(uint64(input), 2))
			p.Set(protocol.PrefixIn+"4", check(uint64(input), 3))
			p.Set(protocol.PrefixIn+"5", int(binary.Between(uint64(input), 4, 7)))
			p.Set(protocol.PrefixIn+"6", int(binary.Between(uint64(input), 7, 10)))
			p.Set(protocol.PrefixIn+"7", int(binary.Between(uint64(input), 10, 12)))
			p.Set(protocol.PrefixIn+"8", int(binary.Between(uint64(input), 12, 14)))
		}
	} else if isFormat(format, f50, f51, f52, f60) {
		input := int(r.U8())
		p.Set(protocol.KeyInput, input)
		for i := 0; i < 8; i++ {
			p.Set(protocol.PrefixIn+strconv.Itoa(i+1), check(uint64(input), i))
		}
	}

	p.Set(protocol.KeyPower, float64(r.U16LE())/1000.0)
	p.Set(protocol.KeyBattery, float64(r.U16LE())/1000.0)

	if isFormat(format, f10, f20, f30) {
		p.Set(protocol.PrefixTemp+"1", int(r.I16LE()))
	}
	if isFormat(format, f10, f20, f50, f51, f52, f60) {
		p.Set(protocol.PrefixADC+"1", int(r.U16LE()))
		p.Set(protocol.PrefixADC+"2", int(r.U16LE()))
	}
	if isFormat(format, f60) {
		p.Set(protocol.PrefixADC+"3", int(r.U16LE()))
	}

	// Impulse counters
	if isFormat(format, f20, f50, f51, f52, f60) {
		r.U32LE()
		r.U32LE()
	}

	if isFormat(format, f60) {
		// Fuel
		r.U16LE()
		r.U16LE()
		r.U8()
		r.U16LE()
		r.U8()
		r.U16LE()
		r.U8()
		r.U16LE()
		r.U8()
		r.U16LE()
		r.U8()
		r.U16LE()
		r.U8()
		r.U16LE()
		r.U8()
		r.U16LE()
		r.U8()
		r.U16LE()
		p.Set(protocol.PrefixTemp+"1", int(r.I8()))
		p.Set(protocol.PrefixTemp+"2", int(r.I8()))
		p.Set(protocol.PrefixTemp+"3", int(r.I8()))
		p.Set(protocol.PrefixTemp+"4", int(r.I8()))
		p.Set(protocol.KeyAxleWeight, int(r.I32LE()))
		p.Set(protocol.KeyRPM, int(r.U16LE()))
	}

	if isFormat(format, f20, f50, f51, f52, f60) {
		navSensorState := int(r.U8())
		p.Valid = check(uint64(navSensorState), 1)
		if isFormat(format, f60) {
			p.Set(protocol.KeySatellites, navSensorState>>2)
		}
		hour, minute, second := int(r.U8()), int(r.U8()), int(r.U8())
		day, month, year := int(r.U8()), int(r.U8())+1, int(r.U8())
		db := groupb.NewDateBuilder().SetTime(hour, minute, second).SetDateReverse(day, month, year)
		x.setTime(db.Date())

		if isFormat(format, f60) {
			p.Latitude = float64(r.I32LE()) / 600000.0
			p.Longitude = float64(r.I32LE()) / 600000.0
			p.Altitude = float64(r.I32LE()) / 10.0
		} else {
			p.Latitude = float64(r.F32LE()) / math.Pi * 180
			p.Longitude = float64(r.F32LE()) / math.Pi * 180
		}

		p.Speed = protocol.MpsFromKph(float64(r.F32LE()))
		p.Course = float64(r.U16LE())

		p.Set(protocol.KeyOdometer, float64(r.F32LE()*1000))
		p.Set(protocol.KeyDistance, float64(r.F32LE()*1000))

		// Segment times
		r.U16LE()
		r.U16LE()
	}

	// Other
	if isFormat(format, f51, f52) {
		r.U16LE()
		r.U8()
		r.U16LE()
		r.U16LE()
		r.U8()
		r.U16LE()
		r.U16LE()
		r.U8()
		r.U16LE()
	}

	// Four temperature sensors
	if isFormat(format, f40, f52) {
		p.Set(protocol.PrefixTemp+"1", int(r.I8()))
		p.Set(protocol.PrefixTemp+"2", int(r.I8()))
		p.Set(protocol.PrefixTemp+"3", int(r.I8()))
		p.Set(protocol.PrefixTemp+"4", int(r.I8()))
	}
	return x
}

func checkFlexBitfield(st *state, index int) bool {
	byteIndex := index / 8
	bitIndex := index % 8
	return check(uint64(st.flexBitField[byteIndex]), 7-bitIndex)
}

func parseFlexPosition(st *state, r *binary.Reader) *pos {
	x := &pos{p: protocol.Position{Attributes: map[string]any{}}}
	p := &x.p
	status := 0
	input := 0
	output := 0
	for i := 0; i < st.flexBitFieldSize; i++ {
		if !checkFlexBitfield(st, i) {
			continue
		}
		var value int
		switch {
		case i == 0:
			p.Set(protocol.KeyIndex, int64(r.U32LE()))
		case i == 1:
			p.Set(protocol.KeyEvent, int(r.U16LE()))
		case i == 2:
			p.DeviceTime = time.Unix(int64(r.U32LE()), 0).UTC()
		case i == 3:
			armedStatus := uint64(r.U8())
			p.Set(protocol.KeyArmed, check(armedStatus, 0))
			if check(armedStatus, 1) {
				p.AddAlarm(protocol.AlarmGeneral)
			}
		case i == 4:
			status = int(r.U8())
			p.Set(protocol.KeyStatus, status)
		case i == 5:
			status2 := int(r.U8())
			p.Set(protocol.KeyStatus, int(int16(to(status, 8)|status2<<8)))
		case i == 6:
			p.Set(protocol.KeyRSSI, int(r.U8()))
		case i == 7:
			navSensorState := int(r.U8())
			p.Valid = check(uint64(navSensorState), 1)
			p.Set(protocol.KeySatellites, navSensorState>>2)
		case i == 8:
			x.setTime(time.Unix(int64(r.U32LE()), 0).UTC())
		case i == 9:
			p.Latitude = float64(r.I32LE()) / 600000.0
		case i == 10:
			p.Longitude = float64(r.I32LE()) / 600000.0
		case i == 11:
			p.Altitude = float64(r.I32LE()) / 10.0
		case i == 12:
			p.Speed = protocol.MpsFromKph(float64(r.F32LE()))
		case i == 13:
			p.Course = float64(r.U16LE())
		case i == 14:
			p.Set(protocol.KeyOdometer, float64(r.F32LE()*1000))
		case i == 15:
			p.Set(protocol.KeyDistance, float64(r.F32LE()*1000))
		case i == 18:
			p.Set(protocol.KeyPower, float64(r.U16LE())/1000.0)
		case i == 19:
			p.Set(protocol.KeyBattery, float64(r.U16LE())/1000.0)
		case i >= 20 && i <= 27:
			p.Set(protocol.PrefixADC+strconv.Itoa(i-19), int(r.U16LE()))
		case i == 28:
			input = int(r.U8())
			p.Set(protocol.KeyInput, input)
			for k := 0; k < 8; k++ {
				p.Set(protocol.PrefixIn+strconv.Itoa(k+1), check(uint64(input), k))
			}
		case i == 29:
			input2 := int(r.U8())
			p.Set(protocol.KeyInput, int(int16(to(input, 8)|input2<<8)))
			for k := 0; k < 8; k++ {
				p.Set(protocol.PrefixIn+strconv.Itoa(k+9), check(uint64(input2), k))
			}
		case i == 30:
			output = int(r.U8())
			p.Set(protocol.KeyOutput, output)
			for k := 0; k < 8; k++ {
				p.Set(protocol.PrefixOut+strconv.Itoa(k+1), check(uint64(output), k))
			}
		case i == 31:
			output2 := int(r.U8())
			p.Set(protocol.KeyOutput, int(int16(to(output, 8)|output2<<8)))
			for k := 0; k < 8; k++ {
				p.Set(protocol.PrefixOut+strconv.Itoa(k+9), check(uint64(output2), k))
			}
		case i == 32 || i == 33:
			p.Set(protocol.PrefixCount+strconv.Itoa(i-31), int64(r.U32LE()))
		case i == 34 || i == 35:
			p.Set("freq"+strconv.Itoa(i-33), int(r.U16LE()))
		case i == 36:
			p.Set(protocol.KeyHours, int64(r.U32LE())*1000)
		case i >= 37 && i <= 42:
			value = int(r.U16LE())
			if value < 65500 {
				p.Set(protocol.KeyFuel+strconv.Itoa(i-36), value)
			}
		case i == 43:
			value = int(r.U16LE())
			if value < 65500 {
				p.Set(protocol.KeyFuel, value)
			}
		case i >= 44 && i <= 51:
			p.Set(protocol.PrefixTemp+strconv.Itoa(i-43), int(r.I8()))
		case i == 52:
			value = int(r.U16LE())
			if value != 0x7FFF {
				if check(uint64(value), 15) {
					p.Set("obdFuelLevel", to(value, 14))
				} else {
					p.Set("obdFuel", float64(to(value, 14))/10.0)
				}
			}
		case i == 53:
			fuelUsed := float64(r.F32LE()) * 0.5
			if fuelUsed >= 0 {
				p.Set(protocol.KeyFuelUsed, fuelUsed)
			}
		case i == 54:
			value = int(r.U16LE())
			if value != 0xFFFF {
				p.Set(protocol.KeyRPM, value)
			}
		case i == 55:
			value = int(r.I8())
			if value != -128 {
				p.Set(protocol.KeyCoolantTemp, value)
			}
		case i == 56:
			p.Set(protocol.KeyOBDOdometer, float64(r.F32LE()*1000))
		case i >= 57 && i <= 61:
			value = int(r.U16LE())
			if value != 0xFFFF {
				p.Set("axleWeight"+strconv.Itoa(i-56), value)
			}
		case i == 62:
			value = int(r.U8())
			if value != 0xFF {
				p.Set("acceleratorPosition", value)
			}
		case i == 63:
			value = int(r.U8())
			if value != 0xFF {
				p.Set("brakePosition", value)
			}
		case i == 64:
			value = int(r.U8())
			if value != 0xFF {
				p.Set(protocol.KeyEngineLoad, value)
			}
		case i == 65:
			value = int(r.U16LE())
			if value != 0x7FFF {
				if check(uint64(value), 15) {
					p.Set("obdAdBlueLevel", to(value, 14))
				} else {
					p.Set("obdAdBlue", float64(to(value, 14))/10.0)
				}
			}
		case i == 66:
			p.Set("obdHours", int64(r.U32LE())*1000)
		case i == 67:
			value = int(r.U16LE())
			if value != 0xFFFF {
				p.Set(protocol.KeyOdometerService, value*5000)
			}
		case i == 68:
			p.Set(protocol.KeyOBDSpeed, int(r.U8()))
		// FLEX 2.0
		case i == 69:
			satVisible := 0
			for k := 0; k < 8; k++ {
				satVisible += int(r.U8())
			}
			p.Set(protocol.KeySatellitesVisible, satVisible)
		case i == 70:
			p.Set(protocol.KeyHDOP, float64(r.U8())/10.0)
			p.Set(protocol.KeyPDOP, float64(r.U8())/10.0)
		case i >= 77 && i <= 82:
			p.Set("fuelTemp"+strconv.Itoa(i-76), int(r.I8()))
		case i >= 162 && i <= 165:
			value = int(r.I16LE())
			if value != -32768 {
				p.Set(protocol.PrefixTemp+strconv.Itoa(i+9-162), float64(value)/20.0)
			}
		case i >= 166 && i <= 169:
			value = int(r.U8())
			if value != 0xFF {
				p.Set("humidity"+strconv.Itoa(i-165), float64(value)*0.5)
			}
		case i >= 206 && i <= 221:
			p.Set("user1Byte"+strconv.Itoa(i-205), int(r.U8()))
		case i >= 222 && i <= 236:
			p.Set("user2Byte"+strconv.Itoa(i-221), int(r.U16LE()))
		case i >= 237 && i <= 251:
			p.Set("user4Byte"+strconv.Itoa(i-236), int64(r.U32LE()))
		case i >= 252 && i <= 254:
			p.Set("user8Byte"+strconv.Itoa(i-251), r.I64LE())
		case i < len(flexFieldsSizes):
			r.Skip(flexFieldsSizes[i])
		}
	}
	return x
}

func parseFlex20Position(_ *state, r *binary.Reader) *pos {
	x := &pos{p: protocol.Position{Attributes: map[string]any{}}}
	p := &x.p
	length := int(r.U16())
	if length <= r.Remaining() && r.U8() == 0x0A {
		r.U8() // length of static part
		p.Set(protocol.KeyIndex, int64(r.U32LE()))
		p.Set(protocol.KeyEvent, int(r.U16LE()))
		r.U32() // event time
		navSensorState := int(r.U8())
		p.Valid = check(uint64(navSensorState), 1)
		p.Set(protocol.KeySatellites, navSensorState>>2)
		x.setTime(time.Unix(int64(r.U32LE()), 0).UTC())
		p.Latitude = float64(r.I32LE()) / 600000.0
		p.Longitude = float64(r.I32LE()) / 600000.0
		p.Altitude = float64(r.I32LE()) / 10.0
		p.Speed = protocol.MpsFromKph(float64(r.F32LE()))
		p.Course = float64(r.U16LE())
		p.Set(protocol.KeyOdometer, float64(r.F32LE()*1000))
		// upstream skips relative to the absolute reader index
		r.Skip(length - r.Offset() - 1) // skip unused part
	}
	return x
}

type flexParser func(st *state, r *binary.Reader) *pos

func underflow(r *binary.Reader) error {
	if err := r.Err(); err != nil {
		return fmt.Errorf("navis: %w", err)
	}
	return nil
}

// ntcbReply is sendNtcbReply: 16-byte header (prefix, device id, server id,
// length, data XOR, header XOR) followed by data.
func ntcbReply(st *state, data []byte) []byte {
	w := binary.NewWriter(16 + len(data))
	w.Write(st.prefix)
	w.U32LE(st.deviceUniqueID)
	w.U32LE(st.serverID)
	w.U16LE(uint16(len(data)))
	w.U8(checksum.XOR(data))
	w.U8(checksum.XOR(w.Bytes()))
	w.Write(data)
	out, _ := w.Result()
	return append([]byte(nil), out...)
}

// flexReply is sendFlexReply: data followed by CRC-8/EGTS.
func flexReply(data []byte) []byte {
	return append(data, checksum.CRC8EGTS.Sum8(data))
}

// asciiPrefix renders buf.toString(US_ASCII) and writeCharSequence(US_ASCII):
// non-ASCII bytes become '?'.
func asciiPrefix(b []byte) []byte {
	out := make([]byte, len(b))
	for i, c := range b {
		if c >= 0x80 {
			c = '?'
		}
		out[i] = c
	}
	return out
}

func result(positions []*pos, responses ...[]byte) *protocol.Result {
	res := &protocol.Result{AckPolicy: protocol.AckAfterCommit}
	for _, x := range positions {
		if x.hasTime {
			res.Positions = append(res.Positions, x.p)
		}
	}
	res.Responses = responses
	return res
}

func none() *protocol.Result { return &protocol.Result{AckPolicy: protocol.AckNone} }

func decodeNtcb(frame []byte, s *protocol.Session, st *state) (*protocol.Result, error) {
	if len(frame) < ntcbHeaderLength {
		return nil, fmt.Errorf("%w: navis: short NTCB frame", protocol.ErrInvalidFrame)
	}
	r := binary.NewReader(frame)
	st.prefix = asciiPrefix(r.Read(4)) // @NTC by default
	st.serverID = r.U32LE()
	st.deviceUniqueID = r.U32LE()
	length := int(r.U16LE())
	r.Skip(2) // header and data XOR checksum
	if length == 0 {
		return none(), nil // keep alive message
	}
	if r.Remaining() < 3 {
		return nil, fmt.Errorf("%w: navis: missing NTCB type", protocol.ErrInvalidFrame)
	}
	typ := string(r.Read(3))
	if typ == "*>S" {
		r.U8() // colon
		id := binary.ASCII(r.Rest())
		if err := underflow(r); err != nil {
			return nil, err
		}
		if id == "" {
			return none(), nil
		}
		return &protocol.Result{Identify: id, AckPolicy: protocol.AckAfterCommit,
			Responses: [][]byte{ntcbReply(st, []byte("*<S"))}}, nil
	}
	if s.UniqueID == "" {
		return nil, protocol.ErrNotIdentified
	}
	switch typ {
	case "*>A":
		count := int(r.U8())
		var positions []*pos
		for i := 0; i < count && r.Err() == nil; i++ {
			positions = append(positions, parseNtcbPosition(r))
		}
		if err := underflow(r); err != nil {
			return nil, err
		}
		return result(positions, ntcbReply(st, []byte{'*', '<', 'A', byte(count)})), nil
	case "*>T":
		x := parseNtcbPosition(r)
		if err := underflow(r); err != nil {
			return nil, err
		}
		idx := uint32(x.index())
		resp := []byte{'*', '<', 'T', byte(idx), byte(idx >> 8), byte(idx >> 16), byte(idx >> 24)}
		return result([]*pos{x}, ntcbReply(st, resp)), nil
	case "*>F":
		r.Skip(3)
		return processFlexNegotiation(st, r)
	case "*@C":
		x := &pos{p: protocol.Position{Attributes: map[string]any{}}}
		groupb.LastLocation(&x.p, nil)
		text := r.Read(length - 3)
		if err := underflow(r); err != nil {
			return nil, err
		}
		x.p.Set(protocol.KeyResult, "*@C"+binary.ASCII(text))
		return &protocol.Result{Positions: []protocol.Position{x.p}, AckPolicy: protocol.AckAfterCommit}, nil
	}
	return none(), nil
}

func processFlexNegotiation(st *state, r *binary.Reader) (*protocol.Result, error) {
	if r.U8() != 0xB0 {
		if err := underflow(r); err != nil {
			return nil, err
		}
		return none(), nil
	}
	flexProtocolVersion := r.U8()
	flexStructVersion := r.U8()
	if err := underflow(r); err != nil {
		return nil, err
	}
	size := int(r.U8())
	if err := underflow(r); err != nil {
		return nil, err
	}
	st.flexBitFieldSize = size
	if st.flexBitFieldSize > len(flexFieldsSizes) {
		return none(), nil
	}
	n := (st.flexBitFieldSize + 7) / 8
	bits := r.Read(n)
	if err := underflow(r); err != nil {
		return nil, err
	}
	copy(st.flexBitField[:], bits)
	st.flexDataSize = 0
	for i := 0; i < st.flexBitFieldSize; i++ {
		if checkFlexBitfield(st, i) {
			st.flexDataSize += flexFieldsSizes[i]
		}
	}
	resp := append([]byte("*<FLEX"), 0xB0, flexProtocolVersion, flexStructVersion)
	return &protocol.Result{AckPolicy: protocol.AckAfterCommit, Responses: [][]byte{ntcbReply(st, resp)}}, nil
}

func decodeFlex(frame []byte, s *protocol.Session, st *state) (*protocol.Result, error) {
	if frame[0] == 0x7F {
		return none(), nil // keep alive
	}
	if len(frame) < 2 {
		return nil, fmt.Errorf("%w: navis: short FLEX frame", protocol.ErrInvalidFrame)
	}
	typ := string(frame[:2])
	if s.UniqueID == "" {
		return nil, protocol.ErrNotIdentified
	}
	// upstream parsers see the whole frame with readerIndex 2 (the FLEX 2.0
	// parser skips relative to the absolute reader index)
	r := binary.NewReader(frame)
	r.Skip(2)
	switch typ {
	case "~A":
		return processFlexArray(parseFlexPosition, typ, st, r)
	case "~T", "~C":
		return processFlexSingle(parseFlexPosition, typ, st, r)
	case "~E":
		return processFlexArray(parseFlex20Position, typ, st, r)
	case "~X":
		return processFlexSingle(parseFlex20Position, typ, st, r)
	}
	return none(), nil
}

func processFlexSingle(parse flexParser, header string, st *state, r *binary.Reader) (*protocol.Result, error) {
	if header != "~C" {
		r.U32() // event index
	}
	x := parse(st, r)
	if err := underflow(r); err != nil {
		return nil, err
	}
	idx := uint32(x.index())
	resp := []byte{header[0], header[1], byte(idx), byte(idx >> 8), byte(idx >> 16), byte(idx >> 24)}
	return result([]*pos{x}, flexReply(resp)), nil
}

func processFlexArray(parse flexParser, header string, st *state, r *binary.Reader) (*protocol.Result, error) {
	count := int(r.U8())
	var positions []*pos
	for i := 0; i < count && r.Err() == nil; i++ {
		positions = append(positions, parse(st, r))
	}
	if err := underflow(r); err != nil {
		return nil, err
	}
	return result(positions, flexReply([]byte{header[0], header[1], byte(count)})), nil
}

func decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	if len(frame) == 0 {
		return nil, fmt.Errorf("%w: navis: empty frame", protocol.ErrInvalidFrame)
	}
	if s == nil {
		s = &protocol.Session{}
	}
	st := getState(s)
	if frame[0] == '@' {
		return decodeNtcb(frame, s, st)
	}
	return decodeFlex(frame, s, st)
}
