package attributes

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// JEXL → CEL conversion (ADR-006, TC-12-006).
//
// Upstream Traccar v6.17.0 (Apache-2.0, org.traccar.handler.ComputedAttributesProvider
// @45ae7321fe56688ca26f2f5b62e6dbb7a4737562) evaluates Apache Commons JEXL 3
// scripts in strict mode with a sandbox, the `math` namespace bound to
// java.lang.Math, position getters and flattened position attributes as
// variables, optional device attributes and `last*` variables of the
// previous position. This converter handles the expression subset used in
// practice and reports everything else as diagnostics; see JEXL-COMPAT.md.

// Diagnostic severities.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
	SeverityInfo    = "info"
)

// Diagnostic is one conversion finding. Position is the 0-based byte offset
// in the JEXL source.
type Diagnostic struct {
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Position int    `json:"position"`
}

// Conversion is the converter output.
type Conversion struct {
	CEL         string       `json:"cel"`
	Diagnostics []Diagnostic `json:"diagnostics"`
	Supported   bool         `json:"supported"`
}

// MaxJEXLLength bounds converter input.
const MaxJEXLLength = 4096

// ConvertJEXL converts a JEXL expression to CEL source. When check is non-nil
// the converted output is compiled with it and failures become diagnostics.
func ConvertJEXL(src string, check func(string) error) Conversion {
	return ConvertJEXLFor(src, "", check)
}

// ConvertJEXLFor converts the expression of a computed attribute whose target
// is attribute. Upstream speeds are knots and TrackCore's are m/s: speed
// inputs become knots(speed) and a result stored in the speed field is
// wrapped in fromKnots(). Both calls are recognised in the input, so
// converting an already converted expression never scales twice.
func ConvertJEXLFor(src, attribute string, check func(string) error) Conversion {
	c := &converter{src: src}
	conv := Conversion{Diagnostics: []Diagnostic{}}
	if strings.TrimSpace(src) == "" {
		conv.Diagnostics = append(conv.Diagnostics, Diagnostic{SeverityError, "expression is empty", 0})
		return conv
	}
	if len(src) > MaxJEXLLength {
		conv.Diagnostics = append(conv.Diagnostics, Diagnostic{SeverityError, fmt.Sprintf("expression exceeds %d bytes", MaxJEXLLength), 0})
		return conv
	}
	toks, err := lexJEXL(src)
	if err != nil {
		conv.Diagnostics = append(conv.Diagnostics, *err)
		return conv
	}
	p := &jparser{toks: toks}
	node, perr := p.parseProgram()
	if perr != nil {
		conv.Diagnostics = append(conv.Diagnostics, *perr)
		return conv
	}
	out := c.emit(node)
	conv.Diagnostics = append(conv.Diagnostics, c.diags...)
	if c.hasError() {
		return conv
	}
	if call, ok := node.(*jCall); attribute == "speed" && !(ok && call.ns == "" && call.name == "fromKnots") {
		out.code = "fromKnots(" + out.code + ")"
		conv.Diagnostics = append(conv.Diagnostics, Diagnostic{SeverityInfo, "the result is converted from knots to m/s with fromKnots()", 0})
	}
	conv.CEL = out.code
	if check != nil {
		if err := check(out.code); err != nil {
			conv.Diagnostics = append(conv.Diagnostics, Diagnostic{SeverityError, "converted expression failed CEL check: " + err.Error(), 0})
			conv.CEL = ""
			return conv
		}
	}
	conv.Supported = true
	return conv
}

// ---------------------------------------------------------------- lexer

type tokKind int

const (
	tEOF tokKind = iota
	tNum
	tStr
	tIdent
	tOp
)

type token struct {
	kind tokKind
	text string // operator text, identifier, raw number, decoded string
	pos  int
}

var jexlOps = []string{
	">>>=", "<<=", ">>=", ">>>", "...",
	"=~", "!~", "=^", "!^", "=$", "!$", "==", "!=", "<=", ">=", "&&", "||", "<<", ">>", "?:", "??", "?.", "->",
	"+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "++", "--",
	"?", ":", "(", ")", "[", "]", "{", "}", ",", ".", ";", "=", "<", ">", "+", "-", "*", "/", "%", "!", "~", "&", "|", "^", "@", "#",
}

