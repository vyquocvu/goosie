package css

import (
	"math"
	"strconv"
	"strings"
)

var fontStretchKeywordPct = map[string]string{
	"ultra-condensed": "50%",
	"extra-condensed": "62.5%",
	"condensed":       "75%",
	"semi-condensed":  "87.5%",
	"normal":          "100%",
	"semi-expanded":   "112.5%",
	"expanded":        "125%",
	"extra-expanded":  "150%",
	"ultra-expanded":  "200%",
}

var fontSystemKeywords = map[string]bool{
	"caption": true, "icon": true, "menu": true, "message-box": true,
	"small-caption": true, "status-bar": true,
}

var fontSizeKeywords = map[string]bool{
	"xx-small": true, "x-small": true, "small": true, "medium": true,
	"large": true, "x-large": true, "xx-large": true, "xxx-large": true, "-webkit-xxx-large": true,
	"larger": true, "smaller": true,
}

func fontWideKeyword(value string) (string, bool) {
	switch v := strings.ToLower(strings.TrimSpace(value)); v {
	case "inherit", "initial", "unset", "revert", "revert-layer":
		return v, true
	}
	return "", false
}

func SplitFontTokens(s string) []string {
	return splitFontTokens(s)
}

func splitFontTokens(s string) []string {
	var out []string
	depth, start := 0, -1
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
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
	if start >= 0 {
		out = append(out, s[start:])
	}
	return out
}

