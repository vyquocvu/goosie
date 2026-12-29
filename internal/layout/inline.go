package layout

import (
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/style"
)

func Inline(a *Arena, root ObjectID) {
	resolveInlineEdges(a, root, a.Get(root).W)
	inlineInto(a, root)
	inlineSelfRects(a, root)
}

func inlineInto(a *Arena, id ObjectID) {
	obj := a.Get(id)
	if obj.Style != nil && obj.Style.Display == style.DisplayNone {
		return
	}
	if obj.Style != nil && hasSizeContainment(obj.Style) {
		return
	}
	if obj.flags&flagInlineLaidOut != 0 {
		return
	}
	if obj.flags&flagOutOfFlow != 0 {
		return
	}
	if ContentVisibilitySkipped(a, obj) {
		return
	}
	clearInlineFragLinesSubtree(a, id)
	obj.flags |= flagInlineLaidOut
	obj.inlineLines = 0
	obj.flags &^= flagHasBaseline | flagHasLastBaseline
	contentW := obj.W
	strut := float32(0)
	var sm strutMetrics
	if obj.Style != nil {
		asc, desc, strutLine := fontHeights(a.Metrics, obj.Style.FontSize, obj.Style.FontSlot(), obj.Style.LineHeight)
		strut = strutLine
		sm = ofStrut(asc, desc, strutLine,
			faceXHeight(a.Metrics, obj.Style.FontSize, obj.Style.FontSlot()), obj.Style.FontSize)
	}
	flStyle := a.firstLineStyle(id)
	var firstLine *style.ComputedStyle
	if obj.Style != nil && obj.Style.TextWrap != "balance" && flStyle != nil && flStyle.FirstLineSpecified() != 0 {
		firstLine = flStyle
	}
	vertical := inlineVerticalEligible(a, id)
	inlineCap := contentW
	inlineDefinite := false
	if vertical {
		if obj.DefiniteH >= 0 {
			inlineCap = obj.DefiniteH
			inlineDefinite = true
		} else {
			inlineCap = float32(1 << 20)
		}
	}
	intrBuf := borrowFloatIntrusions()
	intrs := collectFloatIntrusionsInto(a, id, *intrBuf)
	*intrBuf = intrs
	defer releaseFloatIntrusions(intrBuf)
	bc := &breakCtx{
		contentW:      inlineCap,
		x0:            obj.X + obj.PaddingLeft + obj.BorderLeft,
		strut:         strut,
		in:            intrs,
		nowrap:        noWrapStyle(obj.Style),
		vertical:      vertical,
		firstLine:     firstLine,
		firstLineOpen: firstLine != nil,
	}
	bc.startLine(obj.Y+obj.PaddingTop+obj.BorderTop, strut)
	var lines []lineBox
	runPoolBuf := borrowTextRuns()
	defer returnTextRuns(runPoolBuf)
	current := lineBox{runs: (*runPoolBuf)[:0:cap(*runPoolBuf)]}
	edges := &inlineEdges{}
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Node == nil || k.Style == nil || k.Style.Display == style.DisplayNone ||
			(!k.Node.Text() && k.Style.Float != style.FloatNone) {
			continue
		}
		if k.Node.Text() {
			collectInline(a, kid, &lines, &current, bc, edges)
			continue
		}
		if isBlock(k) {
			if atomicInlineLevel(k.Style) && k.Node != nil && k.Node.Element() &&
				(k.flags&flagRowPlaced == 0 || vertical || k.Style.Direction == "rtl") {
				atomicInlineBlock(a, kid, &lines, &current, bc)
				continue
			}
			bc.firstLineOpen = false
			if len(current.runs) > 0 {
				trimTrailingSpaces(a, &current)
				if len(current.runs) > 0 {
					h := current.h
					commitLineBox(&lines, &current)
					bc.nextLine(h)
				} else {
					resetLineBox(&current)
				}
				bc.startLine(bc.yTop, strut)
			}
			if blockifiesChildren(a.Get(kid).Style) {
				continue
			}
			a.Get(id).inlineLines = len(lines)
			inlineInto(a, kid)
			continue
		}
		if k.Node != nil && k.Node.Data == "br" {
			lineBreak(a, k, &lines, &current, bc, strut)
			continue
		}
		collectInline(a, kid, &lines, &current, bc, edges)
	}
	if len(current.runs) > 0 {
		current.w += edges.left + edges.right
		trimTrailingSpaces(a, &current)
		if len(current.runs) > 0 {
			lines = append(lines, current)
		}
	}
	if obj.Style != nil && obj.Style.TextWrap == "balance" && len(lines) >= 2 && len(lines) <= 10 {
		lines = balanceLines(a, lines, bc.contentW)
	}
	effectiveClamp := -1
	if obj.Style != nil && obj.Style.LineClamp > 0 {
		effectiveClamp = obj.Style.LineClamp
	}
	if ancID, ancClamp := lineClampAncestor(a, id); ancID != 0 {
		budget := ancClamp - linesBeforeLineClamp(a, ancID, id)
		if budget < 0 {
			budget = 0
		}
		if effectiveClamp < 0 || budget < effectiveClamp {
			effectiveClamp = budget
		}
	}
	if effectiveClamp >= 0 && len(lines) > effectiveClamp {
		for _, line := range lines[effectiveClamp:] {
			for _, run := range line.runs {
				rObj := a.Get(run.obj)
				rObj.W, rObj.H = 0, 0
			}
		}
		lines = lines[:effectiveClamp]
	}
	a.Get(id).inlineLines = len(lines)
	if flStyle != nil && len(lines) > 0 {
		applyFirstLineRuns(a, &lines[0], flStyle, obj.Style)
	}
	applyTakenSoftHyphens(a, lines)
	obj = a.Get(id)
	var verticalBlockExtent, verticalMaxLine float32
	if vertical && len(lines) > 0 {
		verticalBlockExtent, verticalMaxLine = placeVerticalLines(a, id, lines, sm, inlineCap, inlineDefinite)
	}
	y := obj.Y + obj.PaddingTop + obj.BorderTop
	lineH := float32(0)
	lastLineTop := float32(-1)
	contentW = obj.W
	justifyExtra := float32(0)
	demandPoolPtr := demandPool.Get().(*[]runDemand)
	defer func() {
		if cap(*demandPoolPtr) <= 4096 {
			*demandPoolPtr = (*demandPoolPtr)[:0]
			demandPool.Put(demandPoolPtr)
		}
	}()
	demandBuf := (*demandPoolPtr)[:0]
	colTop, colH, colStep, colSign := multicolLineContext(a, id)
	for li, line := range lines {
		if vertical {
			break
		}
		ly := y
		colShift := float32(0)
		if colH > 0 {
			if rel := ly - colTop; rel >= colH {
				n := float32(int(rel / colH))
				ly -= n * colH
				colShift = colSign * n * colStep
			}
		}
		lastLineTop = ly
		demandBuf = runDemandsInto(a, line.runs, sm, demandBuf)
		*demandPoolPtr = demandBuf
		demands := demandBuf
		fr := lineExtent(sm, demands, a.lineUsesStrut(demands))
		line.h = fr.height
		if li == 0 {
			obj.Baseline = ly + fr.base - obj.Y
			obj.flags |= flagHasBaseline
		}
		obj.LastBaseline = ly + fr.base - obj.Y
		obj.flags |= flagHasLastBaseline
		if len(line.runs) == 0 && line.emptyH > line.h {
			line.h = line.emptyH
		}
		justifyExtra = 0
		lxoff, lavail := bc.spanAt(ly, line.h)
		if lavail <= 0 {
			lxoff, lavail = 0, contentW
		}
		baseX := obj.X + obj.PaddingLeft + obj.BorderLeft + lxoff + colShift
		alignW := line.w
		if obj.Style != nil && alignW < lavail {
			switch obj.Style.TextAlign {
			case style.TextAlignCenter:
				baseX += (lavail - alignW) / 2
			case style.TextAlignRight:
				baseX += lavail - alignW
			case style.TextAlignJustify:
				if li < len(lines)-1 {
					justifyExtra = computeJustifyExtra(line, lavail, a)
				}
			}
		}
		lineRuns := line.runs
		rtlStart := obj.Style != nil && obj.Style.Direction == "rtl"
		if obj.Style != nil && (rtlStart || needsBidi(obj.Style, line.runs)) {
			lineRuns, rtlStart = bidiReorder(obj.Style, a, line.runs)
		}
		if rtlStart && obj.Style.TextAlign == style.TextAlignStart {
			baseX += lavail - alignW
		}
		x := baseX
		for _, run := range lineRuns {
			runObj := a.Get(run.obj)
			if run.atomic {
				k := a.Get(run.obj)
				dx := (x + k.MarginLeft) - run.srcX
				d := demandForRun(demands, line.runs, run.obj)
				dy := (ly + fr.atomicTop(d.box) + k.MarginTop) - run.srcY
				if isRubyAnnotation(k, a) {
					dy -= line.h * 0.4
				}
				shiftSubtree(a, run.obj, dx, dy)
				x += run.w
				continue
			}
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
			if runObj.X == 0 && runObj.Y == 0 {
				runObj.X = x + run.lead
				d := demandForRun(demands, line.runs, run.obj)
				baseY := ly + fr.atomicTop(d.box) + d.half
				if isRubyAnnotation(runObj, a) {
					baseY -= run.contentH * 0.5
				}
				runObj.Y = baseY
			}
			runObj.W = wordW
			runObj.H = run.contentH
			if gen, ok := inlineFragmentGenerator(a, runObj); ok {
				g := a.Get(gen)
				if g.BorderTop > 0 || g.BorderRight > 0 || g.BorderBottom > 0 || g.BorderLeft > 0 || (g.Style != nil && (len(g.Style.BoxShadow) > 0 || g.Style.Position != style.PositionStatic)) {
					fx0, fy0, fx1, fy1 := runObj.BorderRect()
					a.recordInlineFrag(gen, li, frame.RectF4(fx0, fy0, fx1, fy1))
				}
			}
			x += run.lead + wordW
			if justifyExtra > 0 && isSpaceWord(run.text) {
				x += justifyExtra
			}
		}
		y += line.h
		lineH += line.h
	}
	if lastLineTop >= 0 {
		rel := lastLineTop - (obj.Y + obj.PaddingTop + obj.BorderTop)
		if !obj.lineBandHas || rel > obj.lineBandTop {
			obj.lineBandTop = rel
			obj.lineBandHas = true
		}
	}
	if vertical && len(lines) > 0 {
		obj = a.Get(id)
		if !verticalWidthWaived(a, id, obj) {
			obj.W = verticalBlockExtent
			parentW := a.ViewportW
			if obj.Parent != 0 {
				parentW = a.Get(obj.Parent).W
			}
			clampWidth(a, obj, parentW)
			obj = a.Get(id)
		}
		if obj.Style != nil && obj.Style.AspectRatio == 0 && obj.Style.Height < 0 && !obj.Style.HeightCalc.Set && !isPctLength(obj.Style.Height) && obj.DefiniteH < 0 && id != rootID && verticalMaxLine > 0 {
			obj.H = verticalMaxLine
			clampHeight(a, obj, definiteH(a, obj.Parent))
			obj = a.Get(id)
		}
	} else if obj.Style != nil && obj.Style.Height < 0 && obj.DefiniteH < 0 && lineH > 0 {
		if obj.H == 0 {
			obj.H = lineH
		}
	}
}

