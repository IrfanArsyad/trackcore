package groupc

// Value, framing and bit helpers shared by the group C ports.
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.helper.BitUtil,
// org.traccar.model.ExtendedModel (null-tolerant setters),
// org.traccar.CharacterDelimiterFrameDecoder (Netty DelimiterBasedFrameDecoder
// semantics) and BaseProtocolDecoder.getTimeZone @45ae7321.

import (
	"bytes"
	"encoding/hex"
	"strings"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
)

// NewPosition returns a position with an allocated attribute map.
func NewPosition() *protocol.Position {
	return &protocol.Position{Attributes: map[string]any{}}
}

// SetString mirrors ExtendedModel.set(String, String): null/empty is ignored.
func SetString(p *protocol.Position, key, v string) {
	if v != "" {
		p.Set(key, v)
	}
}

// SetTime mirrors Position.setTime: device and fix time.
func SetTime(p *protocol.Position, t time.Time) {
	p.DeviceTime = t
	p.FixTime = t
}

// LastLocation mirrors BaseProtocolDecoder.getLastLocation (v6.17.0): the
// position is outdated (the gateway fills the last known fix) and the device
// time is set when known.
func LastLocation(p *protocol.Position, deviceTime *time.Time) {
	p.Outdated = true
	if deviceTime != nil {
		p.DeviceTime = *deviceTime
	}
}

// SpeedKnots stores a speed given in knots (upstream Position.speed unit)
// as m/s.
func SpeedKnots(p *protocol.Position, knots float64) { p.Speed = protocol.MpsFromKnots(knots) }

// TimeZoneOption resolves upstream getTimeZone(deviceId[, default]): the
// "timezone" protocol option (decoder.timezone device/config attribute),
// else def ("" = UTC).
func TimeZoneOption(s *protocol.Session, def string) *time.Location {
	return Zone(s.Option("timezone", def))
}

// MCC/MNC defaults for CellTower.fromLacCid (geolocation.mcc/mnc options).
func MCC(s *protocol.Session) int { return intOption(s, "mcc") }

// MNC returns the geolocation.mnc option (0 when unset).
func MNC(s *protocol.Session) int { return intOption(s, "mnc") }

func intOption(s *protocol.Session, key string) int {
	v, err := ParseJavaInt(s.Option(key, ""), 10)
	if err != nil {
		return 0
	}
	return v
}

// CellFromLacCid is CellTower.fromLacCid(config, lac, cid).
func CellFromLacCid(s *protocol.Session, lac int, cid int64) protocol.CellTower {
	return protocol.CellTower{MCC: MCC(s), MNC: MNC(s), LAC: int64(lac), CellID: cid}
}

// NetworkOf returns a network holding the given towers.
func NetworkOf(cells ...protocol.CellTower) *protocol.Network {
	return &protocol.Network{CellTowers: cells}
}

// SignalStrength mirrors CellTower.setSignalStrength: positive values are negated.
func SignalStrength(v int) int {
	if v > 0 {
		return -v
	}
	return v
}

// FrameDelimited is the frame step of CharacterDelimiterFrameDecoder /
// DelimiterBasedFrameDecoder: the frame ends at the delimiter producing the
// shortest frame (first listed wins ties); the returned length includes the
// delimiter. Data without a delimiter beyond max is ErrFrameTooLarge (Netty
// TooLongFrameException; the gateway closes the connection).
func FrameDelimited(buf []byte, max int, delims ...string) (int, error) {
	ds := make([][]byte, len(delims))
	for i, d := range delims {
		ds[i] = []byte(d)
	}
	return framing.DelimitedAny(buf, ds, max)
}

// StripDelimiter removes the trailing delimiter of a frame produced by
// FrameDelimited (stripDelimiter=true upstream). The delimiter that ended the
// frame is the longest listed delimiter the frame ends with.
func StripDelimiter(frame []byte, delims ...string) []byte {
	best := 0
	for _, d := range delims {
		if len(d) > best && bytes.HasSuffix(frame, []byte(d)) {
			best = len(d)
		}
	}
	return frame[:len(frame)-best]
}

// EndsWithAny reports whether b ends with one of the delimiters.
func EndsWithAny(b []byte, delims ...string) bool {
	for _, d := range delims {
		if d != "" && bytes.HasSuffix(b, []byte(d)) {
			return true
		}
	}
	return false
}

