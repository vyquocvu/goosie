package layout

import (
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
	a.StickyObjects = a.StickyObjects[:0]
	a.HasAnchorPos = false
	hasAnchors := false
	for i := range a.Objects {
		st := a.Objects[i].Style
		if st == nil {
			continue
		}
		if st.PositionAnchorNodeID != 0 || (st.Rare != nil && st.Rare.PositionAnchor != "" && st.Rare.PositionAnchor != "auto") {
			a.HasAnchorPos = true
			hasAnchors = true
		}
		if !hasAnchors && st.Rare != nil && st.Rare.AnchorName != "" {
			hasAnchors = true
		}
	}
	var anchors map[string]ObjectID
	var anchorNodes map[dom.NodeID]ObjectID
	if hasAnchors {
		anchors = map[string]ObjectID{}
		anchorNodes = map[dom.NodeID]ObjectID{}
		for i := range a.Objects {
			obj := &a.Objects[i]
			if obj.Node != nil && obj.Style != nil {
				anchorNodes[obj.Node.ID] = ObjectID(i)
			}
			if obj.Node != nil && obj.Node.Element() && obj.Style != nil && obj.Style.Rare != nil && obj.Style.Rare.AnchorName != "" {
				anchors[obj.Style.Rare.AnchorName] = ObjectID(i)
			}
		}
	}
	positionSubtree(a, root, icb, icb, icb, anchors, anchorNodes, nil)
}

func UpdateStickyPositions(a *Arena, viewportW, viewportH float32) {
	if a == nil || len(a.StickyObjects) == 0 {
		return
	}
	icb := containingBlock{w: viewportW, h: viewportH}
	for _, id := range a.StickyObjects {
		obj := a.Get(id)
		if obj == nil || obj.Style == nil || obj.Style.Display == style.DisplayNone || obj.Style.Position != style.PositionSticky {
			continue
		}
		if obj.posShiftX != 0 || obj.posShiftY != 0 {
			shiftSubtree(a, id, -obj.posShiftX, -obj.posShiftY)
			obj = a.Get(id)
			obj.posShiftX, obj.posShiftY = 0, 0
		}
		obj.StaticX, obj.StaticY = obj.X, obj.Y
		dx, dy := stickyShift(a, id, obj, icb)
		obj = a.Get(id)
		if dx != 0 || dy != 0 {
			shiftSubtree(a, id, dx, dy)
			obj = a.Get(id)
		}
		obj.posShiftX, obj.posShiftY = dx, dy
	}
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
			a.StickyObjects = append(a.StickyObjects, id)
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
