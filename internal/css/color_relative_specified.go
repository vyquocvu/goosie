package css

import (
	"math"
	"strconv"
	"strings"
)

func extractPercentageToken(arg, colorStr string) string {
	s := strings.TrimSpace(arg)
	colorStr = strings.TrimSpace(colorStr)
	if strings.HasPrefix(s, colorStr) {
		return strings.TrimSpace(s[len(colorStr):])
	}
	if strings.HasSuffix(s, colorStr) {
		return strings.TrimSpace(s[:len(s)-len(colorStr)])
	}
	fields := splitColorFields(s)
	for _, f := range fields {
		if strings.HasSuffix(f, "%") || strings.HasPrefix(strings.ToLower(f), "calc(") {
			return f
		}
	}
	return ""
}

func SpecifiedRelativeColorString(value string) (string, bool) {
	return specifiedRelativeColorString(value, false)
}

func SpecifiedRelativeColorStringPrecise(value string) (string, bool) {
	return specifiedRelativeColorString(value, true)
}

func specifiedRelativeColorString(value string, precise bool) (string, bool) {
	s := strings.TrimSpace(value)
	open := strings.IndexByte(s, '(')
	if open < 1 || !strings.HasSuffix(s, ")") {
		return "", false
	}
	fn := strings.ToLower(strings.TrimSpace(s[:open]))
	body := s[open+1 : len(s)-1]
	if fn == "rgba" {
		fn = "rgb"
	}
	if fn == "hsla" {
		fn = "hsl"
	}
	originStr, space, chanExprs, alphaExpr, hasAlpha, ok := relativeTargetSpace(fn, body)
	if !ok {
		return "", false
	}
	preserve := preserveDecimalsForSpace(space)
	if precise {
		preserve = true
	}
	origin, okO := specifiedColorComponentMode(originStr, preserve)
	if !okO {
		origin = strings.ToLower(originStr)
	}
	parts := []string{}
	if fn == "color" {
		parts = append(parts, space)
	}
	for _, expr := range chanExprs {
		parts = append(parts, specifiedChannelToken(expr))
	}
	out := fn + "(from " + origin + " " + strings.Join(parts, " ")
	if hasAlpha {
		out += " / " + specifiedChannelToken(alphaExpr)
	}
	return out + ")", true
}

func specifiedChannelToken(expr string) string {
	e := strings.TrimSpace(expr)
	lower := strings.ToLower(e)
	if lower == "none" {
		return "none"
	}
	if strings.HasPrefix(lower, "calc(") {
		return canonicalSpecifiedCalc(e)
	}
	if strings.Contains(e, "(") {
		return e
	}
	if strings.HasSuffix(e, "%") {
		if v, err := strconv.ParseFloat(strings.TrimSuffix(e, "%"), 64); err == nil {
			return formatColorNumber(v) + "%"
		}
		return e
	}
	for _, unit := range []string{"deg", "grad", "rad", "turn"} {
		if strings.HasSuffix(lower, unit) {
			if v, err := strconv.ParseFloat(strings.TrimSuffix(lower, unit), 64); err == nil {
				return formatColorNumber(v) + unit
			}
			return e
		}
	}
	if v, err := strconv.ParseFloat(e, 64); err == nil {
		return formatColorNumber(v)
	}
	return lower
}

type calcNode struct {
	kind   string
	text   string
	val    float64
	suffix string
	kids   []*calcNode
	neg    bool
}

type calcCanonParser struct {
	tokens []string
	pos    int
}

func formatCalcNumber(v float64) string {
	return formatColorNumber(v)
}

func formatCalcReciprocal(v float64) string {
	r := math.Round((1.0/v)*1e6) / 1e6
	return formatColorNumber(r)
}

