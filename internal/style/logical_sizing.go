package style

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func writingModeVertical(wm string) bool {
	switch wm {
	case "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr":
		return true
	}
	return false
}

func sizeSlotIsHeight(prop, wm string) bool {
	p := strings.TrimPrefix(prop, "min-")
	p = strings.TrimPrefix(p, "max-")
	switch p {
	case "height":
		return true
	case "block-size":
		return !writingModeVertical(wm)
	case "inline-size":
		return writingModeVertical(wm)
	}
	return false
}

func isSizeProperty(prop string) bool {
	switch prop {
	case "width", "height", "min-width", "min-height", "max-width", "max-height",
		"inline-size", "block-size", "min-inline-size", "min-block-size", "max-inline-size", "max-block-size":
		return true
	}
	return false
}

func resetSizeSlots(cs *ComputedStyle) {
	cs.Width, cs.WidthCalc, cs.WidthIntrinsic = -1, DeferredLength{}, IntrinsicSizeNone
	cs.WidthStretch = false
	cs.Height, cs.HeightCalc = -1, DeferredLength{}
	cs.HeightStretch = false
	if cs.Rare != nil {
		r := cs.ensureRare()
		r.WidthAnchor = ""
		r.HeightAnchor = ""
	}
	cs.MinWidth, cs.MinWidthCalc, cs.MinWidthAuto = 0, DeferredLength{}, true
	cs.MinHeight, cs.MinHeightCalc, cs.MinHeightAuto = 0, DeferredLength{}, true
	cs.MaxWidth, cs.MaxWidthCalc = -1, DeferredLength{}
	cs.MaxHeight, cs.MaxHeightCalc = -1, DeferredLength{}
	cs.MinWidthIntrinsic, cs.MaxWidthIntrinsic = IntrinsicSizeNone, IntrinsicSizeNone
}

func preResolveWritingMode(cs, parent *ComputedStyle, winner string, vars *varExpander) {
	value := winner
	if vars != nil && hasSubstitution(value) {
		vars.failed = false
		value = vars.expand(value)
		if vars.failed || strings.TrimSpace(value) == "" {
			return
		}
	}
	if kw, ok := cssWideKeywordValue(css.ParseValue(value)); ok {
		switch kw {
		case "inherit", "unset":
			if parent != nil && parent.WritingMode != "" {
				cs.WritingMode = parent.WritingMode
			}
		case "initial", "revert", "revert-layer":
			cs.WritingMode = "horizontal-tb"
		}
		return
	}
	switch v := strings.ToLower(strings.TrimSpace(value)); v {
	case "horizontal-tb", "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr":
		cs.WritingMode = v
	}
}

func applyWidthSize(cs *ComputedStyle, value string, parsed css.Value) {
	if kw := parseIntrinsicSizeKeyword(value); kw != IntrinsicSizeNone {
		cs.Width, cs.WidthCalc, cs.WidthIntrinsic = -1, DeferredLength{}, kw
		if cs.Rare != nil {
			cs.ensureRare().WidthAnchor = ""
		}
		cs.WidthStretch = false
		return
	}
	cs.WidthIntrinsic = IntrinsicSizeNone
	cs.WidthStretch = false
	if isAnchorSizeFunc(value) {
		cs.ensureRare().WidthAnchor = extractAnchorArgs(value)
		cs.WidthCalc = DeferredLength{}
		cs.Width = -1
	} else if d, ok := deferPercentFunc(parsed, cs.FontSize, cs.rootFontSize); ok {
		cs.WidthCalc, cs.Width = d, -1
		if cs.Rare != nil {
			cs.ensureRare().WidthAnchor = ""
		}
	} else {
		cs.WidthCalc = DeferredLength{}
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "stretch", "fill-available", "-webkit-fill-available", "-moz-available":
			cs.Width = -1
			cs.WidthStretch = true
			if cs.Rare != nil {
				cs.ensureRare().WidthAnchor = ""
			}
		default:
			cs.Width = resolveLengthEm(parsed, -1, cs.FontSize, cs.rootFontSize)
			if cs.Rare != nil {
				cs.ensureRare().WidthAnchor = ""
			}
		}
	}
}

