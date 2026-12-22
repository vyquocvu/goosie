// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"fmt"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/hajimehoshi/ekuma"
)

func TestWeakCollectionsCollected(t *testing.T) {
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "setup", `
		var k = {}, c = new WeakMap();
		function make() {
			var a = new WeakMap(), b = new WeakMap();
			a.set(k, {}); b.set(k, {}); c.set(k, {n: 3});
			return [a, b, a.get(k), b.get(k)].map(o => new WeakRef(o));
		}
		var refs = make();
	`); err != nil {
		t.Fatal(err)
	}
	// The map cleanups release the values for a subsequent GC. The key stays idle.
	const want = "false,false,false,false"
	var live string
	for range 20 {
		runtime.GC()
		v, err := runScript(t.Context(), &vm, "refs", `refs.map(r => r.deref() !== undefined).join()`)
		if err != nil {
			t.Fatal(err)
		}
		live = v.String()
		if live == want {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if live != want {
		t.Errorf("reachable (map a, map b, value a, value b): got %s, want %s", live, want)
	}
	v, err := runScript(t.Context(), &vm, "reuse", `
		var d = new WeakMap();
		d.set(k, 4);
		[c.get(k).n, d.get(k)].join();
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "3,4"; got != want {
		t.Errorf("after the collections were collected: got %s, want %s", got, want)
	}
}

// TestMovedStorageReleasesValues checks that the storage that the properties or elements of
// an object move out of does not keep their values alive.
func TestMovedStorageReleasesValues(t *testing.T) {
	// The scripts run in order. Each case reads a property or a variable through an inline cache
	// or stores it in the storage that the object is created with, makes the storage move by
	// adding properties or elements, and then drops the value that wr refers to.
	for _, tc := range []struct {
		name    string
		scripts []string
	}{
		{
			name: "global variable",
			scripts: []string{`
				var g = {};
				var wr = new WeakRef(g);
				function read() { return g; }
				read();
				for (var i = 0; i < 200; i++) globalThis["k" + i] = i;
				g = null;
			`},
		},
		{
			// The bindings of a script are declared before it runs, so the bindings that move
			// the storage come in another script.
			name: "global lexical binding",
			scripts: []string{`
				let g = {};
				var wr = new WeakRef(g);
				function read() { return g; }
				read();
			`, `
				let l0, l1, l2, l3, l4, l5, l6, l7, l8, l9, l10, l11, l12, l13, l14, l15, l16;
			`, `
				g = null;
			`},
		},
		{
			name: "prototype property",
			scripts: []string{`
				function F() {}
				F.prototype.m = {};
				var wr = new WeakRef(F.prototype.m);
				function read(o) { return o.m; }
				read(new F());
				for (var i = 0; i < 30; i++) F.prototype["p" + i] = i;
				F.prototype.m = null;
			`},
		},
		{
			name: "object literal",
			scripts: []string{`
				var o = {a: {}};
				var wr = new WeakRef(o.a);
				for (var i = 0; i < 20; i++) o["k" + i] = i;
				o.a = null;
			`},
		},
		{
			name: "array literal",
			scripts: []string{`
				var a = [{}, 1];
				var wr = new WeakRef(a[0]);
				for (var i = 0; i < 20; i++) a.push(i);
				a[0] = null;
			`},
		},
		{
			// The elements and named properties of a small match result share inline storage.
			name: "match result",
			scripts: []string{`
				var m = /a(b)/.exec("ab");
				m[1] = {};
				var wr = new WeakRef(m[1]);
				m.push(0);
				m[1] = null;
			`},
		},
		{
			name: "shrunken match result",
			scripts: []string{`
				var m = new RegExp("()".repeat(80)).exec("");
				m[80] = {};
				var wr = new WeakRef(m[80]);
				m.length = 1;
			`},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			for i, src := range tc.scripts {
				if _, err := runScript(t.Context(), &vm, "script"+strconv.Itoa(i), src); err != nil {
					t.Fatal(err)
				}
			}
			live := true
			for range 10 {
				runtime.GC()
				v, err := runScript(t.Context(), &vm, "check", `wr.deref() !== undefined`)
				if err != nil {
					t.Fatal(err)
				}
				if live = v.Bool(); !live {
					break
				}
				time.Sleep(time.Millisecond)
			}
			if live {
				t.Error("the dropped value is still reachable")
			}
		})
	}
}

// TestRemovedElementsReleaseValues checks that the storage that the elements of an array keep
// after a removal does not keep a removed object alive.
func TestRemovedElementsReleaseValues(t *testing.T) {
	// Each case keeps the array a and removes from it the object that wr refers to, which nothing
	// else refers to.
	for _, tc := range []struct {
		name   string
		remove string
	}{
		{
			name:   "pop",
			remove: `a = [0, 1, make()]; a.pop();`,
		},
		{
			name:   "length",
			remove: `a = [0, 1, make()]; a.length = 2;`,
		},
		{
			name:   "length removing two",
			remove: `a = [0, 1, make()]; a.length = 1;`,
		},
		{
			name:   "splice",
			remove: `a = [0, 1, make()]; a.splice(2, 1);`,
		},
		{
			name:   "splice removing two",
			remove: `a = [0, 1, make()]; a.splice(1, 2);`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			if _, err := runScript(t.Context(), &vm, "remove", `
				var a, wr;
				function make() {
					const o = {};
					wr = new WeakRef(o);
					return o;
				}
				(function () { `+tc.remove+` })();
			`); err != nil {
				t.Fatal(err)
			}
			live := true
			for range 10 {
				runtime.GC()
				v, err := runScript(t.Context(), &vm, "check", `wr.deref() !== undefined`)
				if err != nil {
					t.Fatal(err)
				}
				if live = v.Bool(); !live {
					break
				}
				time.Sleep(time.Millisecond)
			}
			if live {
				t.Error("the removed object is still reachable")
			}
		})
	}
}

// TestLeftWithScopeReleasesObject checks that a suspended generator does not keep the object of
// a with statement that it left alive.
func TestLeftWithScopeReleasesObject(t *testing.T) {
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "setup", `
		var refs = [];
		function make() {
			const o = {};
			refs.push(new WeakRef(o));
			return o;
		}
		// The call reuses the registers of the with statements.
		function reuse() {}
		function* end() {
			with (make()) {}
			reuse(1, 2, 3, 4);
			yield;
		}
		function* unwind() {
			try {
				with (make()) throw 0;
			} catch {}
			reuse(1, 2, 3, 4);
			yield;
		}
		var suspended = [end(), unwind()];
		for (const it of suspended) it.next();
	`); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	v, err := runScript(t.Context(), &vm, "check", `refs.map(r => r.deref() === undefined).join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "true,true"; got != want {
		t.Errorf("collected objects of the with statements left at the end and by an exception: got %s, want %s", got, want)
	}
}

// TestMappedArgumentsReleaseValues checks that a mapped arguments object does not keep a value
// alive that the parameter no longer has.
func TestMappedArgumentsReleaseValues(t *testing.T) {
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "setup", `
		var refs = [];
		function make() {
			const o = {};
			refs.push(new WeakRef(o));
			return o;
		}
		function initial(a) {
			a = null;
			return arguments;
		}
		function stored(a) {
			arguments[0] = make();
			a = null;
			return arguments;
		}
		function refused(a) {
			Object.defineProperty(arguments, 0, {configurable: false});
			Reflect.defineProperty(arguments, 0, {get() {}});
			a = null;
			return arguments;
		}
		var kept = [initial(make()), stored(0), refused(make())];
	`); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	v, err := runScript(t.Context(), &vm, "check", `refs.map(r => r.deref() === undefined).join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "true,true,true"; got != want {
		t.Errorf("collected values of the parameter (initial, stored, after a refused definition): got %s, want %s", got, want)
	}
}

// TestSettledPromiseCombinatorsReleaseValues checks that a function that settles an element of
// a settled promise combinator does not keep the values alive.
func TestSettledPromiseCombinatorsReleaseValues(t *testing.T) {
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "setup", `
		function C(executor) { executor(() => {}, () => {}); }
		C.resolve = v => v;
		var kept = [], refs = [];
		function run(combine) {
			const value = {};
			refs.push(new WeakRef(value));
			combine.call(C, [{
				then(onFulfilled, onRejected) {
					const settle = combine === Promise.any ? onRejected : onFulfilled;
					kept.push(settle);
					settle(value);
				},
			}]);
		}
		run(Promise.all);
		run(Promise.allSettled);
		run(Promise.any);
		run(Promise.allKeyed);
		run(Promise.allSettledKeyed);
	`); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	v, err := runScript(t.Context(), &vm, "check", `refs.map(r => r.deref() === undefined).join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "true,true,true,true,true"; got != want {
		t.Errorf("collected values of all, allSettled, any, allKeyed and allSettledKeyed: got %s, want %s", got, want)
	}
}

func TestCompletedIteratorHelperReleasesSource(t *testing.T) {
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "setup", `
		function make() {
			const source = [].values();
			return [source.map(Boolean), new WeakRef(source)];
		}
		const [exhausted, afterNext] = make();
		const [closed, afterReturn] = make();
		exhausted.next();
		closed.return();
	`); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	v, err := runScript(t.Context(), &vm, "check", `
		[afterNext.deref() === undefined, afterReturn.deref() === undefined].join()
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "true,true"; got != want {
		t.Errorf("source collected after next and return: got %s, want %s", got, want)
	}
}

func TestExhaustedRegExpStringIteratorReleasesMatcher(t *testing.T) {
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "setup", `
		var kept = [], refs = [];
		class TrackedRegExp extends RegExp {
			constructor(pattern, flags) {
				super(pattern, flags);
				refs.push(new WeakRef(this));
			}
		}
		(() => {
			// Global matchAll exhausted via direct .next()
			const r1 = new RegExp("a", "g");
			r1.constructor = { [Symbol.species]: TrackedRegExp };
			const it1 = "aa".matchAll(r1);
			kept.push(it1);
			while (!it1.next().done) {}

			// Global matchAll exhausted via for..of (framedStep fast path)
			const r2 = new RegExp("a", "g");
			r2.constructor = { [Symbol.species]: TrackedRegExp };
			const it2 = "aa".matchAll(r2);
			kept.push(it2);
			for (const _ of it2) {}

			// Non-global [Symbol.matchAll] exhausted after yielding its single match
			const r3 = new RegExp("a", "");
			r3.constructor = { [Symbol.species]: TrackedRegExp };
			const it3 = r3[Symbol.matchAll]("aa");
			kept.push(it3);
			it3.next();

			// Clear legacy RegExp static properties so they cannot retain any string/state.
			/x/.exec("x");
		})();
	`); err != nil {
		t.Fatal(err)
	}
	const want = "true,true,true"
	var got string
	for range 20 {
		runtime.GC()
		v, err := runScript(t.Context(), &vm, "check", `refs.map(r => r.deref() === undefined).join()`)
		if err != nil {
			t.Fatal(err)
		}
		got = v.String()
		if got == want {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if got != want {
		t.Errorf("cloned RegExp matchers collected (direct next, for-of, non-global single step): got %s, want %s", got, want)
	}
}

// TestIteratorHelpersReleaseUsedInputs keeps the helpers suspended after they have
// finished using one of their inputs.
func TestIteratorHelpersReleaseUsedInputs(t *testing.T) {
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "setup", `
		function concat() {
			const input = {[Symbol.iterator]: Array.prototype.values.bind([])};
			return [Iterator.concat(input, [1]), new WeakRef(input[Symbol.iterator])];
		}
		function zip() {
			const input = {next: () => ({done: true})};
			return [Iterator.zip([input, [1]], {mode: "longest"}), new WeakRef(input.next)];
		}
		function chunks() {
			const input = [1].values();
			return [input.chunks(2), new WeakRef(input)];
		}
		const cases = [concat(), zip(), chunks()];
		for (const [helper] of cases) helper.next();
	`); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	v, err := runScript(t.Context(), &vm, "check", `cases.map(([, ref]) => ref.deref() === undefined).join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "true,true,true"; got != want {
		t.Errorf("collected inputs of concat, zip and chunks: got %s, want %s", got, want)
	}
}

func TestCompletedGeneratorReleasesActivation(t *testing.T) {
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "setup", `
		function* gen() { yield arguments[0]; }
		function make() {
			const receiver = {}, arg = {}, result = {};
			const it = gen.call(receiver, arg);
			it.next();
			it.return(result);
			return [it, [receiver, arg, result].map(v => new WeakRef(v))];
		}
		const [completed, refs] = make();
	`); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	v, err := runScript(t.Context(), &vm, "check", `refs.map(r => r.deref() === undefined).join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "true,true,true"; got != want {
		t.Errorf("collected receiver, argument and return value: got %s, want %s", got, want)
	}
}

func TestCompletedGeneratorReleasesTemplateSite(t *testing.T) {
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "setup", `
		const GeneratorFunction = Object.getPrototypeOf(function* () {}).constructor;
		const completed = GeneratorFunction("tag", "yield tag\x60site\x60")(site => new WeakRef(site));
		const ref = completed.next().value;
		completed.next();
	`); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	v, err := runScript(t.Context(), &vm, "check", `ref.deref() === undefined`)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Bool() {
		t.Error("the completed generator kept its template site alive")
	}
}

func TestWeakMapCompactsCollectedEntries(t *testing.T) {
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "setup", `
		const anchor = new WeakSet(), map = new WeakMap(), kept = [];
		let dropped;
		(() => {
			for (let i = 0; i < 44; i++) {
				const key = {};
				anchor.add(key);
				map.set(key, i);
				if (i % 7 === 0) kept.push(key);
				if (i === 43) dropped = new WeakRef(key);
			}
		})();
	`); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	v, err := runScript(t.Context(), &vm, "compact", `
		const key = {};
		anchor.add(key);
		map.set(key, 44);
		[dropped.deref() === undefined, kept.every((k, i) => map.get(k) === i * 7), map.get(key)].join();
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "true,true,44"; got != want {
		t.Errorf("collected key, surviving entries, new entry: got %s, want %s", got, want)
	}
}

func TestWeakMapValueReferencesKey(t *testing.T) {
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "setup", `
		var m = new WeakMap(), anchor = new WeakSet();
		var refs = (() => {
			const inline = {}, secondary = {}, primitive = Symbol();
			anchor.add(secondary).add(primitive);
			m.set(inline, {key: inline});
			m.set(secondary, {key: secondary});
			m.set(primitive, 1);
			return [inline, secondary, primitive].map(key => new WeakRef(key));
		})();
	`); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	v, err := runScript(t.Context(), &vm, "keys", `refs.map(ref => ref.deref() === undefined).join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "true,true,true"; got != want {
		t.Errorf("collected keys (inline heap value, secondary heap value, secondary primitive): got %s, want %s", got, want)
	}
}

func TestWeakRefTargetKeptDuringJob(t *testing.T) {
	var vm ekuma.VM
	gc := vm.FuncOf("gc", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		runtime.GC()
		return nil, nil
	})
	if err := vm.Global().Set(t.Context(), "gc", gc); err != nil {
		t.Fatal(err)
	}
	if _, err := runScript(t.Context(), &vm, "setup", `
		var target = {};
		var ref = new WeakRef(target);
	`); err != nil {
		t.Fatal(err)
	}
	v, err := runScript(t.Context(), &vm, "job", `
		(() => { ref.deref(); target = undefined; })();
		gc();
		ref.deref() !== undefined;
	`)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Bool() {
		t.Error("the target was collected during the job that dereferenced it")
	}
}

func TestWeakRefClearedBeforeMicrotask(t *testing.T) {
	var vm ekuma.VM
	gc := vm.FuncOf("gc", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		for range 3 {
			runtime.GC()
		}
		return nil, nil
	})
	if err := vm.Global().Set(t.Context(), "gc", gc); err != nil {
		t.Fatal(err)
	}
	if _, err := runScript(t.Context(), &vm, "eval", `
		var collected = false;
		var ref;
		(() => {
			let target = {};
			ref = new WeakRef(target);
			ref.deref();
		})();
		Promise.resolve().then(() => {
			gc();
			collected = ref.deref() === undefined;
		});
	`); err != nil {
		t.Fatal(err)
	}
	v, err := runScript(t.Context(), &vm, "check", `collected`)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Bool() {
		t.Error("WeakRef target dereferenced during top-level script evaluation was not collected in microtask")
	}
}

// TestFinalizationRegistrySharedToken checks the cleanup of many cells that share an unregister
// token, and that unregistering the token then removes the cells that are left.
func TestFinalizationRegistrySharedToken(t *testing.T) {
	n := 600000
	if testing.Short() {
		n = 60000
	}
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "setup", `
		var token = {}, kept = [], count = 0, sum = 0;
		var r = new FinalizationRegistry(h => { count++; sum += h; });
		for (let i = 0; i < `+strconv.Itoa(n)+`; i++) {
			let o = {};
			if (i % 3 === 0) kept.push(o);
			r.register(o, i, token);
		}
	`); err != nil {
		t.Fatal(err)
	}
	// The cleanup of all the cells finishes well within the timeout.
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	for {
		runtime.GC()
		if _, err := vm.AwaitJobs(ctx); err != nil {
			t.Fatalf("AwaitJobs: %v", err)
		}
		v, err := runScript(ctx, &vm, "count", `count`)
		if err != nil {
			t.Fatal(err)
		}
		if v.Float() == float64(2*n/3) {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if err := ctx.Err(); err != nil {
		t.Errorf("the cleanup ended after the deadline: %v", err)
	}
	// The sum does not fit in 32 bits.
	var want int64
	for i := range int64(n) {
		if i%3 != 0 {
			want += i
		}
	}
	v, err := runScript(ctx, &vm, "unregister", `[sum, r.unregister(token), r.unregister(token)].join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), strconv.FormatInt(want, 10)+",true,false"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestFinalizationRegistryMicrotasksAndThrow(t *testing.T) {
	t.Run("drains promise jobs and reports unhandled rejections", func(t *testing.T) {
		var vm ekuma.VM
		var rejected string
		vm.SetUnhandledRejection(func(_ context.Context, promise, reason ekuma.Value) {
			rejected = reason.String()
		})
		if _, err := runScript(t.Context(), &vm, "setup", `
			var cleanupRan = false, microtaskRan = false;
			var reg = new FinalizationRegistry(() => {
				cleanupRan = true;
				Promise.resolve().then(() => { microtaskRan = true; });
				Promise.reject("cleanup-rej");
			});
			reg.register({}, 1);
		`); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(10 * time.Second)
		for {
			runtime.GC()
			ok, err := vm.AwaitJobs(t.Context())
			if err != nil {
				t.Fatalf("AwaitJobs: %v", err)
			}
			if ok {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("AwaitJobs: no cleanup became pending")
			}
			time.Sleep(time.Millisecond)
		}
		v, err := runScript(t.Context(), &vm, "check", `[cleanupRan, microtaskRan].join()`)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := v.String(), "true,true"; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
		if rejected != "cleanup-rej" {
			t.Errorf("unhandled rejection: got %q, want %q", rejected, "cleanup-rej")
		}
	})

	t.Run("throwing cleanup does not abort remaining cleanups or fail caller", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(t.Context(), &vm, "setup", `
			var secondRan = false;
			var r1 = new FinalizationRegistry(() => { throw new Error("cleanup boom"); });
			var r2 = new FinalizationRegistry(() => { secondRan = true; });
			r1.register({}, 1);
			r2.register({}, 2);
		`); err != nil {
			t.Fatal(err)
		}
		s, err := vm.ParseScript(t.Context(), "eval", `1 + 1`)
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(10 * time.Second)
		for {
			runtime.GC()
			v, err := s.Evaluate(t.Context())
			if err != nil {
				t.Fatalf("Evaluate failed due to cleanup throw: %v", err)
			}
			if v.Int() != 2 {
				t.Fatalf("got %d, want 2", v.Int())
			}
			done, err := vm.Global().Get(t.Context(), "secondRan")
			if err != nil {
				t.Fatal(err)
			}
			if done.Bool() {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("second cleanup did not run")
			}
			time.Sleep(time.Millisecond)
		}
	})
}

// TestShortCircuitedDecoratorDropsReceiver tests that a decorator that an optional chain
// short-circuits does not keep the value of an earlier receiver as its own.
func TestShortCircuitedDecoratorDropsReceiver(t *testing.T) {
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "setup", `
		var ref;
		function use() {}
		function make() {
			return { m() { ref = new WeakRef(this); } };
		}
		function* gen(o) {
			// The receiver of m is left in the register that receives the receiver of the
			// first decorator.
			use(1, 2, make().m());
			class C {
				@(o?.dec) @(yield) b() {}
			}
		}
		var it = gen(null);
		it.next();
	`); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	v, err := runScript(t.Context(), &vm, "check", `String(ref.deref() === undefined)`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "true"; got != want {
		t.Errorf("collected receiver: got %s, want %s", got, want)
	}
}

func TestAwaitJobsWakesOnFinalizationRegistry(t *testing.T) {
	var vm ekuma.VM
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	sab, err := runScript(ctx, &vm, "sab.js", `new SharedArrayBuffer(4)`)
	if err != nil {
		t.Fatal(err)
	}
	if err := vm.Global().Set(ctx, "sab", sab); err != nil {
		t.Fatal(err)
	}
	if _, err := runScript(ctx, &vm, "setup.js", `
		var cleaned = false;
		const fr = new FinalizationRegistry(() => { cleaned = true; });
		(() => {
			fr.register({}, "held");
		})();
		Atomics.waitAsync(new Int32Array(sab), 0, 0);
	`); err != nil {
		t.Fatal(err)
	}

	stopGC := make(chan struct{})
	gcDone := make(chan struct{})
	go func() {
		defer close(gcDone)
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		for {
			runtime.GC()
			select {
			case <-stopGC:
				return
			case <-ticker.C:
			}
		}
	}()
	defer func() {
		close(stopGC)
		<-gcDone
	}()

	ran, err := vm.AwaitJobs(ctx)
	if err != nil {
		t.Fatalf("AwaitJobs: %v", err)
	}
	if !ran {
		t.Error("AwaitJobs reported no jobs ran")
	}
	cleaned, err := vm.Global().Get(ctx, "cleaned")
	if err != nil {
		t.Fatal(err)
	}
	if !cleaned.Bool() {
		t.Error("FinalizationRegistry cleanup did not run")
	}
}

func TestSharedDataBlockWaiterListReclaimedOnVMGC(t *testing.T) {
	ctx := t.Context()

	var owner ekuma.VM
	const numIndices = 10000
	sabVal, err := runScript(ctx, &owner, "sab.js", fmt.Sprintf(`new SharedArrayBuffer(%d)`, numIndices*4))
	if err != nil {
		t.Fatal(err)
	}
	blk := sabVal.SharedDataBlock()

	// Spawn short-lived VMs that register Atomics.waitAsync across many distinct byte offsets
	// and become unreachable without Atomics.notify, timeout, or Discard.
	const rounds = 4
	for range rounds {
		func() {
			var vm ekuma.VM
			if err := vm.Global().Set(ctx, "sab", blk); err != nil {
				t.Fatal(err)
			}
			if _, err := runScript(ctx, &vm, "wait.js", fmt.Sprintf(`
				const view = new Int32Array(sab);
				for (let i = 0; i < %d; i++) {
					Atomics.waitAsync(view, i, 0);
				}
			`, numIndices)); err != nil {
				t.Fatal(err)
			}
		}()
	}

	// Without any further Atomics calls on blk, GC of the dropped VMs must trigger the
	// per-agent cleanup and reclaim all waiter list entries on blk.
	deadline := time.Now().Add(10 * time.Second)
	for ekuma.SharedDataBlockWaiterListLen(blk) != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("waiter lists not reclaimed after VM GC: len = %d, want 0", ekuma.SharedDataBlockWaiterListLen(blk))
		}
		runtime.GC()
		time.Sleep(time.Millisecond)
	}
	runtime.KeepAlive(&owner)
}

