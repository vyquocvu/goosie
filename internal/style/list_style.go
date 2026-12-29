package style

import (
	"strings"
	"unicode"
)

func splitListTokens(value string) []string {
	var out []string
	var quote rune
	depth, start := 0, -1
	runes := []rune(value)
	for i, r := range runes {
		if quote != 0 {
			if r == quote && (i == 0 || runes[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
			if start < 0 {
				start = i
			}
		case '(':
			depth++
			if start < 0 {
				start = i
			}
		case ')':
			if depth > 0 {
				depth--
			}
		case ' ', '\t', '\n':
			if depth == 0 {
				if start >= 0 {
					out = append(out, string(runes[start:i]))
					start = -1
				}
			}
		default:
			if start < 0 {
				start = i
			}
		}
	}
	if start >= 0 {
		out = append(out, string(runes[start:]))
	}
	return out
}

func ValidListStyleShorthand(value string) bool {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return false
	}
	typeSet, positionSet, imageSet := false, false, false
	position := "outside"
	tokens := splitListTokens(raw)
	hasType, hasImage := false, false
	for _, token := range tokens {
		lower := strings.ToLower(token)
		if lower == "inside" || lower == "outside" || lower == "none" {
			continue
		}
		if strings.HasPrefix(lower, "url(") || strings.HasPrefix(lower, "image(") ||
			strings.HasPrefix(lower, "linear-gradient(") || strings.HasPrefix(lower, "radial-gradient(") ||
			strings.HasPrefix(lower, "conic-gradient(") {
			hasImage = true
			continue
		}
		hasType = true
	}
	noneIsImage := hasType && !hasImage
	for _, token := range tokens {
		lower := strings.ToLower(token)
		switch lower {
		case "inside", "outside":
			if positionSet {
				if lower == position && !typeSet {
					typeSet = true
					continue
				}
				return false
			}
			position, positionSet = lower, true
		case "none":
			if noneIsImage && !imageSet {
				imageSet = true
			} else if !typeSet {
				typeSet = true
			} else if !imageSet {
				imageSet = true
			} else {
				return false
			}
		default:
			if strings.HasPrefix(lower, "url(") || strings.HasPrefix(lower, "image(") ||
				strings.HasPrefix(lower, "linear-gradient(") || strings.HasPrefix(lower, "radial-gradient(") ||
				strings.HasPrefix(lower, "conic-gradient(") {
				if imageSet {
					return false
				}
				imageSet = true
				continue
			}
			if typeSet || !ValidListStyleType(token) {
				return false
			}
			typeSet = true
		}
	}
	return true
}

func ValidListStyleType(value string) bool {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return false
	}
	if strings.EqualFold(raw, "none") {
		return true
	}
	fields := splitListTokens(raw)
	if len(fields) != 1 {
		return false
	}
	field := fields[0]
	if isQuotedCSSString(field) || isCSSIdentToken(field) {
		return true
	}
	lower := strings.ToLower(field)
	if !strings.HasPrefix(lower, "symbols(") || !strings.HasSuffix(field, ")") {
		return false
	}
	inner := strings.TrimSpace(field[len("symbols(") : len(field)-1])
	parts := splitListTokens(inner)
	if len(parts) == 0 {
		return false
	}
	system := "symbolic"
	start := 0
	switch strings.ToLower(parts[0]) {
	case "cyclic", "numeric", "alphabetic", "symbolic", "fixed":
		system = strings.ToLower(parts[0])
		start = 1
	}
	count := 0
	for _, part := range parts[start:] {
		if isQuotedCSSString(part) {
			count++
			continue
		}
		return false
	}
	if system == "alphabetic" || system == "numeric" {
		return count >= 2
	}
	return count >= 1
}

func isQuotedCSSString(value string) bool {
	if len(value) < 2 {
		return false
	}
	return value[0] == '"' && value[len(value)-1] == '"' || value[0] == '\'' && value[len(value)-1] == '\''
}

func isCSSIdentToken(value string) bool {
	if value == "" {
		return false
	}
	for i, r := range value {
		if r == '(' || r == ')' || r == '"' || r == '\'' || unicode.IsSpace(r) {
			return false
		}
		if i == 0 && (r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

func CanonicalListStyleType(value string) string {
	raw := strings.TrimSpace(value)
	lower := strings.ToLower(raw)
	switch lower {
	case "none", "disc", "circle", "square", "decimal", "decimal-leading-zero",
		"upper-roman", "lower-roman", "upper-alpha", "lower-alpha", "upper-latin", "lower-latin",
		"georgian", "armenian", "upper-armenian", "lower-armenian", "inherit", "initial", "unset", "revert", "revert-layer":
		return lower
	}
	if strings.HasPrefix(lower, "symbols(") && strings.HasSuffix(raw, ")") {
		inner := strings.TrimSpace(raw[len("symbols(") : len(raw)-1])
		if strings.HasPrefix(strings.ToLower(inner), "symbolic ") {
			inner = strings.TrimSpace(inner[len("symbolic "):])
		}
		return "symbols(" + inner + ")"
	}
	return raw
}

func ParseListStyleType(v string) ListStyleType {
	return parseListStyleType(v)
}

func parseListStyleType(v string) ListStyleType {
	switch v {
	case "none":
		return ListStyleNone
	case "disc":
		return ListStyleDisc
	case "circle":
		return ListStyleCircle
	case "square":
		return ListStyleSquare
	case "decimal":
		return ListStyleDecimal
	case "decimal-leading-zero":
		return ListStyleDecimalLeadingZero
	case "upper-roman":
		return ListStyleUpperRoman
	case "lower-roman":
		return ListStyleLowerRoman
	case "upper-alpha", "upper-latin":
		return ListStyleUpperAlpha
	case "lower-alpha", "lower-latin":
		return ListStyleLowerAlpha
	case "georgian":
		return ListStyleGeorgian
	case "armenian", "upper-armenian", "lower-armenian":
		return ListStyleArmenian
	}
	return ListStyleDisc
}
