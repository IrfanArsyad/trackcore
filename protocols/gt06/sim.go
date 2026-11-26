package gt06

// Traffic builders for the simulator and fixtures (protocol.SimBuilder).
// Frames follow the GT06 layouts decoded by Gt06ProtocolDecoder: login
// 0x01, status/heartbeat 0x13, GPS+LBS 0x22 and GPS+LBS+status alarm 0x16.

import (
	"fmt"
	"math"
	"strings"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/internal/protocol/checksum"
)

// alarmCodes maps protocol alarms to GT06 status alarm codes (inverse of
// decodeAlarm for the standard model family).
var alarmCodes = map[string]byte{
	protocol.AlarmSOS:           0x01,
	protocol.AlarmPowerCut:      0x02,
	protocol.AlarmVibration:     0x03,
	protocol.AlarmGeofenceEnter: 0x04,
	protocol.AlarmGeofenceExit:  0x05,
	protocol.AlarmOverspeed:     0x06,
	protocol.AlarmLowBattery:    0x0F,
	protocol.AlarmPowerOff:      0x11,
	protocol.AlarmTampering:     0x13,
	protocol.AlarmDoor:          0x14,
	protocol.AlarmRemoving:      0x18,
	protocol.AlarmBraking:       0x1A,
	protocol.AlarmCornering:     0x1B,
	protocol.AlarmFallDown:      0x23,
	protocol.AlarmAcceleration:  0x26,
	protocol.AlarmAccident:      0x2C,
	protocol.AlarmJamming:       0x30,
	protocol.AlarmLock:          0x33,
	protocol.AlarmUnlock:        0x34,
	protocol.AlarmFuelLeak:      0x53,
	protocol.AlarmTemperature:   0x5B,
	protocol.AlarmIdle:          0xC9,
}

// AlarmCode returns the GT06 alarm code for a protocol alarm.
func AlarmCode(alarm string) (byte, bool) {
	c, ok := alarmCodes[alarm]
	return c, ok
}

// buildFrame wraps content in 0x7878 len type content serial crc 0d0a.
func buildFrame(typ byte, content []byte, serial uint16) []byte {
	return response(false, int(typ), serial, content)
}

// BuildLogin returns a 0x01 login frame for a 15-digit IMEI.
func BuildLogin(imei string, serial uint16) ([]byte, error) {
	if len(imei) == 0 || len(imei) > 16 || strings.Trim(imei, "0123456789") != "" {
		return nil, fmt.Errorf("gt06: IMEI must be up to 16 decimal digits")
	}
	digits := strings.Repeat("0", 16-len(imei)) + imei
	content, err := binary.ParseHex(digits)
	if err != nil {
		return nil, err
	}
	return buildFrame(msgLogin, content, serial), nil
}

// BuildStatus returns a 0x13 status (heartbeat) frame.
func BuildStatus(terminalInfo, voltageLevel, gsm, alarm byte, serial uint16) []byte {
	return buildFrame(msgStatus, []byte{terminalInfo, voltageLevel, gsm, alarm, 0x02}, serial)
}

func gpsBlock(w *binary.Writer, s protocol.Sample) {
	t := s.Time.UTC()
	w.U8(uint8(t.Year() - 2000))
	w.U8(uint8(t.Month()))
	w.U8(uint8(t.Day()))
	w.U8(uint8(t.Hour()))
	w.U8(uint8(t.Minute()))
	w.U8(uint8(t.Second()))
	sats := s.Satellites
	if sats < 0 {
		sats = 0
	}
	if sats > 15 {
		sats = 15
	}
	w.U8(0xC0 | uint8(sats))
	w.U32(uint32(math.Round(math.Abs(s.Latitude) * 60 * 30000)))
	w.U32(uint32(math.Round(math.Abs(s.Longitude) * 60 * 30000)))
	kph := math.Round(protocol.KphFromMps(s.Speed))
	if kph < 0 {
		kph = 0
	}
	if kph > 255 {
		kph = 255
	}
	w.U8(uint8(kph))
	course := int(math.Round(s.Course)) % 360
	if course < 0 {
		course += 360
	}
	flags := uint16(course) & 0x3ff
	if s.Latitude >= 0 {
		flags |= 1 << 10
	}
	if s.Longitude < 0 {
		flags |= 1 << 11
	}
	if s.Valid {
		flags |= 1 << 12
	}
	flags |= 1 << 14 // ACC status present
	if s.Ignition {
		flags |= 1 << 15
	}
	w.U16(flags)
}

