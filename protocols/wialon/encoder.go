package wialon

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.WialonProtocolEncoder@45ae7321
// (StringProtocolEncoder.formatCommand) and BaseProtocol.sendDataCommand
// (custom command fallback for a StringEncoder pipeline).

import (
	"fmt"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupb"
)

// maxCommand bounds an encoded command.
const maxCommand = 4096

// attr renders a command attribute like formatCommand (object.toString(),
// missing = "").
func attr(cmd protocol.Command, key string) string {
	v, ok := cmd.Attributes[key]
	if !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return fmt.Sprint(int64(x))
		}
		return fmt.Sprint(x)
	default:
		return fmt.Sprint(x)
	}
}

func encode(cmd protocol.Command) ([]byte, error) {
	var out string
	switch cmd.Type {
	case protocol.CommandRebootDevice:
		out = "reboot\r\n"
	case protocol.CommandSendUSSD:
		out = fmt.Sprintf("USSD:%s\r\n", attr(cmd, protocol.CommandKeyPhone))
	case protocol.CommandIdentification:
		out = "VER?\r\n"
	case protocol.CommandOutputControl:
		out = fmt.Sprintf("L%s=%s\r\n", attr(cmd, protocol.CommandKeyIndex), attr(cmd, protocol.CommandKeyData))
	case protocol.CommandCustom:
		b, err := groupb.CustomText(cmd)
		if err != nil {
			return nil, err
		}
		out = string(b)
	default:
		return nil, fmt.Errorf("%w: wialon %q", protocol.ErrUnsupportedCommand, cmd.Type)
	}
	if len(out) > maxCommand {
		return nil, fmt.Errorf("%w: wialon command longer than %d bytes", protocol.ErrFrameTooLarge, maxCommand)
	}
	return []byte(out), nil
}
