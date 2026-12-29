package layout

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/style"
)

func marginPctLen(a *Arena, val, base float32) float32 {
	if val < -9000 {
		b := pctBase(a, base)
		if b < 0 {
			return 0
		}
		return resolvePct(val, b)
	}
	return val
}

type savedBoxPos struct {
	id     ObjectID
	x, y   float32
	sx, sy float32
}

func saveSubtreePositions(a *Arena, id ObjectID) []savedBoxPos {
	var saved []savedBoxPos
	var walk func(ObjectID)
	walk = func(cur ObjectID) {
		obj := a.Get(cur)
		if obj == nil {
			return
		}
		saved = append(saved, savedBoxPos{id: cur, x: obj.X, y: obj.Y, sx: obj.StaticX, sy: obj.StaticY})
		for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			walk(kid)
		}
	}
	walk(id)
	return saved
}

func restoreSubtreePositions(a *Arena, saved []savedBoxPos) {
	for _, s := range saved {
		obj := a.Get(s.id)
		if obj == nil {
			continue
		}
		obj.X, obj.Y = s.x, s.y
		obj.StaticX, obj.StaticY = s.sx, s.sy
	}
}

func probeCrossW(a *Arena, id ObjectID, contentX, contentY, avail float32) (float32, bool) {
	state := setPctBase(a, -1, -1)
	defer restorePctBase(a, state)
	saved := saveSubtreePositions(a, id)
	defer restoreSubtreePositions(a, saved)
	it := a.Get(id)
	it.X, it.Y = contentX, contentY
	blockInto(a, id, maxFlexMeasureWidth)
	it = a.Get(id)
	if it.W <= 0 {
		it.W = maxFlexMeasureWidth - it.PaddingLeft - it.PaddingRight - it.BorderLeft - it.BorderRight
		it = a.Get(id)
	}
	if !blockifiesChildren(it.Style) {
		clearInlineLaidOut(a, id)
		inlineInto(a, id)
		it = a.Get(id)
	}
	boxW := it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight
	contentWidth := float32(-1)
	if srcX, right, ok := inlineExtent(a, id); ok {
		contentWidth = right - srcX
	}
	if contentWidth <= 0 {
		if w := itemMaxContentW(a, id); w > 0 {
			contentWidth = w
		}
	}
	clearInlineLaidOut(a, id)
	if contentWidth < 0 || contentWidth+boxW >= avail {
		return 0, false
	}
	return contentWidth + boxW, true
}

func blockMaxContentW(a *Arena, id ObjectID) float32 {
	state := setPctBase(a, -1, -1)
	defer restorePctBase(a, state)
	saved := saveSubtreePositions(a, id)
	defer restoreSubtreePositions(a, saved)
	blockInto(a, id, maxFlexMeasureWidth)
	if !blockifiesChildren(a.Get(id).Style) {
		inlineInto(a, id)
	}
	w := itemMaxContentW(a, id)
	clearInlineLaidOut(a, id)
	if w < 0 {
		return 0
	}
	return w
}

const maxFlexMeasureWidth = 10000

func inlineExtent(a *Arena, id ObjectID) (minX, maxX float32, ok bool) {
	return inlineExtentWalk(a, id, false)
}

func inlineExtentTrimSpace(a *Arena, id ObjectID) (minX, maxX float32, ok bool) {
	return inlineExtentWalk(a, id, true)
}

func inlineHasBlockKid(a *Arena, id ObjectID) bool {
	for kid := a.Get(id).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style != nil && k.Style.Display != style.DisplayNone && isBlock(k) && !atomicInlineLevel(k.Style) {
			return true
		}
	}
	return false
}

