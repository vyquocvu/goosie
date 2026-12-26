package layout

import (
	"image"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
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
	obj := a.Get(id)
	parentH := definiteH(a, obj.Parent)
	childH := parentH
	var replacedH float32
	if obj.Style != nil {
		if resolve {
			resolveBoxSizes(a, obj, containingW, parentH)
		}
		childH = definiteH(a, id)
		if obj.Style.Display == style.DisplayNone {
			obj.W = 0
			obj.H = 0
			return 0
		}
		if obj.Style.Display == style.DisplayTableColumn || obj.Style.Display == style.DisplayTableColumnGroup {
			return 0
		}
		if hasSizeContainment(obj.Style) {
			if resolveBoxHeight(a, obj.Style, parentH) < 0 {
				obj.H = 0
			}
			if resolveBoxWidth(a, obj.Style, containingW) < 0 && obj.Style.WidthIntrinsic == style.IntrinsicSizeNone {
				obj.W = 0
			}
			return obj.H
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
	contentX := obj.X + obj.BorderLeft + obj.PaddingLeft
	contentY := obj.Y + obj.BorderTop + obj.PaddingTop
	contentW := obj.W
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
	obj.rowLines = 0
	y := float32(0)
	prevBottomMargin := marginSet{}
	firstChild := true
	var rowTop, rowCursor float32
	rowActive := false
	rowNowrap := noWrapStyle(obj.Style)
	var sm strutMetrics
	verticalBlock := false
	hasInlineRuns := flowsInlineContent(a, obj)
	var floatLead, floatTrail, floatBottom float32
	floatTop := float32(-1)
	lineBandTop := float32(-1)
	if obj.floatSeedHas {
		floatTop = obj.floatSeedTop
	}
	obj.floatSeedHas = false
	floatBottomL, floatBottomR := obj.floatSeedL, obj.floatSeedR
	obj.floatSeedL, obj.floatSeedR = 0, 0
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
	var rowKids []ObjectID
	closeRow := func() {
		if !rowActive {
			return
		}
		if len(rowKids) > 0 {
			a.Get(id).rowLines++
		}
		st := a.Get(id).Style
		if st != nil && (st.TextAlign == style.TextAlignCenter || st.TextAlign == style.TextAlignRight) {
			spare := contentW - rowCursor
			if spare > 0 {
				extra := float32(0)
				if st.TextAlign == style.TextAlignCenter {
					extra = spare / 2
				} else {
					extra = spare
				}
				for _, rk := range rowKids {
					shiftSubtree(a, rk, extra, 0)
				}
			}
		}
		boxes := make([]runDemand, len(rowKids))
		for i, rk := range rowKids {
			boxes[i] = atomicDemand(boxOfAtomic(a, rk, sm), sm)
		}
		fr := lineExtent(sm, boxes, a.lineUsesStrut(boxes))
		for i, rk := range rowKids {
			if d := fr.atomicTop(boxes[i].box); d != 0 {
				shiftSubtree(a, rk, 0, d)
			}
		}
		rowKids = rowKids[:0]
		if bottom := rowTop + fr.height; bottom > y {
			y = bottom
		}
		if rowTop > lineBandTop {
			lineBandTop = rowTop
		}
		rowActive = false
		rowTop = 0
		rowCursor = 0
	}
	if ContentVisibilitySkipped(a, obj) {
		if obj.Style.Width < 0 && obj.Style.ContainIntrinsicWidth > 0 {
			obj.W = obj.Style.ContainIntrinsicWidth
		}
		if obj.Style.Height < 0 && obj.Style.ContainIntrinsicHeight > 0 {
			obj.H = obj.Style.ContainIntrinsicHeight
			y = obj.H
		}
	} else if pass, kind, ok := lookupPass(obj.Style); ok {
		a.PassCounts[kind]++
		y = pass(a, id, containingW)
	} else if cards := multicolCards(a, obj, childH); len(cards) > 0 {
		a.PassCounts[FCBlockFlow]++
		y = layoutMulticolCards(a, id, cards, contentX, contentY, contentW)
	} else if verticalBlockEligible(a, id, obj) {
		a.PassCounts[FCBlockFlow]++
		y = layoutVerticalBlockFlow(a, id, containingW, childH)
		verticalBlock = true
	} else {
		a.PassCounts[FCBlockFlow]++
		for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone {
				continue
			}
			if isBlock(k) || holdsBlockContent(a, kid) {
				if isOutOfFlow(k.Style) {
					resolveBoxSizes(a, k, contentW, childH)
					k = a.Get(kid)
					k.StaticX = contentX + k.MarginLeft
					k.StaticY = contentY + y + prevBottomMargin.value() + k.MarginTop
					k.flags |= flagOutOfFlow
					continue
				}
				if skipsDetailsContent(obj, k) {
					resolveBoxSizes(a, k, contentW, childH)
					k = a.Get(kid)
					k.X = contentX
					k.Y = contentY + y
					blockInto(a, kid, contentW)
					if !blockifiesChildren(a.Get(kid).Style) {
						inlineInto(a, kid)
					}
					continue
				}
				if k.Style.Float != style.FloatNone {
					closeRow()
					resolveBoxSizes(a, k, contentW, childH)
					k = a.Get(kid)
					if k.Style.MarginLeftAuto {
						k.MarginLeft = 0
					}
					if k.Style.MarginRightAuto {
						k.MarginRight = 0
					}
					extra := k.PaddingLeft + k.PaddingRight + k.BorderLeft + k.BorderRight
					if resolveBoxWidth(a, k.Style, contentW) < 0 {
						blockInto(a, kid, contentW)
						k = a.Get(kid)
						if k.W <= 0 {
							k.W = maxFlexMeasureWidth - k.PaddingLeft - k.PaddingRight - k.BorderLeft - k.BorderRight
							if k.W < 0 {
								k.W = 0
							}
							k = a.Get(kid)
						}
						if !blockifiesChildren(a.Get(kid).Style) {
							clearInlineLaidOut(a, kid)
							inlineInto(a, kid)
						}
						k = a.Get(kid)
						var w float32
						hasExtent := false
						if sx, right, ok := inlineExtent(a, kid); ok {
							w = right - sx
							if w < 0 {
								w = 0
							}
							hasExtent = true
						} else if mw := itemMaxContentW(a, kid); mw > 0 {
							w = mw
							hasExtent = true
						}
						if hasExtent && k.Style != nil && !flexWritingVertical(k.Style) &&
							k.Style.WidthIntrinsic == style.IntrinsicSizeNone &&
							(k.Style.Display == style.DisplayFlex || k.Style.Display == style.DisplayInlineFlex) &&
							!flexMainIsColumn(k.Style) {
							avail := contentW - k.MarginLeft - k.MarginRight - extra
							if avail < 0 {
								avail = 0
							}
							if w > avail {
								w = avail
								if minW := inlineMinWidth(a, kid, contentW); w < minW {
									w = minW
								}
							}
						}
						clearInlineLaidOut(a, kid)
						if ps := k.Style; ps != nil && (ps.Display == style.DisplayTable || ps.Display == style.DisplayInlineTable) {
							w = k.W
							hasExtent = true
						}
						if hasExtent {
							k.W = w
							k = a.Get(kid)
							clampWidth(a, k, contentW)
							k = a.Get(kid)
						}
					}
					boxW := k.W + extra
					if boxW > contentW {
						boxW = contentW
					}
					outer := k.MarginLeft + boxW + k.MarginRight
					floatY := y
					if lineBandTop >= 0 {
						floatY = lineBandTop
					}
					if f := clearanceFloor(k.Style, floatBottomL, floatBottomR); f > floatY {
						floatY = f
						if f >= floatBottomL {
							floatLead = 0
						}
						if f >= floatBottomR {
							floatTrail = 0
						}
					}
					if floatLead+outer+floatTrail > contentW {
						if floatBottom > floatY {
							floatY = floatBottom
						}
						floatLead, floatTrail = 0, 0
					}
					if floatTop > floatY {
						floatY = floatTop
					}
					if floatY > floatTop {
						floatTop = floatY
					}
					if k.Style.Float == style.FloatLeft {
						k.X = contentX + floatLead + k.MarginLeft
						floatLead += outer
					} else {
						k.X = contentX + contentW - floatTrail - k.MarginRight - boxW
						floatTrail += outer
					}
					k.Y = contentY + floatY + k.MarginTop
					floatX, floatYPos := k.X, k.Y
					blockIntoSized(a, kid, boxW)
					if !blockifiesChildren(a.Get(kid).Style) {
						inlineInto(a, kid)
					}
					placed := a.Get(kid)
					if placed.X != floatX || placed.Y != floatYPos {
						shiftSubtree(a, kid, floatX-placed.X, floatYPos-placed.Y)
						placed = a.Get(kid)
					}
					usedBoxW := placed.W + placed.PaddingLeft + placed.PaddingRight + placed.BorderLeft + placed.BorderRight
					if usedBoxW > boxW {
						grown := usedBoxW - boxW
						if placed.Style.Float == style.FloatRight {
							shiftSubtree(a, kid, -grown, 0)
							floatTrail += grown
						} else {
							floatLead += grown
						}
						placed = a.Get(kid)
					} else if usedBoxW < boxW && placed.Style.Float == style.FloatRight {
						shrunk := boxW - usedBoxW
						shiftSubtree(a, kid, shrunk, 0)
						floatTrail -= shrunk
						placed = a.Get(kid)
					}
					bottom := floatY + placed.MarginTop + placed.BorderH() + placed.MarginBottom
					if bottom > floatBottom {
						floatBottom = bottom
					}
					if placed.Style != nil {
						switch placed.Style.Float {
						case style.FloatLeft:
							if bottom > floatBottomL {
								floatBottomL = bottom
							}
						case style.FloatRight:
							if bottom > floatBottomR {
								floatBottomR = bottom
							}
						}
					}
					continue
				}
				if atomicInlineLevel(k.Style) {
					if hasInlineRuns {
						closeRow()
						continue
					}
					resolveBoxSizes(a, k, contentW, childH)
					k = a.Get(kid)
					extra := k.PaddingLeft + k.PaddingRight + k.BorderLeft + k.BorderRight
					intrinsicControl := isIntrinsicSizedControl(k.Node)
					if intrinsicControl {
						if w, h, ok := replacedSize(a, k, contentW); ok {
							if resolveBoxWidth(a, k.Style, contentW) < 0 {
								k.W = w
							}
							if resolveBoxHeight(a, k.Style, childH) < 0 {
								k.H = h
							}
						}
					}
					shrink := resolveBoxWidth(a, k.Style, contentW) < 0 && !intrinsicControl
					var srcX, measureX, measureY, contentExtent float32
					measured, shrank := false, false
					if shrink {
						measureX, measureY = k.X, k.Y
						blockInto(a, kid, contentW)
						inlineInto(a, kid)
						k = a.Get(kid)
						if k.Style != nil && k.Style.AspectRatio > 0 && k.H > 0 {
							k.W = k.H * k.Style.AspectRatio
							clampWidth(a, k, contentW)
							k = a.Get(kid)
						} else if sx, right, ok := inlineExtent(a, kid); ok {
							contentExtent = right - sx
							if contentExtent < 0 {
								contentExtent = 0
							}
							srcX, measured = sx, true
							k.W = contentExtent
							k = a.Get(kid)
							clampWidth(a, k, contentW)
							k = a.Get(kid)
						} else if w := blockMaxContentW(a, kid); w > 0 {
							k = a.Get(kid)
							if k.Style != nil && k.Style.Display == style.DisplayInlineTable {
								if avail := contentW - k.MarginLeft - k.MarginRight - extra; avail >= 0 && w > avail {
									w = avail
								}
							}
							k.W = w
							clampWidth(a, k, contentW)
							k = a.Get(kid)
							clearInlineLaidOut(a, kid)
							shrank = true
						}
					}
					boxW := k.W + extra
					if !rowNowrap && rowActive && rowCursor+k.MarginLeft+boxW+k.MarginRight > contentW {
						closeRow()
					}
					if !rowActive {
						rowActive = true
						rowTop = y
						if st := a.Get(id).Style; st != nil {
							asc, desc, strutLine := fontHeights(a.Metrics, st.FontSize, st.FontSlot(), st.LineHeight)
							sm = ofStrut(asc, desc, strutLine,
								faceXHeight(a.Metrics, st.FontSize, st.FontSlot()), st.FontSize)
						}
					}
					k.X = contentX + rowCursor + k.MarginLeft
					k.Y = contentY + rowTop + k.MarginTop
					k.flags |= flagRowPlaced
					rowKids = append(rowKids, kid)
					if measured {
						shiftInlineContent(a, kid, k.X+k.BorderLeft+k.PaddingLeft-srcX, k.Y-measureY)
						for c := a.Get(kid).FirstKid; c != 0; c = a.Get(c).NextSibling {
							if isBlock(a.Get(c)) {
								shiftSubtree(a, c, k.X-measureX, k.Y-measureY)
							}
						}
						k = a.Get(kid)
					} else {
						own := contentW
						if shrank {
							own = boxW + k.MarginLeft + k.MarginRight
						}
						blockInto(a, kid, own)
						inlineInto(a, kid)
						k = a.Get(kid)
					}
					rowCursor += k.MarginLeft + boxW + k.MarginRight
					continue
				}
				if kid == fieldsetLegend {
					closeRow()
					resolveBoxSizes(a, k, contentW, childH)
					avail := contentW - k.MarginLeft - k.MarginRight - k.PaddingLeft - k.PaddingRight - k.BorderLeft - k.BorderRight
					if avail < 0 {
						avail = 0
					}
					minW, maxW := measureInlineContent(a, kid)
					w := maxW
					if w < minW {
						w = minW
					}
					if w > avail {
						w = avail
					}
					host := a.Get(id)
					k = a.Get(kid)
					k.W = w
					k.X = contentX + k.MarginLeft
					k.Y = host.Y
					blockIntoSized(a, kid, contentW)
					if !blockifiesChildren(a.Get(kid).Style) {
						inlineInto(a, kid)
					}
					k = a.Get(kid)
					advance := (k.Y - contentY) + k.BorderH() + host.PaddingTop
					shifted := false
					for prior := a.Get(id).FirstKid; prior != 0 && prior != kid; prior = a.Get(prior).NextSibling {
						pk := a.Get(prior)
						if pk.Style == nil || pk.Style.Display == style.DisplayNone || isOutOfFlow(pk.Style) || pk.Style.Float != style.FloatNone {
							continue
						}
						if !isBlock(pk) && !holdsBlockContent(a, prior) && !atomicInlineLevel(pk.Style) {
							continue
						}
						shiftSubtree(a, prior, 0, advance)
						shifted = true
					}
					if shifted {
						y += advance
					} else {
						y = advance
					}
					prevBottomMargin = carryBottom(a, kid)
					firstChild = false
					continue
				}
				closeRow()
				resolveBoxSizes(a, k, contentW, childH)
				if !isFlowBlock(k) {
					k.W = contentW - k.MarginLeft - k.MarginRight - k.PaddingLeft - k.PaddingRight - k.BorderLeft - k.BorderRight
					if k.W < 0 {
						k.W = 0
					}
				}

				var topMargin marginSet
				if firstChild {
					firstChild = false
					if collapsesThroughTop(a, obj) && !isOutOfFlow(k.Style) {
						topMargin = marginSet{}
					} else {
						topMargin = carryTop(a, kid)
					}
				} else {
					topMargin = combineMargins(prevBottomMargin, carryTop(a, kid))
				}
				if f := clearanceFloor(k.Style, floatBottomL, floatBottomR); f > 0 && y+topMargin.value() < f {
					y = f - topMargin.value()
				}
				blockifiedInline := k.Style.Display.IsInlineContainer() && holdsBlockContent(a, kid)
				lead := float32(0)
				avail := contentW
				if startsNewFC(a, k) && !blockifiedInline && !isFlowFloat(k.Style) && !isOutOfFlow(k.Style) {
					intrBuf := borrowFloatIntrusions()
					intrs := collectFloatIntrusionsInto(a, id, *intrBuf)
					*intrBuf = intrs
					if len(intrs) > 0 {
						bc := breakCtx{contentW: contentW, x0: contentX, in: intrs}
						h := k.BorderH()
						if h <= 0 {
							h = 1
						}
						top := contentY + y + topMargin.value()
						if l, av := bc.spanAt(top, h); av > 0 && (l > 0 || av < contentW) {
							lead, avail = l, av
						}
						if resolveBoxWidth(a, k.Style, contentW) >= 0 {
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
								y = bottom - contentY - topMargin.value()
								top = bottom
								l, av := bc.spanAt(top, h)
								lead, avail = l, av
							}
						}
					}
					releaseFloatIntrusions(intrBuf)
				}
				k.X = contentX + lead + k.MarginLeft + centerBlockChildLead(obj, k, avail)
				k.Y = contentY + y + topMargin.value()
				if !startsNewFC(a, k) || blockifiedInline {
					childTop := k.Y + k.BorderTop + k.PaddingTop - contentY
					k.floatSeedL = floatBottomL - childTop
					if k.floatSeedL < 0 {
						k.floatSeedL = 0
					}
					k.floatSeedR = floatBottomR - childTop
					if k.floatSeedR < 0 {
						k.floatSeedR = 0
					}
					if floatTop >= 0 {
						k.floatSeedHas = true
						k.floatSeedTop = floatTop - childTop
						if k.floatSeedTop < 0 {
							k.floatSeedTop = 0
						}
					}
				}
				blockInto(a, kid, avail)
				if !blockifiesChildren(a.Get(kid).Style) {
					inlineInto(a, kid)
				}
				k = a.Get(kid)
				if obj.Style != nil && obj.Style.Display == style.DisplayInline && !flexWritingVertical(obj.Style) {
					shareIBSplitFirstChunk(a, obj, kid, topMargin.value())
					k = a.Get(kid)
				}
				if k.flags&flagAnonymous != 0 {
					if k.lineBandHas {
						anonTop := k.Y + k.BorderTop + k.PaddingTop - contentY
						if top := anonTop + k.lineBandTop; top > lineBandTop {
							lineBandTop = top
						}
					}
				} else {
					lineBandTop = -1
				}
				if !startsNewFC(a, k) || blockifiedInline {
					childTop := k.Y + k.BorderTop + k.PaddingTop - contentY
					if b := childTop + k.floatBottomL; b > floatBottomL {
						floatBottomL = b
					}
					if b := childTop + k.floatBottomR; b > floatBottomR {
						floatBottomR = b
					}
					if k.floatTop >= 0 {
						if b := childTop + k.floatTop; floatTop < 0 || b > floatTop {
							floatTop = b
						}
					}
				}
				if selfCollapsingBox(a, kid) {
					prevBottomMargin = topMargin
				} else {
					y = (k.Y - contentY) + k.BorderH()
					prevBottomMargin = carryBottom(a, kid)
				}
			}
		}
		closeRow()
		if floatBottom > y && startsNewFC(a, a.Get(id)) {
			y = floatBottom
		}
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
			strings.TrimSpace(obj.Node.DataContent) != "" && !isTableStructure(obj.Style) {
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

func shareIBSplitFirstChunk(a *Arena, parent *Object, kid ObjectID, topMargin float32) {
	if parent.PrevSibling == 0 || parent.FirstKid != kid {
		return
	}
	prev := a.Get(parent.PrevSibling)
	chunk := a.Get(kid)
	if prev == nil || chunk == nil || prev.flags&flagAnonymous == 0 || chunk.flags&flagAnonymous == 0 {
		return
	}
	ph := prev.BorderH()
	if ph <= 0 || chunk.BorderH() <= 0 {
		return
	}
	if d := chunk.BorderH() - ph; d > 0.5 || d < -0.5 {
		return
	}
	if d := (chunk.Y - topMargin) - (prev.Y + ph); d > 0.5 || d < -0.5 {
		return
	}
	px0, _, px1, _, pok := inlineFragmentBounds(a, parent.PrevSibling)
	cx0, _, cx1, _, cok := inlineFragmentBounds(a, kid)
	if !pok || !cok {
		return
	}
	spaceW := ibSplitSpaceW(a, parent.PrevSibling, kid)
	dx := float32(0)
	if parent.Style != nil && parent.Style.Direction == "rtl" {
		dx = (px0 - spaceW) - cx1
	} else {
		dx = (px1 + spaceW) - cx0
	}
	shiftSubtree(a, kid, dx, prev.Y-chunk.Y)
}

func ibSplitSpaceW(a *Arena, prevID, kidID ObjectID) float32 {
	if !edgeTextSpace(a, prevID, true) && !edgeTextSpace(a, kidID, false) {
		return 0
	}
	st := a.Get(prevID).Style
	if st == nil {
		st = a.Get(kidID).Style
	}
	if st == nil {
		return 0
	}
	return measureWord(" ", st.FontSize, a.Metrics, st.FontSlot(), st.LetterSpacing)
}

func edgeTextSpace(a *Arena, id ObjectID, last bool) bool {
	var found *Object
	var walk func(ObjectID)
	walk = func(pid ObjectID) {
		for c := a.Get(pid).FirstKid; c != 0; c = a.Get(c).NextSibling {
			co := a.Get(c)
			if co.Node != nil && co.Node.Text() {
				if last || found == nil {
					found = co
				}
				continue
			}
			walk(c)
		}
	}
	walk(id)
	if found == nil || found.Node == nil {
		return false
	}
	s := found.Node.DataContent
	if s == "" {
		return false
	}
	b := s[0]
	if last {
		b = s[len(s)-1]
	}
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func verticalBlockEligible(a *Arena, id ObjectID, obj *Object) bool {
	if obj == nil || obj.Style == nil || !flexWritingVertical(obj.Style) {
		return false
	}
	s := obj.Style
	if s.AspectRatio > 0 {
		return false
	}
	if s.Display.IsInlineContainer() && !holdsBlockContent(a, id) {
		return false
	}
	if isReplacedElement(obj) || isTableStructure(s) {
		return false
	}
	if inlineVerticalEligible(a, id) {
		return false
	}
	hasBlock := false
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone {
			continue
		}
		if k.Style.Float != style.FloatNone {
			return false
		}
		if isOutOfFlow(k.Style) && obj.Style.Display != style.DisplayInline {
			return false
		}
		if k.Style.Display == style.DisplayInlineBlock {
			return false
		}
		if isBlock(k) || holdsBlockContent(a, kid) {
			hasBlock = true
		}
	}
	return hasBlock
}

func vertCollapsesThroughSide(a *Arena, obj *Object, sideRight bool) bool {
	if obj.Style == nil {
		return false
	}
	blockifiedInline := obj.Style.Display.IsInlineContainer() && holdsBlockObject(a, obj)
	if startsNewFC(a, obj) && !blockifiedInline {
		return false
	}
	s := obj.Style
	if sideRight {
		ubw := s.UsedBorderWidths()
		return !edgeDeclared(ubw[1]) && !edgeDeclared(s.PaddingRight)
	}
	ubw := s.UsedBorderWidths()
	return !edgeDeclared(ubw[3]) && !edgeDeclared(s.PaddingLeft)
}

func vertAdjoiningBlockChild(a *Arena, obj *Object, sideRight bool) ObjectID {
	seekLast := false
	if flexWritingVertical(obj.Style) {
		seekLast = verticalBlockReverse(obj.Style) != sideRight
	}
	var first, last ObjectID
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if excludedFromMarginCollapse(k) || isWhitespaceText(k) || skipsDetailsContent(obj, k) {
			continue
		}
		if !(isFlowBlock(k) || (k.Style.Display.IsInlineContainer() && holdsBlockContent(a, kid))) {
			return 0
		}
		if first == 0 {
			first = kid
		}
		last = kid
		if !seekLast {
			return first
		}
	}
	if seekLast {
		return last
	}
	return first
}

func vertSelfCollapsing(a *Arena, id ObjectID) bool {
	obj := a.Get(id)
	if obj == nil || obj.Style == nil || obj.BorderW() > 0 {
		return false
	}
	if obj.Node != nil && obj.Node.Text() && strings.TrimSpace(obj.Node.DataContent) != "" {
		return false
	}
	s := obj.Style
	if isOutOfFlow(s) || s.Float != style.FloatNone {
		return false
	}
	if s.Width >= 0 || s.WidthCalc.Set || isPctLength(s.Width) || s.AspectRatio > 0 {
		return false
	}
	if !vertCollapsesThroughSide(a, obj, true) || !vertCollapsesThroughSide(a, obj, false) {
		return false
	}
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if excludedFromMarginCollapse(k) || isWhitespaceText(k) || skipsDetailsContent(obj, k) {
			continue
		}
		if !isFlowBlock(k) && !(k.Style != nil && k.Style.Display.IsInlineContainer() && holdsBlockContent(a, kid)) {
			return false
		}
		if !vertSelfCollapsing(a, kid) {
			return false
		}
	}
	return true
}

func vertCarrySideMargin(a *Arena, id ObjectID, sideRight bool) float32 {
	obj := a.Get(id)
	if obj.Style == nil {
		return 0
	}
	sideVal := func(o *Object, right bool) float32 {
		var v, resolved float32
		if right {
			v, resolved = o.Style.MarginRight, o.MarginRight
		} else {
			v, resolved = o.Style.MarginLeft, o.MarginLeft
		}
		if isPctLength(v) {
			return resolved
		}
		return carryMargin(v)
	}
	m := sideVal(obj, sideRight)
	if vertSelfCollapsing(a, id) {
		other := sideVal(obj, !sideRight)
		m = collapseMargin(m, other)
		if kid := vertAdjoiningBlockChild(a, obj, sideRight); kid != 0 {
			m = collapseMargin(m, vertCarrySideMargin(a, kid, sideRight))
		}
		return m
	}
	if !vertCollapsesThroughSide(a, obj, sideRight) {
		return m
	}
	if kid := vertAdjoiningBlockChild(a, obj, sideRight); kid != 0 {
		m = collapseMargin(m, vertCarrySideMargin(a, kid, sideRight))
	}
	return m
}

func verticalFitContentW(a *Arena, id ObjectID) float32 {
	obj := a.Get(id)
	blockW := float32(0)
	hasBlockKid := false
	allShrunk := true
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone || isOutOfFlow(k.Style) || k.Style.Float != style.FloatNone {
			continue
		}
		if !isBlock(k) && !holdsBlockContent(a, kid) {
			continue
		}
		hasBlockKid = true
		outer := k.MarginLeft + k.BorderW() + k.MarginRight
		if outer >= maxFlexMeasureWidth {
			allShrunk = false
		}
		if outer > blockW {
			blockW = outer
		}
	}
	if hasBlockKid && allShrunk && blockW > 0 {
		return blockW
	}
	if sx, right, ok := inlineExtent(a, id); ok && right > sx {
		return right - sx
	}
	if mw := itemMaxContentW(a, id); mw > 0 {
		return mw
	}
	return blockW
}

