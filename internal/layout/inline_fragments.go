package layout

import (
	"sort"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/style"
)

func inlineSelfRects(a *Arena, id ObjectID) {
	obj := a.Get(id)
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		inlineSelfRects(a, kid)
	}
	if obj.Style == nil || obj.Node == nil || !obj.Node.Element() {
		return
	}
	if !obj.Style.Display.IsInlineContainer() {
		return
	}
	a.finalizeInlineFragments(id)
	x0, y0, x1, y1, ok := inlineFragmentBounds(a, id)
	if !ok {
		return
	}
	obj.X = x0
	obj.Y = y0
	obj.W = x1 - x0 - obj.PaddingLeft - obj.PaddingRight - obj.BorderLeft - obj.BorderRight
	obj.H = y1 - y0 - obj.PaddingTop - obj.PaddingBottom - obj.BorderTop - obj.BorderBottom
	if obj.W < 0 {
		obj.W = 0
	}
	if obj.H < 0 {
		obj.H = 0
	}
}

func inlineFragmentBounds(a *Arena, id ObjectID) (minX, minY, maxX, maxY float32, ok bool) {
	obj := a.Get(id)
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone || isBlock(k) {
			continue
		}
		x0, y0, x1, y1 := k.BorderRect()
		if x1 > x0 && y1 > y0 {
			if !ok || x0 < minX {
				minX = x0
			}
			if !ok || y0 < minY {
				minY = y0
			}
			if !ok || x1 > maxX {
				maxX = x1
			}
			if !ok || y1 > maxY {
				maxY = y1
			}
			ok = true
		}
		cx0, cy0, cx1, cy1, cok := inlineFragmentBounds(a, kid)
		if cok {
			if !ok || cx0 < minX {
				minX = cx0
			}
			if !ok || cy0 < minY {
				minY = cy0
			}
			if !ok || cx1 > maxX {
				maxX = cx1
			}
			if !ok || cy1 > maxY {
				maxY = cy1
			}
			ok = true
		}
	}
	return
}

func resolveInlineEdges(a *Arena, id ObjectID, containingW float32) {
	obj := a.Get(id)
	if obj.Style != nil && obj.Style.Display == style.DisplayNone {
		return
	}
	cw := containingW
	if isBlock(obj) {
		cw = obj.W
	}
	if obj.Style != nil && obj.Style.Display.IsInlineContainer() && obj.Node != nil && obj.Node.Element() {
		ubw := obj.Style.UsedBorderWidths()
		obj.BorderTop, obj.BorderRight, obj.BorderBottom, obj.BorderLeft = ubw[0], ubw[1], ubw[2], ubw[3]
		obj.PaddingTop = pctLen(a, obj.Style.PaddingTop, cw)
		obj.PaddingRight = pctLen(a, obj.Style.PaddingRight, cw)
		obj.PaddingBottom = pctLen(a, obj.Style.PaddingBottom, cw)
		obj.PaddingLeft = pctLen(a, obj.Style.PaddingLeft, cw)
		obj.MarginLeft = inlineEdgeLen(a, obj.Style.MarginLeft, cw)
		obj.MarginRight = inlineEdgeLen(a, obj.Style.MarginRight, cw)
	}
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		resolveInlineEdges(a, kid, cw)
	}
}

func inlineEdgeLen(a *Arena, margin float32, containingW float32) float32 {
	if margin <= 0 {
		return 0
	}
	return pctLen(a, margin, containingW)
}

func inlineFragmentGenerator(a *Arena, frag *Object) (ObjectID, bool) {
	if frag.Node == nil || !frag.Node.Text() || frag.Node.Parent == nil {
		return 0, false
	}
	gen, ok := a.ForNode(frag.Node.Parent.ID)
	if !ok {
		return 0, false
	}
	g := a.Get(gen)
	if g.Style == nil || !g.Style.Display.IsInlineContainer() {
		return 0, false
	}
	return gen, true
}

