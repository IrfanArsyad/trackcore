package forwarding

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/egress"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/metrics"
	"trackcore/internal/core/outbox"
)

// Deps are the constructor dependencies.
type Deps struct {
	DB *database.DB
	// Access grants/revokes forwarder links (auth.ObjForwarder). Optional.
	Access auth.Access
	// Devices supplies device details for payloads/placeholders and group
	// filters. Optional: without it payloads carry only the DeviceRef fields.
	Devices contracts.DeviceDirectory
	// Positions supplies the event position for event payloads. Optional.
	Positions contracts.PositionReader
	// Egress is the SSRF policy (config.Egress).
	Egress  egress.Policy
	Metrics *metrics.Metrics
	Log     *slog.Logger
	Now     func() time.Time

	// QueueMaxPerForwarder is the default per-forwarder queue bound (10000).
	QueueMaxPerForwarder int
	// MaxAttempts before an item is dead-lettered (10, upstream forward.retry.count).
	MaxAttempts int
	// BackoffBase / BackoffMax bound the exponential retry delay (2s / 10m).
	BackoffBase time.Duration
	BackoffMax  time.Duration
	// Concurrency is the number of parallel deliveries (8).
	Concurrency int
	// BatchSize is the number of items leased per poll (100).
	BatchSize int
	// PollInterval between idle polls (1s).
	PollInterval time.Duration
	// LeaseTTL must exceed the largest forwarder timeout (2m).
	LeaseTTL time.Duration
	// DeliveryRetention keeps delivery-log rows (7 days).
	DeliveryRetention time.Duration
	// Dial overrides the raw TCP/UDP dialer (tests). Defaults to Egress.Dialer().
	Dial func(ctx context.Context, network, addr string) (netConn, error)
}

func (d *Deps) defaults() {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	d.Log = d.Log.With("module", "forwarding")
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.QueueMaxPerForwarder <= 0 {
		d.QueueMaxPerForwarder = 10000
	}
	if d.MaxAttempts <= 0 {
		d.MaxAttempts = 10
	}
	if d.BackoffBase <= 0 {
		d.BackoffBase = 2 * time.Second
	}
	if d.BackoffMax <= 0 {
		d.BackoffMax = 10 * time.Minute
	}
	if d.Concurrency <= 0 {
		d.Concurrency = 8
	}
	if d.BatchSize <= 0 {
		d.BatchSize = 100
	}
	if d.PollInterval <= 0 {
		d.PollInterval = time.Second
	}
	if d.LeaseTTL <= 0 {
		d.LeaseTTL = 2 * time.Minute
	}
	if d.DeliveryRetention <= 0 {
		d.DeliveryRetention = 7 * 24 * time.Hour
	}
}

// Service implements forwarder management, the outbox consumers and the
// delivery worker.
type Service struct {
	d      Deps
	repo   repo
	client *http.Client

	wake   chan struct{}
	mu     sync.Mutex
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewService constructs the service.
func NewService(d Deps) *Service {
	d.defaults()
	s := &Service{d: d, wake: make(chan struct{}, 1)}
	s.client = d.Egress.Client()
	if s.d.Dial == nil {
		dial := d.Egress.Dialer()
		s.d.Dial = func(ctx context.Context, network, addr string) (netConn, error) { return dial(ctx, network, addr) }
	}
	return s
}

// ------------------------------------------------------------ management (tenant admin)

func (s *Service) admin(ctx context.Context) (*auth.Principal, error) {
	return auth.RequireAdmin(ctx)
}

// List returns a page of the tenant's forwarders.
func (s *Service) List(ctx context.Context, page httpx.Page) ([]View, string, error) {
	p, err := s.admin(ctx)
	if err != nil {
		return nil, "", err
	}
	var fs []*Forwarder
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		fs, err = s.repo.list(ctx, tx, p.TenantID, page.Limit+1, page.Offset)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	next := page.Next(len(fs))
	fs = httpx.Trim(fs, page)
	out := make([]View, len(fs))
	for i, f := range fs {
		out[i] = f.View()
	}
	return out, next, nil
}

// Get returns one forwarder (404 outside the tenant).
func (s *Service) Get(ctx context.Context, id uuid.UUID) (View, error) {
	p, err := s.admin(ctx)
	if err != nil {
		return View{}, err
	}
	var f *Forwarder
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		f, err = s.repo.get(ctx, tx, p.TenantID, id, false)
		return err
	})
	if database.IsNoRows(err) {
		return View{}, httpx.NotFound("forwarder")
	}
	if err != nil {
		return View{}, err
	}
	return f.View(), nil
}

