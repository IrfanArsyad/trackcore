package calendars

// iCalendar (RFC 5545) parsing, validation and moment evaluation.
//
// Evaluation semantics are ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.model.Calendar#checkMoment / #findPeriods
// @45ae7321fe56688ca26f2f5b62e6dbb7a4737562: a moment is "active" when it
// falls inside any occurrence period of any VEVENT. As upstream:
//   - floating local date-times (no TZID, no Z) are interpreted in UTC
//     (upstream LocalDateTime -> ZoneOffset.UTC),
//   - all-day DATE values are UTC days (LocalDate.atStartOfDay(UTC)),
//   - UTC ("Z") values are absolute instants,
//   - TZID date-times are wall-clock times of that zone; recurrences keep the
//     wall clock fixed across DST transitions (ZonedDateTime arithmetic).
//
// Implementation: recurrence expansion (teambition/rrule-go) runs on a
// "naive" timeline – the wall clock of the event's zone represented as a UTC
// time.Time – so calendar arithmetic is never distorted by DST. Each naive
// occurrence is converted to an instant with Java ZonedDateTime.of semantics
// (gap: shift forward by the gap length; overlap: earlier offset).
// Only occurrences that can contain the probed instant are generated (search
// window [at - eventSpan - slack, at + slack]); open-ended HOURLY/DAILY/WEEKLY
// rules are re-anchored close to the window so evaluation cost does not grow
// with calendar age.
//
// Deviations from upstream (documented in WIRING.md): period boundaries are
// start-inclusive / end-exclusive; DATE-TIME events without DTEND/DURATION
// are rejected at validation (zero-length events can never be active);
// SECONDLY/MINUTELY rules and RECURRENCE-ID;RANGE=THISANDFUTURE are rejected;
// a cancelled RECURRENCE-ID override removes its occurrence.

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // embedded IANA database: TZID resolution independent of the host

	ics "github.com/arran4/golang-ical"
	"github.com/teambition/rrule-go"
)

// Limits applied when validating iCalendar data.
const (
	MaxDataBytes      = 256 << 10
	MaxEvents         = 1000
	MaxLineBytes      = 8192
	MaxRulesPerEvent  = 10
	MaxDatesPerEvent  = 5000
	MaxCount          = 20000
	maxDST            = 4 * time.Hour // search slack covering DST shifts / offsets
	maxEventSpanLimit = 366 * 24 * time.Hour
)

// Period is one occurrence interval [Start, End).
type Period struct {
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	Summary string    `json:"summary,omitempty"`
}

// ParseError lists every validation problem found in iCalendar data.
type ParseError struct{ Problems []string }

func (e *ParseError) Error() string {
	return "invalid iCalendar data: " + strings.Join(e.Problems, "; ")
}

// Schedule is a parsed, validated calendar ready for evaluation.
type Schedule struct {
	name   string
	events []*event
}

// Name returns X-WR-CALNAME, else the first VEVENT SUMMARY, else "".
func (s *Schedule) Name() string { return s.name }

// Events returns the number of evaluated VEVENT components.
func (s *Schedule) Events() int { return len(s.events) }

// duration is split into a nominal wall-clock part (applied on the naive
// timeline, e.g. DTEND in the same zone, "P1D") and an exact part (applied to
// instants, e.g. "PT8H", DTEND in a different zone).
type duration struct {
	wall  time.Duration
	exact time.Duration
}

func (d duration) total() time.Duration { return d.wall + d.exact }

type extraDate struct {
	start time.Time // naive
	dur   duration
}

type event struct {
	uid, summary string
	zone         *time.Location
	allDay       bool
	start        time.Time // naive
	dur          duration
	rules        []*rrule.RRule
	ruleLast     []time.Time // last occurrence for finite rules (zero = unbounded)
	exrules      []*rrule.RRule
	rdates       []extraDate
	exdates      map[time.Time]bool // naive starts
	exdays       map[string]bool    // "2006-01-02" of date-valued EXDATE
	span         time.Duration
}

var lineFeed = regexp.MustCompile("\r?\n")

