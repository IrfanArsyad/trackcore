package history

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// Matcher snaps a route to roads (implemented by the location module's
// OSRMMatcher). Returned positions carry provenance attributes
// ("matched", "rawLatitude", "rawLongitude").
type Matcher interface {
	MatchPositions(ctx context.Context, ps []contracts.Position) ([]contracts.Position, error)
	Provenance() string
}

// Deps are the constructor dependencies of the history service.
type Deps struct {
	DeviceAccess auth.DeviceAccess
	Devices      contracts.DeviceDirectory
	Positions    contracts.PositionReader
	Trips        contracts.TripReader  // optional: stop markers from the trips module
	Events       contracts.EventReader // optional: event markers
	Matcher      Matcher               // optional: ?matched=true
	Tracking     config.TrackingConfig // maxQueryRange, maxPageSize
	TripsConfig  config.TripsConfig    // fallback stop detection thresholds
	// SpeedBands are ascending km/h thresholds (default 20, 60, 90).
	SpeedBands []float64
	// MaxExportPoints bounds one export (default 50000).
	MaxExportPoints int
	Log             *slog.Logger
}

// Service implements route queries and exports.
type Service struct{ d Deps }

// NewService constructs the service.
func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if len(d.SpeedBands) == 0 {
		d.SpeedBands = DefaultBands
	}
	if d.MaxExportPoints <= 0 {
		d.MaxExportPoints = 50000
	}
	if d.Tracking.MaxPageSize <= 0 {
		d.Tracking.MaxPageSize = 5000
	}
	if d.Tracking.MaxQueryRange.Duration <= 0 {
		d.Tracking.MaxQueryRange.Duration = 31 * 24 * time.Hour
	}
	if d.TripsConfig.SpeedThreshold <= 0 {
		d.TripsConfig.SpeedThreshold = 0.5
	}
	if d.TripsConfig.MinimalParkingDuration.Duration <= 0 {
		d.TripsConfig.MinimalParkingDuration.Duration = 5 * time.Minute
	}
	return &Service{d: d}
}

// MaxTolerance bounds the simplification tolerance (metres).
const MaxTolerance = 5000.0

// DefaultTolerance is used when simplify=true without tolerance (metres).
const DefaultTolerance = 10.0

// RouteQuery is GET /history/route.
type RouteQuery struct {
	DeviceID  uuid.UUID
	From, To  time.Time
	Limit     int
	Cursor    *contracts.Cursor
	Simplify  bool
	Tolerance float64
	Matched   bool
	Bands     []float64
	Seek      *time.Time
}

// authorize checks device read access within the principal's tenant.
func (s *Service) authorize(ctx context.Context, device uuid.UUID) (*auth.Principal, contracts.DeviceInfo, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, contracts.DeviceInfo{}, err
	}
	if err := s.d.DeviceAccess.CanReadDevice(ctx, p, device); err != nil {
		return nil, contracts.DeviceInfo{}, err
	}
	info, err := s.d.Devices.Get(ctx, p.TenantID, device)
	if err != nil {
		if errors.Is(err, httpx.ErrNotFound) || database.IsNoRows(err) {
			return nil, info, httpx.NotFound("device")
		}
		return nil, info, err
	}
	return p, info, nil
}

func (s *Service) checkRange(from, to time.Time) error {
	if from.IsZero() || to.IsZero() {
		return httpx.Invalid("from", "from and to are required")
	}
	if !to.After(from) {
		return httpx.Invalid("to", "must be after from")
	}
	if to.Sub(from) > s.d.Tracking.MaxQueryRange.Duration {
		return httpx.Invalid("to", "range exceeds maximum of "+s.d.Tracking.MaxQueryRange.Duration.String())
	}
	return nil
}

// ValidateBands checks custom band thresholds (ascending, positive, ≤ 10).
func ValidateBands(b []float64) error {
	if len(b) > 10 {
		return httpx.Invalid("bands", "at most 10 thresholds")
	}
	for i, v := range b {
		if !(v > 0) || v > 2000 || (i > 0 && v <= b[i-1]) {
			return httpx.Invalid("bands", "thresholds must be ascending positive km/h values")
		}
	}
	return nil
}

