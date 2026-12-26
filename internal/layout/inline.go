package layout

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/style"
)

type floatIntrusion struct {
	x0, x1, y0, y1 float32
	isLeft         bool
	shapeOutside   string
	shapeMargin    float32
}

type breakCtx struct {
	contentW      float32
	x0            float32
	strut         float32
	in            []floatIntrusion
	yTop          float32
	xoff          float32
	avail         float32
	nowrap        bool
	vertical      bool
	firstLine     *style.ComputedStyle
	firstLineOpen bool
}

func noWrapStyle(s *style.ComputedStyle) bool {
	if s == nil {
		return false
	}
	switch s.WhiteSpace {
	case style.WhiteSpaceNowrap, style.WhiteSpacePre:
		return true
	}
	return s.TextWrap == "nowrap"
}

var floatIntrusionPool = sync.Pool{
	New: func() any {
		s := make([]floatIntrusion, 0, 32)
		return &s
	},
}

func borrowFloatIntrusions() *[]floatIntrusion {
	sp := floatIntrusionPool.Get().(*[]floatIntrusion)
	*sp = (*sp)[:0]
	return sp
}

func releaseFloatIntrusions(sp *[]floatIntrusion) {
	if cap(*sp) <= 4096 {
		*sp = (*sp)[:0]
		floatIntrusionPool.Put(sp)
	}
}

var textRunPool = sync.Pool{
	New: func() any {
		s := make([]textRun, 0, 512)
		return &s
	},
}

func borrowTextRuns() *[]textRun {
	sp := textRunPool.Get().(*[]textRun)
	*sp = (*sp)[:0]
	return sp
}

func returnTextRuns(sp *[]textRun) {
	s := (*sp)[:cap(*sp)]
	clear(s)
	if cap(*sp) <= 4096 {
		*sp = (*sp)[:0]
		textRunPool.Put(sp)
	}
}

func resetLineBox(current *lineBox) {
	runs := current.runs
	n := len(runs)
	var next []textRun
	if cap(runs) > n {
		next = runs[n:n:cap(runs)]
	}
	*current = lineBox{runs: next}
}

func commitLineBox(lines *[]lineBox, current *lineBox) {
	n := len(current.runs)
	prev := current.runs
	current.runs = prev[:n:n]
	*lines = append(*lines, *current)
	var next []textRun
	if cap(prev) > n {
		next = prev[n:n:cap(prev)]
	}
	*current = lineBox{runs: next}
}

func collectFloatIntrusionsInto(a *Arena, id ObjectID, out []floatIntrusion) []floatIntrusion {
	out = out[:0]
	prev := ObjectID(0)
	for c := id; c != 0; {
		co := a.Get(c)
		for _, kid := range a.floatChildren(c) {
			if kid == prev {
				continue
			}
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone {
				continue
			}
			if k.Style.Float == style.FloatLeft || k.Style.Float == style.FloatRight {
				if fi, ok := floatIntrusionFor(a, kid); ok {
					if out == nil {
						out = make([]floatIntrusion, 0, 16)
					}
					out = append(out, fi)
				}
				continue
			}
			if prev != 0 && !startsNewFC(a, k) {
				collectNestedFloats(a, kid, &out)
			}
		}
		if startsNewFC(a, co) {
			break
		}
		prev = c
		c = co.Parent
	}
	return out
}

func collectFloatIntrusions(a *Arena, id ObjectID) []floatIntrusion {
	return collectFloatIntrusionsInto(a, id, nil)
}

func hasNestedFloat(a *Arena, id ObjectID) bool {
	for _, kid := range a.floatChildren(id) {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone || k.flags&flagOutOfFlow != 0 {
			continue
		}
		if k.Style.Float == style.FloatLeft || k.Style.Float == style.FloatRight {
			if _, ok := floatIntrusionFor(a, kid); ok {
				return true
			}
			continue
		}
		if startsNewFC(a, k) {
			continue
		}
		if hasNestedFloat(a, kid) {
			return true
		}
	}
	return false
}

func hasFloatIntrusions(a *Arena, id ObjectID) bool {
	prev := ObjectID(0)
	for c := id; c != 0; {
		co := a.Get(c)
		for _, kid := range a.floatChildren(c) {
			if kid == prev {
				continue
			}
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone {
				continue
			}
			if k.Style.Float == style.FloatLeft || k.Style.Float == style.FloatRight {
				if _, ok := floatIntrusionFor(a, kid); ok {
					return true
				}
				continue
			}
			if prev != 0 && !startsNewFC(a, k) && hasNestedFloat(a, kid) {
				return true
			}
		}
		if startsNewFC(a, co) {
			break
		}
		prev = c
		c = co.Parent
	}
	return false
}

func (a *Arena) floatChildren(id ObjectID) []ObjectID {
	if kids, ok := a.floatKids[id]; ok {
		return kids
	}
	var kids []ObjectID
	for kid := a.Get(id).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone {
			continue
		}
		if k.Style.Float == style.FloatLeft || k.Style.Float == style.FloatRight || a.subtreeHasFloat(kid) {
			kids = append(kids, kid)
		}
	}
	if a.floatKids == nil {
		a.floatKids = make(map[ObjectID][]ObjectID)
	}
	a.floatKids[id] = kids
	return kids
}

func (a *Arena) subtreeHasFloat(id ObjectID) bool {
	if v, ok := a.floatSubtree[id]; ok {
		return v
	}
	res := false
	for kid := a.Get(id).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone {
			continue
		}
		if isFlowFloat(k.Style) || a.subtreeHasFloat(kid) {
			res = true
			break
		}
	}
	if a.floatSubtree == nil {
		a.floatSubtree = make(map[ObjectID]bool)
	}
	a.floatSubtree[id] = res
	return res
}

func collectNestedFloats(a *Arena, id ObjectID, out *[]floatIntrusion) {
	for _, kid := range a.floatChildren(id) {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone || k.flags&flagOutOfFlow != 0 {
			continue
		}
		if k.Style.Float == style.FloatLeft || k.Style.Float == style.FloatRight {
			if fi, ok := floatIntrusionFor(a, kid); ok {
				if *out == nil {
					*out = make([]floatIntrusion, 0, 16)
				}
				*out = append(*out, fi)
			}
			continue
		}
		if startsNewFC(a, k) {
			continue
		}
		collectNestedFloats(a, kid, out)
	}
}

func floatIntrusionFor(a *Arena, id ObjectID) (floatIntrusion, bool) {
	k := a.Get(id)
	if k.Node == nil {
		return floatIntrusion{}, false
	}
	if k.flags&flagOutOfFlow != 0 {
		return floatIntrusion{}, false
	}
	x0, y0, x1, y1 := k.BorderRect()
	x0 -= k.MarginLeft
	y0 -= k.MarginTop
	x1 += k.MarginRight
	y1 += k.MarginBottom
	if x1 <= x0 || y1 <= y0 {
		return floatIntrusion{}, false
	}
	fi := floatIntrusion{
		x0:     x0,
		x1:     x1,
		y0:     y0,
		y1:     y1,
		isLeft: k.Style.Float == style.FloatLeft,
	}
	if k.Style.ShapeOutside != "" && k.Style.ShapeOutside != "none" {
		fi.shapeOutside = k.Style.ShapeOutside
		fi.shapeMargin = k.Style.ShapeMargin
	}
	return fi, true
}

func (bc *breakCtx) spanAt(yTop, h float32) (float32, float32) {
	if len(bc.in) == 0 {
		return 0, bc.contentW
	}
	l, r := float32(0), float32(0)
	for _, f := range bc.in {
		if f.y0 >= yTop+h || f.y1 <= yTop {
			continue
		}
		fx0, fx1 := f.x0, f.x1
		if f.shapeOutside != "" {
			if sx0, sx1, ok := computeShapeBounds(f, yTop, h); ok {
				fx0, fx1 = sx0, sx1
			}
		}

		if fx0 <= bc.x0+1 && fx1 > bc.x0 {
			if d := fx1 - bc.x0; d > l {
				l = d
			}
		}
		if fx1 >= bc.x0+bc.contentW-1 && fx0 < bc.x0+bc.contentW {
			if d := bc.x0 + bc.contentW - fx0; d > r {
				r = d
			}
		}
	}
	if avail := bc.contentW - l - r; avail > 0 {
		return l, avail
	}
	return l, 0
}

func computeShapeBounds(f floatIntrusion, yTop, h float32) (float32, float32, bool) {
	shape := strings.ToLower(strings.TrimSpace(f.shapeOutside))
	if strings.HasPrefix(shape, "circle") {
		bw := f.x1 - f.x0
		bh := f.y1 - f.y0
		r := bw
		if bh < r {
			r = bh
		}
		r /= 2
		cx := (f.x0 + f.x1) / 2
		cy := (f.y0 + f.y1) / 2

		if open := strings.Index(shape, "("); open >= 0 {
			if close := strings.LastIndex(shape, ")"); close > open {
				inner := strings.TrimSpace(shape[open+1 : close])
				if inner != "" {
					parts := strings.Split(inner, "at")
					rPart := strings.TrimSpace(parts[0])
					if rPart != "" {
						if strings.HasSuffix(rPart, "%") {
							if val, err := strconv.ParseFloat(strings.TrimSuffix(rPart, "%"), 64); err == nil {
								r = float32(val/100) * (bw + bh) / 4
							}
						} else if val, err := strconv.ParseFloat(strings.TrimSuffix(rPart, "px"), 64); err == nil {
							r = float32(val)
						}
					}
					if len(parts) > 1 {
						posFields := strings.Fields(parts[1])
						if len(posFields) >= 1 {
							if strings.HasSuffix(posFields[0], "%") {
								if val, err := strconv.ParseFloat(strings.TrimSuffix(posFields[0], "%"), 64); err == nil {
									cx = f.x0 + float32(val/100)*bw
								}
							} else if val, err := strconv.ParseFloat(strings.TrimSuffix(posFields[0], "px"), 64); err == nil {
								cx = f.x0 + float32(val)
							}
						}
						if len(posFields) >= 2 {
							if strings.HasSuffix(posFields[1], "%") {
								if val, err := strconv.ParseFloat(strings.TrimSuffix(posFields[1], "%"), 64); err == nil {
									cy = f.y0 + float32(val/100)*bh
								}
							} else if val, err := strconv.ParseFloat(strings.TrimSuffix(posFields[1], "px"), 64); err == nil {
								cy = f.y0 + float32(val)
							}
						}
					}
				}
			}
		}

		effR := r + f.shapeMargin
		y0 := yTop
		if f.y0 > y0 {
			y0 = f.y0
		}
		y1 := yTop + h
		if f.y1 < y1 {
			y1 = f.y1
		}

		var dy float32
		if cy >= y0 && cy <= y1 {
			dy = 0
		} else if cy < y0 {
			dy = y0 - cy
		} else {
			dy = cy - y1
		}

		if dy >= effR {
			if f.isLeft {
				return f.x0, f.x0, true
			}
			return f.x1, f.x1, true
		}

		dx := float32(math.Sqrt(float64(effR*effR - dy*dy)))
		if f.isLeft {
			return f.x0, cx + dx, true
		}
		return cx - dx, f.x1, true
	}
	return f.x0, f.x1, false
}

