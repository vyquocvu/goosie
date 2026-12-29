package style

import (
	"math"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

func inViewport(d css.Declaration, vp Viewport) css.Declaration {
	if vp.W <= 0 || vp.H <= 0 {
		return d
	}
	v := d.Parsed
	if v.Type == css.ValueLength {
		switch v.Unit {
		case "vw", "vh", "vmin", "vmax", "svw", "svh", "dvw", "dvh", "lvw", "lvh", "vi", "vb", "svmin", "svmax", "dvmin", "dvmax", "lvmin", "lvmax":
		default:
			return d
		}
		d.Parsed = css.Value{Type: css.ValueLength, Num: float64(v.ToLengthWithContext(0, vp.W, vp.H)), Unit: "px"}
		return d
	}
	if strings.IndexAny(d.Value, "vV") < 0 || strings.IndexAny(d.Value, "0123456789") < 0 {
		return d
	}
	text, ok := css.ResolveViewportUnits(d.Value, vp.W, vp.H)
	if !ok {
		return d
	}
	d.Value = text
	d.Parsed = css.ParseValue(text)
	return d
}

func inContainerUnits(d css.Declaration, cqW, cqH float32) css.Declaration {
	if cqW <= 0 {
		cqW = 1440
	}
	if cqH <= 0 {
		cqH = 900
	}
	v := d.Parsed
	if v.Type == css.ValueLength {
		switch v.Unit {
		case "cqw", "cqi", "cqh", "cqb", "cqmin", "cqmax":
			px := v.ToLengthWithContainerContext(16, 16, cqW, cqH, cqW, cqH)
			d.Parsed = css.Value{Type: css.ValueLength, Num: float64(px), Unit: "px"}
			return d
		default:
			return d
		}
	}
	if strings.IndexAny(d.Value, "cC") < 0 || strings.IndexAny(d.Value, "0123456789") < 0 {
		return d
	}
	text, ok := css.ResolveContainerUnits(d.Value, cqW, cqH)
	if !ok {
		return d
	}
	d.Value = text
	d.Parsed = css.ParseValue(text)
	return d
}

func findNearestContainerDimensions(n *dom.Node, result map[dom.NodeID]*ComputedStyle, vp Viewport) (float32, float32) {
	contNode, contStyle := findQueryContainer(n, "", containerAxisInline, result)
	if contNode == nil || contStyle == nil {
		vw, vh := vp.W, vp.H
		if vw <= 0 {
			vw = 1440
		}
		if vh <= 0 {
			vh = 900
		}
		return vw, vh
	}
	return getContainerDimensions(contNode, contStyle, result, vp)
}

type containerAxes uint8

const (
	containerAxisInline containerAxes = 1 << iota
	containerAxisBlock
)

func findQueryContainer(n *dom.Node, name string, axes containerAxes, result map[dom.NodeID]*ComputedStyle) (*dom.Node, *ComputedStyle) {
	if n == nil {
		return nil, nil
	}
	for p := n.Parent; p != nil; p = p.Parent {
		cs := result[p.ID]
		if cs == nil || cs.Display == DisplayContents {
			continue
		}
		if name != "" && !containerNameMatches(cs.ContainerName, name) {
			continue
		}
		if axes&containerAxisBlock != 0 && cs.ContainerType != "size" {
			continue
		}
		if axes&containerAxisInline != 0 && cs.ContainerType != "inline-size" && cs.ContainerType != "size" {
			continue
		}
		return p, cs
	}
	return nil, nil
}

func findStyleContainer(n *dom.Node, name string, result map[dom.NodeID]*ComputedStyle) (*dom.Node, *ComputedStyle) {
	if n == nil {
		return nil, nil
	}
	for p := n.Parent; p != nil; p = p.Parent {
		cs := result[p.ID]
		if cs == nil {
			continue
		}
		if name != "" && !containerNameMatches(cs.ContainerName, name) {
			continue
		}
		return p, cs
	}
	return nil, nil
}

func containerNameMatches(containerName, queryName string) bool {
	for _, f := range strings.Fields(containerName) {
		if f == queryName {
			return true
		}
	}
	return false
}

func normalizeContainerName(value string) string {
	var names []string
	for _, f := range strings.Fields(value) {
		if strings.EqualFold(f, "none") {
			continue
		}
		names = append(names, f)
	}
	return strings.Join(names, " ")
}

func ContainingBlockWidth(n *dom.Node, result map[dom.NodeID]*ComputedStyle, vp Viewport) float32 {
	return getContainingBlockWidth(n, result, vp)
}

func getContainingBlockWidth(n *dom.Node, result map[dom.NodeID]*ComputedStyle, vp Viewport) float32 {
	if n == nil {
		if vp.W > 0 {
			return vp.W
		}
		return 1280
	}
	for p := n.Parent; p != nil; p = p.Parent {
		cs := result[p.ID]
		if cs == nil {
			continue
		}
		ubw := cs.UsedBorderWidths()
		padBorder := cs.PaddingLeft + cs.PaddingRight + ubw[1] + ubw[3]
		if cs.Width >= 0 {
			w := cs.Width
			if cs.BoxSizing == BoxSizingBorderBox {
				w -= padBorder
			}
			if w < 0 {
				w = 0
			}
			return w
		}
		if cs.Width <= -9000 {
			pct := -10000 - cs.Width
			base := getContainingBlockWidth(p, result, vp)
			w := pct * base / 100
			if cs.BoxSizing == BoxSizingBorderBox {
				w -= padBorder
			}
			if w < 0 {
				w = 0
			}
			return w
		}
		base := getContainingBlockWidth(p, result, vp)
		w := base - containerMargin(cs.MarginLeft, cs.MarginLeftAuto) - containerMargin(cs.MarginRight, cs.MarginRightAuto) - padBorder
		w = clampContainerExtent(w, cs.MinWidth, cs.MaxWidth, base, padBorder, cs.BoxSizing == BoxSizingBorderBox)
		if w < 0 {
			w = 0
		}
		return w
	}
	if vp.W > 0 {
		return vp.W
	}
	return 1280
}

func containerMargin(m float32, auto bool) float32 {
	if auto {
		return 0
	}
	return m
}

func clampContainerExtent(v, min, max, base, padBorder float32, borderBox bool) float32 {
	if max >= 0 || max <= -9000 {
		m := max
		if m <= -9000 {
			m = (-10000 - m) * base / 100
		}
		if borderBox {
			m -= padBorder
		}
		if v > m {
			v = m
		}
	}
	if min >= 0 || min <= -9000 {
		m := min
		if m <= -9000 {
			m = (-10000 - m) * base / 100
		}
		if borderBox {
			m -= padBorder
		}
		if v < m {
			v = m
		}
	}
	return v
}

func definiteContainingHeight(n *dom.Node, result map[dom.NodeID]*ComputedStyle, vp Viewport) (float32, bool) {
	for p := n.Parent; p != nil; p = p.Parent {
		cs := result[p.ID]
		if cs == nil {
			continue
		}
		ubw := cs.UsedBorderWidths()
		padBorder := cs.PaddingTop + cs.PaddingBottom + ubw[0] + ubw[2]
		if cs.Height >= 0 {
			h := cs.Height
			if cs.BoxSizing == BoxSizingBorderBox {
				h -= padBorder
			}
			if h < 0 {
				h = 0
			}
			return h, true
		}
		if cs.Height <= -9000 {
			var base float32
			var ok bool
			if p.Parent == nil || p.Parent.Parent == nil {
				base, ok = vp.H, true
				if base <= 0 {
					base = 900
				}
			} else {
				base, ok = definiteContainingHeight(p, result, vp)
			}
			if !ok {
				return 0, false
			}
			h := (-10000 - cs.Height) * base / 100
			if cs.BoxSizing == BoxSizingBorderBox {
				h -= padBorder
			}
			if h < 0 {
				h = 0
			}
			return h, true
		}
		return 0, false
	}
	return 0, false
}

func getContainerDimensions(n *dom.Node, cs *ComputedStyle, result map[dom.NodeID]*ComputedStyle, vp Viewport) (float32, float32) {
	return containerContentWidth(n, cs, result, vp), containerContentHeight(n, cs, result, vp)
}

func containerContentWidth(n *dom.Node, cs *ComputedStyle, result map[dom.NodeID]*ComputedStyle, vp Viewport) float32 {
	ubw := cs.UsedBorderWidths()
	padBorder := cs.PaddingLeft + cs.PaddingRight + ubw[1] + ubw[3]
	borderBox := cs.BoxSizing == BoxSizingBorderBox
	avail := getContainingBlockWidth(n, result, vp)
	var w float32
	switch {
	case cs.Width >= 0:
		w = cs.Width
		if borderBox {
			w -= padBorder
		}
	case cs.Width <= -9000:
		w = (-10000 - cs.Width) * avail / 100
		if borderBox {
			w -= padBorder
		}
	default:
		w = avail - containerMargin(cs.MarginLeft, cs.MarginLeftAuto) - containerMargin(cs.MarginRight, cs.MarginRightAuto) - padBorder
	}
	w = clampContainerExtent(w, cs.MinWidth, cs.MaxWidth, avail, padBorder, borderBox)
	if w < 0 {
		w = 0
	}
	return w
}

func containerContentHeight(n *dom.Node, cs *ComputedStyle, result map[dom.NodeID]*ComputedStyle, vp Viewport) float32 {
	ubw := cs.UsedBorderWidths()
	padBorder := cs.PaddingTop + cs.PaddingBottom + ubw[0] + ubw[2]
	borderBox := cs.BoxSizing == BoxSizingBorderBox
	var h float32
	switch {
	case cs.Height >= 0:
		h = cs.Height
		if borderBox {
			h -= padBorder
		}
	case cs.Height <= -9000:
		base, ok := definiteContainingHeight(n, result, vp)
		if !ok {
			return 0
		}
		h = (-10000 - cs.Height) * base / 100
		if borderBox {
			h -= padBorder
		}
	default:
		return 0
	}
	h = clampContainerExtent(h, cs.MinHeight, cs.MaxHeight, vp.H, padBorder, borderBox)
	if h < 0 {
		h = 0
	}
	return h
}

type containerEval struct {
	node    *dom.Node
	name    string
	hasSize bool
	width   float32
	height  float32
	style   *ComputedStyle
	result  map[dom.NodeID]*ComputedStyle
	vp      Viewport
}

func matchesContainerQuery(n *dom.Node, query string, result map[dom.NodeID]*ComputedStyle, vp Viewport) bool {
	name, cond := splitContainerName(query)
	e := containerEval{node: n, name: name, result: result, vp: vp}
	if axes := containerConditionAxes(cond); axes != 0 {
		if contNode, contStyle := findQueryContainer(n, name, axes, result); contNode != nil && contStyle != nil {
			e.hasSize = true
			e.style = contStyle
			e.width, e.height = getContainerDimensions(contNode, contStyle, result, vp)
		}
	}
	return e.condition(cond)
}

func splitContainerName(query string) (string, string) {
	query = strings.TrimSpace(query)
	i := 0
	for i < len(query) && isContainerIdentByte(query[i]) {
		i++
	}
	if i == 0 || i >= len(query) || !isContainerSpace(query[i]) {
		return "", query
	}
	token := query[:i]
	switch strings.ToLower(token) {
	case "not", "and", "or":
		return "", query
	}
	return token, strings.TrimSpace(query[i:])
}

func isContainerIdentByte(c byte) bool {
	return c == '-' || c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}

func isContainerSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

func containerConditionAxes(cond string) containerAxes {
	text := strings.ToLower(stripContainerFunctionCalls(cond, "style"))
	var axes containerAxes
	if strings.Contains(text, "width") || strings.Contains(text, "inline-size") || strings.Contains(text, "aspect-ratio") || strings.Contains(text, "orientation") {
		axes |= containerAxisInline
	}
	if strings.Contains(text, "height") || strings.Contains(text, "block-size") || strings.Contains(text, "aspect-ratio") || strings.Contains(text, "orientation") {
		axes |= containerAxisBlock
	}
	return axes
}

func stripContainerFunctionCalls(s, name string) string {
	var b strings.Builder
	lower := strings.ToLower(s)
	for i := 0; i < len(s); {
		idx := strings.Index(lower[i:], name+"(")
		if idx < 0 {
			b.WriteString(s[i:])
			break
		}
		idx += i
		b.WriteString(s[i:idx])
		end := containerMatchingParen(s, idx+len(name))
		if end < 0 {
			break
		}
		i = end + 1
	}
	return b.String()
}

func containerMatchingParen(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func (e containerEval) condition(cond string) bool {
	cond = strings.TrimSpace(cond)
	if cond == "" {
		return true
	}
	if rest, ok := trimConditionKeyword(cond, "not"); ok {
		if rest == "" || hasConditionKeyword(rest, "and") || hasConditionKeyword(rest, "or") {
			return false
		}
		return !e.operand(rest)
	}
	if parts := splitConditionKeyword(cond, "or"); len(parts) > 1 {
		if len(splitConditionKeyword(cond, "and")) > 1 {
			return false
		}
		for _, part := range parts {
			if e.operand(part) {
				return true
			}
		}
		return false
	}
	if parts := splitConditionKeyword(cond, "and"); len(parts) > 1 {
		for _, part := range parts {
			if !e.operand(part) {
				return false
			}
		}
		return true
	}
	return e.operand(cond)
}

func trimConditionKeyword(s, keyword string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) < len(keyword) || !strings.EqualFold(s[:len(keyword)], keyword) {
		return "", false
	}
	rest := s[len(keyword):]
	if rest == "" {
		return "", true
	}
	if !isContainerSpace(rest[0]) {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

func hasConditionKeyword(s, keyword string) bool {
	return len(splitConditionKeyword(s, keyword)) > 1
}

func splitConditionKeyword(s, keyword string) []string {
	var parts []string
	depth := 0
	start := 0
	i := 0
	for i < len(s) {
		switch s[i] {
		case '(':
			depth++
			i++
			continue
		case ')':
			if depth > 0 {
				depth--
			}
			i++
			continue
		}
		if depth == 0 && isContainerSpace(s[i]) {
			j := i
			for j < len(s) && isContainerSpace(s[j]) {
				j++
			}
			k := j
			for k < len(s) && !isContainerSpace(s[k]) && s[k] != '(' && s[k] != ')' {
				k++
			}
			if strings.EqualFold(s[j:k], keyword) {
				parts = append(parts, strings.TrimSpace(s[start:i]))
				i = k
				start = k
				continue
			}
			i = j
			continue
		}
		i++
	}
	return append(parts, strings.TrimSpace(s[start:]))
}

func (e containerEval) operand(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	if s[0] == '(' {
		inner, ok := stripOuterParens(s)
		if !ok {
			return false
		}
		return e.condition(inner)
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "style(") && s[len(s)-1] == ')' {
		return e.styleQuery(s[len("style(") : len(s)-1])
	}
	return e.feature(s)
}

func stripOuterParens(s string) (string, bool) {
	if len(s) < 2 || s[0] != '(' {
		return "", false
	}
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return strings.TrimSpace(s[1:i]), i == len(s)-1
			}
		}
	}
	return "", false
}

