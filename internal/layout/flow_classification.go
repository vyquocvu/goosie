package layout

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/style"
)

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
			if strings.TrimSpace(k.TextContent()) != "" {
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
