package groupc

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.helper.DateBuilder@45ae7321.
// java.util.Calendar is lenient: out-of-range fields roll over exactly like
// Go's time.Date normalisation (month 13 -> January next year, day 0 -> last
// day of the previous month, hour 24 -> next day), so fields are kept and
// normalised only when an add operation or Date() needs the instant.

import (
	"strconv"
	"strings"
	"time"
)

// DateBuilder mirrors upstream DateBuilder (a lenient Calendar).
type DateBuilder struct {
	loc                                  *time.Location
	year, month, day, hour, min, sec, ms int
}

// NewDateBuilder is new DateBuilder(timeZone): the epoch in loc (UTC when nil).
func NewDateBuilder(loc *time.Location) *DateBuilder {
	return NewDateBuilderAt(time.Unix(0, 0), loc)
}

// NewDateBuilderAt is new DateBuilder(time, timeZone).
func NewDateBuilderAt(t time.Time, loc *time.Location) *DateBuilder {
	if loc == nil {
		loc = time.UTC
	}
	d := &DateBuilder{loc: loc}
	d.load(t)
	return d
}

func (d *DateBuilder) load(t time.Time) {
	t = t.In(d.loc)
	d.year, d.day = t.Year(), t.Day()
	d.month = int(t.Month())
	d.hour, d.min, d.sec = t.Clock()
	d.ms = t.Nanosecond() / int(time.Millisecond)
}

// SetYear sets the year; values below 100 are 2000-based.
func (d *DateBuilder) SetYear(year int) *DateBuilder {
	if year < 100 {
		year += 2000
	}
	d.year = year
	return d
}

// SetMonth sets the month (1-12, lenient).
func (d *DateBuilder) SetMonth(month int) *DateBuilder { d.month = month; return d }

// SetDay sets the day of month (lenient).
func (d *DateBuilder) SetDay(day int) *DateBuilder { d.day = day; return d }

// SetDate sets year, month and day.
func (d *DateBuilder) SetDate(year, month, day int) *DateBuilder {
	return d.SetYear(year).SetMonth(month).SetDay(day)
}

// SetDateReverse sets day, month and year.
func (d *DateBuilder) SetDateReverse(day, month, year int) *DateBuilder {
	return d.SetDate(year, month, day)
}

// SetCurrentDate sets the date of now in the builder zone.
func (d *DateBuilder) SetCurrentDate(now time.Time) *DateBuilder {
	n := now.In(d.loc)
	return d.SetYear(n.Year()).SetMonth(int(n.Month())).SetDay(n.Day())
}

// SetHour sets the hour of day.
func (d *DateBuilder) SetHour(h int) *DateBuilder { d.hour = h; return d }

// SetMinute sets the minute.
func (d *DateBuilder) SetMinute(m int) *DateBuilder { d.min = m; return d }

// SetSecond sets the second.
func (d *DateBuilder) SetSecond(s int) *DateBuilder { d.sec = s; return d }

// SetMillis sets the millisecond.
func (d *DateBuilder) SetMillis(ms int) *DateBuilder { d.ms = ms; return d }

// SetTime sets hour, minute and second.
func (d *DateBuilder) SetTime(h, m, s int) *DateBuilder {
	return d.SetHour(h).SetMinute(m).SetSecond(s)
}

// SetTimeReverse sets second, minute and hour.
func (d *DateBuilder) SetTimeReverse(s, m, h int) *DateBuilder { return d.SetTime(h, m, s) }

// SetTimeMillis sets hour, minute, second and millisecond.
func (d *DateBuilder) SetTimeMillis(h, m, s, ms int) *DateBuilder {
	return d.SetTime(h, m, s).SetMillis(ms)
}

// AddMinute adds minutes (Calendar.add(MINUTE)).
func (d *DateBuilder) AddMinute(m int) *DateBuilder {
	d.load(d.instant().Add(time.Duration(m) * time.Minute))
	return d
}

// AddSeconds adds seconds to the instant.
func (d *DateBuilder) AddSeconds(s int64) *DateBuilder {
	d.load(d.instant().Add(time.Duration(s) * time.Second))
	return d
}

// AddMillis adds milliseconds to the instant.
func (d *DateBuilder) AddMillis(ms int64) *DateBuilder {
	d.load(d.instant().Add(time.Duration(ms) * time.Millisecond))
	return d
}

func (d *DateBuilder) instant() time.Time {
	return time.Date(d.year, time.Month(d.month), d.day, d.hour, d.min, d.sec, 0, d.loc).
		Add(time.Duration(d.ms) * time.Millisecond)
}

// Date returns the instant in UTC.
func (d *DateBuilder) Date() time.Time { return d.instant().UTC() }

// Zone resolves a time zone name like java.util.TimeZone.getTimeZone: IANA
// ids, "GMT"/"UTC" with optional +H, +HH, +HHMM or +HH:MM offsets. Unknown
// ids yield GMT (UTC), like Java.
func Zone(name string) *time.Location {
	if name == "" || name == "GMT" || name == "UTC" {
		return time.UTC
	}
	for _, prefix := range []string{"GMT", "UTC"} {
		if rest, ok := strings.CutPrefix(name, prefix); ok && rest != "" && (rest[0] == '+' || rest[0] == '-') {
			if off, ok := parseOffset(rest); ok {
				return time.FixedZone(name, off)
			}
			return time.UTC
		}
	}
	if loc, err := time.LoadLocation(name); err == nil {
		return loc
	}
	return time.UTC
}

// parseOffset parses +H, +HH, +HHMM, +HH:MM (Java custom time zone ids).
func parseOffset(s string) (int, bool) {
	sign := 1
	if s[0] == '-' {
		sign = -1
	}
	s = s[1:]
	var h, m string
	if i := strings.IndexByte(s, ':'); i >= 0 {
		h, m = s[:i], s[i+1:]
		if len(m) != 2 {
			return 0, false
		}
	} else if len(s) <= 2 {
		h = s
	} else if len(s) == 4 {
		h, m = s[:2], s[2:]
	} else {
		return 0, false
	}
	if h == "" || len(h) > 2 {
		return 0, false
	}
	hv, err := strconv.Atoi(h)
	if err != nil || hv > 23 {
		return 0, false
	}
	mv := 0
	if m != "" {
		mv, err = strconv.Atoi(m)
		if err != nil || mv > 59 {
			return 0, false
		}
	}
	return sign * (hv*3600 + mv*60), true
}
