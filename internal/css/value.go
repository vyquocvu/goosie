package css

import (
	"math"
	"strconv"
	"strings"
	"unicode"
)

type Value struct {
	Type  ValueType
	Num   float64
	Unit  string
	Str   string
	Color Color
	Parts []Value
	Func  string
}

type ValueType uint8

const (
	ValueKeyword ValueType = iota
	ValueNumber
	ValueLength
	ValuePercentage
	ValueColor
	ValueString
	ValueURL
	ValueList
	ValueFunc
	ValueInherit
	ValueInitial
	ValueUnset
)

type Color struct {
	R, G, B, A uint8
}

func ParseValue(s string) Value {
	if strings.Contains(s, "/*") {
		s = stripComments(s)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return Value{Type: ValueKeyword, Str: ""}
	}

	lower := strings.ToLower(s)
	switch lower {
	case "inherit":
		return Value{Type: ValueInherit}
	case "initial":
		return Value{Type: ValueInitial}
	case "unset":
		return Value{Type: ValueUnset}
	}

	if c, ok := ParseColor(s); ok {
		return Value{Type: ValueColor, Color: c}
	}

	if strings.HasPrefix(s, "url(") {
		inner := s[4:]
		if strings.HasSuffix(inner, ")") {
			inner = inner[:len(inner)-1]
		}
		inner = strings.TrimSpace(inner)
		inner = strings.Trim(inner, "\"'")
		return Value{Type: ValueURL, Str: inner}
	}

	if strings.HasPrefix(s, "\"") || strings.HasPrefix(s, "'") {
		inner := s[1:]
		if len(inner) > 0 && (inner[len(inner)-1] == '"' || inner[len(inner)-1] == '\'') {
			inner = inner[:len(inner)-1]
		}
		return Value{Type: ValueString, Str: DecodeEscapes(inner)}
	}

	if fn, ok := lengthFuncName(s); ok {
		inner := s[strings.Index(s, "(")+1 : len(s)-1]
		return Value{Type: ValueFunc, Func: fn, Str: strings.TrimSpace(inner)}
	}

	if idx := strings.Index(s, "("); idx > 0 && strings.HasSuffix(s, ")") {
		fn := s[:idx]
		args := s[idx+1 : len(s)-1]
		var parts []Value
		for _, a := range splitArgs(args) {
			parts = append(parts, ParseValue(strings.TrimSpace(a)))
		}
		return Value{Type: ValueFunc, Func: fn, Parts: parts}
	}

	if strings.IndexFunc(s, unicode.IsSpace) >= 0 {
		parts := strings.Fields(s)
		if len(parts) > 1 {
			vals := make([]Value, 0, len(parts))
			for _, p := range parts {
				vals = append(vals, ParseValue(p))
			}
			return Value{Type: ValueList, Parts: vals}
		}
	}

	tok := NewTokenizer(s)
	t := tok.Next()
	switch t.Type {
	case TokenNumber:
		return Value{Type: ValueNumber, Num: t.NumVal}
	case TokenPercentage:
		return Value{Type: ValuePercentage, Num: t.NumVal}
	case TokenDimension:
		return Value{Type: ValueLength, Num: t.NumVal, Unit: strings.ToLower(t.Unit)}
	case TokenIdent:
		return Value{Type: ValueKeyword, Str: strings.ToLower(t.Value)}
	}

	return Value{Type: ValueKeyword, Str: lower}
}

func lengthFuncName(s string) (string, bool) {
	idx := strings.IndexByte(s, '(')
	if idx <= 0 || !strings.HasSuffix(s, ")") {
		return "", false
	}
	switch lower := strings.ToLower(s[:idx]); lower {
	case "calc", "min", "max", "clamp",
		"sin", "cos", "tan", "asin", "acos", "atan", "atan2",
		"pow", "sqrt", "hypot", "log", "exp", "abs", "sign",
		"round", "mod", "rem":
		depth := 0
		for i := idx; i < len(s); i++ {
			switch s[i] {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 && i != len(s)-1 {
					return "", false
				}
			}
		}
		return lower, true
	}
	return "", false
}

