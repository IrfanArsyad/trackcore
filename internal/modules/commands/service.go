package commands

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/metrics"
	"trackcore/internal/core/outbox"
	"trackcore/internal/protocol"
)

// Catalog reports the command types a protocol adapter can encode. The
// protocol registry implements exactly this method set.
type Catalog interface {
	SupportedCommands(protocol string) []string
}

// TextEncoder (optional) renders the SMS/text representation of a command
// for a protocol; without it only custom commands can be sent by SMS.
type TextEncoder interface {
	EncodeText(protocol string, cmd protocol.Command) (string, error)
}

// RetryPermitter (optional) reports whether a protocol tolerates duplicate
// delivery of retryable commands; without it retries are permitted for the
// retryable (idempotent) types only.
type RetryPermitter interface {
	PermitsRetry(protocol string) bool
}

// Options tune the command lifecycle (config.CommandsConfig).
type Options struct {
	DefaultTimeout       time.Duration // dispatched → timeout
	QueueExpiry          time.Duration // open → expired
	MaxRetries           int
	RiskyRequireApproval bool
	SafeMaxSpeed         float64       // m/s
	SafeMaxPositionAge   time.Duration // freshness of the latest position
	DispatchTimeout      time.Duration // bound for one write/SMS send
	RetryBackoff         time.Duration // base delay between delivery retries
}

// OptionsFromConfig maps the core configuration.
func OptionsFromConfig(c config.CommandsConfig) Options {
	return Options{DefaultTimeout: c.DefaultTimeout.Duration, QueueExpiry: c.QueueExpiry.Duration, MaxRetries: c.MaxRetries,
		RiskyRequireApproval: c.RiskyRequireApproval, SafeMaxSpeed: c.SafeMaxSpeed, SafeMaxPositionAge: c.SafeMaxPositionAge.Duration}
}

func (o *Options) defaults() {
	if o.DefaultTimeout <= 0 {
		o.DefaultTimeout = time.Minute
	}
	if o.QueueExpiry <= 0 {
		o.QueueExpiry = 24 * time.Hour
	}
	if o.MaxRetries < 0 {
		o.MaxRetries = 0
	}
	if o.SafeMaxSpeed < 0 {
		o.SafeMaxSpeed = 0
	}
	if o.SafeMaxPositionAge <= 0 {
		o.SafeMaxPositionAge = 2 * time.Minute
	}
	if o.DispatchTimeout <= 0 {
		o.DispatchTimeout = 10 * time.Second
	}
	if o.RetryBackoff <= 0 {
		o.RetryBackoff = 15 * time.Second
	}
}

// Deps are the constructor dependencies of the commands service.
type Deps struct {
	DB        *database.DB
	Access    auth.Access               // saved command visibility (ObjCommand)
	Devices   auth.DeviceAccess         // device visibility
	Directory contracts.DeviceDirectory // device protocol / phone / groups
	Catalog   Catalog                   // protocol command support
	Router    contracts.SessionRouter   // optional: online delivery (gateway)
	SMS       contracts.SMSSender       // optional: SMS delivery (notifications)
	Positions contracts.PositionReader  // safe-state validation (fail closed when nil)
	Events    contracts.EventEmitter    // optional: commandResult / queuedCommandSent
	Outbox    *outbox.Outbox            // optional: wake workers after events
	Bus       *eventbus.Bus             // optional: command.updated live updates
	Metrics   *metrics.Metrics          // optional
	Text      TextEncoder               // optional
	Retry     RetryPermitter            // optional
	Options   Options
	Log       *slog.Logger
	Now       func() time.Time
}

// Service implements TC-16 and contracts.CommandResultSink.
type Service struct {
	d    Deps
	opt  Options
	repo repo

	wg     sync.WaitGroup
	mu     sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
}

var _ contracts.CommandResultSink = (*Service)(nil)

// NewService constructs the service.
func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	opt := d.Options
	opt.defaults()
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{d: d, opt: opt, ctx: ctx, cancel: cancel}
}

func (s *Service) now() time.Time { return s.d.Now().UTC() }

// ------------------------------------------------------------ helpers