func parseCalcNumberToken(tok string) (float64, string, bool) {
	if v, err := strconv.ParseFloat(tok, 64); err == nil {
		return v, "", true
	}
	end := 0
	for end < len(tok) {
		c := tok[end]
		if (c >= '0' && c <= '9') || c == '.' || c == '+' || c == '-' {
			end++
			continue
		}
		break
	}
	if end == 0 || end >= len(tok) {
		return 0, "", false
	}
	v, err := strconv.ParseFloat(tok[:end], 64)
	if err != nil {
		return 0, "", false
	}
	return v, tok[end:], true
}

func (p *calcCanonParser) parseSum() (*calcNode, bool) {
	terms := &calcNode{kind: "sum"}
	neg := false
	if p.pos < len(p.tokens) && (p.tokens[p.pos] == "-" || p.tokens[p.pos] == "+") {
		neg = p.tokens[p.pos] == "-"
		p.pos++
	}
	for {
		term, ok := p.parseTerm()
		if !ok {
			return nil, false
		}
		term.neg = neg
		terms.kids = append(terms.kids, term)
		if p.pos >= len(p.tokens) || p.tokens[p.pos] == ")" {
			break
		}
		op := p.tokens[p.pos]
		if op != "+" && op != "-" {
			break
		}
		neg = op == "-"
		p.pos++
	}
	return terms, true
}

func (p *calcCanonParser) parseTerm() (*calcNode, bool) {
	left, ok := p.parseFactor()
	if !ok {
		return nil, false
	}
	prod := &calcNode{kind: "prod", kids: []*calcNode{left}}
	sawOp := false
	for p.pos < len(p.tokens) {
		op := p.tokens[p.pos]
		if op != "*" && op != "/" {
			break
		}
		p.pos++
		right, ok := p.parseFactor()
		if !ok {
			return nil, false
		}
		sawOp = true
		if op == "*" {
			prod.kids = append(prod.kids, right)
		} else {
			prod = &calcNode{kind: "div", kids: []*calcNode{prod, right}}
		}
	}
	if !sawOp {
		return left, true
	}
	return prod, true
}

func (p *calcCanonParser) parseFactor() (*calcNode, bool) {
	if p.pos >= len(p.tokens) {
		return nil, false
	}
	tok := p.tokens[p.pos]
	p.pos++
	if tok == "(" {
		inner, ok := p.parseSum()
		if !ok || p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return nil, false
		}
		p.pos++
		return &calcNode{kind: "paren", kids: []*calcNode{inner}}, true
	}
	if tok == "-" || tok == "+" {
		inner, ok := p.parseFactor()
		if !ok {
			return nil, false
		}
		if tok == "-" {
			if inner.kind == "num" {
				inner.val = -inner.val
				inner.neg = false
			} else {
				inner.neg = !inner.neg
			}
		}
		return inner, true
	}
	lower := strings.ToLower(tok)
	if p.pos < len(p.tokens) && p.tokens[p.pos] == "(" {
		p.pos++
		if p.pos < len(p.tokens) && p.tokens[p.pos] == ")" {
			p.pos++
			return &calcNode{kind: "func", text: lower}, true
		}
		inner, ok := p.parseSum()
		if !ok || p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return nil, false
		}
		p.pos++
		return &calcNode{kind: "func", text: lower, kids: []*calcNode{inner}}, true
	}
	if v, suffix, ok := parseCalcNumberToken(tok); ok {
		return &calcNode{kind: "num", val: v, suffix: suffix}, true
	}
	if lower != "" && lower[0] >= 'a' && lower[0] <= 'z' {
		return &calcNode{kind: "kw", text: lower}, true
	}
	return nil, false
}

