// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"
	"weak"

	"github.com/hajimehoshi/ekuma"
)

func waitWeakCollected[T any](t *testing.T, wp weak.Pointer[T], label string) {
	t.Helper()
	for range 30 {
		runtime.GC()
		if wp.Value() == nil {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Errorf("%s: value was not garbage-collected", label)
}

func TestDatetimeLoadedZonesNoRetention(t *testing.T) {
	ctx := t.Context()
	var wp weak.Pointer[ekuma.VM]
	func() {
		vm := new(ekuma.VM)
		wp = weak.Make(vm)
		if _, err := runScript(ctx, vm, "tz.js", `
			const tz = ("asia" + "/" + "tokyo");
			Temporal.Now.zonedDateTimeISO(tz);
			const huge = "x".repeat(2 * 1024 * 1024) + "2024-01-01T00:00:00+09:00[Asia/Tokyo]";
			Temporal.ZonedDateTime.from(huge.slice(2 * 1024 * 1024));
		`); err != nil {
			t.Fatal(err)
		}
	}()
	waitWeakCollected(t, wp, "datetime.loadedZones")
}

func TestIntlCachesNoRetention(t *testing.T) {
	ctx := t.Context()
	var wp weak.Pointer[ekuma.VM]
	func() {
		vm := new(ekuma.VM)
		wp = weak.Make(vm)
		if _, err := runScript(ctx, vm, "intl.js", `
			const pad = "x".repeat(1024 * 1024);
			const loc = (pad + "en-US-u-ca-gregory-nu-latn").slice(pad.length);
			const style = ("long" + "Offset").slice(0, 10);
			const narrowSym = ("narrow" + "Symbol").slice(0, 12);
			const scientific = ("scien" + "tific").slice(0, 10);
			const currency = (pad + "USD").slice(pad.length);

			new Intl.DateTimeFormat(loc, {
				year: "numeric",
				month: ("nume" + "ric").slice(0, 7),
				day: ("2-di" + "git").slice(0, 7),
				timeZoneName: style,
				timeZone: (pad + "Asia/Tokyo").slice(pad.length),
			}).format(0);
			new Intl.DateTimeFormat(loc, {
				dateStyle: ("medi" + "um").slice(0, 6),
				timeStyle: ("medi" + "um").slice(0, 6),
			}).format(0);
			new Intl.NumberFormat(loc, {
				style: ("curr" + "ency").slice(0, 8),
				currency: currency,
				currencyDisplay: narrowSym,
				notation: scientific,
			}).format(12345.67);
			new Intl.RelativeTimeFormat(loc, {
				style: ("narr" + "ow").slice(0, 6),
				numeric: ("alwa" + "ys").slice(0, 6),
			}).format(-1, "day");
			new Intl.ListFormat(loc, {
				type: ("conj" + "unction").slice(0, 11),
				style: ("narr" + "ow").slice(0, 6),
			}).format(["a", "b"]);
			new Intl.PluralRules(loc, {
				type: ("ordi" + "nal").slice(0, 7),
			}).select(3);
			new Intl.Collator(loc, {
				usage: ("sear" + "ch").slice(0, 6),
				sensitivity: ("vari" + "ant").slice(0, 7),
			}).compare("a", "b");
			new Intl.DisplayNames(loc, {
				type: ("lang" + "uage").slice(0, 8),
				style: ("narr" + "ow").slice(0, 6),
			}).of("en");
			new Intl.DurationFormat(loc, {
				style: ("digi" + "tal").slice(0, 7),
			}).format({ hours: 1, minutes: 2 });
		`); err != nil {
			t.Fatal(err)
		}
	}()
	waitWeakCollected(t, wp, "Intl process-wide caches")
}

func TestRegExpPropertyCacheNoRetention(t *testing.T) {
	ctx := t.Context()
	var wp weak.Pointer[ekuma.VM]
	func() {
		vm := new(ekuma.VM)
		wp = weak.Make(vm)
		src := "/* " + strings.Repeat("a", 1024*1024) + " */\n" +
			`/\p{Basic_Emoji}/v.test("😀"); /\p{General_Category=Letter}/u.test("A");`
		if _, err := runScript(ctx, vm, "props.js", src); err != nil {
			t.Fatal(err)
		}
	}()
	waitWeakCollected(t, wp, "regexp property caches")
}

func TestIndexStringsNoRealmRetention(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	var refs []weak.Pointer[ekuma.Realm]
	for batch := range 4 {
		func() {
			r := vm.NewRealm()
			refs = append(refs, weak.Make(r))
			start := 10 + batch*256
			end := min(1024, start+256)
			src := fmt.Sprintf(`
				const obj = {};
				for (let i = %d; i < %d; i++) obj[i] = 1;
				Object.keys(obj).length;
			`, start, end)
			if _, err := runScriptInRealm(ctx, r, "idx.js", src); err != nil {
				t.Fatal(err)
			}
		}()
	}
	for i, wp := range refs {
		waitWeakCollected(t, wp, fmt.Sprintf("Space.indexStrings realm %d", i))
	}
	runtime.KeepAlive(&vm)
}

func TestCrossRealmSliceNoRetention(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	r1 := vm.NewRealm()
	var wp weak.Pointer[ekuma.Realm]
	var sliced ekuma.Value
	func() {
		r2 := vm.NewRealm()
		wp = weak.Make(r2)
		v, err := runScriptInRealm(ctx, r2, "r2.js", `"a".repeat(100) + "b".repeat(100)`)
		if err != nil {
			t.Fatal(err)
		}
		if err := r1.Global().Set(ctx, "foreignStr", v); err != nil {
			t.Fatal(err)
		}
		sliced, err = runScriptInRealm(ctx, r1, "r1.js", `
			const res = foreignStr.slice(1, 101);
			foreignStr = null;
			res;
		`)
		if err != nil {
			t.Fatal(err)
		}
	}()
	waitWeakCollected(t, wp, "cross-realm slice")
	if got := sliced.String(); len(got) != 100 {
		t.Errorf("len(sliced) = %d, want 100", len(got))
	}
	runtime.KeepAlive(r1)
	runtime.KeepAlive(sliced)
}

func TestMatchResultShapesNoRealmRetention(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	var wp weak.Pointer[ekuma.Realm]
	func() {
		r := vm.NewRealm()
		wp = weak.Make(r)
		if _, err := runScriptInRealm(ctx, r, "exec.js", `
			/(a)(b)/.exec("ab");
			/(a)(b)/d.exec("ab");
		`); err != nil {
			t.Fatal(err)
		}
	}()
	waitWeakCollected(t, wp, "RealmPart.matchResultShapes")
	runtime.KeepAlive(&vm)
}

func TestModuleSourceAndHostNamesNoRetention(t *testing.T) {
	ctx := t.Context()

	t.Run("EvaluatedModule", func(t *testing.T) {
		var vm ekuma.VM
		vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
			return vm.NewSyntheticModule(req.Specifier, map[string]ekuma.Value{
				"depVal": vm.ValueOf(1),
			}), nil
		})
		var wp weak.Pointer[byte]
		var exportedFn, ns ekuma.Value
		func() {
			src := `import { depVal } from "dep.mjs" with { type: "js" };
export { depVal as reexported };
export const x = depVal + 1;
export function small() { return x; }
// ` + strings.Repeat("a", 2<<20)
			wp = weak.Make(unsafe.StringData(src))
			m, err := vm.ParseModule(ctx, "big.mjs", src)
			if err != nil {
				t.Fatalf("ParseModule: %v", err)
			}
			if _, err := m.Evaluate(ctx); err != nil {
				t.Fatalf("Evaluate: %v", err)
			}
			var err2 error
			ns, err2 = m.Namespace(ctx)
			if err2 != nil {
				t.Fatalf("Namespace: %v", err2)
			}
			exportedFn, err2 = ns.Get(ctx, "small")
			if err2 != nil {
				t.Fatalf("Get(small): %v", err2)
			}
		}()
		waitWeakCollected(t, wp, "evaluated Module source buffer")
		got, err := exportedFn.Invoke(ctx)
		if err != nil || got.Int() != 2 {
			t.Errorf("small() = (%v, %v), want (2, nil)", got, err)
		}
		runtime.KeepAlive(&vm)
		runtime.KeepAlive(ns)
		runtime.KeepAlive(exportedFn)
	})

	t.Run("UnboundModule", func(t *testing.T) {
		var vm ekuma.VM
		var wp weak.Pointer[byte]
		var ns ekuma.Value
		func() {
			src := `export const answer = 42;
export function getAnswer() { return answer; }
// ` + strings.Repeat("b", 2<<20)
			wp = weak.Make(unsafe.StringData(src))
			u, err := ekuma.ParseUnboundModule(ctx, "unbound.mjs", src)
			if err != nil {
				t.Fatalf("ParseUnboundModule: %v", err)
			}
			m := vm.BindModule(u)
			if _, err := m.Evaluate(ctx); err != nil {
				t.Fatalf("Evaluate: %v", err)
			}
			ns, err = m.Namespace(ctx)
			if err != nil {
				t.Fatalf("Namespace: %v", err)
			}
		}()
		waitWeakCollected(t, wp, "UnboundModule source buffer after evaluation")
		got, err := ns.Get(ctx, "answer")
		if err != nil || got.Int() != 42 {
			t.Errorf("answer = (%v, %v), want (42, nil)", got, err)
		}
		runtime.KeepAlive(&vm)
		runtime.KeepAlive(ns)
	})

	t.Run("HostNames", func(t *testing.T) {
		var vm ekuma.VM
		var weaks []weak.Pointer[byte]
		makeSlicedName := func(prefix string) string {
			big := prefix + strings.Repeat("z", 64<<10)
			weaks = append(weaks, weak.Make(unsafe.StringData(big)))
			return big[:len(prefix)]
		}

		var keepScript *ekuma.Script
		var keepUnboundScript *ekuma.UnboundScript
		var keepMod, keepJSONMod, keepSynthMod, keepDefSynthMod *ekuma.Module
		var keepUnboundMod *ekuma.UnboundModule
		var keepFn ekuma.Value
		func() {
			var err error
			keepScript, err = vm.ParseScript(ctx, makeSlicedName("script.js"), "1 + 1")
			if err != nil {
				t.Fatalf("ParseScript: %v", err)
			}
			keepUnboundScript, err = ekuma.ParseUnboundScript(ctx, makeSlicedName("unbound.js"), "1 + 1")
			if err != nil {
				t.Fatalf("ParseUnboundScript: %v", err)
			}
			keepMod, err = vm.ParseModule(ctx, makeSlicedName("mod.mjs"), "export const v = 1;")
			if err != nil {
				t.Fatalf("ParseModule: %v", err)
			}
			keepUnboundMod, err = ekuma.ParseUnboundModule(ctx, makeSlicedName("umod.mjs"), "export const v = 1;")
			if err != nil {
				t.Fatalf("ParseUnboundModule: %v", err)
			}
			keepJSONMod, err = vm.ParseJSONModule(ctx, makeSlicedName("data.json"), `{"a":1}`)
			if err != nil {
				t.Fatalf("ParseJSONModule: %v", err)
			}
			keepSynthMod = vm.NewSyntheticModule(makeSlicedName("synth.mjs"), map[string]ekuma.Value{
				makeSlicedName("exp"): vm.ValueOf(7),
			})
			keepDefSynthMod = vm.NewDefaultExportSyntheticModule(makeSlicedName("def.mjs"), vm.ValueOf(8))
			keepFn = vm.FuncOf(makeSlicedName("myFn"), func(_ context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
				return nil, nil
			})
		}()

		for i, wp := range weaks {
			waitWeakCollected(t, wp, fmt.Sprintf("host name buffer %d", i))
		}
		runtime.KeepAlive(&vm)
		runtime.KeepAlive(keepScript)
		runtime.KeepAlive(keepUnboundScript)
		runtime.KeepAlive(keepMod)
		runtime.KeepAlive(keepUnboundMod)
		runtime.KeepAlive(keepJSONMod)
		runtime.KeepAlive(keepSynthMod)
		runtime.KeepAlive(keepDefSynthMod)
		runtime.KeepAlive(keepFn)
	})
}