func layoutVerticalBlockFlow(a *Arena, id ObjectID, containingW, childH float32) float32 {
	obj := a.Get(id)
	reverse := verticalBlockReverse(obj.Style)
	contentX := obj.X + obj.BorderLeft + obj.PaddingLeft
	contentY := obj.Y + obj.BorderTop + obj.PaddingTop
	contentW := obj.W
	if contentW <= 0 && resolveBoxWidth(a, obj.Style, containingW) < 0 {
		contentW = containingW - obj.BorderLeft - obj.PaddingLeft - obj.PaddingRight - obj.BorderRight
	}
	if contentW < 0 {
		contentW = 0
	}
	containerH := definiteH(a, id)
	hasDefH := containerH >= 0
	contentH := obj.H
	if hasDefH {
		contentH = containerH
	}
	x := float32(0)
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
	if fieldsetLegend != 0 {
		if reverse {
			x = -(obj.BorderRight + obj.PaddingRight)
		} else {
			x = -(obj.BorderLeft + obj.PaddingLeft)
		}
	}
	prevEndMargin := float32(0)
	firstChild := true
	maxInline := float32(0)
	var placed []ObjectID
	order := make([]ObjectID, 0, 4)
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		order = append(order, kid)
	}
	if fieldsetLegend != 0 {
		reordered := make([]ObjectID, 0, len(order))
		reordered = append(reordered, fieldsetLegend)
		for _, kid := range order {
			if kid != fieldsetLegend {
				reordered = append(reordered, kid)
			}
		}
		order = reordered
	}
	for _, kid := range order {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone {
			continue
		}
		if !isBlock(k) && !holdsBlockContent(a, kid) {
			continue
		}
		if isOutOfFlow(k.Style) || k.Style.Float != style.FloatNone {
			continue
		}
		resolveBoxSizes(a, k, contentW, childH)
		k = a.Get(kid)
		if hasDefH {
			s := k.Style
			oldPadL, oldPadR := k.PaddingLeft, k.PaddingRight
			oldPadT, oldPadB := k.PaddingTop, k.PaddingBottom
			oldWExtra := k.MarginLeft + k.MarginRight + oldPadL + oldPadR
			if !s.MarginLeftAuto {
				k.MarginLeft = marginPctLen(a, s.MarginLeft, contentH)
			}
			if !s.MarginRightAuto {
				k.MarginRight = marginPctLen(a, s.MarginRight, contentH)
			}
			k.MarginTop = flexMarginTop(a, s, contentH)
			k.MarginBottom = flexMarginBottom(a, s, contentH)
			k.PaddingTop = pctLen(a, s.PaddingTop, contentH)
			k.PaddingBottom = pctLen(a, s.PaddingBottom, contentH)
			k.PaddingLeft = pctLen(a, s.PaddingLeft, contentH)
			k.PaddingRight = pctLen(a, s.PaddingRight, contentH)
			if resolveBoxWidth(a, s, contentW) < 0 && !s.Display.IsInlineContainer() && k.flags&flagFlexSized == 0 {
				k.W -= (k.MarginLeft + k.MarginRight + k.PaddingLeft + k.PaddingRight) - oldWExtra
				if k.W < 0 {
					k.W = 0
				}
				clampWidth(a, k, contentW)
			} else if s.BoxSizing == style.BoxSizingBorderBox && resolveBoxWidth(a, s, contentW) >= 0 {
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
			k = a.Get(kid)
		}
		sizedByPass := blockifiesChildren(k.Style) || isTableStructure(k.Style)
		if hasDefH && (!sizedByPass || k.Style.Display == style.DisplayFlex) && flexWritingVertical(k.Style) && k.Style.AspectRatio == 0 && resolveBoxHeight(a, k.Style, childH) < 0 {
			h := contentH - k.MarginTop - k.MarginBottom - k.PaddingTop - k.PaddingBottom - k.BorderTop - k.BorderBottom
			if h < 0 {
				h = 0
			}
			k.H = h
			k.DefiniteH = h
		}
		if !sizedByPass && !verticalWidthWaived(a, kid, k) && resolveBoxWidth(a, k.Style, contentW) < 0 {
			extra := k.PaddingLeft + k.PaddingRight + k.BorderLeft + k.BorderRight
			measureW := maxFlexMeasureWidth - extra
			if measureW < 0 {
				measureW = 0
			}
			k.X, k.Y = contentX, contentY
			k.W = measureW
			k = a.Get(kid)
			blockIntoSized(a, kid, maxFlexMeasureWidth)
			if !blockifiesChildren(a.Get(kid).Style) {
				inlineInto(a, kid)
			}
			k = a.Get(kid)
			var w float32
			if flexWritingVertical(k.Style) {
				w = k.W
				if w <= 0 || w >= measureW {
					w = verticalMaxContentBlock(a, kid)
				}
			} else {
				w = verticalFitContentW(a, kid)
				if avail := contentW - k.MarginLeft - k.MarginRight; w > avail {
					w = avail
					if w < 0 {
						w = 0
					}
				}
			}
			clearInlineLaidOut(a, kid)
			k = a.Get(kid)
			if w > 0 && w < measureW {
				k.W = w
			} else if w <= 0 {
				k.W = 0
			}
			clampWidth(a, k, contentW)
			k = a.Get(kid)
		}
		var startMargin float32
		if firstChild {
			firstChild = false
			if vertCollapsesThroughSide(a, obj, reverse) {
				startMargin = 0
			} else {
				startMargin = vertCarrySideMargin(a, kid, reverse)
			}
		} else {
			startMargin = collapseMargin(prevEndMargin, vertCarrySideMargin(a, kid, reverse))
		}
		cursor := x + startMargin
		k = a.Get(kid)
		var desiredLeft float32
		if reverse {
			desiredLeft = contentX + contentW - cursor - k.BorderW()
		} else {
			desiredLeft = contentX + cursor
		}
		k.X = desiredLeft
		k.Y = contentY + k.MarginTop
		placed = append(placed, kid)
		containW := contentW
		if bw := k.BorderW(); bw > 0 {
			containW = bw
		}
		blockIntoSized(a, kid, containW)
		if !blockifiesChildren(a.Get(kid).Style) {
			inlineInto(a, kid)
		}
		k = a.Get(kid)
		if reverse {
			if dx := contentX + contentW - cursor - (k.X + k.BorderW()); dx != 0 {
				shiftSubtree(a, kid, dx, 0)
				k = a.Get(kid)
			}
		} else if k.X != desiredLeft {
			shiftSubtree(a, kid, desiredLeft-k.X, 0)
			k = a.Get(kid)
		}
		x = cursor + k.BorderW()
		if vertSelfCollapsing(a, kid) {
			prevEndMargin = 0
		} else {
			prevEndMargin = vertCarrySideMargin(a, kid, !reverse)
		}
		if outer := k.MarginTop + k.BorderH() + k.MarginBottom; outer > maxInline {
			maxInline = outer
		}
	}
	blockExtent := x
	if len(placed) > 0 && !vertCollapsesThroughSide(a, obj, !reverse) {
		blockExtent += prevEndMargin
	}
	obj = a.Get(id)
	if definiteH(a, id) < 0 {
		obj.H = maxInline
	}
	if !verticalWidthWaived(a, id, obj) {
		obj.W = blockExtent
		clampWidth(a, obj, containingW)
		obj = a.Get(id)
		if reverse {
			if dx := obj.W - contentW; dx != 0 {
				for _, pid := range placed {
					shiftSubtree(a, pid, dx, 0)
				}
			}
		}
	}
	return blockExtent
}

