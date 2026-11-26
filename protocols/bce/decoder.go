package bce

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.BceProtocolDecoder@45ae7321.
//
// Material modifications: speeds are converted from km/h to m/s (SI) instead
// of knots; truncated data (upstream IndexOutOfBoundsException) rejects the
// frame with ErrInvalidFrame and no confirmations; NaN coordinates are
// treated as out of range (upstream Position accepts NaN); "now" for the
// time roll-over threshold is the session clock.

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
)

const (
	dataType = 7

	msgAsyncStack       = 0xa5
	msgStackConfirm     = 0x19
	msgTimeTriggered    = 0xa0
	msgOutputControl    = 0x41
	msgOutputControlAck = 0xc1 // decoded as "unknown type" (dropped), like upstream
)

// epoch2008 is 01/01/2008 in Unix seconds (upstream 0x47798280).
const epoch2008 = 0x47798280

// maxMasks bounds the mask chain (each mask is 2 bytes; upstream only ever
// uses the first four). It only limits allocation; the buffer bounds reads.
const maxMasks = 64

func bit(v, i int) bool { return v&(1<<uint(i)) != 0 }

// Decode implements protocol.Adapter.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	r := binary.NewReader(frame)
	rawIMEI := r.Read(8)
	if r.Err() != nil {
		return nil, fmt.Errorf("%w: short frame", protocol.ErrInvalidFrame)
	}
	imei := fmt.Sprintf("%015d", int64(binary.NewReader(rawIMEI).U64LE()))
	res := &protocol.Result{Identify: imei, AckPolicy: protocol.AckAfterCommit}
	now := time.Now()
	if s != nil {
		now = s.Time()
	}

	var positions []protocol.Position
	var responses [][]byte
	for r.Remaining() > 1 {
		length := int(r.U16LE())
		dataEnd := length + r.Offset()
		typ := int(r.U8())
		if r.Err() != nil {
			return nil, fmt.Errorf("%w: truncated block header", protocol.ErrInvalidFrame)
		}
		if typ != msgAsyncStack && typ != msgTimeTriggered {
			// upstream returns null: positions are dropped, confirmations
			// already written for earlier blocks stay written
			res.Responses = responses
			return res, nil
		}
		confirmKey := r.U8() & 0x7f

		for r.Err() == nil && r.Offset() < dataEnd {
			p := protocol.Position{UniqueID: imei}
			structEnd := int(r.U8()) + r.Offset()
			t := int64(r.U32LE())
			if t&0x0f == dataType {
				decodeData(r, t, now, &p)
			}
			r.Seek(structEnd)
			if r.Err() != nil {
				break
			}
			if p.Valid {
				positions = append(positions, p)
			} else if len(p.Attributes) > 0 {
				p.Outdated = true // getLastLocation(position, null)
				positions = append(positions, p)
			}
		}
		if r.Err() != nil {
			return nil, fmt.Errorf("%w: truncated block: %v", protocol.ErrInvalidFrame, r.Err())
		}

		if typ == msgAsyncStack {
			resp := make([]byte, 0, 13)
			resp = append(resp, rawIMEI...)
			resp = append(resp, 0x02, 0x00, msgStackConfirm, confirmKey)
			resp = append(resp, sum8(resp))
			responses = append(responses, resp)
		}
	}
	res.Positions = positions
	res.Responses = responses
	return res, nil
}

func decodeData(r *binary.Reader, t int64, now time.Time, p *protocol.Position) {
	t = t >> 4 << 1
	t += epoch2008
	threshold := now.Unix() - int64(3650*24*time.Hour/time.Second)
	for i := 0; t < threshold && i < 64; i++ {
		t += 0x0fffffff * 2
	}
	tm := time.Unix(t, 0).UTC()
	p.DeviceTime, p.FixTime = tm, tm

	var masks []int
	for len(masks) < maxMasks {
		m := int(r.U16LE())
		if r.Err() != nil {
			return
		}
		masks = append(masks, m)
		if !bit(m, 15) {
			break
		}
	}
	if len(masks) >= 1 {
		decodeMask1(r, masks[0], p)
	}
	if len(masks) >= 2 {
		decodeMask2(r, masks[1], p)
	}
	if len(masks) >= 3 {
		decodeMask3(r, masks[2], p)
	}
	if len(masks) >= 4 {
		decodeMask4(r, masks[3], p)
	}
}

