package upstream

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"trackcore/internal/protocol/protocoltest"
)

// Pinned upstream reference.
const (
	Tag     = "traccar v6.17.0"
	Commit  = "45ae7321fe56688ca26f2f5b62e6dbb7a4737562"
	License = "Apache-2.0"
)

// Options select the upstream test class to extract.
type Options struct {
	// Root is the pinned traccar checkout.
	Root string
	// TestClass is the JUnit class simple name, e.g. "Gt06ProtocolDecoderTest".
	TestClass string
	// Protocol is the TrackCore protocol ID written into fixtures.
	Protocol string
	// Transport is the default transport ("tcp"). Decoders constructed with
	// a literal `true` argument (upstream `connectionless`) become "udp";
	// HTTP requests make a scenario "http".
	Transport string
	// EncoderUniqueID is the device unique ID used by upstream BaseTest for
	// encoder tests ("123456789012345").
	EncoderUniqueID string
}

// Warning reports a statement the extractor could not translate.
type Warning struct {
	Method string
	Line   int
	Text   string
}

func (w Warning) String() string { return fmt.Sprintf("%s:%d: %s", w.Method, w.Line, w.Text) }

var constRe = regexp.MustCompile(`public\s+static\s+final\s+String\s+([A-Z0-9_]+)\s*=\s*"([^"]*)"\s*;`)

func loadConstants(root string) (map[string]string, error) {
	out := map[string]string{}
	for class, rel := range map[string]string{
		"Position": "src/main/java/org/traccar/model/Position.java",
		"Command":  "src/main/java/org/traccar/model/Command.java",
	} {
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			return nil, err
		}
		for _, m := range constRe.FindAllStringSubmatch(string(b), -1) {
			out[class+"."+m[1]] = m[2]
		}
	}
	return out, nil
}

// TestSource returns the path of an upstream test class.
func TestSource(root, testClass string) string {
	return filepath.Join(root, "src/test/java/org/traccar/protocol", testClass+".java")
}

// Extract parses the upstream test class and returns one fixture per @Test
// method plus warnings for untranslatable statements.
func Extract(o Options) ([]*protocoltest.File, []Warning, error) {
	if o.Transport == "" {
		o.Transport = "tcp"
	}
	if o.EncoderUniqueID == "" {
		o.EncoderUniqueID = "123456789012345"
	}
	consts, err := loadConstants(o.Root)
	if err != nil {
		return nil, nil, err
	}
	srcPath := TestSource(o.Root, o.TestClass)
	src, err := os.ReadFile(srcPath)
	if err != nil {
		return nil, nil, err
	}
	toks, err := lex(string(src))
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", srcPath, err)
	}
	rel := "src/test/java/org/traccar/protocol/" + o.TestClass + ".java"
	var files []*protocoltest.File
	var warns []Warning
	for _, m := range testMethods(toks) {
		x := &extractor{o: o, consts: consts, method: m.name, vars: map[string]any{}}
		f := &protocoltest.File{
			Protocol:  o.Protocol,
			Transport: o.Transport,
			Provenance: protocoltest.Provenance{Kind: protocoltest.KindUpstreamTest, Source: rel, Method: m.name,
				Upstream: Tag, Commit: Commit, License: License},
		}
		x.file = f
		for _, st := range m.stmts {
			if err := x.statement(st); err != nil {
				line := 0
				if len(st) > 0 {
					line = st[0].line
				}
				x.warn(line, err.Error())
			}
		}
		warns = append(warns, x.warns...)
		if len(f.Steps) == 0 {
			continue
		}
		if x.encoder {
			f.Session.UniqueID = o.EncoderUniqueID
			f.Provenance.Notes = "encoder test: session uniqueId from upstream BaseTest mock"
		}
		if x.udp {
			f.Transport = "udp"
		}
		if x.http {
			f.Transport = "http"
		}
		f.FrameCheck = !x.http && !x.udp && !x.encoder && !x.frame
		files = append(files, f)
	}
	return files, warns, nil
}

// FileName returns the canonical fixture file name for an extracted method.
func FileName(testClass, method string) string {
	return "upstream-" + testClass + "-" + method + ".json"
}

