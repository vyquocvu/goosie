package layout

import (
	"image"
	"strings"

	"github.com/vyquocvu/goosie/internal/style"
)

func isPctFixedTable(s *style.ComputedStyle) bool {
	return s != nil && (s.Display == style.DisplayTable || s.Display == style.DisplayInlineTable) && s.TableLayout == "fixed" && isPctLength(s.Width)
}

func flexPctFixedTableW(a *Arena, id ObjectID, containerW float32) float32 {
	best := float32(-1)
	if obj := a.Get(id); isPctFixedTable(obj.Style) {
		if w := resolvePct(obj.Style.Width, containerW); w >= 0 {
			outer := w
			if obj.Style.BoxSizing != style.BoxSizingBorderBox {
				outer += obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight
			}
			if outer > best {
				best = outer
			}
		}
	}
	var walk func(cid ObjectID, trail float32)
	walk = func(cid ObjectID, trail float32) {
		for kid := a.Get(cid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone || isOutOfFlow(k.Style) || k.Style.Float != style.FloatNone {
				continue
			}
			if isPctFixedTable(k.Style) {
				w := resolvePct(k.Style.Width, containerW)
				if w < 0 {
					continue
				}
				outer := w
				if k.Style.BoxSizing != style.BoxSizingBorderBox {
					outer += k.PaddingLeft + k.PaddingRight + k.BorderLeft + k.BorderRight
				}
				if total := trail + k.MarginLeft + k.MarginRight + outer; total > best {
					best = total
				}
				continue
			}
			if !isBlock(k) || atomicInlineLevel(k.Style) || blockifiesChildren(k.Style) {
				continue
			}
			if k.Style.WidthCalc.Set || k.Style.Width >= 0 || isPctLength(k.Style.Width) {
				continue
			}
			walk(kid, trail+k.MarginLeft+k.BorderLeft+k.PaddingLeft+k.MarginRight+k.BorderRight+k.PaddingRight)
		}
	}
	walk(id, 0)
	return best
}

func flexContentBasisIndefiniteH(a *Arena, obj *Object) bool {
	if obj == nil || obj.Style == nil || obj.Parent == 0 {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(obj.Style.FlexBasisRaw), "content") {
		return false
	}
	parent := a.Get(obj.Parent)
	if parent == nil || parent.Style == nil {
		return false
	}
	if parent.Style.Display != style.DisplayFlex && parent.Style.Display != style.DisplayInlineFlex {
		return false
	}
	if !flexMainIsColumn(parent.Style) {
		return false
	}
	if parent.DefiniteH >= 0 {
		return false
	}
	return resolveBoxHeight(a, parent.Style, definiteH(a, parent.Parent)) < 0
}

func flexRatio(a *Arena, it *Object) float32 {
	if it == nil || it.Style == nil {
		return 0
	}
	if it.Style.AspectRatio > 0 {
		return it.Style.AspectRatio
	}
	if it.Node == nil || !it.Node.Element() {
		return 0
	}
	if it.GeneratedImage {
		if src, ok := it.Image.(image.Image); ok {
			bounds := src.Bounds()
			if bounds.Dx() > 0 && bounds.Dy() > 0 {
				return float32(bounds.Dx()) / float32(bounds.Dy())
			}
		}
	}
	var w, h float32
	if a.NaturalSizes != nil {
		if ns, ok := a.NaturalSizes[it.Node.ID]; ok && !ns.Fallback && !ns.NoRatio {
			w, h = ns.W, ns.H
		}
	}
	if w <= 0 || h <= 0 {
		aw := attrPx(it.Node.GetAttribute("width"))
		ah := attrPx(it.Node.GetAttribute("height"))
		if aw > 0 && ah > 0 {
			w, h = aw, ah
		}
	}
	if (w <= 0 || h <= 0) && it.Node.Data == "svg" {
		if sw, sh, ok := svgContentSize(a, it, a.ViewportW); ok && sw > 0 && sh > 0 {
			w, h = sw, sh
		}
	}
	if w > 0 && h > 0 {
		return w / h
	}
	return 0
}

