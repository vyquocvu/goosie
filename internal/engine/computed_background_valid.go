package engine

import (
	"sort"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func validBorderImageSlice(value string) bool {
	_, _, ok := splitBorderImageSlice(value)
	return ok
}

func validBorderImageShorthand(value string) bool {
	if len(splitTopLevelComma(value)) != 1 {
		return false
	}
	parts := splitTopLevelSlash(value)
	if len(parts) > 3 {
		return false
	}
	var slices []string
	sourceSeen := false
	fillSeen := false
	slicesBeforeFill := false
	repeats := 0
	for _, token := range splitTopLevelSpaceTokens(strings.TrimSpace(parts[0])) {
		lower := strings.ToLower(token)
		switch lower {
		case "none":
			sourceSeen = true
			continue
		case "stretch", "repeat", "round", "space":
			repeats++
			if repeats > 2 || fillSeen || len(slices) > 0 {
				return false
			}
			continue
		case "fill":
			if fillSeen {
				return false
			}
			fillSeen = true
			slicesBeforeFill = len(slices) > 0
			continue
		}
		if strings.HasPrefix(lower, "url(") || strings.HasPrefix(lower, "image(") || strings.Contains(lower, "gradient(") {
			sourceSeen = true
			continue
		}
		if fillSeen && slicesBeforeFill {
			return false
		}
		parsed := css.ParseValue(token)
		switch parsed.Type {
		case css.ValueNumber, css.ValuePercentage:
			if parsed.Num < 0 {
				return false
			}
			slices = append(slices, token)
		default:
			return false
		}
	}
	if len(slices) > 4 {
		return false
	}
	if fillSeen && len(slices) == 0 {
		return false
	}
	if !sourceSeen && len(slices) == 0 && repeats == 0 {
		return false
	}
	if len(parts) > 1 && strings.TrimSpace(parts[1]) != "" {
		widths := splitTopLevelSpaceTokens(strings.TrimSpace(parts[1]))
		if len(widths) == 0 || len(widths) > 4 {
			return false
		}
		for _, token := range widths {
			if strings.EqualFold(token, "auto") {
				continue
			}
			parsed := css.ParseValue(token)
			switch parsed.Type {
			case css.ValueNumber, css.ValuePercentage:
			case css.ValueLength, css.ValueFunc:
				if parsed.Type == css.ValueLength && parsed.Num < 0 {
					return false
				}
			default:
				return false
			}
		}
	}
	if len(parts) > 2 && strings.TrimSpace(parts[2]) != "" {
		outset := splitTopLevelSpaceTokens(strings.TrimSpace(parts[2]))
		if len(outset) == 0 || len(outset) > 4 {
			return false
		}
		for _, token := range outset {
			switch strings.ToLower(token) {
			case "stretch", "repeat", "round", "space":
				continue
			}
			parsed := css.ParseValue(token)
			switch parsed.Type {
			case css.ValueNumber, css.ValueLength, css.ValueFunc:
				if parsed.Type == css.ValueLength && parsed.Num < 0 {
					return false
				}
			default:
				return false
			}
		}
	}
	return true
}

func validBackgroundShorthand(value string) bool {
	layers := splitTopLevelComma(value)
	if len(layers) == 0 {
		return false
	}
	for layerIndex, layer := range layers {
		tokens := splitTopLevelSpaceTokens(strings.TrimSpace(layer))
		if len(tokens) == 0 {
			return false
		}
		colorSeen := false
		slash := -1
		for i, token := range tokens {
			lower := strings.ToLower(token)
			if lower == "/" {
				if slash >= 0 {
					return false
				}
				slash = i
				continue
			}
			if lower == "currentcolor" || isSystemColor(lower) {
				colorSeen = true
				continue
			}
			if _, ok := css.ParseColor(token); ok {
				colorSeen = true
			}
		}
		if colorSeen && layerIndex != len(layers)-1 {
			return false
		}
		if slash >= 0 {
			if slash == 0 || slash == len(tokens)-1 {
				return false
			}
			if !isBackgroundPositionToken(tokens[slash-1]) {
				return false
			}
			sizeTokens := tokens[slash+1:]
			if len(sizeTokens) > 2 {
				return false
			}
			for _, size := range sizeTokens {
				if !isBackgroundSizeToken(size) {
					return false
				}
			}
		}
	}
	return true
}

func isBackgroundPositionToken(token string) bool {
	switch strings.ToLower(token) {
	case "left", "right", "top", "bottom", "center", "x-start", "x-end", "y-start", "y-end":
		return true
	}
	parsed := css.ParseValue(token)
	switch parsed.Type {
	case css.ValueLength, css.ValuePercentage:
		return parsed.Num >= 0
	case css.ValueNumber:
		return parsed.Num == 0
	case css.ValueFunc:
		return true
	}
	return false
}

func isBackgroundSizeToken(token string) bool {
	lower := strings.ToLower(token)
	if lower == "auto" || lower == "contain" || lower == "cover" {
		return true
	}
	parsed := css.ParseValue(token)
	switch parsed.Type {
	case css.ValueLength, css.ValuePercentage:
		return parsed.Num >= 0
	case css.ValueFunc:
		return true
	}
	return false
}

func validBackgroundImageList(value string) bool {
	lowerAll := strings.ToLower(value)
	if strings.Contains(lowerAll, "cross-fade(") {
		for _, bad := range []string{"auto ", "1px ", "calc(", "-1%", "101%"} {
			if strings.Contains(lowerAll, bad) {
				return false
			}
		}
	}
	for _, layer := range splitTopLevelComma(lowerAll) {
		layer = strings.TrimSpace(layer)
		if !strings.HasPrefix(layer, "radial-gradient(") && !strings.HasPrefix(layer, "repeating-radial-gradient(") {
			continue
		}
		open := strings.IndexByte(layer, '(')
		if open < 0 {
			continue
		}
		header := layer[open+1:]
		if comma := strings.IndexByte(header, ','); comma >= 0 {
			header = header[:comma]
		}
		if at := strings.Index(header, " at "); at >= 0 {
			header = header[:at]
		}
		for _, token := range splitTopLevelSpaceTokens(header) {
			if strings.HasPrefix(token, "calc(") || strings.HasPrefix(token, "min(") || strings.HasPrefix(token, "max(") || strings.HasPrefix(token, "clamp(") {
				continue
			}
			parsed := css.ParseValue(token)
			if (parsed.Type == css.ValueLength || parsed.Type == css.ValuePercentage) && parsed.Num < 0 {
				return false
			}
		}
	}
	for _, layer := range splitTopLevelComma(lowerAll) {
		layer = strings.TrimSpace(layer)
		if layer == "none" {
			continue
		}
		if strings.HasPrefix(layer, "light-dark(") {
			if validLightDarkImage(layer) {
				continue
			}
			return false
		}
		switch {
		case strings.HasPrefix(layer, "url("), strings.HasPrefix(layer, "image("),
			strings.HasPrefix(layer, "image-set("), strings.HasPrefix(layer, "cross-fade("),
			strings.HasPrefix(layer, "linear-gradient("), strings.HasPrefix(layer, "radial-gradient("),
			strings.HasPrefix(layer, "repeating-linear-gradient("), strings.HasPrefix(layer, "repeating-radial-gradient("),
			strings.HasPrefix(layer, "conic-gradient("), strings.HasPrefix(layer, "repeating-conic-gradient("):
			continue
		}
		return false
	}
	return true
}

func validLightDarkImage(value string) bool {
	trimmed := strings.TrimSpace(value)
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "light-dark(") || !strings.HasSuffix(trimmed, ")") {
		return false
	}
	open := len("light-dark")
	if matchingCloseParen(trimmed, open) != len(trimmed)-1 {
		return false
	}
	parts := splitTopLevelComma(trimmed[open+1 : len(trimmed)-1])
	if len(parts) != 2 {
		return false
	}
	for _, part := range parts {
		if !validImageToken(strings.TrimSpace(part)) {
			return false
		}
	}
	return true
}

