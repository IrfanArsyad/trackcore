package suntech

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.SuntechProtocolEncoder@45ae7321
// (plus BaseProtocol.sendDataCommand for "custom"). The universal flag and
// prefix that upstream reads from the channel's decoder instance come from
// the session values the decoder stores. Commands upstream encodes as null
// ("not sent") return an error.

import (
	"fmt"
	"strconv"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupb"
)

// maxCommand bounds an encoded command (unique id + attribute values).
const maxCommand = 1024

// Encode implements protocol.Adapter.
func (a *Adapter) Encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	if cmd.Type == protocol.CommandCustom {
		out, err := groupb.CustomText(cmd)
		if err != nil {
			return nil, err
		}
		if len(out) > maxCommand {
			return nil, fmt.Errorf("%w: suntech command longer than %d bytes", protocol.ErrFrameTooLarge, maxCommand)
		}
		return out, nil
	}
	uniqueID := s.UniqueID
	if uniqueID == "" {
		uniqueID = cmd.String(protocol.CommandKeyUniqueID)
	}
	if uniqueID == "" {
		return nil, protocol.ErrNotIdentified
	}
	universal, _ := s.Values[valUniversal].(bool)
	prefix := "SA200"
	if p, _ := s.Values[valPrefix].(string); len(p) > 5 {
		prefix = p[:len(p)-3]
	}
	var out string
	var err error
	if universal {
		out, err = encodeUniversal(cmd, uniqueID)
	} else {
		out, err = encodeLegacy(prefix, cmd, uniqueID)
	}
	if err != nil {
		return nil, err
	}
	if len(out) > maxCommand {
		return nil, fmt.Errorf("%w: suntech command longer than %d bytes", protocol.ErrFrameTooLarge, maxCommand)
	}
	return []byte(out), nil
}

// attrString renders an attribute like Object.toString ("" when absent).
func attrString(cmd protocol.Command, key string) string {
	v, ok := cmd.Attributes[key]
	if !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return fmt.Sprint(x)
	}
}

// dataIsOne is command.getAttributes().get(KEY_DATA).equals("1") (absent
// data throws upstream).
func dataIsOne(cmd protocol.Command) (bool, error) {
	v, ok := cmd.Attributes[protocol.CommandKeyData]
	if !ok || v == nil {
		return false, fmt.Errorf("%w: suntech outputControl requires attribute data", protocol.ErrInvalidFrame)
	}
	s, isString := v.(string)
	return isString && s == "1", nil
}

// index is command.getInteger(KEY_INDEX) (non-numeric values are 0).
func index(cmd protocol.Command) int {
	switch x := cmd.Attributes[protocol.CommandKeyIndex].(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case string:
		v, _ := strconv.Atoi(x)
		return v
	}
	return 0
}

func notSent(cmd protocol.Command) error {
	return fmt.Errorf("%w: suntech %q not encodable with these attributes", protocol.ErrInvalidFrame, cmd.Type)
}

func encodeUniversal(cmd protocol.Command, id string) (string, error) {
	switch cmd.Type {
	case protocol.CommandRebootDevice:
		return "CMD;" + id + ";03;03\r", nil
	case protocol.CommandPositionSingle:
		return "CMD;" + id + ";03;01\r", nil
	case protocol.CommandOutputControl:
		on, err := dataIsOne(cmd)
		if err != nil {
			return "", err
		}
		codes := map[int]string{1: "02", 2: "04", 3: "10"}
		if on {
			codes = map[int]string{1: "01", 2: "03", 3: "09"}
		}
		code, ok := codes[index(cmd)]
		if !ok {
			return "", notSent(cmd)
		}
		return "CMD;" + id + ";04;" + code + "\r", nil
	case protocol.CommandEngineStop:
		return "CMD;" + id + ";04;01\r", nil
	case protocol.CommandEngineResume:
		return "CMD;" + id + ";04;02\r", nil
	case protocol.CommandAlarmArm:
		return "CMD;" + id + ";04;03\r", nil
	case protocol.CommandAlarmDisarm:
		return "CMD;" + id + ";04;04\r", nil
	}
	return "", fmt.Errorf("%w: suntech %q", protocol.ErrUnsupportedCommand, cmd.Type)
}

func encodeLegacy(prefix string, cmd protocol.Command, id string) (string, error) {
	base := prefix + "CMD;" + id + ";02;"
	switch cmd.Type {
	case protocol.CommandRebootDevice:
		return base + "Reboot\r", nil
	case protocol.CommandPositionSingle:
		return base + "StatusReq\r", nil
	case protocol.CommandOutputControl:
		on, err := dataIsOne(cmd)
		if err != nil {
			return "", err
		}
		if on {
			return base + "Enable" + attrString(cmd, protocol.CommandKeyIndex) + "\r", nil
		}
		return base + "Disable" + attrString(cmd, protocol.CommandKeyIndex) + "\r", nil
	case protocol.CommandEngineStop:
		return base + "Enable1\r", nil
	case protocol.CommandEngineResume:
		return base + "Disable1\r", nil
	case protocol.CommandAlarmArm:
		return base + "Enable2\r", nil
	case protocol.CommandAlarmDisarm:
		return base + "Disable2\r", nil
	}
	return "", fmt.Errorf("%w: suntech %q", protocol.ErrUnsupportedCommand, cmd.Type)
}
