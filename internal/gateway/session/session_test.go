package session

import (
	"bytes"
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/protocol"
)

func TestStateMachine(t *testing.T) {
	s := New(Options{Protocol: "x", Transport: protocol.TCP})
	if s.State() != Accepted {
		t.Fatal("initial state")
	}
	if err := s.Transition(Active); !errors.Is(err, ErrTransition) {
		t.Fatalf("accepted -> active must fail: %v", err)
	}
	for _, st := range []State{Identifying, Authenticated, Active, Authenticated, Active, Closing, Closed} {
		if err := s.Transition(st); err != nil {
			t.Fatalf("-> %s: %v", st, err)
		}
	}
	if err := s.Transition(Active); err == nil {
		t.Fatal("closed is terminal")
	}
	if Active.String() != "active" || State(99).String() == "" {
		t.Fatal("names")
	}
	if b, _ := Closing.MarshalText(); string(b) != "closing" {
		t.Fatal("marshal")
	}
}

type recWriter struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	closed bool
	fail   bool
}

func (w *recWriter) Write(_ context.Context, b []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.fail {
		return errors.New("broken pipe")
	}
	w.buf.Write(b)
	return nil
}
func (w *recWriter) Close() error { w.mu.Lock(); w.closed = true; w.mu.Unlock(); return nil }

func TestSessionWriteAndClose(t *testing.T) {
	w := &recWriter{}
	s := New(Options{Protocol: "x", Transport: protocol.TCP, Writer: w, Remote: &net.TCPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 9},
		Options: map[string]string{"model": "FMB920", "tz": "x"}})
	_ = s.WithProto(func(ps *protocol.Session) error {
		if ps.Model != "FMB920" || ps.Option("tz", "") != "x" {
			t.Fatal("options/model not propagated")
		}
		return nil
	})
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _ = s.Write(context.Background(), []byte("abcd")) }()
	}
	wg.Wait()
	if w.buf.Len() != 200 || s.Snapshot().BytesOut != 200 || s.Snapshot().FramesOut != 50 {
		t.Fatalf("writes %d", w.buf.Len())
	}
	w.fail = true
	if err := s.Write(context.Background(), []byte("x")); err == nil || s.Snapshot().Errors != 1 {
		t.Fatal("write error")
	}
	s.Close("bye")
	s.Close("again")
	if !w.closed || s.State() != Closed || s.CloseReason() != "bye" {
		t.Fatal("close")
	}
	if err := s.Write(context.Background(), []byte("x")); !errors.Is(err, ErrClosed) {
		t.Fatal("write after close")
	}
	if err := New(Options{}).Write(context.Background(), []byte("x")); !errors.Is(err, ErrNoWriter) {
		t.Fatal("no writer")
	}
	if RemoteIP(s.Remote) != "10.0.0.1" || RemoteIP(nil) != "" || RemoteIP(&net.UDPAddr{IP: net.IPv4(1, 2, 3, 4)}) != "1.2.3.4" {
		t.Fatal("remote ip")
	}
}

func TestTableBindUnbind(t *testing.T) {
	tb := NewTable()
	dev := uuid.New()
	a := New(Options{ID: tb.NextID(), Protocol: "p", Writer: &recWriter{}})
	b := New(Options{ID: tb.NextID(), Protocol: "p"})
	tb.Add(a)
	tb.Add(b)
	if !tb.Bind(a, dev) || tb.Bind(b, dev) || tb.Bind(a, dev) {
		t.Fatal("bind first flags")
	}
	if s, _ := tb.ForDevice(dev); s != b {
		t.Fatal("newest session wins")
	}
	if s, _ := tb.ForDeviceWritable(dev); s != a {
		t.Fatal("writable session")
	}
	if tb.Unbind(a, dev) || !tb.Unbind(b, dev) || tb.Unbind(b, dev) {
		t.Fatal("unbind last flags")
	}
	if _, ok := tb.ForDevice(dev); ok || tb.Devices() != 0 || tb.Count() != 2 {
		t.Fatal("state after unbind")
	}
	if len(tb.Snapshots(Filter{Protocol: "p", Limit: 1})) != 1 || len(tb.Sessions("p")) != 2 || tb.CountBy()["p"][""] != 2 {
		t.Fatal("snapshots")
	}
	tb.Remove(a)
	if tb.Count() != 1 {
		t.Fatal("remove")
	}
}

