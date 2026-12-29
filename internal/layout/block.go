package layout

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/style"
)

func Block(a *Arena, root ObjectID, viewportW, viewportH float32) {
	a.ViewportW = viewportW
	a.ViewportH = viewportH
	flattenDisplayContents(a, root)
	a.inlineFragLines = make(map[ObjectID]map[int]frame.RectF)
	resolveInlineEdges(a, root, viewportW)
	blockInto(a, root, viewportW)
}

func flattenDisplayContents(a *Arena, id ObjectID) {
	obj := a.Get(id)
	kid := obj.FirstKid
	for kid != 0 {
		next := a.Get(kid).NextSibling
		flattenDisplayContents(a, kid)
		k := a.Get(kid)
		if k.Style != nil && k.Style.Display == style.DisplayContents {
			prev := k.PrevSibling
			nextSib := k.NextSibling
			first := k.FirstKid
			last := k.LastKid
			if first != 0 {
				for c := first; c != 0; c = a.Get(c).NextSibling {
					a.Get(c).Parent = id
				}
				if prev != 0 {
					a.Get(prev).NextSibling = first
				} else {
					obj.FirstKid = first
				}
				a.Get(first).PrevSibling = prev
				a.Get(last).NextSibling = nextSib
				if nextSib != 0 {
					a.Get(nextSib).PrevSibling = last
				} else {
					obj.LastKid = last
				}
			} else {
				if prev != 0 {
					a.Get(prev).NextSibling = nextSib
				} else {
					obj.FirstKid = nextSib
				}
				if nextSib != 0 {
					a.Get(nextSib).PrevSibling = prev
				} else {
					obj.LastKid = prev
				}
			}
			k.FirstKid = 0
			k.LastKid = 0
			k.NextSibling = 0
			k.PrevSibling = 0
			k.W = 0
			k.H = 0
		}
		kid = next
	}
}

func definiteH(a *Arena, id ObjectID) float32 {
	if id == 0 || id == rootID {
		if a.ViewportH > 0 {
			return a.ViewportH
		}
		return -1
	}
	obj := a.Get(id)
	for obj != nil && obj.Parent != 0 && obj.DefiniteH < 0 && obj.Style != nil {
		if !obj.Style.Display.IsInlineContainer() && (obj.flags&flagAnonymous == 0 || obj.Style.Display != style.DisplayBlock) {
			break
		}
		obj = a.Get(obj.Parent)
	}
	if obj == nil {
		return -1
	}
	if flexContentBasisIndefiniteH(a, obj) {
		return -1
	}
	if obj.DefiniteH >= 0 {
		return obj.DefiniteH
	}
	s := obj.Style
	if s == nil {
		return -1
	}
	h := s.Height
	switch {
	case h >= 0:
	case isPctLength(h):
		ph := definiteH(a, obj.Parent)
		if ph < 0 {
			return -1
		}
		h = resolvePct(h, ph)
	default:
		return -1
	}
	if s.BoxSizing == style.BoxSizingBorderBox {
		h -= obj.PaddingTop + obj.PaddingBottom + obj.BorderTop + obj.BorderBottom
	}
	if h < 0 {
		h = 0
	}
	return h
}

func hasSizeContainment(s *style.ComputedStyle) bool {
	if s == nil {
		return false
	}
	for _, field := range strings.Fields(strings.ToLower(s.Contain)) {
		if field == "strict" || field == "size" {
			return true
		}
	}
	return false
}

