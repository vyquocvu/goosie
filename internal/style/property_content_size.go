package style

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func applyContentSizeProperty(cs *ComputedStyle, prop, value string, parsed css.Value, parentFontSize float32, fonts *CustomFonts, author bool) bool {
	switch prop {
	case "content":
		cs.ContentRaw = strings.TrimSpace(value)
		if parsed.Type == css.ValueString {
			cs.Content = parsed.Str
			cs.ContentIsString = true
		} else if parts, ok := ParseContentParts(value); ok {
			cs.Content = ""
			cs.ContentIsString = false
			cs.ContentParts = parts
		} else {
			cs.Content = value
			cs.ContentIsString = false
		}
	case "counter-reset":
		cs.CounterReset = ParseCounterDecls(value, 0)
		cs.ensureRare().CounterResetRaw = strings.TrimSpace(value)
	case "counter-set":
		cs.CounterSet = ParseCounterDecls(value, 0)
		cs.ensureRare().CounterSetRaw = strings.TrimSpace(value)
	case "counter-increment":
		cs.CounterIncrement = ParseCounterDecls(value, 1)
		cs.ensureRare().CounterIncrementRaw = strings.TrimSpace(value)
	case "contain":
		cs.Contain = strings.ToLower(strings.TrimSpace(value))
	case "opacity":
		if v, percent, ok := css.EvalOpacity(value); ok {
			if percent {
				v /= 100
			}
			cs.Opacity = clampOpacity(v)
		}
	case "z-index":
		if value == "auto" {
			cs.HasZIndex = false
		} else if parsed.Type == css.ValueFunc {
			if v, ok := css.EvalFuncWithRem(parsed.Func, parsed.Str, cs.FontSize, 16, 1440, 900); ok {
				cs.HasZIndex = true
				cs.ZIndex = int32(v)
			}
		} else {
			cs.HasZIndex = true
			cs.ZIndex = int32(parsed.Num)
		}

	case "container-type":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "normal", "size", "inline-size":
			cs.ContainerType = v
		default:
			cs.ContainerType = "normal"
		}
	case "container-name":
		cs.ContainerName = normalizeContainerName(value)
	case "container":
		parts := strings.Split(value, "/")
		if len(parts) == 2 {
			name := strings.TrimSpace(parts[0])
			typ := strings.ToLower(strings.TrimSpace(parts[1]))
			if name == "none" {
				cs.ContainerName = ""
			} else {
				cs.ContainerName = name
			}
			switch typ {
			case "normal", "size", "inline-size":
				cs.ContainerType = typ
			default:
				cs.ContainerType = "normal"
			}
		} else {
			val := strings.TrimSpace(value)
			valLower := strings.ToLower(val)
			if valLower == "normal" || valLower == "size" || valLower == "inline-size" {
				cs.ContainerType = valLower
				cs.ContainerName = ""
			} else if valLower == "none" {
				cs.ContainerName = ""
				cs.ContainerType = "normal"
			} else {
				cs.ContainerName = val
				cs.ContainerType = "normal"
			}
		}

	case "width", "inline-size":
		if sizeSlotIsHeight(prop, cs.WritingMode) {
			applyHeightSize(cs, value, parsed)
		} else {
			applyWidthSize(cs, value, parsed)
		}
	case "height", "block-size":
		if sizeSlotIsHeight(prop, cs.WritingMode) {
			applyHeightSize(cs, value, parsed)
		} else {
			applyWidthSize(cs, value, parsed)
		}
	case "min-width", "min-inline-size":
		if sizeSlotIsHeight(prop, cs.WritingMode) {
			applyMinHeightSize(cs, value, parsed)
		} else {
			applyMinWidthSize(cs, value, parsed)
		}
	case "min-height", "min-block-size":
		if sizeSlotIsHeight(prop, cs.WritingMode) {
			applyMinHeightSize(cs, value, parsed)
		} else {
			applyMinWidthSize(cs, value, parsed)
		}
	case "max-width", "max-inline-size":
		if sizeSlotIsHeight(prop, cs.WritingMode) {
			applyMaxHeightSize(cs, value, parsed)
		} else {
			applyMaxWidthSize(cs, value, parsed)
		}
	case "max-height", "max-block-size":
		if sizeSlotIsHeight(prop, cs.WritingMode) {
			applyMaxHeightSize(cs, value, parsed)
		} else {
			applyMaxWidthSize(cs, value, parsed)
		}

	default:
		return false
	}
	return true
}
