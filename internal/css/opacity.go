package css

import (
	"strconv"
	"strings"
)

func EvalOpacity(value string) (number float64, percent bool, ok bool) {
	s := strings.ToLower(strings.TrimSpace(value))
	if s == "" {
		return 0, false, false
	}
	if strings.HasSuffix(s, "%") {
		v, ok := parseOpacityFloat(strings.TrimSpace(strings.TrimSuffix(s, "%")))
		return v, true, ok
	}
	if v, ok := parseOpacityFloat(s); ok {
		return v, false, true
	}
	for _, name := range []string{"min", "max", "clamp"} {
		if strings.HasPrefix(s, name+"(") && strings.HasSuffix(s, ")") {
			args := splitOpacityArgs(s[len(name)+1 : len(s)-1])
			if len(args) == 0 {
				return 0, false, false
			}
			values := make([]float64, len(args))
			percent = false
			for i, arg := range args {
				v, p, valid := EvalOpacity(arg)
				if !valid {
					return 0, false, false
				}
				values[i] = v
				if p {
					percent = true
					values[i] /= 100
				}
			}
			switch name {
			case "min":
				result := values[0]
				for _, v := range values[1:] {
					if v < result {
						result = v
					}
				}
				if percent {
					result *= 100
				}
				return result, percent, true
			case "max":
				result := values[0]
				for _, v := range values[1:] {
					if v > result {
						result = v
					}
				}
				if percent {
					result *= 100
				}
				return result, percent, true
			default:
				if len(values) != 3 {
					return 0, false, false
				}
				result := values[1]
				if result < values[0] {
					result = values[0]
				}
				if result > values[2] {
					result = values[2]
				}
				if percent {
					result *= 100
				}
				return result, percent, true
			}
		}
	}
	if strings.HasPrefix(s, "calc(") && strings.HasSuffix(s, ")") {
		inner := s[len("calc(") : len(s)-1]
		percent = strings.Contains(inner, "%")
		inner = strings.ReplaceAll(inner, "%", "")
		inner = strings.ReplaceAll(inner, " ", "")
		v, ok := EvalCalc("calc("+inner+")", 16, 0, 0)
		return float64(v), percent, ok
	}
	return 0, false, false
}

func splitOpacityArgs(value string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(value[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(value[start:]))
	return out
}

func CanonicalOpacity(value string) (string, bool) {
	v, percent, ok := EvalOpacity(value)
	if !ok {
		return "", false
	}
	text := CanonicalNumber(v)
	if text == "-0" {
		text = "0"
	}
	s := strings.ToLower(strings.TrimSpace(value))
	functional := strings.HasPrefix(s, "calc(") || strings.HasPrefix(s, "min(") ||
		strings.HasPrefix(s, "max(") || strings.HasPrefix(s, "clamp(")
	if !functional {
		if percent {
			return CanonicalNumber(v / 100), true
		}
		return text, true
	}
	if percent {
		return "calc(" + text + "%)", true
	}
	return "calc(" + text + ")", true
}

func parseOpacityFloat(s string) (float64, bool) {
	v, err := strconv.ParseFloat(s, 64)
	if err == nil {
		return v, true
	}
	if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
		return v, true
	}
	return 0, false
}
