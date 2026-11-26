// Package location implements TC-22: reverse geocoding provider
// abstraction (contracts.Geocoder) with per-provider rate limiting, LRU +
// database cache, timeout and circuit breaker; address formatting and
// localization; LBS / Wi-Fi geolocation as a position enricher; and
// optional OSRM map matching with explicit provenance. Reverse geocoding of
// ingested positions runs asynchronously as an outbox consumer so provider
// latency or outages never block ingestion.
package location

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/egress"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/module"
	"trackcore/internal/core/outbox"
	"trackcore/internal/core/scheduler"
)

// Deps are the constructor dependencies of the location module.
type Deps struct {
	DB          *database.DB             // optional: persistent geocode cache
	Positions   contracts.PositionReader // required for the geocoding consumer
	Egress      egress.Policy
	Geocoder    config.GeocoderConfig
	Geolocation config.GeolocationConfig
	MapMatching config.MapMatchingConfig
	Log         *slog.Logger
	Now         func() time.Time
	// GeocoderOptions overrides resilience tuning (tests).
	GeocoderOptions GeocoderOptions
}

// Module wires geocoding, geolocation and map matching.
type Module struct {
	module.Base
	d          Deps
	Geocoder   *Geocoder            // nil when misconfigured
	Enricher   *GeolocationEnricher // nil when geolocation disabled
	Matcher    *OSRMMatcher         // nil when map matching disabled
	configErrs []error
}

// New constructs the module. Configuration errors of optional providers
// are reported by Start (fail fast) instead of panicking here.
func New(d Deps) *Module {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	m := &Module{d: d}
	o := d.GeocoderOptions
	if o.DB == nil {
		o.DB = d.DB
	}
	if o.Log == nil {
		o.Log = d.Log
	}
	if o.Now == nil {
		o.Now = d.Now
	}
	if d.Geocoder.Enabled {
		g, err := NewGeocoder(d.Geocoder, d.Egress, o)
		if err != nil {
			m.configErrs = append(m.configErrs, err)
		}
		m.Geocoder = g
	}
	if d.Geolocation.Enabled {
		loc, err := NewLocator(d.Geolocation, d.Egress)
		if err != nil {
			m.configErrs = append(m.configErrs, err)
		} else {
			m.Enricher = NewGeolocationEnricher(d.Geolocation, loc, d.Log, d.Now)
		}
	}
	if mm, err := NewOSRMMatcher(d.MapMatching, d.Egress); err != nil {
		m.configErrs = append(m.configErrs, err)
	} else {
		m.Matcher = mm
	}
	return m
}

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "location", Version: "1.0.0", Required: false,
		Dependencies: []string{"positions"},
		Permissions:  []string{"location:geocode"},
		Routes:       []string{"/api/v1/location/geocode"},
		OwnedTables:  []string{"geocode_cache"},
		Description:  "Reverse geocoding, LBS/Wi-Fi geolocation and map matching",
	}
}

// Start fails on invalid provider configuration.
func (m *Module) Start(context.Context) error { return errors.Join(m.configErrs...) }

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	r.Get("/location/geocode", m.handleGeocode)
}

// Enrichers implements module.EnricherProvider.
func (m *Module) Enrichers() []contracts.PositionEnricher {
	if m.Enricher == nil {
		return nil
	}
	return []contracts.PositionEnricher{m.Enricher}
}

// Consumers implements module.ConsumerProvider: asynchronous reverse
// geocoding of live positions (disabled with geocoder.ignorePositions or
// geocoder.onRequest, as upstream).
func (m *Module) Consumers() []outbox.Consumer {
	if !m.d.Geocoder.Enabled || m.d.Geocoder.IgnorePositions || m.d.Geocoder.OnRequest || m.Geocoder == nil || m.d.Positions == nil {
		return nil
	}
	return []outbox.Consumer{{Name: "location.geocoder", Topics: []string{contracts.TopicPositionCreated},
		Concurrency: 4, Handler: m.handlePositionCreated}}
}

// Jobs implements module.JobProvider (persistent cache purge).
func (m *Module) Jobs() []scheduler.Job {
	if m.Geocoder == nil || m.d.DB == nil {
		return nil
	}
	return []scheduler.Job{{Name: "location.geocodeCachePurge", Every: 24 * time.Hour, Timeout: 10 * time.Minute,
		Run: func(ctx context.Context) error { _, err := m.Geocoder.PurgeCache(ctx); return err }}}
}

