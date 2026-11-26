package groupb

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.helper.Parser@45ae7321.
// Modifications: NumberFormatException / NullPointerException (unboxing a
// missing group) are recorded as a sticky error returned by Err(); the
// "*Req" accessors model upstream call sites that auto-unbox a nullable
// Integer/Double (NPE when the group is absent); Now is injectable.

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"trackcore/internal/protocol"
)

// ErrParse is recorded when a group cannot be parsed as a number (upstream
// NumberFormatException) or a required group is missing (upstream NPE).
var ErrParse = fmt.Errorf("%w: field parse error", protocol.ErrInvalidFrame)

// Parser walks the capture groups of one match like upstream Parser.
type Parser struct {
	pattern  *Pattern
	input    string
	groups   []int // submatch indexes of the current match
	position int
	err      error
	all      [][]int
	next     int
	// Now supplies the current time for HMS/SMH date formats (default time.Now).
	Now func() time.Time
}

// NewParser prepares a parser over input.
func NewParser(p *Pattern, input string) *Parser {
	return &Parser{pattern: p, input: input}
}

// Matches reports whether the whole input matches (Matcher.matches()).
func (p *Parser) Matches() bool {
	p.position = 1
	p.groups = p.pattern.full.FindStringSubmatchIndex(p.input)
	return p.groups != nil
}

// maxFind bounds the matches enumerated by Find.
const maxFind = 1 << 16

// Find advances to the next occurrence (Matcher.find()).
func (p *Parser) Find() bool {
	p.position = 1
	if p.all == nil {
		p.all = p.pattern.find.FindAllStringSubmatchIndex(p.input, maxFind)
		if p.all == nil {
			p.all = [][]int{}
		}
	}
	if p.next >= len(p.all) {
		p.groups = nil
		return false
	}
	p.groups = p.all[p.next]
	p.next++
	return true
}

// Err returns the first parse error (nil when every conversion succeeded).
func (p *Parser) Err() error { return p.err }

// Fail records err (first error wins); decoders use it for their own
// validation of parsed fields.
func (p *Parser) Fail(err error) {
	if p.err == nil {
		p.err = err
	}
}

func (p *Parser) fail(format string, args ...any) {
	if p.err == nil {
		p.err = fmt.Errorf("%w: %s", ErrParse, fmt.Sprintf(format, args...))
	}
}

// GroupCount returns the number of capture groups.
func (p *Parser) GroupCount() int { return p.pattern.find.NumSubexp() }

// Group returns capture group i of the current match (ok=false = null).
func (p *Parser) Group(i int) (string, bool) {
	if p.groups == nil || i < 0 || 2*i+1 >= len(p.groups) {
		if i > p.GroupCount() {
			p.fail("group %d out of range", i)
		}
		return "", false
	}
	s, e := p.groups[2*i], p.groups[2*i+1]
	if s < 0 {
		return "", false
	}
	return p.input[s:e], true
}

// Position returns the index of the next group to read.
func (p *Parser) Position() int { return p.position }

// Skip skips number groups.
func (p *Parser) Skip(number int) { p.position += number }

// HasNext reports whether the next group is non-null and non-empty; when it
// is not, the group is skipped (upstream side effect).
func (p *Parser) HasNext() bool { return p.HasNextN(1) }

// HasNextN reports whether the next number groups are all non-empty; when
// not, all number groups are skipped.
func (p *Parser) HasNextN(number int) bool {
	for i := p.position; i < p.position+number; i++ {
		v, ok := p.Group(i)
		if !ok || v == "" {
			p.position += number
			return false
		}
	}
	return true
}

// HasNextAny reports whether any of the next number groups is non-empty;
// when none is, all are skipped.
func (p *Parser) HasNextAny(number int) bool {
	for i := p.position; i < p.position+number; i++ {
		if v, ok := p.Group(i); ok && v != "" {
			return true
		}
	}
	p.position += number
	return false
}