func TestWaitAsyncUnreachableBlockReleasesRealm(t *testing.T) {
	runProbe := func(t *testing.T, withWait bool) {
		t.Helper()
		ctx := t.Context()
		var vm ekuma.VM

		// Run the setup in a helper function so the temporary realm and script leave the stack.
		func() {
			realm := vm.NewRealm()
			if err := realm.Global().Set(ctx, "other", vm.Global()); err != nil {
				t.Fatal(err)
			}
			src := `other.ref = new other.WeakRef(globalThis);`
			if withWait {
				src += ` Atomics.waitAsync(new Int32Array(new SharedArrayBuffer(4)), 0, 0);`
			}
			script, err := realm.ParseScript(ctx, "probe.js", src)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := script.Evaluate(ctx); err != nil {
				t.Fatal(err)
			}
		}()

		// Cross a job boundary and poll for eventual collection.
		deadline := time.Now().Add(10 * time.Second)
		for {
			runtime.GC()
			v, err := runScript(ctx, &vm, "check.js", `ref.deref() === undefined`)
			if err != nil {
				t.Fatal(err)
			}
			if v.Bool() {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("temporary realm was not collected (withWait=%t)", withWait)
			}
			time.Sleep(time.Millisecond)
		}
	}

	t.Run("ControlNoWait", func(t *testing.T) {
		runProbe(t, false)
	})
	t.Run("IndefiniteWaitAsync", func(t *testing.T) {
		runProbe(t, true)
	})
}

