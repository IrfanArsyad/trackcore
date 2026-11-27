package assistant

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/database"
	"trackcore/internal/core/egress"
	"trackcore/internal/core/httpx"
)

// Deps are the injected dependencies of the assistant module.
type Deps struct {
	DB     *database.DB
	Config config.AssistantConfig
	// Egress is the outbound HTTP policy (egress.*); provider calls never
	// bypass it. Local endpoints (Ollama) need egress.allowHosts/allowPrivate.
	Egress egress.Policy
	// Native is the in-process context-principal /api/v1 handler used by the
	// tools. It is normally injected after the router is built (SetNative).
	Native http.Handler
	Log    *slog.Logger
	Now    func() time.Time
}

// Limits.
const (
	maxMessageRunes   = 4000
	historyMessages   = 40
	historyChars      = 60000
	maxContinuations  = 3
	toolConcurrency   = 4
	toolTimeout       = 30 * time.Second
	defaultTimeout    = 120 * time.Second
	defaultToolRounds = 8
	maxToolRounds     = 32
	heartbeatEvery    = 15 * time.Second
	titleRunes        = 80
)

// Service implements the assistant: provider registry, the bounded
// tool-use loop, persistence, rate and concurrency limits.
type Service struct {
	d         Deps
	repo      repo
	providers map[string]provider
	order     []string
	native    nativeClient
	limiter   *httpx.KeyedLimiter
	specs     []toolSpec
	byName    map[string]*toolSpec
	defs      []toolDef
	system    string
	timeout   time.Duration
	maxRounds int
	heartbeat time.Duration

	mu     sync.Mutex
	active map[string]bool
}

// NewService builds the service and its providers.
func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	d.Log = d.Log.With("module", "assistant")
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	cfg := d.Config
	s := &Service{d: d, providers: map[string]provider{}, active: map[string]bool{}, byName: map[string]*toolSpec{},
		timeout: cfg.Timeout.Duration, maxRounds: cfg.MaxToolCalls, heartbeat: heartbeatEvery, system: systemPrompt(cfg.Instructions)}
	if s.timeout <= 0 {
		s.timeout = defaultTimeout
	}
	if s.maxRounds <= 0 {
		s.maxRounds = defaultToolRounds
	}
	if s.maxRounds > maxToolRounds {
		s.maxRounds = maxToolRounds
	}
	if rpm := cfg.RequestsPerMinute; rpm > 0 {
		s.limiter = httpx.NewKeyedLimiter(rpm/60, int(math.Ceil(rpm)), 100000, 10*time.Minute)
	}
	s.specs = toolSpecs()
	for i := range s.specs {
		s.byName[s.specs[i].Name] = &s.specs[i]
	}
	s.defs = toolDefs(s.specs)
	for _, pc := range cfg.Providers {
		var p provider
		switch pc.Type {
		case "anthropic":
			p = newAnthropicProvider(pc, d.Egress, s.timeout, 2)
		case "openai":
			p = newOpenAIProvider(pc, d.Egress, s.timeout)
		default:
			continue
		}
		if _, dup := s.providers[pc.ID]; dup || pc.ID == "" {
			continue
		}
		s.providers[pc.ID] = p
		s.order = append(s.order, pc.ID)
		if !p.Configured() && cfg.Enabled {
			s.d.Log.Warn("assistant provider not usable (missing API key, model or base URL blocked by egress policy)", "provider", pc.ID, "type", pc.Type)
		}
	}
	if d.Native != nil {
		s.native.set(d.Native)
	}
	return s
}

// SetNative injects the in-process native handler.
func (s *Service) SetNative(h http.Handler) { s.native.set(h) }

// Enabled reports assistant.enabled.
func (s *Service) Enabled() bool { return s.d.Config.Enabled }

func (s *Service) usable() []provider {
	var out []provider
	for _, id := range s.order {
		if p := s.providers[id]; p.Configured() {
			out = append(out, p)
		}
	}
	return out
}

func (s *Service) defaultProvider() string {
	if p, ok := s.providers[s.d.Config.DefaultProvider]; ok && p.Configured() {
		return s.d.Config.DefaultProvider
	}
	if u := s.usable(); len(u) > 0 {
		return u[0].Info().ID
	}
	return ""
}

