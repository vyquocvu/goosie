package engine

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/style"
)

func canonicalSizeComponent(token string, fontSize []float32) string {
	em := float32(16)
	if len(fontSize) > 0 && fontSize[0] > 0 {
		em = fontSize[0]
	}
	parsed := css.ParseValue(token)
	switch parsed.Type {
	case css.ValueFunc:
		if v, ok := css.EvalFuncWithRem(parsed.Func, parsed.Str, em, 16, 1440, 900); ok {
			if v < 0 {
				v = 0
			}
			return formatCSSNumber(float64(v)) + "px"
		}
	case css.ValuePercentage:
		return formatCSSNumber(parsed.Num) + "%"
	case css.ValueLength:
		if parsed.Unit == "em" || parsed.Unit == "ex" {
			return formatCSSNumber(float64(parsed.Num*float64(em))) + "px"
		}
	}
	return token
}

func canonicalPositionLength(token string, fontSize float32) string {
	parsed := css.ParseValue(token)
	switch parsed.Type {
	case css.ValueFunc:
		if v, ok := css.EvalFuncWithRem(parsed.Func, parsed.Str, fontSize, 16, 1440, 900); ok {
			return formatCSSNumber(float64(v)) + "px"
		}
	case css.ValuePercentage:
		return formatCSSNumber(parsed.Num) + "%"
	case css.ValueLength:
		if parsed.Unit == "em" || parsed.Unit == "ex" {
			return formatCSSNumber(parsed.Num*float64(fontSize)) + "px"
		}
	}
	return token
}

func gradientFunctionName(value string) (string, string, bool) {
	trimmed := strings.TrimSpace(value)
	lower := strings.ToLower(trimmed)
	for _, name := range []string{"repeating-linear-gradient", "repeating-radial-gradient", "repeating-conic-gradient", "linear-gradient", "radial-gradient", "conic-gradient"} {
		if strings.HasPrefix(lower, name+"(") {
			inner := trimmed[len(name)+1:]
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
			return name, inner, true
		}
	}
	return "", "", false
}

func canonicalGradientLayer(value string, color css.Color, fontSize, lineHeight float32) string {
	name, inner, ok := gradientFunctionName(value)
	if !ok {
		return value
	}
	parts := splitTopLevelComma(inner)
	if len(parts) == 0 {
		return value
	}
	descriptor := ""
	start := 0
	if !gradientStartsColor(parts[0]) {
		descriptor = strings.TrimSpace(parts[0])
		start = 1
	}
	if start >= len(parts) {
		return value
	}
	canonicalDesc := normalizeGradientDescriptor(name, descriptor, fontSize, lineHeight)
	stops := make([]string, 0, len(parts)-start)
	for _, part := range parts[start:] {
		stops = append(stops, canonicalGradientStops(part, color, fontSize, lineHeight)...)
	}
	out := make([]string, 0, len(stops)+1)
	if canonicalDesc != "" {
		out = append(out, canonicalDesc)
	}
	out = append(out, stops...)
	return name + "(" + strings.Join(out, ", ") + ")"
}

func gradientStartsColor(part string) bool {
	fields := splitTopLevelSpaceTokens(strings.TrimSpace(part))
	if len(fields) == 0 {
		return false
	}
	lower := strings.ToLower(strings.TrimSpace(fields[0]))
	if lower == "currentcolor" {
		return true
	}
	if strings.HasPrefix(lower, "rgb(") || strings.HasPrefix(lower, "rgba(") || strings.HasPrefix(lower, "hsl(") ||
		strings.HasPrefix(lower, "hsla(") || strings.HasPrefix(lower, "hwb(") || strings.HasPrefix(lower, "lab(") ||
		strings.HasPrefix(lower, "oklab(") || strings.HasPrefix(lower, "lch(") || strings.HasPrefix(lower, "oklch(") ||
		strings.HasPrefix(lower, "color(") || strings.HasPrefix(lower, "color-mix(") || strings.HasPrefix(lower, "light-dark(") {
		return true
	}
	if _, ok := css.ParseColor(lower); ok {
		return true
	}
	return false
}

