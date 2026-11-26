package database_test

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/database"
	"trackcore/internal/testutil/pgtest"
	"trackcore/migrations"
)

func TestScopeRequiredAndRollback(t *testing.T) {
	db := pgtest.New(t)
	ctx := context.Background()
	if err := db.Tx(ctx, database.Scope{}, func(pgx.Tx) error { return nil }); !errors.Is(err, database.ErrNoScope) {
		t.Fatalf("missing scope: %v", err)
	}
	boom := errors.New("boom")
	err := db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO tenants(name) VALUES ('rolled')`); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	var n int
	_ = db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM tenants WHERE name='rolled'`).Scan(&n)
	})
	if n != 0 {
		t.Fatal("rollback failed")
	}
}

func TestMigrationsIdempotent(t *testing.T) {
	db := pgtest.New(t)
	res, err := database.Migrate(context.Background(), db.DSN, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Applied) != 0 || res.Current == 0 {
		t.Fatalf("re-run applied %v current %d", res.Applied, res.Current)
	}
	st, err := database.MigrationStatus(context.Background(), db.DSN, migrations.FS)
	if err != nil || len(st) == 0 {
		t.Fatalf("status: %v", err)
	}
}

// TestRowLevelSecurityNonOwnerRole proves tenant isolation at the database
// layer for the non-owner runtime role (superusers bypass RLS by design).
func TestRowLevelSecurityNonOwnerRole(t *testing.T) {
	db := pgtest.New(t)
	ctx := context.Background()
	ta, tb := db.Tenant(t, "A"), db.Tenant(t, "B")
	role := "tc_rt_" + uuid.NewString()[:8]
	db.Exec(t, `CREATE ROLE `+role+` LOGIN PASSWORD 'rt-pass' NOSUPERUSER NOBYPASSRLS`)
	t.Cleanup(func() {
		db.Close()
	})
	if err := database.GrantRuntimeRole(ctx, db.DSN, role); err != nil {
		t.Fatal(err)
	}
	if err := database.GrantRuntimeRole(ctx, db.DSN, "bad;role"); err == nil {
		t.Fatal("invalid role name accepted")
	}
	db.Exec(t, `INSERT INTO devices (tenant_id, unique_id, name) VALUES ($1,'rls-a','A'), ($2,'rls-b','B')`, ta, tb)

	u, _ := url.Parse(db.DSN)
	u.User = url.UserPassword(role, "rt-pass")
	rt, err := database.Open(ctx, u.String(), database.Options{MaxConns: 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	count := func(s database.Scope, where string) int {
		var n int
		if err := rt.ReadTx(ctx, s, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM devices `+where).Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(database.Tenant(ta), ""); n != 1 {
		t.Fatalf("tenant A sees %d devices without filter (want 1)", n)
	}
	if n := count(database.Tenant(ta), "WHERE unique_id='rls-b'"); n != 0 {
		t.Fatal("tenant A can read tenant B row")
	}
	if n := count(database.System(), ""); n != 2 {
		t.Fatalf("system scope sees %d", n)
	}
	// write into another tenant is rejected by WITH CHECK
	err = rt.Tx(ctx, database.Tenant(ta), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO devices (tenant_id, unique_id, name) VALUES ($1,'sneak','x')`, tb)
		return err
	})
	if err == nil {
		t.Fatal("cross-tenant insert allowed")
	}
	// update of another tenant's row affects nothing
	var affected int64
	_ = rt.Tx(ctx, database.Tenant(ta), func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE devices SET name='pwn' WHERE unique_id='rls-b'`)
		affected = tag.RowsAffected()
		return err
	})
	if affected != 0 {
		t.Fatal("cross-tenant update affected rows")
	}
	// runtime role cannot touch the migration table
	err = rt.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM goose_db_version`)
		return err
	})
	if err == nil {
		t.Fatal("runtime role can modify goose_db_version")
	}
	// server-level audit rows (tenant NULL) are invisible in tenant scope
	_ = db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		return audit.Record(ctx, tx, audit.Entry{Action: "server.test", ActorType: "system"})
	})
	var auditN int
	_ = rt.ReadTx(ctx, database.Tenant(ta), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM audit_log`).Scan(&auditN)
	})
	if auditN != 0 {
		t.Fatal("tenant sees server-level audit rows")
	}
	db.Exec(t, `REASSIGN OWNED BY `+role+` TO CURRENT_USER`)
	db.Exec(t, `DROP OWNED BY `+role)
}

func TestTimestamptzScannedAsUTC(t *testing.T) {
	db := pgtest.New(t)
	var ts time.Time
	err := db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT '2026-01-02 10:00:00+07'::timestamptz`).Scan(&ts)
	})
	if err != nil {
		t.Fatal(err)
	}
	if ts.Location() != time.UTC || ts.Hour() != 3 {
		t.Fatalf("timestamptz must scan as UTC, got %v (%v)", ts, ts.Location())
	}
}

func TestErrorClassifiers(t *testing.T) {
	db := pgtest.New(t)
	ctx := context.Background()
	ta := db.Tenant(t, "A")
	db.Exec(t, `INSERT INTO devices (tenant_id, unique_id, name) VALUES ($1,'dup','A')`, ta)
	err := db.Tx(ctx, database.Tenant(ta), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO devices (tenant_id, unique_id, name) VALUES ($1,'dup','A')`, ta)
		return err
	})
	if !database.IsUniqueViolation(err) || !database.IsUniqueViolation(err, "devices_unique_id") || database.IsUniqueViolation(err, "other") {
		t.Fatalf("unique classifier: %v", err)
	}
	err = db.Tx(ctx, database.Tenant(ta), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO devices (tenant_id, unique_id, name, group_id) VALUES ($1,'fk','A',$2)`, ta, uuid.New())
		return err
	})
	if !database.IsForeignKeyViolation(err) {
		t.Fatalf("fk classifier: %v", err)
	}
	err = db.Tx(ctx, database.Tenant(ta), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO devices (tenant_id, unique_id, name, status) VALUES ($1,'chk','A','weird')`, ta)
		return err
	})
	if !database.IsCheckViolation(err) {
		t.Fatalf("check classifier: %v", err)
	}
	if database.AdvisoryKey("a") == database.AdvisoryKey("b") || database.AdvisoryKey("a") != database.AdvisoryKey("a") {
		t.Fatal("advisory key")
	}
}
