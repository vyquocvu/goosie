// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build !wasm

package intl_test

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hajimehoshi/ekuma"
	_ "github.com/hajimehoshi/ekuma/intl"
)

// diffScript evaluates a curated combinatorial matrix of ECMA-402 Intl calls and prints
// tab-separated "id\tvalue" lines so Ekuma and a reference JS engine (e.g. Node/V8) can be
// compared directly.
const diffScript = `
(function () {
	const out = [];
	function record(id, fn) {
		try {
			const v = fn();
			out.push(id + "\tOK:" + JSON.stringify(v));
		} catch (e) {
			out.push(id + "\tERR:" + (e && e.name ? e.name : String(e)));
		}
	}

	// Normalize English thin-space en-dash separators (ICU) to ordinary-space en-dash (Ekuma
	// web-compatible spacing) so real formatting/field regressions on English ranges are never
	// masked by the intentional spacing difference.
	function normEnRange(loc, v) {
		if (!loc.startsWith("en")) return v;
		return {
			f1: v.f1,
			f2: v.f2,
			r: v.r.replace(/\u2009–\u2009/g, " – "),
			rp: v.rp.map((p) => (p.type === "literal" ? { ...p, value: p.value.replace(/\u2009–\u2009/g, " – ") } : p)),
		};
	}

	// 1. Intl.Locale: canonicalization, -u-rg-/-u-sd- overrides, Zzzz/ZZ placeholders, aliases.
	const localeTags = [
		"en-US",
		"en-Zzzz",
		"en-ZZ",
		"en-Zzzz-ZZ",
		"und-Zzzz",
		"und-ZZ",
		"zh-Zzzz-TW",
		"th-TH-u-rg-uszzzz",
		"en-US-u-rg-gbzzzz",
		"ja-JP-u-rg-dezzzz",
		"de-DE-u-sd-deby",
		"en-u-rg-usca",
		"en-u-rg-ukzzzz",
		"en-u-rg-840zzzz",
		"sr-Cyrl-YU",
		"sh",
	];
	for (const tag of localeTags) {
		record("locale.core:" + tag, () => {
			const l = new Intl.Locale(tag);
			return {
				str: l.toString(),
				max: l.maximize().toString(),
				min: l.minimize().toString(),
				cals: l.getCalendars(),
				hcs: l.getHourCycles(),
				week: l.getWeekInfo(),
			};
		});
		record("locale.tzs:" + tag, () => new Intl.Locale(tag).getTimeZones());
	}

	// 2. Intl.DateTimeFormat: single format, formatToParts, formatRange, formatRangeToParts,
	//    negative years, localized minus sign, non-Gregorian calendars, resolved-pattern ranges.
	const dtfCases = [
		["en-single-month-long", "en-US", { month: "long", timeZone: "UTC" }, Date.UTC(2024, 0, 15), Date.UTC(2025, 0, 15)],
		["en-single-month-2digit", "en-US", { month: "2-digit", timeZone: "UTC" }, Date.UTC(2024, 0, 15), Date.UTC(2025, 0, 15)],
		["ja-month-day-cross-year", "ja-JP", { month: "2-digit", day: "2-digit", timeZone: "UTC" }, Date.UTC(2024, 11, 20), Date.UTC(2025, 0, 5)],
		["zh-month-day-cross-year", "zh-CN", { month: "numeric", day: "numeric", timeZone: "UTC" }, Date.UTC(2024, 11, 20), Date.UTC(2025, 0, 5)],
		["cs-month-year", "cs-CZ", { year: "numeric", month: "long", timeZone: "UTC" }, Date.UTC(2024, 8, 1), Date.UTC(2024, 10, 1)],
		["ja-japanese-era-range", "ja-JP-u-ca-japanese", { year: "numeric", month: "numeric", day: "numeric", timeZone: "UTC" }, Date.UTC(2019, 3, 30), Date.UTC(2019, 4, 1)],
		["th-buddhist-year-range", "th-TH-u-ca-buddhist", { year: "numeric", timeZone: "UTC" }, Date.UTC(2024, 0, 1), Date.UTC(2025, 0, 1)],
		["en-neg-year-2digit-iso", "en-US-u-ca-iso8601", { year: "2-digit", month: "2-digit", day: "2-digit", timeZone: "UTC" }, Date.UTC(-1, 0, 15), Date.UTC(-100, 0, 15)],
		["en-neg-year-numeric-iso", "en-US-u-ca-iso8601", { year: "numeric", month: "numeric", day: "numeric", timeZone: "UTC" }, Date.UTC(-1, 0, 15), Date.UTC(-100, 0, 15)],
		["ar-neg-year-buddhist", "ar-EG-u-ca-buddhist-nu-arab", { year: "2-digit", month: "2-digit", day: "2-digit", timeZone: "UTC" }, Date.UTC(-600, 0, 15), Date.UTC(-550, 0, 15)],
		["fa-neg-year-persian", "fa-IR-u-ca-persian-nu-arabext", { year: "numeric", month: "numeric", day: "numeric", timeZone: "UTC" }, Date.UTC(0, 0, 15), Date.UTC(100, 0, 15)],
		["de-datetime-range", "de-DE", { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", timeZone: "UTC" }, Date.UTC(2024, 5, 1, 9, 0), Date.UTC(2024, 5, 1, 17, 30)],
		["fr-same-month-range", "fr-FR", { year: "numeric", month: "long", day: "numeric", timeZone: "UTC" }, Date.UTC(2024, 5, 1), Date.UTC(2024, 5, 15)],
		["en-chinese-era", "en-US-u-ca-chinese", { year: "numeric", month: "short", day: "numeric", timeZone: "UTC" }, Date.UTC(2024, 2, 15), Date.UTC(2025, 2, 15)],
		["he-hebrew-range", "he-IL-u-ca-hebrew", { year: "numeric", month: "long", day: "numeric", timeZone: "UTC" }, Date.UTC(2024, 2, 15), Date.UTC(2024, 3, 15)],
	];
	for (const [name, loc, opts, d1, d2] of dtfCases) {
		record("dtf:" + name, () => {
			const f = new Intl.DateTimeFormat(loc, opts);
			const lo = Math.min(d1, d2);
			const hi = Math.max(d1, d2);
			return normEnRange(loc, {
				f1: f.format(d1),
				f2: f.format(d2),
				r: f.formatRange(lo, hi),
				rp: f.formatRangeToParts(lo, hi),
			});
		});
	}

	// 3. Intl.PluralRules: notations, compactDisplay, select, selectRange.
	const prCases = [
		["en-compact-short", "en-US", { notation: "compact", compactDisplay: "short" }, [0, 1, 1000, 1500, 1000000]],
		["fr-compact-long", "fr-FR", { notation: "compact", compactDisplay: "long" }, [1, 1000, 1000000, 2000000]],
		["en-scientific", "en-US", { notation: "scientific" }, [0, 1, 10, 1000]],
		["en-engineering", "en-US", { notation: "engineering" }, [0, 1, 1000, 1500]],
		["sr-standard", "sr-RS", { minimumFractionDigits: 1 }, [0, 1, 2, 5, 21]],
		["pl-standard", "pl-PL", {}, [0, 1, 2, 5, 12, 22]],
		["ar-standard", "ar-EG", {}, [0, 1, 2, 3, 11, 100]],
		["en-ordinal", "en-US", { type: "ordinal" }, [0, 1, 2, 3, 4, 11, 21, 22, 23]],
	];
	for (const [name, loc, opts, nums] of prCases) {
		record("pr.select:" + name, () => {
			const pr = new Intl.PluralRules(loc, opts);
			return {
				cats: pr.resolvedOptions().pluralCategories,
				sel: nums.map((n) => pr.select(n)),
				rng: pr.selectRange(nums[0], nums[nums.length - 1]),
			};
		});
	}

	// 4. Intl.DurationFormat: TwoDigitHours locales across long/short/narrow/digital.
	if (typeof Intl.DurationFormat === "function") {
		const dfLocales = ["en-US", "de-DE", "fr-FR", "sv-SE", "ja-JP"];
		const dfOptSets = [
			["long", { style: "long" }],
			["short", { style: "short" }],
			["narrow", { style: "narrow" }],
			["digital", { style: "digital" }],
			["long-numeric-hours", { style: "long", hours: "numeric" }],
			["digital-2digit-hours", { style: "digital", hours: "2-digit" }],
		];
		const dur = { hours: 1, minutes: 2, seconds: 3, milliseconds: 450 };
		for (const loc of dfLocales) {
			for (const [oname, opts] of dfOptSets) {
				record("dur:" + loc + ":" + oname, () => {
					const df = new Intl.DurationFormat(loc, opts);
					return {
						ro: df.resolvedOptions(),
						f: df.format(dur),
						p: df.formatToParts(dur),
					};
				});
			}
		}
	}

	// 5. Intl.NumberFormat: percent bidi, compact, accounting, unit ranges.
	const nfCases = [
		["ar-percent", "ar-EG", { style: "percent" }, [0.5, -0.25]],
		["en-compact-long", "en-US", { notation: "compact", compactDisplay: "long" }, [1000, 1500000]],
		["de-currency-acct", "de-DE", { style: "currency", currency: "EUR", currencySign: "accounting" }, [-12.5, 12.5]],
		["en-unit-range", "en-US", { style: "unit", unit: "meter", unitDisplay: "short" }, [-5, 10]],
		["en-strip-zero", "en-US", { minimumFractionDigits: 2, trailingZeroDisplay: "stripIfInteger" }, [1, 1.5]],
	];
	for (const [name, loc, opts, pair] of nfCases) {
		record("nf.str:" + name, () => {
			const nf = new Intl.NumberFormat(loc, opts);
			return {
				f0: nf.format(pair[0]),
				p0: nf.formatToParts(pair[0]),
				r: nf.formatRange(pair[0], pair[1]),
			};
		});
		record("nf.rp:" + name, () => new Intl.NumberFormat(loc, opts).formatRangeToParts(pair[0], pair[1]));
	}

	// 6. Intl.ListFormat, DisplayNames, RelativeTimeFormat, Segmenter.
	record("list:es-contextual", () => {
		const lf = new Intl.ListFormat("es", { type: "conjunction" });
		return [lf.format(["a", "i"]), lf.format(["a", "hi"]), lf.format(["a", "hia"])];
	});
	record("list:he-contextual", () => {
		const lf = new Intl.ListFormat("he", { type: "conjunction" });
		return [lf.format(["a", "b"]), lf.format(["א", "ב"])];
	});
	record("dn:en-variant", () => {
		const dn = new Intl.DisplayNames("en", { type: "language" });
		return [dn.of("en-US"), dn.of("sl-rozaj"), dn.of("zh-Hans-CN")];
	});
	record("rtf:en-sr", () => {
		const en = new Intl.RelativeTimeFormat("en", { numeric: "auto" });
		const sr = new Intl.RelativeTimeFormat("sr", { numeric: "always" });
		return [en.format(-1, "day"), en.format(0, "day"), sr.format(2, "day"), sr.formatToParts(-3, "hour")];
	});
	record("seg:word-ja-en", () => {
		const en = new Intl.Segmenter("en", { granularity: "word" });
		const ja = new Intl.Segmenter("ja", { granularity: "word" });
		return [
			Array.from(en.segment("hello, world! 1/2")).map((s) => [s.segment, s.isWordLike]),
			Array.from(ja.segment("今日は良い天気です。")).map((s) => [s.segment, s.isWordLike]),
		];
	});

	return out.join("\n");
})()
`

