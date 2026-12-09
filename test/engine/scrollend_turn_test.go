package engine_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

const scrollEndPage = `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="overflow:scroll;width:100px;height:100px"><div style="width:200px;height:200px"></div></div>
<div style="width:1200px;height:2000px"></div>
</body></html>`

func watchScrollEndTurns(t *testing.T, s *engine.Session) {
	t.Helper()
	if _, err := s.EvaluateJS(`
		window.__turnLog = [];
		var box = document.getElementById('box');
		box.addEventListener('scroll', function () { window.__turnLog.push('box:scroll'); });
		box.addEventListener('scrollend', function (event) {
			window.__turnLog.push('box:scrollend:bubbles=' + event.bubbles + ':cancelable=' + event.cancelable);
		});
		document.addEventListener('scroll', function () { window.__turnLog.push('document:scroll'); });
		document.addEventListener('scrollend', function (event) {
			window.__turnLog.push('document:scrollend:bubbles=' + event.bubbles + ':cancelable=' + event.cancelable);
		});
	`); err != nil {
		t.Fatal(err)
	}
}

func turnLog(t *testing.T, s *engine.Session) string {
	t.Helper()
	return scrollReport(t, s, `window.__turnLog.join('|')`)
}

func TestScrollEndFiresOnceAfterDocumentScrollStops(t *testing.T) {
	s := scrollSession(t, scrollEndPage)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `document.documentElement.scrollTop = 300;`)
	if got := turnLog(t, s); got != "" {
		t.Fatalf("log before the frame = %q, want empty", got)
	}
	s.PumpJS(800)
	if got, want := turnLog(t, s), "document:scroll"; got != want {
		t.Fatalf("log after the first frame = %q, want %q", got, want)
	}
	s.PumpJS(800)
	want := "document:scroll|document:scrollend:bubbles=true:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Fatalf("log after the quiet frame = %q, want %q", got, want)
	}
	s.PumpJS(800)
	if got := turnLog(t, s); got != want {
		t.Errorf("log after another quiet frame = %q, want %q", got, want)
	}
}

func TestScrollEndMergesConsecutiveElementScrollsIntoOneTurn(t *testing.T) {
	s := scrollSession(t, scrollEndPage)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `box.scrollTo({top: 20, left: 10});`)
	s.PumpJS(800)
	scrollWrite(t, s, `box.scrollBy({top: 30, left: 5});`)
	s.PumpJS(800)
	if got, want := turnLog(t, s), "box:scroll|box:scroll"; got != want {
		t.Fatalf("log while still scrolling = %q, want %q", got, want)
	}
	s.PumpJS(800)
	want := "box:scroll|box:scroll|box:scrollend:bubbles=false:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Fatalf("log after scrolling stopped = %q, want %q", got, want)
	}
	s.PumpJS(800)
	if got := turnLog(t, s); got != want {
		t.Errorf("log after another quiet frame = %q, want %q", got, want)
	}
}

func TestScrollEndNotRefiredWhenOffsetUnchanged(t *testing.T) {
	s := scrollSession(t, scrollEndPage)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `box.scrollTo({top: 60, left: 40}); document.documentElement.scrollTop = 120;`)
	s.PumpJS(800)
	s.PumpJS(800)
	want := "box:scroll|document:scroll|box:scrollend:bubbles=false:cancelable=false|document:scrollend:bubbles=true:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Fatalf("log after the first turn = %q, want %q", got, want)
	}
	scrollWrite(t, s, `box.scrollTo({top: 60, left: 40}); box.scrollTop = 60; document.documentElement.scrollTop = 120;`)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := turnLog(t, s); got != want {
		t.Errorf("log after writes that changed nothing = %q, want %q", got, want)
	}
}

