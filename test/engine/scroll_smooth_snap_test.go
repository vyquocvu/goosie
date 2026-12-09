package engine_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

const scrollSnapProximityPage = `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="overflow-y:auto;width:100px;height:100px;scroll-snap-type:y proximity">
<div style="height:100px;scroll-snap-align:start"></div>
<div style="height:100px;scroll-snap-align:start"></div>
<div style="height:100px;scroll-snap-align:start"></div>
</div>
</body></html>`

func scrollOffsetValue(t *testing.T, s *engine.Session, expr string) float64 {
	t.Helper()
	v, err := strconv.ParseFloat(scrollReport(t, s, expr), 64)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestSmoothElementScrollReachesTargetOverMultipleFrames(t *testing.T) {
	s := scrollSession(t, scrollEndPage)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `box.scrollTo({top: 100, left: 100, behavior: 'smooth'});`)
	if got := scrollOffsetValue(t, s, `String(box.scrollTop)`); got != 0 {
		t.Fatalf("offset immediately after smooth scrollTo = %v, want 0", got)
	}
	var offsets []float64
	for i := 0; i < 20; i++ {
		s.PumpJS(800)
		v := scrollOffsetValue(t, s, `String(box.scrollTop)`)
		offsets = append(offsets, v)
		if v == 100 {
			break
		}
	}
	if len(offsets) < 3 || len(offsets) > 10 {
		t.Fatalf("frames to reach the smooth target = %d, want between 3 and 10 (offsets %v)", len(offsets), offsets)
	}
	for i := 1; i < len(offsets); i++ {
		if offsets[i] <= offsets[i-1] {
			t.Fatalf("smooth offsets not strictly increasing: %v", offsets)
		}
	}
	if got := offsets[len(offsets)-1]; got != 100 {
		t.Fatalf("final smooth offset = %v, want 100", got)
	}
	if got := turnLog(t, s); strings.Contains(got, "scrollend") {
		t.Fatalf("log before the quiet frame = %q, want scroll events only", got)
	}
	s.PumpJS(800)
	want := strings.Repeat("box:scroll|", len(offsets)) + "box:scrollend:bubbles=false:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Fatalf("log after the quiet frame = %q, want %q", got, want)
	}
	s.PumpJS(800)
	if got := turnLog(t, s); got != want {
		t.Errorf("log after another quiet frame = %q, want %q", got, want)
	}
}

func TestInstantScrollCancelsSmoothElementScroll(t *testing.T) {
	s := scrollSession(t, scrollEndPage)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `box.scrollTo({top: 100, left: 100, behavior: 'smooth'});`)
	s.PumpJS(800)
	s.PumpJS(800)
	mid := scrollOffsetValue(t, s, `String(box.scrollTop)`)
	if mid <= 0 || mid >= 100 {
		t.Fatalf("mid-animation offset = %v, want strictly between 0 and 100", mid)
	}
	scrollWrite(t, s, `box.scrollTo({top: 10, left: 10});`)
	if got := scrollOffsetValue(t, s, `String(box.scrollTop)`); got != 10 {
		t.Fatalf("offset after the instant scroll = %v, want 10", got)
	}
	for i := 0; i < 12; i++ {
		s.PumpJS(800)
	}
	if got := scrollOffsetValue(t, s, `String(box.scrollTop)`); got != 10 {
		t.Fatalf("offset after the cancelled animation frames = %v, want 10", got)
	}
	log := turnLog(t, s)
	if got := strings.Count(log, "box:scrollend"); got != 1 {
		t.Fatalf("scrollend count after cancellation = %d, log = %q, want 1", got, log)
	}
	if !strings.HasSuffix(log, "box:scrollend:bubbles=false:cancelable=false") {
		t.Errorf("log after cancellation = %q, want a scrollend suffix", log)
	}
}