func canonicalGradientStops(part string, color css.Color, fontSize, lineHeight float32) []string {
	fields := splitTopLevelSpaceTokens(strings.TrimSpace(part))
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		lower := strings.ToLower(field)
		if lower == "currentcolor" {
			out = append(out, cssColor(color))
			continue
		}
		if parsed, ok := css.ParseColor(field); ok {
			out = append(out, cssColor(parsed))
			continue
		}
		if isAngleGradientToken(lower) {
			out = append(out, canonicalGradientAngle(field, fontSize))
			continue
		}
		parsed := css.ParseValue(field)
		if parsed.Type == css.ValueFunc || parsed.Type == css.ValuePercentage || parsed.Type == css.ValueLength {
			resolved := gradientLengthToken(field, fontSize, lineHeight, false)
			if resolved != "" {
				out = append(out, resolved)
				continue
			}
		}
		out = append(out, field)
	}
	if len(out) >= 3 {
		colorField := out[0]
		if strings.HasPrefix(strings.ToLower(colorField), "rgb(") || strings.HasPrefix(strings.ToLower(colorField), "rgba(") || strings.HasPrefix(strings.ToLower(colorField), "hsl(") || strings.HasPrefix(strings.ToLower(colorField), "hsla(") || strings.HasPrefix(strings.ToLower(colorField), "hwb(") || strings.HasPrefix(strings.ToLower(colorField), "lab(") || strings.HasPrefix(strings.ToLower(colorField), "oklab(") || strings.HasPrefix(strings.ToLower(colorField), "lch(") || strings.HasPrefix(strings.ToLower(colorField), "oklch(") || strings.HasPrefix(strings.ToLower(colorField), "color(") || strings.HasPrefix(strings.ToLower(colorField), "color-mix(") {
			allPos := true
			for _, p := range out[1:] {
				pv := css.ParseValue(p)
				if pv.Type != css.ValuePercentage && pv.Type != css.ValueLength && pv.Type != css.ValueFunc && pv.Type != css.ValueNumber {
					// allow numeric 0
					if !(pv.Type == css.ValueNumber && pv.Num == 0) {
						allPos = false
						break
					}
				}
			}
			if allPos {
				expanded := make([]string, 0, len(out)-1)
				for _, p := range out[1:] {
					expanded = append(expanded, colorField+" "+p)
				}
				return expanded
			}
		}
	}
	return []string{strings.Join(out, " ")}
}

func isAngleGradientToken(value string) bool {
	if strings.HasPrefix(value, "calc(") {
		return strings.Contains(value, "deg") || strings.Contains(value, "rad") || strings.Contains(value, "turn") || strings.Contains(value, "grad")
	}
	for _, suffix := range []string{"deg", "rad", "turn", "grad"} {
		if strings.HasSuffix(value, suffix) {
			return true
		}
	}
	return false
}

func evalAngleCalcDeg(value string) (float64, bool) {
	lower := strings.ToLower(strings.TrimSpace(value))
	if !strings.HasPrefix(lower, "calc(") || !strings.HasSuffix(lower, ")") {
		return 0, false
	}
	inner := strings.TrimSpace(value[len("calc(") : len(value)-1])
	expr := replaceAngleUnitsToDegPx(inner)
	if expr == "" {
		return 0, false
	}
	v, ok := css.EvalFunc("calc", expr, 16, 1440, 900)
	if !ok {
		return 0, false
	}
	return float64(v), true
}

func replaceAngleUnitsToDegPx(expr string) string {
	var b strings.Builder
	sawUnit := false
	for i := 0; i < len(expr); {
		ch := expr[i]
		if (ch >= '0' && ch <= '9') || ((ch == '-' || ch == '+') && i+1 < len(expr) && ((expr[i+1] >= '0' && expr[i+1] <= '9') || expr[i+1] == '.')) || (ch == '.' && i+1 < len(expr) && expr[i+1] >= '0' && expr[i+1] <= '9') {
			j := i
			if j < len(expr) && (expr[j] == '+' || expr[j] == '-') {
				j++
			}
			for j < len(expr) && ((expr[j] >= '0' && expr[j] <= '9') || expr[j] == '.') {
				j++
			}
			if j < len(expr) && (expr[j] == 'e' || expr[j] == 'E') {
				k := j + 1
				if k < len(expr) && (expr[k] == '+' || expr[k] == '-') {
					k++
				}
				digits := k < len(expr) && expr[k] >= '0' && expr[k] <= '9'
				for k < len(expr) && expr[k] >= '0' && expr[k] <= '9' {
					k++
				}
				if digits {
					j = k
				}
			}
			numStr := expr[i:j]
			lower := strings.ToLower(expr[j:])
			scale := 0.0
			unitLen := 0
			switch {
			case strings.HasPrefix(lower, "turn"):
				scale, unitLen = 360, 4
			case strings.HasPrefix(lower, "grad"):
				scale, unitLen = 0.9, 4
			case strings.HasPrefix(lower, "rad"):
				scale, unitLen = 57.29577951308232, 3
			case strings.HasPrefix(lower, "deg"):
				scale, unitLen = 1, 3
			}
			if unitLen > 0 {
				n, err := strconv.ParseFloat(numStr, 64)
				if err != nil {
					return ""
				}
				b.WriteString(strconv.FormatFloat(n*scale, 'f', 6, 64))
				b.WriteString("px")
				sawUnit = true
				i = j + unitLen
				continue
			}
			b.WriteString(expr[i:j])
			i = j
			continue
		}
		b.WriteByte(ch)
		i++
	}
	if !sawUnit {
		return ""
	}
	return b.String()
}

