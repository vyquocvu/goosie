package css

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

type KeyframesRule struct {
	Name  string
	Stops []KeyframeStop
}

type KeyframeStop struct {
	Offset       float32
	Declarations map[string]string
}

func ParseKeyframes(body string) ([]KeyframeStop, error) {
	var stops []KeyframeStop
	pos := 0
	for pos < len(body) {
		for pos < len(body) && isKFWhitespace(body[pos]) {
			pos++
		}
		if pos >= len(body) {
			break
		}

		selStart := pos
		for pos < len(body) && body[pos] != '{' {
			pos++
		}
		if pos >= len(body) {
			break
		}
		selText := strings.TrimSpace(body[selStart:pos])
		pos++

		depth := 1
		blockStart := pos
		for pos < len(body) && depth > 0 {
			switch body[pos] {
			case '{':
				depth++
			case '}':
				depth--
			}
			if depth == 0 {
				break
			}
			pos++
		}
		blockText := body[blockStart:pos]
		if pos < len(body) {
			pos++
		}

		if selText == "" {
			continue
		}

		offsets, err := parseKeyframeSelectors(selText)
		if err != nil {
			return nil, err
		}

		decls := parseKeyframeDeclarations(blockText)

		for _, off := range offsets {
			d := make(map[string]string, len(decls))
			for k, v := range decls {
				d[k] = v
			}
			stops = append(stops, KeyframeStop{
				Offset:       off,
				Declarations: d,
			})
		}
	}

	sort.Slice(stops, func(i, j int) bool {
		return stops[i].Offset < stops[j].Offset
	})

	return stops, nil
}

func isKFWhitespace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func parseKeyframeSelectors(s string) ([]float32, error) {
	parts := strings.Split(s, ",")
	var offsets []float32
	for _, part := range parts {
		part = strings.TrimSpace(strings.ToLower(part))
		if part == "" {
			continue
		}
		switch part {
		case "from":
			offsets = append(offsets, 0.0)
		case "to":
			offsets = append(offsets, 1.0)
		default:
			if !strings.HasSuffix(part, "%") {
				return nil, fmt.Errorf("invalid keyframe selector: %q", part)
			}
			numStr := strings.TrimSpace(part[:len(part)-1])
			v, ok := parseFloat64(numStr)
			if !ok {
				return nil, fmt.Errorf("invalid keyframe percentage: %q", part)
			}
			if v < 0 || v > 100 {
				return nil, fmt.Errorf("keyframe percentage out of range: %q", part)
			}
			offsets = append(offsets, float32(v/100))
		}
	}
	if len(offsets) == 0 {
		return nil, fmt.Errorf("empty keyframe selector")
	}
	return offsets, nil
}

func parseKeyframeDeclarations(s string) map[string]string {
	decls := make(map[string]string)
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		colonIdx := strings.Index(part, ":")
		if colonIdx < 0 {
			continue
		}
		prop := strings.TrimSpace(part[:colonIdx])
		val := strings.TrimSpace(part[colonIdx+1:])
		if prop == "" || val == "" {
			continue
		}
		if !strings.HasPrefix(prop, "--") {
			prop = strings.ToLower(prop)
		}
		decls[prop] = val
	}
	return decls
}

type AnimationDirection int

const (
	AnimNormal AnimationDirection = iota
	AnimReverse
	AnimAlternate
	AnimAlternateReverse
)

func (d AnimationDirection) String() string {
	switch d {
	case AnimReverse:
		return "reverse"
	case AnimAlternate:
		return "alternate"
	case AnimAlternateReverse:
		return "alternate-reverse"
	default:
		return "normal"
	}
}

func ParseAnimationDirection(s string) AnimationDirection {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "reverse":
		return AnimReverse
	case "alternate":
		return AnimAlternate
	case "alternate-reverse":
		return AnimAlternateReverse
	}
	return AnimNormal
}

type AnimationFillMode int

const (
	FillNone AnimationFillMode = iota
	FillForwards
	FillBackwards
	FillBoth
)

func (m AnimationFillMode) String() string {
	switch m {
	case FillForwards:
		return "forwards"
	case FillBackwards:
		return "backwards"
	case FillBoth:
		return "both"
	default:
		return "none"
	}
}

func ParseAnimationFillMode(s string) AnimationFillMode {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "forwards":
		return FillForwards
	case "backwards":
		return FillBackwards
	case "both":
		return FillBoth
	}
	return FillNone
}

func ParseDuration(s string) time.Duration {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if strings.HasSuffix(s, "ms") {
		num := strings.TrimSpace(s[:len(s)-2])
		if v, ok := parseFloat64(num); ok {
			return time.Duration(v * float64(time.Millisecond))
		}
		return 0
	}
	if strings.HasSuffix(s, "s") {
		num := strings.TrimSpace(s[:len(s)-1])
		if v, ok := parseFloat64(num); ok {
			return time.Duration(v * float64(time.Second))
		}
		return 0
	}
	return 0
}

