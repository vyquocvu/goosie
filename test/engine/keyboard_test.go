package engine_test

import (
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/engine"
)

func TestKeyboard_EventKeyObservable(t *testing.T) {
	sess, rt := newJSSession(t, `<!DOCTYPE html>
<html><body>
<input id="a">
<script>
__keys = '';
document.getElementById('a').addEventListener('keydown', function(e){ __keys += 'd:'+e.key+','; });
document.getElementById('a').addEventListener('keyup', function(e){ __keys += 'u:'+e.key+','; });
</script>
</body></html>`)

	focusCenter(t, sess, "a")
	sess.PressKey("Tab", false, false, false, false)

	v, _ := rt.Global("__keys")
	want := "d:Tab,u:Tab,"
	if v.Str != want {
		t.Errorf("__keys = %q, want %q", v.Str, want)
	}
}

// qc:BR-140
func TestKeyboard_TabMovesFocusWithKeyOrder(t *testing.T) {
	sess, rt := newJSSession(t, `<!DOCTYPE html>
<html><body>
<input id="a"><input id="b">
<script>
__log = '';
function L(s){ if(__log) __log += ','; __log += s; }
['a','b'].forEach(function(id){ var el=document.getElementById(id);
  el.addEventListener('keydown',function(e){L(id+':keydown:'+e.key);});
  el.addEventListener('keyup',function(e){L(id+':keyup:'+e.key);});
  el.addEventListener('focus',function(){L(id+':focus');});
  el.addEventListener('blur',function(){L(id+':blur');});
});
</script>
</body></html>`)

	focusCenter(t, sess, "a")
	sess.PressKey("Tab", false, false, false, false)

	v, _ := rt.Global("__log")
	want := "a:focus,a:keydown:Tab,a:blur,b:focus,b:keyup:Tab"
	if v.Str != want {
		t.Errorf("__log = %q,\n want  %q", v.Str, want)
	}
}

func TestKeyboard_TabFromNothingFocusesFirst(t *testing.T) {
	sess, rt := newJSSession(t, `<!DOCTYPE html>
<html><body>
<input id="a"><input id="b">
<script>
__log = '';
function L(s){ if(__log) __log += ','; __log += s; }
['a','b'].forEach(function(id){ var el=document.getElementById(id);
  el.addEventListener('focus',function(){L(id+':focus');});
  el.addEventListener('blur',function(){L(id+':blur');});
});
</script>
</body></html>`)

	sess.PressKey("Tab", false, false, false, false)

	if f := sess.Focused(); f == nil || f.GetAttribute("id") != "a" {
		var id string
		if f != nil {
			id = f.GetAttribute("id")
		}
		t.Errorf("after Tab from nothing, focus = %q, want a", id)
	}
	v, _ := rt.Global("__log")
	if v.Str != "a:focus" {
		t.Errorf("__log = %q, want a:focus", v.Str)
	}
}

// qc:BR-140
func TestKeyboard_ShiftTabMovesBack(t *testing.T) {
	sess, rt := newJSSession(t, `<!DOCTYPE html>
<html><body>
<input id="a"><input id="b">
<script>
__log = '';
function L(s){ if(__log) __log += ','; __log += s; }
['a','b'].forEach(function(id){ var el=document.getElementById(id);
  el.addEventListener('keydown',function(e){L(id+':keydown:'+e.key);});
  el.addEventListener('keyup',function(e){L(id+':keyup:'+e.key);});
  el.addEventListener('focus',function(){L(id+':focus');});
  el.addEventListener('blur',function(){L(id+':blur');});
});
</script>
</body></html>`)

	focusCenter(t, sess, "b")
	sess.PressKey("Tab", true, false, false, false)

	v, _ := rt.Global("__log")
	want := "b:focus,b:keydown:Tab,b:blur,a:focus,a:keyup:Tab"
	if v.Str != want {
		t.Errorf("__log = %q,\n want  %q", v.Str, want)
	}
}

