package style

import "github.com/vyquocvu/goosie/internal/css"

func FlexDirectionKeyword(d FlexDirection) string {
	switch d {
	case FlexRowReverse:
		return "row-reverse"
	case FlexColumn:
		return "column"
	case FlexColumnReverse:
		return "column-reverse"
	}
	return "row"
}

func FlexWrapKeyword(w FlexWrap) string {
	switch w {
	case FlexWrapValue:
		return "wrap"
	case FlexWrapReverse:
		return "wrap-reverse"
	case FlexWrapBalance:
		return "balance"
	case FlexWrapReverseBalance:
		return "wrap-reverse balance"
	}
	return "nowrap"
}

func ListStyleTypeKeyword(t ListStyleType) string {
	switch t {
	case ListStyleNone:
		return "none"
	case ListStyleDisc:
		return "disc"
	case ListStyleCircle:
		return "circle"
	case ListStyleSquare:
		return "square"
	case ListStyleDecimal:
		return "decimal"
	case ListStyleDecimalLeadingZero:
		return "decimal-leading-zero"
	case ListStyleUpperRoman:
		return "upper-roman"
	case ListStyleLowerRoman:
		return "lower-roman"
	case ListStyleUpperAlpha:
		return "upper-alpha"
	case ListStyleLowerAlpha:
		return "lower-alpha"
	case ListStyleGeorgian:
		return "georgian"
	case ListStyleArmenian:
		return "armenian"
	}
	return ""
}

func BgBoxKeyword(b BgBox) string {
	switch b {
	case BgBoxPadding:
		return "padding-box"
	case BgBoxContent:
		return "content-box"
	case BgBoxText:
		return "text"
	case BgBoxBorderArea:
		return "border-area"
	}
	return "border-box"
}

func BgRepeatKeyword(r BgRepeat) string {
	switch r {
	case BgRepeatRepeatX:
		return "repeat-x"
	case BgRepeatRepeatY:
		return "repeat-y"
	case BgRepeatNoRepeat:
		return "no-repeat"
	case BgRepeatRound:
		return "round"
	case BgRepeatSpace:
		return "space"
	}
	return "repeat"
}

func BorderImageRepeatKeyword(r css.BorderImageRepeat) string {
	switch r {
	case css.BiRepeatRepeat:
		return "repeat"
	case css.BiRepeatRound:
		return "round"
	case css.BiRepeatSpace:
		return "space"
	}
	return "stretch"
}

func DisplayKeyword(d Display) string {
	switch d {
	case DisplayNone:
		return "none"
	case DisplayBlock:
		return "block"
	case DisplayInline:
		return "inline"
	case DisplayInlineBlock:
		return "inline-block"
	case DisplayFlex:
		return "flex"
	case DisplayInlineFlex:
		return "inline-flex"
	case DisplayListItem:
		return "list-item"
	case DisplayInlineListItem:
		return "inline list-item"
	case DisplayTable:
		return "table"
	case DisplayInlineTable:
		return "inline-table"
	case DisplayTableRow:
		return "table-row"
	case DisplayTableCell:
		return "table-cell"
	case DisplayTableRowGroup:
		return "table-row-group"
	case DisplayTableHeaderGroup:
		return "table-header-group"
	case DisplayTableFooterGroup:
		return "table-footer-group"
	case DisplayTableColumn:
		return "table-column"
	case DisplayTableColumnGroup:
		return "table-column-group"
	case DisplayTableCaption:
		return "table-caption"
	case DisplayGrid:
		return "grid"
	case DisplayInlineGrid:
		return "inline-grid"
	case DisplayContents:
		return "contents"
	}
	return ""
}

func PositionKeyword(p Position) string {
	switch p {
	case PositionStatic:
		return "static"
	case PositionRelative:
		return "relative"
	case PositionAbsolute:
		return "absolute"
	case PositionFixed:
		return "fixed"
	case PositionSticky:
		return "sticky"
	}
	return ""
}

func FloatKeyword(f Float) string {
	switch f {
	case FloatNone:
		return "none"
	case FloatLeft:
		return "left"
	case FloatRight:
		return "right"
	}
	return ""
}

func ClearKeyword(c Clear) string {
	switch c {
	case ClearNone:
		return "none"
	case ClearLeft:
		return "left"
	case ClearRight:
		return "right"
	case ClearBoth:
		return "both"
	}
	return ""
}

func OverflowKeyword(o Overflow) string {
	switch o {
	case OverflowVisible:
		return "visible"
	case OverflowHidden:
		return "hidden"
	case OverflowScroll:
		return "scroll"
	case OverflowAuto:
		return "auto"
	case OverflowClip:
		return "clip"
	}
	return ""
}

func BoxSizingKeyword(b BoxSizing) string {
	switch b {
	case BoxSizingContentBox:
		return "content-box"
	case BoxSizingBorderBox:
		return "border-box"
	}
	return ""
}

func TextAlignKeyword(t TextAlign) string {
	switch t {
	case TextAlignStart:
		return "start"
	case TextAlignLeft:
		return "left"
	case TextAlignRight:
		return "right"
	case TextAlignCenter:
		return "center"
	case TextAlignJustify:
		return "justify"
	}
	return ""
}

func WhiteSpaceKeyword(w WhiteSpace) string {
	switch w {
	case WhiteSpaceNormal:
		return "normal"
	case WhiteSpaceNowrap:
		return "nowrap"
	case WhiteSpacePre:
		return "pre"
	case WhiteSpacePrewrite:
		return "pre-wrap"
	case WhiteSpacePreline:
		return "pre-line"
	}
	return ""
}

func FontStyleKeyword(f FontStyle) string {
	switch f {
	case FontStyleNormal:
		return "normal"
	case FontStyleItalic:
		return "italic"
	case FontStyleOblique:
		return "oblique"
	}
	return ""
}
