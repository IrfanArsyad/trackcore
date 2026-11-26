package outbox_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/outbox"
	"trackcore/internal/testutil/pgtest"
)

type recorder struct {
	mu   sync.Mutex
	seen []string
	fail map[string]int // event key → remaining failures
}

func (r *recorder) handle(_ context.Context, e eventbus.Envelope) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var d struct{ N string }
	_ = e.Decode(&d)
	if r.fail[d.N] > 0 {
		r.fail[d.N]--
		return errors.New("transient")
	}
	r.seen = append(r.seen, d.N)
	return nil
}

func enqueue(t *testing.T, db *pgtest.DB, o *outbox.Outbox, tenant uuid.UUID, key, partition string, commit bool) {
	t.Helper()
	e, err := eventbus.NewKeyed(key, "position.created", 1, tenant, time.Now(), map[string]string{"N": key})
	if err != nil {
		t.Fatal(err)
	}
	errRollback := errors.New("rollback")
	err = db.Tx(context.Background(), database.Tenant(tenant), func(tx pgx.Tx) error {
		if _, err := o.Enqueue(context.Background(), tx, e, partition); err != nil {
			return err
		}
		if !commit {
			return errRollback
		}
		return nil
	})
	if commit && err != nil {
		t.Fatal(err)
	}
}

func drain(t *testing.T, o *outbox.Outbox, consumer string) {
	t.Helper()
	for i := 0; i < 50; i++ {
		n, err := o.RunOnce(context.Background(), consumer)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
}

func TestAtomicEnqueueOrderingAndDedupe(t *testing.T) {
	db := pgtest.New(t)
	tenant := db.Tenant(t, "T")
	o := outbox.New(db.DB, outbox.Options{BatchSize: 10, MaxAttempts: 3}, nil)
	rec := &recorder{fail: map[string]int{}}
	if err := o.Register(outbox.Consumer{Name: "c1", Topics: []string{"position.*"}, Handler: rec.handle}); err != nil {
		t.Fatal(err)
	}
	if err := o.Register(outbox.Consumer{Name: "c1", Topics: []string{"x"}, Handler: rec.handle}); err == nil {
		t.Fatal("duplicate consumer accepted")
	}
	enqueue(t, db, o, tenant, "a1", "devA", true)
	enqueue(t, db, o, tenant, "a2", "devA", true)
	enqueue(t, db, o, tenant, "rolled-back", "devA", false) // rollback → never visible
	enqueue(t, db, o, tenant, "a1", "devA", true)           // duplicate key → ignored
	enqueue(t, db, o, tenant, "b1", "devB", true)
	drain(t, o, "c1")
	got := map[string]bool{}
	for _, s := range rec.seen {
		got[s] = true
	}
	if len(rec.seen) != 3 || !got["a1"] || !got["a2"] || !got["b1"] {
		t.Fatalf("seen %v", rec.seen)
	}
	// per-partition order: a1 before a2
	ia, ib := -1, -1
	for i, s := range rec.seen {
		if s == "a1" {
			ia = i
		}
		if s == "a2" {
			ib = i
		}
	}
	if ia > ib {
		t.Fatalf("order violated: %v", rec.seen)
	}
}

func TestRetryBlocksPartitionThenDeadLetters(t *testing.T) {
	db := pgtest.New(t)
	tenant := db.Tenant(t, "T")
	o := outbox.New(db.DB, outbox.Options{BatchSize: 10, MaxAttempts: 2, MaxBackoff: time.Millisecond}, nil)
	rec := &recorder{fail: map[string]int{"p1": 1, "bad": 100}}
	_ = o.Register(outbox.Consumer{Name: "c", Topics: []string{"position.created"}, Handler: rec.handle})
	enqueue(t, db, o, tenant, "p1", "dev", true)
	enqueue(t, db, o, tenant, "p2", "dev", true)
	enqueue(t, db, o, tenant, "bad", "other", true)
	for i := 0; i < 20; i++ {
		_, _ = o.RunOnce(context.Background(), "c")
		time.Sleep(5 * time.Millisecond)
	}
	if len(rec.seen) != 2 || rec.seen[0] != "p1" || rec.seen[1] != "p2" {
		t.Fatalf("retry/order: %v", rec.seen)
	}
	stats, err := o.QueueStats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 1 || stats[0].Dead != 1 {
		t.Fatalf("dead letter stats: %+v", stats)
	}
	n, err := o.Requeue(context.Background(), "c")
	if err != nil || n != 1 {
		t.Fatalf("requeue: %d %v", n, err)
	}
}

func TestLeaseRecoveryAfterCrash(t *testing.T) {
	db := pgtest.New(t)
	tenant := db.Tenant(t, "T")
	o := outbox.New(db.DB, outbox.Options{BatchSize: 10, LeaseTTL: 50 * time.Millisecond}, nil)
	rec := &recorder{fail: map[string]int{}}
	_ = o.Register(outbox.Consumer{Name: "c", Topics: []string{"position.created"}, Handler: rec.handle})
	enqueue(t, db, o, tenant, "crash", "dev", true)
	// simulate a worker that leased the row and crashed before finishing
	db.Exec(t, `UPDATE outbox SET status='leased', lease_until=now() + interval '50 milliseconds', attempts=1`)
	if n, _ := o.RunOnce(context.Background(), "c"); n != 0 {
		t.Fatal("actively leased row must not be re-leased")
	}
	time.Sleep(80 * time.Millisecond)
	drain(t, o, "c")
	if len(rec.seen) != 1 || rec.seen[0] != "crash" {
		t.Fatalf("lease not recovered: %v", rec.seen)
	}
}

func TestHandlerPanicIsContained(t *testing.T) {
	db := pgtest.New(t)
	tenant := db.Tenant(t, "T")
	o := outbox.New(db.DB, outbox.Options{MaxAttempts: 1}, nil)
	_ = o.Register(outbox.Consumer{Name: "p", Topics: []string{"position.created"}, Handler: func(context.Context, eventbus.Envelope) error { panic("boom") }})
	enqueue(t, db, o, tenant, "x", "dev", true)
	drain(t, o, "p")
	stats, _ := o.QueueStats(context.Background())
	if len(stats) != 1 || stats[0].Dead != 1 {
		t.Fatalf("panic not dead-lettered: %+v", stats)
	}
}

func TestBackoffBounds(t *testing.T) {
	for a := 1; a < 30; a++ {
		d := outbox.Backoff(a, time.Minute)
		if d <= 0 || d > time.Minute {
			t.Fatalf("attempt %d backoff %v", a, d)
		}
	}
}
