package groupc

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.helper.Parser@45ae7321.
// Modification: Java throws NumberFormatException / NullPointerException /
// IndexOutOfBoundsException from parse helpers; here the first such failure
// is recorded (Err) and a zero value returned, so a decoder can drop the
// message exactly where upstream's exception would abort decode().

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"trackcore/internal/protocol"
)

// ErrParse marks a value that upstream would fail to parse (exception).
var ErrParse = errors.New("groupc: parse error")

// Parser walks the capture groups of one match.
type Parser struct {
	s   string
	idx []int
	pos int
	err error
}

func newParser(s string, idx []int) *Parser { return &Parser{s: s, idx: idx, pos: 1} }

// Err returns the first parse failure (nil when every conversion succeeded).
func (p *Parser) Err() error { return p.err }

func (p *Parser) fail(format string, args ...any) {
	if p.err == nil {
		p.err = fmt.Errorf("%w: %s", ErrParse, fmt.Sprintf(format, args...))
	}
}

// GroupCount returns the number of capture groups.
func (p *Parser) GroupCount() int { return len(p.idx)/2 - 1 }

// Position returns the current group index (1-based).
func (p *Parser) Position() int { return p.pos }

// group returns group i and whether it participated in the match.
func (p *Parser) group(i int) (string, bool) {
	if i < 0 || 2*i+1 >= len(p.idx) {
		p.fail("no group %d", i)
		return "", false
	}
	a, b := p.idx[2*i], p.idx[2*i+1]
	if a < 0 {
		return "", false
	}
	return p.s[a:b], true
}

// Group returns group i without moving (matcher.group(i)); "" when unset.
func (p *Parser) Group(i int) string {
	v, _ := p.group(i)
	return v
}

// GroupOK returns group i and whether it is non-null.
func (p *Parser) GroupOK(i int) (string, bool) { return p.group(i) }

// Skip advances by n groups.
func (p *Parser) Skip(n int) { p.pos += n }

// HasNext is Parser.hasNext(): the next group is non-null and non-empty;
// otherwise it is skipped.
func (p *Parser) HasNext() bool { return p.HasNextN(1) }

// HasNextN is Parser.hasNext(int): all next n groups are non-empty;
// otherwise all n are skipped.
func (p *Parser) HasNextN(n int) bool {
	for i := p.pos; i < p.pos+n; i++ {
		v, ok := p.group(i)
		if !ok || v == "" {
			p.pos += n
			return false
		}
	}
	return true
}

// HasNextAny is Parser.hasNextAny(int): any of the next n groups is
// non-empty; otherwise all n are skipped.
func (p *Parser) HasNextAny(n int) bool {
	for i := p.pos; i < p.pos+n; i++ {
		if v, ok := p.group(i); ok && v != "" {
			return true
		}
	}
	p.pos += n
	return false
}

// Next returns the next group ("" for a null group, like a Java null that
// is only compared or stored through null-tolerant setters).
func (p *Parser) Next() string {
	v, _ := p.group(p.pos)
	p.pos++
	return v
}

// NextOK returns the next group and whether it is non-null.
func (p *Parser) NextOK() (string, bool) {
	v, ok := p.group(p.pos)
	p.pos++
	return v, ok
}

// NextNonNull returns the next group; a null group records a failure like
// a Java NullPointerException on dereference.
func (p *Parser) NextNonNull() string {
	v, ok := p.group(p.pos)
	p.pos++
	if !ok {
		p.fail("null group %d", p.pos-1)
	}
	return v
}

func (p *Parser) parseInt(v string, radix int) int {
	n, err := ParseJavaInt(v, radix)
	if err != nil {
		p.fail("%v", err)
	}
	return n
}

func (p *Parser) parseLong(v string, radix int) int64 {
	n, err := ParseJavaLong(v, radix)
	if err != nil {
		p.fail("%v", err)
	}
	return n
}

func (p *Parser) parseDouble(v string) float64 {
	f, err := ParseJavaDouble(v)
	if err != nil {
		p.fail("%v", err)
	}
	return f
}

