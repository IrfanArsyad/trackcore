package startek

import (
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/startek"

// Upstream decoder vectors are StartekFrameDecoder output, which keeps the
// whole frame (CR LF included), so every vector is a complete stream frame.
var suite = groupctest.Suite{
	New: func() protocol.Adapter { return New() },
	Kit: groupctest.Kit{Dir: fixtures, NoFrameCheck: map[string]string{
		// "&&A147,..." is 168 bytes but declares a 147-byte body (157-byte
		// frame); upstream feeds decoder vectors without the frame decoder.
		"upstream-StartekProtocolDecoderTest-testDecode.json:72": "upstream vector length field does not match its content",
	}},
	Classes: []string{"StartekProtocolDecoderTest", "StartekFrameDecoderTest", "StartekProtocolEncoderTest"},
	Port:    5222,
}

func TestSuite(t *testing.T) { suite.Run(t) }

// FuzzStartek fuzzes Frame/Decode.
func FuzzStartek(f *testing.F) {
	protocoltest.FuzzAdapterWith(f, New(), fixtures, protocoltest.FuzzOptions{})
}

// TestDecodePosition checks the decoded values of a position report from an
// Indonesian device (upstream StartekFrameDecoderTest vector).
func TestDecodePosition(t *testing.T) {
	a := New()
	s := groupctest.NewTestSession(a.Manifest())
	frame := []byte("&&\\143,865491069573140,000,0,,240104160016,A,-6.290638,106.809578,15,0.8,0,282,57,388,510|10|04DE|000074BE,31,0000003C,00,00,04D4|01A2|0000|0000,1,,,15\r\n")
	if n, err := a.Frame(frame, s); err != nil || n != len(frame) {
		t.Fatalf("frame %d %v", n, err)
	}
	res, err := a.Decode(frame, s)
	if err != nil {
		t.Fatal(err)
	}
	if res.Identify != "865491069573140" || len(res.Positions) != 1 {
		t.Fatalf("result %+v", res)
	}
	p := res.Positions[0]
	if !p.Valid || p.Latitude != -6.290638 || p.Longitude != 106.809578 || p.Course != 282 || p.Altitude != 57 {
		t.Fatalf("position %+v", p)
	}
	if got := p.FixTime.UTC().Format("2006-01-02 15:04:05"); got != "2024-01-04 16:00:16" {
		t.Fatalf("time %s", got)
	}
	if p.Attributes[protocol.KeySatellites] != 15 || p.Attributes[protocol.KeyPower] != 12.36 || p.Attributes[protocol.KeyBattery] != 4.18 {
		t.Fatalf("attributes %v", p.Attributes)
	}
	c := p.Network.CellTowers[0]
	if c.MCC != 510 || c.MNC != 10 || c.LAC != 0x04de || c.CellID != 0x74be || c.Signal != -31 {
		t.Fatalf("cell %+v", c)
	}
}

func TestEncode(t *testing.T) {
	a := New()
	s := groupctest.NewTestSession(a.Manifest())
	s.UniqueID = "123456789012345"
	for _, tc := range []struct {
		cmd  protocol.Command
		want string
	}{
		{protocol.Command{Type: protocol.CommandEngineStop}, "$$:24,123456789012345,900,1,19F\r\n"},
		{protocol.Command{Type: protocol.CommandEngineResume}, "$$:24,123456789012345,900,1,09E\r\n"},
		{protocol.Command{Type: protocol.CommandOutputControl, Attributes: map[string]any{"index": 2, "data": "1"}}, "$$:24,123456789012345,900,2,1A0\r\n"},
		{protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{"data": "000"}}, "$$:20,123456789012345,000D8\r\n"},
	} {
		got, err := a.Encode(tc.cmd, s)
		if err != nil || string(got) != tc.want {
			t.Errorf("%s: %q %v, want %q", tc.cmd.Type, got, err, tc.want)
		}
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandRebootDevice}, s); err == nil {
		t.Error("unsupported command accepted")
	}
}
