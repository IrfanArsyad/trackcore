package topflytech

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.TopflytechProtocolDecoder@45ae7321
// (with the org.traccar.helper.PatternBuilder/Parser/DateBuilder behaviour
// it relies on).
//
// Material modifications: speed is converted from knots to m/s (SI); an
// out-of-range coordinate returns ErrInvalidFrame (upstream Position throws
// IllegalArgumentException, dropping the message).

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"time"

	"trackcore/internal/protocol"
)

// pattern is TopflytechProtocolDecoder.PATTERN translated from PatternBuilder:
//
//	text("(") number("(d+)") any() number("(dd)(dd)(dd)") number("(dd)(dd)(dd)")
//	expression("([AV])") number("(dd)(dd.dddd)([NS])") number("(ddd)(dd.dddd)([EW])")
//	number("(ddd.d)") number("(d+.d+)")
//
// compiled with DOTALL and applied with Matcher.matches() (whole input).
var pattern = regexp.MustCompile(`^(?s:\(` +
	`(\d+)` + // imei
	`.*` +
	`(\d{2})(\d{2})(\d{2})` + // date (yymmdd)
	`(\d{2})(\d{2})(\d{2})` + // time (hhmmss)
	`([AV])` +
	`(\d{2})(\d{2}\.\d{4})([NS])` + // latitude
	`(\d{3})(\d{2}\.\d{4})([EW])` + // longitude
	`(\d{3}\.\d)` + // speed
	`(\d+\.\d+)` + // course
	`)$`)

// Decode implements protocol.Adapter.
func (a *Adapter) Decode(frame []byte, _ *protocol.Session) (*protocol.Result, error) {
	if n := len(frame); n > 0 && frame[n-1] == ')' {
		frame = frame[:n-1] // stripped by CharacterDelimiterFrameDecoder upstream
	}
	m := pattern.FindSubmatch(frame)
	if m == nil {
		return &protocol.Result{AckPolicy: protocol.AckNone}, nil // upstream returns null
	}
	g := make([]string, len(m))
	for i, b := range m {
		g[i] = string(b)
	}
	imei := g[1]

	num := func(s string) int { v, _ := strconv.Atoi(s); return v } // regex guarantees digits
	year := num(g[2])
	if year >= 0 && year < 100 {
		year += 2000
	}
	// DateBuilder: lenient java.util.Calendar in UTC (time.Date normalises
	// out-of-range fields the same way)
	tm := time.Date(year, time.Month(num(g[3])), num(g[4]), num(g[5]), num(g[6]), num(g[7]), 0, time.UTC)

	lat := coordinate(g[9], g[10], g[11])
	lon := coordinate(g[12], g[13], g[14])
	if lat < -90 || lat > 90 {
		return nil, fmt.Errorf("%w: latitude out of range", protocol.ErrInvalidFrame)
	}
	if lon < -180 || lon > 180 {
		return nil, fmt.Errorf("%w: longitude out of range", protocol.ErrInvalidFrame)
	}
	speed, _ := strconv.ParseFloat(g[15], 64)
	course, _ := strconv.ParseFloat(g[16], 64)

	p := protocol.Position{
		UniqueID:   imei,
		DeviceTime: tm,
		FixTime:    tm,
		Valid:      g[8] == "A",
		Latitude:   lat,
		Longitude:  lon,
		Speed:      protocol.MpsFromKnots(speed),
		Course:     course,
	}
	return &protocol.Result{Identify: imei, Positions: []protocol.Position{p}, AckPolicy: protocol.AckNone}, nil
}

// coordinate is Parser.nextCoordinate(DEG_MIN_HEM).
func coordinate(deg, min, hem string) float64 {
	d, _ := strconv.Atoi(deg)
	mm, _ := strconv.ParseFloat(min, 64)
	v := float64(d) + mm/60
	if hem == "S" || hem == "W" {
		v = -math.Abs(v)
	}
	return v
}