// NextInt is Parser.nextInt() (Integer, null when the group is empty).
func (p *Parser) NextInt() (int, bool) {
	if p.HasNext() {
		return p.parseInt(p.Next(), 10), true
	}
	return 0, false
}

// NextIntDef is Parser.nextInt(int).
func (p *Parser) NextIntDef(def int) int {
	if p.HasNext() {
		return p.parseInt(p.Next(), 10)
	}
	return def
}

// NextHexInt is Parser.nextHexInt().
func (p *Parser) NextHexInt() (int, bool) {
	if p.HasNext() {
		return p.parseInt(p.Next(), 16), true
	}
	return 0, false
}

// NextHexIntDef is Parser.nextHexInt(int).
func (p *Parser) NextHexIntDef(def int) int {
	if p.HasNext() {
		return p.parseInt(p.Next(), 16)
	}
	return def
}

// NextBinInt is Parser.nextBinInt().
func (p *Parser) NextBinInt() (int, bool) {
	if p.HasNext() {
		return p.parseInt(p.Next(), 2), true
	}
	return 0, false
}

// NextBinIntDef is Parser.nextBinInt(int).
func (p *Parser) NextBinIntDef(def int) int {
	if p.HasNext() {
		return p.parseInt(p.Next(), 2)
	}
	return def
}

// NextLong is Parser.nextLong().
func (p *Parser) NextLong() (int64, bool) {
	if p.HasNext() {
		return p.parseLong(p.Next(), 10), true
	}
	return 0, false
}

// NextHexLong is Parser.nextHexLong().
func (p *Parser) NextHexLong() (int64, bool) {
	if p.HasNext() {
		return p.parseLong(p.Next(), 16), true
	}
	return 0, false
}

// NextLongDef is Parser.nextLong(long).
func (p *Parser) NextLongDef(def int64) int64 { return p.NextLongRadixDef(10, def) }

// NextLongRadixDef is Parser.nextLong(int radix, long).
func (p *Parser) NextLongRadixDef(radix int, def int64) int64 {
	if p.HasNext() {
		return p.parseLong(p.Next(), radix)
	}
	return def
}

// NextDouble is Parser.nextDouble().
func (p *Parser) NextDouble() (float64, bool) {
	if p.HasNext() {
		return p.parseDouble(p.Next()), true
	}
	return 0, false
}

// NextDoubleDef is Parser.nextDouble(double).
func (p *Parser) NextDoubleDef(def float64) float64 {
	if p.HasNext() {
		return p.parseDouble(p.Next())
	}
	return def
}

// Attribute shortcuts mirroring position.set(key, parser.nextX()) where a
// null value leaves the attribute unset (ExtendedModel.set null checks).

// SetInt stores nextInt() as an Integer attribute.
func (p *Parser) SetInt(pos *protocol.Position, key string) {
	if v, ok := p.NextInt(); ok {
		pos.Set(key, v)
	}
}

// SetHexInt stores nextHexInt().
func (p *Parser) SetHexInt(pos *protocol.Position, key string) {
	if v, ok := p.NextHexInt(); ok {
		pos.Set(key, v)
	}
}

// SetLong stores nextLong() as a Long attribute.
func (p *Parser) SetLong(pos *protocol.Position, key string) {
	if v, ok := p.NextLong(); ok {
		pos.Set(key, v)
	}
}

// SetDouble stores nextDouble().
func (p *Parser) SetDouble(pos *protocol.Position, key string) {
	if v, ok := p.NextDouble(); ok {
		pos.Set(key, v)
	}
}

// SetString stores next() unless null or empty (ExtendedModel.set(String,String)).
func (p *Parser) SetString(pos *protocol.Position, key string) {
	SetString(pos, key, p.Next())
}

// CoordinateFormat is Parser.CoordinateFormat.
type CoordinateFormat int

// Coordinate formats.
const (
	DegDeg CoordinateFormat = iota
	DegDegHem
	DegHem
	DegMinMin
	DegMinHem
	DegMinMinHem
	HemDegMinMin
	HemDeg
	HemDegMin
	HemDegMinHem
)

