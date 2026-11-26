package tk103

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Tk103ProtocolEncoder@45ae7321.
// The upstream forceAlternative constructor flag and the tk103.alternative
// attribute both select the "[begin]sms2,...,[end]" syntax; here the
// "alternative" protocol option does.

import (
	"fmt"
	"strings"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// devicePassword is initDevicePassword(command, "123456").
func devicePassword(cmd protocol.Command, s *protocol.Session) protocol.Command {
	if _, ok := cmd.Attributes[protocol.CommandKeyDevicePassword]; ok {
		return cmd
	}
	attrs := make(map[string]any, len(cmd.Attributes)+1)
	for k, v := range cmd.Attributes {
		attrs[k] = v
	}
	attrs[protocol.CommandKeyDevicePassword] = s.Option("devicePassword", "123456")
	cmd.Attributes = attrs
	return cmd
}

func formatAlt(cmd protocol.Command, s *protocol.Session, format string, keys ...string) (string, error) {
	return groupc.Format(cmd, s, "[begin]sms2,"+format+",[end]", nil, keys...)
}

func onOff(cmd protocol.Command, on, off string) string {
	if groupc.Bool(cmd, protocol.CommandKeyEnable) {
		return on
	}
	return off
}

// Encode encodes a command.
func (a *Adapter) Encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	if s == nil {
		s = &protocol.Session{}
	}
	cmd = devicePassword(cmd, s)
	var out string
	var err error
	uid := protocol.CommandKeyUniqueID
	if s.BoolOption("alternative", false) {
		switch cmd.Type {
		case protocol.CommandCustom:
			out, err = formatAlt(cmd, s, "%s", protocol.CommandKeyData)
		case protocol.CommandGetVersion:
			out, err = formatAlt(cmd, s, "*about*")
		case protocol.CommandPowerOff:
			out, err = formatAlt(cmd, s, "*turnoff*")
		case protocol.CommandRebootDevice:
			out, err = formatAlt(cmd, s, "88888888")
		case protocol.CommandPositionSingle:
			out, err = formatAlt(cmd, s, "*getposl*")
		case protocol.CommandPositionPeriodic:
			out, err = formatAlt(cmd, s, "*routetrack*99*")
		case protocol.CommandPositionStop:
			out, err = formatAlt(cmd, s, "*routetrackoff*")
		case protocol.CommandGetDeviceStatus:
			out, err = formatAlt(cmd, s, "*status*")
		case protocol.CommandIdentification:
			out, err = formatAlt(cmd, s, "999999")
		case protocol.CommandModeDeepSleep:
			out, err = formatAlt(cmd, s, onOff(cmd, "*sleep*2*", "*sleepoff*"))
		case protocol.CommandModePowerSaving:
			out, err = formatAlt(cmd, s, onOff(cmd, "*sleepv*", "*sleepoff*"))
		case protocol.CommandAlarmSOS:
			out, err = formatAlt(cmd, s, onOff(cmd, "*soson*", "*sosoff*"))
		case protocol.CommandSetConnection:
			v, ok := cmd.Attributes[protocol.CommandKeyServer]
			if !ok || v == nil {
				// upstream: command.getString(KEY_SERVER).replace(...) throws
				return nil, fmt.Errorf("%w: tk103 setConnection requires server", protocol.ErrInvalidFrame)
			}
			server := strings.ReplaceAll(groupc.JavaString(v), ".", "*")
			if strings.Contains(server, "%") {
				// upstream concatenates the server into the format string;
				// a '%' makes String.format throw
				return nil, fmt.Errorf("%w: tk103 server contains '%%'", protocol.ErrInvalidFrame)
			}
			out, err = formatAlt(cmd, s, "*setip*"+server+"*%s*", protocol.CommandKeyPort)
		case protocol.CommandSOSNumber:
			out, err = formatAlt(cmd, s, "*master*%s*%s*", protocol.CommandKeyDevicePassword, protocol.CommandKeyPhone)
		default:
			return nil, groupc.Unsupported(cmd)
		}
	} else {
		switch cmd.Type {
		case protocol.CommandCustom:
			out, err = groupc.Format(cmd, s, "(%s%s)", nil, uid, protocol.CommandKeyData)
		case protocol.CommandGetVersion:
			out, err = groupc.Format(cmd, s, "(%sAP07)", nil, uid)
		case protocol.CommandRebootDevice:
			out, err = groupc.Format(cmd, s, "(%sAT00)", nil, uid)
		case protocol.CommandSetOdometer:
			out, err = groupc.Format(cmd, s, "(%sAX01)", nil, uid)
		case protocol.CommandPositionSingle:
			out, err = groupc.Format(cmd, s, "(%sAP00)", nil, uid)
		case protocol.CommandPositionPeriodic:
			// String.format("%04X", command.getInteger(KEY_FREQUENCY))
			frequency := fmt.Sprintf("%04X", uint32(int32(groupc.Int(cmd, protocol.CommandKeyFrequency))))
			out, err = groupc.Format(cmd, s, "(%sAR00"+frequency+"0000)", nil, uid)
		case protocol.CommandPositionStop:
			out, err = groupc.Format(cmd, s, "(%sAR0000000000)", nil, uid)
		case protocol.CommandEngineStop:
			out, err = groupc.Format(cmd, s, "(%sAV010)", nil, uid)
		case protocol.CommandEngineResume:
			out, err = groupc.Format(cmd, s, "(%sAV011)", nil, uid)
		case protocol.CommandOutputControl:
			out, err = groupc.Format(cmd, s, "(%sAV00%s)", nil, uid, protocol.CommandKeyData)
		default:
			return nil, groupc.Unsupported(cmd)
		}
	}
	if err != nil {
		return nil, err
	}
	return []byte(out), nil
}