func TestIntlLocaleNoRetention(t *testing.T) {
	ctx := t.Context()

	t.Run("ForeignRealmTag", func(t *testing.T) {
		var vm ekuma.VM
		r1 := vm.NewRealm()
		var wp weak.Pointer[ekuma.Realm]
		var loc ekuma.Value
		func() {
			r2 := vm.NewRealm()
			wp = weak.Make(r2)
			tag, err := runScriptInRealm(ctx, r2, "tag.js", `("0en-us-u-ca-gregory").slice(1)`)
			if err != nil {
				t.Fatal(err)
			}
			if err := r1.Global().Set(ctx, "foreignTag", tag); err != nil {
				t.Fatal(err)
			}
			loc, err = runScriptInRealm(ctx, r1, "loc.js", `
				const l = new Intl.Locale(foreignTag);
				foreignTag = null;
				l;
			`)
			if err != nil {
				t.Fatal(err)
			}
		}()
		waitWeakCollected(t, wp, "Intl.Locale foreign realm tag")
		got, err := loc.Call(ctx, "toString")
		if err != nil || got.String() != "en-US-u-ca-gregory" {
			t.Errorf("loc.toString() = (%q, %v), want (%q, nil)", got.String(), err, "en-US-u-ca-gregory")
		}
		runtime.KeepAlive(r1)
		runtime.KeepAlive(loc)
	})

	t.Run("OversizedBackingBuffer", func(t *testing.T) {
		var vm ekuma.VM
		var wpSlice, wpOverridden weak.Pointer[byte]
		var locSlice, locOverridden ekuma.Value
		func() {
			huge := "en-us-u-ca-gregory" + strings.Repeat("x", 2<<20)
			wpSlice = weak.Make(unsafe.StringData(huge))
			if err := vm.Global().Set(ctx, "slicedTag", vm.ValueOf(huge[:18])); err != nil {
				t.Fatal(err)
			}
			var err error
			locSlice, err = runScript(ctx, &vm, "slice.js", `(() => {
				const l = new Intl.Locale(slicedTag);
				slicedTag = null;
				return l;
			})()`)
			if err != nil {
				t.Fatal(err)
			}

			// Huge extension value overridden via options: canonical tag is tiny.
			hugeExt := "en-us-u-ca-" + strings.Repeat("aaaaaaaa-", 16<<10) + "aaaaaaaa"
			wpOverridden = weak.Make(unsafe.StringData(hugeExt))
			if err := vm.Global().Set(ctx, "hugeExtTag", vm.ValueOf(hugeExt)); err != nil {
				t.Fatal(err)
			}
			locOverridden, err = runScript(ctx, &vm, "override.js", `(() => {
				const l = new Intl.Locale(hugeExtTag, { calendar: "gregory" });
				hugeExtTag = null;
				return l;
			})()`)
			if err != nil {
				t.Fatal(err)
			}
		}()
		waitWeakCollected(t, wpSlice, "Intl.Locale sliced Go string buffer")
		waitWeakCollected(t, wpOverridden, "Intl.Locale overridden extension buffer")
		if got, err := locSlice.Call(ctx, "toString"); err != nil || got.String() != "en-US-u-ca-gregory" {
			t.Errorf("locSlice.toString() = (%q, %v), want (%q, nil)", got.String(), err, "en-US-u-ca-gregory")
		}
		if got, err := locOverridden.Call(ctx, "toString"); err != nil || got.String() != "en-US-u-ca-gregory" {
			t.Errorf("locOverridden.toString() = (%q, %v), want (%q, nil)", got.String(), err, "en-US-u-ca-gregory")
		}
		runtime.KeepAlive(&vm)
		runtime.KeepAlive(locSlice)
		runtime.KeepAlive(locOverridden)
	})

	t.Run("KeywordGettersNoRetention", func(t *testing.T) {
		var vm ekuma.VM
		var wpTag weak.Pointer[byte]
		var cal, cals0 ekuma.Value
		func() {
			res, err := runScript(ctx, &vm, "kw.js", `(() => {
				const tag = "en-u-ca-islamic-civil-x-" + "aaaaaaaa-".repeat(32 * 1024) + "aaaaaaaa";
				const loc = new Intl.Locale(tag);
				return [loc.toString(), loc.calendar, loc.getCalendars()[0]];
			})()`)
			if err != nil {
				t.Fatal(err)
			}
			tagVal, err := res.Get(ctx, "0")
			if err != nil {
				t.Fatal(err)
			}
			cal, err = res.Get(ctx, "1")
			if err != nil {
				t.Fatal(err)
			}
			cals0, err = res.Get(ctx, "2")
			if err != nil {
				t.Fatal(err)
			}
			wpTag = weak.Make(ekuma.RawStringData(tagVal))
			runtime.KeepAlive(tagVal)
		}()
		waitWeakCollected(t, wpTag, "Intl.Locale canonical tag retained by keyword getter")
		if got := cal.String(); got != "islamic-civil" {
			t.Errorf("calendar = %q, want %q", got, "islamic-civil")
		}
		if got := cals0.String(); got != "islamic-civil" {
			t.Errorf("getCalendars()[0] = %q, want %q", got, "islamic-civil")
		}
		runtime.KeepAlive(&vm)
		runtime.KeepAlive(cal)
		runtime.KeepAlive(cals0)
	})
}

