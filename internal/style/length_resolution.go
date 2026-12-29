package style

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

const MarginAuto float32 = -1

type marginGroup struct {
	Top, Right, Bottom, Left       float32
	TopAuto, RightAuto, BottomAuto bool
	LeftAuto                       bool
}

type paddingGroup struct {
	Top, Right, Bottom, Left float32
}

type insetGroup struct {
	Top, Right, Bottom, Left float32
	HasTop, HasRight         bool
	HasBottom, HasLeft       bool
}

func readMarginGroup(cs *ComputedStyle) marginGroup {
	return marginGroup{
		Top: cs.MarginTop, Right: cs.MarginRight, Bottom: cs.MarginBottom, Left: cs.MarginLeft,
		TopAuto: cs.MarginTopAuto, RightAuto: cs.MarginRightAuto,
		BottomAuto: cs.MarginBottomAuto, LeftAuto: cs.MarginLeftAuto,
	}
}

func (cs *ComputedStyle) writeMarginGroup(g marginGroup) {
	cs.MarginTop, cs.MarginRight, cs.MarginBottom, cs.MarginLeft = g.Top, g.Right, g.Bottom, g.Left
	cs.MarginTopAuto, cs.MarginRightAuto = g.TopAuto, g.RightAuto
	cs.MarginBottomAuto, cs.MarginLeftAuto = g.BottomAuto, g.LeftAuto
}

func readPaddingGroup(cs *ComputedStyle) paddingGroup {
	return paddingGroup{cs.PaddingTop, cs.PaddingRight, cs.PaddingBottom, cs.PaddingLeft}
}

func (cs *ComputedStyle) writePaddingGroup(g paddingGroup) {
	cs.PaddingTop, cs.PaddingRight, cs.PaddingBottom, cs.PaddingLeft = g.Top, g.Right, g.Bottom, g.Left
}

func readInsetGroup(cs *ComputedStyle) insetGroup {
	return insetGroup{cs.Top, cs.Right, cs.Bottom, cs.Left, cs.HasTop, cs.HasRight, cs.HasBottom, cs.HasLeft}
}

func (cs *ComputedStyle) writeInsetGroup(g insetGroup) {
	cs.Top, cs.Right, cs.Bottom, cs.Left = g.Top, g.Right, g.Bottom, g.Left
	cs.HasTop, cs.HasRight, cs.HasBottom, cs.HasLeft = g.HasTop, g.HasRight, g.HasBottom, g.HasLeft
}

func valueIsAuto(v css.Value) bool {
	return v.Type == css.ValueKeyword && (v.Str == "auto" || v.Str == "")
}

func strIsAuto(s string) bool {
	return valueIsAuto(css.ParseValue(s))
}

func logicalPair(v string, auto, fontSize float32, rootFontSize ...float32) (float32, float32) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	if len(parts) == 0 {
		return auto, auto
	}
	a := resolveLengthEm(css.ParseValue(parts[0]), auto, fontSize, rootFontSize...)
	if len(parts) < 2 {
		return a, a
	}
	return a, resolveLengthEm(css.ParseValue(parts[1]), auto, fontSize, rootFontSize...)
}

func splitTopLevelSpace(v string) []string {
	return splitTopLevelSpaceBuf(v, nil)
}