// Next returns the next group ("" when null) and advances.
func (p *Parser) Next() string {
	v, _ := p.Group(p.position)
	p.position++
	return v
}

// NextNullable returns the next group and whether it participated.
func (p *Parser) NextNullable() (string, bool) {
	v, ok := p.Group(p.position)
	p.position++
	return v, ok
}

// NextReq returns the next group, recording an error when it is null
// (upstream dereferencing a null String).
func (p *Parser) NextReq() string {
	v, ok := p.NextNullable()
	if !ok {
		p.fail("group %d missing", p.position-1)
	}
	return v
}

func (p *Parser) parseInt(s string, radix int) int {
	v, err := ParseIntRadix(s, radix)
	if err != nil {
		p.fail("int %q", s)
	}
	return v
}

func (p *Parser) parseLong(s string, radix int) int64 {
	v, err := ParseLongRadix(s, radix)
	if err != nil {
		p.fail("long %q", s)
	}
	return v
}

func (p *Parser) parseDouble(s string) float64 {
	v, err := ParseDouble(s)
	if err != nil {
		p.fail("double %q", s)
	}
	return v
}

// NextInt is upstream Integer nextInt(): ok=false means null.
func (p *Parser) NextInt() (int, bool) {
	if p.HasNext() {
		return p.parseInt(p.Next(), 10), true
	}
	return 0, false
}

// NextIntReq is nextInt() auto-unboxed: a null group records an error.
func (p *Parser) NextIntReq() int {
	v, ok := p.NextInt()
	if !ok {
		p.fail("int group %d missing", p.position-1)
	}
	return v
}

// NextIntOr is nextInt(defaultValue).
func (p *Parser) NextIntOr(def int) int {
	if p.HasNext() {
		return p.parseInt(p.Next(), 10)
	}
	return def
}

// NextHexInt is Integer nextHexInt().
func (p *Parser) NextHexInt() (int, bool) {
	if p.HasNext() {
		return p.parseInt(p.Next(), 16), true
	}
	return 0, false
}

// NextHexIntReq is nextHexInt() auto-unboxed.
func (p *Parser) NextHexIntReq() int {
	v, ok := p.NextHexInt()
	if !ok {
		p.fail("hex group %d missing", p.position-1)
	}
	return v
}

// NextHexIntOr is nextHexInt(defaultValue).
func (p *Parser) NextHexIntOr(def int) int {
	if p.HasNext() {
		return p.parseInt(p.Next(), 16)
	}
	return def
}

// NextBinInt is Integer nextBinInt().
func (p *Parser) NextBinInt() (int, bool) {
	if p.HasNext() {
		return p.parseInt(p.Next(), 2), true
	}
	return 0, false
}

// NextBinIntOr is nextBinInt(defaultValue).
func (p *Parser) NextBinIntOr(def int) int {
	if p.HasNext() {
		return p.parseInt(p.Next(), 2)
	}
	return def
}

// NextLong is Long nextLong().
func (p *Parser) NextLong() (int64, bool) {
	if p.HasNext() {
		return p.parseLong(p.Next(), 10), true
	}
	return 0, false
}

// NextLongReq is nextLong() auto-unboxed.
func (p *Parser) NextLongReq() int64 {
	v, ok := p.NextLong()
	if !ok {
		p.fail("long group %d missing", p.position-1)
	}
	return v
}

// NextHexLong is Long nextHexLong().
func (p *Parser) NextHexLong() (int64, bool) {
	if p.HasNext() {
		return p.parseLong(p.Next(), 16), true
	}
	return 0, false
}

// NextHexLongReq is nextHexLong() auto-unboxed.
func (p *Parser) NextHexLongReq() int64 {
	v, ok := p.NextHexLong()
	if !ok {
		p.fail("hex long group %d missing", p.position-1)
	}
	return v
}

// NextLongOr is nextLong(defaultValue).
func (p *Parser) NextLongOr(def int64) int64 { return p.NextLongRadixOr(10, def) }

