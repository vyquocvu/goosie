package layout

import (
	"sort"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/style"
)

type gridTrack struct {
	min         float32
	max         float32
	fr          float32
	content     bool
	fill        bool
	autoRepeat  bool
	fit         bool
	stretchAuto bool
}

type gridArea struct {
	col, row         int
	colSpan, rowSpan int
}

type gridItem struct {
	id       ObjectID
	name     string
	col      int
	row      int
	colSpan  int
	rowSpan  int
	fixedPos bool

	mLeft, mRight, mTop, mBottom float32
	justify                      string
	align                        string

	borderW  float32
	borderH  float32
	measured bool
	srcX     float32
	contentW float32
}

func layoutGrid(a *Arena, id ObjectID, containingW float32) float32 {
	obj := a.Get(id)
	contentX := obj.X + obj.BorderLeft + obj.PaddingLeft
	contentY := obj.Y + obj.BorderTop + obj.PaddingTop
	contentW := obj.W
	if contentW <= 0 {
		contentW = containingW - obj.BorderLeft - obj.PaddingLeft - obj.PaddingRight - obj.BorderRight
	}
	if contentW < 0 {
		contentW = 0
	}
	container := obj.Style
	gapX, gapY := container.ColumnGap, container.RowGap
	contentH := float32(0)
	if definiteH(a, id) >= 0 {
		contentH = obj.H
	} else if container.MinHeight > 0 {
		minCH := container.MinHeight
		if container.BoxSizing == style.BoxSizingBorderBox {
			minCH -= obj.BorderTop + obj.PaddingTop + obj.PaddingBottom + obj.BorderBottom
		}
		if minCH > 0 {
			contentH = minCH
		}
	}

	areaRows, areaCols, areas := parseGridAreas(container.GridTemplateAreas)
	autoColSpecs := parseGridTracks(container.GridAutoColumns, container.FontSize, contentW, a.ViewportW, a.ViewportH)
	autoRowSpecs := parseGridTracks(container.GridAutoRows, container.FontSize, contentH, a.ViewportW, a.ViewportH)
	var cols []gridTrack
	var colLines map[string][]int
	var rowSpecs []gridTrack
	var rowLines map[string][]int

	if isSubgrid(container.GridTemplateColumns) {
		pGridID := findParentGrid(a, id)
		if pGridID != 0 {
			pObj := a.Get(pGridID)
			subStart := a.Get(id).GridCol
			subSpan := a.Get(id).GridColSpan
			if subSpan < 1 {
				subSpan = 1
			}
			parentCols := pObj.GridCols
			if len(parentCols) == 0 && pObj.Style != nil && pObj.Style.GridTemplateColumns != "" && !isSubgrid(pObj.Style.GridTemplateColumns) {
				pColTracks, _ := parseGridTracksAndLines(pObj.Style.GridTemplateColumns, pObj.Style.FontSize, contentW, a.ViewportW, a.ViewportH)
				for _, tc := range pColTracks {
					w := tc.max
					if w <= 0 {
						w = tc.min
					}
					parentCols = append(parentCols, w)
				}
			}
			if subStart < len(parentCols) {
				end := subStart + subSpan
				if end > len(parentCols) {
					end = len(parentCols)
				}
				for _, w := range parentCols[subStart:end] {
					cols = append(cols, gridTrack{min: w, max: w})
				}
			}
			if container.ColumnGap == 0 && pObj.Style != nil {
				gapX = pObj.Style.ColumnGap
			}
			colLines = parseSubgridLines(container.GridTemplateColumns)
		}
	}
	if len(cols) == 0 && !isSubgrid(container.GridTemplateColumns) {
		cols, colLines = parseGridTracksAndLines(container.GridTemplateColumns, container.FontSize, contentW, a.ViewportW, a.ViewportH)
	}

	if isSubgrid(container.GridTemplateRows) {
		pGridID := findParentGrid(a, id)
		if pGridID != 0 {
			pObj := a.Get(pGridID)
			subStart := a.Get(id).GridRow
			subSpan := a.Get(id).GridRowSpan
			if subSpan < 1 {
				subSpan = 1
			}
			parentRows := pObj.GridRows
			if len(parentRows) == 0 && pObj.Style != nil && pObj.Style.GridTemplateRows != "" && !isSubgrid(pObj.Style.GridTemplateRows) {
				pRowTracks, _ := parseGridTracksAndLines(pObj.Style.GridTemplateRows, pObj.Style.FontSize, contentH, a.ViewportW, a.ViewportH)
				for _, tr := range pRowTracks {
					h := tr.max
					if h <= 0 {
						h = tr.min
					}
					parentRows = append(parentRows, h)
				}
			}
			if subStart < len(parentRows) {
				end := subStart + subSpan
				if end > len(parentRows) {
					end = len(parentRows)
				}
				for _, h := range parentRows[subStart:end] {
					rowSpecs = append(rowSpecs, gridTrack{min: h, max: h})
				}
			}
			if container.RowGap == 0 && pObj.Style != nil {
				gapY = pObj.Style.RowGap
			}
			rowLines = parseSubgridLines(container.GridTemplateRows)
		}
	}
	if len(rowSpecs) == 0 && !isSubgrid(container.GridTemplateRows) {
		rowSpecs, rowLines = parseGridTracksAndLines(container.GridTemplateRows, container.FontSize, contentH, a.ViewportW, a.ViewportH)
	}

	explicitCols := len(cols)
	explicitRows := len(rowSpecs)
	switch {
	case len(cols) == 0:
		cols = implicitTracks(autoColSpecs, max(areaCols, 1))
	case areaCols > len(cols):
		for i := len(cols); i < areaCols; i++ {
			cols = append(cols, implicitTrack(autoColSpecs, i-explicitCols))
		}
	}
	fit := false
	for _, t := range cols {
		if t.autoRepeat && t.fit {
			fit = true
		}
	}
	cols = expandAutoTracks(cols, contentW, gapX)

	items := collectGridItems(a, id, contentX, contentY, container, areas, colLines, rowLines, len(cols), len(rowSpecs))
	if len(items) == 0 {
		return 0
	}
	maxRow := 0
	if gridColumnFlow(container.GridAutoFlow) {
		maxCol, lastRow := autoPlaceGridItemsColumn(items, max(len(rowSpecs), 1))
		for i := len(cols); i <= maxCol; i++ {
			cols = append(cols, implicitTrack(autoColSpecs, i-explicitCols))
		}
		maxRow = lastRow
	} else {
		maxRow = autoPlaceGridItems(items, len(cols))
	}
	if fit {
		used := 0
		for _, p := range items {
			if end := p.col + p.colSpan; end > used {
				used = end
			}
		}
		if used > 0 && used < len(cols) {
			cols = cols[:used]
		}
	}

	colW := make([]float32, len(cols))
	sizeGridTracks(cols, colW, contentW, gapX, normalizeAxis(container.JustifyContent) == "",
		measureAutoCols(a, items, cols))
	a.Get(id).GridCols = colW
	colLead, colGap := axisPacking(container.JustifyContent, contentW, gapX, len(cols), colW)
	xs := make([]float32, len(cols))
	for i := range colW {
		if i == 0 {
			xs[i] = contentX + colLead
		} else {
			xs[i] = xs[i-1] + colW[i-1] + colGap
		}
	}

	initRows := make([]float32, len(rowSpecs))
	for r, tr := range rowSpecs {
		if tr.min > 0 {
			initRows[r] = tr.min
		}
	}
	rowH := make([]float32, len(rowSpecs))
	copy(rowH, initRows)
	sizeGridTracks(rowSpecs, rowH, contentH, gapY, normalizeAxis(container.AlignContent) == "", nil)
	a.Get(id).GridRows = rowH

	for i := range items {
		p := &items[i]
		last := p.col + p.colSpan - 1
		if last >= len(xs) {
			last = len(xs) - 1
		}
		colRect := xs[last] + colW[last] - xs[p.col]
		it := a.Get(p.id)
		it.GridCol = p.col
		it.GridRow = p.row
		it.GridColSpan = p.colSpan
		it.GridRowSpan = p.rowSpan
		it.X = xs[p.col]
		it.Y = contentY
		if p.justify != "" && it.Style.Width < 0 {
			blockIntoMeasureHV(a, p.id, maxFlexMeasureWidth, pctBase(a, colRect), pctBaseV(a, contentH))
			it = a.Get(p.id)
			inlineInto(a, p.id)
			it = a.Get(p.id)
			if srcX, right, ok := inlineExtent(a, p.id); ok {
				p.srcX, p.contentW = srcX, right-srcX
			}
			it.W = p.contentW
			p.measured = true
		} else {
			blockInto(a, p.id, colRect)
			it = a.Get(p.id)
			inlineInto(a, p.id)
			it = a.Get(p.id)
		}
		p.borderW = it.W + it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight
		p.borderH = it.BorderH()
	}

	nRows := len(rowSpecs)
	if maxRow+1 > nRows {
		nRows = maxRow + 1
	}
	if areaRows > nRows {
		nRows = areaRows
	}
	if nRows < 1 {
		nRows = 1
	}
	for len(rowSpecs) < nRows {
		tr := implicitTrack(autoRowSpecs, len(rowSpecs)-explicitRows)
		rowSpecs = append(rowSpecs, tr)
		h := float32(0)
		if tr.min > 0 {
			h = tr.min
		}
		rowH = append(rowH, h)
	}
	for i := range items {
		p := &items[i]
		if p.rowSpan != 1 || p.row >= nRows {
			continue
		}
		if tr := rowSpecs[p.row]; tr.fr <= 0 && tr.min >= 0 {
			continue
		}
		if h := p.borderH + p.mTop + p.mBottom; h > rowH[p.row] {
			rowH[p.row] = h
		}
	}
	for i := range items {
		p := &items[i]
		if p.rowSpan < 2 || p.row >= nRows {
			continue
		}
		span := p.rowSpan
		if p.row+span > nRows {
			span = nRows - p.row
		}
		deficit := p.borderH + p.mTop + p.mBottom - trackSize(rowH, p.row, span, gapY)
		if deficit <= 0 {
			continue
		}
		for r := p.row + span - 1; r >= p.row; r-- {
			if rowSpecs[r].min < 0 {
				rowH[r] += deficit
				break
			}
		}
	}

	if contentH > trackSize(rowH, 0, nRows, gapY) && normalizeAxis(container.AlignContent) == "" {
		auto := 0
		for _, tr := range rowSpecs[:nRows] {
			if tr.min < 0 {
				auto++
			}
		}
		if auto > 0 {
			share := (contentH - trackSize(rowH, 0, nRows, gapY)) / float32(auto)
			for i := range rowH {
				if rowSpecs[i].min < 0 {
					rowH[i] += share
				}
			}
		}
	}
	rowLead, rowGap := axisPacking(container.AlignContent, contentH, gapY, nRows, rowH)
	ys := make([]float32, nRows)
	for i := range rowH {
		if i == 0 {
			ys[i] = contentY + rowLead
		} else {
			ys[i] = ys[i-1] + rowH[i-1] + rowGap
		}
	}
	a.Get(id).GridRows = rowH

	rowFirstAscent := make([]float32, nRows)
	rowLastDescent := make([]float32, nRows)
	for i := range items {
		p := &items[i]
		if p.rowSpan != 1 || p.row < 0 || p.row >= nRows {
			continue
		}
		switch flexBaselineKind(p.align) {
		case flexBaselineFirst:
			if off, ok := objectBaseline(a, p.id, false); ok && off > rowFirstAscent[p.row] {
				rowFirstAscent[p.row] = off
			}
		case flexBaselineLast:
			if off, ok := objectBaseline(a, p.id, true); ok {
				if d := p.borderH - off; d > rowLastDescent[p.row] {
					rowLastDescent[p.row] = d
				}
			}
		}
	}

	maxBottom := float32(0)
	for i := range items {
		p := &items[i]
		colLast := minIdx(p.col+p.colSpan-1, len(xs)-1)
		rowLast := minIdx(p.row+p.rowSpan-1, nRows-1)
		colRect := xs[colLast] + colW[colLast] - xs[p.col]
		rowRect := ys[rowLast] + rowH[rowLast] - ys[p.row]
		it := a.Get(p.id)

		colFree := colRect - p.borderW - p.mLeft - p.mRight
		finalX := xs[p.col] + p.mLeft
		switch {
		case it.Style.MarginLeftAuto && it.Style.MarginRightAuto:
			finalX = xs[p.col] + p.mLeft + colFree/2
		case it.Style.MarginLeftAuto:
			finalX = xs[p.col] + p.mLeft + colFree
		case it.Style.MarginRightAuto:
			finalX = xs[p.col] + p.mLeft
		default:
			switch p.justify {
			case "center":
				finalX = xs[p.col] + p.mLeft + colFree/2
			case "flex-end":
				finalX = xs[p.col] + colRect - p.borderW - p.mRight
			}
		}
		if p.align == "" && it.Style.Height < 0 {
			inner := rowRect - p.mTop - p.mBottom -
				(it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom)
			if inner < 0 {
				inner = 0
			}
			changed := it.H != inner || it.DefiniteH != inner
			it.DefiniteH = inner
			it.H = inner
			if changed && (imposedHeightAffectsContent(a, p.id) || hasStretchHeightDependency(a, p.id)) {
				clearInlineLaidOut(a, p.id)
				blockIntoSized(a, p.id, it.W)
				if !blockifiesChildren(a.Get(p.id).Style) {
					inlineInto(a, p.id)
				}
				it = a.Get(p.id)
				it.H = inner
				it.DefiniteH = inner
			}
			p.borderH = it.BorderH()
		}
		rowFree := rowRect - p.borderH - p.mTop - p.mBottom
		finalY := ys[p.row] + p.mTop
		switch {
		case it.Style.MarginTopAuto && it.Style.MarginBottomAuto:
			finalY = ys[p.row] + p.mTop + rowFree/2
		case it.Style.MarginTopAuto:
			finalY = ys[p.row] + p.mTop + rowFree
		case it.Style.MarginBottomAuto:
			finalY = ys[p.row] + p.mTop
		default:
			switch p.align {
			case "center":
				finalY = ys[p.row] + p.mTop + rowFree/2
			case "flex-end":
				finalY = ys[p.row] + rowRect - p.borderH - p.mBottom
			default:
				switch flexBaselineKind(p.align) {
				case flexBaselineFirst:
					if off, ok := objectBaseline(a, p.id, false); ok {
						finalY = ys[p.row] + p.mTop + rowFirstAscent[p.row] - off
					}
				case flexBaselineLast:
					if off, ok := objectBaseline(a, p.id, true); ok {
						finalY = ys[p.row] + rowRect - p.mBottom - rowLastDescent[p.row] - off
					}
				}
			}
		}

		dx := finalX - it.X
		dy := finalY - it.Y
		if p.measured {
			extra := float32(0)
			if spare := it.W - p.contentW; spare > 0 {
				switch it.Style.TextAlign {
				case style.TextAlignCenter:
					extra = spare / 2
				case style.TextAlignRight:
					extra = spare
				}
			}
			shiftInlineContent(a, p.id, finalX+it.BorderLeft+it.PaddingLeft+extra-p.srcX, dy)
			shiftBlockKids(a, p.id, dx, dy)
			it = a.Get(p.id)
			it.X = finalX
			it.Y = finalY
		} else {
			shiftSubtree(a, p.id, dx, dy)
			it = a.Get(p.id)
		}
		if bottom := (it.Y - contentY) + it.BorderH() + p.mBottom; bottom > maxBottom {
			maxBottom = bottom
		}
	}
	if nRows > 0 {
		if trackBottom := ys[nRows-1] + rowH[nRows-1] - contentY; trackBottom > maxBottom {
			maxBottom = trackBottom
		}
	}
	if contentH > maxBottom {
		maxBottom = contentH
	}
	return maxBottom
}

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
				k.Node.DataContent = ""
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

