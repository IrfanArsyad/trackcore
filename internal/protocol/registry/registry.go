// Package registry is the protocol adapter registry (TC-04-001) and the
// command capability catalogue (TC-04-007).
//
// A Registry starts pre-populated with one candidate manifest for each of the
// 268 protocols of the pinned upstream server (Traccar v6.17.0, generated
// from upstream ProtocolConfig/<Name>Protocol classes into
// candidates_gen.go). Registering an implemented adapter with the same ID
// replaces the candidate while inheriting its upstream provenance.
//
// The registry is constructed and injected explicitly (no package globals);
// protocols/all registers every implemented adapter.
package registry

//go:generate go run ./internal/gencandidates -upstream $TRACKCORE_UPSTREAM_DIR -ports $TRACKCORE_UPSTREAM_INVENTORY/ports.csv -out candidates_gen.go

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"sync"

	"trackcore/internal/protocol"
)

// MaxCommandBytes bounds encoded command output when the adapter manifest
// does not declare MaxFrame.
const MaxCommandBytes = 64 << 10

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// Errors.
var (
	ErrUnknownProtocol = errors.New("registry: unknown protocol")
	ErrNotImplemented  = errors.New("registry: protocol has no adapter")
	ErrDuplicate       = errors.New("registry: duplicate adapter")
	ErrInvalidManifest = errors.New("registry: invalid manifest")
)

// Catalog is the read-only view consumed by other modules (commands,
// admin, devices). *Registry implements it.
type Catalog interface {
	Manifest(id string) (protocol.Manifest, bool)
	List() []protocol.Manifest
	SupportedCommands(protocol string) []string
	EncodeText(protocol string, cmd protocol.Command) (string, error)
	PermitsRetry(protocol string) bool
}

var _ Catalog = (*Registry)(nil)

type entry struct {
	manifest protocol.Manifest
	stream   protocol.Adapter
	http     protocol.HTTPAdapter
}

// Registry maps protocol IDs to manifests and adapters. Safe for concurrent use.
type Registry struct {
	mu      sync.RWMutex
	entries map[string]*entry
}

// New returns a registry pre-populated with the upstream candidate catalogue.
func New() *Registry {
	r := NewEmpty()
	for _, m := range Candidates() {
		r.entries[m.ID] = &entry{manifest: m}
	}
	return r
}

// NewEmpty returns a registry without candidates (tests, isolated replay).
func NewEmpty() *Registry { return &Registry{entries: map[string]*entry{}} }

// Candidates returns a copy of the generated upstream candidate manifests.
func Candidates() []protocol.Manifest {
	out := make([]protocol.Manifest, len(candidates))
	for i, m := range candidates {
		out[i] = cloneManifest(m)
	}
	return out
}

