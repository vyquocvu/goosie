package layout

import (
	"sort"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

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

func fixVerticalCaptionBox(a *Arena, id ObjectID, inlineBase, containingW float32) {
	k := a.Get(id)
	if k == nil || k.Style == nil {
		return
	}
	s := k.Style
	if inlineBase >= 0 {
		oldPadL, oldPadR := k.PaddingLeft, k.PaddingRight
		oldPadT, oldPadB := k.PaddingTop, k.PaddingBottom
		oldExtra := k.MarginLeft + k.MarginRight + oldPadL + oldPadR
		if s.MarginLeftAuto {
			k.MarginLeft = 0
		} else {
			k.MarginLeft = marginPctLen(a, s.MarginLeft, inlineBase)
		}
		if s.MarginRightAuto {
			k.MarginRight = 0
		} else {
			k.MarginRight = marginPctLen(a, s.MarginRight, inlineBase)
		}
		k.MarginTop = flexMarginTop(a, s, inlineBase)
		k.MarginBottom = flexMarginBottom(a, s, inlineBase)
		k.PaddingLeft = pctLen(a, s.PaddingLeft, inlineBase)
		k.PaddingRight = pctLen(a, s.PaddingRight, inlineBase)
		k.PaddingTop = pctLen(a, s.PaddingTop, inlineBase)
		k.PaddingBottom = pctLen(a, s.PaddingBottom, inlineBase)
		if resolveBoxWidth(a, s, containingW) < 0 && s.Display != style.DisplayInline && k.flags&flagFlexSized == 0 {
			k.W -= (k.MarginLeft + k.MarginRight + k.PaddingLeft + k.PaddingRight) - oldExtra
			if k.W < 0 {
				k.W = 0
			}
			k = a.Get(id)
			clampWidth(a, k, containingW)
		} else if s.BoxSizing == style.BoxSizingBorderBox && resolveBoxWidth(a, s, containingW) >= 0 {
			k.W -= (k.PaddingLeft + k.PaddingRight) - (oldPadL + oldPadR)
			if k.W < 0 {
				k.W = 0
			}
		}
		if s.BoxSizing == style.BoxSizingBorderBox && k.DefiniteH >= 0 {
			k.H -= (k.PaddingTop + k.PaddingBottom) - (oldPadT + oldPadB)
			if k.H < 0 {
				k.H = 0
			}
			k.DefiniteH = k.H
		}
		k = a.Get(id)
		if s.MarginTopAuto || s.MarginBottomAuto {
			free := inlineBase - k.BorderH() - k.MarginTop - k.MarginBottom
			if free < 0 {
				free = 0
			}
			switch {
			case s.MarginTopAuto && s.MarginBottomAuto:
				k.MarginTop = free / 2
				k.MarginBottom = free / 2
			case s.MarginTopAuto:
				k.MarginTop = free
			default:
				k.MarginBottom = free
			}
		}
		k = a.Get(id)
	}
	if s.MarginLeftAuto {
		k.MarginLeft = 0
	}
	if s.MarginRightAuto {
		k.MarginRight = 0
	}
}

func layoutCaptionBox(a *Arena, id ObjectID, containingW float32) {
	k := a.Get(id)
	s := k.Style
	strip := s != nil && (isPctLength(s.Height) || s.HeightCalc.FuncHasPercent())
	var savedH float32
	var savedCalcSet bool
	if strip {
		savedH = s.Height
		savedCalcSet = s.HeightCalc.Set
		s.Height = -1
		s.HeightCalc.Set = false
	}
	blockInto(a, id, containingW)
	inlineInto(a, id)
	if strip {
		s.Height = savedH
		s.HeightCalc.Set = savedCalcSet
	}
	k = a.Get(id)
	if k.Style != nil && k.Style.HeightContentSized && k.Style.Height < 0 && !k.Style.HeightCalc.Set && flexWritingVertical(k.Style) {
		if minInline := captionVerticalMinInlineH(a, id); minInline > 0 && minInline < k.H {
			k.H = minInline
			k.DefiniteH = minInline
		}
	}
}

func captionVerticalMinInlineH(a *Arena, id ObjectID) float32 {
	best := float32(0)
	var walk func(ObjectID)
	walk = func(cid ObjectID) {
		for kid := a.Get(cid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone || isOutOfFlow(k.Style) {
				continue
			}
			if k.Node != nil && k.Node.Text() {
				text := k.Node.DataContent
				if shouldCollapseWhitespace(k) {
					text = collapseWhitespace(text)
				}
				for _, word := range splitWords(text) {
					if word == " " || word == "\n" {
						continue
					}
					if w := measureWord(word, k.Style.FontSize, a.Metrics, k.Style.FontSlot(), k.Style.LetterSpacing); w > best {
						best = w
					}
				}
				continue
			}
			if isBlock(k) || atomicInlineLevel(k.Style) {
				if h := k.MarginTop + k.BorderH() + k.MarginBottom; h > best {
					best = h
				}
				continue
			}
			walk(kid)
		}
	}
	walk(id)
	return best
}

func captionMinOuterW(a *Arena, id ObjectID, containingW float32) float32 {
	k := a.Get(id)
	s := k.Style
	if s == nil || flexWritingVertical(s) {
		return 0
	}
	lead, trail := intrinsicHorizontalEdges(a, k)
	content := float32(-1)
	if !isPctLength(s.Width) && !(s.WidthCalc.Set && s.WidthCalc.FuncHasPercent()) {
		if specified := resolveBoxWidth(a, s, containingW); specified >= 0 {
			content = specified
			if s.BoxSizing == style.BoxSizingBorderBox {
				content -= pctLen(a, s.PaddingLeft, containingW) + pctLen(a, s.PaddingRight, containingW) + s.UsedBorderWidths()[3] + s.UsedBorderWidths()[1]
			}
		}
	}
	if content < 0 {
		minW, _ := measureInlineContentQuirk(a, id, false)
		content = minW
		if im := inlineMinWidth(a, id, containingW); im > content {
			content = im
		}
	}
	content = clampIntrinsicContentWidth(a, k, content)
	if content < 0 {
		content = 0
	}
	return lead + content + trail
}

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
	captionContent := float32(0)
	captionMinW := float32(0)
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display != style.DisplayTableCaption {
			continue
		}
		if w := blockMaxContentW(a, kid); w > captionContent {
			captionContent = w
		}
		if w := captionMinOuterW(a, kid, contentW); w > captionMinW {
			captionMinW = w
		}
	}
	if captionContent > contentW+contentExtra {
		contentW = captionContent - contentExtra
		if contentW < 0 {
			contentW = 0
		}
		obj = a.Get(id)
		obj.W = contentW
	} else if captionContent > 0 && pctLen(a, s.Width, containingW) < 0 && !tableHasRows(a, id) {
		if shrunk := captionContent - contentExtra; shrunk < contentW {
			contentW = shrunk
			if contentW < 0 {
				contentW = 0
			}
			obj = a.Get(id)
			obj.W = contentW
		}
	}
	captionInlineBase := float32(-1)
	if verticalTable {
		captionInlineBase = a.Get(id).DefiniteH
	}
	captionH := float32(0)
	captionMaxW := float32(0)
	var bottomCaptions []ObjectID
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display != style.DisplayTableCaption {
			continue
		}
		k.X = contentX
		k.Y = contentY + captionH
		layoutCaptionBox(a, kid, contentW)
		if verticalTable {
			fixVerticalCaptionBox(a, kid, captionInlineBase, contentW)
			k = a.Get(kid)
			desiredY := contentY + captionH + k.MarginTop
			desiredX := contentX + k.MarginLeft
			if !verticalBlockReverse(s) {
				if dx := desiredX - k.X; dx != 0 {
					shiftSubtree(a, kid, dx, 0)
				}
			}
			if dy := desiredY - k.Y; dy != 0 {
				shiftSubtree(a, kid, 0, dy)
			}
			k = a.Get(kid)
		}
		if k = a.Get(kid); k.BorderW() > captionMaxW {
			captionMaxW = k.BorderW()
		}
		if k.Style != nil && strings.EqualFold(k.Style.CaptionSide, "bottom") {
			bottomCaptions = append(bottomCaptions, kid)
			continue
		}
		captionH += k.BorderH()
	}
	if captionMaxW > contentW {
		contentW = captionMaxW
		obj = a.Get(id)
		obj.W = captionMaxW
	}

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
	tableBaseH := effectiveH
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
			return a.Get(id).H
		}
		emptyTableSize(a, id, s, containingW, captionH)
		if captionContent > 0 && pctLen(a, s.Width, containingW) < 0 {
			a.Get(id).W = contentW
		}
		return a.Get(id).H
	}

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
	percent := tableColumnPercents(a, id, cells, colCount)
	for i := range percent {
		if i < len(mergedCols) && mergedCols[i] {
			percent[i] = 0
		}
	}
	var fixedSpec, fixedPct, fixedPctChrome []float32
	var fixedSpan []bool
	if fixedLayout {
		fixedSpec, fixedPct, fixedPctChrome, fixedSpan = fixedColumnSpecs(a, id, cells, colCount, firstFixedRow, spacingH, s.BorderCollapse, intrinsicContainingW)
		if autoWidth {
			if s.WidthIntrinsic == style.IntrinsicSizeMinContent {
				available = 0
				for i := range fixedSpec {
					if fixedSpec[i] >= 0 && !fixedSpan[i] {
						available += fixedSpec[i]
					}
				}
			} else {
				available = 0
				pctSum := float32(0)
				nonPctSum := float32(0)
				for i := range fixedSpec {
					v := float32(0)
					if fixedSpec[i] >= 0 {
						v = fixedSpec[i]
					} else if i < len(colMax) {
						v = colMax[i]
					}
					available += v
					if fixedSpec[i] < 0 && fixedPct[i] > 0 {
						pctSum += fixedPct[i]
					} else {
						nonPctSum += v
					}
				}
				if pctSum > 0 && pctSum < 1 && nonPctSum > 0 {
					if guess := nonPctSum / (1 - pctSum); guess > available {
						available = guess
					}
				}
				for i := range fixedSpec {
					if fixedSpec[i] < 0 && fixedPct[i] > 0 && i < len(colMax) && colMax[i] > 0 {
						if guess := colMax[i] / fixedPct[i]; guess > available {
							available = guess
						}
					}
				}
				if capW := contentW - gaps; !s.BorderCollapse && capW >= 0 && available > capW {
					available = capW
				}
				if s.BorderCollapse && available > contentW {
					available = contentW
				}
			}
			for i := range fixedPctChrome {
				fixedPctChrome[i] = 0
			}
		}
	} else if autoWidth || verticalTable {
		percentSum := float32(0)
		for _, p := range percent {
			percentSum += p
		}
		natural := sumOf(colMax)
		intrinsic := s.WidthIntrinsic
		if verticalTable {
			intrinsic = style.IntrinsicSizeNone
		}
		switch intrinsic {
		case style.IntrinsicSizeMinContent:
			natural = sumOf(colMin)
		case style.IntrinsicSizeMaxContent:
			if floor := captionContent - contentExtra; floor > natural {
				natural = floor
			}
		default:
			if percentSum >= 1 && intrinsic == style.IntrinsicSizeNone && !s.WidthStretch && !verticalTable {
				natural = available
				available = natural
				if min := sumOf(colMin); min > available {
					available = min
				}
				break
			}
			if s.WidthStretch && !verticalTable {
				capW := containingW - gaps - obj.MarginLeft - obj.MarginRight -
					obj.BorderLeft - obj.BorderRight - obj.PaddingLeft - obj.PaddingRight
				if capW > available {
					natural = capW
				} else {
					natural = available
				}
				available = natural
				if min := sumOf(colMin); min > available {
					available = min
				}
				break
			}
			if percentSum > 0 {
				if percentSum < 1 {
					fixed := float32(0)
					for i := range colMax {
						if percent[i] <= 0 {
							fixed += colMax[i]
						}
					}
					if guess := fixed / (1 - percentSum); guess > natural {
						natural = guess
					}
				}
				for i, p := range percent {
					if p > 0 {
						if guess := colMax[i] / p; guess > natural {
							natural = guess
						}
					}
				}
			}
			capW := available
			if intrinsic == style.IntrinsicSizeFitContent && !verticalTable {
				capW = containingW - gaps - obj.MarginLeft - obj.MarginRight -
					obj.BorderLeft - obj.BorderRight - obj.PaddingLeft - obj.PaddingRight
				if capW < 0 {
					capW = available
				}
			}
			if natural > capW {
				natural = capW
			}
			if floor := captionContent - contentExtra; floor > natural {
				natural = floor
				if natural > capW {
					natural = capW
				}
			}
		}
		available = natural
		if verticalTable && !autoWidth {
			if specified := pctLen(a, s.Width, containingW); specified > available {
				available = specified
			}
		}
		if min := sumOf(colMin); min > available {
			available = min
		}
	} else if s.TableLayout == "fixed" {
		fixedSum := float32(0)
		for i := range colFixed {
			if colFixed[i] {
				fixedSum += colMax[i]
			}
		}
		if fixedSum > available {
			available = fixedSum
		}
	} else if min := sumOf(colMin); min > available {
		available = min
	}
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
	var colW []float32
	if fixedLayout {
		colW = assignFixedColumns(fixedSpec, fixedPct, fixedPctChrome, available)
		available = sumOf(colW)
	} else {
		hasOrigin := make([]bool, colCount)
		for i := range cells {
			if cells[i].col >= 0 && cells[i].col < colCount {
				hasOrigin[cells[i].col] = true
			}
		}
		elemSpec, elemPct := tableColumnElementSpecs(a, id, intrinsicContainingW)
		for i := range elemSpec {
			if i < colCount {
				hasOrigin[i] = true
			}
		}
		for i := range elemPct {
			if i < colCount {
				hasOrigin[i] = true
			}
		}
		for i := range hasOrigin {
			if i < len(mergedCols) && mergedCols[i] {
				hasOrigin[i] = false
				colMin[i] = 0
				colMax[i] = 0
			}
		}
		colW = assignAutoColumns(colMin, colMax, colFixed, percent, available, hasOrigin)
	}
	collapsedCols := collapsedTableColumns(a, id, colCount)
	if len(collapsedCols) > 0 {
		changed := false
		for i := range colW {
			if i < len(collapsedCols) && collapsedCols[i] {
				colW[i] = 0
				changed = true
			}
		}
		if changed && autoWidth {
			available = sumOf(colW)
		}
	}
	if s != nil {
		leftAuto := s.MarginLeftAuto
		rightAuto := s.MarginRightAuto
		if leftAuto || rightAuto {
			boxW := available + gaps + obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight
			remaining := containingW - boxW
			if remaining < 0 {
				remaining = 0
			}
			if leftAuto && rightAuto {
				obj.MarginLeft, obj.MarginRight = remaining/2, remaining/2
			} else if leftAuto {
				obj.MarginLeft = remaining
			} else {
				obj.MarginRight = remaining
			}
			obj = a.Get(id)
			obj.X += obj.MarginLeft
			contentX = obj.X + obj.BorderLeft + obj.PaddingLeft
		}
	}
	if autoWidth {
		centered := false
		for pid := obj.Parent; pid != 0; pid = a.Get(pid).Parent {
			if p := a.Get(pid); p.Node != nil && p.Node.Data == "center" {
				centered = true
				break
			}
		}
		if centered && !s.MarginLeftAuto && !s.MarginRightAuto && obj.MarginLeft == 0 && obj.MarginRight == 0 {
			boxW := available + gaps + obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight
			if lead := (containingW - boxW) / 2; lead > 0 {
				obj.X += lead
				contentX += lead
			}
		}
	}
	colX := make([]float32, colCount)
	x := contentX
	if !s.BorderCollapse {
		x += spacingH
	}
	for i := range colX {
		colX[i] = x
		x += colW[i]
		if (i >= len(collapsedCols) || !collapsedCols[i]) && (i >= len(mergedCols) || !mergedCols[i]) {
			x += spacingH
		}
	}

	if verticalTable && autoWidth {
		for kid := a.Get(id).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display != style.DisplayTableCaption {
				continue
			}
			available += k.MarginLeft + k.MarginRight
		}
	}
	captionW := available + gaps + obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft
	if !s.BorderCollapse {
		captionW += obj.BorderRight
	}
	captionH = 0
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display != style.DisplayTableCaption {
			continue
		}
		if strings.EqualFold(k.Style.CaptionSide, "bottom") {
			continue
		}
		k.X = contentX
		k.Y = contentY + captionH
		clearInlineLaidOut(a, kid)
		layoutCaptionBox(a, kid, captionW)
		if verticalTable {
			fixVerticalCaptionBox(a, kid, captionInlineBase, captionW)
			k = a.Get(kid)
			desiredY := contentY + captionH + k.MarginTop
			desiredX := contentX + k.MarginLeft
			if verticalBlockReverse(s) {
				desiredX = contentX + available + gaps - k.MarginRight - k.BorderW()
			}
			if dx := desiredX - k.X; dx != 0 {
				shiftSubtree(a, kid, dx, 0)
			}
			if dy := desiredY - k.Y; dy != 0 {
				shiftSubtree(a, kid, 0, dy)
			}
			k = a.Get(kid)
		} else {
			k = a.Get(kid)
			if dx := contentX + k.MarginLeft - k.X; dx != 0 {
				shiftSubtree(a, kid, dx, 0)
				k = a.Get(kid)
			}
			if dy := contentY + captionH + k.MarginTop - k.Y; dy != 0 {
				shiftSubtree(a, kid, 0, dy)
			}
			k = a.Get(kid)
		}
		captionH += k.MarginTop + k.BorderH() + k.MarginBottom
	}

	type rowBox struct{ y, h float32 }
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
	baseHeights := make([]float32, len(rowHeights))
	copy(baseHeights, rowHeights)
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
	rowY := contentY + captionH
	if !s.BorderCollapse {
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
	for gid, start := range groupStart {
		end := groupEnd[gid]
		g := a.Get(gid)
		g.Y = placed[start].y
		g.H = placed[end].y + placed[end].h - g.Y
		g.X = contentX
		g.W = available + gaps
		if !s.BorderCollapse {
			g.X += spacingH
			g.W -= 2 * spacingH
			if g.W < 0 {
				g.W = 0
			}
		}
	}

	rowsTop := contentY + captionH
	if !s.BorderCollapse {
		rowsTop += spacingV
	}
	rowsBottom := rowsTop
	if len(rows) > 0 {
		rowsBottom = placed[len(rows)-1].y + placed[len(rows)-1].h
	}
	rowsH := rowsBottom - rowsTop
	if rowsH < 0 {
		rowsH = 0
	}
	layoutTableColumns(a, id, colX, colW, spacingH, s.BorderCollapse, collapsedCols, mergedCols, rowsTop, rowsH)

	// Position empty row groups (no rows) that were not sized above.
	var positionEmptyGroups func(parentID ObjectID)
	positionEmptyGroups = func(parentID ObjectID) {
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
					if !s.BorderCollapse {
						k.X += spacingH
					}
				}
			case style.DisplayTableColumnGroup, style.DisplayTableColumn, style.DisplayTableCaption:
				// skip
			default:
				// anonymous wrappers etc - recurse
				positionEmptyGroups(kid)
			}
		}
	}
	positionEmptyGroups(id)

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

	for _, cid := range bottomCaptions {
		k := a.Get(cid)
		k.X = contentX
		k.Y = cursor
		clearInlineLaidOut(a, cid)
		layoutCaptionBox(a, cid, captionW)
		if verticalTable {
			fixVerticalCaptionBox(a, cid, captionInlineBase, captionW)
			k = a.Get(cid)
			desiredY := cursor + k.MarginTop
			desiredX := contentX + k.MarginLeft
			if verticalBlockReverse(s) {
				desiredX = contentX + available + gaps - k.MarginRight - k.BorderW()
			}
			if dx := desiredX - k.X; dx != 0 {
				shiftSubtree(a, cid, dx, 0)
			}
			if dy := desiredY - k.Y; dy != 0 {
				shiftSubtree(a, cid, 0, dy)
			}
			k = a.Get(cid)
		} else {
			k = a.Get(cid)
			if dx := contentX + k.MarginLeft - k.X; dx != 0 {
				shiftSubtree(a, cid, dx, 0)
				k = a.Get(cid)
			}
			if dy := cursor + k.MarginTop - k.Y; dy != 0 {
				shiftSubtree(a, cid, 0, dy)
			}
			k = a.Get(cid)
		}
		cursor += k.MarginTop + k.BorderH() + k.MarginBottom
	}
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

	if verticalTable && len(rows) > 0 && colCount > 0 && captionH == 0 && len(bottomCaptions) == 0 {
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
	}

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
	return height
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