func parseGridTracks(v string, fontSize, inlineSize, viewportW, viewportH float32) []gridTrack {
	tracks, _ := parseGridTracksAndLines(v, fontSize, inlineSize, viewportW, viewportH)
	return tracks
}

func parseGridTracksAndLines(v string, fontSize, inlineSize, viewportW, viewportH float32) ([]gridTrack, map[string][]int) {
	v = strings.TrimSpace(strings.ToLower(v))
	lines := map[string][]int{}
	if v == "" || v == "none" {
		return nil, lines
	}
	var out []gridTrack
	line := 1
	record := func(group string) {
		inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(group, "["), "]"))
		for _, name := range strings.Fields(inner) {
			lines[name] = append(lines[name], line)
		}
	}
	for _, tok := range splitGridTracks(v) {
		if strings.HasPrefix(tok, "[") {
			record(tok)
			continue
		}
		if !strings.HasPrefix(tok, "repeat(") {
			out = append(out, parseGridTrack(tok, fontSize, inlineSize, viewportW, viewportH))
			line++
			continue
		}
		inner := strings.TrimSuffix(strings.TrimPrefix(tok, "repeat("), ")")
		parts := splitTopLevel(inner)
		if len(parts) < 2 {
			continue
		}
		head, body := parts[0], strings.Join(parts[1:], " ")
		if head == "auto-fill" || head == "auto-fit" {
			for _, t := range parseGridTracks(body, fontSize, inlineSize, viewportW, viewportH) {
				t.autoRepeat = true
				t.fit = head == "auto-fit"
				out = append(out, t)
			}
			line += countTopTracks(body)
			continue
		}
		n, err := strconv.Atoi(head)
		if err != nil || n <= 0 {
			continue
		}
		subTracks, subLines := parseGridTracksAndLines(body, fontSize, inlineSize, viewportW, viewportH)
		for i := 0; i < n; i++ {
			for name, ls := range subLines {
				for _, l := range ls {
					lines[name] = append(lines[name], line+l-1)
				}
			}
			out = append(out, subTracks...)
			line += len(subTracks)
		}
	}
	return out, lines
}

