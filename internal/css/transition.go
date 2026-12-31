package css

import (
	"math"
	"strconv"
	"strings"
)

type TimingFunc struct {
	kind uint8
	x1   float64
	y1   float64
	x2   float64
	y2   float64
	n    int
	jump uint8
}

const (
	timingEase uint8 = iota
	timingLinear
	timingEaseIn
	timingEaseOut
	timingEaseInOut
	timingCubic
	timingSteps
)

const (
	stepsEnd uint8 = iota
	stepsStart
	stepsJumpNone
	stepsJumpBoth
)

var (
	TimingEase      = TimingFunc{kind: timingEase}
	TimingLinear    = TimingFunc{kind: timingLinear}
	TimingEaseIn    = TimingFunc{kind: timingEaseIn}
	TimingEaseOut   = TimingFunc{kind: timingEaseOut}
	TimingEaseInOut = TimingFunc{kind: timingEaseInOut}
)

func (t TimingFunc) String() string {
	switch t.kind {
	case timingLinear:
		return "linear"
	case timingEaseIn:
		return "ease-in"
	case timingEaseOut:
		return "ease-out"
	case timingEaseInOut:
		return "ease-in-out"
	case timingCubic:
		return "cubic-bezier(" + strconv.FormatFloat(t.x1, 'g', -1, 64) + ", " +
			strconv.FormatFloat(t.y1, 'g', -1, 64) + ", " +
			strconv.FormatFloat(t.x2, 'g', -1, 64) + ", " +
			strconv.FormatFloat(t.y2, 'g', -1, 64) + ")"
	case timingSteps:
		n := t.n
		if n <= 0 {
			n = 1
		}
		switch t.jump {
		case stepsStart:
			return "steps(" + strconv.Itoa(n) + ", start)"
		case stepsJumpNone:
			return "steps(" + strconv.Itoa(n) + ", jump-none)"
		case stepsJumpBoth:
			return "steps(" + strconv.Itoa(n) + ", jump-both)"
		default:
			return "steps(" + strconv.Itoa(n) + ")"
		}
	default:
		return "ease"
	}
}

func ParseTimingFunc(s string) TimingFunc {
	lower := strings.ToLower(strings.TrimSpace(s))
	switch lower {
	case "linear":
		return TimingLinear
	case "ease-in":
		return TimingEaseIn
	case "ease-out":
		return TimingEaseOut
	case "ease-in-out":
		return TimingEaseInOut
	case "ease":
		return TimingEase
	}
	if strings.HasPrefix(lower, "cubic-bezier(") && strings.HasSuffix(lower, ")") {
		args := strings.Split(lower[len("cubic-bezier("):len(lower)-1], ",")
		if len(args) != 4 {
			return TimingEase
		}
		vals := make([]float64, 4)
		for i, arg := range args {
			v, err := strconv.ParseFloat(strings.TrimSpace(arg), 64)
			if err != nil {
				return TimingEase
			}
			vals[i] = v
		}
		if vals[0] < 0 || vals[0] > 1 || vals[2] < 0 || vals[2] > 1 {
			return TimingEase
		}
		return TimingFunc{kind: timingCubic, x1: vals[0], y1: vals[1], x2: vals[2], y2: vals[3]}
	}
	if strings.HasPrefix(lower, "steps(") && strings.HasSuffix(lower, ")") {
		args := strings.Split(lower[len("steps("):len(lower)-1], ",")
		count, err := strconv.Atoi(strings.TrimSpace(args[0]))
		if err != nil || count < 1 {
			return TimingEase
		}
		jump := stepsEnd
		if len(args) > 1 {
			switch strings.TrimSpace(args[1]) {
			case "start", "jump-start":
				jump = stepsStart
			case "end", "jump-end":
				jump = stepsEnd
			case "jump-none":
				jump = stepsJumpNone
			case "jump-both":
				jump = stepsJumpBoth
			default:
				return TimingEase
			}
		}
		return TimingFunc{kind: timingSteps, n: count, jump: jump}
	}
	return TimingEase
}

func (tf TimingFunc) Eval(t float64) float64 {
	if tf.kind == timingSteps {
		return evalSteps(t, tf.n, tf.jump)
	}
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	switch tf.kind {
	case timingLinear:
		return t
	case timingEaseIn:
		return t * t
	case timingEaseOut:
		return t * (2 - t)
	case timingEaseInOut:
		if t < 0.5 {
			return 2 * t * t
		}
		return -1 + (4-2*t)*t
	case timingCubic:
		return cubicBezier(tf.x1, tf.y1, tf.x2, tf.y2, t)
	}
	return cubicBezier(0.25, 0.1, 0.25, 1.0, t)
}

func evalSteps(t float64, n int, jump uint8) float64 {
	if n < 1 {
		return t
	}
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	jumps := n
	switch jump {
	case stepsJumpNone:
		jumps = n - 1
	case stepsJumpBoth:
		jumps = n + 1
	}
	if jumps < 1 {
		return t
	}
	step := int(math.Floor(t * float64(n)))
	if jump == stepsStart || jump == stepsJumpBoth {
		step++
	}
	if step < 0 {
		step = 0
	}
	if step > jumps {
		step = jumps
	}
	return float64(step) / float64(jumps)
}

func cubicBezier(x1, y1, x2, y2, t float64) float64 {
	u := solveBezierX(x1, x2, t)
	return bezier(y1, y2, u)
}