// Create validates and stores a forwarder.
func (s *Service) Create(ctx context.Context, in Input) (View, error) {
	p, err := s.admin(ctx)
	if err != nil {
		return View{}, err
	}
	f := &Forwarder{TenantID: p.TenantID, Enabled: true, AuthType: AuthNone, TimeoutMs: defaultTimeoutMs,
		MaxQueue: s.d.QueueMaxPerForwarder, Attributes: map[string]any{}}
	in.apply(f)
	if err := validate(f, s.d.Egress); err != nil {
		return View{}, err
	}
	if err := s.checkFilters(ctx, p.TenantID, f); err != nil {
		return View{}, err
	}
	var created *Forwarder
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if created, err = s.repo.insert(ctx, tx, f); err != nil {
			return err
		}
		if s.d.Access != nil {
			if err := s.d.Access.GrantOwner(ctx, tx, p, auth.ObjForwarder, created.ID); err != nil {
				return err
			}
		}
		e := audit.FromContext(ctx, "forwarder.create", string(auth.ObjForwarder), created.ID.String())
		e.Details = map[string]any{"name": created.Name, "type": created.Type, "data": created.Data, "destination": destination(created)}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return View{}, err
	}
	return created.View(), nil
}

// Update applies present fields.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in Input) (View, error) {
	p, err := s.admin(ctx)
	if err != nil {
		return View{}, err
	}
	var updated *Forwarder
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		f, err := s.repo.get(ctx, tx, p.TenantID, id, true)
		if err != nil {
			return err
		}
		hadAuth, hadSigning := f.AuthSecret != "", f.SigningSecret != ""
		in.apply(f)
		if err := validate(f, s.d.Egress); err != nil {
			return err
		}
		if err := s.checkFilters(ctx, p.TenantID, f); err != nil {
			return err
		}
		if updated, err = s.repo.update(ctx, tx, f); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "forwarder.update", string(auth.ObjForwarder), id.String())
		// *Cleared records an explicit removal of a stored secret (UI action
		// "remove signing secret"; API: the field sent as "" or null).
		e.Details = map[string]any{"destination": destination(updated), "enabled": updated.Enabled,
			"authSecretChanged": in.AuthSecret.Set, "signingSecretChanged": in.SigningSecret.Set,
			"authSecretCleared": hadAuth && updated.AuthSecret == "", "signingSecretCleared": hadSigning && updated.SigningSecret == ""}
		return audit.Record(ctx, tx, e)
	})
	if database.IsNoRows(err) {
		return View{}, httpx.NotFound("forwarder")
	}
	if err != nil {
		return View{}, err
	}
	return updated.View(), nil
}

// Delete removes a forwarder with its queue and delivery log.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	p, err := s.admin(ctx)
	if err != nil {
		return err
	}
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		ok, err := s.repo.delete(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		if !ok {
			return pgx.ErrNoRows
		}
		if s.d.Access != nil {
			if err := s.d.Access.RevokeObject(ctx, tx, p.TenantID, auth.ObjForwarder, id); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "forwarder.delete", string(auth.ObjForwarder), id.String()))
	})
	if database.IsNoRows(err) {
		return httpx.NotFound("forwarder")
	}
	return err
}