func TestPropCacheForeignPrototypeChainsNoRetention(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()

	if _, err := runScript(ctx, &vm, "setup.js", `
		function readOwn(o) { return o.x; }
		function readAbsent(o) { return o.missing; }
		function writeOwn(o, v) { o.x = v; }
		function addProp(o, v) { o.added = v; }
		function Simple(a) { this.a = a; }
		function makeSimple(proto) {
			Simple.prototype = proto;
			return new Simple(7);
		}
		function Forward() { this.init.apply(this, arguments); }
		function initMethod(a) { this.a = a; }
		function makeForward(proto) {
			Forward.prototype = proto;
			return new Forward(9);
		}
	`); err != nil {
		t.Fatal(err)
	}
	readOwn, err := vm.Global().Get(ctx, "readOwn")
	if err != nil {
		t.Fatal(err)
	}
	readAbsent, err := vm.Global().Get(ctx, "readAbsent")
	if err != nil {
		t.Fatal(err)
	}
	writeOwn, err := vm.Global().Get(ctx, "writeOwn")
	if err != nil {
		t.Fatal(err)
	}
	addProp, err := vm.Global().Get(ctx, "addProp")
	if err != nil {
		t.Fatal(err)
	}
	makeSimple, err := vm.Global().Get(ctx, "makeSimple")
	if err != nil {
		t.Fatal(err)
	}
	makeForward, err := vm.Global().Get(ctx, "makeForward")
	if err != nil {
		t.Fatal(err)
	}
	initMethod, err := vm.Global().Get(ctx, "initMethod")
	if err != nil {
		t.Fatal(err)
	}

	const numRealms = 4
	var weaks []weak.Pointer[byte]
	func() {
		for _, hops := range []int{1, 2} {
			for i := range numRealms {
				r2 := vm.NewRealm()
				buf := make([]byte, 64<<10)
				weaks = append(weaks, weak.Make(&buf[0]))
				if err := r2.Global().Set(ctx, "sentinel", r2.NewArrayBuffer(buf)); err != nil {
					t.Fatal(err)
				}
				if err := r2.Global().Set(ctx, "initMethod", initMethod); err != nil {
					t.Fatal(err)
				}
				foreignProto, err := runScriptInRealm(ctx, r2, "proto.js", `({ init: initMethod })`)
				if err != nil {
					t.Fatal(err)
				}
				if err := vm.Global().Set(ctx, "fp", foreignProto); err != nil {
					t.Fatal(err)
				}
				var obj, proto ekuma.Value
				if hops == 1 {
					obj, err = runScript(ctx, &vm, "one_hop.js", `Object.assign(Object.create(fp), { x: 10 })`)
					proto = foreignProto
				} else {
					proto, err = runScript(ctx, &vm, "two_hop_proto.js", `Object.create(fp)`)
					if err == nil {
						if err = vm.Global().Set(ctx, "mp", proto); err != nil {
							t.Fatal(err)
						}
						obj, err = runScript(ctx, &vm, "two_hop.js", `Object.assign(Object.create(mp), { x: 10 })`)
					}
				}
				if err != nil {
					t.Fatalf("hops=%d realm=%d setup: %v", hops, i, err)
				}
				got, err := readOwn.Invoke(ctx, obj)
				if err != nil || got.Int() != 10 {
					t.Fatalf("readOwn(hops=%d, realm=%d) = (%v, %v), want (10, nil)", hops, i, got, err)
				}
				if _, err := readAbsent.Invoke(ctx, obj); err != nil {
					t.Fatalf("readAbsent: %v", err)
				}
				if _, err := writeOwn.Invoke(ctx, obj, 20); err != nil {
					t.Fatalf("writeOwn: %v", err)
				}
				if _, err := addProp.Invoke(ctx, obj, 30); err != nil {
					t.Fatalf("addProp: %v", err)
				}
				sInst, err := makeSimple.Invoke(ctx, proto)
				if err != nil {
					t.Fatalf("makeSimple: %v", err)
				}
				if a, err := sInst.Get(ctx, "a"); err != nil || a.Int() != 7 {
					t.Fatalf("Simple.a = (%v, %v), want (7, nil)", a, err)
				}
				fInst, err := makeForward.Invoke(ctx, proto)
				if err != nil {
					t.Fatalf("makeForward: %v", err)
				}
				if a, err := fInst.Get(ctx, "a"); err != nil || a.Int() != 9 {
					t.Fatalf("Forward.a = (%v, %v), want (9, nil)", a, err)
				}
			}
		}
		if _, err := runScript(ctx, &vm, "cleanup.js", `
			fp = null;
			mp = null;
			Simple.prototype = {};
			Forward.prototype = {};
		`); err != nil {
			t.Fatal(err)
		}
	}()

	for i, wp := range weaks {
		waitWeakCollected(t, wp, fmt.Sprintf("foreign prototype chain realm %d", i))
	}
	runtime.KeepAlive(&vm)
	runtime.KeepAlive(readOwn)
	runtime.KeepAlive(readAbsent)
	runtime.KeepAlive(writeOwn)
	runtime.KeepAlive(addProp)
	runtime.KeepAlive(makeSimple)
	runtime.KeepAlive(makeForward)
	runtime.KeepAlive(initMethod)
}

