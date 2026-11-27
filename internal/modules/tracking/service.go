package tracking

import (
	"context"
	"log/slog"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/metrics"
)

// Deps are the constructor dependencies of the tracking service.
type Deps struct {
	DB           *database.DB // favorites (optional: favorites disabled when nil)
	DeviceAccess auth.DeviceAccess
	Devices      contracts.DeviceDirectory
	Positions    contracts.PositionReader
	Bus          *eventbus.Bus
	Auth         auth.Authenticator // WebSocket revalidation (optional)
	Settings     contracts.Settings // map.* overrides (optional)
	Overlays     OverlaySource      // tenant overlay layers (optional, poi module adapter)
	Tracking     config.TrackingConfig
	Map          config.MapConfig
	// AllowedOrigins (security.allowedOrigins) for cross-origin WebSockets.
	AllowedOrigins []string
	// MotionSpeedThreshold (m/s, events.motionSpeedThreshold).
	MotionSpeedThreshold float64
	Metrics              *metrics.Metrics // optional
	Log                  *slog.Logger
	Now                  func() time.Time
	// MaxQueue bounds pending delta items per WebSocket client (default 2000).
	MaxQueue int
	// WriteTimeout bounds one WebSocket write (default 10s).
	WriteTimeout time.Duration
}

// Service implements the live tracking read model, favorites, map
// configuration and the WebSocket stream.
type Service struct {
	d Deps

	mu      sync.Mutex
	clients map[*wsClient]struct{}
	closed  bool
}

// NewService constructs the service.
func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.MaxQueue <= 0 {
		d.MaxQueue = 2000
	}
	if d.WriteTimeout <= 0 {
		d.WriteTimeout = 10 * time.Second
	}
	if d.Tracking.WSBatchInterval.Duration <= 0 {
		d.Tracking.WSBatchInterval.Duration = 250 * time.Millisecond
	}
	if d.Tracking.WSRevalidateEvery.Duration <= 0 {
		d.Tracking.WSRevalidateEvery.Duration = time.Minute
	}
	return &Service{d: d, clients: map[*wsClient]struct{}{}}
}

// ---------------------------------------------------------------- status (TC-07-008)

// Motion statuses (independent of the connection status online/offline/unknown).
const (
	MotionMoving  = "moving"
	MotionIdle    = "idle" // not moving, ignition on
	MotionStopped = "stopped"
	MotionUnknown = "unknown" // no position yet, or the latest position is stale
)

// DefaultStaleAfter is the position age after which motion is no longer
// reported when tracking.offlineTimeout is unset.
const DefaultStaleAfter = 10 * time.Minute

// StaleAfter is the age after which the latest fix no longer describes the
// present (tracking.offlineTimeout, the same limit that turns a silent
// device offline).
func (s *Service) StaleAfter() time.Duration {
	if d := s.d.Tracking.OfflineTimeout.Duration; d > 0 {
		return d
	}
	return DefaultStaleAfter
}

// IsStale reports whether a fix taken at fix is historical: the device is
// offline or the fix is older than staleAfter. A stale position is still
// shown (last known location and speed) but never reported as moving or
// idle.
func IsStale(connection string, fix time.Time, now time.Time, staleAfter time.Duration) bool {
	if fix.IsZero() {
		return false
	}
	return connection == contracts.StatusOffline || now.Sub(fix) > staleAfter
}

// MotionStatus derives the motion status from the latest position: moving
// when the speed exceeds the threshold or the device reports motion, idle
// when stationary with ignition on, stopped otherwise.
func MotionStatus(p *contracts.Position, threshold float64) string {
	if p == nil {
		return MotionUnknown
	}
	if p.Speed > threshold {
		return MotionMoving
	}
	if m, ok := p.Attributes["motion"].(bool); ok && m {
		return MotionMoving
	}
	if ign, ok := p.Attributes["ignition"].(bool); ok && ign {
		return MotionIdle
	}
	return MotionStopped
}