func splitTopLevelSpaceBuf(v string, out []string) []string {
	depth, start := 0, -1
	for i := 0; i < len(v); i++ {
		switch c := v[i]; c {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ' ', '\t', '\n', '\r', '\f':
			if depth == 0 {
				if start >= 0 {
					out = append(out, v[start:i])
					start = -1
				}
				continue
			}
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		out = append(out, v[start:])
	}
	return out
}

func againstOwnFont(prop string) bool {
	switch prop {
	case "width", "height", "min-width", "min-height", "max-width", "max-height",
		"inline-size", "block-size", "min-inline-size", "min-block-size", "max-inline-size", "max-block-size",
		"margin", "margin-top", "margin-right", "margin-bottom", "margin-left",
		"margin-block", "margin-block-start", "margin-block-end",
		"margin-inline", "margin-inline-start", "margin-inline-end",
		"padding", "padding-top", "padding-right", "padding-bottom", "padding-left",
		"padding-block", "padding-block-start", "padding-block-end",
		"padding-inline", "padding-inline-start", "padding-inline-end",
		"top", "right", "bottom", "left",
		"inset", "inset-block", "inset-block-start", "inset-block-end",
		"inset-inline", "inset-inline-start", "inset-inline-end":
		return true
	}
	return false
}

type deferredLengthExpr struct {
	fn, str    string
	em, rem    float32
	hasPercent bool
}

type DeferredLength struct {
	expr *deferredLengthExpr
	Set  bool
}

func deferPercentFunc(v css.Value, fontSize float32, rootFontSize ...float32) (DeferredLength, bool) {
	if v.Type == css.ValueFunc && v.FuncHasPercent() {
		rem := float32(16)
		if len(rootFontSize) > 0 && rootFontSize[0] > 0 {
			rem = rootFontSize[0]
		}
		return DeferredLength{
			expr: &deferredLengthExpr{fn: v.Func, str: v.Str, em: fontSize, rem: rem, hasPercent: true},
			Set:  true,
		}, true
	}
	return DeferredLength{}, false
}

func (d DeferredLength) Equal(other DeferredLength) bool {
	if d.Set != other.Set {
		return false
	}
	if d.expr == other.expr {
		return true
	}
	if d.expr == nil || other.expr == nil {
		return false
	}
	return *d.expr == *other.expr
}

func (d DeferredLength) FuncHasPercent() bool {
	return d.Set && d.expr != nil && d.expr.hasPercent
}

func (d DeferredLength) Resolve(base, vw, vh float32) (float32, bool) {
	if !d.Set || d.expr == nil {
		return 0, false
	}
	return css.EvalFuncWithBaseAndRem(d.expr.fn, d.expr.str, d.expr.em, d.expr.rem, vw, vh, base)
}

func resolveMaxLength(v css.Value, fontSize float32, rootFontSize ...float32) float32 {
	if v.Type == css.ValueKeyword && v.Str == "none" {
		return -1
	}
	return resolveLengthEm(v, -1, fontSize, rootFontSize...)
}

func resolveLength(v css.Value, auto float32) float32 {
	if v.Type == css.ValueKeyword && (v.Str == "auto" || v.Str == "") {
		return auto
	}
	return clampStyleGeometry(v.ToLength())
}

func clampStyleGeometry(v float32) float32 {
	const maxStyleGeometry = 1 << 19
	if v > maxStyleGeometry {
		return maxStyleGeometry
	}
	if v < -maxStyleGeometry {
		return -maxStyleGeometry
	}
	return v
}

func insetCalcString(parsed css.Value, value string) string {
	if parsed.Type == css.ValueFunc && parsed.FuncHasPercent() {
		return strings.TrimSpace(value)
	}
	return ""
}

func resolveMarginLengthEm(v css.Value, auto, fontSize float32, rootFontSize ...float32) float32 {
	if v.Type == css.ValuePercentage {
		return -10000 - float32(v.Num)
	}
	return resolveLengthEm(v, auto, fontSize, rootFontSize...)
}

func logicalMarginPair(v string, auto, fontSize float32, rootFontSize ...float32) (float32, float32) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	if len(parts) == 0 {
		return auto, auto
	}
	a := resolveMarginLengthEm(css.ParseValue(parts[0]), auto, fontSize, rootFontSize...)
	if len(parts) < 2 {
		return a, a
	}
	return a, resolveMarginLengthEm(css.ParseValue(parts[1]), auto, fontSize, rootFontSize...)
}

