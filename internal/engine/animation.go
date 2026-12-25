package engine

import (
	"strconv"
	"strings"
	"time"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

const (
	MaxConcurrentAnimations  = 32
	MaxKeyframesPerAnimation = 64
)

type AnimationDirection = css.AnimationDirection

const (
	AnimNormal           = css.AnimNormal
	AnimReverse          = css.AnimReverse
	AnimAlternate        = css.AnimAlternate
	AnimAlternateReverse = css.AnimAlternateReverse
)

type AnimationFillMode = css.AnimationFillMode

const (
	FillNone      = css.FillNone
	FillForwards  = css.FillForwards
	FillBackwards = css.FillBackwards
	FillBoth      = css.FillBoth
)

type ActiveAnimation struct {
	NodeID    dom.NodeID
	Name      string
	Keyframes []css.KeyframeStop
	StartTime time.Time
	Duration  time.Duration
	Delay     time.Duration
	Timing    css.TimingFunc
	IterCount int
	Direction AnimationDirection
	FillMode  AnimationFillMode

	iteration int
	offset    float32
	finished  bool
	elapsed   time.Duration
	paused    bool
	hasHold   bool
	hold      time.Duration
	started   bool
	pinned    bool
}

type AnimationController struct {
	active      []ActiveAnimation
	revision    uint64
	pendingEnds []AnimationEvent
}

type AnimationEvent struct {
	NodeID dom.NodeID
	Name   string
	Type   string
}

func (ac *AnimationController) TakeEndEvents() []AnimationEvent {
	if len(ac.pendingEnds) == 0 {
		return nil
	}
	events := ac.pendingEnds
	ac.pendingEnds = nil
	return events
}

func (ac *AnimationController) Add(nodeID dom.NodeID, name string, keyframes []css.KeyframeStop, duration, delay time.Duration, timing css.TimingFunc, iterCount int, dir AnimationDirection, fill AnimationFillMode, now time.Time) {
	if len(keyframes) > MaxKeyframesPerAnimation {
		keyframes = keyframes[:MaxKeyframesPerAnimation]
	}

	anim := ActiveAnimation{
		NodeID:    nodeID,
		Name:      name,
		Keyframes: keyframes,
		StartTime: now,
		Duration:  duration,
		Delay:     delay,
		Timing:    timing,
		IterCount: iterCount,
		Direction: dir,
		FillMode:  fill,
	}

	for i, existing := range ac.active {
		if existing.NodeID == nodeID && existing.Name == name {
			anim.started = existing.started
			anim.iteration = existing.iteration
			ac.active[i] = anim
			return
		}
	}

	if len(ac.active) >= MaxConcurrentAnimations {
		copy(ac.active, ac.active[1:])
		ac.active[len(ac.active)-1] = anim
		return
	}

	ac.active = append(ac.active, anim)
}

func (ac *AnimationController) Has(nodeID dom.NodeID, name string) bool {
	for i := range ac.active {
		if ac.active[i].NodeID == nodeID && ac.active[i].Name == name {
			return true
		}
	}
	return false
}

func (ac *AnimationController) Get(nodeID dom.NodeID, name string) (ActiveAnimation, bool) {
	for i := range ac.active {
		if ac.active[i].NodeID == nodeID && ac.active[i].Name == name {
			return ac.active[i], true
		}
	}
	return ActiveAnimation{}, false
}

func (ac *AnimationController) CancelNode(nodeID dom.NodeID) {
	kept := ac.active[:0]
	for _, a := range ac.active {
		if a.NodeID == nodeID {
			if !a.finished {
				ac.pendingEnds = append(ac.pendingEnds, AnimationEvent{NodeID: a.NodeID, Name: a.Name, Type: "animationcancel"})
			}
			continue
		}
		kept = append(kept, a)
	}
	ac.active = kept
}

func (ac *AnimationController) CancelExcept(nodeID dom.NodeID, keep map[string]bool) {
	kept := ac.active[:0]
	for _, a := range ac.active {
		if a.NodeID == nodeID && !keep[a.Name] {
			if !a.finished {
				ac.pendingEnds = append(ac.pendingEnds, AnimationEvent{NodeID: a.NodeID, Name: a.Name, Type: "animationcancel"})
			}
			continue
		}
		kept = append(kept, a)
	}
	ac.active = kept
}

func (ac *AnimationController) HasUnpinnedNode(nodeID dom.NodeID) bool {
	for i := range ac.active {
		if ac.active[i].NodeID == nodeID && !ac.active[i].pinned {
			return true
		}
	}
	return false
}

func (ac *AnimationController) PinUnpinned(now time.Time) {
	for i := range ac.active {
		a := &ac.active[i]
		if !a.pinned {
			a.StartTime = now
			a.pinned = true
		}
	}
}

func (ac *AnimationController) SetPlayState(nodeID dom.NodeID, name, state string) {
	for i := range ac.active {
		if ac.active[i].NodeID == nodeID && ac.active[i].Name == name {
			ac.active[i].paused = strings.EqualFold(state, "paused")
			return
		}
	}
}

func (ac *AnimationController) Revision() uint64 {
	return ac.revision
}

func (ac *AnimationController) Update(now time.Time) bool {
	anyActive := false
	for i := range ac.active {
		a := &ac.active[i]
		if a.finished {
			if a.FillMode == FillForwards || a.FillMode == FillBoth {
				anyActive = true
			}
			continue
		}

		elapsed := now.Sub(a.StartTime)
		if a.paused {
			if !a.hasHold {
				a.hold = elapsed
				a.hasHold = true
			}
			elapsed = a.hold
		}
		previousOffset := a.offset
		previousIteration := a.iteration
		previousFinished := a.finished
		a.elapsed = elapsed

		if elapsed < a.Delay {
			anyActive = true
			continue
		}
		if !a.started {
			a.started = true
			ac.pendingEnds = append(ac.pendingEnds, AnimationEvent{NodeID: a.NodeID, Name: a.Name, Type: "animationstart"})
		}

		activeDuration := elapsed - a.Delay
		if a.Duration <= 0 {
			a.finished = true
			a.iteration = 0
			a.offset = finalOffset(a)
			ac.note(previousOffset, previousIteration, previousFinished, a)
			ac.noteEnd(previousFinished, a)
			continue
		}

		totalProgress := float64(activeDuration) / float64(a.Duration)

		if a.IterCount > 0 && int(totalProgress) >= a.IterCount {
			a.finished = true
			a.iteration = a.IterCount - 1
			a.offset = finalOffset(a)
			ac.note(previousOffset, previousIteration, previousFinished, a)
			ac.noteEnd(previousFinished, a)
			continue
		}

		a.iteration = int(totalProgress)
		if a.iteration > previousIteration {
			ac.pendingEnds = append(ac.pendingEnds, AnimationEvent{NodeID: a.NodeID, Name: a.Name, Type: "animationiteration"})
		}
		iterProgress := totalProgress - float64(a.iteration)

		a.offset = applyDirection(iterProgress, a.iteration, a.Direction)

		eased := a.Timing.Eval(float64(a.offset))
		a.offset = float32(eased)

		ac.note(previousOffset, previousIteration, previousFinished, a)
		anyActive = true
	}
	return anyActive
}

func (ac *AnimationController) noteEnd(previousFinished bool, a *ActiveAnimation) {
	if !previousFinished {
		ac.pendingEnds = append(ac.pendingEnds, AnimationEvent{NodeID: a.NodeID, Name: a.Name, Type: "animationend"})
	}
}

func (ac *AnimationController) note(previousOffset float32, previousIteration int, previousFinished bool, a *ActiveAnimation) {
	if a.offset != previousOffset || a.iteration != previousIteration || a.finished != previousFinished {
		ac.revision++
	}
}

func (ac *AnimationController) HasActive() bool {
	for i := range ac.active {
		a := &ac.active[i]
		if !a.finished {
			return true
		}
		if a.FillMode == FillForwards || a.FillMode == FillBoth {
			return true
		}
	}
	return false
}

func (ac *AnimationController) RemoveCompleted() {
	kept := ac.active[:0]
	removed := false
	for _, a := range ac.active {
		if a.finished && a.FillMode != FillForwards && a.FillMode != FillBoth {
			removed = true
			continue
		}
		kept = append(kept, a)
	}
	if removed {
		ac.revision++
	}
	ac.active = kept
}

func (ac *AnimationController) NodeIDs() []dom.NodeID {
	var ids []dom.NodeID
	seen := make(map[dom.NodeID]bool, len(ac.active))
	for i := range ac.active {
		id := ac.active[i].NodeID
		if seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}

func (ac *AnimationController) ValuesFor(nodeID dom.NodeID) map[string]string {
	var values map[string]string
	for i := range ac.active {
		a := &ac.active[i]
		if a.NodeID != nodeID || !a.applies() {
			continue
		}
		seen := make(map[string]bool)
		for _, stop := range a.Keyframes {
			for property := range stop.Declarations {
				if seen[property] {
					continue
				}
				seen[property] = true
				v := interpolateAtOffset(a, property, a.offset)
				if v == "" {
					continue
				}
				if values == nil {
					values = make(map[string]string)
				}
				values[property] = v
			}
		}
	}
	return values
}

func (a *ActiveAnimation) applies() bool {
	if a.elapsed < a.Delay {
		return a.FillMode == FillBackwards || a.FillMode == FillBoth
	}
	if a.IterCount > 0 && a.elapsed > a.Delay+a.Duration*time.Duration(a.IterCount) {
		return a.FillMode == FillForwards || a.FillMode == FillBoth
	}
	return true
}

func (ac *AnimationController) GetInterpolatedValue(nodeID dom.NodeID, property string) (string, bool) {
	value := ""
	found := false
	for i := range ac.active {
		a := &ac.active[i]
		if a.NodeID != nodeID || !a.applies() {
			continue
		}
		if len(a.Keyframes) == 0 {
			continue
		}

		hasProp := false
		for _, kf := range a.Keyframes {
			if _, ok := kf.Declarations[property]; ok {
				hasProp = true
				break
			}
		}
		if !hasProp {
			continue
		}

		value = interpolateAtOffset(a, property, a.offset)
		found = true
	}
	return value, found
}

func interpolateAtOffset(a *ActiveAnimation, property string, offset float32) string {
	stops := a.Keyframes
	if len(stops) == 0 {
		return ""
	}
	if len(stops) == 1 {
		v, ok := stops[0].Declarations[property]
		if !ok {
			return ""
		}
		return v
	}

	lo, hi := 0, len(stops)-1
	for i := 0; i < len(stops)-1; i++ {
		if offset >= stops[i].Offset && offset <= stops[i+1].Offset {
			lo = i
			hi = i + 1
			break
		}
	}

	if offset < stops[0].Offset || offset > stops[len(stops)-1].Offset {
		segLo, segHi := 0, 1
		if offset > stops[len(stops)-1].Offset {
			segLo = len(stops) - 2
			segHi = len(stops) - 1
		}
		if fromVal, ok := stops[segLo].Declarations[property]; ok {
			if toVal, ok := stops[segHi].Declarations[property]; ok {
				span := float64(stops[segHi].Offset - stops[segLo].Offset)
				if span > 0 {
					segProgress := (float64(offset) - float64(stops[segLo].Offset)) / span
					if v, ok := fontInterpolatedValue(property, fromVal, toVal, segProgress); ok {
						return v
					}
				}
			}
		}
	}
	if offset <= stops[0].Offset {
		v, _ := stops[0].Declarations[property]
		return v
	}
	if offset >= stops[len(stops)-1].Offset {
		v, _ := stops[len(stops)-1].Declarations[property]
		return v
	}

	fromVal, fromOK := stops[lo].Declarations[property]
	toVal, toOK := stops[hi].Declarations[property]

	if !fromOK && !toOK {
		return ""
	}
	if !fromOK {
		return toVal
	}
	if !toOK {
		return fromVal
	}

	span := float64(stops[hi].Offset - stops[lo].Offset)
	if span <= 0 {
		return toVal
	}
	segProgress := (float64(offset) - float64(stops[lo].Offset)) / span

	if fromColor, ok := css.ParseColor(fromVal); ok {
		if toColor, ok := css.ParseColor(toVal); ok {
			c := InterpolateColor(fromColor, toColor, segProgress)
			return formatColor(c)
		}
	}

	if fromNum, fromUnit, ok := parseNumericValue(fromVal); ok {
		if toNum, toUnit, ok := parseNumericValue(toVal); ok && toUnit == fromUnit {
			n := InterpolateNum(fromNum, toNum, segProgress)
			return formatNumericValue(n, fromUnit)
		}
	}

	if v, ok := fontInterpolatedValue(property, fromVal, toVal, segProgress); ok {
		return v
	}

	if fromFuncs := css.ParseTransform(fromVal); len(fromFuncs) > 0 {
		if toFuncs := css.ParseTransform(toVal); len(toFuncs) > 0 {
			if blended, ok := css.InterpolateTransform(fromFuncs, toFuncs, segProgress); ok {
				return css.FormatTransform(blended)
			}
		}
	}

	if segProgress < 0.5 {
		return fromVal
	}
	return toVal
}

func applyDirection(progress float64, iteration int, dir AnimationDirection) float32 {
	switch dir {
	case AnimNormal:
		return float32(progress)
	case AnimReverse:
		return float32(1 - progress)
	case AnimAlternate:
		if iteration%2 == 0 {
			return float32(progress)
		}
		return float32(1 - progress)
	case AnimAlternateReverse:
		if iteration%2 == 0 {
			return float32(1 - progress)
		}
		return float32(progress)
	}
	return float32(progress)
}

func finalOffset(a *ActiveAnimation) float32 {
	switch a.Direction {
	case AnimNormal, AnimAlternate:
		if a.IterCount > 0 && a.IterCount%2 == 0 && a.Direction == AnimAlternate {
			return 0
		}
		return 1
	case AnimReverse, AnimAlternateReverse:
		if a.Direction == AnimAlternateReverse {
			if a.IterCount > 0 && a.IterCount%2 == 0 {
				return 1
			}
		}
		return 0
	}
	return 1
}

func parseNumericValue(s string) (float64, string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, "", false
	}

	i := 0
	if i < len(s) && (s[i] == '-' || s[i] == '+') {
		i++
	}
	hasDigit := false
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		hasDigit = true
		i++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			hasDigit = true
			i++
		}
	}
	if !hasDigit {
		return 0, "", false
	}

	numStr := s[:i]
	unit := strings.TrimSpace(s[i:])

	v, err := strconv.ParseFloat(numStr, 64)
	if err != nil {
		return 0, "", false
	}
	return v, unit, true
}

