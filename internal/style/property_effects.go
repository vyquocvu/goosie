package style

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func applyEffectsProperty(cs *ComputedStyle, prop, value string, parsed css.Value, parentFontSize float32, fonts *CustomFonts, author bool) bool {
	switch prop {
	case "box-shadow":
		cs.BoxShadow = css.ParseBoxShadowWithEmAndScheme(value, cs.FontSize, cs.scheme())
	case "text-shadow":
		cs.TextShadow = css.ParseTextShadowWithEmAndScheme(value, cs.FontSize, cs.scheme())

	case "transition":
		cs.Transitions = css.ParseTransitionShorthand(value)
	case "transition-property":
		applyTransitionProperty(cs, value)
	case "transition-duration":
		applyTransitionDuration(cs, value)
	case "transition-timing-function":
		applyTransitionTimingFunction(cs, value)
	case "transition-delay":
		applyTransitionDelay(cs, value)
	case "transition-behavior":
		applyTransitionBehavior(cs, value)

	case "transform", "-webkit-transform":
		cs.Transform = css.ParseTransform(value)
	case "transform-origin", "-webkit-transform-origin":
		if _, origin, ok := css.ParseTransformOriginProperty(value); ok {
			cs.TransformOrigin = origin
		}
	case "isolation":
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "auto", "isolate":
			cs.ensureRare().Isolation = strings.ToLower(strings.TrimSpace(value))
		}
	case "backface-visibility", "-webkit-backface-visibility":
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "visible", "hidden":
			cs.ensureRare().BackfaceVisibility = strings.ToLower(strings.TrimSpace(value))
		}
	case "transform-style", "-webkit-transform-style":
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "flat", "preserve-3d":
			cs.ensureRare().TransformStyle = strings.ToLower(strings.TrimSpace(value))
		}
	case "perspective", "-webkit-perspective":
		v := strings.TrimSpace(value)
		lower := strings.ToLower(v)
		if lower == "none" {
			cs.ensureRare().Perspective = "none"
		} else if lower == "0" {
			cs.ensureRare().Perspective = "0px"
		} else if p := css.ParseValue(v); p.Type == css.ValueLength && p.Num >= 0 {
			cs.ensureRare().Perspective = v
		} else if prop == "-webkit-perspective" && p.Type == css.ValueNumber && p.Num >= 0 {
			cs.ensureRare().Perspective = v + "px"
		}
	case "perspective-origin", "-webkit-perspective-origin":
		if _, origin, ok := css.ParsePerspectiveOriginProperty(value); ok {
			o := origin
			cs.ensureRare().PerspectiveOrigin = &o
		}
	case "scale":
		if canonical, ok := css.ParseScaleProperty(value); ok {
			cs.ensureRare().Scale = canonical
		}
	case "rotate":
		if _, computed, ok := css.ParseRotateProperty(value); ok {
			cs.ensureRare().Rotate = computed
		}
	case "translate":
		if _, computed, ok := css.ParseTranslateProperty(value); ok {
			cs.ensureRare().Translate = computed
		}
	case "filter":
		cs.Filter = css.ParseFilter(value)

	case "animation", "animation-name", "animation-duration", "animation-timing-function",
		"animation-delay", "animation-iteration-count", "animation-direction",
		"animation-fill-mode", "animation-play-state":
		cs.applyAnimationProperty(prop, value)
	case "backdrop-filter", "-webkit-backdrop-filter":
		cs.BackdropFilter = css.ParseFilter(value)
	case "quotes":
		cs.Quotes = parseQuotes(value)
	case "aspect-ratio":
		cs.AspectRatio = parseAspectRatio(value)
	default:
		return false
	}
	return true
}