func countTopTracks(body string) int {
	n := 0
	for _, tok := range splitGridTracks(body) {
		if strings.HasPrefix(tok, "[") {
			continue
		}
		if strings.HasPrefix(tok, "repeat(") {
			inner := strings.TrimSuffix(strings.TrimPrefix(tok, "repeat("), ")")
			parts := splitTopLevel(inner)
			if len(parts) >= 2 {
				if k, err := strconv.Atoi(parts[0]); err == nil && k > 0 {
					n += k * countTopTracks(strings.Join(parts[1:], " "))
					continue
				}
			}
		}
		n++
	}
	return n
}

func resolveGridLine(side string, lines map[string][]int, nTracks int, end bool) (int, bool) {
	side = strings.TrimSpace(side)
	if side == "" || side == "auto" {
		return 0, false
	}
	if strings.HasPrefix(side, "span") {
		return 0, false
	}
	if num, err := strconv.Atoi(side); err == nil && num != 0 {
		if num < 0 {
			num = nTracks + 2 + num
		}
		if num >= 1 {
			return num, true
		}
		return 0, false
	}
	if line, ok := namedGridLine(lines, side, end); ok {
		return line, true
	}
	suffix := "-start"
	if end {
		suffix = "-end"
	}
	return namedGridLine(lines, side+suffix, end)
}