// Register adds an adapter implementing protocol.Adapter and/or
// protocol.HTTPAdapter. Its manifest must be valid and have status
// implemented or partial; an existing candidate with the same ID is
// replaced. Registering a second adapter for an ID is an error.
func (r *Registry) Register(a any) error {
	sa, isStream := a.(protocol.Adapter)
	ha, isHTTP := a.(protocol.HTTPAdapter)
	if !isStream && !isHTTP {
		return fmt.Errorf("%w: %T implements neither protocol.Adapter nor protocol.HTTPAdapter", ErrInvalidManifest, a)
	}
	var m protocol.Manifest
	if isStream {
		m = sa.Manifest()
	} else {
		m = ha.Manifest()
	}
	if err := Validate(m, isStream, isHTTP); err != nil {
		return err
	}
	if isHTTP && !isStream && len(m.Commands) > 0 {
		if _, ok := a.(protocol.HTTPCommandEncoder); !ok {
			return fmt.Errorf("%w %q: HTTP adapter declares commands but does not implement protocol.HTTPCommandEncoder", ErrInvalidManifest, m.ID)
		}
	}
	if len(m.TextCommands) > 0 {
		if _, ok := a.(protocol.TextEncoder); !ok {
			return fmt.Errorf("%w %q: textCommands declared but adapter does not implement protocol.TextEncoder", ErrInvalidManifest, m.ID)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if cur, ok := r.entries[m.ID]; ok {
		if cur.stream != nil || cur.http != nil {
			return fmt.Errorf("%w: %s", ErrDuplicate, m.ID)
		}
		// inherit upstream provenance from the candidate
		if m.Upstream == "" {
			m.Upstream = cur.manifest.Upstream
		}
		if m.UpstreamPort == 0 {
			m.UpstreamPort = cur.manifest.UpstreamPort
		}
		if len(m.UpstreamCommands) == 0 {
			m.UpstreamCommands = append([]string(nil), cur.manifest.UpstreamCommands...)
		}
	}
	e := &entry{manifest: cloneManifest(m)}
	if isStream {
		e.stream = sa
	}
	if isHTTP {
		e.http = ha
	}
	r.entries[m.ID] = e
	return nil
}

// MustRegister registers adapters and panics on error (static wiring only).
func (r *Registry) MustRegister(as ...any) {
	for _, a := range as {
		if err := r.Register(a); err != nil {
			panic(err)
		}
	}
}

// Validate checks an adapter manifest.
func Validate(m protocol.Manifest, stream, http bool) error {
	var p []string
	if !idPattern.MatchString(m.ID) {
		p = append(p, "id must match "+idPattern.String())
	}
	switch m.Status {
	case protocol.StatusImplemented, protocol.StatusPartial:
	default:
		p = append(p, "status must be implemented or partial for a registered adapter")
	}
	if len(m.Transports) == 0 {
		p = append(p, "transports required")
	}
	seen := map[protocol.Transport]bool{}
	for _, t := range m.Transports {
		switch t {
		case protocol.TCP, protocol.UDP:
			if !stream {
				p = append(p, string(t)+" transport requires protocol.Adapter")
			}
		case protocol.HTTP:
			if !http {
				p = append(p, "http transport requires protocol.HTTPAdapter")
			}
		default:
			p = append(p, "unknown transport "+string(t))
		}
		if seen[t] {
			p = append(p, "duplicate transport "+string(t))
		}
		seen[t] = true
	}
	if stream && !seen[protocol.TCP] && !seen[protocol.UDP] {
		p = append(p, "stream adapter must declare tcp or udp")
	}
	if http && !seen[protocol.HTTP] {
		p = append(p, "HTTP adapter must declare http transport")
	}
	if stream && m.MaxFrame <= 0 {
		p = append(p, "maxFrame must be > 0 for stream adapters")
	}
	if m.DefaultPort < 0 || m.DefaultPort > 65535 {
		p = append(p, "defaultPort must be 0-65535")
	}
	if m.Auth == "" {
		p = append(p, "auth capability must be documented")
	}
	cmds := map[string]bool{}
	for _, c := range m.Commands {
		if c == "" || cmds[c] {
			p = append(p, "commands must be unique and non-empty")
			break
		}
		cmds[c] = true
	}
	for _, c := range m.TextCommands {
		if c == "" {
			p = append(p, "textCommands must be non-empty")
		}
	}
	if m.Status == protocol.StatusPartial && m.Notes == "" {
		p = append(p, "partial adapters must document gaps in notes")
	}
	if len(p) > 0 {
		return fmt.Errorf("%w %q: %v", ErrInvalidManifest, m.ID, p)
	}
	return nil
}

// Manifest returns the manifest for id (implemented or candidate).
func (r *Registry) Manifest(id string) (protocol.Manifest, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.entries[id]
	if !ok {
		return protocol.Manifest{}, false
	}
	return cloneManifest(e.manifest), true
}

// List returns all manifests sorted by ID.
func (r *Registry) List() []protocol.Manifest {
	r.mu.RLock()
	out := make([]protocol.Manifest, 0, len(r.entries))
	for _, e := range r.entries {
		out = append(out, cloneManifest(e.manifest))
	}
	r.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Implemented returns manifests that have an adapter (implemented or partial).
func (r *Registry) Implemented() []protocol.Manifest {
	var out []protocol.Manifest
	for _, m := range r.List() {
		if m.Status != protocol.StatusCandidate {
			out = append(out, m)
		}
	}
	return out
}

// Adapter returns the stream adapter for id.
func (r *Registry) Adapter(id string) (protocol.Adapter, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.entries[id]
	if !ok || e.stream == nil {
		return nil, false
	}
	return e.stream, true
}

// HTTPAdapter returns the HTTP adapter for id.
func (r *Registry) HTTPAdapter(id string) (protocol.HTTPAdapter, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.entries[id]
	if !ok || e.http == nil {
		return nil, false
	}
	return e.http, true
}

// SupportedCommands returns the command types the protocol's adapter can
// encode (capability discovery). Candidates and unknown protocols have none.
func (r *Registry) SupportedCommands(protocolID string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.entries[protocolID]
	if !ok || (e.stream == nil && e.http == nil) || len(e.manifest.Commands) == 0 {
		return []string{}
	}
	return append([]string(nil), e.manifest.Commands...)
}

// MaxTextCommand bounds a text (SMS) command representation.
const MaxTextCommand = 1024

// EncodeText returns the SMS/text representation of cmd, mirroring upstream
// BaseProtocol.sendTextCommand: "custom" is sent as its raw data for every
// protocol (candidates included); other types require the protocol to list
// them in Manifest.TextCommands and the adapter to implement
// protocol.TextEncoder. Anything else is protocol.ErrUnsupportedCommand.
func (r *Registry) EncodeText(protocolID string, cmd protocol.Command) (out string, err error) {
	m, ok := r.Manifest(protocolID)
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrUnknownProtocol, protocolID)
	}
	if cmd.Type == protocol.CommandCustom {
		data := cmd.String(protocol.CommandKeyData)
		if data == "" {
			return "", fmt.Errorf("%w: custom text command requires attributes.data", protocol.ErrUnsupportedCommand)
		}
		if len(data) > MaxTextCommand {
			return "", protocol.ErrFrameTooLarge
		}
		return data, nil
	}
	supported := false
	for _, t := range m.TextCommands {
		if t == cmd.Type {
			supported = true
		}
	}
	r.mu.RLock()
	e := r.entries[protocolID]
	r.mu.RUnlock()
	var te protocol.TextEncoder
	if e != nil && e.stream != nil {
		te, _ = e.stream.(protocol.TextEncoder)
	}
	if te == nil && e != nil && e.http != nil {
		te, _ = e.http.(protocol.TextEncoder)
	}
	if !supported || te == nil {
		return "", fmt.Errorf("%w: %s has no text encoding for %q", protocol.ErrUnsupportedCommand, protocolID, cmd.Type)
	}
	defer func() {
		if p := recover(); p != nil {
			out, err = "", fmt.Errorf("%w: text encoder panic: %v", protocol.ErrInvalidFrame, p)
		}
	}()
	out, err = te.EncodeText(cmd, protocol.NewSession(protocolID, "", nil))
	if err != nil {
		return "", err
	}
	if out == "" {
		return "", fmt.Errorf("%w: empty text encoding", protocol.ErrInvalidFrame)
	}
	if len(out) > MaxTextCommand {
		return "", protocol.ErrFrameTooLarge
	}
	return out, nil
}

// PermitsRetry reports whether re-sending a command is safe for the
// protocol (Manifest.RetrySafe of an implemented adapter; false otherwise).
func (r *Registry) PermitsRetry(protocolID string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.entries[protocolID]
	if !ok || (e.stream == nil && e.http == nil) {
		return false
	}
	return e.manifest.RetrySafe
}

// Encode encodes cmd for protocolID after checking capability, bounding the
// output to the manifest MaxFrame (or MaxCommandBytes).
func (r *Registry) Encode(protocolID string, cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	m, ok := r.Manifest(protocolID)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownProtocol, protocolID)
	}
	if a, ok := r.Adapter(protocolID); ok {
		return EncodeBounded(a, m, cmd, s)
	}
	if ha, ok := r.HTTPAdapter(protocolID); ok {
		if he, ok := ha.(protocol.HTTPCommandEncoder); ok {
			return EncodeHTTPBounded(he, m, cmd, s)
		}
	}
	return nil, fmt.Errorf("%w: %s", ErrNotImplemented, protocolID)
}

