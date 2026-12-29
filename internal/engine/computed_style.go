package engine

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/paint"
	"github.com/vyquocvu/goosie/internal/style"
)

func (s *Session) staticScrollSnapType(n *dom.Node) (string, bool) {
	if s == nil || n == nil || n.Doc != s.Doc {
		return "", false
	}
	s.opMu.Lock()
	cs := s.Styles[n.ID]
	s.opMu.Unlock()
	if cs == nil {
		return "", false
	}
	return scrollSnapTypeValue(cs), true
}

func (s *Session) staticComputedStyleValues(n *dom.Node) map[string]string {
	if s == nil || n == nil || n.Doc != s.Doc {
		return nil
	}
	s.opMu.Lock()
	cs := s.Styles[n.ID]
	s.opMu.Unlock()
	if cs == nil {
		return nil
	}
	return styleValuesFrom(cs, 0, 0, false)
}

func (s *Session) specifiedFontVariationSettings(n *dom.Node) string {
	if s == nil || n == nil || n.Doc != s.Doc {
		return ""
	}
	s.refreshStylesForCSSOMRead()
	s.opMu.Lock()
	cs := s.Styles[n.ID]
	s.opMu.Unlock()
	if cs == nil || cs.Rare == nil {
		return ""
	}
	raw := strings.TrimSpace(cs.Rare.FontVariationSettings)
	if raw == "" || !strings.Contains(raw, "(") {
		return ""
	}
	return canonicalFontSettingsSpecified(raw, true)
}

func (s *Session) computedStyleOnlyValues(n *dom.Node) map[string]string {
	if s == nil || n == nil {
		return nil
	}
	if n.Doc != s.Doc {
		return s.computedStyleValues(n)
	}
	s.refreshStylesForCSSOMRead()
	s.opMu.Lock()
	cs := s.Styles[n.ID]
	s.opMu.Unlock()
	if cs == nil {
		return nil
	}
	now := time.Now()
	s.syncNodeAnimations(n.ID, cs, now)
	if s.Animations != nil && s.Animations.HasUnpinnedNode(n.ID) {
		s.Animations.PinUnpinned(now)
		s.Animations.Update(now)
	}
	if display, applied := s.inFlightStyle(n.ID, cs, now); applied {
		cs = display
	}
	return styleValuesFrom(cs, 0, 0, false)
}

func (s *Session) computedStyleValues(n *dom.Node) map[string]string {
	if s == nil || n == nil {
		return nil
	}
	var cs *style.ComputedStyle
	var boxW, boxH float32
	var usedMargins [4]float32
	hasBox := false
	if n.Doc == s.Doc {
		s.opMu.Lock()
		layoutPending := s.Arena != nil && s.layoutDirty.Load()
		s.opMu.Unlock()
		if layoutPending && n.IsConnected() {
			s.refreshLayoutForCSSOMRead()
		} else {
			s.refreshStylesForCSSOMRead()
		}
		s.opMu.Lock()
		cs = s.Styles[n.ID]
		if s.Arena != nil && cs != nil {
			if id, ok := s.Arena.ForNode(n.ID); ok {
				if o := s.Arena.Get(id); o != nil {
					boxW, boxH, hasBox = o.W, o.H, true
					usedMargins = [4]float32{o.MarginTop, o.MarginRight, o.MarginBottom, o.MarginLeft}
				}
			}
		}
		s.opMu.Unlock()
	} else if n.Doc != nil {
		sheets, err := s.collectSheets(n.Doc, nil)
		if err != nil {
			return nil
		}
		cs = style.NewResolver(sheets).ResolveViewport(n.Doc, s.styleViewport(), s.customFonts)[n.ID]
	}
	if cs == nil {
		return nil
	}
	now := time.Now()
	s.syncNodeAnimations(n.ID, cs, now)
	if s.Animations != nil && s.Animations.HasUnpinnedNode(n.ID) {
		s.Animations.PinUnpinned(now)
		s.Animations.Update(now)
	}
	if display, applied := s.inFlightStyle(n.ID, cs, now); applied {
		cs = display
		if hasBox && s.inFlightSize(n.ID) {
			hasBox = false
		}
	}
	values := styleValuesFrom(cs, boxW, boxH, hasBox)
	if !hasBox && cs.Width <= -9000 {
		s.opMu.Lock()
		base := style.ContainingBlockWidth(n, s.Styles, s.styleViewport())
		s.opMu.Unlock()
		values["width"] = px((-10000 - cs.Width) * base / 100)
	}
	captionInVerticalTable := false
	var captionTableHeight float32 = -1
	if cs.Display == style.DisplayTableCaption && n.Parent != nil {
		s.opMu.Lock()
		ps := s.Styles[n.Parent.ID]
		if ps != nil {
			switch ps.WritingMode {
			case "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr":
				captionInVerticalTable = true
			}
		}
		if captionInVerticalTable && ps != nil && ps.Height >= 0 {
			captionTableHeight = ps.Height
		}
		s.opMu.Unlock()
	}
	if hasBox && (cs.Position == style.PositionAbsolute || cs.Position == style.PositionFixed || captionInVerticalTable) {
		for i, prop := range []string{"margin-top", "margin-right", "margin-bottom", "margin-left"} {
			if values[prop] == "auto" || (captionInVerticalTable && strings.HasSuffix(values[prop], "%")) {
				values[prop] = px(usedMargins[i])
			}
		}
	}
	if !hasBox && captionInVerticalTable && captionTableHeight >= 0 {
		decode := func(v float32) float32 {
			if v < -9000 {
				return (-10000 - v) * captionTableHeight / 100
			}
			if v == style.MarginAuto {
				return 0
			}
			return v
		}
		ubw := cs.UsedBorderWidths()
		captionH := decode(cs.Height) + decode(cs.PaddingTop) + decode(cs.PaddingBottom) + ubw[0] + ubw[2]
		mTop, mRight, mBottom, mLeft := decode(cs.MarginTop), decode(cs.MarginRight), decode(cs.MarginBottom), decode(cs.MarginLeft)
		if cs.MarginLeftAuto {
			mLeft = 0
		}
		if cs.MarginRightAuto {
			mRight = 0
		}
		if cs.MarginTopAuto || cs.MarginBottomAuto {
			free := captionTableHeight - captionH - mTop - mBottom
			if free < 0 {
				free = 0
			}
			switch {
			case cs.MarginTopAuto && cs.MarginBottomAuto:
				mTop = free / 2
				mBottom = free / 2
			case cs.MarginTopAuto:
				mTop = free
			default:
				mBottom = free
			}
		}
		values["margin-top"] = px(mTop)
		values["margin-right"] = px(mRight)
		values["margin-bottom"] = px(mBottom)
		values["margin-left"] = px(mLeft)
	}
	if cs.Rare != nil && strings.Contains(strings.ToLower(cs.Rare.FontSizeAdjust), "from-font") && cs.CustomFontIdx != 0 && s.customFonts != nil {
		if metrics, ok := s.customFonts.SizeAdjustMetricsFor(cs.CustomFontIdx); ok {
			values["font-size-adjust"] = computedFontSizeAdjustValue(cs.Rare.FontSizeAdjust, cs.FontSize, metrics)
		}
	}
	if cs.FontStretchSpecified || strings.Contains(strings.ToLower(n.GetAttribute("style")), "font-width") {
		fs := ""
		if cs.Rare != nil {
			fs = cs.Rare.FontStretch
		}
		values["font-stretch"] = canonicalFontWidthComputed(fs)
	}
	if n.Data == "dialog" && n.IsModal && values["position"] == "sticky" {
		values["position"] = "absolute"
	}
	if s.Doc != nil {
		base := s.Doc.FinalURL
		if base == "" {
			base = s.documentURL
		}
		if base != "" {
			for _, prop := range []string{"background-image", "list-style-image", "border-image-source", "content", "background"} {
				if v := values[prop]; strings.Contains(strings.ToLower(v), "url(") {
					if resolved := resolveComputedCSSURLs(v, base); resolved != v {
						values[prop] = resolved
					}
				}
			}
		}
	}
	if s.withinDisplayNone(n) {
		if values["min-width"] == "auto" {
			values["min-width"] = "0px"
		}
		if values["min-height"] == "auto" {
			values["min-height"] = "0px"
		}
	}
	if cs.Position == style.PositionSticky {
		s.resolveStickyInsetUsedValues(n, cs, values)
	}
	return values
}

func (s *Session) computedStyleMapValues(n *dom.Node) map[string]string {
	if s == nil || n == nil || n.Doc != s.Doc {
		return nil
	}
	s.opMu.Lock()
	cs := s.Styles[n.ID]
	s.opMu.Unlock()
	if cs == nil {
		return nil
	}
	var overrides map[string]string
	put := func(prop, value string) {
		if overrides == nil {
			overrides = map[string]string{}
		}
		overrides[prop] = value
	}
	scheme := cs.UsedColorScheme()
	if relative, ok := computedRelativeCurrentColorValue(cs.BackgroundColorRaw, scheme); ok {
		put("background-color", relative)
	}
	if relative, ok := computedRelativeCurrentColorValue(cs.ColorRaw, scheme); ok {
		put("color", relative)
	}
	return overrides
}

func computedRelativeCurrentColorValue(value, colorScheme string) (string, bool) {
	if !strings.Contains(strings.ToLower(value), "currentcolor") {
		return "", false
	}
	resolved := strings.TrimSpace(resolveLightDark(value, colorScheme))
	lower := strings.ToLower(resolved)
	open := strings.IndexByte(lower, '(')
	if open < 1 || !strings.HasSuffix(lower, ")") {
		return "", false
	}
	inner := strings.TrimSpace(lower[open+1 : len(lower)-1])
	if !strings.HasPrefix(inner, "from ") && !strings.HasPrefix(inner, "from\t") {
		return "", false
	}
	rest := strings.TrimSpace(inner[4:])
	depth := 0
	originEnd := -1
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ' ', '\t', '\n', '\r':
			if depth == 0 {
				originEnd = i
			}
		}
		if originEnd >= 0 {
			break
		}
	}
	if originEnd < 0 || strings.TrimSpace(rest[:originEnd]) != "currentcolor" {
		return "", false
	}
	out := strings.ReplaceAll(lower, "sibling-index()", "1")
	out = strings.ReplaceAll(out, "sibling-count()", "1")
	return out, true
}

func (s *Session) resolveStickyInsetUsedValues(n *dom.Node, cs *style.ComputedStyle, values map[string]string) {
	if s == nil || n == nil || cs == nil {
		return
	}
	s.opMu.Lock()
	a := s.Arena
	id := layout.ObjectID(0)
	ok := false
	if a != nil {
		id, ok = a.ForNode(n.ID)
	}
	s.opMu.Unlock()
	if !ok {
		s.refreshLayoutForCSSOMRead()
		s.opMu.Lock()
		a = s.Arena
		if a == nil {
			s.opMu.Unlock()
			return
		}
		id, ok = a.ForNode(n.ID)
		s.opMu.Unlock()
		if !ok {
			return
		}
	}
	var vBase, hBase float32
	var vOK, hOK bool
	s.opMu.Lock()
	for pid := a.Get(id).Parent; pid != 0; pid = a.Get(pid).Parent {
		p := a.Get(pid)
		if p == nil || p.Style == nil {
			continue
		}
		if !vOK && axisScrollContainerStyle(p.Style, true) {
			vBase = p.H
			vOK = true
		}
		if !hOK && axisScrollContainerStyle(p.Style, false) {
			hBase = p.W
			hOK = true
		}
		if vOK && hOK {
			break
		}
	}
	if !vOK || !hOK {
		vp := s.styleViewport()
		if !vOK {
			vBase = vp.H
		}
		if !hOK {
			hBase = vp.W
		}
	}
	s.opMu.Unlock()

	resolve := func(prop string, has bool, pct bool, val float32, calc string, base float32) {
		if !has {
			return
		}
		if calc != "" {
			if pxv, ok := resolveStickyInsetCalc(calc, cs.FontSize, base); ok {
				values[prop] = px(pxv)
				return
			}
		}
		if pct {
			pctv := -10000 - val
			values[prop] = px(pctv * base / 100)
			return
		}
		values[prop] = px(val)
	}

	var rare style.RareStyle
	if cs.Rare != nil {
		rare = *cs.Rare
	}
	resolve("top", cs.HasTop, cs.TopPct, cs.Top, rare.TopCalc, vBase)
	resolve("bottom", cs.HasBottom, cs.BottomPct, cs.Bottom, rare.BottomCalc, vBase)
	resolve("left", cs.HasLeft, cs.LeftPct, cs.Left, rare.LeftCalc, hBase)
	resolve("right", cs.HasRight, cs.RightPct, cs.Right, rare.RightCalc, hBase)
}

func axisScrollContainerStyle(s *style.ComputedStyle, vertical bool) bool {
	if s == nil {
		return false
	}
	isContainer := func(o style.Overflow) bool {
		return o == style.OverflowAuto || o == style.OverflowScroll || o == style.OverflowHidden
	}
	if vertical {
		return isContainer(s.OverflowY) || isContainer(s.Overflow)
	}
	return isContainer(s.OverflowX) || isContainer(s.Overflow)
}

func resolveStickyInsetCalc(calc string, fontSize, base float32) (float32, bool) {
	name, inner, ok := splitCSSFuncExpr(calc)
	if !ok {
		name, inner = "calc", calc
	}
	if v, ok := css.EvalFuncWithBaseAndRem(name, inner, fontSize, 16, 0, 0, base); ok {
		return v, true
	}
	return 0, false
}

func splitCSSFuncExpr(s string) (string, string, bool) {
	s = strings.TrimSpace(s)
	i := strings.IndexByte(s, '(')
	if i < 0 || !strings.HasSuffix(s, ")") {
		return "", "", false
	}
	name := strings.ToLower(strings.TrimSpace(s[:i]))
	inner := s[i+1 : len(s)-1]
	return name, inner, true
}

func resolveComputedCSSURLs(value, base string) string {
	if base == "" || !strings.Contains(strings.ToLower(value), "url(") {
		return value
	}
	lower := strings.ToLower(value)
	var b strings.Builder
	changed := false
	for i := 0; i < len(value); {
		if i+4 <= len(value) && lower[i:i+4] == "url(" {
			j := i + 4
			depth := 1
			quote := byte(0)
			for j < len(value) && depth > 0 {
				c := value[j]
				if quote != 0 {
					if c == '\\' && j+1 < len(value) {
						j += 2
						continue
					}
					if c == quote {
						quote = 0
					}
					j++
					continue
				}
				if c == '"' || c == '\'' {
					quote = c
					j++
					continue
				}
				if c == '(' {
					depth++
				} else if c == ')' {
					depth--
					if depth == 0 {
						j++
						break
					}
				}
				j++
			}
			token := value[i:j]
			if resolved := resolveComputedCSSURL(token, base); resolved != "" {
				b.WriteString(resolved)
				changed = true
			} else {
				b.WriteString(token)
			}
			i = j
			continue
		}
		b.WriteByte(value[i])
		i++
	}
	if !changed {
		return value
	}
	return b.String()
}

func resolveComputedCSSURL(value, base string) string {
	if base == "" {
		return ""
	}
	lower := strings.ToLower(strings.TrimSpace(value))
	if !strings.HasPrefix(lower, "url(") || !strings.HasSuffix(strings.TrimSpace(value), ")") {
		return ""
	}
	raw := strings.TrimSpace(value)
	inner := strings.TrimSpace(raw[4 : len(raw)-1])
	inner = strings.Trim(inner, "\"'")
	if inner == "" || strings.Contains(inner, "://") || strings.HasPrefix(inner, "data:") {
		return ""
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return ""
	}
	ref, err := url.Parse(inner)
	if err != nil {
		return ""
	}
	return "url(\"" + baseURL.ResolveReference(ref).String() + "\")"
}

