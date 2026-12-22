// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package intl_test

import (
	"context"
	"runtime"
	"testing"

	"github.com/hajimehoshi/ekuma"
)

func evalLocale(t *testing.T, r *ekuma.Realm, source string) string {
	t.Helper()
	s, err := r.ParseScript(t.Context(), "locale.js", source)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.Evaluate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return v.String()
}

func TestSetLocale(t *testing.T) {
	var vm ekuma.VM
	if err := vm.SetLocale("de-de"); err != nil {
		t.Fatal(err)
	}
	r := vm.InitialRealm()
	if got := evalLocale(t, r, `new Intl.NumberFormat().resolvedOptions().locale`); got != "de-DE" {
		t.Errorf("canonical locale: got %q, want de-DE", got)
	}
	if got := evalLocale(t, r, `(1234.5).toLocaleString()`); got != "1.234,5" {
		t.Errorf("default formatting: got %q, want 1.234,5", got)
	}
	if got := evalLocale(t, r, `new Intl.NumberFormat("en-US").format(1234.5)`); got != "1,234.5" {
		t.Errorf("explicit locale: got %q, want 1,234.5", got)
	}
	if got := evalLocale(t, r, `new Intl.NumberFormat("tlh").resolvedOptions().locale`); got != "de-DE" {
		t.Errorf("unmatched request: got %q, want de-DE", got)
	}
	if err := vm.SetLocale("not_a_locale"); err == nil {
		t.Error("SetLocale accepted a malformed locale")
	}
	if got := evalLocale(t, r, `new Intl.NumberFormat().resolvedOptions().locale`); got != "de-DE" {
		t.Errorf("locale after failed setter: got %q, want de-DE", got)
	}
}

func TestLocaleMatching(t *testing.T) {
	var vm ekuma.VM
	if err := vm.SetLocale("ja"); err != nil {
		t.Fatal(err)
	}
	r := vm.InitialRealm()
	for _, tc := range []struct {
		matcher string
		want    string
	}{
		{
			matcher: "undefined",
			want:    "fr-HT-u-nu-arab|ht-u-nu-arab",
		},
		{
			matcher: "'best fit'",
			want:    "fr-HT-u-nu-arab|ht-u-nu-arab",
		},
		{
			matcher: "'lookup'",
			want:    "ja|",
		},
	} {
		got := evalLocale(t, r, `{
			const options = {localeMatcher: `+tc.matcher+`};
			const requests = ["ht-Cyrl-u-nu-thai", "HT-u-nu-arab"];
			const locale = new Intl.NumberFormat(requests, options).resolvedOptions().locale;
			locale + "|" + Intl.NumberFormat.supportedLocalesOf(requests, options).join();
		}`)
		if got != tc.want {
			t.Errorf("localeMatcher %s: got %q, want %q", tc.matcher, got, tc.want)
		}
	}
}

func TestBestFitUndWithRegion(t *testing.T) {
	var vm ekuma.VM
	if err := vm.SetLocale("ja"); err != nil {
		t.Fatal(err)
	}
	got := evalLocale(t, vm.InitialRealm(), `
		const tag = new Intl.NumberFormat("und-US", {localeMatcher: "best fit"}).resolvedOptions().locale;
		new Intl.Locale(tag).language
	`)
	if got != "en" {
		t.Errorf("resolved language: got %q, want en", got)
	}
}

func TestBestFitAfterUnmatchedRequests(t *testing.T) {
	var vm ekuma.VM
	if err := vm.SetLocale("ja"); err != nil {
		t.Fatal(err)
	}
	got := evalLocale(t, vm.InitialRealm(), `
		const requests = Array.from({length: 12}, (_, i) => "qaa-x-" + i);
		requests.push("fr");
		new Intl.NumberFormat(requests, {localeMatcher: "best fit"}).resolvedOptions().locale
	`)
	if got != "fr" {
		t.Errorf("resolved locale: got %q, want fr", got)
	}
}

