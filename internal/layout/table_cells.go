package layout

import "github.com/vyquocvu/goosie/internal/style"

func cellChrome(a *Arena, id ObjectID, collapse bool) float32 {
	obj := a.Get(id)
	s := obj.Style
	if s == nil {
		return 0
	}
	ubw := s.UsedBorderWidths()
	chrome := pctLen(a, s.PaddingLeft, obj.W) + pctLen(a, s.PaddingRight, obj.W) + ubw[3] + ubw[1]
	if collapse {
		chrome = pctLen(a, s.PaddingLeft, obj.W) + pctLen(a, s.PaddingRight, obj.W) + ubw[3]
	}
	return chrome
}

func cellFixedSpec(a *Arena, id ObjectID, collapse bool, containingW float32) (float32, float32, bool, bool) {
	obj := a.Get(id)
	s := obj.Style
	if s == nil {
		return 0, 0, false, false
	}
	if s.WidthCalc.Set {
		if s.WidthCalc.FuncHasPercent() {
			return 0, 0, false, false
		}
		w := cellSpecifiedWidth(a, s, containingW)
		if w < 0 {
			return 0, 0, false, false
		}
		if s.BoxSizing != style.BoxSizingBorderBox {
			w += cellChrome(a, id, collapse)
		}
		return w, 0, true, false
	}
	if isPctLength(s.Width) {
		return 0, float32(-10000-s.Width) / 100, false, true
	}
	if s.Width < 0 {
		return 0, 0, false, false
	}
	w := s.Width
	if s.BoxSizing != style.BoxSizingBorderBox {
		w += cellChrome(a, id, collapse)
	}
	return w, 0, true, false
}

func cellMeasures(a *Arena, id ObjectID, collapse bool, containingW float32, ignoreSpecified bool) (float32, float32, float32, float32, float32) {
	obj := a.Get(id)
	minW, maxW := measureInlineContent(a, id)
	if obj.Style != nil && flexWritingVertical(obj.Style) {
		maxW = verticalMaxContentBlock(a, id)
		if minW > maxW {
			minW = maxW
		}
	}
	if obj.Style == nil {
		return minW, maxW, minW, -1, 0
	}
	s := obj.Style
	chrome := cellChrome(a, id, collapse)
	contentMin := minW + chrome
	contentMax := maxW + chrome
	widthChrome := chrome
	if s.BoxSizing == style.BoxSizingBorderBox {
		widthChrome = 0
	}
	minAdj := float32(-1)
	if v := resolveMinWidthFor(a, obj, containingW); v > 0 {
		minAdj = v + widthChrome
	}
	maxAdj := float32(-1)
	if v := resolveMaxWidthFor(a, obj, containingW); v >= 0 {
		maxAdj = v + widthChrome
	}
	outerMin := contentMin
	if maxAdj >= 0 && outerMin > maxAdj {
		outerMin = maxAdj
	}
	if minAdj >= 0 && outerMin < minAdj {
		outerMin = minAdj
	}
	fixedAdj := float32(-1)
	pct := float32(0)
	if !ignoreSpecified {
		switch {
		case s.WidthCalc.Set && !s.WidthCalc.FuncHasPercent():
			if w := cellSpecifiedWidth(a, s, containingW); w >= 0 {
				fixedAdj = w + widthChrome
			}
		case isPctLength(s.Width):
			pct = float32(-10000-s.Width) / 100
		case !s.WidthCalc.Set && s.Width >= 0:
			fixedAdj = s.Width + widthChrome
		}
		if pct > 0 && isPctLength(s.MaxWidth) {
			if mp := float32(-10000-s.MaxWidth) / 100; mp < pct {
				pct = mp
			}
		}
	}
	outerMax := contentMax
	if fixedAdj > outerMax {
		outerMax = fixedAdj
	}
	if maxAdj >= 0 && outerMax > maxAdj {
		outerMax = maxAdj
	}
	if outerMax < outerMin {
		outerMax = outerMin
	}
	outerMaxCons := outerMin
	if fixedAdj >= 0 {
		f := fixedAdj
		if maxAdj >= 0 && f > maxAdj {
			f = maxAdj
		}
		if f > outerMaxCons {
			outerMaxCons = f
		}
	}
	return outerMin, outerMax, outerMaxCons, fixedAdj, pct
}

func cellExtents(a *Arena, id ObjectID, spacingH float32, collapse bool, containingW float32, ignoreSpecified bool) (float32, float32) {
	minW, maxW, _, _, _ := cellMeasures(a, id, collapse, containingW, ignoreSpecified)
	return minW, maxW
}

func cellSpecifiedWidth(a *Arena, s *style.ComputedStyle, containingW float32) float32 {
	if s.WidthCalc.Set {
		if v, ok := s.WidthCalc.Resolve(pctBase(a, containingW), a.ViewportW, a.ViewportH); ok && v >= 0 {
			return v
		}
		return -1
	}
	return pctLen(a, s.Width, containingW)
}
