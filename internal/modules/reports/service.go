package reports

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// Deps are the constructor dependencies of the reports service. Report data
// is read exclusively through contracts readers; nil optional readers make
// the dependent report kinds return 503 unavailable.
type Deps struct {
	DB           *database.DB
	DeviceAccess auth.DeviceAccess
	Access       auth.Access // scheduled-report links, geofence/driver/calendar visibility
	Devices      contracts.DeviceDirectory
	Positions    contracts.PositionReader
	Events       contracts.EventReader
	Trips        contracts.TripReader
	Geofences    contracts.GeofenceReader
	Drivers      contracts.DriverReader
	Maintenance  contracts.MaintenanceReader
	Calendars    contracts.CalendarEvaluator // optional
	Users        contracts.UserDirectory     // optional (unit/language preferences)
	Mailer       contracts.Mailer            // optional (scheduled reports)
	Config       config.ReportsConfig
	// MotionSpeedThreshold (m/s) separates moving from stationary positions
	// for average speeds; default 0.5 (config events.motionSpeedThreshold).
	MotionSpeedThreshold float64
	DataDir              string // report files under <DataDir>/reports
	// Workers is the background job concurrency (default 2).
	Workers int
	Log     *slog.Logger
	Now     func() time.Time
}

// Service implements synchronous reports, background jobs and schedules.
type Service struct {
	d   Deps
	log *slog.Logger
	dir string

	wake   chan struct{}
	mu     sync.Mutex
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewService constructs the service with defaults applied.
func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	def := config.Default().Reports
	if d.Config.MaxRange.Duration <= 0 {
		d.Config.MaxRange = def.MaxRange
	}
	if d.Config.MaxRows <= 0 {
		d.Config.MaxRows = def.MaxRows
	}
	if d.Config.SyncRowLimit <= 0 {
		d.Config.SyncRowLimit = def.SyncRowLimit
	}
	if d.Config.FileRetention.Duration <= 0 {
		d.Config.FileRetention = def.FileRetention
	}
	if d.MotionSpeedThreshold <= 0 {
		d.MotionSpeedThreshold = 0.5
	}
	if d.Workers <= 0 {
		d.Workers = 2
	}
	if d.DataDir == "" {
		d.DataDir = "./data"
	}
	return &Service{d: d, log: d.Log.With("module", "reports"), dir: filepath.Join(d.DataDir, "reports"),
		wake: make(chan struct{}, 1)}
}

func (s *Service) motionThreshold() float64 { return s.d.MotionSpeedThreshold }

// Run generates a synchronous report for the request principal. The output
// is bounded by reports.syncRowLimit; larger reports must use jobs.
func (s *Service) Run(ctx context.Context, kind Kind, in FiltersInput) (*Report, Prefs, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, Prefs{}, err
	}
	if !kind.Valid() {
		return nil, Prefs{}, httpx.NotFound("report kind")
	}
	prefs := s.prefs(ctx, p)
	f, err := in.Resolve(kind, resolveOpts{defaultTZ: prefs.Location.String(), now: s.d.Now(), maxRange: s.d.Config.MaxRange.Duration})
	if err != nil {
		return nil, prefs, err
	}
	prefs.Location = f.Location()
	limit := s.d.Config.SyncRowLimit
	tooLarge := ErrRowLimit.WithDetails(map[string]any{"limit": limit,
		"hint": "use POST /api/v1/reports/jobs for large reports"})
	rep, err := s.generate(ctx, p, kind, f, &budget{limit: limit, err: tooLarge}, s.d.Config.MaxRows, nil)
	return rep, prefs, err
}

// generate authorizes the device selection and runs the generator.
// scanLimit bounds the positions/events read (summary and statistics scan
// far more rows than they output).
func (s *Service) generate(ctx context.Context, p *auth.Principal, kind Kind, f Filters, out *budget, scanLimit int, progress func(int, int)) (*Report, error) {
	devices, err := s.resolveDevices(ctx, p, f)
	if err != nil {
		return nil, err
	}
	if err := s.checkObjects(ctx, p, f); err != nil {
		return nil, err
	}
	scanErr := ErrRowLimit.WithDetails(map[string]any{"limit": s.d.Config.MaxRows, "hint": "narrow the range or device selection"})
	g := &generator{ctx: ctx, s: s, p: p, f: f, loc: f.Location(), devices: devices, out: out,
		scan: &budget{limit: scanLimit, err: scanErr}, progress: progress}
	return g.run(kind)
}

