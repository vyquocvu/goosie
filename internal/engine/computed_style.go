package engine

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/style"
)

func styleValuesFrom(cs *style.ComputedStyle, boxW, boxH float32, hasBox bool) map[string]string {
	var rare style.RareStyle
	if cs != nil && cs.Rare != nil {
		rare = *cs.Rare
	}
	if cs == nil {
		return nil
	}
	out := map[string]string{}
	put := func(name, value string) {
		if value == "" {
			return
		}
		out[name] = value
	}

	put("display", style.DisplayKeyword(cs.Display))
	put("position", style.PositionKeyword(cs.Position))
	put("float", style.FloatKeyword(cs.Float))
	put("clear", style.ClearKeyword(cs.Clear))
	put("box-sizing", style.BoxSizingKeyword(cs.BoxSizing))
	put("visibility", cs.Visibility)
	put("overflow", style.OverflowKeyword(cs.Overflow))
	put("overflow-x", style.OverflowKeyword(cs.OverflowX))
	put("overflow-y", style.OverflowKeyword(cs.OverflowY))
	put("overscroll-behavior-x", defaultKeyword(cs.OverscrollBehaviorX, "auto"))
	put("overscroll-behavior-y", defaultKeyword(cs.OverscrollBehaviorY, "auto"))
	put("overscroll-behavior", defaultKeyword(cs.OverscrollBehaviorX, "auto")+" "+defaultKeyword(cs.OverscrollBehaviorY, "auto"))
	put("touch-action", defaultKeyword(rare.TouchAction, "auto"))
	put("scroll-behavior", defaultKeyword(rare.ScrollBehavior, "auto"))
	put("scroll-snap-type", scrollSnapTypeValue(cs))
	put("scroll-snap-align", defaultKeyword(cs.ScrollSnapAlign, "none"))
	put("scroll-snap-stop", defaultKeyword(cs.ScrollSnapStop, "normal"))
	put("scroll-padding-top", px(cs.ScrollPaddingTop))
	put("scroll-padding-right", px(cs.ScrollPaddingRight))
	put("scroll-padding-bottom", px(cs.ScrollPaddingBottom))
	put("scroll-padding-left", px(cs.ScrollPaddingLeft))
	put("direction", cs.Direction)
	put("text-align", style.TextAlignKeyword(cs.TextAlign))
	put("white-space", style.WhiteSpaceKeyword(cs.WhiteSpace))
	put("font-style", computedFontStyle(cs))

	out["opacity"] = formatCSSNumber(float64(cs.Opacity))
	if cs.HasZIndex {
		put("z-index", strconv.FormatInt(int64(cs.ZIndex), 10))
	} else {
		put("z-index", "auto")
	}
	put("font-size", px(cs.FontSize))
	familyValue := ""
	if cs.FontFamilyRaw != "" {
		familyValue = cs.FontFamilyRaw
	} else if cs.FontFamily.String() != "" {
		familyValue = cs.FontFamily.String()
		if cs.CustomFamily != "" {
			familyValue = cs.CustomFamily
		}
	}
	put("font-family", familyValue)
	if cs.FontWeight > 0 {
		put("font-weight", formatCSSNumber(float64(cs.FontWeight)))
	}
	fontShorthandOK := true
	if v := strings.ToLower(strings.TrimSpace(rare.FontVariant)); v != "" && v != "normal" && v != "small-caps" {
		fontShorthandOK = false
	}
	if v := strings.ToLower(strings.TrimSpace(rare.FontStretch)); v != "" && v != "normal" && v != "100%" {
		switch v {
		case "ultra-condensed", "extra-condensed", "condensed", "semi-condensed", "semi-expanded", "expanded", "extra-expanded", "ultra-expanded":
		default:
			fontShorthandOK = false
		}
	}
	for _, v := range []struct {
		val      string
		initials []string
	}{
		{rare.FontVariantLigatures, []string{"", "normal"}},
		{rare.FontVariantCaps, []string{"", "normal", "small-caps"}},
		{cs.FontVariantNumeric, []string{"", "normal"}},
		{rare.FontVariantEastAsian, []string{"", "normal"}},
		{rare.FontVariantAlternates, []string{"", "normal"}},
		{rare.FontVariantPosition, []string{"", "normal"}},
		{rare.FontVariantEmoji, []string{"", "normal"}},
		{rare.FontSizeAdjust, []string{"", "none"}},
		{rare.FontKerning, []string{"", "auto"}},
		{rare.FontFeatureSettings, []string{"", "normal"}},
		{rare.FontVariationSettings, []string{"", "normal"}},
		{rare.FontOpticalSizing, []string{"", "auto"}},
		{rare.FontLanguageOverride, []string{"", "normal"}},
	} {
		val := strings.ToLower(strings.TrimSpace(v.val))
		ok := false
		for _, ini := range v.initials {
			if val == ini {
				ok = true
				break
			}
		}
		if !ok {
			fontShorthandOK = false
			break
		}
	}
	fontParts := make([]string, 0, 6)
	if cs.FontStyle != style.FontStyleNormal {
		fontParts = append(fontParts, computedFontStyle(cs))
	}
	if rare.FontVariant != "" && !strings.EqualFold(rare.FontVariant, "normal") {
		fontParts = append(fontParts, rare.FontVariant)
	}
	if cs.FontWeight > 0 && cs.FontWeight != style.WeightNormal {
		fontParts = append(fontParts, formatCSSNumber(float64(cs.FontWeight)))
	}
	if rare.FontStretch != "" && !strings.EqualFold(rare.FontStretch, "normal") && strings.TrimSpace(rare.FontStretch) != "100%" {
		fontParts = append(fontParts, rare.FontStretch)
	}
	if cs.FontSize >= 0 {
		size := px(cs.FontSize)
		if cs.LineHeight > 0 {
			size += " / " + px(cs.LineHeight)
		} else if cs.LineHeight == -2 {
			size += " / normal"
		}
		fontParts = append(fontParts, size)
	}
	if familyValue != "" {
		fontParts = append(fontParts, familyValue)
	}
	if fontShorthandOK {
		if len(fontParts) > 0 {
			put("font", strings.Join(fontParts, " "))
		}
	} else {
		out["font"] = ""
	}
	if cs.LineHeight > 0 {
		put("line-height", px(cs.LineHeight))
	} else {
		put("line-height", "normal")
	}
	colorComputed := cssColor(cs.Color)
	if cs.ColorRaw != "" {
		colorComputed = computedColorFunction(cs.ColorRaw, cs.Color)
	}
	put("color", colorComputed)
	if cs.BackgroundColorRaw != "" {
		put("background-color", computedColorFunctionWithCurrent(cs.BackgroundColorRaw, cs.Color, colorComputed))
	} else {
		put("background-color", cssColor(cs.BackgroundColor))
	}
	if cs.CaretColor.A > 0 {
		put("caret-color", cssColor(cs.CaretColor))
	} else {
		put("caret-color", "auto")
	}
	if cs.ColumnRuleColor.A > 0 {
		put("column-rule-color", cssColor(cs.ColumnRuleColor))
	} else {
		put("column-rule-color", cssColor(cs.Color))
	}
	put("fill", cssColor(cs.FillColor))
	put("stroke", cssColor(cs.StrokeColor))

	if cs.MinWidthIntrinsic != style.IntrinsicSizeNone {
		put("min-width", cs.MinWidthIntrinsic.Keyword())
	} else if cs.MinWidthAuto {
		put("min-width", "auto")
	} else if cs.MinWidth >= 0 {
		put("min-width", px(cs.MinWidth))
	}
	if cs.MinHeightAuto {
		put("min-height", "auto")
	} else if cs.MinHeight >= 0 {
		put("min-height", px(cs.MinHeight))
	}
	if cs.MaxWidthIntrinsic != style.IntrinsicSizeNone {
		put("max-width", cs.MaxWidthIntrinsic.Keyword())
	} else if cs.MaxWidth >= 0 {
		put("max-width", px(cs.MaxWidth))
	} else {
		put("max-width", "none")
	}
	if cs.MaxHeight >= 0 {
		put("max-height", px(cs.MaxHeight))
	} else {
		put("max-height", "none")
	}
	if hasBox {
		put("width", px(boxW))
		put("height", px(boxH))
	} else {
		if cs.WidthIntrinsic != style.IntrinsicSizeNone {
			put("width", cs.WidthIntrinsic.Keyword())
		} else if cs.Width >= 0 {
			put("width", px(cs.Width))
		} else {
			put("width", "auto")
		}
		if cs.Height >= 0 {
			put("height", px(cs.Height))
		} else {
			put("height", "auto")
		}
	}

	put("margin-top", marginComputedValue(cs.MarginTop, cs.MarginTopAuto))
	put("margin-right", marginComputedValue(cs.MarginRight, cs.MarginRightAuto))
	put("margin-bottom", marginComputedValue(cs.MarginBottom, cs.MarginBottomAuto))
	put("margin-left", marginComputedValue(cs.MarginLeft, cs.MarginLeftAuto))
	put("padding-top", px(cs.PaddingTop))
	put("padding-right", px(cs.PaddingRight))
	put("padding-bottom", px(cs.PaddingBottom))
	put("padding-left", px(cs.PaddingLeft))
	borderTopStyle := defaultKeyword(cs.BorderTopStyle, "none")
	borderRightStyle := defaultKeyword(cs.BorderRightStyle, "none")
	borderBottomStyle := defaultKeyword(cs.BorderBottomStyle, "none")
	borderLeftStyle := defaultKeyword(cs.BorderLeftStyle, "none")
	borderTopWidth := visibleBorderWidth(cs.BorderTopWidth, borderTopStyle)
	borderRightWidth := visibleBorderWidth(cs.BorderRightWidth, borderRightStyle)
	borderBottomWidth := visibleBorderWidth(cs.BorderBottomWidth, borderBottomStyle)
	borderLeftWidth := visibleBorderWidth(cs.BorderLeftWidth, borderLeftStyle)
	put("border-top-width", px(borderTopWidth))
	put("border-right-width", px(borderRightWidth))
	put("border-bottom-width", px(borderBottomWidth))
	put("border-left-width", px(borderLeftWidth))
	put("border-width", collapseBox(px(borderTopWidth), px(borderRightWidth), px(borderBottomWidth), px(borderLeftWidth)))
	put("border-top-style", borderTopStyle)
	put("border-style", collapseBox(borderTopStyle, borderRightStyle, borderBottomStyle, borderLeftStyle))
	put("border-right-style", borderRightStyle)
	put("border-bottom-style", borderBottomStyle)
	put("border-left-style", borderLeftStyle)
	put("border-top-color", cssColor(cs.BorderTopColor))
	put("border-right-color", cssColor(cs.BorderRightColor))
	put("border-bottom-color", cssColor(cs.BorderBottomColor))
	put("border-left-color", cssColor(cs.BorderLeftColor))
	put("border-color", collapseBox(cssColor(cs.BorderTopColor), cssColor(cs.BorderRightColor), cssColor(cs.BorderBottomColor), cssColor(cs.BorderLeftColor)))
	put("border", px(borderTopWidth)+" "+borderTopStyle+" "+cssColor(cs.BorderTopColor))
	put("border-top", px(borderTopWidth)+" "+borderTopStyle+" "+cssColor(cs.BorderTopColor))
	put("border-right", px(borderRightWidth)+" "+borderRightStyle+" "+cssColor(cs.BorderRightColor))
	put("border-bottom", px(borderBottomWidth)+" "+borderBottomStyle+" "+cssColor(cs.BorderBottomColor))
	put("border-left", px(borderLeftWidth)+" "+borderLeftStyle+" "+cssColor(cs.BorderLeftColor))

	for _, inset := range []struct {
		name string
		has  bool
		v    float32
		pct  bool
		calc string
	}{
		{"top", cs.HasTop, cs.Top, cs.TopPct, rare.TopCalc},
		{"right", cs.HasRight, cs.Right, cs.RightPct, rare.RightCalc},
		{"bottom", cs.HasBottom, cs.Bottom, cs.BottomPct, rare.BottomCalc},
		{"left", cs.HasLeft, cs.Left, cs.LeftPct, rare.LeftCalc},
	} {
		if !inset.has {
			put(inset.name, "auto")
			continue
		}
		if inset.calc != "" {
			put(inset.name, inset.calc)
			continue
		}
		if inset.pct {
			put(inset.name, formatCSSNumber(float64(-10000-inset.v))+"%")
			continue
		}
		put(inset.name, px(inset.v))
	}
	inlineStart, inlineEnd := cs.HasLeft, cs.HasRight
	inlineStartPct, inlineEndPct := cs.LeftPct, cs.RightPct
	inlineStartCalc, inlineEndCalc := rare.LeftCalc, rare.RightCalc
	inlineStartV, inlineEndV := cs.Left, cs.Right
	if cs.Direction == "rtl" {
		inlineStart, inlineEnd = cs.HasRight, cs.HasLeft
		inlineStartPct, inlineEndPct = cs.RightPct, cs.LeftPct
		inlineStartCalc, inlineEndCalc = rare.RightCalc, rare.LeftCalc
		inlineStartV, inlineEndV = cs.Right, cs.Left
	}
	put("inset-block-start", insetComputedValue(cs.HasTop, cs.TopPct, rare.TopCalc, cs.Top))
	put("inset-block-end", insetComputedValue(cs.HasBottom, cs.BottomPct, rare.BottomCalc, cs.Bottom))
	put("inset-inline-start", insetComputedValue(inlineStart, inlineStartPct, inlineStartCalc, inlineStartV))
	put("inset-inline-end", insetComputedValue(inlineEnd, inlineEndPct, inlineEndCalc, inlineEndV))
	put("align-content", axisKeywordValue(cs.AlignContent, "normal"))
	put("align-items", axisKeywordValue(cs.AlignItems, "normal"))
	put("align-self", axisKeywordValue(cs.AlignSelf, "auto"))
	put("justify-content", axisKeywordValue(cs.JustifyContent, "normal"))
	put("justify-items", axisKeywordValue(cs.JustifyItems, "normal"))
	put("justify-self", axisKeywordValue(cs.JustifySelf, "auto"))
	direction := style.FlexDirectionKeyword(cs.FlexDirection)
	wrap := style.FlexWrapKeyword(cs.FlexWrap)
	put("flex-direction", direction)
	put("flex-wrap", wrap)
	put("flex-flow", direction+" "+wrap)
	put("flex-grow", formatCSSNumber(float64(cs.FlexGrow)))
	put("flex-shrink", formatCSSNumber(float64(cs.FlexShrink)))
	basis := "auto"
	if cs.FlexBasisRaw != "" {
		basis = computedFlexBasis(cs)
	} else if cs.FlexBasis >= 0 {
		basis = px(cs.FlexBasis)
	}
	put("flex-basis", basis)
	put("flex", formatCSSNumber(float64(cs.FlexGrow))+" "+formatCSSNumber(float64(cs.FlexShrink))+" "+basis)
	lineCount := cs.FlexLineCount
	if lineCount < 1 {
		lineCount = 1
	}
	put("flex-line-count", strconv.Itoa(lineCount))
	put("order", strconv.Itoa(cs.Order))
	rowGap, columnGap := "normal", "normal"
	if cs.RowGap != 0 {
		rowGap = px(cs.RowGap)
	}
	if cs.ColumnGap != 0 {
		columnGap = px(cs.ColumnGap)
	}
	put("row-gap", rowGap)
	put("column-gap", columnGap)
	put("gap", rowGap+" "+columnGap)

	listType := cs.ListStyleTypeRaw
	if listType == "" {
		listType = style.ListStyleTypeKeyword(cs.ListStyleType)
		if listType == "" || listType == "none" {
			listType = "disc"
		}
	}
	listPosition := rare.ListStylePosition
	if listPosition == "" {
		listPosition = "outside"
	}
	listImage := cs.ListStyleImage
	if listImage == "" {
		listImage = "none"
	} else if listImage != "none" {
		listImage = listStyleImageValue(cs)
	}
	var listStyleParts []string
	if listPosition != "outside" {
		listStyleParts = append(listStyleParts, listPosition)
	}
	if listImage != "none" {
		listStyleParts = append(listStyleParts, listImage)
	}
	if listType != "disc" {
		listStyleParts = append(listStyleParts, listType)
	}
	listStyle := strings.Join(listStyleParts, " ")
	if listStyle == "" {
		listStyle = "outside"
	}
	put("list-style-type", listType)
	put("list-style-position", listPosition)
	put("list-style-image", listImage)
	put("list-style", listStyle)

	put("background-image", backgroundImageValue(cs))
	put("background-repeat", backgroundRepeatValue(cs))
	put("background-attachment", defaultKeyword(cs.BackgroundAttachment, "scroll"))
	put("background-position", backgroundPositionValue(cs))
	put("background-position-x", backgroundPositionAxisValue(cs, 0))
	put("background-position-y", backgroundPositionAxisValue(cs, 1))
	put("background-size", backgroundSizeValue(cs))
	put("background-origin", backgroundBoxList(rare.BackgroundOriginRaw, style.BgBoxKeyword(cs.BackgroundOrigin), false))
	put("background-clip", backgroundBoxList(rare.BackgroundClipRaw, style.BgBoxKeyword(cs.BackgroundClip), true))
	blendModes := "normal"
	if len(cs.BackgroundBlendModes) > 0 {
		blendModes = strings.Join(cs.BackgroundBlendModes, ", ")
	}
	put("background-blend-mode", blendModes)
	put("background", cssColor(cs.BackgroundColor)+" "+backgroundImageValue(cs)+" "+backgroundRepeatValue(cs)+" "+
		defaultKeyword(cs.BackgroundAttachment, "scroll")+" "+backgroundPositionValue(cs)+" / "+backgroundSizeValue(cs))

	put("border-top-left-radius", borderCornerRadius(cs, 0))
	put("border-top-right-radius", borderCornerRadius(cs, 1))
	put("border-bottom-right-radius", borderCornerRadius(cs, 2))
	put("border-bottom-left-radius", borderCornerRadius(cs, 3))
	put("border-radius", borderRadiusShorthand(cs))
	put("outline-width", px(cs.OutlineWidth))
	put("outline-style", defaultKeyword(cs.OutlineStyle, "none"))
	put("outline-color", cssColor(cs.OutlineColor))
	put("outline-offset", px(cs.OutlineOffset))
	put("outline", px(cs.OutlineWidth)+" "+defaultKeyword(cs.OutlineStyle, "none")+" "+cssColor(cs.OutlineColor))
	bi := cs.BorderImageValue()
	put("border-image-source", borderImageSourceValue(bi, cs.Color, cs.FontSize, cs.LineHeight, cs.UsedColorScheme()))
	put("border-image-slice", borderImageSliceValue(bi))
	put("border-image-width", borderImageWidthValue(bi))
	put("border-image-outset", borderImageOutsetValue(bi))
	put("border-image-repeat", borderImageRepeatValue(bi))
	put("border-image", borderImageShorthandValue(bi, cs.Color, cs.FontSize, cs.LineHeight, cs.UsedColorScheme()))
	putAnimationAndTransitionValues(put, cs)
	put("box-shadow", boxShadowValue(cs))
	put("text-shadow", textShadowValue(cs.TextShadow))
	put("table-layout", defaultKeyword(cs.TableLayout, "auto"))
	put("caption-side", defaultKeyword(cs.CaptionSide, "top"))
	put("empty-cells", defaultKeyword(cs.EmptyCells, "show"))
	put("overlay", "none")
	if cs.BorderCollapse {
		put("border-collapse", "collapse")
	} else {
		put("border-collapse", "separate")
	}
	if cs.BorderSpacingH == cs.BorderSpacingV {
		put("border-spacing", px(cs.BorderSpacingH))
	} else {
		put("border-spacing", px(cs.BorderSpacingH)+" "+px(cs.BorderSpacingV))
	}
	put("grid-template-columns", defaultKeyword(cs.GridTemplateColumns, "none"))
	put("grid-template-rows", defaultKeyword(cs.GridTemplateRows, "none"))
	put("grid-template-areas", defaultKeyword(cs.GridTemplateAreas, "none"))
	put("grid-area", defaultKeyword(cs.GridArea, "auto / auto / auto / auto"))
	put("grid-column", defaultKeyword(cs.GridColumn, "auto"))
	put("grid-row", defaultKeyword(cs.GridRow, "auto"))
	put("object-fit", defaultKeyword(cs.ObjectFit, "fill"))
	put("writing-mode", defaultKeyword(cs.WritingMode, "horizontal-tb"))
	put("color-scheme", defaultKeyword(cs.ColorScheme, "normal"))
	put("text-transform", defaultKeyword(cs.TextTransform, "none"))
	put("text-indent", px(cs.TextIndent))
	put("letter-spacing", spacingValue(cs.LetterSpacing))
	put("word-spacing", spacingValue(cs.WordSpacing))
	put("vertical-align", defaultKeyword(cs.VerticalAlign, "baseline"))
	content := defaultKeyword(cs.ContentRaw, "normal")
	if strings.Contains(strings.ToLower(content), "light-dark(") {
		content = resolveLightDark(content, cs.UsedColorScheme())
		if strings.HasPrefix(strings.ToLower(content), "url(") {
			content = canonicalBackgroundImageURLs(content)
		}
	}
	put("content", content)
	put("isolation", defaultKeyword(rare.Isolation, "auto"))
	bb := defaultKeyword(rare.BreakBefore, "auto")
	ba := defaultKeyword(rare.BreakAfter, "auto")
	biVal := defaultKeyword(rare.BreakInside, "auto")
	out["break-before"] = bb
	out["break-after"] = ba
	out["break-inside"] = biVal
	out["-webkit-column-break-before"] = legacyColumnBreakValue(bb)
	out["-webkit-column-break-after"] = legacyColumnBreakValue(ba)
	out["-webkit-column-break-inside"] = legacyColumnBreakInsideValue(biVal)
	out["page-break-before"] = legacyPageBreakValue(bb)
	out["page-break-after"] = legacyPageBreakValue(ba)
	out["page-break-inside"] = legacyPageBreakInsideValue(biVal)
	put("will-change", defaultKeyword(cs.WillChange, "auto"))
	put("transform", computedTransformValue(cs, boxW, boxH))
	if hasBox {
		ox, oy := cs.TransformOrigin.ResolveOrigin(boxW, boxH)
		put("transform-origin", px(ox)+" "+px(oy))
	} else {
		put("transform-origin", "50% 50%")
	}
	if cs.Rare != nil {
		put("backface-visibility", defaultKeyword(cs.Rare.BackfaceVisibility, "visible"))
		put("transform-style", defaultKeyword(cs.Rare.TransformStyle, "flat"))
		put("perspective", defaultKeyword(cs.Rare.Perspective, "none"))
		if cs.Rare.PerspectiveOrigin != nil && hasBox {
			ox, oy := cs.Rare.PerspectiveOrigin.ResolveOrigin(boxW, boxH)
			put("perspective-origin", px(ox)+" "+px(oy))
		} else if hasBox {
			put("perspective-origin", px(boxW*0.5)+" "+px(boxH*0.5))
		} else {
			put("perspective-origin", "50% 50%")
		}
		put("scale", defaultKeyword(cs.Rare.Scale, "none"))
		put("rotate", defaultKeyword(cs.Rare.Rotate, "none"))
		put("translate", defaultKeyword(cs.Rare.Translate, "none"))
	} else {
		put("backface-visibility", "visible")
		put("transform-style", "flat")
		put("perspective", "none")
		if hasBox {
			put("perspective-origin", px(boxW*0.5)+" "+px(boxH*0.5))
		} else {
			put("perspective-origin", "50% 50%")
		}
		put("scale", "none")
		put("rotate", "none")
		put("translate", "none")
	}
	put("counter-reset", counterRawValue(rare.CounterResetRaw, 0, cs.CounterReset))
	put("counter-set", counterRawValue(rare.CounterSetRaw, 0, cs.CounterSet))
	put("counter-increment", counterRawValue(rare.CounterIncrementRaw, 1, cs.CounterIncrement))

	put("font-variant-caps", fontInitial(rare.FontVariantCaps, "normal"))
	put("font-variant-ligatures", fontInitial(rare.FontVariantLigatures, "normal"))
	put("font-variant-east-asian", fontInitial(rare.FontVariantEastAsian, "normal"))
	put("font-variant-alternates", fontInitial(rare.FontVariantAlternates, "normal"))
	put("font-variant-position", fontInitial(rare.FontVariantPosition, "normal"))
	put("font-variant-emoji", fontInitial(rare.FontVariantEmoji, "normal"))
	put("font-variant-numeric", fontInitial(cs.FontVariantNumeric, "normal"))
	put("font-variant", fontVariantValue(cs))
	put("font-feature-settings", fontSettingsValue(rare.FontFeatureSettings, false))
	put("font-variation-settings", fontSettingsValue(rare.FontVariationSettings, true))
	put("font-kerning", fontInitial(rare.FontKerning, "auto"))
	put("font-optical-sizing", fontInitial(rare.FontOpticalSizing, "auto"))
	put("font-size-adjust", computedFontSizeAdjustValue(fontInitial(rare.FontSizeAdjust, "none"), cs.FontSize, style.FontSizeAdjustMetrics{}))
	put("font-synthesis", fontInitial(rare.FontSynthesis, "weight style small-caps position"))
	put("font-synthesis-weight", fontInitial(rare.FontSynthesisWeight, "auto"))
	put("font-synthesis-style", fontInitial(rare.FontSynthesisStyle, "auto"))
	put("font-synthesis-small-caps", fontInitial(rare.FontSynthesisSmallCaps, "auto"))
	put("font-synthesis-position", fontInitial(rare.FontSynthesisPosition, "auto"))
	fontWidth := canonicalFontWidthComputed(rare.FontWidth)
	put("font-width", fontWidth)
	_ = cs.FontStretchSpecified
	put("font-palette", computedFontPalette(cs.FontPalette))
	put("math-style", defaultKeyword(rare.MathStyle, "normal"))
	put("math-depth", strconv.Itoa(rare.MathDepth))
	put("font-language-override", canonicalLanguageOverride(fontInitial(rare.FontLanguageOverride, "normal")))

	for name, value := range cs.Custom {
		put(name, value)
	}
	return out
}

func legacyColumnBreakValue(v string) string {
	switch v {
	case "auto":
		return "auto"
	case "avoid", "avoid-column":
		return "avoid"
	case "column":
		return "always"
	default:
		return ""
	}
}

func legacyColumnBreakInsideValue(v string) string {
	switch v {
	case "auto":
		return "auto"
	case "avoid", "avoid-column":
		return "avoid"
	default:
		return ""
	}
}

func legacyPageBreakValue(v string) string {
	switch v {
	case "auto", "avoid", "left", "right":
		return v
	case "page":
		return "always"
	default:
		return ""
	}
}

func legacyPageBreakInsideValue(v string) string {
	switch v {
	case "auto":
		return "auto"
	case "avoid", "avoid-page":
		return "avoid"
	default:
		return ""
	}
}