func splitArgs(s string) []string {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func ParseColor(s string) (Color, bool) {
	return ParseColorWithScheme(s, "")
}

func ParseColorWithScheme(s, colorScheme string) (Color, bool) {
	if strings.Contains(s, "/*") {
		s = stripComments(s)
	}
	s = strings.TrimSpace(s)
	if strings.Contains(s, "\\") {
		s = DecodeEscapes(s)
	}
	lower := strings.ToLower(s)
	if system, ok := parseSystemColor(lower, colorScheme); ok {
		return system, true
	}

	if asciiLower(s) == lower {
		if named, ok := namedColors[lower]; ok {
			return named, true
		}
	}

	if strings.HasPrefix(s, "#") {
		return parseHex(s)
	}

	if body, ok := colorFunctionArgs(s, "rgb", "rgba"); ok {
		if isRelativeColor(body) {
			return parseRelativeColor("rgb", body, colorScheme)
		}
		return parseRGBLike(body)
	}
	if body, ok := colorFunctionArgs(s, "hsl", "hsla"); ok {
		if isRelativeColor(body) {
			return parseRelativeColor("hsl", body, colorScheme)
		}
		return parseHSLLike(body)
	}
	if body, ok := colorFunctionArgs(s, "hwb"); ok {
		if isRelativeColor(body) {
			return parseRelativeColor("hwb", body, colorScheme)
		}
		return parseColor4Like("hwb", body)
	}
	if body, ok := colorFunctionArgs(s, "lab"); ok {
		if isRelativeColor(body) {
			return parseRelativeColor("lab", body, colorScheme)
		}
		return parseColor4Like("lab", body)
	}
	if body, ok := colorFunctionArgs(s, "lch"); ok {
		if isRelativeColor(body) {
			return parseRelativeColor("lch", body, colorScheme)
		}
		return parseColor4Like("lch", body)
	}
	if body, ok := colorFunctionArgs(s, "oklab"); ok {
		if isRelativeColor(body) {
			return parseRelativeColor("oklab", body, colorScheme)
		}
		return parseColor4Like("oklab", body)
	}
	if body, ok := colorFunctionArgs(s, "oklch"); ok {
		if isRelativeColor(body) {
			return parseRelativeColor("oklch", body, colorScheme)
		}
		return parseColor4Like("oklch", body)
	}
	if body, ok := colorFunctionArgs(s, "color"); ok {
		if isRelativeColor(body) {
			return parseRelativeColor("color", body, colorScheme)
		}
		return parseColorFunc(body)
	}
	if body, ok := colorFunctionArgs(s, "alpha"); ok {
		return parseAlphaColorFunc(body, colorScheme)
	}
	if body, ok := colorFunctionArgs(s, "color-mix"); ok {
		return parseColorMix(body)
	}
	if body, ok := colorFunctionArgs(s, "light-dark"); ok {
		return parseLightDark(body, colorScheme)
	}

	return Color{}, false
}

func parseSystemColor(name, colorScheme string) (Color, bool) {
	dark := strings.EqualFold(colorScheme, "dark")
	switch name {
	case "accentcolor", "highlight", "selecteditem":
		if dark {
			return Color{R: 96, G: 205, B: 255, A: 255}, true
		}
		return Color{R: 0, G: 103, B: 192, A: 255}, true
	case "accentcolortext", "highlighttext", "selecteditemtext", "buttontext", "canvastext", "fieldtext", "menutext", "windowtext", "infotext":
		if dark {
			return Color{R: 255, G: 255, B: 255, A: 255}, true
		}
		return Color{A: 255}, true
	case "activeborder", "buttonborder", "inactiveborder", "windowframe", "threedarkshadow", "threelightshadow", "threedshadow", "buttonshadow":
		if dark {
			return Color{R: 118, G: 118, B: 118, A: 255}, true
		}
		return Color{R: 118, G: 118, B: 118, A: 255}, true
	case "buttonface", "threedface", "threedhighlight":
		if dark {
			return Color{R: 59, G: 59, B: 59, A: 255}, true
		}
		return Color{R: 239, G: 239, B: 239, A: 255}, true
	case "canvas", "field", "menu", "window", "infobackground", "background", "appworkspace", "scrollbar":
		if dark {
			return Color{R: 28, G: 28, B: 28, A: 255}, true
		}
		return Color{R: 255, G: 255, B: 255, A: 255}, true
	case "graytext", "inactivecaptiontext":
		if dark {
			return Color{R: 153, G: 153, B: 153, A: 255}, true
		}
		return Color{R: 109, G: 109, B: 109, A: 255}, true
	case "linktext":
		if dark {
			return Color{R: 158, G: 203, B: 255, A: 255}, true
		}
		return Color{R: 0, G: 0, B: 238, A: 255}, true
	case "visitedtext":
		if dark {
			return Color{R: 216, G: 180, B: 254, A: 255}, true
		}
		return Color{R: 85, G: 26, B: 139, A: 255}, true
	case "activetext":
		return Color{R: 238, G: 0, B: 0, A: 255}, true
	case "mark":
		return Color{R: 255, G: 255, B: 0, A: 255}, true
	case "marktext":
		return Color{A: 255}, true
	case "activecaption", "captiontext":
		if dark {
			return Color{R: 255, G: 255, B: 255, A: 255}, true
		}
		return Color{A: 255}, true
	case "inactivecaption":
		if dark {
			return Color{R: 59, G: 59, B: 59, A: 255}, true
		}
		return Color{R: 240, G: 240, B: 240, A: 255}, true
	default:
		return Color{}, false
	}
}

func colorFunctionArgs(s string, prefixes ...string) (string, bool) {
	lower := strings.ToLower(s)
	if !strings.HasSuffix(lower, ")") {
		return "", false
	}
	for _, p := range prefixes {
		if strings.HasPrefix(lower, p+"(") {
			return s[len(p)+1 : len(s)-1], true
		}
	}
	return "", false
}

func splitColorFields(s string) []string {
	var out []string
	depth := 0
	start := -1
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
			if start < 0 {
				start = i
			}
		case ')':
			if depth > 0 {
				depth--
			}
			if start < 0 {
				start = i
			}
		case ' ', '\t', '\n', '\r', ',':
			if depth == 0 {
				if start >= 0 {
					out = append(out, s[start:i])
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
		out = append(out, s[start:])
	}
	return out
}

func isColorFuncToken(token string) bool {
	lower := strings.ToLower(strings.TrimSpace(token))
	for _, name := range []string{"calc(", "min(", "max(", "clamp(", "sign(", "abs(", "round(", "mod(", "rem(", "sin(", "cos(", "tan(", "asin(", "acos(", "atan(", "atan2(", "pow(", "sqrt(", "hypot(", "log(", "exp(", "sibling-index(", "sibling-count("} {
		if strings.HasPrefix(lower, name) {
			return true
		}
	}
	return false
}

func evalColorFuncToken(token string) (float64, bool) {
	if !isColorFuncToken(token) {
		return 0, false
	}
	parsed := ParseValue(strings.TrimSpace(token))
	if parsed.Type != ValueFunc {
		return 0, false
	}
	v, ok := EvalFuncWithBase(parsed.Func, parsed.Str, 16, 1440, 900, 100)
	return float64(v), ok
}

func colorComponents(body string) (vals []string, alpha string, hasAlpha bool, ok bool) {
	depth := 0
	slash := -1
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '/':
			if depth == 0 {
				slash = i
			}
		}
		if slash >= 0 {
			break
		}
	}
	if slash >= 0 {
		alpha, hasAlpha = strings.TrimSpace(body[slash+1:]), true
		body = body[:slash]
	}
	vals = splitColorFields(body)
	if !hasAlpha && len(vals) == 4 {
		alpha, hasAlpha, vals = vals[3], true, vals[:3]
	}
	if hasAlpha && len(splitColorFields(alpha)) != 1 {
		return nil, "", false, false
	}
	if hasAlpha && !validAlphaToken(alpha) {
		return nil, "", false, false
	}
	return vals, alpha, hasAlpha, len(vals) == 3
}

