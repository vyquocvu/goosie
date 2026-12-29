package layout

import (
	"sort"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

func layoutFlexColumn(a *Arena, id ObjectID, containingW float32) float32 {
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
	contentH := obj.H
	alignItems := obj.Style.AlignItems
	gap := obj.Style.RowGap

	type item struct {
		id            ObjectID
		basis         float32
		grow          float32
		minAutoMain   float32
		mTop, mBottom float32
		mLeft, mRight float32
		autoTop       bool
		autoBottom    bool
		declared      bool
		crossW        float32
		order         int
		align         string
		baseBS        float32
		baseStat      float32
		anchorRight   bool
		vertBase      bool
		synthVert     bool
		synthHorz     bool
		pctIndefBasis bool
	}
	var items []item
	containerH := definiteH(a, id)
	gap = resolveGapV(a, obj.Style.RowGap, contentH, containerH >= 0)
	mainDefinite := flexDefiniteCross(a, obj, contentH)
	vMargins := float32(0)
	growSum := float32(0)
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
		k.flags &^= flagFlexSized
		s := k.Style
		it := item{
			id:         kid,
			grow:       s.FlexGrow,
			mTop:       flexMarginTop(a, s, contentW),
			mBottom:    flexMarginBottom(a, s, contentW),
			mLeft:      flexMarginLeft(a, s, contentW),
			mRight:     flexMarginRight(a, s, contentW),
			autoTop:    s.MarginTop == style.MarginAuto,
			autoBottom: s.MarginBottom == style.MarginAuto,
			order:      s.Order,
		}
		var declared float32 = -1
		basisContent := strings.EqualFold(strings.TrimSpace(s.FlexBasisRaw), "content")
		switch {
		case s.FlexBasisIntrinsic != style.IntrinsicSizeNone:
		case s.FlexBasis >= 0:
			if !mainDefinite && strings.HasSuffix(strings.TrimSpace(s.FlexBasisRaw), "%") {
				it.pctIndefBasis = true
			} else {
				declared = s.FlexBasis
			}
		case isPctLength(s.FlexBasis):
			if mainDefinite {
				declared = pctLenV(a, s.FlexBasis, containerH)
			} else {
				it.pctIndefBasis = true
			}
		case basisContent:
		case s.Height >= 0:
			declared = s.Height
		case isPctLength(s.Height):
			if mainDefinite {
				declared = pctLenV(a, s.Height, containerH)
			}
		case s.HeightCalc.Set:
			declared = resolveBoxHeight(a, s, containerH)
		}
		if declared >= 0 && s.HeightCalc.Set {
			if maxH := resolveBoxMaxHeight(a, s, containerH); maxH >= 0 && declared > maxH {
				declared = maxH
			}
			if minH := resolveBoxMinHeight(a, s, containerH); minH >= 0 && declared < minH {
				declared = minH
			}
		}
		if declared >= 0 {
			it.basis = declared
			if s.BoxSizing != style.BoxSizingBorderBox {
				ubw := s.UsedBorderWidths()
				it.basis += pctLen(a, s.PaddingTop, contentW) + pctLen(a, s.PaddingBottom, contentW) + ubw[0] + ubw[2]
			}
			it.declared = true
			it.basis = clampFlexMainH(a, k, it.basis, containerH)
		}
		items = append(items, it)
		vMargins += it.mTop + it.mBottom
		growSum += it.grow
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].order < items[j].order })
	n := len(items)
	if n == 0 {
		if flexWritingVertical(obj.Style) && obj.Node != nil && dom.IsContentEditable(obj.Node) && obj.flags&flagFlexSized == 0 && resolveBoxWidth(a, obj.Style, containingW) < 0 {
			if lh, _ := runHeights(a.Metrics, obj.Style.FontSize, obj.Style.FontSlot(), obj.Style.LineHeight); lh > 0 && obj.W > lh {
				obj.W = lh
				clampWidth(a, obj, containingW)
			}
		}
		return 0
	}
	availForItems := contentH - flexMainScrollbarGutter(obj.Style, true) - vMargins - gap*float32(n-1)
	if availForItems < 0 {
		availForItems = 0
	}
	if contentH <= 0 || !mainDefinite {
		availForItems = 0
	}
	for i := range items {
		avail := contentW
		naturalW := float32(-1)
		if w, ok := fitContentCrossW(a, items[i].id, contentX, contentY, contentW, alignItems); ok {
			avail = w
			naturalW = w
		} else if s := a.Get(items[i].id).Style; s != nil && s.Width < 0 && !isPctLength(s.Width) && !s.WidthCalc.Set && !flexWritingVertical(s) {
			if w, ok := probeCrossW(a, items[i].id, contentX, contentY, contentW); ok {
				naturalW = w
			} else if obj := a.Get(items[i].id); !isReplacedElement(obj) && itemMaxContentW(a, items[i].id) == 0 {
				naturalW = obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight
				switch normalizeAxis(flexAlignName(s, alignItems)) {
				case "center", "flex-start", "flex-end":
					avail = naturalW
				}
			}
		}
		it := a.Get(items[i].id)
		it.X = contentX + items[i].mLeft
		it.Y = contentY
		savedHeight := float32(0)
		savedHeightCalc := false
		suppressHeight := false
		if items[i].pctIndefBasis && it.Style != nil {
			savedHeight = it.Style.Height
			savedHeightCalc = it.Style.HeightCalc.Set
			it.Style.Height = -1
			it.Style.HeightCalc.Set = false
			it.DefiniteH = -1
			it.H = 0
			suppressHeight = true
		}
		blockInto(a, items[i].id, avail)
		it = a.Get(items[i].id)
		if !blockifiesChildren(a.Get(items[i].id).Style) {
			inlineInto(a, items[i].id)
			it = a.Get(items[i].id)
		}
		if suppressHeight {
			it.Style.Height = savedHeight
			it.Style.HeightCalc.Set = savedHeightCalc
			items[i].basis = clampFlexMainH(a, it, it.BorderH(), containerH)
			items[i].declared = true
		}
		if flexWritingVertical(it.Style) && it.Style.Width < 0 && !it.Style.WidthCalc.Set && !isPctLength(it.Style.Width) && it.flags&flagFlexSized == 0 {
			align := flexAlignName(it.Style, alignItems)
			if align != "" && align != "stretch" && align != "normal" {
				if desired := verticalMaxContentBlock(a, items[i].id); desired > 0 && desired < it.W {
					it.W = desired
					it = a.Get(items[i].id)
					clearInlineLaidOut(a, items[i].id)
					extra := it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight + items[i].mLeft + items[i].mRight
					blockInto(a, items[i].id, desired+extra)
					it = a.Get(items[i].id)
					if !blockifiesChildren(it.Style) {
						inlineInto(a, items[i].id)
						it = a.Get(items[i].id)
					}
				}
			}
		}
		items[i].crossW = it.W + it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight
		if naturalW >= 0 {
			extra := it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight
			minW := resolveMinWidthFor(a, it, contentW)
			maxW := resolveMaxWidthFor(a, it, contentW)
			if s := it.Style; s != nil && s.BoxSizing != style.BoxSizingBorderBox {
				if minW >= 0 {
					minW += extra
				}
				if maxW >= 0 {
					maxW += extra
				}
			}
			if minW >= 0 && naturalW < minW {
				naturalW = minW
			}
			if maxW >= 0 && naturalW > maxW {
				naturalW = maxW
			}
			items[i].crossW = naturalW
		} else if flexWritingVertical(it.Style) && it.Style.Width < 0 && !it.Style.WidthCalc.Set && !isPctLength(it.Style.Width) && it.flags&flagFlexSized == 0 {
			extra := it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight
			if desired := verticalMaxContentBlock(a, items[i].id); desired > 0 && desired+extra < items[i].crossW {
				items[i].crossW = desired + extra
			}
		}
		if !items[i].declared {
			if s := it.Style; s != nil && s.FlexBasisIntrinsic != style.IntrinsicSizeNone {
				content := it.H
				if flexWritingVertical(s) {
					minSize := inlineMinWidth(a, items[i].id, contentW)
					maxSize := verticalMaxContentBlock(a, items[i].id)
					if maxSize < minSize {
						maxSize = minSize
					}
					switch s.FlexBasisIntrinsic {
					case style.IntrinsicSizeMinContent:
						content = minSize
					case style.IntrinsicSizeMaxContent:
						content = maxSize
					case style.IntrinsicSizeFitContent:
						avail := containerH
						if avail < 0 {
							avail = contentH
						}
						switch {
						case avail < 0 || avail > maxSize:
							content = maxSize
						case avail < minSize:
							content = minSize
						default:
							content = avail
						}
					}
				}
				basisH := content
				if s.BoxSizing != style.BoxSizingBorderBox {
					basisH += it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom
				}
				items[i].basis = clampFlexMainH(a, it, basisH, containerH)
				items[i].declared = true
			}
		}
		heightDeclared := false
		if s := it.Style; s != nil {
			switch {
			case s.Height >= 0:
				heightDeclared = true
			case isPctLength(s.Height):
				heightDeclared = pctLenV(a, s.Height, containerH) >= 0
			case s.HeightCalc.Set:
				heightDeclared = resolveBoxHeight(a, s, containerH) >= 0
			}
		}
		transferredMain := false
		if !items[i].declared && !heightDeclared {
			if ratio := flexRatio(a, it); ratio > 0 {
				if h, _, ok := flexColumnTransferredMainH(a, it, contentW, alignItems); ok {
					extraY := it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom
					items[i].basis = h + extraY
					transferredMain = true
				}
			}
		}
		if it.Style.MinHeightAuto && (isReplacedElement(it) || flexRatio(a, it) > 0) {
			if content, ok := flexColumnReplacedContentH(a, it, contentW, alignItems); ok {
				minMain := content
				if heightDeclared {
					if specified := resolveBoxHeight(a, it.Style, containerH); specified >= 0 {
						if it.Style.BoxSizing == style.BoxSizingBorderBox {
							specified -= it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom
						}
						if specified < minMain {
							minMain = specified
						}
					}
				}
				if minMain < 0 {
					minMain = 0
				}
				items[i].minAutoMain = minMain
			}
		}
		if !heightDeclared && it.Style.MinHeightAuto && !isReplacedElement(it) && !it.Style.ScrollsY() {
			if minMain := it.BorderH(); minMain > items[i].minAutoMain {
				items[i].minAutoMain = minMain
			}
		}
		if it.Style.MinHeightAuto {
			if minMain, ok := inputPercentAutoMinMain(a, it, true); ok {
				extraY := it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom
				if minMain+extraY > items[i].minAutoMain {
					items[i].minAutoMain = minMain + extraY
				}
			}
		}
		if items[i].declared {
			s := it.Style
			if items[i].basis == 0 && items[i].grow > 0 && s != nil && s.Height == -1 && !s.HeightCalc.Set &&
				s.MinHeightAuto && !isReplacedElement(it) && !s.ScrollsY() {
				items[i].minAutoMain = it.BorderH()
			}
			continue
		}
		if !transferredMain {
			items[i].basis = it.BorderH()
			if flexWritingVertical(it.Style) && !heightDeclared {
				if inline := verticalMaxContentInline(a, items[i].id); inline > 0 {
					basis := inline + it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom
					if clamped := clampFlexMainH(a, it, basis, containerH); clamped > items[i].basis {
						items[i].basis = clamped
					}
				}
			}
		}
	}
	for i := range items {
		it := a.Get(items[i].id)
		items[i].align = flexAlignName(it.Style, alignItems)
		if writingSide(it.Style) != 0 {
			if kind := flexBaselineKind(items[i].align); kind != flexBaselineNone {
				off, ok := blockBaselineOffset(a, items[i].id, kind == flexBaselineLast)
				if !ok {
					off = synthesizedBlockBaseline(it.Style, it.BorderW(), kind == flexBaselineLast)
				}
				items[i].baseBS = off
				items[i].vertBase = true
				if bw := it.BorderW(); bw > items[i].crossW {
					items[i].crossW = bw
				}
			}
		} else if flexWritingVertical(obj.Style) {
			if kind := flexBaselineKind(items[i].align); kind != flexBaselineNone {
				items[i].baseBS = it.BorderW() / 2
				items[i].vertBase = true
				items[i].synthVert = true
			}
		} else if kind := flexBaselineKind(items[i].align); kind != flexBaselineNone && !hasInFlowLineBoxes(a, items[i].id) {
			items[i].baseBS = synthesizedBlockBaseline(it.Style, it.BorderW(), kind == flexBaselineLast)
			items[i].vertBase = true
			items[i].synthHorz = true
		}
	}

	totalBasis := float32(0)
	for i := range items {
		totalBasis += items[i].basis
	}
	_ = totalBasis

	wrap := obj.Style.FlexWrap
	balanced := wrap == style.FlexWrapBalance || wrap == style.FlexWrapReverseBalance
	lineOf := make([]int, n)
	lineCount := 1
	effMainH := contentH
	mainConstrained := false
	if !mainDefinite {
		effMainH = 0
	}
	if effMainH <= 0 && n > 0 {
		natural := gap * float32(n-1)
		for i := range items {
			natural += items[i].basis + items[i].mTop + items[i].mBottom
		}
		effMainH = natural
		if maxH := resolveBoxMaxHeight(a, obj.Style, definiteH(a, obj.Parent)); maxH >= 0 && natural > maxH {
			effMainH = maxH
			mainConstrained = true
		}
		if minH := resolveBoxMinHeight(a, obj.Style, definiteH(a, obj.Parent)); minH >= 0 && effMainH < minH {
			effMainH = minH
		}
	}
	breakMainH := effMainH
	if mainDefinite {
		breakMainH -= flexMainScrollbarGutter(obj.Style, true)
	} else if maxH := resolveBoxMaxHeight(a, obj.Style, definiteH(a, obj.Parent)); maxH >= 0 {
		if limit := maxH - flexMainScrollbarGutter(obj.Style, true); breakMainH > limit {
			breakMainH = limit
		}
	}
	if breakMainH < 0 {
		breakMainH = 0
	}
	if wrap != style.FlexNowrap && breakMainH > 0 {
		lineCount = 0
		used := float32(0)
		lineOpen := false
		for i := range items {
			outer := items[i].basis + items[i].mTop + items[i].mBottom
			if balanced && outer < 0 {
				outer = 0
			}
			if lineOpen {
				if used+gap+outer > breakMainH {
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
	}

	if flexWritingVertical(obj.Style) && resolveBoxWidth(a, obj.Style, containingW) < 0 && a.Get(id).flags&flagFlexSized == 0 {
		lineUsed := make([]float32, lineCount)
		for i := range items {
			outer := items[i].crossW + items[i].mLeft + items[i].mRight
			if outer > lineUsed[lineOf[i]] {
				lineUsed[lineOf[i]] = outer
			}
		}
		usedCross := float32(0)
		for l := 0; l < lineCount; l++ {
			usedCross += lineUsed[l]
		}
		if lineCount > 1 {
			usedCross += resolveGap(a, obj.Style.ColumnGap, contentW, false) * float32(lineCount-1)
		}
		if usedCross > 0 && usedCross < contentW {
			contentW = usedCross
			a.Get(id).W = contentW
			clampWidth(a, a.Get(id), containingW)
			contentW = a.Get(id).W
		}
	}

	lineCross := make([]float32, lineCount)
	for l := 0; l < lineCount; l++ {
		for i := range items {
			if lineOf[i] != l {
				continue
			}
			if items[i].crossW > lineCross[l] {
				lineCross[l] = items[i].crossW
			}
		}
	}
	crossGap := resolveGap(a, obj.Style.ColumnGap, contentW, resolveBoxWidth(a, obj.Style, containingW) >= 0)
	crossUsed := float32(0)
	for l := 0; l < lineCount; l++ {
		crossUsed += lineCross[l]
	}
	if lineCount > 1 {
		crossUsed += crossGap * float32(lineCount-1)
	}
	if normalizeAxis(obj.Style.AlignContent) == "" {
		if lineCount == 1 {
			lineCross[0] = contentW
			crossUsed = contentW
		} else if remaining := contentW - crossUsed; remaining > 0 && lineCount > 0 {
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
	crossRemaining := contentW - crossUsed
	if crossRemaining < 0 {
		crossRemaining = 0
	}
	wrapReverse := wrap == style.FlexWrapReverse || wrap == style.FlexWrapReverseBalance
	crossStartLeft := obj.Style.Direction != "rtl"
	if flexWritingVertical(obj.Style) {
		crossStartLeft = writingSide(obj.Style) == 1
	}
	if wrapReverse {
		crossStartLeft = !crossStartLeft
	}
	linesFromRight := !crossStartLeft
	crossLead, crossTrackGap := distributeFlex(alignContentMode(obj.Style.AlignContent, wrapReverse), linesFromRight, crossRemaining, crossGap, lineCount)
	lineX := make([]float32, lineCount)
	x := contentX + crossLead
	for order := 0; order < lineCount; order++ {
		l := order
		if linesFromRight {
			l = lineCount - 1 - order
		}
		lineX[l] = x
		x += lineCross[l] + crossTrackGap
	}
	firstGroups := make([]baselineGroup, lineCount)
	lastGroups := make([]baselineGroup, lineCount)
	vertFirstGroups := make([][2]baselineGroup, lineCount)
	vertLastGroups := make([][2]baselineGroup, lineCount)
	for i := range items {
		kind := flexBaselineKind(items[i].align)
		if kind == flexBaselineNone {
			continue
		}
		if items[i].vertBase {
			it := a.Get(items[i].id)
			bw := items[i].crossW
			if bw <= 0 {
				bw = it.BorderW()
			}
			if items[i].synthHorz {
				baseFromLeft := float32(0)
				if kind == flexBaselineLast {
					baseFromLeft = bw
				}
				ascL := baseFromLeft + items[i].mLeft
				descR := bw - baseFromLeft + items[i].mRight
				anchorRight := (kind == flexBaselineLast) == crossStartLeft
				items[i].anchorRight = anchorRight
				idx := 0
				var asc, desc float32
				if anchorRight {
					idx = 1
					items[i].baseStat = descR
					asc, desc = descR, ascL
				} else {
					items[i].baseStat = ascL
					asc, desc = ascL, descR
				}
				if kind == flexBaselineLast {
					vertLastGroups[lineOf[i]][idx].add(asc, desc)
				} else {
					vertFirstGroups[lineOf[i]][idx].add(asc, desc)
				}
				continue
			}
			bsRight := writingSide(it.Style) == 2
			if items[i].synthVert && verticalBlockReverse(obj.Style) {
				bsRight = true
			}
			baseFromLeft := items[i].baseBS
			if bsRight {
				baseFromLeft = bw - items[i].baseBS
			}
			ascL := baseFromLeft + items[i].mLeft
			descR := bw - baseFromLeft + items[i].mRight
			anchorRight := bsRight != (kind == flexBaselineLast)
			if wrapReverse {
				anchorRight = !anchorRight
			}
			items[i].anchorRight = anchorRight
			idx := 0
			if anchorRight {
				idx = 1
				items[i].baseStat = descR
			} else {
				items[i].baseStat = ascL
			}
			var asc, desc float32
			if anchorRight {
				asc, desc = descR, ascL
			} else {
				asc, desc = ascL, descR
			}
			if kind == flexBaselineLast {
				vertLastGroups[lineOf[i]][idx].add(asc, desc)
			} else {
				vertFirstGroups[lineOf[i]][idx].add(asc, desc)
			}
			continue
		}
		mStart, mEnd := items[i].mLeft, items[i].mRight
		if !crossStartLeft {
			mStart, mEnd = mEnd, mStart
		}
		asc, desc := baselineAscentDescent(0, items[i].crossW, mStart, mEnd, crossStartLeft)
		if kind == flexBaselineLast {
			lastGroups[lineOf[i]].add(asc, desc)
		} else {
			firstGroups[lineOf[i]].add(asc, desc)
		}
	}

	if resolveBoxWidth(a, obj.Style, containingW) < 0 {
		expanded := false
		for l := 0; l < lineCount; l++ {
			for _, g := range []baselineGroup{vertFirstGroups[l][0], vertFirstGroups[l][1], vertLastGroups[l][0], vertLastGroups[l][1]} {
				if g.any && g.ascent+g.descent > lineCross[l] {
					lineCross[l] = g.ascent + g.descent
					expanded = true
				}
			}
		}
		if expanded {
			crossUsed = 0
			for _, h := range lineCross {
				crossUsed += h
			}
			if lineCount > 1 {
				crossUsed += crossGap * float32(lineCount-1)
			}
			if crossUsed > contentW {
				contentW = crossUsed
				if a.Get(id).flags&flagFlexSized == 0 {
					a.Get(id).W = contentW
					clampWidth(a, a.Get(id), containingW)
					contentW = a.Get(id).W
				}
			}
			crossUsed = 0
			for _, h := range lineCross {
				crossUsed += h
			}
			if lineCount > 1 {
				crossUsed += crossGap * float32(lineCount-1)
			}
			crossRemaining = contentW - crossUsed
			if crossRemaining < 0 {
				crossRemaining = 0
			}
			crossLead, crossTrackGap = distributeFlex(alignContentMode(obj.Style.AlignContent, wrapReverse), linesFromRight, crossRemaining, crossGap, lineCount)
			x = contentX + crossLead
			for order := 0; order < lineCount; order++ {
				l := order
				if linesFromRight {
					l = lineCount - 1 - order
				}
				lineX[l] = x
				x += lineCross[l] + crossTrackGap
			}
		}
	}

	mainReverse := obj.Style.FlexDirection == style.FlexColumnReverse
	maxBottom := float32(0)
	for order := 0; order < lineCount; order++ {
		l := order
		if wrapReverse {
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
		if mainReverse {
			for l2, r2 := 0, len(line)-1; l2 < r2; l2, r2 = l2+1, r2-1 {
				line[l2], line[r2] = line[r2], line[l2]
			}
		}
		var lineBasis, lineMargins, lineGrow float32
		for _, i := range line {
			lineBasis += items[i].basis
			lineMargins += items[i].mTop + items[i].mBottom
			lineGrow += items[i].grow
		}
		avail := float32(0)
		if mainDefinite {
			avail = contentH - lineMargins - gap*float32(len(line)-1)
		} else if mainConstrained {
			avail = effMainH - lineMargins - gap*float32(len(line)-1)
		}
		if avail < 0 {
			avail = 0
		}
		free := avail - lineBasis
		if !mainDefinite && !mainConstrained && resolveBoxHeight(a, obj.Style, definiteH(a, obj.Parent)) < 0 {
			free = 0
		}

		if free < 0 {
			frozen := make([]bool, len(items))
			for _, i := range line {
				if items[i].minAutoMain > 0 && items[i].basis <= items[i].minAutoMain {
					frozen[i] = true
				}
			}
			for pass := 0; pass < 3; pass++ {
				var weight, total float32
				for _, i := range line {
					total += items[i].basis
					if !frozen[i] {
						weight += items[i].basis * a.Get(items[i].id).Style.FlexShrink
					}
				}
				free = avail - total
				if free >= 0 || weight <= 0 {
					break
				}
				for _, i := range line {
					if frozen[i] {
						continue
					}
					shrink := a.Get(items[i].id).Style.FlexShrink
					share := free * (items[i].basis * shrink) / weight
					w := items[i].basis + share
					floor := items[i].minAutoMain
					if s := a.Get(items[i].id).Style; s != nil {
						if minH := resolveBoxMinHeight(a, s, containerH); minH >= 0 {
							if s.BoxSizing == style.BoxSizingBorderBox {
								it := a.Get(items[i].id)
								minH -= it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom
							}
							if minH > floor {
								floor = minH
							}
						}
					}
					if w <= floor+0.001 {
						w = max(floor, 0)
						frozen[i] = true
					}
					if w < 0 {
						w = 0
					}
					items[i].basis = w
				}
			}
		} else if free > 0 {
			frozen := make([]bool, len(items))
			for pass := 0; pass < 4 && free > 0.001; pass++ {
				var weight float32
				for _, i := range line {
					if items[i].grow > 0 && !frozen[i] {
						weight += items[i].grow
					}
				}
				if weight <= 0 {
					break
				}
				shareSpace := free
				if weight < 1 {
					shareSpace = free * weight
				}
				var leftover float32
				for _, i := range line {
					if items[i].grow <= 0 || frozen[i] {
						continue
					}
					want := items[i].basis + shareSpace*items[i].grow/weight
					clamped := clampFlexMainH(a, a.Get(items[i].id), want, containerH)
					if clamped < want-0.001 {
						leftover += want - clamped
						items[i].basis = clamped
						frozen[i] = true
					} else {
						items[i].basis = clamped
					}
				}
				free = leftover
			}
		}
		for _, i := range line {
			items[i].basis = max(items[i].basis, items[i].minAutoMain)
			items[i].basis = clampFlexMainH(a, a.Get(items[i].id), items[i].basis, containerH)
		}
		for _, i := range line {
			it := a.Get(items[i].id)
			mainContentH := items[i].basis - it.PaddingTop - it.PaddingBottom - it.BorderTop - it.BorderBottom
			if w, ok := flexReplacedCrossW(a, it, mainContentH, contentW); ok {
				it.W = w
				items[i].crossW = w + it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight
			}
		}
		remaining := avail
		for _, i := range line {
			remaining -= items[i].basis
		}
		if !mainDefinite && !mainConstrained && resolveBoxHeight(a, obj.Style, definiteH(a, obj.Parent)) < 0 {
			remaining = 0
		}
		if remaining > 0 {
			autos := 0
			for _, i := range line {
				if items[i].autoTop {
					autos++
				}
				if items[i].autoBottom {
					autos++
				}
			}
			if autos > 0 {
				share := remaining / float32(autos)
				for _, i := range line {
					if items[i].autoTop {
						items[i].mTop += share
					}
					if items[i].autoBottom {
						items[i].mBottom += share
					}
				}
				remaining = 0
			}
		}
		justifyMode, justifyReverse := obj.Style.JustifyContent, mainReverse
		if flexWritingVertical(obj.Style) {
			justifyMode, justifyReverse = physicalJustify(justifyMode, justifyReverse)
		}
		justifyRemaining := remaining
		if flexFieldsetAutoSized(obj) {
			justifyRemaining = 0
		}
		lead, trackGap := distributeFlex(justifyMode, justifyReverse, justifyRemaining, gap, len(line))

		cursor := contentY + lead
		lineOriginX := lineX[l]
		for _, i := range line {
			it := a.Get(items[i].id)
			stretchReplaced := lineCross[l] == contentW && isReplacedElement(it) && it.Style.Width < 0 && !isPctLength(it.Style.Width) && !(flexWritingVertical(obj.Style) && hasIntrinsicRatio(it))
			if lineCross[l] < contentW || stretchReplaced || (!flexWritingVertical(obj.Style) && !flexWritingVertical(it.Style) && items[i].crossW < lineCross[l]) {
				if flexIsStretch(it.Style, alignItems) && !it.Style.MarginLeftAuto && !it.Style.MarginRightAuto && it.Style.Width < 0 && !isPctLength(it.Style.Width) {
					w := lineCross[l] - it.PaddingLeft - it.PaddingRight - it.BorderLeft - it.BorderRight
					if w < 0 {
						w = 0
					}
					w = flexClampContentW(a, it, w, contentW)
					it.X = lineOriginX + items[i].mLeft
					it.W = w
					it.flags |= flagFlexSized
					clearInlineLaidOut(a, items[i].id)
					blockInto(a, items[i].id, lineCross[l])
					it = a.Get(items[i].id)
					if !blockifiesChildren(a.Get(items[i].id).Style) {
						inlineInto(a, items[i].id)
						it = a.Get(items[i].id)
					}
					if isReplacedElement(it) {
						it.W = w
					}
					if !items[i].declared && !mainConstrained && it.Style.Height < 0 {
						if newH := clampFlexMainH(a, it, it.BorderH(), containerH); newH > items[i].basis {
							items[i].basis = newH
						}
					}
				}
			}
			if items[i].declared && it.Style.Height >= 0 {
				h := items[i].basis - it.PaddingTop - it.PaddingBottom - it.BorderTop - it.BorderBottom
				if h < 0 {
					h = 0
				}
				changed := h != it.H || it.DefiniteH != h
				it.H = h
				it.DefiniteH = h
				it = a.Get(items[i].id)
				if changed {
					_, _, isFC := lookupPass(it.Style)
					if isFC || hasStretchHeightDependency(a, items[i].id) {
						clearInlineLaidOut(a, items[i].id)
						blockIntoSized(a, items[i].id, it.W)
						if !blockifiesChildren(a.Get(items[i].id).Style) {
							inlineInto(a, items[i].id)
						}
						it = a.Get(items[i].id)
					}
				}
			} else if it.Style.Height < 0 {
				h := items[i].basis - it.PaddingTop - it.PaddingBottom - it.BorderTop - it.BorderBottom
				if h < 0 {
					h = 0
				}
				containerDefinite := obj.DefiniteH >= 0 || resolveBoxHeight(a, obj.Style, definiteH(a, obj.Parent)) >= 0
				definiteFlexH := (mainDefinite && containerDefinite) || flexWritingVertical(obj.Style) || flexWritingVertical(it.Style)
				changed := h != it.H || (definiteFlexH && it.DefiniteH != h)
				it.H = h
				if definiteFlexH {
					it.DefiniteH = h
				}
				it = a.Get(items[i].id)
				if changed {
					_, _, isFC := lookupPass(it.Style)
					if isFC || hasStretchHeightDependency(a, items[i].id) {
						clearInlineLaidOut(a, items[i].id)
						blockIntoSized(a, items[i].id, it.W)
						if !blockifiesChildren(a.Get(items[i].id).Style) {
							inlineInto(a, items[i].id)
						}
						it = a.Get(items[i].id)
						if mainConstrained {
							it.H = h
						}
						if definiteFlexH {
							it.DefiniteH = h
						}
					}
				}
			}
			if dy := (cursor + items[i].mTop) - it.Y; dy != 0 {
				shiftSubtree(a, items[i].id, 0, dy)
				it = a.Get(items[i].id)
			}
			kind := flexBaselineKind(items[i].align)
			g := firstGroups[l]
			if kind == flexBaselineLast {
				g = lastGroups[l]
			}
			if kind != flexBaselineNone && items[i].vertBase {
				idx := 0
				if items[i].anchorRight {
					idx = 1
				}
				vg := vertFirstGroups[l][idx]
				if kind == flexBaselineLast {
					vg = vertLastGroups[l][idx]
				}
				if lineCount == 1 || vg.ascent+vg.descent <= lineCross[l]+0.5 {
					var targetX float32
					if items[i].anchorRight {
						targetX = lineOriginX + lineCross[l] - (vg.ascent - items[i].baseStat) - items[i].mRight - it.BorderW()
					} else {
						targetX = lineOriginX + (vg.ascent - items[i].baseStat) + items[i].mLeft
					}
					if dx := targetX - it.X; dx != 0 {
						shiftSubtree(a, items[i].id, dx, 0)
						it = a.Get(items[i].id)
					}
				}
			} else if kind != flexBaselineNone {
				if g.ascent+g.descent <= lineCross[l]+0.5 {
					mStart, mEnd := items[i].mLeft, items[i].mRight
					if !crossStartLeft {
						mStart, mEnd = mEnd, mStart
					}
					asc, desc := baselineAscentDescent(0, it.BorderW(), mStart, mEnd, crossStartLeft)
					var targetX float32
					if kind == flexBaselineFirst {
						if crossStartLeft {
							targetX = lineOriginX + (g.ascent - asc) + items[i].mLeft
						} else {
							targetX = lineOriginX + lineCross[l] - (g.ascent - asc) - items[i].mRight - it.BorderW()
						}
					} else if crossStartLeft {
						targetX = lineOriginX + lineCross[l] - (g.descent - desc) - items[i].mRight - it.BorderW()
					} else {
						targetX = lineOriginX + (g.descent - desc) + items[i].mLeft
					}
					if dx := targetX - it.X; dx != 0 {
						shiftSubtree(a, items[i].id, dx, 0)
						it = a.Get(items[i].id)
					}
				}
			} else {
				targetX := lineOriginX + items[i].mLeft
				switch items[i].align {
				case "self-start", "self-end":
					selfStartRight := crossStartLeft == false
					if !flexWritingVertical(it.Style) {
						selfStartRight = it.Style != nil && it.Style.Direction == "rtl"
					}
					wantRight := selfStartRight != (items[i].align == "self-end")
					if wantRight {
						targetX = lineOriginX + lineCross[l] - it.BorderW() - it.MarginRight
					}
				default:
					switch normalizeAxis(items[i].align) {
					case "center":
						targetX = lineOriginX + (lineCross[l]-items[i].crossW)/2 + it.MarginLeft
					case "flex-end":
						if crossStartLeft {
							targetX = lineOriginX + lineCross[l] - it.BorderW() - it.MarginRight
						}
					default:
						if !crossStartLeft {
							targetX = lineOriginX + lineCross[l] - it.BorderW() - it.MarginRight
						}
					}
				}
				if dx := targetX - it.X; dx != 0 {
					shiftSubtree(a, items[i].id, dx, 0)
					it = a.Get(items[i].id)
				}
			}
			if bottom := (it.Y - contentY) + items[i].mBottom + it.BorderH(); bottom > maxBottom {
				maxBottom = bottom
			}
			cursor = it.Y + it.BorderH() + items[i].mBottom + trackGap
		}
	}
	justifyMain := obj.Style.JustifyContent
	alignContent := normalizeAxis(obj.Style.AlignContent)
	if lineCount > 1 && crossStartLeft && (alignContent == "space-between" || alignContent == "stretch") {
		last := lineCount - 1
		targetX := contentX + contentW - lineCross[last]
		if dx := targetX - lineX[last]; dx != 0 {
			for i := range items {
				if lineOf[i] == last {
					shiftSubtree(a, items[i].id, dx, 0)
				}
			}
		}
		if alignContent == "stretch" {
			contentRight := contentX + contentW
			for i := range items {
				if lineOf[i] != last {
					continue
				}
				it := a.Get(items[i].id)
				targetRight := contentRight - flexMarginRight(a, it.Style, contentW)
				if dx := targetRight - (it.X + it.W); dx != 0 {
					shiftSubtree(a, items[i].id, dx, 0)
				}
			}
		}
	}
	for l := 0; l < lineCount; l++ {
		bottommost := -1
		for i := range items {
			if lineOf[i] != l {
				continue
			}
			it := a.Get(items[i].id)
			if bottommost < 0 {
				bottommost = i
				continue
			}
			best := a.Get(items[bottommost].id)
			if it.Y+it.H > best.Y+best.H {
				bottommost = i
			}
		}
		lineItems := 0
		for i := range items {
			if lineOf[i] == l {
				lineItems++
			}
		}
		if bottommost < 0 || justifyMain != "space-between" || lineItems < 2 || flexFieldsetAutoSized(obj) {
			continue
		}
		it := a.Get(items[bottommost].id)
		targetY := contentY + contentH - flexMarginBottom(a, it.Style, contentW)
		if dy := targetY - (it.Y + it.H); dy != 0 {
			shiftSubtree(a, items[bottommost].id, 0, dy)
		}
	}
	for i := range items {
		it := a.Get(items[i].id)
		if it.Style == nil || (!it.Style.MarginLeftAuto && !it.Style.MarginRightAuto) {
			continue
		}
		boxW := it.W + it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight
		targetX := it.X
		switch {
		case it.Style.MarginLeftAuto && it.Style.MarginRightAuto:
			targetX = contentX + (contentW-boxW)/2
		case it.Style.MarginLeftAuto:
			targetX = contentX + contentW - boxW - items[i].mRight
		}
		if targetX < contentX {
			targetX = contentX
		}
		if dx := targetX - it.X; dx != 0 {
			shiftSubtree(a, items[i].id, dx, 0)
		}
	}
	return maxBottom
}