func lexJEXL(src string) ([]token, *Diagnostic) {
	var out []token
	i := 0
	for i < len(src) {
		r, n := utf8.DecodeRuneInString(src[i:])
		switch {
		case unicode.IsSpace(r):
			i += n
		case r == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case r == '#' && i+1 < len(src) && src[i+1] == '#':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case r == '/' && i+1 < len(src) && src[i+1] == '*':
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return nil, &Diagnostic{SeverityError, "unterminated comment", i}
			}
			i += end + 4
		case r >= '0' && r <= '9' || (r == '.' && i+1 < len(src) && src[i+1] >= '0' && src[i+1] <= '9'):
			start := i
			if r == '0' && i+1 < len(src) && (src[i+1] == 'x' || src[i+1] == 'X') {
				i += 2
				for i < len(src) && isHex(src[i]) {
					i++
				}
			} else {
				for i < len(src) && (src[i] >= '0' && src[i] <= '9' || src[i] == '.') {
					if src[i] == '.' && (i+1 >= len(src) || src[i+1] < '0' || src[i+1] > '9') {
						break
					}
					i++
				}
				if i < len(src) && (src[i] == 'e' || src[i] == 'E') {
					j := i + 1
					if j < len(src) && (src[j] == '+' || src[j] == '-') {
						j++
					}
					if j < len(src) && src[j] >= '0' && src[j] <= '9' {
						i = j
						for i < len(src) && src[i] >= '0' && src[i] <= '9' {
							i++
						}
					}
				}
			}
			if i < len(src) && strings.ContainsRune("lLdDfFbBhH", rune(src[i])) {
				i++
			}
			out = append(out, token{tNum, src[start:i], start})
		case r == '\'' || r == '"' || r == '`':
			start := i
			quote := src[i]
			i++
			var b strings.Builder
			closed := false
			for i < len(src) {
				ch := src[i]
				if ch == '\\' && i+1 < len(src) {
					switch src[i+1] {
					case 'n':
						b.WriteByte('\n')
					case 't':
						b.WriteByte('\t')
					case 'r':
						b.WriteByte('\r')
					case 'b':
						b.WriteByte('\b')
					case 'f':
						b.WriteByte('\f')
					case 'u':
						if i+5 < len(src) {
							if v, err := strconv.ParseUint(src[i+2:i+6], 16, 32); err == nil {
								b.WriteRune(rune(v))
								i += 6
								continue
							}
						}
						return nil, &Diagnostic{SeverityError, "invalid unicode escape", i}
					default:
						b.WriteByte(src[i+1])
					}
					i += 2
					continue
				}
				if ch == quote {
					closed = true
					i++
					break
				}
				b.WriteByte(ch)
				i++
			}
			if !closed {
				return nil, &Diagnostic{SeverityError, "unterminated string literal", start}
			}
			if quote == '`' {
				return nil, &Diagnostic{SeverityError, "template strings (`...`) are not supported", start}
			}
			out = append(out, token{tStr, b.String(), start})
		case r == '_' || r == '$' || unicode.IsLetter(r):
			start := i
			for i < len(src) {
				r2, n2 := utf8.DecodeRuneInString(src[i:])
				if r2 == '_' || r2 == '$' || unicode.IsLetter(r2) || unicode.IsDigit(r2) {
					i += n2
					continue
				}
				break
			}
			out = append(out, token{tIdent, src[start:i], start})
		default:
			matched := false
			for _, op := range jexlOps {
				if strings.HasPrefix(src[i:], op) {
					out = append(out, token{tOp, op, i})
					i += len(op)
					matched = true
					break
				}
			}
			if !matched {
				return nil, &Diagnostic{SeverityError, fmt.Sprintf("unexpected character %q", r), i}
			}
		}
	}
	out = append(out, token{tEOF, "", len(src)})
	return out, nil
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// ---------------------------------------------------------------- AST

type jnode interface{ pos() int }

type (
	jLit struct {
		at   int
		kind string // num|str|bool|null
		text string // normalised: number text, decoded string, true/false
	}
	jIdent struct {
		at   int
		name string
	}
	jUnary struct {
		at int
		op string
		x  jnode
	}
	jBinary struct {
		at   int
		op   string
		l, r jnode
	}
	jTernary struct {
		at      int
		c, a, b jnode
	}
	jCall struct { // ns:fn(args) or fn(args)
		at   int
		ns   string
		name string
		args []jnode
	}
	jMethod struct {
		at   int
		recv jnode
		name string
		args []jnode
	}
	jMember struct {
		at       int
		x        jnode
		name     string
		nullSafe bool
	}
	jIndex struct {
		at     int
		x, idx jnode
	}
	jList struct {
		at    int
		elems []jnode
	}
	jMap struct {
		at   int
		keys []jnode
		vals []jnode
	}
)

func (n *jLit) pos() int     { return n.at }
func (n *jIdent) pos() int   { return n.at }
func (n *jUnary) pos() int   { return n.at }
func (n *jBinary) pos() int  { return n.at }
func (n *jTernary) pos() int { return n.at }
func (n *jCall) pos() int    { return n.at }
func (n *jMethod) pos() int  { return n.at }
func (n *jMember) pos() int  { return n.at }
func (n *jIndex) pos() int   { return n.at }
func (n *jList) pos() int    { return n.at }
func (n *jMap) pos() int     { return n.at }

// ---------------------------------------------------------------- parser

type jparser struct {
	toks  []token
	i     int
	depth int
}

func (p *jparser) peek() token { return p.toks[p.i] }
func (p *jparser) next() token {
	t := p.toks[p.i]
	if p.i < len(p.toks)-1 {
		p.i++
	}
	return t
}

func (p *jparser) isOp(s string) bool { t := p.peek(); return t.kind == tOp && t.text == s }
func (p *jparser) isWord(s string) bool {
	t := p.peek()
	return t.kind == tIdent && t.text == s
}

func perr(at int, format string, args ...any) *Diagnostic {
	return &Diagnostic{SeverityError, fmt.Sprintf(format, args...), at}
}

var unsupportedKeywords = map[string]string{
	"var":      "local variables are not supported; inline the value",
	"let":      "local variables are not supported; inline the value",
	"const":    "local variables are not supported; inline the value",
	"for":      "loops are not supported; use CEL macros (all/exists/map/filter) manually",
	"while":    "loops are not supported; use CEL macros (all/exists/map/filter) manually",
	"do":       "loops are not supported; use CEL macros (all/exists/map/filter) manually",
	"if":       "if statements are not supported; use the ternary operator",
	"else":     "if statements are not supported; use the ternary operator",
	"return":   "return statements are not supported; the expression value is the result",
	"function": "function definitions (lambdas) are not supported",
	"new":      "object creation (new) is not supported",
	"break":    "loops are not supported",
	"continue": "loops are not supported",
	"switch":   "switch statements are not supported; use nested ternaries",
	"try":      "try/catch is not supported",
	"throw":    "throw is not supported",
}

