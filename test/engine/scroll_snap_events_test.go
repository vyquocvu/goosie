package engine_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

func watchSnapEvents(t *testing.T, s *engine.Session, target string) {
	t.Helper()
	if _, err := s.EvaluateJS(`
		window.__snapLog = [];
		function __snapTargetId(node) { return node ? (node.id || node.nodeName) : 'null'; }
		var __snapTarget = ` + target + `;
		__snapTarget.addEventListener('scrollsnapchanging', function (event) {
			window.__snapLog.push('changing:' + __snapTargetId(event.snapTargetBlock) + ':' +
				__snapTargetId(event.snapTargetInline) + ':bubbles=' + event.bubbles +
				':cancelable=' + event.cancelable + ':snapEvent=' + (event instanceof SnapEvent));
		});
		__snapTarget.addEventListener('scrollsnapchange', function (event) {
			window.__snapLog.push('change:' + __snapTargetId(event.snapTargetBlock) + ':' +
				__snapTargetId(event.snapTargetInline) + ':y=' + __snapTargetId(event.snapTargetY) +
				':x=' + __snapTargetId(event.snapTargetX) + ':bubbles=' + event.bubbles +
				':cancelable=' + event.cancelable + ':snapEvent=' + (event instanceof SnapEvent));
		});
		__snapTarget.addEventListener('scroll', function () { window.__snapLog.push('scroll'); });
		__snapTarget.addEventListener('scrollend', function () { window.__snapLog.push('scrollend'); });
	`); err != nil {
		t.Fatal(err)
	}
}

func snapEventLog(t *testing.T, s *engine.Session) string {
	t.Helper()
	return scrollReport(t, s, `window.__snapLog.join('|')`)
}

func clearSnapEventLog(t *testing.T, s *engine.Session) {
	t.Helper()
	scrollWrite(t, s, `window.__snapLog.length = 0;`)
}

const scrollSnapLoadPage = `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="overflow-y:auto;width:100px;height:100px;scroll-snap-type:y mandatory">
<div id="spacer" style="height:50px"></div>
<div id="p1" style="height:100px;scroll-snap-align:start"></div>
<div id="p2" style="height:100px;scroll-snap-align:start"></div>
</div>
</body></html>`

func TestMandatorySnapOnLoadMovesElementToNearestSnapPoint(t *testing.T) {
	s := scrollSession(t, scrollSnapLoadPage)
	watchSnapEvents(t, s, `document.getElementById('box')`)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollTop)`); got != "0" {
		t.Fatalf("offset before the first frame = %q, want 0", got)
	}
	s.PumpJS(800)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollTop)`); got != "50" {
		t.Fatalf("offset after load snap = %q, want 50", got)
	}
	if got, want := snapEventLog(t, s), "scroll|scrollend"; got != want {
		t.Fatalf("log after load snap = %q, want %q", got, want)
	}
}

func TestMandatorySnapOnLoadMovesDocumentToNearestSnapPoint(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html style="scroll-snap-type:y mandatory"><head></head><body style="margin:0">
<div style="height:50px"></div>
<div id="p1" style="height:300px;scroll-snap-align:start"></div>
<div id="p2" style="height:300px;scroll-snap-align:start"></div>
</body></html>`)
	watchSnapEvents(t, s, `document`)
	if got := snapOffset(t, s, `String(window.scrollY)`); got != "0" {
		t.Fatalf("document offset before the first frame = %q, want 0", got)
	}
	s.PumpJS(800)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(window.scrollY)`); got != "50" {
		t.Fatalf("document offset after load snap = %q, want 50", got)
	}
	if got, want := snapEventLog(t, s), "scroll|scrollend"; got != want {
		t.Fatalf("log after document load snap = %q, want %q", got, want)
	}
}

