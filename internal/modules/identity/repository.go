package identity

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
)

// repo contains the identity SQL. Every tenant statement filters tenant_id
// explicitly in addition to RLS (defense in depth). Lookups by secret hash
// or email run in system scope because the tenant is not yet known.
type repo struct{}

const userCols = `u.id, u.legacy_id, u.tenant_id, u.email, u.name, u.phone, u.role, u.server_admin, u.readonly,
	u.device_readonly, u.limit_commands, u.disabled, u.expiration_time, u.device_limit, u.user_limit,
	coalesce(u.password_hash,''), coalesce(u.password_salt,''), coalesce(u.totp_secret,''), coalesce(u.totp_pending,''),
	u.totp_last_step, u.attributes, u.preferences, u.created_by, u.last_login_at, u.created_at, u.updated_at`

func scanUser(row pgx.Row, extra ...any) (*User, error) {
	var u User
	var attrs, prefs []byte
	dest := []any{&u.ID, &u.LegacyID, &u.TenantID, &u.Email, &u.Name, &u.Phone, &u.Role, &u.ServerAdmin, &u.Readonly,
		&u.DeviceReadonly, &u.LimitCommands, &u.Disabled, &u.ExpirationTime, &u.DeviceLimit, &u.UserLimit,
		&u.passwordHash, &u.passwordSalt, &u.totpSecret, &u.totpPending, &u.totpLastStep, &attrs, &prefs,
		&u.createdBy, &u.LastLoginAt, &u.CreatedAt, &u.UpdatedAt}
	if err := row.Scan(append(dest, extra...)...); err != nil {
		return nil, err
	}
	u.Attributes = map[string]any{}
	if len(attrs) > 0 {
		_ = json.Unmarshal(attrs, &u.Attributes)
	}
	if len(prefs) > 0 {
		type lenient Preferences // stored values are decoded without the strict input check
		var p lenient
		_ = json.Unmarshal(prefs, &p)
		u.Preferences = Preferences(p)
	}
	u.TOTPEnabled = u.totpSecret != ""
	u.HasPassword = u.passwordHash != ""
	return &u, nil
}

func collectUsers(rows pgx.Rows) ([]*User, error) {
	defer rows.Close()
	var out []*User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func jsonb(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return []byte("{}")
	}
	return b
}

// ------------------------------------------------------------ users

func (repo) getUser(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*User, error) {
	return scanUser(tx.QueryRow(ctx, `SELECT `+userCols+` FROM users u WHERE u.tenant_id=$1 AND u.id=$2`, tenant, id))
}

func (repo) getUserForUpdate(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*User, error) {
	return scanUser(tx.QueryRow(ctx, `SELECT `+userCols+` FROM users u WHERE u.tenant_id=$1 AND u.id=$2 FOR UPDATE`, tenant, id))
}

// userByEmail resolves an account across tenants (system scope) together
// with its tenant status.
func (repo) userByEmail(ctx context.Context, tx pgx.Tx, email string) (*User, string, error) {
	var status string
	u, err := scanUser(tx.QueryRow(ctx, `SELECT `+userCols+`, t.status FROM users u JOIN tenants t ON t.id = u.tenant_id
		WHERE lower(u.email) = lower($1)`, email), &status)
	return u, status, err
}

func (repo) getMany(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, ids []uuid.UUID) ([]*User, error) {
	rows, err := tx.Query(ctx, `SELECT `+userCols+` FROM users u WHERE u.tenant_id=$1 AND u.id = ANY($2) ORDER BY lower(u.name), u.id`, tenant, ids)
	if err != nil {
		return nil, err
	}
	return collectUsers(rows)
}

func (repo) admins(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) ([]*User, error) {
	rows, err := tx.Query(ctx, `SELECT `+userCols+` FROM users u WHERE u.tenant_id=$1 AND u.role='admin' ORDER BY lower(u.name), u.id`, tenant)
	if err != nil {
		return nil, err
	}
	return collectUsers(rows)
}

