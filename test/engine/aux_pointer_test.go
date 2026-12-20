package engine_test

import (
	"strings"
	"testing"
)

func installAuxRecorder(t *testing.T, s interface {
	EvaluateJS(string) (string, error)
}, id string) {
	t.Helper()
	if _, err := s.EvaluateJS(`(function(){
		window.evts = [];
		var el = document.getElementById('` + id + `');
		['pointerdown','mousedown','contextmenu','pointerup','mouseup','auxclick','click','focus'].forEach(function(typ){
			el.addEventListener(typ, function(e){
				var iface = e instanceof PointerEvent ? 'P' : 'M';
				window.evts.push(typ + ':' + iface + ':' + e.button + ':' + e.buttons + ':' + e.detail + ':' + e.isTrusted);
			});
		});
	})()`); err != nil {
		t.Fatalf("install listeners: %v", err)
	}
}

func auxEvents(t *testing.T, s interface {
	EvaluateJS(string) (string, error)
}) string {
	t.Helper()
	got, err := s.EvaluateJS(`window.evts.join(",")`)
	if err != nil {
		t.Fatalf("read events: %v", err)
	}
	return got
}

func TestRightPressReleaseSequence(t *testing.T) {
	s, _ := newJSSession(t, `<html><body style="margin:0">
		<div id="target" style="position:absolute;left:10px;top:10px;width:120px;height:60px;background:#eee">x</div>
	</body></html>`)
	installAuxRecorder(t, s, "target")
	x, y := clickPoint(t, s, "target")
	if prevented := s.RightPressAt(x, y); prevented {
		t.Fatal("unprevented contextmenu reported prevented")
	}
	gotDown := auxEvents(t, s)
	wantDown := "pointerdown:P:2:2:0:true,mousedown:M:2:2:1:true,contextmenu:P:2:2:0:true"
	if gotDown != wantDown {
		t.Fatalf("right press events = %q, want %q", gotDown, wantDown)
	}
	if !s.RightReleaseAt(x, y) {
		t.Fatal("right release reported no pending press")
	}
	got := auxEvents(t, s)
	want := wantDown + ",pointerup:P:2:0:0:true,mouseup:M:2:0:1:true,auxclick:P:2:0:1:true"
	if got != want {
		t.Fatalf("right sequence = %q, want %q", got, want)
	}
	if strings.Contains(got, ",click:") {
		t.Fatalf("right sequence contained click: %q", got)
	}
	if s.RightReleaseAt(x, y) {
		t.Fatal("second right release reported a pending press")
	}
}

func TestRightContextMenuPreventDefaultIsReported(t *testing.T) {
	s, _ := newJSSession(t, `<html><body style="margin:0">
		<div id="plain" style="position:absolute;left:10px;top:10px;width:100px;height:40px">p</div>
		<div id="quiet" style="position:absolute;left:10px;top:60px;width:100px;height:40px">q</div>
	</body></html>`)
	if _, err := s.EvaluateJS(`document.getElementById('quiet').addEventListener('contextmenu', function(e){ e.preventDefault(); })`); err != nil {
		t.Fatalf("install listener: %v", err)
	}
	px, py := clickPoint(t, s, "plain")
	if prevented := s.RightPressAt(px, py); prevented {
		t.Fatal("plain div contextmenu reported prevented")
	}
	s.RightReleaseAt(px, py)
	qx, qy := clickPoint(t, s, "quiet")
	if prevented := s.RightPressAt(qx, qy); !prevented {
		t.Fatal("preventDefault contextmenu not reported prevented")
	}
	s.RightReleaseAt(qx, qy)
}

