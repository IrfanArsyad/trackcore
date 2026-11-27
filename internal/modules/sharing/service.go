package sharing

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"log/slog"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// Deps are the constructor dependencies of the sharing service.
type Deps struct {
	DB           *database.DB
	DeviceAccess auth.DeviceAccess
	Devices      contracts.DeviceDirectory
	Positions    contracts.PositionReader
	// Users (optional) re-checks the creator at access time: shares of
	// disabled/deleted users stop working and devices the creator can no
	// longer see are not exposed.
	Users contracts.UserDirectory
	// Access (optional) authorises group shares: the creator must see the
	// group (directly linked or through an ancestor). Without it only
	// tenant admins may share groups.
	Access    auth.Access
	Config    config.SharingConfig
	PublicURL string // server.publicUrl, used to build share links
	Log       *slog.Logger
	Now       func() time.Time
}

// Service implements share management and the public share view.
type Service struct {
	d       Deps
	ipLim   *httpx.KeyedLimiter
	tokLim  *httpx.KeyedLimiter
	enabled bool
}

// Limits.
const (
	MaxDevicesPerShare = 100
	MaxGroupsPerShare  = 20
	tokenBytes         = 32
	tokenLen           = 43 // base64url(32 bytes) without padding
	purgeAfter         = 90 * 24 * time.Hour
)

// NewService constructs the service.
func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.Config.DefaultTTL.Duration <= 0 {
		d.Config.DefaultTTL.Duration = 24 * time.Hour
	}
	if d.Config.MaxTTL.Duration <= 0 {
		d.Config.MaxTTL.Duration = 30 * 24 * time.Hour
	}
	if d.Config.DefaultTTL.Duration > d.Config.MaxTTL.Duration {
		d.Config.DefaultTTL.Duration = d.Config.MaxTTL.Duration
	}
	rps := d.Config.RateLimit
	if rps <= 0 {
		rps = 2
	}
	burst := int(math.Ceil(rps * 5))
	return &Service{d: d, enabled: d.Config.Enabled,
		ipLim:  httpx.NewKeyedLimiter(rps, burst, 100000, 10*time.Minute),
		tokLim: httpx.NewKeyedLimiter(rps, burst, 100000, 10*time.Minute)}
}

// Share is the management view of a share (the token is never returned again).
type Share struct {
	ID           uuid.UUID   `json:"id"`
	Name         string      `json:"name"`
	DeviceIDs    []uuid.UUID `json:"deviceIds"`
	GroupIDs     []uuid.UUID `json:"groupIds"`
	CreatedBy    uuid.UUID   `json:"createdBy"`
	CreatedAt    time.Time   `json:"createdAt"`
	ExpiresAt    time.Time   `json:"expiresAt"`
	RevokedAt    *time.Time  `json:"revokedAt,omitempty"`
	LastAccessAt *time.Time  `json:"lastAccessAt,omitempty"`
	AccessCount  int64       `json:"accessCount"`
	Status       string      `json:"status"` // active|expired|revoked
}

// CreatedShare is returned once by POST /shares.
type CreatedShare struct {
	Share
	Token string `json:"token"`
	URL   string `json:"url,omitempty"`
}

// CreateInput is the POST /shares body. ExpiresAt defaults to now +
// sharing.defaultTtl and must not exceed now + sharing.maxTtl.
type CreateInput struct {
	Name      string      `json:"name"`
	DeviceIDs []uuid.UUID `json:"deviceIds"`
	// GroupIDs shares groups (upstream POST /api/share/group); devices of the
	// groups and nested subgroups are resolved at access time.
	GroupIDs  []uuid.UUID `json:"groupIds"`
	ExpiresAt *time.Time  `json:"expiresAt"`
}

// AccessEntry is one row of GET /shares/{id}/access-log.
type AccessEntry struct {
	ID         int64     `json:"id"`
	AccessedAt time.Time `json:"accessedAt"`
	IP         string    `json:"ip"`
	UserAgent  string    `json:"userAgent"`
	Outcome    string    `json:"outcome"`
}

// PublicDevice is the minimal public view of one shared device.
type PublicDevice struct {
	Name      string     `json:"name"`
	Latitude  *float64   `json:"latitude"`
	Longitude *float64   `json:"longitude"`
	Speed     *float64   `json:"speed"`  // m/s
	Course    *float64   `json:"course"` // degrees
	FixTime   *time.Time `json:"fixTime"`
	Status    string     `json:"status"`
}

// errNotFound is the single constant response for unknown, expired,
// revoked or disabled shares (no oracle for token validity or state).
var errNotFound = httpx.NotFound("share")

