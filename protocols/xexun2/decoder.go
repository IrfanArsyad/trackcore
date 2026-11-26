package xexun2

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Xexun2ProtocolDecoder@45ae7321.
// Modifications: malformed frames (upstream IndexOutOfBoundsException) are
// returned as errors wrapping protocol.ErrInvalidFrame; the response is
// returned in Result.Responses (escaped like Xexun2FrameEncoder) with
// AckAfterCommit instead of being written before persistence.

import (
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/internal/protocol/checksum"
)

// Message types and flag (upstream constants).
const (
	flagValue   = 0xfaaf
	msgCommand  = 0x07
	msgPosition = 0x14
)

// response is Xexun2ProtocolDecoder.sendResponse (before frame escaping).
func response(typ, index uint16, imei []byte) []byte {
	w := binary.NewWriter(32)
	w.U16(flagValue)
	w.U16(typ)
	w.U16(index)
	w.Write(imei)
	w.U16(1)      // attributes / length
	w.U16(0xfffe) // checksum
	w.U8(1)       // response
	w.U16(flagValue)
	return append([]byte(nil), w.Bytes()...)
}

func decodeAlarm(value uint64) string {
	switch {
	case binary.Check(value, 0):
		return protocol.AlarmSOS
	case binary.Check(value, 1):
		return protocol.AlarmRemoving
	case binary.Check(value, 15):
		return protocol.AlarmFallDown
	}
	return ""
}

// javaInt is the Java (int) cast of a double: truncation toward zero,
// saturating, NaN -> 0.
func javaInt(v float64) float64 {
	switch {
	case math.IsNaN(v):
		return 0
	case v >= math.MaxInt32:
		return math.MaxInt32
	case v <= math.MinInt32:
		return math.MinInt32
	}
	return math.Trunc(v)
}

func convertCoordinate(value float64) float64 {
	degrees := javaInt(value / 100)
	minutes := value - degrees*100
	return degrees + minutes/60
}

func decode(buf []byte, s *protocol.Session) (*protocol.Result, error) {
	r := binary.NewReader(buf)
	r.Skip(2) // flag
	typ := r.U16()
	index := r.U16()
	imei := r.Read(8)
	if r.Err() != nil {
		return nil, fmt.Errorf("xexun2: header: %w", r.Err())
	}
	uniqueID := hex.EncodeToString(imei)[:15]
	res := &protocol.Result{Identify: uniqueID, AckPolicy: protocol.AckAfterCommit}

	payloadSize := int(r.U16() & 0x03ff)
	sum := r.U16()
	if r.Err() != nil {
		return nil, fmt.Errorf("xexun2: header: %w", r.Err())
	}
	if !r.Has(payloadSize) {
		return nil, fmt.Errorf("%w: xexun2 payload size %d exceeds %d available", protocol.ErrInvalidFrame, payloadSize, r.Remaining())
	}
	if sum != checksum.IP(buf[r.Offset():r.Offset()+payloadSize]) {
		res.AckPolicy = protocol.AckNone // upstream returns null without response
		return res, nil
	}

	if typ != msgCommand {
		res.Responses = [][]byte{escape(response(typ, index, imei))}
	}

	if typ == msgPosition {
		count := int(r.U8())
		lengths := make([]int, count)
		for i := range lengths {
			lengths[i] = int(r.U16())
		}
		positions := make([]protocol.Position, 0, count)
		for i := 0; i < count && r.Err() == nil; i++ {
			endIndex := r.Offset() + lengths[i]
			positions = append(positions, decodePosition(r))
			r.Seek(endIndex)
		}
		if r.Err() != nil {
			return nil, fmt.Errorf("xexun2: position: %w", r.Err())
		}
		res.Positions = positions
	}
	return res, nil
}