func canonicalGradientAngle(value string, fontSize float32) string {
	lower := strings.ToLower(strings.TrimSpace(value))
	if strings.HasPrefix(lower, "calc(") {
		if v, ok := evalAngleCalcDeg(value); ok {
			return trimFixedNumber(strconv.FormatFloat(v, 'f', 4, 64)) + "deg"
		}
		parsed := css.ParseValue(value)
		if parsed.Type == css.ValueFunc {
			if v, ok := css.EvalFuncWithRem(parsed.Func, parsed.Str, fontSize, 16, 1440, 900); ok {
				if strings.Contains(lower, "turn") {
					return trimFixedNumber(strconv.FormatFloat(float64(v)*360, 'f', 4, 64)) + "deg"
				}
				return trimFixedNumber(strconv.FormatFloat(float64(v)*57.29577951308232, 'f', 3, 64)) + "deg"
			}
		}
		return value
	}
	for _, item := range []struct {
		suffix    string
		scale     float64
		precision int
	}{{"turn", 360, 4}, {"rad", 57.29577951308232, 3}, {"grad", 0.9, 3}, {"deg", 1, 4}} {
		if strings.HasSuffix(lower, item.suffix) {
			n, err := strconv.ParseFloat(strings.TrimSpace(lower[:len(lower)-len(item.suffix)]), 64)
			if err == nil {
				return trimFixedNumber(strconv.FormatFloat(n*item.scale, 'f', item.precision, 64)) + "deg"
			}
		}
	}
	return value
}

func gradientLengthToken(token string, fontSize, lineHeight float32, clampZero bool) string {
	lower := strings.ToLower(strings.TrimSpace(token))
	if lower == "center" {
		return "50%"
	}
	parsed := css.ParseValue(token)
	switch parsed.Type {
	case css.ValuePercentage:
		return formatCSSNumber(parsed.Num) + "%"
	case css.ValueLength:
		var value float32
		switch parsed.Unit {
		case "lh":
			value = float32(parsed.Num) * lineHeight
		case "em", "ex":
			value = float32(parsed.Num) * fontSize
		default:
			value = parsed.ToLengthWithEmAndRem(fontSize, 16)
		}
		if clampZero && value < 0 {
			value = 0
		}
		return px(value)
	case css.ValueFunc:
		hasPct := strings.Contains(lower, "%")
		hasLen := strings.Contains(lower, "px") || strings.Contains(lower, "em") || strings.Contains(lower, "rem") || strings.Contains(lower, "vw") || strings.Contains(lower, "vh") || strings.Contains(lower, "vmin") || strings.Contains(lower, "vmax") || strings.Contains(lower, "cm") || strings.Contains(lower, "mm") || strings.Contains(lower, "in") || strings.Contains(lower, "pt") || strings.Contains(lower, "pc") || strings.Contains(lower, "q") || strings.Contains(lower, "lh") || strings.Contains(lower, "ch") || strings.Contains(lower, "ex")
		if hasPct && hasLen {
			return token
		}
		if hasPct {
			if v, ok := css.EvalFuncWithBase(parsed.Func, parsed.Str, fontSize, 1440, 900, 100); ok {
				return formatCSSNumber(float64(v)) + "%"
			}
		}
		if v, ok := css.EvalFuncWithRem(parsed.Func, parsed.Str, fontSize, 16, 1440, 900); ok {
			if clampZero && v < 0 {
				v = 0
			}
			return px(v)
		}
	}
	return token
}

