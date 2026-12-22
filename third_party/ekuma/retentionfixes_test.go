// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"github.com/hajimehoshi/ekuma"
)

func TestForeignValueSummaryValidUTF8Truncation(t *testing.T) {
	var vm1, vm2 ekuma.VM
	ctx := context.Background()

	// Build a string whose 3-byte UTF-8 rune straddles byte 256 (255 ASCII bytes + U+3042).
	v1, err := runScript(ctx, &vm1, "s1.js", `"a".repeat(255) + "\u3042" + "b".repeat(50)`)
	if err != nil {
		t.Fatalf("vm1 Eval: %v", err)
	}
	var panicked string
	func() {
		defer func() {
			if r := recover(); r != nil {
				panicked, _ = r.(string)
			}
		}()
		_ = vm2.ValueOf(v1)
	}()
	if panicked == "" {
		t.Fatal("expected foreign-VM panic, got none")
	}
	if !utf8.ValidString(panicked) {
		t.Errorf("foreign-VM panic message is not valid UTF-8: %q", panicked)
	}

	// Also test a lone surrogate straddling byte 256.
	v2, err := runScript(ctx, &vm1, "s2.js", `"a".repeat(255) + "\uD800" + "b".repeat(50)`)
	if err != nil {
		t.Fatalf("vm1 Eval lone surrogate: %v", err)
	}
	panicked = ""
	func() {
		defer func() {
			if r := recover(); r != nil {
				panicked, _ = r.(string)
			}
		}()
		_ = vm2.ValueOf(v2)
	}()
	if panicked == "" {
		t.Fatal("expected foreign-VM panic for lone surrogate, got none")
	}
	if !utf8.ValidString(panicked) {
		t.Errorf("foreign-VM panic message for lone surrogate is not valid UTF-8: %q", panicked)
	}
}

func TestStringMatchKernelGlobalASCII(t *testing.T) {
	var vm ekuma.VM
	ctx := context.Background()
	v, err := runScript(ctx, &vm, "match.js", `("ab".repeat(500)).match(/a/g).length`)
	if err != nil {
		t.Fatalf("Eval: %v", err)
	}
	if got := v.Float(); got != 500 {
		t.Errorf("match length = %v, want 500", got)
	}
}

func TestDisplayNamesFallbackCodeBoundary(t *testing.T) {
	var vm ekuma.VM
	ctx := context.Background()

	t.Run("UnchangedCodePreservesBackingLen", func(t *testing.T) {
		res, err := runScript(ctx, &vm, "dn_unchanged.js", `(() => {
			const big = ("abcd-").repeat(1600) + "abcd";
			const mid = big.slice(0, 3999);
			const dn = new Intl.DisplayNames("en", { type: "calendar", fallback: "code" });
			const out = dn.of(mid);
			return { big, mid, out, sub: out.slice(0, 1000) };
		})()`)
		if err != nil {
			t.Fatalf("Eval: %v", err)
		}
		big, _ := res.Get(ctx, "big")
		mid, _ := res.Get(ctx, "mid")
		out, _ := res.Get(ctx, "out")
		sub, _ := res.Get(ctx, "sub")
		if !out.Equal(mid) {
			t.Error("DisplayNames.of(mid) did not equal mid")
		}
		if !ekuma.StringsAlias(big, mid) {
			t.Fatal("expected mid to alias big")
		}
		if ekuma.StringsAlias(big, sub) {
			t.Error("DisplayNames.of(mid).slice(0, 1000) still aliases big backing buffer")
		}
		ekuma.CheckStringInvariants(out)
		ekuma.CheckStringInvariants(sub)
	})

	t.Run("CanonicalizedAliasExpansionAcross4096Boundary", func(t *testing.T) {
		// Construct a valid < 4096-byte language tag whose variant alias "heploc"
		// canonicalizes to "alalc97" (+1 byte), crossing the 4096-byte boundary.
		var sb strings.Builder
		sb.WriteString("qaa-heploc") // 10 bytes
		for i := range 680 {
			fmt.Fprintf(&sb, "-v%04d", i) // 680 * 6 = 4080 bytes -> 4090 bytes total
		}
		// Add one more 5-byte variant: "-v0680" -> 4096 would already be >= 4096;
		// instead add "-a1234" (6 bytes -> 4096) minus 1 -> use 4-char digit-leading "-0000" (5 bytes -> 4095 bytes).
		sb.WriteString("-0000")
		tag := sb.String()
		if len(tag) != 4095 {
			t.Fatalf("tag len = %d, want 4095", len(tag))
		}
		if err := vm.Global().Set(ctx, "expandTag", vm.ValueOf(tag)); err != nil {
			t.Fatalf("Set expandTag: %v", err)
		}
		res, err := runScript(ctx, &vm, "dn_expand.js", `(() => {
			// Concatenate to ensure an owned (< 4096) string object in JS.
			const owned = expandTag.slice(0, 10) + expandTag.slice(10);
			const dn = new Intl.DisplayNames("en", { type: "language", fallback: "code" });
			const out = dn.of(owned);
			return { owned, out, sub: out.slice(0, 1000) };
		})()`)
		if err != nil {
			t.Fatalf("Eval: %v", err)
		}
		owned, _ := res.Get(ctx, "owned")
		out, _ := res.Get(ctx, "out")
		sub, _ := res.Get(ctx, "sub")
		if len(owned.String()) != 4095 {
			t.Errorf("owned len = %d, want 4095", len(owned.String()))
		}
		if len(out.String()) != 4096 {
			t.Errorf("canonicalized out len = %d, want 4096", len(out.String()))
		}
		ekuma.CheckStringInvariants(out)
		ekuma.CheckStringInvariants(sub)
		if ekuma.StringsAlias(out, sub) {
			t.Error("expanded DisplayNames.of(owned).slice(0, 1000) still aliases >= 4096-byte out")
		}
	})
}