// Route builds one page of the historical route (TC-08-001..004, 006).
func (s *Service) Route(ctx context.Context, q RouteQuery) (Route, error) {
	p, _, err := s.authorize(ctx, q.DeviceID)
	if err != nil {
		return Route{}, err
	}
	if err := s.checkRange(q.From, q.To); err != nil {
		return Route{}, err
	}
	thresholds := q.Bands
	if len(thresholds) == 0 {
		thresholds = s.d.SpeedBands
	}
	if err := ValidateBands(thresholds); err != nil {
		return Route{}, err
	}
	if q.Tolerance < 0 || q.Tolerance > MaxTolerance {
		return Route{}, httpx.Invalid("tolerance", "must be between 0 and 5000 metres")
	}
	if q.Simplify && q.Tolerance == 0 {
		q.Tolerance = DefaultTolerance
	}
	if q.Matched && s.d.Matcher == nil {
		return Route{}, httpx.Invalid("matched", "map matching is not enabled")
	}
	limit := q.Limit
	if limit <= 0 || limit > s.d.Tracking.MaxPageSize {
		limit = s.d.Tracking.MaxPageSize
	}
	raw, err := s.d.Positions.Range(ctx, p.TenantID, q.DeviceID, q.From, q.To, limit+1, q.Cursor)
	if err != nil {
		return Route{}, err
	}
	r := Route{DeviceID: q.DeviceID, From: q.From, To: q.To, Bands: buildBands(thresholds), Points: []Point{},
		Segments: []Segment{}, Stops: []StopMarker{}, Events: []EventMarker{}}
	if len(raw) > limit {
		raw = raw[:limit]
		last := raw[len(raw)-1]
		r.NextCursor = encodeCursor(contracts.Cursor{FixTime: last.FixTime, ID: last.ID})
	}
	r.Stats = computeStats(raw, s.d.TripsConfig.SpeedThreshold)
	r.Stats.Partial = r.NextCursor != "" || q.Cursor != nil
	if len(raw) == 0 {
		r.Timeline = timeline(nil, q.Seek)
		return r, nil
	}
	if q.Matched {
		matched, err := s.d.Matcher.MatchPositions(ctx, raw)
		if err != nil {
			s.d.Log.Warn("map matching failed; returning raw route", "device", q.DeviceID, "err", err)
			r.MatchError = "map matching unavailable"
		} else if len(matched) == len(raw) {
			raw = matched
			r.Matched = s.d.Matcher.Provenance()
		}
	}
	pts := make([]Point, len(raw))
	byID := make(map[int64]int, len(raw))
	for i, pos := range raw {
		m, _ := pos.Attributes["matched"].(string)
		pts[i] = Point{ID: pos.ID, T: pos.FixTime, Lat: pos.Latitude, Lon: pos.Longitude, Speed: pos.Speed, Course: pos.Course, Matched: m != ""}
		byID[pos.ID] = i
	}
	// page window for markers
	winFrom, winTo := q.From, q.To
	if q.Cursor != nil {
		winFrom = raw[0].FixTime
	}
	if r.NextCursor != "" {
		winTo = raw[len(raw)-1].FixTime.Add(time.Microsecond)
	}
	keep := map[int]bool{}

	// stops: trips module when available, local detection otherwise
	if s.d.Trips != nil {
		stops, err := s.d.Trips.Stops(ctx, p.TenantID, q.DeviceID, winFrom, winTo)
		if err != nil {
			return Route{}, err
		}
		for _, st := range stops {
			idx, ok := byID[st.PositionID]
			if !ok {
				idx = nearestIndex(pts, st.StartTime)
				if st.StartTime.Before(pts[0].T) || st.StartTime.After(pts[len(pts)-1].T) {
					idx = -1
				}
			}
			r.Stops = append(r.Stops, StopMarker{StartTime: st.StartTime, EndTime: st.EndTime, Duration: st.Duration,
				Latitude: st.Latitude, Longitude: st.Longitude, PositionID: st.PositionID, PointIndex: idx, Address: st.Address, Source: "trips"})
		}
	} else {
		r.Stops = append(r.Stops, detectStops(raw, s.d.TripsConfig.SpeedThreshold, s.d.TripsConfig.MinimalParkingDuration.Duration)...)
	}
	for _, st := range r.Stops {
		if st.PointIndex >= 0 {
			pts[st.PointIndex].Stop = true
			keep[st.PointIndex] = true
		}
	}

	// events
	if s.d.Events != nil {
		evs, err := s.d.Events.Range(ctx, p.TenantID, []uuid.UUID{q.DeviceID}, nil, winFrom, winTo, 1000, 0)
		if err != nil {
			return Route{}, err
		}
		for _, ev := range evs {
			if ev.DeviceID != q.DeviceID {
				continue
			}
			m := EventMarker{ID: ev.ID, Type: ev.Type, EventTime: ev.EventTime, PositionID: ev.PositionID, PointIndex: -1, Attributes: ev.Attributes}
			if ev.PositionID != nil {
				if idx, ok := byID[*ev.PositionID]; ok {
					m.PointIndex = idx
					lat, lon := pts[idx].Lat, pts[idx].Lon
					m.Latitude, m.Longitude = &lat, &lon
					if pts[idx].Event == "" {
						pts[idx].Event = ev.Type
					}
					keep[idx] = true
				}
			}
			r.Events = append(r.Events, m)
		}
		sort.SliceStable(r.Events, func(i, j int) bool { return r.Events[i].EventTime.Before(r.Events[j].EventTime) })
	}

	// simplification preserving first/last, stops and event points
	if q.Simplify {
		kept := simplify(pts, q.Tolerance, keep)
		remap := make(map[int]int, len(kept))
		out := make([]Point, len(kept))
		for ni, oi := range kept {
			remap[oi] = ni
			out[ni] = pts[oi]
		}
		for i := range r.Stops {
			if r.Stops[i].PointIndex >= 0 {
				r.Stops[i].PointIndex = remap[r.Stops[i].PointIndex]
			}
		}
		for i := range r.Events {
			if r.Events[i].PointIndex >= 0 {
				r.Events[i].PointIndex = remap[r.Events[i].PointIndex]
			}
		}
		pts = out
		r.Simplified, r.Tolerance = true, q.Tolerance
	}
	r.Points = pts
	r.Stats.SimplifiedPoints = len(pts)
	r.Segments = segments(pts, thresholds, r.Bands)
	r.Timeline = timeline(pts, q.Seek)
	return r, nil
}

func timeline(pts []Point, seek *time.Time) Timeline {
	var t Timeline
	if len(pts) > 0 {
		start, end := pts[0].T, pts[len(pts)-1].T
		t.Start, t.End = &start, &end
		t.Duration = int64(end.Sub(start).Seconds())
	}
	if seek != nil {
		i := seekIndex(pts, *seek)
		t.SeekIndex = &i
	}
	return t
}
