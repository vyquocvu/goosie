package layout

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/style"
)

func wrapAnonymousTableBoxes(a *Arena, id ObjectID) {
	obj := a.Get(id)
	if obj.Style == nil {
		return
	}
	isRow := func(k *Object) bool {
		if k.Style == nil {
			return false
		}
		switch k.Style.Display {
		case style.DisplayTableRow, style.DisplayTableRowGroup,
			style.DisplayTableHeaderGroup, style.DisplayTableFooterGroup,
			style.DisplayTableCaption, style.DisplayTableColumn,
			style.DisplayTableColumnGroup:
			return true
		}
		return false
	}
	wrapRuns := func(parent ObjectID, sep func(*Object) bool, disp style.Display) {
		var run []ObjectID
		flush := func() {
			if len(run) > 0 && tableRunHasContent(a, run) {
				spliceAnonymousBlock(a, parent, run, style.AnonymousTableStyle(a.Get(parent).Style, disp))
			}
			run = nil
		}
		for kid := a.Get(parent).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone || sep(k) {
				flush()
				continue
			}
			run = append(run, kid)
		}
		flush()
	}
	wrapRuns(id, isRow, style.DisplayTableRow)
	isOnlyRow := func(k *Object) bool {
		return k.Style != nil && k.Style.Display == style.DisplayTableRow
	}
	var fixGroups func(pid ObjectID)
	fixGroups = func(pid ObjectID) {
		for kid := a.Get(pid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone {
				continue
			}
			switch k.Style.Display {
			case style.DisplayTableRowGroup, style.DisplayTableHeaderGroup, style.DisplayTableFooterGroup:
				wrapRuns(kid, isOnlyRow, style.DisplayTableRow)
				fixGroups(kid)
			default:
				if k.flags&flagAnonymous != 0 {
					fixGroups(kid)
				}
			}
		}
	}
	fixGroups(id)
	var rowIDs []ObjectID
	var collectRowIDs func(pid ObjectID)
	collectRowIDs = func(pid ObjectID) {
		for kid := a.Get(pid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone {
				continue
			}
			switch k.Style.Display {
			case style.DisplayTableRow:
				rowIDs = append(rowIDs, kid)
			case style.DisplayTableRowGroup, style.DisplayTableHeaderGroup, style.DisplayTableFooterGroup:
				collectRowIDs(kid)
			default:
				if k.flags&flagAnonymous != 0 {
					collectRowIDs(kid)
				}
			}
		}
	}
	collectRowIDs(id)
	for _, rowID := range rowIDs {
		wrapRuns(rowID, func(k *Object) bool {
			return k.Style != nil && k.Style.Display == style.DisplayTableCell
		}, style.DisplayTableCell)
	}
}

func isTableStructure(s *style.ComputedStyle) bool {
	if s == nil {
		return false
	}
	switch s.Display {
	case style.DisplayTable, style.DisplayInlineTable, style.DisplayTableRow, style.DisplayTableCell,
		style.DisplayTableRowGroup, style.DisplayTableHeaderGroup,
		style.DisplayTableFooterGroup, style.DisplayTableColumn,
		style.DisplayTableColumnGroup, style.DisplayTableCaption:
		return true
	}
	return false
}

func tableRunHasContent(a *Arena, kids []ObjectID) bool {
	for _, kid := range kids {
		k := a.Get(kid)
		if k.Node == nil {
			return true
		}
	}
	return runGeneratesContent(a, kids)
}

func collectRows(a *Arena, id ObjectID, rows *[]tableRow) {
	for kid := a.Get(id).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone {
			continue
		}
		switch k.Style.Display {
		case style.DisplayTableRow:
			var cells []ObjectID
			for c := k.FirstKid; c != 0; c = a.Get(c).NextSibling {
				if cs := a.Get(c).Style; cs != nil && cs.Display == style.DisplayTableCell {
					cells = append(cells, c)
				}
			}
			*rows = append(*rows, tableRow{id: kid, cells: cells})
		case style.DisplayTableRowGroup, style.DisplayTableHeaderGroup, style.DisplayTableFooterGroup:
			collectRows(a, kid, rows)
		default:
			if k.flags&flagAnonymous != 0 {
				collectRows(a, kid, rows)
			}
		}
	}
}

