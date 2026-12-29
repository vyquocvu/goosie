package layout

import "github.com/vyquocvu/goosie/internal/style"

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