// TrackedDevice is the device entry of snapshots and deltas: the device
// read model plus live state. Connection (online/offline/unknown) and
// Motion (moving/idle/stopped/unknown) are reported separately.
type TrackedDevice struct {
	contracts.DeviceInfo
	Connection string `json:"connection"`
	// Motion is unknown while Stale: an offline device or a fix older than
	// tracking.offlineTimeout is not reported as moving or idle.
	Motion string `json:"motion"`
	// Stale marks the latest position as historical (see IsStale); speed and
	// course are then the last known values only.
	Stale bool `json:"stale"`
	// lastMotion is the classification of the latest fix (before staleness).
	lastMotion string
	Favorite   bool           `json:"favorite"`
	PositionID *int64         `json:"positionId,omitempty"`
	FixTime    *time.Time     `json:"fixTime,omitempty"`
	Latitude   *float64       `json:"latitude,omitempty"`
	Longitude  *float64       `json:"longitude,omitempty"`
	Speed      *float64       `json:"speed,omitempty"`  // m/s
	Course     *float64       `json:"course,omitempty"` // degrees, for directional markers
	Valid      *bool          `json:"valid,omitempty"`
	Address    *string        `json:"address,omitempty"`
	Sensors    map[string]any `json:"sensors"` // live sensor values (latest position attributes)
}

func (s *Service) tracked(info contracts.DeviceInfo, pos *contracts.Position, fav bool) TrackedDevice {
	t := TrackedDevice{DeviceInfo: info, Connection: info.Status, Favorite: fav, Sensors: map[string]any{}}
	if t.Attributes == nil {
		t.Attributes = map[string]any{}
	}
	if t.Connection == "" {
		t.Connection = contracts.StatusUnknown
	}
	s.applyPosition(&t, pos)
	return t
}

// refreshLive derives Stale and Motion from the latest fix, the connection
// and the current time. Call it after any change to either.
func (s *Service) refreshLive(t *TrackedDevice) {
	if t.lastMotion == "" {
		t.lastMotion = MotionUnknown
	}
	t.Stale = t.FixTime != nil && IsStale(t.Connection, *t.FixTime, s.d.Now(), s.StaleAfter())
	if t.Stale {
		t.Motion = MotionUnknown
	} else {
		t.Motion = t.lastMotion
	}
}

func (s *Service) applyPosition(t *TrackedDevice, pos *contracts.Position) {
	t.lastMotion = MotionStatus(pos, s.d.MotionSpeedThreshold)
	defer s.refreshLive(t)
	if pos == nil {
		return
	}
	id, fix, lat, lon, sp, c, v := pos.ID, pos.FixTime, pos.Latitude, pos.Longitude, pos.Speed, pos.Course, pos.Valid
	t.PositionID, t.FixTime, t.Latitude, t.Longitude, t.Speed, t.Course, t.Valid = &id, &fix, &lat, &lon, &sp, &c, &v
	t.Address = pos.Address
	t.Sensors = make(map[string]any, len(pos.Attributes))
	for k, val := range pos.Attributes {
		t.Sensors[k] = val
	}
	if t.LastUpdate == nil || pos.ServerTime.After(*t.LastUpdate) {
		lu := pos.ServerTime
		t.LastUpdate = &lu
	}
}

// ---------------------------------------------------------------- snapshot (TC-07-001)

// Snapshot is GET /tracking/snapshot and the WebSocket snapshot payload.
type Snapshot struct {
	Devices    []TrackedDevice      `json:"devices"`
	Positions  []contracts.Position `json:"positions"`
	ServerTime time.Time            `json:"serverTime"`
	// StaleAfter (seconds) lets clients age positions between deltas the
	// same way the server does (TrackedDevice.Stale).
	StaleAfter int64 `json:"staleAfter"`
}

// visibility is the raw result of DeviceAccess.VisibleDevices.
type visibility struct {
	all bool
	ids map[uuid.UUID]bool
}

// visibleSet returns the devices the principal may see (tenant scoped).
func (s *Service) visibleSet(ctx context.Context, p *auth.Principal) ([]contracts.DeviceInfo, visibility, error) {
	ids, all, err := s.d.DeviceAccess.VisibleDevices(ctx, p)
	if err != nil {
		return nil, visibility{}, err
	}
	if all {
		ds, err := s.d.Devices.ListAll(ctx, p.TenantID)
		return ds, visibility{all: true}, err
	}
	vis := visibility{ids: make(map[uuid.UUID]bool, len(ids))}
	for _, id := range ids {
		vis.ids[id] = true
	}
	if len(ids) == 0 {
		return nil, vis, nil
	}
	ds, err := s.d.Devices.GetMany(ctx, p.TenantID, ids)
	return ds, vis, err
}

