package reports

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
)

var t0 = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

func rng(ids ...uuid.UUID) FiltersInput {
	return FiltersInput{DeviceIDs: ids, From: t0.Format(time.RFC3339), To: t0.Add(24 * time.Hour).Format(time.RFC3339)}
}

func mustRun(t *testing.T, e *env, ctx context.Context, kind Kind, in FiltersInput) *Report {
	t.Helper()
	rep, _, err := e.s.Run(ctx, kind, in)
	if err != nil {
		t.Fatalf("%s: %v", kind, err)
	}
	return rep
}

// TC-21-001 / TC-21-002
func TestRouteAndPositionsReports(t *testing.T) {
	e := newEnv(nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	b := e.devs.add(e.ta, "Bravo", nil)
	for i := 0; i < 3; i++ {
		e.pos.add(a, t0.Add(time.Duration(i)*time.Minute), -6.3, 106.7, 10, map[string]any{"ignition": true})
		e.pos.add(b, t0.Add(time.Duration(i)*time.Minute), -6.31, 106.71, 0, nil)
	}
	e.pos.add(a, t0.Add(-time.Minute), 0, 0, 0, nil) // outside range
	ctx := asP(admin(e.ta))
	rep := mustRun(t, e, ctx, KindRoute, rng(b.ID, a.ID))
	items := rep.Items.([]PositionItem)
	if len(items) != 6 || items[0].DeviceName != "Alpha" || items[3].DeviceName != "Bravo" {
		t.Fatalf("route items: %+v", items)
	}
	if len(rep.Table.Columns) != 10 || rep.Rows() != 6 {
		t.Fatalf("route table: %d cols %d rows", len(rep.Table.Columns), rep.Rows())
	}
	rep = mustRun(t, e, ctx, KindPositions, rng(a.ID))
	if rep.Rows() != 3 || rep.Table.Columns[len(rep.Table.Columns)-1].Key != "attributes" {
		t.Fatalf("positions table: %+v", rep.Table.Columns)
	}
}

// TC-21-001
func TestCombinedReport(t *testing.T) {
	e := newEnv(nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	p1 := e.pos.add(a, t0.Add(time.Minute), -6.3, 106.7, 5, nil)
	e.pos.add(a, t0.Add(2*time.Minute), -6.31, 106.71, 5, nil)
	e.evs.add(a, contracts.EventIgnitionOn, t0.Add(time.Minute), func(ev *contracts.Event) { ev.PositionID = &p1.ID })
	e.evs.add(a, contracts.EventDeviceMoving, t0.Add(time.Minute), func(ev *contracts.Event) { ev.PositionID = &p1.ID })
	e.evs.add(a, contracts.EventDeviceOnline, t0.Add(time.Minute), nil) // no position: excluded
	rep := mustRun(t, e, asP(admin(e.ta)), KindCombined, rng(a.ID))
	items := rep.Items.([]CombinedItem)
	if len(items) != 1 || len(items[0].Route) != 2 || len(items[0].Events) != 1 || len(items[0].Positions) != 1 {
		t.Fatalf("combined: %+v", items)
	}
	if items[0].Route[0] != [2]float64{106.7, -6.3} || items[0].Events[0].Type != contracts.EventIgnitionOn {
		t.Fatalf("combined content: %+v", items[0])
	}
}

// TC-21-002
func TestEventsReportTypeAndAlarmFilter(t *testing.T) {
	e := newEnv(nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	gid := uuid.New()
	e.geo.names[gid] = "Depot"
	e.evs.add(a, contracts.EventAlarm, t0.Add(3*time.Minute), func(ev *contracts.Event) { ev.Attributes["alarm"] = "sos" })
	e.evs.add(a, contracts.EventAlarm, t0.Add(2*time.Minute), func(ev *contracts.Event) { ev.Attributes["alarm"] = "overspeed" })
	e.evs.add(a, contracts.EventGeofenceEnter, t0.Add(time.Minute), func(ev *contracts.Event) { ev.GeofenceID = &gid })
	ctx := asP(admin(e.ta))
	rep := mustRun(t, e, ctx, KindEvents, rng(a.ID))
	items := rep.Items.([]EventItem)
	if len(items) != 3 || items[0].GeofenceName != "Depot" || !items[0].EventTime.Before(items[1].EventTime) {
		t.Fatalf("events: %+v", items)
	}
	in := rng(a.ID)
	in.Types, in.Alarms = []string{contracts.EventAlarm}, []string{"sos"}
	rep = mustRun(t, e, ctx, KindEvents, in)
	if items := rep.Items.([]EventItem); len(items) != 1 || alarmOf(items[0].Event) != "sos" {
		t.Fatalf("alarm filter: %+v", items)
	}
	in.Types = []string{"allEvents"}
	in.Alarms = nil
	if rep := mustRun(t, e, ctx, KindEvents, in); rep.Rows() != 3 {
		t.Fatalf("allEvents: %d", rep.Rows())
	}
}

// TC-21-003
func TestTripsAndStopsReports(t *testing.T) {
	e := newEnv(nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	e.trips.trips = []contracts.Trip{{DeviceID: a.ID, StartTime: t0.Add(time.Hour), EndTime: t0.Add(2 * time.Hour), Distance: 12000,
		AverageSpeed: 10, MaxSpeed: 20, Duration: 3600, DriverName: "Budi"}}
	e.trips.stops = []contracts.Stop{{DeviceID: a.ID, StartTime: t0.Add(2 * time.Hour), EndTime: t0.Add(3 * time.Hour), Duration: 3600}}
	ctx := asP(admin(e.ta))
	if rep := mustRun(t, e, ctx, KindTrips, rng(a.ID)); len(rep.Items.([]TripItem)) != 1 || rep.Table.Rows[0][12] != "Budi" {
		t.Fatalf("trips: %+v", rep.Table.Rows)
	}
	if rep := mustRun(t, e, ctx, KindStops, rng(a.ID)); len(rep.Items.([]StopItem)) != 1 {
		t.Fatalf("stops: %+v", rep.Items)
	}
}

// TC-21-004 / TC-21-007: daily summary split at Asia/Jakarta midnight (17:00Z).
func TestSummaryDailyTimezone(t *testing.T) {
	e := newEnv(nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	add := func(t time.Time, total, speed float64, attrs map[string]any) {
		p := e.pos.add(a, t, -6.3, 106.7, speed, attrs)
		e.pos.mu.Lock()
		e.pos.pos[len(e.pos.pos)-1].TotalDistance = total
		e.pos.mu.Unlock()
		_ = p
	}
	// 16:00Z = 23:00 WIB day 1; 18:00Z = 01:00 WIB day 2
	add(t0.Add(15*time.Hour), 1000, 5, map[string]any{"hours": 3600000.0, "fuel": 50.0})
	add(t0.Add(16*time.Hour), 3000, 20, map[string]any{"hours": 7200000.0, "fuel": 48.0})
	add(t0.Add(18*time.Hour), 4000, 10, nil)
	add(t0.Add(19*time.Hour), 9000, 12, nil)
	in := FiltersInput{DeviceIDs: []uuid.UUID{a.ID}, From: "2026-11-01", To: "2026-11-02", Timezone: "Asia/Jakarta", Daily: true}
	rep := mustRun(t, e, asP(admin(e.ta)), KindSummary, in)
	items := rep.Items.([]SummaryItem)
	if len(items) != 2 {
		t.Fatalf("daily windows: %+v", items)
	}
	if items[0].Distance != 2000 || items[0].MaxSpeed != 20 || items[0].EngineHours != 3600 || items[0].SpentFuel != 2 {
		t.Fatalf("day 1: %+v", items[0])
	}
	if items[0].AverageSpeed != 2000.0/3600 {
		t.Fatalf("avg speed from engine hours: %v", items[0].AverageSpeed)
	}
	if items[1].Distance != 5000 || items[1].AverageSpeed != 0 { // upstream: no hours -> 0, no fallback
		t.Fatalf("day 2: %+v", items[1])
	}
	// non-daily: one row over the whole range, odometer attribute preferred
	e.pos.mu.Lock()
	e.pos.pos[0].Attributes["odometer"] = 100000.0
	e.pos.pos[3].Attributes = map[string]any{"odometer": 130000.0}
	e.pos.mu.Unlock()
	in.Daily = false
	items = mustRun(t, e, asP(admin(e.ta)), KindSummary, in).Items.([]SummaryItem)
	if len(items) != 1 || items[0].Distance != 30000 || items[0].StartOdometer != 100000 {
		t.Fatalf("whole range: %+v", items)
	}
}

func TestDayWindows(t *testing.T) {
	jkt, _ := time.LoadLocation("Asia/Jakarta")
	from := time.Date(2026, 11, 1, 10, 0, 0, 0, jkt)
	to := time.Date(2026, 11, 3, 6, 0, 0, 0, jkt)
	w := DayWindows(from, to, jkt, true)
	if len(w) != 3 || !w[0][1].Equal(time.Date(2026, 11, 2, 0, 0, 0, 0, jkt)) || !w[2][1].Equal(to) {
		t.Fatalf("windows: %v", w)
	}
	if len(DayWindows(from, to, jkt, false)) != 1 {
		t.Fatal("non-daily must be one window")
	}
}

// TC-21-004
func TestGeofenceReportPairs(t *testing.T) {
	e := newEnv(nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	g1, g2 := uuid.New(), uuid.New()
	e.geo.names[g1], e.geo.names[g2] = "Depot", "Port"
	ev := func(typ string, m int, g uuid.UUID) {
		e.evs.add(a, typ, t0.Add(time.Duration(m)*time.Minute), func(x *contracts.Event) { x.GeofenceID = &g })
	}
	ev(contracts.EventGeofenceExit, 1, g1) // exit without enter: ignored
	ev(contracts.EventGeofenceEnter, 10, g1)
	ev(contracts.EventGeofenceEnter, 12, g2)
	ev(contracts.EventGeofenceExit, 20, g1)
	ev(contracts.EventGeofenceExit, 30, g2)
	ev(contracts.EventGeofenceEnter, 40, g1) // still inside: no row
	ctx := asP(admin(e.ta))
	// upstream: no geofenceId filter -> empty result
	if items := mustRun(t, e, ctx, KindGeofences, rng(a.ID)).Items.([]GeofenceItem); len(items) != 0 {
		t.Fatalf("no geofence filter must be empty: %+v", items)
	}
	all := rng(a.ID)
	all.GeofenceIDs = []uuid.UUID{g1, g2}
	items := mustRun(t, e, ctx, KindGeofences, all).Items.([]GeofenceItem)
	if len(items) != 2 || items[0].GeofenceName != "Depot" || items[0].Duration != 600 || items[1].GeofenceName != "Port" {
		t.Fatalf("geofence visits: %+v", items)
	}
	in := rng(a.ID)
	in.GeofenceIDs = []uuid.UUID{g2}
	if items := mustRun(t, e, ctx, KindGeofences, in).Items.([]GeofenceItem); len(items) != 1 || items[0].GeofenceID != g2 {
		t.Fatalf("geofence filter: %+v", items)
	}
	// a user who cannot see the geofence gets 404
	op := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator}
	e.acc.link(op.UserID, auth.ObjDevice, a.ID)
	if _, _, err := e.s.Run(asP(op), KindGeofences, in); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("invisible geofence: %v", err)
	}
}

// TC-21-005
func TestChartAndStatisticsReports(t *testing.T) {
	e := newEnv(nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	e.pos.add(a, t0.Add(time.Minute), -6.3, 106.7, 10, map[string]any{"fuel": 40.0, "temp1": "21.5"})
	e.pos.add(a, t0.Add(2*time.Minute), -6.3, 106.7, 0, map[string]any{"fuel": 39.0})
	e.pos.add(a, t0.Add(3*time.Minute), -6.3, 106.7, 0, map[string]any{"other": 1})
	e.evs.add(a, contracts.EventAlarm, t0.Add(time.Minute), nil)
	e.trips.trips = []contracts.Trip{{DeviceID: a.ID, StartTime: t0.Add(time.Minute), Duration: 120}}
	ctx := asP(admin(e.ta))
	in := rng(a.ID)
	in.Keys = []string{"speed", "fuel", "temp1"}
	rep := mustRun(t, e, ctx, KindChart, in)
	series := rep.Items.([]ChartSeries)
	if len(series) != 3 || len(series[0].Points) != 3 || len(series[1].Points) != 2 || len(series[2].Points) != 1 || series[2].Points[0].V != 21.5 {
		t.Fatalf("chart series: %+v", series)
	}
	if rep.Table.Columns[2].Type != ColSpeed || rep.Rows() != 3 {
		t.Fatalf("chart table: %+v rows %d", rep.Table.Columns, rep.Rows())
	}
	in.Keys = nil
	if _, _, err := e.s.Run(ctx, KindChart, in); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("chart without keys: %v", err)
	}
	in.Keys = []string{"bad key!"}
	if _, _, err := e.s.Run(ctx, KindChart, in); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("chart invalid key: %v", err)
	}
	st := mustRun(t, e, ctx, KindStatistics, rng(a.ID)).Items.([]StatisticsItem)
	if len(st) != 1 || st[0].Positions != 3 || st[0].MaxSpeed != 10 || st[0].Trips != 1 || st[0].DrivingTime != 120 ||
		st[0].Events != 1 || st[0].EventsByType[contracts.EventAlarm] != 1 {
		t.Fatalf("statistics: %+v", st)
	}
}

// TC-21-006
func TestDriversAndMaintenanceReports(t *testing.T) {
	e := newEnv(nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	b := e.devs.add(e.ta, "Bravo", nil)
	d1 := contracts.DriverInfo{ID: uuid.New(), Name: "Budi Santoso", UniqueID: "RFID-1"}
	d2 := contracts.DriverInfo{ID: uuid.New(), Name: "Sari", UniqueID: "RFID-2"}
	e.drv.drivers = []contracts.DriverInfo{d1, d2}
	e.trips.trips = []contracts.Trip{
		{DeviceID: a.ID, StartTime: t0.Add(time.Hour), Distance: 1000, Duration: 100, MaxSpeed: 15, DriverUniqueID: "RFID-1"},
		{DeviceID: b.ID, StartTime: t0.Add(2 * time.Hour), Distance: 3000, Duration: 300, MaxSpeed: 25, DriverUniqueID: "RFID-1"},
		{DeviceID: b.ID, StartTime: t0.Add(3 * time.Hour), Distance: 500, Duration: 50, DriverUniqueID: "RFID-2"},
		{DeviceID: b.ID, StartTime: t0.Add(4 * time.Hour), Distance: 500, Duration: 50}, // no driver
	}
	ctx := asP(admin(e.ta))
	items := mustRun(t, e, ctx, KindDrivers, rng(a.ID, b.ID)).Items.([]DriverItem)
	if len(items) != 2 || items[0].DriverName != "Budi Santoso" || items[0].Trips != 2 || items[0].Distance != 4000 ||
		items[0].MaxSpeed != 25 || items[0].AverageSpeed != 10 || len(items[0].Devices) != 2 || *items[0].DriverID != d1.ID {
		t.Fatalf("drivers: %+v", items)
	}
	in := rng(a.ID, b.ID)
	in.DriverIDs = []uuid.UUID{d2.ID}
	if items := mustRun(t, e, ctx, KindDrivers, in).Items.([]DriverItem); len(items) != 1 || items[0].DriverUniqueID != "RFID-2" {
		t.Fatalf("driver filter: %+v", items)
	}
	op := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator}
	e.acc.link(op.UserID, auth.ObjDevice, a.ID)
	e.acc.link(op.UserID, auth.ObjDevice, b.ID)
	if _, _, err := e.s.Run(asP(op), KindDrivers, in); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("invisible driver: %v", err)
	}

	mid := uuid.New()
	e.mnt.byDevice[a.ID] = []contracts.MaintenanceInfo{{ID: mid, Name: "Oil change", Type: "totalDistance", Start: 10000, Period: 5000}}
	p := e.pos.add(a, t0.Add(time.Hour), -6.3, 106.7, 0, nil)
	e.pos.mu.Lock()
	e.pos.pos[len(e.pos.pos)-1].TotalDistance = 19700
	e.pos.mu.Unlock()
	_ = p
	e.evs.add(a, contracts.EventMaintenance, t0.Add(time.Hour), func(x *contracts.Event) { x.MaintenanceID = &mid })
	ms := mustRun(t, e, ctx, KindMaintenance, rng(a.ID, b.ID)).Items.([]MaintenanceItem)
	if len(ms) != 1 || *ms[0].NextDue != 20000 || *ms[0].Remaining != 300 || !ms[0].DueSoon || ms[0].Events != 1 {
		t.Fatalf("maintenance: %+v", ms)
	}
	if NextDue(10000, 5000, 5000) != 10000 || NextDue(10000, 5000, 10000) != 15000 {
		t.Fatal("NextDue thresholds")
	}
}

// TC-21-007
func TestGroupFilterAndDates(t *testing.T) {
	e := newEnv(nil)
	root, child := uuid.New(), uuid.New()
	e.devs.parents[child] = root
	a := e.devs.add(e.ta, "InChild", &child)
	b := e.devs.add(e.ta, "InRoot", &root)
	e.devs.add(e.ta, "NoGroup", nil)
	other := e.devs.add(e.tb, "OtherTenant", &root) // same group id in another tenant must never leak
	for _, d := range []contracts.DeviceInfo{a, b, other} {
		e.pos.add(d, t0.Add(time.Hour), 1, 1, 1, nil)
	}
	ctx := asP(admin(e.ta))
	in := FiltersInput{GroupIDs: []uuid.UUID{root}, From: t0.Format(time.RFC3339), To: t0.Add(2 * time.Hour).Format(time.RFC3339)}
	items := mustRun(t, e, ctx, KindRoute, in).Items.([]PositionItem)
	if len(items) != 2 || items[0].DeviceName != "InChild" || items[1].DeviceName != "InRoot" {
		t.Fatalf("group filter: %+v", items)
	}
	// operator linked to child group only sees InChild through the root filter
	op := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator}
	e.acc.link(op.UserID, auth.ObjGroup, child)
	if items := mustRun(t, e, asP(op), KindRoute, in).Items.([]PositionItem); len(items) != 1 || items[0].DeviceName != "InChild" {
		t.Fatalf("operator group filter: %+v", items)
	}

	jkt, _ := time.LoadLocation("Asia/Jakarta")
	f, err := FiltersInput{DeviceIDs: []uuid.UUID{a.ID}, From: "2026-11-01", To: "2026-11-01", Timezone: "Asia/Jakarta"}.
		Resolve(KindRoute, resolveOpts{})
	if err != nil || !f.From.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, jkt)) || f.To.Sub(f.From) != 24*time.Hour {
		t.Fatalf("date-only range in tz: %v %v %v", f.From, f.To, err)
	}
	now := time.Date(2026, 11, 26, 20, 0, 0, 0, time.UTC) // 03:00 WIB on the 27th (a Friday)
	from, to, ok := PeriodRange("yesterday", now, jkt)
	if !ok || !from.Equal(time.Date(2026, 11, 26, 0, 0, 0, 0, jkt)) || !to.Equal(time.Date(2026, 11, 27, 0, 0, 0, 0, jkt)) {
		t.Fatalf("yesterday: %v %v", from, to)
	}
	from, _, _ = PeriodRange("thisWeek", now, jkt)
	if !from.Equal(time.Date(2026, 11, 23, 0, 0, 0, 0, jkt)) {
		t.Fatalf("thisWeek starts Monday: %v", from)
	}
	from, to, _ = PeriodRange("previousMonth", now, jkt)
	if !from.Equal(time.Date(2026, 10, 1, 0, 0, 0, 0, jkt)) || !to.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, jkt)) {
		t.Fatalf("previousMonth: %v %v", from, to)
	}
	// principal timezone is the default
	p := admin(e.ta)
	p.Timezone = "Asia/Jakarta"
	rep := mustRun(t, e, asP(p), KindRoute, FiltersInput{DeviceIDs: []uuid.UUID{a.ID}, Period: "today"})
	if rep.Timezone != "Asia/Jakarta" {
		t.Fatalf("principal timezone not applied: %s", rep.Timezone)
	}
}