func (e containerEval) feature(s string) bool {
	if !e.hasSize || e.style == nil {
		return false
	}
	if strings.ContainsAny(s, "<>=") {
		return evalContainerRange(s, e.width, e.height, e.style, e.vp)
	}
	colon := strings.IndexByte(s, ':')
	if colon < 0 {
		return false
	}
	feature := strings.ToLower(strings.TrimSpace(s[:colon]))
	val := strings.TrimSpace(s[colon+1:])
	return evalSingleContainerFeature(feature, val, e.width, e.height, e.style, e.vp)
}

func (e containerEval) styleQuery(expr string) bool {
	_, cs := findStyleContainer(e.node, e.name, e.result)
	if cs == nil {
		return false
	}
	return evalStyleCondition(expr, cs)
}

func evalStyleCondition(expr string, cs *ComputedStyle) bool {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return true
	}
	if rest, ok := trimConditionKeyword(expr, "not"); ok {
		if rest == "" || hasConditionKeyword(rest, "and") || hasConditionKeyword(rest, "or") {
			return false
		}
		return !evalStyleOperand(rest, cs)
	}
	if parts := splitConditionKeyword(expr, "or"); len(parts) > 1 {
		if len(splitConditionKeyword(expr, "and")) > 1 {
			return false
		}
		for _, part := range parts {
			if evalStyleOperand(part, cs) {
				return true
			}
		}
		return false
	}
	if parts := splitConditionKeyword(expr, "and"); len(parts) > 1 {
		for _, part := range parts {
			if !evalStyleOperand(part, cs) {
				return false
			}
		}
		return true
	}
	return evalStyleOperand(expr, cs)
}