func TestWheelCancelsSmoothWindowScroll(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0"><div style="width:1200px;height:2000px"></div></body></html>`)
	if _, err := s.EvaluateJS(`
		window.__turnLog = [];
		document.addEventListener('scrollend', function () { window.__turnLog.push('document:scrollend'); });
	`); err != nil {
		t.Fatal(err)
	}
	scrollWrite(t, s, `window.scrollTo({top: 600, behavior: 'smooth'});`)
	s.PumpJS(800)
	s.PumpJS(800)
	mid := scrollOffsetValue(t, s, `String(window.scrollY)`)
	if mid <= 0 || mid >= 600 {
		t.Fatalf("mid-animation window offset = %v, want strictly between 0 and 600", mid)
	}
	s.TestDriverWheelAction(10, 10, 0, 250)
	afterWheel := scrollOffsetValue(t, s, `String(window.scrollY)`)
	if want := mid + 250; afterWheel != want {
		t.Fatalf("window offset after the wheel = %v, want %v", afterWheel, want)
	}
	for i := 0; i < 12; i++ {
		s.PumpJS(800)
	}
	if got := scrollOffsetValue(t, s, `String(window.scrollY)`); got != afterWheel {
		t.Fatalf("window offset after the cancelled animation frames = %v, want %v", got, afterWheel)
	}
	if got := strings.Count(turnLog(t, s), "document:scrollend"); got != 1 {
		t.Fatalf("document scrollend count after wheel cancellation = %d, log = %q, want 1", got, turnLog(t, s))
	}
}

func TestSmoothScrollToCurrentPositionFiresNoEvents(t *testing.T) {
	s := scrollSession(t, scrollEndPage)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `
		box.scrollTo({top: 0, left: 0, behavior: 'smooth'});
		window.scrollTo({top: 0, left: 0, behavior: 'smooth'});
	`)
	s.PumpJS(800)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := turnLog(t, s); got != "" {
		t.Fatalf("log for smooth scrolls to the current position = %q, want empty", got)
	}
	scrollWrite(t, s, `box.scrollTo({top: 40, left: 20});`)
	s.PumpJS(800)
	s.PumpJS(800)
	settled := turnLog(t, s)
	scrollWrite(t, s, `box.scrollTo({top: 40, left: 20, behavior: 'smooth'}); box.scrollBy({top: 0, left: 0, behavior: 'smooth'});`)
	s.PumpJS(800)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := turnLog(t, s); got != settled {
		t.Errorf("log after smooth scrolls to the settled position = %q, want %q", got, settled)
	}
	if got := scrollReport(t, s, `String(box.scrollTop) + ',' + String(box.scrollLeft)`); got != "40,20" {
		t.Errorf("offsets after smooth scrolls to the settled position = %q, want 40,20", got)
	}
}

func TestSmoothScrollByReachesTargetOverMultipleFrames(t *testing.T) {
	s := scrollSession(t, scrollEndPage)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `box.scrollTo({top: 20, left: 0});`)
	s.PumpJS(800)
	s.PumpJS(800)
	scrollWrite(t, s, `box.scrollBy({top: 80, left: 50, behavior: 'smooth'});`)
	if got := scrollOffsetValue(t, s, `String(box.scrollTop)`); got != 20 {
		t.Fatalf("offset immediately after smooth scrollBy = %v, want 20", got)
	}
	for i := 0; i < 20; i++ {
		s.PumpJS(800)
		if v := scrollOffsetValue(t, s, `String(box.scrollTop)`); v == 100 {
			break
		}
	}
	s.PumpJS(800)
	if got := scrollReport(t, s, `String(box.scrollTop) + ',' + String(box.scrollLeft)`); got != "100,50" {
		t.Fatalf("offsets after smooth scrollBy = %q, want 100,50", got)
	}
	if got := strings.Count(turnLog(t, s), "box:scrollend"); got != 2 {
		t.Fatalf("scrollend count after smooth scrollBy = %d, log = %q, want 2", got, turnLog(t, s))
	}
}

