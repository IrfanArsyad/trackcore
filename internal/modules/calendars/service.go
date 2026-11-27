package calendars

import (
	"container/list"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/outbox"
)

// Deps are the constructor dependencies of the calendars service.
type Deps struct {
	DB     *database.DB
	Access auth.Access
	Log    *slog.Logger
	Now    func() time.Time
	// Outbox is optional; calendar.deleted is enqueued in the delete tx so
	// modules holding the id can clear their references.
	Outbox *outbox.Outbox
	// CacheSize bounds the parsed-calendar LRU (default 1024 entries).
	CacheSize int
	// CacheTTL bounds staleness of cached calendars changed by another
	// instance (default 60s; local changes invalidate immediately).
	CacheTTL time.Duration
}

// Service implements calendar CRUD, iCalendar import, moment checks and
// contracts.CalendarEvaluator.
type Service struct {
	d     Deps
	repo  repo
	cache *lru
}

var _ contracts.CalendarEvaluator = (*Service)(nil)

// NewService constructs the service.
func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.CacheSize <= 0 {
		d.CacheSize = 1024
	}
	if d.CacheTTL <= 0 {
		d.CacheTTL = time.Minute
	}
	return &Service{d: d, cache: newLRU(d.CacheSize)}
}

// ------------------------------------------------------------ CRUD

// List returns a page of visible calendars.
func (s *Service) List(ctx context.Context, page httpx.Page) ([]*Calendar, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	ids, all, err := s.d.Access.Visible(ctx, p, auth.ObjCalendar)
	if err != nil {
		return nil, "", err
	}
	if all {
		ids = nil
	} else if ids == nil {
		ids = []uuid.UUID{}
	}
	var out []*Calendar
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		out, err = s.repo.list(ctx, tx, p.TenantID, ids, page.Limit+1, page.Offset)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return httpx.Trim(out, page), page.Next(len(out)), nil
}

func (s *Service) load(ctx context.Context, p *auth.Principal, id uuid.UUID) (*Calendar, error) {
	var c *Calendar
	err := s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var err error
		c, err = s.repo.get(ctx, tx, p.TenantID, id)
		return err
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("calendar")
	}
	return c, err
}

// Get returns one visible calendar.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Calendar, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanRead(ctx, p, auth.ObjCalendar, id); err != nil {
		return nil, notVisible(err)
	}
	return s.load(ctx, p, id)
}

// notVisible maps permission-graph misses to a 404 naming the calendar.
func notVisible(err error) error {
	if auth.IsDenied(err) {
		if e := httpx.AsError(err); e.Code == httpx.ErrNotFound.Code {
			return httpx.NotFound("calendar")
		}
	}
	return err
}

// Create validates and stores a calendar, linking it to its creator.
func (s *Service) Create(ctx context.Context, in Input) (*Calendar, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := in.Validate(true); err != nil {
		return nil, err
	}
	c := &Calendar{TenantID: p.TenantID, Name: str(in.Name), Data: *in.Data.Value, Attributes: map[string]any{}}
	if in.Attributes.Set && in.Attributes.Value != nil {
		c.Attributes = *in.Attributes.Value
	}
	return s.insert(ctx, p, c, "calendar.create")
}

func (s *Service) insert(ctx context.Context, p *auth.Principal, c *Calendar, action string) (*Calendar, error) {
	var created *Calendar
	err := s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var err error
		if created, err = s.repo.insert(ctx, tx, c); err != nil {
			return err
		}
		if err := s.d.Access.GrantOwner(ctx, tx, p, auth.ObjCalendar, created.ID); err != nil {
			return err
		}
		e := audit.FromContext(ctx, action, string(auth.ObjCalendar), created.ID.String())
		e.Details = map[string]any{"name": created.Name, "bytes": len(created.Data)}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

// Import creates a calendar from raw .ics content. name overrides the
// calendar name (default X-WR-CALNAME, else first SUMMARY).
func (s *Service) Import(ctx context.Context, name string, data []byte) (*Calendar, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	sched, err := Parse(text)
	if err != nil {
		var v httpx.Validation
		addParseProblems(&v, err)
		return nil, v.Err()
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = sched.Name()
	}
	if name == "" {
		name = "Imported calendar"
	}
	if r := []rune(name); len(r) > 200 {
		name = string(r[:200])
	}
	return s.insert(ctx, p, &Calendar{TenantID: p.TenantID, Name: name, Data: text, Attributes: map[string]any{}}, "calendar.import")
}

// Update applies present fields.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in Input) (*Calendar, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjCalendar, id); err != nil {
		return nil, notVisible(err)
	}
	if _, err := in.Validate(false); err != nil {
		return nil, err
	}
	var updated *Calendar
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		c, err := s.repo.getForUpdate(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		if in.Name.Set {
			c.Name = str(in.Name)
		}
		if in.Data.Set {
			c.Data = *in.Data.Value
		}
		if in.Attributes.Set {
			c.Attributes = map[string]any{}
			if in.Attributes.Value != nil {
				c.Attributes = *in.Attributes.Value
			}
		}
		if updated, err = s.repo.update(ctx, tx, c); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "calendar.update", string(auth.ObjCalendar), id.String())
		e.Details = map[string]any{"name": updated.Name, "dataChanged": in.Data.Set}
		return audit.Record(ctx, tx, e)
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("calendar")
	}
	if err != nil {
		return nil, err
	}
	s.cache.remove(cacheKey(p.TenantID, id))
	return updated, nil
}

