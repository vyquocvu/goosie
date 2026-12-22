// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package intl_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"
	"weak"

	"github.com/hajimehoshi/ekuma"
	"github.com/hajimehoshi/ekuma/internal/limits"
	_ "github.com/hajimehoshi/ekuma/intl"
)

func TestDateTimeFormatRejectsPosixrules(t *testing.T) {
	dir := t.TempDir()
	// A TZif v1 file with one UTC time type and no transitions.
	data := make([]byte, 50)
	copy(data, "TZif")
	data[39] = 1 // Number of local time types.
	data[43] = 4 // Number of bytes in the abbreviation table.
	data = append(data, "UTC\x00"...)
	if err := os.WriteFile(filepath.Join(dir, "posixrules"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZONEINFO", dir)

	var vm ekuma.VM
	got := evalLocale(t, vm.InitialRealm(), `
		try {
			new Intl.DateTimeFormat("en", {timeZone: "posixrules"}).resolvedOptions().timeZone;
		} catch (e) {
			String(e instanceof RangeError);
		}
	`)
	if got != "true" {
		t.Errorf("DateTimeFormat with posixrules: got %s, want RangeError", got)
	}
}

func TestParseLocalizedDateString(t *testing.T) {
	var vm ekuma.VM
	if err := vm.SetLocale("wo"); err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Fatal(err)
	}
	vm.SetTimeZone(loc)
	// Wolof's daylight name contains an unmatched opening parenthesis.
	got := evalLocale(t, vm.InitialRealm(), `
		const date = new Date(Date.UTC(2020, 6, 1));
		new Date(Date.parse(date.toString())).toUTCString();
	`)
	if want := "Wed, 01 Jul 2020 00:00:00 GMT"; got != want {
		t.Errorf("parsing the localized Date string: got %q, want %q", got, want)
	}
}

func TestDateStringWithClosingParenthesis(t *testing.T) {
	var vm ekuma.VM
	vm.SetTimeZone(time.FixedZone("Office)", 0))
	got := evalLocale(t, vm.InitialRealm(), `
		const s = new Date(0).toString();
		[s, Date.parse(s)].join();
	`)
	if want := "Thu Jan 01 1970 00:00:00 GMT+0000 (Office)),0"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestDateStringWithCustomLocalZone(t *testing.T) {
	t.Setenv("TZ", "UTC")
	original := time.Local
	t.Cleanup(func() { time.Local = original })
	var vm ekuma.VM
	for _, tc := range []struct {
		name   string
		offset int
		want   string
	}{
		{
			name: "Office",
			want: "00:00:00 GMT+0000 (Office)",
		},
		{
			name:   "Europe/Berlin",
			offset: 3 * 60 * 60,
			want:   "03:00:00 GMT+0300 (Europe/Berlin)",
		},
	} {
		time.Local = time.FixedZone(tc.name, tc.offset)
		vm.SetTimeZone(time.Local)
		got := evalLocale(t, vm.InitialRealm(), `new Date(0).toTimeString()`)
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestTemporalToLocaleString(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		{
			name: "plain date",
			src:  `new Temporal.PlainDate(2024, 3, 1).toLocaleString("de")`,
			want: "1.3.2024",
		},
		{
			name: "zoned date-time",
			src:  `Temporal.ZonedDateTime.from("2024-03-01T10:00[Europe/Paris]").toLocaleString("en-US")`,
			want: "3/1/2024, 10:00:00 AM GMT+1",
		},
		// Date.prototype.toTemporalInstant creates an Instant before Temporal is used.
		{
			name: "instant from a date",
			src:  `new Date(0).toTemporalInstant().toLocaleString("en-US", {timeZone: "UTC"})`,
			want: "1/1/1970, 12:00:00 AM",
		},
		{
			name: "namespace",
			src:  `Object.getOwnPropertyNames(Temporal).join() + " " + Object.prototype.toString.call(Temporal)`,
			want: "Instant,Duration,PlainDate,PlainTime,PlainDateTime,PlainYearMonth,PlainMonthDay,ZonedDateTime,Now [object Temporal]",
		},
	} {
		var vm ekuma.VM
		s, err := vm.ParseScript(t.Context(), "test.js", tc.src)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		v, err := s.Evaluate(context.Background())
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if got := v.String(); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestLocaleSensitiveMethods(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		{
			name: "localeCompare",
			src:  `["a".localeCompare("B"), "ä".localeCompare("z", "sv"), "a".localeCompare("á", "en", {sensitivity: "base"})].join()`,
			want: "-1,1,0",
		},
		{
			// The chunks of a long string end at 65536 bytes, inside the last run here.
			name: "collation of long runs of combining marks",
			src: `var below = "̖", acute = "́", grave = "̀", x = "x".repeat(65500);
				var c = new Intl.Collator("en");
				var cmp = (a, b) => [a.localeCompare(b), c.compare(a, b)].join("/");
				[
					cmp("e" + below.repeat(30) + acute, "é" + below.repeat(30)),
					cmp("e" + below.repeat(31) + acute, "é" + below.repeat(31)),
					cmp("e" + (acute + below).repeat(20), "é" + below.repeat(20) + acute.repeat(19)),
					cmp("e" + (acute + below).repeat(2000), "é" + below.repeat(2000) + acute.repeat(1999)),
					cmp("e" + (acute + below).repeat(2000), "é" + below.repeat(2000) + acute.repeat(1998)),
					cmp(x + "e" + (acute + below).repeat(100), x + "é" + below.repeat(100) + acute.repeat(99)),
					cmp(x + "e" + (grave + below).repeat(100), x + "é" + below.repeat(100) + acute.repeat(99)),
					new Intl.Collator("en", {sensitivity: "accent"}).compare("E" + below.repeat(30) + acute, "é" + below.repeat(30)),
					new Intl.Collator("en", {ignorePunctuation: true}).compare("-e" + below.repeat(30) + acute, "é" + below.repeat(30)),
				].join()`,
			want: "0/0,0/0,0/0,0/0,1/1,0/0,1/1,0,0",
		},
		{
			name: "case mapping",
			src:  `"i".toLocaleUpperCase("tr") + "I".toLocaleLowerCase("az-Latn") + "i".toLocaleUpperCase("en")`,
			want: "İıI",
		},
		{
			// Lithuanian removes the dot above of i without composing the rest.
			name: "Lithuanian uppercasing",
			src:  `"i\u0307\u0301".toLocaleUpperCase("lt")`,
			want: "I\u0301",
		},
		{
			// U+0345 is case-ignorable, so the sigma after it is not final.
			name: "final sigma with a language",
			src:  `"\u0345Σ".toLocaleLowerCase("tr") + "\u0345Σ".toLocaleLowerCase("el")`,
			want: "\u0345σ\u0345σ",
		},
		{
			// The uppercase of SpecialCasing.txt adds the breathing, which Greek removes.
			name: "Greek uppercasing",
			src:  `"ὐ".toLocaleUpperCase("el")`,
			want: "Υ",
		},
		{
			name: "Greek diaeresis follows the form of the preceding accent",
			src:  `"α\u0301ί άι\u0301".toLocaleUpperCase("el")`,
			want: "ΑΙ\u0308 ΑΪ",
		},
		{
			name: "Greek eta with case-ignorable neighbors",
			src:  `"η\u0301 η\u0301'α α'ή".toLocaleUpperCase("el")`,
			want: "Η\u0301 Η'Α Α'Η",
		},
		{
			// A string longer than 65536 bytes is mapped in parts, and the language rules
			// need the context of the characters around a part's end.
			name: "case mapping around the end of a part",
			src: `var failed = [];
				for (var n = 65528; n < 65544; n++) {
					var p = "a".repeat(n);
					for (var [lang, c, upper] of [
						["tr", "İ", false], ["az", "İ", false], ["tr", "İ", false],
						["lt", "i̇", true], ["lt", "İ̀", false],
						["el", "ᾳ", true], ["el", "Ά", true], ["el", "άι", true],
					]) {
						var map = s => upper ? s.toLocaleUpperCase(lang) : s.toLocaleLowerCase(lang);
						if (map(p + c).slice(n) !== map(c)) {
							failed.push(lang + " " + n);
						}
					}
				}
				failed.join()`,
			want: "",
		},
		{
			name: "array toLocaleString",
			src:  `[1234.5, 1n].toLocaleString("de") + " " + new Float64Array([0.5]).toLocaleString("en", {style: "percent"})`,
			want: "1.234,5,1 50%",
		},
		{
			name: "Thai and Chinese word iteration",
			src: `Array.from(new Intl.Segmenter(undefined, {granularity: "word"}).segment(
				"😀เด็กๆกำลังเล่น，我研究生命起源。"), s => s.index + " " + s.segment).join("|")`,
			want: "0 😀|2 เด็กๆ|7 กำลัง|12 เล่น|16 ，|17 我|18 研究|20 生命|22 起源|24 。",
		},
		{
			name: "segment of a surrogate pair",
			src: `(() => {
				const s = new Intl.Segmenter("en", {granularity: "word"}).segment("a \u{1F600}b");
				const c = s.containing(3);
				return [c.segment, c.index, c.isWordLike, [...s].length].join();
			})()`,
			want: "\U0001F600,2,false,4",
		},
	} {
		var vm ekuma.VM
		s, err := vm.ParseScript(t.Context(), "test.js", tc.src)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		v, err := s.Evaluate(context.Background())
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if got := v.String(); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestFormatters(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		{
			name: "list contextual conjunctions",
			src:  `[new Intl.ListFormat("es").format(["agua", "iglesia"]), new Intl.ListFormat("es", {type: "disjunction"}).format(["siete", "ocho"]), new Intl.ListFormat("he").format(["שלום", "abc"])].join("; ")`,
			want: "agua e iglesia; siete u ocho; שלום ו-abc",
		},
		{
			// The elements are a megabyte each, and together longer than a string may be.
			name: "list longer than the string length limit",
			src:  `var s = "x".repeat(1 << 20); try { new Intl.ListFormat("en").format(Array(1100).fill(s)); "no error"; } catch (e) { String(e instanceof RangeError); }`,
			want: "true",
		},
		{
			// The variants are not compared in pairs.
			name: "many variants",
			src:  `var v = []; for (let i = 0; i < 100000; i++) v.push("v" + i.toString(36).padStart(4, "0")); String(Intl.getCanonicalLocales("en-" + v.join("-"))[0].length)`,
			want: "600002",
		},
		{
			// The parts of each element are made once, however many elements follow.
			name: "long list",
			src:  `String(new Intl.ListFormat("en").format(Array(100000).fill("a")).length)`,
			want: "300002",
		},
		{
			name: "regional date style clears inherited day numbering",
			src:  `new Intl.DateTimeFormat("zh-Hant-MO", {calendar: "chinese", dateStyle: "long", timeZone: "UTC"}).formatToParts(Date.UTC(2020, 4, 23)).find(p => p.type === "day").value`,
			want: "1",
		},
		{
			name: "relative time",
			src:  `[new Intl.RelativeTimeFormat("ja", {numeric: "auto"}).format(-1, "day"), new Intl.RelativeTimeFormat("ar-u-nu-arab").format(3, "hours")].join("; ")`,
			want: "昨日; خلال ٣ ساعات",
		},
		{
			name: "language names",
			src:  `["en-US", "zh-Hant-TW", "en-Latn-US", "de-1996"].map(c => new Intl.DisplayNames("en", {type: "language"}).of(c)).concat([new Intl.DisplayNames("en", {type: "language", style: "short"}).of("en-GB"), new Intl.DisplayNames("en", {type: "language", languageDisplay: "standard"}).of("en-US"), new Intl.DisplayNames("ja", {type: "language"}).of("zh-Hans-SG")]).join("; ")`,
			want: "American English; Traditional Chinese (Taiwan); American English (Latin); German (German orthography of 1996); UK English; English (United States); 簡体中国語 (シンガポール)",
		},
		{
			name: "language without a name",
			src:  `new Intl.DisplayNames("en", {type: "language"}).of("en-XY") + " " + new Intl.DisplayNames("en", {type: "language", fallback: "none"}).of("en-XY")`,
			want: "en-XY undefined",
		},
		{
			name: "untranslated variant with fallback none",
			src:  `const names = new Intl.DisplayNames("en", {type: "language", fallback: "none"}); [names.of("hmn-PAHAWH3"), names.of("hmn-unlisted")].map(String).join("; ")`,
			want: "Hmong (pahawh3); undefined",
		},
		{
			name: "other display names",
			src:  `[new Intl.DisplayNames("fr", {type: "region"}).of("de"), new Intl.DisplayNames("en", {type: "region", style: "short"}).of("GB"), new Intl.DisplayNames("en", {type: "script"}).of("hans"), new Intl.DisplayNames("de", {type: "currency", style: "narrow"}).of("usd"), new Intl.DisplayNames("en", {type: "calendar"}).of("islamic-civil"), new Intl.DisplayNames("en", {type: "dateTimeField", style: "short"}).of("month")].join("; ")`,
			want: "Allemagne; UK; Simplified; US-Dollar; Hijri Calendar (tabular, civil epoch); mo.",
		},
		{
			// The Arabic name of one year has no number, and Serbian separates the
			// fields of a numeric duration with periods.
			name: "durations",
			src:  `[new Intl.DurationFormat("ar", {style: "long"}).format({years: 1, months: 2}), new Intl.DurationFormat("sr", {style: "digital"}).format({hours: 1, minutes: 2, seconds: 3}), new Intl.DurationFormat("fr", {style: "long"}).format({hours: 1, minutes: 2, seconds: 3})].join("; ")`,
			want: "سنة وشهران; 1.02.03; 1\u00a0heure, 2 minutes et 3\u00a0secondes",
		},
		{
			name: "compact percent",
			src:  `[12345, 1.5].map(x => new Intl.NumberFormat("de", {style: "percent", notation: "compact"}).format(x)).join("; ")`,
			want: "1,2\u00A0Mio.\u00A0%; 150\u00A0%",
		},
		{
			// Swahili has compact patterns with a negative subpattern.
			name: "compact negative subpatterns",
			src:  `[12345, -12345].map(x => new Intl.NumberFormat("sw", {notation: "compact"}).format(x)).join("; ")`,
			want: "elfu\u00A012; elfu\u00A0-12",
		},
		{
			// All the marks belong to the same vowel, even across interruption checks.
			name: "Greek uppercasing of a long run of marks",
			src:  `String(("α" + "\u0301\u0308".repeat(2 ** 16)).toLocaleUpperCase("el") === "Α\u0308")`,
			want: "true",
		},
		{
			name: "compact magnitudes above 10^14",
			src:  `new Intl.NumberFormat("ja", {notation: "compact"}).format(1e16)`,
			want: "1京",
		},
		{
			name: "plural of scientific notation",
			src:  `[1000, 0.002].map(x => new Intl.NumberFormat("ru", {style: "unit", unit: "meter", unitDisplay: "long", notation: "scientific"}).format(x)).join("; ")`,
			want: "1E3 метров; 2E-3 метра",
		},
		{
			name: "plural of infinity and not-a-number",
			src:  `[new Intl.NumberFormat("ru", {style: "unit", unit: "meter", unitDisplay: "long"}).format(Infinity), new Intl.NumberFormat("fr", {style: "currency", currency: "USD", currencyDisplay: "name"}).format(NaN)].join("; ")`,
			want: "∞ метра; NaN dollars des États-Unis",
		},
		{
			name: "duration toLocaleString",
			src:  `Temporal.Duration.from("PT1H30M").toLocaleString("de", {style: "long"})`,
			want: "1 Stunde, 30 Minuten",
		},
	} {
		var vm ekuma.VM
		s, err := vm.ParseScript(t.Context(), "test.js", tc.src)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		v, err := s.Evaluate(context.Background())
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if got := v.String(); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestCancelFormatting checks that a context stops formatting or mapping a long value or a long
// list.
func TestCancelFormatting(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "BigInt.prototype.toLocaleString",
			src:  `((1n << (1n << 23n)) - 1n).toLocaleString()`,
		},
		{
			name: "Intl.NumberFormat.prototype.format with a BigInt",
			src:  `new Intl.NumberFormat().format((1n << (1n << 23n)) - 1n)`,
		},
		{
			name: "a list of locales without elements",
			src:  `Intl.getCanonicalLocales({length: 2 ** 53})`,
		},
		{
			// A prototype index prevents SkipHoles from short-circuiting the huge sparse length.
			name: "Array.prototype.toLocaleString of holes",
			src:  `var a = Object.create({0: ""}); a.length = 2 ** 32 - 1; Array.prototype.toLocaleString.call(a)`,
		},
		{
			name: "Greek uppercasing",
			src:  `"I\u0300a".repeat(2 ** 23).toLocaleUpperCase("el")`,
		},
		{
			name: "Lithuanian lowercasing",
			src:  `"I\u0300a".repeat(2 ** 23).toLocaleLowerCase("lt")`,
		},
		{
			// The marks have no boundary of a normalization form between them.
			name: "Lithuanian uppercasing of a run of marks",
			src:  `("a" + "\u0327\u0328\u0301".repeat(2 ** 22)).toLocaleUpperCase("lt")`,
		},
		{
			name: "Greek uppercasing of a run of marks",
			src:  `("\u03b1" + "\u0301\u0308".repeat(2 ** 24)).toLocaleUpperCase("el")`,
		},
		{
			name: "collation of a run of marks",
			src:  `new Intl.Collator().compare("a" + "\u0327\u0328\u0301".repeat(2 ** 22), "b")`,
		},
	} {
		var vm ekuma.VM
		s, err := vm.ParseScript(t.Context(), "test.js", tc.src)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		if _, err := s.Evaluate(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: got %v, want context.DeadlineExceeded", tc.name, err)
		}
		cancel()
	}
}

// TestCancelElementLookups checks that a loop over the elements of an array-like object stops at the
// next element when its context is done.
func TestCancelElementLookups(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "locales",
			src:  `Intl.getCanonicalLocales({ get 0() { cancel(); return "en"; }, 1: "en", length: 2 });`,
		},
		{
			name: "toLocaleString",
			src:  `Array.prototype.toLocaleString.call({ get 0() { cancel(); }, length: 2 });`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var vm ekuma.VM
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if err := vm.Global().Set(t.Context(), "cancel", vm.FuncOf("cancel", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
					cancel()
					// Wait until the VM has received the cancellation.
					synctest.Wait()
					return nil, nil
				})); err != nil {
					t.Fatal(err)
				}
				s, err := vm.ParseScript(t.Context(), "test.js", tc.src)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := s.Evaluate(ctx); !errors.Is(err, context.Canceled) {
					t.Errorf("got %v, want context.Canceled", err)
				}
			})
		})
	}
}