func TestSmoothScrollIntoViewReachesTarget(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<div style="width:1200px;height:1000px"></div>
<div id="target" style="width:100px;height:100px"></div>
<div style="width:1200px;height:1000px"></div>
</body></html>`)
	if _, err := s.EvaluateJS(`
		window.__turnLog = [];
		document.addEventListener('scrollend', function () { window.__turnLog.push('document:scrollend'); });
	`); err != nil {
		t.Fatal(err)
	}
	scrollWrite(t, s, `document.getElementById('target').scrollIntoView({block: 'start', inline: 'start', behavior: 'smooth'});`)
	if got := scrollOffsetValue(t, s, `String(window.scrollY)`); got != 0 {
		t.Fatalf("window offset immediately after smooth scrollIntoView = %v, want 0", got)
	}
	for i := 0; i < 30; i++ {
		s.PumpJS(800)
		if v := scrollOffsetValue(t, s, `String(window.scrollY)`); v == 1000 {
			break
		}
	}
	s.PumpJS(800)
	if got := scrollOffsetValue(t, s, `String(window.scrollY)`); got != 1000 {
		t.Fatalf("window offset after smooth scrollIntoView = %v, want 1000", got)
	}
	if got := turnLog(t, s); got != "document:scrollend" {
		t.Errorf("log after smooth scrollIntoView = %q, want one document scrollend", got)
	}
}

func TestSmoothScrollSnapsMandatoryAtTurnClose(t *testing.T) {
	s := scrollSession(t, scrollSnapStartPage)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `document.getElementById('box').scrollTo({top: 130, behavior: 'smooth'});`)
	for i := 0; i < 20; i++ {
		s.PumpJS(800)
		if v := scrollOffsetValue(t, s, `String(document.getElementById('box').scrollTop)`); v == 130 {
			break
		}
	}
	if got := turnLog(t, s); strings.Contains(got, "scrollend") {
		t.Fatalf("log before the quiet frame = %q, want no scrollend yet", got)
	}
	s.PumpJS(800)
	if got := scrollOffsetValue(t, s, `String(document.getElementById('box').scrollTop)`); got != 100 {
		t.Fatalf("offset after the mandatory snap at turn close = %v, want 100", got)
	}
	if got := strings.Count(turnLog(t, s), "box:scrollend"); got != 1 {
		t.Fatalf("scrollend count = %d, log = %q, want 1", got, turnLog(t, s))
	}
}

func TestProximitySnapWithinThreshold(t *testing.T) {
	s := scrollSession(t, scrollSnapProximityPage)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `document.getElementById('box').scrollTop = 125;`)
	s.PumpJS(800)
	if got := scrollOffsetValue(t, s, `String(document.getElementById('box').scrollTop)`); got != 125 {
		t.Fatalf("offset while the turn is open = %v, want 125", got)
	}
	s.PumpJS(800)
	if got := scrollOffsetValue(t, s, `String(document.getElementById('box').scrollTop)`); got != 100 {
		t.Fatalf("offset after proximity snapping = %v, want 100", got)
	}
	want := "box:scroll|box:scroll|box:scrollend:bubbles=false:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Fatalf("log after proximity snapping = %q, want %q", got, want)
	}
}

func TestProximitySnapOutsideThresholdKeepsOffset(t *testing.T) {
	s := scrollSession(t, scrollSnapProximityPage)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `document.getElementById('box').scrollTop = 150;`)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := scrollOffsetValue(t, s, `String(document.getElementById('box').scrollTop)`); got != 150 {
		t.Fatalf("offset outside the proximity threshold = %v, want 150", got)
	}
	want := "box:scroll|box:scrollend:bubbles=false:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Fatalf("log outside the proximity threshold = %q, want %q", got, want)
	}
	s.PumpJS(800)
	if got := turnLog(t, s); got != want {
		t.Errorf("log after another quiet frame = %q, want %q", got, want)
	}
}