// Info is GET /assistant/info.
type Info struct {
	Enabled         bool           `json:"enabled"`
	Providers       []providerInfo `json:"providers"`
	DefaultProvider string         `json:"defaultProvider,omitempty"`
	DataNotice      string         `json:"dataNotice,omitempty"`
	MaxToolCalls    int            `json:"maxToolCalls,omitempty"`
}

// GetInfo returns what the UI needs to show (or hide) the chat panel.
func (s *Service) GetInfo(ctx context.Context) (Info, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return Info{}, err
	}
	usable := s.usable()
	if !s.Enabled() || len(usable) == 0 {
		return Info{Enabled: false, Providers: []providerInfo{}}, nil
	}
	info := Info{Enabled: true, Providers: make([]providerInfo, 0, len(usable)), DefaultProvider: s.defaultProvider(),
		DataNotice: tr(langOf(p), textDataNotice), MaxToolCalls: s.maxRounds}
	for _, u := range usable {
		info.Providers = append(info.Providers, u.Info())
	}
	return info, nil
}

func langOf(p *auth.Principal) string {
	if l := normLang(p.Language); l != "" {
		return l
	}
	return "en"
}

func (s *Service) requireEnabled() error {
	if !s.Enabled() {
		return httpx.Unavailable("assistant is disabled")
	}
	return nil
}

// ---------------------------------------------------------------- conversations

// ListConversations returns the caller's own conversations.
func (s *Service) ListConversations(ctx context.Context, page httpx.Page) ([]Conversation, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	var items []Conversation
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		items, err = s.repo.listConversations(ctx, tx, p.TenantID, p.UserID, page)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return httpx.Trim(items, page), page.Next(len(items)), nil
}

// GetConversation returns one own conversation with its messages.
func (s *Service) GetConversation(ctx context.Context, id uuid.UUID) (ConversationDetail, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return ConversationDetail{}, err
	}
	var out ConversationDetail
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		c, err := s.repo.ownConversation(ctx, tx, p.TenantID, p.UserID, id, false)
		if err != nil {
			return err
		}
		msgs, err := s.repo.messages(ctx, tx, p.TenantID, id, 1000)
		out = ConversationDetail{ID: c.ID, Title: c.Title, ProviderID: c.ProviderID, Messages: msgs}
		return err
	})
	return out, err
}

// DeleteConversation removes one own conversation (audited).
func (s *Service) DeleteConversation(ctx context.Context, id uuid.UUID) error {
	p, err := auth.Require(ctx)
	if err != nil {
		return err
	}
	return s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		ok, err := s.repo.deleteConversation(ctx, tx, p.TenantID, p.UserID, id)
		if err != nil {
			return err
		}
		if !ok {
			return httpx.NotFound("conversation")
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "assistant.conversation.delete", "assistant_conversation", id.String()))
	})
}

// Purge deletes conversations idle for more than assistant.retentionDays.
func (s *Service) Purge(ctx context.Context) (int64, error) {
	days := s.d.Config.RetentionDays
	if days <= 0 {
		return 0, nil
	}
	cutoff := s.d.Now().Add(-time.Duration(days) * 24 * time.Hour)
	var n int64
	err := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		n, err = s.repo.purge(ctx, tx, cutoff)
		return err
	})
	if err == nil && n > 0 {
		s.d.Log.Info("assistant conversations purged", "count", n)
	}
	return n, err
}

// ---------------------------------------------------------------- chat

// ChatInput is the body of POST /assistant/chat.
type ChatInput struct {
	ConversationID string `json:"conversationId,omitempty"`
	ProviderID     string `json:"providerId,omitempty"`
	Message        string `json:"message"`
	Language       string `json:"language,omitempty"`
}

// chatPlan is a validated, admitted chat request.
type chatPlan struct {
	p       *auth.Principal
	prov    provider
	conv    Conversation
	history []historyTurn
	message string
	lang    string
	release func()
}

var errChatInProgress = &httpx.Error{Status: http.StatusTooManyRequests, Code: "chat_in_progress",
	Message: "another assistant reply is still running for this user"}

