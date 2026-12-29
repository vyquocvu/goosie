package layout

import (
	"sort"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

type containingBlock struct {
	x0, y0, w, h float32
}

func (o *Object) isMiddleInlineFrag(i int) bool {
	return i < len(o.InlineMiddleFrags) && o.InlineMiddleFrags[i]
}

func inlineContainingBlock(a *Arena, id ObjectID, obj *Object) (containingBlock, int, bool) {
	frags := obj.InlineFragments
	if len(frags) == 0 && holdsBlockContent(a, id) {
		cb := containingBlock{
			x0: obj.X + obj.BorderLeft,
			y0: obj.Y + obj.BorderTop,
			w:  obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight,
			h:  obj.H + obj.PaddingTop + obj.PaddingBottom,
		}
		if flexWritingVertical(obj.Style) {
			cb.h = obj.PaddingTop + obj.PaddingBottom + obj.BorderTop + obj.BorderBottom
			cb.w = obj.W + obj.PaddingLeft + obj.PaddingRight
		}
		return cb, -1, false
	}
	firstIdx, lastIdx := -1, -1
	midIdx := -1
	for i := range frags {
		if obj.isMiddleInlineFrag(i) {
			if midIdx < 0 {
				midIdx = i
			}
			continue
		}
		if firstIdx < 0 {
			firstIdx = i
		}
		lastIdx = i
	}
	x0, y0 := frags[0].X0, frags[0].Y0
	x1, y1 := frags[0].X1, frags[0].Y1
	for _, f := range frags[1:] {
		x0, y0 = minF(x0, f.X0), minF(y0, f.Y0)
		x1, y1 = maxF(x1, f.X1), maxF(y1, f.Y1)
	}
	s := obj.Style
	if firstIdx < 0 {
		m := frags[midIdx]
		if flexWritingVertical(s) {
			y0, y1 = m.Y0, m.Y0
		} else {
			x0, x1 = m.X0, m.X0
		}
		return containingBlock{x0: x0, y0: y0, w: x1 - x0, h: y1 - y0}, -1, false
	}
	first, last := frags[firstIdx], frags[lastIdx]
	if flexWritingVertical(s) {
		if verticalInlineReverse(s) {
			y0, y1 = last.Y0, first.Y1
		} else {
			y0, y1 = first.Y0, last.Y1
		}
	} else if s.Direction == "rtl" {
		x0, x1 = last.X0, first.X1
	} else {
		x0, x1 = first.X0, last.X1
	}
	return containingBlock{x0: x0, y0: y0, w: x1 - x0, h: y1 - y0}, firstIdx, true
}

func Positioning(a *Arena, root ObjectID, viewportW, viewportH float32) {
	icb := containingBlock{w: viewportW, h: viewportH}
	anchors := map[string]ObjectID{}
	anchorNodes := map[dom.NodeID]ObjectID{}
	for i := range a.Objects {
		obj := &a.Objects[i]
		if obj.Node != nil && obj.Style != nil {
			anchorNodes[obj.Node.ID] = ObjectID(i)
		}
		if obj.Node != nil && obj.Node.Element() && obj.Style != nil && obj.Style.Rare != nil && obj.Style.Rare.AnchorName != "" {
			anchors[obj.Style.Rare.AnchorName] = ObjectID(i)
		}
	}
	positionSubtree(a, root, icb, icb, icb, anchors, anchorNodes, nil)
}

func positionSubtree(a *Arena, id ObjectID, cb, icb, fixedCB containingBlock, anchors map[string]ObjectID, anchorNodes map[dom.NodeID]ObjectID, parent *Object) {
	obj := a.Get(id)
	s := obj.Style
	if s != nil && s.Display == style.DisplayNone {
		return
	}
	element := obj.Node == nil || obj.Node.Element()
	if s != nil && element {
		switch s.Position {
		case style.PositionRelative:
			if obj.posShiftX != 0 || obj.posShiftY != 0 {
				shiftSubtree(a, id, -obj.posShiftX, -obj.posShiftY)
				obj = a.Get(id)
				obj.posShiftX, obj.posShiftY = 0, 0
			}
			rel := containingBlock{cb.x0, cb.y0, cb.w, cb.h}
			parentID := obj.Parent
			if parent := a.Get(parentID); parent != nil && parent.Style != nil {
				x0, y0, x1, y1 := parent.ContentRect()
				rel = containingBlock{x0, y0, x1 - x0, y1 - y0}
			}
			relH := rel.h
			if !relativePctHeightDefinite(a, parentID) {
				relH = -1
			}
			dx := -pctLen(a, s.Right, rel.w)
			if s.HasLeft {
				dx = pctLen(a, s.Left, rel.w)
			}
			dy := -pctLenV(a, s.Bottom, relH)
			if s.HasTop {
				dy = pctLenV(a, s.Top, relH)
			}
			if relH < 0 {
				if s.HasTop && isPctLength(s.Top) {
					dy = 0
				} else if !s.HasTop && isPctLength(s.Bottom) {
					dy = 0
				}
			}
			shiftSubtree(a, id, dx, dy)
			obj = a.Get(id)
			obj.posShiftX, obj.posShiftY = dx, dy
		case style.PositionSticky:
			if obj.posShiftX != 0 || obj.posShiftY != 0 {
				shiftSubtree(a, id, -obj.posShiftX, -obj.posShiftY)
				obj = a.Get(id)
				obj.posShiftX, obj.posShiftY = 0, 0
			}
			a.HasViewportDependentPos = true
			obj.StaticX, obj.StaticY = obj.X, obj.Y
			dx, dy := stickyShift(a, id, obj, icb)
			obj = a.Get(id)
			if dx != 0 || dy != 0 {
				shiftSubtree(a, id, dx, dy)
				obj = a.Get(id)
			}
			obj.posShiftX, obj.posShiftY = dx, dy
		case style.PositionAbsolute:
			placeOutOfFlow(a, id, cb, anchors, anchorNodes, parent)
			obj = a.Get(id)
		case style.PositionFixed:
			a.HasViewportDependentPos = true
			placeOutOfFlow(a, id, fixedCB, anchors, anchorNodes, nil)
			obj = a.Get(id)
		}
		if s.OffsetPath != "" && s.OffsetPath != "none" && s.OffsetDistance != 0 {
			if obj.motionShiftX != 0 || obj.motionShiftY != 0 {
				shiftSubtree(a, id, -obj.motionShiftX, -obj.motionShiftY)
				obj = a.Get(id)
				obj.motionShiftX, obj.motionShiftY = 0, 0
			}
			dx, dy := computeMotionOffset(s.OffsetPath, s.OffsetDistance)
			if dx != 0 || dy != 0 {
				shiftSubtree(a, id, dx, dy)
				obj = a.Get(id)
			}
			obj.motionShiftX, obj.motionShiftY = dx, dy
		}
	}

	childCB := cb
	if element && s != nil && s.Position != style.PositionStatic {
		if s.Display.IsInlineContainer() && (len(obj.InlineFragments) > 0 || holdsBlockContent(a, id)) {
			cb2, firstIdx, hasReal := inlineContainingBlock(a, id, obj)
			x0, y0, x1, y1 := cb2.x0, cb2.y0, cb2.x0+cb2.w, cb2.y0+cb2.h
			if hasReal && !flexWritingVertical(s) {
				first := obj.InlineFragments[firstIdx]
				if prev := obj.PrevSibling; prev != 0 && hasMulticolAncestor(a, obj) {
					if po := a.Get(prev); po != nil && po.flags&flagAnonymous != 0 {
						if px0, py0, px1, py1, ok := inlineFragmentBounds(a, prev); ok && py1 > py0 && py1-py0 <= first.Y1-first.Y0+0.5 {
							if d := first.Y0 - py1; d > -0.5 && d < 0.5 {
								y0 = py0
								if s.Direction == "rtl" {
									x1 = px0
								} else {
									x0 = px1
								}
							}
						}
					}
				}
			}
			childCB = containingBlock{x0: x0, y0: y0, w: x1 - x0, h: y1 - y0}
		} else {
			childCB = containingBlock{
				x0: obj.X + obj.BorderLeft,
				y0: obj.Y + obj.BorderTop,
				w:  obj.W + obj.PaddingLeft + obj.PaddingRight,
				h:  obj.H + obj.PaddingTop + obj.PaddingBottom,
			}
		}
	}
	childFixedCB := fixedCB
	if element && s != nil && style.EstablishesFixedContainingBlock(s) {
		childFixedCB = containingBlock{
			x0: obj.X + obj.BorderLeft,
			y0: obj.Y + obj.BorderTop,
			w:  obj.W + obj.PaddingLeft + obj.PaddingRight,
			h:  obj.H + obj.PaddingTop + obj.PaddingBottom,
		}
	}
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		positionSubtree(a, kid, childCB, icb, childFixedCB, anchors, anchorNodes, obj)
	}
}