func (s *Session) withinDisplayNone(n *dom.Node) bool {
	for node := n; node != nil; node = node.Parent {
		if !node.Element() {
			continue
		}
		if cs := s.Styles[node.ID]; cs != nil && cs.Display == style.DisplayNone {
			return true
		}
	}
	return false
}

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

	put("display", displayKeyword(cs.Display))
	put("position", positionKeyword(cs.Position))
	put("float", floatKeyword(cs.Float))
	put("clear", clearKeyword(cs.Clear))
	put("box-sizing", boxSizingKeyword(cs.BoxSizing))
	put("visibility", cs.Visibility)
	put("overflow", overflowKeyword(cs.Overflow))
	put("overflow-x", overflowKeyword(cs.OverflowX))
	put("overflow-y", overflowKeyword(cs.OverflowY))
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
	put("text-align", textAlignKeyword(cs.TextAlign))
	put("white-space", whiteSpaceKeyword(cs.WhiteSpace))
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
	direction := flexDirectionKeyword(cs.FlexDirection)
	wrap := flexWrapKeyword(cs.FlexWrap)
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
		listType = listStyleTypeKeyword(cs.ListStyleType)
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
	put("background-origin", backgroundBoxList(rare.BackgroundOriginRaw, bgBoxKeyword(cs.BackgroundOrigin), false))
	put("background-clip", backgroundBoxList(rare.BackgroundClipRaw, bgBoxKeyword(cs.BackgroundClip), true))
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
	put("border-image-source", borderImageSourceValue(cs.BorderImage, cs.Color, cs.FontSize, cs.LineHeight, cs.UsedColorScheme()))
	put("border-image-slice", borderImageSliceValue(cs.BorderImage))
	put("border-image-width", borderImageWidthValue(cs.BorderImage))
	put("border-image-outset", borderImageOutsetValue(cs.BorderImage))
	put("border-image-repeat", borderImageRepeatValue(cs.BorderImage))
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
		put("scale", defaultKeyword(cs.Rare.Scale, "none"))
		put("rotate", defaultKeyword(cs.Rare.Rotate, "none"))
	} else {
		put("backface-visibility", "visible")
		put("transform-style", "flat")
		put("perspective", "none")
		put("scale", "none")
		put("rotate", "none")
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

func axisKeywordValue(value, initial string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "initial" || value == "unset" || value == "revert" {
		return initial
	}
	return value
}

func scrollSnapTypeValue(cs *style.ComputedStyle) string {
	axis := strings.TrimSpace(strings.ToLower(cs.ScrollSnapType))
	strictness := strings.TrimSpace(strings.ToLower(cs.ScrollSnapStrictness))
	if axis == "" {
		axis = "none"
	}
	if strictness == "" {
		strictness = "proximity"
	}
	if axis == "none" && strictness == "mandatory" {
		return "both mandatory"
	}
	if axis == "none" {
		return "none"
	}
	return axis + " " + strictness
}

func defaultKeyword(value, initial string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return initial
	}
	return value
}

func canonicalLanguageOverride(value string) string {
	if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
		content := strings.TrimRight(value[1:len(value)-1], " ")
		return value[:1] + content + value[len(value)-1:]
	}
	return value
}

func fontInitial(value, initial string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "initial" || value == "unset" || value == "inherit" {
		return initial
	}
	return value
}

func flexDirectionKeyword(d style.FlexDirection) string {
	switch d {
	case style.FlexRowReverse:
		return "row-reverse"
	case style.FlexColumn:
		return "column"
	case style.FlexColumnReverse:
		return "column-reverse"
	}
	return "row"
}

func flexWrapKeyword(w style.FlexWrap) string {
	switch w {
	case style.FlexWrapValue:
		return "wrap"
	case style.FlexWrapReverse:
		return "wrap-reverse"
	case style.FlexWrapBalance:
		return "balance"
	case style.FlexWrapReverseBalance:
		return "wrap-reverse balance"
	}
	return "nowrap"
}

func canonicalFlexWrap(value string) (string, bool) {
	parts := strings.Fields(strings.ToLower(strings.TrimSpace(value)))
	if len(parts) == 0 {
		return "", false
	}
	wrap := ""
	balance := false
	for _, p := range parts {
		switch p {
		case "nowrap":
			if wrap != "" || balance || len(parts) != 1 {
				return "", false
			}
			return "nowrap", true
		case "wrap":
			if wrap != "" {
				return "", false
			}
			wrap = "wrap"
		case "wrap-reverse":
			if wrap != "" {
				return "", false
			}
			wrap = "wrap-reverse"
		case "balance":
			if balance {
				return "", false
			}
			balance = true
		default:
			return "", false
		}
	}
	if balance {
		if wrap == "wrap-reverse" {
			return "wrap-reverse balance", true
		}
		return "balance", true
	}
	if wrap != "" {
		return wrap, true
	}
	return "", false
}

func listStyleTypeKeyword(t style.ListStyleType) string {
	switch t {
	case style.ListStyleNone:
		return "none"
	case style.ListStyleDisc:
		return "disc"
	case style.ListStyleCircle:
		return "circle"
	case style.ListStyleSquare:
		return "square"
	case style.ListStyleDecimal:
		return "decimal"
	case style.ListStyleDecimalLeadingZero:
		return "decimal-leading-zero"
	case style.ListStyleUpperRoman:
		return "upper-roman"
	case style.ListStyleLowerRoman:
		return "lower-roman"
	case style.ListStyleUpperAlpha:
		return "upper-alpha"
	case style.ListStyleLowerAlpha:
		return "lower-alpha"
	case style.ListStyleGeorgian:
		return "georgian"
	case style.ListStyleArmenian:
		return "armenian"
	}
	return ""
}

func bgBoxKeyword(b style.BgBox) string {
	switch b {
	case style.BgBoxPadding:
		return "padding-box"
	case style.BgBoxContent:
		return "content-box"
	case style.BgBoxText:
		return "text"
	case style.BgBoxBorderArea:
		return "border-area"
	}
	return "border-box"
}

func bgRepeatKeyword(r style.BgRepeat) string {
	switch r {
	case style.BgRepeatRepeatX:
		return "repeat-x"
	case style.BgRepeatRepeatY:
		return "repeat-y"
	case style.BgRepeatNoRepeat:
		return "no-repeat"
	case style.BgRepeatRound:
		return "round"
	case style.BgRepeatSpace:
		return "space"
	}
	return "repeat"
}

func borderImageSourceValue(bi css.BorderImage, color css.Color, fontSize, lineHeight float32, colorScheme string) string {
	if strings.TrimSpace(bi.SourceRaw) != "" {
		return canonicalBackgroundImageSpecifiedValue(bi.SourceRaw, color, fontSize, lineHeight, colorScheme)
	}
	if bi.Source == "" {
		return "none"
	}
	return "url(\"" + bi.Source + "\")"
}

func borderImageSliceValue(bi css.BorderImage) string {
	if bi.SliceComputed != "" {
		return bi.SliceComputed
	}
	if !bi.HasSlice {
		return "100%"
	}
	parts := make([]string, 4)
	for i := 0; i < 4; i++ {
		if bi.SlicePct[i] {
			parts[i] = formatCSSNumber(float64(bi.Slice[i])) + "%"
		} else {
			parts[i] = formatCSSNumber(float64(bi.Slice[i]))
		}
	}
	out := collapseFour(parts)
	if bi.Fill {
		out += " fill"
	}
	return out
}

func borderImageWidthValue(bi css.BorderImage) string {
	if bi.WidthComputed != "" {
		return bi.WidthComputed
	}
	if !bi.HasWidth {
		return "1"
	}
	parts := make([]string, 4)
	for i := 0; i < 4; i++ {
		switch bi.WidthU[i] {
		case css.BiWidthAuto:
			parts[i] = "auto"
		case css.BiWidthLength:
			if bi.WidthPct[i] {
				parts[i] = formatCSSNumber(float64(bi.Width[i])) + "%"
			} else {
				parts[i] = px(bi.Width[i])
			}
		default:
			parts[i] = formatCSSNumber(float64(bi.Width[i]))
		}
	}
	return collapseFour(parts)
}

func borderImageOutsetValue(bi css.BorderImage) string {
	if bi.OutsetComputed != "" {
		return bi.OutsetComputed
	}
	if !bi.HasOutset {
		return "0"
	}
	parts := make([]string, 4)
	for i := 0; i < 4; i++ {
		if bi.OutsetN[i] {
			parts[i] = formatCSSNumber(float64(bi.Outset[i]))
		} else {
			parts[i] = px(bi.Outset[i])
		}
	}
	return collapseFour(parts)
}

func borderImageRepeatKeyword(r css.BorderImageRepeat) string {
	switch r {
	case css.BiRepeatRepeat:
		return "repeat"
	case css.BiRepeatRound:
		return "round"
	case css.BiRepeatSpace:
		return "space"
	}
	return "stretch"
}

func borderImageRepeatValue(bi css.BorderImage) string {
	x := borderImageRepeatKeyword(bi.RepeatX)
	y := borderImageRepeatKeyword(bi.RepeatY)
	if x == y {
		return x
	}
	return x + " " + y
}

func collapseFour(parts []string) string {
	if parts[0] == parts[1] && parts[1] == parts[2] && parts[2] == parts[3] {
		return parts[0]
	}
	if parts[0] == parts[2] && parts[1] == parts[3] {
		return parts[0] + " " + parts[1]
	}
	if parts[1] == parts[3] {
		return parts[0] + " " + parts[1] + " " + parts[2]
	}
	return strings.Join(parts, " ")
}
func backgroundImageValue(cs *style.ComputedStyle) string {
	lineHeight := cs.FontSize
	if cs.LineHeight > 0 && cs.LineHeight != cs.FontSize {
		lineHeight = cs.LineHeight
	}
	if cs.BackgroundImageRaw != "" {
		return canonicalBackgroundImageSpecifiedValue(cs.BackgroundImageRaw, cs.Color, cs.FontSize, lineHeight, cs.UsedColorScheme())
	}
	if cs.BackgroundImage != "" {
		return canonicalBackgroundImageSpecifiedValue(cs.BackgroundImage, cs.Color, cs.FontSize, lineHeight, cs.UsedColorScheme())
	}
	return "none"
}

func canonicalListStyleImageSpecified(value string) string {
	trimmed := strings.TrimSpace(value)
	open := strings.Index(trimmed, "(")
	if open < 0 {
		return trimmed
	}
	name := strings.TrimSpace(trimmed[:open])
	lowerName := strings.ToLower(name)
	if !strings.Contains(lowerName, "gradient") {
		return trimmed
	}
	inner := trimmed[open+1:]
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
	parts := splitTopLevelComma(inner)
	for i, part := range parts {
		fields := strings.Fields(part)
		for j, field := range fields {
			if strings.HasPrefix(field, "#") {
				fields[j] = canonicalOpaqueColor(field)
			}
		}
		parts[i] = strings.Join(fields, " ")
	}
	return name + "(" + strings.Join(parts, ", ") + ")"
}

func listStyleImageValue(cs *style.ComputedStyle) string {
	if cs.ListStyleImage == "" {
		return "none"
	}
	lineHeight := cs.FontSize
	if cs.LineHeight > 0 && cs.LineHeight != cs.FontSize {
		lineHeight = cs.LineHeight
	}
	return canonicalBackgroundImageSpecifiedValue(cs.ListStyleImage, cs.Color, cs.FontSize, lineHeight, cs.UsedColorScheme())
}

func canonicalBackgroundImageSpecifiedValue(value string, color css.Color, fontSize, lineHeight float32, colorScheme string) string {
	if isWideKeywordValue(value) {
		return value
	}
	layers := splitTopLevelComma(value)
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		trimmed := strings.TrimSpace(layer)
		hadLightDark := strings.Contains(strings.ToLower(trimmed), "light-dark(")
		trimmed = resolveLightDark(trimmed, colorScheme)
		lower := strings.ToLower(trimmed)
		if hadLightDark && lower == "none" {
			out = append(out, "image(rgba(0, 0, 0, 0))")
			continue
		}
		if strings.HasPrefix(lower, "url(") {
			out = append(out, canonicalBackgroundImageURLs(trimmed))
			continue
		}
		out = append(out, canonicalGradientLayer(trimmed, color, fontSize, lineHeight))
	}
	return strings.Join(out, ", ")
}

func resolveLightDark(value, colorScheme string) string {
	lower := strings.ToLower(value)
	start := strings.Index(lower, "light-dark(")
	if start < 0 {
		return value
	}
	open := start + len("light-dark")
	close := matchingCloseParen(value, open)
	if close < 0 {
		return value
	}
	parts := splitTopLevelComma(value[open+1 : close])
	if len(parts) != 2 {
		return value
	}
	chosen := strings.TrimSpace(parts[0])
	if colorScheme == "dark" {
		chosen = strings.TrimSpace(parts[1])
	}
	chosen = resolveLightDark(chosen, colorScheme)
	return resolveLightDark(value[:start]+chosen+value[close+1:], colorScheme)
}

