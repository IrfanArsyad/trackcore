// Package outbox implements the durable PostgreSQL transactional outbox.
//
// Producers call Enqueue inside the same transaction that changes domain
// state; one row is written per registered consumer subscribed to the topic.
// Workers lease rows with FOR UPDATE SKIP LOCKED, preserving per-partition
// (normally per-device) ordering, retry with exponential backoff and move
// rows to "dead" after MaxAttempts. Expired leases are recovered
// automatically, so a crash between commit and processing never loses work.
// Consumers must be idempotent: the envelope ID is a stable dedupe key.
package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
)

// Handler processes one envelope. Returning an error schedules a retry;
// returning a Permanent error dead-letters the row immediately.
type Handler func(ctx context.Context, e eventbus.Envelope) error

// Consumer is a named durable subscriber.
type Consumer struct {
	Name    string
	Topics  []string // exact topics or prefix patterns ending in "*"
	Handler Handler
	// Concurrency is the number of partitions processed in parallel (default 1).
	Concurrency int
}

// PermanentError marks a failure that must not be retried.
type PermanentError struct{ Err error }

func (p PermanentError) Error() string { return "permanent: " + p.Err.Error() }
func (p PermanentError) Unwrap() error { return p.Err }

// Permanent wraps err as non-retryable.
func Permanent(err error) error { return PermanentError{Err: err} }

// Options tune the workers.
type Options struct {
	// Workers is the default number of partitions a consumer processes in
	// parallel (per-partition order is always preserved).
	Workers int
	// MaxInFlight caps handler executions across all consumers (default 2×Workers).
	MaxInFlight  int
	BatchSize    int
	LeaseTTL     time.Duration
	PollInterval time.Duration
	MaxAttempts  int
	MaxBackoff   time.Duration
	Retention    time.Duration
}

func (o *Options) defaults() {
	if o.Workers <= 0 {
		o.Workers = 1
	}
	if o.MaxInFlight <= 0 {
		o.MaxInFlight = 2 * o.Workers
	}
	if o.BatchSize <= 0 {
		o.BatchSize = 100
	}
	if o.LeaseTTL <= 0 {
		o.LeaseTTL = time.Minute
	}
	if o.PollInterval <= 0 {
		o.PollInterval = 500 * time.Millisecond
	}
	if o.MaxAttempts <= 0 {
		o.MaxAttempts = 12
	}
	if o.MaxBackoff <= 0 {
		o.MaxBackoff = 10 * time.Minute
	}
	if o.Retention <= 0 {
		o.Retention = 72 * time.Hour
	}
}

// Outbox is the registry of consumers plus the worker pool.
type Outbox struct {
	db    *database.DB
	log   *slog.Logger
	opt   Options
	owner string

	mu        sync.RWMutex
	consumers map[string]*Consumer
	started   bool

	wake     chan struct{}
	inflight chan struct{}
	cancel   context.CancelFunc
	wg       sync.WaitGroup

	processed atomic.Uint64
	failed    atomic.Uint64
}

// New creates an outbox.
func New(db *database.DB, opt Options, log *slog.Logger) *Outbox {
	opt.defaults()
	host, _ := os.Hostname()
	if log == nil {
		log = slog.Default()
	}
	return &Outbox{db: db, log: log.With("component", "outbox"), opt: opt,
		owner: fmt.Sprintf("%s-%d", host, os.Getpid()), consumers: map[string]*Consumer{}, wake: make(chan struct{}, 1),
		inflight: make(chan struct{}, opt.MaxInFlight)}
}

// Register adds a consumer. It must be called before Start.
func (o *Outbox) Register(c Consumer) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.started {
		return errors.New("outbox: register after start")
	}
	if c.Name == "" || c.Handler == nil || len(c.Topics) == 0 {
		return errors.New("outbox: consumer requires name, topics and handler")
	}
	if _, dup := o.consumers[c.Name]; dup {
		return fmt.Errorf("outbox: duplicate consumer %q", c.Name)
	}
	if c.Concurrency <= 0 {
		// distinct partitions (devices) run in parallel; each partition
		// is still processed strictly in order by a single goroutine
		c.Concurrency = o.opt.Workers
	}
	cc := c
	o.consumers[c.Name] = &cc
	return nil
}

