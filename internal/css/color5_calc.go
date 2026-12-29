package css

import (
	"math"
	"strconv"
	"strings"
)

type calcParser struct {
	tokens   []string
	pos      int
	vars     map[string]float64
	pctScale float64
}

func (p *calcParser) parseExpr() (float64, bool) {
	v, ok := p.parseTerm()
	if !ok {
		return 0, false
	}
	for p.pos < len(p.tokens) {
		op := p.tokens[p.pos]
		if op != "+" && op != "-" {
			break
		}
		p.pos++
		rhs, ok := p.parseTerm()
		if !ok {
			return 0, false
		}
		if op == "+" {
			v += rhs
		} else {
			v -= rhs
		}
	}
	return v, true
}

func (p *calcParser) parseTerm() (float64, bool) {
	v, ok := p.parseFactor()
	if !ok {
		return 0, false
	}
	for p.pos < len(p.tokens) {
		op := p.tokens[p.pos]
		if op != "*" && op != "/" {
			break
		}
		p.pos++
		rhs, ok := p.parseFactor()
		if !ok {
			return 0, false
		}
		if op == "*" {
			v *= rhs
		} else {
			if rhs == 0 {
				return 0, false
			}
			v /= rhs
		}
	}
	return v, true
}

func (p *calcParser) parseFactor() (float64, bool) {
	if p.pos >= len(p.tokens) {
		return 0, false
	}
	tok := p.tokens[p.pos]
	p.pos++

	if tok == "(" {
		v, ok := p.parseExpr()
		if !ok {
			return 0, false
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return 0, false
		}
		p.pos++
		return v, true
	}
	if tok == "-" {
		v, ok := p.parseFactor()
		return -v, ok
	}
	if tok == "+" {
		return p.parseFactor()
	}

	lower := strings.ToLower(tok)
	if v, ok := p.vars[lower]; ok {
		return v, true
	}
	if lower == "pi" {
		return math.Pi, true
	}
	if lower == "e" {
		return math.E, true
	}
	if (lower == "clamp" || lower == "min" || lower == "max") && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		var vals []float64
		for {
			v, ok := p.parseExpr()
			if !ok {
				return 0, false
			}
			vals = append(vals, v)
			if p.pos < len(p.tokens) && p.tokens[p.pos] == "," {
				p.pos++
				continue
			}
			break
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return 0, false
		}
		p.pos++
		switch lower {
		case "clamp":
			if len(vals) != 3 {
				return 0, false
			}
			return math.Max(vals[0], math.Min(vals[1], vals[2])), true
		case "min":
			m := vals[0]
			for _, v := range vals[1:] {
				m = math.Min(m, v)
			}
			return m, true
		default:
			m := vals[0]
			for _, v := range vals[1:] {
				m = math.Max(m, v)
			}
			return m, true
		}
	}
	if (lower == "sin" || lower == "cos" || lower == "tan" || lower == "asin" || lower == "acos" || lower == "atan") && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		v, ok := p.parseExpr()
		if !ok || p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return 0, false
		}
		p.pos++
		switch lower {
		case "sin":
			return math.Sin(v), true
		case "cos":
			return math.Cos(v), true
		case "tan":
			return math.Tan(v), true
		case "asin":
			return math.Asin(v), true
		case "acos":
			return math.Acos(v), true
		default:
			return math.Atan(v), true
		}
	}
	if lower == "calc" && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		v, ok := p.parseExpr()
		if !ok || p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return 0, false
		}
		p.pos++
		return v, true
	}
	if (lower == "pow" || lower == "hypot" || lower == "atan2") && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		var vals []float64
		for {
			v, ok := p.parseExpr()
			if !ok {
				return 0, false
			}
			vals = append(vals, v)
			if p.pos < len(p.tokens) && p.tokens[p.pos] == "," {
				p.pos++
				continue
			}
			break
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return 0, false
		}
		p.pos++
		switch lower {
		case "pow":
			if len(vals) != 2 {
				return 0, false
			}
			return math.Pow(vals[0], vals[1]), true
		case "hypot":
			sum := 0.0
			for _, v := range vals {
				sum += v * v
			}
			return math.Sqrt(sum), true
		default:
			if len(vals) != 2 {
				return 0, false
			}
			return math.Atan2(vals[0], vals[1]), true
		}
	}
	if (lower == "sqrt" || lower == "exp" || lower == "log") && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		var vals []float64
		for {
			v, ok := p.parseExpr()
			if !ok {
				return 0, false
			}
			vals = append(vals, v)
			if p.pos < len(p.tokens) && p.tokens[p.pos] == "," {
				p.pos++
				continue
			}
			break
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return 0, false
		}
		p.pos++
		switch lower {
		case "sqrt":
			if len(vals) != 1 {
				return 0, false
			}
			return math.Sqrt(vals[0]), true
		case "exp":
			if len(vals) != 1 {
				return 0, false
			}
			return math.Exp(vals[0]), true
		default:
			if len(vals) == 1 {
				return math.Log(vals[0]), true
			}
			if len(vals) == 2 {
				return math.Log(vals[0]) / math.Log(vals[1]), true
			}
			return 0, false
		}
	}
	if lower == "abs" && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		v, ok := p.parseExpr()
		if !ok || p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return 0, false
		}
		p.pos++
		return math.Abs(v), true
	}
	if lower == "sign" && p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		v, ok := p.parseExpr()
		if !ok || p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return 0, false
		}
		p.pos++
		if v > 0 {
			return 1, true
		}
		if v < 0 {
			return -1, true
		}
		return 0, true
	}
	if lower == "sibling-index" || lower == "sibling-count" {
		if p.pos+1 < len(p.tokens) && p.tokens[p.pos] == "(" && p.tokens[p.pos+1] == ")" {
			p.pos += 2
			return 1, true
		}
		return 0, false
	}

	clean := tok
	pctScale := 1.0
	if p.pctScale != 0 {
		pctScale = p.pctScale
	}
	if strings.HasSuffix(clean, "%") {
		clean = strings.TrimSuffix(clean, "%")
		f, err := strconv.ParseFloat(clean, 64)
		if err == nil {
			return f * pctScale, true
		}
		return 0, false
	}
	lowerClean := strings.ToLower(clean)
	for _, unit := range []string{"turn", "grad", "rad", "deg"} {
		if strings.HasSuffix(lowerClean, unit) {
			fu, erru := strconv.ParseFloat(strings.TrimSuffix(lowerClean, unit), 64)
			if erru != nil {
				return 0, false
			}
			switch unit {
			case "turn":
				return fu * 2 * math.Pi, true
			case "rad":
				return fu, true
			case "grad":
				return fu * math.Pi / 200, true
			default:
				return fu * math.Pi / 180, true
			}
		}
	}
	f, err := strconv.ParseFloat(clean, 64)
	if err == nil {
		return f, true
	}
	end := len(clean)
	for end > 0 {
		c := clean[end-1]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			end--
			continue
		}
		break
	}
	if end < len(clean) && end > 0 {
		if f, err := strconv.ParseFloat(clean[:end], 64); err == nil {
			return f, true
		}
	}
	return 0, false
}