func TestScrollAwayAndBackWithinOneFrameCoalescesToOneTurn(t *testing.T) {
	s := scrollSession(t, scrollEndPage)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `
		box.scrollTop = 60;
		box.scrollTop = 0;
	`)
	s.PumpJS(800)
	if got, want := turnLog(t, s), "box:scroll"; got != want {
		t.Fatalf("log after the frame = %q, want %q", got, want)
	}
	s.PumpJS(800)
	want := "box:scroll|box:scrollend:bubbles=false:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Errorf("log after the quiet frame = %q, want %q", got, want)
	}
}

func TestScrollEndNotRefiredAtScrollExtentLimit(t *testing.T) {
	s := scrollSession(t, scrollEndPage)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `box.scrollTo({top: 1000, left: 1000});`)
	s.PumpJS(800)
	s.PumpJS(800)
	want := "box:scroll|box:scrollend:bubbles=false:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Fatalf("log at the extent limit = %q, want %q", got, want)
	}
	scrollWrite(t, s, `box.scrollBy({top: 50, left: 50}); box.scrollTo({top: 100, left: 100});`)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := turnLog(t, s); got != want {
		t.Errorf("log after clamped writes past the limit = %q, want %q", got, want)
	}
}

func TestElementAndDocumentScrollEndsStaySeparate(t *testing.T) {
	s := scrollSession(t, scrollEndPage)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `box.scrollTop = 45;`)
	s.PumpJS(800)
	s.PumpJS(800)
	want := "box:scroll|box:scrollend:bubbles=false:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Fatalf("log after the element scroll = %q, want %q", got, want)
	}
	scrollWrite(t, s, `window.scrollTo(0, 300);`)
	s.PumpJS(800)
	s.PumpJS(800)
	want += "|document:scroll|document:scrollend:bubbles=true:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Errorf("log after the document scroll = %q, want %q", got, want)
	}
}

func TestWheelScrollStartsOneDocumentTurn(t *testing.T) {
	s := scrollSession(t, scrollEndPage)
	watchScrollEndTurns(t, s)
	s.TestDriverWheelAction(150, 150, 0, 250)
	s.PumpJS(800)
	if got, want := turnLog(t, s), "document:scroll"; got != want {
		t.Fatalf("log after the wheel frame = %q, want %q", got, want)
	}
	s.PumpJS(800)
	want := "document:scroll|document:scrollend:bubbles=true:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Errorf("log after the quiet frame = %q, want %q", got, want)
	}
}

func TestScrollEndSuppressedWhenScrollerRemovedDuringScroll(t *testing.T) {
	s := scrollSession(t, scrollEndPage)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `
		var box = document.getElementById('box');
		box.addEventListener('scroll', function () { box.remove(); }, { once: true });
		box.scrollTop = 80;
	`)
	s.PumpJS(800)
	s.PumpJS(800)
	s.PumpJS(800)
	got := scrollReport(t, s, `String(document.getElementById('box') === null) + ':' + window.__turnLog.join('|')`)
	if want := "true:box:scroll"; got != want {
		t.Errorf("removed, log = %q, want %q", got, want)
	}
}

func TestScrollEndFiresAfterLayoutClampsElementOffset(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="overflow:auto;width:100px;height:100px"><div id="inner" style="width:200px;height:300px"></div></div>
</body></html>`)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `box.scrollTop = 100;`)
	s.PumpJS(800)
	s.PumpJS(800)
	want := "box:scroll|box:scrollend:bubbles=false:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Fatalf("log before the shrink = %q, want %q", got, want)
	}
	scrollWrite(t, s, `document.getElementById('inner').style.height = '0px';`)
	s.PumpJS(800)
	if got := scrollReport(t, s, `String(box.scrollTop)`); got != "0" {
		t.Fatalf("offset after the clamp frame = %q, want 0", got)
	}
	s.PumpJS(800)
	want = "box:scroll|box:scrollend:bubbles=false:cancelable=false|box:scroll|box:scrollend:bubbles=false:cancelable=false"
	if got := turnLog(t, s); got != want {
		t.Errorf("log after the clamp turn = %q, want %q", got, want)
	}
}
