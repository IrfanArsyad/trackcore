// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Jt808ProtocolDecoder@45ae7321
// (c) Anton Tananaev. Method and branch order follow the upstream source so
// behaviour can be diffed line by line; Java value types are preserved in
// attributes (Integer/Short/Byte -> int, Long -> int64, Double -> float64).
// Material modifications: responses are returned in Result.Responses
// (escaped like Jt808FrameEncoder) instead of being written to the channel;
// Java runtime exceptions on malformed bodies become ErrInvalidFrame;
// configuration keys are protocol options (see package doc).

package jt808

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
)

// Message types (Jt808ProtocolDecoder.MSG_*).
const (
	msgTerminalGeneralResponse  = 0x0001
	msgGeneralResponse          = 0x8001
	msgGeneralResponse2         = 0x4401
	msgHeartbeat                = 0x0002
	msgTerminalLogout           = 0x0003
	msgHeartbeat2               = 0x0506
	msgTerminalRegister         = 0x0100
	msgTerminalRegisterResponse = 0x8100
	msgTerminalControl          = 0x8105
	msgTerminalAuth             = 0x0102
	msgTerminalAttributes       = 0x0107
	msgLocationReport           = 0x0200
	msgLocationQueryResponse    = 0x0201
	msgLocationBatch2           = 0x0210
	msgAcceleration             = 0x2070
	msgLocationReport2          = 0x5501
	msgLocationReportBlind      = 0x5502
	msgLocationBatch            = 0x0704
	msgOilControl               = 0xA006
	msgTimeSyncRequest          = 0x0109
	msgTimeSyncResponse         = 0x8109
	msgTimezoneSync             = 0x1007
	msgPhoto                    = 0x8888
	msgTransparent              = 0x0900
	msgTransparentDownlink      = 0x8900
	msgParameterSetting         = 0x0310
	msgSendTextMessage          = 0x8300
	msgReportTextMessage        = 0x6006
	msgConfigurationParameters  = 0x8103
	msgCommandResponse          = 0x0701
	msgTextMessageResponse      = 0x1300
	msgDriverIdentity           = 0x0702
	msgVideoRequest             = 0x9101
	msgVideoControl             = 0x9102
	msgParameterQueryResponse   = 0x0104
	msgParameterQueryAll        = 0x8104
	msgLocationQuery            = 0x8201
	msgTemporaryTracking        = 0x8202
	msgAlarmAck                 = 0x8203
	msgVehicleControl           = 0x8500
	msgTakePhoto                = 0x8801

	resultSuccess = 0
)

var (
	padlockModels = map[string]bool{"G-360P": true, "G-508P": true}
	aovxModels    = map[string]bool{"AL300": true, "GL100": true}
	jcModels      = map[string]bool{"JC371": true, "JC181": true, "JC182": true, "JC450": true, "JC451": true}
)

// Session value keys (upstream decoder instance fields).
const (
	keyDelimiter = "jt808.delimiter"       // int: delimiter of the last binary message
	keyVersion   = "jt808.protocolVersion" // int: protocol version of the last message (absent = none)
)

// maxResponse bounds a single response/command (MaxFrame before escaping).
const maxResponse = MaxFrame

type decoder struct {
	s         *protocol.Session
	r         *binary.Reader
	res       *protocol.Result
	delimiter byte
	version   *int
	id        []byte
	loc       *time.Location
	model     string
}