func TestKeyboard_PreventDefaultBlocksTab(t *testing.T) {
	sess, rt := newJSSession(t, `<!DOCTYPE html>
<html><body>
<input id="a"><input id="b">
<script>
__log = '';
function L(s){ if(__log) __log += ','; __log += s; }
var a = document.getElementById('a');
a.addEventListener('keydown',function(e){ L('a:keydown'); e.preventDefault(); });
a.addEventListener('keyup',function(e){ L('a:keyup:'+e.key); });
a.addEventListener('blur',function(){ L('a:blur'); });
document.getElementById('b').addEventListener('focus',function(){ L('b:focus'); });
</script>
</body></html>`)

	focusCenter(t, sess, "a")
	sess.PressKey("Tab", false, false, false, false)

	v, _ := rt.Global("__log")
	want := "a:keydown,a:keyup:Tab"
	if v.Str != want {
		t.Errorf("__log = %q, want %q", v.Str, want)
	}
	if f := sess.Focused(); f == nil || f.GetAttribute("id") != "a" {
		t.Error("focus should remain on a after prevented Tab")
	}
}

// qc:BR-140
func TestKeyboard_EnterActivates(t *testing.T) {
	sess, rt := newJSSession(t, `<!DOCTYPE html>
<html><body>
<input type="checkbox" id="cb">
<script>
__log = '';
function L(s){ if(__log) __log += ','; __log += s; }
var cb = document.getElementById('cb');
cb.addEventListener('keydown',function(e){ L('keydown:'+e.key); });
cb.addEventListener('keyup',function(e){ L('keyup:'+e.key); });
cb.addEventListener('change',function(){ L('change:'+ (cb.checked ? 'true':'false')); });
</script>
</body></html>`)

	focusCenter(t, sess, "cb")

	if !sess.PressKey("Enter", false, false, false, false) {
		t.Fatal("Enter activation default was not performed")
	}

	v, _ := rt.Global("__log")
	if !strings.Contains(v.Str, "keydown:Enter") || !strings.Contains(v.Str, "keyup:Enter") {
		t.Errorf("__log = %q, want keydown:Enter and keyup:Enter", v.Str)
	}
	if !strings.Contains(v.Str, "change:true") {
		t.Errorf("__log = %q, want change:true from Enter activation", v.Str)
	}
}

// qc:BR-182
func TestKeyboard_ActivationTracksActiveAndDispatchesClick(t *testing.T) {
	sess, _ := newJSSession(t, `<!DOCTYPE html><html><body>
<div id="parent"><button id="target">Activate</button></div>
</body></html>`)
	target := nodeByID(&sess.Doc.Node, "target")
	parent := nodeByID(&sess.Doc.Node, "parent")
	if target == nil || parent == nil {
		t.Fatal("activation nodes not found")
	}
	if !sess.FocusNode(target) {
		t.Fatal("could not focus target")
	}
	var downActive, clickActive, upActive bool
	clicks := 0
	dom.AddEventListener(target, "keydown", func(*dom.Event) {
		downActive = css.IsActive(target) && css.IsActive(parent)
	}, false)
	dom.AddEventListener(target, "click", func(*dom.Event) {
		clicks++
		clickActive = css.IsActive(target) && css.IsActive(parent)
	}, false)
	dom.AddEventListener(target, "keyup", func(*dom.Event) {
		upActive = css.IsActive(target) && css.IsActive(parent)
	}, false)

	sess.PressKey("Enter", false, false, false, false)
	if !downActive || !clickActive || !upActive {
		t.Fatalf(":active during key operation: keydown=%v click=%v keyup=%v", downActive, clickActive, upActive)
	}
	if clicks != 1 {
		t.Fatalf("click events = %d, want 1", clicks)
	}
	if css.IsActive(target) || css.IsActive(parent) {
		t.Fatal(":active remained after keyboard activation completed")
	}

	downActive, clickActive, upActive = false, false, false
	if !sess.PressKey(" ", false, false, false, false) {
		t.Fatal("Space activation default was not performed")
	}
	if !downActive || !clickActive || !upActive || clicks != 2 {
		t.Fatalf("Space activation: keydown=%v click=%v keyup=%v clicks=%d", downActive, clickActive, upActive, clicks)
	}
}

