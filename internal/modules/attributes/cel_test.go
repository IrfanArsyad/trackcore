package attributes

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
)

func engine(t *testing.T, l Limits) *Engine {
	t.Helper()
	e, err := NewEngine(l)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func samplePos() *contracts.Position {
	addr := "Main St"
	return &contracts.Position{ID: 42, DeviceID: uuid.MustParse("11111111-1111-1111-1111-111111111111"), Protocol: "gt06",
		FixTime: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Valid: true, Latitude: 10, Longitude: 20, Speed: 12.5,
		Course: 90, Address: &addr, TotalDistance: 1000,
		Attributes: map[string]any{"ignition": true, "fuel": 40.0, "adc1": 12345.0, "alarm": "sos", "driverUniqueId": "D1",
			"io": map[string]any{"a": 1.0}, "list": []any{1.0, 2.0}}}
}

func eval(t *testing.T, e *Engine, expr, typ string, in Input) (any, error) {
	t.Helper()
	p, err := e.Compile(expr, typ)
	if err != nil {
		return nil, err
	}
	r, err := e.Eval(context.Background(), p, Activation(in))
	return r.Value, err
}

// TC-12-001: compile, type-check and evaluate.
func TestCompileAndEvaluate(t *testing.T) {
	e := engine(t, Limits{})
	prev := samplePos()
	prev.Speed = 2
	prev.Attributes = map[string]any{"fuel": 45.0}
	in := Input{Position: samplePos(), Previous: prev, Device: map[string]any{"fuelCapacity": 80.0}}
	cases := []struct {
		expr, typ string
		want      any
	}{
		{"attributes.ignition ? speed > 5.0 : false", TypeBoolean, true},
		{"attributes.fuel * 0.5", TypeNumber, 20.0},
		{"attributes.adc1 / 1000.0", TypeNumber, 12.345},
		{"attributes.alarm == 'sos'", TypeBoolean, true},
		{"has(attributes.driverUniqueId)", TypeBoolean, true},
		{"math.abs(-3.5)", TypeNumber, 3.5},
		{"last.fuel - attributes.fuel", TypeNumber, 5.0},
		{"last.speed", TypeNumber, 2.0},
		{"attributes.fuel / device.fuelCapacity * 100.0", TypeNumber, 50.0},
		{"protocol.upperAscii()", TypeString, "GT06"},
		{"id + 1", TypeNumber, 43.0},
		{"address", TypeString, "Main St"},
		{"fixTime", TypeString, "2026-01-02T03:04:05Z"},
		{"attributes.io.a", TypeNumber, 1.0},
		{"attributes.list", TypeString, "[1,2]"},
		{"attributes.?missing.orValue(7.0)", TypeNumber, 7.0},
		{"null", TypeNumber, nil},
		{"size(attributes.list) > 1", TypeBoolean, true},
	}
	for _, c := range cases {
		got, err := eval(t, e, c.expr, c.typ, in)
		if err != nil {
			t.Errorf("%s: %v", c.expr, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s: got %#v want %#v", c.expr, got, c.want)
		}
	}
}

func TestCompileErrors(t *testing.T) {
	e := engine(t, Limits{})
	for _, c := range []struct{ expr, typ, contains string }{
		{"", TypeNumber, "empty"},
		{"speed >", TypeBoolean, "Syntax error"},
		{"unknownVar + 1", TypeNumber, "undeclared reference"},
		{"speed > 'x'", TypeBoolean, "no matching overload"},
		{"speed > 5.0", TypeNumber, "cannot be used as number"},
		{"'abc'.size() == 3", "date", "type must be"},
		{strings.Repeat("1.0 + ", 1000) + "1.0", TypeNumber, ""},
	} {
		_, err := e.Compile(c.expr, c.typ)
		var ce *CompileError
		if !errors.As(err, &ce) {
			t.Errorf("%q: want CompileError, got %v", c.expr, err)
			continue
		}
		if c.contains != "" && !strings.Contains(err.Error(), c.contains) {
			t.Errorf("%q: error %q does not contain %q", c.expr, err, c.contains)
		}
	}
	// locations are reported
	_, err := e.Compile("speed > 5.0 &&\n  foo", TypeBoolean)
	var ce *CompileError
	if !errors.As(err, &ce) || ce.Issues[0].Line != 2 || ce.Issues[0].Offset != 17 {
		t.Fatalf("location: %+v", ce)
	}
}

// TC-12-002: output coercion table.
func TestCoercion(t *testing.T) {
	e := engine(t, Limits{})
	in := Input{Position: samplePos()}
	ok := []struct {
		expr, typ string
		want      any
	}{
		{"1", TypeNumber, 1.0},
		{"1u", TypeNumber, 1.0},
		{"2.5", TypeNumber, 2.5},
		{"' 3.25 '", TypeNumber, 3.25},
		{"true", TypeBoolean, true},
		{"'TRUE'", TypeBoolean, true},
		{"'false'", TypeBoolean, false},
		{"42", TypeString, "42"},
		{"2.5", TypeString, "2.5"},
		{"true", TypeString, "true"},
		{"{'a': 1}", TypeString, `{"a":1}`},
		{"attributes.fuel", TypeNumber, 40.0},
		{"attributes.ignition", TypeBoolean, true},
	}
	for _, c := range ok {
		got, err := eval(t, e, c.expr, c.typ, in)
		if err != nil || got != c.want {
			t.Errorf("%s as %s: got %#v, %v want %#v", c.expr, c.typ, got, err, c.want)
		}
	}
	bad := []struct{ expr, typ string }{
		{"'abc'", TypeNumber},
		{"attributes.ignition", TypeNumber},
		{"'maybe'", TypeBoolean},
		{"attributes.fuel", TypeBoolean},
		{"1.0 / 0.0", TypeNumber},
	}
	for _, c := range bad {
		if got, err := eval(t, e, c.expr, c.typ, in); err == nil {
			t.Errorf("%s as %s: want coercion error, got %#v", c.expr, c.typ, got)
		}
	}
	// missing attribute → runtime error (upstream strict JEXL): attribute skipped
	if _, err := eval(t, e, "attributes.nope + 1.0", TypeNumber, in); err == nil {
		t.Error("missing key: want error")
	}
}

// TC-12-004: cost, timeout, size limits.
func TestLimits(t *testing.T) {
	e := engine(t, Limits{CostLimit: 1000})
	in := Input{Position: samplePos()}
	big := "[1,2,3,4,5,6,7,8,9,10].map(a, [1,2,3,4,5,6,7,8,9,10].map(b, [1,2,3,4,5,6,7,8,9,10].map(c, a+b+c))).size()"
	if _, err := eval(t, e, big, TypeNumber, in); !errors.Is(err, ErrCostExceeded) {
		t.Fatalf("cost: want ErrCostExceeded, got %v", err)
	}
	// generous cost limit but tiny timeout
	slow := engine(t, Limits{CostLimit: 1 << 40, Timeout: time.Nanosecond, InterruptEvery: 1})
	if _, err := eval(t, slow, big, TypeNumber, in); !errors.Is(err, ErrTimeout) {
		t.Fatalf("timeout: want ErrTimeout, got %v", err)
	}
	// string result limit
	small := engine(t, Limits{MaxStringResult: 5})
	if _, err := eval(t, small, "'abcdefgh'", TypeString, in); err == nil {
		t.Fatal("string result limit not enforced")
	}
	// expression length and AST node limits
	short := engine(t, Limits{MaxExpressionLength: 10})
	if _, err := short.Compile("speed > 1000000.0", TypeBoolean); err == nil {
		t.Fatal("expression length limit not enforced")
	}
	tiny := engine(t, Limits{MaxASTNodes: 3})
	if _, err := tiny.Compile("speed + speed + speed", TypeNumber); err == nil || !strings.Contains(err.Error(), "too complex") {
		t.Fatalf("node limit: %v", err)
	}
	// input size
	p := samplePos()
	p.Attributes["blob"] = strings.Repeat("x", 70<<10)
	if n := InputSize(Input{Position: p}); n <= DefaultLimits().MaxInputBytes {
		t.Fatalf("input size %d", n)
	}
	// successful evaluation reports cost
	prg, _ := e.Compile("speed * 2.0", TypeNumber)
	r, err := e.Eval(context.Background(), prg, Activation(in))
	if err != nil || r.Cost == 0 {
		t.Fatalf("cost tracking: %+v %v", r, err)
	}
}

func TestApplyResultFields(t *testing.T) {
	p := samplePos()
	for _, c := range []struct {
		key string
		v   any
	}{{"speed", 3.0}, {"latitude", 45.0}, {"longitude", -100.0}, {"altitude", 5.0}, {"course", 180.0}, {"accuracy", 7.0},
		{"valid", false}, {"address", "Elsewhere"}, {"custom", 1.5}} {
		if err := ApplyResult(p, c.key, c.v); err != nil {
			t.Fatalf("%s: %v", c.key, err)
		}
	}
	if p.Speed != 3 || p.Latitude != 45 || p.Longitude != -100 || p.Valid || *p.Address != "Elsewhere" || p.Attributes["custom"] != 1.5 {
		t.Fatalf("fields not applied: %+v", p)
	}
	if err := ApplyResult(p, "latitude", 100.0); err == nil {
		t.Fatal("latitude range not enforced")
	}
	if err := ApplyResult(p, "speed", -1.0); err == nil {
		t.Fatal("negative speed accepted")
	}
	if err := ApplyResult(p, "valid", 1.0); err == nil {
		t.Fatal("wrong field type accepted")
	}
	// nil removes attributes but never fields
	_ = ApplyResult(p, "custom", nil)
	_ = ApplyResult(p, "speed", nil)
	if _, ok := p.Attributes["custom"]; ok || p.Speed != 3 {
		t.Fatalf("nil handling: %+v", p)
	}
}
