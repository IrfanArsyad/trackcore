package gateway

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/gateway/gatewaytest"
	"trackcore/internal/protocol"
)

// TC-03-001/-004: listener accepts, session identifies, ACK after commit,
// status online then offline on close.
func TestTCPLoginPositionAckAfterCommit(t *testing.T) {
	e := newEnv(t, nil, nil)
	c := e.dial()
	c.send("LOGIN,dev1\n")
	if got := c.line(); got != "OK" {
		t.Fatalf("login ack %q", got)
	}
	c.send("POS,-6.3,106.7,1\n")
	if got := c.line(); got != "ACK,1" {
		t.Fatalf("pos ack %q", got)
	}
	b := e.ing.Batches()
	if len(b) != 1 || b[0].UniqueID != "dev1" || b[0].Protocol != gatewaytest.LineID || b[0].Result.Positions[0].Latitude != -6.3 {
		t.Fatalf("batches %+v", b)
	}
	if e.statusCount("dev1", contracts.StatusOnline) != 1 {
		t.Fatal("online status not set")
	}
	info, ok := e.g.Session(e.dev.Ref("dev1").DeviceID)
	if !ok || info.UniqueID != "dev1" || info.Protocol != gatewaytest.LineID || info.Transport != "tcp" {
		t.Fatalf("session info %+v %v", info, ok)
	}
	c.send("BYE\n")
	if got := c.line(); got != "BYE" {
		t.Fatalf("bye %q", got)
	}
	c.expectClosed()
	waitFor(t, "offline", func() bool { return e.statusCount("dev1", contracts.StatusOffline) == 1 })
	if _, ok := e.g.Session(e.dev.Ref("dev1").DeviceID); ok {
		t.Fatal("session still routed after close")
	}
}

// TC-03-005: fragmented frames (byte by byte) are reassembled in order.
func TestTCPFragmentationByteByByte(t *testing.T) {
	e := newEnv(t, nil, nil)
	c := e.dial()
	msg := "LOGIN,dev1\nPOS,1,2,1\nPOS,1,2,2\n"
	for i := 0; i < len(msg); i++ {
		c.send(msg[i : i+1])
		time.Sleep(time.Millisecond)
	}
	for _, want := range []string{"OK", "ACK,1", "ACK,2"} {
		if got := c.line(); got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	}
}

// TC-03-005: many coalesced frames in one write are all processed in order.
func TestTCPCoalescedFrames(t *testing.T) {
	e := newEnv(t, nil, nil)
	c := e.dial()
	var sb strings.Builder
	sb.WriteString("LOGIN,dev1\n")
	for i := 1; i <= 50; i++ {
		fmt.Fprintf(&sb, "POS,1,2,%d\n", i)
	}
	c.send(sb.String())
	if c.line() != "OK" {
		t.Fatal("login")
	}
	for i := 1; i <= 50; i++ {
		if got := c.line(); got != fmt.Sprintf("ACK,%d", i) {
			t.Fatalf("ack %d: %q", i, got)
		}
	}
	ps := e.ing.Positions()
	if len(ps) != 50 {
		t.Fatalf("positions %d", len(ps))
	}
	for i, p := range ps {
		if p.Attributes[protocol.KeyIndex] != i+1 {
			t.Fatalf("order broken at %d: %v", i, p.Attributes[protocol.KeyIndex])
		}
	}
}

// TC-03-006: an oversize frame is rejected before buffering more than the
// bound (MaxFrame 256) and the connection closed.
func TestTCPOversizeFrameRejected(t *testing.T) {
	e := newEnv(t, nil, nil)
	c := e.dial()
	c.send("LOGIN,dev1\n")
	c.line()
	c.send(strings.Repeat("A", 1000))
	c.expectClosed()
	snap := e.g.Stats().Counters[gatewaytest.LineID]
	if snap.FramesFailed == 0 {
		t.Fatal("oversize frame not counted")
	}
}

// TC-03-006: maxFrameBytes in config bounds frames below the adapter limit.
func TestTCPGatewayMaxFrameBound(t *testing.T) {
	e := newEnv(t, func(gc *config.GatewayConfig) { gc.MaxFrameBytes = 16; gc.ReadBufferBytes = 16 }, nil)
	c := e.dial()
	c.send("LOGIN,dev1\n")
	c.line()
	c.send("POS,1.0000000,2.00000,1\n") // 24 bytes > 16
	c.expectClosed()
}

