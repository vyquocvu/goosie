package css

import "strings"

func splitSelectors(s string) []string {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"', '\'':
			i = quotedRunEnd(s, i) - 1
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func parseDeclarations(s string) []Declaration {
	var decls []Declaration
	for _, part := range splitDeclarations(s) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		colonIdx := strings.Index(part, ":")
		if colonIdx < 0 {
			continue
		}
		prop := strings.TrimSpace(part[:colonIdx])
		val := strings.TrimSpace(part[colonIdx+1:])
		val = stripEscapedNewlines(val)

		important := false
		if idx := strings.Index(strings.ToLower(val), "!important"); idx >= 0 {
			important = true
			val = strings.TrimSpace(val[:idx])
		}

		if !strings.HasPrefix(prop, "--") {
			prop = strings.ToLower(prop)
		}
		if !strings.HasPrefix(prop, "--") {
			switch prop {
			case "font-family":
				if _, ok := FontFamilyList(val); !ok {
					continue
				}
			case "font":
				if _, ok := FontShorthandValue(val); !ok {
					continue
				}
			}
			if !strings.Contains(val, "var(") && !strings.Contains(val, "env(") && balancedParens(val) {
				if canonical, handled, ok := ValidateDeclaration(prop, val); handled {
					if !ok {
						continue
					}
					val = canonical
				}
			}
		}
		decls = append(decls, Declaration{
			Property:  prop,
			Value:     val,
			Parsed:    ParseValue(val),
			Important: important,
		})
	}
	return decls
}

func splitDeclarations(s string) []string {
	return SplitDeclarations(s)
}

func SplitDeclarations(s string) []string {
	var parts []string
	depth := 0
	var quote byte
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if startsEscape(c) && i+1 < len(s) {
			i++
			continue
		}
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			if depth == 0 {
				quote = c
			}
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ';':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	if start < len(s) {
		parts = append(parts, s[start:])
	}
	return parts
}

func (s *Stylesheet) Merge(other *Stylesheet) {
	if other == nil {
		return
	}
	s.Rules = append(s.Rules, other.Rules...)
	s.Imports = append(s.Imports, other.Imports...)
	s.Keyframes = append(s.Keyframes, other.Keyframes...)
	s.Properties = append(s.Properties, other.Properties...)
}