func (p *jparser) parseProgram() (jnode, *Diagnostic) {
	n, err := p.parseExpr(0)
	if err != nil {
		return nil, err
	}
	for p.isOp(";") {
		p.next()
		if p.peek().kind == tEOF {
			break
		}
		return nil, perr(p.peek().pos, "multiple statements are not supported; only a single expression can be converted")
	}
	if t := p.peek(); t.kind != tEOF {
		if t.kind == tOp {
			if msg, ok := opUnsupported(t.text); ok {
				return nil, perr(t.pos, "%s", msg)
			}
		}
		return nil, perr(t.pos, "unexpected %q", t.text)
	}
	return n, nil
}

func opUnsupported(op string) (string, bool) {
	switch op {
	case "=", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "<<=", ">>=", ">>>=":
		return "assignments are not supported", true
	case "++", "--":
		return "increment/decrement operators are not supported", true
	case "->":
		return "lambdas are not supported", true
	case "...":
		return "range/spread operators are not supported", true
	case "@", "#":
		return "annotations / pragmas are not supported", true
	}
	return "", false
}

// binding powers (higher binds tighter), following JEXL 3 operator precedence.
func infixPower(t token) (string, int, bool) {
	if t.kind == tIdent {
		switch t.text {
		case "or":
			return "||", 3, true
		case "and":
			return "&&", 4, true
		case "eq":
			return "==", 8, true
		case "ne":
			return "!=", 8, true
		case "lt":
			return "<", 9, true
		case "le":
			return "<=", 9, true
		case "gt":
			return ">", 9, true
		case "ge":
			return ">=", 9, true
		case "div":
			return "/", 12, true
		case "mod":
			return "%", 12, true
		}
		return "", 0, false
	}
	if t.kind != tOp {
		return "", 0, false
	}
	switch t.text {
	case "?", "?:":
		return t.text, 1, true
	case "??":
		return "??", 2, true
	case "||":
		return "||", 3, true
	case "&&":
		return "&&", 4, true
	case "|":
		return "|", 5, true
	case "^":
		return "^", 6, true
	case "&":
		return "&", 7, true
	case "==", "!=", "=~", "!~", "=^", "!^", "=$", "!$":
		return t.text, 8, true
	case "<", "<=", ">", ">=":
		return t.text, 9, true
	case "<<", ">>", ">>>":
		return t.text, 10, true
	case "+", "-":
		return t.text, 11, true
	case "*", "/", "%":
		return t.text, 12, true
	}
	return "", 0, false
}

func (p *jparser) parseExpr(minPower int) (jnode, *Diagnostic) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > 64 {
		return nil, perr(p.peek().pos, "expression nesting too deep")
	}
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for {
		t := p.peek()
		op, power, ok := infixPower(t)
		if !ok || power < minPower {
			if t.kind == tOp {
				if msg, bad := opUnsupported(t.text); bad {
					return nil, perr(t.pos, "%s", msg)
				}
			}
			return left, nil
		}
		p.next()
		switch op {
		case "?":
			a, err := p.parseExpr(1)
			if err != nil {
				return nil, err
			}
			if !p.isOp(":") {
				return nil, perr(p.peek().pos, "expected ':' in ternary expression")
			}
			p.next()
			b, err := p.parseExpr(1) // right associative
			if err != nil {
				return nil, err
			}
			left = &jTernary{t.pos, left, a, b}
		case "?:", "??":
			r, err := p.parseExpr(power) // right associative
			if err != nil {
				return nil, err
			}
			left = &jBinary{t.pos, op, left, r}
		default:
			r, err := p.parseExpr(power + 1)
			if err != nil {
				return nil, err
			}
			left = &jBinary{t.pos, op, left, r}
		}
	}
}

func (p *jparser) parseUnary() (jnode, *Diagnostic) {
	t := p.peek()
	if t.kind == tOp && (t.text == "!" || t.text == "-" || t.text == "~" || t.text == "+") {
		p.next()
		x, err := p.parseUnaryOperand()
		if err != nil {
			return nil, err
		}
		if t.text == "+" {
			return x, nil
		}
		return &jUnary{t.pos, t.text, x}, nil
	}
	if t.kind == tIdent && t.text == "not" {
		p.next()
		x, err := p.parseUnaryOperand()
		if err != nil {
			return nil, err
		}
		return &jUnary{t.pos, "!", x}, nil
	}
	if t.kind == tIdent && (t.text == "empty" || t.text == "size") && !(p.toks[p.i+1].kind == tOp && p.toks[p.i+1].text == "(") {
		// JEXL operator form: `empty x`, `size x`
		p.next()
		x, err := p.parseUnaryOperand()
		if err != nil {
			return nil, err
		}
		return &jCall{t.pos, "", t.text, []jnode{x}}, nil
	}
	return p.parsePostfix()
}

func (p *jparser) parseUnaryOperand() (jnode, *Diagnostic) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > 64 {
		return nil, perr(p.peek().pos, "expression nesting too deep")
	}
	return p.parseUnary()
}

