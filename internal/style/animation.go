package style

import "github.com/vyquocvu/goosie/internal/css"

func (s *ComputedStyle) AnimationList() css.AnimationList {
	if s == nil || s.Rare == nil {
		return css.AnimationList{}
	}
	return s.Rare.Animations
}

func (s *ComputedStyle) AnimationListPtr() *css.AnimationList {
	if s == nil || s.Rare == nil {
		return nil
	}
	return &s.Rare.Animations
}

func (s *ComputedStyle) AnimationCount() int {
	if s == nil || s.Rare == nil {
		return 0
	}
	return s.Rare.Animations.Count()
}

func (s *ComputedStyle) AnimationTimingFunc() css.TimingFunc {
	if s == nil || s.Rare == nil {
		return css.TimingFunc{}
	}
	return s.Rare.AnimationTiming
}

func (s *ComputedStyle) ensureAnimationList() *css.AnimationList {
	return &s.ensureRare().Animations
}

func (cs *ComputedStyle) syncAnimationScalars() {
	if cs == nil || cs.Rare == nil {
		return
	}
	a := cs.Rare.Animations.At(0)
	cs.AnimationName = a.Name
	cs.AnimationDuration = a.Duration
	cs.Rare.AnimationTiming = a.Timing
	cs.AnimationDelay = a.Delay
	cs.AnimationIterCount = a.IterCount
	cs.AnimationDirection = a.Direction
	cs.AnimationFillMode = a.FillMode
	cs.AnimationPlayState = a.PlayState
}

func (cs *ComputedStyle) applyAnimationProperty(prop, value string) bool {
	switch prop {
	case "animation":
		*cs.ensureAnimationList() = css.ParseAnimationShorthandList(value)
	case "animation-name":
		cs.ensureAnimationList().Names = css.ParseAnimationNameList(value)
	case "animation-duration":
		cs.ensureAnimationList().Durations = css.ParseAnimationDurationList(value)
	case "animation-timing-function":
		cs.ensureAnimationList().Timings = css.ParseAnimationTimingList(value)
	case "animation-delay":
		cs.ensureAnimationList().Delays = css.ParseAnimationDelayList(value)
	case "animation-iteration-count":
		cs.ensureAnimationList().IterCounts = css.ParseAnimationIterationList(value)
	case "animation-direction":
		cs.ensureAnimationList().Directions = css.ParseAnimationDirectionList(value)
	case "animation-fill-mode":
		cs.ensureAnimationList().FillModes = css.ParseAnimationFillModeList(value)
	case "animation-play-state":
		cs.ensureAnimationList().PlayStates = css.ParseAnimationPlayStateList(value)
	default:
		return false
	}
	cs.syncAnimationScalars()
	return true
}

func (cs *ComputedStyle) copyAnimationProperty(src *ComputedStyle, prop string) bool {
	if src == nil || src.Rare == nil {
		if cs == nil || cs.Rare == nil {
			switch prop {
			case "animation", "animation-name", "animation-duration", "animation-timing-function",
				"animation-delay", "animation-iteration-count", "animation-direction",
				"animation-fill-mode", "animation-play-state":
				return true
			default:
				return false
			}
		}
	}
	switch prop {
	case "animation":
		*cs.ensureAnimationList() = src.AnimationList()
	case "animation-name":
		cs.ensureAnimationList().Names = src.AnimationList().Names
	case "animation-duration":
		cs.ensureAnimationList().Durations = src.AnimationList().Durations
	case "animation-timing-function":
		cs.ensureAnimationList().Timings = src.AnimationList().Timings
	case "animation-delay":
		cs.ensureAnimationList().Delays = src.AnimationList().Delays
	case "animation-iteration-count":
		cs.ensureAnimationList().IterCounts = src.AnimationList().IterCounts
	case "animation-direction":
		cs.ensureAnimationList().Directions = src.AnimationList().Directions
	case "animation-fill-mode":
		cs.ensureAnimationList().FillModes = src.AnimationList().FillModes
	case "animation-play-state":
		cs.ensureAnimationList().PlayStates = src.AnimationList().PlayStates
	default:
		return false
	}
	cs.syncAnimationScalars()
	return true
}
