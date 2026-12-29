package style

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/frame"
)

func applyDisplay(cs *ComputedStyle, value string) {
	cs.FlowRoot = value == "flow-root"
	d, ok := parseDisplay(value)
	if !ok {
		return
	}
	cs.Display = d
	if cs.FlowRoot {
		cs.Display = DisplayBlock
	}
}

func parseDisplay(v string) (Display, bool) {
	switch v {
	case "none":
		return DisplayNone, true
	case "block":
		return DisplayBlock, true
	case "inline":
		return DisplayInline, true
	case "inline-block":
		return DisplayInlineBlock, true
	case "flex", "-webkit-flex":
		return DisplayFlex, true
	case "inline-flex", "-webkit-inline-flex":
		return DisplayInlineFlex, true
	case "grid":
		return DisplayGrid, true
	case "inline-grid":
		return DisplayInlineGrid, true
	case "contents":
		return DisplayContents, true
	case "list-item", "block list-item":
		return DisplayListItem, true
	case "inline list-item":
		return DisplayInlineListItem, true
	case "table":
		return DisplayTable, true
	case "inline-table":
		return DisplayInlineTable, true
	case "table-row":
		return DisplayTableRow, true
	case "table-cell":
		return DisplayTableCell, true
	case "table-row-group":
		return DisplayTableRowGroup, true
	case "table-header-group":
		return DisplayTableHeaderGroup, true
	case "table-footer-group":
		return DisplayTableFooterGroup, true
	case "table-column":
		return DisplayTableColumn, true
	case "table-column-group":
		return DisplayTableColumnGroup, true
	case "table-caption":
		return DisplayTableCaption, true
	case "flow-root":
		return DisplayBlock, true
	}
	return DisplayInline, false
}

func parsePosition(v string) Position {
	switch v {
	case "relative":
		return PositionRelative
	case "absolute":
		return PositionAbsolute
	case "fixed":
		return PositionFixed
	case "sticky":
		return PositionSticky
	}
	return PositionStatic
}

func parseFloatProp(v string) Float {
	switch v {
	case "left":
		return FloatLeft
	case "right":
		return FloatRight
	}
	return FloatNone
}

func parseClear(v string) Clear {
	switch v {
	case "left":
		return ClearLeft
	case "right":
		return ClearRight
	case "both":
		return ClearBoth
	}
	return ClearNone
}

func parseOverflowProp(v string) Overflow {
	switch v {
	case "hidden":
		return OverflowHidden
	case "scroll":
		return OverflowScroll
	case "auto":
		return OverflowAuto
	case "clip":
		return OverflowClip
	}
	return OverflowVisible
}

func parseTextAlign(v, dir string) TextAlign {
	v = strings.TrimSpace(strings.ToLower(v))
	switch v {
	case "left":
		return TextAlignLeft
	case "right":
		return TextAlignRight
	case "center":
		return TextAlignCenter
	case "justify":
		return TextAlignJustify
	case "start":
		return TextAlignStart
	case "end":
		if dir == "rtl" {
			return TextAlignLeft
		}
		return TextAlignRight
	}
	return TextAlignStart
}

func parseWhiteSpace(v string) WhiteSpace {
	switch v {
	case "nowrap":
		return WhiteSpaceNowrap
	case "pre":
		return WhiteSpacePre
	case "pre-wrap":
		return WhiteSpacePrewrite
	case "pre-line":
		return WhiteSpacePreline
	}
	return WhiteSpaceNormal
}

func relativeFontWeight(current FontWeight, bolder bool) FontWeight {
	w := float32(current)
	if bolder {
		switch {
		case w < 350:
			return 400
		case w < 550:
			return 700
		case w < 900:
			return 900
		default:
			return current
		}
	}
	switch {
	case w <= 100:
		return current
	case w < 550:
		return 100
	case w < 750:
		return 400
	default:
		return 700
	}
}

