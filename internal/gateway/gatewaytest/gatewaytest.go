// Package gatewaytest provides deterministic test doubles for the gateway:
// a newline-delimited text protocol adapter (stream and HTTP variants), a
// controllable contracts.Ingestor and an in-memory contracts.DeviceDirectory.
package gatewaytest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/contracts"
	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
)

// LineID is the toy stream protocol id.
const LineID = "line"

// Base is the toy protocol clock origin.
var Base = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

// Line is a newline-delimited text protocol:
//
//	LOGIN,<id>            -> identify, response "OK"
//	POS,<lat>,<lon>,<seq> -> position (requires login), response "ACK,<seq>" after commit
//	IMM,<seq>             -> position with AckImmediate response "IMM,<seq>"
//	UDP,<id>,<lat>,<lon>  -> identify + position (identifier in every message), response "ACK"
//	PING                  -> response "PONG" (AckImmediate, nothing to persist)
//	BYE                   -> close after response "BYE"
//	BIG                   -> 300 byte response (bounded write test)
//
// Anything else is an invalid frame. Frames are limited to MaxFrame bytes.
type Line struct{ MaxFrame int }

// Manifest implements protocol.Adapter.
func (l Line) Manifest() protocol.Manifest {
	mf := l.MaxFrame
	if mf == 0 {
		mf = 256
	}
	return protocol.Manifest{ID: LineID, Name: "Line", Transports: []protocol.Transport{protocol.TCP, protocol.UDP},
		DefaultPort: 0, MaxFrame: mf, Status: protocol.StatusImplemented, Auth: "imei-login",
		Commands: []string{protocol.CommandCustom, protocol.CommandEngineStop}}
}

// Frame implements protocol.Adapter.
func (l Line) Frame(buf []byte, s *protocol.Session) (int, error) {
	if s != nil && s.Transport == protocol.UDP {
		return len(buf), nil
	}
	return framing.Delimited(buf, []byte("\n"), l.Manifest().MaxFrame)
}

// Decode implements protocol.Adapter.
func (l Line) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	line := strings.TrimRight(string(frame), "\r\n")
	parts := strings.Split(line, ",")
	switch parts[0] {
	case "LOGIN":
		if len(parts) != 2 || parts[1] == "" {
			return nil, protocol.ErrInvalidFrame
		}
		return &protocol.Result{Identify: parts[1], Responses: [][]byte{[]byte("OK\n")}}, nil
	case "POS":
		if s.UniqueID == "" {
			return nil, protocol.ErrNotIdentified
		}
		if len(parts) != 4 {
			return nil, protocol.ErrInvalidFrame
		}
		lat, err1 := strconv.ParseFloat(parts[1], 64)
		lon, err2 := strconv.ParseFloat(parts[2], 64)
		seq, err3 := strconv.Atoi(parts[3])
		if err1 != nil || err2 != nil || err3 != nil {
			return nil, protocol.ErrInvalidFrame
		}
		p := protocol.Position{Valid: true, Latitude: lat, Longitude: lon, FixTime: Base.Add(time.Duration(seq) * time.Second)}
		p.DeviceTime = p.FixTime
		p.Set(protocol.KeyIndex, seq)
		return &protocol.Result{Positions: []protocol.Position{p}, Responses: [][]byte{[]byte("ACK," + parts[3] + "\n")}}, nil
	case "IMM":
		if s.UniqueID == "" {
			return nil, protocol.ErrNotIdentified
		}
		seq, err := strconv.Atoi(parts[len(parts)-1])
		if err != nil || len(parts) != 2 {
			return nil, protocol.ErrInvalidFrame
		}
		p := protocol.Position{Valid: true, FixTime: Base.Add(time.Duration(seq) * time.Second)}
		return &protocol.Result{Positions: []protocol.Position{p}, Responses: [][]byte{[]byte("IMM," + parts[1] + "\n")},
			AckPolicy: protocol.AckImmediate}, nil
	case "UDP":
		if len(parts) != 4 {
			return nil, protocol.ErrInvalidFrame
		}
		lat, _ := strconv.ParseFloat(parts[2], 64)
		lon, _ := strconv.ParseFloat(parts[3], 64)
		p := protocol.Position{Valid: true, Latitude: lat, Longitude: lon, FixTime: Base}
		return &protocol.Result{Identify: parts[1], Positions: []protocol.Position{p}, Responses: [][]byte{[]byte("ACK\n")}}, nil
	case "PING":
		return &protocol.Result{Responses: [][]byte{[]byte("PONG\n")}, AckPolicy: protocol.AckImmediate}, nil
	case "BYE":
		return &protocol.Result{Responses: [][]byte{[]byte("BYE\n")}, Close: true}, nil
	case "BIG":
		return &protocol.Result{Responses: [][]byte{append(bytes.Repeat([]byte("x"), 299), '\n')}}, nil
	}
	return nil, protocol.ErrInvalidFrame
}

