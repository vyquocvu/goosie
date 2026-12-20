package style_test

import "testing"

func TestAnimationPlayStateComputedStyle(t *testing.T) {
	const html = `<html><body><div class="box">x</div></body></html>`

	s := styleFor(t, html, `.box { animation: spin 2s linear paused }`, "div")
	if s.AnimationPlayState != "paused" {
		t.Errorf("shorthand AnimationPlayState = %q, want paused", s.AnimationPlayState)
	}
	if s.AnimationIterCount != 1 {
		t.Errorf("default AnimationIterCount = %d, want 1", s.AnimationIterCount)
	}

	s = styleFor(t, html, `.box { animation-play-state: paused }`, "div")
	if s.AnimationPlayState != "paused" {
		t.Errorf("longhand AnimationPlayState = %q, want paused", s.AnimationPlayState)
	}

	s = styleFor(t, html, `.box { animation: spin 2s linear }`, "div")
	if s.AnimationPlayState != "running" {
		t.Errorf("default AnimationPlayState = %q, want running", s.AnimationPlayState)
	}
}
