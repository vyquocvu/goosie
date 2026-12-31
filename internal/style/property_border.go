package style

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func applyMarginBorderProperty(cs *ComputedStyle, prop, value string, parsed css.Value, parentFontSize float32, fonts *CustomFonts, author bool) bool {
	switch prop {
	case "margin":
		if kw, ok := cssWideKeywordValue(parsed); ok {
			if kw == "inherit" {
				cs.writeMarginGroup(cs.inheritedMargin)
			} else {
				cs.writeMarginGroup(marginGroup{})
			}
			break
		}
		if hasMixedCSSWideKeyword(parsed) {
			break
		}
		t, r, b, l, tAuto, rAuto, bAuto, lAuto := parseMarginShorthand(value, cs.FontSize, cs.rootFontSize)
		cs.MarginTop = t
		cs.MarginRight = r
		cs.MarginBottom = b
		cs.MarginLeft = l
		cs.MarginTopAuto = tAuto
		cs.MarginRightAuto = rAuto
		cs.MarginBottomAuto = bAuto
		cs.MarginLeftAuto = lAuto
	case "margin-top":
		cs.MarginTopAuto = valueIsAuto(parsed)
		cs.MarginTop = resolveMarginLengthEm(parsed, MarginAuto, cs.FontSize, cs.rootFontSize)
	case "margin-right":
		cs.MarginRightAuto = valueIsAuto(parsed)
		cs.MarginRight = resolveMarginLengthEm(parsed, MarginAuto, cs.FontSize, cs.rootFontSize)
	case "margin-bottom":
		cs.MarginBottomAuto = valueIsAuto(parsed)
		cs.MarginBottom = resolveMarginLengthEm(parsed, MarginAuto, cs.FontSize, cs.rootFontSize)
	case "margin-left":
		cs.MarginLeftAuto = valueIsAuto(parsed)
		cs.MarginLeft = resolveMarginLengthEm(parsed, MarginAuto, cs.FontSize, cs.rootFontSize)

	case "padding":
		if kw, ok := cssWideKeywordValue(parsed); ok {
			if kw == "inherit" {
				cs.writePaddingGroup(cs.inheritedPadding)
			} else {
				cs.writePaddingGroup(paddingGroup{})
			}
			break
		}
		if hasMixedCSSWideKeyword(parsed) {
			break
		}
		t, r, b, l := parsePaddingShorthand(value, cs.FontSize, cs.rootFontSize)
		cs.PaddingTop = t
		cs.PaddingRight = r
		cs.PaddingBottom = b
		cs.PaddingLeft = l
	case "padding-top":
		cs.PaddingTop = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "padding-right":
		cs.PaddingRight = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "padding-bottom":
		cs.PaddingBottom = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "padding-left":
		cs.PaddingLeft = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)

	case "margin-block":
		a, b := logicalMarginPair(value, MarginAuto, cs.FontSize, cs.rootFontSize)
		aAuto, bAuto := logicalMarginAutos(value)
		cs.setMarginSide(borderBlockStartSide(cs), a, aAuto)
		cs.setMarginSide(borderBlockEndSide(cs), b, bAuto)
	case "margin-inline":
		a, b := logicalMarginPair(value, MarginAuto, cs.FontSize, cs.rootFontSize)
		aAuto, bAuto := logicalMarginAutos(value)
		cs.setMarginSide(borderInlineStartSide(cs), a, aAuto)
		cs.setMarginSide(borderInlineEndSide(cs), b, bAuto)
	case "margin-block-start":
		cs.setMarginSide(borderBlockStartSide(cs), resolveMarginLengthEm(parsed, MarginAuto, cs.FontSize, cs.rootFontSize), valueIsAuto(parsed))
	case "margin-block-end":
		cs.setMarginSide(borderBlockEndSide(cs), resolveMarginLengthEm(parsed, MarginAuto, cs.FontSize, cs.rootFontSize), valueIsAuto(parsed))
	case "margin-inline-start":
		cs.setMarginSide(borderInlineStartSide(cs), resolveMarginLengthEm(parsed, MarginAuto, cs.FontSize, cs.rootFontSize), valueIsAuto(parsed))
	case "margin-inline-end":
		cs.setMarginSide(borderInlineEndSide(cs), resolveMarginLengthEm(parsed, MarginAuto, cs.FontSize, cs.rootFontSize), valueIsAuto(parsed))
	case "padding-block":
		a, b := logicalPair(value, 0, cs.FontSize, cs.rootFontSize)
		cs.PaddingTop, cs.PaddingBottom = a, b
	case "padding-inline":
		a, b := logicalPair(value, 0, cs.FontSize, cs.rootFontSize)
		cs.PaddingLeft, cs.PaddingRight = a, b
	case "padding-block-start":
		cs.PaddingTop = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "padding-block-end":
		cs.PaddingBottom = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "padding-inline-start":
		if cs.Direction == "rtl" {
			cs.PaddingRight = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		} else {
			cs.PaddingLeft = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		}
	case "padding-inline-end":
		if cs.Direction == "rtl" {
			cs.PaddingLeft = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		} else {
			cs.PaddingRight = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		}

	case "border-inline":
		w, s, c := parseBorderShorthand(value)
		cs.BorderLeftWidth, cs.BorderRightWidth = w, w
		cs.BorderLeftStyle, cs.BorderRightStyle = s, s
		cs.BorderLeftColor, cs.BorderRightColor = c, c
	case "border-block":
		w, s, c := parseBorderShorthand(value)
		cs.BorderTopWidth, cs.BorderBottomWidth = w, w
		cs.BorderTopStyle, cs.BorderBottomStyle = s, s
		cs.BorderTopColor, cs.BorderBottomColor = c, c
	case "border-inline-start":
		w, s, c := parseBorderShorthand(value)
		if cs.Direction == "rtl" {
			cs.BorderRightWidth, cs.BorderRightStyle, cs.BorderRightColor = w, s, c
		} else {
			cs.BorderLeftWidth, cs.BorderLeftStyle, cs.BorderLeftColor = w, s, c
		}
	case "border-inline-end":
		w, s, c := parseBorderShorthand(value)
		if cs.Direction == "rtl" {
			cs.BorderLeftWidth, cs.BorderLeftStyle, cs.BorderLeftColor = w, s, c
		} else {
			cs.BorderRightWidth, cs.BorderRightStyle, cs.BorderRightColor = w, s, c
		}
	case "border-block-start":
		w, s, c := parseBorderShorthand(value)
		cs.BorderTopWidth, cs.BorderTopStyle, cs.BorderTopColor = w, s, c
	case "border-block-end":
		w, s, c := parseBorderShorthand(value)
		cs.BorderBottomWidth, cs.BorderBottomStyle, cs.BorderBottomColor = w, s, c
	case "border-inline-width":
		w := resolveLength(parsed, 0)
		cs.BorderLeftWidth, cs.BorderRightWidth = w, w
	case "border-block-width":
		w := resolveLength(parsed, 0)
		cs.BorderTopWidth, cs.BorderBottomWidth = w, w
	case "border-inline-start-width":
		w := resolveLength(parsed, 0)
		if cs.Direction == "rtl" {
			cs.BorderRightWidth = w
		} else {
			cs.BorderLeftWidth = w
		}
	case "border-inline-end-width":
		w := resolveLength(parsed, 0)
		if cs.Direction == "rtl" {
			cs.BorderLeftWidth = w
		} else {
			cs.BorderRightWidth = w
		}
	case "border-block-start-width":
		cs.BorderTopWidth = resolveLength(parsed, 0)
	case "border-block-end-width":
		cs.BorderBottomWidth = resolveLength(parsed, 0)
	case "border-inline-style":
		cs.BorderLeftStyle, cs.BorderRightStyle = value, value
	case "border-block-style":
		cs.BorderTopStyle, cs.BorderBottomStyle = value, value
	case "border-inline-start-style":
		if cs.Direction == "rtl" {
			cs.BorderRightStyle = value
		} else {
			cs.BorderLeftStyle = value
		}
	case "border-inline-end-style":
		if cs.Direction == "rtl" {
			cs.BorderLeftStyle = value
		} else {
			cs.BorderRightStyle = value
		}
	case "border-block-start-style":
		cs.BorderTopStyle = value
	case "border-block-end-style":
		cs.BorderBottomStyle = value
	case "border-inline-color":
		clr := parseColorValueWithScheme(value, cs.scheme())
		cs.BorderLeftColor, cs.BorderRightColor = clr, clr
	case "border-block-color":
		clr := parseColorValueWithScheme(value, cs.scheme())
		cs.BorderTopColor, cs.BorderBottomColor = clr, clr
	case "border-inline-start-color":
		clr := parseColorValueWithScheme(value, cs.scheme())
		if cs.Direction == "rtl" {
			cs.BorderRightColor = clr
		} else {
			cs.BorderLeftColor = clr
		}
	case "border-inline-end-color":
		clr := parseColorValueWithScheme(value, cs.scheme())
		if cs.Direction == "rtl" {
			cs.BorderLeftColor = clr
		} else {
			cs.BorderRightColor = clr
		}
	case "border-block-start-color":
		cs.BorderTopColor = parseColorValueWithScheme(value, cs.scheme())
	case "border-block-end-color":
		cs.BorderBottomColor = parseColorValueWithScheme(value, cs.scheme())

	case "border":
		w, s, c := parseBorderShorthand(value)
		cs.BorderTopWidth = w
		cs.BorderRightWidth = w
		cs.BorderBottomWidth = w
		cs.BorderLeftWidth = w
		cs.BorderTopStyle = s
		cs.BorderRightStyle = s
		cs.BorderBottomStyle = s
		cs.BorderLeftStyle = s
		cs.BorderTopColor = c
		cs.BorderRightColor = c
		cs.BorderBottomColor = c
		cs.BorderLeftColor = c
	case "outline":
		w, s, c := parseBorderShorthand(value)
		cs.OutlineWidth = w
		cs.OutlineStyle = s
		cs.OutlineColor = c
		cs.OutlineColorCurrent = false
		for _, tok := range strings.Fields(strings.ToLower(value)) {
			if tok == "currentcolor" {
				cs.OutlineColor = cs.Color
				cs.OutlineColorCurrent = true
				break
			}
		}
	case "outline-width":
		cs.OutlineWidth = resolveLength(parsed, 0)
	case "outline-style":
		cs.OutlineStyle = strings.ToLower(value)
	case "outline-color":
		if isCurrentColor(value) {
			cs.OutlineColor = cs.Color
			cs.OutlineColorCurrent = true
		} else {
			cs.OutlineColor = parseColorValueWithScheme(value, cs.scheme())
			cs.OutlineColorCurrent = false
		}
	case "outline-offset":
		cs.OutlineOffset = resolveLength(parsed, 0)
	case "border-width":
		t, r, b, l := parseBorderWidthShorthand(value, cs.FontSize)
		cs.BorderTopWidth = t
		cs.BorderRightWidth = r
		cs.BorderBottomWidth = b
		cs.BorderLeftWidth = l
	case "border-top-width":
		cs.BorderTopWidth = borderWidthLength(parsed, cs.FontSize)
	case "border-right-width":
		cs.BorderRightWidth = borderWidthLength(parsed, cs.FontSize)
	case "border-bottom-width":
		cs.BorderBottomWidth = borderWidthLength(parsed, cs.FontSize)
	case "border-left-width":
		cs.BorderLeftWidth = borderWidthLength(parsed, cs.FontSize)
	case "border-style":
		t, r, b, l := parseBorderStyles(value)
		cs.BorderTopStyle = t
		cs.BorderRightStyle = r
		cs.BorderBottomStyle = b
		cs.BorderLeftStyle = l
	case "border-top-style":
		cs.BorderTopStyle = value
	case "border-right-style":
		cs.BorderRightStyle = value
	case "border-bottom-style":
		cs.BorderBottomStyle = value
	case "border-left-style":
		cs.BorderLeftStyle = value
	case "border-color":
		colors := parseBorderColorsWithScheme(value, cs.scheme())
		cs.BorderTopColor = colors[0]
		cs.BorderRightColor = colors[1]
		cs.BorderBottomColor = colors[2]
		cs.BorderLeftColor = colors[3]
	case "border-top-color":
		cs.BorderTopColor = parseColorValueWithScheme(value, cs.scheme())
	case "border-right-color":
		cs.BorderRightColor = parseColorValueWithScheme(value, cs.scheme())
	case "border-bottom-color":
		cs.BorderBottomColor = parseColorValueWithScheme(value, cs.scheme())
	case "border-left-color":
		cs.BorderLeftColor = parseColorValueWithScheme(value, cs.scheme())
	case "border-top":
		w, s, c := parseBorderShorthand(value)
		cs.BorderTopWidth = w
		cs.BorderTopStyle = s
		cs.BorderTopColor = c
	case "border-right":
		w, s, c := parseBorderShorthand(value)
		cs.BorderRightWidth = w
		cs.BorderRightStyle = s
		cs.BorderRightColor = c
	case "border-bottom":
		w, s, c := parseBorderShorthand(value)
		cs.BorderBottomWidth = w
		cs.BorderBottomStyle = s
		cs.BorderBottomColor = c
	case "border-left":
		w, s, c := parseBorderShorthand(value)
		cs.BorderLeftWidth = w
		cs.BorderLeftStyle = s
		cs.BorderLeftColor = c
	case "border-radius", "-webkit-border-radius":
		parseBorderRadius(cs, value)
	case "border-top-left-radius", "-webkit-border-top-left-radius":
		parseCornerRadius(cs, &cs.BorderRadius[0], &cs.BorderRadiusPct[0], value)
	case "border-top-right-radius", "-webkit-border-top-right-radius":
		parseCornerRadius(cs, &cs.BorderRadius[1], &cs.BorderRadiusPct[1], value)
	case "border-bottom-right-radius", "-webkit-border-bottom-right-radius":
		parseCornerRadius(cs, &cs.BorderRadius[2], &cs.BorderRadiusPct[2], value)
	case "border-bottom-left-radius", "-webkit-border-bottom-left-radius":
		parseCornerRadius(cs, &cs.BorderRadius[3], &cs.BorderRadiusPct[3], value)
	case "border-start-start-radius":
		if cs.Direction == "rtl" {
			parseCornerRadius(cs, &cs.BorderRadius[1], &cs.BorderRadiusPct[1], value)
		} else {
			parseCornerRadius(cs, &cs.BorderRadius[0], &cs.BorderRadiusPct[0], value)
		}
	case "border-start-end-radius":
		if cs.Direction == "rtl" {
			parseCornerRadius(cs, &cs.BorderRadius[0], &cs.BorderRadiusPct[0], value)
		} else {
			parseCornerRadius(cs, &cs.BorderRadius[1], &cs.BorderRadiusPct[1], value)
		}
	case "border-end-start-radius":
		if cs.Direction == "rtl" {
			parseCornerRadius(cs, &cs.BorderRadius[2], &cs.BorderRadiusPct[2], value)
		} else {
			parseCornerRadius(cs, &cs.BorderRadius[3], &cs.BorderRadiusPct[3], value)
		}
	case "border-end-end-radius":
		if cs.Direction == "rtl" {
			parseCornerRadius(cs, &cs.BorderRadius[3], &cs.BorderRadiusPct[3], value)
		} else {
			parseCornerRadius(cs, &cs.BorderRadius[2], &cs.BorderRadiusPct[2], value)
		}
	case "border-image-source", "border-image-slice", "border-image-width", "border-image-outset", "border-image-repeat", "border-image":
		cs.applyBorderImageDeclaration(prop, value)
	default:
		return false
	}
	return true
}
