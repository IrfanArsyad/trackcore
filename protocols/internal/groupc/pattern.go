// Package groupc holds helpers shared by the group C (mostly text/regex)
// protocol ports: a faithful Go equivalent of upstream
// org.traccar.helper.PatternBuilder and org.traccar.helper.Parser, the
// DateBuilder calendar semantics, delimiter framing and small value helpers.
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.helper.PatternBuilder,
// org.traccar.helper.Parser, org.traccar.helper.DateBuilder and
// org.traccar.helper.BitUtil @45ae7321. Material modifications: patterns
// compile to Go RE2 (see Builder.Compile for the semantic argument), parse
// failures that throw NumberFormatException upstream are recorded as a
// sticky error instead of an exception, and "now" is injected.
package groupc

import (
	"fmt"
	"regexp"
	"strings"
)

// Builder mirrors upstream PatternBuilder: fragments are transformed with the
// same string rules and concatenated.
type Builder struct {
	frags []string
}

// NewBuilder returns an empty builder.
func NewBuilder() *Builder { return &Builder{} }

// Optional wraps the last fragment in (?:...)? (PatternBuilder.optional()).
func (b *Builder) Optional() *Builder { return b.OptionalN(1) }

// OptionalN wraps the last n fragments in (?:...)? (PatternBuilder.optional(int)).
func (b *Builder) OptionalN(n int) *Builder {
	i := len(b.frags) - n
	if i < 0 {
		panic("groupc: optional count exceeds fragments")
	}
	b.frags = append(b.frags, "")
	copy(b.frags[i+1:], b.frags[i:])
	b.frags[i] = "(?:"
	b.frags = append(b.frags, ")?")
	return b
}

// escapeTrailingPipe is s.replaceAll("\\|$", "\\\\|").
func escapeTrailingPipe(s string) string {
	if strings.HasSuffix(s, "|") {
		return s[:len(s)-1] + `\|`
	}
	return s
}

// Expression adds a raw regular expression fragment (PatternBuilder.expression).
func (b *Builder) Expression(s string) *Builder {
	b.frags = append(b.frags, escapeTrailingPipe(s))
	return b
}

// Text adds literal text (PatternBuilder.text): \ . [ { ( ) * + ? ^ $ | are escaped.
func (b *Builder) Text(s string) *Builder {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '\\', '.', '[', '{', '(', ')', '*', '+', '?', '^', '$', '|':
			sb.WriteByte('\\')
			sb.WriteByte(c)
		default:
			sb.WriteByte(c)
		}
	}
	b.frags = append(b.frags, sb.String())
	return b
}