func (a *Arena) recordInlineFrag(gen ObjectID, line int, r frame.RectF) {
	if a.inlineFragLines == nil {
		a.inlineFragLines = make(map[ObjectID]map[int]frame.RectF)
	}
	byLine := a.inlineFragLines[gen]
	if byLine == nil {
		byLine = make(map[int]frame.RectF)
		a.inlineFragLines[gen] = byLine
	}
	if cur, ok := byLine[line]; ok {
		byLine[line] = unionRectF(cur, r)
	} else {
		byLine[line] = r
	}
}

func unionRectF(a, b frame.RectF) frame.RectF {
	return frame.RectF4(minF(a.X0, b.X0), minF(a.Y0, b.Y0), maxF(a.X1, b.X1), maxF(a.Y1, b.Y1))
}

type splitFrag struct {
	r      frame.RectF
	middle bool
}

func splitInlineFragments(a *Arena, id ObjectID) []splitFrag {
	vertical := flexWritingVertical(a.Get(id).Style)
	var segs []splitFrag
	var cur frame.RectF
	hasCur := false
	flush := func() {
		if hasCur {
			segs = append(segs, splitFrag{r: cur})
			hasCur = false
		}
	}
	addRect := func(r frame.RectF) {
		if r.X1 <= r.X0 || r.Y1 <= r.Y0 {
			return
		}
		if hasCur {
			if vertical {
				if r.X0 > cur.X0+0.5 || r.X0 < cur.X0-0.5 {
					flush()
				}
			} else if r.Y0 > cur.Y0+0.5 || r.Y0 < cur.Y0-0.5 {
				flush()
			}
		}
		if !hasCur {
			cur, hasCur = r, true
			return
		}
		cur = unionRectF(cur, r)
	}
	var walk func(ObjectID)
	walk = func(pid ObjectID) {
		for kid := a.Get(pid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone || isOutOfFlow(k.Style) || isFlowFloat(k.Style) {
				continue
			}
			if k.flags&flagAnonymous != 0 {
				walk(kid)
				continue
			}
			if atomicInlineLevel(k.Style) || isReplacedElement(k) {
				x0, y0, x1, y1 := k.BorderRect()
				addRect(frame.RectF4(x0, y0, x1, y1))
				continue
			}
			if isFlowBlock(k) {
				flush()
				bx0, y0, bx1, y1 := k.BorderRect()
				if y1 > y0 && bx1 > bx0 {
					r := frame.RectF4(bx0, y0, bx1, y1)
					for p := k.Parent; p != 0; p = a.Get(p).Parent {
						po := a.Get(p)
						if po == nil || po.Style == nil {
							continue
						}
						if isBlock(po) && !atomicInlineLevel(po.Style) {
							cx0, cy0, cx1, cy1 := po.ContentRect()
							if vertical {
								if cy1 > cy0 {
									r = frame.RectF4(bx0, cy0, bx1, cy1)
								}
							} else if cx1 > cx0 {
								r = frame.RectF4(cx0, y0, cx1, y1)
							}
							break
						}
					}
					segs = append(segs, splitFrag{r: r, middle: true})
				}
				continue
			}
			if k.Node != nil && k.Node.Text() {
				x0, y0, x1, y1 := k.BorderRect()
				addRect(frame.RectF4(x0, y0, x1, y1))
				continue
			}
			walk(kid)
		}
	}
	walk(id)
	flush()
	return segs
}