func TestLimiter(t *testing.T) {
	l := NewLimiter(3, 2)
	r1, _ := l.Acquire("a")
	r2, _ := l.Acquire("a")
	if _, err := l.Acquire("a"); !errors.Is(err, ErrTooManyPerIP) {
		t.Fatal("per ip")
	}
	r3, _ := l.Acquire("b")
	if _, err := l.Acquire("c"); !errors.Is(err, ErrTooManyConnections) {
		t.Fatal("global")
	}
	r1()
	r1() // idempotent
	if n, ips := l.Stats(); n != 2 || ips != 2 {
		t.Fatalf("stats %d %d", n, ips)
	}
	r2()
	r3()
	if n, ips := l.Stats(); n != 0 || ips != 0 {
		t.Fatal("release")
	}
	unlimited := NewLimiter(0, 0)
	for i := 0; i < 100; i++ {
		if _, err := unlimited.Acquire("x"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPoolBackpressureAndStop(t *testing.T) {
	p := NewPool(1, 1)
	p.Start()
	gate := make(chan struct{})
	var running atomic.Int32
	job := func(ctx context.Context) error {
		running.Add(1)
		<-gate
		return nil
	}
	errs := make(chan error, 3)
	for i := 0; i < 3; i++ {
		go func() { errs <- p.Do(context.Background(), job) }()
	}
	deadline := time.Now().Add(2 * time.Second)
	for p.Stats().Waits == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if p.Stats().Waits == 0 || running.Load() != 1 {
		t.Fatalf("expected backpressure with one running job: %+v running=%d", p.Stats(), running.Load())
	}
	// a waiting caller whose context ends gives up without enqueueing
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	if err := p.Do(ctx, job); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("ctx: %v", err)
	}
	cancel()
	close(gate)
	for i := 0; i < 3; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if err := p.Do(context.Background(), func(context.Context) error { panic("boom") }); err == nil {
		t.Fatal("panic not converted")
	}
	if err := p.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := p.Do(context.Background(), job); !errors.Is(err, ErrPoolClosed) {
		t.Fatal("do after stop")
	}
	if s := p.Stats(); s.Completed != 3 || s.Failed != 1 {
		t.Fatalf("stats %+v", s)
	}
	unstarted := NewPool(1, 2)
	_ = unstarted.Stop(context.Background())
}

func TestQuarantine(t *testing.T) {
	now := time.Unix(1000, 0)
	clock := func() time.Time { return now }
	q := NewQuarantine(QuarantineConfig{After: 3, Duration: time.Minute, MaxEntries: 10}, clock)
	for i := 1; i <= 2; i++ {
		if v := q.Fail("p", "ghost", "1.1.1.1"); v.Quarantined || v.Count != i || !v.Allowed {
			t.Fatalf("attempt %d: %+v", i, v)
		}
	}
	if v := q.Fail("p", "ghost", "1.1.1.1"); !v.Quarantined {
		t.Fatal("third attempt must quarantine")
	}
	if b, until := q.Blocked("p", "ghost", ""); !b || !until.Equal(now.Add(time.Minute)) {
		t.Fatal("blocked")
	}
	if b, _ := q.Blocked("other", "ghost", ""); b {
		t.Fatal("quarantine is per protocol")
	}
	now = now.Add(2 * time.Minute)
	if b, _ := q.Blocked("p", "ghost", ""); b {
		t.Fatal("quarantine must expire")
	}
	if v := q.Fail("p", "ghost", "1.1.1.1"); v.Count != 1 {
		t.Fatalf("window must reset: %+v", v)
	}
	q.Clear("ghost")
	if len(q.Entries()) != 1 { // only the ip entry remains
		t.Fatalf("clear: %+v", q.Entries())
	}
	// IP scanner quarantine: many identifiers from one address
	for i := 0; i < 12; i++ {
		q.Fail("p", uuid.NewString(), "6.6.6.6")
	}
	if !q.IPBlocked("6.6.6.6") || q.IPBlocked("7.7.7.7") {
		t.Fatal("ip quarantine")
	}
	if len(q.Entries()) > 10*2 {
		t.Fatal("entries not bounded")
	}
	q.Succeed("p", "x")
	if q.QuarantinedCount() == 0 {
		t.Fatal("count")
	}
	// rate limiting
	rq := NewQuarantine(QuarantineConfig{After: 100, Rate: 1}, clock)
	if !rq.Fail("p", "a", "9.9.9.9").Allowed || rq.Fail("p", "b", "9.9.9.9").Allowed {
		t.Fatal("rate limit")
	}
	var nilQ *Quarantine
	if b, _ := nilQ.Blocked("p", "x", "y"); b {
		t.Fatal("nil quarantine")
	}
}

type memCapture struct {
	mu sync.Mutex
	ps []Packet
}

func (m *memCapture) SaveCaptures(_ context.Context, ps []Packet) error {
	m.mu.Lock()
	m.ps = append(m.ps, ps...)
	m.mu.Unlock()
	return nil
}

func TestCaptureRingRedactionAndPersistence(t *testing.T) {
	store := &memCapture{}
	c := NewCapture(CaptureConfig{Enabled: true, MaxBytes: 12, Ring: 3, Mask: func(p string) bool { return p == "masked" },
		Skip: func(p string) bool { return p == "skip" }}, store, nil)
	c.Start()
	bcd := []byte{0x01, 0x23, 0x45, 0x67, 0x89, 0x01, 0x23, 0x45}
	login := append([]byte{0x78, 0x78}, bcd...) // BCD of 0123456789012345
	c.Record(Packet{Protocol: "masked", UniqueID: "123456789012345"}, login)
	c.Record(Packet{Protocol: "masked", UniqueID: "123456789012345"}, []byte("ID=123456789012345;"))
	c.Record(Packet{Protocol: "plain", UniqueID: "abc"}, []byte("hello"))
	c.Record(Packet{Protocol: "plain"}, []byte("world"))
	c.Record(Packet{Protocol: "skip"}, []byte("nope"))
	recent := c.Recent(RecentFilter{})
	if len(recent) != 3 || string(recent[0].Data) != "world" {
		t.Fatalf("ring %+v", recent)
	}
	ascii := recent[2]
	if !ascii.Truncated || ascii.Length != 19 || len(ascii.Data) != 12 || bytes.Contains(ascii.Data, []byte("1234")) ||
		ascii.UniqueID != "***********2345" {
		t.Fatalf("ascii redaction %+v %q", ascii, ascii.Data)
	}
	if got := c.Recent(RecentFilter{UniqueID: "123456789012345"}); len(got) != 1 {
		t.Fatalf("filter by unmasked id: %d", len(got))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c.Stop(ctx)
	store.mu.Lock()
	n := len(store.ps)
	first := store.ps[0]
	store.mu.Unlock()
	if n != 4 {
		t.Fatalf("persisted %d", n)
	}
	if bytes.Contains(first.Data, bcd[2:]) {
		t.Fatalf("bcd identifier not masked: % x", first.Data)
	}
	if saved, dropped := c.Stats(); saved != 4 || dropped != 0 {
		t.Fatal("stats")
	}
	off := NewCapture(CaptureConfig{}, nil, nil)
	off.Record(Packet{Protocol: "x"}, []byte("a"))
	if len(off.Recent(RecentFilter{})) != 0 {
		t.Fatal("disabled capture recorded")
	}
	off.SetEnabled(true)
	off.Record(Packet{Protocol: "x"}, []byte("a"))
	if !off.Enabled() || len(off.Recent(RecentFilter{})) != 1 {
		t.Fatal("runtime enable")
	}
	if MaskID("abc") != "***" {
		t.Fatal("short mask")
	}
}

func TestMetricsNilSafe(t *testing.T) {
	var m *Metrics
	m.Frame("p", "ok")
	m.Error("p", "x")
	m.Bytes("p", In, 3)
	m.Conn("p", "tcp", 1)
	m.Ingest("p", time.Millisecond, nil, 1)
	if len(m.Snapshot()) != 0 {
		t.Fatal("nil snapshot")
	}
	mm := NewMetrics(nil)
	mm.Frame("p", "ok")
	mm.Frame("p", "error")
	mm.Bytes("p", Out, 5)
	mm.Ingest("p", 0, errors.New("x"), 0)
	s := mm.Snapshot()["p"]
	if s.FramesOK != 1 || s.FramesFailed != 1 || s.BytesOut != 5 || s.IngestFailed != 1 {
		t.Fatalf("snapshot %+v", s)
	}
}