// qc:BR-182
func TestKeyboard_HeldEnterKeepsActiveUntilRelease(t *testing.T) {
	sess, _ := newJSSession(t, `<!DOCTYPE html><html><body>
<div id="parent"><button id="target">Activate</button></div>
</body></html>`)
	target := nodeByID(&sess.Doc.Node, "target")
	parent := nodeByID(&sess.Doc.Node, "parent")
	if target == nil || parent == nil || !sess.FocusNode(target) {
		t.Fatal("could not focus target")
	}
	var downActive, upActive, clickActive bool
	clicks := 0
	dom.AddEventListener(target, "keydown", func(*dom.Event) {
		downActive = css.IsActive(target) && css.IsActive(parent)
	}, false)
	dom.AddEventListener(target, "keyup", func(*dom.Event) {
		upActive = css.IsActive(target) && css.IsActive(parent)
	}, false)
	dom.AddEventListener(target, "click", func(*dom.Event) {
		clicks++
		clickActive = css.IsActive(target) && css.IsActive(parent)
	}, false)

	if sess.KeyDown("Enter", false, false, false, false) {
		t.Fatal("KeyDown reported an activation that must wait for release")
	}
	if !sess.HasHeldKey("Enter") {
		t.Fatal("KeyDown did not hold the Enter activation for release")
	}
	if !css.IsActive(target) || !css.IsActive(parent) {
		t.Fatal(":active is not held while Enter is down")
	}
	if clicks != 0 {
		t.Fatalf("click dispatched while Enter was still down")
	}
	if !sess.KeyUp("Enter", false, false, false, false) {
		t.Fatal("KeyUp did not activate the focused button")
	}
	if clicks != 1 {
		t.Fatalf("click events = %d, want 1 on release", clicks)
	}
	if !downActive || !upActive || !clickActive {
		t.Fatalf(":active during hold: keydown=%v keyup=%v click=%v", downActive, upActive, clickActive)
	}
	if css.IsActive(target) || css.IsActive(parent) {
		t.Fatal(":active remained after the held key was released")
	}
}

// qc:BR-182
func TestKeyboard_HeldSpaceKeepsActiveUntilRelease(t *testing.T) {
	sess, _ := newJSSession(t, `<!DOCTYPE html><html><body>
<button id="target">Activate</button>
</body></html>`)
	target := nodeByID(&sess.Doc.Node, "target")
	if target == nil || !sess.FocusNode(target) {
		t.Fatal("could not focus target")
	}
	clicks := 0
	dom.AddEventListener(target, "click", func(*dom.Event) { clicks++ }, false)

	if sess.KeyDown(" ", false, false, false, false) {
		t.Fatal("KeyDown reported an activation that must wait for release")
	}
	if !sess.HasHeldKey(" ") {
		t.Fatal("KeyDown did not hold the Space activation for release")
	}
	if !css.IsActive(target) {
		t.Fatal(":active is not held while Space is down")
	}
	if clicks != 0 {
		t.Fatal("Space activated the button before release")
	}
	if !sess.KeyUp(" ", false, false, false, false) {
		t.Fatal("Space release did not activate the button")
	}
	if clicks != 1 || css.IsActive(target) {
		t.Fatalf("after release: clicks=%d active=%v, want 1/false", clicks, css.IsActive(target))
	}
}

// qc:BR-182
func TestKeyboard_PreventedHeldSpaceDoesNotActivateOnRelease(t *testing.T) {
	sess, _ := newJSSession(t, `<!DOCTYPE html><html><body>
<button id="target">Activate</button>
</body></html>`)
	target := nodeByID(&sess.Doc.Node, "target")
	if target == nil || !sess.FocusNode(target) {
		t.Fatal("could not focus target")
	}
	clicks := 0
	keyups := 0
	dom.AddEventListener(target, "keydown", func(e *dom.Event) { e.PreventDefault() }, false)
	dom.AddEventListener(target, "keyup", func(*dom.Event) { keyups++ }, false)
	dom.AddEventListener(target, "click", func(*dom.Event) { clicks++ }, false)

	if sess.KeyDown(" ", false, false, false, false) {
		t.Fatal("prevented keydown claimed a default action")
	}
	if !sess.HasHeldKey(" ") {
		t.Fatal("prevented keydown did not leave a keyup owed")
	}
	if !sess.HeldKeyPrevented(" ") {
		t.Fatal("cancelled press was not recorded as prevented")
	}
	if css.IsActive(target) {
		t.Fatal(":active remained after a prevented keydown")
	}
	if sess.KeyUp(" ", false, false, false, false) {
		t.Fatal("release activated a control whose keydown was prevented")
	}
	if keyups != 1 {
		t.Fatalf("keyup after a prevented press = %d, want 1", keyups)
	}
	if sess.HasHeldKey(" ") || sess.HeldKeyPrevented(" ") {
		t.Fatal("release cleared the prevented press")
	}
	if clicks != 0 || css.IsActive(target) {
		t.Fatalf("clicks=%d active=%v, want 0/false", clicks, css.IsActive(target))
	}
}