func (bc *breakCtx) startLine(yTop, h float32) {
	if len(bc.in) == 0 {
		bc.yTop, bc.xoff, bc.avail = yTop, 0, bc.contentW
		return
	}
	for iter := 0; iter < 8; iter++ {
		l, avail := bc.spanAt(yTop, h)
		if avail > 0 {
			bc.yTop, bc.xoff, bc.avail = yTop, l, avail
			return
		}
		low := float32(-1)
		for _, f := range bc.in {
			if f.y0 < yTop+h && f.y1 > yTop && (low < 0 || f.y1 < low) {
				low = f.y1
			}
		}
		if low < 0 {
			bc.yTop, bc.xoff, bc.avail = yTop, l, 0
			return
		}
		yTop = low
	}
	bc.yTop, bc.xoff, bc.avail = yTop, 0, bc.contentW
}

func (bc *breakCtx) nextLine(h float32) {
	if h < bc.strut {
		h = bc.strut
	}
	bc.startLine(bc.yTop+h, bc.strut)
}

func Inline(a *Arena, root ObjectID) {
	resolveInlineEdges(a, root, a.Get(root).W)
	inlineInto(a, root)
	inlineSelfRects(a, root)
}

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

func (a *Arena) firstLineStyle(id ObjectID) *style.ComputedStyle {
	obj := a.Get(id)
	if obj.Node != nil && obj.Node.Element() {
		return a.FirstLineStyles[obj.Node.ID]
	}
	if obj.flags&flagAnonymous == 0 {
		return nil
	}
	for parent := obj.Parent; parent != 0; {
		p := a.Get(parent)
		if p.flags&flagAnonymous == 0 {
			if p.Node != nil && p.Node.Element() {
				return a.FirstLineStyles[p.Node.ID]
			}
			return nil
		}
		parent = p.Parent
	}
	return nil
}

func verticalInlineReverse(s *style.ComputedStyle) bool {
	if s == nil {
		return false
	}
	return (s.WritingMode == "sideways-lr") != (s.Direction == "rtl")
}

func verticalBlockReverse(s *style.ComputedStyle) bool {
	if s == nil {
		return false
	}
	return s.WritingMode == "vertical-rl" || s.WritingMode == "sideways-rl"
}

func inlineVerticalEligible(a *Arena, id ObjectID) bool {
	obj := a.Get(id)
	if obj.Style == nil || !flexWritingVertical(obj.Style) {
		return false
	}
	if obj.Style.Display.IsInlineContainer() {
		return false
	}
	if isReplacedElement(obj) {
		return false
	}
	if hasFloatIntrusions(a, id) {
		return false
	}
	ok := true
	var walk func(ObjectID)
	walk = func(cid ObjectID) {
		if !ok {
			return
		}
		for kid := a.Get(cid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone {
				continue
			}
			if isOutOfFlow(k.Style) {
				continue
			}
			if k.Node != nil && k.Node.Text() {
				if strings.ContainsFunc(k.Node.DataContent, isBidiStrongRTL) {
					ok = false
					return
				}
				continue
			}
			if k.Style.Float != style.FloatNone {
				ok = false
				return
			}
			if isBlock(k) && !atomicInlineLevel(k.Style) {
				ok = false
				return
			}
			if isReplacedElement(k) {
				ok = false
				return
			}
			if atomicInlineLevel(k.Style) {
				continue
			}
			walk(kid)
		}
	}
	walk(id)
	return ok
}

func verticalWidthWaived(a *Arena, id ObjectID, obj *Object) bool {
	s := obj.Style
	if s == nil || id == rootID {
		return true
	}
	if obj.flags&flagFlexSized != 0 {
		return true
	}
	if s.Width >= 0 || s.WidthCalc.Set || isPctLength(s.Width) {
		return true
	}
	if s.AspectRatio > 0 {
		return true
	}
	if s.Display == style.DisplayTableCell {
		return true
	}
	if s.Position == style.PositionAbsolute || s.Position == style.PositionFixed {
		return true
	}
	if obj.Parent == 0 {
		return false
	}
	parent := a.Get(obj.Parent)
	if parent.Style == nil {
		return false
	}
	switch parent.Style.Display {
	case style.DisplayFlex, style.DisplayInlineFlex:
		align := flexAlignName(s, parent.Style.AlignItems)
		return align == "" || align == "stretch" || align == "normal"
	case style.DisplayGrid, style.DisplayInlineGrid:
		justify := normalizeAxis(s.JustifyItems)
		if justify == "" {
			justify = normalizeAxis(parent.Style.JustifyItems)
		}
		return justify == ""
	}
	return false
}

func placeVerticalLines(a *Arena, id ObjectID, lines []lineBox, sm strutMetrics, cap float32, definiteCap bool) (float32, float32) {
	obj := a.Get(id)
	allDemands := make([][]runDemand, len(lines))
	blockExtent := float32(0)
	maxLine := float32(0)
	for li := range lines {
		demands := runDemands(a, lines[li].runs, sm)
		allDemands[li] = demands
		fr := lineExtent(sm, demands, a.lineUsesStrut(demands))
		lines[li].h = fr.height
		if len(lines[li].runs) == 0 && lines[li].emptyH > lines[li].h {
			lines[li].h = lines[li].emptyH
		}
		blockExtent += lines[li].h
		if lines[li].w > maxLine {
			maxLine = lines[li].w
		}
	}
	effCap := cap
	if !definiteCap {
		effCap = maxLine
	}
	finalW := obj.W
	if !verticalWidthWaived(a, id, obj) {
		finalW = blockExtent
	}
	contentX := obj.X + obj.BorderLeft + obj.PaddingLeft
	contentY := obj.Y + obj.BorderTop + obj.PaddingTop
	reverse := verticalInlineReverse(obj.Style)
	blockReverse := verticalBlockReverse(obj.Style)
	cum := float32(0)
	for li := range lines {
		line := &lines[li]
		demands := allDemands[li]
		fr := lineExtent(sm, demands, a.lineUsesStrut(demands))
		if li == 0 {
			obj.Baseline = cum + fr.base
			obj.flags |= flagHasBaseline
		}
		obj.LastBaseline = cum + fr.base
		obj.flags |= flagHasLastBaseline
		var stripX float32
		if blockReverse {
			stripX = contentX + finalW - cum - line.h
		} else {
			stripX = contentX + cum
		}
		alignOffset := float32(0)
		if obj.Style != nil && line.w < effCap {
			switch obj.Style.TextAlign {
			case style.TextAlignCenter:
				alignOffset = (effCap - line.w) / 2
			case style.TextAlignRight:
				alignOffset = effCap - line.w
			}
		}
		justifyExtra := float32(0)
		if obj.Style != nil && obj.Style.TextAlign == style.TextAlignJustify && li < len(lines)-1 && line.w < effCap {
			justifyExtra = computeJustifyExtra(*line, effCap, a)
		}
		pen := alignOffset
		oofIdx := 0
		for _, run := range line.runs {
			if run.atomic {
				b := a.Get(run.obj)
				var targetX, targetY float32
				targetY = contentY + pen + b.MarginTop
				if blockReverse {
					targetX = stripX + line.h - b.BorderW() - b.MarginRight
				} else {
					targetX = stripX + b.MarginLeft
				}
				if dx, dy := targetX-b.X, targetY-b.Y; dx != 0 || dy != 0 {
					shiftSubtree(a, run.obj, dx, dy)
				}
				pen += run.w
				continue
			}
			runObj := a.Get(run.obj)
			letterSpacing := float32(0)
			if runObj.Style != nil {
				letterSpacing = runObj.Style.LetterSpacing
			}
			wordW := measureWord(run.text, run.size, a.Metrics, run.slot, letterSpacing)
			if run.text == " " && runObj.Style != nil {
				wordW += runObj.Style.WordSpacing
				if wordW < 0 {
					wordW = 0
				}
			}
			d := demandForRun(demands, line.runs, run.obj)
			offInStrip := fr.atomicTop(d.box) + d.half
			var wx float32
			if blockReverse {
				wx = stripX + line.h - offInStrip - run.contentH
			} else {
				wx = stripX + offInStrip
			}
			var wy float32
			if reverse {
				wy = contentY + effCap - pen - run.lead - wordW
			} else {
				wy = contentY + pen + run.lead
			}
			for oofIdx < len(line.oof) && line.oof[oofIdx].pen <= pen+0.01 {
				oof := a.Get(line.oof[oofIdx].obj)
				oof.StaticX, oof.StaticY = wx, wy
				oofIdx++
			}
			runObj.X = wx
			runObj.Y = wy
			runObj.W = run.contentH
			runObj.H = wordW
			if gen, ok := inlineFragmentGenerator(a, runObj); ok {
				g := a.Get(gen)
				if g.BorderTop > 0 || g.BorderRight > 0 || g.BorderBottom > 0 || g.BorderLeft > 0 || (g.Style != nil && (len(g.Style.BoxShadow) > 0 || g.Style.Position != style.PositionStatic)) {
					fx0, fy0, fx1, fy1 := runObj.BorderRect()
					a.recordInlineFrag(gen, li, frame.RectF4(fx0, fy0, fx1, fy1))
				}
			}
			pen += run.lead + wordW
			if justifyExtra > 0 && isSpaceWord(run.text) {
				pen += justifyExtra
			}
		}
		for ; oofIdx < len(line.oof); oofIdx++ {
			oof := a.Get(line.oof[oofIdx].obj)
			oof.StaticX = stripX
			if reverse {
				oof.StaticY = contentY + effCap - pen
			} else {
				oof.StaticY = contentY + pen
			}
		}
		cum += line.h
	}
	return blockExtent, maxLine
}

func flexVerticalBlockContent(a *Arena, id ObjectID) float32 {
	obj := a.Get(id)
	s := obj.Style
	if s == nil || s.FlexWrap == style.FlexWrapValue || s.FlexWrap == style.FlexWrapReverse {
		return -1
	}
	mainIsBlock := !flexMainIsColumn(s)
	total := float32(0)
	best := float32(0)
	count := 0
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone || isOutOfFlow(k.Style) || childlessAnonymous(k) {
			continue
		}
		if k.Node != nil && k.Node.Text() {
			if strings.TrimSpace(k.Node.DataContent) == "" {
				continue
			}
			return -1
		}
		inner := declaredOuterW(k.Style)
		if own := maxContentW(a, kid, true); own > inner {
			inner = own
		}
		if inner < 0 {
			inner = 0
		}
		lead, trail := intrinsicHorizontalEdges(a, k)
		outer := lead + inner + trail
		count++
		if mainIsBlock {
			total += outer
		} else if outer > best {
			best = outer
		}
	}
	if count == 0 {
		return 0
	}
	size := best
	if mainIsBlock {
		size = total
		if count > 1 {
			size += resolveGap(a, s.ColumnGap, 0, false) * float32(count-1)
		}
	}
	return clampIntrinsicContentWidth(a, obj, size)
}

