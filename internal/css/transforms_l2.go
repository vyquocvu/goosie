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

func ParseRotateProperty(value string) (specified, computed string, ok bool) {
	v := strings.TrimSpace(value)
	if v == "" || strings.ContainsRune(v, ',') {
		return "", "", false
	}
	if strings.EqualFold(v, "none") {
		return "none", "none", true
	}
	tokens := splitTopLevelCSSValues(v)
	if len(tokens) == 0 || len(tokens) > 4 {
		return "", "", false
	}
	angleIdx := -1
	var angleSpec, angleComp string
	for i, tok := range tokens {
		if spec, comp, isAng := parseAngleToken(tok); isAng {
			if angleIdx >= 0 {
				return "", "", false
			}
			angleIdx = i
			angleSpec = spec
			angleComp = comp
		}
	}
	if angleIdx < 0 {
		return "", "", false
	}
	if len(tokens) == 1 {
		return angleSpec, angleComp, true
	}
	var axis []string
	for i, tok := range tokens {
		if i != angleIdx {
			axis = append(axis, tok)
		}
	}
	if len(axis) == 1 {
		ax := strings.ToLower(axis[0])
		switch ax {
		case "x", "y":
			return ax + " " + angleSpec, ax + " " + angleComp, true
		case "z":
			return angleSpec, angleComp, true
		default:
			return "", "", false
		}
	}
	if len(axis) != 3 {
		return "", "", false
	}
	var vals [3]float64
	var specs [3]string
	hasCalc := false
	for i, tok := range axis {
		n, isCalc, valid := parseRotateAxisNumber(tok)
		if !valid {
			return "", "", false
		}
		vals[i] = n
		if isCalc {
			hasCalc = true
			specs[i] = "calc(" + formatTransformScalar(n) + ")"
		} else {
			specs[i] = formatTransformScalar(n)
		}
	}
	if !hasCalc {
		if vals[0] == 0 && vals[1] == 0 && vals[2] > 0 {
			return angleSpec, angleComp, true
		}
		if vals[0] > 0 && vals[1] == 0 && vals[2] == 0 {
			return "x " + angleSpec, "x " + angleComp, true
		}
		if vals[0] == 0 && vals[1] > 0 && vals[2] == 0 {
			return "y " + angleSpec, "y " + angleComp, true
		}
	}
	spec := specs[0] + " " + specs[1] + " " + specs[2] + " " + angleSpec
	comp := formatTransformScalar(vals[0]) + " " + formatTransformScalar(vals[1]) + " " + formatTransformScalar(vals[2]) + " " + angleComp
	return spec, comp, true
}

func parseRotateAxisNumber(tok string) (val float64, isCalc, ok bool) {
	tok = strings.TrimSpace(tok)
	if strings.ContainsRune(tok, '%') {
		return 0, false, false
	}
	lower := strings.ToLower(tok)
	if strings.HasPrefix(lower, "calc(") && strings.HasSuffix(tok, ")") {
		p := calcExprParser{src: tok[5 : len(tok)-1]}
		v, valid := p.parseAddSub()
		p.skipWS()
		if !valid || p.pos != len(p.src) || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false, false
		}
		return v, true, true
	}
	n, err := strconv.ParseFloat(tok, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, false, false
	}
	return n, false, true
}

func parseAngleToken(tok string) (spec, comp string, ok bool) {
	tok = strings.TrimSpace(tok)
	lower := strings.ToLower(tok)
	if strings.HasPrefix(lower, "calc(") && strings.HasSuffix(tok, ")") {
		p := angleCalcParser{src: tok[5 : len(tok)-1]}
		deg, valid := p.parseAddSub()
		p.skipWS()
		if !valid || p.pos != len(p.src) || math.IsNaN(deg) || math.IsInf(deg, 0) {
			return "", "", false
		}
		comp = formatAngleDeg(deg)
		return "calc(" + comp + ")", comp, true
	}
	deg, valid := parsePlainAngle(lower)
	if !valid {
		return "", "", false
	}
	return lower, formatAngleDeg(deg), true
}

