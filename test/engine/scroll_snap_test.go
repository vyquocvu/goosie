package engine_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

const scrollSnapStartPage = `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="overflow-y:auto;width:100px;height:100px;scroll-snap-type:y mandatory">
<div style="height:100px;scroll-snap-align:start"></div>
<div style="height:100px;scroll-snap-align:start"></div>
<div style="height:100px;scroll-snap-align:start"></div>
</div>
</body></html>`

func snapOffset(t *testing.T, s *engine.Session, expr string) string {
	t.Helper()
	return scrollReport(t, s, expr)
}

func TestScrollSnapComputedValues(t *testing.T) {
	s := scrollSession(t, scrollSnapStartPage)
	got := scrollReport(t, s, `
		var box = document.getElementById('box');
		var cs = getComputedStyle(box);
		var childCS = getComputedStyle(box.firstElementChild);
		cs.scrollSnapType + '|' + cs.getPropertyValue('scroll-snap-type') + '|' +
			childCS.scrollSnapAlign + '|' + cs.scrollPaddingTop;
	`)
	if want := "y mandatory|y mandatory|start|0px"; got != want {
		t.Errorf("snap computed values = %q, want %q", got, want)
	}
}

func TestMandatorySnapToNearestStartAfterScrollStops(t *testing.T) {
	s := scrollSession(t, scrollSnapStartPage)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `document.getElementById('box').scrollTop = 130;`)
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollTop)`); got != "130" {
		t.Fatalf("offset while the turn is open = %q, want 130", got)
	}
	if got, want := turnLog(t, s), "box:scroll"; got != want {
		t.Fatalf("log while the turn is open = %q, want %q", got, want)
	}
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollTop)`); got != "100" {
		t.Fatalf("offset after the turn closed = %q, want 100", got)
	}
	want := "box:scroll|box:scroll|box:scrollend:bubbles=false:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Fatalf("log after the turn closed = %q, want %q", got, want)
	}
	s.PumpJS(800)
	if got := turnLog(t, s); got != want {
		t.Errorf("log after another quiet frame = %q, want %q", got, want)
	}
}

func TestMandatorySnapToNearestCenterAfterScrollStops(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="overflow-y:auto;width:100px;height:100px;scroll-snap-type:y mandatory">
<div style="height:100px;scroll-snap-align:start"></div>
<div style="height:50px;margin-top:50px;scroll-snap-align:center"></div>
<div style="height:100px;scroll-snap-align:start"></div>
</div>
</body></html>`)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `document.getElementById('box').scrollTop = 140;`)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollTop)`); got != "125" {
		t.Errorf("offset after snapping to the center child = %q, want 125", got)
	}
	want := "box:scroll|box:scroll|box:scrollend:bubbles=false:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Errorf("log after snapping to center = %q, want %q", got, want)
	}
}

func TestNoSnapWhileScrollTurnStaysOpen(t *testing.T) {
	s := scrollSession(t, scrollSnapStartPage)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `document.getElementById('box').scrollTop = 130;`)
	s.PumpJS(800)
	scrollWrite(t, s, `document.getElementById('box').scrollTop = 170;`)
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollTop)`); got != "170" {
		t.Fatalf("offset while scrolling continued = %q, want 170", got)
	}
	if got, want := turnLog(t, s), "box:scroll|box:scroll"; got != want {
		t.Fatalf("log while scrolling continued = %q, want %q", got, want)
	}
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollTop)`); got != "200" {
		t.Fatalf("offset after the turn closed = %q, want 200", got)
	}
	want := "box:scroll|box:scroll|box:scroll|box:scrollend:bubbles=false:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Errorf("log after the turn closed = %q, want %q", got, want)
	}
}

func TestMandatorySnapIgnoresAlignNoneChildren(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="overflow-y:auto;width:100px;height:100px;scroll-snap-type:y mandatory">
<div style="height:100px"></div>
<div style="height:100px;scroll-snap-align:start"></div>
<div style="height:100px"></div>
</div>
</body></html>`)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `document.getElementById('box').scrollTop = 40;`)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollTop)`); got != "100" {
		t.Errorf("offset after ignoring the align none child = %q, want 100", got)
	}
	want := "box:scroll|box:scroll|box:scrollend:bubbles=false:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Errorf("log after ignoring the align none child = %q, want %q", got, want)
	}
}

