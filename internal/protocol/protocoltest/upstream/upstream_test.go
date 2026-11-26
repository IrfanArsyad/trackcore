package upstream

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

// A miniature upstream tree exercising the DSL subset used by pinned tests.
const fakePosition = `package org.traccar.model;
public class Position {
    public static final String KEY_POWER = "power";
    public static final String KEY_ALARM = "alarm";
    public static final String ALARM_SOS = "sos";
    public static final String PREFIX_TEMP = "temp";
}`

const fakeCommand = `package org.traccar.model;
public class Command {
    public static final String TYPE_CUSTOM = "custom";
    public static final String TYPE_ENGINE_STOP = "engineStop";
    public static final String KEY_DATA = "data";
}`

const fakeTest = `package org.traccar.protocol;

import org.junit.jupiter.api.Test;

public class FooProtocolDecoderTest extends ProtocolTest {

    @Test
    public void testDecode() throws Exception {

        var decoder = inject(new FooProtocolDecoder(null));

        verifyDecode(decoder, binary(
                "0102", "03"));  // login, no position

        /* block comment with verifyDecode( inside */
        verifyDecode(decoder, binary("aabb"),
                position(Checks.ATTRIBUTES).attribute(Position.PREFIX_TEMP + 1, 25.5).attribute(Position.KEY_POWER, 12L),
                position().location("2020-01-02T03:04:05.000Z", true, -6.25, 106.5).speed(10.0).course(90).altitude(-3));

        decoder.setModelOverride("X1");
        decoder.setExtended(true);

        verifyDecode(decoder, binary("cc"), positions(2, Checks.NONE));

        verifyDecode(decoder, buffer("$GPRMC,1*7F\r\n"), position().attribute(Position.KEY_ALARM, Position.ALARM_SOS));

        verifyDecode(decoder, request(HttpMethod.POST, "/", new ReadOnlyHttpHeaders(true, "Content-Type", "application/json"), buffer("{\"a\":\"b\\u0041\"}")),
                position().network(network().cell(cell().mcc(257).mnc(2).lac(16).cid(2224).signal(-90)).wifi(wifi().mac("00:14:22:01:23:45").signal(-80))));

        verifyNull(decoder, binary("00"));
    }

    @Test
    public void testConnectionless() throws Exception {
        var decoder = inject(new FooProtocolDecoder(null, true));
        verifyDecode(decoder, binary("ff"));
    }

}`

const fakeEncoderTest = `package org.traccar.protocol;
public class FooProtocolEncoderTest extends ProtocolTest {
    @Test
    public void testEncode() throws Exception {
        var channel = channel(inject(new FooProtocolEncoder(null)));
        Command command = new Command();
        command.setDeviceId(1);
        command.setType(Command.TYPE_CUSTOM);
        command.set(Command.KEY_DATA, "setdigout 11");
        verifyEncode(channel, command, binary("0a0b"));
        command.setType(Command.TYPE_ENGINE_STOP);
        verifyEncode(channel, command, "STOP#");
    }
}`

const fakeFrameTest = `package org.traccar.protocol;
public class FooFrameDecoderTest extends ProtocolTest {
    @Test
    public void testDecode() throws Exception {
        var channel = channel(inject(new FooFrameDecoder()));
        verifyDecode(channel, binary("FF0001"), binary("ff"), binary("0001"));
    }
}`

func fakeTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/main/java/org/traccar/model/Position.java", fakePosition)
	write("src/main/java/org/traccar/model/Command.java", fakeCommand)
	write("src/test/java/org/traccar/protocol/FooProtocolDecoderTest.java", fakeTest)
	write("src/test/java/org/traccar/protocol/FooProtocolEncoderTest.java", fakeEncoderTest)
	write("src/test/java/org/traccar/protocol/FooFrameDecoderTest.java", fakeFrameTest)
	return root
}

