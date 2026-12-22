// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package nointl_test tests a program that does not import package intl, in a test binary of
// its own.
package nointl_test

import (
	"context"
	"errors"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hajimehoshi/ekuma"
	"github.com/hajimehoshi/ekuma/internal/limits"
)

// runScript parses src as a script of vm and evaluates it.
func runScript(vm *ekuma.VM, src string) (ekuma.Value, error) {
	s, err := vm.ParseScript(context.Background(), "test.js", src)
	if err != nil {
		return ekuma.Undefined(), err
	}
	return s.Evaluate(context.Background())
}

func TestNoIntl(t *testing.T) {
	t.Parallel()
	var vm ekuma.VM
	// VM.SetLocale is a no-op without package intl and must accept valid and empty tags safely.
	for _, tag := range []string{"ja-JP", "en-US", ""} {
		if err := vm.SetLocale(tag); err != nil {
			t.Fatalf("SetLocale(%q): %v", tag, err)
		}
	}
	r := vm.NewRealm()
	if err := vm.Global().Set(t.Context(), "otherRealm", r.Global()); err != nil {
		t.Fatal(err)
	}
	v, err := runScript(&vm, `
		[
			"Intl" in globalThis,
			"Intl" in otherRealm,
			new ShadowRealm().evaluate('"Intl" in globalThis'),
		].join(",")
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "false,false,false"; got != want {
		t.Errorf("Intl presence (initial, NewRealm, ShadowRealm) = %q, want %q", got, want)
	}
}

func TestToLocaleStringWithoutIntl(t *testing.T) {
	t.Parallel()
	var vm ekuma.VM
	v, err := runScript(&vm, `
		[
			(1234.5).toLocaleString("de"),
			(-0).toLocaleString("fr"),
			NaN.toLocaleString("en"),
			(12345n).toLocaleString("de"),
			(-98765432101234567890n).toLocaleString("ja"),
		].join("|")
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "1234.5|0|NaN|12345|-98765432101234567890"; got != want {
		t.Errorf("toLocaleString: got %q, want %q", got, want)
	}
}

func TestArrayLocaleReentrantLength(t *testing.T) {
	var vm ekuma.VM
	got, err := runScript(&vm, `
		let nested;
		let entered = false;
		const obj = {
			0: "value",
			get length() {
				if (!entered) {
					entered = true;
					nested = Array.prototype.toLocaleString.call(this);
				}
				return 1;
			}
		};
		Array.prototype.toLocaleString.call(obj);
		nested;
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != "value" {
		t.Errorf("nested result = %v, want value", got)
	}
}

func TestArrayToLocaleStringCallsJoinWithoutIntl(t *testing.T) {
	var vm ekuma.VM
	v, err := runScript(&vm, `
		const element = {
			toLocaleString() { return array; },
			toString() { return "element"; }
		};
		const array = [element];
		array.toLocaleString();
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "element"; got != want {
		t.Errorf("array.toLocaleString() = %q, want %q", got, want)
	}
}

func TestDateAndTemporalToLocaleStringWithoutIntl(t *testing.T) {
	t.Parallel()
	var vm ekuma.VM
	vm.SetTimeZone(time.UTC)
	v, err := runScript(&vm, `
		const d = new Date(0);
		[
			d.toString(),
			d.toLocaleString("de"),
			d.toLocaleDateString("de"),
			d.toLocaleTimeString("de"),
			new Temporal.PlainDate(2024, 3, 1).toLocaleString("de"),
			new Temporal.PlainTime(14, 5, 9).toLocaleString("de"),
			new Temporal.PlainDateTime(2024, 3, 1, 14, 5, 9).toLocaleString("de"),
			Temporal.ZonedDateTime.from("2024-03-01T14:05:09Z[UTC]").toLocaleString("de"),
			Temporal.Instant.from("2024-03-01T14:05:09Z").toLocaleString("de"),
		].join("|")
	`)
	if err != nil {
		t.Fatal(err)
	}
	want := "Thu Jan 01 1970 00:00:00 GMT+0000 (UTC)|1/1/1970, 12:00:00 AM|1/1/1970|12:00:00 AM|2024-03-01|14:05:09|2024-03-01T14:05:09|2024-03-01T14:05:09+00:00[UTC]|2024-03-01T14:05:09Z"
	if got := v.String(); got != want {
		t.Errorf("Date/Temporal toLocaleString:\ngot  %q\nwant %q", got, want)
	}

	// Non-iso8601 calendars must throw RangeError when package intl is not imported.
	calRes, err := runScript(&vm, `
		const checks = [
			() => new Temporal.PlainDate(2024, 3, 1, "gregory"),
			() => Temporal.PlainDate.from({ year: 2024, month: 3, day: 1, calendar: "hebrew" }),
			() => Temporal.ZonedDateTime.from("2024-03-01T00:00:00Z[UTC][u-ca=japanese]"),
		];
		checks.map(fn => {
			try {
				fn();
				return "ok";
			} catch (e) {
				return e instanceof RangeError ? "RangeError" : e.name;
			}
		}).join(",")
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := calRes.String(), "RangeError,RangeError,RangeError"; got != want {
		t.Errorf("non-iso8601 calendars: got %q, want %q", got, want)
	}
}

func TestStringLocaleMethodsWithoutIntl(t *testing.T) {
	t.Parallel()
	var vm ekuma.VM
	// Without Intl, localeCompare compares code units after NFC, and the case mappings
	// ignore the locales.
	v, err := runScript(&vm, `
		[
			"a".localeCompare("B"),
			"o\u0308".localeCompare("\u00f6"),
			"i".toLocaleUpperCase("tr"),
			"I".toLocaleLowerCase("tr"),
			[1234.5].toLocaleString("de"),
		].join(" ")
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "1 0 I i 1234.5"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCrossRealmJoinCycleWithoutIntl(t *testing.T) {
	var vm ekuma.VM
	r1 := vm.NewRealm()
	r2 := vm.NewRealm()
	if err := vm.Global().Set(t.Context(), "r1", r1.Global()); err != nil {
		t.Fatal(err)
	}
	if err := vm.Global().Set(t.Context(), "r2", r2.Global()); err != nil {
		t.Fatal(err)
	}

	v, err := runScript(&vm, `
		const a = [null, "x"];
		a[0] = a;
		Object.setPrototypeOf(a, r2.Array.prototype);

		if (r1.Array.prototype.join.call(a) !== ",x") {
			throw new Error("join: " + r1.Array.prototype.join.call(a));
		}
		if (r1.Array.prototype.toLocaleString.call(a) !== ",x") {
			throw new Error("toLocaleString: " + r1.Array.prototype.toLocaleString.call(a));
		}

		// TypedArray.prototype.toLocaleString re-entering a cyclic array in another realm.
		const ta = new r1.Uint8Array([1, 2]);
		const cyc = [ta, "end"];
		Object.setPrototypeOf(cyc, r2.Array.prototype);
		r1.Number.prototype.toLocaleString = function () {
			if (this.valueOf() === 1) {
				return r2.Array.prototype.toLocaleString.call(cyc);
			}
			return "two";
		};
		if (r1.Array.prototype.toLocaleString.call(cyc) !== ",two,end") {
			throw new Error("typedarray toLocaleString: " + r1.Array.prototype.toLocaleString.call(cyc));
		}

		// Exception during cross-realm cyclic join/toLocaleString unwinds active guards.
		let shouldThrow = true;
		const bomb = {
			toString() {
				if (shouldThrow) throw new Error("boom-join");
				return "ok";
			},
			toLocaleString() {
				if (shouldThrow) throw new Error("boom-locale");
				return "ok-locale";
			},
		};
		const outer = [null, "z"];
		const inner = [outer, bomb];
		outer[0] = inner;
		Object.setPrototypeOf(outer, r1.Array.prototype);
		Object.setPrototypeOf(inner, r2.Array.prototype);

		let threw = false;
		try {
			r1.Array.prototype.join.call(outer);
		} catch (e) {
			threw = e.message === "boom-join";
		}
		if (!threw) throw new Error("expected boom-join");
		shouldThrow = false;
		if (r1.Array.prototype.join.call(outer) !== ",ok,z") {
			throw new Error("join after throw: " + r1.Array.prototype.join.call(outer));
		}

		shouldThrow = true;
		threw = false;
		try {
			r1.Array.prototype.toLocaleString.call(outer);
		} catch (e) {
			threw = e.message === "boom-locale";
		}
		if (!threw) throw new Error("expected boom-locale");
		shouldThrow = false;
		if (r1.Array.prototype.toLocaleString.call(outer) !== ",ok-locale,z") {
			throw new Error("toLocaleString after throw: " + r1.Array.prototype.toLocaleString.call(outer));
		}

		"ok";
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != "ok" {
		t.Fatalf("got %q, want ok", got)
	}
}

func TestCrossRealmJoinInterruptWithoutIntl(t *testing.T) {
	for _, method := range []string{"join", "toLocaleString"} {
		t.Run(method, func(t *testing.T) {
			var vm ekuma.VM
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			other := vm.NewRealm()
			if err := vm.Global().Set(t.Context(), "other", other.Global()); err != nil {
				t.Fatal(err)
			}
			if err := vm.Global().Set(t.Context(), "cancelNow", ekuma.Func(func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
				cancel()
				return nil, nil
			})); err != nil {
				t.Fatal(err)
			}
			s, err := vm.ParseScript(ctx, "interrupt-join.js", `
				const arr = [null, {toString: cancelNow, toLocaleString: cancelNow}];
				arr[0] = arr;
				other.Array.prototype.`+method+`.call(arr);
			`)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Evaluate(ctx); !errors.Is(err, context.Canceled) {
				t.Errorf("Evaluate: got %v, want context.Canceled", err)
			}
		})
	}
}

func TestTypedArrayToLocaleStringCycleWithoutIntl(t *testing.T) {
	var vm ekuma.VM
	v, err := runScript(&vm, `
		const ta = new Uint8Array([1, 2]);
		const orig = Number.prototype.toLocaleString;
		let throwOnce = false;
		Number.prototype.toLocaleString = function () {
			if (throwOnce) {
				throwOnce = false;
				throw new Error("boom");
			}
			if (this.valueOf() === 1) {
				return ta.toLocaleString();
			}
			return "two";
		};
		try {
			const first = ta.toLocaleString();
			throwOnce = true;
			let threw = false;
			try {
				ta.toLocaleString();
			} catch (e) {
				threw = e.message === "boom";
			}
			if (!threw) {
				throw new Error("expected throw");
			}
			const second = ta.toLocaleString();
			first + "|" + second;
		} finally {
			Number.prototype.toLocaleString = orig;
		}
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), ",two|,two"; got != want {
		t.Errorf("direct cyclic TypedArray.prototype.toLocaleString = %q, want %q", got, want)
	}
}

func TestLocaleCompareExpandingNFC(t *testing.T) {
	if testing.Short() {
		t.Skip("allocates a string near the byte limit")
	}
	// Each two-byte U+0344 expands to four bytes in NFC.
	var vm ekuma.VM
	v, err := runScript(&vm, `
		const a = "\u0344".repeat(`+strconv.Itoa(limits.MaxStringLength/4+1)+`);
		a.localeCompare(a) === 0 && "b".localeCompare(a) < 0;
	`)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Bool() {
		t.Error("incorrect order after NFC expansion")
	}
}

func TestDateStringLengthLimit(t *testing.T) {
	if testing.Short() && !limits.SmallAddressSpace {
		t.Skip("allocates a zone name near MaxStringLength")
	}
	zone := time.FixedZone(strings.Repeat("X", limits.MaxStringLength-1), 0)
	for _, local := range []bool{false, true} {
		var vm ekuma.VM
		if local {
			if runtime.GOOS == "js" {
				continue
			}
			prev := time.Local
			defer func() { time.Local = prev }()
			time.Local = zone
		} else {
			vm.SetTimeZone(zone)
		}
		v, err := runScript(&vm, `
			[() => Date(), () => new Date(0).toString(), () => new Date(0).toTimeString()]
				.map(f => {
					try { f(); return false; } catch (e) { return e instanceof RangeError; }
				}).join();
		`)
		if err != nil {
			t.Fatal(err)
		}
		if got := v.String(); got != "true,true,true" {
			t.Errorf("time.Local=%v: RangeErrors for Date(), toString(), toTimeString() = %s", local, got)
		}
	}
}
