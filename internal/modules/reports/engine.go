package reports

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
)

// Report is a generated report. JSON output: {kind, from, to, timezone, items}.
type Report struct {
	Kind     Kind      `json:"kind"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	Timezone string    `json:"timezone"`
	Items    any       `json:"items"`
	Table    Table     `json:"-"`
}

// Rows returns the number of exported rows.
func (r *Report) Rows() int { return len(r.Table.Rows) }

// ErrRowLimit is returned when a report exceeds its row budget.
var ErrRowLimit = &httpx.Error{Status: 413, Code: "report_too_large", Message: "report exceeds the row limit"}

// budget bounds generated (out) or scanned rows.
type budget struct {
	limit int
	used  int
	err   error
}

func (b *budget) take(n int) error {
	b.used += n
	if b.limit > 0 && b.used > b.limit {
		return b.err
	}
	return nil
}

// generator holds the state of one report run.
type generator struct {
	ctx      context.Context
	s        *Service
	p        *auth.Principal
	f        Filters
	loc      *time.Location
	devices  []contracts.DeviceInfo
	out      *budget
	scan     *budget
	progress func(done, total int)
}

const positionPage = 1000

func (g *generator) tenant() uuid.UUID { return g.p.TenantID }

func (g *generator) deviceIDs() []uuid.UUID {
	ids := make([]uuid.UUID, len(g.devices))
	for i, d := range g.devices {
		ids[i] = d.ID
	}
	return ids
}

func (g *generator) step(i int) {
	if g.progress != nil {
		g.progress(i+1, len(g.devices))
	}
}

func (g *generator) eachPosition(dev uuid.UUID, from, to time.Time, fn func(contracts.Position) error) error {
	var cur *contracts.Cursor
	for {
		if err := g.ctx.Err(); err != nil {
			return err
		}
		batch, err := g.s.d.Positions.Range(g.ctx, g.tenant(), dev, from, to, positionPage, cur)
		if err != nil {
			return fmt.Errorf("reports: read positions: %w", err)
		}
		for _, pos := range batch {
			if err := g.scan.take(1); err != nil {
				return err
			}
			if err := fn(pos); err != nil {
				return err
			}
		}
		if len(batch) < positionPage {
			return nil
		}
		last := batch[len(batch)-1]
		cur = &contracts.Cursor{FixTime: last.FixTime, ID: last.ID}
	}
}

// events reads events of the selected devices (types nil = all) in pages.
func (g *generator) events(types []string, fn func(contracts.Event) error) error {
	ids := g.deviceIDs()
	if len(ids) == 0 {
		return nil
	}
	const page = 1000
	for off := 0; ; off += page {
		if err := g.ctx.Err(); err != nil {
			return err
		}
		batch, err := g.s.d.Events.Range(g.ctx, g.tenant(), ids, types, g.f.From, g.f.To, page, off)
		if err != nil {
			return fmt.Errorf("reports: read events: %w", err)
		}
		for _, e := range batch {
			if e.TenantID != uuid.Nil && e.TenantID != g.tenant() {
				continue // defensive: never mix tenants
			}
			if err := g.scan.take(1); err != nil {
				return err
			}
			if err := fn(e); err != nil {
				return err
			}
		}
		if len(batch) < page {
			return nil
		}
	}
}

func (g *generator) row(t *Table, vals ...any) error {
	if err := g.out.take(1); err != nil {
		return err
	}
	t.add(vals...)
	return nil
}

func requireReader(ok bool, what string) error {
	if !ok {
		return httpx.Unavailable(what + " module not available")
	}
	return nil
}

// run dispatches to the kind generator.
func (g *generator) run(kind Kind) (*Report, error) {
	rep := &Report{Kind: kind, From: g.f.From, To: g.f.To, Timezone: g.f.Timezone}
	var err error
	switch kind {
	case KindRoute:
		err = g.positionsReport(rep, false)
	case KindPositions:
		err = g.positionsReport(rep, true)
	case KindEvents:
		err = g.eventsReport(rep)
	case KindTrips:
		err = g.tripsReport(rep)
	case KindStops:
		err = g.stopsReport(rep)
	case KindSummary:
		err = g.summaryReport(rep)
	case KindGeofences:
		err = g.geofencesReport(rep)
	case KindChart:
		err = g.chartReport(rep)
	case KindStatistics:
		err = g.statisticsReport(rep)
	case KindDrivers:
		err = g.driversReport(rep)
	case KindMaintenance:
		err = g.maintenanceReport(rep)
	case KindCombined:
		err = g.combinedReport(rep)
	default:
		return nil, httpx.NotFound("report kind")
	}
	if err != nil {
		return nil, err
	}
	return rep, nil
}

// ---------------------------------------------------------------- route / positions

// PositionItem is a route/positions report row.
type PositionItem struct {
	contracts.Position
	DeviceName string `json:"deviceName"`
}

// positionsReport ports RouteReportProvider: every position of every
// selected device ordered by fix time. The positions kind additionally
// exports protocol, times, accuracy and attributes.
// Ported from Traccar v6.17.0 (Apache-2.0) src/main/java/org/traccar/reports/RouteReportProvider.java@45ae7321
func (g *generator) positionsReport(rep *Report, full bool) error {
	if err := requireReader(g.s.d.Positions != nil, "positions"); err != nil {
		return err
	}
	items := []PositionItem{}
	if full {
		rep.Table.Columns = []Column{{"device", ColText}, {"fixTime", ColTime}, {"deviceTime", ColTime}, {"serverTime", ColTime},
			{"protocol", ColText}, {"valid", ColBool}, {"latitude", ColCoord}, {"longitude", ColCoord}, {"altitude", ColNumber},
			{"speed", ColSpeed}, {"course", ColNumber}, {"accuracy", ColNumber}, {"address", ColText},
			{"totalDistance", ColDistance}, {"attributes", ColJSON}}
	} else {
		rep.Table.Columns = []Column{{"device", ColText}, {"fixTime", ColTime}, {"latitude", ColCoord}, {"longitude", ColCoord},
			{"altitude", ColNumber}, {"speed", ColSpeed}, {"course", ColNumber}, {"address", ColText}, {"valid", ColBool},
			{"totalDistance", ColDistance}}
	}
	for i, d := range g.devices {
		err := g.eachPosition(d.ID, g.f.From, g.f.To, func(pos contracts.Position) error {
			var err error
			if full {
				err = g.row(&rep.Table, d.Name, pos.FixTime, pos.DeviceTime, pos.ServerTime, pos.Protocol, pos.Valid,
					pos.Latitude, pos.Longitude, pos.Altitude, pos.Speed, pos.Course, pos.Accuracy, pos.Address,
					pos.TotalDistance, pos.Attributes)
			} else {
				err = g.row(&rep.Table, d.Name, pos.FixTime, pos.Latitude, pos.Longitude, pos.Altitude, pos.Speed,
					pos.Course, pos.Address, pos.Valid, pos.TotalDistance)
			}
			if err != nil {
				return err
			}
			items = append(items, PositionItem{Position: pos, DeviceName: d.Name})
			return nil
		})
		if err != nil {
			return err
		}
		g.step(i)
	}
	rep.Items = items
	return nil
}

// ---------------------------------------------------------------- events

// EventItem is an events report row.
type EventItem struct {
	contracts.Event
	DeviceName      string `json:"deviceName"`
	GeofenceName    string `json:"geofenceName,omitempty"`
	MaintenanceName string `json:"maintenanceName,omitempty"`
}

func alarmOf(e contracts.Event) string {
	if s, ok := e.Attributes["alarm"].(string); ok {
		return s
	}
	return ""
}

// eventsReport ports EventsReportProvider including the alarm subtype filter.
// Ported from Traccar v6.17.0 (Apache-2.0) src/main/java/org/traccar/reports/EventsReportProvider.java@45ae7321
func (g *generator) eventsReport(rep *Report) error {
	if err := requireReader(g.s.d.Events != nil, "events"); err != nil {
		return err
	}
	names := g.deviceNames()
	var evs []contracts.Event
	err := g.events(g.f.Types, func(e contracts.Event) error {
		if e.Type == contracts.EventAlarm && len(g.f.Alarms) > 0 && !slices.Contains(g.f.Alarms, alarmOf(e)) {
			return nil
		}
		if err := g.out.take(1); err != nil {
			return err
		}
		evs = append(evs, e)
		return nil
	})
	if err != nil {
		return err
	}
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].EventTime.Before(evs[j].EventTime) })
	geoNames := g.geofenceNames(evs)
	mntNames := g.maintenanceNames(evs)
	rep.Table.Columns = []Column{{"eventTime", ColTime}, {"device", ColText}, {"type", ColText}, {"alarm", ColText},
		{"geofence", ColText}, {"maintenance", ColText}}
	items := make([]EventItem, 0, len(evs))
	for _, e := range evs {
		it := EventItem{Event: e, DeviceName: names[e.DeviceID]}
		if e.GeofenceID != nil {
			it.GeofenceName = geoNames[*e.GeofenceID]
		}
		if e.MaintenanceID != nil {
			it.MaintenanceName = mntNames[*e.MaintenanceID]
		}
		items = append(items, it)
		rep.Table.add(e.EventTime, it.DeviceName, e.Type, alarmOf(e), it.GeofenceName, it.MaintenanceName)
	}
	rep.Items = items
	return nil
}

func (g *generator) deviceNames() map[uuid.UUID]string {
	m := make(map[uuid.UUID]string, len(g.devices))
	for _, d := range g.devices {
		m[d.ID] = d.Name
	}
	return m
}

func (g *generator) geofenceNames(evs []contracts.Event) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	if g.s.d.Geofences == nil {
		return out
	}
	var ids []uuid.UUID
	for _, e := range evs {
		if e.GeofenceID != nil {
			ids = append(ids, *e.GeofenceID)
		}
	}
	ids = dedupe(ids)
	if len(ids) == 0 {
		return out
	}
	gs, err := g.s.d.Geofences.GetMany(g.ctx, g.tenant(), ids)
	if err != nil {
		g.s.log.Warn("reports: geofence names unavailable", "err", err)
		return out
	}
	for _, x := range gs {
		out[x.ID] = x.Name
	}
	return out
}

func (g *generator) maintenanceNames(evs []contracts.Event) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	if g.s.d.Maintenance == nil {
		return out
	}
	var ids []uuid.UUID
	for _, e := range evs {
		if e.MaintenanceID != nil {
			ids = append(ids, *e.MaintenanceID)
		}
	}
	ids = dedupe(ids)
	if len(ids) == 0 {
		return out
	}
	ms, err := g.s.d.Maintenance.GetMany(g.ctx, g.tenant(), ids)
	if err != nil {
		g.s.log.Warn("reports: maintenance names unavailable", "err", err)
		return out
	}
	for _, x := range ms {
		out[x.ID] = x.Name
	}
	return out
}

// ---------------------------------------------------------------- trips / stops

// TripItem is a trips report row.
type TripItem struct {
	contracts.Trip
	DeviceName string `json:"deviceName"`
}

// StopItem is a stops report row.
type StopItem struct {
	contracts.Stop
	DeviceName string `json:"deviceName"`
}

// tripsReport exposes trips computed by the trips module (TripsReportProvider
// column set: start/end time, odometer, address, distance, speeds, duration, fuel, driver).
// Ported from Traccar v6.17.0 (Apache-2.0) src/main/java/org/traccar/reports/TripsReportProvider.java@45ae7321
func (g *generator) tripsReport(rep *Report) error {
	if err := requireReader(g.s.d.Trips != nil, "trips"); err != nil {
		return err
	}
	rep.Table.Columns = []Column{{"device", ColText}, {"startTime", ColTime}, {"startOdometer", ColDistance},
		{"startAddress", ColText}, {"endTime", ColTime}, {"endOdometer", ColDistance}, {"endAddress", ColText},
		{"distance", ColDistance}, {"averageSpeed", ColSpeed}, {"maxSpeed", ColSpeed}, {"duration", ColDuration},
		{"spentFuel", ColVolume}, {"driver", ColText}}
	items := []TripItem{}
	for i, d := range g.devices {
		trips, err := g.s.d.Trips.Trips(g.ctx, g.tenant(), d.ID, g.f.From, g.f.To)
		if err != nil {
			return fmt.Errorf("reports: read trips: %w", err)
		}
		for _, t := range trips {
			if err := g.row(&rep.Table, d.Name, t.StartTime, t.StartOdometer, t.StartAddress, t.EndTime, t.EndOdometer,
				t.EndAddress, t.Distance, t.AverageSpeed, t.MaxSpeed, t.Duration, t.SpentFuel, driverLabel(t)); err != nil {
				return err
			}
			items = append(items, TripItem{Trip: t, DeviceName: d.Name})
		}
		g.step(i)
	}
	rep.Items = items
	return nil
}

func driverLabel(t contracts.Trip) string {
	if t.DriverName != "" {
		return t.DriverName
	}
	return t.DriverUniqueID
}

// stopsReport exposes stops computed by the trips module.
// Ported from Traccar v6.17.0 (Apache-2.0) src/main/java/org/traccar/reports/StopsReportProvider.java@45ae7321
func (g *generator) stopsReport(rep *Report) error {
	if err := requireReader(g.s.d.Trips != nil, "trips"); err != nil {
		return err
	}
	rep.Table.Columns = []Column{{"device", ColText}, {"startTime", ColTime}, {"endTime", ColTime},
		{"startOdometer", ColDistance}, {"latitude", ColCoord}, {"longitude", ColCoord}, {"address", ColText},
		{"duration", ColDuration}, {"engineHours", ColDuration}, {"idle", ColBool}, {"spentFuel", ColVolume}}
	items := []StopItem{}
	for i, d := range g.devices {
		stops, err := g.s.d.Trips.Stops(g.ctx, g.tenant(), d.ID, g.f.From, g.f.To)
		if err != nil {
			return fmt.Errorf("reports: read stops: %w", err)
		}
		for _, s := range stops {
			if err := g.row(&rep.Table, d.Name, s.StartTime, s.EndTime, s.StartOdometer, s.Latitude, s.Longitude,
				s.Address, s.Duration, s.EngineHours, s.Idle, s.SpentFuel); err != nil {
				return err
			}
			items = append(items, StopItem{Stop: s, DeviceName: d.Name})
		}
		g.step(i)
	}
	rep.Items = items
	return nil
}

// ---------------------------------------------------------------- summary

// SummaryItem is one summary row (per device, or per device and local day).
type SummaryItem struct {
	DeviceID      uuid.UUID `json:"deviceId"`
	DeviceName    string    `json:"deviceName"`
	StartTime     time.Time `json:"startTime"`
	EndTime       time.Time `json:"endTime"`
	Distance      float64   `json:"distance"`     // metres
	AverageSpeed  float64   `json:"averageSpeed"` // m/s
	MaxSpeed      float64   `json:"maxSpeed"`     // m/s
	EngineHours   int64     `json:"engineHours"`  // seconds
	StartHours    int64     `json:"startHours"`   // seconds (hours attribute)
	EndHours      int64     `json:"endHours"`     // seconds
	SpentFuel     float64   `json:"spentFuel"`    // litres
	StartOdometer float64   `json:"startOdometer"`
	EndOdometer   float64   `json:"endOdometer"`
}

func attrFloat(pos contracts.Position, key string) (float64, bool) {
	v, ok := pos.Attributes[key]
	if !ok {
		return 0, false
	}
	return toFloat(v)
}

// hoursSeconds reads the upstream `hours` accumulator (milliseconds).
func hoursSeconds(pos contracts.Position) (int64, bool) {
	f, ok := attrFloat(pos, "hours")
	if !ok {
		return 0, false
	}
	return int64(f / 1000), true
}

// summaryWindow ports SummaryReportProvider.calculateDeviceResult.
// Distance prefers the device odometer attribute when both edges carry a
// non-zero value (upstream `ignoreOdometer=false`), otherwise totalDistance.
// Spent fuel: fuelUsed accumulator difference when present, else drop of the
// fuel level attribute (ReportUtils.calculateFuel without refuel events).
// Average speed: distance / engine hours when the hours accumulator is
// reported, else 0 — exactly upstream (no mean-speed fallback).
func (g *generator) summaryWindow(d contracts.DeviceInfo, from, to time.Time) (*SummaryItem, error) {
	var first, last *contracts.Position
	var maxSpeed float64
	var firstHours, lastHours int64
	hoursSeen := false
	err := g.eachPosition(d.ID, from, to, func(pos contracts.Position) error {
		p := pos
		if first == nil {
			first = &p
		}
		last = &p
		// Engine hours come from the first and last positions that carry the
		// accumulator: devices often omit it on some messages, so the window
		// edges alone would yield 0 (TrackCore deviation from upstream, which
		// reads only the edge positions).
		if h, ok := hoursSeconds(pos); ok {
			if !hoursSeen {
				firstHours, hoursSeen = h, true
			}
			lastHours = h
		}
		if pos.Speed > maxSpeed {
			maxSpeed = pos.Speed
		}
		return nil
	})
	if err != nil || first == nil {
		return nil, err
	}
	it := &SummaryItem{DeviceID: d.ID, DeviceName: d.Name, StartTime: first.FixTime, EndTime: last.FixTime, MaxSpeed: maxSpeed}
	so, ok1 := attrFloat(*first, "odometer")
	eo, ok2 := attrFloat(*last, "odometer")
	if ok1 && ok2 && so != 0 && eo != 0 {
		it.StartOdometer, it.EndOdometer = so, eo
	} else {
		it.StartOdometer, it.EndOdometer = first.TotalDistance, last.TotalDistance
	}
	it.Distance = math.Max(0, it.EndOdometer-it.StartOdometer)
	if fu1, ok := attrFloat(*first, "fuelUsed"); ok {
		if fu2, ok := attrFloat(*last, "fuelUsed"); ok {
			it.SpentFuel = math.Max(0, fu2-fu1)
		}
	} else if f1, ok := attrFloat(*first, "fuel"); ok {
		if f2, ok := attrFloat(*last, "fuel"); ok {
			it.SpentFuel = math.Max(0, f1-f2)
		}
	}
	if hoursSeen {
		it.StartHours, it.EndHours = firstHours, lastHours
		it.EngineHours = max(0, lastHours-firstHours)
	}
	if it.EngineHours == 0 && g.s.d.Trips != nil {
		// No usable accumulator: use the engine hours computed by the trips
		// module (trips + stops in the window), the same figure as
		// GET /trips/summary.
		eh, err := g.tripEngineHours(d.ID, from, to)
		if err != nil {
			return nil, err
		}
		it.EngineHours = eh
	}
	// Upstream: averageSpeed = distance / engine hours, only when the
	// `hours` accumulator is reported; otherwise 0 (no fallback).
	if it.EngineHours > 0 && hoursSeen {
		it.AverageSpeed = it.Distance / float64(it.EngineHours)
	}
	return it, nil
}

// tripEngineHours sums engine hours of trips and stops in [from,to).
func (g *generator) tripEngineHours(dev uuid.UUID, from, to time.Time) (int64, error) {
	trips, err := g.s.d.Trips.Trips(g.ctx, g.tenant(), dev, from, to)
	if err != nil {
		return 0, fmt.Errorf("reports: read trips: %w", err)
	}
	stops, err := g.s.d.Trips.Stops(g.ctx, g.tenant(), dev, from, to)
	if err != nil {
		return 0, fmt.Errorf("reports: read stops: %w", err)
	}
	var sum int64
	for _, t := range trips {
		sum += t.EngineHours
	}
	for _, st := range stops {
		sum += st.EngineHours
	}
	return sum, nil
}

// summaryReport ports SummaryReportProvider including the daily split at
// local midnight in the report timezone.
// Ported from Traccar v6.17.0 (Apache-2.0) src/main/java/org/traccar/reports/SummaryReportProvider.java@45ae7321
func (g *generator) summaryReport(rep *Report) error {
	if err := requireReader(g.s.d.Positions != nil, "positions"); err != nil {
		return err
	}
	rep.Table.Columns = []Column{{"device", ColText}, {"startTime", ColTime}, {"endTime", ColTime}, {"distance", ColDistance},
		{"startOdometer", ColDistance}, {"endOdometer", ColDistance}, {"averageSpeed", ColSpeed}, {"maxSpeed", ColSpeed},
		{"engineHours", ColDuration}, {"spentFuel", ColVolume}}
	items := []SummaryItem{}
	for i, d := range g.devices {
		for _, w := range DayWindows(g.f.From, g.f.To, g.loc, g.f.Daily) {
			it, err := g.summaryWindow(d, w[0], w[1])
			if err != nil {
				return err
			}
			if it == nil {
				continue
			}
			if err := g.row(&rep.Table, d.Name, it.StartTime, it.EndTime, it.Distance, it.StartOdometer, it.EndOdometer,
				it.AverageSpeed, it.MaxSpeed, it.EngineHours, it.SpentFuel); err != nil {
				return err
			}
			items = append(items, *it)
		}
		g.step(i)
	}
	rep.Items = items
	return nil
}

// DayWindows splits [from,to) at local midnights of loc when daily is set
// (upstream SummaryReportProvider.calculateDeviceResults semantics).
func DayWindows(from, to time.Time, loc *time.Location, daily bool) [][2]time.Time {
	if !daily {
		return [][2]time.Time{{from, to}}
	}
	var out [][2]time.Time
	cur := from.In(loc)
	end := to.In(loc)
	day := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc) }
	for day(cur).Before(day(end)) {
		next := day(cur).AddDate(0, 0, 1)
		out = append(out, [2]time.Time{cur.UTC(), next.UTC()})
		cur = next
	}
	if cur.Before(end) {
		out = append(out, [2]time.Time{cur.UTC(), end.UTC()})
	}
	return out
}

// ---------------------------------------------------------------- geofences

// GeofenceItem is one geofence visit (enter/exit pair). The fields mirror
// upstream GeofenceReportItem (BaseReportItem + geofenceId; the numeric
// BaseReportItem fields are always 0 upstream and are kept for shape
// parity); geofenceName and duration are TrackCore additions.
type GeofenceItem struct {
	DeviceID      uuid.UUID `json:"deviceId"`
	DeviceName    string    `json:"deviceName"`
	GeofenceID    uuid.UUID `json:"geofenceId"`
	GeofenceName  string    `json:"geofenceName"`
	StartTime     time.Time `json:"startTime"`
	EndTime       time.Time `json:"endTime"`
	Duration      int64     `json:"duration"` // seconds (TrackCore)
	Distance      float64   `json:"distance"`
	AverageSpeed  float64   `json:"averageSpeed"`
	MaxSpeed      float64   `json:"maxSpeed"`
	SpentFuel     float64   `json:"spentFuel"`
	StartOdometer float64   `json:"startOdometer"`
	EndOdometer   float64   `json:"endOdometer"`
}

// geofencesReport ports GeofenceReportProvider.getObjects exactly:
//   - only geofences listed in the geofenceId filter are reported; without
//     any geofenceId the result is empty (upstream geofenceIds.contains on an
//     empty collection);
//   - per device (in device order), geofenceEnter/geofenceExit events of the
//     period ordered by event time; an enter opens (or replaces) the visit
//     of that geofence, an exit closes it — the open enter is removed even
//     when the exit is earlier than the enter, and only exit >= enter yields
//     a row; exits without enter and visits still open at the end of the
//     period produce no row;
//   - startTime = enter event time, endTime = exit event time;
//   - rows of all devices are finally sorted by startTime (stable, so ties
//     keep device order).
//
// Ported from Traccar v6.17.0 (Apache-2.0) src/main/java/org/traccar/reports/GeofenceReportProvider.java@45ae7321
func (g *generator) geofencesReport(rep *Report) error {
	if err := requireReader(g.s.d.Events != nil, "events"); err != nil {
		return err
	}
	rep.Table.Columns = []Column{{"device", ColText}, {"geofence", ColText}, {"startTime", ColTime}, {"endTime", ColTime},
		{"duration", ColDuration}}
	items := []GeofenceItem{}
	if len(g.f.GeofenceIDs) == 0 {
		rep.Items = items
		return nil
	}
	byDevice := map[uuid.UUID][]contracts.Event{}
	var evs []contracts.Event
	err := g.events([]string{contracts.EventGeofenceEnter, contracts.EventGeofenceExit}, func(e contracts.Event) error {
		if e.GeofenceID == nil || !slices.Contains(g.f.GeofenceIDs, *e.GeofenceID) {
			return nil
		}
		byDevice[e.DeviceID] = append(byDevice[e.DeviceID], e)
		evs = append(evs, e)
		return nil
	})
	if err != nil {
		return err
	}
	for _, d := range g.devices {
		list := byDevice[d.ID]
		sort.SliceStable(list, func(i, j int) bool { return list[i].EventTime.Before(list[j].EventTime) })
		open := map[uuid.UUID]contracts.Event{}
		for _, e := range list {
			geo := *e.GeofenceID
			switch e.Type {
			case contracts.EventGeofenceEnter:
				open[geo] = e
			case contracts.EventGeofenceExit:
				enter, ok := open[geo]
				delete(open, geo)
				if ok && !e.EventTime.Before(enter.EventTime) {
					if err := g.out.take(1); err != nil {
						return err
					}
					items = append(items, GeofenceItem{DeviceID: d.ID, DeviceName: d.Name, GeofenceID: geo,
						StartTime: enter.EventTime, EndTime: e.EventTime, Duration: int64(e.EventTime.Sub(enter.EventTime).Seconds())})
				}
			}
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].StartTime.Before(items[j].StartTime) })
	geoNames := g.geofenceNames(evs)
	for i := range items {
		items[i].GeofenceName = geoNames[items[i].GeofenceID]
		it := items[i]
		rep.Table.add(it.DeviceName, it.GeofenceName, it.StartTime, it.EndTime, it.Duration)
	}
	rep.Items = items
	return nil
}

// ---------------------------------------------------------------- chart

// ChartPoint is one telemetry sample.
type ChartPoint struct {
	T time.Time `json:"t"`
	V float64   `json:"v"`
}

// ChartSeries is a telemetry series for one device and key.
type ChartSeries struct {
	DeviceID   uuid.UUID    `json:"deviceId"`
	DeviceName string       `json:"deviceName"`
	Key        string       `json:"key"`
	Points     []ChartPoint `json:"points"`
}

// chartValue extracts a numeric value for key from a position. Core
// fields are addressable by name; anything else is a position attribute.
func chartValue(pos contracts.Position, key string) (float64, bool) {
	switch key {
	case "speed":
		return pos.Speed, true
	case "altitude":
		return pos.Altitude, true
	case "course":
		return pos.Course, true
	case "accuracy":
		return pos.Accuracy, true
	case "latitude":
		return pos.Latitude, true
	case "longitude":
		return pos.Longitude, true
	case "distance":
		return pos.Distance, true
	case "totalDistance":
		return pos.TotalDistance, true
	}
	return attrFloat(pos, key)
}

func chartColType(key string) ColType {
	switch key {
	case "speed":
		return ColSpeed
	case "distance", "totalDistance", "odometer":
		return ColDistance
	case "latitude", "longitude":
		return ColCoord
	}
	return ColNumber
}

// chartReport builds telemetry series of the selected keys (upstream web
// "chart" report computed server side).
func (g *generator) chartReport(rep *Report) error {
	if err := requireReader(g.s.d.Positions != nil, "positions"); err != nil {
		return err
	}
	rep.Table.Columns = []Column{{"device", ColText}, {"fixTime", ColTime}}
	for _, k := range g.f.Keys {
		rep.Table.Columns = append(rep.Table.Columns, Column{k, chartColType(k)})
	}
	series := []ChartSeries{}
	for i, d := range g.devices {
		per := make([]ChartSeries, len(g.f.Keys))
		for j, k := range g.f.Keys {
			per[j] = ChartSeries{DeviceID: d.ID, DeviceName: d.Name, Key: k, Points: []ChartPoint{}}
		}
		err := g.eachPosition(d.ID, g.f.From, g.f.To, func(pos contracts.Position) error {
			row := []any{d.Name, pos.FixTime}
			has := false
			for j, k := range g.f.Keys {
				if v, ok := chartValue(pos, k); ok {
					per[j].Points = append(per[j].Points, ChartPoint{T: pos.FixTime, V: v})
					row = append(row, v)
					has = true
				} else {
					row = append(row, nil)
				}
			}
			if !has {
				return nil
			}
			return g.row(&rep.Table, row...)
		})
		if err != nil {
			return err
		}
		series = append(series, per...)
		g.step(i)
	}
	rep.Items = series
	return nil
}

// ---------------------------------------------------------------- statistics

// StatisticsItem aggregates activity per device over the range.
type StatisticsItem struct {
	DeviceID     uuid.UUID      `json:"deviceId"`
	DeviceName   string         `json:"deviceName"`
	Positions    int            `json:"positions"`
	Distance     float64        `json:"distance"`     // metres (sum of segment distances)
	MaxSpeed     float64        `json:"maxSpeed"`     // m/s
	AverageSpeed float64        `json:"averageSpeed"` // m/s, mean of moving positions
	FirstFix     *time.Time     `json:"firstFix,omitempty"`
	LastFix      *time.Time     `json:"lastFix,omitempty"`
	Trips        int            `json:"trips"`
	DrivingTime  int64          `json:"drivingTime"` // seconds
	Stops        int            `json:"stops"`
	StopTime     int64          `json:"stopTime"` // seconds
	Events       int            `json:"events"`
	EventsByType map[string]int `json:"eventsByType"`
}

// statisticsReport aggregates positions, trips, stops and events per device.
// Trip/stop/event figures are zero when the corresponding module is absent.
func (g *generator) statisticsReport(rep *Report) error {
	if err := requireReader(g.s.d.Positions != nil, "positions"); err != nil {
		return err
	}
	byDev := map[uuid.UUID]*StatisticsItem{}
	items := make([]*StatisticsItem, 0, len(g.devices))
	for i, d := range g.devices {
		it := &StatisticsItem{DeviceID: d.ID, DeviceName: d.Name, EventsByType: map[string]int{}}
		byDev[d.ID] = it
		items = append(items, it)
		var speedSum float64
		var moving int
		err := g.eachPosition(d.ID, g.f.From, g.f.To, func(pos contracts.Position) error {
			it.Positions++
			it.Distance += pos.Distance
			if pos.Speed > it.MaxSpeed {
				it.MaxSpeed = pos.Speed
			}
			if pos.Speed > g.s.motionThreshold() {
				speedSum += pos.Speed
				moving++
			}
			t := pos.FixTime
			if it.FirstFix == nil {
				it.FirstFix = &t
			}
			it.LastFix = &t
			return nil
		})
		if err != nil {
			return err
		}
		if moving > 0 {
			it.AverageSpeed = speedSum / float64(moving)
		}
		if g.s.d.Trips != nil {
			trips, err := g.s.d.Trips.Trips(g.ctx, g.tenant(), d.ID, g.f.From, g.f.To)
			if err != nil {
				return fmt.Errorf("reports: read trips: %w", err)
			}
			for _, t := range trips {
				it.Trips++
				it.DrivingTime += t.Duration
			}
			stops, err := g.s.d.Trips.Stops(g.ctx, g.tenant(), d.ID, g.f.From, g.f.To)
			if err != nil {
				return fmt.Errorf("reports: read stops: %w", err)
			}
			for _, s := range stops {
				it.Stops++
				it.StopTime += s.Duration
			}
		}
		g.step(i)
	}
	if g.s.d.Events != nil {
		err := g.events(nil, func(e contracts.Event) error {
			if it, ok := byDev[e.DeviceID]; ok {
				it.Events++
				it.EventsByType[e.Type]++
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	rep.Table.Columns = []Column{{"device", ColText}, {"positions", ColInt}, {"distance", ColDistance},
		{"maxSpeed", ColSpeed}, {"averageSpeed", ColSpeed}, {"firstFix", ColTime}, {"lastFix", ColTime},
		{"trips", ColInt}, {"drivingTime", ColDuration}, {"stops", ColInt}, {"stopTime", ColDuration}, {"events", ColInt}}
	out := make([]StatisticsItem, 0, len(items))
	for _, it := range items {
		if err := g.row(&rep.Table, it.DeviceName, it.Positions, it.Distance, it.MaxSpeed, it.AverageSpeed, it.FirstFix,
			it.LastFix, it.Trips, it.DrivingTime, it.Stops, it.StopTime, it.Events); err != nil {
			return err
		}
		out = append(out, *it)
	}
	rep.Items = out
	return nil
}

// ---------------------------------------------------------------- drivers

// DriverItem aggregates trips per driver.
type DriverItem struct {
	DriverID       *uuid.UUID `json:"driverId,omitempty"`
	DriverUniqueID string     `json:"driverUniqueId"`
	DriverName     string     `json:"driverName"`
	Trips          int        `json:"trips"`
	Distance       float64    `json:"distance"`     // metres
	Duration       int64      `json:"duration"`     // seconds
	AverageSpeed   float64    `json:"averageSpeed"` // m/s (distance / duration)
	MaxSpeed       float64    `json:"maxSpeed"`     // m/s
	SpentFuel      float64    `json:"spentFuel"`    // litres
	Devices        []string   `json:"devices"`
}

// driversReport aggregates trips by the driver identified on each trip
// (driverUniqueId). Trips without a driver are not reported. A driverId
// filter restricts the report to the given (visible) drivers.
func (g *generator) driversReport(rep *Report) error {
	if err := requireReader(g.s.d.Trips != nil, "trips"); err != nil {
		return err
	}
	var allowed map[string]uuid.UUID
	if len(g.f.DriverIDs) > 0 {
		if err := requireReader(g.s.d.Drivers != nil, "drivers"); err != nil {
			return err
		}
		ds, err := g.s.d.Drivers.GetMany(g.ctx, g.tenant(), g.f.DriverIDs)
		if err != nil {
			return fmt.Errorf("reports: read drivers: %w", err)
		}
		allowed = map[string]uuid.UUID{}
		for _, d := range ds {
			allowed[d.UniqueID] = d.ID
		}
	}
	agg := map[string]*DriverItem{}
	var order []string
	for i, d := range g.devices {
		trips, err := g.s.d.Trips.Trips(g.ctx, g.tenant(), d.ID, g.f.From, g.f.To)
		if err != nil {
			return fmt.Errorf("reports: read trips: %w", err)
		}
		for _, t := range trips {
			if t.DriverUniqueID == "" {
				continue
			}
			if allowed != nil {
				if _, ok := allowed[t.DriverUniqueID]; !ok {
					continue
				}
			}
			it, ok := agg[t.DriverUniqueID]
			if !ok {
				it = &DriverItem{DriverUniqueID: t.DriverUniqueID, DriverName: t.DriverName, Devices: []string{}}
				agg[t.DriverUniqueID] = it
				order = append(order, t.DriverUniqueID)
			}
			it.Trips++
			it.Distance += t.Distance
			it.Duration += t.Duration
			it.SpentFuel += t.SpentFuel
			if t.MaxSpeed > it.MaxSpeed {
				it.MaxSpeed = t.MaxSpeed
			}
			if !slices.Contains(it.Devices, d.Name) {
				it.Devices = append(it.Devices, d.Name)
			}
		}
		g.step(i)
	}
	sort.Strings(order)
	rep.Table.Columns = []Column{{"driver", ColText}, {"driverUniqueId", ColText}, {"trips", ColInt}, {"distance", ColDistance},
		{"duration", ColDuration}, {"averageSpeed", ColSpeed}, {"maxSpeed", ColSpeed}, {"spentFuel", ColVolume}, {"devices", ColText}}
	items := make([]DriverItem, 0, len(order))
	for _, u := range order {
		it := agg[u]
		if id, ok := allowed[u]; ok {
			it.DriverID = &id
		}
		if g.s.d.Drivers != nil {
			if info, err := g.s.d.Drivers.ByUniqueID(g.ctx, g.tenant(), u); err == nil && info != nil {
				id := info.ID
				it.DriverID = &id
				if info.Name != "" {
					it.DriverName = info.Name
				}
			}
		}
		if it.Duration > 0 {
			it.AverageSpeed = it.Distance / float64(it.Duration)
		}
		if err := g.row(&rep.Table, it.DriverName, it.DriverUniqueID, it.Trips, it.Distance, it.Duration, it.AverageSpeed,
			it.MaxSpeed, it.SpentFuel, strings.Join(it.Devices, ", ")); err != nil {
			return err
		}
		items = append(items, *it)
	}
	rep.Items = items
	return nil
}

// ---------------------------------------------------------------- maintenance

// MaintenanceItem reports the service state of one maintenance item for a
// device at the end of the report range.
type MaintenanceItem struct {
	DeviceID      uuid.UUID `json:"deviceId"`
	DeviceName    string    `json:"deviceName"`
	MaintenanceID uuid.UUID `json:"maintenanceId"`
	Name          string    `json:"name"`
	Type          string    `json:"type"`
	Start         float64   `json:"start"`
	Period        float64   `json:"period"`
	Current       *float64  `json:"current,omitempty"`
	NextDue       *float64  `json:"nextDue,omitempty"`
	Remaining     *float64  `json:"remaining,omitempty"`
	DueSoon       bool      `json:"dueSoon"`
	Events        int       `json:"events"` // maintenance events in range
}

// maintenanceValue reads the maintenance metric from a position: the
// totalDistance field or the position attribute named by the type
// (upstream MaintenanceEventHandler semantics: start + k*period thresholds).
func maintenanceValue(pos contracts.Position, typ string) (float64, bool) {
	if typ == "totalDistance" {
		return pos.TotalDistance, true
	}
	return attrFloat(pos, typ)
}

// NextDue computes the next threshold start + k*period above current.
func NextDue(start, period, current float64) float64 {
	if period <= 0 || current < start {
		return start
	}
	k := math.Floor((current-start)/period) + 1
	return start + k*period
}

func (g *generator) maintenanceReport(rep *Report) error {
	if err := requireReader(g.s.d.Maintenance != nil, "maintenance"); err != nil {
		return err
	}
	if err := requireReader(g.s.d.Positions != nil, "positions"); err != nil {
		return err
	}
	counts := map[[2]uuid.UUID]int{}
	if g.s.d.Events != nil {
		err := g.events([]string{contracts.EventMaintenance}, func(e contracts.Event) error {
			if e.MaintenanceID != nil {
				counts[[2]uuid.UUID{e.DeviceID, *e.MaintenanceID}]++
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	rep.Table.Columns = []Column{{"device", ColText}, {"maintenance", ColText}, {"type", ColText}, {"start", ColNumber},
		{"period", ColNumber}, {"current", ColNumber}, {"nextDue", ColNumber}, {"remaining", ColNumber},
		{"dueSoon", ColBool}, {"events", ColInt}}
	items := []MaintenanceItem{}
	for i, d := range g.devices {
		ms, err := g.s.d.Maintenance.ForDevice(g.ctx, g.tenant(), d.ID)
		if err != nil {
			return fmt.Errorf("reports: read maintenance: %w", err)
		}
		if len(ms) == 0 {
			g.step(i)
			continue
		}
		last, err := g.s.d.Positions.Previous(g.ctx, g.tenant(), d.ID, g.f.To)
		if err != nil {
			return fmt.Errorf("reports: read last position: %w", err)
		}
		for _, m := range ms {
			it := MaintenanceItem{DeviceID: d.ID, DeviceName: d.Name, MaintenanceID: m.ID, Name: m.Name, Type: m.Type,
				Start: m.Start, Period: m.Period, Events: counts[[2]uuid.UUID{d.ID, m.ID}]}
			if last != nil {
				if cur, ok := maintenanceValue(*last, m.Type); ok {
					next := NextDue(m.Start, m.Period, cur)
					rem := next - cur
					it.Current, it.NextDue, it.Remaining = &cur, &next, &rem
					it.DueSoon = m.Period > 0 && rem <= m.Period*0.1
				}
			}
			if err := g.row(&rep.Table, d.Name, it.Name, it.Type, it.Start, it.Period, it.Current, it.NextDue, it.Remaining,
				it.DueSoon, it.Events); err != nil {
				return err
			}
			items = append(items, it)
		}
		g.step(i)
	}
	rep.Items = items
	return nil
}

// ---------------------------------------------------------------- combined

// CombinedItem is one device section of the combined report.
type CombinedItem struct {
	DeviceID   uuid.UUID            `json:"deviceId"`
	DeviceName string               `json:"deviceName"`
	Route      [][2]float64         `json:"route"` // [lon, lat]
	Events     []contracts.Event    `json:"events"`
	Positions  []contracts.Position `json:"positions"`
}

// combinedReport ports CombinedReportProvider: route polyline, events with a
// position (except deviceMoving) and the positions those events reference.
// Ported from Traccar v6.17.0 (Apache-2.0) src/main/java/org/traccar/reports/CombinedReportProvider.java@45ae7321
func (g *generator) combinedReport(rep *Report) error {
	if err := requireReader(g.s.d.Positions != nil, "positions"); err != nil {
		return err
	}
	if err := requireReader(g.s.d.Events != nil, "events"); err != nil {
		return err
	}
	byDev := map[uuid.UUID][]contracts.Event{}
	err := g.events(nil, func(e contracts.Event) error {
		if e.PositionID == nil || e.Type == contracts.EventDeviceMoving {
			return nil
		}
		byDev[e.DeviceID] = append(byDev[e.DeviceID], e)
		return nil
	})
	if err != nil {
		return err
	}
	rep.Table.Columns = []Column{{"device", ColText}, {"eventTime", ColTime}, {"type", ColText}, {"alarm", ColText},
		{"latitude", ColCoord}, {"longitude", ColCoord}, {"speed", ColSpeed}, {"address", ColText}}
	items := []CombinedItem{}
	for i, d := range g.devices {
		evs := byDev[d.ID]
		sort.SliceStable(evs, func(a, b int) bool { return evs[a].EventTime.Before(evs[b].EventTime) })
		want := map[int64]bool{}
		for _, e := range evs {
			want[*e.PositionID] = true
		}
		it := CombinedItem{DeviceID: d.ID, DeviceName: d.Name, Route: [][2]float64{}, Events: evs, Positions: []contracts.Position{}}
		if it.Events == nil {
			it.Events = []contracts.Event{}
		}
		matched := map[int64]contracts.Position{}
		err := g.eachPosition(d.ID, g.f.From, g.f.To, func(pos contracts.Position) error {
			if err := g.out.take(1); err != nil {
				return err
			}
			it.Route = append(it.Route, [2]float64{pos.Longitude, pos.Latitude})
			if want[pos.ID] {
				it.Positions = append(it.Positions, pos)
				matched[pos.ID] = pos
			}
			return nil
		})
		if err != nil {
			return err
		}
		for _, e := range evs {
			pos, ok := matched[*e.PositionID]
			if ok {
				rep.Table.add(d.Name, e.EventTime, e.Type, alarmOf(e), pos.Latitude, pos.Longitude, pos.Speed, pos.Address)
			} else {
				rep.Table.add(d.Name, e.EventTime, e.Type, alarmOf(e), nil, nil, nil, nil)
			}
		}
		items = append(items, it)
		g.step(i)
	}
	rep.Items = items
	return nil
}
