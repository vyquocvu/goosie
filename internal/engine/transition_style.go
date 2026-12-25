package engine

import (
	"strings"
	"time"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

var transitionableProperties = []string{
	"background-color", "color",
	"border-top-color", "border-right-color",
	"border-bottom-color", "border-left-color",
	"opacity",
	"width", "height",
	"margin-top", "margin-right", "margin-bottom", "margin-left",
	"padding-top", "padding-right", "padding-bottom", "padding-left",
	"font-size-adjust", "font-stretch", "font-width",
	"font-weight", "font-style",
}

func (s *Session) syncTransitions(previous, next map[dom.NodeID]*style.ComputedStyle, now time.Time) {
	if len(previous) == 0 || len(next) == 0 {
		return
	}
	for id, oldCS := range previous {
		newCS, ok := next[id]
		if !ok || oldCS == newCS || oldCS == nil || newCS == nil {
			continue
		}
		if oldCS.Display != style.DisplayNone && newCS.Display == style.DisplayNone {
			if s.Transitions != nil {
				s.Transitions.CancelNode(id)
			}
			if s.Animations != nil {
				s.Animations.CancelNode(id)
			}
			continue
		}
		s.syncNodeAnimations(id, newCS, now)
		for _, property := range transitionableProperties {
			if !transitionValueChanged(oldCS, newCS, property) {
				continue
			}
			tr, has := HasTransitionFor(newCS, property)
			if !has || tr.Duration <= 0 {
				if s.Transitions != nil {
					s.Transitions.Cancel(id, property)
				}
				continue
			}
			at := makeActiveTransition(id, property, oldCS, newCS, tr, now)
			if at == nil {
				continue
			}
			if s.Transitions == nil {
				s.Transitions = NewTransitionTracker()
			}
			s.Transitions.Add(at)
		}
		s.syncDiscreteTransitions(id, oldCS, newCS, now)
	}
	for id, newCS := range next {
		if prev, existed := previous[id]; existed && prev != nil {
			continue
		}
		if newCS == nil {
			continue
		}
		s.syncNodeAnimations(id, newCS, now)
	}
}

var discreteTransitionProperties = []string{
	"counter-increment", "counter-reset", "counter-set",
	"list-style-position", "list-style-type",
	"font-family", "font-kerning", "font-optical-sizing", "font-feature-settings",
	"font-synthesis", "font-synthesis-small-caps", "font-synthesis-style", "font-synthesis-weight", "font-synthesis-position",
	"font-variant-alternates", "font-variant-caps", "font-variant-east-asian",
	"font-variant-ligatures", "font-variant-numeric", "font-variant-position",
}

func (s *Session) syncDiscreteTransitions(id dom.NodeID, oldCS, newCS *style.ComputedStyle, now time.Time) {
	if len(newCS.Transitions) == 0 {
		return
	}
	var oldValues, newValues map[string]string
	valueOf := func(cs *style.ComputedStyle, cache *map[string]string, property string) string {
		if *cache == nil {
			*cache = styleValuesFrom(cs, 0, 0, false)
		}
		return (*cache)[property]
	}
	started := make(map[string]bool, len(discreteTransitionProperties))
	for _, tr := range newCS.Transitions {
		if !tr.AllowDiscrete || tr.Duration <= 0 {
			continue
		}
		for _, property := range discreteTransitionProperties {
			if started[property] {
				continue
			}
			if tr.Property != "all" && tr.Property != property {
				continue
			}
			from := valueOf(oldCS, &oldValues, property)
			to := valueOf(newCS, &newValues, property)
			if from == to {
				continue
			}
			started[property] = true
			if s.Transitions == nil {
				s.Transitions = NewTransitionTracker()
			}
			s.Transitions.Add(&ActiveTransition{
				NodeID:     id,
				Property:   property,
				StartTime:  now,
				Duration:   time.Duration(tr.Duration * float64(time.Second)),
				Delay:      time.Duration(tr.Delay * float64(time.Second)),
				Timing:     tr.Timing,
				Discrete:   true,
				StartValue: from,
				EndValue:   to,
			})
		}
	}
}

func transitionValueChanged(oldCS, newCS *style.ComputedStyle, property string) bool {
	if IsColorProperty(property) {
		return GetColorValue(oldCS, property) != GetColorValue(newCS, property)
	}
	if property == "font-style" {
		oldAngle, oldOK := fontStyleObliqueAngle(computedFontStyle(oldCS))
		newAngle, newOK := fontStyleObliqueAngle(computedFontStyle(newCS))
		if !oldOK || !newOK {
			return false
		}
		return oldAngle != newAngle
	}
	oldNum := GetNumericValue(oldCS, property)
	newNum := GetNumericValue(newCS, property)
	if (property == "font-size-adjust" || property == "font-stretch" || property == "font-width") && (oldNum < 0 || newNum < 0) {
		return false
	}
	return oldNum != newNum
}

func makeActiveTransition(id dom.NodeID, property string, oldCS, newCS *style.ComputedStyle, tr css.Transition, now time.Time) *ActiveTransition {
	at := &ActiveTransition{
		NodeID:    id,
		Property:  property,
		StartTime: now,
		Duration:  time.Duration(tr.Duration * float64(time.Second)),
		Delay:     time.Duration(tr.Delay * float64(time.Second)),
		Timing:    tr.Timing,
	}
	if IsColorProperty(property) {
		at.IsColor = true
		at.StartColor = GetColorValue(oldCS, property)
		at.EndColor = GetColorValue(newCS, property)
		if at.StartColor == at.EndColor {
			return nil
		}
		return at
	}
	at.StartNum = GetNumericValue(oldCS, property)
	at.EndNum = GetNumericValue(newCS, property)
	if at.StartNum == at.EndNum {
		return nil
	}
	return at
}

func (s *Session) inFlightNodeIDs() []dom.NodeID {
	var ids []dom.NodeID
	seen := make(map[dom.NodeID]bool)
	add := func(list []dom.NodeID) {
		for _, id := range list {
			if seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if s.Animations != nil {
		add(s.Animations.NodeIDs())
	}
	if s.Transitions != nil {
		add(s.Transitions.NodeIDs())
	}
	return ids
}

func (s *Session) inFlightStyle(id dom.NodeID, cs *style.ComputedStyle, now time.Time) (*style.ComputedStyle, bool) {
	if cs == nil {
		return nil, false
	}
	var clone *style.ComputedStyle
	ensure := func() *style.ComputedStyle {
		if clone == nil {
			c := *cs
			if cs.Rare != nil {
				rare := *cs.Rare
				c.Rare = &rare
			}
			clone = &c
		}
		return clone
	}
	applied := false
	if s.Transitions != nil {
		for _, at := range s.Transitions.ForNode(id) {
			p := at.Progress(now)
			if at.hasProgress && (at.Property == "font-size-adjust" || at.Property == "font-stretch" || at.Property == "font-width" || at.Property == "font-weight" || at.Property == "font-style") {
				p = at.lastProgress
			}
			target := ensure()
			if at.Discrete {
				value := at.StartValue
				if p >= 0.5 {
					value = at.EndValue
				}
				if applyAnimatedProperty(target, at.Property, value) {
					applied = true
				}
				continue
			}
			if at.IsColor {
				ApplyTransitionValue(target, at.Property, InterpolateColor(at.StartColor, at.EndColor, p), 0, true)
				clearRawColor(target, at.Property)
			} else {
				ApplyTransitionValue(target, at.Property, css.Color{}, InterpolateNum(at.StartNum, at.EndNum, p), false)
			}
			applied = true
		}
	}
	if s.Animations != nil {
		for property, value := range s.Animations.ValuesFor(id) {
			target := ensure()
			if applyAnimatedProperty(target, property, value) {
				clearRawColor(target, property)
				applied = true
			}
		}
	}
	if !applied {
		return cs, false
	}
	return clone, true
}

func clearRawColor(cs *style.ComputedStyle, property string) {
	switch property {
	case "background-color":
		cs.BackgroundColorRaw = ""
	case "color":
		cs.ColorRaw = ""
	}
}

func (s *Session) tickCSSTransitions(now time.Time) bool {
	if s.Transitions == nil {
		return false
	}
	changed := s.Transitions.Update(now)
	if events := s.Transitions.TakeLifecycleEvents(); len(events) > 0 {
		s.pendingTransitionEvts = append(s.pendingTransitionEvts, events...)
		changed = true
	}
	if done := s.Transitions.TakeCompleted(now); len(done) > 0 {
		s.pendingTransitionEnds = append(s.pendingTransitionEnds, done...)
		changed = true
	}
	return changed
}

func dispatchCSSAnimationEvent(node *dom.Node, typ string) {
	dom.DispatchEvent(node, dom.NewTrustedEvent(typ, true, false))
}

func (s *Session) flushTransitionEndEvents() {
	if s.Transitions != nil {
		if events := s.Transitions.TakeLifecycleEvents(); len(events) > 0 {
			s.pendingTransitionEvts = append(s.pendingTransitionEvts, events...)
		}
	}
	if len(s.pendingTransitionEvts) > 0 {
		pending := s.pendingTransitionEvts
		s.pendingTransitionEvts = nil
		for _, ev := range pending {
			node := s.nodeByID(ev.NodeID)
			if node == nil {
				continue
			}
			dispatchCSSAnimationEvent(node, ev.Type)
		}
	}
	if len(s.pendingTransitionEnds) > 0 {
		pending := s.pendingTransitionEnds
		s.pendingTransitionEnds = nil
		for _, at := range pending {
			node := s.nodeByID(at.NodeID)
			if node == nil {
				continue
			}
			dispatchCSSAnimationEvent(node, "transitionend")
		}
	}
	if len(s.pendingAnimationEnds) > 0 {
		pending := s.pendingAnimationEnds
		s.pendingAnimationEnds = nil
		for _, at := range pending {
			node := s.nodeByID(at.NodeID)
			if node == nil {
				continue
			}
			typ := at.Type
			if typ == "" {
				typ = "animationend"
			}
			dispatchCSSAnimationEvent(node, typ)
		}
	}
}

func (s *Session) nodeByID(id dom.NodeID) *dom.Node {
	if s.Doc == nil {
		return nil
	}
	var found *dom.Node
	s.Doc.Node.Walk(func(n *dom.Node) bool {
		if n.ID == id {
			found = n
			return false
		}
		return true
	})
	return found
}

func (s *Session) ensureTransitionBaseline() {
	if s == nil || s.Styles != nil || s.styleResolver == nil || s.Doc == nil {
		return
	}
	if !sheetsDeclareTransitions(s.sheets) {
		return
	}
	s.Styles = s.styleResolver.ResolveViewport(s.Doc, s.styleViewport(), s.customFonts)
	s.PseudoStyles = s.styleResolver.ResolvePseudoElements(s.Doc, s.Styles, s.customFonts)
	s.workCounts.styleResolves.Add(1)
	s.workCounts.styleNodeVisits.Add(uint64(len(s.Styles)))
}

func sheetsDeclareTransitions(sheets []*css.Stylesheet) bool {
	for _, sheet := range sheets {
		if sheet == nil {
			continue
		}
		for _, rule := range sheet.Rules {
			for _, decl := range rule.Declarations {
				property := strings.ToLower(strings.TrimSpace(decl.Property))
				if property == "transition" || strings.HasPrefix(property, "transition-") {
					return true
				}
			}
		}
	}
	return false
}

func (s *Session) hasInFlightStyles() bool {
	if s.Transitions != nil && s.Transitions.HasActive() {
		return true
	}
	if s.Animations != nil && s.Animations.HasActive() {
		return true
	}
	return false
}

func (s *Session) inFlightSize(id dom.NodeID) bool {
	if s.Transitions != nil {
		for _, at := range s.Transitions.ForNode(id) {
			if at.Property == "width" || at.Property == "height" {
				return true
			}
		}
	}
	if s.Animations != nil {
		values := s.Animations.ValuesFor(id)
		if _, ok := values["width"]; ok {
			return true
		}
		if _, ok := values["height"]; ok {
			return true
		}
	}
	return false
}