func normalizeGradientDescriptor(name, descriptor string, fontSize, lineHeight float32) string {
	if strings.TrimSpace(descriptor) == "" {
		return ""
	}
	radial := strings.Contains(name, "radial")
	conic := strings.Contains(name, "conic")
	fields := splitTopLevelSpaceTokens(strings.TrimSpace(descriptor))
	if conic {
		var out []string
		for i := 0; i < len(fields); i++ {
			switch strings.ToLower(fields[i]) {
			case "from":
				if i+1 < len(fields) {
					angle := canonicalGradientAngle(fields[i+1], fontSize)
					if angle != "0deg" {
						out = append(out, "from", angle)
					}
					i++
				}
			case "at":
				var positions []string
				for i+1 < len(fields) && len(positions) < 2 {
					positions = append(positions, gradientLengthToken(fields[i+1], fontSize, lineHeight, false))
					i++
				}
				joined := strings.Join(positions, " ")
				if joined != "" && joined != "50%" && joined != "50% 50%" {
					out = append(out, "at")
					out = append(out, positions...)
				}
			default:
				out = append(out, fields[i])
			}
		}
		return strings.Join(out, " ")
	}
	publicSize := radial
	sizeSeen := false
	for _, field := range fields {
		if strings.EqualFold(field, "at") {
			break
		}
		parsed := css.ParseValue(field)
		if parsed.Type == css.ValueLength || parsed.Type == css.ValuePercentage || parsed.Type == css.ValueFunc {
			sizeSeen = true
		}
	}
	var out []string
	for i := 0; i < len(fields); i++ {
		lower := strings.ToLower(fields[i])
		if lower == "farthest-corner" {
			continue
		}
		if lower == "at" {
			var positions []string
			for i+1 < len(fields) && len(positions) < 2 {
				if gradientStartsColor(fields[i+1]) {
					break
				}
				positions = append(positions, gradientLengthToken(fields[i+1], fontSize, lineHeight, false))
				i++
			}
			joined := strings.Join(positions, " ")
			if joined != "" && joined != "50%" && joined != "50% 50%" {
				out = append(out, "at")
				out = append(out, positions...)
			}
			continue
		}
		if (lower == "circle" || lower == "ellipse") && sizeSeen {
			continue
		}
		if lower == "circle" || lower == "ellipse" || lower == "closest-side" || lower == "closest-corner" ||
			lower == "farthest-side" || lower == "contain" || lower == "cover" {
			out = append(out, lower)
			continue
		}
		parsed := css.ParseValue(fields[i])
		if publicSize && (parsed.Type == css.ValueLength || parsed.Type == css.ValuePercentage || parsed.Type == css.ValueFunc) {
			out = append(out, gradientLengthToken(fields[i], fontSize, lineHeight, true))
			continue
		}
		if isAngleGradientToken(strings.ToLower(fields[i])) {
			out = append(out, canonicalGradientAngle(fields[i], fontSize))
			continue
		}
		out = append(out, fields[i])
	}
	return strings.Join(out, " ")
}

func classifyPositionFields(fields []string) (xFields, yFields []string) {
	if len(fields) == 2 {
		if axis, ok := isPositionAxisKeyword(strings.ToLower(fields[0])); ok && isPositionOffsetToken(fields[1]) {
			if axis == 0 {
				return []string{fields[0]}, []string{fields[1]}
			}
			return []string{fields[1]}, []string{fields[0]}
		}
	}
	centers := 0
	xSet, ySet := false, false
	for i := 0; i < len(fields); i++ {
		field := fields[i]
		lower := strings.ToLower(field)
		if axis, ok := isPositionAxisKeyword(lower); ok {
			hasOffset := i+1 < len(fields) && isPositionOffsetToken(fields[i+1])
			if axis == 0 {
				xFields = append(xFields, field)
				if hasOffset {
					xFields = append(xFields, fields[i+1])
					i++
				}
				xSet = true
			} else {
				yFields = append(yFields, field)
				if hasOffset {
					yFields = append(yFields, fields[i+1])
					i++
				}
				ySet = true
			}
			continue
		}
		if lower == "center" {
			centers++
			continue
		}
		if isPositionOffsetToken(field) {
			if centers > 0 && !xSet && !ySet {
				xFields = append(xFields, "center")
				centers--
				xSet = true
				yFields = append(yFields, field)
				ySet = true
				continue
			}
			if !xSet {
				xFields = append(xFields, field)
				xSet = true
			} else if !ySet {
				yFields = append(yFields, field)
				ySet = true
			} else {
				xFields = append(xFields, field)
			}
		}
	}
	if !xSet && centers > 0 {
		xFields = append(xFields, "center")
		centers--
	}
	if !ySet && centers > 0 {
		yFields = append(yFields, "center")
	}
	return xFields, yFields
}

