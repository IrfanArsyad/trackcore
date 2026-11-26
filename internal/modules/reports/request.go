package reports

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
)

// Kind names a report type (API-ROUTES.md "Reports").
type Kind string

// Report kinds.
const (
	KindCombined    Kind = "combined"
	KindRoute       Kind = "route"
	KindPositions   Kind = "positions"
	KindEvents      Kind = "events"
	KindTrips       Kind = "trips"
	KindStops       Kind = "stops"
	KindSummary     Kind = "summary"
	KindGeofences   Kind = "geofences"
	KindChart       Kind = "chart"
	KindStatistics  Kind = "statistics"
	KindDrivers     Kind = "drivers"
	KindMaintenance Kind = "maintenance"
)

// Kinds lists every supported report kind.
var Kinds = []Kind{KindCombined, KindRoute, KindPositions, KindEvents, KindTrips, KindStops, KindSummary,
	KindGeofences, KindChart, KindStatistics, KindDrivers, KindMaintenance}

// Valid reports a known kind.
func (k Kind) Valid() bool { return slices.Contains(Kinds, k) }

// Format is an output format.
type Format string

// Output formats.
const (
	FormatJSON Format = "json"
	FormatCSV  Format = "csv"
	FormatXLSX Format = "xlsx"
)

// Valid reports a known format.
func (f Format) Valid() bool { return f == FormatJSON || f == FormatCSV || f == FormatXLSX }

// ContentType returns the MIME type of the format.
func (f Format) ContentType() string {
	switch f {
	case FormatCSV:
		return "text/csv; charset=utf-8"
	case FormatXLSX:
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	}
	return "application/json; charset=utf-8"
}

// Bounds applied to filter lists.
const (
	maxFilterIDs   = 1000
	maxChartKeys   = 10
	maxEventTypes  = 50
	maxAlarmFilter = 50
)

// Periods accepted by the `period` filter (computed in the report timezone).
var Periods = []string{"today", "yesterday", "thisWeek", "previousWeek", "thisMonth", "previousMonth"}

var chartKeyRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.]{0,63}$`)

// FiltersInput is the wire form of report filters (query string for
// synchronous reports, JSON body for jobs and schedules).
type FiltersInput struct {
	DeviceIDs   []uuid.UUID `json:"deviceIds,omitempty"`
	GroupIDs    []uuid.UUID `json:"groupIds,omitempty"`
	From        string      `json:"from,omitempty"`
	To          string      `json:"to,omitempty"`
	Period      string      `json:"period,omitempty"`
	Timezone    string      `json:"timezone,omitempty"`
	Types       []string    `json:"types,omitempty"`
	Alarms      []string    `json:"alarms,omitempty"`
	GeofenceIDs []uuid.UUID `json:"geofenceIds,omitempty"`
	DriverIDs   []uuid.UUID `json:"driverIds,omitempty"`
	Keys        []string    `json:"keys,omitempty"`
	Daily       bool        `json:"daily,omitempty"`
}

// Filters are resolved, validated report parameters with an absolute UTC
// range. They are stored with background jobs so a job always reproduces
// the range that was requested, even for relative periods.
type Filters struct {
	DeviceIDs   []uuid.UUID `json:"deviceIds,omitempty"`
	GroupIDs    []uuid.UUID `json:"groupIds,omitempty"`
	From        time.Time   `json:"from"`
	To          time.Time   `json:"to"`
	Timezone    string      `json:"timezone"`
	Types       []string    `json:"types,omitempty"`
	Alarms      []string    `json:"alarms,omitempty"`
	GeofenceIDs []uuid.UUID `json:"geofenceIds,omitempty"`
	DriverIDs   []uuid.UUID `json:"driverIds,omitempty"`
	Keys        []string    `json:"keys,omitempty"`
	Daily       bool        `json:"daily,omitempty"`
}

// Location returns the filter timezone (UTC when unset/invalid).
func (f Filters) Location() *time.Location {
	if loc, err := loadLocation(f.Timezone); err == nil {
		return loc
	}
	return time.UTC
}

func loadLocation(name string) (*time.Location, error) {
	if name == "" {
		return time.UTC, nil
	}
	// "Local" depends on the host and is never a valid user timezone.
	if strings.EqualFold(name, "local") || len(name) > 64 {
		return nil, fmt.Errorf("invalid timezone %q", name)
	}
	return time.LoadLocation(name)
}

// FiltersFromQuery parses the synchronous report query string.
func FiltersFromQuery(r *http.Request) (FiltersInput, error) {
	q := r.URL.Query()
	var in FiltersInput
	var err error
	if in.DeviceIDs, err = httpx.QueryUUIDs(r, "deviceId"); err != nil {
		return in, err
	}
	if in.GroupIDs, err = httpx.QueryUUIDs(r, "groupId"); err != nil {
		return in, err
	}
	if in.GeofenceIDs, err = httpx.QueryUUIDs(r, "geofenceId"); err != nil {
		return in, err
	}
	if in.DriverIDs, err = httpx.QueryUUIDs(r, "driverId"); err != nil {
		return in, err
	}
	in.From, in.To, in.Period, in.Timezone = q.Get("from"), q.Get("to"), q.Get("period"), q.Get("timezone")
	in.Types = splitList(q["type"])
	in.Alarms = splitList(q["alarm"])
	in.Keys = splitList(q["keys"])
	in.Daily = httpx.QueryBool(r, "daily")
	return in, nil
}

func splitList(vals []string) []string {
	var out []string
	for _, v := range vals {
		for _, s := range strings.Split(v, ",") {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// resolveOpts controls Resolve.
type resolveOpts struct {
	defaultTZ string
	now       time.Time
	maxRange  time.Duration
	// noRange is used by schedules: the range is computed per period.
	noRange bool
}

// Resolve validates the filters for kind and computes the absolute range.
func (in FiltersInput) Resolve(kind Kind, o resolveOpts) (Filters, error) {
	var v httpx.Validation
	f := Filters{DeviceIDs: dedupe(in.DeviceIDs), GroupIDs: dedupe(in.GroupIDs), GeofenceIDs: dedupe(in.GeofenceIDs),
		DriverIDs: dedupe(in.DriverIDs), Daily: in.Daily}
	tz := in.Timezone
	if tz == "" {
		tz = o.defaultTZ
	}
	loc, err := loadLocation(tz)
	if err != nil {
		if in.Timezone != "" {
			v.Add("timezone", "unknown IANA timezone")
		}
		loc, tz = time.UTC, "UTC"
	}
	if tz == "" {
		tz = "UTC"
	}
	f.Timezone = tz
	if len(f.DeviceIDs) == 0 && len(f.GroupIDs) == 0 {
		v.Add("deviceId", "at least one deviceId or groupId is required")
	}
	v.Check(len(f.DeviceIDs) <= maxFilterIDs, "deviceId", fmt.Sprintf("at most %d devices", maxFilterIDs))
	v.Check(len(f.GroupIDs) <= maxFilterIDs, "groupId", fmt.Sprintf("at most %d groups", maxFilterIDs))
	v.Check(len(f.GeofenceIDs) <= maxFilterIDs, "geofenceId", fmt.Sprintf("at most %d geofences", maxFilterIDs))
	v.Check(len(f.DriverIDs) <= maxFilterIDs, "driverId", fmt.Sprintf("at most %d drivers", maxFilterIDs))

	for _, t := range in.Types {
		if t == "allEvents" {
			f.Types = nil
			break
		}
		if !slices.Contains(contracts.EventTypes, t) {
			v.Add("type", "unknown event type "+t)
			continue
		}
		if !slices.Contains(f.Types, t) {
			f.Types = append(f.Types, t)
		}
	}
	v.Check(len(in.Types) <= maxEventTypes, "type", "too many event types")
	for _, a := range in.Alarms {
		if !slices.Contains(contracts.AlarmTypes, a) {
			v.Add("alarm", "unknown alarm type "+a)
		} else if !slices.Contains(f.Alarms, a) {
			f.Alarms = append(f.Alarms, a)
		}
	}
	v.Check(len(in.Alarms) <= maxAlarmFilter, "alarm", "too many alarm types")
	if kind == KindChart {
		if len(in.Keys) == 0 {
			v.Add("keys", "at least one telemetry key is required for the chart report")
		}
		v.Check(len(in.Keys) <= maxChartKeys, "keys", fmt.Sprintf("at most %d keys", maxChartKeys))
		for _, k := range in.Keys {
			if !chartKeyRe.MatchString(k) {
				v.Add("keys", "invalid key "+k)
			} else if !slices.Contains(f.Keys, k) {
				f.Keys = append(f.Keys, k)
			}
		}
	}

	if o.noRange {
		if in.From != "" || in.To != "" || in.Period != "" {
			v.Add("from", "scheduled reports compute their own period; from/to/period must be empty")
		}
		return f, v.Err()
	}
	now := o.now
	if now.IsZero() {
		now = time.Now()
	}
	switch {
	case in.Period != "":
		if in.From != "" || in.To != "" {
			v.Add("period", "period cannot be combined with from/to")
			break
		}
		from, to, ok := PeriodRange(in.Period, now, loc)
		if !ok {
			v.Add("period", "must be one of "+strings.Join(Periods, ", "))
			break
		}
		f.From, f.To = from, to
	default:
		from, ferr := parseReportTime(in.From, loc, false)
		to, terr := parseReportTime(in.To, loc, true)
		if in.From == "" {
			v.Add("from", "required")
		} else if ferr != nil {
			v.Add("from", "must be ISO-8601 date-time or YYYY-MM-DD")
		}
		if in.To == "" {
			v.Add("to", "required")
		} else if terr != nil {
			v.Add("to", "must be ISO-8601 date-time or YYYY-MM-DD")
		}
		f.From, f.To = from, to
	}
	if err := v.Err(); err != nil {
		return f, err
	}
	if !f.To.After(f.From) {
		return f, httpx.Invalid("to", "must be after from")
	}
	if o.maxRange > 0 && f.To.Sub(f.From) > o.maxRange {
		return f, httpx.Invalid("to", fmt.Sprintf("range exceeds maximum of %s", o.maxRange))
	}
	return f, nil
}

// parseReportTime accepts RFC3339 timestamps (absolute) or YYYY-MM-DD dates,
// which are interpreted in loc. A date-only `to` is inclusive: it resolves
// to the start of the following day.
func parseReportTime(s string, loc *time.Location, end bool) (time.Time, error) {
	if s == "" {
		return time.Time{}, fmt.Errorf("empty")
	}
	if len(s) == len("2006-01-02") {
		d, err := time.ParseInLocation("2006-01-02", s, loc)
		if err != nil {
			return time.Time{}, err
		}
		if end {
			d = d.AddDate(0, 0, 1)
		}
		return d.UTC(), nil
	}
	return httpx.ParseTime(s)
}

// PeriodRange computes a relative period in loc. Weeks start on Monday (ISO-8601).
func PeriodRange(period string, now time.Time, loc *time.Location) (from, to time.Time, ok bool) {
	n := now.In(loc)
	day := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, loc)
	week := day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
	month := time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, loc)
	switch period {
	case "today":
		from, to = day, day.AddDate(0, 0, 1)
	case "yesterday":
		from, to = day.AddDate(0, 0, -1), day
	case "thisWeek":
		from, to = week, week.AddDate(0, 0, 7)
	case "previousWeek":
		from, to = week.AddDate(0, 0, -7), week
	case "thisMonth":
		from, to = month, month.AddDate(0, 1, 0)
	case "previousMonth":
		from, to = month.AddDate(0, -1, 0), month
	default:
		return time.Time{}, time.Time{}, false
	}
	return from.UTC(), to.UTC(), true
}

func dedupe(ids []uuid.UUID) []uuid.UUID {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[uuid.UUID]struct{}, len(ids))
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok || id == uuid.Nil {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