type extractor struct {
	o       Options
	consts  map[string]string
	method  string
	file    *protocoltest.File
	vars    map[string]any // decoder/channel/command variables
	warns   []Warning
	encoder bool
	frame   bool
	udp     bool
	http    bool
	pending *protocoltest.Preset
}

func (x *extractor) warn(line int, msg string) {
	x.warns = append(x.warns, Warning{Method: x.method, Line: line, Text: msg})
}

type decoderVar struct {
	class string
	args  []any
}
type channelVar struct{ class string }
type commandVar struct {
	typ   string
	attrs map[string]any
}

type numLit struct {
	text  string
	jtype string // integer|long|float|double
	f     float64
	i     int64
	isInt bool
}

type httpReq struct {
	method  string
	url     string
	headers map[string]string
	body    []byte
}

type checksMode string

type posExp struct{ e protocoltest.PositionExpect }

func (x *extractor) statement(st []token) error {
	p := &parser{toks: st}
	// declarations: [final] [Type|var] name = expr
	if len(st) >= 4 && st[0].kind == tIdent {
		i := 0
		if st[i].text == "final" {
			i++
		}
		if st[i].kind == tIdent && i+2 < len(st) && st[i+1].kind == tIdent && st[i+2].text == "=" {
			name := st[i+1].text
			p.pos = i + 3
			n, err := p.expr()
			if err != nil {
				return err
			}
			v, err := x.eval(n)
			if err != nil {
				return err
			}
			x.vars[name] = v
			switch dv := v.(type) {
			case *decoderVar:
				for _, a := range dv.args {
					if b, ok := a.(bool); ok && b {
						x.udp = true
					}
				}
			case *channelVar:
				if strings.HasSuffix(dv.class, "FrameDecoder") {
					x.frame = true
				}
				if strings.HasSuffix(dv.class, "Encoder") {
					x.encoder = true
				}
			case *commandVar:
				x.encoder = true
			}
			return nil
		}
	}
	n, err := p.expr()
	if err != nil {
		return err
	}
	if p.peek().kind != tEOF {
		if p.is("=") {
			return fmt.Errorf("assignment statements are not supported")
		}
		return fmt.Errorf("trailing tokens after expression")
	}
	if n.kind != nCall {
		return fmt.Errorf("unsupported statement")
	}
	// receiver calls on variables
	if n.recv != nil && n.recv.kind == nName {
		v := x.vars[n.recv.text]
		switch rv := v.(type) {
		case *decoderVar:
			return x.decoderSetter(rv, n)
		case *commandVar:
			return x.commandSetter(rv, n)
		}
		return fmt.Errorf("call on unknown variable %s", n.recv.text)
	}
	switch n.text {
	case "verifyDecode":
		return x.verifyDecode(n)
	case "verifyEncode":
		return x.verifyEncode(n)
	}
	if strings.HasPrefix(n.text, "verify") {
		return fmt.Errorf("unsupported assertion %s", n.text)
	}
	return fmt.Errorf("unsupported call %s", n.text)
}

func (x *extractor) decoderSetter(dv *decoderVar, n *node) error {
	if !strings.HasPrefix(n.text, "set") || len(n.args) != 1 {
		return fmt.Errorf("unsupported decoder call %s", n.text)
	}
	v, err := x.eval(n.args[0])
	if err != nil {
		return err
	}
	preset := &protocoltest.Preset{}
	if n.text == "setModelOverride" {
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("setModelOverride expects a string")
		}
		preset.Model = &s
	} else {
		key := n.text[3:]
		key = strings.ToLower(key[:1]) + key[1:]
		preset.Options = map[string]string{key: scalarString(v)}
	}
	x.pending = mergePreset(x.pending, preset)
	return nil
}

func mergePreset(a, b *protocoltest.Preset) *protocoltest.Preset {
	if a == nil {
		return b
	}
	if b.Model != nil {
		a.Model = b.Model
	}
	for k, v := range b.Options {
		if a.Options == nil {
			a.Options = map[string]string{}
		}
		a.Options[k] = v
	}
	return a
}

func scalarString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case numLit:
		return t.text
	}
	return fmt.Sprint(v)
}

