package pt502

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Pt502ProtocolEncoder@45ae7321.

import (
	"fmt"
	"strconv"
	"time"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// formatValue is Pt502ProtocolEncoder.formatValue: the timezone is the
// standard offset in whole hours (getRawOffset() / 3600000).
func formatValue(year int) groupc.ValueFormatter {
	return func(key string, value any, present bool) (string, bool) {
		if key != protocol.CommandKeyTimezone {
			return "", false
		}
		name, _ := value.(string)
		loc := groupc.Zone(name)
		_, jan := time.Date(year, 1, 1, 0, 0, 0, 0, loc).Zone()
		_, jul := time.Date(year, 7, 1, 0, 0, 0, 0, loc).Zone()
		off := jan
		if jul < off {
			off = jul
		}
		return strconv.Itoa(off / 3600), true
	}
}

// Encode encodes a command.
func (a *Adapter) Encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	year := time.Now().UTC().Year()
	if s != nil {
		year = s.Time().Year()
	}
	vf := formatValue(year)
	var out string
	var err error
	switch cmd.Type {
	case protocol.CommandCustom:
		out, err = groupc.Format(cmd, s, "%s\r\n", vf, protocol.CommandKeyData)
	case protocol.CommandOutputControl:
		out, err = groupc.Format(cmd, s, "#OPC%s,%s\r\n", vf, protocol.CommandKeyIndex, protocol.CommandKeyData)
	case protocol.CommandSetTimezone:
		if _, ok := cmd.Attributes[protocol.CommandKeyTimezone].(string); !ok {
			// upstream: (String) value / TimeZone.getTimeZone(null) throws
			return nil, fmt.Errorf("%w: pt502 setTimezone requires timezone", protocol.ErrInvalidFrame)
		}
		out, err = groupc.Format(cmd, s, "#TMZ%s\r\n", vf, protocol.CommandKeyTimezone)
	case protocol.CommandAlarmSpeed:
		out, err = groupc.Format(cmd, s, "#SPD%s\r\n", vf, protocol.CommandKeyData)
	case protocol.CommandRequestPhoto:
		out, err = groupc.Format(cmd, s, "#PHO\r\n", vf)
	default:
		return nil, groupc.Unsupported(cmd)
	}
	if err != nil {
		return nil, err
	}
	return []byte(out), nil
}
