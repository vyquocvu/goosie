package engine

import (
	"strconv"
	"strings"
	"time"

	"github.com/vyquocvu/goosie/internal/style"
)

func formatCSSSeconds(d time.Duration) string {
	return formatCSSFloatSeconds(d.Seconds())
}

func formatCSSFloatSeconds(secs float64) string {
	if secs == 0 {
		return "0s"
	}
	return strconv.FormatFloat(secs, 'g', -1, 64) + "s"
}

func putAnimationAndTransitionValues(put func(string, string), cs *style.ComputedStyle) {
	if cs == nil {
		return
	}
	animName := defaultKeyword(cs.AnimationName, "none")
	animDur := formatCSSSeconds(cs.AnimationDuration)
	animDelay := formatCSSSeconds(cs.AnimationDelay)
	animTiming := cs.AnimationTimingFunc().String()
	animIter := "1"
	if cs.AnimationIterCount < 0 {
		animIter = "infinite"
	} else if cs.AnimationIterCount > 0 {
		animIter = strconv.Itoa(cs.AnimationIterCount)
	}
	animDir := cs.AnimationDirection.String()
	animFill := cs.AnimationFillMode.String()
	animPlay := defaultKeyword(cs.AnimationPlayState, "running")
	animTimeline := defaultKeyword(cs.AnimationTimeline, "auto")

	animList := cs.AnimationList()
	if len(animList.Names) > 0 {
		names := make([]string, len(animList.Names))
		durs := make([]string, len(animList.Names))
		delays := make([]string, len(animList.Names))
		timings := make([]string, len(animList.Names))
		iters := make([]string, len(animList.Names))
		dirs := make([]string, len(animList.Names))
		fills := make([]string, len(animList.Names))
		plays := make([]string, len(animList.Names))
		for i, name := range animList.Names {
			names[i] = defaultKeyword(name, "none")
			if i < len(animList.Durations) {
				durs[i] = formatCSSSeconds(animList.Durations[i])
			} else {
				durs[i] = animDur
			}
			if i < len(animList.Delays) {
				delays[i] = formatCSSSeconds(animList.Delays[i])
			} else {
				delays[i] = animDelay
			}
			if i < len(animList.Timings) {
				timings[i] = animList.Timings[i].String()
			} else {
				timings[i] = animTiming
			}
			if i < len(animList.IterCounts) {
				if animList.IterCounts[i] < 0 {
					iters[i] = "infinite"
				} else if animList.IterCounts[i] == 0 {
					iters[i] = "0"
				} else {
					iters[i] = strconv.Itoa(animList.IterCounts[i])
				}
			} else {
				iters[i] = animIter
			}
			if i < len(animList.Directions) {
				dirs[i] = animList.Directions[i].String()
			} else {
				dirs[i] = animDir
			}
			if i < len(animList.FillModes) {
				fills[i] = animList.FillModes[i].String()
			} else {
				fills[i] = animFill
			}
			if i < len(animList.PlayStates) {
				plays[i] = defaultKeyword(animList.PlayStates[i], "running")
			} else {
				plays[i] = animPlay
			}
		}
		animName = strings.Join(names, ", ")
		animDur = strings.Join(durs, ", ")
		animDelay = strings.Join(delays, ", ")
		animTiming = strings.Join(timings, ", ")
		animIter = strings.Join(iters, ", ")
		animDir = strings.Join(dirs, ", ")
		animFill = strings.Join(fills, ", ")
		animPlay = strings.Join(plays, ", ")
	}

	put("animation-name", animName)
	put("animation-duration", animDur)
	put("animation-delay", animDelay)
	put("animation-timing-function", animTiming)
	put("animation-iteration-count", animIter)
	put("animation-direction", animDir)
	put("animation-fill-mode", animFill)
	put("animation-play-state", animPlay)
	put("animation-timeline", animTimeline)
	put("animation", animDur+" "+animTiming+" "+animDelay+" "+animIter+" "+animDir+" "+animFill+" "+animPlay+" "+animName)

	if len(cs.Transitions) == 0 {
		put("transition-property", "all")
		put("transition-duration", "0s")
		put("transition-timing-function", "ease")
		put("transition-delay", "0s")
		put("transition-behavior", "normal")
		put("transition", "all 0s ease 0s")
		return
	}
	tProps := make([]string, len(cs.Transitions))
	tDurs := make([]string, len(cs.Transitions))
	tTimings := make([]string, len(cs.Transitions))
	tDelays := make([]string, len(cs.Transitions))
	tBehaviors := make([]string, len(cs.Transitions))
	tShorts := make([]string, len(cs.Transitions))
	for i, tr := range cs.Transitions {
		tProps[i] = defaultKeyword(tr.Property, "all")
		tDurs[i] = formatCSSFloatSeconds(tr.Duration)
		tTimings[i] = tr.Timing.String()
		tDelays[i] = formatCSSFloatSeconds(tr.Delay)
		if tr.AllowDiscrete {
			tBehaviors[i] = "allow-discrete"
		} else {
			tBehaviors[i] = "normal"
		}
		tShorts[i] = tProps[i] + " " + tDurs[i] + " " + tTimings[i] + " " + tDelays[i]
	}
	put("transition-property", strings.Join(tProps, ", "))
	put("transition-duration", strings.Join(tDurs, ", "))
	put("transition-timing-function", strings.Join(tTimings, ", "))
	put("transition-delay", strings.Join(tDelays, ", "))
	put("transition-behavior", strings.Join(tBehaviors, ", "))
	put("transition", strings.Join(tShorts, ", "))
}
