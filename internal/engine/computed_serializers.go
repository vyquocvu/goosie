package engine

import (
	"sort"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/style"
)

func axisKeywordValue(value, initial string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "initial" || value == "unset" || value == "revert" {
		return initial
	}
	return value
}

func scrollSnapTypeValue(cs *style.ComputedStyle) string {
	axis := strings.TrimSpace(strings.ToLower(cs.ScrollSnapType))
	strictness := strings.TrimSpace(strings.ToLower(cs.ScrollSnapStrictness))
	if axis == "" {
		axis = "none"
	}
	if strictness == "" {
		strictness = "proximity"
	}
	if axis == "none" && strictness == "mandatory" {
		return "both mandatory"
	}
	if axis == "none" {
		return "none"
	}
	return axis + " " + strictness
}

func defaultKeyword(value, initial string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return initial
	}
	return value
}

func canonicalLanguageOverride(value string) string {
	if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
		content := strings.TrimRight(value[1:len(value)-1], " ")
		return value[:1] + content + value[len(value)-1:]
	}
	return value
}

func fontInitial(value, initial string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "initial" || value == "unset" || value == "inherit" {
		return initial
	}
	return value
}

func canonicalFlexWrap(value string) (string, bool) {
	parts := strings.Fields(strings.ToLower(strings.TrimSpace(value)))
	if len(parts) == 0 {
		return "", false
	}
	wrap := ""
	balance := false
	for _, p := range parts {
		switch p {
		case "nowrap":
			if wrap != "" || balance || len(parts) != 1 {
				return "", false
			}
			return "nowrap", true
		case "wrap":
			if wrap != "" {
				return "", false
			}
			wrap = "wrap"
		case "wrap-reverse":
			if wrap != "" {
				return "", false
			}
			wrap = "wrap-reverse"
		case "balance":
			if balance {
				return "", false
			}
			balance = true
		default:
			return "", false
		}
	}
	if balance {
		if wrap == "wrap-reverse" {
			return "wrap-reverse balance", true
		}
		return "balance", true
	}
	if wrap != "" {
		return wrap, true
	}
	return "", false
}

func isInsetProperty(prop string) bool {
	switch prop {
	case "inset", "inset-block", "inset-inline",
		"inset-block-start", "inset-block-end", "inset-inline-start", "inset-inline-end":
		return true
	}
	return false
}

func canonicalInsetValue(value string) string {
	fields := splitTopLevelSpaceTokens(value)
	for i, field := range fields {
		if field == "0" {
			fields[i] = "0px"
			continue
		}
		parsed := css.ParseValue(field)
		if parsed.Type == css.ValueNumber && parsed.Num == 0 {
			fields[i] = "0px"
		}
	}
	if len(fields) == 2 && fields[0] == fields[1] {
		fields = fields[:1]
	}
	return strings.Join(fields, " ")
}

func canonicalBorderImageShorthand(value string) string {
	parts := splitTopLevelSlash(value)
	var sources, slices, repeats []string
	noneSeen, fill := false, false
	for _, token := range splitTopLevelSpaceTokens(strings.TrimSpace(parts[0])) {
		lower := strings.ToLower(token)
		switch lower {
		case "none":
			noneSeen = true
			continue
		case "stretch", "repeat", "round", "space":
			repeats = append(repeats, lower)
			continue
		case "fill":
			fill = true
			continue
		}
		if strings.HasPrefix(lower, "url(") || strings.HasPrefix(lower, "image(") || strings.Contains(lower, "gradient(") {
			sources = append(sources, token)
			continue
		}
		slices = append(slices, token)
	}
	fields := append([]string{}, sources...)
	if noneSeen && len(sources) == 0 {
		fields = append(fields, "none")
	}
	fields = append(fields, slices...)
	if fill {
		fields = append(fields, "fill")
	}
	fields = append(fields, repeats...)
	out := strings.Join(fields, " ")
	for i := 1; i < len(parts); i++ {
		out += " /"
		if trimmed := strings.TrimSpace(parts[i]); trimmed != "" {
			out += " " + trimmed
		}
	}
	return out
}

