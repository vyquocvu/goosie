package layout

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

func clampAbsPosGeometry(a *Arena, id ObjectID) {
	const lim = float32(1 << 20)
	obj := a.Get(id)
	if obj == nil {
		return
	}
	if obj.W > lim {
		obj.W = lim
	}
	if obj.W < 0 {
		obj.W = 0
	}
	if obj.H > lim {
		obj.H = lim
	}
	if obj.H < 0 {
		obj.H = 0
	}
	maxX := lim - obj.W - obj.PaddingLeft - obj.PaddingRight - obj.BorderLeft - obj.BorderRight
	minX := -lim + obj.BorderLeft
	maxY := lim - obj.H - obj.PaddingTop - obj.PaddingBottom - obj.BorderTop - obj.BorderBottom
	minY := -lim + obj.BorderTop
	dx, dy := float32(0), float32(0)
	if obj.X > maxX {
		dx = maxX - obj.X
	}
	if obj.Y > maxY {
		dy = maxY - obj.Y
	}
	if obj.X+dx < minX {
		dx = minX - obj.X
	}
	if obj.Y+dy < minY {
		dy = minY - obj.Y
	}
	if dx != 0 || dy != 0 {
		shiftSubtree(a, id, dx, dy)
	}
}

func selfAlignStretches(v string) bool {
	switch strings.TrimSpace(strings.ToLower(v)) {
	case "", "normal", "stretch", "auto":
		return true
	}
	return false
}