func verticalMaxContentBlock(a *Arena, id ObjectID) float32 {
	block, _ := verticalContentExtents(a, id, false)
	return block
}

func verticalMaxContentInline(a *Arena, id ObjectID) float32 {
	_, inline := verticalContentExtents(a, id, false)
	return inline
}

func verticalLineBlockExtent(a *Arena, id ObjectID) float32 {
	block, _ := verticalContentExtents(a, id, true)
	return block
}

func verticalContentExtents(a *Arena, id ObjectID, genericOnly bool) (float32, float32) {
	obj := a.Get(id)
	if !genericOnly && inlineVerticalEligible(a, id) {
		if srcX, right, ok := inlineExtent(a, id); ok && right > srcX {
			return right - srcX, obj.H
		}
	}
	s := obj.Style
	cap := float32(0)
	definite := false
	if obj.DefiniteH >= 0 {
		cap, definite = obj.DefiniteH, true
	} else if s != nil && s.Height >= 0 {
		cap, definite = s.Height, true
		if s.BoxSizing == style.BoxSizingBorderBox {
			extra := float32(0)
			if s.PaddingTop >= 0 {
				extra += s.PaddingTop
			}
			if s.PaddingBottom >= 0 {
				extra += s.PaddingBottom
			}
			ubw := s.UsedBorderWidths()
			extra += ubw[0] + ubw[2]
			cap -= extra
			if cap < 0 {
				cap = 0
			}
		}
	}
	var lines []float32
	curLen := float32(0)
	curH := float32(0)
	curHas := false
	maxLine := float32(0)
	flush := func(frame float32) {
		if curHas {
			lines = append(lines, curH+frame)
			if curLen > maxLine {
				maxLine = curLen
			}
		}
		curLen, curH, curHas = 0, 0, false
	}
	var walk func(ObjectID, float32)
	walk = func(cid ObjectID, frame float32) {
		for kid := a.Get(cid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone {
				continue
			}
			if k.Node != nil && k.Node.Element() && k.Node.Data == "br" {
				if curHas {
					flush(frame)
				} else {
					h, _ := runHeights(a.Metrics, k.Style.FontSize, k.Style.FontSlot(), k.Style.LineHeight)
					lines = append(lines, h+frame)
				}
				continue
			}
			if isBlock(k) && !atomicInlineLevel(k.Style) {
				flush(frame)
				lead, trail := intrinsicHorizontalEdges(a, k)
				if ow := declaredOuterW(k.Style); k.Style.Width >= 0 && ow >= 0 && !isPctLength(k.Style.Width) && !k.Style.WidthCalc.Set {
					lines = append(lines, frame+lead+ow+trail)
					continue
				}
				if k.Style.Display == style.DisplayFlex || k.Style.Display == style.DisplayInlineFlex {
					if size := flexVerticalBlockContent(a, kid); size >= 0 {
						lines = append(lines, frame+lead+size+trail)
						continue
					}
				}
				start := len(lines)
				walk(kid, frame+lead+trail)
				flush(frame + lead + trail)
				if len(lines) > start {
					total := float32(0)
					for _, h := range lines[start:] {
						total += h
					}
					content := total - frame - lead - trail
					if clamped := clampIntrinsicContentWidth(a, k, content); clamped < content {
						lines = append(lines[:start], frame+lead+clamped+trail)
					}
				}
				continue
			}
			if atomicInlineLevel(k.Style) || isReplacedElement(k) {
				outerW := float32(-1)
				if k.Style.Width >= 0 {
					outerW = declaredOuterW(k.Style)
				}
				if outerW < 0 && isReplacedElement(k) {
					if w, _, ok := replacedSize(a, k, a.ViewportW); ok {
						outerW = w
					}
				}
				if outerW < 0 && k.W > 0 {
					outerW = k.W
				}
				if outerW >= 0 {
					lead, trail := intrinsicHorizontalEdges(a, k)
					if t := lead + outerW + trail; t > curH {
						curH = t
					}
				}
				outerH := float32(0)
				if k.Style.Height >= 0 && !isPctLength(k.Style.Height) && !k.Style.HeightCalc.Set {
					outerH = k.Style.Height
					if k.Style.PaddingTop >= 0 {
						outerH += k.Style.PaddingTop
					}
					if k.Style.PaddingBottom >= 0 {
						outerH += k.Style.PaddingBottom
					}
					ubw := k.Style.UsedBorderWidths()
					outerH += ubw[0] + ubw[2]
				} else if k.H > 0 {
					outerH = k.H
				} else if isReplacedElement(k) {
					if _, h, ok := replacedSize(a, k, a.ViewportW); ok {
						outerH = h
					}
				}
				if outerH > 0 || outerW >= 0 {
					curLen += outerH + flexMarginTop(a, k.Style, a.ViewportW) + flexMarginBottom(a, k.Style, a.ViewportW)
					curHas = true
				}
				continue
			}
			if k.Node != nil && k.Node.Text() {
				text := k.Node.DataContent
				if k.Style.TextTransform != "" {
					text = applyTextTransform(text, k.Style.TextTransform)
				}
				var words []string
				if k.Style.WhiteSpace == style.WhiteSpacePreline {
					words = splitWords(collapseWhitespacePreserveNewlines(text))
				} else if shouldCollapseWhitespace(k) {
					words = splitCollapsedWords(text)
				} else {
					words = splitWords(text)
				}
				m := textMetricsForStyle(a, k.Style)
				tabSpaces := int(k.Style.TabSize)
				if tabSpaces <= 0 {
					tabSpaces = 8
				}
				for _, word := range words {
					if word == "\n" {
						if curHas {
							flush(frame)
						} else {
							h, _ := runHeights(a.Metrics, k.Style.FontSize, k.Style.FontSlot(), k.Style.LineHeight)
							lines = append(lines, h+frame)
						}
						continue
					}
					wordW := m.measure(word, a, tabSpaces)
					if word == " " && !curHas {
						continue
					}
					if definite && curHas && curLen+wordW > cap {
						flush(frame)
						if word == " " {
							continue
						}
					}
					curLen += wordW
					if m.lineH > curH {
						curH = m.lineH
					}
					curHas = true
				}
				continue
			}
			walk(kid, frame)
		}
	}
	walk(id, 0)
	flush(0)
	total := float32(0)
	for _, h := range lines {
		total += h
	}
	return total, maxLine
}

func clearInlineFragLinesSubtree(a *Arena, id ObjectID) {
	if len(a.inlineFragLines) == 0 {
		return
	}
	for kid := a.Get(id).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style != nil && k.Style.Display.IsInlineContainer() {
			delete(a.inlineFragLines, kid)
			clearInlineFragLinesSubtree(a, kid)
		}
	}
}

func lineClampAncestor(a *Arena, id ObjectID) (ObjectID, int) {
	for p := a.Get(id).Parent; p != 0; p = a.Get(p).Parent {
		po := a.Get(p)
		if po == nil || po.Style == nil {
			return 0, 0
		}
		if atomicInlineLevel(po.Style) {
			return 0, 0
		}
		if po.Style.LineClamp > 0 {
			return p, po.Style.LineClamp
		}
	}
	return 0, 0
}

func linesBeforeLineClamp(a *Arena, clampID, selfID ObjectID) int {
	total := 0
	var walk func(ObjectID) bool
	walk = func(id ObjectID) bool {
		for kid := a.Get(id).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			if kid == selfID {
				return true
			}
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone || isOutOfFlow(k.Style) || k.Style.Float != style.FloatNone {
				continue
			}
			if atomicInlineLevel(k.Style) {
				continue
			}
			c := k.rowLines
			if k.flags&flagInlineLaidOut != 0 && k.inlineLines > c {
				c = k.inlineLines
			}
			total += c
			if walk(kid) {
				return true
			}
		}
		return false
	}
	walk(clampID)
	return total
}

