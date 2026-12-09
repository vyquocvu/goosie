package engine_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/engine"
)

func TestLat5PressKeyFiresKeypressExactlyOnce(t *testing.T) {
	sess, _ := newJSSession(t, `<!DOCTYPE html><html><body><input id="a"></body></html>`)
	focusCenter(t, sess, "a")
	node := nodeByID(&sess.Doc.Node, "a")
	var charCodes []int
	preventPress := false
	dom.AddEventListener(node, "keypress", func(e *dom.Event) {
		kb := e.AsKeyboard()
		if kb == nil {
			t.Error("keypress without keyboard payload")
			return
		}
		charCodes = append(charCodes, kb.CharCode)
		if preventPress {
			e.PreventDefault()
		}
	}, false)

	sess.KeyDown("a", false, false, false, false)
	if len(charCodes) != 1 || charCodes[0] != 97 {
		t.Fatalf("after KeyDown charCodes = %v, want [97]", charCodes)
	}
	sess.KeyUp("a", false, false, false, false)
	sess.Edit(engine.EditRune, 'a')
	if len(charCodes) != 1 {
		t.Fatalf("after Edit charCodes = %v, want still [97]", charCodes)
	}
	sess.PressKey("a", false, false, false, false)
	if len(charCodes) != 2 {
		t.Fatalf("after PressKey charCodes = %v, want exactly two keypresses total", charCodes)
	}

	preventPress = true
	if sess.KeyDown("b", false, false, false, false) {
		t.Fatal("KeyDown blocked by prevented keypress reported a default action")
	}
	if len(charCodes) != 3 || charCodes[2] != 98 {
		t.Fatalf("after prevented KeyDown charCodes = %v, want third entry 98", charCodes)
	}
	sess.KeyUp("b", false, false, false, false)
}

func TestLat5KeyDownCancelledDoesNotFireKeypress(t *testing.T) {
	sess, _ := newJSSession(t, `<!DOCTYPE html><html><body><input id="a"></body></html>`)
	focusCenter(t, sess, "a")
	node := nodeByID(&sess.Doc.Node, "a")
	presses := 0
	preventPress := false
	dom.AddEventListener(node, "keypress", func(e *dom.Event) {
		presses++
		if preventPress {
			e.PreventDefault()
		}
	}, false)

	if sess.KeyDownCancelled("a", false, false, false, false) {
		t.Fatal("unprevented KeyDownCancelled reported prevented")
	}
	if presses != 0 {
		t.Fatalf("keypresses after KeyDownCancelled = %d, want 0 dispatch-only", presses)
	}
	if sess.KeyPressCancelled("a", false, false, false, false) {
		t.Fatal("unprevented KeyPressCancelled reported prevented")
	}
	if presses != 1 {
		t.Fatalf("keypresses after explicit dispatch = %d, want 1", presses)
	}
	sess.KeyUp("a", false, false, false, false)

	preventPress = true
	sess.KeyDownCancelled("a", false, false, false, false)
	if !sess.KeyPressCancelled("a", false, false, false, false) {
		t.Fatal("prevented KeyPressCancelled did not report prevention")
	}
	if presses != 2 {
		t.Fatalf("keypresses = %d, want 2", presses)
	}
	sess.KeyUp("a", false, false, false, false)
}

func TestLat5PressKeyNonCharacterKeysSkipKeypress(t *testing.T) {
	sess, _ := newJSSession(t, `<!DOCTYPE html><html><body><input id="a" value="xy"></body></html>`)
	focusCenter(t, sess, "a")
	node := nodeByID(&sess.Doc.Node, "a")
	var charCodes []int
	dom.AddEventListener(node, "keypress", func(e *dom.Event) {
		if kb := e.AsKeyboard(); kb != nil {
			charCodes = append(charCodes, kb.CharCode)
		}
	}, false)

	for _, key := range []string{"F1", "Backspace", "ArrowLeft", "Shift"} {
		sess.PressKey(key, false, false, false, false)
	}
	if len(charCodes) != 0 {
		t.Fatalf("charCodes after non-character keys = %v, want none", charCodes)
	}
	sess.PressKey("Enter", false, false, false, false)
	sess.PressKey(" ", false, false, false, false)
	if len(charCodes) != 2 || charCodes[0] != 13 || charCodes[1] != 32 {
		t.Fatalf("charCodes = %v, want [13 32]", charCodes)
	}
	sess.PressKey("Escape", false, false, false, false)
	if len(charCodes) != 2 {
		t.Fatalf("charCodes after Escape = %v, want still [13 32]", charCodes)
	}
}

func TestLat5PressKeyLegacyCodesReachJS(t *testing.T) {
	sess, rt := newJSSession(t, `<!DOCTYPE html>
<html><body>
<input id="a">
<script>
__log = '';
document.getElementById('a').addEventListener('keypress', function(e){ __log += e.charCode + ',' + e.keyCode + ',' + e.which + ',' + e.key + ','; });
</script>
</body></html>`)

	focusCenter(t, sess, "a")
	sess.PressKey("b", false, false, false, false)
	sess.PressKey("Enter", false, false, false, false)

	v, _ := rt.Global("__log")
	want := "98,98,98,b,13,13,13,Enter,"
	if v.Str != want {
		t.Errorf("__log = %q, want %q", v.Str, want)
	}
}
