package layout

import (
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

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
			text := k.TextContent()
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
