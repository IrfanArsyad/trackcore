package gateway

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/database"
	gw "trackcore/internal/gateway"
	"trackcore/internal/gateway/session"
)

// repo persists the module's server-level tables. Every statement runs in
// system scope: the tables are not tenant-owned and are only reachable
// through server-administrator endpoints or the gateway runtime.
type repo struct{ db *database.DB }

var (
	_ session.UnknownStore = repo{}
	_ session.CaptureStore = repo{}
)

// ---------------------------------------------------------------- overrides

func (r repo) overrides(ctx context.Context) (map[string]gw.Override, error) {
	out := map[string]gw.Override{}
	err := r.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT protocol, enabled, port, transports FROM gateway_protocol_overrides`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var o gw.Override
			if err := rows.Scan(&id, &o.Enabled, &o.Port, &o.Transports); err != nil {
				return err
			}
			out[id] = o
		}
		return rows.Err()
	})
	return out, err
}

func (r repo) upsertOverride(ctx context.Context, tx pgx.Tx, id string, o gw.Override, by uuid.UUID) error {
	var actor any
	if by != uuid.Nil {
		actor = by
	}
	t := o.Transports
	if t == nil {
		t = []string{}
	}
	_, err := tx.Exec(ctx, `INSERT INTO gateway_protocol_overrides (protocol, enabled, port, transports, updated_by)
		VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (protocol) DO UPDATE SET enabled=EXCLUDED.enabled, port=EXCLUDED.port,
		  transports=EXCLUDED.transports, updated_by=EXCLUDED.updated_by, updated_at=now()`, id, o.Enabled, o.Port, t, actor)
	return err
}

// ---------------------------------------------------------------- unknown devices

// RecordUnknown implements session.UnknownStore.
func (r repo) RecordUnknown(ctx context.Context, a session.UnknownAttempt) error {
	remote := a.Remote
	if len(remote) > 128 {
		remote = remote[:128]
	}
	uid := a.UniqueID
	if len(uid) > 128 {
		uid = uid[:128]
	}
	return r.db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO unknown_devices (unique_id, protocol, remote, first_seen, last_seen, count, quarantined_until)
			VALUES ($1,$2,$3,$4,$4,1,$5)
			ON CONFLICT (unique_id, protocol) DO UPDATE SET remote=EXCLUDED.remote, last_seen=EXCLUDED.last_seen,
			  count=unknown_devices.count+1,
			  quarantined_until=COALESCE(EXCLUDED.quarantined_until, unknown_devices.quarantined_until)`,
			uid, a.Protocol, remote, a.At, a.QuarantinedUntil)
		return err
	})
}

// UnknownDevice is one unknown_devices row.
type UnknownDevice struct {
	UniqueID         string     `json:"uniqueId"`
	Protocol         string     `json:"protocol"`
	Remote           string     `json:"remote"`
	FirstSeen        time.Time  `json:"firstSeen"`
	LastSeen         time.Time  `json:"lastSeen"`
	Count            int64      `json:"count"`
	QuarantinedUntil *time.Time `json:"quarantinedUntil,omitempty"`
	Quarantined      bool       `json:"quarantined"`
}

func (r repo) listUnknown(ctx context.Context, protocolID, uniqueID string, limit, offset int) ([]UnknownDevice, error) {
	var out []UnknownDevice
	err := r.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT unique_id, protocol, remote, first_seen, last_seen, count, quarantined_until,
			  coalesce(quarantined_until > now(), false)
			FROM unknown_devices WHERE ($1 = '' OR protocol = $1) AND ($4 = '' OR unique_id = $4)
			ORDER BY last_seen DESC, unique_id, protocol LIMIT $2 OFFSET $3`, protocolID, limit, offset, uniqueID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var u UnknownDevice
			if err := rows.Scan(&u.UniqueID, &u.Protocol, &u.Remote, &u.FirstSeen, &u.LastSeen, &u.Count, &u.QuarantinedUntil, &u.Quarantined); err != nil {
				return err
			}
			out = append(out, u)
		}
		return rows.Err()
	})
	return out, err
}

// unknownProtocol returns the most recently seen protocol for an identifier.
func (r repo) unknownProtocol(ctx context.Context, uid string) (string, bool, error) {
	var p string
	err := r.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT protocol FROM unknown_devices WHERE unique_id=$1 ORDER BY last_seen DESC LIMIT 1`, uid).Scan(&p)
	})
	if database.IsNoRows(err) {
		return "", false, nil
	}
	return p, err == nil, err
}