type actor struct {
	typ string
	id  *uuid.UUID
}

func actorOf(ctx context.Context) actor {
	if p, ok := auth.FromContext(ctx); ok && p.Method != auth.MethodSystem && p.UserID != uuid.Nil {
		id := p.UserID
		if p.Method == auth.MethodToken {
			return actor{"token", &id}
		}
		return actor{"user", &id}
	}
	return actor{"system", nil}
}

func (s *Service) auditEntry(ctx context.Context, tenant uuid.UUID, action, id string, outcome string, details map[string]any) audit.Entry {
	e := audit.FromContext(ctx, action, "command", id)
	if e.TenantID == uuid.Nil || e.ActorType == "anonymous" {
		e.TenantID, e.ActorType, e.ActorID = tenant, "system", uuid.Nil
	}
	if outcome != "" {
		e.Outcome = outcome
	}
	e.Details = details
	return e
}

// move changes state inside tx and records transition + audit.
func (s *Service) move(ctx context.Context, tx pgx.Tx, c *Command, to, action, detail string) error {
	from := c.State
	c.State = to
	a := actorOf(ctx)
	if err := s.repo.addTransition(ctx, tx, c.TenantID, c.ID, &from, to, a.typ, a.id, detail); err != nil {
		return err
	}
	details := map[string]any{"deviceId": c.DeviceID.String(), "type": c.Type, "from": from, "to": to}
	if detail != "" {
		details["detail"] = detail
	}
	outcome := audit.Success
	if to == StateFailed {
		outcome = audit.Failure
	}
	return audit.Record(ctx, tx, s.auditEntry(ctx, c.TenantID, action, c.ID.String(), outcome, details))
}