func TestStringTransferPathsSmoke(t *testing.T) {
	ctx := context.Background()

	checkDetached := func(t *testing.T, name string, big, mid, got, sub ekuma.Value) {
		t.Helper()
		if !got.Equal(mid) {
			t.Errorf("%s: value mismatch", name)
		}
		if ekuma.StringsAlias(big, sub) {
			t.Errorf("%s: sliced result still aliases big backing buffer", name)
		}
		ekuma.CheckStringInvariants(got)
		ekuma.CheckStringInvariants(sub)
	}

	t.Run("SameRealm", func(t *testing.T) {
		var vm ekuma.VM
		res, err := runScript(ctx, &vm, "transfer.js", `(() => {
			const big = "a".repeat(8192);
			const mid = big.slice(0, 4000);
			const e = new Error(mid);
			const errMsg = e.message;
			e.name = "";
			const errStr = e.toString();
			const obj = { [mid]() {} };
			const fnName = obj[mid].name;

			const calBig = ("abcd-").repeat(1600) + "abcd";
			const calMid = calBig.slice(0, 3999);
			const dn = new Intl.DisplayNames("en", { type: "calendar", fallback: "code" });
			const dnVal = dn.of(calMid);

			const lf = new Intl.ListFormat("en");
			const lfVal = lf.formatToParts([mid, "x"])[0].value;

			const lowerVal = mid.toLowerCase();
			const localeLowerVal = mid.toLocaleLowerCase("en");

			/a/.test(mid);
			const regexpInput = RegExp.$_;

			const nonASCIIBig = "\u3042".repeat(4000);
			const nonASCIIMid = nonASCIIBig.slice(0, 2000);
			const upperNonASCII = nonASCIIMid.toUpperCase();
			const upperTR = nonASCIIMid.toLocaleUpperCase("tr");
			const upperEL = nonASCIIMid.toLocaleUpperCase("el");
			const upperHY = nonASCIIMid.toLocaleUpperCase("hy");
			const lowerNonASCII = nonASCIIMid.toLowerCase();
			const lowerTR = nonASCIIMid.toLocaleLowerCase("tr");
			const lowerLT = nonASCIIMid.toLocaleLowerCase("lt");

			return {
				big, mid,
				calBig, calMid,
				nonASCIIBig, nonASCIIMid,
				cases: [
					["Error.message", big, mid, errMsg, errMsg.slice(0, 1000)],
					["Error.toString", big, mid, errStr, errStr.slice(0, 1000)],
					["setFuncName", big, mid, fnName, fnName.slice(0, 1000)],
					["DisplayNames.of", calBig, calMid, dnVal, dnVal.slice(0, 1000)],
					["ListFormat.formatToParts", big, mid, lfVal, lfVal.slice(0, 1000)],
					["toLowerCase", big, mid, lowerVal, lowerVal.slice(0, 1000)],
					["toLocaleLowerCase(en)", big, mid, localeLowerVal, localeLowerVal.slice(0, 1000)],
					["RegExp.$_", big, mid, regexpInput, regexpInput.slice(0, 1000)],
					["toUpperCase(non-ASCII)", nonASCIIBig, nonASCIIMid, upperNonASCII, upperNonASCII.slice(0, 500)],
					["toLocaleUpperCase(tr)", nonASCIIBig, nonASCIIMid, upperTR, upperTR.slice(0, 500)],
					["toLocaleUpperCase(el)", nonASCIIBig, nonASCIIMid, upperEL, upperEL.slice(0, 500)],
					["toLocaleUpperCase(hy)", nonASCIIBig, nonASCIIMid, upperHY, upperHY.slice(0, 500)],
					["toLowerCase(non-ASCII)", nonASCIIBig, nonASCIIMid, lowerNonASCII, lowerNonASCII.slice(0, 500)],
					["toLocaleLowerCase(tr)", nonASCIIBig, nonASCIIMid, lowerTR, lowerTR.slice(0, 500)],
					["toLocaleLowerCase(lt)", nonASCIIBig, nonASCIIMid, lowerLT, lowerLT.slice(0, 500)],
				],
			};
		})()`)
		if err != nil {
			t.Fatalf("Eval: %v", err)
		}
		for _, pair := range [][2]string{
			{"big", "mid"},
			{"calBig", "calMid"},
			{"nonASCIIBig", "nonASCIIMid"},
		} {
			b, _ := res.Get(ctx, pair[0])
			m, _ := res.Get(ctx, pair[1])
			if !ekuma.StringsAlias(b, m) {
				t.Fatalf("expected %s to alias %s", pair[1], pair[0])
			}
		}
		casesVal, err := res.Get(ctx, "cases")
		if err != nil {
			t.Fatalf("Get cases: %v", err)
		}
		nVal, err := casesVal.Get(ctx, "length")
		if err != nil {
			t.Fatalf("Get length: %v", err)
		}
		for i := range int(nVal.Int()) {
			entry, err := casesVal.Get(ctx, strconv.Itoa(i))
			if err != nil {
				t.Fatalf("Get(%d): %v", i, err)
			}
			name, _ := entry.Get(ctx, "0")
			big, _ := entry.Get(ctx, "1")
			mid, _ := entry.Get(ctx, "2")
			got, _ := entry.Get(ctx, "3")
			sub, _ := entry.Get(ctx, "4")
			checkDetached(t, name.String(), big, mid, got, sub)
		}
	})

	t.Run("CrossRealm", func(t *testing.T) {
		evalInRealm := func(r *ekuma.Realm, name, src string) (ekuma.Value, error) {
			s, err := r.ParseScript(ctx, name, src)
			if err != nil {
				return ekuma.Value{}, err
			}
			return s.Evaluate(ctx)
		}

		var vm ekuma.VM
		r1 := vm.NewRealm()
		r2 := vm.NewRealm()

		srcVals, err := evalInRealm(r1, "r1.js", `(() => {
			const big = "a".repeat(8192);
			const mid = big.slice(0, 4000);
			const calBig = ("abcd-").repeat(1600) + "abcd";
			const calMid = calBig.slice(0, 3999);
			return { big, mid, calBig, calMid };
		})()`)
		if err != nil {
			t.Fatalf("r1 Eval: %v", err)
		}
		big, _ := srcVals.Get(ctx, "big")
		mid, _ := srcVals.Get(ctx, "mid")
		calBig, _ := srcVals.Get(ctx, "calBig")
		calMid, _ := srcVals.Get(ctx, "calMid")
		if !ekuma.StringsAlias(big, mid) || !ekuma.StringsAlias(calBig, calMid) {
			t.Fatal("expected r1 slices to alias r1 backing strings")
		}
		if err := r2.Global().Set(ctx, "mid", mid); err != nil {
			t.Fatalf("r2.Set(mid): %v", err)
		}
		if err := r2.Global().Set(ctx, "calMid", calMid); err != nil {
			t.Fatalf("r2.Set(calMid): %v", err)
		}

		res, err := evalInRealm(r2, "r2.js", `(() => {
			const e = new Error(mid);
			const errMsg = e.message;
			const obj = { [mid]() {} };
			const fnName = obj[mid].name;
			const dn = new Intl.DisplayNames("en", { type: "calendar", fallback: "code" });
			const dnVal = dn.of(calMid);
			const lf = new Intl.ListFormat("en");
			const lfVal = lf.formatToParts([mid, "x"])[0].value;
			const lowerVal = mid.toLowerCase();
			const localeLowerVal = mid.toLocaleLowerCase("en");
			/a/.test(mid);
			const regexpInput = RegExp.$_;
			return [
				["Error.message", errMsg, errMsg.slice(0, 1000), false],
				["setFuncName", fnName, fnName.slice(0, 1000), false],
				["DisplayNames.of", dnVal, dnVal.slice(0, 1000), true],
				["ListFormat.formatToParts", lfVal, lfVal.slice(0, 1000), false],
				["toLowerCase", lowerVal, lowerVal.slice(0, 1000), false],
				["toLocaleLowerCase(en)", localeLowerVal, localeLowerVal.slice(0, 1000), false],
				["RegExp.$_", regexpInput, regexpInput.slice(0, 1000), false],
			];
		})()`)
		if err != nil {
			t.Fatalf("r2 Eval: %v", err)
		}
		nVal, err := res.Get(ctx, "length")
		if err != nil {
			t.Fatalf("Get length: %v", err)
		}
		for i := range int(nVal.Int()) {
			entry, err := res.Get(ctx, strconv.Itoa(i))
			if err != nil {
				t.Fatalf("Get(%d): %v", i, err)
			}
			name, _ := entry.Get(ctx, "0")
			got, _ := entry.Get(ctx, "1")
			sub, _ := entry.Get(ctx, "2")
			isCal, _ := entry.Get(ctx, "3")
			if isCal.Bool() {
				checkDetached(t, "cross-realm/"+name.String(), calBig, calMid, got, sub)
			} else {
				checkDetached(t, "cross-realm/"+name.String(), big, mid, got, sub)
			}
		}
	})
}

