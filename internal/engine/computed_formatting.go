package engine

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/paint"
	"github.com/vyquocvu/goosie/internal/style"
)

func marginComputedValue(v float32, auto bool) string {
	if auto {
		return "auto"
	}
	if v < -9000 {
		return formatCSSNumber(float64(-10000-v)) + "%"
	}
	return px(v)
}

func px(v float32) string {
	if v == 0 {
		return "0px"
	}
	f := float64(v)
	if f == float64(int64(f)) && f >= -1e9 && f <= 1e9 {
		return strconv.FormatInt(int64(f), 10) + "px"
	}
	return strconv.FormatFloat(f, 'f', -1, 32) + "px"
}

func formatCSSNumber(v float64) string {
	if v == float64(int64(v)) && v >= -1e9 && v <= 1e9 {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 32)
}

func cssColor(c css.Color) string {
	if c.A == 255 {
		return "rgb(" + strconv.Itoa(int(c.R)) + ", " + strconv.Itoa(int(c.G)) + ", " + strconv.Itoa(int(c.B)) + ")"
	}
	return "rgba(" + strconv.Itoa(int(c.R)) + ", " + strconv.Itoa(int(c.G)) + ", " + strconv.Itoa(int(c.B)) + ", " + formatAlphaByte(c.A) + ")"
}

func computedFontStyle(cs *style.ComputedStyle) string {
	raw := strings.ToLower(strings.Join(strings.Fields(cs.FontStyleRaw), " "))
	if raw == "" {
		return style.FontStyleKeyword(cs.FontStyle)
	}
	if raw == "italic" || raw == "normal" {
		return raw
	}
	if !strings.HasPrefix(raw, "oblique") {
		return style.FontStyleKeyword(cs.FontStyle)
	}
	angle := strings.TrimSpace(strings.TrimPrefix(raw, "oblique"))
	if angle == "" {
		return "oblique"
	}
	parts := strings.Fields(angle)
	if strings.HasPrefix(angle, "calc(") {
		parts = []string{angle}
	}
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		value, ok := obliqueAngleDegrees(part)
		if !ok {
			return "oblique " + angle
		}
		if value > 90 {
			value = 90
		}
		if value < -90 {
			value = -90
		}
		out = append(out, formatCSSNumber(value)+"deg")
	}
	if len(out) == 1 && out[0] == "0deg" {
		return "normal"
	}
	return "oblique " + strings.Join(out, " ")
}

func obliqueAngleDegrees(token string) (float64, bool) {
	token = strings.TrimSpace(strings.ToLower(token))
	if strings.HasPrefix(token, "calc(") {
		return css.EvalAngleDegrees(token)
	}
	unit := "deg"
	for _, candidate := range []string{"grad", "rad", "turn", "deg"} {
		if strings.HasSuffix(token, candidate) {
			unit = candidate
			token = strings.TrimSuffix(token, candidate)
			break
		}
	}
	n, err := strconv.ParseFloat(token, 64)
	if err != nil {
		return 0, false
	}
	switch unit {
	case "grad":
		return n * 0.9, true
	case "rad":
		return n * 180 / 3.141592653589793, true
	case "turn":
		return n * 360, true
	}
	return n, true
}

func canonicalBorderSpacingSpecified(value string) string {
	fields := splitTopLevelSpaceTokens(value)
	for i, field := range fields {
		fields[i] = canonicalBorderSpacingToken(field)
	}
	return strings.Join(fields, " ")
}

func canonicalBorderSpacingToken(field string) string {
	lower := strings.ToLower(field)
	if !strings.HasPrefix(lower, "calc(") || !strings.HasSuffix(field, ")") {
		return field
	}
	inner := field[len("calc(") : len(field)-1]
	for _, op := range []string{" + ", " - "} {
		idx := strings.Index(inner, op)
		if idx < 0 {
			continue
		}
		left := strings.TrimSpace(inner[:idx])
		right := strings.TrimSpace(inner[idx+len(op):])
		if !strings.Contains(strings.ToLower(left), "px") || strings.Contains(strings.ToLower(right), "px") {
			return field
		}
		if op == " - " {
			right = "-" + right
		}
		return "calc(" + right + " + " + left + ")"
	}
	return field
}

