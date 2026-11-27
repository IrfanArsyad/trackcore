package commands

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/scheduler"
	"trackcore/internal/protocol"
)

const leaseTTL = 45 * time.Second

// Safe-state rejection reason codes (409 unsafe_state details.reasonCodes[].code).
// The web UI localises them; Message stays the English audit/log text.
const (
	ReasonPositionSourceUnavailable = "position_source_unavailable"
	ReasonPositionUnavailable       = "position_unavailable"
	ReasonNoPosition                = "no_position"
	ReasonPositionStale             = "position_stale"  // params ageSeconds, maxAgeSeconds
	ReasonPositionFuture            = "position_future" // fix time > 1 min ahead
	ReasonPositionInvalid           = "position_invalid"
	ReasonPositionOutdated          = "position_outdated"
	ReasonDeviceMoving              = "device_moving" // params speed, maxSpeed (m/s)
)

// SafeReason is one structured safe-state rejection reason.
type SafeReason struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Params  map[string]any `json:"params,omitempty"`
}

func reasonMessages(rs []SafeReason) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.Message
	}
	return out
}

// SafeState validates that the device is in a verified safe state for a
// risky command (fail closed): a latest position must exist, be fresh,
// valid, not outdated and report speed ≤ safeMaxSpeed. It returns the
// reasons the state is not safe (empty = safe).
func (s *Service) SafeState(ctx context.Context, tenant, device uuid.UUID) []string {
	return reasonMessages(s.SafeStateReasons(ctx, tenant, device))
}

// SafeStateReasons is SafeState with machine-readable reason codes.
func (s *Service) SafeStateReasons(ctx context.Context, tenant, device uuid.UUID) []SafeReason {
	if s.d.Positions == nil {
		return []SafeReason{{Code: ReasonPositionSourceUnavailable, Message: "position source unavailable; cannot verify device state"}}
	}
	ps, err := s.d.Positions.Latest(ctx, tenant, []uuid.UUID{device})
	if err != nil {
		return []SafeReason{{Code: ReasonPositionUnavailable, Message: "latest position unavailable; cannot verify device state"}}
	}
	var pos *contracts.Position
	for i := range ps {
		if ps[i].DeviceID == device {
			pos = &ps[i]
		}
	}
	if pos == nil {
		return []SafeReason{{Code: ReasonNoPosition, Message: "no position reported by the device"}}
	}
	var reasons []SafeReason
	age := s.now().Sub(pos.FixTime)
	if pos.FixTime.IsZero() || age > s.opt.SafeMaxPositionAge {
		params := map[string]any{"maxAgeSeconds": int64(s.opt.SafeMaxPositionAge / time.Second)}
		if !pos.FixTime.IsZero() {
			params["ageSeconds"] = int64(age / time.Second)
		}
		reasons = append(reasons, SafeReason{Code: ReasonPositionStale, Params: params,
			Message: fmt.Sprintf("latest position is %s old (maximum %s)", age.Round(time.Second), s.opt.SafeMaxPositionAge)})
	}
	if age < -time.Minute {
		reasons = append(reasons, SafeReason{Code: ReasonPositionFuture, Message: "latest position time is in the future"})
	}
	if !pos.Valid {
		reasons = append(reasons, SafeReason{Code: ReasonPositionInvalid, Message: "latest position has no valid GNSS fix"})
	}
	if pos.Outdated {
		reasons = append(reasons, SafeReason{Code: ReasonPositionOutdated, Message: "latest position is outdated"})
	}
	if pos.Speed > s.opt.SafeMaxSpeed {
		reasons = append(reasons, SafeReason{Code: ReasonDeviceMoving, Params: map[string]any{"speed": pos.Speed, "maxSpeed": s.opt.SafeMaxSpeed},
			Message: fmt.Sprintf("device is moving at %.1f m/s (maximum %.1f m/s)", pos.Speed, s.opt.SafeMaxSpeed)})
	}
	return reasons
}

