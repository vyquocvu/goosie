package layout

import (
	"sort"
	"strings"

	"github.com/vyquocvu/goosie/internal/style"
)

type rowDistInfo struct {
	constrained bool
	pctExact    bool
	fixedSpec   bool
	tbodyGroup  bool
	hasContent  bool
	origin      bool
	groupSpec   bool
	pctTarget   float32
	baseH       float32
}

func hasPctHeight(s *style.ComputedStyle) bool {
	if s == nil {
		return false
	}
	return isPctLength(s.Height) || (s.HeightCalc.Set && s.HeightCalc.FuncHasPercent())
}

func cellOuterH(a *Arena, id ObjectID) float32 {
	cell := a.Get(id)
	if cell == nil {
		return 0
	}
	return cell.MarginTop + cell.BorderH() + cell.MarginBottom
}

func distributeRowDeficit(heights []float32, idx []int, deficit float32, infos []rowDistInfo, startRow int, useOrigin, lastOnly, preferTbodyFixed, proportionalContent, proportionalConstrained bool) {
	if deficit <= 0 || len(idx) == 0 {
		return
	}
	applyEven := func(cands []int) {
		if deficit <= 0 || len(cands) == 0 {
			return
		}
		share := deficit / float32(len(cands))
		for _, i := range cands {
			heights[i] += share
		}
		deficit = 0
	}
	applyProportional := func(cands []int) {
		if deficit <= 0 || len(cands) == 0 {
			return
		}
		total := float32(0)
		for _, i := range cands {
			total += heights[i]
		}
		if total <= 0 {
			applyEven(cands)
			return
		}
		d := deficit
		for _, i := range cands {
			heights[i] += d * heights[i] / total
		}
		deficit = 0
	}
	apply := func(cands []int, proportional bool) {
		if proportional {
			applyProportional(cands)
		} else {
			applyEven(cands)
		}
	}
	var pctCands []int
	headroom := float32(0)
	for _, i := range idx {
		if infos[i].pctTarget > heights[i] {
			pctCands = append(pctCands, i)
			headroom += infos[i].pctTarget - heights[i]
		}
	}
	if len(pctCands) > 0 && headroom > 0 {
		if deficit >= headroom {
			for _, i := range pctCands {
				heights[i] += infos[i].pctTarget - heights[i]
			}
			deficit -= headroom
		} else {
			d := deficit
			for _, i := range pctCands {
				heights[i] += d * (infos[i].pctTarget - heights[i]) / headroom
			}
			deficit = 0
		}
	}
	var contentCands []int
	for _, i := range idx {
		if !infos[i].constrained && infos[i].hasContent {
			contentCands = append(contentCands, i)
		}
	}
	apply(contentCands, proportionalContent)
	if useOrigin {
		var originCands []int
		for _, i := range idx {
			if infos[i].origin && i != startRow {
				originCands = append(originCands, i)
			}
		}
		applyEven(originCands)
	}
	var sizedCands []int
	for _, i := range idx {
		if !infos[i].constrained && heights[i] > 0 {
			sizedCands = append(sizedCands, i)
		}
	}
	apply(sizedCands, proportionalContent)
	if !lastOnly {
		var autoCands []int
		for _, i := range idx {
			if !infos[i].constrained {
				autoCands = append(autoCands, i)
			}
		}
		if preferTbodyFixed {
			var tbodyCands []int
			for _, i := range autoCands {
				if infos[i].tbodyGroup {
					tbodyCands = append(tbodyCands, i)
				}
			}
			if len(tbodyCands) > 0 {
				applyEven(tbodyCands)
			} else {
				applyEven(autoCands)
			}
		} else {
			applyEven(autoCands)
		}
	}
	if preferTbodyFixed {
		var prefCands []int
		for _, i := range idx {
			if infos[i].tbodyGroup && infos[i].fixedSpec && !infos[i].pctExact {
				prefCands = append(prefCands, i)
			}
		}
		applyEven(prefCands)
	}
	var constrainedCands []int
	for _, i := range idx {
		if infos[i].constrained && !infos[i].pctExact {
			constrainedCands = append(constrainedCands, i)
		}
	}
	apply(constrainedCands, proportionalConstrained)
	if deficit > 0 {
		var anyConstrained []int
		for _, i := range idx {
			if infos[i].constrained {
				anyConstrained = append(anyConstrained, i)
			}
		}
		apply(anyConstrained, proportionalConstrained)
	}
	if deficit > 0 {
		if lastOnly {
			heights[idx[len(idx)-1]] += deficit
			deficit = 0
		} else {
			applyEven(idx)
		}
	}
}

func tableHasRows(a *Arena, id ObjectID) bool {
	for kid := a.Get(id).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone {
			continue
		}
		switch k.Style.Display {
		case style.DisplayTableRow:
			return true
		case style.DisplayTableRowGroup, style.DisplayTableHeaderGroup, style.DisplayTableFooterGroup:
			if tableHasRows(a, kid) {
				return true
			}
		default:
			if k.flags&flagAnonymous != 0 && tableHasRows(a, kid) {
				return true
			}
		}
	}
	return false
}

func emptyTableSize(a *Arena, id ObjectID, s *style.ComputedStyle, containingW, captionH float32) {
	obj := a.Get(id)
	innerExtra := obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight
	w := float32(0)
	if obj.flags&flagFlexSized != 0 && obj.W > 0 {
		w = obj.W
	} else if widthVal := resolveBoxWidth(a, s, containingW); widthVal >= 0 {
		w = widthVal
		if s.BoxSizing == style.BoxSizingBorderBox {
			w -= innerExtra
		}
	}
	if minW := resolveMinWidthFor(a, obj, containingW); minW > 0 {
		if s.BoxSizing == style.BoxSizingBorderBox {
			minW -= innerExtra
		}
		if w < minW {
			w = minW
		}
	}
	if maxW := resolveMaxWidthFor(a, obj, containingW); maxW >= 0 {
		if s.BoxSizing == style.BoxSizingBorderBox {
			maxW -= innerExtra
		}
		if w > maxW {
			w = maxW
		}
	}
	if w < 0 {
		w = 0
	}
	h := captionH
	if obj.H > h {
		h = obj.H
	}
	obj.W = w
	obj.H = h
}