func formatFontNumber(v float64) string {
	if math.Abs(v) < 1e-9 {
		v = 0
	}
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func EvalAngleDegrees(expr string) (float64, bool) {
	return evalFontCalc(expr, 2)
}

func fontNumericToken(tok string) (float64, string, bool) {
	i := 0
	if i < len(tok) && (tok[i] == '-' || tok[i] == '+') {
		i++
	}
	digits := 0
	for i < len(tok) && tok[i] >= '0' && tok[i] <= '9' {
		i++
		digits++
	}
	if i < len(tok) && tok[i] == '.' {
		i++
		for i < len(tok) && tok[i] >= '0' && tok[i] <= '9' {
			i++
			digits++
		}
	}
	if digits == 0 {
		return 0, "", false
	}
	if i < len(tok) && (tok[i] == 'e' || tok[i] == 'E') {
		j := i + 1
		if j < len(tok) && (tok[j] == '-' || tok[j] == '+') {
			j++
		}
		expDigits := 0
		for j < len(tok) && tok[j] >= '0' && tok[j] <= '9' {
			j++
			expDigits++
		}
		if expDigits > 0 {
			i = j
		}
	}
	v, err := strconv.ParseFloat(tok[:i], 64)
	if err != nil {
		return 0, "", false
	}
	return v, strings.ToLower(tok[i:]), true
}

const (
	fontCalcNumber = iota
	fontCalcPercent
	fontCalcAngle
	fontCalcLength
)

type fontCalcParser struct {
	toks        []string
	pos         int
	pctAsLength bool
}

func (p *fontCalcParser) peek() string {
	if p.pos >= len(p.toks) {
		return ""
	}
	return p.toks[p.pos]
}

func (p *fontCalcParser) next() string {
	t := p.peek()
	if t != "" {
		p.pos++
	}
	return t
}

func (p *fontCalcParser) sum() (float64, int, bool) {
	v, kind, ok := p.product()
	if !ok {
		return 0, 0, false
	}
	for {
		op := p.peek()
		if op != "+" && op != "-" {
			return v, kind, true
		}
		p.next()
		r, rk, ok := p.product()
		if !ok {
			return 0, 0, false
		}
		if rk != kind {
			if p.pctAsLength && ((kind == fontCalcPercent && rk == fontCalcLength) || (kind == fontCalcLength && rk == fontCalcPercent)) {
				kind = fontCalcLength
			} else {
				return 0, 0, false
			}
		}
		if op == "+" {
			v += r
		} else {
			v -= r
		}
	}
}

func (p *fontCalcParser) product() (float64, int, bool) {
	v, kind, ok := p.factor()
	if !ok {
		return 0, 0, false
	}
	for {
		op := p.peek()
		if op != "*" && op != "/" {
			return v, kind, true
		}
		p.next()
		r, rk, ok := p.factor()
		if !ok {
			return 0, 0, false
		}
		if op == "*" {
			switch {
			case kind == fontCalcNumber:
				kind = rk
			case rk == fontCalcNumber:
			default:
				return 0, 0, false
			}
			v *= r
			continue
		}
		if rk != fontCalcNumber || r == 0 {
			return 0, 0, false
		}
		v /= r
	}
}

func (p *fontCalcParser) factor() (float64, int, bool) {
	tok := p.next()
	if tok == "" {
		return 0, 0, false
	}
	switch tok {
	case "+":
		return p.factor()
	case "-":
		v, kind, ok := p.factor()
		return -v, kind, ok
	case "(":
		v, kind, ok := p.sum()
		if !ok || p.next() != ")" {
			return 0, 0, false
		}
		return v, kind, true
	}
	if isFontCalcFuncName(tok) && p.peek() == "(" {
		p.next()
		var args []float64
		var kinds []int
		for {
			v, kind, ok := p.sum()
			if !ok {
				return 0, 0, false
			}
			args = append(args, v)
			kinds = append(kinds, kind)
			sep := p.next()
			if sep == ")" {
				break
			}
			if sep != "," {
				return 0, 0, false
			}
		}
		return fontCalcFunction(strings.ToLower(tok), args, kinds)
	}
	v, unit, ok := fontNumericToken(tok)
	if !ok {
		return 0, 0, false
	}
	switch unit {
	case "":
		return v, fontCalcNumber, true
	case "%":
		return v, fontCalcPercent, true
	case "deg":
		return v, fontCalcAngle, true
	case "grad":
		return v * 0.9, fontCalcAngle, true
	case "rad":
		return v * 180 / math.Pi, fontCalcAngle, true
	case "turn":
		return v * 360, fontCalcAngle, true
	case "px", "em", "rem", "ex", "ch", "vw", "vh", "vmin", "vmax", "cm", "mm", "in", "pt", "pc", "q", "lh", "rlh", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax":
		return v * fontLengthFactor(unit), fontCalcLength, true
	}
	return 0, 0, false
}

func fontLengthFactor(unit string) float64 {
	switch unit {
	case "px":
		return 1
	case "em", "rem", "ex", "ch", "lh", "rlh":
		return 16
	case "pt":
		return 96.0 / 72
	case "pc":
		return 16
	case "in":
		return 96
	case "cm":
		return 96 / 2.54
	case "mm":
		return 96 / 25.4
	case "q":
		return 96 / 101.6
	}
	return 1
}

func isFontCalcFuncName(tok string) bool {
	switch strings.ToLower(tok) {
	case "calc", "min", "max", "clamp", "abs", "sign":
		return true
	}
	return false
}

func fontCalcFunction(name string, args []float64, kinds []int) (float64, int, bool) {
	switch name {
	case "calc":
		if len(args) != 1 {
			return 0, 0, false
		}
		return args[0], kinds[0], true
	case "min", "max":
		if len(args) == 0 {
			return 0, 0, false
		}
		best, kind := args[0], kinds[0]
		for i := 1; i < len(args); i++ {
			if kinds[i] != kind {
				return 0, 0, false
			}
			if (name == "min" && args[i] < best) || (name == "max" && args[i] > best) {
				best = args[i]
			}
		}
		return best, kind, true
	case "clamp":
		if len(args) != 3 || kinds[0] != kinds[1] || kinds[1] != kinds[2] {
			return 0, 0, false
		}
		lo, v, hi := args[0], args[1], args[2]
		if v < lo {
			v = lo
		}
		if v > hi {
			v = hi
		}
		return v, kinds[1], true
	case "abs":
		if len(args) != 1 {
			return 0, 0, false
		}
		return math.Abs(args[0]), kinds[0], true
	case "sign":
		if len(args) != 1 {
			return 0, 0, false
		}
		switch {
		case args[0] > 0:
			return 1, fontCalcNumber, true
		case args[0] < 0:
			return -1, fontCalcNumber, true
		}
		return 0, fontCalcNumber, true
	}
	return 0, 0, false
}

func evalFontCalcKinds(expr string, pctAsLength bool, allowed ...int) (float64, bool) {
	expr = strings.TrimSpace(expr)
	lower := strings.ToLower(expr)
	if !strings.HasPrefix(lower, "calc(") || !strings.HasSuffix(lower, ")") {
		return 0, false
	}
	inner := expr[len("calc(") : len(expr)-1]
	p := &fontCalcParser{toks: calcTokens(inner), pctAsLength: pctAsLength}
	v, kind, ok := p.sum()
	if !ok || p.pos != len(p.toks) {
		return 0, false
	}
	for _, want := range allowed {
		if kind == want {
			return v, true
		}
	}
	return 0, false
}

func evalFontCalc(expr string, unitMode int) (float64, bool) {
	switch unitMode {
	case 0:
		return evalFontCalcKinds(expr, false, fontCalcNumber)
	case 1:
		return evalFontCalcKinds(expr, true, fontCalcPercent, fontCalcLength)
	case 2:
		return evalFontCalcKinds(expr, false, fontCalcAngle)
	case 3:
		return evalFontCalcKinds(expr, false, fontCalcPercent)
	}
	return 0, false
}

func fontWeightComponent(tok string, allowAuto bool) (string, bool) {
	lower := strings.ToLower(tok)
	switch lower {
	case "normal", "bold", "bolder", "lighter":
		return lower, true
	case "auto":
		return "auto", allowAuto
	}
	if strings.HasPrefix(lower, "calc(") {
		v, ok := evalFontCalc(tok, 0)
		if !ok {
			return "", false
		}
		return "calc(" + formatFontNumber(v) + ")", true
	}
	v, unit, ok := fontNumericToken(tok)
	if !ok || unit != "" || v < 1 || v > 1000 {
		return "", false
	}
	return formatFontNumber(v), true
}

func FontWeightValue(value string, allowAuto, allowRange bool) (string, bool) {
	v := strings.TrimSpace(value)
	if kw, ok := fontWideKeyword(v); ok {
		return kw, true
	}
	tokens := splitFontTokens(v)
	if len(tokens) == 0 || len(tokens) > 2 || (len(tokens) == 2 && !allowRange) {
		return "", false
	}
	out := make([]string, 0, 2)
	for _, tok := range tokens {
		c, ok := fontWeightComponent(tok, allowAuto)
		if !ok {
			return "", false
		}
		out = append(out, c)
	}
	if len(out) == 2 && out[0] == out[1] {
		out = out[:1]
	}
	return strings.Join(out, " "), true
}

func FontWeightDescriptorValue(value string) (string, bool) {
	canonical, ok := FontWeightValue(value, true, true)
	if !ok {
		return "", false
	}
	for _, tok := range splitFontTokens(canonical) {
		if tok == "bolder" || tok == "lighter" {
			return "", false
		}
	}
	return canonical, true
}

func fontStretchComponent(tok string, allowAuto bool) (string, bool) {
	lower := strings.ToLower(tok)
	if _, ok := fontStretchKeywordPct[lower]; ok {
		return lower, true
	}
	if lower == "auto" {
		return "auto", allowAuto
	}
	if strings.HasPrefix(lower, "calc(") {
		v, ok := evalFontCalc(tok, 3)
		if !ok {
			return "", false
		}
		return "calc(" + formatFontNumber(v) + "%)", true
	}
	v, unit, ok := fontNumericToken(tok)
	if !ok || unit != "%" || v < 0 {
		return "", false
	}
	return formatFontNumber(v) + "%", true
}

func FontStretchValue(value string, allowAuto, allowRange bool) (string, bool) {
	v := strings.TrimSpace(value)
	if kw, ok := fontWideKeyword(v); ok {
		return kw, true
	}
	tokens := splitFontTokens(v)
	if len(tokens) == 0 || len(tokens) > 2 || (len(tokens) == 2 && !allowRange) {
		return "", false
	}
	out := make([]string, 0, 2)
	for _, tok := range tokens {
		c, ok := fontStretchComponent(tok, allowAuto)
		if !ok {
			return "", false
		}
		out = append(out, c)
	}
	if len(out) == 2 && out[0] == out[1] {
		out = out[:1]
	}
	return strings.Join(out, " "), true
}

func fontAngleComponent(tok string) (deg float64, calcText string, isCalc, ok bool) {
	lower := strings.ToLower(tok)
	if strings.HasPrefix(lower, "calc(") {
		v, ok := evalFontCalc(tok, 2)
		if !ok {
			return 0, "", true, false
		}
		return v, tok, true, true
	}
	v, unit, ok := fontNumericToken(tok)
	if !ok {
		return 0, "", false, false
	}
	switch unit {
	case "deg":
	case "grad":
		v = v * 0.9
	case "rad":
		v = v * 180 / math.Pi
	case "turn":
		v = v * 360
	default:
		return 0, "", false, false
	}
	return v, "", false, true
}

func FontStyleValue(value string, allowAuto, allowRange bool) (string, bool) {
	v := strings.TrimSpace(value)
	if kw, ok := fontWideKeyword(v); ok {
		return kw, true
	}
	tokens := splitFontTokens(v)
	if len(tokens) == 0 {
		return "", false
	}
	first := strings.ToLower(tokens[0])
	if first == "auto" && allowAuto && len(tokens) == 1 {
		return "auto", true
	}
	if first == "normal" || first == "italic" {
		if len(tokens) != 1 {
			return "", false
		}
		return first, true
	}
	if first != "oblique" {
		return "", false
	}
	if len(tokens) > 3 || (len(tokens) == 3 && !allowRange) {
		return "", false
	}
	angles := make([]string, 0, 2)
	values := make([]float64, 0, 2)
	for _, tok := range tokens[1:] {
		deg, calcText, isCalc, ok := fontAngleComponent(tok)
		if !ok {
			return "", false
		}
		if !isCalc && (deg < -90 || deg > 90) {
			return "", false
		}
		if isCalc {
			angles = append(angles, calcText)
		} else {
			angles = append(angles, formatFontNumber(deg)+"deg")
		}
		values = append(values, deg)
	}
	if len(values) == 2 && values[0] == values[1] && values[0] != 20 {
		angles = angles[:1]
		values = values[:1]
	}
	if len(values) == 1 && values[0] == 0 && angles[0] != "" && !strings.HasPrefix(strings.ToLower(angles[0]), "calc(") {
		return "normal", true
	}
	if len(angles) == 0 {
		return "oblique", true
	}
	return "oblique " + strings.Join(angles, " "), true
}

func quotedFontFamily(s string) bool {
	if len(s) < 1 {
		return false
	}
	q := s[0]
	if q != '\'' && q != '"' {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] == '\n' || s[i] == '\r' || s[i] == '\f' {
			return false
		}
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] == q {
			return i == len(s)-1
		}
	}
	return true
}

