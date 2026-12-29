package style

import (
	"math"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/frame"
)

func parseFontFamily(v string, fonts *CustomFonts) (frame.FontFamily, string) {
	fallback := ""
	for _, part := range strings.Split(v, ",") {
		trimmed := strings.TrimSpace(part)
		quoted := len(trimmed) >= 2 && (trimmed[0] == '"' || trimmed[0] == '\'')
		name := normalizeFontName(part)
		if quoted {
			if fonts.has(name) {
				return frame.FontGo, name
			}
			if fam, ok := fontFamilies[name]; ok {
				return fam, ""
			}
		} else if isGenericFontFamily(name) {
			if fam, ok := fontFamilies[name]; ok {
				return fam, ""
			}
			return frame.FontTimes, ""
		} else {
			if fonts.has(name) {
				return frame.FontGo, name
			}
			if fam, ok := fontFamilies[name]; ok {
				return fam, ""
			}
		}
		if fallback == "" && name != "" {
			fallback = name
		}
	}
	return frame.FontTimes, fallback
}

func isGenericFontFamily(name string) bool {
	switch name {
	case "serif", "sans-serif", "cursive", "fantasy", "monospace", "system-ui", "math",
		"ui-serif", "ui-sans-serif", "ui-monospace", "ui-rounded":
		return true
	}
	return strings.HasPrefix(name, "generic(")
}

func normalizeFontName(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	v = strings.Trim(v, "\"'")
	v = strings.TrimSpace(v)
	for strings.Contains(v, "  ") {
		v = strings.ReplaceAll(v, "  ", " ")
	}
	return v
}

func parseTextDecorationLine(v string) (TextDecoration, bool) {
	parts := strings.Fields(strings.ToLower(v))
	if len(parts) == 0 {
		return TextDecorationNone, false
	}
	if len(parts) == 1 && parts[0] == "none" {
		return TextDecorationNone, true
	}
	var line TextDecoration
	for _, part := range parts {
		var bit TextDecoration
		switch part {
		case "underline":
			bit = TextDecorationUnderline
		case "overline":
			bit = TextDecorationOverline
		case "line-through":
			bit = TextDecorationLineThrough
		default:
			return TextDecorationNone, false
		}
		if line&bit != 0 {
			return TextDecorationNone, false
		}
		line |= bit
	}
	return line, true
}

func parseTextDecorationStyle(v string) (TextDecorationStyle, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "solid":
		return TextDecorationStyleSolid, true
	case "double":
		return TextDecorationStyleDouble, true
	case "dotted":
		return TextDecorationStyleDotted, true
	case "dashed":
		return TextDecorationStyleDashed, true
	case "wavy":
		return TextDecorationStyleWavy, true
	default:
		return TextDecorationStyleSolid, false
	}
}

func parseTextDecorationThickness(v string, parsed css.Value, fontSize, rootFontSize float32) (float32, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "auto", "from-font":
		return 0, true
	}
	if !lengthSpecified(parsed) && parsed.Type != css.ValueFunc {
		return 0, false
	}
	thickness := resolveLengthEm(parsed, 0, fontSize, rootFontSize)
	if thickness < 0 || math.IsNaN(float64(thickness)) || math.IsInf(float64(thickness), 0) {
		return 0, false
	}
	return thickness, true
}

func parseTextDecoration(v, scheme string, fontSize, rootFontSize float32) (TextDecoration, TextDecorationStyle, css.Color, float32, bool) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	if len(parts) == 0 {
		return TextDecorationNone, TextDecorationStyleSolid, css.Color{}, 0, false
	}
	line := TextDecorationNone
	decoStyle := TextDecorationStyleSolid
	colour := css.Color{}
	thickness := float32(0)
	seenStyle, seenColour, seenThickness := false, false, false
	components := 0
	for _, part := range parts {
		lower := strings.ToLower(part)
		if lower == "none" {
			if len(parts) != 1 {
				return TextDecorationNone, TextDecorationStyleSolid, css.Color{}, 0, false
			}
			line = TextDecorationNone
			components++
			continue
		}
		if bit, ok := textDecorationLineBit(lower); ok {
			if line&bit != 0 {
				return TextDecorationNone, TextDecorationStyleSolid, css.Color{}, 0, false
			}
			line |= bit
			components++
			continue
		}
		if candidate, ok := parseTextDecorationStyle(part); ok {
			if seenStyle {
				return TextDecorationNone, TextDecorationStyleSolid, css.Color{}, 0, false
			}
			decoStyle = candidate
			seenStyle = true
			components++
			continue
		}
		if lower == "auto" {
			if seenColour {
				return TextDecorationNone, TextDecorationStyleSolid, css.Color{}, 0, false
			}
			colour = css.Color{}
			seenColour = true
			components++
			continue
		}
		if c, ok := css.ParseColorWithScheme(part, scheme); ok {
			if seenColour {
				return TextDecorationNone, TextDecorationStyleSolid, css.Color{}, 0, false
			}
			colour = c
			seenColour = true
			components++
			continue
		}
		parsed := css.ParseValue(part)
		if candidate, ok := parseTextDecorationThickness(part, parsed, fontSize, rootFontSize); ok {
			if seenThickness {
				return TextDecorationNone, TextDecorationStyleSolid, css.Color{}, 0, false
			}
			thickness = candidate
			seenThickness = true
			components++
			continue
		}
		return TextDecorationNone, TextDecorationStyleSolid, css.Color{}, 0, false
	}
	return line, decoStyle, colour, thickness, components > 0
}

func textDecorationLineBit(v string) (TextDecoration, bool) {
	switch v {
	case "underline":
		return TextDecorationUnderline, true
	case "overline":
		return TextDecorationOverline, true
	case "line-through":
		return TextDecorationLineThrough, true
	default:
		return TextDecorationNone, false
	}
}