func inputPercentAutoMinMain(a *Arena, it *Object, axisHeight bool) (float32, bool) {
	if it == nil || it.Style == nil || it.Node == nil || it.Node.Data != "input" {
		return 0, false
	}
	s := it.Style
	hasPct := false
	fixed := float32(0)
	if axisHeight {
		hasPct = isPctLength(s.Height) || (s.HeightCalc.Set && s.HeightCalc.FuncHasPercent())
		if s.HeightCalc.Set {
			if v, ok := s.HeightCalc.Resolve(0, a.ViewportW, a.ViewportH); ok {
				fixed = v
			}
		}
	} else {
		hasPct = isPctLength(s.Width) || (s.WidthCalc.Set && s.WidthCalc.FuncHasPercent())
		if s.WidthCalc.Set {
			if v, ok := s.WidthCalc.Resolve(0, a.ViewportW, a.ViewportH); ok {
				fixed = v
			}
		}
	}
	if !hasPct {
		return 0, false
	}
	if fixed < 0 {
		fixed = 0
	}
	content := float32(0)
	switch strings.ToLower(it.Node.GetAttribute("type")) {
	case "button", "submit", "reset":
		text := it.Node.GetAttribute("value")
		if text == "" {
			switch strings.ToLower(it.Node.GetAttribute("type")) {
			case "submit":
				text = "Submit"
			case "reset":
				text = "Reset"
			}
		}
		content = estimateTextWidth(a, s, text)
	}
	if content > fixed {
		return content, true
	}
	return fixed, true
}

func blockInto(a *Arena, id ObjectID, containingW float32) float32 {
	return blockIntoInner(a, id, containingW, true)
}

func blockIntoSized(a *Arena, id ObjectID, containingW float32) float32 {
	return blockIntoInner(a, id, containingW, false)
}

func blockIntoInner(a *Arena, id ObjectID, containingW float32, resolve bool) float32 {
	obj, parentH, childH, replacedH, contentX, contentY, contentW, ret, done := blockIntoPrepare(a, id, containingW, resolve)
	if done {
		return ret
	}
	obj.rowLines = 0
	st := &blockRowState{
		a: a, id: id, obj: obj,
		contentX: contentX, contentY: contentY, contentW: contentW, childH: childH,
		prevBottomMargin: marginSet{}, firstChild: true,
		rowNowrap: noWrapStyle(obj.Style), hasInlineRuns: flowsInlineContent(a, obj),
		fieldsetLegend: fieldsetLegendFor(a, obj),
	}
	st.floatTop, st.lineBandTop, st.floatBottomL, st.floatBottomR = takeFloatSeeds(obj)
	var prevBottomMargin marginSet
	handled, y, verticalBlock := trySpecialBlockFlow(a, id, obj, containingW, childH, contentX, contentY, contentW)
	var floatBottomL, floatBottomR, floatTop, lineBandTop float32
	if !handled {
		a.PassCounts[FCBlockFlow]++
		st.runChildLoop()
		y = st.y
		prevBottomMargin = st.prevBottomMargin
		floatBottomL = st.floatBottomL
		floatBottomR = st.floatBottomR
		floatTop = st.floatTop
		lineBandTop = st.lineBandTop
	}
	obj = a.Get(id)
	obj.floatBottomL = floatBottomL
	obj.floatBottomR = floatBottomR
	obj.floatTop = floatTop
	obj.lineBandTop = lineBandTop
	obj.lineBandHas = lineBandTop >= 0
	if verticalBlock {
		clampHeight(a, obj, parentH)
		return obj.BorderH() + obj.MarginTop + obj.MarginBottom
	}
	if !collapsesThroughBottom(a, obj) {
		y += prevBottomMargin.value()
	}
	if obj.Style != nil && definiteH(a, id) < 0 {
		if obj.Style.AspectRatio > 0 && obj.W > 0 {
			obj.H = obj.W / obj.Style.AspectRatio
			obj.DefiniteH = obj.H
		} else {
			obj.H = y
		}
		if replacedH > obj.H {
			obj.H = replacedH
		}
		if obj.H == 0 && obj.Node != nil && obj.Node.Text() &&
			strings.TrimSpace(obj.TextContent()) != "" && !isTableStructure(obj.Style) {
			lineH, _ := runHeights(a.Metrics, obj.Style.FontSize, obj.Style.FontSlot(), obj.Style.LineHeight)
			obj.H = lineH
		}
	}
	if obj.Style == nil {
		return obj.BorderH()
	}
	clampHeight(a, obj, parentH)
	return obj.BorderH() + obj.MarginTop + obj.MarginBottom
}