// Parse validates iCalendar text and builds a Schedule.
func Parse(data string) (*Schedule, error) {
	pe := &ParseError{}
	if strings.TrimSpace(data) == "" {
		return nil, &ParseError{Problems: []string{"data is empty"}}
	}
	if len(data) > MaxDataBytes {
		return nil, &ParseError{Problems: []string{fmt.Sprintf("data exceeds %d bytes", MaxDataBytes)}}
	}
	for i, l := range lineFeed.Split(data, -1) {
		if len(l) > MaxLineBytes {
			return nil, &ParseError{Problems: []string{fmt.Sprintf("line %d exceeds %d bytes", i+1, MaxLineBytes)}}
		}
	}
	cal, err := parseICS(data)
	if err != nil {
		return nil, &ParseError{Problems: []string{"malformed iCalendar: " + err.Error()}}
	}
	tzs := map[string]*ics.VTimezone{}
	var vevents []*ics.VEvent
	for _, c := range cal.Components {
		switch v := c.(type) {
		case *ics.VTimezone:
			if p := v.GetProperty(ics.ComponentPropertyTzid); p != nil {
				tzs[p.Value] = v
			}
		case *ics.VEvent:
			vevents = append(vevents, v)
		}
	}
	if len(vevents) == 0 {
		return nil, &ParseError{Problems: []string{"calendar must contain at least one VEVENT"}}
	}
	if len(vevents) > MaxEvents {
		return nil, &ParseError{Problems: []string{fmt.Sprintf("calendar contains more than %d VEVENT components", MaxEvents)}}
	}
	s := &Schedule{}
	for _, p := range cal.CalendarProperties {
		if p.IANAToken == string(ics.PropertyXWRCalName) && strings.TrimSpace(p.Value) != "" {
			s.name = unescape(p.Value)
		}
	}
	resolver := &tzResolver{vtz: tzs, cache: map[string]*time.Location{}}

	type override struct {
		uid       string
		recur     time.Time // instant
		cancelled bool
	}
	var overrides []override
	masters := map[string]*event{}
	for i, ve := range vevents {
		label := fmt.Sprintf("VEVENT %d", i+1)
		uid := propValue(&ve.ComponentBase, ics.ComponentPropertyUniqueId)
		if uid != "" {
			label += " (" + uid + ")"
		}
		if rid := ve.GetProperty(ics.ComponentPropertyRecurrenceId); rid != nil {
			if r := rid.ICalParameters["RANGE"]; len(r) > 0 && strings.EqualFold(r[0], "THISANDFUTURE") {
				pe.Problems = append(pe.Problems, label+": RECURRENCE-ID;RANGE=THISANDFUTURE is not supported")
				continue
			}
			tv, err := parseTimeProp(rid, resolver)
			if err != nil {
				pe.Problems = append(pe.Problems, label+": RECURRENCE-ID: "+err.Error())
				continue
			}
			status := strings.ToUpper(propValue(&ve.ComponentBase, ics.ComponentPropertyStatus))
			overrides = append(overrides, override{uid: uid, recur: tv.instant(), cancelled: status == "CANCELLED"})
			if status == "CANCELLED" {
				continue
			}
		}
		ev, problems := buildEvent(ve, resolver)
		for _, p := range problems {
			pe.Problems = append(pe.Problems, label+": "+p)
		}
		if ev == nil {
			continue
		}
		if s.name == "" && ev.summary != "" {
			s.name = ev.summary
		}
		if ve.GetProperty(ics.ComponentPropertyRecurrenceId) == nil && uid != "" {
			if _, dup := masters[uid]; !dup {
				masters[uid] = ev
			}
		}
		s.events = append(s.events, ev)
	}
	if len(pe.Problems) > 0 {
		return nil, pe
	}
	// RECURRENCE-ID overrides replace (or cancel) the master occurrence.
	for _, o := range overrides {
		if m, ok := masters[o.uid]; ok {
			m.exdates[naive(o.recur, m.zone)] = true
		}
	}
	return s, nil
}

func parseICS(data string) (cal *ics.Calendar, err error) {
	defer func() {
		if r := recover(); r != nil { // defensive: never let a malformed upload crash a request
			cal, err = nil, fmt.Errorf("parser failure")
		}
	}()
	return ics.ParseCalendar(strings.NewReader(data))
}

func propValue(cb *ics.ComponentBase, p ics.ComponentProperty) string {
	if v := cb.GetProperty(p); v != nil {
		return strings.TrimSpace(v.Value)
	}
	return ""
}