func (a *Arena) finalizeInlineFragments(id ObjectID) {
	obj := a.Get(id)
	if obj.Style != nil && holdsBlockContent(a, id) {
		if segs := splitInlineFragments(a, id); len(segs) > 0 {
			rtl := obj.Style.Direction == "rtl"
			firstIdx, lastIdx := -1, -1
			for i, s := range segs {
				if s.middle {
					continue
				}
				if firstIdx < 0 {
					firstIdx = i
				}
				lastIdx = i
			}
			frags := make([]frame.RectF, 0, len(segs))
			middles := make([]bool, 0, len(segs))
			expanded := make(map[int]frame.RectF, len(segs))
			for i, s := range segs {
				line := i
				if s.middle {
					frags = append(frags, s.r)
					middles = append(middles, true)
					expanded[line] = s.r
					continue
				}
				x0, y0, x1, y1 := s.r.X0, s.r.Y0, s.r.X1, s.r.Y1
				if flexWritingVertical(obj.Style) {
					reverse := verticalInlineReverse(obj.Style)
					x0 -= obj.PaddingLeft + obj.BorderLeft
					x1 += obj.PaddingRight + obj.BorderRight
					if (i == firstIdx && !reverse) || (i == lastIdx && reverse) {
						y0 -= obj.PaddingTop + obj.BorderTop
					}
					if (i == lastIdx && !reverse) || (i == firstIdx && reverse) {
						y1 += obj.PaddingBottom + obj.BorderBottom
					}
				} else {
					y0 -= obj.PaddingTop + obj.BorderTop
					y1 += obj.PaddingBottom + obj.BorderBottom
					if (i == firstIdx && !rtl) || (i == lastIdx && rtl) {
						x0 -= obj.PaddingLeft + obj.BorderLeft
					}
					if (i == lastIdx && !rtl) || (i == firstIdx && rtl) {
						x1 += obj.PaddingRight + obj.BorderRight
					}
				}
				f := frame.RectF4(x0, y0, x1, y1)
				frags = append(frags, f)
				middles = append(middles, false)
				expanded[line] = f
			}
			obj.InlineFragments = frags
			obj.InlineMiddleFrags = middles
			if a.inlineFragLines == nil {
				a.inlineFragLines = make(map[ObjectID]map[int]frame.RectF)
			}
			a.inlineFragLines[id] = expanded
			return
		}
	}
	if len(a.inlineFragLines) == 0 {
		return
	}
	merged := make(map[int]frame.RectF)
	for line, r := range a.inlineFragLines[id] {
		merged[line] = r
	}
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || !k.Style.Display.IsInlineContainer() {
			continue
		}
		for line, r := range a.inlineFragLines[kid] {
			if cur, ok := merged[line]; ok {
				merged[line] = unionRectF(cur, r)
			} else {
				merged[line] = r
			}
		}
	}
	if len(merged) == 0 {
		return
	}
	lines := make([]int, 0, len(merged))
	for line := range merged {
		lines = append(lines, line)
	}
	sort.Ints(lines)

	rtl := obj.Style.Direction == "rtl"
	frags := make([]frame.RectF, 0, len(lines))
	expanded := make(map[int]frame.RectF, len(lines))
	for i, line := range lines {
		r := merged[line]
		first := i == 0
		last := i == len(lines)-1
		x0, y0, x1, y1 := r.X0, r.Y0, r.X1, r.Y1
		if flexWritingVertical(obj.Style) {
			reverse := verticalInlineReverse(obj.Style)
			x0 -= obj.PaddingLeft + obj.BorderLeft
			x1 += obj.PaddingRight + obj.BorderRight
			if (first && !reverse) || (last && reverse) {
				y0 -= obj.PaddingTop + obj.BorderTop
			}
			if (last && !reverse) || (first && reverse) {
				y1 += obj.PaddingBottom + obj.BorderBottom
			}
		} else {
			y0 -= obj.PaddingTop + obj.BorderTop
			y1 += obj.PaddingBottom + obj.BorderBottom
			expandLeft := (first && !rtl) || (last && rtl)
			expandRight := (last && !rtl) || (first && rtl)
			if expandLeft {
				x0 -= obj.PaddingLeft + obj.BorderLeft
			}
			if expandRight {
				x1 += obj.PaddingRight + obj.BorderRight
			}
		}
		f := frame.RectF4(x0, y0, x1, y1)
		frags = append(frags, f)
		expanded[line] = f
	}
	obj.InlineFragments = frags
	obj.InlineMiddleFrags = nil
	a.inlineFragLines[id] = expanded
}