func matchingCloseParen(value string, open int) int {
	depth := 0
	var quote byte
	escaped := false
	for i := open; i < len(value); i++ {
		ch := value[i]
		if quote != 0 {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"':
			quote = ch
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func canonicalCrossFade(value string) string {
	lower := strings.ToLower(strings.TrimSpace(value))
	if !strings.HasPrefix(lower, "cross-fade(") || !strings.HasSuffix(strings.TrimSpace(value), ")") {
		return value
	}
	trimmed := strings.TrimSpace(value)
	inner := trimmed[len("cross-fade(") : len(trimmed)-1]
	args := splitTopLevelComma(inner)
	out := make([]string, 0, len(args))
	for _, arg := range args {
		fields := splitTopLevelSpaceTokens(strings.TrimSpace(arg))
		percent := ""
		var others []string
		for _, field := range fields {
			if parsed := css.ParseValue(field); parsed.Type == css.ValuePercentage {
				percent = field
				continue
			}
			others = append(others, field)
		}
		parts := append(others, percent)
		if percent == "" {
			parts = others
		}
		out = append(out, strings.Join(parts, " "))
	}
	return "cross-fade(" + strings.Join(out, ", ") + ")"
}

func canonicalBackgroundImageSpecified(value string) string {
	if isWideKeywordValue(value) {
		return value
	}
	layers := splitTopLevelComma(value)
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		trimmed := strings.TrimSpace(layer)
		if strings.HasPrefix(strings.ToLower(trimmed), "cross-fade(") {
			out = append(out, canonicalCrossFade(trimmed))
			continue
		}
		out = append(out, trimmed)
	}
	return strings.Join(out, ", ")
}

func canonicalBackgroundImageURLs(value string) string {
	layers := splitTopLevelComma(value)
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		layer = strings.TrimSpace(layer)
		lower := strings.ToLower(layer)
		if strings.HasPrefix(lower, "url(") && strings.HasSuffix(layer, ")") {
			inner := strings.TrimSpace(layer[4 : len(layer)-1])
			if len(inner) >= 2 && inner[0] == '\'' && inner[len(inner)-1] == '\'' {
				body := strings.ReplaceAll(inner[1:len(inner)-1], `"`, `\"`)
				inner = `"` + body + `"`
			}
			if inner != "" && inner[0] != '"' && inner[0] != '\'' {
				inner = "\"" + inner + "\""
			}
			out = append(out, "url("+inner+")")
			continue
		}
		out = append(out, layer)
	}
	return strings.Join(out, ", ")
}

func backgroundRepeatValue(cs *style.ComputedStyle) string {
	var rare style.RareStyle
	if cs != nil && cs.Rare != nil {
		rare = *cs.Rare
	}
	if rare.BackgroundRepeatRaw != "" {
		return canonicalBackgroundRepeat(rare.BackgroundRepeatRaw)
	}
	x := bgRepeatKeyword(cs.BackgroundRepeat)
	y := bgRepeatKeyword(cs.BackgroundRepeatY)
	if x == y {
		return x
	}
	return x + " " + y
}

func splitTopLevelSlash(value string) []string {
	var out []string
	depth := 0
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
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '/':
			if depth == 0 {
				out = append(out, strings.TrimSpace(value[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(value[start:]))
	return out
}

func splitBorderImageSlice(value string) (numbers []string, fill bool, ok bool) {
	slicesBeforeFill := false
	for _, token := range splitTopLevelSpaceTokens(strings.ToLower(value)) {
		if token == "fill" {
			if fill {
				return nil, false, false
			}
			fill = true
			slicesBeforeFill = len(numbers) > 0
			continue
		}
		if fill && slicesBeforeFill {
			return nil, false, false
		}
		parsed := css.ParseValue(token)
		switch parsed.Type {
		case css.ValueNumber, css.ValuePercentage:
			if parsed.Num < 0 {
				return nil, false, false
			}
			numbers = append(numbers, token)
		case css.ValueFunc:
			if !strings.HasPrefix(strings.ToLower(token), "calc(") {
				return nil, false, false
			}
			numbers = append(numbers, token)
		default:
			return nil, false, false
		}
	}
	if len(numbers) == 0 || len(numbers) > 4 {
		return nil, false, false
	}
	return numbers, fill, true
}

func canonicalBorderImageSlice(value string) string {
	numbers, fill, ok := splitBorderImageSlice(value)
	if !ok {
		return value
	}
	out := strings.Join(numbers, " ")
	if fill {
		out += " fill"
	}
	return out
}

func stripCalcSignCalls(field string) string {
	for {
		idx := strings.Index(field, "sign(")
		if idx < 0 {
			return field
		}
		depth := 0
		end := idx + len("sign(") - 1
		for end < len(field) {
			if field[end] == '(' {
				depth++
			} else if field[end] == ')' {
				depth--
				if depth == 0 {
					end++
					break
				}
			}
			end++
		}
		field = field[:idx] + field[end:]
	}
}

func calcExpressionHasUnit(field string) bool {
	lower := strings.ToLower(stripCalcSignCalls(field))
	for i := 0; i < len(lower); i++ {
		if !(lower[i] >= '0' && lower[i] <= '9' || lower[i] == '.') {
			continue
		}
		j := i
		for j < len(lower) && (lower[j] >= '0' && lower[j] <= '9' || lower[j] == '.') {
			j++
		}
		k := j
		for k < len(lower) && (lower[k] >= 'a' && lower[k] <= 'z' || lower[k] == '%') {
			k++
		}
		switch lower[j:k] {
		case "%", "px", "em", "rem", "vw", "vh", "vmin", "vmax", "ex", "ch", "cm", "mm", "in", "pt", "pc", "fr", "deg", "rad", "grad", "turn", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax":
			return true
		}
		i = k - 1
	}
	return false
}

func invalidCounterStyleArgument(arg string) bool {
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "", "none", "inherit", "initial", "unset", "revert", "revert-layer":
		return true
	}
	return false
}

func validContentValue(value string) bool {
	var quote byte
	escaped := false
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if quote != 0 {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			continue
		}
		lower := strings.ToLower(value[i:])
		name := ""
		switch {
		case strings.HasPrefix(lower, "counters("):
			name = "counters("
		case strings.HasPrefix(lower, "counter("):
			name = "counter("
		}
		if name == "" {
			continue
		}
		depth := 0
		var innerQuote byte
		var innerEscaped bool
		end := -1
		for j := i + len(name) - 1; j < len(value); j++ {
			c := value[j]
			if innerQuote != 0 {
				if innerEscaped {
					innerEscaped = false
				} else if c == '\\' {
					innerEscaped = true
				} else if c == innerQuote {
					innerQuote = 0
				}
				continue
			}
			if c == '\'' || c == '"' {
				innerQuote = c
				continue
			}
			if c == '(' {
				depth++
			} else if c == ')' {
				depth--
				if depth == 0 {
					end = j
					break
				}
			}
		}
		if end < 0 {
			return true
		}
		args := splitTopLevelComma(value[i+len(name) : end])
		if name == "counter(" {
			if len(args) >= 2 && invalidCounterStyleArgument(args[1]) {
				return false
			}
		} else if len(args) >= 3 && invalidCounterStyleArgument(args[2]) {
			return false
		}
		i = end
	}
	return true
}

func splitCounterTokens(value string) []string {
	var out []string
	var cur strings.Builder
	depth := 0
	escaped := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range value {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' {
			cur.WriteRune(r)
			escaped = true
			continue
		}
		if r == '(' {
			depth++
			cur.WriteRune(r)
			continue
		}
		if r == ')' {
			if depth > 0 {
				depth--
			}
			cur.WriteRune(r)
			continue
		}
		if depth == 0 && unicode.IsSpace(r) {
			flush()
			continue
		}
		cur.WriteRune(r)
	}
	flush()
	return out
}

func validCounterName(name string) bool {
	lower := strings.ToLower(name)
	switch lower {
	case "", "none", "inherit", "initial", "unset", "revert", "revert-layer", "default":
		return false
	}
	escaped := false
	for i := 0; i < len(name); i++ {
		ch := name[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == ',' || ch == '(' || ch == ')' || ch == '"' || ch == '\'' || ch == ' ' || ch == '\t' {
			return false
		}
		if i == 0 && (ch >= '0' && ch <= '9' || ch == '+' || ch == '-') {
			return false
		}
	}
	return !escaped
}

func counterValueToken(token string) bool {
	lower := strings.ToLower(token)
	if strings.HasPrefix(lower, "calc(") || strings.HasPrefix(lower, "min(") || strings.HasPrefix(lower, "max(") || strings.HasPrefix(lower, "clamp(") {
		return true
	}
	if token == "" {
		return false
	}
	start := 0
	if token[0] == '+' || token[0] == '-' {
		start = 1
	}
	if start >= len(token) {
		return false
	}
	for i := start; i < len(token); i++ {
		if token[i] < '0' || token[i] > '9' {
			return false
		}
	}
	return true
}

func canonicalCounterList(value string, defaultValue string, allowReversed bool) (string, bool) {
	tokens := splitCounterTokens(strings.TrimSpace(value))
	if len(tokens) == 0 {
		return "", false
	}
	if len(tokens) == 1 {
		lower := strings.ToLower(tokens[0])
		switch lower {
		case "none", "inherit", "initial", "unset", "revert", "revert-layer":
			return lower, true
		}
	}
	if strings.EqualFold(tokens[0], "none") {
		return "", false
	}
	out := make([]string, 0, len(tokens)*2)
	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		lower := strings.ToLower(token)
		reversed := false
		name := token
		if allowReversed && strings.HasPrefix(lower, "reversed(") && strings.HasSuffix(token, ")") {
			name = token[len("reversed(") : len(token)-1]
			reversed = true
		} else if strings.HasPrefix(lower, "reversed(") {
			return "", false
		}
		if !validCounterName(name) {
			return "", false
		}
		part := name
		if reversed {
			part = "reversed(" + name + ")"
		}
		if i+1 < len(tokens) && counterValueToken(tokens[i+1]) {
			part += " " + tokens[i+1]
			i++
		} else if !reversed {
			part += " " + defaultValue
		}
		out = append(out, part)
	}
	return strings.Join(out, " "), true
}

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

func validFontSizeAdjust(value string) bool {
	fields := splitTopLevelSpaceTokens(strings.ToLower(strings.TrimSpace(value)))
	if len(fields) == 0 || len(fields) > 2 {
		return false
	}
	if len(fields) == 1 {
		switch fields[0] {
		case "none", "from-font":
			return true
		}
		if strings.HasPrefix(fields[0], "calc(") {
			return true
		}
		n, err := strconv.ParseFloat(fields[0], 64)
		return err == nil && n >= 0
	}
	switch fields[0] {
	case "ex-height", "cap-height", "ch-width", "ic-width", "ic-height":
	default:
		return false
	}
	second := fields[1]
	switch second {
	case "none":
		return false
	case "from-font":
		return true
	}
	if strings.HasPrefix(second, "calc(") {
		return true
	}
	n, err := strconv.ParseFloat(second, 64)
	return err == nil && n >= 0
}

func computedFontPalette(value string) string {
	if value == "" {
		return "normal"
	}
	if canonical, ok := css.FontPaletteValue(value, true); ok {
		return canonical
	}
	return value
}

func canonicalFontWeight(value string) string {
	raw := strings.ToLower(strings.TrimSpace(value))
	if !strings.HasPrefix(raw, "calc(") {
		return value
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(raw, "calc("), ")")
	if strings.Contains(inner, "sign(") {
		return "calc(" + swapSignMultiplication(inner) + ")"
	}
	if v, ok := css.EvalCalc(inner, 16, 1440, 900); ok {
		return "calc(" + trimFixedNumber(strconv.FormatFloat(float64(v), 'f', 4, 64)) + ")"
	}
	return value
}

func computedFontSizeAdjustValue(value string, fontSize float32, metrics style.FontSizeAdjustMetrics) string {
	fields := splitTopLevelSpaceTokens(strings.ToLower(strings.TrimSpace(value)))
	if len(fields) == 0 || len(fields) > 2 {
		return fontInitial(value, "none")
	}
	basis := "ex-height"
	item := fields[0]
	if len(fields) == 2 {
		basis = fields[0]
		item = fields[1]
	}
	format := func(n float32) string {
		if n < 0 {
			n = 0
		}
		text := formatCSSNumber(float64(n))
		if basis == "ex-height" {
			return text
		}
		return basis + " " + text
	}
	switch item {
	case "none":
		return "none"
	case "from-font":
		switch basis {
		case "cap-height":
			if metrics.CapHeight > 0 {
				return format(metrics.CapHeight)
			}
			return format(0.7)
		case "ch-width":
			if metrics.ChWidth > 0 {
				return format(metrics.ChWidth)
			}
			return format(0.5)
		case "ic-width":
			if metrics.IcWidth > 0 {
				return format(metrics.IcWidth)
			}
			return format(1)
		case "ic-height":
			if metrics.IcHeight > 0 {
				return format(metrics.IcHeight)
			}
			return format(1)
		default:
			if metrics.ExHeight > 0 {
				return format(metrics.ExHeight)
			}
			return format(0.5)
		}
	}
	if strings.HasPrefix(item, "calc(") {
		em := fontSize
		if em <= 0 {
			em = 16
		}
		if v, ok := css.EvalCalc(item, em, 1440, 900); ok {
			return format(v)
		}
		return canonicalFontSizeAdjust(value)
	}
	if n, err := strconv.ParseFloat(item, 32); err == nil {
		return format(float32(n))
	}
	return canonicalFontSizeAdjust(value)
}

func canonicalFontSizeAdjust(value string) string {
	fields := splitTopLevelSpaceTokens(strings.ToLower(strings.TrimSpace(value)))
	if len(fields) == 0 {
		return value
	}
	basis := "ex-height"
	item := fields[0]
	if len(fields) == 2 {
		basis = fields[0]
		item = fields[1]
	}
	if item == "none" || item == "from-font" {
		if basis == "ex-height" {
			return item
		}
		return basis + " " + item
	}
	if strings.HasPrefix(item, "calc(") {
		inner := strings.TrimSuffix(strings.TrimPrefix(item, "calc("), ")")
		if strings.Contains(inner, "sign(") {
			item = "calc(" + swapSignMultiplication(inner) + ")"
		} else if v, ok := css.EvalCalc(inner, 16, 1440, 900); ok {
			item = "calc(" + trimFixedNumber(strconv.FormatFloat(float64(v), 'f', 4, 64)) + ")"
		}
	}
	if basis == "ex-height" {
		return item
	}
	return basis + " " + item
}

func canonicalSpecifiedFontStyle(value string) string {
	raw := strings.ToLower(strings.Join(strings.Fields(value), " "))
	if strings.HasPrefix(raw, "oblique") {
		angle := strings.TrimSpace(strings.TrimPrefix(raw, "oblique"))
		if angle == "" {
			return "oblique"
		}
		if angle == "0deg" {
			return "normal"
		}
		if strings.HasPrefix(angle, "calc(") {
			inner := angle[len("calc("):]
			inner = strings.TrimSuffix(inner, ")")
			if strings.Contains(inner, "sign(") {
				return "oblique calc(" + swapSignMultiplication(inner) + ")"
			}
			if v, ok := css.EvalCalc(angle, 16, 1440, 900); ok {
				if strings.Contains(angle, "deg") {
					v *= 57.29577951308232
				}
				return "oblique calc(" + trimFixedNumber(strconv.FormatFloat(float64(v), 'f', 4, 64)) + "deg)"
			}
		}
		return raw
	}
	return raw
}

func swapSignMultiplication(expr string) string {
	idx := strings.Index(expr, "sign(")
	if idx < 0 {
		return expr
	}
	depth := 0
	end := idx + len("sign(") - 1
	for end < len(expr) {
		if expr[end] == '(' {
			depth++
		} else if expr[end] == ')' {
			depth--
			if depth == 0 {
				end++
				break
			}
		}
		end++
	}
	rest := expr[end:]
	trimmed := strings.TrimLeft(rest, " ")
	if !strings.HasPrefix(trimmed, "*") {
		return expr
	}
	after := strings.TrimSpace(strings.TrimPrefix(trimmed, "*"))
	factorEnd := 0
	for factorEnd < len(after) && (after[factorEnd] == '.' || after[factorEnd] == '-' || after[factorEnd] == '+' || after[factorEnd] == '%' || after[factorEnd] >= '0' && after[factorEnd] <= '9') {
		factorEnd++
	}
	for factorEnd < len(after) && after[factorEnd] >= 'a' && after[factorEnd] <= 'z' {
		factorEnd++
	}
	if factorEnd == 0 {
		return expr
	}
	factor := strings.TrimSpace(after[:factorEnd])
	tail := strings.TrimSpace(after[factorEnd:])
	left := strings.TrimSpace(expr[:idx])
	right := strings.TrimSpace(tail)
	replacement := factor + " * " + expr[idx:end]
	if left != "" {
		if strings.HasSuffix(left, "(") {
			replacement = left + replacement
		} else {
			replacement = left + " " + replacement
		}
	}
	if right != "" {
		if strings.HasPrefix(right, ")") {
			replacement += right
		} else {
			replacement += " " + right
		}
	}
	return replacement
}

func escapeFontTag(tag string) string {
	decoded := css.DecodeEscapes(tag)
	var b strings.Builder
	for _, r := range decoded {
		if r == '"' || r == '\\' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isMathFunctionValue(value string) bool {
	s := strings.ToLower(strings.TrimSpace(value))
	open := strings.IndexByte(s, '(')
	if open < 1 || !strings.HasSuffix(s, ")") {
		return false
	}
	name := s[:open]
	for _, known := range []string{"sign", "abs", "round", "mod", "rem", "sin", "cos", "tan", "asin", "acos", "atan", "atan2", "pow", "sqrt", "hypot", "log", "exp", "sibling-index", "sibling-count"} {
		if name == known {
			return true
		}
	}
	return false
}

func hasRelativeUnit(value string) bool {
	lower := strings.ToLower(value)
	for _, unit := range []string{"em", "rem", "vw", "vh", "vmin", "vmax", "cqw", "cqh", "cqi", "cqb", "%"} {
		if strings.Contains(lower, unit) {
			return true
		}
	}
	return false
}

func canonicalFontSettingsSpecified(value string, variation bool) string {
	lower := strings.ToLower(strings.TrimSpace(value))
	if lower == "normal" {
		return "normal"
	}
	parts := splitTopLevelComma(value)
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		var tag, rest string
		if part[0] == '"' || part[0] == '\'' {
			quote := part[0]
			end := strings.IndexByte(part[1:], quote)
			if end < 0 {
				continue
			}
			tag = part[1 : 1+end]
			rest = strings.TrimSpace(part[end+2:])
		} else {
			continue
		}
		canonicalTag := "\"" + escapeFontTag(tag) + "\""
		if variation {
			if n, err := strconv.ParseFloat(rest, 64); err == nil {
				canonicalTag += " " + strconv.FormatFloat(n, 'f', -1, 64)
			} else if isMathFunctionValue(rest) && !hasRelativeUnit(rest) && !strings.Contains(strings.ToLower(rest), "sibling-") {
				parsed := css.ParseValue(rest)
				if v, ok := css.EvalFuncWithRem(parsed.Func, parsed.Str, 0, 16, 1440, 900); ok {
					canonicalTag += " calc(" + strconv.FormatFloat(float64(v), 'f', -1, 32) + ")"
				} else {
					canonicalTag += " " + rest
				}
			} else {
				canonicalTag += " " + rest
			}
			out = append(out, canonicalTag)
			continue
		}
		lowerRest := strings.ToLower(rest)
		switch lowerRest {
		case "", "on", "1":
		case "off":
			canonicalTag += " 0"
		default:
			if strings.HasPrefix(lowerRest, "calc(") || strings.HasPrefix(lowerRest, "min(") || strings.HasPrefix(lowerRest, "max(") || strings.HasPrefix(lowerRest, "clamp(") {
				canonicalTag += " " + rest
				break
			}
			if n, err := strconv.ParseFloat(rest, 64); err == nil && n != 1 {
				canonicalTag += " " + strconv.FormatFloat(n, 'f', -1, 64)
			}
		}
		out = append(out, canonicalTag)
	}
	return strings.Join(out, ", ")
}

func validFontLanguageOverride(value string) bool {
	value = strings.TrimSpace(value)
	if value == "normal" {
		return true
	}
	if len(value) < 3 || value[0] != '"' || value[len(value)-1] != '"' {
		return false
	}
	content := value[1 : len(value)-1]
	if len(content) < 1 || len(content) > 4 || strings.TrimSpace(content) == "" {
		return false
	}
	for i := 0; i < len(content); i++ {
		if content[i] < 0x20 || content[i] > 0x7e {
			return false
		}
	}
	return true
}

func validFontSynthesis(value string) bool {
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return false
	}
	allowed := map[string]int{"weight": 0, "style": 1, "oblique-only": 1, "small-caps": 2, "position": 3}
	seen := map[string]bool{}
	for _, field := range fields {
		if field == "none" {
			return len(fields) == 1
		}
		if _, ok := allowed[field]; !ok {
			return false
		}
		if seen[field] {
			return false
		}
		seen[field] = true
	}
	if seen["style"] && seen["oblique-only"] {
		return false
	}
	return true
}

func canonicalFontSynthesis(value string) string {
	fields := strings.Fields(strings.ToLower(value))
	if len(fields) <= 1 {
		return strings.Join(fields, " ")
	}
	order := map[string]int{"weight": 0, "style": 1, "oblique-only": 1, "small-caps": 2, "position": 3}
	sort.SliceStable(fields, func(i, j int) bool { return order[fields[i]] < order[fields[j]] })
	return strings.Join(fields, " ")
}

func canonicalFontVariantEastAsian(value string) string {
	fields := strings.Fields(strings.ToLower(value))
	if len(fields) <= 1 {
		return strings.Join(fields, " ")
	}
	order := func(field string) int {
		switch field {
		case "jis78", "jis83", "jis90", "jis04", "simplified", "traditional":
			return 0
		case "full-width", "proportional-width":
			return 1
		case "ruby":
			return 2
		}
		return 3
	}
	sort.SliceStable(fields, func(i, j int) bool { return order(fields[i]) < order(fields[j]) })
	return strings.Join(fields, " ")
}

func canonicalFontVariantSpecified(value string) string {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(value)))
	if len(fields) <= 1 {
		return strings.Join(fields, " ")
	}
	category := func(field string) int {
		name := field
		if idx := strings.IndexByte(name, '('); idx >= 0 {
			name = name[:idx]
		}
		switch name {
		case "common-ligatures", "no-common-ligatures", "discretionary-ligatures", "no-discretionary-ligatures",
			"historical-ligatures", "no-historical-ligatures", "contextual", "no-contextual":
			return 0
		case "small-caps", "all-small-caps", "petite-caps", "all-petite-caps", "unicase", "titling-caps":
			return 1
		case "stylistic", "historical-forms", "styleset", "character-variant", "swash", "ornaments", "annotation":
			return 2
		case "lining-nums", "oldstyle-nums", "proportional-nums", "tabular-nums", "diagonal-fractions", "stacked-fractions", "ordinal", "slashed-zero":
			return 3
		case "jis78", "jis83", "jis90", "jis04", "simplified", "traditional", "full-width", "proportional-width", "ruby":
			return 4
		case "sub", "super":
			return 5
		case "text", "emoji", "unicode":
			return 6
		}
		return 7
	}
	subOrder := func(field string) int {
		name := field
		if idx := strings.IndexByte(name, '('); idx >= 0 {
			name = name[:idx]
		}
		maps := []map[string]int{
			{"common-ligatures": 0, "no-common-ligatures": 0, "discretionary-ligatures": 1, "no-discretionary-ligatures": 1, "historical-ligatures": 2, "no-historical-ligatures": 2, "contextual": 3, "no-contextual": 3},
			{"stylistic": 0, "historical-forms": 1, "styleset": 2, "character-variant": 3, "swash": 4, "ornaments": 5, "annotation": 6},
			{"lining-nums": 0, "oldstyle-nums": 0, "proportional-nums": 1, "tabular-nums": 1, "diagonal-fractions": 2, "stacked-fractions": 2, "ordinal": 3, "slashed-zero": 4},
			{"jis78": 0, "jis83": 0, "jis90": 0, "jis04": 0, "simplified": 0, "traditional": 0, "full-width": 1, "proportional-width": 1, "ruby": 2},
		}
		categoryIndex := map[int]int{0: 0, 2: 1, 3: 2, 4: 3}
		if idx, ok := categoryIndex[category(field)]; ok {
			return maps[idx][name]
		}
		return 0
	}
	sort.SliceStable(fields, func(i, j int) bool {
		ci, cj := category(fields[i]), category(fields[j])
		if ci != cj {
			return ci < cj
		}
		return subOrder(fields[i]) < subOrder(fields[j])
	})
	return strings.Join(fields, " ")
}

