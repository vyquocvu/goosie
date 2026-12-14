package main

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/platform/headless"
)

func TestPublishAccessibilityProjectsSelectedLayerBeforePlanIsConsumed(t *testing.T) {
	f := newNavTestPath(t)
	f.config.dpr = 1
	win := headless.New(headless.Config{Size: frame.Size{W: 256, H: 256}})
	t.Cleanup(func() { _ = win.Close() })
	f.window = win
	sess, err := engine.NewSession(`<!doctype html><body><div style="height:420px"></div><a id="target" href="/next">Next</a><div style="height:1400px"></div></body>`, nil, 256)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.Close)
	target, ok := findAXNode(sess.AccessibilityTree(), "target")
	if !ok {
		t.Fatal("missing source AX link")
	}
	tab := f.tabMgr.Active()
	tab.SetSession(sess)
	layer := frame.NewLayer(2, frame.Rect4(0, 0, 256, 1600), 0, nil)
	tab.SetLayer(layer)
	f.sched.SetPlan(frame.FramePlan{Serial: 2, Layers: []*frame.Layer{layer}})
	for _, tc := range []struct{ requested, want int32 }{{320, 320}, {2000, 1344}} {
		f.sched.SetViewport(frame.Viewport{Size: frame.Size{W: 256, H: 256}, Offset: frame.Point{Y: tc.requested}})
		if f.sched.Viewport().Offset.Y != 0 {
			t.Fatal("test scheduler consumed the new layer unexpectedly")
		}
		f.publishAccessibility()
		got, ok := findAXNode(win.AccessibilityTree(), "target")
		if !ok || got.Y0 != target.Y0-float32(tc.want) {
			t.Fatalf("AX target Y=%v, want %v (requested offset %d)", got.Y0, target.Y0-float32(tc.want), tc.requested)
		}
	}
}