func (repo) insertUser(ctx context.Context, tx pgx.Tx, u *User) (*User, error) {
	var hash, salt any
	if u.passwordHash != "" {
		hash = u.passwordHash
		if u.passwordSalt != "" {
			salt = u.passwordSalt
		}
	}
	return scanUser(tx.QueryRow(ctx, `WITH u AS (INSERT INTO users (tenant_id, email, name, phone, role, server_admin, readonly,
		device_readonly, limit_commands, disabled, expiration_time, device_limit, user_limit, password_hash, password_salt,
		password_changed_at, attributes, preferences, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15, CASE WHEN $14::text IS NULL THEN NULL ELSE now() END,$16,$17,$18)
		RETURNING *) SELECT `+userCols+` FROM u`,
		u.TenantID, u.Email, u.Name, u.Phone, u.Role, u.ServerAdmin, u.Readonly, u.DeviceReadonly, u.LimitCommands,
		u.Disabled, u.ExpirationTime, u.DeviceLimit, u.UserLimit, hash, salt, jsonb(u.Attributes), jsonb(u.Preferences), u.createdBy))
}

func (repo) updateUser(ctx context.Context, tx pgx.Tx, u *User) (*User, error) {
	return scanUser(tx.QueryRow(ctx, `WITH u AS (UPDATE users SET email=$3, name=$4, phone=$5, role=$6, server_admin=$7,
		readonly=$8, device_readonly=$9, limit_commands=$10, disabled=$11, expiration_time=$12, device_limit=$13,
		user_limit=$14, attributes=$15, preferences=$16, updated_at=now()
		WHERE tenant_id=$1 AND id=$2 RETURNING *) SELECT `+userCols+` FROM u`,
		u.TenantID, u.ID, u.Email, u.Name, u.Phone, u.Role, u.ServerAdmin, u.Readonly, u.DeviceReadonly, u.LimitCommands,
		u.Disabled, u.ExpirationTime, u.DeviceLimit, u.UserLimit, jsonb(u.Attributes), jsonb(u.Preferences)))
}

func (repo) setPassword(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, hash string) error {
	_, err := tx.Exec(ctx, `UPDATE users SET password_hash=$3, password_salt=NULL, password_changed_at=now(), updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, tenant, id, hash)
	return err
}

func (repo) setLastLogin(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, at time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE users SET last_login_at=$3 WHERE tenant_id=$1 AND id=$2`, tenant, id, at)
	return err
}

func (repo) setTOTP(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, secret, pending *string, lastStep int64) error {
	_, err := tx.Exec(ctx, `UPDATE users SET totp_secret=$3, totp_pending=$4, totp_last_step=$5, updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, tenant, id, secret, pending, lastStep)
	return err
}

func (repo) setTOTPStep(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, step int64) error {
	_, err := tx.Exec(ctx, `UPDATE users SET totp_last_step=$3 WHERE tenant_id=$1 AND id=$2`, tenant, id, step)
	return err
}

func (repo) deleteUser(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM users WHERE tenant_id=$1 AND id=$2`, tenant, id)
	return tag.RowsAffected() > 0, err
}