// prepare builds the protocol command: {uniqueId} in data is replaced by
// the device identifier and devicePassword defaults to the device attribute
// (upstream CommandsManager / BaseProtocolEncoder behaviour).
func prepare(c *Command, dev contracts.DeviceInfo, text bool) protocol.Command {
	attrs := map[string]any{}
	for k, v := range c.Attributes {
		attrs[k] = v
	}
	if d, ok := attrs[KeyData].(string); ok && strings.Contains(d, "{uniqueId}") {
		attrs[KeyData] = strings.ReplaceAll(d, "{uniqueId}", dev.UniqueID)
	}
	if _, ok := attrs[KeyDevicePassword]; !ok {
		if pw, ok := dev.Attributes[KeyDevicePassword].(string); ok && pw != "" {
			attrs[KeyDevicePassword] = pw
		}
	}
	return protocol.Command{ID: c.ID.String(), Type: c.Type, Attributes: attrs, TextChannel: text}
}

func (s *Service) retryable(c *Command, proto string) bool {
	if !RetryableTypes[c.Type] || c.Attempts > s.opt.MaxRetries {
		return false
	}
	if s.d.Retry != nil && !s.d.Retry.PermitsRetry(proto) {
		return false
	}
	return true
}

func (s *Service) backoff(attempt int) time.Duration {
	d := s.opt.RetryBackoff
	for i := 1; i < attempt && d < 10*time.Minute; i++ {
		d *= 2
	}
	return d
}

func strp(s string) *string { return &s }

// sanitizeErr keeps transport errors bounded and free of control characters.
func sanitizeErr(err error) string {
	msg := err.Error()
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return strings.Map(func(r rune) rune {
		if r < 0x20 {
			return ' '
		}
		return r
	}, msg)
}

// dispatch delivers an authorized command once. It returns the updated
// command, the safe-state rejection reasons (if any) and infrastructure
// errors. A command that is not dispatchable (other state or leased by a
// concurrent worker) returns (nil, nil, nil).
func (s *Service) dispatch(ctx context.Context, tenant, id uuid.UUID) (*Command, []SafeReason, error) {
	var c *Command
	err := s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		c, err = s.repo.claim(ctx, tx, tenant, id, s.now(), leaseTTL)
		return err
	})
	if database.IsNoRows(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	fail := func(to, action, detail string) (*Command, error) {
		return s.update(ctx, tenant, id, func(tx pgx.Tx, cur *Command) (bool, error) {
			if cur.State != StateAuthorized {
				return false, nil
			}
			now := s.now()
			cur.LeaseUntil, cur.CompletedAt, cur.Error = nil, &now, strp(detail)
			return true, s.move(ctx, tx, cur, to, action, detail)
		})
	}
	if !s.now().Before(c.ExpiresAt) {
		out, err := fail(StateExpired, "command.expire", "queue expiry reached before delivery")
		return out, nil, err
	}
	dev, err := s.d.Directory.Get(ctx, tenant, c.DeviceID)
	if err != nil {
		if errors.Is(err, httpx.ErrNotFound) || database.IsNoRows(err) {
			out, ferr := fail(StateFailed, "command.fail", "device no longer exists")
			return out, nil, ferr
		}
		s.release(ctx, c, false, "")
		return nil, nil, err
	}
	if c.Risky {
		if reasons := s.SafeStateReasons(ctx, tenant, c.DeviceID); len(reasons) > 0 {
			out, err := fail(StateFailed, "command.reject_unsafe", "unsafe state: "+strings.Join(reasonMessages(reasons), "; "))
			return out, reasons, err
		}
	}
	if c.Channel == ChannelSMS {
		out, err := s.deliverSMS(ctx, c, dev)
		return out, nil, err
	}
	out, err := s.deliverTCP(ctx, c, dev)
	return out, nil, err
}

