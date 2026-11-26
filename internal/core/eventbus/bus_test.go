package eventbus

import (
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func env(t *testing.T, typ string) Envelope {
	t.Helper()
	e, err := New(typ, 1, uuid.New(), time.Now(), map[string]any{"x": 1})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestEnvelopeValidation(t *testing.T) {
	if _, err := New("t", 0, uuid.New(), time.Now(), map[string]int{}); err == nil {
		t.Fatal("version 0 accepted")
	}
	if _, err := New("t", 1, uuid.New(), time.Now(), []int{1}); err == nil {
		t.Fatal("non-object data accepted")
	}
	if _, err := New("", 1, uuid.New(), time.Now(), map[string]int{}); err == nil {
		t.Fatal("empty type accepted")
	}
	a, _ := NewKeyed("k1", "t", 1, uuid.Nil, time.Now(), map[string]int{})
	b, _ := NewKeyed("k1", "t", 1, uuid.Nil, time.Now(), map[string]int{})
	c, _ := NewKeyed("k2", "t", 1, uuid.Nil, time.Now(), map[string]int{})
	if a.ID != b.ID || a.ID == c.ID {
		t.Fatal("keyed ids must be deterministic and distinct")
	}
	if a.TenantID != "" {
		t.Fatal("nil tenant must be empty")
	}
}

func TestPatternsAndDropOnFull(t *testing.T) {
	b := NewBus()
	all := b.Subscribe(10, "*")
	pos := b.Subscribe(1, "position.*")
	exact := b.Subscribe(10, "event.created")
	b.Publish(env(t, "position.live"))
	b.Publish(env(t, "position.created")) // pos buffer full → dropped for pos only
	b.Publish(env(t, "event.created"))
	if len(all.C) != 3 || len(pos.C) != 1 || len(exact.C) != 1 {
		t.Fatalf("delivery: all=%d pos=%d exact=%d", len(all.C), len(pos.C), len(exact.C))
	}
	if pos.Dropped() != 1 {
		t.Fatalf("dropped=%d", pos.Dropped())
	}
	_, dropped, subs := b.Stats()
	if dropped != 1 || subs != 3 {
		t.Fatalf("stats dropped=%d subs=%d", dropped, subs)
	}
	pos.Close()
	pos.Close() // idempotent
	b.Close()
	b.Publish(env(t, "position.live")) // no panic after close
	all.Close()
}

func TestConcurrentPublishSubscribe(t *testing.T) {
	b := NewBus()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := b.Subscribe(4, "*")
			for j := 0; j < 100; j++ {
				b.Publish(Envelope{ID: "x", Type: "t", Version: 1, OccurredAt: time.Now(), Data: []byte("{}")})
			}
			s.Close()
		}()
	}
	wg.Wait()
	b.Close()
}