func (p *jparser) parsePostfix() (jnode, *Diagnostic) {
	x, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	for {
		t := p.peek()
		switch {
		case t.kind == tOp && (t.text == "." || t.text == "?."):
			p.next()
			name := p.next()
			if name.kind != tIdent && name.kind != tNum {
				return nil, perr(name.pos, "expected property name after %q", t.text)
			}
			if p.isOp("(") {
				args, err := p.parseArgs()
				if err != nil {
					return nil, err
				}
				if t.text == "?." {
					return nil, perr(t.pos, "null-safe method calls (?.) are not supported")
				}
				x = &jMethod{t.pos, x, name.text, args}
			} else {
				x = &jMember{t.pos, x, name.text, t.text == "?."}
			}
		case t.kind == tOp && t.text == "[":
			p.next()
			idx, err := p.parseExpr(0)
			if err != nil {
				return nil, err
			}
			if !p.isOp("]") {
				return nil, perr(p.peek().pos, "expected ']'")
			}
			p.next()
			x = &jIndex{t.pos, x, idx}
		default:
			return x, nil
		}
	}
}

func (p *jparser) parseArgs() ([]jnode, *Diagnostic) {
	p.next() // (
	var args []jnode
	if p.isOp(")") {
		p.next()
		return args, nil
	}
	for {
		a, err := p.parseExpr(0)
		if err != nil {
			return nil, err
		}
		args = append(args, a)
		if p.isOp(",") {
			p.next()
			continue
		}
		if p.isOp(")") {
			p.next()
			return args, nil
		}
		return nil, perr(p.peek().pos, "expected ',' or ')' in argument list")
	}
}

func (p *jparser) parsePrimary() (jnode, *Diagnostic) {
	t := p.next()
	switch t.kind {
	case tNum:
		return &jLit{t.pos, "num", t.text}, nil
	case tStr:
		return &jLit{t.pos, "str", t.text}, nil
	case tIdent:
		if msg, bad := unsupportedKeywords[t.text]; bad {
			return nil, perr(t.pos, "%s", msg)
		}
		switch t.text {
		case "true", "false":
			return &jLit{t.pos, "bool", t.text}, nil
		case "null":
			return &jLit{t.pos, "null", "null"}, nil
		case "NaN":
			return nil, perr(t.pos, "NaN literal is not supported")
		}
		// namespace call ns:fn(...)
		if p.isOp(":") && p.toks[p.i+1].kind == tIdent && p.toks[p.i+2].kind == tOp && p.toks[p.i+2].text == "(" {
			p.next()
			fn := p.next()
			args, err := p.parseArgs()
			if err != nil {
				return nil, err
			}
			return &jCall{t.pos, t.text, fn.text, args}, nil
		}
		if p.isOp("(") {
			args, err := p.parseArgs()
			if err != nil {
				return nil, err
			}
			return &jCall{t.pos, "", t.text, args}, nil
		}
		return &jIdent{t.pos, t.text}, nil
	case tOp:
		switch t.text {
		case "(":
			x, err := p.parseExpr(0)
			if err != nil {
				return nil, err
			}
			if !p.isOp(")") {
				return nil, perr(p.peek().pos, "expected ')'")
			}
			p.next()
			return x, nil
		case "[":
			l := &jList{at: t.pos}
			if p.isOp("]") {
				p.next()
				return l, nil
			}
			for {
				e, err := p.parseExpr(0)
				if err != nil {
					return nil, err
				}
				l.elems = append(l.elems, e)
				if p.isOp(",") {
					p.next()
					continue
				}
				if p.isOp("]") {
					p.next()
					return l, nil
				}
				if p.isOp("...") {
					return nil, perr(p.peek().pos, "range/spread operators are not supported")
				}
				return nil, perr(p.peek().pos, "expected ',' or ']' in array literal")
			}
		case "{":
			m := &jMap{at: t.pos}
			if p.isOp("}") {
				p.next()
				return m, nil
			}
			for {
				k, err := p.parseExpr(2) // below ternary so ':' separates
				if err != nil {
					return nil, err
				}
				if !p.isOp(":") {
					return nil, perr(p.peek().pos, "set literals and blocks are not supported (expected ':' in map literal)")
				}
				p.next()
				v, err := p.parseExpr(0)
				if err != nil {
					return nil, err
				}
				m.keys = append(m.keys, k)
				m.vals = append(m.vals, v)
				if p.isOp(",") {
					p.next()
					continue
				}
				if p.isOp("}") {
					p.next()
					return m, nil
				}
				return nil, perr(p.peek().pos, "expected ',' or '}' in map literal")
			}
		}
		if msg, bad := opUnsupported(t.text); bad {
			return nil, perr(t.pos, "%s", msg)
		}
		return nil, perr(t.pos, "unexpected %q", t.text)
	case tEOF:
		return nil, perr(t.pos, "unexpected end of expression")
	}
	return nil, perr(t.pos, "unexpected token")
}

// ---------------------------------------------------------------- emitter

// value kinds tracked by the emitter
const (
	kNum  = "num"
	kStr  = "str"
	kBool = "bool"
	kNull = "null"
	kDyn  = "dyn"
	kTime = "time"
	kList = "list"
	kMap  = "map"
)

type emitted struct {
	code string
	kind string
	// path is set for map lookups (attributes.x / last.x) that support has().
	path string
	// field is set for position field references.
	field string
}