func buildTableGrid(a *Arena, rows []tableRow, colCount *int) []tableCell {
	var cells []tableCell
	occupied := map[[2]int]bool{}
	for ri, row := range rows {
		col := 0
		for _, cid := range row.cells {
			for occupied[[2]int{ri, col}] {
				col++
			}
			c := tableCell{id: cid, row: ri, col: col, rowSpan: tableSpan(a, cid, "rowspan"), colSpan: tableSpan(a, cid, "colspan")}
			for r := ri; r < ri+c.rowSpan; r++ {
				for cc := col; cc < col+c.colSpan; cc++ {
					occupied[[2]int{r, cc}] = true
					if cc+1 > *colCount {
						*colCount = cc + 1
					}
				}
			}
			cells = append(cells, c)
			col += c.colSpan
		}
	}
	return cells
}

func tableSpan(a *Arena, id ObjectID, name string) int {
	obj := a.Get(id)
	if obj.Node == nil {
		return 1
	}
	v, err := strconv.Atoi(strings.TrimSpace(obj.Node.GetAttribute(name)))
	if err != nil || v < 1 {
		return 1
	}
	if name == "rowspan" {
		if v > 65534 {
			return 65534
		}
		return v
	}
	if v > 1000 {
		return 1000
	}
	return v
}

func cellByRef(cells []tableCell, id ObjectID) *tableCell {
	for i := range cells {
		if cells[i].id == id {
			return &cells[i]
		}
	}
	return nil
}

func collapsedTableColumns(a *Arena, id ObjectID, colCount int) []bool {
	collapsed := make([]bool, colCount)
	index := 0
	var walk func(pid ObjectID, inherited bool)
	walk = func(pid ObjectID, inherited bool) {
		for kid := a.Get(pid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil {
				continue
			}
			switch k.Style.Display {
			case style.DisplayTableColumn:
				collapsedHere := inherited || k.Style.Visibility == "collapse"
				span := tableSpan(a, kid, "span")
				for i := 0; i < span && index < colCount; i++ {
					collapsed[index] = collapsedHere
					index++
				}
			case style.DisplayTableColumnGroup:
				before := index
				walk(kid, inherited || k.Style.Visibility == "collapse")
				if index == before {
					collapsedHere := inherited || k.Style.Visibility == "collapse"
					span := tableSpan(a, kid, "span")
					for i := 0; i < span && index < colCount; i++ {
						collapsed[index] = collapsedHere
						index++
					}
				}
			}
		}
	}
	walk(id, false)
	return collapsed[:index]
}