func placeOutOfFlow(a *Arena, id ObjectID, cb containingBlock, anchors map[string]ObjectID, anchorNodes map[dom.NodeID]ObjectID, parent *Object) {
	obj := a.Get(id)
	s := obj.Style
	obj.flags &^= flagOutOfFlow
	sizeH := cb.h
	if sizeH <= 0 {
		sizeH = -1
	}
	resolveBoxSizes(a, obj, cb.w, sizeH)
	obj = a.Get(id)
	extra := obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight
	vExtra := obj.PaddingTop + obj.PaddingBottom + obj.BorderTop + obj.BorderBottom
	insetL := pctLen(a, s.Left, cb.w)
	insetR := pctLen(a, s.Right, cb.w)
	insetT := pctLenV(a, s.Top, cb.h)
	insetB := pctLenV(a, s.Bottom, cb.h)

	x := obj.StaticX
	w := obj.W
	cbVertical := false
	if s.Position == style.PositionAbsolute {
		for pid := obj.Parent; pid != 0; {
			p := a.Get(pid)
			if p == nil {
				break
			}
			if p.Style != nil && p.Style.Position != style.PositionStatic {
				cbVertical = flexWritingVertical(p.Style)
				break
			}
			pid = p.Parent
		}
	}
	physXSelf, physYSelf := s.JustifySelf, s.AlignSelf
	if cbVertical {
		physXSelf, physYSelf = s.AlignSelf, s.JustifySelf
	}
	tableWrapper := s.Display == style.DisplayTable || s.Display == style.DisplayInlineTable
	stretchX := !tableWrapper && selfAlignStretches(physXSelf)
	stretchY := !tableWrapper && selfAlignStretches(physYSelf)
	shrinkW := resolveBoxWidth(a, s, cb.w) < 0
	if shrinkW {
		if rw, _, replaced := replacedSize(a, obj, cb.w); replaced {
			stretchReplaced := (isIntrinsicSizedControl(obj.Node) || ratioOnlyReplaced(a, obj)) && s.HasLeft && s.HasRight &&
				!(normalizeAxis(physXSelf) == "center" && s.HasLeft && s.HasRight)
			if !stretchReplaced {
				w = rw
				shrinkW = false
			}
		}
	}
	centerX := normalizeAxis(physXSelf) == "center" && s.HasLeft && s.HasRight
	stretched := false
	ltr := s.Direction != "rtl"
	if !shrinkW {
		ml, mr := obj.MarginLeft, obj.MarginRight
		if s.HasLeft && s.HasRight {
			if s.MarginLeftAuto || s.MarginRightAuto {
				rem := cb.w - insetL - insetR - (w + extra)
				if s.MarginLeftAuto && s.MarginRightAuto {
					if rem < 0 {
						if ltr {
							ml, mr = 0, rem
						} else {
							ml, mr = rem, 0
						}
					} else {
						ml = rem / 2
						mr = rem - ml
					}
				} else if s.MarginLeftAuto {
					ml = rem - mr
				} else {
					mr = rem - ml
				}
			}
		} else {
			if s.MarginLeftAuto {
				ml = 0
			}
			if s.MarginRightAuto {
				mr = 0
			}
		}
		obj.MarginLeft, obj.MarginRight = ml, mr
		switch {
		case s.HasLeft:
			x = cb.x0 + obj.MarginLeft + insetL
		case s.HasRight:
			x = cb.x0 + cb.w - obj.MarginRight - insetR - (w + extra)
		}
	} else if s.HasLeft && s.HasRight && !centerX && stretchX {
		ml, mr := float32(0), float32(0)
		if !s.MarginLeftAuto {
			ml = obj.MarginLeft
		}
		if !s.MarginRightAuto {
			mr = obj.MarginRight
		}
		w = cb.w - insetL - insetR - extra - ml - mr
		if w < 0 {
			w = 0
		}
		rem := cb.w - insetL - insetR - (w + extra)
		if s.MarginLeftAuto && s.MarginRightAuto {
			if rem < 0 {
				if ltr {
					ml, mr = 0, rem
				} else {
					ml, mr = rem, 0
				}
			} else {
				ml = rem / 2
				mr = rem - ml
			}
		} else if s.MarginLeftAuto {
			ml = rem - mr
		} else if s.MarginRightAuto {
			mr = rem - ml
		}
		obj.MarginLeft, obj.MarginRight = ml, mr
		shrinkW = false
		stretched = true
		x = cb.x0 + obj.MarginLeft + insetL
	} else {
		if s.MarginLeftAuto {
			obj.MarginLeft = 0
		}
		if s.MarginRightAuto {
			obj.MarginRight = 0
		}
		if s.HasLeft {
			x = cb.x0 + obj.MarginLeft + insetL
		} else if s.HasRight {
			x = obj.StaticX
		}
	}

	y := obj.StaticY
	if !s.HasTop && !s.HasBottom && cb.h > 0 && (y < cb.y0-0.5 || y > cb.y0+cb.h+0.5) {
		y = cb.y0 + obj.MarginTop
	}
	h := obj.H
	explicitH := resolveBoxHeight(a, s, sizeH) >= 0
	centerY := normalizeAxis(physYSelf) == "center" && s.HasTop && s.HasBottom
	if explicitH {
		mt, mb := obj.MarginTop, obj.MarginBottom
		if s.HasTop && s.HasBottom {
			if s.MarginTopAuto || s.MarginBottomAuto {
				rem := cb.h - insetT - insetB - (h + vExtra)
				if s.MarginTopAuto && s.MarginBottomAuto {
					mt = rem / 2
					mb = rem - mt
				} else if s.MarginTopAuto {
					mt = rem - mb
				} else {
					mb = rem - mt
				}
			}
		} else {
			if s.MarginTopAuto {
				mt = 0
			}
			if s.MarginBottomAuto {
				mb = 0
			}
		}
		obj.MarginTop, obj.MarginBottom = mt, mb
		switch {
		case s.HasTop:
			y = cb.y0 + obj.MarginTop + insetT
		case s.HasBottom:
			y = cb.y0 + cb.h - obj.MarginBottom - insetB - (h + vExtra)
		}
	} else if s.HasTop && s.HasBottom && !centerY && stretchY {
		mt, mb := float32(0), float32(0)
		if !s.MarginTopAuto {
			mt = obj.MarginTop
		}
		if !s.MarginBottomAuto {
			mb = obj.MarginBottom
		}
		h = cb.h - insetT - insetB - vExtra - mt - mb
		if h < 0 {
			h = 0
		}
		rem := cb.h - insetT - insetB - (h + vExtra)
		if s.MarginTopAuto && s.MarginBottomAuto {
			mt = rem / 2
			mb = rem - mt
		} else if s.MarginTopAuto {
			mt = rem - mb
		} else if s.MarginBottomAuto {
			mb = rem - mt
		}
		obj.MarginTop, obj.MarginBottom = mt, mb
		explicitH = true
		y = cb.y0 + obj.MarginTop + insetT
	} else {
		if s.MarginTopAuto {
			obj.MarginTop = 0
		}
		if s.MarginBottomAuto {
			obj.MarginBottom = 0
		}
		if s.HasTop {
			y = cb.y0 + obj.MarginTop + insetT
		}
	}

	if parent != nil && parent.Style != nil && (parent.Style.Display == style.DisplayFlex || parent.Style.Display == style.DisplayInlineFlex) {
		if parent.Style.Direction == "rtl" {
		}
		flexX, flexY := flexStaticOffsets(parent, obj)
		if !s.HasLeft && !s.HasRight {
			x += flexX + obj.MarginLeft
		}
		if !s.HasTop && !s.HasBottom {
			y += flexY + obj.MarginTop
		}
	}

	var widthAnchor, heightAnchor, topAnchor, bottomAnchor, leftAnchor, rightAnchor, posAnchor string
	if s.Rare != nil {
		widthAnchor, heightAnchor = s.Rare.WidthAnchor, s.Rare.HeightAnchor
		topAnchor, bottomAnchor = s.Rare.TopAnchor, s.Rare.BottomAnchor
		leftAnchor, rightAnchor = s.Rare.LeftAnchor, s.Rare.RightAnchor
		posAnchor = s.Rare.PositionAnchor
	}
	if widthAnchor != "" {
		if asz, ok := resolveAnchorSize(a, widthAnchor, posAnchor, anchors, false); ok {
			w = asz - extra
			if w < 0 {
				w = 0
			}
			shrinkW = false
		}
	}
	if heightAnchor != "" {
		if asz, ok := resolveAnchorSize(a, heightAnchor, posAnchor, anchors, true); ok {
			h = asz - vExtra
			if h < 0 {
				h = 0
			}
			explicitH = true
		}
	}

	if topAnchor != "" {
		if ay, ok := resolveAnchor(a, topAnchor, posAnchor, anchors, true); ok {
			y = ay + obj.MarginTop
		}
	}
	if bottomAnchor != "" {
		if ay, ok := resolveAnchor(a, bottomAnchor, posAnchor, anchors, true); ok {
			if explicitH {
				y = ay - (h + vExtra) - obj.MarginBottom
			} else if topAnchor != "" {
				h = ay - y - vExtra - obj.MarginBottom
				if h < 0 {
					h = 0
				}
				explicitH = true
			}
		}
	}
	if leftAnchor != "" {
		if ax, ok := resolveAnchor(a, leftAnchor, posAnchor, anchors, false); ok {
			x = ax + obj.MarginLeft
		}
	}
	if rightAnchor != "" {
		if ax, ok := resolveAnchor(a, rightAnchor, posAnchor, anchors, false); ok {
			if !shrinkW {
				x = ax - (w + extra) - obj.MarginRight
			} else if leftAnchor != "" {
				w = ax - x - extra - obj.MarginRight
				if w < 0 {
					w = 0
				}
				shrinkW = false
			}
		}
	}

	obj.X, obj.Y = x, y
	obj.W = w
	measureW := w + obj.MarginLeft + obj.MarginRight + extra
	switch {
	case shrinkW:
		measureW = maxFlexMeasureWidth
	case !stretched:
		if widthAnchor != "" {
			measureW = w
		} else {
			measureW = cb.w
		}
	}
	if explicitH && obj.DefiniteH < 0 && s.Display != style.DisplayTable && s.Display != style.DisplayInlineTable {
		obj.DefiniteH = h
		obj.H = h
	}
	if shrinkW {
		state := setPctBase(a, pctBase(a, cb.w), cb.h)
		blockIntoSized(a, id, measureW)
		restorePctBase(a, state)
	} else if stretched && ratioOnlyReplaced(a, obj) {
		state := setPctBase(a, pctBase(a, cb.w), cb.h)
		blockIntoSized(a, id, measureW)
		restorePctBase(a, state)
	} else {
		blockIntoSized(a, id, measureW)
	}
	obj = a.Get(id)
	if explicitH {
		if s.Display == style.DisplayTable || s.Display == style.DisplayInlineTable {
			if obj.H < h {
				obj.H = h
			}
		} else {
			obj.H = h
			if obj.DefiniteH < 0 {
				obj.DefiniteH = h
				if imposedHeightAffectsContent(a, id) {
					clearInlineLaidOut(a, id)
					blockIntoSized(a, id, measureW)
					obj = a.Get(id)
					obj.H = h
					obj.DefiniteH = h
				}
			}
		}
	}
	inlineInto(a, id)
	obj = a.Get(id)
	if widthAnchor != "" {
		obj.W = w
	}
	if heightAnchor != "" {
		obj.H = h
	}

	if !shrinkW && obj.W != w && s.HasRight && !s.HasLeft && !stretched && widthAnchor == "" {
		shiftSubtree(a, id, cb.x0+cb.w-obj.MarginRight-insetR-(obj.W+extra)-obj.X, 0)
		obj = a.Get(id)
	}

	if shrinkW {
		if s.Display == style.DisplayTable || s.Display == style.DisplayInlineTable {
			if s.HasRight && !s.HasLeft {
				dx := cb.x0 + cb.w - obj.MarginRight - insetR - (obj.W + extra) - obj.X
				if dx != 0 {
					shiftSubtree(a, id, dx, 0)
					obj = a.Get(id)
				}
			}
		} else {
			srcX, right, ok := inlineExtent(a, id)
			if ok && right > srcX {
				contentW := right - srcX
				obj.W = contentW
				if s.HasRight {
					obj.X = cb.x0 + cb.w - obj.MarginRight - insetR - (contentW + extra)
				}
				shiftInlineContent(a, id, obj.X+obj.BorderLeft+obj.PaddingLeft-srcX, 0)
				obj = a.Get(id)
			} else {
				bw, _ := absposContentW(a, id)
				avail := cb.w - obj.MarginLeft - obj.MarginRight
				if s.HasLeft {
					avail -= insetL
				}
				if s.HasRight {
					avail -= insetR
				}
				if avail < 0 {
					avail = 0
				}
				if bw > avail {
					bw = avail
				}
				extraW := obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight
				obj.W = clampFlexBasis(a, obj, bw+extraW, cb.w) - extraW
				if obj.W < 0 {
					obj.W = 0
				}
				if s.HasRight && !s.HasLeft {
					obj.X = cb.x0 + cb.w - obj.MarginRight - insetR - (obj.W + extra)
				}
				obj = a.Get(id)
				wantW := obj.W
				if finalW := wantW + obj.MarginLeft + obj.MarginRight + extra; finalW != measureW && finalW > 0 {
					clearInlineLaidOut(a, id)
					state := setPctBase(a, pctBase(a, cb.w), cb.h)
					blockIntoSized(a, id, finalW)
					restorePctBase(a, state)
					inlineInto(a, id)
					obj = a.Get(id)
					obj.W = wantW
					if s.HasRight && !s.HasLeft {
						obj.X = cb.x0 + cb.w - obj.MarginRight - insetR - (obj.W + extra)
					}
				}
			}
		}
	}
	if shrinkW && s.HasLeft && s.HasRight && (s.MarginLeftAuto || s.MarginRightAuto) {
		rem := cb.w - insetL - insetR - (obj.W + extra)
		ml, mr := obj.MarginLeft, obj.MarginRight
		if s.MarginLeftAuto && s.MarginRightAuto {
			if rem < 0 {
				if ltr {
					ml, mr = 0, rem
				} else {
					ml, mr = rem, 0
				}
			} else {
				ml = rem / 2
				mr = rem - ml
			}
		} else if s.MarginLeftAuto {
			ml = rem - mr
		} else {
			mr = rem - ml
		}
		obj.MarginLeft, obj.MarginRight = ml, mr
		shiftSubtree(a, id, cb.x0+ml+insetL-obj.X, 0)
		obj = a.Get(id)
	}
	if explicitH {
		if s.Display == style.DisplayTable || s.Display == style.DisplayInlineTable {
			if obj.H < h {
				obj.H = h
			}
		} else {
			obj.H = h
		}
	} else if s.HasBottom && !(s.HasTop && (s.MarginTopAuto || s.MarginBottomAuto)) {
		shiftSubtree(a, id, 0, cb.y0+cb.h-obj.MarginBottom-insetB-obj.BorderH()-obj.Y)
		obj = a.Get(id)
	}
	if explicitH && (s.Display == style.DisplayTable || s.Display == style.DisplayInlineTable) && obj.H > h && s.HasBottom && !s.HasTop {
		shiftSubtree(a, id, 0, cb.y0+cb.h-obj.MarginBottom-insetB-obj.BorderH()-obj.Y)
		obj = a.Get(id)
	}
	if !explicitH && s.HasTop && s.HasBottom && (s.MarginTopAuto || s.MarginBottomAuto) {
		rem := cb.h - insetT - insetB - (obj.H + vExtra)
		mt, mb := obj.MarginTop, obj.MarginBottom
		if s.MarginTopAuto && s.MarginBottomAuto {
			mt = rem / 2
			mb = rem - mt
		} else if s.MarginTopAuto {
			mt = rem - mb
		} else {
			mb = rem - mt
		}
		obj.MarginTop, obj.MarginBottom = mt, mb
		shiftSubtree(a, id, 0, cb.y0+mt+insetT-obj.Y)
		obj = a.Get(id)
	}
	if centerX {
		left := cb.x0 + insetL + obj.MarginLeft
		right := cb.x0 + cb.w - insetR - obj.MarginRight
		x := left + (right-left-obj.BorderW())/2
		shiftSubtree(a, id, x-obj.X, 0)
		obj = a.Get(id)
	}
	if centerY {
		top := cb.y0 + insetT + obj.MarginTop
		bottom := cb.y0 + cb.h - insetB - obj.MarginBottom
		y := top + (bottom-top-obj.BorderH())/2
		shiftSubtree(a, id, 0, y-obj.Y)
		obj = a.Get(id)
	}
	if obj.Node != nil && obj.Node.Element() && obj.Node.IsPopoverOpen && obj.Node.HasAttribute("popover") &&
		s.Position == style.PositionFixed && !s.HasTop && !s.HasRight && !s.HasBottom && !s.HasLeft {
		x, y := topLayerStaticCorner(s, obj, cb)
		shiftSubtree(a, id, x-obj.X, y-obj.Y)
		obj = a.Get(id)
	}
	if s.Rare != nil && s.Rare.PositionArea != "" {
		var anchorID ObjectID
		if s.PositionAnchorNodeID != 0 {
			anchorID = anchorNodes[s.PositionAnchorNodeID]
		} else if s.Rare.PositionAnchor != "" && s.Rare.PositionAnchor != "auto" {
			anchorID = anchors[s.Rare.PositionAnchor]
		}
		if anchor := a.Get(anchorID); anchor != nil {
			area := strings.Fields(s.Rare.PositionArea)
			if dx, dy, ok := positionAreaOffset(area, obj, anchor); ok {
				shiftSubtree(a, id, dx, dy)
			}
		}
	}
	if stretched && obj.W != w && !ratioOnlyReplaced(a, obj) {
		obj.W = w
	}
	clampAbsPosGeometry(a, id)
}