func validFontVariantShorthand(value string) bool {
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return false
	}
	if len(fields) == 1 && (fields[0] == "normal" || fields[0] == "none") {
		return true
	}
	groupOf := func(field string) int {
		if idx := strings.IndexByte(field, '('); idx >= 0 {
			field = field[:idx]
		}
		switch field {
		case "common-ligatures", "no-common-ligatures":
			return 1
		case "discretionary-ligatures", "no-discretionary-ligatures":
			return 2
		case "historical-ligatures", "no-historical-ligatures":
			return 3
		case "contextual", "no-contextual":
			return 4
		case "small-caps", "all-small-caps", "petite-caps", "all-petite-caps", "unicase", "titling-caps":
			return 5
		case "lining-nums", "oldstyle-nums":
			return 6
		case "proportional-nums", "tabular-nums":
			return 7
		case "diagonal-fractions", "stacked-fractions":
			return 8
		case "ordinal":
			return 9
		case "slashed-zero":
			return 10
		case "jis78", "jis83", "jis90", "jis04", "simplified", "traditional":
			return 11
		case "full-width", "proportional-width":
			return 12
		case "ruby":
			return 13
		case "sub", "super":
			return 14
		case "text", "emoji", "unicode":
			return 15
		case "stylistic":
			return 20
		case "historical-forms":
			return 21
		case "styleset":
			return 22
		case "character-variant":
			return 23
		case "swash":
			return 24
		case "ornaments":
			return 25
		case "annotation":
			return 26
		}
		return 0
	}
	seen := map[int]bool{}
	for _, field := range fields {
		if field == "normal" || field == "none" {
			return false
		}
		group := groupOf(field)
		if group == 0 || seen[group] {
			return false
		}
		seen[group] = true
	}
	return true
}

func validFontVariantAlternates(value string) bool {
	if value == "normal" {
		return true
	}
	fields := splitTopLevelSpaceTokens(value)
	if len(fields) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, field := range fields {
		if field == "historical-forms" {
			if seen[field] {
				return false
			}
			seen[field] = true
			continue
		}
		open := strings.IndexByte(field, '(')
		if open <= 0 || !strings.HasSuffix(field, ")") {
			return false
		}
		name := field[:open]
		args := field[open+1 : len(field)-1]
		multi := name == "styleset" || name == "character-variant"
		switch name {
		case "stylistic", "ornaments", "annotation", "swash", "styleset", "character-variant":
		default:
			return false
		}
		if seen[name] {
			return false
		}
		seen[name] = true
		if strings.TrimSpace(args) == "" {
			return false
		}
		parts := strings.Split(args, ",")
		if !multi && len(parts) != 1 {
			return false
		}
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if part == "" || strings.ContainsAny(part, " \t()") {
				return false
			}
		}
	}
	return true
}

func validFontVariantNumeric(value string) bool {
	fields := strings.Fields(value)
	if len(fields) == 1 && fields[0] == "normal" {
		return true
	}
	groups := map[int]int{}
	groupOf := func(field string) int {
		switch field {
		case "lining-nums", "oldstyle-nums":
			return 1
		case "proportional-nums", "tabular-nums":
			return 2
		case "diagonal-fractions", "stacked-fractions":
			return 3
		case "ordinal":
			return 4
		case "slashed-zero":
			return 5
		}
		return 0
	}
	for _, field := range fields {
		group := groupOf(field)
		if group == 0 {
			return false
		}
		if groups[group] > 0 {
			return false
		}
		groups[group] = 1
	}
	return len(fields) > 0
}

func validFontVariantEastAsian(value string) bool {
	fields := strings.Fields(value)
	if len(fields) == 1 && fields[0] == "normal" {
		return true
	}
	variant, width, ruby := 0, 0, 0
	for _, field := range fields {
		switch field {
		case "jis78", "jis83", "jis90", "jis04", "simplified", "traditional":
			variant++
			if variant > 1 {
				return false
			}
		case "full-width", "proportional-width":
			width++
			if width > 1 {
				return false
			}
		case "ruby":
			ruby++
			if ruby > 1 {
				return false
			}
		default:
			return false
		}
	}
	return len(fields) > 0
}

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

func expandRadiusTokens(value string) []string {
	fields := splitTopLevelSpaceTokens(strings.TrimSpace(value))
	switch len(fields) {
	case 0:
		return []string{"0px", "0px", "0px", "0px"}
	case 1:
		return []string{fields[0], fields[0], fields[0], fields[0]}
	case 2:
		return []string{fields[0], fields[1], fields[0], fields[1]}
	case 3:
		return []string{fields[0], fields[1], fields[2], fields[1]}
	default:
		return []string{fields[0], fields[1], fields[2], fields[3]}
	}
}

func borderShorthandProperty(prop string) bool {
	switch prop {
	case "border", "border-top", "border-right", "border-bottom", "border-left",
		"border-block", "border-inline", "border-block-start", "border-block-end",
		"border-inline-start", "border-inline-end":
		return true
	}
	return false
}

func splitAlphaValue(value string) (string, string, bool) {
	inner := strings.TrimPrefix(value, "alpha(")
	inner = strings.TrimSuffix(inner, ")")
	depth := 0
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '/':
			if depth == 0 {
				return strings.TrimSpace(inner[:i]), strings.TrimSpace(inner[i+1:]), true
			}
		}
	}
	return "", "", false
}

func validAlphaCalc(expr string) bool {
	clean := strings.NewReplacer("calc(", "", "min(", "", "max(", "", "clamp(", "", "sign(", "", "sibling-index(", "", "sibling-count(", "", ")", "", "alpha", "").Replace(strings.ToLower(expr))
	for i := 0; i < len(clean); i++ {
		c := clean[i]
		if c >= 'a' && c <= 'z' {
			return false
		}
	}
	return true
}

func canonicalAlphaColor(value string) string {
	if !strings.HasPrefix(value, "alpha(") {
		return value
	}
	origin, alpha, ok := splitAlphaValue(value)
	if !ok {
		return value
	}
	if strings.HasPrefix(strings.ToLower(origin), "from ") {
		innerOrigin := strings.TrimSpace(origin[len("from "):])
		lowerInner := strings.ToLower(innerOrigin)
		if strings.HasPrefix(lowerInner, "alpha(") {
			innerOrigin = canonicalAlphaColor(innerOrigin)
		} else if !strings.Contains(lowerInner, "from ") {
			innerOrigin = canonicalOpaqueColor(innerOrigin)
		}
		origin = "from " + innerOrigin
	}
	if !strings.HasPrefix(alpha, "calc(") || !strings.HasSuffix(alpha, ")") {
		return "alpha(" + origin + " / " + alpha + ")"
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(alpha, "calc("), ")")
	for _, op := range []string{" * ", " + "} {
		if idx := strings.Index(inner, op); idx >= 0 {
			left := strings.TrimSpace(inner[:idx])
			right := strings.TrimSpace(inner[idx+len(op):])
			leftHasLetter := hasASCILLetter(left)
			rightHasLetter := hasASCILLetter(right)
			if leftHasLetter && !rightHasLetter {
				inner = right + op + left
			}
		}
	}
	return "alpha(" + origin + " / calc(" + inner + "))"
}

func hasASCILLetter(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] >= 'a' && value[i] <= 'z' {
			return true
		}
	}
	return false
}

func looksColorValue(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	if lower == "currentcolor" || isSystemColor(lower) {
		return true
	}
	if _, ok := css.ParseColor(lower); ok {
		return true
	}
	for _, prefix := range []string{"rgb(", "rgba(", "hsl(", "hsla(", "hwb(", "lab(", "oklab(", "lch(", "oklch(", "color(", "color-mix(", "color-layers(", "light-dark(", "contrast-color(", "alpha("} {
		if strings.HasPrefix(lower, prefix) && strings.HasSuffix(lower, ")") {
			return true
		}
	}
	if strings.Contains(lower, "from ") && strings.HasSuffix(lower, ")") {
		return true
	}
	return false
}

func validColorLayers(value string) bool {
	inner := strings.TrimSuffix(strings.TrimPrefix(value, "color-layers("), ")")
	args := splitTopLevelComma(inner)
	if len(args) == 0 {
		return false
	}
	for _, arg := range args {
		if strings.TrimSpace(arg) == "" {
			return false
		}
	}
	start := 0
	first := strings.ToLower(strings.TrimSpace(args[0]))
	if isColorLayersBlendMode(first) {
		start = 1
	}
	if start >= len(args) {
		return false
	}
	for _, arg := range args[start:] {
		if !looksColorValue(arg) {
			return false
		}
	}
	return true
}

func isColorLayersBlendMode(value string) bool {
	switch value {
	case "normal", "multiply", "screen", "overlay", "darken", "lighten", "color-dodge", "color-burn",
		"hard-light", "soft-light", "difference", "exclusion", "hue", "saturation", "color", "luminosity":
		return true
	}
	return false
}

func validContrastColor(value string) bool {
	inner := strings.TrimSuffix(strings.TrimPrefix(value, "contrast-color("), ")")
	args := splitTopLevelComma(inner)
	if len(args) != 1 {
		return false
	}
	return looksColorValue(args[0])
}

func resolveCurrentColorToken(raw string, current css.Color) string {
	return resolveCurrentColorTokenWithString(raw, current, "")
}

func resolveCurrentColorTokenWithString(raw string, current css.Color, currentStr string) string {
	if !strings.Contains(strings.ToLower(raw), "currentcolor") {
		return raw
	}
	repl := currentStr
	if repl == "" {
		repl = cssColor(current)
	}
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(raw)), "currentcolor", repl)
}

func computedColorFunction(raw string, current css.Color) string {
	return computedColorFunctionWithCurrent(raw, current, "")
}

func computedColorFunctionWithCurrent(raw string, current css.Color, currentStr string) string {
	raw = resolveCurrentColorTokenWithString(raw, current, currentStr)
	resolved := resolveContrastColorFunctions(raw, current)
	hadContrast := resolved != raw
	if hadContrast {
		raw = resolved
	}
	lower := strings.ToLower(strings.TrimSpace(raw))
	if strings.HasPrefix(lower, "light-dark(") && strings.HasSuffix(lower, ")") {
		inner := strings.TrimSpace(raw)[len("light-dark(") : len(strings.TrimSpace(raw))-1]
		args := splitTopLevelComma(inner)
		if len(args) == 2 {
			return computedColorFunctionWithCurrent(strings.TrimSpace(args[0]), current, currentStr)
		}
	}
	if canon, canonOK := css.CanonicalComputedColor(strings.TrimSpace(raw)); canonOK {
		return canon
	}
	if strings.HasPrefix(lower, "rgb(from currentcolor") {
		return colorSRGBString(current)
	}
	if strings.HasPrefix(lower, "color(") {
		return strings.ToLower(strings.TrimSpace(raw))
	}
	if strings.HasPrefix(lower, "color-mix(") {
		if s, ok := css.ComputedColorMixString(strings.TrimSpace(raw)); ok {
			return s
		}
		if c, ok := css.ParseColor(strings.TrimSpace(raw)); ok {
			return colorSRGBString(c)
		}
	}
	if strings.Contains(lower, "from ") && isSRGBRelativeFunction(lower) {
		if c, ok := css.ParseColor(strings.TrimSpace(raw)); ok {
			return colorSRGBStringWithAlpha(c)
		}
	}
	if hadContrast {
		if c, ok := css.ParseColor(strings.TrimSpace(raw)); ok {
			return cssColor(c)
		}
	}
	return cssColor(current)
}