func shiftCellContent(a *Arena, id ObjectID, dy float32) {
	if dy == 0 {
		return
	}
	for kid := a.Get(id).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		shiftSubtree(a, kid, 0, dy)
	}
}

type cellVA int

const (
	cellVABaseline cellVA = iota
	cellVATop
	cellVAMiddle
	cellVABottom
)

func cellVAClass(s *style.ComputedStyle, rowStyle *style.ComputedStyle) cellVA {
	va := ""
	if s != nil {
		va = strings.TrimSpace(strings.ToLower(s.VerticalAlign))
	}
	if va == "" && rowStyle != nil {
		va = strings.TrimSpace(strings.ToLower(rowStyle.VerticalAlign))
	}
	switch va {
	case "top":
		return cellVATop
	case "middle":
		return cellVAMiddle
	case "bottom":
		return cellVABottom
	}
	return cellVABaseline
}

func tableFixedLayoutFirstRow(a *Arena, rows []tableRow, s *style.ComputedStyle, verticalTable bool) (bool, int) {
	fixedLayout := s.TableLayout == "fixed" && !verticalTable
	firstFixedRow := -1
	if fixedLayout {
		firstFixedRow = 0
		for i, r := range rows {
			p := a.Get(r.id).Parent
			if p != 0 {
				if ps := a.Get(p).Style; ps != nil && ps.Display == style.DisplayTableHeaderGroup {
					firstFixedRow = i
					break
				}
			}
		}
	}
	return fixedLayout, firstFixedRow
}

func tableEffectiveBaseHeight(a *Arena, obj *Object, s *style.ComputedStyle) (float32, float32, float32) {
	minH := resolveBoxMinHeight(a, s, definiteH(a, obj.Parent))
	maxH := resolveBoxMaxHeight(a, s, definiteH(a, obj.Parent))
	if s.BoxSizing == style.BoxSizingBorderBox {
		extra := obj.PaddingTop + obj.PaddingBottom + obj.BorderTop + obj.BorderBottom
		if minH >= 0 {
			minH -= extra
		}
		if maxH >= 0 {
			maxH -= extra
		}
	}
	effectiveH := obj.DefiniteH
	if minH > 0 && (effectiveH < 0 || minH > effectiveH) {
		effectiveH = minH
	}
	if maxH >= 0 && effectiveH > maxH {
		effectiveH = maxH
	}
	return minH, maxH, effectiveH
}

func layoutEmptyTable(a *Arena, id ObjectID, s *style.ComputedStyle, rows []tableRow, containingW, contentW, contentX, contentY, captionH, captionContent, spacingH, spacingV, effectiveH, tableBaseH float32) (float32, bool) {
	if len(rows) == 0 {
		var emptyGroups []ObjectID
		var collectEmptyGroups func(ObjectID)
		collectEmptyGroups = func(pid ObjectID) {
			for kid := a.Get(pid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
				k := a.Get(kid)
				if k.Style == nil || k.Style.Display == style.DisplayNone {
					continue
				}
				switch k.Style.Display {
				case style.DisplayTableRowGroup, style.DisplayTableHeaderGroup, style.DisplayTableFooterGroup:
					emptyGroups = append(emptyGroups, kid)
				default:
					if k.flags&flagAnonymous != 0 {
						collectEmptyGroups(kid)
					}
				}
			}
		}
		collectEmptyGroups(id)
		if len(emptyGroups) > 0 {
			groupHs := make([]float32, len(emptyGroups))
			groupSpec := make([]bool, len(emptyGroups))
			totalSpec := float32(0)
			for gi, gid := range emptyGroups {
				gs := a.Get(gid).Style
				resolved := resolveBoxHeight(a, gs, tableBaseH)
				if resolved >= 0 {
					if hasPctHeight(gs) && tableBaseH >= 0 && resolved > tableBaseH {
						resolved = tableBaseH
					}
					groupHs[gi] = resolved
					groupSpec[gi] = true
					totalSpec += resolved
				}
			}
			avail := effectiveH - captionH
			if !s.BorderCollapse {
				avail -= spacingV * float32(len(emptyGroups)+1)
			}
			remaining := avail - totalSpec
			if remaining > 0 {
				var cands []int
				for gi := range groupHs {
					if !groupSpec[gi] {
						cands = append(cands, gi)
					}
				}
				if len(cands) == 0 {
					for gi := range groupHs {
						cands = append(cands, gi)
					}
				}
				for _, gi := range cands {
					groupHs[gi] += remaining / float32(len(cands))
				}
			}
			gy := contentY + captionH
			if !s.BorderCollapse {
				gy += spacingV
			}
			groupsH := float32(0)
			for gi, gid := range emptyGroups {
				g := a.Get(gid)
				g.X = contentX
				g.W = contentW
				if !s.BorderCollapse {
					g.X += spacingH
					g.W -= 2 * spacingH
					if g.W < 0 {
						g.W = 0
					}
				}
				g.Y = gy
				g.H = groupHs[gi]
				gy += groupHs[gi]
				groupsH += groupHs[gi]
				if !s.BorderCollapse {
					gy += spacingV
				}
			}
			emptyTableSize(a, id, s, containingW, captionH)
			if captionContent > 0 && pctLen(a, s.Width, containingW) < 0 {
				a.Get(id).W = contentW
			}
			tableContentH := captionH + groupsH
			if !s.BorderCollapse {
				tableContentH += spacingV * float32(len(emptyGroups)+1)
			}
			if a.Get(id).H < tableContentH {
				a.Get(id).H = tableContentH
			}
			return a.Get(id).H, true
		}
		emptyTableSize(a, id, s, containingW, captionH)
		if captionContent > 0 && pctLen(a, s.Width, containingW) < 0 {
			a.Get(id).W = contentW
		}
		return a.Get(id).H, true
	}

	return 0, false
}

