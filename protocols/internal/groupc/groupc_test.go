package groupc

import (
	"errors"
	"math"
	"testing"
	"time"

	"trackcore/internal/protocol"
)

// Expected sources are what upstream PatternBuilder.toString() yields for the
// same calls (derived by applying the Java String.replace/replaceAll rules).
func TestBuilderTransforms(t *testing.T) {
	cases := []struct {
		b    *Builder
		want string
	}{
		{NewBuilder().Number("(dd)(dd)(dd)"), `(\d{2})(\d{2})(\d{2})`},
		{NewBuilder().Number("(dddd)"), `(\d{4})`},
		{NewBuilder().Number("(ddd)"), `(\d{3})`},
		{NewBuilder().Number("(d+.d+),"), `(\d+\.\d+),`},
		{NewBuilder().Number("(x+),"), `([0-9a-fA-F]+),`},
		{NewBuilder().Number("(xxxx)"), `([0-9a-fA-F]{4})`},
		{NewBuilder().Number("|(d+)|"), `\|(\d+)\|`},
		{NewBuilder().Number("(d{1,5}.d+)?"), `(\d{1,5}\.\d+)?`},
		{NewBuilder().Text("(imei.*+?^$|[{)\\"), `\(imei\.\*\+\?\^\$\|\[\{\)\\`},
		{NewBuilder().Expression("([^|]+)|"), `([^|]+)\|`},
		{NewBuilder().Text("a").Text("b").Optional(), `a(?:b)?`},
		{NewBuilder().Text("a").Text("b").Text("c").OptionalN(2), `a(?:bc)?`},
		{NewBuilder().GroupBegin().Text("L").Or().Text("F").GroupEndSuffix("?").Any(), `(?:L|F)?.*`},
	}
	for i, c := range cases {
		if got := c.b.String(); got != c.want {
			t.Errorf("%d: got %q want %q", i, got, c.want)
		}
		c.b.Compile()
	}
}

func TestMatchesIsAnchoredAndDotAll(t *testing.T) {
	p := NewBuilder().Text("a").Any().Text("b").Compile()
	if p.Matches("a\r\nb") == nil {
		t.Fatal("DOTALL: . must match line terminators")
	}
	if p.Matches("xa1b") != nil || p.Matches("a1bx") != nil {
		t.Fatal("matches() must anchor both ends")
	}
	if p.Find("xxa1byy") == nil {
		t.Fatal("find() is unanchored")
	}
}

// Backtracking preference: Java's first successful path is reported.
func TestLeftmostFirstGroups(t *testing.T) {
	p := NewBuilder().Number("(d+)(dd.d+),").Compile() // ddmm.mmmm split
	ps := p.Matches("12345.678,")
	if ps == nil {
		t.Fatal("no match")
	}
	if a, b := ps.Next(), ps.Next(); a != "123" || b != "45.678" {
		t.Fatalf("got %q %q", a, b)
	}
	q := NewBuilder().Expression("(.*),").Expression("(.*)").Compile()
	ps = q.Matches("a,b,c")
	if a, b := ps.Next(), ps.Next(); a != "a,b" || b != "c" {
		t.Fatalf("greedy: got %q %q", a, b)
	}
}

func TestParserNullAndEmpty(t *testing.T) {
	p := NewBuilder().Number("(d+)?,").Number("(d+)?,").Number("(d+)?").Compile()
	ps := p.Matches(",,7")
	if _, ok := ps.NextInt(); ok {
		t.Fatal("null group must be absent")
	}
	if v := ps.NextIntDef(5); v != 5 {
		t.Fatalf("default %d", v)
	}
	if v, ok := ps.NextInt(); !ok || v != 7 {
		t.Fatalf("got %d %v", v, ok)
	}
	ps = p.Matches(",,")
	if ps.HasNextN(2) || ps.Position() != 3 {
		t.Fatalf("hasNext(2) must skip 2 groups, pos %d", ps.Position())
	}
	ps = p.Matches(",3,")
	if !ps.HasNextAny(2) || ps.Position() != 1 {
		t.Fatal("hasNextAny without skip")
	}
	ps = p.Matches(",,")
	if ps.HasNextAny(3) || ps.Position() != 4 {
		t.Fatal("hasNextAny skip")
	}
	ps = p.Matches(",,")
	ps.Skip(5)
	_ = ps.Next()
	if !errors.Is(ps.Err(), ErrParse) {
		t.Fatal("out of range group must record an error")
	}
}