func axisScrollContainer(s *style.ComputedStyle, vertical bool) bool {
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

func stickyScrollBarrier(a *Arena, id ObjectID) (ObjectID, bool, bool) {
	for pid := a.Get(id).Parent; pid != 0; {
		p := a.Get(pid)
		if p == nil {
			break
		}
		if p.Style != nil && p.Style.Position == style.PositionAbsolute {
			for qid := p.Parent; qid != 0; {
				q := a.Get(qid)
				if q == nil {
					break
				}
				if q.Style != nil && q.Style.Position != style.PositionStatic {
					return qid, false, true
				}
				qid = q.Parent
			}
			return 0, true, true
		}
		pid = p.Parent
	}
	return 0, false, false
}

func absposContainedBy(a *Arena, id ObjectID, root ObjectID) bool {
	for pid := a.Get(id).Parent; pid != 0; {
		p := a.Get(pid)
		if p == nil {
			return false
		}
		if pid == root {
			return p.Style != nil && p.Style.Position != style.PositionStatic
		}
		if p.Style != nil && p.Style.Position != style.PositionStatic {
			return true
		}
		pid = p.Parent
	}
	return false
}

func absposContainingBlock(a *Arena, id ObjectID, icb containingBlock) containingBlock {
	for pid := a.Get(id).Parent; pid != 0; {
		p := a.Get(pid)
		if p == nil {
			break
		}
		if p.Style != nil && p.Style.Position != style.PositionStatic {
			if p.Style.Display.IsInlineContainer() && (len(p.InlineFragments) > 0 || holdsBlockContent(a, pid)) {
				cb, _, _ := inlineContainingBlock(a, pid, p)
				return cb
			}
			return containingBlock{
				x0: p.X + p.BorderLeft,
				y0: p.Y + p.BorderTop,
				w:  p.W + p.PaddingLeft + p.PaddingRight,
				h:  p.H + p.PaddingTop + p.PaddingBottom,
			}
		}
		pid = p.Parent
	}
	return icb
}

func scrollableOverflowExtent(a *Arena, root ObjectID, vertical bool, icb containingBlock) (float32, float32, bool) {
	var start, end float32
	found := false
	anchors := map[string]ObjectID{}
	anchorNodes := map[dom.NodeID]ObjectID{}
	var walk func(ObjectID)
	walk = func(id ObjectID) {
		for kid := a.Get(id).FirstKid; kid != 0; {
			o := a.Get(kid)
			if o == nil {
				break
			}
			next := o.NextSibling
			if o.Style != nil && o.Style.Display != style.DisplayNone && o.Style.Position != style.PositionFixed {
				contained := true
				abspos := o.Style.Position == style.PositionAbsolute
				if abspos {
					contained = absposContainedBy(a, kid, root)
				}
				if contained {
					if abspos {
						placeOutOfFlow(a, kid, absposContainingBlock(a, kid, icb), anchors, anchorNodes, a.Get(o.Parent))
						o = a.Get(kid)
					}
					x0, y0, x1, y1 := o.BorderRect()
					if (x1 > x0 || y1 > y0) || len(o.InlineFragments) > 0 {
						s, e := y0-o.MarginTop, y1+o.MarginBottom
						if !vertical {
							s, e = x0-o.MarginLeft, x1+o.MarginRight
						}
						if !found {
							start, end, found = s, e, true
						} else {
							if s < start {
								start = s
							}
							if e > end {
								end = e
							}
						}
					}
					if !axisScrollContainer(o.Style, vertical) {
						walk(kid)
					}
				}
			}
			kid = next
		}
	}
	if rootObj := a.Get(root); rootObj != nil {
		walk(root)
	}
	return start, end, found
}

func scrollportFor(a *Arena, id ObjectID, vertical bool, icb containingBlock) (containingBlock, float32) {
	barrierID, barrierICB, hasBarrier := stickyScrollBarrier(a, id)
	if hasBarrier && barrierICB {
		if vertical {
			return icb, a.RootScrollY
		}
		return icb, a.RootScrollX
	}
	passedBarrier := !hasBarrier
	for pid := a.Get(id).Parent; pid != 0; pid = a.Get(pid).Parent {
		if pid == barrierID {
			passedBarrier = true
		}
		if !passedBarrier {
			continue
		}
		p := a.Get(pid)
		if p.Style == nil || !axisScrollContainer(p.Style, vertical) {
			continue
		}
		pb := containingBlock{
			x0: p.X + p.BorderLeft + p.PaddingLeft,
			y0: p.Y + p.BorderTop + p.PaddingTop,
			w:  p.W,
			h:  p.H,
		}
		var scroll float32
		if a.ScrollProvider != nil {
			if vertical {
				scroll = float32(a.ScrollProvider(p, "scrollTop"))
			} else {
				scroll = float32(a.ScrollProvider(p, "scrollLeft"))
			}
		}
		return pb, scroll
	}
	if vertical {
		return icb, a.RootScrollY
	}
	return icb, a.RootScrollX
}

func subtreeMarginBox(a *Arena, root ObjectID) (float32, float32, float32, float32, bool) {
	var x0, y0, x1, y1 float32
	found := false
	stack := []ObjectID{}
	if parent := a.Get(root); parent != nil {
		stack = append(stack, parent.FirstKid)
	}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if id == 0 {
			continue
		}
		o := a.Get(id)
		if o == nil {
			continue
		}
		if o.Style != nil && (o.Style.Position == style.PositionAbsolute || o.Style.Position == style.PositionFixed) {
			continue
		}
		ox0, oy0, ox1, oy1 := o.BorderRect()
		ox0 -= o.MarginLeft
		oy0 -= o.MarginTop
		ox1 += o.MarginRight
		oy1 += o.MarginBottom
		if !found {
			x0, y0, x1, y1 = ox0, oy0, ox1, oy1
			found = true
		} else {
			if ox0 < x0 {
				x0 = ox0
			}
			if oy0 < y0 {
				y0 = oy0
			}
			if ox1 > x1 {
				x1 = ox1
			}
			if oy1 > y1 {
				y1 = oy1
			}
		}
		stack = append(stack, o.FirstKid)
		stack = append(stack, o.NextSibling)
	}
	return x0, y0, x1, y1, found
}