func tableVisibleGaps(a *Arena, id ObjectID, obj *Object, s *style.ComputedStyle, colCount int, mergedCols []bool, spacingH, contentW float32, verticalTable bool) (float32, float32, float32) {
	visibleCols := colCount
	collapsedForGaps := collapsedTableColumns(a, id, colCount)
	for i := 0; i < colCount; i++ {
		if (i < len(collapsedForGaps) && collapsedForGaps[i]) || (i < len(mergedCols) && mergedCols[i]) {
			visibleCols--
		}
	}
	gaps := spacingH * float32(visibleCols+1)
	available := contentW - gaps
	if s.BorderCollapse {
		available = contentW
	}
	flexSizedAvail := float32(-1)
	if !verticalTable && obj.flags&flagFlexSized != 0 && obj.W > 0 {
		flexSizedAvail = available
	}
	return gaps, available, flexSizedAvail
}

func clampTableAvailableWidth(a *Arena, obj *Object, s *style.ComputedStyle, containingW, available, flexSizedAvail float32, autoWidth, verticalTable bool, captionMinW, gaps, contentExtra float32) float32 {
	if flexSizedAvail > available {
		available = flexSizedAvail
	}
	if autoWidth && !verticalTable {
		if minW := resolveMinWidthFor(a, obj, containingW); minW > 0 {
			if s.BoxSizing == style.BoxSizingBorderBox {
				minW -= contentExtra
			}
			if minW > available {
				available = minW
			}
		}
		if maxW := resolveMaxWidthFor(a, obj, containingW); maxW >= 0 {
			if s.BoxSizing == style.BoxSizingBorderBox {
				maxW -= contentExtra
			}
			if maxW < 0 {
				maxW = 0
			}
			if available > maxW && flexSizedAvail < 0 {
				available = maxW
			}
		}
	}
	if autoWidth && !verticalTable && captionMinW > 0 {
		if floor := captionMinW - gaps; floor > available {
			available = floor
		}
	}
	if available < 0 {
		available = 0
	}
	return available
}

type rowBox struct{ y, h float32 }

func layoutTableRows(a *Arena, s *style.ComputedStyle, rows []tableRow, cells []tableCell, colX, colW []float32, colCount int, mergedCols []bool, contentX, contentY, captionH, spacingH, spacingV, available, gaps float32, verticalTable bool) ([]rowBox, []float32, []bool, []bool, float32, float32, bool, []bool) {
	placed := make([]rowBox, len(rows))
	reserved := make([]float32, len(rows))
	rowAuto := make([]bool, len(rows))
	rowHasContent := make([]bool, len(rows))
	cursor := contentY + captionH
	if !s.BorderCollapse {
		cursor += spacingV
	}
	maxContentBottom := float32(0)
	hasCollapsedRow := false
	collapsedRows := make([]bool, len(rows))
	for ri := range rows {
		rowY := cursor
		rowH := reserved[ri]
		rowObj := a.Get(rows[ri].id)
		collapsedRow := rowObj.Style != nil && rowObj.Style.Visibility == "collapse"
		if !collapsedRow && rowObj.Parent != 0 {
			if group := a.Get(rowObj.Parent); group.Style != nil && group.Style.Visibility == "collapse" {
				collapsedRow = true
			}
		}
		if collapsedRow {
			hasCollapsedRow = true
			collapsedRows[ri] = true
			rowH = 0
			for _, cid := range rows[ri].cells {
				cell := a.Get(cid)
				cell.X, cell.Y = contentX, rowY
				cell.W, cell.H = 0, 0
			}
			if rowObj.Style != nil {
				rowObj.X = contentX
				rowObj.W = available + gaps
				if !s.BorderCollapse {
					rowObj.X += spacingH
					rowObj.W -= 2 * spacingH
					if rowObj.W < 0 {
						rowObj.W = 0
					}
				}
				rowObj.Y = rowY
				rowObj.H = 0
			}
			placed[ri] = rowBox{rowY, 0}
			cursor = rowY
			continue
		}
		if rs := rowObj.Style; rs != nil && rs.Height >= 0 && rs.Height > rowH {
			rowInGroup := false
			if rowObj.Parent != 0 {
				if ps := a.Get(rowObj.Parent).Style; ps != nil {
					switch ps.Display {
					case style.DisplayTableRowGroup, style.DisplayTableHeaderGroup, style.DisplayTableFooterGroup:
						rowInGroup = true
					}
				}
			}
			if colCount > 0 || rowInGroup {
				rowH = rs.Height
			}
		}
		rowAuto[ri] = rowObj.Style == nil || rowObj.Style.Height < 0
		for _, cid := range rows[ri].cells {
			c := cellByRef(cells, cid)
			if c == nil || c.col >= colCount {
				continue
			}
			cell := a.Get(cid)
			cell.X = colX[c.col]
			cell.Y = rowY
			cellW := colW[c.col]
			visibleSpan := 0
			for col := c.col; col < c.col+c.colSpan && col < colCount; col++ {
				if col > c.col {
					cellW += colW[col]
				}
				if col >= len(mergedCols) || !mergedCols[col] {
					visibleSpan++
				}
			}
			if visibleSpan > 1 {
				cellW += spacingH * float32(visibleSpan-1)
			}
			if s.BorderCollapse {
				cellW += cell.Style.UsedBorderWidths()[1]
			}
			cellPctBase := available + gaps
			if !s.BorderCollapse {
				cellPctBase -= 2 * spacingH
			}
			if cellPctBase < 0 {
				cellPctBase = 0
			}
			resolveBoxSizes(a, cell, cellW, definiteH(a, cell.Parent))
			if cell.Style != nil {
				oldPadT, oldPadB := cell.PaddingTop, cell.PaddingBottom
				cell.PaddingLeft = pctLen(a, cell.Style.PaddingLeft, cellPctBase)
				cell.PaddingRight = pctLen(a, cell.Style.PaddingRight, cellPctBase)
				cell.PaddingTop = pctLen(a, cell.Style.PaddingTop, cellPctBase)
				cell.PaddingBottom = pctLen(a, cell.Style.PaddingBottom, cellPctBase)
				if cell.DefiniteH >= 0 && borderBoxHeight(a, cell.Style) {
					cell.DefiniteH -= (cell.PaddingTop + cell.PaddingBottom) - (oldPadT + oldPadB)
					if cell.DefiniteH < 0 {
						cell.DefiniteH = 0
					}
					cell.H = cell.DefiniteH
				}
			}
			if cell.DefiniteH >= 0 && c.rowSpan == 1 {
				rowAuto[ri] = false
			}
			cell.W = cellW - (cell.BorderLeft + cell.PaddingLeft + cell.PaddingRight + cell.BorderRight)
			if cell.W < 0 {
				cell.W = 0
				excess := cell.BorderLeft + cell.PaddingLeft + cell.PaddingRight + cell.BorderRight - cellW
				if excess > 0 {
					if cell.Style != nil && cell.Style.Direction == "rtl" {
						cut := excess
						if cut > cell.PaddingLeft {
							cut = cell.PaddingLeft
						}
						cell.PaddingLeft -= cut
						excess -= cut
						if excess > cell.PaddingRight {
							cell.PaddingRight = 0
						} else {
							cell.PaddingRight -= excess
						}
					} else {
						cut := excess
						if cut > cell.PaddingRight {
							cut = cell.PaddingRight
						}
						cell.PaddingRight -= cut
						excess -= cut
						if excess > cell.PaddingLeft {
							cell.PaddingLeft = 0
						} else {
							cell.PaddingLeft -= excess
						}
					}
				}
			}
			minCellH := float32(-1)
			if cell.DefiniteH >= 0 {
				minCellH = cell.DefiniteH
			}
			blockIntoSized(a, cid, cellW)
			inlineInto(a, cid)
			cell = a.Get(cid)
			if cell.DefiniteH < 0 {
				if cb := cellContentBottom(a, cid); cb > cell.H {
					cell.H = cb
				}
			}
			if verticalTable {
				if cb := cellContentBottom(a, cid); cb > maxContentBottom {
					maxContentBottom = cb
				}
			}
			if minCellH >= 0 {
				contentBottom := cellContentBottom(a, cid)
				clampedBelowDefinite := cell.H < minCellH
				if contentBottom > cell.H {
					savedH := cell.Style.Height
					savedCalcSet := cell.Style.HeightCalc.Set
					cell.Style.Height = -1
					cell.Style.HeightCalc.Set = false
					cell.DefiniteH = -1
					cell.H = 0
					blockIntoSized(a, cid, cellW)
					inlineInto(a, cid)
					cell = a.Get(cid)
					cell.Style.Height = savedH
					cell.Style.HeightCalc.Set = savedCalcSet
					if clampedBelowDefinite && cell.H < contentBottom {
						cell.H = contentBottom
					}
					if cell.H < minCellH {
						cell.H = minCellH
					}
					cell.DefiniteH = minCellH
				}
			}
			if c.rowSpan == 1 && cell.H > 0 {
				rowHasContent[ri] = true
			}
			c.usedH = cell.H
			if s.BorderCollapse {
				cell.BorderRight = 0
				cell.BorderBottom = 0
			}
			h := cell.MarginTop + cell.BorderH() + cell.MarginBottom
			if c.rowSpan == 1 && h > rowH {
				rowH = h
			}
		}
		placed[ri] = rowBox{rowY, rowH}
		if row := a.Get(rows[ri].id); row.Style != nil {
			row.X = contentX
			row.W = available + gaps
			if !s.BorderCollapse {
				row.X += spacingH
				row.W -= 2 * spacingH
				if row.W < 0 {
					row.W = 0
				}
			}
			row.Y = rowY
			row.H = rowH
		}
		cursor = rowY + rowH + spacingV
	}

	return placed, reserved, rowAuto, rowHasContent, cursor, maxContentBottom, hasCollapsedRow, collapsedRows
}