func validImageToken(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	if lower == "none" {
		return true
	}
	if strings.HasPrefix(lower, "light-dark(") {
		return validLightDarkImage(value)
	}
	open := strings.IndexByte(lower, '(')
	if open < 0 || !strings.HasSuffix(lower, ")") {
		return false
	}
	if matchingCloseParen(value, open) != len(strings.TrimSpace(value))-1 {
		return false
	}
	name := lower[:open]
	switch name {
	case "url", "image", "image-set", "cross-fade",
		"linear-gradient", "radial-gradient", "repeating-linear-gradient",
		"repeating-radial-gradient", "conic-gradient", "repeating-conic-gradient":
		return true
	}
	return false
}

func validBackgroundSizeList(value string) bool {
	for _, layer := range splitTopLevelComma(strings.ToLower(value)) {
		fields := splitTopLevelSpaceTokens(layer)
		switch len(fields) {
		case 0:
			return false
		case 1:
			if fields[0] == "contain" || fields[0] == "cover" {
				continue
			}
		case 2:
			if fields[0] == "contain" || fields[0] == "cover" || fields[1] == "contain" || fields[1] == "cover" {
				return false
			}
		default:
			return false
		}
		for _, field := range fields {
			if strings.HasPrefix(field, "calc(") || strings.HasPrefix(field, "min(") || strings.HasPrefix(field, "max(") || strings.HasPrefix(field, "clamp(") {
				continue
			}
			if field == "auto" {
				continue
			}
			if strings.HasPrefix(field, "-") {
				return false
			}
			parsed := css.ParseValue(field)
			switch parsed.Type {
			case css.ValueNumber, css.ValuePercentage, css.ValueLength:
			default:
				return false
			}
		}
	}
	return true
}