func TestWaitAsyncUnreachableBlockWakesAwaitJobs(t *testing.T) {
	var vm ekuma.VM
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	if _, err := runScript(ctx, &vm, "setup.js", `
		var settled = false;
		var p = Atomics.waitAsync(new Int32Array(new SharedArrayBuffer(4)), 0, 0).value;
		p.then(() => { settled = true; }, () => { settled = true; });
	`); err != nil {
		t.Fatal(err)
	}

	stopGC := make(chan struct{})
	gcDone := make(chan struct{})
	go func() {
		defer close(gcDone)
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		for {
			runtime.GC()
			select {
			case <-stopGC:
				return
			case <-ticker.C:
			}
		}
	}()
	defer func() {
		close(stopGC)
		<-gcDone
	}()

	ran, err := vm.AwaitJobs(ctx)
	if err != nil {
		t.Fatalf("AwaitJobs: %v", err)
	}
	if ran {
		t.Error("AwaitJobs = true, want false after orphan waiter release")
	}
	settled, err := vm.Global().Get(ctx, "settled")
	if err != nil {
		t.Fatal(err)
	}
	if settled.Bool() {
		t.Error("orphan waitAsync promise settled, want still pending")
	}
}

func TestWaitAsyncPreservesLiveAliasAndCrossVMNotification(t *testing.T) {
	t.Run("LiveAliasDroppedPromise", func(t *testing.T) {
		ctx := t.Context()
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "setup.js", `
			var sab = new SharedArrayBuffer(4);
			var results = [];
			Atomics.waitAsync(new Int32Array(sab), 0, 0).value.then(v => { results.push(v); });
		`); err != nil {
			t.Fatal(err)
		}
		for range 5 {
			runtime.GC()
			if _, err := runScript(ctx, &vm, "tick.js", `0`); err != nil {
				t.Fatal(err)
			}
		}
		v, err := runScript(ctx, &vm, "notify.js", `
			const n = Atomics.notify(new Int32Array(sab), 0, 1);
			n;
		`)
		if err != nil {
			t.Fatal(err)
		}
		if got := v.Int(); got != 1 {
			t.Errorf("Atomics.notify = %d, want 1", got)
		}
		res, err := runScript(ctx, &vm, "check.js", `results.join(",")`)
		if err != nil {
			t.Fatal(err)
		}
		if got := res.String(); got != "ok" {
			t.Errorf("results = %q, want %q", got, "ok")
		}
	})

	t.Run("CrossVMDroppedSABAndPromise", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		var waiter, notifier ekuma.VM

		sabVal, err := runScript(ctx, &notifier, "sab.js", `var sab = new SharedArrayBuffer(4); sab`)
		if err != nil {
			t.Fatal(err)
		}
		blk := sabVal.SharedDataBlock()
		if err := waiter.Global().Set(ctx, "tmpSab", blk); err != nil {
			t.Fatal(err)
		}
		if _, err := runScript(ctx, &waiter, "wait.js", `
			var results = [];
			Atomics.waitAsync(new Int32Array(tmpSab), 0, 0).value.then(v => { results.push(v); });
			tmpSab = null;
		`); err != nil {
			t.Fatal(err)
		}
		for range 5 {
			runtime.GC()
			if _, err := runScript(ctx, &waiter, "tick.js", `0`); err != nil {
				t.Fatal(err)
			}
		}
		n, err := runScript(ctx, &notifier, "notify.js", `Atomics.notify(new Int32Array(sab), 0, 1)`)
		if err != nil {
			t.Fatal(err)
		}
		if got := n.Int(); got != 1 {
			t.Errorf("Atomics.notify = %d, want 1", got)
		}
		ran, err := waiter.AwaitJobs(ctx)
		if err != nil {
			t.Fatalf("AwaitJobs: %v", err)
		}
		if !ran {
			t.Error("AwaitJobs = false, want true")
		}
		res, err := runScript(ctx, &waiter, "check.js", `results.join(",")`)
		if err != nil {
			t.Fatal(err)
		}
		if got := res.String(); got != "ok" {
			t.Errorf("results = %q, want %q", got, "ok")
		}
	})
}

