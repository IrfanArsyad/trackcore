package gps103

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Gps103ProtocolEncoder@45ae7321
// (StringProtocolEncoder; the string is written as is by StringEncoder).

import (
	"fmt"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// formatValue is Gps103ProtocolEncoder.formatValue (frequency as NNh/NNm/NNs).
func formatValue(key string, value any, present bool) (string, bool) {
	if key != protocol.CommandKeyFrequency {
		return "", false
	}
	frequency, ok := groupc.NumberValue(value)
	if !ok {
		// upstream: ((Number) value).longValue() throws for a missing or
		// non-numeric frequency
		return "", false
	}
	switch {
	case frequency/60/60 > 0:
		return fmt.Sprintf("%02dh", frequency/60/60), true
	case frequency/60 > 0:
		return fmt.Sprintf("%02dm", frequency/60), true
	default:
		return fmt.Sprintf("%02ds", frequency), true
	}
}

// Encode encodes a command.
func (a *Adapter) Encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	var out string
	var err error
	uid := protocol.CommandKeyUniqueID
	switch cmd.Type {
	case protocol.CommandCustom:
		out, err = groupc.Format(cmd, s, "**,imei:%s,%s", nil, uid, protocol.CommandKeyData)
	case protocol.CommandPositionStop:
		out, err = groupc.Format(cmd, s, "**,imei:%s,D", nil, uid)
	case protocol.CommandPositionSingle:
		out, err = groupc.Format(cmd, s, "**,imei:%s,B", nil, uid)
	case protocol.CommandPositionPeriodic:
		if _, ok := groupc.Number(cmd, protocol.CommandKeyFrequency); !ok {
			return nil, fmt.Errorf("%w: gps103 positionPeriodic requires numeric frequency", protocol.ErrInvalidFrame)
		}
		out, err = groupc.Format(cmd, s, "**,imei:%s,C,%s", formatValue, uid, protocol.CommandKeyFrequency)
	case protocol.CommandEngineStop:
		out, err = groupc.Format(cmd, s, "**,imei:%s,J", nil, uid)
	case protocol.CommandEngineResume:
		out, err = groupc.Format(cmd, s, "**,imei:%s,K", nil, uid)
	case protocol.CommandAlarmArm:
		out, err = groupc.Format(cmd, s, "**,imei:%s,L", nil, uid)
	case protocol.CommandAlarmDisarm:
		out, err = groupc.Format(cmd, s, "**,imei:%s,M", nil, uid)
	case protocol.CommandRequestPhoto:
		out, err = groupc.Format(cmd, s, "**,imei:%s,160", nil, uid)
	default:
		return nil, groupc.Unsupported(cmd)
	}
	if err != nil {
		return nil, err
	}
	return []byte(out), nil
}
