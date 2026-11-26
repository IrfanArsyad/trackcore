// Package pgtest provisions an isolated, fully migrated PostgreSQL/PostGIS
// database per test. Set TRACKCORE_TEST_DATABASE_URL to a superuser DSN
// (e.g. postgres://trackcore:trackcore@127.0.0.1:55432/trackcore?sslmode=disable);
// tests are skipped when it is unset.
package pgtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/database"
	"trackcore/migrations"
)

// EnvDSN is the environment variable holding the admin DSN.
const EnvDSN = "TRACKCORE_TEST_DATABASE_URL"

// DB is a test database handle.
type DB struct {
	*database.DB
	DSN string
}

// New creates a fresh database, applies all migrations and registers cleanup.
func New(t testing.TB) *DB {
	t.Helper()
	admin := os.Getenv(EnvDSN)
	if admin == "" {
		t.Skip(EnvDSN + " not set; skipping PostgreSQL integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var b [6]byte
	_, _ = rand.Read(b[:])
	name := "tc_test_" + hex.EncodeToString(b[:])
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatalf("pgtest: connect admin: %v", err)
	}
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		conn.Close(ctx)
		t.Fatalf("pgtest: create database: %v", err)
	}
	conn.Close(ctx)
	dsn := withDB(admin, name)
	if _, err := database.Migrate(ctx, dsn, migrations.FS, nil); err != nil {
		drop(admin, name)
		t.Fatalf("pgtest: migrate: %v", err)
	}
	db, err := database.Open(ctx, dsn, database.Options{MaxConns: 10, ApplicationName: "pgtest"}, nil)
	if err != nil {
		drop(admin, name)
		t.Fatalf("pgtest: open: %v", err)
	}
	t.Cleanup(func() {
		db.Close()
		drop(admin, name)
	})
	return &DB{DB: db, DSN: dsn}
}

func withDB(dsn, name string) string {
	u, err := url.Parse(dsn)
	if err != nil || u.Scheme == "" {
		// key=value DSN
		return strings.TrimSpace(dsn) + " dbname=" + name
	}
	u.Path = "/" + name
	return u.String()
}

func drop(admin, name string) {
	if os.Getenv("TRACKCORE_TEST_KEEP_DB") != "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		return
	}
	defer conn.Close(ctx)
	_, _ = conn.Exec(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", name))
}

// Tenant inserts a tenant and returns its id.
func (d *DB) Tenant(t testing.TB, name string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := d.Tx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `INSERT INTO tenants (name) VALUES ($1) RETURNING id`, name).Scan(&id)
	})
	if err != nil {
		t.Fatalf("pgtest: tenant: %v", err)
	}
	return id
}

// Admin returns a synthetic tenant-admin principal (no user row) for
// service-level tests that do not exercise identity.
func Admin(tenant uuid.UUID) *auth.Principal {
	return &auth.Principal{UserID: uuid.New(), TenantID: tenant, Role: auth.RoleAdmin, Method: auth.MethodSession, Name: "test-admin"}
}

// Exec runs SQL in system scope (fixtures).
func (d *DB) Exec(t testing.TB, sql string, args ...any) {
	t.Helper()
	err := d.Tx(context.Background(), database.System(), func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), sql, args...)
		return err
	})
	if err != nil {
		t.Fatalf("pgtest: exec: %v", err)
	}
}