func TestRegExpSplitFlagsBackingLenPreserved(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	var wpBig weak.Pointer[byte]
	var kept ekuma.Value
	func() {
		res, err := runScript(ctx, &vm, "split_flags.js", `(() => {
			const big = "y" + "a".repeat((1 << 20) - 1);
			// 300 KiB > 25% of 1 MiB, so flags stays a sliceText with backingLen = 1 MiB.
			const flags = big.slice(0, 300 * 1024);
			let captured;
			const rx = {
				constructor: {
					[Symbol.species]: function(_r, f) {
						// 100 KiB * 4 > 300 KiB, so slicing only detaches if backingLen = 1 MiB was preserved.
						captured = f.slice(0, 100 * 1024);
						return { exec() { return null; } };
					},
				},
				get flags() { return flags; },
			};
			RegExp.prototype[Symbol.split].call(rx, "hello");
			return [big, captured];
		})()`)
		if err != nil {
			t.Fatal(err)
		}
		bigVal, err := res.Get(ctx, "0")
		if err != nil {
			t.Fatal(err)
		}
		kept, err = res.Get(ctx, "1")
		if err != nil {
			t.Fatal(err)
		}
		wpBig = weak.Make(ekuma.RawStringData(bigVal))
		runtime.KeepAlive(bigVal)
	}()
	waitWeakCollected(t, wpBig, "big string retained via RegExp[Symbol.split] flags slice")
	if got := len(kept.String()); got != 100*1024 {
		t.Errorf("len(captured) = %d, want %d", got, 100*1024)
	}
	runtime.KeepAlive(&vm)
	runtime.KeepAlive(kept)
}