func blockIntoPrepare(a *Arena, id ObjectID, containingW float32, resolve bool) (obj *Object, parentH, childH, replacedH, contentX, contentY, contentW, ret float32, done bool) {
	obj = a.Get(id)
	parentH = definiteH(a, obj.Parent)
	childH = parentH
	if obj.Style != nil {
		if resolve {
			resolveBoxSizes(a, obj, containingW, parentH)
		}
		childH = definiteH(a, id)
		if obj.Style.Display == style.DisplayNone {
			obj.W = 0
			obj.H = 0
			ret = 0
			done = true
			return
		}
		if obj.Style.Display == style.DisplayTableColumn || obj.Style.Display == style.DisplayTableColumnGroup {
			ret = 0
			done = true
			return
		}
		if hasSizeContainment(obj.Style) {
			if resolveBoxHeight(a, obj.Style, parentH) < 0 {
				obj.H = 0
			}
			if resolveBoxWidth(a, obj.Style, containingW) < 0 && obj.Style.WidthIntrinsic == style.IntrinsicSizeNone {
				obj.W = 0
			}
			ret = obj.H
			done = true
			return
		}
		if w, h, ok := replacedSize(a, obj, containingW); ok {
			if obj.flags&flagFlexSized == 0 && resolveBoxWidth(a, obj.Style, containingW) < 0 {
				if h > 0 && w > 0 && obj.H > 0 && replacedTransfersWidth(obj) {
					w = obj.H * w / h
				}
				obj.W = w
				clampWidth(a, obj, containingW)
			}
			replacedH = h
		}
	}
	a.MeasurePctSet = false
	a.MeasurePctW = 0
	a.MeasurePctH = -1
	contentX = obj.X + obj.BorderLeft + obj.PaddingLeft
	contentY = obj.Y + obj.BorderTop + obj.PaddingTop
	contentW = obj.W
	if contentW <= 0 && resolveBoxWidth(a, obj.Style, containingW) < 0 {
		contentW = containingW - obj.BorderLeft - obj.PaddingLeft - obj.PaddingRight - obj.BorderRight
	}
	if contentW < 0 {
		contentW = 0
	}
	if blockifiesChildren(obj.Style) {
		wrapTextRuns(a, id)
	} else if !isTableStructure(obj.Style) || obj.Style.Display == style.DisplayTableCell {
		wrapInlineRuns(a, id)
	}
	wrapStrayTableBoxes(a, id)
	obj = a.Get(id)
	return
}

func fieldsetLegendFor(a *Arena, obj *Object) ObjectID {
	var fieldsetLegend ObjectID
	if obj.Node != nil && obj.Node.Data == "fieldset" {
		for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone {
				continue
			}
			if k.Node != nil && k.Node.Data == "legend" {
				fieldsetLegend = kid
				break
			}
		}
	}
	return fieldsetLegend
}

func takeFloatSeeds(obj *Object) (floatTop, lineBandTop, floatBottomL, floatBottomR float32) {
	floatTop = -1
	lineBandTop = -1
	if obj.floatSeedHas {
		floatTop = obj.floatSeedTop
	}
	obj.floatSeedHas = false
	floatBottomL, floatBottomR = obj.floatSeedL, obj.floatSeedR
	obj.floatSeedL, obj.floatSeedR = 0, 0
	return floatTop, lineBandTop, floatBottomL, floatBottomR
}

func trySpecialBlockFlow(a *Arena, id ObjectID, obj *Object, containingW, childH, contentX, contentY, contentW float32) (handled bool, y float32, verticalBlock bool) {
	if ContentVisibilitySkipped(a, obj) {
		handled = true
		if obj.Style.Width < 0 && obj.Style.ContainIntrinsicWidth > 0 {
			obj.W = obj.Style.ContainIntrinsicWidth
		}
		if obj.Style.Height < 0 && obj.Style.ContainIntrinsicHeight > 0 {
			obj.H = obj.Style.ContainIntrinsicHeight
			y = obj.H
		}
	} else if pass, kind, ok := lookupPass(obj.Style); ok {
		handled = true
		a.PassCounts[kind]++
		y = pass(a, id, containingW)
	} else if cards := multicolCards(a, obj, childH); len(cards) > 0 {
		handled = true
		a.PassCounts[FCBlockFlow]++
		y = layoutMulticolCards(a, id, cards, contentX, contentY, contentW)
	} else if verticalBlockEligible(a, id, obj) {
		handled = true
		a.PassCounts[FCBlockFlow]++
		y = layoutVerticalBlockFlow(a, id, containingW, childH)
		verticalBlock = true
	}
	return
}

