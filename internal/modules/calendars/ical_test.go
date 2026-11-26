package calendars

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

func icsDoc(events ...string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//TrackCore//test//EN\r\n" + strings.Join(events, "") + "END:VCALENDAR\r\n"
}

func vevent(lines ...string) string {
	return "BEGIN:VEVENT\r\n" + strings.Join(lines, "\r\n") + "\r\nEND:VEVENT\r\n"
}

func mustParse(t *testing.T, data string) *Schedule {
	t.Helper()
	s, err := Parse(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return s
}

func at(s string) time.Time {
	for _, layout := range []string{"2006-01-02 15:04:05Z07", "2006-01-02 15:04:05Z07:00", time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	panic("bad time " + s)
}

func expectActive(t *testing.T, s *Schedule, cases map[string]bool) {
	t.Helper()
	for ts, want := range cases {
		if got := s.Active(at(ts)); got != want {
			t.Errorf("Active(%s) = %v, want %v", ts, got, want)
		}
	}
}

// Cases ported from Traccar v6.17.0 (Apache-2.0)
// src/test/java/org/traccar/calendar/CalendarTest.java @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
func TestUpstreamCalendarTest(t *testing.T) {
	t.Run("testCalendar", func(t *testing.T) {
		s := mustParse(t, "BEGIN:VCALENDAR\nPRODID:-//Mozilla.org/NONSGML Mozilla Calendar V1.1//EN\nVERSION:2.0\n"+
			"BEGIN:VTIMEZONE\nTZID:Asia/Yekaterinburg\nBEGIN:STANDARD\nTZOFFSETFROM:+0500\nTZOFFSETTO:+0500\nTZNAME:YEKT\nDTSTART:19700101T000000\nEND:STANDARD\nEND:VTIMEZONE\n"+
			"BEGIN:VEVENT\nCREATED:20161213T045151Z\nLAST-MODIFIED:20161213T045242Z\nDTSTAMP:20161213T045242Z\nUID:9d000df0-6354-479d-a407-218dac62c7c9\n"+
			"SUMMARY:Every night\nRRULE:FREQ=DAILY\nDTSTART;TZID=Asia/Yekaterinburg:20161130T230000\nDTEND;TZID=Asia/Yekaterinburg:20161201T070000\nTRANSP:OPAQUE\nEND:VEVENT\nEND:VCALENDAR")
		expectActive(t, s, map[string]bool{
			"2016-12-13 22:59:59+05": false, "2016-12-13 23:00:01+05": true,
			"2016-12-13 06:59:59+05": true, "2016-12-13 07:00:01+05": false,
		})
		if len(s.Periods(at("2016-12-13 06:59:59+05"))) == 0 {
			t.Fatal("findPeriods empty")
		}
		if s.Name() != "Every night" {
			t.Fatalf("name %q", s.Name())
		}
	})
	t.Run("testCalendarOverlap", func(t *testing.T) {
		s := mustParse(t, icsDoc(vevent("UID:00000000-0000-0000-0000-000000000000", "DTSTART;TZID=America/Los_Angeles:20240420T060000",
			"DTEND;TZID=America/Los_Angeles:20240421T060000", "RRULE:FREQ=DAILY", "SUMMARY:Event")))
		p0 := s.Periods(at("2014-05-13 07:00:00-07"))
		p1 := s.Periods(at("2024-05-13 05:00:00-07"))
		p2 := s.Periods(at("2024-05-13 07:00:00-07"))
		p3 := s.Periods(at("2024-05-13 08:00:00-07"))
		if len(p0) != 0 || len(p1) != 1 || len(p2) != 1 || len(p3) != 1 {
			t.Fatalf("sizes %d %d %d %d", len(p0), len(p1), len(p2), len(p3))
		}
		if p1[0] == p2[0] || p2[0] != p3[0] {
			t.Fatalf("period identity: %v %v %v", p1, p2, p3)
		}
	})
	t.Run("testUtcDateTime", func(t *testing.T) {
		s := mustParse(t, icsDoc(vevent("UID:utc1@example.com", "DTSTART:20250809T100000Z", "DTEND:20250809T110000Z", "SUMMARY:UTC Event")))
		expectActive(t, s, map[string]bool{"2025-08-09 09:30:00+00": false, "2025-08-09 10:30:00+00": true})
	})
	t.Run("testZoneIdDateTime", func(t *testing.T) {
		s := mustParse(t, icsDoc(vevent("UID:tzid1@example.com", "DTSTART;TZID=Asia/Dubai:20250809T120000", "DTEND;TZID=Asia/Dubai:20250809T130000", "SUMMARY:TZID Event")))
		expectActive(t, s, map[string]bool{"2025-08-09 11:30:00+04": false, "2025-08-09 12:30:00+04": true})
	})
	t.Run("testTokyoDailyOccurrence", func(t *testing.T) {
		s := mustParse(t, icsDoc(vevent("UID:0", "DTSTART;TZID=Asia/Tokyo:20260518T000000", "DTEND;TZID=Asia/Tokyo:20260518T060000", "RRULE:FREQ=DAILY", "SUMMARY:Event")))
		ps := s.Periods(at("2026-05-18 18:00:00+00"))
		if len(ps) != 1 || !ps[0].Start.Equal(at("2026-05-18T15:00:00Z")) || !ps[0].End.Equal(at("2026-05-18T21:00:00Z")) || ps[0].Summary != "Event" {
			t.Fatalf("periods %+v", ps)
		}
		expectActive(t, s, map[string]bool{"2026-05-18 14:00:00+00": false, "2026-05-18 18:00:00+00": true, "2026-05-18 22:00:00+00": false})
	})
	t.Run("testFloatingDateTime", func(t *testing.T) {
		s := mustParse(t, icsDoc(vevent("UID:floating1@example.com", "DTSTART:20250809T150000", "DTEND:20250811T150000", "SUMMARY:Floating")))
		expectActive(t, s, map[string]bool{"2025-08-01 12:00:00+00": false, "2025-08-10 12:00:00+00": true,
			"2025-08-09 14:59:59+00": false, "2025-08-09 15:00:00+00": true, "2025-08-11 15:00:00+00": false})
	})
	t.Run("testDateOnly", func(t *testing.T) {
		s := mustParse(t, icsDoc(vevent("UID:date1@example.com", "DTSTART;VALUE=DATE:20250809", "DTEND;VALUE=DATE:20250811", "SUMMARY:All-Day")))
		expectActive(t, s, map[string]bool{"2025-08-01 12:00:00+00": false, "2025-08-10 12:00:00+00": true,
			"2025-08-09 00:00:00+00": true, "2025-08-11 00:00:00+00": false})
	})
	t.Run("testWeekly", func(t *testing.T) {
		s := mustParse(t, icsDoc(vevent("UID:rrule1@example.com", "DTSTART:20250809T100000Z", "DTEND:20250809T110000Z", "RRULE:FREQ=WEEKLY;COUNT=4", "SUMMARY:W")))
		expectActive(t, s, map[string]bool{"2025-08-16 09:30:00+00": false, "2025-08-16 10:30:00+00": true,
			"2025-08-30 10:30:00+00": true, "2025-09-06 10:30:00+00": false}) // COUNT=4 terminates
	})
	t.Run("testMonthly", func(t *testing.T) {
		s := mustParse(t, icsDoc(vevent("UID:monthly-tzid@example.com", "DTSTART;TZID=Asia/Dubai:20250809T093000", "DTEND;TZID=Asia/Dubai:20250809T103000", "RRULE:FREQ=MONTHLY;COUNT=6", "SUMMARY:M")))
		expectActive(t, s, map[string]bool{"2025-10-09 09:00:00+04": false, "2025-10-09 10:00:00+04": true,
			"2026-01-09 10:00:00+04": true, "2026-02-09 10:00:00+04": false})
	})
}

func TestWorkingHoursAcrossDST(t *testing.T) {
	// Europe/Berlin: CET -> CEST on 2026-03-29, CEST -> CET on 2026-10-25.
	berlin := mustParse(t, icsDoc(vevent("UID:work", "SUMMARY:Working hours", "DTSTART;TZID=Europe/Berlin:20260105T090000",
		"DTEND;TZID=Europe/Berlin:20260105T170000", "RRULE:FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR")))
	expectActive(t, berlin, map[string]bool{
		"2026-03-27 07:59:00Z": false, // Fri 08:59 CET
		"2026-03-27 08:00:00Z": true,  // Fri 09:00 CET (start inclusive)
		"2026-03-27 15:59:59Z": true,  // 16:59:59 CET
		"2026-03-27 16:00:00Z": false, // 17:00 CET (end exclusive)
		"2026-03-28 10:00:00Z": false, // Saturday
		"2026-03-30 06:59:00Z": false, // Mon 08:59 CEST
		"2026-03-30 07:00:00Z": true,  // Mon 09:00 CEST
		"2026-03-30 15:30:00Z": false, // Mon 17:30 CEST
		"2026-10-23 06:30:00Z": false, // Fri 08:30 CEST
		"2026-10-23 07:00:00Z": true,  // Fri 09:00 CEST
		"2026-10-26 07:30:00Z": false, // Mon 08:30 CET
		"2026-10-26 08:00:00Z": true,  // Mon 09:00 CET
		"2026-10-26 15:59:00Z": true,  // Mon 16:59 CET
		"2026-10-26 16:00:00Z": false,
	})
	ps := berlin.Periods(at("2026-03-30 10:00:00Z"))
	if len(ps) != 1 || !ps[0].Start.Equal(at("2026-03-30 07:00:00Z")) || !ps[0].End.Equal(at("2026-03-30 15:00:00Z")) {
		t.Fatalf("CEST period: %+v", ps)
	}
	// America/New_York: EST -> EDT on 2026-03-08.
	ny := mustParse(t, icsDoc(vevent("UID:ny", "DTSTART;TZID=America/New_York:20260301T080000", "DURATION:PT1H", "RRULE:FREQ=DAILY")))
	expectActive(t, ny, map[string]bool{
		"2026-03-07 13:30:00Z": true,  // 08:30 EST
		"2026-03-07 12:30:00Z": false, // 07:30 EST
		"2026-03-09 12:30:00Z": true,  // 08:30 EDT
		"2026-03-09 13:30:00Z": false, // 09:30 EDT
	})
}

func TestGapAndOverlapResolution(t *testing.T) {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	// Gap: 02:30 does not exist on 2026-03-29 -> 03:30 CEST (Java ZonedDateTime.of).
	if got := toInstant(time.Date(2026, 3, 29, 2, 30, 0, 0, time.UTC), berlin); !got.Equal(at("2026-03-29 01:30:00Z")) {
		t.Fatalf("gap: %v", got)
	}
	// Overlap: 02:30 occurs twice on 2026-10-25 -> earlier offset (+02:00).
	if got := toInstant(time.Date(2026, 10, 25, 2, 30, 0, 0, time.UTC), berlin); !got.Equal(at("2026-10-25 00:30:00Z")) {
		t.Fatalf("overlap: %v", got)
	}
	if got := toInstant(time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC), berlin); !got.Equal(at("2026-07-01 10:00:00Z")) {
		t.Fatalf("normal: %v", got)
	}
	s := mustParse(t, icsDoc(vevent("UID:gap", "DTSTART;TZID=Europe/Berlin:20260320T023000", "DURATION:PT30M", "RRULE:FREQ=DAILY")))
	expectActive(t, s, map[string]bool{"2026-03-29 01:45:00Z": true, "2026-03-28 01:45:00Z": true, "2026-03-28 01:15:00Z": false})
	// Nominal (P1D) versus exact (PT24H) durations across the DST change.
	nominal := mustParse(t, icsDoc(vevent("UID:n", "DTSTART;TZID=Europe/Berlin:20260328T120000", "DURATION:P1D")))
	exact := mustParse(t, icsDoc(vevent("UID:e", "DTSTART;TZID=Europe/Berlin:20260328T120000", "DURATION:PT24H")))
	probe := at("2026-03-29 10:30:00Z") // 12:30 CEST: inside P1D (ends 12:00 local = 10:00Z)? no; inside PT24H (ends 11:00Z)
	if nominal.Active(probe) || !exact.Active(probe) {
		t.Fatalf("nominal=%v exact=%v", nominal.Active(probe), exact.Active(probe))
	}
}

func TestExceptionsAndExtraDates(t *testing.T) {
	s := mustParse(t, icsDoc(vevent("UID:ex", "DTSTART;TZID=Europe/Berlin:20260601T090000", "DTEND;TZID=Europe/Berlin:20260601T170000",
		"RRULE:FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR",
		"EXDATE;TZID=Europe/Berlin:20260603T090000",          // holiday (same zone)
		"EXDATE:20260605T070000Z",                            // given as UTC instant
		"RDATE;TZID=Europe/Berlin:20260606T090000",           // extra Saturday shift
		"RDATE;VALUE=PERIOD:20260607T080000Z/PT2H",           // Sunday 10-12 local
		"EXRULE:FREQ=WEEKLY;BYDAY=TH;UNTIL=20260611T235959Z", // no Thursdays until 11th
	)))
	expectActive(t, s, map[string]bool{
		"2026-06-02 08:00:00Z": true,  // Tue
		"2026-06-03 08:00:00Z": false, // EXDATE
		"2026-06-04 08:00:00Z": false, // EXRULE Thursday
		"2026-06-05 08:00:00Z": false, // EXDATE via UTC
		"2026-06-06 08:00:00Z": true,  // RDATE Saturday
		"2026-06-07 08:30:00Z": true,  // RDATE period
		"2026-06-07 10:30:00Z": false,
		"2026-06-13 08:00:00Z": false, // ordinary Saturday
		"2026-06-18 08:00:00Z": true,  // Thursday after EXRULE UNTIL
	})
	// date-valued EXDATE on a timed event excludes that day
	d := mustParse(t, icsDoc(vevent("UID:d", "DTSTART:20260601T080000Z", "DTEND:20260601T090000Z", "RRULE:FREQ=DAILY", "EXDATE;VALUE=DATE:20260602")))
	expectActive(t, d, map[string]bool{"2026-06-01 08:30:00Z": true, "2026-06-02 08:30:00Z": false, "2026-06-03 08:30:00Z": true})
}

func TestUntilCountAndOverrides(t *testing.T) {
	s := mustParse(t, icsDoc(vevent("UID:u", "DTSTART;TZID=America/New_York:20260302T100000", "DURATION:PT1H",
		"RRULE:FREQ=DAILY;UNTIL=20260305T150000Z"))) // 10:00 EST = 15:00Z, includes 5th
	expectActive(t, s, map[string]bool{"2026-03-05 15:30:00Z": true, "2026-03-06 15:30:00Z": false})
	allDay := mustParse(t, icsDoc(vevent("UID:a", "DTSTART;VALUE=DATE:20260301", "RRULE:FREQ=DAILY;UNTIL=20260303")))
	expectActive(t, allDay, map[string]bool{"2026-03-03 23:00:00Z": true, "2026-03-04 01:00:00Z": false})

	ov := mustParse(t, icsDoc(
		vevent("UID:m", "SUMMARY:Shift", "DTSTART:20260601T080000Z", "DTEND:20260601T100000Z", "RRULE:FREQ=DAILY;COUNT=10"),
		vevent("UID:m", "SUMMARY:Moved", "RECURRENCE-ID:20260603T080000Z", "DTSTART:20260603T120000Z", "DTEND:20260603T130000Z"),
		vevent("UID:m", "RECURRENCE-ID:20260604T080000Z", "STATUS:CANCELLED", "DTSTART:20260604T080000Z", "DTEND:20260604T100000Z"),
	))
	expectActive(t, ov, map[string]bool{"2026-06-02 09:00:00Z": true, "2026-06-03 09:00:00Z": false, "2026-06-03 12:30:00Z": true,
		"2026-06-04 09:00:00Z": false, "2026-06-05 09:00:00Z": true, "2026-06-11 09:00:00Z": false})
	if ps := ov.Periods(at("2026-06-03 12:30:00Z")); len(ps) != 1 || ps[0].Summary != "Moved" {
		t.Fatalf("override period: %+v", ps)
	}
}

func TestTimezoneResolutionVariants(t *testing.T) {
	cases := map[string]string{
		"windows": "DTSTART;TZID=W. Europe Standard Time:20260601T090000",
		"mozilla": "DTSTART;TZID=/mozilla.org/20050126_1/Europe/Berlin:20260601T090000",
		"quoted":  `DTSTART;TZID="Europe/Berlin":20260601T090000`,
	}
	for name, start := range cases {
		s := mustParse(t, icsDoc(vevent("UID:"+name, start, "DURATION:PT1H")))
		if !s.Active(at("2026-06-01 07:30:00Z")) || s.Active(at("2026-06-01 08:30:00Z")) {
			t.Errorf("%s: wrong zone", name)
		}
	}
	custom := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VTIMEZONE\r\nTZID:Depot Time\r\nBEGIN:STANDARD\r\nDTSTART:19700101T000000\r\n" +
		"TZOFFSETFROM:+0530\r\nTZOFFSETTO:+0530\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\n" +
		vevent("UID:c", "DTSTART;TZID=Depot Time:20260601T100000", "DURATION:PT1H") + "END:VCALENDAR\r\n"
	s := mustParse(t, custom)
	if !s.Active(at("2026-06-01 04:45:00Z")) {
		t.Fatal("fixed-offset VTIMEZONE not applied")
	}
	lic := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VTIMEZONE\r\nTZID:Custom Berlin\r\nX-LIC-LOCATION:Europe/Berlin\r\nBEGIN:STANDARD\r\nDTSTART:19701025T030000\r\n" +
		"TZOFFSETFROM:+0200\r\nTZOFFSETTO:+0100\r\nEND:STANDARD\r\nBEGIN:DAYLIGHT\r\nDTSTART:19700329T020000\r\nTZOFFSETFROM:+0100\r\nTZOFFSETTO:+0200\r\nEND:DAYLIGHT\r\nEND:VTIMEZONE\r\n" +
		vevent("UID:l", "DTSTART;TZID=Custom Berlin:20260601T090000", "DURATION:PT1H") + "END:VCALENDAR\r\n"
	if !mustParse(t, lic).Active(at("2026-06-01 07:30:00Z")) {
		t.Fatal("X-LIC-LOCATION not applied")
	}
}

func TestParseValidation(t *testing.T) {
	many := strings.Repeat(vevent("UID:x", "DTSTART:20260101T000000Z", "DURATION:PT1H"), MaxEvents+1)
	cases := map[string]string{
		"empty":           "",
		"garbage":         "hello world",
		"no vevent":       "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nEND:VCALENDAR\r\n",
		"missing dtstart": icsDoc(vevent("UID:1", "DTEND:20260101T010000Z")),
		"missing end":     icsDoc(vevent("UID:1", "DTSTART:20260101T000000Z")),
		"end before":      icsDoc(vevent("UID:1", "DTSTART:20260101T020000Z", "DTEND:20260101T010000Z")),
		"both end":        icsDoc(vevent("UID:1", "DTSTART:20260101T000000Z", "DTEND:20260101T010000Z", "DURATION:PT1H")),
		"bad rrule":       icsDoc(vevent("UID:1", "DTSTART:20260101T000000Z", "DURATION:PT1H", "RRULE:FREQ=FORTNIGHTLY")),
		"rrule no freq":   icsDoc(vevent("UID:1", "DTSTART:20260101T000000Z", "DURATION:PT1H", "RRULE:COUNT=3")),
		"minutely":        icsDoc(vevent("UID:1", "DTSTART:20260101T000000Z", "DURATION:PT1H", "RRULE:FREQ=MINUTELY")),
		"huge count":      icsDoc(vevent("UID:1", "DTSTART:20260101T000000Z", "DURATION:PT1H", fmt.Sprintf("RRULE:FREQ=DAILY;COUNT=%d", MaxCount+1))),
		"unknown tzid":    icsDoc(vevent("UID:1", "DTSTART;TZID=Mars/Olympus:20260101T000000", "DURATION:PT1H")),
		"bad date":        icsDoc(vevent("UID:1", "DTSTART:2026-01-01", "DURATION:PT1H")),
		"bad duration":    icsDoc(vevent("UID:1", "DTSTART:20260101T000000Z", "DURATION:1H")),
		"mixed types":     icsDoc(vevent("UID:1", "DTSTART;VALUE=DATE:20260101", "DTEND:20260102T000000Z")),
		"bad exdate":      icsDoc(vevent("UID:1", "DTSTART:20260101T000000Z", "DURATION:PT1H", "EXDATE:yesterday")),
		"thisandfuture":   icsDoc(vevent("UID:1", "RECURRENCE-ID;RANGE=THISANDFUTURE:20260102T000000Z", "DTSTART:20260102T000000Z", "DURATION:PT1H")),
		"too many events": icsDoc(many),
		"long line":       icsDoc(vevent("UID:1", "DTSTART:20260101T000000Z", "DURATION:PT1H", "DESCRIPTION:"+strings.Repeat("a", MaxLineBytes))),
		"too large":       strings.Repeat("X", MaxDataBytes+1),
	}
	for name, data := range cases {
		_, err := Parse(data)
		var pe *ParseError
		if !errors.As(err, &pe) || len(pe.Problems) == 0 {
			t.Errorf("%s: want ParseError, got %v", name, err)
		}
	}
	// every invalid event is reported, not just the first
	_, err := Parse(icsDoc(vevent("UID:1", "DTEND:20260101T010000Z"), vevent("UID:2", "DTSTART;TZID=Nowhere:20260101T000000", "DURATION:PT1H")))
	var pe *ParseError
	if !errors.As(err, &pe) || len(pe.Problems) != 2 {
		t.Fatalf("want 2 problems, got %v", err)
	}
}

// bruteActive expands without the windowing optimisation (reference model).
func bruteActive(s *Schedule, t time.Time) bool {
	for _, e := range s.events {
		for _, rr := range e.rules {
			for _, n := range rr.Between(e.start.Add(-time.Hour), naive(t, e.zone).Add(maxDST), true) {
				if e.exdates[n] {
					continue
				}
				st := toInstant(n, e.zone)
				en := toInstant(n.Add(e.dur.wall), e.zone).Add(e.dur.exact)
				if !t.Before(st) && t.Before(en) {
					return true
				}
			}
		}
	}
	return false
}

func TestWindowedExpansionMatchesBruteForce(t *testing.T) {
	rules := []string{
		"RRULE:FREQ=DAILY;INTERVAL=3",
		"RRULE:FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,WE;WKST=SU",
		"RRULE:FREQ=HOURLY;INTERVAL=7",
		"RRULE:FREQ=MONTHLY;BYDAY=-1FR",
		"RRULE:FREQ=WEEKLY;UNTIL=20270101T000000Z",
		"RRULE:FREQ=DAILY;BYMONTH=3,10;BYHOUR=1,2,3",
	}
	r := rand.New(rand.NewPCG(1, 2))
	for _, rule := range rules {
		s := mustParse(t, icsDoc(vevent("UID:w", "DTSTART;TZID=Europe/Berlin:20200103T013000", "DURATION:PT2H30M", rule)))
		base := at("2025-01-01 00:00:00Z")
		for i := 0; i < 300; i++ {
			probe := base.Add(time.Duration(r.Int64N(int64(2 * 365 * 24 * time.Hour))))
			if got, want := s.Active(probe), bruteActive(s, probe); got != want {
				t.Fatalf("%s at %s: windowed=%v brute=%v", rule, probe, got, want)
			}
		}
	}
}

func TestEvaluationCostIndependentOfAge(t *testing.T) {
	s := mustParse(t, icsDoc(vevent("UID:old", "DTSTART;TZID=Europe/Berlin:19900101T090000", "DURATION:PT8H", "RRULE:FREQ=DAILY")))
	start := time.Now()
	for i := 0; i < 2000; i++ {
		s.Active(at("2026-06-01 08:00:00Z").Add(time.Duration(i) * time.Minute))
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("2000 evaluations took %v", d)
	}
	if !s.Active(at("2026-06-01 08:00:00Z")) {
		t.Fatal("old daily rule not active")
	}
}