func (x *extractor) commandSetter(cv *commandVar, n *node) error {
	switch n.text {
	case "setDeviceId", "setDescription", "setTextChannel":
		return nil
	case "setType":
		if len(n.args) != 1 {
			return fmt.Errorf("setType arity")
		}
		v, err := x.eval(n.args[0])
		if err != nil {
			return err
		}
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("setType expects string")
		}
		cv.typ = s
		return nil
	case "set":
		if len(n.args) != 2 {
			return fmt.Errorf("set arity")
		}
		k, err := x.eval(n.args[0])
		if err != nil {
			return err
		}
		v, err := x.eval(n.args[1])
		if err != nil {
			return err
		}
		ks, ok := k.(string)
		if !ok {
			return fmt.Errorf("command key must be string")
		}
		cv.attrs[ks] = jsonValue(v)
		return nil
	}
	return fmt.Errorf("unsupported command call %s", n.text)
}

func (x *extractor) verifyDecode(n *node) error {
	if len(n.args) < 2 {
		return fmt.Errorf("verifyDecode arity")
	}
	target, err := x.eval(n.args[0])
	if err != nil {
		return err
	}
	input, err := x.eval(n.args[1])
	if err != nil {
		return err
	}
	step := protocoltest.Step{Line: n.line, Session: x.takePending()}
	switch target.(type) {
	case *channelVar:
		in, ok := input.([]byte)
		if !ok {
			return fmt.Errorf("frame input must be a buffer")
		}
		step.Mode = "frame"
		step.Input = hex.EncodeToString(in)
		frames := []string{}
		for _, a := range n.args[2:] {
			v, err := x.eval(a)
			if err != nil {
				return err
			}
			b, ok := v.([]byte)
			if !ok {
				return fmt.Errorf("expected frame must be a buffer")
			}
			frames = append(frames, hex.EncodeToString(b))
		}
		step.Expect.Frames = &frames
		x.file.Steps = append(x.file.Steps, step)
		return nil
	case *decoderVar:
	default:
		return fmt.Errorf("verifyDecode target is not a decoder or channel")
	}
	switch in := input.(type) {
	case []byte:
		if isPrintableText(in) && x.inputIsText(n.args[1]) {
			step.Text = string(in)
		} else {
			step.Input = hex.EncodeToString(in)
		}
	case *httpReq:
		x.http = true
		step.Mode = "http"
		h := &protocoltest.HTTPRequest{Method: in.method, URL: in.url, Headers: in.headers}
		if isPrintableText(in.body) {
			h.Body = string(in.body)
		} else {
			h.BodyHex = hex.EncodeToString(in.body)
		}
		step.HTTP = h
	case string:
		step.Text = in
	default:
		return fmt.Errorf("unsupported decode input %T", input)
	}
	for _, a := range n.args[2:] {
		v, err := x.eval(a)
		if err != nil {
			return err
		}
		switch e := v.(type) {
		case *posExp:
			step.Expect.Positions = append(step.Expect.Positions, e.e)
		case []*posExp:
			for _, pe := range e {
				step.Expect.Positions = append(step.Expect.Positions, pe.e)
			}
		default:
			return fmt.Errorf("unsupported expectation %T", v)
		}
	}
	if step.Expect.Positions == nil {
		step.Expect.Positions = []protocoltest.PositionExpect{}
	}
	x.file.Steps = append(x.file.Steps, step)
	return nil
}

func (x *extractor) inputIsText(n *node) bool { return n.kind == nCall && n.text == "buffer" }

func (x *extractor) takePending() *protocoltest.Preset {
	p := x.pending
	x.pending = nil
	return p
}

func (x *extractor) verifyEncode(n *node) error {
	if len(n.args) < 3 {
		return fmt.Errorf("verifyEncode arity")
	}
	cmdv, err := x.eval(n.args[1])
	if err != nil {
		return err
	}
	cv, ok := cmdv.(*commandVar)
	if !ok {
		return fmt.Errorf("verifyEncode of raw buffers is not supported")
	}
	if len(n.args) > 3 {
		return fmt.Errorf("multi-message encodings are not supported")
	}
	exp, err := x.eval(n.args[2])
	if err != nil {
		return err
	}
	attrs := map[string]any{}
	for k, v := range cv.attrs {
		attrs[k] = v
	}
	step := protocoltest.Step{Line: n.line, Mode: "encode", Session: x.takePending(),
		Command: &protocoltest.Command{Type: cv.typ, Attributes: attrs}}
	switch e := exp.(type) {
	case []byte:
		h := hex.EncodeToString(e)
		step.Expect.Output = &h
	case string:
		step.Expect.OutputText = &e
	default:
		return fmt.Errorf("unsupported encode expectation %T", exp)
	}
	x.encoder = true
	x.file.Steps = append(x.file.Steps, step)
	return nil
}