func parsePlainAngle(lower string) (float64, bool) {
	switch {
	case strings.HasSuffix(lower, "turn"):
		n, err := strconv.ParseFloat(lower[:len(lower)-4], 64)
		return n * 360, err == nil
	case strings.HasSuffix(lower, "grad"):
		n, err := strconv.ParseFloat(lower[:len(lower)-4], 64)
		return n * 0.9, err == nil
	case strings.HasSuffix(lower, "rad"):
		n, err := strconv.ParseFloat(lower[:len(lower)-3], 64)
		return n * 180 / math.Pi, err == nil
	case strings.HasSuffix(lower, "deg"):
		n, err := strconv.ParseFloat(lower[:len(lower)-3], 64)
		return n, err == nil
	default:
		return 0, false
	}
}

func formatAngleDeg(deg float64) string {
	if math.Abs(deg) < 1e-6 {
		return "0deg"
	}
	s := strconv.FormatFloat(deg, 'f', 4, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "-0" || s == "" {
		return "0deg"
	}
	return s + "deg"
}

type angleCalcParser struct {
	src string
	pos int
}

func (p *angleCalcParser) skipWS() {
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' {
			p.pos++
			continue
		}
		break
	}
}

func (p *angleCalcParser) parseAddSub() (float64, bool) {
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
		if op != '+' && op != '-' {
			return left, true
		}
		if p.pos == 0 || (p.src[p.pos-1] != ' ' && p.src[p.pos-1] != '\t') || p.pos+1 >= len(p.src) || (p.src[p.pos+1] != ' ' && p.src[p.pos+1] != '\t') {
			return left, true
		}
		p.pos++
		right, ok := p.parsePrimary()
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

func (p *angleCalcParser) parsePrimary() (float64, bool) {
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
	for p.pos < len(p.src) && p.src[p.pos] != ' ' && p.src[p.pos] != '\t' && p.src[p.pos] != ')' {
		p.pos++
	}
	tok := strings.ToLower(p.src[start:p.pos])
	return parsePlainAngle(tok)
}

type lenPctVal struct {
	px     float64
	pct    float64
	num    float64
	hasPx  bool
	hasPct bool
	isNum  bool
	isCalc bool
}

func (v lenPctVal) isZero() bool {
	if v.hasPct {
		return math.Abs(v.pct) < 1e-9 && (!v.hasPx || math.Abs(v.px) < 1e-9)
	}
	return math.Abs(v.px) < 1e-9
}

func (v lenPctVal) formatBody() string {
	switch {
	case v.hasPct && v.hasPx:
		if v.px < 0 {
			return formatTransformScalar(v.pct) + "% - " + formatTransformScalar(-v.px) + "px"
		}
		return formatTransformScalar(v.pct) + "% + " + formatTransformScalar(v.px) + "px"
	case v.hasPct:
		return formatTransformScalar(v.pct) + "%"
	default:
		return formatTransformScalar(v.px) + "px"
	}
}

func (v lenPctVal) formatSpecified() string {
	body := v.formatBody()
	if v.isCalc {
		return "calc(" + body + ")"
	}
	return body
}

func (v lenPctVal) formatComputed() string {
	if v.hasPct && v.hasPx {
		return "calc(" + v.formatBody() + ")"
	}
	return v.formatBody()
}

func ParseTranslateProperty(value string) (string, string, bool) {
	v := strings.TrimSpace(value)
	if v == "" || strings.ContainsRune(v, ',') {
		return "", "", false
	}
	if strings.EqualFold(v, "none") {
		return "none", "none", true
	}
	tokens := splitTopLevelCSSValues(v)
	if len(tokens) < 1 || len(tokens) > 3 {
		return "", "", false
	}
	vals := make([]lenPctVal, len(tokens))
	for i, tok := range tokens {
		val, ok := parseTranslateComponent(tok, i == 2)
		if !ok {
			return "", "", false
		}
		vals[i] = val
	}
	if len(vals) == 3 && !vals[2].hasPct && vals[2].isZero() && !vals[2].isCalc {
		vals = vals[:2]
	}
	specParts := make([]string, len(vals))
	compParts := make([]string, len(vals))
	for i, val := range vals {
		specParts[i] = val.formatSpecified()
		compParts[i] = val.formatComputed()
	}
	return strings.Join(specParts, " "), strings.Join(compParts, " "), true
}

func parseTranslateComponent(tok string, forbidPct bool) (lenPctVal, bool) {
	tok = strings.TrimSpace(tok)
	lower := strings.ToLower(tok)
	if strings.HasPrefix(lower, "calc(") && strings.HasSuffix(tok, ")") {
		p := lenPctCalcParser{src: tok[5 : len(tok)-1]}
		v, ok := p.parseAddSub()
		p.skipWS()
		if !ok || p.pos != len(p.src) || v.isNum {
			return lenPctVal{}, false
		}
		if forbidPct && v.hasPct {
			return lenPctVal{}, false
		}
		if math.IsNaN(v.px) || math.IsInf(v.px, 0) || math.IsNaN(v.pct) || math.IsInf(v.pct, 0) {
			return lenPctVal{}, false
		}
		v.isCalc = true
		return v, true
	}
	v, ok := parsePlainLenPct(lower)
	if !ok || v.isNum {
		if ok && v.isNum && v.num == 0 {
			return lenPctVal{px: 0, hasPx: true}, true
		}
		return lenPctVal{}, false
	}
	if forbidPct && v.hasPct {
		return lenPctVal{}, false
	}
	return v, true
}

func parsePlainLenPct(tok string) (lenPctVal, bool) {
	if tok == "" {
		return lenPctVal{}, false
	}
	if strings.HasSuffix(tok, "%") {
		n, err := strconv.ParseFloat(tok[:len(tok)-1], 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return lenPctVal{}, false
		}
		return lenPctVal{pct: n, hasPct: true}, true
	}
	if strings.HasSuffix(tok, "px") {
		n, err := strconv.ParseFloat(tok[:len(tok)-2], 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return lenPctVal{}, false
		}
		return lenPctVal{px: n, hasPx: true}, true
	}
	if strings.HasSuffix(tok, "pt") {
		n, err := strconv.ParseFloat(tok[:len(tok)-2], 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return lenPctVal{}, false
		}
		return lenPctVal{px: n * 96.0 / 72.0, hasPx: true}, true
	}
	if strings.HasSuffix(tok, "pc") {
		n, err := strconv.ParseFloat(tok[:len(tok)-2], 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return lenPctVal{}, false
		}
		return lenPctVal{px: n * 16.0, hasPx: true}, true
	}
	if strings.HasSuffix(tok, "in") {
		n, err := strconv.ParseFloat(tok[:len(tok)-2], 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return lenPctVal{}, false
		}
		return lenPctVal{px: n * 96.0, hasPx: true}, true
	}
	if strings.HasSuffix(tok, "cm") {
		n, err := strconv.ParseFloat(tok[:len(tok)-2], 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return lenPctVal{}, false
		}
		return lenPctVal{px: n * 96.0 / 2.54, hasPx: true}, true
	}
	if strings.HasSuffix(tok, "mm") {
		n, err := strconv.ParseFloat(tok[:len(tok)-2], 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return lenPctVal{}, false
		}
		return lenPctVal{px: n * 96.0 / 25.4, hasPx: true}, true
	}
	n, err := strconv.ParseFloat(tok, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return lenPctVal{}, false
	}
	return lenPctVal{num: n, isNum: true}, true
}

type lenPctCalcParser struct {
	src string
	pos int
}

func (p *lenPctCalcParser) skipWS() {
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' {
			p.pos++
			continue
		}
		break
	}
}