func namedGridLine(lines map[string][]int, name string, end bool) (int, bool) {
	ls := lines[name]
	if len(ls) == 0 {
		return 0, false
	}
	if end {
		return ls[len(ls)-1], true
	}
	return ls[0], true
}

func mergeGridAreaLines(lines map[string][]int, areas map[string]gridArea, rows bool) map[string][]int {
	if len(areas) == 0 {
		return lines
	}
	merged := make(map[string][]int, len(lines)+2*len(areas))
	for name, ls := range lines {
		merged[name] = append([]int(nil), ls...)
	}
	for name, area := range areas {
		start, span := area.col, area.colSpan
		if rows {
			start, span = area.row, area.rowSpan
		}
		merged[name+"-start"] = append(merged[name+"-start"], start+1)
		merged[name+"-end"] = append(merged[name+"-end"], start+span+1)
	}
	return merged
}

func parseGridSpanValue(s string) int {
	s = strings.TrimSpace(strings.ToLower(s))
	if strings.HasPrefix(s, "span") {
		s = strings.TrimSpace(strings.TrimPrefix(s, "span"))
	}
	if n, err := strconv.Atoi(s); err == nil && n > 0 {
		return n
	}
	return 1
}

func resolveGridPlacement(raw string, lines map[string][]int, nTracks int) (start, span int, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "auto" {
		return 0, 0, false
	}
	if strings.HasPrefix(raw, "span") && !strings.Contains(raw, "/") {
		return 0, parseGridSpanValue(raw), false
	}
	if i := strings.Index(raw, "/"); i >= 0 {
		left := strings.TrimSpace(raw[:i])
		right := strings.TrimSpace(raw[i+1:])

		if strings.HasPrefix(left, "span") {
			sp := parseGridSpanValue(left)
			e, eOk := resolveGridLine(right, lines, nTracks, true)
			if !eOk {
				return 0, sp, false
			}
			s := e - sp
			if s < 1 {
				s = 1
			}
			if nTracks > 0 {
				if s > nTracks {
					return 0, 0, false
				}
				if e > nTracks+1 {
					e = nTracks + 1
				}
				sp = e - s
				if sp < 1 {
					sp = 1
				}
			}
			return s - 1, sp, true
		}

		if strings.HasPrefix(right, "span") {
			s, sOk := resolveGridLine(left, lines, nTracks, false)
			if !sOk {
				return 0, 0, false
			}
			sp := parseGridSpanValue(right)
			if nTracks > 0 {
				if s > nTracks {
					return 0, 0, false
				}
				if s+sp > nTracks+1 {
					sp = nTracks + 1 - s
					if sp < 1 {
						sp = 1
					}
				}
			}
			return s - 1, sp, true
		}

		s, sOk := resolveGridLine(left, lines, nTracks, false)
		e, eOk := resolveGridLine(right, lines, nTracks, true)
		if !sOk || !eOk || e <= s {
			return 0, 0, false
		}
		if nTracks > 0 {
			if s > nTracks {
				return 0, 0, false
			}
			if e > nTracks+1 {
				e = nTracks + 1
			}
		}
		return s - 1, e - s, true
	}
	s, sOk := resolveGridLine(raw, lines, nTracks, false)
	if !sOk {
		return 0, 0, false
	}
	if nTracks > 0 && s > nTracks {
		return 0, 0, false
	}
	return s - 1, 1, true
}

