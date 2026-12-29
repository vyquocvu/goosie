package engine

import (
	"strings"
	"unicode"
)

func stripCalcSignCalls(field string) string {
	for {
		idx := strings.Index(field, "sign(")
		if idx < 0 {
			return field
		}
		depth := 0
		end := idx + len("sign(") - 1
		for end < len(field) {
			if field[end] == '(' {
				depth++
			} else if field[end] == ')' {
				depth--
				if depth == 0 {
					end++
					break
				}
			}
			end++
		}
		field = field[:idx] + field[end:]
	}
}

func calcExpressionHasUnit(field string) bool {
	lower := strings.ToLower(stripCalcSignCalls(field))
	for i := 0; i < len(lower); i++ {
		if !(lower[i] >= '0' && lower[i] <= '9' || lower[i] == '.') {
			continue
		}
		j := i
		for j < len(lower) && (lower[j] >= '0' && lower[j] <= '9' || lower[j] == '.') {
			j++
		}
		k := j
		for k < len(lower) && (lower[k] >= 'a' && lower[k] <= 'z' || lower[k] == '%') {
			k++
		}
		switch lower[j:k] {
		case "%", "px", "em", "rem", "vw", "vh", "vmin", "vmax", "ex", "ch", "cm", "mm", "in", "pt", "pc", "fr", "deg", "rad", "grad", "turn", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax":
			return true
		}
		i = k - 1
	}
	return false
}

func invalidCounterStyleArgument(arg string) bool {
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "", "none", "inherit", "initial", "unset", "revert", "revert-layer":
		return true
	}
	return false
}

func validContentValue(value string) bool {
	var quote byte
	escaped := false
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if quote != 0 {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			continue
		}
		lower := strings.ToLower(value[i:])
		name := ""
		switch {
		case strings.HasPrefix(lower, "counters("):
			name = "counters("
		case strings.HasPrefix(lower, "counter("):
			name = "counter("
		}
		if name == "" {
			continue
		}
		depth := 0
		var innerQuote byte
		var innerEscaped bool
		end := -1
		for j := i + len(name) - 1; j < len(value); j++ {
			c := value[j]
			if innerQuote != 0 {
				if innerEscaped {
					innerEscaped = false
				} else if c == '\\' {
					innerEscaped = true
				} else if c == innerQuote {
					innerQuote = 0
				}
				continue
			}
			if c == '\'' || c == '"' {
				innerQuote = c
				continue
			}
			if c == '(' {
				depth++
			} else if c == ')' {
				depth--
				if depth == 0 {
					end = j
					break
				}
			}
		}
		if end < 0 {
			return true
		}
		args := splitTopLevelComma(value[i+len(name) : end])
		if name == "counter(" {
			if len(args) >= 2 && invalidCounterStyleArgument(args[1]) {
				return false
			}
		} else if len(args) >= 3 && invalidCounterStyleArgument(args[2]) {
			return false
		}
		i = end
	}
	return true
}

func splitCounterTokens(value string) []string {
	var out []string
	var cur strings.Builder
	depth := 0
	escaped := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range value {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' {
			cur.WriteRune(r)
			escaped = true
			continue
		}
		if r == '(' {
			depth++
			cur.WriteRune(r)
			continue
		}
		if r == ')' {
			if depth > 0 {
				depth--
			}
			cur.WriteRune(r)
			continue
		}
		if depth == 0 && unicode.IsSpace(r) {
			flush()
			continue
		}
		cur.WriteRune(r)
	}
	flush()
	return out
}

func validCounterName(name string) bool {
	lower := strings.ToLower(name)
	switch lower {
	case "", "none", "inherit", "initial", "unset", "revert", "revert-layer", "default":
		return false
	}
	escaped := false
	for i := 0; i < len(name); i++ {
		ch := name[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == ',' || ch == '(' || ch == ')' || ch == '"' || ch == '\'' || ch == ' ' || ch == '\t' {
			return false
		}
		if i == 0 && (ch >= '0' && ch <= '9' || ch == '+' || ch == '-') {
			return false
		}
	}
	return !escaped
}

func counterValueToken(token string) bool {
	lower := strings.ToLower(token)
	if strings.HasPrefix(lower, "calc(") || strings.HasPrefix(lower, "min(") || strings.HasPrefix(lower, "max(") || strings.HasPrefix(lower, "clamp(") {
		return true
	}
	if token == "" {
		return false
	}
	start := 0
	if token[0] == '+' || token[0] == '-' {
		start = 1
	}
	if start >= len(token) {
		return false
	}
	for i := start; i < len(token); i++ {
		if token[i] < '0' || token[i] > '9' {
			return false
		}
	}
	return true
}

func canonicalCounterList(value string, defaultValue string, allowReversed bool) (string, bool) {
	tokens := splitCounterTokens(strings.TrimSpace(value))
	if len(tokens) == 0 {
		return "", false
	}
	if len(tokens) == 1 {
		lower := strings.ToLower(tokens[0])
		switch lower {
		case "none", "inherit", "initial", "unset", "revert", "revert-layer":
			return lower, true
		}
	}
	if strings.EqualFold(tokens[0], "none") {
		return "", false
	}
	out := make([]string, 0, len(tokens)*2)
	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		lower := strings.ToLower(token)
		reversed := false
		name := token
		if allowReversed && strings.HasPrefix(lower, "reversed(") && strings.HasSuffix(token, ")") {
			name = token[len("reversed(") : len(token)-1]
			reversed = true
		} else if strings.HasPrefix(lower, "reversed(") {
			return "", false
		}
		if !validCounterName(name) {
			return "", false
		}
		part := name
		if reversed {
			part = "reversed(" + name + ")"
		}
		if i+1 < len(tokens) && counterValueToken(tokens[i+1]) {
			part += " " + tokens[i+1]
			i++
		} else if !reversed {
			part += " " + defaultValue
		}
		out = append(out, part)
	}
	return strings.Join(out, " "), true
}