func canonicalBackgroundPositionComputed(value string, fontSize float32) string {
	layers := splitTopLevelComma(value)
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		fields := splitTopLevelSpaceTokens(layer)
		xFields, yFields := classifyPositionFields(fields)
		x := "50%"
		if len(xFields) > 0 {
			x = canonicalPositionAxisToken(xFields, 0, fontSize, false)
		}
		y := "50%"
		if len(yFields) > 0 {
			y = canonicalPositionAxisToken(yFields, 1, fontSize, false)
		}
		out = append(out, x+" "+y)
	}
	return strings.Join(out, ", ")
}

func backgroundPositionAxisValue(cs *style.ComputedStyle, axis int) string {
	var rare style.RareStyle
	if cs != nil && cs.Rare != nil {
		rare = *cs.Rare
	}
	raw := rare.BackgroundPositionXRaw
	if axis == 1 {
		raw = rare.BackgroundPositionYRaw
	}
	if strings.TrimSpace(raw) == "" {
		raw = derivePositionAxis(rare.BackgroundPositionRaw, axis)
	}
	if strings.TrimSpace(raw) == "" {
		return "0%"
	}
	layers := splitTopLevelComma(raw)
	multiple := len(layers) > 1
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		fields := splitTopLevelSpaceTokens(layer)
		if len(fields) == 0 {
			out = append(out, "50%")
			continue
		}
		out = append(out, canonicalPositionAxisToken(fields, axis, cs.FontSize, multiple))
	}
	return strings.Join(out, ", ")
}

func derivePositionAxis(raw string, axis int) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	layers := splitTopLevelComma(raw)
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		fields := splitTopLevelSpaceTokens(layer)
		switch axis {
		case 0:
			if len(fields) > 0 {
				out = append(out, fields[0])
			}
		case 1:
			if len(fields) > 1 {
				out = append(out, fields[1])
			} else {
				out = append(out, "center")
			}
		}
	}
	return strings.Join(out, ", ")
}

func isPositionAxisKeyword(field string) (axis int, ok bool) {
	switch field {
	case "left", "right", "x-start", "x-end":
		return 0, true
	case "top", "bottom", "y-start", "y-end":
		return 1, true
	}
	return 0, false
}

func isPositionOffsetToken(field string) bool {
	if field == "center" {
		return false
	}
	if strings.HasPrefix(field, "calc(") || strings.HasPrefix(field, "min(") || strings.HasPrefix(field, "max(") || strings.HasPrefix(field, "clamp(") {
		return true
	}
	parsed := css.ParseValue(field)
	switch parsed.Type {
	case css.ValueNumber, css.ValuePercentage, css.ValueLength:
		return true
	}
	return false
}

func canonicalBackgroundPositionSpecified(value string) string {
	if isWideKeywordValue(value) {
		return value
	}
	layers := splitTopLevelComma(value)
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		fields := splitTopLevelSpaceTokens(layer)
		var xTokens, yTokens []string
		xSet, ySet := false, false
		centers := 0
		for i := 0; i < len(fields); i++ {
			field := fields[i]
			lower := strings.ToLower(field)
			if axis, ok := isPositionAxisKeyword(lower); ok {
				offset := ""
				if i+1 < len(fields) && isPositionOffsetToken(fields[i+1]) {
					offset = " " + fields[i+1]
					i++
				}
				if axis == 0 {
					xTokens = append(xTokens, field+offset)
					xSet = true
				} else {
					yTokens = append(yTokens, field+offset)
					ySet = true
				}
				continue
			}
			if lower == "center" {
				centers++
				continue
			}
			if isPositionOffsetToken(field) {
				if centers > 0 && !xSet && !ySet {
					xTokens = append(xTokens, "center")
					xSet = true
					centers--
					yTokens = append(yTokens, field)
					ySet = true
					continue
				}
				if !xSet {
					xTokens = append(xTokens, field)
					xSet = true
				} else if !ySet {
					yTokens = append(yTokens, field)
					ySet = true
				} else {
					xTokens = append(xTokens, field)
				}
			}
		}
		if !xSet && centers > 0 {
			xTokens = append(xTokens, "center")
			centers--
			xSet = true
		}
		if !ySet && centers > 0 {
			yTokens = append(yTokens, "center")
			centers--
			ySet = true
		}
		parts := append(append([]string{}, xTokens...), yTokens...)
		out = append(out, strings.Join(parts, " "))
	}
	return strings.Join(out, ", ")
}