func inlineInto(a *Arena, id ObjectID) {
	obj := a.Get(id)
	if obj.Style != nil && obj.Style.Display == style.DisplayNone {
		return
	}
	if obj.Style != nil && hasSizeContainment(obj.Style) {
		return
	}
	if obj.flags&flagInlineLaidOut != 0 {
		return
	}
	if obj.flags&flagOutOfFlow != 0 {
		return
	}
	if ContentVisibilitySkipped(a, obj) {
		return
	}
	clearInlineFragLinesSubtree(a, id)
	obj.flags |= flagInlineLaidOut
	obj.inlineLines = 0
	obj.flags &^= flagHasBaseline | flagHasLastBaseline
	contentW := obj.W
	strut := float32(0)
	var sm strutMetrics
	if obj.Style != nil {
		asc, desc, strutLine := fontHeights(a.Metrics, obj.Style.FontSize, obj.Style.FontSlot(), obj.Style.LineHeight)
		strut = strutLine
		sm = ofStrut(asc, desc, strutLine,
			faceXHeight(a.Metrics, obj.Style.FontSize, obj.Style.FontSlot()), obj.Style.FontSize)
	}
	flStyle := a.firstLineStyle(id)
	var firstLine *style.ComputedStyle
	if obj.Style != nil && obj.Style.TextWrap != "balance" && flStyle != nil && flStyle.FirstLineSpecified() != 0 {
		firstLine = flStyle
	}
	vertical := inlineVerticalEligible(a, id)
	inlineCap := contentW
	inlineDefinite := false
	if vertical {
		if obj.DefiniteH >= 0 {
			inlineCap = obj.DefiniteH
			inlineDefinite = true
		} else {
			inlineCap = float32(1 << 20)
		}
	}
	intrBuf := borrowFloatIntrusions()
	intrs := collectFloatIntrusionsInto(a, id, *intrBuf)
	*intrBuf = intrs
	defer releaseFloatIntrusions(intrBuf)
	bc := &breakCtx{
		contentW:      inlineCap,
		x0:            obj.X + obj.PaddingLeft + obj.BorderLeft,
		strut:         strut,
		in:            intrs,
		nowrap:        noWrapStyle(obj.Style),
		vertical:      vertical,
		firstLine:     firstLine,
		firstLineOpen: firstLine != nil,
	}
	bc.startLine(obj.Y+obj.PaddingTop+obj.BorderTop, strut)
	var lines []lineBox
	runPoolBuf := borrowTextRuns()
	defer returnTextRuns(runPoolBuf)
	current := lineBox{runs: (*runPoolBuf)[:0:cap(*runPoolBuf)]}
	edges := &inlineEdges{}
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Node == nil || k.Style == nil || k.Style.Display == style.DisplayNone ||
			(!k.Node.Text() && k.Style.Float != style.FloatNone) {
			continue
		}
		if k.Node.Text() {
			collectInline(a, kid, &lines, &current, bc, edges)
			continue
		}
		if isBlock(k) {
			if atomicInlineLevel(k.Style) && k.Node != nil && k.Node.Element() &&
				(k.flags&flagRowPlaced == 0 || vertical || k.Style.Direction == "rtl") {
				atomicInlineBlock(a, kid, &lines, &current, bc)
				continue
			}
			bc.firstLineOpen = false
			if len(current.runs) > 0 {
				trimTrailingSpaces(a, &current)
				if len(current.runs) > 0 {
					h := current.h
					commitLineBox(&lines, &current)
					bc.nextLine(h)
				} else {
					resetLineBox(&current)
				}
				bc.startLine(bc.yTop, strut)
			}
			if blockifiesChildren(a.Get(kid).Style) {
				continue
			}
			a.Get(id).inlineLines = len(lines)
			inlineInto(a, kid)
			continue
		}
		if k.Node != nil && k.Node.Data == "br" {
			lineBreak(a, k, &lines, &current, bc, strut)
			continue
		}
		collectInline(a, kid, &lines, &current, bc, edges)
	}
	if len(current.runs) > 0 {
		current.w += edges.left + edges.right
		trimTrailingSpaces(a, &current)
		if len(current.runs) > 0 {
			lines = append(lines, current)
		}
	}
	if obj.Style != nil && obj.Style.TextWrap == "balance" && len(lines) >= 2 && len(lines) <= 10 {
		lines = balanceLines(a, lines, bc.contentW)
	}
	effectiveClamp := -1
	if obj.Style != nil && obj.Style.LineClamp > 0 {
		effectiveClamp = obj.Style.LineClamp
	}
	if ancID, ancClamp := lineClampAncestor(a, id); ancID != 0 {
		budget := ancClamp - linesBeforeLineClamp(a, ancID, id)
		if budget < 0 {
			budget = 0
		}
		if effectiveClamp < 0 || budget < effectiveClamp {
			effectiveClamp = budget
		}
	}
	if effectiveClamp >= 0 && len(lines) > effectiveClamp {
		for _, line := range lines[effectiveClamp:] {
			for _, run := range line.runs {
				rObj := a.Get(run.obj)
				rObj.W, rObj.H = 0, 0
			}
		}
		lines = lines[:effectiveClamp]
	}
	a.Get(id).inlineLines = len(lines)
	if flStyle != nil && len(lines) > 0 {
		applyFirstLineRuns(a, &lines[0], flStyle, obj.Style)
	}
	applyTakenSoftHyphens(a, lines)
	obj = a.Get(id)
	var verticalBlockExtent, verticalMaxLine float32
	if vertical && len(lines) > 0 {
		verticalBlockExtent, verticalMaxLine = placeVerticalLines(a, id, lines, sm, inlineCap, inlineDefinite)
	}
	y := obj.Y + obj.PaddingTop + obj.BorderTop
	lineH := float32(0)
	lastLineTop := float32(-1)
	contentW = obj.W
	justifyExtra := float32(0)
	demandPoolPtr := demandPool.Get().(*[]runDemand)
	defer func() {
		if cap(*demandPoolPtr) <= 4096 {
			*demandPoolPtr = (*demandPoolPtr)[:0]
			demandPool.Put(demandPoolPtr)
		}
	}()
	demandBuf := (*demandPoolPtr)[:0]
	colTop, colH, colStep, colSign := multicolLineContext(a, id)
	for li, line := range lines {
		if vertical {
			break
		}
		ly := y
		colShift := float32(0)
		if colH > 0 {
			if rel := ly - colTop; rel >= colH {
				n := float32(int(rel / colH))
				ly -= n * colH
				colShift = colSign * n * colStep
			}
		}
		lastLineTop = ly
		demandBuf = runDemandsInto(a, line.runs, sm, demandBuf)
		*demandPoolPtr = demandBuf
		demands := demandBuf
		fr := lineExtent(sm, demands, a.lineUsesStrut(demands))
		line.h = fr.height
		if li == 0 {
			obj.Baseline = ly + fr.base - obj.Y
			obj.flags |= flagHasBaseline
		}
		obj.LastBaseline = ly + fr.base - obj.Y
		obj.flags |= flagHasLastBaseline
		if len(line.runs) == 0 && line.emptyH > line.h {
			line.h = line.emptyH
		}
		justifyExtra = 0
		lxoff, lavail := bc.spanAt(ly, line.h)
		if lavail <= 0 {
			lxoff, lavail = 0, contentW
		}
		baseX := obj.X + obj.PaddingLeft + obj.BorderLeft + lxoff + colShift
		alignW := line.w
		if obj.Style != nil && alignW < lavail {
			switch obj.Style.TextAlign {
			case style.TextAlignCenter:
				baseX += (lavail - alignW) / 2
			case style.TextAlignRight:
				baseX += lavail - alignW
			case style.TextAlignJustify:
				if li < len(lines)-1 {
					justifyExtra = computeJustifyExtra(line, lavail, a)
				}
			}
		}
		lineRuns := line.runs
		rtlStart := obj.Style != nil && obj.Style.Direction == "rtl"
		if obj.Style != nil && (rtlStart || needsBidi(obj.Style, line.runs)) {
			lineRuns, rtlStart = bidiReorder(obj.Style, a, line.runs)
		}
		if rtlStart && obj.Style.TextAlign == style.TextAlignStart {
			baseX += lavail - alignW
		}
		x := baseX
		for _, run := range lineRuns {
			runObj := a.Get(run.obj)
			if run.atomic {
				k := a.Get(run.obj)
				dx := (x + k.MarginLeft) - run.srcX
				d := demandForRun(demands, line.runs, run.obj)
				dy := (ly + fr.atomicTop(d.box) + k.MarginTop) - run.srcY
				if isRubyAnnotation(k, a) {
					dy -= line.h * 0.4
				}
				shiftSubtree(a, run.obj, dx, dy)
				x += run.w
				continue
			}
			letterSpacing := float32(0)
			if runObj.Style != nil {
				letterSpacing = runObj.Style.LetterSpacing
			}
			wordW := measureWord(run.text, run.size, a.Metrics, run.slot, letterSpacing)
			if run.text == " " && runObj.Style != nil {
				wordW += runObj.Style.WordSpacing
				if wordW < 0 {
					wordW = 0
				}
			}
			if runObj.X == 0 && runObj.Y == 0 {
				runObj.X = x + run.lead
				d := demandForRun(demands, line.runs, run.obj)
				baseY := ly + fr.atomicTop(d.box) + d.half
				if isRubyAnnotation(runObj, a) {
					baseY -= run.contentH * 0.5
				}
				runObj.Y = baseY
			}
			runObj.W = wordW
			runObj.H = run.contentH
			if gen, ok := inlineFragmentGenerator(a, runObj); ok {
				g := a.Get(gen)
				if g.BorderTop > 0 || g.BorderRight > 0 || g.BorderBottom > 0 || g.BorderLeft > 0 || (g.Style != nil && (len(g.Style.BoxShadow) > 0 || g.Style.Position != style.PositionStatic)) {
					fx0, fy0, fx1, fy1 := runObj.BorderRect()
					a.recordInlineFrag(gen, li, frame.RectF4(fx0, fy0, fx1, fy1))
				}
			}
			x += run.lead + wordW
			if justifyExtra > 0 && isSpaceWord(run.text) {
				x += justifyExtra
			}
		}
		y += line.h
		lineH += line.h
	}
	if lastLineTop >= 0 {
		rel := lastLineTop - (obj.Y + obj.PaddingTop + obj.BorderTop)
		if !obj.lineBandHas || rel > obj.lineBandTop {
			obj.lineBandTop = rel
			obj.lineBandHas = true
		}
	}
	if vertical && len(lines) > 0 {
		obj = a.Get(id)
		if !verticalWidthWaived(a, id, obj) {
			obj.W = verticalBlockExtent
			parentW := a.ViewportW
			if obj.Parent != 0 {
				parentW = a.Get(obj.Parent).W
			}
			clampWidth(a, obj, parentW)
			obj = a.Get(id)
		}
		if obj.Style != nil && obj.Style.AspectRatio == 0 && obj.Style.Height < 0 && !obj.Style.HeightCalc.Set && !isPctLength(obj.Style.Height) && obj.DefiniteH < 0 && id != rootID && verticalMaxLine > 0 {
			obj.H = verticalMaxLine
			clampHeight(a, obj, definiteH(a, obj.Parent))
			obj = a.Get(id)
		}
	} else if obj.Style != nil && obj.Style.Height < 0 && obj.DefiniteH < 0 && lineH > 0 {
		if obj.H == 0 {
			obj.H = lineH
		}
	}
}

func computeJustifyExtra(line lineBox, contentW float32, a *Arena) float32 {
	spaceCount := 0
	for _, run := range line.runs {
		if isSpaceWord(run.text) {
			spaceCount++
		}
	}
	if spaceCount == 0 {
		return 0
	}
	return (contentW - line.w) / float32(spaceCount)
}

func lineBreak(a *Arena, k *Object, lines *[]lineBox, current *lineBox, bc *breakCtx, strut float32) {
	bc.firstLineOpen = false
	if len(current.runs) > 0 {
		trimTrailingSpaces(a, current)
		if len(current.runs) > 0 {
			h := current.h
			commitLineBox(lines, current)
			bc.nextLine(h)
		}
	} else {
		s := k.Style
		if s == nil {
			s = a.Get(k.Parent).Style
		}
		if bc.firstLine != nil {
			s = style.FirstLineMetrics(s, bc.firstLine)
		}
		size, lineHeight := float32(16), float32(0)
		var slot frame.FontSlot
		if s != nil {
			size, lineHeight, slot = s.FontSize, s.LineHeight, s.FontSlot()
		}
		h, _ := runHeights(a.Metrics, size, slot, lineHeight)
		*lines = append(*lines, lineBox{h: h, emptyH: h})
		bc.nextLine(h)
	}
	resetLineBox(current)
	bc.startLine(bc.yTop, strut)
}

