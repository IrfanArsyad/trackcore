package location

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/time/rate"

	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/egress"
	"trackcore/internal/core/httpx"
)

// Geocoder errors.
var (
	ErrDisabled    = errors.New("location: geocoder disabled")
	ErrRateLimited = errors.New("location: geocoder rate limit exceeded")
	ErrNoAddress   = errors.New("location: provider returned no address")
)

// DefaultCachePrecision rounds cache keys to 4 decimals (≈11 m).
const DefaultCachePrecision = 4

// Geocoder implements contracts.Geocoder (TC-22-001/002/004): provider
// abstraction, per-provider token bucket, LRU + database cache on rounded
// coordinates, bounded timeout and a circuit breaker. All outbound HTTP
// goes through the egress policy (SSRF / DNS-rebinding guard).
type Geocoder struct {
	cfg       config.GeocoderConfig
	prov      provider
	policy    egress.Policy
	client    *http.Client
	limiter   *rate.Limiter
	cache     *lru
	db        *database.DB
	breaker   *breaker
	precision int
	log       *slog.Logger
	now       func() time.Time
}

var _ contracts.Geocoder = (*Geocoder)(nil)

// GeocoderOptions tune resilience parameters (tests, operations).
type GeocoderOptions struct {
	DB               *database.DB // optional persistent cache
	CachePrecision   int          // decimals of the cache key (default 4)
	BreakerThreshold int          // consecutive failures before opening (default 5)
	BreakerCooldown  time.Duration
	Log              *slog.Logger
	Now              func() time.Time
}

// NewGeocoder validates the configuration and builds a geocoder.
func NewGeocoder(cfg config.GeocoderConfig, policy egress.Policy, o GeocoderOptions) (*Geocoder, error) {
	name := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if name == "" {
		name = "nominatim"
	}
	p, ok := providers[name]
	if !ok {
		return nil, fmt.Errorf("%w %q (implemented: %s)", ErrUnknownProvider, cfg.Provider, strings.Join(ProviderNames(), ", "))
	}
	if p.keyRequired && cfg.Key.Get() == "" {
		return nil, fmt.Errorf("location: geocoder %s requires geocoder.key", name)
	}
	if name == "custom" {
		if _, err := expandTemplate(cfg.URL, "", "", 0, 0); err != nil {
			return nil, err
		}
	}
	// nominatim/default URL comes from config defaults; drop it for other providers
	if name != "nominatim" && name != "custom" && cfg.URL == config.Default().Geocoder.URL {
		cfg.URL = ""
	}
	if cfg.URL != "" && name != "custom" {
		if _, err := policy.ValidateURL(cfg.URL); err != nil {
			return nil, fmt.Errorf("location: geocoder.url: %w", err)
		}
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.CachePrecision <= 0 {
		o.CachePrecision = cfg.CachePrecision // geocoder.cachePrecision
	}
	if o.CachePrecision <= 0 {
		o.CachePrecision = DefaultCachePrecision
	}
	if o.CachePrecision > 8 {
		o.CachePrecision = 8
	}
	if cfg.Timeout.Duration <= 0 {
		cfg.Timeout.Duration = 5 * time.Second
	}
	if cfg.Format == "" {
		cfg.Format = DefaultAddressFormat
	}
	pol := policy
	if pol.Timeout <= 0 || pol.Timeout > cfg.Timeout.Duration {
		pol.Timeout = cfg.Timeout.Duration
	}
	g := &Geocoder{cfg: cfg, prov: p, policy: pol, client: pol.Client(), db: o.DB, precision: o.CachePrecision,
		cache: newLRU(cfg.CacheSize, cfg.CacheTTL.Duration, o.Now), breaker: newBreaker(o.BreakerThreshold, o.BreakerCooldown, o.Now),
		log: o.Log.With("component", "geocoder", "provider", name), now: o.Now}
	if cfg.RateLimit > 0 {
		burst := int(math.Ceil(cfg.RateLimit))
		g.limiter = rate.NewLimiter(rate.Limit(cfg.RateLimit), burst)
	}
	return g, nil
}

// Provider returns the configured provider name.
func (g *Geocoder) Provider() string { return g.prov.name }

// Enabled reports geocoder.enabled.
func (g *Geocoder) Enabled() bool { return g != nil && g.cfg.Enabled }

var langPattern = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

// ValidLanguage reports a BCP-47-like language tag.
func ValidLanguage(s string) bool { return langPattern.MatchString(s) }

func (g *Geocoder) cacheKey(lat, lon float64, lang string) string {
	return g.prov.name + "|" + strings.ToLower(lang) + "|" +
		strconv.FormatFloat(roundTo(lat, g.precision), 'f', g.precision, 64) + "," +
		strconv.FormatFloat(roundTo(lon, g.precision), 'f', g.precision, 64)
}

func roundTo(v float64, d int) float64 {
	p := math.Pow(10, float64(d))
	r := math.Round(v*p) / p
	if r == 0 {
		return 0 // avoid "-0.0000"
	}
	return r
}

// Reverse implements contracts.Geocoder: formatted, localized address for
// the coordinates. Results are cached on coordinates rounded to the cache
// precision; failures are returned quickly while the breaker is open.
func (g *Geocoder) Reverse(ctx context.Context, lat, lon float64, language string) (string, error) {
	if !g.Enabled() {
		return "", ErrDisabled
	}
	if math.IsNaN(lat) || math.IsNaN(lon) || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return "", httpx.Invalid("lat", "coordinates out of range")
	}
	if language == "" {
		language = g.cfg.Language
	}
	if language != "" && !ValidLanguage(language) {
		return "", httpx.Invalid("lang", "invalid language tag")
	}
	key := g.cacheKey(lat, lon, language)
	if a, ok := g.cache.get(key); ok {
		return a, nil
	}
	if a, ok := g.dbGet(ctx, key); ok {
		g.cache.put(key, a)
		return a, nil
	}
	if g.prov.offline != nil { // pluscodes: computed locally, never rate limited
		return g.prov.offline(lat, lon), nil
	}
	if err := g.breaker.allow(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, g.cfg.Timeout.Duration)
	defer cancel()
	if g.limiter != nil {
		if !g.limiter.Allow() {
			// wait for a token only within the request deadline
			r := g.limiter.Reserve()
			delay := r.Delay()
			if dl, ok := ctx.Deadline(); ok && time.Until(dl) < delay {
				r.Cancel()
				g.breaker.release()
				return "", ErrRateLimited
			}
			t := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				t.Stop()
				r.Cancel()
				g.breaker.release()
				return "", ErrRateLimited
			case <-t.C:
			}
		}
	}
	addr, err := g.fetch(ctx, lat, lon, language)
	if err != nil {
		if errors.Is(err, ErrNoAddress) {
			g.breaker.success() // provider reachable; nothing at this point
		} else {
			g.breaker.failure()
		}
		return "", err
	}
	g.breaker.success()
	g.cache.put(key, addr)
	g.dbPut(ctx, key, addr)
	return addr, nil
}

