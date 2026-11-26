package forwarding

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/database"
	"trackcore/internal/core/egress"
)

// netConn is the subset of net.Conn used by raw forwarders.
type netConn interface {
	io.Writer
	Close() error
	SetDeadline(t time.Time) error
}

var _ netConn = net.Conn(nil)

// Signature and correlation headers.
const (
	HeaderSignature = "X-TrackCore-Signature"
	HeaderEventID   = "X-TrackCore-Event-Id"
	userAgent       = "TrackCore-Forwarder/1.0"
)

// Sign computes the HMAC-SHA256 signature header value
// "t=<unix>,v1=<hex(hmac(secret, t + "." + payload))>".
func Sign(secret string, t time.Time, payload []byte) string {
	ts := strconv.FormatInt(t.Unix(), 10)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts))
	m.Write([]byte("."))
	m.Write(payload)
	return "t=" + ts + ",v1=" + hex.EncodeToString(m.Sum(nil))
}

// Verify checks a signature header against payload with a clock tolerance
// (helper for receivers and tests).
func Verify(secret, header string, payload []byte, now time.Time, tolerance time.Duration) bool {
	var ts int64
	var sig string
	for _, part := range bytes.Split([]byte(header), []byte(",")) {
		k, v, ok := bytes.Cut(part, []byte("="))
		if !ok {
			continue
		}
		switch string(k) {
		case "t":
			ts, _ = strconv.ParseInt(string(v), 10, 64)
		case "v1":
			sig = string(v)
		}
	}
	if ts == 0 || sig == "" {
		return false
	}
	t := time.Unix(ts, 0)
	if d := now.Sub(t); d > tolerance || d < -tolerance {
		return false
	}
	want := Sign(secret, t, payload)
	return hmac.Equal([]byte(want), []byte("t="+strconv.FormatInt(ts, 10)+",v1="+sig))
}

// outcome of one delivery attempt.
type outcome struct {
	err        error
	permanent  bool
	httpStatus int
	latencyMs  int
}

// errPermanent marks failures that retrying cannot fix.
var errPermanent = errors.New("permanent")

// deliver performs one attempt for one item.
func (s *Service) deliver(ctx context.Context, f *Forwarder, eventID uuid.UUID, kind string, payload []byte) outcome {
	timeout := time.Duration(f.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = defaultTimeoutMs * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()
	var out outcome
	switch f.Type {
	case TypeJSON:
		out = s.deliverHTTP(ctx, f, eventID, http.MethodPost, f.URL, payload)
	case TypeURL:
		var pd PositionData
		if err := json.Unmarshal(payload, &pd); err != nil {
			out = outcome{err: fmt.Errorf("%w: undecodable payload", errPermanent), permanent: true}
			break
		}
		u, err := FormatURL(f.URL, pd)
		if err != nil {
			out = outcome{err: fmt.Errorf("%w: %v", errPermanent, err), permanent: true}
			break
		}
		out = s.deliverHTTP(ctx, f, eventID, http.MethodGet, u, nil)
	case TypeTCP, TypeUDP:
		out = s.deliverRaw(ctx, f, payload)
	default:
		out = outcome{err: fmt.Errorf("%w: unsupported type %q", errPermanent, f.Type), permanent: true}
	}
	out.latencyMs = int(time.Since(start).Milliseconds())
	return out
}

func (s *Service) deliverHTTP(ctx context.Context, f *Forwarder, eventID uuid.UUID, method, rawURL string, body []byte) outcome {
	if _, err := s.d.Egress.ValidateURL(rawURL); err != nil {
		return outcome{err: err, permanent: true}
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, rd)
	if err != nil {
		return outcome{err: fmt.Errorf("%w: %v", errPermanent, err), permanent: true}
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set(HeaderEventID, eventID.String())
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	switch f.AuthType {
	case AuthHeader:
		lines, err := ParseHeaderLines(f.AuthSecret)
		if err != nil {
			return outcome{err: fmt.Errorf("%w: invalid header configuration", errPermanent), permanent: true}
		}
		for _, h := range lines {
			req.Header.Set(h[0], h[1])
		}
	case AuthBasic:
		req.SetBasicAuth(f.AuthUsername, f.AuthSecret)
	case AuthBearer:
		req.Header.Set("Authorization", "Bearer "+f.AuthSecret)
	}
	if f.SigningSecret != "" {
		signed := body
		if body == nil {
			// GET (url type): the signed payload is the full request URL.
			signed = []byte(rawURL)
		}
		req.Header.Set(HeaderSignature, Sign(f.SigningSecret, s.d.Now(), signed))
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return outcome{err: redactURLError(err), permanent: errors.Is(err, egress.ErrBlocked)}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	out := outcome{httpStatus: resp.StatusCode}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		// upstream: anything outside 2xx fails ("HTTP code N"); 4xx other than
		// 408/429 cannot succeed on retry.
		out.err = fmt.Errorf("HTTP code %d", resp.StatusCode)
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != 408 && resp.StatusCode != 429 {
			out.permanent = true
		}
	}
	return out
}

// redactURLError strips the URL (which may carry credentials in the query)
// from client errors.
func redactURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return ue.Err
	}
	return err
}