func canonicalPositionSpecified(value string) string {
	layers := splitTopLevelComma(value)
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		fields := splitTopLevelSpaceTokens(layer)
		for i, field := range fields {
			if strings.HasPrefix(strings.ToLower(field), "calc(") && strings.HasSuffix(field, ")") {
				inner := field[len("calc(") : len(field)-1]
				if idx := strings.Index(inner, " - "); idx >= 0 {
					left := strings.TrimSpace(inner[:idx])
					right := strings.TrimSpace(inner[idx+3:])
					if !strings.Contains(left, "%") && !strings.Contains(right, "%") {
						fields[i] = "calc(-" + right + " + " + left + ")"
					}
				}
			}
		}
		out = append(out, strings.Join(fields, " "))
	}
	return strings.Join(out, ", ")
}

func canonicalPositionAxisToken(fields []string, axis int, fontSize float32, multiple bool) string {
	first := strings.ToLower(fields[0])
	isX := func(tok string) bool {
		switch tok {
		case "left", "right", "x-start", "x-end", "center":
			return true
		}
		return false
	}
	isY := func(tok string) bool {
		switch tok {
		case "top", "bottom", "y-start", "y-end", "center":
			return true
		}
		return false
	}
	base := ""
	mapped := map[string]string{"center": "50%"}
	if axis == 0 {
		mapped["left"] = "0%"
		mapped["right"] = "100%"
		mapped["x-start"], mapped["x-end"] = "x-start", "x-end"
		if !isX(first) {
			return canonicalPositionLength(first, fontSize)
		}
	} else {
		mapped["top"] = "0%"
		mapped["bottom"] = "100%"
		mapped["y-start"], mapped["y-end"] = "y-start", "y-end"
		if !isY(first) {
			return canonicalPositionLength(first, fontSize)
		}
	}
	base = mapped[first]
	if base == "x-start" || base == "x-end" || base == "y-start" || base == "y-end" {
		if multiple {
			switch base {
			case "x-start", "y-start":
				return "0%"
			default:
				return "100%"
			}
		}
		return base
	}
	if len(fields) < 2 {
		return base
	}
	offset := strings.ToLower(fields[1])
	parsed := css.ParseValue(offset)
	end := first == "right" || first == "x-end" || first == "bottom" || first == "y-end"
	switch parsed.Type {
	case css.ValuePercentage:
		value := parsed.Num
		baseValue := 0.0
		if base == "50%" {
			baseValue = 50
		} else if base == "100%" {
			baseValue = 100
		}
		if end {
			return formatCSSNumber(baseValue-value) + "%"
		}
		return formatCSSNumber(baseValue+value) + "%"
	case css.ValueFunc:
		value, ok := css.EvalFuncWithRem(parsed.Func, parsed.Str, fontSize, 16, 1440, 900)
		if !ok {
			return base
		}
		if end {
			if value < 0 {
				return "calc(100% + " + formatCSSNumber(float64(-value)) + "px)"
			}
			return "calc(100% - " + formatCSSNumber(float64(value)) + "px)"
		}
		return formatCSSNumber(float64(value)) + "px"
	}
	length := canonicalPositionLength(offset, fontSize)
	if end {
		if strings.HasPrefix(length, "-") {
			return "calc(100% + " + strings.TrimPrefix(length, "-") + ")"
		}
		return "calc(100% - " + length + ")"
	}
	if base == "0%" {
		return length
	}
	return "calc(" + base + " + " + length + ")"
}

func splitTopLevelSpaceTokens(value string) []string {
	var out []string
	depth, start := 0, -1
	for i := 0; i < len(value); i++ {
		switch value[i] {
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
					out = append(out, value[start:i])
					start = -1
				}
			}
		default:
			if start < 0 {
				start = i
			}
		}
	}
	if start >= 0 {
		out = append(out, value[start:])
	}
	return out
}

func splitTopLevelComma(value string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(value[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(value[start:]))
	return out
}

func isWideKeywordValue(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "inherit", "initial", "unset", "revert", "revert-layer":
		return true
	}
	return false
}

func canonicalBackgroundRepeat(value string) string {
	if isWideKeywordValue(value) {
		return value
	}
	layers := splitTopLevelComma(value)
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		fields := splitTopLevelSpaceTokens(layer)
		if len(fields) == 2 && fields[0] == fields[1] {
			fields = fields[:1]
		}
		out = append(out, strings.Join(fields, " "))
	}
	return strings.Join(out, ", ")
}
