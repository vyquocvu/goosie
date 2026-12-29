package layout

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/style"
)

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
				text := k.TextContent()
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

func tableCaptionPreferredWidths(a *Arena, id ObjectID, obj *Object, s *style.ComputedStyle, containingW, contentW, contentExtra float32) (float32, float32, float32) {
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
	return contentW, captionContent, captionMinW
}

func layoutTableCaptions(a *Arena, id ObjectID, obj *Object, s *style.ComputedStyle, contentX, contentY, contentW float32, verticalTable bool, captionInlineBase float32) (float32, float32, []ObjectID) {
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

	return captionH, contentW, bottomCaptions
}

func layoutSizedTableCaptions(a *Arena, obj *Object, s *style.ComputedStyle, contentX, contentY, available, gaps, captionW, captionInlineBase float32, verticalTable bool) float32 {
	captionH := float32(0)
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

	return captionH
}

func layoutBottomTableCaptions(a *Arena, obj *Object, s *style.ComputedStyle, bottomCaptions []ObjectID, contentX, cursor, available, gaps, captionW, captionInlineBase float32, verticalTable bool) float32 {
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
	return cursor
}
