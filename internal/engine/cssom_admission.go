package engine

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/style"
)

func validFontDeclaration(prop, value string) (bool, bool) {
	prop = strings.ToLower(strings.TrimSpace(prop))
	value = strings.TrimSpace(value)
	normalized := strings.ToLower(strings.Join(strings.Fields(value), " "))
	switch prop {
	case "font":
		_, ok := css.FontShorthandValue(value)
		return true, ok
	case "font-family":
		return true, validFontFamilyList(value)
	case "font-feature-settings":
		return true, validFontSettingList(value, false)
	case "font-variation-settings":
		return true, validFontSettingList(value, true)
	case "font-language-override":
		return true, validFontLanguageOverride(value)
	case "font-kerning":
		switch normalized {
		case "auto", "normal", "none":
			return true, true
		}
		return true, false
	case "font-optical-sizing":
		switch normalized {
		case "auto", "none":
			return true, true
		}
		return true, false
	case "font-size-adjust":
		return true, validFontSizeAdjust(value)
	case "font-synthesis":
		return true, validFontSynthesis(normalized)
	case "font-synthesis-weight", "font-synthesis-small-caps", "font-synthesis-position":
		switch normalized {
		case "auto", "none":
			return true, true
		}
		return true, false
	case "font-synthesis-style":
		switch normalized {
		case "auto", "none", "oblique-only":
			return true, true
		}
		return true, false
	case "font-size":
		if strings.HasPrefix(normalized, "calc(") || strings.HasPrefix(normalized, "min(") || strings.HasPrefix(normalized, "max(") || strings.HasPrefix(normalized, "clamp(") {
			return true, true
		}
		switch normalized {
		case "xx-small", "x-small", "small", "medium", "large", "x-large", "xx-large", "xxx-large", "-webkit-xxx-large", "smaller", "larger", "math":
			return true, true
		}
		if strings.HasSuffix(normalized, "%") || strings.HasPrefix(normalized, "-") {
			if strings.HasPrefix(normalized, "-") {
				return true, false
			}
			if _, err := strconv.ParseFloat(strings.TrimSuffix(normalized, "%"), 64); err == nil {
				return true, true
			}
		}
		parsed := css.ParseValue(normalized)
		return true, parsed.Type == css.ValueLength && parsed.Num >= 0
	case "font-style":
		if normalized == "normal" || normalized == "italic" {
			return true, true
		}
		return true, strings.HasPrefix(normalized, "oblique")
	case "font-weight":
		switch normalized {
		case "normal", "bold", "bolder", "lighter":
			return true, true
		}
		if strings.HasPrefix(normalized, "calc(") || strings.HasPrefix(normalized, "min(") || strings.HasPrefix(normalized, "max(") || strings.HasPrefix(normalized, "clamp(") {
			return true, true
		}
		if n, err := strconv.ParseFloat(normalized, 64); err == nil && n >= 1 && n <= 1000 {
			return true, true
		}
		return true, false
	case "font-stretch", "font-width":
		if strings.HasPrefix(normalized, "calc(") || strings.HasPrefix(normalized, "min(") || strings.HasPrefix(normalized, "max(") || strings.HasPrefix(normalized, "clamp(") {
			return true, true
		}
		switch normalized {
		case "normal", "ultra-condensed", "extra-condensed", "condensed", "semi-condensed",
			"semi-expanded", "expanded", "extra-expanded", "ultra-expanded":
			return true, true
		}
		if strings.HasSuffix(normalized, "%") {
			if n, err := strconv.ParseFloat(strings.TrimSuffix(normalized, "%"), 64); err == nil && n >= 0 {
				return true, true
			}
		}
		return true, false
	case "font-variant-caps":
		return true, matchKeywords(normalized, "normal", "small-caps", "all-small-caps", "petite-caps", "all-petite-caps", "unicase", "titling-caps")
	case "font-variant-ligatures":
		return true, matchKeywords(normalized, "normal", "none", "common-ligatures", "no-common-ligatures", "discretionary-ligatures", "no-discretionary-ligatures", "historical-ligatures", "no-historical-ligatures", "contextual", "no-contextual")
	case "font-variant-position":
		return true, matchKeywords(normalized, "normal", "sub", "super")
	case "font-variant-emoji":
		return true, matchKeywords(normalized, "normal", "text", "emoji", "unicode")
	case "font-palette":
		_, ok := css.FontPaletteValue(value, false)
		return true, ok
	}
	return false, false
}