func collectInline(a *Arena, nodeID ObjectID, lines *[]lineBox, current *lineBox, bc *breakCtx, edges *inlineEdges) {
	k := a.Get(nodeID)
	if k.Style == nil || k.Style.Display == style.DisplayNone {
		return
	}
	if k.Node != nil && k.Node.Element() && k.Node.Data == "br" {
		lineBreak(a, k, lines, current, bc, bc.strut)
		return
	}
	if isOutOfFlow(k.Style) && (k.Node == nil || !k.Node.Text() || k.flags&flagAnonymous != 0) {
		if bc.vertical {
			pen := current.w
			if edges != nil {
				pen += edges.left
			}
			k.flags |= flagOutOfFlow
			current.oof = append(current.oof, oofStatic{obj: nodeID, pen: pen})
		} else {
			recordOutOfFlowStatic(a, nodeID, current, bc, edges)
		}
		return
	}
	if isBlock(k) {
		if atomicInlineLevel(k.Style) && k.Node != nil &&
			(k.Node.Element() || k.flags&flagAnonymous != 0) &&
			(k.flags&flagRowPlaced == 0 || bc.vertical || k.Style.Direction == "rtl") {
			atomicInlineBlock(a, nodeID, lines, current, bc)
		}
		return
	}
	if k.Node != nil && k.Node.Text() {
		text := k.Node.DataContent
		if k.Style.TextTransform != "" {
			text = applyTextTransform(text, k.Style.TextTransform)
		}
		useMerged := false
		if k.Style.WhiteSpace == style.WhiteSpacePreline {
			text = collapseWhitespacePreserveNewlines(text)
		} else if shouldCollapseWhitespace(k) {
			useMerged = true
		}
		if text == "" {
			k.Node = nil
			return
		}
		baseMetrics := textMetricsForStyle(a, k.Style)
		fontSize, slot := baseMetrics.size, baseMetrics.slot
		letterSpacing := baseMetrics.letterSpacing
		nowrap := noWrapStyle(k.Style)
		var singleWord [1]string
		var words []string
		if useMerged {
			if !hasASCIIWhitespace(text) {
				singleWord[0] = text
				words = singleWord[:]
			} else {
				words = splitCollapsedWords(text)
			}
		} else {
			words = splitWords(text)
		}
		measureFirstLine := bc.firstLineOpen && bc.firstLine != nil &&
			firstLineBreakingEligible(k.Style, words, fontSize, a, slot, letterSpacing)
		firstLineStyle := k.Style
		if measureFirstLine {
			firstLineStyle = style.FirstLineMetrics(k.Style, bc.firstLine)
		}
		firstLineMetrics := textMetricsForStyle(a, firstLineStyle)
		if !nowrap {
			if k.Style.WordBreak == "break-all" {
				var charWords []string
				for _, w := range words {
					if w == " " || w == "\n" {
						charWords = append(charWords, w)
					} else {
						for _, r := range w {
							charWords = append(charWords, string(r))
						}
					}
				}
				words = charWords
			} else {
				if k.Style.WordBreak != "keep-all" {
					words = splitCJKWords(words, bc.avail, fontSize, a.Metrics, slot, letterSpacing)
				}
				words = splitSoftBreaks(words, bc.avail, fontSize, a.Metrics, slot, letterSpacing)
				limit := maxWordFragment
				if k.Style.OverflowWrap == "break-word" || k.Style.OverflowWrap == "anywhere" {
					limit = bc.contentW
				}
				words = splitOverlongWords(words, limit, fontSize, a.Metrics, slot, letterSpacing)
			}
		}
		var firstWordID ObjectID
		var lastWordID ObjectID
		tabSpaces := int(k.Style.TabSize)
		if tabSpaces <= 0 {
			tabSpaces = 8
		}
		for _, word := range words {
			if word == "\n" {
				bc.firstLineOpen = false
				measureFirstLine = false
				if current.w > 0 || len(current.runs) > 0 {
					trimTrailingSpaces(a, current)
					if len(current.runs) > 0 {
						h := current.h
						commitLineBox(lines, current)
						bc.nextLine(h)
					} else {
						resetLineBox(current)
					}
				}
				if len(words) > 1 {
					nlID, nlObj := a.Alloc()
					nlObj.Node = a.allocWordNode(k.Node, "\n")
					nlObj.Style = k.Style
					nlObj.Parent = a.Get(nodeID).Parent
					if lastWordID == 0 {
						firstWordID = nlID
					} else {
						a.Get(lastWordID).NextSibling = nlID
						nlObj.PrevSibling = lastWordID
					}
					lastWordID = nlID
				}
				continue
			}
			wordStyle := k.Style
			metrics := baseMetrics
			if measureFirstLine {
				wordStyle = firstLineStyle
				metrics = firstLineMetrics
			}
			wordW := metrics.measure(word, a, tabSpaces)
			if word == " " && len(current.runs) == 0 && shouldCollapseWhitespace(k) {
				continue
			}
			lead := float32(0)
			if word != " " && edges != nil {
				lead = edges.left + edges.right
				edges.left, edges.right = 0, 0
			}
			if !nowrap && current.w+lead+wordW > bc.avail && current.w > 0 {
				if edges != nil {
					current.w += edges.right
					edges.right = 0
				}
				trimTrailingSpaces(a, current)
				if len(current.runs) > 0 {
					h := current.h
					commitLineBox(lines, current)
					bc.nextLine(h)
				} else {
					resetLineBox(current)
				}
				bc.firstLineOpen = false
				measureFirstLine = false
				wordStyle = k.Style
				metrics = baseMetrics
				wordW = metrics.measure(word, a, tabSpaces)
				if edges != nil {
					lead = edges.left + edges.right
					edges.left, edges.right = 0, 0
				}
			}
			wordID := nodeID
			if len(words) == 1 && k.Node.DataContent == word {
				k.Style = wordStyle
				k.X, k.Y, k.W, k.H = 0, 0, 0, 0
				k.Baseline = 0
				k.flags &^= flagInlineLaidOut | flagHasBaseline | flagHasLastBaseline
			} else {
				var wordObj *Object
				wordID, wordObj = a.Alloc()
				wordNode := a.allocWordNode(k.Node, word)
				wordObj.Node = wordNode
				if a.wordSeq < ^uint16(0) {
					a.setKey(wordID, NewBoxKey(uint32(wordNode.ID), BoxKindWord, a.wordSeq))
					a.wordSeq++
				}
				wordObj.Style = wordStyle
				wordObj.Parent = a.Get(nodeID).Parent
				if lastWordID == 0 {
					firstWordID = wordID
				} else {
					a.Get(lastWordID).NextSibling = wordID
					wordObj.PrevSibling = lastWordID
				}
				lastWordID = wordID
			}
			current.runs = append(current.runs, textRun{
				text:     word,
				size:     metrics.size,
				lineH:    metrics.lineH,
				contentH: metrics.contentH,
				obj:      wordID,
				slot:     metrics.slot,
				w:        lead + wordW,
				lead:     lead,
			})
			current.w += lead + wordW
			current.h = maxF(current.h, metrics.lineH)
		}
		if lastWordID != 0 {
			k = a.Get(nodeID)
			parentID := k.Parent
			prev := k.PrevSibling
			next := k.NextSibling
			if prev != 0 {
				a.Get(prev).NextSibling = firstWordID
				a.Get(firstWordID).PrevSibling = prev
			} else {
				a.Get(parentID).FirstKid = firstWordID
			}
			if next != 0 {
				a.Get(next).PrevSibling = lastWordID
				a.Get(lastWordID).NextSibling = next
			} else {
				a.Get(parentID).LastKid = lastWordID
			}
			k.Node = nil
		}
		return
	}
	k = a.Get(nodeID)
	if k.Node != nil && k.Node.Element() && isReplacedElement(k) && (k.Node.Data == "img" || !isBlock(k)) {
		atomicInlineReplaced(a, nodeID, lines, current, bc)
		return
	}
	k = a.Get(nodeID)
	inlineEdgesHere := edges != nil && k.Node != nil && k.Node.Element() && k.Style != nil && k.Style.Display.IsInlineContainer()
	if inlineEdgesHere && !bc.nowrap && noWrapStyle(k.Style) && current.w > 0 && len(current.runs) > 0 {
		parentNoWrap := k.Parent != 0 && noWrapStyle(a.Get(k.Parent).Style)
		if !parentNoWrap {
			w := maxContentW(a, nodeID, true) + k.MarginLeft + k.PaddingLeft + k.BorderLeft + k.MarginRight + k.PaddingRight + k.BorderRight
			extra := edges.left + edges.right
			if current.w+extra+w > bc.avail {
				current.w += edges.right
				edges.right = 0
				trimTrailingSpaces(a, current)
				if len(current.runs) > 0 {
					h := current.h
					commitLineBox(lines, current)
					bc.nextLine(h)
				} else {
					resetLineBox(current)
				}
				bc.firstLineOpen = false
				k = a.Get(nodeID)
			}
		}
	}
	if inlineEdgesHere {
		edges.left += k.MarginLeft + k.PaddingLeft + k.BorderLeft
	}
	for child := k.FirstKid; child != 0; child = a.Get(child).NextSibling {
		collectInline(a, child, lines, current, bc, edges)
	}
	if inlineEdgesHere {
		k = a.Get(nodeID)
		edges.right += k.MarginRight + k.PaddingRight + k.BorderRight
	}
}

func recordOutOfFlowStatic(a *Arena, nodeID ObjectID, current *lineBox, bc *breakCtx, edges *inlineEdges) {
	k := a.Get(nodeID)
	x := bc.x0 + bc.xoff + current.w + k.MarginLeft
	if edges != nil {
		x += edges.left
	}
	k.StaticX, k.StaticY = x, bc.yTop
	k.flags |= flagOutOfFlow
	if k.Node == nil || !k.Node.Text() {
		return
	}
	textNode := k.Node
	if textNode.DataContent == "" {
		k.Node = nil
		return
	}
	textStyle := *k.Style
	textStyle.Position = style.PositionStatic
	k.Node = nil
	childID, child := a.Alloc()
	child.Node = textNode
	child.Style = &textStyle
	a.Link(nodeID, childID)
}

type inlineEdges struct {
	left, right float32
}

type oofStatic struct {
	obj ObjectID
	pen float32
}

type lineBox struct {
	runs     []textRun
	trailing []textRun
	oof      []oofStatic
	w, h     float32
	emptyH   float32
}

type textRunMetrics struct {
	size          float32
	slot          frame.FontSlot
	lineH         float32
	contentH      float32
	letterSpacing float32
	wordSpacing   float32
}

func textMetricsForStyle(a *Arena, s *style.ComputedStyle) textRunMetrics {
	m := textRunMetrics{}
	if s != nil {
		m.size, m.slot = s.FontSize, s.FontSlot()
		m.lineH, m.contentH = runHeights(a.Metrics, m.size, m.slot, s.LineHeight)
		m.letterSpacing, m.wordSpacing = s.LetterSpacing, s.WordSpacing
	}
	return m
}

func (m textRunMetrics) measure(word string, a *Arena, tabSpaces int) float32 {
	width := measureWord(word, m.size, a.Metrics, m.slot, m.letterSpacing)
	if word == " " {
		width += m.wordSpacing
		if width < 0 {
			width = 0
		}
	} else if word == "\t" {
		spaceW := measureWord(" ", m.size, a.Metrics, m.slot, m.letterSpacing) + m.wordSpacing
		if spaceW < 0 {
			spaceW = 0
		}
		width = float32(tabSpaces) * spaceW
	}
	return width
}

func firstLineBreakingEligible(s *style.ComputedStyle, words []string, fontSize float32, a *Arena, slot frame.FontSlot, letterSpacing float32) bool {
	if s == nil || s.WordBreak == "break-all" {
		return false
	}
	for _, word := range words {
		if strings.ContainsFunc(word, cjkBreakRune) || strings.ContainsFunc(word, softBreakRune) {
			return false
		}
		if word != " " && word != "\n" && measureWord(word, fontSize, a.Metrics, slot, letterSpacing) > maxWordFragment {
			return false
		}
	}
	return true
}