func resolveLengthEm(v css.Value, auto, fontSize float32, rootFontSize ...float32) float32 {
	if v.Type == css.ValueKeyword && (v.Str == "auto" || v.Str == "") {
		return auto
	}
	rem := float32(16)
	if len(rootFontSize) > 0 && rootFontSize[0] > 0 {
		rem = rootFontSize[0]
	}
	return clampStyleGeometry(v.ToLengthWithEmAndRem(fontSize, rem))
}

func lengthSpecified(v css.Value) bool {
	switch v.Type {
	case css.ValueLength, css.ValuePercentage, css.ValueFunc:
		return true
	case css.ValueNumber:
		return v.Num == 0
	}
	return false
}

func resolveLineHeightUnits(expr string, lineHeight float32) (string, bool) {
	if lineHeight <= 0 || !strings.Contains(expr, "lh") {
		return expr, false
	}
	var b strings.Builder
	found := false
	for i := 0; i < len(expr); {
		start := i
		for i < len(expr) && (expr[i] >= '0' && expr[i] <= '9' || expr[i] == '.') {
			i++
		}
		if i > start && i+1 < len(expr) && expr[i] == 'l' && expr[i+1] == 'h' {
			next := byte(0)
			if i+2 < len(expr) {
				next = expr[i+2]
			}
			if next == 0 || !(next >= 'a' && next <= 'z' || next >= 'A' && next <= 'Z') {
				if n, err := strconv.ParseFloat(expr[start:i], 32); err == nil {
					b.WriteString(strconv.FormatFloat(n*float64(lineHeight), 'f', -1, 32))
					b.WriteString("px")
					found = true
					i += 2
					continue
				}
			}
		}
		if i == start {
			i++
		}
		b.WriteString(expr[start:i])
	}
	if !found {
		return expr, false
	}
	return b.String(), true
}

func resolveFontSize(v css.Value, parent, root float32) float32 {
	switch v.Type {
	case css.ValueKeyword:
		switch v.Str {
		case "xx-small":
			return 9
		case "x-small":
			return 10
		case "small":
			return 13
		case "medium":
			return 16
		case "large":
			return 18
		case "x-large":
			return 24
		case "xx-large":
			return 32
		case "xxx-large":
			return 48
		case "smaller":
			return parent / 1.2
		case "larger":
			return parent * 1.2
		}
	case css.ValuePercentage:
		return parent * float32(v.Num) / 100
	case css.ValueLength:
		if v.Unit == "rem" {
			if root <= 0 {
				root = 16
			}
			return float32(v.Num) * root
		}
		if v.Unit == "em" || v.Unit == "ex" {
			return parent * float32(v.Num)
		}
		return v.ToLength()
	case css.ValueFunc:
		if v.FuncHasPercent() {
			if f, ok := css.EvalFuncWithBase(v.Func, v.Str, parent, 0, 0, parent); ok {
				return f
			}
			return parent
		}
		if f := v.ToLengthWithEm(parent); f >= -1e6 {
			return f
		}
		return parent
	}
	return float32(v.Num)
}

func lineHeightRatio(v css.Value) float32 {
	switch v.Type {
	case css.ValueNumber:
		if v.Num <= 0 {
			return 0
		}
		return float32(v.Num)
	case css.ValuePercentage:
		if v.Num <= 0 {
			return 0
		}
		return float32(v.Num) / 100
	}
	return 0
}

func lineHeightEm(v css.Value) float32 {
	if v.Type == css.ValueLength && v.Unit == "em" && v.Num > 0 {
		return float32(v.Num)
	}
	return 0
}

func resolveLineHeight(v css.Value, fontSize float32) float32 {
	switch v.Type {
	case css.ValueNumber:
		return fontSize * float32(v.Num)
	case css.ValuePercentage:
		return fontSize * float32(v.Num) / 100
	case css.ValueLength:
		return v.ToLengthWithEm(fontSize)
	case css.ValueKeyword:
		if v.Str == "normal" {
			return -1
		}
	}
	return fontSize * 1.2
}
