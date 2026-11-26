package all

import (
	"testing"

	"trackcore/internal/protocol"
)

func TestNewRegistry(t *testing.T) {
	r, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(r.List()); n != 268 {
		t.Fatalf("catalogue size %d", n)
	}
	impl := map[string]protocol.Manifest{}
	for _, m := range r.Implemented() {
		impl[m.ID] = m
	}
	for _, id := range []string{"gt06", "teltonika", "osmand"} {
		m, ok := impl[id]
		if !ok {
			t.Fatalf("%s not implemented", id)
		}
		if m.Upstream == "" || m.UpstreamPort == 0 || m.DefaultPort != m.UpstreamPort {
			t.Fatalf("%s provenance/port %+v", id, m)
		}
	}
	if _, ok := r.Adapter("gt06"); !ok {
		t.Fatal("gt06 stream adapter")
	}
	if _, ok := r.Adapter("teltonika"); !ok {
		t.Fatal("teltonika stream adapter")
	}
	if _, ok := r.HTTPAdapter("osmand"); !ok {
		t.Fatal("osmand http adapter")
	}
	if len(r.SupportedCommands("gt06")) == 0 || len(r.SupportedCommands("teltonika")) == 0 {
		t.Fatal("command capabilities")
	}
	// a second registration of the same set must fail (duplicate adapters)
	if err := Register(r); err == nil {
		t.Fatal("duplicate registration accepted")
	}
}
