package style

import (
	"math"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func applyInsetBackgroundProperty(cs *ComputedStyle, prop, value string, parsed css.Value, parentFontSize float32, fonts *CustomFonts, author bool) bool {
	switch prop {
	case "top":
		if isAnchorFunc(value) {
			cs.ensureRare().TopAnchor = extractAnchorArgs(value)
			cs.HasTop = true
		} else {
			cs.Top = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
			cs.HasTop = lengthSpecified(parsed)
			cs.TopPct = parsed.Type == css.ValuePercentage
			if parsed.Type == css.ValueFunc && parsed.FuncHasPercent() {
				cs.ensureRare().TopCalc = strings.TrimSpace(value)
			} else {
				if cs.Rare != nil {
					cs.Rare.TopCalc = ""
				}
			}
		}
	case "right":
		if isAnchorFunc(value) {
			cs.ensureRare().RightAnchor = extractAnchorArgs(value)
			cs.HasRight = true
		} else {
			cs.Right = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
			cs.HasRight = lengthSpecified(parsed)
			cs.RightPct = parsed.Type == css.ValuePercentage
			if parsed.Type == css.ValueFunc && parsed.FuncHasPercent() {
				cs.ensureRare().RightCalc = strings.TrimSpace(value)
			} else {
				if cs.Rare != nil {
					cs.Rare.RightCalc = ""
				}
			}
		}
	case "bottom":
		if isAnchorFunc(value) {
			cs.ensureRare().BottomAnchor = extractAnchorArgs(value)
			cs.HasBottom = true
		} else {
			cs.Bottom = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
			cs.HasBottom = lengthSpecified(parsed)
			cs.BottomPct = parsed.Type == css.ValuePercentage
			if parsed.Type == css.ValueFunc && parsed.FuncHasPercent() {
				cs.ensureRare().BottomCalc = strings.TrimSpace(value)
			} else {
				if cs.Rare != nil {
					cs.Rare.BottomCalc = ""
				}
			}
		}
	case "left":
		if isAnchorFunc(value) {
			cs.ensureRare().LeftAnchor = extractAnchorArgs(value)
			cs.HasLeft = true
		} else {
			cs.Left = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
			cs.HasLeft = lengthSpecified(parsed)
			cs.LeftPct = parsed.Type == css.ValuePercentage
			if parsed.Type == css.ValueFunc && parsed.FuncHasPercent() {
				cs.ensureRare().LeftCalc = strings.TrimSpace(value)
			} else {
				if cs.Rare != nil {
					cs.Rare.LeftCalc = ""
				}
			}
		}
	case "inset":
		if kw, ok := cssWideKeywordValue(parsed); ok {
			if kw == "inherit" {
				cs.writeInsetGroup(cs.inheritedInset)
			} else {
				cs.writeInsetGroup(insetGroup{})
			}
			break
		}
		if hasMixedCSSWideKeyword(parsed) {
			break
		}
		var partsBuf [8]string
		parts := splitTopLevelSpaceBuf(value, partsBuf[:0])
		applyInset := func(dst *float32, has *bool, pct *bool, calc *string, v css.Value, raw string) {
			*dst = resolveLengthEm(v, 0, cs.FontSize, cs.rootFontSize)
			*has = lengthSpecified(v)
			*pct = v.Type == css.ValuePercentage
			*calc = insetCalcString(v, raw)
		}
		ensureInsetCalc := func() *RareStyle {
			r := cs.ensureRare()
			return r
		}
		switch len(parts) {
		case 1:
			v := css.ParseValue(parts[0])
			r := ensureInsetCalc()
			applyInset(&cs.Top, &cs.HasTop, &cs.TopPct, &r.TopCalc, v, parts[0])
			applyInset(&cs.Right, &cs.HasRight, &cs.RightPct, &r.RightCalc, v, parts[0])
			applyInset(&cs.Bottom, &cs.HasBottom, &cs.BottomPct, &r.BottomCalc, v, parts[0])
			applyInset(&cs.Left, &cs.HasLeft, &cs.LeftPct, &r.LeftCalc, v, parts[0])
		case 2:
			v0 := css.ParseValue(parts[0])
			v1 := css.ParseValue(parts[1])
			r := ensureInsetCalc()
			applyInset(&cs.Top, &cs.HasTop, &cs.TopPct, &r.TopCalc, v0, parts[0])
			applyInset(&cs.Bottom, &cs.HasBottom, &cs.BottomPct, &r.BottomCalc, v0, parts[0])
			applyInset(&cs.Right, &cs.HasRight, &cs.RightPct, &r.RightCalc, v1, parts[1])
			applyInset(&cs.Left, &cs.HasLeft, &cs.LeftPct, &r.LeftCalc, v1, parts[1])
		case 3:
			v0 := css.ParseValue(parts[0])
			v1 := css.ParseValue(parts[1])
			v2 := css.ParseValue(parts[2])
			r := ensureInsetCalc()
			applyInset(&cs.Top, &cs.HasTop, &cs.TopPct, &r.TopCalc, v0, parts[0])
			applyInset(&cs.Right, &cs.HasRight, &cs.RightPct, &r.RightCalc, v1, parts[1])
			applyInset(&cs.Left, &cs.HasLeft, &cs.LeftPct, &r.LeftCalc, v1, parts[1])
			applyInset(&cs.Bottom, &cs.HasBottom, &cs.BottomPct, &r.BottomCalc, v2, parts[2])
		case 4:
			v0 := css.ParseValue(parts[0])
			v1 := css.ParseValue(parts[1])
			v2 := css.ParseValue(parts[2])
			v3 := css.ParseValue(parts[3])
			r := ensureInsetCalc()
			applyInset(&cs.Top, &cs.HasTop, &cs.TopPct, &r.TopCalc, v0, parts[0])
			applyInset(&cs.Right, &cs.HasRight, &cs.RightPct, &r.RightCalc, v1, parts[1])
			applyInset(&cs.Bottom, &cs.HasBottom, &cs.BottomPct, &r.BottomCalc, v2, parts[2])
			applyInset(&cs.Left, &cs.HasLeft, &cs.LeftPct, &r.LeftCalc, v3, parts[3])
		}
	case "inset-block":
		a, b := logicalPair(value, 0, cs.FontSize, cs.rootFontSize)
		cs.Top, cs.Bottom = a, b
		cs.HasTop, cs.HasBottom = true, true
	case "inset-inline":
		a, b := logicalPair(value, 0, cs.FontSize, cs.rootFontSize)
		if cs.Direction == "rtl" {
			cs.Right, cs.Left = a, b
		} else {
			cs.Left, cs.Right = a, b
		}
		cs.HasLeft, cs.HasRight = true, true
	case "inset-block-start":
		cs.Top = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		cs.HasTop = lengthSpecified(parsed)
		cs.TopPct = parsed.Type == css.ValuePercentage
		cs.ensureRare().TopCalc = insetCalcString(parsed, value)
	case "inset-block-end":
		cs.Bottom = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		cs.HasBottom = lengthSpecified(parsed)
		cs.BottomPct = parsed.Type == css.ValuePercentage
		cs.ensureRare().BottomCalc = insetCalcString(parsed, value)
	case "inset-inline-start":
		val := resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		if cs.Direction == "rtl" {
			cs.Right = val
			cs.HasRight = lengthSpecified(parsed)
			cs.RightPct = parsed.Type == css.ValuePercentage
			cs.ensureRare().RightCalc = insetCalcString(parsed, value)
		} else {
			cs.Left = val
			cs.HasLeft = lengthSpecified(parsed)
			cs.LeftPct = parsed.Type == css.ValuePercentage
			cs.ensureRare().LeftCalc = insetCalcString(parsed, value)
		}
	case "inset-inline-end":
		val := resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		if cs.Direction == "rtl" {
			cs.Left = val
			cs.HasLeft = lengthSpecified(parsed)
			cs.LeftPct = parsed.Type == css.ValuePercentage
			cs.ensureRare().LeftCalc = insetCalcString(parsed, value)
		} else {
			cs.Right = val
			cs.HasRight = lengthSpecified(parsed)
			cs.RightPct = parsed.Type == css.ValuePercentage
			cs.ensureRare().RightCalc = insetCalcString(parsed, value)
		}

	case "math-style":
		cs.ensureRare().MathStyle = strings.ToLower(strings.TrimSpace(value))

	case "math-depth":
		parentDepth := 0
		if cs.Rare != nil {
			parentDepth = cs.Rare.MathDepth
		}
		v := strings.ToLower(strings.TrimSpace(value))
		setDepth := func(n int) {
			cs.ensureRare().MathDepth = n
		}
		switch {
		case v == "auto-add":
			depth := parentDepth
			if cs.ensureRare().MathStyle == "compact" {
				depth++
			}
			setDepth(depth)
		case strings.HasPrefix(v, "add(") && strings.HasSuffix(v, ")"):
			inner := strings.TrimSpace(v[len("add(") : len(v)-1])
			if n, err := strconv.Atoi(inner); err == nil {
				setDepth(parentDepth + n)
			} else if strings.HasPrefix(inner, "calc(") {
				if f, ok := css.EvalCalc(inner, 16, 0, 0); ok {
					setDepth(parentDepth + int(math.Round(float64(f))))
				}
			}
		case strings.HasPrefix(v, "calc("):
			if f, ok := css.EvalCalc(v, 16, 0, 0); ok {
				setDepth(int(math.Round(float64(f))))
			}
		default:
			if n, err := strconv.Atoi(v); err == nil {
				setDepth(n)
			}
		}

	case "color-scheme":
		cs.ColorScheme = strings.ToLower(strings.TrimSpace(value))
	case "color":
		if _, canonOK := css.CanonicalComputedColor(value); canonOK {
			cs.ColorRaw = strings.ToLower(strings.TrimSpace(value))
		}
		if c, ok := css.ParseColorWithScheme(value, cs.scheme()); ok {
			cs.Color = c
			cs.ColorRaw = strings.ToLower(strings.TrimSpace(value))
		}
	case "accent-color":
		v := strings.TrimSpace(strings.ToLower(value))
		if v == "auto" {
			cs.AccentColor = css.Color{}
		} else if c, ok := css.ParseColorWithScheme(value, cs.scheme()); ok {
			cs.AccentColor = c
		}
	case "background-color":
		lowerValue := strings.ToLower(strings.TrimSpace(value))
		if strings.HasPrefix(lowerValue, "color-layers(") {
			if c, ok := css.ParseColorLayers(value, cs.Color, cs.scheme()); ok {
				cs.BackgroundColor = c
				cs.BackgroundColorRaw = ""
			}
			break
		}
		if lowerValue == "currentcolor" || strings.Contains(lowerValue, "currentcolor") || strings.Contains(lowerValue, "contrast-color(") {
			cs.BackgroundColorRaw = lowerValue
			cur := "rgba(" + strconv.Itoa(int(cs.Color.R)) + "," + strconv.Itoa(int(cs.Color.G)) + "," + strconv.Itoa(int(cs.Color.B)) + "," + strconv.FormatFloat(float64(cs.Color.A)/255.0, 'f', -1, 64) + ")"
			resolved := strings.ReplaceAll(lowerValue, "currentcolor", cur)
			if c, ok := css.ParseColorWithScheme(resolved, cs.scheme()); ok {
				cs.BackgroundColor = c
			}
			break
		}
		if strings.HasPrefix(lowerValue, "color(") || strings.HasPrefix(lowerValue, "color-mix(") {
			cs.BackgroundColorRaw = lowerValue
			if c, ok := css.ParseColorWithScheme(value, cs.scheme()); ok {
				cs.BackgroundColor = c
			}
			break
		}
		if _, canonOK := css.CanonicalComputedColor(value); canonOK {
			cs.BackgroundColorRaw = lowerValue
			cs.BackgroundColor = parseColorValueWithScheme(value, cs.scheme())
			break
		}
		cs.BackgroundColorRaw = ""
		cs.BackgroundColor = parseColorValueWithScheme(value, cs.scheme())
	case "background":
		if cs.Rare != nil {
			cs.Rare.BackgroundPositionXRaw = ""
		}
		if cs.Rare != nil {
			cs.Rare.BackgroundPositionYRaw = ""
		}
		if cs.Rare != nil {
			cs.Rare.BackgroundPositionRaw = ""
		}
		if cs.Rare != nil {
			cs.Rare.BackgroundSizeRaw = ""
		}
		if cs.Rare != nil {
			cs.Rare.BackgroundOriginRaw = ""
		}
		if cs.Rare != nil {
			cs.Rare.BackgroundClipRaw = ""
		}
		if cs.Rare != nil {
			cs.Rare.BackgroundRepeatRaw = ""
		}
		cs.BackgroundOrigin = BgBoxPadding
		cs.BackgroundClip = BgBoxBorder
		cs.BackgroundRepeat = BgRepeatRepeat
		cs.BackgroundRepeatY = BgRepeatRepeat
		cs.BackgroundAttachment = ""
		cs.BackgroundBlendModes = nil
		cs.BackgroundPosX = 0
		cs.BackgroundPosY = 0
		cs.BgPosXPct = false
		cs.BgPosYPct = false
		cs.BackgroundPosXMode = 0
		cs.BackgroundPosYMode = 0
		cs.BgSizeW = 0
		cs.BgSizeH = 0
		cs.BgSizeWPct = false
		cs.BgSizeHPct = false
		cs.BackgroundColorRaw = ""
		var bgGrad Gradient
		var bgRadial RadialGradient
		cs.BackgroundColor, bgGrad, bgRadial = parseBackgroundWithScheme(value, cs.scheme())
		for _, tok := range strings.Fields(strings.ToLower(value)) {
			if tok == "currentcolor" {
				cs.BackgroundColorRaw = "currentcolor"
				cs.BackgroundColor = cs.Color
				break
			}
		}
		cs.SetBgGradients(bgGrad, bgRadial)
		if target := extractBackgroundURL(value); target != "" {
			cs.BackgroundImage = target
			cs.BackgroundImageRaw = "url(\"" + target + "\")"
		} else {
			cs.BackgroundImage = ""
			cs.BackgroundImageRaw = ""
		}
		parseBackgroundShorthandExtras(cs, value)
	case "background-image":
		cs.SetBgGradients(parseGradient(value), parseRadialGradient(value))
		cs.BackgroundImage = extractBackgroundURL(value)
		cs.BackgroundImageRaw = strings.TrimSpace(value)
	case "mask-image", "-webkit-mask-image":
		cs.ensureRare().MaskGradient = parseGradient(value)
		cs.ensureRare().MaskRadialGradient = parseRadialGradient(value)
		cs.MaskImage = extractBackgroundURL(value)
	case "mask-repeat", "-webkit-mask-repeat":
		cs.MaskRepeat = strings.ToLower(strings.TrimSpace(value))
	case "mask-size", "-webkit-mask-size":
		cs.MaskSize = strings.ToLower(strings.TrimSpace(value))
	case "clip-path", "-webkit-clip-path":
		v := strings.TrimSpace(value)
		if strings.EqualFold(v, "none") {
			if cs.Rare != nil {
				cs.Rare.ClipPath = ""
			}
		} else {
			cs.ensureRare().ClipPath = v
		}
	case "mask-position", "-webkit-mask-position":
		cs.MaskPosition = strings.ToLower(strings.TrimSpace(value))
	case "mask", "-webkit-mask":
		v := strings.TrimSpace(value)
		cs.ensureRare().MaskGradient = parseGradient(v)
		cs.ensureRare().MaskRadialGradient = parseRadialGradient(v)
		if u := extractBackgroundURL(v); u != "" {
			cs.MaskImage = u
		} else if !cs.ensureRare().MaskGradient.Empty() || !cs.ensureRare().MaskRadialGradient.Empty() {
			cs.MaskImage = ""
		}
	case "background-repeat":
		cs.BackgroundRepeat, cs.BackgroundRepeatY = parseBackgroundRepeat(value)
		cs.ensureRare().BackgroundRepeatRaw = strings.ToLower(strings.TrimSpace(value))
	case "background-attachment":
		cs.BackgroundAttachment = strings.ToLower(strings.TrimSpace(value))
	case "background-origin":
		cs.BackgroundOrigin = parseBackgroundBox(value, false)
		cs.ensureRare().BackgroundOriginRaw = strings.TrimSpace(value)
	case "background-clip", "-webkit-background-clip":
		cs.BackgroundClip = parseBackgroundBox(value, true)
		cs.ensureRare().BackgroundClipRaw = strings.TrimSpace(value)
	case "background-blend-mode":
		if modes, ok := parseBackgroundBlendModes(value); ok {
			cs.BackgroundBlendModes = modes
		}
	case "will-change":
		if isValidWillChange(value) {
			cs.WillChange = strings.TrimSpace(strings.ToLower(value))
		}
	case "background-size":
		parseBackgroundSize(cs, value)
		cs.ensureRare().BackgroundSizeRaw = strings.TrimSpace(value)
	case "background-position":
		parseBackgroundPosition(cs, value)
		cs.ensureRare().BackgroundPositionRaw = strings.TrimSpace(value)
		if cs.Rare != nil {
			cs.Rare.BackgroundPositionXRaw = ""
		}
		if cs.Rare != nil {
			cs.Rare.BackgroundPositionYRaw = ""
		}
	case "background-position-x":
		cs.ensureRare().BackgroundPositionXRaw = strings.TrimSpace(value)
	case "background-position-y":
		cs.ensureRare().BackgroundPositionYRaw = strings.TrimSpace(value)

	default:
		return false
	}
	return true
}