func stickyOrigin(a *Arena, obj *Object) (float32, float32) {
	if obj == nil || obj.Style == nil || !obj.Style.Display.IsInlineContainer() || obj.W != 0 || obj.H != 0 {
		return obj.X, obj.Y
	}
	if x, y, ok := stickyDescendantOrigin(a, obj); ok {
		return x, y
	}
	return obj.X, obj.Y
}

func stickyDescendantOrigin(a *Arena, obj *Object) (float32, float32, bool) {
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone || isOutOfFlow(k.Style) {
			continue
		}
		x0, y0, x1, y1 := k.BorderRect()
		if x1 > x0 || y1 > y0 {
			return x0, y0, true
		}
		if x, y, ok := stickyDescendantOrigin(a, k); ok {
			return x, y, true
		}
	}
	return 0, 0, false
}

func stickyClimbs(d style.Display) bool {
	switch d {
	case style.DisplayInline, style.DisplayInlineListItem, style.DisplayTableRow, style.DisplayTableRowGroup,
		style.DisplayTableHeaderGroup, style.DisplayTableFooterGroup:
		return true
	}
	return false
}

func stickyShift(a *Arena, id ObjectID, obj *Object, icb containingBlock) (float32, float32) {
	s := obj.Style
	parentObj := a.Get(obj.Parent)
	hasParent := parentObj != nil && parentObj.Style != nil
	var px0, py0, px1, py1 float32
	if hasParent {
		cbObj := parentObj
		for cbObj != nil && cbObj.Style != nil && cbObj.Parent != 0 && stickyClimbs(cbObj.Style.Display) {
			cbObj = a.Get(cbObj.Parent)
		}
		px0, py0, px1, py1 = cbObj.ContentRect()
	}
	bw := obj.BorderW()
	bh := obj.BorderH()
	ox, oy := stickyOrigin(a, obj)
	if s.Display.IsInlineContainer() && obj.W == 0 && obj.H == 0 {
		obj.X, obj.Y = ox, oy
		obj.StaticX, obj.StaticY = ox, oy
	}
	var dx, dy float32
	if s.HasTop || s.HasBottom {
		pb, scrollY := scrollportFor(a, id, true, icb)
		if s.HasBottom {
			inset := pctLenV(a, s.Bottom, pb.h)
			dy = pb.y0 + pb.h - inset + scrollY - (obj.Y + bh)
			if dy > 0 {
				dy = 0
			}
		}
		if s.HasTop {
			inset := pctLenV(a, s.Top, pb.h)
			topDy := pb.y0 + scrollY + inset - (oy + dy)
			if topDy > 0 {
				dy += topDy
			}
		}
		if hasParent && axisScrollContainer(parentObj.Style, true) {
			if _, ey0, _, ey1, found := subtreeMarginBox(a, obj.Parent); found {
				if ey1 > py1 {
					py1 = ey1
				}
				if ey0 < py0 {
					py0 = ey0
				}
			}
			if sy0, sy1, found := scrollableOverflowExtent(a, obj.Parent, true, icb); found {
				if v := sy1 - parentObj.PaddingBottom; v > py1 {
					py1 = v
				}
				if v := sy0 + parentObj.PaddingTop; v < py0 {
					py0 = v
				}
			}
		}
		if hasParent {
			maxDy := py1 - (oy + bh + obj.MarginBottom)
			if dy > maxDy {
				dy = maxDy
			}
			minDy := py0 - (oy - obj.MarginTop)
			if dy < minDy {
				dy = minDy
			}
		}
	}
	if s.HasLeft || s.HasRight {
		pb, scrollX := scrollportFor(a, id, false, icb)
		rtl := hasParent && parentObj.Style != nil && !flexWritingVertical(parentObj.Style) && parentObj.Style.Direction == "rtl"
		if rtl && s.HasLeft && s.HasRight {
			inset := pctLen(a, s.Left, pb.w)
			if d := pb.x0 + scrollX + inset - (ox + dx); d > 0 {
				dx += d
			}
			inset = pctLen(a, s.Right, pb.w)
			if d := pb.x0 + pb.w - inset + scrollX - (ox + dx + bw); d < 0 {
				dx += d
			}
		} else {
			if s.HasRight {
				inset := pctLen(a, s.Right, pb.w)
				dx = pb.x0 + pb.w - inset + scrollX - (obj.X + bw)
				if dx > 0 {
					dx = 0
				}
			}
			if s.HasLeft {
				inset := pctLen(a, s.Left, pb.w)
				leftDx := pb.x0 + scrollX + inset - (ox + dx)
				if leftDx > 0 {
					dx += leftDx
				}
			}
		}
		if hasParent && axisScrollContainer(parentObj.Style, false) {
			if ex0, _, ex1, _, found := subtreeMarginBox(a, obj.Parent); found {
				if ex1 > px1 {
					px1 = ex1
				}
				if ex0 < px0 {
					px0 = ex0
				}
			}
			if sx0, sx1, found := scrollableOverflowExtent(a, obj.Parent, false, icb); found {
				if v := sx1 - parentObj.PaddingRight; v > px1 {
					px1 = v
				}
				if v := sx0 + parentObj.PaddingLeft; v < px0 {
					px0 = v
				}
			}
		}
		if hasParent {
			maxDx := px1 - (ox + bw + obj.MarginRight)
			if dx > maxDx {
				dx = maxDx
			}
			minDx := px0 - (ox - obj.MarginLeft)
			if dx < minDx {
				dx = minDx
			}
		}
	}
	return dx, dy
}

func verticalChild(s *style.ComputedStyle) bool {
	return s != nil && (s.WritingMode == "vertical-rl" || s.WritingMode == "vertical-lr")
}

