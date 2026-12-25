package layout

import "github.com/vyquocvu/goosie/internal/style"

type FCKind int

const (
	FCBlockFlow FCKind = iota
	FCTable
	FCGrid
	FCFlexRow
	FCFlexColumn
)

type layoutPassFunc func(a *Arena, id ObjectID, containingW float32) float32

var fcRegistry map[style.Display]layoutPassFunc

func init() {
	fcRegistry = map[style.Display]layoutPassFunc{
		style.DisplayTable:       layoutTable,
		style.DisplayInlineTable: layoutTable,
		style.DisplayGrid:        layoutGrid,
		style.DisplayInlineGrid:  layoutGrid,
		style.DisplayFlex:        layoutFlex,
		style.DisplayInlineFlex:  layoutFlex,
	}
}

func flexWritingVertical(s *style.ComputedStyle) bool {
	if s == nil {
		return false
	}
	switch s.WritingMode {
	case "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr":
		return true
	}
	return false
}

func flexMainIsColumn(s *style.ComputedStyle) bool {
	if s == nil {
		return false
	}
	column := s.FlexDirection == style.FlexColumn || s.FlexDirection == style.FlexColumnReverse
	return column != flexWritingVertical(s)
}

const flexScrollbarGutter float32 = 15

func flexMainScrollbarGutter(s *style.ComputedStyle, column bool) float32 {
	if s == nil {
		return 0
	}
	if column {
		if s.OverflowX == style.OverflowScroll || s.Overflow == style.OverflowScroll {
			return flexScrollbarGutter
		}
		return 0
	}
	if s.OverflowY == style.OverflowScroll || s.Overflow == style.OverflowScroll {
		return flexScrollbarGutter
	}
	return 0
}

func layoutFlex(a *Arena, id ObjectID, containingW float32) float32 {
	s := a.Get(id).Style
	column := flexMainIsColumn(s)
	if flexWritingVertical(s) {
		orig := s.FlexDirection
		defer func() { s.FlexDirection = orig }()
		switch orig {
		case style.FlexColumn:
			s.FlexDirection = style.FlexRow
		case style.FlexColumnReverse:
			s.FlexDirection = style.FlexRowReverse
		case style.FlexRowReverse:
			s.FlexDirection = style.FlexColumnReverse
		default:
			s.FlexDirection = style.FlexColumn
		}
	}
	if column {
		return layoutFlexColumn(a, id, containingW)
	}
	return layoutFlexRow(a, id, containingW)
}

func lookupPass(s *style.ComputedStyle) (layoutPassFunc, FCKind, bool) {
	if s == nil {
		return nil, FCBlockFlow, false
	}
	switch s.Display {
	case style.DisplayTable, style.DisplayInlineTable:
		return fcRegistry[s.Display], FCTable, true
	case style.DisplayGrid, style.DisplayInlineGrid:
		return fcRegistry[s.Display], FCGrid, true
	case style.DisplayFlex, style.DisplayInlineFlex:
		if flexMainIsColumn(s) {
			return fcRegistry[s.Display], FCFlexColumn, true
		}
		return fcRegistry[s.Display], FCFlexRow, true
	}
	return nil, FCBlockFlow, false
}
