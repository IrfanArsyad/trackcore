package groupb

import (
	"errors"
	"reflect"
	"regexp"
	"testing"
	"time"

	"trackcore/internal/protocol"
)

func TestPatternBuilderMatchesUpstream(t *testing.T) {
	b := NewPattern().
		Text("$GPRMC,").
		Number("(dd)(dd)(dd).?d*,").
		Expression("([AV]),").
		Number("(d+)(dd.d+),([NS]),").
		Number("(d+)(dd.d+),([EW]),").
		Number("(d+.?d*)?,").Optional().
		Expression("[^|]+|").
		Any()
	want := `\$GPRMC,(\d{2})(\d{2})(\d{2})\.?\d*,([AV]),(\d+)(\d{2}\.\d+),([NS]),(\d+)(\d{2}\.\d+),([EW]),(?:(\d+\.?\d*)?,)?[^|]+\|.*`
	if b.String() != want {
		t.Fatalf("pattern\n got %s\nwant %s", b.String(), want)
	}
	p := NewParser(b.Compile(), "$GPRMC,123519.00,A,4807.038,N,01131.000,W,022.4,x|tail")
	if !p.Matches() {
		t.Fatal("no match")
	}
	p.Now = func() time.Time { return time.Date(2024, 1, 31, 0, 0, 0, 0, time.UTC) }
	tm := p.NextDateTime(HMS, "")
	if !tm.Equal(time.Date(2024, 1, 31, 12, 35, 19, 0, time.UTC)) {
		t.Fatalf("time %v", tm)
	}
	if p.Next() != "A" {
		t.Fatal("validity")
	}
	lat := p.NextCoordinate(DegMinHem)
	lon := p.NextCoordinate(DegMinHem)
	if lat < 48.1172 || lat > 48.1173 || lon > -11.5166 || lon < -11.5167 {
		t.Fatalf("coords %v %v", lat, lon)
	}
	if v := p.NextDoubleOr(-1); v != 22.4 {
		t.Fatalf("speed %v", v)
	}
	if p.Err() != nil {
		t.Fatal(p.Err())
	}
}

func TestParserErrorsAreSticky(t *testing.T) {
	p := NewParser(NewPattern().Number("(d+),").Expression("([^,]*),").Number("(d+)?").Compile(), "99999999999,abc,")
	if !p.Matches() {
		t.Fatal("no match")
	}
	if _, ok := p.NextInt(); !ok || !errors.Is(p.Err(), protocol.ErrInvalidFrame) {
		t.Fatalf("overflow not recorded: %v", p.Err())
	}
	p = NewParser(NewPattern().Number("(d+),").Number("(d+)?").Compile(), "1,")
	p.Matches()
	if p.NextIntReq() != 1 {
		t.Fatal("first")
	}
	if p.NextIntReq(); p.Err() == nil {
		t.Fatal("missing group must fail like upstream NPE")
	}
}

func TestFindIteratesLikeJava(t *testing.T) {
	p := NewParser(CompileJava(`(\d+);`, false), "1;22;333;x")
	var got []string
	for p.Find() {
		got = append(got, p.Next())
	}
	if !reflect.DeepEqual(got, []string{"1", "22", "333"}) {
		t.Fatalf("got %v", got)
	}
}

func TestTranslatePosixClasses(t *testing.T) {
	re := CompileJava(`FULS:F=(\p{XDigit}+) t=([\p{XDigit},]+)`, false)
	if !re.Matches("FULS:F=0A t=ff,01") {
		t.Fatal("xdigit")
	}
}

func TestJavaSplit(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", []string{""}},
		{"a", []string{"a"}},
		{"a,b,,", []string{"a", "b"}},
		{",,,", []string{}},
		{",a", []string{"", "a"}},
	}
	for _, c := range cases {
		if got := Split(c.in, ","); !reflect.DeepEqual(got, c.want) {
			t.Errorf("split %q = %q, want %q", c.in, got, c.want)
		}
	}
	if got := SplitN("a,b,,", ",", -1); len(got) != 4 {
		t.Errorf("limit -1 keeps trailing: %q", got)
	}
	if got := SplitRegexp("a1b22c", regexp.MustCompile(`\d+`)); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Errorf("regexp split %q", got)
	}
}

func TestJavaNumbers(t *testing.T) {
	if v, err := ParseDouble(" 1.5f "); err != nil || v != 1.5 {
		t.Fatal("double suffix")
	}
	for _, bad := range []string{"", "inf", "1_0", "abc", "0x"} {
		if _, err := ParseDouble(bad); err == nil {
			t.Errorf("%q must fail", bad)
		}
	}
	if _, err := ParseInt("0x10"); err == nil {
		t.Error("base prefix must fail")
	}
	if v, err := ParseIntRadix("ff", 16); err != nil || v != 255 {
		t.Error("hex")
	}
	if v, err := ParseInt("+7"); err != nil || v != 7 {
		t.Error("plus sign")
	}
}

func TestDateBuilderLenient(t *testing.T) {
	b := NewDateBuilderAt(time.Date(2024, 1, 31, 0, 0, 0, 0, time.UTC), time.UTC)
	b.SetMonth(2).SetDay(5)
	if got := b.Date(); !got.Equal(time.Date(2024, 2, 5, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("deferred normalisation: %v", got)
	}
	b = NewDateBuilder().SetDate(24, 2, 30).SetTime(25, 0, 0)
	if got := b.Date(); !got.Equal(time.Date(2024, 3, 2, 1, 0, 0, 0, time.UTC)) {
		t.Fatalf("lenient overflow: %v", got)
	}
	if loc := JavaTimeZone("GMT+03:30"); loc.String() != "GMT+03:30" {
		t.Fatal("zone")
	}
	_, off := time.Date(2024, 1, 1, 0, 0, 0, 0, JavaTimeZone("GMT-5")).Zone()
	if off != -5*3600 {
		t.Fatalf("offset %d", off)
	}
}