// Consumers returns registered consumer names subscribed to topic.
func (o *Outbox) subscribers(topic string) []string {
	o.mu.RLock()
	defer o.mu.RUnlock()
	var out []string
	for name, c := range o.consumers {
		for _, p := range c.Topics {
			if p == topic || p == "*" || (strings.HasSuffix(p, "*") && strings.HasPrefix(topic, strings.TrimSuffix(p, "*"))) {
				out = append(out, name)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

// Enqueue writes the envelope for every subscribed consumer inside tx.
// Duplicate event IDs per consumer are ignored (idempotent replay).
// It returns the number of rows inserted.
func (o *Outbox) Enqueue(ctx context.Context, tx pgx.Tx, e eventbus.Envelope, partitionKey string) (int, error) {
	if err := e.Validate(); err != nil {
		return 0, err
	}
	subs := o.subscribers(e.Type)
	if len(subs) == 0 {
		return 0, nil
	}
	payload, err := json.Marshal(e)
	if err != nil {
		return 0, err
	}
	var tenant any
	if e.TenantID != "" {
		tenant = e.TenantID
	}
	// one round trip for every subscribed consumer
	tag, err := tx.Exec(ctx, `INSERT INTO outbox (event_id, tenant_id, topic, consumer, partition_key, payload)
		SELECT $1, $2, $3, c, $5, $6 FROM unnest($4::text[]) AS c
		ON CONFLICT (consumer, event_id) DO NOTHING`,
		e.ID, tenant, e.Type, subs, partitionKey, payload)
	if err != nil {
		return 0, fmt.Errorf("outbox: enqueue: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

// Notify wakes the workers after a commit (low-latency path).
func (o *Outbox) Notify() {
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

// Start launches one polling loop per consumer.
func (o *Outbox) Start(ctx context.Context) error {
	o.mu.Lock()
	if o.started {
		o.mu.Unlock()
		return nil
	}
	o.started = true
	cs := make([]*Consumer, 0, len(o.consumers))
	for _, c := range o.consumers {
		cs = append(cs, c)
	}
	o.mu.Unlock()
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	o.cancel = cancel
	wakes := make([]chan struct{}, len(cs))
	for i, c := range cs {
		wakes[i] = make(chan struct{}, 1)
		o.wg.Add(1)
		go o.loop(ctx, c, wakes[i])
	}
	// fan the single wake signal to all consumer loops
	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case <-o.wake:
				for _, w := range wakes {
					select {
					case w <- struct{}{}:
					default:
					}
				}
			}
		}
	}()
	return nil
}

// Stop stops workers; leased-but-unfinished rows are recovered after lease expiry.
func (o *Outbox) Stop(ctx context.Context) error {
	if o.cancel != nil {
		o.cancel()
	}
	done := make(chan struct{})
	go func() { o.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (o *Outbox) loop(ctx context.Context, c *Consumer, wake <-chan struct{}) {
	defer o.wg.Done()
	t := time.NewTicker(o.opt.PollInterval)
	defer t.Stop()
	for {
		n, err := o.RunOnce(ctx, c.Name)
		if err != nil && ctx.Err() == nil {
			o.log.Warn("outbox poll failed", "consumer", c.Name, "err", err)
		}
		if n > 0 && ctx.Err() == nil {
			continue // drain while work is available
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-wake:
		}
	}
}

type leased struct {
	id        int64
	partition string
	attempts  int
	env       eventbus.Envelope
}

// RunOnce leases and processes one batch for the named consumer; exported
// for deterministic tests. It returns the number of rows leased.
func (o *Outbox) RunOnce(ctx context.Context, consumer string) (int, error) {
	o.mu.RLock()
	c, ok := o.consumers[consumer]
	o.mu.RUnlock()
	if !ok {
		return 0, fmt.Errorf("outbox: unknown consumer %q", consumer)
	}
	// Outbox work is replayable and idempotent: commit asynchronously
	// (database.WithAsyncCommit) so consumers do not wait on WAL flushes.
	ctx = database.WithAsyncCommit(ctx)
	var rows []leased
	err := o.db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		// Lease ready rows in id order, skipping any partition whose earlier
		// row is in flight (unexpired lease) or waiting for a retry backoff,
		// so per-partition ordering is preserved while a burst from one
		// device is still drained in a single batch.
		r, err := tx.Query(ctx, `
			WITH cand AS (
			  SELECT o.id FROM outbox o
			  WHERE o.consumer = $1
			    AND o.status IN ('pending','leased')
			    AND o.available_at <= now()
			    AND (o.status = 'pending' OR o.lease_until < now())
			    AND NOT EXISTS (
			      SELECT 1 FROM outbox p
			      WHERE p.consumer = o.consumer AND p.partition_key = o.partition_key
			        AND p.id < o.id AND p.status IN ('pending','leased')
			        AND ((p.status = 'leased' AND p.lease_until >= now()) OR p.available_at > now()))
			  ORDER BY o.id
			  LIMIT $2
			  FOR UPDATE SKIP LOCKED)
			UPDATE outbox u SET status = 'leased', lease_until = now() + $3::interval,
			       lease_owner = $4, attempts = u.attempts + 1
			FROM cand WHERE u.id = cand.id
			RETURNING u.id, u.partition_key, u.attempts, u.payload`,
			consumer, o.opt.BatchSize, fmt.Sprintf("%d milliseconds", o.opt.LeaseTTL.Milliseconds()), o.owner)
		if err != nil {
			return err
		}
		defer r.Close()
		for r.Next() {
			var l leased
			var payload []byte
			if err := r.Scan(&l.id, &l.partition, &l.attempts, &payload); err != nil {
				return err
			}
			if err := json.Unmarshal(payload, &l.env); err != nil {
				l.env = eventbus.Envelope{}
			}
			rows = append(rows, l)
		}
		return r.Err()
	})
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].id < rows[j].id })
	// group by partition; partitions run concurrently up to c.Concurrency
	groups := map[string][]leased{}
	order := []string{}
	for _, l := range rows {
		if _, ok := groups[l.partition]; !ok {
			order = append(order, l.partition)
		}
		groups[l.partition] = append(groups[l.partition], l)
	}
	sem := make(chan struct{}, c.Concurrency)
	var wg sync.WaitGroup
	var doneMu sync.Mutex
	var done []int64
	for _, p := range order {
		g := groups[p]
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			for i, l := range g {
				o.inflight <- struct{}{} // global cap across consumers (protects ingest's DB pool share)
				ok, completed := o.process(ctx, c, l)
				<-o.inflight
				if completed {
					doneMu.Lock()
					done = append(done, l.id)
					doneMu.Unlock()
				}
				if !ok {
					// release remaining rows of this partition to preserve order
					o.release(ctx, g[i+1:])
					return
				}
			}
		}()
	}
	wg.Wait()
	// Mark successful rows done in one statement. A crash before this point
	// leaves them leased; they are re-processed after lease expiry, which
	// consumers tolerate (at-least-once, idempotent handlers — ADR-011).
	if len(done) > 0 {
		wctx := context.WithoutCancel(ctx)
		_ = o.db.Tx(wctx, database.System(), func(tx pgx.Tx) error {
			_, err := tx.Exec(wctx, `UPDATE outbox SET status='done', processed_at=now(), lease_until=NULL, last_error=NULL WHERE id = ANY($1)`, done)
			return err
		})
	}
	return len(rows), nil
}

// process reports whether the partition may continue (ok) and whether the
// row succeeded (completed, to be marked done by the caller in batch).
// Dead-lettered rows are finalised here.
func (o *Outbox) process(ctx context.Context, c *Consumer, l leased) (ok, completed bool) {
	var herr error
	if l.env.ID == "" {
		herr = Permanent(errors.New("undecodable payload"))
	} else {
		herr = safeHandle(ctx, c.Handler, l.env)
	}
	wctx := context.WithoutCancel(ctx)
	if herr == nil {
		o.processed.Add(1)
		return true, true
	}
	o.failed.Add(1)
	var perm PermanentError
	dead := errors.As(herr, &perm) || l.attempts >= o.opt.MaxAttempts
	msg := herr.Error()
	if len(msg) > 2000 {
		msg = msg[:2000]
	}
	if dead {
		o.log.Error("outbox event dead-lettered", "consumer", c.Name, "event", l.env.ID, "type", l.env.Type, "attempts", l.attempts, "err", msg)
		_ = o.db.Tx(wctx, database.System(), func(tx pgx.Tx) error {
			_, err := tx.Exec(wctx, `UPDATE outbox SET status='dead', processed_at=now(), lease_until=NULL, last_error=$2 WHERE id=$1`, l.id, msg)
			return err
		})
		return true, false
	}
	backoff := Backoff(l.attempts, o.opt.MaxBackoff)
	o.log.Warn("outbox handler failed; retrying", "consumer", c.Name, "event", l.env.ID, "attempt", l.attempts, "backoff", backoff, "err", msg)
	_ = o.db.Tx(wctx, database.System(), func(tx pgx.Tx) error {
		_, err := tx.Exec(wctx, `UPDATE outbox SET status='pending', lease_until=NULL, last_error=$2,
			available_at = now() + $3::interval WHERE id=$1`, l.id, msg, fmt.Sprintf("%d milliseconds", backoff.Milliseconds()))
		return err
	})
	return false, false
}

func (o *Outbox) release(ctx context.Context, rest []leased) {
	if len(rest) == 0 {
		return
	}
	ids := make([]int64, len(rest))
	for i, l := range rest {
		ids[i] = l.id
	}
	wctx := context.WithoutCancel(ctx)
	_ = o.db.Tx(wctx, database.System(), func(tx pgx.Tx) error {
		_, err := tx.Exec(wctx, `UPDATE outbox SET status='pending', lease_until=NULL, attempts=greatest(attempts-1,0) WHERE id = ANY($1)`, ids)
		return err
	})
}

func safeHandle(ctx context.Context, h Handler, e eventbus.Envelope) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("handler panic: %v", p)
		}
	}()
	return h(ctx, e)
}