func TestNoLoadSnapWithoutMandatorySnapType(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="overflow-y:auto;width:100px;height:100px">
<div style="height:50px"></div>
<div style="height:100px;scroll-snap-align:start"></div>
<div style="height:100px;scroll-snap-align:start"></div>
</div>
</body></html>`)
	watchSnapEvents(t, s, `document.getElementById('box')`)
	s.PumpJS(800)
	s.PumpJS(800)
	s.PumpJS(800)
	got := snapOffset(t, s, `String(document.getElementById('box').scrollTop) + ':' + window.__snapLog.join('|')`)
	if want := "0:"; got != want {
		t.Fatalf("offset and log without a snap type = %q, want %q", got, want)
	}
}

func TestLoadSnapDoesNotRefireAfterLayoutChangeWithoutScroll(t *testing.T) {
	s := scrollSession(t, scrollSnapLoadPage)
	watchSnapEvents(t, s, `document.getElementById('box')`)
	s.PumpJS(800)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollTop)`); got != "50" {
		t.Fatalf("offset after load snap = %q, want 50", got)
	}
	clearSnapEventLog(t, s)
	scrollWrite(t, s, `document.getElementById('spacer').style.height = '80px';`)
	s.PumpJS(800)
	s.PumpJS(800)
	s.PumpJS(800)
	got := snapOffset(t, s, `String(document.getElementById('box').scrollTop) + ':' + window.__snapLog.join('|')`)
	if want := "50:"; got != want {
		t.Fatalf("offset and log after a layout change alone = %q, want %q", got, want)
	}
	scrollWrite(t, s, `document.getElementById('box').scrollTop = 85;`)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollTop)`); got != "80" {
		t.Fatalf("offset after scrolling once layout changed = %q, want 80", got)
	}
}

func TestScrollSnapChangeEventsFireInOrderAtTurnClose(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="overflow-y:auto;width:100px;height:100px;scroll-snap-type:y mandatory">
<div id="c1" style="height:100px;scroll-snap-align:start"></div>
<div id="c2" style="height:100px;scroll-snap-align:start"></div>
<div id="c3" style="height:100px;scroll-snap-align:start"></div>
</div>
</body></html>`)
	watchSnapEvents(t, s, `document.getElementById('box')`)
	got := scrollReport(t, s, `String(window.onscrollsnapchange !== undefined && window.onscrollsnapchanging !== undefined &&
		document.getElementById('box').onscrollsnapchange !== undefined &&
		document.onscrollsnapchange !== undefined)`)
	if got != "true" {
		t.Fatalf("snap event handler members supported = %q, want true", got)
	}
	got = scrollReport(t, s, `
		var out = [];
		try { new SnapEvent(); out.push('no-throw'); } catch (e) { out.push(e.name); }
		var ev = new SnapEvent('scrollsnapchange', { snapTargetBlock: document.getElementById('c1') });
		out.push(String(ev instanceof SnapEvent));
		out.push(ev.type);
		out.push(ev.snapTargetBlock ? ev.snapTargetBlock.id : 'null');
		out.push(String(ev.snapTargetInline));
		out.join('|');
	`)
	if want := "TypeError|true|scrollsnapchange|c1|null"; got != want {
		t.Fatalf("SnapEvent constructor = %q, want %q", got, want)
	}
	s.PumpJS(800)
	if got := snapEventLog(t, s); got != "" {
		t.Fatalf("log after the baseline frame = %q, want empty", got)
	}
	scrollWrite(t, s, `document.getElementById('box').scrollTop = 10;`)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollTop)`); got != "0" {
		t.Fatalf("offset after snapping back to the same target = %q, want 0", got)
	}
	if got, want := snapEventLog(t, s), "scroll|scroll|scrollend"; got != want {
		t.Fatalf("log when snapping back to the same target = %q, want %q", got, want)
	}
	clearSnapEventLog(t, s)
	scrollWrite(t, s, `document.getElementById('box').scrollTop = 130;`)
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollTop)`); got != "130" {
		t.Fatalf("offset while the turn is open = %q, want 130", got)
	}
	openLog := "changing:c2:null:bubbles=false:cancelable=false:snapEvent=true|scroll"
	if got := snapEventLog(t, s); got != openLog {
		t.Fatalf("log while the turn is open = %q, want %q", got, openLog)
	}
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollTop)`); got != "100" {
		t.Fatalf("offset after the turn closed = %q, want 100", got)
	}
	want := openLog + "|scroll|change:c2:null:y=c2:x=null:bubbles=false:cancelable=false:snapEvent=true|scrollend"
	if got := snapEventLog(t, s); got != want {
		t.Fatalf("log after the turn closed = %q, want %q", got, want)
	}
	s.PumpJS(800)
	if got := snapEventLog(t, s); got != want {
		t.Errorf("log after another quiet frame = %q, want %q", got, want)
	}
}

func TestScrollSnapChangeToNullOutsideProximityRange(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="overflow-y:auto;width:100px;height:100px;scroll-snap-type:y proximity">
<div id="c1" style="height:100px;scroll-snap-align:start"></div>
<div style="height:200px"></div>
</div>
</body></html>`)
	watchSnapEvents(t, s, `document.getElementById('box')`)
	s.PumpJS(800)
	scrollWrite(t, s, `document.getElementById('box').scrollTop = 50;`)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollTop)`); got != "50" {
		t.Fatalf("offset outside the proximity range = %q, want 50", got)
	}
	want := "changing:null:null:bubbles=false:cancelable=false:snapEvent=true|scroll|" +
		"change:null:null:y=null:x=null:bubbles=false:cancelable=false:snapEvent=true|scrollend"
	if got := snapEventLog(t, s); got != want {
		t.Fatalf("log after leaving the proximity range = %q, want %q", got, want)
	}
	clearSnapEventLog(t, s)
	scrollWrite(t, s, `document.getElementById('box').scrollTop = 20;`)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := snapOffset(t, s, `String(document.getElementById('box').scrollTop)`); got != "0" {
		t.Fatalf("offset after proximity snapping = %q, want 0", got)
	}
	want = "changing:c1:null:bubbles=false:cancelable=false:snapEvent=true|scroll|scroll|" +
		"change:c1:null:y=c1:x=null:bubbles=false:cancelable=false:snapEvent=true|scrollend"
	if got := snapEventLog(t, s); got != want {
		t.Fatalf("log after re-entering the proximity range = %q, want %q", got, want)
	}
}