func flexStaticOffsets(parent, child *Object) (float32, float32) {
	if parent == nil || parent.Style == nil || child == nil || child.Style == nil {
		return 0, 0
	}
	s := parent.Style
	vertical := s.WritingMode == "vertical-rl" || s.WritingMode == "vertical-lr"
	dir := s.FlexDirection
	if vertical {
		switch dir {
		case style.FlexRow:
			dir = style.FlexColumn
		case style.FlexRowReverse:
			dir = style.FlexColumnReverse
		case style.FlexColumn:
			dir = style.FlexRow
		case style.FlexColumnReverse:
			dir = style.FlexRowReverse
		}
	}
	row := dir == style.FlexRow || dir == style.FlexRowReverse
	mainSize, crossSize := parent.W, parent.H
	mainChild := child.BorderW() + child.MarginLeft + child.MarginRight
	crossChild := child.BorderH() + child.MarginTop + child.MarginBottom
	if !row {
		mainSize, crossSize = parent.H, parent.W
		mainChild, crossChild = child.BorderH()+child.MarginTop+child.MarginBottom, child.BorderW()+child.MarginLeft+child.MarginRight
	}
	mainFree := mainSize - mainChild
	crossFree := crossSize - crossChild
	reverse := dir == style.FlexRowReverse || dir == style.FlexColumnReverse
	if row && s.Direction == "rtl" {
		reverse = !reverse
	}
	if vertical && row {
		reverse = s.WritingMode == "vertical-rl"
	} else if vertical && !row && s.Direction == "rtl" {
		reverse = !reverse
	}
	justify := normalizeAxis(s.JustifyContent)
	var mainLead float32
	switch justify {
	case "":
		if reverse {
			mainLead = mainFree
		}
	case "center":
		mainLead = mainFree / 2
	case "flex-start":
		if reverse {
			mainLead = mainFree
		}
	case "flex-end":
		if !reverse {
			mainLead = mainFree
		}
	case "space-around", "space-evenly":
		mainLead = mainFree / 2
	case "space-between":
		if reverse {
			mainLead = mainFree
		}
	}
	rawJustify := strings.ToLower(strings.TrimSpace(s.JustifyContent))
	if row {
		switch rawJustify {
		case "left":
			mainLead = 0
		case "right":
			mainLead = mainFree
		case "start":
			mainLead = 0
			if s.Direction == "rtl" || vertical && reverse {
				mainLead = mainFree
			}
		case "end":
			mainLead = mainFree
			if s.Direction == "rtl" || vertical && reverse {
				mainLead = 0
			}
		}
	} else {
		switch rawJustify {
		case "top", "start", "left":
			mainLead = 0
		case "right":
			if vertical {
				mainLead = mainFree
			} else {
				mainLead = 0
			}
		case "bottom", "end":
			mainLead = mainFree
		}
	}
	if rawJustify == "space-between" && reverse {
		mainLead = mainFree
	}
	align := strings.ToLower(strings.TrimSpace(child.Style.AlignSelf))
	if align == "" || align == "auto" {
		align = strings.ToLower(strings.TrimSpace(s.AlignItems))
	}
	switch align {
	case "", "auto", "normal", "stretch":
		align = "flex-start"
	case "baseline", "first baseline":
		align = "start"
	case "last baseline":
		align = "end"
	}
	crossReverse := s.FlexWrap == style.FlexWrapReverse || s.FlexWrap == style.FlexWrapReverseBalance
	if vertical && !row && s.WritingMode == "vertical-rl" {
		crossReverse = !crossReverse
	}
	if vertical && row && s.Direction == "rtl" {
		crossReverse = !crossReverse
	}
	alignReverse := !row && (s.Direction == "rtl" || vertical && s.WritingMode == "vertical-rl")
	var crossLead float32
	switch align {
	case "center", "safe center", "unsafe center":
		if align == "safe center" && crossFree < 0 && !vertical {
			crossLead = 0
		} else {
			crossLead = crossFree / 2
		}
	case "flex-start":
		if row || vertical {
			if crossReverse {
				crossLead = crossFree
			}
		} else {
			startRight := s.Direction == "rtl"
			if crossReverse {
				startRight = !startRight
			}
			if startRight {
				crossLead = crossFree
			}
		}
	case "flex-end":
		if row || vertical {
			if !crossReverse {
				crossLead = crossFree
			}
		} else {
			startRight := s.Direction == "rtl"
			if crossReverse {
				startRight = !startRight
			}
			if !startRight {
				crossLead = crossFree
			}
		}
	case "start":
		rev := false
		if !row {
			if !vertical && s.Direction == "rtl" {
				rev = true
			} else if vertical && s.WritingMode == "vertical-rl" {
				rev = true
			}
		}
		if rev {
			crossLead = crossFree
		}
	case "end":
		rev := false
		if !row {
			if !vertical && s.Direction == "rtl" {
				rev = true
			} else if vertical && s.WritingMode == "vertical-rl" {
				rev = true
			}
		}
		if !rev {
			crossLead = crossFree
		}
	case "self-start":
		switch {
		case row && verticalChild(child.Style) && child.Style.Direction == "rtl":
			crossLead = crossFree
		case child.Style.WritingMode == "vertical-rl" && child.Style.Direction == "rtl":
			crossLead = crossFree
		case child.Style.WritingMode == s.WritingMode && vertical:
			if alignReverse {
				crossLead = crossFree
			}
		case !row && !vertical:
			if child.Style.Direction == "rtl" {
				crossLead = crossFree
			}
		}
	case "self-end":
		crossLead = crossFree
		if row && verticalChild(child.Style) && child.Style.Direction == "rtl" {
			crossLead = 0
		} else if child.Style.WritingMode == s.WritingMode && vertical && alignReverse {
			crossLead = 0
		} else if !row && !vertical {
			if child.Style.Direction == "rtl" {
				crossLead = 0
			}
		}
	case "left", "right":
		crossLead = 0
		if vertical {
			crossLead = crossFree
		} else if align == "right" {
			crossLead = crossFree
		}
	case "last baseline":
		if alignReverse {
			crossLead = 0
		} else {
			crossLead = crossFree
		}
	case "baseline", "first baseline":
		if alignReverse {
			crossLead = crossFree
		} else {
			crossLead = 0
		}
	default:
		if crossReverse {
			crossLead = crossFree
		}
	}
	if row {
		return mainLead, crossLead
	}
	return crossLead, mainLead
}

