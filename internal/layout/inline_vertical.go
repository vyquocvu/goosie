package layout

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/style"
)

func (a *Arena) firstLineStyle(id ObjectID) *style.ComputedStyle {
	obj := a.Get(id)
	if obj.Node != nil && obj.Node.Element() {
		return a.FirstLineStyles[obj.Node.ID]
	}
	if obj.flags&flagAnonymous == 0 {
		return nil
	}
	for parent := obj.Parent; parent != 0; {
		p := a.Get(parent)
		if p.flags&flagAnonymous == 0 {
			if p.Node != nil && p.Node.Element() {
				return a.FirstLineStyles[p.Node.ID]
			}
			return nil
		}
		parent = p.Parent
	}
	return nil
}

func verticalInlineReverse(s *style.ComputedStyle) bool {
	if s == nil {
		return false
	}
	return (s.WritingMode == "sideways-lr") != (s.Direction == "rtl")
}

func verticalBlockReverse(s *style.ComputedStyle) bool {
	if s == nil {
		return false
	}
	return s.WritingMode == "vertical-rl" || s.WritingMode == "sideways-rl"
}

func inlineVerticalEligible(a *Arena, id ObjectID) bool {
	obj := a.Get(id)
	if obj.Style == nil || !flexWritingVertical(obj.Style) {
		return false
	}
	if obj.Style.Display.IsInlineContainer() {
		return false
	}
	if isReplacedElement(obj) {
		return false
	}
	if hasFloatIntrusions(a, id) {
		return false
	}
	ok := true
	var walk func(ObjectID)
	walk = func(cid ObjectID) {
		if !ok {
			return
		}
		for kid := a.Get(cid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone {
				continue
			}
			if isOutOfFlow(k.Style) {
				continue
			}
			if k.Node != nil && k.Node.Text() {
				if strings.ContainsFunc(k.TextContent(), isBidiStrongRTL) {
					ok = false
					return
				}
				continue
			}
			if k.Style.Float != style.FloatNone {
				ok = false
				return
			}
			if isBlock(k) && !atomicInlineLevel(k.Style) {
				ok = false
				return
			}
			if isReplacedElement(k) {
				ok = false
				return
			}
			if atomicInlineLevel(k.Style) {
				continue
			}
			walk(kid)
		}
	}
	walk(id)
	return ok
}

func verticalWidthWaived(a *Arena, id ObjectID, obj *Object) bool {
	s := obj.Style
	if s == nil || id == rootID {
		return true
	}
	if obj.flags&flagFlexSized != 0 {
		return true
	}
	if s.Width >= 0 || s.WidthCalc.Set || isPctLength(s.Width) {
		return true
	}
	if s.AspectRatio > 0 {
		return true
	}
	if s.Display == style.DisplayTableCell {
		return true
	}
	if s.Position == style.PositionAbsolute || s.Position == style.PositionFixed {
		return true
	}
	if obj.Parent == 0 {
		return false
	}
	parent := a.Get(obj.Parent)
	if parent.Style == nil {
		return false
	}
	switch parent.Style.Display {
	case style.DisplayFlex, style.DisplayInlineFlex:
		align := flexAlignName(s, parent.Style.AlignItems)
		return align == "" || align == "stretch" || align == "normal"
	case style.DisplayGrid, style.DisplayInlineGrid:
		justify := normalizeAxis(s.JustifyItems)
		if justify == "" {
			justify = normalizeAxis(parent.Style.JustifyItems)
		}
		return justify == ""
	}
	return false
}