// update loads a command FOR UPDATE, lets fn mutate it and persists it.
// Live command.updated is published after commit when fn changed it.
func (s *Service) update(ctx context.Context, tenant, id uuid.UUID, fn func(tx pgx.Tx, c *Command) (bool, error)) (*Command, error) {
	var out *Command
	changed := false
	err := s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		c, err := s.repo.get(ctx, tx, tenant, id, true)
		if err != nil {
			return err
		}
		if changed, err = fn(tx, c); err != nil {
			return err
		}
		out = c
		if changed {
			return s.repo.save(ctx, tx, c)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if changed {
		s.published(out)
	}
	return out, nil
}

func (s *Service) published(c *Command) {
	if s.d.Metrics != nil {
		s.d.Metrics.Commands.WithLabelValues(c.State).Inc()
	}
	if s.d.Outbox != nil {
		s.d.Outbox.Notify()
	}
	if s.d.Bus == nil {
		return
	}
	u := contracts.CommandUpdated{CommandID: c.ID, DeviceID: c.DeviceID, State: c.State}
	if c.Result != nil {
		u.Result = *c.Result
	}
	if env, err := eventbus.New(contracts.TopicCommandUpdated, 1, c.TenantID, s.now(), u); err == nil {
		s.d.Bus.Publish(env)
	}
}

func (s *Service) auditDenied(ctx context.Context, p *auth.Principal, action, objectID, reason string, details map[string]any) {
	if details == nil {
		details = map[string]any{}
	}
	details["reason"] = reason
	e := s.auditEntry(ctx, p.TenantID, action, objectID, audit.Denied, details)
	if err := s.d.DB.Tx(context.WithoutCancel(ctx), p.Scope(), func(tx pgx.Tx) error { return audit.Record(ctx, tx, e) }); err != nil {
		s.d.Log.Warn("audit denied command request failed", "err", err)
	}
}

func requestHash(in SendInput, channel string) string {
	b, _ := json.Marshal(map[string]any{"deviceId": in.DeviceID, "type": in.Type, "attributes": in.Attributes,
		"savedCommandId": in.SavedCommandID, "channel": channel})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func actorKey(p *auth.Principal) string {
	if p.Method == auth.MethodSystem || p.UserID == uuid.Nil {
		return "system"
	}
	return p.UserID.String()
}

// unsafeError reports a fail-closed safe-state rejection. details.reasons
// keeps the English messages (compatibility); details.reasonCodes carries
// {code, message, params} for localised display.
func unsafeError(c *Command, reasons []SafeReason) error {
	return &httpx.Error{Status: 409, Code: "unsafe_state",
		Message: "command rejected: device is not in a verified safe state",
		Details: map[string]any{"commandId": c.ID, "reasons": reasonMessages(reasons), "reasonCodes": reasons}}
}

// ------------------------------------------------------------ send

// Send validates, authorizes and records a command, then dispatches it
// (online session, SMS or offline queue). The Idempotency-Key is scoped to
// the requesting user: repeating it returns the original command
// (created=false); reusing it for a different request is a conflict.
func (s *Service) Send(ctx context.Context, in SendInput, key string) (*Command, bool, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, false, err
	}
	if !ValidIdempotencyKey(key) {
		return nil, false, httpx.Invalid("Idempotency-Key", "header required: 1-128 visible ASCII characters")
	}
	if err := in.Validate(); err != nil {
		return nil, false, err
	}
	if in.Attributes == nil {
		in.Attributes = map[string]any{}
	}
	// upstream parity: limitCommands users may still send saved commands
	if in.SavedCommandID == nil && !p.CanSendCommands() {
		s.auditDenied(ctx, p, "command.request", "", "commands not permitted for this account", map[string]any{"deviceId": in.DeviceID.String(), "type": in.Type})
		return nil, false, httpx.Forbidden("sending commands is not permitted for this account")
	}
	if in.SavedCommandID != nil && (p.Readonly || p.Role == auth.RoleViewer) {
		s.auditDenied(ctx, p, "command.request", "", "read-only account", map[string]any{"deviceId": in.DeviceID.String()})
		return nil, false, httpx.Forbidden("sending commands is not permitted for this account")
	}
	if err := s.d.Devices.CanReadDevice(ctx, p, in.DeviceID); err != nil {
		if auth.IsDenied(err) {
			s.auditDenied(ctx, p, "command.request", "", "device not visible", map[string]any{"deviceId": in.DeviceID.String()})
		}
		return nil, false, err
	}
	channel := in.Channel
	if channel == "" {
		channel = ChannelAuto
	}
	hash := requestHash(in, channel)
	ak := actorKey(p)
	if existing, err := s.byKey(ctx, p, ak, key); err != nil || existing != nil {
		if existing != nil && existing.RequestHash != hash {
			return nil, false, httpx.Conflict("Idempotency-Key was already used for a different request")
		}
		return existing, false, err
	}

	cmdType, attrs := in.Type, in.Attributes
	if in.SavedCommandID != nil {
		saved, err := s.getSavedFor(ctx, p, *in.SavedCommandID)
		if err != nil {
			return nil, false, err
		}
		if in.Type != "" && in.Type != saved.Type {
			return nil, false, httpx.Invalid("type", "does not match the saved command")
		}
		cmdType, attrs = saved.Type, saved.Attributes
		if saved.TextChannel && channel == ChannelAuto {
			channel = ChannelSMS
		}
	}
	if !Known(cmdType) {
		return nil, false, httpx.Invalid("type", "unknown command type")
	}
	if err := ValidateAttributes(cmdType, attrs); err != nil {
		return nil, false, err
	}
	dev, err := s.d.Directory.Get(ctx, p.TenantID, in.DeviceID)
	if err != nil {
		return nil, false, err
	}
	if err := s.checkSupported(dev, cmdType, channel); err != nil {
		return nil, false, err
	}

	now := s.now()
	c := &Command{TenantID: p.TenantID, DeviceID: in.DeviceID, ActorKey: ak, IdempotencyKey: key, RequestHash: hash,
		SavedCommandID: in.SavedCommandID, Type: cmdType, Attributes: attrs, Channel: channel, State: StateQueued,
		Risky: IsRisky(cmdType), ExpiresAt: now.Add(s.opt.QueueExpiry)}
	if ak != "system" {
		uid := p.UserID
		c.UserID = &uid
	}
	var created *Command
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var err error
		if created, err = s.repo.insert(ctx, tx, c); err != nil {
			return err
		}
		a := actorOf(ctx)
		if err := s.repo.addTransition(ctx, tx, p.TenantID, created.ID, nil, StateQueued, a.typ, a.id, "requested"); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, s.auditEntry(ctx, p.TenantID, "command.request", created.ID.String(), audit.Success,
			map[string]any{"deviceId": in.DeviceID.String(), "type": cmdType, "channel": channel, "risky": created.Risky})); err != nil {
			return err
		}
		next, action, detail := StateAuthorized, "command.authorize", "permission checks passed"
		if created.Risky && s.opt.RiskyRequireApproval {
			next, action, detail = StatePendingApproval, "command.approval_required", "risky command requires approval by another administrator"
		}
		if err := s.move(ctx, tx, created, next, action, detail); err != nil {
			return err
		}
		return s.repo.save(ctx, tx, created)
	})
	if database.IsUniqueViolation(err, "commands_idempotency") {
		existing, gerr := s.byKey(ctx, p, ak, key)
		if gerr != nil || existing == nil {
			return nil, false, httpx.Conflict("concurrent request with the same Idempotency-Key")
		}
		if existing.RequestHash != hash {
			return nil, false, httpx.Conflict("Idempotency-Key was already used for a different request")
		}
		return existing, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	s.published(created)
	if created.State == StateAuthorized {
		out, reasons, err := s.dispatch(ctx, p.TenantID, created.ID)
		if err != nil {
			s.d.Log.Warn("command dispatch failed", "command", created.ID, "err", err)
		}
		if len(reasons) > 0 && out != nil {
			return out, true, unsafeError(out, reasons)
		}
	}
	res, err := s.load(ctx, p.TenantID, created.ID, true)
	return res, true, err
}

