package style

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func applyFontTextProperty(cs *ComputedStyle, prop, value string, parsed css.Value, parentFontSize float32, fonts *CustomFonts, author bool) bool {
	switch prop {
	case "font-family":
		cs.FontFamily, cs.CustomFamily = parseFontFamily(value, fonts)
		cs.FontFamilyRaw = strings.TrimSpace(value)
		cs.fontFallbacks = fontSlotFallbacks(cs.FontFamilyRaw)
		cs.fontFallbacksReady = true
		if author && strings.TrimSpace(value) != "" && !hasMixedCSSWideKeyword(parsed) {
			cs.firstLineSpecified |= firstLineFontFamily
		}
	case "font-size":
		if strings.EqualFold(strings.TrimSpace(value), "math") {
			cs.FontSize = clampFontSize(parentFontSize)
			cs.MathFontSize = true
			break
		}
		sizeValue := parsed
		if resolved, changed := resolveLineHeightUnits(value, cs.LineHeight); changed {
			sizeValue = css.ParseValue(resolved)
		}
		cs.FontSize = clampFontSize(resolveFontSize(sizeValue, parentFontSize, cs.rootFontSize))
		if author && acceptedFirstLineFontSize(parsed) {
			cs.firstLineSpecified |= firstLineFontSize
		}
	case "font-weight":
		switch parsed.Type {
		case css.ValueNumber:
			cs.FontWeight = FontWeight(parsed.Num)
		case css.ValueFunc:
			if v, ok := css.EvalFuncWithRem(parsed.Func, parsed.Str, cs.FontSize, 16, 1440, 900); ok {
				if v < 1 {
					v = 1
				}
				if v > 1000 {
					v = 1000
				}
				cs.FontWeight = FontWeight(v)
			} else {
				cs.FontWeight = parseFontWeight(value)
			}
		case css.ValueKeyword:
			switch strings.ToLower(strings.TrimSpace(value)) {
			case "bolder":
				cs.FontWeight = relativeFontWeight(cs.FontWeight, true)
			case "lighter":
				cs.FontWeight = relativeFontWeight(cs.FontWeight, false)
			default:
				cs.FontWeight = parseFontWeight(value)
			}
		default:
			cs.FontWeight = parseFontWeight(value)
		}
		if author && acceptedFirstLineFontWeight(parsed) {
			cs.firstLineSpecified |= firstLineFontWeight
		}
	case "font-style":
		cs.FontStyle = parseFontStyle(value)
		cs.FontStyleRaw = strings.ToLower(strings.Join(strings.Fields(value), " "))
		if author && acceptedFirstLineFontStyle(parsed) {
			cs.firstLineSpecified |= firstLineFontStyle
		}
	case "font":
		mask, ok := parseFontShorthand(cs, value, parentFontSize, cs.rootFontSize, fonts)
		if ok && author {
			cs.firstLineSpecified |= mask
		}
	case "line-height":
		cs.LineHeight = resolveLineHeight(parsed, cs.FontSize)
		cs.LineHeightRatio = lineHeightRatio(parsed)
		cs.LineHeightEm = lineHeightEm(parsed)
		if author && acceptedFirstLineLineHeight(parsed) {
			cs.firstLineSpecified |= firstLineLineHeight
		}
	case "direction":
		v := strings.ToLower(strings.TrimSpace(value))
		if v == "rtl" || v == "ltr" {
			cs.Direction = v
		}
	case "unicode-bidi":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "normal", "embed", "isolate", "bidi-override", "plaintext":
			cs.UnicodeBidi = v
		}
	case "text-align":
		cs.TextAlign = parseTextAlign(value, cs.Direction)
	case "text-indent":
		cs.TextIndent = resolveLength(parsed, 0)
	case "text-transform":
		cs.TextTransform = strings.ToLower(strings.TrimSpace(value))
	case "text-decoration":
		line, decoStyle, colour, thickness, ok := parseTextDecoration(value, cs.scheme(), cs.FontSize, cs.rootFontSize)
		if !ok {
			break
		}
		cs.TextDecoration = line
		cs.TextDecorationStyle = decoStyle
		cs.TextDecorationColor = colour
		cs.TextDecorationThickness = thickness
	case "text-decoration-line":
		if line, ok := parseTextDecorationLine(value); ok {
			cs.TextDecoration = line
		}
	case "text-decoration-style":
		if decoStyle, ok := parseTextDecorationStyle(value); ok {
			cs.TextDecorationStyle = decoStyle
		}
	case "text-decoration-color":
		v := strings.TrimSpace(strings.ToLower(value))
		if v == "auto" {
			cs.TextDecorationColor = css.Color{}
		} else if c, ok := css.ParseColorWithScheme(value, cs.scheme()); ok {
			cs.TextDecorationColor = c
		}
	case "text-underline-offset":
		if strings.TrimSpace(strings.ToLower(value)) == "auto" {
			cs.TextUnderlineOffset = 0
		} else {
			cs.TextUnderlineOffset = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		}
	case "text-decoration-thickness":
		if thickness, ok := parseTextDecorationThickness(value, parsed, cs.FontSize, cs.rootFontSize); ok {
			cs.TextDecorationThickness = thickness
		}
	case "white-space":
		cs.WhiteSpace = parseWhiteSpace(value)
	case "word-spacing":
		if strings.TrimSpace(strings.ToLower(value)) == "normal" {
			cs.WordSpacing = 0
		} else {
			cs.WordSpacing = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		}
		if author && acceptedFirstLineSpacing(parsed) {
			cs.firstLineSpecified |= firstLineWordSpacing
		}
	case "letter-spacing":
		if strings.TrimSpace(strings.ToLower(value)) == "normal" {
			cs.LetterSpacing = 0
		} else {
			cs.LetterSpacing = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		}
		if author && acceptedFirstLineSpacing(parsed) {
			cs.firstLineSpecified |= firstLineLetterSpacing
		}

	case "pointer-events":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "auto", "none", "visiblepainted", "visiblefill", "visiblestroke", "visible", "painted", "fill", "stroke", "all":
			cs.PointerEvents = v
		case "initial", "unset":
			cs.PointerEvents = "auto"
		}
	case "user-select", "-webkit-user-select":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "auto", "text", "none", "contain", "all":
			cs.UserSelect = v
		case "initial", "unset":
			cs.UserSelect = "auto"
		}

	case "caret-color":
		v := strings.TrimSpace(strings.ToLower(value))
		if v == "auto" {
			cs.CaretColor = css.Color{}
		} else if c, ok := css.ParseColorWithScheme(value, cs.scheme()); ok {
			cs.CaretColor = c
		}

	case "column-rule-color":
		if c, ok := css.ParseColorWithScheme(value, cs.scheme()); ok {
			cs.ColumnRuleColor = c
		}
	case "fill":
		if c, ok := css.ParseColorWithScheme(value, cs.scheme()); ok {
			cs.FillColor = c
		}
	case "stroke":
		if c, ok := css.ParseColorWithScheme(value, cs.scheme()); ok {
			cs.StrokeColor = c
		}

	case "touch-action":
		tokens := strings.Fields(strings.ToLower(strings.TrimSpace(value)))
		valid := len(tokens) > 0
		for _, token := range tokens {
			switch token {
			case "auto", "none", "manipulation", "pan-x", "pan-y", "pan-left", "pan-right", "pan-up", "pan-down", "pinch-zoom":
			default:
				valid = false
			}
		}
		if valid {
			cs.ensureRare().TouchAction = strings.Join(tokens, " ")
		}

	case "overscroll-behavior":
		parts := strings.Fields(strings.ToLower(strings.TrimSpace(value)))
		if len(parts) == 1 {
			switch parts[0] {
			case "auto", "contain", "none":
				cs.OverscrollBehaviorX = parts[0]
				cs.OverscrollBehaviorY = parts[0]
			}
		} else if len(parts) >= 2 {
			switch parts[0] {
			case "auto", "contain", "none":
				cs.OverscrollBehaviorX = parts[0]
			}
			switch parts[1] {
			case "auto", "contain", "none":
				cs.OverscrollBehaviorY = parts[1]
			}
		}
	case "overscroll-behavior-x", "overscroll-behavior-inline":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "auto", "contain", "none":
			cs.OverscrollBehaviorX = v
		}
	case "overscroll-behavior-y", "overscroll-behavior-block":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "auto", "contain", "none":
			cs.OverscrollBehaviorY = v
		}

	case "overflow-wrap", "word-wrap":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "normal", "break-word", "anywhere":
			cs.OverflowWrap = v
		case "initial", "unset":
			cs.OverflowWrap = "normal"
		}

	case "word-break":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "normal", "break-all", "keep-all", "break-word":
			cs.WordBreak = v
		case "initial", "unset":
			cs.WordBreak = "normal"
		}

	case "hyphens", "-webkit-hyphens":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "none", "manual", "auto":
			cs.Hyphens = v
		case "initial", "unset":
			cs.Hyphens = "manual"
		}

	case "tab-size":
		v := strings.ToLower(strings.TrimSpace(value))
		if v == "initial" || v == "unset" {
			cs.TabSize = 8
		} else if parsed.Type == css.ValueNumber && parsed.Num >= 0 {
			cs.TabSize = float32(parsed.Num)
		} else if parsed.Type == css.ValueLength {
			cs.TabSize = resolveLengthEm(parsed, 8, cs.FontSize, cs.rootFontSize)
		}

	case "writing-mode":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "horizontal-tb", "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr":
			cs.WritingMode = v
		case "initial", "unset":
			cs.WritingMode = "horizontal-tb"
		}

	case "text-orientation":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "mixed", "upright", "sideways":
			cs.TextOrientation = v
		case "initial", "unset":
			cs.TextOrientation = "mixed"
		}

	case "font-variant-numeric":
		v := strings.ToLower(strings.TrimSpace(value))
		if v == "initial" || v == "unset" {
			cs.FontVariantNumeric = "normal"
		} else if v != "" {
			cs.FontVariantNumeric = v
		}

	case "font-variant-caps", "font-variant-ligatures", "font-variant-east-asian",
		"font-variant-alternates", "font-variant-position", "font-variant-emoji",
		"font-feature-settings", "font-variation-settings", "font-kerning",
		"font-optical-sizing", "font-size-adjust", "font-synthesis",
		"font-synthesis-weight", "font-synthesis-style", "font-synthesis-small-caps",
		"font-synthesis-position", "font-stretch", "font-width", "font-language-override":
		v := strings.TrimSpace(value)
		if strings.EqualFold(v, "initial") || strings.EqualFold(v, "unset") {
			v = fontLonghandInitial(prop)
		}
		if v == "" || strings.EqualFold(v, "inherit") {
			break
		}
		switch prop {
		case "font-variant-caps":
			cs.ensureRare().FontVariantCaps = strings.ToLower(v)
		case "font-variant-ligatures":
			cs.ensureRare().FontVariantLigatures = strings.ToLower(v)
		case "font-variant-east-asian":
			cs.ensureRare().FontVariantEastAsian = strings.ToLower(v)
		case "font-variant-alternates":
			cs.ensureRare().FontVariantAlternates = strings.ToLower(v)
		case "font-variant-position":
			cs.ensureRare().FontVariantPosition = strings.ToLower(v)
		case "font-variant-emoji":
			cs.ensureRare().FontVariantEmoji = strings.ToLower(v)
		case "font-feature-settings":
			cs.ensureRare().FontFeatureSettings = v
		case "font-variation-settings":
			cs.ensureRare().FontVariationSettings = v
		case "font-kerning":
			cs.ensureRare().FontKerning = strings.ToLower(v)
		case "font-optical-sizing":
			cs.ensureRare().FontOpticalSizing = strings.ToLower(v)
		case "font-size-adjust":
			cs.ensureRare().FontSizeAdjust = v
		case "font-synthesis":
			cs.ensureRare().FontSynthesis = strings.ToLower(v)
		case "font-synthesis-weight":
			cs.ensureRare().FontSynthesisWeight = strings.ToLower(v)
		case "font-synthesis-style":
			cs.ensureRare().FontSynthesisStyle = strings.ToLower(v)
		case "font-synthesis-small-caps":
			cs.ensureRare().FontSynthesisSmallCaps = strings.ToLower(v)
		case "font-synthesis-position":
			cs.ensureRare().FontSynthesisPosition = strings.ToLower(v)
		case "font-stretch":
			cs.ensureRare().FontStretch = strings.ToLower(v)
			cs.ensureRare().FontWidth = strings.ToLower(v)
			cs.FontStretchSpecified = true
		case "font-width":
			cs.ensureRare().FontWidth = strings.ToLower(v)
			cs.ensureRare().FontStretch = strings.ToLower(v)
		case "font-language-override":
			cs.ensureRare().FontLanguageOverride = v
		}
	case "font-variant":
		parseFontVariantShorthand(cs, value)

	case "vertical-align":
		cs.VerticalAlign = value

	case "list-style-type":
		raw := strings.TrimSpace(value)
		cs.ListStyleType = parseListStyleType(strings.ToLower(raw))
		cs.ListStyleTypeRaw = CanonicalListStyleType(raw)
	case "list-style-position":
		v := strings.ToLower(strings.TrimSpace(value))
		if v == "inside" || v == "outside" {
			cs.ensureRare().ListStylePosition = v
		} else if v == "initial" || v == "unset" {
			cs.ensureRare().ListStylePosition = "outside"
		}
	case "list-style-image":
		cs.ListStyleImage = strings.TrimSpace(value)
	case "list-style":
		parseListStyleShorthand(cs, value)

	default:
		return false
	}
	return true
}