// TC-21-007 invalid input
func TestReportValidation(t *testing.T) {
	e := newEnv(func(d *Deps) { d.Config.MaxRange.Duration = 48 * time.Hour })
	a := e.devs.add(e.ta, "Alpha", nil)
	ctx := asP(admin(e.ta))
	cases := map[string]FiltersInput{
		"no devices":   {From: "2026-11-01", To: "2026-11-02"},
		"bad timezone": {DeviceIDs: []uuid.UUID{a.ID}, From: "2026-11-01", To: "2026-11-02", Timezone: "Mars/Olympus"},
		"local tz":     {DeviceIDs: []uuid.UUID{a.ID}, From: "2026-11-01", To: "2026-11-02", Timezone: "Local"},
		"range":        {DeviceIDs: []uuid.UUID{a.ID}, From: "2026-11-01", To: "2026-11-10"},
		"reversed":     {DeviceIDs: []uuid.UUID{a.ID}, From: "2026-11-03T00:00:00Z", To: "2026-11-02T00:00:00Z"},
		"missing to":   {DeviceIDs: []uuid.UUID{a.ID}, From: "2026-11-01"},
		"bad time":     {DeviceIDs: []uuid.UUID{a.ID}, From: "yesterday-ish", To: "2026-11-02"},
		"bad period":   {DeviceIDs: []uuid.UUID{a.ID}, Period: "fortnight"},
		"period+from":  {DeviceIDs: []uuid.UUID{a.ID}, Period: "today", From: "2026-11-01"},
		"bad type":     {DeviceIDs: []uuid.UUID{a.ID}, From: "2026-11-01", To: "2026-11-02", Types: []string{"nope"}},
		"bad alarm":    {DeviceIDs: []uuid.UUID{a.ID}, From: "2026-11-01", To: "2026-11-02", Alarms: []string{"nope"}},
	}
	for name, in := range cases {
		if _, _, err := e.s.Run(ctx, KindEvents, in); !errors.Is(err, httpx.ErrValidation) {
			t.Errorf("%s: want validation error, got %v", name, err)
		}
	}
	if _, _, err := e.s.Run(ctx, Kind("bogus"), rng(a.ID)); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unknown kind: %v", err)
	}
}