func inlineExtentWalk(a *Arena, id ObjectID, trimEmptySpace bool) (minX, maxX float32, ok bool) {
	obj := a.Get(id)
	parentInline := obj.Style != nil && obj.Style.Display.IsInlineContainer()
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone {
			continue
		}
		text := k.Node != nil && k.Node.Text()
		if text && k.W <= 0 && k.BorderW() <= 0 && strings.TrimSpace(k.TextContent()) == "" {
			continue
		}
		if !text && isOutOfFlow(k.Style) {
			continue
		}
		if !text && isBlock(k) && !atomicInlineLevel(k.Style) {
			if parentInline {
				x0, _, x1, _ := k.BorderRect()
				x0 -= k.MarginLeft
				x1 += k.MarginRight
				if x1 > x0 {
					if !ok || x0 < minX {
						minX = x0
					}
					if !ok || x1 > maxX {
						maxX = x1
					}
					ok = true
				}
			}
			continue
		}
		atomic := atomicInlineLevel(k.Style)
		x0, _, x1, _ := k.BorderRect()
		x0 -= k.MarginLeft
		x1 += k.MarginRight
		if !(atomic || text) && inlineHasBlockKid(a, kid) {
			if cmin, cmax, cok := inlineExtentWalk(a, kid, trimEmptySpace); cok {
				if !ok || cmin < minX {
					minX = cmin
				}
				if !ok || cmax > maxX {
					maxX = cmax
				}
				ok = true
			}
			continue
		}
		if atomic || text || x1 > x0 {
			if !ok || x0 < minX {
				minX = x0
			}
			if !ok || x1 > maxX {
				maxX = x1
			}
			ok = true
		}
		if atomic {
			continue
		}
		if cmin, cmax, cok := inlineExtentWalk(a, kid, trimEmptySpace); cok {
			if !ok || cmin < minX {
				minX = cmin
			}
			if !ok || cmax > maxX {
				maxX = cmax
			}
			ok = true
		}
	}
	return
}