// NextLongRadixOr is nextLong(radix, defaultValue).
func (p *Parser) NextLongRadixOr(radix int, def int64) int64 {
	if p.HasNext() {
		return p.parseLong(p.Next(), radix)
	}
	return def
}

// NextDouble is Double nextDouble().
func (p *Parser) NextDouble() (float64, bool) {
	if p.HasNext() {
		return p.parseDouble(p.Next()), true
	}
	return 0, false
}

// NextDoubleReq is nextDouble() auto-unboxed.
func (p *Parser) NextDoubleReq() float64 {
	v, ok := p.NextDouble()
	if !ok {
		p.fail("double group %d missing", p.position-1)
	}
	return v
}

// NextDoubleOr is nextDouble(defaultValue).
func (p *Parser) NextDoubleOr(def float64) float64 {
	if p.HasNext() {
		return p.parseDouble(p.Next())
	}
	return def
}

// CoordinateFormat mirrors Parser.CoordinateFormat.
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

// joinDouble parses next() + '.' + next() (a null group renders "null"
// upstream and fails to parse).
func (p *Parser) joinDouble() float64 {
	a, okA := p.NextNullable()
	b, okB := p.NextNullable()
	if !okA || !okB {
		p.fail("coordinate group missing")
		return 0
	}
	return p.parseDouble(a + "." + b)
}

// NextCoordinate is nextCoordinate(format).
func (p *Parser) NextCoordinate(format CoordinateFormat) float64 {
	var coordinate float64
	hemisphere := ""
	hasHem := false
	takeHem := func() {
		hemisphere, hasHem = p.NextNullable()
	}
	switch format {
	case DegDeg:
		coordinate = p.joinDouble()
	case DegDegHem:
		coordinate = p.joinDouble()
		takeHem()
	case DegHem:
		coordinate = p.NextDoubleOr(0)
		takeHem()
	case DegMinMin:
		coordinate = float64(p.NextIntOr(0))
		coordinate += p.joinDouble() / 60
	case DegMinMinHem:
		coordinate = float64(p.NextIntOr(0))
		coordinate += p.joinDouble() / 60
		takeHem()
	case HemDeg:
		takeHem()
		coordinate = p.NextDoubleOr(0)
	case HemDegMin:
		takeHem()
		coordinate = float64(p.NextIntOr(0))
		coordinate += p.NextDoubleOr(0) / 60
	case HemDegMinHem:
		takeHem()
		coordinate = float64(p.NextIntOr(0))
		coordinate += p.NextDoubleOr(0) / 60
		if p.HasNext() {
			takeHem()
		}
	case HemDegMinMin:
		takeHem()
		coordinate = float64(p.NextIntOr(0))
		coordinate += p.joinDouble() / 60
	default: // DegMinHem
		coordinate = float64(p.NextIntOr(0))
		coordinate += p.NextDoubleOr(0) / 60
		takeHem()
	}
	if hasHem && (hemisphere == "S" || hemisphere == "W" || hemisphere == "-") {
		coordinate = -math.Abs(coordinate)
	}
	return coordinate
}

// DateTimeFormat mirrors Parser.DateTimeFormat.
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

