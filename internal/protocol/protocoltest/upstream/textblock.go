package upstream

import (
	"fmt"
	"strings"
)

// textBlock decodes a Java 15+ text block starting at s[0:3] == `"""`
// (JLS 3.10.6): incidental indentation and trailing white space are
// stripped, then escape sequences are processed. It returns the value and
// the number of source bytes consumed.
func textBlock(s string) (string, int, error) {
	const delim = `"""`
	body := s[len(delim):]
	nl := strings.IndexByte(body, '\n')
	if nl < 0 || strings.TrimSpace(body[:nl]) != "" {
		return "", 0, fmt.Errorf("text block must start with a line terminator")
	}
	end := -1
	for j := nl + 1; j+2 < len(body); j++ {
		if body[j] == '\\' {
			j++
			continue
		}
		if strings.HasPrefix(body[j:], delim) {
			end = j
			break
		}
	}
	if end < 0 {
		return "", 0, fmt.Errorf("unterminated text block")
	}
	content := strings.ReplaceAll(body[nl+1:end], "\r\n", "\n")
	lines := strings.Split(content, "\n")
	minIndent := -1
	for k, l := range lines {
		last := k == len(lines)-1
		if strings.TrimSpace(l) == "" && !last {
			continue
		}
		ind := len(l) - len(strings.TrimLeft(l, " \t"))
		if minIndent < 0 || ind < minIndent {
			minIndent = ind
		}
	}
	if minIndent < 0 {
		minIndent = 0
	}
	for k, l := range lines {
		if len(l) >= minIndent {
			l = l[minIndent:]
		} else {
			l = strings.TrimLeft(l, " \t")
		}
		lines[k] = strings.TrimRight(l, " \t")
	}
	joined := strings.Join(lines, "\n")
	var b strings.Builder
	for j := 0; j < len(joined); j++ {
		c := joined[j]
		if c != '\\' || j+1 >= len(joined) {
			b.WriteByte(c)
			continue
		}
		if joined[j+1] == '\n' { // line continuation
			j++
			continue
		}
		// decode one escape via the string literal decoder
		k := j + 2
		switch joined[j+1] {
		case 'u':
			for k < len(joined) && joined[k] == 'u' {
				k++
			}
			k += 4
		case '0', '1', '2', '3', '4', '5', '6', '7':
			for k < len(joined) && k < j+4 && joined[k] >= '0' && joined[k] <= '7' {
				k++
			}
		}
		if k > len(joined) {
			return "", 0, fmt.Errorf("bad escape in text block")
		}
		dec, _, err := unquote(`"`+joined[j:k]+`"`, '"')
		if err != nil {
			return "", 0, fmt.Errorf("bad escape in text block: %w", err)
		}
		b.WriteString(dec)
		j = k - 1
	}
	return b.String(), len(delim) + end + len(delim), nil
}