// Decode parses one frame (raw wire bytes as returned by Frame).
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	if len(frame) == 0 {
		return nil, fmt.Errorf("%w: jt808 empty frame", protocol.ErrInvalidFrame)
	}
	res := &protocol.Result{AckPolicy: protocol.AckAfterCommit}
	if frame[0] == '(' {
		sentence := latin1(frame)
		if strings.Contains(sentence, "BASE,2") {
			response := strings.ReplaceAll(sentence, "TIME", s.Time().Format("20060102150405"))
			res.Responses = append(res.Responses, escape(asciiBytes(response)))
			return res, nil
		}
		if s.UniqueID == "" {
			return res, nil // upstream getDeviceSession(channel, remoteAddress) == null
		}
		p := protocol.Position{}
		getLastLocation(&p, nil)
		p.Set(protocol.KeyResult, sentence)
		appendPositions(res, s, []*protocol.Position{&p})
		return res, nil
	}
	d := &decoder{s: s, r: binary.NewReader(unescape(frame)), res: res, model: s.Model}
	positions, err := d.decode()
	if err == nil {
		err = d.r.Err()
	}
	if err != nil {
		return nil, err
	}
	appendPositions(res, s, positions)
	return res, nil
}

func appendPositions(res *protocol.Result, s *protocol.Session, positions []*protocol.Position) {
	for _, p := range positions {
		if p == nil {
			continue
		}
		res.Positions = append(res.Positions, *p)
		if v, ok := p.Attributes[protocol.KeyResult].(string); ok {
			res.CommandResults = append(res.CommandResults, protocol.CommandResult{Result: v, Time: s.Time()})
		}
	}
}

// asciiBytes mirrors String.getBytes(US_ASCII) ('?' for non-ASCII).
func asciiBytes(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		if r > 0x7f {
			out = append(out, '?')
		} else {
			out = append(out, byte(r))
		}
	}
	return out
}

// formatMessage ports Jt808ProtocolDecoder.formatMessage followed by the
// Jt808FrameEncoder escaping applied by the pipeline.
func formatMessage(delimiter byte, version *int, typ int, id []byte, shortIndex bool, data []byte) []byte {
	buf := make([]byte, 0, 16+len(id)+len(data))
	buf = append(buf, delimiter, byte(typ>>8), byte(typ))
	attribute := len(data)
	if version != nil {
		attribute |= 0x4000
	}
	buf = append(buf, byte(attribute>>8), byte(attribute))
	if version != nil {
		buf = append(buf, byte(*version))
	}
	buf = append(buf, id...)
	if shortIndex {
		buf = append(buf, 1)
	} else {
		buf = append(buf, 0, 0)
	}
	buf = append(buf, data...)
	buf = append(buf, xor(buf[1:]), delimiter)
	return escape(buf)
}

func (d *decoder) respond(typ int, shortIndex bool, data []byte) {
	if len(data) > maxResponse {
		return
	}
	d.res.Responses = append(d.res.Responses, formatMessage(d.delimiter, d.version, typ, d.id, shortIndex, data))
}

func (d *decoder) sendGeneralResponse(typ, index int) {
	d.respond(msgGeneralResponse, false, []byte{byte(index >> 8), byte(index), byte(typ >> 8), byte(typ), resultSuccess})
}

func (d *decoder) sendGeneralResponse2(typ int) {
	d.respond(msgGeneralResponse2, true, []byte{byte(typ >> 8), byte(typ), resultSuccess})
}

// requestAttachments ports Jt808ProtocolDecoder.requestAttachments
// (web.url -> option webUrl, jimiphoto.port -> option jimiPhotoPort).
func (d *decoder) requestAttachments(p *protocol.Position) {
	if p == nil || !p.Has("alarmLabel") {
		return
	}
	webURL := d.s.Option("webUrl", "")
	port, _ := strconv.Atoi(d.s.Option("jimiPhotoPort", "0"))
	if webURL == "" || port <= 0 {
		return
	}
	host := ""
	if u, err := url.Parse(webURL); err == nil {
		host = u.Hostname()
	}
	if host == "" {
		host = "null" // URI.getHost() == null formatted by String.format
	}
	label, _ := p.Attributes["alarmLabel"].(string)
	text := fmt.Sprintf("VIDEOUPLOAD,%s,%d,%s,1-2-3,2", host, port, label)
	data := append([]byte{0xF0}, asciiBytes(text)...)
	d.respond(msgTransparentDownlink, false, data)
}

func (d *decoder) newPosition() *protocol.Position { return &protocol.Position{} }