func decodePosition(r *binary.Reader) protocol.Position {
	p := protocol.Position{Attributes: map[string]any{}}
	p.Set(protocol.KeyIndex, int(r.U8()))
	p.DeviceTime = time.UnixMilli(int64(r.U32()) * 1000).UTC()
	p.Set(protocol.KeyRSSI, int(r.U8()))
	battery := uint64(r.U16())
	p.Set(protocol.KeyCharge, binary.Check(battery, 15))
	p.Set(protocol.KeyBatteryLevel, int(binary.To(battery, 15)))

	mask := uint64(r.U8())
	if binary.Check(mask, 0) {
		p.AddAlarm(decodeAlarm(uint64(r.U32())))
	}
	if binary.Check(mask, 1) {
		positionMask := uint64(r.U8())
		if binary.Check(positionMask, 0) {
			p.Valid = true
			p.FixTime = p.DeviceTime
			p.Set(protocol.KeySatellites, int(r.U8()))
			p.Longitude = convertCoordinate(float64(r.F32()))
			p.Latitude = convertCoordinate(float64(r.F32()))
		}
		network := &protocol.Network{}
		hasNetwork := false
		if binary.Check(positionMask, 1) {
			wifiCount := int(r.U8())
			for j := 0; j < wifiCount && r.Err() == nil; j++ {
				mac := macString(r.Read(6))
				network.WifiPoints = append(network.WifiPoints, protocol.WifiAccessPoint{MAC: mac, Signal: int(r.I8())})
				hasNetwork = true
			}
		}
		if binary.Check(positionMask, 2) {
			cellCount := int(r.U8())
			for j := 0; j < cellCount && r.Err() == nil; j++ {
				mcc := int(r.U16())
				mnc := int(r.U16())
				lac := int64(r.I32())
				cid := int64(r.U32())
				rssi := int(r.I8())
				network.CellTowers = append(network.CellTowers, protocol.CellTower{MCC: mcc, MNC: mnc, LAC: lac, CellID: cid, Signal: rssi})
				hasNetwork = true
			}
		}
		if hasNetwork {
			p.Network = network
		}
		if binary.Check(positionMask, 3) {
			r.Skip(12 * int(r.U8())) // tof
		}
		if binary.Check(positionMask, 5) {
			p.Speed = protocol.MpsFromKph(float64(r.U16()) / 10.0)
			p.Course = float64(r.U16()) / 10.0
		}
		if binary.Check(positionMask, 6) {
			p.Valid = true
			p.FixTime = p.DeviceTime
			p.Set(protocol.KeySatellites, int(r.U8()))
			p.Longitude = convertCoordinate(r.F64())
			p.Latitude = convertCoordinate(r.F64())
		}
		if binary.Check(positionMask, 7) {
			dataLength := int(r.U16())
			if dataLength > 0 {
				dataType := r.U8()
				dataEndIndex := r.Offset()
				dataEndIndex += int(r.U16())
				if dataType == 'G' {
					p.FixTime = p.DeviceTime
					p.Longitude = convertCoordinate(r.F64())
					p.Latitude = convertCoordinate(r.F64())
					p.Valid = r.U8() > 0
					p.Set(protocol.KeySatellites, int(r.U8()))
					r.U8() // satellite signal-to-noise ratio
					p.Speed = protocol.MpsFromKph(float64(r.U16()) / 10.0)
					p.Course = float64(r.U16()) / 10.0
					p.Altitude = float64(r.F32())
				}
				r.Seek(dataEndIndex)
			}
		}
	}
	if binary.Check(mask, 3) {
		r.U32() // fingerprint
	}
	if binary.Check(mask, 4) {
		r.Skip(20) // version
		r.Skip(8)  // imsi
		r.Skip(10) // iccid
	}
	if binary.Check(mask, 5) {
		r.Skip(12) // device parameters
	}
	if !p.Valid {
		// BaseProtocolDecoder.getLastLocation(position, position.getDeviceTime())
		p.Outdated = true
	}
	return p
}

// macString renders 6 bytes as "aa:bb:cc:dd:ee:ff" (hexDump + regex upstream).
func macString(b []byte) string {
	h := hex.EncodeToString(b)
	var sb strings.Builder
	for i := 0; i+1 < len(h); i += 2 {
		if i > 0 {
			sb.WriteByte(':')
		}
		sb.WriteString(h[i : i+2])
	}
	return sb.String()
}
