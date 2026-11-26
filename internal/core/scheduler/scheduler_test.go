package scheduler_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"trackcore/internal/core/scheduler"
	"trackcore/internal/testutil/pgtest"
)

func TestPersistedScheduleAndAdvisoryLock(t *testing.T) {
	db := pgtest.New(t)
	s1 := scheduler.New(db.DB, nil)
	s2 := scheduler.New(db.DB, nil)
	var runs atomic.Int32
	block := make(chan struct{})
	job := scheduler.Job{Name: "j", Every: time.Hour, Run: func(ctx context.Context) error {
		runs.Add(1)
		<-block
		return nil
	}}
	if err := s1.Register(job); err != nil {
		t.Fatal(err)
	}
	if err := s1.Register(job); err == nil {
		t.Fatal("duplicate job accepted")
	}
	_ = s2.Register(job)
	if err := s1.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer s1.Stop(context.Background())
	done := make(chan bool)
	go func() { ok, _ := s1.RunNow(context.Background(), "j"); done <- ok }()
	time.Sleep(100 * time.Millisecond)
	ok, err := s2.RunNow(context.Background(), "j") // other instance: lock held
	if err != nil || ok {
		t.Fatalf("second instance ran concurrently: ok=%v err=%v", ok, err)
	}
	close(block)
	if !<-done {
		t.Fatal("first run did not acquire lock")
	}
	jobs, err := s1.List(context.Background())
	if err != nil || len(jobs) != 1 || jobs[0].RunCount != 1 || jobs[0].LastStatus == nil || *jobs[0].LastStatus != "success" {
		t.Fatalf("persisted state: %+v %v", jobs, err)
	}
	if !jobs[0].NextRunAt.After(time.Now().Add(50 * time.Minute)) {
		t.Fatalf("next run not advanced: %v", jobs[0].NextRunAt)
	}
}

func TestFailureAndPanicRecorded(t *testing.T) {
	db := pgtest.New(t)
	s := scheduler.New(db.DB, nil)
	_ = s.Register(scheduler.Job{Name: "fail", Every: time.Minute, Run: func(context.Context) error { return errors.New("nope") }})
	_ = s.Register(scheduler.Job{Name: "panic", Every: time.Minute, Run: func(context.Context) error { panic("x") }})
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer s.Stop(context.Background())
	if _, err := s.RunNow(context.Background(), "fail"); err == nil {
		t.Fatal("failure not returned")
	}
	if _, err := s.RunNow(context.Background(), "panic"); err == nil {
		t.Fatal("panic not converted to error")
	}
	jobs, _ := s.List(context.Background())
	for _, j := range jobs {
		if j.LastStatus == nil || *j.LastStatus != "failure" || j.LastError == nil {
			t.Fatalf("job %s state %+v", j.Name, j)
		}
	}
	if err := s.SetEnabled(context.Background(), "fail", false); err != nil {
		t.Fatal(err)
	}
	if err := s.SetEnabled(context.Background(), "ghost", false); err == nil {
		t.Fatal("unknown job toggled")
	}
	if _, err := s.RunNow(context.Background(), "ghost"); err == nil {
		t.Fatal("unknown job ran")
	}
}

func TestDueJobsDispatchedByLoop(t *testing.T) {
	db := pgtest.New(t)
	s := scheduler.New(db.DB, nil)
	var runs atomic.Int32
	_ = s.Register(scheduler.Job{Name: "due", Every: time.Hour, RunAtStart: true, Run: func(context.Context) error { runs.Add(1); return nil }})
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for runs.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	_ = s.Stop(context.Background())
	if runs.Load() != 1 {
		t.Fatalf("runs=%d", runs.Load())
	}
}
