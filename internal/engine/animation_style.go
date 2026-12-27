package engine

import (
	"strings"
	"time"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

func paintOnlyAnimationProperty(property string) bool {
	switch property {
	case "transform", "opacity", "background-color",
		"border-top-color", "border-right-color", "border-bottom-color", "border-left-color":
		return true
	}
	return false
}

func (s *Session) inFlightPaintOnly(id dom.NodeID) bool {
	if s.Transitions != nil {
		for _, at := range s.Transitions.ForNode(id) {
			if !paintOnlyAnimationProperty(at.Property) {
				return false
			}
		}
	}
	if s.Animations != nil {
		for property := range s.Animations.ValuesFor(id) {
			if !paintOnlyAnimationProperty(property) {
				return false
			}
		}
	}
	return true
}

func (s *Session) refreshPaintOnlyAnimationStyles(now time.Time) bool {
	if s == nil || s.Arena == nil || s.Styles == nil {
		return false
	}
	ids := s.inFlightNodeIDs()
	current := make(map[dom.NodeID]bool, len(ids))
	styles := make(map[dom.NodeID]*style.ComputedStyle, len(ids)+len(s.animatedArena))
	s.opMu.Lock()
	wanted := make(map[dom.NodeID]struct{}, len(ids))
	for _, id := range ids {
		wanted[id] = struct{}{}
	}
	arenaStyles := make(map[dom.NodeID]*style.ComputedStyle, len(ids))
	if len(wanted) > 0 {
		for i := range s.Arena.Objects {
			obj := &s.Arena.Objects[i]
			if obj.Node == nil {
				continue
			}
			if _, ok := wanted[obj.Node.ID]; !ok {
				continue
			}
			arenaStyles[obj.Node.ID] = obj.Style
			if len(arenaStyles) == len(wanted) {
				break
			}
		}
	}
	for _, id := range ids {
		cs, ok := s.Styles[id]
		if !ok {
			continue
		}
		if !s.inFlightPaintOnly(id) {
			s.opMu.Unlock()
			return false
		}
		animated, applied := s.inFlightStyle(id, cs, now)
		if !applied {
			continue
		}
		prev := arenaStyles[id]
		if prev == nil {
			prev = cs
		}
		if !layoutStyleEqual(prev, animated) {
			s.opMu.Unlock()
			return false
		}
		styles[id] = animated
		current[id] = !layoutStyleEqual(cs, animated)
	}
	for id, layoutAnimated := range s.animatedArena {
		if _, ok := current[id]; ok {
			continue
		}
		if layoutAnimated {
			s.opMu.Unlock()
			return false
		}
		if base, ok := s.Styles[id]; ok {
			styles[id] = base
		}
	}
	for i := range s.Arena.Objects {
		obj := &s.Arena.Objects[i]
		if obj.Node == nil {
			continue
		}
		if st, ok := styles[obj.Node.ID]; ok {
			obj.Style = st
		}
	}
	s.animatedArena = current
	s.opMu.Unlock()
	return true
}

func (s *Session) animatedLayoutStyles() map[dom.NodeID]*style.ComputedStyle {
	if s.Styles == nil {
		return s.Styles
	}
	ids := s.inFlightNodeIDs()
	if len(ids) == 0 {
		s.animatedArena = nil
		return s.Styles
	}
	now := time.Now()
	var out map[dom.NodeID]*style.ComputedStyle
	applied := make(map[dom.NodeID]bool, len(ids))
	for _, id := range ids {
		cs, ok := s.Styles[id]
		if !ok {
			continue
		}
		display, ok := s.inFlightStyle(id, cs, now)
		if !ok {
			continue
		}
		if out == nil {
			out = make(map[dom.NodeID]*style.ComputedStyle, len(s.Styles))
			for key, value := range s.Styles {
				out[key] = value
			}
		}
		out[id] = display
		applied[id] = !layoutStyleEqual(cs, display)
	}
	if out == nil {
		s.animatedArena = nil
		return s.Styles
	}
	s.animatedArena = applied
	return out
}

func (s *Session) animationKeyframes(name string) []css.KeyframeStop {
	for _, sheet := range s.sheets {
		for _, kf := range sheet.Keyframes {
			if kf.Name == name {
				return kf.Stops
			}
		}
	}
	return nil
}

func (s *Session) syncNodeAnimations(id dom.NodeID, cs *style.ComputedStyle, now time.Time) {
	if s == nil || cs == nil {
		return
	}
	if s.Animations != nil {
		keep := make(map[string]bool, cs.Animations.Count())
		for i := 0; i < cs.Animations.Count(); i++ {
			name := cs.Animations.At(i).Name
			if name != "" && !strings.EqualFold(name, "none") {
				keep[name] = true
			}
		}
		s.Animations.CancelExcept(id, keep)
	}
	if cs.Animations.Count() == 0 {
		return
	}
	for i := 0; i < cs.Animations.Count(); i++ {
		a := cs.Animations.At(i)
		if a.Name == "" || strings.EqualFold(a.Name, "none") {
			continue
		}
		if s.Animations != nil {
			if existing, ok := s.Animations.Get(id, a.Name); ok {
				if existing.Delay == a.Delay && existing.Duration == a.Duration && existing.IterCount == a.IterCount && existing.Direction == a.Direction {
					continue
				}
			}
		}
		stops := s.animationKeyframes(a.Name)
		if len(stops) == 0 {
			continue
		}
		if s.Animations == nil {
			s.Animations = &AnimationController{}
		}
		s.Animations.Add(id, a.Name, stops, a.Duration, a.Delay, a.Timing, a.IterCount, a.Direction, a.FillMode, now)
		if strings.EqualFold(a.PlayState, "paused") {
			s.Animations.SetPlayState(id, a.Name, "paused")
		}
	}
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
	case "transform":
		cs.Transform = css.ParseTransform(value)
		return true
	case "list-style-position":
		v := strings.TrimSpace(strings.ToLower(value))
		if v != "inside" && v != "outside" {
			return false
		}
		cs.EnsureRare().ListStylePosition = v
		return true
	case "list-style-type":
		v := strings.TrimSpace(strings.ToLower(value))
		switch v {
		case "none", "disc", "circle", "square", "decimal", "decimal-leading-zero",
			"upper-roman", "lower-roman", "upper-alpha", "lower-alpha", "upper-latin", "lower-latin",
			"georgian", "armenian", "upper-armenian", "lower-armenian":
			cs.ListStyleType = style.ParseListStyleType(v)
			cs.ListStyleTypeRaw = v
			return true
		default:
			return false
		}
	case "counter-increment":
		v := strings.TrimSpace(value)
		cs.EnsureRare().CounterIncrementRaw = v
		cs.CounterIncrement = style.ParseCounterDecls(v, 1)
		return true
	case "counter-reset":
		v := strings.TrimSpace(value)
		cs.EnsureRare().CounterResetRaw = v
		cs.CounterReset = style.ParseCounterDecls(v, 0)
		return true
	case "counter-set":
		v := strings.TrimSpace(value)
		cs.EnsureRare().CounterSetRaw = v
		cs.CounterSet = style.ParseCounterDecls(v, 0)
		return true
	case "font-size-adjust":
		v := strings.ToLower(strings.TrimSpace(value))
		if v == "" {
			return false
		}
		cs.EnsureRare().FontSizeAdjust = v
		return true
	case "font-stretch", "font-width":
		v := strings.ToLower(strings.TrimSpace(value))
		if v == "" {
			return false
		}
		cs.EnsureRare().FontStretch = v
		cs.EnsureRare().FontWidth = v
		cs.FontStretchSpecified = true
		return true
	case "font-weight":
		n, ok := fontWeightNumber(value)
		if !ok {
			return false
		}
		if n < 1 {
			n = 1
		}
		if n > 1000 {
			n = 1000
		}
		cs.FontWeight = style.FontWeight(n)
		return true
	case "font-style":
		canonical, ok := css.FontStyleValue(value, false, false)
		if !ok {
			return false
		}
		cs.FontStyleRaw = canonical
		switch fields := strings.Fields(canonical); {
		case len(fields) > 0 && fields[0] == "italic":
			cs.FontStyle = style.FontStyleItalic
		case len(fields) > 0 && fields[0] == "oblique":
			cs.FontStyle = style.FontStyleOblique
		default:
			cs.FontStyle = style.FontStyleNormal
		}
		return true
	case "font-family":
		v := strings.TrimSpace(value)
		if v == "" {
			return false
		}
		cs.FontFamilyRaw = v
		cs.CustomFamily = ""
		return true
	case "font-kerning":
		cs.EnsureRare().FontKerning = strings.ToLower(strings.TrimSpace(value))
		return true
	case "font-optical-sizing":
		cs.EnsureRare().FontOpticalSizing = strings.ToLower(strings.TrimSpace(value))
		return true
	case "font-feature-settings":
		v := strings.TrimSpace(value)
		if v == "" {
			return false
		}
		cs.EnsureRare().FontFeatureSettings = v
		return true
	case "font-synthesis":
		cs.EnsureRare().FontSynthesis = strings.ToLower(strings.TrimSpace(value))
		return true
	case "font-synthesis-weight":
		cs.EnsureRare().FontSynthesisWeight = strings.ToLower(strings.TrimSpace(value))
		return true
	case "font-synthesis-style":
		cs.EnsureRare().FontSynthesisStyle = strings.ToLower(strings.TrimSpace(value))
		return true
	case "font-synthesis-small-caps":
		cs.EnsureRare().FontSynthesisSmallCaps = strings.ToLower(strings.TrimSpace(value))
		return true
	case "font-synthesis-position":
		cs.EnsureRare().FontSynthesisPosition = strings.ToLower(strings.TrimSpace(value))
		return true
	case "font-variant-caps":
		cs.EnsureRare().FontVariantCaps = strings.ToLower(strings.TrimSpace(value))
		return true
	case "font-variant-ligatures":
		cs.EnsureRare().FontVariantLigatures = strings.ToLower(strings.TrimSpace(value))
		return true
	case "font-variant-east-asian":
		cs.EnsureRare().FontVariantEastAsian = strings.ToLower(strings.TrimSpace(value))
		return true
	case "font-variant-alternates":
		cs.EnsureRare().FontVariantAlternates = strings.ToLower(strings.TrimSpace(value))
		return true
	case "font-variant-position":
		cs.EnsureRare().FontVariantPosition = strings.ToLower(strings.TrimSpace(value))
		return true
	case "font-variant-numeric":
		cs.FontVariantNumeric = strings.ToLower(strings.TrimSpace(value))
		return true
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