func (s *Service) byKey(ctx context.Context, p *auth.Principal, ak, key string) (*Command, error) {
	var c *Command
	err := s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var err error
		c, err = s.repo.byIdempotency(ctx, tx, p.TenantID, ak, key)
		if err == nil {
			c.Transitions, err = s.repo.transitions(ctx, tx, p.TenantID, c.ID)
		}
		return err
	})
	if database.IsNoRows(err) {
		return nil, nil
	}
	return c, err
}

// checkSupported enforces protocol support for the chosen channel.
func (s *Service) checkSupported(dev contracts.DeviceInfo, t, channel string) error {
	if channel == ChannelSMS {
		if s.d.SMS == nil {
			return httpx.Invalid("channel", "SMS delivery is not configured")
		}
		if strings.TrimSpace(dev.Phone) == "" {
			return httpx.Invalid("channel", "device has no phone number for SMS delivery")
		}
		if t != TypeCustom && (s.d.Text == nil || dev.Protocol == "") {
			return httpx.Invalid("type", "only custom commands can be sent by SMS for this device")
		}
		return nil
	}
	if !s.supported(dev.Protocol, t) {
		return httpx.Invalid("type", "command type "+t+" is not supported by the device protocol")
	}
	return nil
}

// supported reports protocol support; devices that never connected (unknown
// protocol) accept only custom commands (upstream CommandResource).
func (s *Service) supported(proto, t string) bool {
	if proto == "" || s.d.Catalog == nil {
		return t == TypeCustom
	}
	for _, x := range s.d.Catalog.SupportedCommands(proto) {
		if x == t {
			return true
		}
	}
	return false
}

func (s *Service) load(ctx context.Context, tenant, id uuid.UUID, withTransitions bool) (*Command, error) {
	var c *Command
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		if c, err = s.repo.get(ctx, tx, tenant, id, false); err != nil {
			return err
		}
		if withTransitions {
			c.Transitions, err = s.repo.transitions(ctx, tx, tenant, id)
		}
		return err
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("command")
	}
	return c, err
}

// ------------------------------------------------------------ approval / cancel / read

