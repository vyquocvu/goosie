package layout

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/style"
)

func edgeDeclared(v float32) bool { return v > 0 || v <= -9000 }

func collapsesThroughTop(a *Arena, obj *Object) bool {
	if obj.Style == nil {
		return false
	}
	blockifiedInline := obj.Style.Display.IsInlineContainer() && holdsBlockObject(a, obj)
	if startsNewFC(a, obj) && !blockifiedInline {
		return false
	}
	return !edgeDeclared(obj.Style.UsedBorderWidths()[0]) && !edgeDeclared(obj.Style.PaddingTop)
}

func collapsesThroughBottom(a *Arena, obj *Object) bool {
	if obj.Style == nil {
		return false
	}
	blockifiedInline := obj.Style.Display.IsInlineContainer() && holdsBlockObject(a, obj)
	if startsNewFC(a, obj) && !blockifiedInline {
		return false
	}
	if obj.flags&flagMinHeightClamped != 0 {
		return false
	}
	return obj.Style.Height < 0 &&
		!edgeDeclared(obj.Style.UsedBorderWidths()[2]) && !edgeDeclared(obj.Style.PaddingBottom)
}

func selfCollapsingBox(a *Arena, id ObjectID) bool {
	obj := a.Get(id)
	if obj == nil || obj.Style == nil || obj.BorderH() > 0 {
		return false
	}
	if obj.Node != nil && obj.Node.Text() && strings.TrimSpace(obj.TextContent()) != "" {
		return false
	}
	s := obj.Style
	if isOutOfFlow(s) || s.Float != style.FloatNone {
		return false
	}
	if resolveBoxHeight(a, s, definiteH(a, obj.Parent)) >= 0 || s.AspectRatio > 0 {
		return false
	}
	if !collapsesThroughTop(a, obj) || !collapsesThroughBottom(a, obj) {
		return false
	}
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if excludedFromMarginCollapse(k) || isWhitespaceText(k) {
			continue
		}
		if !isFlowBlock(k) && !(k.Style != nil && k.Style.Display.IsInlineContainer() && holdsBlockContent(a, kid)) {
			return false
		}
		if !selfCollapsingBox(a, kid) {
			return false
		}
	}
	return true
}

func firstCollapsingChild(a *Arena, obj *Object) ObjectID {
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if excludedFromMarginCollapse(k) || isWhitespaceText(k) || skipsDetailsContent(obj, k) {
			continue
		}
		if isFlowBlock(k) || (k.Style.Display.IsInlineContainer() && holdsBlockContent(a, kid)) {
			return kid
		}
		return 0
	}
	return 0
}

func lastCollapsingChild(a *Arena, obj *Object) ObjectID {
	var last ObjectID
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if excludedFromMarginCollapse(k) || isWhitespaceText(k) || skipsDetailsContent(obj, k) {
			continue
		}
		if !(isFlowBlock(k) || (k.Style.Display.IsInlineContainer() && holdsBlockContent(a, kid))) {
			return 0
		}
		last = kid
	}
	return last
}

func excludedFromMarginCollapse(k *Object) bool {
	if k.Style == nil || k.Style.Display == style.DisplayNone {
		return true
	}
	return isOutOfFlow(k.Style) || isFlowFloat(k.Style)
}

func skipsDetailsContent(parent, kid *Object) bool {
	if parent.Node == nil || parent.Node.Data != "details" || parent.Node.HasAttribute("open") {
		return false
	}
	return kid.Node == nil || kid.Node.Data != "summary"
}

func carryMargin(v float32) float32 {
	if v == style.MarginAuto || isPctLength(v) {
		return 0
	}
	return v
}

func carryTop(a *Arena, id ObjectID) marginSet {
	obj := a.Get(id)
	if obj.Style == nil {
		return marginSet{}
	}
	m := singleMargin(carryMargin(obj.Style.MarginTop))
	if selfCollapsingBox(a, id) {
		m = combineMargins(m, singleMargin(carryMargin(obj.Style.MarginBottom)))
		if kid := firstCollapsingChild(a, obj); kid != 0 {
			m = combineMargins(m, carryTop(a, kid))
		}
		return m
	}
	if !collapsesThroughTop(a, obj) {
		return m
	}
	if kid := firstCollapsingChild(a, obj); kid != 0 {
		m = combineMargins(m, carryTop(a, kid))
	}
	return m
}

func carryBottom(a *Arena, id ObjectID) marginSet {
	obj := a.Get(id)
	if obj.Style == nil {
		return marginSet{}
	}
	if selfCollapsingBox(a, id) {
		return marginSet{}
	}
	m := singleMargin(carryMargin(obj.Style.MarginBottom))
	if !collapsesThroughBottom(a, obj) {
		return m
	}
	if kid := lastCollapsingChild(a, obj); kid != 0 {
		m = combineMargins(m, carryBottom(a, kid))
	}
	return m
}

type marginSet struct {
	positive float32
	negative float32
}

func (m marginSet) value() float32 {
	return m.positive + m.negative
}

func singleMargin(v float32) marginSet {
	if v > 0 {
		return marginSet{positive: v}
	}
	return marginSet{negative: v}
}

func combineMargins(a, b marginSet) marginSet {
	return marginSet{
		positive: maxF(a.positive, b.positive),
		negative: minF(a.negative, b.negative),
	}
}

func collapseMargin(a, b float32) float32 {
	if a >= 0 && b >= 0 {
		return maxF(a, b)
	}
	if a < 0 && b < 0 {
		return minF(a, b)
	}
	return a + b
}

func maxF(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func minF(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}