func loadDiffKnown(t *testing.T, path string) map[string]string {
	t.Helper()
	known := map[string]string{}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return known
	}
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		id, reason, _ := strings.Cut(line, "\t")
		known[strings.TrimSpace(id)] = strings.TrimSpace(reason)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return known
}

func parseDiffLines(t *testing.T, raw string) (map[string]string, []string) {
	t.Helper()
	res := map[string]string{}
	var order []string
	for line := range strings.SplitSeq(strings.TrimSpace(raw), "\n") {
		if line == "" {
			continue
		}
		id, val, ok := strings.Cut(line, "\t")
		if !ok {
			t.Fatalf("malformed diff output line: %q", line)
		}
		res[id] = val
		order = append(order, id)
	}
	return res, order
}

func resolveIntlDiffNode(t *testing.T) string {
	t.Helper()
	envNode := strings.TrimSpace(os.Getenv("EKUMA_NODE"))
	envDiff := strings.TrimSpace(os.Getenv("EKUMA_NODE_DIFF"))
	envRef := strings.TrimSpace(os.Getenv("EKUMA_INTL_REF_JS"))
	if envNode != "" {
		bin, err := exec.LookPath(envNode)
		if err != nil {
			t.Fatalf("EKUMA_NODE=%q is not executable: %v", envNode, err)
		}
		return bin
	}
	if envDiff != "" && envDiff != "0" {
		bin, err := exec.LookPath("node")
		if err != nil {
			t.Fatalf("EKUMA_NODE_DIFF is set, but node was not found in PATH (set EKUMA_NODE to override): %v", err)
		}
		return bin
	}
	if envRef != "" {
		bin, err := exec.LookPath(envRef)
		if err != nil {
			t.Fatalf("EKUMA_INTL_REF_JS=%q is not executable: %v", envRef, err)
		}
		return bin
	}
	t.Skip("set EKUMA_NODE_DIFF=1 or EKUMA_NODE=/path/to/node to run differential Intl tests against Node.js")
	return ""
}