func validAlphaToken(token string) bool {
	token = strings.TrimSpace(strings.ToLower(token))
	if token == "" {
		return false
	}
	if token == "none" {
		return true
	}
	if strings.HasPrefix(token, "calc(") {
		return strings.HasSuffix(token, ")")
	}
	if strings.HasSuffix(token, "%") {
		token = strings.TrimSpace(token[:len(token)-1])
	}
	_, err := strconv.ParseFloat(token, 64)
	return err == nil
}

func alphaComponent(s string, present bool) uint8 {
	if !present {
		return 255
	}
	return clampByte(parseAlpha(s))
}

func parseRGBLike(body string) (Color, bool) {
	vals, alpha, hasAlpha, ok := colorComponents(body)
	if !ok {
		return Color{}, false
	}
	return Color{
		R: clampByte(parseComponent(vals[0])),
		G: clampByte(parseComponent(vals[1])),
		B: clampByte(parseComponent(vals[2])),
		A: alphaComponent(alpha, hasAlpha),
	}, true
}

func parseHSLLike(body string) (Color, bool) {
	vals, alpha, hasAlpha, ok := colorComponents(body)
	if !ok {
		return Color{}, false
	}
	r, g, b := hslToRGB(parseHueAngle(vals[0]), parseHSLPercent(vals[1]), parseHSLPercent(vals[2]))
	return Color{R: r, G: g, B: b, A: alphaComponent(alpha, hasAlpha)}, true
}