func collapsedColBorderLines(a *Arena, id ObjectID, rows []tableRow, cells []tableCell, colCount int, includeEdges bool) ([]float32, []*style.ComputedStyle) {
	lines := make([]float32, colCount+1)
	lineStyles := make([]*style.ComputedStyle, colCount+1)
	index := 0
	apply := func(line int, w float32, s *style.ComputedStyle) {
		if line < 0 || line > colCount {
			return
		}
		if w > lines[line] {
			lines[line] = w
			lineStyles[line] = s
		}
	}
	if includeEdges {
		if ts := a.Get(id).Style; ts != nil {
			ubw := ts.UsedBorderWidths()
			apply(0, ubw[3], ts)
			apply(colCount, ubw[1], ts)
		}
		seenGroup := make(map[ObjectID]bool)
		for i := range rows {
			r := &rows[i]
			if rs := a.Get(r.id).Style; rs != nil {
				ubw := rs.UsedBorderWidths()
				apply(0, ubw[3], rs)
				apply(colCount, ubw[1], rs)
			}
			if pid := a.Get(r.id).Parent; pid != 0 && !seenGroup[pid] {
				seenGroup[pid] = true
				if gs := a.Get(pid).Style; gs != nil {
					switch gs.Display {
					case style.DisplayTableRowGroup, style.DisplayTableHeaderGroup, style.DisplayTableFooterGroup:
						ubw := gs.UsedBorderWidths()
						apply(0, ubw[3], gs)
						apply(colCount, ubw[1], gs)
					}
				}
			}
		}
		for i := range cells {
			c := &cells[i]
			if c.id == 0 || c.col < 0 {
				continue
			}
			if cs := a.Get(c.id).Style; cs != nil {
				ubw := cs.UsedBorderWidths()
				apply(c.col, ubw[3], cs)
				apply(c.col+c.colSpan, ubw[1], cs)
			}
		}
	}
	var walk func(pid ObjectID)
	walk = func(pid ObjectID) {
		for kid := a.Get(pid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil {
				continue
			}
			switch k.Style.Display {
			case style.DisplayTableColumn:
				ubw := k.Style.UsedBorderWidths()
				apply(index, ubw[3], k.Style)
				span := tableSpan(a, kid, "span")
				if span < 1 {
					span = 1
				}
				end := index + span
				if end > colCount {
					end = colCount
				}
				apply(end, ubw[1], k.Style)
				index += span
			case style.DisplayTableColumnGroup:
				start := index
				walk(kid)
				ubw := k.Style.UsedBorderWidths()
				if index == start {
					apply(start, ubw[3], k.Style)
					span := tableSpan(a, kid, "span")
					if span < 1 {
						span = 1
					}
					end := start + span
					if end > colCount {
						end = colCount
					}
					apply(end, ubw[1], k.Style)
					index += span
				} else {
					apply(start, ubw[3], k.Style)
					end := index
					if end > colCount {
						end = colCount
					}
					apply(end, ubw[1], k.Style)
				}
			}
		}
	}
	walk(id)
	return lines, lineStyles
}

func collapsedRowBorderLines(a *Arena, id ObjectID, rows []tableRow, cells []tableCell) []float32 {
	lines := make([]float32, len(rows)+1)
	apply := func(line int, w float32) {
		if line < 0 || line > len(rows) {
			return
		}
		if w > lines[line] {
			lines[line] = w
		}
	}
	if ts := a.Get(id).Style; ts != nil {
		ubw := ts.UsedBorderWidths()
		apply(0, ubw[0])
		apply(len(rows), ubw[2])
	}
	groupStart := make(map[ObjectID]int)
	groupEnd := make(map[ObjectID]int)
	for i := range rows {
		if rs := a.Get(rows[i].id).Style; rs != nil {
			ubw := rs.UsedBorderWidths()
			apply(i, ubw[0])
			apply(i+1, ubw[2])
		}
		if pid := a.Get(rows[i].id).Parent; pid != 0 {
			if gs := a.Get(pid).Style; gs != nil {
				switch gs.Display {
				case style.DisplayTableRowGroup, style.DisplayTableHeaderGroup, style.DisplayTableFooterGroup:
					if _, ok := groupStart[pid]; !ok {
						groupStart[pid] = i
					}
					groupEnd[pid] = i
				}
			}
		}
	}
	for gid, start := range groupStart {
		ubw := a.Get(gid).Style.UsedBorderWidths()
		apply(start, ubw[0])
		apply(groupEnd[gid]+1, ubw[2])
	}
	for i := range cells {
		c := &cells[i]
		if c.id == 0 || c.row < 0 {
			continue
		}
		if cs := a.Get(c.id).Style; cs != nil {
			ubw := cs.UsedBorderWidths()
			apply(c.row, ubw[0])
			apply(c.row+c.rowSpan, ubw[2])
		}
	}
	return lines
}

