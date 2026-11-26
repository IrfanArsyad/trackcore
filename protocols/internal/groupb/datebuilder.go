package groupb

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.helper.DateBuilder@45ae7321.
// java.util.Calendar lenient semantics are reproduced by deferring field
// normalisation until a time is computed (Date, AddSeconds, AddMillis,
// AddMinute), so e.g. setMonth(2) on a Jan-31 base followed by setDay(5)
// yields Feb 5 exactly like upstream.

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// DateBuilder builds a time from calendar fields.
type DateBuilder struct {
	loc                         *time.Location
	year, month, day            int
	hour, minute, second, milli int
}

// NewDateBuilder is new DateBuilder() (UTC, epoch base).
func NewDateBuilder() *DateBuilder { return NewDateBuilderIn(time.UTC) }

// NewDateBuilderIn is new DateBuilder(timeZone) (epoch base).
func NewDateBuilderIn(loc *time.Location) *DateBuilder {
	return NewDateBuilderAt(time.Unix(0, 0), loc)
}

// NewDateBuilderAt is new DateBuilder(time, timeZone).
func NewDateBuilderAt(t time.Time, loc *time.Location) *DateBuilder {
	if loc == nil {
		loc = time.UTC
	}
	b := &DateBuilder{loc: loc}
	b.load(t)
	return b
}

func (b *DateBuilder) load(t time.Time) {
	t = t.In(b.loc)
	b.year, b.month, b.day = t.Year(), int(t.Month()), t.Day()
	b.hour, b.minute, b.second = t.Hour(), t.Minute(), t.Second()
	b.milli = t.Nanosecond() / int(time.Millisecond)
}

// SetYear sets the year (values below 100 are 2000-based).
func (b *DateBuilder) SetYear(year int) *DateBuilder {
	if year < 100 {
		year += 2000
	}
	b.year = year
	return b
}

// SetMonth sets the 1-based month.
func (b *DateBuilder) SetMonth(month int) *DateBuilder { b.month = month; return b }

// SetDay sets the day of month.
func (b *DateBuilder) SetDay(day int) *DateBuilder { b.day = day; return b }

// SetDate sets year, month and day.
func (b *DateBuilder) SetDate(year, month, day int) *DateBuilder {
	return b.SetYear(year).SetMonth(month).SetDay(day)
}

// SetDateReverse sets day, month and year.
func (b *DateBuilder) SetDateReverse(day, month, year int) *DateBuilder {
	return b.SetDate(year, month, day)
}

// SetCurrentDate sets the date of now in the builder's zone.
func (b *DateBuilder) SetCurrentDate(now time.Time) *DateBuilder {
	n := now.In(b.loc)
	return b.SetYear(n.Year()).SetMonth(int(n.Month())).SetDay(n.Day())
}

// SetHour sets the hour of day.
func (b *DateBuilder) SetHour(hour int) *DateBuilder { b.hour = hour; return b }

// SetMinute sets the minute.
func (b *DateBuilder) SetMinute(minute int) *DateBuilder { b.minute = minute; return b }

// AddMinute adds minutes.
func (b *DateBuilder) AddMinute(minute int) *DateBuilder {
	b.load(b.Date().Add(time.Duration(minute) * time.Minute))
	return b
}

// SetSecond sets the second.
func (b *DateBuilder) SetSecond(second int) *DateBuilder { b.second = second; return b }

// AddSeconds adds seconds.
func (b *DateBuilder) AddSeconds(seconds int64) *DateBuilder {
	return b.AddMillis(seconds * 1000)
}

// SetMillis sets the millisecond.
func (b *DateBuilder) SetMillis(millis int) *DateBuilder { b.milli = millis; return b }

// AddMillis adds milliseconds.
func (b *DateBuilder) AddMillis(millis int64) *DateBuilder {
	b.load(time.UnixMilli(b.Date().UnixMilli() + millis))
	return b
}

// SetTime sets hour, minute and second.
func (b *DateBuilder) SetTime(hour, minute, second int) *DateBuilder {
	return b.SetHour(hour).SetMinute(minute).SetSecond(second)
}

// SetTimeReverse sets second, minute and hour.
func (b *DateBuilder) SetTimeReverse(second, minute, hour int) *DateBuilder {
	return b.SetTime(hour, minute, second)
}

// SetTimeMillis sets hour, minute, second and millisecond.
func (b *DateBuilder) SetTimeMillis(hour, minute, second, millis int) *DateBuilder {
	return b.SetTime(hour, minute, second).SetMillis(millis)
}

// Date computes the time (lenient normalisation of all fields), in UTC.
func (b *DateBuilder) Date() time.Time {
	return time.Date(b.year, time.Month(b.month), b.day, b.hour, b.minute, b.second,
		b.milli*int(time.Millisecond), b.loc).UTC()
}

var gmtOffset = regexp.MustCompile(`^(?:GMT|UTC)?([+-])(\d{1,2})(?::?(\d{2}))?$`)

// JavaTimeZone resolves an id like java.util.TimeZone.getTimeZone: "UTC",
// "GMT", "GMT+3", "GMT-03:30" and IANA names; unknown ids are GMT.
func JavaTimeZone(id string) *time.Location {
	switch id {
	case "", "UTC", "GMT", "Z":
		return time.UTC
	}
	if m := gmtOffset.FindStringSubmatch(id); m != nil && (strings.HasPrefix(id, "GMT") || strings.HasPrefix(id, "UTC")) {
		h, _ := strconv.Atoi(m[2])
		mi := 0
		if m[3] != "" {
			mi, _ = strconv.Atoi(m[3])
		}
		if h > 23 || mi > 59 {
			return time.UTC
		}
		off := h*3600 + mi*60
		if m[1] == "-" {
			off = -off
		}
		return time.FixedZone(id, off)
	}
	if strings.Contains(id, "/") {
		if loc, err := time.LoadLocation(id); err == nil {
			return loc
		}
	}
	return time.UTC
}