func trimTrailingSpaces(a *Arena, lb *lineBox) {
	for len(lb.runs) > 0 {
		last := lb.runs[len(lb.runs)-1]
		if !isSpaceWord(last.text) {
			return
		}
		if s := a.Get(last.obj).Style; s != nil {
			switch s.WhiteSpace {
			case style.WhiteSpacePre, style.WhiteSpacePrewrite, style.WhiteSpacePreline:
				return
			}
		}
		lb.w -= last.w
		lb.trailing = append(lb.trailing, last)
		lb.runs = lb.runs[:len(lb.runs)-1]
	}
}

func balanceLines(a *Arena, lines []lineBox, contentW float32) []lineBox {
	if len(lines) <= 1 || len(lines) > 10 || contentW <= 0 {
		return lines
	}
	var allRuns []textRun
	totalW := float32(0)
	for _, l := range lines {
		allRuns = append(allRuns, l.runs...)
		for i := len(l.trailing) - 1; i >= 0; i-- {
			allRuns = append(allRuns, l.trailing[i])
			totalW += l.trailing[i].w
		}
		totalW += l.w
	}
	targetW := totalW / float32(len(lines))
	var newLines []lineBox
	var cur lineBox
	curH := lines[0].h
	for _, r := range allRuns {
		if cur.w > 0 && len(cur.runs) > 0 && cur.w+r.w > targetW*1.15 && len(newLines) < len(lines)-1 {
			trimTrailingSpaces(a, &cur)
			newLines = append(newLines, cur)
			cur = lineBox{h: curH}
			if isSpaceWord(r.text) {
				continue
			}
		}
		cur.runs = append(cur.runs, r)
		cur.w += r.w
		if r.lineH > cur.h {
			cur.h = r.lineH
		}
	}
	if len(cur.runs) > 0 {
		trimTrailingSpaces(a, &cur)
		newLines = append(newLines, cur)
	}
	if len(newLines) == len(lines) {
		return newLines
	}
	return lines
}

type textRun struct {
	text     string
	size     float32
	lineH    float32
	contentH float32
	obj      ObjectID
	slot     frame.FontSlot
	w        float32
	lead     float32
	atomic   bool
	srcX     float32
	srcY     float32
}

const (
	atomicOnBaseline = iota
	atomicToTop
	atomicToBottom
	atomicToTextTop
	atomicToTextBottom
	atomicToLength
	atomicToScript
	atomicToMiddle
)

type atomicBox struct {
	extent float32
	align  int
	below  float32
	length float32
}

func atomicAlign(va string) (int, float32) {
	switch va {
	case "", "baseline":
		return atomicOnBaseline, 0
	case "super":
		return atomicToScript, 1
	case "sub":
		return atomicToScript, -1
	case "top":
		return atomicToTop, 0
	case "bottom":
		return atomicToBottom, 0
	case "text-top":
		return atomicToTextTop, 0
	case "text-bottom":
		return atomicToTextBottom, 0
	case "middle":
		return atomicToMiddle, 0
	}
	if n, ok := alignLength(va); ok {
		return atomicToLength, n
	}
	return atomicToBottom, 0
}

func alignLength(va string) (float32, bool) {
	s := strings.TrimSpace(va)
	if !strings.HasSuffix(s, "px") {
		return 0, false
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(s, "px")), 32)
	if err != nil {
		return 0, false
	}
	return float32(n), true
}

func resolveScript(a *Arena, k *Object, b *atomicBox, sm strutMetrics) {
	if b.align != atomicToScript {
		return
	}
	if isRubyAnnotation(k, a) {
		b.align, b.length = atomicOnBaseline, 0
		return
	}
	if b.length > 0 {
		b.length = sm.sup
	} else {
		b.length = -sm.sub
	}
	b.align = atomicToLength
}

func boxOfAtomic(a *Arena, id ObjectID, sm strutMetrics) atomicBox {
	k := a.Get(id)
	va := ""
	if k.Style != nil {
		va = k.Style.VerticalAlign
	}
	b := atomicBox{extent: k.MarginTop + k.BorderH() + k.MarginBottom}
	b.align, b.length = atomicAlign(va)
	resolveScript(a, k, &b, sm)
	if k.Style != nil && b.align == atomicOnBaseline && (k.Style.Display == style.DisplayTable || k.Style.Display == style.DisplayInlineTable) {
		if base, ok := objectBaseline(a, id, false); ok {
			below := b.extent - (k.MarginTop + base)
			if below < 0 {
				below = 0
			}
			if below > b.extent {
				below = b.extent
			}
			b.below = below
		}
		return b
	}
	if (b.align != atomicOnBaseline && b.align != atomicToLength) || k.Style == nil ||
		(!isFormControl(k) && (isReplacedElement(k) || !hasInFlowLineBoxes(a, id))) {
		if k.Style != nil && (k.Style.Display == style.DisplayInlineFlex || k.Style.Display == style.DisplayInlineGrid) &&
			b.align == atomicOnBaseline {
			if k.Style.OverflowX != style.OverflowVisible || k.Style.OverflowY != style.OverflowVisible {
				b.below = 0
				return b
			}
			if base, ok := objectBaseline(a, id, false); ok {
				below := b.extent - (k.MarginTop + base)
				if below < 0 {
					below = 0
				}
				if below > b.extent {
					below = b.extent
				}
				b.below = below
			}
		}
		return b
	}
	if isAppearanceWidget(k) {
		b.below = k.MarginBottom
		return b
	}
	if b.align == atomicOnBaseline && !isFormControl(k) {
		if base, ok := objectBaseline(a, id, true); ok {
			below := b.extent - (k.MarginTop + base)
			if below < 0 {
				below = 0
			}
			if below > b.extent {
				below = b.extent
			}
			b.below = below
			return b
		}
	}
	asc, desc, lineH := fontHeights(a.Metrics, k.Style.FontSize, k.Style.FontSlot(), k.Style.LineHeight)
	_, below := strutSplit(asc, desc, lineH)
	b.below = below + k.PaddingBottom + k.BorderBottom + k.MarginBottom
	if b.below > b.extent {
		b.below = b.extent
	}
	return b
}

func isFormControl(k *Object) bool {
	if k.Node == nil || !k.Node.Element() {
		return false
	}
	switch k.Node.Data {
	case "select":
		return true
	case "input":
		return !k.IsImageInput()
	}
	return false
}

func isAppearanceWidget(k *Object) bool {
	if k.Node == nil || k.Node.Data != "input" {
		return false
	}
	switch strings.ToLower(k.Node.GetAttribute("type")) {
	case "checkbox", "radio", "range":
		return true
	}
	return false
}

func hasInFlowLineBoxes(a *Arena, id ObjectID) bool {
	left := 256
	var found bool
	var walk func(ObjectID)
	walk = func(cur ObjectID) {
		if found || left <= 0 {
			return
		}
		left--
		k := a.Get(cur)
		if k.Style != nil && k.Style.Display == style.DisplayNone {
			return
		}
		if k.Node != nil && k.Node.Text() {
			if strings.TrimSpace(k.Node.DataContent) != "" {
				found = true
				return
			}
		}
		for c := k.FirstKid; c != 0; c = a.Get(c).NextSibling {
			walk(c)
		}
	}
	walk(id)
	return found
}

type strutMetrics struct {
	above, below float32
	asc, desc    float32
	xh           float32
	sup, sub     float32
}

func ofStrut(asc, desc, lineH, xh, sizePx float32) strutMetrics {
	above, below := strutSplit(asc, desc, lineH)
	trunc := func(v float32) float32 { return float32(int64(v*64)) / 64 }
	return strutMetrics{
		above: above, below: below, asc: asc, desc: desc, xh: xh,
		sup: trunc(sizePx/3) + 1, sub: trunc(sizePx/5) + 1,
	}
}

func faceXHeight(m Metrics, size float32, slot frame.FontSlot) float32 {
	if m == nil || size <= 0 {
		return 0
	}
	if v := m.XHeightFixed(int32(size), slot); v > 0 {
		return float32(v) / 64
	}
	return size * 0.5
}

type lineFrame struct {
	base   float32
	height float32
	sm     strutMetrics
}

type runDemand struct {
	above  float32
	below  float32
	asc    float32
	half   float32
	box    atomicBox
	atomic bool
	edge   bool
	bottom bool
}

func atomicDemand(b atomicBox, sm strutMetrics) runDemand {
	d := runDemand{box: b, atomic: true}
	switch b.align {
	case atomicOnBaseline:
		d.above, d.below = b.extent-b.below, b.below
	case atomicToLength:
		d.above, d.below = b.extent-b.below+b.length, b.below-b.length
	case atomicToTextTop:
		d.above, d.below = sm.asc, b.extent-sm.asc
	case atomicToTextBottom:
		d.above, d.below = b.extent-sm.desc, sm.desc
	case atomicToMiddle:
		d.above, d.below = sm.xh/2+b.extent/2, b.extent/2-sm.xh/2
	default:
		d.edge = true
		d.bottom = b.align != atomicToTop
	}
	return d
}

func demandOfRun(a *Arena, r textRun, sm strutMetrics) runDemand {
	if r.atomic {
		return atomicDemand(boxOfAtomic(a, r.obj, sm), sm)
	}
	asc, desc, lineH := fontHeights(a.Metrics, r.size, r.slot, r.lineH)
	k := a.Get(r.obj)
	if rm, ok := a.Metrics.(RuneMetrics); ok {
		declaredLineHeight := k.Style != nil && (k.Style.LineHeight >= 0 || k.Style.LineHeightRatio > 0 || k.Style.LineHeightEm > 0)
		runes := []rune(r.text)
		probed := make(map[rune]bool, len(runes))
		for i, rn := range runes {
			if i+1 < len(runes) && runes[i+1] == '\ufe0f' {
				continue
			}
			if probed[rn] {
				continue
			}
			probed[rn] = true
			_, _, rh, rok := rm.RuneLineMetrics(int32(r.size), rn, r.slot)
			if !rok {
				continue
			}
			if !declaredLineHeight && float32(rh) > lineH {
				lineH = float32(rh)
			}
		}
	}
	va := ""
	if k.Style != nil {
		va = k.Style.VerticalAlign
	}
	b := atomicBox{extent: lineH}
	b.align, b.length = atomicAlign(va)
	resolveScript(a, k, &b, sm)
	b.below = lineH - (asc + (lineH-(asc+desc))/2)
	d := atomicDemand(b, sm)
	d.atomic = false
	d.asc, d.half, d.box = asc, (lineH-(asc+desc))/2, b
	return d
}

var demandPool = sync.Pool{
	New: func() any {
		s := make([]runDemand, 0, 32)
		return &s
	},
}

func runDemandsInto(a *Arena, runs []textRun, sm strutMetrics, buf []runDemand) []runDemand {
	if len(runs) == 0 {
		return buf[:0]
	}
	if cap(buf) < len(runs) {
		buf = make([]runDemand, len(runs))
	} else {
		buf = buf[:len(runs)]
	}
	for i, r := range runs {
		buf[i] = demandOfRun(a, r, sm)
	}
	return buf
}

func runDemands(a *Arena, runs []textRun, sm strutMetrics) []runDemand {
	if len(runs) == 0 {
		return nil
	}
	return runDemandsInto(a, runs, sm, nil)
}