func hashToken(tok string) []byte {
	h := sha256.Sum256([]byte(tok))
	return h[:]
}

func newToken() (string, error) {
	b := make([]byte, tokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func validTokenFormat(tok string) bool {
	if len(tok) != tokenLen {
		return false
	}
	b, err := base64.RawURLEncoding.DecodeString(tok)
	return err == nil && len(b) == tokenBytes
}

func status(revoked *time.Time, expires, now time.Time) string {
	switch {
	case revoked != nil:
		return "revoked"
	case !expires.After(now):
		return "expired"
	}
	return "active"
}

// ---------------------------------------------------------------- management (TC-24-001/002/003)

// Create creates a share. Authorization: the principal must be able to
// modify data (viewer and read-only accounts cannot publish locations to
// unauthenticated parties) and must be able to read every shared device.
func (s *Service) Create(ctx context.Context, in CreateInput) (CreatedShare, error) {
	var out CreatedShare
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return out, err
	}
	if !s.enabled {
		return out, httpx.Forbidden("location sharing is disabled")
	}
	var v httpx.Validation
	in.Name = strings.TrimSpace(in.Name)
	v.Check(utf8.RuneCountInString(in.Name) <= 200, "name", "at most 200 characters")
	v.Check(len(in.DeviceIDs)+len(in.GroupIDs) > 0, "deviceIds", "at least one device or group required")
	v.Check(len(in.DeviceIDs) <= MaxDevicesPerShare, "deviceIds", "at most 100 devices")
	v.Check(len(in.GroupIDs) <= MaxGroupsPerShare, "groupIds", "at most 20 groups")
	now := s.d.Now().UTC().Truncate(time.Microsecond)
	expires := now.Add(s.d.Config.DefaultTTL.Duration)
	if in.ExpiresAt != nil {
		expires = in.ExpiresAt.UTC().Truncate(time.Microsecond)
		v.Check(expires.After(now.Add(time.Minute)), "expiresAt", "must be at least one minute in the future")
		v.Check(!expires.After(now.Add(s.d.Config.MaxTTL.Duration)), "expiresAt", "exceeds maximum share lifetime of "+s.d.Config.MaxTTL.Duration.String())
	}
	if err := v.Err(); err != nil {
		return out, err
	}
	uniq := map[uuid.UUID]bool{}
	var ids []uuid.UUID
	for _, id := range in.DeviceIDs {
		if !uniq[id] {
			uniq[id] = true
			ids = append(ids, id)
		}
	}
	visible, all, err := s.d.DeviceAccess.VisibleDevices(ctx, p)
	if err != nil {
		return out, err
	}
	if !all {
		vis := make(map[uuid.UUID]bool, len(visible))
		for _, id := range visible {
			vis[id] = true
		}
		for _, id := range ids {
			if !vis[id] {
				return out, httpx.NotFound("device")
			}
		}
	}
	if len(ids) > 0 {
		infos, err := s.d.Devices.GetMany(ctx, p.TenantID, ids) // tenant-scoped existence
		if err != nil {
			return out, err
		}
		if len(infos) != len(ids) {
			return out, httpx.NotFound("device")
		}
	}
	groups, err := s.authorizeGroups(ctx, p, in.GroupIDs)
	if err != nil {
		return out, err
	}
	if ids == nil {
		ids = []uuid.UUID{}
	}
	tok, err := newToken()
	if err != nil {
		return out, err
	}
	sh := Share{ID: uuid.New(), Name: in.Name, DeviceIDs: ids, GroupIDs: groups, CreatedBy: p.UserID, CreatedAt: now, ExpiresAt: expires, Status: "active"}
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO shares (tenant_id, id, token_hash, name, created_by, created_at, expires_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`, p.TenantID, sh.ID, hashToken(tok), sh.Name, p.UserID, now, expires); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO share_devices (tenant_id, share_id, device_id) SELECT $1, $2, unnest($3::uuid[])`,
			p.TenantID, sh.ID, ids); err != nil {
			return err
		}
		if len(groups) > 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO share_groups (tenant_id, share_id, group_id) SELECT $1, $2, unnest($3::uuid[])`,
				p.TenantID, sh.ID, groups); err != nil {
				return err
			}
		}
		e := audit.FromContext(ctx, "share.create", "share", sh.ID.String())
		// name: the audit view labels share.access actors "share <name> (created by …)"
		e.Details = map[string]any{"name": sh.Name, "deviceIds": ids, "groupIds": groups, "expiresAt": expires}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return out, err
	}
	out = CreatedShare{Share: sh, Token: tok}
	if base := strings.TrimSuffix(s.d.PublicURL, "/"); base != "" {
		out.URL = base + "/share/" + tok
	}
	return out, nil
}

const shareCols = `s.id, s.name, s.created_by, s.created_at, s.expires_at, s.revoked_at, s.last_access_at, s.access_count,
	coalesce((SELECT array_agg(d.device_id ORDER BY d.device_id) FROM share_devices d WHERE d.tenant_id=s.tenant_id AND d.share_id=s.id), '{}'),
	coalesce((SELECT array_agg(g.group_id ORDER BY g.group_id) FROM share_groups g WHERE g.tenant_id=s.tenant_id AND g.share_id=s.id), '{}')`

func (s *Service) scanShare(row pgx.Row, now time.Time) (Share, error) {
	var sh Share
	err := row.Scan(&sh.ID, &sh.Name, &sh.CreatedBy, &sh.CreatedAt, &sh.ExpiresAt, &sh.RevokedAt, &sh.LastAccessAt, &sh.AccessCount, &sh.DeviceIDs, &sh.GroupIDs)
	if err != nil {
		return sh, err
	}
	sh.CreatedAt, sh.ExpiresAt = sh.CreatedAt.UTC(), sh.ExpiresAt.UTC()
	if sh.DeviceIDs == nil {
		sh.DeviceIDs = []uuid.UUID{}
	}
	if sh.GroupIDs == nil {
		sh.GroupIDs = []uuid.UUID{}
	}
	sh.Status = status(sh.RevokedAt, sh.ExpiresAt, now)
	return sh, nil
}

// List returns the principal's own shares; tenant admins see all shares of the tenant.
func (s *Service) List(ctx context.Context, page httpx.Page) ([]Share, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	now := s.d.Now()
	var out []Share
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var rows pgx.Rows
		var err error
		if p.IsAdmin() {
			rows, err = tx.Query(ctx, `SELECT `+shareCols+` FROM shares s WHERE s.tenant_id=$1
				ORDER BY s.created_at DESC, s.id LIMIT $2 OFFSET $3`, p.TenantID, page.Limit+1, page.Offset)
		} else {
			rows, err = tx.Query(ctx, `SELECT `+shareCols+` FROM shares s WHERE s.tenant_id=$1 AND s.created_by=$2
				ORDER BY s.created_at DESC, s.id LIMIT $3 OFFSET $4`, p.TenantID, p.UserID, page.Limit+1, page.Offset)
		}
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			sh, err := s.scanShare(rows, now)
			if err != nil {
				return err
			}
			out = append(out, sh)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, "", err
	}
	next := page.Next(len(out))
	return httpx.Trim(out, page), next, nil
}

// get loads a share visible to the principal (creator or tenant admin).
func (s *Service) get(ctx context.Context, tx pgx.Tx, p *auth.Principal, id uuid.UUID, lock bool) (Share, error) {
	q := `SELECT ` + shareCols + ` FROM shares s WHERE s.tenant_id=$1 AND s.id=$2`
	if lock {
		q += ` FOR UPDATE`
	}
	sh, err := s.scanShare(tx.QueryRow(ctx, q, p.TenantID, id), s.d.Now())
	if database.IsNoRows(err) {
		return sh, httpx.NotFound("share")
	}
	if err != nil {
		return sh, err
	}
	if !p.IsAdmin() && sh.CreatedBy != p.UserID {
		return Share{}, httpx.NotFound("share")
	}
	return sh, nil
}

// Get returns one share.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Share, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return Share{}, err
	}
	var sh Share
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		sh, err = s.get(ctx, tx, p, id, false)
		return err
	})
	return sh, err
}

// Revoke revokes a share immediately (idempotent). Allowed for the
// creator and tenant admins, also on read-only accounts (it only reduces exposure).
func (s *Service) Revoke(ctx context.Context, id uuid.UUID) error {
	p, err := auth.Require(ctx)
	if err != nil {
		return err
	}
	now := s.d.Now()
	return s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		sh, err := s.get(ctx, tx, p, id, true)
		if err != nil {
			return err
		}
		if sh.RevokedAt != nil {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE shares SET revoked_at=$3, revoked_by=$4 WHERE tenant_id=$1 AND id=$2`,
			p.TenantID, id, now, p.UserID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "share.revoke", "share", id.String()))
	})
}