// handlePositionCreated geocodes the live position (port of upstream
// GeocoderHandler incl. geocoder.reuseDistance and
// geocoder.processInvalidPositions). Provider failures are logged and the
// event is completed: geocoding is best-effort and must not build a backlog
// while a provider is offline (addresses can be fetched on request later).
func (m *Module) handlePositionCreated(ctx context.Context, e eventbus.Envelope) error {
	var pc contracts.PositionCreated
	if err := e.Decode(&pc); err != nil {
		return outbox.Permanent(err)
	}
	p := pc.Position
	if !pc.Latest || p.ID == 0 || (p.Address != nil && *p.Address != "") {
		return nil
	}
	if !p.Valid && !m.d.Geocoder.ProcessInvalid {
		return nil
	}
	tenant := e.Tenant()
	if tenant != p.TenantID {
		return outbox.Permanent(errors.New("location: envelope tenant mismatch"))
	}
	if rd := m.d.Geocoder.ReuseDistance; rd > 0 {
		prev, err := m.d.Positions.Previous(ctx, tenant, p.DeviceID, p.FixTime)
		if err != nil {
			return err // database problem: retry with backoff
		}
		if prev != nil && prev.Address != nil && *prev.Address != "" && p.Distance <= rd {
			return m.d.Positions.UpdateAddress(ctx, tenant, p.ID, p.FixTime, *prev.Address)
		}
	}
	addr, err := m.Geocoder.Reverse(ctx, p.Latitude, p.Longitude, m.d.Geocoder.Language)
	if err != nil {
		m.d.Log.Debug("reverse geocoding skipped", "device", p.DeviceID, "err", err)
		return nil
	}
	return m.d.Positions.UpdateAddress(ctx, tenant, p.ID, p.FixTime, addr)
}

// GeocodeResponse is returned by GET /location/geocode.
type GeocodeResponse struct {
	Address   string  `json:"address"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Language  string  `json:"language,omitempty"`
	Provider  string  `json:"provider"`
}

func (m *Module) handleGeocode(w http.ResponseWriter, r *http.Request) {
	if _, err := auth.Require(r.Context()); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validation
	lat, err1 := strconv.ParseFloat(r.URL.Query().Get("lat"), 64)
	lon, err2 := strconv.ParseFloat(r.URL.Query().Get("lon"), 64)
	v.Check(err1 == nil && !math.IsNaN(lat) && lat >= -90 && lat <= 90, "lat", "must be a latitude in [-90,90]")
	v.Check(err2 == nil && !math.IsNaN(lon) && lon >= -180 && lon <= 180, "lon", "must be a longitude in [-180,180]")
	lang := r.URL.Query().Get("lang")
	v.Check(lang == "" || ValidLanguage(lang), "lang", "invalid language tag")
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if m.Geocoder == nil || !m.Geocoder.Enabled() {
		httpx.WriteError(w, r, httpx.Unavailable("reverse geocoding is not enabled"))
		return
	}
	if lang == "" {
		if p, ok := auth.FromContext(r.Context()); ok && p.Language != "" && ValidLanguage(p.Language) {
			lang = p.Language
		}
	}
	addr, err := m.Geocoder.Reverse(r.Context(), lat, lon, lang)
	switch {
	case err == nil:
	case errors.Is(err, ErrRateLimited):
		w.Header().Set("Retry-After", "1")
		httpx.WriteError(w, r, httpx.ErrRateLimited)
		return
	case errors.Is(err, ErrNoAddress):
		httpx.WriteError(w, r, httpx.NotFound("address"))
		return
	case errors.Is(err, httpx.ErrValidation):
		httpx.WriteError(w, r, err)
		return
	default:
		m.d.Log.Warn("reverse geocoding failed", "err", err)
		httpx.WriteError(w, r, httpx.Unavailable("geocoding provider unavailable"))
		return
	}
	if lang == "" {
		lang = m.d.Geocoder.Language
	}
	httpx.OK(w, GeocodeResponse{Address: addr, Latitude: lat, Longitude: lon, Language: lang, Provider: m.Geocoder.Provider()})
}
