package layout

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/style"
)

func verticalBlockEligible(a *Arena, id ObjectID, obj *Object) bool {
	if obj == nil || obj.Style == nil || !flexWritingVertical(obj.Style) {
		return false
	}
	s := obj.Style
	if s.AspectRatio > 0 {
		return false
	}
	if s.Display.IsInlineContainer() && !holdsBlockContent(a, id) {
		return false
	}
	if isReplacedElement(obj) || isTableStructure(s) {
		return false
	}
	if inlineVerticalEligible(a, id) {
		return false
	}
	hasBlock := false
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone {
			continue
		}
		if k.Style.Float != style.FloatNone {
			return false
		}
		if isOutOfFlow(k.Style) && obj.Style.Display != style.DisplayInline {
			return false
		}
		if k.Style.Display == style.DisplayInlineBlock {
			return false
		}
		if isBlock(k) || holdsBlockContent(a, kid) {
			hasBlock = true
		}
	}
	return hasBlock
}

func vertCollapsesThroughSide(a *Arena, obj *Object, sideRight bool) bool {
	if obj.Style == nil {
		return false
	}
	blockifiedInline := obj.Style.Display.IsInlineContainer() && holdsBlockObject(a, obj)
	if startsNewFC(a, obj) && !blockifiedInline {
		return false
	}
	s := obj.Style
	if sideRight {
		ubw := s.UsedBorderWidths()
		return !edgeDeclared(ubw[1]) && !edgeDeclared(s.PaddingRight)
	}
	ubw := s.UsedBorderWidths()
	return !edgeDeclared(ubw[3]) && !edgeDeclared(s.PaddingLeft)
}

func vertAdjoiningBlockChild(a *Arena, obj *Object, sideRight bool) ObjectID {
	seekLast := false
	if flexWritingVertical(obj.Style) {
		seekLast = verticalBlockReverse(obj.Style) != sideRight
	}
	var first, last ObjectID
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if excludedFromMarginCollapse(k) || isWhitespaceText(k) || skipsDetailsContent(obj, k) {
			continue
		}
		if !(isFlowBlock(k) || (k.Style.Display.IsInlineContainer() && holdsBlockContent(a, kid))) {
			return 0
		}
		if first == 0 {
			first = kid
		}
		last = kid
		if !seekLast {
			return first
		}
	}
	if seekLast {
		return last
	}
	return first
}

func vertSelfCollapsing(a *Arena, id ObjectID) bool {
	obj := a.Get(id)
	if obj == nil || obj.Style == nil || obj.BorderW() > 0 {
		return false
	}
	if obj.Node != nil && obj.Node.Text() && strings.TrimSpace(obj.TextContent()) != "" {
		return false
	}
	s := obj.Style
	if isOutOfFlow(s) || s.Float != style.FloatNone {
		return false
	}
	if s.Width >= 0 || s.WidthCalc.Set || isPctLength(s.Width) || s.AspectRatio > 0 {
		return false
	}
	if !vertCollapsesThroughSide(a, obj, true) || !vertCollapsesThroughSide(a, obj, false) {
		return false
	}
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if excludedFromMarginCollapse(k) || isWhitespaceText(k) || skipsDetailsContent(obj, k) {
			continue
		}
		if !isFlowBlock(k) && !(k.Style != nil && k.Style.Display.IsInlineContainer() && holdsBlockContent(a, kid)) {
			return false
		}
		if !vertSelfCollapsing(a, kid) {
			return false
		}
	}
	return true
}

func vertCarrySideMargin(a *Arena, id ObjectID, sideRight bool) float32 {
	obj := a.Get(id)
	if obj.Style == nil {
		return 0
	}
	sideVal := func(o *Object, right bool) float32 {
		var v, resolved float32
		if right {
			v, resolved = o.Style.MarginRight, o.MarginRight
		} else {
			v, resolved = o.Style.MarginLeft, o.MarginLeft
		}
		if isPctLength(v) {
			return resolved
		}
		return carryMargin(v)
	}
	m := sideVal(obj, sideRight)
	if vertSelfCollapsing(a, id) {
		other := sideVal(obj, !sideRight)
		m = collapseMargin(m, other)
		if kid := vertAdjoiningBlockChild(a, obj, sideRight); kid != 0 {
			m = collapseMargin(m, vertCarrySideMargin(a, kid, sideRight))
		}
		return m
	}
	if !vertCollapsesThroughSide(a, obj, sideRight) {
		return m
	}
	if kid := vertAdjoiningBlockChild(a, obj, sideRight); kid != 0 {
		m = collapseMargin(m, vertCarrySideMargin(a, kid, sideRight))
	}
	return m
}

