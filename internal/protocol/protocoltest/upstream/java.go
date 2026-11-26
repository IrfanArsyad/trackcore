// Package upstream extracts golden fixtures from the pinned upstream
// Traccar JUnit tests (src/test/java/org/traccar/protocol/*Test.java) — the
// reference-decoder differential harness (TC-04-010).
//
// Rather than running the Java reference decoder, the harness parses the
// upstream test DSL (ProtocolTest.verifyDecode / verifyEncode /
// position().location(...).attribute(...) chains), resolves constants from
// model/Position.java and model/Command.java, and emits protocoltest.File
// fixtures whose expectations are exactly the values asserted upstream. The
// TrackCore adapter is then compared against them by protocoltest.RunFixtures.
package upstream

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

type tokKind int

const (
	tIdent tokKind = iota
	tString
	tChar
	tNumber
	tPunct
	tEOF
)

type token struct {
	kind tokKind
	text string // identifier/punct text, decoded string value, number literal
	line int
}

func lex(src string) ([]token, error) {
	var toks []token
	line := 1
	i := 0
	for i < len(src) {
		c := src[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r' || c == '\f':
			i++
		case strings.HasPrefix(src[i:], "//"):
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case strings.HasPrefix(src[i:], "/*"):
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return nil, fmt.Errorf("line %d: unterminated comment", line)
			}
			line += strings.Count(src[i:i+2+end], "\n")
			i += end + 4
		case c == '"':
			if strings.HasPrefix(src[i:], `"""`) {
				s, n, err := textBlock(src[i:])
				if err != nil {
					return nil, fmt.Errorf("line %d: %w", line, err)
				}
				toks = append(toks, token{tString, s, line})
				line += strings.Count(src[i:i+n], "\n")
				i += n
				continue
			}
			s, n, err := unquote(src[i:], '"')
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", line, err)
			}
			toks = append(toks, token{tString, s, line})
			i += n
		case c == '\'':
			s, n, err := unquote(src[i:], '\'')
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", line, err)
			}
			toks = append(toks, token{tChar, s, line})
			i += n
		case c == '_' || c == '$' || unicode.IsLetter(rune(c)):
			j := i
			for j < len(src) && (src[j] == '_' || src[j] == '$' || unicode.IsLetter(rune(src[j])) || unicode.IsDigit(rune(src[j]))) {
				j++
			}
			toks = append(toks, token{tIdent, src[i:j], line})
			i = j
		case unicode.IsDigit(rune(c)) || (c == '.' && i+1 < len(src) && unicode.IsDigit(rune(src[i+1]))):
			j := i
			if strings.HasPrefix(src[i:], "0x") || strings.HasPrefix(src[i:], "0X") {
				j += 2
				for j < len(src) && (isHex(src[j]) || src[j] == '_') {
					j++
				}
			} else {
				for j < len(src) && (unicode.IsDigit(rune(src[j])) || src[j] == '.' || src[j] == '_' ||
					src[j] == 'e' || src[j] == 'E' || ((src[j] == '-' || src[j] == '+') && (src[j-1] == 'e' || src[j-1] == 'E'))) {
					j++
				}
			}
			if j < len(src) && strings.ContainsRune("lLfFdD", rune(src[j])) {
				j++
			}
			toks = append(toks, token{tNumber, src[i:j], line})
			i = j
		default:
			if strings.HasPrefix(src[i:], "->") || strings.HasPrefix(src[i:], "::") {
				toks = append(toks, token{tPunct, src[i : i+2], line})
				i += 2
				continue
			}
			toks = append(toks, token{tPunct, string(c), line})
			i++
		}
	}
	toks = append(toks, token{tEOF, "", line})
	return toks, nil
}

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// unquote decodes a Java string/char literal starting at s[0] (the quote).
func unquote(s string, q byte) (string, int, error) {
	var b strings.Builder
	i := 1
	for i < len(s) {
		c := s[i]
		switch {
		case c == q:
			return b.String(), i + 1, nil
		case c == '\n':
			return "", 0, fmt.Errorf("newline in literal")
		case c == '\\':
			if i+1 >= len(s) {
				return "", 0, fmt.Errorf("bad escape")
			}
			e := s[i+1]
			switch e {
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
			case 's':
				b.WriteByte(' ')
			case '0', '1', '2', '3', '4', '5', '6', '7':
				j := i + 1
				for j < len(s) && j < i+4 && s[j] >= '0' && s[j] <= '7' {
					j++
				}
				v, _ := strconv.ParseUint(s[i+1:j], 8, 8)
				b.WriteRune(rune(v))
				i = j
				continue
			case 'u':
				j := i + 1
				for j < len(s) && s[j] == 'u' {
					j++
				}
				if j+4 > len(s) {
					return "", 0, fmt.Errorf("bad unicode escape")
				}
				v, err := strconv.ParseUint(s[j:j+4], 16, 32)
				if err != nil {
					return "", 0, fmt.Errorf("bad unicode escape")
				}
				b.WriteRune(rune(v))
				i = j + 4
				continue
			default:
				b.WriteByte(e)
			}
			i += 2
		default:
			b.WriteByte(c)
			i++
		}
	}
	return "", 0, fmt.Errorf("unterminated literal")
}