func clampAbsPosGeometry(a *Arena, id ObjectID) {
	const lim = float32(1 << 20)
	obj := a.Get(id)
	if obj == nil {
		return
	}
	if obj.W > lim {
		obj.W = lim
	}
	if obj.W < 0 {
		obj.W = 0
	}
	if obj.H > lim {
		obj.H = lim
	}
	if obj.H < 0 {
		obj.H = 0
	}
	maxX := lim - obj.W - obj.PaddingLeft - obj.PaddingRight - obj.BorderLeft - obj.BorderRight
	minX := -lim + obj.BorderLeft
	maxY := lim - obj.H - obj.PaddingTop - obj.PaddingBottom - obj.BorderTop - obj.BorderBottom
	minY := -lim + obj.BorderTop
	dx, dy := float32(0), float32(0)
	if obj.X > maxX {
		dx = maxX - obj.X
	}
	if obj.Y > maxY {
		dy = maxY - obj.Y
	}
	if obj.X+dx < minX {
		dx = minX - obj.X
	}
	if obj.Y+dy < minY {
		dy = minY - obj.Y
	}
	if dx != 0 || dy != 0 {
		shiftSubtree(a, id, dx, dy)
	}
}

func selfAlignStretches(v string) bool {
	switch strings.TrimSpace(strings.ToLower(v)) {
	case "", "normal", "stretch", "auto":
		return true
	}
	return false
}