type blockRowState struct {
	a                *Arena
	id               ObjectID
	obj              *Object
	contentX         float32
	contentY         float32
	contentW         float32
	childH           float32
	y                float32
	prevBottomMargin marginSet
	firstChild       bool
	rowTop           float32
	rowCursor        float32
	rowActive        bool
	rowNowrap        bool
	sm               strutMetrics
	hasInlineRuns    bool
	floatLead        float32
	floatTrail       float32
	floatBottom      float32
	floatTop         float32
	lineBandTop      float32
	floatBottomL     float32
	floatBottomR     float32
	fieldsetLegend   ObjectID
	rowKids          []ObjectID
}

func (s *blockRowState) closeRow() {
	if !s.rowActive {
		return
	}
	if len(s.rowKids) > 0 {
		s.a.Get(s.id).rowLines++
	}
	st := s.a.Get(s.id).Style
	if st != nil && (st.TextAlign == style.TextAlignCenter || st.TextAlign == style.TextAlignRight) {
		spare := s.contentW - s.rowCursor
		if spare > 0 {
			extra := float32(0)
			if st.TextAlign == style.TextAlignCenter {
				extra = spare / 2
			} else {
				extra = spare
			}
			for _, rk := range s.rowKids {
				shiftSubtree(s.a, rk, extra, 0)
			}
		}
	}
	boxes := make([]runDemand, len(s.rowKids))
	for i, rk := range s.rowKids {
		boxes[i] = atomicDemand(boxOfAtomic(s.a, rk, s.sm), s.sm)
	}
	fr := lineExtent(s.sm, boxes, s.a.lineUsesStrut(boxes))
	for i, rk := range s.rowKids {
		if d := fr.atomicTop(boxes[i].box); d != 0 {
			shiftSubtree(s.a, rk, 0, d)
		}
	}
	s.rowKids = s.rowKids[:0]
	if bottom := s.rowTop + fr.height; bottom > s.y {
		s.y = bottom
	}
	if s.rowTop > s.lineBandTop {
		s.lineBandTop = s.rowTop
	}
	s.rowActive = false
	s.rowTop = 0
	s.rowCursor = 0
}

func (s *blockRowState) runChildLoop() {
	for kid := s.obj.FirstKid; kid != 0; kid = s.a.Get(kid).NextSibling {
		k := s.a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone {
			continue
		}
		if isBlock(k) || holdsBlockContent(s.a, kid) {
			if isOutOfFlow(k.Style) {
				s.placeOutOfFlowChild(k, kid)
				continue
			}
			if skipsDetailsContent(s.obj, k) {
				s.placeDetailsSkippedChild(k, kid)
				continue
			}
			if k.Style.Float != style.FloatNone {
				s.placeFloatChild(k, kid)
				continue
			}
			if atomicInlineLevel(k.Style) {
				s.placeAtomicInlineChild(k, kid)
				continue
			}
			if kid == s.fieldsetLegend {
				s.placeFieldsetLegendChild(k, kid)
				continue
			}
			s.placeBlockChild(k, kid)
		}
	}
	s.closeRow()
	if s.floatBottom > s.y && startsNewFC(s.a, s.a.Get(s.id)) {
		s.y = s.floatBottom
	}
}