func flexIntrinsicContentH(a *Arena, it *Object) float32 {
	if it == nil || it.Node == nil || !it.Node.Element() {
		return 0
	}
	if it.Style != nil && hasSizeContainment(it.Style) {
		return 0
	}
	if it.GeneratedImage {
		if src, ok := it.Image.(image.Image); ok {
			bounds := src.Bounds()
			if bounds.Dy() > 0 {
				return float32(bounds.Dy())
			}
		}
	}
	if a.NaturalSizes != nil {
		if ns, ok := a.NaturalSizes[it.Node.ID]; ok && !ns.Fallback && ns.H > 0 {
			return ns.H
		}
	}
	if ah := attrPx(it.Node.GetAttribute("height")); ah > 0 {
		return ah
	}
	if it.Node.Data == "svg" {
		if _, sh, ok := svgContentSize(a, it, a.ViewportW); ok && sh > 0 {
			return sh
		}
	}
	switch it.Node.Data {
	case "img", "svg", "video", "canvas", "iframe":
		return 150
	}
	return 0
}

func flexClampContentH(a *Arena, it *Object, h, containingH float32) float32 {
	s := it.Style
	if s == nil {
		return h
	}
	minH := resolveBoxMinHeight(a, s, containingH)
	maxH := resolveBoxMaxHeight(a, s, containingH)
	if s.BoxSizing == style.BoxSizingBorderBox {
		extra := it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom
		if minH >= 0 {
			minH -= extra
		}
		if maxH >= 0 {
			maxH -= extra
		}
	}
	if maxH >= 0 && h > maxH {
		h = maxH
	}
	if minH > 0 && h < minH {
		h = minH
	}
	if h < 0 {
		h = 0
	}
	return h
}

func flexClampContentW(a *Arena, it *Object, w, containingW float32) float32 {
	s := it.Style
	if s == nil {
		return w
	}
	minW := resolveMinWidthFor(a, it, containingW)
	maxW := resolveMaxWidthFor(a, it, containingW)
	if s.BoxSizing == style.BoxSizingBorderBox {
		extra := it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight
		if minW >= 0 {
			minW -= extra
		}
		if maxW >= 0 {
			maxW -= extra
		}
	}
	if maxW >= 0 && w > maxW {
		w = maxW
	}
	if minW > 0 && w < minW {
		w = minW
	}
	if w < 0 {
		w = 0
	}
	return w
}

func flexReplacedCrossH(a *Arena, it *Object, mainContentW, containingH float32) (float32, bool) {
	if it == nil || it.Style == nil {
		return 0, false
	}
	s := it.Style
	if s.Height >= 0 || s.HeightCalc.Set || isPctLength(s.Height) {
		return 0, false
	}
	ratio := flexRatio(a, it)
	if ratio <= 0 {
		return 0, false
	}
	if mainContentW < 0 {
		mainContentW = 0
	}
	return flexClampContentH(a, it, mainContentW/ratio, containingH), true
}

func flexReplacedCrossW(a *Arena, it *Object, mainContentH, containingW float32) (float32, bool) {
	if it == nil || it.Style == nil {
		return 0, false
	}
	s := it.Style
	if s.Width >= 0 || s.WidthCalc.Set || isPctLength(s.Width) {
		return 0, false
	}
	ratio := flexRatio(a, it)
	if ratio <= 0 {
		return 0, false
	}
	if mainContentH < 0 {
		mainContentH = 0
	}
	return flexClampContentW(a, it, mainContentH*ratio, containingW), true
}

func clampFlexMainH(a *Arena, it *Object, basis, containingH float32) float32 {
	if it == nil || it.Style == nil {
		return basis
	}
	s := it.Style
	maxH := resolveBoxMaxHeight(a, s, containingH)
	minH := resolveBoxMinHeight(a, s, containingH)
	if s.BoxSizing != style.BoxSizingBorderBox {
		extra := it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom
		if maxH >= 0 {
			maxH += extra
		}
		if minH >= 0 {
			minH += extra
		}
	}
	if maxH >= 0 && basis > maxH {
		basis = maxH
	}
	if minH > 0 && basis < minH {
		basis = minH
	}
	if basis < 0 {
		basis = 0
	}
	return basis
}