func placeOutOfFlow(a *Arena, id ObjectID, cb containingBlock, anchors map[string]ObjectID, anchorNodes map[dom.NodeID]ObjectID, parent *Object) {
	obj := a.Get(id)
	s := obj.Style
	obj.flags &^= flagOutOfFlow
	sizeH := cb.h
	if sizeH <= 0 {
		sizeH = -1
	}
	resolveBoxSizes(a, obj, cb.w, sizeH)
	obj = a.Get(id)
	extra := obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight
	vExtra := obj.PaddingTop + obj.PaddingBottom + obj.BorderTop + obj.BorderBottom
	insetL := pctLen(a, s.Left, cb.w)
	insetR := pctLen(a, s.Right, cb.w)
	insetT := pctLenV(a, s.Top, cb.h)
	insetB := pctLenV(a, s.Bottom, cb.h)

	x := obj.StaticX
	w := obj.W
	cbVertical := false
	if s.Position == style.PositionAbsolute {
		for pid := obj.Parent; pid != 0; {
			p := a.Get(pid)
			if p == nil {
				break
			}
			if p.Style != nil && p.Style.Position != style.PositionStatic {
				cbVertical = flexWritingVertical(p.Style)
				break
			}
			pid = p.Parent
		}
	}
	physXSelf, physYSelf := s.JustifySelf, s.AlignSelf
	if cbVertical {
		physXSelf, physYSelf = s.AlignSelf, s.JustifySelf
	}
	tableWrapper := s.Display == style.DisplayTable || s.Display == style.DisplayInlineTable
	stretchX := !tableWrapper && selfAlignStretches(physXSelf)
	stretchY := !tableWrapper && selfAlignStretches(physYSelf)
	shrinkW := resolveBoxWidth(a, s, cb.w) < 0
	if shrinkW {
		if rw, _, replaced := replacedSize(a, obj, cb.w); replaced {
			stretchReplaced := (isIntrinsicSizedControl(obj.Node) || ratioOnlyReplaced(a, obj)) && s.HasLeft && s.HasRight &&
				!(normalizeAxis(physXSelf) == "center" && s.HasLeft && s.HasRight)
			if !stretchReplaced {
				w = rw
				shrinkW = false
			}
		}
	}
	centerX := normalizeAxis(physXSelf) == "center" && s.HasLeft && s.HasRight
	stretched := false
	ltr := s.Direction != "rtl"
	if !shrinkW {
		ml, mr := obj.MarginLeft, obj.MarginRight
		if s.HasLeft && s.HasRight {
			if s.MarginLeftAuto || s.MarginRightAuto {
				rem := cb.w - insetL - insetR - (w + extra)
				if s.MarginLeftAuto && s.MarginRightAuto {
					if rem < 0 {
						if ltr {
							ml, mr = 0, rem
						} else {
							ml, mr = rem, 0
						}
					} else {
						ml = rem / 2
						mr = rem - ml
					}
				} else if s.MarginLeftAuto {
					ml = rem - mr
				} else {
					mr = rem - ml
				}
			}
		} else {
			if s.MarginLeftAuto {
				ml = 0
			}
			if s.MarginRightAuto {
				mr = 0
			}
		}
		obj.MarginLeft, obj.MarginRight = ml, mr
		switch {
		case s.HasLeft:
			x = cb.x0 + obj.MarginLeft + insetL
		case s.HasRight:
			x = cb.x0 + cb.w - obj.MarginRight - insetR - (w + extra)
		}
	} else if s.HasLeft && s.HasRight && !centerX && stretchX {
		ml, mr := float32(0), float32(0)
		if !s.MarginLeftAuto {
			ml = obj.MarginLeft
		}
		if !s.MarginRightAuto {
			mr = obj.MarginRight
		}
		w = cb.w - insetL - insetR - extra - ml - mr
		if w < 0 {
			w = 0
		}
		rem := cb.w - insetL - insetR - (w + extra)
		if s.MarginLeftAuto && s.MarginRightAuto {
			if rem < 0 {
				if ltr {
					ml, mr = 0, rem
				} else {
					ml, mr = rem, 0
				}
			} else {
				ml = rem / 2
				mr = rem - ml
			}
		} else if s.MarginLeftAuto {
			ml = rem - mr
		} else if s.MarginRightAuto {
			mr = rem - ml
		}
		obj.MarginLeft, obj.MarginRight = ml, mr
		shrinkW = false
		stretched = true
		x = cb.x0 + obj.MarginLeft + insetL
	} else {
		if s.MarginLeftAuto {
			obj.MarginLeft = 0
		}
		if s.MarginRightAuto {
			obj.MarginRight = 0
		}
		if s.HasLeft {
			x = cb.x0 + obj.MarginLeft + insetL
		} else if s.HasRight {
			x = obj.StaticX
		}
	}

	y := obj.StaticY
	if !s.HasTop && !s.HasBottom && cb.h > 0 && (y < cb.y0-0.5 || y > cb.y0+cb.h+0.5) {
		y = cb.y0 + obj.MarginTop
	}
	h := obj.H
	explicitH := resolveBoxHeight(a, s, sizeH) >= 0
	centerY := normalizeAxis(physYSelf) == "center" && s.HasTop && s.HasBottom
	if explicitH {
		mt, mb := obj.MarginTop, obj.MarginBottom
		if s.HasTop && s.HasBottom {
			if s.MarginTopAuto || s.MarginBottomAuto {
				rem := cb.h - insetT - insetB - (h + vExtra)
				if s.MarginTopAuto && s.MarginBottomAuto {
					mt = rem / 2
					mb = rem - mt
				} else if s.MarginTopAuto {
					mt = rem - mb
				} else {
					mb = rem - mt
				}
			}
		} else {
			if s.MarginTopAuto {
				mt = 0
			}
			if s.MarginBottomAuto {
				mb = 0
			}
		}
		obj.MarginTop, obj.MarginBottom = mt, mb
		switch {
		case s.HasTop:
			y = cb.y0 + obj.MarginTop + insetT
		case s.HasBottom:
			y = cb.y0 + cb.h - obj.MarginBottom - insetB - (h + vExtra)
		}
	} else if s.HasTop && s.HasBottom && !centerY && stretchY {
		mt, mb := float32(0), float32(0)
		if !s.MarginTopAuto {
			mt = obj.MarginTop
		}
		if !s.MarginBottomAuto {
			mb = obj.MarginBottom
		}
		h = cb.h - insetT - insetB - vExtra - mt - mb
		if h < 0 {
			h = 0
		}
		rem := cb.h - insetT - insetB - (h + vExtra)
		if s.MarginTopAuto && s.MarginBottomAuto {
			mt = rem / 2
			mb = rem - mt
		} else if s.MarginTopAuto {
			mt = rem - mb
		} else if s.MarginBottomAuto {
			mb = rem - mt
		}
		obj.MarginTop, obj.MarginBottom = mt, mb
		explicitH = true
		y = cb.y0 + obj.MarginTop + insetT
	} else {
		if s.MarginTopAuto {
			obj.MarginTop = 0
		}
		if s.MarginBottomAuto {
			obj.MarginBottom = 0
		}
		if s.HasTop {
			y = cb.y0 + obj.MarginTop + insetT
		}
	}

	if parent != nil && parent.Style != nil && (parent.Style.Display == style.DisplayFlex || parent.Style.Display == style.DisplayInlineFlex) {
		if parent.Style.Direction == "rtl" {
		}
		flexX, flexY := flexStaticOffsets(parent, obj)
		if !s.HasLeft && !s.HasRight {
			x += flexX + obj.MarginLeft
		}
		if !s.HasTop && !s.HasBottom {
			y += flexY + obj.MarginTop
		}
	}

	var widthAnchor, heightAnchor, topAnchor, bottomAnchor, leftAnchor, rightAnchor, posAnchor string
	if s.Rare != nil {
		widthAnchor, heightAnchor = s.Rare.WidthAnchor, s.Rare.HeightAnchor
		topAnchor, bottomAnchor = s.Rare.TopAnchor, s.Rare.BottomAnchor
		leftAnchor, rightAnchor = s.Rare.LeftAnchor, s.Rare.RightAnchor
		posAnchor = s.Rare.PositionAnchor
	}
	if widthAnchor != "" {
		if asz, ok := resolveAnchorSize(a, widthAnchor, posAnchor, anchors, false); ok {
			w = asz - extra
			if w < 0 {
				w = 0
			}
			shrinkW = false
		}
	}
	if heightAnchor != "" {
		if asz, ok := resolveAnchorSize(a, heightAnchor, posAnchor, anchors, true); ok {
			h = asz - vExtra
			if h < 0 {
				h = 0
			}
			explicitH = true
		}
	}

	if topAnchor != "" {
		if ay, ok := resolveAnchor(a, topAnchor, posAnchor, anchors, true); ok {
			y = ay + obj.MarginTop
		}
	}
	if bottomAnchor != "" {
		if ay, ok := resolveAnchor(a, bottomAnchor, posAnchor, anchors, true); ok {
			if explicitH {
				y = ay - (h + vExtra) - obj.MarginBottom
			} else if topAnchor != "" {
				h = ay - y - vExtra - obj.MarginBottom
				if h < 0 {
					h = 0
				}
				explicitH = true
			}
		}
	}
	if leftAnchor != "" {
		if ax, ok := resolveAnchor(a, leftAnchor, posAnchor, anchors, false); ok {
			x = ax + obj.MarginLeft
		}
	}
	if rightAnchor != "" {
		if ax, ok := resolveAnchor(a, rightAnchor, posAnchor, anchors, false); ok {
			if !shrinkW {
				x = ax - (w + extra) - obj.MarginRight
			} else if leftAnchor != "" {
				w = ax - x - extra - obj.MarginRight
				if w < 0 {
					w = 0
				}
				shrinkW = false
			}
		}
	}

	obj.X, obj.Y = x, y
	obj.W = w
	measureW := w + obj.MarginLeft + obj.MarginRight + extra
	switch {
	case shrinkW:
		measureW = maxFlexMeasureWidth
	case !stretched:
		if widthAnchor != "" {
			measureW = w
		} else {
			measureW = cb.w
		}
	}
	if explicitH && obj.DefiniteH < 0 && s.Display != style.DisplayTable && s.Display != style.DisplayInlineTable {
		obj.DefiniteH = h
		obj.H = h
	}
	if shrinkW {
		state := setPctBase(a, pctBase(a, cb.w), cb.h)
		blockIntoSized(a, id, measureW)
		restorePctBase(a, state)
	} else if stretched && ratioOnlyReplaced(a, obj) {
		state := setPctBase(a, pctBase(a, cb.w), cb.h)
		blockIntoSized(a, id, measureW)
		restorePctBase(a, state)
	} else {
		blockIntoSized(a, id, measureW)
	}
	obj = a.Get(id)
	if explicitH {
		if s.Display == style.DisplayTable || s.Display == style.DisplayInlineTable {
			if obj.H < h {
				obj.H = h
			}
		} else {
			obj.H = h
			if obj.DefiniteH < 0 {
				obj.DefiniteH = h
				if imposedHeightAffectsContent(a, id) {
					clearInlineLaidOut(a, id)
					blockIntoSized(a, id, measureW)
					obj = a.Get(id)
					obj.H = h
					obj.DefiniteH = h
				}
			}
		}
	}
	inlineInto(a, id)
	obj = a.Get(id)
	if widthAnchor != "" {
		obj.W = w
	}
	if heightAnchor != "" {
		obj.H = h
	}

	if !shrinkW && obj.W != w && s.HasRight && !s.HasLeft && !stretched && widthAnchor == "" {
		shiftSubtree(a, id, cb.x0+cb.w-obj.MarginRight-insetR-(obj.W+extra)-obj.X, 0)
		obj = a.Get(id)
	}

	if shrinkW {
		if s.Display == style.DisplayTable || s.Display == style.DisplayInlineTable {
			if s.HasRight && !s.HasLeft {
				dx := cb.x0 + cb.w - obj.MarginRight - insetR - (obj.W + extra) - obj.X
				if dx != 0 {
					shiftSubtree(a, id, dx, 0)
					obj = a.Get(id)
				}
			}
		} else {
			srcX, right, ok := inlineExtent(a, id)
			if ok && right > srcX {
				contentW := right - srcX
				obj.W = contentW
				if s.HasRight {
					obj.X = cb.x0 + cb.w - obj.MarginRight - insetR - (contentW + extra)
				}
				shiftInlineContent(a, id, obj.X+obj.BorderLeft+obj.PaddingLeft-srcX, 0)
				obj = a.Get(id)
			} else {
				bw, _ := absposContentW(a, id)
				avail := cb.w - obj.MarginLeft - obj.MarginRight
				if s.HasLeft {
					avail -= insetL
				}
				if s.HasRight {
					avail -= insetR
				}
				if avail < 0 {
					avail = 0
				}
				if bw > avail {
					bw = avail
				}
				extraW := obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight
				obj.W = clampFlexBasis(a, obj, bw+extraW, cb.w) - extraW
				if obj.W < 0 {
					obj.W = 0
				}
				if s.HasRight && !s.HasLeft {
					obj.X = cb.x0 + cb.w - obj.MarginRight - insetR - (obj.W + extra)
				}
				obj = a.Get(id)
				wantW := obj.W
				if finalW := wantW + obj.MarginLeft + obj.MarginRight + extra; finalW != measureW && finalW > 0 {
					clearInlineLaidOut(a, id)
					state := setPctBase(a, pctBase(a, cb.w), cb.h)
					blockIntoSized(a, id, finalW)
					restorePctBase(a, state)
					inlineInto(a, id)
					obj = a.Get(id)
					obj.W = wantW
					if s.HasRight && !s.HasLeft {
						obj.X = cb.x0 + cb.w - obj.MarginRight - insetR - (obj.W + extra)
					}
				}
			}
		}
	}
	if shrinkW && s.HasLeft && s.HasRight && (s.MarginLeftAuto || s.MarginRightAuto) {
		rem := cb.w - insetL - insetR - (obj.W + extra)
		ml, mr := obj.MarginLeft, obj.MarginRight
		if s.MarginLeftAuto && s.MarginRightAuto {
			if rem < 0 {
				if ltr {
					ml, mr = 0, rem
				} else {
					ml, mr = rem, 0
				}
			} else {
				ml = rem / 2
				mr = rem - ml
			}
		} else if s.MarginLeftAuto {
			ml = rem - mr
		} else {
			mr = rem - ml
		}
		obj.MarginLeft, obj.MarginRight = ml, mr
		shiftSubtree(a, id, cb.x0+ml+insetL-obj.X, 0)
		obj = a.Get(id)
	}
	if explicitH {
		if s.Display == style.DisplayTable || s.Display == style.DisplayInlineTable {
			if obj.H < h {
				obj.H = h
			}
		} else {
			obj.H = h
		}
	} else if s.HasBottom && !(s.HasTop && (s.MarginTopAuto || s.MarginBottomAuto)) {
		shiftSubtree(a, id, 0, cb.y0+cb.h-obj.MarginBottom-insetB-obj.BorderH()-obj.Y)
		obj = a.Get(id)
	}
	if explicitH && (s.Display == style.DisplayTable || s.Display == style.DisplayInlineTable) && obj.H > h && s.HasBottom && !s.HasTop {
		shiftSubtree(a, id, 0, cb.y0+cb.h-obj.MarginBottom-insetB-obj.BorderH()-obj.Y)
		obj = a.Get(id)
	}
	if !explicitH && s.HasTop && s.HasBottom && (s.MarginTopAuto || s.MarginBottomAuto) {
		rem := cb.h - insetT - insetB - (obj.H + vExtra)
		mt, mb := obj.MarginTop, obj.MarginBottom
		if s.MarginTopAuto && s.MarginBottomAuto {
			mt = rem / 2
			mb = rem - mt
		} else if s.MarginTopAuto {
			mt = rem - mb
		} else {
			mb = rem - mt
		}
		obj.MarginTop, obj.MarginBottom = mt, mb
		shiftSubtree(a, id, 0, cb.y0+mt+insetT-obj.Y)
		obj = a.Get(id)
	}
	if centerX {
		left := cb.x0 + insetL + obj.MarginLeft
		right := cb.x0 + cb.w - insetR - obj.MarginRight
		x := left + (right-left-obj.BorderW())/2
		shiftSubtree(a, id, x-obj.X, 0)
		obj = a.Get(id)
	}
	if centerY {
		top := cb.y0 + insetT + obj.MarginTop
		bottom := cb.y0 + cb.h - insetB - obj.MarginBottom
		y := top + (bottom-top-obj.BorderH())/2
		shiftSubtree(a, id, 0, y-obj.Y)
		obj = a.Get(id)
	}
	if obj.Node != nil && obj.Node.Element() && obj.Node.IsPopoverOpen && obj.Node.HasAttribute("popover") &&
		s.Position == style.PositionFixed && !s.HasTop && !s.HasRight && !s.HasBottom && !s.HasLeft {
		x, y := topLayerStaticCorner(s, obj, cb)
		shiftSubtree(a, id, x-obj.X, y-obj.Y)
		obj = a.Get(id)
	}
	if s.Rare != nil && s.Rare.PositionArea != "" {
		var anchorID ObjectID
		if s.PositionAnchorNodeID != 0 {
			anchorID = anchorNodes[s.PositionAnchorNodeID]
		} else if s.Rare.PositionAnchor != "" && s.Rare.PositionAnchor != "auto" {
			anchorID = anchors[s.Rare.PositionAnchor]
		}
		if anchor := a.Get(anchorID); anchor != nil {
			area := strings.Fields(s.Rare.PositionArea)
			if dx, dy, ok := positionAreaOffset(area, obj, anchor); ok {
				shiftSubtree(a, id, dx, dy)
			}
		}
	}
	if stretched && obj.W != w && !ratioOnlyReplaced(a, obj) {
		obj.W = w
	}
	clampAbsPosGeometry(a, id)
}

