package admin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// recordServerAudit writes a server-level audit entry (tenant_id NULL, only
// visible to server administrators) inside tx.
func recordServerAudit(ctx context.Context, tx pgx.Tx, action, objectType, objectID, outcome string, details map[string]any) error {
	e := audit.FromContext(ctx, action, objectType, objectID)
	e.TenantID = uuid.Nil
	if _, ok := auth.FromContext(ctx); !ok {
		e.ActorType = "system"
	}
	e.Outcome = outcome
	e.Details = details
	return audit.Record(ctx, tx, e)
}

// serverAudit records a server-level entry in its own transaction.
func serverAudit(ctx context.Context, db *database.DB, action, objectType, objectID, outcome string, details map[string]any) error {
	if db == nil {
		return nil
	}
	ctx = context.WithoutCancel(ctx)
	return db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		return recordServerAudit(ctx, tx, action, objectType, objectID, outcome, details)
	})
}

// AuditEntry is one audit_log row.
type AuditEntry struct {
	ID         int64      `json:"id"`
	TenantID   *uuid.UUID `json:"tenantId"`
	OccurredAt time.Time  `json:"occurredAt"`
	ActorType  string     `json:"actorType"`
	ActorID    *uuid.UUID `json:"actorId,omitempty"`
	ActorEmail string     `json:"actorEmail,omitempty"`
	// ActorName is a display name for non-user actors: the share name for
	// actorType "share" when its share.create entry recorded one.
	ActorName string `json:"actorName,omitempty"`
	// ActorOwnerID/ActorOwnerEmail identify the user who created a share
	// link (actorType "share"), resolved from its share.create entry.
	ActorOwnerID    *uuid.UUID     `json:"actorOwnerId,omitempty"`
	ActorOwnerEmail string         `json:"actorOwnerEmail,omitempty"`
	Action          string         `json:"action"`
	ObjectType      string         `json:"objectType"`
	ObjectID        string         `json:"objectId"`
	Outcome         string         `json:"outcome"`
	IP              *string        `json:"ip,omitempty"`
	RequestID       *string        `json:"requestId,omitempty"`
	Details         map[string]any `json:"details"`
}

// AuditQuery filters the audit log.
type AuditQuery struct {
	From, To   time.Time
	Action     string // exact, or prefix when it ends with "*"
	ActorID    *uuid.UUID
	ObjectType string
	ObjectID   string
	Outcome    string
	TenantID   *uuid.UUID // server administrators only
	// Limit is the page size (default 100). BeforeID is the keyset cursor:
	// only entries with id < BeforeID are returned (0 = newest page).
	Limit    int
	BeforeID int64
}

// auditCursorPrefix versions the opaque audit cursor.
const auditCursorPrefix = "a1:"

// EncodeAuditCursor returns the opaque nextCursor for "entries older than id".
func EncodeAuditCursor(id int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(auditCursorPrefix + strconv.FormatInt(id, 10)))
}