func (p *lenPctCalcParser) parseAddSub() (lenPctVal, bool) {
	left, ok := p.parseMulDiv()
	if !ok {
		return lenPctVal{}, false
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
		if !ok || left.isNum != right.isNum {
			return lenPctVal{}, false
		}
		if left.isNum {
			if op == '+' {
				left.num += right.num
			} else {
				left.num -= right.num
			}
			continue
		}
		if op == '+' {
			left.px += right.px
			left.pct += right.pct
		} else {
			left.px -= right.px
			left.pct -= right.pct
		}
		left.hasPx = left.hasPx || right.hasPx
		left.hasPct = left.hasPct || right.hasPct
	}
}

func (p *lenPctCalcParser) parseMulDiv() (lenPctVal, bool) {
	left, ok := p.parsePrimary()
	if !ok {
		return lenPctVal{}, false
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
			return lenPctVal{}, false
		}
		if op == '*' {
			if left.isNum && right.isNum {
				left.num *= right.num
			} else if right.isNum {
				left.px *= right.num
				left.pct *= right.num
			} else if left.isNum {
				scale := left.num
				left = right
				left.px *= scale
				left.pct *= scale
			} else {
				return lenPctVal{}, false
			}
		} else {
			if !right.isNum || right.num == 0 {
				return lenPctVal{}, false
			}
			if left.isNum {
				left.num /= right.num
			} else {
				left.px /= right.num
				left.pct /= right.num
			}
		}
	}
}

