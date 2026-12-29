package style

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func parseMarginShorthand(v string, fontSize float32, rootFontSize ...float32) (top, right, bottom, left float32, topAuto, rightAuto, bottomAuto, leftAuto bool) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	switch len(parts) {
	case 1:
		auto := strIsAuto(parts[0])
		val := resolveMarginLengthEm(css.ParseValue(parts[0]), MarginAuto, fontSize, rootFontSize...)
		return val, val, val, val, auto, auto, auto, auto
	case 2:
		tb := resolveMarginLengthEm(css.ParseValue(parts[0]), MarginAuto, fontSize, rootFontSize...)
		rl := resolveMarginLengthEm(css.ParseValue(parts[1]), MarginAuto, fontSize, rootFontSize...)
		tbAuto := strIsAuto(parts[0])
		rlAuto := strIsAuto(parts[1])
		return tb, rl, tb, rl, tbAuto, rlAuto, tbAuto, rlAuto
	case 3:
		top = resolveMarginLengthEm(css.ParseValue(parts[0]), MarginAuto, fontSize, rootFontSize...)
		rl := resolveMarginLengthEm(css.ParseValue(parts[1]), MarginAuto, fontSize, rootFontSize...)
		bottom = resolveMarginLengthEm(css.ParseValue(parts[2]), MarginAuto, fontSize, rootFontSize...)
		rlAuto := strIsAuto(parts[1])
		return top, rl, bottom, rl, strIsAuto(parts[0]), rlAuto, strIsAuto(parts[2]), rlAuto
	case 4:
		top = resolveMarginLengthEm(css.ParseValue(parts[0]), MarginAuto, fontSize, rootFontSize...)
		right = resolveMarginLengthEm(css.ParseValue(parts[1]), MarginAuto, fontSize, rootFontSize...)
		bottom = resolveMarginLengthEm(css.ParseValue(parts[2]), MarginAuto, fontSize, rootFontSize...)
		left = resolveMarginLengthEm(css.ParseValue(parts[3]), MarginAuto, fontSize, rootFontSize...)
		return top, right, bottom, left, strIsAuto(parts[0]), strIsAuto(parts[1]), strIsAuto(parts[2]), strIsAuto(parts[3])
	}
	return
}

func parsePaddingShorthand(v string, fontSize float32, rootFontSize ...float32) (top, right, bottom, left float32) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	switch len(parts) {
	case 1:
		val := resolveLengthEm(css.ParseValue(parts[0]), 0, fontSize, rootFontSize...)
		return val, val, val, val
	case 2:
		tb := resolveLengthEm(css.ParseValue(parts[0]), 0, fontSize, rootFontSize...)
		rl := resolveLengthEm(css.ParseValue(parts[1]), 0, fontSize, rootFontSize...)
		return tb, rl, tb, rl
	case 3:
		top = resolveLengthEm(css.ParseValue(parts[0]), 0, fontSize, rootFontSize...)
		rl := resolveLengthEm(css.ParseValue(parts[1]), 0, fontSize, rootFontSize...)
		bottom = resolveLengthEm(css.ParseValue(parts[2]), 0, fontSize, rootFontSize...)
		return top, rl, bottom, rl
	case 4:
		top = resolveLengthEm(css.ParseValue(parts[0]), 0, fontSize, rootFontSize...)
		right = resolveLengthEm(css.ParseValue(parts[1]), 0, fontSize, rootFontSize...)
		bottom = resolveLengthEm(css.ParseValue(parts[2]), 0, fontSize, rootFontSize...)
		left = resolveLengthEm(css.ParseValue(parts[3]), 0, fontSize, rootFontSize...)
		return
	}
	return
}

func borderWidthLength(v css.Value, fontSize float32) float32 {
	if v.Type == css.ValueKeyword {
		switch v.Str {
		case "thin":
			return 1
		case "medium":
			return 3
		case "thick":
			return 5
		}
	}
	return resolveLengthEm(v, 0, fontSize)
}