// Backoff returns exponential backoff with jitter, capped at max.
func Backoff(attempt int, max time.Duration) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	base := time.Duration(math.Min(float64(time.Second)*math.Pow(2, float64(attempt-1)), float64(max)))
	jitter := time.Duration(rand.Int64N(int64(base/4) + 1))
	d := base + jitter
	if d > max {
		d = max
	}
	return d
}

// Purge deletes completed rows older than the retention period.
func (o *Outbox) Purge(ctx context.Context) (int64, error) {
	var n int64
	err := o.db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM outbox WHERE status='done' AND processed_at < now() - $1::interval`,
			fmt.Sprintf("%d seconds", int64(o.opt.Retention.Seconds())))
		n = tag.RowsAffected()
		return err
	})
	return n, err
}

// Stats describes queue depth for metrics and admin.
type Stats struct {
	Consumer string  `json:"consumer"`
	Pending  int64   `json:"pending"`
	Leased   int64   `json:"leased"`
	Dead     int64   `json:"dead"`
	LagSec   float64 `json:"lagSeconds"`
}

// QueueStats returns per-consumer depth and lag.
func (o *Outbox) QueueStats(ctx context.Context) ([]Stats, error) {
	var out []Stats
	err := o.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		r, err := tx.Query(ctx, `SELECT consumer,
			count(*) FILTER (WHERE status='pending'), count(*) FILTER (WHERE status='leased'),
			count(*) FILTER (WHERE status='dead'),
			coalesce(extract(epoch FROM now() - min(created_at) FILTER (WHERE status IN ('pending','leased'))),0)
			FROM outbox WHERE status <> 'done' GROUP BY consumer ORDER BY consumer`)
		if err != nil {
			return err
		}
		defer r.Close()
		for r.Next() {
			var s Stats
			if err := r.Scan(&s.Consumer, &s.Pending, &s.Leased, &s.Dead, &s.LagSec); err != nil {
				return err
			}
			out = append(out, s)
		}
		return r.Err()
	})
	return out, err
}

// Counters returns processed and failed handler invocations since start.
func (o *Outbox) Counters() (processed, failed uint64) { return o.processed.Load(), o.failed.Load() }

// Requeue moves dead rows of a consumer back to pending (admin action).
func (o *Outbox) Requeue(ctx context.Context, consumer string) (int64, error) {
	var n int64
	err := o.db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE outbox SET status='pending', attempts=0, available_at=now(), last_error=NULL WHERE consumer=$1 AND status='dead'`, consumer)
		n = tag.RowsAffected()
		return err
	})
	return n, err
}
