package attributes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"cel.dev/cel-go/cel"
	celast "cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/ext"

	"trackcore/internal/core/contracts"
	"trackcore/internal/protocol"
)

// Limits bound compilation and evaluation of computed attributes (TC-12-004).
type Limits struct {
	// MaxExpressionLength is the maximum expression length in characters.
	MaxExpressionLength int
	// MaxASTNodes bounds the size of the checked expression tree.
	MaxASTNodes int
	// CostLimit is the CEL runtime cost budget per evaluation.
	CostLimit uint64
	// Timeout bounds the wall-clock time of one evaluation (checked inside
	// comprehensions every InterruptEvery iterations).
	Timeout        time.Duration
	InterruptEvery uint
	// MaxInputBytes bounds the JSON size of position attributes plus device
	// attributes made available to an expression; larger inputs are skipped.
	MaxInputBytes int
	// MaxStringResult bounds the length of string results.
	MaxStringResult int
}

// DefaultLimits are the production limits.
func DefaultLimits() Limits {
	return Limits{MaxExpressionLength: 4096, MaxASTNodes: 512, CostLimit: 10000, Timeout: 10 * time.Millisecond,
		InterruptEvery: 50, MaxInputBytes: 64 << 10, MaxStringResult: 4096}
}

func (l *Limits) defaults() {
	d := DefaultLimits()
	if l.MaxExpressionLength <= 0 {
		l.MaxExpressionLength = d.MaxExpressionLength
	}
	if l.MaxASTNodes <= 0 {
		l.MaxASTNodes = d.MaxASTNodes
	}
	if l.CostLimit == 0 {
		l.CostLimit = d.CostLimit
	}
	if l.Timeout <= 0 {
		l.Timeout = d.Timeout
	}
	if l.InterruptEvery == 0 {
		l.InterruptEvery = d.InterruptEvery
	}
	if l.MaxInputBytes <= 0 {
		l.MaxInputBytes = d.MaxInputBytes
	}
	if l.MaxStringResult <= 0 {
		l.MaxStringResult = d.MaxStringResult
	}
}

// Value types of a computed attribute.
const (
	TypeNumber  = "number"
	TypeBoolean = "boolean"
	TypeString  = "string"
)

// positionFieldTypes are position properties exposed as top-level CEL
// variables. Mirrors the getter properties upstream ComputedAttributesProvider
// puts into the JEXL context (Traccar v6.17.0, Apache-2.0,
// org.traccar.handler.ComputedAttributesProvider @45ae7321fe56688ca26f2f5b62e6dbb7a4737562).
// TrackCore uses SI units: speed is m/s (upstream: knots).
var positionFieldTypes = map[string]*cel.Type{
	"id":            cel.IntType,
	"deviceId":      cel.StringType,
	"protocol":      cel.StringType,
	"serverTime":    cel.TimestampType,
	"deviceTime":    cel.TimestampType,
	"fixTime":       cel.TimestampType,
	"valid":         cel.BoolType,
	"outdated":      cel.BoolType,
	"latitude":      cel.DoubleType,
	"longitude":     cel.DoubleType,
	"altitude":      cel.DoubleType,
	"speed":         cel.DoubleType,
	"course":        cel.DoubleType,
	"accuracy":      cel.DoubleType,
	"address":       cel.StringType,
	"distance":      cel.DoubleType,
	"totalDistance": cel.DoubleType,
}

// writableFields are position fields a computed attribute may target
// (upstream ComputedAttributesHandler switch) with their required type.
var writableFields = map[string]string{
	"valid": TypeBoolean, "latitude": TypeNumber, "longitude": TypeNumber, "altitude": TypeNumber,
	"speed": TypeNumber, "course": TypeNumber, "address": TypeString, "accuracy": TypeNumber,
}

// Engine compiles and evaluates CEL computed attribute expressions.
type Engine struct {
	env    *cel.Env
	limits Limits

	mu    sync.Mutex
	cache map[string]*Program
}