func isSRGBRelativeFunction(lower string) bool {
	for _, prefix := range []string{"rgb(", "rgba(", "hsl(", "hsla(", "hwb("} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func resolveContrastColorFunctions(value string, current css.Color) string {
	lower := strings.ToLower(value)
	idx := strings.Index(lower, "contrast-color(")
	if idx < 0 {
		return value
	}
	fnLen := len("contrast-color(")
	depth := 0
	end := -1
	for i := idx + fnLen - 1; i < len(value); i++ {
		switch value[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				end = i
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		return value
	}
	inner := resolveContrastColorFunctions(value[idx+fnLen:end], current)
	resolved := contrastColorFor(inner, current)
	return resolveContrastColorFunctions(value[:idx]+resolved+value[end+1:], current)
}

func contrastColorFor(inner string, current css.Color) string {
	c, ok := css.ParseColor(strings.TrimSpace(inner))
	if !ok {
		c = current
	}
	luminance := 0.2126*linearColor(c.R) + 0.7152*linearColor(c.G) + 0.0722*linearColor(c.B)
	if luminance > 0.5 {
		return "rgb(0, 0, 0)"
	}
	return "rgb(255, 255, 255)"
}

func colorSRGBString(c css.Color) string {
	return "color(srgb " + formatCSSNumber(float64(c.R)/255) + " " + formatCSSNumber(float64(c.G)/255) + " " + formatCSSNumber(float64(c.B)/255) + ")"
}

func colorSRGBStringWithAlpha(c css.Color) string {
	s := "color(srgb " + formatCSSNumber(float64(c.R)/255) + " " + formatCSSNumber(float64(c.G)/255) + " " + formatCSSNumber(float64(c.B)/255)
	if c.A != 255 {
		s += " / " + formatCSSNumber(float64(c.A)/255)
	}
	return s + ")"
}

func linearColor(channel uint8) float64 {
	v := float64(channel) / 255
	if v <= 0.03928 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func canonicalContrastColor(value string) string {
	out := value
	pos := 0
	for pos < len(out) {
		rel := strings.Index(out[pos:], "calc(")
		if rel < 0 {
			break
		}
		idx := pos + rel
		depth := 0
		end := idx + len("calc(") - 1
		for end < len(out) {
			if out[end] == '(' {
				depth++
			} else if out[end] == ')' {
				depth--
				if depth == 0 {
					end++
					break
				}
			}
			end++
		}
		if depth != 0 {
			break
		}
		expr := out[idx:end]
		if swapped, ok := css.CanonicalContextCalc(expr); ok {
			out = out[:idx] + swapped + out[end:]
			pos = idx + len(swapped)
			continue
		}
		parsed := css.ParseValue(expr)
		if parsed.Type != css.ValueFunc {
			pos = end
			continue
		}
		v, ok := css.EvalCalc(parsed.Str, 16, 1440, 900)
		if !ok {
			pos = end
			continue
		}
		replacement := "calc(" + trimFixedNumber(strconv.FormatFloat(float64(v), 'f', 4, 64)) + ")"
		out = out[:idx] + replacement + out[end:]
		pos = idx + len(replacement)
	}
	out = strings.ReplaceAll(out, "/ .", "/ 0.")
	return out
}

func isRelativeCurrentColor(value string) bool {
	if !strings.Contains(value, "from currentcolor") || !strings.HasSuffix(strings.TrimSpace(value), ")") {
		return false
	}
	for _, prefix := range []string{"rgb(", "rgba(", "hsl(", "hsla(", "hwb(", "lab(", "oklab(", "lch(", "oklch(", "color("} {
		if strings.HasPrefix(value, prefix) {
			return true
		}
	}
	return false
}

func legacyRGBMixedUnits(value string) bool {
	open := strings.IndexByte(value, '(')
	if open < 0 || !strings.HasSuffix(value, ")") {
		return false
	}
	inner := value[open+1 : len(value)-1]
	args := strings.Split(inner, ",")
	if len(args) < 3 {
		return false
	}
	percent, number := 0, 0
	for _, arg := range args[:3] {
		arg = strings.TrimSpace(arg)
		lowerArg := strings.ToLower(arg)
		if strings.HasPrefix(lowerArg, "calc(") || strings.HasPrefix(lowerArg, "min(") || strings.HasPrefix(lowerArg, "max(") || strings.HasPrefix(lowerArg, "clamp(") || strings.HasPrefix(lowerArg, "var(") {
			continue
		}
		if strings.HasSuffix(arg, "%") {
			percent++
		} else {
			number++
		}
	}
	return percent > 0 && number > 0
}

func legacyColorNumber(token string, allowPercent, allowAngle bool) bool {
	token = strings.TrimSpace(token)
	if token == "" || token == "none" {
		return false
	}
	lowerToken := strings.ToLower(token)
	if strings.HasPrefix(lowerToken, "calc(") || strings.HasPrefix(lowerToken, "min(") || strings.HasPrefix(lowerToken, "max(") || strings.HasPrefix(lowerToken, "clamp(") {
		return !legacyCalcTypeInvalid(token)
	}
	if strings.HasSuffix(token, "%") {
		if !allowPercent {
			return false
		}
		_, err := strconv.ParseFloat(token[:len(token)-1], 64)
		return err == nil
	}
	for _, unit := range []string{"deg", "grad", "rad", "turn"} {
		if strings.HasSuffix(token, unit) {
			if !allowAngle {
				return false
			}
			_, err := strconv.ParseFloat(token[:len(token)-len(unit)], 64)
			return err == nil
		}
	}
	_, err := strconv.ParseFloat(token, 64)
	return err == nil
}

func operandHasUnit(s string) bool {
	var b strings.Builder
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
			if depth == 1 {
				continue
			}
		case ')':
			if depth > 0 {
				depth--
			}
			if depth == 0 {
				continue
			}
		}
		if depth == 0 {
			b.WriteByte(s[i])
		}
	}
	flat := b.String()
	for _, unit := range []string{"deg", "grad", "rad", "turn", "px", "em", "rem", "vw", "vh", "%"} {
		if strings.Contains(flat, unit) {
			return true
		}
	}
	return false
}

func legacyCalcTypeInvalid(token string) bool {
	inner := token
	if strings.HasPrefix(strings.ToLower(inner), "calc(") && strings.HasSuffix(inner, ")") {
		inner = inner[len("calc(") : len(inner)-1]
	}
	isBinary := func(idx int) bool {
		for j := idx - 1; j >= 0; j-- {
			c := inner[j]
			if c == ' ' || c == '\t' {
				continue
			}
			return c != '(' && c != '*' && c != '/' && c != '+' && c != '-' && c != ','
		}
		return false
	}
	depth := 0
	lastBoundary := 0
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '+', '-':
			if depth == 0 && i > 0 && isBinary(i) {
				lastBoundary = i + 1
			}
		case '*', '/':
			if depth != 0 {
				continue
			}
			left := inner[lastBoundary:i]
			rightEnd := len(inner)
			d2 := 0
			for j := i + 1; j < len(inner); j++ {
				switch inner[j] {
				case '(':
					d2++
				case ')':
					if d2 > 0 {
						d2--
					}
				case '+', '-':
					if d2 == 0 && isBinary(j) {
						rightEnd = j
					}
				case '*', '/':
					if d2 == 0 {
						rightEnd = j
					}
				}
				if rightEnd != len(inner) {
					break
				}
			}
			right := inner[i+1 : rightEnd]
			if inner[i] == '*' {
				if operandHasUnit(left) && operandHasUnit(right) {
					return true
				}
			} else {
				if operandHasUnit(right) {
					return true
				}
			}
			lastBoundary = i + 1
		}
	}
	return false
}

func invalidLegacyColorSyntax(value string) bool {
	trimmed := strings.TrimSpace(strings.ToLower(css.StripComments(value)))
	open := strings.IndexByte(trimmed, '(')
	if open < 0 || !strings.HasSuffix(trimmed, ")") {
		return false
	}
	name := trimmed[:open]
	inner := trimmed[open+1 : len(trimmed)-1]
	if strings.HasPrefix(strings.TrimSpace(strings.ToLower(inner)), "from ") {
		return false
	}
	switch name {
	case "rgb", "rgba":
		return invalidLegacyRGB(inner, name == "rgba")
	case "hsl", "hsla":
		return invalidLegacyHSL(inner, name == "hsla")
	case "lab", "oklab", "lch", "oklch":
		return invalidLabFamily(inner, name)
	}
	return false
}

func splitLegacyColorArgs(inner string) ([]string, bool) {
	depth := 0
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '/':
			if depth == 0 {
				return nil, false
			}
		}
	}
	parts := splitTopLevelComma(inner)
	for _, part := range parts {
		if len(splitTopLevelSpaceTokens(strings.TrimSpace(part))) != 1 {
			return nil, false
		}
	}
	return parts, true
}

func invalidLegacyRGB(inner string, alphaAllowed bool) bool {
	if !strings.Contains(inner, ",") {
		return false
	}
	parts, ok := splitLegacyColorArgs(inner)
	if !ok {
		return true
	}
	if len(parts) != 3 && len(parts) != 4 {
		return true
	}
	percentSet := false
	percent := false
	for i, part := range parts {
		trimmedPart := strings.TrimSpace(part)
		lowerPart := strings.ToLower(trimmedPart)
		isFunc := strings.HasPrefix(lowerPart, "calc(") || strings.HasPrefix(lowerPart, "min(") || strings.HasPrefix(lowerPart, "max(") || strings.HasPrefix(lowerPart, "clamp(")
		if i < 3 {
			if !legacyColorNumber(part, true, false) {
				return true
			}
			if isFunc {
				continue
			}
			isPercent := strings.HasSuffix(trimmedPart, "%")
			if !percentSet {
				percent = isPercent
				percentSet = true
			} else if isPercent != percent {
				return true
			}
		} else if !legacyColorNumber(part, true, false) {
			return true
		}
	}
	return false
}

func invalidLegacyHSL(inner string, alphaAllowed bool) bool {
	if !strings.Contains(inner, ",") {
		return false
	}
	parts, ok := splitLegacyColorArgs(inner)
	if !ok {
		return true
	}
	if len(parts) != 3 && len(parts) != 4 {
		return true
	}
	if !legacyColorNumber(parts[0], false, true) {
		return true
	}
	for i, part := range parts[1:] {
		if i < 2 {
			lowerPart := strings.ToLower(strings.TrimSpace(part))
			isFunc := strings.HasPrefix(lowerPart, "calc(") || strings.HasPrefix(lowerPart, "min(") || strings.HasPrefix(lowerPart, "max(") || strings.HasPrefix(lowerPart, "clamp(")
			if !legacyColorNumber(part, true, false) || (!isFunc && !strings.HasSuffix(strings.TrimSpace(part), "%")) {
				return true
			}
		} else if !legacyColorNumber(part, true, false) {
			return true
		}
	}
	return false
}

func invalidLabFamily(inner string, name string) bool {
	fields := strings.Fields(inner)
	if len(fields) == 0 {
		return false
	}
	for _, field := range fields {
		if strings.Contains(field, "/") {
			return false
		}
	}
	if len(fields) == 4 {
		return true
	}
	if len(fields) != 3 {
		return false
	}
	limit := 3
	if name == "lch" || name == "oklch" {
		limit = 2
	}
	for i := 1; i < limit; i++ {
		token := strings.ToLower(fields[i])
		for _, unit := range []string{"deg", "grad", "rad", "turn"} {
			if strings.HasSuffix(token, unit) {
				return true
			}
		}
	}
	return false
}

func isRelativeOpaqueAlpha(value string) bool {
	if !strings.Contains(value, "from currentcolor") {
		return false
	}
	trimmed := strings.TrimSpace(value)
	if !strings.HasSuffix(trimmed, "/ 1)") {
		return false
	}
	for _, prefix := range []string{"rgb(", "rgba(", "hsl(", "hsla(", "hwb(", "lab(", "oklab(", "lch(", "oklch(", "color("} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return false
}

func validAlphaColor(value string) bool {
	trimmed := strings.TrimSpace(value)
	if !strings.HasPrefix(trimmed, "alpha(") || !strings.HasSuffix(trimmed, ")") {
		return false
	}
	inner := trimmed[len("alpha(") : len(trimmed)-1]
	depth := 0
	slash := -1
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '/':
			if depth == 0 {
				if slash >= 0 {
					return false
				}
				slash = i
			}
		}
	}
	if slash < 0 {
		return false
	}
	origin := strings.TrimSpace(inner[:slash])
	alpha := strings.TrimSpace(inner[slash+1:])
	if origin == "" || alpha == "" {
		return false
	}
	if strings.Contains(alpha, " ") && !strings.HasPrefix(alpha, "calc(") && !strings.HasPrefix(alpha, "min(") && !strings.HasPrefix(alpha, "max(") && !strings.HasPrefix(alpha, "clamp(") {
		return false
	}
	lowerOrigin := strings.ToLower(origin)
	if strings.HasPrefix(lowerOrigin, "from ") {
		lowerOrigin = strings.TrimSpace(lowerOrigin[len("from "):])
	} else {
		return false
	}
	if lowerOrigin == "" || lowerOrigin == "none" {
		return false
	}
	originOK := false
	if lowerOrigin == "currentcolor" {
		originOK = true
	} else if strings.HasPrefix(lowerOrigin, "alpha(") {
		originOK = validAlphaColor(lowerOrigin)
	} else if _, ok := css.ParseColor(lowerOrigin); ok {
		originOK = true
	} else {
		for _, prefix := range []string{"color-mix(", "light-dark(", "contrast-color(", "rgb(", "rgba(", "hsl(", "hsla(", "hwb(", "lab(", "oklab(", "lch(", "oklch(", "color(", "color-layers(", "palette-mix("} {
			if strings.HasPrefix(lowerOrigin, prefix) {
				originOK = true
				break
			}
		}
	}
	if !originOK {
		return false
	}
	if alpha == "none" || alpha == "alpha" {
		return true
	}
	parsed := css.ParseValue(alpha)
	switch parsed.Type {
	case css.ValueNumber:
		return true
	case css.ValuePercentage:
		return true
	case css.ValueFunc:
		if strings.HasPrefix(alpha, "calc(") || strings.HasPrefix(alpha, "min(") || strings.HasPrefix(alpha, "max(") || strings.HasPrefix(alpha, "clamp(") {
			return validAlphaCalc(alpha)
		}
		return false
	}
	return false
}

func isSystemColor(value string) bool {
	switch value {
	case "activetext", "buttonborder", "buttonface", "buttontext", "canvas", "canvastext",
		"field", "fieldtext", "graytext", "highlight", "highlighttext", "linktext",
		"mark", "marktext", "visitedtext", "selecteditem", "selecteditemtext",
		"accentcolor", "accentcolortext", "activeborder", "activecaption", "appworkspace",
		"background", "buttonhighlight", "buttonshadow", "captiontext", "inactiveborder",
		"inactivecaption", "inactivecaptiontext", "infobackground", "infotext", "menu",
		"menutext", "scrollbar", "threeddarkshadow", "threedface", "threedhighlight",
		"threedlightshadow", "threedshadow", "window", "windowframe", "windowtext":
		return true
	}
	return false
}

func canonicalHWBSignCalc(value string) string {
	inner := strings.TrimSpace(value[len("hwb(") : len(value)-1])
	fields := splitTopLevelSpaceTokens(inner)
	alphaIdx := -1
	for i, field := range fields {
		if field == "/" {
			alphaIdx = i
		}
	}
	limit := len(fields)
	if alphaIdx >= 0 {
		limit = alphaIdx
	}
	for i := 0; i < limit; i++ {
		field := fields[i]
		lowerField := strings.ToLower(field)
		if strings.HasPrefix(lowerField, "calc(") && strings.HasSuffix(field, ")") {
			fields[i] = "calc(" + swapSignMultiplication(field[len("calc("):len(field)-1]) + ")"
			continue
		}
		if i == 1 || i == 2 {
			fields[i] = strings.TrimSuffix(field, "%")
		} else if i == 0 {
			fields[i] = strings.TrimSuffix(field, "deg")
		}
	}
	if alphaIdx >= 0 && alphaIdx+1 < len(fields) {
		alpha := fields[alphaIdx+1]
		lowerAlpha := strings.ToLower(alpha)
		if strings.HasPrefix(lowerAlpha, "calc(") && strings.HasSuffix(alpha, ")") {
			fields[alphaIdx+1] = "calc(" + swapSignMultiplication(alpha[len("calc("):len(alpha)-1]) + ")"
		} else if strings.HasSuffix(alpha, "%") {
			if n, err := strconv.ParseFloat(strings.TrimSuffix(alpha, "%"), 64); err == nil {
				fields[alphaIdx+1] = strconv.FormatFloat(n/100, 'f', -1, 64)
			}
		}
	}
	return "hwb(" + strings.Join(fields, " ") + ")"
}

func canonicalHWBWithNone(value string) string {
	inner := strings.TrimSpace(value[len("hwb(") : len(value)-1])
	singleQuote := strings.ToLower(inner)
	alphaIdx := -1
	fields := splitTopLevelSpaceTokens(inner)
	for i, field := range fields {
		if field == "/" {
			alphaIdx = i
		}
	}
	_ = singleQuote
	limit := len(fields)
	if alphaIdx >= 0 {
		limit = alphaIdx
	}
	for i := 1; i < limit && i < 3; i++ {
		token := fields[i]
		if token == "none" || strings.HasSuffix(token, "%") {
			continue
		}
		if parsed := css.ParseValue(token); parsed.Type == css.ValueNumber {
			fields[i] = token + "%"
		}
	}
	return "hwb(" + strings.Join(fields, " ") + ")"
}