// qc:BR-182
func TestKeyboard_ReleaseWithoutPressIsInert(t *testing.T) {
	sess, _ := newJSSession(t, `<!DOCTYPE html><html><body>
<button id="target">Activate</button>
</body></html>`)
	target := nodeByID(&sess.Doc.Node, "target")
	if target == nil || !sess.FocusNode(target) {
		t.Fatal("could not focus target")
	}
	clicks := 0
	dom.AddEventListener(target, "click", func(*dom.Event) { clicks++ }, false)

	if sess.KeyUp(" ", false, false, false, false) {
		t.Fatal("a release with no press activated the control")
	}
	if clicks != 0 {
		t.Fatalf("click events = %d, want 0", clicks)
	}
}

// qc:BR-182
func TestKeyboard_ReleaseAfterFocusMoveDoesNotActivate(t *testing.T) {
	sess, _ := newJSSession(t, `<!DOCTYPE html><html><body>
<button id="target">Activate</button><input id="next">
</body></html>`)
	target := nodeByID(&sess.Doc.Node, "target")
	if target == nil || !sess.FocusNode(target) {
		t.Fatal("could not focus target")
	}
	clicks := 0
	dom.AddEventListener(target, "click", func(*dom.Event) { clicks++ }, false)

	sess.KeyDown(" ", false, false, false, false)
	sess.FocusNext()
	if css.IsActive(target) {
		t.Fatal("focus move did not clear the held :active state")
	}
	if sess.KeyUp(" ", false, false, false, false) {
		t.Fatal("release activated a control that had already lost focus")
	}
	if clicks != 0 {
		t.Fatalf("click events = %d, want 0", clicks)
	}
}

func TestKeyboard_PreventDefaultBlocksSpaceActivation(t *testing.T) {
	sess, _ := newJSSession(t, `<!DOCTYPE html><html><body><input type="checkbox" id="cb"></body></html>`)
	if !focusCenter(t, sess, "cb") {
		t.Fatal("could not focus checkbox")
	}
	cb := nodeByID(&sess.Doc.Node, "cb")
	if cb == nil {
		t.Fatal("checkbox not found")
	}
	clicks := 0
	dom.AddEventListener(cb, "keydown", func(e *dom.Event) { e.PreventDefault() }, false)
	dom.AddEventListener(cb, "click", func(*dom.Event) { clicks++ }, false)
	if sess.PressKey(" ", false, false, false, false) {
		t.Fatal("prevented Space reported an activation")
	}
	if clicks != 0 || engine.IsChecked(cb) {
		t.Fatalf("prevented Space produced clicks=%d checked=%v; want no activation", clicks, engine.IsChecked(cb))
	}
	if css.IsActive(cb) {
		t.Fatal(":active remained after prevented key operation")
	}
}

func TestKeyboard_HeldSpaceActiveStateClearsOnSequentialFocusChange(t *testing.T) {
	sess, _ := newJSSession(t, `<!DOCTYPE html><html><body>
<input type="checkbox" id="cb"><input id="next">
</body></html>`)
	cb := nodeByID(&sess.Doc.Node, "cb")
	if cb == nil || !sess.FocusNode(cb) {
		t.Fatal("could not find and focus checkbox")
	}
	sess.SetKeyboardActive(cb, true)
	if !css.IsActive(cb) {
		t.Fatal("held Space did not mark checkbox :active")
	}
	sess.FocusNext()
	if f := sess.Focused(); f == nil || f.GetAttribute("id") != "next" {
		t.Fatalf("Tab focus target = %v, want next input", f)
	}
	if css.IsActive(cb) {
		t.Fatal(":active remained after sequential focus moved away")
	}
}