func coordinateOK(v float64, limit float64) bool {
	return !math.IsNaN(v) && v >= -limit && v <= limit
}

func decodeMask1(r *binary.Reader, mask int, p *protocol.Position) {
	if bit(mask, 0) {
		start := r.Offset()
		lon := float64(r.F32LE())
		if r.Err() != nil {
			return
		}
		if coordinateOK(lon, 180) {
			p.Longitude = lon
			lat := float64(r.F32LE())
			if r.Err() != nil {
				return
			}
			if coordinateOK(lat, 90) {
				p.Latitude = lat
				p.Valid = true
			}
		}
		r.Seek(start + 8)
		p.Speed = protocol.MpsFromKph(float64(r.U8()))

		status := int(r.U8())
		p.Set(protocol.KeySatellites, status&0x0f)
		p.Set(protocol.KeyHDOP, status>>4)

		p.Course = float64(int(r.U8()) * 2)
		p.Altitude = float64(r.U16LE())

		p.Set(protocol.KeyOdometer, int64(r.U32LE()))
	}

	if bit(mask, 1) {
		p.Set(protocol.KeyInput, int(r.U16LE()))
	}

	for i := 1; i <= 8; i++ {
		if bit(mask, i+1) {
			p.Set(protocol.PrefixADC+strconv.Itoa(i), int(r.U16LE()))
		}
	}

	if bit(mask, 10) {
		r.Skip(4)
	}
	if bit(mask, 11) {
		r.Skip(4)
	}
	if bit(mask, 12) {
		p.Set("fuel1", int(r.U16()))
	}
	if bit(mask, 13) {
		p.Set("fuel2", int(r.U16()))
	}

	if bit(mask, 14) {
		mcc := int(r.U16LE())
		mnc := int(r.U8())
		lac := int64(r.U16LE())
		cid := int64(r.U16LE())
		r.U8() // time advance
		rssi := -int(r.U8())
		if r.Err() == nil {
			p.Network = &protocol.Network{CellTowers: []protocol.CellTower{
				{MCC: mcc, MNC: mnc, LAC: lac, CellID: cid, Signal: rssi}}}
		}
	}
}

func decodeMask2(r *binary.Reader, mask int, p *protocol.Position) {
	if bit(mask, 0) {
		r.U16LE() // wheel speed
	}
	if bit(mask, 1) {
		r.U8() // acceleration pedal
	}
	if bit(mask, 2) {
		p.Set(protocol.KeyFuelUsed, float64(r.U32LE())*0.5)
	}
	if bit(mask, 3) {
		p.Set(protocol.KeyFuel, int(r.U8()))
	}
	if bit(mask, 4) {
		p.Set(protocol.KeyRPM, float64(r.U16LE())*0.125)
	}
	if bit(mask, 5) {
		p.Set(protocol.KeyHours, int64(r.U32LE()))
	}
	if bit(mask, 6) {
		p.Set(protocol.KeyOdometer, int64(r.U32LE()))
	}
	if bit(mask, 7) {
		p.Set(protocol.KeyCoolantTemp, int(r.I8())-40)
	}
	if bit(mask, 8) {
		p.Set("fuel2", int(r.U8()))
	}
	if bit(mask, 9) {
		p.Set(protocol.KeyEngineLoad, int(r.U8()))
	}
	if bit(mask, 10) {
		p.Set(protocol.KeyOdometerService, int(r.U16LE()))
	}
	if bit(mask, 11) {
		r.Skip(8) // sensors
	}
	if bit(mask, 12) {
		r.U16LE() // ambient air temperature
	}
	if bit(mask, 13) {
		r.Skip(8) // trailer id
	}
	if bit(mask, 14) {
		p.Set(protocol.KeyFuelConsumption, int(r.U16LE()))
	}
}

