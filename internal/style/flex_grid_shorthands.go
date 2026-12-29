package style

import (
	"math"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

const maxFlexFactor = float32(1e9)

func clampFloat32(v float64, lo, hi float32) float32 {
	if math.IsNaN(v) || math.IsInf(v, 1) {
		return hi
	}
	if math.IsInf(v, -1) {
		return lo
	}
	f := float32(v)
	if f < lo {
		return lo
	}
	if f > hi {
		return hi
	}
	return f
}

func flexFactor(v string) (float32, bool) {
	if p := css.ParseValue(v); p.Type == css.ValueNumber {
		if p.Num < 0 {
			return 0, false
		}
		return clampFloat32(p.Num, 0, maxFlexFactor), true
	}
	raw := strings.TrimSpace(v)
	lower := strings.ToLower(raw)
	if !strings.HasPrefix(lower, "calc(") || !strings.HasSuffix(lower, ")") {
		return 0, false
	}
	if strings.Contains(lower, "sign(") {
		if computedHasLengthUnitOutsideSign(raw) {
			return 0, false
		}
		inner := lower[len("calc(") : len(lower)-1]
		if f, ok := css.EvalCalc(inner, 16, 1440, 900); ok {
			return clampFloat32(float64(f), 0, maxFlexFactor), true
		}
		if f, ok := resolveSignLengthExpression(raw, 16); ok {
			return clampFloat32(float64(f), 0, maxFlexFactor), true
		}
		return 0, false
	}
	inner := lower[len("calc(") : len(lower)-1]
	for _, r := range inner {
		if (r >= 'a' && r <= 'z') || r == '%' {
			return 0, false
		}
	}
	f, ok := css.EvalCalc(inner, 16, 1440, 900)
	if !ok {
		return 0, false
	}
	return clampFloat32(float64(f), 0, maxFlexFactor), true
}

func ParseFlexLineCount(value string) (int, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(trimmed); err == nil {
		if n < 1 {
			return 0, false
		}
		return n, true
	}
	parsed := css.ParseValue(trimmed)
	if parsed.Type != css.ValueFunc {
		return 0, false
	}
	lower := strings.ToLower(parsed.Func)
	if lower != "calc" && lower != "round" && lower != "min" && lower != "max" && lower != "clamp" {
		return 0, false
	}
	v, ok := css.EvalFunc(parsed.Func, parsed.Str, 16, 1440, 900)
	if !ok {
		return 0, false
	}
	if math.IsNaN(float64(v)) {
		return 1, true
	}
	if math.IsInf(float64(v), 1) {
		return 1 << 30, true
	}
	if math.IsInf(float64(v), -1) {
		return 1, true
	}
	n := int(math.Floor(float64(v) + 0.5))
	if n < 1 {
		return 1, true
	}
	return n, true
}

func parseFlexShorthand(cs *ComputedStyle, v string) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	switch len(parts) {
	case 1:
		if parts[0] == "none" {
			cs.FlexGrow = 0
			cs.FlexShrink = 0
			cs.FlexBasis = -1
			cs.FlexBasisIntrinsic = IntrinsicSizeNone
			cs.FlexBasisRaw = "auto"
		} else if parts[0] == "auto" {
			cs.FlexGrow = 1
			cs.FlexShrink = 1
			cs.FlexBasis = -1
			cs.FlexBasisIntrinsic = IntrinsicSizeNone
			cs.FlexBasisRaw = "auto"
		} else if f, ok := flexFactor(parts[0]); ok {
			cs.FlexGrow = f
			cs.FlexShrink = 1
			cs.FlexBasis = 0
			cs.FlexBasisIntrinsic = IntrinsicSizeNone
			cs.FlexBasisRaw = "0%"
		} else {
			cs.FlexGrow = 1
			cs.FlexShrink = 1
			cs.FlexBasisIntrinsic = parseIntrinsicSizeKeyword(parts[0])
			cs.FlexBasis = resolveLength(css.ParseValue(parts[0]), -1)
			cs.FlexBasisRaw = strings.TrimSpace(parts[0])
		}
	case 2:
		if first, ok := flexFactor(parts[0]); ok {
			cs.FlexGrow = first
		}
		if second := css.ParseValue(parts[1]); second.Type == css.ValueNumber {
			cs.FlexShrink = clampFloat32(second.Num, 0, maxFlexFactor)
			cs.FlexBasis = 0
			cs.FlexBasisIntrinsic = IntrinsicSizeNone
			cs.FlexBasisRaw = "0%"
		} else {
			cs.FlexShrink = 1
			cs.FlexBasisIntrinsic = parseIntrinsicSizeKeyword(parts[1])
			cs.FlexBasis = resolveLength(second, -1)
			cs.FlexBasisRaw = strings.TrimSpace(parts[1])
		}
	case 3:
		basis := css.ParseValue(parts[2])
		if basis.Type == css.ValueNumber && basis.Num != 0 {
			return
		}
		first, firstOK := flexFactor(parts[0])
		second, secondOK := flexFactor(parts[1])
		if firstOK {
			cs.FlexGrow = first
		}
		if secondOK {
			cs.FlexShrink = second
		}
		cs.FlexBasisIntrinsic = parseIntrinsicSizeKeyword(parts[2])
		if basis.Type != css.ValueList {
			cs.FlexBasis = resolveLength(basis, -1)
		}
		cs.FlexBasisRaw = strings.TrimSpace(parts[2])
	}
}