// TC-03-004: idle connections are closed after the idle timeout.
func TestTCPIdleTimeout(t *testing.T) {
	e := newEnv(t, func(gc *config.GatewayConfig) { gc.IdleTimeout = config.Duration{Duration: 300 * time.Millisecond} }, nil)
	c := e.dial()
	c.send("LOGIN,dev1\n")
	c.line()
	start := time.Now()
	c.expectClosed()
	if time.Since(start) < 200*time.Millisecond {
		t.Fatal("closed before idle timeout")
	}
	waitFor(t, "offline", func() bool { return e.statusCount("dev1", contracts.StatusOffline) == 1 })
	if e.g.Stats().Counters[gatewaytest.LineID].IdleTimeouts != 1 {
		t.Fatal("idle timeout not counted")
	}
}

// Per-protocol idle override (protocols.<id>.timeout) takes precedence.
func TestTCPIdleTimeoutPerProtocol(t *testing.T) {
	e := newEnv(t, nil, []Spec{{Protocol: gatewaytest.LineID, Host: "127.0.0.1", IdleTimeout: 250 * time.Millisecond}})
	c := e.dial()
	c.send("LOGIN,dev1\n")
	c.line()
	c.expectClosed()
}

// TC-03-004: a connection that never identifies is closed after
// identifyTimeout even if it keeps sending non-identifying frames.
func TestTCPIdentifyTimeout(t *testing.T) {
	e := newEnv(t, func(gc *config.GatewayConfig) { gc.IdentifyTimeout = config.Duration{Duration: 300 * time.Millisecond} }, nil)
	c := e.dial()
	c.send("POS,1,2,1\n") // not identified: dropped, no ACK
	c.expectClosed()
	if e.ing.Calls() != 0 {
		t.Fatal("unidentified data ingested")
	}
	if e.g.Stats().Counters[gatewaytest.LineID].IdentTimeouts != 1 {
		t.Fatal("identify timeout not counted")
	}
}

// Messages before login are dropped without ACK; the connection survives.
func TestTCPDataBeforeLoginDropped(t *testing.T) {
	e := newEnv(t, nil, nil)
	c := e.dial()
	c.send("POS,1,2,1\n")
	c.expectSilence(200 * time.Millisecond)
	c.send("LOGIN,dev1\nPOS,1,2,2\n")
	if c.line() != "OK" || c.line() != "ACK,2" {
		t.Fatal("session should continue after login")
	}
	if n := len(e.ing.Positions()); n != 1 {
		t.Fatalf("positions %d", n)
	}
}

// Repeated undecodable frames close the connection.
func TestTCPDecodeErrorsClose(t *testing.T) {
	e := newEnv(t, nil, nil)
	c := e.dial()
	c.send(strings.Repeat("GARBAGE\n", 20))
	c.expectClosed()
}

// TC-03-007: global and per-IP connection limits.
func TestConnectionLimits(t *testing.T) {
	e := newEnv(t, func(gc *config.GatewayConfig) { gc.MaxConnections = 2; gc.MaxConnectionsPerIP = 0 }, nil)
	c1, c2 := e.dial(), e.dial()
	c1.send("LOGIN,dev1\n")
	c1.line()
	c2.send("LOGIN,dev2\n")
	c2.line()
	c3 := e.dial()
	c3.expectClosed()
	if e.g.Stats().Counters[gatewaytest.LineID].Rejected == 0 {
		t.Fatal("rejection not counted")
	}
	c1.c.Close()
	waitFor(t, "slot released", func() bool { return e.g.Stats().Sessions == 1 })
	c4 := e.dial()
	c4.send("LOGIN,dev3\n")
	if c4.line() != "OK" {
		t.Fatal("slot not reusable")
	}

	e2 := newEnv(t, func(gc *config.GatewayConfig) { gc.MaxConnectionsPerIP = 1 }, nil)
	a := e2.dial()
	a.send("PING\n")
	b := e2.dial()
	b.expectClosed()
}