func TestRightPressFocusesInputBeforeContextmenu(t *testing.T) {
	s, _ := newJSSession(t, `<html><body style="margin:0">
		<input id="box" type="text" value="hello" style="position:absolute;left:10px;top:10px;width:120px;height:24px">
	</body></html>`)
	installAuxRecorder(t, s, "box")
	x, y := clickPoint(t, s, "box")
	s.RightPressAt(x, y)
	got := auxEvents(t, s)
	want := "pointerdown:P:2:2:0:true,mousedown:M:2:2:1:true,focus:M:undefined:undefined:undefined:true,contextmenu:P:2:2:0:true"
	if got != want {
		t.Fatalf("right press on input = %q, want %q", got, want)
	}
	active, err := s.EvaluateJS(`String((document.activeElement && document.activeElement.id) || '')`)
	if err != nil {
		t.Fatalf("read activeElement: %v", err)
	}
	if active != "box" {
		t.Fatalf("activeElement = %q, want box after right press", active)
	}
	if !s.PressFocusChanged() {
		t.Fatal("right press that focused did not report press focus change")
	}
	s.RightReleaseAt(x, y)
}

func TestRightMousedownPreventDefaultSuppressesFocusButNotContextmenu(t *testing.T) {
	s, _ := newJSSession(t, `<html><body style="margin:0">
		<input id="box" type="text" value="hello" style="position:absolute;left:10px;top:10px;width:120px;height:24px">
	</body></html>`)
	installAuxRecorder(t, s, "box")
	if _, err := s.EvaluateJS(`document.getElementById('box').addEventListener('mousedown', function(e){ e.preventDefault(); })`); err != nil {
		t.Fatalf("install listener: %v", err)
	}
	x, y := clickPoint(t, s, "box")
	if prevented := s.RightPressAt(x, y); prevented {
		t.Fatal("contextmenu reported prevented by mousedown handler")
	}
	got := auxEvents(t, s)
	want := "pointerdown:P:2:2:0:true,mousedown:M:2:2:1:true,contextmenu:P:2:2:0:true"
	if got != want {
		t.Fatalf("right press sequences = %q, want %q", got, want)
	}
	active, err := s.EvaluateJS(`String((document.activeElement && document.activeElement.id) || '')`)
	if err != nil {
		t.Fatalf("read activeElement: %v", err)
	}
	if active != "" {
		t.Fatalf("activeElement = %q, want none after mousedown preventDefault", active)
	}
	s.RightReleaseAt(x, y)
}

func TestMiddlePressReleaseSequence(t *testing.T) {
	s, _ := newJSSession(t, `<html><body style="margin:0">
		<div id="target" style="position:absolute;left:10px;top:10px;width:120px;height:60px;background:#eee">x</div>
	</body></html>`)
	installAuxRecorder(t, s, "target")
	x, y := clickPoint(t, s, "target")
	if !s.MiddlePressAt(x, y) {
		t.Fatal("middle press reported no dispatch")
	}
	gotDown := auxEvents(t, s)
	wantDown := "pointerdown:P:1:4:0:true,mousedown:M:1:4:1:true"
	if gotDown != wantDown {
		t.Fatalf("middle press events = %q, want %q", gotDown, wantDown)
	}
	prevented, completed := s.MiddleReleaseAt(x, y)
	if !completed {
		t.Fatal("middle release reported no pending press")
	}
	if prevented {
		t.Fatal("unprevented auxclick reported prevented")
	}
	got := auxEvents(t, s)
	want := wantDown + ",pointerup:P:1:0:0:true,mouseup:M:1:0:1:true,auxclick:P:1:0:1:true"
	if got != want {
		t.Fatalf("middle sequence = %q, want %q", got, want)
	}
	if strings.Contains(got, ",click:") || strings.Contains(got, "contextmenu") {
		t.Fatalf("middle sequence contained click or contextmenu: %q", got)
	}
	if _, completed := s.MiddleReleaseAt(x, y); completed {
		t.Fatal("second middle release reported a pending press")
	}
}

