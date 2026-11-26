package wialon

import (
	"encoding/hex"
	"testing"

	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
	"trackcore/protocols/internal/groupb/groupbtest"
)

const fixtures = "../../tests/fixtures/protocols/wialon"

// utf8Text converts upstream text vectors that are not ISO-8859-1 (the
// Cyrillic "Батарея" #B# vectors; upstream passes Java Strings to the
// decoder) into UTF-8 bytes and enables option utf8 for that scenario, so
// the vector runs unchanged through the byte-oriented adapter.
func utf8Text(f *protocoltest.File, st *protocoltest.Step) {
	latin1 := true
	for _, r := range st.Text {
		if r > 0xff {
			latin1 = false
			break
		}
	}
	if latin1 {
		return
	}
	st.Input = hex.EncodeToString([]byte(st.Text))
	st.Text = ""
	if f.Session.Options == nil {
		f.Session.Options = map[string]string{}
	}
	f.Session.Options["utf8"] = "true"
}

// TestFixtures runs every upstream, derived and synthetic fixture. Upstream
// decoder vectors lack the line delimiter LineBasedFrameDecoder strips, so
// their frame check is disabled here and covered by TestFramedFixtures.
func TestFixtures(t *testing.T) {
	protocoltest.RunFixtures(t, New(), groupbtest.Rewrite(t, fixtures, groupbtest.Chain(utf8Text, groupbtest.NoFrameCheck)))
}

// TestFramedFixtures re-runs the upstream vectors as the gateway delivers
// them (CRLF appended, Frame must consume exactly the line) and checks
// coalesced/byte-by-byte/random-chunk reassembly.
func TestFramedFixtures(t *testing.T) {
	dir := groupbtest.Rewrite(t, fixtures, groupbtest.Chain(utf8Text, groupbtest.AppendDelimiter("\r\n", nil)))
	protocoltest.RunFixtures(t, New(), dir)
	protocoltest.FramingInvariants(t, New(), dir)
}

func TestUpstreamInSync(t *testing.T) {
	upstream.CheckInSync(t, upstream.Options{TestClass: "WialonProtocolDecoderTest", Protocol: ID}, fixtures)
}

func FuzzWialon(f *testing.F) {
	protocoltest.FuzzAdapter(f, New(), fixtures)
}

func TestManifestRegisters(t *testing.T) {
	m := New().Manifest()
	if err := registry.Validate(m, true, false); err != nil {
		t.Fatal(err)
	}
	r := registry.New()
	if err := r.Register(New()); err != nil {
		t.Fatal(err)
	}
	got, ok := r.Manifest(ID)
	if !ok || got.Status != "implemented" || got.DefaultPort != 5039 || !got.HasTransport("udp") {
		t.Fatalf("manifest %+v", got)
	}
	if cmds := r.SupportedCommands(ID); len(cmds) != 5 {
		t.Fatalf("commands %v", cmds)
	}
}