func demandForRun(ds []runDemand, runs []textRun, id ObjectID) runDemand {
	for i, r := range runs {
		if r.obj == id && i < len(ds) {
			return ds[i]
		}
	}
	return runDemand{}
}

func (a *Arena) lineUsesStrut(ds []runDemand) bool {
	if !a.QuirksMode || len(ds) == 0 {
		return true
	}
	for _, d := range ds {
		if !d.atomic {
			return true
		}
	}
	return false
}

func lineExtent(sm strutMetrics, ds []runDemand, useStrut bool) lineFrame {
	base, below := sm.above, sm.below
	if !useStrut {
		base, below = 0, 0
	}
	for _, d := range ds {
		if d.edge {
			continue
		}
		if d.above > base {
			base = d.above
		}
		if d.below > below {
			below = d.below
		}
	}
	height := base + below
	topStretch, bottomStretch := height, height
	for _, d := range ds {
		if !d.edge {
			continue
		}
		if d.bottom {
			if d.box.extent > bottomStretch {
				bottomStretch = d.box.extent
			}
			continue
		}
		if d.box.extent > topStretch {
			topStretch = d.box.extent
		}
	}
	if bottomStretch > height {
		height = bottomStretch
		if b := height - below; b > base {
			base = b
		}
	}
	if topStretch > height {
		height = topStretch
	}
	return lineFrame{base: base, height: height, sm: sm}
}

func (f lineFrame) atomicTop(b atomicBox) float32 {
	switch b.align {
	case atomicOnBaseline:
		return f.base - (b.extent - b.below)
	case atomicToLength:
		return f.base - (b.extent - b.below) - b.length
	case atomicToTextTop:
		return f.base - f.sm.asc
	case atomicToTextBottom:
		return f.base + f.sm.desc - b.extent
	case atomicToMiddle:
		return f.base - f.sm.xh/2 - b.extent/2
	case atomicToTop:
		return 0
	default:
		return f.height - b.extent
	}
}

func atomicInlineBlock(a *Arena, id ObjectID, lines *[]lineBox, current *lineBox, bc *breakCtx) {
	blockInto(a, id, bc.contentW)
	inlineInto(a, id)
	k := a.Get(id)
	intrinsicControl := isIntrinsicSizedControl(k.Node)
	if k.Style != nil && !intrinsicControl && resolveBoxWidth(a, k.Style, bc.contentW) < 0 {
		if w := itemMaxContentW(a, id); w > 0 && w < k.W {
			k.W = w
			k = a.Get(id)
			clampWidth(a, k, bc.contentW)
			k = a.Get(id)
			clearInlineLaidOut(a, id)
			blockIntoSized(a, id, k.W)
			inlineInto(a, id)
			k = a.Get(id)
		}
	}
	boxW := k.W + k.PaddingLeft + k.PaddingRight + k.BorderLeft + k.BorderRight
	lineW := boxW + k.MarginLeft + k.MarginRight
	lineH := k.BorderH() + k.MarginTop + k.MarginBottom
	if bc.vertical {
		lineW, lineH = lineH, lineW
	}
	if !bc.nowrap && !noWrapStyle(k.Style) && len(current.runs) > 0 && current.w+lineW > bc.avail {
		trimTrailingSpaces(a, current)
		if len(current.runs) > 0 {
			*lines = append(*lines, *current)
			bc.nextLine(current.h)
		}
		*current = lineBox{}
	}
	current.runs = append(current.runs, textRun{
		obj:      id,
		atomic:   true,
		w:        lineW,
		lineH:    lineH,
		contentH: lineH,
		srcX:     k.X,
		srcY:     k.Y,
	})
	current.w += lineW
	current.h = maxF(current.h, lineH)
}

func atomicInlineReplaced(a *Arena, id ObjectID, lines *[]lineBox, current *lineBox, bc *breakCtx) {
	k := a.Get(id)
	if s := k.Style; s != nil {
		k.PaddingTop = pctLen(a, s.PaddingTop, bc.contentW)
		k.PaddingRight = pctLen(a, s.PaddingRight, bc.contentW)
		k.PaddingBottom = pctLen(a, s.PaddingBottom, bc.contentW)
		k.PaddingLeft = pctLen(a, s.PaddingLeft, bc.contentW)
		ubw := s.UsedBorderWidths()
		k.BorderTop, k.BorderRight = ubw[0], ubw[1]
		k.BorderBottom, k.BorderLeft = ubw[2], ubw[3]
		margins := [4]float32{s.MarginTop, s.MarginRight, s.MarginBottom, s.MarginLeft}
		dst := [4]*float32{&k.MarginTop, &k.MarginRight, &k.MarginBottom, &k.MarginLeft}
		auto := [4]bool{s.MarginTop == style.MarginAuto, s.MarginRightAuto, s.MarginBottom == style.MarginAuto, s.MarginLeftAuto}
		for i, m := range margins {
			if auto[i] {
				*dst[i] = 0
			} else {
				*dst[i] = pctLen(a, m, bc.contentW)
			}
		}
		k = a.Get(id)
	}
	w, h, ok := replacedSize(a, k, bc.contentW)
	if !ok {
		return
	}
	if s := k.Style; s != nil {
		if dw := resolveBoxWidth(a, s, bc.contentW); dw >= 0 {
			w = dw
			if s.BoxSizing == style.BoxSizingBorderBox {
				w -= k.PaddingLeft + k.PaddingRight + k.BorderLeft + k.BorderRight
			}
			if w < 0 {
				w = 0
			}
		}
		if dh := resolveBoxHeight(a, s, definiteH(a, k.Parent)); dh >= 0 {
			h = dh
			if s.BoxSizing == style.BoxSizingBorderBox {
				h -= k.PaddingTop + k.PaddingBottom + k.BorderTop + k.BorderBottom
			}
			if h < 0 {
				h = 0
			}
		}
	}
	if k.flags&flagFlexSized == 0 {
		k.W = w
	}
	k.H = h
	boxW := k.W + k.PaddingLeft + k.PaddingRight + k.BorderLeft + k.BorderRight
	lineW := boxW + k.MarginLeft + k.MarginRight
	lineH := k.BorderH() + k.MarginTop + k.MarginBottom
	if !bc.nowrap && !noWrapStyle(k.Style) && len(current.runs) > 0 && current.w+lineW > bc.avail {
		trimTrailingSpaces(a, current)
		if len(current.runs) > 0 {
			*lines = append(*lines, *current)
			bc.nextLine(current.h)
		}
		*current = lineBox{}
	}
	current.runs = append(current.runs, textRun{
		obj:      id,
		atomic:   true,
		w:        lineW,
		lineH:    lineH,
		contentH: lineH,
		srcX:     k.X,
		srcY:     k.Y,
	})
	current.w += lineW
	current.h = maxF(current.h, lineH)
}

func runHeights(m Metrics, size float32, slot frame.FontSlot, styleLineHeight float32) (lineH, contentH float32) {
	asc, desc, lineH := fontHeights(m, size, slot, styleLineHeight)
	return lineH, asc + desc
}

func fontHeights(m Metrics, size float32, slot frame.FontSlot, styleLineHeight float32) (asc, desc, lineH float32) {
	normal := float32(0)
	if m != nil {
		a, d, h := m.LineMetrics(int32(size), slot)
		asc, desc, normal = float32(a), float32(d), float32(h)
	}
	if asc+desc == 0 {
		asc, desc, normal = size*0.8, size*0.2, size*1.2
	}
	lineH = normal
	if styleLineHeight >= 0 {
		lineH = styleLineHeight
	}
	return asc, desc, lineH
}

func strutSplit(asc, desc, lineH float32) (above, below float32) {
	half := lineH - (asc + desc)
	above = asc + half/2
	return above, lineH - above
}

const maxWordFragment = float32(1 << 16)

func splitOverlongWords(words []string, maxW, fontSize float32, m Metrics, slot frame.FontSlot, letterSpacing float32) []string {
	advance := func(r rune) float32 {
		if m == nil {
			return fontSize * 0.5
		}
		return float32(int64(m.GlyphAdvanceFixed(int32(fontSize), r, slot))) / 64
	}
	maxRuneW := fontSize * 2.5
	if letterSpacing > 0 {
		maxRuneW += letterSpacing
	}
	bounded := func(word string) bool {
		if word == " " || word == "\n" {
			return true
		}
		if float32(len(word))*maxRuneW <= maxW {
			return true
		}
		return measureWord(word, fontSize, m, slot, letterSpacing) <= maxW
	}
	for _, word := range words {
		if !bounded(word) {
			return breakOverlongWords(words, maxW, bounded, advance, letterSpacing)
		}
	}
	return words
}

func breakOverlongWords(words []string, maxW float32, bounded func(string) bool, advance func(rune) float32, letterSpacing float32) []string {
	out := make([]string, 0, len(words)+8)
	for _, word := range words {
		if bounded(word) {
			out = append(out, word)
			continue
		}
		runes := []rune(word)
		start, sum, count := 0, float32(0), 0
		for i := range runes {
			next := sum + advance(runes[i])
			if count > 0 {
				next += letterSpacing
			}
			if count > 0 && next > maxW {
				out = append(out, string(runes[start:i]))
				start, sum, count = i, advance(runes[i]), 1
				continue
			}
			sum, count = next, count+1
		}
		out = append(out, string(runes[start:]))
	}
	return out
}

func cjkBreakRune(r rune) bool {
	return (r >= 0x3040 && r <= 0x30FF) ||
		(r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0xAC00 && r <= 0xD7AF) ||
		(r >= 0xF900 && r <= 0xFAFF)
}

func kinsokuNoLineStart(r rune) bool {
	switch r {
	case 0x3001, 0x3002, 0x30FC:
		return true
	case 0xFF01, 0xFF09, 0xFF0C, 0xFF0E, 0xFF1A, 0xFF1B, 0xFF1F, 0xFF3D, 0xFF5D:
		return true
	case 0x3009, 0x300B, 0x300D, 0x300F, 0x3011, 0x3015:
		return true
	case 0x3041, 0x3043, 0x3045, 0x3047, 0x3048, 0x3063, 0x3083, 0x3085, 0x3087, 0x308E, 0x3095, 0x3096:
		return true
	case 0x30A1, 0x30A3, 0x30A5, 0x30A7, 0x30A9, 0x30C3, 0x30E3, 0x30E5, 0x30E7, 0x30EE, 0x30F5, 0x30F6:
		return true
	case 0x3005, 0x309D, 0x309E, 0x30FD, 0x30FE:
		return true
	case 0x2026, 0x2025, 0x3003:
		return true
	}
	return false
}