func placeVerticalLines(a *Arena, id ObjectID, lines []lineBox, sm strutMetrics, cap float32, definiteCap bool) (float32, float32) {
	obj := a.Get(id)
	allDemands := make([][]runDemand, len(lines))
	blockExtent := float32(0)
	maxLine := float32(0)
	for li := range lines {
		demands := runDemands(a, lines[li].runs, sm)
		allDemands[li] = demands
		fr := lineExtent(sm, demands, a.lineUsesStrut(demands))
		lines[li].h = fr.height
		if len(lines[li].runs) == 0 && lines[li].emptyH > lines[li].h {
			lines[li].h = lines[li].emptyH
		}
		blockExtent += lines[li].h
		if lines[li].w > maxLine {
			maxLine = lines[li].w
		}
	}
	effCap := cap
	if !definiteCap {
		effCap = maxLine
	}
	finalW := obj.W
	if !verticalWidthWaived(a, id, obj) {
		finalW = blockExtent
	}
	contentX := obj.X + obj.BorderLeft + obj.PaddingLeft
	contentY := obj.Y + obj.BorderTop + obj.PaddingTop
	reverse := verticalInlineReverse(obj.Style)
	blockReverse := verticalBlockReverse(obj.Style)
	cum := float32(0)
	for li := range lines {
		line := &lines[li]
		demands := allDemands[li]
		fr := lineExtent(sm, demands, a.lineUsesStrut(demands))
		if li == 0 {
			obj.Baseline = cum + fr.base
			obj.flags |= flagHasBaseline
		}
		obj.LastBaseline = cum + fr.base
		obj.flags |= flagHasLastBaseline
		var stripX float32
		if blockReverse {
			stripX = contentX + finalW - cum - line.h
		} else {
			stripX = contentX + cum
		}
		alignOffset := float32(0)
		if obj.Style != nil && line.w < effCap {
			switch obj.Style.TextAlign {
			case style.TextAlignCenter:
				alignOffset = (effCap - line.w) / 2
			case style.TextAlignRight:
				alignOffset = effCap - line.w
			}
		}
		justifyExtra := float32(0)
		if obj.Style != nil && obj.Style.TextAlign == style.TextAlignJustify && li < len(lines)-1 && line.w < effCap {
			justifyExtra = computeJustifyExtra(*line, effCap, a)
		}
		pen := alignOffset
		oofIdx := 0
		for _, run := range line.runs {
			if run.atomic {
				b := a.Get(run.obj)
				var targetX, targetY float32
				targetY = contentY + pen + b.MarginTop
				if blockReverse {
					targetX = stripX + line.h - b.BorderW() - b.MarginRight
				} else {
					targetX = stripX + b.MarginLeft
				}
				if dx, dy := targetX-b.X, targetY-b.Y; dx != 0 || dy != 0 {
					shiftSubtree(a, run.obj, dx, dy)
				}
				pen += run.w
				continue
			}
			runObj := a.Get(run.obj)
			letterSpacing := float32(0)
			if runObj.Style != nil {
				letterSpacing = runObj.Style.LetterSpacing
			}
			wordW := measureWord(run.text, run.size, a.Metrics, run.slot, letterSpacing)
			if run.text == " " && runObj.Style != nil {
				wordW += runObj.Style.WordSpacing
				if wordW < 0 {
					wordW = 0
				}
			}
			d := demandForRun(demands, line.runs, run.obj)
			offInStrip := fr.atomicTop(d.box) + d.half
			var wx float32
			if blockReverse {
				wx = stripX + line.h - offInStrip - run.contentH
			} else {
				wx = stripX + offInStrip
			}
			var wy float32
			if reverse {
				wy = contentY + effCap - pen - run.lead - wordW
			} else {
				wy = contentY + pen + run.lead
			}
			for oofIdx < len(line.oof) && line.oof[oofIdx].pen <= pen+0.01 {
				oof := a.Get(line.oof[oofIdx].obj)
				oof.StaticX, oof.StaticY = wx, wy
				oofIdx++
			}
			runObj.X = wx
			runObj.Y = wy
			runObj.W = run.contentH
			runObj.H = wordW
			if gen, ok := inlineFragmentGenerator(a, runObj); ok {
				g := a.Get(gen)
				if g.BorderTop > 0 || g.BorderRight > 0 || g.BorderBottom > 0 || g.BorderLeft > 0 || (g.Style != nil && (len(g.Style.BoxShadow) > 0 || g.Style.Position != style.PositionStatic)) {
					fx0, fy0, fx1, fy1 := runObj.BorderRect()
					a.recordInlineFrag(gen, li, frame.RectF4(fx0, fy0, fx1, fy1))
				}
			}
			pen += run.lead + wordW
			if justifyExtra > 0 && isSpaceWord(run.text) {
				pen += justifyExtra
			}
		}
		for ; oofIdx < len(line.oof); oofIdx++ {
			oof := a.Get(line.oof[oofIdx].obj)
			oof.StaticX = stripX
			if reverse {
				oof.StaticY = contentY + effCap - pen
			} else {
				oof.StaticY = contentY + pen
			}
		}
		cum += line.h
	}
	return blockExtent, maxLine
}