// listUsers returns a page; ids == nil means every tenant user.
func (repo) listUsers(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, ids []uuid.UUID, q string, limit, offset int) ([]*User, error) {
	where := []string{"u.tenant_id=$1"}
	args := []any{tenant}
	if ids != nil {
		args = append(args, ids)
		where = append(where, fmt.Sprintf("u.id = ANY($%d)", len(args)))
	}
	if q = strings.TrimSpace(q); q != "" {
		args = append(args, "%"+escapeLike(strings.ToLower(q))+"%")
		where = append(where, fmt.Sprintf("(lower(u.name) LIKE $%d OR lower(u.email) LIKE $%d)", len(args), len(args)))
	}
	args = append(args, limit, offset)
	rows, err := tx.Query(ctx, `SELECT `+userCols+` FROM users u WHERE `+strings.Join(where, " AND ")+
		fmt.Sprintf(` ORDER BY lower(u.name), u.id LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, err
	}
	return collectUsers(rows)
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// countOtherActiveAdmins counts enabled, unexpired admins other than id.
func (repo) countOtherActiveAdmins(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, now time.Time) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE tenant_id=$1 AND id<>$2 AND role='admin' AND NOT disabled
		AND (expiration_time IS NULL OR expiration_time > $3)`, tenant, id, now).Scan(&n)
	return n, err
}

// countOtherServerAdmins counts enabled server admins across tenants (system scope).
func (repo) countOtherServerAdmins(ctx context.Context, tx pgx.Tx, id uuid.UUID) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM users u JOIN tenants t ON t.id=u.tenant_id
		WHERE u.id<>$1 AND u.server_admin AND NOT u.disabled AND t.status='active'`, id).Scan(&n)
	return n, err
}

// anyUser reports whether at least one account exists (system scope).
func (repo) anyUser(ctx context.Context, tx pgx.Tx) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&ok)
	return ok, err
}

// ------------------------------------------------------------ permission graph

// managedClosure returns every user transitively managed by root (excluding
// root). UNION (not UNION ALL) deduplicates, which terminates on cycles.
func (repo) managedClosure(ctx context.Context, tx pgx.Tx, tenant, root uuid.UUID) ([]uuid.UUID, error) {
	return collectIDs(tx.Query(ctx, `WITH RECURSIVE m(id) AS (
		SELECT object_id FROM user_links WHERE tenant_id=$1 AND user_id=$2 AND object_type='user'
		UNION
		SELECT l.object_id FROM user_links l JOIN m ON l.user_id = m.id WHERE l.tenant_id=$1 AND l.object_type='user'
	) SELECT id FROM m WHERE id <> $2`, tenant, root))
}

// managerClosure returns every user that transitively manages id.
func (repo) managerClosure(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) ([]uuid.UUID, error) {
	return collectIDs(tx.Query(ctx, `WITH RECURSIVE m(id) AS (
		SELECT user_id FROM user_links WHERE tenant_id=$1 AND object_type='user' AND object_id=$2
		UNION
		SELECT l.user_id FROM user_links l JOIN m ON l.object_id = m.id WHERE l.tenant_id=$1 AND l.object_type='user'
	) SELECT id FROM m WHERE id <> $2`, tenant, id))
}

func (repo) linkedObjects(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, subjects []uuid.UUID, t auth.ObjectType) ([]uuid.UUID, error) {
	return collectIDs(tx.Query(ctx, `SELECT DISTINCT object_id FROM user_links WHERE tenant_id=$1 AND user_id = ANY($2) AND object_type=$3`,
		tenant, subjects, string(t)))
}

func (repo) hasLink(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, subjects []uuid.UUID, t auth.ObjectType, ids []uuid.UUID) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_links WHERE tenant_id=$1 AND user_id = ANY($2) AND object_type=$3 AND object_id = ANY($4))`,
		tenant, subjects, string(t), ids).Scan(&ok)
	return ok, err
}

// insertLink is idempotent and silently skips owners without a user row
// (synthetic principals in tests / system jobs).
func (repo) insertLink(ctx context.Context, tx pgx.Tx, tenant, user uuid.UUID, t auth.ObjectType, id uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `INSERT INTO user_links (tenant_id, user_id, object_type, object_id)
		SELECT $1,$2,$3,$4 WHERE EXISTS (SELECT 1 FROM users WHERE tenant_id=$1 AND id=$2)
		ON CONFLICT DO NOTHING`, tenant, user, string(t), id)
	return tag.RowsAffected() > 0, err
}

