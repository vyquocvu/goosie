package css

import "strings"

func splitTokensOutsideParens(s string) []string {
	var tokens []string
	depth := 0
	start := -1
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch ch {
		case '(':
			depth++
			if start == -1 {
				start = i
			}
		case ')':
			depth--
		case ' ', '\t':
			if depth == 0 && start != -1 {
				tokens = append(tokens, strings.TrimSpace(s[start:i]))
				start = -1
			}
		default:
			if start == -1 {
				start = i
			}
		}
	}
	if start != -1 {
		tokens = append(tokens, strings.TrimSpace(s[start:]))
	}
	return tokens
}

func parseLightDark(body, colorScheme string) (Color, bool) {
	parts := splitArgs(body)
	if len(parts) != 2 {
		return Color{}, false
	}
	choice := strings.TrimSpace(parts[0])
	if strings.EqualFold(strings.TrimSpace(colorScheme), "dark") {
		choice = strings.TrimSpace(parts[1])
	}
	return ParseColorWithScheme(choice, colorScheme)
}

func ParseColorLayers(s string, current Color, colorScheme string) (Color, bool) {
	body, ok := colorFunctionArgs(strings.TrimSpace(s), "color-layers")
	if !ok {
		return Color{}, false
	}
	args := splitArgs(body)
	if len(args) == 0 {
		return Color{}, false
	}
	start := 0
	switch strings.ToLower(strings.TrimSpace(args[0])) {
	case "normal":
		start = 1
	case "multiply", "screen", "overlay", "darken", "lighten", "color-dodge", "color-burn",
		"hard-light", "soft-light", "difference", "exclusion", "hue", "saturation", "color", "luminosity":
		return Color{}, false
	}
	if start >= len(args) {
		return Color{}, false
	}
	layers := make([]Color, 0, len(args)-start)
	for _, arg := range args[start:] {
		layer := strings.TrimSpace(arg)
		if layer == "" {
			return Color{}, false
		}
		var c Color
		var ok bool
		if strings.EqualFold(layer, "currentcolor") {
			c, ok = current, true
		} else {
			c, ok = ParseColorWithScheme(layer, colorScheme)
		}
		if !ok {
			return Color{}, false
		}
		layers = append(layers, c)
	}
	out := layers[len(layers)-1]
	for i := len(layers) - 2; i >= 0; i-- {
		out = compositeColorOver(layers[i], out)
	}
	return out, true
}

func compositeColorOver(src, dst Color) Color {
	sa := float64(src.A) / 255
	da := float64(dst.A) / 255
	oa := sa + da*(1-sa)
	if oa <= 0 {
		return Color{}
	}
	channel := func(s, d uint8) uint8 {
		return clampByte((float64(s)*sa + float64(d)*da*(1-sa)) / oa)
	}
	return Color{
		R: channel(src.R, dst.R),
		G: channel(src.G, dst.G),
		B: channel(src.B, dst.B),
		A: clampByte(oa * 255),
	}
}