func parseGridTrack(tok string, fontSize, inlineSize, viewportW, viewportH float32) gridTrack {
	tok = strings.TrimSpace(tok)
	if strings.HasPrefix(tok, "minmax(") {
		inner := strings.TrimSuffix(strings.TrimPrefix(tok, "minmax("), ")")
		if parts := splitTopLevel(inner); len(parts) == 2 {
			lo := parseGridTrack(strings.TrimSpace(parts[0]), fontSize, inlineSize, viewportW, viewportH)
			hi := parseGridTrack(strings.TrimSpace(parts[1]), fontSize, inlineSize, viewportW, viewportH)
			t := gridTrack{min: lo.min, max: -1}
			switch {
			case hi.fr > 0:
				t.fr = hi.fr
			case hi.min >= 0:
				t.max = hi.min
				t.content = true
				t.fill = !hi.content
			case hi.stretchAuto:
				t.content = true
				t.stretchAuto = true
			}
			return t
		}
	}
	if strings.HasPrefix(tok, "fit-content(") {
		inner := strings.TrimSuffix(strings.TrimPrefix(tok, "fit-content("), ")")
		if maxLen, ok := gridLen(inner, fontSize, inlineSize, viewportW, viewportH); ok {
			return gridTrack{min: -1, max: maxLen, content: true}
		}
	}
	if tok == "auto" {
		return gridTrack{min: -1, max: -1, stretchAuto: true}
	}
	if tok == "min-content" || tok == "max-content" {
		return gridTrack{min: -1, max: -1, content: true}
	}
	if strings.HasSuffix(tok, "fr") {
		if f, err := strconv.ParseFloat(strings.TrimSuffix(tok, "fr"), 32); err == nil && f > 0 {
			return gridTrack{min: -1, max: -1, fr: float32(f)}
		}
		return gridTrack{min: -1, max: -1}
	}
	if f, ok := gridLen(tok, fontSize, inlineSize, viewportW, viewportH); ok {
		return gridTrack{min: f, max: -1}
	}
	return gridTrack{min: -1, max: -1}
}

func gridLen(s string, fontSize, inlineSize, viewportW, viewportH float32) (float32, bool) {
	return style.ResolveGridTrackLength(s, fontSize, inlineSize, viewportW, viewportH)
}

func splitGridTracks(v string) []string {
	var out []string
	depth := 0
	brackets := 0
	start := 0
	flush := func(end int) {
		if s := strings.TrimSpace(v[start:end]); s != "" {
			out = append(out, s)
		}
	}
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '[':
			brackets++
		case ']':
			if brackets > 0 {
				brackets--
			}
		case ' ', '\t', '\n', ',':
			if depth == 0 && brackets == 0 {
				flush(i)
				start = i + 1
			}
		}
	}
	flush(len(v))
	return out
}

func splitTopLevel(v string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(v[start:i]))
				start = i + 1
			}
		}
	}
	return append(out, strings.TrimSpace(v[start:]))
}

func expandAutoTracks(tracks []gridTrack, avail, gap float32) []gridTrack {
	start := -1
	end := -1
	for i, t := range tracks {
		if t.autoRepeat {
			if start < 0 {
				start = i
			}
			end = i + 1
		} else if start >= 0 {
			break
		}
	}
	if start < 0 {
		return tracks
	}
	repeatSlice := tracks[start:end]
	var groupMin float32
	for i, t := range repeatSlice {
		m := t.min
		if m <= 0 {
			m = 1
		}
		groupMin += m
		if i > 0 {
			groupMin += gap
		}
	}
	if groupMin <= 0 {
		groupMin = 1
	}
	n := int((avail + gap) / (groupMin + gap))
	if n < 1 {
		n = 1
	}
	out := make([]gridTrack, 0, len(tracks)-len(repeatSlice)+n*len(repeatSlice))
	out = append(out, tracks[:start]...)
	for i := 0; i < n; i++ {
		for _, t := range repeatSlice {
			o := t
			o.autoRepeat = false
			out = append(out, o)
		}
	}
	return append(out, tracks[end:]...)
}