func (r repo) deleteUnknown(ctx context.Context, tx pgx.Tx, uid string) (int64, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM unknown_devices WHERE unique_id=$1`, uid)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// ---------------------------------------------------------------- captures

// SaveCaptures implements session.CaptureStore (one COPY per batch).
func (r repo) SaveCaptures(ctx context.Context, ps []session.Packet) error {
	if len(ps) == 0 {
		return nil
	}
	rows := make([][]any, 0, len(ps))
	for _, p := range ps {
		note := p.Note
		if len(note) > 256 {
			note = note[:256]
		}
		remote, uid := p.Remote, p.UniqueID
		if len(remote) > 128 {
			remote = remote[:128]
		}
		if len(uid) > 128 {
			uid = uid[:128]
		}
		data := p.Data
		if len(data) > 65536 {
			data = data[:65536]
		}
		t := p.Time
		if t.IsZero() {
			t = time.Now().UTC()
		}
		rows = append(rows, []any{t, p.Protocol, p.Transport, p.Direction, remote, uid, p.Length, data, p.Truncated, note})
	}
	return r.db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		_, err := tx.CopyFrom(ctx, pgx.Identifier{"packet_captures"},
			[]string{"captured_at", "protocol", "transport", "direction", "remote", "unique_id", "length", "payload", "truncated", "note"},
			pgx.CopyFromRows(rows))
		return err
	})
}

// PacketFilter selects persisted packets.
type PacketFilter struct {
	Protocol string
	UniqueID string
	BeforeID int64
	Limit    int
}

func (r repo) listPackets(ctx context.Context, f PacketFilter) ([]session.Packet, error) {
	var out []session.Packet
	err := r.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, captured_at, protocol, transport, direction, remote, unique_id, length, payload, truncated, note
			FROM packet_captures
			WHERE ($1 = '' OR protocol = $1) AND ($2 = '' OR unique_id = $2) AND ($3 = 0 OR id < $3)
			ORDER BY id DESC LIMIT $4`, f.Protocol, f.UniqueID, f.BeforeID, f.Limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p session.Packet
			if err := rows.Scan(&p.ID, &p.Time, &p.Protocol, &p.Transport, &p.Direction, &p.Remote, &p.UniqueID, &p.Length,
				&p.Data, &p.Truncated, &p.Note); err != nil {
				return err
			}
			out = append(out, p)
		}
		return rows.Err()
	})
	return out, err
}

// purge deletes captures older than before (batched) and unknown-device
// rows not seen since unknownBefore. It returns the deleted row counts.
func (r repo) purge(ctx context.Context, before, unknownBefore time.Time) (int64, int64, error) {
	var captures, unknown int64
	for {
		var n int64
		err := r.db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `DELETE FROM packet_captures WHERE id IN (
				SELECT id FROM packet_captures WHERE captured_at < $1 ORDER BY captured_at LIMIT 10000)`, before)
			n = tag.RowsAffected()
			return err
		})
		if err != nil {
			return captures, unknown, fmt.Errorf("purge captures: %w", err)
		}
		captures += n
		if n < 10000 || ctx.Err() != nil {
			break
		}
	}
	err := r.db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM unknown_devices WHERE last_seen < $1
			AND (quarantined_until IS NULL OR quarantined_until < now())`, unknownBefore)
		unknown = tag.RowsAffected()
		return err
	})
	return captures, unknown, err
}
