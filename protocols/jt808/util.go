// Ported from Traccar v6.17.0 (Apache-2.0) helpers used by
// org.traccar.protocol.Jt808ProtocolDecoder@45ae7321: BcdUtil, BitUtil,
// DateBuilder, StringUtil, BufferUtil, Checksum.luhn and the Java/Netty
// string semantics the decoder relies on.

package jt808

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
)

// errMalformed marks Java runtime exceptions (NumberFormatException,
// IndexOutOfBoundsException) that abort upstream decoding of a message.
var errMalformed = fmt.Errorf("%w: jt808 malformed body", protocol.ErrInvalidFrame)

func check(v uint64, bit int) bool { return binary.Check(v, bit) }

// latin1 mirrors Netty readCharSequence/toString with US_ASCII (bytes map
// to U+0000..U+00FF, see ByteBufUtil.decodeString fast path).
func latin1(b []byte) string { return binary.Latin1(b) }

// javaUTF8 decodes like new String(bytes, UTF_8): every malformed byte
// becomes U+FFFD.
func javaUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		sb.WriteRune(r)
		b = b[n:]
	}
	return sb.String()
}

// utf16BE decodes like new String(bytes, UTF_16BE).
func utf16BE(b []byte) string {
	u := make([]uint16, 0, len(b)/2+1)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
	}
	s := string(utf16.Decode(u))
	if len(b)%2 != 0 {
		s += "�"
	}
	return s
}

// gbk decodes like new String(bytes, "GBK") (malformed sequences become U+FFFD).
func gbk(b []byte) string {
	out, err := simplifiedchinese.GBK.NewDecoder().Bytes(b)
	if err != nil {
		return latin1(b)
	}
	return string(out)
}

// gbkEncode encodes like String.getBytes("GBK"); unmappable runes become '?'.
func gbkEncode(s string) []byte {
	enc := simplifiedchinese.GBK.NewEncoder()
	var out []byte
	for _, r := range s {
		b, err := enc.Bytes([]byte(string(r)))
		if err != nil || len(b) == 0 {
			out = append(out, '?')
			continue
		}
		out = append(out, b...)
	}
	return out
}

// javaTrim mirrors String.trim (strips chars <= ' ' at both ends).
func javaTrim(s string) string {
	start, end := 0, len(s)
	for start < end && s[start] <= ' ' {
		start++
	}
	for end > start && s[end-1] <= ' ' {
		end--
	}
	return s[start:end]
}

