package gl200

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.helper.{PatternBuilder,
// Parser,DateBuilder,BitUtil,BitBuffer,UnitsConverter}@45ae7321 plus the
// java.lang/io.netty semantics the Gl200 decoders rely on (String.split,
// Integer.parseInt, Double.parseDouble, ByteBuf reads that throw on
// underflow, DateTimeFormatter "yyyyMMddHHmmss").
//
// Material modification: Java exceptions are modelled as Go panics of type
// javaError (or runtime index errors) that Adapter.Decode recovers into
// protocol.ErrInvalidFrame, which is how a Netty pipeline drops a message
// whose decoder threw.

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// javaError is a decoder exception (NumberFormatException,
// IndexOutOfBoundsException, DateTimeParseException...).
type javaError string

func (e javaError) Error() string { return string(e) }

func throw(msg string) { panic(javaError(msg)) }

// ---- java.lang.String -------------------------------------------------------

// javaSplit is String.split(sep) for a literal single-character regex: empty
// trailing strings are removed; an input without separator yields itself.
func javaSplit(s, sep string) []string {
	parts := strings.Split(s, sep)
	if len(parts) == 1 {
		return parts
	}
	n := len(parts)
	for n > 0 && parts[n-1] == "" {
		n--
	}
	return parts[:n]
}

// javaString renders raw frame bytes like Netty ByteBuf.toString(US_ASCII):
// every byte >= 0x80 becomes U+FFFD. Decoding keeps raw bytes (one byte per
// Java char, so lengths and regex widths agree); values stored in attributes
// are converted with javaString.
func javaString(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			var b strings.Builder
			b.Grow(len(s) + 8)
			for j := 0; j < len(s); j++ {
				if s[j] >= 0x80 {
					b.WriteRune(utf8.RuneError)
				} else {
					b.WriteByte(s[j])
				}
			}
			return b.String()
		}
	}
	return s
}

func substring(s string, from, to int) string {
	if from < 0 || to > len(s) || from > to {
		throw("StringIndexOutOfBoundsException")
	}
	return s[from:to]
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// formatMac is mac.replaceAll("(..)", "$1:") followed by substring(0, len-1).
func formatMac(s string) string {
	var b strings.Builder
	i := 0
	for ; i+2 <= len(s); i += 2 {
		b.WriteString(s[i : i+2])
		b.WriteByte(':')
	}
	b.WriteString(s[i:])
	m := b.String()
	return javaString(substring(m, 0, len(m)-1))
}

// ---- java.lang.Integer / Long / Double ---------------------------------------

// parseInt is Integer.parseInt(s, radix) (ASCII digits, optional sign, int32 range).
func parseInt(s string, radix int) int {
	v, err := strconv.ParseInt(s, radix, 32)
	if err != nil {
		throw("NumberFormatException")
	}
	return int(v)
}

// parseLong is Long.parseLong(s, radix).
func parseLong(s string, radix int) int64 {
	v, err := strconv.ParseInt(s, radix, 64)
	if err != nil {
		throw("NumberFormatException")
	}
	return v
}

var javaDoubleRe = regexp.MustCompile(`^[+-]?(?:NaN|Infinity|(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?[fFdD]?)$`)

// parseDouble is Double.parseDouble for decimal input (leading/trailing
// characters <= ' ' trimmed, optional f/F/d/D suffix, NaN, Infinity;
// hexadecimal floating literals are not accepted).
func parseDouble(s string) float64 {
	s = strings.TrimFunc(s, func(r rune) bool { return r <= ' ' })
	if !javaDoubleRe.MatchString(s) {
		throw("NumberFormatException")
	}
	neg := strings.HasPrefix(s, "-")
	body := strings.TrimLeft(s, "+-")
	switch body {
	case "NaN":
		return math.NaN()
	case "Infinity":
		if neg {
			return math.Inf(-1)
		}
		return math.Inf(1)
	}
	if last := s[len(s)-1]; last == 'f' || last == 'F' || last == 'd' || last == 'D' {
		s = s[:len(s)-1]
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
			return v // Java returns ±Infinity / ±0 on overflow/underflow
		}
		throw("NumberFormatException")
	}
	return v
}

