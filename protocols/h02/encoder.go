package h02

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.H02ProtocolEncoder@45ae7321.
// The command time is the fixed encoder time (upstream constructor
// argument) or the session clock, formatted HHmmss in UTC (upstream uses the
// JVM default zone).

import (
	"fmt"
	"strings"
	"time"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

const marker = "HQ"

func formatCommand(t time.Time, uniqueID, typ string, params ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "*%s,%s,%s,%s", marker, uniqueID, typ, t.Format("150405"))
	for _, p := range params {
		b.WriteString(",")
		b.WriteString(p)
	}
	b.WriteString("#")
	return b.String()
}

// Encode encodes a command.
func (a *Adapter) Encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	var t time.Time
	if a.encoderTime != nil {
		t = a.encoderTime.UTC()
	} else if s != nil {
		t = s.Time()
	} else {
		t = time.Now().UTC()
	}
	uniqueID, err := groupc.UniqueID(cmd, s)
	if err != nil {
		return nil, err
	}
	var out string
	switch cmd.Type {
	case protocol.CommandAlarmArm:
		out = formatCommand(t, uniqueID, "SCF", "0", "0")
	case protocol.CommandAlarmDisarm:
		out = formatCommand(t, uniqueID, "SCF", "1", "1")
	case protocol.CommandEngineStop:
		out = formatCommand(t, uniqueID, "S20", "1", "1")
	case protocol.CommandEngineResume:
		out = formatCommand(t, uniqueID, "S20", "1", "0")
	case protocol.CommandPositionPeriodic:
		v, ok := cmd.Attributes[protocol.CommandKeyFrequency]
		if !ok || v == nil {
			// upstream: getAttributes().get(KEY_FREQUENCY).toString() throws
			return nil, fmt.Errorf("%w: h02 positionPeriodic requires frequency", protocol.ErrInvalidFrame)
		}
		frequency := groupc.JavaString(v)
		if s != nil && s.BoolOption("alternative", false) {
			out = formatCommand(t, uniqueID, "D1", frequency)
		} else {
			out = formatCommand(t, uniqueID, "S71", "22", frequency)
		}
	default:
		return nil, groupc.Unsupported(cmd)
	}
	return []byte(out), nil
}