func imposedHeightAffectsContent(a *Arena, id ObjectID) bool {
	obj := a.Get(id)
	if obj == nil || obj.Style == nil {
		return false
	}
	switch obj.Style.Display {
	case style.DisplayFlex, style.DisplayInlineFlex:
		return flexMainIsColumn(obj.Style)
	case style.DisplayGrid, style.DisplayInlineGrid:
		return true
	}
	return false
}

func hasStretchHeightDependency(a *Arena, id ObjectID) bool {
	obj := a.Get(id)
	if obj == nil || obj.Style == nil {
		return false
	}
	s := obj.Style
	depending := func(val float32, calc style.DeferredLength) bool {
		return isPctLength(val) || calc.FuncHasPercent()
	}
	if s.HeightStretch || depending(s.Height, s.HeightCalc) ||
		depending(s.MinHeight, s.MinHeightCalc) ||
		depending(s.MaxHeight, s.MaxHeightCalc) ||
		s.MarginTop == style.MarginAuto || s.MarginBottom == style.MarginAuto {
		return true
	}
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		ko := a.Get(kid)
		if ko == nil || ko.Style == nil || ko.Style.Display == style.DisplayNone {
			continue
		}
		ks := ko.Style
		if ks.HeightStretch || depending(ks.Height, ks.HeightCalc) ||
			depending(ks.MinHeight, ks.MinHeightCalc) ||
			depending(ks.MaxHeight, ks.MaxHeightCalc) {
			return true
		}
		if (ks.Display == style.DisplayFlex || ks.Display == style.DisplayInlineFlex ||
			ks.Display == style.DisplayGrid || ks.Display == style.DisplayInlineGrid) &&
			hasStretchHeightDependency(a, kid) {
			return true
		}
	}
	return false
}

func isPctFixedTable(s *style.ComputedStyle) bool {
	return s != nil && (s.Display == style.DisplayTable || s.Display == style.DisplayInlineTable) && s.TableLayout == "fixed" && isPctLength(s.Width)
}

func flexPctFixedTableW(a *Arena, id ObjectID, containerW float32) float32 {
	best := float32(-1)
	if obj := a.Get(id); isPctFixedTable(obj.Style) {
		if w := resolvePct(obj.Style.Width, containerW); w >= 0 {
			outer := w
			if obj.Style.BoxSizing != style.BoxSizingBorderBox {
				outer += obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight
			}
			if outer > best {
				best = outer
			}
		}
	}
	var walk func(cid ObjectID, trail float32)
	walk = func(cid ObjectID, trail float32) {
		for kid := a.Get(cid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone || isOutOfFlow(k.Style) || k.Style.Float != style.FloatNone {
				continue
			}
			if isPctFixedTable(k.Style) {
				w := resolvePct(k.Style.Width, containerW)
				if w < 0 {
					continue
				}
				outer := w
				if k.Style.BoxSizing != style.BoxSizingBorderBox {
					outer += k.PaddingLeft + k.PaddingRight + k.BorderLeft + k.BorderRight
				}
				if total := trail + k.MarginLeft + k.MarginRight + outer; total > best {
					best = total
				}
				continue
			}
			if !isBlock(k) || atomicInlineLevel(k.Style) || blockifiesChildren(k.Style) {
				continue
			}
			if k.Style.WidthCalc.Set || k.Style.Width >= 0 || isPctLength(k.Style.Width) {
				continue
			}
			walk(kid, trail+k.MarginLeft+k.BorderLeft+k.PaddingLeft+k.MarginRight+k.BorderRight+k.PaddingRight)
		}
	}
	walk(id, 0)
	return best
}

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
				k.Node.DataContent = ""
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

func flexContentBasisIndefiniteH(a *Arena, obj *Object) bool {
	if obj == nil || obj.Style == nil || obj.Parent == 0 {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(obj.Style.FlexBasisRaw), "content") {
		return false
	}
	parent := a.Get(obj.Parent)
	if parent == nil || parent.Style == nil {
		return false
	}
	if parent.Style.Display != style.DisplayFlex && parent.Style.Display != style.DisplayInlineFlex {
		return false
	}
	if !flexMainIsColumn(parent.Style) {
		return false
	}
	if parent.DefiniteH >= 0 {
		return false
	}
	return resolveBoxHeight(a, parent.Style, definiteH(a, parent.Parent)) < 0
}

func flexRatio(a *Arena, it *Object) float32 {
	if it == nil || it.Style == nil {
		return 0
	}
	if it.Style.AspectRatio > 0 {
		return it.Style.AspectRatio
	}
	if it.Node == nil || !it.Node.Element() {
		return 0
	}
	if it.GeneratedImage {
		if src, ok := it.Image.(image.Image); ok {
			bounds := src.Bounds()
			if bounds.Dx() > 0 && bounds.Dy() > 0 {
				return float32(bounds.Dx()) / float32(bounds.Dy())
			}
		}
	}
	var w, h float32
	if a.NaturalSizes != nil {
		if ns, ok := a.NaturalSizes[it.Node.ID]; ok && !ns.Fallback && !ns.NoRatio {
			w, h = ns.W, ns.H
		}
	}
	if w <= 0 || h <= 0 {
		aw := attrPx(it.Node.GetAttribute("width"))
		ah := attrPx(it.Node.GetAttribute("height"))
		if aw > 0 && ah > 0 {
			w, h = aw, ah
		}
	}
	if (w <= 0 || h <= 0) && it.Node.Data == "svg" {
		if sw, sh, ok := svgContentSize(a, it, a.ViewportW); ok && sw > 0 && sh > 0 {
			w, h = sw, sh
		}
	}
	if w > 0 && h > 0 {
		return w / h
	}
	return 0
}

func flexIntrinsicContentH(a *Arena, it *Object) float32 {
	if it == nil || it.Node == nil || !it.Node.Element() {
		return 0
	}
	if it.Style != nil && hasSizeContainment(it.Style) {
		return 0
	}
	if it.GeneratedImage {
		if src, ok := it.Image.(image.Image); ok {
			bounds := src.Bounds()
			if bounds.Dy() > 0 {
				return float32(bounds.Dy())
			}
		}
	}
	if a.NaturalSizes != nil {
		if ns, ok := a.NaturalSizes[it.Node.ID]; ok && !ns.Fallback && ns.H > 0 {
			return ns.H
		}
	}
	if ah := attrPx(it.Node.GetAttribute("height")); ah > 0 {
		return ah
	}
	if it.Node.Data == "svg" {
		if _, sh, ok := svgContentSize(a, it, a.ViewportW); ok && sh > 0 {
			return sh
		}
	}
	switch it.Node.Data {
	case "img", "svg", "video", "canvas", "iframe":
		return 150
	}
	return 0
}

func flexClampContentH(a *Arena, it *Object, h, containingH float32) float32 {
	s := it.Style
	if s == nil {
		return h
	}
	minH := resolveBoxMinHeight(a, s, containingH)
	maxH := resolveBoxMaxHeight(a, s, containingH)
	if s.BoxSizing == style.BoxSizingBorderBox {
		extra := it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom
		if minH >= 0 {
			minH -= extra
		}
		if maxH >= 0 {
			maxH -= extra
		}
	}
	if maxH >= 0 && h > maxH {
		h = maxH
	}
	if minH > 0 && h < minH {
		h = minH
	}
	if h < 0 {
		h = 0
	}
	return h
}

func flexClampContentW(a *Arena, it *Object, w, containingW float32) float32 {
	s := it.Style
	if s == nil {
		return w
	}
	minW := resolveMinWidthFor(a, it, containingW)
	maxW := resolveMaxWidthFor(a, it, containingW)
	if s.BoxSizing == style.BoxSizingBorderBox {
		extra := it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight
		if minW >= 0 {
			minW -= extra
		}
		if maxW >= 0 {
			maxW -= extra
		}
	}
	if maxW >= 0 && w > maxW {
		w = maxW
	}
	if minW > 0 && w < minW {
		w = minW
	}
	if w < 0 {
		w = 0
	}
	return w
}

func flexReplacedCrossH(a *Arena, it *Object, mainContentW, containingH float32) (float32, bool) {
	if it == nil || it.Style == nil {
		return 0, false
	}
	s := it.Style
	if s.Height >= 0 || s.HeightCalc.Set || isPctLength(s.Height) {
		return 0, false
	}
	ratio := flexRatio(a, it)
	if ratio <= 0 {
		return 0, false
	}
	if mainContentW < 0 {
		mainContentW = 0
	}
	return flexClampContentH(a, it, mainContentW/ratio, containingH), true
}

func flexReplacedCrossW(a *Arena, it *Object, mainContentH, containingW float32) (float32, bool) {
	if it == nil || it.Style == nil {
		return 0, false
	}
	s := it.Style
	if s.Width >= 0 || s.WidthCalc.Set || isPctLength(s.Width) {
		return 0, false
	}
	ratio := flexRatio(a, it)
	if ratio <= 0 {
		return 0, false
	}
	if mainContentH < 0 {
		mainContentH = 0
	}
	return flexClampContentW(a, it, mainContentH*ratio, containingW), true
}

func clampFlexMainH(a *Arena, it *Object, basis, containingH float32) float32 {
	if it == nil || it.Style == nil {
		return basis
	}
	s := it.Style
	maxH := resolveBoxMaxHeight(a, s, containingH)
	minH := resolveBoxMinHeight(a, s, containingH)
	if s.BoxSizing != style.BoxSizingBorderBox {
		extra := it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom
		if maxH >= 0 {
			maxH += extra
		}
		if minH >= 0 {
			minH += extra
		}
	}
	if maxH >= 0 && basis > maxH {
		basis = maxH
	}
	if minH > 0 && basis < minH {
		basis = minH
	}
	if basis < 0 {
		basis = 0
	}
	return basis
}

func flexIsStretch(s *style.ComputedStyle, alignItems string) bool {
	if s == nil {
		return false
	}
	n := flexAlignName(s, alignItems)
	return n == "" || n == "stretch" || n == "normal"
}

func verticalLineBlockExtentStretched(a *Arena, id ObjectID, contentH float32, definiteCross bool, alignItems string, containingH float32) float32 {
	it := a.Get(id)
	if it == nil || it.Style == nil || !flexWritingVertical(it.Style) || !definiteCross || !flexIsStretch(it.Style, alignItems) {
		return verticalLineBlockExtent(a, id)
	}
	h, ok := flexRowCrossContentH(a, it, contentH, definiteCross, alignItems, containingH)
	if !ok {
		return verticalLineBlockExtent(a, id)
	}
	state := setPctBase(a, h, -1)
	w := verticalLineBlockExtent(a, id)
	restorePctBase(a, state)
	return w
}

func rowCrossExplicitHeight(a *Arena, it *Object, s *style.ComputedStyle, contentH float32, definiteCross bool) (float32, bool) {
	if s == nil {
		return 0, false
	}
	var h float32
	ok := false
	switch {
	case s.HeightCalc.Set:
		if !definiteCross || contentH < 0 {
			return 0, false
		}
		if v, resolved := s.HeightCalc.Resolve(contentH, a.ViewportW, a.ViewportH); resolved {
			h, ok = v, true
		}
	case s.Height >= 0:
		h, ok = s.Height, true
	case isPctLength(s.Height):
		if !definiteCross || contentH < 0 {
			return 0, false
		}
		h, ok = resolvePct(s.Height, contentH), true
	}
	if !ok {
		return 0, false
	}
	if s.BoxSizing == style.BoxSizingBorderBox {
		h -= it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom
	}
	if h < 0 {
		h = 0
	}
	return flexClampContentH(a, it, h, contentH), true
}

func flexRowCrossContentH(a *Arena, it *Object, contentH float32, definiteCross bool, alignItems string, containingH float32) (float32, bool) {
	s := it.Style
	if s == nil {
		return 0, false
	}
	var h float32
	ok := false
	switch {
	case s.HeightCalc.Set:
		if v, resolved := s.HeightCalc.Resolve(pctBaseV(a, containingH), a.ViewportW, a.ViewportH); resolved {
			h, ok = v, true
			if s.BoxSizing == style.BoxSizingBorderBox {
				h -= it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom
			}
		}
	case s.Height >= 0 || isPctLength(s.Height):
		if v := resolveBoxHeight(a, s, containingH); v >= 0 {
			h, ok = v, true
			if s.BoxSizing == style.BoxSizingBorderBox {
				h -= it.PaddingTop + it.PaddingBottom + it.BorderTop + it.BorderBottom
			}
		}
	}
	if !ok && flexIsStretch(s, alignItems) && definiteCross && !s.MarginTopAuto && !s.MarginBottomAuto {
		mTop := flexMarginTop(a, s, a.ViewportW)
		mBottom := flexMarginBottom(a, s, a.ViewportW)
		h = contentH - it.PaddingTop - it.PaddingBottom - it.BorderTop - it.BorderBottom - mTop - mBottom
		if h < 0 {
			h = 0
		}
		ok = true
	}
	if !ok {
		if nat := flexIntrinsicContentH(a, it); nat > 0 {
			h, ok = nat, true
		}
	}
	if !ok {
		return 0, false
	}
	return flexClampContentH(a, it, h, containingH), true
}

func flexRowTransferredMainW(a *Arena, it *Object, contentH float32, definiteCross bool, alignItems string, containingH, contentW float32) (float32, float32, bool) {
	if it == nil || it.Style == nil {
		return 0, 0, false
	}
	s := it.Style
	if s.Width >= 0 || s.WidthCalc.Set || isPctLength(s.Width) {
		return 0, 0, false
	}
	ratio := flexRatio(a, it)
	if ratio <= 0 {
		return 0, 0, false
	}
	h, ok := flexRowCrossContentH(a, it, contentH, definiteCross, alignItems, containingH)
	if !ok {
		return 0, 0, false
	}
	w := flexClampContentW(a, it, h*ratio, contentW)
	return w, h, true
}

