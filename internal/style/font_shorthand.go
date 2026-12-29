package style

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/frame"
)

type fontGroup struct {
	Size      float32
	Family    frame.FontFamily
	Custom    string
	Weight    FontWeight
	Style     FontStyle
	Line      float32
	LineRatio float32
	LineEm    float32
}

func readFontGroup(cs *ComputedStyle) fontGroup {
	return fontGroup{Size: cs.FontSize, Family: cs.FontFamily, Custom: cs.CustomFamily,
		Weight: cs.FontWeight, Style: cs.FontStyle, Line: cs.LineHeight,
		LineRatio: cs.LineHeightRatio, LineEm: cs.LineHeightEm}
}
func (cs *ComputedStyle) writeFontGroup(g fontGroup) {
	cs.FontSize, cs.FontFamily, cs.CustomFamily = g.Size, g.Family, g.Custom
	cs.FontWeight, cs.FontStyle = g.Weight, g.Style
	cs.LineHeight, cs.LineHeightRatio, cs.LineHeightEm = g.Line, g.LineRatio, g.LineEm
}
func fontGroupInitial() fontGroup {
	d := DefaultStyle()
	return readFontGroup(&d)
}
func parseFontShorthand(cs *ComputedStyle, v string, parentFontSize, rootFontSize float32, fonts *CustomFonts) (uint8, bool) {
	rawParts := strings.Fields(v)
	if kw, wide := cssWideKeyword(rawParts); wide {
		if kw == "initial" {
			cs.writeFontGroup(fontGroupInitial())
			resetFontLonghands(cs)
			return firstLineFontShorthandMask, true
		}
		cs.writeFontGroup(cs.inheritedFont)
		return 0, true
	}
	canonical, ok := css.FontShorthandValue(v)
	if !ok {
		return 0, false
	}
	switch strings.ToLower(canonical) {
	case "caption", "icon", "menu", "message-box", "small-caption", "status-bar":
		cs.FontStyle = FontStyleNormal
		cs.FontStyleRaw = "normal"
		cs.FontWeight = WeightNormal
		rare := cs.ensureRare()
		rare.FontStretch = "normal"
		rare.FontWidth = "normal"
		cs.FontStretchSpecified = false
		cs.LineHeight, cs.LineHeightRatio, cs.LineHeightEm = -1, 0, 0
		resetFontLonghands(cs)
		cs.FontSize = 13
		cs.FontFamily, cs.CustomFamily = parseFontFamily("sans-serif", fonts)
		cs.FontFamilyRaw = "sans-serif"
		cs.fontFallbacks = "sans-serif"
		cs.fontFallbacksReady = true
		return firstLineFontShorthandMask, true
	}
	parts := css.SplitFontTokens(canonical)
	sizeIdx := -1
	for i, p := range parts {
		if isFontShorthandSize(p) {
			sizeIdx = i
			break
		}
	}
	if sizeIdx < 0 {
		return 0, false
	}
	cs.FontStyle = FontStyleNormal
	cs.FontStyleRaw = "normal"
	parentWeight := cs.FontWeight
	cs.FontWeight = WeightNormal
	rare := cs.ensureRare()
	rare.FontStretch = "normal"
	rare.FontWidth = "normal"
	cs.FontStretchSpecified = false
	cs.LineHeight, cs.LineHeightRatio, cs.LineHeightEm = -1, 0, 0
	resetFontLonghands(cs)
	for i := 0; i < sizeIdx; i++ {
		p := parts[i]
		switch strings.ToLower(p) {
		case "italic", "oblique":
			raw := p
			if strings.EqualFold(p, "oblique") && i+1 < sizeIdx {
				if _, ok := css.FontStyleValue("oblique "+parts[i+1], false, false); ok {
					i++
					raw += " " + parts[i]
				}
			}
			if canonical, ok := css.FontStyleValue(raw, false, false); ok {
				cs.FontStyleRaw = canonical
				if strings.HasPrefix(canonical, "oblique") {
					cs.FontStyle = FontStyleOblique
				} else if canonical == "italic" {
					cs.FontStyle = FontStyleItalic
				}
			}
		case "small-caps":
			rare.FontVariant = "small-caps"
		case "bold":
			cs.FontWeight = WeightBold
		case "bolder":
			cs.FontWeight = relativeFontWeight(parentWeight, true)
		case "lighter":
			cs.FontWeight = relativeFontWeight(parentWeight, false)
		default:
			if canonical, ok := css.FontWeightValue(p, false, false); ok {
				if strings.HasPrefix(canonical, "calc(") {
					if v, ok := css.EvalCalc(canonical, 16, 0, 0); ok {
						if v < 1 {
							v = 1
						}
						if v > 1000 {
							v = 1000
						}
						cs.FontWeight = FontWeight(v)
					}
				} else {
					cs.FontWeight = parseFontWeight(canonical)
				}
			} else if stretch, ok := css.FontStretchValue(p, false, false); ok {
				rare.FontStretch = stretch
				rare.FontWidth = stretch
				cs.FontStretchSpecified = true
			}
		}
	}
	sizeTok, line := parts[sizeIdx], ""
	if j := strings.Index(sizeTok, "/"); j >= 0 {
		sizeTok, line = sizeTok[:j], sizeTok[j+1:]
	}
	if line == "" && sizeIdx+2 < len(parts) && parts[sizeIdx+1] == "/" {
		line = parts[sizeIdx+2]
		sizeIdx += 2
	}
	sizeValue := css.ParseValue(sizeTok)
	if !acceptedFirstLineFontSize(sizeValue) {
		return 0, false
	}
	cs.FontSize = clampFontSize(resolveFontSize(sizeValue, parentFontSize, rootFontSize))
	if line != "" {
		parsed := css.ParseValue(line)
		if !acceptedFirstLineLineHeight(parsed) {
			return 0, false
		}
		lh := resolveLineHeight(parsed, cs.FontSize)
		if lh <= 0 {
			lh = -2
		}
		cs.LineHeight = lh
		cs.LineHeightRatio = lineHeightRatio(parsed)
		cs.LineHeightEm = lineHeightEm(parsed)
	} else {
		cs.LineHeight, cs.LineHeightRatio, cs.LineHeightEm = -1, 0, 0
	}
	fam := strings.TrimSpace(strings.Join(parts[sizeIdx+1:], " "))
	if fam == "" {
		return 0, false
	}
	cs.FontFamily, cs.CustomFamily = parseFontFamily(fam, fonts)
	cs.FontFamilyRaw = fam
	cs.fontFallbacks = fontSlotFallbacks(fam)
	cs.fontFallbacksReady = true
	return firstLineFontShorthandMask, true
}
func resetFontLonghands(cs *ComputedStyle) {
	rare := cs.ensureRare()
	rare.FontVariant = ""
	rare.FontVariantCaps = ""
	rare.FontVariantLigatures = ""
	rare.FontVariantEastAsian = ""
	rare.FontVariantAlternates = ""
	rare.FontVariantPosition = ""
	rare.FontVariantEmoji = ""
	rare.FontFeatureSettings = ""
	rare.FontVariationSettings = ""
	rare.FontKerning = ""
	rare.FontOpticalSizing = ""
	rare.FontSizeAdjust = ""
	rare.FontLanguageOverride = ""
	cs.FontVariantNumeric = ""
}
func isFontShorthandSize(tok string) bool {
	if j := strings.Index(tok, "/"); j >= 0 {
		tok = tok[:j]
	}
	return css.IsFontSizeValue(tok)
}
