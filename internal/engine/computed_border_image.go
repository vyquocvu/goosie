package engine

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/style"
)

func borderImageSourceValue(bi css.BorderImage, color css.Color, fontSize, lineHeight float32, colorScheme string) string {
	if strings.TrimSpace(bi.SourceRaw) != "" {
		return canonicalBackgroundImageSpecifiedValue(bi.SourceRaw, color, fontSize, lineHeight, colorScheme)
	}
	if bi.Source == "" {
		return "none"
	}
	return "url(\"" + bi.Source + "\")"
}

func borderImageSliceValue(bi css.BorderImage) string {
	if bi.SliceComputed != "" {
		return bi.SliceComputed
	}
	if !bi.HasSlice {
		return "100%"
	}
	parts := make([]string, 4)
	for i := 0; i < 4; i++ {
		if bi.SlicePct[i] {
			parts[i] = formatCSSNumber(float64(bi.Slice[i])) + "%"
		} else {
			parts[i] = formatCSSNumber(float64(bi.Slice[i]))
		}
	}
	out := collapseFour(parts)
	if bi.Fill {
		out += " fill"
	}
	return out
}

func borderImageWidthValue(bi css.BorderImage) string {
	if bi.WidthComputed != "" {
		return bi.WidthComputed
	}
	if !bi.HasWidth {
		return "1"
	}
	parts := make([]string, 4)
	for i := 0; i < 4; i++ {
		switch bi.WidthU[i] {
		case css.BiWidthAuto:
			parts[i] = "auto"
		case css.BiWidthLength:
			if bi.WidthPct[i] {
				parts[i] = formatCSSNumber(float64(bi.Width[i])) + "%"
			} else {
				parts[i] = px(bi.Width[i])
			}
		default:
			parts[i] = formatCSSNumber(float64(bi.Width[i]))
		}
	}
	return collapseFour(parts)
}

func borderImageOutsetValue(bi css.BorderImage) string {
	if bi.OutsetComputed != "" {
		return bi.OutsetComputed
	}
	if !bi.HasOutset {
		return "0"
	}
	parts := make([]string, 4)
	for i := 0; i < 4; i++ {
		if bi.OutsetN[i] {
			parts[i] = formatCSSNumber(float64(bi.Outset[i]))
		} else {
			parts[i] = px(bi.Outset[i])
		}
	}
	return collapseFour(parts)
}

func borderImageRepeatValue(bi css.BorderImage) string {
	x := style.BorderImageRepeatKeyword(bi.RepeatX)
	y := style.BorderImageRepeatKeyword(bi.RepeatY)
	if x == y {
		return x
	}
	return x + " " + y
}

func borderImageShorthandValue(bi css.BorderImage, color css.Color, fontSize, lineHeight float32, colorScheme string) string {
	src := borderImageSourceValue(bi, color, fontSize, lineHeight, colorScheme)
	if src == "" || src == "none" {
		return "none"
	}
	slice := borderImageSliceValue(bi)
	width := borderImageWidthValue(bi)
	outset := borderImageOutsetValue(bi)
	repeat := borderImageRepeatValue(bi)
	out := src + " " + slice + " / " + width + " / " + outset
	if repeat != "" {
		out += " " + repeat
	}
	return out
}

func collapseFour(parts []string) string {
	if parts[0] == parts[1] && parts[1] == parts[2] && parts[2] == parts[3] {
		return parts[0]
	}
	if parts[0] == parts[2] && parts[1] == parts[3] {
		return parts[0] + " " + parts[1]
	}
	if parts[1] == parts[3] {
		return parts[0] + " " + parts[1] + " " + parts[2]
	}
	return strings.Join(parts, " ")
}
func backgroundImageValue(cs *style.ComputedStyle) string {
	lineHeight := cs.FontSize
	if cs.LineHeight > 0 && cs.LineHeight != cs.FontSize {
		lineHeight = cs.LineHeight
	}
	if cs.BackgroundImageRaw != "" {
		return canonicalBackgroundImageSpecifiedValue(cs.BackgroundImageRaw, cs.Color, cs.FontSize, lineHeight, cs.UsedColorScheme())
	}
	if cs.BackgroundImage != "" {
		return canonicalBackgroundImageSpecifiedValue(cs.BackgroundImage, cs.Color, cs.FontSize, lineHeight, cs.UsedColorScheme())
	}
	return "none"
}