func verticalFitContentW(a *Arena, id ObjectID) float32 {
	obj := a.Get(id)
	blockW := float32(0)
	hasBlockKid := false
	allShrunk := true
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone || isOutOfFlow(k.Style) || k.Style.Float != style.FloatNone {
			continue
		}
		if !isBlock(k) && !holdsBlockContent(a, kid) {
			continue
		}
		hasBlockKid = true
		outer := k.MarginLeft + k.BorderW() + k.MarginRight
		if outer >= maxFlexMeasureWidth {
			allShrunk = false
		}
		if outer > blockW {
			blockW = outer
		}
	}
	if hasBlockKid && allShrunk && blockW > 0 {
		return blockW
	}
	if sx, right, ok := inlineExtent(a, id); ok && right > sx {
		return right - sx
	}
	if mw := itemMaxContentW(a, id); mw > 0 {
		return mw
	}
	return blockW
}

func layoutVerticalBlockFlow(a *Arena, id ObjectID, containingW, childH float32) float32 {
	obj := a.Get(id)
	reverse := verticalBlockReverse(obj.Style)
	contentX := obj.X + obj.BorderLeft + obj.PaddingLeft
	contentY := obj.Y + obj.BorderTop + obj.PaddingTop
	contentW := obj.W
	if contentW <= 0 && resolveBoxWidth(a, obj.Style, containingW) < 0 {
		contentW = containingW - obj.BorderLeft - obj.PaddingLeft - obj.PaddingRight - obj.BorderRight
	}
	if contentW < 0 {
		contentW = 0
	}
	containerH := definiteH(a, id)
	hasDefH := containerH >= 0
	contentH := obj.H
	if hasDefH {
		contentH = containerH
	}
	x := float32(0)
	var fieldsetLegend ObjectID
	if obj.Node != nil && obj.Node.Data == "fieldset" {
		for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone {
				continue
			}
			if k.Node != nil && k.Node.Data == "legend" {
				fieldsetLegend = kid
				break
			}
		}
	}
	if fieldsetLegend != 0 {
		if reverse {
			x = -(obj.BorderRight + obj.PaddingRight)
		} else {
			x = -(obj.BorderLeft + obj.PaddingLeft)
		}
	}
	prevEndMargin := float32(0)
	firstChild := true
	maxInline := float32(0)
	var placed []ObjectID
	order := make([]ObjectID, 0, 4)
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		order = append(order, kid)
	}
	if fieldsetLegend != 0 {
		reordered := make([]ObjectID, 0, len(order))
		reordered = append(reordered, fieldsetLegend)
		for _, kid := range order {
			if kid != fieldsetLegend {
				reordered = append(reordered, kid)
			}
		}
		order = reordered
	}
	for _, kid := range order {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone {
			continue
		}
		if !isBlock(k) && !holdsBlockContent(a, kid) {
			continue
		}
		if isOutOfFlow(k.Style) || k.Style.Float != style.FloatNone {
			continue
		}
		resolveBoxSizes(a, k, contentW, childH)
		k = a.Get(kid)
		if hasDefH {
			s := k.Style
			oldPadL, oldPadR := k.PaddingLeft, k.PaddingRight
			oldPadT, oldPadB := k.PaddingTop, k.PaddingBottom
			oldWExtra := k.MarginLeft + k.MarginRight + oldPadL + oldPadR
			if !s.MarginLeftAuto {
				k.MarginLeft = marginPctLen(a, s.MarginLeft, contentH)
			}
			if !s.MarginRightAuto {
				k.MarginRight = marginPctLen(a, s.MarginRight, contentH)
			}
			k.MarginTop = flexMarginTop(a, s, contentH)
			k.MarginBottom = flexMarginBottom(a, s, contentH)
			k.PaddingTop = pctLen(a, s.PaddingTop, contentH)
			k.PaddingBottom = pctLen(a, s.PaddingBottom, contentH)
			k.PaddingLeft = pctLen(a, s.PaddingLeft, contentH)
			k.PaddingRight = pctLen(a, s.PaddingRight, contentH)
			if resolveBoxWidth(a, s, contentW) < 0 && !s.Display.IsInlineContainer() && k.flags&flagFlexSized == 0 {
				k.W -= (k.MarginLeft + k.MarginRight + k.PaddingLeft + k.PaddingRight) - oldWExtra
				if k.W < 0 {
					k.W = 0
				}
				clampWidth(a, k, contentW)
			} else if s.BoxSizing == style.BoxSizingBorderBox && resolveBoxWidth(a, s, contentW) >= 0 {
				k.W -= (k.PaddingLeft + k.PaddingRight) - (oldPadL + oldPadR)
				if k.W < 0 {
					k.W = 0
				}
			}
			if s.BoxSizing == style.BoxSizingBorderBox && k.DefiniteH >= 0 {
				k.H -= (k.PaddingTop + k.PaddingBottom) - (oldPadT + oldPadB)
				if k.H < 0 {
					k.H = 0
				}
				k.DefiniteH = k.H
			}
			k = a.Get(kid)
		}
		sizedByPass := blockifiesChildren(k.Style) || isTableStructure(k.Style)
		if hasDefH && (!sizedByPass || k.Style.Display == style.DisplayFlex) && flexWritingVertical(k.Style) && k.Style.AspectRatio == 0 && resolveBoxHeight(a, k.Style, childH) < 0 {
			h := contentH - k.MarginTop - k.MarginBottom - k.PaddingTop - k.PaddingBottom - k.BorderTop - k.BorderBottom
			if h < 0 {
				h = 0
			}
			k.H = h
			k.DefiniteH = h
		}
		if !sizedByPass && !verticalWidthWaived(a, kid, k) && resolveBoxWidth(a, k.Style, contentW) < 0 {
			extra := k.PaddingLeft + k.PaddingRight + k.BorderLeft + k.BorderRight
			measureW := maxFlexMeasureWidth - extra
			if measureW < 0 {
				measureW = 0
			}
			k.X, k.Y = contentX, contentY
			k.W = measureW
			k = a.Get(kid)
			blockIntoSized(a, kid, maxFlexMeasureWidth)
			if !blockifiesChildren(a.Get(kid).Style) {
				inlineInto(a, kid)
			}
			k = a.Get(kid)
			var w float32
			if flexWritingVertical(k.Style) {
				w = k.W
				if w <= 0 || w >= measureW {
					w = verticalMaxContentBlock(a, kid)
				}
			} else {
				w = verticalFitContentW(a, kid)
				if avail := contentW - k.MarginLeft - k.MarginRight; w > avail {
					w = avail
					if w < 0 {
						w = 0
					}
				}
			}
			clearInlineLaidOut(a, kid)
			k = a.Get(kid)
			if w > 0 && w < measureW {
				k.W = w
			} else if w <= 0 {
				k.W = 0
			}
			clampWidth(a, k, contentW)
			k = a.Get(kid)
		}
		var startMargin float32
		if firstChild {
			firstChild = false
			if vertCollapsesThroughSide(a, obj, reverse) {
				startMargin = 0
			} else {
				startMargin = vertCarrySideMargin(a, kid, reverse)
			}
		} else {
			startMargin = collapseMargin(prevEndMargin, vertCarrySideMargin(a, kid, reverse))
		}
		cursor := x + startMargin
		k = a.Get(kid)
		var desiredLeft float32
		if reverse {
			desiredLeft = contentX + contentW - cursor - k.BorderW()
		} else {
			desiredLeft = contentX + cursor
		}
		k.X = desiredLeft
		k.Y = contentY + k.MarginTop
		placed = append(placed, kid)
		containW := contentW
		if bw := k.BorderW(); bw > 0 {
			containW = bw
		}
		blockIntoSized(a, kid, containW)
		if !blockifiesChildren(a.Get(kid).Style) {
			inlineInto(a, kid)
		}
		k = a.Get(kid)
		if reverse {
			if dx := contentX + contentW - cursor - (k.X + k.BorderW()); dx != 0 {
				shiftSubtree(a, kid, dx, 0)
				k = a.Get(kid)
			}
		} else if k.X != desiredLeft {
			shiftSubtree(a, kid, desiredLeft-k.X, 0)
			k = a.Get(kid)
		}
		x = cursor + k.BorderW()
		if vertSelfCollapsing(a, kid) {
			prevEndMargin = 0
		} else {
			prevEndMargin = vertCarrySideMargin(a, kid, !reverse)
		}
		if outer := k.MarginTop + k.BorderH() + k.MarginBottom; outer > maxInline {
			maxInline = outer
		}
	}
	blockExtent := x
	if len(placed) > 0 && !vertCollapsesThroughSide(a, obj, !reverse) {
		blockExtent += prevEndMargin
	}
	obj = a.Get(id)
	if definiteH(a, id) < 0 {
		obj.H = maxInline
	}
	if !verticalWidthWaived(a, id, obj) {
		obj.W = blockExtent
		clampWidth(a, obj, containingW)
		obj = a.Get(id)
		if reverse {
			if dx := obj.W - contentW; dx != 0 {
				for _, pid := range placed {
					shiftSubtree(a, pid, dx, 0)
				}
			}
		}
	}
	return blockExtent
}