func (d *decoder) decode() ([]*protocol.Position, error) {
	r := d.r
	d.delimiter = r.U8()
	typ := int(r.U16())
	attribute := uint64(r.U16())
	bodyLength := int(binary.To(attribute, 10))
	if check(attribute, 14) {
		v := int(r.U8())
		d.version = &v
	}
	idLen := 6
	if d.version != nil {
		idLen = 10
	} else if d.delimiter == delimAlternative {
		idLen = 7
	}
	d.id = r.Read(idLen)
	var index int
	if typ == msgLocationReport2 || typ == msgLocationReportBlind {
		index = int(r.U8())
	} else {
		index = int(r.U16())
	}
	if err := r.Err(); err != nil {
		return nil, err
	}

	// decoder fields shared with the encoder (same channel pipeline)
	d.s.SetValue(keyDelimiter, int(d.delimiter))
	if d.version != nil {
		d.s.SetValue(keyVersion, *d.version)
	} else {
		delete(d.s.Values, keyVersion)
	}

	uniqueID := decodeID(d.id)
	d.res.Identify = stripLeading('0', uniqueID)
	d.loc = parseZone(d.s.Option("timezone", "GMT+8"))

	one := func(p *protocol.Position, err error) ([]*protocol.Position, error) {
		if err != nil || p == nil {
			return nil, err
		}
		return []*protocol.Position{p}, nil
	}

	switch {
	case typ == msgTerminalRegister:
		data := []byte{byte(index >> 8), byte(index), resultSuccess}
		data = append(data, uniqueID...)
		d.respond(msgTerminalRegisterResponse, false, data)

	case typ == msgReportTextMessage:
		d.sendGeneralResponse(typ, index)
		p := d.newPosition()
		getLastLocation(p, nil)
		r.U8() // encoding
		n := r.Remaining() - 2
		if n < 0 {
			return nil, errMalformed
		}
		setString(p, protocol.KeyResult, gbk(r.Read(n)))
		return one(p, nil)

	case typ == msgTextMessageResponse:
		p := d.newPosition()
		getLastLocation(p, nil)
		r.U16() // response serial number
		n := bodyLength - 2
		if n < 0 {
			return nil, errMalformed
		}
		setString(p, protocol.KeyResult, javaTrim(utf16BE(r.Read(n))))
		return one(p, nil)

	case typ == msgHeartbeat:
		d.sendGeneralResponse(typ, index)
		if r.Remaining() >= 3+1 {
			p := d.newPosition()
			getLastLocation(p, nil)
			p.Set(protocol.KeyBatteryLevel, int(r.U8()))
			p.Set(protocol.KeyRSSI, int(r.U8()))
			p.Set(protocol.KeyStatus, int(r.U8()))
			return one(p, nil)
		}

	case typ == msgTerminalAuth || typ == msgHeartbeat2 || typ == msgPhoto ||
		typ == msgTerminalLogout || typ == msgTimezoneSync:
		d.sendGeneralResponse(typ, index)

	case typ == msgTerminalAttributes:
		d.sendGeneralResponse(typ, index)
		p := d.newPosition()
		getLastLocation(p, nil)
		r.U16()    // terminal type
		r.Skip(5)  // manufacturer id
		r.Skip(20) // terminal model
		r.Skip(7)  // terminal id
		setString(p, protocol.KeyICCID, hexDump(r.Read(10)))
		return one(p, nil)

	case typ == msgLocationReport:
		d.sendGeneralResponse(typ, index)
		p, err := d.decodeLocation(r)
		if err != nil {
			return nil, err
		}
		d.requestAttachments(p)
		return one(p, nil)

	case typ == msgLocationQueryResponse:
		r.U16() // response serial number
		return one(d.decodeLocation(r))

	case typ == msgLocationReport2 || typ == msgLocationReportBlind:
		if check(attribute, 15) {
			d.sendGeneralResponse2(typ)
		}
		return one(d.decodeLocation2(r, typ))

	case typ == msgLocationBatch2 && bodyLength == 7:
		d.sendGeneralResponse(typ, index)
		p := d.newPosition()
		p.Set(protocol.KeyBatteryLevel, int(r.U8()))
		t := readDate(r, d.loc)
		getLastLocation(p, &t)
		return one(p, nil)

	case typ == msgLocationBatch || typ == msgLocationBatch2:
		d.sendGeneralResponse(typ, index)
		return d.decodeLocationBatch(r, typ)

	case typ == msgTimeSyncRequest:
		now := d.s.Time()
		data := []byte{byte(now.Year() >> 8), byte(now.Year()), byte(now.Month()), byte(now.Day()),
			byte(now.Hour()), byte(now.Minute()), byte(now.Second()), resultSuccess}
		d.respond(msgTimeSyncResponse, false, data)

	case typ == msgAcceleration:
		p := d.newPosition()
		getLastLocation(p, nil)
		var sb strings.Builder
		sb.WriteString("[")
		for r.Err() == nil && r.Remaining() > 2 {
			r.Skip(6) // time
			if sb.Len() > 1 {
				sb.WriteString(",")
			}
			x, y, z := readSignedWord(r), readSignedWord(r), readSignedWord(r)
			fmt.Fprintf(&sb, "[%d,%d,%d]", x, y, z)
		}
		sb.WriteString("]")
		setString(p, protocol.KeyGSensor, sb.String())
		return one(p, nil)

	case typ == msgTransparent:
		d.sendGeneralResponse(typ, index)
		return one(d.decodeTransparent(r))

	case typ == msgCommandResponse:
		p := d.newPosition()
		getLastLocation(p, nil)
		n := int(r.I32())
		if n < 0 {
			return nil, errMalformed
		}
		setString(p, protocol.KeyResult, latin1(r.Read(n)))
		return one(p, nil)

	case typ == msgDriverIdentity:
		p := d.newPosition()
		getLastLocation(p, nil)
		p.Set("cardStatus", int(r.U8()))
		p.DeviceTime = readDate(r, d.loc)
		p.Set("cardResult", int(r.U8()))
		setString(p, "driver", latin1(r.Read(int(r.U8()))))
		setString(p, "cardCode", javaTrim(latin1(r.Read(20))))
		setString(p, "cardAgency", latin1(r.Read(int(r.U8()))))
		setString(p, "cardValidity", hexDump(r.Read(4)))
		return one(p, nil)

	case typ == msgParameterQueryResponse:
		p := d.newPosition()
		getLastLocation(p, nil)
		r.U16() // response serial number
		r.U8()  // parameter count
		for r.Err() == nil && r.Remaining()-2 >= 5 {
			subtype := int(r.I32())
			length := int(r.U8())
			endIndex := r.Offset() + length
			if endIndex > r.Len()-2 {
				break
			}
			switch subtype {
			case 0x0001:
				p.Set("heartbeatInterval", int64(r.U32()))
			case 0x0010:
				setString(p, "apn", gbk(r.Read(length)))
			case 0x0013:
				setString(p, "server", gbk(r.Read(length)))
			case 0x0018:
				p.Set("port", int64(r.U32()))
			case 0x0027:
				p.Set("sleepReportInterval", int64(r.U32()))
			case 0x0028:
				p.Set("emergencyReportInterval", int64(r.U32()))
			case 0x0029:
				p.Set("defaultReportInterval", int64(r.U32()))
			case 0x0055:
				p.Set("overspeedThreshold", int64(r.U32()))
			case 0x0056:
				p.Set("speedLimitDuration", int64(r.U32()))
			case 0x0080:
				p.Set(protocol.KeyOdometer, int64(r.U32())*100)
			case 0x0083:
				setString(p, "plateNumber", javaTrim(gbk(r.Read(length))))
			}
			r.Seek(endIndex)
		}
		return one(p, nil)
	}
	return nil, nil
}