// release drops the lease without changing state (offline / transient).
func (s *Service) release(ctx context.Context, c *Command, offline bool, retryDetail string) {
	_, err := s.update(context.WithoutCancel(ctx), c.TenantID, c.ID, func(tx pgx.Tx, cur *Command) (bool, error) {
		if cur.State != StateAuthorized {
			return false, nil
		}
		cur.LeaseUntil = nil
		if offline {
			cur.Attempts-- // waiting for a connection is not a delivery attempt
			if cur.Attempts < 0 {
				cur.Attempts = 0
			}
			if !cur.QueuedOffline {
				cur.QueuedOffline = true
				a := actorOf(ctx)
				if err := s.repo.addTransition(ctx, tx, cur.TenantID, cur.ID, strp(cur.State), cur.State, a.typ, a.id,
					"queued: device offline"); err != nil {
					return false, err
				}
				if err := audit.Record(ctx, tx, s.auditEntry(ctx, cur.TenantID, "command.queue", cur.ID.String(), audit.Success,
					map[string]any{"deviceId": cur.DeviceID.String(), "type": cur.Type})); err != nil {
					return false, err
				}
			}
		}
		if retryDetail != "" {
			next := s.now().Add(s.backoff(cur.Attempts))
			cur.NextAttemptAt, cur.Error = &next, strp(retryDetail)
			a := actorOf(ctx)
			if err := s.repo.addTransition(ctx, tx, cur.TenantID, cur.ID, strp(cur.State), cur.State, a.typ, a.id,
				"retry scheduled: "+retryDetail); err != nil {
				return false, err
			}
		}
		return true, nil
	})
	if err != nil {
		s.d.Log.Warn("command lease release failed", "command", c.ID, "err", err)
	}
}

func (s *Service) deliverTCP(ctx context.Context, c *Command, dev contracts.DeviceInfo) (*Command, error) {
	online := false
	if s.d.Router != nil {
		_, online = s.d.Router.Session(c.DeviceID)
	}
	var sendErr error
	if online {
		sctx, cancel := context.WithTimeout(ctx, s.opt.DispatchTimeout)
		sendErr = s.d.Router.SendCommand(sctx, c.DeviceID, prepare(c, dev, false))
		cancel()
	}
	switch {
	case online && sendErr == nil:
		return s.markSent(ctx, c, ChannelTCP)
	case !online || errors.Is(sendErr, contracts.ErrDeviceOffline):
		if nq, _ := c.Attributes[KeyNoQueue].(bool); nq {
			return s.finish(ctx, c, StateFailed, "command.fail", "device offline and noQueue requested")
		}
		s.release(ctx, c, true, "")
		return s.load(ctx, c.TenantID, c.ID, false)
	case errors.Is(sendErr, protocol.ErrUnsupportedCommand):
		return s.finish(ctx, c, StateFailed, "command.fail", "protocol cannot encode this command")
	default:
		if s.retryable(c, dev.Protocol) {
			s.release(ctx, c, false, "send failed: "+sanitizeErr(sendErr))
			return s.load(ctx, c.TenantID, c.ID, false)
		}
		return s.finish(ctx, c, StateFailed, "command.fail", "send failed: "+sanitizeErr(sendErr))
	}
}