func tableRowGroupRanges(a *Arena, rows []tableRow, tableBaseH float32) (map[ObjectID]int, map[ObjectID]int, map[ObjectID]float32) {
	groupStart := make(map[ObjectID]int)
	groupEnd := make(map[ObjectID]int)
	for i := range rows {
		parent := a.Get(rows[i].id).Parent
		if parent == 0 {
			continue
		}
		ps := a.Get(parent).Style
		if ps == nil {
			continue
		}
		switch ps.Display {
		case style.DisplayTableRowGroup, style.DisplayTableHeaderGroup, style.DisplayTableFooterGroup:
			if _, ok := groupStart[parent]; !ok {
				groupStart[parent] = i
			}
			groupEnd[parent] = i
		}
	}
	groupResolved := make(map[ObjectID]float32)
	for gid := range groupStart {
		resolved := resolveBoxHeight(a, a.Get(gid).Style, tableBaseH)
		if resolved >= 0 && hasPctHeight(a.Get(gid).Style) && tableBaseH >= 0 && resolved > tableBaseH {
			resolved = tableBaseH
		}
		groupResolved[gid] = resolved
	}
	return groupStart, groupEnd, groupResolved
}

func tableRowDistInfos(a *Arena, rows []tableRow, cells []tableCell, baseHeights []float32, rowHasContent, rowAuto []bool, groupResolved map[ObjectID]float32, tableBaseH float32) []rowDistInfo {
	rowInfos := make([]rowDistInfo, len(rows))
	for i := range rows {
		parent := a.Get(rows[i].id).Parent
		base := tableBaseH
		if gr, ok := groupResolved[parent]; ok && gr >= 0 {
			base = gr
		}
		trStyle := a.Get(rows[i].id).Style
		trResolved := resolveBoxHeight(a, trStyle, base)
		info := rowDistInfo{baseH: baseHeights[i], hasContent: rowHasContent[i], pctTarget: -1, tbodyGroup: true}
		if trResolved >= 0 {
			if hasPctHeight(trStyle) {
				info.pctTarget = trResolved
				info.pctExact = true
			} else {
				info.fixedSpec = true
			}
		}
		if gr, ok := groupResolved[parent]; ok && gr >= 0 {
			info.groupSpec = true
			if hasPctHeight(a.Get(parent).Style) {
				info.pctExact = true
			} else {
				info.fixedSpec = true
			}
		}
		info.constrained = !rowAuto[i] || trResolved >= 0
		for _, cid := range rows[i].cells {
			cc := cellByRef(cells, cid)
			if cc == nil || cc.rowSpan != 1 {
				continue
			}
			cs := a.Get(cid).Style
			if cs == nil {
				continue
			}
			if a.Get(cid).DefiniteH >= 0 {
				if hasPctHeight(cs) {
					info.pctExact = true
					if info.pctTarget < 0 {
						info.pctTarget = a.Get(cid).DefiniteH
					}
				} else {
					info.fixedSpec = true
				}
			}
		}
		for pid := parent; pid != 0; pid = a.Get(pid).Parent {
			if ps := a.Get(pid).Style; ps != nil {
				if ps.Display == style.DisplayTableHeaderGroup || ps.Display == style.DisplayTableFooterGroup {
					info.tbodyGroup = false
					break
				}
				if ps.Display == style.DisplayTableRowGroup {
					break
				}
			}
		}
		rowInfos[i] = info
	}
	return rowInfos
}