// Deliveries returns the newest-first delivery log page.
func (s *Service) Deliveries(ctx context.Context, id uuid.UUID, page httpx.Page) ([]Delivery, string, error) {
	p, err := s.admin(ctx)
	if err != nil {
		return nil, "", err
	}
	var out []Delivery
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if _, err := s.repo.get(ctx, tx, p.TenantID, id, false); err != nil {
			return err
		}
		out, err = s.repo.deliveries(ctx, tx, p.TenantID, id, page.Limit+1, page.Offset)
		return err
	})
	if database.IsNoRows(err) {
		return nil, "", httpx.NotFound("forwarder")
	}
	if err != nil {
		return nil, "", err
	}
	return httpx.Trim(out, page), page.Next(len(out)), nil
}

// Test sends one synthetic payload synchronously, logs it and returns the outcome.
func (s *Service) Test(ctx context.Context, id uuid.UUID) (TestResult, error) {
	p, err := s.admin(ctx)
	if err != nil {
		return TestResult{}, err
	}
	var f *Forwarder
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		f, err = s.repo.get(ctx, tx, p.TenantID, id, false)
		return err
	})
	if database.IsNoRows(err) {
		return TestResult{}, httpx.NotFound("forwarder")
	}
	if err != nil {
		return TestResult{}, err
	}
	kind, payload := s.syntheticPayload(f, p)
	evID := uuid.New()
	out := s.deliver(ctx, f, evID, kind, payload)
	res := TestResult{Success: out.err == nil, HTTPStatus: out.httpStatus, LatencyMs: out.latencyMs}
	d := Delivery{ForwarderID: f.ID, EventID: &evID, Kind: kind, Status: StatusSuccess, Test: true, Attempt: 1, LatencyMs: out.latencyMs}
	if out.httpStatus != 0 {
		hs := out.httpStatus
		d.HTTPStatus = &hs
	}
	if out.err != nil {
		res.Error = truncate(out.err.Error(), 500)
		d.Status, d.Error = StatusFailure, &res.Error
	}
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if err := s.repo.logDelivery(ctx, tx, p.TenantID, d); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "forwarder.test", string(auth.ObjForwarder), id.String())
		if out.err != nil {
			e.Outcome = audit.Failure
		}
		e.Details = map[string]any{"httpStatus": out.httpStatus}
		return audit.Record(ctx, tx, e)
	})
	return res, err
}

func (s *Service) syntheticPayload(f *Forwarder, p *auth.Principal) (string, []byte) {
	now := s.d.Now()
	dev := contracts.DeviceInfo{ID: uuid.Nil, TenantID: p.TenantID, UniqueID: "trackcore-test", Name: "TrackCore test",
		Status: contracts.StatusOnline, Attributes: map[string]any{}}
	pos := contracts.Position{TenantID: p.TenantID, Protocol: "test", ServerTime: now, DeviceTime: now, FixTime: now,
		Valid: true, Latitude: -6.2884, Longitude: 106.7180, Attributes: map[string]any{"test": true}}
	switch f.Data {
	case DataEvents:
		b, _ := json.Marshal(EventData{Event: contracts.Event{ID: uuid.New(), TenantID: p.TenantID, Type: "test",
			EventTime: now, Attributes: map[string]any{"test": true}}, Position: &pos, Device: dev})
		return KindEvent, b
	case DataRaw:
		b, _ := json.Marshal(RawData{Hex: hex.EncodeToString([]byte("TRACKCORE TEST\r\n"))})
		return KindRaw, b
	default:
		b, _ := json.Marshal(PositionData{Position: pos, Device: dev})
		return KindPosition, b
	}
}

func (s *Service) checkFilters(ctx context.Context, tenant uuid.UUID, f *Forwarder) error {
	if s.d.Devices == nil || len(f.DeviceIDs) == 0 {
		return nil
	}
	devs, err := s.d.Devices.GetMany(ctx, tenant, f.DeviceIDs)
	if err != nil {
		return err
	}
	if len(devs) != len(dedupe(f.DeviceIDs)) {
		return httpx.Invalid("deviceIds", "unknown device")
	}
	return nil
}