func TestMiddlePressFocusesInputAndAuxclickPreventDefaultIsReported(t *testing.T) {
	s, _ := newJSSession(t, `<html><body style="margin:0">
		<input id="box" type="text" value="hello" style="position:absolute;left:10px;top:10px;width:120px;height:24px">
		<div id="quiet" style="position:absolute;left:10px;top:50px;width:100px;height:40px">q</div>
	</body></html>`)
	installAuxRecorder(t, s, "box")
	if _, err := s.EvaluateJS(`document.getElementById('quiet').addEventListener('auxclick', function(e){ e.preventDefault(); })`); err != nil {
		t.Fatalf("install listener: %v", err)
	}
	x, y := clickPoint(t, s, "box")
	s.MiddlePressAt(x, y)
	got := auxEvents(t, s)
	want := "pointerdown:P:1:4:0:true,mousedown:M:1:4:1:true,focus:M:undefined:undefined:undefined:true"
	if got != want {
		t.Fatalf("middle press on input = %q, want %q", got, want)
	}
	prevented, completed := s.MiddleReleaseAt(x, y)
	if !completed || prevented {
		t.Fatalf("middle release on input = prevented %v completed %v, want false true", prevented, completed)
	}
	qx, qy := clickPoint(t, s, "quiet")
	s.MiddlePressAt(qx, qy)
	prevented, completed = s.MiddleReleaseAt(qx, qy)
	if !completed || !prevented {
		t.Fatalf("middle release on quiet = prevented %v completed %v, want true true", prevented, completed)
	}
}

func TestAuxPressOnDisabledControlSkipsMouseEvents(t *testing.T) {
	s, _ := newJSSession(t, `<html><body style="margin:0">
		<button id="btn" disabled style="position:absolute;left:10px;top:10px;width:120px;height:40px">no</button>
	</body></html>`)
	installAuxRecorder(t, s, "btn")
	x, y := clickPoint(t, s, "btn")
	s.RightPressAt(x, y)
	s.RightReleaseAt(x, y)
	gotRight := auxEvents(t, s)
	wantRight := "pointerdown:P:2:2:0:true,contextmenu:P:2:2:0:true,pointerup:P:2:0:0:true,auxclick:P:2:0:1:true"
	if gotRight != wantRight {
		t.Fatalf("right on disabled = %q, want %q", gotRight, wantRight)
	}
	if _, err := s.EvaluateJS(`window.evts = []`); err != nil {
		t.Fatalf("clear events: %v", err)
	}
	s.MiddlePressAt(x, y)
	s.MiddleReleaseAt(x, y)
	gotMiddle := auxEvents(t, s)
	wantMiddle := "pointerdown:P:1:4:0:true,pointerup:P:1:0:0:true,auxclick:P:1:0:1:true"
	if gotMiddle != wantMiddle {
		t.Fatalf("middle on disabled = %q, want %q", gotMiddle, wantMiddle)
	}
}

func TestAuxPressRetargetsReleaseWithPointerCapture(t *testing.T) {
	s, _ := newJSSession(t, `<html><body style="margin:0">
		<div id="cap" style="position:absolute;left:10px;top:10px;width:100px;height:40px">c</div>
		<div id="far" style="position:absolute;left:200px;top:10px;width:100px;height:40px">f</div>
	</body></html>`)
	if _, err := s.EvaluateJS(`(function(){
		window.evts = [];
		var capEl = document.getElementById('cap');
		capEl.addEventListener('pointerdown', function(e){ capEl.setPointerCapture(e.pointerId); });
		['pointerdown','mousedown','contextmenu','pointerup','mouseup','auxclick'].forEach(function(typ){
			capEl.addEventListener(typ, function(e){ window.evts.push(typ + ':cap'); });
			document.getElementById('far').addEventListener(typ, function(e){ window.evts.push(typ + ':far'); });
		});
	})()`); err != nil {
		t.Fatalf("install listeners: %v", err)
	}
	x, _ := clickPoint(t, s, "cap")
	_, fy := clickPoint(t, s, "far")
	s.RightPressAt(x, fy)
	s.RightReleaseAt(250, fy)
	got := auxEvents(t, s)
	want := "pointerdown:cap,mousedown:cap,contextmenu:cap,pointerup:cap,mouseup:cap,auxclick:cap"
	if got != want {
		t.Fatalf("capture right sequence = %q, want %q", got, want)
	}
}