func evalStyleOperand(expr string, cs *ComputedStyle) bool {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return false
	}
	if expr[0] == '(' {
		inner, ok := stripOuterParens(expr)
		if !ok {
			return false
		}
		return evalStyleCondition(inner, cs)
	}
	colon := strings.IndexByte(expr, ':')
	if colon < 0 {
		prop := strings.TrimSpace(expr)
		if !strings.HasPrefix(prop, "--") {
			return false
		}
		_, ok := cs.Custom[prop]
		return ok
	}
	prop := strings.TrimSpace(expr[:colon])
	val := strings.TrimSpace(expr[colon+1:])
	if !strings.HasPrefix(prop, "--") {
		return false
	}
	actual, ok := cs.Custom[prop]
	if !ok {
		return false
	}
	actual = resolveStyleCustom(cs, actual, 0)
	return normalizeStyleValue(actual) == normalizeStyleValue(val)
}

func resolveStyleCustom(cs *ComputedStyle, value string, depth int) string {
	if depth > 8 {
		return value
	}
	for {
		i := strings.Index(value, "var(")
		if i < 0 {
			return value
		}
		end := containerMatchingParen(value, i+len("var(")-1)
		if end < 0 {
			return value
		}
		inner := value[i+len("var(") : end]
		name, fallback := inner, ""
		if c := strings.IndexByte(inner, ','); c >= 0 {
			name, fallback = inner[:c], inner[c+1:]
		}
		name = strings.TrimSpace(name)
		repl, ok := cs.Custom[name]
		if !ok {
			repl = fallback
		}
		repl = resolveStyleCustom(cs, repl, depth+1)
		value = value[:i] + repl + value[end+1:]
	}
}