func (p *Parser) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// NextDateTime is nextDateTime(format, timeZone); tz "" means UTC (null).
func (p *Parser) NextDateTime(format DateTimeFormat, tz string) time.Time {
	var year, month, day, hour, minute, second, millisecond int
	n := func() int { return p.NextIntOr(0) }
	switch format {
	case HMS:
		hour, minute, second = n(), n(), n()
	case SMH:
		second, minute, hour = n(), n(), n()
	case HMSYMD:
		hour, minute, second = n(), n(), n()
		year, month, day = n(), n(), n()
	case HMSDMY:
		hour, minute, second = n(), n(), n()
		day, month, year = n(), n(), n()
	case SMHYMD:
		second, minute, hour = n(), n(), n()
		year, month, day = n(), n(), n()
	case SMHDMY:
		second, minute, hour = n(), n(), n()
		day, month, year = n(), n(), n()
	case DMYHMS, DMYHMSS:
		day, month, year = n(), n(), n()
		hour, minute, second = n(), n(), n()
	default:
		year, month, day = n(), n(), n()
		hour, minute, second = n(), n(), n()
	}
	if format == YMDHMSS || format == DMYHMSS {
		millisecond = n()
	}
	if year >= 0 && year < 100 {
		year += 2000
	}
	loc := time.UTC
	if tz != "" {
		loc = JavaTimeZone(tz)
	}
	var db *DateBuilder
	if format != HMS && format != SMH {
		db = NewDateBuilderIn(loc)
		db.SetDate(year, month, day)
	} else {
		db = NewDateBuilderAt(p.now(), loc)
	}
	db.SetTimeMillis(hour, minute, second, millisecond)
	return db.Date()
}

// NextDateTimeDefault is nextDateTime() (YMD_HMS, UTC).
func (p *Parser) NextDateTimeDefault() time.Time { return p.NextDateTime(YMDHMS, "") }

// ---------------------------------------------------------------- Java numbers

var errNumber = errors.New("groupb: number format")

// ParseInt is Integer.parseInt(s).
func ParseInt(s string) (int, error) { return ParseIntRadix(s, 10) }

// ParseIntRadix is Integer.parseInt(s, radix) (32-bit range).
func ParseIntRadix(s string, radix int) (int, error) {
	if !javaDigits(s, radix) {
		return 0, errNumber
	}
	v, err := strconv.ParseInt(s, radix, 32)
	if err != nil {
		return 0, errNumber
	}
	return int(v), nil
}

// ParseLong is Long.parseLong(s).
func ParseLong(s string) (int64, error) { return ParseLongRadix(s, 10) }

// ParseLongRadix is Long.parseLong(s, radix).
func ParseLongRadix(s string, radix int) (int64, error) {
	if !javaDigits(s, radix) {
		return 0, errNumber
	}
	v, err := strconv.ParseInt(s, radix, 64)
	if err != nil {
		return 0, errNumber
	}
	return v, nil
}

// javaDigits checks [+-]?digits (Go's ParseInt also rejects the rest, this
// guards base prefixes and underscores).
func javaDigits(s string, radix int) bool {
	if s == "" {
		return false
	}
	if s[0] == '+' || s[0] == '-' {
		s = s[1:]
	}
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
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

// ParseDouble is Double.parseDouble(s): surrounding whitespace is trimmed,
// a trailing d/D/f/F suffix is accepted, "NaN"/"Infinity" are exact.
func ParseDouble(s string) (float64, error) {
	s = strings.TrimFunc(s, func(r rune) bool { return r <= ' ' })
	if s == "" {
		return 0, errNumber
	}
	body := s
	if body[0] == '+' || body[0] == '-' {
		body = body[1:]
	}
	switch body {
	case "NaN", "Infinity":
		v, _ := strconv.ParseFloat(s, 64)
		return v, nil
	}
	if n := len(s); n > 1 {
		switch s[n-1] {
		case 'd', 'D', 'f', 'F':
			if !strings.HasPrefix(strings.ToLower(body), "0x") {
				s = s[:n-1]
				body = body[:len(body)-1]
			}
		}
	}
	for i := 0; i < len(body); i++ {
		c := body[i]
		if !(c >= '0' && c <= '9' || c == '.' || c == 'e' || c == 'E' || c == '+' || c == '-' ||
			c == 'x' || c == 'X' || c == 'p' || c == 'P' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return 0, errNumber
		}
		if c == '_' {
			return 0, errNumber
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		var ne *strconv.NumError
		if errors.As(err, &ne) && errors.Is(ne.Err, strconv.ErrRange) {
			return v, nil // Java yields Infinity/0 without an exception
		}
		return 0, errNumber
	}
	return v, nil
}