// d2i is the Java (int) cast of a double (saturating, NaN -> 0).
func d2i(v float64) int {
	switch {
	case math.IsNaN(v):
		return 0
	case v >= math.MaxInt32:
		return math.MaxInt32
	case v <= math.MinInt32:
		return math.MinInt32
	}
	return int(int32(v))
}

// d2l is the Java (long) cast of a double.
func d2l(v float64) int64 {
	switch {
	case math.IsNaN(v):
		return 0
	case v >= math.MaxInt64:
		return math.MaxInt64
	case v <= math.MinInt64:
		return math.MinInt64
	}
	return int64(v)
}

// msFromHours is UnitsConverter.msFromHours.
func msFromHours(v float64) int64 { return d2l(v * 3600000) }

// ---- BitUtil -------------------------------------------------------------

func check(v int64, i int) bool { return v&(int64(1)<<uint(i)) != 0 }

func between(v int64, from, to int) int64 {
	return (v >> uint(from)) & ((int64(1) << uint(to-from)) - 1)
}

// ---- DateTimeFormatter "yyyyMMddHHmmss" (UTC, ResolverStyle.SMART) -----------

// parseDate is DateUtil.parse(DATE_FORMAT, value): exactly 14 digits; month
// 1-12, day 1-31 (clamped to the month length, SMART resolver), hour 0-23 or
// 24:00:00 (end of day), minute/second 0-59.
func parseDate(s string) time.Time {
	if len(s) != 14 || !allDigits(s) {
		throw("DateTimeParseException")
	}
	n := func(a, b int) int { v, _ := strconv.Atoi(s[a:b]); return v }
	y, mo, d, h, mi, se := n(0, 4), n(4, 6), n(6, 8), n(8, 10), n(10, 12), n(12, 14)
	if y == 0 || mo < 1 || mo > 12 || d < 1 || d > 31 || mi > 59 || se > 59 || h > 24 || (h == 24 && (mi != 0 || se != 0)) {
		throw("DateTimeParseException")
	}
	if last := time.Date(y, time.Month(mo)+1, 0, 0, 0, 0, 0, time.UTC).Day(); d > last {
		d = last
	}
	return time.Date(y, time.Month(mo), d, h, mi, se, 0, time.UTC)
}

// dateBuilder is DateBuilder (UTC, lenient Calendar normalisation).
func dateBuilder(year, month, day, hour, minute, second int) time.Time {
	if year < 100 {
		year += 2000
	}
	return time.Date(year, time.Month(month), day, hour, minute, second, 0, time.UTC)
}

// ---- PatternBuilder ----------------------------------------------------------

type patternBuilder struct{ fragments []string }

func newPattern() *patternBuilder { return &patternBuilder{} }

var (
	trailingBar = regexp.MustCompile(`\|$`)
	leadingBar  = regexp.MustCompile(`^\|`)
	textEscape  = regexp.MustCompile(`([\\.\[{()*+?^$|])`)
)

func (p *patternBuilder) add(s string) *patternBuilder {
	p.fragments = append(p.fragments, s)
	return p
}

func (p *patternBuilder) optional() *patternBuilder { return p.optionalN(1) }

func (p *patternBuilder) optionalN(count int) *patternBuilder {
	i := len(p.fragments) - count
	p.fragments = append(p.fragments[:i], append([]string{"(?:"}, p.fragments[i:]...)...)
	return p.add(")?")
}

func (p *patternBuilder) expression(s string) *patternBuilder {
	return p.add(trailingBar.ReplaceAllString(s, `\|`))
}