func (repo) deleteLink(ctx context.Context, tx pgx.Tx, tenant, user uuid.UUID, t auth.ObjectType, id uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM user_links WHERE tenant_id=$1 AND user_id=$2 AND object_type=$3 AND object_id=$4`,
		tenant, user, string(t), id)
	return tag.RowsAffected() > 0, err
}

func (repo) listLinks(ctx context.Context, tx pgx.Tx, tenant, user uuid.UUID, t auth.ObjectType) ([]uuid.UUID, error) {
	return collectIDs(tx.Query(ctx, `SELECT object_id FROM user_links WHERE tenant_id=$1 AND user_id=$2 AND object_type=$3 ORDER BY created_at, object_id`,
		tenant, user, string(t)))
}

// listOwners returns the users linked to an object (oldest link first).
func (repo) listOwners(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, t auth.ObjectType, id uuid.UUID) ([]uuid.UUID, error) {
	return collectIDs(tx.Query(ctx, `SELECT user_id FROM user_links WHERE tenant_id=$1 AND object_type=$2 AND object_id=$3 ORDER BY created_at, user_id`,
		tenant, string(t), id))
}

// deleteObjectLinks removes all links to an object and returns the users that lost them.
func (repo) deleteObjectLinks(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, t auth.ObjectType, id uuid.UUID) ([]uuid.UUID, error) {
	return collectIDs(tx.Query(ctx, `DELETE FROM user_links WHERE tenant_id=$1 AND object_type=$2 AND object_id=$3 RETURNING user_id`,
		tenant, string(t), id))
}

func (repo) usersLinkedTo(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, t auth.ObjectType, ids []uuid.UUID) ([]uuid.UUID, error) {
	return collectIDs(tx.Query(ctx, `SELECT DISTINCT user_id FROM user_links WHERE tenant_id=$1 AND object_type=$2 AND object_id = ANY($3)`,
		tenant, string(t), ids))
}

func (repo) countDirectManaged(ctx context.Context, tx pgx.Tx, tenant, manager uuid.UUID) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM user_links WHERE tenant_id=$1 AND user_id=$2 AND object_type='user'`, tenant, manager).Scan(&n)
	return n, err
}