func TestSetLocaleChanges(t *testing.T) {
	var vm, other ekuma.VM
	if err := vm.SetLocale("en-US"); err != nil {
		t.Fatal(err)
	}
	if err := other.SetLocale("fr"); err != nil {
		t.Fatal(err)
	}
	realms := []*ekuma.Realm{vm.InitialRealm(), vm.NewRealm()}
	for _, r := range realms {
		evalLocale(t, r, `globalThis.oldFormat = new Intl.NumberFormat(); "ä".localeCompare("z")`)
	}
	if err := vm.SetLocale("sv"); err != nil {
		t.Fatal(err)
	}
	realms = append(realms, vm.NewRealm())
	for i, r := range realms {
		if got := evalLocale(t, r, `String("ä".localeCompare("z") > 0)`); got != "true" {
			t.Errorf("realm %d: cached collation: got %q, want true", i, got)
		}
		if got := evalLocale(t, r, `new Intl.NumberFormat().resolvedOptions().locale`); got != "sv" {
			t.Errorf("realm %d: new formatter: got %q, want sv", i, got)
		}
		if i < 2 {
			if got := evalLocale(t, r, `oldFormat.resolvedOptions().locale`); got != "en-US" {
				t.Errorf("realm %d: existing formatter: got %q, want en-US", i, got)
			}
		}
	}
	if got := evalLocale(t, other.InitialRealm(), `new Intl.NumberFormat().resolvedOptions().locale`); got != "fr" {
		t.Errorf("other VM: got %q, want fr", got)
	}
	if err := vm.SetLocale("tr"); err != nil {
		t.Fatal(err)
	}
	if got := evalLocale(t, realms[0], `"i".toLocaleUpperCase()`); got != "İ" {
		t.Errorf("locale-sensitive case: got %q, want İ", got)
	}
}

func TestSetLocaleHostFallback(t *testing.T) {
	var vm, host ekuma.VM
	want := evalLocale(t, host.InitialRealm(), `new Intl.NumberFormat().resolvedOptions().locale`)
	override := "ja"
	if want == override {
		override = "de"
	}
	for _, tag := range []string{"", "tlh"} {
		if err := vm.SetLocale(override); err != nil {
			t.Fatal(err)
		}
		if err := vm.SetLocale(tag); err != nil {
			t.Fatal(err)
		}
		if got := evalLocale(t, vm.InitialRealm(), `new Intl.NumberFormat().resolvedOptions().locale`); got != want {
			t.Errorf("SetLocale(%q): got %q, want host locale %q", tag, got, want)
		}
	}
}

func TestPluralRulesSelectRangeLargeExponent(t *testing.T) {
	var vm ekuma.VM
	r := vm.InitialRealm()
	got := evalLocale(t, r, `
		const cases = [];
		for (const locale of ["fr", "es"]) {
			const sci = new Intl.PluralRules(locale, { notation: "scientific" });
			const eng = new Intl.PluralRules(locale, { notation: "engineering" });
			const std = new Intl.PluralRules(locale);
			cases.push(
				sci.selectRange(1e6, 1e7),
				sci.selectRange(1e20, 1e21),
				sci.selectRange(1e25, 1e26),
				sci.selectRange(1e25, 1e25),
				sci.selectRange(-1e25, 1e25),
				sci.selectRange(1e300, 1e301),
				sci.selectRange(1e300, 1e300),
				sci.selectRange(-1e300, 1e300),
				sci.selectRange(1e25, Infinity),
				sci.selectRange(Infinity, Infinity),
				eng.selectRange(1e21, 1e24),
				eng.selectRange(1e21, 1e22),
				eng.selectRange(1e24, 1e24),
				eng.selectRange(-1e24, 1e24),
				eng.selectRange(1e300, 1e303),
				eng.selectRange(1e300, 1e300),
				std.selectRange(-1, 1),
				std.selectRange(-0, 0),
			);
		}
		cases.join("|")
	`)
	wantFr := "many|many|many|many|many|many|many|many|other|other|many|many|many|many|many|many|one|one"
	wantEs := "many|many|many|many|many|many|many|many|other|other|many|many|many|many|many|many|one|other"
	if want := wantFr + "|" + wantEs; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}

	// Verify O(1) allocations for large exponents in selectRange.
	s, err := r.ParseScript(t.Context(), "plural_alloc.js", `
		globalThis.__sciFR = new Intl.PluralRules("fr", { notation: "scientific" });
		globalThis.__engFR = new Intl.PluralRules("fr", { notation: "engineering" });
	`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Evaluate(context.Background()); err != nil {
		t.Fatal(err)
	}
	const runs = 500
	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		{name: "scientific", src: `{ let r; for (let i = 0; i < 500; i++) r = __sciFR.selectRange(1e300, 1e301); r }`, want: "many"},
		{name: "engineering", src: `{ let r; for (let i = 0; i < 500; i++) r = __engFR.selectRange(1e300, 1e303); r }`, want: "many"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script, err := r.ParseScript(t.Context(), tc.name+".js", tc.src)
			if err != nil {
				t.Fatal(err)
			}
			// Warm up once before measuring.
			v, err := script.Evaluate(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if got := v.String(); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			v, err = script.Evaluate(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if got := v.String(); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			runtime.ReadMemStats(&after)
			bytesPerOp := (after.TotalAlloc - before.TotalAlloc) / runs
			if bytesPerOp > 4096 {
				t.Errorf("allocated %d bytes/op, want <= 4096", bytesPerOp)
			}
		})
	}
}