func (g *Geocoder) fetch(ctx context.Context, lat, lon float64, lang string) (string, error) {
	u, err := g.prov.buildURL(g.cfg.URL, g.cfg.Key.Get(), lang, lat, lon)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "TrackCore-Geocoder/1.0")
	if lang != "" {
		req.Header.Set("Accept-Language", lang)
	}
	resp, err := g.policy.Do(g.client, req)
	if err != nil {
		return "", redact(err, g.cfg.Key.Get())
	}
	defer resp.Body.Close()
	body, err := g.policy.ReadBody(resp)
	if err != nil {
		return "", err
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return "", fmt.Errorf("location: provider throttled (429): %w", ErrRateLimited)
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("location: provider status %d", resp.StatusCode)
	}
	a, msg, err := g.prov.parse(body)
	if err != nil {
		return "", err
	}
	if a == nil {
		if msg != "" {
			return "", fmt.Errorf("%w: %s", ErrNoAddress, truncate(msg, 200))
		}
		return "", ErrNoAddress
	}
	s := FormatAddress(g.cfg.Format, *a)
	if s == "" {
		return "", ErrNoAddress
	}
	return truncate(s, 512), nil
}

// redact removes the API key from transport errors (URLs are echoed in
// *url.Error messages) so secrets never reach logs.
func redact(err error, key string) error {
	if key == "" || !strings.Contains(err.Error(), key) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), key, "[REDACTED]"))
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func (g *Geocoder) dbGet(ctx context.Context, key string) (string, bool) {
	if g.db == nil {
		return "", false
	}
	var a string
	err := g.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT address FROM geocode_cache WHERE key=$1 AND expires_at > now()`, key).Scan(&a)
	})
	if err != nil {
		if !database.IsNoRows(err) {
			g.log.Debug("geocode cache read failed", "err", err)
		}
		return "", false
	}
	return a, true
}

func (g *Geocoder) dbPut(ctx context.Context, key, addr string) {
	if g.db == nil {
		return
	}
	ttl := g.cfg.CacheTTL.Duration
	if ttl <= 0 {
		ttl = 30 * 24 * time.Hour
	}
	err := g.db.Tx(context.WithoutCancel(ctx), database.System(), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO geocode_cache (key, address, created_at, expires_at)
			VALUES ($1, $2, now(), now() + make_interval(secs => $3))
			ON CONFLICT (key) DO UPDATE SET address=EXCLUDED.address, created_at=now(), expires_at=EXCLUDED.expires_at`,
			key, addr, ttl.Seconds())
		return err
	})
	if err != nil {
		g.log.Debug("geocode cache write failed", "err", err)
	}
}

// PurgeCache removes expired persistent cache rows.
func (g *Geocoder) PurgeCache(ctx context.Context) (int64, error) {
	if g.db == nil {
		return 0, nil
	}
	var n int64
	err := g.db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM geocode_cache WHERE expires_at <= now()`)
		n = tag.RowsAffected()
		return err
	})
	return n, err
}

// Stats reports cache and breaker state for diagnostics.
func (g *Geocoder) Stats() map[string]any {
	g.cache.mu.Lock()
	hits, misses := g.cache.hits, g.cache.misses
	g.cache.mu.Unlock()
	return map[string]any{"provider": g.prov.name, "cacheEntries": g.cache.len(), "cacheHits": hits,
		"cacheMisses": misses, "breaker": g.breaker.state()}
}