func computeJustifyExtra(line lineBox, contentW float32, a *Arena) float32 {
	spaceCount := 0
	for _, run := range line.runs {
		if isSpaceWord(run.text) {
			spaceCount++
		}
	}
	if spaceCount == 0 {
		return 0
	}
	return (contentW - line.w) / float32(spaceCount)
}

func lineBreak(a *Arena, k *Object, lines *[]lineBox, current *lineBox, bc *breakCtx, strut float32) {
	bc.firstLineOpen = false
	if len(current.runs) > 0 {
		trimTrailingSpaces(a, current)
		if len(current.runs) > 0 {
			h := current.h
			commitLineBox(lines, current)
			bc.nextLine(h)
		}
	} else {
		s := k.Style
		if s == nil {
			s = a.Get(k.Parent).Style
		}
		if bc.firstLine != nil {
			s = style.FirstLineMetrics(s, bc.firstLine)
		}
		size, lineHeight := float32(16), float32(0)
		var slot frame.FontSlot
		if s != nil {
			size, lineHeight, slot = s.FontSize, s.LineHeight, s.FontSlot()
		}
		h, _ := runHeights(a.Metrics, size, slot, lineHeight)
		*lines = append(*lines, lineBox{h: h, emptyH: h})
		bc.nextLine(h)
	}
	resetLineBox(current)
	bc.startLine(bc.yTop, strut)
}

