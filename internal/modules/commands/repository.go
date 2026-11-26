package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// repo holds the SQL for commands. Every statement filters tenant_id
// explicitly in addition to RLS (system-scope scans select tenant_id and
// then operate per tenant).
type repo struct{}

const cmdCols = `id, legacy_id, tenant_id, device_id, user_id, actor_key, idempotency_key, request_hash, saved_command_id,
	type, attributes, channel, delivered_via, state, risky, approved_by, approved_at, queued_offline, attempts, lease_until,
	next_attempt_at, expires_at, timeout_at, dispatched_at, completed_at, result, error, created_at, updated_at`

func scanCmd(row pgx.Row) (*Command, error) {
	var c Command
	var attrs []byte
	if err := row.Scan(&c.ID, &c.LegacyID, &c.TenantID, &c.DeviceID, &c.UserID, &c.ActorKey, &c.IdempotencyKey, &c.RequestHash,
		&c.SavedCommandID, &c.Type, &attrs, &c.Channel, &c.DeliveredVia, &c.State, &c.Risky, &c.ApprovedBy, &c.ApprovedAt,
		&c.QueuedOffline, &c.Attempts, &c.LeaseUntil, &c.NextAttemptAt, &c.ExpiresAt, &c.TimeoutAt, &c.DispatchedAt,
		&c.CompletedAt, &c.Result, &c.Error, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	c.Attributes = map[string]any{}
	if len(attrs) > 0 {
		_ = json.Unmarshal(attrs, &c.Attributes)
	}
	return &c, nil
}

func collectCmds(rows pgx.Rows) ([]*Command, error) {
	defer rows.Close()
	var out []*Command
	for rows.Next() {
		c, err := scanCmd(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func attrsJSON(m map[string]any) []byte {
	if m == nil {
		m = map[string]any{}
	}
	b, _ := json.Marshal(m)
	return b
}

func (repo) get(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, lock bool) (*Command, error) {
	q := `SELECT ` + cmdCols + ` FROM commands WHERE tenant_id=$1 AND id=$2`
	if lock {
		q += ` FOR UPDATE`
	}
	return scanCmd(tx.QueryRow(ctx, q, tenant, id))
}

func (repo) byIdempotency(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, actor, key string) (*Command, error) {
	return scanCmd(tx.QueryRow(ctx, `SELECT `+cmdCols+` FROM commands WHERE tenant_id=$1 AND actor_key=$2 AND idempotency_key=$3`,
		tenant, actor, key))
}

func (repo) insert(ctx context.Context, tx pgx.Tx, c *Command) (*Command, error) {
	return scanCmd(tx.QueryRow(ctx, `INSERT INTO commands (tenant_id, device_id, user_id, actor_key, idempotency_key,
		request_hash, saved_command_id, type, attributes, channel, state, risky, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING `+cmdCols,
		c.TenantID, c.DeviceID, c.UserID, c.ActorKey, c.IdempotencyKey, c.RequestHash, c.SavedCommandID, c.Type,
		attrsJSON(c.Attributes), c.Channel, c.State, c.Risky, c.ExpiresAt))
}

// save writes all mutable lifecycle columns.
func (repo) save(ctx context.Context, tx pgx.Tx, c *Command) error {
	_, err := tx.Exec(ctx, `UPDATE commands SET state=$3, delivered_via=$4, approved_by=$5, approved_at=$6, queued_offline=$7,
		attempts=$8, lease_until=$9, next_attempt_at=$10, timeout_at=$11, dispatched_at=$12, completed_at=$13, result=$14,
		error=$15, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		c.TenantID, c.ID, c.State, c.DeliveredVia, c.ApprovedBy, c.ApprovedAt, c.QueuedOffline, c.Attempts, c.LeaseUntil,
		c.NextAttemptAt, c.TimeoutAt, c.DispatchedAt, c.CompletedAt, c.Result, c.Error)
	return err
}

// claim leases an authorized command for dispatch; it returns pgx.ErrNoRows
// when the command is not dispatchable or leased by another worker.
func (repo) claim(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, now time.Time, lease time.Duration) (*Command, error) {
	return scanCmd(tx.QueryRow(ctx, `UPDATE commands SET lease_until = $3, attempts = attempts + 1, updated_at=now()
		WHERE tenant_id=$1 AND id=$2 AND state='authorized' AND (lease_until IS NULL OR lease_until < $4)
		RETURNING `+cmdCols, tenant, id, now.Add(lease), now))
}

func (repo) addTransition(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, from *string, to, actorType string, actor *uuid.UUID, detail string) error {
	if len(detail) > 2000 {
		detail = detail[:2000]
	}
	_, err := tx.Exec(ctx, `INSERT INTO command_transitions (tenant_id, command_id, from_state, to_state, actor_type, actor_id, detail)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, tenant, id, from, to, actorType, actor, detail)
	return err
}

func (repo) transitions(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) ([]Transition, error) {
	rows, err := tx.Query(ctx, `SELECT id, occurred_at, from_state, to_state, actor_type, actor_id, detail FROM command_transitions
		WHERE tenant_id=$1 AND command_id=$2 ORDER BY id`, tenant, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Transition
	for rows.Next() {
		var t Transition
		if err := rows.Scan(&t.ID, &t.OccurredAt, &t.FromState, &t.ToState, &t.ActorType, &t.ActorID, &t.Detail); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (repo) list(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, visible []uuid.UUID, f ListFilter) ([]*Command, error) {
	where := []string{"tenant_id=$1"}
	args := []any{tenant}
	arg := func(v any) int { args = append(args, v); return len(args) }
	if visible != nil {
		where = append(where, fmt.Sprintf("device_id = ANY($%d)", arg(visible)))
	}
	if f.DeviceID != nil {
		where = append(where, fmt.Sprintf("device_id = $%d", arg(*f.DeviceID)))
	}
	if f.State != "" {
		where = append(where, fmt.Sprintf("state = $%d", arg(f.State)))
	}
	lim, off := arg(f.Page.Limit+1), arg(f.Page.Offset)
	rows, err := tx.Query(ctx, `SELECT `+cmdCols+` FROM commands WHERE `+strings.Join(where, " AND ")+
		fmt.Sprintf(` ORDER BY created_at DESC, id LIMIT $%d OFFSET $%d`, lim, off), args...)
	if err != nil {
		return nil, err
	}
	return collectCmds(rows)
}

// pendingForDevice lists authorized commands of a device in request order.
func (repo) pendingForDevice(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, limit int) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM commands WHERE tenant_id=$1 AND device_id=$2 AND state='authorized'
		ORDER BY created_at, id LIMIT $3`, tenant, device, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// latestDispatched finds the command a device result correlates to.
func (repo) latestDispatched(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, since time.Time) (*Command, error) {
	return scanCmd(tx.QueryRow(ctx, `SELECT `+cmdCols+` FROM commands WHERE tenant_id=$1 AND device_id=$2
		AND state IN ('dispatched','acknowledged') AND dispatched_at >= $3
		ORDER BY (state='dispatched') DESC, dispatched_at DESC, id DESC LIMIT 1 FOR UPDATE`, tenant, device, since))
}

type ref struct {
	Tenant, ID, Device uuid.UUID
}

func collectRefs(rows pgx.Rows) ([]ref, error) {
	defer rows.Close()
	var out []ref
	for rows.Next() {
		var r ref
		if err := rows.Scan(&r.Tenant, &r.ID, &r.Device); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// expiredOpen lists open commands past their expiry (system scope).
func (repo) expiredOpen(ctx context.Context, tx pgx.Tx, now time.Time, limit int) ([]ref, error) {
	rows, err := tx.Query(ctx, `SELECT tenant_id, id, device_id FROM commands
		WHERE state IN ('queued','pending_approval','authorized') AND expires_at <= $2
		  AND (lease_until IS NULL OR lease_until < $2) ORDER BY expires_at LIMIT $1`, limit, now)
	if err != nil {
		return nil, err
	}
	return collectRefs(rows)
}

// timedOut lists dispatched commands past their timeout (system scope).
func (repo) timedOut(ctx context.Context, tx pgx.Tx, now time.Time, limit int) ([]ref, error) {
	rows, err := tx.Query(ctx, `SELECT tenant_id, id, device_id FROM commands
		WHERE state = 'dispatched' AND timeout_at <= $2 ORDER BY timeout_at LIMIT $1`, limit, now)
	if err != nil {
		return nil, err
	}
	return collectRefs(rows)
}

// dueAuthorized lists authorized commands whose retry time has come (system scope).
func (repo) dueAuthorized(ctx context.Context, tx pgx.Tx, now time.Time, limit int) ([]ref, error) {
	rows, err := tx.Query(ctx, `SELECT tenant_id, id, device_id FROM commands
		WHERE state = 'authorized' AND (next_attempt_at IS NULL OR next_attempt_at <= $2)
		  AND (lease_until IS NULL OR lease_until < $2) ORDER BY created_at LIMIT $1`, limit, now)
	if err != nil {
		return nil, err
	}
	return collectRefs(rows)
}

// ------------------------------------------------------------ saved commands

const savedCols = `id, legacy_id, tenant_id, description, type, text_channel, attributes, created_at, updated_at`

func scanSaved(row pgx.Row) (*SavedCommand, error) {
	var s SavedCommand
	var attrs []byte
	if err := row.Scan(&s.ID, &s.LegacyID, &s.TenantID, &s.Description, &s.Type, &s.TextChannel, &attrs, &s.CreatedAt, &s.UpdatedAt); err != nil {
		return nil, err
	}
	s.Attributes = map[string]any{}
	if len(attrs) > 0 {
		_ = json.Unmarshal(attrs, &s.Attributes)
	}
	return &s, nil
}

func (repo) getSaved(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*SavedCommand, error) {
	return scanSaved(tx.QueryRow(ctx, `SELECT `+savedCols+` FROM saved_commands WHERE tenant_id=$1 AND id=$2`, tenant, id))
}

func (repo) listSaved(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, visible, restrict []uuid.UUID, limit, offset int) ([]*SavedCommand, error) {
	q := `SELECT ` + savedCols + ` FROM saved_commands WHERE tenant_id=$1 AND ($2::uuid[] IS NULL OR id = ANY($2))
		AND ($3::uuid[] IS NULL OR id = ANY($3)) ORDER BY lower(description), id LIMIT $4 OFFSET $5`
	rows, err := tx.Query(ctx, q, tenant, visible, restrict, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*SavedCommand
	for rows.Next() {
		s, err := scanSaved(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (repo) insertSaved(ctx context.Context, tx pgx.Tx, s *SavedCommand) (*SavedCommand, error) {
	return scanSaved(tx.QueryRow(ctx, `INSERT INTO saved_commands (tenant_id, description, type, text_channel, attributes)
		VALUES ($1,$2,$3,$4,$5) RETURNING `+savedCols, s.TenantID, s.Description, s.Type, s.TextChannel, attrsJSON(s.Attributes)))
}

func (repo) updateSaved(ctx context.Context, tx pgx.Tx, s *SavedCommand) (*SavedCommand, error) {
	return scanSaved(tx.QueryRow(ctx, `UPDATE saved_commands SET description=$3, type=$4, text_channel=$5, attributes=$6,
		updated_at=now() WHERE tenant_id=$1 AND id=$2 RETURNING `+savedCols,
		s.TenantID, s.ID, s.Description, s.Type, s.TextChannel, attrsJSON(s.Attributes)))
}

func (repo) deleteSaved(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM saved_commands WHERE tenant_id=$1 AND id=$2`, tenant, id)
	return tag.RowsAffected() > 0, err
}

func (repo) savedForDevice(ctx context.Context, tx pgx.Tx, tenant, device uuid.UUID, groups []uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT command_id FROM command_devices WHERE tenant_id=$1 AND device_id=$2
		UNION SELECT command_id FROM command_groups WHERE tenant_id=$1 AND group_id = ANY($3)`, tenant, device, groups)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func (repo) link(ctx context.Context, tx pgx.Tx, table, ownerCol string, tenant, owner, cmd uuid.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO `+table+` (tenant_id, `+ownerCol+`, command_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`,
		tenant, owner, cmd)
	return err
}

func (repo) unlink(ctx context.Context, tx pgx.Tx, table, ownerCol string, tenant, owner, cmd uuid.UUID) error {
	_, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE tenant_id=$1 AND `+ownerCol+`=$2 AND command_id=$3`, tenant, owner, cmd)
	return err
}

func (repo) linked(ctx context.Context, tx pgx.Tx, table, ownerCol string, tenant, owner uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT command_id FROM `+table+` WHERE tenant_id=$1 AND `+ownerCol+`=$2 ORDER BY command_id`, tenant, owner)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// owners returns owner IDs (devices or groups) linked to the property.
func (repo) owners(ctx context.Context, tx pgx.Tx, table, ownerCol string, tenant, property uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT `+ownerCol+` FROM `+table+` WHERE tenant_id=$1 AND command_id=$2 ORDER BY 1`, tenant, property)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}
