package layout

import "github.com/vyquocvu/goosie/internal/style"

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