// Number adds a number template (PatternBuilder.number): dddd/ddd/dd become
// d{4}/d{3}/d{2}, d becomes \d, x becomes [0-9a-fA-F], dots are escaped and
// a leading or trailing | is escaped.
func (b *Builder) Number(s string) *Builder {
	s = strings.ReplaceAll(s, "dddd", "d{4}")
	s = strings.ReplaceAll(s, "ddd", "d{3}")
	s = strings.ReplaceAll(s, "dd", "d{2}")
	s = strings.ReplaceAll(s, "xxxx", "x{4}")
	s = strings.ReplaceAll(s, "xxx", "x{3}")
	s = strings.ReplaceAll(s, "xx", "x{2}")
	s = strings.ReplaceAll(s, "d", `\d`)
	s = strings.ReplaceAll(s, "x", "[0-9a-fA-F]")
	s = strings.ReplaceAll(s, ".", `\.`)
	s = escapeTrailingPipe(s)
	if strings.HasPrefix(s, "|") {
		s = `\` + s
	}
	b.frags = append(b.frags, s)
	return b
}

// Any adds ".*" (PatternBuilder.any).
func (b *Builder) Any() *Builder {
	b.frags = append(b.frags, ".*")
	return b
}

// Or adds "|" (PatternBuilder.or).
func (b *Builder) Or() *Builder {
	b.frags = append(b.frags, "|")
	return b
}

// GroupBegin adds "(?:".
func (b *Builder) GroupBegin() *Builder { return b.Expression("(?:") }

// GroupEnd adds ")".
func (b *Builder) GroupEnd() *Builder { return b.Expression(")") }

// GroupEndSuffix adds ")" + s (PatternBuilder.groupEnd(String)).
func (b *Builder) GroupEndSuffix(s string) *Builder { return b.Expression(")" + s) }

// String returns the assembled Java regular expression source.
func (b *Builder) String() string { return strings.Join(b.frags, "") }

// Compile compiles the pattern with DOTALL semantics.
//
// Semantics: Go's regexp package implements leftmost-first ("Perl-like")
// submatch selection. For Matcher.matches() the expression is anchored at both
// ends, and RE2 then reports the same capture groups a backtracking engine
// (java.util.regex) reports for its first successful path in priority order;
// Matcher.find() is the leftmost match with the same preference rules. The
// upstream group C patterns use no backreferences, lookaround, possessive or
// atomic constructs (verified by scanning the pinned sources), so the
// translation is exact for them. Compile panics on syntax errors because the
// patterns are package-level constants.
func (b *Builder) Compile() *Pattern { return MustCompile(b.String()) }

// Pattern is a compiled upstream pattern.
type Pattern struct {
	src   string
	full  *regexp.Regexp
	find  *regexp.Regexp
	ngrps int
}

// MustCompile compiles a Java regular expression source (DOTALL) that uses
// only the RE2-compatible subset.
func MustCompile(src string) *Pattern {
	p, err := Compile(src)
	if err != nil {
		panic(err)
	}
	return p
}

// Compile compiles a Java regular expression source (DOTALL).
func Compile(src string) (*Pattern, error) {
	re := translate(src)
	full, err := regexp.Compile(`(?s)^(?:` + re + `)$`)
	if err != nil {
		return nil, fmt.Errorf("groupc: pattern %q: %w", src, err)
	}
	find, err := regexp.Compile(`(?s)` + re)
	if err != nil {
		return nil, fmt.Errorf("groupc: pattern %q: %w", src, err)
	}
	return &Pattern{src: src, full: full, find: find, ngrps: find.NumSubexp()}, nil
}

// String returns the pattern source.
func (p *Pattern) String() string { return p.src }

// MatchString reports whether the whole input matches (Matcher.matches()).
func (p *Pattern) MatchString(s string) bool { return p.full.MatchString(s) }

// Matches returns a parser positioned at group 1 when the whole input
// matches (new Parser(pattern, s).matches()), or nil.
func (p *Pattern) Matches(s string) *Parser {
	idx := p.full.FindStringSubmatchIndex(s)
	if idx == nil {
		return nil
	}
	return newParser(s, idx)
}

// Find returns a parser for the leftmost match (Parser.find()), or nil.
func (p *Pattern) Find(s string) *Parser {
	idx := p.find.FindStringSubmatchIndex(s)
	if idx == nil {
		return nil
	}
	return newParser(s, idx)
}

// Matcher iterates successive find() matches over one input (a Parser
// reused with repeated parser.find() calls upstream).
type Matcher struct {
	p     *Pattern
	s     string
	at    int
	empty bool // previous match was empty
	done  bool
}

// Matcher returns an iterator over the matches of s.
func (p *Pattern) Matcher(s string) *Matcher { return &Matcher{p: p, s: s} }

// Find returns the next match or nil (java.util.regex.Matcher.find()).
func (m *Matcher) Find() *Parser {
	if m.done {
		return nil
	}
	from := m.at
	if m.empty {
		from++
	}
	if from > len(m.s) {
		m.done = true
		return nil
	}
	loc := m.p.find.FindStringSubmatchIndex(m.s[from:])
	if loc == nil {
		m.done = true
		return nil
	}
	for i := range loc {
		if loc[i] >= 0 {
			loc[i] += from
		}
	}
	m.at = loc[1]
	m.empty = loc[0] == loc[1]
	return newParser(m.s, loc)
}

// javaEnd is Java's non-MULTILINE "$": end of input or before a final line
// terminator. RE2 has no lookahead, so the optional terminator is consumed;
// this is equivalent wherever "$" is followed only by ".*" or the end of the
// pattern (the only uses in the ported sources).
const javaEnd = `(?:(?:\r\n|[\n\r\x{85}\x{2028}\x{2029}])?$)`

// translate rewrites the Java-only constructs used by upstream patterns into
// RE2 syntax: "$" (see javaEnd) and \s / \S (Java \s includes \x0B).
func translate(src string) string {
	var b strings.Builder
	inClass := false
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case c == 0x5c && i+1 < len(src): // backslash
			n := src[i+1]
			i++
			switch {
			case n == 's' && inClass:
				b.WriteString(`\t-\r `)
			case n == 's':
				b.WriteString(`[\t-\r ]`)
			case n == 'S' && !inClass:
				b.WriteString(`[^\t-\r ]`)
			default:
				b.WriteByte(0x5c)
				b.WriteByte(n)
			}
		case inClass:
			if c == ']' {
				inClass = false
			}
			b.WriteByte(c)
		case c == '[':
			inClass = true
			b.WriteByte(c)
			if i+1 < len(src) && src[i+1] == '^' {
				b.WriteByte('^')
				i++
			}
		case c == '$':
			b.WriteString(javaEnd)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