var fontGenericFamilies = map[string]bool{
	"serif": true, "sans-serif": true, "monospace": true, "cursive": true,
	"fantasy": true, "system-ui": true, "ui-serif": true, "ui-sans-serif": true,
	"ui-monospace": true, "ui-rounded": true, "math": true, "emoji": true, "fangsong": true,
}

func splitFontFamilyParts(value string) []string {
	var out []string
	var quote byte
	start := 0
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c == '\\' {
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
			quote = c
		case ',':
			out = append(out, value[start:i])
			start = i + 1
		}
	}
	return append(out, value[start:])
}

func FontFamilyList(value string) (string, bool) {
	v := strings.TrimSpace(value)
	if kw, ok := fontWideKeyword(v); ok {
		return kw, true
	}
	if v == "" {
		return "", false
	}
	parts := splitFontFamilyParts(v)
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return "", false
		}
		if quotedFontFamily(part) {
			out = append(out, part)
			continue
		}
		tokens := splitFontTokens(part)
		if len(tokens) == 0 {
			return "", false
		}
		if len(tokens) == 1 {
			switch strings.ToLower(tokens[0]) {
			case "inherit", "initial", "unset", "revert", "revert-layer", "revert-rule", "default":
				return "", false
			}
		}
		generics := 0
		for _, tok := range tokens {
			if !validIdent(tok) {
				return "", false
			}
			if fontGenericFamilies[strings.ToLower(tok)] {
				generics++
			}
		}
		if generics > 1 || (generics == 1 && len(tokens) != 1) {
			return "", false
		}
		out = append(out, strings.Join(tokens, " "))
	}
	return strings.Join(out, ", "), true
}