func tableSpanDistInfos(a *Arena, cells []tableCell, rowInfos []rowDistInfo) ([]rowDistInfo, []rowDistInfo, []int) {
	for i := range cells {
		if cells[i].rowSpan > 1 && cells[i].row >= 0 && cells[i].row < len(rowInfos) {
			rowInfos[cells[i].row].origin = true
		}
	}
	constrainedInfos := make([]rowDistInfo, len(rowInfos))
	for i := range rowInfos {
		constrainedInfos[i] = rowInfos[i]
		if rowInfos[i].groupSpec {
			constrainedInfos[i].constrained = true
		}
	}
	spanInfos := make([]rowDistInfo, len(constrainedInfos))
	for i := range constrainedInfos {
		spanInfos[i] = constrainedInfos[i]
		spanInfos[i].pctTarget = -1
	}
	spanOrder := make([]int, 0, len(cells))
	for i := range cells {
		if cells[i].rowSpan > 1 {
			spanOrder = append(spanOrder, i)
		}
	}
	sort.SliceStable(spanOrder, func(x, y int) bool {
		cx, cy := &cells[spanOrder[x]], &cells[spanOrder[y]]
		ex, ey := cx.row+cx.rowSpan, cy.row+cy.rowSpan
		xInY := cx.row >= cy.row && ex <= ey && (cx.row != cy.row || ex != ey)
		yInX := cy.row >= cx.row && ey <= ex && (cx.row != cy.row || ex != ey)
		if xInY != yInX {
			return xInY
		}
		if cx.row != cy.row {
			return cx.row < cy.row
		}
		return cellOuterH(a, cx.id) > cellOuterH(a, cy.id)
	})
	return constrainedInfos, spanInfos, spanOrder
}

func distributeTableSpanRows(a *Arena, rows []tableRow, cells []tableCell, spanOrder []int, groupEnd map[ObjectID]int, collapsedRows []bool, rowHeights []float32, spanInfos []rowDistInfo, spacingV float32) {
	for _, ci := range spanOrder {
		c := &cells[ci]
		end := c.row + c.rowSpan
		if end > len(rows) {
			end = len(rows)
		}
		if ge, ok := groupEnd[a.Get(rows[c.row].id).Parent]; ok && ge+1 < end {
			end = ge + 1
		}
		if end <= c.row {
			continue
		}
		spanHasCollapsed := false
		for r := c.row; r < end; r++ {
			if collapsedRows[r] {
				spanHasCollapsed = true
			}
		}
		if spanHasCollapsed {
			continue
		}
		need := cellOuterH(a, c.id)
		have := spacingV * float32(end-c.row-1)
		for r := c.row; r < end; r++ {
			have += rowHeights[r]
		}
		if need <= have {
			continue
		}
		idx := make([]int, 0, end-c.row)
		for r := c.row; r < end; r++ {
			idx = append(idx, r)
		}
		distributeRowDeficit(rowHeights, idx, need-have, spanInfos, c.row, true, a.Get(c.id).H > 0, false, true, true)
	}
}

func distributeTableGroupRows(groupStart, groupEnd map[ObjectID]int, groupResolved map[ObjectID]float32, collapsedRows []bool, rowHeights []float32, rowInfos []rowDistInfo) {
	for gid, start := range groupStart {
		end := groupEnd[gid]
		target := groupResolved[gid]
		if target < 0 {
			continue
		}
		total := float32(0)
		var idx []int
		for i := start; i <= end; i++ {
			if collapsedRows[i] {
				continue
			}
			total += rowHeights[i]
			idx = append(idx, i)
		}
		if target <= total {
			continue
		}
		distributeRowDeficit(rowHeights, idx, target-total, rowInfos, -1, false, false, false, true, true)
	}
}

func distributeTableEffectiveHeight(s *style.ComputedStyle, rows []tableRow, rowHeights []float32, collapsedRows []bool, hasCollapsedRow bool, constrainedInfos []rowDistInfo, effectiveH, captionH, spacingV float32) {
	if effectiveH > 0 && len(rows) > 0 {
		target := effectiveH - captionH
		live := len(rows)
		if hasCollapsedRow {
			for _, collapsed := range collapsedRows {
				if collapsed {
					target -= effectiveH / float32(len(rows))
					live--
				}
			}
		}
		if !s.BorderCollapse {
			target -= spacingV * float32(live+1)
		}
		if target < 0 {
			target = 0
		}
		rowTotal := float32(0)
		for _, h := range rowHeights {
			rowTotal += h
		}
		if live > 0 && target > rowTotal {
			var idx []int
			for i := range rowHeights {
				if !collapsedRows[i] {
					idx = append(idx, i)
				}
			}
			distributeRowDeficit(rowHeights, idx, target-rowTotal, constrainedInfos, -1, false, false, true, false, false)
		}
	}
}

func placeFinalTableRows(a *Arena, rows []tableRow, placed []rowBox, rowHeights []float32, collapsedRows []bool, contentY, captionH, spacingV, cursor float32, borderCollapse bool) float32 {
	rowY := contentY + captionH
	if !borderCollapse {
		rowY += spacingV
	}
	for i := range rows {
		if old := placed[i].y; old != rowY {
			shiftSubtree(a, rows[i].id, 0, rowY-old)
		}
		placed[i] = rowBox{rowY, rowHeights[i]}
		row := a.Get(rows[i].id)
		row.Y = rowY
		row.H = rowHeights[i]
		rowY += rowHeights[i]
		if !collapsedRows[i] {
			rowY += spacingV
		}
	}
	if len(rows) > 0 {
		cursor = rowY
	}
	return cursor
}

