package notifications

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// repo holds the SQL for notifications. Every statement filters tenant_id
// explicitly in addition to RLS (system-scope scans select tenant_id).
type repo struct{}

const nCols = `id, legacy_id, tenant_id, type, always, description, calendar_id, channels, command_id, attributes, created_at, updated_at`

func scanN(row pgx.Row) (*Notification, error) {
	var n Notification
	var attrs []byte
	if err := row.Scan(&n.ID, &n.LegacyID, &n.TenantID, &n.Type, &n.Always, &n.Description, &n.CalendarID, &n.Channels,
		&n.CommandID, &attrs, &n.CreatedAt, &n.UpdatedAt); err != nil {
		return nil, err
	}
	n.Attributes = map[string]any{}
	if len(attrs) > 0 {
		_ = json.Unmarshal(attrs, &n.Attributes)
	}
	return &n, nil
}

func collectN(rows pgx.Rows) ([]*Notification, error) {
	defer rows.Close()
	var out []*Notification
	for rows.Next() {
		n, err := scanN(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func jsonb(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func (repo) get(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*Notification, error) {
	return scanN(tx.QueryRow(ctx, `SELECT `+nCols+` FROM notifications WHERE tenant_id=$1 AND id=$2`, tenant, id))
}

func (repo) list(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, visible []uuid.UUID, limit, offset int) ([]*Notification, error) {
	rows, err := tx.Query(ctx, `SELECT `+nCols+` FROM notifications WHERE tenant_id=$1 AND ($2::uuid[] IS NULL OR id = ANY($2))
		ORDER BY type, description, id LIMIT $3 OFFSET $4`, tenant, visible, limit, offset)
	if err != nil {
		return nil, err
	}
	return collectN(rows)
}

// matching returns rules of the event type that apply to the device:
// always-rules, direct device links and links to the device's groups.
func (repo) matching(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, typ string, device uuid.UUID, groups []uuid.UUID) ([]*Notification, error) {
	rows, err := tx.Query(ctx, `SELECT `+nCols+` FROM notifications n WHERE n.tenant_id=$1 AND n.type=$2 AND (n.always
		OR EXISTS (SELECT 1 FROM notification_devices d WHERE d.tenant_id=n.tenant_id AND d.notification_id=n.id AND d.device_id=$3)
		OR EXISTS (SELECT 1 FROM notification_groups g WHERE g.tenant_id=n.tenant_id AND g.notification_id=n.id AND g.group_id = ANY($4)))
		ORDER BY n.id`, tenant, typ, device, groups)
	if err != nil {
		return nil, err
	}
	return collectN(rows)
}

func (repo) insert(ctx context.Context, tx pgx.Tx, n *Notification) (*Notification, error) {
	return scanN(tx.QueryRow(ctx, `INSERT INTO notifications (tenant_id, type, always, description, calendar_id, channels, command_id, attributes)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING `+nCols, n.TenantID, n.Type, n.Always, n.Description, n.CalendarID, n.Channels,
		n.CommandID, jsonb(n.Attributes)))
}

func (repo) update(ctx context.Context, tx pgx.Tx, n *Notification) (*Notification, error) {
	return scanN(tx.QueryRow(ctx, `UPDATE notifications SET type=$3, always=$4, description=$5, calendar_id=$6, channels=$7,
		command_id=$8, attributes=$9, updated_at=now() WHERE tenant_id=$1 AND id=$2 RETURNING `+nCols,
		n.TenantID, n.ID, n.Type, n.Always, n.Description, n.CalendarID, n.Channels, n.CommandID, jsonb(n.Attributes)))
}

func (repo) delete(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM notifications WHERE tenant_id=$1 AND id=$2`, tenant, id)
	return tag.RowsAffected() > 0, err
}

func (repo) link(ctx context.Context, tx pgx.Tx, table, ownerCol string, tenant, owner, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO `+table+` (tenant_id, `+ownerCol+`, notification_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`,
		tenant, owner, id)
	return err
}

func (repo) unlink(ctx context.Context, tx pgx.Tx, table, ownerCol string, tenant, owner, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE tenant_id=$1 AND `+ownerCol+`=$2 AND notification_id=$3`, tenant, owner, id)
	return err
}

func (repo) linked(ctx context.Context, tx pgx.Tx, table, ownerCol string, tenant, owner uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT notification_id FROM `+table+` WHERE tenant_id=$1 AND `+ownerCol+`=$2 ORDER BY notification_id`, tenant, owner)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// ------------------------------------------------------------ templates

func (repo) template(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, typ, lang string) (*TemplateInput, time.Time, error) {
	var in TemplateInput
	var updated time.Time
	err := tx.QueryRow(ctx, `SELECT subject, digest, body, updated_at FROM notification_templates
		WHERE tenant_id=$1 AND type=$2 AND language=$3`, tenant, typ, lang).Scan(&in.Subject, &in.Digest, &in.Body, &updated)
	if err != nil {
		return nil, time.Time{}, err
	}
	return &in, updated, nil
}

type templateRow struct {
	Type      string    `json:"type"`
	Language  string    `json:"language"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (repo) templates(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) ([]templateRow, error) {
	rows, err := tx.Query(ctx, `SELECT type, language, updated_at FROM notification_templates WHERE tenant_id=$1 ORDER BY type, language`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []templateRow{}
	for rows.Next() {
		var r templateRow
		if err := rows.Scan(&r.Type, &r.Language, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (repo) putTemplate(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, typ, lang string, in TemplateInput, by *uuid.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO notification_templates (tenant_id, type, language, subject, digest, body, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (tenant_id, type, language) DO UPDATE SET subject=EXCLUDED.subject,
		digest=EXCLUDED.digest, body=EXCLUDED.body, updated_by=EXCLUDED.updated_by, updated_at=clock_timestamp()`,
		tenant, typ, lang, in.Subject, in.Digest, in.Body, by)
	return err
}

func (repo) deleteTemplate(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, typ, lang string) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM notification_templates WHERE tenant_id=$1 AND type=$2 AND language=$3`, tenant, typ, lang)
	return tag.RowsAffected() > 0, err
}

// ------------------------------------------------------------ deliveries

const dCols = `id, tenant_id, notification_id, event_id, event_type, device_id, user_id, channel, recipient, status, attempts,
	max_attempts, next_attempt_at, last_error, response_status, payload, created_at, updated_at, sent_at`

func scanD(row pgx.Row) (*Delivery, error) {
	var d Delivery
	var p []byte
	if err := row.Scan(&d.ID, &d.tenant, &d.NotificationID, &d.EventID, &d.EventType, &d.DeviceID, &d.UserID, &d.Channel,
		&d.Recipient, &d.Status, &d.Attempts, &d.MaxAttempts, &d.NextAttemptAt, &d.LastError, &d.ResponseStatus, &p,
		&d.CreatedAt, &d.UpdatedAt, &d.SentAt); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(p, &d.payload)
	d.Subject = d.payload.Subject
	return &d, nil
}

func collectD(rows pgx.Rows) ([]*Delivery, error) {
	defer rows.Close()
	var out []*Delivery
	for rows.Next() {
		d, err := scanD(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

type newDelivery struct {
	DedupeKey      string
	NotificationID *uuid.UUID
	EventID        *uuid.UUID
	EventType      string
	DeviceID       *uuid.UUID
	UserID         *uuid.UUID
	Channel        string
	Recipient      string
	Payload        payload
}

// insertDelivery creates a queued delivery leased until leaseUntil (the
// creator sends it right away; the retry job takes over after the lease).
// Existing rows (replayed events) return nil.
func (repo) insertDelivery(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, nd newDelivery, maxAttempts int, leaseUntil time.Time) (*Delivery, error) {
	d, err := scanD(tx.QueryRow(ctx, `INSERT INTO notification_deliveries (tenant_id, dedupe_key, notification_id, event_id,
		event_type, device_id, user_id, channel, recipient, max_attempts, next_attempt_at, payload)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) ON CONFLICT (tenant_id, dedupe_key) DO NOTHING RETURNING `+dCols,
		tenant, nd.DedupeKey, nd.NotificationID, nd.EventID, nd.EventType, nd.DeviceID, nd.UserID, nd.Channel, nd.Recipient,
		maxAttempts, leaseUntil, jsonb(nd.Payload)))
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return d, err
}

// claimDue leases due deliveries across tenants (system scope).
func (repo) claimDue(ctx context.Context, tx pgx.Tx, now, leaseUntil time.Time, limit int) ([]*Delivery, error) {
	rows, err := tx.Query(ctx, `UPDATE notification_deliveries d SET next_attempt_at=$2, updated_at=now()
		FROM (SELECT tenant_id, id FROM notification_deliveries WHERE status IN ('queued','failed') AND next_attempt_at <= $1
		      ORDER BY next_attempt_at LIMIT $3 FOR UPDATE SKIP LOCKED) c
		WHERE d.tenant_id=c.tenant_id AND d.id=c.id RETURNING `+prefixed("d", dCols), now, leaseUntil, limit)
	if err != nil {
		return nil, err
	}
	return collectD(rows)
}

func prefixed(alias, cols string) string {
	parts := strings.Split(cols, ",")
	for i, p := range parts {
		parts[i] = alias + "." + strings.TrimSpace(p)
	}
	return strings.Join(parts, ", ")
}

func (repo) finishDelivery(ctx context.Context, tx pgx.Tx, d *Delivery) error {
	_, err := tx.Exec(ctx, `UPDATE notification_deliveries SET status=$3, attempts=$4, next_attempt_at=$5, last_error=$6,
		response_status=$7, sent_at=$8, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		d.tenant, d.ID, d.Status, d.Attempts, d.NextAttemptAt, d.LastError, d.ResponseStatus, d.SentAt)
	return err
}