// prepare validates and admits a chat (rate limit, one active chat per
// user), stores the user message and loads the history. Errors are returned
// before any streaming starts.
func (s *Service) prepare(ctx context.Context, in ChatInput) (*chatPlan, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.requireEnabled(); err != nil {
		return nil, err
	}
	msg := strings.TrimSpace(in.Message)
	var v httpx.Validation
	n := utf8.RuneCountInString(msg)
	v.Check(n >= 1 && n <= maxMessageRunes, "message", "must be 1-4000 characters")
	v.Check(in.Language == "" || in.Language == "id" || in.Language == "en", "language", "must be id or en")
	v.Check(utf8.ValidString(msg), "message", "must be valid UTF-8")
	pid := in.ProviderID
	if pid == "" {
		pid = s.defaultProvider()
		if pid == "" {
			pid = s.d.Config.DefaultProvider
		}
	}
	prov, ok := s.providers[pid]
	if in.ProviderID != "" {
		v.Check(ok, "providerId", "unknown provider")
	}
	var convID uuid.UUID
	if in.ConversationID != "" {
		if convID, err = uuid.Parse(in.ConversationID); err != nil {
			return nil, httpx.NotFound("conversation")
		}
	}
	if err := v.Err(); err != nil {
		return nil, err
	}
	if !ok || !prov.Configured() {
		return nil, httpx.Unavailable("assistant provider is not configured")
	}
	if s.native.handler() == nil {
		return nil, httpx.Unavailable("assistant is starting")
	}
	key := p.TenantID.String() + "/" + p.UserID.String()
	if s.limiter != nil && !s.limiter.Allow(key) {
		return nil, httpx.ErrRateLimited
	}
	s.mu.Lock()
	if s.active[key] {
		s.mu.Unlock()
		return nil, errChatInProgress
	}
	s.active[key] = true
	s.mu.Unlock()
	release := func() { s.mu.Lock(); delete(s.active, key); s.mu.Unlock() }

	plan := &chatPlan{p: p, prov: prov, message: msg, lang: in.Language, release: release}
	now := s.d.Now()
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if convID != uuid.Nil {
			c, err := s.repo.ownConversation(ctx, tx, p.TenantID, p.UserID, convID, true)
			if err != nil {
				return err
			}
			msgs, err := s.repo.messages(ctx, tx, p.TenantID, c.ID, historyMessages)
			if err != nil {
				return err
			}
			plan.conv, plan.history = c, buildHistory(msgs)
			if err := s.repo.touchConversation(ctx, tx, p.TenantID, c.ID, pid, now); err != nil {
				return err
			}
		} else {
			c, err := s.repo.createConversation(ctx, tx, p.TenantID, p.UserID, titleOf(msg), pid, now)
			if err != nil {
				return err
			}
			plan.conv = c
		}
		return s.repo.addMessage(ctx, tx, p.TenantID, plan.conv.ID, "user", msg, nil, now)
	})
	if err != nil {
		release()
		return nil, err
	}
	return plan, nil
}

var spaces = regexp.MustCompile(`\s+`)

// titleOf derives a conversation title from the first message.
func titleOf(msg string) string {
	t := strings.TrimSpace(spaces.ReplaceAllString(msg, " "))
	if utf8.RuneCountInString(t) > titleRunes {
		t = strings.TrimSpace(string([]rune(t)[:titleRunes])) + "…"
	}
	return t
}

// buildHistory keeps complete (user, assistant) pairs with text, newest
// first up to historyChars, in chronological order.
func buildHistory(msgs []Message) []historyTurn {
	var pairs [][2]string
	for i := 0; i+1 < len(msgs); i++ {
		if msgs[i].Role == "user" && msgs[i+1].Role == "assistant" {
			u, a := strings.TrimSpace(msgs[i].Text), strings.TrimSpace(msgs[i+1].Text)
			if u != "" && a != "" {
				pairs = append(pairs, [2]string{u, a})
			}
			i++
		}
	}
	total, start := 0, len(pairs)
	for start > 0 {
		l := len(pairs[start-1][0]) + len(pairs[start-1][1])
		if total+l > historyChars {
			break
		}
		total += l
		start--
	}
	out := make([]historyTurn, 0, 2*(len(pairs)-start))
	for _, p := range pairs[start:] {
		out = append(out, historyTurn{Role: "user", Text: p[0]}, historyTurn{Role: "assistant", Text: p[1]})
	}
	return out
}