// javaSplit mirrors String.split(literal) (trailing empty strings removed).
func javaSplit(s, sep string) []string {
	if !strings.Contains(s, sep) {
		return []string{s}
	}
	parts := strings.Split(s, sep)
	for len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// parseDouble mirrors Double.parseDouble (leading/trailing whitespace allowed).
func parseDouble(s string) (float64, error) {
	v, err := strconv.ParseFloat(javaTrim(s), 64)
	if err != nil {
		return 0, errMalformed
	}
	return v, nil
}

// parseInt mirrors Integer.parseInt.
func parseInt(s string) (int, error) {
	v, err := strconv.ParseInt(s, 10, 32)
	if err != nil {
		return 0, errMalformed
	}
	return int(v), nil
}

// stripLeading mirrors StringUtil.stripLeading (keeps at least one char).
func stripLeading(c byte, v string) string {
	start := 0
	for start < len(v)-1 && v[start] == c {
		start++
	}
	return v[start:]
}

// stripTrailing mirrors StringUtil.stripTrailing (keeps at least one char).
func stripTrailing(c byte, v string) string {
	end := len(v)
	for end > 1 && v[end-1] == c {
		end--
	}
	return v[:end]
}

// isPrintable mirrors BufferUtil.isPrintable at the reader offset (signed bytes).
func isPrintable(r *binary.Reader, n int) bool {
	rest := r.Rest()
	for i := 0; i < n; i++ {
		if i >= len(rest) {
			r.SetErr(errMalformed) // getByte out of range
			return false
		}
		b := rest[i]
		if int8(b) < 32 && b != '\r' && b != '\n' {
			return false
		}
	}
	return true
}

func hexDump(b []byte) string { return hex.EncodeToString(b) }

// bcd mirrors BcdUtil.readInteger.
func bcd(r *binary.Reader, digits int) int { return int(r.BCD(digits)) }

// dateBuilder mirrors DateBuilder (2-digit years + 2000, lenient calendar).
func dateBuilder(loc *time.Location, year, month, day, hour, minute, second int) time.Time {
	if year < 100 {
		year += 2000
	}
	return time.Date(year, time.Month(month), day, hour, minute, second, 0, loc).UTC()
}

// readDate ports Jt808ProtocolDecoder.readDate (BCD yyMMddHHmmss).
func readDate(r *binary.Reader, loc *time.Location) time.Time {
	y, mo, d := bcd(r, 2), bcd(r, 2), bcd(r, 2)
	h, mi, s := bcd(r, 2), bcd(r, 2), bcd(r, 2)
	return dateBuilder(loc, y, mo, d, h, mi, s)
}

// readSignedWord ports Jt808ProtocolDecoder.readSignedWord (sign-magnitude).
func readSignedWord(r *binary.Reader) int {
	v := int(r.U16())
	if v&0x8000 != 0 {
		return -(v & 0x7fff)
	}
	return v & 0x7fff
}

// luhn mirrors Checksum.luhn.
func luhn(imei int64) int64 {
	var sum int64
	remain := imei
	for i := 0; remain != 0; i++ {
		digit := remain % 10
		if i%2 == 0 {
			digit *= 2
			if digit >= 10 {
				digit = 1 + digit%10
			}
		}
		sum += digit
		remain /= 10
	}
	return (10 - sum%10) % 10
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// decodeID ports Jt808ProtocolDecoder.decodeId.
func decodeID(id []byte) string {
	serial := hexDump(id)
	if allDigits(serial) {
		return serial
	}
	if len(id) < 6 {
		return serial
	}
	imei := int64(id[0])<<8 | int64(id[1])
	imei = imei<<32 + (int64(id[2])<<24 | int64(id[3])<<16 | int64(id[4])<<8 | int64(id[5]))
	return strconv.FormatInt(imei, 10) + strconv.FormatInt(luhn(imei), 10)
}

var errBadID = errors.New("jt808: unique id cannot be encoded")

// encodeID ports Jt808ProtocolDecoder.encodeId.
func encodeID(uniqueID string, length int) ([]byte, error) {
	if length == 10 {
		s := uniqueID
		if len(s) < 20 {
			s = strings.Repeat("0", 20-len(s)) + s
		}
		return parseHex(s)
	}
	if len(uniqueID)%2 == 0 {
		return parseHex(uniqueID)
	}
	imei, err := strconv.ParseInt(uniqueID[:len(uniqueID)-1], 10, 64)
	if err != nil {
		return nil, errBadID
	}
	return []byte{byte(imei >> 40), byte(imei >> 32), byte(imei >> 24), byte(imei >> 16), byte(imei >> 8), byte(imei)}, nil
}

// parseHex mirrors DataConverter.parseHex (strict hex).
func parseHex(s string) ([]byte, error) {
	b, err := hex.DecodeString(s)
	if err != nil {
		return nil, errBadID
	}
	return b, nil
}

// parseZone mirrors TimeZone.getTimeZone: IANA ids and GMT/UTC±H[:MM]
// custom ids; unknown ids fall back to GMT like Java.
func parseZone(name string) *time.Location {
	if loc, err := time.LoadLocation(name); err == nil && name != "" && name != "Local" {
		return loc
	}
	n := name
	for _, p := range []string{"GMT", "UTC"} {
		n = strings.TrimPrefix(n, p)
	}
	if len(n) >= 2 && (n[0] == '+' || n[0] == '-') {
		body := n[1:]
		h, m := 0, 0
		var err error
		if i := strings.IndexByte(body, ':'); i >= 0 {
			h, err = strconv.Atoi(body[:i])
			if err == nil {
				m, err = strconv.Atoi(body[i+1:])
			}
		} else if len(body) > 2 {
			h, err = strconv.Atoi(body[:len(body)-2])
			if err == nil {
				m, err = strconv.Atoi(body[len(body)-2:])
			}
		} else {
			h, err = strconv.Atoi(body)
		}
		if err == nil && h <= 23 && m <= 59 {
			off := (h*60 + m) * 60
			if n[0] == '-' {
				off = -off
			}
			return time.FixedZone(name, off)
		}
	}
	return time.UTC
}

// setString mirrors ExtendedModel.set(String, String): empty values are ignored.
func setString(p *protocol.Position, key, v string) {
	if v != "" {
		p.Set(key, v)
	}
}

// getLastLocation mirrors BaseProtocolDecoder.getLastLocation.
func getLastLocation(p *protocol.Position, deviceTime *time.Time) {
	p.Outdated = true
	if deviceTime != nil {
		p.DeviceTime = *deviceTime
	}
}

func setTime(p *protocol.Position, t time.Time) {
	p.FixTime = t
	p.DeviceTime = t
}

func xor(b []byte) byte {
	var x byte
	for _, c := range b {
		x ^= c
	}
	return x
}