func inlineMinWidth(a *Arena, id ObjectID, containingW float32) float32 {
	vertical := flexWritingVertical(a.Get(id).Style)
	if obj := a.Get(id); obj != nil && obj.Style != nil && isReplacedElement(obj) &&
		obj.Style.Width < 0 && !obj.Style.WidthCalc.Set {
		if !vertical && (isPctLength(obj.Style.MaxWidth) || (obj.Style.MaxWidthCalc.Set && obj.Style.MaxWidthCalc.FuncHasPercent())) {
			return 0
		}
		if w, _, ok := replacedSize(a, obj, containingW); ok && w > 0 {
			return w
		}
	}
	if obj := a.Get(id); obj != nil && obj.Style != nil && !vertical &&
		(obj.Style.Display == style.DisplayFlex || obj.Style.Display == style.DisplayInlineFlex) &&
		!flexMainIsColumn(obj.Style) {
		return rowFlexMinContent(a, id)
	}
	tableMinW, _, isTable := tableIntrinsicWidths(a, id)
	var walk func(ObjectID, bool) (float32, float32)
	walk = func(cid ObjectID, nowrap bool) (float32, float32) {
		wrapItems := false
		if s := a.Get(cid).Style; s != nil && (s.Display == style.DisplayFlex || s.Display == style.DisplayInlineFlex) {
			wrapItems = s.FlexWrap != style.FlexNowrap
		}
		m := float32(0)
		run := float32(0)
		flush := func() {
			if run > m {
				m = run
			}
			run = 0
		}
		for kid := a.Get(cid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone || isOutOfFlow(k.Style) {
				continue
			}
			if isCollapsedFlexText(k) {
				continue
			}
			if wrapItems {
				flush()
			}
			if k.Node != nil && k.Node.Text() {
				if isSpaceWord(k.TextContent()) {
					if nowrap && run > 0 {
						run += intrinsicTextExtent(a, k, vertical)
					}
					continue
				}
				if nowrap {
					run += intrinsicTextExtent(a, k, vertical)
				} else if wordExtent := intrinsicMinTextExtent(a, k, vertical); wordExtent > m {
					m = wordExtent
				}
				continue
			}
			inner := nowrap || noWrapStyle(k.Style)
			lead, trail := intrinsicHorizontalEdges(a, k)
			if atomicInlineLevel(k.Style) || isReplacedElement(k) {
				extent := k.W
				if vertical {
					extent = k.H
				}
				hasPctHeight := isPctLength(k.Style.Height) || k.Style.HeightCalc.FuncHasPercent()
				if !vertical && isReplacedElement(k) && k.Style.Width < 0 && (isPctLength(k.Style.MaxWidth) || (k.Style.MaxWidthCalc.Set && k.Style.MaxWidthCalc.FuncHasPercent())) {
					extent = 0
				} else if isReplacedElement(k) && k.Style.Width < 0 && !(hasPctHeight && k.W > 0 && hasIntrinsicRatio(k)) {
					if intrinsicW, _, ok := replacedSize(a, k, a.ViewportW); ok {
						extent = intrinsicW
					}
				}
				if !isPctLength(k.Style.Width) && extent > 0 {
					edge := lead + extent + trail
					if nowrap {
						run += edge
					} else if edge > m {
						m = edge
					}
				}
				subMin, subRun := walk(kid, inner)
				if subRun > subMin {
					subMin = subRun
				}
				if subMin > m {
					m = subMin
				}
				continue
			}
			blockKid := isBlock(k)
			if blockKid {
				flush()
			}
			subMin, subRun := walk(kid, inner)
			if blockKid {
				if cs := a.Get(cid).Style; cs != nil && (cs.Display == style.DisplayFlex || cs.Display == style.DisplayInlineFlex) && !flexMainIsColumn(cs) &&
					k.Style.Height < 0 && !k.Style.HeightCalc.Set && !isPctLength(k.Style.Height) {
					if dh := definiteH(a, cid); dh >= 0 {
						if ratio := flexRatio(a, k); ratio > 0 {
							if w := dh * ratio; w > subMin {
								subMin = w
							}
						}
					}
				}
				if own := declaredOuterW(k.Style); own >= 0 && own > subMin {
					subMin = own
				}
				if subRun > subMin {
					subMin = subRun
				}
				if edge := lead + subMin + trail; edge > m {
					m = edge
				}
				continue
			}
			if subMin > m {
				m = subMin
			}
			if edge := lead + subRun + trail; nowrap {
				run += edge
			} else if edge > m {
				m = edge
			}
		}
		if wrapItems {
			flush()
		}
		return m, run
	}
	m, run := walk(id, noWrapStyle(a.Get(id).Style))
	if run > m {
		m = run
	}
	if isTable && tableMinW > m {
		m = tableMinW
	}
	return m
}

func intrinsicTextExtent(a *Arena, k *Object, vertical bool) float32 {
	if vertical {
		return k.H
	}
	text := k.TextContent()
	if k.Style.TextTransform != "" {
		text = applyTextTransform(text, k.Style.TextTransform)
	}
	switch k.Style.WhiteSpace {
	case style.WhiteSpacePreline:
		text = collapseWhitespacePreserveNewlines(text)
	case style.WhiteSpacePre, style.WhiteSpacePrewrite:
	default:
		if shouldCollapseWhitespace(k) {
			text = collapseWhitespace(text)
		}
	}
	slot := k.Style.FontSlot()
	fontSize := k.Style.FontSize
	letterSpacing := k.Style.LetterSpacing
	wordSpacing := k.Style.WordSpacing
	if strings.IndexByte(text, '\n') < 0 {
		w := measureWord(text, fontSize, a.Metrics, slot, letterSpacing)
		if text == " " {
			w += wordSpacing
		}
		return w
	}
	best := float32(0)
	for rem := text; ; {
		part := rem
		idx := strings.IndexByte(rem, '\n')
		if idx >= 0 {
			part = rem[:idx]
		}
		w := measureWord(part, fontSize, a.Metrics, slot, letterSpacing)
		if part == " " {
			w += wordSpacing
		}
		if w > best {
			best = w
		}
		if idx < 0 {
			break
		}
		rem = rem[idx+1:]
	}
	return best
}