func serializeCalcNode(n *calcNode) string {
	switch n.kind {
	case "num":
		if n.neg {
			return "-" + formatCalcNumber(-n.val) + n.suffix
		}
		return formatCalcNumber(n.val) + n.suffix
	case "kw":
		if n.neg {
			return "-" + n.text
		}
		return n.text
	case "paren":
		s := "(" + serializeCalcNode(n.kids[0]) + ")"
		if n.neg {
			return "-" + s
		}
		return s
	case "func":
		s := n.text + "("
		if len(n.kids) > 0 {
			s += serializeCalcNode(n.kids[0])
		}
		s += ")"
		if n.neg {
			return "-" + s
		}
		return s
	case "prod":
		return serializeCalcProd(n)
	case "div":
		a, b := n.kids[0], n.kids[1]
		if b.kind == "num" && b.suffix == "" && !b.neg && b.val != 0 && a.kind != "num" {
			s := formatCalcReciprocal(b.val) + " * " + serializeCalcNode(a)
			if n.neg {
				return "-" + s
			}
			return s
		}
		s := serializeCalcNode(a) + " / " + serializeCalcNode(b)
		if n.neg {
			return "-" + s
		}
		return s
	case "sum":
		return serializeCalcSum(n)
	}
	return ""
}

func serializeCalcProd(n *calcNode) string {
	var numVal float64
	numSuffix := ""
	hasNum := false
	var others []*calcNode
	foldOK := true
	for _, k := range n.kids {
		if k.kind == "num" && !k.neg {
			if !hasNum {
				numVal = k.val
				numSuffix = k.suffix
				hasNum = true
			} else if k.suffix == numSuffix {
				numVal *= k.val
			} else {
				foldOK = false
				others = append(others, k)
			}
		} else {
			others = append(others, k)
		}
	}
	parts := []string{}
	if hasNum && foldOK {
		parts = append(parts, formatCalcNumber(numVal)+numSuffix)
	} else if hasNum {
		parts = append(parts, formatCalcNumber(numVal)+numSuffix)
	}
	for _, k := range others {
		parts = append(parts, serializeCalcNode(k))
	}
	s := strings.Join(parts, " * ")
	if n.neg {
		return "-" + s
	}
	return s
}

func serializeCalcSum(n *calcNode) string {
	kids := make([]*calcNode, len(n.kids))
	copy(kids, n.kids)
	for i, k := range kids {
		if k.neg && k.kind == "num" && k.suffix == "" {
			kids = append([]*calcNode{k}, append(kids[:i], kids[i+1:]...)...)
			break
		}
	}
	var b strings.Builder
	for i, k := range kids {
		term := serializeCalcNode(k)
		if len(kids) > 1 && (k.kind == "prod" || k.kind == "div") {
			term = "(" + strings.TrimPrefix(term, "-") + ")"
			if k.neg {
				term = "-" + term
			}
			if i == 0 {
				b.WriteString(term)
			} else if k.neg {
				b.WriteString(" - " + strings.TrimPrefix(term, "-"))
			} else {
				b.WriteString(" + " + term)
			}
			continue
		}
		if i == 0 {
			if k.neg {
				if k.kind == "num" {
					b.WriteString("-" + formatCalcNumber(k.val) + k.suffix)
				} else if k.kind == "prod" || k.kind == "div" {
					b.WriteString("-" + term)
				} else {
					b.WriteString("-" + term)
				}
			} else {
				b.WriteString(term)
			}
		} else if k.neg {
			unsigned := term
			if k.kind == "num" {
				unsigned = formatCalcNumber(k.val) + k.suffix
			} else {
				unsigned = strings.TrimPrefix(unsigned, "-")
			}
			b.WriteString(" - " + unsigned)
		} else {
			b.WriteString(" + " + term)
		}
	}
	return b.String()
}

func canonicalSpecifiedCalc(expr string) string {
	trimmed := strings.TrimSpace(expr)
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, "var(") || strings.Contains(lower, "env(") {
		return trimmed
	}
	if !strings.HasPrefix(lower, "calc(") || !strings.HasSuffix(trimmed, ")") {
		return trimmed
	}
	inner := strings.TrimSpace(trimmed[5 : len(trimmed)-1])
	tokens := tokenizeCalc(inner)
	p := &calcCanonParser{tokens: tokens}
	node, ok := p.parseSum()
	if !ok || p.pos != len(tokens) {
		return trimmed
	}
	return "calc(" + serializeCalcNode(node) + ")"
}