func TestExtractDecoderDSL(t *testing.T) {
	root := fakeTree(t)
	files, warns, err := Extract(Options{Root: root, TestClass: "FooProtocolDecoderTest", Protocol: "foo"})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("files %d", len(files))
	}
	if len(warns) != 1 || !strings.Contains(warns[0].Text, "verifyNull") {
		t.Fatalf("warnings %v", warns)
	}
	f := files[0]
	if f.Provenance.Kind != protocoltest.KindUpstreamTest || f.Provenance.Commit != Commit || f.Provenance.Method != "testDecode" {
		t.Fatalf("provenance %+v", f.Provenance)
	}
	if f.Transport != "http" { // one http request makes the scenario http
		t.Fatalf("transport %s", f.Transport)
	}
	if len(f.Steps) != 5 {
		t.Fatalf("steps %d", len(f.Steps))
	}
	s0 := f.Steps[0]
	if s0.Input != "010203" || len(s0.Expect.Positions) != 0 || s0.Line != 12 {
		t.Fatalf("step0 %+v", s0)
	}
	s1 := f.Steps[1].Expect.Positions
	if len(s1) != 2 || s1[0].Checks != "attributes" || s1[0].Attributes["temp1"] != json.Number("25.5") ||
		s1[0].AttributeTypes["temp1"] != "double" || s1[0].AttributeTypes["power"] != "long" {
		t.Fatalf("step1 %+v", s1)
	}
	p := s1[1]
	if p.Checks != "" || *p.FixTime != "2020-01-02T03:04:05Z" || !*p.Valid || *p.Latitude != -6.25 || *p.SpeedKnots != 10 ||
		*p.Course != 90 || *p.Altitude != -3 {
		t.Fatalf("location %+v", p)
	}
	s2 := f.Steps[2]
	if s2.Session == nil || *s2.Session.Model != "X1" || s2.Session.Options["extended"] != "true" || len(s2.Expect.Positions) != 2 ||
		s2.Expect.Positions[1].Checks != "none" {
		t.Fatalf("step2 %+v", s2)
	}
	s3 := f.Steps[3]
	if s3.Text != "$GPRMC,1*7F\r\n" || s3.Expect.Positions[0].Attributes["alarm"] != "sos" {
		t.Fatalf("step3 %+v", s3)
	}
	s4 := f.Steps[4]
	if s4.Mode != "http" || s4.HTTP.Method != "POST" || s4.HTTP.Headers["Content-Type"] != "application/json" || s4.HTTP.Body != `{"a":"b\u0041"}` {
		t.Fatalf("step4 %+v", s4.HTTP)
	}
	n := s4.Expect.Positions[0].Network
	if n == nil || len(n.Cells) != 1 || *n.Cells[0].MCC != 257 || *n.Cells[0].Signal != -90 || *n.Wifi[0].MAC != "00:14:22:01:23:45" {
		t.Fatalf("network %+v", n)
	}
	if files[1].Transport != "udp" || files[1].FrameCheck {
		t.Fatalf("connectionless %+v", files[1])
	}
	// generated fixtures are valid fixture files
	for _, f := range files {
		b, err := protocoltest.Encode(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := protocoltest.Parse(b); err != nil {
			t.Fatalf("round trip: %v", err)
		}
	}
}

func TestExtractEncoderAndFrame(t *testing.T) {
	root := fakeTree(t)
	files, warns, err := Extract(Options{Root: root, TestClass: "FooProtocolEncoderTest", Protocol: "foo"})
	if err != nil || len(warns) != 0 || len(files) != 1 {
		t.Fatalf("files %d warns %v err %v", len(files), warns, err)
	}
	f := files[0]
	if f.Session.UniqueID != "123456789012345" || f.FrameCheck {
		t.Fatalf("encoder session %+v", f)
	}
	if f.Steps[0].Command.Type != "custom" || f.Steps[0].Command.Attributes["data"] != "setdigout 11" || *f.Steps[0].Expect.Output != "0a0b" {
		t.Fatalf("encode step %+v", f.Steps[0])
	}
	if f.Steps[1].Command.Type != "engineStop" || *f.Steps[1].Expect.OutputText != "STOP#" {
		t.Fatalf("text encode %+v", f.Steps[1])
	}
	files, _, err = Extract(Options{Root: root, TestClass: "FooFrameDecoderTest", Protocol: "foo"})
	if err != nil || len(files) != 1 {
		t.Fatal(err)
	}
	st := files[0].Steps[0]
	if st.Mode != "frame" || st.Input != "ff0001" || strings.Join(*st.Expect.Frames, ",") != "ff,0001" {
		t.Fatalf("frame step %+v", st)
	}
}