func TestFunctionNameNoSourceRetention(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source string
		module bool
	}{
		{
			name:   "ClassDeclaration",
			source: `class LongFunctionName { /*%s*/ } LongFunctionName.name`,
		},
		{
			name:   "ClassExpression",
			source: `(class LongFunctionName { constructor() { /*%s*/ } }).name`,
		},
		{
			name:   "FunctionDeclaration",
			source: `export function LongFunctionName() { /*%s*/ } globalThis.result = LongFunctionName.name`,
			module: true,
		},
		{
			name:   "FunctionExpression",
			source: `(function LongFunctionName() { /*%s*/ }).name`,
		},
		{
			name:   "LocalArrow",
			source: `(() => { const LongFunctionName = () => { /*%s*/ }; return LongFunctionName.name })()`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source, name := func() (weak.Pointer[byte], string) {
				ctx := t.Context()
				var vm ekuma.VM
				src := fmt.Sprintf(tc.source, strings.Repeat("x", 2<<20))
				wp := weak.Make(unsafe.StringData(src))
				if tc.module {
					m, err := vm.ParseModule(ctx, "name.mjs", src)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := m.Evaluate(ctx); err != nil {
						t.Fatal(err)
					}
					src = "result"
				}
				v, err := runScript(ctx, &vm, "name.js", src)
				if err != nil {
					t.Fatal(err)
				}
				return wp, v.String()
			}()
			waitWeakCollected(t, source, "source retained by function name")
			if name != "LongFunctionName" {
				t.Errorf("name = %q, want LongFunctionName", name)
			}
			runtime.KeepAlive(name)
		})
	}
}

func TestFunctionToStringNoScriptRetention(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	var wpSrc weak.Pointer[byte]
	var kept ekuma.Value
	func() {
		fnBody := "function bigFn() { return `" + strings.Repeat("b", 100*1024) + "`; }"
		src := fnBody + "\n// " + strings.Repeat("x", 400*1024) + "\nbigFn.toString();"
		wpSrc = weak.Make(unsafe.StringData(src))
		var err error
		kept, err = runScript(ctx, &vm, "fn_tostring.js", src)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := runScript(ctx, &vm, "clear_fn.js", `bigFn = null;`); err != nil {
			t.Fatal(err)
		}
	}()
	waitWeakCollected(t, wpSrc, "parent script source retained by Function.prototype.toString()")
	if !strings.HasPrefix(kept.String(), "function bigFn()") {
		t.Errorf("unexpected Function.prototype.toString() prefix: %q", kept.String()[:min(32, len(kept.String()))])
	}
	runtime.KeepAlive(&vm)
	runtime.KeepAlive(kept)
}

func TestUint8ArrayFromBase64ShrinksOversizedBuffer(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM

	emptyBuf, err := runScript(ctx, &vm, "b64_empty.js", `Uint8Array.fromBase64(" ".repeat(128 * 1024)).buffer`)
	if err != nil {
		t.Fatal(err)
	}
	if b := ekuma.ArrayBufferBytes(emptyBuf); len(b) != 0 || cap(b) != 0 {
		t.Errorf("whitespace-only fromBase64: len=%d cap=%d, want 0, 0", len(b), cap(b))
	}

	smallBuf, err := runScript(ctx, &vm, "b64_small.js", `Uint8Array.fromBase64(" ".repeat(128 * 1024) + "AQID").buffer`)
	if err != nil {
		t.Fatal(err)
	}
	if b := ekuma.ArrayBufferBytes(smallBuf); len(b) != 3 || cap(b) > 16 {
		t.Errorf("whitespace-heavy fromBase64: len=%d cap=%d, want len=3 cap<=16", len(b), cap(b))
	}
}

func TestDefaultClassConstructorToStringNoScriptRetention(t *testing.T) {
	t.Run("LargeDefaultClass", func(t *testing.T) {
		ctx := t.Context()
		var vm ekuma.VM
		var wpSrc weak.Pointer[byte]
		var kept ekuma.Value
		func() {
			cls := "class BigC { m() { return `" + strings.Repeat("c", 100*1024) + "`; } }"
			src := cls + "\n// " + strings.Repeat("x", 400*1024) + "\nBigC.toString();"
			wpSrc = weak.Make(unsafe.StringData(src))
			var err error
			kept, err = runScript(ctx, &vm, "big_class.js", src)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := runScript(ctx, &vm, "clear.js", `BigC = null;`); err != nil {
				t.Fatal(err)
			}
		}()
		waitWeakCollected(t, wpSrc, "parent script retained by large default class constructor toString()")
		if !strings.HasPrefix(kept.String(), "class BigC") {
			t.Errorf("unexpected prefix: %q", kept.String()[:min(32, len(kept.String()))])
		}
		runtime.KeepAlive(&vm)
		runtime.KeepAlive(kept)
	})

	t.Run("SmallDefaultClassAfterBudgetExhaustion", func(t *testing.T) {
		ctx := t.Context()
		var vm ekuma.VM
		var wpSrc weak.Pointer[byte]
		var kept ekuma.Value
		func() {
			var sb strings.Builder
			for i := range 3 {
				sb.WriteString("function pad")
				sb.WriteString(strconv.Itoa(i))
				sb.WriteString("() { return `")
				sb.WriteString(strings.Repeat("p", 200*1024))
				sb.WriteString("`; }\n")
			}
			sb.WriteString("class SmallC {}\nSmallC.toString();")
			src := sb.String()
			wpSrc = weak.Make(unsafe.StringData(src))
			var err error
			kept, err = runScript(ctx, &vm, "small_class.js", src)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := runScript(ctx, &vm, "clear.js", `pad0 = pad1 = pad2 = SmallC = null;`); err != nil {
				t.Fatal(err)
			}
		}()
		waitWeakCollected(t, wpSrc, "parent script retained by small default class constructor toString()")
		if got := kept.String(); got != "class SmallC {}" {
			t.Errorf("SmallC.toString() = %q, want %q", got, "class SmallC {}")
		}
		runtime.KeepAlive(&vm)
		runtime.KeepAlive(kept)
	})
}