func parseHSLPercent(value string) float64 {
	value = strings.TrimSpace(value)
	if v, ok := evalColorFuncToken(value); ok {
		if math.IsNaN(v) {
			return 0
		}
		return math.Max(0, math.Min(1, v/100))
	}
	if isColorFuncToken(value) {
		return 0
	}
	if strings.HasSuffix(value, "%") {
		value = strings.TrimSpace(strings.TrimSuffix(value, "%"))
	}
	percentage := parseFloat(value) / 100
	return math.Max(0, math.Min(1, percentage))
}

func parseHueAngle(s string) float64 {
	s = strings.TrimSpace(s)
	lower := strings.ToLower(s)
	if v, ok := evalColorFuncToken(s); ok {
		if math.IsInf(v, 0) || math.IsNaN(v) {
			return 0
		}
		if strings.Contains(lower, "deg") && !strings.Contains(lower, "rad") {
			return v * 180 / math.Pi
		}
		return v
	}
	if isColorFuncToken(s) {
		return 0
	}
	for _, unit := range []string{"grad", "turn", "deg", "rad"} {
		if !strings.HasSuffix(lower, unit) {
			continue
		}
		v := parseFloat(s[:len(s)-len(unit)])
		switch unit {
		case "grad":
			return v * 360 / 400
		case "turn":
			return v * 360
		case "rad":
			return v * 180 / math.Pi
		}
		return v
	}
	return parseFloat(s)
}

func parsePercent(s string) float64 {
	s = strings.TrimSpace(s)
	if v, ok := evalColorFuncToken(s); ok {
		if math.IsNaN(v) {
			return 0
		}
		return v / 100
	}
	if isColorFuncToken(s) {
		return 0
	}
	if strings.HasSuffix(s, "%") {
		return parseFloat(s[:len(s)-1]) / 100
	}
	return parseFloat(s) / 100
}

func isASCIIHexDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] >= '0' && s[i] <= '9':
		case s[i] >= 'a' && s[i] <= 'f':
		case s[i] >= 'A' && s[i] <= 'F':
		default:
			return false
		}
	}
	return true
}

func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if b[j] >= 'A' && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