func intrinsicMinTextExtent(a *Arena, k *Object, vertical bool) float32 {
	if vertical {
		return k.H
	}
	text := k.TextContent()
	if k.Style.TextTransform != "" {
		text = applyTextTransform(text, k.Style.TextTransform)
	}
	var words []string
	if k.Style.WhiteSpace == style.WhiteSpacePreline {
		words = splitWords(collapseWhitespacePreserveNewlines(text))
	} else if shouldCollapseWhitespace(k) {
		words = splitCollapsedWords(text)
	} else {
		words = splitWords(text)
	}
	metrics := textMetricsForStyle(a, k.Style)
	tabSpaces := int(k.Style.TabSize)
	if tabSpaces <= 0 {
		tabSpaces = 8
	}
	best := float32(0)
	for _, word := range words {
		if word == " " || word == "\n" {
			continue
		}
		if w := metrics.measure(word, a, tabSpaces); w > best {
			best = w
		}
	}
	return best
}

func itemMaxContentW(a *Arena, id ObjectID) float32 {
	return maxContentW(a, id, true)
}

func replacedPctHeightTransferredW(a *Arena, id ObjectID) (float32, bool) {
	obj := a.Get(id)
	if obj == nil || obj.Style == nil {
		return 0, false
	}
	s := obj.Style
	resolvedH := float32(-1)
	if isPctLength(s.Height) {
		if ph := definiteH(a, obj.Parent); ph >= 0 {
			resolvedH = resolvePct(s.Height, ph)
		}
	} else if s.HeightCalc.Set {
		if ph := definiteH(a, obj.Parent); ph >= 0 {
			if v, ok := s.HeightCalc.Resolve(ph, a.ViewportW, a.ViewportH); ok {
				resolvedH = v
			}
		}
	}
	if resolvedH < 0 {
		return 0, false
	}
	natW, natH, ok := replacedSize(a, obj, a.ViewportW)
	if !ok || natW <= 0 || natH <= 0 {
		return 0, false
	}
	return resolvedH * natW / natH, true
}

func intrinsicFitContentWidth(a *Arena, obj *Object) float32 {
	if obj.Style == nil {
		return 0
	}
	for i := range a.Objects {
		if &a.Objects[i] == obj {
			id := ObjectID(i)
			cs := a.Get(id).Style
			intrinsic := cs.WidthIntrinsic
			cs.WidthIntrinsic = style.IntrinsicSizeNone
			width := itemMaxContentW(a, id)
			a.Get(id).Style.WidthIntrinsic = intrinsic
			return width
		}
	}
	return 0
}

func flexItemNeedsMeasurement(a *Arena, id ObjectID) bool {
	obj := a.Get(id)
	if obj == nil {
		return false
	}
	if obj.FirstKid != 0 {
		return true
	}
	if obj.Node != nil && obj.Node.Text() && strings.TrimSpace(obj.TextContent()) != "" {
		return true
	}
	return isReplacedElement(obj)
}

func hasIntrinsicRatio(obj *Object) bool {
	if obj == nil || obj.Node == nil || !obj.Node.Element() {
		return false
	}
	switch obj.Node.Data {
	case "img", "svg", "video", "canvas":
		return true
	}
	return false
}

func isReplacedElement(obj *Object) bool {
	if obj == nil || obj.Node == nil || !obj.Node.Element() {
		return false
	}
	switch obj.Node.Data {
	case "object":
		return obj.Node.HasAttribute("data")
	case "img", "input", "select", "textarea", "video", "audio", "canvas", "svg", "iframe":
		return true
	}
	return false
}

func childlessAnonymous(k *Object) bool {
	return k != nil && k.flags&flagAnonymous != 0 && k.FirstKid == 0 &&
		(k.Node == nil || !k.Node.Text())
}