func solveBezierX(x1, x2, t float64) float64 {
	u := t
	for i := 0; i < 8; i++ {
		x := bezier(x1, x2, u) - t
		if abs64(x) < 1e-7 {
			return u
		}
		d := bezierDeriv(x1, x2, u)
		if abs64(d) < 1e-7 {
			break
		}
		next := u - x/d
		if next < 0 || next > 1 {
			break
		}
		u = next
	}
	lo, hi := 0.0, 1.0
	for i := 0; i < 60; i++ {
		mid := (lo + hi) / 2
		x := bezier(x1, x2, mid) - t
		if abs64(x) < 1e-7 {
			return mid
		}
		if x > 0 {
			hi = mid
		} else {
			lo = mid
		}
	}
	return (lo + hi) / 2
}

func bezier(p1, p2, t float64) float64 {
	t2 := t * t
	t3 := t2 * t
	return 3*(1-t)*(1-t)*t*p1 + 3*(1-t)*t2*p2 + t3
}

func bezierDeriv(p1, p2, t float64) float64 {
	return 3*(1-t)*(1-t)*p1 + 6*(1-t)*t*(p2-p1) + 3*t*t*(1-p2)
}

func abs64(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

type Transition struct {
	Property      string
	Duration      float64
	Timing        TimingFunc
	Delay         float64
	AllowDiscrete bool
}

func ParseTransitionShorthand(value string) []Transition {
	value = strings.TrimSpace(value)
	if value == "" || strings.ToLower(value) == "none" {
		return nil
	}

	parts := splitCommaList(value)
	var transitions []Transition
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		transitions = append(transitions, parseOneTransition(part))
	}
	return transitions
}

func splitCommaList(s string) []string {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func parseOneTransition(s string) Transition {
	tr := Transition{
		Property: "all",
		Timing:   TimingEase,
	}

	tokens := splitTransitionTokens(s)
	var times []float64

	for _, tok := range tokens {
		lower := strings.ToLower(tok)
		if isTimingValue(lower) {
			if t, ok := parseTime(lower); ok {
				times = append(times, t)
			}
			continue
		}
		if isTimingFuncKeyword(lower) {
			tr.Timing = ParseTimingFunc(lower)
			continue
		}
		if lower == "allow-discrete" {
			tr.AllowDiscrete = true
			continue
		}
		if lower == "normal" {
			continue
		}
		tr.Property = lower
	}

	if len(times) > 0 {
		tr.Duration = times[0]
	}
	if len(times) > 1 {
		tr.Delay = times[1]
	}

	return tr
}

func splitTransitionTokens(s string) []string {
	var tokens []string
	depth := 0
	start := -1
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '(':
			depth++
			if start < 0 {
				start = i
			}
		case ')':
			if depth > 0 {
				depth--
			}
			if depth == 0 && start >= 0 {
				tokens = append(tokens, strings.TrimSpace(s[start:i+1]))
				start = -1
			}
		case ' ', '\t':
			if depth == 0 {
				if start >= 0 {
					tokens = append(tokens, strings.TrimSpace(s[start:i]))
					start = -1
				}
			} else if start < 0 {
				start = i
			}
		default:
			if start < 0 {
				start = i
			}
		}
	}
	if start >= 0 {
		tokens = append(tokens, strings.TrimSpace(s[start:]))
	}
	return tokens
}

func isTimingValue(s string) bool {
	return strings.HasSuffix(s, "s") || strings.HasSuffix(s, "ms")
}

func isTimingFuncKeyword(s string) bool {
	switch s {
	case "ease", "linear", "ease-in", "ease-out", "ease-in-out":
		return true
	}
	return strings.HasPrefix(s, "cubic-bezier") || strings.HasPrefix(s, "steps")
}

func parseTime(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "ms") {
		num := strings.TrimSpace(s[:len(s)-2])
		v, ok := parseFloat64(num)
		if !ok {
			return 0, false
		}
		return v / 1000, true
	}
	if strings.HasSuffix(s, "s") {
		num := strings.TrimSpace(s[:len(s)-1])
		v, ok := parseFloat64(num)
		if !ok {
			return 0, false
		}
		return v, true
	}
	return 0, false
}

func parseFloat64(s string) (float64, bool) {
	if s == "" {
		return 0, false
	}
	v := parseFloat(s)
	return v, v != 0 || s == "0" || s == "0.0" || s == ".0" || s == "0." ||
		strings.HasPrefix(s, "0.") || strings.HasPrefix(s, ".0") ||
		strings.HasPrefix(s, "-0") || strings.HasPrefix(s, "+0")
}

func ParseTransitionProperty(value string) []string {
	value = strings.TrimSpace(strings.ToLower(value))
	if value == "" || value == "none" {
		return nil
	}
	if value == "all" {
		return []string{"all"}
	}
	var props []string
	for _, p := range strings.Split(value, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			props = append(props, p)
		}
	}
	return props
}

func ParseTransitionDuration(value string) []float64 {
	var durations []float64
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if t, ok := parseTime(part); ok {
			durations = append(durations, t)
		}
	}
	return durations
}

func ParseTransitionTimingFunction(value string) []TimingFunc {
	var funcs []TimingFunc
	for _, part := range splitCommaList(value) {
		part = strings.TrimSpace(part)
		if part != "" {
			funcs = append(funcs, ParseTimingFunc(part))
		}
	}
	return funcs
}

func ParseTransitionDelay(value string) []float64 {
	var delays []float64
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if t, ok := parseTime(part); ok {
			delays = append(delays, t)
		}
	}
	return delays
}

func ParseTransitionBehavior(value string) []bool {
	var behaviors []bool
	for _, part := range strings.Split(value, ",") {
		switch strings.ToLower(strings.TrimSpace(part)) {
		case "normal":
			behaviors = append(behaviors, false)
		case "allow-discrete":
			behaviors = append(behaviors, true)
		}
	}
	return behaviors
}
