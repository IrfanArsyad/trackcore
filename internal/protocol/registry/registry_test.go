package registry

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"trackcore/internal/protocol"
)

func TestCandidatesCoverUpstream(t *testing.T) {
	c := Candidates()
	if len(c) != 268 || candidateCount != 268 {
		t.Fatalf("expected 268 upstream protocols, got %d", len(c))
	}
	seen := map[string]bool{}
	ports := map[int]string{}
	for _, m := range c {
		if m.Status != protocol.StatusCandidate || m.Upstream == "" || !strings.HasSuffix(m.Upstream, "@v6.17.0") {
			t.Fatalf("bad candidate %+v", m)
		}
		if seen[m.ID] {
			t.Fatalf("duplicate %s", m.ID)
		}
		seen[m.ID] = true
		if m.ID != strings.ToLower(m.Name) {
			t.Fatalf("id must be nameFromClass (lower-cased class base): %s vs %s", m.ID, m.Name)
		}
		if m.DefaultPort != 0 {
			if other, dup := ports[m.DefaultPort]; dup {
				t.Fatalf("port %d shared by %s and %s", m.DefaultPort, other, m.ID)
			}
			ports[m.DefaultPort] = m.ID
		}
	}
	// spot-check pinned upstream values
	r := New()
	for id, port := range map[string]int{"gt06": 5023, "teltonika": 5027, "osmand": 5055, "gps103": 5001, "h02": 5013} {
		m, ok := r.Manifest(id)
		if !ok || m.DefaultPort != port {
			t.Fatalf("%s: %+v", id, m)
		}
	}
	m, _ := r.Manifest("teltonika")
	if !m.HasTransport(protocol.TCP) || !m.HasTransport(protocol.UDP) {
		t.Fatalf("teltonika transports %v", m.Transports)
	}
	if m, _ := r.Manifest("osmand"); !m.HasTransport(protocol.HTTP) {
		t.Fatalf("osmand transports %v", m.Transports)
	}
	if m, _ := r.Manifest("gt06"); strings.Join(m.UpstreamCommands, ",") != "custom,engineResume,engineStop" {
		t.Fatalf("gt06 upstream commands %v", m.UpstreamCommands)
	}
	// candidates cannot encode anything
	if cmds := r.SupportedCommands("gt06"); len(cmds) != 0 {
		t.Fatalf("candidate commands %v", cmds)
	}
}

type stream struct {
	m   protocol.Manifest
	out []byte
	err error
}

func (s stream) Manifest() protocol.Manifest                  { return s.m }
func (s stream) Frame([]byte, *protocol.Session) (int, error) { return 0, protocol.ErrNeedMore }
func (s stream) Decode([]byte, *protocol.Session) (*protocol.Result, error) {
	return &protocol.Result{}, nil
}
func (s stream) Encode(protocol.Command, *protocol.Session) ([]byte, error) { return s.out, s.err }

type httpA struct{ m protocol.Manifest }

func (h httpA) Manifest() protocol.Manifest { return h.m }
func (h httpA) DecodeHTTP(*http.Request, *protocol.Session) (*protocol.Result, error) {
	return &protocol.Result{}, nil
}
func (h httpA) RespondHTTP(http.ResponseWriter, *protocol.Result, error) {}

func good(id string) protocol.Manifest {
	return protocol.Manifest{ID: id, Name: id, Transports: []protocol.Transport{protocol.TCP}, MaxFrame: 1024,
		Status: protocol.StatusImplemented, Auth: "imei-login", Commands: []string{"custom", "engineStop"}}
}

func TestRegisterReplacesCandidateAndInheritsProvenance(t *testing.T) {
	r := New()
	if err := r.Register(stream{m: good("gt06"), out: []byte{1}}); err != nil {
		t.Fatal(err)
	}
	m, _ := r.Manifest("gt06")
	if m.Status != protocol.StatusImplemented || m.Upstream == "" || m.UpstreamPort != 5023 || len(m.UpstreamCommands) != 3 {
		t.Fatalf("manifest %+v", m)
	}
	if _, ok := r.Adapter("gt06"); !ok {
		t.Fatal("adapter missing")
	}
	if _, ok := r.HTTPAdapter("gt06"); ok {
		t.Fatal("unexpected http adapter")
	}
	if err := r.Register(stream{m: good("gt06")}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate: %v", err)
	}
	if got := r.SupportedCommands("gt06"); strings.Join(got, ",") != "custom,engineStop" {
		t.Fatalf("commands %v", got)
	}
	got := r.SupportedCommands("gt06")
	got[0] = "mutated"
	if r.SupportedCommands("gt06")[0] != "custom" {
		t.Fatal("SupportedCommands must return a copy")
	}
	if len(r.SupportedCommands("nope")) != 0 {
		t.Fatal("unknown protocol")
	}
	if impl := r.Implemented(); len(impl) != 1 || impl[0].ID != "gt06" {
		t.Fatalf("implemented %v", impl)
	}
	if caps := r.Capabilities(); len(caps["gt06"]) != 2 {
		t.Fatalf("caps %v", caps)
	}
	if l := r.List(); len(l) != 268 || l[0].ID > l[1].ID {
		t.Fatal("list must be sorted and complete")
	}
}