func decodeMask3(r *binary.Reader, mask int, p *protocol.Position) {
	if bit(mask, 0) {
		r.U16LE() // fuel economy
	}
	if bit(mask, 1) {
		p.Set(protocol.KeyFuelConsumption, int64(r.U32LE()))
	}
	if bit(mask, 2) {
		p.Set(protocol.KeyAxleWeight, int(r.U24LE()))
	}
	if bit(mask, 3) {
		r.U8() // mil status
	}
	if bit(mask, 4) {
		r.Skip(20) // dtc
	}
	if bit(mask, 5) {
		r.U16LE()
	}
	if bit(mask, 6) {
		p.Set(protocol.KeyDriverUniqueID, strconv.FormatInt(r.I64LE(), 10))
	}
	if bit(mask, 7) {
		p.Set(protocol.PrefixTemp+"1", float64(r.U16LE())/10.0-273)
	}
	if bit(mask, 8) {
		r.U16LE() // dallas humidity
	}
	if bit(mask, 9) {
		p.Set("fuel1", int(r.U16LE()))
		p.Set("fuelTemp1", int(r.I8()))
		p.Set("fuel2", int(r.U16LE()))
		p.Set("fuelTemp2", int(r.I8()))
	}
	if bit(mask, 10) {
		p.Set("fuel3", int(r.U16LE()))
		p.Set("fuelTemp3", int(r.I8()))
		p.Set("fuel4", int(r.U16LE()))
		p.Set("fuelTemp4", int(r.I8()))
	}
	if bit(mask, 11) {
		r.Skip(21) // j1979 group 1
	}
	if bit(mask, 12) {
		r.Skip(20) // j1979 dtc
	}
	if bit(mask, 13) {
		r.Skip(9) // j1708 group 1
	}
	if bit(mask, 14) {
		r.Skip(21) // driving quality
	}
}

func decodeMask4(r *binary.Reader, mask int, p *protocol.Position) {
	if bit(mask, 0) {
		r.U32LE()
	}
	if bit(mask, 1) {
		r.Skip(30) // lls group 3
	}
	if bit(mask, 2) {
		r.U32LE() // instant fuel consumption
	}
	if bit(mask, 3) {
		r.Skip(10) // axle weight group
	}
	if bit(mask, 4) {
		r.U8()
	}
	if bit(mask, 5) {
		r.U16LE()
	}
	if bit(mask, 6) {
		p.Set("maxAcceleration", float64(r.U8())/50.0)
		p.Set("maxBraking", float64(r.U8())/50.0)
		p.Set("maxCornering", float64(r.U8())/50.0)
	}
	if bit(mask, 7) {
		r.Skip(16)
	}
	if bit(mask, 8) {
		for i := 1; i <= 4; i++ {
			temperature := int(r.U16LE())
			if temperature > 0 {
				p.Set(protocol.PrefixTemp+strconv.Itoa(i), float64(temperature)/10.0-273)
			}
			r.Skip(8)
		}
	}
	if bit(mask, 9) {
		p.Set("driver1", javaTrim(usASCII(r.Read(16))))
		p.Set("driver2", javaTrim(usASCII(r.Read(16))))
	}
	if bit(mask, 10) {
		p.Set(protocol.KeyOdometer, int64(r.U32LE()))
	}
}

// usASCII decodes like Java's US_ASCII charset: bytes >= 0x80 become U+FFFD.
func usASCII(b []byte) string {
	rs := make([]rune, len(b))
	for i, c := range b {
		if c < 0x80 {
			rs[i] = rune(c)
		} else {
			rs[i] = '�'
		}
	}
	return string(rs)
}

// javaTrim is String.trim: strips leading/trailing chars <= U+0020.
func javaTrim(s string) string {
	start, end := 0, len(s)
	for start < end && s[start] <= ' ' {
		start++
	}
	for end > start && s[end-1] <= ' ' {
		end--
	}
	return s[start:end]
}