func flexColumnCrossContentW(a *Arena, it *Object, contentW float32, alignItems string) (float32, bool) {
	s := it.Style
	if s == nil {
		return 0, false
	}
	var w float32
	ok := false
	switch {
	case s.WidthCalc.Set:
		if v, resolved := s.WidthCalc.Resolve(pctBase(a, contentW), a.ViewportW, a.ViewportH); resolved {
			w, ok = v, true
			if s.BoxSizing == style.BoxSizingBorderBox {
				w -= it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight
			}
		}
	case s.Width >= 0 || isPctLength(s.Width):
		if v := resolveBoxWidth(a, s, contentW); v >= 0 {
			w, ok = v, true
			if s.BoxSizing == style.BoxSizingBorderBox {
				w -= it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight
			}
		}
	}
	if !ok && flexIsStretch(s, alignItems) && !s.MarginLeftAuto && !s.MarginRightAuto {
		w = contentW - it.PaddingLeft - it.PaddingRight - it.BorderLeft - it.BorderRight
		if w < 0 {
			w = 0
		}
		ok = true
		if it.Parent != 0 && hasIntrinsicRatio(it) && flexRatio(a, it) > 0 {
			if ps := a.Get(it.Parent).Style; ps != nil && flexWritingVertical(ps) && ps.Width < 0 && !isPctLength(ps.Width) && !ps.WidthCalc.Set {
				if rw, _, rok := replacedSize(a, it, contentW); rok && rw > 0 {
					w = rw
				}
			}
		}
	}
	if !ok {
		return 0, false
	}
	return flexClampContentW(a, it, w, contentW), true
}

func flexColumnReplacedContentH(a *Arena, it *Object, contentW float32, alignItems string) (float32, bool) {
	if it == nil || it.Style == nil {
		return 0, false
	}
	if ratio := flexRatio(a, it); ratio > 0 {
		if crossW, ok := flexColumnCrossContentW(a, it, contentW, alignItems); ok {
			return flexClampContentH(a, it, crossW/ratio, -1), true
		}
	}
	if nat := flexIntrinsicContentH(a, it); nat > 0 {
		return flexClampContentH(a, it, nat, -1), true
	}
	if it.Style.AspectRatio > 0 {
		return 0, true
	}
	return 0, false
}

func flexColumnTransferredMainH(a *Arena, it *Object, contentW float32, alignItems string) (float32, float32, bool) {
	if it == nil || it.Style == nil {
		return 0, 0, false
	}
	s := it.Style
	if s.Height >= 0 || s.HeightCalc.Set || isPctLength(s.Height) {
		return 0, 0, false
	}
	crossW, ok := flexColumnCrossContentW(a, it, contentW, alignItems)
	if !ok {
		return 0, 0, false
	}
	ratio := flexRatio(a, it)
	if ratio <= 0 {
		return 0, 0, false
	}
	h := flexClampContentH(a, it, crossW/ratio, -1)
	return h, crossW, true
}

func flexStretchTransferW(a *Arena, it *Object, containingW, contentW, defH float32) (float32, bool) {
	if it.Node == nil {
		return 0, false
	}
	switch it.Node.Data {
	case "img", "svg", "video", "canvas":
	default:
		return 0, false
	}
	rw, rh, ok := replacedSize(a, it, containingW)
	if !ok || rw <= 0 || rh <= 0 {
		return 0, false
	}
	w := defH * rw / rh
	if maxW := resolveMaxWidthFor(a, it, contentW); maxW >= 0 && w > maxW {
		w = maxW
	}
	if minW := resolveMinWidthFor(a, it, contentW); minW >= 0 && w < minW {
		w = minW
	}
	return w, true
}

func flexBasisIntrinsicW(a *Arena, id ObjectID, kind style.IntrinsicSize, containingW float32) float32 {
	obj := a.Get(id)
	if obj == nil {
		return 0
	}
	if obj.Style != nil && flexWritingVertical(obj.Style) {
		return clampIntrinsicContentWidth(a, obj, verticalMaxContentBlock(a, id))
	}
	return intrinsicSizeWidth(a, obj, kind, containingW)
}

func clampFlexBasis(a *Arena, obj *Object, basis, containingW float32) float32 {
	s := obj.Style
	if s == nil {
		return basis
	}
	extra := float32(0)
	if s.BoxSizing != style.BoxSizingBorderBox {
		ubw := s.UsedBorderWidths()
		extra = pctLen(a, s.PaddingLeft, containingW) + pctLen(a, s.PaddingRight, containingW) + ubw[1] + ubw[3]
	}
	if maxW := pctLen(a, s.MaxWidth, containingW); maxW >= 0 {
		maxW += extra
		if basis > maxW {
			basis = maxW
		}
	}
	if minW := pctLen(a, s.MinWidth, containingW); minW >= 0 {
		minW += extra
		if basis < minW {
			basis = minW
		}
	}
	if basis < 0 {
		basis = 0
	}
	return basis
}

func flexDefiniteCross(a *Arena, obj *Object, contentH float32) bool {
	if contentH <= 0 || obj == nil || obj.Style == nil {
		return false
	}
	if obj.DefiniteH >= 0 {
		return true
	}
	containingH := definiteH(a, obj.Parent)
	if resolveBoxHeight(a, obj.Style, containingH) >= 0 {
		return true
	}
	minH := resolveBoxMinHeight(a, obj.Style, containingH)
	if minH <= 0 {
		return false
	}
	if obj.Style.BoxSizing == style.BoxSizingBorderBox &&
		obj.PaddingTop+obj.PaddingBottom+obj.BorderTop+obj.BorderBottom > 0 {
		return false
	}
	return contentH <= minH+0.5
}

func flexContentBounds(a *Arena, obj *Object, containingW float32) (float32, float32) {
	s := obj.Style
	if s == nil {
		return 0, -1
	}
	lo := resolveMinWidthFor(a, obj, containingW)
	hi := resolveMaxWidthFor(a, obj, containingW)
	if s.BoxSizing == style.BoxSizingBorderBox {
		extra := obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight
		if lo >= 0 {
			lo -= extra
		}
		if hi >= 0 {
			hi -= extra
		}
	}
	if s.Width < 0 && !s.WidthCalc.Set && !isPctLength(s.Width) {
		if ratio := flexRatio(a, obj); ratio > 0 {
			vertExtra := float32(0)
			if s.BoxSizing == style.BoxSizingBorderBox {
				vertExtra = obj.PaddingTop + obj.PaddingBottom + obj.BorderTop + obj.BorderBottom
			}
			if minH := resolveBoxMinHeight(a, s, -1) - vertExtra; minH > 0 {
				v := minH * ratio
				if hi >= 0 && v > hi {
					v = hi
				}
				if v > lo {
					lo = v
				}
			}
			if maxH := resolveBoxMaxHeight(a, s, -1); maxH >= 0 {
				maxH -= vertExtra
				if maxH < 0 {
					maxH = 0
				}
				if v := maxH * ratio; (hi < 0 || v < hi) && v >= lo {
					hi = v
				}
			}
		}
	}
	return lo, hi
}

func isCollapsedFlexText(k *Object) bool {
	return k != nil && k.Node == nil && k.FirstKid == 0 && k.Style != nil && k.Style.Display == style.DisplayInline
}

func anonymousOnlyWhitespace(a *Arena, id ObjectID) bool {
	k := a.Get(id)
	if k.flags&flagAnonymous == 0 {
		return false
	}
	for kid := k.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		c := a.Get(kid)
		if c.Style != nil && c.Style.Display == style.DisplayNone {
			continue
		}
		if c.Node != nil && c.Node.Text() {
			if strings.TrimSpace(c.Node.DataContent) != "" {
				return false
			}
			continue
		}
		if c.Node != nil && c.Node.Element() {
			if c.Style != nil && isOutOfFlow(c.Style) {
				continue
			}
			return false
		}
		if !anonymousOnlyWhitespace(a, kid) {
			return false
		}
	}
	return true
}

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

func flexMargin(v float32) float32 {
	if v == style.MarginAuto {
		return 0
	}
	return v
}

func flexMarginTop(a *Arena, s *style.ComputedStyle, base float32) float32 {
	if s.MarginTopAuto {
		return 0
	}
	return marginPctLen(a, s.MarginTop, base)
}

func flexMarginBottom(a *Arena, s *style.ComputedStyle, base float32) float32 {
	if s.MarginBottomAuto {
		return 0
	}
	return marginPctLen(a, s.MarginBottom, base)
}

func flexMarginLeft(a *Arena, s *style.ComputedStyle, base float32) float32 {
	if s.MarginLeftAuto {
		return 0
	}
	return marginPctLen(a, s.MarginLeft, base)
}

func flexMarginRight(a *Arena, s *style.ComputedStyle, base float32) float32 {
	if s.MarginRightAuto {
		return 0
	}
	return marginPctLen(a, s.MarginRight, base)
}

func physicalJustify(justify string, reverse bool) (string, bool) {
	switch justify {
	case "left":
		return "flex-start", false
	case "right":
		return "flex-end", false
	}
	return justify, reverse
}

func distributeFlex(justify string, reverse bool, remaining, gap float32, n int) (lead, trackGap float32) {
	switch justify {
	case "start", "self-start", "normal", "stretch":
		justify = "flex-start"
	case "end", "self-end":
		justify = "flex-end"
	}
	if remaining < 0 {
		switch justify {
		case "space-between":
			justify = "flex-start"
		case "space-around", "space-evenly":
			justify = "center"
		}
	}
	if reverse {
		switch justify {
		case "", "flex-start":
			justify = "flex-end"
		case "flex-end":
			justify = "flex-start"
		}
	}
	trackGap = gap
	switch justify {
	case "flex-end":
		lead = remaining
	case "center":
		lead = remaining / 2
	case "space-between":
		if n > 1 {
			trackGap += remaining / float32(n-1)
		} else if reverse {
			lead = remaining
		}
	case "space-around":
		per := remaining / float32(n)
		lead = per / 2
		trackGap += per
	case "space-evenly":
		per := remaining / float32(n+1)
		lead = per
		trackGap += per
	}
	return
}

func alignContentMode(v string, wrapReverse bool) string {
	switch v {
	case "start":
		if wrapReverse {
			return "flex-end"
		}
		return "flex-start"
	case "end":
		if wrapReverse {
			return "flex-start"
		}
		return "flex-end"
	}
	return v
}

