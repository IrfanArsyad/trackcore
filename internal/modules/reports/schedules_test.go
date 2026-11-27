package reports

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
	"trackcore/internal/testutil/pgtest"
)

func TestSchedulePeriods(t *testing.T) {
	jkt, _ := time.LoadLocation("Asia/Jakarta")
	now := time.Date(2026, 11, 26, 20, 0, 0, 0, time.UTC) // Fri 27 Nov 03:00 WIB
	if got := NextBoundary(now, EveryDaily, jkt); !got.Equal(time.Date(2026, 11, 28, 0, 0, 0, 0, jkt)) {
		t.Fatalf("daily next: %v", got)
	}
	if got := NextBoundary(now, EveryWeekly, jkt); !got.Equal(time.Date(2026, 11, 30, 0, 0, 0, 0, jkt)) {
		t.Fatalf("weekly next (Monday): %v", got)
	}
	if got := NextBoundary(now, EveryMonthly, jkt); !got.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, jkt)) {
		t.Fatalf("monthly next: %v", got)
	}
	from, to := CompletedPeriod(now, EveryDaily, jkt)
	if !from.Equal(time.Date(2026, 11, 26, 0, 0, 0, 0, jkt)) || !to.Equal(time.Date(2026, 11, 27, 0, 0, 0, 0, jkt)) {
		t.Fatalf("daily period: %v %v", from, to)
	}
	from, to = CompletedPeriod(now, EveryWeekly, jkt)
	if !from.Equal(time.Date(2026, 11, 16, 0, 0, 0, 0, jkt)) || !to.Equal(time.Date(2026, 11, 23, 0, 0, 0, 0, jkt)) {
		t.Fatalf("weekly period: %v %v", from, to)
	}
	from, to = CompletedPeriod(now, EveryMonthly, jkt)
	if !from.Equal(time.Date(2026, 10, 1, 0, 0, 0, 0, jkt)) || !to.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, jkt)) {
		t.Fatalf("monthly period: %v %v", from, to)
	}
}

func scheduleInput(ids ...uuid.UUID) ScheduleInput {
	return ScheduleInput{Name: "Daily route", Kind: KindRoute, Format: FormatXLSX, Every: EveryDaily,
		Recipients: []string{"Ops@Example.com", "ops@example.com"}, Filters: FiltersInput{DeviceIDs: ids, Timezone: "Asia/Jakarta"}}
}