func collectIDs(rows pgx.Rows, err error) ([]uuid.UUID, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []uuid.UUID{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ------------------------------------------------------------ sessions

const sessionCols = `s.id, s.tenant_id, s.user_id, s.method, s.ip, s.user_agent, s.created_at, s.last_seen_at, s.expires_at, s.csrf_token, s.restricted`

func scanSession(row pgx.Row, extra ...any) (*Session, error) {
	var s Session
	dest := []any{&s.ID, &s.TenantID, &s.UserID, &s.Method, &s.IP, &s.UserAgent, &s.CreatedAt, &s.LastSeenAt, &s.ExpiresAt, &s.csrf, &s.restricted}
	if err := row.Scan(append(dest, extra...)...); err != nil {
		return nil, err
	}
	return &s, nil
}

func (repo) insertSession(ctx context.Context, tx pgx.Tx, s *Session, tokenHash []byte) (*Session, error) {
	return scanSession(tx.QueryRow(ctx, `WITH s AS (INSERT INTO sessions (tenant_id, user_id, token_hash, csrf_token, method, restricted,
		ip, user_agent, created_at, last_seen_at, expires_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$9,$10) RETURNING *)
		SELECT `+sessionCols+` FROM s`, s.TenantID, s.UserID, tokenHash, s.csrf, s.Method, s.restricted, s.IP, s.UserAgent,
		s.CreatedAt, s.ExpiresAt))
}

// sessionByHash resolves a session with its user and tenant status (system scope).
func (repo) sessionByHash(ctx context.Context, tx pgx.Tx, hash []byte) (*Session, *User, string, error) {
	var status string
	var sess Session
	u, err := scanUser(tx.QueryRow(ctx, `SELECT `+userCols+`, t.status, `+sessionCols+`
		FROM sessions s JOIN users u ON u.tenant_id = s.tenant_id AND u.id = s.user_id JOIN tenants t ON t.id = s.tenant_id
		WHERE s.token_hash = $1`, hash), &status, &sess.ID, &sess.TenantID, &sess.UserID, &sess.Method, &sess.IP,
		&sess.UserAgent, &sess.CreatedAt, &sess.LastSeenAt, &sess.ExpiresAt, &sess.csrf, &sess.restricted)
	if err != nil {
		return nil, nil, "", err
	}
	return &sess, u, status, nil
}

func (repo) getSession(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*Session, error) {
	return scanSession(tx.QueryRow(ctx, `SELECT `+sessionCols+` FROM sessions s WHERE s.tenant_id=$1 AND s.id=$2`, tenant, id))
}

func (repo) touchSession(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, at time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE sessions SET last_seen_at=$3 WHERE tenant_id=$1 AND id=$2`, tenant, id, at)
	return err
}

func (repo) deleteSession(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM sessions WHERE tenant_id=$1 AND id=$2`, tenant, id)
	return tag.RowsAffected() > 0, err
}

func (repo) deleteSessionByHash(ctx context.Context, tx pgx.Tx, hash []byte) (*Session, error) {
	return scanSession(tx.QueryRow(ctx, `WITH s AS (DELETE FROM sessions WHERE token_hash=$1 RETURNING *) SELECT `+sessionCols+` FROM s`, hash))
}

func (repo) deleteOwnSession(ctx context.Context, tx pgx.Tx, tenant, user, id uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM sessions WHERE tenant_id=$1 AND user_id=$2 AND id=$3`, tenant, user, id)
	return tag.RowsAffected() > 0, err
}

// deleteUserSessions removes every session of the user except keep (uuid.Nil = all).
func (repo) deleteUserSessions(ctx context.Context, tx pgx.Tx, tenant, user, keep uuid.UUID) (int64, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM sessions WHERE tenant_id=$1 AND user_id=$2 AND id<>$3`, tenant, user, keep)
	return tag.RowsAffected(), err
}

func (repo) deleteTenantSessions(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) ([]uuid.UUID, error) {
	return collectIDs(tx.Query(ctx, `WITH d AS (DELETE FROM sessions WHERE tenant_id=$1 RETURNING user_id) SELECT DISTINCT user_id FROM d`, tenant))
}