func TestWaitAsyncFiniteTimeoutAfterBlockCollection(t *testing.T) {
	for _, tc := range []struct {
		name      string
		timeoutJS string
		advance   func(time.Time) time.Time
	}{
		{
			name:      "Short",
			timeoutJS: "50",
			advance:   func(t time.Time) time.Time { return t.Add(time.Second) },
		},
		{
			name:      "LongBeyondDuration",
			timeoutJS: "1e13",
			advance:   func(t time.Time) time.Time { return t.AddDate(500, 0, 0) },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			var vm ekuma.VM
			now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			vm.SetClock(func() time.Time { return now })

			if _, err := runScript(ctx, &vm, "setup.js", fmt.Sprintf(`
				var results = [];
				Atomics.waitAsync(new Int32Array(new SharedArrayBuffer(4)), 0, 0, %s).value.then(v => {
					results.push(v);
				});
			`, tc.timeoutJS)); err != nil {
				t.Fatal(err)
			}

			// Trigger GC before the deadline so the backing SharedDataBlock can be collected.
			for range 5 {
				runtime.GC()
				if _, err := runScript(ctx, &vm, "tick.js", `0`); err != nil {
					t.Fatal(err)
				}
			}

			now = tc.advance(now)
			ran, err := vm.AwaitJobs(ctx)
			if err != nil {
				t.Fatalf("AwaitJobs: %v", err)
			}
			if !ran {
				t.Error("AwaitJobs = false, want true")
			}
			res, err := runScript(ctx, &vm, "check.js", `results.join(",")`)
			if err != nil {
				t.Fatal(err)
			}
			if got := res.String(); got != "timed-out" {
				t.Errorf("results = %q, want %q", got, "timed-out")
			}
		})
	}
}