func (s *Service) deliverSMS(ctx context.Context, c *Command, dev contracts.DeviceInfo) (*Command, error) {
	if s.d.SMS == nil {
		return s.finish(ctx, c, StateFailed, "command.fail", "SMS delivery is not configured")
	}
	phone := strings.TrimSpace(dev.Phone)
	if phone == "" {
		return s.finish(ctx, c, StateFailed, "command.fail", "device has no phone number")
	}
	pc := prepare(c, dev, true)
	var text string
	if c.Type == TypeCustom {
		text, _ = pc.Attributes[KeyData].(string)
	} else if s.d.Text != nil {
		var err error
		if text, err = s.d.Text.EncodeText(dev.Protocol, pc); err != nil {
			return s.finish(ctx, c, StateFailed, "command.fail", "protocol cannot encode this command as text")
		}
	} else {
		return s.finish(ctx, c, StateFailed, "command.fail", "no text encoder for this command")
	}
	sctx, cancel := context.WithTimeout(ctx, s.opt.DispatchTimeout)
	err := s.d.SMS.SendSMS(sctx, phone, text)
	cancel()
	if err != nil {
		if s.retryable(c, dev.Protocol) {
			s.release(ctx, c, false, "SMS send failed: "+sanitizeErr(err))
			return s.load(ctx, c.TenantID, c.ID, false)
		}
		return s.finish(ctx, c, StateFailed, "command.fail", "SMS send failed: "+sanitizeErr(err))
	}
	return s.markSent(ctx, c, ChannelSMS)
}

// finish moves a leased authorized command to a terminal state.
func (s *Service) finish(ctx context.Context, c *Command, to, action, detail string) (*Command, error) {
	return s.update(context.WithoutCancel(ctx), c.TenantID, c.ID, func(tx pgx.Tx, cur *Command) (bool, error) {
		if cur.State != StateAuthorized {
			return false, nil
		}
		now := s.now()
		cur.LeaseUntil, cur.CompletedAt, cur.Error = nil, &now, strp(detail)
		return true, s.move(ctx, tx, cur, to, action, detail)
	})
}

// markSent records a successful hand-off: TCP → dispatched (awaiting a
// result until timeout), SMS → acknowledged (gateway accepted). Commands
// that waited in the offline queue emit queuedCommandSent.
func (s *Service) markSent(ctx context.Context, c *Command, via string) (*Command, error) {
	return s.update(context.WithoutCancel(ctx), c.TenantID, c.ID, func(tx pgx.Tx, cur *Command) (bool, error) {
		if cur.State != StateAuthorized {
			return false, nil
		}
		now := s.now()
		cur.LeaseUntil, cur.NextAttemptAt, cur.Error = nil, nil, nil
		cur.DeliveredVia, cur.DispatchedAt = strp(via), &now
		to, detail := StateDispatched, "written to device session"
		if via == ChannelSMS {
			to, detail = StateAcknowledged, "accepted by SMS gateway"
		} else {
			t := now.Add(s.opt.DefaultTimeout)
			cur.TimeoutAt = &t
		}
		if err := s.move(ctx, tx, cur, to, "command.dispatch", detail); err != nil {
			return false, err
		}
		if cur.QueuedOffline && s.d.Events != nil {
			if _, err := s.d.Events.Emit(ctx, tx, contracts.NewEvent{TenantID: cur.TenantID, DeviceID: cur.DeviceID,
				Type: contracts.EventQueuedCommandSent, Key: "queuedCommandSent:" + cur.ID.String(), EventTime: now,
				Attributes: map[string]any{"commandId": cur.ID.String(), "commandType": cur.Type}}); err != nil {
				return false, err
			}
		}
		return true, nil
	})
}

// ------------------------------------------------------------ results (contracts.CommandResultSink)

// MaxResultLength bounds stored results.
const MaxResultLength = 4096