func parseFontWeight(v string) FontWeight {
	switch v {
	case "bold":
		return WeightBold
	case "bolder":
		return WeightBold
	case "lighter":
		return 100
	case "normal":
		return WeightNormal
	}
	if parsed := css.ParseValue(v); parsed.Type == css.ValueNumber {
		return FontWeight(parsed.Num)
	}
	return WeightNormal
}

func parseFontStyle(v string) FontStyle {
	switch v {
	case "italic":
		return FontStyleItalic
	case "oblique":
		return FontStyleOblique
	}
	return FontStyleNormal
}

var fontFamilies = map[string]frame.FontFamily{
	"serif":                  frame.FontTimes,
	"times":                  frame.FontTimes,
	"times new roman":        frame.FontTimes,
	"liberation serif":       frame.FontTimes,
	"sans-serif":             frame.FontArial,
	"arial":                  frame.FontArial,
	"helvetica":              frame.FontHelvetica,
	"helvetica neue":         frame.FontHelvetica,
	"liberation sans":        frame.FontArial,
	"dejavu sans":            frame.FontArial,
	"system-ui":              frame.FontArial,
	"-apple-system":          frame.FontArial,
	"ui-serif":               frame.FontGeorgia,
	"ui-sans-serif":          frame.FontArial,
	"ui-monospace":           frame.FontCourier,
	"ui-rounded":             frame.FontGeorgia,
	"applesystemuiserif":     frame.FontGeorgia,
	"applesystemuisansserif": frame.FontArial,
	"applesystemuimonospace": frame.FontCourier,
	"applesystemuirounded":   frame.FontGeorgia,
	"segoe ui":               frame.FontArial,
	"monospace":              frame.FontCourier,
	"courier":                frame.FontCourier,
	"courier new":            frame.FontCourier,
	"menlo":                  frame.FontCourier,
	"consolas":               frame.FontCourier,
	"georgia":                frame.FontGeorgia,
	"cursive":                frame.FontGeorgia,
	"fantasy":                frame.FontGeorgia,
	"verdana":                frame.FontVerdana,
	"tahoma":                 frame.FontVerdana,
	"go":                     frame.FontGo,
	"go regular":             frame.FontGo,
}

func parseAspectRatio(v string) float32 {
	v = strings.TrimSpace(v)
	if v == "" || v == "none" || v == "auto" {
		return 0
	}
	lower := strings.ToLower(v)
	if strings.HasPrefix(lower, "auto ") {
		v = strings.TrimSpace(v[5:])
	}
	parts := strings.Split(v, "/")
	if len(parts) == 2 {
		w, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 32)
		h, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 32)
		if err1 == nil && err2 == nil && w > 0 && h > 0 {
			return float32(w / h)
		}
		return 0
	}
	if len(parts) == 1 {
		w, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 32)
		if err == nil && w > 0 {
			return float32(w)
		}
	}
	return 0
}

func parseQuotes(value string) []string {
	v := strings.TrimSpace(value)
	lower := strings.ToLower(v)
	if lower == "none" {
		return []string{}
	}
	if lower == "auto" {
		return []string{"“", "”", "‘", "’"}
	}
	var quotes []string
	i := 0
	for i < len(v) {
		for i < len(v) && (v[i] == ' ' || v[i] == '\t' || v[i] == '\n' || v[i] == '\r') {
			i++
		}
		if i >= len(v) {
			break
		}
		if v[i] == '"' || v[i] == '\'' {
			quoteChar := v[i]
			i++
			var sb strings.Builder
			for i < len(v) {
				if v[i] == '\\' && i+1 < len(v) {
					sb.WriteByte(v[i])
					i++
					sb.WriteByte(v[i])
					i++
					continue
				}
				if v[i] == quoteChar {
					break
				}
				sb.WriteByte(v[i])
				i++
			}
			str := css.DecodeEscapes(sb.String())
			quotes = append(quotes, str)
			if i < len(v) && v[i] == quoteChar {
				i++
			}
		} else {
			i++
		}
	}
	if len(quotes)%2 != 0 {
		quotes = quotes[:len(quotes)-1]
	}
	if len(quotes) == 0 {
		return []string{}
	}
	return quotes
}
