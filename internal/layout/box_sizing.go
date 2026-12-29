package layout

import "github.com/vyquocvu/goosie/internal/style"

func resolveBoxSizes(a *Arena, obj *Object, containingW, containingH float32) {
	s := obj.Style
	if s == nil {
		return
	}
	if containingH < 0 && (isPctLength(s.Height) || s.HeightCalc.FuncHasPercent()) {
		if h, ok := stretchedFlexItemParentH(a, obj); ok {
			containingH = h
		}
	}
	if a.QuirksMode && quirksPctHeightEligible(s) {
		if h, ok := quirksPctHeightContainingBlock(a, obj); ok {
			containingH = h
		}
	}
	obj.PaddingTop = pctLen(a, s.PaddingTop, containingW)
	obj.PaddingRight = pctLen(a, s.PaddingRight, containingW)
	obj.PaddingBottom = pctLen(a, s.PaddingBottom, containingW)
	obj.PaddingLeft = pctLen(a, s.PaddingLeft, containingW)
	ubw := s.UsedBorderWidths()
	obj.BorderTop, obj.BorderRight = ubw[0], ubw[1]
	obj.BorderBottom, obj.BorderLeft = ubw[2], ubw[3]

	innerExtra := obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight

	var explicitW float32 = -1
	widthVal := resolveBoxWidth(a, s, containingW)
	if widthVal < 0 && s.WidthIntrinsic != style.IntrinsicSizeNone {
		widthVal = intrinsicSizeWidth(a, obj, s.WidthIntrinsic, containingW)
	}
	if widthVal >= 0 {
		if s.BoxSizing == style.BoxSizingBorderBox {
			explicitW = widthVal - innerExtra
		} else {
			explicitW = widthVal
		}
		if explicitW < 0 {
			explicitW = 0
		}
	}

	leftAuto := s.MarginLeftAuto
	rightAuto := s.MarginRightAuto

	if leftAuto {
		obj.MarginLeft = 0
	} else {
		obj.MarginLeft = marginPctLen(a, s.MarginLeft, containingW)
	}
	if rightAuto {
		obj.MarginRight = 0
	} else {
		obj.MarginRight = marginPctLen(a, s.MarginRight, containingW)
	}
	obj.MarginTop = flexMarginTop(a, s, containingW)
	obj.MarginBottom = flexMarginBottom(a, s, containingW)

	if explicitW >= 0 {
		obj.W = explicitW
	} else if s.Display == style.DisplayInlineFlex || s.Display == style.DisplayInlineGrid {
		obj.W = intrinsicFitContentWidth(a, obj)
	} else if !s.Display.IsInlineContainer() {
		obj.W = containingW - obj.MarginLeft - obj.MarginRight - innerExtra
	}
	if obj.W < 0 {
		obj.W = 0
	}
	clampWidth(a, obj, containingW)
	if !s.Display.IsInlineContainer() {
		distributeAutoMargins(obj, leftAuto, rightAuto, containingW, innerExtra)
	}

	if obj.Node != nil && obj.Node.Data == "img" && isPctLength(s.Height) {
	}
	heightVal := resolveBoxHeight(a, s, containingH)
	if heightVal < 0 && containingH < 0 && !isReplacedElement(obj) && (isPctLength(s.Height) || s.HeightCalc.FuncHasPercent()) &&
		(s.OverflowY == style.OverflowAuto || s.OverflowY == style.OverflowScroll || s.Overflow == style.OverflowAuto || s.Overflow == style.OverflowScroll) &&
		obj.Parent != 0 && a.Get(obj.Parent).Style != nil && a.Get(obj.Parent).Style.Display == style.DisplayTableCell {
		heightVal = 0
	}
	obj.DefiniteH = -1
	if heightVal >= 0 {
		if borderBoxHeight(a, s) {
			obj.H = heightVal - obj.PaddingTop - obj.PaddingBottom - obj.BorderTop - obj.BorderBottom
		} else {
			obj.H = heightVal
		}
		obj.DefiniteH = obj.H
	} else if ContentVisibilitySkipped(a, obj) && s.ContainIntrinsicHeight > 0 {
		obj.H = s.ContainIntrinsicHeight
	} else if s.AspectRatio > 0 && obj.W > 0 {
		obj.H = obj.W / s.AspectRatio
		obj.DefiniteH = obj.H
	}
	if obj.H < 0 {
		obj.H = 0
	}
	clampHeight(a, obj, containingH)

	if explicitW < 0 && s.AspectRatio > 0 && obj.H > 0 && s.Display != style.DisplayBlock {
		obj.W = obj.H * s.AspectRatio
		clampWidth(a, obj, containingW)
	}
}

func distributeAutoMargins(obj *Object, leftAuto, rightAuto bool, containingW, innerExtra float32) {
	if !leftAuto && !rightAuto {
		return
	}
	remaining := containingW - obj.W - innerExtra
	if remaining < 0 {
		remaining = 0
	}
	if leftAuto && rightAuto {
		obj.MarginLeft = remaining / 2
		obj.MarginRight = remaining / 2
	} else if leftAuto {
		obj.MarginLeft = remaining
	} else {
		obj.MarginRight = remaining
	}
}

func centerBlockChildLead(parent, kid *Object, contentW float32) float32 {
	if parent.Node == nil || parent.Node.Data != "center" {
		return 0
	}
	if kid.MarginLeft != 0 || kid.MarginRight != 0 {
		return 0
	}
	extra := kid.PaddingLeft + kid.PaddingRight + kid.BorderLeft + kid.BorderRight
	remaining := contentW - kid.W - extra
	if remaining <= 0 {
		return 0
	}
	return remaining / 2
}

func clampWidth(a *Arena, obj *Object, containingW float32) {
	s := obj.Style
	if s == nil {
		return
	}
	minW := resolveMinWidthFor(a, obj, containingW)
	maxW := resolveMaxWidthFor(a, obj, containingW)
	if s.BoxSizing == style.BoxSizingBorderBox {
		extra := obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight
		if minW >= 0 {
			minW -= extra
		}
		if maxW >= 0 {
			maxW -= extra
		}
	}
	if maxW >= 0 && obj.W > maxW {
		obj.W = maxW
	}
	if minW > 0 && obj.W < minW {
		obj.W = minW
	}
	if obj.W < 0 {
		obj.W = 0
	}
}

func borderBoxHeight(a *Arena, s *style.ComputedStyle) bool {
	if s == nil {
		return false
	}
	if s.BoxSizing == style.BoxSizingBorderBox {
		return true
	}
	return a.QuirksMode && s.Display == style.DisplayTableCell
}

func clampHeight(a *Arena, obj *Object, containingH float32) {
	s := obj.Style
	if s == nil {
		return
	}
	obj.flags &^= flagMinHeightClamped
	minH := resolveBoxMinHeight(a, s, containingH)
	maxH := resolveBoxMaxHeight(a, s, containingH)
	if borderBoxHeight(a, s) || s.Display == style.DisplayTableCell {
		extra := obj.PaddingTop + obj.PaddingBottom + obj.BorderTop + obj.BorderBottom
		if minH >= 0 {
			minH -= extra
		}
		if maxH >= 0 {
			maxH -= extra
		}
	}
	if maxH >= 0 && obj.H > maxH {
		obj.H = maxH
	}
	if minH > 0 && obj.H < minH {
		obj.flags |= flagMinHeightClamped
		obj.H = minH
	}
	if obj.H < 0 {
		obj.H = 0
	}
}