func autoTracks(n int) []gridTrack {
	out := make([]gridTrack, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, gridTrack{min: -1, max: -1})
	}
	return out
}

func gridColumnFlow(flow string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(flow)), "column")
}

func implicitTracks(specs []gridTrack, n int) []gridTrack {
	out := make([]gridTrack, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, implicitTrack(specs, i))
	}
	return out
}

func implicitTrack(specs []gridTrack, i int) gridTrack {
	if len(specs) == 0 {
		return gridTrack{min: -1, max: -1}
	}
	if i < 0 {
		i = 0
	}
	return specs[i%len(specs)]
}

func trackNeedsContentSize(t gridTrack) bool {
	if t.fr > 0 {
		return false
	}
	if t.content {
		return t.max < 0 || t.min < 0
	}
	return t.min < 0
}

func measureAutoCols(a *Arena, items []gridItem, cols []gridTrack) []float32 {
	needed := false
	for _, t := range cols {
		if trackNeedsContentSize(t) {
			needed = true
			break
		}
	}
	if !needed {
		return nil
	}
	out := make([]float32, len(cols))

	measured := make(map[ObjectID]bool)

	for i := range items {
		p := &items[i]
		if p.colSpan != 1 || p.col < 0 || p.col >= len(cols) {
			continue
		}
		if !trackNeedsContentSize(cols[p.col]) {
			continue
		}

		if measured[p.id] {
			continue
		}
		measured[p.id] = true

		if w := gridItemMaxContentW(a, p.id); w > out[p.col] {
			out[p.col] = w
		}
	}
	return out
}

func gridItemMaxContentW(a *Arena, id ObjectID) float32 {
	state := setPctBase(a, -1, -1)
	defer restorePctBase(a, state)
	it := a.Get(id)
	if it.Style != nil && resolveBoxWidth(a, it.Style, maxFlexMeasureWidth) < 0 && blockifiesChildren(it.Style) {
		ubw := it.Style.UsedBorderWidths()
		pL := pctLen(a, it.Style.PaddingLeft, maxFlexMeasureWidth)
		pR := pctLen(a, it.Style.PaddingRight, maxFlexMeasureWidth)
		mLeft, mRight := marginPctLen(a, it.Style.MarginLeft, -1), marginPctLen(a, it.Style.MarginRight, -1)
		if it.Style.MarginLeftAuto {
			mLeft = 0
		}
		if it.Style.MarginRightAuto {
			mRight = 0
		}
		return pL + pR + ubw[3] + ubw[1] + mLeft + mRight
	}
	blockInto(a, id, maxFlexMeasureWidth)
	it = a.Get(id)
	if it.W <= 0 {
		it.W = maxFlexMeasureWidth - it.PaddingLeft - it.PaddingRight - it.BorderLeft - it.BorderRight
		it = a.Get(id)
	}
	contentW := float32(-1)
	if resolveBoxWidth(a, it.Style, maxFlexMeasureWidth) >= 0 {
		contentW = it.W
	} else if !blockifiesChildren(it.Style) {
		clearInlineLaidOut(a, id)
		inlineInto(a, id)
		it = a.Get(id)
		if srcX, right, ok := inlineExtent(a, id); ok {
			contentW = right - srcX
		} else if w := itemMaxContentW(a, id); w > 0 {
			contentW = w
		}
	}
	if contentW < 0 {
		contentW = 0
	}
	clearInlineLaidOut(a, id)
	mLeft, mRight := marginPctLen(a, it.Style.MarginLeft, -1), marginPctLen(a, it.Style.MarginRight, -1)
	if it.Style.MarginLeftAuto {
		mLeft = 0
	}
	if it.Style.MarginRightAuto {
		mRight = 0
	}
	return contentW + it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight + mLeft + mRight
}