func isPrintableText(b []byte) bool {
	for _, c := range b {
		if c < 0x20 && c != '\r' && c != '\n' && c != '\t' {
			return false
		}
		if c >= 0x7f {
			return false
		}
	}
	return true
}

func jsonValue(v any) any {
	switch t := v.(type) {
	case numLit:
		return json.Number(t.canonical())
	}
	return v
}

func (n numLit) canonical() string {
	if n.isInt {
		return strconv.FormatInt(n.i, 10)
	}
	return strconv.FormatFloat(n.f, 'g', -1, 64)
}

// ---------------------------------------------------------------- eval

func (x *extractor) eval(n *node) (any, error) {
	switch n.kind {
	case nString:
		return n.text, nil
	case nBool:
		return n.text == "true", nil
	case nNull:
		return nil, nil
	case nNumber:
		return parseNumber(n.text)
	case nNeg:
		v, err := x.eval(n.l)
		if err != nil {
			return nil, err
		}
		num, ok := v.(numLit)
		if !ok {
			return nil, fmt.Errorf("line %d: negation of non-number", n.line)
		}
		num.f, num.i = -num.f, -num.i
		num.text = "-" + num.text
		return num, nil
	case nName:
		if v, ok := x.vars[n.text]; ok {
			return v, nil
		}
		if v, ok := x.consts[n.text]; ok {
			return v, nil
		}
		switch n.text {
		case "Checks.ALL":
			return checksMode("all"), nil
		case "Checks.ATTRIBUTES":
			return checksMode("attributes"), nil
		case "Checks.NONE":
			return checksMode("none"), nil
		}
		if strings.HasPrefix(n.text, "HttpMethod.") {
			return strings.TrimPrefix(n.text, "HttpMethod."), nil
		}
		return nil, fmt.Errorf("line %d: unresolved reference %s", n.line, n.text)
	case nBinop:
		l, err := x.eval(n.l)
		if err != nil {
			return nil, err
		}
		r, err := x.eval(n.r)
		if err != nil {
			return nil, err
		}
		if n.text == "+" {
			if ls, ok := l.(string); ok {
				return ls + scalarString(r), nil
			}
			if rs, ok := r.(string); ok {
				return scalarString(l) + rs, nil
			}
		}
		ln, lok := l.(numLit)
		rn, rok := r.(numLit)
		if !lok || !rok {
			return nil, fmt.Errorf("line %d: unsupported operands for %s", n.line, n.text)
		}
		return arith(n.text, ln, rn)
	case nNew:
		return x.evalNew(n)
	case nCall:
		return x.evalCall(n)
	}
	return nil, fmt.Errorf("line %d: unsupported expression", n.line)
}

func arith(op string, a, b numLit) (numLit, error) {
	out := numLit{jtype: "double"}
	if a.isInt && b.isInt && op != "/" {
		out.isInt, out.jtype = true, a.jtype
		switch op {
		case "+":
			out.i = a.i + b.i
		case "-":
			out.i = a.i - b.i
		case "*":
			out.i = a.i * b.i
		}
		out.f = float64(out.i)
		out.text = strconv.FormatInt(out.i, 10)
		return out, nil
	}
	switch op {
	case "+":
		out.f = a.f + b.f
	case "-":
		out.f = a.f - b.f
	case "*":
		out.f = a.f * b.f
	case "/":
		if b.f == 0 {
			return out, fmt.Errorf("division by zero")
		}
		out.f = a.f / b.f
	}
	out.text = strconv.FormatFloat(out.f, 'g', -1, 64)
	return out, nil
}