func (s *blockRowState) placeFloatChild(k *Object, kid ObjectID) {
	s.closeRow()
	resolveBoxSizes(s.a, k, s.contentW, s.childH)
	k = s.a.Get(kid)
	if k.Style.MarginLeftAuto {
		k.MarginLeft = 0
	}
	if k.Style.MarginRightAuto {
		k.MarginRight = 0
	}
	extra := k.PaddingLeft + k.PaddingRight + k.BorderLeft + k.BorderRight
	if resolveBoxWidth(s.a, k.Style, s.contentW) < 0 {
		blockInto(s.a, kid, s.contentW)
		k = s.a.Get(kid)
		if k.W <= 0 {
			k.W = maxFlexMeasureWidth - k.PaddingLeft - k.PaddingRight - k.BorderLeft - k.BorderRight
			if k.W < 0 {
				k.W = 0
			}
			k = s.a.Get(kid)
		}
		if !blockifiesChildren(s.a.Get(kid).Style) {
			clearInlineLaidOut(s.a, kid)
			inlineInto(s.a, kid)
		}
		k = s.a.Get(kid)
		var w float32
		hasExtent := false
		if sx, right, ok := inlineExtent(s.a, kid); ok {
			w = right - sx
			if w < 0 {
				w = 0
			}
			hasExtent = true
		} else if mw := itemMaxContentW(s.a, kid); mw > 0 {
			w = mw
			hasExtent = true
		}
		if hasExtent && k.Style != nil && !flexWritingVertical(k.Style) &&
			k.Style.WidthIntrinsic == style.IntrinsicSizeNone &&
			(k.Style.Display == style.DisplayFlex || k.Style.Display == style.DisplayInlineFlex) &&
			!flexMainIsColumn(k.Style) {
			avail := s.contentW - k.MarginLeft - k.MarginRight - extra
			if avail < 0 {
				avail = 0
			}
			if w > avail {
				w = avail
				if minW := inlineMinWidth(s.a, kid, s.contentW); w < minW {
					w = minW
				}
			}
		}
		clearInlineLaidOut(s.a, kid)
		if ps := k.Style; ps != nil && (ps.Display == style.DisplayTable || ps.Display == style.DisplayInlineTable) {
			w = k.W
			hasExtent = true
		}
		if hasExtent {
			k.W = w
			k = s.a.Get(kid)
			clampWidth(s.a, k, s.contentW)
			k = s.a.Get(kid)
		}
	}
	boxW := k.W + extra
	if boxW > s.contentW {
		boxW = s.contentW
	}
	outer := k.MarginLeft + boxW + k.MarginRight
	floatY := s.y
	if s.lineBandTop >= 0 {
		floatY = s.lineBandTop
	}
	if f := clearanceFloor(k.Style, s.floatBottomL, s.floatBottomR); f > floatY {
		floatY = f
		if f >= s.floatBottomL {
			s.floatLead = 0
		}
		if f >= s.floatBottomR {
			s.floatTrail = 0
		}
	}
	if s.floatLead+outer+s.floatTrail > s.contentW {
		if s.floatBottom > floatY {
			floatY = s.floatBottom
		}
		s.floatLead, s.floatTrail = 0, 0
	}
	if s.floatTop > floatY {
		floatY = s.floatTop
	}
	if floatY > s.floatTop {
		s.floatTop = floatY
	}
	if k.Style.Float == style.FloatLeft {
		k.X = s.contentX + s.floatLead + k.MarginLeft
		s.floatLead += outer
	} else {
		k.X = s.contentX + s.contentW - s.floatTrail - k.MarginRight - boxW
		s.floatTrail += outer
	}
	k.Y = s.contentY + floatY + k.MarginTop
	floatX, floatYPos := k.X, k.Y
	blockIntoSized(s.a, kid, boxW)
	if !blockifiesChildren(s.a.Get(kid).Style) {
		inlineInto(s.a, kid)
	}
	placed := s.a.Get(kid)
	if placed.X != floatX || placed.Y != floatYPos {
		shiftSubtree(s.a, kid, floatX-placed.X, floatYPos-placed.Y)
		placed = s.a.Get(kid)
	}
	usedBoxW := placed.W + placed.PaddingLeft + placed.PaddingRight + placed.BorderLeft + placed.BorderRight
	if usedBoxW > boxW {
		grown := usedBoxW - boxW
		if placed.Style.Float == style.FloatRight {
			shiftSubtree(s.a, kid, -grown, 0)
			s.floatTrail += grown
		} else {
			s.floatLead += grown
		}
		placed = s.a.Get(kid)
	} else if usedBoxW < boxW && placed.Style.Float == style.FloatRight {
		shrunk := boxW - usedBoxW
		shiftSubtree(s.a, kid, shrunk, 0)
		s.floatTrail -= shrunk
		placed = s.a.Get(kid)
	}
	bottom := floatY + placed.MarginTop + placed.BorderH() + placed.MarginBottom
	if bottom > s.floatBottom {
		s.floatBottom = bottom
	}
	if placed.Style != nil {
		switch placed.Style.Float {
		case style.FloatLeft:
			if bottom > s.floatBottomL {
				s.floatBottomL = bottom
			}
		case style.FloatRight:
			if bottom > s.floatBottomR {
				s.floatBottomR = bottom
			}
		}
	}
}