func flexIsStretch(s *style.ComputedStyle, alignItems string) bool {
	if s == nil {
		return false
	}
	n := flexAlignName(s, alignItems)
	return n == "" || n == "stretch" || n == "normal"
}

func verticalLineBlockExtentStretched(a *Arena, id ObjectID, contentH float32, definiteCross bool, alignItems string, containingH float32) float32 {
	it := a.Get(id)
	if it == nil || it.Style == nil || !flexWritingVertical(it.Style) || !definiteCross || !flexIsStretch(it.Style, alignItems) {
		return verticalLineBlockExtent(a, id)
	}
	h, ok := flexRowCrossContentH(a, it, contentH, definiteCross, alignItems, containingH)
	if !ok {
		return verticalLineBlockExtent(a, id)
	}
	state := setPctBase(a, h, -1)
	w := verticalLineBlockExtent(a, id)
	restorePctBase(a, state)
	return w
}

func rowCrossExplicitHeight(a *Arena, it *Object, s *style.ComputedStyle, contentH float32, definiteCross bool) (float32, bool) {
	if s == nil {
		return 0, false
	}
	var h float32
	ok := false
	switch {
	case s.HeightCalc.Set:
		if !definiteCross || contentH < 0 {
			return 0, false
		}
		if v, resolved := s.HeightCalc.Resolve(contentH, a.ViewportW, a.ViewportH); resolved {
			h, ok = v, true
		}
	case s.Height >= 0:
		h, ok = s.Height, true
	case isPctLength(s.Height):
		if !definiteCross || contentH < 0 {
			return 0, false
		}
		h, ok = resolvePct(s.Height, contentH), true
	}
	if !ok {
		return 0, false
	}
	if s.BoxSizing == style.BoxSizingBorderBox {
		h -= it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom
	}
	if h < 0 {
		h = 0
	}
	return flexClampContentH(a, it, h, contentH), true
}

func flexRowCrossContentH(a *Arena, it *Object, contentH float32, definiteCross bool, alignItems string, containingH float32) (float32, bool) {
	s := it.Style
	if s == nil {
		return 0, false
	}
	var h float32
	ok := false
	switch {
	case s.HeightCalc.Set:
		if v, resolved := s.HeightCalc.Resolve(pctBaseV(a, containingH), a.ViewportW, a.ViewportH); resolved {
			h, ok = v, true
			if s.BoxSizing == style.BoxSizingBorderBox {
				h -= it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom
			}
		}
	case s.Height >= 0 || isPctLength(s.Height):
		if v := resolveBoxHeight(a, s, containingH); v >= 0 {
			h, ok = v, true
			if s.BoxSizing == style.BoxSizingBorderBox {
				h -= it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom
			}
		}
	}
	if !ok && flexIsStretch(s, alignItems) && definiteCross && !s.MarginTopAuto && !s.MarginBottomAuto {
		mTop := flexMarginTop(a, s, a.ViewportW)
		mBottom := flexMarginBottom(a, s, a.ViewportW)
		h = contentH - it.PaddingTop - it.PaddingBottom - it.BorderTop - it.BorderBottom - mTop - mBottom
		if h < 0 {
			h = 0
		}
		ok = true
	}
	if !ok {
		if nat := flexIntrinsicContentH(a, it); nat > 0 {
			h, ok = nat, true
		}
	}
	if !ok {
		return 0, false
	}
	return flexClampContentH(a, it, h, containingH), true
}

