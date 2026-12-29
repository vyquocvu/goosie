package css

import (
	"strconv"
	"strings"
)

func isRelativeColor(body string) bool {
	trim := strings.TrimSpace(body)
	lower := strings.ToLower(trim)
	return strings.HasPrefix(lower, "from ") || strings.HasPrefix(lower, "from\t")
}

type relativeTokenKind int

const (
	relativeNumber relativeTokenKind = iota
	relativePercent
	relativeAngle
)

func validateRelativeColorChannels(fn string, chanExprs []string, alphaExpr string, hasAlpha bool) bool {
	space := ""
	if fn == "color" {
		if len(chanExprs) != 4 {
			return false
		}
		space = strings.ToLower(strings.TrimSpace(chanExprs[0]))
		chanExprs = chanExprs[1:]
	} else if len(chanExprs) != 3 {
		return false
	}
	keywords, ok := relativeChannelKeywords(fn, space)
	if !ok {
		return false
	}
	for i, expr := range chanExprs {
		allowAngle := relativeChannelAllowsAngle(fn, i)
		allowPercent := !allowAngle
		if !validateRelativeChannelExpr(expr, keywords, allowPercent, allowAngle) {
			return false
		}
	}
	if hasAlpha {
		return validateRelativeChannelExpr(alphaExpr, keywords, true, false)
	}
	return true
}

func relativeChannelKeywords(fn, space string) (map[string]bool, bool) {
	switch fn {
	case "rgb", "rgba":
		return map[string]bool{"r": true, "g": true, "b": true, "alpha": true}, true
	case "hsl", "hsla":
		return map[string]bool{"h": true, "s": true, "l": true, "alpha": true}, true
	case "hwb":
		return map[string]bool{"h": true, "w": true, "b": true, "alpha": true}, true
	case "lab", "oklab":
		return map[string]bool{"l": true, "a": true, "b": true, "alpha": true}, true
	case "lch", "oklch":
		return map[string]bool{"l": true, "c": true, "h": true, "alpha": true}, true
	case "color":
		switch space {
		case "srgb", "srgb-linear", "display-p3", "display-p3-linear", "a98-rgb", "prophoto-rgb", "rec2020":
			return map[string]bool{"r": true, "g": true, "b": true, "alpha": true}, true
		case "xyz", "xyz-d50", "xyz-d65":
			return map[string]bool{"x": true, "y": true, "z": true, "alpha": true}, true
		}
	}
	return nil, false
}

func relativeChannelAllowsAngle(fn string, index int) bool {
	switch fn {
	case "hsl", "hsla", "hwb":
		return index == 0
	case "lch", "oklch":
		return index == 2
	}
	return false
}

func validateRelativeChannelExpr(expr string, keywords map[string]bool, allowPercent, allowAngle bool) bool {
	kind, ok := relativeTokenKindOf(expr, keywords)
	if !ok {
		return false
	}
	switch kind {
	case relativePercent:
		return allowPercent
	case relativeAngle:
		return allowAngle
	}
	return true
}

func relativeTokenKindOf(expr string, keywords map[string]bool) (relativeTokenKind, bool) {
	expr = strings.TrimSpace(expr)
	lower := strings.ToLower(expr)
	if lower == "none" || keywords[lower] {
		return relativeNumber, true
	}
	if lower == "sibling-index()" || lower == "sibling-count()" {
		return relativeNumber, true
	}
	if strings.HasSuffix(lower, "%") {
		if _, err := strconv.ParseFloat(strings.TrimSuffix(lower, "%"), 64); err == nil {
			return relativePercent, true
		}
		return relativeNumber, false
	}
	for _, unit := range []string{"deg", "grad", "rad", "turn"} {
		if strings.HasSuffix(lower, unit) {
			if _, err := strconv.ParseFloat(strings.TrimSuffix(lower, unit), 64); err == nil {
				return relativeAngle, true
			}
			return relativeNumber, false
		}
	}
	if _, err := strconv.ParseFloat(lower, 64); err == nil {
		return relativeNumber, true
	}
	if strings.HasPrefix(lower, "calc(") && strings.HasSuffix(lower, ")") {
		return relativeCalcKind(lower[5:len(lower)-1], keywords)
	}
	if isRelativeMathFuncExpr(lower) {
		return relativeCalcKind(lower, keywords)
	}
	return relativeNumber, false
}

func isRelativeMathFuncExpr(lower string) bool {
	for _, fn := range []string{"pow(", "sqrt(", "hypot(", "log(", "exp(", "sin(", "cos(", "tan(", "asin(", "acos(", "atan(", "atan2(", "abs(", "sign(", "min(", "max(", "clamp("} {
		if strings.HasPrefix(lower, fn) {
			return true
		}
	}
	return false
}

type relativeKindParser struct {
	tokens   []string
	pos      int
	keywords map[string]bool
}