func (s *blockRowState) placeAtomicInlineChild(k *Object, kid ObjectID) {
	if s.hasInlineRuns {
		s.closeRow()
		return
	}
	resolveBoxSizes(s.a, k, s.contentW, s.childH)
	k = s.a.Get(kid)
	extra := k.PaddingLeft + k.PaddingRight + k.BorderLeft + k.BorderRight
	intrinsicControl := isIntrinsicSizedControl(k.Node)
	if intrinsicControl {
		if w, h, ok := replacedSize(s.a, k, s.contentW); ok {
			if resolveBoxWidth(s.a, k.Style, s.contentW) < 0 {
				k.W = w
			}
			if resolveBoxHeight(s.a, k.Style, s.childH) < 0 {
				k.H = h
			}
		}
	}
	shrink := resolveBoxWidth(s.a, k.Style, s.contentW) < 0 && !intrinsicControl
	var srcX, measureX, measureY, contentExtent float32
	measured, shrank := false, false
	if shrink {
		measureX, measureY = k.X, k.Y
		blockInto(s.a, kid, s.contentW)
		inlineInto(s.a, kid)
		k = s.a.Get(kid)
		if k.Style != nil && k.Style.AspectRatio > 0 && k.H > 0 {
			k.W = k.H * k.Style.AspectRatio
			clampWidth(s.a, k, s.contentW)
			k = s.a.Get(kid)
		} else if sx, right, ok := inlineExtent(s.a, kid); ok {
			contentExtent = right - sx
			if contentExtent < 0 {
				contentExtent = 0
			}
			srcX, measured = sx, true
			k.W = contentExtent
			k = s.a.Get(kid)
			clampWidth(s.a, k, s.contentW)
			k = s.a.Get(kid)
		} else if w := blockMaxContentW(s.a, kid); w > 0 {
			k = s.a.Get(kid)
			if k.Style != nil && k.Style.Display == style.DisplayInlineTable {
				if avail := s.contentW - k.MarginLeft - k.MarginRight - extra; avail >= 0 && w > avail {
					w = avail
				}
			}
			k.W = w
			clampWidth(s.a, k, s.contentW)
			k = s.a.Get(kid)
			clearInlineLaidOut(s.a, kid)
			shrank = true
		}
	}
	boxW := k.W + extra
	if !s.rowNowrap && s.rowActive && s.rowCursor+k.MarginLeft+boxW+k.MarginRight > s.contentW {
		s.closeRow()
	}
	if !s.rowActive {
		s.rowActive = true
		s.rowTop = s.y
		if st := s.a.Get(s.id).Style; st != nil {
			asc, desc, strutLine := fontHeights(s.a.Metrics, st.FontSize, st.FontSlot(), st.LineHeight)
			s.sm = ofStrut(asc, desc, strutLine,
				faceXHeight(s.a.Metrics, st.FontSize, st.FontSlot()), st.FontSize)
		}
	}
	k.X = s.contentX + s.rowCursor + k.MarginLeft
	k.Y = s.contentY + s.rowTop + k.MarginTop
	k.flags |= flagRowPlaced
	s.rowKids = append(s.rowKids, kid)
	if measured {
		shiftInlineContent(s.a, kid, k.X+k.BorderLeft+k.PaddingLeft-srcX, k.Y-measureY)
		for c := s.a.Get(kid).FirstKid; c != 0; c = s.a.Get(c).NextSibling {
			if isBlock(s.a.Get(c)) {
				shiftSubtree(s.a, c, k.X-measureX, k.Y-measureY)
			}
		}
		k = s.a.Get(kid)
	} else {
		own := s.contentW
		if shrank {
			own = boxW + k.MarginLeft + k.MarginRight
		}
		blockInto(s.a, kid, own)
		inlineInto(s.a, kid)
		k = s.a.Get(kid)
	}
	s.rowCursor += k.MarginLeft + boxW + k.MarginRight
}