func lbsBlock(w *binary.Writer, s protocol.Sample, withLength bool) {
	if withLength {
		w.U8(9)
	}
	w.U16(uint16(s.MCC & 0x7fff))
	w.U8(uint8(s.MNC))
	w.U16(uint16(s.LAC))
	w.U24(uint32(s.CellID) & 0xffffff)
}

// voltageLevel maps volts to the GT06 0..6 voltage level scale.
func voltageLevel(v float64) byte {
	switch {
	case v <= 0:
		return 4
	case v < 3.45:
		return 1
	case v < 3.6:
		return 2
	case v < 3.75:
		return 3
	case v < 3.9:
		return 4
	case v < 4.05:
		return 5
	default:
		return 6
	}
}

// BuildLocation returns a 0x22 GPS+LBS frame (no alarm) or, when the sample
// carries an alarm, a 0x16 GPS+LBS+status frame with the alarm code.
func BuildLocation(s protocol.Sample, serial uint16) ([]byte, error) {
	w := binary.NewWriter(64)
	gpsBlock(w, s)
	if s.Alarm == "" {
		lbsBlock(w, s, false)
		ign := byte(0)
		if s.Ignition {
			ign = 1
		}
		w.U8(ign) // acc
		w.U8(0)   // upload mode
		w.U8(0)   // real-time
		return buildFrame(msgGPSLBS2, w.Bytes(), serial), w.Err()
	}
	code, ok := AlarmCode(s.Alarm)
	if !ok {
		return nil, fmt.Errorf("%w: gt06 cannot encode alarm %q", protocol.ErrUnsupportedCommand, s.Alarm)
	}
	lbsBlock(w, s, true)
	info := byte(0x04) // charging
	if s.Ignition {
		info |= 0x02
	}
	w.U8(info)
	w.U8(voltageLevel(s.Battery))
	w.U8(4) // gsm signal
	w.U8(code)
	w.U8(0x02) // language
	return buildFrame(msgGPSLBSStatus1, w.Bytes(), serial), w.Err()
}

// SimLogin implements protocol.SimBuilder.
func (a *Adapter) SimLogin(t protocol.Transport, uniqueID string, seq int) (protocol.SimMessage, error) {
	if t != protocol.TCP {
		return protocol.SimMessage{}, fmt.Errorf("gt06: transport %s not supported", t)
	}
	b, err := BuildLogin(uniqueID, uint16(seq))
	if err != nil {
		return protocol.SimMessage{}, err
	}
	return protocol.SimMessage{Data: b, Acks: 1}, nil
}

// SimHeartbeat implements protocol.SimBuilder (0x13 status, ACKed).
func (a *Adapter) SimHeartbeat(t protocol.Transport, _ string, seq int) (protocol.SimMessage, error) {
	if t != protocol.TCP {
		return protocol.SimMessage{}, fmt.Errorf("gt06: transport %s not supported", t)
	}
	return protocol.SimMessage{Data: BuildStatus(0x04, 4, 4, 0, uint16(seq)), Acks: 1}, nil
}

// SimPositions implements protocol.SimBuilder: one frame per sample, each
// ACKed by the server.
func (a *Adapter) SimPositions(t protocol.Transport, _ string, seq int, samples []protocol.Sample) (protocol.SimMessage, error) {
	if t != protocol.TCP {
		return protocol.SimMessage{}, fmt.Errorf("gt06: transport %s not supported", t)
	}
	if len(samples) == 0 {
		return protocol.SimMessage{}, fmt.Errorf("gt06: no samples")
	}
	var out []byte
	for i, s := range samples {
		b, err := BuildLocation(s, uint16(seq+i))
		if err != nil {
			return protocol.SimMessage{}, err
		}
		out = append(out, b...)
	}
	return protocol.SimMessage{Data: out, Acks: len(samples)}, nil
}

// SimSplitResponse implements protocol.SimBuilder: server responses use
// the same 0x7878/0x7979 framing as device messages.
func (a *Adapter) SimSplitResponse(_ protocol.Transport, buf []byte) (int, error) {
	return frameLength(buf)
}

// verifyFrameCRC reports whether a frame's CRC16-X25 is valid (tests/tools).
func verifyFrameCRC(frame []byte) bool {
	if len(frame) < 9 {
		return false
	}
	want := uint16(frame[len(frame)-4])<<8 | uint16(frame[len(frame)-3])
	return checksum.CRC16X25.Sum16(frame[2:len(frame)-4]) == want
}
