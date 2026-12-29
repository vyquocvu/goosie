package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
)

type canvasFontSpec struct {
	size   float64
	family string
	quoted bool
	bold   bool
	italic bool
	mono   bool
}

type canvasCustomFontFaceFunc func(family string, bold, italic bool, size float64) (font.Face, bool)

func (r *Runtime) SetCanvasCustomFontFace(provider canvasCustomFontFaceFunc) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.canvasCustomFont = provider
	r.mu.Unlock()
}

func (r *Runtime) canvasCustomFace(spec canvasFontSpec) (font.Face, bool) {
	if r == nil || r.canvasCustomFont == nil || spec.family == "" {
		return nil, false
	}
	if !spec.quoted && isGenericFontFamilyName(spec.family) {
		return nil, false
	}
	return r.canvasCustomFont(spec.family, spec.bold, spec.italic, spec.size)
}

func parseCanvasFontSizeToken(token string) (float64, bool) {
	token = strings.Trim(token, ",;\"'")
	if slash := strings.Index(token, "/"); slash >= 0 {
		token = token[:slash]
	}
	units := []struct {
		suffix string
		factor float64
	}{
		{"px", 1},
		{"pt", 96.0 / 72.0},
		{"rem", 16},
		{"em", 16},
		{"%", 0.16},
	}
	for _, unit := range units {
		if strings.HasSuffix(token, unit.suffix) {
			numberPart := strings.TrimSuffix(token, unit.suffix)
			if value, err := strconv.ParseFloat(numberPart, 64); err == nil && value > 0 && canvasFinite(value*unit.factor) {
				return value * unit.factor, true
			}
			return 0, false
		}
	}
	return 0, false
}

func parseCanvasFont(fontString string) canvasFontSpec {
	spec := canvasFontSpec{size: 10}
	lower := strings.ToLower(fontString)
	for _, rawToken := range strings.FieldsFunc(lower, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == ',' || r == '\r'
	}) {
		token := strings.Trim(rawToken, "\"'")
		if token == "bold" || token == "bolder" {
			spec.bold = true
			continue
		}
		if token == "italic" || token == "oblique" {
			spec.italic = true
			continue
		}
		if strings.Contains(token, "mono") || token == "courier" || strings.Contains(token, "consolas") || strings.Contains(token, "menlo") {
			spec.mono = true
		}
		if weight, err := strconv.ParseFloat(token, 64); err == nil && weight >= 600 && weight <= 1000 {
			spec.bold = true
			continue
		}
		if size, ok := parseCanvasFontSizeToken(token); ok {
			spec.size = size
		}
	}
	if spec.size <= 0 || !canvasFinite(spec.size) {
		spec.size = 10
	}
	if spec.size > 4096 {
		spec.size = 4096
	}
	spec.family, spec.quoted = parseCanvasFontFamily(fontString)
	return spec
}

func parseCanvasFontFamily(fontString string) (string, bool) {
	parts := strings.Split(fontString, ",")
	fields := strings.Fields(parts[0])
	for i, field := range fields {
		if _, ok := parseCanvasFontSizeToken(strings.ToLower(strings.Trim(field, "\"'"))); !ok {
			continue
		}
		family := strings.Join(fields[i+1:], " ")
		quoted := false
		if trimmed := strings.TrimSpace(family); strings.HasPrefix(trimmed, "\"") || strings.HasPrefix(trimmed, "'") {
			quoted = true
		}
		family = strings.Trim(strings.TrimSpace(family), "\"'")
		if family == "" && len(parts) > 1 {
			next := strings.TrimSpace(parts[1])
			quoted = strings.HasPrefix(next, "\"") || strings.HasPrefix(next, "'")
			family = strings.Trim(next, "\"'")
		}
		return strings.ToLower(family), quoted
	}
	return "", false
}

func canvasSystemFont(spec canvasFontSpec) *opentype.Font {
	loader, ok := canvasSystemFontLoaders[canvasFontKey{family: spec.family, bold: spec.bold, italic: spec.italic}]
	if !ok {
		return nil
	}
	return loader()
}

func canvasFontSource(spec canvasFontSpec) *opentype.Font {
	if source := canvasSystemFont(spec); source != nil {
		return source
	}
	var source *opentype.Font
	switch {
	case spec.mono:
		source = canvasMonoFont
	case spec.bold && spec.italic:
		source = canvasBoldItalicFont
	case spec.bold:
		source = canvasBoldFont
	case spec.italic:
		source = canvasItalicFont
	default:
		source = canvasRegularFont
	}
	if source == nil {
		source = canvasRegularFont
	}
	if source == nil {
		source = canvasBoldFont
	}
	return source
}

func canvasFontFace(spec canvasFontSpec) (font.Face, bool) {
	source := canvasFontSource(spec)
	if source == nil {
		return nil, false
	}
	face, err := opentype.NewFace(source, &opentype.FaceOptions{Size: spec.size, DPI: 72, Hinting: font.HintingNone})
	if err != nil || face == nil {
		return nil, false
	}
	return face, true
}

func parseIntArgs(call goja.FunctionCall, defaults ...int) []int {
	result := make([]int, len(defaults))
	copy(result, defaults)
	for i := range result {
		if i < len(call.Arguments) {
			result[i] = int(call.Arguments[i].ToInteger())
		}
	}
	return result
}
