package layout

import "github.com/vyquocvu/goosie/internal/style"

// This path handles balanced columns of whole, full-width cards. Mixed text,
// fragmented blocks, out-of-flow siblings and explicit heights use normal flow.
func multicolCards(a *Arena, parent *Object, h float32) []ObjectID {
	s := parent.Style
	if s == nil || s.ColumnCount < 2 || s.ColumnCount > 32 || h >= 0 ||
		s.Display != style.DisplayBlock || s.Direction == "rtl" ||
		(s.WritingMode != "" && s.WritingMode != "horizontal-tb") {
		return nil
	}
	var ids []ObjectID
	for id := parent.FirstKid; id != 0; id = a.Get(id).NextSibling {
		k := a.Get(id)
		st := k.Style
		if st == nil || st.Display == style.DisplayNone || isWhitespaceText(k) {
			continue
		}
		isCard := st.BreakInsideAvoid && st.Display == style.DisplayInlineBlock && isPctLength(st.Width) && resolvePct(st.Width, 100) == 100
		isBlock := st.Display == style.DisplayBlock
		if k.Node == nil || !k.Node.Element() || (!isCard && !isBlock) ||
			st.Position != style.PositionStatic || st.Float != style.FloatNone {
			return nil
		}
		ids = append(ids, id)
	}
	return ids
}

func multicolLineContext(a *Arena, id ObjectID) (float32, float32, float32, float32) {
	for p := id; p != 0; p = a.Get(p).Parent {
		o := a.Get(p)
		if o == nil || o.Style == nil {
			continue
		}
		s := o.Style
		if s.ColumnCount < 2 || s.ColumnCount > 32 || flexWritingVertical(s) {
			continue
		}
		if definiteH(a, p) < 0 || o.H <= 0 || o.W <= 0 {
			continue
		}
		step := multicolColumnWidth(a, s, o.W) + multicolGap(a, s, o.W)
		if step <= 0 {
			continue
		}
		sign := float32(1)
		if s.Direction == "rtl" {
			sign = -1
		}
		return o.Y + o.BorderTop + o.PaddingTop, o.H, step, sign
	}
	return 0, 0, 0, 1
}

func multicolGap(a *Arena, st *style.ComputedStyle, w float32) float32 {
	if st.ColumnGapNormal {
		return st.FontSize
	}
	return resolveGap(a, st.ColumnGap, w, true)
}

func multicolColumnWidth(a *Arena, st *style.ComputedStyle, w float32) float32 {
	return (w - float32(st.ColumnCount-1)*multicolGap(a, st, w)) / float32(st.ColumnCount)
}

func layoutMulticolCards(a *Arena, id ObjectID, ids []ObjectID, x, y, w float32) float32 {
	st := a.Get(id).Style
	cw, gap := multicolColumnWidth(a, st, w), multicolGap(a, st, w)
	if cw < 0 {
		cw = 0
	}
	heights := make([]float64, len(ids))
	var lo, hi float64
	for i, kid := range ids {
		k := a.Get(kid)
		resolveBoxSizes(a, k, cw, -1)
		k = a.Get(kid)
		k.X, k.Y = x+k.MarginLeft, y+k.MarginTop
		blockInto(a, kid, cw)
		inlineInto(a, kid)
		k = a.Get(kid)
		heights[i] = float64(max(0, k.MarginTop+k.BorderH()+k.MarginBottom))
		hi += heights[i]
		lo = max(lo, heights[i])
	}

	// Find the smallest possible tallest column without moving cards out of
	// document order. Greedy prefix cuts minimize the number of columns for a
	// proposed height because all outer advances are nonnegative.
	for j := 0; j < 32 && hi-lo > 0.00001; j++ {
		mid := (hi + lo) / 2
		var height float64
		columns := 1
		for _, v := range heights {
			if height+v > mid {
				columns++
				height = 0
			}
			height += v
		}
		if columns > st.ColumnCount {
			lo = mid
		} else {
			hi = mid
		}
	}

	col := 0
	var cursor, tallest float64
	for i, kid := range ids {
		if col+1 < st.ColumnCount && cursor+heights[i] > hi {
			col++
			cursor = 0
		}
		k := a.Get(kid)
		shiftMulticolCard(a, kid, x+float32(col)*(cw+gap)+k.MarginLeft-k.X, y+float32(cursor)+k.MarginTop-k.Y)
		cursor += heights[i]
		tallest = max(tallest, cursor)
	}
	a.Get(id).flags |= flagInlineLaidOut
	return float32(tallest)
}

// Translate both box geometry and metadata used by later paint and positioning.
func shiftMulticolCard(a *Arena, id ObjectID, dx, dy float32) {
	if dx == 0 && dy == 0 {
		return
	}
	obj := a.Get(id)
	if obj.Style != nil && obj.Style.Position == style.PositionFixed {
		return
	}
	obj.X += dx
	obj.Y += dy
	if obj.flags&flagOutOfFlow != 0 {
		obj.StaticX += dx
		obj.StaticY += dy
	}
	for i, r := range obj.InlineFragments {
		obj.InlineFragments[i] = r.Translate(dx, dy)
	}
	for line, r := range a.inlineFragLines[id] {
		a.inlineFragLines[id][line] = r.Translate(dx, dy)
	}
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		shiftMulticolCard(a, kid, dx, dy)
	}
}