func validBackgroundPositionList(value string) bool {
	for _, layer := range splitTopLevelComma(strings.ToLower(value)) {
		fields := splitTopLevelSpaceTokens(layer)
		if len(fields) == 0 || len(fields) > 4 {
			return false
		}
		axes := map[int]bool{}
		bareOffsets := 0
		for i := 0; i < len(fields); i++ {
			field := fields[i]
			if field == "center" {
				continue
			}
			if axis, ok := isPositionAxisKeyword(field); ok {
				if axes[axis] {
					return false
				}
				axes[axis] = true
				if i+1 < len(fields) && isPositionOffsetToken(fields[i+1]) {
					i++
				}
				continue
			}
			if isPositionOffsetToken(field) {
				bareOffsets++
				continue
			}
			return false
		}
		if bareOffsets > 0 && (len(fields) > 2 || len(axes) > 1) {
			return false
		}
	}
	return true
}

func validBackgroundPositionAxis(value string, axis int) bool {
	for _, layer := range splitTopLevelComma(strings.ToLower(value)) {
		fields := splitTopLevelSpaceTokens(layer)
		switch len(fields) {
		case 0:
			return false
		case 1:
			field := fields[0]
			if field == "center" {
				continue
			}
			if keywordAxis, ok := isPositionAxisKeyword(field); ok {
				if keywordAxis != axis {
					return false
				}
				continue
			}
			if !isPositionOffsetToken(field) {
				return false
			}
		case 2:
			keywordAxis, ok := isPositionAxisKeyword(fields[0])
			if !ok || keywordAxis != axis {
				return false
			}
			if !isPositionOffsetToken(fields[1]) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func validBackgroundRepeatList(value string) bool {
	for _, layer := range splitTopLevelComma(strings.ToLower(value)) {
		fields := splitTopLevelSpaceTokens(layer)
		if len(fields) == 0 || len(fields) > 2 {
			return false
		}
		for _, field := range fields {
			switch field {
			case "repeat", "repeat-x", "repeat-y", "no-repeat", "space", "round":
			default:
				return false
			}
		}
		if len(fields) == 2 && (fields[0] == "repeat-x" || fields[0] == "repeat-y" || fields[1] == "repeat-x" || fields[1] == "repeat-y") {
			return false
		}
	}
	return true
}

func canonicalBackgroundBoxList(value string, allowClip bool) string {
	if isWideKeywordValue(value) {
		return value
	}
	layers := splitTopLevelComma(strings.ToLower(value))
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		fields := splitTopLevelSpaceTokens(layer)
		if allowClip && len(fields) > 1 {
			sort.Strings(fields)
		}
		out = append(out, strings.Join(fields, " "))
	}
	return strings.Join(out, ", ")
}

func validBackgroundBoxList(value string, allowClip bool) bool {
	for _, layer := range splitTopLevelComma(strings.ToLower(value)) {
		fields := splitTopLevelSpaceTokens(layer)
		if len(fields) == 0 {
			return false
		}
		for _, field := range fields {
			switch field {
			case "border-box", "padding-box", "content-box":
			case "text", "border-area":
				if !allowClip {
					return false
				}
			default:
				return false
			}
		}
	}
	return true
}

func backgroundBoxList(raw, fallback string, allowClipExtras bool) string {
	if strings.TrimSpace(raw) == "" {
		return fallback
	}
	layers := splitTopLevelComma(raw)
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		fields := strings.Fields(layer)
		if len(fields) == 0 {
			continue
		}
		if allowClipExtras && len(fields) > 1 {
			sorted := append([]string(nil), fields...)
			sort.Strings(sorted)
			fields = sorted
		}
		out = append(out, strings.Join(fields, " "))
	}
	if len(out) == 0 {
		return fallback
	}
	return strings.Join(out, ", ")
}