func (p *lenPctCalcParser) parsePrimary() (lenPctVal, bool) {
	p.skipWS()
	if p.pos >= len(p.src) {
		return lenPctVal{}, false
	}
	if p.src[p.pos] == '(' {
		p.pos++
		v, ok := p.parseAddSub()
		p.skipWS()
		if !ok || p.pos >= len(p.src) || p.src[p.pos] != ')' {
			return lenPctVal{}, false
		}
		p.pos++
		return v, true
	}
	start := p.pos
	for p.pos < len(p.src) && p.src[p.pos] != ' ' && p.src[p.pos] != '\t' && p.src[p.pos] != ')' && p.src[p.pos] != '*' && p.src[p.pos] != '/' {
		p.pos++
	}
	return parsePlainLenPct(strings.ToLower(p.src[start:p.pos]))
}

func parsePosOffset(tok string) (float32, bool, string, bool) {
	lower := strings.ToLower(strings.TrimSpace(tok))
	if lower == "0" {
		return 0, false, "0px", true
	}
	v, ok := parsePlainLenPct(lower)
	if !ok || v.isNum {
		return 0, false, "", false
	}
	if v.hasPct {
		return float32(v.pct), true, formatTransformScalar(v.pct) + "%", true
	}
	return float32(v.px), false, formatTransformScalar(v.px) + "px", true
}

func parsePosSingleValue(tok string) (spec string, ox, oy float32, oxPct, oyPct, ok bool) {
	lower := strings.ToLower(tok)
	switch lower {
	case "left":
		return "left center", 0, 50, true, true, true
	case "center":
		return "center center", 50, 50, true, true, true
	case "right":
		return "right center", 100, 50, true, true, true
	case "top":
		return "center top", 50, 0, true, true, true
	case "bottom":
		return "center bottom", 50, 100, true, true, true
	default:
		v, isPct, s, valid := parsePosOffset(lower)
		if !valid {
			return "", 0, 0, false, false, false
		}
		return s + " center", v, 50, isPct, true, true
	}
}

func isHorizKW(s string) bool { return s == "left" || s == "right" }
func isVertKW(s string) bool  { return s == "top" || s == "bottom" }

