package engine

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/style"
)

func computedFlexBasis(cs *style.ComputedStyle) string {
	raw := strings.TrimSpace(cs.FlexBasisRaw)
	if raw == "0" {
		return "0px"
	}
	lower := strings.ToLower(raw)
	if !strings.HasPrefix(lower, "calc(") || !strings.HasSuffix(raw, ")") {
		return raw
	}
	inner := strings.TrimSpace(raw[len("calc(") : len(raw)-1])
	hasPct := strings.Contains(inner, "%")
	hasUnit := false
	for _, unit := range []string{"px", "em", "rem", "vw", "vh", "vmin", "vmax", "cm", "mm", "in", "pt", "pc", "ch", "ex", "lh", "rlh", "cqw", "cqh", "cqi", "cqb"} {
		if strings.Contains(lower, unit) {
			hasUnit = true
			break
		}
	}
	if hasPct && hasUnit {
		if len, ok := css.EvalFuncWithBaseAndRem("calc", inner, cs.FontSize, 16, 0, 0, 0); !ok || len != 0 {
			return raw
		}
	}
	em := cs.FontSize
	if em <= 0 {
		em = 16
	}
	if hasPct {
		if v, ok := css.EvalFuncWithBaseAndRem("calc", inner, em, 16, 0, 0, 100); ok {
			if v < 0 {
				v = 0
			}
			return trimFixedNumber(strconv.FormatFloat(float64(v), 'f', 4, 64)) + "%"
		}
		return raw
	}
	if v, ok := css.EvalFuncWithRem("calc", inner, em, 16, 0, 0); ok {
		if v < 0 {
			v = 0
		}
		return trimFixedNumber(strconv.FormatFloat(float64(v), 'f', 4, 64)) + "px"
	}
	return raw
}

func canonicalFlexCalc(value string, evaluate bool) string {
	raw := strings.TrimSpace(value)
	lower := strings.ToLower(raw)
	if !strings.HasPrefix(lower, "calc(") || !strings.HasSuffix(raw, ")") {
		return value
	}
	inner := strings.TrimSpace(raw[len("calc(") : len(raw)-1])
	if strings.Contains(inner, "sign(") {
		return "calc(" + swapSignMultiplication(inner) + ")"
	}
	if evaluate {
		if v, ok := css.EvalCalc(inner, 16, 1440, 900); ok {
			return "calc(" + trimFixedNumber(strconv.FormatFloat(float64(v), 'f', 4, 64)) + ")"
		}
	}
	return value
}

func validFlexShorthand(value string) bool {
	fields := splitTopLevelSpaceTokens(strings.ToLower(value))
	if len(fields) == 0 || len(fields) > 3 {
		return false
	}
	numbers := 0
	basisTokens := 0
	for _, field := range fields {
		switch field {
		case "none", "auto":
			if len(fields) != 1 {
				return false
			}
			return true
		case "content", "max-content", "min-content", "fit-content":
			basisTokens++
			continue
		}
		parsed := css.ParseValue(field)
		if parsed.Type == css.ValueFunc {
			if calcExpressionHasUnit(field) {
				basisTokens++
			} else {
				numbers++
			}
			continue
		}
		switch parsed.Type {
		case css.ValueNumber:
			if parsed.Num < 0 {
				return false
			}
			if basisTokens > 0 && parsed.Num != 0 {
				return false
			}
			if numbers >= 2 {
				if parsed.Num != 0 {
					return false
				}
				basisTokens++
				continue
			}
			numbers++
		case css.ValueLength, css.ValuePercentage:
			if parsed.Num < 0 {
				return false
			}
			basisTokens++
		default:
			return false
		}
	}
	if numbers > 2 || basisTokens > 1 {
		return false
	}
	if basisTokens > 0 && numbers == 0 && len(fields) > 1 {
		return false
	}
	return true
}

func isBorderCornerRadius(prop string) bool {
	switch prop {
	case "border-top-left-radius", "border-top-right-radius", "border-bottom-right-radius", "border-bottom-left-radius",
		"border-start-start-radius", "border-start-end-radius", "border-end-start-radius", "border-end-end-radius":
		return true
	}
	return false
}

func validRadiusGroup(value string) bool {
	fields := splitTopLevelSpaceTokens(value)
	if len(fields) == 0 || len(fields) > 4 {
		return false
	}
	for _, field := range fields {
		parsed := css.ParseValue(field)
		switch parsed.Type {
		case css.ValueLength, css.ValuePercentage:
			if parsed.Num < 0 {
				return false
			}
		case css.ValueNumber:
			if parsed.Num != 0 {
				return false
			}
		case css.ValueFunc:
		default:
			return false
		}
	}
	return true
}

func validBorderRadius(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "inherit", "initial", "unset", "revert", "revert-layer":
		return true
	}
	parts := splitTopLevelSlash(value)
	if len(parts) > 2 {
		return false
	}
	for _, part := range parts {
		if strings.TrimSpace(part) == "" {
			return false
		}
		if !validRadiusGroup(part) {
			return false
		}
	}
	return true
}