func matchKeywords(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

func validFontFamilyList(value string) bool {
	_, ok := css.FontFamilyList(value)
	return ok
}

func validFontSettingList(value string, requireValue bool) bool {
	normalized := strings.ToLower(strings.Join(strings.Fields(value), " "))
	if normalized == "normal" {
		return true
	}
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return false
		}
		var rest string
		if len(part) >= 2 && (part[0] == '"' || part[0] == '\'') {
			quote := part[0]
			end := strings.IndexByte(part[1:], quote)
			if end < 0 {
				return false
			}
			if len(css.DecodeEscapes(part[1:1+end])) != 4 {
				return false
			}
			rest = strings.TrimSpace(part[end+2:])
		} else {
			return false
		}
		if rest == "" {
			if requireValue {
				return false
			}
		} else if rest != "on" && rest != "off" {
			if isMathFunctionValue(rest) {
				continue
			}
			if strings.HasPrefix(rest, "calc(") || strings.HasPrefix(rest, "min(") || strings.HasPrefix(rest, "max(") || strings.HasPrefix(rest, "clamp(") {
				if requireValue {
					lowerRest := strings.ToLower(rest)
					for _, unit := range []string{"px", "%", "em", "rem", "vw", "vh", "cqw", "cqh", "cqi", "cqb"} {
						if strings.Contains(lowerRest, unit) {
							return false
						}
					}
				}
				continue
			}
			if _, err := strconv.ParseFloat(rest, 64); err != nil {
				return false
			}
		}
	}
	return true
}

var initialComputedStyleValues = func() map[string]string {
	cs := style.DefaultStyle()
	return styleValuesFrom(&cs, 0, 0, false)
}()

