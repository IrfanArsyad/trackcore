package session

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
)

// ErrPoolClosed is returned after Stop.
var ErrPoolClosed = errors.New("gateway: ingest pool stopped")

// Pool is the bounded ingest worker pool. Do enqueues a job and waits for
// its completion; when the queue is full Do blocks (backpressure: the
// calling connection stops reading) instead of dropping data.
type Pool struct {
	jobs    chan *job
	workers int

	mu      sync.RWMutex
	closed  bool
	wg      sync.WaitGroup
	started atomic.Bool

	inFlight     atomic.Int64
	waits        atomic.Uint64 // Do calls that found the queue full
	completed    atomic.Uint64
	failed       atomic.Uint64
	rejectedStop atomic.Uint64
}

type job struct {
	ctx  context.Context
	fn   func(context.Context) error
	done chan error
}

// NewPool creates a pool with workers goroutines and a queue of queue jobs.
func NewPool(workers, queue int) *Pool {
	if workers <= 0 {
		workers = 1
	}
	if queue < 0 {
		queue = 0
	}
	return &Pool{jobs: make(chan *job, queue), workers: workers}
}

// Start launches the workers (idempotent).
func (p *Pool) Start() {
	if !p.started.CompareAndSwap(false, true) {
		return
	}
	for i := 0; i < p.workers; i++ {
		p.wg.Add(1)
		go p.work()
	}
}

func (p *Pool) work() {
	defer p.wg.Done()
	for j := range p.jobs {
		p.inFlight.Add(1)
		err := runJob(j)
		p.inFlight.Add(-1)
		if err != nil {
			p.failed.Add(1)
		} else {
			p.completed.Add(1)
		}
		j.done <- err
	}
}

func runJob(j *job) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("gateway: ingest job panic: %v", r)
		}
	}()
	if e := j.ctx.Err(); e != nil {
		return e
	}
	return j.fn(j.ctx)
}

// Do runs fn on a worker and returns its error. It blocks while the queue is
// full and returns ctx.Err() if ctx ends before the job is queued. Once
// queued the job always runs (with ctx) and Do waits for it.
func (p *Pool) Do(ctx context.Context, fn func(context.Context) error) error {
	j := &job{ctx: ctx, fn: fn, done: make(chan error, 1)}
	p.mu.RLock()
	if p.closed {
		p.mu.RUnlock()
		p.rejectedStop.Add(1)
		return ErrPoolClosed
	}
	select {
	case p.jobs <- j:
	default:
		p.waits.Add(1)
		select {
		case p.jobs <- j:
		case <-ctx.Done():
			p.mu.RUnlock()
			return ctx.Err()
		}
	}
	p.mu.RUnlock()
	return <-j.done
}

// Stop stops accepting jobs, lets queued jobs finish and waits for workers
// (bounded by ctx).
func (p *Pool) Stop(ctx context.Context) error {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		close(p.jobs)
	}
	p.mu.Unlock()
	if !p.started.Load() {
		// drain jobs that can never run
		for j := range p.jobs {
			j.done <- ErrPoolClosed
		}
		return nil
	}
	done := make(chan struct{})
	go func() { p.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// PoolStats is the admin/metrics view.
type PoolStats struct {
	Workers   int    `json:"workers"`
	Capacity  int    `json:"capacity"`
	Depth     int    `json:"depth"`
	InFlight  int64  `json:"inFlight"`
	Waits     uint64 `json:"backpressureWaits"`
	Completed uint64 `json:"completed"`
	Failed    uint64 `json:"failed"`
}

// Stats returns a snapshot.
func (p *Pool) Stats() PoolStats {
	return PoolStats{Workers: p.workers, Capacity: cap(p.jobs), Depth: len(p.jobs), InFlight: p.inFlight.Load(),
		Waits: p.waits.Load(), Completed: p.completed.Load(), Failed: p.failed.Load()}
}