func parseHex(s string) (Color, bool) {
	s = s[1:]
	if !isASCIIHexDigits(s) {
		return Color{}, false
	}
	switch len(s) {
	case 3:
		r := unhex(s[0]) * 17
		g := unhex(s[1]) * 17
		b := unhex(s[2]) * 17
		return Color{R: r, G: g, B: b, A: 255}, true
	case 4:
		r := unhex(s[0]) * 17
		g := unhex(s[1]) * 17
		b := unhex(s[2]) * 17
		a := unhex(s[3]) * 17
		return Color{R: r, G: g, B: b, A: a}, true
	case 6:
		r := unhex(s[0])<<4 | unhex(s[1])
		g := unhex(s[2])<<4 | unhex(s[3])
		b := unhex(s[4])<<4 | unhex(s[5])
		return Color{R: r, G: g, B: b, A: 255}, true
	case 8:
		r := unhex(s[0])<<4 | unhex(s[1])
		g := unhex(s[2])<<4 | unhex(s[3])
		b := unhex(s[4])<<4 | unhex(s[5])
		a := unhex(s[6])<<4 | unhex(s[7])
		return Color{R: r, G: g, B: b, A: a}, true
	}
	return Color{}, false
}

func unhex(c byte) uint8 {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10
	}
	return 0
}

func hslToRGB(h, s, l float64) (uint8, uint8, uint8) {
	r, g, b := hslToRGBFloat(h, s, l)
	return clampByte(r*255 + 1e-4), clampByte(g*255 + 1e-4), clampByte(b*255 + 1e-4)
}

func hslToRGBFloat(h, s, l float64) (float64, float64, float64) {
	h = math.Mod(h, 360) / 360.0
	if h < 0 {
		h += 1
	}
	var r, g, b float64
	if s == 0 {
		r = l
		g = l
		b = l
	} else {
		var q float64
		if l < 0.5 {
			q = l * (1 + s)
		} else {
			q = l + s - l*s
		}
		p := 2*l - q
		r = hueToRGB(p, q, h+1.0/3.0)
		g = hueToRGB(p, q, h)
		b = hueToRGB(p, q, h-1.0/3.0)
	}
	return r, g, b
}

func hueToRGB(p, q, t float64) float64 {
	if t < 0 {
		t += 1
	}
	if t > 1 {
		t -= 1
	}
	if t < 1.0/6.0 {
		return p + (q-p)*6*t
	}
	if t < 1.0/2.0 {
		return q
	}
	if t < 2.0/3.0 {
		return p + (q-p)*(2.0/3.0-t)*6
	}
	return p
}

func parseComponent(s string) float64 {
	s = strings.TrimSpace(s)
	if v, ok := evalColorFuncToken(s); ok {
		if math.IsNaN(v) {
			return 0
		}
		if strings.Contains(s, "%") {
			return v / 100 * 255
		}
		return v
	}
	if isColorFuncToken(s) {
		return 0
	}
	if strings.HasSuffix(s, "%") {
		return parseFloat(s[:len(s)-1]) / 100 * 255
	}
	return parseFloat(s)
}

func parseAlpha(s string) float64 {
	s = strings.TrimSpace(s)
	if v, ok := evalColorFuncToken(s); ok {
		if math.IsNaN(v) {
			return 0
		}
		if math.IsInf(v, 1) {
			return 255
		}
		if math.IsInf(v, -1) {
			return 0
		}
		if strings.Contains(s, "%") {
			return v / 100 * 255
		}
		return v * 255
	}
	if isColorFuncToken(s) {
		return 0
	}
	if strings.HasSuffix(s, "%") {
		return parseFloat(s[:len(s)-1]) / 100 * 255
	}
	return parseFloat(s) * 255
}

func clampByte(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v + 0.5)
}

