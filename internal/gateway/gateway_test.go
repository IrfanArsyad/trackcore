package gateway

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/gateway/gatewaytest"
	"trackcore/internal/gateway/session"
	"trackcore/internal/protocol"
	"trackcore/internal/protocol/registry"
	"trackcore/protocols/gt06"
	"trackcore/protocols/osmand"
)

func selfSigned(t *testing.T) (certFile, keyFile string, pool *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "127.0.0.1"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kb, _ := x509.MarshalECPrivateKey(key)
	dir := t.TempDir()
	certFile, keyFile = filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem")
	_ = os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	_ = os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600)
	cert, _ := x509.ParseCertificate(der)
	pool = x509.NewCertPool()
	pool.AddCert(cert)
	return certFile, keyFile, pool
}

func dialTLS(t *testing.T, addr string, pool *x509.CertPool) net.Conn {
	t.Helper()
	c, err := tls.DialWithDialer(&net.Dialer{Timeout: ioTimeout}, "tcp", addr, &tls.Config{RootCAs: pool, ServerName: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func newReader(c net.Conn) *bufio.Reader { return bufio.NewReader(c) }

// ---------------------------------------------------------------- UDP

func udpSpec() []Spec {
	return []Spec{{Protocol: gatewaytest.LineID, Host: "127.0.0.1", Transports: []protocol.Transport{protocol.UDP}}}
}

func udpExchange(t *testing.T, c net.Conn, msg string) (string, error) {
	t.Helper()
	if _, err := c.Write([]byte(msg)); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(ioTimeout))
	buf := make([]byte, 512)
	n, err := c.Read(buf)
	return string(buf[:n]), err
}

// TC-03-002: UDP peers identify per datagram, are ACKed after commit and
// expire after udpPeerTtl (device offline).
func TestUDPPeerLifecycle(t *testing.T) {
	e := newEnv(t, func(gc *config.GatewayConfig) { gc.UDPPeerTTL = config.Duration{Duration: 300 * time.Millisecond} }, udpSpec())
	c, err := net.Dial("udp", e.addr(gatewaytest.LineID, protocol.UDP))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	got, err := udpExchange(t, c, "UDP,dev1,1.5,2.5")
	if err != nil || got != "ACK\n" {
		t.Fatalf("udp ack %q %v", got, err)
	}
	if ps := e.ing.Positions(); len(ps) != 1 || ps[0].Latitude != 1.5 {
		t.Fatalf("positions %+v", ps)
	}
	if e.statusCount("dev1", contracts.StatusOnline) != 1 {
		t.Fatal("udp device not online")
	}
	if got, _ := udpExchange(t, c, "UDP,dev1,3,4"); got != "ACK\n" {
		t.Fatal("second datagram")
	}
	if e.dev.Resolves() != 1 {
		t.Fatalf("peer session must cache identity, resolves=%d", e.dev.Resolves())
	}
	waitFor(t, "peer expiry", func() bool { return e.statusCount("dev1", contracts.StatusOffline) == 1 })
	st := e.g.Status(gatewaytest.LineID)
	if st.UDP == nil || st.UDP.Expired != 1 || st.UDP.Peers != 0 {
		t.Fatalf("udp stats %+v", st.UDP)
	}
}

// TC-03-002: the peer table is bounded (udpMaxPeers).
func TestUDPMaxPeers(t *testing.T) {
	e := newEnv(t, func(gc *config.GatewayConfig) { gc.UDPMaxPeers = 1 }, udpSpec())
	addr := e.addr(gatewaytest.LineID, protocol.UDP)
	a, _ := net.Dial("udp", addr)
	defer a.Close()
	if got, _ := udpExchange(t, a, "UDP,dev1,1,2"); got != "ACK\n" {
		t.Fatal("first peer")
	}
	b, _ := net.Dial("udp", addr)
	defer b.Close()
	_, _ = b.Write([]byte("UDP,dev2,1,2"))
	_ = b.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if _, err := b.Read(make([]byte, 16)); err == nil {
		t.Fatal("second peer served beyond udpMaxPeers")
	}
	waitFor(t, "rejection counted", func() bool { return e.g.Status(gatewaytest.LineID).UDP.Rejected >= 1 })
}

// UDP ingest failure: no ACK (device retransmits); unknown device: no ACK.
func TestUDPNoAckOnFailure(t *testing.T) {
	e := newEnv(t, nil, udpSpec())
	c, _ := net.Dial("udp", e.addr(gatewaytest.LineID, protocol.UDP))
	defer c.Close()
	e.ing.SetFail(errors.New("db down"))
	if _, err := udpExchangeShort(c, "UDP,dev1,1,2"); err == nil {
		t.Fatal("ACK despite ingest failure")
	}
	e.ing.SetFail(nil)
	if _, err := udpExchangeShort(c, "UDP,ghost,1,2"); err == nil {
		t.Fatal("ACK for unknown device")
	}
	// oversize datagrams are dropped
	if _, err := udpExchangeShort(c, strings.Repeat("U", 600)); err == nil {
		t.Fatal("oversize datagram answered")
	}
}

func udpExchangeShort(c net.Conn, msg string) (string, error) {
	_, _ = c.Write([]byte(msg))
	_ = c.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
	buf := make([]byte, 64)
	n, err := c.Read(buf)
	return string(buf[:n]), err
}

// ---------------------------------------------------------------- HTTP

func httpSpec(tls bool) []Spec {
	return []Spec{{Protocol: gatewaytest.HTTPLineID, Host: "127.0.0.1", TLS: tls}}
}

func get(t *testing.T, c *http.Client, url string) int {
	t.Helper()
	resp, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp.StatusCode
}

// TC-03-003: HTTP device ingestion with protocol responses per outcome.
func TestHTTPIngestion(t *testing.T) {
	e := newEnv(t, nil, httpSpec(false))
	base := "http://" + e.addr(gatewaytest.HTTPLineID, protocol.HTTP)
	c := &http.Client{Timeout: ioTimeout}
	if s := get(t, c, base+"/?id=dev1&lat=1&lon=2"); s != 200 {
		t.Fatalf("success status %d", s)
	}
	if b := e.ing.Batches(); len(b) != 1 || b[0].UniqueID != "dev1" {
		t.Fatalf("batches %+v", b)
	}
	if e.statusCount("dev1", contracts.StatusOnline) != 1 {
		t.Fatal("http device not online")
	}
	if s := get(t, c, base+"/?id=dev1&lat=1&lon=2"); s != 200 || e.dev.Resolves() != 1 {
		t.Fatalf("session reuse: status %d resolves %d", s, e.dev.Resolves())
	}
	if s := get(t, c, base+"/?id=ghost&lat=1&lon=2"); s != 400 {
		t.Fatalf("unknown device status %d", s)
	}
	if s := get(t, c, base+"/?lat=1&lon=2"); s != 400 {
		t.Fatalf("missing id status %d", s)
	}
	if s := get(t, c, base+"/?id=dev1&lat=x&lon=2"); s != 400 {
		t.Fatalf("invalid input status %d", s)
	}
	e.ing.SetFail(errors.New("db down"))
	if s := get(t, c, base+"/?id=dev1&lat=1&lon=2"); s != 503 {
		t.Fatalf("ingest failure status %d", s)
	}
	e.ing.SetFail(nil)
	resp, err := c.Post(base+"/", "application/x-www-form-urlencoded", strings.NewReader("id=dev1&lat=1&lon=2&pad="+strings.Repeat("x", 4096)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 413 {
		t.Fatalf("oversize body status %d", resp.StatusCode)
	}
}

func TestHTTPSessionExpiry(t *testing.T) {
	e := newEnv(t, func(gc *config.GatewayConfig) { gc.UDPPeerTTL = config.Duration{Duration: 200 * time.Millisecond} }, httpSpec(false))
	base := "http://" + e.addr(gatewaytest.HTTPLineID, protocol.HTTP)
	if s := get(t, &http.Client{Timeout: ioTimeout}, base+"/?id=dev1&lat=1&lon=2"); s != 200 {
		t.Fatal(s)
	}
	waitFor(t, "http session expiry", func() bool { return e.statusCount("dev1", contracts.StatusOffline) == 1 })
}

// TC-03-003: HTTPS device ingestion.
func TestHTTPWithTLS(t *testing.T) {
	cert, key, pool := selfSigned(t)
	e := newEnv(t, func(gc *config.GatewayConfig) { gc.TLSCertFile, gc.TLSKeyFile = cert, key }, httpSpec(true))
	c := &http.Client{Timeout: ioTimeout, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	if s := get(t, c, "https://"+e.addr(gatewaytest.HTTPLineID, protocol.HTTP)+"/?id=dev1&lat=1&lon=2"); s != 200 {
		t.Fatalf("https status %d", s)
	}
	// plain HTTP against the TLS port fails
	if resp, err := (&http.Client{Timeout: time.Second}).Get("http://" + e.addr(gatewaytest.HTTPLineID, protocol.HTTP) + "/?id=dev1"); err == nil {
		resp.Body.Close()
		if resp.StatusCode == 200 {
			t.Fatal("plain HTTP accepted on TLS listener")
		}
	}
}

// ---------------------------------------------------------------- config / restart

// TC-03-001: port conflicts are detected before binding with clear errors.
func TestValidatePortConflicts(t *testing.T) {
	reg := testRegistry(t)
	_, err := Validate([]Spec{
		{Protocol: gatewaytest.LineID, Port: 5001},
		{Protocol: gatewaytest.HTTPLineID, Port: 5001},
	}, reg, "", 8082)
	var ce *ConflictError
	if !errors.As(err, &ce) || !strings.Contains(err.Error(), "protocols.hline.port 5001 already used by protocols.line") {
		t.Fatalf("conflict: %v", err)
	}
	if _, err := Validate([]Spec{{Protocol: gatewaytest.LineID, Port: 8082}}, reg, "0.0.0.0", 8082); err == nil ||
		!strings.Contains(err.Error(), "already used by server") {
		t.Fatalf("server conflict: %v", err)
	}
	// different hosts do not conflict
	if _, err := Validate([]Spec{{Protocol: gatewaytest.LineID, Host: "127.0.0.1", Port: 5001},
		{Protocol: gatewaytest.HTTPLineID, Host: "127.0.0.2", Port: 5001}}, reg, "", 8082); err != nil {
		t.Fatalf("distinct hosts: %v", err)
	}
	bad := []Spec{
		{Protocol: "nope", Port: 1},
		{Protocol: gatewaytest.LineID, Port: 70000},
		{Protocol: gatewaytest.HTTPLineID, Port: 5002, Transports: []protocol.Transport{protocol.UDP}},
	}
	if _, err := Validate(bad, reg, "", 0); err == nil || len(err.(*ConflictError).Problems) != 3 {
		t.Fatalf("invalid specs: %v", err)
	}
	full := registry.New()
	if _, err := Validate([]Spec{{Protocol: "h02", Port: 5013}}, full, "", 0); err == nil || !strings.Contains(err.Error(), "candidate") {
		t.Fatalf("candidate protocol: %v", err)
	}
	if _, err := Validate([]Spec{{Protocol: gatewaytest.LineID, Port: 1}, {Protocol: gatewaytest.LineID, Port: 2}}, reg, "", 0); err == nil {
		t.Fatal("duplicate spec accepted")
	}
}

// TC-03-001: an OS-level bind failure is reported with protocol and
// address, and listeners started by the same call are rolled back.
func TestBindErrorReported(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port
	g, _ := New(Deps{Registry: testRegistry(t), Gateway: testConfig(), AllowEphemeralPorts: true})
	defer g.Stop(context.Background())
	err = g.Start(context.Background(), []Spec{
		{Protocol: gatewaytest.HTTPLineID, Host: "127.0.0.1", Port: 0},
		{Protocol: gatewaytest.LineID, Host: "127.0.0.1", Port: port, Transports: []protocol.Transport{protocol.TCP}},
	})
	var be interface{ Unwrap() error }
	if err == nil || !errors.As(err, &be) || !strings.Contains(err.Error(), "line tcp listener cannot bind 127.0.0.1:") {
		t.Fatalf("bind error: %v", err)
	}
	if len(g.Running()) != 0 {
		t.Fatalf("listeners not rolled back: %v", g.Running())
	}
	if st := g.Status(gatewaytest.LineID); st.Error == "" || st.Running {
		t.Fatalf("status %+v", st)
	}
}

// TC-03-011: per-protocol restart with a new port; failures restore the
// previous listener.
func TestApplyRestart(t *testing.T) {
	e := newEnv(t, nil, nil)
	old := e.addr(gatewaytest.LineID, protocol.TCP)
	c := e.dial()
	c.send("LOGIN,dev1\n")
	c.line()
	sp := Spec{Protocol: gatewaytest.LineID, Host: "127.0.0.1", Transports: []protocol.Transport{protocol.TCP}}
	if err := e.g.Apply(context.Background(), gatewaytest.LineID, &sp); err != nil {
		t.Fatal(err)
	}
	c.expectClosed() // drained
	now := e.addr(gatewaytest.LineID, protocol.TCP)
	if now == old {
		t.Fatal("listener not rebound")
	}
	if conn, err := net.DialTimeout("tcp", old, 300*time.Millisecond); err == nil {
		conn.Close()
		t.Fatal("old address still accepting")
	}
	c2 := e.dial()
	c2.send("LOGIN,dev1\n")
	if c2.line() != "OK" {
		t.Fatal("new listener")
	}
	// bind failure restores the previous configuration
	busy, _ := net.Listen("tcp", "127.0.0.1:0")
	defer busy.Close()
	bad := Spec{Protocol: gatewaytest.LineID, Host: "127.0.0.1", Port: busy.Addr().(*net.TCPAddr).Port}
	if err := e.g.Apply(context.Background(), gatewaytest.LineID, &bad); err == nil {
		t.Fatal("expected bind failure")
	}
	if _, ok := e.g.Addr(gatewaytest.LineID, protocol.TCP); !ok {
		t.Fatal("previous listener not restored")
	}
	// invalid spec is rejected without touching the running listener
	inv := Spec{Protocol: gatewaytest.LineID, Port: 99999}
	if err := e.g.Apply(context.Background(), gatewaytest.LineID, &inv); err == nil {
		t.Fatal("invalid spec accepted")
	}
	if err := e.g.Restart(context.Background(), gatewaytest.LineID); err != nil {
		t.Fatal(err)
	}
	if err := e.g.Apply(context.Background(), gatewaytest.LineID, nil); err != nil {
		t.Fatal(err)
	}
	if len(e.g.Running()) != 0 {
		t.Fatal("protocol not stopped")
	}
	if err := e.g.Restart(context.Background(), gatewaytest.LineID); err == nil {
		t.Fatal("restart of stopped protocol")
	}
}

func TestSpecsFromConfig(t *testing.T) {
	cfg := config.Default()
	cfg.Protocols = map[string]config.ProtocolConfig{
		"gt06":      {Enabled: true, Port: 5023, Options: map[string]string{"timezone": "+07:00"}, Timeout: config.Duration{Duration: time.Minute}},
		"teltonika": {Enabled: false, Port: 5027},
		"osmand":    {Enabled: true, Port: 5055, Transports: []string{"HTTP"}},
	}
	ov := map[string]Override{"teltonika": {Enabled: true, Port: 6027, Transports: []string{"udp"}}, "osmand": {Enabled: false, Port: 5055}}
	specs := SpecsFromConfig(cfg, ov, registry.New())
	if len(specs) != 2 || specs[0].Protocol != "gt06" || specs[1].Protocol != "teltonika" {
		t.Fatalf("specs %+v", specs)
	}
	if specs[0].IdleTimeout != time.Minute || specs[0].Options["timezone"] != "+07:00" {
		t.Fatalf("gt06 spec %+v", specs[0])
	}
	if specs[1].Port != 6027 || len(specs[1].Transports) != 1 || specs[1].Transports[0] != protocol.UDP {
		t.Fatalf("override spec %+v", specs[1])
	}
}

// ---------------------------------------------------------------- replay / capture / real adapters

// TC-26-004 support: isolated replay decodes without persistence.
func TestReplayIsolated(t *testing.T) {
	e := newEnv(t, nil, nil)
	res, err := Replay(context.Background(), e.reg, ReplayRequest{Protocol: gatewaytest.LineID,
		Hex: "4c4f47494e2c646576310a504f532c312c322c330a42414421"}, 256) // LOGIN,dev1\nPOS,1,2,3\nBAD!
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Frames) != 2 || res.Frames[0].Identify != "dev1" || len(res.Frames[1].Positions) != 1 ||
		res.Frames[1].Responses[0] != "41434b2c330a" || res.Remainder != "42414421" {
		t.Fatalf("replay %+v", res)
	}
	if e.ing.Calls() != 0 || e.g.Stats().Sessions != 0 {
		t.Fatal("replay touched the pipeline")
	}
	for _, bad := range []ReplayRequest{{Protocol: "nope", Hex: "00"}, {Protocol: gatewaytest.LineID, Hex: "zz"},
		{Protocol: gatewaytest.LineID}, {Protocol: gatewaytest.LineID, Hex: strings.Repeat("00", MaxReplayBytes+1)},
		{Protocol: gatewaytest.HTTPLineID, Hex: "00"}} {
		if _, err := Replay(context.Background(), e.reg, bad, 256); !errors.Is(err, ErrReplayInput) {
			t.Errorf("%+v: expected input error, got %v", bad.Protocol, err)
		}
	}
	hr, err := Replay(context.Background(), e.reg, ReplayRequest{Protocol: gatewaytest.HTTPLineID,
		HTTP: &ReplayHTTP{URL: "/?id=x&lat=1&lon=2"}}, 256)
	if err != nil || hr.HTTPStatus != 200 || len(hr.Frames[0].Positions) != 1 {
		t.Fatalf("http replay %+v %v", hr, err)
	}
	ur, err := Replay(context.Background(), e.reg, ReplayRequest{Protocol: gatewaytest.LineID, Transport: "udp",
		Hex: "5544502c612c312c32"}, 256)
	if err != nil || len(ur.Frames) != 1 || ur.Frames[0].Identify != "a" {
		t.Fatalf("udp replay %+v %v", ur, err)
	}
}

// TC-03-010: inbound/outbound packets are captured truncated and, when
// captureMask is set for the protocol, with identifiers masked.
func TestCaptureMasking(t *testing.T) {
	e := newEnv(t, func(gc *config.GatewayConfig) { gc.CaptureMaxBytes = 8 },
		[]Spec{{Protocol: gatewaytest.LineID, Host: "127.0.0.1", Options: map[string]string{"captureMask": "true"}}})
	e.dev.Add("dev123456", false)
	c := e.dial()
	c.send("LOGIN,dev123456\nPOS,1,2,1\n")
	if c.line() != "OK" || c.line() != "ACK,1" {
		t.Fatal("exchange")
	}
	var ps []session.Packet
	waitFor(t, "4 captured packets", func() bool {
		ps = e.g.P.Capture.Recent(session.RecentFilter{Protocol: gatewaytest.LineID})
		return len(ps) >= 4
	})
	for _, p := range ps {
		if len(p.Data) > 8 {
			t.Fatalf("payload not truncated: %d", len(p.Data))
		}
		if p.UniqueID != "" && strings.Contains(p.UniqueID, "dev1") {
			t.Fatalf("identifier not masked: %s", p.UniqueID)
		}
	}
	login := ps[len(ps)-1]
	if login.Direction != session.In || !login.Truncated || login.Length != len("LOGIN,dev123456\n") {
		t.Fatalf("login packet %+v", login)
	}
}

// End-to-end with the real GT06 adapter: login ACK bytes after
// identification, location ingested.
func TestRealGT06Adapter(t *testing.T) {
	reg := registry.NewEmpty()
	reg.MustRegister(gt06.New(), osmand.New())
	e := newEnv(t, nil, []Spec{{Protocol: gt06.ID, Host: "127.0.0.1"}, {Protocol: osmand.ID, Host: "127.0.0.1"}},
		func(d *Deps) { d.Registry = reg })
	e.dev.Add("123456789012345", false)
	conn, err := net.DialTimeout("tcp", e.addr(gt06.ID, protocol.TCP), ioTimeout)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	login, err := gt06.New().SimLogin(protocol.TCP, "123456789012345", 1)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn.Write(login.Data)
	_ = conn.SetReadDeadline(time.Now().Add(ioTimeout))
	buf := make([]byte, 64)
	n, err := conn.Read(buf)
	if err != nil || n < 10 || buf[0] != 0x78 || buf[3] != 0x01 {
		t.Fatalf("gt06 login ack % x %v", buf[:n], err)
	}
	pos, err := gt06.New().SimPositions(protocol.TCP, "123456789012345", 2, []protocol.Sample{{Time: time.Now().UTC().Truncate(time.Second),
		Latitude: -6.3, Longitude: 106.7, Speed: 10, Valid: true, Satellites: 8}})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn.Write(pos.Data)
	waitFor(t, "gt06 position ingested", func() bool { return len(e.ing.Positions()) == 1 })
	if p := e.ing.Positions()[0]; p.Latitude > -6.29 || p.Latitude < -6.31 {
		t.Fatalf("gt06 position %+v", p)
	}
	// OsmAnd HTTP through the same pipeline
	s := get(t, &http.Client{Timeout: ioTimeout}, "http://"+e.addr(osmand.ID, protocol.HTTP)+"/?id=dev2&lat=1&lon=2&timestamp=1700000000")
	if s != 200 {
		t.Fatalf("osmand status %d", s)
	}
	if s := get(t, &http.Client{Timeout: ioTimeout}, "http://"+e.addr(osmand.ID, protocol.HTTP)+"/?id=ghost&lat=1&lon=2"); s != 400 {
		t.Fatalf("osmand unknown device status %d", s)
	}
}

func TestStatusAndStats(t *testing.T) {
	e := newEnv(t, nil, nil)
	c := e.dial()
	c.send("LOGIN,dev1\n")
	c.line()
	st := e.g.Status(gatewaytest.LineID)
	if !st.Running || st.Sessions != 1 || len(st.Listeners) != 2 || st.StartedAt == nil {
		t.Fatalf("status %+v", st)
	}
	s := e.g.Stats()
	if s.Sessions != 1 || s.Devices != 1 || s.ByProtocol[gatewaytest.LineID]["tcp"] != 1 || s.Pool.Workers != 4 {
		t.Fatalf("stats %+v", s)
	}
	snaps := e.g.P.Table.Snapshots(session.Filter{UniqueID: "dev1"})
	if len(snaps) != 1 || snaps[0].State != session.Active {
		t.Fatalf("snapshots %+v", snaps)
	}
	if e.g.Status("nope").Running {
		t.Fatal("unknown protocol running")
	}
}

// tracking.registerUnknownRegex: only identifiers matching the whole pattern
// are auto-registered (upstream default \w{3,15}).
func TestRegisterUnknownFilter(t *testing.T) {
	// rejected identifiers count towards the per-IP quarantine (3 in tests)
	e := newEnv(t, func(gc *config.GatewayConfig) { gc.QuarantineAfter = 100 }, nil, func(d *Deps) {
		d.Tracking.RegisterUnknown = true
		d.Tracking.DefaultTenant = "11111111-1111-4111-8111-111111111111"
		d.Tracking.RegisterUnknownRegex = `\w{3,15}`
	})
	e.dev.AllowRegister = true
	for _, id := range []string{"ab", "toolong-identifier-x", "1234567890123456"} {
		c := e.dial()
		c.send("LOGIN," + id + "\n")
		c.expectClosed()
	}
	if n := len(e.dev.Registered()); n != 0 {
		t.Fatalf("%d devices registered outside the filter", n)
	}
	c := e.dial()
	c.send("LOGIN,newdev123\n")
	if c.line() != "OK" || len(e.dev.Registered()) != 1 {
		t.Fatal("matching identifier not registered")
	}
}