// buildSnapshot assembles visible devices with their latest positions.
func (s *Service) buildSnapshot(ctx context.Context, p *auth.Principal) (Snapshot, visibility, error) {
	snap := Snapshot{Devices: []TrackedDevice{}, Positions: []contracts.Position{}, ServerTime: s.d.Now(),
		StaleAfter: int64(s.StaleAfter() / time.Second)}
	devices, vis, err := s.visibleSet(ctx, p)
	if err != nil {
		return snap, vis, err
	}
	var positions []contracts.Position
	if vis.all {
		positions, err = s.d.Positions.LatestAll(ctx, p.TenantID)
	} else if len(devices) > 0 {
		ids := make([]uuid.UUID, len(devices))
		for i, d := range devices {
			ids[i] = d.ID
		}
		positions, err = s.d.Positions.Latest(ctx, p.TenantID, ids)
	}
	if err != nil {
		return snap, vis, err
	}
	favs, err := s.favoriteSet(ctx, p)
	if err != nil {
		return snap, vis, err
	}
	byDevice := map[uuid.UUID]*contracts.Position{}
	for i := range positions {
		byDevice[positions[i].DeviceID] = &positions[i]
	}
	for _, d := range devices {
		if d.TenantID != uuid.Nil && d.TenantID != p.TenantID {
			continue // defence in depth: never cross tenants
		}
		pos := byDevice[d.ID]
		snap.Devices = append(snap.Devices, s.tracked(d, pos, favs[d.ID]))
		if pos != nil && pos.TenantID == p.TenantID {
			snap.Positions = append(snap.Positions, *pos)
		}
	}
	sort.Slice(snap.Devices, func(i, j int) bool {
		if snap.Devices[i].Name != snap.Devices[j].Name {
			return snap.Devices[i].Name < snap.Devices[j].Name
		}
		return snap.Devices[i].ID.String() < snap.Devices[j].ID.String()
	})
	return snap, vis, nil
}

// GetSnapshot implements GET /tracking/snapshot.
func (s *Service) GetSnapshot(ctx context.Context, f SnapshotFilter) (Snapshot, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	if err := f.Validate(); err != nil {
		return Snapshot{}, err
	}
	snap, _, err := s.buildSnapshot(ctx, p)
	if err != nil {
		return snap, err
	}
	return f.apply(snap), nil
}

// SnapshotFilter supports device search, status filters and sorting
// (TC-07-004) on GET /tracking/snapshot. The WebSocket snapshot is always
// unfiltered; clients apply the same rules locally to deltas.
type SnapshotFilter struct {
	Query      string // case-insensitive substring of name, uniqueId, phone, model, contact
	Connection string // online|offline|unknown
	Motion     string // moving|idle|stopped|unknown
	Favorites  bool   // only favorites
	Sort       string // name (default) | lastUpdate | status | motion
}

// Validate checks enum values.
func (f SnapshotFilter) Validate() error {
	var v httpx.Validation
	switch f.Connection {
	case "", contracts.StatusOnline, contracts.StatusOffline, contracts.StatusUnknown:
	default:
		v.Add("status", "must be online, offline or unknown")
	}
	switch f.Motion {
	case "", MotionMoving, MotionIdle, MotionStopped, MotionUnknown:
	default:
		v.Add("motion", "must be moving, idle, stopped or unknown")
	}
	switch f.Sort {
	case "", "name", "lastUpdate", "status", "motion":
	default:
		v.Add("sort", "must be name, lastUpdate, status or motion")
	}
	v.Check(len(f.Query) <= 200, "q", "at most 200 characters")
	return v.Err()
}