func (s *Session) cssomDeclarationValue(prop, value string) (string, bool) {
	if !s.acceptsCSSOMDeclaration(prop, value) {
		return "", false
	}
	if isWideKeywordValue(value) {
		return strings.TrimSpace(value), true
	}
	if lowerValue := strings.ToLower(value); strings.Contains(lowerValue, "var(") || strings.Contains(lowerValue, "env(") {
		return strings.TrimSpace(value), true
	}
	if canonical, handled, ok := css.ValidateDeclaration(prop, value); handled {
		return canonical, ok
	}
	counterProp := strings.ToLower(strings.TrimSpace(prop))
	if counterProp == "counter-increment" || counterProp == "counter-reset" || counterProp == "counter-set" {
		defaultValue := "1"
		if counterProp != "counter-increment" {
			defaultValue = "0"
		}
		canonical, ok := canonicalCounterList(value, defaultValue, counterProp == "counter-reset")
		if ok {
			return canonical, true
		}
		return "", false
	}
	switch strings.ToLower(strings.TrimSpace(prop)) {
	case "list-style-type":
		if style.ValidListStyleType(value) {
			return style.CanonicalListStyleType(value), true
		}
	case "list-style-image":
		return canonicalListStyleImageSpecified(value), true
	case "flex-grow", "flex-shrink":
		if strings.Contains(strings.ToLower(value), "calc(") {
			return canonicalFlexCalc(value, true), true
		}
		if parsed := css.ParseValue(value); parsed.Type == css.ValueFunc {
			return strings.TrimSpace(value), true
		}
	case "flex-basis":
		if strings.TrimSpace(value) == "0" {
			return "0px", true
		}
		if strings.Contains(strings.ToLower(value), "calc(") {
			return canonicalFlexCalc(value, false), true
		}
	case "perspective":
		if strings.TrimSpace(value) == "0" {
			return "0px", true
		}
		return strings.TrimSpace(value), true
	case "scale":
		canonical, ok := css.ParseScaleProperty(value)
		return canonical, ok
	case "rotate":
		spec, _, ok := css.ParseRotateProperty(value)
		return spec, ok
	case "translate":
		spec, _, ok := css.ParseTranslateProperty(value)
		return spec, ok
	case "perspective-origin":
		spec, _, ok := css.ParsePerspectiveOriginProperty(value)
		return spec, ok
	case "transform-origin":
		spec, _, ok := css.ParseTransformOriginProperty(value)
		return spec, ok
	case "flex-wrap":
		if canonical, ok := canonicalFlexWrap(value); ok {
			return canonical, true
		}
		return "", false
	case "flex-line-count":
		if n, ok := style.ParseFlexLineCount(value); ok {
			return strconv.Itoa(n), true
		}
		return "", false
	}
	if strings.EqualFold(strings.TrimSpace(prop), "font") {
		if canonical, ok := css.FontShorthandValue(value); ok {
			return canonical, true
		}
		return "", false
	}
	if strings.EqualFold(strings.TrimSpace(prop), "font-palette") {
		if canonical, ok := css.FontPaletteValue(value, false); ok {
			return canonical, true
		}
		return "", false
	}
	if strings.EqualFold(strings.TrimSpace(prop), "font-width") || strings.EqualFold(strings.TrimSpace(prop), "font-stretch") {
		return canonicalFontWidthSpecified(strings.TrimSpace(value)), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "font-family") {
		return canonicalFontFamily(value), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "font-style") {
		return canonicalSpecifiedFontStyle(value), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "font-weight") {
		return canonicalFontWeight(value), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "font-size-adjust") {
		return canonicalFontSizeAdjust(value), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "font-language-override") {
		return canonicalLanguageOverride(value), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "font-feature-settings") {
		return canonicalFontSettingsSpecified(value, false), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "font-variation-settings") {
		return canonicalFontSettingsSpecified(value, true), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "font-synthesis") {
		return canonicalFontSynthesis(value), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "border-color") {
		if canonical, ok := style.CanonicalBorderColorList(value); ok {
			fields := strings.Fields(canonical)
			for i, field := range fields {
				fields[i] = canonicalOpaqueColor(field)
			}
			return strings.Join(fields, " "), true
		}
	}
	if strings.HasSuffix(strings.ToLower(strings.TrimSpace(prop)), "-color") || strings.EqualFold(strings.TrimSpace(prop), "color") {
		if strings.EqualFold(strings.TrimSpace(value), "transparent") {
			return "transparent", true
		}
		if converted := canonicalOpaqueColor(value); converted != value {
			return converted, true
		}
	}
	if strings.EqualFold(strings.TrimSpace(value), "currentcolor") {
		return "currentcolor", true
	}
	if isSystemColor(strings.ToLower(strings.TrimSpace(value))) {
		return strings.ToLower(strings.TrimSpace(value)), true
	}
	if lowerColor := strings.ToLower(strings.TrimSpace(value)); strings.HasPrefix(lowerColor, "color-layers(") {
		return strings.ReplaceAll(lowerColor, "color-layers(normal, ", "color-layers("), true
	}
	if lowerColor := strings.ToLower(strings.TrimSpace(value)); strings.Contains(lowerColor, "contrast-color(") {
		return canonicalContrastColor(lowerColor), true
	}
	if lowerColor := strings.ToLower(strings.TrimSpace(value)); validAlphaColor(lowerColor) || isRelativeOpaqueAlpha(lowerColor) {
		return canonicalAlphaColor(lowerColor), true
	}
	if lowerColor := strings.ToLower(strings.TrimSpace(value)); isRelativeCurrentColor(lowerColor) || (strings.HasPrefix(lowerColor, "color-mix(") && strings.Contains(lowerColor, "currentcolor")) {
		return lowerColor, true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "opacity") {
		return css.CanonicalOpacity(value)
	}
	if strings.EqualFold(strings.TrimSpace(prop), "border-spacing") || strings.EqualFold(strings.TrimSpace(prop), "borderspacing") {
		return canonicalBorderSpacingSpecified(value), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "background-position-x") || strings.EqualFold(strings.TrimSpace(prop), "background-position-y") {
		return canonicalPositionSpecified(value), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "background-image") {
		return canonicalBackgroundImageSpecified(value), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "background-size") {
		return canonicalBackgroundSizeSpecified(value), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "border-radius") {
		if !validBorderRadius(value) {
			return "", false
		}
		return canonicalBorderRadius(value), true
	}
	if isBorderCornerRadius(strings.ToLower(strings.TrimSpace(prop))) {
		if !validCornerRadius(value) {
			return "", false
		}
		return value, true
	}
	if isInsetProperty(strings.ToLower(strings.TrimSpace(prop))) {
		return canonicalInsetValue(value), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "flex-flow") {
		canonical, ok := canonicalFlexFlow(value)
		if !ok {
			return "", false
		}
		return canonical, true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "font-variant") {
		return canonicalFontVariantSpecified(value), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "font-variant-east-asian") {
		return canonicalFontVariantEastAsian(value), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "box-shadow") {
		canonical, ok := canonicalBoxShadow(value)
		if !ok {
			return "", false
		}
		return canonical, true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "flex-grow") || strings.EqualFold(strings.TrimSpace(prop), "flex-shrink") {
		if n, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
			return strconv.FormatFloat(n, 'f', -1, 64), true
		}
	}
	if strings.EqualFold(strings.TrimSpace(prop), "border-image") {
		return canonicalBorderImageShorthand(value), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "border-image-slice") {
		return canonicalBorderImageSlice(value), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "border-image-repeat") {
		return canonicalBackgroundRepeat(value), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "border") || strings.EqualFold(strings.TrimSpace(prop), "border-top") ||
		strings.EqualFold(strings.TrimSpace(prop), "border-right") || strings.EqualFold(strings.TrimSpace(prop), "border-bottom") ||
		strings.EqualFold(strings.TrimSpace(prop), "border-left") {
		if !validBorderShorthandValue(value) {
			return "", false
		}
	}
	if borderShorthandProperty(strings.ToLower(strings.TrimSpace(prop))) {
		lowerValue := strings.ToLower(value)
		if strings.Contains(lowerValue, "color-contrast(") {
			return "", false
		}
		if idx := strings.Index(lowerValue, "color-mix("); idx >= 0 && !strings.Contains(lowerValue[idx:], " in ") {
			return "", false
		}
		return canonicalBorderShorthand(value), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "background-repeat") {
		return canonicalBackgroundRepeat(value), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "background-clip") || strings.EqualFold(strings.TrimSpace(prop), "-webkit-background-clip") {
		return canonicalBackgroundBoxList(value, true), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "background-origin") {
		return canonicalBackgroundBoxList(value, false), true
	}
	if strings.EqualFold(strings.TrimSpace(prop), "background-position") {
		return canonicalBackgroundPositionSpecified(value), true
	}
	return value, true
}