func flexFieldsetAutoSized(obj *Object) bool {
	if obj == nil || obj.Node == nil || obj.Node.Data != "fieldset" || obj.Style == nil {
		return false
	}
	s := obj.Style
	return s.Height < 0 && !s.HeightCalc.Set && !isPctLength(s.Height) && !s.HeightStretch && !s.HeightContentSized
}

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
				k.Node.DataContent = ""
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
			for _, i := range line {
				items[i].basis = max(items[i].basis, items[i].minAutoMain)
				items[i].basis = clampFlexMainH(a, a.Get(items[i].id), items[i].basis, containerH)
			}
		} else {
			for _, i := range line {
				items[i].basis = max(items[i].basis, items[i].minAutoMain)
				items[i].basis = clampFlexMainH(a, a.Get(items[i].id), items[i].basis, containerH)
			}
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

func fitContentCrossW(a *Arena, id ObjectID, contentX, contentY, avail float32, alignItems string) (float32, bool) {
	s := a.Get(id).Style
	if s == nil || s.Width >= 0 || isPctLength(s.Width) {
		return 0, false
	}
	align := flexAlignName(s, alignItems)
	switch normalizeAxis(align) {
	case "center", "flex-start", "flex-end":
	default:
		return 0, false
	}
	return probeCrossW(a, id, contentX, contentY, avail)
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
		if text && k.W <= 0 && k.BorderW() <= 0 && strings.TrimSpace(k.Node.DataContent) == "" {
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
				if isSpaceWord(k.Node.DataContent) {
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
	text := k.Node.DataContent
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
	text := k.Node.DataContent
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
	if obj.Node != nil && obj.Node.Text() && strings.TrimSpace(obj.Node.DataContent) != "" {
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
		return measureWord(obj.Node.DataContent, obj.Style.FontSize, a.Metrics, obj.Style.FontSlot(), obj.Style.LetterSpacing)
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
				if isSpaceWord(k.Node.DataContent) && run == 0 && shouldCollapseWhitespace(k) {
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

func rowFlexContentMaxInner(a *Arena, containerID, kid ObjectID, k *Object, inner float32) float32 {
	if isPctFixedTable(k.Style) && inner < maxFlexMeasureWidth {
		inner = maxFlexMeasureWidth
	}
	if own := declaredOuterW(k.Style); own > inner {
		inner = own
	}
	if inner <= 0 && isReplacedElement(k) {
		if k.Style.Width < 0 {
			if intrinsicW, _, ok := replacedSize(a, k, a.ViewportW); ok {
				inner = intrinsicW
			}
		}
		if inner <= 0 {
			inner = k.W
		}
	}
	if k.Style != nil && k.Style.Height < 0 && !k.Style.HeightCalc.Set && !isPctLength(k.Style.Height) {
		if dh := definiteH(a, containerID); dh >= 0 {
			if ratio := flexRatio(a, k); ratio > 0 {
				if w := dh * ratio; w > inner {
					inner = w
				}
			}
		}
	}
	return inner
}

func flexIntrinsicPaddingBorderW(a *Arena, s *style.ComputedStyle) float32 {
	if s == nil {
		return 0
	}
	ubw := s.UsedBorderWidths()
	return pctLen(a, s.PaddingLeft, a.ViewportW) + pctLen(a, s.PaddingRight, a.ViewportW) + ubw[1] + ubw[3]
}

func flexIntrinsicMinInner(a *Arena, kid ObjectID, k *Object) float32 {
	s := k.Style
	if s == nil {
		return 0
	}
	extra := flexIntrinsicPaddingBorderW(a, s)
	if s.MinWidthIntrinsic != style.IntrinsicSizeNone {
		v := intrinsicSizeWidth(a, k, s.MinWidthIntrinsic, -1)
		if v < 0 {
			return 0
		}
		return v
	}
	if s.MinWidthAuto {
		if minMain, ok := inputPercentAutoMinMain(a, k, false); ok {
			if minMain < 0 {
				return 0
			}
			return minMain
		}
		if hasSizeContainment(s) || s.ScrollsX() {
			return 0
		}
		floor := inlineMinWidth(a, kid, a.ViewportW)
		if w := resolveBoxWidth(a, s, -1); w >= 0 {
			if s.BoxSizing == style.BoxSizingBorderBox {
				w -= extra
			}
			if w < floor {
				floor = w
			}
		}
		if floor < 0 {
			floor = 0
		}
		return floor
	}
	if v := resolveBoxMinWidth(a, s, -1); v >= 0 {
		if s.BoxSizing == style.BoxSizingBorderBox {
			v -= extra
		}
		if v < 0 {
			return 0
		}
		return v
	}
	return 0
}

func flexIntrinsicMaxInner(a *Arena, k *Object) float32 {
	s := k.Style
	if s == nil {
		return -1
	}
	v := resolveMaxWidthFor(a, k, -1)
	if v < 0 {
		return -1
	}
	if s.BoxSizing == style.BoxSizingBorderBox {
		v -= flexIntrinsicPaddingBorderW(a, s)
	}
	if v < 0 {
		return 0
	}
	return v
}

func flexIntrinsicBaseInner(a *Arena, kid ObjectID, k *Object, maxInner float32) float32 {
	s := k.Style
	if s == nil {
		return 0
	}
	extra := flexIntrinsicPaddingBorderW(a, s)
	base := float32(-1)
	switch {
	case s.FlexBasisIntrinsic != style.IntrinsicSizeNone:
		base = flexBasisIntrinsicW(a, kid, s.FlexBasisIntrinsic, -1)
	case strings.EqualFold(strings.TrimSpace(s.FlexBasisRaw), "content"):
		base = maxInner
	case s.FlexBasis >= 0:
		base = s.FlexBasis
		if s.BoxSizing == style.BoxSizingBorderBox {
			base -= extra
		}
	case isPctLength(s.FlexBasis):
		base = maxInner
	default:
		if w := resolveBoxWidth(a, s, -1); w >= 0 {
			base = w
			if s.BoxSizing == style.BoxSizingBorderBox {
				base -= extra
			}
		} else {
			base = maxInner
		}
	}
	if base < 0 {
		base = 0
	}
	return base
}

func clampFlexIntrinsicInner(val, minMain, maxMain float32) float32 {
	if maxMain >= 0 && val > maxMain {
		val = maxMain
	}
	if minMain >= 0 && val < minMain {
		val = minMain
	}
	if val < 0 {
		val = 0
	}
	return val
}

func flexIntrinsicExtraY(a *Arena, s *style.ComputedStyle) float32 {
	if s == nil {
		return 0
	}
	ubw := s.UsedBorderWidths()
	return pctLen(a, s.PaddingTop, a.ViewportW) + pctLen(a, s.PaddingBottom, a.ViewportW) + ubw[0] + ubw[2]
}

func columnFlexDefiniteContentH(a *Arena, id ObjectID) float32 {
	obj := a.Get(id)
	if obj == nil || obj.Style == nil {
		return -1
	}
	if obj.DefiniteH >= 0 {
		return obj.DefiniteH
	}
	h := resolveBoxHeight(a, obj.Style, definiteH(a, obj.Parent))
	if h < 0 {
		return -1
	}
	if obj.Style.BoxSizing == style.BoxSizingBorderBox {
		h -= flexIntrinsicExtraY(a, obj.Style)
	}
	if h < 0 {
		h = 0
	}
	return h
}

func probeIntrinsicContentH(a *Arena, id ObjectID, containingW float32) float32 {
	state := setPctBase(a, -1, -1)
	defer restorePctBase(a, state)
	saved := saveSubtreePositions(a, id)
	defer restoreSubtreePositions(a, saved)
	blockInto(a, id, containingW)
	if !blockifiesChildren(a.Get(id).Style) {
		clearInlineLaidOut(a, id)
		inlineInto(a, id)
	}
	h := a.Get(id).H
	clearInlineLaidOut(a, id)
	return h
}

func columnFlexIntrinsicMainOuterH(a *Arena, kid ObjectID, k *Object, crossInner, containerH float32) float32 {
	s := k.Style
	if s == nil {
		return 0
	}
	extraY := flexIntrinsicExtraY(a, s)
	margins := flexMarginTop(a, s, a.ViewportW) + flexMarginBottom(a, s, a.ViewportW)
	var content float32 = -1
	borderBox := s.BoxSizing == style.BoxSizingBorderBox
	if k.Node != nil && k.Node.Text() {
		lineH, _ := runHeights(a.Metrics, s.FontSize, s.FontSlot(), s.LineHeight)
		content = lineH
	} else {
		basisContent := strings.EqualFold(strings.TrimSpace(s.FlexBasisRaw), "content")
		switch {
		case s.FlexBasisIntrinsic != style.IntrinsicSizeNone:
		case s.FlexBasis >= 0:
			content = s.FlexBasis
			if borderBox {
				content -= extraY
			}
		case isPctLength(s.FlexBasis):
			content = pctLenV(a, s.FlexBasis, containerH)
			if content >= 0 && borderBox {
				content -= extraY
			}
		case basisContent:
		case !flexWritingVertical(s):
			if v := resolveBoxHeight(a, s, containerH); v >= 0 {
				content = v
				if borderBox {
					content -= extraY
				}
			}
		}
		if content < 0 && s.FlexBasisIntrinsic == style.IntrinsicSizeNone && !flexWritingVertical(s) {
			if ratio := flexRatio(a, k); ratio > 0 {
				cross := crossInner
				if w := resolveBoxWidth(a, s, -1); w >= 0 {
					cross = w
					if borderBox {
						cross -= flexIntrinsicPaddingBorderW(a, s)
					}
				} else if s.WidthIntrinsic != style.IntrinsicSizeNone {
					cross = intrinsicSizeWidth(a, k, s.WidthIntrinsic, -1)
				}
				cross = flexClampContentW(a, k, cross, -1)
				if cross >= 0 {
					content = cross / ratio
				}
			}
		}
		if content < 0 {
			lead, trail := intrinsicHorizontalEdges(a, k)
			content = probeIntrinsicContentH(a, kid, crossInner+lead+trail)
			if content <= 0 {
				if nat := flexIntrinsicContentH(a, k); nat > 0 {
					content = nat
				}
			}
		}
	}
	if content < 0 {
		content = 0
	}
	outer := content + extraY
	if maxH := resolveBoxMaxHeight(a, s, containerH); maxH >= 0 {
		if !borderBox {
			maxH += extraY
		}
		if outer > maxH {
			outer = maxH
		}
	}
	if minH := resolveBoxMinHeight(a, s, containerH); minH > 0 {
		if !borderBox {
			minH += extraY
		}
		if outer < minH {
			outer = minH
		}
	}
	if outer < 0 {
		outer = 0
	}
	return outer + margins
}

func columnFlexMaxContentW(a *Arena, id ObjectID) float32 {
	obj := a.Get(id)
	type columnIntrinsicItem struct {
		kid        ObjectID
		inner      float32
		crossOuter float32
		mainOuter  float32
		order      int
	}
	var items []columnIntrinsicItem
	maxW := float32(0)
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone || k.Style.Visibility == "collapse" || isOutOfFlow(k.Style) || childlessAnonymous(k) || isCollapsedFlexText(k) || anonymousOnlyWhitespace(a, kid) {
			continue
		}
		var inner float32
		if k.Node != nil && k.Node.Text() {
			if strings.TrimSpace(k.Node.DataContent) == "" || isSpaceWord(k.Node.DataContent) {
				continue
			}
			inner = measureWord(k.Node.DataContent, k.Style.FontSize, a.Metrics, k.Style.FontSlot(), k.Style.LetterSpacing)
		} else {
			inner = maxContentW(a, kid, true)
			if own := declaredOuterW(k.Style); own > inner {
				inner = own
			}
			if inner <= 0 && isReplacedElement(k) {
				if k.Style.Width < 0 {
					if intrinsicW, _, ok := replacedSize(a, k, a.ViewportW); ok {
						inner = intrinsicW
					}
				}
				if inner <= 0 {
					inner = k.W
				}
			}
		}
		lead, trail := intrinsicHorizontalEdges(a, k)
		crossOuter := lead + inner + trail
		items = append(items, columnIntrinsicItem{kid: kid, inner: inner, crossOuter: crossOuter, order: k.Style.Order})
		if crossOuter > maxW {
			maxW = crossOuter
		}
	}
	wrap := obj.Style.FlexWrap == style.FlexWrapValue || obj.Style.FlexWrap == style.FlexWrapReverse
	containerH := float32(-1)
	if wrap {
		containerH = columnFlexDefiniteContentH(a, id)
	}
	if !wrap || containerH < 0 || len(items) == 0 {
		return maxW
	}
	for i := range items {
		items[i].mainOuter = columnFlexIntrinsicMainOuterH(a, items[i].kid, a.Get(items[i].kid), items[i].inner, containerH)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].order < items[j].order })
	if obj.Style.FlexDirection == style.FlexColumnReverse {
		for l, r := 0, len(items)-1; l < r; l, r = l+1, r-1 {
			items[l], items[r] = items[r], items[l]
		}
	}
	mainGap := resolveGapV(a, obj.Style.RowGap, containerH, true)
	crossGap := resolveGap(a, obj.Style.ColumnGap, 0, false)
	total := float32(0)
	used := float32(0)
	lineCross := float32(0)
	lineOpen := false
	lineCount := 0
	for i := range items {
		outer := items[i].mainOuter
		if lineOpen && used+mainGap+outer > containerH {
			total += lineCross
			lineCount++
			lineOpen = false
			used = 0
			lineCross = 0
		}
		if lineOpen {
			used += mainGap
		} else {
			lineOpen = true
		}
		used += outer
		if items[i].crossOuter > lineCross {
			lineCross = items[i].crossOuter
		}
	}
	if lineOpen {
		total += lineCross
		lineCount++
	}
	if lineCount > 1 {
		total += crossGap * float32(lineCount-1)
	}
	return total
}

func rowFlexMaxContent(a *Arena, id ObjectID) float32 {
	return rowFlexIntrinsic(a, id, false)
}

func rowFlexMinContent(a *Arena, id ObjectID) float32 {
	return rowFlexIntrinsic(a, id, true)
}

func rowFlexIntrinsic(a *Arena, id ObjectID, useMin bool) float32 {
	obj := a.Get(id)
	type flexIntrinsicItem struct {
		lead, trail float32
		gapBefore   float32
		base        float32
		maxContrib  float32
		minContrib  float32
		contrib     float32
		minMain     float32
		maxMain     float32
		grow        float32
		shrink      float32
		desired     float32
	}
	info := make([]flexIntrinsicItem, 0, 4)
	gap := resolveGap(a, obj.Style.ColumnGap, 0, false)
	totalGrow := float32(0)
	totalShrink := float32(0)
	hasPrev := false
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone || isOutOfFlow(k.Style) || childlessAnonymous(k) || isCollapsedFlexText(k) || anonymousOnlyWhitespace(a, kid) {
			continue
		}
		if k.Style.Visibility == "collapse" {
			continue
		}
		var it flexIntrinsicItem
		if k.Node != nil && k.Node.Text() {
			if strings.TrimSpace(k.Node.DataContent) == "" || isSpaceWord(k.Node.DataContent) {
				continue
			}
			inner := measureWord(k.Node.DataContent, k.Style.FontSize, a.Metrics, k.Style.FontSlot(), k.Style.LetterSpacing)
			lead, trail := intrinsicHorizontalEdges(a, k)
			it = flexIntrinsicItem{
				lead:       lead,
				trail:      trail,
				base:       inner,
				maxContrib: inner,
				minContrib: inner,
				contrib:    inner,
				minMain:    0,
				maxMain:    -1,
				grow:       k.Style.FlexGrow,
				shrink:     k.Style.FlexShrink,
			}
		} else {
			rawMax := maxContentW(a, kid, true)
			maxInner := rowFlexContentMaxInner(a, id, kid, k, rawMax)
			base := flexIntrinsicBaseInner(a, kid, k, maxInner)
			minContent := inlineMinWidth(a, kid, a.ViewportW)
			if pref := declaredOuterW(k.Style); pref > minContent {
				minContent = pref
			}
			lead, trail := intrinsicHorizontalEdges(a, k)
			contrib := maxInner
			if useMin {
				contrib = minContent
			}
			it = flexIntrinsicItem{
				lead:       lead,
				trail:      trail,
				base:       base,
				maxContrib: maxInner,
				minContrib: minContent,
				contrib:    contrib,
				minMain:    flexIntrinsicMinInner(a, kid, k),
				maxMain:    flexIntrinsicMaxInner(a, k),
				grow:       k.Style.FlexGrow,
				shrink:     k.Style.FlexShrink,
			}
		}
		if hasPrev {
			it.gapBefore = gap
		}
		hasPrev = true
		diff := it.contrib - it.base
		switch {
		case diff > 0:
			if it.grow >= 1 {
				it.desired = diff / it.grow
			} else {
				it.desired = diff * it.grow
			}
		case diff < 0:
			scaled := it.shrink * it.base
			if scaled > 0 {
				it.desired = diff / scaled
			} else {
				it.desired = float32(math.Inf(-1))
			}
		default:
			it.desired = 0
		}
		totalGrow += it.grow
		totalShrink += it.shrink
		info = append(info, it)
	}
	if len(info) == 0 {
		return 0
	}
	if useMin && obj.Style.FlexWrap != style.FlexNowrap {
		best := float32(0)
		for i := range info {
			it := &info[i]
			adjusted := it.contrib
			if it.grow == 0 && adjusted > it.base {
				adjusted = it.base
			}
			if it.shrink == 0 && adjusted < it.base {
				adjusted = it.base
			}
			adjusted = clampFlexIntrinsicInner(adjusted, it.minMain, it.maxMain)
			if outer := it.lead + adjusted + it.trail; outer > best {
				best = outer
			}
		}
		return best
	}
	chosen := info[0].desired
	for i := 1; i < len(info); i++ {
		if info[i].desired > chosen {
			chosen = info[i].desired
		}
	}
	if chosen > 0 && totalGrow < 1 {
		chosen /= totalGrow
	} else if chosen < 0 && !math.IsInf(float64(chosen), -1) && totalShrink < 1 {
		chosen *= totalShrink
	}
	run := float32(0)
	for i := range info {
		it := &info[i]
		var inner float32
		switch {
		case chosen > 0:
			inner = it.base + it.grow*chosen
		case chosen < 0:
			if it.shrink > 0 || (useMin && it.base >= maxFlexMeasureWidth) {
				inner = it.minContrib
			} else {
				inner = it.base
			}
		default:
			if useMin && it.desired < 0 && it.shrink > 0 {
				inner = it.minContrib
			} else {
				inner = it.base
			}
		}
		inner = clampFlexIntrinsicInner(inner, it.minMain, it.maxMain)
		run += it.gapBefore + it.lead + inner + it.trail
	}
	return run
}

func hasBlockChild(a *Arena, id ObjectID) bool {
	for kid := a.Get(id).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		if k := a.Get(kid); isBlock(k) {
			return true
		}
	}
	return false
}

func clearInlineLaidOut(a *Arena, id ObjectID) {
	obj := a.Get(id)
	obj.flags &^= flagInlineLaidOut
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style != nil && ((k.Node != nil && k.Node.Text()) || k.Style.Display.IsInlineContainer()) {
			k.X, k.Y, k.W, k.H = 0, 0, 0, 0
		}
		clearInlineLaidOut(a, kid)
	}
}

func reflowInlineWords(a *Arena, id ObjectID, finalW, baseX, baseY float32) (float32, bool) {
	if finalW <= 0 || flexWritingVertical(a.Get(id).Style) {
		return 0, false
	}
	var words []*Object
	supported := true
	var walk func(ObjectID)
	walk = func(cid ObjectID) {
		for kid := a.Get(cid).FirstKid; kid != 0 && supported; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone {
				continue
			}
			if k.Node != nil && k.Node.Text() {
				switch k.Style.WhiteSpace {
				case style.WhiteSpaceNowrap, style.WhiteSpacePre, style.WhiteSpacePrewrite, style.WhiteSpacePreline:
					supported = false
					return
				}
				words = append(words, k)
				continue
			}
			if isBlock(k) {
				supported = false
				return
			}
			walk(kid)
		}
	}
	walk(id)
	if !supported || len(words) == 0 {
		return 0, false
	}
	type reLine struct {
		from, to int
		h        float32
	}
	var lines []reLine
	cur := reLine{from: 0}
	x := float32(0)
	for i, wd := range words {
		if wd.W <= 0 {
			continue
		}
		leadingSpace := x == 0 && isSpaceWord(wd.Node.DataContent)
		if x > 0 && x+wd.W > finalW {
			cur.to = i
			lines = append(lines, cur)
			cur = reLine{from: i}
			x = 0
			leadingSpace = isSpaceWord(wd.Node.DataContent)
		}
		lh, _ := runHeights(a.Metrics, wd.Style.FontSize, wd.Style.FontSlot(), wd.Style.LineHeight)
		if lh > cur.h {
			cur.h = lh
		}
		if !leadingSpace {
			x += wd.W
		}
	}
	cur.to = len(words)
	lines = append(lines, cur)

	y := baseY
	total := float32(0)
	for _, ln := range lines {
		xx := baseX
		for _, wd := range words[ln.from:ln.to] {
			wd.X = xx
			wd.Y = y + (ln.h-wd.H)/2
			if !(xx == baseX && isSpaceWord(wd.Node.DataContent)) {
				xx += wd.W
			}
		}
		y += ln.h
		total += ln.h
	}
	return total, true
}

func shiftInlineContent(a *Arena, id ObjectID, dx, dy float32) {
	if dx == 0 && dy == 0 {
		return
	}
	obj := a.Get(id)
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if isBlock(k) && !atomicInlineLevel(k.Style) {
			shiftInlineContent(a, kid, dx, dy)
			continue
		}
		k.X += dx
		k.Y += dy
		shiftInlineContent(a, kid, dx, dy)
	}
}

func isIntrinsicSizedControl(n *dom.Node) bool {
	if n == nil || !n.Element() || n.Namespace != dom.NSHTML {
		return false
	}
	switch n.Data {
	case "input", "textarea", "select":
		return true
	case "button":
		return !controlHasElementChild(n)
	default:
		return false
	}
}