func TestIntlDiff(t *testing.T) {
	refBin := resolveIntlDiffNode(t)

	var vm ekuma.VM
	if err := vm.SetLocale("en-US"); err != nil {
		t.Fatal(err)
	}
	vm.SetTimeZone(time.UTC)
	val := evalLocale(t, vm.InitialRealm(), diffScript)
	ekumaRes, order := parseDiffLines(t, val)

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(t.Context(), refBin, "-e", "console.log("+diffScript+")")
	cmd.Env = append(os.Environ(), "TZ=UTC", "LC_ALL=en_US.UTF-8")
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s failed: %v\nstdout: %s\nstderr: %s", refBin, err, stdout.String(), stderr.String())
	}
	refRes, _ := parseDiffLines(t, stdout.String())

	known := loadDiffKnown(t, filepath.Join("testdata", "diff-known.txt"))

	for _, id := range order {
		got := ekumaRes[id]
		want, ok := refRes[id]
		if !ok {
			t.Errorf("%s: missing from %s output", id, refBin)
			continue
		}
		if got == want {
			if reason, isKnown := known[id]; isKnown {
				t.Errorf("%s now matches %s; remove stale entry from diff-known.txt (%s)", id, refBin, reason)
			}
			continue
		}
		if reason, ok := known[id]; ok {
			t.Logf("known diff %s (%s)", id, reason)
			continue
		}
		t.Errorf("%s differs from %s:\n  ekuma: %s\n  ref:   %s", id, refBin, got, want)
	}

	// Report any known-diff entries that no longer match any test case ID.
	knownKeys := make([]string, 0, len(known))
	for k := range known {
		knownKeys = append(knownKeys, k)
	}
	slices.Sort(knownKeys)
	for _, k := range knownKeys {
		if _, exists := ekumaRes[k]; !exists {
			t.Errorf("diff-known.txt has stale case id %q", k)
		}
	}
}
