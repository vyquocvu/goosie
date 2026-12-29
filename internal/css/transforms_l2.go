package css

import (
	"math"
	"strconv"
	"strings"
)

func ParseScaleProperty(value string) (string, bool) {
	v := strings.TrimSpace(value)
	if v == "" || strings.ContainsRune(v, ',') {
		return "", false
	}
	lower := strings.ToLower(v)
	if lower == "none" {
		return "none", true
	}
	tokens := splitTopLevelCSSValues(v)
	if len(tokens) < 1 || len(tokens) > 3 {
		return "", false
	}
	nums := make([]float64, len(tokens))
	for i, tok := range tokens {
		n, ok := parseNumberOrPercentExpr(tok)
		if !ok {
			return "", false
		}
		nums[i] = n
	}
	if len(nums) == 3 && nums[2] == 1 {
		nums = nums[:2]
	}
	if len(nums) == 2 && nums[0] == nums[1] {
		nums = nums[:1]
	}
	parts := make([]string, len(nums))
	for i, n := range nums {
		parts[i] = formatTransformScalar(n)
	}
	return strings.Join(parts, " "), true
}

func splitTopLevelCSSValues(s string) []string {
	var out []string
	depth := 0
	start := -1
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '(' {
			if start < 0 {
				start = i
			}
			depth++
			continue
		}
		if c == ')' {
			depth--
			if depth < 0 {
				return nil
			}
			continue
		}
		if depth == 0 && (c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f') {
			if start >= 0 {
				out = append(out, s[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if depth != 0 {
		return nil
	}
	if start >= 0 {
		out = append(out, s[start:])
	}
	return out
}

func parseNumberOrPercentExpr(tok string) (float64, bool) {
	tok = strings.TrimSpace(tok)
	lower := strings.ToLower(tok)
	if strings.HasPrefix(lower, "calc(") && strings.HasSuffix(tok, ")") {
		p := calcExprParser{src: tok[5 : len(tok)-1]}
		v, ok := p.parseAddSub()
		p.skipWS()
		if !ok || p.pos != len(p.src) || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
		return v, true
	}
	if strings.HasSuffix(tok, "%") {
		n, err := strconv.ParseFloat(tok[:len(tok)-1], 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return n / 100.0, true
	}
	n, err := strconv.ParseFloat(tok, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, false
	}
	return n, true
}

type calcExprParser struct {
	src string
	pos int
}

func (p *calcExprParser) skipWS() {
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' {
			p.pos++
			continue
		}
		break
	}
}

func (p *calcExprParser) parseAddSub() (float64, bool) {
	left, ok := p.parseMulDiv()
	if !ok {
		return 0, false
	}
	for {
		p.skipWS()
		if p.pos >= len(p.src) {
			return left, true
		}
		op := p.src[p.pos]
		if op != '+' && op != '-' {
			return left, true
		}
		if p.pos == 0 || (p.src[p.pos-1] != ' ' && p.src[p.pos-1] != '\t') || p.pos+1 >= len(p.src) || (p.src[p.pos+1] != ' ' && p.src[p.pos+1] != '\t') {
			return left, true
		}
		p.pos++
		right, ok := p.parseMulDiv()
		if !ok {
			return 0, false
		}
		if op == '+' {
			left += right
		} else {
			left -= right
		}
	}
}

func (p *calcExprParser) parseMulDiv() (float64, bool) {
	left, ok := p.parsePrimary()
	if !ok {
		return 0, false
	}
	for {
		p.skipWS()
		if p.pos >= len(p.src) {
			return left, true
		}
		op := p.src[p.pos]
		if op != '*' && op != '/' {
			return left, true
		}
		p.pos++
		right, ok := p.parsePrimary()
		if !ok {
			return 0, false
		}
		if op == '*' {
			left *= right
		} else {
			if right == 0 {
				return 0, false
			}
			left /= right
		}
	}
}

func (p *calcExprParser) parsePrimary() (float64, bool) {
	p.skipWS()
	if p.pos >= len(p.src) {
		return 0, false
	}
	if p.src[p.pos] == '(' {
		p.pos++
		v, ok := p.parseAddSub()
		p.skipWS()
		if !ok || p.pos >= len(p.src) || p.src[p.pos] != ')' {
			return 0, false
		}
		p.pos++
		return v, true
	}
	start := p.pos
	if p.src[p.pos] == '+' || p.src[p.pos] == '-' {
		p.pos++
	}
	hasDigit := false
	for p.pos < len(p.src) && ((p.src[p.pos] >= '0' && p.src[p.pos] <= '9') || p.src[p.pos] == '.') {
		if p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
			hasDigit = true
		}
		p.pos++
	}
	if !hasDigit {
		return 0, false
	}
	numStr := p.src[start:p.pos]
	isPct := false
	if p.pos < len(p.src) && p.src[p.pos] == '%' {
		isPct = true
		p.pos++
	} else if p.pos < len(p.src) && ((p.src[p.pos] >= 'a' && p.src[p.pos] <= 'z') || (p.src[p.pos] >= 'A' && p.src[p.pos] <= 'Z')) {
		return 0, false
	}
	n, err := strconv.ParseFloat(numStr, 64)
	if err != nil {
		return 0, false
	}
	if isPct {
		return n / 100.0, true
	}
	return n, true
}

func formatTransformScalar(v float64) string {
	if math.Abs(v) < 1e-9 {
		return "0"
	}
	s := strconv.FormatFloat(v, 'f', 6, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "-0" || s == "" {
		return "0"
	}
	return s
}