func flexRowTransferredMainW(a *Arena, it *Object, contentH float32, definiteCross bool, alignItems string, containingH, contentW float32) (float32, float32, bool) {
	if it == nil || it.Style == nil {
		return 0, 0, false
	}
	s := it.Style
	if s.Width >= 0 || s.WidthCalc.Set || isPctLength(s.Width) {
		return 0, 0, false
	}
	ratio := flexRatio(a, it)
	if ratio <= 0 {
		return 0, 0, false
	}
	h, ok := flexRowCrossContentH(a, it, contentH, definiteCross, alignItems, containingH)
	if !ok {
		return 0, 0, false
	}
	w := flexClampContentW(a, it, h*ratio, contentW)
	return w, h, true
}

func flexColumnCrossContentW(a *Arena, it *Object, contentW float32, alignItems string) (float32, bool) {
	s := it.Style
	if s == nil {
		return 0, false
	}
	var w float32
	ok := false
	switch {
	case s.WidthCalc.Set:
		if v, resolved := s.WidthCalc.Resolve(pctBase(a, contentW), a.ViewportW, a.ViewportH); resolved {
			w, ok = v, true
			if s.BoxSizing == style.BoxSizingBorderBox {
				w -= it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight
			}
		}
	case s.Width >= 0 || isPctLength(s.Width):
		if v := resolveBoxWidth(a, s, contentW); v >= 0 {
			w, ok = v, true
			if s.BoxSizing == style.BoxSizingBorderBox {
				w -= it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight
			}
		}
	}
	if !ok && flexIsStretch(s, alignItems) && !s.MarginLeftAuto && !s.MarginRightAuto {
		w = contentW - it.PaddingLeft - it.PaddingRight - it.BorderLeft - it.BorderRight
		if w < 0 {
			w = 0
		}
		ok = true
		if it.Parent != 0 && hasIntrinsicRatio(it) && flexRatio(a, it) > 0 {
			if ps := a.Get(it.Parent).Style; ps != nil && flexWritingVertical(ps) && ps.Width < 0 && !isPctLength(ps.Width) && !ps.WidthCalc.Set {
				if rw, _, rok := replacedSize(a, it, contentW); rok && rw > 0 {
					w = rw
				}
			}
		}
	}
	if !ok {
		return 0, false
	}
	return flexClampContentW(a, it, w, contentW), true
}

func flexColumnReplacedContentH(a *Arena, it *Object, contentW float32, alignItems string) (float32, bool) {
	if it == nil || it.Style == nil {
		return 0, false
	}
	if ratio := flexRatio(a, it); ratio > 0 {
		if crossW, ok := flexColumnCrossContentW(a, it, contentW, alignItems); ok {
			return flexClampContentH(a, it, crossW/ratio, -1), true
		}
	}
	if nat := flexIntrinsicContentH(a, it); nat > 0 {
		return flexClampContentH(a, it, nat, -1), true
	}
	if it.Style.AspectRatio > 0 {
		return 0, true
	}
	return 0, false
}

func flexColumnTransferredMainH(a *Arena, it *Object, contentW float32, alignItems string) (float32, float32, bool) {
	if it == nil || it.Style == nil {
		return 0, 0, false
	}
	s := it.Style
	if s.Height >= 0 || s.HeightCalc.Set || isPctLength(s.Height) {
		return 0, 0, false
	}
	crossW, ok := flexColumnCrossContentW(a, it, contentW, alignItems)
	if !ok {
		return 0, 0, false
	}
	ratio := flexRatio(a, it)
	if ratio <= 0 {
		return 0, 0, false
	}
	h := flexClampContentH(a, it, crossW/ratio, -1)
	return h, crossW, true
}

func flexStretchTransferW(a *Arena, it *Object, containingW, contentW, defH float32) (float32, bool) {
	if it.Node == nil {
		return 0, false
	}
	switch it.Node.Data {
	case "img", "svg", "video", "canvas":
	default:
		return 0, false
	}
	rw, rh, ok := replacedSize(a, it, containingW)
	if !ok || rw <= 0 || rh <= 0 {
		return 0, false
	}
	w := defH * rw / rh
	if maxW := resolveMaxWidthFor(a, it, contentW); maxW >= 0 && w > maxW {
		w = maxW
	}
	if minW := resolveMinWidthFor(a, it, contentW); minW >= 0 && w < minW {
		w = minW
	}
	return w, true
}