// TC-03-007: a saturated ingest pool stops reading instead of dropping:
// every position is eventually committed and ACKed in order.
func TestBackpressure(t *testing.T) {
	e := newEnv(t, func(gc *config.GatewayConfig) { gc.IngestWorkers = 1; gc.IngestQueue = 1 }, nil)
	e.ing.Gate = make(chan struct{})
	const devices, per = 3, 5
	clients := make([]*client, devices)
	for i := range clients {
		clients[i] = e.dial()
		clients[i].send(fmt.Sprintf("LOGIN,dev%d\n", i+1))
		if clients[i].line() != "OK" {
			t.Fatal("login")
		}
	}
	for _, c := range clients {
		var sb strings.Builder
		for j := 1; j <= per; j++ {
			fmt.Fprintf(&sb, "POS,1,2,%d\n", j)
		}
		c.send(sb.String())
	}
	waitFor(t, "backpressure", func() bool { return e.g.Stats().Pool.Waits > 0 })
	if e.ing.Calls() > 2 {
		t.Fatalf("pool bound violated: %d concurrent calls", e.ing.Calls())
	}
	go func() {
		for i := 0; i < devices*per; i++ {
			e.ing.Gate <- struct{}{}
		}
	}()
	for _, c := range clients {
		for j := 1; j <= per; j++ {
			if got := c.line(); got != fmt.Sprintf("ACK,%d", j) {
				t.Fatalf("ack %q", got)
			}
		}
	}
	if n := len(e.ing.Positions()); n != devices*per {
		t.Fatalf("positions %d (dropped data)", n)
	}
}

// ACK-after-commit: an ingest failure withholds the ACK so the device
// retransmits; the retransmission is ACKed once the pipeline recovers.
func TestIngestFailureWithholdsAck(t *testing.T) {
	e := newEnv(t, nil, nil)
	c := e.dial()
	c.send("LOGIN,dev1\n")
	c.line()
	e.ing.SetFail(errors.New("db down"))
	c.send("POS,1,2,1\n")
	c.expectSilence(300 * time.Millisecond)
	if e.g.Stats().Counters[gatewaytest.LineID].AcksWithheld == 0 {
		t.Fatal("withheld ACK not counted")
	}
	e.ing.SetFail(nil)
	c.send("POS,1,2,1\n")
	if got := c.line(); got != "ACK,1" {
		t.Fatalf("retransmission ack %q", got)
	}
}

// AckImmediate responses are written before persistence (even on failure).
func TestAckImmediate(t *testing.T) {
	e := newEnv(t, nil, nil)
	c := e.dial()
	c.send("LOGIN,dev1\n")
	c.line()
	e.ing.SetFail(errors.New("db down"))
	c.send("IMM,7\n")
	if got := c.line(); got != "IMM,7" {
		t.Fatalf("immediate ack %q", got)
	}
}

// An ingest result reporting the device unknown/disabled closes the session.
func TestIngestRejectsDevice(t *testing.T) {
	e := newEnv(t, nil, nil)
	c := e.dial()
	c.send("LOGIN,dev1\n")
	c.line()
	e.ing.SetFail(contracts.ErrDeviceDisabled)
	c.send("POS,1,2,1\n")
	c.expectClosed()
}

// TC-03-008: unknown identifiers are recorded, rate limited and quarantined
// after quarantineAfter attempts; quarantined attempts skip the lookup.
func TestUnknownDeviceQuarantine(t *testing.T) {
	e := newEnv(t, nil, nil)
	for i := 0; i < 3; i++ {
		c := e.dial()
		c.send("LOGIN,ghost\n")
		c.expectClosed()
	}
	resolves := e.dev.Resolves()
	c := e.dial()
	c.send("LOGIN,ghost\n")
	c.expectClosed()
	if e.dev.Resolves() != resolves {
		t.Fatal("quarantined identifier still resolved against the directory")
	}
	if n := len(e.unknowns.list()); n != 3 {
		t.Fatalf("unknown attempts persisted %d", n)
	}
	last := e.unknowns.list()[2]
	if last.QuarantinedUntil == nil || last.UniqueID != "ghost" || last.Protocol != gatewaytest.LineID || last.Remote == "" {
		t.Fatalf("attempt %+v", last)
	}
	if e.g.Stats().Quarantined == 0 {
		t.Fatal("quarantine not reported")
	}
	// clearing (admin delete/register) lifts the quarantine
	e.g.P.Quarantine.Clear("ghost")
	e.dev.Add("ghost", false)
	c = e.dial()
	c.send("LOGIN,ghost\n")
	if c.line() != "OK" {
		t.Fatal("cleared identifier not accepted")
	}
}