// Approve authorizes a pending risky command. The approver must be a tenant
// administrator other than the requester; safe state is verified at dispatch.
func (s *Service) Approve(ctx context.Context, id uuid.UUID) (*Command, error) {
	p, err := auth.RequireAdmin(ctx)
	if err != nil {
		if pp, ok := auth.FromContext(ctx); ok {
			s.auditDenied(ctx, pp, "command.approve", id.String(), "administrator role required", nil)
		}
		return nil, err
	}
	c, err := s.load(ctx, p.TenantID, id, false)
	if err != nil {
		return nil, err
	}
	if err := s.d.Devices.CanReadDevice(ctx, p, c.DeviceID); err != nil {
		return nil, httpx.NotFound("command")
	}
	if c.UserID != nil && *c.UserID == p.UserID {
		s.auditDenied(ctx, p, "command.approve", id.String(), "self-approval", nil)
		return nil, httpx.Forbidden("a different administrator must approve this command")
	}
	_, err = s.update(ctx, p.TenantID, id, func(tx pgx.Tx, c *Command) (bool, error) {
		if c.State != StatePendingApproval {
			return false, httpx.Conflict("command is " + c.State + ", not pending approval")
		}
		if !s.now().Before(c.ExpiresAt) {
			return false, httpx.Conflict("command has expired")
		}
		now := s.now()
		uid := p.UserID
		c.ApprovedBy, c.ApprovedAt = &uid, &now
		return true, s.move(ctx, tx, c, StateAuthorized, "command.approve", "approved by administrator")
	})
	if err != nil {
		return nil, err
	}
	out, reasons, err := s.dispatch(ctx, p.TenantID, id)
	if err != nil {
		s.d.Log.Warn("command dispatch failed", "command", id, "err", err)
	}
	if len(reasons) > 0 && out != nil {
		return out, unsafeError(out, reasons)
	}
	return s.load(ctx, p.TenantID, id, true)
}

// Cancel cancels an open command (requester or tenant administrator).
func (s *Service) Cancel(ctx context.Context, id uuid.UUID) (*Command, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.load(ctx, p.TenantID, id, false)
	if err != nil {
		return nil, err
	}
	if err := s.d.Devices.CanReadDevice(ctx, p, c.DeviceID); err != nil {
		return nil, httpx.NotFound("command")
	}
	if !p.IsAdmin() && (c.UserID == nil || *c.UserID != p.UserID) {
		s.auditDenied(ctx, p, "command.cancel", id.String(), "not the requester", nil)
		return nil, httpx.Forbidden("only the requester or an administrator may cancel this command")
	}
	if _, err := s.update(ctx, p.TenantID, id, func(tx pgx.Tx, c *Command) (bool, error) {
		if !Open(c.State) {
			return false, httpx.Conflict("command is " + c.State + " and can no longer be cancelled")
		}
		if c.LeaseUntil != nil && c.LeaseUntil.After(s.now()) {
			return false, httpx.Conflict("command is being dispatched")
		}
		now := s.now()
		c.CompletedAt, c.LeaseUntil = &now, nil
		return true, s.move(ctx, tx, c, StateCancelled, "command.cancel", "cancelled")
	}); err != nil {
		return nil, err
	}
	return s.load(ctx, p.TenantID, id, true)
}

// Get returns one command (with transitions) of a visible device.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Command, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.load(ctx, p.TenantID, id, true)
	if err != nil {
		return nil, err
	}
	if err := s.d.Devices.CanReadDevice(ctx, p, c.DeviceID); err != nil {
		return nil, httpx.NotFound("command")
	}
	return c, nil
}

// List returns command history for visible devices.
func (s *Service) List(ctx context.Context, f ListFilter) ([]*Command, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	if f.State != "" {
		ok := false
		for _, st := range States {
			ok = ok || st == f.State
		}
		if !ok {
			return nil, "", httpx.Invalid("state", "unknown state")
		}
	}
	if f.DeviceID != nil {
		if err := s.d.Devices.CanReadDevice(ctx, p, *f.DeviceID); err != nil {
			return nil, "", err
		}
	}
	vis, all, err := s.d.Devices.VisibleDevices(ctx, p)
	if err != nil {
		return nil, "", err
	}
	if all {
		vis = nil
	} else if vis == nil {
		vis = []uuid.UUID{}
	}
	var out []*Command
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		out, err = s.repo.list(ctx, tx, p.TenantID, vis, f)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return httpx.Trim(out, f.Page), f.Page.Next(len(out)), nil
}