func canonicalListStyleImageSpecified(value string) string {
	trimmed := strings.TrimSpace(value)
	open := strings.Index(trimmed, "(")
	if open < 0 {
		return trimmed
	}
	name := strings.TrimSpace(trimmed[:open])
	lowerName := strings.ToLower(name)
	if !strings.Contains(lowerName, "gradient") {
		return trimmed
	}
	inner := trimmed[open+1:]
	if strings.HasSuffix(inner, ")") {
		depth := 0
		for i := 0; i < len(trimmed); i++ {
			switch trimmed[i] {
			case '(':
				depth++
			case ')':
				depth--
			}
		}
		if depth == 0 {
			inner = inner[:len(inner)-1]
		}
	}
	parts := splitTopLevelComma(inner)
	for i, part := range parts {
		fields := strings.Fields(part)
		for j, field := range fields {
			if strings.HasPrefix(field, "#") {
				fields[j] = canonicalOpaqueColor(field)
			}
		}
		parts[i] = strings.Join(fields, " ")
	}
	return name + "(" + strings.Join(parts, ", ") + ")"
}

func listStyleImageValue(cs *style.ComputedStyle) string {
	if cs.ListStyleImage == "" {
		return "none"
	}
	lineHeight := cs.FontSize
	if cs.LineHeight > 0 && cs.LineHeight != cs.FontSize {
		lineHeight = cs.LineHeight
	}
	return canonicalBackgroundImageSpecifiedValue(cs.ListStyleImage, cs.Color, cs.FontSize, lineHeight, cs.UsedColorScheme())
}

func canonicalBackgroundImageSpecifiedValue(value string, color css.Color, fontSize, lineHeight float32, colorScheme string) string {
	if isWideKeywordValue(value) {
		return value
	}
	layers := splitTopLevelComma(value)
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		trimmed := strings.TrimSpace(layer)
		hadLightDark := strings.Contains(strings.ToLower(trimmed), "light-dark(")
		trimmed = resolveLightDark(trimmed, colorScheme)
		lower := strings.ToLower(trimmed)
		if hadLightDark && lower == "none" {
			out = append(out, "image(rgba(0, 0, 0, 0))")
			continue
		}
		if strings.HasPrefix(lower, "url(") {
			out = append(out, canonicalBackgroundImageURLs(trimmed))
			continue
		}
		out = append(out, canonicalGradientLayer(trimmed, color, fontSize, lineHeight))
	}
	return strings.Join(out, ", ")
}

func resolveLightDark(value, colorScheme string) string {
	lower := strings.ToLower(value)
	start := strings.Index(lower, "light-dark(")
	if start < 0 {
		return value
	}
	open := start + len("light-dark")
	close := matchingCloseParen(value, open)
	if close < 0 {
		return value
	}
	parts := splitTopLevelComma(value[open+1 : close])
	if len(parts) != 2 {
		return value
	}
	chosen := strings.TrimSpace(parts[0])
	if colorScheme == "dark" {
		chosen = strings.TrimSpace(parts[1])
	}
	chosen = resolveLightDark(chosen, colorScheme)
	return resolveLightDark(value[:start]+chosen+value[close+1:], colorScheme)
}

