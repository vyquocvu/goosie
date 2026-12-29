package css

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

func parseNth(arg string) (a, b int, ok bool) {
	s := strings.ToLower(strings.TrimSpace(arg))
	switch s {
	case "":
		return 0, 0, false
	case "odd":
		return 2, 1, true
	case "even":
		return 2, 0, true
	}
	i := 0
	sign := 1
	if s[0] == '+' || s[0] == '-' {
		if s[0] == '-' {
			sign = -1
		}
		i++
		if i >= len(s) {
			return 0, 0, false
		}
	}
	hasN := false
	if i < len(s) && s[i] == 'n' {
		a = sign
		i++
		hasN = true
	} else {
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == start {
			return 0, 0, false
		}
		v, ok := parseNthInt(s[start:i])
		if !ok {
			return 0, 0, false
		}
		a = sign * v
		if i < len(s) && s[i] == 'n' {
			hasN = true
			i++
		} else {
			if strings.TrimSpace(s[i:]) != "" {
				return 0, 0, false
			}
			return 0, a, true
		}
	}
	if !hasN {
		return 0, 0, false
	}
	rest := strings.TrimLeft(s[i:], " \t\r\n")
	if rest == "" {
		return a, 0, true
	}
	bsign := 1
	if rest[0] == '+' || rest[0] == '-' {
		if rest[0] == '-' {
			bsign = -1
		}
		rest = strings.TrimLeft(rest[1:], " \t\r\n")
	} else {
		return 0, 0, false
	}
	start := 0
	for start < len(rest) && rest[start] >= '0' && rest[start] <= '9' {
		start++
	}
	if start == 0 {
		return 0, 0, false
	}
	v, ok := parseNthInt(rest[:start])
	if !ok || strings.TrimSpace(rest[start:]) != "" {
		return 0, 0, false
	}
	return a, bsign * v, true
}

func parseNthInt(value string) (int, bool) {
	const maxNth = int64(1<<31 - 1)
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err == nil {
		if parsed > maxNth {
			parsed = maxNth
		} else if parsed < -maxNth {
			parsed = -maxNth
		}
		return int(parsed), true
	}
	negative := strings.HasPrefix(value, "-")
	digits := strings.TrimPrefix(strings.TrimPrefix(value, "-"), "+")
	if digits == "" {
		return 0, false
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	if negative {
		return int(-maxNth), true
	}
	return int(maxNth), true
}

func CanonicalNth(arg string) (string, bool) {
	a, b, ok := parseNth(arg)
	if !ok {
		return "", false
	}
	var out string
	switch a {
	case 0:
		out = strconv.Itoa(b)
	case 1:
		out = "n"
	case -1:
		out = "-n"
	default:
		out = strconv.Itoa(a) + "n"
	}
	if a != 0 {
		if b > 0 {
			out += "+" + strconv.Itoa(b)
		} else if b < 0 {
			out += strconv.Itoa(b)
		}
	}
	return out, true
}

func isFirstElementChild(n *dom.Node) bool {
	if n.Parent == nil {
		return true
	}
	for c := n.Parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Element() {
			return c == n
		}
	}
	return false
}

func isLastElementChild(n *dom.Node) bool {
	if n.Parent == nil {
		return true
	}
	for c := n.Parent.LastChild; c != nil; c = c.PrevSibling {
		if c.Element() {
			return c == n
		}
	}
	return false
}

func splitSelectorList(s string) []string {
	all, _ := splitSelectorListExact(s)
	result := make([]string, 0, len(all))
	for _, sel := range all {
		if sel != "" {
			result = append(result, sel)
		}
	}
	return result
}

func splitSelectorListExact(s string) ([]string, bool) {
	var result []string
	var current strings.Builder
	var closers []byte
	ok := true

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '\\' && i+1 < len(s) {
			current.WriteByte(ch)
			i++
			current.WriteByte(s[i])
			continue
		}
		switch ch {
		case '"', '\'':
			end := quotedRunEnd(s, i)
			current.WriteString(s[i:end])
			i = end - 1
		case '(':
			closers = append(closers, ')')
			current.WriteByte(ch)
		case '[':
			closers = append(closers, ']')
			current.WriteByte(ch)
		case ')', ']':
			if len(closers) == 0 || closers[len(closers)-1] != ch {
				ok = false
			} else {
				closers = closers[:len(closers)-1]
			}
			current.WriteByte(ch)
		case ',':
			if len(closers) == 0 {
				result = append(result, trimSelectorWhitespace(current.String()))
				current.Reset()
			} else {
				current.WriteByte(ch)
			}
		default:
			current.WriteByte(ch)
		}
	}
	result = append(result, trimSelectorWhitespace(current.String()))
	return result, ok
}

func SplitSelectorList(s string) []string {
	return splitSelectorList(s)
}
