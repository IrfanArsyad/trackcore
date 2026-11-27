package app

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/modules/calendars"
	"trackcore/internal/modules/devices"
	"trackcore/internal/modules/foundation"
	"trackcore/internal/modules/geofences"
	"trackcore/internal/modules/notifications"
	"trackcore/internal/modules/reports"
	"trackcore/internal/testutil/pgtest"
)

// Deleting a calendar enqueues calendar.deleted for every module that stores
// a calendar_id; their consumers clear the reference (upstream ON DELETE SET
// NULL; report schedules are kept and lose only the calendar filter). Rows
// pointing at another calendar or living in another tenant are untouched.
func TestCalendarDeleteClearsReferences(t *testing.T) {
	db := pgtest.New(t)
	a, err := Open(context.Background(), testConfig(t, db.DSN), quietLog(), foundation.Build{Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx := context.Background()
	tenant := db.Tenant(t, "Cal")
	other := db.Tenant(t, "Other")

	seed := func(tenant uuid.UUID, uniq string) (cal, keep uuid.UUID) {
		t.Helper()
		if err := a.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
			for _, id := range []*uuid.UUID{&cal, &keep} {
				if err := tx.QueryRow(ctx, `INSERT INTO calendars (tenant_id, name, data) VALUES ($1,'c','BEGIN:VCALENDAR') RETURNING id`, tenant).Scan(id); err != nil {
					return err
				}
			}
			for _, c := range []uuid.UUID{cal, keep} {
				if _, err := tx.Exec(ctx, `INSERT INTO devices (tenant_id, unique_id, name, calendar_id)
					VALUES ($1, $3 || gen_random_uuid()::text, 'd', $2)`, tenant, c, uniq); err != nil {
					return err
				}
				stmts := []string{
					`INSERT INTO geofences (tenant_id, name, type, geom, area_wkt, radius, buffer_m, calendar_id)
					 VALUES ($1, 'g', 'circle', ST_GeogFromText('POINT(106.8 -6.2)'), 'CIRCLE (-6.2 106.8, 100)', 100, 100, $2)`,
					`INSERT INTO notifications (tenant_id, type, channels, calendar_id) VALUES ($1, 'alarm', '{web}', $2)`,
					`INSERT INTO report_schedules (tenant_id, owner_id, principal, kind, format, calendar_id, every, recipients, next_run_at)
					 VALUES ($1, gen_random_uuid(), '{}', 'summary', 'csv', $2, 'daily', '{ops@example.test}', now())`,
				}
				for _, q := range stmts {
					if _, err := tx.Exec(ctx, q, tenant, c); err != nil {
						return err
					}
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return cal, keep
	}
	cal, keep := seed(tenant, "cal-")
	otherCal, _ := seed(other, "oth-")
	// A foreign tenant's row that happens to hold the same calendar id (only
	// possible through imports) must survive: the update is tenant scoped.
	if err := a.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE devices SET calendar_id=$2 WHERE tenant_id=$1`, other, cal)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	m, ok := a.Registry.Get("calendars")
	if !ok {
		t.Fatal("calendars module not registered")
	}
	admin := auth.WithPrincipal(ctx, &auth.Principal{UserID: uuid.New(), TenantID: tenant, Role: auth.RoleAdmin, Method: auth.MethodSession})
	if err := m.(*calendars.Module).Service.Delete(admin, cal); err != nil {
		t.Fatal(err)
	}

	consumers := []string{devices.ConsumerCalendarDeleted, geofences.ConsumerCalendarDeleted,
		notifications.ConsumerCalendarDeleted, reports.ConsumerCalendarDeleted}
	for _, c := range consumers {
		var queued int
		if err := a.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM outbox WHERE topic=$1 AND consumer=$2 AND tenant_id=$3`,
				contracts.TopicCalendarDeleted, c, tenant).Scan(&queued)
		}); err != nil {
			t.Fatal(err)
		}
		if queued != 1 {
			t.Fatalf("%s: %d calendar.deleted rows", c, queued)
		}
		// Twice: the second pass finds nothing left to do.
		for range 2 {
			if _, err := a.Outbox.RunOnce(ctx, c); err != nil {
				t.Fatalf("%s: %v", c, err)
			}
		}
	}

	count := func(table string, tenant, cal uuid.UUID) int {
		t.Helper()
		var n int
		if err := a.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE tenant_id=$1 AND calendar_id=$2`, tenant, cal).Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, table := range []string{"devices", "geofences", "notifications", "report_schedules"} {
		if n := count(table, tenant, cal); n != 0 {
			t.Errorf("%s still references the deleted calendar: %d", table, n)
		}
		if n := count(table, tenant, keep); n != 1 {
			t.Errorf("%s lost an unrelated calendar reference: %d", table, n)
		}
		if table != "devices" {
			if n := count(table, other, otherCal); n != 1 {
				t.Errorf("%s: other tenant changed: %d", table, n)
			}
		}
	}
	if n := count("devices", other, cal); n != 2 {
		t.Errorf("devices in another tenant were cleared: %d", n)
	}
	var schedules int
	if err := a.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM report_schedules WHERE tenant_id=$1`, tenant).Scan(&schedules)
	}); err != nil {
		t.Fatal(err)
	}
	if schedules != 2 {
		t.Fatalf("report schedules must be kept, got %d", schedules)
	}
}
