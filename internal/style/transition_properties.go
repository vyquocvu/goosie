package style

import (
	"github.com/vyquocvu/goosie/internal/css"
)

func applyTransitionProperty(cs *ComputedStyle, value string) {
	props := css.ParseTransitionProperty(value)
	if len(cs.Transitions) == 0 {
		if len(props) == 0 {
			cs.Transitions = nil
			return
		}
		for _, p := range props {
			cs.Transitions = append(cs.Transitions, css.Transition{
				Property: p,
				Timing:   css.TimingEase,
			})
		}
		return
	}
	for i := range cs.Transitions {
		if i < len(props) {
			cs.Transitions[i].Property = props[i]
		}
	}
}

func applyTransitionDuration(cs *ComputedStyle, value string) {
	durations := css.ParseTransitionDuration(value)
	if len(cs.Transitions) == 0 && len(durations) > 0 {
		cs.Transitions = append(cs.Transitions, css.Transition{
			Property: "all",
			Timing:   css.TimingEase,
		})
	}
	for i := range cs.Transitions {
		if i < len(durations) {
			cs.Transitions[i].Duration = durations[i]
		}
	}
}

func applyTransitionTimingFunction(cs *ComputedStyle, value string) {
	funcs := css.ParseTransitionTimingFunction(value)
	if len(cs.Transitions) == 0 && len(funcs) > 0 {
		cs.Transitions = append(cs.Transitions, css.Transition{
			Property: "all",
			Timing:   css.TimingEase,
		})
	}
	for i := range cs.Transitions {
		if i < len(funcs) {
			cs.Transitions[i].Timing = funcs[i]
		}
	}
}

func applyTransitionDelay(cs *ComputedStyle, value string) {
	delays := css.ParseTransitionDelay(value)
	if len(cs.Transitions) == 0 && len(delays) > 0 {
		cs.Transitions = append(cs.Transitions, css.Transition{
			Property: "all",
			Timing:   css.TimingEase,
		})
	}
	for i := range cs.Transitions {
		if i < len(delays) {
			cs.Transitions[i].Delay = delays[i]
		}
	}
}

func applyTransitionBehavior(cs *ComputedStyle, value string) {
	behaviors := css.ParseTransitionBehavior(value)
	if len(cs.Transitions) == 0 && len(behaviors) > 0 {
		cs.Transitions = append(cs.Transitions, css.Transition{
			Property: "all",
			Timing:   css.TimingEase,
		})
	}
	for i := range cs.Transitions {
		if i < len(behaviors) {
			cs.Transitions[i].AllowDiscrete = behaviors[i]
		}
	}
}