func gridMaxContentW(a *Arena, id ObjectID) float32 {
	obj := a.Get(id)
	if obj == nil || obj.Style == nil {
		return 0
	}
	s := obj.Style
	_, areaCols, areas := parseGridAreas(s.GridTemplateAreas)
	autoColSpecs := parseGridTracks(s.GridAutoColumns, s.FontSize, 0, a.ViewportW, a.ViewportH)
	cols, colLines := parseGridTracksAndLines(s.GridTemplateColumns, s.FontSize, 0, a.ViewportW, a.ViewportH)
	rowSpecs, rowLines := parseGridTracksAndLines(s.GridTemplateRows, s.FontSize, 0, a.ViewportW, a.ViewportH)
	explicitCols := len(cols)
	switch {
	case len(cols) == 0:
		cols = implicitTracks(autoColSpecs, max(areaCols, 1))
	case areaCols > len(cols):
		for i := len(cols); i < areaCols; i++ {
			cols = append(cols, implicitTrack(autoColSpecs, i-explicitCols))
		}
	}
	cols = expandAutoTracks(cols, 0, s.ColumnGap)
	items := collectGridItems(a, id, obj.X+obj.BorderLeft+obj.PaddingLeft, obj.Y+obj.BorderTop+obj.PaddingTop, s, areas, colLines, rowLines, len(cols), len(rowSpecs))
	if len(items) == 0 {
		return 0
	}
	if gridColumnFlow(s.GridAutoFlow) {
		maxCol, _ := autoPlaceGridItemsColumn(items, max(len(rowSpecs), 1))
		for i := len(cols); i <= maxCol; i++ {
			cols = append(cols, implicitTrack(autoColSpecs, i-explicitCols))
		}
	} else {
		autoPlaceGridItems(items, len(cols))
	}
	nCols := len(cols)
	for _, p := range items {
		if end := p.col + p.colSpan; end > nCols {
			nCols = end
		}
	}
	sizes := make([]float32, nCols)
	for i := range sizes {
		if i >= len(cols) {
			continue
		}
		t := cols[i]
		switch {
		case t.max > 0 && t.fill:
			floor := t.max
			if t.min > floor {
				floor = t.min
			}
			sizes[i] = floor
		case t.min > 0:
			sizes[i] = t.min
		}
	}
	var spanning []gridItem
	for _, p := range items {
		if p.col < 0 || p.col >= nCols {
			continue
		}
		if p.colSpan > 1 {
			spanning = append(spanning, p)
			continue
		}
		if w := gridItemMaxContentW(a, p.id); w > sizes[p.col] {
			sizes[p.col] = w
		}
	}
	sort.SliceStable(spanning, func(i, j int) bool { return spanning[i].colSpan < spanning[j].colSpan })
	for _, p := range spanning {
		last := p.col + p.colSpan - 1
		if last >= nCols {
			last = nCols - 1
		}
		cur := gapsOf(s.ColumnGap, last-p.col+1)
		for c := p.col; c <= last; c++ {
			cur += sizes[c]
		}
		if w := gridItemMaxContentW(a, p.id); w > cur {
			sizes[last] += w - cur
		}
	}
	for i := 0; i < len(cols) && i < nCols; i++ {
		limit := cols[i].max
		if limit <= 0 || cols[i].fill || sizes[i] <= limit {
			continue
		}
		floor := limit
		if cols[i].min > floor {
			floor = cols[i].min
		}
		sizes[i] = floor
	}
	total := gapsOf(s.ColumnGap, nCols)
	for _, w := range sizes {
		total += w
	}
	return total
}

func sizeGridTracks(tracks []gridTrack, sizes []float32, avail, gap float32, stretch bool, content []float32) {
	n := len(tracks)
	if n == 0 || len(sizes) < n {
		return
	}
	used := float32(0)
	sumFr := float32(0)
	limit := make([]float32, n)
	bounded := make([]bool, n)
	for i, t := range tracks {
		sizes[i] = 0
		if t.fr > 0 {
			if t.min > 0 {
				sizes[i] = t.min
				used += t.min
			}
			sumFr += t.fr
			continue
		}
		lo, hi := float32(0), float32(0)
		switch {
		case t.content && t.max >= 0:
			hi = t.max
			switch {
			case t.min >= 0:
				lo = t.min
			case i < len(content) && content[i] > 0:
				lo = content[i]
				if lo > hi {
					lo = hi
				}
			}
		case t.content:
			if i < len(content) && content[i] > 0 {
				lo = content[i]
			}
			hi = lo
			if t.max >= 0 && hi > t.max {
				hi = t.max
				if lo > hi {
					lo = hi
				}
			}
		case t.min >= 0:
			lo, hi = t.min, t.min
		default:
			if i < len(content) && content[i] > 0 {
				lo = content[i]
			}
			hi = lo
		}
		sizes[i] = lo
		limit[i] = hi
		bounded[i] = true
		used += lo
	}
	room := avail - gapsOf(gap, n)
	if room < 0 {
		room = 0
	}
	if used > room {
		excess := used - room
		frozen := make([]bool, n)
		for excess > 0.01 {
			slack := float32(0)
			for i, t := range tracks {
				if frozen[i] || t.fr > 0 {
					continue
				}
				floor := t.min
				if floor < 0 {
					floor = 0
				}
				if sizes[i] > floor {
					slack += sizes[i] - floor
				}
			}
			if slack <= 0.01 {
				break
			}
			want := excess
			if want > slack {
				want = slack
			}
			removed := float32(0)
			for i, t := range tracks {
				if frozen[i] || t.fr > 0 {
					continue
				}
				floor := t.min
				if floor < 0 {
					floor = 0
				}
				avail := sizes[i] - floor
				if avail <= 0 {
					continue
				}
				share := want * avail / slack
				if share > avail {
					share = avail
				}
				sizes[i] -= share
				removed += share
				if sizes[i] <= floor+0.01 {
					frozen[i] = true
				}
			}
			if removed <= 0.01 {
				break
			}
			excess -= removed
		}
		used = 0
		for _, s := range sizes {
			used += s
		}
	}
	leftover := room - used
	if leftover < 0 {
		leftover = 0
	}
	if leftover > 0 {
		for leftover > 0.01 {
			count := 0
			for i := range tracks {
				if bounded[i] && limit[i] > sizes[i]+0.01 {
					count++
				}
			}
			if count == 0 {
				break
			}
			share := leftover / float32(count)
			var moved float32
			for i := range tracks {
				if !bounded[i] || limit[i] <= sizes[i] {
					continue
				}
				add := limit[i] - sizes[i]
				if add > share {
					add = share
				}
				sizes[i] += add
				moved += add
			}
			if moved <= 0.01 {
				break
			}
			leftover -= moved
		}
	}
	if sumFr > 0 {
		nonFr := float32(0)
		for i, t := range tracks {
			if t.fr <= 0 {
				nonFr += sizes[i]
			}
		}
		free := room - nonFr
		if free < 0 {
			free = 0
		}
		freeze := make([]bool, n)
		for {
			weight := float32(0)
			for i, t := range tracks {
				if t.fr > 0 && !freeze[i] {
					weight += t.fr
				}
			}
			if weight <= 0 {
				break
			}
			hyp := free / weight
			frozen := false
			for i, t := range tracks {
				if t.fr > 0 && !freeze[i] && t.min > hyp*t.fr {
					freeze[i] = true
					sizes[i] = t.min
					free -= t.min
					frozen = true
				}
			}
			if !frozen {
				for i, t := range tracks {
					if t.fr > 0 && !freeze[i] {
						sizes[i] = hyp * t.fr
					}
				}
				break
			}
			if free < 0 {
				free = 0
			}
		}
		return
	}
	if stretch && leftover > 0 {
		auto := 0
		for _, t := range tracks {
			if stretchesAuto(t) {
				auto++
			}
		}
		if auto > 0 {
			for i, t := range tracks {
				if stretchesAuto(t) {
					sizes[i] += leftover / float32(auto)
				}
			}
		}
	}
}