func IsFontSizeValue(value string) bool {
	return fontSizeComponent(value)
}

func fontSizeComponent(tok string) bool {
	lower := strings.ToLower(tok)
	if lower == "math" || fontSizeKeywords[lower] {
		return true
	}
	if strings.HasPrefix(lower, "calc(") {
		_, ok := evalFontCalc(tok, 1)
		return ok
	}
	parsed := ParseValue(tok)
	switch parsed.Type {
	case ValueLength:
		switch strings.ToLower(parsed.Unit) {
		case "deg", "grad", "rad", "turn", "s", "ms", "hz", "khz", "dpi", "dpcm", "dppx", "x":
			return false
		}
		return true
	case ValuePercentage:
		return true
	}
	return false
}

func fontLineHeightComponent(tok string) bool {
	lower := strings.ToLower(tok)
	if lower == "normal" {
		return true
	}
	if strings.HasPrefix(lower, "calc(") {
		_, ok := evalFontCalc(tok, 1)
		return ok
	}
	v, unit, ok := fontNumericToken(tok)
	if !ok {
		return false
	}
	if unit == "" {
		return v >= 0
	}
	if unit == "%" {
		return v >= 0
	}
	switch unit {
	case "px", "em", "rem", "ex", "ch", "vw", "vh", "vmin", "vmax", "cm", "mm", "in", "pt", "pc", "q", "lh", "rlh", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax":
		return v >= 0
	}
	return false
}

