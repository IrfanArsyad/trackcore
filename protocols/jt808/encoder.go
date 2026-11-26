// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Jt808ProtocolEncoder@45ae7321
// (output escaped like Jt808FrameEncoder, as in the upstream pipeline).
// Material modifications: the decoder state the upstream encoder reads from
// the channel pipeline (delimiter, protocol version) comes from
// protocol.Session.Values; web.url / jt1078.port are protocol options
// "webUrl" / "jt1078Port"; the 0xA006 oil-control timestamp uses UTC
// (upstream: JVM default zone); invalid hex or missing configuration returns
// an error instead of throwing.

package jt808

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
)

var errMissingConfig = errors.New("jt808: videoStart requires options webUrl and jt1078Port")

func sessionInt(s *protocol.Session, key string) (int, bool) {
	v, ok := s.Value(key)
	if !ok {
		return 0, false
	}
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case float64:
		return int(x), true
	case string:
		n, err := strconv.Atoi(x)
		return n, err == nil
	}
	return 0, false
}

// cmdInt mirrors Command.getInteger(key[, default]).
func cmdInt(c protocol.Command, key string, def int) int {
	v, ok := c.Attributes[key]
	if !ok {
		return def
	}
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case int32:
		return int(x)
	case float64:
		return int(x)
	case string:
		n, err := strconv.Atoi(x)
		if err != nil {
			return 0
		}
		return n
	case bool:
		if x {
			return 1
		}
	}
	return 0
}

