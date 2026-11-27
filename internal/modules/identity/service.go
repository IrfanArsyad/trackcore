package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/egress"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
)

// Deps are the constructor dependencies of the identity service.
type Deps struct {
	DB     *database.DB
	Config config.Config
	// Bus receives live permission/session/user events after commit (optional).
	Bus *eventbus.Bus
	// Links is the generic permissions registry (owner→property handlers of
	// every module, including identity's own user→X handlers from Links()).
	Links *auth.Links
	// Mailer sends password reset mails (optional; nil = mail not configured).
	Mailer contracts.Mailer
	// Settings holds admin overrides for registration and default quotas
	// (optional; see policy.go).
	Settings contracts.Settings
	// HTTPClient is used for OIDC discovery/token/JWKS requests (optional;
	// default: egress policy client built from Config.Egress).
	HTTPClient *http.Client
	// Version is reported by GET /server/info.
	Version string
	Log     *slog.Logger
	Now     func() time.Time
}

// Service implements authentication (auth.Authenticator), the permission
// graph (auth.Access), contracts.UserDirectory and the identity HTTP API.
type Service struct {
	d      Deps
	cfg    config.Config
	repo   repo
	hasher Hasher
	log    *slog.Logger

	// dummyHash is verified for unknown accounts so that response time does
	// not reveal whether an email is registered.
	dummyHash string

	lateMu    sync.RWMutex
	devAccess auth.DeviceAccess
	devDir    contracts.DeviceDirectory

	limLogin  *httpx.KeyedLimiter
	limPublic *httpx.KeyedLimiter
	limStrict *httpx.KeyedLimiter

	setupMu     sync.Mutex
	setupToken  string
	setupLogged bool

	oidc *oidcClient
}

// NewService constructs the service.
func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.Links == nil {
		d.Links = auth.NewLinks()
	}
	if d.Version == "" {
		d.Version = "dev"
	}
	sec := d.Config.Security
	s := &Service{d: d, cfg: d.Config, log: d.Log.With("module", "identity"),
		hasher:    NewHasher(sec.Argon2Memory, sec.Argon2Time, sec.Argon2Threads),
		limLogin:  httpx.NewKeyedLimiter(1, 10, 100000, 15*time.Minute),
		limPublic: httpx.NewKeyedLimiter(10, 50, 100000, 10*time.Minute),
		limStrict: httpx.NewKeyedLimiter(0.2, 5, 100000, 30*time.Minute),
	}
	s.dummyHash, _ = s.hasher.Hash(randomToken(16))
	if d.Config.OIDC.Enabled {
		client := d.HTTPClient
		if client == nil {
			eg := d.Config.Egress
			client = egress.Policy{AllowPrivate: eg.AllowPrivate, AllowHosts: eg.AllowHosts, DenyHosts: eg.DenyHosts,
				Timeout: eg.Timeout.Duration, MaxResponseBytes: eg.MaxResponseBytes}.Client()
		}
		s.oidc = newOIDCClient(d.Config.OIDC, client)
	}
	return s
}

var (
	_ auth.Access             = (*Service)(nil)
	_ auth.Authenticator      = (*Service)(nil)
	_ contracts.UserDirectory = directory{}
)

// SetDeviceAccess late-binds device visibility (devices depends on identity).
func (s *Service) SetDeviceAccess(a auth.DeviceAccess) {
	s.lateMu.Lock()
	s.devAccess = a
	s.lateMu.Unlock()
}

// SetDeviceDirectory late-binds group ancestry for inherited permissions.
func (s *Service) SetDeviceDirectory(d contracts.DeviceDirectory) {
	s.lateMu.Lock()
	s.devDir = d
	s.lateMu.Unlock()
}

func (s *Service) deviceAccess() auth.DeviceAccess {
	s.lateMu.RLock()
	defer s.lateMu.RUnlock()
	return s.devAccess
}

func (s *Service) deviceDirectory() contracts.DeviceDirectory {
	s.lateMu.RLock()
	defer s.lateMu.RUnlock()
	return s.devDir
}

func (s *Service) now() time.Time { return s.d.Now().UTC() }

// ------------------------------------------------------------ secrets

// randomToken returns n random bytes, base64url encoded.
func randomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("identity: crypto/rand failed: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// hashToken returns the SHA-256 digest stored for opaque tokens.
func hashToken(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

// ------------------------------------------------------------ events

func (s *Service) publish(tenant uuid.UUID, topic string, data any) {
	if s.d.Bus == nil {
		return
	}
	env, err := eventbus.New(topic, 1, tenant, s.now(), data)
	if err != nil {
		s.log.Warn("identity: build event", "topic", topic, "err", err)
		return
	}
	s.d.Bus.Publish(env)
}

func (s *Service) publishPermissions(tenant uuid.UUID, users []uuid.UUID, all bool) {
	if !all && len(users) == 0 {
		return
	}
	s.publish(tenant, contracts.TopicPermissionsChanged, contracts.PermissionsChanged{UserIDs: dedupe(users), All: all})
}

func (s *Service) publishSessionRevoked(tenant, user uuid.UUID, sessionID string) {
	s.publish(tenant, contracts.TopicSessionRevoked, contracts.SessionRevoked{UserID: user, SessionID: sessionID})
}

// publishTokenRevoked announces a revoked API token (SessionRevoked.TokenID).
func (s *Service) publishTokenRevoked(tenant, user, token uuid.UUID) {
	s.publish(tenant, contracts.TopicSessionRevoked, contracts.SessionRevoked{UserID: user, TokenID: &token})
}

func (s *Service) publishUserChanged(tenant, user uuid.UUID, op string) {
	s.publish(tenant, contracts.TopicUserChanged, contracts.UserChanged{UserID: user, Op: op})
}

func dedupe(ids []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]struct{}, len(ids))
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok || id == uuid.Nil {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func contains(ids []uuid.UUID, id uuid.UUID) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------ helpers

// loadUser fetches a user of the principal's tenant (404 when missing).
func (s *Service) loadUser(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*User, error) {
	u, err := s.repo.getUser(ctx, tx, tenant, id)
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("user")
	}
	return u, err
}

// tenantActive returns whether the tenant exists and is active.
func (s *Service) tenantActive(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (bool, error) {
	t, err := s.repo.getTenant(ctx, tx, tenant)
	if database.IsNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return t.Status == TenantActive, nil
}
