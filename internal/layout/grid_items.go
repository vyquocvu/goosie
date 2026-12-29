package layout

import (
	"sort"

	"github.com/vyquocvu/goosie/internal/style"
)

func shiftBlockKids(a *Arena, id ObjectID, dx, dy float32) {
	obj := a.Get(id)
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if isBlock(k) && !atomicInlineLevel(k.Style) {
			shiftSubtree(a, kid, dx, dy)
		}
	}
}

func collectGridItems(a *Arena, id ObjectID, contentX, contentY float32, container *style.ComputedStyle, areas map[string]gridArea, colLines, rowLines map[string][]int, nCols, nRows int) []gridItem {
	colLines = mergeGridAreaLines(colLines, areas, false)
	rowLines = mergeGridAreaLines(rowLines, areas, true)
	obj := a.Get(id)
	var out []gridItem
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone {
			continue
		}
		if k.Node != nil && !k.Node.Element() {
			if k.Node.Text() {
				k.SetTextContent("")
			}
			continue
		}
		if isCollapsedFlexText(k) || anonymousOnlyWhitespace(a, kid) {
			continue
		}
		if isOutOfFlow(k.Style) {
			k.StaticX = contentX
			k.StaticY = contentY
			k.flags |= flagOutOfFlow
			continue
		}
		justify := normalizeAxis(k.Style.JustifyItems)
		if justify == "" {
			justify = normalizeAxis(container.JustifyItems)
		}
		align := normalizeAxis(k.Style.AlignSelf)
		if align == "" {
			raw := flexAlignName(k.Style, container.AlignItems)
			if flexBaselineKind(raw) != flexBaselineNone {
				align = raw
			} else {
				align = normalizeAxis(container.AlignItems)
			}
		}
		p := gridItem{
			id:      kid,
			name:    k.Style.GridArea,
			colSpan: k.Style.GridColumnSpan,
			rowSpan: k.Style.GridRowSpan,
			mLeft:   flexMarginLeft(a, k.Style, obj.W),
			mRight:  flexMarginRight(a, k.Style, obj.W),
			mTop:    flexMarginTop(a, k.Style, obj.W),
			mBottom: flexMarginBottom(a, k.Style, obj.W),
			justify: justify,
			align:   align,
		}
		if p.colSpan < 1 {
			p.colSpan = 1
		}
		if p.rowSpan < 1 {
			p.rowSpan = 1
		}
		if ar, ok := areas[p.name]; ok {
			p.col, p.row = ar.col, ar.row
			p.colSpan, p.rowSpan = ar.colSpan, ar.rowSpan
			p.fixedPos = true
		}
		if st, sp, ok := resolveGridPlacement(k.Style.GridColumn, colLines, nCols); ok {
			p.col, p.colSpan, p.fixedPos = st, sp, true
		} else if sp > 0 {
			p.colSpan = sp
		}
		if st, sp, ok := resolveGridPlacement(k.Style.GridRow, rowLines, nRows); ok {
			p.row, p.rowSpan, p.fixedPos = st, sp, true
		} else if sp > 0 {
			p.rowSpan = sp
		}
		out = append(out, p)
	}
	return out
}

func autoPlaceGridItems(items []gridItem, k int) int {
	return autoPlaceGridItemsFlow(items, k, false)
}

func autoPlaceGridItemsColumn(items []gridItem, k int) (maxCol, maxRow int) {
	maxCol = autoPlaceGridItemsFlow(items, k, true)
	maxRow = 0
	for _, p := range items {
		if end := p.row + p.rowSpan; end > maxRow {
			maxRow = end
		}
	}
	return maxCol, maxRow - 1
}

func autoPlaceGridItemsFlow(items []gridItem, k int, column bool) int {
	if k < 1 {
		k = 1
	}
	if column {
		for i := range items {
			if items[i].rowSpan > k {
				k = items[i].rowSpan
			}
		}
	}

	type iv struct{ s, e int }
	occupied := make([][]iv, 4096)

	fits := func(r, c, span int) bool {
		if r < 0 || r >= len(occupied) || c+span > k {
			return false
		}
		for _, iv := range occupied[r] {
			if c < iv.e && iv.s < c+span {
				return false
			}
		}
		return true
	}

	mark := func(r, c, span int) {
		if r < 0 || r >= len(occupied) {
			return
		}
		newIV := iv{c, c + span}
		var merged, result []iv
		skipped := false

		for _, existing := range occupied[r] {
			if merged == nil {
				if existing.s <= newIV.e && newIV.s < existing.e {
					skipped = true
					if existing.s < newIV.s {
						newIV.s = existing.s
					}
					if existing.e > newIV.e {
						newIV.e = existing.e
					}
				} else {
					merged = append(merged, existing)
				}
			} else {
				result = append(result, existing)
			}
		}

		if skipped {
			result = append(result, merged...)
			result = append(result, newIV)
			sort.Slice(result, func(i, j int) bool { return result[i].s < result[j].s })
			occupied[r] = result
		} else {
			occupied[r] = append(occupied[r], newIV)
		}
	}

	spanOf := func(p *gridItem) int {
		if column {
			return p.rowSpan
		}
		return p.colSpan
	}
	place := func(p *gridItem, line, pos int) {
		if column {
			p.col, p.row = line, pos
		} else {
			p.row, p.col = line, pos
		}
	}
	lineOf := func(p *gridItem) (line, pos int) {
		if column {
			return p.col, p.row
		}
		return p.row, p.col
	}

	for i := range items {
		span := spanOf(&items[i])
		if span > k {
			if column {
				items[i].rowSpan = k
			} else {
				items[i].colSpan = k
			}
			span = k
		}
		if items[i].fixedPos {
			line, pos := lineOf(&items[i])
			mark(line, pos, span)
		}
	}

	cursor := 0
	for i := range items {
		p := &items[i]
		if p.fixedPos {
			continue
		}
		span := spanOf(p)

		placed := false
		for cursor < 4096 && !placed {
			for pos := 0; pos <= k-span; pos++ {
				if fits(cursor, pos, span) {
					place(p, cursor, pos)
					line, at := lineOf(p)
					mark(line, at, span)
					placed = true
					break
				}
			}
			if !placed {
				cursor++
			}
		}
	}

	lowest := 0
	for _, p := range items {
		end := p.row + p.rowSpan
		if column {
			end = p.col + p.colSpan
		}
		if end > lowest {
			lowest = end
		}
	}
	return lowest - 1
}
