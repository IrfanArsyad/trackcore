// Package database owns the PostgreSQL connection pool, tenant-scoped
// transactions (RLS context) and schema migrations.
package database

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Scope selects the row-level-security context of a transaction.
//
// Tenant scope sets `app.tenant_id` transaction-locally; every tenant table
// policy only exposes rows of that tenant. System scope (`app.scope=system`)
// is reserved for internal workers (gateway identifier lookup, outbox,
// scheduler, migrations of data) and must never be derived from user input.
type Scope struct {
	TenantID uuid.UUID
	System   bool
}

// Tenant returns a tenant scope.
func Tenant(id uuid.UUID) Scope { return Scope{TenantID: id} }

// System returns the internal system scope.
func System() Scope { return Scope{System: true} }

// Querier is implemented by pgx.Tx and *pgxpool.Pool.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults
	CopyFrom(ctx context.Context, tableName pgx.Identifier, columnNames []string, rowSrc pgx.CopyFromSource) (int64, error)
}

// DB wraps a pgx pool.
type DB struct {
	Pool *pgxpool.Pool
	log  *slog.Logger
}

// Options configure the pool.
type Options struct {
	MaxConns         int32
	MinConns         int32
	ConnMaxLifetime  time.Duration
	StatementTimeout time.Duration
	ApplicationName  string
}

// Open connects and pings the database.
func Open(ctx context.Context, dsn string, o Options, log *slog.Logger) (*DB, error) {
	if dsn == "" {
		return nil, errors.New("database: empty DSN")
	}
	pc, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("database: parse DSN: %w", err)
	}
	if o.MaxConns > 0 {
		pc.MaxConns = o.MaxConns
	}
	if o.MinConns > 0 {
		pc.MinConns = o.MinConns
	}
	if o.ConnMaxLifetime > 0 {
		pc.MaxConnLifetime = o.ConnMaxLifetime
	}
	if pc.ConnConfig.RuntimeParams == nil {
		pc.ConnConfig.RuntimeParams = map[string]string{}
	}
	pc.ConnConfig.RuntimeParams["timezone"] = "UTC"
	if o.ApplicationName != "" {
		pc.ConnConfig.RuntimeParams["application_name"] = o.ApplicationName
	}
	if o.StatementTimeout > 0 {
		pc.ConnConfig.RuntimeParams["statement_timeout"] = fmt.Sprint(o.StatementTimeout.Milliseconds())
	}
	// Scan timestamptz values as UTC regardless of the process time zone, so
	// every API returns ISO-8601 UTC (contracts/API.md).
	prev := pc.AfterConnect
	pc.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		c.TypeMap().RegisterType(&pgtype.Type{Name: "timestamptz", OID: pgtype.TimestamptzOID,
			Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC}})
		if prev != nil {
			return prev(ctx, c)
		}
		return nil
	}
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, fmt.Errorf("database: connect: %w", err)
	}
	pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := pool.Ping(pctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database: ping: %w", err)
	}
	if log == nil {
		log = slog.Default()
	}
	return &DB{Pool: pool, log: log}, nil
}

// Close releases the pool.
func (d *DB) Close() {
	if d != nil && d.Pool != nil {
		d.Pool.Close()
	}
}

// Ping checks connectivity (used by readiness).
func (d *DB) Ping(ctx context.Context) error { return d.Pool.Ping(ctx) }

// Tx runs fn inside a transaction with the given RLS scope. The transaction
// is committed when fn returns nil and rolled back otherwise.
func (d *DB) Tx(ctx context.Context, s Scope, fn func(tx pgx.Tx) error) error {
	return d.TxOptions(ctx, s, pgx.TxOptions{}, fn)
}

// ReadTx runs fn in a read-only transaction.
func (d *DB) ReadTx(ctx context.Context, s Scope, fn func(tx pgx.Tx) error) error {
	return d.TxOptions(ctx, s, pgx.TxOptions{AccessMode: pgx.ReadOnly}, fn)
}

// TxOptions runs fn with explicit transaction options.
func (d *DB) TxOptions(ctx context.Context, s Scope, opts pgx.TxOptions, fn func(tx pgx.Tx) error) (err error) {
	if !s.System && s.TenantID == uuid.Nil {
		return ErrNoScope
	}
	tx, err := d.Pool.BeginTx(ctx, opts)
	if err != nil {
		return fmt.Errorf("database: begin: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(context.WithoutCancel(ctx))
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback(context.WithoutCancel(ctx))
		}
	}()
	if err = ApplyScope(ctx, tx, s); err != nil {
		return err
	}
	if err = fn(tx); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("database: commit: %w", err)
	}
	return nil
}

type asyncCommitKey struct{}

// WithAsyncCommit marks ctx so that transactions started with it use
// synchronous_commit=off. Only for replayable, idempotent work (outbox
// consumers): WAL is applied in order, so a commit lost in a crash is always
// accompanied by the loss of the later "done" mark and the work is redone.
// Never use it for ingest or user writes (ACK/response implies durability).
func WithAsyncCommit(ctx context.Context) context.Context {
	return context.WithValue(ctx, asyncCommitKey{}, true)
}

func asyncCommit(ctx context.Context) bool { v, _ := ctx.Value(asyncCommitKey{}).(bool); return v }

// ApplyScope sets the transaction-local RLS context.
func ApplyScope(ctx context.Context, tx pgx.Tx, s Scope) error {
	scope, tenant := "tenant", ""
	if s.System {
		scope = "system"
	}
	if s.TenantID != uuid.Nil {
		tenant = s.TenantID.String()
	}
	sql := `SELECT set_config('app.scope', $1, true), set_config('app.tenant_id', $2, true)`
	if asyncCommit(ctx) {
		// same round trip; server default durability is untouched otherwise
		sql += `, set_config('synchronous_commit', 'off', true)`
	}
	_, err := tx.Exec(ctx, sql, scope, tenant)
	if err != nil {
		return fmt.Errorf("database: apply scope: %w", err)
	}
	return nil
}

// ErrNoScope is returned when a transaction lacks tenant or system scope.
var ErrNoScope = errors.New("database: transaction requires tenant or system scope")

// IsUniqueViolation reports whether err is a unique constraint violation,
// optionally for a specific constraint name.
func IsUniqueViolation(err error, constraint ...string) bool {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		if len(constraint) == 0 {
			return true
		}
		for _, c := range constraint {
			if pe.ConstraintName == c {
				return true
			}
		}
	}
	return false
}

// IsForeignKeyViolation reports a foreign key violation.
func IsForeignKeyViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23503"
}

// IsCheckViolation reports a check constraint violation.
func IsCheckViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && (pe.Code == "23514" || pe.Code == "22P02")
}

// IsNoRows reports pgx.ErrNoRows.
func IsNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// AdvisoryKey derives a stable 64-bit advisory lock key from a name.
func AdvisoryKey(name string) int64 {
	// FNV-1a 64
	var h uint64 = 14695981039346656037
	for i := 0; i < len(name); i++ {
		h ^= uint64(name[i])
		h *= 1099511628211
	}
	return int64(h)
}