// qc:BR-140
func TestKeyboard_RadioGroupHasOneSequentialFocusStop(t *testing.T) {
	sess, _ := newJSSession(t, `<!DOCTYPE html><html><body>
<input id="start">
<form>
  <input type="radio" name="group" id="a">
  <button id="middle">middle</button>
  <input type="radio" name="group" id="b" checked>
  <input type="radio" name="group" id="c">
</form>
<input id="end">
</body></html>`)
	start := nodeByID(&sess.Doc.Node, "start")
	if start == nil || !sess.FocusNode(start) {
		t.Fatal("could not focus start input")
	}
	sess.FocusNext()
	if f := sess.Focused(); f == nil || f.GetAttribute("id") != "middle" {
		t.Fatalf("first Tab target = %v, want the control before the checked radio", f)
	}
	sess.FocusNext()
	if f := sess.Focused(); f == nil || f.GetAttribute("id") != "b" {
		t.Fatalf("second Tab target = %v, want checked radio b", f)
	}
	sess.FocusNext()
	if f := sess.Focused(); f == nil || f.GetAttribute("id") != "end" {
		t.Fatalf("third Tab target = %v, want end input", f)
	}
	a := nodeByID(&sess.Doc.Node, "a")
	if a == nil || !sess.FocusNode(a) {
		t.Fatal("could not programmatically focus radio a")
	}
	sess.FocusNext()
	if f := sess.Focused(); f == nil || f.GetAttribute("id") != "b" {
		t.Fatalf("Tab after programmatic radio focus = %v, want checked member b", f)
	}
}

// qc:BR-094
func TestKeyboard_EnterLinkActivationHonorsClickPreventDefault(t *testing.T) {
	sess, _ := newJSSession(t, `<!DOCTYPE html><html><body><a id="link" href="/next">next</a></body></html>`)
	link := nodeByID(&sess.Doc.Node, "link")
	if link == nil || !sess.FocusNode(link) {
		t.Fatal("could not find and focus link")
	}
	clicks := 0
	prevent := false
	dom.AddEventListener(link, "click", func(e *dom.Event) {
		clicks++
		if prevent {
			e.PreventDefault()
		}
	}, false)
	if !sess.PressKey("Enter", false, false, false, false) {
		t.Fatal("uncanceled link click did not report activation")
	}
	if clicks != 1 {
		t.Fatalf("link click events = %d, want 1", clicks)
	}
	prevent = true
	if sess.PressKey("Enter", false, false, false, false) {
		t.Fatal("canceled link click reported activation")
	}
	if clicks != 2 {
		t.Fatalf("canceled link click events = %d, want 2 dispatched events", clicks)
	}
}

func nodeByID(n *dom.Node, id string) *dom.Node {
	if n == nil {
		return nil
	}
	if n.Element() && n.GetAttribute("id") == id {
		return n
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if found := nodeByID(child, id); found != nil {
			return found
		}
	}
	return nil
}

