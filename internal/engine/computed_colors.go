package engine

import (
	"math"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func expandRadiusTokens(value string) []string {
	fields := splitTopLevelSpaceTokens(strings.TrimSpace(value))
	switch len(fields) {
	case 0:
		return []string{"0px", "0px", "0px", "0px"}
	case 1:
		return []string{fields[0], fields[0], fields[0], fields[0]}
	case 2:
		return []string{fields[0], fields[1], fields[0], fields[1]}
	case 3:
		return []string{fields[0], fields[1], fields[2], fields[1]}
	default:
		return []string{fields[0], fields[1], fields[2], fields[3]}
	}
}

func borderShorthandProperty(prop string) bool {
	switch prop {
	case "border", "border-top", "border-right", "border-bottom", "border-left",
		"border-block", "border-inline", "border-block-start", "border-block-end",
		"border-inline-start", "border-inline-end":
		return true
	}
	return false
}

func splitAlphaValue(value string) (string, string, bool) {
	inner := strings.TrimPrefix(value, "alpha(")
	inner = strings.TrimSuffix(inner, ")")
	depth := 0
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '/':
			if depth == 0 {
				return strings.TrimSpace(inner[:i]), strings.TrimSpace(inner[i+1:]), true
			}
		}
	}
	return "", "", false
}

func validAlphaCalc(expr string) bool {
	clean := strings.NewReplacer("calc(", "", "min(", "", "max(", "", "clamp(", "", "sign(", "", "sibling-index(", "", "sibling-count(", "", ")", "", "alpha", "").Replace(strings.ToLower(expr))
	for i := 0; i < len(clean); i++ {
		c := clean[i]
		if c >= 'a' && c <= 'z' {
			return false
		}
	}
	return true
}

func canonicalAlphaColor(value string) string {
	if !strings.HasPrefix(value, "alpha(") {
		return value
	}
	origin, alpha, ok := splitAlphaValue(value)
	if !ok {
		return value
	}
	if strings.HasPrefix(strings.ToLower(origin), "from ") {
		innerOrigin := strings.TrimSpace(origin[len("from "):])
		lowerInner := strings.ToLower(innerOrigin)
		if strings.HasPrefix(lowerInner, "alpha(") {
			innerOrigin = canonicalAlphaColor(innerOrigin)
		} else if !strings.Contains(lowerInner, "from ") {
			innerOrigin = canonicalOpaqueColor(innerOrigin)
		}
		origin = "from " + innerOrigin
	}
	if !strings.HasPrefix(alpha, "calc(") || !strings.HasSuffix(alpha, ")") {
		return "alpha(" + origin + " / " + alpha + ")"
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(alpha, "calc("), ")")
	for _, op := range []string{" * ", " + "} {
		if idx := strings.Index(inner, op); idx >= 0 {
			left := strings.TrimSpace(inner[:idx])
			right := strings.TrimSpace(inner[idx+len(op):])
			leftHasLetter := hasASCILLetter(left)
			rightHasLetter := hasASCILLetter(right)
			if leftHasLetter && !rightHasLetter {
				inner = right + op + left
			}
		}
	}
	return "alpha(" + origin + " / calc(" + inner + "))"
}

func hasASCILLetter(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] >= 'a' && value[i] <= 'z' {
			return true
		}
	}
	return false
}

func looksColorValue(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	if lower == "currentcolor" || isSystemColor(lower) {
		return true
	}
	if _, ok := css.ParseColor(lower); ok {
		return true
	}
	for _, prefix := range []string{"rgb(", "rgba(", "hsl(", "hsla(", "hwb(", "lab(", "oklab(", "lch(", "oklch(", "color(", "color-mix(", "color-layers(", "light-dark(", "contrast-color(", "alpha("} {
		if strings.HasPrefix(lower, prefix) && strings.HasSuffix(lower, ")") {
			return true
		}
	}
	if strings.Contains(lower, "from ") && strings.HasSuffix(lower, ")") {
		return true
	}
	return false
}

func validColorLayers(value string) bool {
	inner := strings.TrimSuffix(strings.TrimPrefix(value, "color-layers("), ")")
	args := splitTopLevelComma(inner)
	if len(args) == 0 {
		return false
	}
	for _, arg := range args {
		if strings.TrimSpace(arg) == "" {
			return false
		}
	}
	start := 0
	first := strings.ToLower(strings.TrimSpace(args[0]))
	if isColorLayersBlendMode(first) {
		start = 1
	}
	if start >= len(args) {
		return false
	}
	for _, arg := range args[start:] {
		if !looksColorValue(arg) {
			return false
		}
	}
	return true
}

func isColorLayersBlendMode(value string) bool {
	switch value {
	case "normal", "multiply", "screen", "overlay", "darken", "lighten", "color-dodge", "color-burn",
		"hard-light", "soft-light", "difference", "exclusion", "hue", "saturation", "color", "luminosity":
		return true
	}
	return false
}