func TestWaitAsyncClaimedNotificationWinsOnce(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	var waiter, notifier ekuma.VM
	now := time.Unix(1_000_000, 0)
	waiter.SetClock(func() time.Time { return now })

	func() {
		sabVal, err := runScript(ctx, &notifier, "sab.js", `new SharedArrayBuffer(4)`)
		if err != nil {
			t.Fatal(err)
		}
		blk := sabVal.SharedDataBlock()
		if err := waiter.Global().Set(ctx, "tmpSab", blk); err != nil {
			t.Fatal(err)
		}
		if _, err := runScript(ctx, &waiter, "wait.js", `
			var results = [];
			Atomics.waitAsync(new Int32Array(tmpSab), 0, 0, 50).value.then(v => { results.push(v); });
			tmpSab = null;
		`); err != nil {
			t.Fatal(err)
		}
		if err := notifier.Global().Set(ctx, "tmpSab", blk); err != nil {
			t.Fatal(err)
		}
		n, err := runScript(ctx, &notifier, "notify.js", `
			const n = Atomics.notify(new Int32Array(tmpSab), 0, 1);
			tmpSab = null;
			n;
		`)
		if err != nil {
			t.Fatal(err)
		}
		if got := n.Int(); got != 1 {
			t.Errorf("Atomics.notify = %d, want 1", got)
		}
	}()

	runtime.GC()
	now = now.Add(time.Second)
	ran, err := waiter.AwaitJobs(ctx)
	if err != nil {
		t.Fatalf("AwaitJobs: %v", err)
	}
	if !ran {
		t.Error("AwaitJobs = false, want true")
	}
	res, err := runScript(ctx, &waiter, "check.js", `results.join(",")`)
	if err != nil {
		t.Fatal(err)
	}
	if got := res.String(); got != "ok" {
		t.Errorf("results = %q, want %q", got, "ok")
	}
}