// AccessLog returns the access audit of a share (creator or tenant admin).
func (s *Service) AccessLog(ctx context.Context, id uuid.UUID, page httpx.Page) ([]AccessEntry, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	var out []AccessEntry
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if _, err := s.get(ctx, tx, p, id, false); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, accessed_at, ip, user_agent, outcome FROM share_access_log
			WHERE tenant_id=$1 AND share_id=$2 ORDER BY accessed_at DESC, id DESC LIMIT $3 OFFSET $4`,
			p.TenantID, id, page.Limit+1, page.Offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e AccessEntry
			if err := rows.Scan(&e.ID, &e.AccessedAt, &e.IP, &e.UserAgent, &e.Outcome); err != nil {
				return err
			}
			e.AccessedAt = e.AccessedAt.UTC()
			out = append(out, e)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, "", err
	}
	next := page.Next(len(out))
	return httpx.Trim(out, page), next, nil
}

// ---------------------------------------------------------------- public view (TC-24-004)

// ErrRateLimited is returned when the per-IP or per-token limit is hit.
var ErrRateLimited = httpx.ErrRateLimited

type shareRow struct {
	tenant, id, createdBy uuid.UUID
	expires               time.Time
	revoked               *time.Time
}

// PublicView resolves a token to the minimal live data of the shared
// devices and records the access (access log + audit entry). Unknown,
// malformed, expired and revoked tokens, and disabled sharing, all yield
// the same 404.
func (s *Service) PublicView(ctx context.Context, token, ip, userAgent string) ([]PublicDevice, error) {
	if !s.enabled {
		return nil, errNotFound
	}
	if ip == "" {
		ip = "unknown"
	}
	if !s.ipLim.Allow(ip) {
		return nil, ErrRateLimited
	}
	if !validTokenFormat(token) {
		return nil, errNotFound
	}
	hash := hashToken(token)
	if !s.tokLim.Allow(hex.EncodeToString(hash)) {
		return nil, ErrRateLimited
	}
	var row shareRow
	// token → tenant lookup: internal system scope on the hash only
	err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT tenant_id, id, created_by, expires_at, revoked_at FROM shares WHERE token_hash=$1`, hash).
			Scan(&row.tenant, &row.id, &row.createdBy, &row.expires, &row.revoked)
	})
	if database.IsNoRows(err) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	if len(userAgent) > 256 {
		userAgent = userAgent[:256]
	}
	if !utf8.ValidString(userAgent) {
		userAgent = strings.ToValidUTF8(userAgent, "?")
	}
	if len(ip) > 64 {
		ip = ip[:64]
	}
	now := s.d.Now()
	if st := status(row.revoked, row.expires, now); st != "active" {
		s.recordAccess(ctx, row, ip, userAgent, st)
		return nil, errNotFound
	}
	var devIDs, groupIDs []uuid.UUID
	err = s.d.DB.ReadTx(ctx, database.Tenant(row.tenant), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT device_id FROM share_devices WHERE tenant_id=$1 AND share_id=$2 ORDER BY device_id`, row.tenant, row.id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			devIDs = append(devIDs, id)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		grows, err := tx.Query(ctx, `SELECT group_id FROM share_groups WHERE tenant_id=$1 AND share_id=$2`, row.tenant, row.id)
		if err != nil {
			return err
		}
		defer grows.Close()
		for grows.Next() {
			var id uuid.UUID
			if err := grows.Scan(&id); err != nil {
				return err
			}
			groupIDs = append(groupIDs, id)
		}
		return grows.Err()
	})
	if err != nil {
		return nil, err
	}
	// group shares: expand to current members incl. nested subgroups
	if len(groupIDs) > 0 {
		members, err := s.d.Devices.DevicesInGroups(ctx, row.tenant, groupIDs)
		if err != nil {
			return nil, err
		}
		seen := make(map[uuid.UUID]bool, len(devIDs)+len(members))
		for _, id := range devIDs {
			seen[id] = true
		}
		for _, id := range members {
			if !seen[id] {
				seen[id] = true
				devIDs = append(devIDs, id)
			}
		}
	}
	// object sharing permission: the creator must still exist, be enabled
	// and see the devices (TC-24-001)
	if s.d.Users != nil {
		u, err := s.d.Users.GetUser(ctx, row.tenant, row.createdBy)
		if err != nil || u.Disabled {
			s.recordAccess(ctx, row, ip, userAgent, "creator_inactive")
			return nil, errNotFound
		}
		creator := &auth.Principal{UserID: u.ID, TenantID: row.tenant, Role: auth.Role(u.Role), Method: auth.MethodSystem}
		vis, all, err := s.d.DeviceAccess.VisibleDevices(ctx, creator)
		if err != nil {
			return nil, err
		}
		if !all {
			allowed := map[uuid.UUID]bool{}
			for _, id := range vis {
				allowed[id] = true
			}
			kept := devIDs[:0]
			for _, id := range devIDs {
				if allowed[id] {
					kept = append(kept, id)
				}
			}
			devIDs = kept
		}
	}
	out := []PublicDevice{}
	if len(devIDs) > 0 {
		infos, err := s.d.Devices.GetMany(ctx, row.tenant, devIDs)
		if err != nil {
			return nil, err
		}
		latest, err := s.d.Positions.Latest(ctx, row.tenant, devIDs)
		if err != nil {
			return nil, err
		}
		byDev := map[uuid.UUID]contracts.Position{}
		for _, p := range latest {
			if p.TenantID == row.tenant {
				byDev[p.DeviceID] = p
			}
		}
		for _, d := range infos {
			if d.TenantID != uuid.Nil && d.TenantID != row.tenant {
				continue
			}
			pd := PublicDevice{Name: d.Name, Status: d.Status}
			if pd.Status == "" {
				pd.Status = contracts.StatusUnknown
			}
			if p, ok := byDev[d.ID]; ok {
				lat, lon, sp, c, fix := p.Latitude, p.Longitude, p.Speed, p.Course, p.FixTime
				pd.Latitude, pd.Longitude, pd.Speed, pd.Course, pd.FixTime = &lat, &lon, &sp, &c, &fix
			}
			out = append(out, pd)
		}
	}
	s.recordAccess(ctx, row, ip, userAgent, "ok")
	return out, nil
}

// recordAccess writes the access log row, counters and an audit entry.
// Failures are logged; they never change the public response.
func (s *Service) recordAccess(ctx context.Context, row shareRow, ip, ua, outcome string) {
	err := s.d.DB.Tx(context.WithoutCancel(ctx), database.Tenant(row.tenant), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO share_access_log (tenant_id, share_id, accessed_at, ip, user_agent, outcome)
			VALUES ($1,$2,$3,$4,$5,$6)`, row.tenant, row.id, s.d.Now(), ip, ua, outcome); err != nil {
			return err
		}
		if outcome == "ok" {
			if _, err := tx.Exec(ctx, `UPDATE shares SET access_count = access_count + 1, last_access_at=$3 WHERE tenant_id=$1 AND id=$2`,
				row.tenant, row.id, s.d.Now()); err != nil {
				return err
			}
		}
		o := audit.Success
		if outcome != "ok" {
			o = audit.Denied
		}
		return audit.Record(ctx, tx, audit.Entry{TenantID: row.tenant, ActorType: "share", ActorID: row.id, Action: "share.access",
			ObjectType: "share", ObjectID: row.id.String(), Outcome: o, Details: map[string]any{"outcome": outcome, "userAgent": ua}})
	})
	if err != nil {
		s.d.Log.Warn("share access audit failed", "share", row.id, "err", err)
	}
}