func maxContentW(a *Arena, id ObjectID, probed bool) float32 {
	state := setPctBase(a, -1, -1)
	defer restorePctBase(a, state)
	obj := a.Get(id)
	if obj.Style != nil && hasSizeContainment(obj.Style) {
		return 0
	}
	if obj.Node != nil && obj.Node.Text() {
		return measureWord(obj.TextContent(), obj.Style.FontSize, a.Metrics, obj.Style.FontSlot(), obj.Style.LetterSpacing)
	}
	if obj.Style != nil && flexWritingVertical(obj.Style) {
		return clampIntrinsicContentWidth(a, obj, verticalMaxContentBlock(a, id))
	}
	if obj.Style != nil && (obj.Style.Display == style.DisplayFlex || obj.Style.Display == style.DisplayInlineFlex) &&
		!flexMainIsColumn(obj.Style) {
		return clampIntrinsicContentWidth(a, obj, rowFlexMaxContent(a, id))
	}
	if obj.Style != nil && (obj.Style.Display == style.DisplayFlex || obj.Style.Display == style.DisplayInlineFlex) &&
		flexMainIsColumn(obj.Style) {
		return clampIntrinsicContentWidth(a, obj, columnFlexMaxContentW(a, id))
	}
	if obj.Style != nil && (obj.Style.Display == style.DisplayGrid || obj.Style.Display == style.DisplayInlineGrid) {
		return clampIntrinsicContentWidth(a, obj, gridMaxContentW(a, id))
	}
	if !probed && blockifiesChildren(obj.Style) {
		return 0
	}
	_, tableMaxW, isTable := tableIntrinsicWidths(a, id)
	origin := obj.X + obj.BorderLeft + obj.PaddingLeft
	right := origin
	var walk func(ObjectID, float32) float32
	walk = func(cid ObjectID, trail float32) float32 {
		run := float32(0)
		floatRun := float32(0)
		for child := a.Get(cid).FirstKid; child != 0; child = a.Get(child).NextSibling {
			c := a.Get(child)
			if c.Style == nil || c.Style.Display == style.DisplayNone || isOutOfFlow(c.Style) || c.Style.Float == style.FloatNone {
				continue
			}
			floatRun += floatedOuterW(a, child)
		}
		if floatRun > 0 {
			if w := origin + trail + floatRun; w > right {
				right = w
			}
		}
		for kid := a.Get(cid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone || isOutOfFlow(k.Style) || childlessAnonymous(k) {
				continue
			}
			lead, trailBox := intrinsicHorizontalEdges(a, k)
			if k.Style != nil && hasSizeContainment(k.Style) {
				if own := declaredOuterW(k.Style); own >= 0 {
					if w := origin + trail + lead + own + trailBox; w > right {
						right = w
					}
				}
				continue
			}
			if k.Node != nil && k.Node.Text() {
				wordW := intrinsicTextExtent(a, k, false)
				if isSpaceWord(k.TextContent()) && run == 0 && shouldCollapseWhitespace(k) {
					continue
				}
				run += wordW
				if w := origin + trail + run; w > right {
					right = w
				}
				continue
			}
			if isBlock(k) && !atomicInlineLevel(k.Style) {
				run = 0
				if blockifiesChildren(k.Style) {
					if definiteWidth(k.Style) {
						if w := origin + trail + lead + k.W + trailBox; w > right {
							right = w
						}
						continue
					}
					if k.Style.Display == style.DisplayFlex ||
						k.Style.Display == style.DisplayInlineFlex {
						if !flexMainIsColumn(k.Style) {
							if w := origin + trail + lead + rowFlexMaxContent(a, kid) + trailBox; w > right {
								right = w
							}
							continue
						}
					} else {
						if w := origin + trail + lead + k.W + trailBox; w > right {
							right = w
						}
						continue
					}
				}
				if isPctFixedTable(k.Style) {
					if w := origin + trail + lead + maxFlexMeasureWidth + trailBox; w > right {
						right = w
					}
					continue
				}
				if own := declaredOuterW(k.Style); own >= 0 {
					if w := origin + trail + lead + own + trailBox; w > right {
						right = w
					}
				}
				before := right
				walk(kid, trail+lead)
				if right > before {
					if w := right + trailBox; w > right {
						right = w
					}
				}
				continue
			}
			inner := walk(kid, trail+run+lead)
			contentInner := true
			if inner <= 0 {
				switch {
				case isReplacedElement(k) && k.Style.Width == -1:
					if w, ok := replacedPctHeightTransferredW(a, kid); ok {
						inner = w
					} else if intrinsicW, _, ok := replacedSize(a, k, a.ViewportW); ok {
						inner = intrinsicW
					}
				case atomicInlineLevel(k.Style) && k.Style.Width == -1:
					inner = maxContentW(a, kid, true)
				case declaredOuterW(k.Style) >= 0:
					inner = declaredOuterW(k.Style)
					contentInner = false
				case k.Node != nil && k.Node.Element():
					switch k.Node.Data {
					case "img", "input", "select", "textarea", "video", "audio", "canvas", "svg":
						inner = k.W
					}
				}
			}
			if contentInner && k.Node != nil && k.Node.Element() {
				inner = clampIntrinsicContentWidth(a, k, inner)
			}
			run += lead + inner + trailBox
			if w := origin + trail + run; w > right {
				right = w
			}
		}
		return run
	}
	walk(id, 0)
	w := right - origin
	if w < 0 {
		w = 0
	}
	if isTable && tableMaxW > w {
		w = tableMaxW
	}
	return clampIntrinsicContentWidth(a, obj, w)
}