func parseNumber(s string) (numLit, error) {
	t := strings.ReplaceAll(s, "_", "")
	n := numLit{text: t}
	suffix := t[len(t)-1]
	switch suffix {
	case 'l', 'L':
		n.jtype, t = "long", t[:len(t)-1]
	case 'f', 'F':
		if !strings.HasPrefix(strings.ToLower(t), "0x") {
			n.jtype, t = "float", t[:len(t)-1]
		}
	case 'd', 'D':
		if !strings.HasPrefix(strings.ToLower(t), "0x") {
			n.jtype, t = "double", t[:len(t)-1]
		}
	}
	if strings.HasPrefix(strings.ToLower(t), "0x") {
		v, err := strconv.ParseUint(t[2:], 16, 64)
		if err != nil {
			return n, err
		}
		n.i, n.f, n.isInt = int64(v), float64(v), true
		if n.jtype == "" {
			n.jtype = "integer"
		}
		n.text = strconv.FormatInt(n.i, 10)
		return n, nil
	}
	if n.jtype == "" {
		if strings.ContainsAny(t, ".eE") {
			n.jtype = "double"
		} else {
			n.jtype = "integer"
		}
	}
	if n.jtype == "integer" || n.jtype == "long" {
		v, err := strconv.ParseInt(t, 10, 64)
		if err != nil {
			return n, err
		}
		n.i, n.f, n.isInt = v, float64(v), true
		n.text = t
		return n, nil
	}
	v, err := strconv.ParseFloat(t, 64)
	if err != nil {
		return n, err
	}
	n.f = v
	n.text = t
	return n, nil
}

func (x *extractor) evalNew(n *node) (any, error) {
	args := make([]any, 0, len(n.args))
	for _, a := range n.args {
		v, err := x.eval(a)
		if err != nil {
			return nil, err
		}
		args = append(args, v)
	}
	switch {
	case n.text == "Command":
		return &commandVar{attrs: map[string]any{}}, nil
	case n.text == "ReadOnlyHttpHeaders" || n.text == "DefaultHttpHeaders":
		h := map[string]string{}
		kv := args
		if len(kv) > 0 {
			if _, ok := kv[0].(bool); ok {
				kv = kv[1:]
			}
		}
		for i := 0; i+1 < len(kv); i += 2 {
			h[scalarString(kv[i])] = scalarString(kv[i+1])
		}
		return h, nil
	case strings.HasSuffix(n.text, "Decoder") && !strings.HasSuffix(n.text, "FrameDecoder"):
		return &decoderVar{class: n.text, args: args}, nil
	case strings.HasSuffix(n.text, "FrameDecoder") || strings.HasSuffix(n.text, "Encoder"):
		return &channelVar{class: n.text}, nil
	}
	return nil, fmt.Errorf("line %d: unsupported constructor %s", n.line, n.text)
}

