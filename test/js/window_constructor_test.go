package js_test

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func TestWindowConstructorIdentityAndPrototype(t *testing.T) {
	r := newDOMRuntime(t, testDOM(t))
	got, err := r.Evaluate(`(function(){
		var out = [];
		out.push(typeof Window);
		out.push(Window.name);
		out.push(window.Window === Window);
		out.push(globalThis.Window === Window);
		out.push(self.Window === Window);
		out.push(globalThis === window);
		out.push(self === window);
		out.push(window instanceof Window);
		out.push(globalThis instanceof Window);
		out.push(Object.prototype.toString.call(window));
		out.push(Object.prototype.toString.call(globalThis));
		out.push(Object.getPrototypeOf(window) === Window.prototype);
		out.push(Object.getPrototypeOf(Window.prototype) === EventTarget.prototype);
		out.push(window instanceof EventTarget);
		out.push(window instanceof Object);
		out.push(window.constructor === Window);
		out.push(Window.prototype.constructor === Window);
		out.push(String(window[Symbol.toStringTag]));
		out.push(Object.prototype.hasOwnProperty.call(window, Symbol.toStringTag));
		out.push(Object.prototype.hasOwnProperty.call(Window.prototype, Symbol.toStringTag));
		out.push((function(a) { return a instanceof Window; })(window));
		return out.join("|");
	})()`)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	want := "function|Window|true|true|true|true|true|true|true|[object Window]|[object Window]|true|true|true|true|true|true|Window|false|true|true"
	if got != want {
		t.Errorf("Window identity\ngot:  %s\nwant: %s", got, want)
	}
}

func TestWindowConstructorIllegalConstructor(t *testing.T) {
	r := newDOMRuntime(t, testDOM(t))
	got, err := r.Evaluate(`(function(){
		var out = [];
		try { new Window(); out.push("new:no"); } catch (e) { out.push(e.name + ": " + e.message); }
		try { Window(); out.push("call:no"); } catch (e) { out.push(e.name + ": " + e.message); }
		try { Reflect.construct(Window, []); out.push("reflect:no"); } catch (e) { out.push(e.name + ": " + e.message); }
		return out.join("|");
	})()`)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	want := "TypeError: Failed to construct 'Window': Illegal constructor|TypeError: Illegal constructor|TypeError: Failed to construct 'Window': Illegal constructor"
	if got != want {
		t.Errorf("Window illegal constructor\ngot:  %s\nwant: %s", got, want)
	}
}

func TestBareWindowIdentifierDoesNotThrowReferenceError(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/"})
	if err := r.Run(`var windowPredicateResult = (function(a) { return a instanceof Window; })(window);`, "ima-like.js"); err != nil {
		t.Fatalf("bare Window script: %v", err)
	}
	if v, ok := r.Global("windowPredicateResult"); !ok || !v.Bool {
		t.Errorf("windowPredicateResult = %+v (present %v), want true", v, ok)
	}
}

func TestWindowConstructorAbsentInWorker(t *testing.T) {
	rt := newWindowDialogRuntime(t, js.Options{})
	if err := rt.Run(`
		var workerWindowTypes = '';
		var windowWorker = new Worker('data:,onmessage%3Dfunction()%7BpostMessage([typeof Window, typeof self.Window, "Window" in self].join("/"))%7D');
		windowWorker.onmessage = function(event) { workerWindowTypes = event.data; };
		windowWorker.postMessage('start');
	`, "worker-window-page.js"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		rt.Tick()
		if value, ok := rt.Global("workerWindowTypes"); ok && value.Str == "undefined/undefined/false" {
			return
		}
		time.Sleep(time.Millisecond)
	}
	value, _ := rt.Global("workerWindowTypes")
	t.Fatalf("worker Window types = %q, want undefined/undefined/false", value.Str)
}

func TestIframeContentWindowWindowConstructor(t *testing.T) {
	r := newRuntime(t, js.Options{DOM: domtest.Parse(`<!doctype html><html><body></body></html>`), URL: "https://example.test/"})
	got, err := r.Evaluate(`(function(){
		var frame = document.createElement('iframe');
		document.body.appendChild(frame);
		var cw = frame.contentWindow;
		var out = [];
		out.push(typeof cw.Window);
		out.push(cw.Window === cw.Window);
		out.push(cw instanceof cw.Window);
		out.push(Object.prototype.toString.call(cw));
		out.push(Object.getPrototypeOf(cw) === cw.Window.prototype);
		out.push(cw.window === cw);
		out.push(cw.Window.name);
		out.push(cw.constructor.name);
		out.push(cw.constructor === cw.Window);
		try { new cw.Window(); out.push("new:no"); } catch (e) { out.push(e.name + ": " + e.message); }
		return out.join("|");
	})()`)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	want := "function|true|true|[object Window]|true|true|Window|Window|true|TypeError: Failed to construct 'Window': Illegal constructor"
	if got != want {
		t.Errorf("iframe Window constructor\ngot:  %s\nwant: %s", got, want)
	}
}