var calcPlainSum = regexp.MustCompile(`^calc\(\s*(-?[\d.]+)(%|px|em|rem)?\s*\+\s*(-?[\d.]+)(%|px|em|rem)?\s*\)$`)
var calcFunctionProduct = regexp.MustCompile(`^calc\((.+?) \+ \(([a-z-]+\([^()]*\)) \* ([^()]+)\)\)$`)
var calcSumFunctionProduct = regexp.MustCompile(`^calc\(\s*(.+?)\s*\+\s*([^()+]+?)\s*\*\s*([a-z-]+\([^()]*\))\s*\)$`)

func canonicalFontWidthSpecified(value string) string {
	trimmed := strings.TrimSpace(value)
	if m := calcPlainSum.FindStringSubmatch(trimmed); m != nil {
		left, err1 := strconv.ParseFloat(m[1], 64)
		right, err2 := strconv.ParseFloat(m[3], 64)
		if err1 == nil && err2 == nil && m[2] == m[4] {
			return "calc(" + strconv.FormatFloat(left+right, 'f', -1, 64) + m[2] + ")"
		}
	}
	if m := calcFunctionProduct.FindStringSubmatch(trimmed); m != nil {
		return "calc(" + m[1] + " + (" + m[3] + " * " + m[2] + "))"
	}
	if m := calcSumFunctionProduct.FindStringSubmatch(trimmed); m != nil {
		return "calc(" + m[1] + " + (" + m[2] + " * " + m[3] + "))"
	}
	if strings.HasSuffix(trimmed, "%") && !strings.HasPrefix(strings.ToLower(trimmed), "calc(") {
		num := strings.TrimSpace(trimmed[:len(trimmed)-1])
		if n, err := strconv.ParseFloat(num, 64); err == nil {
			return strconv.FormatFloat(n, 'f', -1, 64) + "%"
		}
	}
	return trimmed
}

var fontWidthCQW = regexp.MustCompile(`\d+(?:\.\d+)?cqw`)

func canonicalFontWidthComputed(value string) string {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return "100%"
	}
	switch strings.ToLower(raw) {
	case "ultra-condensed":
		return "50%"
	case "extra-condensed":
		return "62.5%"
	case "condensed":
		return "75%"
	case "semi-condensed":
		return "87.5%"
	case "normal":
		return "100%"
	case "semi-expanded":
		return "112.5%"
	case "expanded":
		return "125%"
	case "extra-expanded":
		return "150%"
	case "ultra-expanded":
		return "200%"
	}
	if strings.HasPrefix(strings.ToLower(raw), "calc(") && strings.HasSuffix(raw, ")") {
		inner := fontWidthCQW.ReplaceAllString(raw[5:len(raw)-1], "0px")
		inner = evalFontWidthSign(inner)
		inner = strings.ReplaceAll(inner, "%", "")
		inner = strings.ReplaceAll(inner, "px", "")
		inner = strings.ReplaceAll(inner, " ", "")
		if v, ok := css.EvalCalc("calc("+inner+")", 16, 0, 0); ok {
			if v < 0 {
				v = 0
			}
			return formatFontWidthPercent(float64(v)) + "%"
		}
	}
	if strings.HasSuffix(raw, "%") {
		if n, err := strconv.ParseFloat(strings.TrimSuffix(raw, "%"), 64); err == nil {
			return formatFontWidthPercent(n) + "%"
		}
	}
	return fontInitial(raw, "100%")
}

