package js_test

import (
	"strings"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
)

// qc:BR-330
func TestAsyncGeneratorSyntaxIsAccepted(t *testing.T) {
	r, err := js.New(js.Options{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Run(`
		var compatible = false;
		new Function('try { async function* x() {} } catch (e) { compatible = false; throw e; }')();
		compatible = true;
	`, ""); err != nil {
		t.Fatalf("async generator syntax must compile: %v", err)
	}
}

func TestAsyncGeneratorCallThrowsCatchableTypeError(t *testing.T) {
	r, err := js.New(js.Options{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Run(`
		var fnCaught = "none";
		var fnIsTypeError = false;
		async function* gen() { yield 1; }
		try { gen(); } catch (e) { fnIsTypeError = e instanceof TypeError; fnCaught = e.name + ": " + e.message; }
		class Holder { async *method() { yield 2; } }
		var methodCaught = "none";
		var methodIsTypeError = false;
		try { new Holder().method(); } catch (e) { methodIsTypeError = e instanceof TypeError; methodCaught = e.name + ": " + e.message; }
		var ranAfter = 40 + 2;
	`, ""); err != nil {
		t.Fatalf("async generator call must throw a catchable error: %v", err)
	}
	if v, ok := r.Global("fnIsTypeError"); !ok || !v.Bool {
		t.Fatalf("function form must throw TypeError, got %+v ok=%v", v, ok)
	}
	if v, ok := r.Global("fnCaught"); !ok || v.Str != "TypeError: async generators are not supported" {
		t.Fatalf("unexpected function-form error: %+v ok=%v", v, ok)
	}
	if v, ok := r.Global("methodIsTypeError"); !ok || !v.Bool {
		t.Fatalf("class method form must throw TypeError, got %+v ok=%v", v, ok)
	}
	if v, ok := r.Global("methodCaught"); !ok || v.Str != "TypeError: async generators are not supported" {
		t.Fatalf("unexpected method-form error: %+v ok=%v", v, ok)
	}
	if v, ok := r.Global("ranAfter"); !ok || v.Num != 42 {
		t.Fatalf("script must continue after catch, got %+v ok=%v", v, ok)
	}
	if err := r.Run(`var stillAlive = ranAfter + 1;`, ""); err != nil {
		t.Fatalf("runtime must survive async generator throw: %v", err)
	}
	if v, ok := r.Global("stillAlive"); !ok || v.Num != 43 {
		t.Fatalf("runtime state corrupted after throw, got %+v ok=%v", v, ok)
	}
}

func TestAsyncGeneratorUncaughtCallReturnsScriptError(t *testing.T) {
	r, err := js.New(js.Options{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	err = r.Run(`async function* gen() { yield 1; } gen();`, "uncaught-async-gen.js")
	if err == nil {
		t.Fatal("uncaught async generator call must return a script error")
	}
	if !strings.Contains(err.Error(), "async generators are not supported") {
		t.Fatalf("unexpected uncaught error: %v", err)
	}
	if err := r.Run(`var recovered = 7;`, ""); err != nil {
		t.Fatalf("runtime must survive uncaught async generator call: %v", err)
	}
	if v, ok := r.Global("recovered"); !ok || v.Num != 7 {
		t.Fatalf("runtime state corrupted after uncaught call, got %+v ok=%v", v, ok)
	}
}

func TestAsyncGeneratorInTimerCallbackDoesNotCrashRuntime(t *testing.T) {
	r, err := js.New(js.Options{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Run(`
		setTimeout(function() { async function* gen() { yield 1; } gen(); }, 0);
	`, ""); err != nil {
		t.Fatalf("scheduling timer must succeed: %v", err)
	}
	r.Tick()
	if err := r.Run(`var timerSurvived = 9;`, ""); err != nil {
		t.Fatalf("runtime must survive async generator throw in timer callback: %v", err)
	}
	if v, ok := r.Global("timerSurvived"); !ok || v.Num != 9 {
		t.Fatalf("runtime state corrupted after timer callback throw, got %+v ok=%v", v, ok)
	}
}

func TestAwaitInAsyncFunctionStillWorks(t *testing.T) {
	r, err := js.New(js.Options{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Run(`
		var awaited = 0;
		async function compute() { return await 21; }
		compute().then(function(v) { awaited = v * 2; });
	`, ""); err != nil {
		t.Fatalf("await in async function must keep working: %v", err)
	}
	if v, ok := r.Global("awaited"); !ok || v.Num != 42 {
		t.Fatalf("await result wrong, got %+v ok=%v", v, ok)
	}
}