func TestParserNumberErrors(t *testing.T) {
	p := NewBuilder().Number("(d+)").Compile()
	ps := p.Matches("99999999999")
	if v, ok := ps.NextInt(); !ok || v != 0 || ps.Err() == nil {
		t.Fatal("Integer overflow must fail like NumberFormatException")
	}
	ps = p.Matches("99999999999")
	if v, ok := ps.NextLong(); !ok || v != 99999999999 || ps.Err() != nil {
		t.Fatal("long")
	}
	for in, want := range map[string]float64{"1.5": 1.5, "+2": 2, "-0.5": -0.5, "3.": 3, ".25": 0.25, "1e3": 1000, " 7 ": 7, "2d": 2} {
		if got, err := ParseJavaDouble(in); err != nil || got != want {
			t.Errorf("ParseJavaDouble(%q) = %v %v", in, got, err)
		}
	}
	for _, in := range []string{"", "abc", "inf", "1,5", "0x10"} {
		if _, err := ParseJavaDouble(in); err == nil {
			t.Errorf("ParseJavaDouble(%q) must fail", in)
		}
	}
	if v, err := ParseJavaInt("+15", 10); err != nil || v != 15 {
		t.Fatal("plus sign")
	}
	if v, err := ParseJavaInt("-ff", 16); err != nil || v != -255 {
		t.Fatal("hex sign")
	}
	for _, in := range []string{"", "+", "1_0", "0x10", " 1"} {
		if _, err := ParseJavaInt(in, 10); err == nil {
			t.Errorf("ParseJavaInt(%q) must fail", in)
		}
	}
}

func TestCoordinates(t *testing.T) {
	p := NewBuilder().Expression("([NS]),").Optional().Number("(d+)(dd.d+),").Expression("([NS]),").Optional().Compile()
	ps := p.Matches("4915.1221,S,")
	if got := ps.NextCoordinate(HemDegMinHem); math.Abs(got-(-(49 + 15.1221/60))) > 1e-12 {
		t.Fatalf("HEM_DEG_MIN_HEM %v", got)
	}
	q := NewBuilder().Number("(d+)(dd).(d+),").Expression("([EW])").Compile()
	ps = q.Matches("12345.6789,W")
	if got := ps.NextCoordinate(DegMinMinHem); math.Abs(got-(-(123 + 45.6789/60))) > 1e-12 {
		t.Fatalf("DEG_MIN_MIN_HEM %v", got)
	}
}

func TestDateTimes(t *testing.T) {
	p := NewBuilder().Number("(dd)(dd)(dd)").Number("(dd)(dd)(dd)").Compile()
	ps := p.Matches("181217080050")
	got := ps.NextDateTime(YMDHMS, nil, time.Time{})
	if want := time.Date(2018, 12, 17, 8, 0, 50, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("got %s", got)
	}
	ps = p.Matches("080050171218")
	got = ps.NextDateTime(HMSDMY, Zone("GMT+02:00"), time.Time{})
	if want := time.Date(2018, 12, 17, 6, 0, 50, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("tz: got %s", got)
	}
	now := time.Date(2020, 5, 6, 23, 0, 0, 0, time.UTC)
	q := NewBuilder().Number("(dd)(dd)(dd)").Compile()
	got = q.Matches("010203").NextDateTime(HMS, nil, now)
	if want := time.Date(2020, 5, 6, 1, 2, 3, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("HMS: got %s", got)
	}
}