func unescape(s string) string {
	r := strings.NewReplacer(`\\`, `\`, `\,`, `,`, `\;`, `;`, `\n`, "\n", `\N`, "\n")
	return strings.TrimSpace(r.Replace(s))
}

// ------------------------------------------------------------ time values

type valueKind int

const (
	kindDate valueKind = iota
	kindFloating
	kindUTC
	kindZoned
)

// timeValue is a parsed DATE / DATE-TIME.
type timeValue struct {
	kind valueKind
	wall time.Time // wall clock as UTC time.Time
	loc  *time.Location
	tzid string
}

func (v timeValue) zone() *time.Location {
	if v.kind == kindZoned {
		return v.loc
	}
	return time.UTC
}

func (v timeValue) instant() time.Time { return toInstant(v.wall, v.zone()) }

var timeRe = regexp.MustCompile(`^(\d{8})(T(\d{6})(Z)?)?$`)

func parseTimeString(s string, params map[string][]string, r *tzResolver) (timeValue, error) {
	s = strings.TrimSpace(s)
	m := timeRe.FindStringSubmatch(s)
	if m == nil {
		return timeValue{}, fmt.Errorf("invalid date/time %q", s)
	}
	forceDate := false
	if v := params["VALUE"]; len(v) > 0 && strings.EqualFold(v[0], "DATE") {
		forceDate = true
	}
	if m[2] == "" {
		t, err := time.ParseInLocation("20060102", m[1], time.UTC)
		if err != nil {
			return timeValue{}, fmt.Errorf("invalid date %q", s)
		}
		return timeValue{kind: kindDate, wall: t}, nil
	}
	if forceDate {
		return timeValue{}, fmt.Errorf("VALUE=DATE with date-time %q", s)
	}
	t, err := time.ParseInLocation("20060102150405", m[1]+m[3], time.UTC)
	if err != nil {
		return timeValue{}, fmt.Errorf("invalid date-time %q", s)
	}
	if m[4] == "Z" {
		return timeValue{kind: kindUTC, wall: t}, nil
	}
	if tz := params["TZID"]; len(tz) > 0 {
		if len(tz) != 1 {
			return timeValue{}, errors.New("multiple TZID parameters")
		}
		loc, err := r.resolve(tz[0])
		if err != nil {
			return timeValue{}, err
		}
		return timeValue{kind: kindZoned, wall: t, loc: loc, tzid: tz[0]}, nil
	}
	return timeValue{kind: kindFloating, wall: t}, nil
}

func parseTimeProp(p *ics.IANAProperty, r *tzResolver) (timeValue, error) {
	return parseTimeString(p.Value, p.ICalParameters, r)
}

// naive returns the wall clock of instant t in loc as a UTC time.Time.
func naive(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	y, mo, d := l.Date()
	h, mi, s := l.Clock()
	return time.Date(y, mo, d, h, mi, s, l.Nanosecond(), time.UTC)
}

// toInstant converts a naive wall clock in loc to an instant with Java
// ZonedDateTime.of semantics: in an overlap the earlier offset (earlier
// instant) wins; a time inside a gap is shifted forward by the gap length
// (i.e. interpreted with the offset in force before the transition).
func toInstant(n time.Time, loc *time.Location) time.Time {
	if loc == nil || loc == time.UTC {
		return n
	}
	offsets := map[int]bool{}
	for _, probe := range []time.Duration{-48 * time.Hour, 0, 48 * time.Hour} {
		_, off := n.Add(probe).In(loc).Zone()
		offsets[off] = true
	}
	var best time.Time
	found := false
	for off := range offsets {
		u := n.Add(-time.Duration(off) * time.Second)
		if _, o := u.In(loc).Zone(); o == off && (!found || u.Before(best)) {
			best, found = u, true
		}
	}
	if found {
		return best.UTC()
	}
	_, before := n.Add(-48 * time.Hour).In(loc).Zone()
	return n.Add(-time.Duration(before) * time.Second).UTC()
}

// ------------------------------------------------------------ TZID resolution

type tzResolver struct {
	vtz   map[string]*ics.VTimezone
	cache map[string]*time.Location
}

func loadIANA(name string) *time.Location {
	if name == "" || strings.EqualFold(name, "local") {
		return nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil
	}
	return loc
}

// resolve maps a TZID to a location: IANA name, Windows name, path-prefixed
// IANA name ("/mozilla.org/20050126_1/Europe/Berlin"), or an in-file
// VTIMEZONE (X-LIC-LOCATION / TZID path, or a fixed-offset definition).
func (r *tzResolver) resolve(tzid string) (*time.Location, error) {
	tzid = strings.Trim(strings.TrimSpace(tzid), `"`)
	if loc, ok := r.cache[tzid]; ok {
		return loc, nil
	}
	loc := lookupZone(tzid)
	if loc == nil {
		if vt, ok := r.vtz[tzid]; ok {
			loc = zoneFromVTimezone(tzid, vt)
		}
	}
	if loc == nil {
		return nil, fmt.Errorf("unknown TZID %q", tzid)
	}
	r.cache[tzid] = loc
	return loc, nil
}

func lookupZone(tzid string) *time.Location {
	if loc := loadIANA(tzid); loc != nil {
		return loc
	}
	if loc := ics.WindowsTimezoneToIANA(tzid); loc != nil {
		return loc
	}
	segs := strings.Split(strings.Trim(tzid, "/"), "/")
	for i := 1; i < len(segs); i++ {
		if loc := loadIANA(strings.Join(segs[i:], "/")); loc != nil {
			return loc
		}
	}
	return nil
}

var offsetRe = regexp.MustCompile(`^([+-])(\d{2})(\d{2})(\d{2})?$`)

func zoneFromVTimezone(tzid string, vt *ics.VTimezone) *time.Location {
	for _, p := range vt.Properties {
		if strings.EqualFold(p.IANAToken, "X-LIC-LOCATION") {
			if loc := loadIANA(strings.TrimSpace(p.Value)); loc != nil {
				return loc
			}
		}
	}
	// Fixed-offset definition: every observance has the same TZOFFSETTO.
	offset, n := 0, 0
	for _, sub := range vt.Components {
		var cb *ics.ComponentBase
		switch o := sub.(type) {
		case *ics.Standard:
			cb = &o.ComponentBase
		case *ics.Daylight:
			cb = &o.ComponentBase
		default:
			continue
		}
		v := propValue(cb, ics.ComponentProperty(ics.PropertyTzoffsetto))
		m := offsetRe.FindStringSubmatch(v)
		if m == nil {
			return nil
		}
		h, _ := strconv.Atoi(m[2])
		mi, _ := strconv.Atoi(m[3])
		sec := 0
		if m[4] != "" {
			sec, _ = strconv.Atoi(m[4])
		}
		off := h*3600 + mi*60 + sec
		if m[1] == "-" {
			off = -off
		}
		if n > 0 && off != offset {
			return nil // DST rules defined only in-file are not supported
		}
		offset = off
		n++
	}
	if n == 0 {
		return nil
	}
	return time.FixedZone(tzid, offset)
}

// ------------------------------------------------------------ durations

var durRe = regexp.MustCompile(`^([+-])?P(?:(\d+)W)?(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$`)

// parseDuration parses an RFC 5545 DURATION: weeks/days are nominal (wall
// clock), hours/minutes/seconds are exact.
func parseDuration(s string) (duration, error) {
	s = strings.TrimSpace(s)
	m := durRe.FindStringSubmatch(s)
	if m == nil || s == "P" || strings.HasSuffix(s, "T") {
		return duration{}, fmt.Errorf("invalid DURATION %q", s)
	}
	num := func(i int) time.Duration {
		if m[i] == "" {
			return 0
		}
		v, _ := strconv.ParseInt(m[i], 10, 64)
		return time.Duration(v)
	}
	d := duration{
		wall:  num(2)*7*24*time.Hour + num(3)*24*time.Hour,
		exact: num(4)*time.Hour + num(5)*time.Minute + num(6)*time.Second,
	}
	if m[1] == "-" {
		return duration{}, fmt.Errorf("negative DURATION %q", s)
	}
	return d, nil
}

// ------------------------------------------------------------ events

func buildEvent(ve *ics.VEvent, r *tzResolver) (*event, []string) {
	var problems []string
	cb := &ve.ComponentBase
	ev := &event{uid: propValue(cb, ics.ComponentPropertyUniqueId), summary: unescape(propValue(cb, ics.ComponentPropertySummary)),
		exdates: map[time.Time]bool{}, exdays: map[string]bool{}}

	ds := cb.GetProperty(ics.ComponentPropertyDtStart)
	if ds == nil {
		return nil, []string{"DTSTART is required"}
	}
	start, err := parseTimeProp(ds, r)
	if err != nil {
		return nil, []string{"DTSTART: " + err.Error()}
	}
	ev.zone, ev.start, ev.allDay = start.zone(), start.wall, start.kind == kindDate

	de := cb.GetProperty(ics.ComponentPropertyDtEnd)
	du := cb.GetProperty(ics.ComponentPropertyDuration)
	switch {
	case de != nil && du != nil:
		problems = append(problems, "DTEND and DURATION are mutually exclusive")
	case de != nil:
		end, err := parseTimeProp(de, r)
		if err != nil {
			problems = append(problems, "DTEND: "+err.Error())
			break
		}
		if (end.kind == kindDate) != ev.allDay {
			problems = append(problems, "DTEND must have the same value type as DTSTART")
			break
		}
		if end.zone() == ev.zone || (end.kind != kindZoned && start.kind != kindZoned) {
			ev.dur = duration{wall: end.wall.Sub(start.wall)}
		} else {
			ev.dur = duration{exact: end.instant().Sub(start.instant())}
		}
		if ev.dur.total() <= 0 {
			problems = append(problems, "DTEND must be after DTSTART")
		}
	case du != nil:
		d, err := parseDuration(du.Value)
		if err != nil {
			problems = append(problems, err.Error())
			break
		}
		if d.total() <= 0 {
			problems = append(problems, "DURATION must be positive")
		}
		ev.dur = d
	case ev.allDay:
		ev.dur = duration{wall: 24 * time.Hour}
	default:
		problems = append(problems, "DTEND or DURATION is required for date-time events")
	}
	if ev.dur.total() > maxEventSpanLimit {
		problems = append(problems, "event duration exceeds 366 days")
	}
	ev.span = ev.dur.total()

	rules := cb.GetProperties(ics.ComponentPropertyRrule)
	exrules := cb.GetProperties(ics.ComponentPropertyExrule)
	if len(rules)+len(exrules) > MaxRulesPerEvent {
		problems = append(problems, fmt.Sprintf("more than %d RRULE/EXRULE properties", MaxRulesPerEvent))
	} else {
		for _, p := range rules {
			rr, last, err := buildRule(p.Value, ev)
			if err != nil {
				problems = append(problems, "RRULE: "+err.Error())
				continue
			}
			ev.rules = append(ev.rules, rr)
			ev.ruleLast = append(ev.ruleLast, last)
		}
		for _, p := range exrules {
			rr, _, err := buildRule(p.Value, ev)
			if err != nil {
				problems = append(problems, "EXRULE: "+err.Error())
				continue
			}
			ev.exrules = append(ev.exrules, rr)
		}
	}

	nDates := 0
	for _, p := range cb.GetProperties(ics.ComponentPropertyExdate) {
		for _, v := range strings.Split(p.Value, ",") {
			if strings.TrimSpace(v) == "" {
				continue
			}
			nDates++
			tv, err := parseTimeString(v, p.ICalParameters, r)
			if err != nil {
				problems = append(problems, "EXDATE: "+err.Error())
				continue
			}
			if tv.kind == kindDate {
				if ev.allDay {
					ev.exdates[tv.wall] = true
				} else {
					ev.exdays[tv.wall.Format("2006-01-02")] = true
				}
				continue
			}
			ev.exdates[ev.naiveOf(tv)] = true
		}
	}
	for _, p := range cb.GetProperties(ics.ComponentPropertyRdate) {
		isPeriod := false
		if v := p.ICalParameters["VALUE"]; len(v) > 0 && strings.EqualFold(v[0], "PERIOD") {
			isPeriod = true
		}
		for _, v := range strings.Split(p.Value, ",") {
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			nDates++
			rd, err := ev.parseRDate(v, isPeriod, p.ICalParameters, r)
			if err != nil {
				problems = append(problems, "RDATE: "+err.Error())
				continue
			}
			ev.rdates = append(ev.rdates, rd)
			if rd.dur.total() > ev.span {
				ev.span = rd.dur.total()
			}
		}
	}
	if nDates > MaxDatesPerEvent {
		problems = append(problems, fmt.Sprintf("more than %d EXDATE/RDATE values", MaxDatesPerEvent))
	}
	if len(problems) > 0 {
		return nil, problems
	}
	return ev, nil
}

// naiveOf converts a parsed value to the event's naive timeline.
func (e *event) naiveOf(tv timeValue) time.Time {
	if tv.kind == kindZoned || tv.kind == kindUTC {
		if tv.zone() == e.zone {
			return tv.wall
		}
		return naive(tv.instant(), e.zone)
	}
	return tv.wall // floating / date: same naive timeline (UTC)
}

func (e *event) parseRDate(v string, isPeriod bool, params map[string][]string, r *tzResolver) (extraDate, error) {
	if !isPeriod && !strings.Contains(v, "/") {
		tv, err := parseTimeString(v, params, r)
		if err != nil {
			return extraDate{}, err
		}
		if (tv.kind == kindDate) != e.allDay {
			return extraDate{}, fmt.Errorf("value type of %q differs from DTSTART", v)
		}
		return extraDate{start: e.naiveOf(tv), dur: e.dur}, nil
	}
	parts := strings.SplitN(v, "/", 2)
	if len(parts) != 2 {
		return extraDate{}, fmt.Errorf("invalid PERIOD %q", v)
	}
	st, err := parseTimeString(parts[0], params, r)
	if err != nil || st.kind == kindDate {
		return extraDate{}, fmt.Errorf("invalid PERIOD start %q", parts[0])
	}
	rd := extraDate{start: e.naiveOf(st)}
	if strings.HasPrefix(parts[1], "P") || strings.HasPrefix(parts[1], "+P") {
		d, err := parseDuration(parts[1])
		if err != nil {
			return extraDate{}, err
		}
		rd.dur = d
	} else {
		en, err := parseTimeString(parts[1], params, r)
		if err != nil || en.kind == kindDate {
			return extraDate{}, fmt.Errorf("invalid PERIOD end %q", parts[1])
		}
		rd.dur = duration{exact: en.instant().Sub(st.instant())}
	}
	if rd.dur.total() <= 0 || rd.dur.total() > maxEventSpanLimit {
		return extraDate{}, fmt.Errorf("invalid PERIOD length %q", v)
	}
	return rd, nil
}

var untilRe = regexp.MustCompile(`(?i)(^|;)UNTIL=([0-9TZ]+)`)

// buildRule parses an RRULE/EXRULE on the event's naive timeline. It returns
// the last occurrence for COUNT-limited rules (zero when unbounded/UNTIL).
func buildRule(value string, e *event) (*rrule.RRule, time.Time, error) {
	value = strings.TrimPrefix(strings.TrimSpace(value), "RRULE:")
	if value == "" {
		return nil, time.Time{}, errors.New("empty rule")
	}
	// UNTIL given as a UTC instant is converted to the event's wall clock.
	if m := untilRe.FindStringSubmatch(value); m != nil {
		u := strings.ToUpper(m[2])
		if strings.HasSuffix(u, "Z") {
			t, err := time.Parse("20060102T150405Z", u)
			if err != nil {
				return nil, time.Time{}, fmt.Errorf("invalid UNTIL %q", m[2])
			}
			value = strings.Replace(value, m[0], m[1]+"UNTIL="+naive(t, e.zone).Format("20060102T150405"), 1)
		}
	}
	opt, err := rrule.StrToROptionInLocation(value, time.UTC)
	if err != nil {
		return nil, time.Time{}, err
	}
	switch opt.Freq {
	case rrule.SECONDLY, rrule.MINUTELY:
		return nil, time.Time{}, errors.New("FREQ=SECONDLY/MINUTELY is not supported for schedules")
	}
	if opt.Count < 0 || opt.Count > MaxCount {
		return nil, time.Time{}, fmt.Errorf("COUNT must be between 1 and %d", MaxCount)
	}
	if opt.Interval < 0 {
		return nil, time.Time{}, errors.New("INTERVAL must be positive")
	}
	opt.Dtstart = e.start
	if !opt.Until.IsZero() {
		opt.Until = time.Date(opt.Until.Year(), opt.Until.Month(), opt.Until.Day(), opt.Until.Hour(),
			opt.Until.Minute(), opt.Until.Second(), 0, time.UTC)
		if e.allDay && opt.Until.Hour() == 0 && opt.Until.Minute() == 0 {
			opt.Until = opt.Until.Add(24*time.Hour - time.Second) // DATE UNTIL includes that day
		}
	}
	rr, err := rrule.NewRRule(*opt)
	if err != nil {
		return nil, time.Time{}, err
	}
	var last time.Time
	if opt.Count > 0 {
		if all := rr.All(); len(all) > 0 {
			last = all[len(all)-1]
		}
	}
	return rr, last, nil
}

// window returns a rule usable for occurrences in [lo, hi]: open-ended
// HOURLY/DAILY/WEEKLY rules are re-anchored by whole periods close to lo so
// expansion cost is independent of the calendar's age.
func window(rr *rrule.RRule, lo time.Time) *rrule.RRule {
	opt := rr.OrigOptions
	if opt.Count > 0 {
		return rr
	}
	interval := opt.Interval
	if interval <= 0 {
		interval = 1
	}
	var unit time.Duration
	switch opt.Freq {
	case rrule.HOURLY:
		unit = time.Hour
	case rrule.DAILY:
		unit = 24 * time.Hour
	case rrule.WEEKLY:
		unit = 7 * 24 * time.Hour
	default:
		return rr
	}
	period := unit * time.Duration(interval)
	gap := lo.Sub(opt.Dtstart)
	k := int64(gap/period) - 1
	if k <= 0 {
		return rr
	}
	// Whole periods keep the weekday, time of day and WKST/INTERVAL grid that
	// default BYxxx values derive from DTSTART.
	opt.Dtstart = opt.Dtstart.Add(time.Duration(k) * period)
	shifted, err := rrule.NewRRule(opt)
	if err != nil {
		return rr
	}
	return shifted
}

// Periods returns every occurrence period containing at, sorted by start.
func (s *Schedule) Periods(at time.Time) []Period {
	var out []Period
	for _, e := range s.events {
		out = e.periods(at, out)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Start.Equal(out[j].Start) {
			return out[i].Start.Before(out[j].Start)
		}
		return out[i].End.Before(out[j].End)
	})
	return out
}