func (repo) deliveries(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, user *uuid.UUID, f DeliveryFilter) ([]*Delivery, error) {
	where := []string{"tenant_id=$1"}
	args := []any{tenant}
	arg := func(v any) int { args = append(args, v); return len(args) }
	if user != nil {
		where = append(where, fmt.Sprintf("user_id=$%d", arg(*user)))
	}
	if f.NotificationID != nil {
		where = append(where, fmt.Sprintf("notification_id=$%d", arg(*f.NotificationID)))
	}
	if f.EventID != nil {
		where = append(where, fmt.Sprintf("event_id=$%d", arg(*f.EventID)))
	}
	if f.Status != "" {
		where = append(where, fmt.Sprintf("status=$%d", arg(f.Status)))
	}
	if f.Channel != "" {
		where = append(where, fmt.Sprintf("channel=$%d", arg(f.Channel)))
	}
	lim, off := arg(f.Page.Limit+1), arg(f.Page.Offset)
	rows, err := tx.Query(ctx, `SELECT `+dCols+` FROM notification_deliveries WHERE `+strings.Join(where, " AND ")+
		fmt.Sprintf(` ORDER BY created_at DESC, id LIMIT $%d OFFSET $%d`, lim, off), args...)
	if err != nil {
		return nil, err
	}
	return collectD(rows)
}