func validContrastColor(value string) bool {
	inner := strings.TrimSuffix(strings.TrimPrefix(value, "contrast-color("), ")")
	args := splitTopLevelComma(inner)
	if len(args) != 1 {
		return false
	}
	return looksColorValue(args[0])
}

func resolveCurrentColorToken(raw string, current css.Color) string {
	return resolveCurrentColorTokenWithString(raw, current, "")
}

func resolveCurrentColorTokenWithString(raw string, current css.Color, currentStr string) string {
	if !strings.Contains(strings.ToLower(raw), "currentcolor") {
		return raw
	}
	repl := currentStr
	if repl == "" {
		repl = cssColor(current)
	}
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(raw)), "currentcolor", repl)
}

func computedColorFunction(raw string, current css.Color) string {
	return computedColorFunctionWithCurrent(raw, current, "")
}

func computedColorFunctionWithCurrent(raw string, current css.Color, currentStr string) string {
	raw = resolveCurrentColorTokenWithString(raw, current, currentStr)
	resolved := resolveContrastColorFunctions(raw, current)
	hadContrast := resolved != raw
	if hadContrast {
		raw = resolved
	}
	lower := strings.ToLower(strings.TrimSpace(raw))
	if strings.HasPrefix(lower, "light-dark(") && strings.HasSuffix(lower, ")") {
		inner := strings.TrimSpace(raw)[len("light-dark(") : len(strings.TrimSpace(raw))-1]
		args := splitTopLevelComma(inner)
		if len(args) == 2 {
			return computedColorFunctionWithCurrent(strings.TrimSpace(args[0]), current, currentStr)
		}
	}
	if canon, canonOK := css.CanonicalComputedColor(strings.TrimSpace(raw)); canonOK {
		return canon
	}
	if strings.HasPrefix(lower, "rgb(from currentcolor") {
		return colorSRGBString(current)
	}
	if strings.HasPrefix(lower, "color(") {
		return strings.ToLower(strings.TrimSpace(raw))
	}
	if strings.HasPrefix(lower, "color-mix(") {
		if s, ok := css.ComputedColorMixString(strings.TrimSpace(raw)); ok {
			return s
		}
		if c, ok := css.ParseColor(strings.TrimSpace(raw)); ok {
			return colorSRGBString(c)
		}
	}
	if strings.Contains(lower, "from ") && isSRGBRelativeFunction(lower) {
		if c, ok := css.ParseColor(strings.TrimSpace(raw)); ok {
			return colorSRGBStringWithAlpha(c)
		}
	}
	if hadContrast {
		if c, ok := css.ParseColor(strings.TrimSpace(raw)); ok {
			return cssColor(c)
		}
	}
	return cssColor(current)
}

func isSRGBRelativeFunction(lower string) bool {
	for _, prefix := range []string{"rgb(", "rgba(", "hsl(", "hsla(", "hwb("} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func resolveContrastColorFunctions(value string, current css.Color) string {
	lower := strings.ToLower(value)
	idx := strings.Index(lower, "contrast-color(")
	if idx < 0 {
		return value
	}
	fnLen := len("contrast-color(")
	depth := 0
	end := -1
	for i := idx + fnLen - 1; i < len(value); i++ {
		switch value[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				end = i
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		return value
	}
	inner := resolveContrastColorFunctions(value[idx+fnLen:end], current)
	resolved := contrastColorFor(inner, current)
	return resolveContrastColorFunctions(value[:idx]+resolved+value[end+1:], current)
}

func contrastColorFor(inner string, current css.Color) string {
	c, ok := css.ParseColor(strings.TrimSpace(inner))
	if !ok {
		c = current
	}
	luminance := 0.2126*linearColor(c.R) + 0.7152*linearColor(c.G) + 0.0722*linearColor(c.B)
	if luminance > 0.5 {
		return "rgb(0, 0, 0)"
	}
	return "rgb(255, 255, 255)"
}

func colorSRGBString(c css.Color) string {
	return "color(srgb " + formatCSSNumber(float64(c.R)/255) + " " + formatCSSNumber(float64(c.G)/255) + " " + formatCSSNumber(float64(c.B)/255) + ")"
}

func colorSRGBStringWithAlpha(c css.Color) string {
	s := "color(srgb " + formatCSSNumber(float64(c.R)/255) + " " + formatCSSNumber(float64(c.G)/255) + " " + formatCSSNumber(float64(c.B)/255)
	if c.A != 255 {
		s += " / " + formatCSSNumber(float64(c.A)/255)
	}
	return s + ")"
}

func linearColor(channel uint8) float64 {
	v := float64(channel) / 255
	if v <= 0.03928 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}