// DeviceResult correlates a decoded device response with the dispatched
// command (by correlation id when the protocol provides one, otherwise the
// most recently dispatched command of the device), records it and emits a
// commandResult event (upstream CommandResultEventHandler). Results that
// match no command still produce the event.
func (s *Service) DeviceResult(ctx context.Context, ref contracts.DeviceRef, res protocol.CommandResult) error {
	if ref.TenantID == uuid.Nil || ref.DeviceID == uuid.Nil {
		return errors.New("commands: result without device reference")
	}
	text := strings.ToValidUTF8(res.Result, "?")
	if len(text) > MaxResultLength {
		text = text[:MaxResultLength]
	}
	at := res.Time.UTC()
	if at.IsZero() {
		at = s.now()
	}
	var matched *Command
	err := s.d.DB.Tx(ctx, database.Tenant(ref.TenantID), func(tx pgx.Tx) error {
		var c *Command
		var err error
		if id, perr := uuid.Parse(strings.TrimSpace(res.Correlation)); perr == nil {
			c, err = s.repo.get(ctx, tx, ref.TenantID, id, true)
			if err == nil && (c.DeviceID != ref.DeviceID || (c.State != StateDispatched && c.State != StateAcknowledged)) {
				c, err = nil, pgx.ErrNoRows
			}
		} else {
			c, err = s.repo.latestDispatched(ctx, tx, ref.TenantID, ref.DeviceID, s.now().Add(-s.opt.QueueExpiry))
		}
		if err != nil && !database.IsNoRows(err) {
			return err
		}
		if c != nil {
			now := s.now()
			to, detail := StateResult, "result received"
			if text == "" {
				to, detail = StateAcknowledged, "acknowledged by device"
			}
			if !(to == StateAcknowledged && c.State == StateAcknowledged) {
				if text != "" {
					c.Result = &text
				}
				c.CompletedAt, c.TimeoutAt = &now, nil
				if err := s.move(ctx, tx, c, to, "command.result", detail); err != nil {
					return err
				}
				if err := s.repo.save(ctx, tx, c); err != nil {
					return err
				}
				matched = c
			}
		}
		if text == "" || s.d.Events == nil {
			return nil
		}
		h := sha256.Sum256([]byte(text))
		attrs := map[string]any{"result": text}
		if c != nil {
			attrs["commandId"] = c.ID.String()
			attrs["commandType"] = c.Type
		}
		_, err = s.d.Events.Emit(ctx, tx, contracts.NewEvent{TenantID: ref.TenantID, DeviceID: ref.DeviceID,
			Type: contracts.EventCommandResult, EventTime: at, Attributes: attrs,
			Key: fmt.Sprintf("commandResult:%s:%d:%s", ref.DeviceID, at.UnixNano(), hex.EncodeToString(h[:8]))})
		return err
	})
	if err != nil {
		return err
	}
	if matched != nil {
		s.published(matched)
	} else if s.d.Outbox != nil {
		s.d.Outbox.Notify()
	}
	return nil
}

// ------------------------------------------------------------ offline queue / lifecycle

// Start registers the offline-queue flush on device connect.
func (s *Service) Start(context.Context) error {
	if s.d.Router != nil {
		s.d.Router.OnConnect(s.OnConnect)
	}
	return nil
}

// Stop waits for in-flight queue flushes (bounded by ctx).
func (s *Service) Stop(ctx context.Context) error {
	s.cancel()
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// OnConnect flushes the device's offline queue asynchronously (in request
// order) so the gateway session is never blocked.
func (s *Service) OnConnect(_ context.Context, ref contracts.DeviceRef) {
	if s.ctx.Err() != nil {
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ctx, cancel := context.WithTimeout(s.ctx, 2*time.Minute)
		defer cancel()
		if _, err := s.FlushDevice(ctx, ref.TenantID, ref.DeviceID); err != nil && ctx.Err() == nil {
			s.d.Log.Warn("command queue flush failed", "device", ref.DeviceID, "err", err)
		}
	}()
}

// FlushDevice dispatches queued (authorized) commands of a device in order
// and returns how many were handed to the device.
func (s *Service) FlushDevice(ctx context.Context, tenant, device uuid.UUID) (int, error) {
	var ids []uuid.UUID
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		ids, err = s.repo.pendingForDevice(ctx, tx, tenant, device, 100)
		return err
	})
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, id := range ids {
		c, _, err := s.dispatch(ctx, tenant, id)
		if err != nil {
			return sent, err
		}
		if c == nil {
			continue
		}
		if c.State == StateDispatched || c.State == StateAcknowledged {
			sent++
		} else if c.State == StateAuthorized && c.QueuedOffline && c.NextAttemptAt == nil {
			break // device went offline again; keep order
		}
	}
	return sent, nil
}