func TestGoStringDoesNotRetainVM(t *testing.T) {
	ctx := context.Background()
	var collected atomic.Bool
	var held string
	func() {
		vm := new(ekuma.VM)
		runtime.AddCleanup(vm, func(flag *atomic.Bool) {
			flag.Store(true)
		}, &collected)
		// Construct a 100-byte ASCII string (stored inline in asciiText128).
		v, err := runScript(ctx, vm, "inline.js", `Array.from({ length: 100 }, (_, i) => String.fromCharCode(65 + (i % 26))).join("")`)
		if err != nil {
			t.Fatalf("Eval: %v", err)
		}
		held = v.String()
		if len(held) != 100 {
			t.Fatalf("len(held) = %d, want 100", len(held))
		}
	}()
	for range 20 {
		runtime.GC()
		if collected.Load() {
			break
		}
	}
	runtime.KeepAlive(held)
	if !collected.Load() {
		t.Error("VM was not collected while Go string extracted from inline ASCII string remained live")
	}
}

func TestConcurrentSharedStrings(t *testing.T) {
	const workers = 4
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Go(func() {
			var vm ekuma.VM
			ctx := context.Background()
			for range 20 {
				v, err := runScript(ctx, &vm, "shared.js", `(() => {
					const o = { length: 1, prototype: 2, value: 3, done: false, next: 4, "0": 5, "9": 6, a: 7, z: 8 };
					const arr = ["", "0", "9", "a", "z", "length", "prototype", "value", "done", "next", "undefined", "object"];
					let s = "";
					for (const k of arr) {
						s += (o[k] ?? 0) + ":" + k + ",";
					}
					return s;
				})()`)
				if err != nil {
					errs <- err
					return
				}
				if got := v.String(); !strings.Contains(got, "1:length") || !strings.Contains(got, "5:0") {
					errs <- fmt.Errorf("unexpected result: %q", got)
					return
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestConcurrentSharedStringTransitions(t *testing.T) {
	const workers = 4
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Go(func() {
			var vm ekuma.VM
			ctx := context.Background()
			v, err := runScript(ctx, &vm, "transitions.js", `(() => {
				let sum = 0;
				for (let i = 0; i < 200; i++) {
					const a = {};
					a.x = i; a.y = 1; a.length = 2; a.value = 3; a.done = false;
					const b = {};
					b.y = i; b.x = 1; b.value = 2; b.done = true; b.next = 3;
					const c = {};
					c.length = i; c.value = 1; c.done = false; c.next = 2; c.x = 3;
					const d = {};
					d.value = i; d.done = true; d.x = 1; d.y = 2; d.length = 3;
					sum += a.x + b.y + c.length + d.value;
				}
				return sum;
			})()`)
			if err != nil {
				errs <- err
				return
			}
			if got := v.Float(); got != 79600 {
				errs <- fmt.Errorf("sum = %v, want 79600", got)
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