func (repo) listSessions(ctx context.Context, tx pgx.Tx, tenant, user uuid.UUID, now time.Time) ([]*Session, error) {
	rows, err := tx.Query(ctx, `SELECT `+sessionCols+` FROM sessions s WHERE s.tenant_id=$1 AND s.user_id=$2 AND s.expires_at > $3
		ORDER BY s.last_seen_at DESC, s.id`, tenant, user, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Session
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ------------------------------------------------------------ API tokens

const tokenCols = `k.id, k.tenant_id, k.user_id, k.name, k.prefix, k.created_at, k.expires_at, k.last_used_at`

func scanToken(row pgx.Row) (*APIToken, error) {
	var k APIToken
	if err := row.Scan(&k.ID, &k.TenantID, &k.UserID, &k.Name, &k.Prefix, &k.CreatedAt, &k.ExpiresAt, &k.LastUsedAt); err != nil {
		return nil, err
	}
	return &k, nil
}

func (repo) insertToken(ctx context.Context, tx pgx.Tx, k *APIToken, hash []byte) (*APIToken, error) {
	return scanToken(tx.QueryRow(ctx, `WITH k AS (INSERT INTO api_tokens (tenant_id, user_id, name, token_hash, prefix, created_at, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING *) SELECT `+tokenCols+` FROM k`,
		k.TenantID, k.UserID, k.Name, hash, k.Prefix, k.CreatedAt, k.ExpiresAt))
}

// tokenByHash resolves a token with its user and tenant status (system scope).
func (repo) tokenByHash(ctx context.Context, tx pgx.Tx, hash []byte) (*APIToken, *User, string, error) {
	var status string
	var k APIToken
	u, err := scanUser(tx.QueryRow(ctx, `SELECT `+userCols+`, t.status, `+tokenCols+`
		FROM api_tokens k JOIN users u ON u.tenant_id = k.tenant_id AND u.id = k.user_id JOIN tenants t ON t.id = k.tenant_id
		WHERE k.token_hash = $1`, hash), &status, &k.ID, &k.TenantID, &k.UserID, &k.Name, &k.Prefix, &k.CreatedAt, &k.ExpiresAt, &k.LastUsedAt)
	if err != nil {
		return nil, nil, "", err
	}
	return &k, u, status, nil
}

func (repo) getToken(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*APIToken, error) {
	return scanToken(tx.QueryRow(ctx, `SELECT `+tokenCols+` FROM api_tokens k WHERE k.tenant_id=$1 AND k.id=$2`, tenant, id))
}

func (repo) touchToken(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, at time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE api_tokens SET last_used_at=$3 WHERE tenant_id=$1 AND id=$2`, tenant, id, at)
	return err
}

func (repo) listTokens(ctx context.Context, tx pgx.Tx, tenant, user uuid.UUID) ([]*APIToken, error) {
	rows, err := tx.Query(ctx, `SELECT `+tokenCols+` FROM api_tokens k WHERE k.tenant_id=$1 AND k.user_id=$2 ORDER BY k.created_at DESC, k.id`, tenant, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*APIToken{}
	for rows.Next() {
		k, err := scanToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (repo) countTokens(ctx context.Context, tx pgx.Tx, tenant, user uuid.UUID) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM api_tokens WHERE tenant_id=$1 AND user_id=$2`, tenant, user).Scan(&n)
	return n, err
}

func (repo) deleteToken(ctx context.Context, tx pgx.Tx, tenant, user, id uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM api_tokens WHERE tenant_id=$1 AND user_id=$2 AND id=$3`, tenant, user, id)
	return tag.RowsAffected() > 0, err
}

// ------------------------------------------------------------ password resets

func (repo) insertReset(ctx context.Context, tx pgx.Tx, tenant, user uuid.UUID, hash []byte, created, expires time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO password_resets (tenant_id, user_id, token_hash, created_at, expires_at) VALUES ($1,$2,$3,$4,$5)`,
		tenant, user, hash, created, expires)
	return err
}

func (repo) countRecentResets(ctx context.Context, tx pgx.Tx, tenant, user uuid.UUID, since time.Time) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM password_resets WHERE tenant_id=$1 AND user_id=$2 AND created_at > $3`,
		tenant, user, since).Scan(&n)
	return n, err
}

// resetTenant resolves the tenant of a reset token (system scope).
func (repo) resetTenant(ctx context.Context, tx pgx.Tx, hash []byte) (uuid.UUID, error) {
	var tenant uuid.UUID
	err := tx.QueryRow(ctx, `SELECT tenant_id FROM password_resets WHERE token_hash=$1`, hash).Scan(&tenant)
	return tenant, err
}

// takeReset locks a reset token inside a tenant transaction.
func (repo) takeReset(ctx context.Context, tx pgx.Tx, hash []byte) (tenant, user, id uuid.UUID, expires time.Time, used bool, err error) {
	var usedAt *time.Time
	err = tx.QueryRow(ctx, `SELECT tenant_id, user_id, id, expires_at, used_at FROM password_resets WHERE token_hash=$1 FOR UPDATE`,
		hash).Scan(&tenant, &user, &id, &expires, &usedAt)
	return tenant, user, id, expires, usedAt != nil, err
}

func (repo) consumeResets(ctx context.Context, tx pgx.Tx, tenant, user uuid.UUID, at time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE password_resets SET used_at=$3 WHERE tenant_id=$1 AND user_id=$2 AND used_at IS NULL`, tenant, user, at)
	return err
}

// ------------------------------------------------------------ OIDC