// toolEvent is the `tool` SSE payload.
type toolEvent struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Summary string `json:"summary"`
}

// run executes the bounded tool-use loop and streams events. It owns
// plan.release.
func (s *Service) run(ctx context.Context, pl *chatPlan, out *sseWriter) {
	defer pl.release()
	start := time.Now()
	stopHB, hbDone := make(chan struct{}), make(chan struct{})
	go func() { defer close(hbDone); out.heartbeat(s.heartbeat, stopHB) }()
	// never write to the ResponseWriter after the handler returned
	defer func() { close(stopHB); <-hbDone }()

	_ = out.event("conversation", map[string]any{"id": pl.conv.ID, "title": pl.conv.Title})
	now := s.d.Now()
	prefs := loadPrefs(ctx, &s.native, pl.p, pl.lang)
	lang := prefs.Language
	env := &toolEnv{ctx: ctx, native: &s.native, prefs: prefs, now: now}
	sess := pl.prov.NewSession(s.system, s.defs, pl.history, requestContext(prefs, now)+"\n\n"+pl.message)
	info := pl.prov.Info()

	var text strings.Builder
	onText := func(t string) {
		text.WriteString(t)
		_ = out.event("text", map[string]string{"delta": t})
	}
	var (
		total       usage
		activities  []ToolActivity
		toolNames   []string
		model       = info.Model
		stop        string
		failure     *providerError
		rounds      int
		conts       int
		limitHit    bool
		persistText string
	)
loop:
	for {
		stepCtx, cancel := context.WithTimeout(ctx, s.timeout)
		res, err := sess.Step(stepCtx, onText)
		cancel()
		if err != nil {
			failure = asProviderError(ctx, err)
			stop = stopError
			if failure.Code == "canceled" {
				stop = stopCanceled
			}
			break
		}
		total.add(res.Usage)
		if res.Model != "" {
			model = res.Model
		}
		switch res.Stop {
		case stopToolUse:
			if len(res.Calls) == 0 {
				stop = stopEndTurn
				break loop
			}
			if limitHit {
				// The model still wants tools after the final round.
				stop = stopToolLimit
				break loop
			}
			if rounds >= s.maxRounds {
				limitHit = true
				results := make([]toolResult, len(res.Calls))
				for i, c := range res.Calls {
					results[i] = toolResult{CallID: c.ID, Name: c.Name, IsError: true,
						Content: mustJSON(toolError{Code: "tool_limit", Message: textToolLimit["en"]})}
				}
				sess.AddToolResults(results)
				sess.FinalStep()
				continue
			}
			rounds++
			acts, results := s.runTools(ctx, env, res.Calls, lang, out)
			activities = append(activities, acts...)
			for _, c := range res.Calls {
				toolNames = append(toolNames, c.Name)
			}
			sess.AddToolResults(results)
			if ctx.Err() != nil {
				failure, stop = &providerError{Code: "canceled", cause: ctx.Err()}, stopCanceled
				break loop
			}
		case stopPauseTurn:
			conts++
			if conts > maxContinuations {
				stop = stopPauseTurn
				break loop
			}
		case stopRefusal:
			// Never run the tools of a refused turn; replace any partial text.
			msg := tr(lang, textRefusal)
			if text.Len() > 0 {
				msg = "\n\n" + msg
			}
			onText(msg)
			persistText = tr(lang, textRefusal)
			stop = stopRefusal
			break loop
		case stopMaxTokens:
			onText(tr(lang, textMaxTokens))
			stop = stopMaxTokens
			break loop
		default:
			stop = stopEndTurn
			break loop
		}
	}
	if limitHit && stop == stopEndTurn {
		stop = stopToolLimit
	}
	if persistText == "" {
		persistText = text.String()
	}
	if persistText == "" && failure != nil {
		persistText = tr(lang, providerErrorText[failure.Code])
	}

	// Persist and audit even when the client is gone.
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if err := s.finish(pctx, pl, persistText, activities, toolNames, info, model, total, stop, failure); err != nil {
		s.d.Log.Error("assistant: persist reply failed", "err", err, "conversation", pl.conv.ID)
	}
	s.d.Log.Info("assistant chat", "provider", info.ID, "model", model, "toolCalls", len(toolNames), "rounds", rounds,
		"inputTokens", total.Input, "outputTokens", total.Output, "stopReason", stop, "durationMs", time.Since(start).Milliseconds())

	if failure != nil {
		if failure.Code != "canceled" {
			s.d.Log.Warn("assistant provider call failed", "provider", info.ID, "code", failure.Code, "status", failure.Status)
		}
		msg, ok := providerErrorText[failure.Code]
		if !ok {
			msg = providerErrorText["internal"]
		}
		_ = out.event("error", map[string]string{"code": failure.Code, "message": tr(lang, msg)})
		return
	}
	_ = out.event("done", map[string]any{"usage": total, "stopReason": stop})
}

