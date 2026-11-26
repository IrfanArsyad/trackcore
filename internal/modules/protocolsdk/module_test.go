package protocolsdk

import (
	"context"
	"errors"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/registry"
)

func TestModule(t *testing.T) {
	m, err := New(Deps{})
	if err != nil {
		t.Fatal(err)
	}
	mf := m.Manifest()
	if mf.ID != "protocolsdk" || !mf.Required || len(mf.Dependencies) != 1 || mf.Dependencies[0] != "gateway" {
		t.Fatalf("manifest %+v", mf)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	c := m.Catalog()
	if len(c.List()) != 268 {
		t.Fatalf("catalogue %d", len(c.List()))
	}
	for _, id := range []string{"gt06", "teltonika", "osmand"} {
		mm, ok := c.Manifest(id)
		if !ok || mm.Status != protocol.StatusImplemented {
			t.Fatalf("%s: %+v", id, mm)
		}
		if c.PermitsRetry(id) {
			t.Fatalf("%s must not permit retries", id)
		}
	}
	if got := c.SupportedCommands("gt06"); len(got) != 3 {
		t.Fatalf("gt06 commands %v", got)
	}
	if got := c.SupportedCommands("osmand"); len(got) != 1 || got[0] != protocol.CommandCustom {
		t.Fatalf("osmand commands %v (upstream adds custom to every protocol)", got)
	}
	if len(c.SupportedCommands("gl100")) != 0 { // still a candidate (not one of PR-001..040)
		t.Fatal("candidates have no adapter to encode with")
	}
	if s, err := c.EncodeText("gt06", protocol.Command{Type: protocol.CommandCustom,
		Attributes: map[string]any{protocol.CommandKeyData: "RELAY,1#"}}); err != nil || s != "RELAY,1#" {
		t.Fatalf("custom sms %q %v", s, err)
	}
	if _, err := c.EncodeText("teltonika", protocol.Command{Type: protocol.CommandEngineStop}); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatalf("teltonika sms: %v", err)
	}
	r := registry.NewEmpty()
	m2, _ := New(Deps{Registry: r})
	if m2.Registry() != r {
		t.Fatal("injected registry not used")
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}