func stretchesAuto(t gridTrack) bool {
	return t.fr <= 0 && (t.stretchAuto || (!t.content && t.min < 0))
}

func axisPacking(mode string, avail, gap float32, n int, sizes []float32) (lead, trackGap float32) {
	trackGap = gap
	if n == 0 || n > len(sizes) {
		return
	}
	remaining := avail - trackSize(sizes, 0, n, gap)
	if remaining <= 0 {
		return
	}
	return distributeFlex(normalizeAxis(mode), false, remaining, gap, n)
}

func normalizeAxis(v string) string {
	switch s := strings.TrimSpace(strings.ToLower(v)); s {
	case "start", "self-start", "left":
		return "flex-start"
	case "end", "self-end", "right":
		return "flex-end"
	case "center", "flex-start", "flex-end", "space-between", "space-around", "space-evenly":
		return s
	default:
		return ""
	}
}

func trackSize(sizes []float32, start, span int, gap float32) float32 {
	if start >= len(sizes) || span <= 0 {
		return 0
	}
	if start+span > len(sizes) {
		span = len(sizes) - start
	}
	total := gapsOf(gap, span)
	for i := start; i < start+span; i++ {
		total += sizes[i]
	}
	return total
}

func gapsOf(gap float32, n int) float32 {
	if n < 2 {
		return 0
	}
	return gap * float32(n-1)
}

func minIdx(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func parseGridAreas(v string) (rows, cols int, areas map[string]gridArea) {
	areas = map[string]gridArea{}
	if strings.TrimSpace(v) == "" {
		return 0, 0, areas
	}
	var lines [][]string
	for _, tok := range quotedStrings(v) {
		fields := strings.Fields(tok)
		if len(fields) == 0 {
			continue
		}
		lines = append(lines, fields)
		if len(fields) > cols {
			cols = len(fields)
		}
	}
	rows = len(lines)
	for r, fields := range lines {
		for c, name := range fields {
			if name == "." {
				continue
			}
			ar, ok := areas[name]
			if !ok {
				areas[name] = gridArea{col: c, row: r, colSpan: 1, rowSpan: 1}
				continue
			}
			if c < ar.col {
				ar.colSpan += ar.col - c
				ar.col = c
			} else if end := c + 1; end > ar.col+ar.colSpan {
				ar.colSpan = end - ar.col
			}
			if r < ar.row {
				ar.rowSpan += ar.row - r
				ar.row = r
			} else if end := r + 1; end > ar.row+ar.rowSpan {
				ar.rowSpan = end - ar.row
			}
			areas[name] = ar
		}
	}
	return
}

func quotedStrings(v string) []string {
	var out []string
	for i := 0; i < len(v); i++ {
		if v[i] != '"' && v[i] != '\'' {
			continue
		}
		q := v[i]
		j := i + 1
		for j < len(v) && v[j] != q {
			j++
		}
		if j >= len(v) {
			break
		}
		out = append(out, v[i+1:j])
		i = j
	}
	return out
}

func isSubgrid(v string) bool {
	v = strings.TrimSpace(strings.ToLower(v))
	return v == "subgrid" || strings.HasPrefix(v, "subgrid ") || strings.HasPrefix(v, "subgrid[")
}

func findParentGrid(a *Arena, id ObjectID) ObjectID {
	for pID := a.Get(id).Parent; pID != 0; pID = a.Get(pID).Parent {
		st := a.Get(pID).Style
		if st != nil && (st.Display == style.DisplayGrid || st.Display == style.DisplayInlineGrid) {
			return pID
		}
	}
	return 0
}

func parseSubgridLines(v string) map[string][]int {
	lines := map[string][]int{}
	v = strings.TrimSpace(strings.ToLower(v))
	if !strings.HasPrefix(v, "subgrid") {
		return lines
	}
	rem := strings.TrimSpace(strings.TrimPrefix(v, "subgrid"))
	line := 1
	for _, tok := range splitGridTracks(rem) {
		if strings.HasPrefix(tok, "[") {
			inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(tok, "["), "]"))
			for _, name := range strings.Fields(inner) {
				lines[name] = append(lines[name], line)
			}
			line++
		}
	}
	return lines
}