var namedColors = map[string]Color{
	"aliceblue":            {240, 248, 255, 255},
	"antiquewhite":         {250, 235, 215, 255},
	"aquamarine":           {127, 255, 212, 255},
	"azure":                {240, 255, 255, 255},
	"beige":                {245, 245, 220, 255},
	"bisque":               {255, 228, 196, 255},
	"blanchedalmond":       {255, 235, 205, 255},
	"blueviolet":           {138, 43, 226, 255},
	"burlywood":            {222, 184, 135, 255},
	"cadetblue":            {95, 158, 160, 255},
	"chartreuse":           {127, 255, 0, 255},
	"chocolate":            {210, 105, 30, 255},
	"cornflowerblue":       {100, 149, 237, 255},
	"cornsilk":             {255, 248, 220, 255},
	"darkcyan":             {0, 139, 139, 255},
	"darkgoldenrod":        {184, 134, 11, 255},
	"darkkhaki":            {189, 183, 107, 255},
	"darkmagenta":          {139, 0, 139, 255},
	"darkolivegreen":       {85, 107, 47, 255},
	"darkorange":           {255, 140, 0, 255},
	"darkorchid":           {153, 50, 204, 255},
	"darksalmon":           {233, 150, 122, 255},
	"darkseagreen":         {143, 188, 143, 255},
	"darkslateblue":        {72, 61, 139, 255},
	"darkslategray":        {47, 79, 79, 255},
	"darkslategrey":        {47, 79, 79, 255},
	"darkturquoise":        {0, 206, 209, 255},
	"darkviolet":           {148, 0, 211, 255},
	"deeppink":             {255, 20, 147, 255},
	"deepskyblue":          {0, 191, 255, 255},
	"dimgray":              {105, 105, 105, 255},
	"dimgrey":              {105, 105, 105, 255},
	"dodgerblue":           {30, 144, 255, 255},
	"firebrick":            {178, 34, 34, 255},
	"floralwhite":          {255, 250, 240, 255},
	"forestgreen":          {34, 139, 34, 255},
	"gainsboro":            {220, 220, 220, 255},
	"ghostwhite":           {248, 248, 255, 255},
	"goldenrod":            {218, 165, 32, 255},
	"greenyellow":          {173, 255, 47, 255},
	"honeydew":             {240, 255, 240, 255},
	"hotpink":              {255, 105, 180, 255},
	"indianred":            {205, 92, 92, 255},
	"lavenderblush":        {255, 240, 245, 255},
	"lawngreen":            {124, 252, 0, 255},
	"lemonchiffon":         {255, 250, 205, 255},
	"lightcoral":           {240, 128, 128, 255},
	"lightcyan":            {224, 255, 255, 255},
	"lightgoldenrodyellow": {250, 250, 210, 255},
	"lightpink":            {255, 182, 193, 255},
	"lightsalmon":          {255, 160, 122, 255},
	"lightseagreen":        {32, 178, 170, 255},
	"lightskyblue":         {135, 206, 250, 255},
	"lightslategray":       {119, 136, 153, 255},
	"lightslategrey":       {119, 136, 153, 255},
	"lightsteelblue":       {176, 196, 222, 255},
	"limegreen":            {50, 205, 50, 255},
	"linen":                {250, 240, 230, 255},
	"mediumaquamarine":     {102, 205, 170, 255},
	"mediumblue":           {0, 0, 205, 255},
	"mediumorchid":         {186, 85, 211, 255},
	"mediumpurple":         {147, 112, 219, 255},
	"mediumseagreen":       {60, 179, 113, 255},
	"mediumslateblue":      {123, 104, 238, 255},
	"mediumspringgreen":    {0, 250, 154, 255},
	"mediumturquoise":      {72, 209, 204, 255},
	"mediumvioletred":      {199, 21, 133, 255},
	"midnightblue":         {25, 25, 112, 255},
	"mintcream":            {245, 255, 250, 255},
	"mistyrose":            {255, 228, 225, 255},
	"moccasin":             {255, 228, 181, 255},
	"navajowhite":          {255, 222, 173, 255},
	"oldlace":              {253, 245, 230, 255},
	"olivedrab":            {107, 142, 35, 255},
	"orangered":            {255, 69, 0, 255},
	"orchid":               {218, 112, 214, 255},
	"palegoldenrod":        {238, 232, 170, 255},
	"palegreen":            {152, 251, 152, 255},
	"paleturquoise":        {175, 238, 238, 255},
	"palevioletred":        {219, 112, 147, 255},
	"papayawhip":           {255, 239, 213, 255},
	"peachpuff":            {255, 218, 185, 255},
	"peru":                 {205, 133, 63, 255},
	"plum":                 {221, 160, 221, 255},
	"powderblue":           {176, 224, 230, 255},
	"rebeccapurple":        {102, 51, 153, 255},
	"rosybrown":            {188, 143, 143, 255},
	"royalblue":            {65, 105, 225, 255},
	"saddlebrown":          {139, 69, 19, 255},
	"sandybrown":           {244, 164, 96, 255},
	"seagreen":             {46, 139, 87, 255},
	"seashell":             {255, 245, 238, 255},
	"sienna":               {160, 82, 45, 255},
	"slateblue":            {106, 90, 205, 255},
	"slategrey":            {112, 128, 144, 255},
	"springgreen":          {0, 255, 127, 255},
	"transparent":          {0, 0, 0, 0},
	"black":                {0, 0, 0, 255},
	"white":                {255, 255, 255, 255},
	"red":                  {255, 0, 0, 255},
	"green":                {0, 128, 0, 255},
	"blue":                 {0, 0, 255, 255},
	"yellow":               {255, 255, 0, 255},
	"cyan":                 {0, 255, 255, 255},
	"aqua":                 {0, 255, 255, 255},
	"magenta":              {255, 0, 255, 255},
	"fuchsia":              {255, 0, 255, 255},
	"silver":               {192, 192, 192, 255},
	"gray":                 {128, 128, 128, 255},
	"grey":                 {128, 128, 128, 255},
	"maroon":               {128, 0, 0, 255},
	"olive":                {128, 128, 0, 255},
	"lime":                 {0, 255, 0, 255},
	"teal":                 {0, 128, 128, 255},
	"navy":                 {0, 0, 128, 255},
	"orange":               {255, 165, 0, 255},
	"purple":               {128, 0, 128, 255},
	"pink":                 {255, 192, 203, 255},
	"brown":                {165, 42, 42, 255},
	"coral":                {255, 127, 80, 255},
	"crimson":              {220, 20, 60, 255},
	"darkblue":             {0, 0, 139, 255},
	"darkgray":             {169, 169, 169, 255},
	"darkgrey":             {169, 169, 169, 255},
	"darkgreen":            {0, 100, 0, 255},
	"darkred":              {139, 0, 0, 255},
	"gold":                 {255, 215, 0, 255},
	"indigo":               {75, 0, 130, 255},
	"ivory":                {255, 255, 240, 255},
	"khaki":                {240, 230, 140, 255},
	"lavender":             {230, 230, 250, 255},
	"lightblue":            {173, 216, 230, 255},
	"lightgray":            {211, 211, 211, 255},
	"lightgrey":            {211, 211, 211, 255},
	"lightgreen":           {144, 238, 144, 255},
	"lightyellow":          {255, 255, 224, 255},
	"tomato":               {255, 99, 71, 255},
	"salmon":               {250, 128, 114, 255},
	"skyblue":              {135, 206, 235, 255},
	"slategray":            {112, 128, 144, 255},
	"snow":                 {255, 250, 250, 255},
	"steelblue":            {70, 130, 180, 255},
	"tan":                  {210, 180, 140, 255},
	"thistle":              {216, 191, 216, 255},
	"turquoise":            {64, 224, 208, 255},
	"violet":               {238, 130, 238, 255},
	"wheat":                {245, 222, 179, 255},
	"whitesmoke":           {245, 245, 245, 255},
	"yellowgreen":          {154, 205, 50, 255},
}

