package aplicom

import (
	"testing"

	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
)

const fixtures = "../../tests/fixtures/protocols/aplicom"

// noFrameCheck lists upstream decoder vectors that are not exactly one
// frame; decoding is still verified, only Frame(input)==len(input) is off.
var noFrameCheck = map[string]string{
	"upstream-AplicomProtocolDecoderTest-testDecode.json:13": "\"CIF\" CAN info message: header length field (0x0100+) exceeds the 140-byte vector",
	"upstream-AplicomProtocolDecoderTest-testDecode.json:28": "truncated vector: header declares 247 bytes, 235 present",
	"upstream-AplicomProtocolDecoderTest-testDecode.json:84": "vector is three concatenated D frames passed to the decoder at once",
}

// TestFixtures runs every upstream-extracted and hand-written fixture.
func TestFixtures(t *testing.T) {
	protocoltest.RunFixturesWith(t, New(), fixtures, protocoltest.RunOptions{NoFrameCheck: noFrameCheck})
}

// TestUpstreamInSync fails when committed upstream fixtures drift from the
// pinned upstream test classes (requires TRACKCORE_UPSTREAM_DIR).
func TestUpstreamInSync(t *testing.T) {
	for _, class := range []string{"AplicomProtocolDecoderTest", "AplicomFrameDecoderTest"} {
		t.Run(class, func(t *testing.T) {
			upstream.CheckInSync(t, upstream.Options{TestClass: class, Protocol: ID}, fixtures)
		})
	}
}

// TestFramingInvariants checks coalesced, byte-by-byte and random chunked
// reassembly of every frame-checked upstream vector.
func TestFramingInvariants(t *testing.T) {
	protocoltest.FramingInvariants(t, New(), reviewedCopy(t))
}

func reviewedCopy(t *testing.T) string {
	t.Helper()
	files, err := protocoltest.Load(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, f := range files {
		for i := range f.Steps {
			if _, ok := noFrameCheck[baseName(f.Path())+":"+itoa(f.Steps[i].Line)]; ok {
				off := false
				f.Steps[i].FrameCheck = &off
			}
		}
		writeFixture(t, dir, f)
	}
	return dir
}

// FuzzAplicom fuzzes Frame/Decode with the fixture corpus as seeds.
func FuzzAplicom(f *testing.F) {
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
	if !ok || got.Status != "implemented" || got.DefaultPort != 5049 {
		t.Fatalf("manifest %+v", got)
	}
	if cmds := r.SupportedCommands(ID); len(cmds) != 1 || cmds[0] != "custom" {
		t.Fatalf("commands %v", cmds)
	}
}

func TestImeiFromUnitID(t *testing.T) {
	// TC65i, TC65 v2.8 and v2.0 expansions plus the raw fallback.
	for _, unit := range []int64{0x0146b7, 0x014145, 0x01, 0} {
		imei := imeiFromUnitID(unit)
		if unit != 0 && imei != unit && !validateImei(imei) {
			t.Fatalf("unit %x -> %d not luhn-valid", unit, imei)
		}
	}
	if imeiFromUnitID(0) != 0 {
		t.Fatal("zero unit id")
	}
}