func (repo) purge(ctx context.Context, tx pgx.Tx, before time.Time) (int64, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM notification_deliveries WHERE status IN ('sent','dead') AND updated_at < $1`, before)
	return tag.RowsAffected(), err
}

// ------------------------------------------------------------ push subscriptions

func (repo) upsertSubscription(ctx context.Context, tx pgx.Tx, tenant, user uuid.UUID, in SubscribeInput, ua string) (*PushSubscription, error) {
	var s PushSubscription
	err := tx.QueryRow(ctx, `INSERT INTO push_subscriptions (tenant_id, user_id, endpoint, p256dh, auth, user_agent)
		VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (tenant_id, endpoint) DO UPDATE SET user_id=EXCLUDED.user_id,
		p256dh=EXCLUDED.p256dh, auth=EXCLUDED.auth, user_agent=EXCLUDED.user_agent
		RETURNING id, user_id, endpoint, p256dh, auth, user_agent, created_at`,
		tenant, user, in.Endpoint, in.Keys.P256dh, in.Keys.Auth, ua).
		Scan(&s.ID, &s.UserID, &s.Endpoint, &s.P256dh, &s.Auth, &s.UserAgent, &s.CreatedAt)
	return &s, err
}

func (repo) deleteSubscription(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, user *uuid.UUID, endpoint string, id *uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM push_subscriptions WHERE tenant_id=$1 AND ($2::uuid IS NULL OR user_id=$2)
		AND ($3 = '' OR endpoint=$3) AND ($4::uuid IS NULL OR id=$4)`, tenant, user, endpoint, id)
	return tag.RowsAffected() > 0, err
}

func (repo) subscriptions(ctx context.Context, tx pgx.Tx, tenant, user uuid.UUID) ([]PushSubscription, error) {
	rows, err := tx.Query(ctx, `SELECT id, user_id, endpoint, p256dh, auth, user_agent, created_at FROM push_subscriptions
		WHERE tenant_id=$1 AND user_id=$2 ORDER BY created_at LIMIT 20`, tenant, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PushSubscription
	for rows.Next() {
		var s PushSubscription
		if err := rows.Scan(&s.ID, &s.UserID, &s.Endpoint, &s.P256dh, &s.Auth, &s.UserAgent, &s.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (repo) subscription(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*PushSubscription, error) {
	var s PushSubscription
	err := tx.QueryRow(ctx, `SELECT id, user_id, endpoint, p256dh, auth, user_agent, created_at FROM push_subscriptions
		WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&s.ID, &s.UserID, &s.Endpoint, &s.P256dh, &s.Auth, &s.UserAgent, &s.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// owners returns owner IDs (devices or groups) linked to the property.
func (repo) owners(ctx context.Context, tx pgx.Tx, table, ownerCol string, tenant, property uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT `+ownerCol+` FROM `+table+` WHERE tenant_id=$1 AND notification_id=$2 ORDER BY 1`, tenant, property)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}