// Active reports whether at falls inside any occurrence (Calendar.checkMoment).
func (s *Schedule) Active(at time.Time) bool {
	for _, e := range s.events {
		if len(e.periods(at, nil)) > 0 {
			return true
		}
	}
	return false
}

func (e *event) periods(at time.Time, out []Period) []Period {
	at = at.UTC()
	na := naive(at, e.zone)
	lo := na.Add(-e.span - maxDST)
	hi := na.Add(maxDST)
	var excluded map[time.Time]bool
	for _, xr := range e.exrules {
		for _, t := range window(xr, lo).Between(lo, hi, true) {
			if excluded == nil {
				excluded = map[time.Time]bool{}
			}
			excluded[t] = true
		}
	}
	seen := map[time.Time]bool{}
	check := func(n time.Time, d duration) {
		if seen[n] || e.exdates[n] || excluded[n] || (len(e.exdays) > 0 && e.exdays[n.Format("2006-01-02")]) {
			return
		}
		seen[n] = true
		st := toInstant(n, e.zone)
		en := toInstant(n.Add(d.wall), e.zone).Add(d.exact)
		if !at.Before(st) && at.Before(en) {
			out = append(out, Period{Start: st, End: en, Summary: e.summary})
		}
	}
	// DTSTART is always the first instance (RFC 5545 3.8.5.3).
	if !e.start.Before(lo) && !e.start.After(hi) {
		check(e.start, e.dur)
	}
	for i, rr := range e.rules {
		if last := e.ruleLast[i]; !last.IsZero() && last.Before(lo) {
			continue
		}
		if until := rr.OrigOptions.Until; !until.IsZero() && until.Before(lo) {
			continue
		}
		if e.start.After(hi) {
			continue
		}
		for _, n := range window(rr, lo).Between(lo, hi, true) {
			check(n, e.dur)
		}
	}
	for _, rd := range e.rdates {
		if !rd.start.Before(na.Add(-rd.dur.total()-maxDST)) && !rd.start.After(hi) {
			check(rd.start, rd.dur)
		}
	}
	return out
}