func BenchmarkIntlDurationFormat(b *testing.B) {
	var vm ekuma.VM
	ctx := b.Context()
	initScript, err := vm.ParseScript(b.Context(), "init.js", `
		const dfLong = new Intl.DurationFormat("en-US", { style: "long" });
		const dfDigital = new Intl.DurationFormat("en-US", { style: "digital" });
		const dur = { days: 1, hours: 2, minutes: 3, seconds: 4, milliseconds: 500 };
	`)
	if err != nil {
		b.Fatal(err)
	}
	if _, err := initScript.Evaluate(ctx); err != nil {
		b.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		src  string
	}{
		{name: "Long", src: `dfLong.format(dur)`},
		{name: "Digital", src: `dfDigital.format(dur)`},
	} {
		b.Run(tc.name, func(b *testing.B) {
			s, err := vm.ParseScript(b.Context(), "bench.js", tc.src)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := s.Evaluate(ctx); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestArrayToLocaleStringAndSegmenter(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()
	// Huge sparse array should short-circuit via SkipHoles with RangeError rather than hanging.
	s, err := vm.ParseScript(t.Context(), "sparse.js", `
		let errName = "";
		try {
			const a = [];
			a.length = 2 ** 32 - 1;
			a.toLocaleString();
		} catch (e) {
			errName = e.name;
		}
		const sparse = [1, , , 4].toLocaleString("en-US");
		const proto = Object.setPrototypeOf([1, , 3], Object.assign(Object.create(Array.prototype), { 1: 2 })).toLocaleString("en-US");
		const ta = new Int16Array([-10, 0, 10]).toLocaleString("en-US");
		const seg = new Intl.Segmenter("en", { granularity: "grapheme" });
		const input = "a😀\uD800b";
		const parts = [...seg.segment(input)].map(x => [x.segment, x.index, x.input === input]);
		JSON.stringify({ errName, sparse, proto, ta, parts });
	`)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.Evaluate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"errName":"RangeError","sparse":"1,,,4","proto":"1,2,3","ta":"-10,0,10","parts":[["a",0,true],["😀",1,true],["\ud800",3,true],["b",4,true]]}`
	if got := v.String(); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func BenchmarkIntlOptimizations(b *testing.B) {
	var vm ekuma.VM
	ctx := b.Context()
	initScript, err := vm.ParseScript(b.Context(), "init.js", `
		const sparseArr = new Array(2000);
		sparseArr[0] = "start";
		sparseArr[1999] = "end";
		const seg = new Intl.Segmenter("en", { granularity: "word" });
		const text = "The quick brown fox jumps over the lazy dog. ".repeat(20);
		const prCompact = new Intl.PluralRules("en", { notation: "compact" });
	`)
	if err != nil {
		b.Fatal(err)
	}
	if _, err := initScript.Evaluate(ctx); err != nil {
		b.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		src  string
	}{
		{name: "ArrayToLocaleStringSparse", src: `sparseArr.toLocaleString("en-US")`},
		{name: "SegmenterWordIterate", src: `{ let c = 0; for (const s of seg.segment(text)) c += s.segment.length; c }`},
		{name: "PluralRulesCompactSelect", src: `{ let c = 0; for (let i = 0; i < 200; i++) if (prCompact.select(123456 + i) === "other") c++; c }`},
		{name: "NumberToLocaleString", src: `(1234.5).toLocaleString("en-US")`},
		{name: "NewNumberFormat", src: `new Intl.NumberFormat("en-US")`},
	} {
		b.Run(tc.name, func(b *testing.B) {
			s, err := vm.ParseScript(b.Context(), "bench.js", tc.src)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := s.Evaluate(ctx); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestCrossRealmToLocaleStringCycle(t *testing.T) {
	var vm ekuma.VM
	r1 := vm.NewRealm()
	r2 := vm.NewRealm()
	if err := vm.Global().Set(t.Context(), "r1", r1.Global()); err != nil {
		t.Fatal(err)
	}
	if err := vm.Global().Set(t.Context(), "r2", r2.Global()); err != nil {
		t.Fatal(err)
	}

	got := evalLocale(t, vm.InitialRealm(), `
		const a = [null, "x"];
		a[0] = a;
		Object.setPrototypeOf(a, r2.Array.prototype);
		if (r1.Array.prototype.toLocaleString.call(a) !== ",x") {
			throw new Error("toLocaleString: " + r1.Array.prototype.toLocaleString.call(a));
		}

		const b = [null, 1234.5];
		b[0] = b;
		Object.setPrototypeOf(b, r2.Array.prototype);
		if (r1.Array.prototype.toLocaleString.call(b, "de") !== ",1.234,5") {
			throw new Error("toLocaleString(de): " + r1.Array.prototype.toLocaleString.call(b, "de"));
		}

		// TypedArray.prototype.toLocaleString re-entering both a cyclic array and itself across realms.
		const ta = new r1.Uint8Array([1, 2]);
		const cyc = [ta, "end"];
		Object.setPrototypeOf(cyc, r2.Array.prototype);
		r1.Number.prototype.toLocaleString = function () {
			if (this.valueOf() === 1) {
				return r2.Array.prototype.toLocaleString.call(cyc) + "|" + r2.Uint8Array.prototype.toLocaleString.call(ta);
			}
			return "two";
		};
		if (r1.Array.prototype.toLocaleString.call(cyc) !== "|,two,end") {
			throw new Error("typedarray cycle: " + r1.Array.prototype.toLocaleString.call(cyc));
		}

		// Exception thrown mid-traversal across realms unwinds active localeJoin guards.
		let shouldThrow = true;
		const bomb = {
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
	if got != "ok" {
		t.Fatalf("got %q, want ok", got)
	}
}

func TestDateToLocaleStringHostTimeZoneChange(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("the host time zone is the JavaScript host's on js, which time.Local does not change")
	}
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatal(err)
	}
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	original := time.Local
	t.Cleanup(func() { time.Local = original })

	var vm ekuma.VM
	realm := vm.InitialRealm()

	time.Local = tokyo
	gotTokyo := evalLocale(t, realm, `
		[new Date(0).toLocaleString("en-US"), new Date(0).toLocaleDateString("en-US"), new Date(0).toLocaleTimeString("en-US")].join("|");
	`)
	if want := "1/1/1970, 9:00:00 AM|1/1/1970|9:00:00 AM"; gotTokyo != want {
		t.Errorf("Asia/Tokyo: got %q, want %q", gotTokyo, want)
	}

	time.Local = newYork
	gotNY := evalLocale(t, realm, `
		[new Date(0).toLocaleString("en-US"), new Date(0).toLocaleDateString("en-US"), new Date(0).toLocaleTimeString("en-US")].join("|");
	`)
	if want := "12/31/1969, 7:00:00 PM|12/31/1969|7:00:00 PM"; gotNY != want {
		t.Errorf("America/New_York: got %q, want %q", gotNY, want)
	}
}

func TestDateTimeFormatNumberingSystemFractionalSeconds(t *testing.T) {
	var vm ekuma.VM
	realm := vm.InitialRealm()

	// Warm the format and generator caches with the default numbering systems first so
	// subsequent overrides on the same base locales also exercise cache key separation.
	_ = evalLocale(t, realm, `
		const warmOpts = {
			minute: "numeric",
			second: "numeric",
			fractionalSecondDigits: 3,
			timeZone: "UTC",
		};
		new Intl.DateTimeFormat("en", warmOpts).format(123);
		new Intl.DateTimeFormat("ar-EG", warmOpts).format(123);
	`)

	for _, tc := range []struct {
		name      string
		locale    string
		nu        string
		tagLocale string
		wantFmt   string
	}{
		{
			name:      "en with arab option",
			locale:    "en",
			nu:        "arab",
			tagLocale: "en-u-nu-arab",
			wantFmt:   "٠٠:٠٠\u066b١٢٣",
		},
		{
			name:      "ar-EG with latn option",
			locale:    "ar-EG",
			nu:        "latn",
			tagLocale: "ar-EG-u-nu-latn",
			wantFmt:   "00:00.123",
		},
		{
			name:      "en-u-nu-arab overridden by latn option",
			locale:    "en-u-nu-arab",
			nu:        "latn",
			tagLocale: "en-u-nu-latn",
			wantFmt:   "00:00.123",
		},
	} {
		src := `(() => {
			const baseOpts = {
				minute: "numeric",
				second: "numeric",
				fractionalSecondDigits: 3,
				timeZone: "UTC",
			};
			const optOpts = Object.assign({ numberingSystem: "` + tc.nu + `" }, baseOpts);
			const fromOpt = new Intl.DateTimeFormat("` + tc.locale + `", optOpts);
			const fromTag = new Intl.DateTimeFormat("` + tc.tagLocale + `", baseOpts);

			const fmtOpt = fromOpt.format(123);
			const fmtTag = fromTag.format(123);
			if (fmtOpt !== fmtTag) {
				return "format mismatch: opt=" + fmtOpt + " tag=" + fmtTag;
			}

			const partsOpt = JSON.stringify(fromOpt.formatToParts(123));
			const partsTag = JSON.stringify(fromTag.formatToParts(123));
			if (partsOpt !== partsTag) {
				return "formatToParts mismatch: opt=" + partsOpt + " tag=" + partsTag;
			}

			const rangeOpt = fromOpt.formatRange(123, 4567);
			const rangeTag = fromTag.formatRange(123, 4567);
			if (rangeOpt !== rangeTag) {
				return "formatRange mismatch: opt=" + rangeOpt + " tag=" + rangeTag;
			}

			const rangePartsOpt = JSON.stringify(fromOpt.formatRangeToParts(123, 4567));
			const rangePartsTag = JSON.stringify(fromTag.formatRangeToParts(123, 4567));
			if (rangePartsOpt !== rangePartsTag) {
				return "formatRangeToParts mismatch: opt=" + rangePartsOpt + " tag=" + rangePartsTag;
			}

			const localeTime = new Date(123).toLocaleTimeString("` + tc.locale + `", optOpts);
			if (localeTime !== fmtOpt) {
				return "toLocaleTimeString mismatch: got=" + localeTime + " want=" + fmtOpt;
			}

			return fmtOpt;
		})()`
		if got := evalLocale(t, realm, src); got != tc.wantFmt {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.wantFmt)
		}
	}
}

func TestLocaleTimeZones(t *testing.T) {
	var vm ekuma.VM
	got := evalLocale(t, vm.InitialRealm(), `
		const supported = new Set(Intl.supportedValuesOf("timeZone"));
		["CL", "MX", "UA", "US", "ZZ"].flatMap(region =>
			new Intl.Locale("en-" + region).getTimeZones().filter(z => !supported.has(z))
		).join()
	`)
	if got != "" {
		t.Errorf("getTimeZones returned unsupported zones %s", got)
	}
}

func TestDateTimeFormatRangeMixedFieldLetters(t *testing.T) {
	var vm ekuma.VM
	realm := vm.InitialRealm()

	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		{
			name: "fa-IR persian yMMMM formatRange",
			src:  `new Intl.DateTimeFormat("fa-IR", { year: "numeric", month: "long", timeZone: "UTC" }).formatRange(Date.UTC(2024, 2, 20), Date.UTC(2024, 4, 21))`,
			want: "فروردین تا خرداد ۱۴۰۳",
		},
		{
			name: "fa-IR persian yMMM formatRange",
			src:  `new Intl.DateTimeFormat("fa-IR", { year: "numeric", month: "short", timeZone: "UTC" }).formatRange(Date.UTC(2024, 2, 20), Date.UTC(2024, 4, 21))`,
			want: "فروردین تا خرداد ۱۴۰۳",
		},
		{
			name: "fa-IR persian yMMMM formatRangeToParts month sources",
			src:  `new Intl.DateTimeFormat("fa-IR", { year: "numeric", month: "long", timeZone: "UTC" }).formatRangeToParts(Date.UTC(2024, 2, 20), Date.UTC(2024, 4, 21)).filter(p => p.type === "month").map(p => p.source + ":" + p.value).join(",")`,
			want: "startRange:فروردین,endRange:خرداد",
		},
		{
			name: "fa-IR persian yMMMd formatRangeToParts month sources",
			src:  `new Intl.DateTimeFormat("fa-IR", { year: "numeric", month: "short", day: "numeric", timeZone: "UTC" }).formatRangeToParts(Date.UTC(2024, 2, 20), Date.UTC(2024, 4, 25)).filter(p => p.type === "month").map(p => p.source + ":" + p.value).join(",")`,
			want: "startRange:فروردین,endRange:خرداد",
		},
		{
			name: "fa-u-ca-gregory yMMMM formatRange",
			src:  `new Intl.DateTimeFormat("fa-u-ca-gregory", { year: "numeric", month: "long", timeZone: "UTC" }).formatRange(Date.UTC(2024, 0, 10), Date.UTC(2024, 2, 15))`,
			want: "ژانویه تا مارس ۲۰۲۴",
		},
		{
			name: "fa-u-ca-islamic yMMMM formatRange",
			src:  `new Intl.DateTimeFormat("fa-u-ca-islamic", { year: "numeric", month: "long", timeZone: "UTC" }).formatRange(Date.UTC(2024, 0, 10), Date.UTC(2024, 2, 15))`,
			want: "جمادی\u200cالثانی تا رمضان ۱۴۴۵ ه‍.ق.",
		},
		{
			name: "kek-u-ca-buddhist IMMMEd formatRange",
			src:  `new Intl.DateTimeFormat("kek-u-ca-buddhist", { weekday: "short", month: "short", day: "numeric", timeZone: "UTC" }).formatRange(Date.UTC(2024, 0, 1), Date.UTC(2024, 0, 4))`,
			want: "2, 1 Xbʼeen Po - ROʼ,4 Xbʼeen Po",
		},
		{
			name: "kek-u-ca-buddhist IMMMEd formatRangeToParts weekday sources",
			src:  `new Intl.DateTimeFormat("kek-u-ca-buddhist", { weekday: "short", month: "short", day: "numeric", timeZone: "UTC" }).formatRangeToParts(Date.UTC(2024, 0, 1), Date.UTC(2024, 0, 4)).filter(p => p.type === "weekday").map(p => p.source + ":" + p.value).join(",")`,
			want: "startRange:2,endRange:ROʼ",
		},
	} {
		if got := evalLocale(t, realm, tc.src); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestArrayToLocaleStringCancel(t *testing.T) {
	var vm ekuma.VM
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var calls int
	cancelFn := vm.FuncOf("cancelNow", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		cancel()
		return nil, nil
	})
	countFn := vm.FuncOf("recordCall", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		calls++
		return nil, nil
	})
	if err := vm.Global().Set(ctx, "cancelNow", cancelFn); err != nil {
		t.Fatal(err)
	}
	if err := vm.Global().Set(ctx, "recordCall", countFn); err != nil {
		t.Fatal(err)
	}

	s, err := vm.ParseScript(ctx, "cancel.js", `
		const big = "a".repeat(1 << 20);
		let n = 0;
		const elem = {
			toLocaleString() {
				recordCall();
				if (++n === 2) {
					cancelNow();
				}
				return big;
			}
		};
		new Array(128).fill(elem).toLocaleString();
	`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Evaluate(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Evaluate error = %v, want context.Canceled", err)
	}
	if calls > 3 {
		t.Errorf("toLocaleString called %d times after cancellation, want <= 3", calls)
	}
}

func TestDateTimeFormatPartialDateRanges(t *testing.T) {
	var vm ekuma.VM
	got := evalLocale(t, vm.InitialRealm(), `(() => {
        const start = Date.UTC(2024,0,1);
        for (const time of [{timeZoneName:"shortOffset"}, {timeZoneName:"longOffset"}, {second:"numeric"}, {dayPeriod:"long"}]) {
            const f = new Intl.DateTimeFormat("en", {day:"numeric", hour:"numeric", timeZone:"UTC", ...time});
            for (const [end, fields] of [[start+43200000, []], [Date.UTC(2024,1,1), ["month"]], [Date.UTC(2025,5,1), ["month","year"]], [Date.UTC(-1,0,1), ["month","year","era"]]]) {
                const parts=f.formatRangeToParts(start,end);
                if (parts.map(p=>p.value).join("") !== f.formatRange(start,end)) return "inconsistent parts";
                if (fields.length===0 && !parts.some(p=>p.type==="day" && p.source==="shared")) return "unshared date: "+JSON.stringify(parts);
                for (const field of fields) {
                    for (const source of ["startRange","endRange"]) {
                        if (!parts.some(p=>p.type===field && p.source===source)) return JSON.stringify([time,field,parts]);
                    }
                }
            }
        }
        return "ok";
    })()`)
	if got != "ok" {
		t.Errorf("range fields: %s", got)
	}
}

func TestPlainMonthDayRangeReferenceYears(t *testing.T) {
	var vm ekuma.VM
	got := evalLocale(t, vm.InitialRealm(), `(() => {
        const md = Temporal.PlainMonthDay;
        const hebrew = monthCode => md.from({calendar:"hebrew", monthCode, day:1});
        for (const [a,b,options] of [
            [new md(5,1,"iso8601",1970),new md(5,1,"iso8601",1972),{month:"short",day:"numeric"}],
            [new md(1,1,"iso8601",-1),new md(1,2,"iso8601",1972),{dateStyle:"long"}],
            [hebrew("M05L"),hebrew("M07"),{month:"long",day:"numeric"}]
        ]) {
            const f = new Intl.DateTimeFormat("en",{calendar:a.calendarId,timeZone:"UTC",...options});
            const parts=f.formatRangeToParts(a,b);
            if (parts.some(p=>!["literal","month","day"].includes(p.type))) return JSON.stringify(parts);
            for (const [source,date] of [["startRange",a],["endRange",b]]) {
                if (parts.filter(p=>p.source===source).map(p=>p.value).join("")!==f.format(date)) return JSON.stringify(parts);
            }
            if (f.formatRange(a,b)!==parts.map(p=>p.value).join("")) return "inconsistent parts";
        }
        return "ok";
    })()`)
	if got != "ok" {
		t.Errorf("month-day range: %s", got)
	}
}

func TestCollatorLargeSuffix(t *testing.T) {
	var vm ekuma.VM
	got := evalLocale(t, vm.InitialRealm(), `
		const tail = "x".repeat(10 << 20);
		const compare = new Intl.Collator("fr-CA", {numeric: true, ignorePunctuation: true}).compare;
		String(compare("a" + tail, "b" + tail) < 0)
	`)
	if got != "true" {
		t.Error("incorrect primary order with a large suffix")
	}
}

func TestNumberPartLifetime(t *testing.T) {
	for _, tc := range []struct {
		name, input, options, kind, want string
	}{
		{
			name:    "trimmed",
			input:   strconv.Quote(strings.Repeat(" ", 12278) + "123456789" + strings.Repeat("1", 4086) + "e-4086"),
			options: "maximumFractionDigits:0, useGrouping:false",
			kind:    "integer",
			want:    "123456789",
		},
		{
			name:    "fraction",
			input:   `"1." + "1".repeat(1500000) + "e0"`,
			options: "minimumFractionDigits:20",
			kind:    "fraction",
			want:    "11111111111111111111",
		},
		{
			name:    "integer",
			input:   `"12345678901234567890." + "1".repeat(1500000)`,
			options: "maximumFractionDigits:0, useGrouping:false",
			kind:    "integer",
			want:    "12345678901234567890",
		},
		{
			name:    "grouped",
			input:   `10n ** 1500000n`,
			options: `minimumFractionDigits:20, useGrouping:"auto"`,
			kind:    "fraction",
			want:    "00000000000000000000",
		},
	} {
		for _, method := range []string{"formatToParts", "formatRangeToParts"} {
			t.Run(tc.name+"/"+method, func(t *testing.T) {
				if tc.name == "grouped" && (testing.Short() || limits.SmallAddressSpace) {
					t.Skip("materializes a million part records")
				}
				var vm ekuma.VM
				var part ekuma.Value
				var ref weak.Pointer[byte]
				func() {
					// The input is observable here. The temporary decimal and
					// formatted buffers are checked in the number package.
					s, err := vm.ParseScript(t.Context(), "parts.js", `
						(() => {
							const x = `+tc.input+`;
							const f = new Intl.NumberFormat("en", {`+tc.options+`});
							const parts = f.`+method+`(x, 2);
							return [x, parts.find(p => p.type === "`+tc.kind+`").value];
						})()`)
					if err != nil {
						t.Fatal(err)
					}
					result, err := s.Evaluate(t.Context())
					if err != nil {
						t.Fatal(err)
					}
					part, err = result.Get(t.Context(), "1")
					if err != nil {
						t.Fatal(err)
					}
					if tc.name != "grouped" {
						input, err := result.Get(t.Context(), "0")
						if err != nil {
							t.Fatal(err)
						}
						ref = weak.Make(unsafe.StringData(input.String()))
						runtime.KeepAlive(input)
					}
				}()
				runtime.GC()
				runtime.GC()
				if ref.Value() != nil {
					t.Error("part retained the input string")
				}
				if got := part.String(); got != tc.want {
					t.Errorf("got %q, want %q", got, tc.want)
				}
			})
		}
	}
}