func ParseAnimationShorthand(value string) (
	name string,
	duration time.Duration,
	timing TimingFunc,
	delay time.Duration,
	iterCount int,
	direction AnimationDirection,
	fillMode AnimationFillMode,
) {
	timing = TimingEase
	iterCount = 1
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "none") {
		return
	}

	tokens := splitAnimTokens(value)
	timeIdx := 0
	for _, tok := range tokens {
		lower := strings.ToLower(tok)
		switch lower {
		case "ease", "linear", "ease-in", "ease-out", "ease-in-out":
			timing = ParseTimingFunc(lower)
		case "infinite":
			iterCount = 0
		case "normal", "reverse", "alternate", "alternate-reverse":
			direction = ParseAnimationDirection(lower)
		case "forwards", "backwards", "both":
			fillMode = ParseAnimationFillMode(lower)
		default:
			if isTimingFuncKeyword(lower) {
				timing = ParseTimingFunc(lower)
			} else if isTimeValue(lower) {
				d := ParseDuration(lower)
				if timeIdx == 0 {
					duration = d
				} else {
					delay = d
				}
				timeIdx++
			} else if isPositiveInt(lower) {
				if v, ok := parseFloat64(lower); ok {
					iterCount = int(v)
				}
			} else if name == "" {
				name = tok
			}
		}
	}
	return
}

func splitAnimTokens(s string) []string {
	var tokens []string
	depth := 0
	start := -1
	for i := 0; i < len(s); i++ {
		switch s[i] {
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
		case ' ', '\t', '\n', '\r':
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

func ParseAnimationPlayState(s string) string {
	for _, tok := range splitAnimTokens(s) {
		switch strings.ToLower(strings.TrimSpace(tok)) {
		case "paused":
			return "paused"
		case "running":
			return "running"
		}
	}
	return "running"
}

type Animation struct {
	Name      string
	Duration  time.Duration
	Timing    TimingFunc
	Delay     time.Duration
	IterCount int
	Direction AnimationDirection
	FillMode  AnimationFillMode
	PlayState string
}

type AnimationList struct {
	Names      []string
	Durations  []time.Duration
	Timings    []TimingFunc
	Delays     []time.Duration
	IterCounts []int
	Directions []AnimationDirection
	FillModes  []AnimationFillMode
	PlayStates []string
}

func (l AnimationList) Count() int {
	return len(l.Names)
}

func (l AnimationList) At(i int) Animation {
	if i < 0 {
		i = 0
	}
	return Animation{
		Name:      listItem(l.Names, i, "none"),
		Duration:  listItem(l.Durations, i, 0),
		Timing:    listItem(l.Timings, i, TimingEase),
		Delay:     listItem(l.Delays, i, 0),
		IterCount: listItem(l.IterCounts, i, 1),
		Direction: listItem(l.Directions, i, AnimNormal),
		FillMode:  listItem(l.FillModes, i, FillNone),
		PlayState: listItem(l.PlayStates, i, "running"),
	}
}

func listItem[T any](items []T, i int, fallback T) T {
	if len(items) == 0 {
		return fallback
	}
	return items[i%len(items)]
}

func ParseAnimationShorthandList(value string) AnimationList {
	var list AnimationList
	for _, part := range splitCommaList(value) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, duration, timing, delay, iterCount, direction, fillMode := ParseAnimationShorthand(part)
		list.Names = append(list.Names, name)
		list.Durations = append(list.Durations, duration)
		list.Timings = append(list.Timings, timing)
		list.Delays = append(list.Delays, delay)
		list.IterCounts = append(list.IterCounts, iterCount)
		list.Directions = append(list.Directions, direction)
		list.FillModes = append(list.FillModes, fillMode)
		list.PlayStates = append(list.PlayStates, ParseAnimationPlayState(part))
	}
	return list
}

func ParseAnimationNameList(value string) []string {
	return listParts(value, func(s string) (string, bool) {
		return s, true
	})
}

func ParseAnimationDurationList(value string) []time.Duration {
	return listParts(value, func(s string) (time.Duration, bool) {
		return ParseDuration(s), true
	})
}

func ParseAnimationTimingList(value string) []TimingFunc {
	return listParts(value, func(s string) (TimingFunc, bool) {
		return ParseTimingFunc(s), true
	})
}

func ParseAnimationDelayList(value string) []time.Duration {
	return listParts(value, func(s string) (time.Duration, bool) {
		return ParseDuration(s), true
	})
}

func ParseAnimationIterationList(value string) []int {
	return listParts(value, func(s string) (int, bool) {
		if strings.EqualFold(s, "infinite") {
			return 0, true
		}
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 1, false
		}
		return int(v), true
	})
}

func ParseAnimationDirectionList(value string) []AnimationDirection {
	return listParts(value, func(s string) (AnimationDirection, bool) {
		return ParseAnimationDirection(s), true
	})
}

func ParseAnimationFillModeList(value string) []AnimationFillMode {
	return listParts(value, func(s string) (AnimationFillMode, bool) {
		return ParseAnimationFillMode(s), true
	})
}

func ParseAnimationPlayStateList(value string) []string {
	return listParts(value, func(s string) (string, bool) {
		return ParseAnimationPlayState(s), true
	})
}

func listParts[T any](value string, parse func(string) (T, bool)) []T {
	var out []T
	for _, part := range splitCommaList(value) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		item, ok := parse(part)
		if !ok {
			continue
		}
		out = append(out, item)
	}
	return out
}

func isTimeValue(s string) bool {
	return strings.HasSuffix(s, "ms") || strings.HasSuffix(s, "s")
}

func isPositiveInt(s string) bool {
	if s == "" {
		return false
	}
	for i, c := range s {
		if c < '0' || c > '9' {
			if i == 0 && c == '+' {
				continue
			}
			return false
		}
	}
	return true
}