func TestDisposableStackReentrantDisposeReleasesResource(t *testing.T) {
	t.Run("Sync", func(t *testing.T) {
		ctx := t.Context()
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "setup.js", `
			var s = new DisposableStack();
			var priorDisposed = 0;
			s.defer(() => { priorDisposed++; });
			var wr;
			var sameRef = false;
			(function() {
				var r = {
					get [Symbol.dispose]() {
						s.dispose();
						return function() {};
					},
				};
				wr = new WeakRef(r);
				sameRef = (s.use(r) === r);
			})();
			s.dispose();
		`); err != nil {
			t.Fatal(err)
		}

		v, err := runScript(ctx, &vm, "state.js", `[sameRef, s.disposed, priorDisposed].join(",")`)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := v.String(), "true,true,1"; got != want {
			t.Errorf("state = %q, want %q", got, want)
		}

		var collected bool
		for range 20 {
			runtime.GC()
			v, err := runScript(ctx, &vm, "deref.js", `wr.deref() === undefined`)
			if err != nil {
				t.Fatal(err)
			}
			if v.Bool() {
				collected = true
				break
			}
			time.Sleep(time.Millisecond)
		}
		if !collected {
			t.Error("resource r was not collected while disposed DisposableStack stayed reachable")
		}
		v, err = runScript(ctx, &vm, "keep.js", `s.disposed`)
		if err != nil {
			t.Fatal(err)
		}
		if !v.Bool() {
			t.Error("s.disposed = false, want true")
		}
	})

	t.Run("Async", func(t *testing.T) {
		ctx := t.Context()
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "setup.js", `
			var s = new AsyncDisposableStack();
			var wr;
			var sameRef = false;
			var disposedDone = false;
			var secondDone = false;
			var rDisposed = 0;
			(function() {
				var r = {
					get [Symbol.asyncDispose]() {
						s.disposeAsync().then(v => {
							disposedDone = (v === undefined);
						});
						return function() { rDisposed++; };
					},
				};
				wr = new WeakRef(r);
				sameRef = (s.use(r) === r);
			})();
			s.disposeAsync().then(v => {
				secondDone = (v === undefined);
			});
		`); err != nil {
			t.Fatal(err)
		}

		v, err := runScript(ctx, &vm, "state.js", `[sameRef, s.disposed, rDisposed, disposedDone, secondDone].join(",")`)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := v.String(), "true,true,0,true,true"; got != want {
			t.Errorf("state = %q, want %q", got, want)
		}

		var collected bool
		for range 20 {
			runtime.GC()
			v, err := runScript(ctx, &vm, "deref.js", `wr.deref() === undefined`)
			if err != nil {
				t.Fatal(err)
			}
			if v.Bool() {
				collected = true
				break
			}
			time.Sleep(time.Millisecond)
		}
		if !collected {
			t.Error("resource r was not collected while disposed AsyncDisposableStack stayed reachable")
		}
		v, err = runScript(ctx, &vm, "keep.js", `s.disposed`)
		if err != nil {
			t.Fatal(err)
		}
		if !v.Bool() {
			t.Error("s.disposed = false, want true")
		}
	})

	t.Run("ReentrantMove", func(t *testing.T) {
		ctx := t.Context()
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "move.js", `
			var syncMoved;
			var syncCalled = 0;
			var s = new DisposableStack();
			var r = {
				get [Symbol.dispose]() {
					syncMoved = s.move();
					return function() { syncCalled++; };
				},
			};
			var syncSame = (s.use(r) === r);
			syncMoved.dispose();

			var asyncMoved;
			var asyncCalled = 0;
			var a = new AsyncDisposableStack();
			var ar = {
				get [Symbol.asyncDispose]() {
					asyncMoved = a.move();
					return function() { asyncCalled++; };
				},
			};
			var asyncSame = (a.use(ar) === ar);
			var asyncDone = false;
			asyncMoved.disposeAsync().then(() => { asyncDone = true; });
		`); err != nil {
			t.Fatal(err)
		}
		v, err := runScript(ctx, &vm, "check.js", `[syncSame, s.disposed, syncMoved.disposed, syncCalled, asyncSame, a.disposed, asyncMoved.disposed, asyncCalled, asyncDone].join(",")`)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := v.String(), "true,true,true,1,true,true,true,1,true"; got != want {
			t.Errorf("reentrant move = %q, want %q", got, want)
		}
	})

	t.Run("ErrorPropagation", func(t *testing.T) {
		ctx := t.Context()
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "err.js", `
			var s = new DisposableStack();
			var syncErr = new Error("sync-boom");
			s.defer(() => { throw syncErr; });
			var caughtSync = null;
			try {
				s.use({
					get [Symbol.dispose]() {
						s.dispose();
						return function() {};
					},
				});
			} catch (e) {
				caughtSync = e;
			}
			var syncSecondOk = (s.dispose() === undefined);

			var a = new AsyncDisposableStack();
			var asyncErr = new Error("async-boom");
			a.defer(() => { throw asyncErr; });
			var caughtAsync = null;
			var asyncSecondOk = false;
			a.use({
				get [Symbol.asyncDispose]() {
					a.disposeAsync().catch(e => { caughtAsync = e; });
					return function() {};
				},
			});
			a.disposeAsync().then(v => { asyncSecondOk = (v === undefined); });
		`); err != nil {
			t.Fatal(err)
		}
		v, err := runScript(ctx, &vm, "check.js", `[caughtSync === syncErr, s.disposed, syncSecondOk, caughtAsync === asyncErr, a.disposed, asyncSecondOk].join(",")`)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := v.String(), "true,true,true,true,true,true"; got != want {
			t.Errorf("error propagation = %q, want %q", got, want)
		}
	})
}