// Program is a compiled, type-checked expression.
type Program struct {
	Expression string
	Type       string
	OutputType string
	prg        cel.Program
}

// unitFunction declares name(number) -> double. knots() and fromKnots() let
// expressions converted from upstream keep their knot thresholds while
// TrackCore stores m/s.
func unitFunction(name string, convert func(float64) float64) cel.EnvOption {
	return cel.Function(name, cel.Overload(name+"_dyn", []*cel.Type{cel.DynType}, cel.DoubleType,
		cel.UnaryBinding(func(v ref.Val) ref.Val {
			switch n := v.(type) {
			case types.Double:
				return types.Double(convert(float64(n)))
			case types.Int:
				return types.Double(convert(float64(n)))
			case types.Uint:
				return types.Double(convert(float64(n)))
			}
			return types.MaybeNoSuchOverloadErr(v)
		})))
}

// NewEngine creates the CEL environment.
func NewEngine(l Limits) (*Engine, error) {
	l.defaults()
	opts := []cel.EnvOption{
		cel.Variable("attributes", cel.MapType(cel.StringType, cel.DynType)),
		cel.Variable("device", cel.MapType(cel.StringType, cel.DynType)),
		cel.Variable("last", cel.MapType(cel.StringType, cel.DynType)),
		unitFunction("knots", protocol.KnotsFromMps),
		unitFunction("fromKnots", protocol.MpsFromKnots),
		ext.Strings(),
		ext.Math(),
		cel.OptionalTypes(),
		cel.CrossTypeNumericComparisons(true),
		cel.DefaultUTCTimeZone(true),
		cel.ParserRecursionLimit(64),
		cel.ParserExpressionSizeLimit(l.MaxExpressionLength),
	}
	for name, t := range positionFieldTypes {
		opts = append(opts, cel.Variable(name, t))
	}
	env, err := cel.NewEnv(opts...)
	if err != nil {
		return nil, err
	}
	return &Engine{env: env, limits: l, cache: map[string]*Program{}}, nil
}

// Limits returns the active limits.
func (e *Engine) Limits() Limits { return e.limits }

// CompileError reports CEL compile/check problems with locations.
type CompileError struct {
	Issues []Issue
}

// Issue is one compile diagnostic.
type Issue struct {
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
	Offset  int    `json:"offset"`
}

func (c *CompileError) Error() string {
	parts := make([]string, 0, len(c.Issues))
	for _, i := range c.Issues {
		if i.Line > 0 {
			parts = append(parts, fmt.Sprintf("%d:%d: %s", i.Line, i.Column, i.Message))
		} else {
			parts = append(parts, i.Message)
		}
	}
	return strings.Join(parts, "; ")
}

func issuesFrom(src string, iss *cel.Issues) *CompileError {
	ce := &CompileError{}
	for _, e := range iss.Errors() {
		i := Issue{Message: e.Message, Offset: -1}
		if e.Location != nil && e.Location.Line() > 0 {
			i.Line, i.Column = e.Location.Line(), e.Location.Column()+1
			i.Offset = lineColOffset(src, e.Location.Line(), e.Location.Column())
		}
		ce.Issues = append(ce.Issues, i)
	}
	if len(ce.Issues) == 0 {
		ce.Issues = []Issue{{Message: iss.String(), Offset: -1}}
	}
	return ce
}

func lineColOffset(src string, line, col int) int {
	off := 0
	for l := 1; l < line; l++ {
		i := strings.IndexByte(src[off:], '\n')
		if i < 0 {
			return -1
		}
		off += i + 1
	}
	// col counts code points
	for c := 0; c < col && off < len(src); c++ {
		_, n := utf8.DecodeRuneInString(src[off:])
		off += n
	}
	return off
}

