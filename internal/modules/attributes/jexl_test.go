package attributes

import (
	"context"
	"strings"
	"testing"
)

func checker(t *testing.T) (*Engine, func(string) error) {
	e := engine(t, Limits{})
	return e, func(src string) error { _, err := e.compile(src, TypeString); return err }
}

// TC-12-006: conversion table; every converted expression must compile and
// evaluate to the expected value against the sample position.
func TestConvertJEXLTable(t *testing.T) {
	e, check := checker(t)
	prev := samplePos()
	prev.Attributes = map[string]any{"fuel": 45.0, "ignition": false}
	prev.Speed = 1
	in := Input{Position: samplePos(), Previous: prev}
	in.Position.Attributes["name"] = " Truck "
	in.Position.Attributes["event"] = 5.0
	cases := []struct {
		jexl string
		typ  string
		want any
	}{
		{"ignition ? speed > 5 : false", TypeBoolean, true},
		// samplePos: 12.5 m/s = 24.298 kn, previous 1 m/s = 1.94384 kn
		{"speed > 24 && speed < 25", TypeBoolean, true},
		{"lastSpeed > 1.9 && lastSpeed < 2", TypeBoolean, true},
		{"lastSpeed != null && speed - lastSpeed > 22", TypeBoolean, true},
		{"lastSpeed ?? 0", TypeNumber, 1.94384},
		{"knots(speed) > 24 && knots(speed) < 25", TypeBoolean, true},
		{"fuel * 0.5", TypeNumber, 20.0},
		{"adc1 / 1000.0", TypeNumber, 12.345},
		{"adc1 / 1000", TypeNumber, 12.345},
		{"alarm == 'sos'", TypeBoolean, true},
		{"driverUniqueId != null", TypeBoolean, true},
		{"missing == null", TypeBoolean, true},
		{"math:abs(-4)", TypeNumber, 4.0},
		{"math:max(fuel, 50)", TypeNumber, 50.0},
		{"math:min(fuel, 50)", TypeNumber, 40.0},
		{"math:floor(2.7) + math:ceil(1.2)", TypeNumber, 4.0},
		{"math:round(2.5)", TypeNumber, 3.0},
		{"math:sqrt(16)", TypeNumber, 4.0},
		{"speed gt 10 and ignition", TypeBoolean, true},
		{"not ignition or fuel ge 40", TypeBoolean, true},
		{"fuel eq 40 && !(alarm ne 'sos')", TypeBoolean, true},
		{"event == 5", TypeBoolean, true},
		{"lastFuel - fuel", TypeNumber, 5.0},
		{"lastIgnition == false && ignition", TypeBoolean, true},
		{"alarm.startsWith('s') && alarm.endsWith('s') && alarm.contains('o')", TypeBoolean, true},
		{"name.trim().toUpperCase()", TypeString, "TRUCK"},
		{"alarm.toLowerCase().length()", TypeNumber, 3.0},
		{"alarm.indexOf('o')", TypeNumber, 1.0},
		{"alarm.substring(1, 3)", TypeString, "os"},
		{"alarm.equals('sos')", TypeBoolean, true},
		{"alarm.equalsIgnoreCase('SOS')", TypeBoolean, true},
		{"'Fuel: ' + fuel", TypeString, "Fuel: 40"},
		{"alarm =~ ['sos', 'tow']", TypeBoolean, true},
		{"alarm =~ 's.s'", TypeBoolean, true},
		{"alarm !~ 'so'", TypeBoolean, true},
		{"alarm =^ 'so'", TypeBoolean, true},
		{"alarm =$ 'os'", TypeBoolean, true},
		{"empty(missing)", TypeBoolean, true},
		{"empty(alarm)", TypeBoolean, false},
		{"size(alarm) == 3", TypeBoolean, true},
		{"missing ?: 7", TypeNumber, 7.0},
		{"missing ? 1 : 0", TypeNumber, 0.0},
		{"ignition ? 1 : 0", TypeNumber, 1.0},
		{"lastSpeed ? 1 : 0", TypeNumber, 1.0},
		{"fuel ?? 7", TypeNumber, 40.0},
		{"10 % 4", TypeNumber, 2.0},
		{"10L * 2.5d", TypeNumber, 25.0},
		{"0x10 + 1", TypeNumber, 17.0},
		{"(adc1 & 0xFF) == 57", TypeBoolean, true},
		{"fuel > 30 ? (fuel > 35 ? 'high' : 'mid') : 'low'", TypeString, "high"},
		{"-fuel + 50", TypeNumber, 10.0},
		{"io['a'] == 1", TypeBoolean, true},
		{"address != null", TypeBoolean, true},
		{"fuel > 10;", TypeBoolean, true},
	}
	for _, c := range cases {
		conv := ConvertJEXL(c.jexl, check)
		if !conv.Supported {
			t.Errorf("%q: not supported: %+v", c.jexl, conv.Diagnostics)
			continue
		}
		prg, err := e.Compile(conv.CEL, c.typ)
		if err != nil {
			t.Errorf("%q → %q: compile: %v", c.jexl, conv.CEL, err)
			continue
		}
		cp := *in.Position
		cp.Attributes = copyMap(in.Position.Attributes)
		r, err := e.Eval(context.Background(), prg, Activation(Input{Position: &cp, Previous: prev}))
		if err != nil {
			t.Errorf("%q → %q: eval: %v", c.jexl, conv.CEL, err)
			continue
		}
		if r.Value != c.want {
			t.Errorf("%q → %q: got %#v want %#v", c.jexl, conv.CEL, r.Value, c.want)
		}
	}
}