// ---------------------------------------------------------------- AST

type nodeKind int

const (
	nString nodeKind = iota
	nNumber
	nBool
	nNull
	nName  // identifier or qualified reference (a.b.C)
	nCall  // [recv.]name(args)
	nNew   // new Type(args)
	nBinop // a + b
	nNeg   // -x
)

type node struct {
	kind nodeKind
	text string // literal text, identifier, method name, type name, operator
	recv *node
	args []*node
	l, r *node
	line int
}

type parser struct {
	toks []token
	pos  int
}

func (p *parser) peek() token { return p.toks[p.pos] }
func (p *parser) next() token {
	t := p.toks[p.pos]
	if t.kind != tEOF {
		p.pos++
	}
	return t
}
func (p *parser) is(text string) bool {
	t := p.peek()
	return (t.kind == tPunct || t.kind == tIdent) && t.text == text
}
func (p *parser) expect(text string) error {
	t := p.next()
	if t.text != text || (t.kind != tPunct && t.kind != tIdent) {
		return fmt.Errorf("line %d: expected %q, got %q", t.line, text, t.text)
	}
	return nil
}

func (p *parser) expr() (*node, error) {
	l, err := p.unary()
	if err != nil {
		return nil, err
	}
	for p.is("+") || p.is("-") || p.is("*") || p.is("/") {
		op := p.next()
		r, err := p.unary()
		if err != nil {
			return nil, err
		}
		l = &node{kind: nBinop, text: op.text, l: l, r: r, line: op.line}
	}
	return l, nil
}

func (p *parser) unary() (*node, error) {
	if p.is("-") {
		t := p.next()
		x, err := p.unary()
		if err != nil {
			return nil, err
		}
		return &node{kind: nNeg, l: x, line: t.line}, nil
	}
	if p.is("(") {
		// cast "(Type) x" or parenthesised expression
		save := p.pos
		p.next()
		if p.peek().kind == tIdent {
			id := p.next()
			if p.is(")") && unicode.IsUpper(rune(id.text[0])) {
				p.next()
				if t := p.peek(); t.kind != tPunct || t.text == "(" || t.text == "-" {
					return p.unary() // cast: ignore the type
				}
			}
		}
		p.pos = save
		p.next()
		x, err := p.expr()
		if err != nil {
			return nil, err
		}
		if err := p.expect(")"); err != nil {
			return nil, err
		}
		return p.postfix(x)
	}
	x, err := p.primary()
	if err != nil {
		return nil, err
	}
	return p.postfix(x)
}

func (p *parser) args() ([]*node, error) {
	if err := p.expect("("); err != nil {
		return nil, err
	}
	var out []*node
	for !p.is(")") {
		a, err := p.expr()
		if err != nil {
			return nil, err
		}
		out = append(out, a)
		if p.is(",") {
			p.next()
			continue
		}
		if !p.is(")") {
			t := p.peek()
			return nil, fmt.Errorf("line %d: expected , or ) got %q", t.line, t.text)
		}
	}
	p.next()
	return out, nil
}