func formatFontWidthPercent(v float64) string {
	if math.Abs(v) >= 1e6 {
		s := strconv.FormatFloat(v, 'e', -1, 64)
		if i := strings.IndexByte(s, 'e'); i >= 0 {
			mant, exp := s[:i], s[i+1:]
			sign := ""
			if len(exp) > 0 && (exp[0] == '+' || exp[0] == '-') {
				sign, exp = exp[:1], exp[1:]
			}
			for len(exp) < 3 {
				exp = "0" + exp
			}
			return mant + "e" + sign + exp
		}
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func evalFontWidthSign(expr string) string {
	for {
		lower := strings.ToLower(expr)
		idx := strings.Index(lower, "sign(")
		if idx < 0 {
			return expr
		}
		depth := 1
		end := idx + 5
		for end < len(expr) && depth > 0 {
			if expr[end] == '(' {
				depth++
			} else if expr[end] == ')' {
				depth--
			}
			end++
		}
		if depth != 0 {
			return expr
		}
		inner := strings.ReplaceAll(expr[idx+5:end-1], "%", "")
		inner = strings.ReplaceAll(inner, "px", "")
		inner = strings.ReplaceAll(inner, " ", "")
		value, err := strconv.ParseFloat(inner, 64)
		if err != nil {
			return expr
		}
		sign := "1"
		if value < 0 {
			sign = "-1"
		} else if value == 0 {
			sign = "0"
		}
		expr = expr[:idx] + sign + expr[end:]
	}
}

func formatAlphaByte(alpha uint8) string {
	for digits := 1; digits <= 6; digits++ {
		text := strconv.FormatFloat(float64(alpha)/255, 'f', digits, 64)
		v, err := strconv.ParseFloat(text, 64)
		if err != nil {
			continue
		}
		if int(math.Round(v*255)) == int(alpha) {
			return strings.TrimRight(strings.TrimRight(text, "0"), ".")
		}
	}
	return formatCSSNumber(float64(alpha) / 255)
}

func computedTransformValue(cs *style.ComputedStyle, boxW, boxH float32) string {
	if cs == nil || len(cs.Transform) == 0 {
		return "none"
	}
	m := paint.ResolveTransform4At(cs.Transform, css.TransformOrigin{}, 0, 0, boxW, boxH).M
	const eps = 1e-6
	is2D := math.Abs(m[2]) < eps && math.Abs(m[6]) < eps &&
		math.Abs(m[8]) < eps && math.Abs(m[9]) < eps &&
		math.Abs(m[10]-1) < eps && math.Abs(m[11]) < eps &&
		math.Abs(m[12]) < eps && math.Abs(m[13]) < eps &&
		math.Abs(m[14]) < eps && math.Abs(m[15]-1) < eps
	if is2D {
		return "matrix(" +
			formatTransformNum(m[0]) + ", " +
			formatTransformNum(m[4]) + ", " +
			formatTransformNum(m[1]) + ", " +
			formatTransformNum(m[5]) + ", " +
			formatTransformNum(m[3]) + ", " +
			formatTransformNum(m[7]) + ")"
	}
	return "matrix3d(" +
		formatTransformNum(m[0]) + ", " + formatTransformNum(m[4]) + ", " + formatTransformNum(m[8]) + ", " + formatTransformNum(m[12]) + ", " +
		formatTransformNum(m[1]) + ", " + formatTransformNum(m[5]) + ", " + formatTransformNum(m[9]) + ", " + formatTransformNum(m[13]) + ", " +
		formatTransformNum(m[2]) + ", " + formatTransformNum(m[6]) + ", " + formatTransformNum(m[10]) + ", " + formatTransformNum(m[14]) + ", " +
		formatTransformNum(m[3]) + ", " + formatTransformNum(m[7]) + ", " + formatTransformNum(m[11]) + ", " + formatTransformNum(m[15]) + ")"
}

func formatTransformNum(v float64) string {
	if math.Abs(v) < 1e-6 {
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