func ParsePerspectiveOriginProperty(value string) (string, TransformOrigin, bool) {
	v := strings.TrimSpace(value)
	if v == "" || strings.ContainsRune(v, ',') {
		return "", TransformOrigin{}, false
	}
	tokens := splitTopLevelCSSValues(v)
	switch len(tokens) {
	case 1:
		spec, ox, oy, oxPct, oyPct, ok := parsePosSingleValue(tokens[0])
		if !ok {
			return "", TransformOrigin{}, false
		}
		return spec, TransformOrigin{X: ox, Y: oy, XIsPct: oxPct, YIsPct: oyPct}, true
	case 2:
		a := strings.ToLower(tokens[0])
		b := strings.ToLower(tokens[1])
		aIsH, aIsV, aIsC := isHorizKW(a), isVertKW(a), a == "center"
		bIsH, bIsV, bIsC := isHorizKW(b), isVertKW(b), b == "center"
		if (aIsH && bIsH) || (aIsV && bIsV) {
			return "", TransformOrigin{}, false
		}
		if (aIsV && !bIsV) || (aIsC && bIsH) {
			if aIsV && !bIsH && !bIsC {
				return "", TransformOrigin{}, false
			}
			a, b = b, a
			aIsH, aIsV, aIsC = isHorizKW(a), isVertKW(a), a == "center"
			bIsH, bIsV, bIsC = isHorizKW(b), isVertKW(b), b == "center"
		}
		if bIsH || aIsV {
			return "", TransformOrigin{}, false
		}
		var ox, oy float32
		var oxPct, oyPct bool
		var sa, sb string
		switch {
		case a == "left":
			sa, ox, oxPct = "left", 0, true
		case a == "center":
			sa, ox, oxPct = "center", 50, true
		case a == "right":
			sa, ox, oxPct = "right", 100, true
		default:
			val, pct, str, ok := parsePosOffset(a)
			if !ok {
				return "", TransformOrigin{}, false
			}
			sa, ox, oxPct = str, val, pct
		}
		switch {
		case b == "top":
			sb, oy, oyPct = "top", 0, true
		case b == "center":
			sb, oy, oyPct = "center", 50, true
		case b == "bottom":
			sb, oy, oyPct = "bottom", 100, true
		default:
			val, pct, str, ok := parsePosOffset(b)
			if !ok {
				return "", TransformOrigin{}, false
			}
			sb, oy, oyPct = str, val, pct
		}
		return sa + " " + sb, TransformOrigin{X: ox, Y: oy, XIsPct: oxPct, YIsPct: oyPct}, true
	case 4:
		k1 := strings.ToLower(tokens[0])
		k2 := strings.ToLower(tokens[2])
		if isVertKW(k1) && isHorizKW(k2) {
			tokens[0], tokens[1], tokens[2], tokens[3] = tokens[2], tokens[3], tokens[0], tokens[1]
			k1, k2 = k2, k1
		}
		if !isHorizKW(k1) || !isVertKW(k2) {
			return "", TransformOrigin{}, false
		}
		_, _, s1, ok1 := parsePosOffset(tokens[1])
		_, _, s2, ok2 := parsePosOffset(tokens[3])
		if !ok1 || !ok2 {
			return "", TransformOrigin{}, false
		}
		v1, pct1, _, _ := parsePosOffset(tokens[1])
		v2, pct2, _, _ := parsePosOffset(tokens[3])
		o := TransformOrigin{X: v1, Y: v2, XIsPct: pct1, YIsPct: pct2}
		if k1 == "right" {
			o.X = 100 - v1
			if !pct1 {
				o.X = -v1
			}
		}
		if k2 == "bottom" {
			o.Y = 100 - v2
			if !pct2 {
				o.Y = -v2
			}
		}
		return k1 + " " + s1 + " " + k2 + " " + s2, o, true
	default:
		return "", TransformOrigin{}, false
	}
}

func ParseTransformOriginProperty(value string) (string, TransformOrigin, bool) {
	v := strings.TrimSpace(value)
	if v == "" || strings.ContainsRune(v, ',') {
		return "", TransformOrigin{}, false
	}
	tokens := splitTopLevelCSSValues(v)
	switch len(tokens) {
	case 1, 2:
		return ParsePerspectiveOriginProperty(v)
	case 3:
		spec2, o, ok := ParsePerspectiveOriginProperty(tokens[0] + " " + tokens[1])
		if !ok {
			return "", TransformOrigin{}, false
		}
		z, zPct, zs, zOK := parsePosOffset(tokens[2])
		if !zOK || zPct {
			return "", TransformOrigin{}, false
		}
		o.Z = z
		return spec2 + " " + zs, o, true
	default:
		return "", TransformOrigin{}, false
	}
}