func normalizeStyleValue(v string) string {
	return strings.Join(strings.Fields(v), " ")
}

func evalSingleContainerFeature(feature, val string, w, h float32, cs *ComputedStyle, vp Viewport) bool {
	switch feature {
	case "min-width", "min-inline-size":
		if px, ok := containerLength(val, cs, vp); ok {
			return w >= px
		}
	case "max-width", "max-inline-size":
		if px, ok := containerLength(val, cs, vp); ok {
			return w <= px
		}
	case "width", "inline-size":
		if px, ok := containerLength(val, cs, vp); ok {
			return float32(math.Abs(float64(w-px))) < 0.5
		}
	case "min-height", "min-block-size":
		if px, ok := containerLength(val, cs, vp); ok {
			return h >= px
		}
	case "max-height", "max-block-size":
		if px, ok := containerLength(val, cs, vp); ok {
			return h <= px
		}
	case "height", "block-size":
		if px, ok := containerLength(val, cs, vp); ok {
			return float32(math.Abs(float64(h-px))) < 0.5
		}
	case "orientation":
		v := strings.ToLower(strings.TrimSpace(val))
		if v == "portrait" {
			return h > w
		} else if v == "landscape" {
			return w >= h
		}
	case "min-aspect-ratio":
		if ratio, ok := parseContainerRatio(val); ok {
			return containerAspect(w, h) >= ratio
		}
	case "max-aspect-ratio":
		if ratio, ok := parseContainerRatio(val); ok {
			return containerAspect(w, h) <= ratio
		}
	case "aspect-ratio":
		if ratio, ok := parseContainerRatio(val); ok {
			return float32(math.Abs(float64(containerAspect(w, h)-ratio))) < 0.01
		}
	}
	return false
}

