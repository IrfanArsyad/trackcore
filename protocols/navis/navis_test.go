package navis

import (
	"path/filepath"
	"testing"

	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
	"trackcore/protocols/internal/groupb/groupbtest"
)

const fixtures = "../../tests/fixtures/protocols/navis"

// skip lists reviewed upstream vectors that are not run.
var skip = map[string]string{
	"upstream-NavisFrameDecoderTest-testDecodeFlex30Data.json:58": "test is @Disabled upstream (fails upstream: a fresh frame decoder has no FLEX record size); the same frame is frame-checked after negotiation in upstream-NavisProtocolDecoderTest-testDecodeFlex30 and derived-flex30-stream",
}

// presets translates upstream frame decoder setup the extractor cannot
// express: NavisFrameDecoderTest.testDecodeFlex10 calls
// frameDecoder.setFlexDataSize(73) before its vectors.
var presets = map[string]map[string]any{
	"upstream-NavisFrameDecoderTest-testDecodeFlex10.json": {frameFlexKey: 73},
}

func fixtureDir(t testing.TB) string {
	return groupbtest.Rewrite(t, fixtures, func(f *protocoltest.File, st *protocoltest.Step) {
		if v, ok := presets[filepath.Base(f.Path())]; ok {
			f.Session.Values = v
		}
	})
}

// TestFixtures runs every upstream-extracted, derived and synthetic fixture.
func TestFixtures(t *testing.T) {
	protocoltest.RunFixturesWith(t, New(), fixtureDir(t), protocoltest.RunOptions{Skip: skip})
}

// TestUpstreamInSync fails when committed upstream fixtures drift from the
// pinned upstream test classes (requires TRACKCORE_UPSTREAM_DIR).
func TestUpstreamInSync(t *testing.T) {
	for _, class := range []string{"NavisProtocolDecoderTest", "NavisFrameDecoderTest", "NavisProtocolEncoderTest"} {
		t.Run(class, func(t *testing.T) {
			upstream.CheckInSync(t, upstream.Options{TestClass: class, Protocol: ID}, fixtures)
		})
	}
}

// TestFramingInvariants checks coalesced, byte-by-byte and random chunked
// reassembly of every frame-checked upstream decoder vector. Each fixture
// file is reassembled on a fresh session, so only files whose frames do not
// depend on FLEX negotiation state (NTCB-only scenarios) are meaningful;
// FLEX scenarios are covered by the stream-mode fixtures.
func TestFramingInvariants(t *testing.T) {
	dir := groupbtest.Rewrite(t, fixtures, func(f *protocoltest.File, st *protocoltest.Step) {
		if f.Provenance.Method != "testDecodeNtcb" {
			off := false
			st.FrameCheck = &off
		}
	})
	protocoltest.FramingInvariants(t, New(), dir)
}

// FuzzNavis fuzzes Frame/Decode with the fixture corpus as seeds.
func FuzzNavis(f *testing.F) {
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
	if !ok || got.Status != "implemented" || got.DefaultPort != 5019 {
		t.Fatalf("manifest %+v", got)
	}
	if cmds := r.SupportedCommands(ID); len(cmds) != 1 || cmds[0] != "custom" {
		t.Fatalf("commands %v", cmds)
	}
}

func TestFlexFieldTable(t *testing.T) {
	sum := 0
	for _, v := range flexFieldsSizes {
		sum += v
	}
	if len(flexFieldsSizes) != 255 || sum != 733 {
		t.Fatalf("FLEX_FIELDS_SIZES: %d entries, %d bytes", len(flexFieldsSizes), sum)
	}
	if 2+733*127+2 > MaxFrame || 16+0xFFFF > MaxFrame {
		t.Fatal("MaxFrame below largest well-formed frame")
	}
}