func hasContextDependentCalc(value string) bool {
	lower := strings.ToLower(value)
	if !strings.Contains(lower, "calc(") && !strings.Contains(lower, "sign(") && !strings.Contains(lower, "min(") && !strings.Contains(lower, "max(") && !strings.Contains(lower, "clamp(") {
		return false
	}
	for _, unit := range []string{"em", "rem", "vw", "vh", "vmin", "vmax", "svw", "svh", "svmin", "svmax", "dvw", "dvh", "dvmin", "dvmax", "lvw", "lvh", "lvmin", "lvmax", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax", "ch", "ex"} {
		if strings.Contains(lower, unit) {
			return true
		}
	}
	return false
}

func canonicalOpaqueColor(value string) string {
	trimmed := strings.TrimSpace(value)
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, "var(") {
		return value
	}
	if strings.HasPrefix(lower, "color-mix(") && !strings.Contains(lower, "var(") {
		if s, ok := css.SpecifiedColorMixStringPrecise(trimmed); ok {
			return s
		}
		return value
	}
	if strings.Contains(lower, "from ") {
		if s, ok := css.SpecifiedRelativeColorStringPrecise(trimmed); ok {
			return s
		}
		return value
	}
	if strings.HasPrefix(lower, "hwb(") {
		if strings.Contains(lower, "sign(") {
			return canonicalHWBSignCalc(trimmed)
		}
		if strings.Contains(lower, "none") {
			return canonicalHWBWithNone(trimmed)
		}
		if color, ok := css.ParseColor(trimmed); ok {
			return cssColor(color)
		}
		return value
	}
	if !strings.HasPrefix(lower, "alpha(") {
		if canon, canonOK := css.CanonicalSpecifiedColor(trimmed); canonOK {
			return canon
		}
	}
	if hasContextDependentCalc(trimmed) {
		return value
	}
	if !strings.HasPrefix(lower, "alpha(") {
		if canon, canonOK := css.CanonicalComputedColor(trimmed); canonOK {
			return canon
		}
	}
	if !strings.HasPrefix(lower, "rgb(") && !strings.HasPrefix(lower, "rgba(") && !strings.HasPrefix(lower, "hsl(") && !strings.HasPrefix(lower, "hsla(") && !strings.HasPrefix(trimmed, "#") {
		return value
	}
	if color, ok := css.ParseColor(trimmed); ok {
		return cssColor(color)
	}
	return value
}

func isInsetProperty(prop string) bool {
	switch prop {
	case "inset", "inset-block", "inset-inline",
		"inset-block-start", "inset-block-end", "inset-inline-start", "inset-inline-end":
		return true
	}
	return false
}

func canonicalInsetValue(value string) string {
	fields := splitTopLevelSpaceTokens(value)
	for i, field := range fields {
		if field == "0" {
			fields[i] = "0px"
			continue
		}
		parsed := css.ParseValue(field)
		if parsed.Type == css.ValueNumber && parsed.Num == 0 {
			fields[i] = "0px"
		}
	}
	if len(fields) == 2 && fields[0] == fields[1] {
		fields = fields[:1]
	}
	return strings.Join(fields, " ")
}

func canonicalBorderImageShorthand(value string) string {
	parts := splitTopLevelSlash(value)
	var sources, slices, repeats []string
	noneSeen, fill := false, false
	for _, token := range splitTopLevelSpaceTokens(strings.TrimSpace(parts[0])) {
		lower := strings.ToLower(token)
		switch lower {
		case "none":
			noneSeen = true
			continue
		case "stretch", "repeat", "round", "space":
			repeats = append(repeats, lower)
			continue
		case "fill":
			fill = true
			continue
		}
		if strings.HasPrefix(lower, "url(") || strings.HasPrefix(lower, "image(") || strings.Contains(lower, "gradient(") {
			sources = append(sources, token)
			continue
		}
		slices = append(slices, token)
	}
	fields := append([]string{}, sources...)
	if noneSeen && len(sources) == 0 {
		fields = append(fields, "none")
	}
	fields = append(fields, slices...)
	if fill {
		fields = append(fields, "fill")
	}
	fields = append(fields, repeats...)
	out := strings.Join(fields, " ")
	for i := 1; i < len(parts); i++ {
		out += " /"
		if trimmed := strings.TrimSpace(parts[i]); trimmed != "" {
			out += " " + trimmed
		}
	}
	return out
}

func canonicalBorderShorthand(value string) string {
	fields := splitTopLevelSpaceTokens(value)
	width, style, color := "", "", ""
	other := false
	for _, field := range fields {
		lower := strings.ToLower(field)
		switch lower {
		case "thin", "medium", "thick":
			width = field
			continue
		case "none", "hidden", "dotted", "dashed", "solid", "double", "groove", "ridge", "inset", "outset":
			style = field
			continue
		case "inherit", "initial", "unset", "revert", "revert-layer", "currentcolor":
			return value
		}
		if strings.Contains(field, "var(") || strings.Contains(field, "calc(") || strings.Contains(field, "color-mix(") || strings.Contains(field, "color-contrast(") {
			other = true
			continue
		}
		if strings.HasPrefix(field, "#") {
			if parsed, ok := css.ParseColor(field); ok {
				color = cssColor(parsed)
				continue
			}
		}
		parsed := css.ParseValue(field)
		switch parsed.Type {
		case css.ValueColor:
			color = strings.ToLower(field)
		case css.ValueLength, css.ValueNumber, css.ValueFunc:
			width = field
		default:
			other = true
		}
	}
	if other || width == "" || style == "" || color == "" {
		return value
	}
	return width + " " + style + " " + color
}

func canonicalBorderRadius(value string) string {
	horizontal, vertical := value, ""
	if i := strings.Index(value, "/"); i >= 0 {
		horizontal, vertical = strings.TrimSpace(value[:i]), strings.TrimSpace(value[i+1:])
	}
	h := expandRadiusTokens(horizontal)
	hc := collapseBox(h[0], h[1], h[2], h[3])
	if strings.TrimSpace(vertical) == "" {
		return hc
	}
	v := expandRadiusTokens(vertical)
	vc := collapseBox(v[0], v[1], v[2], v[3])
	if hc == vc {
		return hc
	}
	return hc + " / " + vc
}

func canonicalBackgroundSizeSpecified(value string) string {
	if isWideKeywordValue(value) {
		return value
	}
	layers := splitTopLevelComma(value)
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		fields := splitTopLevelSpaceTokens(layer)
		switch len(fields) {
		case 0:
			out = append(out, "auto")
		case 1:
			switch fields[0] {
			case "contain", "cover", "auto":
				out = append(out, fields[0])
			default:
				out = append(out, fields[0]+" auto")
			}
		default:
			if fields[0] == fields[1] && fields[0] == "auto" {
				out = append(out, "auto")
			} else {
				out = append(out, fields[0]+" "+fields[1])
			}
		}
	}
	return strings.Join(out, ", ")
}

func canonicalBackgroundSize(value string, fontSize ...float32) string {
	layers := splitTopLevelComma(value)
	out := make([]string, 0, len(layers))
	for _, layer := range layers {
		fields := splitTopLevelSpaceTokens(layer)
		switch len(fields) {
		case 0:
			out = append(out, "auto")
		case 1:
			switch fields[0] {
			case "contain", "cover":
				out = append(out, fields[0])
			case "auto":
				out = append(out, "auto")
			default:
				out = append(out, canonicalSizeComponent(fields[0], fontSize)+" auto")
			}
		default:
			if fields[0] == fields[1] && fields[0] == "auto" {
				out = append(out, "auto")
			} else {
				out = append(out, canonicalSizeComponent(fields[0], fontSize)+" "+canonicalSizeComponent(fields[1], fontSize))
			}
		}
	}
	return strings.Join(out, ", ")
}

func insetComputedValue(has, pct bool, calc string, v float32) string {
	if !has {
		return "auto"
	}
	if calc != "" {
		return calc
	}
	if pct {
		return formatCSSNumber(float64(-10000-v)) + "%"
	}
	return px(v)
}

func visibleBorderWidth(width float32, style string) float32 {
	if style == "none" || style == "hidden" {
		return 0
	}
	if width < 0 {
		return 0
	}
	return width
}
func collapseBox(top, right, bottom, left string) string {
	if top == bottom && right == left {
		if top == right {
			return top
		}
		return top + " " + right
	}
	if right == left {
		return top + " " + right + " " + bottom
	}
	return top + " " + right + " " + bottom + " " + left
}

func borderRadiusShorthand(cs *style.ComputedStyle) string {
	horizontal := collapseBox(
		radiusComponent(cs, 0, 0),
		radiusComponent(cs, 1, 0),
		radiusComponent(cs, 2, 0),
		radiusComponent(cs, 3, 0),
	)
	vertical := collapseBox(
		radiusComponent(cs, 0, 1),
		radiusComponent(cs, 1, 1),
		radiusComponent(cs, 2, 1),
		radiusComponent(cs, 3, 1),
	)
	if horizontal == vertical {
		return horizontal
	}
	return horizontal + " / " + vertical
}

func backgroundPositionValue(cs *style.ComputedStyle) string {
	var rare style.RareStyle
	if cs != nil && cs.Rare != nil {
		rare = *cs.Rare
	}
	if rare.BackgroundPositionRaw != "" {
		return canonicalBackgroundPositionComputed(rare.BackgroundPositionRaw, cs.FontSize)
	}
	xSet := cs.BgPosXPct || cs.BackgroundPosX != 0 || cs.BackgroundPosXMode != style.BgPosStart
	ySet := cs.BgPosYPct || cs.BackgroundPosY != 0 || cs.BackgroundPosYMode != style.BgPosStart
	if !xSet && !ySet {
		return "0% 0%"
	}
	x, y := "50%", "50%"
	if xSet {
		if cs.BgPosXPct {
			x = formatCSSNumber(float64(cs.BackgroundPosX)*100) + "%"
		} else {
			x = px(cs.BackgroundPosX)
		}
	}
	if ySet {
		if cs.BgPosYPct {
			y = formatCSSNumber(float64(cs.BackgroundPosY)*100) + "%"
		} else {
			y = px(cs.BackgroundPosY)
		}
	}
	return x + " " + y
}

func backgroundSizeValue(cs *style.ComputedStyle) string {
	var rare style.RareStyle
	if cs != nil && cs.Rare != nil {
		rare = *cs.Rare
	}
	if rare.BackgroundSizeRaw != "" {
		return canonicalBackgroundSize(rare.BackgroundSizeRaw, cs.FontSize)
	}
	if cs.BgSizeW == 0 && cs.BgSizeH == 0 {
		return "auto"
	}
	w := "auto"
	h := "auto"
	if cs.BgSizeW != 0 || cs.BgSizeWPct {
		if cs.BgSizeWPct {
			w = formatCSSNumber(float64(cs.BgSizeW)*100) + "%"
		} else {
			w = px(cs.BgSizeW)
		}
	}
	if cs.BgSizeH != 0 || cs.BgSizeHPct {
		if cs.BgSizeHPct {
			h = formatCSSNumber(float64(cs.BgSizeH)*100) + "%"
		} else {
			h = px(cs.BgSizeH)
		}
	}
	return w + " " + h
}

func borderCornerRadius(cs *style.ComputedStyle, corner int) string {
	x, y := radiusComponent(cs, corner, 0), radiusComponent(cs, corner, 1)
	if x == y {
		return x
	}
	return x + " " + y
}

func radiusComponent(cs *style.ComputedStyle, corner, axis int) string {
	v := cs.BorderRadius[corner][axis]
	if cs.BorderRadiusPct[corner][axis] {
		if v <= -9000 {
			v = -10000 - v
		}
		return formatCSSNumber(float64(v)) + "%"
	}
	if v < 0 {
		v = 0
	}
	return px(v)
}

func boxShadowValue(cs *style.ComputedStyle) string {
	shadows := cs.BoxShadow
	if len(shadows) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(shadows))
	for _, shadow := range shadows {
		part := ""
		color := shadow.Color
		if shadow.ColorIsCurrent {
			color = cs.Color
		}
		part += cssColor(color) + " " + px(shadow.OffsetX) + " " + px(shadow.OffsetY) + " " + px(shadow.Blur) + " " + px(shadow.Spread)
		if shadow.Inset {
			part += " inset"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, ", ")
}

func textShadowValue(shadows []css.TextShadow) string {
	if len(shadows) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(shadows))
	for _, shadow := range shadows {
		parts = append(parts, cssColor(shadow.Color)+" "+px(shadow.OffsetX)+" "+px(shadow.OffsetY)+" "+px(shadow.Blur))
	}
	return strings.Join(parts, ", ")
}

func spacingValue(value float32) string {
	if value == 0 {
		return "normal"
	}
	return px(value)
}

func counterRawValue(raw string, def int, parsed map[string]int) string {
	if len(parsed) == 0 {
		return "none"
	}
	fields := strings.Fields(raw)
	if len(fields) == 0 || strings.EqualFold(raw, "none") || strings.Contains(strings.ToLower(raw), "calc(") {
		return counterValue(parsed)
	}
	var parts []string
	for i := 0; i < len(fields); {
		name := fields[i]
		i++
		value := def
		if i < len(fields) {
			if n, err := strconv.Atoi(fields[i]); err == nil {
				value = n
				i++
			}
		}
		parts = append(parts, name+" "+strconv.Itoa(value))
	}
	if len(parts) == 0 {
		return counterValue(parsed)
	}
	return strings.Join(parts, " ")
}

func counterValue(counters map[string]int) string {
	if len(counters) == 0 {
		return "none"
	}
	names := make([]string, 0, len(counters))
	for name := range counters {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, name+" "+strconv.Itoa(counters[name]))
	}
	return strings.Join(parts, " ")
}

func fontVariantValue(cs *style.ComputedStyle) string {
	var rare style.RareStyle
	if cs != nil && cs.Rare != nil {
		rare = *cs.Rare
	}
	if rare.FontVariant != "" && rare.FontVariant != "normal" {
		return rare.FontVariant
	}
	tokens := make([]string, 0, 4)
	for _, value := range []string{rare.FontVariantLigatures, rare.FontVariantCaps, cs.FontVariantNumeric, rare.FontVariantEastAsian, rare.FontVariantAlternates, rare.FontVariantPosition, rare.FontVariantEmoji} {
		value = strings.TrimSpace(value)
		if value != "" && value != "normal" {
			tokens = append(tokens, value)
		}
	}
	if len(tokens) == 0 {
		return "normal"
	}
	return strings.Join(tokens, " ")
}

func trimFixedNumber(value string) string {
	if strings.Contains(value, ".") {
		value = strings.TrimRight(value, "0")
		value = strings.TrimSuffix(value, ".")
	}
	if value == "" || value == "-" {
		return "0"
	}
	return value
}

func evaluateUnitlessSetting(value string) string {
	lower := strings.ToLower(value)
	if strings.HasPrefix(lower, "calc(") && strings.HasSuffix(value, ")") {
		inner := evalFontWidthSign(value[len("calc(") : len(value)-1])
		inner = strings.ReplaceAll(inner, "px", "")
		inner = strings.ReplaceAll(inner, " ", "")
		if v, ok := css.EvalCalc("calc("+inner+")", 16, 0, 0); ok {
			return trimFixedNumber(strconv.FormatFloat(float64(v), 'f', 4, 32))
		}
	}
	parsed := css.ParseValue(value)
	if parsed.Type == css.ValueFunc {
		if v, ok := css.EvalFuncWithRem(parsed.Func, parsed.Str, 0, 16, 1440, 900); ok {
			return trimFixedNumber(strconv.FormatFloat(float64(v), 'f', 4, 32))
		}
	}
	for _, unit := range []string{"%", "px", "em", "rem", "vw", "vh", "vmin", "vmax", "cqw", "cqh", "cqi", "cqb", "ch", "ex", "cm", "mm", "in", "pt", "pc"} {
		if strings.Contains(lower, unit) {
			return value
		}
	}
	return value
}