func parseContainerRatio(val string) (float32, bool) {
	val = strings.TrimSpace(val)
	if val == "" {
		return 0, false
	}
	if i := strings.IndexByte(val, '/'); i >= 0 {
		num, errNum := strconv.ParseFloat(strings.TrimSpace(val[:i]), 32)
		den, errDen := strconv.ParseFloat(strings.TrimSpace(val[i+1:]), 32)
		if errNum != nil || errDen != nil || den <= 0 {
			return 0, false
		}
		return float32(num / den), true
	}
	f, err := strconv.ParseFloat(val, 32)
	if err != nil {
		return 0, false
	}
	return float32(f), true
}

func containerAspect(w, h float32) float32 {
	if h <= 0 {
		if w > 0 {
			return math.MaxFloat32
		}
		return 0
	}
	return w / h
}

func evalContainerRange(expr string, w, h float32, cs *ComputedStyle, vp Viewport) bool {
	tokens, ops := splitContainerRange(expr)
	if len(tokens) == 2 && len(ops) == 1 {
		featIdx, valIdx := 0, 1
		if !isContainerFeatureName(tokens[0]) {
			if !isContainerFeatureName(tokens[1]) {
				return false
			}
			featIdx, valIdx = 1, 0
		}
		op := ops[0]
		if featIdx == 1 {
			op = flipContainerOp(op)
		}
		return compareContainerFeature(tokens[featIdx], op, tokens[valIdx], w, h, cs, vp)
	}
	if len(tokens) == 3 && len(ops) == 2 {
		if !isContainerFeatureName(tokens[1]) {
			return false
		}
		return compareContainerFeature(tokens[1], flipContainerOp(ops[0]), tokens[0], w, h, cs, vp) &&
			compareContainerFeature(tokens[1], ops[1], tokens[2], w, h, cs, vp)
	}
	return false
}

