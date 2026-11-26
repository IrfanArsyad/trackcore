package groupb

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.helper.PatternBuilder@45ae7321.
// Modification: the assembled Java regular expression is translated to RE2
// syntax (POSIX \p{...} classes) and compiled twice, unanchored for find()
// and anchored for matches().

import (
	"regexp"
	"strings"
)

// PatternBuilder assembles a regular expression from fragments exactly like
// upstream PatternBuilder (same escaping rules for text/number/expression).
type PatternBuilder struct {
	fragments []string
}

// NewPattern returns an empty builder (upstream new PatternBuilder()).
func NewPattern() *PatternBuilder { return &PatternBuilder{} }

// Optional makes the previous fragment optional.
func (b *PatternBuilder) Optional() *PatternBuilder { return b.OptionalN(1) }

// OptionalN makes the previous count fragments optional.
func (b *PatternBuilder) OptionalN(count int) *PatternBuilder {
	i := len(b.fragments) - count
	if i < 0 {
		panic("groupb: optional count exceeds fragments")
	}
	b.fragments = append(b.fragments, "")
	copy(b.fragments[i+1:], b.fragments[i:])
	b.fragments[i] = "(?:"
	b.fragments = append(b.fragments, ")?")
	return b
}

var trailingPipe = regexp.MustCompile(`\|$`)
var leadingPipe = regexp.MustCompile(`^\|`)

// Expression appends a raw regular expression; a trailing "|" is a literal
// delimiter (upstream special case).
func (b *PatternBuilder) Expression(s string) *PatternBuilder {
	s = trailingPipe.ReplaceAllString(s, `\|`)
	b.fragments = append(b.fragments, s)
	return b
}

var textSpecial = regexp.MustCompile(`([\\.\[{()*+?^$|])`)

// Text appends literal text.
func (b *PatternBuilder) Text(s string) *PatternBuilder {
	b.fragments = append(b.fragments, textSpecial.ReplaceAllString(s, `\$1`))
	return b
}

// Number appends a number template: d = decimal digit, x = hex digit,
// "." is literal.
func (b *PatternBuilder) Number(s string) *PatternBuilder {
	s = strings.ReplaceAll(s, "dddd", "d{4}")
	s = strings.ReplaceAll(s, "ddd", "d{3}")
	s = strings.ReplaceAll(s, "dd", "d{2}")
	s = strings.ReplaceAll(s, "xxxx", "x{4}")
	s = strings.ReplaceAll(s, "xxx", "x{3}")
	s = strings.ReplaceAll(s, "xx", "x{2}")
	s = strings.ReplaceAll(s, "d", `\d`)
	s = strings.ReplaceAll(s, "x", "[0-9a-fA-F]")
	s = strings.ReplaceAll(s, ".", `\.`)
	s = trailingPipe.ReplaceAllString(s, `\|`)
	s = leadingPipe.ReplaceAllString(s, `\|`)
	b.fragments = append(b.fragments, s)
	return b
}

// Any appends ".*".
func (b *PatternBuilder) Any() *PatternBuilder {
	b.fragments = append(b.fragments, ".*")
	return b
}

var hexPair = regexp.MustCompile(`([0-9a-fA-F]{2})`)

// Binary appends hex byte literals ("0d0a" -> \x{0d}\x{0a}).
func (b *PatternBuilder) Binary(s string) *PatternBuilder {
	b.fragments = append(b.fragments, hexPair.ReplaceAllString(s, `\x{$1}`))
	return b
}

// Or appends an alternation.
func (b *PatternBuilder) Or() *PatternBuilder {
	b.fragments = append(b.fragments, "|")
	return b
}

// GroupBegin opens a non-capturing group.
func (b *PatternBuilder) GroupBegin() *PatternBuilder { return b.Expression("(?:") }

// GroupEnd closes a group.
func (b *PatternBuilder) GroupEnd() *PatternBuilder { return b.Expression(")") }

// GroupEndQ closes a group with a quantifier suffix (upstream groupEnd(String)).
func (b *PatternBuilder) GroupEndQ(s string) *PatternBuilder { return b.Expression(")" + s) }

// String returns the assembled Java expression.
func (b *PatternBuilder) String() string { return strings.Join(b.fragments, "") }

// Compile compiles with DOTALL like upstream PatternBuilder.compile().
func (b *PatternBuilder) Compile() *Pattern { return CompileJava(b.String(), true) }

// Pattern is a compiled expression usable with Parser.
type Pattern struct {
	src  string
	find *regexp.Regexp
	full *regexp.Regexp
}

// CompileJava compiles a Java regular expression (java.util.regex.Pattern
// syntax subset used by upstream decoders) with optional DOTALL. It panics
// on syntax RE2 cannot express (fails at package init, caught by tests).
func CompileJava(expr string, dotall bool) *Pattern {
	re := TranslateJava(expr)
	flags := ""
	if dotall {
		flags = "(?s)"
	}
	return &Pattern{
		src:  expr,
		find: regexp.MustCompile(flags + re),
		full: regexp.MustCompile(flags + `^(?:` + re + `)$`),
	}
}

// String returns the Java source expression.
func (p *Pattern) String() string { return p.src }

// Regexp returns the unanchored RE2 expression.
func (p *Pattern) Regexp() *regexp.Regexp { return p.find }

// Matches reports whether the whole input matches (Matcher.matches()).
func (p *Pattern) Matches(s string) bool { return p.full.MatchString(s) }

// FindIn reports whether the pattern occurs in s (Matcher.find()).
func (p *Pattern) FindIn(s string) bool { return p.find.MatchString(s) }

var posixClasses = map[string]string{
	"XDigit": "xdigit", "Digit": "digit", "Alpha": "alpha", "Alnum": "alnum",
	"Upper": "upper", "Lower": "lower", "Punct": "punct", "Print": "print",
	"Space": "space", "Graph": "graph", "Cntrl": "cntrl", "ASCII": "ascii",
	"Blank": "blank",
}

// TranslateJava rewrites Java-only regex syntax to RE2: POSIX \p{Name}
// classes become [[:name:]] ([:name:] inside a character class).
func TranslateJava(expr string) string {
	var sb strings.Builder
	inClass := false
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		switch {
		case c == '\\' && i+1 < len(expr):
			if (expr[i+1] == 'p' || expr[i+1] == 'P') && i+2 < len(expr) && expr[i+2] == '{' {
				if end := strings.IndexByte(expr[i+3:], '}'); end >= 0 {
					name := expr[i+3 : i+3+end]
					if posix, ok := posixClasses[name]; ok {
						neg := ""
						if expr[i+1] == 'P' {
							neg = "^"
						}
						if inClass {
							if neg != "" {
								panic("groupb: negated POSIX class inside character class")
							}
							sb.WriteString("[:" + posix + ":]")
						} else {
							sb.WriteString("[" + neg + "[:" + posix + ":]]")
						}
						i += 3 + end
						continue
					}
				}
			}
			sb.WriteByte(c)
			sb.WriteByte(expr[i+1])
			i++
		case c == '[' && !inClass:
			inClass = true
			sb.WriteByte(c)
			// a leading ']' or '^]' is literal
			if i+1 < len(expr) && expr[i+1] == '^' {
				sb.WriteByte('^')
				i++
			}
			if i+1 < len(expr) && expr[i+1] == ']' {
				sb.WriteString(`\]`)
				i++
			}
		case c == ']' && inClass:
			inClass = false
			sb.WriteByte(c)
		default:
			sb.WriteByte(c)
		}
	}
	return sb.String()
}