func (v Value) FuncHasPercent() bool {
	return v.Type == ValueFunc && strings.Contains(v.Str, "%")
}

func (v Value) ToLength() float32 {
	switch v.Type {
	case ValueFunc:
		if f, ok := EvalFunc(v.Func, v.Str, 0, 0, 0); ok {
			return f
		}
		return 0
	case ValueLength:
		return toPixels(v.Num, v.Unit)
	case ValueNumber:
		return float32(v.Num)
	case ValuePercentage:
		return -10000 - float32(v.Num)
	}
	return 0
}

func (v Value) ToLengthWithEm(fontSize float32) float32 {
	return v.ToLengthWithFullContext(fontSize, 16, 1440, 900)
}

func (v Value) ToLengthWithEmAndRem(fontSize, rootFontSize float32) float32 {
	return v.ToLengthWithFullContext(fontSize, rootFontSize, 1440, 900)
}

func (v Value) ToLengthWithContext(em, vw, vh float32) float32 {
	return v.ToLengthWithFullContext(em, 16, vw, vh)
}

func (v Value) ToLengthWithFullContext(em, rem, vw, vh float32) float32 {
	if vw <= 0 {
		vw = 1440
	}
	if vh <= 0 {
		vh = 900
	}
	if rem <= 0 {
		rem = 16
	}
	switch v.Type {
	case ValueFunc:
		if f, ok := EvalFuncWithRem(v.Func, v.Str, em, rem, vw, vh); ok {
			return f
		}
		return 0
	case ValueLength:
		switch v.Unit {
		case "vw", "svw", "dvw", "lvw", "vi":
			return float32(v.Num) * vw / 100
		case "vh", "svh", "dvh", "lvh", "vb":
			return float32(v.Num) * vh / 100
		case "vmin", "svmin", "dvmin", "lvmin":
			m := vw
			if vh < m {
				m = vh
			}
			return float32(v.Num) * m / 100
		case "vmax", "svmax", "dvmax", "lvmax":
			m := vw
			if vh > m {
				m = vh
			}
			return float32(v.Num) * m / 100
		case "cqw", "cqi":
			return float32(v.Num) * vw / 100
		case "cqh", "cqb":
			return float32(v.Num) * vh / 100
		case "cqmin":
			m := vw
			if vh < m {
				m = vh
			}
			return float32(v.Num) * m / 100
		case "cqmax":
			m := vw
			if vh > m {
				m = vh
			}
			return float32(v.Num) * m / 100
		case "em", "ex":
			if em > 0 {
				return float32(v.Num) * em
			}
			return float32(v.Num) * 16
		case "ch":
			if em <= 0 {
				em = 16
			}
			return float32(v.Num) * em * 0.5
		case "rem":
			return float32(v.Num) * rem
		default:
			return toPixels(v.Num, v.Unit)
		}
	case ValueNumber:
		return float32(v.Num)
	case ValuePercentage:
		return -10000 - float32(v.Num)
	}
	return 0
}

