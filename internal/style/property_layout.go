package style

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func applyLayoutProperty(cs *ComputedStyle, prop, value string, parsed css.Value, parentFontSize float32, fonts *CustomFonts, author bool) bool {
	switch prop {
	case "display":
		applyDisplay(cs, value)
	case "position":
		cs.Position = parsePosition(value)
	case "float":
		cs.Float = parseFloatProp(value)
	case "clear":
		cs.Clear = parseClear(value)
	case "overflow":
		fields := strings.Fields(strings.ToLower(value))
		if len(fields) == 0 {
			break
		}
		x := parseOverflowProp(fields[0])
		y := x
		if len(fields) > 1 {
			y = parseOverflowProp(fields[1])
		}
		cs.OverflowX, cs.OverflowY = x, y
		if x == y {
			cs.Overflow = x
		} else {
			cs.Overflow = OverflowVisible
		}
	case "overflow-x":
		cs.OverflowX = parseOverflowProp(value)
	case "overflow-y":
		cs.OverflowY = parseOverflowProp(value)
	case "box-sizing":
		if value == "border-box" {
			cs.BoxSizing = BoxSizingBorderBox
		} else if value == "content-box" {
			cs.BoxSizing = BoxSizingContentBox
		}
	case "visibility":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "inherit", "unset":
			if cs.Visibility == "" {
				cs.Visibility = "visible"
			}
		case "initial":
			cs.Visibility = "visible"
		default:
			cs.Visibility = v
		}
	case "content-visibility":
		val := strings.ToLower(strings.TrimSpace(value))
		if val == "hidden" || val == "auto" || val == "visible" {
			cs.ContentVisibility = val
		}
	case "contain-intrinsic-size":
		fields := strings.Fields(strings.ToLower(value))
		var lens []float32
		for _, f := range fields {
			if f == "auto" || f == "none" {
				continue
			}
			v := css.ParseValue(f)
			if lengthSpecified(v) {
				lens = append(lens, resolveLengthEm(v, 0, cs.FontSize, cs.rootFontSize))
			}
		}
		if len(lens) == 1 {
			cs.ContainIntrinsicWidth = lens[0]
			cs.ContainIntrinsicHeight = lens[0]
		} else if len(lens) >= 2 {
			cs.ContainIntrinsicWidth = lens[0]
			cs.ContainIntrinsicHeight = lens[1]
		}
	case "contain-intrinsic-width":
		fields := strings.Fields(strings.ToLower(value))
		for _, f := range fields {
			if f == "auto" || f == "none" {
				continue
			}
			v := css.ParseValue(f)
			if lengthSpecified(v) {
				cs.ContainIntrinsicWidth = resolveLengthEm(v, 0, cs.FontSize, cs.rootFontSize)
				break
			}
		}
	case "contain-intrinsic-height":
		fields := strings.Fields(strings.ToLower(value))
		for _, f := range fields {
			if f == "auto" || f == "none" {
				continue
			}
			v := css.ParseValue(f)
			if lengthSpecified(v) {
				cs.ContainIntrinsicHeight = resolveLengthEm(v, 0, cs.FontSize, cs.rootFontSize)
				break
			}
		}
	case "anchor-name":
		cs.ensureRare().AnchorName = strings.TrimSpace(value)
	case "position-anchor":
		cs.ensureRare().PositionAnchor = strings.TrimSpace(value)
	case "position-area":
		cs.ensureRare().PositionArea = strings.ToLower(strings.TrimSpace(value))
	case "text-wrap", "text-wrap-mode", "text-wrap-style":
		val := strings.ToLower(strings.TrimSpace(value))
		if val == "wrap" || val == "nowrap" || val == "balance" || val == "pretty" {
			cs.TextWrap = val
		}
	case "line-clamp", "-webkit-line-clamp":
		val := strings.TrimSpace(value)
		if strings.EqualFold(val, "none") {
			cs.LineClamp = 0
		} else if n, err := strconv.Atoi(val); err == nil && n >= 0 {
			cs.LineClamp = n
		}
	case "view-transition-name":
		val := strings.TrimSpace(value)
		if strings.EqualFold(val, "none") {
			cs.ensureRare().ViewTransitionName = "none"
		} else {
			cs.ensureRare().ViewTransitionName = val
		}
	case "scroll-timeline-name":
		cs.ensureRare().ScrollTimelineName = strings.TrimSpace(value)
	case "scroll-timeline-axis":
		val := strings.ToLower(strings.TrimSpace(value))
		if val == "block" || val == "inline" || val == "x" || val == "y" {
			cs.ensureRare().ScrollTimelineAxis = val
		}
	case "scroll-timeline":
		fields := strings.Fields(strings.TrimSpace(value))
		for _, f := range fields {
			lower := strings.ToLower(f)
			if lower == "block" || lower == "inline" || lower == "x" || lower == "y" {
				cs.ensureRare().ScrollTimelineAxis = lower
			} else {
				cs.ensureRare().ScrollTimelineName = f
			}
		}
	case "view-timeline-name":
		cs.ensureRare().ViewTimelineName = strings.TrimSpace(value)
	case "view-timeline-axis":
		val := strings.ToLower(strings.TrimSpace(value))
		if val == "block" || val == "inline" || val == "x" || val == "y" {
			cs.ViewTimelineAxis = val
		}
	case "view-timeline-inset":
		cs.ViewTimelineInset = strings.TrimSpace(value)
	case "view-timeline":
		fields := strings.Fields(strings.TrimSpace(value))
		for _, f := range fields {
			lower := strings.ToLower(f)
			if lower == "block" || lower == "inline" || lower == "x" || lower == "y" {
				cs.ViewTimelineAxis = lower
			} else {
				cs.ensureRare().ViewTimelineName = f
			}
		}
	case "animation-timeline":
		cs.AnimationTimeline = strings.TrimSpace(value)
	case "scroll-behavior":
		switch strings.TrimSpace(strings.ToLower(value)) {
		case "auto", "smooth":
			cs.ensureRare().ScrollBehavior = strings.TrimSpace(strings.ToLower(value))
		}
	case "scroll-snap-type":
		fields := strings.Fields(strings.ToLower(value))
		if len(fields) == 1 {
			if fields[0] == "none" {
				cs.ScrollSnapType = "none"
			} else if fields[0] == "mandatory" || fields[0] == "proximity" {
				cs.ScrollSnapStrictness = fields[0]
			} else {
				cs.ScrollSnapType = fields[0]
			}
		} else if len(fields) >= 2 {
			for _, f := range fields {
				switch f {
				case "none", "x", "y", "block", "inline", "both":
					cs.ScrollSnapType = f
				case "mandatory", "proximity":
					cs.ScrollSnapStrictness = f
				}
			}
		}
	case "scroll-snap-align":
		cs.ScrollSnapAlign = strings.TrimSpace(strings.ToLower(value))
	case "scroll-snap-stop":
		cs.ScrollSnapStop = strings.TrimSpace(strings.ToLower(value))
	case "scroll-padding":
		t, r, b, l := parsePaddingShorthand(value, cs.FontSize, cs.rootFontSize)
		cs.ScrollPaddingTop = t
		cs.ScrollPaddingRight = r
		cs.ScrollPaddingBottom = b
		cs.ScrollPaddingLeft = l
	case "scroll-padding-top":
		cs.ScrollPaddingTop = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "scroll-padding-right":
		cs.ScrollPaddingRight = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "scroll-padding-bottom":
		cs.ScrollPaddingBottom = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "scroll-padding-left":
		cs.ScrollPaddingLeft = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "scroll-margin":
		t, r, b, l, _, _, _, _ := parseMarginShorthand(value, cs.FontSize, cs.rootFontSize)
		cs.ScrollMarginTop = t
		cs.ScrollMarginRight = r
		cs.ScrollMarginBottom = b
		cs.ScrollMarginLeft = l
	case "scroll-margin-top":
		cs.ScrollMarginTop = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "scroll-margin-right":
		cs.ScrollMarginRight = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "scroll-margin-bottom":
		cs.ScrollMarginBottom = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "scroll-margin-left":
		cs.ScrollMarginLeft = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "font-palette":
		cs.FontPalette = strings.TrimSpace(value)
	case "offset-path":
		cs.OffsetPath = strings.TrimSpace(value)
	case "offset-position":
		cs.OffsetPosition = strings.TrimSpace(value)
	case "offset-distance":
		cs.OffsetDistance = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "offset-rotate":
		cs.OffsetRotate = strings.TrimSpace(value)
	case "offset":
		val := strings.TrimSpace(value)
		if strings.EqualFold(val, "none") {
			cs.OffsetPath = "none"
			cs.OffsetDistance = 0
			cs.OffsetRotate = "auto"
		} else {
			pathStr := ""
			rem := val
			if idx := strings.Index(val, "path("); idx != -1 {
				closeIdx := strings.Index(val[idx:], ")")
				if closeIdx != -1 {
					pathStr = val[idx : idx+closeIdx+1]
					rem = strings.TrimSpace(val[:idx] + " " + val[idx+closeIdx+1:])
				}
			} else if idx := strings.Index(val, "ray("); idx != -1 {
				closeIdx := strings.Index(val[idx:], ")")
				if closeIdx != -1 {
					pathStr = val[idx : idx+closeIdx+1]
					rem = strings.TrimSpace(val[:idx] + " " + val[idx+closeIdx+1:])
				}
			}
			if pathStr != "" {
				cs.OffsetPath = pathStr
			}
			fields := strings.Fields(rem)
			for _, f := range fields {
				p := css.ParseValue(f)
				if p.Type == css.ValueLength || (p.Type == css.ValueNumber && p.Num == 0) {
					cs.OffsetDistance = resolveLengthEm(p, 0, cs.FontSize, cs.rootFontSize)
				} else if strings.EqualFold(f, "auto") || strings.EqualFold(f, "reverse") || strings.HasSuffix(f, "deg") || strings.HasSuffix(f, "rad") || strings.HasSuffix(f, "turn") {
					cs.OffsetRotate = f
				} else if cs.OffsetPath == "" {
					cs.OffsetPath = f
				}
			}
		}
	case "shape-outside":
		cs.ShapeOutside = strings.TrimSpace(value)
	case "shape-margin":
		cs.ShapeMargin = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "clip":
		parts := parsed.Parts
		if parsed.Type == css.ValueFunc && strings.EqualFold(parsed.Func, "rect") {
			inner := value
			if i := strings.Index(inner, "("); i >= 0 && strings.HasSuffix(inner, ")") {
				inner = inner[i+1 : len(inner)-1]
			}
			var split []css.Value
			for _, f := range strings.Fields(strings.ReplaceAll(inner, ",", " ")) {
				split = append(split, css.ParseValue(f))
			}
			if len(split) == 4 {
				parts = split
			}
		}
		if parsed.Type == css.ValueFunc && strings.EqualFold(parsed.Func, "rect") && len(parts) == 4 {
			cs.HasClip = true
			cs.ClipTop = resolveLengthEm(parts[0], 0, cs.FontSize)
			cs.ClipRight = resolveLengthEm(parts[1], 0, cs.FontSize)
			cs.ClipBottom = resolveLengthEm(parts[2], 0, cs.FontSize)
			cs.ClipLeft = resolveLengthEm(parts[3], 0, cs.FontSize)
		} else if value == "auto" {
			cs.HasClip = false
		}
	default:
		return false
	}
	return true
}
