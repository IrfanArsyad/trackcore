package osmand

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/registry"
)

// Upstream BaseProtocol.getSupportedDataCommands adds "custom" for every
// protocol, so /api/commands/types for an osmand device reports [custom].
func TestCommandCapabilities(t *testing.T) {
	m := New().Manifest()
	if len(m.Commands) != 1 || m.Commands[0] != protocol.CommandCustom || m.RetrySafe {
		t.Fatalf("commands %v retry %v", m.Commands, m.RetrySafe)
	}
	r := registry.NewEmpty()
	if err := r.Register(New()); err != nil {
		t.Fatal(err)
	}
	if got := r.SupportedCommands(ID); len(got) != 1 || got[0] != protocol.CommandCustom {
		t.Fatalf("supported %v", got)
	}
	out, err := r.Encode(ID, protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{protocol.CommandKeyData: "interval=30"}}, nil)
	if err != nil || string(out) != "interval=30" {
		t.Fatalf("registry encode %q %v", out, err)
	}
	if _, err := r.Encode(ID, protocol.Command{Type: protocol.CommandEngineStop}, nil); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatalf("unsupported: %v", err)
	}
}

// Upstream OsmAndProtocolDecoder: response = command.getString(KEY_DATA).
func TestEncodeHTTPCommand(t *testing.T) {
	a := New()
	out, err := a.EncodeHTTPCommand(protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{protocol.CommandKeyData: "{\"a\":1}"}}, nil)
	if err != nil || string(out) != "{\"a\":1}" {
		t.Fatalf("encode %q %v", out, err)
	}
	for _, c := range []protocol.Command{
		{Type: protocol.CommandCustom},
		{Type: protocol.CommandPositionPeriodic, Attributes: map[string]any{protocol.CommandKeyData: "x"}},
	} {
		if _, err := a.EncodeHTTPCommand(c, nil); !errors.Is(err, protocol.ErrUnsupportedCommand) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	big := protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{protocol.CommandKeyData: strings.Repeat("x", MaxCommandBytes+1)}}
	if _, err := a.EncodeHTTPCommand(big, nil); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("bound: %v", err)
	}
}

func TestRespondWithQueuedCommand(t *testing.T) {
	a := New()
	rec := httptest.NewRecorder()
	a.RespondHTTP(rec, &protocol.Result{Reply: []byte("interval=30")}, nil)
	if rec.Code != 200 || rec.Body.String() != "interval=30" || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") {
		t.Fatalf("reply response %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	rec = httptest.NewRecorder()
	a.RespondHTTP(rec, &protocol.Result{Reply: []byte("x")}, protocol.ErrNotIdentified)
	if rec.Code != 400 || rec.Body.Len() != 0 {
		t.Fatalf("reply must not be sent on error: %d %q", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	a.RespondHTTP(rec, &protocol.Result{}, nil)
	if rec.Code != 200 || rec.Body.Len() != 0 {
		t.Fatal("empty success response")
	}
}
