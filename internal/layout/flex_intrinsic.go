package layout

import (
	"math"
	"sort"
	"strings"

	"github.com/vyquocvu/goosie/internal/style"
)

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
			if strings.TrimSpace(k.TextContent()) == "" || isSpaceWord(k.TextContent()) {
				continue
			}
			inner = measureWord(k.TextContent(), k.Style.FontSize, a.Metrics, k.Style.FontSlot(), k.Style.LetterSpacing)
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
			if strings.TrimSpace(k.TextContent()) == "" || isSpaceWord(k.TextContent()) {
				continue
			}
			inner := measureWord(k.TextContent(), k.Style.FontSize, a.Metrics, k.Style.FontSlot(), k.Style.LetterSpacing)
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