func relativeCalcKind(s string, keywords map[string]bool) (relativeTokenKind, bool) {
	tokens := tokenizeCalc(s)
	if len(tokens) == 0 {
		return relativeNumber, false
	}
	p := &relativeKindParser{tokens: tokens, keywords: keywords}
	kind, ok := p.parseExpr()
	if !ok || p.pos != len(p.tokens) {
		return relativeNumber, false
	}
	return kind, true
}

func (p *relativeKindParser) parseExpr() (relativeTokenKind, bool) {
	left, ok := p.parseTerm()
	if !ok {
		return relativeNumber, false
	}
	for p.pos < len(p.tokens) {
		op := p.tokens[p.pos]
		if op != "+" && op != "-" {
			break
		}
		p.pos++
		right, ok := p.parseTerm()
		if !ok || left != right {
			return relativeNumber, false
		}
	}
	return left, true
}

func (p *relativeKindParser) parseTerm() (relativeTokenKind, bool) {
	left, ok := p.parseFactor()
	if !ok {
		return relativeNumber, false
	}
	for p.pos < len(p.tokens) {
		op := p.tokens[p.pos]
		if op != "*" && op != "/" {
			break
		}
		p.pos++
		right, ok := p.parseFactor()
		if !ok {
			return relativeNumber, false
		}
		if op == "*" {
			switch {
			case left == relativeNumber:
				left = right
			case right == relativeNumber:
			default:
				return relativeNumber, false
			}
		} else {
			switch {
			case right == relativeNumber:
			case left == right:
				left = relativeNumber
			default:
				return relativeNumber, false
			}
		}
	}
	return left, true
}

func (p *relativeKindParser) parseFactor() (relativeTokenKind, bool) {
	if p.pos >= len(p.tokens) {
		return relativeNumber, false
	}
	tok := p.tokens[p.pos]
	p.pos++
	if tok == "(" {
		kind, ok := p.parseExpr()
		if !ok || p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return relativeNumber, false
		}
		p.pos++
		return kind, true
	}
	if tok == "-" || tok == "+" {
		return p.parseFactor()
	}
	lower := strings.ToLower(tok)
	if p.keywords[lower] {
		return relativeNumber, true
	}
	if lower == "pi" || lower == "e" || lower == "infinity" || lower == "nan" {
		return relativeNumber, true
	}
	if lower == "calc" && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		kind, ok := p.parseExpr()
		if !ok || p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return relativeNumber, false
		}
		p.pos++
		return kind, true
	}
	if (lower == "clamp" || lower == "min" || lower == "max") && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		for {
			if _, ok := p.parseExpr(); !ok {
				return relativeNumber, false
			}
			if p.pos < len(p.tokens) && p.tokens[p.pos] == "," {
				p.pos++
				continue
			}
			break
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return relativeNumber, false
		}
		p.pos++
		return relativeNumber, true
	}
	if (lower == "pow" || lower == "hypot" || lower == "atan2" || lower == "sqrt" || lower == "exp" || lower == "log") && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		firstKind := relativeNumber
		first := true
		for {
			kind, ok := p.parseExpr()
			if !ok {
				return relativeNumber, false
			}
			if first {
				firstKind = kind
				first = false
			}
			if p.pos < len(p.tokens) && p.tokens[p.pos] == "," {
				p.pos++
				continue
			}
			break
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return relativeNumber, false
		}
		p.pos++
		if lower == "pow" {
			return firstKind, true
		}
		return relativeNumber, true
	}
	if (lower == "sin" || lower == "cos" || lower == "tan" || lower == "asin" || lower == "acos" || lower == "atan" || lower == "sign" || lower == "abs" || lower == "sinh" || lower == "cosh" || lower == "tanh") && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		if _, ok := p.parseExpr(); !ok {
			return relativeNumber, false
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return relativeNumber, false
		}
		p.pos++
		return relativeNumber, true
	}
	if lower == "sibling-index" || lower == "sibling-count" {
		if p.pos+1 < len(p.tokens) && p.tokens[p.pos] == "(" && p.tokens[p.pos+1] == ")" {
			p.pos += 2
			return relativeNumber, true
		}
		return relativeNumber, false
	}
	if strings.HasSuffix(lower, "%") {
		if _, err := strconv.ParseFloat(strings.TrimSuffix(lower, "%"), 64); err == nil {
			return relativePercent, true
		}
		return relativeNumber, false
	}
	for _, unit := range []string{"deg", "grad", "rad", "turn"} {
		if strings.HasSuffix(lower, unit) {
			if _, err := strconv.ParseFloat(strings.TrimSuffix(lower, unit), 64); err == nil {
				return relativeAngle, true
			}
			return relativeNumber, false
		}
	}
	if _, err := strconv.ParseFloat(lower, 64); err == nil {
		return relativeNumber, true
	}
	return relativeNumber, false
}