func splitCJKWords(words []string, avail, fontSize float32, m Metrics, slot frame.FontSlot, letterSpacing float32) []string {
	overlong := false
	for _, w := range words {
		if w != " " && w != "\n" && strings.ContainsFunc(w, cjkBreakRune) &&
			measureWord(w, fontSize, m, slot, letterSpacing) > avail {
			overlong = true
			break
		}
	}
	if !overlong {
		return words
	}
	out := make([]string, 0, len(words)+8)
	for _, word := range words {
		if word == " " || word == "\n" || !strings.ContainsFunc(word, cjkBreakRune) ||
			measureWord(word, fontSize, m, slot, letterSpacing) <= avail {
			out = append(out, word)
			continue
		}
		runes := []rune(word)
		start := 0
		for i := 0; i < len(runes); i++ {
			if !cjkBreakRune(runes[i]) {
				continue
			}
			end := i + 1
			for end < len(runes) && unicode.IsMark(runes[end]) {
				end++
			}
			for end < len(runes) && kinsokuNoLineStart(runes[end]) {
				end++
				for end < len(runes) && unicode.IsMark(runes[end]) {
					end++
				}
			}
			if end == len(runes) {
				break
			}
			out = append(out, string(runes[start:end]))
			start = end
			i = end - 1
		}
		out = append(out, string(runes[start:]))
	}
	return out
}

func softBreakRune(r rune) bool {
	return r == '\u00AD' || r == '\u200B'
}

func splitSoftBreaks(words []string, avail, fontSize float32, m Metrics, slot frame.FontSlot, letterSpacing float32) []string {
	overlong := false
	for _, w := range words {
		if w != " " && w != "\n" && strings.ContainsFunc(w, softBreakRune) &&
			measureWord(w, fontSize, m, slot, letterSpacing) > avail {
			overlong = true
			break
		}
	}
	if !overlong {
		return words
	}
	out := make([]string, 0, len(words)+8)
	for _, word := range words {
		if word == " " || word == "\n" || !strings.ContainsFunc(word, softBreakRune) ||
			measureWord(word, fontSize, m, slot, letterSpacing) <= avail {
			out = append(out, word)
			continue
		}
		runes := []rune(word)
		start := 0
		for i := 0; i < len(runes); i++ {
			if !softBreakRune(runes[i]) {
				continue
			}
			end := i + 1
			for end < len(runes) && unicode.IsMark(runes[end]) {
				end++
			}
			if end == len(runes) {
				break
			}
			out = append(out, string(runes[start:end]))
			start = end
			i = end - 1
		}
		out = append(out, string(runes[start:]))
	}
	return out
}

func applyTakenSoftHyphens(a *Arena, lines []lineBox) {
	if len(lines) < 2 {
		return
	}
	for i := 0; i < len(lines)-1; i++ {
		line := &lines[i]
		if len(line.runs) == 0 {
			continue
		}
		last := &line.runs[len(line.runs)-1]
		if last.atomic || !strings.HasSuffix(last.text, "\u00AD") {
			continue
		}
		replaced := strings.TrimSuffix(last.text, "\u00AD") + "-"
		letterSpacing := float32(0)
		obj := a.Get(last.obj)
		if obj.Style != nil {
			letterSpacing = obj.Style.LetterSpacing
		}
		newW := measureWord(replaced, last.size, a.Metrics, last.slot, letterSpacing)
		line.w += newW - last.w
		last.w = newW
		last.text = replaced
		if obj.Node != nil {
			obj.Node.DataContent = replaced
		}
	}
}

func measureWord(word string, fontSize float32, m Metrics, slot frame.FontSlot, letterSpacing float32) float32 {
	if word == "" {
		return 0
	}
	ascii := true
	for i := 0; i < len(word); i++ {
		if word[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	n := len(word)
	if !ascii {
		n = utf8.RuneCountInString(word)
	}
	extra := float32(n) * letterSpacing
	if m == nil {
		return float32(n)*fontSize*0.5 + extra
	}
	slot = SynthesizePositionFor(m, int32(fontSize), word, slot)
	if sm, ok := m.(ShapeMetrics); ok {
		if _, advs, shaped := sm.ShapeTextFixed(int32(fontSize), word, slot); shaped {
			var shapedSum int64
			for _, adv := range advs {
				shapedSum += int64(adv)
			}
			return float32(shapedSum)/64 + extra
		}
	}
	sum := int64(0)
	var prev rune
	km, hasKern := m.(KernMetrics)
	if ascii {
		sizePx := int32(fontSize)
		if wm, ok := m.(WordMeasureMetrics); ok {
			if sum, ok := wm.MeasureASCIIWordFixed(sizePx, word, slot); ok {
				return float32(sum)/64 + extra
			}
		}
		for i := 0; i < len(word); i++ {
			r := rune(word[i])
			sum += int64(m.GlyphAdvanceFixed(sizePx, r, slot))
			if hasKern && prev != 0 {
				sum += int64(km.PairAdvanceFixed(sizePx, prev, r, slot))
			}
			prev = r
		}
		return float32(sum)/64 + extra
	}
	wordRunes := []rune(word)
	for i, r := range wordRunes {
		runeSlot := slot
		if i+1 < len(wordRunes) {
			runeSlot = slot.WithEmojiPresentation(r, wordRunes[i+1])
		} else {
			runeSlot = slot.WithEmojiPresentation(r, 0)
		}
		sum += int64(m.GlyphAdvanceFixed(int32(fontSize), r, runeSlot))
		if hasKern && prev != 0 {
			sum += int64(km.PairAdvanceFixed(int32(fontSize), prev, r, slot))
		}
		prev = r
	}
	return float32(sum)/64 + extra
}

func hasASCIIWhitespace(text string) bool {
	for i := 0; i < len(text); i++ {
		if b := text[i]; b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == 0x0b || b == 0x0c {
			return true
		}
	}
	return false
}

func splitCollapsedWords(text string) []string {
	nword, inWord := 0, false
	for i := 0; i < len(text); i++ {
		if b := text[i]; b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == 0x0b || b == 0x0c {
			inWord = false
		} else if !inWord {
			inWord = true
			nword++
		}
	}
	out := make([]string, 0, 2*nword+1)
	start := -1
	spaced := false
	for i, r := range text {
		if isBreakSpace(r) {
			if start >= 0 {
				out = append(out, text[start:i])
				start = -1
			}
			if !spaced {
				out = append(out, " ")
				spaced = true
			}
		} else {
			if start < 0 {
				start = i
			}
			spaced = false
		}
	}
	if start >= 0 {
		out = append(out, text[start:])
	}
	return out
}

func isBreakSpace(r rune) bool {
	return unicode.IsSpace(r) && r != '\u00a0'
}

func splitWords(text string) []string {
	var words []string
	var current strings.Builder
	for _, r := range text {
		if r == '\n' {
			if current.Len() > 0 {
				words = append(words, current.String())
				current.Reset()
			}
			words = append(words, "\n")
		} else if isBreakSpace(r) {
			if current.Len() > 0 {
				words = append(words, current.String())
				current.Reset()
			}
			words = append(words, string(r))
		} else {
			current.WriteRune(r)
		}
	}
	if current.Len() > 0 {
		words = append(words, current.String())
	}
	return words
}

func shouldCollapseWhitespace(obj *Object) bool {
	if obj.Style == nil {
		return true
	}
	switch obj.Style.WhiteSpace {
	case style.WhiteSpacePre, style.WhiteSpacePrewrite:
		return false
	}
	return true
}

func isSpaceWord(s string) bool {
	for _, r := range s {
		if !isBreakSpace(r) {
			return false
		}
	}
	return len(s) > 0
}

func collapseWhitespace(s string) string {
	clean := true
	prevSpace := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 {
			clean = false
			break
		}
		if c == ' ' {
			if prevSpace {
				clean = false
				break
			}
			prevSpace = true
		} else if c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f' {
			clean = false
			break
		} else {
			prevSpace = false
		}
	}
	if clean {
		return s
	}
	var out strings.Builder
	out.Grow(len(s))
	prevSpace = false
	for _, r := range s {
		if isBreakSpace(r) {
			if !prevSpace {
				out.WriteByte(' ')
				prevSpace = true
			}
		} else {
			out.WriteRune(r)
			prevSpace = false
		}
	}
	return out.String()
}

func collapseWhitespacePreserveNewlines(s string) string {
	var out strings.Builder
	prevSpace := true
	for _, r := range s {
		if r == '\n' {
			out.WriteRune('\n')
			prevSpace = true
		} else if isBreakSpace(r) {
			if !prevSpace {
				out.WriteRune(' ')
				prevSpace = true
			}
		} else {
			out.WriteRune(r)
			prevSpace = false
		}
	}
	return strings.TrimRight(out.String(), " \t")
}

func isRubyAnnotation(obj *Object, a *Arena) bool {
	for curr := obj; curr != nil; {
		if curr.Node != nil {
			if curr.Node.DataAtom == dom.AtomRt {
				return true
			}
			if curr.Node.Parent != nil && curr.Node.Parent.DataAtom == dom.AtomRt {
				return true
			}
		}
		if curr.Parent == 0 {
			break
		}
		curr = a.Get(curr.Parent)
	}
	return false
}

func applyTextTransform(text string, transform string) string {
	if text == "" || transform == "" || transform == "none" {
		return text
	}
	switch transform {
	case "uppercase":
		return strings.ToUpper(text)
	case "lowercase":
		return strings.ToLower(text)
	case "capitalize":
		return strings.Title(text)
	case "full-width":
		var b strings.Builder
		for _, r := range text {
			if r >= 0x21 && r <= 0x7E {
				b.WriteRune(r + 0xFEE0)
			} else if r == 0x20 {
				b.WriteRune(0x3000)
			} else {
				b.WriteRune(r)
			}
		}
		return b.String()
	case "full-size-kana":
		var b strings.Builder
		for _, r := range text {
			switch r {
			case 'ぁ':
				b.WriteRune('あ')
			case 'ぃ':
				b.WriteRune('い')
			case 'ぅ':
				b.WriteRune('う')
			case 'ぇ':
				b.WriteRune('え')
			case 'ぉ':
				b.WriteRune('お')
			case 'っ':
				b.WriteRune('つ')
			case 'ゃ':
				b.WriteRune('や')
			case 'ゅ':
				b.WriteRune('ゆ')
			case 'ょ':
				b.WriteRune('よ')
			case 'ァ':
				b.WriteRune('ア')
			case 'ィ':
				b.WriteRune('イ')
			case 'ゥ':
				b.WriteRune('ウ')
			case 'ェ':
				b.WriteRune('エ')
			case 'ォ':
				b.WriteRune('オ')
			case 'ッ':
				b.WriteRune('ツ')
			case 'ャ':
				b.WriteRune('ヤ')
			case 'ュ':
				b.WriteRune('ユ')
			case 'ョ':
				b.WriteRune('ヨ')
			default:
				b.WriteRune(r)
			}
		}
		return b.String()
	default:
		return text
	}
}

func applyFirstLineRuns(a *Arena, line *lineBox, flStyle, containerStyle *style.ComputedStyle) {
	if line == nil || flStyle == nil {
		return
	}
	for i := range line.runs {
		run := &line.runs[i]
		if run.atomic {
			continue
		}
		runObj := a.Get(run.obj)
		base := runObj.Style
		if base == nil {
			base = containerStyle
		}
		runObj.Style = style.FirstLinePaint(base, flStyle)
	}
}