func collectInline(a *Arena, nodeID ObjectID, lines *[]lineBox, current *lineBox, bc *breakCtx, edges *inlineEdges) {
	k := a.Get(nodeID)
	if k.Style == nil || k.Style.Display == style.DisplayNone {
		return
	}
	if k.Node != nil && k.Node.Element() && k.Node.Data == "br" {
		lineBreak(a, k, lines, current, bc, bc.strut)
		return
	}
	if isOutOfFlow(k.Style) && (k.Node == nil || !k.Node.Text() || k.flags&flagAnonymous != 0) {
		if bc.vertical {
			pen := current.w
			if edges != nil {
				pen += edges.left
			}
			k.flags |= flagOutOfFlow
			current.oof = append(current.oof, oofStatic{obj: nodeID, pen: pen})
		} else {
			recordOutOfFlowStatic(a, nodeID, current, bc, edges)
		}
		return
	}
	if isBlock(k) {
		if atomicInlineLevel(k.Style) && k.Node != nil &&
			(k.Node.Element() || k.flags&flagAnonymous != 0) &&
			(k.flags&flagRowPlaced == 0 || bc.vertical || k.Style.Direction == "rtl") {
			atomicInlineBlock(a, nodeID, lines, current, bc)
		}
		return
	}
	if k.Node != nil && k.Node.Text() {
		text := k.TextContent()
		if k.Style.TextTransform != "" {
			text = applyTextTransform(text, k.Style.TextTransform)
		}
		useMerged := false
		if k.Style.WhiteSpace == style.WhiteSpacePreline {
			text = collapseWhitespacePreserveNewlines(text)
		} else if shouldCollapseWhitespace(k) {
			useMerged = true
		}
		if text == "" {
			k.Node = nil
			return
		}
		baseMetrics := textMetricsForStyle(a, k.Style)
		fontSize, slot := baseMetrics.size, baseMetrics.slot
		letterSpacing := baseMetrics.letterSpacing
		nowrap := noWrapStyle(k.Style)
		var singleWord [1]string
		var words []string
		if useMerged {
			if !hasASCIIWhitespace(text) {
				singleWord[0] = text
				words = singleWord[:]
			} else {
				words = splitCollapsedWords(text)
			}
		} else {
			words = splitWords(text)
		}
		measureFirstLine := bc.firstLineOpen && bc.firstLine != nil &&
			firstLineBreakingEligible(k.Style, words, fontSize, a, slot, letterSpacing)
		firstLineStyle := k.Style
		if measureFirstLine {
			firstLineStyle = style.FirstLineMetrics(k.Style, bc.firstLine)
		}
		firstLineMetrics := textMetricsForStyle(a, firstLineStyle)
		if !nowrap {
			if k.Style.WordBreak == "break-all" {
				var charWords []string
				for _, w := range words {
					if w == " " || w == "\n" {
						charWords = append(charWords, w)
					} else {
						for _, r := range w {
							charWords = append(charWords, string(r))
						}
					}
				}
				words = charWords
			} else {
				if k.Style.WordBreak != "keep-all" {
					words = splitCJKWords(words, bc.avail, fontSize, a.Metrics, slot, letterSpacing)
				}
				words = splitSoftBreaks(words, bc.avail, fontSize, a.Metrics, slot, letterSpacing)
				limit := maxWordFragment
				if k.Style.OverflowWrap == "break-word" || k.Style.OverflowWrap == "anywhere" {
					limit = bc.contentW
				}
				words = splitOverlongWords(words, limit, fontSize, a.Metrics, slot, letterSpacing)
			}
		}
		var firstWordID ObjectID
		var lastWordID ObjectID
		tabSpaces := int(k.Style.TabSize)
		if tabSpaces <= 0 {
			tabSpaces = 8
		}
		for _, word := range words {
			if word == "\n" {
				bc.firstLineOpen = false
				measureFirstLine = false
				if current.w > 0 || len(current.runs) > 0 {
					trimTrailingSpaces(a, current)
					if len(current.runs) > 0 {
						h := current.h
						commitLineBox(lines, current)
						bc.nextLine(h)
					} else {
						resetLineBox(current)
					}
				}
				if len(words) > 1 {
					nlID, nlObj := a.Alloc()
					nlObj.Node = k.Node
					nlObj.SetWordText("\n")
					nlObj.Style = k.Style
					nlObj.Parent = a.Get(nodeID).Parent
					if lastWordID == 0 {
						firstWordID = nlID
					} else {
						a.Get(lastWordID).NextSibling = nlID
						nlObj.PrevSibling = lastWordID
					}
					lastWordID = nlID
				}
				continue
			}
			wordStyle := k.Style
			metrics := baseMetrics
			if measureFirstLine {
				wordStyle = firstLineStyle
				metrics = firstLineMetrics
			}
			wordW := metrics.measure(word, a, tabSpaces)
			if word == " " && len(current.runs) == 0 && shouldCollapseWhitespace(k) {
				continue
			}
			lead := float32(0)
			if word != " " && edges != nil {
				lead = edges.left + edges.right
				edges.left, edges.right = 0, 0
			}
			if !nowrap && current.w+lead+wordW > bc.avail && current.w > 0 {
				if edges != nil {
					current.w += edges.right
					edges.right = 0
				}
				trimTrailingSpaces(a, current)
				if len(current.runs) > 0 {
					h := current.h
					commitLineBox(lines, current)
					bc.nextLine(h)
				} else {
					resetLineBox(current)
				}
				bc.firstLineOpen = false
				measureFirstLine = false
				wordStyle = k.Style
				metrics = baseMetrics
				wordW = metrics.measure(word, a, tabSpaces)
				if edges != nil {
					lead = edges.left + edges.right
					edges.left, edges.right = 0, 0
				}
			}
			wordID := nodeID
			if len(words) == 1 && k.TextContent() == word {
				k.Style = wordStyle
				k.X, k.Y, k.W, k.H = 0, 0, 0, 0
				k.Baseline = 0
				k.flags &^= flagInlineLaidOut | flagHasBaseline | flagHasLastBaseline
			} else {
				var wordObj *Object
				wordID, wordObj = a.Alloc()
				wordObj.Node = k.Node
				wordObj.SetWordText(word)
				if a.wordSeq < ^uint16(0) {
					a.setKey(wordID, NewBoxKey(uint32(k.Node.ID), BoxKindWord, a.wordSeq))
					a.wordSeq++
				}
				wordObj.Style = wordStyle
				wordObj.Parent = a.Get(nodeID).Parent
				if lastWordID == 0 {
					firstWordID = wordID
				} else {
					a.Get(lastWordID).NextSibling = wordID
					wordObj.PrevSibling = lastWordID
				}
				lastWordID = wordID
			}
			current.runs = append(current.runs, textRun{
				text:     word,
				size:     metrics.size,
				lineH:    metrics.lineH,
				contentH: metrics.contentH,
				obj:      wordID,
				slot:     metrics.slot,
				w:        lead + wordW,
				lead:     lead,
			})
			current.w += lead + wordW
			current.h = maxF(current.h, metrics.lineH)
		}
		if lastWordID != 0 {
			k = a.Get(nodeID)
			parentID := k.Parent
			prev := k.PrevSibling
			next := k.NextSibling
			if prev != 0 {
				a.Get(prev).NextSibling = firstWordID
				a.Get(firstWordID).PrevSibling = prev
			} else {
				a.Get(parentID).FirstKid = firstWordID
			}
			if next != 0 {
				a.Get(next).PrevSibling = lastWordID
				a.Get(lastWordID).NextSibling = next
			} else {
				a.Get(parentID).LastKid = lastWordID
			}
			k.Node = nil
		}
		return
	}
	k = a.Get(nodeID)
	if k.Node != nil && k.Node.Element() && isReplacedElement(k) && (k.Node.Data == "img" || !isBlock(k)) {
		atomicInlineReplaced(a, nodeID, lines, current, bc)
		return
	}
	k = a.Get(nodeID)
	inlineEdgesHere := edges != nil && k.Node != nil && k.Node.Element() && k.Style != nil && k.Style.Display.IsInlineContainer()
	if inlineEdgesHere && !bc.nowrap && noWrapStyle(k.Style) && current.w > 0 && len(current.runs) > 0 {
		parentNoWrap := k.Parent != 0 && noWrapStyle(a.Get(k.Parent).Style)
		if !parentNoWrap {
			w := maxContentW(a, nodeID, true) + k.MarginLeft + k.PaddingLeft + k.BorderLeft + k.MarginRight + k.PaddingRight + k.BorderRight
			extra := edges.left + edges.right
			if current.w+extra+w > bc.avail {
				current.w += edges.right
				edges.right = 0
				trimTrailingSpaces(a, current)
				if len(current.runs) > 0 {
					h := current.h
					commitLineBox(lines, current)
					bc.nextLine(h)
				} else {
					resetLineBox(current)
				}
				bc.firstLineOpen = false
				k = a.Get(nodeID)
			}
		}
	}
	if inlineEdgesHere {
		edges.left += k.MarginLeft + k.PaddingLeft + k.BorderLeft
	}
	for child := k.FirstKid; child != 0; child = a.Get(child).NextSibling {
		collectInline(a, child, lines, current, bc, edges)
	}
	if inlineEdgesHere {
		k = a.Get(nodeID)
		edges.right += k.MarginRight + k.PaddingRight + k.BorderRight
	}
}

func recordOutOfFlowStatic(a *Arena, nodeID ObjectID, current *lineBox, bc *breakCtx, edges *inlineEdges) {
	k := a.Get(nodeID)
	x := bc.x0 + bc.xoff + current.w + k.MarginLeft
	if edges != nil {
		x += edges.left
	}
	k.StaticX, k.StaticY = x, bc.yTop
	k.flags |= flagOutOfFlow
	if k.Node == nil || !k.Node.Text() {
		return
	}
	textNode := k.Node
	if textNode.DataContent == "" {
		k.Node = nil
		return
	}
	textStyle := *k.Style
	textStyle.Position = style.PositionStatic
	k.Node = nil
	childID, child := a.Alloc()
	child.Node = textNode
	child.Style = &textStyle
	a.Link(nodeID, childID)
}