func (x *extractor) evalArgs(n *node) ([]any, error) {
	out := make([]any, 0, len(n.args))
	for _, a := range n.args {
		v, err := x.eval(a)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (x *extractor) evalCall(n *node) (any, error) {
	if n.recv != nil {
		recv, err := x.eval(n.recv)
		if err != nil {
			return nil, err
		}
		args, err := x.evalArgs(n)
		if err != nil {
			return nil, err
		}
		return x.chain(n, recv, args)
	}
	args, err := x.evalArgs(n)
	if err != nil {
		return nil, err
	}
	switch n.text {
	case "inject", "channel":
		if len(args) != 1 {
			return nil, fmt.Errorf("line %d: %s arity", n.line, n.text)
		}
		if n.text == "channel" {
			if dv, ok := args[0].(*decoderVar); ok {
				return &channelVar{class: dv.class}, nil
			}
		}
		return args[0], nil
	case "binary":
		var sb strings.Builder
		for _, a := range args {
			s, ok := a.(string)
			if !ok {
				return nil, fmt.Errorf("line %d: binary() expects strings", n.line)
			}
			sb.WriteString(s)
		}
		b, err := hex.DecodeString(strings.Map(dropSpace, sb.String()))
		if err != nil {
			return nil, fmt.Errorf("line %d: binary(): %w", n.line, err)
		}
		return b, nil
	case "buffer":
		var b []byte
		for _, a := range args {
			s, ok := a.(string)
			if !ok {
				return nil, fmt.Errorf("line %d: buffer() expects strings", n.line)
			}
			for _, r := range s { // ISO-8859-1
				b = append(b, byte(r))
			}
		}
		return b, nil
	case "text":
		var sb strings.Builder
		for _, a := range args {
			sb.WriteString(scalarString(a))
		}
		return sb.String(), nil
	case "concatenateBuffers":
		var b []byte
		for _, a := range args {
			bb, ok := a.([]byte)
			if !ok {
				return nil, fmt.Errorf("line %d: concatenateBuffers expects buffers", n.line)
			}
			b = append(b, bb...)
		}
		return b, nil
	case "request":
		return buildReq(n, args)
	case "position":
		pe := &posExp{}
		if len(args) == 1 {
			if c, ok := args[0].(checksMode); ok {
				pe.e.Checks = string(c)
			}
		}
		if pe.e.Checks == "all" {
			pe.e.Checks = ""
		}
		return pe, nil
	case "positions":
		if len(args) < 1 {
			return nil, fmt.Errorf("line %d: positions arity", n.line)
		}
		cnt, ok := args[0].(numLit)
		if !ok || !cnt.isInt || cnt.i < 0 || cnt.i > 10000 {
			return nil, fmt.Errorf("line %d: positions count", n.line)
		}
		mode := ""
		if len(args) > 1 {
			if c, ok := args[1].(checksMode); ok && c != "all" {
				mode = string(c)
			}
		}
		out := make([]*posExp, cnt.i)
		for i := range out {
			out[i] = &posExp{e: protocoltest.PositionExpect{Checks: mode}}
		}
		return out, nil
	case "network":
		return &protocoltest.NetworkExpect{}, nil
	case "cell":
		return &protocoltest.CellExpect{}, nil
	case "wifi":
		return &protocoltest.WifiExpect{}, nil
	}
	return nil, fmt.Errorf("line %d: unsupported function %s", n.line, n.text)
}

func dropSpace(r rune) rune {
	if unicode.IsSpace(r) {
		return -1
	}
	return r
}

func buildReq(n *node, args []any) (any, error) {
	r := &httpReq{method: "GET"}
	switch len(args) {
	case 1:
		r.url = scalarString(args[0])
	case 2, 3, 4:
		r.method = scalarString(args[0])
		r.url = scalarString(args[1])
		for _, a := range args[2:] {
			switch t := a.(type) {
			case map[string]string:
				r.headers = t
			case []byte:
				r.body = t
			default:
				return nil, fmt.Errorf("line %d: unsupported request argument %T", n.line, a)
			}
		}
	default:
		return nil, fmt.Errorf("line %d: request arity", n.line)
	}
	return r, nil
}

func numArg(args []any, i int) (numLit, error) {
	if i >= len(args) {
		return numLit{}, fmt.Errorf("missing argument %d", i)
	}
	n, ok := args[i].(numLit)
	if !ok {
		return numLit{}, fmt.Errorf("argument %d is %T, expected number", i, args[i])
	}
	return n, nil
}

func fptr(v float64) *float64 { return &v }

func (x *extractor) chain(n *node, recv any, args []any) (any, error) {
	switch r := recv.(type) {
	case *posExp:
		e := &r.e
		switch n.text {
		case "location":
			if len(args) != 4 {
				return nil, fmt.Errorf("line %d: location arity", n.line)
			}
			ts, ok := args[0].(string)
			if !ok {
				return nil, fmt.Errorf("line %d: location time", n.line)
			}
			t, err := time.Parse(time.RFC3339Nano, ts)
			if err != nil {
				return nil, fmt.Errorf("line %d: location time: %w", n.line, err)
			}
			s := t.UTC().Format(time.RFC3339Nano)
			e.FixTime = &s
			valid, ok := args[1].(bool)
			if !ok {
				return nil, fmt.Errorf("line %d: location valid", n.line)
			}
			e.Valid = &valid
			lat, err := numArg(args, 2)
			if err != nil {
				return nil, err
			}
			lon, err := numArg(args, 3)
			if err != nil {
				return nil, err
			}
			e.Latitude, e.Longitude = fptr(lat.f), fptr(lon.f)
		case "speed", "course", "altitude", "accuracy":
			v, err := numArg(args, 0)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", n.line, err)
			}
			switch n.text {
			case "speed":
				e.SpeedKnots = fptr(v.f)
			case "course":
				e.Course = fptr(v.f)
			case "altitude":
				e.Altitude = fptr(v.f)
			case "accuracy":
				e.Accuracy = fptr(v.f)
			}
		case "deviceTime":
			ts, ok := args[0].(string)
			if !ok {
				return nil, fmt.Errorf("line %d: deviceTime", n.line)
			}
			t, err := time.Parse(time.RFC3339Nano, ts)
			if err != nil {
				return nil, err
			}
			s := t.UTC().Format(time.RFC3339Nano)
			e.DeviceTime = &s
		case "outdated":
			b, ok := args[0].(bool)
			if !ok {
				return nil, fmt.Errorf("line %d: outdated", n.line)
			}
			e.Outdated = &b
		case "attribute":
			if len(args) != 2 {
				return nil, fmt.Errorf("line %d: attribute arity", n.line)
			}
			k, ok := args[0].(string)
			if !ok {
				return nil, fmt.Errorf("line %d: attribute key", n.line)
			}
			if e.Attributes == nil {
				e.Attributes = map[string]any{}
				e.AttributeTypes = map[string]string{}
			}
			switch v := args[1].(type) {
			case numLit:
				e.Attributes[k] = json.Number(v.canonical())
				e.AttributeTypes[k] = v.jtype
			case string:
				e.Attributes[k] = v
				e.AttributeTypes[k] = "string"
			case bool:
				e.Attributes[k] = v
				e.AttributeTypes[k] = "boolean"
			case nil:
				e.Attributes[k] = nil
			default:
				return nil, fmt.Errorf("line %d: unsupported attribute value %T", n.line, v)
			}
		case "network":
			ne, ok := args[0].(*protocoltest.NetworkExpect)
			if !ok {
				return nil, fmt.Errorf("line %d: network(Network) objects are not supported", n.line)
			}
			e.Network = ne
		default:
			return nil, fmt.Errorf("line %d: unsupported expectation .%s", n.line, n.text)
		}
		return r, nil
	case *protocoltest.NetworkExpect:
		switch n.text {
		case "cell":
			c, ok := args[0].(*protocoltest.CellExpect)
			if !ok {
				return nil, fmt.Errorf("line %d: cell()", n.line)
			}
			r.Cells = append(r.Cells, *c)
		case "wifi":
			w, ok := args[0].(*protocoltest.WifiExpect)
			if !ok {
				return nil, fmt.Errorf("line %d: wifi()", n.line)
			}
			r.Wifi = append(r.Wifi, *w)
		default:
			return nil, fmt.Errorf("line %d: unsupported network .%s", n.line, n.text)
		}
		return r, nil
	case *protocoltest.CellExpect:
		v, err := numArg(args, 0)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", n.line, err)
		}
		iv := int(v.i)
		lv := v.i
		switch n.text {
		case "mcc":
			r.MCC = &iv
		case "mnc":
			r.MNC = &iv
		case "lac":
			r.LAC = &lv
		case "cid":
			r.CID = &lv
		case "signal":
			r.Signal = &iv
		default:
			return nil, fmt.Errorf("line %d: unsupported cell .%s", n.line, n.text)
		}
		return r, nil
	case *protocoltest.WifiExpect:
		switch n.text {
		case "mac":
			s, ok := args[0].(string)
			if !ok {
				return nil, fmt.Errorf("line %d: mac", n.line)
			}
			r.MAC = &s
		case "signal":
			v, err := numArg(args, 0)
			if err != nil {
				return nil, err
			}
			iv := int(v.i)
			r.Signal = &iv
		default:
			return nil, fmt.Errorf("line %d: unsupported wifi .%s", n.line, n.text)
		}
		return r, nil
	case map[string]string:
		if n.text == "add" || n.text == "set" {
			if len(args) == 2 {
				r[scalarString(args[0])] = scalarString(args[1])
				return r, nil
			}
		}
	}
	return nil, fmt.Errorf("line %d: unsupported method .%s on %T", n.line, n.text, recv)
}
