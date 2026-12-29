package layout

import "github.com/vyquocvu/goosie/internal/style"

func shareIBSplitFirstChunk(a *Arena, parent *Object, kid ObjectID, topMargin float32) {
	if parent.PrevSibling == 0 || parent.FirstKid != kid {
		return
	}
	prev := a.Get(parent.PrevSibling)
	chunk := a.Get(kid)
	if prev == nil || chunk == nil || prev.flags&flagAnonymous == 0 || chunk.flags&flagAnonymous == 0 {
		return
	}
	ph := prev.BorderH()
	if ph <= 0 || chunk.BorderH() <= 0 {
		return
	}
	if d := chunk.BorderH() - ph; d > 0.5 || d < -0.5 {
		return
	}
	if d := (chunk.Y - topMargin) - (prev.Y + ph); d > 0.5 || d < -0.5 {
		return
	}
	px0, _, px1, _, pok := inlineFragmentBounds(a, parent.PrevSibling)
	cx0, _, cx1, _, cok := inlineFragmentBounds(a, kid)
	if !pok || !cok {
		return
	}
	spaceW := ibSplitSpaceW(a, parent.PrevSibling, kid)
	dx := float32(0)
	if parent.Style != nil && parent.Style.Direction == "rtl" {
		dx = (px0 - spaceW) - cx1
	} else {
		dx = (px1 + spaceW) - cx0
	}
	shiftSubtree(a, kid, dx, prev.Y-chunk.Y)
}

func ibSplitSpaceW(a *Arena, prevID, kidID ObjectID) float32 {
	if !edgeTextSpace(a, prevID, true) && !edgeTextSpace(a, kidID, false) {
		return 0
	}
	st := a.Get(prevID).Style
	if st == nil {
		st = a.Get(kidID).Style
	}
	if st == nil {
		return 0
	}
	return measureWord(" ", st.FontSize, a.Metrics, st.FontSlot(), st.LetterSpacing)
}

func edgeTextSpace(a *Arena, id ObjectID, last bool) bool {
	var found *Object
	var walk func(ObjectID)
	walk = func(pid ObjectID) {
		for c := a.Get(pid).FirstKid; c != 0; c = a.Get(c).NextSibling {
			co := a.Get(c)
			if co.Node != nil && co.Node.Text() {
				if last || found == nil {
					found = co
				}
				continue
			}
			walk(c)
		}
	}
	walk(id)
	if found == nil || found.Node == nil {
		return false
	}
	s := found.TextContent()
	if s == "" {
		return false
	}
	b := s[0]
	if last {
		b = s[len(s)-1]
	}
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func imposedHeightAffectsContent(a *Arena, id ObjectID) bool {
	obj := a.Get(id)
	if obj == nil || obj.Style == nil {
		return false
	}
	switch obj.Style.Display {
	case style.DisplayFlex, style.DisplayInlineFlex:
		return flexMainIsColumn(obj.Style)
	case style.DisplayGrid, style.DisplayInlineGrid:
		return true
	}
	return false
}

func hasStretchHeightDependency(a *Arena, id ObjectID) bool {
	obj := a.Get(id)
	if obj == nil || obj.Style == nil {
		return false
	}
	s := obj.Style
	depending := func(val float32, calc style.DeferredLength) bool {
		return isPctLength(val) || calc.FuncHasPercent()
	}
	if s.HeightStretch || depending(s.Height, s.HeightCalc) ||
		depending(s.MinHeight, s.MinHeightCalc) ||
		depending(s.MaxHeight, s.MaxHeightCalc) ||
		s.MarginTop == style.MarginAuto || s.MarginBottom == style.MarginAuto {
		return true
	}
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		ko := a.Get(kid)
		if ko == nil || ko.Style == nil || ko.Style.Display == style.DisplayNone {
			continue
		}
		ks := ko.Style
		if ks.HeightStretch || depending(ks.Height, ks.HeightCalc) ||
			depending(ks.MinHeight, ks.MinHeightCalc) ||
			depending(ks.MaxHeight, ks.MaxHeightCalc) {
			return true
		}
		if (ks.Display == style.DisplayFlex || ks.Display == style.DisplayInlineFlex ||
			ks.Display == style.DisplayGrid || ks.Display == style.DisplayInlineGrid) &&
			hasStretchHeightDependency(a, kid) {
			return true
		}
	}
	return false
}

func hasBlockChild(a *Arena, id ObjectID) bool {
	for kid := a.Get(id).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		if k := a.Get(kid); isBlock(k) {
			return true
		}
	}
	return false
}

func clearInlineLaidOut(a *Arena, id ObjectID) {
	obj := a.Get(id)
	obj.flags &^= flagInlineLaidOut
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style != nil && ((k.Node != nil && k.Node.Text()) || k.Style.Display.IsInlineContainer()) {
			k.X, k.Y, k.W, k.H = 0, 0, 0, 0
		}
		clearInlineLaidOut(a, kid)
	}
}

func reflowInlineWords(a *Arena, id ObjectID, finalW, baseX, baseY float32) (float32, bool) {
	if finalW <= 0 || flexWritingVertical(a.Get(id).Style) {
		return 0, false
	}
	var words []*Object
	supported := true
	var walk func(ObjectID)
	walk = func(cid ObjectID) {
		for kid := a.Get(cid).FirstKid; kid != 0 && supported; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone {
				continue
			}
			if k.Node != nil && k.Node.Text() {
				switch k.Style.WhiteSpace {
				case style.WhiteSpaceNowrap, style.WhiteSpacePre, style.WhiteSpacePrewrite, style.WhiteSpacePreline:
					supported = false
					return
				}
				words = append(words, k)
				continue
			}
			if isBlock(k) {
				supported = false
				return
			}
			walk(kid)
		}
	}
	walk(id)
	if !supported || len(words) == 0 {
		return 0, false
	}
	type reLine struct {
		from, to int
		h        float32
	}
	var lines []reLine
	cur := reLine{from: 0}
	x := float32(0)
	for i, wd := range words {
		if wd.W <= 0 {
			continue
		}
		leadingSpace := x == 0 && isSpaceWord(wd.TextContent())
		if x > 0 && x+wd.W > finalW {
			cur.to = i
			lines = append(lines, cur)
			cur = reLine{from: i}
			x = 0
			leadingSpace = isSpaceWord(wd.TextContent())
		}
		lh, _ := runHeights(a.Metrics, wd.Style.FontSize, wd.Style.FontSlot(), wd.Style.LineHeight)
		if lh > cur.h {
			cur.h = lh
		}
		if !leadingSpace {
			x += wd.W
		}
	}
	cur.to = len(words)
	lines = append(lines, cur)

	y := baseY
	total := float32(0)
	for _, ln := range lines {
		xx := baseX
		for _, wd := range words[ln.from:ln.to] {
			wd.X = xx
			wd.Y = y + (ln.h-wd.H)/2
			if !(xx == baseX && isSpaceWord(wd.TextContent())) {
				xx += wd.W
			}
		}
		y += ln.h
		total += ln.h
	}
	return total, true
}

func shiftInlineContent(a *Arena, id ObjectID, dx, dy float32) {
	if dx == 0 && dy == 0 {
		return
	}
	obj := a.Get(id)
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if isBlock(k) && !atomicInlineLevel(k.Style) {
			shiftInlineContent(a, kid, dx, dy)
			continue
		}
		k.X += dx
		k.Y += dy
		shiftInlineContent(a, kid, dx, dy)
	}
}
