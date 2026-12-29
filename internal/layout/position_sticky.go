package layout

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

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