// Unknown-attempt rate limiting per IP rejects floods without persistence.
func TestUnknownRateLimit(t *testing.T) {
	e := newEnv(t, func(gc *config.GatewayConfig) { gc.UnknownRateLimit = 0.001; gc.QuarantineAfter = 100 }, nil)
	for i := 0; i < 3; i++ {
		c := e.dial()
		c.send(fmt.Sprintf("LOGIN,ghost%d\n", i))
		c.expectClosed()
	}
	if n := len(e.unknowns.list()); n != 1 {
		t.Fatalf("rate limit not applied: %d persisted", n)
	}
}

// tracking.registerUnknown auto-creates the device in the default tenant.
func TestRegisterUnknown(t *testing.T) {
	var tenant string
	e := newEnv(t, nil, nil, func(d *Deps) {
		d.Tracking = config.TrackingConfig{RegisterUnknown: true}
		dev := d.Devices.(*gatewaytest.Devices)
		dev.AllowRegister = true
		tenant = dev.Tenant.String()
		d.Tracking.DefaultTenant = tenant
	})
	c := e.dial()
	c.send("LOGIN,newbie\nPOS,1,2,1\n")
	if c.line() != "OK" || c.line() != "ACK,1" {
		t.Fatal("registered device not served")
	}
	if r := e.dev.Registered(); len(r) != 1 || r[0] != "newbie" {
		t.Fatalf("registered %v", r)
	}
}

func TestRegisterUnknownRequiresTenant(t *testing.T) {
	_, err := New(Deps{Registry: testRegistry(t), Tracking: config.TrackingConfig{RegisterUnknown: true}})
	if err == nil {
		t.Fatal("expected error without defaultTenant")
	}
	if _, err := New(Deps{Registry: testRegistry(t), Tracking: config.TrackingConfig{DefaultTenant: "nope"}}); err == nil {
		t.Fatal("expected error for invalid tenant")
	}
}

// Disabled devices are rejected at identification.
func TestDisabledDeviceRejected(t *testing.T) {
	e := newEnv(t, nil, nil)
	e.dev.Add("off", true)
	c := e.dial()
	c.send("LOGIN,off\n")
	c.expectClosed()
	if e.statusCount("off", contracts.StatusOnline) != 0 {
		t.Fatal("disabled device marked online")
	}
}

// Transient directory failures withhold the ACK but keep the connection.
func TestResolveFailureTransient(t *testing.T) {
	e := newEnv(t, nil, nil)
	e.dev.SetResolveErr(errors.New("db timeout"))
	c := e.dial()
	c.send("LOGIN,dev1\n")
	c.expectSilence(200 * time.Millisecond)
	e.dev.SetResolveErr(nil)
	c.send("LOGIN,dev1\n")
	if c.line() != "OK" {
		t.Fatal("login after recovery")
	}
}

// TC-03-006 / SessionRouter: commands are encoded with the session adapter
// and writes are serialized with protocol responses (no interleaving).
func TestSendCommandSerializedWrites(t *testing.T) {
	e := newEnv(t, nil, nil)
	c := e.dial()
	c.send("LOGIN,dev1\n")
	c.line()
	var connected sync.WaitGroup
	connected.Add(1)
	id := e.dev.Ref("dev1").DeviceID
	const cmds, positions = 40, 40
	var wg sync.WaitGroup
	for i := 0; i < cmds; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cmd := protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{protocol.CommandKeyData: strings.Repeat("z", 100) + fmt.Sprint(i)}}
			if err := e.g.SendCommand(context.Background(), id, cmd); err != nil {
				t.Errorf("send: %v", err)
			}
		}(i)
	}
	go func() {
		var sb strings.Builder
		for j := 1; j <= positions; j++ {
			fmt.Fprintf(&sb, "POS,1,2,%d\n", j)
		}
		c.send(sb.String())
	}()
	gotCmd, gotAck := 0, 0
	for gotCmd+gotAck < cmds+positions {
		l := c.line()
		switch {
		case strings.HasPrefix(l, "CMD,"+strings.Repeat("z", 100)):
			gotCmd++
		case strings.HasPrefix(l, "ACK,"):
			gotAck++
		default:
			t.Fatalf("interleaved or corrupt line %q", l)
		}
	}
	wg.Wait()
	if gotCmd != cmds || gotAck != positions {
		t.Fatalf("cmd %d ack %d", gotCmd, gotAck)
	}
	connected.Done()
}

