package module

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
)

type fake struct {
	Base
	m        Manifest
	log      *[]string
	mu       *sync.Mutex
	startErr error
}

func (f fake) Manifest() Manifest { return f.m }
func (f fake) Start(context.Context) error {
	f.mu.Lock()
	*f.log = append(*f.log, "start:"+f.m.ID)
	f.mu.Unlock()
	return f.startErr
}
func (f fake) Stop(context.Context) error {
	f.mu.Lock()
	*f.log = append(*f.log, "stop:"+f.m.ID)
	f.mu.Unlock()
	return nil
}

func build(t *testing.T, mods ...Manifest) (*Registry, *[]string) {
	t.Helper()
	r := NewRegistry(nil)
	log := &[]string{}
	mu := &sync.Mutex{}
	for _, m := range mods {
		if err := r.Register(fake{m: m, log: log, mu: mu}); err != nil {
			t.Fatal(err)
		}
	}
	return r, log
}

func TestTopologicalOrderAndLifecycle(t *testing.T) {
	r, log := build(t,
		Manifest{ID: "events", Dependencies: []string{"positions", "trips"}},
		Manifest{ID: "positions", Dependencies: []string{"devices"}},
		Manifest{ID: "trips", Dependencies: []string{"positions"}},
		Manifest{ID: "devices", Dependencies: []string{"identity"}},
		Manifest{ID: "identity", Required: true},
	)
	order, err := r.Order()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(order, ",") != "identity,devices,positions,trips,events" {
		t.Fatalf("order: %v", order)
	}
	if err := r.StartAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := r.StopAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := "start:identity,start:devices,start:positions,start:trips,start:events,stop:events,stop:trips,stop:positions,stop:devices,stop:identity"
	if strings.Join(*log, ",") != want {
		t.Fatalf("lifecycle: %v", *log)
	}
}

func TestCycleAndMissingDependency(t *testing.T) {
	r, _ := build(t, Manifest{ID: "a", Dependencies: []string{"b"}}, Manifest{ID: "b", Dependencies: []string{"c"}}, Manifest{ID: "c", Dependencies: []string{"a"}})
	if _, err := r.Order(); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("want cycle error, got %v", err)
	}
	r2, _ := build(t, Manifest{ID: "a", Dependencies: []string{"ghost"}})
	if _, err := r2.Order(); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("want missing error, got %v", err)
	}
	r3 := NewRegistry(nil)
	_ = r3.Register(fake{m: Manifest{ID: "x"}, log: &[]string{}, mu: &sync.Mutex{}})
	if err := r3.Register(fake{m: Manifest{ID: "x"}, log: &[]string{}, mu: &sync.Mutex{}}); err == nil {
		t.Fatal("duplicate accepted")
	}
}

func TestDisableValidation(t *testing.T) {
	r, log := build(t,
		Manifest{ID: "core", Required: true},
		Manifest{ID: "events", Dependencies: []string{"core"}},
		Manifest{ID: "notifications", Dependencies: []string{"events"}},
	)
	if err := r.CanDisable("core"); err == nil {
		t.Fatal("required module disable allowed")
	}
	if err := r.CanDisable("events"); err == nil || !strings.Contains(err.Error(), "notifications") {
		t.Fatalf("dependent check failed: %v", err)
	}
	if err := r.SetDisabled(map[string]bool{"events": true}); err == nil {
		t.Fatal("disable with active dependent allowed")
	}
	if err := r.SetDisabled(map[string]bool{"events": true, "notifications": true}); err != nil {
		t.Fatal(err)
	}
	if err := r.CanEnable("notifications"); err == nil {
		t.Fatal("enable with disabled dependency allowed")
	}
	if err := r.StartAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(*log, ",") != "start:core" {
		t.Fatalf("disabled modules started: %v", *log)
	}
	st := r.States()
	if len(st) != 3 || st[0].Manifest.ID != "core" || !st[0].Running || st[1].Enabled {
		t.Fatalf("states: %+v", st)
	}
}

func TestStartFailureRollsBack(t *testing.T) {
	r := NewRegistry(nil)
	log := &[]string{}
	mu := &sync.Mutex{}
	_ = r.Register(fake{m: Manifest{ID: "a"}, log: log, mu: mu})
	_ = r.Register(fake{m: Manifest{ID: "b", Dependencies: []string{"a"}}, log: log, mu: mu, startErr: errors.New("boom")})
	err := r.StartAll(context.Background())
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("want start error, got %v", err)
	}
	if strings.Join(*log, ",") != "start:a,start:b,stop:a" {
		t.Fatalf("rollback: %v", *log)
	}
}