func fontSettingsValue(value string, variation bool) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "initial" || value == "unset" || value == "inherit" || strings.EqualFold(value, "normal") {
		return "normal"
	}
	type setting struct {
		tag   string
		value string
	}
	var settings []setting
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		var tag, rest string
		if len(part) >= 2 && (part[0] == '"' || part[0] == '\'') {
			quote := part[0]
			end := strings.IndexByte(part[1:], quote)
			if end < 0 {
				continue
			}
			tag = part[1 : 1+end]
			rest = strings.TrimSpace(part[end+2:])
		} else {
			fields := strings.Fields(part)
			if len(fields) == 0 {
				continue
			}
			tag = fields[0]
			rest = strings.Join(fields[1:], " ")
		}
		if len(tag) != 4 {
			continue
		}
		settings = append(settings, setting{tag: tag, value: rest})
	}
	if len(settings) == 0 {
		return value
	}
	merged := make(map[string]string, len(settings))
	for _, item := range settings {
		merged[item.tag] = item.value
	}
	tags := make([]string, 0, len(merged))
	for tag := range merged {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	parts := make([]string, 0, len(tags))
	for _, tag := range tags {
		item := setting{tag: tag, value: merged[tag]}
		text := "\"" + escapeFontTag(item.tag) + "\""
		item.value = strings.ToLower(item.value)
		if item.value == "on" {
			item.value = ""
		} else if item.value == "off" {
			item.value = "0"
		}
		if item.value != "" && (variation || item.value != "1") {
			text += " " + evaluateUnitlessSetting(item.value)
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, ", ")
}

func (s *Session) pseudoStyleValues(n *dom.Node, pseudo string) map[string]string {
	if s == nil || n == nil || pseudo == "" || n.Doc != s.Doc {
		return nil
	}
	s.refreshStylesForCSSOMRead()
	cs, ok := s.pseudoStyleForRead(n, pseudo)
	if !ok {
		return nil
	}
	values := styleValuesFrom(cs, 0, 0, false)
	if values == nil {
		return nil
	}
	if cs.TextTransform != "" {
		values["text-transform"] = cs.TextTransform
	}
	if text := style.PseudoContentValue(pseudo, cs, s.pseudoAttrLookup(n), s.resolveContentURLRef); text != "" {
		values["content"] = text
	}
	if _, ok := values["width"]; !ok {
		values["width"] = "auto"
	}
	if _, ok := values["height"]; !ok {
		values["height"] = "auto"
	}
	if parent := s.Styles[n.ID]; parent != nil {
		for name, value := range parent.Custom {
			if _, exists := values[name]; !exists && strings.HasPrefix(name, "--") {
				values[name] = value
			}
		}
	}
	if pseudo == "backdrop" {
		values["position"] = "fixed"
		if !cs.HasTop {
			values["top"] = "0px"
		}
		if !cs.HasRight {
			values["right"] = "0px"
		}
		if !cs.HasBottom {
			values["bottom"] = "0px"
		}
		if !cs.HasLeft {
			values["left"] = "0px"
		}
	}
	if pseudo == "first-line" {
		values["width"] = "auto"
		values["height"] = "auto"
		values["opacity"] = "1"
		values["visibility"] = "visible"
	}
	return values
}

func (s *Session) pseudoStyleForRead(n *dom.Node, pseudo string) (*style.ComputedStyle, bool) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if cs := s.PseudoStyles[style.PseudoKey{NodeID: n.ID, Pseudo: pseudo}]; cs != nil {
		return cs, true
	}
	return s.styleResolver.PseudoStyleForRead(n, pseudo, s.Styles, s.customFonts)
}

func (s *Session) pseudoAttrLookup(n *dom.Node) func(string) (string, bool) {
	if n == nil {
		return nil
	}
	return func(name string) (string, bool) {
		if !n.HasAttribute(name) {
			return "", false
		}
		return n.GetAttribute(name), true
	}
}

func (s *Session) resolveContentURLRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	base := s.documentBase()
	if base == "" {
		return ref
	}
	b, err := url.Parse(base)
	if err != nil {
		return ref
	}
	r, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return b.ResolveReference(r).String()
}