func flexVerticalBlockContent(a *Arena, id ObjectID) float32 {
	obj := a.Get(id)
	s := obj.Style
	if s == nil || s.FlexWrap == style.FlexWrapValue || s.FlexWrap == style.FlexWrapReverse {
		return -1
	}
	mainIsBlock := !flexMainIsColumn(s)
	total := float32(0)
	best := float32(0)
	count := 0
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone || isOutOfFlow(k.Style) || childlessAnonymous(k) {
			continue
		}
		if k.Node != nil && k.Node.Text() {
			if strings.TrimSpace(k.TextContent()) == "" {
				continue
			}
			return -1
		}
		inner := declaredOuterW(k.Style)
		if own := maxContentW(a, kid, true); own > inner {
			inner = own
		}
		if inner < 0 {
			inner = 0
		}
		lead, trail := intrinsicHorizontalEdges(a, k)
		outer := lead + inner + trail
		count++
		if mainIsBlock {
			total += outer
		} else if outer > best {
			best = outer
		}
	}
	if count == 0 {
		return 0
	}
	size := best
	if mainIsBlock {
		size = total
		if count > 1 {
			size += resolveGap(a, s.ColumnGap, 0, false) * float32(count-1)
		}
	}
	return clampIntrinsicContentWidth(a, obj, size)
}

func verticalMaxContentBlock(a *Arena, id ObjectID) float32 {
	block, _ := verticalContentExtents(a, id, false)
	return block
}

func verticalMaxContentInline(a *Arena, id ObjectID) float32 {
	_, inline := verticalContentExtents(a, id, false)
	return inline
}

func verticalLineBlockExtent(a *Arena, id ObjectID) float32 {
	block, _ := verticalContentExtents(a, id, true)
	return block
}