// NextCoordinate is Parser.nextCoordinate(format).
func (p *Parser) NextCoordinate(format CoordinateFormat) float64 {
	var coordinate float64
	hemisphere := ""
	joined := func() float64 {
		a, aok := p.NextOK()
		b, bok := p.NextOK()
		if !aok {
			a = "null"
		}
		if !bok {
			b = "null"
		}
		return p.parseDouble(a + "." + b)
	}
	switch format {
	case DegDeg:
		coordinate = joined()
	case DegDegHem:
		coordinate = joined()
		hemisphere = p.Next()
	case DegHem:
		coordinate = p.NextDoubleDef(0)
		hemisphere = p.Next()
	case DegMinMin:
		coordinate = float64(p.NextIntDef(0))
		coordinate += joined() / 60
	case DegMinMinHem:
		coordinate = float64(p.NextIntDef(0))
		coordinate += joined() / 60
		hemisphere = p.Next()
	case HemDeg:
		hemisphere = p.Next()
		coordinate = p.NextDoubleDef(0)
	case HemDegMin:
		hemisphere = p.Next()
		coordinate = float64(p.NextIntDef(0))
		coordinate += p.NextDoubleDef(0) / 60
	case HemDegMinHem:
		hemisphere = p.Next()
		coordinate = float64(p.NextIntDef(0))
		coordinate += p.NextDoubleDef(0) / 60
		if p.HasNext() {
			hemisphere = p.Next()
		}
	case HemDegMinMin:
		hemisphere = p.Next()
		coordinate = float64(p.NextIntDef(0))
		coordinate += joined() / 60
	default: // DegMinHem
		coordinate = float64(p.NextIntDef(0))
		coordinate += p.NextDoubleDef(0) / 60
		hemisphere = p.Next()
	}
	if hemisphere == "S" || hemisphere == "W" || hemisphere == "-" {
		coordinate = -math.Abs(coordinate)
	}
	return coordinate
}

// NextCoordinateDefault is Parser.nextCoordinate() (DEG_MIN_HEM).
func (p *Parser) NextCoordinateDefault() float64 { return p.NextCoordinate(DegMinHem) }

// DateTimeFormat is Parser.DateTimeFormat.
type DateTimeFormat int

// Date/time formats.
const (
	HMS DateTimeFormat = iota
	SMH
	HMSYMD
	HMSDMY
	SMHYMD
	SMHDMY
	DMYHMS
	DMYHMSS
	YMDHMS
	YMDHMSS
)

// NextDateTime is Parser.nextDateTime(format, timeZone). loc nil means UTC;
// now supplies "new Date()" for the time-only formats.
func (p *Parser) NextDateTime(format DateTimeFormat, loc *time.Location, now time.Time) time.Time {
	var year, month, day, hour, minute, second, ms int
	switch format {
	case HMS:
		hour, minute, second = p.NextIntDef(0), p.NextIntDef(0), p.NextIntDef(0)
	case SMH:
		second, minute, hour = p.NextIntDef(0), p.NextIntDef(0), p.NextIntDef(0)
	case HMSYMD:
		hour, minute, second = p.NextIntDef(0), p.NextIntDef(0), p.NextIntDef(0)
		year, month, day = p.NextIntDef(0), p.NextIntDef(0), p.NextIntDef(0)
	case HMSDMY:
		hour, minute, second = p.NextIntDef(0), p.NextIntDef(0), p.NextIntDef(0)
		day, month, year = p.NextIntDef(0), p.NextIntDef(0), p.NextIntDef(0)
	case SMHYMD:
		second, minute, hour = p.NextIntDef(0), p.NextIntDef(0), p.NextIntDef(0)
		year, month, day = p.NextIntDef(0), p.NextIntDef(0), p.NextIntDef(0)
	case SMHDMY:
		second, minute, hour = p.NextIntDef(0), p.NextIntDef(0), p.NextIntDef(0)
		day, month, year = p.NextIntDef(0), p.NextIntDef(0), p.NextIntDef(0)
	case DMYHMS, DMYHMSS:
		day, month, year = p.NextIntDef(0), p.NextIntDef(0), p.NextIntDef(0)
		hour, minute, second = p.NextIntDef(0), p.NextIntDef(0), p.NextIntDef(0)
	default: // YMD_HMS, YMD_HMSS
		year, month, day = p.NextIntDef(0), p.NextIntDef(0), p.NextIntDef(0)
		hour, minute, second = p.NextIntDef(0), p.NextIntDef(0), p.NextIntDef(0)
	}
	if format == YMDHMSS || format == DMYHMSS {
		ms = p.NextIntDef(0)
	}
	if year >= 0 && year < 100 {
		year += 2000
	}
	var d *DateBuilder
	if format != HMS && format != SMH {
		d = NewDateBuilder(loc)
		d.SetDate(year, month, day)
	} else {
		d = NewDateBuilderAt(now, loc)
	}
	d.SetTimeMillis(hour, minute, second, ms)
	return d.Date()
}