func outerBorder(a *Arena, id ObjectID, cells []tableCell, colCount int) (float32, *style.ComputedStyle) {
	best := float32(0)
	var bestStyle *style.ComputedStyle
	if s := a.Get(id).Style; s != nil {
		best = s.UsedBorderWidths()[1]
		bestStyle = s
	}
	for i := range cells {
		c := &cells[i]
		if c.col+c.colSpan != colCount || c.id == 0 {
			continue
		}
		obj := a.Get(c.id)
		if obj.Style != nil && obj.Style.UsedBorderWidths()[1] > best {
			best = obj.Style.UsedBorderWidths()[1]
			bestStyle = obj.Style
		}
	}
	return best, bestStyle
}

func leftOuterBorder(a *Arena, id ObjectID, cells []tableCell) float32 {
	best := float32(0)
	if s := a.Get(id).Style; s != nil {
		best = s.UsedBorderWidths()[3]
	}
	for i := range cells {
		c := &cells[i]
		if c.col != 0 || c.id == 0 {
			continue
		}
		obj := a.Get(c.id)
		if obj.Style != nil && obj.Style.UsedBorderWidths()[3] > best {
			best = obj.Style.UsedBorderWidths()[3]
		}
	}
	return best
}

func topOuterBorder(a *Arena, id ObjectID, cells []tableCell) float32 {
	best := float32(0)
	if s := a.Get(id).Style; s != nil {
		best = s.UsedBorderWidths()[0]
	}
	for i := range cells {
		c := &cells[i]
		if c.row != 0 || c.id == 0 {
			continue
		}
		obj := a.Get(c.id)
		if obj.Style != nil && obj.Style.UsedBorderWidths()[0] > best {
			best = obj.Style.UsedBorderWidths()[0]
		}
	}
	return best
}

func lastRowBorder(a *Arena, id ObjectID, cells []tableCell, rowCount int) (float32, *style.ComputedStyle) {
	best := float32(0)
	var bestStyle *style.ComputedStyle
	if s := a.Get(id).Style; s != nil {
		best = s.UsedBorderWidths()[2]
		bestStyle = s
	}
	for i := range cells {
		c := &cells[i]
		if c.row+c.rowSpan != rowCount || c.id == 0 {
			continue
		}
		obj := a.Get(c.id)
		if obj.Style != nil && obj.Style.UsedBorderWidths()[2] > best {
			best = obj.Style.UsedBorderWidths()[2]
			bestStyle = obj.Style
		}
	}
	return best, bestStyle
}

func adjustCollapsedColBorders(a *Arena, id ObjectID, rows []tableRow, cells []tableCell, colCount int, autoWidth bool, s *style.ComputedStyle, colMin, colMax []float32) (float32, *style.ComputedStyle) {
	colRightBorder := float32(0)
	var colRightStyle *style.ComputedStyle
	if s.BorderCollapse && colCount > 0 {
		lines, lineStyles := collapsedColBorderLines(a, id, rows, cells, colCount, autoWidth)
		cellLeft := make([]float32, colCount)
		for i := range cells {
			c := &cells[i]
			if c.colSpan != 1 || c.col < 0 || c.col >= colCount {
				continue
			}
			if cs := a.Get(c.id).Style; cs != nil {
				if w := cs.UsedBorderWidths()[3]; w > cellLeft[c.col] {
					cellLeft[c.col] = w
				}
			}
		}
		for i := 0; i < colCount; i++ {
			counted := cellLeft[i]
			if i == 0 {
				if w := s.UsedBorderWidths()[3]; w > counted {
					counted = w
				}
			}
			if lines[i] > counted {
				d := lines[i] - counted
				colMin[i] += d
				colMax[i] += d
			}
		}
		if lines[colCount] > 0 {
			colMin[colCount-1] += lines[colCount]
			colMax[colCount-1] += lines[colCount]
			colRightBorder = lines[colCount]
			colRightStyle = lineStyles[colCount]
		}
	}
	return colRightBorder, colRightStyle
}