// Compile parses, type-checks and plans an expression for the declared
// output type. Results are cached by (expression, type).
func (e *Engine) Compile(expr, typ string) (*Program, error) {
	key := typ + "\x00" + expr
	e.mu.Lock()
	if p, ok := e.cache[key]; ok {
		e.mu.Unlock()
		return p, nil
	}
	e.mu.Unlock()
	p, err := e.compile(expr, typ)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	if len(e.cache) > 10000 {
		e.cache = map[string]*Program{}
	}
	e.cache[key] = p
	e.mu.Unlock()
	return p, nil
}

func (e *Engine) compile(expr, typ string) (*Program, error) {
	if strings.TrimSpace(expr) == "" {
		return nil, &CompileError{Issues: []Issue{{Message: "expression is empty", Offset: 0}}}
	}
	if utf8.RuneCountInString(expr) > e.limits.MaxExpressionLength {
		return nil, &CompileError{Issues: []Issue{{Message: fmt.Sprintf("expression exceeds %d characters", e.limits.MaxExpressionLength), Offset: -1}}}
	}
	if !validType(typ) {
		return nil, &CompileError{Issues: []Issue{{Message: "type must be number, boolean or string", Offset: -1}}}
	}
	ast, iss := e.env.Compile(expr)
	if iss != nil && iss.Err() != nil {
		return nil, issuesFrom(expr, iss)
	}
	nodes := 0
	celast.PostOrderVisit(ast.NativeRep().Expr(), celast.NewExprVisitor(func(celast.Expr) { nodes++ }))
	if nodes > e.limits.MaxASTNodes {
		return nil, &CompileError{Issues: []Issue{{Message: fmt.Sprintf("expression too complex (%d nodes, maximum %d)", nodes, e.limits.MaxASTNodes), Offset: -1}}}
	}
	out := ast.OutputType()
	if !outputCompatible(out, typ) {
		return nil, &CompileError{Issues: []Issue{{Message: fmt.Sprintf("expression returns %s which cannot be used as %s", out.String(), typ), Offset: -1}}}
	}
	prg, err := e.env.Program(ast,
		cel.EvalOptions(cel.OptTrackCost),
		cel.CostLimit(e.limits.CostLimit),
		cel.InterruptCheckFrequency(e.limits.InterruptEvery))
	if err != nil {
		return nil, &CompileError{Issues: []Issue{{Message: err.Error(), Offset: -1}}}
	}
	return &Program{Expression: expr, Type: typ, OutputType: out.String(), prg: prg}, nil
}

func validType(t string) bool { return t == TypeNumber || t == TypeBoolean || t == TypeString }

// outputCompatible performs the static part of type checking; dynamic
// results are coerced (and possibly rejected) at runtime.
func outputCompatible(out *cel.Type, typ string) bool {
	if out == nil {
		return true
	}
	switch out.Kind() {
	case types.DynKind, types.NullTypeKind, types.AnyKind, types.ErrorKind:
		return true
	}
	if out.Kind() == types.OpaqueKind && out.TypeName() == "optional_type" {
		return true
	}
	switch typ {
	case TypeNumber:
		switch out.Kind() {
		case types.IntKind, types.UintKind, types.DoubleKind, types.StringKind:
			return true
		}
		return false
	case TypeBoolean:
		return out.Kind() == types.BoolKind || out.Kind() == types.StringKind
	case TypeString:
		return true
	}
	return false
}

// Input is the evaluation context of one position.
type Input struct {
	Position *contracts.Position
	Previous *contracts.Position
	Device   map[string]any
}

// Activation builds the CEL variables for an input.
func Activation(in Input) map[string]any {
	p := in.Position
	act := map[string]any{}
	attrs := map[string]any{}
	if p != nil {
		if p.Attributes != nil {
			attrs = p.Attributes
		}
		fields(p, func(k string, v any) { act[k] = v })
	} else {
		for k, t := range positionFieldTypes {
			act[k] = zeroOf(t)
		}
	}
	act["attributes"] = attrs
	dev := in.Device
	if dev == nil {
		dev = map[string]any{}
	}
	act["device"] = dev
	last := map[string]any{}
	if in.Previous != nil {
		for k, v := range in.Previous.Attributes {
			last[k] = v
		}
		fields(in.Previous, func(k string, v any) { last[k] = v })
	}
	act["last"] = last
	return act
}