func parseGridTemplateShorthand(cs *ComputedStyle, v string) {
	rows, cols := strings.TrimSpace(v), ""
	if i := strings.Index(v, "/"); i >= 0 {
		rows = strings.TrimSpace(v[:i])
		cols = strings.TrimSpace(v[i+1:])
	}
	cs.GridTemplateAreas = ""
	if strings.Contains(rows, "\"") {
		var areas, sizes []string
		for i := 0; i < len(rows); {
			if rows[i] != '"' {
				j := i
				for j < len(rows) && rows[j] != '"' {
					j++
				}
				sizes = append(sizes, strings.Fields(rows[i:j])...)
				i = j
				continue
			}
			j := strings.IndexByte(rows[i+1:], '"')
			if j < 0 {
				break
			}
			areas = append(areas, rows[i:i+j+2])
			i += j + 2
		}
		cs.GridTemplateAreas = strings.Join(areas, " ")
		rows = strings.Join(sizes, " ")
	}
	if rows == "none" {
		rows = ""
	}
	if cols == "none" {
		cols = ""
	}
	cs.GridTemplateRows = rows
	cs.GridTemplateColumns = cols
}

func isGridAreaCustomIdent(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return false
	}
	if strings.IndexFunc(v, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' }) >= 0 {
		return false
	}
	lower := strings.ToLower(v)
	if lower == "auto" || lower == "span" {
		return false
	}
	for i, r := range v {
		if r == '+' || r == '-' {
			if i != 0 || len(v) == 1 {
				return true
			}
			continue
		}
		if r < '0' || r > '9' {
			return true
		}
	}
	return false
}

func parseGridAreaShorthand(cs *ComputedStyle, value string) {
	cs.GridArea = strings.TrimSpace(value)
	parts := strings.Split(cs.GridArea, "/")
	if len(parts) < 1 || len(parts) > 4 {
		return
	}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) == 1 && parts[0] == "" {
		return
	}
	rowStart := parts[0]
	colStart := "auto"
	rowEnd := "auto"
	colEnd := "auto"
	if len(parts) == 1 {
		if isGridAreaCustomIdent(rowStart) {
			colStart, rowEnd, colEnd = rowStart, rowStart, rowStart
		}
	} else {
		colStart = parts[1]
		if len(parts) > 2 {
			rowEnd = parts[2]
		} else if isGridAreaCustomIdent(rowStart) {
			rowEnd = rowStart
		}
		if len(parts) > 3 {
			colEnd = parts[3]
		} else if isGridAreaCustomIdent(colStart) {
			colEnd = colStart
		}
	}
	setGridPlacement := func(target *string, span *int, start, end string) {
		if end == "" || strings.EqualFold(end, "auto") {
			*target = start
		} else {
			*target = buildGridPlacement(start, end)
		}
		*span = parseGridSpan(*target)
	}
	setGridPlacement(&cs.GridRow, &cs.GridRowSpan, rowStart, rowEnd)
	setGridPlacement(&cs.GridColumn, &cs.GridColumnSpan, colStart, colEnd)
}

func parseGridSpan(v string) int {
	v = strings.TrimSpace(strings.ToLower(v))
	if v == "" || v == "auto" {
		return 1
	}
	if i := strings.Index(v, "/"); i >= 0 {
		left := strings.TrimSpace(v[:i])
		right := strings.TrimSpace(v[i+1:])
		if strings.HasPrefix(left, "span") {
			if n := gridSpanNum(strings.TrimSpace(strings.TrimPrefix(left, "span"))); n > 0 {
				return n
			}
		}
		if strings.HasPrefix(right, "span") {
			if n := gridSpanNum(strings.TrimSpace(strings.TrimPrefix(right, "span"))); n > 0 {
				return n
			}
		}
		a, b := gridSpanNum(left), gridSpanNum(right)
		if a > 0 && b > a {
			return b - a
		}
		return 1
	}
	if strings.HasPrefix(v, "span") {
		if n := gridSpanNum(strings.TrimSpace(strings.TrimPrefix(v, "span"))); n > 0 {
			return n
		}
		return 1
	}
	return 1
}

func buildGridPlacement(start, end string) string {
	start = strings.TrimSpace(start)
	end = strings.TrimSpace(end)
	if start == "" && end == "" {
		return ""
	}
	if start != "" && end != "" {
		return start + " / " + end
	}
	if start != "" {
		return start
	}
	return "auto / " + end
}

func extractGridStart(combined string) string {
	combined = strings.TrimSpace(combined)
	if i := strings.Index(combined, "/"); i >= 0 {
		return strings.TrimSpace(combined[:i])
	}
	return combined
}

func extractGridEnd(combined string) string {
	combined = strings.TrimSpace(combined)
	if i := strings.Index(combined, "/"); i >= 0 {
		return strings.TrimSpace(combined[i+1:])
	}
	return ""
}

func gridSpanNum(s string) int {
	p := css.ParseValue(s)
	if p.Type != css.ValueNumber || p.Num <= 0 {
		return 0
	}
	return int(p.Num)
}

func isAnchorFunc(s string) bool {
	s = strings.TrimSpace(strings.ToLower(s))
	return strings.HasPrefix(s, "anchor(") && strings.HasSuffix(s, ")")
}

func isAnchorSizeFunc(s string) bool {
	s = strings.TrimSpace(strings.ToLower(s))
	return strings.HasPrefix(s, "anchor-size(") && strings.HasSuffix(s, ")")
}

func extractAnchorArgs(s string) string {
	s = strings.TrimSpace(s)
	idx := strings.IndexByte(s, '(')
	if idx >= 0 && strings.HasSuffix(s, ")") {
		return strings.TrimSpace(s[idx+1 : len(s)-1])
	}
	return s
}