func TestWriteDiffAndSync(t *testing.T) {
	root := fakeTree(t)
	dir := t.TempDir()
	o := Options{Root: root, TestClass: "FooProtocolDecoderTest", Protocol: "foo"}
	names, _, err := Write(o, dir)
	if err != nil || len(names) != 2 {
		t.Fatalf("write %v %v", names, err)
	}
	if drift, err := Diff(o, dir); err != nil || len(drift) != 0 {
		t.Fatalf("fresh drift %v %v", drift, err)
	}
	p := filepath.Join(dir, FileName("FooProtocolDecoderTest", "testDecode"))
	if err := os.WriteFile(p, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if drift, _ := Diff(o, dir); len(drift) != 1 || !strings.Contains(drift[0], "stale") {
		t.Fatalf("stale not detected: %v", drift)
	}
	os.Remove(p)
	if drift, _ := Diff(o, dir); len(drift) != 1 || !strings.Contains(drift[0], "missing") {
		t.Fatalf("missing not detected: %v", drift)
	}
	t.Setenv(EnvUpstreamDir, root)
	_, _, _ = Write(o, dir)
	CheckInSync(t, o, dir)
}

func TestLexerErrors(t *testing.T) {
	for _, src := range []string{`"unterminated`, `/* open`, `'x`, "\"a\nb\""} {
		if _, err := lex(src); err == nil {
			t.Errorf("expected lex error for %q", src)
		}
	}
	toks, err := lex(`a.b("x\tA", 0x1F, 10L, 1.5f, -2) // c`)
	if err != nil {
		t.Fatal(err)
	}
	if toks[4].text != "x\tA" || toks[6].text != "0x1F" {
		t.Fatalf("tokens %+v", toks)
	}
	n, err := parseNumber("0x1F")
	if err != nil || n.i != 31 || n.jtype != "integer" {
		t.Fatal("hex number")
	}
	if n, _ := parseNumber("10L"); n.jtype != "long" || n.i != 10 {
		t.Fatal("long")
	}
	if n, _ := parseNumber("1.5f"); n.jtype != "float" || n.f != 1.5 {
		t.Fatal("float")
	}
}

// TestPinnedUpstreamParses extracts every protocol test class of the pinned
// upstream tree (when available) and reports how many statements translate;
// it guards the parser against DSL constructs used anywhere upstream.
func TestPinnedUpstreamParses(t *testing.T) {
	root := os.Getenv(EnvUpstreamDir)
	if root == "" {
		t.Skip(EnvUpstreamDir + " not set")
	}
	paths, _ := filepath.Glob(filepath.Join(root, "src/test/java/org/traccar/protocol/*DecoderTest.java"))
	if len(paths) < 200 {
		t.Fatalf("expected the full upstream test suite, found %d", len(paths))
	}
	steps, warns := 0, 0
	for _, p := range paths {
		class := strings.TrimSuffix(filepath.Base(p), ".java")
		files, w, err := Extract(Options{Root: root, TestClass: class, Protocol: "x"})
		if err != nil {
			t.Errorf("%s: %v", class, err)
			continue
		}
		for _, f := range files {
			steps += len(f.Steps)
		}
		warns += len(w)
	}
	t.Logf("pinned upstream: %d classes, %d steps extracted, %d untranslated statements", len(paths), steps, warns)
	if steps < 3000 {
		t.Fatalf("too few steps extracted: %d", steps)
	}
}