func validCornerRadius(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "inherit", "initial", "unset", "revert", "revert-layer":
		return true
	}
	fields := splitTopLevelSpaceTokens(value)
	return len(fields) >= 1 && len(fields) <= 2 && validRadiusGroup(value)
}

func canonicalFlexFlow(value string) (string, bool) {
	fields := splitTopLevelSpaceTokens(strings.ToLower(value))
	if len(fields) == 0 || len(fields) > 2 {
		return "", false
	}
	direction := "row"
	wrap := "nowrap"
	directionSeen, wrapSeen := false, false
	for _, field := range fields {
		switch field {
		case "row", "row-reverse", "column", "column-reverse":
			if directionSeen {
				return "", false
			}
			direction = field
			directionSeen = true
		case "nowrap", "wrap", "wrap-reverse":
			if wrapSeen {
				return "", false
			}
			wrap = field
			wrapSeen = true
		default:
			return "", false
		}
	}
	if direction != "row" && wrap != "nowrap" {
		return direction + " " + wrap, true
	}
	if direction != "row" {
		return direction, true
	}
	if wrap != "nowrap" {
		return wrap, true
	}
	return "row", true
}

func canonicalBoxShadow(value string) (string, bool) {
	lower := strings.ToLower(strings.TrimSpace(value))
	if lower == "none" {
		return "none", true
	}
	layers := splitTopLevelComma(value)
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		fields := splitTopLevelSpaceTokens(strings.TrimSpace(layer))
		if len(fields) == 0 {
			return "", false
		}
		var lengths []string
		color := ""
		inset := false
		colorAfterLength := false
		insetAfterLength := false
		for _, field := range fields {
			lowerField := strings.ToLower(field)
			if lowerField == "inset" {
				if inset {
					return "", false
				}
				inset = true
				insetAfterLength = len(lengths) > 0
				continue
			}
			if lowerField == "auto" {
				return "", false
			}
			if lowerField == "currentcolor" {
				if color != "" {
					return "", false
				}
				colorAfterLength = len(lengths) > 0
				color = "currentcolor"
				continue
			}
			parsed := css.ParseValue(field)
			if parsed.Type == css.ValueColor {
				if color != "" {
					return "", false
				}
				colorAfterLength = len(lengths) > 0
				if strings.HasPrefix(field, "#") {
					color = cssColor(parsed.Color)
				} else {
					color = lowerField
				}
				continue
			}
			if colorAfterLength || insetAfterLength {
				return "", false
			}
			switch parsed.Type {
			case css.ValueLength, css.ValueFunc:
				if parsed.Type == css.ValueFunc && strings.Contains(field, "%") {
					return "", false
				}
				lengths = append(lengths, field)
			case css.ValueNumber:
				if parsed.Num != 0 {
					return "", false
				}
				lengths = append(lengths, "0px")
			default:
				return "", false
			}
		}
		if len(lengths) < 2 || len(lengths) > 4 {
			return "", false
		}
		if len(lengths) >= 3 {
			if blur := css.ParseValue(lengths[2]); blur.Type == css.ValueLength && blur.Num < 0 {
				return "", false
			}
		}
		parts := make([]string, 0, len(lengths)+2)
		if color != "" {
			parts = append(parts, color)
		}
		parts = append(parts, lengths...)
		if inset {
			parts = append(parts, "inset")
		}
		out = append(out, strings.Join(parts, " "))
	}
	return strings.Join(out, ", "), true
}

func validBorderShorthandValue(value string) bool {
	widths, styles := 0, 0
	colorSeen := false
	for _, token := range splitTopLevelSpaceTokens(value) {
		lower := strings.ToLower(token)
		switch lower {
		case "thin", "medium", "thick":
			widths++
			continue
		case "none", "hidden", "dotted", "dashed", "solid", "double", "groove", "ridge", "inset", "outset":
			styles++
			continue
		case "auto":
			return false
		}
		parsed := css.ParseValue(token)
		switch parsed.Type {
		case css.ValueColor:
			colorSeen = true
		case css.ValueLength, css.ValueFunc:
			if parsed.Type == css.ValueLength && parsed.Num < 0 {
				return false
			}
			widths++
		case css.ValueNumber:
			if parsed.Num != 0 {
				return false
			}
			widths++
		default:
			lower2 := strings.ToLower(token)
			for _, fn := range []string{"rgb(", "rgba(", "hsl(", "hsla(", "color(", "color-mix(", "light-dark(", "currentcolor"} {
				if strings.HasPrefix(lower2, fn) || lower2 == "currentcolor" {
					colorSeen = true
					parsed = css.Value{Type: css.ValueColor}
					break
				}
			}
			if parsed.Type != css.ValueColor {
				return false
			}
		}
	}
	if widths > 1 || styles > 1 {
		return false
	}
	_ = colorSeen
	return true
}