func (v Value) ToLengthWithContainerContext(em, rem, vw, vh, cqW, cqH float32) float32 {
	if cqW <= 0 {
		cqW = vw
		if cqW <= 0 {
			cqW = 1440
		}
	}
	if cqH <= 0 {
		cqH = vh
		if cqH <= 0 {
			cqH = 900
		}
	}
	if v.Type == ValueLength {
		switch v.Unit {
		case "cqw", "cqi":
			return float32(v.Num) * cqW / 100
		case "cqh", "cqb":
			return float32(v.Num) * cqH / 100
		case "cqmin":
			m := cqW
			if cqH < m {
				m = cqH
			}
			return float32(v.Num) * m / 100
		case "cqmax":
			m := cqW
			if cqH > m {
				m = cqH
			}
			return float32(v.Num) * m / 100
		}
	}
	return v.ToLengthWithFullContext(em, rem, vw, vh)
}

func toPixels(num float64, unit string) float32 {
	switch unit {
	case "px", "":
		return float32(num)
	case "em", "rem", "ex":
		return float32(num * 16)
	case "ch":
		return float32(num * 8)
	case "pt":
		return float32(num * 96 / 72)
	case "pc":
		return float32(num * 16)
	case "in":
		return float32(num * 96)
	case "cm":
		return float32(num * 96 / 2.54)
	case "mm":
		return float32(num * 96 / 25.4)
	case "vw", "svw", "dvw", "lvw", "vi", "cqw", "cqi":
		return float32(num * 1440 / 100)
	case "vh", "svh", "dvh", "lvh", "vb", "cqh", "cqb":
		return float32(num * 900 / 100)
	case "vmin", "svmin", "dvmin", "lvmin", "cqmin":
		return float32(num * 900 / 100)
	case "vmax", "svmax", "dvmax", "lvmax", "cqmax":
		return float32(num * 1440 / 100)
	}
	return float32(num)
}