func (f SnapshotFilter) apply(snap Snapshot) Snapshot {
	q := strings.ToLower(strings.TrimSpace(f.Query))
	keep := map[uuid.UUID]bool{}
	out := snap.Devices[:0:0]
	for _, d := range snap.Devices {
		if q != "" && !strings.Contains(strings.ToLower(d.Name+"|"+d.UniqueID+"|"+d.Phone+"|"+d.Model+"|"+d.Contact), q) {
			continue
		}
		if (f.Connection != "" && d.Connection != f.Connection) || (f.Motion != "" && d.Motion != f.Motion) || (f.Favorites && !d.Favorite) {
			continue
		}
		keep[d.ID] = true
		out = append(out, d)
	}
	connRank := map[string]int{contracts.StatusOnline: 0, contracts.StatusOffline: 1, contracts.StatusUnknown: 2}
	motionRank := map[string]int{MotionMoving: 0, MotionIdle: 1, MotionStopped: 2, MotionUnknown: 3}
	switch f.Sort {
	case "lastUpdate": // most recent first, never-seen last
		sort.SliceStable(out, func(i, j int) bool {
			a, b := out[i].LastUpdate, out[j].LastUpdate
			if a == nil || b == nil {
				return a != nil && b == nil
			}
			return a.After(*b)
		})
	case "status":
		sort.SliceStable(out, func(i, j int) bool { return connRank[out[i].Connection] < connRank[out[j].Connection] })
	case "motion":
		sort.SliceStable(out, func(i, j int) bool { return motionRank[out[i].Motion] < motionRank[out[j].Motion] })
	}
	positions := snap.Positions[:0:0]
	for _, p := range snap.Positions {
		if keep[p.DeviceID] {
			positions = append(positions, p)
		}
	}
	snap.Devices, snap.Positions = out, positions
	return snap
}

// ---------------------------------------------------------------- favorites (TC-07-004)

// MaxFavorites bounds the favorites list per user.
const MaxFavorites = 1000

// Favorites is the GET/PUT /tracking/favorites body.
type Favorites struct {
	DeviceIDs []uuid.UUID `json:"deviceIds"`
}