func applyHeightSize(cs *ComputedStyle, value string, parsed css.Value) {
	cs.HeightContentSized = false
	if isAnchorSizeFunc(value) {
		cs.ensureRare().HeightAnchor = extractAnchorArgs(value)
	} else if d, ok := deferPercentFunc(parsed, cs.FontSize, cs.rootFontSize); ok {
		cs.HeightCalc, cs.Height = d, -1
	} else {
		cs.HeightCalc = DeferredLength{}
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "max-content", "min-content", "fit-content", "-moz-fit-content":
			cs.Height = -1
			cs.HeightContentSized = true
			return
		case "stretch", "fill-available", "-webkit-fill-available", "-moz-available":
			cs.Height = -1
			cs.HeightStretch = true
			return
		}
		cs.Height = resolveLengthEm(parsed, -1, cs.FontSize, cs.rootFontSize)
	}
}

func applyMinWidthSize(cs *ComputedStyle, value string, parsed css.Value) {
	if kw := parseIntrinsicSizeKeyword(value); kw != IntrinsicSizeNone {
		cs.MinWidthCalc, cs.MinWidth, cs.MinWidthAuto, cs.MinWidthIntrinsic = DeferredLength{}, 0, false, kw
		return
	}
	cs.MinWidthIntrinsic = IntrinsicSizeNone
	if d, ok := deferPercentFunc(parsed, cs.FontSize, cs.rootFontSize); ok {
		cs.MinWidthCalc, cs.MinWidth = d, 0
		cs.MinWidthAuto = false
	} else {
		cs.MinWidthCalc = DeferredLength{}
		cs.MinWidthAuto = valueIsAuto(parsed)
		cs.MinWidth = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	}
}

func applyMinHeightSize(cs *ComputedStyle, value string, parsed css.Value) {
	if isFitContentKeyword(value) {
		cs.MinHeightCalc, cs.MinHeight, cs.MinHeightAuto = DeferredLength{}, 0, true
		return
	}
	cs.MinHeightAuto = valueIsAuto(parsed) || (parsed.Type == css.ValueKeyword && strings.EqualFold(strings.TrimSpace(value), "auto"))
	if d, ok := deferPercentFunc(parsed, cs.FontSize, cs.rootFontSize); ok {
		cs.MinHeightCalc, cs.MinHeight = d, 0
	} else {
		cs.MinHeightCalc = DeferredLength{}
		cs.MinHeight = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	}
}

func applyMaxWidthSize(cs *ComputedStyle, value string, parsed css.Value) {
	if kw := parseIntrinsicSizeKeyword(value); kw != IntrinsicSizeNone {
		cs.MaxWidthCalc, cs.MaxWidth, cs.MaxWidthIntrinsic = DeferredLength{}, -1, kw
		return
	}
	cs.MaxWidthIntrinsic = IntrinsicSizeNone
	if d, ok := deferPercentFunc(parsed, cs.FontSize, cs.rootFontSize); ok {
		cs.MaxWidthCalc, cs.MaxWidth = d, -1
	} else {
		cs.MaxWidthCalc = DeferredLength{}
		cs.MaxWidth = resolveMaxLength(parsed, cs.FontSize, cs.rootFontSize)
	}
}

func applyMaxHeightSize(cs *ComputedStyle, value string, parsed css.Value) {
	if isFitContentKeyword(value) {
		cs.MaxHeightCalc, cs.MaxHeight = DeferredLength{}, -1
		return
	}
	if d, ok := deferPercentFunc(parsed, cs.FontSize, cs.rootFontSize); ok {
		cs.MaxHeightCalc, cs.MaxHeight = d, -1
	} else {
		cs.MaxHeightCalc = DeferredLength{}
		cs.MaxHeight = resolveMaxLength(parsed, cs.FontSize, cs.rootFontSize)
	}
}

func isFitContentKeyword(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "fit-content", "-moz-fit-content":
		return true
	}
	return false
}

