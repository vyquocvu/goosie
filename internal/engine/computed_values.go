package engine

import (
	"strings"
	"time"

	"github.com/vyquocvu/goosie/internal/dom"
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

func (s *Session) staticScrollContainer(n *dom.Node) (bool, bool) {
	if s == nil || n == nil || n.Doc != s.Doc {
		return false, false
	}
	s.refreshStylesForCSSOMRead()
	s.opMu.Lock()
	cs := s.Styles[n.ID]
	s.opMu.Unlock()
	if cs == nil {
		return false, false
	}
	return cs.ScrollContainer(), true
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
	values := styleValuesFrom(cs, 0, 0, false)
	if values != nil {
		values["-webkit-user-modify"] = computedUserModify(n)
	}
	return values
}

func (s *Session) computedStyleValues(n *dom.Node) map[string]string {
	if s == nil || n == nil {
		return nil
	}
	var cs *style.ComputedStyle
	var boxW, boxH float32
	var borderW, borderH float32
	var usedMargins [4]float32
	hasBox := false
	if n.Doc == s.Doc {
		s.opMu.Lock()
		layoutPending := s.Arena == nil || s.layoutDirty.Load()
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
					bx0, by0, bx1, by1 := o.BorderRect()
					borderW, borderH = bx1-bx0, by1-by0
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
	values["-webkit-user-modify"] = computedUserModify(n)
	if hasBox {
		ox, oy := cs.TransformOrigin.ResolveOrigin(borderW, borderH)
		if cs.TransformOrigin.Z != 0 {
			values["transform-origin"] = px(ox) + " " + px(oy) + " " + px(cs.TransformOrigin.Z)
		} else {
			values["transform-origin"] = px(ox) + " " + px(oy)
		}
		if cs.Rare != nil && cs.Rare.PerspectiveOrigin != nil {
			pox, poy := cs.Rare.PerspectiveOrigin.ResolveOrigin(borderW, borderH)
			values["perspective-origin"] = px(pox) + " " + px(poy)
		} else {
			values["perspective-origin"] = px(borderW*0.5) + " " + px(borderH*0.5)
		}
	}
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
	if hasBox {
		for i, prop := range []string{"margin-top", "margin-right", "margin-bottom", "margin-left"} {
			if strings.HasSuffix(values[prop], "%") ||
				(values[prop] == "auto" && (cs.Position == style.PositionAbsolute || cs.Position == style.PositionFixed || captionInVerticalTable)) {
				values[prop] = px(usedMargins[i])
			}
		}
	}
	if mt, mr, mb, ml := values["margin-top"], values["margin-right"], values["margin-bottom"], values["margin-left"]; mt != "" && mr != "" && mb != "" && ml != "" {
		values["margin"] = formatFourSideBox(mt, mr, mb, ml)
	}
	if pt, pr, pb, pl := values["padding-top"], values["padding-right"], values["padding-bottom"], values["padding-left"]; pt != "" && pr != "" && pb != "" && pl != "" {
		values["padding"] = formatFourSideBox(pt, pr, pb, pl)
	}
	isRTL := strings.EqualFold(cs.Direction, "rtl")
	if mt, mr, mb, ml := values["margin-top"], values["margin-right"], values["margin-bottom"], values["margin-left"]; mt != "" {
		values["margin-block-start"] = mt
		values["margin-block-end"] = mb
		if isRTL {
			values["margin-inline-start"] = mr
			values["margin-inline-end"] = ml
		} else {
			values["margin-inline-start"] = ml
			values["margin-inline-end"] = mr
		}
	}
	if pt, pr, pb, pl := values["padding-top"], values["padding-right"], values["padding-bottom"], values["padding-left"]; pt != "" {
		values["padding-block-start"] = pt
		values["padding-block-end"] = pb
		if isRTL {
			values["padding-inline-start"] = pr
			values["padding-inline-end"] = pl
		} else {
			values["padding-inline-start"] = pl
			values["padding-inline-end"] = pr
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

func computedUserModify(n *dom.Node) string {
	for cur := n; cur != nil; cur = cur.Parent {
		if !cur.Element() || !cur.HasAttribute("contenteditable") {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(cur.GetAttribute("contenteditable"))) {
		case "", "true":
			return "read-write"
		case "plaintext-only":
			return "read-write-plaintext-only"
		case "false":
			return "read-only"
		}
	}
	return "read-only"
}

func formatFourSideBox(t, r, b, l string) string {
	if t == r && r == b && b == l {
		return t
	}
	if t == b && r == l {
		return t + " " + r
	}
	if r == l {
		return t + " " + r + " " + b
	}
	return t + " " + r + " " + b + " " + l
}