func TestDateBuilderLenient(t *testing.T) {
	d := NewDateBuilder(nil).SetDate(19, 13, 0).SetTime(24, 61, 0)
	if want := time.Date(2019, 12, 32, 1, 1, 0, 0, time.UTC); !d.Date().Equal(want) {
		t.Fatalf("got %s want %s", d.Date(), want)
	}
	d = NewDateBuilder(nil).SetDate(2020, 1, 1).SetTime(0, 10, 0).AddMinute(-20)
	if want := time.Date(2019, 12, 31, 23, 50, 0, 0, time.UTC); !d.Date().Equal(want) {
		t.Fatalf("addMinute: %s", d.Date())
	}
	if NewDateBuilder(Zone("GMT+8")).Date() != time.Unix(0, 0).UTC() {
		t.Fatal("epoch start")
	}
}

func TestZone(t *testing.T) {
	for name, off := range map[string]int{"GMT+8": 8 * 3600, "GMT-05:30": -(5*3600 + 1800), "UTC+0130": 5400, "GMT": 0, "bogus/zone": 0} {
		_, o := time.Date(2020, 1, 1, 0, 0, 0, 0, Zone(name)).Zone()
		if o != off {
			t.Errorf("%s: offset %d want %d", name, o, off)
		}
	}
}

func TestMatcherIteration(t *testing.T) {
	p := NewBuilder().Number("(d+);").Compile()
	m := p.Matcher("1;22;x;333;")
	var got []string
	for ps := m.Find(); ps != nil; ps = m.Find() {
		got = append(got, ps.Next())
	}
	if len(got) != 3 || got[2] != "333" {
		t.Fatalf("%v", got)
	}
	e := MustCompile(`\d*`).Matcher("a1")
	n := 0
	for ps := e.Find(); ps != nil && n < 10; ps = e.Find() {
		n++
	}
	if n != 3 { // "", "1", "" like java.util.regex
		t.Fatalf("empty matches: %d", n)
	}
}

func TestDelimiters(t *testing.T) {
	n, err := FrameDelimited([]byte("abc\r\ndef"), 100, "\r\n", "\n", ";")
	if err != nil || n != 5 {
		t.Fatalf("%d %v", n, err)
	}
	if got := string(StripDelimiter([]byte("abc\r\n"), "\n", "\r\n")); got != "abc" {
		t.Fatalf("strip %q", got)
	}
	if _, err := FrameDelimited([]byte("abc"), 100, ";"); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatal(err)
	}
	if _, err := FrameDelimited(make([]byte, 200), 100, ";"); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatal(err)
	}
}

func TestBits(t *testing.T) {
	if !BitCheck(0b100, 2) || BitCheck(0b100, 1) || BitBetween(0b110110, 1, 4) != 0b011 || BitTo(0xff, 4) != 0xf || BitFrom(0xf0, 4) != 0xf {
		t.Fatal("bit helpers")
	}
}

func TestSplit(t *testing.T) {
	cases := map[string][]string{"a,b,,": {"a", "b"}, ",,": {}, "": {""}, ",a": {"", "a"}, "abc": {"abc"}}
	for in, want := range cases {
		got := Split(in, ",")
		if len(got) != len(want) {
			t.Fatalf("%q: %q", in, got)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%q: %q", in, got)
			}
		}
	}
}

func TestJavaDollarAndSpace(t *testing.T) {
	p := MustCompile(`\$([\s\S]*?)(?:\$|$)`)
	ps := p.Matches("$abc\n")
	if ps == nil || ps.Next() != "abc" {
		t.Fatal("Java $ before final terminator")
	}
	q := MustCompile(`a\sb`)
	if q.Matches("a\x0bb") == nil {
		t.Fatal(`Java \s includes \x0B`)
	}
}
