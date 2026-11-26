package registry

import (
	"errors"
	"strings"
	"testing"

	"trackcore/internal/protocol"
)

type textStream struct {
	stream
	out string
	err error
}

func (t textStream) EncodeText(cmd protocol.Command, _ *protocol.Session) (string, error) {
	if t.out == "panic" {
		panic("boom")
	}
	return t.out, t.err
}

func TestEncodeText(t *testing.T) {
	r := New()
	m := good("txt")
	m.TextCommands = []string{protocol.CommandEngineStop, protocol.CommandRebootDevice}
	r.MustRegister(textStream{stream: stream{m: m}, out: "STOP123456"})

	custom := protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{protocol.CommandKeyData: "SOS,1#"}}
	// custom is raw data for any protocol, candidates included (upstream sendTextCommand)
	for _, id := range []string{"txt", "gt06", "orbcomm"} {
		if out, err := r.EncodeText(id, custom); err != nil || out != "SOS,1#" {
			t.Fatalf("%s custom: %q %v", id, out, err)
		}
	}
	if _, err := r.EncodeText("txt", protocol.Command{Type: protocol.CommandCustom}); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatalf("custom without data: %v", err)
	}
	long := protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{protocol.CommandKeyData: strings.Repeat("x", MaxTextCommand+1)}}
	if _, err := r.EncodeText("txt", long); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("bound: %v", err)
	}
	if out, err := r.EncodeText("txt", protocol.Command{Type: protocol.CommandEngineStop}); err != nil || out != "STOP123456" {
		t.Fatalf("text command: %q %v", out, err)
	}
	if _, err := r.EncodeText("txt", protocol.Command{Type: protocol.CommandEngineResume}); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatalf("undeclared text command: %v", err)
	}
	if _, err := r.EncodeText("gt06", protocol.Command{Type: protocol.CommandEngineStop}); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatalf("candidate non-custom: %v", err)
	}
	if _, err := r.EncodeText("nope", custom); !errors.Is(err, ErrUnknownProtocol) {
		t.Fatalf("unknown: %v", err)
	}

	r2 := NewEmpty()
	m2 := good("txt2")
	m2.TextCommands = []string{protocol.CommandEngineStop}
	r2.MustRegister(textStream{stream: stream{m: m2}, out: "panic"})
	if _, err := r2.EncodeText("txt2", protocol.Command{Type: protocol.CommandEngineStop}); !errors.Is(err, protocol.ErrInvalidFrame) {
		t.Fatalf("panic not contained: %v", err)
	}
	m3 := good("txt3")
	m3.TextCommands = []string{protocol.CommandEngineStop}
	r2.MustRegister(textStream{stream: stream{m: m3}})
	if _, err := r2.EncodeText("txt3", protocol.Command{Type: protocol.CommandEngineStop}); err == nil {
		t.Fatal("empty encoding accepted")
	}
	// declaring text commands without a TextEncoder is rejected
	m4 := good("txt4")
	m4.TextCommands = []string{protocol.CommandEngineStop}
	if err := r2.Register(stream{m: m4}); !errors.Is(err, ErrInvalidManifest) {
		t.Fatalf("missing TextEncoder: %v", err)
	}
}

func TestPermitsRetry(t *testing.T) {
	r := New()
	safe := good("safe")
	safe.RetrySafe = true
	r.MustRegister(stream{m: safe}, stream{m: good("unsafe")})
	if !r.PermitsRetry("safe") || r.PermitsRetry("unsafe") {
		t.Fatal("retry flags")
	}
	if r.PermitsRetry("gt06") || r.PermitsRetry("nope") {
		t.Fatal("candidates/unknown must default to false")
	}
	var _ Catalog = r
}

type httpNoEnc struct{ httpA }

func TestHTTPAdapterCommandsRequireEncoder(t *testing.T) {
	m := protocol.Manifest{ID: "hc", Transports: []protocol.Transport{protocol.HTTP}, Status: protocol.StatusImplemented,
		Auth: "id", Commands: []string{protocol.CommandCustom}}
	if err := NewEmpty().Register(httpNoEnc{httpA{m: m}}); !errors.Is(err, ErrInvalidManifest) {
		t.Fatalf("expected invalid manifest, got %v", err)
	}
	r := NewEmpty()
	m.Commands = nil
	r.MustRegister(httpA{m: m})
	if _, err := r.Encode("hc", protocol.Command{Type: protocol.CommandCustom}, nil); err == nil {
		t.Fatal("encode without capability")
	}
}
