package simulator

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"runtime"
	"testing"
	"time"

	"trackcore/internal/core/config"
	"trackcore/internal/gateway"
	"trackcore/internal/gateway/gatewaytest"
	"trackcore/internal/protocol"
	"trackcore/internal/protocol/registry"
	"trackcore/protocols/gt06"
	"trackcore/protocols/osmand"
	"trackcore/protocols/teltonika"
)

func startGateway(t *testing.T) (*gateway.Gateway, *gatewaytest.Ingestor, *gatewaytest.Devices) {
	t.Helper()
	reg := registry.NewEmpty()
	reg.MustRegister(gt06.New(), teltonika.New(), osmand.New())
	gc := config.Default().Gateway
	gc.IdleTimeout = config.Duration{Duration: 30 * time.Second}
	gc.IdentifyTimeout = config.Duration{Duration: 10 * time.Second}
	gc.WriteTimeout = config.Duration{Duration: 2 * time.Second}
	gc.DrainTimeout = config.Duration{Duration: 3 * time.Second}
	gc.QuarantineAfter = 1000
	gc.UnknownRateLimit = 0
	ing := gatewaytest.NewIngestor()
	dev := gatewaytest.NewDevices()
	g, err := gateway.New(gateway.Deps{Registry: reg, Ingestor: ing, Devices: dev, Gateway: gc, AllowEphemeralPorts: true,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	err = g.Start(context.Background(), []gateway.Spec{
		{Protocol: gt06.ID, Host: "127.0.0.1"},
		{Protocol: teltonika.ID, Host: "127.0.0.1"},
		{Protocol: osmand.ID, Host: "127.0.0.1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = g.Stop(ctx)
	})
	return g, ing, dev
}

func addr(t *testing.T, g *gateway.Gateway, id string, tr protocol.Transport) string {
	t.Helper()
	a, ok := g.Addr(id, tr)
	if !ok {
		t.Fatalf("%s/%s not listening", id, tr)
	}
	return a.String()
}

// TC-27-001..006 end to end: mixed GT06 (TCP), Teltonika (TCP + UDP) and
// OsmAnd (HTTP) devices against a real gateway with a reconnect storm,
// fragmented writes and malformed frames.
func TestEndToEndAgainstGateway(t *testing.T) {
	if testing.Short() {
		t.Skip("end-to-end simulation")
	}
	baseline := runtime.NumGoroutine()
	g, ing, dev := startGateway(t)
	cfg := Config{
		Targets: []Target{
			{Protocol: gt06.ID, Transport: protocol.TCP, Addr: addr(t, g, gt06.ID, protocol.TCP), Weight: 1},
			{Protocol: teltonika.ID, Transport: protocol.TCP, Addr: addr(t, g, teltonika.ID, protocol.TCP), Weight: 1},
			{Protocol: teltonika.ID, Transport: protocol.UDP, Addr: addr(t, g, teltonika.ID, protocol.UDP), Weight: 0.5},
			{Protocol: osmand.ID, Transport: protocol.HTTP, Addr: addr(t, g, osmand.ID, protocol.HTTP), Weight: 1},
		},
		Devices: 20, Interval: 200 * time.Millisecond, Duration: 4 * time.Second, Ramp: 100,
		Behaviour:     Behaviour{SpeedMinKph: 20, SpeedMaxKph: 70, StopProb: 0.05, StopSamples: 3, SensorProb: 1, AlarmProb: 0.05},
		OfflineBuffer: 100, Batch: 5, StormAt: 1500 * time.Millisecond, Malformed: 0.05, Fragment: true, FragmentMax: 7,
		IDPrefix: "35", IDStart: 100, Heartbeat: 3, AckTimeout: 3 * time.Second, DialTimeout: 2 * time.Second, Seed: 9,
		Report: time.Second,
	}
	var out bytes.Buffer
	cfg.Out = &out
	r, err := NewRunner(cfg, DefaultBuilders())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range r.UniqueIDs() {
		dev.Add(id, false)
	}
	rep, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("report: %+v", rep)
	perProto := map[string]int{}
	for _, b := range ing.Batches() {
		perProto[b.Protocol] += len(b.Result.Positions)
	}
	for _, id := range []string{gt06.ID, teltonika.ID, osmand.ID} {
		if perProto[id] == 0 {
			t.Errorf("no %s positions ingested (%v)", id, perProto)
		}
		if rep.Protocols[id].Acked == 0 {
			t.Errorf("no %s ACKs (%+v)", id, rep.Protocols[id])
		}
	}
	if rep.Samples == 0 || rep.Acks == 0 || rep.AckLatency.Count == 0 || rep.AckLatency.P99Ms <= 0 ||
		rep.AckLatency.P50Ms > rep.AckLatency.P99Ms {
		t.Fatalf("latency/acks not measured: %+v", rep)
	}
	if rep.Reconnects == 0 || rep.PeakConnections == 0 || rep.Malformed == 0 || rep.Fragmented == 0 {
		t.Fatalf("storm/malformed/fragment not exercised: %+v", rep)
	}
	if out.Len() == 0 {
		t.Fatal("no progress report")
	}
	// the gateway survived malformed traffic and still serves
	c, err := net.DialTimeout("tcp", addr(t, g, gt06.ID, protocol.TCP), time.Second)
	if err != nil {
		t.Fatalf("gateway not serving after run: %v", err)
	}
	login, _ := gt06.New().SimLogin(protocol.TCP, r.UniqueIDs()[0], 1)
	_, _ = c.Write(login.Data)
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if n, err := c.Read(make([]byte, 32)); err != nil || n == 0 {
		t.Fatalf("no login ACK after run: %v", err)
	}
	c.Close()
	resp, err := http.Get("http://" + addr(t, g, osmand.ID, protocol.HTTP) + "/?id=" + r.UniqueIDs()[1] + "&lat=1&lon=2&timestamp=1700000000")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	// all simulator goroutines are gone (the gateway's are bounded by its sessions)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = g.Stop(ctx)
	http.DefaultClient.CloseIdleConnections()
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > baseline+2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > baseline+2 {
		buf := make([]byte, 1<<16)
		t.Fatalf("goroutine leak: %d > baseline %d\n%s", n, baseline, buf[:runtime.Stack(buf, true)])
	}
}

// Offline buffering: while the gateway is unreachable samples are buffered
// (bounded) and flushed in batches once it is back.
func TestOfflineBufferFlushOnReconnect(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().String()
	ln.Close() // nothing listens: connection refused
	cfg := Config{Targets: []Target{{Protocol: teltonika.ID, Transport: protocol.TCP, Addr: port, Weight: 1}},
		Devices: 1, Interval: 50 * time.Millisecond, Duration: 600 * time.Millisecond, OfflineBuffer: 5, Batch: 3,
		IDPrefix: "35", Behaviour: DefaultBehaviour(), DialTimeout: 200 * time.Millisecond, Seed: 1}
	r, err := NewRunner(cfg, DefaultBuilders())
	if err != nil {
		t.Fatal(err)
	}
	rep, _ := r.Run(context.Background())
	if rep.ConnectErrors == 0 || rep.Buffered == 0 || rep.Buffered > 5 || rep.BufferDropped == 0 {
		t.Fatalf("offline buffer: %+v", rep)
	}
	// now with a gateway: buffered samples are flushed after login
	g, ing, dev := startGateway(t)
	d := r.devices[0]
	dev.Add(d.uid, false)
	d.target.Addr = addr(t, g, teltonika.ID, protocol.TCP)
	buffered := len(d.buf)
	r2 := r
	r2.cfg.Duration = 400 * time.Millisecond
	r2.cfg.Interval = time.Second // no new samples before the flush
	if _, err := r2.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := len(ing.Positions()); got < buffered {
		t.Fatalf("flushed %d of %d buffered samples", got, buffered)
	}
	if len(d.buf) != 0 {
		t.Fatal("buffer not drained")
	}
}

// Main parses flags and runs to completion (no gateway: connect errors only).
func TestMainRunsAndReports(t *testing.T) {
	var out bytes.Buffer
	err := Main(context.Background(), []string{"-devices", "2", "-interval", "50ms", "-duration", "300ms",
		"-protocols", "gt06:1", "-dial-timeout", "100ms", "-report", "0", "-json"}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out.Bytes(), []byte(`"connectErrors"`)) {
		t.Fatalf("report %q", out.String())
	}
	if err := Main(context.Background(), []string{"-devices", "-1"}, &out); err == nil {
		t.Fatal("invalid flags accepted")
	}
}