// Purge deletes shares that expired or were revoked more than 90 days ago
// (data minimisation; access logs cascade).
func (s *Service) Purge(ctx context.Context) (int64, error) {
	var n int64
	cutoff := s.d.Now().Add(-purgeAfter)
	err := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM shares WHERE expires_at < $1 OR revoked_at < $1`, cutoff)
		n = tag.RowsAffected()
		return err
	})
	return n, err
}

// Enabled reports sharing.enabled.
func (s *Service) Enabled() bool { return s.enabled }

// authorizeGroups verifies every group exists in the tenant and is visible
// to the principal (linked directly or via an ancestor group, as the
// devices module resolves nested visibility).
func (s *Service) authorizeGroups(ctx context.Context, p *auth.Principal, in []uuid.UUID) ([]uuid.UUID, error) {
	out := []uuid.UUID{}
	if len(in) == 0 {
		return out, nil
	}
	var linked map[uuid.UUID]bool
	all := p.IsAdmin()
	if !all {
		if s.d.Access == nil {
			return nil, httpx.Forbidden("group sharing is restricted to administrators")
		}
		ids, a, err := s.d.Access.Visible(ctx, p, auth.ObjGroup)
		if err != nil {
			return nil, err
		}
		all = a
		linked = make(map[uuid.UUID]bool, len(ids))
		for _, id := range ids {
			linked[id] = true
		}
	}
	seen := map[uuid.UUID]bool{}
	for _, gid := range in {
		if seen[gid] {
			continue
		}
		seen[gid] = true
		chain, err := s.d.Devices.GroupAncestors(ctx, p.TenantID, gid)
		if err != nil {
			return nil, err
		}
		if len(chain) == 0 || chain[0] != gid {
			return nil, httpx.NotFound("group")
		}
		ok := all
		for _, a := range chain {
			ok = ok || linked[a]
		}
		if !ok {
			return nil, httpx.NotFound("group")
		}
		out = append(out, gid)
	}
	return out, nil
}
