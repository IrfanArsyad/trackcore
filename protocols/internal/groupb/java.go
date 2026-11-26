package groupb

// Java/upstream semantics helpers. Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.model.ExtendedModel (set* null/empty handling),
// org.traccar.BaseProtocol.sendDataCommand (custom command fallback) and
// java.lang.String.split@45ae7321.

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
)

// Split is Java s.split(sep) for a literal (non-regex) separator: trailing
// empty strings are removed; an input without separator is returned whole.
func Split(s, sep string) []string { return SplitN(s, sep, 0) }

// SplitN is Java s.split(sep, limit) for a literal separator.
func SplitN(s, sep string, limit int) []string {
	if sep == "" || !strings.Contains(s, sep) {
		return []string{s}
	}
	var parts []string
	if limit > 0 {
		parts = strings.SplitN(s, sep, limit)
	} else {
		parts = strings.Split(s, sep)
	}
	if limit == 0 {
		parts = trimTrailingEmpty(parts)
	}
	return parts
}

// SplitRegexp is Java s.split(regex) (limit 0).
func SplitRegexp(s string, re *regexp.Regexp) []string { return SplitRegexpN(s, re, 0) }

// SplitRegexpN is Java s.split(regex, limit).
func SplitRegexpN(s string, re *regexp.Regexp, limit int) []string {
	idx := re.FindAllStringIndex(s, -1)
	if len(idx) == 0 {
		return []string{s}
	}
	var parts []string
	start := 0
	for _, m := range idx {
		if limit > 0 && len(parts) == limit-1 {
			break
		}
		if m[1] == 0 { // zero-width match at the beginning yields no leading empty
			continue
		}
		parts = append(parts, s[start:m[0]])
		start = m[1]
	}
	if start == 0 && len(parts) == 0 {
		return []string{s}
	}
	parts = append(parts, s[start:])
	if limit == 0 {
		parts = trimTrailingEmpty(parts)
	}
	return parts
}

func trimTrailingEmpty(parts []string) []string {
	n := len(parts)
	for n > 0 && parts[n-1] == "" {
		n--
	}
	return parts[:n]
}

// SetString is ExtendedModel.set(String, String): empty values are ignored.
func SetString(p *protocol.Position, key, v string) {
	if v != "" {
		p.Set(key, v)
	}
}

// LastLocation is BaseProtocolDecoder.getLastLocation: the position is
// marked outdated (the ingest pipeline fills the last known fix); a
// non-nil deviceTime becomes the device time.
func LastLocation(p *protocol.Position, deviceTime *time.Time) {
	p.Outdated = true
	if deviceTime != nil {
		p.DeviceTime = *deviceTime
	}
}

// CustomText renders a custom command for a protocol whose pipeline has a
// StringEncoder (BaseProtocol.sendDataCommand: "\\r"/"\\n" escapes become
// CR/LF).
func CustomText(cmd protocol.Command) ([]byte, error) {
	data, ok := cmd.Attributes[protocol.CommandKeyData].(string)
	if !ok {
		return nil, fmt.Errorf("%w: custom command requires attribute data", protocol.ErrInvalidFrame)
	}
	data = strings.ReplaceAll(data, `\r`, "\r")
	data = strings.ReplaceAll(data, `\n`, "\n")
	return []byte(data), nil
}

// CustomHex renders a custom command for a binary pipeline
// (BaseProtocol.sendDataCommand: data is hex).
func CustomHex(cmd protocol.Command) ([]byte, error) {
	data, ok := cmd.Attributes[protocol.CommandKeyData].(string)
	if !ok {
		return nil, fmt.Errorf("%w: custom command requires attribute data", protocol.ErrInvalidFrame)
	}
	b, err := binary.ParseHex(data)
	if err != nil {
		return nil, fmt.Errorf("%w: custom command data is not hex", protocol.ErrInvalidFrame)
	}
	return b, nil
}

// Latin1 converts bytes to a string the way Netty's default StringDecoder
// does for upstream text protocols (ISO-8859-1 / default charset): each byte
// becomes one rune so that len(runes) == len(bytes).
func Latin1(b []byte) string { return binary.Latin1(b) }

// Latin1Bytes converts an ISO-8859-1 string back to bytes (StringEncoder);
// runes above 0xFF become '?'.
func Latin1Bytes(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		if r > 0xff {
			out = append(out, '?')
		} else {
			out = append(out, byte(r))
		}
	}
	return out
}