func (p *patternBuilder) text(s string) *patternBuilder {
	return p.add(textEscape.ReplaceAllString(s, `\$1`))
}

func (p *patternBuilder) number(s string) *patternBuilder {
	s = strings.ReplaceAll(s, "dddd", "d{4}")
	s = strings.ReplaceAll(s, "ddd", "d{3}")
	s = strings.ReplaceAll(s, "dd", "d{2}")
	s = strings.ReplaceAll(s, "xxxx", "x{4}")
	s = strings.ReplaceAll(s, "xxx", "x{3}")
	s = strings.ReplaceAll(s, "xx", "x{2}")
	s = strings.ReplaceAll(s, "d", `\d`)
	s = strings.ReplaceAll(s, "x", "[0-9a-fA-F]")
	s = strings.ReplaceAll(s, ".", `\.`)
	s = trailingBar.ReplaceAllString(s, `\|`)
	s = leadingBar.ReplaceAllString(s, `\|`)
	return p.add(s)
}

func (p *patternBuilder) any() *patternBuilder        { return p.add(".*") }
func (p *patternBuilder) or() *patternBuilder         { return p.add("|") }
func (p *patternBuilder) groupBegin() *patternBuilder { return p.expression("(?:") }
func (p *patternBuilder) groupEnd(s string) *patternBuilder {
	return p.expression(")" + s)
}

func (p *patternBuilder) String() string { return strings.Join(p.fragments, "") }

// compile returns a Pattern.compile(..., DOTALL) equivalent anchored for
// Matcher.matches() (Go's leftmost-first submatch semantics equal Java's
// backtracking choice).
func (p *patternBuilder) compile() *regexp.Regexp {
	return regexp.MustCompile(`(?s)\A(?:` + p.String() + `)\z`)
}

// ---- Parser --------------------------------------------------------------

// parser is org.traccar.helper.Parser over a full match. Groups that did not
// participate are null (absent), which Parser treats like empty strings.
type parser struct {
	pos    int
	groups []string
	set    []bool
	ok     bool
}

func newParser(re *regexp.Regexp, input string) *parser {
	p := &parser{}
	idx := re.FindStringSubmatchIndex(input)
	if idx == nil {
		return p
	}
	p.ok = true
	n := len(idx) / 2
	p.groups = make([]string, n)
	p.set = make([]bool, n)
	for i := 0; i < n; i++ {
		if idx[2*i] >= 0 {
			p.groups[i] = input[idx[2*i]:idx[2*i+1]]
			p.set[i] = true
		}
	}
	return p
}

func (p *parser) matches() bool {
	p.pos = 1
	return p.ok
}

func (p *parser) group(i int) (string, bool) {
	if i < 0 || i >= len(p.groups) {
		throw("IndexOutOfBoundsException: no group")
	}
	return p.groups[i], p.set[i]
}

func (p *parser) hasNextN(n int) bool {
	for i := p.pos; i < p.pos+n; i++ {
		v, ok := p.group(i)
		if !ok || v == "" {
			p.pos += n
			return false
		}
	}
	return true
}

func (p *parser) hasNext() bool { return p.hasNextN(1) }

// next returns the next group; ok=false is Java null.
func (p *parser) next() (string, bool) {
	v, ok := p.group(p.pos)
	p.pos++
	return v, ok
}

// nextString is next() where a null group throws (callers that pass the
// value to a parse method) - Integer.parseInt(null) throws.
func (p *parser) nextString() string {
	v, ok := p.next()
	if !ok {
		throw("NumberFormatException: null")
	}
	return v
}

// nextInt is Parser.nextInt(): (value, present).
func (p *parser) nextInt() (int, bool) {
	if p.hasNext() {
		return parseInt(p.nextString(), 10), true
	}
	return 0, false
}

func (p *parser) nextIntDef(def int) int {
	if v, ok := p.nextInt(); ok {
		return v
	}
	return def
}