// Encode implements protocol.Adapter.
func (l Line) Encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	switch cmd.Type {
	case protocol.CommandCustom:
		return []byte("CMD," + cmd.String(protocol.CommandKeyData) + "\n"), nil
	case protocol.CommandEngineStop:
		return []byte("STOP\n"), nil
	}
	return nil, protocol.ErrUnsupportedCommand
}

// HTTPLineID is the toy HTTP protocol id.
const HTTPLineID = "hline"

// HTTPLine is an HTTP adapter: GET/POST /?id=<id>&lat=<lat>&lon=<lon>.
type HTTPLine struct{}

// Manifest implements protocol.HTTPAdapter.
func (HTTPLine) Manifest() protocol.Manifest {
	return protocol.Manifest{ID: HTTPLineID, Name: "HTTP line", Transports: []protocol.Transport{protocol.HTTP},
		MaxFrame: 1024, Status: protocol.StatusImplemented, Auth: "id-in-every-request"}
}

// DecodeHTTP implements protocol.HTTPAdapter.
func (HTTPLine) DecodeHTTP(r *http.Request, s *protocol.Session) (*protocol.Result, error) {
	if err := r.ParseForm(); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return nil, protocol.ErrFrameTooLarge
		}
		return nil, fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}
	id := r.Form.Get("id")
	if id == "" {
		return nil, protocol.ErrNotIdentified
	}
	lat, err1 := strconv.ParseFloat(r.Form.Get("lat"), 64)
	lon, err2 := strconv.ParseFloat(r.Form.Get("lon"), 64)
	if err1 != nil || err2 != nil {
		return nil, protocol.ErrInvalidFrame
	}
	p := protocol.Position{UniqueID: id, Valid: true, Latitude: lat, Longitude: lon, FixTime: Base}
	return &protocol.Result{Identify: id, Positions: []protocol.Position{p}}, nil
}

// RespondHTTP implements protocol.HTTPAdapter.
func (HTTPLine) RespondHTTP(w http.ResponseWriter, _ *protocol.Result, err error) {
	switch {
	case err == nil:
		w.WriteHeader(http.StatusOK)
	case errors.Is(err, protocol.ErrFrameTooLarge):
		w.WriteHeader(http.StatusRequestEntityTooLarge)
	case errors.Is(err, protocol.ErrNotIdentified), errors.Is(err, protocol.ErrInvalidFrame):
		w.WriteHeader(http.StatusBadRequest)
	default:
		w.WriteHeader(http.StatusServiceUnavailable)
	}
}

// ---------------------------------------------------------------- ingestor

// Ingestor is a controllable contracts.Ingestor.
type Ingestor struct {
	mu      sync.Mutex
	batches []contracts.IngestBatch
	fail    error
	// Gate, when non-nil, blocks every Ingest until a value is received
	// (or the context ends).
	Gate  chan struct{}
	Delay time.Duration
	calls atomic.Int64
	// Started is signalled (non-blocking) when an Ingest call begins.
	Started chan struct{}
}