func TestValidate(t *testing.T) {
	bad := []struct {
		name string
		a    any
	}{
		{"not adapter", 42},
		{"bad id", stream{m: func() protocol.Manifest { m := good("Bad ID"); return m }()}},
		{"candidate status", stream{m: func() protocol.Manifest { m := good("x1"); m.Status = protocol.StatusCandidate; return m }()}},
		{"no transports", stream{m: func() protocol.Manifest { m := good("x2"); m.Transports = nil; return m }()}},
		{"http on stream", stream{m: func() protocol.Manifest {
			m := good("x3")
			m.Transports = []protocol.Transport{protocol.HTTP}
			return m
		}()}},
		{"no maxframe", stream{m: func() protocol.Manifest { m := good("x4"); m.MaxFrame = 0; return m }()}},
		{"bad port", stream{m: func() protocol.Manifest { m := good("x5"); m.DefaultPort = 70000; return m }()}},
		{"no auth", stream{m: func() protocol.Manifest { m := good("x6"); m.Auth = ""; return m }()}},
		{"dup command", stream{m: func() protocol.Manifest { m := good("x7"); m.Commands = []string{"a", "a"}; return m }()}},
		{"partial without notes", stream{m: func() protocol.Manifest { m := good("x8"); m.Status = protocol.StatusPartial; return m }()}},
		{"dup transport", stream{m: func() protocol.Manifest {
			m := good("x9")
			m.Transports = []protocol.Transport{protocol.TCP, protocol.TCP}
			return m
		}()}},
		{"http without http transport", httpA{m: good("x10")}},
		{"unknown transport", stream{m: func() protocol.Manifest { m := good("x11"); m.Transports = []protocol.Transport{"sctp"}; return m }()}},
	}
	r := NewEmpty()
	for _, c := range bad {
		if err := r.Register(c.a); err == nil {
			t.Errorf("%s: expected error", c.name)
		}
	}
	hm := protocol.Manifest{ID: "h1", Transports: []protocol.Transport{protocol.HTTP}, Status: protocol.StatusImplemented, Auth: "id"}
	if err := r.Register(httpA{m: hm}); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.HTTPAdapter("h1"); !ok {
		t.Fatal("http adapter")
	}
}

func TestEncodeBounded(t *testing.T) {
	r := NewEmpty()
	m := good("enc")
	m.MaxFrame = 4
	r.MustRegister(stream{m: m, out: []byte{1, 2, 3}})
	if out, err := r.Encode("enc", protocol.Command{Type: "custom"}, nil); err != nil || len(out) != 3 {
		t.Fatalf("encode %v %v", out, err)
	}
	if _, err := r.Encode("enc", protocol.Command{Type: "rebootDevice"}, nil); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatalf("capability check: %v", err)
	}
	if _, err := r.Encode("missing", protocol.Command{Type: "custom"}, nil); !errors.Is(err, ErrUnknownProtocol) {
		t.Fatal("unknown")
	}
	r2 := New()
	if _, err := r2.Encode("gt06", protocol.Command{Type: "custom"}, nil); !errors.Is(err, ErrNotImplemented) {
		t.Fatal("candidate encode")
	}
	big := good("big")
	big.MaxFrame = 2
	r.MustRegister(stream{m: big, out: []byte{1, 2, 3}})
	if _, err := r.Encode("big", protocol.Command{Type: "custom"}, nil); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("bound: %v", err)
	}
	empty := good("empty")
	r.MustRegister(stream{m: empty})
	if _, err := r.Encode("empty", protocol.Command{Type: "custom"}, nil); err == nil {
		t.Fatal("empty encoding must fail")
	}
	failing := good("failing")
	r.MustRegister(stream{m: failing, err: protocol.ErrUnsupportedCommand})
	if _, err := r.Encode("failing", protocol.Command{Type: "custom"}, nil); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatal("adapter error")
	}
}

func TestMustRegisterPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	NewEmpty().MustRegister(42)
}

func TestConcurrentAccess(t *testing.T) {
	r := New()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_ = r.Register(stream{m: good("c" + string(rune('a'+i)))})
			for j := 0; j < 100; j++ {
				r.List()
				r.SupportedCommands("ca")
				r.Manifest("gt06")
			}
		}(i)
	}
	wg.Wait()
	if len(r.Implemented()) != 8 {
		t.Fatal("concurrent registration")
	}
}

func TestManifestIsolation(t *testing.T) {
	r := New()
	m, _ := r.Manifest("teltonika")
	m.Transports[0] = "x"
	m2, _ := r.Manifest("teltonika")
	if m2.Transports[0] == "x" {
		t.Fatal("manifest must be copied")
	}
}