func ratioOnlyReplaced(a *Arena, obj *Object) bool {
	if a == nil || a.NaturalSizes == nil || obj == nil || obj.Node == nil {
		return false
	}
	if obj.Node.Data != "img" && !obj.IsImageInput() {
		return false
	}
	ns, ok := a.NaturalSizes[obj.Node.ID]
	return ok && ns.RatioOnly
}

func replacedTransfersWidth(obj *Object) bool {
	if obj == nil || obj.Node == nil || !obj.Node.Element() {
		return false
	}
	s := obj.Style
	if s == nil || s.AspectRatio > 0 {
		return false
	}
	switch obj.Node.Data {
	case "canvas", "video":
		return true
	}
	return false
}

func replacedSize(a *Arena, obj *Object, containingW float32) (w, h float32, ok bool) {
	s := obj.Style
	if s == nil || obj.Node == nil || !obj.Node.Element() {
		return 0, 0, false
	}
	if obj.Node.Data == "img" || obj.IsImageInput() {
		return imgContentSize(a, obj, containingW, replacedContainingH(a, obj))
	}
	if obj.Node.Data == "select" {
		w = closedSelectContentWidth(a, obj.Node, s)
		if lh, _ := runHeights(a.Metrics, s.FontSize, s.FontSlot(), s.LineHeight); lh > 0 {
			h = lh + 2
		}
		return w, h, true
	}
	if obj.Node.Data == "button" && !controlHasElementChild(obj.Node) {
		w = estimateTextWidth(a, s, normalizedControlLabel(renderedControlText(obj.Node)))
		if lh, _ := runHeights(a.Metrics, s.FontSize, s.FontSlot(), s.LineHeight); lh > 0 {
			h = lh
		} else {
			h = 15
		}
		return w, h, true
	}
	if obj.Node.Data == "svg" {
		return svgContentSize(a, obj, containingW)
	}
	if obj.Node.Data == "video" || obj.Node.Data == "canvas" {
		w, h = 300, 150
		if wAttr := obj.Node.GetAttribute("width"); wAttr != "" {
			if parsedW, err := strconv.ParseFloat(strings.TrimSuffix(wAttr, "px"), 32); err == nil && parsedW > 0 {
				w = float32(parsedW)
			}
		}
		if hAttr := obj.Node.GetAttribute("height"); hAttr != "" {
			if parsedH, err := strconv.ParseFloat(strings.TrimSuffix(hAttr, "px"), 32); err == nil && parsedH > 0 {
				h = float32(parsedH)
			}
		}
		return w, h, true
	}
	if obj.Node.Data == "audio" {
		if !obj.Node.HasAttribute("controls") && !obj.Node.HasAttribute("width") && !obj.Node.HasAttribute("height") {
			return 0, 0, true
		}
		w, h = 300, 32
		if wAttr := obj.Node.GetAttribute("width"); wAttr != "" {
			if parsedW, err := strconv.ParseFloat(strings.TrimSuffix(wAttr, "px"), 32); err == nil && parsedW > 0 {
				w = float32(parsedW)
			}
		}
		if hAttr := obj.Node.GetAttribute("height"); hAttr != "" {
			if parsedH, err := strconv.ParseFloat(strings.TrimSuffix(hAttr, "px"), 32); err == nil && parsedH > 0 {
				h = float32(parsedH)
			}
		}
		return w, h, true
	}
	if obj.Node.Data == "iframe" || (obj.Node.Data == "object" && obj.Node.HasAttribute("data")) {
		w, h = 300, 150
		if wAttr := obj.Node.GetAttribute("width"); wAttr != "" {
			if parsedW, err := strconv.ParseFloat(strings.TrimSuffix(wAttr, "px"), 32); err == nil && parsedW > 0 {
				w = float32(parsedW)
			}
		}
		if hAttr := obj.Node.GetAttribute("height"); hAttr != "" {
			if parsedH, err := strconv.ParseFloat(strings.TrimSuffix(hAttr, "px"), 32); err == nil && parsedH > 0 {
				h = float32(parsedH)
			}
		}
		if s.Width >= 0 {
			w = pctLen(a, s.Width, containingW)
		}
		if s.Height >= 0 && !isPctLength(s.Height) {
			h = s.Height
		}
		return w, h, true
	}
	if obj.Node.Data != "input" && obj.Node.Data != "textarea" {
		return 0, 0, false
	}
	if obj.Node.Data == "textarea" {
		advance := controlAverageAdvance(a, s)
		w = float32(math.Round(float64(float32(obj.Node.TextareaCols())*advance + textareaScrollbarAllowance)))
		if lh, _ := runHeights(a.Metrics, s.FontSize, s.FontSlot(), s.LineHeight); lh > 0 {
			h = lh
		} else {
			h = s.FontSize
		}
		h *= float32(obj.Node.TextareaRows())
		if w > 16384 {
			w = 16384
		}
		if h > 16384 {
			h = 16384
		}
		return w, h, true
	}
	switch strings.ToLower(obj.Node.GetAttribute("type")) {
	case "checkbox", "radio":
		return 13, 13, true
	case "range":
		return 129, 16, true
	case "submit", "reset", "button":
		var text string
		if obj.Node.HasAttribute("value") {
			text = obj.Node.GetAttribute("value")
		} else {
			switch strings.ToLower(obj.Node.GetAttribute("type")) {
			case "submit":
				text = "Submit"
			case "reset":
				text = "Reset"
			}
		}
		w = estimateTextWidth(a, s, text)
		if lh, _ := runHeights(a.Metrics, s.FontSize, s.FontSlot(), s.LineHeight); lh > 0 {
			h = lh
		} else {
			h = 15
		}
		return w, h, true
	case "", "text", "password", "email", "tel", "url", "search", "number":
	case "date", "time", "datetime-local", "datetime", "month", "week", "color", "file":
		switch strings.ToLower(obj.Node.GetAttribute("type")) {
		case "date":
			w, h = 119.328125, 17.328125
		case "time":
			w, h = 72, 20
		case "datetime-local", "datetime":
			w, h = 179.328125, 17.328125
		case "month":
			w, h = 149.328125, 17.328125
		case "week":
			w, h = 141.328125, 17.328125
		case "color":
			w, h = 44, 23
		case "file":
			w = 253
			h = 21
			if lh, _ := runHeights(a.Metrics, s.FontSize, s.FontSlot(), s.LineHeight); lh > 0 {
				h = lh + 6
			}
		}
		return w, h, true
	default:
		return 0, 0, false
	}
	avg := controlAverageAdvance(a, s)
	maxAdvance := avg + float32(math.Round(float64(s.FontSize*0.4)))
	if a.Metrics != nil {
		maxAdvance = float32(math.Floor(float64(controlGlyphAdvance(a, s, 'W'))))
	}
	w = float32(math.Round(float64(float32(obj.Node.InputSize())*avg + max(0, maxAdvance-avg))))
	if lh, _ := runHeights(a.Metrics, s.FontSize, s.FontSlot(), s.LineHeight); lh > 0 {
		h = lh
	}
	return w, h, true
}

const textareaScrollbarAllowance float32 = 16

func controlGlyphAdvance(a *Arena, s *style.ComputedStyle, r rune) float32 {
	if s == nil || s.FontSize <= 0 {
		return 0
	}
	if a.Metrics == nil {
		return s.FontSize / 2
	}
	sizePx := int32(s.FontSize)
	if sizePx <= 0 {
		return 0
	}
	advance := a.Metrics.GlyphAdvanceFixed(sizePx, r, s.FontSlot())
	if advance <= 0 {
		return s.FontSize / 2
	}
	return float32(advance) / 64 * s.FontSize / float32(sizePx)
}

func controlAverageAdvance(a *Arena, s *style.ComputedStyle) float32 {
	return float32(math.Round(float64(controlGlyphAdvance(a, s, 'x'))))
}

