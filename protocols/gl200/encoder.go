package gl200

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Gl200ProtocolEncoder@45ae7321
// (StringProtocolEncoder.formatCommand + BaseProtocolEncoder.initDevicePassword).

import (
	"fmt"

	"trackcore/internal/protocol"
)

// maxCommand bounds an encoded command (the password is device-supplied
// configuration; AT+GT commands are short).
const maxCommand = 1024

// Encode implements protocol.Adapter. The device password comes from the
// command attribute "devicePassword", else option "devicePassword"
// (upstream device attribute / gl200.devicePassword), else empty.
func (a *Adapter) Encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	password := ""
	if v, ok := cmd.Attributes[protocol.CommandKeyDevicePassword]; ok && v != nil {
		password = fmt.Sprint(v)
	} else {
		password = s.Option("devicePassword", "")
	}
	var out string
	switch cmd.Type {
	case protocol.CommandPositionSingle:
		out = fmt.Sprintf("AT+GTRTO=%s,1,,,,,,FFFF$", password)
	case protocol.CommandEngineStop:
		out = fmt.Sprintf("AT+GTOUT=%s,1,,,0,0,0,0,0,0,0,,,,,,,FFFF$", password)
	case protocol.CommandEngineResume:
		out = fmt.Sprintf("AT+GTOUT=%s,0,,,0,0,0,0,0,0,0,,,,,,,FFFF$", password)
	case protocol.CommandIdentification:
		out = fmt.Sprintf("AT+GTRTO=%s,8,,,,,,FFFF$", password)
	case protocol.CommandRebootDevice:
		out = fmt.Sprintf("AT+GTRTO=%s,3,,,,,,FFFF$", password)
	default:
		return nil, protocol.ErrUnsupportedCommand
	}
	if len(out) > maxCommand {
		return nil, fmt.Errorf("%w: gl200 command longer than %d bytes", protocol.ErrFrameTooLarge, maxCommand)
	}
	return []byte(out), nil
}