func canonicalBorderShorthand(value string) string {
	fields := splitTopLevelSpaceTokens(value)
	width, style, color := "", "", ""
	other := false
	for _, field := range fields {
		lower := strings.ToLower(field)
		switch lower {
		case "thin", "medium", "thick":
			width = field
			continue
		case "none", "hidden", "dotted", "dashed", "solid", "double", "groove", "ridge", "inset", "outset":
			style = field
			continue
		case "inherit", "initial", "unset", "revert", "revert-layer", "currentcolor":
			return value
		}
		if strings.Contains(field, "var(") || strings.Contains(field, "calc(") || strings.Contains(field, "color-mix(") || strings.Contains(field, "color-contrast(") {
			other = true
			continue
		}
		if strings.HasPrefix(field, "#") {
			if parsed, ok := css.ParseColor(field); ok {
				color = cssColor(parsed)
				continue
			}
		}
		parsed := css.ParseValue(field)
		switch parsed.Type {
		case css.ValueColor:
			color = strings.ToLower(field)
		case css.ValueLength, css.ValueNumber, css.ValueFunc:
			width = field
		default:
			other = true
		}
	}
	if other || width == "" || style == "" || color == "" {
		return value
	}
	return width + " " + style + " " + color
}

func canonicalBorderRadius(value string) string {
	horizontal, vertical := value, ""
	if i := strings.Index(value, "/"); i >= 0 {
		horizontal, vertical = strings.TrimSpace(value[:i]), strings.TrimSpace(value[i+1:])
	}
	h := expandRadiusTokens(horizontal)
	hc := collapseBox(h[0], h[1], h[2], h[3])
	if strings.TrimSpace(vertical) == "" {
		return hc
	}
	v := expandRadiusTokens(vertical)
	vc := collapseBox(v[0], v[1], v[2], v[3])
	if hc == vc {
		return hc
	}
	return hc + " / " + vc
}

func canonicalBackgroundSizeSpecified(value string) string {
	if isWideKeywordValue(value) {
		return value
	}
	layers := splitTopLevelComma(value)
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		fields := splitTopLevelSpaceTokens(layer)
		switch len(fields) {
		case 0:
			out = append(out, "auto")
		case 1:
			switch fields[0] {
			case "contain", "cover", "auto":
				out = append(out, fields[0])
			default:
				out = append(out, fields[0]+" auto")
			}
		default:
			if fields[0] == fields[1] && fields[0] == "auto" {
				out = append(out, "auto")
			} else {
				out = append(out, fields[0]+" "+fields[1])
			}
		}
	}
	return strings.Join(out, ", ")
}

func canonicalBackgroundSize(value string, fontSize ...float32) string {
	layers := splitTopLevelComma(value)
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		fields := splitTopLevelSpaceTokens(layer)
		switch len(fields) {
		case 0:
			out = append(out, "auto")
		case 1:
			switch fields[0] {
			case "contain", "cover":
				out = append(out, fields[0])
			case "auto":
				out = append(out, "auto")
			default:
				out = append(out, canonicalSizeComponent(fields[0], fontSize)+" auto")
			}
		default:
			if fields[0] == fields[1] && fields[0] == "auto" {
				out = append(out, "auto")
			} else {
				out = append(out, canonicalSizeComponent(fields[0], fontSize)+" "+canonicalSizeComponent(fields[1], fontSize))
			}
		}
	}
	return strings.Join(out, ", ")
}

func insetComputedValue(has, pct bool, calc string, v float32) string {
	if !has {
		return "auto"
	}
	if calc != "" {
		return calc
	}
	if pct {
		return formatCSSNumber(float64(-10000-v)) + "%"
	}
	return px(v)
}

func visibleBorderWidth(width float32, style string) float32 {
	if style == "none" || style == "hidden" {
		return 0
	}
	if width < 0 {
		return 0
	}
	return width
}
func collapseBox(top, right, bottom, left string) string {
	if top == bottom && right == left {
		if top == right {
			return top
		}
		return top + " " + right
	}
	if right == left {
		return top + " " + right + " " + bottom
	}
	return top + " " + right + " " + bottom + " " + left
}

func borderRadiusShorthand(cs *style.ComputedStyle) string {
	horizontal := collapseBox(
		radiusComponent(cs, 0, 0),
		radiusComponent(cs, 1, 0),
		radiusComponent(cs, 2, 0),
		radiusComponent(cs, 3, 0),
	)
	vertical := collapseBox(
		radiusComponent(cs, 0, 1),
		radiusComponent(cs, 1, 1),
		radiusComponent(cs, 2, 1),
		radiusComponent(cs, 3, 1),
	)
	if horizontal == vertical {
		return horizontal
	}
	return horizontal + " / " + vertical
}