func (p *parser) primary() (*node, error) {
	t := p.next()
	switch t.kind {
	case tString:
		return &node{kind: nString, text: t.text, line: t.line}, nil
	case tChar:
		return &node{kind: nString, text: t.text, line: t.line}, nil
	case tNumber:
		return &node{kind: nNumber, text: t.text, line: t.line}, nil
	case tIdent:
		switch t.text {
		case "true", "false":
			return &node{kind: nBool, text: t.text, line: t.line}, nil
		case "null":
			return &node{kind: nNull, line: t.line}, nil
		case "new":
			typ := p.next()
			name := typ.text
			for p.is(".") {
				p.next()
				name += "." + p.next().text
			}
			if p.is("<") { // generics
				for !p.is(">") && p.peek().kind != tEOF {
					p.next()
				}
				p.next()
			}
			args, err := p.args()
			if err != nil {
				return nil, err
			}
			return &node{kind: nNew, text: name, args: args, line: t.line}, nil
		}
		if p.is("(") {
			args, err := p.args()
			if err != nil {
				return nil, err
			}
			return &node{kind: nCall, text: t.text, args: args, line: t.line}, nil
		}
		return &node{kind: nName, text: t.text, line: t.line}, nil
	}
	return nil, fmt.Errorf("line %d: unexpected %q", t.line, t.text)
}

func (p *parser) postfix(x *node) (*node, error) {
	for p.is(".") {
		p.next()
		id := p.next()
		if id.kind != tIdent {
			return nil, fmt.Errorf("line %d: expected identifier after '.'", id.line)
		}
		if p.is("(") {
			args, err := p.args()
			if err != nil {
				return nil, err
			}
			x = &node{kind: nCall, text: id.text, recv: x, args: args, line: id.line}
			continue
		}
		if x.kind == nName {
			x = &node{kind: nName, text: x.text + "." + id.text, line: x.line}
			continue
		}
		return nil, fmt.Errorf("line %d: field access on expression not supported", id.line)
	}
	return x, nil
}

// ---------------------------------------------------------------- methods

type method struct {
	name  string
	line  int
	stmts [][]token
}

// testMethods returns @Test methods with their statements (token slices).
func testMethods(toks []token) []method {
	var out []method
	for i := 0; i < len(toks); i++ {
		if toks[i].kind != tPunct || toks[i].text != "@" || i+1 >= len(toks) || toks[i+1].text != "Test" {
			continue
		}
		// find "void name ( ) ... {"
		j := i + 2
		for j < len(toks) && toks[j].text != "void" {
			j++
		}
		if j+1 >= len(toks) {
			break
		}
		name := toks[j+1].text
		line := toks[j+1].line
		for j < len(toks) && toks[j].text != "{" {
			j++
		}
		depth := 0
		start := j + 1
		end := start
		for k := j; k < len(toks); k++ {
			if toks[k].kind == tPunct && toks[k].text == "{" {
				depth++
			} else if toks[k].kind == tPunct && toks[k].text == "}" {
				depth--
				if depth == 0 {
					end = k
					break
				}
			}
		}
		out = append(out, method{name: name, line: line, stmts: splitStatements(toks[start:end])})
		i = end
	}
	return out
}

func splitStatements(toks []token) [][]token {
	var out [][]token
	depth := 0
	cur := []token{}
	for _, t := range toks {
		if t.kind == tPunct {
			switch t.text {
			case "(", "{", "[":
				depth++
			case ")", "}", "]":
				depth--
			case ";":
				if depth == 0 {
					if len(cur) > 0 {
						out = append(out, append(cur, token{tEOF, "", t.line}))
					}
					cur = []token{}
					continue
				}
			}
		}
		cur = append(cur, t)
	}
	if len(cur) > 0 {
		out = append(out, append(cur, token{tEOF, "", 0}))
	}
	return out
}
