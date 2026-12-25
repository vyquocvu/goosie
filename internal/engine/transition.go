package engine

import (
	"time"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

type ActiveTransition struct {
	NodeID    dom.NodeID
	Property  string
	StartTime time.Time
	Duration  time.Duration
	Delay     time.Duration
	Timing    css.TimingFunc

	StartColor css.Color
	EndColor   css.Color
	StartNum   float64
	EndNum     float64
	IsColor    bool

	Discrete   bool
	StartValue string
	EndValue   string

	lastProgress float64
	hasProgress  bool
	started      bool
	runNotified  bool
}

type TransitionLifecycleEvent struct {
	NodeID dom.NodeID
	Type   string
}

func (at *ActiveTransition) Progress(now time.Time) float64 {
	elapsed := now.Sub(at.StartTime)
	if elapsed < at.Delay {
		return 0
	}
	elapsed -= at.Delay
	if at.Duration <= 0 {
		return 1
	}
	t := float64(elapsed) / float64(at.Duration)
	if t >= 1 {
		return 1
	}
	return at.Timing.Eval(t)
}

func (at *ActiveTransition) Done(now time.Time) bool {
	return now.Sub(at.StartTime) >= at.Delay+at.Duration
}

func InterpolateColor(from, to css.Color, progress float64) css.Color {
	p := progress
	if p < 0 {
		p = 0
	}
	if p > 1 {
		p = 1
	}
	lerp := func(a, b uint8) uint8 {
		return uint8(float64(a)*(1-p) + float64(b)*p + 0.5)
	}
	return css.Color{
		R: lerp(from.R, to.R),
		G: lerp(from.G, to.G),
		B: lerp(from.B, to.B),
		A: lerp(from.A, to.A),
	}
}

func InterpolateNum(from, to, progress float64) float64 {
	return from*(1-progress) + to*progress
}

type TransitionTracker struct {
	active  []*ActiveTransition
	pending []TransitionLifecycleEvent
}

func NewTransitionTracker() *TransitionTracker {
	return &TransitionTracker{}
}

func (tt *TransitionTracker) Add(at *ActiveTransition) {
	if at == nil {
		return
	}
	at.lastProgress = at.Progress(at.StartTime)
	at.hasProgress = true
	for i, existing := range tt.active {
		if existing.NodeID == at.NodeID && existing.Property == at.Property {
			at.started = existing.started
			at.runNotified = existing.runNotified
			tt.active[i] = at
			return
		}
	}
	at.runNotified = true
	tt.pending = append(tt.pending, TransitionLifecycleEvent{NodeID: at.NodeID, Type: "transitionrun"})
	if at.Delay <= 0 {
		at.started = true
		tt.pending = append(tt.pending, TransitionLifecycleEvent{NodeID: at.NodeID, Type: "transitionstart"})
	}
	tt.active = append(tt.active, at)
}

func (tt *TransitionTracker) TakeLifecycleEvents() []TransitionLifecycleEvent {
	if len(tt.pending) == 0 {
		return nil
	}
	pending := tt.pending
	tt.pending = nil
	return pending
}

func (tt *TransitionTracker) Update(now time.Time) bool {
	changed := false
	for _, at := range tt.active {
		if !at.started && !now.Before(at.StartTime.Add(at.Delay)) {
			at.started = true
			tt.pending = append(tt.pending, TransitionLifecycleEvent{NodeID: at.NodeID, Type: "transitionstart"})
		}
		p := at.Progress(now)
		if !at.hasProgress || p != at.lastProgress {
			at.lastProgress = p
			at.hasProgress = true
			changed = true
		}
	}
	return changed
}

func (tt *TransitionTracker) TakeCompleted(now time.Time) []*ActiveTransition {
	var done []*ActiveTransition
	kept := tt.active[:0]
	for _, at := range tt.active {
		if at.Done(now) {
			done = append(done, at)
			continue
		}
		kept = append(kept, at)
	}
	tt.active = kept
	return done
}

func (tt *TransitionTracker) RemoveCompleted(now time.Time) {
	tt.TakeCompleted(now)
}

func (tt *TransitionTracker) Active() []*ActiveTransition {
	return tt.active
}

func (tt *TransitionTracker) HasActive() bool {
	return len(tt.active) > 0
}

func (tt *TransitionTracker) ForNode(nodeID dom.NodeID) []*ActiveTransition {
	var out []*ActiveTransition
	for _, at := range tt.active {
		if at.NodeID == nodeID {
			out = append(out, at)
		}
	}
	return out
}

func (tt *TransitionTracker) NodeIDs() []dom.NodeID {
	var ids []dom.NodeID
	seen := make(map[dom.NodeID]bool, len(tt.active))
	for _, at := range tt.active {
		if seen[at.NodeID] {
			continue
		}
		seen[at.NodeID] = true
		ids = append(ids, at.NodeID)
	}
	return ids
}

func (tt *TransitionTracker) Cancel(nodeID dom.NodeID, property string) {
	kept := tt.active[:0]
	for _, at := range tt.active {
		if at.NodeID == nodeID && at.Property == property {
			if at.runNotified || at.started {
				tt.pending = append(tt.pending, TransitionLifecycleEvent{NodeID: at.NodeID, Type: "transitioncancel"})
			}
			continue
		}
		kept = append(kept, at)
	}
	tt.active = kept
}

func (tt *TransitionTracker) CancelNode(nodeID dom.NodeID) {
	kept := tt.active[:0]
	for _, at := range tt.active {
		if at.NodeID == nodeID {
			if at.runNotified || at.started {
				tt.pending = append(tt.pending, TransitionLifecycleEvent{NodeID: at.NodeID, Type: "transitioncancel"})
			}
			continue
		}
		kept = append(kept, at)
	}
	tt.active = kept
}

func HasTransitionFor(cs *style.ComputedStyle, property string) (css.Transition, bool) {
	if cs == nil || len(cs.Transitions) == 0 {
		return css.Transition{}, false
	}
	for _, tr := range cs.Transitions {
		if tr.Property == property || tr.Property == "all" {
			return tr, true
		}
	}
	return css.Transition{}, false
}

func IsTransitionable(property string) bool {
	switch property {
	case "background-color", "color",
		"border-top-color", "border-right-color",
		"border-bottom-color", "border-left-color",
		"opacity",
		"width", "height",
		"margin-top", "margin-right", "margin-bottom", "margin-left",
		"padding-top", "padding-right", "padding-bottom", "padding-left",
		"font-size-adjust", "font-stretch", "font-width",
		"font-weight", "font-style":
		return true
	}
	return false
}

func IsColorProperty(property string) bool {
	switch property {
	case "background-color", "color",
		"border-top-color", "border-right-color",
		"border-bottom-color", "border-left-color":
		return true
	}
	return false
}

func GetColorValue(cs *style.ComputedStyle, property string) css.Color {
	switch property {
	case "background-color":
		return cs.BackgroundColor
	case "color":
		return cs.Color
	case "border-top-color":
		return cs.BorderTopColor
	case "border-right-color":
		return cs.BorderRightColor
	case "border-bottom-color":
		return cs.BorderBottomColor
	case "border-left-color":
		return cs.BorderLeftColor
	}
	return css.Color{}
}

func GetNumericValue(cs *style.ComputedStyle, property string) float64 {
	switch property {
	case "opacity":
		return float64(cs.Opacity)
	case "width":
		return float64(cs.Width)
	case "height":
		return float64(cs.Height)
	case "margin-top":
		return float64(cs.MarginTop)
	case "margin-right":
		return float64(cs.MarginRight)
	case "margin-bottom":
		return float64(cs.MarginBottom)
	case "margin-left":
		return float64(cs.MarginLeft)
	case "padding-top":
		return float64(cs.PaddingTop)
	case "padding-right":
		return float64(cs.PaddingRight)
	case "padding-bottom":
		return float64(cs.PaddingBottom)
	case "padding-left":
		return float64(cs.PaddingLeft)
	case "font-size-adjust":
		if cs.Rare == nil {
			return -1
		}
		computed := computedFontSizeAdjustValue(fontInitial(cs.Rare.FontSizeAdjust, "none"), cs.FontSize, style.FontSizeAdjustMetrics{})
		fields := splitTopLevelSpaceTokens(computed)
		if len(fields) == 0 {
			return -1
		}
		n, _, ok := parseNumericValue(fields[len(fields)-1])
		if !ok {
			return -1
		}
		return n
	case "font-stretch":
		fs := ""
		if cs.Rare != nil {
			fs = cs.Rare.FontStretch
		}
		n, _, ok := parseNumericValue(canonicalFontWidthComputed(fs))
		if !ok {
			return -1
		}
		return n
	case "font-width":
		fs := ""
		if cs.Rare != nil {
			fs = cs.Rare.FontWidth
		}
		n, _, ok := parseNumericValue(canonicalFontWidthComputed(fs))
		if !ok {
			return -1
		}
		return n
	case "font-weight":
		return float64(cs.FontWeight)
	case "font-style":
		angle, ok := fontStyleObliqueAngle(computedFontStyle(cs))
		if !ok {
			return -1
		}
		return angle
	}
	return 0
}

func ApplyTransitionValue(cs *style.ComputedStyle, property string, color css.Color, num float64, isColor bool) {
	if isColor {
		switch property {
		case "background-color":
			cs.BackgroundColor = color
		case "color":
			cs.Color = color
		case "border-top-color":
			cs.BorderTopColor = color
		case "border-right-color":
			cs.BorderRightColor = color
		case "border-bottom-color":
			cs.BorderBottomColor = color
		case "border-left-color":
			cs.BorderLeftColor = color
		}
		return
	}
	switch property {
	case "opacity":
		cs.Opacity = float32(num)
	case "width":
		cs.Width = float32(num)
	case "height":
		cs.Height = float32(num)
	case "margin-top":
		cs.MarginTop = float32(num)
	case "margin-right":
		cs.MarginRight = float32(num)
	case "margin-bottom":
		cs.MarginBottom = float32(num)
	case "margin-left":
		cs.MarginLeft = float32(num)
	case "padding-top":
		cs.PaddingTop = float32(num)
	case "padding-right":
		cs.PaddingRight = float32(num)
	case "padding-bottom":
		cs.PaddingBottom = float32(num)
	case "padding-left":
		cs.PaddingLeft = float32(num)
	case "font-size-adjust":
		cs.EnsureRare().FontSizeAdjust = formatNumericValue(num, "")
	case "font-stretch", "font-width":
		v := formatNumericValue(num, "%")
		cs.EnsureRare().FontStretch = v
		cs.EnsureRare().FontWidth = v
		cs.FontStretchSpecified = true
	case "font-weight":
		if num < 1 {
			num = 1
		}
		if num > 1000 {
			num = 1000
		}
		cs.FontWeight = style.FontWeight(num)
	case "font-style":
		cs.FontStyle = style.FontStyleOblique
		cs.FontStyleRaw = "oblique " + formatNumericValue(num, "deg")
	}
}