func backgroundPositionValue(cs *style.ComputedStyle) string {
	var rare style.RareStyle
	if cs != nil && cs.Rare != nil {
		rare = *cs.Rare
	}
	if rare.BackgroundPositionRaw != "" {
		return canonicalBackgroundPositionComputed(rare.BackgroundPositionRaw, cs.FontSize)
	}
	xSet := cs.BgPosXPct || cs.BackgroundPosX != 0 || cs.BackgroundPosXMode != style.BgPosStart
	ySet := cs.BgPosYPct || cs.BackgroundPosY != 0 || cs.BackgroundPosYMode != style.BgPosStart
	if !xSet && !ySet {
		return "0% 0%"
	}
	x, y := "50%", "50%"
	if xSet {
		if cs.BgPosXPct {
			x = formatCSSNumber(float64(cs.BackgroundPosX)*100) + "%"
		} else {
			x = px(cs.BackgroundPosX)
		}
	}
	if ySet {
		if cs.BgPosYPct {
			y = formatCSSNumber(float64(cs.BackgroundPosY)*100) + "%"
		} else {
			y = px(cs.BackgroundPosY)
		}
	}
	return x + " " + y
}

func backgroundSizeValue(cs *style.ComputedStyle) string {
	var rare style.RareStyle
	if cs != nil && cs.Rare != nil {
		rare = *cs.Rare
	}
	if rare.BackgroundSizeRaw != "" {
		return canonicalBackgroundSize(rare.BackgroundSizeRaw, cs.FontSize)
	}
	if cs.BgSizeW == 0 && cs.BgSizeH == 0 {
		return "auto"
	}
	w := "auto"
	h := "auto"
	if cs.BgSizeW != 0 || cs.BgSizeWPct {
		if cs.BgSizeWPct {
			w = formatCSSNumber(float64(cs.BgSizeW)*100) + "%"
		} else {
			w = px(cs.BgSizeW)
		}
	}
	if cs.BgSizeH != 0 || cs.BgSizeHPct {
		if cs.BgSizeHPct {
			h = formatCSSNumber(float64(cs.BgSizeH)*100) + "%"
		} else {
			h = px(cs.BgSizeH)
		}
	}
	return w + " " + h
}

func borderCornerRadius(cs *style.ComputedStyle, corner int) string {
	x, y := radiusComponent(cs, corner, 0), radiusComponent(cs, corner, 1)
	if x == y {
		return x
	}
	return x + " " + y
}

func radiusComponent(cs *style.ComputedStyle, corner, axis int) string {
	v := cs.BorderRadius[corner][axis]
	if cs.BorderRadiusPct[corner][axis] {
		if v <= -9000 {
			v = -10000 - v
		}
		return formatCSSNumber(float64(v)) + "%"
	}
	if v < 0 {
		v = 0
	}
	return px(v)
}

func boxShadowValue(cs *style.ComputedStyle) string {
	shadows := cs.BoxShadow
	if len(shadows) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(shadows))
	for _, shadow := range shadows {
		part := ""
		color := shadow.Color
		if shadow.ColorIsCurrent {
			color = cs.Color
		}
		part += cssColor(color) + " " + px(shadow.OffsetX) + " " + px(shadow.OffsetY) + " " + px(shadow.Blur) + " " + px(shadow.Spread)
		if shadow.Inset {
			part += " inset"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, ", ")
}

func textShadowValue(shadows []css.TextShadow) string {
	if len(shadows) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(shadows))
	for _, shadow := range shadows {
		parts = append(parts, cssColor(shadow.Color)+" "+px(shadow.OffsetX)+" "+px(shadow.OffsetY)+" "+px(shadow.Blur))
	}
	return strings.Join(parts, ", ")
}

func spacingValue(value float32) string {
	if value == 0 {
		return "normal"
	}
	return px(value)
}

func counterRawValue(raw string, def int, parsed map[string]int) string {
	if len(parsed) == 0 {
		return "none"
	}
	fields := strings.Fields(raw)
	if len(fields) == 0 || strings.EqualFold(raw, "none") || strings.Contains(strings.ToLower(raw), "calc(") {
		return counterValue(parsed)
	}
	var parts []string
	for i := 0; i < len(fields); {
		name := fields[i]
		i++
		value := def
		if i < len(fields) {
			if n, err := strconv.Atoi(fields[i]); err == nil {
				value = n
				i++
			}
		}
		parts = append(parts, name+" "+strconv.Itoa(value))
	}
	if len(parts) == 0 {
		return counterValue(parsed)
	}
	return strings.Join(parts, " ")
}

