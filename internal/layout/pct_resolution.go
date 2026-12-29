package layout

import (
	"math"

	"github.com/vyquocvu/goosie/internal/style"
)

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