// Authorization: unauthenticated, other user same tenant, cross tenant.
func TestReportAuthorization(t *testing.T) {
	e := newEnv(nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	bDev := e.devs.add(e.tb, "Beta", nil)
	e.pos.add(a, t0.Add(time.Hour), 1, 1, 1, nil)
	if _, _, err := e.s.Run(context.Background(), KindRoute, rng(a.ID)); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	op := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleViewer}
	if _, _, err := e.s.Run(asP(op), KindRoute, rng(a.ID)); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked user: want 404, got %v", err)
	}
	e.acc.link(op.UserID, auth.ObjDevice, a.ID)
	if rep := mustRun(t, e, asP(op), KindRoute, rng(a.ID)); rep.Rows() != 1 {
		t.Fatal("linked viewer must read reports")
	}
	if _, _, err := e.s.Run(asP(admin(e.tb)), KindRoute, rng(a.ID)); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant admin: want 404, got %v", err)
	}
	if _, _, err := e.s.Run(asP(admin(e.ta)), KindRoute, rng(a.ID, bDev.ID)); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("mixing other tenant device: want 404, got %v", err)
	}
}

// Resource limits and missing modules.
func TestRowLimitsAndUnavailable(t *testing.T) {
	e := newEnv(func(d *Deps) { d.Config.SyncRowLimit = 5; d.Trips = nil })
	a := e.devs.add(e.ta, "Alpha", nil)
	for i := 0; i < 10; i++ {
		e.pos.add(a, t0.Add(time.Duration(i)*time.Minute), 1, 1, 1, nil)
	}
	ctx := asP(admin(e.ta))
	_, _, err := e.s.Run(ctx, KindRoute, rng(a.ID))
	var he *httpx.Error
	if !errors.As(err, &he) || he.Status != 413 || he.Code != "report_too_large" {
		t.Fatalf("sync row limit: %v", err)
	}
	if rep := mustRun(t, e, ctx, KindSummary, rng(a.ID)); rep.Rows() != 1 {
		t.Fatal("summary output is within the limit")
	}
	if _, _, err := e.s.Run(ctx, KindTrips, rng(a.ID)); !errors.Is(err, httpx.ErrUnavailable) {
		t.Fatalf("missing trips module: %v", err)
	}
	e.pos.err = errors.New("db down")
	if _, _, err := e.s.Run(ctx, KindRoute, rng(a.ID)); err == nil || errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("reader failure must surface: %v", err)
	}
}
