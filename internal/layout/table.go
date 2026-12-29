package layout

import "github.com/vyquocvu/goosie/internal/style"

type tableCell struct {
	id               ObjectID
	row, col         int
	rowSpan, colSpan int
	minW, maxW       float32
	maxWCons         float32
	fixedW           float32
	pctW             float32
	usedH            float32
}

type tableRow struct {
	id    ObjectID
	cells []ObjectID
}

func cellHasNonReplacedPctHeight(a *Arena, id ObjectID) bool {
	obj := a.Get(id)
	if obj == nil {
		return false
	}
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k == nil || k.Style == nil {
			continue
		}
		if isReplacedElement(k) {
			continue
		}
		s := k.Style
		if isPctLength(s.Height) || s.HeightCalc.FuncHasPercent() ||
			isPctLength(s.MinHeight) || s.MinHeightCalc.FuncHasPercent() ||
			isPctLength(s.MaxHeight) && s.MaxHeight >= 0 {
			return true
		}
		if cellHasNonReplacedPctHeight(a, kid) {
			return true
		}
	}
	return false
}

func layoutTable(a *Arena, id ObjectID, containingW float32) float32 {
	obj := a.Get(id)
	s := obj.Style
	contentX := obj.X + obj.BorderLeft + obj.PaddingLeft
	contentY := obj.Y + obj.BorderTop + obj.PaddingTop
	verticalTable := flexWritingVertical(s)
	contentW := obj.W
	if (contentW <= 0 && resolveBoxWidth(a, s, containingW) < 0) || verticalTable {
		contentW = containingW - obj.BorderLeft - obj.PaddingLeft - obj.PaddingRight - obj.BorderRight
	}
	if contentW < 0 {
		contentW = 0
	}
	spacingH, spacingV := s.BorderSpacingH, s.BorderSpacingV
	if s.BorderCollapse {
		spacingH, spacingV = 0, 0
	}

	contentExtra := obj.BorderLeft + obj.BorderRight + obj.PaddingLeft + obj.PaddingRight
	contentW, captionContent, captionMinW := tableCaptionPreferredWidths(a, id, obj, s, containingW, contentW, contentExtra)
	captionInlineBase := float32(-1)
	if verticalTable {
		captionInlineBase = a.Get(id).DefiniteH
	}
	captionH, contentW, bottomCaptions := layoutTableCaptions(a, id, obj, s, contentX, contentY, contentW, verticalTable, captionInlineBase)
	var rows []tableRow
	wrapAnonymousTableBoxes(a, id)
	collectRows(a, id, &rows)
	colCount := 0
	cells := buildTableGrid(a, rows, &colCount)

	autoWidth := pctLen(a, s.Width, containingW) < 0
	intrinsicContainingW := containingW
	if autoWidth {
		intrinsicContainingW = 0
	}
	fixedLayout, firstFixedRow := tableFixedLayoutFirstRow(a, rows, s, verticalTable)
	colMin, colMax, colFixed := columnExtents(a, id, cells, colCount, spacingH, s.BorderCollapse, intrinsicContainingW, firstFixedRow)
	colMin, colMax, colFixed, colCount = floorColWidths(a, id, colMin, colMax, colFixed, colCount, intrinsicContainingW)
	if colCount == 0 {
		if resolveBoxWidth(a, s, containingW) < 0 && s.WidthIntrinsic == style.IntrinsicSizeNone {
			spacingH = 0
		}
		if resolveBoxHeight(a, s, definiteH(a, obj.Parent)) < 0 && obj.DefiniteH < 0 {
			spacingV = 0
		}
	}
	mergedCols := mergedEmptyCols(a, id, cells, colCount, intrinsicContainingW, !s.BorderCollapse && !fixedLayout)
	for i := range mergedCols {
		if mergedCols[i] && i < len(colMin) {
			colMin[i] = 0
			colMax[i] = 0
		}
	}
	colRightBorder, colRightStyle := adjustCollapsedColBorders(a, id, rows, cells, colCount, autoWidth, s, colMin, colMax)
	minH, maxH, effectiveH := tableEffectiveBaseHeight(a, obj, s)
	tableBaseH := effectiveH
	if h, done := layoutEmptyTable(a, id, s, rows, containingW, contentW, contentX, contentY, captionH, captionContent, spacingH, spacingV, effectiveH, tableBaseH); done {
		return h
	}
	gaps, available, flexSizedAvail := tableVisibleGaps(a, id, obj, s, colCount, mergedCols, spacingH, contentW, verticalTable)
	percent, fixedSpec, fixedPct, fixedPctChrome, _, available := resolveTableAvailableWidth(a, id, obj, s, cells, colCount, colMin, colMax, colFixed, mergedCols, fixedLayout, firstFixedRow, spacingH, intrinsicContainingW, available, gaps, contentW, containingW, captionContent, contentExtra, autoWidth, verticalTable)
	available = clampTableAvailableWidth(a, obj, s, containingW, available, flexSizedAvail, autoWidth, verticalTable, captionMinW, gaps, contentExtra)
	colW, available := assignTableColumns(a, id, cells, colCount, colMin, colMax, colFixed, mergedCols, percent, fixedSpec, fixedPct, fixedPctChrome, available, intrinsicContainingW, fixedLayout)
	collapsedCols, available := zeroCollapsedTableColumns(a, id, colW, colCount, autoWidth, available)
	contentX = applyTableAutoMargins(a, id, obj, s, available, gaps, containingW, contentX)
	contentX = applyTableCenterCentering(a, obj, s, available, gaps, containingW, contentX, autoWidth)
	colX := tableColumnXPositions(contentX, spacingH, colW, colCount, collapsedCols, mergedCols, s.BorderCollapse)
	available, captionW := tableCaptionWidth(a, id, obj, s, available, gaps, verticalTable, autoWidth)
	captionH = layoutSizedTableCaptions(a, obj, s, contentX, contentY, available, gaps, captionW, captionInlineBase, verticalTable)
	placed, _, rowAuto, rowHasContent, cursor, maxContentBottom, hasCollapsedRow, collapsedRows := layoutTableRows(a, s, rows, cells, colX, colW, colCount, mergedCols, contentX, contentY, captionH, spacingH, spacingV, available, gaps, verticalTable)
	rowHeights := tableRowHeightsWithCollapsedBorders(a, id, obj, s, rows, cells, placed)
	baseHeights := make([]float32, len(rowHeights))
	copy(baseHeights, rowHeights)
	groupStart, groupEnd, groupResolved := tableRowGroupRanges(a, rows, tableBaseH)
	rowInfos := tableRowDistInfos(a, rows, cells, baseHeights, rowHasContent, rowAuto, groupResolved, tableBaseH)
	constrainedInfos, spanInfos, spanOrder := tableSpanDistInfos(a, cells, rowInfos)
	distributeTableSpanRows(a, rows, cells, spanOrder, groupEnd, collapsedRows, rowHeights, spanInfos, spacingV)
	distributeTableGroupRows(groupStart, groupEnd, groupResolved, collapsedRows, rowHeights, rowInfos)
	distributeTableEffectiveHeight(s, rows, rowHeights, collapsedRows, hasCollapsedRow, constrainedInfos, effectiveH, captionH, spacingV)
	cursor = placeFinalTableRows(a, rows, placed, rowHeights, collapsedRows, contentY, captionH, spacingV, cursor, s.BorderCollapse)
	placeTableRowGroups(a, groupStart, groupEnd, placed, contentX, available, gaps, spacingH, s.BorderCollapse)
	rowsTop, rowsH := tableRowsBounds(placed, contentY, captionH, spacingV, s.BorderCollapse)
	layoutTableColumns(a, id, colX, colW, spacingH, s.BorderCollapse, collapsedCols, mergedCols, rowsTop, rowsH)

	positionEmptyTableGroups(a, id, groupStart, contentX, rowsTop, spacingH, s.BorderCollapse)
	alignGrow := growTableCellsToSpans(a, s, rows, cells, placed, groupEnd, collapsedRows, colW, mergedCols, colCount, spacingH, spacingV)
	alignTableCellContents(a, rows, cells, placed, collapsedRows, alignGrow)
	cursor = layoutBottomTableCaptions(a, obj, s, bottomCaptions, contentX, cursor, available, gaps, captionW, captionInlineBase, verticalTable)
	height := tableFinalHeight(obj, cursor, contentY, maxContentBottom, minH, maxH, verticalTable)
	if verticalTable && len(rows) > 0 && colCount > 0 && captionH == 0 && len(bottomCaptions) == 0 {
		height, available = layoutVerticalTableBlock(a, id, obj, s, rows, cells, groupStart, groupEnd, collapsedRows, collapsedCols, contentX, rowsTop, spacingH, spacingV, colCount, containingW, height, minH, maxH, available, gaps)
	}
	applyCollapsedTableBorders(a, id, obj, s, rows, cells, colCount, available, gaps, height, containingW, colRightBorder, colRightStyle, verticalTable)
	return height
}