func splitContainerRange(expr string) ([]string, []string) {
	var tokens []string
	var ops []string
	start := 0
	i := 0
	for i < len(expr) {
		if expr[i] == '<' || expr[i] == '>' || expr[i] == '=' {
			if token := strings.TrimSpace(expr[start:i]); token != "" {
				tokens = append(tokens, token)
			}
			opStart := i
			for i < len(expr) && (expr[i] == '<' || expr[i] == '>' || expr[i] == '=') {
				i++
			}
			ops = append(ops, expr[opStart:i])
			start = i
			continue
		}
		i++
	}
	if token := strings.TrimSpace(expr[start:]); token != "" {
		tokens = append(tokens, token)
	}
	return tokens, ops
}

func compareContainerFeature(name, op, val string, w, h float32, cs *ComputedStyle, vp Viewport) bool {
	dim, ok := containerFeatureValue(name, w, h)
	if !ok {
		return false
	}
	var target float32
	if strings.EqualFold(strings.TrimSpace(name), "aspect-ratio") {
		target, ok = parseContainerRatio(val)
	} else {
		target, ok = containerLength(val, cs, vp)
	}
	if !ok {
		return false
	}
	return compareDim(dim, op, target)
}

func isContainerFeatureName(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "width", "inline-size", "height", "block-size", "aspect-ratio":
		return true
	}
	return false
}

func containerFeatureValue(name string, w, h float32) (float32, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "width", "inline-size":
		return w, true
	case "height", "block-size":
		return h, true
	case "aspect-ratio":
		return containerAspect(w, h), true
	}
	return 0, false
}

func flipContainerOp(op string) string {
	switch op {
	case "<":
		return ">"
	case "<=":
		return ">="
	case ">":
		return "<"
	case ">=":
		return "<="
	}
	return op
}

func compareDim(dim float32, op string, target float32) bool {
	switch op {
	case "<":
		return dim < target
	case "<=":
		return dim <= target
	case ">":
		return dim > target
	case ">=":
		return dim >= target
	case "=", "==":
		return float32(math.Abs(float64(dim-target))) < 0.5
	}
	return false
}

func containerLength(val string, cs *ComputedStyle, vp Viewport) (float32, bool) {
	val = strings.TrimSpace(val)
	if val == "" {
		return 0, false
	}
	v := css.ParseValue(val)
	switch v.Type {
	case css.ValueLength, css.ValueNumber, css.ValueFunc:
		em, root := float32(16), float32(16)
		if cs != nil {
			if cs.FontSize > 0 {
				em = cs.FontSize
			}
			if cs.rootFontSize > 0 {
				root = cs.rootFontSize
			}
		}
		return v.ToLengthWithFullContext(em, root, vp.W, vp.H), true
	}
	return 0, false
}