func TestKeyboard_CodeRepeatAndLocation(t *testing.T) {
	sess, rt := newJSSession(t, `<!DOCTYPE html>
<html><body>
<input id="a">
<script>
__log = '';
var a = document.getElementById('a');
function record(type) {
  return function(e){ __log += type + ':' + e.key + ':' + e.code + ':' + e.repeat + ':' + e.location + ','; };
}
a.addEventListener('keydown', record('keydown'));
a.addEventListener('keyup', record('keyup'));
</script>
</body></html>`)

	focusCenter(t, sess, "a")

	sess.KeyDown("a", false, false, false, false)
	sess.KeyDown("a", false, false, false, false)
	sess.KeyUp("a", false, false, false, false)
	sess.KeyDown("Enter", false, false, false, false)
	sess.KeyDown("Enter", false, false, false, false)
	sess.KeyUp("Enter", false, false, false, false)
	sess.KeyDown(" ", false, false, false, false)
	sess.KeyUp(" ", false, false, false, false)
	sess.KeyDown("Shift", true, false, false, false)
	sess.KeyUp("Shift", false, false, false, false)
	sess.KeyDown("a", false, false, false, false)
	sess.KeyUp("a", false, false, false, false)

	v, _ := rt.Global("__log")
	want := "keydown:a:KeyA:false:0,keydown:a:KeyA:true:0,keyup:a:KeyA:false:0," +
		"keydown:Enter:Enter:false:0,keydown:Enter:Enter:true:0,keyup:Enter:Enter:false:0," +
		"keydown: :Space:false:0,keyup: :Space:false:0," +
		"keydown:Shift:ShiftLeft:false:1,keyup:Shift:ShiftLeft:false:1," +
		"keydown:a:KeyA:false:0,keyup:a:KeyA:false:0,"
	if v.Str != want {
		t.Errorf("__log = %q,\n want  %q", v.Str, want)
	}

	if _, err := sess.EvaluateJS(`__log = ''; document.getElementById('a').dispatchEvent(new KeyboardEvent('keydown', {key: 'x', code: 'KeyX', repeat: true, location: 2, bubbles: true, cancelable: true}));`); err != nil {
		t.Fatal(err)
	}
	v, _ = rt.Global("__log")
	if v.Str != "keydown:x:KeyX:true:2," {
		t.Errorf("synthetic __log = %q, want %q", v.Str, "keydown:x:KeyX:true:2,")
	}
	if _, err := sess.EvaluateJS(`__locConstants = [KeyboardEvent.DOM_KEY_LOCATION_STANDARD, KeyboardEvent.DOM_KEY_LOCATION_LEFT, KeyboardEvent.DOM_KEY_LOCATION_RIGHT, KeyboardEvent.DOM_KEY_LOCATION_NUMPAD].join(',');`); err != nil {
		t.Fatal(err)
	}
	v, _ = rt.Global("__locConstants")
	if v.Str != "0,1,2,3" {
		t.Errorf("__locConstants = %q, want %q", v.Str, "0,1,2,3")
	}
}

var _ = engine.EditRune

func TestKeyboard_TrustedKeyDownIsNotComposing(t *testing.T) {
	sess, rt := newJSSession(t, `<!DOCTYPE html>
<html><body>
<input id="a">
<script>
__log = '';
document.getElementById('a').addEventListener('keydown', function(e){ __log += e.key + ':' + e.isComposing + ','; });
</script>
</body></html>`)

	focusCenter(t, sess, "a")
	sess.KeyDown("a", false, false, false, false)
	sess.KeyUp("a", false, false, false, false)

	v, _ := rt.Global("__log")
	if v.Str != "a:false," {
		t.Errorf("__log = %q, want %q", v.Str, "a:false,")
	}

	if _, err := sess.EvaluateJS(`__log = ''; document.getElementById('a').dispatchEvent(new KeyboardEvent('keydown', {key: 'x', isComposing: true, bubbles: true, cancelable: true}));`); err != nil {
		t.Fatal(err)
	}
	v, _ = rt.Global("__log")
	if v.Str != "x:true," {
		t.Errorf("synthetic __log = %q, want %q", v.Str, "x:true,")
	}
}

func TestKeyboard_KeyDownCancelledReportsPreventedWithoutDefault(t *testing.T) {
	sess, _ := newJSSession(t, `<!DOCTYPE html><html><body>
<input id="a"><input id="b">
</body></html>`)
	a := nodeByID(&sess.Doc.Node, "a")
	b := nodeByID(&sess.Doc.Node, "b")
	if a == nil || b == nil || !sess.FocusNode(a) {
		t.Fatal("could not focus first input")
	}
	dom.AddEventListener(a, "keydown", func(e *dom.Event) { e.PreventDefault() }, false)

	if !sess.KeyDownCancelled("Tab", false, false, false, false) {
		t.Fatal("KeyDownCancelled did not report the prevented Tab")
	}
	if f := sess.Focused(); f == nil || f.GetAttribute("id") != "a" {
		t.Fatal("prevented cancelled Tab moved focus")
	}
	if !sess.HasKeyDown("Tab") {
		t.Fatal("cancelled Tab was not recorded in keysDown")
	}
	sess.KeyUp("Tab", false, false, false, false)
	if sess.HasKeyDown("Tab") {
		t.Fatal("released Tab remained in keysDown")
	}

	if !sess.FocusNode(b) {
		t.Fatal("could not focus second input")
	}
	if sess.KeyDownCancelled("Tab", false, false, false, false) {
		t.Fatal("uncancelled KeyDownCancelled reported prevented")
	}
	if f := sess.Focused(); f == nil || f.GetAttribute("id") != "b" {
		t.Fatal("KeyDownCancelled ran the Tab default action")
	}
	sess.KeyUp("Tab", false, false, false, false)
}