func fontStyleObliqueAngle(s string) (float64, bool) {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(s)))
	if len(fields) == 0 || fields[0] != "oblique" {
		return 0, false
	}
	if len(fields) == 1 {
		return 14, true
	}
	if len(fields) > 2 {
		return 0, false
	}
	return obliqueAngleDegrees(fields[1])
}

func fontWeightNumber(s string) (float64, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "normal":
		return 400, true
	case "bold":
		return 700, true
	}
	n, unit, ok := parseNumericValue(s)
	if !ok || unit != "" {
		return 0, false
	}
	return n, true
}

func fontInterpolatedValue(property, fromVal, toVal string, t float64) (string, bool) {
	if property == "font-weight" {
		fromNum, fromOK := fontWeightNumber(fromVal)
		toNum, toOK := fontWeightNumber(toVal)
		if !fromOK || !toOK {
			return "", false
		}
		return formatNumericValue(fromNum*(1-t)+toNum*t, ""), true
	}
	if property == "font-style" {
		fromAngle, fromOK := fontStyleObliqueAngle(fromVal)
		toAngle, toOK := fontStyleObliqueAngle(toVal)
		if !fromOK || !toOK {
			return "", false
		}
		return "oblique " + formatNumericValue(fromAngle*(1-t)+toAngle*t, "deg"), true
	}
	fromNum, fromUnit, ok := parseFontInterpolatable(property, fromVal)
	if !ok {
		return "", false
	}
	toNum, toUnit, ok := parseFontInterpolatable(property, toVal)
	if !ok || toUnit != fromUnit {
		return "", false
	}
	return formatNumericValue(fromNum*(1-t)+toNum*t, fromUnit), true
}