// EncodeHTTPBounded encodes a command for an HTTP (pull) adapter with the
// same capability check, panic protection and bound as EncodeBounded.
func EncodeHTTPBounded(a protocol.HTTPCommandEncoder, m protocol.Manifest, cmd protocol.Command, s *protocol.Session) (out []byte, err error) {
	if !m.Supports(cmd.Type) {
		return nil, fmt.Errorf("%w: %s does not support %q", protocol.ErrUnsupportedCommand, m.ID, cmd.Type)
	}
	defer func() {
		if p := recover(); p != nil {
			out, err = nil, fmt.Errorf("%w: encoder panic: %v", protocol.ErrInvalidFrame, p)
		}
	}()
	out, err = a.EncodeHTTPCommand(cmd, s)
	if err != nil {
		return nil, err
	}
	limit := m.MaxFrame
	if limit <= 0 || limit > MaxCommandBytes {
		limit = MaxCommandBytes
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: empty encoding", protocol.ErrInvalidFrame)
	}
	if len(out) > limit {
		return nil, protocol.ErrFrameTooLarge
	}
	return out, nil
}

// EncodeBounded runs a.Encode with a capability check, panic protection and
// an output bound.
func EncodeBounded(a protocol.Adapter, m protocol.Manifest, cmd protocol.Command, s *protocol.Session) (out []byte, err error) {
	if !m.Supports(cmd.Type) {
		return nil, fmt.Errorf("%w: %s does not support %q", protocol.ErrUnsupportedCommand, m.ID, cmd.Type)
	}
	defer func() {
		if p := recover(); p != nil {
			out, err = nil, fmt.Errorf("%w: encoder panic: %v", protocol.ErrInvalidFrame, p)
		}
	}()
	out, err = a.Encode(cmd, s)
	if err != nil {
		return nil, err
	}
	limit := m.MaxFrame
	if limit <= 0 || limit > MaxCommandBytes {
		limit = MaxCommandBytes
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: empty encoding", protocol.ErrInvalidFrame)
	}
	if len(out) > limit {
		return nil, protocol.ErrFrameTooLarge
	}
	return out, nil
}

// Capabilities returns protocol ID → encodable commands for implemented adapters.
func (r *Registry) Capabilities() map[string][]string {
	out := map[string][]string{}
	for _, m := range r.Implemented() {
		out[m.ID] = r.SupportedCommands(m.ID)
	}
	return out
}

func cloneManifest(m protocol.Manifest) protocol.Manifest {
	m.Transports = append([]protocol.Transport(nil), m.Transports...)
	m.Commands = append([]string(nil), m.Commands...)
	if m.Commands == nil {
		m.Commands = []string{}
	}
	if m.UpstreamCommands != nil {
		m.UpstreamCommands = append([]string(nil), m.UpstreamCommands...)
	}
	if m.TextCommands != nil {
		m.TextCommands = append([]string(nil), m.TextCommands...)
	}
	return m
}