type converter struct {
	src         string
	diags       []Diagnostic
	warnedSpeed bool
	// rawSpeed is set inside knots(...), whose argument is already m/s.
	rawSpeed bool
}

// speedRef converts a reference to a stored speed (m/s) to upstream knots.
func (c *converter) speedRef(at int, code string) string {
	if c.rawSpeed {
		return code
	}
	if !c.warnedSpeed {
		c.warnedSpeed = true
		c.diags = append(c.diags, Diagnostic{SeverityInfo, "speed is stored in m/s; converted with knots() to keep the upstream values in knots", at})
	}
	return "knots(" + code + ")"
}

func (c *converter) errorf(at int, format string, args ...any) {
	c.diags = append(c.diags, Diagnostic{SeverityError, fmt.Sprintf(format, args...), at})
}

func (c *converter) warnf(at int, format string, args ...any) {
	c.diags = append(c.diags, Diagnostic{SeverityWarning, fmt.Sprintf(format, args...), at})
}

func (c *converter) hasError() bool {
	for _, d := range c.diags {
		if d.Severity == SeverityError {
			return true
		}
	}
	return false
}

var celIdent = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

var celReserved = map[string]bool{"true": true, "false": true, "null": true, "in": true, "as": true, "break": true,
	"const": true, "continue": true, "else": true, "for": true, "function": true, "if": true, "import": true,
	"let": true, "loop": true, "package": true, "namespace": true, "return": true, "var": true, "void": true, "while": true}

func mapRef(m, key string) string {
	if celIdent.MatchString(key) && !celReserved[key] {
		return m + "." + key
	}
	return m + "[" + celString(key) + "]"
}