func TestErrorCaptureClipsFrameNames(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	var wpName weak.Pointer[byte]
	var keptErr ekuma.Value
	func() {
		res, err := runScript(ctx, &vm, "err_clip.js", `(() => {
			const bigName = "N".repeat(256 * 1024);
			const obj = { [Symbol.toStringTag]: bigName };
			obj[bigName] = function f(n) {
				if (n <= 0) {
					return new Error("boom");
				}
				return this[bigName](n - 1);
			};
			const e = obj[bigName](15);
			return [bigName, e];
		})()`)
		if err != nil {
			t.Fatal(err)
		}
		bigVal, err := res.Get(ctx, "0")
		if err != nil {
			t.Fatal(err)
		}
		keptErr, err = res.Get(ctx, "1")
		if err != nil {
			t.Fatal(err)
		}
		wpName = weak.Make(ekuma.RawStringData(bigVal))
		runtime.KeepAlive(bigVal)
	}()
	waitWeakCollected(t, wpName, "huge frame name/recv retained by Error before .stack read")
	runtime.KeepAlive(&vm)
	runtime.KeepAlive(keptErr)
}

func TestIntlResolveLocaleNoTagRetention(t *testing.T) {
	cases := []struct {
		name string
		code string
	}{
		{
			name: "DateTimeFormat",
			code: `const tag = "en-US-u-ca-islamic-civil-hc-h23-x" + "-aaaaaaaa".repeat(32 * 1024);
				const fmt = new Intl.DateTimeFormat(tag);
				return [tag, fmt];`,
		},
		{
			name: "Collator",
			code: `const tag = "en-US-u-kf-upper-x" + "-aaaaaaaa".repeat(32 * 1024);
				const fmt = new Intl.Collator(tag);
				return [tag, fmt];`,
		},
		{
			name: "NumberFormat",
			code: `const tag = "en-US-u-nu-arab-x" + "-aaaaaaaa".repeat(32 * 1024);
				const fmt = new Intl.NumberFormat(tag);
				return [tag, fmt];`,
		},
		{
			name: "RelativeTimeFormat",
			code: `const tag = "en-US-u-nu-arab-x" + "-aaaaaaaa".repeat(32 * 1024);
				const fmt = new Intl.RelativeTimeFormat(tag);
				return [tag, fmt];`,
		},
		{
			name: "DurationFormat",
			code: `const tag = "en-US-u-nu-arab-x" + "-aaaaaaaa".repeat(32 * 1024);
				const fmt = new Intl.DurationFormat(tag);
				return [tag, fmt];`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			var vm ekuma.VM
			var wpTag weak.Pointer[byte]
			var kept ekuma.Value
			func() {
				res, err := runScript(ctx, &vm, "resolve_ret.js", "(() => {"+tc.code+"})()")
				if err != nil {
					t.Fatal(err)
				}
				tagVal, err := res.Get(ctx, "0")
				if err != nil {
					t.Fatal(err)
				}
				kept, err = res.Get(ctx, "1")
				if err != nil {
					t.Fatal(err)
				}
				wpTag = weak.Make(ekuma.RawStringData(tagVal))
				runtime.KeepAlive(tagVal)
			}()
			waitWeakCollected(t, wpTag, tc.name+" retained huge requested locale tag")
			runtime.KeepAlive(&vm)
			runtime.KeepAlive(kept)
		})
	}
}

func TestBestAvailableLocaleNoRetention(t *testing.T) {
	t.Run("HugeVariants", func(t *testing.T) {
		ctx := t.Context()
		var vm ekuma.VM
		var wpTag weak.Pointer[byte]
		var kept ekuma.Value
		func() {
			res, err := runScript(ctx, &vm, "variants.js", `(() => {
				let variants = [];
				for (let i = 0; i < 4000; i++) {
					variants.push("var" + String(i).padStart(4, "0"));
				}
				const tag = "sr-Latn-RS-" + variants.join("-");
				const nf = new Intl.NumberFormat(tag);
				return [tag, nf, nf.resolvedOptions().locale];
			})()`)
			if err != nil {
				t.Fatal(err)
			}
			tagVal, err := res.Get(ctx, "0")
			if err != nil {
				t.Fatal(err)
			}
			kept, err = res.Get(ctx, "1")
			if err != nil {
				t.Fatal(err)
			}
			wpTag = weak.Make(ekuma.RawStringData(tagVal))
			runtime.KeepAlive(tagVal)
		}()
		waitWeakCollected(t, wpTag, "Intl.NumberFormat retained huge variant locale tag")
		runtime.KeepAlive(&vm)
		runtime.KeepAlive(kept)
	})

	t.Run("VMSetLocaleCache", func(t *testing.T) {
		ctx := t.Context()
		var vm ekuma.VM
		var wpTag weak.Pointer[byte]
		func() {
			huge := "en-US-x" + strings.Repeat("-zzzzzzzz", 32*1024)
			wpTag = weak.Make(unsafe.StringData(huge))
			if err := vm.SetLocale(huge); err != nil {
				t.Fatal(err)
			}
			if _, err := runScript(ctx, &vm, "loc1.js", `(1).toLocaleString()`); err != nil {
				t.Fatal(err)
			}
			if err := vm.SetLocale("en-US"); err != nil {
				t.Fatal(err)
			}
			if _, err := runScript(ctx, &vm, "loc2.js", `(1).toLocaleString()`); err != nil {
				t.Fatal(err)
			}
		}()
		waitWeakCollected(t, wpTag, "realmLocaleCache retained previous VM.SetLocale tag")
		runtime.KeepAlive(&vm)
	})
}