func flexBasisIntrinsicW(a *Arena, id ObjectID, kind style.IntrinsicSize, containingW float32) float32 {
	obj := a.Get(id)
	if obj == nil {
		return 0
	}
	if obj.Style != nil && flexWritingVertical(obj.Style) {
		return clampIntrinsicContentWidth(a, obj, verticalMaxContentBlock(a, id))
	}
	return intrinsicSizeWidth(a, obj, kind, containingW)
}

func clampFlexBasis(a *Arena, obj *Object, basis, containingW float32) float32 {
	s := obj.Style
	if s == nil {
		return basis
	}
	extra := float32(0)
	if s.BoxSizing != style.BoxSizingBorderBox {
		ubw := s.UsedBorderWidths()
		extra = pctLen(a, s.PaddingLeft, containingW) + pctLen(a, s.PaddingRight, containingW) + ubw[1] + ubw[3]
	}
	if maxW := pctLen(a, s.MaxWidth, containingW); maxW >= 0 {
		maxW += extra
		if basis > maxW {
			basis = maxW
		}
	}
	if minW := pctLen(a, s.MinWidth, containingW); minW >= 0 {
		minW += extra
		if basis < minW {
			basis = minW
		}
	}
	if basis < 0 {
		basis = 0
	}
	return basis
}

func flexDefiniteCross(a *Arena, obj *Object, contentH float32) bool {
	if contentH <= 0 || obj == nil || obj.Style == nil {
		return false
	}
	if obj.DefiniteH >= 0 {
		return true
	}
	containingH := definiteH(a, obj.Parent)
	if resolveBoxHeight(a, obj.Style, containingH) >= 0 {
		return true
	}
	minH := resolveBoxMinHeight(a, obj.Style, containingH)
	if minH <= 0 {
		return false
	}
	if obj.Style.BoxSizing == style.BoxSizingBorderBox &&
		obj.PaddingTop+obj.PaddingBottom+obj.BorderTop+obj.BorderBottom > 0 {
		return false
	}
	return contentH <= minH+0.5
}

func flexContentBounds(a *Arena, obj *Object, containingW float32) (float32, float32) {
	s := obj.Style
	if s == nil {
		return 0, -1
	}
	lo := resolveMinWidthFor(a, obj, containingW)
	hi := resolveMaxWidthFor(a, obj, containingW)
	if s.BoxSizing == style.BoxSizingBorderBox {
		extra := obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight
		if lo >= 0 {
			lo -= extra
		}
		if hi >= 0 {
			hi -= extra
		}
	}
	if s.Width < 0 && !s.WidthCalc.Set && !isPctLength(s.Width) {
		if ratio := flexRatio(a, obj); ratio > 0 {
			vertExtra := float32(0)
			if s.BoxSizing == style.BoxSizingBorderBox {
				vertExtra = obj.PaddingTop + obj.PaddingBottom + obj.BorderTop + obj.BorderBottom
			}
			if minH := resolveBoxMinHeight(a, s, -1) - vertExtra; minH > 0 {
				v := minH * ratio
				if hi >= 0 && v > hi {
					v = hi
				}
				if v > lo {
					lo = v
				}
			}
			if maxH := resolveBoxMaxHeight(a, s, -1); maxH >= 0 {
				maxH -= vertExtra
				if maxH < 0 {
					maxH = 0
				}
				if v := maxH * ratio; (hi < 0 || v < hi) && v >= lo {
					hi = v
				}
			}
		}
	}
	return lo, hi
}

func isCollapsedFlexText(k *Object) bool {
	return k != nil && k.Node == nil && k.FirstKid == 0 && k.Style != nil && k.Style.Display == style.DisplayInline
}