func topLayerStaticCorner(s *style.ComputedStyle, obj *Object, cb containingBlock) (float32, float32) {
	rtl := s.Direction == "rtl"
	right, bottom := false, false
	switch s.WritingMode {
	case "vertical-rl", "sideways-rl":
		right = true
		bottom = rtl
	case "vertical-lr":
		bottom = rtl
	case "sideways-lr":
		bottom = !rtl
	default:
		right = rtl
	}
	x := cb.x0 + obj.MarginLeft
	if right {
		x = cb.x0 + cb.w - obj.MarginRight - obj.BorderW()
	}
	y := cb.y0 + obj.MarginTop
	if bottom {
		y = cb.y0 + cb.h - obj.MarginBottom - obj.BorderH()
	}
	return x, y
}

func positionAreaOffset(tokens []string, obj, anchor *Object) (float32, float32, bool) {
	if len(tokens) == 0 || obj == nil || anchor == nil {
		return 0, 0, false
	}
	side := ""
	spanAll := false
	for _, token := range tokens {
		switch strings.ToLower(token) {
		case "left", "right", "top", "bottom", "center":
			side = strings.ToLower(token)
		case "span-all":
			spanAll = true
		}
	}
	if !spanAll && len(tokens) > 1 {
		return 0, 0, false
	}
	switch side {
	case "left":
		return anchor.X - obj.BorderW() - obj.X,
			anchor.Y + (anchor.BorderH()-obj.BorderH())/2 - obj.Y, true
	case "right":
		return anchor.X + anchor.BorderW() - obj.X,
			anchor.Y + (anchor.BorderH()-obj.BorderH())/2 - obj.Y, true
	case "top":
		return anchor.X + (anchor.BorderW()-obj.BorderW())/2 - obj.X,
			anchor.Y - obj.BorderH() - obj.Y, true
	case "bottom":
		return anchor.X + (anchor.BorderW()-obj.BorderW())/2 - obj.X,
			anchor.Y + anchor.BorderH() - obj.Y, true
	case "center":
		return anchor.X + (anchor.BorderW()-obj.BorderW())/2 - obj.X,
			anchor.Y + (anchor.BorderH()-obj.BorderH())/2 - obj.Y, true
	default:
		return 0, 0, false
	}
}