// NewIngestor creates an ingestor.
func NewIngestor() *Ingestor { return &Ingestor{Started: make(chan struct{}, 1024)} }

// SetFail makes subsequent calls fail with err (nil restores success).
func (i *Ingestor) SetFail(err error) {
	i.mu.Lock()
	i.fail = err
	i.mu.Unlock()
}

// Ingest implements contracts.Ingestor.
func (i *Ingestor) Ingest(ctx context.Context, b contracts.IngestBatch) (contracts.IngestResult, error) {
	i.calls.Add(1)
	select {
	case i.Started <- struct{}{}:
	default:
	}
	if i.Gate != nil {
		select {
		case <-i.Gate:
		case <-ctx.Done():
			return contracts.IngestResult{}, ctx.Err()
		}
	}
	if i.Delay > 0 {
		select {
		case <-time.After(i.Delay):
		case <-ctx.Done():
			return contracts.IngestResult{}, ctx.Err()
		}
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.fail != nil {
		return contracts.IngestResult{}, i.fail
	}
	i.batches = append(i.batches, b)
	return contracts.IngestResult{Accepted: len(b.Result.Positions)}, nil
}

// Batches returns committed batches.
func (i *Ingestor) Batches() []contracts.IngestBatch {
	i.mu.Lock()
	defer i.mu.Unlock()
	return append([]contracts.IngestBatch(nil), i.batches...)
}

// Positions returns the committed positions in order.
func (i *Ingestor) Positions() []protocol.Position {
	var out []protocol.Position
	for _, b := range i.Batches() {
		out = append(out, b.Result.Positions...)
	}
	return out
}

// Calls returns the number of Ingest calls.
func (i *Ingestor) Calls() int64 { return i.calls.Load() }

// ---------------------------------------------------------------- devices

// StatusEvent is a recorded SetStatus call.
type StatusEvent struct {
	DeviceID uuid.UUID
	Status   string
}

// Devices is an in-memory contracts.DeviceDirectory.
type Devices struct {
	mu       sync.Mutex
	byUID    map[string]contracts.DeviceRef
	models   map[uuid.UUID]string
	statuses []StatusEvent
	resolves atomic.Int64
	Tenant   uuid.UUID
	// AllowRegister enables RegisterUnknown.
	AllowRegister   bool
	registered      []string
	registeredNames map[string]string
	// Events receives status changes (buffered, non-blocking).
	Events     chan StatusEvent
	resolveErr error
}

// SetResolveErr makes ResolveUniqueID fail with err (nil restores).
func (d *Devices) SetResolveErr(err error) {
	d.mu.Lock()
	d.resolveErr = err
	d.mu.Unlock()
}

// NewDevices creates a directory with the given identifiers registered.
func NewDevices(ids ...string) *Devices {
	d := &Devices{byUID: map[string]contracts.DeviceRef{}, models: map[uuid.UUID]string{}, Tenant: uuid.New(),
		Events: make(chan StatusEvent, 1024)}
	for _, id := range ids {
		d.Add(id, false)
	}
	return d
}

// Add registers an identifier.
func (d *Devices) Add(uid string, disabled bool) contracts.DeviceRef {
	d.mu.Lock()
	defer d.mu.Unlock()
	ref := contracts.DeviceRef{TenantID: d.Tenant, DeviceID: uuid.NewSHA1(uuid.NameSpaceURL, []byte(uid)), UniqueID: uid, Name: uid, Disabled: disabled}
	d.byUID[uid] = ref
	return ref
}

// SetModel sets a device model.
func (d *Devices) SetModel(uid, model string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.models[d.byUID[uid].DeviceID] = model
}

// Ref returns the registered ref.
func (d *Devices) Ref(uid string) contracts.DeviceRef {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.byUID[uid]
}

// Statuses returns recorded status changes.
func (d *Devices) Statuses() []StatusEvent {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]StatusEvent(nil), d.statuses...)
}