// ParseHex is DataConverter.parseHex; ok is false on invalid hex.
func ParseHex(s string) ([]byte, bool) {
	b, err := hex.DecodeString(s)
	return b, err == nil
}

// HexUpper renders bytes like DataConverter.printHex (lower case upstream
// uses ByteBufUtil.hexDump); provided for both.
func HexUpper(b []byte) string { return strings.ToUpper(hex.EncodeToString(b)) }

// BitCheck is BitUtil.check(number, index).
func BitCheck(n int64, i uint) bool { return n&(1<<i) != 0 }

// BitBetween is BitUtil.between(number, from, to).
func BitBetween(n int64, from, to uint) int64 { return (n >> from) & ((1 << (to - from)) - 1) }

// BitFrom is BitUtil.from(number, from).
func BitFrom(n int64, from uint) int64 { return n >> from }

// BitTo is BitUtil.to(number, to).
func BitTo(n int64, to uint) int64 { return BitBetween(n, 0, to) }

// Latin1 converts bytes to a string one rune per byte (ISO-8859-1), for
// decoders whose upstream string conversion is US_ASCII/ISO-8859-1 and whose
// output must not contain invalid UTF-8.
func Latin1(b []byte) string {
	for _, c := range b {
		if c >= 0x80 {
			r := make([]rune, len(b))
			for i, c := range b {
				r[i] = rune(c)
			}
			return string(r)
		}
	}
	return string(b)
}

// Split is Java String.split for a literal (non-regex) separator: without
// a match the input is returned whole, otherwise trailing empty strings are
// removed (",,".split(",") is empty, "".split(",") is [""]).
func Split(s, sep string) []string {
	if sep == "" || !strings.Contains(s, sep) {
		return []string{s}
	}
	parts := strings.Split(s, sep)
	n := len(parts)
	for n > 0 && parts[n-1] == "" {
		n--
	}
	return parts[:n]
}

// SplitN is Java String.split(sep, limit) for a literal separator and a
// positive limit (trailing empty strings are kept).
func SplitN(s, sep string, limit int) []string {
	return strings.SplitN(s, sep, limit)
}

// JavaTrim is String.trim(): removes leading/trailing chars <= ' '.
func JavaTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r <= ' ' })
}

// Delimited describes a CharacterDelimiterFrameDecoder / LineBasedFrameDecoder
// pipeline stage: Frame returns frames including the delimiter, Payload
// returns what the upstream decoder receives (delimiter stripped when Strip,
// UDP datagrams untouched because upstream has no frame decoder there).
type Delimited struct {
	Delims []string
	Strip  bool
	// Max is the upstream maxFrameLength (frame length without delimiter).
	Max int
}

// Frame is the frame step.
func (d Delimited) Frame(buf []byte) (int, error) { return FrameDelimited(buf, d.Max, d.Delims...) }

// Payload returns the decoder input for a frame.
func (d Delimited) Payload(frame []byte, s *protocol.Session) []byte {
	if d.Strip && (s == nil || s.Transport != protocol.UDP) {
		return StripDelimiter(frame, d.Delims...)
	}
	return frame
}

// Terminated reports whether b ends with one of the delimiters.
func (d Delimited) Terminated(b []byte) bool { return EndsWithAny(b, d.Delims...) }

// MaxFrame is the TrackCore frame bound (payload bound plus the longest
// delimiter).
func (d Delimited) MaxFrame() int {
	longest := 0
	for _, s := range d.Delims {
		if len(s) > longest {
			longest = len(s)
		}
	}
	return d.Max + longest
}

// Line is LineBasedFrameDecoder(max): lines end at "\n" or "\r\n" and are
// stripped.
func Line(max int) Delimited { return Delimited{Delims: []string{"\r\n", "\n"}, Strip: true, Max: max} }

// ASCII is ByteBuf.toString(US_ASCII) / StringDecoder(US_ASCII): bytes
// >= 0x80 decode to U+FFFD.
func ASCII(b []byte) string {
	for _, c := range b {
		if c >= 0x80 {
			var sb strings.Builder
			sb.Grow(len(b) + 16)
			for _, c := range b {
				if c >= 0x80 {
					sb.WriteRune(0xFFFD)
				} else {
					sb.WriteByte(c)
				}
			}
			return sb.String()
		}
	}
	return string(b)
}