func (s *Session) refreshStylesForCSSOMRead() {
	if s == nil {
		return
	}
	s.clearDetachedFocus()
	if err := s.flushCSSOMStyles(false); err != nil {
		return
	}
	s.opMu.Lock()
	focusPending := s.focusStylePending
	if focusPending {
		s.focusStylePending = false
	}
	s.opMu.Unlock()
	full := s.Doc != nil && s.Doc.FullStyleDirty
	if focusPending || s.HasPendingDOMMutation() || full {
		s.styleDirty.Store(true)
	}
	if !s.styleDirty.Swap(false) {
		return
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.styleResolver == nil || s.Doc == nil {
		return
	}
	if s.PseudoStyles == nil {
		s.PseudoStyles = make(map[style.PseudoKey]*style.ComputedStyle)
	}
	if delta, ok := s.styleResolver.ResolveViewportIncrementalDelta(s.Doc, s.styleViewport(), s.customFonts, s.Styles, s.PseudoStyles); ok {
		s.syncTransitions(delta.PreviousStyles, s.Styles, time.Now())
		s.workCounts.styleResolves.Add(1)
		s.workCounts.styleNodeVisits.Add(uint64(delta.Visited))
	} else {
		styles := s.styleResolver.ResolveViewport(s.Doc, s.styleViewport(), s.customFonts)
		pseudos := s.styleResolver.ResolvePseudoElements(s.Doc, styles, s.customFonts)
		s.syncTransitions(s.Styles, styles, time.Now())
		s.Styles = styles
		s.PseudoStyles = pseudos
		s.workCounts.styleResolves.Add(1)
		s.workCounts.styleNodeVisits.Add(uint64(len(styles)))
	}
}

func (s *Session) cssomOverlaySnapshot() js.CSSOMOverlay {
	if s == nil {
		return js.CSSOMOverlay{}
	}
	if s.cssomOverlay != nil {
		return s.cssomOverlay()
	}
	if s.jsRT == nil {
		return js.CSSOMOverlay{}
	}
	return s.jsRT.CSSOMOverlaySnapshot()
}

func (s *Session) cssomMutationChanged() {
	if s == nil {
		return
	}
	s.styleDirty.Store(true)
	s.layoutDirty.Store(true)
}

func (s *Session) flushCSSOMStyles(relayout bool) error {
	if s == nil || s.jsRT == nil || s.Doc == nil {
		return nil
	}
	if s.jsRT.CSSOMRevision() == s.cssomRevision {
		if !s.loadSheetsInstalled {
			if relayout && s.layoutDirty.Load() && s.Arena != nil {
				s.opMu.Lock()
				w := s.viewportW
				s.opMu.Unlock()
				return s.Reflow(w)
			}
			return nil
		}
		s.opMu.Lock()
		unchanged := s.Doc.StylesheetSeq() == s.styleDOMSeqInstalled.Load() && s.styleInstalled.dom != "" && s.mediaOptions() == s.styleInstalled.media
		w := s.viewportW
		s.opMu.Unlock()
		if unchanged {
			if relayout && s.layoutDirty.Load() && s.Arena != nil {
				return s.Reflow(w)
			}
			return nil
		}
	}
	if !s.opMu.TryLock() {
		s.styleDirty.Store(true)
		s.layoutDirty.Store(true)
		return nil
	}
	overlay := s.cssomOverlaySnapshot()
	domDue := false
	domSignature := s.styleInstalled
	if s.loadSheetsInstalled {
		domSeq := s.Doc.StylesheetSeq()
		domSig := s.styleInstalled.dom
		if domSeq != s.styleDOMSeqInstalled.Load() || domSig == "" {
			domSig = stylesheetDOMSignature(s.Doc)
			s.styleDOMSeqInstalled.Store(domSeq)
		}
		domSignature = styleInstall{dom: domSig, media: s.mediaOptions()}
		domDue = domSignature != s.styleInstalled
	}
	if overlay.Revision == s.cssomRevision && !domDue {
		w := s.viewportW
		needReflow := relayout && s.layoutDirty.Load() && s.Arena != nil
		s.opMu.Unlock()
		if needReflow {
			return s.Reflow(w)
		}
		return nil
	}
	sheets, err := s.collectCSSOMSheets(overlay)
	if err != nil {
		s.cssomRevision = overlay.Revision
		if s.loadSheetsInstalled {
			s.styleInstalled = domSignature
		}
		s.opMu.Unlock()
		s.recordScriptError(err)
		return err
	}
	resolver := style.NewResolver(sheets)
	styles := resolver.ResolveViewport(s.Doc, s.styleViewport(), s.customFonts)
	pseudoStyles := resolver.ResolvePseudoElements(s.Doc, styles, s.customFonts)
	s.syncTransitions(s.Styles, styles, time.Now())
	s.sheets = sheets
	s.styleResolver = resolver
	s.Styles = styles
	s.PseudoStyles = pseudoStyles
	s.cssomRevision = overlay.Revision
	if s.loadSheetsInstalled {
		s.styleInstalled = domSignature
	}
	s.workCounts.styleResolves.Add(1)
	s.workCounts.styleNodeVisits.Add(uint64(len(styles)))
	s.styleDirty.Store(false)
	s.layoutDirty.Store(true)
	layoutPending := relayout && s.Arena != nil
	viewportW := s.viewportW
	previousFonts := s.customFonts
	s.opMu.Unlock()
	s.loadFonts(sheets)
	if s.deferFonts && s.loadSheetsInstalled && len(s.pendingFonts) > 0 {
		s.LoadDeferredFonts(nil)
	}
	s.opMu.Lock()
	if s.customFonts != previousFonts {
		styles := resolver.ResolveViewport(s.Doc, s.styleViewport(), s.customFonts)
		s.syncTransitions(s.Styles, styles, time.Now())
		s.Styles = styles
		s.PseudoStyles = resolver.ResolvePseudoElements(s.Doc, s.Styles, s.customFonts)
		s.workCounts.styleResolves.Add(1)
		s.workCounts.styleNodeVisits.Add(uint64(len(s.Styles)))
	}
	s.opMu.Unlock()
	s.loadImages()
	if layoutPending {
		return s.Reflow(viewportW)
	}
	return nil
}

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
		case "xx-small", "x-small", "small", "medium", "large", "x-large", "xx-large", "xxx-large", "smaller", "larger", "math":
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
		return validContentValue(value)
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
		case "xx-small", "x-small", "small", "medium", "large", "x-large", "xx-large", "xxx-large", "smaller", "larger", "math":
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

func (s *Session) admitCSSOMText(text string) error {
	budget := &cssBudget{}
	if err := budget.check(text, false); err != nil {
		return err
	}
	sheet := css.ParseWithOptions(text, s.mediaOptions())
	selectors, declarations := 0, 0
	for _, rule := range sheet.Rules {
		selectors += len(rule.Selectors)
		declarations += len(rule.Declarations)
	}
	if selectors > MaxCSSSelectors {
		return fmt.Errorf("CSS selector count limit exceeded (%d)", MaxCSSSelectors)
	}
	if declarations > MaxCSSDeclarations {
		return fmt.Errorf("CSS declaration limit exceeded (%d)", MaxCSSDeclarations)
	}
	stats, err := walkDocument(s.Doc, nil)
	if err != nil {
		return err
	}
	work := int64(0)
	for _, rule := range sheet.Rules {
		for _, declaration := range rule.Declarations {
			work += int64(1 + len(declaration.Property) + len(declaration.Value))
		}
		for _, selector := range rule.Selectors {
			cost, err := selectorCost(selector, stats.depth, stats.siblings)
			if err != nil {
				return err
			}
			work += cost * selectorFanOut(selector, stats)
		}
	}
	if work > MaxStyleWork {
		return fmt.Errorf("CSS style work limit exceeded (%d)", MaxStyleWork)
	}
	return nil
}

func (s *Session) collectCSSOMSheets(overlay js.CSSOMOverlay) ([]*css.Stylesheet, error) {
	domSeq := atomic.LoadUint64(&s.styleDOMSeq)
	var budget *cssBudget
	var stats documentStats
	if s.cssomStatsOK && s.cssomStatsDoc == s.Doc && s.cssomStatsSeq == domSeq {
		copied := s.cssomInlineBudgetCache
		budget = &copied
		stats = s.cssomStatsCache
	} else {
		budget = &cssBudget{}
		var err error
		stats, err = walkDocumentWithScratch(s.Doc, &s.cssomWalkScratch, func(n *dom.Node) error {
			for _, attribute := range n.Attr {
				if strings.EqualFold(attribute.Name, "style") {
					if err := budget.check(attribute.Value, true); err != nil {
						return err
					}
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		s.cssomStatsCache = stats
		s.cssomInlineBudgetCache = *budget
		s.cssomStatsSeq = domSeq
		s.cssomStatsDoc = s.Doc
		s.cssomStatsOK = true
	}
	all := make([]cssSource, 0, len(s.authorCSS)+len(overlay.Sheets)+8)
	for _, source := range s.authorCSS {
		all = append(all, cssSource{text: source})
	}
	seen := make(map[string]bool)
	deadline := time.Now().Add(CSSFetchBudget)
	linker := s.cssomCSSLinker(deadline)
	for _, sheet := range overlay.Sheets {
		if !sheet.Apply || sheet.Disabled || !css.MatchMediaWithOptions(sheet.Media, s.mediaOptions()) {
			continue
		}
		base := strings.TrimSpace(sheet.BaseURL)
		if base == "" {
			base = s.linkBase
		}
		if sheet.Linked {
			abs, resolved := resolveSubresourceURL(s.linkBase, base)
			if !resolved && strings.HasPrefix(strings.ToLower(base), "data:") && strings.TrimSpace(sheet.Text) != "" {
				abs, resolved = base, true
				sheet.Overlay = true
			}
			if !resolved {
				if bad, mixed := mixedContentURL(s.linkBase, base); mixed {
					s.reportMixed(MixedContentStylesheet, bad)
				}
				continue
			}
			if !seen[abs] {
				seen[abs] = true
			}
			text := sheet.Text
			if !sheet.Overlay {
				var ok bool
				text, ok = cssSheetText(linker, s.linkBase, abs, s.sub, s.cssText)
				if !ok {
					continue
				}
			}
			rawText := text
			if cached, ok := s.cssText.lookupExpanded(rawText, abs); ok {
				text = cached
			} else {
				text = absolutizeCSSURLs(rawText, abs)
				text = expandCSSImports(linker, abs, text, seen, s.sub, s.cssText, 1, s.reportMixed)
				s.cssText.storeExpanded(rawText, abs, text)
			}
			all = append(all, cssSource{text: text, remote: true})
			continue
		}
		text := sheet.Text
		if cached, ok := s.cssText.lookupExpanded(sheet.Text, base); ok {
			text = cached
		} else {
			text = absolutizeCSSURLs(sheet.Text, base)
			text = expandCSSImports(linker, base, text, seen, s.sub, s.cssText, 1, s.reportMixed)
			s.cssText.storeExpanded(sheet.Text, base, text)
		}
		all = append(all, cssSource{text: text})
	}
	return parseCSSOMSources(all, stats, budget, s.mediaOptions(), s.cssText)
}

func parseCSSOMSources(all []cssSource, stats documentStats, budget *cssBudget, mediaOpts css.MediaOptions, cache *cssTextCache) ([]*css.Stylesheet, error) {
	sheets := make([]*css.Stylesheet, 0, len(all))
	work := int64(0)
	declarations := 0
	for _, source := range all {
		if err := budget.checkCached(source.text, false, cache); err != nil {
			if source.remote {
				continue
			}
			return nil, err
		}
		var sheet *css.Stylesheet
		if cached, ok := cache.lookupParsed(source.text, mediaOpts); ok {
			cp := *cached
			sheet = &cp
		} else {
			parsed := css.ParseWithOptions(source.text, mediaOpts)
			cache.storeParsed(source.text, mediaOpts, parsed)
			cp := *parsed
			sheet = &cp
		}
		kept := make([]css.Rule, 0, len(sheet.Rules))
		reject := false
		for _, rule := range sheet.Rules {
			if reject {
				break
			}
			budget.selectors += len(rule.Selectors)
			declarations += len(rule.Declarations)
			if budget.selectors > MaxCSSSelectors || declarations > MaxCSSDeclarations {
				if source.remote {
					reject = true
					continue
				}
				if budget.selectors > MaxCSSSelectors {
					return nil, fmt.Errorf("CSS selector count limit exceeded (%d)", MaxCSSSelectors)
				}
				return nil, fmt.Errorf("CSS declaration limit exceeded (%d)", MaxCSSDeclarations)
			}
			declarationCost := int64(0)
			for _, declaration := range rule.Declarations {
				declarationCost += int64(1 + len(declaration.Property) + len(declaration.Value))
			}
			work += declarationCost
			bad := false
			for _, selector := range rule.Selectors {
				cost, err := selectorCost(selector, stats.depth, stats.siblings)
				if err != nil {
					if source.remote {
						bad = true
						break
					}
					return nil, err
				}
				work += cost * selectorFanOut(selector, stats)
			}
			if bad {
				continue
			}
			if work > MaxStyleWork {
				break
			}
			kept = append(kept, rule)
		}
		if reject {
			continue
		}
		sheet.Rules = kept
		sheets = append(sheets, sheet)
	}
	return sheets, nil
}

func (s *Session) appendAdoptedSheets(sheets []*css.Stylesheet, overlay js.CSSOMOverlay) ([]*css.Stylesheet, error) {
	adopted := make([]cssSource, 0, len(overlay.Sheets))
	for _, sheet := range overlay.Sheets {
		if !sheet.Constructed || !sheet.Apply || sheet.Disabled || !css.MatchMediaWithOptions(sheet.Media, s.mediaOptions()) {
			continue
		}
		base := strings.TrimSpace(sheet.BaseURL)
		if base == "" {
			base = s.linkBase
		}
		adopted = append(adopted, cssSource{text: absolutizeCSSURLs(sheet.Text, base)})
	}
	if len(adopted) == 0 {
		return sheets, nil
	}
	stats, err := walkDocument(s.Doc, nil)
	if err != nil {
		return nil, err
	}
	extra, err := parseCSSOMSources(adopted, stats, &cssBudget{}, s.mediaOptions(), s.cssText)
	if err != nil {
		return nil, err
	}
	return append(sheets, extra...), nil
}

func (s *Session) cssomCSSLinker(deadline time.Time) CSSLinker {
	return func(base, href string) (string, error) {
		if s.linker == nil || time.Now().After(deadline) {
			return "", fmt.Errorf("CSS stylesheet fetch unavailable")
		}
		if s.jsRT != nil && !s.jsRT.AllowsStyleSheetURL(href) {
			return "", fmt.Errorf("CSS stylesheet blocked by CSP")
		}
		return s.linker(base, href)
	}
}

func marginComputedValue(v float32, auto bool) string {
	if auto {
		return "auto"
	}
	if v < -9000 {
		return formatCSSNumber(float64(-10000-v)) + "%"
	}
	return px(v)
}

func px(v float32) string {
	if v == 0 {
		return "0px"
	}
	f := float64(v)
	if f == float64(int64(f)) && f >= -1e9 && f <= 1e9 {
		return strconv.FormatInt(int64(f), 10) + "px"
	}
	return strconv.FormatFloat(f, 'f', -1, 32) + "px"
}

func formatCSSNumber(v float64) string {
	if v == float64(int64(v)) && v >= -1e9 && v <= 1e9 {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 32)
}

func cssColor(c css.Color) string {
	if c.A == 255 {
		return "rgb(" + strconv.Itoa(int(c.R)) + ", " + strconv.Itoa(int(c.G)) + ", " + strconv.Itoa(int(c.B)) + ")"
	}
	return "rgba(" + strconv.Itoa(int(c.R)) + ", " + strconv.Itoa(int(c.G)) + ", " + strconv.Itoa(int(c.B)) + ", " + formatAlphaByte(c.A) + ")"
}

func displayKeyword(d style.Display) string {
	switch d {
	case style.DisplayNone:
		return "none"
	case style.DisplayBlock:
		return "block"
	case style.DisplayInline:
		return "inline"
	case style.DisplayInlineBlock:
		return "inline-block"
	case style.DisplayFlex:
		return "flex"
	case style.DisplayInlineFlex:
		return "inline-flex"
	case style.DisplayListItem:
		return "list-item"
	case style.DisplayInlineListItem:
		return "inline list-item"
	case style.DisplayTable:
		return "table"
	case style.DisplayInlineTable:
		return "inline-table"
	case style.DisplayTableRow:
		return "table-row"
	case style.DisplayTableCell:
		return "table-cell"
	case style.DisplayTableRowGroup:
		return "table-row-group"
	case style.DisplayTableHeaderGroup:
		return "table-header-group"
	case style.DisplayTableFooterGroup:
		return "table-footer-group"
	case style.DisplayTableColumn:
		return "table-column"
	case style.DisplayTableColumnGroup:
		return "table-column-group"
	case style.DisplayTableCaption:
		return "table-caption"
	case style.DisplayGrid:
		return "grid"
	case style.DisplayInlineGrid:
		return "inline-grid"
	case style.DisplayContents:
		return "contents"
	}
	return ""
}

func positionKeyword(p style.Position) string {
	switch p {
	case style.PositionStatic:
		return "static"
	case style.PositionRelative:
		return "relative"
	case style.PositionAbsolute:
		return "absolute"
	case style.PositionFixed:
		return "fixed"
	case style.PositionSticky:
		return "sticky"
	}
	return ""
}

func floatKeyword(f style.Float) string {
	switch f {
	case style.FloatNone:
		return "none"
	case style.FloatLeft:
		return "left"
	case style.FloatRight:
		return "right"
	}
	return ""
}

func clearKeyword(c style.Clear) string {
	switch c {
	case style.ClearNone:
		return "none"
	case style.ClearLeft:
		return "left"
	case style.ClearRight:
		return "right"
	case style.ClearBoth:
		return "both"
	}
	return ""
}

func overflowKeyword(o style.Overflow) string {
	switch o {
	case style.OverflowVisible:
		return "visible"
	case style.OverflowHidden:
		return "hidden"
	case style.OverflowScroll:
		return "scroll"
	case style.OverflowAuto:
		return "auto"
	case style.OverflowClip:
		return "clip"
	}
	return ""
}

func boxSizingKeyword(b style.BoxSizing) string {
	switch b {
	case style.BoxSizingContentBox:
		return "content-box"
	case style.BoxSizingBorderBox:
		return "border-box"
	}
	return ""
}

func textAlignKeyword(t style.TextAlign) string {
	switch t {
	case style.TextAlignStart:
		return "start"
	case style.TextAlignLeft:
		return "left"
	case style.TextAlignRight:
		return "right"
	case style.TextAlignCenter:
		return "center"
	case style.TextAlignJustify:
		return "justify"
	}
	return ""
}

func whiteSpaceKeyword(w style.WhiteSpace) string {
	switch w {
	case style.WhiteSpaceNormal:
		return "normal"
	case style.WhiteSpaceNowrap:
		return "nowrap"
	case style.WhiteSpacePre:
		return "pre"
	case style.WhiteSpacePrewrite:
		return "pre-wrap"
	case style.WhiteSpacePreline:
		return "pre-line"
	}
	return ""
}

func computedFontStyle(cs *style.ComputedStyle) string {
	raw := strings.ToLower(strings.Join(strings.Fields(cs.FontStyleRaw), " "))
	if raw == "" {
		return fontStyleKeyword(cs.FontStyle)
	}
	if raw == "italic" || raw == "normal" {
		return raw
	}
	if !strings.HasPrefix(raw, "oblique") {
		return fontStyleKeyword(cs.FontStyle)
	}
	angle := strings.TrimSpace(strings.TrimPrefix(raw, "oblique"))
	if angle == "" {
		return "oblique"
	}
	parts := strings.Fields(angle)
	if strings.HasPrefix(angle, "calc(") {
		parts = []string{angle}
	}
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		value, ok := obliqueAngleDegrees(part)
		if !ok {
			return "oblique " + angle
		}
		if value > 90 {
			value = 90
		}
		if value < -90 {
			value = -90
		}
		out = append(out, formatCSSNumber(value)+"deg")
	}
	if len(out) == 1 && out[0] == "0deg" {
		return "normal"
	}
	return "oblique " + strings.Join(out, " ")
}

func obliqueAngleDegrees(token string) (float64, bool) {
	token = strings.TrimSpace(strings.ToLower(token))
	if strings.HasPrefix(token, "calc(") {
		return css.EvalAngleDegrees(token)
	}
	unit := "deg"
	for _, candidate := range []string{"grad", "rad", "turn", "deg"} {
		if strings.HasSuffix(token, candidate) {
			unit = candidate
			token = strings.TrimSuffix(token, candidate)
			break
		}
	}
	n, err := strconv.ParseFloat(token, 64)
	if err != nil {
		return 0, false
	}
	switch unit {
	case "grad":
		return n * 0.9, true
	case "rad":
		return n * 180 / 3.141592653589793, true
	case "turn":
		return n * 360, true
	}
	return n, true
}

func fontStyleKeyword(f style.FontStyle) string {
	switch f {
	case style.FontStyleNormal:
		return "normal"
	case style.FontStyleItalic:
		return "italic"
	case style.FontStyleOblique:
		return "oblique"
	}
	return ""
}

func canonicalBorderSpacingSpecified(value string) string {
	fields := splitTopLevelSpaceTokens(value)
	for i, field := range fields {
		fields[i] = canonicalBorderSpacingToken(field)
	}
	return strings.Join(fields, " ")
}

func canonicalBorderSpacingToken(field string) string {
	lower := strings.ToLower(field)
	if !strings.HasPrefix(lower, "calc(") || !strings.HasSuffix(field, ")") {
		return field
	}
	inner := field[len("calc(") : len(field)-1]
	for _, op := range []string{" + ", " - "} {
		idx := strings.Index(inner, op)
		if idx < 0 {
			continue
		}
		left := strings.TrimSpace(inner[:idx])
		right := strings.TrimSpace(inner[idx+len(op):])
		if !strings.Contains(strings.ToLower(left), "px") || strings.Contains(strings.ToLower(right), "px") {
			return field
		}
		if op == " - " {
			right = "-" + right
		}
		return "calc(" + right + " + " + left + ")"
	}
	return field
}

var calcPlainSum = regexp.MustCompile(`^calc\(\s*(-?[\d.]+)(%|px|em|rem)?\s*\+\s*(-?[\d.]+)(%|px|em|rem)?\s*\)$`)
var calcFunctionProduct = regexp.MustCompile(`^calc\((.+?) \+ \(([a-z-]+\([^()]*\)) \* ([^()]+)\)\)$`)
var calcSumFunctionProduct = regexp.MustCompile(`^calc\(\s*(.+?)\s*\+\s*([^()+]+?)\s*\*\s*([a-z-]+\([^()]*\))\s*\)$`)

func canonicalFontWidthSpecified(value string) string {
	trimmed := strings.TrimSpace(value)
	if m := calcPlainSum.FindStringSubmatch(trimmed); m != nil {
		left, err1 := strconv.ParseFloat(m[1], 64)
		right, err2 := strconv.ParseFloat(m[3], 64)
		if err1 == nil && err2 == nil && m[2] == m[4] {
			return "calc(" + strconv.FormatFloat(left+right, 'f', -1, 64) + m[2] + ")"
		}
	}
	if m := calcFunctionProduct.FindStringSubmatch(trimmed); m != nil {
		return "calc(" + m[1] + " + (" + m[3] + " * " + m[2] + "))"
	}
	if m := calcSumFunctionProduct.FindStringSubmatch(trimmed); m != nil {
		return "calc(" + m[1] + " + (" + m[2] + " * " + m[3] + "))"
	}
	if strings.HasSuffix(trimmed, "%") && !strings.HasPrefix(strings.ToLower(trimmed), "calc(") {
		num := strings.TrimSpace(trimmed[:len(trimmed)-1])
		if n, err := strconv.ParseFloat(num, 64); err == nil {
			return strconv.FormatFloat(n, 'f', -1, 64) + "%"
		}
	}
	return trimmed
}

var fontWidthCQW = regexp.MustCompile(`\d+(?:\.\d+)?cqw`)

func canonicalFontWidthComputed(value string) string {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return "100%"
	}
	switch strings.ToLower(raw) {
	case "ultra-condensed":
		return "50%"
	case "extra-condensed":
		return "62.5%"
	case "condensed":
		return "75%"
	case "semi-condensed":
		return "87.5%"
	case "normal":
		return "100%"
	case "semi-expanded":
		return "112.5%"
	case "expanded":
		return "125%"
	case "extra-expanded":
		return "150%"
	case "ultra-expanded":
		return "200%"
	}
	if strings.HasPrefix(strings.ToLower(raw), "calc(") && strings.HasSuffix(raw, ")") {
		inner := fontWidthCQW.ReplaceAllString(raw[5:len(raw)-1], "0px")
		inner = evalFontWidthSign(inner)
		inner = strings.ReplaceAll(inner, "%", "")
		inner = strings.ReplaceAll(inner, "px", "")
		inner = strings.ReplaceAll(inner, " ", "")
		if v, ok := css.EvalCalc("calc("+inner+")", 16, 0, 0); ok {
			if v < 0 {
				v = 0
			}
			return formatFontWidthPercent(float64(v)) + "%"
		}
	}
	if strings.HasSuffix(raw, "%") {
		if n, err := strconv.ParseFloat(strings.TrimSuffix(raw, "%"), 64); err == nil {
			return formatFontWidthPercent(n) + "%"
		}
	}
	return fontInitial(raw, "100%")
}

func formatFontWidthPercent(v float64) string {
	if math.Abs(v) >= 1e6 {
		s := strconv.FormatFloat(v, 'e', -1, 64)
		if i := strings.IndexByte(s, 'e'); i >= 0 {
			mant, exp := s[:i], s[i+1:]
			sign := ""
			if len(exp) > 0 && (exp[0] == '+' || exp[0] == '-') {
				sign, exp = exp[:1], exp[1:]
			}
			for len(exp) < 3 {
				exp = "0" + exp
			}
			return mant + "e" + sign + exp
		}
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func evalFontWidthSign(expr string) string {
	for {
		lower := strings.ToLower(expr)
		idx := strings.Index(lower, "sign(")
		if idx < 0 {
			return expr
		}
		depth := 1
		end := idx + 5
		for end < len(expr) && depth > 0 {
			if expr[end] == '(' {
				depth++
			} else if expr[end] == ')' {
				depth--
			}
			end++
		}
		if depth != 0 {
			return expr
		}
		inner := strings.ReplaceAll(expr[idx+5:end-1], "%", "")
		inner = strings.ReplaceAll(inner, "px", "")
		inner = strings.ReplaceAll(inner, " ", "")
		value, err := strconv.ParseFloat(inner, 64)
		if err != nil {
			return expr
		}
		sign := "1"
		if value < 0 {
			sign = "-1"
		} else if value == 0 {
			sign = "0"
		}
		expr = expr[:idx] + sign + expr[end:]
	}
}

func formatAlphaByte(alpha uint8) string {
	for digits := 1; digits <= 6; digits++ {
		text := strconv.FormatFloat(float64(alpha)/255, 'f', digits, 64)
		v, err := strconv.ParseFloat(text, 64)
		if err != nil {
			continue
		}
		if int(math.Round(v*255)) == int(alpha) {
			return strings.TrimRight(strings.TrimRight(text, "0"), ".")
		}
	}
	return formatCSSNumber(float64(alpha) / 255)
}

func computedTransformValue(cs *style.ComputedStyle, boxW, boxH float32) string {
	if cs == nil || len(cs.Transform) == 0 {
		return "none"
	}
	m := paint.ResolveTransform4At(cs.Transform, css.TransformOrigin{}, 0, 0, boxW, boxH).M
	const eps = 1e-6
	is2D := math.Abs(m[2]) < eps && math.Abs(m[6]) < eps &&
		math.Abs(m[8]) < eps && math.Abs(m[9]) < eps &&
		math.Abs(m[10]-1) < eps && math.Abs(m[11]) < eps &&
		math.Abs(m[12]) < eps && math.Abs(m[13]) < eps &&
		math.Abs(m[14]) < eps && math.Abs(m[15]-1) < eps
	if is2D {
		return "matrix(" +
			formatTransformNum(m[0]) + ", " +
			formatTransformNum(m[4]) + ", " +
			formatTransformNum(m[1]) + ", " +
			formatTransformNum(m[5]) + ", " +
			formatTransformNum(m[3]) + ", " +
			formatTransformNum(m[7]) + ")"
	}
	return "matrix3d(" +
		formatTransformNum(m[0]) + ", " + formatTransformNum(m[4]) + ", " + formatTransformNum(m[8]) + ", " + formatTransformNum(m[12]) + ", " +
		formatTransformNum(m[1]) + ", " + formatTransformNum(m[5]) + ", " + formatTransformNum(m[9]) + ", " + formatTransformNum(m[13]) + ", " +
		formatTransformNum(m[2]) + ", " + formatTransformNum(m[6]) + ", " + formatTransformNum(m[10]) + ", " + formatTransformNum(m[14]) + ", " +
		formatTransformNum(m[3]) + ", " + formatTransformNum(m[7]) + ", " + formatTransformNum(m[11]) + ", " + formatTransformNum(m[15]) + ")"
}

func formatTransformNum(v float64) string {
	if math.Abs(v) < 1e-6 {
		return "0"
	}
	s := strconv.FormatFloat(v, 'f', 6, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "-0" || s == "" {
		return "0"
	}
	return s
}