// resolveDevices returns the selected devices the principal may read:
// explicit deviceIds (404 when not visible) plus devices of the selected
// groups including nested subgroups, intersected with visible devices.
func (s *Service) resolveDevices(ctx context.Context, p *auth.Principal, f Filters) ([]contracts.DeviceInfo, error) {
	if s.d.DeviceAccess == nil || s.d.Devices == nil {
		return nil, httpx.Unavailable("devices module not available")
	}
	visible, all, err := s.d.DeviceAccess.VisibleDevices(ctx, p)
	if err != nil {
		return nil, err
	}
	vis := map[uuid.UUID]bool{}
	for _, id := range visible {
		vis[id] = true
	}
	var ids []uuid.UUID
	for _, id := range f.DeviceIDs {
		if !all && !vis[id] {
			return nil, httpx.NotFound("device")
		}
		ids = append(ids, id)
	}
	if len(f.GroupIDs) > 0 {
		inGroups, err := s.d.Devices.DevicesInGroups(ctx, p.TenantID, f.GroupIDs)
		if err != nil {
			return nil, fmt.Errorf("reports: resolve groups: %w", err)
		}
		for _, id := range inGroups {
			if all || vis[id] {
				ids = append(ids, id)
			}
		}
	}
	ids = dedupe(ids)
	if len(ids) == 0 {
		return []contracts.DeviceInfo{}, nil
	}
	infos, err := s.d.Devices.GetMany(ctx, p.TenantID, ids)
	if err != nil {
		return nil, fmt.Errorf("reports: load devices: %w", err)
	}
	out := make([]contracts.DeviceInfo, 0, len(infos))
	found := map[uuid.UUID]bool{}
	for _, d := range infos {
		if d.TenantID != uuid.Nil && d.TenantID != p.TenantID {
			continue // defensive: never report another tenant's device
		}
		found[d.ID] = true
		out = append(out, d)
	}
	for _, id := range f.DeviceIDs {
		if !found[id] {
			return nil, httpx.NotFound("device") // unknown or other tenant's device
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID.String() < out[j].ID.String()
	})
	return out, nil
}

// checkObjects verifies visibility of explicitly filtered geofences and drivers.
func (s *Service) checkObjects(ctx context.Context, p *auth.Principal, f Filters) error {
	if s.d.Access == nil {
		return nil
	}
	for _, id := range f.GeofenceIDs {
		if err := s.d.Access.CanRead(ctx, p, auth.ObjGeofence, id); err != nil {
			return httpx.NotFound("geofence")
		}
	}
	for _, id := range f.DriverIDs {
		if err := s.d.Access.CanRead(ctx, p, auth.ObjDriver, id); err != nil {
			return httpx.NotFound("driver")
		}
	}
	return nil
}

// prefs derives presentation preferences from the principal and, when
// available, the user's stored preferences.
func (s *Service) prefs(ctx context.Context, p *auth.Principal) Prefs {
	pr := DefaultPrefs()
	tz := p.Timezone
	lang := p.Language
	if s.d.Users != nil && p.UserID != uuid.Nil && p.Method != auth.MethodSystem {
		if u, err := s.d.Users.GetUser(ctx, p.TenantID, p.UserID); err == nil {
			str := func(k string) string { v, _ := u.Preferences[k].(string); return v }
			pr.SpeedUnit, pr.DistanceUnit, pr.VolumeUnit = str("speedUnit"), str("distanceUnit"), str("volumeUnit")
			if lang == "" {
				lang = str("language")
			}
			if tz == "" {
				tz = str("timezone")
			}
		}
	}
	return prefsFrom(pr, lang, tz)
}

func prefsFrom(pr Prefs, lang, tz string) Prefs {
	if len(lang) > 2 {
		lang = lang[:2] // en-US → en
	}
	pr.Language = lang
	if loc, err := loadLocation(tz); err == nil && tz != "" {
		pr.Location = loc
	}
	return pr.normalized()
}

// snapshot is the principal and preferences persisted with jobs and
// schedules so background execution authorizes as the owner.
type snapshot struct {
	Principal auth.Principal `json:"principal"`
	Prefs     prefsSnapshot  `json:"prefs"`
}

type prefsSnapshot struct {
	Language     string `json:"language"`
	SpeedUnit    string `json:"speedUnit"`
	DistanceUnit string `json:"distanceUnit"`
	VolumeUnit   string `json:"volumeUnit"`
	Timezone     string `json:"timezone"`
}

func newSnapshot(p *auth.Principal, pr Prefs) snapshot {
	cp := *p
	cp.SessionID, cp.TokenID = "", uuid.Nil
	return snapshot{Principal: cp, Prefs: prefsSnapshot{Language: pr.Language, SpeedUnit: pr.SpeedUnit,
		DistanceUnit: pr.DistanceUnit, VolumeUnit: pr.VolumeUnit, Timezone: pr.Location.String()}}
}

func (sn snapshot) prefs(tz string) Prefs {
	pr := Prefs{SpeedUnit: sn.Prefs.SpeedUnit, DistanceUnit: sn.Prefs.DistanceUnit, VolumeUnit: sn.Prefs.VolumeUnit}
	if tz == "" {
		tz = sn.Prefs.Timezone
	}
	return prefsFrom(pr, sn.Prefs.Language, tz)
}