func TestKeyboard_KeyDownCancelledHeldSpacePrevented(t *testing.T) {
	sess, _ := newJSSession(t, `<!DOCTYPE html><html><body>
<button id="target">Activate</button>
</body></html>`)
	target := nodeByID(&sess.Doc.Node, "target")
	if target == nil || !sess.FocusNode(target) {
		t.Fatal("could not focus target")
	}
	clicks := 0
	dom.AddEventListener(target, "keydown", func(e *dom.Event) { e.PreventDefault() }, false)
	dom.AddEventListener(target, "click", func(*dom.Event) { clicks++ }, false)

	if !sess.KeyDownCancelled(" ", false, false, false, false) {
		t.Fatal("KeyDownCancelled did not report the prevented Space")
	}
	if !sess.HasHeldKey(" ") {
		t.Fatal("cancelled Space did not leave a keyup owed")
	}
	if !sess.HeldKeyPrevented(" ") {
		t.Fatal("cancelled Space was not recorded as prevented")
	}
	if sess.KeyUp(" ", false, false, false, false) {
		t.Fatal("release activated a control whose cancelled keydown was prevented")
	}
	if clicks != 0 {
		t.Fatalf("clicks = %d, want 0", clicks)
	}
}

func TestKeyboard_ComposingAndHasKeyDownTrackPhysicalState(t *testing.T) {
	sess, _ := newJSSession(t, `<!DOCTYPE html><html><body>
<input id="a">
</body></html>`)

	focusCenter(t, sess, "a")
	if sess.Composing() {
		t.Fatal("session reported composing before any marked text")
	}
	if sess.HasKeyDown("a") {
		t.Fatal("HasKeyDown reported a key that was never pressed")
	}

	sess.KeyDown("a", false, false, false, false)
	if !sess.HasKeyDown("a") || !sess.HasKeyDown("KeyA") {
		t.Fatal("physical keydown was not recorded by key or code identity")
	}
	sess.KeyDown("a", false, false, false, false)
	if !sess.HasKeyDown("a") {
		t.Fatal("repeated keydown dropped the physical key state")
	}
	sess.KeyUp("a", false, false, false, false)
	if sess.HasKeyDown("a") || sess.HasKeyDown("KeyA") {
		t.Fatal("released key remained in keysDown")
	}

	if !sess.SetMarked("に") {
		t.Fatal("SetMarked reported no change")
	}
	if !sess.Composing() {
		t.Fatal("Composing did not observe the marked text")
	}
	sess.SetMarked("")
	if sess.Composing() {
		t.Fatal("Composing remained true after the marked text cleared")
	}
}

func TestKeyboard_DispatchComposingKeyDownSynthesizesProcess(t *testing.T) {
	sess, rt := newJSSession(t, `<!DOCTYPE html>
<html><body>
<input id="a">
<script>
__log = '';
document.getElementById('a').addEventListener('keydown', function(e){ __log += e.key + ':' + e.code + ':' + e.isComposing + ':' + e.shiftKey + ','; });
</script>
</body></html>`)

	focusCenter(t, sess, "a")
	sess.DispatchComposingKeyDown("KeyA")

	v, _ := rt.Global("__log")
	if v.Str != "Process:KeyA:true:false," {
		t.Errorf("__log = %q, want %q", v.Str, "Process:KeyA:true:false,")
	}

	sess2, rt2 := newJSSession(t, `<!DOCTYPE html>
<html><body>
<script>
__log = '';
document.body.addEventListener('keydown', function(e){ __log += e.key + ':' + e.code + ':' + e.isComposing + ','; });
</script>
</body></html>`)
	sess2.DispatchComposingKeyDown("KeyB")

	v, _ = rt2.Global("__log")
	if v.Str != "Process:KeyB:true," {
		t.Errorf("unfocused __log = %q, want %q", v.Str, "Process:KeyB:true,")
	}
}