func parseBorderWidthShorthand(value string, fontSize float32) (top, right, bottom, left float32) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(value, partsBuf[:0])
	switch len(parts) {
	case 1:
		val := borderWidthLength(css.ParseValue(parts[0]), fontSize)
		return val, val, val, val
	case 2:
		tb := borderWidthLength(css.ParseValue(parts[0]), fontSize)
		rl := borderWidthLength(css.ParseValue(parts[1]), fontSize)
		return tb, rl, tb, rl
	case 3:
		top = borderWidthLength(css.ParseValue(parts[0]), fontSize)
		rl := borderWidthLength(css.ParseValue(parts[1]), fontSize)
		bottom = borderWidthLength(css.ParseValue(parts[2]), fontSize)
		return top, rl, bottom, rl
	case 4:
		top = borderWidthLength(css.ParseValue(parts[0]), fontSize)
		right = borderWidthLength(css.ParseValue(parts[1]), fontSize)
		bottom = borderWidthLength(css.ParseValue(parts[2]), fontSize)
		left = borderWidthLength(css.ParseValue(parts[3]), fontSize)
		return
	}
	return
}

func parseBoxShorthand(v string) (top, right, bottom, left float32) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	switch len(parts) {
	case 1:
		val := resolveLength(css.ParseValue(parts[0]), 0)
		return val, val, val, val
	case 2:
		tb := resolveLength(css.ParseValue(parts[0]), 0)
		rl := resolveLength(css.ParseValue(parts[1]), 0)
		return tb, rl, tb, rl
	case 3:
		top = resolveLength(css.ParseValue(parts[0]), 0)
		rl := resolveLength(css.ParseValue(parts[1]), 0)
		bottom = resolveLength(css.ParseValue(parts[2]), 0)
		return top, rl, bottom, rl
	case 4:
		top = resolveLength(css.ParseValue(parts[0]), 0)
		right = resolveLength(css.ParseValue(parts[1]), 0)
		bottom = resolveLength(css.ParseValue(parts[2]), 0)
		left = resolveLength(css.ParseValue(parts[3]), 0)
		return
	}
	return
}

func parseBorderShorthand(v string) (width float32, style string, color css.Color) {
	widthSpecified := false
	for _, p := range splitColorTokens(v) {
		lower := strings.ToLower(p)
		if isBorderStyle(lower) {
			style = lower
		} else if c, ok := css.ParseColor(lower); ok {
			color = c
		} else {
			switch lower {
			case "thin":
				width = 1
				widthSpecified = true
				continue
			case "medium":
				width = 3
				widthSpecified = true
				continue
			case "thick":
				width = 5
				widthSpecified = true
				continue
			}
			parsed := css.ParseValue(p)
			if parsed.Type == css.ValueNumber || parsed.Type == css.ValueLength || parsed.Type == css.ValueFunc {
				width = resolveLength(parsed, 0)
				widthSpecified = true
			}
		}
	}
	if !widthSpecified && style != "" && style != "none" && style != "hidden" {
		width = 3
	}
	return
}

func isBorderStyle(v string) bool {
	switch v {
	case "none", "hidden", "dotted", "dashed", "solid",
		"double", "groove", "ridge", "inset", "outset":
		return true
	}
	return false
}

func parseBorderStyles(v string) (top, right, bottom, left string) {
	parts := strings.Fields(v)
	switch len(parts) {
	case 1:
		return parts[0], parts[0], parts[0], parts[0]
	case 2:
		return parts[0], parts[1], parts[0], parts[1]
	case 3:
		return parts[0], parts[1], parts[2], parts[1]
	case 4:
		return parts[0], parts[1], parts[2], parts[3]
	}
	return
}

func splitColorTokens(v string) []string {
	var tokens []string
	depth := 0
	start := -1
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '(':
			depth++
			if start < 0 {
				start = i
			}
		case ')':
			if depth > 0 {
				depth--
			}
		case ' ', '\t':
			if depth == 0 {
				if start >= 0 {
					tokens = append(tokens, strings.TrimSpace(v[start:i]))
					start = -1
				}
			} else if start < 0 {
				start = i
			}
		default:
			if start < 0 {
				start = i
			}
		}
	}
	if start >= 0 {
		tokens = append(tokens, strings.TrimSpace(v[start:]))
	}
	return tokens
}

func CanonicalBorderColorList(value string) (string, bool) {
	tokens := splitColorTokens(value)
	if len(tokens) == 0 || len(tokens) > 4 {
		return "", false
	}
	for i, token := range tokens {
		switch strings.ToLower(token) {
		case "currentcolor":
			tokens[i] = "currentcolor"
			continue
		case "transparent":
			continue
		}
		if _, ok := css.ParseColor(token); !ok {
			return "", false
		}
	}
	return strings.Join(tokens, " "), true
}