func put32(b []byte, v uint32) []byte {
	return append(b, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
}

// Encode ports Jt808ProtocolEncoder.encodeCommand.
func (a *Adapter) Encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	if !a.Manifest().Supports(cmd.Type) {
		return nil, protocol.ErrUnsupportedCommand
	}
	if s == nil || s.UniqueID == "" {
		return nil, protocol.ErrNotIdentified
	}
	alternative := s.BoolOption("alternative", false)
	var version *int
	if v, ok := sessionInt(s, keyVersion); ok {
		version = &v
	}
	delimiter := byte(delimStandard)
	if v, ok := sessionInt(s, keyDelimiter); ok {
		delimiter = byte(v)
	}
	idLen := 6
	if version != nil {
		idLen = 10
	}
	id, err := encodeID(s.UniqueID, idLen)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}
	model := s.Model
	format := func(typ int, data []byte) ([]byte, error) {
		if len(data) > maxResponse {
			return nil, protocol.ErrFrameTooLarge
		}
		return formatMessage(delimiter, version, typ, id, false, data), nil
	}
	data := make([]byte, 0, 64)

	switch cmd.Type {
	case protocol.CommandCustom:
		text := cmd.String(protocol.CommandKeyData)
		switch {
		case model == "AL300" || model == "GL100" || model == "VL300":
			data = append(data, 1) // number of parameters
			data = put32(data, 0xF030)
			data = append(data, byte(len(text)))
			data = append(data, asciiBytes(text)...)
			return format(msgConfigurationParameters, data)
		case model == "BSJ" || model == "C5" || model == "C5L":
			data = append(data, 1) // flag
			data = append(data, gbkEncode(text)...)
			return format(msgSendTextMessage, data)
		case strings.HasPrefix(model, "JC"):
			data = append(data, 0xF0) // online command
			data = append(data, asciiBytes(text)...)
			return format(msgTransparentDownlink, data)
		default:
			raw, err := binary.ParseHex(text)
			if err != nil {
				return nil, fmt.Errorf("%w: custom data is not hex", protocol.ErrInvalidFrame)
			}
			if len(raw) > MaxFrame {
				return nil, protocol.ErrFrameTooLarge
			}
			return escape(raw), nil
		}
	case protocol.CommandRebootDevice:
		data = append(data, 1, 0x23, 1, 0x03)
		return format(msgParameterSetting, data)
	case protocol.CommandPositionPeriodic:
		data = append(data, 1, 0x06, 4)
		data = put32(data, uint32(cmdInt(cmd, protocol.CommandKeyFrequency, 0)))
		return format(msgParameterSetting, data)
	case protocol.CommandPositionSingle:
		return format(msgLocationQuery, data)
	case protocol.CommandPositionStop:
		data = append(data, 0, 0, 0, 0, 0, 0)
		return format(msgTemporaryTracking, data)
	case protocol.CommandAlarmArm, protocol.CommandAlarmDisarm:
		username := "user"
		data = append(data, 1, 0x24, byte(1+len(username)))
		if cmd.Type == protocol.CommandAlarmArm {
			data = append(data, 0x01)
		} else {
			data = append(data, 0x00)
		}
		data = append(data, username...)
		return format(msgParameterSetting, data)
	case protocol.CommandAlarmDismiss:
		data = append(data, 0, 0, 0, 0, 0, 0)
		return format(msgAlarmAck, data)
	case protocol.CommandEngineStop, protocol.CommandEngineResume:
		stop := cmd.Type == protocol.CommandEngineStop
		if alternative {
			if stop {
				data = append(data, 0x01)
			} else {
				data = append(data, 0x00)
			}
			ts, _ := binary.ParseHex(s.Time().Format("060102150405"))
			data = append(data, ts...)
			return format(msgOilControl, data)
		}
		switch {
		case model == "VL300":
			if stop {
				data = append(data, "#0;1"...)
			} else {
				data = append(data, "#0;0"...)
			}
		case model == "W15L":
			if stop {
				data = append(data, 0x64)
			} else {
				data = append(data, 0x65)
			}
		default:
			if stop {
				data = append(data, 0xf0)
			} else {
				data = append(data, 0xf1)
			}
		}
		return format(msgTerminalControl, data)
	case protocol.CommandSetConnection:
		server := cmd.String(protocol.CommandKeyServer)
		data = append(data, 2)
		data = put32(data, 0x13)
		data = append(data, byte(len(server)))
		data = append(data, asciiBytes(server)...)
		data = put32(data, 0x18)
		data = append(data, 4)
		data = put32(data, uint32(cmdInt(cmd, protocol.CommandKeyPort, 0)))
		return format(msgConfigurationParameters, data)
	case protocol.CommandPowerOff:
		data = append(data, 0x02)
		return format(msgTerminalControl, data)
	case protocol.CommandFactoryReset:
		data = append(data, 0x03)
		return format(msgTerminalControl, data)
	case protocol.CommandMessage:
		data = append(data, 0x04) // display on terminal
		data = append(data, gbkEncode(cmd.String(protocol.CommandKeyMessage))...)
		return format(msgSendTextMessage, data)
	case protocol.CommandVoiceMessage:
		data = append(data, 0x08) // tts voice broadcast
		data = append(data, gbkEncode(cmd.String(protocol.CommandKeyMessage))...)
		return format(msgSendTextMessage, data)
	case protocol.CommandRequestPhoto:
		data = append(data, byte(cmdInt(cmd, protocol.CommandKeyIndex, 0)))
		data = append(data, 0, 1) // take one photo
		data = append(data, make([]byte, 9)...)
		return format(msgTakePhoto, data)
	case protocol.CommandSetSpeedLimit:
		_, hasDuration := cmd.Attributes[protocol.CommandKeyDuration]
		if hasDuration {
			data = append(data, 2)
		} else {
			data = append(data, 1)
		}
		data = put32(data, 0x0055)
		data = append(data, 4)
		data = put32(data, uint32(cmdInt(cmd, protocol.CommandKeyData, 0)))
		if hasDuration {
			data = put32(data, 0x0056)
			data = append(data, 4)
			data = put32(data, uint32(cmdInt(cmd, protocol.CommandKeyDuration, 0)))
		}
		return format(msgConfigurationParameters, data)
	case protocol.CommandOutputControl:
		data = append(data, byte(cmdInt(cmd, protocol.CommandKeyIndex, 0)))
		return format(msgVehicleControl, data)
	case protocol.CommandConfiguration:
		return format(msgParameterQueryAll, data)
	case protocol.CommandVideoStart:
		webURL := s.Option("webUrl", "")
		port, perr := strconv.Atoi(s.Option("jt1078Port", ""))
		u, uerr := url.Parse(webURL)
		if webURL == "" || perr != nil || uerr != nil || u.Hostname() == "" || port < 0 || port > math.MaxUint16 {
			return nil, errMissingConfig
		}
		host := u.Hostname()
		data = append(data, byte(len(host)))
		data = append(data, asciiBytes(host)...)
		data = append(data, byte(port>>8), byte(port)) // tcp port
		data = append(data, 0, 0)                      // udp port
		data = append(data, byte(cmdInt(cmd, protocol.CommandKeyIndex, 1)))
		data = append(data, 1) // video only
		data = append(data, 0) // main stream
		return format(msgVideoRequest, data)
	case protocol.CommandVideoStop:
		data = append(data, byte(cmdInt(cmd, protocol.CommandKeyIndex, 1)))
		data = append(data, 0, 0, 0) // close audio/video, close both, main stream
		return format(msgVideoControl, data)
	}
	return nil, protocol.ErrUnsupportedCommand
}