func placeTableRowGroups(a *Arena, groupStart, groupEnd map[ObjectID]int, placed []rowBox, contentX, available, gaps, spacingH float32, borderCollapse bool) {
	for gid, start := range groupStart {
		end := groupEnd[gid]
		g := a.Get(gid)
		g.Y = placed[start].y
		g.H = placed[end].y + placed[end].h - g.Y
		g.X = contentX
		g.W = available + gaps
		if !borderCollapse {
			g.X += spacingH
			g.W -= 2 * spacingH
			if g.W < 0 {
				g.W = 0
			}
		}
	}

}

func tableRowsBounds(placed []rowBox, contentY, captionH, spacingV float32, borderCollapse bool) (float32, float32) {
	rowsTop := contentY + captionH
	if !borderCollapse {
		rowsTop += spacingV
	}
	rowsBottom := rowsTop
	if len(placed) > 0 {
		rowsBottom = placed[len(placed)-1].y + placed[len(placed)-1].h
	}
	rowsH := rowsBottom - rowsTop
	if rowsH < 0 {
		rowsH = 0
	}
	return rowsTop, rowsH
}

func positionEmptyTableGroups(a *Arena, parentID ObjectID, groupStart map[ObjectID]int, contentX, rowsTop, spacingH float32, borderCollapse bool) {
	for kid := a.Get(parentID).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil {
			continue
		}
		switch k.Style.Display {
		case style.DisplayTableRowGroup, style.DisplayTableHeaderGroup, style.DisplayTableFooterGroup:
			if _, ok := groupStart[kid]; !ok {
				k.X = contentX
				k.Y = rowsTop
				k.W = 0
				k.H = 0
				if !borderCollapse {
					k.X += spacingH
				}
			}
		case style.DisplayTableColumnGroup, style.DisplayTableColumn, style.DisplayTableCaption:
			// skip
		default:
			// anonymous wrappers etc - recurse
			positionEmptyTableGroups(a, kid, groupStart, contentX, rowsTop, spacingH, borderCollapse)
		}
	}
}

func growTableCellsToSpans(a *Arena, s *style.ComputedStyle, rows []tableRow, cells []tableCell, placed []rowBox, groupEnd map[ObjectID]int, collapsedRows []bool, colW []float32, mergedCols []bool, colCount int, spacingH, spacingV float32) []float32 {
	alignGrow := make([]float32, len(cells))
	for i := range cells {
		c := &cells[i]
		last := c.row + c.rowSpan
		if last > len(rows) {
			last = len(rows)
		}
		if c.row >= 0 && c.row < len(rows) {
			if ge, ok := groupEnd[a.Get(rows[c.row].id).Parent]; ok && ge+1 < last {
				last = ge + 1
			}
		}
		if last <= c.row {
			continue
		}
		box := placed[last-1].y + placed[last-1].h - placed[c.row].y
		if !s.BorderCollapse {
			box += spacingV * float32(last-c.row-1)
		}
		cell := a.Get(c.id)
		inner := box - cell.MarginTop - cell.MarginBottom - cell.PaddingTop - cell.PaddingBottom -
			cell.BorderTop - cell.BorderBottom
		if inner < 0 {
			inner = 0
		}
		spanHasCollapsed := false
		for r := c.row; r < last; r++ {
			if collapsedRows[r] {
				spanHasCollapsed = true
			}
		}
		pctH := cell.Style != nil && isPctLength(cell.Style.Height)
		if inner <= cell.H && !spanHasCollapsed && !pctH {
			continue
		}
		if inner < 0 {
			inner = 0
		}
		grow := inner - cell.H
		cell.H = inner
		if grow != 0 && !spanHasCollapsed && c.col >= 0 && c.col < colCount && cellHasNonReplacedPctHeight(a, c.id) {
			cellW := colW[c.col]
			visibleSpan := 0
			for col := c.col; col < c.col+c.colSpan && col < colCount; col++ {
				if col > c.col {
					cellW += colW[col]
				}
				if col >= len(mergedCols) || !mergedCols[col] {
					visibleSpan++
				}
			}
			if visibleSpan > 1 {
				cellW += spacingH * float32(visibleSpan-1)
			}
			if s.BorderCollapse && cell.Style != nil {
				cellW += cell.Style.UsedBorderWidths()[1]
			}
			cell.DefiniteH = inner
			blockIntoSized(a, c.id, cellW)
			inlineInto(a, c.id)
			cell = a.Get(c.id)
			cell.H = inner
			cell.DefiniteH = inner
		}
		alignGrow[i] = grow
	}
	return alignGrow
}

func alignTableCellContents(a *Arena, rows []tableRow, cells []tableCell, placed []rowBox, collapsedRows []bool, alignGrow []float32) {
	for i := range cells {
		c := &cells[i]
		if c.row < 0 || c.row >= len(rows) || collapsedRows[c.row] {
			continue
		}
		cell := a.Get(c.id)
		if cell.Style == nil {
			continue
		}
		rowStyle := a.Get(rows[c.row].id).Style
		class := cellVAClass(cell.Style, rowStyle)
		if c.rowSpan > 1 {
			if class == cellVAMiddle || class == cellVABaseline {
				if alignGrow[i] > 0 && c.usedH > 0 {
					shiftCellContent(a, c.id, alignGrow[i]/2)
				}
			} else if class == cellVABottom && alignGrow[i] > 0 {
				shiftCellContent(a, c.id, alignGrow[i])
			}
			continue
		}
		switch class {
		case cellVAMiddle:
			if alignGrow[i] > 0 && c.usedH > 0 {
				shiftCellContent(a, c.id, alignGrow[i]/2)
			}
		case cellVABottom:
			if alignGrow[i] > 0 && c.usedH > 0 {
				shiftCellContent(a, c.id, alignGrow[i])
			}
		case cellVABaseline:
			rowBase := float32(0)
			found := false
			for j := range cells {
				other := &cells[j]
				if other.row != c.row || other.rowSpan != 1 {
					continue
				}
				otherCell := a.Get(other.id)
				if otherCell.Style == nil || cellVAClass(otherCell.Style, rowStyle) != cellVABaseline {
					continue
				}
				off := otherCell.Y - placed[c.row].y
				if base, ok := tableCellFirstBaseline(a, other.id); ok {
					off += base
				} else {
					off += otherCell.BorderH() - otherCell.BorderBottom - otherCell.PaddingBottom
				}
				if !found || off > rowBase {
					rowBase, found = off, true
				}
			}
			if found {
				off := cell.Y - placed[c.row].y
				if base, ok := tableCellFirstBaseline(a, c.id); ok {
					off += base
				} else {
					off += cell.BorderH() - cell.BorderBottom - cell.PaddingBottom
				}
				if shift := rowBase - off; shift > 0 {
					shiftCellContent(a, c.id, shift)
				}
			}
		}
	}

}