func TestSendCommandErrors(t *testing.T) {
	e := newEnv(t, nil, nil)
	id := e.dev.Ref("dev1").DeviceID
	if err := e.g.SendCommand(context.Background(), id, protocol.Command{Type: protocol.CommandCustom}); !errors.Is(err, contracts.ErrDeviceOffline) {
		t.Fatalf("offline: %v", err)
	}
	c := e.dial()
	c.send("LOGIN,dev1\n")
	c.line()
	if err := e.g.SendCommand(context.Background(), id, protocol.Command{Type: protocol.CommandRebootDevice}); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatalf("unsupported: %v", err)
	}
	if err := e.g.SendCommand(context.Background(), id, protocol.Command{Type: protocol.CommandEngineStop}); err != nil {
		t.Fatal(err)
	}
	if c.line() != "STOP" {
		t.Fatal("stop command not delivered")
	}
}

// OnConnect callbacks fire after authentication (offline queue flush).
func TestOnConnectCallback(t *testing.T) {
	e := newEnv(t, nil, nil)
	got := make(chan contracts.DeviceRef, 1)
	e.g.OnConnect(func(ctx context.Context, ref contracts.DeviceRef) {
		_ = e.g.SendCommand(ctx, ref.DeviceID, protocol.Command{Type: protocol.CommandEngineStop})
		got <- ref
	})
	c := e.dial()
	c.send("LOGIN,dev2\n")
	if c.line() != "OK" {
		t.Fatal("login")
	}
	select {
	case ref := <-got:
		if ref.UniqueID != "dev2" {
			t.Fatalf("ref %+v", ref)
		}
	case <-time.After(ioTimeout):
		t.Fatal("callback not invoked")
	}
	if c.line() != "STOP" {
		t.Fatal("queued command not flushed")
	}
}

// Status: offline only when the device's last live session closes.
func TestStatusOfflineOnlyAfterLastSession(t *testing.T) {
	e := newEnv(t, nil, nil)
	a, b := e.dial(), e.dial()
	a.send("LOGIN,dev1\n")
	a.line()
	b.send("LOGIN,dev1\n")
	b.line()
	a.c.Close()
	waitFor(t, "first close", func() bool { return e.g.Stats().Sessions == 1 })
	time.Sleep(50 * time.Millisecond)
	if e.statusCount("dev1", contracts.StatusOffline) != 0 {
		t.Fatal("offline while another session is live")
	}
	if _, ok := e.g.Session(e.dev.Ref("dev1").DeviceID); !ok {
		t.Fatal("remaining session not routable")
	}
	b.c.Close()
	waitFor(t, "offline", func() bool { return e.statusCount("dev1", contracts.StatusOffline) == 1 })
}

// Re-identification with a different identifier moves the session.
func TestReidentify(t *testing.T) {
	e := newEnv(t, nil, nil)
	c := e.dial()
	c.send("LOGIN,dev1\n")
	c.line()
	c.send("LOGIN,dev2\n")
	c.line()
	waitFor(t, "dev1 offline", func() bool { return e.statusCount("dev1", contracts.StatusOffline) == 1 })
	if _, ok := e.g.Session(e.dev.Ref("dev2").DeviceID); !ok {
		t.Fatal("dev2 not routed")
	}
}

// TC-03-011: graceful drain finishes in-flight ingest and writes its ACK
// before the connection closes.
func TestGracefulDrain(t *testing.T) {
	e := newEnv(t, nil, nil)
	c := e.dial()
	c.send("LOGIN,dev1\n")
	c.line()
	e.ing.Delay = 300 * time.Millisecond
	c.send("POS,1,2,9\n")
	<-e.ing.Started // login has no data; this is the POS ingest
	done := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		done <- e.g.Stop(ctx)
	}()
	if got := c.line(); got != "ACK,9" {
		t.Fatalf("in-flight ACK lost during drain: %q", got)
	}
	c.expectClosed()
	if err := <-done; err != nil {
		t.Fatalf("stop: %v", err)
	}
	if len(e.ing.Positions()) != 1 {
		t.Fatal("in-flight position lost")
	}
	if _, err := net.DialTimeout("tcp", c.c.RemoteAddr().String(), 300*time.Millisecond); err == nil {
		t.Fatal("listener still accepting after drain")
	}
}

