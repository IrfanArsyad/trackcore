package meitrack

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.MeitrackProtocolEncoder@45ae7321.
// Modification: the device unique ID comes from the session (upstream
// cache lookup by device id); a session without identity cannot encode.

import (
	"fmt"
	"math"
	"strconv"

	"trackcore/internal/protocol"
)

// maxCommand keeps the two-digit length field meaningful and bounds output.
const maxCommand = 1024

func formatCommand(uniqueID, content string) ([]byte, error) {
	length := 1 + len(uniqueID) + 1 + len(content) + 5
	result := fmt.Sprintf("@@A%02d,%s,%s*", length, uniqueID, content)
	result += asciiSum(result) + "\r\n"
	if len(result) > maxCommand {
		return nil, fmt.Errorf("%w: meitrack command longer than %d bytes", protocol.ErrFrameTooLarge, maxCommand)
	}
	return []byte(result), nil
}

// javaString renders an attribute like Command.getString (null -> "null"
// in string concatenation).
func javaString(cmd protocol.Command, key string) (string, bool) {
	v, ok := cmd.Attributes[key]
	if !ok || v == nil {
		return "null", false
	}
	switch x := v.(type) {
	case string:
		return x, true
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatInt(int64(x), 10) + ".0", true
		}
		return strconv.FormatFloat(x, 'g', -1, 64), true
	default:
		return fmt.Sprint(x), true
	}
}

// commandInteger is Command.getInteger (numbers or numeric strings, else 0).
func commandInteger(cmd protocol.Command, key string) int {
	switch x := cmd.Attributes[key].(type) {
	case int64:
		return int(x)
	case int:
		return x
	case float64:
		return int(x)
	case string:
		if v, err := strconv.Atoi(x); err == nil {
			return v
		}
	}
	return 0
}

func encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	if s == nil || s.UniqueID == "" {
		return nil, fmt.Errorf("%w: meitrack command needs the device unique id", protocol.ErrNotIdentified)
	}
	uid := s.UniqueID
	alternative := s.BoolOption("alternative", false)
	switch cmd.Type {
	case protocol.CommandCustom:
		data, ok := cmd.Attributes[protocol.CommandKeyData].(string)
		if !ok {
			return nil, fmt.Errorf("%w: meitrack custom command requires attribute data", protocol.ErrInvalidFrame)
		}
		return formatCommand(uid, data)
	case protocol.CommandPositionSingle:
		return formatCommand(uid, "A10")
	case protocol.CommandEngineStop:
		return formatCommand(uid, "C01,0,12222")
	case protocol.CommandEngineResume:
		return formatCommand(uid, "C01,0,02222")
	case protocol.CommandAlarmArm:
		if alternative {
			return formatCommand(uid, "B21,1")
		}
		return formatCommand(uid, "C01,0,22122")
	case protocol.CommandAlarmDisarm:
		if alternative {
			return formatCommand(uid, "B21,0")
		}
		return formatCommand(uid, "C01,0,22022")
	case protocol.CommandRequestPhoto:
		index := commandInteger(cmd, protocol.CommandKeyIndex)
		if index <= 0 {
			index = 1
		}
		return formatCommand(uid, "D03,"+strconv.Itoa(index)+",camera_picture.jpg")
	case protocol.CommandSendSMS:
		phone, _ := javaString(cmd, protocol.CommandKeyPhone)
		message, _ := javaString(cmd, protocol.CommandKeyMessage)
		return formatCommand(uid, "C02,0,"+phone+","+message)
	}
	return nil, fmt.Errorf("%w: meitrack %q", protocol.ErrUnsupportedCommand, cmd.Type)
}
