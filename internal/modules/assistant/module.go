// Package assistant implements the optional in-app AI assistant (ADR-015):
// a chat endpoint streaming Server-Sent Events, backed by an Anthropic
// (official Go SDK) or any OpenAI-compatible Chat Completions provider. The
// tool-use loop runs inside TrackCore; its tools are read-only fleet
// queries executed in-process through the native API with the requesting
// user's principal, so authorization, tenant isolation and audit match the
// UI. Disabled by default; see WIRING.md.
package assistant

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/httpx"
	"trackcore/internal/core/module"
	"trackcore/internal/core/scheduler"
)

// Module wires the assistant into the registry.
type Module struct {
	module.Base
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "assistant", Version: "1.0.0", Required: false,
		Dependencies: []string{"identity", "devices", "positions"},
		Permissions:  []string{"assistant:chat", "assistant:conversations"},
		Routes: []string{"/api/v1/assistant/info", "/api/v1/assistant/conversations", "/api/v1/assistant/conversations/{id}",
			"/api/v1/assistant/chat"},
		OwnedTables: []string{"assistant_conversations", "assistant_messages"},
		Description: "Optional AI assistant with read-only fleet tools (Anthropic / OpenAI-compatible providers)",
	}
}

// SetNative injects the in-process context-principal native handler (built
// by the wiring after every module mounted its routes).
func (m *Module) SetNative(h http.Handler) { m.Service.SetNative(h) }

// Enabled reports assistant.enabled.
func (m *Module) Enabled() bool { return m.Service.Enabled() }

// Jobs implements module.JobProvider (conversation retention). It also runs
// while the assistant is disabled so stored conversations still expire.
func (m *Module) Jobs() []scheduler.Job {
	if m.Service.d.Config.RetentionDays <= 0 || m.Service.d.DB == nil {
		return nil
	}
	return []scheduler.Job{{Name: "assistant.retention", Every: 6 * time.Hour, Timeout: 10 * time.Minute,
		Run: func(ctx context.Context) error { _, err := m.Service.Purge(ctx); return err }}}
}

// Routes implements module.Router. All routes are mounted even when the
// assistant is disabled, so the API surface does not depend on
// configuration: /assistant/info then answers {"enabled":false}, chat
// answers 503, and users can still list, read and delete their stored
// conversations.
func (m *Module) Routes(r chi.Router) {
	r.Route("/assistant", func(r chi.Router) {
		r.Get("/info", m.info)
		r.Get("/conversations", m.list)
		r.Get("/conversations/{id}", m.get)
		r.Delete("/conversations/{id}", m.delete)
		r.Post("/chat", m.chat)
	})
}

func (m *Module) info(w http.ResponseWriter, r *http.Request) {
	info, err := m.Service.GetInfo(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, info)
}

func (m *Module) list(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 50, 200)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, next, err := m.Service.ListConversations(r.Context(), page)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, httpx.NotFound("conversation"))
		return
	}
	c, err := m.Service.GetConversation(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, c)
}

func (m *Module) delete(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, httpx.NotFound("conversation"))
		return
	}
	if err := m.Service.DeleteConversation(r.Context(), id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// chat validates and admits the request (JSON errors), then streams SSE.
func (m *Module) chat(w http.ResponseWriter, r *http.Request) {
	var in ChatInput
	if err := httpx.Decode(w, r, &in, 64<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	plan, err := m.Service.prepare(r.Context(), in)
	if err != nil {
		if httpx.AsError(err).Status == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", strconv.Itoa(10))
		}
		httpx.WriteError(w, r, err)
		return
	}
	// Consume the (bounded) body to EOF so the server watches the connection
	// and cancels r.Context() when the client disconnects; that cancels the
	// provider request and any running tool call. A failed SSE write cancels
	// as well.
	_, _ = io.Copy(io.Discard, r.Body)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	out := newSSE(w)
	out.onFail = cancel
	m.Service.run(ctx, plan, out)
}