func dedupe(ids []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	var out []uuid.UUID
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func destination(f *Forwarder) string {
	if f.Address != "" {
		return f.Type + "://" + f.Address
	}
	// never record query strings in audit (they may carry API keys)
	if i := strings.IndexAny(f.URL, "?#"); i >= 0 {
		return f.URL[:i]
	}
	return f.URL
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// ------------------------------------------------------------ outbox consumers

// Consumers returns the durable outbox consumers. They only enqueue into
// the bounded forwarding queue; delivery happens in the worker.
func (s *Service) Consumers() []outbox.Consumer {
	return []outbox.Consumer{
		{Name: "forwarding.positions", Topics: []string{contracts.TopicPositionCreated}, Handler: s.HandlePosition},
		{Name: "forwarding.events", Topics: []string{contracts.TopicEventCreated}, Handler: s.HandleEvent},
	}
}

// HandlePosition enqueues a position for position and raw forwarders.
func (s *Service) HandlePosition(ctx context.Context, env eventbus.Envelope) error {
	tenant := env.Tenant()
	evID, err := uuid.Parse(env.ID)
	if tenant == uuid.Nil || err != nil {
		return outbox.Permanent(errors.New("forwarding: envelope without tenant or id"))
	}
	var pc contracts.PositionCreated
	if err := env.Decode(&pc); err != nil {
		return outbox.Permanent(fmt.Errorf("forwarding: decode position: %w", err))
	}
	var fs []*Forwarder
	err = s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		pf, err := s.repo.active(ctx, tx, tenant, DataPositions)
		if err != nil {
			return err
		}
		rf, err := s.repo.active(ctx, tx, tenant, DataRaw)
		fs = append(pf, rf...)
		return err
	})
	if err != nil || len(fs) == 0 {
		return err
	}
	dev, groups := s.deviceContext(ctx, tenant, pc.Device)
	var posBody, rawBody []byte
	enq := 0
	err = s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		for _, f := range fs {
			if !matchDevice(f, pc.Device.DeviceID, groups) {
				continue
			}
			kind, body := KindPosition, posBody
			if f.Data == DataRaw {
				if rawBody == nil {
					h, ok := rawHex(pc.Position.Attributes)
					if !ok {
						// no raw frame on this position: count and skip
						if err := s.repo.addSkipped(ctx, tx, tenant, f.ID); err != nil {
							return err
						}
						continue
					}
					rawBody, _ = json.Marshal(RawData{Hex: h})
				}
				kind, body = KindRaw, rawBody
			} else if body == nil {
				posBody, _ = json.Marshal(PositionData{Position: pc.Position, Device: dev})
				body = posBody
			}
			ok, dropped, err := s.repo.enqueue(ctx, tx, f, evID, kind, body)
			if err != nil {
				return err
			}
			if ok {
				enq++
			}
			if dropped > 0 {
				s.d.Log.Warn("forwarding queue full; dropped oldest items", "forwarder", f.ID, "dropped", dropped)
				s.count(f.Type, "dropped", int(dropped))
			}
		}
		return nil
	})
	if err == nil && enq > 0 {
		s.Notify()
	}
	return err
}