func copySizeProperty(cs, src *ComputedStyle, prop string) {
	destHeight := sizeSlotIsHeight(prop, cs.WritingMode)
	srcHeight := sizeSlotIsHeight(prop, src.WritingMode)
	if strings.HasPrefix(prop, "min-") {
		if destHeight {
			if srcHeight {
				cs.MinHeight, cs.MinHeightCalc, cs.MinHeightAuto = src.MinHeight, src.MinHeightCalc, src.MinHeightAuto
			} else {
				cs.MinHeight, cs.MinHeightCalc, cs.MinHeightAuto = src.MinWidth, src.MinWidthCalc, src.MinWidthAuto
			}
		} else if srcHeight {
			cs.MinWidth, cs.MinWidthCalc, cs.MinWidthAuto = src.MinHeight, src.MinHeightCalc, src.MinHeightAuto
			cs.MinWidthIntrinsic = IntrinsicSizeNone
		} else {
			cs.MinWidth, cs.MinWidthCalc, cs.MinWidthAuto = src.MinWidth, src.MinWidthCalc, src.MinWidthAuto
			cs.MinWidthIntrinsic = src.MinWidthIntrinsic
		}
		return
	}
	if strings.HasPrefix(prop, "max-") {
		if destHeight {
			if srcHeight {
				cs.MaxHeight, cs.MaxHeightCalc = src.MaxHeight, src.MaxHeightCalc
			} else {
				cs.MaxHeight, cs.MaxHeightCalc = src.MaxWidth, src.MaxWidthCalc
			}
		} else if srcHeight {
			cs.MaxWidth, cs.MaxWidthCalc = src.MaxHeight, src.MaxHeightCalc
			cs.MaxWidthIntrinsic = IntrinsicSizeNone
		} else {
			cs.MaxWidth, cs.MaxWidthCalc = src.MaxWidth, src.MaxWidthCalc
			cs.MaxWidthIntrinsic = src.MaxWidthIntrinsic
		}
		return
	}
	var srcAnchor string
	if destHeight {
		if srcHeight {
			cs.Height, cs.HeightCalc = src.Height, src.HeightCalc
			if src.Rare != nil {
				srcAnchor = src.Rare.HeightAnchor
			}
			if srcAnchor != "" || cs.Rare != nil {
				cs.ensureRare().HeightAnchor = srcAnchor
			}
			cs.HeightStretch = src.HeightStretch
		} else {
			cs.Height, cs.HeightCalc = src.Width, src.WidthCalc
			if src.Rare != nil {
				srcAnchor = src.Rare.WidthAnchor
			}
			if srcAnchor != "" || cs.Rare != nil {
				cs.ensureRare().HeightAnchor = srcAnchor
			}
			cs.HeightStretch = src.WidthStretch
		}
	} else if srcHeight {
		cs.Width, cs.WidthCalc, cs.WidthIntrinsic = src.Height, src.HeightCalc, IntrinsicSizeNone
		if src.Rare != nil {
			srcAnchor = src.Rare.HeightAnchor
		}
		if srcAnchor != "" || cs.Rare != nil {
			cs.ensureRare().WidthAnchor = srcAnchor
		}
		cs.WidthStretch = src.HeightStretch
	} else {
		cs.Width, cs.WidthCalc, cs.WidthIntrinsic = src.Width, src.WidthCalc, src.WidthIntrinsic
		if src.Rare != nil {
			srcAnchor = src.Rare.WidthAnchor
		}
		if srcAnchor != "" || cs.Rare != nil {
			cs.ensureRare().WidthAnchor = srcAnchor
		}
		cs.WidthStretch = src.WidthStretch
	}
}

func borderBlockStartSide(cs *ComputedStyle) int {
	switch cs.WritingMode {
	case "vertical-rl", "sideways-rl":
		return 1
	case "vertical-lr", "sideways-lr":
		return 3
	}
	return 0
}

func borderBlockEndSide(cs *ComputedStyle) int {
	switch cs.WritingMode {
	case "vertical-rl", "sideways-rl":
		return 3
	case "vertical-lr", "sideways-lr":
		return 1
	}
	return 2
}

func borderInlineStartSide(cs *ComputedStyle) int {
	switch cs.WritingMode {
	case "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr":
		return 0
	}
	if cs.Direction == "rtl" {
		return 1
	}
	return 3
}

func borderInlineEndSide(cs *ComputedStyle) int {
	switch cs.WritingMode {
	case "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr":
		return 2
	}
	if cs.Direction == "rtl" {
		return 3
	}
	return 1
}

func (cs *ComputedStyle) setMarginSide(side int, v float32, auto bool) {
	switch side {
	case 0:
		cs.MarginTop, cs.MarginTopAuto = v, auto
	case 1:
		cs.MarginRight, cs.MarginRightAuto = v, auto
	case 2:
		cs.MarginBottom, cs.MarginBottomAuto = v, auto
	default:
		cs.MarginLeft, cs.MarginLeftAuto = v, auto
	}
}

func logicalMarginAutos(value string) (bool, bool) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(value, partsBuf[:0])
	if len(parts) == 1 {
		return strIsAuto(parts[0]), strIsAuto(parts[0])
	}
	if len(parts) >= 2 {
		return strIsAuto(parts[0]), strIsAuto(parts[1])
	}
	return false, false
}