func TestCrossRealmBuiltinsNoRealmRetention(t *testing.T) {
	cases := []struct {
		name   string
		setup  string
		invoke string
	}{
		{
			name:   "LiteralRegExpExec",
			setup:  `globalThis.rx = /ab/;`,
			invoke: `RegExp.prototype.exec.call(other.rx, "ab")[0]`,
		},
		{
			name:   "RegExpSplitFlags",
			setup:  `globalThis.f = "gy";`,
			invoke: `(() => { let cap; const rx = { constructor: { [Symbol.species]: function(r, fl) { cap = fl; return { exec() { return null; } }; } }, get flags() { return other.f; } }; RegExp.prototype[Symbol.split].call(rx, "hi"); return cap; })()`,
		},
		{
			name:   "RegExpMatchAll",
			setup:  `globalThis.s = "ab";`,
			invoke: `/a/g[Symbol.matchAll](other.s)`,
		},
		{
			name:   "JSONRawJSON",
			setup:  `globalThis.s = "123";`,
			invoke: `JSON.rawJSON(other.s)`,
		},
		{
			name:   "NewString",
			setup:  `globalThis.s = "ab";`,
			invoke: `new String(other.s)`,
		},
		{
			name:   "MapASCIICaseUnchanged",
			setup:  `globalThis.s = "abc";`,
			invoke: `String.prototype.toLowerCase.call(other.s)`,
		},
		{
			name:   "ToLocaleLowerCaseUnchanged",
			setup:  `globalThis.s = "abc";`,
			invoke: `String.prototype.toLocaleLowerCase.call(other.s)`,
		},
		{
			name:   "NormalizeUnchanged",
			setup:  `globalThis.s = "abc";`,
			invoke: `String.prototype.normalize.call(other.s)`,
		},
		{
			name:   "ToWellFormedUnchanged",
			setup:  `globalThis.s = "abc";`,
			invoke: `String.prototype.toWellFormed.call(other.s)`,
		},
		{
			name:   "RegExpEscapeUnchanged",
			setup:  `globalThis.s = "_ab";`,
			invoke: `RegExp.escape(other.s)`,
		},
		{
			name:   "EncodeURIUnchanged",
			setup:  `globalThis.s = "abc";`,
			invoke: `encodeURI(other.s)`,
		},
		{
			name:   "DecodeURIUnchanged",
			setup:  `globalThis.s = "abc";`,
			invoke: `decodeURI(other.s)`,
		},
		{
			name:   "UnescapeUnchanged",
			setup:  `globalThis.s = "abc";`,
			invoke: `unescape(other.s)`,
		},
		{
			name:   "IntlSegmenterSegment",
			setup:  `globalThis.s = "ab";`,
			invoke: `new Intl.Segmenter("en").segment(other.s)`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			var vm ekuma.VM
			var wpRealm weak.Pointer[ekuma.Realm]
			var kept ekuma.Value
			func() {
				r2 := vm.NewRealm()
				wpRealm = weak.Make(r2)
				s, err := r2.ParseScript(ctx, "setup.js", tc.setup)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := s.Evaluate(ctx); err != nil {
					t.Fatal(err)
				}
				if err := vm.Global().Set(ctx, "other", r2.Global()); err != nil {
					t.Fatal(err)
				}
				kept, err = runScript(ctx, &vm, "invoke.js", tc.invoke)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := runScript(ctx, &vm, "clear.js", `delete globalThis.other;`); err != nil {
					t.Fatal(err)
				}
			}()
			waitWeakCollected(t, wpRealm, tc.name+" pinned source realm")
			runtime.KeepAlive(&vm)
			runtime.KeepAlive(kept)
		})
	}
}

func TestLocaleBackingAfterOverride(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()
	result, err := runScript(ctx, &vm, "locale.js", `(() => {
		const original = new Intl.Locale("en-u-ca-" + "abcdefgh-".repeat(512) + "gregory-x-" + "abcdefgh-".repeat(512) + "last");
		const changed = new Intl.Locale(original, {calendar: "gregory"});
		const part = original.getCalendars()[0].slice(0, 1800);
		return [original.toString(), changed, part];
	})()`)
	if err != nil {
		t.Fatal(err)
	}
	text, err := result.Get(ctx, "0")
	if err != nil {
		t.Fatal(err)
	}
	changed, err := result.Get(ctx, "1")
	if err != nil {
		t.Fatal(err)
	}
	part, err := result.Get(ctx, "2")
	if err != nil {
		t.Fatal(err)
	}
	waitWeakCollected(t, weak.Make(ekuma.RawStringData(text)), "overridden locale or sliced calendar")
	runtime.KeepAlive(changed)
	runtime.KeepAlive(part)
}

func TestNumberPartsReleasePaddedInput(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()
	result, err := runScript(ctx, &vm, "number.js", `(() => {
		const input = "0".repeat(6000) + "12345678901234567891";
		const nf = new Intl.NumberFormat("en", {useGrouping: false});
		return [input, nf.formatToParts(input.slice(-2200))[0].value];
	})()`)
	if err != nil {
		t.Fatal(err)
	}
	input, err := result.Get(ctx, "0")
	if err != nil {
		t.Fatal(err)
	}
	part, err := result.Get(ctx, "1")
	if err != nil {
		t.Fatal(err)
	}
	if got := part.String(); got != "12345678901234567891" {
		t.Errorf("integer = %q", got)
	}
	if ekuma.StringsAlias(input, part) {
		t.Error("integer part retained the padded string")
	}
}

