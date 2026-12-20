package js_test

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
)

func pumpAsyncRuntime(t *testing.T, r *js.Runtime) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if err := r.Run("", ""); err != nil {
			t.Fatalf("pump run: %v", err)
		}
	}
}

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

func TestAsyncGeneratorFunctionAndMethodWork(t *testing.T) {
	r, err := js.New(js.Options{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Run(`
		var out = [];
		async function* gen() {
			yield Promise.resolve(1);
			yield await Promise.resolve(2);
			return Promise.resolve(3);
		}
		class Holder {
			async *method() { yield 4; }
		}
		async function consume() {
			for await (const v of gen()) { out.push(v); }
			for await (const v of new Holder().method()) { out.push(v); }
		}
		consume();
	`, ""); err != nil {
		t.Fatalf("async generators must run: %v", err)
	}
	pumpAsyncRuntime(t, r)
	if err := r.Run(`var outStr = out.join(",");`, ""); err != nil {
		t.Fatal(err)
	}
	if v, ok := r.Global("outStr"); !ok || v.Str != "1,2,4" {
		t.Fatalf("async generator values wrong, got %+v ok=%v", v, ok)
	}
}

func TestAsyncGeneratorRejectionPropagatesToCaller(t *testing.T) {
	r, err := js.New(js.Options{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Run(`
		var seen = [];
		var caught = "";
		async function* failing() {
			yield 1;
			throw new Error("boom");
		}
		async function consume() {
			try {
				for await (const v of failing()) { seen.push(v); }
			} catch (e) {
				caught = e.message;
			}
		}
		consume();
	`, ""); err != nil {
		t.Fatalf("rejection must be catchable in script: %v", err)
	}
	pumpAsyncRuntime(t, r)
	if err := r.Run(`var seenStr = seen.join(",");`, ""); err != nil {
		t.Fatal(err)
	}
	if v, ok := r.Global("seenStr"); !ok || v.Str != "1" {
		t.Fatalf("values before throw wrong, got %+v ok=%v", v, ok)
	}
	if v, ok := r.Global("caught"); !ok || v.Str != "boom" {
		t.Fatalf("rejection did not reach caller catch, got %+v ok=%v", v, ok)
	}
}

func TestForAwaitSyncIterableAwaitsValues(t *testing.T) {
	r, err := js.New(js.Options{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Run(`
		var out = [];
		async function consume() {
			for await (const v of [Promise.resolve(1), 2, Promise.resolve(3)]) {
				out.push(v);
			}
		}
		consume();
	`, ""); err != nil {
		t.Fatalf("for await over sync iterable must run: %v", err)
	}
	pumpAsyncRuntime(t, r)
	if err := r.Run(`var outStr = out.join(",");`, ""); err != nil {
		t.Fatal(err)
	}
	if v, ok := r.Global("outStr"); !ok || v.Str != "1,2,3" {
		t.Fatalf("awaited sync values wrong, got %+v ok=%v", v, ok)
	}
}

func TestForAwaitBreakClosesAsyncIterator(t *testing.T) {
	r, err := js.New(js.Options{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Run(`
		var calls = [];
		var iterClosed = false;
		const iterable = {
			[Symbol.asyncIterator]() {
				let i = 0;
				return {
					async next() {
						calls.push("next");
						return { value: ++i, done: false };
					},
					async return(v) {
						await Promise.resolve();
						calls.push("return");
						iterClosed = true;
						return { value: v, done: true };
					}
				};
			}
		};
		async function consume() {
			for await (const v of iterable) {
				calls.push("got:" + v);
				break;
			}
			calls.push("after");
		}
		consume();
	`, ""); err != nil {
		t.Fatalf("for await break must run: %v", err)
	}
	pumpAsyncRuntime(t, r)
	if err := r.Run(`var callsStr = calls.join(",");`, ""); err != nil {
		t.Fatal(err)
	}
	if v, ok := r.Global("callsStr"); !ok || v.Str != "next,got:1,return,after" {
		t.Fatalf("break close order wrong, got %+v ok=%v", v, ok)
	}
	if v, ok := r.Global("iterClosed"); !ok || !v.Bool {
		t.Fatalf("iterator return() must be awaited on break, got %+v ok=%v", v, ok)
	}
}

func TestAsyncGeneratorTaskGeneratorPattern(t *testing.T) {
	r, err := js.New(js.Options{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Run(`
		var out = [];
		var genClosed = false;
		var processed = false;
		class Engine {
			constructor() {
				this.queue = [Promise.resolve(1), 2, Promise.resolve(3)];
			}
			async *taskGenerator() {
				try {
					for (const task of this.queue) {
						const value = await task;
						yield value;
					}
				} finally {
					genClosed = true;
				}
			}
			async _processTasks() {
				for await (const v of this.taskGenerator()) {
					out.push(v);
					if (v === 2) break;
				}
				processed = true;
			}
		}
		var engine = new Engine();
		engine._processTasks();
	`, ""); err != nil {
		t.Fatalf("taskGenerator pattern must run: %v", err)
	}
	pumpAsyncRuntime(t, r)
	if err := r.Run(`var outStr = out.join(",");`, ""); err != nil {
		t.Fatal(err)
	}
	if v, ok := r.Global("outStr"); !ok || v.Str != "1,2" {
		t.Fatalf("processed tasks wrong, got %+v ok=%v", v, ok)
	}
	if v, ok := r.Global("genClosed"); !ok || !v.Bool {
		t.Fatalf("break must close the async generator (finally), got %+v ok=%v", v, ok)
	}
	if v, ok := r.Global("processed"); !ok || !v.Bool {
		t.Fatalf("processing must finish after awaited close, got %+v ok=%v", v, ok)
	}
}

func TestAsyncGeneratorInTimerCallbackDoesNotCrashRuntime(t *testing.T) {
	r, err := js.New(js.Options{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Run(`
		var timerOut = [];
		setTimeout(function() {
			async function* gen() { yield 1; yield 2; }
			(async function() {
				for await (const v of gen()) { timerOut.push(v); }
			})();
		}, 0);
	`, ""); err != nil {
		t.Fatalf("scheduling timer must succeed: %v", err)
	}
	r.Tick()
	pumpAsyncRuntime(t, r)
	if err := r.Run(`var timerSurvived = 9; var timerOutStr = timerOut.join(",");`, ""); err != nil {
		t.Fatalf("runtime must survive async generator in timer callback: %v", err)
	}
	if v, ok := r.Global("timerSurvived"); !ok || v.Num != 9 {
		t.Fatalf("runtime state corrupted after timer callback, got %+v ok=%v", v, ok)
	}
	if v, ok := r.Global("timerOutStr"); !ok || v.Str != "1,2" {
		t.Fatalf("timer async generator values wrong, got %+v ok=%v", v, ok)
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
