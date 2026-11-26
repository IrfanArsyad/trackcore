package location

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/egress"
)

// Optional map matching with explicit provenance (TC-22-005).
//
// OSRMMatcher snaps a route to the road network through the OSRM /match
// service. Matching is never applied to stored data: it is computed on
// request (GET /history/route?matched=true) and every snapped point carries
// provenance attributes:
//
//	matched     = "osrm"
//	rawLatitude / rawLongitude = original coordinates
//
// Points OSRM could not match keep their raw coordinates without the
// "matched" attribute. Upstream Traccar's map matcher (TraccarMapMatcher,
// single-point /snap) rewrites positions during ingestion; TrackCore keeps
// raw data authoritative instead.

// MaxMatchPoints is the OSRM default max-matching-size per request.
const MaxMatchPoints = 100

// ProvenanceOSRM is the value of the "matched" attribute.
const ProvenanceOSRM = "osrm"

// OSRMMatcher implements the history module's matcher interface.
type OSRMMatcher struct {
	base    string
	profile string
	policy  egress.Policy
	client  *http.Client
	breaker *breaker
	key     string // mapMatching.key (sent as "key", redacted from errors)
}

// NewOSRMMatcher builds a matcher for mapMatching.url (e.g.
// http://osrm:5000). Returns nil, nil when map matching is disabled.
func NewOSRMMatcher(cfg config.MapMatchingConfig, policy egress.Policy) (*OSRMMatcher, error) {
	if !cfg.Enabled {
		return nil, nil
	}
	if p := strings.ToLower(cfg.Provider); p != "" && p != "osrm" {
		return nil, fmt.Errorf("location: unknown map matching provider %q (osrm)", cfg.Provider)
	}
	if cfg.URL == "" {
		return nil, errors.New("location: mapMatching.url required")
	}
	if _, err := policy.ValidateURL(cfg.URL); err != nil {
		return nil, fmt.Errorf("location: mapMatching.url: %w", err)
	}
	if cfg.Timeout.Duration > 0 && (policy.Timeout <= 0 || policy.Timeout > cfg.Timeout.Duration) {
		policy.Timeout = cfg.Timeout.Duration
	}
	return &OSRMMatcher{base: strings.TrimSuffix(cfg.URL, "/"), profile: "driving", policy: policy,
		client: policy.Client(), breaker: newBreaker(5, 0, nil), key: cfg.Key.Get()}, nil
}

// Provenance returns the provenance label of matched points.
func (m *OSRMMatcher) Provenance() string { return ProvenanceOSRM }

// MatchPositions returns copies of ps snapped to roads (see package docs).
func (m *OSRMMatcher) MatchPositions(ctx context.Context, ps []contracts.Position) ([]contracts.Position, error) {
	out := make([]contracts.Position, len(ps))
	copy(out, ps)
	for start := 0; start < len(ps); start += MaxMatchPoints {
		end := start + MaxMatchPoints
		if end > len(ps) {
			end = len(ps)
		}
		if end-start < 2 {
			continue // OSRM needs at least two coordinates
		}
		if err := m.breaker.allow(); err != nil {
			return nil, err
		}
		if err := m.matchChunk(ctx, out[start:end]); err != nil {
			m.breaker.failure()
			return nil, err
		}
		m.breaker.success()
	}
	return out, nil
}

func (m *OSRMMatcher) matchChunk(ctx context.Context, ps []contracts.Position) error {
	coords := make([]string, len(ps))
	stamps := make([]string, len(ps))
	var prev int64
	for i, p := range ps {
		coords[i] = strconv.FormatFloat(p.Longitude, 'f', 6, 64) + "," + strconv.FormatFloat(p.Latitude, 'f', 6, 64)
		ts := p.FixTime.Unix()
		if i > 0 && ts <= prev {
			ts = prev + 1 // OSRM requires strictly increasing timestamps
		}
		prev = ts
		stamps[i] = strconv.FormatInt(ts, 10)
	}
	u, err := withQuery(m.base+"/match/v1/"+m.profile+"/"+strings.Join(coords, ";"), [][2]string{
		{"timestamps", strings.Join(stamps, ";")}, {"overview", "false"}, {"steps", "false"}, {"gaps", "split"}, {"key", m.key}})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := m.policy.Do(m.client, req)
	if err != nil {
		return redact(err, m.key)
	}
	defer resp.Body.Close()
	b, err := m.policy.ReadBody(resp)
	if err != nil {
		return err
	}
	var r struct {
		Code        string `json:"code"`
		Message     string `json:"message"`
		Tracepoints []*struct {
			Location []float64 `json:"location"`
		} `json:"tracepoints"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return fmt.Errorf("location: osrm status %d: invalid response", resp.StatusCode)
	}
	if r.Code != "Ok" {
		if r.Code == "NoMatch" {
			return nil // nothing snapped: keep raw coordinates
		}
		return fmt.Errorf("location: osrm %s: %s", r.Code, truncate(r.Message, 200))
	}
	if len(r.Tracepoints) != len(ps) {
		return fmt.Errorf("location: osrm returned %d tracepoints for %d coordinates", len(r.Tracepoints), len(ps))
	}
	for i, tp := range r.Tracepoints {
		if tp == nil || len(tp.Location) != 2 {
			continue
		}
		p := &ps[i]
		attrs := make(map[string]any, len(p.Attributes)+3)
		for k, v := range p.Attributes {
			attrs[k] = v
		}
		attrs["matched"] = ProvenanceOSRM
		attrs["rawLatitude"], attrs["rawLongitude"] = p.Latitude, p.Longitude
		p.Attributes = attrs
		p.Longitude, p.Latitude = tp.Location[0], tp.Location[1]
	}
	return nil
}
