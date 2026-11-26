package database

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"log/slog"
	"regexp"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

// MigrationResult summarises applied migrations.
type MigrationResult struct {
	Applied []int64
	Current int64
}

// Migrate applies all pending Goose migrations from fsys using the owner DSN.
// A PostgreSQL session advisory lock serialises concurrent instances.
func Migrate(ctx context.Context, dsn string, fsys fs.FS, log *slog.Logger) (*MigrationResult, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("migrate: open: %w", err)
	}
	defer db.Close()
	return MigrateDB(ctx, db, fsys, log)
}

// MigrateDB runs migrations on an existing *sql.DB.
func MigrateDB(ctx context.Context, db *sql.DB, fsys fs.FS, log *slog.Logger) (*MigrationResult, error) {
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return nil, fmt.Errorf("migrate: locker: %w", err)
	}
	p, err := goose.NewProvider(goose.DialectPostgres, db, fsys, goose.WithSessionLocker(locker))
	if err != nil {
		return nil, fmt.Errorf("migrate: provider: %w", err)
	}
	res, err := p.Up(ctx)
	if err != nil {
		return nil, fmt.Errorf("migrate: up: %w", err)
	}
	out := &MigrationResult{}
	for _, r := range res {
		out.Applied = append(out.Applied, r.Source.Version)
		if log != nil {
			log.Info("migration applied", "version", r.Source.Version, "path", r.Source.Path, "duration", r.Duration)
		}
	}
	v, err := p.GetDBVersion(ctx)
	if err != nil {
		return nil, fmt.Errorf("migrate: version: %w", err)
	}
	out.Current = v
	return out, nil
}

// MigrationStatus lists migrations and whether they are applied.
func MigrationStatus(ctx context.Context, dsn string, fsys fs.FS) ([]*goose.MigrationStatus, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	p, err := goose.NewProvider(goose.DialectPostgres, db, fsys)
	if err != nil {
		return nil, err
	}
	return p.Status(ctx)
}

var roleName = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

// GrantRuntimeRole grants DML on all application tables and sequences to the
// non-owner runtime role so that RLS is enforced for it.
func GrantRuntimeRole(ctx context.Context, dsn, role string) error {
	if role == "" {
		return nil
	}
	if !roleName.MatchString(role) {
		return fmt.Errorf("invalid runtime role name %q", role)
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	stmts := []string{
		fmt.Sprintf(`GRANT USAGE ON SCHEMA public TO %s`, role),
		fmt.Sprintf(`GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO %s`, role),
		fmt.Sprintf(`GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO %s`, role),
		fmt.Sprintf(`GRANT EXECUTE ON ALL FUNCTIONS IN SCHEMA public TO %s`, role),
		fmt.Sprintf(`REVOKE ALL ON TABLE goose_db_version FROM %s`, role),
	}
	for _, s := range stmts {
		if _, err := db.ExecContext(ctx, s); err != nil {
			return fmt.Errorf("grant runtime role: %w", err)
		}
	}
	return nil
}

func init() { _ = stdlib.GetDefaultDriver() }
