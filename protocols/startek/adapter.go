package startek

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.StartekFrameDecoder
// and StartekProtocolEncoder @45ae7321.
// Modification: a declared length above MaxFrame, a non-numeric length field
// or a non-positive frame length is rejected immediately (upstream keeps
// buffering, or Integer.parseInt / readRetainedSlice throw).

import (
	"bytes"
	"fmt"
	"strconv"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/checksum"
	"trackcore/protocols/internal/groupc"
)

// Frame implements protocol.Adapter (StartekFrameDecoder).
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	if len(buf) < 10 {
		return 0, protocol.ErrNeedMore
	}
	const lengthIndex = 3
	i := bytes.IndexByte(buf[lengthIndex:], ',')
	if i < 0 {
		return 0, protocol.ErrNeedMore
	}
	divider := lengthIndex + i
	n, err := groupc.ParseJavaInt(string(buf[lengthIndex:divider]), 10)
	if err != nil {
		return 0, fmt.Errorf("%w: startek length %q", protocol.ErrInvalidFrame, buf[lengthIndex:divider])
	}
	length := divider + 4 + n
	if length <= 0 {
		return 0, fmt.Errorf("%w: startek length %d", protocol.ErrInvalidFrame, n)
	}
	if length > MaxFrame {
		return 0, protocol.ErrFrameTooLarge
	}
	if len(buf) >= length {
		return length, nil
	}
	return 0, protocol.ErrNeedMore
}

// formatCommand is StartekProtocolEncoder.formatCommand: the payload is
// wrapped as "$$:<length>,<imei>,<payload><sum>\r\n".
func formatCommand(cmd protocol.Command, s *protocol.Session, format string, keys ...string) ([]byte, error) {
	uniqueID, err := groupc.UniqueID(cmd, s)
	if err != nil {
		return nil, err
	}
	payload, err := groupc.Format(cmd, s, format, nil, keys...)
	if err != nil {
		return nil, err
	}
	length := 1 + len(uniqueID) + 1 + len(payload)
	sentence := "$$:" + strconv.Itoa(length) + "," + uniqueID + "," + payload
	return []byte(sentence + checksum.SumString(sentence) + "\r\n"), nil
}

// Encode implements protocol.Adapter (StartekProtocolEncoder.encodeCommand).
func (a *Adapter) Encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	switch cmd.Type {
	case protocol.CommandCustom:
		return formatCommand(cmd, s, "%s", protocol.CommandKeyData)
	case protocol.CommandOutputControl:
		return formatCommand(cmd, s, "900,%s,%s", protocol.CommandKeyIndex, protocol.CommandKeyData)
	case protocol.CommandEngineStop:
		return formatCommand(cmd, s, "900,1,1")
	case protocol.CommandEngineResume:
		return formatCommand(cmd, s, "900,1,0")
	}
	return nil, groupc.Unsupported(cmd)
}