func serializableFontFamilyName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	generic := map[string]bool{"serif": true, "sans-serif": true, "monospace": true, "cursive": true, "fantasy": true, "system-ui": true, "math": true, "emoji": true}
	for _, field := range strings.Fields(name) {
		lower := strings.ToLower(field)
		if generic[lower] || lower == "inherit" || lower == "initial" || lower == "unset" ||
			lower == "revert" || lower == "revert-layer" || lower == "revert-rule" || lower == "default" {
			return false
		}
		if field[0] >= '0' && field[0] <= '9' {
			return false
		}
		for i := 0; i < len(field); i++ {
			c := field[i]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c >= 0x80) {
				return false
			}
		}
	}
	return true
}

func splitFontFamilyList(value string) []string {
	var out []string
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
		case ',':
			out = append(out, value[start:i])
			start = i + 1
		}
	}
	out = append(out, value[start:])
	return out
}
func canonicalFontFamily(value string) string {
	generic := map[string]bool{"serif": true, "sans-serif": true, "monospace": true, "cursive": true, "fantasy": true, "system-ui": true, "ui-serif": true, "ui-sans-serif": true, "ui-monospace": true, "ui-rounded": true, "math": true, "emoji": true, "fangsong": true}
	var out []string
	for _, family := range splitFontFamilyList(value) {
		family = strings.TrimSpace(family)
		if family == "" {
			continue
		}
		if family[0] == '"' || family[0] == '\'' {
			quote := family[0]
			end := -1
			for i := 1; i < len(family); i++ {
				if family[i] == '\\' {
					i++
					continue
				}
				if family[i] == quote {
					end = i
					break
				}
			}
			if end > 0 {
				content := family[1:end]
				if serializableFontFamilyName(content) {
					family = content
				} else {
					family = "\"" + content + "\""
				}
			}
		} else {
			fields := strings.Fields(family)
			if len(fields) == 1 && generic[strings.ToLower(fields[0])] {
				family = strings.ToLower(fields[0])
			}
		}
		out = append(out, family)
	}
	return strings.Join(out, ", ")
}

