package style

import (
	"math"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func applyFlexGridProperty(cs *ComputedStyle, prop, value string, parsed css.Value, parentFontSize float32, fonts *CustomFonts, author bool) bool {
	switch prop {
	case "flex-direction":
		cs.FlexDirection = parseFlexDirection(value)
	case "flex-wrap":
		cs.FlexWrap = parseFlexWrap(value)
	case "flex-flow":
		parseFlexFlow(cs, value)
	case "justify-content":
		if validAlignKeyword(value) {
			cs.JustifyContent = strings.ToLower(strings.TrimSpace(value))
		}
	case "justify-self":
		if validAlignKeyword(value) {
			cs.JustifySelf = strings.ToLower(strings.TrimSpace(value))
		}
	case "align-items":
		if lower := strings.ToLower(strings.TrimSpace(value)); lower != "auto" && validAlignKeyword(lower) {
			cs.AlignItems = lower
		}
	case "align-self":
		if validAlignKeyword(value) {
			cs.AlignSelf = strings.ToLower(strings.TrimSpace(value))
		}
	case "place-self":
		var partsBuf [8]string
		parts := splitTopLevelSpaceBuf(value, partsBuf[:0])
		if len(parts) > 0 {
			cs.AlignSelf = parts[0]
			cs.JustifySelf = parts[0]
		}
		if len(parts) > 1 {
			cs.JustifySelf = parts[1]
		}
	case "place-content":
		var partsBuf [8]string
		parts := splitTopLevelSpaceBuf(value, partsBuf[:0])
		if len(parts) > 0 && validAlignKeyword(parts[0]) {
			cs.AlignContent = strings.ToLower(strings.TrimSpace(parts[0]))
			cs.JustifyContent = cs.AlignContent
		}
		if len(parts) > 1 && validAlignKeyword(parts[1]) {
			cs.JustifyContent = strings.ToLower(strings.TrimSpace(parts[1]))
		}
	case "place-items":
		var partsBuf [8]string
		parts := splitTopLevelSpaceBuf(value, partsBuf[:0])
		if len(parts) > 0 && validAlignKeyword(parts[0]) {
			cs.AlignItems = strings.ToLower(strings.TrimSpace(parts[0]))
			cs.JustifyItems = cs.AlignItems
		}
		if len(parts) > 1 && validAlignKeyword(parts[1]) {
			cs.JustifyItems = strings.ToLower(strings.TrimSpace(parts[1]))
		}
	case "flex-grow":
		if f, ok := flexFactor(value); ok {
			cs.FlexGrow = f
		}
	case "flex-shrink":
		if f, ok := flexFactor(value); ok {
			cs.FlexShrink = f
		}
	case "flex-basis":
		if kw := parseIntrinsicSizeKeyword(value); kw != IntrinsicSizeNone {
			cs.FlexBasisIntrinsic = kw
			cs.FlexBasis = -1
		} else {
			cs.FlexBasisIntrinsic = IntrinsicSizeNone
			cs.FlexBasis = resolveLength(parsed, -1)
		}
		cs.FlexBasisRaw = strings.TrimSpace(value)
	case "flex-line-count":
		if n, ok := ParseFlexLineCount(value); ok {
			cs.FlexLineCount = n
		}
	case "order":
		if parsed.Type == css.ValueNumber && parsed.Num == math.Trunc(parsed.Num) {
			cs.Order = int(parsed.Num)
		}
	case "object-fit":
		cs.ObjectFit = value
	case "image-rendering":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "auto", "crisp-edges", "pixelated", "optimizequality", "optimizespeed", "high-quality", "smooth":
			cs.ImageRendering = v
		}
	case "gap", "grid-gap":
		var partsBuf [8]string
		parts := splitTopLevelSpaceBuf(value, partsBuf[:0])
		if len(parts) == 1 {
			g := resolveLengthEm(css.ParseValue(parts[0]), 0, cs.FontSize, cs.rootFontSize)
			cs.RowGap, cs.ColumnGap = g, g
			cs.ColumnGapNormal = parts[0] == "normal"
		} else if len(parts) >= 2 {
			cs.RowGap = resolveLengthEm(css.ParseValue(parts[0]), 0, cs.FontSize, cs.rootFontSize)
			cs.ColumnGap = resolveLengthEm(css.ParseValue(parts[1]), 0, cs.FontSize, cs.rootFontSize)
			cs.ColumnGapNormal = parts[1] == "normal"
		}
	case "row-gap", "grid-row-gap":
		cs.RowGap = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "column-gap", "grid-column-gap":
		cs.ColumnGap = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		cs.ColumnGapNormal = value == "normal"
	case "column-count":
		if value == "auto" {
			cs.ColumnCount = 0
		} else if parsed.Type == css.ValueNumber && parsed.Num >= 1 && parsed.Num <= 2147483647 && math.Trunc(parsed.Num) == parsed.Num {
			cs.ColumnCount = int(parsed.Num)
		}
	case "columns":
		cs.ColumnCount = 0
		for _, tok := range strings.Fields(value) {
			if n := css.ParseValue(tok); n.Type == css.ValueNumber && n.Num >= 1 && n.Num <= 2147483647 && math.Trunc(n.Num) == n.Num {
				cs.ColumnCount = int(n.Num)
			}
		}
	case "column-span":
		cs.ColumnSpanAll = value == "all"
	case "break-before", "break-after":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "auto", "avoid", "avoid-column", "avoid-page", "column", "left", "page", "recto", "right", "verso":
			if prop == "break-before" {
				cs.ensureRare().BreakBefore = v
			} else {
				cs.ensureRare().BreakAfter = v
			}
		}
	case "-webkit-column-break-before", "-webkit-column-break-after":
		v := strings.ToLower(strings.TrimSpace(value))
		mapped := ""
		switch v {
		case "auto", "avoid":
			mapped = v
		case "always":
			mapped = "column"
		}
		if mapped != "" {
			if prop == "-webkit-column-break-before" {
				cs.ensureRare().BreakBefore = mapped
			} else {
				cs.ensureRare().BreakAfter = mapped
			}
		}
	case "page-break-before", "page-break-after":
		v := strings.ToLower(strings.TrimSpace(value))
		mapped := ""
		switch v {
		case "auto", "avoid", "left", "right":
			mapped = v
		case "always":
			mapped = "page"
		}
		if mapped != "" {
			if prop == "page-break-before" {
				cs.ensureRare().BreakBefore = mapped
			} else {
				cs.ensureRare().BreakAfter = mapped
			}
		}
	case "break-inside":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "avoid", "avoid-column":
			cs.BreakInsideAvoid = true
			cs.ensureRare().BreakInside = v
		case "auto", "avoid-page", "avoid-region":
			cs.BreakInsideAvoid = false
			cs.ensureRare().BreakInside = v
		}
	case "-webkit-column-break-inside", "page-break-inside":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "auto":
			cs.BreakInsideAvoid = false
			cs.ensureRare().BreakInside = "auto"
		case "avoid":
			cs.BreakInsideAvoid = true
			cs.ensureRare().BreakInside = "avoid"
		}
	case "grid-template-columns":
		cs.GridTemplateColumns = value
	case "grid-template-rows":
		cs.GridTemplateRows = value
	case "grid-template-areas":
		cs.GridTemplateAreas = value
	case "grid-auto-flow":
		switch v := strings.ToLower(strings.TrimSpace(value)); v {
		case "row", "column", "row dense", "column dense", "dense":
			cs.GridAutoFlow = v
		}
	case "grid-auto-columns":
		cs.GridAutoColumns = strings.TrimSpace(value)
	case "grid-auto-rows":
		cs.GridAutoRows = strings.TrimSpace(value)
	case "grid-template":
		parseGridTemplateShorthand(cs, value)
	case "grid-area":
		parseGridAreaShorthand(cs, value)
	case "grid-column":
		cs.GridColumn = strings.TrimSpace(value)
		cs.GridColumnSpan = parseGridSpan(cs.GridColumn)
	case "grid-column-start":
		cs.GridColumn = buildGridPlacement(strings.TrimSpace(value), extractGridEnd(cs.GridColumn))
		cs.GridColumnSpan = parseGridSpan(cs.GridColumn)
	case "grid-column-end":
		cs.GridColumn = buildGridPlacement(extractGridStart(cs.GridColumn), strings.TrimSpace(value))
		cs.GridColumnSpan = parseGridSpan(cs.GridColumn)
	case "grid-row":
		cs.GridRow = strings.TrimSpace(value)
		cs.GridRowSpan = parseGridSpan(cs.GridRow)
	case "grid-row-start":
		cs.GridRow = buildGridPlacement(strings.TrimSpace(value), extractGridEnd(cs.GridRow))
		cs.GridRowSpan = parseGridSpan(cs.GridRow)
	case "grid-row-end":
		cs.GridRow = buildGridPlacement(extractGridStart(cs.GridRow), strings.TrimSpace(value))
		cs.GridRowSpan = parseGridSpan(cs.GridRow)
	case "justify-items":
		if validAlignKeyword(value) {
			cs.JustifyItems = strings.ToLower(strings.TrimSpace(value))
		}
	case "align-content":
		if validAlignKeyword(value) {
			cs.AlignContent = strings.ToLower(strings.TrimSpace(value))
		}
	case "flex":
		parseFlexShorthand(cs, value)

	case "table-layout":
		cs.TableLayout = value
	case "caption-side":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "top", "bottom", "block-start", "block-end", "inline-start", "inline-end":
			cs.CaptionSide = v
		}
	case "empty-cells":
		v := strings.ToLower(strings.TrimSpace(value))
		if v == "show" || v == "hide" {
			cs.EmptyCells = v
		}
	case "overlay":
		v := strings.ToLower(strings.TrimSpace(value))
		if v == "auto" || v == "none" {
			cs.Overlay = v
		}
	case "border-collapse":
		cs.BorderCollapse = value == "collapse"
	case "border-spacing":
		var partsBuf [8]string
		parts := splitTopLevelSpaceBuf(value, partsBuf[:0])
		if len(parts) > 0 {
			h := resolveBorderSpacingLength(parts[0], cs.FontSize)
			v := h
			if len(parts) > 1 {
				v = resolveBorderSpacingLength(parts[1], cs.FontSize)
			}
			if h < 0 {
				h = 0
			}
			if v < 0 {
				v = 0
			}
			cs.BorderSpacingH = h
			cs.BorderSpacingV = v
		}

	default:
		return false
	}
	return true
}