// runTools executes one round of tool calls (bounded concurrency) and emits
// started/done/error events.
func (s *Service) runTools(ctx context.Context, env *toolEnv, calls []toolCall, lang string, out *sseWriter) ([]ToolActivity, []toolResult) {
	acts := make([]ToolActivity, len(calls))
	results := make([]toolResult, len(calls))
	summary := func(name string) string {
		if sp := s.byName[name]; sp != nil {
			return tr(lang, sp.Summary)
		}
		return name
	}
	for _, c := range calls {
		_ = out.event("tool", toolEvent{ID: c.ID, Name: c.Name, Status: "started", Summary: summary(c.Name)})
	}
	sem := make(chan struct{}, toolConcurrency)
	var wg sync.WaitGroup
	for i, c := range calls {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, c toolCall) {
			defer wg.Done()
			defer func() { <-sem }()
			tctx, cancel := context.WithTimeout(ctx, toolTimeout)
			defer cancel()
			ce := *env
			ce.ctx = tctx
			content, isErr := ce.execute(s.byName[c.Name], c.Input)
			status := "done"
			if isErr {
				status = "error"
			}
			results[i] = toolResult{CallID: c.ID, Name: c.Name, Content: content, IsError: isErr}
			acts[i] = ToolActivity{Name: c.Name, Summary: summary(c.Name), Status: status}
			_ = out.event("tool", toolEvent{ID: c.ID, Name: c.Name, Status: status, Summary: summary(c.Name)})
		}(i, c)
	}
	wg.Wait()
	return acts, results
}

func asProviderError(ctx context.Context, err error) *providerError {
	var pe *providerError
	if errors.As(err, &pe) {
		if ctx.Err() != nil && pe.Code != "canceled" {
			return &providerError{Code: "canceled", cause: err}
		}
		return pe
	}
	if ctx.Err() != nil {
		return &providerError{Code: "canceled", cause: err}
	}
	return &providerError{Code: "internal", cause: err}
}

// finish stores the assistant reply and the audit entry (provider, model,
// tool names, token usage — never message content or tool data).
func (s *Service) finish(ctx context.Context, pl *chatPlan, text string, acts []ToolActivity, toolNames []string,
	info providerInfo, model string, u usage, stop string, failure *providerError) error {
	now := s.d.Now()
	return s.d.DB.Tx(ctx, pl.p.Scope(), func(tx pgx.Tx) error {
		if err := s.repo.addMessage(ctx, tx, pl.p.TenantID, pl.conv.ID, "assistant", text, acts, now); err != nil {
			return err
		}
		if err := s.repo.touchConversation(ctx, tx, pl.p.TenantID, pl.conv.ID, info.ID, now); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "assistant.chat", "assistant_conversation", pl.conv.ID.String())
		if toolNames == nil {
			toolNames = []string{}
		}
		e.Details = map[string]any{"provider": info.ID, "providerType": info.Type, "model": model, "tools": toolNames,
			"toolCalls": len(toolNames), "inputTokens": u.Input, "outputTokens": u.Output, "stopReason": stop}
		if failure != nil {
			e.Outcome = audit.Failure
			e.Details["error"] = failure.Code
		}
		return audit.Record(ctx, tx, e)
	})
}