func verticalContentExtents(a *Arena, id ObjectID, genericOnly bool) (float32, float32) {
	obj := a.Get(id)
	if !genericOnly && inlineVerticalEligible(a, id) {
		if srcX, right, ok := inlineExtent(a, id); ok && right > srcX {
			return right - srcX, obj.H
		}
	}
	s := obj.Style
	cap := float32(0)
	definite := false
	if obj.DefiniteH >= 0 {
		cap, definite = obj.DefiniteH, true
	} else if s != nil && s.Height >= 0 {
		cap, definite = s.Height, true
		if s.BoxSizing == style.BoxSizingBorderBox {
			extra := float32(0)
			if s.PaddingTop >= 0 {
				extra += s.PaddingTop
			}
			if s.PaddingBottom >= 0 {
				extra += s.PaddingBottom
			}
			ubw := s.UsedBorderWidths()
			extra += ubw[0] + ubw[2]
			cap -= extra
			if cap < 0 {
				cap = 0
			}
		}
	}
	var lines []float32
	curLen := float32(0)
	curH := float32(0)
	curHas := false
	maxLine := float32(0)
	flush := func(frame float32) {
		if curHas {
			lines = append(lines, curH+frame)
			if curLen > maxLine {
				maxLine = curLen
			}
		}
		curLen, curH, curHas = 0, 0, false
	}
	var walk func(ObjectID, float32)
	walk = func(cid ObjectID, frame float32) {
		for kid := a.Get(cid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone {
				continue
			}
			if k.Node != nil && k.Node.Element() && k.Node.Data == "br" {
				if curHas {
					flush(frame)
				} else {
					h, _ := runHeights(a.Metrics, k.Style.FontSize, k.Style.FontSlot(), k.Style.LineHeight)
					lines = append(lines, h+frame)
				}
				continue
			}
			if isBlock(k) && !atomicInlineLevel(k.Style) {
				flush(frame)
				lead, trail := intrinsicHorizontalEdges(a, k)
				if ow := declaredOuterW(k.Style); k.Style.Width >= 0 && ow >= 0 && !isPctLength(k.Style.Width) && !k.Style.WidthCalc.Set {
					lines = append(lines, frame+lead+ow+trail)
					continue
				}
				if k.Style.Display == style.DisplayFlex || k.Style.Display == style.DisplayInlineFlex {
					if size := flexVerticalBlockContent(a, kid); size >= 0 {
						lines = append(lines, frame+lead+size+trail)
						continue
					}
				}
				start := len(lines)
				walk(kid, frame+lead+trail)
				flush(frame + lead + trail)
				if len(lines) > start {
					total := float32(0)
					for _, h := range lines[start:] {
						total += h
					}
					content := total - frame - lead - trail
					if clamped := clampIntrinsicContentWidth(a, k, content); clamped < content {
						lines = append(lines[:start], frame+lead+clamped+trail)
					}
				}
				continue
			}
			if atomicInlineLevel(k.Style) || isReplacedElement(k) {
				outerW := float32(-1)
				if k.Style.Width >= 0 {
					outerW = declaredOuterW(k.Style)
				}
				if outerW < 0 && isReplacedElement(k) {
					if w, _, ok := replacedSize(a, k, a.ViewportW); ok {
						outerW = w
					}
				}
				if outerW < 0 && k.W > 0 {
					outerW = k.W
				}
				if outerW >= 0 {
					lead, trail := intrinsicHorizontalEdges(a, k)
					if t := lead + outerW + trail; t > curH {
						curH = t
					}
				}
				outerH := float32(0)
				if k.Style.Height >= 0 && !isPctLength(k.Style.Height) && !k.Style.HeightCalc.Set {
					outerH = k.Style.Height
					if k.Style.PaddingTop >= 0 {
						outerH += k.Style.PaddingTop
					}
					if k.Style.PaddingBottom >= 0 {
						outerH += k.Style.PaddingBottom
					}
					ubw := k.Style.UsedBorderWidths()
					outerH += ubw[0] + ubw[2]
				} else if k.H > 0 {
					outerH = k.H
				} else if isReplacedElement(k) {
					if _, h, ok := replacedSize(a, k, a.ViewportW); ok {
						outerH = h
					}
				}
				if outerH > 0 || outerW >= 0 {
					curLen += outerH + flexMarginTop(a, k.Style, a.ViewportW) + flexMarginBottom(a, k.Style, a.ViewportW)
					curHas = true
				}
				continue
			}
			if k.Node != nil && k.Node.Text() {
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
				m := textMetricsForStyle(a, k.Style)
				tabSpaces := int(k.Style.TabSize)
				if tabSpaces <= 0 {
					tabSpaces = 8
				}
				for _, word := range words {
					if word == "\n" {
						if curHas {
							flush(frame)
						} else {
							h, _ := runHeights(a.Metrics, k.Style.FontSize, k.Style.FontSlot(), k.Style.LineHeight)
							lines = append(lines, h+frame)
						}
						continue
					}
					wordW := m.measure(word, a, tabSpaces)
					if word == " " && !curHas {
						continue
					}
					if definite && curHas && curLen+wordW > cap {
						flush(frame)
						if word == " " {
							continue
						}
					}
					curLen += wordW
					if m.lineH > curH {
						curH = m.lineH
					}
					curHas = true
				}
				continue
			}
			walk(kid, frame)
		}
	}
	walk(id, 0)
	flush(0)
	total := float32(0)
	for _, h := range lines {
		total += h
	}
	return total, maxLine
}

func clearInlineFragLinesSubtree(a *Arena, id ObjectID) {
	if len(a.inlineFragLines) == 0 {
		return
	}
	for kid := a.Get(id).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style != nil && k.Style.Display.IsInlineContainer() {
			delete(a.inlineFragLines, kid)
			clearInlineFragLinesSubtree(a, kid)
		}
	}
}

func lineClampAncestor(a *Arena, id ObjectID) (ObjectID, int) {
	for p := a.Get(id).Parent; p != 0; p = a.Get(p).Parent {
		po := a.Get(p)
		if po == nil || po.Style == nil {
			return 0, 0
		}
		if atomicInlineLevel(po.Style) {
			return 0, 0
		}
		if po.Style.LineClamp > 0 {
			return p, po.Style.LineClamp
		}
	}
	return 0, 0
}

func linesBeforeLineClamp(a *Arena, clampID, selfID ObjectID) int {
	total := 0
	var walk func(ObjectID) bool
	walk = func(id ObjectID) bool {
		for kid := a.Get(id).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			if kid == selfID {
				return true
			}
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone || isOutOfFlow(k.Style) || k.Style.Float != style.FloatNone {
				continue
			}
			if atomicInlineLevel(k.Style) {
				continue
			}
			c := k.rowLines
			if k.flags&flagInlineLaidOut != 0 && k.inlineLines > c {
				c = k.inlineLines
			}
			total += c
			if walk(kid) {
				return true
			}
		}
		return false
	}
	walk(clampID)
	return total
}