func layoutTableColumns(a *Arena, tableID ObjectID, colX, colW []float32, spacingH float32, collapse bool, collapsedCols []bool, mergedCols []bool, rowsTop, rowsH float32) {
	colCount := len(colW)
	index := 0
	var walk func(pid ObjectID)
	walk = func(pid ObjectID) {
		for kid := a.Get(pid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil {
				continue
			}
			switch k.Style.Display {
			case style.DisplayTableColumn:
				span := tableSpan(a, kid, "span")
				if span < 1 {
					span = 1
				}
				start := index
				end := index + span
				if end > colCount {
					end = colCount
				}
				if start < colCount {
					x := colX[start]
					w := float32(0)
					for i := start; i < end; i++ {
						w += colW[i]
						if i > start {
							if collapse {
								// no spacing
							} else if i-1 >= len(collapsedCols) || !collapsedCols[i-1] {
								w += spacingH
							}
						}
					}
					// include spacing between columns within span
					// recompute properly
					w = 0
					for i := start; i < end; i++ {
						w += colW[i]
					}
					if !collapse {
						// add spacing between visible columns inside the span
						visible := 0
						for i := start; i < end; i++ {
							if (i >= len(collapsedCols) || !collapsedCols[i]) && (i >= len(mergedCols) || !mergedCols[i]) {
								visible++
							}
						}
						if visible > 1 {
							w += spacingH * float32(visible-1)
						}
					}
					k.X = x
					k.Y = rowsTop
					k.W = w
					k.H = rowsH
				}
				index += span
			case style.DisplayTableColumnGroup:
				groupStart := index
				walk(kid)
				if index == groupStart {
					span := tableSpan(a, kid, "span")
					if span < 1 {
						span = 1
					}
					index += span
				}
				groupEnd := index
				if groupEnd > colCount {
					groupEnd = colCount
				}
				if groupStart < colCount {
					x := colX[groupStart]
					w := float32(0)
					for i := groupStart; i < groupEnd; i++ {
						w += colW[i]
					}
					if !collapse {
						visible := 0
						for i := groupStart; i < groupEnd; i++ {
							if (i >= len(collapsedCols) || !collapsedCols[i]) && (i >= len(mergedCols) || !mergedCols[i]) {
								visible++
							}
						}
						if visible > 1 {
							w += spacingH * float32(visible-1)
						}
					}
					k.X = x
					k.Y = rowsTop
					k.W = w
					k.H = rowsH
				}
			}
		}
	}
	walk(tableID)
	_ = colCount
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

func mergedEmptyCols(a *Arena, id ObjectID, cells []tableCell, colCount int, containingW float32, enabled bool) []bool {
	merged := make([]bool, colCount)
	if !enabled || colCount == 0 {
		return merged
	}
	hasOrigin := make([]bool, colCount)
	for i := range cells {
		if cells[i].col >= 0 && cells[i].col < colCount {
			hasOrigin[cells[i].col] = true
		}
	}
	var colSpec, colPct []float32
	if id != 0 {
		colSpec, colPct = tableColumnElementSpecs(a, id, containingW)
	}
	explicitStart := make([]bool, colCount)
	if id != 0 {
		index := 0
		var walk func(pid ObjectID)
		walk = func(pid ObjectID) {
			for kid := a.Get(pid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
				k := a.Get(kid)
				if k.Style == nil {
					continue
				}
				switch k.Style.Display {
				case style.DisplayTableColumn:
					if index < colCount {
						explicitStart[index] = true
					}
					span := tableSpan(a, kid, "span")
					if span < 1 {
						span = 1
					}
					index += span
				case style.DisplayTableColumnGroup:
					hasColumns := false
					for c := k.FirstKid; c != 0; c = a.Get(c).NextSibling {
						if cs := a.Get(c).Style; cs != nil && (cs.Display == style.DisplayTableColumn || cs.Display == style.DisplayTableColumnGroup) {
							hasColumns = true
							break
						}
					}
					if hasColumns {
						walk(kid)
						continue
					}
					if index < colCount {
						explicitStart[index] = true
					}
					span := tableSpan(a, kid, "span")
					if span < 1 {
						span = 1
					}
					index += span
				}
			}
		}
		walk(id)
	}
	for i := 0; i < colCount; i++ {
		if hasOrigin[i] || explicitStart[i] {
			continue
		}
		if i < len(colSpec) && colSpec[i] > 0 {
			continue
		}
		if i < len(colPct) && colPct[i] > 0 {
			continue
		}
		merged[i] = true
	}
	return merged
}

func floorColWidths(a *Arena, id ObjectID, colMin, colMax []float32, fixed []bool, colCount int, containingW float32) ([]float32, []float32, []bool, int) {
	var defs []float32
	var walk func(pid ObjectID, fallback float32)
	walk = func(pid ObjectID, fallback float32) {
		for kid := a.Get(pid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil {
				continue
			}
			switch k.Style.Display {
			case style.DisplayTableColumn:
				w := cellSpecifiedWidth(a, k.Style, containingW)
				if k.Style.WidthCalc.FuncHasPercent() {
					w = -1
				}
				if w < 0 {
					w = fallback
				}
				span := tableSpan(a, kid, "span")
				for i := 0; i < span; i++ {
					defs = append(defs, w)
				}
			case style.DisplayTableColumnGroup:
				hasColumns := false
				for c := k.FirstKid; c != 0; c = a.Get(c).NextSibling {
					if cs := a.Get(c).Style; cs != nil && (cs.Display == style.DisplayTableColumn || cs.Display == style.DisplayTableColumnGroup) {
						hasColumns = true
						break
					}
				}
				if hasColumns {
					groupW := cellSpecifiedWidth(a, k.Style, containingW)
					if groupW < 0 {
						groupW = fallback
					}
					walk(kid, groupW)
					continue
				}
				w := cellSpecifiedWidth(a, k.Style, containingW)
				if w < 0 {
					w = fallback
				}
				span := tableSpan(a, kid, "span")
				for i := 0; i < span; i++ {
					defs = append(defs, w)
				}
			}
		}
	}
	walk(id, -1)
	for len(colMin) < len(defs) {
		colMin = append(colMin, 0)
		colMax = append(colMax, 0)
		fixed = append(fixed, false)
		colCount = len(colMin)
	}
	for i := range defs {
		if i >= len(colMin) || defs[i] < 0 {
			continue
		}
		fixed[i] = true
		if defs[i] > colMax[i] {
			colMax[i] = defs[i]
		}
	}
	return colMin, colMax, fixed, colCount
}

func tableColumnPercents(a *Arena, id ObjectID, cells []tableCell, colCount int) []float32 {
	percent := make([]float32, colCount)
	index := 0
	var walk func(pid ObjectID)
	walk = func(pid ObjectID) {
		for kid := a.Get(pid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil {
				continue
			}
			switch k.Style.Display {
			case style.DisplayTableColumn:
				p := float32(0)
				if isPctLength(k.Style.Width) {
					p = float32(-10000-k.Style.Width) / 100
				}
				span := tableSpan(a, kid, "span")
				for i := 0; i < span && index < colCount; i++ {
					if p > percent[index] {
						percent[index] = p
					}
					index++
				}
			case style.DisplayTableColumnGroup:
				walk(kid)
			}
		}
	}
	walk(id)
	for i := range cells {
		c := &cells[i]
		if c.colSpan != 1 || c.col < 0 || c.col >= colCount {
			continue
		}
		s := a.Get(c.id).Style
		if s == nil || !isPctLength(s.Width) {
			continue
		}
		p := float32(-10000-s.Width) / 100
		if p > percent[c.col] {
			percent[c.col] = p
		}
	}
	for i := range cells {
		c := &cells[i]
		if c.colSpan <= 1 || c.col < 0 || c.col >= colCount {
			continue
		}
		s := a.Get(c.id).Style
		if s == nil || !isPctLength(s.Width) {
			continue
		}
		p := float32(-10000-s.Width) / 100
		var eligible []int
		end := c.col + c.colSpan
		if end > colCount {
			end = colCount
		}
		sumPct := float32(0)
		for col := c.col; col < end; col++ {
			sumPct += percent[col]
			if percent[col] <= 0 {
				eligible = append(eligible, col)
			}
		}
		if len(eligible) == 0 || p <= sumPct {
			continue
		}
		share := (p - sumPct) / float32(len(eligible))
		for _, col := range eligible {
			if share > percent[col] {
				percent[col] = share
			}
		}
	}
	rtl := false
	if ts := a.Get(id).Style; ts != nil && ts.Direction == "rtl" {
		rtl = true
	}
	running := float32(0)
	for k := 0; k < colCount; k++ {
		i := k
		if rtl {
			i = colCount - 1 - k
		}
		if percent[i] > 1-running {
			percent[i] = 1 - running
			if percent[i] < 0 {
				percent[i] = 0
			}
		}
		running += percent[i]
	}
	return percent
}

func tierShares(idxs []int, amount float32, colMax, percent []float32, fixed, hasOrigin []bool, allowFixed bool) map[int]float32 {
	shares := make(map[int]float32)
	if amount <= 0 || len(idxs) == 0 {
		return shares
	}
	applyProp := func(cands []int, weight func(int) float32) bool {
		if len(cands) == 0 {
			return false
		}
		total := float32(0)
		for _, i := range cands {
			total += weight(i)
		}
		if total <= 0 {
			return false
		}
		for _, i := range cands {
			shares[i] = amount * weight(i) / total
		}
		return true
	}
	applyEven := func(cands []int) bool {
		if len(cands) == 0 {
			return false
		}
		for _, i := range cands {
			shares[i] = amount / float32(len(cands))
		}
		return true
	}
	var tier1, tier2, tier3, tier4, tier5 []int
	for _, i := range idxs {
		if hasOrigin[i] && percent[i] <= 0 && i < len(colMax) && colMax[i] > 0 && !fixed[i] {
			tier1 = append(tier1, i)
		}
		if hasOrigin[i] && percent[i] <= 0 && !fixed[i] {
			tier2 = append(tier2, i)
		}
		if hasOrigin[i] && percent[i] <= 0 && fixed[i] && i < len(colMax) && colMax[i] > 0 {
			tier3 = append(tier3, i)
		}
		if hasOrigin[i] && percent[i] > 0 {
			tier4 = append(tier4, i)
		}
		if hasOrigin[i] && (allowFixed || !fixed[i]) {
			tier5 = append(tier5, i)
		}
	}
	if applyProp(tier1, func(i int) float32 { return colMax[i] }) {
		return shares
	}
	if applyEven(tier2) {
		return shares
	}
	if allowFixed && applyProp(tier3, func(i int) float32 { return colMax[i] }) {
		return shares
	}
	if applyProp(tier4, func(i int) float32 { return percent[i] }) {
		return shares
	}
	if applyEven(tier5) {
		return shares
	}
	var rest []int
	for _, i := range idxs {
		if allowFixed || !fixed[i] {
			rest = append(rest, i)
		}
	}
	applyEven(rest)
	return shares
}

func columnExtents(a *Arena, id ObjectID, cells []tableCell, colCount int, spacingH float32, collapse bool, containingW float32, firstFixedRow int) ([]float32, []float32, []bool) {
	colMin := make([]float32, colCount)
	colMax := make([]float32, colCount)
	fixed := make([]bool, colCount)
	var colSpec, colPctElems []float32
	if id != 0 {
		colSpec, colPctElems = tableColumnElementSpecs(a, id, containingW)
	}
	percent := make([]float32, colCount)
	if id != 0 {
		percent = tableColumnPercents(a, id, cells, colCount)
	}
	hasOrigin := make([]bool, colCount)
	for i := range cells {
		if cells[i].col >= 0 && cells[i].col < colCount {
			hasOrigin[cells[i].col] = true
		}
	}
	for i := range colSpec {
		if i < colCount {
			hasOrigin[i] = true
		}
	}
	for i := range colPctElems {
		if i < colCount {
			hasOrigin[i] = true
		}
	}
	mergedCols := mergedEmptyCols(a, id, cells, colCount, containingW, !collapse && firstFixedRow < 0)
	for i := range cells {
		c := &cells[i]
		c.minW, c.maxW, c.maxWCons, c.fixedW, c.pctW = cellMeasures(a, c.id, collapse, containingW, firstFixedRow >= 0)
	}
	if firstFixedRow >= 0 {
		for i := range cells {
			c := &cells[i]
			if c.row != firstFixedRow || c.colSpan != 1 || c.col < 0 || c.col >= colCount {
				continue
			}
			if specW, _, hasSpec, _ := cellFixedSpec(a, c.id, collapse, containingW); hasSpec {
				if specW > colMin[c.col] {
					colMin[c.col] = specW
				}
				if specW > colMax[c.col] {
					colMax[c.col] = specW
				}
				fixed[c.col] = true
			}
			if c.maxW > colMax[c.col] {
				colMax[c.col] = c.maxW
			}
		}
	} else {
		constrained := make([]bool, colCount)
		for i := range colSpec {
			if i < colCount && colSpec[i] >= 0 {
				constrained[i] = true
			}
		}
		for i := range cells {
			c := &cells[i]
			if c.colSpan == 1 && c.col >= 0 && c.col < colCount && c.fixedW >= 0 {
				constrained[c.col] = true
			}
		}
		for i := range cells {
			c := &cells[i]
			if c.colSpan != 1 || c.col < 0 || c.col >= colCount {
				continue
			}
			if c.minW > colMin[c.col] {
				colMin[c.col] = c.minW
			}
			cand := c.maxW
			if constrained[c.col] {
				cand = c.maxWCons
			}
			if cand > colMax[c.col] {
				colMax[c.col] = cand
			}
		}
		for i := range colSpec {
			if i < colCount && colSpec[i] >= 0 {
				if colSpec[i] > colMax[i] {
					colMax[i] = colSpec[i]
				}
			}
		}
		copy(fixed, constrained)
	}
	for span := 2; span <= colCount; span++ {
		for i := range cells {
			c := &cells[i]
			if c.colSpan != span {
				continue
			}
			if firstFixedRow >= 0 && c.row != firstFixedRow {
				continue
			}
			end := minF(float32(c.col+c.colSpan), float32(colCount))
			covered := int(end) - c.col
			if covered < 1 {
				continue
			}
			if firstFixedRow >= 0 {
				spread := func(need float32, widths []float32) {
					need -= spacingH * float32(covered-1)
					if need < 0 {
						need = 0
					}
					sum := float32(0)
					zeros := 0
					for col := c.col; col < int(end); col++ {
						sum += widths[col]
						if widths[col] == 0 {
							zeros++
						}
					}
					if need <= sum {
						return
					}
					deficit := need - sum
					if zeros > 0 {
						share := deficit / float32(zeros)
						for col := c.col; col < int(end); col++ {
							if widths[col] == 0 {
								widths[col] = share
							}
						}
						return
					}
					for col := c.col; col < int(end); col++ {
						widths[col] += deficit * widths[col] / sum
					}
				}
				spread(c.maxW, colMax)
				continue
			}
			idxs := make([]int, 0, covered)
			for col := c.col; col < int(end); col++ {
				if col < len(mergedCols) && mergedCols[col] {
					continue
				}
				idxs = append(idxs, col)
			}
			distribute := func(needRaw float32, isMin bool, widths []float32) {
				if len(idxs) == 0 {
					return
				}
				need := needRaw - spacingH*float32(len(idxs)-1)
				if need < 0 {
					need = 0
				}
				allowFixed := isMin || c.fixedW >= 0 || c.pctW > 0
				spanOrigin := make([]bool, colCount)
				copy(spanOrigin, hasOrigin)
				for _, col := range idxs {
					spanOrigin[col] = true
				}
				var pctIdx, nonPctIdx []int
				for _, col := range idxs {
					if percent[col] > 0 {
						pctIdx = append(pctIdx, col)
					} else {
						nonPctIdx = append(nonPctIdx, col)
					}
				}
				if isMin && len(pctIdx) == 0 {
					sumMin, sumMax := float32(0), float32(0)
					for _, col := range idxs {
						sumMin += colMin[col]
						sumMax += colMax[col]
					}
					if need > sumMin && need < sumMax {
						for _, col := range idxs {
							share := colMin[col] + (need-sumMin)*(colMax[col]-colMin[col])/(sumMax-sumMin)
							if share > widths[col] {
								widths[col] = share
							}
						}
						return
					}
				}
				shares := make(map[int]float32)
				if len(pctIdx) > 0 {
					used := float32(0)
					for _, col := range pctIdx {
						shares[col] = need * percent[col]
						if isMin && widths[col] > shares[col] {
							shares[col] = widths[col]
						}
						used += shares[col]
					}
					rest := need - used
					if rest > 0 {
						if len(nonPctIdx) > 0 {
							probe := tierShares(nonPctIdx, rest, colMax, percent, fixed, spanOrigin, allowFixed)
							if len(probe) == 0 {
								kept := float32(0)
								for _, col := range nonPctIdx {
									if isMin {
										kept += colMax[col]
									} else {
										kept += widths[col]
									}
								}
								leftover := rest - kept
								if leftover > 0 {
									pctSum := float32(0)
									for _, col := range pctIdx {
										pctSum += percent[col]
									}
									for _, col := range pctIdx {
										if pctSum > 0 {
											shares[col] += leftover * percent[col] / pctSum
										} else {
											shares[col] += leftover / float32(len(pctIdx))
										}
									}
								}
							} else {
								kept := float32(0)
								for _, col := range nonPctIdx {
									if _, ok := probe[col]; !ok {
										if isMin {
											kept += colMax[col]
										} else {
											kept += widths[col]
										}
									}
								}
								amount := rest - kept
								if amount < 0 {
									amount = 0
								}
								if amount == rest {
									for col, v := range probe {
										shares[col] = v
									}
								} else {
									for col, v := range tierShares(nonPctIdx, amount, colMax, percent, fixed, spanOrigin, allowFixed) {
										shares[col] = v
									}
								}
							}
						} else {
							pctSum := float32(0)
							for _, col := range pctIdx {
								pctSum += percent[col]
							}
							for _, col := range pctIdx {
								if pctSum > 0 {
									shares[col] += rest * percent[col] / pctSum
								} else {
									shares[col] += rest / float32(len(pctIdx))
								}
							}
						}
					}
				} else {
					probe := tierShares(idxs, need, colMax, percent, fixed, spanOrigin, allowFixed)
					kept := float32(0)
					for _, col := range idxs {
						if _, ok := probe[col]; !ok {
							if isMin {
								kept += colMax[col]
							} else {
								kept += widths[col]
							}
						}
					}
					amount := need - kept
					if amount < 0 {
						amount = 0
					}
					if amount == need {
						for col, v := range probe {
							shares[col] = v
						}
					} else {
						for col, v := range tierShares(idxs, amount, colMax, percent, fixed, spanOrigin, allowFixed) {
							shares[col] = v
						}
					}
				}
				for col, v := range shares {
					if v > widths[col] {
						widths[col] = v
					}
				}
			}
			distribute(c.minW, true, colMin)
			distribute(c.maxW, false, colMax)
		}
	}
	for i := range colMax {
		if colMax[i] < colMin[i] {
			colMax[i] = colMin[i]
		}
	}
	return colMin, colMax, fixed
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

func tableColumnElementSpecs(a *Arena, id ObjectID, containingW float32) (spec []float32, pct []float32) {
	var walk func(pid ObjectID, fallbackSpec float32, fallbackPct float32)
	ensure := func(n int) {
		for len(spec) < n {
			spec = append(spec, -1)
			pct = append(pct, 0)
		}
	}
	emit := func(span int, w float32, p float32) {
		start := len(spec)
		ensure(start + span)
		for i := start; i < start+span; i++ {
			spec[i] = w
			pct[i] = p
		}
	}
	walk = func(pid ObjectID, fallbackSpec float32, fallbackPct float32) {
		for kid := a.Get(pid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil {
				continue
			}
			ownSpec, ownPct := elementFixedSpec(a, k.Style, containingW)
			switch k.Style.Display {
			case style.DisplayTableColumn:
				w, p := ownSpec, ownPct
				if w < 0 && p <= 0 {
					w, p = fallbackSpec, fallbackPct
				}
				emit(tableSpan(a, kid, "span"), w, p)
			case style.DisplayTableColumnGroup:
				hasColumns := false
				for c := k.FirstKid; c != 0; c = a.Get(c).NextSibling {
					if cs := a.Get(c).Style; cs != nil && (cs.Display == style.DisplayTableColumn || cs.Display == style.DisplayTableColumnGroup) {
						hasColumns = true
						break
					}
				}
				if hasColumns {
					w, p := fallbackSpec, fallbackPct
					if ownSpec >= 0 || ownPct > 0 {
						w, p = ownSpec, ownPct
					}
					walk(kid, w, p)
					continue
				}
				w, p := ownSpec, ownPct
				if w < 0 && p <= 0 {
					w, p = fallbackSpec, fallbackPct
				}
				emit(tableSpan(a, kid, "span"), w, p)
			}
		}
	}
	walk(id, -1, 0)
	return spec, pct
}

func elementFixedSpec(a *Arena, s *style.ComputedStyle, containingW float32) (float32, float32) {
	if s == nil {
		return -1, 0
	}
	if s.WidthCalc.Set {
		if s.WidthCalc.FuncHasPercent() {
			return -1, 0
		}
		w := cellSpecifiedWidth(a, s, containingW)
		if w < 0 {
			return -1, 0
		}
		return w, 0
	}
	if isPctLength(s.Width) {
		return -1, float32(-10000-s.Width) / 100
	}
	if s.Width < 0 {
		return -1, 0
	}
	return s.Width, 0
}

func fixedColumnSpecs(a *Arena, id ObjectID, cells []tableCell, colCount int, firstFixedRow int, spacingH float32, collapse bool, containingW float32) ([]float32, []float32, []float32, []bool) {
	spec := make([]float32, colCount)
	pct := make([]float32, colCount)
	pctChrome := make([]float32, colCount)
	spanSpec := make([]bool, colCount)
	for i := range spec {
		spec[i] = -1
	}
	colSpec, colPct := tableColumnElementSpecs(a, id, containingW)
	spec1 := make([]float32, colCount)
	pct1 := make([]float32, colCount)
	chrome1 := make([]float32, colCount)
	specSpan := make([]float32, colCount)
	pctSpan := make([]float32, colCount)
	chromeSpan := make([]float32, colCount)
	for i := range spec1 {
		spec1[i] = -1
		specSpan[i] = -1
	}
	for i := range cells {
		c := &cells[i]
		if c.row != firstFixedRow || c.col < 0 || c.col >= colCount {
			continue
		}
		specW, pctVal, hasSpec, hasPct := cellFixedSpec(a, c.id, collapse, containingW)
		cellPctChrome := float32(0)
		if cs := a.Get(c.id).Style; cs != nil && cs.BoxSizing != style.BoxSizingBorderBox {
			cellPctChrome = cellChrome(a, c.id, collapse)
		}
		if c.colSpan == 1 {
			if hasSpec && spec1[c.col] < 0 {
				floor := cellChrome(a, c.id, collapse)
				if obj := a.Get(c.id); obj != nil {
					if v := resolveMinWidthFor(a, obj, containingW); v > floor {
						if obj.Style != nil && obj.Style.BoxSizing != style.BoxSizingBorderBox {
							v += floor
						}
						if v > floor {
							floor = v
						}
					}
				}
				if specW < floor {
					specW = floor
				}
				spec1[c.col] = specW
			}
			if hasPct && pctVal > pct1[c.col] {
				pct1[c.col] = pctVal
				chrome1[c.col] = cellPctChrome
			}
			continue
		}
		end := c.col + c.colSpan
		if end > colCount {
			end = colCount
		}
		covered := end - c.col
		if covered < 1 {
			continue
		}
		if hasSpec {
			per := (specW - spacingH*float32(covered-1)) / float32(covered)
			if per < 0 {
				per = 0
			}
			for col := c.col; col < end; col++ {
				if specSpan[col] < 0 {
					specSpan[col] = per
				}
			}
		}
		if hasPct {
			per := pctVal / float32(covered)
			for col := c.col; col < end; col++ {
				if pctSpan[col] == 0 {
					pctSpan[col] = per
					chromeSpan[col] = 0
				}
			}
		}
	}
	for i := 0; i < colCount; i++ {
		switch {
		case i < len(colSpec) && colSpec[i] >= 0:
			spec[i] = colSpec[i]
		case i < len(colPct) && colPct[i] > 0:
			pct[i] = colPct[i]
		case spec1[i] >= 0:
			spec[i] = spec1[i]
		case pct1[i] > 0:
			pct[i] = pct1[i]
			pctChrome[i] = chrome1[i]
		case specSpan[i] >= 0:
			spec[i] = specSpan[i]
			spanSpec[i] = true
		case pctSpan[i] > 0:
			pct[i] = pctSpan[i]
			pctChrome[i] = chromeSpan[i]
		}
	}
	return spec, pct, pctChrome, spanSpec
}

func assignFixedColumns(spec []float32, percent []float32, pctChrome []float32, available float32) []float32 {
	widths := make([]float32, len(spec))
	fixedSum := float32(0)
	for i := range spec {
		if spec[i] >= 0 {
			fixedSum += spec[i]
		}
	}
	if available < fixedSum {
		for i := range spec {
			if spec[i] >= 0 {
				widths[i] = spec[i]
			}
		}
		return widths
	}
	pctTentative := make([]float32, len(spec))
	pctSum := float32(0)
	for i := range spec {
		if spec[i] < 0 && percent[i] > 0 {
			pctTentative[i] = percent[i] * available
			if i < len(pctChrome) {
				pctTentative[i] += pctChrome[i]
			}
			pctSum += pctTentative[i]
		}
	}
	remaining := available - fixedSum
	usedPct := pctSum
	if pctSum > remaining {
		usedPct = remaining
		if pctSum > 0 {
			for i := range spec {
				if pctTentative[i] > 0 {
					pctTentative[i] *= remaining / pctSum
				}
			}
		}
	}
	for i := range spec {
		if spec[i] >= 0 {
			widths[i] = spec[i]
		} else if percent[i] > 0 {
			widths[i] = pctTentative[i]
		}
	}
	excess := available - fixedSum - usedPct
	if excess <= 0 {
		return widths
	}
	autoCount := 0
	for i := range spec {
		if spec[i] < 0 && percent[i] <= 0 {
			autoCount++
		}
	}
	if autoCount > 0 {
		share := excess / float32(autoCount)
		for i := range spec {
			if spec[i] < 0 && percent[i] <= 0 {
				widths[i] = share
			}
		}
		return widths
	}
	nonZeroSpecSum := float32(0)
	zeroSpecCount := 0
	pctTotal := float32(0)
	for i := range spec {
		if spec[i] > 0 {
			nonZeroSpecSum += spec[i]
		} else if spec[i] == 0 {
			zeroSpecCount++
		}
		if spec[i] < 0 && percent[i] > 0 {
			pctTotal += percent[i]
		}
	}
	switch {
	case nonZeroSpecSum > 0:
		for i := range spec {
			if spec[i] > 0 {
				widths[i] += excess * spec[i] / nonZeroSpecSum
			}
		}
	case pctTotal > 0:
		weightSum := float32(0)
		for i := range spec {
			if spec[i] < 0 && percent[i] > 0 {
				weightSum += widths[i]
			}
		}
		if weightSum > 0 {
			for i := range spec {
				if spec[i] < 0 && percent[i] > 0 {
					widths[i] += excess * widths[i] / weightSum
				}
			}
		} else {
			for i := range spec {
				if spec[i] < 0 && percent[i] > 0 {
					widths[i] += excess * percent[i] / pctTotal
				}
			}
		}
	case zeroSpecCount > 0:
		share := excess / float32(zeroSpecCount)
		for i := range spec {
			if spec[i] == 0 {
				widths[i] += share
			}
		}
	}
	return widths
}

func hasPercentColumns(percent []float32) bool {
	for _, p := range percent {
		if p > 0 {
			return true
		}
	}
	return false
}

func assignAutoColumns(colMin, colMax []float32, fixed []bool, percent []float32, available float32, hasOrigin []bool) []float32 {
	n := len(colMin)
	widths := make([]float32, n)
	if n == 0 {
		return widths
	}
	pctSize := make([]float32, n)
	for i := range pctSize {
		pctSize[i] = colMin[i]
		if percent[i] > 0 {
			if v := percent[i] * available; v > pctSize[i] {
				pctSize[i] = v
			}
		}
	}
	guesses := make([][]float32, 4)
	sums := make([]float32, 4)
	for g := range guesses {
		guesses[g] = make([]float32, n)
	}
	for i := 0; i < n; i++ {
		maxV := colMax[i]
		if maxV < colMin[i] {
			maxV = colMin[i]
		}
		if percent[i] > 0 {
			guesses[0][i] = colMin[i]
			guesses[1][i] = pctSize[i]
			guesses[2][i] = pctSize[i]
			guesses[3][i] = pctSize[i]
		} else if fixed[i] {
			guesses[0][i] = colMin[i]
			guesses[1][i] = colMin[i]
			guesses[2][i] = maxV
			guesses[3][i] = maxV
		} else {
			guesses[0][i] = colMin[i]
			guesses[1][i] = colMin[i]
			guesses[2][i] = colMin[i]
			guesses[3][i] = maxV
		}
		for g := range guesses {
			sums[g] += guesses[g][i]
		}
	}
	if available <= sums[0] {
		copy(widths, guesses[0])
		return widths
	}
	for g := 0; g < 3; g++ {
		if available <= sums[g+1] {
			denom := sums[g+1] - sums[g]
			t := float32(0)
			if denom > 0 {
				t = (available - sums[g]) / denom
			}
			for i := range widths {
				widths[i] = guesses[g][i] + t*(guesses[g+1][i]-guesses[g][i])
			}
			return widths
		}
	}
	copy(widths, guesses[3])
	excess := available - sums[3]
	if excess > 0 {
		idxs := make([]int, n)
		for i := range idxs {
			idxs[i] = i
		}
		for col, v := range tierShares(idxs, excess, colMax, percent, fixed, hasOrigin, true) {
			widths[col] += v
		}
	}
	return widths
}

func assignPercentColumns(colMin, colMax []float32, fixed []bool, percent []float32, available float32) []float32 {
	widths := make([]float32, len(colMin))
	used := float32(0)
	for i := range widths {
		if percent[i] <= 0 {
			continue
		}
		w := percent[i] * available
		if w < colMin[i] {
			w = colMin[i]
		}
		widths[i] = w
		used += w
	}
	rest := available - used
	if rest < 0 {
		rest = 0
	}
	subMin := make([]float32, 0, len(colMin))
	subMax := make([]float32, 0, len(colMin))
	subFixed := make([]bool, 0, len(colMin))
	subIndex := make([]int, 0, len(colMin))
	for i := range widths {
		if percent[i] > 0 {
			continue
		}
		subMin = append(subMin, colMin[i])
		subMax = append(subMax, colMax[i])
		subFixed = append(subFixed, fixed[i])
		subIndex = append(subIndex, i)
	}
	sub := distributeColumns(subMin, subMax, rest, subFixed)
	for k, i := range subIndex {
		widths[i] = sub[k]
	}
	if len(subIndex) == 0 && rest > 0 {
		percentSum := float32(0)
		for _, p := range percent {
			percentSum += p
		}
		for i := range widths {
			if percent[i] > 0 && percentSum > 0 {
				widths[i] += rest * percent[i] / percentSum
			}
		}
	}
	return widths
}

func distributeColumns(colMin, colMax []float32, available float32, fixed []bool) []float32 {
	widths := make([]float32, len(colMin))
	totalMax, totalMin := sumOf(colMax), sumOf(colMin)
	flexCount := 0
	flexMax := float32(0)
	for i := range fixed {
		if !fixed[i] {
			flexCount++
			flexMax += colMax[i]
		}
	}
	switch {
	case len(colMin) == 0:
	case totalMax <= available:
		excess := available - totalMax
		for i := range widths {
			widths[i] = colMax[i]
			if flexCount > 0 {
				if !fixed[i] {
					if flexMax > 0 {
						widths[i] += excess * colMax[i] / flexMax
					} else {
						widths[i] += excess / float32(flexCount)
					}
				}
			} else if totalMax > 0 {
				widths[i] += excess * colMax[i] / totalMax
			} else {
				widths[i] += excess / float32(len(colMin))
			}
		}
	case totalMin >= available:
		for i := range widths {
			if totalMin > 0 {
				widths[i] = available * colMin[i] / totalMin
			}
		}
	default:
		room, wanted := available-totalMin, totalMax-totalMin
		for i := range widths {
			widths[i] = colMin[i]
			if wanted > 0 {
				widths[i] += room * (colMax[i] - colMin[i]) / wanted
			}
		}
	}
	for i := range widths {
		if widths[i] < 0 {
			widths[i] = 0
		}
	}
	return widths
}

func sumOf(v []float32) float32 {
	total := float32(0)
	for _, x := range v {
		total += x
	}
	return total
}

func cellChrome(a *Arena, id ObjectID, collapse bool) float32 {
	obj := a.Get(id)
	s := obj.Style
	if s == nil {
		return 0
	}
	ubw := s.UsedBorderWidths()
	chrome := pctLen(a, s.PaddingLeft, obj.W) + pctLen(a, s.PaddingRight, obj.W) + ubw[3] + ubw[1]
	if collapse {
		chrome = pctLen(a, s.PaddingLeft, obj.W) + pctLen(a, s.PaddingRight, obj.W) + ubw[3]
	}
	return chrome
}

func cellFixedSpec(a *Arena, id ObjectID, collapse bool, containingW float32) (float32, float32, bool, bool) {
	obj := a.Get(id)
	s := obj.Style
	if s == nil {
		return 0, 0, false, false
	}
	if s.WidthCalc.Set {
		if s.WidthCalc.FuncHasPercent() {
			return 0, 0, false, false
		}
		w := cellSpecifiedWidth(a, s, containingW)
		if w < 0 {
			return 0, 0, false, false
		}
		if s.BoxSizing != style.BoxSizingBorderBox {
			w += cellChrome(a, id, collapse)
		}
		return w, 0, true, false
	}
	if isPctLength(s.Width) {
		return 0, float32(-10000-s.Width) / 100, false, true
	}
	if s.Width < 0 {
		return 0, 0, false, false
	}
	w := s.Width
	if s.BoxSizing != style.BoxSizingBorderBox {
		w += cellChrome(a, id, collapse)
	}
	return w, 0, true, false
}

func cellMeasures(a *Arena, id ObjectID, collapse bool, containingW float32, ignoreSpecified bool) (float32, float32, float32, float32, float32) {
	obj := a.Get(id)
	minW, maxW := measureInlineContent(a, id)
	if obj.Style != nil && flexWritingVertical(obj.Style) {
		maxW = verticalMaxContentBlock(a, id)
		if minW > maxW {
			minW = maxW
		}
	}
	if obj.Style == nil {
		return minW, maxW, minW, -1, 0
	}
	s := obj.Style
	chrome := cellChrome(a, id, collapse)
	contentMin := minW + chrome
	contentMax := maxW + chrome
	widthChrome := chrome
	if s.BoxSizing == style.BoxSizingBorderBox {
		widthChrome = 0
	}
	minAdj := float32(-1)
	if v := resolveMinWidthFor(a, obj, containingW); v > 0 {
		minAdj = v + widthChrome
	}
	maxAdj := float32(-1)
	if v := resolveMaxWidthFor(a, obj, containingW); v >= 0 {
		maxAdj = v + widthChrome
	}
	outerMin := contentMin
	if maxAdj >= 0 && outerMin > maxAdj {
		outerMin = maxAdj
	}
	if minAdj >= 0 && outerMin < minAdj {
		outerMin = minAdj
	}
	fixedAdj := float32(-1)
	pct := float32(0)
	if !ignoreSpecified {
		switch {
		case s.WidthCalc.Set && !s.WidthCalc.FuncHasPercent():
			if w := cellSpecifiedWidth(a, s, containingW); w >= 0 {
				fixedAdj = w + widthChrome
			}
		case isPctLength(s.Width):
			pct = float32(-10000-s.Width) / 100
		case !s.WidthCalc.Set && s.Width >= 0:
			fixedAdj = s.Width + widthChrome
		}
		if pct > 0 && isPctLength(s.MaxWidth) {
			if mp := float32(-10000-s.MaxWidth) / 100; mp < pct {
				pct = mp
			}
		}
	}
	outerMax := contentMax
	if fixedAdj > outerMax {
		outerMax = fixedAdj
	}
	if maxAdj >= 0 && outerMax > maxAdj {
		outerMax = maxAdj
	}
	if outerMax < outerMin {
		outerMax = outerMin
	}
	outerMaxCons := outerMin
	if fixedAdj >= 0 {
		f := fixedAdj
		if maxAdj >= 0 && f > maxAdj {
			f = maxAdj
		}
		if f > outerMaxCons {
			outerMaxCons = f
		}
	}
	return outerMin, outerMax, outerMaxCons, fixedAdj, pct
}

func cellExtents(a *Arena, id ObjectID, spacingH float32, collapse bool, containingW float32, ignoreSpecified bool) (float32, float32) {
	minW, maxW, _, _, _ := cellMeasures(a, id, collapse, containingW, ignoreSpecified)
	return minW, maxW
}

func cellSpecifiedWidth(a *Arena, s *style.ComputedStyle, containingW float32) float32 {
	if s.WidthCalc.Set {
		if v, ok := s.WidthCalc.Resolve(pctBase(a, containingW), a.ViewportW, a.ViewportH); ok && v >= 0 {
			return v
		}
		return -1
	}
	return pctLen(a, s.Width, containingW)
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

func measureInlineContent(a *Arena, id ObjectID) (minW, maxW float32) {
	return measureInlineContentQuirk(a, id, quirksCellAutoWidth(a, id))
}

func quirksCellAutoWidth(a *Arena, id ObjectID) bool {
	if !a.QuirksMode {
		return false
	}
	s := a.Get(id).Style
	return s != nil && s.Display == style.DisplayTableCell && s.Width < 0 && !s.WidthCalc.Set && s.WidthIntrinsic == style.IntrinsicSizeNone
}

func measureInlineContentQuirk(a *Arena, id ObjectID, noWrapImgs bool) (minW, maxW float32) {
	tableMinW, tableMaxW, isTable := tableIntrinsicWidths(a, id)
	cur := float32(0)
	pending := float32(0)
	imgRun := float32(0)
	noWrap := noWrapStyle(a.Get(id).Style) || (a.Get(id).Node != nil && a.Get(id).Node.HasAttribute("nowrap") && a.Get(id).Style != nil && a.Get(id).Style.Display == style.DisplayTableCell)
	flush := func() {
		if cur > maxW {
			maxW = cur
		}
		if noWrap && cur > minW {
			minW = cur
		}
		cur = 0
		pending = 0
		imgRun = 0
	}
	for kid := a.Get(id).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone {
			continue
		}
		if ps := a.Get(id).Style; ps != nil && ps.Display == style.DisplayTableCell &&
			(k.Style.Display == style.DisplayTableColumn || k.Style.Display == style.DisplayTableColumnGroup) {
			continue
		}
		if k.Node != nil && k.Node.Type == dom.NodeText {
			text := k.Node.DataContent
			if k.Style.WhiteSpace == style.WhiteSpacePreline {
				text = collapseWhitespacePreserveNewlines(text)
			} else if shouldCollapseWhitespace(k) {
				text = collapseWhitespace(text)
			}
			for _, word := range splitWords(text) {
				if word == "\n" {
					flush()
					continue
				}
				w := measureWord(word, k.Style.FontSize, a.Metrics, k.Style.FontSlot(), k.Style.LetterSpacing)
				if word == " " {
					w += k.Style.WordSpacing
				}
				imgRun = 0
				if word != " " && w > minW {
					minW = w
				}
				if word == " " {
					if cur > 0 {
						pending += w
					}
					continue
				}
				cur += pending + w
				pending = 0
			}
			continue
		}
		if k.Node != nil && k.Node.Element() && k.Node.Data == "br" {
			flush()
			continue
		}
		if isReplacedElement(k) && !isBlock(k) {
			w := k.W
			pctW := a.ViewportW
			if k.Style != nil && (isPctLength(k.Style.Width) || (k.Style.WidthCalc.Set && k.Style.WidthCalc.FuncHasPercent())) {
				pctW = -1
			}
			if w <= 0 {
				if rw, _, ok := replacedSize(a, k, pctW); ok {
					w = rw
				}
			}
			kubw := k.Style.UsedBorderWidths()
			chrome := k.Style.PaddingLeft + k.Style.PaddingRight + kubw[3] + kubw[1] +
				marginPctLen(a, k.Style.MarginLeft, -1) + marginPctLen(a, k.Style.MarginRight, -1)
			if dw := resolveBoxWidth(a, k.Style, pctW); dw >= 0 {
				w = dw
				if k.Style.BoxSizing == style.BoxSizingBorderBox {
					w -= k.Style.PaddingLeft + k.Style.PaddingRight + kubw[3] + kubw[1]
				}
				if w < 0 {
					w = 0
				}
			}
			outer := w + chrome
			if noWrapImgs && k.Node != nil && k.Node.Data == "img" {
				if pending == 0 {
					imgRun += outer
				} else {
					imgRun = outer
				}
				if imgRun > minW {
					minW = imgRun
				}
			} else {
				imgRun = 0
				if outer > minW {
					minW = outer
				}
			}
			cur += pending + outer
			pending = 0
			continue
		}
		imgRun = 0
		var subMin, subMax float32
		if isBlock(k) && flexWritingVertical(k.Style) && !flexWritingVertical(a.Get(id).Style) {
			subMax = verticalMaxContentBlock(a, kid)
			subMin = subMax
		} else {
			subMin, subMax = measureInlineContentQuirk(a, kid, noWrapImgs)
		}
		if ps := a.Get(id).Style; ps != nil && (ps.Display == style.DisplayFlex || ps.Display == style.DisplayInlineFlex || ps.Display == style.DisplayTableCell) && !flexMainIsColumn(ps) && isPctFixedTable(k.Style) && subMax < maxFlexMeasureWidth {
			subMax = maxFlexMeasureWidth
		}
		if isBlock(k) || k.Style.Display == style.DisplayInlineBlock {
			kubw := k.Style.UsedBorderWidths()
			chrome := k.Style.PaddingLeft + k.Style.PaddingRight + kubw[3] + kubw[1] +
				marginPctLen(a, k.Style.MarginLeft, -1) + marginPctLen(a, k.Style.MarginRight, -1)
			if k.Node != nil && k.Node.Data == "input" && isReplacedElement(k) && !k.Style.WidthCalc.Set && k.Style.Width <= 0 {
				if rw, _, ok := replacedSize(a, k, a.ViewportW); ok && rw > 0 {
					subMax = rw
					subMin = rw
				}
			}
			if own := declaredOuterW(k.Style); own >= 0 {
				if k.Style.Width >= 0 || k.Style.WidthCalc.Set {
					subMax = own
					subMin = own
				} else {
					if own > subMax {
						subMax = own
					}
					if own > subMin {
						subMin = own
					}
				}
			}
			if floor := flexMargin(k.Style.MinWidth); floor > subMin {
				subMin = floor
			}
			if isBlock(k) && k.Style.Display != style.DisplayInlineBlock {
				flush()
				if subMax+chrome > maxW {
					maxW = subMax + chrome
				}
				if subMin+chrome > minW {
					minW = subMin + chrome
				}
				continue
			}
			if subMin+chrome > minW {
				minW = subMin + chrome
			}
			cur += pending + subMax + chrome
			pending = 0
			continue
		}
		if subMin > minW {
			minW = subMin
		}
		cur += pending + subMax
		pending = 0
	}
	flush()
	if isTable {
		if tableMinW > minW {
			minW = tableMinW
		}
		if tableMaxW > maxW {
			maxW = tableMaxW
		}
	}
	return minW, maxW
}

func declaredOuterW(s *style.ComputedStyle) float32 {
	if s == nil {
		return -1
	}
	w := s.Width
	if s.MaxWidth >= 0 && w > s.MaxWidth {
		w = s.MaxWidth
	}
	if s.MinWidth > w {
		w = s.MinWidth
	}
	if w < 0 {
		return -1
	}
	if s.BoxSizing == style.BoxSizingBorderBox {
		ubw := s.UsedBorderWidths()
		w -= s.PaddingLeft + s.PaddingRight + ubw[3] + ubw[1]
		if w < 0 {
			w = 0
		}
	}
	return w
}

func tableIntrinsicWidths(a *Arena, id ObjectID) (float32, float32, bool) {
	obj := a.Get(id)
	if obj == nil || obj.Style == nil {
		return 0, 0, false
	}
	s := obj.Style
	if s.Display != style.DisplayTable && s.Display != style.DisplayInlineTable {
		return 0, 0, false
	}
	if flexWritingVertical(s) {
		return 0, 0, false
	}
	wrapAnonymousTableBoxes(a, id)
	var rows []tableRow
	collectRows(a, id, &rows)
	if len(rows) == 0 {
		return 0, 0, true
	}
	colCount := 0
	cells := buildTableGrid(a, rows, &colCount)
	if colCount == 0 {
		return 0, 0, true
	}
	spacingH := s.BorderSpacingH
	if s.BorderCollapse {
		spacingH = 0
	}
	containingW := float32(0)
	if resolveBoxWidth(a, s, -1) >= 0 {
		containingW = a.ViewportW
	}
	firstFixedRow := -1
	if s.TableLayout == "fixed" {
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
	colMin, colMax, _ := columnExtents(a, id, cells, colCount, spacingH, s.BorderCollapse, containingW, firstFixedRow)
	merged := mergedEmptyCols(a, id, cells, colCount, containingW, !s.BorderCollapse && firstFixedRow < 0)
	collapsed := collapsedTableColumns(a, id, colCount)
	visible := 0
	minW := float32(0)
	maxW := float32(0)
	for i := 0; i < colCount; i++ {
		if i < len(merged) && merged[i] {
			continue
		}
		visible++
		if i < len(collapsed) && collapsed[i] {
			continue
		}
		minW += colMin[i]
		maxW += colMax[i]
	}
	minW += spacingH * float32(visible+1)
	maxW += spacingH * float32(visible+1)
	if maxW < minW {
		maxW = minW
	}
	return minW, maxW, true
}

func cellContentBottom(a *Arena, cellID ObjectID) float32 {
	cell := a.Get(cellID)
	contentY := cell.Y + cell.BorderTop + cell.PaddingTop
	bottom := float32(0)
	for kid := cell.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style != nil && k.Style.Display == style.DisplayNone {
			continue
		}
		if k.Style != nil && (k.Style.Position == style.PositionAbsolute || k.Style.Position == style.PositionFixed) {
			continue
		}
		b := k.Y + k.BorderH() + k.MarginBottom - contentY
		if b > bottom {
			bottom = b
		}
	}
	if cell.floatBottomL > bottom {
		bottom = cell.floatBottomL
	}
	if cell.floatBottomR > bottom {
		bottom = cell.floatBottomR
	}
	return bottom
}