func (repo) insertState(ctx context.Context, tx pgx.Tx, stateHash, bindingHash []byte, nonce, verifier, returnTo string, expires time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO oidc_states (state_hash, binding_hash, nonce, verifier, return_to, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6)`, stateHash, bindingHash, nonce, verifier, returnTo, expires)
	return err
}

// takeState deletes and returns a pending authorisation request (single use).
func (repo) takeState(ctx context.Context, tx pgx.Tx, stateHash []byte) (binding []byte, nonce, verifier, returnTo string, expires time.Time, err error) {
	err = tx.QueryRow(ctx, `DELETE FROM oidc_states WHERE state_hash=$1 RETURNING binding_hash, nonce, verifier, return_to, expires_at`,
		stateHash).Scan(&binding, &nonce, &verifier, &returnTo, &expires)
	return
}

func (repo) identityUser(ctx context.Context, tx pgx.Tx, issuer, subject string) (tenant, user uuid.UUID, provisioned bool, err error) {
	err = tx.QueryRow(ctx, `SELECT tenant_id, user_id, provisioned FROM oidc_identities WHERE issuer=$1 AND subject=$2`,
		issuer, subject).Scan(&tenant, &user, &provisioned)
	return
}

func (repo) insertIdentity(ctx context.Context, tx pgx.Tx, tenant, user uuid.UUID, issuer, subject, email string, provisioned bool, at time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO oidc_identities (tenant_id, user_id, issuer, subject, email, provisioned, last_login_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, tenant, user, issuer, subject, email, provisioned, at)
	return err
}

func (repo) touchIdentity(ctx context.Context, tx pgx.Tx, issuer, subject, email string, at time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE oidc_identities SET last_login_at=$3, email=$4 WHERE issuer=$1 AND subject=$2`, issuer, subject, at, email)
	return err
}

// ------------------------------------------------------------ brute force

type attempt struct {
	failures    int
	windowStart time.Time
	lockedUntil *time.Time
}

func (repo) attempts(ctx context.Context, tx pgx.Tx, keys []string) (map[string]attempt, error) {
	rows, err := tx.Query(ctx, `SELECT key, failures, window_start, locked_until FROM login_attempts WHERE key = ANY($1)`, keys)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]attempt{}
	for rows.Next() {
		var k string
		var a attempt
		if err := rows.Scan(&k, &a.failures, &a.windowStart, &a.lockedUntil); err != nil {
			return nil, err
		}
		out[k] = a
	}
	return out, rows.Err()
}