// Delete removes a calendar and its permission links and enqueues
// calendar.deleted: devices, geofences, notifications and report schedules
// then clear their calendar_id. Until they have, the evaluator already treats
// the missing id as "no calendar".
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjCalendar, id); err != nil {
		return notVisible(err)
	}
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		n, err := s.repo.delete(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound("calendar")
		}
		if err := s.d.Access.RevokeObject(ctx, tx, p.TenantID, auth.ObjCalendar, id); err != nil {
			return err
		}
		if s.d.Outbox != nil {
			env, err := eventbus.NewKeyed("calendar.deleted:"+id.String(), contracts.TopicCalendarDeleted, 1, p.TenantID,
				s.d.Now(), contracts.CalendarDeleted{CalendarID: id})
			if err != nil {
				return err
			}
			if _, err := s.d.Outbox.Enqueue(ctx, tx, env, id.String()); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "calendar.delete", string(auth.ObjCalendar), id.String()))
	})
	if err != nil {
		return err
	}
	s.cache.remove(cacheKey(p.TenantID, id))
	if s.d.Outbox != nil {
		s.d.Outbox.Notify()
	}
	return nil
}

// Check evaluates a visible calendar at t (zero = now).
func (s *Service) Check(ctx context.Context, id uuid.UUID, t time.Time) (*CheckResult, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanRead(ctx, p, auth.ObjCalendar, id); err != nil {
		return nil, notVisible(err)
	}
	if t.IsZero() {
		t = s.d.Now()
	}
	c, err := s.load(ctx, p, id)
	if err != nil {
		return nil, err
	}
	sched, err := Parse(c.Data)
	if err != nil {
		return nil, fmt.Errorf("calendars: stored calendar %s invalid: %w", id, err)
	}
	periods := sched.Periods(t)
	if periods == nil {
		periods = []Period{}
	}
	return &CheckResult{CalendarID: id, Time: t.UTC(), Active: len(periods) > 0, Periods: periods}, nil
}

// ------------------------------------------------------------ evaluator

// Active implements contracts.CalendarEvaluator. A nil/zero id is always
// active. An id that does not exist in the tenant (deleted, or belonging to
// another tenant) imposes no restriction, matching upstream where a missing
// calendar object skips the check; it never reveals foreign data.
func (s *Service) Active(ctx context.Context, tenant uuid.UUID, calendarID *uuid.UUID, at time.Time) (bool, error) {
	if calendarID == nil || *calendarID == uuid.Nil {
		return true, nil
	}
	sched, found, err := s.schedule(ctx, tenant, *calendarID)
	if err != nil {
		return false, err
	}
	if !found {
		return true, nil
	}
	return sched.Active(at), nil
}

// Periods returns the occurrence periods containing at for a tenant
// calendar (no principal check; for internal consumers such as reports).
func (s *Service) Periods(ctx context.Context, tenant, calendarID uuid.UUID, at time.Time) ([]Period, bool, error) {
	sched, found, err := s.schedule(ctx, tenant, calendarID)
	if err != nil || !found {
		return nil, found, err
	}
	return sched.Periods(at), true, nil
}

func cacheKey(tenant, id uuid.UUID) string { return tenant.String() + "/" + id.String() }

func (s *Service) schedule(ctx context.Context, tenant, id uuid.UUID) (*Schedule, bool, error) {
	key := cacheKey(tenant, id)
	now := time.Now()
	if e, ok := s.cache.get(key); ok && now.Sub(e.loaded) < s.d.CacheTTL {
		return e.sched, e.sched != nil, nil
	}
	if tenant == uuid.Nil {
		return nil, false, nil
	}
	var c *Calendar
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		c, err = s.repo.get(ctx, tx, tenant, id)
		return err
	})
	if database.IsNoRows(err) {
		s.cache.put(key, cacheEntry{loaded: now})
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	sched, err := Parse(c.Data)
	if err != nil {
		s.d.Log.Error("stored calendar failed to parse", "tenant", tenant, "calendar", id, "err", err)
		return nil, false, fmt.Errorf("calendars: stored calendar %s invalid: %w", id, err)
	}
	s.cache.put(key, cacheEntry{sched: sched, loaded: now})
	return sched, true, nil
}

// ------------------------------------------------------------ LRU

type cacheEntry struct {
	sched  *Schedule // nil = calendar not found (negative entry)
	loaded time.Time
}

type lruItem struct {
	key string
	val cacheEntry
}

// lru is a small mutex-guarded LRU of parsed schedules.
type lru struct {
	mu    sync.Mutex
	max   int
	ll    *list.List
	items map[string]*list.Element
}

func newLRU(max int) *lru { return &lru{max: max, ll: list.New(), items: map[string]*list.Element{}} }

func (c *lru) get(k string) (cacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[k]; ok {
		c.ll.MoveToFront(el)
		return el.Value.(*lruItem).val, true
	}
	return cacheEntry{}, false
}

func (c *lru) put(k string, v cacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[k]; ok {
		el.Value.(*lruItem).val = v
		c.ll.MoveToFront(el)
		return
	}
	c.items[k] = c.ll.PushFront(&lruItem{key: k, val: v})
	for c.ll.Len() > c.max {
		old := c.ll.Back()
		c.ll.Remove(old)
		delete(c.items, old.Value.(*lruItem).key)
	}
}

func (c *lru) remove(k string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[k]; ok {
		c.ll.Remove(el)
		delete(c.items, k)
	}
}

func (c *lru) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ll.Len()
}