func topLayerStaticCorner(s *style.ComputedStyle, obj *Object, cb containingBlock) (float32, float32) {
	rtl := s.Direction == "rtl"
	right, bottom := false, false
	switch s.WritingMode {
	case "vertical-rl", "sideways-rl":
		right = true
		bottom = rtl
	case "vertical-lr":
		bottom = rtl
	case "sideways-lr":
		bottom = !rtl
	default:
		right = rtl
	}
	x := cb.x0 + obj.MarginLeft
	if right {
		x = cb.x0 + cb.w - obj.MarginRight - obj.BorderW()
	}
	y := cb.y0 + obj.MarginTop
	if bottom {
		y = cb.y0 + cb.h - obj.MarginBottom - obj.BorderH()
	}
	return x, y
}

func positionAreaOffset(tokens []string, obj, anchor *Object) (float32, float32, bool) {
	if len(tokens) == 0 || obj == nil || anchor == nil {
		return 0, 0, false
	}
	side := ""
	spanAll := false
	for _, token := range tokens {
		switch strings.ToLower(token) {
		case "left", "right", "top", "bottom", "center":
			side = strings.ToLower(token)
		case "span-all":
			spanAll = true
		}
	}
	if !spanAll && len(tokens) > 1 {
		return 0, 0, false
	}
	switch side {
	case "left":
		return anchor.X - obj.BorderW() - obj.X,
			anchor.Y + (anchor.BorderH()-obj.BorderH())/2 - obj.Y, true
	case "right":
		return anchor.X + anchor.BorderW() - obj.X,
			anchor.Y + (anchor.BorderH()-obj.BorderH())/2 - obj.Y, true
	case "top":
		return anchor.X + (anchor.BorderW()-obj.BorderW())/2 - obj.X,
			anchor.Y - obj.BorderH() - obj.Y, true
	case "bottom":
		return anchor.X + (anchor.BorderW()-obj.BorderW())/2 - obj.X,
			anchor.Y + anchor.BorderH() - obj.Y, true
	case "center":
		return anchor.X + (anchor.BorderW()-obj.BorderW())/2 - obj.X,
			anchor.Y + (anchor.BorderH()-obj.BorderH())/2 - obj.Y, true
	default:
		return 0, 0, false
	}
}
