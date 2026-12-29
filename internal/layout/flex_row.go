package layout

import (
	"sort"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

func layoutFlexRow(a *Arena, id ObjectID, containingW float32) float32 {
	obj := a.Get(id)
	contentX := obj.X + obj.BorderLeft + obj.PaddingLeft
	contentY := obj.Y + obj.BorderTop + obj.PaddingTop
	contentW := obj.W
	if contentW <= 0 && resolveBoxWidth(a, obj.Style, containingW) < 0 {
		contentW = containingW - obj.BorderLeft - obj.PaddingLeft - obj.PaddingRight - obj.BorderRight
	}
	if contentW < 0 {
		contentW = 0
	}
	mainW := contentW - flexMainScrollbarGutter(obj.Style, false)
	if mainW < 0 {
		mainW = 0
	}
	type item struct {
		id        ObjectID
		obj       *Object
		basis     float32
		grow      float32
		measured  bool
		pct       float32
		srcX      float32
		contentW  float32
		minW      float32
		declared  bool
		atMax     bool
		blockKids bool
		order     int
		align     string
		base      float32
		lastBase  float32
		hasBase   bool
		hasLast   bool
	}
	var items []item
	var collapsedIDs []ObjectID
	gap := resolveGap(a, obj.Style.ColumnGap, contentW, true)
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
		k.DefiniteH = -1
		k.flags &^= flagFlexSized
		if k.Style.Visibility == "collapse" {
			collapsedIDs = append(collapsedIDs, kid)
			continue
		}
		items = append(items, item{id: kid, obj: k, grow: k.Style.FlexGrow, order: k.Style.Order})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].order < items[j].order })
	n := len(items)
	if n == 0 {
		maxH := float32(0)
		for _, cid := range collapsedIDs {
			ck := a.Get(cid)
			ck.X, ck.Y = contentX, contentY
			resolveBoxSizes(a, ck, contentW, definiteH(a, id))
			ck = a.Get(cid)
			ck.W = 0
			h := flexMarginTop(a, ck.Style, contentW) + flexMarginBottom(a, ck.Style, contentW) + ck.BorderH()
			if h > maxH {
				maxH = h
			}
		}
		if len(collapsedIDs) == 0 {
			container := a.Get(id)
			if container.Style != nil && flexWritingVertical(container.Style) && container.Node != nil && dom.IsContentEditable(container.Node) && container.flags&flagFlexSized == 0 && resolveBoxWidth(a, container.Style, containingW) < 0 {
				if lh, _ := runHeights(a.Metrics, container.Style.FontSize, container.Style.FontSlot(), container.Style.LineHeight); lh > 0 && container.W > lh {
					container.W = lh
					clampWidth(a, container, containingW)
				}
			}
		}
		return maxH
	}
	for i := range items {
		s := items[i].obj.Style
		basis := float32(-1)
		switch {
		case s.FlexBasisIntrinsic != style.IntrinsicSizeNone:
			basis = flexBasisIntrinsicW(a, items[i].id, s.FlexBasisIntrinsic, contentW)
		case strings.EqualFold(strings.TrimSpace(s.FlexBasisRaw), "content"):
		case s.FlexBasis >= 0:
			basis = s.FlexBasis
			if isPctLength(s.Width) {
				items[i].pct = -10000 - s.Width
			}
		case isPctLength(s.FlexBasis):
			basis = pctLen(a, s.FlexBasis, contentW)
		case s.Width >= 0:
			basis = s.Width
		case resolveBoxWidth(a, s, contentW) >= 0:
			basis = resolveBoxWidth(a, s, contentW)
			items[i].pct = -10000 - s.Width
		}
		if basis < 0 {
			items[i].basis = -1
			continue
		}
		if s.BoxSizing != style.BoxSizingBorderBox {
			ubw := s.UsedBorderWidths()
			basis += pctLen(a, s.PaddingLeft, contentW) + pctLen(a, s.PaddingRight, contentW) + ubw[1] + ubw[3]
		}
		clamped := clampFlexBasis(a, a.Get(items[i].id), basis, contentW)
		items[i].basis = clamped
		items[i].atMax = clamped < basis
		items[i].declared = true
		it := a.Get(items[i].id)
		it.X, it.Y = contentX, contentY
		if flexItemNeedsMeasurement(a, items[i].id) {
			blockIntoMeasure(a, items[i].id, maxFlexMeasureWidth, pctBase(a, contentW))
			it = a.Get(items[i].id)
			inlineInto(a, items[i].id)
			it = a.Get(items[i].id)
		}
		extra := it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight
		var floor float32
		if it.Style.MinWidthAuto {
			if minMain, ok := inputPercentAutoMinMain(a, it, false); ok {
				floor = minMain + extra
			} else if hasSizeContainment(it.Style) || it.Style.ScrollsX() {
				floor = 0
			} else {
				if flexWritingVertical(it.Style) {
					floor = verticalLineBlockExtent(a, items[i].id) + extra
				} else {
					floor = inlineMinWidth(a, items[i].id, contentW) + extra
				}
				if items[i].basis < floor && it.Style.Width >= 0 {
					floor = items[i].basis
				}
			}
		} else {
			floor = resolveMinWidthFor(a, it, contentW)
			if it.Style.BoxSizing != style.BoxSizingBorderBox {
				floor += extra
			}
		}
		if floor < 0 {
			floor = 0
		}
		items[i].minW = floor
	}

	obj = a.Get(id)
	contentH := obj.H
	alignItems := obj.Style.AlignItems
	definiteCross := flexDefiniteCross(a, obj, contentH)
	crossBase := float32(-1)
	if definiteCross {
		crossBase = contentH
	}

	for i := range items {
		if items[i].basis >= 0 {
			continue
		}
		it := a.Get(items[i].id)
		it.X, it.Y = contentX, contentY
		clearInlineLaidOut(a, items[i].id)
		blockIntoMeasure(a, items[i].id, maxFlexMeasureWidth, pctBase(a, contentW))
		it = a.Get(items[i].id)
		if it.W <= 0 {
			it.W = maxFlexMeasureWidth - it.PaddingLeft - it.PaddingRight - it.BorderLeft - it.BorderRight
			it = a.Get(items[i].id)
		}
		inlineInto(a, items[i].id)
		it = a.Get(items[i].id)
		contentWidth := float32(0)
		var srcX float32
		if !hasSizeContainment(it.Style) {
			var right float32
			var ok bool
			srcX, right, ok = inlineExtentTrimSpace(a, items[i].id)
			if ok {
				contentWidth = right - srcX
			}
			if !ok || contentWidth <= 0 {
				if blockW := itemMaxContentW(a, items[i].id); blockW > 0 {
					contentWidth = blockW
					items[i].blockKids = true
				}
			}
		}
		if candidate := flexPctFixedTableW(a, items[i].id, contentW); candidate > contentWidth {
			contentWidth = candidate
			items[i].blockKids = true
		}
		if isPctFixedTable(it.Style) {
			contentWidth = maxFlexMeasureWidth
			items[i].pct = -10000 - it.Style.Width
		}
		if flexWritingVertical(it.Style) && inlineVerticalEligible(a, items[i].id) && it.Style.Width < 0 && !isPctLength(it.Style.Width) && !it.Style.WidthCalc.Set {
			if w := verticalLineBlockExtentStretched(a, items[i].id, contentH, definiteCross, alignItems, contentH); w > 0 {
				contentWidth = w
			}
		}
		if contentWidth == 0 && isReplacedElement(it) {
			rw, _, rok := replacedSize(a, it, contentW)
			if rok && rw > 0 {
				contentWidth = rw
			} else if it.W > 0 {
				contentWidth = it.W
			}
		}
		transferredW := float32(-1)
		crossSizeDefinite := obj.DefiniteH >= 0 || resolveBoxHeight(a, obj.Style, definiteH(a, obj.Parent)) >= 0
		useTransferred := isReplacedElement(it) && flexIsStretch(it.Style, alignItems) && crossSizeDefinite &&
			it.Style.Height < 0 && !it.Style.HeightCalc.Set && !isPctLength(it.Style.Height)
		if useTransferred {
			if w, h, ok := flexRowTransferredMainW(a, it, contentH, definiteCross, alignItems, contentH, contentW); ok {
				contentWidth = w
				transferredW = w
				it.H = h
			} else {
				useTransferred = false
			}
		}
		if !useTransferred {
			lo, hi := flexContentBounds(a, it, contentW)
			if lo > 0 && contentWidth < lo {
				contentWidth = lo
			}
			if hi >= 0 && contentWidth > hi {
				contentWidth = hi
			}
		}
		it.W = contentWidth
		items[i].basis = contentWidth + it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight
		if it.Style != nil {
			switch it.Style.Display {
			case style.DisplayFlex, style.DisplayInlineFlex, style.DisplayGrid, style.DisplayInlineGrid, style.DisplayTable, style.DisplayInlineTable:
				items[i].blockKids = true
			}
		}
		if hasBlockChild(a, items[i].id) {
			items[i].blockKids = true
		}
		items[i].measured = !items[i].blockKids
		items[i].srcX = srcX
		items[i].contentW = contentWidth
		extra := it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight
		minW := float32(0)
		scrollMainW := it.Style == nil || it.Style.ScrollsX()
		if it.Style.MinWidthAuto {
			if minMain, ok := inputPercentAutoMinMain(a, it, false); ok {
				minW = minMain + extra
			} else if !hasSizeContainment(it.Style) && !scrollMainW {
				if flexWritingVertical(it.Style) {
					minW = verticalLineBlockExtentStretched(a, items[i].id, contentH, definiteCross, alignItems, contentH) + extra
				} else {
					minW = inlineMinWidth(a, items[i].id, contentW) + extra
				}
			}
		} else {
			minW = resolveMinWidthFor(a, it, contentW)
			if it.Style.BoxSizing != style.BoxSizingBorderBox {
				minW += extra
			}
		}
		if it.Style.MinWidthAuto && scrollMainW {
			minW = 0
		} else if transferredW >= 0 && it.Style.MinWidthAuto {
			if transferredW+extra < minW {
				minW = transferredW + extra
			}
		} else {
			if lo, _ := flexContentBounds(a, it, contentW); lo > 0 && lo+extra > minW {
				minW = lo + extra
			}
		}
		if it.Style.MinWidthAuto {
			if maxW := resolveMaxWidthFor(a, it, contentW); maxW >= 0 {
				if it.Style.BoxSizing != style.BoxSizingBorderBox {
					maxW += extra
				}
				if maxW < minW {
					minW = maxW
				}
			}
		}
		items[i].minW = minW
	}

	orderReverse := a.Get(id).Style.FlexDirection == style.FlexRowReverse
	mainStartRight := orderReverse
	if flexWritingVertical(a.Get(id).Style) {
		switch a.Get(id).Style.WritingMode {
		case "vertical-rl", "sideways-rl":
			mainStartRight = !mainStartRight
		}
	} else if a.Get(id).Style.Direction == "rtl" {
		mainStartRight = !mainStartRight
	}
	reverse := mainStartRight

	wrap := a.Get(id).Style.FlexWrap
	balanced := wrap == style.FlexWrapBalance || wrap == style.FlexWrapReverseBalance
	lineOf := make([]int, n)
	lineCount := 0
	used := float32(0)
	lineOpen := false
	wrapTolerance := float32(len(items)) * contentW * 5e-6
	for i := range items {
		m := a.Get(items[i].id).Style
		hypothetical := items[i].basis
		if items[i].minW > hypothetical {
			hypothetical = items[i].minW
		}
		outer := hypothetical + flexMarginLeft(a, m, contentW) + flexMarginRight(a, m, contentW)
		if balanced && outer < 0 {
			outer = 0
		}
		if lineOpen {
			if used+gap+outer > mainW+wrapTolerance && wrap != style.FlexNowrap {
				lineCount++
				lineOpen = false
				used = 0
			} else {
				used += gap
			}
		}
		lineOf[i] = lineCount
		used += outer
		lineOpen = true
	}
	lineCount++

	if flexWritingVertical(a.Get(id).Style) && resolveBoxWidth(a, a.Get(id).Style, containingW) < 0 && a.Get(id).flags&flagFlexSized == 0 {
		lineUsed := make([]float32, lineCount)
		lineItems := make([]int, lineCount)
		for i := range items {
			m := a.Get(items[i].id).Style
			lineUsed[lineOf[i]] += items[i].basis + flexMarginLeft(a, m, contentW) + flexMarginRight(a, m, contentW)
			lineItems[lineOf[i]]++
		}
		usedMain := float32(0)
		for l := 0; l < lineCount; l++ {
			if lineItems[l] > 1 {
				lineUsed[l] += gap * float32(lineItems[l]-1)
			}
			if lineUsed[l] > usedMain {
				usedMain = lineUsed[l]
			}
		}
		if usedMain > 0 && usedMain < contentW {
			contentW = usedMain
			a.Get(id).W = contentW
			clampWidth(a, a.Get(id), containingW)
			contentW = a.Get(id).W
		}
	}

	for l := 0; l < lineCount; l++ {
		var lineBasis, lineMargins, growSum, shrinkWeight float32
		count := 0
		for i := range items {
			if lineOf[i] != l {
				continue
			}
			m := a.Get(items[i].id).Style
			lineBasis += items[i].basis
			lineMargins += flexMarginLeft(a, m, contentW) + flexMarginRight(a, m, contentW)
			growSum += items[i].grow
			shrinkWeight += items[i].basis * m.FlexShrink
			count++
		}
		if count == 0 {
			continue
		}
		avail := mainW - lineMargins - gap*float32(count-1)
		if avail < 0 {
			avail = 0
		}
		free := avail - lineBasis
		if free > 0 && growSum > 0 {
			frozen := make([]bool, len(items))
			for spare, weight := free, growSum; spare > 0 && weight > 0; {
				shareSpace := spare
				if weight < 1 {
					shareSpace = spare * weight
				}
				var excess float32
				for i := range items {
					if lineOf[i] != l || items[i].grow <= 0 || frozen[i] {
						continue
					}
					want := items[i].basis + shareSpace*items[i].grow/weight
					if clamped := clampFlexBasis(a, a.Get(items[i].id), want, contentW); clamped < want {
						excess += want - clamped
						items[i].basis = clamped
						frozen[i] = true
						continue
					}
					items[i].basis = want
				}
				spare = excess
				weight = 0
				for i := range items {
					if lineOf[i] == l && items[i].grow > 0 && !frozen[i] {
						weight += items[i].grow
					}
				}
			}
		} else if free < 0 && shrinkWeight > 0 {
			frozen := make([]bool, len(items))
			for i := range items {
				if lineOf[i] == l && items[i].atMax {
					frozen[i] = true
				}
			}
			for pass := 0; pass < 2; pass++ {
				var weight, basisSum float32
				for i := range items {
					if lineOf[i] != l {
						continue
					}
					if !frozen[i] {
						weight += items[i].basis * a.Get(items[i].id).Style.FlexShrink
					}
					basisSum += items[i].basis
				}
				free = avail - basisSum
				if free >= 0 || weight <= 0 {
					break
				}
				for i := range items {
					if lineOf[i] != l || frozen[i] {
						continue
					}
					share := free * (items[i].basis * a.Get(items[i].id).Style.FlexShrink) / weight
					w := items[i].basis + share
					if items[i].minW > 0 && w < items[i].minW {
						w = items[i].minW
						frozen[i] = true
					}
					if w < 0 {
						w = 0
					}
					items[i].basis = w
				}
			}
		}
		for i := range items {
			if lineOf[i] != l {
				continue
			}
			if items[i].minW > 0 && items[i].basis < items[i].minW {
				items[i].basis = items[i].minW
			}
		}
	}

	for i := range items {
		it := a.Get(items[i].id)
		mainContentW := items[i].basis - it.PaddingLeft - it.PaddingRight - it.BorderLeft - it.BorderRight
		h, ok := flexReplacedCrossH(a, it, mainContentW, contentH)
		if ok {
			it.H = h
		}
	}

	justify := a.Get(id).Style.JustifyContent
	for i := range items {
		it := a.Get(items[i].id)
		if it.BorderH() > 0 {
			continue
		}
		it.X, it.Y = contentX, contentY
		inlineLaidOut := it.flags&flagInlineLaidOut != 0
		measuredH := it.H
		blockInto(a, items[i].id, contentW)
		it = a.Get(items[i].id)
		if !blockifiesChildren(it.Style) {
			inlineInto(a, items[i].id)
		}
		if inlineLaidOut {
			it = a.Get(items[i].id)
			it.H = measuredH
		}
	}
	for i := range items {
		it := a.Get(items[i].id)
		items[i].align = flexAlignName(it.Style, alignItems)
		switch flexBaselineKind(items[i].align) {
		case flexBaselineFirst:
			if off, ok := objectBaseline(a, items[i].id, false); ok {
				items[i].base, items[i].hasBase = off, true
			}
		case flexBaselineLast:
			if off, ok := objectBaseline(a, items[i].id, true); ok {
				items[i].lastBase, items[i].hasLast = off, true
			}
			if writingSide(it.Style) != 0 {
				if writingSide(obj.Style) == 0 {
					items[i].lastBase, items[i].hasLast = it.BorderH(), true
				} else {
					items[i].lastBase, items[i].hasLast = it.BorderH()/2, true
				}
			}
		}
		if flexWritingVertical(obj.Style) && writingSide(it.Style) != 0 && !hasInFlowLineBoxes(a, items[i].id) {
			if items[i].hasBase {
				items[i].base = it.BorderH() / 2
			}
			if items[i].hasLast {
				items[i].lastBase = it.BorderH() / 2
			}
		}
	}

	lineCross := make([]float32, lineCount)
	for l := 0; l < lineCount; l++ {
		for i := range items {
			if lineOf[i] != l {
				continue
			}
			it := a.Get(items[i].id)
			h := flexMarginTop(a, it.Style, contentW) + flexMarginBottom(a, it.Style, contentW) + it.BorderH()
			if h > lineCross[l] {
				lineCross[l] = h
			}
		}
	}
	if lineCount == 1 {
		for _, cid := range collapsedIDs {
			ck := a.Get(cid)
			ck.X, ck.Y = contentX, contentY
			resolveBoxSizes(a, ck, contentW, contentH)
			ck = a.Get(cid)
			ck.W = 0
			h := flexMarginTop(a, ck.Style, contentW) + flexMarginBottom(a, ck.Style, contentW) + ck.BorderH()
			if h > lineCross[0] {
				lineCross[0] = h
			}
		}
	}
	wrapReverse := wrap == style.FlexWrapReverse || wrap == style.FlexWrapReverseBalance
	firstGroups := make([]baselineGroup, lineCount)
	lastGroups := make([]baselineGroup, lineCount)
	for i := range items {
		kind := flexBaselineKind(items[i].align)
		if kind == flexBaselineNone {
			continue
		}
		it := a.Get(items[i].id)
		base := it.BorderH()
		if kind == flexBaselineLast && items[i].hasLast {
			base = items[i].lastBase
		} else if kind == flexBaselineFirst && items[i].hasBase {
			base = items[i].base
		}
		mStart, mEnd := flexMarginTop(a, it.Style, contentW), flexMarginBottom(a, it.Style, contentW)
		if wrapReverse {
			mStart, mEnd = mEnd, mStart
		}
		asc, desc := baselineAscentDescent(base, it.BorderH(), mStart, mEnd, !wrapReverse)
		if kind == flexBaselineLast {
			lastGroups[lineOf[i]].add(asc, desc)
		} else {
			firstGroups[lineOf[i]].add(asc, desc)
		}
	}
	if !(lineCount == 1 && definiteCross && normalizeAxis(obj.Style.AlignContent) == "") {
		for l := 0; l < lineCount; l++ {
			for _, g := range []baselineGroup{firstGroups[l], lastGroups[l]} {
				if ext := g.ascent + g.descent; g.any && ext > lineCross[l] {
					lineCross[l] = ext
				}
			}
		}
	}
	if !definiteCross && lineCount == 1 && contentH > lineCross[0] {
		minH := resolveBoxMinHeight(a, obj.Style, definiteH(a, obj.Parent))
		if obj.Style != nil && obj.Style.BoxSizing == style.BoxSizingBorderBox {
			minH -= obj.PaddingTop + obj.PaddingBottom + obj.BorderTop + obj.BorderBottom
		}
		if minH > 0 && contentH <= minH+0.5 {
			lineCross[0] = contentH
		}
	}
	singleLineMaxCross := float32(-1)
	if !definiteCross && lineCount == 1 && obj.Style.FlexWrap == style.FlexNowrap {
		pb := obj.PaddingTop + obj.PaddingBottom + obj.BorderTop + obj.BorderBottom
		if maxH := resolveBoxMaxHeight(a, obj.Style, definiteH(a, obj.Parent)); maxH >= 0 {
			if obj.Style.BoxSizing == style.BoxSizingBorderBox {
				maxH -= pb
			}
			if maxH < 0 {
				maxH = 0
			}
			singleLineMaxCross = maxH
			if lineCross[0] > maxH {
				lineCross[0] = maxH
			}
		}
		if minH := resolveBoxMinHeight(a, obj.Style, definiteH(a, obj.Parent)); minH > 0 {
			if obj.Style.BoxSizing == style.BoxSizingBorderBox {
				minH -= pb
			}
			if minH > lineCross[0] {
				lineCross[0] = minH
			}
		}
	}
	crossGap := resolveGapV(a, obj.Style.RowGap, contentH, definiteCross)
	crossUsed := float32(0)
	for _, h := range lineCross {
		crossUsed += h
	}
	if lineCount > 1 {
		crossUsed += crossGap * float32(lineCount-1)
	}
	crossExact := obj.DefiniteH >= 0 || resolveBoxHeight(a, obj.Style, definiteH(a, obj.Parent)) >= 0
	if definiteCross && normalizeAxis(obj.Style.AlignContent) == "" {
		if lineCount == 1 {
			if crossExact || contentH > lineCross[0] {
				lineCross[0] = contentH
			}
			crossUsed = lineCross[0]
		} else if remaining := contentH - crossUsed; remaining > 0 && lineCount > 0 {
			share := remaining / float32(lineCount)
			for l := range lineCross {
				lineCross[l] += share
			}
			crossUsed = 0
			for _, h := range lineCross {
				crossUsed += h
			}
			crossUsed += crossGap * float32(lineCount-1)
		}
	}
	crossRemaining := contentH - crossUsed
	if crossRemaining < 0 {
		crossRemaining = 0
	}
	crossLead, crossTrackGap := distributeFlex(alignContentMode(obj.Style.AlignContent, wrapReverse), wrapReverse, crossRemaining, crossGap, lineCount)
	lineY := make([]float32, lineCount)
	{
		y := contentY + crossLead
		for order := 0; order < lineCount; order++ {
			l := order
			if wrapReverse {
				l = lineCount - 1 - order
			}
			lineY[l] = y
			y += lineCross[l] + crossTrackGap
		}
	}

	maxBottom := float32(0)
	placedLine := make([]bool, lineCount)
	for order := 0; order < lineCount; order++ {
		l := order
		if wrap == style.FlexWrapReverse || wrap == style.FlexWrapReverseBalance {
			l = lineCount - 1 - order
		}
		var line []int
		for i := range items {
			if lineOf[i] == l {
				line = append(line, i)
			}
		}
		if len(line) == 0 {
			continue
		}
		remaining := contentW - gap*float32(len(line)-1)
		for _, i := range line {
			m := a.Get(items[i].id).Style
			remaining -= items[i].basis + flexMarginLeft(a, m, contentW) + flexMarginRight(a, m, contentW)
		}
		autoMargins := 0
		for _, i := range line {
			m := a.Get(items[i].id).Style
			if m.MarginLeftAuto {
				autoMargins++
			}
			if m.MarginRightAuto {
				autoMargins++
			}
		}
		autoShare := float32(0)
		autoTotal := float32(0)
		if autoMargins > 0 {
			if remaining > 0 {
				autoTotal = remaining
				autoShare = remaining / float32(autoMargins)
			}
			remaining = 0
		}
		justifyMode, justifyReverse := physicalJustify(justify, reverse)
		lead, trackGap := distributeFlex(justifyMode, justifyReverse, remaining, gap, len(line))
		if autoMargins > 0 {
			lead = 0
		}
		if mainStartRight {
			for l, r := 0, len(line)-1; l < r; l, r = l+1, r-1 {
				line[l], line[r] = line[r], line[l]
			}
		}

		cursor := contentX + lead
		autoSeen := 0
		for lineIdx, i := range line {
			it := a.Get(items[i].id)
			mTop := flexMarginTop(a, it.Style, contentW)
			mLeft := flexMarginLeft(a, it.Style, contentW)
			mRight := flexMarginRight(a, it.Style, contentW)
			autoMargin := func() float32 {
				autoSeen++
				if autoSeen == autoMargins {
					return autoTotal - autoShare*float32(autoMargins-1)
				}
				return autoShare
			}
			if it.Style.MarginLeftAuto {
				mLeft = autoMargin()
			}
			if it.Style.MarginRightAuto {
				mRight = autoMargin()
			}
			finalX := cursor + mLeft
			if autoMargins > 0 && lineIdx == len(line)-1 && it.Style.MarginLeftAuto && !it.Style.MarginRightAuto {
				finalX = contentX + contentW - mRight - it.BorderW()
			}
			prevX, prevY := it.X, it.Y
			if it.Style.Height < 0 {
				align := flexAlignName(it.Style, alignItems)
				if align == "" {
					align = "stretch"
				}
				if normalizeAxis(align) == "stretch" {
					pb := it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom + mTop + flexMarginBottom(a, it.Style, contentW)
					h := lineCross[l] - pb
					if h < 0 {
						h = 0
					}
					h = flexClampContentH(a, it, h, contentH)
					it.H = h
					it.DefiniteH = h
					it = a.Get(items[i].id)
				}
			}
			if items[i].basis >= 0 && (it.Style.Width < 0 || it.Style.Display == style.DisplayTable) {
				container := a.Get(id)
				shrinkToFitMain := container.Style != nil && resolveBoxWidth(a, container.Style, containingW) < 0 &&
					(isOutOfFlow(container.Style) || container.Style.Display == style.DisplayInlineFlex || container.Style.Display == style.DisplayInlineGrid)
				skipFreeze := isReplacedElement(it) && !items[i].declared && items[i].grow == 0 && it.DefiniteH >= 0 && shrinkToFitMain
				if skipFreeze {
					if w, ok := flexStretchTransferW(a, it, containingW, contentW, it.DefiniteH); ok {
						it.W = w
						it.flags |= flagFlexSized
					}
				}
				if !skipFreeze {
					w := items[i].basis - it.PaddingLeft - it.PaddingRight - it.BorderLeft - it.BorderRight
					if w < 0 {
						w = 0
					}
					it.W = w
					it.flags |= flagFlexSized
				}
			}
			if s := it.Style; s != nil && (s.Height >= 0 || s.HeightCalc.Set || isPctLength(s.Height)) {
				if h, ok := rowCrossExplicitHeight(a, it, s, contentH, definiteCross); ok {
					it.H = h
				}
			}
			it.X = finalX
			it.Y = lineY[l] + mTop
			if items[i].measured {
				shrunk := it.W+0.5 < items[i].contentW
				var h float32
				var wrapped bool
				if shrunk {
					h, wrapped = reflowInlineWords(a, items[i].id, it.W, finalX+it.BorderLeft+it.PaddingLeft, it.Y+it.BorderTop+it.PaddingTop)
				}
				if wrapped {
					if it.Style.Height < 0 && h > 0 {
						it.H = h
						it = a.Get(items[i].id)
					}
				} else {
					extra := float32(0)
					if spare := it.W - items[i].contentW; spare > 0 {
						switch it.Style.TextAlign {
						case style.TextAlignCenter:
							extra = spare / 2
						case style.TextAlignRight:
							extra = spare
						}
					}
					shiftInlineContent(a, items[i].id, finalX+it.BorderLeft+it.PaddingLeft+extra-items[i].srcX, lineY[l]+mTop-prevY)
				}
			} else {
				containW := it.W
				if items[i].pct > 0 {
					containW = items[i].basis * 100 / items[i].pct
				} else if items[i].declared && it.Style.Width == -1 {
					containW = items[i].basis + it.MarginLeft + it.MarginRight
				} else if items[i].blockKids && it.Style.Width == -1 {
					w := items[i].basis - it.PaddingLeft - it.PaddingRight - it.BorderLeft - it.BorderRight
					if w < 0 {
						w = 0
					}
					it.W = w
					containW = items[i].basis + it.MarginLeft + it.MarginRight
				}
				pctW := pctBase(a, contentW)
				if items[i].pct > 0 {
					pctW = containW
				}
				measureHV := blockIntoMeasureHV
				if items[i].declared && it.Style.WidthCalc.Set {
					measureHV = blockIntoSizedMeasureHV
				}
				if !flexItemNeedsMeasurement(a, items[i].id) {
					it.X = finalX
					it.Y = lineY[l] + mTop
				} else if items[i].blockKids {
					clearInlineLaidOut(a, items[i].id)
					measureHV(a, items[i].id, containW, pctW, crossBase)
					it = a.Get(items[i].id)
				} else {
					prevW := it.W
					if hasBlockChild(a, items[i].id) {
						clearInlineLaidOut(a, items[i].id)
						measureHV(a, items[i].id, containW, pctW, crossBase)
						it = a.Get(items[i].id)
					} else {
						measureHV(a, items[i].id, containW, pctW, crossBase)
						it = a.Get(items[i].id)
						if it.W != prevW {
							clearInlineLaidOut(a, items[i].id)
							measureHV(a, items[i].id, containW, pctW, crossBase)
							it = a.Get(items[i].id)
						} else {
							shiftInlineContent(a, items[i].id, finalX-prevX, lineY[l]+mTop-prevY)
							if it.H == 0 && !definiteCross && flexBaselineKind(items[i].align) != flexBaselineNone && hasInFlowLineBoxes(a, items[i].id) {
								clearInlineLaidOut(a, items[i].id)
								blockIntoMeasureHV(a, items[i].id, containW, pctW, crossBase)
								it = a.Get(items[i].id)
							}
						}
					}
				}
				inlineInto(a, items[i].id)
				it = a.Get(items[i].id)
			}
			if items[i].basis >= 0 && it.Style.Width >= 0 {
				want := items[i].basis - it.PaddingLeft - it.PaddingRight - it.BorderLeft - it.BorderRight
				if want < 0 {
					want = 0
				}
				if it.W != want {
					it.W = want
					it = a.Get(items[i].id)
					clearInlineLaidOut(a, items[i].id)
					blockIntoSizedMeasure(a, items[i].id, want, pctBase(a, contentW))
					inlineInto(a, items[i].id)
					it = a.Get(items[i].id)
				}
			}
			if !flexIsStretch(it.Style, alignItems) {
				if h, ok := flexReplacedCrossH(a, it, it.W, contentH); ok {
					it.H = h
				}
			}
			cursor += mLeft + items[i].basis + mRight + trackGap
		}
		placedLine[l] = true
		grown := float32(0)
		if !(lineCount == 1 && definiteCross && normalizeAxis(obj.Style.AlignContent) == "") {
			for i := range items {
				if lineOf[i] != l {
					continue
				}
				it := a.Get(items[i].id)
				h := flexMarginTop(a, it.Style, contentW) + flexMarginBottom(a, it.Style, contentW) + it.BorderH()
				if singleLineMaxCross >= 0 && h > singleLineMaxCross {
					h = singleLineMaxCross
				}
				if h > lineCross[l] {
					grown = h - lineCross[l]
					lineCross[l] = h
				}
			}
		}
		if grown > 0 {
			crossUsed = 0
			for _, h := range lineCross {
				crossUsed += h
			}
			if lineCount > 1 {
				crossUsed += crossGap * float32(lineCount-1)
			}
			crossRemaining = contentH - crossUsed
			if crossRemaining < 0 {
				crossRemaining = 0
			}
			crossLead, crossTrackGap = distributeFlex(alignContentMode(obj.Style.AlignContent, wrapReverse), wrapReverse, crossRemaining, crossGap, lineCount)
			y := contentY + crossLead
			for order := 0; order < lineCount; order++ {
				ll := order
				if wrapReverse {
					ll = lineCount - 1 - order
				}
				if dy := y - lineY[ll]; dy != 0 {
					if placedLine[ll] {
						for i := range items {
							if lineOf[i] == ll {
								shiftSubtree(a, items[i].id, 0, dy)
							}
						}
					}
					lineY[ll] = y
				}
				y += lineCross[ll] + crossTrackGap
			}
		}

		cross := lineCross[l]
		for _, i := range line {
			it := a.Get(items[i].id)
			mTop := flexMarginTop(a, it.Style, contentW)
			mBottom := flexMarginBottom(a, it.Style, contentW)
			align := flexAlignName(it.Style, alignItems)
			if align == "" {
				align = "stretch"
			}
			autoCrossTop := it.Style.MarginTopAuto
			autoCrossBottom := it.Style.MarginBottomAuto
			if align == "stretch" && !autoCrossTop && !autoCrossBottom && it.Style.Height < 0 && !it.Style.HeightCalc.Set && !isPctLength(it.Style.Height) {
				pb := it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom + mTop + mBottom
				stretchedH := float32(0)
				if cross > pb {
					stretchedH = cross - pb
				}
				stretchedH = flexClampContentH(a, it, stretchedH, contentH)
				if stretchedH != it.H || it.DefiniteH != stretchedH {
					it.H = stretchedH
					it.DefiniteH = stretchedH
					if hasStretchHeightDependency(a, items[i].id) || flexWritingVertical(it.Style) || imposedHeightAffectsContent(a, items[i].id) {
						it = a.Get(items[i].id)
						clearInlineLaidOut(a, items[i].id)
						blockIntoSized(a, items[i].id, it.W)
						inlineInto(a, items[i].id)
						it = a.Get(items[i].id)
						it.H = stretchedH
						it.DefiniteH = stretchedH
					}
				}
				container := a.Get(id)
				if container.Style != nil && isReplacedElement(it) && !items[i].declared && items[i].grow == 0 && it.Style.Width < 0 &&
					resolveBoxWidth(a, container.Style, containingW) < 0 &&
					(isOutOfFlow(container.Style) || container.Style.Display == style.DisplayInlineFlex || container.Style.Display == style.DisplayInlineGrid) {
					if w, ok := flexStretchTransferW(a, it, containingW, contentW, stretchedH); ok {
						it = a.Get(items[i].id)
						it.W = w
						it.flags |= flagFlexSized
					}
				} else if !isReplacedElement(it) && !items[i].declared && it.Style.Width < 0 && !it.Style.WidthCalc.Set && !isPctLength(it.Style.Width) {
					if ratio := flexRatio(a, it); ratio > 0 {
						w := flexClampContentW(a, it, it.H*ratio, contentW)
						if w != it.W {
							it.W = w
							it.flags |= flagFlexSized
						}
					}
				}
			}
			kind := flexBaselineKind(items[i].align)
			g := firstGroups[l]
			if kind == flexBaselineLast {
				g = lastGroups[l]
			}
			if kind != flexBaselineNone && !autoCrossTop && !autoCrossBottom && g.ascent+g.descent <= cross+0.5 {
				base := it.BorderH()
				if kind == flexBaselineLast {
					if items[i].hasLast {
						base = items[i].lastBase
					}
				} else if items[i].hasBase {
					base = items[i].base
				}
				mStart, mEnd := mTop, mBottom
				if wrapReverse {
					mStart, mEnd = mEnd, mStart
				}
				asc, desc := baselineAscentDescent(base, it.BorderH(), mStart, mEnd, !wrapReverse)
				var dy float32
				if kind == flexBaselineFirst {
					if !wrapReverse {
						dy = lineY[l] + (g.ascent - asc) + mTop - it.Y
					} else {
						dy = lineY[l] + cross - (g.ascent - asc) - it.BorderH() - mBottom - it.Y
					}
				} else if !wrapReverse {
					dy = lineY[l] + cross - (g.descent - desc) - it.BorderH() - mBottom - it.Y
				} else {
					dy = lineY[l] + (g.descent - desc) + mTop - it.Y
				}
				if dy != 0 {
					shiftSubtree(a, items[i].id, 0, dy)
				}
			} else if autoCrossTop || autoCrossBottom {
				if spare := cross - it.BorderH() - mTop - mBottom; spare > 0 {
					topMargin := mTop
					switch {
					case autoCrossTop && autoCrossBottom:
						topMargin += spare / 2
					case autoCrossTop:
						topMargin += spare
					}
					if dy := lineY[l] + topMargin - it.Y; dy != 0 {
						shiftSubtree(a, items[i].id, 0, dy)
					}
				}
			} else if kind == flexBaselineNone {
				if spare := cross - it.BorderH() - mTop - mBottom; spare != 0 {
					var targetY float32
					apply := false
					switch normalizeAxis(align) {
					case "flex-end":
						if !wrapReverse {
							targetY = lineY[l] + mTop + spare
							apply = true
						}
					case "center":
						targetY = lineY[l] + mTop + spare/2
						apply = true
					default:
						if wrapReverse {
							targetY = lineY[l] + mTop + spare
							apply = true
						}
					}
					if apply {
						if dy := targetY - it.Y; dy != 0 {
							shiftSubtree(a, items[i].id, 0, dy)
						}
					}
				}
			}
		}
		if bottom := lineY[l] - contentY + cross; bottom > maxBottom {
			maxBottom = bottom
		}
	}
	justifyMain := normalizeAxis(obj.Style.JustifyContent)
	alignContent := normalizeAxis(obj.Style.AlignContent)
	if lineCount > 1 && !wrapReverse && (alignContent == "space-between" || alignContent == "stretch") {
		last := lineCount - 1
		targetY := contentY + contentH - lineCross[last]
		if dy := targetY - lineY[last]; dy != 0 {
			for i := range items {
				if lineOf[i] == last {
					shiftSubtree(a, items[i].id, 0, dy)
				}
			}
		}
		if alignContent == "stretch" {
			contentBottom := contentY + contentH
			for i := range items {
				if lineOf[i] != last {
					continue
				}
				it := a.Get(items[i].id)
				targetBottom := contentBottom - flexMarginBottom(a, it.Style, contentW)
				if dy := targetBottom - (it.Y + it.H); dy != 0 {
					shiftSubtree(a, items[i].id, 0, dy)
				}
			}
		}
	}
	if alignContent == "" && definiteCross && lineCount > 1 && !wrapReverse && crossRemaining < 1 && crossUsed <= contentH+0.5 {
		last := lineCount - 1
		contentBottom := contentY + contentH
		for i := range items {
			if lineOf[i] != last {
				continue
			}
			it := a.Get(items[i].id)
			if lineCross[last]-it.H >= 1 {
				continue
			}
			targetBottom := contentBottom - flexMarginBottom(a, it.Style, contentW)
			if dy := targetBottom - (it.Y + it.H); dy != 0 {
				shiftSubtree(a, items[i].id, 0, dy)
			}
		}
	}
	for l := 0; l < lineCount; l++ {
		rightmost := -1
		for i := range items {
			if lineOf[i] != l {
				continue
			}
			it := a.Get(items[i].id)
			if rightmost < 0 {
				rightmost = i
				continue
			}
			best := a.Get(items[rightmost].id)
			if it.X+it.W > best.X+best.W {
				rightmost = i
			}
		}
		if rightmost < 0 || justifyMain != "space-between" {
			continue
		}
		it := a.Get(items[rightmost].id)
		targetX := contentX + contentW - flexMarginRight(a, it.Style, contentW)
		if dx := targetX - (it.X + it.BorderW()); dx != 0 {
			shiftSubtree(a, items[rightmost].id, dx, 0)
		}
	}
	return maxBottom
}