// TestBranchingTransitionReleasesDeadSymbolKey verifies that an idle live parent shape's
// branching transition table does not retain a dead unregistered Symbol key after the child
// shape and symbol become unreachable, both on promotion from only to rest and on later inserts.
func TestBranchingTransitionReleasesDeadSymbolKey(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	if _, err := runScript(ctx, &vm, "setup.js", `
		const wm = new WeakMap();
		const witnesses = [];

		// Case 1: ephemeral Symbol is the sole transition, then promoted into rest by an anchor child.
		const parent1 = Object.create(null);
		let anchor1;
		(() => {
			const sym = Symbol("promoted");
			const w = {};
			wm.set(sym, w);
			witnesses.push(new WeakRef(w));
			const child = Object.create(parent1);
			child[sym] = 1;
			anchor1 = Object.create(parent1);
			anchor1.anchor = 10;
		})();

		// Case 2: anchor child is the sole transition, then ephemeral Symbol triggers promotion to rest,
		// and a second ephemeral Symbol is inserted directly into rest.
		const parent2 = Object.create(null);
		const anchor2 = Object.create(parent2);
		anchor2.anchor = 20;
		(() => {
			for (const label of ["second", "third"]) {
				const sym = Symbol(label);
				const w = {};
				wm.set(sym, w);
				witnesses.push(new WeakRef(w));
				const child = Object.create(parent2);
				child[sym] = 2;
			}
		})();
	`); err != nil {
		t.Fatal(err)
	}

	const want = "true,true,true"
	var got string
	for range 20 {
		runtime.GC()
		v, err := runScript(ctx, &vm, "check.js", `witnesses.map(r => r.deref() === undefined).join()`)
		if err != nil {
			t.Fatal(err)
		}
		got = v.String()
		if got == want {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if got != want {
		t.Errorf("dead symbol witnesses collected (promoted, second, third): got %s, want %s", got, want)
	}

	// Verify live transitions, flag distinctions, and deletion still work on the idle parents.
	v, err := runScript(ctx, &vm, "verify.js", `
		const liveSym = Symbol("live");
		const a = Object.create(parent2);
		a[liveSym] = 1;
		const b = Object.create(parent2);
		Object.defineProperty(b, liveSym, { value: 2, enumerable: false, writable: true, configurable: true });
		const d = Object.create(parent2);
		d.anchor = 3;
		d[liveSym] = 4;
		delete d.anchor;
		[
			anchor1.anchor === 10,
			anchor2.anchor === 20,
			a[liveSym] === 1,
			Object.getOwnPropertyDescriptor(a, liveSym).enumerable === true,
			b[liveSym] === 2,
			Object.getOwnPropertyDescriptor(b, liveSym).enumerable === false,
			!("anchor" in d) && d[liveSym] === 4,
		].every(Boolean);
	`)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Bool() {
		t.Error("live transitions, property flag distinctions, or deletion failed after dead key collection")
	}
}