// Resolves returns the number of ResolveUniqueID calls.
func (d *Devices) Resolves() int64 { return d.resolves.Load() }

// RegisteredName returns the name passed to RegisterUnknown for uid.
func (d *Devices) RegisteredName(uid string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.registeredNames[uid]
}

// Registered returns identifiers created by RegisterUnknown.
func (d *Devices) Registered() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.registered...)
}

// ResolveUniqueID implements contracts.DeviceDirectory.
func (d *Devices) ResolveUniqueID(_ context.Context, uid string) (contracts.DeviceRef, error) {
	d.resolves.Add(1)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.resolveErr != nil {
		return contracts.DeviceRef{}, d.resolveErr
	}
	ref, ok := d.byUID[uid]
	if !ok {
		return contracts.DeviceRef{}, contracts.ErrUnknownDevice
	}
	return ref, nil
}

// Get implements contracts.DeviceDirectory.
func (d *Devices) Get(_ context.Context, tenant, id uuid.UUID) (contracts.DeviceInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, ref := range d.byUID {
		if ref.DeviceID == id && ref.TenantID == tenant {
			return contracts.DeviceInfo{ID: id, TenantID: tenant, UniqueID: ref.UniqueID, Name: ref.Name, Model: d.models[id]}, nil
		}
	}
	return contracts.DeviceInfo{}, pgx.ErrNoRows
}

// GetMany implements contracts.DeviceDirectory.
func (d *Devices) GetMany(context.Context, uuid.UUID, []uuid.UUID) ([]contracts.DeviceInfo, error) {
	return nil, nil
}

// ListAll implements contracts.DeviceDirectory.
func (d *Devices) ListAll(context.Context, uuid.UUID) ([]contracts.DeviceInfo, error) {
	return nil, nil
}

// EffectiveAttributes implements contracts.DeviceDirectory.
func (d *Devices) EffectiveAttributes(context.Context, uuid.UUID, uuid.UUID) (map[string]any, error) {
	return map[string]any{}, nil
}

// GroupAncestors implements contracts.DeviceDirectory.
func (d *Devices) GroupAncestors(context.Context, uuid.UUID, uuid.UUID) ([]uuid.UUID, error) {
	return nil, nil
}

// DevicesInGroups implements contracts.DeviceDirectory.
func (d *Devices) DevicesInGroups(context.Context, uuid.UUID, []uuid.UUID) ([]uuid.UUID, error) {
	return nil, nil
}

// SetStatus implements contracts.DeviceDirectory.
func (d *Devices) SetStatus(_ context.Context, _ uuid.UUID, id uuid.UUID, status string, _ time.Time) error {
	ev := StatusEvent{DeviceID: id, Status: status}
	d.mu.Lock()
	d.statuses = append(d.statuses, ev)
	d.mu.Unlock()
	select {
	case d.Events <- ev:
	default:
	}
	return nil
}

// MarkUpdate implements contracts.DeviceDirectory.
func (d *Devices) MarkUpdate(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, string, time.Time) error {
	return nil
}

// RegisterUnknown implements contracts.DeviceDirectory.
func (d *Devices) RegisterUnknown(_ context.Context, tenant uuid.UUID, uid, _, name string) (contracts.DeviceRef, error) {
	if !d.AllowRegister {
		return contracts.DeviceRef{}, errors.New("registration disabled")
	}
	ref := d.Add(uid, false)
	d.mu.Lock()
	d.registered = append(d.registered, uid)
	if d.registeredNames == nil {
		d.registeredNames = map[string]string{}
	}
	d.registeredNames[uid] = name
	d.mu.Unlock()
	_ = tenant
	return ref, nil
}

var (
	_ contracts.DeviceDirectory = (*Devices)(nil)
	_ contracts.Ingestor        = (*Ingestor)(nil)
	_ protocol.Adapter          = Line{}
	_ protocol.HTTPAdapter      = HTTPLine{}
)
