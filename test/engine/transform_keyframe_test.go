package engine_test

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/engine"
)

func TestTransformKeyframesInterpolate(t *testing.T) {
	stops := []css.KeyframeStop{
		{Offset: 0, Declarations: map[string]string{"transform": "translate(0px, 0px) scale(1)"}},
		{Offset: 1, Declarations: map[string]string{"transform": "translate(100px, 40px) scale(2)"}},
	}
	var ac engine.AnimationController
	start := time.Now()
	ac.Add(dom.NodeID(1), "move", stops, time.Second, 0, css.TimingLinear, 1, engine.AnimNormal, engine.FillForwards, start)
	ac.Update(start.Add(500 * time.Millisecond))

	val, ok := ac.GetInterpolatedValue(dom.NodeID(1), "transform")
	if !ok {
		t.Fatal("GetInterpolatedValue(transform) = false, want true")
	}
	if want := "translate(50px, 20px) scale(1.5, 1.5)"; val != want {
		t.Errorf("transform = %q, want %q", val, want)
	}
}

func TestTransformKeyframesKeepRotateUnits(t *testing.T) {
	stops := []css.KeyframeStop{
		{Offset: 0, Declarations: map[string]string{"transform": "rotate(0deg)"}},
		{Offset: 1, Declarations: map[string]string{"transform": "rotate(180deg)"}},
	}
	var ac engine.AnimationController
	start := time.Now()
	ac.Add(dom.NodeID(1), "spin", stops, time.Second, 0, css.TimingLinear, 1, engine.AnimNormal, engine.FillForwards, start)
	ac.Update(start.Add(500 * time.Millisecond))

	val, ok := ac.GetInterpolatedValue(dom.NodeID(1), "transform")
	if !ok {
		t.Fatal("GetInterpolatedValue(transform) = false, want true")
	}
	funcs := css.ParseTransform(val)
	if len(funcs) != 1 || funcs[0].Name != "rotate" {
		t.Fatalf("ParseTransform(%q) = %v, want one rotate", val, funcs)
	}
	if got := funcs[0].Args[0]; got < 1.57 || got > 1.571 {
		t.Errorf("rotate angle = %v rad, want about pi/2", got)
	}
}