func celString(s string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '\'':
			b.WriteString(`\'`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('\'')
	return b.String()
}

func fieldKind(name string) (string, bool) {
	t, ok := positionFieldTypes[name]
	if !ok {
		return "", false
	}
	switch t.String() {
	case "string":
		return kStr, true
	case "bool":
		return kBool, true
	case "google.protobuf.Timestamp":
		return kTime, true
	case "int":
		return kNum, true // emitted as double(id)
	}
	return kNum, true
}

func (c *converter) numLiteral(at int, raw string) string {
	s := strings.TrimRight(raw, "lLdDfFbBhH")
	if strings.HasPrefix(raw, "0x") || strings.HasPrefix(raw, "0X") {
		s = strings.TrimRight(raw, "lL")
		v, err := strconv.ParseUint(s[2:], 16, 64)
		if err != nil {
			c.errorf(at, "invalid hexadecimal literal %s", raw)
			return "0.0"
		}
		s = strconv.FormatUint(v, 10)
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		c.errorf(at, "invalid number literal %s", raw)
		return "0.0"
	}
	out := strconv.FormatFloat(f, 'g', -1, 64)
	if !strings.ContainsAny(out, ".eEn") { // ensure CEL double literal
		out += ".0"
	}
	return out
}

func isIntLiteral(n jnode) bool {
	l, ok := n.(*jLit)
	if !ok || l.kind != kNum {
		return false
	}
	s := strings.TrimRight(l.text, "lL")
	return !strings.ContainsAny(s, ".eEdDfF") || strings.HasPrefix(s, "0x")
}

func (c *converter) emit(n jnode) emitted {
	switch x := n.(type) {
	case *jLit:
		switch x.kind {
		case kNum:
			return emitted{code: c.numLiteral(x.at, x.text), kind: kNum}
		case kStr:
			return emitted{code: celString(x.text), kind: kStr}
		case kBool:
			return emitted{code: x.text, kind: kBool}
		}
		return emitted{code: "null", kind: kNull}
	case *jIdent:
		return c.emitIdent(x)
	case *jUnary:
		v := c.emit(x.x)
		switch x.op {
		case "!":
			return emitted{code: "!" + paren(v.code), kind: kBool}
		case "-":
			return emitted{code: "-" + paren(v.code), kind: kNum}
		case "~":
			c.warnf(x.at, "bitwise not converted with integer truncation: math.bitNot(int(x))")
			return emitted{code: "double(math.bitNot(int(" + v.code + ")))", kind: kNum}
		}
	case *jTernary:
		cond := c.emit(x.c)
		a := c.emit(x.a)
		b := c.emit(x.b)
		cc := c.truthy(x.c.pos(), cond)
		if _, bare := x.c.(*jIdent); bare && cond.path != "" {
			// JEXL protects a bare variable used as ternary condition: an
			// undefined attribute selects the else branch instead of failing
			// (verified against Traccar 6.17.0, tests/compat EVAL exchanges).
			cc = "has(" + cond.path + ") && " + paren(cc)
		}
		kind := a.kind
		if a.kind != b.kind {
			kind = kDyn
		}
		return emitted{code: paren(cc) + " ? " + paren(a.code) + " : " + paren(b.code), kind: kind}
	case *jBinary:
		return c.emitBinary(x)
	case *jCall:
		return c.emitCall(x)
	case *jMethod:
		return c.emitMethod(x)
	case *jMember:
		if id, ok := x.x.(*jIdent); ok && c.rawSpeed && id.name == "last" && x.name == "speed" && !x.nullSafe {
			return emitted{code: "last.speed", kind: kDyn, path: "last.speed"}
		}
		v := c.emit(x.x)
		if x.nullSafe {
			c.errorf(x.at, "null-safe navigation (?.) is not supported")
		}
		if v.path == "" {
			c.errorf(x.at, "property access .%s is only supported on attribute values", x.name)
			return emitted{code: v.code, kind: kDyn}
		}
		p := mapRef(v.path, x.name)
		c.warnf(x.at, "nested property access converted to map lookup %s", p)
		return emitted{code: p, kind: kDyn, path: p}
	case *jIndex:
		v := c.emit(x.x)
		idx := c.emit(x.idx)
		code := v.code + "[" + idx.code + "]"
		if idx.kind == kNum {
			code = v.code + "[int(" + idx.code + ")]"
		}
		return emitted{code: code, kind: kDyn}
	case *jList:
		parts := make([]string, len(x.elems))
		for i, e := range x.elems {
			parts[i] = c.emit(e).code
		}
		return emitted{code: "[" + strings.Join(parts, ", ") + "]", kind: kList}
	case *jMap:
		parts := make([]string, len(x.keys))
		for i := range x.keys {
			parts[i] = c.emit(x.keys[i]).code + ": " + c.emit(x.vals[i]).code
		}
		return emitted{code: "{" + strings.Join(parts, ", ") + "}", kind: kMap}
	}
	c.errorf(n.pos(), "unsupported construct")
	return emitted{code: "null", kind: kDyn}
}

func paren(s string) string {
	if celIdent.MatchString(s) || isSimpleRef(s) {
		return s
	}
	return "(" + s + ")"
}

var simpleRef = regexp.MustCompile(`^knots\([A-Za-z.]+\)$|^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*|\['(?:[^'\\]|\\.)*'\])*$|^-?[0-9.]+(e[+-]?[0-9]+)?$|^'(?:[^'\\]|\\.)*'$`)

func isSimpleRef(s string) bool { return simpleRef.MatchString(s) }

func (c *converter) emitIdent(x *jIdent) emitted {
	if k, ok := fieldKind(x.name); ok {
		code := x.name
		switch x.name {
		case "id":
			code = "double(id)"
		case "speed":
			code = c.speedRef(x.at, code)
		}
		return emitted{code: code, kind: k, field: x.name}
	}
	if len(x.name) > 4 && strings.HasPrefix(x.name, "last") {
		r, _ := utf8.DecodeRuneInString(x.name[4:])
		if unicode.IsUpper(r) {
			key := string(unicode.ToLower(r)) + x.name[4+utf8.RuneLen(r):]
			p := mapRef("last", key)
			if key == "speed" {
				return emitted{code: c.speedRef(x.at, p), kind: kNum, path: p}
			}
			return emitted{code: p, kind: kDyn, path: p}
		}
	}
	p := mapRef("attributes", x.name)
	return emitted{code: p, kind: kDyn, path: p}
}

// truthy converts a JEXL condition to a CEL boolean expression.
func (c *converter) truthy(at int, v emitted) string {
	switch v.kind {
	case kBool, kDyn:
		return v.code
	case kNum:
		c.warnf(at, "numeric condition converted to comparison with zero")
		return paren(v.code) + " != 0.0"
	case kStr:
		c.warnf(at, "string condition converted to non-empty check")
		return "size(" + v.code + ") > 0"
	}
	c.errorf(at, "condition of type %s cannot be converted", v.kind)
	return v.code
}

func (c *converter) nullCheck(at int, v emitted, isNull bool) emitted {
	switch {
	case v.path != "":
		if isNull {
			return emitted{code: "!has(" + v.path + ")", kind: kBool}
		}
		return emitted{code: "has(" + v.path + ")", kind: kBool}
	case v.field == "address":
		if isNull {
			return emitted{code: "address == ''", kind: kBool}
		}
		return emitted{code: "address != ''", kind: kBool}
	case v.field != "":
		c.warnf(at, "position field %s is never null in TrackCore; comparison is constant", v.field)
		return emitted{code: strconv.FormatBool(!isNull), kind: kBool}
	case v.kind == kNull:
		return emitted{code: strconv.FormatBool(isNull), kind: kBool}
	}
	op := "=="
	if !isNull {
		op = "!="
	}
	return emitted{code: paren(v.code) + " " + op + " null", kind: kBool}
}

func (c *converter) emitBinary(x *jBinary) emitted {
	// null comparisons first (operand order independent)
	if x.op == "==" || x.op == "!=" {
		ll, lok := x.l.(*jLit)
		rl, rok := x.r.(*jLit)
		if rok && rl.kind == kNull {
			return c.nullCheck(x.at, c.emit(x.l), x.op == "==")
		}
		if lok && ll.kind == kNull {
			return c.nullCheck(x.at, c.emit(x.r), x.op == "==")
		}
	}
	l := c.emit(x.l)
	r := c.emit(x.r)
	switch x.op {
	case "||", "&&":
		return emitted{code: paren(c.truthy(x.l.pos(), l)) + " " + x.op + " " + paren(c.truthy(x.r.pos(), r)), kind: kBool}
	case "==", "!=", "<", "<=", ">", ">=":
		return emitted{code: paren(l.code) + " " + x.op + " " + paren(r.code), kind: kBool}
	case "+":
		if l.kind == kStr || r.kind == kStr {
			ls, rs := l.code, r.code
			if l.kind != kStr {
				ls = "string(" + l.code + ")"
				c.warnf(x.at, "string concatenation: non-string operand wrapped in string()")
			}
			if r.kind != kStr {
				rs = "string(" + r.code + ")"
				c.warnf(x.at, "string concatenation: non-string operand wrapped in string()")
			}
			return emitted{code: paren(ls) + " + " + paren(rs), kind: kStr}
		}
		return emitted{code: paren(l.code) + " + " + paren(r.code), kind: kNum}
	case "-", "*":
		return emitted{code: paren(l.code) + " " + x.op + " " + paren(r.code), kind: kNum}
	case "/":
		if isIntLiteral(x.l) && isIntLiteral(x.r) {
			c.warnf(x.at, "integer division of literals becomes floating point division in CEL")
		} else {
			c.diags = append(c.diags, Diagnostic{SeverityInfo, "division is floating point in TrackCore (attribute numbers are JSON doubles); upstream integer operands used integer division", x.at})
		}
		return emitted{code: paren(l.code) + " / " + paren(r.code), kind: kNum}
	case "%":
		c.warnf(x.at, "modulo converted with integer truncation: int(a) %% int(b)")
		return emitted{code: "double(int(" + l.code + ") % int(" + r.code + "))", kind: kNum}
	case "&", "|", "^", "<<", ">>":
		fn := map[string]string{"&": "math.bitAnd", "|": "math.bitOr", "^": "math.bitXor", "<<": "math.bitShiftLeft", ">>": "math.bitShiftRight"}[x.op]
		c.warnf(x.at, "bitwise operator %s converted with integer truncation: %s(int(a), int(b))", x.op, fn)
		return emitted{code: "double(" + fn + "(int(" + l.code + "), int(" + r.code + ")))", kind: kNum}
	case ">>>":
		c.errorf(x.at, "unsigned right shift (>>>) is not supported")
		return emitted{code: "0.0", kind: kNum}
	case "=~", "!~":
		neg := x.op == "!~"
		var code string
		switch {
		case r.kind == kList:
			code = paren(l.code) + " in " + r.code
		case x.r != nil && isStrLit(x.r):
			lit := x.r.(*jLit)
			c.warnf(x.at, "regular expression match converted to RE2 (CEL matches); Java-only regex features are not available")
			if _, err := regexp.Compile(lit.text); err != nil {
				c.errorf(x.r.pos(), "regular expression is not valid RE2: %v", err)
			}
			code = "string(" + l.code + ").matches(" + celString("^(?:"+lit.text+")$") + ")"
		default:
			c.errorf(x.at, "%s is only supported with an array literal or a string literal pattern", x.op)
			return emitted{code: "false", kind: kBool}
		}
		if neg {
			code = "!(" + code + ")"
		}
		return emitted{code: code, kind: kBool}
	case "=^", "!^", "=$", "!$":
		fn := "startsWith"
		if x.op[1] == '$' {
			fn = "endsWith"
		}
		code := "string(" + l.code + ")." + fn + "(" + c.asString(x.r.pos(), r) + ")"
		if x.op[0] == '!' {
			code = "!" + code
		}
		return emitted{code: code, kind: kBool}
	case "?:":
		if l.path != "" {
			c.warnf(x.at, "elvis operator converted to presence check; JEXL also treats false/0/empty values as missing")
			return emitted{code: "has(" + l.path + ") ? " + l.code + " : " + paren(r.code), kind: kDyn}
		}
		c.warnf(x.at, "elvis operator on a non-attribute value always yields the left operand")
		return l
	case "??":
		if l.path != "" {
			return emitted{code: "has(" + l.path + ") ? " + l.code + " : " + paren(r.code), kind: kDyn}
		}
		return l
	}
	c.errorf(x.at, "operator %s is not supported", x.op)
	return emitted{code: "null", kind: kDyn}
}

func isStrLit(n jnode) bool { l, ok := n.(*jLit); return ok && l.kind == kStr }

func (c *converter) asString(at int, v emitted) string {
	if v.kind == kStr {
		return v.code
	}
	return "string(" + v.code + ")"
}

func (c *converter) asInt(v emitted) string { return "int(" + v.code + ")" }

func (c *converter) emitCall(x *jCall) emitted {
	outerRaw := c.rawSpeed
	c.rawSpeed = x.ns == "" && x.name == "knots"
	args := make([]emitted, len(x.args))
	for i, a := range x.args {
		args[i] = c.emit(a)
	}
	c.rawSpeed = outerRaw
	want := func(n int) bool {
		if len(args) != n {
			c.errorf(x.at, "%s expects %d argument(s), got %d", x.name, n, len(args))
			return false
		}
		return true
	}
	if x.ns == "" {
		switch x.name {
		case "knots", "fromKnots":
			if !want(1) {
				return emitted{code: "0.0", kind: kNum}
			}
			return emitted{code: x.name + "(" + args[0].code + ")", kind: kNum}
		case "empty":
			if !want(1) {
				return emitted{code: "false", kind: kBool}
			}
			a := args[0]
			if a.path != "" {
				return emitted{code: "(!has(" + a.path + ") || size(" + a.path + ") == 0)", kind: kBool}
			}
			if a.kind == kNull {
				return emitted{code: "true", kind: kBool}
			}
			return emitted{code: "size(" + a.code + ") == 0", kind: kBool}
		case "size":
			if !want(1) {
				return emitted{code: "0.0", kind: kNum}
			}
			return emitted{code: "double(size(" + args[0].code + "))", kind: kNum}
		}
		c.errorf(x.at, "function %s() is not supported", x.name)
		return emitted{code: "null", kind: kDyn}
	}
	if x.ns != "math" {
		c.errorf(x.at, "namespace %s: is not available (only math:)", x.ns)
		return emitted{code: "null", kind: kDyn}
	}
	switch x.name {
	case "abs", "ceil", "floor", "sqrt":
		if !want(1) {
			return emitted{code: "0.0", kind: kNum}
		}
		code := "math." + x.name + "(" + args[0].code + ")"
		if x.name == "sqrt" {
			code = "math.sqrt(double(" + args[0].code + "))"
		}
		return emitted{code: code, kind: kNum}
	case "round", "rint":
		if !want(1) {
			return emitted{code: "0.0", kind: kNum}
		}
		c.warnf(x.at, "math:%s rounds half away from zero in CEL (Java Math.round rounds half up; differs for negative .5 values)", x.name)
		return emitted{code: "math.round(" + args[0].code + ")", kind: kNum}
	case "signum":
		if !want(1) {
			return emitted{code: "0.0", kind: kNum}
		}
		return emitted{code: "math.sign(" + args[0].code + ")", kind: kNum}
	case "min", "max":
		if !want(2) {
			return emitted{code: "0.0", kind: kNum}
		}
		fn := map[string]string{"min": "math.least", "max": "math.greatest"}[x.name]
		return emitted{code: fn + "(" + args[0].code + ", " + args[1].code + ")", kind: kNum}
	}
	c.errorf(x.at, "math:%s is not available in CEL (supported: abs, ceil, floor, round, rint, signum, sqrt, min, max)", x.name)
	return emitted{code: "0.0", kind: kNum}
}

func (c *converter) emitMethod(x *jMethod) emitted {
	recv := c.emit(x.recv)
	args := make([]emitted, len(x.args))
	for i, a := range x.args {
		args[i] = c.emit(a)
	}
	rs := recv.code
	if recv.kind != kStr {
		rs = "string(" + recv.code + ")"
	}
	rs = paren(rs)
	want := func(n ...int) bool {
		for _, k := range n {
			if len(args) == k {
				return true
			}
		}
		c.errorf(x.at, "%s() called with %d argument(s)", x.name, len(args))
		return false
	}
	switch x.name {
	case "startsWith", "endsWith", "contains":
		if !want(1) {
			break
		}
		return emitted{code: rs + "." + x.name + "(" + c.asString(x.at, args[0]) + ")", kind: kBool}
	case "equals":
		if !want(1) {
			break
		}
		return emitted{code: paren(recv.code) + " == " + paren(args[0].code), kind: kBool}
	case "equalsIgnoreCase":
		if !want(1) {
			break
		}
		return emitted{code: rs + ".lowerAscii() == " + paren(c.asString(x.at, args[0])) + ".lowerAscii()", kind: kBool}
	case "toUpperCase":
		if !want(0) {
			break
		}
		c.diags = append(c.diags, Diagnostic{SeverityInfo, "toUpperCase converted to upperAscii (ASCII only)", x.at})
		return emitted{code: rs + ".upperAscii()", kind: kStr}
	case "toLowerCase":
		if !want(0) {
			break
		}
		c.diags = append(c.diags, Diagnostic{SeverityInfo, "toLowerCase converted to lowerAscii (ASCII only)", x.at})
		return emitted{code: rs + ".lowerAscii()", kind: kStr}
	case "trim", "strip":
		if !want(0) {
			break
		}
		return emitted{code: rs + ".trim()", kind: kStr}
	case "length", "size":
		if !want(0) {
			break
		}
		return emitted{code: "double(size(" + rs + "))", kind: kNum}
	case "isEmpty":
		if !want(0) {
			break
		}
		return emitted{code: "size(" + rs + ") == 0", kind: kBool}
	case "indexOf", "lastIndexOf":
		if !want(1, 2) {
			break
		}
		code := rs + "." + x.name + "(" + c.asString(x.at, args[0])
		if len(args) == 2 {
			code += ", " + c.asInt(args[1])
		}
		return emitted{code: "double(" + code + "))", kind: kNum}
	case "substring":
		if !want(1, 2) {
			break
		}
		code := rs + ".substring(" + c.asInt(args[0])
		if len(args) == 2 {
			code += ", " + c.asInt(args[1])
		}
		return emitted{code: code + ")", kind: kStr}
	case "replace":
		if !want(2) {
			break
		}
		return emitted{code: rs + ".replace(" + c.asString(x.at, args[0]) + ", " + c.asString(x.at, args[1]) + ")", kind: kStr}
	case "matches":
		if !want(1) {
			break
		}
		if !isStrLit(x.args[0]) {
			c.errorf(x.at, "matches() is only supported with a string literal pattern")
			break
		}
		lit := x.args[0].(*jLit).text
		if _, err := regexp.Compile(lit); err != nil {
			c.errorf(x.args[0].pos(), "regular expression is not valid RE2: %v", err)
		}
		c.warnf(x.at, "regular expression converted to RE2 (CEL matches)")
		return emitted{code: rs + ".matches(" + celString("^(?:"+lit+")$") + ")", kind: kBool}
	case "toString":
		if !want(0) {
			break
		}
		return emitted{code: "string(" + recv.code + ")", kind: kStr}
	default:
		c.errorf(x.at, "method %s() is not supported", x.name)
	}
	return emitted{code: "null", kind: kDyn}
}