func TestStringBackingAcrossFunctionAndHost(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()
	src := "(function f(){/*" + strings.Repeat("a", 5000) + "*/}).toString()//" + strings.Repeat("b", 4000)
	text, err := runScript(ctx, &vm, "slice.js", src)
	if err != nil {
		t.Fatal(err)
	}
	if err := vm.Global().Set(ctx, "text", text); err != nil {
		t.Fatal(err)
	}
	sub, err := runScript(ctx, &vm, "sub.js", "text.slice(0, 2000)")
	if err != nil {
		t.Fatal(err)
	}
	if ekuma.StringsAlias(text, sub) {
		t.Error("function source slice retained the original script")
	}
	if unsafe.StringData(text.String()) == ekuma.RawStringData(text) {
		t.Error("Go string retained a view into a large script")
	}
	for _, n := range []int{512, 8192} {
		v := vm.ValueOf(strings.Repeat("x", n))
		if unsafe.StringData(v.String()) != ekuma.RawStringData(v) {
			t.Errorf("Value.String copied %d bytes of unsliced ASCII", n)
		}
	}
}

func TestIteratorWindowReleasesOldestOnYield(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()
	buf := make([]byte, 4096)
	wp := weak.Make(&buf[0])
	if err := vm.Global().Set(ctx, "first", vm.NewArrayBuffer(buf)); err != nil {
		t.Fatal(err)
	}
	if _, err := runScript(ctx, &vm, "window.js", `
		const windows = Iterator.from({
			next() {
				const value = first;
				first = null;
				return {value, done: false};
			}
		}).windows(2);
		windows.next();
		0;
	`); err != nil {
		t.Fatal(err)
	}
	waitWeakCollected(t, wp, "oldest item in suspended window")
	runtime.KeepAlive(&vm)
}

func TestDetachedFunctionLiterals(t *testing.T) {
	ctx := t.Context()
	for name, expr := range map[string]string{
		"script":          "/a/",
		"module":          "/a/",
		"eval":            "/a/",
		"Function":        "/a/",
		"unboundString":   "''",
		"unboundKey":      "({'': 1})",
		"unboundTemplate": "t``",
	} {
		t.Run(name, func(t *testing.T) {
			var vm ekuma.VM
			source, fn := func() (weak.Pointer[byte], ekuma.Value) {
				// The larger sibling spans most of the actual compiled source, including
				// the private copies made by eval and the Function constructor.
				src := "[(() => { /*" + strings.Repeat("x", 160<<10) + "*/ }).toString(), () => " + expr + "]"
				var pair ekuma.Value
				var err error
				switch name {
				case "module":
					m, err := vm.ParseModule(ctx, "fn.mjs", "globalThis.pair = "+src)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := m.Evaluate(ctx); err != nil {
						t.Fatal(err)
					}
					pair, err = runScript(ctx, &vm, "get.js", "(() => { const p = pair; delete globalThis.pair; return p })()")
				case "eval":
					pair, err = runScript(ctx, &vm, "eval.js", fmt.Sprintf("eval(%q)", src))
				case "Function":
					pair, err = runScript(ctx, &vm, "function.js", fmt.Sprintf("new Function(%q)()", "return "+src))
				case "script":
					pair, err = runScript(ctx, &vm, "fn.js", src)
				default:
					u, err := ekuma.ParseUnboundScript(ctx, "fn.js", src)
					if err != nil {
						t.Fatal(err)
					}
					pair, err = vm.BindScript(u).Evaluate(ctx)
				}
				if err != nil {
					t.Fatal(err)
				}
				text, err := pair.Get(ctx, "0")
				if err != nil {
					t.Fatal(err)
				}
				fn, err := pair.Get(ctx, "1")
				if err != nil {
					t.Fatal(err)
				}
				return weak.Make(ekuma.RawStringData(text)), fn
			}()
			waitWeakCollected(t, source, "parent source retained by "+expr)
			runtime.KeepAlive(fn)
		})
	}
}

func TestDetachedFunctionSourceBudget(t *testing.T) {
	for name, literal := range map[string]string{
		"string": "'%s'",
		"tagged": "t`%s`",
	} {
		t.Run(name, func(t *testing.T) {
			var vm ekuma.VM
			count := 3
			if name == "tagged" {
				count = 2
			}
			src := "[" + strings.Repeat("() => "+fmt.Sprintf(literal, strings.Repeat("x", 512<<10))+",\n", count) + "() => 1][" + strconv.Itoa(count) + "]"
			fn, err := runScript(t.Context(), &vm, "budget.js", src)
			if err != nil {
				t.Fatal(err)
			}
			waitWeakCollected(t, weak.Make(unsafe.StringData(src)), "parent source retained by trailing arrow")
			runtime.KeepAlive(fn)
		})
	}
}

func TestLocaleSliceLifetime(t *testing.T) {
	for name, result := range map[string]string{
		"toString":     "l.toString()",
		"calendar":     "l.calendar",
		"getCalendars": "l.getCalendars()[0]",
		"canonical":    "Intl.getCanonicalLocales(l)[0]",
		"supported":    "Intl.NumberFormat.supportedLocalesOf(l)[0]",
		"single":       "l.calendar",
	} {
		t.Run(name, func(t *testing.T) {
			var vm ekuma.VM
			ctx := t.Context()
			// A 4095-byte tag just misses the one-quarter cutoff for 16379 bytes.
			const prefix = "en-u-ca-abcd-efgh-x"
			original := prefix + strings.Repeat("-abc", 4090)
			rounds := 5
			if name == "single" {
				rounds = 1
			}
			pair, err := runScript(ctx, &vm, "locale.js", fmt.Sprintf(`(() => {
				const original = %q;
				let s = original, l;
				const rounds = %d;
				for (let i = 0; i < rounds; i++) {
					const length = rounds === 1 ? 4095 : %d + 4 * (2048 >> i);
					l = new Intl.Locale(s.slice(0, length));
					s = l.toString();
				}
				return [original, %s];
			})()`, original, rounds, len(prefix), result))
			if err != nil {
				t.Fatal(err)
			}
			input, err := pair.Get(ctx, "0")
			if err != nil {
				t.Fatal(err)
			}
			part, err := pair.Get(ctx, "1")
			if err != nil {
				t.Fatal(err)
			}
			waitWeakCollected(t, weak.Make(ekuma.RawStringData(input)), "locale slice retained its input")
			if got := part.String(); got != "abcd-efgh" && !strings.HasPrefix(got, prefix) {
				t.Errorf("unexpected part %q", part.String())
			}
		})
	}
}
