package engine_test

import (
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

const touchScrollPage = `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="overflow:scroll;width:100px;height:100px"><div style="width:200px;height:1000px"></div></div>
</body></html>`

func watchTouchScroll(t *testing.T, s *engine.Session) {
	t.Helper()
	if _, err := s.EvaluateJS(`
		window.__touchLog = [];
		var box = document.getElementById('box');
		for (const type of ['touchstart', 'touchmove', 'touchend']) {
			box.addEventListener(type, function (event) {
				var touch = event.changedTouches.item(0);
				window.__touchLog.push(type + ':' + touch.clientX + ',' + touch.clientY + ':touches=' + event.touches.length);
			});
		}
	`); err != nil {
		t.Fatal(err)
	}
}

func TestTouchDragScrollsScrollerWithOneScrollEndAfterRelease(t *testing.T) {
	s := scrollSession(t, touchScrollPage)
	watchScrollEndTurns(t, s)
	watchTouchScroll(t, s)
	s.TestDriverTouchAction("finger", "down", 50, 50)
	s.TestDriverTouchAction("finger", "move", 50, 30)
	s.TestDriverTouchAction("finger", "move", 30, 10)
	if got := scrollReport(t, s, `[box.scrollTop, box.scrollLeft].join(',')`); got != "40,20" {
		t.Fatalf("offsets during the drag = %q, want 40,20", got)
	}
	s.PumpJS(800)
	if got, want := turnLog(t, s), "box:scroll"; got != want {
		t.Fatalf("log after the first drag frame = %q, want %q", got, want)
	}
	s.PumpJS(800)
	if got, want := turnLog(t, s), "box:scroll"; got != want {
		t.Fatalf("log while the finger is still down = %q, want %q", got, want)
	}
	s.TestDriverTouchAction("finger", "move", 30, 10)
	s.TestDriverTouchAction("finger", "up", 30, 10)
	s.PumpJS(800)
	want := "box:scroll|box:scrollend:bubbles=false:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Fatalf("log after release = %q, want %q", got, want)
	}
	if got := scrollReport(t, s, `[box.scrollTop, box.scrollLeft].join(',')`); got != "40,20" {
		t.Fatalf("offsets after release = %q, want 40,20", got)
	}
	s.PumpJS(800)
	if got := turnLog(t, s); got != want {
		t.Errorf("log after another quiet frame = %q, want %q", got, want)
	}
	got := scrollReport(t, s, `window.__touchLog.join('|')`)
	wantTouch := "touchstart:50,50:touches=1|touchmove:50,30:touches=1|touchmove:30,10:touches=1|touchmove:30,10:touches=1|touchend:30,10:touches=0"
	if got != wantTouch {
		t.Errorf("touch log = %q, want %q", got, wantTouch)
	}
}

func TestTouchFlingDeceleratesToOneScrollEnd(t *testing.T) {
	s := scrollSession(t, touchScrollPage)
	watchScrollEndTurns(t, s)
	s.TestDriverTouchAction("finger", "down", 50, 90)
	s.TestDriverTouchAction("finger", "move", 50, 70)
	s.TestDriverTouchAction("finger", "move", 50, 50)
	s.TestDriverTouchAction("finger", "move", 50, 30)
	s.TestDriverTouchAction("finger", "up", 50, 30)
	if got := scrollOffsetValue(t, s, `String(box.scrollTop)`); got != 60 {
		t.Fatalf("offset at release = %v, want 60", got)
	}
	var offsets []float64
	for i := 0; i < 80; i++ {
		s.PumpJS(800)
		v := scrollOffsetValue(t, s, `String(box.scrollTop)`)
		offsets = append(offsets, v)
		if i > 0 && offsets[i] == offsets[i-1] && i > 5 {
			break
		}
	}
	if len(offsets) < 10 {
		t.Fatalf("fling frames = %d, want inertia over many frames (offsets %v)", len(offsets), offsets)
	}
	for i := 1; i < len(offsets); i++ {
		if offsets[i] < offsets[i-1] {
			t.Fatalf("fling offsets moved backwards: %v", offsets)
		}
	}
	increasing := 0
	var lastStep float64
	for i := 1; i < len(offsets); i++ {
		step := offsets[i] - offsets[i-1]
		if step > 0 {
			increasing++
			if lastStep > 0 && step >= lastStep {
				t.Fatalf("fling steps did not decelerate: %v", offsets)
			}
			lastStep = step
		}
	}
	if increasing < 10 {
		t.Fatalf("fling moved on %d frames, want sustained inertia (offsets %v)", increasing, offsets)
	}
	final := offsets[len(offsets)-1]
	if final <= 160 || final >= 300 {
		t.Fatalf("offset after the fling = %v, want between 160 and 300 (offsets %v)", final, offsets)
	}
	if got := strings.Count(turnLog(t, s), "box:scrollend"); got != 1 {
		t.Fatalf("scrollend count after the fling = %d, log = %q, want 1", got, turnLog(t, s))
	}
	s.PumpJS(800)
	if got := scrollOffsetValue(t, s, `String(box.scrollTop)`); got != final {
		t.Errorf("offset after the fling settled = %v, want %v", got, final)
	}
	if got := strings.Count(turnLog(t, s), "box:scrollend"); got != 1 {
		t.Errorf("scrollend count after another frame = %d, log = %q, want 1", got, turnLog(t, s))
	}
}

func TestTouchStartPreventDefaultStopsScroll(t *testing.T) {
	s := scrollSession(t, touchScrollPage)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `box.addEventListener('touchstart', function (event) { event.preventDefault(); }, {passive: false});`)
	s.TestDriverTouchAction("finger", "down", 50, 50)
	s.TestDriverTouchAction("finger", "move", 50, 10)
	s.TestDriverTouchAction("finger", "up", 50, 10)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := scrollReport(t, s, `String(box.scrollTop)`); got != "0" {
		t.Fatalf("offset after a prevented touchstart = %q, want 0", got)
	}
	if got := turnLog(t, s); got != "" {
		t.Errorf("log after a prevented touchstart = %q, want empty", got)
	}
}

func TestTouchMovePreventDefaultStopsThatMoveScroll(t *testing.T) {
	s := scrollSession(t, touchScrollPage)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `box.addEventListener('touchmove', function (event) { event.preventDefault(); }, {passive: false});`)
	s.TestDriverTouchAction("finger", "down", 50, 50)
	s.TestDriverTouchAction("finger", "move", 50, 10)
	s.TestDriverTouchAction("finger", "up", 50, 10)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := scrollReport(t, s, `String(box.scrollTop)`); got != "0" {
		t.Fatalf("offset after prevented touchmoves = %q, want 0", got)
	}
	if got := turnLog(t, s); got != "" {
		t.Errorf("log after prevented touchmoves = %q, want empty", got)
	}
}

func TestTouchActionNoneBlocksTouchScroll(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="overflow:scroll;width:100px;height:100px;touch-action:none"><div style="width:200px;height:1000px"></div></div>
</body></html>`)
	s.TestDriverTouchAction("finger", "down", 50, 50)
	s.TestDriverTouchAction("finger", "move", 50, 10)
	s.TestDriverTouchAction("finger", "up", 50, 10)
	if got := scrollReport(t, s, `String(box.scrollTop)`); got != "0" {
		t.Fatalf("offset under touch-action:none = %q, want 0", got)
	}
}
