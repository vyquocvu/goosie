package engine

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

func (s *Session) animatedLayoutStyles() map[dom.NodeID]*style.ComputedStyle {
	if s.Animations == nil || s.Styles == nil {
		return s.Styles
	}
	ids := s.Animations.NodeIDs()
	if len(ids) == 0 {
		return s.Styles
	}
	var out map[dom.NodeID]*style.ComputedStyle
	for _, id := range ids {
		cs, ok := s.Styles[id]
		if !ok {
			continue
		}
		values := s.Animations.ValuesFor(id)
		if len(values) == 0 {
			continue
		}
		clone := *cs
		applied := false
		for property, value := range values {
			if applyAnimatedProperty(&clone, property, value) {
				applied = true
			}
		}
		if !applied {
			continue
		}
		if out == nil {
			out = make(map[dom.NodeID]*style.ComputedStyle, len(s.Styles))
			for key, value := range s.Styles {
				out[key] = value
			}
		}
		out[id] = &clone
	}
	if out == nil {
		return s.Styles
	}
	return out
}

func applyAnimatedProperty(cs *style.ComputedStyle, property, value string) bool {
	switch property {
	case "background-color", "color", "border-top-color", "border-right-color", "border-bottom-color", "border-left-color":
		c, ok := css.ParseColor(value)
		if !ok {
			return false
		}
		ApplyTransitionValue(cs, property, c, 0, true)
		return true
	}
	switch property {
	case "opacity", "width", "height", "margin-top", "margin-right", "margin-bottom", "margin-left", "padding-top", "padding-right", "padding-bottom", "padding-left":
		n, unit, ok := parseNumericValue(value)
		if !ok || (unit != "" && unit != "px") {
			return false
		}
		ApplyTransitionValue(cs, property, css.Color{}, n, false)
		return true
	case "padding", "margin":
		return applyAnimatedBoxShorthand(cs, property, value)
	}
	return false
}

func applyAnimatedBoxShorthand(cs *style.ComputedStyle, property, value string) bool {
	parts := strings.Fields(value)
	if len(parts) == 0 || len(parts) > 4 {
		return false
	}
	nums := make([]float64, len(parts))
	for i, part := range parts {
		n, unit, ok := parseNumericValue(part)
		if !ok || (unit != "" && unit != "px") {
			return false
		}
		nums[i] = n
	}
	top := nums[0]
	right := top
	bottom := top
	left := top
	if len(nums) >= 2 {
		right = nums[1]
		left = nums[1]
	}
	if len(nums) >= 3 {
		bottom = nums[2]
	}
	if len(nums) == 4 {
		left = nums[3]
	}
	ApplyTransitionValue(cs, property+"-top", css.Color{}, top, false)
	ApplyTransitionValue(cs, property+"-right", css.Color{}, right, false)
	ApplyTransitionValue(cs, property+"-bottom", css.Color{}, bottom, false)
	ApplyTransitionValue(cs, property+"-left", css.Color{}, left, false)
	return true
}