func parseFontInterpolatable(property, s string) (float64, string, bool) {
	if property != "font-size-adjust" && property != "font-stretch" && property != "font-width" {
		return 0, "", false
	}
	unit := ""
	if property != "font-size-adjust" {
		unit = "%"
	}
	trimmed := strings.TrimSpace(s)
	if n, u, ok := parseNumericValue(trimmed); ok {
		if property == "font-size-adjust" {
			if u != "" {
				return 0, "", false
			}
			return n, "", true
		}
		if u == "%" || u == "" {
			return n, "%", true
		}
		return 0, "", false
	}
	fields := splitTopLevelSpaceTokens(strings.ToLower(trimmed))
	expr := trimmed
	if len(fields) == 2 {
		if fields[0] != "ex-height" {
			return 0, "", false
		}
		expr = fields[1]
	} else if len(fields) != 1 {
		return 0, "", false
	}
	open := strings.Index(expr, "(")
	if open < 0 {
		return 0, "", false
	}
	name := strings.ToLower(strings.TrimSpace(expr[:open]))
	if (name == "calc" || name == "min" || name == "max" || name == "clamp") && strings.HasSuffix(strings.TrimSpace(expr), ")") {
		inner := expr[open+1 : strings.LastIndex(expr, ")")]
		v, ok := css.EvalFuncWithBaseAndRem(name, inner, 16, 16, 1440, 900, 100)
		if ok {
			return float64(v), unit, true
		}
		return 0, "", false
	}
	v, ok := css.EvalFuncWithBaseAndRem("calc", expr, 16, 16, 1440, 900, 100)
	if !ok {
		return 0, "", false
	}
	return float64(v), unit, true
}

func formatNumericValue(v float64, unit string) string {
	s := strconv.FormatFloat(v, 'f', 4, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
	}
	return s + unit
}

func formatColor(c css.Color) string {
	if c.A == 255 {
		return "rgb(" + strconv.Itoa(int(c.R)) + ", " + strconv.Itoa(int(c.G)) + ", " + strconv.Itoa(int(c.B)) + ")"
	}
	alpha := float64(c.A) / 255.0
	return "rgba(" + strconv.Itoa(int(c.R)) + ", " + strconv.Itoa(int(c.G)) + ", " + strconv.Itoa(int(c.B)) + ", " + strconv.FormatFloat(alpha, 'f', 2, 64) + ")"
}
