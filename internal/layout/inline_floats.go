package layout

import (
	"math"
	"strconv"
	"strings"
	"sync"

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