func anonymousOnlyWhitespace(a *Arena, id ObjectID) bool {
	k := a.Get(id)
	if k.flags&flagAnonymous == 0 {
		return false
	}
	for kid := k.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		c := a.Get(kid)
		if c.Style != nil && c.Style.Display == style.DisplayNone {
			continue
		}
		if c.Node != nil && c.Node.Text() {
			if strings.TrimSpace(c.TextContent()) != "" {
				return false
			}
			continue
		}
		if c.Node != nil && c.Node.Element() {
			if c.Style != nil && isOutOfFlow(c.Style) {
				continue
			}
			return false
		}
		if !anonymousOnlyWhitespace(a, kid) {
			return false
		}
	}
	return true
}

func flexMargin(v float32) float32 {
	if v == style.MarginAuto {
		return 0
	}
	return v
}

func flexMarginTop(a *Arena, s *style.ComputedStyle, base float32) float32 {
	if s.MarginTopAuto {
		return 0
	}
	return marginPctLen(a, s.MarginTop, base)
}

func flexMarginBottom(a *Arena, s *style.ComputedStyle, base float32) float32 {
	if s.MarginBottomAuto {
		return 0
	}
	return marginPctLen(a, s.MarginBottom, base)
}

func flexMarginLeft(a *Arena, s *style.ComputedStyle, base float32) float32 {
	if s.MarginLeftAuto {
		return 0
	}
	return marginPctLen(a, s.MarginLeft, base)
}

func flexMarginRight(a *Arena, s *style.ComputedStyle, base float32) float32 {
	if s.MarginRightAuto {
		return 0
	}
	return marginPctLen(a, s.MarginRight, base)
}

func physicalJustify(justify string, reverse bool) (string, bool) {
	switch justify {
	case "left":
		return "flex-start", false
	case "right":
		return "flex-end", false
	}
	return justify, reverse
}

func distributeFlex(justify string, reverse bool, remaining, gap float32, n int) (lead, trackGap float32) {
	switch justify {
	case "start", "self-start", "normal", "stretch":
		justify = "flex-start"
	case "end", "self-end":
		justify = "flex-end"
	}
	if remaining < 0 {
		switch justify {
		case "space-between":
			justify = "flex-start"
		case "space-around", "space-evenly":
			justify = "center"
		}
	}
	if reverse {
		switch justify {
		case "", "flex-start":
			justify = "flex-end"
		case "flex-end":
			justify = "flex-start"
		}
	}
	trackGap = gap
	switch justify {
	case "flex-end":
		lead = remaining
	case "center":
		lead = remaining / 2
	case "space-between":
		if n > 1 {
			trackGap += remaining / float32(n-1)
		} else if reverse {
			lead = remaining
		}
	case "space-around":
		per := remaining / float32(n)
		lead = per / 2
		trackGap += per
	case "space-evenly":
		per := remaining / float32(n+1)
		lead = per
		trackGap += per
	}
	return
}

func alignContentMode(v string, wrapReverse bool) string {
	switch v {
	case "start":
		if wrapReverse {
			return "flex-end"
		}
		return "flex-start"
	case "end":
		if wrapReverse {
			return "flex-start"
		}
		return "flex-end"
	}
	return v
}

func flexFieldsetAutoSized(obj *Object) bool {
	if obj == nil || obj.Node == nil || obj.Node.Data != "fieldset" || obj.Style == nil {
		return false
	}
	s := obj.Style
	return s.Height < 0 && !s.HeightCalc.Set && !isPctLength(s.Height) && !s.HeightStretch && !s.HeightContentSized
}

func fitContentCrossW(a *Arena, id ObjectID, contentX, contentY, avail float32, alignItems string) (float32, bool) {
	s := a.Get(id).Style
	if s == nil || s.Width >= 0 || isPctLength(s.Width) {
		return 0, false
	}
	align := flexAlignName(s, alignItems)
	switch normalizeAxis(align) {
	case "center", "flex-start", "flex-end":
	default:
		return 0, false
	}
	return probeCrossW(a, id, contentX, contentY, avail)
}