// TC-21-009 schedule CRUD, validation and authorization.
func TestScheduleCRUDAndAuthorization(t *testing.T) {
	e, _ := dbEnv(t, nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	ctx := asP(admin(e.ta))
	bad := map[string]func(*ScheduleInput){
		"every":      func(in *ScheduleInput) { in.Every = "hourly" },
		"recipients": func(in *ScheduleInput) { in.Recipients = nil },
		"email":      func(in *ScheduleInput) { in.Recipients = []string{"not-an-email"} },
		"header inj": func(in *ScheduleInput) { in.Recipients = []string{"Eve <eve@example.com>"} },
		"range":      func(in *ScheduleInput) { in.Filters.From = "2026-11-01" },
		"kind":       func(in *ScheduleInput) { in.Kind = "x" },
		"format":     func(in *ScheduleInput) { in.Format = "pdf" },
		"tz":         func(in *ScheduleInput) { in.Filters.Timezone = "Nowhere/City" },
	}
	for name, mod := range bad {
		in := scheduleInput(a.ID)
		mod(&in)
		if _, err := e.s.CreateSchedule(ctx, in); !errors.Is(err, httpx.ErrValidation) {
			t.Errorf("%s: want validation error, got %v", name, err)
		}
	}
	if _, err := e.s.CreateSchedule(ctx, scheduleInput(uuid.New())); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("invisible device: %v", err)
	}
	calID := uuid.New()
	op := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator}
	e.acc.link(op.UserID, auth.ObjDevice, a.ID)
	in := scheduleInput(a.ID)
	in.CalendarID = &calID
	if _, err := e.s.CreateSchedule(asP(op), in); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("invisible calendar: %v", err)
	}
	ro := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleViewer}
	if _, err := e.s.CreateSchedule(asP(ro), scheduleInput(a.ID)); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("viewer create: %v", err)
	}

	sc, err := e.s.CreateSchedule(asP(op), scheduleInput(a.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Recipients) != 1 || sc.Recipients[0] != "ops@example.com" || sc.Timezone != "Asia/Jakarta" || !sc.Enabled {
		t.Fatalf("created: %+v", sc)
	}
	jkt, _ := time.LoadLocation("Asia/Jakarta")
	if n := sc.NextRunAt.In(jkt); n.Hour() != 0 || n.Minute() != 0 || !n.After(time.Now()) {
		t.Fatalf("next run must be a future local midnight: %v", n)
	}
	if items, _, err := e.s.ListSchedules(asP(op), httpx.Page{Limit: 10}); err != nil || len(items) != 1 {
		t.Fatalf("owner list: %d %v", len(items), err)
	}
	other := asP(&auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator})
	cross := asP(admin(e.tb))
	for name, c := range map[string]context.Context{"other user": other, "cross tenant": cross} {
		if _, err := e.s.GetSchedule(c, sc.ID); !errors.Is(err, httpx.ErrNotFound) {
			t.Fatalf("%s get: %v", name, err)
		}
		if _, err := e.s.UpdateSchedule(c, sc.ID, scheduleInput(a.ID)); !errors.Is(err, httpx.ErrNotFound) {
			t.Fatalf("%s update: %v", name, err)
		}
		if err := e.s.DeleteSchedule(c, sc.ID); !errors.Is(err, httpx.ErrNotFound) {
			t.Fatalf("%s delete: %v", name, err)
		}
	}
	if items, _, _ := e.s.ListSchedules(other, httpx.Page{Limit: 10}); len(items) != 0 {
		t.Fatal("other user lists foreign schedule")
	}
	if items, _, _ := e.s.ListSchedules(cross, httpx.Page{Limit: 10}); len(items) != 0 {
		t.Fatal("cross-tenant admin lists foreign schedule")
	}
	up := scheduleInput(a.ID)
	up.Every, up.Format = EveryWeekly, FormatCSV
	no := false
	up.Enabled = &no
	got, err := e.s.UpdateSchedule(asP(op), sc.ID, up)
	if err != nil || got.Every != EveryWeekly || got.Format != FormatCSV || got.Enabled || got.NextRunAt.In(jkt).Weekday() != time.Monday {
		t.Fatalf("update: %+v %v", got, err)
	}
	if err := e.s.DeleteSchedule(asP(op), sc.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.GetSchedule(asP(op), sc.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

func makeDue(t *testing.T, db *pgtest.DB, id uuid.UUID) {
	t.Helper()
	db.Exec(t, `UPDATE report_schedules SET next_run_at = now() - interval '1 minute' WHERE id=$1`, id)
}

// TC-21-009 runner: generation, e-mail attachment, calendar filter, failures.
func TestScheduleRunner(t *testing.T) {
	e, db := dbEnv(t, nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	jkt, _ := time.LoadLocation("Asia/Jakarta")
	from, _ := CompletedPeriod(time.Now(), EveryDaily, jkt)
	e.pos.add(a, from.Add(time.Hour), -6.3, 106.7, 10, nil)
	p := admin(e.ta)
	p.Language = "id"
	ctx := asP(p)
	sc, err := e.s.CreateSchedule(ctx, scheduleInput(a.ID))
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := e.s.RunDueSchedules(context.Background()); n != 0 {
		t.Fatal("schedule ran before it was due")
	}
	makeDue(t, db, sc.ID)
	if n, err := e.s.RunDueSchedules(context.Background()); err != nil || n != 1 {
		t.Fatalf("run: %d %v", n, err)
	}
	if len(e.mail.sent) != 1 {
		t.Fatalf("mails: %d", len(e.mail.sent))
	}
	m := e.mail.sent[0]
	if len(m.To) != 1 || m.To[0] != "ops@example.com" || len(m.Attachments) != 1 || m.Subject == "" {
		t.Fatalf("mail: %+v", m)
	}
	xf, err := excelize.OpenReader(bytes.NewReader(m.Attachments[0].Data))
	if err != nil {
		t.Fatalf("attachment is not xlsx: %v", err)
	}
	rows, _ := xf.GetRows(xf.GetSheetName(0))
	xf.Close()
	if xf.GetSheetName(0) != "Rute" || len(rows) != 3 {
		t.Fatalf("attachment content: %q %v", xf.GetSheetName(0), rows)
	}
	got, _ := e.s.GetSchedule(ctx, sc.ID)
	if got.LastStatus == nil || *got.LastStatus != "success" || !got.LastFrom.Equal(from) || !got.NextRunAt.After(time.Now()) {
		t.Fatalf("after run: %+v", got)
	}
	if n, _ := e.s.RunDueSchedules(context.Background()); n != 0 {
		t.Fatal("schedule sent twice")
	}

	// calendar inactive → skipped, no mail
	calID := uuid.New()
	in := scheduleInput(a.ID)
	in.CalendarID = &calID
	sc2, err := e.s.CreateSchedule(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	e.cal.active = false
	makeDue(t, db, sc2.ID)
	_, _ = e.s.RunDueSchedules(context.Background())
	got, _ = e.s.GetSchedule(ctx, sc2.ID)
	if *got.LastStatus != "skipped" || len(e.mail.sent) != 1 {
		t.Fatalf("calendar skip: %+v mails=%d", *got.LastStatus, len(e.mail.sent))
	}

	// mailer failure is recorded
	e.mail.err = errors.New("smtp: 421 try later")
	makeDue(t, db, sc.ID)
	_, _ = e.s.RunDueSchedules(context.Background())
	got, _ = e.s.GetSchedule(ctx, sc.ID)
	if *got.LastStatus != "failure" || got.LastError == nil || *got.LastError == "" {
		t.Fatalf("mail failure: %+v", got)
	}
}

func TestScheduleWithoutMailerOrCalendar(t *testing.T) {
	e, db := dbEnv(t, func(d *Deps) { d.Mailer = nil; d.Calendars = nil })
	a := e.devs.add(e.ta, "Alpha", nil)
	ctx := asP(admin(e.ta))
	sc, err := e.s.CreateSchedule(ctx, scheduleInput(a.ID))
	if err != nil {
		t.Fatal(err)
	}
	makeDue(t, db, sc.ID)
	_, _ = e.s.RunDueSchedules(context.Background())
	got, _ := e.s.GetSchedule(ctx, sc.ID)
	if *got.LastStatus != "failure" || *got.LastError != "mailer not configured" {
		t.Fatalf("no mailer: %+v", got)
	}
	calID := uuid.New()
	in := scheduleInput(a.ID)
	in.CalendarID = &calID
	sc2, _ := e.s.CreateSchedule(ctx, in)
	makeDue(t, db, sc2.ID)
	_, _ = e.s.RunDueSchedules(context.Background())
	got, _ = e.s.GetSchedule(ctx, sc2.ID)
	if *got.LastError != "calendars module not available" {
		t.Fatalf("no calendar module: %+v", *got.LastError)
	}
}

// TC-21-009: like upstream scheduled reports (devices and groups linked to
// the report), a schedule targets several devices and groups; every kind can
// be scheduled (chart with keys) and the attachment format is honoured.
func TestScheduleMultipleTargetsChartCSV(t *testing.T) {
	e, db := dbEnv(t, nil)
	grp := uuid.New()
	a := e.devs.add(e.ta, "Alpha", nil)
	b := e.devs.add(e.ta, "Beta", nil)
	c := e.devs.add(e.ta, "Gamma", &grp)
	_ = e.devs.add(e.ta, "Delta", nil) // not selected
	jkt, _ := time.LoadLocation("Asia/Jakarta")
	from, _ := CompletedPeriod(time.Now(), EveryDaily, jkt)
	for _, d := range []contracts.DeviceInfo{a, b, c} {
		e.pos.add(d, from.Add(time.Hour), -6.3, 106.7, 10, nil)
	}
	ctx := asP(admin(e.ta))
	in := ScheduleInput{Name: "Speeds", Kind: KindChart, Format: FormatCSV, Every: EveryDaily, Recipients: []string{"ops@example.com"},
		Filters: FiltersInput{DeviceIDs: []uuid.UUID{a.ID, b.ID}, GroupIDs: []uuid.UUID{grp}, Keys: []string{"speed"}, Timezone: "Asia/Jakarta"}}
	sc, err := e.s.CreateSchedule(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Filters.DeviceIDs) != 2 || len(sc.Filters.GroupIDs) != 1 || sc.Format != FormatCSV || sc.Kind != KindChart || len(sc.Filters.Keys) != 1 {
		t.Fatalf("stored schedule: %+v", sc)
	}
	noKeys := in
	noKeys.Filters.Keys = nil
	if _, err := e.s.CreateSchedule(ctx, noKeys); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("chart schedule without keys: %v", err)
	}
	makeDue(t, db, sc.ID)
	if n, err := e.s.RunDueSchedules(context.Background()); err != nil || n != 1 {
		t.Fatalf("run: %d %v", n, err)
	}
	if len(e.mail.sent) != 1 || len(e.mail.sent[0].Attachments) != 1 {
		t.Fatalf("mails: %+v", e.mail.sent)
	}
	att := e.mail.sent[0].Attachments[0]
	body := string(att.Data)
	if !strings.HasPrefix(att.ContentType, "text/csv") || !strings.HasSuffix(att.Name, ".csv") {
		t.Fatalf("attachment format: %s %s", att.ContentType, att.Name)
	}
	for _, name := range []string{"Alpha", "Beta", "Gamma"} {
		if !strings.Contains(body, name) {
			t.Fatalf("attachment misses %s:\n%s", name, body)
		}
	}
	if strings.Contains(body, "Delta") {
		t.Fatalf("attachment contains an unselected device:\n%s", body)
	}
}