func (s *blockRowState) placeFieldsetLegendChild(k *Object, kid ObjectID) {
	s.closeRow()
	resolveBoxSizes(s.a, k, s.contentW, s.childH)
	avail := s.contentW - k.MarginLeft - k.MarginRight - k.PaddingLeft - k.PaddingRight - k.BorderLeft - k.BorderRight
	if avail < 0 {
		avail = 0
	}
	minW, maxW := measureInlineContent(s.a, kid)
	w := maxW
	if w < minW {
		w = minW
	}
	if w > avail {
		w = avail
	}
	host := s.a.Get(s.id)
	k = s.a.Get(kid)
	k.W = w
	k.X = s.contentX + k.MarginLeft
	k.Y = host.Y
	blockIntoSized(s.a, kid, s.contentW)
	if !blockifiesChildren(s.a.Get(kid).Style) {
		inlineInto(s.a, kid)
	}
	k = s.a.Get(kid)
	advance := (k.Y - s.contentY) + k.BorderH() + host.PaddingTop
	shifted := false
	for prior := s.a.Get(s.id).FirstKid; prior != 0 && prior != kid; prior = s.a.Get(prior).NextSibling {
		pk := s.a.Get(prior)
		if pk.Style == nil || pk.Style.Display == style.DisplayNone || isOutOfFlow(pk.Style) || pk.Style.Float != style.FloatNone {
			continue
		}
		if !isBlock(pk) && !holdsBlockContent(s.a, prior) && !atomicInlineLevel(pk.Style) {
			continue
		}
		shiftSubtree(s.a, prior, 0, advance)
		shifted = true
	}
	if shifted {
		s.y += advance
	} else {
		s.y = advance
	}
	s.prevBottomMargin = carryBottom(s.a, kid)
	s.firstChild = false
}