func (s *Service) deliverRaw(ctx context.Context, f *Forwarder, payload []byte) outcome {
	var rd RawData
	if err := json.Unmarshal(payload, &rd); err != nil {
		return outcome{err: fmt.Errorf("%w: undecodable payload", errPermanent), permanent: true}
	}
	data, err := hex.DecodeString(rd.Hex)
	if err != nil {
		return outcome{err: fmt.Errorf("%w: invalid raw hex", errPermanent), permanent: true}
	}
	if err := validateAddress(f.Address, s.d.Egress); err != nil {
		return outcome{err: err, permanent: true}
	}
	conn, err := s.d.Dial(ctx, f.Type, f.Address)
	if err != nil {
		return outcome{err: err, permanent: errors.Is(err, egress.ErrBlocked)}
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if _, err := conn.Write(data); err != nil {
		return outcome{err: err}
	}
	return outcome{}
}

// ------------------------------------------------------------ worker

// Notify wakes the delivery worker.
func (s *Service) Notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Start launches the delivery worker.
func (s *Service) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return nil
	}
	wctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	s.cancel = cancel
	s.wg.Add(1)
	go s.loop(wctx)
	return nil
}

// Stop stops the worker; leased items are re-leased after LeaseTTL.
func (s *Service) Stop(ctx context.Context) error {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) loop(ctx context.Context) {
	defer s.wg.Done()
	t := time.NewTicker(s.d.PollInterval)
	defer t.Stop()
	for {
		n, err := s.RunOnce(ctx)
		if err != nil && ctx.Err() == nil {
			s.d.Log.Warn("forwarding poll failed", "err", err)
		}
		if n > 0 && ctx.Err() == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.wake:
		}
	}
}

// RunOnce leases and delivers one batch; exported for deterministic tests.
func (s *Service) RunOnce(ctx context.Context) (int, error) {
	var items []leasedItem
	err := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		items, err = s.repo.lease(ctx, tx, s.d.BatchSize, s.d.LeaseTTL)
		return err
	})
	if err != nil || len(items) == 0 {
		return 0, err
	}
	sem := make(chan struct{}, s.d.Concurrency)
	var wg sync.WaitGroup
	for _, it := range items {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			s.process(ctx, it)
		}()
	}
	wg.Wait()
	return len(items), nil
}

func (s *Service) process(ctx context.Context, it leasedItem) {
	out := s.deliver(ctx, it.F, it.EventID, it.Kind, it.Payload)
	now := s.d.Now()
	evID := it.EventID
	d := Delivery{ForwarderID: it.F.ID, EventID: &evID, Kind: it.Kind, Attempt: it.Attempts, LatencyMs: out.latencyMs}
	if out.httpStatus != 0 {
		hs := out.httpStatus
		d.HTTPStatus = &hs
	}
	wctx := context.WithoutCancel(ctx)
	var err error
	switch {
	case out.err == nil:
		d.Status = StatusSuccess
		err = s.d.DB.Tx(wctx, database.Tenant(it.TenantID), func(tx pgx.Tx) error {
			if err := s.repo.complete(wctx, tx, it, StatusSuccess, nil, now); err != nil {
				return err
			}
			return s.repo.logDelivery(wctx, tx, it.TenantID, d)
		})
		s.count(it.F.Type, StatusSuccess, 1)
	case out.permanent || it.Attempts >= s.d.MaxAttempts:
		msg := truncate(out.err.Error(), 1000)
		d.Status, d.Error = StatusDead, &msg
		err = s.d.DB.Tx(wctx, database.Tenant(it.TenantID), func(tx pgx.Tx) error {
			if err := s.repo.complete(wctx, tx, it, StatusDead, &msg, now); err != nil {
				return err
			}
			return s.repo.logDelivery(wctx, tx, it.TenantID, d)
		})
		s.d.Log.Warn("forwarding item dead-lettered", "forwarder", it.F.ID, "attempts", it.Attempts, "err", msg)
		s.count(it.F.Type, StatusDead, 1)
	default:
		msg := truncate(out.err.Error(), 1000)
		d.Status, d.Error = StatusFailure, &msg
		backoff := Backoff(it.Attempts, s.d.BackoffBase, s.d.BackoffMax)
		err = s.d.DB.Tx(wctx, database.Tenant(it.TenantID), func(tx pgx.Tx) error {
			if err := s.repo.retry(wctx, tx, it, backoff, msg, now); err != nil {
				return err
			}
			return s.repo.logDelivery(wctx, tx, it.TenantID, d)
		})
		s.count(it.F.Type, StatusFailure, 1)
	}
	if err != nil {
		s.d.Log.Error("forwarding bookkeeping failed", "forwarder", it.F.ID, "err", err)
	}
}

// Backoff returns base*2^(attempt-1) plus up to 25% jitter, capped at max
// (upstream forward.retry.delay doubles on each failure).
func Backoff(attempt int, base, max time.Duration) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	d := time.Duration(math.Min(float64(base)*math.Pow(2, float64(attempt-1)), float64(max)))
	d += time.Duration(rand.Int64N(int64(d/4) + 1))
	if d > max {
		d = max
	}
	return d
}

// PurgeDeliveries removes delivery-log rows older than DeliveryRetention.
func (s *Service) PurgeDeliveries(ctx context.Context) (int64, error) {
	cutoff := s.d.Now().Add(-s.d.DeliveryRetention)
	var total int64
	for {
		var n int64
		err := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
			var err error
			n, err = s.repo.purgeDeliveries(ctx, tx, cutoff, 5000)
			return err
		})
		if err != nil {
			return total, err
		}
		total += n
		if n < 5000 {
			return total, nil
		}
	}
}
