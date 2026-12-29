package engine_test

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/engine"
)

func TestAnimationControllerRunsTwoAnimationsOnOneNode(t *testing.T) {
	var ac engine.AnimationController
	start := time.Now()
	ac.Add(dom.NodeID(1), "size", simpleKeyframes("width", "100px", "200px"), time.Second, 0, css.TimingLinear, 1, engine.AnimNormal, engine.FillForwards, start)
	ac.Add(dom.NodeID(1), "tint", simpleKeyframes("background-color", "#000000", "#ffffff"), time.Second, 0, css.TimingLinear, 1, engine.AnimNormal, engine.FillForwards, start)

	ac.Update(start.Add(500 * time.Millisecond))
	values := ac.ValuesFor(dom.NodeID(1))
	if got := values["width"]; got != "150px" {
		t.Errorf("width = %q, want 150px", got)
	}
	if got := values["background-color"]; got != "rgb(128, 128, 128)" {
		t.Errorf("background-color = %q, want rgb(128, 128, 128)", got)
	}
}

func TestAnimationControllerLaterAnimationWinsSameProperty(t *testing.T) {
	var ac engine.AnimationController
	start := time.Now()
	ac.Add(dom.NodeID(1), "first", simpleKeyframes("opacity", "0", "1"), time.Second, 0, css.TimingLinear, 1, engine.AnimNormal, engine.FillForwards, start)
	ac.Add(dom.NodeID(1), "second", simpleKeyframes("opacity", "0.2", "0.6"), time.Second, 0, css.TimingLinear, 1, engine.AnimNormal, engine.FillForwards, start)

	ac.Update(start.Add(500 * time.Millisecond))
	values := ac.ValuesFor(dom.NodeID(1))
	if got := values["opacity"]; got != "0.4" {
		t.Errorf("opacity = %q, want 0.4 from the later animation", got)
	}
}

func TestSessionStartsEveryAnimationInList(t *testing.T) {
	sess, err := engine.NewSession(`<html><head>
<style>
@keyframes size { from { width: 100px } to { width: 200px } }
@keyframes tint { from { background-color: #ffffff } to { background-color: #000000 } }
div { animation: size 2s linear -2s 1 forwards, tint 2s linear -2s 1 forwards }
</style>
</head><body>
<div id="box">x</div>
</body></html>`, nil, 800)
	if err != nil {
		t.Fatal(err)
	}
	el := sess.Doc.ElementByID("box")
	if el == nil {
		t.Fatal("div#box not found")
	}
	cs := sess.Styles[el.ID]
	if cs == nil {
		t.Fatal("div#box has no computed style")
	}
	if got := cs.AnimationList().Count(); got != 2 {
		t.Fatalf("Animations.Count() = %d, want 2", got)
	}
	if sess.Animations == nil {
		t.Fatal("Animations controller is nil")
	}
	sess.TickAnimations(time.Now().Add(100 * time.Millisecond))
	values := sess.Animations.ValuesFor(el.ID)
	if got := values["width"]; got != "200px" {
		t.Errorf("width = %q, want 200px", got)
	}
	if got := values["background-color"]; got != "#000000" {
		t.Errorf("background-color = %q, want #000000", got)
	}
}

func TestAnimationNameListOverridesShorthandName(t *testing.T) {
	sess, err := engine.NewSession(`<html><head>
<style>
@keyframes a { from { opacity: 0 } to { opacity: 1 } }
@keyframes b { from { width: 10px } to { width: 20px } }
div { animation: a 1s linear; animation-name: a, b; }
</style>
</head><body>
<div id="box">x</div>
</body></html>`, nil, 800)
	if err != nil {
		t.Fatal(err)
	}
	el := sess.Doc.ElementByID("box")
	if el == nil {
		t.Fatal("div#box not found")
	}
	cs := sess.Styles[el.ID]
	if cs == nil {
		t.Fatal("div#box has no computed style")
	}
	if got := cs.AnimationList().Count(); got != 2 {
		t.Fatalf("Animations.Count() = %d, want 2", got)
	}
	if got := cs.AnimationList().At(0).Name; got != "a" {
		t.Errorf("At(0).Name = %q, want a", got)
	}
	if got := cs.AnimationList().At(1).Name; got != "b" {
		t.Errorf("At(1).Name = %q, want b", got)
	}
	if got := cs.AnimationList().At(1).Duration; got != time.Second {
		t.Errorf("At(1).Duration = %v, want the shorthand's 1s repeated", got)
	}
}