func (s *blockRowState) placeBlockChild(k *Object, kid ObjectID) {
	s.closeRow()
	resolveBoxSizes(s.a, k, s.contentW, s.childH)
	if !isFlowBlock(k) {
		k.W = s.contentW - k.MarginLeft - k.MarginRight - k.PaddingLeft - k.PaddingRight - k.BorderLeft - k.BorderRight
		if k.W < 0 {
			k.W = 0
		}
	}

	var topMargin marginSet
	if s.firstChild {
		s.firstChild = false
		if collapsesThroughTop(s.a, s.obj) && !isOutOfFlow(k.Style) {
			topMargin = marginSet{}
		} else {
			topMargin = carryTop(s.a, kid)
		}
	} else {
		topMargin = combineMargins(s.prevBottomMargin, carryTop(s.a, kid))
	}
	if f := clearanceFloor(k.Style, s.floatBottomL, s.floatBottomR); f > 0 && s.y+topMargin.value() < f {
		s.y = f - topMargin.value()
	}
	blockifiedInline := k.Style.Display.IsInlineContainer() && holdsBlockContent(s.a, kid)
	lead := float32(0)
	avail := s.contentW
	if startsNewFC(s.a, k) && !blockifiedInline && !isFlowFloat(k.Style) && !isOutOfFlow(k.Style) {
		intrBuf := borrowFloatIntrusions()
		intrs := collectFloatIntrusionsInto(s.a, s.id, *intrBuf)
		*intrBuf = intrs
		if len(intrs) > 0 {
			bc := breakCtx{contentW: s.contentW, x0: s.contentX, in: intrs}
			h := k.BorderH()
			if h <= 0 {
				h = 1
			}
			top := s.contentY + s.y + topMargin.value()
			if l, av := bc.spanAt(top, h); av > 0 && (l > 0 || av < s.contentW) {
				lead, avail = l, av
			}
			if resolveBoxWidth(s.a, k.Style, s.contentW) >= 0 {
				outer := k.MarginLeft + k.MarginRight + k.W + k.PaddingLeft + k.PaddingRight + k.BorderLeft + k.BorderRight
				for outer > avail+0.5 {
					bottom := float32(0)
					for _, f := range intrs {
						if f.y1 > top && f.y0 < top+h && (bottom == 0 || f.y1 < bottom) {
							bottom = f.y1
						}
					}
					if bottom <= top {
						break
					}
					s.y = bottom - s.contentY - topMargin.value()
					top = bottom
					l, av := bc.spanAt(top, h)
					lead, avail = l, av
				}
			}
		}
		releaseFloatIntrusions(intrBuf)
	}
	k.X = s.contentX + lead + k.MarginLeft + centerBlockChildLead(s.obj, k, avail)
	k.Y = s.contentY + s.y + topMargin.value()
	if !startsNewFC(s.a, k) || blockifiedInline {
		childTop := k.Y + k.BorderTop + k.PaddingTop - s.contentY
		k.floatSeedL = s.floatBottomL - childTop
		if k.floatSeedL < 0 {
			k.floatSeedL = 0
		}
		k.floatSeedR = s.floatBottomR - childTop
		if k.floatSeedR < 0 {
			k.floatSeedR = 0
		}
		if s.floatTop >= 0 {
			k.floatSeedHas = true
			k.floatSeedTop = s.floatTop - childTop
			if k.floatSeedTop < 0 {
				k.floatSeedTop = 0
			}
		}
	}
	blockInto(s.a, kid, avail)
	if !blockifiesChildren(s.a.Get(kid).Style) {
		inlineInto(s.a, kid)
	}
	k = s.a.Get(kid)
	if s.obj.Style != nil && s.obj.Style.Display == style.DisplayInline && !flexWritingVertical(s.obj.Style) {
		shareIBSplitFirstChunk(s.a, s.obj, kid, topMargin.value())
		k = s.a.Get(kid)
	}
	if k.flags&flagAnonymous != 0 {
		if k.lineBandHas {
			anonTop := k.Y + k.BorderTop + k.PaddingTop - s.contentY
			if top := anonTop + k.lineBandTop; top > s.lineBandTop {
				s.lineBandTop = top
			}
		}
	} else {
		s.lineBandTop = -1
	}
	if !startsNewFC(s.a, k) || blockifiedInline {
		childTop := k.Y + k.BorderTop + k.PaddingTop - s.contentY
		if b := childTop + k.floatBottomL; b > s.floatBottomL {
			s.floatBottomL = b
		}
		if b := childTop + k.floatBottomR; b > s.floatBottomR {
			s.floatBottomR = b
		}
		if k.floatTop >= 0 {
			if b := childTop + k.floatTop; s.floatTop < 0 || b > s.floatTop {
				s.floatTop = b
			}
		}
	}
	if selfCollapsingBox(s.a, kid) {
		s.prevBottomMargin = topMargin
	} else {
		s.y = (k.Y - s.contentY) + k.BorderH()
		s.prevBottomMargin = carryBottom(s.a, kid)
	}
}

func (s *blockRowState) placeOutOfFlowChild(k *Object, kid ObjectID) {
	resolveBoxSizes(s.a, k, s.contentW, s.childH)
	k = s.a.Get(kid)
	k.StaticX = s.contentX + k.MarginLeft
	k.StaticY = s.contentY + s.y + s.prevBottomMargin.value() + k.MarginTop
	k.flags |= flagOutOfFlow
}

func (s *blockRowState) placeDetailsSkippedChild(k *Object, kid ObjectID) {
	resolveBoxSizes(s.a, k, s.contentW, s.childH)
	k = s.a.Get(kid)
	k.X = s.contentX
	k.Y = s.contentY + s.y
	blockInto(s.a, kid, s.contentW)
	if !blockifiesChildren(s.a.Get(kid).Style) {
		inlineInto(s.a, kid)
	}
}