// Upstream speeds are knots: converted thresholds and results must keep
// their meaning, and converting the output again must not scale twice.
func TestConvertJEXLSpeedUnits(t *testing.T) {
	e, check := checker(t)
	for _, c := range []struct{ jexl, attribute, want string }{
		{"speed > 50", "fast", "knots(speed) > 50.0"},
		{"lastSpeed", "prev", "knots(last.speed)"},
		{"speed * 2", "speed", "fromKnots(knots(speed) * 2.0)"},
		{"obdSpeed / 1.852", "speed", "fromKnots(attributes.obdSpeed / 1.852)"},
		{"knots(last.speed) > 5", "x", "knots(last.speed) > 5.0"},
	} {
		conv := ConvertJEXLFor(c.jexl, c.attribute, check)
		if !conv.Supported || conv.CEL != c.want {
			t.Errorf("%q: got %q %+v, want %q", c.jexl, conv.CEL, conv.Diagnostics, c.want)
		}
	}
	for _, attribute := range []string{"fast", "speed"} {
		once := ConvertJEXLFor("speed > 50 ? speed + 1 : knots(speed + 1)", attribute, check)
		twice := ConvertJEXLFor(once.CEL, attribute, check)
		if !once.Supported || once.CEL != twice.CEL {
			t.Errorf("%s: not idempotent: %q then %q", attribute, once.CEL, twice.CEL)
		}
	}
	conv := ConvertJEXLFor("50", "speed", check) // 50 kn = 25.7223 m/s
	v, err := eval(t, e, conv.CEL, TypeNumber, Input{Position: samplePos()})
	if f, ok := v.(float64); err != nil || !ok || f < 25.72 || f > 25.73 {
		t.Fatalf("%q = %v, %v", conv.CEL, v, err)
	}
	if _, err := eval(t, e, "knots(attributes.alarm)", TypeNumber, Input{Position: samplePos()}); err == nil {
		t.Fatal("knots() must reject strings")
	}
}

func TestConvertJEXLDiagnostics(t *testing.T) {
	_, check := checker(t)
	unsupported := []struct{ jexl, contains string }{
		{"var x = 1; x + 1", "local variables"},
		{"x = 5", "assignments"},
		{"for (i : list) { i }", "loops"},
		{"while (true) {}", "loops"},
		{"new('java.util.Date')", "object creation"},
		{"function(x) { x }", "lambdas"},
		{"(x) -> x + 1", "lambdas"},
		{"if (a) 1 else 2", "if statements"},
		{"math:pow(2, 3)", "math:pow is not available"},
		{"java:exit(1)", "namespace java"},
		{"foo(1)", "function foo() is not supported"},
		{"alarm.charAt(0)", "method charAt() is not supported"},
		{"a >>> 2", "unsigned right shift"},
		{"a?.b", "null-safe"},
		{"x.y.z()", "method z() is not supported"},
		{"'unterminated", "unterminated string"},
		{"speed > ", "unexpected end"},
		{"a; b", "multiple statements"},
		{"x =~ y", "only supported with"},
		{"alarm =~ '(?<=a)b'", "not valid RE2"},
		{"`tmpl ${x}`", "template strings"},
		{"", "empty"},
		{"1 ? 'a' : 2", "failed CEL check"},
	}
	for _, c := range unsupported {
		conv := ConvertJEXL(c.jexl, check)
		if conv.Supported || conv.CEL != "" {
			t.Errorf("%q: expected unsupported, got %q", c.jexl, conv.CEL)
		}
		found := false
		for _, d := range conv.Diagnostics {
			if d.Severity == SeverityError && strings.Contains(d.Message, c.contains) {
				found = true
				if d.Position < 0 || d.Position > len(c.jexl) {
					t.Errorf("%q: bad position %d", c.jexl, d.Position)
				}
			}
		}
		if !found {
			t.Errorf("%q: no error containing %q in %+v", c.jexl, c.contains, conv.Diagnostics)
		}
	}
	// positions point at the offending token
	conv := ConvertJEXL("fuel + math:pow(2, 3)", check)
	if len(conv.Diagnostics) == 0 || conv.Diagnostics[len(conv.Diagnostics)-1].Position != 7 {
		t.Fatalf("position: %+v", conv.Diagnostics)
	}
	// warnings/info are reported for supported-but-different semantics
	conv = ConvertJEXL("speed > 10 ? fuel % 3 : 0", check)
	if !conv.Supported {
		t.Fatalf("%+v", conv)
	}
	var info, warn bool
	for _, d := range conv.Diagnostics {
		info = info || (d.Severity == SeverityInfo && strings.Contains(d.Message, "m/s"))
		warn = warn || (d.Severity == SeverityWarning && strings.Contains(d.Message, "modulo"))
	}
	if !info || !warn {
		t.Fatalf("expected speed info and modulo warning: %+v", conv.Diagnostics)
	}
	// oversized input
	if conv := ConvertJEXL(strings.Repeat("a", MaxJEXLLength+1), check); conv.Supported {
		t.Fatal("oversized input accepted")
	}
	// deep nesting is bounded
	if conv := ConvertJEXL(strings.Repeat("(", 200)+"1"+strings.Repeat(")", 200), check); conv.Supported {
		t.Fatal("deep nesting accepted")
	}
}

func FuzzConvertJEXL(f *testing.F) {
	for _, s := range []string{"ignition ? speed > 5 : false", "math:abs(x)", "a =~ ['x']", "'s' + 1", "{'a': [1, 2]}", "x.y['z']"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		conv := ConvertJEXL(s, nil)
		if conv.Supported && conv.CEL == "" {
			t.Fatal("supported without output")
		}
	})
}