func counterValue(counters map[string]int) string {
	if len(counters) == 0 {
		return "none"
	}
	names := make([]string, 0, len(counters))
	for name := range counters {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, name+" "+strconv.Itoa(counters[name]))
	}
	return strings.Join(parts, " ")
}

func fontVariantValue(cs *style.ComputedStyle) string {
	var rare style.RareStyle
	if cs != nil && cs.Rare != nil {
		rare = *cs.Rare
	}
	if rare.FontVariant != "" && rare.FontVariant != "normal" {
		return rare.FontVariant
	}
	tokens := make([]string, 0, 4)
	for _, value := range []string{rare.FontVariantLigatures, rare.FontVariantCaps, cs.FontVariantNumeric, rare.FontVariantEastAsian, rare.FontVariantAlternates, rare.FontVariantPosition, rare.FontVariantEmoji} {
		value = strings.TrimSpace(value)
		if value != "" && value != "normal" {
			tokens = append(tokens, value)
		}
	}
	if len(tokens) == 0 {
		return "normal"
	}
	return strings.Join(tokens, " ")
}

func trimFixedNumber(value string) string {
	if strings.Contains(value, ".") {
		value = strings.TrimRight(value, "0")
		value = strings.TrimSuffix(value, ".")
	}
	if value == "" || value == "-" {
		return "0"
	}
	return value
}

func evaluateUnitlessSetting(value string) string {
	lower := strings.ToLower(value)
	if strings.HasPrefix(lower, "calc(") && strings.HasSuffix(value, ")") {
		inner := evalFontWidthSign(value[len("calc(") : len(value)-1])
		inner = strings.ReplaceAll(inner, "px", "")
		inner = strings.ReplaceAll(inner, " ", "")
		if v, ok := css.EvalCalc("calc("+inner+")", 16, 0, 0); ok {
			return trimFixedNumber(strconv.FormatFloat(float64(v), 'f', 4, 32))
		}
	}
	parsed := css.ParseValue(value)
	if parsed.Type == css.ValueFunc {
		if v, ok := css.EvalFuncWithRem(parsed.Func, parsed.Str, 0, 16, 1440, 900); ok {
			return trimFixedNumber(strconv.FormatFloat(float64(v), 'f', 4, 32))
		}
	}
	for _, unit := range []string{"%", "px", "em", "rem", "vw", "vh", "vmin", "vmax", "cqw", "cqh", "cqi", "cqb", "ch", "ex", "cm", "mm", "in", "pt", "pc"} {
		if strings.Contains(lower, unit) {
			return value
		}
	}
	return value
}

func fontSettingsValue(value string, variation bool) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "initial" || value == "unset" || value == "inherit" || strings.EqualFold(value, "normal") {
		return "normal"
	}
	type setting struct {
		tag   string
		value string
	}
	var settings []setting
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		var tag, rest string
		if len(part) >= 2 && (part[0] == '"' || part[0] == '\'') {
			quote := part[0]
			end := strings.IndexByte(part[1:], quote)
			if end < 0 {
				continue
			}
			tag = part[1 : 1+end]
			rest = strings.TrimSpace(part[end+2:])
		} else {
			fields := strings.Fields(part)
			if len(fields) == 0 {
				continue
			}
			tag = fields[0]
			rest = strings.Join(fields[1:], " ")
		}
		if len(tag) != 4 {
			continue
		}
		settings = append(settings, setting{tag: tag, value: rest})
	}
	if len(settings) == 0 {
		return value
	}
	merged := make(map[string]string, len(settings))
	for _, item := range settings {
		merged[item.tag] = item.value
	}
	tags := make([]string, 0, len(merged))
	for tag := range merged {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	parts := make([]string, 0, len(tags))
	for _, tag := range tags {
		item := setting{tag: tag, value: merged[tag]}
		text := "\"" + escapeFontTag(item.tag) + "\""
		item.value = strings.ToLower(item.value)
		if item.value == "on" {
			item.value = ""
		} else if item.value == "off" {
			item.value = "0"
		}
		if item.value != "" && (variation || item.value != "1") {
			text += " " + evaluateUnitlessSetting(item.value)
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, ", ")
}