func (p *parser) nextHexInt() (int, bool) {
	if p.hasNext() {
		return parseInt(p.nextString(), 16), true
	}
	return 0, false
}

func (p *parser) nextDouble() (float64, bool) {
	if p.hasNext() {
		return parseDouble(p.nextString()), true
	}
	return 0, false
}

func (p *parser) nextDoubleDef(def float64) float64 {
	if v, ok := p.nextDouble(); ok {
		return v
	}
	return def
}

// nextDateTime is Parser.nextDateTime() (YMD_HMS, UTC).
func (p *parser) nextDateTime() time.Time {
	y := p.nextIntDef(0)
	mo := p.nextIntDef(0)
	d := p.nextIntDef(0)
	h := p.nextIntDef(0)
	mi := p.nextIntDef(0)
	s := p.nextIntDef(0)
	if y >= 0 && y < 100 {
		y += 2000
	}
	return dateBuilder(y, mo, d, h, mi, s)
}

// ---- io.netty.buffer.ByteBuf (read side) ------------------------------------

// byteBuf is a read cursor over a frame whose reads throw on underflow like
// Netty (IndexOutOfBoundsException) instead of returning zero values.
type byteBuf struct {
	b   []byte
	off int
}

func (r *byteBuf) need(n int) {
	if n < 0 || r.off+n > len(r.b) {
		throw("IndexOutOfBoundsException")
	}
}

func (r *byteBuf) readerIndex() int { return r.off }

func (r *byteBuf) setReaderIndex(i int) {
	if i < 0 || i > len(r.b) {
		throw("IndexOutOfBoundsException")
	}
	r.off = i
}

func (r *byteBuf) skip(n int) { r.need(n); r.off += n }

func (r *byteBuf) slice(n int) []byte {
	r.need(n)
	s := r.b[r.off : r.off+n]
	r.off += n
	return s
}

func (r *byteBuf) u8() int { r.need(1); v := r.b[r.off]; r.off++; return int(v) }

func (r *byteBuf) getU8(i int) int {
	if i < 0 || i >= len(r.b) {
		throw("IndexOutOfBoundsException")
	}
	return int(r.b[i])
}

func (r *byteBuf) u16() int { b := r.slice(2); return int(b[0])<<8 | int(b[1]) }

func (r *byteBuf) i16() int { return int(int16(r.u16())) }

func (r *byteBuf) u24() int { b := r.slice(3); return int(b[0])<<16 | int(b[1])<<8 | int(b[2]) }

func (r *byteBuf) u32() int64 {
	b := r.slice(4)
	return int64(b[0])<<24 | int64(b[1])<<16 | int64(b[2])<<8 | int64(b[3])
}

func (r *byteBuf) i32() int { return int(int32(uint32(r.u32()))) }

func (r *byteBuf) i64() int64 {
	b := r.slice(8)
	var v uint64
	for _, x := range b {
		v = v<<8 | uint64(x)
	}
	return int64(v)
}

// ---- BitBuffer (read side) -------------------------------------------------

type bitBuffer struct {
	buf       *byteBuf
	readByte  int
	readCount int
}

func (b *bitBuffer) readUnsigned(length int) int {
	result := 0
	for length > 0 {
		if b.readCount == 0 {
			b.readByte = b.buf.u8()
			b.readCount = 8
		}
		if b.readCount >= length {
			result <<= uint(length)
			result |= b.readByte >> uint(b.readCount-length)
			b.readByte &= (1 << uint(b.readCount-length)) - 1
			b.readCount -= length
			length = 0
		} else {
			result <<= uint(b.readCount)
			result |= b.readByte
			length -= b.readCount
			b.readByte = 0
			b.readCount = 0
		}
	}
	return result
}

func (b *bitBuffer) readSigned(length int) int {
	result := b.readUnsigned(length)
	signBit := 1 << uint(length-1)
	if result&signBit == 0 {
		return result
	}
	result &= signBit - 1
	return result - signBit
}