func absposContentW(a *Arena, id ObjectID) (float32, bool) {
	type leafBox struct {
		y0, y1, outerW float32
	}
	var leaves []leafBox
	var walk func(ObjectID)
	walk = func(cid ObjectID) {
		for kid := a.Get(cid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone {
				continue
			}
			if isOutOfFlow(k.Style) && (k.Node == nil || !k.Node.Text()) {
				continue
			}
			isTable := k.Style.Display == style.DisplayTable || k.Style.Display == style.DisplayInlineTable
			if k.FirstKid == 0 || isTable {
				if k.W <= 0 {
					if k.FirstKid != 0 {
						walk(kid)
					}
					continue
				}
				leaves = append(leaves, leafBox{
					y0:     k.Y - k.MarginTop,
					y1:     k.Y + k.BorderH() + k.MarginBottom,
					outerW: k.BorderW() + k.MarginLeft + k.MarginRight,
				})
				continue
			}
			walk(kid)
		}
	}
	walk(id)
	if len(leaves) == 0 {
		return 0, false
	}
	sort.Slice(leaves, func(i, j int) bool { return leaves[i].y0 < leaves[j].y0 })
	best := float32(0)
	bandY1 := leaves[0].y1
	bandW := leaves[0].outerW
	for _, leaf := range leaves[1:] {
		if leaf.y0 >= bandY1 {
			if bandW > best {
				best = bandW
			}
			bandY1 = leaf.y1
			bandW = leaf.outerW
			continue
		}
		if leaf.y1 > bandY1 {
			bandY1 = leaf.y1
		}
		bandW += leaf.outerW
	}
	if bandW > best {
		best = bandW
	}
	if best <= 0 {
		return 0, false
	}
	return best, true
}

func relativePctHeightDefinite(a *Arena, id ObjectID) bool {
	if a == nil || id == 0 || id == rootID {
		return false
	}
	obj := a.Get(id)
	if obj == nil || obj.Style == nil {
		return false
	}
	s := obj.Style
	if obj.DefiniteH >= 0 {
		if s.HeightContentSized {
			return false
		}
		return true
	}
	if s.Height >= 0 {
		return true
	}
	if isPctLength(s.Height) {
		return relativePctHeightDefinite(a, obj.Parent)
	}
	return false
}

func shiftSubtree(a *Arena, id ObjectID, dx, dy float32) {
	if dx == 0 && dy == 0 {
		return
	}
	obj := a.Get(id)
	obj.X += dx
	obj.Y += dy
	if obj.flags&flagOutOfFlow != 0 {
		obj.StaticX += dx
		obj.StaticY += dy
	}
	for i := range obj.InlineFragments {
		obj.InlineFragments[i].X0 += dx
		obj.InlineFragments[i].Y0 += dy
		obj.InlineFragments[i].X1 += dx
		obj.InlineFragments[i].Y1 += dy
	}
	if byLine := a.inlineFragLines[id]; len(byLine) > 0 {
		for line, r := range byLine {
			byLine[line] = r.Translate(dx, dy)
		}
	}
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style != nil && k.Style.Position == style.PositionFixed {
			continue
		}
		shiftSubtree(a, kid, dx, dy)
	}
}

func resolveAnchor(a *Arena, expr, defaultAnchor string, anchors map[string]ObjectID, vertical bool) (float32, bool) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return 0, false
	}
	parts := strings.Split(expr, ",")
	first := strings.TrimSpace(parts[0])
	fallback := ""
	if len(parts) > 1 {
		fallback = strings.TrimSpace(parts[1])
	}
	tokens := strings.Fields(first)
	anchorName := defaultAnchor
	side := ""
	for _, tok := range tokens {
		if strings.HasPrefix(tok, "--") {
			anchorName = tok
		} else {
			side = strings.ToLower(tok)
		}
	}
	ancID, ok := anchors[anchorName]
	if !ok {
		if fallback != "" {
			return parseFallbackLength(fallback), true
		}
		return 0, false
	}
	anc := a.Get(ancID)
	switch side {
	case "top":
		return anc.Y, true
	case "bottom":
		return anc.Y + anc.BorderH(), true
	case "left":
		return anc.X, true
	case "right":
		return anc.X + anc.BorderW(), true
	case "center":
		if vertical {
			return anc.Y + anc.BorderH()/2, true
		}
		return anc.X + anc.BorderW()/2, true
	case "start":
		if vertical {
			return anc.Y, true
		}
		return anc.X, true
	case "end":
		if vertical {
			return anc.Y + anc.BorderH(), true
		}
		return anc.X + anc.BorderW(), true
	}
	if fallback != "" {
		return parseFallbackLength(fallback), true
	}
	return 0, false
}

func resolveAnchorSize(a *Arena, expr, defaultAnchor string, anchors map[string]ObjectID, vertical bool) (float32, bool) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return 0, false
	}
	parts := strings.Split(expr, ",")
	first := strings.TrimSpace(parts[0])
	fallback := ""
	if len(parts) > 1 {
		fallback = strings.TrimSpace(parts[1])
	}
	tokens := strings.Fields(first)
	anchorName := defaultAnchor
	axis := ""
	for _, tok := range tokens {
		if strings.HasPrefix(tok, "--") {
			anchorName = tok
		} else {
			axis = strings.ToLower(tok)
		}
	}
	ancID, ok := anchors[anchorName]
	if !ok {
		if fallback != "" {
			return parseFallbackLength(fallback), true
		}
		return 0, false
	}
	anc := a.Get(ancID)
	switch axis {
	case "width":
		return anc.BorderW(), true
	case "height":
		return anc.BorderH(), true
	default:
		if vertical {
			return anc.BorderH(), true
		}
		return anc.BorderW(), true
	}
}

func parseFallbackLength(s string) float32 {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "px")
	f, err := strconv.ParseFloat(s, 32)
	if err != nil {
		return 0
	}
	return float32(f)
}

func hasMulticolAncestor(a *Arena, obj *Object) bool {
	for pid := obj.Parent; pid != 0; {
		p := a.Get(pid)
		if p == nil {
			return false
		}
		if p.Style != nil && p.Style.ColumnCount > 0 {
			return true
		}
		pid = p.Parent
	}
	return false
}