func floatedOuterW(a *Arena, id ObjectID) float32 {
	obj := a.Get(id)
	lead, trail := intrinsicHorizontalEdges(a, obj)
	w := obj.W
	if w <= 0 {
		if own := declaredOuterW(obj.Style); own >= 0 {
			w = own
		} else {
			w = maxContentW(a, id, true)
		}
	}
	return lead + w + trail
}

func intrinsicHorizontalEdges(a *Arena, obj *Object) (lead, trail float32) {
	s := obj.Style
	if s == nil {
		return 0, 0
	}
	borders := s.UsedBorderWidths()
	lead = flexMarginLeft(a, s, a.ViewportW) + borders[3] + pctLen(a, s.PaddingLeft, a.ViewportW)
	trail = flexMarginRight(a, s, a.ViewportW) + borders[1] + pctLen(a, s.PaddingRight, a.ViewportW)
	return lead, trail
}

func clampIntrinsicContentWidth(a *Arena, obj *Object, width float32) float32 {
	s := obj.Style
	if s == nil {
		return width
	}
	extra := s.PaddingLeft + s.PaddingRight + s.UsedBorderWidths()[1] + s.UsedBorderWidths()[3]
	minWidth := resolveMinWidthFor(a, obj, a.ViewportW)
	maxWidth := resolveMaxWidthFor(a, obj, a.ViewportW)
	if s.BoxSizing == style.BoxSizingBorderBox {
		if minWidth >= 0 {
			minWidth -= extra
		}
		if maxWidth >= 0 {
			maxWidth -= extra
		}
	}
	if minWidth >= 0 && width < minWidth {
		width = minWidth
	}
	if maxWidth >= 0 && width > maxWidth {
		width = maxWidth
	}
	if width < 0 {
		return 0
	}
	return width
}

func definiteWidth(s *style.ComputedStyle) bool {
	if s == nil {
		return false
	}
	if s.Width < 0 || s.WidthCalc.Set {
		return false
	}
	if isPctLength(s.MinWidth) || isPctLength(s.MaxWidth) {
		return false
	}
	if s.MinWidthCalc.Set || s.MaxWidthCalc.Set {
		return false
	}
	return true
}