func zeroOf(t *cel.Type) any {
	switch t {
	case cel.IntType:
		return int64(0)
	case cel.StringType:
		return ""
	case cel.BoolType:
		return false
	case cel.TimestampType:
		return time.Unix(0, 0).UTC()
	}
	return float64(0)
}

func fields(p *contracts.Position, set func(string, any)) {
	addr := ""
	if p.Address != nil {
		addr = *p.Address
	}
	set("id", p.ID)
	set("deviceId", p.DeviceID.String())
	set("protocol", p.Protocol)
	set("serverTime", p.ServerTime.UTC())
	set("deviceTime", p.DeviceTime.UTC())
	set("fixTime", p.FixTime.UTC())
	set("valid", p.Valid)
	set("outdated", p.Outdated)
	set("latitude", p.Latitude)
	set("longitude", p.Longitude)
	set("altitude", p.Altitude)
	set("speed", p.Speed)
	set("course", p.Course)
	set("accuracy", p.Accuracy)
	set("address", addr)
	set("distance", p.Distance)
	set("totalDistance", p.TotalDistance)
}

// Result is one evaluation outcome.
type Result struct {
	// Value is the coerced value; nil means "remove the attribute".
	Value    any
	Cost     uint64
	Duration time.Duration
}

// Errors returned by Eval.
var (
	ErrInputTooLarge = errors.New("input exceeds size limit")
	ErrTimeout       = errors.New("evaluation timed out")
	ErrCostExceeded  = errors.New("evaluation cost limit exceeded")
)

// InputSize returns the JSON size of the attribute inputs.
func InputSize(in Input) int {
	n := 0
	if in.Position != nil {
		b, _ := json.Marshal(in.Position.Attributes)
		n += len(b)
	}
	b, _ := json.Marshal(in.Device)
	n += len(b)
	return n
}

// Eval evaluates prg against act and coerces the output to the declared type.
func (e *Engine) Eval(ctx context.Context, p *Program, act map[string]any) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, e.limits.Timeout)
	defer cancel()
	start := time.Now()
	out, det, err := p.prg.ContextEval(ctx, act)
	res := Result{Duration: time.Since(start)}
	if det != nil && det.ActualCost() != nil {
		res.Cost = *det.ActualCost()
	}
	if err != nil {
		msg := err.Error()
		switch {
		case strings.Contains(msg, "operation interrupted") || ctx.Err() != nil:
			return res, fmt.Errorf("%w after %s", ErrTimeout, e.limits.Timeout)
		case strings.Contains(msg, "actual cost limit exceeded"):
			return res, fmt.Errorf("%w (limit %d)", ErrCostExceeded, e.limits.CostLimit)
		}
		return res, err
	}
	v, err := e.coerce(out, p.Type)
	if err != nil {
		return res, err
	}
	res.Value = v
	return res, nil
}