// JobName is the lifecycle job.
const JobName = "commands.lifecycle"

// Job returns the scheduler job handling expiry, timeouts and retries.
func (s *Service) Job() scheduler.Job {
	return scheduler.Job{Name: JobName, Every: 5 * time.Second, Timeout: 2 * time.Minute, RunAtStart: true,
		Run: func(ctx context.Context) error { _, err := s.RunLifecycle(ctx); return err }}
}

// LifecycleStats reports one lifecycle run.
type LifecycleStats struct {
	Expired, TimedOut, Retried, Dispatched int
}

// RunLifecycle expires open commands past commands.queueExpiry, times out
// dispatched commands past commands.defaultTimeout (re-authorizing
// retryable ones within commands.maxRetries) and re-dispatches due
// authorized commands whose device is online (or SMS retries).
func (s *Service) RunLifecycle(ctx context.Context) (LifecycleStats, error) {
	var st LifecycleStats
	var expired, timed, due []ref
	now := s.now()
	err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		if expired, err = s.repo.expiredOpen(ctx, tx, now, 500); err != nil {
			return err
		}
		if timed, err = s.repo.timedOut(ctx, tx, now, 500); err != nil {
			return err
		}
		due, err = s.repo.dueAuthorized(ctx, tx, now, 500)
		return err
	})
	if err != nil {
		return st, err
	}
	var errs []error
	for _, r := range expired {
		c, err := s.update(ctx, r.Tenant, r.ID, func(tx pgx.Tx, c *Command) (bool, error) {
			if !Open(c.State) || s.now().Before(c.ExpiresAt) || (c.LeaseUntil != nil && c.LeaseUntil.After(s.now())) {
				return false, nil
			}
			now := s.now()
			c.CompletedAt, c.Error = &now, strp("queue expiry reached before delivery")
			return true, s.move(ctx, tx, c, StateExpired, "command.expire", "queue expiry reached before delivery")
		})
		if err != nil {
			errs = append(errs, err)
		} else if c != nil && c.State == StateExpired {
			st.Expired++
		}
	}
	for _, r := range timed {
		proto := ""
		if dev, err := s.d.Directory.Get(ctx, r.Tenant, r.Device); err == nil {
			proto = dev.Protocol
		}
		c, err := s.update(ctx, r.Tenant, r.ID, func(tx pgx.Tx, c *Command) (bool, error) {
			if c.State != StateDispatched || c.TimeoutAt == nil || c.TimeoutAt.After(s.now()) {
				return false, nil
			}
			now := s.now()
			c.TimeoutAt = nil
			if s.retryable(c, proto) && now.Before(c.ExpiresAt) {
				c.NextAttemptAt, c.DispatchedAt = &now, nil
				return true, s.move(ctx, tx, c, StateAuthorized, "command.retry", "no result before timeout; retrying")
			}
			c.CompletedAt, c.Error = &now, strp("no result before timeout")
			return true, s.move(ctx, tx, c, StateTimeout, "command.timeout", "no result before timeout")
		})
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if c != nil && c.State == StateTimeout {
			st.TimedOut++
		} else if c != nil && c.State == StateAuthorized {
			st.Retried++
			due = append(due, r)
		}
	}
	for _, r := range due {
		c, err := s.load(ctx, r.Tenant, r.ID, false)
		if err != nil || c.State != StateAuthorized {
			continue
		}
		if c.Channel != ChannelSMS {
			if s.d.Router == nil {
				continue
			}
			if _, ok := s.d.Router.Session(c.DeviceID); !ok {
				continue // offline: flushed on connect
			}
		}
		out, _, err := s.dispatch(ctx, r.Tenant, r.ID)
		if err != nil {
			errs = append(errs, err)
		} else if out != nil && (out.State == StateDispatched || out.State == StateAcknowledged) {
			st.Dispatched++
		}
	}
	return st, errors.Join(errs...)
}