// NextDateTimeDefault is Parser.nextDateTime() (YMD_HMS, UTC).
func (p *Parser) NextDateTimeDefault() time.Time {
	return p.NextDateTime(YMDHMS, nil, time.Time{})
}

// ParseJavaInt is Integer.parseInt(s, radix): optional sign, digits of the
// radix, 32-bit range.
func ParseJavaInt(s string, radix int) (int, error) {
	if !javaIntSyntax(s, radix) {
		return 0, fmt.Errorf("for input string %q", s)
	}
	n, err := strconv.ParseInt(s, radix, 32)
	if err != nil {
		return 0, fmt.Errorf("for input string %q", s)
	}
	return int(n), nil
}

// ParseJavaLong is Long.parseLong(s, radix).
func ParseJavaLong(s string, radix int) (int64, error) {
	if !javaIntSyntax(s, radix) {
		return 0, fmt.Errorf("for input string %q", s)
	}
	n, err := strconv.ParseInt(s, radix, 64)
	if err != nil {
		return 0, fmt.Errorf("for input string %q", s)
	}
	return n, nil
}

func javaIntSyntax(s string, radix int) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[0] == '+' || s[0] == '-' {
		i = 1
	}
	if i == len(s) {
		return false
	}
	for ; i < len(s); i++ {
		c := s[i]
		var d int
		switch {
		case c >= '0' && c <= '9':
			d = int(c - '0')
		case c >= 'a' && c <= 'z':
			d = int(c-'a') + 10
		case c >= 'A' && c <= 'Z':
			d = int(c-'A') + 10
		default:
			return false
		}
		if d >= radix {
			return false
		}
	}
	return true
}

// ParseJavaDouble is Double.parseDouble: surrounding whitespace (<= ' ') is
// trimmed, an optional d/D/f/F suffix accepted, "NaN" and "Infinity" are
// the only special values.
func ParseJavaDouble(s string) (float64, error) {
	t := strings.TrimFunc(s, func(r rune) bool { return r <= ' ' })
	if t == "" {
		return 0, fmt.Errorf("empty string")
	}
	switch strings.TrimLeft(t, "+-") {
	case "NaN", "Infinity":
		f, _ := strconv.ParseFloat(strings.Replace(t, "Infinity", "Inf", 1), 64)
		return f, nil
	}
	if c := t[len(t)-1]; c == 'd' || c == 'D' || c == 'f' || c == 'F' {
		t = t[:len(t)-1]
	}
	for i := 0; i < len(t); i++ {
		c := t[i]
		if !(c >= '0' && c <= '9' || c == '.' || c == '+' || c == '-' || c == 'e' || c == 'E') {
			return 0, fmt.Errorf("for input string %q", s)
		}
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil {
		var ne *strconv.NumError
		if errors.As(err, &ne) && errors.Is(ne.Err, strconv.ErrRange) {
			return f, nil // Java returns +-Infinity or 0 on range errors
		}
		return 0, fmt.Errorf("for input string %q", s)
	}
	return f, nil
}
