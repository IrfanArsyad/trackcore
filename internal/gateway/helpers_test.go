package gateway

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"trackcore/internal/core/config"
	"trackcore/internal/core/metrics"
	"trackcore/internal/gateway/gatewaytest"
	"trackcore/internal/gateway/session"
	"trackcore/internal/protocol"
	"trackcore/internal/protocol/registry"
)

const ioTimeout = 3 * time.Second

func testRegistry(t testing.TB) *registry.Registry {
	t.Helper()
	r := registry.NewEmpty()
	r.MustRegister(gatewaytest.Line{}, gatewaytest.HTTPLine{})
	return r
}

func testConfig() config.GatewayConfig {
	gc := config.Default().Gateway
	gc.IdleTimeout = config.Duration{Duration: 5 * time.Second}
	gc.IdentifyTimeout = config.Duration{Duration: 5 * time.Second}
	gc.WriteTimeout = config.Duration{Duration: 2 * time.Second}
	gc.DrainTimeout = config.Duration{Duration: 3 * time.Second}
	gc.UDPPeerTTL = config.Duration{Duration: 5 * time.Second}
	gc.IngestWorkers = 4
	gc.IngestQueue = 16
	gc.QuarantineAfter = 3
	gc.QuarantineDuration = config.Duration{Duration: time.Minute}
	gc.UnknownRateLimit = 0
	gc.CapturePackets = true
	return gc
}

type memUnknowns struct {
	mu sync.Mutex
	a  []session.UnknownAttempt
}

func (m *memUnknowns) RecordUnknown(_ context.Context, a session.UnknownAttempt) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.a = append(m.a, a)
	return nil
}

func (m *memUnknowns) list() []session.UnknownAttempt {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]session.UnknownAttempt(nil), m.a...)
}

type env struct {
	t        *testing.T
	g        *Gateway
	reg      *registry.Registry
	ing      *gatewaytest.Ingestor
	dev      *gatewaytest.Devices
	unknowns *memUnknowns
}

type option func(*Deps)

func newEnv(t *testing.T, mod func(*config.GatewayConfig), specs []Spec, opts ...option) *env {
	t.Helper()
	gc := testConfig()
	if mod != nil {
		mod(&gc)
	}
	e := &env{t: t, reg: testRegistry(t), ing: gatewaytest.NewIngestor(), dev: gatewaytest.NewDevices("dev1", "dev2", "dev3"),
		unknowns: &memUnknowns{}}
	d := Deps{Registry: e.reg, Ingestor: e.ing, Devices: e.dev, Unknowns: e.unknowns, Metrics: metrics.New(),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Gateway: gc, AllowEphemeralPorts: true}
	for _, o := range opts {
		o(&d)
	}
	g, err := New(d)
	if err != nil {
		t.Fatal(err)
	}
	e.g = g
	if specs == nil {
		specs = []Spec{{Protocol: gatewaytest.LineID, Host: "127.0.0.1", Port: 0}}
	}
	if err := g.Start(context.Background(), specs); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = g.Stop(ctx)
	})
	return e
}

func (e *env) addr(proto string, tr protocol.Transport) string {
	e.t.Helper()
	a, ok := e.g.Addr(proto, tr)
	if !ok {
		e.t.Fatalf("%s/%s not listening", proto, tr)
	}
	return a.String()
}

type client struct {
	t  *testing.T
	c  net.Conn
	rd *bufio.Reader
}

func (e *env) dial() *client {
	e.t.Helper()
	c, err := net.DialTimeout("tcp", e.addr(gatewaytest.LineID, protocol.TCP), ioTimeout)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { c.Close() })
	return &client{t: e.t, c: c, rd: bufio.NewReader(c)}
}

func (c *client) send(s string) {
	c.t.Helper()
	_ = c.c.SetWriteDeadline(time.Now().Add(ioTimeout))
	if _, err := c.c.Write([]byte(s)); err != nil {
		c.t.Fatalf("write: %v", err)
	}
}

func (c *client) line() string {
	c.t.Helper()
	l, err := c.readLine(ioTimeout)
	if err != nil {
		c.t.Fatalf("read line: %v", err)
	}
	return l
}

func (c *client) readLine(d time.Duration) (string, error) {
	_ = c.c.SetReadDeadline(time.Now().Add(d))
	l, err := c.rd.ReadString('\n')
	return strings.TrimRight(l, "\n"), err
}

// expectClosed asserts the server closes the connection.
func (c *client) expectClosed() {
	c.t.Helper()
	_ = c.c.SetReadDeadline(time.Now().Add(ioTimeout))
	buf := make([]byte, 64)
	for {
		_, err := c.rd.Read(buf)
		if err == nil {
			continue
		}
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			c.t.Fatal("connection not closed by server")
		}
		return
	}
}

// expectSilence asserts nothing arrives within d.
func (c *client) expectSilence(d time.Duration) {
	c.t.Helper()
	l, err := c.readLine(d)
	if err == nil {
		c.t.Fatalf("unexpected response %q", l)
	}
	if ne, ok := err.(net.Error); !ok || !ne.Timeout() {
		c.t.Fatalf("expected timeout, got %v", err)
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(ioTimeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func (e *env) statusCount(uid, status string) int {
	ref := e.dev.Ref(uid)
	n := 0
	for _, s := range e.dev.Statuses() {
		if s.DeviceID == ref.DeviceID && s.Status == status {
			n++
		}
	}
	return n
}