// Drain timeout: blocked ingest is aborted and connections are closed.
func TestDrainTimeoutForcesClose(t *testing.T) {
	e := newEnv(t, nil, nil)
	c := e.dial()
	c.send("LOGIN,dev1\n")
	c.line()
	e.ing.Gate = make(chan struct{}) // never released
	c.send("POS,1,2,1\n")
	<-e.ing.Started
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_ = e.g.Stop(ctx)
	if time.Since(start) > 3*time.Second {
		t.Fatal("drain not bounded")
	}
	c.expectClosed()
}

// Device TLS on a stream listener.
func TestTCPWithTLS(t *testing.T) {
	cert, key, pool := selfSigned(t)
	e := newEnv(t, func(gc *config.GatewayConfig) { gc.TLSCertFile, gc.TLSKeyFile = cert, key },
		[]Spec{{Protocol: gatewaytest.LineID, Host: "127.0.0.1", TLS: true, Transports: []protocol.Transport{protocol.TCP}}})
	conn := dialTLS(t, e.addr(gatewaytest.LineID, protocol.TCP), pool)
	cl := &client{t: t, c: conn, rd: newReader(conn)}
	cl.send("LOGIN,dev1\n")
	if cl.line() != "OK" {
		t.Fatal("tls login")
	}
	// TLS without certificate configuration fails clearly
	g2, _ := New(Deps{Registry: testRegistry(t), Gateway: testConfig(), AllowEphemeralPorts: true})
	err := g2.Start(context.Background(), []Spec{{Protocol: gatewaytest.LineID, Host: "127.0.0.1", TLS: true}})
	if err == nil || !strings.Contains(err.Error(), "tlsCertFile") {
		t.Fatalf("expected tls config error, got %v", err)
	}
	_ = g2.Stop(context.Background())
}

// A connection stuck on an incomplete frame is closed although data keeps
// arriving (which resets the idle timeout), so the device can reconnect.
func TestTCPFrameTimeout(t *testing.T) {
	e := newEnv(t, func(gc *config.GatewayConfig) { gc.FrameTimeout = config.Duration{Duration: 300 * time.Millisecond} }, nil)
	c := e.dial()
	c.send("LOGIN,dev1\n")
	c.line()
	for i := 0; i < 5; i++ { // 150 bytes without a delimiter (MaxFrame 256)
		c.send(strings.Repeat("A", 30))
		time.Sleep(100 * time.Millisecond)
	}
	c.expectClosed()
	if n := e.g.Stats().Counters[gatewaytest.LineID].FrameTimeouts; n != 1 {
		t.Fatalf("frame timeouts %d", n)
	}
	waitFor(t, "offline", func() bool { return e.statusCount("dev1", contracts.StatusOffline) == 1 })
	c = e.dial()
	c.send("LOGIN,dev1\nPOS,1,2,7\n")
	if c.line() != "OK" || c.line() != "ACK,7" {
		t.Fatal("device must recover after reconnecting")
	}
}

// Malformed identifiers close the connection and never reach the device
// lookup, the unknown-device store or the quarantine.
func TestTCPInvalidIdentifier(t *testing.T) {
	e := newEnv(t, nil, nil)
	for _, id := range []string{"dev\x001", "dev\xff1", "dev\x1b1"} {
		for i := 0; i < 4; i++ { // QuarantineAfter is 3
			c := e.dial()
			c.send("LOGIN," + id + "\n")
			c.expectClosed()
		}
	}
	if n := len(e.unknowns.list()); n != 0 {
		t.Fatalf("%d malformed identifiers recorded", n)
	}
	c := e.dial()
	c.send("LOGIN,dev1\n")
	if c.line() != "OK" {
		t.Fatal("valid device blocked after malformed identifiers")
	}
}
