// Package module implements the static module SDK (contracts/module-sdk.md):
// manifests, dependency graph validation, topological start, reverse-order
// stop and safe enable/disable of optional modules.
package module

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
)

// Manifest declares a module.
type Manifest struct {
	ID           string   `json:"id"`
	Version      string   `json:"version"`
	Dependencies []string `json:"dependencies"`
	// Required modules can never be disabled.
	Required    bool     `json:"required"`
	Permissions []string `json:"permissions"`
	Routes      []string `json:"routes"`
	OwnedTables []string `json:"ownedTables"`
	Description string   `json:"description,omitempty"`
}

// Module is the lifecycle contract. Constructors receive dependencies via
// injection; Start/Stop must be idempotent and bounded by ctx.
type Module interface {
	Manifest() Manifest
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}

// Router is implemented by modules exposing authenticated /api/v1 routes.
type Router interface {
	Routes(r chi.Router)
}

// PublicRouter is implemented by modules exposing unauthenticated routes
// (login, setup, public share). Handlers must apply their own rate limits.
type PublicRouter interface {
	PublicRoutes(r chi.Router)
}

// WSRouter is implemented by modules exposing authenticated WebSocket
// endpoints mounted under /ws/v1 (authentication middleware applied).
type WSRouter interface {
	WSRoutes(r chi.Router)
}

// RootRouter is implemented by modules that mount raw routes at the server
// root and handle authentication themselves (upstream-compatible /api and
// /api/socket adapters, device HTTP ingestion endpoints).
type RootRouter interface {
	RootRoutes(r chi.Router)
}

// Base provides no-op Start/Stop for simple modules.
type Base struct{}

func (Base) Start(context.Context) error { return nil }
func (Base) Stop(context.Context) error  { return nil }

// State reports runtime status.
type State struct {
	Manifest   Manifest  `json:"manifest"`
	Enabled    bool      `json:"enabled"`
	Running    bool      `json:"running"`
	StartedAt  time.Time `json:"startedAt,omitempty"`
	Error      string    `json:"error,omitempty"`
	Dependents []string  `json:"dependents"`
}

// Registry holds statically registered modules.
type Registry struct {
	mu       sync.RWMutex
	mods     map[string]Module
	disabled map[string]bool
	running  map[string]time.Time
	errs     map[string]string
	order    []string
	log      *slog.Logger
}

// NewRegistry creates an empty registry.
func NewRegistry(log *slog.Logger) *Registry {
	if log == nil {
		log = slog.Default()
	}
	return &Registry{mods: map[string]Module{}, disabled: map[string]bool{}, running: map[string]time.Time{},
		errs: map[string]string{}, log: log.With("component", "modules")}
}

// Register adds a module; duplicate IDs are rejected.
func (r *Registry) Register(m Module) error {
	id := m.Manifest().ID
	if id == "" {
		return errors.New("module: empty id")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.mods[id]; dup {
		return fmt.Errorf("module: duplicate id %q", id)
	}
	r.mods[id] = m
	r.order = nil
	return nil
}

// MustRegister panics on error (used only in static wiring).
func (r *Registry) MustRegister(ms ...Module) {
	for _, m := range ms {
		if err := r.Register(m); err != nil {
			panic(err)
		}
	}
}

// Get returns a module by id.
func (r *Registry) Get(id string) (Module, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m, ok := r.mods[id]
	return m, ok
}

// SetDisabled marks modules disabled before Start (from config/database).
// Required modules and modules needed by enabled dependents are rejected.
func (r *Registry) SetDisabled(ids map[string]bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := map[string]bool{}
	for id, off := range ids {
		if off {
			next[id] = true
		}
	}
	if err := r.validateDisabled(next); err != nil {
		return err
	}
	r.disabled = next
	return nil
}

func (r *Registry) validateDisabled(disabled map[string]bool) error {
	var problems []string
	for id := range disabled {
		m, ok := r.mods[id]
		if !ok {
			continue // unknown ids are ignored (reported by admin as unknown)
		}
		if m.Manifest().Required {
			problems = append(problems, fmt.Sprintf("%s is required", id))
			continue
		}
		for _, dep := range r.dependentsLocked(id) {
			if !disabled[dep] {
				problems = append(problems, fmt.Sprintf("%s is required by enabled module %s", id, dep))
			}
		}
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return errors.New("module: cannot disable: " + strings.Join(problems, "; "))
	}
	return nil
}

func (r *Registry) dependentsLocked(id string) []string {
	var out []string
	for oid, m := range r.mods {
		for _, d := range m.Manifest().Dependencies {
			if d == id {
				out = append(out, oid)
			}
		}
	}
	sort.Strings(out)
	return out
}

// Order validates the graph and returns a deterministic topological order.
func (r *Registry) Order() ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.orderLocked()
}