func tableRowHeightsWithCollapsedBorders(a *Arena, id ObjectID, obj *Object, s *style.ComputedStyle, rows []tableRow, cells []tableCell, placed []rowBox) []float32 {
	rowHeights := make([]float32, len(rows))
	for i := range rows {
		rowHeights[i] = placed[i].h
	}
	if s.BorderCollapse && len(rows) > 0 && resolveBoxHeight(a, s, definiteH(a, obj.Parent)) < 0 {
		lines := collapsedRowBorderLines(a, id, rows, cells)
		cellTop := make([]float32, len(rows))
		for i := range cells {
			c := &cells[i]
			if c.row < 0 || c.row >= len(rows) || c.id == 0 {
				continue
			}
			if cs := a.Get(c.id).Style; cs != nil {
				if w := cs.UsedBorderWidths()[0]; w > cellTop[c.row] {
					cellTop[c.row] = w
				}
			}
		}
		for i := range rows {
			counted := cellTop[i]
			if i == 0 {
				if w := s.UsedBorderWidths()[0]; w > counted {
					counted = w
				}
			}
			if lines[i] > counted {
				rowHeights[i] += lines[i] - counted
			}
		}
		bottomCounted, _ := lastRowBorder(a, id, cells, len(rows))
		if lines[len(rows)] > bottomCounted {
			rowHeights[len(rows)-1] += lines[len(rows)] - bottomCounted
		}
	}
	return rowHeights
}

func applyCollapsedTableBorders(a *Arena, id ObjectID, obj *Object, s *style.ComputedStyle, rows []tableRow, cells []tableCell, colCount int, available, gaps, height, containingW, colRightBorder float32, colRightStyle *style.ComputedStyle, verticalTable bool) {
	obj = a.Get(id)
	obj.W = available + gaps
	obj.H = height
	if s.BorderCollapse {
		obj.BorderRight, obj.CollapsedBorderRight = outerBorder(a, id, cells, colCount)
		if colRightBorder > obj.BorderRight {
			obj.BorderRight = colRightBorder
			obj.CollapsedBorderRight = colRightStyle
		}
		obj.BorderBottom, obj.CollapsedBorderBottom = lastRowBorder(a, id, cells, len(rows))
		if colCount == 0 && resolveBoxWidth(a, s, containingW) < 0 && resolveBoxHeight(a, s, definiteH(a, obj.Parent)) < 0 {
			obj.BorderLeft, obj.BorderTop, obj.BorderRight, obj.BorderBottom = 0, 0, 0, 0
		}
		obj.W -= obj.BorderRight
		if obj.W < 0 {
			obj.W = 0
		}
		if specW := resolveBoxWidth(a, s, containingW); specW >= 0 && !verticalTable {
			ubw := s.UsedBorderWidths()
			padH := obj.PaddingLeft + obj.PaddingRight
			initialW := specW
			if s.BoxSizing == style.BoxSizingBorderBox {
				initialW = specW - padH - ubw[3] - ubw[1]
			}
			deltaW := available - initialW
			if deltaW < 0 {
				deltaW = 0
			}
			targetW := specW + deltaW
			if s.BoxSizing != style.BoxSizingBorderBox {
				targetW += (leftOuterBorder(a, id, cells) + obj.BorderRight) / 2
			}
			obj.W = targetW - padH - obj.BorderLeft - obj.BorderRight
			if obj.W < 0 {
				obj.W = 0
			}
		}
		if specH := resolveBoxHeight(a, s, definiteH(a, obj.Parent)); specH >= 0 && !verticalTable {
			ubw := s.UsedBorderWidths()
			padV := obj.PaddingTop + obj.PaddingBottom
			initialH := specH
			if s.BoxSizing == style.BoxSizingBorderBox {
				initialH = specH - padV - ubw[0] - ubw[2]
			}
			deltaH := height - initialH
			if deltaH < 0 {
				deltaH = 0
			}
			targetH := specH + deltaH
			if s.BoxSizing != style.BoxSizingBorderBox {
				targetH += (topOuterBorder(a, id, cells) + obj.BorderBottom) / 2
			}
			obj.H = targetH - padV - obj.BorderTop - obj.BorderBottom
			if obj.H < 0 {
				obj.H = 0
			}
		}
	}
}