func closedSelectContentWidth(a *Arena, n *dom.Node, s *style.ComputedStyle) float32 {
	widest := float32(0)
	var walk func(*dom.Node)
	walk = func(cur *dom.Node) {
		if cur == nil {
			return
		}
		if cur.Element() && cur.Namespace == dom.NSHTML && cur.Data == "option" {
			label := cur.GetAttribute("label")
			if label == "" {
				label = cur.TextContent()
			}
			label = normalizedControlLabel(label)
			if width := estimateTextWidth(a, s, label); width > widest {
				widest = width
			}
		}
		for child := cur.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return float32(math.Ceil(float64(widest))) + 20
}

func normalizedControlLabel(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func controlHasElementChild(n *dom.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if !c.Element() {
			continue
		}
		switch strings.ToLower(c.Data) {
		case "style", "script", "template", "noscript":
			continue
		}
		return true
	}
	return false
}

func renderedControlText(n *dom.Node) string {
	var b strings.Builder
	var walk func(*dom.Node)
	walk = func(node *dom.Node) {
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			if c.Text() {
				b.WriteString(c.DataContent)
				continue
			}
			if c.Element() {
				switch strings.ToLower(c.Data) {
				case "style", "script", "template", "noscript", "head", "title", "meta", "link":
					continue
				}
			}
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func estimateTextWidth(a *Arena, s *style.ComputedStyle, text string) float32 {
	if text == "" || s == nil || s.FontSize <= 0 {
		return 0
	}
	if a != nil && a.Metrics != nil {
		if sm, ok := a.Metrics.(ShapeMetrics); ok {
			if _, advs, shaped := sm.ShapeTextFixed(int32(s.FontSize), text, s.FontSlot()); shaped {
				var shapedPen float64
				for _, adv := range advs {
					shapedPen += float64(adv) / 64
				}
				return float32(shapedPen + float64(s.LetterSpacing*float32(len([]rune(text)))) + float64(s.WordSpacing*float32(strings.Count(text, " "))))
			}
		}
	}
	runes := []rune(text)
	var pen float64
	var prev rune
	var km KernMetrics
	if a != nil && a.Metrics != nil {
		km, _ = a.Metrics.(KernMetrics)
	}
	for _, r := range runes {
		pen += float64(controlGlyphAdvance(a, s, r))
		if km != nil && prev != 0 {
			pen += float64(km.PairAdvanceFixed(int32(s.FontSize), prev, r, s.FontSlot())) / 64
		}
		prev = r
		pen += float64(s.LetterSpacing)
		if r == ' ' {
			pen += float64(s.WordSpacing)
		}
	}
	return float32(pen)
}

func ImageInputFallbackLabel(n *dom.Node) string {
	if !dom.IsImageInput(n) {
		return ""
	}
	if n.HasAttribute("alt") {
		return n.GetAttribute("alt")
	}
	return "Submit"
}

func imageInputFallbackSize(a *Arena, obj *Object) (float32, float32) {
	label := ImageInputFallbackLabel(obj.Node)
	if label == "" || obj.Style == nil {
		return 0, 0
	}
	lineH, _ := runHeights(a.Metrics, obj.Style.FontSize, obj.Style.FontSlot(), obj.Style.LineHeight)
	return 16 + estimateTextWidth(a, obj.Style, label), max(16, lineH)
}

func imgContentSize(a *Arena, obj *Object, containingW, containingH float32) (w, h float32, ok bool) {
	s := obj.Style
	natW, natH := float32(0), float32(0)
	sourceW, sourceH := float32(0), float32(0)
	natNoRatio := false
	natRatioOnly := false
	if a.NaturalSizes != nil && obj.Node != nil {
		if ns, found := a.NaturalSizes[obj.Node.ID]; found && !ns.Fallback {
			if ns.FromSource {
				sourceW, sourceH = ns.W, ns.H
			} else {
				natW, natH = ns.W, ns.H
				natNoRatio = ns.NoRatio
				natRatioOnly = ns.RatioOnly
			}
		}
	}
	if obj.GeneratedImage {
		if src, ok := obj.Image.(image.Image); ok {
			bounds := src.Bounds()
			natW, natH = float32(bounds.Dx()), float32(bounds.Dy())
		}
	}
	attrW := attrPx(obj.Node.GetAttribute("width"))
	attrH := attrPx(obj.Node.GetAttribute("height"))
	extraX := obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight
	extraY := obj.PaddingTop + obj.PaddingBottom + obj.BorderTop + obj.BorderBottom
	cssW := resolveBoxWidth(a, s, containingW)
	cssH := replacedHeight(a, s, containingH)
	if s.BoxSizing == style.BoxSizingBorderBox {
		if cssW >= 0 {
			cssW = max(0, cssW-extraX)
		}
		if cssH >= 0 {
			cssH = max(0, cssH-extraY)
		}
		if attrW > 0 {
			attrW = max(0, attrW-extraX)
		}
		if attrH > 0 {
			attrH = max(0, attrH-extraY)
		}
		if sourceW > 0 {
			sourceW = max(0, sourceW-extraX)
		}
		if sourceH > 0 {
			sourceH = max(0, sourceH-extraY)
		}
	}

	ratio := float32(0)
	switch {
	case s.AspectRatio > 0:
		ratio = 1.0 / s.AspectRatio
	case sourceW > 0 && sourceH > 0:
		ratio = sourceH / sourceW
	case !natNoRatio && natW > 0 && natH > 0:
		ratio = natH / natW
	case attrW > 0 && attrH > 0:
		ratio = attrH / attrW
	}

	h, haveH := float32(0), false
	switch {
	case cssH >= 0:
		h, haveH = cssH, true
	case cssW >= 0 && ratio > 0:
		h, haveH = cssW*ratio, true
	case sourceH > 0:
		h, haveH = sourceH, true
	case attrH > 0:
		h, haveH = attrH, true
	case natH > 0 && cssW < 0 && attrW <= 0 && sourceW <= 0 && !natRatioOnly:
		h, haveH = natH, true
	}
	w, haveW := float32(0), false
	switch {
	case cssW >= 0:
		w, haveW = cssW, true
	case cssW < 0 && cssH < 0 && natRatioOnly:
		w = containingW - obj.MarginLeft - obj.MarginRight - extraX
		if w < 0 {
			w = 0
		}
		haveW = true
	case haveH && ratio > 0:
		w, haveW = h/ratio, true
	case sourceW > 0:
		w, haveW = sourceW, true
	case attrW > 0:
		w, haveW = attrW, true
	case natW > 0:
		w, haveW = natW, true
	}

	if haveW && !haveH && ratio > 0 {
		h, haveH = w*ratio, true
	}
	if !haveW || !haveH {
		if !obj.IsImageInput() {
			if haveH {
				return 0, h, true
			}
			if haveW {
				return w, 0, true
			}
			return 0, 0, false
		}
		fallbackW, fallbackH := imageInputFallbackSize(a, obj)
		if !haveW {
			w, haveW = fallbackW, true
		}
		if !haveH {
			h, haveH = fallbackH, true
		}
	}
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	minW, maxW := resolveMinWidthFor(a, obj, containingW), resolveMaxWidthFor(a, obj, containingW)
	minH, maxH := resolveBoxMinHeight(a, s, containingH), resolveBoxMaxHeight(a, s, containingH)
	if s.BoxSizing == style.BoxSizingBorderBox {
		minW, maxW = replacedMinMax(minW, maxW, extraX)
		minH, maxH = replacedMinMax(minH, maxH, extraY)
	}
	if clamped := clampReplaced(w, minW, maxW); clamped != w {
		w = clamped
		if cssH < 0 && ratio > 0 {
			h = w * ratio
		}
	}
	originalH := h
	h = clampReplaced(h, minH, maxH)
	if cssW < 0 && ratio > 0 && h != originalH {
		w = clampReplaced(h/ratio, minW, maxW)
	}
	return w, h, true
}

func replacedContainingH(a *Arena, obj *Object) float32 {
	if obj == nil {
		return -1
	}
	if h := definiteH(a, obj.Parent); h >= 0 {
		return h
	}
	if obj.Parent != 0 {
		parent := a.Get(obj.Parent)
		if parent.DefiniteH >= 0 || resolveBoxHeight(a, parent.Style, definiteH(a, parent.Parent)) >= 0 {
			h := parent.H - parent.PaddingTop - parent.PaddingBottom - parent.BorderTop - parent.BorderBottom
			if h > 0 {
				return h
			}
		}
	}
	return -1
}

func replacedHeight(a *Arena, s *style.ComputedStyle, containingH float32) float32 {
	if s == nil {
		return -1
	}
	if s.HeightCalc.Set {
		if v, ok := s.HeightCalc.Resolve(pctBaseV(a, containingH), a.ViewportW, a.ViewportH); ok {
			return v
		}
		return -1
	}
	if isPctLength(s.Height) {
		if v := pctLenV(a, s.Height, containingH); v >= 0 {
			return v
		}
		return -1
	}
	return s.Height
}

func replacedMinMax(minV, maxV, extra float32) (float32, float32) {
	if minV >= 0 {
		minV -= extra
		if minV < 0 {
			minV = 0
		}
	}
	if maxV >= 0 {
		maxV -= extra
		if maxV < 0 {
			maxV = 0
		}
	}
	return minV, maxV
}

func clampReplaced(v, minW, maxW float32) float32 {
	if maxW >= 0 && v > maxW {
		v = maxW
	}
	if minW > 0 && v < minW {
		v = minW
	}
	return v
}

func svgContentSize(a *Arena, obj *Object, containingW float32) (w, h float32, ok bool) {
	w, h = 300, 150
	attrW := attrPx(obj.Node.GetAttribute("width"))
	attrH := attrPx(obj.Node.GetAttribute("height"))
	vbW, vbH := float32(0), float32(0)
	if f := strings.Fields(obj.Node.GetAttribute("viewBox")); len(f) == 4 {
		if v, err := strconv.ParseFloat(f[2], 32); err == nil && v > 0 {
			vbW = float32(v)
		}
		if v, err := strconv.ParseFloat(f[3], 32); err == nil && v > 0 {
			vbH = float32(v)
		}
	}
	ratio := float32(0)
	if vbW > 0 && vbH > 0 {
		ratio = vbH / vbW
	}
	switch {
	case attrW > 0 && attrH > 0:
		w, h = attrW, attrH
	case attrW > 0:
		w = attrW
		if ratio > 0 {
			h = w * ratio
		}
	case attrH > 0:
		h = attrH
		if ratio > 0 {
			w = h / ratio
		}
	case ratio > 0 && containingW > 0:
		w = containingW
		h = w * ratio
	}
	if w > 0 && h > 0 && obj.Style != nil {
		r := h / w
		if cw := clampReplaced(w, resolveMinWidthFor(a, obj, containingW), resolveMaxWidthFor(a, obj, containingW)); cw != w {
			w = cw
			h = w * r
		}
		if ch := clampReplaced(h, resolveBoxMinHeight(a, obj.Style, -1), resolveBoxMaxHeight(a, obj.Style, -1)); ch != h {
			h = ch
			w = h / r
		}
	}
	return w, h, true
}

func attrPx(v string) float32 {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if i := strings.IndexAny(v, " \t"); i >= 0 {
		v = v[:i]
	}
	if strings.HasSuffix(v, "px") {
		v = strings.TrimSuffix(v, "px")
	}
	f, err := strconv.ParseFloat(v, 32)
	if err != nil || f <= 0 {
		return 0
	}
	return float32(f)
}

func quirksPctHeightEligible(s *style.ComputedStyle) bool {
	if s == nil || !isPctLength(s.Height) {
		return false
	}
	if s.Position == style.PositionAbsolute || s.Position == style.PositionFixed {
		return false
	}
	switch s.Display {
	case style.DisplayTableRow, style.DisplayTableCell, style.DisplayTableRowGroup,
		style.DisplayTableHeaderGroup, style.DisplayTableFooterGroup, style.DisplayTableCaption:
		return false
	}
	return true
}

func quirksBlockContainer(po *Object) bool {
	if po == nil || po.Style == nil {
		return false
	}
	switch po.Style.Display {
	case style.DisplayBlock, style.DisplayListItem, style.DisplayInlineBlock:
		return true
	}
	return false
}

func quirksGridOrFlexItem(a *Arena, id ObjectID) (*Object, bool) {
	po := a.Get(id)
	if po == nil || po.Parent == 0 {
		return nil, false
	}
	parent := a.Get(po.Parent)
	if parent == nil || parent.Style == nil {
		return nil, false
	}
	switch parent.Style.Display {
	case style.DisplayFlex, style.DisplayInlineFlex, style.DisplayGrid, style.DisplayInlineGrid:
		return po, true
	}
	return nil, false
}

func quirksPctHeightContainingBlock(a *Arena, obj *Object) (float32, bool) {
	p := obj.Parent
	for p != 0 && p != rootID {
		po := a.Get(p)
		if po == nil || po.Style == nil {
			return 0, false
		}
		ps := po.Style
		if ps.Display == style.DisplayTableCell {
			return 0, false
		}
		if item, ok := quirksGridOrFlexItem(a, p); ok {
			if item.DefiniteH >= 0 {
				return item.DefiniteH, true
			}
			return item.H, true
		}
		if ps.Height >= 0 || isPctLength(ps.Height) || ps.HeightCalc.Set || ps.HeightStretch || ps.HeightContentSized {
			if h := definiteH(a, p); h >= 0 {
				return h, true
			}
			return 0, false
		}
		if ps.Position == style.PositionAbsolute || ps.Position == style.PositionFixed {
			return 0, false
		}
		if !quirksBlockContainer(po) {
			return 0, false
		}
		p = po.Parent
	}
	return a.ViewportH, true
}

func stretchedFlexItemParentH(a *Arena, obj *Object) (float32, bool) {
	if obj == nil || obj.Parent == 0 {
		return 0, false
	}
	item := a.Get(obj.Parent)
	if item == nil || item.Style == nil || item.Parent == 0 {
		return 0, false
	}
	container := a.Get(item.Parent)
	if container == nil || container.Style == nil {
		return 0, false
	}
	cs := container.Style
	if (cs.Display != style.DisplayFlex && cs.Display != style.DisplayInlineFlex) ||
		flexMainIsColumn(cs) || cs.FlexWrap != style.FlexNowrap {
		return 0, false
	}
	is := item.Style
	if is.Height >= 0 || is.HeightCalc.Set || isPctLength(is.Height) || is.HeightStretch {
		return 0, false
	}
	if !flexIsStretch(is, cs.AlignItems) {
		return 0, false
	}
	contentH := definiteH(a, item.Parent)
	if contentH < 0 {
		return 0, false
	}
	mTop := flexMarginTop(a, is, container.W)
	mBottom := flexMarginBottom(a, is, container.W)
	h := contentH - mTop - mBottom - item.PaddingTop - item.PaddingBottom - item.BorderTop - item.BorderBottom
	if h < 0 {
		h = 0
	}
	return flexClampContentH(a, item, h, contentH), true
}

func resolveBoxSizes(a *Arena, obj *Object, containingW, containingH float32) {
	s := obj.Style
	if s == nil {
		return
	}
	if containingH < 0 && (isPctLength(s.Height) || s.HeightCalc.FuncHasPercent()) {
		if h, ok := stretchedFlexItemParentH(a, obj); ok {
			containingH = h
		}
	}
	if a.QuirksMode && quirksPctHeightEligible(s) {
		if h, ok := quirksPctHeightContainingBlock(a, obj); ok {
			containingH = h
		}
	}
	obj.PaddingTop = pctLen(a, s.PaddingTop, containingW)
	obj.PaddingRight = pctLen(a, s.PaddingRight, containingW)
	obj.PaddingBottom = pctLen(a, s.PaddingBottom, containingW)
	obj.PaddingLeft = pctLen(a, s.PaddingLeft, containingW)
	ubw := s.UsedBorderWidths()
	obj.BorderTop, obj.BorderRight = ubw[0], ubw[1]
	obj.BorderBottom, obj.BorderLeft = ubw[2], ubw[3]

	innerExtra := obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight

	var explicitW float32 = -1
	widthVal := resolveBoxWidth(a, s, containingW)
	if widthVal < 0 && s.WidthIntrinsic != style.IntrinsicSizeNone {
		widthVal = intrinsicSizeWidth(a, obj, s.WidthIntrinsic, containingW)
	}
	if widthVal >= 0 {
		if s.BoxSizing == style.BoxSizingBorderBox {
			explicitW = widthVal - innerExtra
		} else {
			explicitW = widthVal
		}
		if explicitW < 0 {
			explicitW = 0
		}
	}

	leftAuto := s.MarginLeftAuto
	rightAuto := s.MarginRightAuto

	if leftAuto {
		obj.MarginLeft = 0
	} else {
		obj.MarginLeft = marginPctLen(a, s.MarginLeft, containingW)
	}
	if rightAuto {
		obj.MarginRight = 0
	} else {
		obj.MarginRight = marginPctLen(a, s.MarginRight, containingW)
	}
	obj.MarginTop = flexMarginTop(a, s, containingW)
	obj.MarginBottom = flexMarginBottom(a, s, containingW)

	if explicitW >= 0 {
		obj.W = explicitW
	} else if s.Display == style.DisplayInlineFlex || s.Display == style.DisplayInlineGrid {
		obj.W = intrinsicFitContentWidth(a, obj)
	} else if !s.Display.IsInlineContainer() {
		obj.W = containingW - obj.MarginLeft - obj.MarginRight - innerExtra
	}
	if obj.W < 0 {
		obj.W = 0
	}
	clampWidth(a, obj, containingW)
	if !s.Display.IsInlineContainer() {
		distributeAutoMargins(obj, leftAuto, rightAuto, containingW, innerExtra)
	}

	if obj.Node != nil && obj.Node.Data == "img" && isPctLength(s.Height) {
	}
	heightVal := resolveBoxHeight(a, s, containingH)
	if heightVal < 0 && containingH < 0 && !isReplacedElement(obj) && (isPctLength(s.Height) || s.HeightCalc.FuncHasPercent()) &&
		(s.OverflowY == style.OverflowAuto || s.OverflowY == style.OverflowScroll || s.Overflow == style.OverflowAuto || s.Overflow == style.OverflowScroll) &&
		obj.Parent != 0 && a.Get(obj.Parent).Style != nil && a.Get(obj.Parent).Style.Display == style.DisplayTableCell {
		heightVal = 0
	}
	obj.DefiniteH = -1
	if heightVal >= 0 {
		if borderBoxHeight(a, s) {
			obj.H = heightVal - obj.PaddingTop - obj.PaddingBottom - obj.BorderTop - obj.BorderBottom
		} else {
			obj.H = heightVal
		}
		obj.DefiniteH = obj.H
	} else if ContentVisibilitySkipped(a, obj) && s.ContainIntrinsicHeight > 0 {
		obj.H = s.ContainIntrinsicHeight
	} else if s.AspectRatio > 0 && obj.W > 0 {
		obj.H = obj.W / s.AspectRatio
		obj.DefiniteH = obj.H
	}
	if obj.H < 0 {
		obj.H = 0
	}
	clampHeight(a, obj, containingH)

	if explicitW < 0 && s.AspectRatio > 0 && obj.H > 0 && s.Display != style.DisplayBlock {
		obj.W = obj.H * s.AspectRatio
		clampWidth(a, obj, containingW)
	}
}

func distributeAutoMargins(obj *Object, leftAuto, rightAuto bool, containingW, innerExtra float32) {
	if !leftAuto && !rightAuto {
		return
	}
	remaining := containingW - obj.W - innerExtra
	if remaining < 0 {
		remaining = 0
	}
	if leftAuto && rightAuto {
		obj.MarginLeft = remaining / 2
		obj.MarginRight = remaining / 2
	} else if leftAuto {
		obj.MarginLeft = remaining
	} else {
		obj.MarginRight = remaining
	}
}

func centerBlockChildLead(parent, kid *Object, contentW float32) float32 {
	if parent.Node == nil || parent.Node.Data != "center" {
		return 0
	}
	if kid.MarginLeft != 0 || kid.MarginRight != 0 {
		return 0
	}
	extra := kid.PaddingLeft + kid.PaddingRight + kid.BorderLeft + kid.BorderRight
	remaining := contentW - kid.W - extra
	if remaining <= 0 {
		return 0
	}
	return remaining / 2
}

func clampWidth(a *Arena, obj *Object, containingW float32) {
	s := obj.Style
	if s == nil {
		return
	}
	minW := resolveMinWidthFor(a, obj, containingW)
	maxW := resolveMaxWidthFor(a, obj, containingW)
	if s.BoxSizing == style.BoxSizingBorderBox {
		extra := obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight
		if minW >= 0 {
			minW -= extra
		}
		if maxW >= 0 {
			maxW -= extra
		}
	}
	if maxW >= 0 && obj.W > maxW {
		obj.W = maxW
	}
	if minW > 0 && obj.W < minW {
		obj.W = minW
	}
	if obj.W < 0 {
		obj.W = 0
	}
}

func borderBoxHeight(a *Arena, s *style.ComputedStyle) bool {
	if s == nil {
		return false
	}
	if s.BoxSizing == style.BoxSizingBorderBox {
		return true
	}
	return a.QuirksMode && s.Display == style.DisplayTableCell
}

func clampHeight(a *Arena, obj *Object, containingH float32) {
	s := obj.Style
	if s == nil {
		return
	}
	obj.flags &^= flagMinHeightClamped
	minH := resolveBoxMinHeight(a, s, containingH)
	maxH := resolveBoxMaxHeight(a, s, containingH)
	if borderBoxHeight(a, s) || s.Display == style.DisplayTableCell {
		extra := obj.PaddingTop + obj.PaddingBottom + obj.BorderTop + obj.BorderBottom
		if minH >= 0 {
			minH -= extra
		}
		if maxH >= 0 {
			maxH -= extra
		}
	}
	if maxH >= 0 && obj.H > maxH {
		obj.H = maxH
	}
	if minH > 0 && obj.H < minH {
		obj.flags |= flagMinHeightClamped
		obj.H = minH
	}
	if obj.H < 0 {
		obj.H = 0
	}
}

func blockifiesChildren(s *style.ComputedStyle) bool {
	if s == nil {
		return false
	}
	switch s.Display {
	case style.DisplayFlex, style.DisplayInlineFlex, style.DisplayGrid, style.DisplayInlineGrid:
		return true
	}
	return false
}

func atomicInlineLevel(s *style.ComputedStyle) bool {
	if s == nil {
		return false
	}
	switch s.Display {
	case style.DisplayInlineBlock, style.DisplayInlineFlex, style.DisplayInlineGrid, style.DisplayInlineTable:
		return true
	}
	return false
}

func isBlock(obj *Object) bool {
	if obj.Style == nil || (obj.Node != nil && obj.Node.Text() && obj.flags&flagAnonymous == 0 && obj.Style.Float == style.FloatNone && obj.Style.Position == style.PositionStatic) {
		return false
	}
	if obj.Style.Position == style.PositionAbsolute || obj.Style.Position == style.PositionFixed {
		switch obj.Style.Display {
		case style.DisplayNone, style.DisplayContents:
			return false
		default:
			return true
		}
	}
	switch obj.Style.Display {
	case style.DisplayBlock, style.DisplayListItem, style.DisplayTable, style.DisplayInlineTable,
		style.DisplayFlex, style.DisplayInlineFlex, style.DisplayInlineBlock,
		style.DisplayGrid, style.DisplayInlineGrid,
		style.DisplayTableRow, style.DisplayTableCell, style.DisplayTableCaption,
		style.DisplayTableRowGroup, style.DisplayTableHeaderGroup, style.DisplayTableFooterGroup,
		style.DisplayTableColumn, style.DisplayTableColumnGroup:
		return true
	}
	return false
}

func flowsInlineContent(a *Arena, obj *Object) bool {
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone || isOutOfFlow(k.Style) {
			continue
		}
		if k.Node != nil && k.Node.Text() {
			if strings.TrimSpace(k.Node.DataContent) != "" {
				return true
			}
			continue
		}
		if !isBlock(k) && !holdsBlockContent(a, kid) {
			return true
		}
	}
	return false
}

func holdsBlockContent(a *Arena, id ObjectID) bool {
	return holdsBlockObject(a, a.Get(id))
}

func holdsBlockObject(a *Arena, obj *Object) bool {
	if obj.Node == nil || !obj.Node.Element() || isBlock(obj) {
		return false
	}
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone || isOutOfFlow(k.Style) {
			continue
		}
		if isFlowBlock(k) || holdsBlockObject(a, k) {
			return true
		}
	}
	return false
}

func holdsFlowBlockContent(a *Arena, id ObjectID) bool {
	obj := a.Get(id)
	if obj.Node == nil || !obj.Node.Element() || isBlock(obj) {
		return false
	}
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style == nil || k.Style.Display == style.DisplayNone || isOutOfFlow(k.Style) {
			continue
		}
		if isFlowBlock(k) || holdsFlowBlockContent(a, kid) {
			return true
		}
	}
	return false
}