func TestNoSnapWithoutMandatorySnapType(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="overflow-y:auto;width:100px;height:100px">
<div style="height:300px;scroll-snap-align:start"></div>
</div>
</body></html>`)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `document.getElementById('box').scrollTop = 130;`)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollTop)`); got != "130" {
		t.Errorf("offset without a snap type = %q, want 130", got)
	}
	want := "box:scroll|box:scrollend:bubbles=false:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Errorf("log without a snap type = %q, want %q", got, want)
	}
}

func TestNoSnapOnElementThatIsNotAScroller(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="width:100px;height:100px;scroll-snap-type:y mandatory">
<div style="height:100px;scroll-snap-align:start"></div>
<div style="height:100px;scroll-snap-align:start"></div>
</div>
</body></html>`)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `document.getElementById('box').scrollTop = 50;`)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollTop) + ':' + window.__turnLog.length`); got != "0:0" {
		t.Errorf("offset and events on a non scroller = %q, want 0:0", got)
	}
}

func TestMandatorySnapOnDocumentScroller(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html style="scroll-snap-type:y mandatory"><head></head><body style="margin:0">
<div style="height:300px;scroll-snap-align:start"></div>
<div style="height:300px;scroll-snap-align:start"></div>
<div style="height:300px;scroll-snap-align:start"></div>
<div style="height:300px;scroll-snap-align:start"></div>
</body></html>`)
	if _, err := s.EvaluateJS(`
		window.__turnLog = [];
		document.addEventListener('scroll', function () { window.__turnLog.push('document:scroll'); });
		document.addEventListener('scrollend', function (event) {
			window.__turnLog.push('document:scrollend:bubbles=' + event.bubbles + ':cancelable=' + event.cancelable);
		});
	`); err != nil {
		t.Fatal(err)
	}
	scrollWrite(t, s, `document.documentElement.scrollTop = 350;`)
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(window.scrollY)`); got != "350" {
		t.Fatalf("document offset while the turn is open = %q, want 350", got)
	}
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(window.scrollY)`); got != "300" {
		t.Fatalf("document offset after snapping = %q, want 300", got)
	}
	want := "document:scroll|document:scroll|document:scrollend:bubbles=true:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Errorf("document log after snapping = %q, want %q", got, want)
	}
}

func TestMandatorySnapToFractionalOffsetFiresScrollEndOnce(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="position:relative;width:500px;height:500px;overflow-x:auto;overflow-y:hidden;scroll-snap-type:x mandatory">
<div style="position:absolute;left:0px;top:0px;width:400px;height:500px;scroll-snap-align:start"></div>
<div style="position:absolute;left:700.5px;top:0px;width:400px;height:300px;scroll-snap-align:start"></div>
<div style="position:absolute;left:1400px;top:0px;width:400px;height:100px;scroll-snap-align:start"></div>
</div>
</body></html>`)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `document.getElementById('box').scrollTo({left: 900.5});`)
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollLeft)`); got != "900.5" {
		t.Fatalf("offset while the turn is open = %q, want 900.5", got)
	}
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollLeft)`); got != "700.5" {
		t.Fatalf("offset after snapping to the fractional point = %q, want 700.5", got)
	}
	want := "box:scroll|box:scroll|box:scrollend:bubbles=false:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Fatalf("log after the fractional snap = %q, want %q", got, want)
	}
	scrollWrite(t, s, `document.getElementById('box').scrollTo({left: 0});`)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollLeft)`); got != "0" {
		t.Fatalf("offset after scrolling back to the snap point = %q, want 0", got)
	}
	want += "|box:scroll|box:scrollend:bubbles=false:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Errorf("log after scrolling back = %q, want %q", got, want)
	}
}
