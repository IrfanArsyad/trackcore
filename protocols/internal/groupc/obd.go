package groupc

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.helper.ObdDecoder@45ae7321.

import (
	"fmt"
	"strings"

	"trackcore/internal/protocol"
)

// ObdData is ObdDecoder.decodeData: the attribute key and Long value for a
// PID, or ok=false for unknown PIDs.
func ObdData(pid int, value int64, convert bool) (string, int64, bool) {
	switch pid {
	case 0x04:
		if convert {
			value = value * 100 / 255
		}
		return protocol.KeyEngineLoad, value, true
	case 0x05:
		if convert {
			value -= 40
		}
		return protocol.KeyCoolantTemp, value, true
	case 0x0B:
		return "mapIntake", value, true
	case 0x0C:
		if convert {
			value /= 4
		}
		return protocol.KeyRPM, value, true
	case 0x0D:
		return protocol.KeyOBDSpeed, value, true
	case 0x0F:
		if convert {
			value -= 40
		}
		return "intakeTemp", value, true
	case 0x11:
		if convert {
			value = value * 100 / 255
		}
		return protocol.KeyThrottle, value, true
	case 0x21:
		return "milDistance", value, true
	case 0x2F:
		if convert {
			value = value * 100 / 255
		}
		return protocol.KeyFuel, value, true
	case 0x31:
		return "clearedDistance", value, true
	}
	return "", 0, false
}

// ObdCode is ObdDecoder.decodeCode.
func ObdCode(value int) string {
	prefix := 'P'
	switch value >> 14 {
	case 1:
		prefix = 'C'
	case 2:
		prefix = 'B'
	case 3:
		prefix = 'U'
	}
	return fmt.Sprintf("%c%04X", prefix, value&0x3FFF)
}

// ObdCodes is ObdDecoder.decodeCodes: space separated DTCs or "".
func ObdCodes(value string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(value)/4; i++ {
		n, err := ParseJavaInt(value[i*4:(i+1)*4], 16)
		if err != nil {
			return "", err
		}
		b.WriteByte(' ')
		b.WriteString(ObdCode(n))
	}
	return strings.TrimSpace(b.String()), nil
}