func (s *Session) acceptsCSSOMDeclaration(prop, value string) bool {
	prop = strings.ToLower(strings.TrimSpace(prop))
	value = strings.TrimSpace(value)
	if prop == "" || value == "" {
		return false
	}
	if strings.HasPrefix(prop, "--") {
		return true
	}
	if !css.SupportsProperty(prop) {
		return false
	}
	if strings.Contains(value, "var(") || strings.Contains(value, "env(") {
		return true
	}
	if _, handled, ok := css.ValidateDeclaration(prop, value); handled {
		return ok
	}
	if prop == "flex-wrap" {
		if isWideKeywordValue(value) {
			return true
		}
		_, ok := canonicalFlexWrap(value)
		return ok
	}
	if prop == "backface-visibility" {
		if isWideKeywordValue(value) {
			return true
		}
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "visible", "hidden":
			return true
		default:
			return false
		}
	}
	if prop == "transform-style" {
		if isWideKeywordValue(value) {
			return true
		}
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "flat", "preserve-3d":
			return true
		default:
			return false
		}
	}
	if prop == "perspective" {
		if isWideKeywordValue(value) {
			return true
		}
		lower := strings.ToLower(strings.TrimSpace(value))
		if lower == "none" || lower == "0" || strings.HasPrefix(lower, "calc(") {
			return true
		}
		p := css.ParseValue(value)
		return p.Type == css.ValueLength && p.Num >= 0
	}
	if prop == "scale" {
		if isWideKeywordValue(value) {
			return true
		}
		_, ok := css.ParseScaleProperty(value)
		return ok
	}
	if prop == "rotate" {
		if isWideKeywordValue(value) {
			return true
		}
		_, _, ok := css.ParseRotateProperty(value)
		return ok
	}
	if prop == "translate" {
		if isWideKeywordValue(value) {
			return true
		}
		_, _, ok := css.ParseTranslateProperty(value)
		return ok
	}
	if prop == "perspective-origin" {
		if isWideKeywordValue(value) {
			return true
		}
		_, _, ok := css.ParsePerspectiveOriginProperty(value)
		return ok
	}
	if prop == "transform-origin" {
		if isWideKeywordValue(value) {
			return true
		}
		_, _, ok := css.ParseTransformOriginProperty(value)
		return ok
	}
	normalized := strings.ToLower(strings.Join(strings.Fields(value), " "))
	if (strings.HasSuffix(prop, "color") && prop != "border-color") || prop == "color" {
		switch normalized {
		case "currentcolor", "transparent", "inherit", "initial", "unset", "revert", "revert-layer":
			return true
		}
		if isSystemColor(normalized) {
			return true
		}
		if strings.HasPrefix(normalized, "color-layers(") {
			return validColorLayers(normalized)
		}
		if strings.HasPrefix(normalized, "contrast-color(") {
			return validContrastColor(normalized)
		}
		if strings.Contains(normalized, "contrast-color(") {
			return true
		}
		if strings.HasPrefix(normalized, "hwb(") && strings.Contains(normalized, ",") && !strings.Contains(normalized, "from ") {
			return false
		}
		if invalidLegacyColorSyntax(normalized) {
			return false
		}
		if (strings.HasPrefix(normalized, "rgb(") || strings.HasPrefix(normalized, "rgba(")) && !strings.Contains(normalized, "from ") {
			if legacyRGBMixedUnits(normalized) {
				return false
			}
		}
		if validAlphaColor(normalized) || isRelativeOpaqueAlpha(normalized) || isRelativeCurrentColor(normalized) {
			return true
		}
		if strings.HasPrefix(normalized, "color-mix(") && strings.Contains(normalized, "currentcolor") {
			return true
		}
		if strings.Contains(normalized, "from ") && strings.Contains(normalized, "currentcolor") {
			if _, ok := css.ParseColor(strings.ReplaceAll(normalized, "currentcolor", "red")); ok {
				return true
			}
		}
		_, ok := css.ParseColor(value)
		return ok
	}
	if normalized == "inherit" || normalized == "initial" || normalized == "unset" ||
		normalized == "revert" || normalized == "revert-layer" {
		return true
	}
	if prop == "opacity" {
		_, ok := css.CanonicalOpacity(value)
		return ok
	}
	if prop == "border-color" {
		_, ok := style.CanonicalBorderColorList(value)
		return ok
	}
	if prop == "box-shadow" {
		_, ok := canonicalBoxShadow(value)
		return ok
	}
	if prop == "background" {
		return validBackgroundShorthand(value)
	}
	if prop == "background-image" {
		return validBackgroundImageList(value)
	}
	if prop == "background-size" {
		return validBackgroundSizeList(value)
	}
	if prop == "background-repeat" {
		return validBackgroundRepeatList(value)
	}
	if prop == "background-clip" || prop == "-webkit-background-clip" || prop == "background-origin" {
		return validBackgroundBoxList(value, prop != "background-origin")
	}
	if prop == "background-position-x" {
		return validBackgroundPositionAxis(value, 0)
	}
	if prop == "background-position-y" {
		return validBackgroundPositionAxis(value, 1)
	}
	if prop == "background-position" {
		return validBackgroundPositionList(value)
	}
	if prop == "background-attachment" {
		for _, part := range splitTopLevelComma(strings.ToLower(value)) {
			switch strings.TrimSpace(part) {
			case "scroll", "fixed", "local":
			default:
				return false
			}
		}
		return true
	}
	if prop == "background-color" {
		if _, ok := css.ParseColor(value); ok {
			return true
		}
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "currentcolor", "transparent":
			return true
		}
		return false
	}
	if prop == "border-width" || prop == "border-top-width" || prop == "border-right-width" || prop == "border-bottom-width" || prop == "border-left-width" {
		fields := splitTopLevelSpaceTokens(strings.ToLower(value))
		if len(fields) == 0 || len(fields) > 4 {
			return false
		}
		if len(fields) > 1 && prop != "border-width" {
			return false
		}
		for _, field := range fields {
			switch field {
			case "thin", "medium", "thick":
				continue
			}
			parsed := css.ParseValue(field)
			switch parsed.Type {
			case css.ValueNumber, css.ValueLength:
				if parsed.Num < 0 {
					return false
				}
			case css.ValueFunc:
			default:
				return false
			}
		}
		return true
	}
	if prop == "z-index" {
		switch normalized {
		case "auto":
			return true
		}
		if strings.HasPrefix(normalized, "calc(") || strings.HasPrefix(normalized, "min(") || strings.HasPrefix(normalized, "max(") || strings.HasPrefix(normalized, "clamp(") {
			return true
		}
		parsed := css.ParseValue(normalized)
		if parsed.Type != css.ValueNumber {
			return false
		}
		return parsed.Num == float64(int64(parsed.Num))
	}
	if prop == "top" || prop == "right" || prop == "bottom" || prop == "left" ||
		prop == "inset-block-start" || prop == "inset-block-end" || prop == "inset-inline-start" || prop == "inset-inline-end" {
		if normalized == "auto" {
			return true
		}
		parsed := css.ParseValue(normalized)
		switch parsed.Type {
		case css.ValueLength:
			switch parsed.Unit {
			case "deg", "rad", "grad", "turn":
				return false
			}
			return true
		case css.ValuePercentage:
			return true
		case css.ValueFunc:
			lower := strings.ToLower(normalized)
			for _, unit := range []string{"deg", "grad", "rad", "turn"} {
				if strings.Contains(lower, unit) {
					return false
				}
			}
			return true
		case css.ValueNumber:
			return parsed.Num == 0
		}
		return false
	}
	if prop == "inset" || prop == "inset-block" || prop == "inset-inline" {
		fields := splitTopLevelSpaceTokens(strings.ToLower(value))
		if len(fields) == 0 || len(fields) > 2 {
			return false
		}
		for _, field := range fields {
			if field == "auto" {
				continue
			}
			parsed := css.ParseValue(field)
			switch parsed.Type {
			case css.ValueLength:
				switch parsed.Unit {
				case "deg", "rad", "grad", "turn":
					return false
				}
			case css.ValuePercentage:
			case css.ValueFunc:
				for _, unit := range []string{"deg", "grad", "rad", "turn"} {
					if strings.Contains(field, unit) {
						return false
					}
				}
			case css.ValueNumber:
				if parsed.Num != 0 {
					return false
				}
			default:
				return false
			}
		}
		return true
	}
	if prop == "flex-grow" || prop == "flex-shrink" {
		if parsed := css.ParseValue(normalized); parsed.Type == css.ValueFunc {
			return !calcExpressionHasUnit(normalized)
		}
		if strings.HasSuffix(normalized, ".") || strings.HasPrefix(normalized, "-") || strings.HasPrefix(normalized, "-+") {
			return false
		}
		n, err := strconv.ParseFloat(normalized, 64)
		return err == nil && n >= 0 && !strings.Contains(normalized, ",")
	}
	if prop == "flex-basis" {
		if normalized == "auto" || normalized == "content" || normalized == "max-content" || normalized == "min-content" || normalized == "fit-content" {
			return true
		}
		if strings.HasPrefix(normalized, "calc(") || strings.HasPrefix(normalized, "min(") || strings.HasPrefix(normalized, "max(") || strings.HasPrefix(normalized, "clamp(") {
			return true
		}
		parsed := css.ParseValue(normalized)
		switch parsed.Type {
		case css.ValueLength:
			return parsed.Num >= 0
		case css.ValuePercentage:
			return parsed.Num >= 0
		case css.ValueNumber:
			return parsed.Num == 0
		}
		return false
	}
	if prop == "flex" {
		return validFlexShorthand(value)
	}
	if prop == "flex-flow" {
		_, ok := canonicalFlexFlow(value)
		return ok
	}
	if prop == "align-items" && normalized == "auto" {
		return false
	}
	if prop == "list-style-image" {
		fields := splitTopLevelSpaceTokens(normalized)
		if len(fields) != 1 {
			return false
		}
		field := fields[0]
		switch {
		case field == "none":
			return true
		case strings.HasPrefix(field, "light-dark("):
			return validLightDarkImage(field)
		case strings.HasPrefix(field, "url("), strings.HasPrefix(field, "image("),
			strings.Contains(field, "gradient("):
			return true
		}
		return false
	}
	if prop == "font-variant" {
		return validFontVariantShorthand(normalized)
	}
	if prop == "font-variant-alternates" {
		return validFontVariantAlternates(normalized)
	}
	if prop == "font-variant-numeric" {
		return validFontVariantNumeric(normalized)
	}
	if prop == "font-variant-east-asian" {
		return validFontVariantEastAsian(normalized)
	}
	if prop == "list-style-type" {
		return style.ValidListStyleType(value)
	}
	if prop == "list-style" {
		return style.ValidListStyleShorthand(value)
	}
	if prop == "content" {
		fields := splitTopLevelSpaceTokens(normalized)
		if len(fields) > 1 {
			for _, f := range fields {
				if f == "normal" || f == "none" {
					return false
				}
			}
		}
		return validContentValue(value)
	}
	if strings.HasPrefix(prop, "scroll-padding") {
		fields := splitTopLevelSpaceTokens(normalized)
		for _, f := range fields {
			if p := css.ParseValue(f); (p.Type == css.ValueLength || p.Type == css.ValuePercentage) && p.Num < 0 {
				return false
			}
		}
	}
	if prop == "offset-path" && strings.HasPrefix(normalized, "ray(") && strings.HasSuffix(normalized, ")") {
		inner := strings.TrimSpace(normalized[4 : len(normalized)-1])
		fields := splitTopLevelSpaceTokens(inner)
		if len(fields) == 0 {
			return false
		}
		if p := css.ParseValue(fields[0]); p.Type == css.ValueNumber {
			return false
		}
	}
	if prop == "counter-increment" || prop == "counter-reset" || prop == "counter-set" {
		defaultValue := "1"
		if prop != "counter-increment" {
			defaultValue = "0"
		}
		_, ok := canonicalCounterList(value, defaultValue, prop == "counter-reset")
		return ok
	}
	if prop == "table-layout" {
		return normalized == "auto" || normalized == "fixed"
	}
	if prop == "caption-side" {
		return normalized == "top" || normalized == "bottom"
	}
	if prop == "empty-cells" {
		return normalized == "show" || normalized == "hide"
	}
	if prop == "border-collapse" {
		return normalized == "collapse" || normalized == "separate"
	}
	if prop == "border-spacing" {
		fields := splitTopLevelSpaceTokens(normalized)
		if len(fields) == 0 || len(fields) > 2 {
			return false
		}
		for _, field := range fields {
			if strings.HasPrefix(strings.ToLower(field), "calc(") {
				if _, ok := css.EvalCalc(field, 16, 0, 0); !ok {
					return false
				}
				continue
			}
			parsed := css.ParseValue(field)
			if parsed.Type != css.ValueLength || parsed.Num < 0 {
				return false
			}
		}
		return true
	}
	if prop == "border-style" || prop == "border-top-style" || prop == "border-right-style" || prop == "border-bottom-style" || prop == "border-left-style" {
		fields := splitTopLevelSpaceTokens(strings.ToLower(value))
		if len(fields) == 1 && prop != "border-style" {
		} else if prop != "border-style" {
			return false
		}
		if len(fields) == 0 || len(fields) > 4 {
			return false
		}
		for _, field := range fields {
			switch field {
			case "none", "hidden", "dotted", "dashed", "solid", "double", "groove", "ridge", "inset", "outset":
			default:
				return false
			}
		}
		return true
	}
	if prop == "border-image" {
		return validBorderImageShorthand(value)
	}
	if prop == "border-image-slice" {
		return validBorderImageSlice(value)
	}
	if prop == "border-image-repeat" {
		for _, layer := range splitTopLevelComma(strings.ToLower(value)) {
			fields := splitTopLevelSpaceTokens(layer)
			if len(fields) == 0 || len(fields) > 2 {
				return false
			}
			for _, field := range fields {
				switch field {
				case "stretch", "repeat", "round", "space":
				default:
					return false
				}
			}
		}
		return true
	}
	if prop == "border-image-source" {
		if len(splitTopLevelComma(value)) != 1 {
			return false
		}
		lower := strings.ToLower(strings.TrimSpace(value))
		switch {
		case lower == "none":
			return true
		case strings.HasPrefix(lower, "light-dark("):
			return validLightDarkImage(lower)
		case strings.HasPrefix(lower, "url("), strings.HasPrefix(lower, "image("),
			strings.HasPrefix(lower, "linear-gradient("), strings.HasPrefix(lower, "radial-gradient("),
			strings.HasPrefix(lower, "repeating-linear-gradient("), strings.HasPrefix(lower, "repeating-radial-gradient("),
			strings.HasPrefix(lower, "repeating-conic-gradient("),
			strings.HasPrefix(lower, "conic-gradient("):
			return true
		}
		return false
	}
	if handled, ok := validFontDeclaration(prop, value); handled {
		return ok
	}
	if strings.HasPrefix(normalized, "calc(") || strings.HasPrefix(normalized, "min(") ||
		strings.HasPrefix(normalized, "max(") || strings.HasPrefix(normalized, "clamp(") {
		return true
	}
	if style.DeclarationChanges(prop, value) {
		return true
	}
	if initial, ok := initialComputedStyleValues[prop]; ok {
		if strings.ToLower(strings.Join(strings.Fields(initial), " ")) == normalized {
			return true
		}
	}
	switch prop {
	case "border-top-width", "border-right-width", "border-bottom-width", "border-left-width":
		switch normalized {
		case "thin", "medium", "thick":
			return true
		}
	case "font-size":
		switch normalized {
		case "xx-small", "x-small", "small", "medium", "large", "x-large", "xx-large", "xxx-large", "-webkit-xxx-large", "smaller", "larger", "math":
			return true
		}
	case "background-origin", "background-clip":
		for _, part := range strings.Split(normalized, ",") {
			switch strings.TrimSpace(part) {
			case "border-box", "padding-box", "content-box", "text", "border-area":
			default:
				return false
			}
		}
		return true
	case "transition-behavior":
		for _, part := range strings.Split(normalized, ",") {
			switch strings.TrimSpace(part) {
			case "normal", "allow-discrete":
			default:
				return false
			}
		}
		return true
	case "font-palette":
		switch normalized {
		case "normal", "light", "dark":
			return true
		}
		if strings.HasPrefix(normalized, "--") || (len(normalized) > 0 && normalized[0] != '-') {
			return true
		}
	case "border-image-source":
		switch {
		case normalized == "none":
			return true
		case strings.HasPrefix(normalized, "url("), strings.HasPrefix(normalized, "image("),
			strings.HasPrefix(normalized, "linear-gradient("), strings.HasPrefix(normalized, "radial-gradient("),
			strings.HasPrefix(normalized, "conic-gradient("):
			return true
		}
	case "flex-line-count":
		_, ok := style.ParseFlexLineCount(value)
		return ok
	case "overlay":
		switch normalized {
		case "auto", "none":
			return true
		}
	case "caption-side":
		switch normalized {
		case "top", "bottom", "block-start", "block-end", "inline-start", "inline-end":
			return true
		}
	case "empty-cells":
		switch normalized {
		case "show", "hide":
			return true
		}
	case "width", "height", "min-width", "min-height", "max-width", "max-height",
		"top", "right", "bottom", "left", "inset", "inset-block", "inset-inline",
		"margin", "padding", "border", "border-width", "border-style",
		"outline", "outline-width", "flex", "flex-basis", "grid", "gap",
		"row-gap", "column-gap", "list-style", "background", "background-image",
		"background-position", "background-size", "font", "font-family",
		"box-shadow", "text-shadow", "transform", "filter", "transition",
		"animation", "content", "counter-reset", "counter-set", "counter-increment":
		switch normalized {
		case "auto", "none", "normal", "0", "0px", "0%", "initial", "inherit", "unset", "revert":
			return true
		}
	}
	return false
}