func (s *Service) favoriteSet(ctx context.Context, p *auth.Principal) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	if s.d.DB == nil || p.UserID == uuid.Nil {
		return out, nil
	}
	err := s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT device_id FROM tracking_favorites WHERE tenant_id=$1 AND user_id=$2`, p.TenantID, p.UserID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			out[id] = true
		}
		return rows.Err()
	})
	return out, err
}

// GetFavorites returns the principal's favorites that are still visible.
func (s *Service) GetFavorites(ctx context.Context) (Favorites, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return Favorites{}, err
	}
	favs, err := s.favoriteSet(ctx, p)
	if err != nil {
		return Favorites{}, err
	}
	ids, all, err := s.d.DeviceAccess.VisibleDevices(ctx, p)
	if err != nil {
		return Favorites{}, err
	}
	vis := map[uuid.UUID]bool{}
	for _, id := range ids {
		vis[id] = true
	}
	out := Favorites{DeviceIDs: []uuid.UUID{}}
	for id := range favs {
		if all || vis[id] {
			out.DeviceIDs = append(out.DeviceIDs, id)
		}
	}
	sort.Slice(out.DeviceIDs, func(i, j int) bool { return out.DeviceIDs[i].String() < out.DeviceIDs[j].String() })
	return out, nil
}

// SetFavorites replaces the principal's favorites. Favorites are personal
// UI state, so read-only and viewer accounts may maintain them too; every
// device must be visible to the principal (404 otherwise).
func (s *Service) SetFavorites(ctx context.Context, in Favorites) (Favorites, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return Favorites{}, err
	}
	if s.d.DB == nil {
		return Favorites{}, httpx.Unavailable("favorites storage not configured")
	}
	if len(in.DeviceIDs) > MaxFavorites {
		return Favorites{}, httpx.Invalid("deviceIds", "at most 1000 favorites")
	}
	uniq := map[uuid.UUID]bool{}
	for _, id := range in.DeviceIDs {
		if id == uuid.Nil {
			return Favorites{}, httpx.Invalid("deviceIds", "invalid device id")
		}
		uniq[id] = true
	}
	ids := make([]uuid.UUID, 0, len(uniq))
	for id := range uniq {
		ids = append(ids, id)
	}
	if len(ids) > 0 {
		visible, all, err := s.d.DeviceAccess.VisibleDevices(ctx, p)
		if err != nil {
			return Favorites{}, err
		}
		vis := map[uuid.UUID]bool{}
		for _, id := range visible {
			vis[id] = true
		}
		infos, err := s.d.Devices.GetMany(ctx, p.TenantID, ids) // tenant scoped existence
		if err != nil {
			return Favorites{}, err
		}
		exists := map[uuid.UUID]bool{}
		for _, d := range infos {
			exists[d.ID] = true
		}
		for _, id := range ids {
			if !exists[id] || (!all && !vis[id]) {
				return Favorites{}, httpx.NotFound("device")
			}
		}
	}
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM tracking_favorites WHERE tenant_id=$1 AND user_id=$2 AND NOT (device_id = ANY($3))`,
			p.TenantID, p.UserID, ids); err != nil {
			return err
		}
		if len(ids) > 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO tracking_favorites (tenant_id, user_id, device_id)
				SELECT $1, $2, unnest($3::uuid[]) ON CONFLICT DO NOTHING`, p.TenantID, p.UserID, ids); err != nil {
				return err
			}
		}
		e := audit.FromContext(ctx, "tracking.favorites", "user", p.UserID.String())
		e.Details = map[string]any{"count": len(ids)}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return Favorites{}, err
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	return Favorites{DeviceIDs: ids}, nil
}

// ---------------------------------------------------------------- map config (TC-07-006)

// MapLayer is one base or overlay layer offered by the map.
type MapLayer struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Type        string   `json:"type"` // raster|vector
	URL         string   `json:"url"`
	Attribution string   `json:"attribution,omitempty"`
	MinZoom     int      `json:"minZoom,omitempty"`
	MaxZoom     int      `json:"maxZoom,omitempty"`
	Overlay     bool     `json:"overlay,omitempty"`
	Default     bool     `json:"default,omitempty"`
	Source      string   `json:"source,omitempty"` // xyz|wms for tenant overlays
	Opacity     *float64 `json:"opacity,omitempty"`
	Position    int      `json:"position,omitempty"`
	// Basemap catalogue fields (config map.basemaps).
	Basemap bool   `json:"basemap,omitempty"`
	Dark    bool   `json:"dark,omitempty"`
	Preview string `json:"preview,omitempty"`
}

// Overlay is a tenant overlay layer (managed by the poi module, /map/layers).
type Overlay struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	URLTemplate string  `json:"urlTemplate"`
	Type        string  `json:"type"` // xyz|wms
	Attribution string  `json:"attribution"`
	MinZoom     int     `json:"minZoom"`
	MaxZoom     int     `json:"maxZoom"`
	Opacity     float64 `json:"opacity"`
	Position    int     `json:"position"`
}

// OverlaySource lists a tenant's overlay layers (adapter over the poi module).
type OverlaySource interface {
	Overlays(ctx context.Context, tenant uuid.UUID) ([]Overlay, error)
}

// overlayLayers converts valid tenant overlays into map layers ordered by position.
func (s *Service) overlayLayers(ctx context.Context, tenant uuid.UUID) []MapLayer {
	if s.d.Overlays == nil {
		return nil
	}
	ovs, err := s.d.Overlays.Overlays(ctx, tenant)
	if err != nil {
		s.d.Log.Warn("overlay layers unavailable", "err", err)
		return nil // the base map must still load
	}
	sort.SliceStable(ovs, func(i, j int) bool { return ovs[i].Position < ovs[j].Position })
	var out []MapLayer
	for _, o := range ovs {
		if o.ID == "" || !validMapURL(o.URLTemplate) || (o.Type != "xyz" && o.Type != "wms") {
			s.d.Log.Warn("invalid overlay layer ignored", "id", o.ID)
			continue
		}
		l := MapLayer{ID: "overlay:" + o.ID, Name: o.Name, Type: "raster", URL: o.URLTemplate, Attribution: o.Attribution,
			MinZoom: o.MinZoom, MaxZoom: o.MaxZoom, Overlay: true, Source: o.Type, Position: o.Position}
		if o.Opacity > 0 && o.Opacity <= 1 {
			op := o.Opacity
			l.Opacity = &op
		}
		out = append(out, l)
	}
	return out
}

// MapConfig is GET /tracking/map-config.
type MapConfig struct {
	Defaults struct {
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
		Zoom      float64 `json:"zoom"`
	} `json:"defaults"`
	StyleURL    string     `json:"styleUrl,omitempty"`
	TileURL     string     `json:"tileUrl,omitempty"`
	Attribution string     `json:"attribution"`
	Layers      []MapLayer `json:"layers"`
	// Clustering hints for marker clustering in the UI.
	Clustering struct {
		Enabled bool `json:"enabled"`
		MaxZoom int  `json:"maxZoom"`
		Radius  int  `json:"radius"`
	} `json:"clustering"`
}

func validMapURL(s string) bool {
	if s == "" {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// offerLayers applies the admin setting map.layers (basemap ids, in order,
// first = default) to the base layers. Unknown ids are ignored; when none
// match, every base layer stays available so a bad value cannot hide the map.
func offerLayers(base []MapLayer, ids []string, log *slog.Logger) []MapLayer {
	if len(ids) == 0 {
		return base
	}
	byID := make(map[string]MapLayer, len(base))
	for _, l := range base {
		byID[l.ID] = l
	}
	out := make([]MapLayer, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		l, ok := byID[id]
		if !ok || seen[id] {
			if !ok {
				log.Warn("map.layers: unknown basemap id ignored", "id", id)
			}
			continue
		}
		seen[id] = true
		l.Default = len(out) == 0
		out = append(out, l)
	}
	if len(out) == 0 {
		return base
	}
	return out
}

// GetMapConfig merges config.Map with server settings map.* (admin module).
// Invalid settings are ignored (and logged) so a bad value cannot break the map.
func (s *Service) GetMapConfig(ctx context.Context) (MapConfig, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return MapConfig{}, err
	}
	c := s.d.Map
	var out MapConfig
	out.Defaults.Latitude, out.Defaults.Longitude, out.Defaults.Zoom = c.DefaultLatitude, c.DefaultLongitude, c.DefaultZoom
	out.StyleURL, out.TileURL, out.Attribution = c.StyleURL, c.TileURL, c.Attribution
	out.Clustering.Enabled, out.Clustering.MaxZoom, out.Clustering.Radius = c.Clustering, 12, 48
	var offered []string // map.layers: basemap ids to offer, in order
	if st := s.d.Settings; st != nil {
		get := func(key string, dst any) bool {
			ok, err := st.Get(ctx, key, dst)
			if err != nil {
				s.d.Log.Warn("map setting unreadable", "key", key, "err", err)
				return false
			}
			return ok
		}
		var f float64
		if get("map.defaultLatitude", &f) && f >= -90 && f <= 90 {
			out.Defaults.Latitude = f
		}
		if get("map.defaultLongitude", &f) && f >= -180 && f <= 180 {
			out.Defaults.Longitude = f
		}
		if get("map.defaultZoom", &f) && f >= 0 && f <= 22 {
			out.Defaults.Zoom = f
		}
		var str string
		if get("map.styleUrl", &str) && validMapURL(str) {
			out.StyleURL = str
		}
		if get("map.tileUrl", &str) && validMapURL(str) {
			out.TileURL = str
		}
		if get("map.attribution", &str) && len(str) <= 500 {
			out.Attribution = str
		}
		var ids []string
		if get("map.layers", &ids) {
			for _, id := range ids {
				if id = strings.TrimSpace(id); id != "" {
					offered = append(offered, id)
				}
			}
		}
		var cl bool
		if get("map.clustering", &cl) {
			out.Clustering.Enabled = cl
		}
	}
	base := []MapLayer{}
	if out.StyleURL != "" {
		base = append(base, MapLayer{ID: "style", Name: "Default", Type: "vector", URL: out.StyleURL, Attribution: out.Attribution})
	}
	catalogue := map[string]bool{}
	for _, b := range s.d.Map.Basemaps {
		if !b.Disabled && b.URL != "" {
			catalogue[b.URL] = true
		}
	}
	if out.TileURL != "" && !catalogue[out.TileURL] {
		base = append(base, MapLayer{ID: "tiles", Name: "Tiles", Type: "raster", URL: out.TileURL, Attribution: out.Attribution, MaxZoom: 19})
	}
	// selectable basemap catalogue (key-less providers by default)
	for _, b := range s.d.Map.Basemaps {
		if b.Disabled || b.URL == "" || b.ID == "" {
			continue
		}
		base = append(base, MapLayer{ID: b.ID, Name: b.Name, Type: b.Type, URL: b.URL, Attribution: b.Attribution,
			MaxZoom: b.MaxZoom, Basemap: true, Dark: b.Dark, Preview: b.Preview,
			Default: s.d.Map.DefaultBasemap != "" && b.ID == s.d.Map.DefaultBasemap})
	}
	out.Layers = append(offerLayers(base, offered, s.d.Log), s.overlayLayers(ctx, p.TenantID)...)
	hasDefault := false
	for _, l := range out.Layers {
		hasDefault = hasDefault || (l.Default && !l.Overlay)
	}
	for i := range out.Layers {
		if !hasDefault && !out.Layers[i].Overlay {
			out.Layers[i].Default, hasDefault = true, true
		}
	}
	if out.Layers == nil {
		out.Layers = []MapLayer{}
	}
	return out, nil
}