func (r *Registry) orderLocked() ([]string, error) {
	if r.order != nil {
		return r.order, nil
	}
	ids := make([]string, 0, len(r.mods))
	for id := range r.mods {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		for _, d := range r.mods[id].Manifest().Dependencies {
			if _, ok := r.mods[d]; !ok {
				return nil, fmt.Errorf("module: %s depends on missing module %s", id, d)
			}
		}
	}
	const (
		white = 0
		grey  = 1
		black = 2
	)
	color := map[string]int{}
	var out []string
	var stack []string
	var visit func(string) error
	visit = func(id string) error {
		switch color[id] {
		case grey:
			idx := 0
			for i, s := range stack {
				if s == id {
					idx = i
				}
			}
			return fmt.Errorf("module: dependency cycle %s -> %s", strings.Join(stack[idx:], " -> "), id)
		case black:
			return nil
		}
		color[id] = grey
		stack = append(stack, id)
		deps := append([]string(nil), r.mods[id].Manifest().Dependencies...)
		sort.Strings(deps)
		for _, d := range deps {
			if err := visit(d); err != nil {
				return err
			}
		}
		stack = stack[:len(stack)-1]
		color[id] = black
		out = append(out, id)
		return nil
	}
	for _, id := range ids {
		if err := visit(id); err != nil {
			return nil, err
		}
	}
	r.order = out
	return out, nil
}

// Enabled reports whether a module is enabled.
func (r *Registry) Enabled(id string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.mods[id]
	return ok && !r.disabled[id]
}

// StartAll starts enabled modules in dependency order. On failure, already
// started modules are stopped in reverse order.
func (r *Registry) StartAll(ctx context.Context) error {
	order, err := r.Order()
	if err != nil {
		return err
	}
	var started []string
	for _, id := range order {
		if !r.Enabled(id) {
			r.log.Info("module disabled", "module", id)
			continue
		}
		m, _ := r.Get(id)
		t := time.Now()
		if err := m.Start(ctx); err != nil {
			r.mu.Lock()
			r.errs[id] = err.Error()
			r.mu.Unlock()
			sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			r.stopList(sctx, started)
			cancel()
			return fmt.Errorf("module %s: start: %w", id, err)
		}
		r.mu.Lock()
		r.running[id] = time.Now().UTC()
		delete(r.errs, id)
		r.mu.Unlock()
		started = append(started, id)
		r.log.Debug("module started", "module", id, "took", time.Since(t))
	}
	return nil
}

// StopAll stops running modules in reverse dependency order.
func (r *Registry) StopAll(ctx context.Context) error {
	order, err := r.Order()
	if err != nil {
		return err
	}
	var running []string
	r.mu.RLock()
	for _, id := range order {
		if _, ok := r.running[id]; ok {
			running = append(running, id)
		}
	}
	r.mu.RUnlock()
	return r.stopList(ctx, running)
}

func (r *Registry) stopList(ctx context.Context, ids []string) error {
	var errs []error
	for i := len(ids) - 1; i >= 0; i-- {
		id := ids[i]
		m, _ := r.Get(id)
		if err := m.Stop(ctx); err != nil {
			errs = append(errs, fmt.Errorf("module %s: stop: %w", id, err))
			r.log.Warn("module stop failed", "module", id, "err", err)
		}
		r.mu.Lock()
		delete(r.running, id)
		r.mu.Unlock()
	}
	return errors.Join(errs...)
}

// States returns status for admin views.
func (r *Registry) States() []State {
	order, _ := r.Order()
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]State, 0, len(order))
	for _, id := range order {
		m := r.mods[id]
		st := State{Manifest: m.Manifest(), Enabled: !r.disabled[id], Error: r.errs[id], Dependents: r.dependentsLocked(id)}
		if t, ok := r.running[id]; ok {
			st.Running, st.StartedAt = true, t
		}
		if st.Dependents == nil {
			st.Dependents = []string{}
		}
		out = append(out, st)
	}
	return out
}

// CanDisable validates disabling id given the current enabled set.
func (r *Registry) CanDisable(id string) error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if _, ok := r.mods[id]; !ok {
		return fmt.Errorf("module: unknown module %q", id)
	}
	next := map[string]bool{id: true}
	for k, v := range r.disabled {
		next[k] = v
	}
	return r.validateDisabled(next)
}

// CanEnable validates that all dependencies of id are enabled.
func (r *Registry) CanEnable(id string) error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m, ok := r.mods[id]
	if !ok {
		return fmt.Errorf("module: unknown module %q", id)
	}
	for _, d := range m.Manifest().Dependencies {
		if r.disabled[d] {
			return fmt.Errorf("module: %s requires disabled module %s", id, d)
		}
	}
	return nil
}

// Mounts groups the routers modules attach to.
type Mounts struct {
	Authed chi.Router // /api/v1 with authentication
	Public chi.Router // /api/v1 without authentication
	WS     chi.Router // /ws/v1 with authentication
	Root   chi.Router // server root, module-managed auth
}

// MountRoutes mounts the routes of enabled modules.
func (r *Registry) MountRoutes(m Mounts) error {
	order, err := r.Order()
	if err != nil {
		return err
	}
	for _, id := range order {
		if !r.Enabled(id) {
			continue
		}
		mod, _ := r.Get(id)
		if rt, ok := mod.(Router); ok && m.Authed != nil {
			rt.Routes(m.Authed)
		}
		if pr, ok := mod.(PublicRouter); ok && m.Public != nil {
			pr.PublicRoutes(m.Public)
		}
		if wr, ok := mod.(WSRouter); ok && m.WS != nil {
			wr.WSRoutes(m.WS)
		}
		if rr, ok := mod.(RootRouter); ok && m.Root != nil {
			rr.RootRoutes(m.Root)
		}
	}
	return nil
}