// recordFailure increments a counter inside its window and locks the key
// once max failures are reached.
func (repo) recordFailure(ctx context.Context, tx pgx.Tx, key string, max int, window time.Duration, now time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO login_attempts AS a (key, failures, window_start, locked_until, updated_at)
		VALUES ($1, 1, $2::timestamptz, CASE WHEN $3::int <= 1 THEN $2::timestamptz + $4::interval END, $2::timestamptz)
		ON CONFLICT (key) DO UPDATE SET
		  failures = CASE WHEN a.window_start + $4::interval < $2::timestamptz THEN 1 ELSE a.failures + 1 END,
		  window_start = CASE WHEN a.window_start + $4::interval < $2::timestamptz THEN $2::timestamptz ELSE a.window_start END,
		  locked_until = CASE
		    WHEN (CASE WHEN a.window_start + $4::interval < $2::timestamptz THEN 1 ELSE a.failures + 1 END) >= $3::int THEN $2::timestamptz + $4::interval
		    ELSE a.locked_until END,
		  updated_at = $2::timestamptz`, key, now, max, window)
	return err
}

func (repo) clearAttempts(ctx context.Context, tx pgx.Tx, key string) error {
	_, err := tx.Exec(ctx, `DELETE FROM login_attempts WHERE key=$1`, key)
	return err
}

// ------------------------------------------------------------ tenants (system scope; server admins only)

const tenantCols = `id, name, status, attributes, created_at, updated_at`

func scanTenant(row pgx.Row) (*Tenant, error) {
	var t Tenant
	var attrs []byte
	if err := row.Scan(&t.ID, &t.Name, &t.Status, &attrs, &t.CreatedAt, &t.UpdatedAt); err != nil {
		return nil, err
	}
	t.Attributes = map[string]any{}
	if len(attrs) > 0 {
		_ = json.Unmarshal(attrs, &t.Attributes)
	}
	return &t, nil
}

func (repo) getTenant(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*Tenant, error) {
	return scanTenant(tx.QueryRow(ctx, `SELECT `+tenantCols+` FROM tenants WHERE id=$1`, id))
}

func (repo) tenantByName(ctx context.Context, tx pgx.Tx, name string) (*Tenant, error) {
	return scanTenant(tx.QueryRow(ctx, `SELECT `+tenantCols+` FROM tenants WHERE lower(name)=lower($1) ORDER BY created_at LIMIT 1`, name))
}

func (repo) listTenants(ctx context.Context, tx pgx.Tx, q string, limit, offset int) ([]*Tenant, error) {
	rows, err := tx.Query(ctx, `SELECT `+tenantCols+` FROM tenants WHERE ($1 = '' OR lower(name) LIKE $2)
		ORDER BY lower(name), id LIMIT $3 OFFSET $4`, q, "%"+escapeLike(strings.ToLower(q))+"%", limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Tenant
	for rows.Next() {
		t, err := scanTenant(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (repo) countTenants(ctx context.Context, tx pgx.Tx) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM tenants`).Scan(&n)
	return n, err
}

func (repo) insertTenant(ctx context.Context, tx pgx.Tx, t *Tenant) (*Tenant, error) {
	return scanTenant(tx.QueryRow(ctx, `INSERT INTO tenants (name, status, attributes) VALUES ($1,$2,$3) RETURNING `+tenantCols,
		t.Name, t.Status, jsonb(t.Attributes)))
}

func (repo) updateTenant(ctx context.Context, tx pgx.Tx, t *Tenant) (*Tenant, error) {
	return scanTenant(tx.QueryRow(ctx, `UPDATE tenants SET name=$2, status=$3, attributes=$4, updated_at=now() WHERE id=$1 RETURNING `+tenantCols,
		t.ID, t.Name, t.Status, jsonb(t.Attributes)))
}

func (repo) deleteTenant(ctx context.Context, tx pgx.Tx, id uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM tenants WHERE id=$1`, id)
	return tag.RowsAffected() > 0, err
}

func (repo) tenantUserIDs(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) ([]uuid.UUID, error) {
	return collectIDs(tx.Query(ctx, `SELECT id FROM users WHERE tenant_id=$1`, tenant))
}

// ------------------------------------------------------------ cleanup

// cleanup removes expired sessions, tokens, reset tokens, OIDC states and
// stale brute-force counters (system scope).
func (repo) cleanup(ctx context.Context, tx pgx.Tx, now, idleCutoff, tokenGrace, attemptsCutoff time.Time) (int64, error) {
	var total int64
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM sessions WHERE expires_at <= $1 OR last_seen_at <= $2`, []any{now, idleCutoff}},
		{`DELETE FROM api_tokens WHERE expires_at <= $1`, []any{tokenGrace}},
		{`DELETE FROM password_resets WHERE expires_at <= $1 OR used_at IS NOT NULL`, []any{now}},
		{`DELETE FROM oidc_states WHERE expires_at <= $1`, []any{now}},
		{`DELETE FROM login_attempts WHERE updated_at <= $1 AND (locked_until IS NULL OR locked_until <= $2)`, []any{attemptsCutoff, now}},
	} {
		tag, err := tx.Exec(ctx, q.sql, q.args...)
		if err != nil {
			return total, err
		}
		total += tag.RowsAffected()
	}
	return total, nil
}