func splitFontSizeToken(tok string) (string, string, bool) {
	depth := 0
	for i := 0; i < len(tok); i++ {
		switch tok[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '/':
			if depth == 0 {
				return tok[:i], tok[i+1:], true
			}
		}
	}
	return tok, "", false
}

func FontShorthandValue(value string) (string, bool) {
	v := strings.TrimSpace(value)
	if kw, ok := fontWideKeyword(v); ok {
		return kw, true
	}
	lowerAll := strings.ToLower(v)
	if fontSystemKeywords[lowerAll] {
		return lowerAll, true
	}
	tokens := splitFontTokens(v)
	if len(tokens) < 2 {
		return "", false
	}
	sizeIdx := -1
	for i, tok := range tokens {
		sizePart, _, _ := splitFontSizeToken(tok)
		if fontSizeComponent(sizePart) {
			sizeIdx = i
			break
		}
	}
	if sizeIdx < 0 {
		return "", false
	}
	style, variant, weight, stretch := "", "", "", ""
	normals := 0
	for i := 0; i < sizeIdx; i++ {
		tok := tokens[i]
		lower := strings.ToLower(tok)
		if lower == "normal" {
			normals++
			if normals > 4 {
				return "", false
			}
			continue
		}
		if lower == "italic" || lower == "oblique" {
			if style != "" {
				return "", false
			}
			if lower == "oblique" && i+1 < sizeIdx {
				if _, ok := FontStyleValue("oblique "+tokens[i+1], false, false); ok {
					i++
					lower += " " + tokens[i]
				}
			}
			style = lower
			continue
		}
		if lower == "small-caps" {
			if variant != "" {
				return "", false
			}
			variant = lower
			continue
		}
		if c, ok := fontWeightComponent(tok, false); ok {
			if weight != "" {
				return "", false
			}
			weight = c
			continue
		}
		if c, ok := fontStretchComponent(tok, false); ok {
			if stretch != "" {
				return "", false
			}
			stretch = c
			continue
		}
		return "", false
	}
	components := normals
	for _, s := range []string{style, variant, weight, stretch} {
		if s != "" {
			components++
		}
	}
	if components > 4 {
		return "", false
	}
	sizeTok := tokens[sizeIdx]
	sizePart, linePart, hasLine := splitFontSizeToken(sizeTok)
	if !fontSizeComponent(sizePart) {
		return "", false
	}
	if hasLine && linePart == "" {
		return "", false
	}
	if !hasLine && sizeIdx+2 < len(tokens) && tokens[sizeIdx+1] == "/" {
		linePart = tokens[sizeIdx+2]
		sizeIdx += 2
	}
	if linePart != "" && !fontLineHeightComponent(linePart) {
		return "", false
	}
	familyText := strings.Join(tokens[sizeIdx+1:], " ")
	if _, ok := fontWideKeyword(familyText); ok {
		return "", false
	}
	family, ok := FontFamilyList(familyText)
	if !ok {
		return "", false
	}
	parts := make([]string, 0, 6)
	for _, p := range []string{style, variant, weight, stretch} {
		if p != "" && p != "normal" {
			parts = append(parts, p)
		}
	}
	parts = append(parts, sizePart)
	keepNormalLine := false
	if strings.EqualFold(linePart, "normal") {
		if parsed := ParseValue(sizePart); (parsed.Type == ValueLength || parsed.Type == ValuePercentage) && parsed.Num == 0 {
			keepNormalLine = true
		}
	}
	if linePart != "" && (!strings.EqualFold(linePart, "normal") || keepNormalLine) {
		parts = append(parts, "/", linePart)
	}
	parts = append(parts, family)
	return strings.Join(parts, " "), true
}