func isOutOfFlow(s *style.ComputedStyle) bool {
	return s.Position == style.PositionAbsolute || s.Position == style.PositionFixed
}

func isFlowFloat(s *style.ComputedStyle) bool {
	return s != nil && (s.Float == style.FloatLeft || s.Float == style.FloatRight)
}

func startsNewFC(a *Arena, obj *Object) bool {
	s := obj.Style
	if s == nil {
		return true
	}
	switch s.Display {
	case style.DisplayBlock, style.DisplayListItem:
	default:
		return true
	}
	if s.FlowRoot || isFlowFloat(s) {
		return true
	}
	if s.Overflow != style.OverflowVisible || s.OverflowX != style.OverflowVisible || s.OverflowY != style.OverflowVisible {
		return true
	}
	if p := a.Get(obj.Parent); p.Style != nil {
		switch p.Style.Display {
		case style.DisplayFlex, style.DisplayInlineFlex, style.DisplayGrid, style.DisplayInlineGrid:
			return true
		}
	}
	return false
}

func edgeDeclared(v float32) bool { return v > 0 || v <= -9000 }

func collapsesThroughTop(a *Arena, obj *Object) bool {
	if obj.Style == nil {
		return false
	}
	blockifiedInline := obj.Style.Display.IsInlineContainer() && holdsBlockObject(a, obj)
	if startsNewFC(a, obj) && !blockifiedInline {
		return false
	}
	return !edgeDeclared(obj.Style.UsedBorderWidths()[0]) && !edgeDeclared(obj.Style.PaddingTop)
}

func collapsesThroughBottom(a *Arena, obj *Object) bool {
	if obj.Style == nil {
		return false
	}
	blockifiedInline := obj.Style.Display.IsInlineContainer() && holdsBlockObject(a, obj)
	if startsNewFC(a, obj) && !blockifiedInline {
		return false
	}
	if obj.flags&flagMinHeightClamped != 0 {
		return false
	}
	return obj.Style.Height < 0 &&
		!edgeDeclared(obj.Style.UsedBorderWidths()[2]) && !edgeDeclared(obj.Style.PaddingBottom)
}

func selfCollapsingBox(a *Arena, id ObjectID) bool {
	obj := a.Get(id)
	if obj == nil || obj.Style == nil || obj.BorderH() > 0 {
		return false
	}
	if obj.Node != nil && obj.Node.Text() && strings.TrimSpace(obj.Node.DataContent) != "" {
		return false
	}
	s := obj.Style
	if isOutOfFlow(s) || s.Float != style.FloatNone {
		return false
	}
	if resolveBoxHeight(a, s, definiteH(a, obj.Parent)) >= 0 || s.AspectRatio > 0 {
		return false
	}
	if !collapsesThroughTop(a, obj) || !collapsesThroughBottom(a, obj) {
		return false
	}
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if excludedFromMarginCollapse(k) || isWhitespaceText(k) {
			continue
		}
		if !isFlowBlock(k) && !(k.Style != nil && k.Style.Display.IsInlineContainer() && holdsBlockContent(a, kid)) {
			return false
		}
		if !selfCollapsingBox(a, kid) {
			return false
		}
	}
	return true
}

func firstCollapsingChild(a *Arena, obj *Object) ObjectID {
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if excludedFromMarginCollapse(k) || isWhitespaceText(k) || skipsDetailsContent(obj, k) {
			continue
		}
		if isFlowBlock(k) || (k.Style.Display.IsInlineContainer() && holdsBlockContent(a, kid)) {
			return kid
		}
		return 0
	}
	return 0
}

func lastCollapsingChild(a *Arena, obj *Object) ObjectID {
	var last ObjectID
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if excludedFromMarginCollapse(k) || isWhitespaceText(k) || skipsDetailsContent(obj, k) {
			continue
		}
		if !(isFlowBlock(k) || (k.Style.Display.IsInlineContainer() && holdsBlockContent(a, kid))) {
			return 0
		}
		last = kid
	}
	return last
}

func excludedFromMarginCollapse(k *Object) bool {
	if k.Style == nil || k.Style.Display == style.DisplayNone {
		return true
	}
	return isOutOfFlow(k.Style) || isFlowFloat(k.Style)
}

func skipsDetailsContent(parent, kid *Object) bool {
	if parent.Node == nil || parent.Node.Data != "details" || parent.Node.HasAttribute("open") {
		return false
	}
	return kid.Node == nil || kid.Node.Data != "summary"
}

func carryMargin(v float32) float32 {
	if v == style.MarginAuto || isPctLength(v) {
		return 0
	}
	return v
}

func carryTop(a *Arena, id ObjectID) marginSet {
	obj := a.Get(id)
	if obj.Style == nil {
		return marginSet{}
	}
	m := singleMargin(carryMargin(obj.Style.MarginTop))
	if selfCollapsingBox(a, id) {
		m = combineMargins(m, singleMargin(carryMargin(obj.Style.MarginBottom)))
		if kid := firstCollapsingChild(a, obj); kid != 0 {
			m = combineMargins(m, carryTop(a, kid))
		}
		return m
	}
	if !collapsesThroughTop(a, obj) {
		return m
	}
	if kid := firstCollapsingChild(a, obj); kid != 0 {
		m = combineMargins(m, carryTop(a, kid))
	}
	return m
}

func carryBottom(a *Arena, id ObjectID) marginSet {
	obj := a.Get(id)
	if obj.Style == nil {
		return marginSet{}
	}
	if selfCollapsingBox(a, id) {
		return marginSet{}
	}
	m := singleMargin(carryMargin(obj.Style.MarginBottom))
	if !collapsesThroughBottom(a, obj) {
		return m
	}
	if kid := lastCollapsingChild(a, obj); kid != 0 {
		m = combineMargins(m, carryBottom(a, kid))
	}
	return m
}

type marginSet struct {
	positive float32
	negative float32
}

func (m marginSet) value() float32 {
	return m.positive + m.negative
}

func singleMargin(v float32) marginSet {
	if v > 0 {
		return marginSet{positive: v}
	}
	return marginSet{negative: v}
}

func combineMargins(a, b marginSet) marginSet {
	return marginSet{
		positive: maxF(a.positive, b.positive),
		negative: minF(a.negative, b.negative),
	}
}

func collapseMargin(a, b float32) float32 {
	if a >= 0 && b >= 0 {
		return maxF(a, b)
	}
	if a < 0 && b < 0 {
		return minF(a, b)
	}
	return a + b
}

func maxF(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func minF(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func pctBase(a *Arena, base float32) float32 {
	if a != nil && a.MeasurePctSet {
		return a.MeasurePctW
	}
	return base
}

func pctBaseV(a *Arena, base float32) float32 {
	if a != nil && a.MeasurePctSet {
		return a.MeasurePctH
	}
	return base
}

func pctLen(a *Arena, val, base float32) float32 {
	return resolvePct(val, pctBase(a, base))
}

func pctLenV(a *Arena, val, base float32) float32 {
	return resolvePct(val, pctBaseV(a, base))
}

func resolveGap(a *Arena, gap, base float32, definite bool) float32 {
	if isPctLength(gap) {
		if !definite {
			return 0
		}
		gap = pctLen(a, gap, base)
	}
	if gap < 0 {
		return 0
	}
	return gap
}

func resolveGapV(a *Arena, gap, base float32, definite bool) float32 {
	if isPctLength(gap) {
		if !definite {
			return 0
		}
		gap = pctLenV(a, gap, base)
	}
	if gap < 0 {
		return 0
	}
	return gap
}

type pctBaseState struct {
	set  bool
	w, h float32
}

func setPctBase(a *Arena, pctW, pctH float32) pctBaseState {
	state := pctBaseState{a.MeasurePctSet, a.MeasurePctW, a.MeasurePctH}
	a.MeasurePctSet, a.MeasurePctW, a.MeasurePctH = true, pctW, pctH
	return state
}

func restorePctBase(a *Arena, state pctBaseState) {
	a.MeasurePctSet, a.MeasurePctW, a.MeasurePctH = state.set, state.w, state.h
}

func blockIntoMeasure(a *Arena, id ObjectID, measureW, pctW float32) float32 {
	return blockIntoMeasureHV(a, id, measureW, pctW, -1)
}

func blockIntoMeasureHV(a *Arena, id ObjectID, measureW, pctW, pctH float32) float32 {
	state := setPctBase(a, pctW, pctH)
	h := blockInto(a, id, measureW)
	restorePctBase(a, state)
	return h
}

func blockIntoSizedMeasure(a *Arena, id ObjectID, measureW, pctW float32) float32 {
	state := setPctBase(a, pctW, -1)
	h := blockIntoSized(a, id, measureW)
	restorePctBase(a, state)
	return h
}

func blockIntoSizedMeasureHV(a *Arena, id ObjectID, measureW, pctW, pctH float32) float32 {
	state := setPctBase(a, pctW, pctH)
	h := blockIntoSized(a, id, measureW)
	restorePctBase(a, state)
	return h
}

func resolvePct(val, containingW float32) float32 {
	if isPctLength(val) {
		if containingW < 0 {
			return -1
		}
		pct := -10000 - val
		resolved := pct * containingW / 100
		if math.IsNaN(float64(resolved)) || math.IsInf(float64(resolved), 0) {
			return 0
		}
		const maxGeometry = float32(1 << 19)
		if resolved > maxGeometry {
			return maxGeometry
		}
		if resolved < -maxGeometry {
			return -maxGeometry
		}
		return resolved
	}
	return val
}

func resolveBoxWidth(a *Arena, s *style.ComputedStyle, containingW float32) float32 {
	if s == nil {
		return -1
	}
	if s.WidthStretch {
		if containingW < 0 {
			return -1
		}
		return containingW
	}
	if s.WidthCalc.Set {
		if v, ok := s.WidthCalc.Resolve(pctBase(a, containingW), a.ViewportW, a.ViewportH); ok {
			return v
		}
		return -1
	}
	return pctLen(a, s.Width, containingW)
}

func resolveBoxHeight(a *Arena, s *style.ComputedStyle, containingH float32) float32 {
	if s == nil {
		return -1
	}
	if s.HeightStretch {
		if containingH < 0 {
			return -1
		}
		return containingH
	}
	if s.HeightCalc.Set {
		if v, ok := s.HeightCalc.Resolve(pctBaseV(a, containingH), a.ViewportW, a.ViewportH); ok {
			return v
		}
		return -1
	}
	return pctLenV(a, s.Height, containingH)
}

func resolveMinWidthFor(a *Arena, obj *Object, containingW float32) float32 {
	if obj == nil || obj.Style == nil {
		return -1
	}
	if obj.Style.MinWidthIntrinsic != style.IntrinsicSizeNone {
		return intrinsicSizeWidth(a, obj, obj.Style.MinWidthIntrinsic, containingW)
	}
	return resolveBoxMinWidth(a, obj.Style, containingW)
}

func resolveMaxWidthFor(a *Arena, obj *Object, containingW float32) float32 {
	if obj == nil || obj.Style == nil {
		return -1
	}
	if obj.Style.MaxWidthIntrinsic != style.IntrinsicSizeNone {
		return intrinsicSizeWidth(a, obj, obj.Style.MaxWidthIntrinsic, containingW)
	}
	return resolveBoxMaxWidth(a, obj.Style, containingW)
}

func intrinsicSizeWidth(a *Arena, obj *Object, kind style.IntrinsicSize, containingW float32) float32 {
	id, ok := objectID(a, obj)
	if !ok {
		return 0
	}
	s := obj.Style
	savedWidth, savedMin, savedMax := s.WidthIntrinsic, s.MinWidthIntrinsic, s.MaxWidthIntrinsic
	s.WidthIntrinsic, s.MinWidthIntrinsic, s.MaxWidthIntrinsic = style.IntrinsicSizeNone, style.IntrinsicSizeNone, style.IntrinsicSizeNone
	minW := inlineMinWidth(a, id, containingW)
	maxW := maxContentW(a, id, true)
	s.WidthIntrinsic, s.MinWidthIntrinsic, s.MaxWidthIntrinsic = savedWidth, savedMin, savedMax
	if minW < 0 {
		minW = 0
	}
	if maxW < minW {
		maxW = minW
	}
	switch kind {
	case style.IntrinsicSizeMinContent:
		return minW
	case style.IntrinsicSizeMaxContent:
		return maxW
	case style.IntrinsicSizeFitContent:
		if containingW < 0 {
			return maxW
		}
		if containingW < minW {
			return minW
		}
		if containingW > maxW {
			return maxW
		}
		return containingW
	}
	return 0
}

func objectID(a *Arena, obj *Object) (ObjectID, bool) {
	for i := range a.Objects {
		if &a.Objects[i] == obj {
			return ObjectID(i), true
		}
	}
	return 0, false
}

func resolveBoxMinWidth(a *Arena, s *style.ComputedStyle, containingW float32) float32 {
	if s == nil {
		return -1
	}
	if s.MinWidthCalc.Set {
		if v, ok := s.MinWidthCalc.Resolve(pctBase(a, containingW), a.ViewportW, a.ViewportH); ok {
			return v
		}
		return -1
	}
	return pctLen(a, s.MinWidth, containingW)
}

func resolveBoxMaxWidth(a *Arena, s *style.ComputedStyle, containingW float32) float32 {
	if s == nil {
		return -1
	}
	if s.MaxWidthCalc.Set {
		if v, ok := s.MaxWidthCalc.Resolve(pctBase(a, containingW), a.ViewportW, a.ViewportH); ok {
			return v
		}
		return -1
	}
	return pctLen(a, s.MaxWidth, containingW)
}

func resolveBoxMinHeight(a *Arena, s *style.ComputedStyle, containingH float32) float32 {
	if s == nil {
		return -1
	}
	if s.MinHeightCalc.Set {
		if v, ok := s.MinHeightCalc.Resolve(pctBaseV(a, containingH), a.ViewportW, a.ViewportH); ok {
			return v
		}
		return -1
	}
	return pctLenV(a, s.MinHeight, containingH)
}

func resolveBoxMaxHeight(a *Arena, s *style.ComputedStyle, containingH float32) float32 {
	if s == nil {
		return -1
	}
	if s.MaxHeightCalc.Set {
		if v, ok := s.MaxHeightCalc.Resolve(pctBaseV(a, containingH), a.ViewportW, a.ViewportH); ok {
			return v
		}
		return -1
	}
	return pctLenV(a, s.MaxHeight, containingH)
}

func isPctLength(val float32) bool {
	return val <= -9000
}

func clearanceFloor(s *style.ComputedStyle, floatBottomL, floatBottomR float32) float32 {
	if s == nil {
		return 0
	}
	switch s.Clear {
	case style.ClearLeft:
		return floatBottomL
	case style.ClearRight:
		return floatBottomR
	case style.ClearBoth:
		if floatBottomL > floatBottomR {
			return floatBottomL
		}
		return floatBottomR
	default:
		return 0
	}
}

func ContentVisibilitySkipped(a *Arena, obj *Object) bool {
	if obj == nil || obj.Style == nil {
		return false
	}
	if obj.Style.ContentVisibility == "hidden" {
		return true
	}
	if obj.Style.ContentVisibility != "auto" || a == nil || a.ViewportH <= 0 {
		return false
	}
	margin := a.ViewportH * 0.5
	top := obj.Y
	bottom := obj.Y + obj.BorderH()
	if obj.Style.Height < 0 && obj.Style.ContainIntrinsicHeight > 0 && bottom == top {
		bottom = top + obj.Style.ContainIntrinsicHeight
	}
	return top > a.ViewportH+margin || bottom < -margin
}