func matchingCloseParen(value string, open int) int {
	depth := 0
	var quote byte
	escaped := false
	for i := open; i < len(value); i++ {
		ch := value[i]
		if quote != 0 {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"':
			quote = ch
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

func canonicalCrossFade(value string) string {
	lower := strings.ToLower(strings.TrimSpace(value))
	if !strings.HasPrefix(lower, "cross-fade(") || !strings.HasSuffix(strings.TrimSpace(value), ")") {
		return value
	}
	trimmed := strings.TrimSpace(value)
	inner := trimmed[len("cross-fade(") : len(trimmed)-1]
	args := splitTopLevelComma(inner)
	out := make([]string, 0, len(args))
	for _, arg := range args {
		fields := splitTopLevelSpaceTokens(strings.TrimSpace(arg))
		percent := ""
		var others []string
		for _, field := range fields {
			if parsed := css.ParseValue(field); parsed.Type == css.ValuePercentage {
				percent = field
				continue
			}
			others = append(others, field)
		}
		parts := append(others, percent)
		if percent == "" {
			parts = others
		}
		out = append(out, strings.Join(parts, " "))
	}
	return "cross-fade(" + strings.Join(out, ", ") + ")"
}

func canonicalBackgroundImageSpecified(value string) string {
	if isWideKeywordValue(value) {
		return value
	}
	layers := splitTopLevelComma(value)
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		trimmed := strings.TrimSpace(layer)
		if strings.HasPrefix(strings.ToLower(trimmed), "cross-fade(") {
			out = append(out, canonicalCrossFade(trimmed))
			continue
		}
		out = append(out, trimmed)
	}
	return strings.Join(out, ", ")
}

func canonicalBackgroundImageURLs(value string) string {
	layers := splitTopLevelComma(value)
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		layer = strings.TrimSpace(layer)
		lower := strings.ToLower(layer)
		if strings.HasPrefix(lower, "url(") && strings.HasSuffix(layer, ")") {
			inner := strings.TrimSpace(layer[4 : len(layer)-1])
			if len(inner) >= 2 && inner[0] == '\'' && inner[len(inner)-1] == '\'' {
				body := strings.ReplaceAll(inner[1:len(inner)-1], `"`, `\"`)
				inner = `"` + body + `"`
			}
			if inner != "" && inner[0] != '"' && inner[0] != '\'' {
				inner = "\"" + inner + "\""
			}
			out = append(out, "url("+inner+")")
			continue
		}
		out = append(out, layer)
	}
	return strings.Join(out, ", ")
}

func backgroundRepeatValue(cs *style.ComputedStyle) string {
	var rare style.RareStyle
	if cs != nil && cs.Rare != nil {
		rare = *cs.Rare
	}
	if rare.BackgroundRepeatRaw != "" {
		return canonicalBackgroundRepeat(rare.BackgroundRepeatRaw)
	}
	x := style.BgRepeatKeyword(cs.BackgroundRepeat)
	y := style.BgRepeatKeyword(cs.BackgroundRepeatY)
	if x == y {
		return x
	}
	return x + " " + y
}

func splitTopLevelSlash(value string) []string {
	var out []string
	depth := 0
	var quote byte
	start := 0
	for i := 0; i < len(value); i++ {
		c := value[i]
		if quote != 0 {
			if c == quote && (i == 0 || value[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '/':
			if depth == 0 {
				out = append(out, strings.TrimSpace(value[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(value[start:]))
	return out
}

func splitBorderImageSlice(value string) (numbers []string, fill bool, ok bool) {
	slicesBeforeFill := false
	for _, token := range splitTopLevelSpaceTokens(strings.ToLower(value)) {
		if token == "fill" {
			if fill {
				return nil, false, false
			}
			fill = true
			slicesBeforeFill = len(numbers) > 0
			continue
		}
		if fill && slicesBeforeFill {
			return nil, false, false
		}
		parsed := css.ParseValue(token)
		switch parsed.Type {
		case css.ValueNumber, css.ValuePercentage:
			if parsed.Num < 0 {
				return nil, false, false
			}
			numbers = append(numbers, token)
		case css.ValueFunc:
			if !strings.HasPrefix(strings.ToLower(token), "calc(") {
				return nil, false, false
			}
			numbers = append(numbers, token)
		default:
			return nil, false, false
		}
	}
	if len(numbers) == 0 || len(numbers) > 4 {
		return nil, false, false
	}
	return numbers, fill, true
}

func canonicalBorderImageSlice(value string) string {
	numbers, fill, ok := splitBorderImageSlice(value)
	if !ok {
		return value
	}
	out := strings.Join(numbers, " ")
	if fill {
		out += " fill"
	}
	return out
}