// coerce converts a CEL value to the declared attribute type:
//
//	number:  int/uint/double → float64; numeric strings parsed; NaN/Inf rejected; bool rejected
//	boolean: bool; strings "true"/"false" (case-insensitive); numbers rejected
//	string:  any value formatted (numbers shortest form, timestamps RFC3339, lists/maps JSON)
//
// null (and an empty optional) yields nil, which removes the attribute
// (upstream semantics).
func (e *Engine) coerce(v ref.Val, typ string) (any, error) {
	if v == nil || v.Type() == types.NullType {
		return nil, nil
	}
	if o, ok := v.(*types.Optional); ok {
		if !o.HasValue() {
			return nil, nil
		}
		v = o.GetValue()
	}
	native := v.Value()
	switch typ {
	case TypeNumber:
		var f float64
		switch x := native.(type) {
		case int64:
			f = float64(x)
		case uint64:
			f = float64(x)
		case float64:
			f = x
		case string:
			pf, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
			if err != nil {
				return nil, fmt.Errorf("cannot convert string %q to number", truncate(x, 40))
			}
			f = pf
		default:
			return nil, fmt.Errorf("cannot convert %s to number", v.Type().TypeName())
		}
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, errors.New("number result is not finite")
		}
		return f, nil
	case TypeBoolean:
		switch x := native.(type) {
		case bool:
			return x, nil
		case string:
			switch strings.ToLower(strings.TrimSpace(x)) {
			case "true":
				return true, nil
			case "false":
				return false, nil
			}
			return nil, fmt.Errorf("cannot convert string %q to boolean", truncate(x, 40))
		}
		return nil, fmt.Errorf("cannot convert %s to boolean", v.Type().TypeName())
	case TypeString:
		s, err := formatValue(v)
		if err != nil {
			return nil, err
		}
		if utf8.RuneCountInString(s) > e.limits.MaxStringResult {
			return nil, fmt.Errorf("string result exceeds %d characters", e.limits.MaxStringResult)
		}
		return s, nil
	}
	return nil, fmt.Errorf("unknown type %q", typ)
}

func formatValue(v ref.Val) (string, error) {
	switch x := v.Value().(type) {
	case string:
		return x, nil
	case bool:
		return strconv.FormatBool(x), nil
	case int64:
		return strconv.FormatInt(x, 10), nil
	case uint64:
		return strconv.FormatUint(x, 10), nil
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), nil
	case time.Time:
		return x.UTC().Format(time.RFC3339Nano), nil
	case time.Duration:
		return x.String(), nil
	}
	switch v.Type() {
	case types.TimestampType:
		if t, ok := v.Value().(time.Time); ok {
			return t.UTC().Format(time.RFC3339Nano), nil
		}
	}
	for _, t := range []reflect.Type{listAnyType, mapAnyType} {
		if nv, err := v.ConvertToNative(t); err == nil {
			if b, err := json.Marshal(nv); err == nil {
				return string(b), nil
			}
		}
	}
	return fmt.Sprint(v.Value()), nil
}

var (
	listAnyType = reflect.TypeOf([]any{})
	mapAnyType  = reflect.TypeOf(map[string]any{})
)

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}

// ApplyResult writes a coerced value to the position: writable position
// fields are set directly; other keys go to attributes; nil removes the
// attribute (port of upstream ComputedAttributesHandler.onPosition).
func ApplyResult(pos *contracts.Position, key string, v any) error {
	if pos.Attributes == nil {
		pos.Attributes = map[string]any{}
	}
	if _, isField := writableFields[key]; isField {
		if v == nil {
			return nil
		}
		switch key {
		case "valid":
			b, ok := v.(bool)
			if !ok {
				return fmt.Errorf("valid requires boolean")
			}
			pos.Valid = b
		case "address":
			s, ok := v.(string)
			if !ok {
				return fmt.Errorf("address requires string")
			}
			pos.Address = &s
		default:
			f, ok := v.(float64)
			if !ok {
				return fmt.Errorf("%s requires number", key)
			}
			switch key {
			case "latitude":
				if f < -90 || f > 90 {
					return fmt.Errorf("latitude out of range")
				}
				pos.Latitude = f
			case "longitude":
				if f < -180 || f > 180 {
					return fmt.Errorf("longitude out of range")
				}
				pos.Longitude = f
			case "altitude":
				pos.Altitude = f
			case "speed":
				if f < 0 {
					return fmt.Errorf("speed must not be negative")
				}
				pos.Speed = f
			case "course":
				pos.Course = f
			case "accuracy":
				pos.Accuracy = f
			}
		}
		return nil
	}
	if v == nil {
		delete(pos.Attributes, key)
		return nil
	}
	pos.Attributes[key] = v
	return nil
}