func parseBorderColors(v string) [4]css.Color {
	return parseBorderColorsWithScheme(v, "")
}

func parseBorderColorsWithScheme(v, scheme string) [4]css.Color {
	parts := splitColorTokens(v)
	var colors [4]css.Color
	switch len(parts) {
	case 1:
		c, _ := css.ParseColorWithScheme(parts[0], scheme)
		return [4]css.Color{c, c, c, c}
	case 2:
		t, _ := css.ParseColorWithScheme(parts[0], scheme)
		r, _ := css.ParseColorWithScheme(parts[1], scheme)
		return [4]css.Color{t, r, t, r}
	case 3:
		colors[0], _ = css.ParseColorWithScheme(parts[0], scheme)
		colors[1], _ = css.ParseColorWithScheme(parts[1], scheme)
		colors[2], _ = css.ParseColorWithScheme(parts[2], scheme)
		colors[3] = colors[1]
	case 4:
		colors[0], _ = css.ParseColorWithScheme(parts[0], scheme)
		colors[1], _ = css.ParseColorWithScheme(parts[1], scheme)
		colors[2], _ = css.ParseColorWithScheme(parts[2], scheme)
		colors[3], _ = css.ParseColorWithScheme(parts[3], scheme)
	}
	return colors
}
func parseBorderRadius(cs *ComputedStyle, v string) {
	horizontal, vertical := v, ""
	if i := strings.Index(v, "/"); i >= 0 {
		horizontal, vertical = v[:i], v[i+1:]
	}
	hs, hp := radiusGroup(cs, horizontal)
	vs, vp := hs, hp
	if strings.TrimSpace(vertical) != "" {
		vs, vp = radiusGroup(cs, vertical)
	}
	for c := 0; c < 4; c++ {
		cs.BorderRadius[c][0] = hs[c]
		cs.BorderRadius[c][1] = vs[c]
		cs.BorderRadiusPct[c][0] = hp[c]
		cs.BorderRadiusPct[c][1] = vp[c]
	}
}

func radiusGroup(cs *ComputedStyle, v string) ([4]float32, [4]bool) {
	vals := make([]float32, 0, 4)
	pcts := make([]bool, 0, 4)
	for _, p := range splitTopLevelSpace(v) {
		parsed := css.ParseValue(p)
		vals = append(vals, resolveLengthEm(parsed, 0, cs.FontSize))
		pcts = append(pcts, parsed.Type == css.ValuePercentage)
	}
	var out [4]float32
	var outp [4]bool
	if len(vals) == 0 {
		return out, outp
	}
	at := func(i int) float32 {
		if i >= len(vals) {
			i = len(vals) - 1
		}
		return vals[i]
	}
	atp := func(i int) bool {
		if i >= len(pcts) {
			i = len(pcts) - 1
		}
		return pcts[i]
	}
	switch len(vals) {
	case 1:
		out = [4]float32{vals[0], vals[0], vals[0], vals[0]}
		outp = [4]bool{pcts[0], pcts[0], pcts[0], pcts[0]}
	case 2:
		out = [4]float32{vals[0], vals[1], vals[0], vals[1]}
		outp = [4]bool{pcts[0], pcts[1], pcts[0], pcts[1]}
	case 3:
		out = [4]float32{vals[0], vals[1], vals[2], vals[1]}
		outp = [4]bool{pcts[0], pcts[1], pcts[2], pcts[1]}
	default:
		out = [4]float32{at(0), at(1), at(2), at(3)}
		outp = [4]bool{atp(0), atp(1), atp(2), atp(3)}
	}
	return out, outp
}

func parseCornerRadius(cs *ComputedStyle, corner *[2]float32, pct *[2]bool, v string) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	if len(parts) == 0 {
		return
	}
	first := css.ParseValue(parts[0])
	corner[0] = resolveLengthEm(first, 0, cs.FontSize)
	corner[1] = corner[0]
	pct[0] = first.Type == css.ValuePercentage
	pct[1] = pct[0]
	if len(parts) > 1 {
		second := css.ParseValue(parts[1])
		corner[1] = resolveLengthEm(second, 0, cs.FontSize)
		pct[1] = second.Type == css.ValuePercentage
	}
}