// ParseAuditCursor decodes a cursor produced by EncodeAuditCursor ("" = first page).
func ParseAuditCursor(c string) (int64, error) {
	if c == "" {
		return 0, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil || !strings.HasPrefix(string(b), auditCursorPrefix) {
		return 0, httpx.Invalid("cursor", "invalid cursor")
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(string(b), auditCursorPrefix), 10, 64)
	if err != nil || id <= 0 {
		return 0, httpx.Invalid("cursor", "invalid cursor")
	}
	return id, nil
}

// AuditService implements the audit log query of TC-26-006.
//
// Semantics follow Traccar v6.17.0 (Apache-2.0)
// src/main/java/org/traccar/api/resource/AuditResource.java@45ae7321
// (admin-only, time range, actor email enrichment) extended with tenant
// scoping: tenant administrators see only their tenant's rows (enforced by
// RLS and an explicit tenant filter), server administrators see all rows
// including server-level entries.
type AuditService struct {
	db    *database.DB
	users contracts.UserDirectory
}

// MaxAuditRange bounds audit queries.
const MaxAuditRange = 366 * 24 * time.Hour

// Query returns one page of entries ordered newest first (by id, which is
// monotonic with insertion). Pagination is keyset-based on id, so rows
// inserted while a client pages never cause duplicates or skipped entries.
func (s *AuditService) Query(ctx context.Context, q AuditQuery) ([]AuditEntry, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	system := p.ServerAdmin && !p.Readonly
	if !system {
		if _, err := auth.RequireAdmin(ctx); err != nil {
			return nil, "", err
		}
	}
	var v httpx.Validation
	v.Check(!q.From.IsZero() && !q.To.IsZero() && q.To.After(q.From), "to", "must be after from")
	v.Check(q.To.Sub(q.From) <= MaxAuditRange, "to", "range exceeds 366 days")
	switch q.Outcome {
	case "", audit.Success, audit.Denied, audit.Failure:
	default:
		v.Add("outcome", "must be success|denied|failure")
	}
	v.Check(len(q.Action) <= 128 && len(q.ObjectType) <= 64 && len(q.ObjectID) <= 128, "action", "filter too long")
	v.Check(q.BeforeID >= 0, "cursor", "invalid cursor")
	if err := v.Err(); err != nil {
		return nil, "", err
	}
	if q.Limit <= 0 {
		q.Limit = 100
	}
	if q.Limit > 1000 {
		q.Limit = 1000
	}

	conds := []string{"occurred_at >= $1", "occurred_at < $2"}
	args := []any{q.From, q.To}
	add := func(cond string, val any) {
		args = append(args, val)
		conds = append(conds, fmt.Sprintf(cond, len(args)))
	}
	scope := database.System()
	if !system {
		scope = p.Scope()
		add("tenant_id = $%d", p.TenantID)
		if q.TenantID != nil && *q.TenantID != p.TenantID {
			return []AuditEntry{}, "", nil
		}
	} else if q.TenantID != nil {
		add("tenant_id = $%d", *q.TenantID)
	}
	if q.Action != "" {
		if strings.HasSuffix(q.Action, "*") {
			add("action LIKE $%d ESCAPE '\\'", likeEscape(strings.TrimSuffix(q.Action, "*"))+"%")
		} else {
			add("action = $%d", q.Action)
		}
	}
	if q.ActorID != nil {
		add("actor_id = $%d", *q.ActorID)
	}
	if q.ObjectType != "" {
		add("object_type = $%d", q.ObjectType)
	}
	if q.ObjectID != "" {
		add("object_id = $%d", q.ObjectID)
	}
	if q.Outcome != "" {
		add("outcome = $%d", q.Outcome)
	}
	if q.BeforeID > 0 {
		add("id < $%d", q.BeforeID)
	}
	args = append(args, q.Limit+1)
	sql := `SELECT id, tenant_id, occurred_at, actor_type, actor_id, action, object_type, object_id, outcome, ip, request_id, details
		FROM audit_log WHERE ` + strings.Join(conds, " AND ") +
		fmt.Sprintf(` ORDER BY id DESC LIMIT $%d`, len(args))

	var out []AuditEntry
	err = s.db.ReadTx(ctx, scope, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, sql, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e AuditEntry
			var details []byte
			if err := rows.Scan(&e.ID, &e.TenantID, &e.OccurredAt, &e.ActorType, &e.ActorID, &e.Action, &e.ObjectType,
				&e.ObjectID, &e.Outcome, &e.IP, &e.RequestID, &details); err != nil {
				return err
			}
			e.Details = map[string]any{}
			_ = json.Unmarshal(details, &e.Details)
			out = append(out, e)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > q.Limit {
		out = out[:q.Limit]
		next = EncodeAuditCursor(out[len(out)-1].ID)
	}
	if err := s.enrichShares(ctx, scope, out); err != nil {
		return nil, "", err
	}
	s.enrich(ctx, out)
	if out == nil {
		out = []AuditEntry{}
	}
	return out, next, nil
}

// enrich adds actor e-mail addresses (upstream Action.userEmail).
func (s *AuditService) enrich(ctx context.Context, items []AuditEntry) {
	if s.users == nil {
		return
	}
	cache := map[[2]uuid.UUID]string{}
	for i := range items {
		e := &items[i]
		if e.ActorID == nil || e.TenantID == nil || (e.ActorType != "user" && e.ActorType != "token") {
			continue
		}
		k := [2]uuid.UUID{*e.TenantID, *e.ActorID}
		email, ok := cache[k]
		if !ok {
			if u, err := s.users.GetUser(ctx, *e.TenantID, *e.ActorID); err == nil {
				email = u.Email
			}
			cache[k] = email
		}
		e.ActorEmail = email
	}
}

// enrichShares labels share-link actors (actorType "share", e.g.
// share.access) from the share's own share.create audit entry: its creator
// (actorOwnerId/actorOwnerEmail) and, when recorded, its name. Only the
// audit log is read; the shares table belongs to the sharing module.
func (s *AuditService) enrichShares(ctx context.Context, scope database.Scope, items []AuditEntry) error {
	var tenants []uuid.UUID
	var ids []string
	seen := map[[2]string]bool{}
	for _, e := range items {
		if e.ActorType != "share" || e.ActorID == nil || e.TenantID == nil {
			continue
		}
		k := [2]string{e.TenantID.String(), e.ActorID.String()}
		if seen[k] {
			continue
		}
		seen[k] = true
		tenants = append(tenants, *e.TenantID)
		ids = append(ids, e.ActorID.String())
	}
	if len(ids) == 0 {
		return nil
	}
	type origin struct {
		owner *uuid.UUID
		name  string
	}
	found := map[[2]string]origin{}
	err := s.db.ReadTx(ctx, scope, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT ON (a.tenant_id, a.object_id) a.tenant_id, a.object_id, a.actor_id,
				COALESCE(a.details->>'name', '')
			FROM audit_log a JOIN unnest($1::uuid[], $2::text[]) AS k(tenant_id, object_id)
				ON a.tenant_id = k.tenant_id AND a.object_id = k.object_id
			WHERE a.object_type = 'share' AND a.action = 'share.create'
			ORDER BY a.tenant_id, a.object_id, a.id`, tenants, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var tenant uuid.UUID
			var id, name string
			var owner *uuid.UUID
			if err := rows.Scan(&tenant, &id, &owner, &name); err != nil {
				return err
			}
			found[[2]string{tenant.String(), id}] = origin{owner: owner, name: name}
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	emails := map[[2]uuid.UUID]string{}
	for i := range items {
		e := &items[i]
		if e.ActorType != "share" || e.ActorID == nil || e.TenantID == nil {
			continue
		}
		o, ok := found[[2]string{e.TenantID.String(), e.ActorID.String()}]
		if !ok {
			continue
		}
		e.ActorName = o.name
		if o.owner == nil || *o.owner == uuid.Nil {
			continue
		}
		e.ActorOwnerID = o.owner
		if s.users == nil {
			continue
		}
		k := [2]uuid.UUID{*e.TenantID, *o.owner}
		email, cached := emails[k]
		if !cached {
			if u, err := s.users.GetUser(ctx, *e.TenantID, *o.owner); err == nil {
				email = u.Email
			}
			emails[k] = email
		}
		e.ActorOwnerEmail = email
	}
	return nil
}

func likeEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}