// HandleEvent enqueues an event for event forwarders.
func (s *Service) HandleEvent(ctx context.Context, env eventbus.Envelope) error {
	tenant := env.Tenant()
	evID, err := uuid.Parse(env.ID)
	if tenant == uuid.Nil || err != nil {
		return outbox.Permanent(errors.New("forwarding: envelope without tenant or id"))
	}
	var ev contracts.Event
	if err := env.Decode(&ev); err != nil {
		return outbox.Permanent(fmt.Errorf("forwarding: decode event: %w", err))
	}
	var fs []*Forwarder
	err = s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		fs, err = s.repo.active(ctx, tx, tenant, DataEvents)
		return err
	})
	if err != nil || len(fs) == 0 {
		return err
	}
	dev, groups := s.deviceContext(ctx, tenant, contracts.DeviceRef{TenantID: tenant, DeviceID: ev.DeviceID})
	var body []byte
	enq := 0
	err = s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		for _, f := range fs {
			if !matchDevice(f, ev.DeviceID, groups) || !matchType(f, ev.Type) {
				continue
			}
			if body == nil {
				data := EventData{Event: ev, Device: dev}
				if ev.PositionID != nil && s.d.Positions != nil {
					if pos, err := s.d.Positions.Get(ctx, tenant, *ev.PositionID); err == nil {
						data.Position = &pos
					}
				}
				body, _ = json.Marshal(data)
			}
			ok, dropped, err := s.repo.enqueue(ctx, tx, f, evID, KindEvent, body)
			if err != nil {
				return err
			}
			if ok {
				enq++
			}
			if dropped > 0 {
				s.d.Log.Warn("forwarding queue full; dropped oldest items", "forwarder", f.ID, "dropped", dropped)
				s.count(f.Type, "dropped", int(dropped))
			}
		}
		return nil
	})
	if err == nil && enq > 0 {
		s.Notify()
	}
	return err
}

// deviceContext returns the payload device and the device's group chain.
func (s *Service) deviceContext(ctx context.Context, tenant uuid.UUID, ref contracts.DeviceRef) (contracts.DeviceInfo, map[uuid.UUID]bool) {
	dev := contracts.DeviceInfo{ID: ref.DeviceID, TenantID: tenant, UniqueID: ref.UniqueID, Name: ref.Name,
		GroupID: ref.GroupID, Disabled: ref.Disabled, Status: contracts.StatusUnknown, Attributes: map[string]any{}}
	groups := map[uuid.UUID]bool{}
	if s.d.Devices != nil {
		if info, err := s.d.Devices.Get(ctx, tenant, ref.DeviceID); err == nil {
			dev = info
		}
	}
	if dev.GroupID != nil {
		groups[*dev.GroupID] = true
		if s.d.Devices != nil {
			if anc, err := s.d.Devices.GroupAncestors(ctx, tenant, *dev.GroupID); err == nil {
				for _, g := range anc {
					groups[g] = true
				}
			}
		}
	}
	return dev, groups
}

// matchDevice applies the device/group filter: empty filters match every
// device; otherwise the device must be listed or belong (transitively) to a
// listed group.
func matchDevice(f *Forwarder, device uuid.UUID, groups map[uuid.UUID]bool) bool {
	if len(f.DeviceIDs) == 0 && len(f.GroupIDs) == 0 {
		return true
	}
	for _, id := range f.DeviceIDs {
		if id == device {
			return true
		}
	}
	for _, g := range f.GroupIDs {
		if groups[g] {
			return true
		}
	}
	return false
}

func matchType(f *Forwarder, t string) bool {
	if len(f.EventTypes) == 0 {
		return true
	}
	for _, x := range f.EventTypes {
		if x == t {
			return true
		}
	}
	return false
}

// rawHex returns the hex-encoded original frame stored by decoders in the
// position attribute "raw" (upstream Position.KEY_ORIGINAL).
func rawHex(attrs map[string]any) (string, bool) {
	v, ok := attrs["raw"].(string)
	if !ok || v == "" || len(v)%2 != 0 || len(v) > 2*maxRawBytes {
		return "", false
	}
	if _, err := hex.DecodeString(v); err != nil {
		return "", false
	}
	return strings.ToLower(v), true
}

const maxRawBytes = 64 << 10

func (s *Service) count(typ, status string, n int) {
	if s.d.Metrics != nil && n > 0 {
		s.d.Metrics.Forwarded.WithLabelValues(typ, status).Add(float64(n))
	}
}