func tableFinalHeight(obj *Object, cursor, contentY, maxContentBottom, minH, maxH float32, verticalTable bool) float32 {
	height := cursor - contentY
	if verticalTable {
		if h := obj.DefiniteH; h >= 0 && h >= maxContentBottom {
			height = h
		}
	}
	if minH > 0 && height < minH {
		height = minH
	}
	if maxH >= 0 && height > maxH {
		height = maxH
	}

	return height
}

func layoutVerticalTableBlock(a *Arena, id ObjectID, obj *Object, s *style.ComputedStyle, rows []tableRow, cells []tableCell, groupStart, groupEnd map[ObjectID]int, collapsedRows, collapsedCols []bool, contentX, rowsTop, spacingH, spacingV float32, colCount int, containingW, height, minH, maxH, available, gaps float32) (float32, float32) {
	rowBlock := make([]float32, len(rows))
	for j := range rows {
		if collapsedRows[j] {
			continue
		}
		if rs := a.Get(rows[j].id).Style; rs != nil {
			if w := resolveBoxWidth(a, rs, containingW); w >= 0 {
				rowBlock[j] = w
				continue
			}
		}
		for i := range cells {
			c := &cells[i]
			if c.id == 0 || c.row != j || c.rowSpan != 1 || c.colSpan != 1 {
				continue
			}
			if w := a.Get(c.id).BorderW(); w > rowBlock[j] {
				rowBlock[j] = w
			}
		}
	}
	colInline := make([]float32, colCount)
	colContentInline := make([]float32, colCount)
	colSpecH := make([]float32, colCount)
	for i := range colSpecH {
		colSpecH[i] = -1
	}
	vtIndex := 0
	var vtWalk func(pid ObjectID)
	vtWalk = func(pid ObjectID) {
		for kid := a.Get(pid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil {
				continue
			}
			colSpecOf := func(st *style.ComputedStyle) float32 {
				if st.Height >= 0 && !st.HeightCalc.Set {
					return st.Height
				}
				return resolveBoxHeight(a, st, a.Get(id).DefiniteH)
			}
			switch k.Style.Display {
			case style.DisplayTableColumn:
				span := tableSpan(a, kid, "span")
				if span < 1 {
					span = 1
				}
				spec := colSpecOf(k.Style)
				for vi := 0; vi < span; vi++ {
					if vtIndex < colCount && spec > colSpecH[vtIndex] {
						colSpecH[vtIndex] = spec
					}
					vtIndex++
				}
			case style.DisplayTableColumnGroup:
				hasCols := false
				for c := k.FirstKid; c != 0; c = a.Get(c).NextSibling {
					if cs := a.Get(c).Style; cs != nil && (cs.Display == style.DisplayTableColumn || cs.Display == style.DisplayTableColumnGroup) {
						hasCols = true
						break
					}
				}
				if hasCols {
					vtWalk(kid)
					continue
				}
				span := tableSpan(a, kid, "span")
				if span < 1 {
					span = 1
				}
				spec := colSpecOf(k.Style)
				for vi := 0; vi < span; vi++ {
					if vtIndex < colCount && spec > colSpecH[vtIndex] {
						colSpecH[vtIndex] = spec
					}
					vtIndex++
				}
			}
		}
	}
	vtWalk(id)
	for i := 0; i < colCount; i++ {
		if i < len(collapsedCols) && collapsedCols[i] {
			continue
		}
		if colSpecH[i] >= 0 {
			colInline[i] = colSpecH[i]
			colContentInline[i] = colSpecH[i]
			continue
		}
		for ci := range cells {
			c := &cells[ci]
			if c.id == 0 || c.col != i || c.colSpan != 1 || c.rowSpan != 1 {
				continue
			}
			if h := a.Get(c.id).BorderH(); h > colInline[i] {
				colInline[i] = h
			}
			cell := a.Get(c.id)
			ch := cellContentBottom(a, c.id) + cell.PaddingTop + cell.PaddingBottom + cell.BorderTop + cell.BorderBottom
			if ch > colContentInline[i] {
				colContentInline[i] = ch
			}
		}
	}
	vtGridX := contentX + spacingH
	vtGridY := rowsTop
	rowOff := make([]float32, len(rows))
	vtVisibleRows := 0
	vtTotalW := float32(0)
	for j := range rows {
		if collapsedRows[j] {
			if j > 0 {
				rowOff[j] = rowOff[j-1] + rowBlock[j-1]
			}
			continue
		}
		if j > 0 && vtVisibleRows > 0 {
			rowOff[j] = rowOff[j-1] + rowBlock[j-1] + spacingH
			vtTotalW += spacingH
		} else if j > 0 {
			rowOff[j] = rowOff[j-1] + rowBlock[j-1]
		}
		vtVisibleRows++
		vtTotalW += rowBlock[j]
	}
	colOff := make([]float32, colCount)
	vtVisibleCols := 0
	vtTotalH := float32(0)
	for i := 0; i < colCount; i++ {
		collapsed := i < len(collapsedCols) && collapsedCols[i]
		if collapsed {
			if i > 0 {
				colOff[i] = colOff[i-1] + colInline[i-1]
			}
			continue
		}
		if i > 0 && vtVisibleCols > 0 {
			colOff[i] = colOff[i-1] + colInline[i-1] + spacingV
			vtTotalH += spacingV
		} else if i > 0 {
			colOff[i] = colOff[i-1] + colInline[i-1]
		}
		vtVisibleCols++
		vtTotalH += colInline[i]
	}
	vtContentH := float32(0)
	for i := 0; i < colCount; i++ {
		if i < len(collapsedCols) && collapsedCols[i] {
			continue
		}
		vtContentH += colContentInline[i]
	}
	if vtVisibleCols > 1 {
		vtContentH += spacingV * float32(vtVisibleCols-1)
	}
	if vtVisibleCols > 0 {
		vtContentH += 2 * spacingV
	}
	rowBandX := make([]float32, len(rows))
	blockRev := verticalBlockReverse(s)
	for j := range rows {
		rowBandX[j] = vtGridX + rowOff[j]
		if blockRev {
			rowBandX[j] = vtGridX + vtTotalW - rowOff[j] - rowBlock[j]
		}
	}
	colBandY := make([]float32, colCount)
	inlineRev := verticalInlineReverse(s)
	for i := 0; i < colCount; i++ {
		colBandY[i] = vtGridY + colOff[i]
		if inlineRev {
			colBandY[i] = vtGridY + vtTotalH - colOff[i] - colInline[i]
		}
	}
	for i := range cells {
		c := &cells[i]
		if c.id == 0 || c.row < 0 || c.col < 0 || c.row >= len(rows) || c.col >= colCount {
			continue
		}
		cell := a.Get(c.id)
		if cell.Style == nil || cell.Style.Display == style.DisplayNone {
			continue
		}
		vtNW := float32(0)
		vtVisR := 0
		for r := c.row; r < c.row+c.rowSpan && r < len(rows); r++ {
			vtNW += rowBlock[r]
			if !collapsedRows[r] {
				vtVisR++
			}
		}
		if vtVisR > 1 {
			vtNW += spacingH * float32(vtVisR-1)
		}
		vtNH := float32(0)
		vtVisC := 0
		for ci := c.col; ci < c.col+c.colSpan && ci < colCount; ci++ {
			vtNH += colInline[ci]
			if ci >= len(collapsedCols) || !collapsedCols[ci] {
				vtVisC++
			}
		}
		if vtVisC > 1 {
			vtNH += spacingV * float32(vtVisC-1)
		}
		vtNX := rowBandX[c.row]
		vtNY := colBandY[c.col]
		vtDX := vtNX - cell.X
		vtDY := vtNY - cell.Y
		cell.X, cell.Y = vtNX, vtNY
		cell.W = vtNW - cell.PaddingLeft - cell.PaddingRight - cell.BorderLeft - cell.BorderRight
		if cell.W < 0 {
			cell.W = 0
		}
		cell.H = vtNH - cell.PaddingTop - cell.PaddingBottom - cell.BorderTop - cell.BorderBottom
		if cell.H < 0 {
			cell.H = 0
		}
		if vtDX != 0 || vtDY != 0 {
			for kid := cell.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
				shiftSubtree(a, kid, vtDX, vtDY)
			}
		}
	}
	for j := range rows {
		row := a.Get(rows[j].id)
		row.X = rowBandX[j]
		row.W = rowBlock[j]
		row.Y = vtGridY
		row.H = vtTotalH
	}
	for gid, start := range groupStart {
		end := groupEnd[gid]
		g := a.Get(gid)
		vtMinX, vtMaxX := rowBandX[start], rowBandX[start]+rowBlock[start]
		for j := start + 1; j <= end; j++ {
			if rowBandX[j] < vtMinX {
				vtMinX = rowBandX[j]
			}
			if rowBandX[j]+rowBlock[j] > vtMaxX {
				vtMaxX = rowBandX[j] + rowBlock[j]
			}
		}
		g.X = vtMinX
		g.W = vtMaxX - vtMinX
		g.Y = vtGridY
		g.H = vtTotalH
	}
	vtColIndex := 0
	var vtPlaceCols func(pid ObjectID)
	vtPlaceCols = func(pid ObjectID) {
		for kid := a.Get(pid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil {
				continue
			}
			vtSpanOf := func() (int, int) {
				st := vtColIndex
				en := st
				for c := k.FirstKid; c != 0; c = a.Get(c).NextSibling {
					cs := a.Get(c).Style
					if cs != nil && cs.Display == style.DisplayTableColumn {
						sp := tableSpan(a, c, "span")
						if sp < 1 {
							sp = 1
						}
						en += sp
					}
				}
				return st, en
			}
			switch k.Style.Display {
			case style.DisplayTableColumn:
				span := tableSpan(a, kid, "span")
				if span < 1 {
					span = 1
				}
				if vtColIndex < colCount {
					vtH := float32(0)
					vtVis := 0
					for ci := vtColIndex; ci < vtColIndex+span && ci < colCount; ci++ {
						vtH += colInline[ci]
						if ci >= len(collapsedCols) || !collapsedCols[ci] {
							vtVis++
						}
					}
					if vtVis > 1 {
						vtH += spacingV * float32(vtVis-1)
					}
					k.X = vtGridX
					k.W = vtTotalW
					k.Y = colBandY[vtColIndex]
					k.H = vtH
				}
				vtColIndex += span
			case style.DisplayTableColumnGroup:
				vtStart, vtEnd := vtSpanOf()
				vtPlaceCols(kid)
				if vtEnd == vtStart {
					span := tableSpan(a, kid, "span")
					if span < 1 {
						span = 1
					}
					vtEnd = vtColIndex + span
					vtColIndex = vtEnd
				}
				if vtStart < colCount && vtEnd > vtStart {
					vtH := float32(0)
					vtVis := 0
					for ci := vtStart; ci < vtEnd && ci < colCount; ci++ {
						vtH += colInline[ci]
						if ci >= len(collapsedCols) || !collapsedCols[ci] {
							vtVis++
						}
					}
					if vtVis > 1 {
						vtH += spacingV * float32(vtVis-1)
					}
					k.X = vtGridX
					k.W = vtTotalW
					k.Y = colBandY[vtStart]
					k.H = vtH
				}
			}
		}
	}
	vtPlaceCols(id)
	height = vtTotalH + 2*spacingV
	if dh := a.Get(id).DefiniteH; dh >= 0 && dh >= vtContentH {
		height = dh
	}
	if minH > 0 && height < minH {
		height = minH
	}
	if maxH >= 0 && height > maxH {
		height = maxH
	}
	available = vtTotalW + 2*spacingH - gaps
	return height, available
}
