// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build !wasm

package intl_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/hajimehoshi/ekuma"
	_ "github.com/hajimehoshi/ekuma/intl"
)

var (
	flagIntlDiffSeed  = flag.Int64("intl.diff.seed", 1, "PRNG seed for TestIntlDiffNode")
	flagIntlDiffCases = flag.Int("intl.diff.cases", 500, "number of randomized cases for TestIntlDiffNode")
	flagIntlDiffAPI   = flag.String("intl.diff.api", "", "comma-separated Intl API filter for TestIntlDiffNode")
)

var allDiffNodeAPIs = []string{
	"NumberFormat",
	"PluralRules",
	"DateTimeFormat",
	"ListFormat",
	"RelativeTimeFormat",
	"DurationFormat",
	"Segmenter",
	"Collator",
	"DisplayNames",
	"Locale",
}

// diffNodeCase is one randomized ECMA-402 Intl evaluation sent to both Ekuma and Node.js.
type diffNodeCase struct {
	ID      int    `json:"id"`
	API     string `json:"api"`
	Method  string `json:"method"`
	Locales any    `json:"locales"`
	Options any    `json:"options"`
	Args    []any  `json:"args,omitempty"`
}

// diffNodeResult is the normalized result of evaluating one diffNodeCase.
type diffNodeResult struct {
	ID        int             `json:"id"`
	OK        bool            `json:"ok"`
	Value     json.RawMessage `json:"value,omitempty"`
	ErrorName string          `json:"errorName,omitempty"`
	Message   string          `json:"message,omitempty"`
}

type nodeBatchOutput struct {
	Meta    nodeVersionMeta  `json:"meta"`
	Results []diffNodeResult `json:"results"`
}

type nodeVersionMeta struct {
	Node                  string `json:"node"`
	ICU                   string `json:"icu"`
	CLDR                  string `json:"cldr"`
	PluralRulesNoNotation bool   `json:"pluralRulesNoNotation,omitempty"`
}

// Lossless JSON-tagged value constructors revived by the shared JS runner.
func jsUndef() map[string]any {
	return map[string]any{"$t": "undef"}
}

func jsSpecialNum(v string) map[string]any {
	return map[string]any{"$t": "num", "v": v}
}

func jsBigInt(v string) map[string]any {
	return map[string]any{"$t": "bigint", "v": v}
}

func jsUTF16(units ...uint16) map[string]any {
	return map[string]any{"$t": "u16", "v": units}
}

// diffNodeRunnerJS is shared by both Ekuma and Node.js. It decodes the batch of cases
// (preserving lone surrogates, -0, NaN, ±Infinity, BigInt, and undefined), evaluates each
// inside try/catch, and encodes outputs losslessly with sorted object keys.
const diffNodeRunnerJS = `
function reviveDiffValue(v) {
	if (v === null || typeof v !== "object") {
		return v;
	}
	if (Array.isArray(v)) {
		return v.map(reviveDiffValue);
	}
	if (Object.prototype.hasOwnProperty.call(v, "$t")) {
		switch (v.$t) {
		case "undef":
			return undefined;
		case "num":
			if (v.v === "-0") return -0;
			if (v.v === "NaN") return NaN;
			if (v.v === "Infinity") return Infinity;
			if (v.v === "-Infinity") return -Infinity;
			return Number(v.v);
		case "bigint":
			return BigInt(v.v);
		case "u16":
			return String.fromCharCode.apply(null, v.v);
		}
	}
	const out = {};
	const keys = Object.keys(v);
	for (let i = 0; i < keys.length; i++) {
		const k = keys[i];
		out[k] = reviveDiffValue(v[k]);
	}
	return out;
}

function hasLoneSurrogate(s) {
	for (let i = 0; i < s.length; i++) {
		const c = s.charCodeAt(i);
		if (c >= 0xD800 && c <= 0xDBFF) {
			if (i + 1 >= s.length) return true;
			const n = s.charCodeAt(i + 1);
			if (n < 0xDC00 || n > 0xDFFF) return true;
			i++;
		} else if (c >= 0xDC00 && c <= 0xDFFF) {
			return true;
		}
	}
	return false;
}

function encodeDiffValue(v) {
	if (v === undefined) {
		return { "$t": "undef" };
	}
	if (v === null) {
		return null;
	}
	const t = typeof v;
	if (t === "number") {
		if (Object.is(v, -0)) return { "$t": "num", "v": "-0" };
		if (Number.isNaN(v)) return { "$t": "num", "v": "NaN" };
		if (!Number.isFinite(v)) return { "$t": "num", "v": String(v) };
		return v;
	}
	if (t === "bigint") {
		return { "$t": "bigint", "v": v.toString() };
	}
	if (t === "string") {
		if (!hasLoneSurrogate(v)) {
			return v;
		}
		const units = new Array(v.length);
		for (let i = 0; i < v.length; i++) {
			units[i] = v.charCodeAt(i);
		}
		return { "$t": "u16", "v": units };
	}
	if (t === "boolean") {
		return v;
	}
	if (Array.isArray(v)) {
		return v.map(encodeDiffValue);
	}
	const keys = Object.keys(v).sort();
	const out = {};
	for (let i = 0; i < keys.length; i++) {
		const k = keys[i];
		out[k] = encodeDiffValue(v[k]);
	}
	return out;
}

function evalDiffCase(c) {
	const locales = reviveDiffValue(c.locales);
	const options = reviveDiffValue(c.options);
	const args = (c.args || []).map(reviveDiffValue);

	switch (c.api) {
	case "NumberFormat": {
		const nf = new Intl.NumberFormat(locales, options);
		switch (c.method) {
		case "format":
			return nf.format(args[0]);
		case "formatToParts":
			return nf.formatToParts(args[0]);
		case "formatRange":
			return nf.formatRange(args[0], args[1]);
		case "formatRangeToParts":
			return nf.formatRangeToParts(args[0], args[1]);
		case "resolvedOptions":
			return nf.resolvedOptions();
		}
		break;
	}
	case "PluralRules": {
		const pr = new Intl.PluralRules(locales, options);
		switch (c.method) {
		case "select":
			return pr.select(args[0]);
		case "selectRange":
			return pr.selectRange(args[0], args[1]);
		case "resolvedOptions":
			return pr.resolvedOptions();
		}
		break;
	}
	case "DateTimeFormat": {
		const dtf = new Intl.DateTimeFormat(locales, options);
		switch (c.method) {
		case "format":
			return dtf.format(args[0]);
		case "formatToParts":
			return dtf.formatToParts(args[0]);
		case "formatRange":
			return dtf.formatRange(args[0], args[1]);
		case "formatRangeToParts":
			return dtf.formatRangeToParts(args[0], args[1]);
		case "resolvedOptions":
			return dtf.resolvedOptions();
		}
		break;
	}
	case "ListFormat": {
		const lf = new Intl.ListFormat(locales, options);
		switch (c.method) {
		case "format":
			return lf.format(args[0]);
		case "formatToParts":
			return lf.formatToParts(args[0]);
		}
		break;
	}
	case "RelativeTimeFormat": {
		const rtf = new Intl.RelativeTimeFormat(locales, options);
		switch (c.method) {
		case "format":
			return rtf.format(args[0], args[1]);
		case "formatToParts":
			return rtf.formatToParts(args[0], args[1]);
		}
		break;
	}
	case "DurationFormat": {
		const df = new Intl.DurationFormat(locales, options);
		switch (c.method) {
		case "format":
			return df.format(args[0]);
		case "formatToParts":
			return df.formatToParts(args[0]);
		}
		break;
	}
	case "Segmenter": {
		const seg = new Intl.Segmenter(locales, options);
		if (c.method === "segment") {
			const out = [];
			for (const s of seg.segment(args[0])) {
				out.push({
					segment: s.segment,
					index: s.index,
					isWordLike: s.isWordLike,
				});
			}
			return out;
		}
		break;
	}
	case "Collator": {
		const col = new Intl.Collator(locales, options);
		if (c.method === "compare") {
			const d = col.compare(args[0], args[1]);
			return d < 0 ? -1 : d > 0 ? 1 : 0;
		}
		if (c.method === "resolvedOptions") {
			return col.resolvedOptions();
		}
		break;
	}
	case "DisplayNames": {
		const dn = new Intl.DisplayNames(locales, options);
		if (c.method === "of") {
			return dn.of(args[0]);
		}
		break;
	}
	case "Locale": {
		const loc = new Intl.Locale(locales, options);
		if (c.method === "inspect") {
			return {
				toString: loc.toString(),
				maximize: loc.maximize().toString(),
				minimize: loc.minimize().toString(),
				language: loc.language,
				script: loc.script,
				region: loc.region,
				baseName: loc.baseName,
				calendar: loc.calendar,
				collation: loc.collation,
				numberingSystem: loc.numberingSystem,
				hourCycle: loc.hourCycle,
				caseFirst: loc.caseFirst,
				numeric: loc.numeric,
			};
		}
		break;
	}
	}
	throw new Error("unknown diff case: " + c.api + "." + c.method);
}

function runDiffBatch(inputJSON) {
	const cases = JSON.parse(inputJSON);
	const results = new Array(cases.length);
	for (let i = 0; i < cases.length; i++) {
		const c = cases[i];
		try {
			const v = evalDiffCase(c);
			results[i] = {
				id: c.id,
				ok: true,
				value: encodeDiffValue(v),
			};
		} catch (e) {
			results[i] = {
				id: c.id,
				ok: false,
				errorName: e && e.name ? String(e.name) : typeof e,
				message: e && e.message !== undefined ? String(e.message) : String(e),
			};
		}
	}
	return JSON.stringify(results);
}
`

func parseDiffNodeAPIs(filter string) ([]string, error) {
	if strings.TrimSpace(filter) == "" {
		return slices.Clone(allDiffNodeAPIs), nil
	}
	canonical := make(map[string]string, len(allDiffNodeAPIs))
	for _, api := range allDiffNodeAPIs {
		canonical[strings.ToLower(api)] = api
	}
	var out []string
	seen := make(map[string]bool)
	for raw := range strings.SplitSeq(filter, ",") {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		canon, ok := canonical[strings.ToLower(name)]
		if !ok {
			return nil, fmt.Errorf("unknown API %q in -intl.diff.api (valid: %s)", name, strings.Join(allDiffNodeAPIs, ", "))
		}
		if !seen[canon] {
			seen[canon] = true
			out = append(out, canon)
		}
	}
	if len(out) == 0 {
		return slices.Clone(allDiffNodeAPIs), nil
	}
	return out, nil
}

type diffGen struct {
	rng *rand.Rand
}

func newDiffGenForAPI(seed int64, api string) *diffGen {
	h := fnv.New64a()
	_, _ = h.Write([]byte(api))
	apiHash := h.Sum64()
	u := uint64(seed)
	return &diffGen{
		rng: rand.New(rand.NewPCG(u^apiHash, (u^0x9e3779b97f4a7c15)^(apiHash*0x517cc1b727220a95))),
	}
}

func pick[T any](r *rand.Rand, xs []T) T {
	return xs[r.IntN(len(xs))]
}

func (g *diffGen) chance(pct int) bool {
	return g.rng.IntN(100) < pct
}

var (
	validLocales = []string{
		"en-US",
		"en-GB",
		"fr-FR",
		"de-DE",
		"es-ES",
		"ja-JP",
		"zh-Hans-CN",
		"zh-Hant-TW",
		"ar-EG",
		"he-IL",
		"hi-IN",
		"pl-PL",
		"ru-RU",
		"sl-SI",
		"sr-RS",
		"sr-Latn-RS",
		"sv-SE",
		"el-GR",
		"th-TH",
		"ko-KR",
		"tr-TR",
		"fa-IR",
		"ha-Arab",
		"sl-rozaj",
		"de-CH-1996",
		"ca-ES-valencia",
		"ar-EG-u-nu-arab",
		"ja-JP-u-ca-japanese",
		"th-TH-u-ca-buddhist",
		"fa-IR-u-ca-persian-nu-arabext",
		"he-IL-u-ca-hebrew",
		"de-DE-u-co-phonebk",
		"en-US-u-hc-h23",
		"en-US-u-kf-upper-kn-true",
		"iw",
		"sh",
		"zh-guoyu",
		"art-lojban",
		"en-GB-oed",
		"sr-Cyrl-YU",
		"und",
	}

	invalidLocales = []string{
		"",
		"not_a_locale",
		"123",
		"en--US",
		"en-Latn-Latn",
		"a",
		"en-u-",
	}

	fallbackLocaleArrays = [][]string{
		{"tlh", "fr-FR"},
		{"en-GB", "de-DE"},
		{"xx-YY", "ja-JP"},
		{"ha-Arab", "de-DE"},
		{},
	}

	invalidLocaleArrays = [][]string{
		{"not_a_locale", "en-US"},
		{"en-US", ""},
	}
)

func (g *diffGen) localeArg(allowInvalid bool) any {
	roll := g.rng.IntN(100)
	if allowInvalid && roll < 8 {
		if g.chance(70) {
			return pick(g.rng, invalidLocales)
		}
		return pick(g.rng, invalidLocaleArrays)
	}
	if roll < 16 {
		return jsUndef()
	}
	if roll < 26 {
		return pick(g.rng, fallbackLocaleArrays)
	}
	return pick(g.rng, validLocales)
}

func (g *diffGen) singleLocaleTag(allowInvalid bool) any {
	if allowInvalid && g.chance(12) {
		return pick(g.rng, invalidLocales)
	}
	return pick(g.rng, validLocales)
}

func (g *diffGen) numberArg(allowBigInt, allowDecimalString bool) any {
	roll := g.rng.IntN(100)
	switch {
	case roll < 30:
		return pick(g.rng, []any{
			0, jsSpecialNum("-0"), 1, -1, 2, -2, 5, 10, 11, 21, 100, 1000, 1500,
			0.5, -0.25, 12.345, -1234.5, 1.005, 999999.99,
			-999.9, -999.5, -9.99, -9.5,
		})
	case roll < 50:
		return pick(g.rng, []any{
			jsSpecialNum("NaN"),
			jsSpecialNum("Infinity"),
			jsSpecialNum("-Infinity"),
			float64(9007199254740991),  // Number.MAX_SAFE_INTEGER
			float64(-9007199254740991), // -Number.MAX_SAFE_INTEGER
			5e-324,
			1e-308,
			1e20,
			1e25,
			1e308,
			-1e308,
		})
	case roll < 70 && allowBigInt:
		return pick(g.rng, []any{
			jsBigInt("0"),
			jsBigInt("1"),
			jsBigInt("-1"),
			jsBigInt("1000000"),
			jsBigInt("123456789012345678901234567890"),
			jsBigInt("-987654321098765432109876543210"),
		})
	case roll < 85 && allowDecimalString:
		return pick(g.rng, []any{
			"0", "-0", "123.45", "-0.001", "1e5", "1e-5", "Infinity", "-Infinity", "not-a-number",
			"1.00000000000000000001",
		})
	default:
		// Random finite float across moderate range.
		v := (g.rng.Float64()*2 - 1) * math.Pow(10, float64(g.rng.IntN(8)-2))
		return math.Round(v*1000) / 1000
	}
}

func (g *diffGen) poisonString() any {
	pool := []any{
		"",
		"hello, world!",
		"Hello? World! How are you?",
		"Τι κάνεις; Καλά είμαι. Εσύ?",
		"café",
		"cafe\u0301",
		"a\u0308\u0323",
		"Straße",
		"STRASSE",
		"item 2",
		"item 10",
		"item 100",
		"日本語のテスト。今日は良い天気です。",
		"中文分词测试。汉字排序。",
		"一二三四五六七八九十",
		"漢字と仮名",
		"ภาษาไทยทดสอบการตัดคำ",
		"ភាសាខ្មែរ",
		"မြန်မာဘာသာ",
		"👨‍👩‍👧‍👦🇯🇵🇺🇸👍🏽",
		"\u200Fمرحبا بالعالم\u200E",
		"\u061C123.45",
		"{0}",
		"{1}",
		"{{0}",
		"{",
		"}",
		"'",
		jsUTF16(0xD800),
		jsUTF16(0xDC00),
		jsUTF16('a', 0xD800, 'b'),
		jsUTF16(0xDC00, 0xD800),
		jsUTF16('x', 0xD83D, 0xDE00, 0xD800, 'y'),
	}
	return pick(g.rng, pool)
}

func (g *diffGen) genNumberFormat(id int) diffNodeCase {
	method := pick(g.rng, []string{"format", "formatToParts", "formatRange", "formatRangeToParts", "resolvedOptions"})
	locales := g.localeArg(true)
	opts := map[string]any{}

	if g.chance(12) {
		// Boundary / invalid option combinations.
		switch g.rng.IntN(5) {
		case 0:
			opts["style"] = "currency" // missing currency -> TypeError
		case 1:
			opts["style"] = "unit" // missing unit -> TypeError
		case 2:
			opts["style"] = "bogus" // RangeError
		case 3:
			opts["minimumFractionDigits"] = 5
			opts["maximumFractionDigits"] = 2 // RangeError
		case 4:
			opts["currency"] = "USD"
			opts["style"] = "currency"
			opts["currencyDisplay"] = "invalid" // RangeError
		}
	} else {
		style := pick(g.rng, []string{"decimal", "percent", "currency", "unit"})
		opts["style"] = style
		switch style {
		case "currency":
			opts["currency"] = pick(g.rng, []string{"USD", "EUR", "JPY", "GBP", "KWD"})
			opts["currencyDisplay"] = pick(g.rng, []string{"symbol", "narrowSymbol", "code", "name"})
			opts["currencySign"] = pick(g.rng, []string{"standard", "accounting"})
		case "unit":
			opts["unit"] = pick(g.rng, []string{"meter", "kilometer-per-hour", "celsius", "byte", "second"})
			opts["unitDisplay"] = pick(g.rng, []string{"long", "short", "narrow"})
		}
		if g.chance(50) {
			notation := pick(g.rng, []string{"standard", "scientific", "engineering", "compact"})
			opts["notation"] = notation
			if notation == "compact" && g.chance(60) {
				opts["compactDisplay"] = pick(g.rng, []string{"short", "long"})
			}
		}
		if g.chance(30) {
			opts["signDisplay"] = pick(g.rng, []string{"auto", "never", "always", "exceptZero", "negative"})
		}
		if g.chance(25) {
			opts["useGrouping"] = pick(g.rng, []any{"always", "auto", "min2", false})
		}
		if g.chance(25) {
			opts["roundingMode"] = pick(g.rng, []string{"ceil", "floor", "expand", "trunc", "halfCeil", "halfFloor", "halfExpand", "halfTrunc", "halfEven"})
		}
		if g.chance(25) {
			opts["trailingZeroDisplay"] = pick(g.rng, []string{"auto", "stripIfInteger"})
		}
		if g.chance(20) {
			opts["localeMatcher"] = pick(g.rng, []string{"lookup", "best fit"})
		}
		if g.chance(25) {
			minF := g.rng.IntN(3)
			maxF := minF + g.rng.IntN(4)
			opts["minimumFractionDigits"] = minF
			opts["maximumFractionDigits"] = maxF
		}
	}

	var args []any
	switch method {
	case "format", "formatToParts":
		args = []any{g.numberArg(true, true)}
	case "formatRange", "formatRangeToParts":
		args = []any{g.numberArg(true, true), g.numberArg(true, true)}
	}
	return diffNodeCase{ID: id, API: "NumberFormat", Method: method, Locales: locales, Options: opts, Args: args}
}

func (g *diffGen) genPluralRules(id int) diffNodeCase {
	method := pick(g.rng, []string{"select", "selectRange", "resolvedOptions"})
	locales := g.localeArg(true)
	opts := map[string]any{}

	if g.chance(12) {
		switch g.rng.IntN(3) {
		case 0:
			opts["type"] = "bogus"
		case 1:
			opts["notation"] = "bogus"
		case 2:
			opts["minimumSignificantDigits"] = 5
			opts["maximumSignificantDigits"] = 2
		}
	} else {
		if g.chance(50) {
			opts["type"] = pick(g.rng, []string{"cardinal", "ordinal"})
		}
		if g.chance(40) {
			notation := pick(g.rng, []string{"standard", "scientific", "engineering", "compact"})
			opts["notation"] = notation
			if notation == "compact" && g.chance(50) {
				opts["compactDisplay"] = pick(g.rng, []string{"short", "long"})
			}
		}
		if g.chance(30) {
			minF := g.rng.IntN(3)
			maxF := minF + g.rng.IntN(3)
			opts["minimumFractionDigits"] = minF
			opts["maximumFractionDigits"] = maxF
		} else if g.chance(15) {
			opts["maximumFractionDigits"] = 20
		}
		if g.chance(25) {
			opts["roundingMode"] = pick(g.rng, []string{"ceil", "floor", "expand", "trunc", "halfCeil", "halfFloor", "halfExpand", "halfTrunc", "halfEven"})
		}
		if g.chance(20) {
			opts["localeMatcher"] = pick(g.rng, []string{"lookup", "best fit"})
		}
	}

	var args []any
	switch method {
	case "select":
		args = []any{g.numberArg(true, true)}
	case "selectRange":
		if g.chance(15) {
			// Explicitly probe opposite-sign equal-magnitude and undefined endpoints.
			args = pick(g.rng, [][]any{
				{-1, 1},
				{jsSpecialNum("-0"), 0},
				{jsUndef(), 1},
				{1, jsUndef()},
			})
		} else {
			args = []any{g.numberArg(true, true), g.numberArg(true, true)}
		}
	}
	return diffNodeCase{ID: id, API: "PluralRules", Method: method, Locales: locales, Options: opts, Args: args}
}

func (g *diffGen) timestampArg() any {
	pool := []any{
		0,
		jsSpecialNum("-0"),
		-1,
		time.Date(2024, 2, 29, 23, 59, 59, 0, time.UTC).UnixMilli(),
		time.Date(2024, 6, 15, 14, 30, 0, 0, time.UTC).UnixMilli(),
		time.Date(2024, 1, 15, 8, 5, 3, 0, time.UTC).UnixMilli(),
		time.Date(2025, 1, 5, 0, 0, 0, 0, time.UTC).UnixMilli(),
		time.Date(2019, 4, 30, 12, 0, 0, 0, time.UTC).UnixMilli(),
		time.Date(2019, 5, 1, 12, 0, 0, 0, time.UTC).UnixMilli(),
		time.Date(1999, 12, 31, 23, 59, 59, 0, time.UTC).UnixMilli(),
		time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli(),
		time.Date(2500, 6, 15, 12, 0, 0, 0, time.UTC).UnixMilli(),
		float64(8640000000000000),  // max valid Date
		float64(-8640000000000000), // min valid Date
		float64(8640000000000001),  // out of range -> RangeError
		jsSpecialNum("NaN"),
		jsSpecialNum("Infinity"),
		jsSpecialNum("-Infinity"),
	}
	if g.chance(75) {
		return pick(g.rng, pool)
	}
	// Random timestamp between 1970 and 2050.
	return g.rng.Int64N(80 * 365 * 24 * 3600 * 1000)
}

func (g *diffGen) genDateTimeFormat(id int) diffNodeCase {
	method := pick(g.rng, []string{"format", "formatToParts", "formatRange", "formatRangeToParts", "resolvedOptions"})
	locales := g.localeArg(true)
	opts := map[string]any{}

	if g.chance(12) {
		switch g.rng.IntN(4) {
		case 0:
			opts["dateStyle"] = "full"
			opts["year"] = "numeric" // TypeError
		case 1:
			opts["timeZone"] = "Mars/Olympus_Mons" // RangeError
		case 2:
			opts["dateStyle"] = "bogus" // RangeError
		case 3:
			opts["hourCycle"] = "h99" // RangeError
		}
	} else {
		if g.chance(85) {
			opts["timeZone"] = pick(g.rng, []string{
				"UTC", "America/New_York", "Europe/London", "Asia/Tokyo",
				"Asia/Kolkata", "Pacific/Auckland", "+00:00", "+05:30", "-04:00",
			})
		}
		if g.chance(40) {
			if g.chance(70) {
				opts["dateStyle"] = pick(g.rng, []string{"full", "long", "medium", "short"})
			}
			if g.chance(70) {
				opts["timeStyle"] = pick(g.rng, []string{"full", "long", "medium", "short"})
			}
		} else {
			if g.chance(60) {
				opts["year"] = pick(g.rng, []string{"numeric", "2-digit"})
			}
			if g.chance(60) {
				opts["month"] = pick(g.rng, []string{"numeric", "2-digit", "long", "short", "narrow"})
			}
			if g.chance(60) {
				opts["day"] = pick(g.rng, []string{"numeric", "2-digit"})
			}
			if g.chance(30) {
				opts["weekday"] = pick(g.rng, []string{"long", "short", "narrow"})
			}
			if g.chance(40) {
				opts["hour"] = pick(g.rng, []string{"numeric", "2-digit"})
				opts["minute"] = pick(g.rng, []string{"numeric", "2-digit"})
				if g.chance(50) {
					opts["second"] = pick(g.rng, []string{"numeric", "2-digit"})
				}
			}
			if g.chance(25) {
				opts["timeZoneName"] = pick(g.rng, []string{"short", "long", "shortOffset", "longOffset", "shortGeneric", "longGeneric"})
			}
			if g.chance(20) {
				opts["era"] = pick(g.rng, []string{"long", "short", "narrow"})
			}
		}
		if g.chance(20) {
			opts["localeMatcher"] = pick(g.rng, []string{"lookup", "best fit"})
		}
	}

	var args []any
	switch method {
	case "format", "formatToParts":
		args = []any{g.timestampArg()}
	case "formatRange", "formatRangeToParts":
		args = []any{g.timestampArg(), g.timestampArg()}
	}
	return diffNodeCase{ID: id, API: "DateTimeFormat", Method: method, Locales: locales, Options: opts, Args: args}
}

func (g *diffGen) genListFormat(id int) diffNodeCase {
	method := pick(g.rng, []string{"format", "formatToParts"})
	locales := g.localeArg(true)
	opts := map[string]any{}

	if g.chance(12) {
		opts["type"] = "bogus"
	} else {
		opts["type"] = pick(g.rng, []string{"conjunction", "disjunction", "unit"})
		opts["style"] = pick(g.rng, []string{"long", "short", "narrow"})
		if g.chance(20) {
			opts["localeMatcher"] = pick(g.rng, []string{"lookup", "best fit"})
		}
	}

	n := g.rng.IntN(5)
	items := make([]any, n)
	for i := range items {
		if g.chance(40) {
			items[i] = g.poisonString()
		} else {
			items[i] = pick(g.rng, []string{"a", "i", "o", "u", "hi", "hia", "א", "ב", "apple", "banana", "cherry"})
		}
	}
	var listArg any = items
	if g.chance(8) {
		// Non-string element should throw TypeError.
		listArg = []any{"a", 42}
	}
	return diffNodeCase{ID: id, API: "ListFormat", Method: method, Locales: locales, Options: opts, Args: []any{listArg}}
}

func (g *diffGen) genRelativeTimeFormat(id int) diffNodeCase {
	method := pick(g.rng, []string{"format", "formatToParts"})
	locales := g.localeArg(true)
	opts := map[string]any{}

	if g.chance(12) {
		opts["numeric"] = "bogus"
	} else {
		opts["style"] = pick(g.rng, []string{"long", "short", "narrow"})
		opts["numeric"] = pick(g.rng, []string{"always", "auto"})
		if g.chance(20) {
			opts["localeMatcher"] = pick(g.rng, []string{"lookup", "best fit"})
		}
	}

	units := []string{"year", "years", "quarter", "month", "week", "day", "hour", "minute", "second", "seconds"}
	unit := pick(g.rng, units)
	if g.chance(10) {
		unit = "century" // RangeError
	}
	val := g.numberArg(false, false)
	return diffNodeCase{ID: id, API: "RelativeTimeFormat", Method: method, Locales: locales, Options: opts, Args: []any{val, unit}}
}

func (g *diffGen) genDurationFormat(id int) diffNodeCase {
	method := pick(g.rng, []string{"format", "formatToParts"})
	locales := g.localeArg(true)
	opts := map[string]any{}

	if g.chance(12) {
		opts["style"] = "bogus"
	} else {
		opts["style"] = pick(g.rng, []string{"long", "short", "narrow", "digital"})
		if g.chance(30) {
			opts["hours"] = pick(g.rng, []string{"numeric", "2-digit", "short", "long"})
		}
		if g.chance(30) {
			opts["fractionalDigits"] = g.rng.IntN(4)
		}
		if g.chance(20) {
			opts["localeMatcher"] = pick(g.rng, []string{"lookup", "best fit"})
		}
	}

	durations := []any{
		map[string]any{"seconds": 0},
		map[string]any{"years": 1, "months": 2, "days": 3, "hours": 4, "minutes": 5, "seconds": 6},
		map[string]any{"hours": 1, "minutes": 2, "seconds": 3, "milliseconds": 450},
		map[string]any{"hours": -1, "minutes": -5, "seconds": -9, "milliseconds": -50},
		map[string]any{"seconds": 1, "milliseconds": 234, "microseconds": 567, "nanoseconds": 890},
		map[string]any{"days": 0, "hours": 0, "minutes": 0, "seconds": jsSpecialNum("-0")},
		map[string]any{"hours": 1, "minutes": -1}, // mixed sign -> RangeError
		map[string]any{"seconds": 1.5},            // fractional -> RangeError
		map[string]any{},                          // empty -> TypeError
		map[string]any{"years": 1e20},             // out of range -> RangeError
	}
	return diffNodeCase{ID: id, API: "DurationFormat", Method: method, Locales: locales, Options: opts, Args: []any{pick(g.rng, durations)}}
}

func (g *diffGen) genSegmenter(id int) diffNodeCase {
	locales := g.localeArg(true)
	opts := map[string]any{}

	if g.chance(10) {
		opts["granularity"] = "paragraph" // RangeError
	} else {
		opts["granularity"] = pick(g.rng, []string{"grapheme", "word", "sentence"})
		if g.chance(20) {
			opts["localeMatcher"] = pick(g.rng, []string{"lookup", "best fit"})
		}
	}
	return diffNodeCase{ID: id, API: "Segmenter", Method: "segment", Locales: locales, Options: opts, Args: []any{g.poisonString()}}
}

func (g *diffGen) genCollator(id int) diffNodeCase {
	method := pick(g.rng, []string{"compare", "resolvedOptions"})
	locales := g.localeArg(true)
	if g.chance(25) {
		locales = pick(g.rng, []string{
			"th",
			"th-u-co-emoji",
			"da",
			"da-u-co-emoji",
			"da-u-co-eor",
			"de-DE-u-co-phonebk",
		})
	}
	opts := map[string]any{}

	if g.chance(10) {
		opts["sensitivity"] = "bogus" // RangeError
	} else {
		if g.chance(50) {
			opts["usage"] = pick(g.rng, []string{"sort", "search"})
		}
		if g.chance(35) {
			opts["collation"] = pick(g.rng, []string{"default", "emoji", "eor", "phonebk", "pinyin", "standard", "search"})
		}
		if g.chance(50) {
			opts["sensitivity"] = pick(g.rng, []string{"base", "accent", "case", "variant"})
		}
		if g.chance(30) {
			opts["ignorePunctuation"] = g.chance(50)
		}
		if g.chance(30) {
			opts["numeric"] = g.chance(50)
		}
		if g.chance(30) {
			opts["caseFirst"] = pick(g.rng, []string{"upper", "lower", "false"})
		}
		if g.chance(20) {
			opts["localeMatcher"] = pick(g.rng, []string{"lookup", "best fit"})
		}
	}
	var args []any
	if method == "compare" {
		args = []any{g.poisonString(), g.poisonString()}
	}
	return diffNodeCase{ID: id, API: "Collator", Method: method, Locales: locales, Options: opts, Args: args}
}

func (g *diffGen) genDisplayNames(id int) diffNodeCase {
	locales := g.localeArg(true)
	opts := map[string]any{}

	if g.chance(12) {
		// Missing type or invalid type.
		if g.chance(50) {
			opts["style"] = "long" // missing type -> TypeError
		} else {
			opts["type"] = "bogus" // RangeError
		}
		return diffNodeCase{ID: id, API: "DisplayNames", Method: "of", Locales: locales, Options: opts, Args: []any{"en"}}
	}

	typ := pick(g.rng, []string{"language", "region", "script", "currency", "calendar", "dateTimeField"})
	opts["type"] = typ
	opts["style"] = pick(g.rng, []string{"long", "short", "narrow"})
	opts["fallback"] = pick(g.rng, []string{"code", "none"})
	if typ == "language" && g.chance(50) {
		opts["languageDisplay"] = pick(g.rng, []string{"dialect", "standard"})
	}
	if g.chance(20) {
		opts["localeMatcher"] = pick(g.rng, []string{"lookup", "best fit"})
	}

	var code any
	switch typ {
	case "language":
		code = pick(g.rng, []string{"en", "en-US", "fr-CA", "zh-Hans", "zh-Hans-CN", "sl-rozaj", "de-CH-1996", "und", "zz", "not_valid"})
	case "region":
		code = pick(g.rng, []string{"US", "JP", "GB", "DE", "001", "419", "ZZ", "XQ", "1234"})
	case "script":
		code = pick(g.rng, []string{"Latn", "Cyrl", "Hans", "Hant", "Arab", "Jpan", "Zzzz", "Qaaa", "Bad"})
	case "currency":
		code = pick(g.rng, []string{"USD", "EUR", "JPY", "GBP", "XAU", "XXX", "ZZZ", "12"})
	case "calendar":
		code = pick(g.rng, []string{"gregory", "japanese", "buddhist", "hebrew", "iso8601", "persian", "not_valid"})
	case "dateTimeField":
		code = pick(g.rng, []string{"era", "year", "quarter", "month", "weekOfYear", "weekday", "day", "hour", "minute", "second", "timeZoneName", "bogus"})
	}
	return diffNodeCase{ID: id, API: "DisplayNames", Method: "of", Locales: locales, Options: opts, Args: []any{code}}
}

func (g *diffGen) genLocale(id int) diffNodeCase {
	tag := g.singleLocaleTag(true)
	opts := map[string]any{}

	if g.chance(12) {
		switch g.rng.IntN(3) {
		case 0:
			opts["hourCycle"] = "h99"
		case 1:
			opts["caseFirst"] = "bogus"
		case 2:
			opts["region"] = "12345"
		}
	} else {
		if g.chance(30) {
			opts["calendar"] = pick(g.rng, []string{"gregory", "japanese", "iso8601", "hebrew"})
		}
		if g.chance(30) {
			opts["numberingSystem"] = pick(g.rng, []string{"latn", "arab", "arabext", "deva"})
		}
		if g.chance(30) {
			opts["hourCycle"] = pick(g.rng, []string{"h11", "h12", "h23", "h24"})
		}
		if g.chance(30) {
			opts["caseFirst"] = pick(g.rng, []string{"upper", "lower", "false"})
		}
		if g.chance(30) {
			opts["numeric"] = g.chance(50)
		}
		if g.chance(25) {
			opts["collation"] = pick(g.rng, []string{"phonebk", "pinyin", "emoji", "default"})
		}
		if g.chance(20) {
			opts["region"] = pick(g.rng, []string{"US", "GB", "JP", "DE"})
		}
	}
	if len(opts) == 0 && g.chance(50) {
		return diffNodeCase{ID: id, API: "Locale", Method: "inspect", Locales: tag, Options: jsUndef()}
	}
	return diffNodeCase{ID: id, API: "Locale", Method: "inspect", Locales: tag, Options: opts}
}

func generateDiffNodeCases(seed int64, count int, apis []string) []diffNodeCase {
	gens := make(map[string]*diffGen, len(apis))
	for _, api := range apis {
		gens[api] = newDiffGenForAPI(seed, api)
	}
	cases := make([]diffNodeCase, 0, count)
	for i := range count {
		api := apis[i%len(apis)]
		g := gens[api]
		var c diffNodeCase
		switch api {
		case "NumberFormat":
			c = g.genNumberFormat(i)
		case "PluralRules":
			c = g.genPluralRules(i)
		case "DateTimeFormat":
			c = g.genDateTimeFormat(i)
		case "ListFormat":
			c = g.genListFormat(i)
		case "RelativeTimeFormat":
			c = g.genRelativeTimeFormat(i)
		case "DurationFormat":
			c = g.genDurationFormat(i)
		case "Segmenter":
			c = g.genSegmenter(i)
		case "Collator":
			c = g.genCollator(i)
		case "DisplayNames":
			c = g.genDisplayNames(i)
		case "Locale":
			c = g.genLocale(i)
		default:
			panic("unhandled API: " + api)
		}
		cases = append(cases, c)
	}
	return cases
}

func jsonValuesEqual(a, b json.RawMessage) bool {
	if bytes.Equal(a, b) {
		return true
	}
	var va, vb any
	if err := json.Unmarshal(a, &va); err != nil {
		return false
	}
	if err := json.Unmarshal(b, &vb); err != nil {
		return false
	}
	return reflect.DeepEqual(va, vb)
}

func diffResultsMatch(ekumaRes, nodeRes diffNodeResult) bool {
	if ekumaRes.OK != nodeRes.OK {
		return false
	}
	if !ekumaRes.OK {
		return ekumaRes.ErrorName == nodeRes.ErrorName
	}
	return jsonValuesEqual(ekumaRes.Value, nodeRes.Value)
}

// Helper utilities for the narrow documented allowlist predicates below.
func caseLocaleStrings(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, elem := range x {
			if s, ok := elem.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func caseOptionsMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func argString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		if x["$t"] == "u16" {
			if raw, ok := x["v"].([]uint16); ok {
				return string(utf16.Decode(raw))
			}
		}
	}
	return ""
}

func argFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case float64:
		return x, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	case map[string]any:
		if x["$t"] == "num" {
			switch x["v"] {
			case "-0":
				return math.Copysign(0, -1), true
			case "NaN":
				return math.NaN(), true
			case "Infinity":
				return math.Inf(1), true
			case "-Infinity":
				return math.Inf(-1), true
			}
		}
	}
	return 0, false
}

func containsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func containsDictionaryWordScript(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) ||
			unicode.Is(unicode.Hiragana, r) ||
			unicode.Is(unicode.Katakana, r) ||
			unicode.Is(unicode.Thai, r) ||
			unicode.Is(unicode.Khmer, r) ||
			unicode.Is(unicode.Myanmar, r) {
			return true
		}
	}
	return false
}

func hasLanguagePrefix(locales []string, lang string) bool {
	for _, loc := range locales {
		l := strings.ToLower(loc)
		if l == lang || strings.HasPrefix(l, lang+"-") {
			return true
		}
	}
	return false
}

// resolvedOptionsDiffsOnly returns true if both results are JSON objects whose keys/values
// are identical except for keys approved by allowDiff(key, ekumaVal, nodeVal).
func resolvedOptionsDiffsOnly(ekumaRes, nodeRes diffNodeResult, allowDiff func(key string, ev, nv any, eHas, nHas bool) bool) bool {
	var em, nm map[string]any
	if err := json.Unmarshal(ekumaRes.Value, &em); err != nil {
		return false
	}
	if err := json.Unmarshal(nodeRes.Value, &nm); err != nil {
		return false
	}
	seen := make(map[string]bool, len(em)+len(nm))
	diffCount := 0
	for k := range em {
		seen[k] = true
	}
	for k := range nm {
		seen[k] = true
	}
	for k := range seen {
		ev, eHas := em[k]
		nv, nHas := nm[k]
		if eHas && nHas && reflect.DeepEqual(ev, nv) {
			continue
		}
		if !allowDiff(k, ev, nv, eHas, nHas) {
			return false
		}
		diffCount++
	}
	return diffCount > 0
}

func isMoreSpecificLocaleTag(ekumaLoc, nodeLoc string) bool {
	if strings.HasPrefix(ekumaLoc, nodeLoc+"-") {
		return true
	}
	return false
}

// formatRangeToPartsLiteralMergeOnly reports whether two formatRangeToParts arrays produce
// the exact same concatenated string and non-literal parts, differing only in ICU merging
// adjacent endpoint literals (e.g. bidi marks or accounting ')') into the shared separator.
func formatRangeToPartsLiteralMergeOnly(ekumaRes, nodeRes diffNodeResult) bool {
	type part struct {
		Type   string `json:"type"`
		Value  string `json:"value"`
		Source string `json:"source"`
	}
	var ep, np []part
	if err := json.Unmarshal(ekumaRes.Value, &ep); err != nil {
		return false
	}
	if err := json.Unmarshal(nodeRes.Value, &np); err != nil {
		return false
	}
	var eb, nb strings.Builder
	var eNonLit, nNonLit []part
	for _, p := range ep {
		eb.WriteString(p.Value)
		if p.Type != "literal" {
			eNonLit = append(eNonLit, p)
		}
	}
	for _, p := range np {
		nb.WriteString(p.Value)
		if p.Type != "literal" {
			nNonLit = append(nNonLit, p)
		}
	}
	return eb.String() == nb.String() && reflect.DeepEqual(eNonLit, nNonLit)
}

// v8CompactPercentUnitTypeBug reports whether Node emitted type:"unit" where Ekuma emitted
// type:"percentSign" on compact percent formatToParts.
func v8CompactPercentUnitTypeBug(ekumaRes, nodeRes diffNodeResult) bool {
	type part struct {
		Type  string `json:"type"`
		Value string `json:"value"`
	}
	var ep, np []part
	if err := json.Unmarshal(ekumaRes.Value, &ep); err != nil {
		return false
	}
	if err := json.Unmarshal(nodeRes.Value, &np); err != nil {
		return false
	}
	if len(ep) != len(np) {
		return false
	}
	diff := false
	for i := range ep {
		if ep[i] == np[i] {
			continue
		}
		if ep[i].Value == np[i].Value && ep[i].Type == "percentSign" && np[i].Type == "unit" {
			diff = true
			continue
		}
		return false
	}
	return diff
}

func cldrMajorVersion(v string) (int, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	major, _, _ := strings.Cut(v, ".")
	n, err := strconv.Atoi(major)
	if err != nil {
		return 0, false
	}
	return n, true
}

func isNodeCLDROlderThan49(meta nodeVersionMeta) bool {
	major, ok := cldrMajorVersion(meta.CLDR)
	return ok && major < 49
}

func isNamedTimeZoneStyle(v any) bool {
	switch v {
	case "short", "long", "shortGeneric", "longGeneric":
		return true
	default:
		return false
	}
}

// isMetazoneOffsetDiff reports whether two DateTimeFormat outputs differ solely in a
// time zone name vs localized GMT offset (e.g. Ekuma's root metazone GMT / Greenwich Mean
// Time or extreme-date metazone name vs ICU's offset fallback).
func isMetazoneOffsetDiff(method string, ekumaRes, nodeRes diffNodeResult, allowEnglishRangeSpace bool) bool {
	normSpace := func(s string) string {
		if allowEnglishRangeSpace {
			return strings.ReplaceAll(s, " – ", "\u2009–\u2009")
		}
		return s
	}
	hasOffsetCue := func(s string) bool {
		return strings.Contains(s, "GMT") || strings.Contains(s, "UTC") ||
			strings.ContainsAny(s, "+-−±")
	}
	switch method {
	case "formatToParts", "formatRangeToParts":
		type part struct {
			Type   string `json:"type"`
			Value  string `json:"value"`
			Source string `json:"source"`
		}
		var ep, np []part
		if err := json.Unmarshal(ekumaRes.Value, &ep); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &np); err != nil {
			return false
		}
		if len(ep) != len(np) {
			return false
		}
		tzDiff := false
		for i := range ep {
			if ep[i] == np[i] {
				continue
			}
			if allowEnglishRangeSpace && ep[i].Type == "literal" && np[i].Type == "literal" &&
				ep[i].Source == "shared" && np[i].Source == "shared" &&
				normSpace(ep[i].Value) == np[i].Value {
				continue
			}
			if ep[i].Type == "timeZoneName" && np[i].Type == "timeZoneName" && ep[i].Source == np[i].Source &&
				(hasOffsetCue(ep[i].Value) || hasOffsetCue(np[i].Value)) {
				tzDiff = true
				continue
			}
			return false
		}
		return tzDiff
	case "format", "formatRange":
		var es, ns string
		if err := json.Unmarshal(ekumaRes.Value, &es); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &ns); err != nil {
			return false
		}
		es = normSpace(es)
		if es == ns {
			return false
		}
		// Find common prefix and suffix in runes; the differing span must be a zone
		// token where one side is an offset form (GMT/UTC/+/-/−/±).
		er, nr := []rune(es), []rune(ns)
		prefix := 0
		for prefix < len(er) && prefix < len(nr) && er[prefix] == nr[prefix] {
			prefix++
		}
		eEnd, nEnd := len(er), len(nr)
		for eEnd > prefix && nEnd > prefix && er[eEnd-1] == nr[nEnd-1] {
			eEnd--
			nEnd--
		}
		eDiff := string(er[prefix:eEnd])
		nDiff := string(nr[prefix:nEnd])
		return hasOffsetCue(eDiff) || hasOffsetCue(nDiff)
	default:
		return false
	}
}

func formatRangeEnglishSpaceOnly(method string, ekumaRes, nodeRes diffNodeResult) bool {
	switch method {
	case "formatRange":
		var es, ns string
		if err := json.Unmarshal(ekumaRes.Value, &es); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &ns); err != nil {
			return false
		}
		return es != ns && strings.ReplaceAll(es, " – ", "\u2009–\u2009") == ns
	case "formatRangeToParts":
		type part struct {
			Type   string `json:"type"`
			Value  string `json:"value"`
			Source string `json:"source"`
		}
		var ep, np []part
		if err := json.Unmarshal(ekumaRes.Value, &ep); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &np); err != nil {
			return false
		}
		if len(ep) != len(np) {
			return false
		}
		diff := false
		for i := range ep {
			if ep[i] == np[i] {
				continue
			}
			if ep[i].Type == "literal" && np[i].Type == "literal" &&
				ep[i].Source == "shared" && np[i].Source == "shared" &&
				strings.ReplaceAll(ep[i].Value, " – ", "\u2009–\u2009") == np[i].Value {
				diff = true
				continue
			}
			return false
		}
		return diff
	default:
		return false
	}
}

func stripPunctAndSpace(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// formatRangePunctuationOrSpaceOnly reports whether two DateTimeFormat formatRange or
// formatRangeToParts outputs share the exact same formatted date/time components and
// differ only in interval-pattern punctuation or spacing (e.g. Serbian trailing '.' in
// "19–24." vs "19–24", or separator literal boundaries).
func formatRangePunctuationOrSpaceOnly(method string, ekumaRes, nodeRes diffNodeResult) bool {
	switch method {
	case "formatRange":
		var es, ns string
		if err := json.Unmarshal(ekumaRes.Value, &es); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &ns); err != nil {
			return false
		}
		se, sn := stripPunctAndSpace(es), stripPunctAndSpace(ns)
		return es != ns && se != "" && se == sn
	case "formatRangeToParts":
		type part struct {
			Type   string `json:"type"`
			Value  string `json:"value"`
			Source string `json:"source"`
		}
		var ep, np []part
		if err := json.Unmarshal(ekumaRes.Value, &ep); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &np); err != nil {
			return false
		}
		var eNonLit, nNonLit []part
		for _, p := range ep {
			if p.Type != "literal" {
				eNonLit = append(eNonLit, p)
			} else if stripPunctAndSpace(p.Value) != "" {
				// Non-punctuation literal text (e.g. "at", "del", "ב") must match too.
				eNonLit = append(eNonLit, part{Type: "litword", Value: stripPunctAndSpace(p.Value), Source: p.Source})
			}
		}
		for _, p := range np {
			if p.Type != "literal" {
				nNonLit = append(nNonLit, p)
			} else if stripPunctAndSpace(p.Value) != "" {
				nNonLit = append(nNonLit, part{Type: "litword", Value: stripPunctAndSpace(p.Value), Source: p.Source})
			}
		}
		return len(eNonLit) > 0 && reflect.DeepEqual(eNonLit, nNonLit)
	default:
		return false
	}
}

func hasExtremeTimestamp(args []any) bool {
	for _, a := range args {
		if f, ok := argFloat(a); ok && (f < 0 || f >= 8640000000000000) {
			return true
		}
	}
	return false
}

func hasBigIntArg(args []any) bool {
	for _, a := range args {
		if m, ok := a.(map[string]any); ok && m["$t"] == "bigint" {
			return true
		}
	}
	return false
}

func hasHugeBigInt(args []any) bool {
	for _, a := range args {
		if m, ok := a.(map[string]any); ok && m["$t"] == "bigint" {
			if s, _ := m["v"].(string); len(strings.TrimPrefix(s, "-")) > 15 {
				return true
			}
		}
	}
	return false
}

func hasHugeFloat(args []any) bool {
	for _, a := range args {
		if f, ok := argFloat(a); ok && !math.IsNaN(f) && !math.IsInf(f, 0) && math.Abs(f) >= 1e19 {
			return true
		}
	}
	return false
}

func hasSubUnitNonZeroFloat(args []any) bool {
	for _, a := range args {
		if f, ok := argFloat(a); ok && !math.IsNaN(f) && !math.IsInf(f, 0) && f != 0 && math.Abs(f) < 1 {
			return true
		}
	}
	return false
}

func argSignbit(a any) (neg bool, ok bool) {
	if m, isMap := a.(map[string]any); isMap && m["$t"] == "bigint" {
		if s, isStr := m["v"].(string); isStr && s != "" {
			return strings.HasPrefix(s, "-"), true
		}
	}
	if f, isFloat := argFloat(a); isFloat && !math.IsNaN(f) {
		return math.Signbit(f), true
	}
	return false, false
}

func hasOnlyZeroDigits(s string) bool {
	hasDigit := false
	for _, r := range s {
		if !unicode.IsDigit(r) {
			continue
		}
		hasDigit = true
		switch r {
		case '0', '\u0660', '\u06f0', '\u0966', '\u09e6', '\u0e50':
		default:
			return false
		}
	}
	return hasDigit
}

// icuSignedZeroRangeNotCollapsed reports whether Ekuma collapsed an opposite-signed
// zero-rounding range to FormatApproximately ("~0") while ICU formatted "0–0".
func icuSignedZeroRangeNotCollapsed(method string, ekumaRes, nodeRes diffNodeResult) bool {
	switch method {
	case "formatRange":
		var es, ns string
		if err := json.Unmarshal(ekumaRes.Value, &es); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &ns); err != nil {
			return false
		}
		hasApprox := strings.ContainsAny(es, "~≈≃")
		nodeApprox := strings.ContainsAny(ns, "~≈≃")
		nodeSep := strings.ContainsAny(ns, "–-")
		return hasApprox && !nodeApprox && nodeSep && hasOnlyZeroDigits(es) && hasOnlyZeroDigits(ns)
	case "formatRangeToParts":
		type part struct {
			Type   string `json:"type"`
			Value  string `json:"value"`
			Source string `json:"source"`
		}
		var ep, np []part
		if err := json.Unmarshal(ekumaRes.Value, &ep); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &np); err != nil {
			return false
		}
		hasApprox := false
		for _, p := range ep {
			if p.Source != "shared" {
				return false
			}
			if p.Type == "approximatelySign" {
				hasApprox = true
			}
			if (p.Type == "integer" || p.Type == "fraction") && !hasOnlyZeroDigits(p.Value) {
				return false
			}
		}
		if !hasApprox {
			return false
		}
		type tv struct {
			Type  string
			Value string
		}
		var startParts, endParts []tv
		var nodeIntFrac []tv
		hasRangeSep := false
		for _, p := range np {
			if p.Type == "approximatelySign" || p.Type == "minusSign" {
				return false
			}
			if p.Type == "integer" || p.Type == "fraction" {
				if !hasOnlyZeroDigits(p.Value) {
					return false
				}
				nodeIntFrac = append(nodeIntFrac, tv{Type: p.Type, Value: p.Value})
			}
			if p.Type == "literal" && strings.ContainsAny(p.Value, "–-") {
				hasRangeSep = true
			}
			switch p.Source {
			case "startRange":
				startParts = append(startParts, tv{Type: p.Type, Value: p.Value})
			case "endRange":
				endParts = append(endParts, tv{Type: p.Type, Value: p.Value})
			}
		}
		if len(startParts) > 0 && reflect.DeepEqual(startParts, endParts) {
			return true
		}
		// ICU currency formatRangeToParts can misattribute sources (marking both "0" parts
		// as "shared" and the range separator as "endRange"). Verify that Node emitted two
		// identical zero-only numeric spans separated by a range dash.
		if hasRangeSep && len(nodeIntFrac) >= 2 && len(nodeIntFrac)%2 == 0 {
			half := len(nodeIntFrac) / 2
			return reflect.DeepEqual(nodeIntFrac[:half], nodeIntFrac[half:])
		}
		return false
	default:
		return false
	}
}

// v8FormatRangeStringDecimalCollapse reports whether a NumberFormat range with a decimal string
// endpoint that equals the other endpoint in float64 precision (e.g. "1.00000000000000000001" vs 1)
// was formatted as a non-collapsed range by Ekuma while V8/ICU collapsed it to approximatelySign.
func v8FormatRangeStringDecimalCollapse(method string, args []any, ekumaRes, nodeRes diffNodeResult) bool {
	if len(args) != 2 {
		return false
	}
	s0, isStr0 := args[0].(string)
	s1, isStr1 := args[1].(string)
	if !isStr0 && !isStr1 {
		return false
	}
	a, okA := argFloat(args[0])
	b, okB := argFloat(args[1])
	if !okA || !okB || math.IsNaN(a) || math.IsNaN(b) || math.IsInf(a, 0) || math.IsInf(b, 0) || a != b {
		return false
	}
	if isStr0 && isStr1 && s0 == s1 {
		return false
	}
	switch method {
	case "formatRange":
		var es, ns string
		if err := json.Unmarshal(ekumaRes.Value, &es); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &ns); err != nil {
			return false
		}
		return !strings.ContainsAny(es, "~≈≃") && strings.ContainsAny(es, "–-") && strings.ContainsAny(ns, "~≈≃")
	case "formatRangeToParts":
		type part struct {
			Type   string `json:"type"`
			Value  string `json:"value"`
			Source string `json:"source"`
		}
		var ep, np []part
		if err := json.Unmarshal(ekumaRes.Value, &ep); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &np); err != nil {
			return false
		}
		ekumaHasRange := false
		for _, p := range ep {
			if p.Type == "approximatelySign" {
				return false
			}
			if p.Source == "startRange" || p.Source == "endRange" {
				ekumaHasRange = true
			}
		}
		nodeHasApprox := false
		for _, p := range np {
			if p.Type == "approximatelySign" {
				nodeHasApprox = true
			}
		}
		return ekumaHasRange && nodeHasApprox
	default:
		return false
	}
}

// formatRangeToPartsSourceOnlyDiff reports whether two formatRangeToParts outputs have the
// exact same sequence of (type, value) parts and differ only in source attribution.
func formatRangeToPartsSourceOnlyDiff(ekumaRes, nodeRes diffNodeResult) bool {
	type part struct {
		Type   string `json:"type"`
		Value  string `json:"value"`
		Source string `json:"source"`
	}
	var ep, np []part
	if err := json.Unmarshal(ekumaRes.Value, &ep); err != nil {
		return false
	}
	if err := json.Unmarshal(nodeRes.Value, &np); err != nil {
		return false
	}
	if len(ep) == 0 || len(ep) != len(np) {
		return false
	}
	diffSource := false
	for i := range ep {
		if ep[i].Type != np[i].Type || ep[i].Value != np[i].Value {
			return false
		}
		if ep[i].Source != np[i].Source {
			diffSource = true
		}
	}
	return diffSource
}

// v8CompactPercentDiff reports whether two compact percent format/formatToParts outputs
// differ only in ICU's compact-percent space/unit/sign quirks (NBSP vs ASCII space before '%',
// type:"unit" vs "percentSign", or Turkish sign/percent swap).
func v8CompactPercentDiff(method string, ekumaRes, nodeRes diffNodeResult) bool {
	switch method {
	case "format":
		var es, ns string
		if err := json.Unmarshal(ekumaRes.Value, &es); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &ns); err != nil {
			return false
		}
		if es != ns && (strings.ReplaceAll(es, "\u00a0%", " %") == ns ||
			strings.ReplaceAll(es, "%", " %") == ns ||
			strings.ReplaceAll(es, "٪\u061c", "٪") == ns ||
			strings.Replace(es, "-%", "%-", 1) == ns ||
			strings.Replace(es, "+%", "%+", 1) == ns) {
			return true
		}
		return false
	case "formatToParts":
		type part struct {
			Type  string `json:"type"`
			Value string `json:"value"`
		}
		var ep, np []part
		if err := json.Unmarshal(ekumaRes.Value, &ep); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &np); err != nil {
			return false
		}
		if len(ep) == 0 || len(np) == 0 {
			return false
		}
		norm := make([]part, 0, len(ep)+1)
		for i, p := range ep {
			if p.Type == "percentSign" {
				if n := len(norm); n > 0 && norm[n-1].Type == "literal" && norm[n-1].Value == "\u00a0" {
					norm[n-1].Value = " "
				}
				norm = append(norm, part{Type: "unit", Value: p.Value})
				continue
			}
			// Arabic compact percent: ICU drops trailing U+061C ALM after '٪'.
			if i > 0 && ep[i-1].Type == "percentSign" && p.Type == "literal" && p.Value == "\u061c" && len(ep) == len(np)+1 {
				continue
			}
			norm = append(norm, p)
		}
		if reflect.DeepEqual(norm, np) {
			return true
		}
		// ICU inserts an ASCII space literal before '%' on some locales (e.g. de-CH).
		if len(norm)+1 == len(np) {
			withSpace := make([]part, 0, len(norm)+1)
			for _, p := range norm {
				if p.Type == "unit" && p.Value == "%" {
					withSpace = append(withSpace, part{Type: "literal", Value: " "})
				}
				withSpace = append(withSpace, p)
			}
			if reflect.DeepEqual(withSpace, np) {
				return true
			}
		}
		// Turkish compact percent: ICU places '%' before +/- sign.
		if len(norm) >= 2 && (norm[0].Type == "minusSign" || norm[0].Type == "plusSign") && norm[1].Type == "unit" && norm[1].Value == "%" {
			norm[0], norm[1] = norm[1], norm[0]
			return reflect.DeepEqual(norm, np)
		}
		return false
	default:
		return false
	}
}

// numberFormatOuterPluralOnlyDiff reports whether two NumberFormat results differ solely in
// the outer unit or currency display-name plural text while all numeric and compact parts match.
func numberFormatOuterPluralOnlyDiff(method string, ekumaRes, nodeRes diffNodeResult) bool {
	switch method {
	case "format", "formatRange":
		var es, ns string
		if err := json.Unmarshal(ekumaRes.Value, &es); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &ns); err != nil {
			return false
		}
		if es == ns {
			return false
		}
		// Match identical numeric/compact prefix and optional trailing unit word(s)
		// (e.g. "9007,2 bilijoni stopinj Celzija" vs "9007,2 bilijoni stopinje Celzija")
		// where the differing span contains no digits and follows a space.
		er, nr := []rune(es), []rune(ns)
		prefix := 0
		for prefix < len(er) && prefix < len(nr) && er[prefix] == nr[prefix] {
			prefix++
		}
		// Rewind prefix to a space boundary so partial-word diffs compare whole words.
		for prefix > 0 && er[prefix-1] != ' ' && er[prefix-1] != '\u00a0' {
			prefix--
		}
		if prefix == 0 {
			return false
		}
		suffix := 0
		for len(er)-1-suffix >= prefix && len(nr)-1-suffix >= prefix && er[len(er)-1-suffix] == nr[len(nr)-1-suffix] {
			suffix++
		}
		eDiff := er[prefix : len(er)-suffix]
		nDiff := nr[prefix : len(nr)-suffix]
		if len(eDiff) == 0 && len(nDiff) == 0 {
			return false
		}
		if slices.ContainsFunc(eDiff, unicode.IsDigit) {
			return false
		}
		return !slices.ContainsFunc(nDiff, unicode.IsDigit)
	case "formatToParts", "formatRangeToParts":
		type part struct {
			Type   string `json:"type"`
			Value  string `json:"value"`
			Source string `json:"source,omitempty"`
		}
		var ep, np []part
		if err := json.Unmarshal(ekumaRes.Value, &ep); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &np); err != nil {
			return false
		}
		if len(ep) != len(np) || len(ep) == 0 {
			return false
		}
		diff := false
		for i := range ep {
			if ep[i] == np[i] {
				continue
			}
			if ep[i].Type == np[i].Type && ep[i].Source == np[i].Source &&
				(ep[i].Type == "unit" || ep[i].Type == "currency") {
				diff = true
				continue
			}
			return false
		}
		return diff
	default:
		return false
	}
}

// hebrewUnitSignOrderDiff reports whether two Hebrew unit formatRange outputs differ solely in
// ICU swapping the leading shared unit+RLM and LRM+sign compared to single-value ordering.
func hebrewUnitSignOrderDiff(method string, ekumaRes, nodeRes diffNodeResult) bool {
	switch method {
	case "formatRange":
		var es, ns string
		if err := json.Unmarshal(ekumaRes.Value, &es); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &ns); err != nil {
			return false
		}
		u, rest, ok := strings.Cut(es, "\u200f\u200e-")
		if !ok || u == "" {
			return false
		}
		return "\u200e-"+u+"\u200f"+rest == ns
	case "formatRangeToParts":
		type part struct {
			Type   string `json:"type"`
			Value  string `json:"value"`
			Source string `json:"source,omitempty"`
		}
		var ep, np []part
		if err := json.Unmarshal(ekumaRes.Value, &ep); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &np); err != nil {
			return false
		}
		if len(ep) < 4 || len(np) != len(ep)+1 {
			return false
		}
		if ep[0].Type != "unit" || ep[0].Source != "shared" ||
			ep[1].Type != "literal" || ep[1].Value != "\u200f\u200e" || ep[1].Source != "shared" ||
			(ep[2].Type != "minusSign" && ep[2].Type != "plusSign") || ep[2].Source != "shared" {
			return false
		}
		wantPrefix := []part{
			{Type: "literal", Value: "\u200e", Source: "shared"},
			ep[2],
			ep[0],
			{Type: "literal", Value: "\u200f", Source: "shared"},
		}
		return reflect.DeepEqual(np[:4], wantPrefix) && reflect.DeepEqual(ep[3:], np[4:])
	default:
		return false
	}
}

// haCelsiusSymbolOrderOnly reports whether two Hausa narrow Celsius results differ solely in
// CLDR 49's "°S" vs CLDR 48's "S°".
func haCelsiusSymbolOrderOnly(method string, ekumaRes, nodeRes diffNodeResult) bool {
	switch method {
	case "format", "formatRange":
		var es, ns string
		if err := json.Unmarshal(ekumaRes.Value, &es); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &ns); err != nil {
			return false
		}
		return es != ns && strings.ReplaceAll(es, "°S", "S°") == ns
	case "formatToParts", "formatRangeToParts":
		type part struct {
			Type   string `json:"type"`
			Value  string `json:"value"`
			Source string `json:"source,omitempty"`
		}
		var ep, np []part
		if err := json.Unmarshal(ekumaRes.Value, &ep); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &np); err != nil {
			return false
		}
		if len(ep) != len(np) {
			return false
		}
		diff := false
		for i := range ep {
			if ep[i] == np[i] {
				continue
			}
			if ep[i].Type == "unit" && np[i].Type == "unit" && ep[i].Source == np[i].Source &&
				ep[i].Value == "°S" && np[i].Value == "S°" {
				diff = true
				continue
			}
			return false
		}
		return diff
	default:
		return false
	}
}

// trYMDZeroPadOnly reports whether two Turkish DateTimeFormat outputs differ solely in
// CLDR 49's unpadded "d.M.y" vs CLDR 48's zero-padded "dd.MM.y".
func trYMDZeroPadOnly(method string, ekumaRes, nodeRes diffNodeResult) bool {
	stripDateZeroPad := func(s string) string {
		var b strings.Builder
		b.Grow(len(s))
		for i := 0; i < len(s); i++ {
			if s[i] == '0' && i+2 < len(s) && s[i+1] >= '1' && s[i+1] <= '9' && s[i+2] == '.' &&
				(i == 0 || s[i-1] < '0' || s[i-1] > '9') {
				continue
			}
			b.WriteByte(s[i])
		}
		return b.String()
	}
	switch method {
	case "format", "formatRange":
		var es, ns string
		if err := json.Unmarshal(ekumaRes.Value, &es); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &ns); err != nil {
			return false
		}
		return es != ns && stripDateZeroPad(ns) == es
	case "formatToParts", "formatRangeToParts":
		type part struct {
			Type   string `json:"type"`
			Value  string `json:"value"`
			Source string `json:"source,omitempty"`
		}
		var ep, np []part
		if err := json.Unmarshal(ekumaRes.Value, &ep); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &np); err != nil {
			return false
		}
		if len(ep) != len(np) {
			return false
		}
		diff := false
		for i := range ep {
			if ep[i] == np[i] {
				continue
			}
			if ep[i].Type == np[i].Type && ep[i].Source == np[i].Source &&
				(ep[i].Type == "day" || ep[i].Type == "month") &&
				"0"+ep[i].Value == np[i].Value {
				diff = true
				continue
			}
			return false
		}
		return diff
	default:
		return false
	}
}

// haYearCommaOnly reports whether two DateTimeFormat outputs differ solely in CLDR 49's
// extra ", " separator where CLDR 48 used " " (e.g. Hausa GyMMMMd "G y, MMMM d", Hindi yMMMMd "d MMMM, y").
func haYearCommaOnly(method string, ekumaRes, nodeRes diffNodeResult) bool {
	switch method {
	case "format", "formatRange":
		var es, ns string
		if err := json.Unmarshal(ekumaRes.Value, &es); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &ns); err != nil {
			return false
		}
		return es != ns && strings.Count(es, ", ") > strings.Count(ns, ", ") &&
			strings.ReplaceAll(es, ", ", " ") == strings.ReplaceAll(ns, ", ", " ")
	case "formatToParts", "formatRangeToParts":
		type part struct {
			Type   string `json:"type"`
			Value  string `json:"value"`
			Source string `json:"source,omitempty"`
		}
		var ep, np []part
		if err := json.Unmarshal(ekumaRes.Value, &ep); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &np); err != nil {
			return false
		}
		if len(ep) != len(np) {
			return false
		}
		diff := false
		for i := range ep {
			if ep[i] == np[i] {
				continue
			}
			if ep[i].Type == "literal" && np[i].Type == "literal" && ep[i].Source == np[i].Source &&
				ep[i].Value == ", " && np[i].Value == " " {
				diff = true
				continue
			}
			return false
		}
		return diff
	default:
		return false
	}
}

// slGyMNumericVsAbbrevMonth reports whether two Slovenian GyM DateTimeFormat outputs differ
// solely in CLDR 49's "M/y G" (numeric month + "/") vs CLDR 48's "MMM y G" (abbreviated month + " ").
func slGyMNumericVsAbbrevMonth(method string, ekumaRes, nodeRes diffNodeResult) bool {
	isDigits := func(s string) bool {
		if len(s) == 0 || len(s) > 2 {
			return false
		}
		for i := range len(s) {
			if s[i] < '0' || s[i] > '9' {
				return false
			}
		}
		return true
	}
	isAbbrevSlMonth := func(s string) bool {
		if s == "" {
			return false
		}
		for _, r := range s {
			if r != '.' && !unicode.IsLetter(r) {
				return false
			}
		}
		return true
	}
	switch method {
	case "format":
		var es, ns string
		if err := json.Unmarshal(ekumaRes.Value, &es); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &ns); err != nil {
			return false
		}
		em, eRest, okE := strings.Cut(es, "/")
		nm, nRest, okN := strings.Cut(ns, " ")
		return okE && okN && isDigits(em) && isAbbrevSlMonth(nm) && eRest == nRest
	case "formatToParts", "formatRangeToParts":
		type part struct {
			Type   string `json:"type"`
			Value  string `json:"value"`
			Source string `json:"source,omitempty"`
		}
		var ep, np []part
		if err := json.Unmarshal(ekumaRes.Value, &ep); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &np); err != nil {
			return false
		}
		if len(ep) != len(np) {
			return false
		}
		diff := false
		for i := 0; i < len(ep); i++ {
			if ep[i] == np[i] {
				continue
			}
			if ep[i].Type == "month" && np[i].Type == "month" && ep[i].Source == np[i].Source &&
				isDigits(ep[i].Value) && isAbbrevSlMonth(np[i].Value) &&
				i+1 < len(ep) &&
				ep[i+1].Type == "literal" && np[i+1].Type == "literal" && ep[i+1].Source == np[i+1].Source &&
				ep[i+1].Value == "/" && np[i+1].Value == " " {
				diff = true
				i++
				continue
			}
			return false
		}
		return diff
	default:
		return false
	}
}

// listFormatToPartsEmptyElementOnly reports whether stripping empty {"type":"element","value":""}
// parts from Ekuma's ListFormat.formatToParts output and merging adjacent literals equals Node's.
func listFormatToPartsEmptyElementOnly(ekumaRes, nodeRes diffNodeResult) bool {
	type part struct {
		Type  string          `json:"type"`
		Value json.RawMessage `json:"value"`
	}
	var ep, np []part
	if err := json.Unmarshal(ekumaRes.Value, &ep); err != nil {
		return false
	}
	if err := json.Unmarshal(nodeRes.Value, &np); err != nil {
		return false
	}
	stripped := make([]part, 0, len(ep))
	hadEmpty := false
	for _, p := range ep {
		if p.Type == "element" && string(p.Value) == `""` {
			hadEmpty = true
			continue
		}
		if len(stripped) > 0 && p.Type == "literal" && stripped[len(stripped)-1].Type == "literal" {
			var a, b string
			if json.Unmarshal(stripped[len(stripped)-1].Value, &a) == nil && json.Unmarshal(p.Value, &b) == nil {
				merged, err := json.Marshal(a + b)
				if err == nil {
					stripped[len(stripped)-1].Value = merged
					continue
				}
			}
		}
		stripped = append(stripped, p)
	}
	if !hadEmpty || len(stripped) != len(np) {
		return false
	}
	for i := range stripped {
		if stripped[i].Type != np[i].Type {
			return false
		}
		var sa, sb string
		if json.Unmarshal(stripped[i].Value, &sa) == nil && json.Unmarshal(np[i].Value, &sb) == nil {
			if sa != sb {
				return false
			}
		} else if string(stripped[i].Value) != string(np[i].Value) {
			return false
		}
	}
	return true
}

// arabicOmitsNumberSignOnly reports whether Ekuma's DurationFormat output differs from Node's
// solely by preserving the leading Arabic minus sign ("\u061c-") that ICU drops on unit patterns
// omitting "{0}".
func arabicOmitsNumberSignOnly(method string, ekumaRes, nodeRes diffNodeResult) bool {
	switch method {
	case "format":
		var es, ns string
		if err := json.Unmarshal(ekumaRes.Value, &es); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &ns); err != nil {
			return false
		}
		return strings.HasPrefix(es, "\u061c-") && strings.TrimPrefix(es, "\u061c-") == ns
	case "formatToParts":
		type part struct {
			Type  string `json:"type"`
			Unit  string `json:"unit,omitempty"`
			Value string `json:"value"`
		}
		var ep, np []part
		if err := json.Unmarshal(ekumaRes.Value, &ep); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &np); err != nil {
			return false
		}
		if len(ep) < 2 || ep[0].Type != "literal" || ep[0].Value != "\u061c" || ep[1].Type != "minusSign" || ep[1].Value != "-" {
			return false
		}
		return reflect.DeepEqual(ep[2:], np)
	default:
		return false
	}
}

// enTwoDigitYearApostropheOnly reports whether Ekuma's DateTimeFormat output differs from Node's
// solely by CLDR 49's leading U+2019 apostrophe before 2-digit years (e.g. "’24" vs "24").
func enTwoDigitYearApostropheOnly(method string, ekumaRes, nodeRes diffNodeResult) bool {
	switch method {
	case "format", "formatRange":
		var es, ns string
		if err := json.Unmarshal(ekumaRes.Value, &es); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &ns); err != nil {
			return false
		}
		return es != ns && strings.ReplaceAll(es, "’", "") == ns
	case "formatToParts", "formatRangeToParts":
		type part struct {
			Type   string `json:"type"`
			Value  string `json:"value"`
			Source string `json:"source,omitempty"`
		}
		var ep, np []part
		if err := json.Unmarshal(ekumaRes.Value, &ep); err != nil {
			return false
		}
		if err := json.Unmarshal(nodeRes.Value, &np); err != nil {
			return false
		}
		var stripped []part
		had := false
		for _, p := range ep {
			if p.Type == "literal" && strings.Contains(p.Value, "’") {
				had = true
				p.Value = strings.ReplaceAll(p.Value, "’", "")
				if p.Value == "" {
					continue
				}
			}
			stripped = append(stripped, p)
		}
		return had && reflect.DeepEqual(stripped, np)
	default:
		return false
	}
}

// displayNamesDialectBracketsOnly reports whether Ekuma's DisplayNames.of output differs
// from Node's solely by ICU 79 / CLDR 49 bracket substitution ("(...)" -> "[...]" / "（...）" -> "［...］")
// on primary dialect names (tested by ICU 79.1 localeDisplayName.txt).
func displayNamesDialectBracketsOnly(ekumaRes, nodeRes diffNodeResult) bool {
	var es, ns string
	if err := json.Unmarshal(ekumaRes.Value, &es); err != nil {
		return false
	}
	if err := json.Unmarshal(nodeRes.Value, &ns); err != nil {
		return false
	}
	r := strings.NewReplacer("[", "(", "]", ")", "［", "（", "］", "）")
	return es != ns && r.Replace(es) == ns
}

func hasHebrewPrefix(locales []string) bool {
	return hasLanguagePrefix(locales, "he") || hasLanguagePrefix(locales, "iw")
}

func hasEnglishOrDefault(locales []string) bool {
	return len(locales) == 0 || hasLanguagePrefix(locales, "en")
}

func hasDurationDigitalUnitOption(opts map[string]any) bool {
	for _, k := range []string{"hours", "minutes", "seconds"} {
		if v, _ := opts[k].(string); v == "numeric" || v == "2-digit" {
			return true
		}
	}
	return false
}

// classifyDocumentedDiff returns a short named reason if a mismatch between Ekuma and Node/V8
// matches one of the documented intentional differences in docs/behavior.md or
// internal/builtin/intl/pluralrules.go, or a narrow known Node/ICU version-drift or
// implementation-defined AvailableLocales difference. Returns "" for unexpected mismatches.
func classifyDocumentedDiff(c diffNodeCase, ekumaRes, nodeRes diffNodeResult, meta nodeVersionMeta) string {
	// Node/V8 fatal crash (e.g. V8_Fatal "unreachable code" in ICU 78 DateIntervalFormat).
	if ekumaRes.OK && !nodeRes.OK && nodeRes.ErrorName == "NodeV8FatalCrash" {
		return "v8-fatal-crash (Node V8_Fatal)"
	}
	opts := caseOptionsMap(c.Options)
	if c.API == "PluralRules" {
		// Ekuma follows ECMA-402 PR #1026 (ToIntlMathematicalValue in PluralRules.select /
		// selectRange), which accepts BigInt inputs; V8 still uses ToNumber and throws TypeError.
		if (c.Method == "select" || c.Method == "selectRange") &&
			hasBigIntArg(c.Args) &&
			!nodeRes.OK && nodeRes.ErrorName == "TypeError" &&
			(ekumaRes.OK || ekumaRes.ErrorName == "RangeError") {
			return "v8-pluralrules-bigint-typeerror"
		}
		// Older Node/V8 (e.g. Node 24) does not support Intl.PluralRules notation/compactDisplay
		// and ignores invalid notation values instead of throwing RangeError.
		if meta.PluralRulesNoNotation && opts["notation"] == "bogus" &&
			!ekumaRes.OK && ekumaRes.ErrorName == "RangeError" && nodeRes.OK {
			return "node-pluralrules-no-notation"
		}
	}
	// Only classify normal-value differences (both engines succeeded) for documented rules.
	if !ekumaRes.OK || !nodeRes.OK {
		return ""
	}
	locales := caseLocaleStrings(c.Locales)
	nodeOlderThanCLDR49 := isNodeCLDROlderThan49(meta)

	// Rule 7 (docs/behavior.md): Best-fit locale matching keeps the lookup match of a request whose
	// script is too far from every available locale, such as ha for ha-Arab, where ICU selects
	// the default locale.
	if c.API != "Locale" && opts["localeMatcher"] != "lookup" {
		for _, loc := range locales {
			if strings.EqualFold(loc, "ha-Arab") {
				return "best-fit-script-distance (docs/behavior.md)"
			}
		}
	}

	// Implementation-defined AvailableLocales: Ekuma includes CLDR root "und", whereas V8/ICU
	// omits "und" and falls back to the default locale (en-US).
	if c.API != "Locale" && len(locales) == 1 && strings.EqualFold(locales[0], "und") {
		return "available-locales-und-root (Ekuma CLDR root vs V8 default)"
	}

	switch c.API {
	case "NumberFormat":
		// Implementation-defined AvailableLocales granularity (e.g. ca-ES-valencia vs ca-ES),
		// plus V8 resolvedOptions() bugs:
		// - roundingPriority drops to "auto" on compact + trailingZeroDisplay:"stripIfInteger"
		// - currencySign drops from "accounting" to "standard" when signDisplay:"never"
		if c.Method == "resolvedOptions" {
			if resolvedOptionsDiffsOnly(ekumaRes, nodeRes, func(k string, ev, nv any, eHas, nHas bool) bool {
				if k == "locale" && eHas && nHas {
					es, eOK := ev.(string)
					ns, nOK := nv.(string)
					return eOK && nOK && isMoreSpecificLocaleTag(es, ns)
				}
				if k == "roundingPriority" && eHas && nHas &&
					opts["notation"] == "compact" && opts["trailingZeroDisplay"] == "stripIfInteger" &&
					ev == "morePrecision" && nv == "auto" {
					return true
				}
				if k == "currencySign" && eHas && nHas &&
					opts["style"] == "currency" && opts["currencySign"] == "accounting" && opts["signDisplay"] == "never" &&
					ev == "accounting" && nv == "standard" {
					return true
				}
				return false
			}) {
				return "available-locales-or-v8-bug (NumberFormat.resolvedOptions)"
			}
		}
		// V8/ICU loses precision on huge BigInt (> 2^53) or overflows int64 on huge floats (>= 1e19)
		// when selecting plural category for unit names or currencyDisplay:"name".
		if (opts["style"] == "unit" || (opts["style"] == "currency" && opts["currencyDisplay"] == "name")) &&
			hasHugeBigInt(c.Args) {
			return "v8-bigint-unit-plural-precision"
		}
		if c.Method != "resolvedOptions" &&
			(opts["style"] == "unit" || (opts["style"] == "currency" && opts["currencyDisplay"] == "name")) &&
			hasHugeFloat(c.Args) {
			return "icu-numberformat-huge-float-plural-overflow"
		}
		// ICU collapses percentSign into a shared unit part on compact percent ranges and
		// attributes Arabic U+061C ALM differently (see intl/testdata/diff-known.txt).
		if (c.Method == "formatRange" || c.Method == "formatRangeToParts") &&
			opts["style"] == "percent" && opts["notation"] == "compact" {
			return "icu-compact-percent-range-collapse"
		}
		// V8/ICU emits type:"unit", ASCII space, or swapped Turkish sign on compact percent.
		if (c.Method == "format" || c.Method == "formatToParts") && opts["style"] == "percent" && opts["notation"] == "compact" &&
			(v8CompactPercentUnitTypeBug(ekumaRes, nodeRes) || v8CompactPercentDiff(c.Method, ekumaRes, nodeRes)) {
			return "v8-compact-percent-unit-part-type"
		}
		// ICU merges adjacent endpoint literals (bidi controls, accounting ')') into the
		// shared range separator part even though the formatted text is identical
		// (see intl/testdata/diff-known.txt).
		if c.Method == "formatRangeToParts" && formatRangeToPartsLiteralMergeOnly(ekumaRes, nodeRes) {
			return "icu-formatRangeToParts-separator-literal-merge (diff-known.txt)"
		}
		// ICU 78 NumberRangeFormatter misattributes part sources (e.g. marking "–" as endRange
		// and end integer/fraction as shared) on currency ranges with identical (type, value) parts.
		if c.Method == "formatRangeToParts" && opts["style"] == "currency" && formatRangeToPartsSourceOnlyDiff(ekumaRes, nodeRes) {
			return "icu-formatRangeToParts-currency-source-bug"
		}
		// ECMA-402 PartitionNumberRangePattern collapses opposite-signed inputs that both
		// format to unsigned zero under signDisplay "exceptZero"/"never"/"negative" to
		// FormatApproximately ("~0"), whereas ICU compares signs before suppression and
		// formats "0–0".
		if (c.Method == "formatRange" || c.Method == "formatRangeToParts") &&
			(opts["signDisplay"] == "exceptZero" || opts["signDisplay"] == "never" || opts["signDisplay"] == "negative") &&
			len(c.Args) == 2 {
			neg0, ok0 := argSignbit(c.Args[0])
			neg1, ok1 := argSignbit(c.Args[1])
			if ok0 && ok1 && neg0 != neg1 && icuSignedZeroRangeNotCollapsed(c.Method, ekumaRes, nodeRes) {
				return "icu-formatRange-signed-zero-signDisplay"
			}
		}
		// ECMA-402 FormatApproximately emits approximatelySign even for parenthesized
		// negative accounting currency patterns (e.g. "~($1.00)"), whereas ICU drops it ("($1.00)").
		if (c.Method == "formatRange" || c.Method == "formatRangeToParts") &&
			opts["style"] == "currency" && opts["currencySign"] == "accounting" &&
			icuAccountingApproximatelySignDropped(c.Method, ekumaRes, nodeRes) {
			return "icu-formatRange-accounting-approximately-sign"
		}
		// V8/ICU collapses formatRange on a high-precision decimal string whose float64 value
		// equals the other endpoint (e.g. "1.00000000000000000001" vs 1 under roundingMode:"ceil")
		// to approximatelySign even though format() produces distinct rounded endpoints ("1.01" vs "1.00").
		if (c.Method == "formatRange" || c.Method == "formatRangeToParts") &&
			v8FormatRangeStringDecimalCollapse(c.Method, c.Args, ekumaRes, nodeRes) {
			return "v8-formatRange-string-decimal-precision"
		}
		// ICU passes negative scientific/engineering exponents (e < 0) into LDML's compact-exponent
		// operand e, affecting unit/currency plural selection (e.g. French 5e-324 -> "many" instead of "one").
		if c.Method != "resolvedOptions" &&
			(opts["style"] == "unit" || (opts["style"] == "currency" && opts["currencyDisplay"] == "name")) &&
			(opts["notation"] == "scientific" || opts["notation"] == "engineering") &&
			hasSubUnitNonZeroFloat(c.Args) {
			return "icu-unit-scientific-negative-exp-plural"
		}
		// ICU compact NumberFormatter selects outer unit/currency plurals from unshifted/unrounded
		// operands (diverging from Intl.PluralRules, e.g. sl-SI "evri" vs "evrov", ru-RU "метр" vs "метров").
		if opts["notation"] == "compact" &&
			(opts["style"] == "unit" || (opts["style"] == "currency" && opts["currencyDisplay"] == "name")) &&
			numberFormatOuterPluralOnlyDiff(c.Method, ekumaRes, nodeRes) {
			return "icu-compact-outer-plural-bug"
		}
		// ECMA-402 §16.5.20 (CollapseNumberRange) and UTS #35 Part 3 forbid collapsing
		// compact-notation affixes and single-code-point affixes (ignoring Bidi_Control),
		// whereas ICU's UNUM_RANGE_COLLAPSE_AUTO collapses compact affixes (e.g. "3–5 thousand")
		// and counts Bidi_Control marks as code points (collapsing "\u061c-", "\u200e-", "\u200e¥", "٪\u061c").
		if (c.Method == "formatRange" || c.Method == "formatRangeToParts") &&
			icuNumberRangeCollapseDiff(c.Method, opts, ekumaRes, nodeRes) {
			return "icu-formatRange-ambiguous-collapse (docs/behavior.md)"
		}
		// ICU NumberRangeFormatter swaps leading collapsed unit+RLM and LRM+sign on Hebrew narrow unit ranges.
		if hasHebrewPrefix(locales) && opts["style"] == "unit" &&
			(c.Method == "formatRange" || c.Method == "formatRangeToParts") &&
			hebrewUnitSignOrderDiff(c.Method, ekumaRes, nodeRes) {
			return "icu-formatRange-he-unit-sign-order"
		}
		// CLDR 49 vs Node CLDR < 49: Persian (fa) currency accounting pattern moved currency
		// symbol after the number.
		if nodeOlderThanCLDR49 && opts["style"] == "currency" && opts["currencySign"] == "accounting" && hasLanguagePrefix(locales, "fa") {
			return "cldr49-drift-fa-currency-accounting"
		}
		// CLDR 49 vs Node CLDR < 49: Turkish (tr) accounting currency pattern uses parentheses
		// and currencyDisplay:"name" drops the redundant currency symbol.
		if nodeOlderThanCLDR49 && opts["style"] == "currency" &&
			(opts["currencySign"] == "accounting" || opts["currencyDisplay"] == "name") &&
			hasLanguagePrefix(locales, "tr") {
			return "cldr49-drift-tr-currency"
		}
		// CLDR 49 vs Node CLDR < 49: Hausa (ha) short/narrow kilometer-per-hour and narrow celsius ("°S" vs "S°").
		if nodeOlderThanCLDR49 && opts["style"] == "unit" && opts["unit"] == "kilometer-per-hour" &&
			hasLanguagePrefix(locales, "ha") {
			return "cldr49-drift-ha-unit-kmh"
		}
		if nodeOlderThanCLDR49 && opts["style"] == "unit" && opts["unit"] == "celsius" &&
			hasLanguagePrefix(locales, "ha") && haCelsiusSymbolOrderOnly(c.Method, ekumaRes, nodeRes) {
			return "cldr49-drift-ha-unit-celsius"
		}

	case "PluralRules":
		// Older Node/V8 (e.g. Node 24) does not support Intl.PluralRules notation/compactDisplay
		// and formats compact/scientific/engineering as standard.
		if meta.PluralRulesNoNotation && (c.Method == "select" || c.Method == "selectRange") &&
			(opts["notation"] == "compact" || opts["notation"] == "scientific" || opts["notation"] == "engineering") {
			return "node-pluralrules-no-notation"
		}
		// Rule 1 (internal/builtin/intl/pluralrules.go): selectRange on equal-magnitude inputs
		// (e.g. -1 vs 1, -0 vs 0, or 21 vs 21) or subnormal inputs that both round to "0"
		// (e.g. 0 vs 5e-324, or 5e-324 vs 1e-308) follows ECMA-402 ResolvePluralRange step 8
		// (identical [[FormattedString]] returns xp.[[PluralCategory]]), whereas V8/ICU looks up
		// pluralRanges (e.g. en (one, one) -> "other", fa (one, one) -> "other", ar (zero, zero) -> "other").
		if c.Method == "selectRange" && len(c.Args) == 2 {
			a, okA := argFloat(c.Args[0])
			b, okB := argFloat(c.Args[1])
			if okA && okB && !math.IsNaN(a) && !math.IsNaN(b) && !math.IsInf(a, 0) && !math.IsInf(b, 0) {
				if math.Abs(a) == math.Abs(b) {
					return "pluralrules-selectRange-unsigned-identity (pluralrules.go)"
				}
				if math.Abs(a) <= 1e-100 && math.Abs(b) <= 1e-100 &&
					opts["minimumSignificantDigits"] == nil && opts["maximumSignificantDigits"] == nil &&
					opts["roundingMode"] != "ceil" && opts["roundingMode"] != "expand" &&
					string(nodeRes.Value) == `"other"` {
					return "pluralrules-selectRange-unsigned-identity (pluralrules.go)"
				}
			}
		}
		// V8 includes "jbo" (canonical form of "art-lojban") in PluralRules AvailableLocales
		// even though CLDR has no main locale for jbo; Ekuma falls back to default locale.
		if hasLanguagePrefix(locales, "art-lojban") || hasLanguagePrefix(locales, "jbo") {
			return "available-locales-jbo-pluralrules"
		}
		// CLDR 49 vs Node CLDR < 49: Spanish (es) added ordinal "one" rule (n % 10 = 1,3 and n % 100 != 11).
		if nodeOlderThanCLDR49 && opts["type"] == "ordinal" && hasLanguagePrefix(locales, "es") {
			return "cldr49-drift-es-ordinal"
		}
		// ICU DecimalQuantity overflows int64 integer operand on huge floats (>= 1e19, e.g. 1e20/1e25/1e308).
		if (c.Method == "select" || c.Method == "selectRange") && hasHugeFloat(c.Args) {
			return "icu-pluralrules-huge-float-overflow"
		}
		// ICU passes negative scientific/engineering exponents (e < 0) into LDML's compact-exponent
		// operand e, causing "e != 0..5" rules (fr/es/ca) to return "many" for |x| < 1.
		if (c.Method == "select" || c.Method == "selectRange") &&
			(opts["notation"] == "scientific" || opts["notation"] == "engineering") &&
			hasSubUnitNonZeroFloat(c.Args) {
			return "icu-pluralrules-scientific-negative-exp"
		}
		// Implementation-defined AvailableLocales granularity in PluralRules (V8 strips to
		// language-only tags like "pl", "fr", "sr"), plus V8 omitting
		// minimumFractionDigits/maximumFractionDigits (0, 0) on compact PluralRules.
		if c.Method == "resolvedOptions" {
			if resolvedOptionsDiffsOnly(ekumaRes, nodeRes, func(k string, ev, nv any, eHas, nHas bool) bool {
				if k == "locale" && eHas && nHas {
					es, eOK := ev.(string)
					ns, nOK := nv.(string)
					return eOK && nOK && isMoreSpecificLocaleTag(es, ns)
				}
				if (k == "minimumFractionDigits" || k == "maximumFractionDigits") &&
					opts["notation"] == "compact" && eHas && !nHas && ev == float64(0) {
					return true
				}
				if meta.PluralRulesNoNotation {
					if k == "notation" && eHas && !nHas {
						return true
					}
					if opts["notation"] == "compact" {
						switch k {
						case "compactDisplay", "minimumSignificantDigits", "maximumSignificantDigits":
							return eHas && !nHas
						case "maximumFractionDigits":
							return eHas && nHas && ev == float64(0) && nv == float64(3)
						case "roundingPriority":
							return eHas && nHas && ev == "morePrecision" && nv == "auto"
						}
					}
				}
				return false
			}) {
				if meta.PluralRulesNoNotation {
					return "pluralrules-resolvedOptions-locale-or-node-no-notation"
				}
				return "pluralrules-resolvedOptions-locale-or-v8-compact-digits"
			}
		}

	case "ListFormat":
		// ECMA-402 CreatePartsFromList emits {"type":"element","value":""} for empty strings,
		// whereas ICU FormattedList drops zero-length element spans and merges adjacent literals.
		if c.Method == "formatToParts" && listFormatToPartsEmptyElementOnly(ekumaRes, nodeRes) {
			return "icu-listformat-formatToParts-empty-element"
		}
		// CLDR 49 vs Node CLDR < 49: Hebrew (he/iw) unit-long end list pattern changed from
		// "{0} ו{1}" to "{0}, {1}".
		if nodeOlderThanCLDR49 && opts["style"] == "long" && opts["type"] == "unit" && hasHebrewPrefix(locales) {
			return "cldr49-drift-he-unit-long-list"
		}
		// CLDR 49 vs Node CLDR < 49: Hindi (hi) long conjunction/unit end list pattern dropped
		// the comma before "और".
		if nodeOlderThanCLDR49 && opts["style"] == "long" &&
			(opts["type"] == "conjunction" || opts["type"] == "unit") &&
			hasLanguagePrefix(locales, "hi") {
			return "cldr49-drift-hi-long-list"
		}

	case "RelativeTimeFormat":
		// Ekuma follows ECMA-402 PartitionRelativeTimePattern step 10 (ToString(value) lookup
		// for numeric: "auto"), whereas ICU rounds non-integer/subnormal values (e.g. 5e-324,
		// 1e-308, 1.005) before checking named relative time strings ("now", "next week").
		if opts["numeric"] == "auto" && len(c.Args) >= 1 {
			if f, ok := argFloat(c.Args[0]); ok && !math.IsNaN(f) && !math.IsInf(f, 0) && f != math.Trunc(f) {
				return "icu-relativetime-auto-rounds-noninteger"
			}
		}
		// ICU DecimalQuantity overflows int64 integer operand on huge floats (>= 1e19) when
		// selecting relative time plural forms (fr/ar/hi).
		if hasHugeFloat(c.Args) {
			return "icu-relativetime-huge-float-plural-overflow"
		}
		if nodeOlderThanCLDR49 && len(c.Args) >= 2 {
			unit := argString(c.Args[1])
			// CLDR 49 vs Node CLDR < 49: Hebrew short/narrow "second" updated from "שנ׳" to "שני׳".
			if hasHebrewPrefix(locales) && (unit == "second" || unit == "seconds") &&
				(opts["style"] == "short" || opts["style"] == "narrow") {
				return "cldr49-drift-he-second-short"
			}
			// CLDR 49 vs Node CLDR < 49: Hebrew numeric:"auto" +1 year/month updated across styles
			// ("בשנה הבאה" vs "השנה הבאה", "בחודש הבא" vs "החודש הבא").
			if hasHebrewPrefix(locales) && opts["numeric"] == "auto" &&
				(unit == "year" || unit == "years" || unit == "month" || unit == "months") {
				if f, ok := argFloat(c.Args[0]); ok && f == 1 {
					ev := string(ekumaRes.Value)
					nv := string(nodeRes.Value)
					if strings.ReplaceAll(ev, "בחודש הבא", "החודש הבא") == nv ||
						strings.ReplaceAll(ev, "בשנה הבאה", "השנה הבאה") == nv {
						return "cldr49-drift-he-auto-next-year-month"
					}
				}
			}
			// CLDR 49 vs Node CLDR < 49: Slovenian (sl) narrow/short year updated to "l.".
			if hasLanguagePrefix(locales, "sl") && opts["style"] == "narrow" &&
				(unit == "year" || unit == "years") {
				return "cldr49-drift-sl-narrow-year"
			}
			if hasLanguagePrefix(locales, "sl") && opts["style"] == "short" &&
				(unit == "year" || unit == "years") &&
				(strings.ReplaceAll(string(ekumaRes.Value), " l.", " letom") == string(nodeRes.Value) ||
					strings.ReplaceAll(string(ekumaRes.Value), " l.", " letoma") == string(nodeRes.Value)) {
				return "cldr49-drift-sl-short-year"
			}
		}

	case "Collator":
		// Rule 2 (docs/behavior.md): In root collation, Ekuma sorts Han by code point and ICU sorts
		// by radical and stroke.
		if len(c.Args) == 2 {
			s0, s1 := argString(c.Args[0]), argString(c.Args[1])
			if containsHan(s0) && containsHan(s1) &&
				!hasLanguagePrefix(locales, "zh") &&
				!hasLanguagePrefix(locales, "ja") &&
				!hasLanguagePrefix(locales, "ko") {
				return "collator-root-han-order (docs/behavior.md)"
			}
		}
		// CLDR 49 vs Node CLDR < 49: German (de) added de/eor tailoring with [reorder others digit].
		if nodeOlderThanCLDR49 && c.Method == "compare" && hasLanguagePrefix(locales, "de") && opts["collation"] == "eor" {
			return "cldr49-drift-de-eor-collation"
		}
		if c.Method == "resolvedOptions" {
			if resolvedOptionsDiffsOnly(ekumaRes, nodeRes, func(k string, ev, nv any, eHas, nHas bool) bool {
				es, eOK := ev.(string)
				ns, nOK := nv.(string)
				if !eHas || !nHas || !eOK || !nOK {
					return false
				}
				switch k {
				case "locale":
					eBase, eExt, _ := strings.Cut(es, "-u-")
					nBase, nExt, _ := strings.Cut(ns, "-u-")
					baseOK := eBase == nBase || isMoreSpecificLocaleTag(eBase, nBase)
					if !baseOK {
						return false
					}
					if eExt == nExt {
						return true
					}
					// V8 leaks options.collation into resolvedOptions().locale (e.g. "th" + {collation:"eor"} -> "th-u-co-eor")
					// and retains -u-co-* in locale even when usage:"search" discards collation.
					if optCo, _ := opts["collation"].(string); optCo != "" && strings.Contains(nExt, "co-"+optCo) && !strings.Contains(eExt, "co-"+optCo) {
						return true
					}
					if opts["usage"] == "search" && strings.Contains(nExt, "co-") && !strings.Contains(eExt, "co-") {
						return true
					}
				case "collation":
					// V8 resolves default collation on zh to its concrete default ("pinyin" / "stroke").
					if ev == "default" && hasLanguagePrefix(locales, "zh") && (nv == "pinyin" || nv == "stroke") {
						return true
					}
				}
				return false
			}) {
				return "collator-resolvedOptions-locale-or-v8-collation-option"
			}
		}

	case "Segmenter":
		// Rule 3 (docs/behavior.md): Dictionary word boundaries for CJK/Thai/Khmer/Burmese across
		// locales, and Greek sentence breaks at '?'.
		if len(c.Args) == 1 {
			s := argString(c.Args[0])
			gran, _ := opts["granularity"].(string)
			if gran == "word" && containsDictionaryWordScript(s) {
				return "segmenter-dictionary-word-boundaries (docs/behavior.md)"
			}
			if gran == "sentence" && hasLanguagePrefix(locales, "el") && strings.Contains(s, "?") {
				return "segmenter-greek-sentence-question-mark (docs/behavior.md)"
			}
		}

	case "DisplayNames":
		// Rule 4 (docs/behavior.md): DisplayNames uses a regular CLDR variant's canonical subtag when
		// the display locale has no translation, and canonical language code (or undefined with
		// fallback: "none") for untranslated subtags.
		if len(c.Args) == 1 {
			code := argString(c.Args[0])
			typ, _ := opts["type"].(string)
			if typ == "language" && (strings.Contains(code, "-rozaj") || strings.Contains(code, "-1996") || code == "zz" || code == "und") {
				return "displaynames-canonical-subtag-fallback (docs/behavior.md)"
			}
			if typ == "region" && code == "XQ" {
				return "displaynames-canonical-subtag-fallback (docs/behavior.md)"
			}
			if typ == "script" && code == "Qaaa" {
				return "displaynames-canonical-subtag-fallback (docs/behavior.md)"
			}
			if typ == "currency" && code == "ZZZ" {
				return "displaynames-canonical-subtag-fallback (docs/behavior.md)"
			}
			if nodeOlderThanCLDR49 {
				// CLDR 49 / ICU 79 vs Node CLDR < 49: primary dialect names apply nested bracket
				// substitution ("(...)" -> "[...]"), e.g. "engleski [SAD]" vs "engleski (SAD)".
				if typ == "language" && displayNamesDialectBracketsOnly(ekumaRes, nodeRes) {
					return "cldr49-drift-displaynames-dialect-brackets"
				}
				// CLDR 49 vs Node CLDR < 49: iso8601 calendar display name updated across locales.
				if typ == "calendar" && code == "iso8601" {
					return "cldr49-drift-calendar-iso8601"
				}
				// CLDR 49 vs Node CLDR < 49: zh-Hans-CN dialect name ("Simplified Chinese (China)"
				// vs ICU "Chinese (Simplified, China)", see intl/testdata/diff-known.txt).
				if typ == "language" && code == "zh-Hans-CN" {
					return "cldr49-drift-zh-hans-cn-dialect (diff-known.txt)"
				}
				// CLDR 49 vs Node CLDR < 49: Slovenian script names updated to feminine ("arabska", "japonska").
				if typ == "script" && (code == "Arab" || code == "Jpan") && hasLanguagePrefix(locales, "sl") {
					return "cldr49-drift-sl-script-name"
				}
				// CLDR 49 vs Node CLDR < 49: Hebrew short/narrow "second" updated ("שני׳" vs "שנ׳").
				if typ == "dateTimeField" && code == "second" && hasHebrewPrefix(locales) &&
					(opts["style"] == "short" || opts["style"] == "narrow") {
					return "cldr49-drift-he-second-short"
				}
				// CLDR 49 vs Node CLDR < 49: Serbian Latin (sh/sr-Latn) fr-CA dialect name.
				if typ == "language" && code == "fr-CA" && (hasLanguagePrefix(locales, "sh") || hasLanguagePrefix(locales, "sr")) {
					return "cldr49-drift-sr-fr-ca"
				}
				// CLDR 49 vs Node CLDR < 49: Arabic short/narrow en-US display name added parentheses.
				if typ == "language" && code == "en-US" && (opts["style"] == "short" || opts["style"] == "narrow") && hasLanguagePrefix(locales, "ar") {
					return "cldr49-drift-ar-en-us-short"
				}
			}
		}

	case "DurationFormat":
		// Rule 5 (docs/behavior.md): DurationFormat separates digital-style fields per CLDR duration
		// patterns (e.g. Serbian 'sr' / legacy alias 'sh' using '.' where ICU uses ':').
		if (opts["style"] == "digital" || hasDurationDigitalUnitOption(opts)) &&
			(hasLanguagePrefix(locales, "sr") || hasLanguagePrefix(locales, "sh")) {
			return "durationformat-digital-separator (docs/behavior.md)"
		}
		// CLDR 49 vs Node CLDR < 49: Hebrew (he/iw) unit-long end list pattern changed from
		// "{0} ו{1}" to "{0}, {1}".
		if nodeOlderThanCLDR49 && opts["style"] == "long" && hasHebrewPrefix(locales) {
			return "cldr49-drift-he-unit-long-list"
		}
		// CLDR 49 vs Node CLDR < 49: Hindi (hi) long list end pattern dropped comma before "और".
		if nodeOlderThanCLDR49 && opts["style"] == "long" && hasLanguagePrefix(locales, "hi") {
			return "cldr49-drift-hi-long-list"
		}
		// Arabic count="one" unit patterns omit "{0}" (e.g. "ساعة"); ICU drops the minus sign
		// completely on -1h whereas Ekuma preserves "\u061c-" on the leading unit.
		if hasLanguagePrefix(locales, "ar") && arabicOmitsNumberSignOnly(c.Method, ekumaRes, nodeRes) {
			return "icu-durationformat-ar-omits-number-sign"
		}

	case "DateTimeFormat":
		// Rule 6 (docs/behavior.md): Root metazone name resolution (e.g. London winter GMT) and
		// formatRange interval pattern selection from resolved single-date patterns.
		hasNamedTZ := isNamedTimeZoneStyle(opts["timeZoneName"]) || opts["timeStyle"] == "long" || opts["timeStyle"] == "full"
		if tz, _ := opts["timeZone"].(string); (tz == "Europe/London" || tz == "+00:00") &&
			hasNamedTZ &&
			isMetazoneOffsetDiff(c.Method, ekumaRes, nodeRes, c.Method == "formatRange" || c.Method == "formatRangeToParts") {
			return "datetimeformat-root-metazone (docs/behavior.md)"
		}
		if c.Method == "formatRange" || c.Method == "formatRangeToParts" {
			if (opts["timeZoneName"] == "shortOffset" || opts["timeZoneName"] == "longOffset") &&
				icuFormatRangeDropsOffsetZone(c.Method, ekumaRes, nodeRes) {
				return "icu-formatRange-drops-offset-zone"
			}
			if opts["timeZoneName"] != nil &&
				icuFormatRangeCollapsesDistinctZone(c.Method, ekumaRes, nodeRes) {
				return "icu-formatRange-collapses-distinct-zone"
			}
			if opts["dayPeriod"] != nil &&
				icuFormatRangeCollapsesFlexibleDayPeriod(c.Method, ekumaRes, nodeRes) {
				return "icu-formatRange-collapses-flexible-dayperiod"
			}
			if formatRangeEnglishSpaceOnly(c.Method, ekumaRes, nodeRes) {
				return "datetimeformat-formatRange-en-space (docs/behavior.md)"
			}
			if c.Method == "formatRangeToParts" && formatRangeToPartsLiteralMergeOnly(ekumaRes, nodeRes) {
				return "datetimeformat-formatRangeToParts-literal-merge"
			}
			if hasNamedTZ && hasExtremeTimestamp(c.Args) && isMetazoneOffsetDiff(c.Method, ekumaRes, nodeRes, true) {
				return "datetimeformat-formatRange-extreme-date-metazone"
			}
			if formatRangePunctuationOrSpaceOnly(c.Method, ekumaRes, nodeRes) {
				return "datetimeformat-formatRange-punctuation-or-space (docs/behavior.md)"
			}
		}
		// Ekuma returns modern canonical IANA time zone names (Asia/Kolkata), whereas ICU
		// returns legacy CLDR zone IDs (Asia/Calcutta); see intl/testdata/diff-known.txt.
		// Also covers implementation-defined AvailableLocales granularity (ca-ES-valencia vs ca-ES)
		// and V8 resolvedOptions() bugs (quoted-literal field leaks in PatternToOptions,
		// BestFitFormatMatcher injecting unrequested day/month/year, omitting era on ca-japanese).
		if c.Method == "resolvedOptions" {
			if resolvedOptionsDiffsOnly(ekumaRes, nodeRes, func(k string, ev, nv any, eHas, nHas bool) bool {
				if k == "timeZone" && eHas && nHas && ev == "Asia/Kolkata" && nv == "Asia/Calcutta" {
					return true
				}
				if k == "locale" && eHas && nHas {
					es, eOK := ev.(string)
					ns, nOK := nv.(string)
					return eOK && nOK && isMoreSpecificLocaleTag(es, ns)
				}
				// V8 omits era from resolvedOptions on ja-JP-u-ca-japanese even when formatted.
				if k == "era" && eHas && !nHas && ev == "short" && hasLanguagePrefix(locales, "ja") {
					return true
				}
				// V8 PatternToOptions leaks unrequested fields from quoted appendItem literals
				// or BestFitFormatMatcher adds unrequested components / adjusts numeric/2-digit width.
				if !eHas && nHas && opts[k] == nil && opts["dateStyle"] == nil && opts["timeStyle"] == nil {
					switch k {
					case "day", "month", "year", "hour", "minute", "second", "timeZoneName", "dayPeriod":
						return true
					}
				}
				if eHas && nHas && opts["dateStyle"] == nil && opts["timeStyle"] == nil {
					switch k {
					case "day", "month":
						// Implementation-defined BestFitFormatMatcher / CLDR 49 pattern width.
						return true
					}
				}
				return false
			}) {
				return "datetimeformat-resolvedOptions-iana-locale-or-v8-bug"
			}
		}
		if nodeOlderThanCLDR49 {
			// CLDR 49 vs Node CLDR < 49: English 2-digit year patterns added leading U+2019 ("’yy").
			// art-lojban / jbo is unsupported in DateTimeFormat and falls back to default en-US.
			if opts["year"] == "2-digit" &&
				(hasEnglishOrDefault(locales) || hasLanguagePrefix(locales, "art-lojban") || hasLanguagePrefix(locales, "jbo")) &&
				enTwoDigitYearApostropheOnly(c.Method, ekumaRes, nodeRes) {
				return "cldr49-drift-en-two-digit-year"
			}
			// CLDR 49 vs Node CLDR < 49: Serbian (sr/sh) weekday separator, yMMMMd ("d. MMM y."),
			// M ("L."), MMdd ("d.M."), MMMdd ("d.MMM"), and GyM/GyMd ("d.M.y. GGGGG") patterns.
			if (hasLanguagePrefix(locales, "sr") || hasLanguagePrefix(locales, "sh")) &&
				(opts["weekday"] != nil || opts["era"] != nil || opts["month"] == "2-digit" ||
					(opts["month"] == "short" && opts["day"] == "2-digit") ||
					(opts["month"] == "numeric" && opts["day"] == "2-digit" && trYMDZeroPadOnly(c.Method, ekumaRes, nodeRes)) ||
					(opts["month"] == "long" && opts["day"] != nil && opts["year"] != nil) ||
					((c.Method == "formatRange" || c.Method == "formatRangeToParts") && opts["dateStyle"] == "long") ||
					((c.Method == "formatRange" || c.Method == "formatRangeToParts") && hasExtremeTimestamp(c.Args) && trYMDZeroPadOnly(c.Method, ekumaRes, nodeRes))) {
				return "cldr49-drift-sr-date-pattern"
			}
			// CLDR 49 vs Node CLDR < 49: Persian (fa) dateTimeFormat separator updated ("،\u200f " / "، ساعت").
			if hasLanguagePrefix(locales, "fa") && (opts["timeStyle"] != nil || opts["hour"] != nil || opts["timeZoneName"] != nil) {
				return "cldr49-drift-fa-datetime-separator"
			}
			// CLDR 49 vs Node CLDR < 49: Korean (ko) Ehm "(E)" and yMd ("y/M/d" vs "y. M. d.").
			if hasLanguagePrefix(locales, "ko") && ((opts["weekday"] != nil && opts["hour"] != nil) || (opts["dateStyle"] == nil && opts["timeStyle"] == nil && opts["month"] != "long" && opts["month"] != "short" && opts["month"] != "narrow")) {
				return "cldr49-drift-ko-date-pattern"
			}
			// CLDR 49 vs Node CLDR < 49: Catalan (ca) yMMMd uses "'del' y" and Europe/London daylight name.
			if hasLanguagePrefix(locales, "ca") && opts["month"] != nil {
				return "cldr49-drift-ca-del-year"
			}
			if hasLanguagePrefix(locales, "ca") && opts["timeZone"] == "Europe/London" && hasNamedTZ {
				return "cldr49-drift-ca-london-daylight"
			}
			// CLDR 49 vs Node CLDR < 49: French (fr) / Arabic (ar) short UTC name updated ("TU" / "التوقيت العالمي").
			if (hasLanguagePrefix(locales, "fr") || hasLanguagePrefix(locales, "ar")) && hasNamedTZ && (opts["timeZone"] == nil || opts["timeZone"] == "UTC") {
				return "cldr49-drift-utc-short-name"
			}
			// CLDR 49 vs Node CLDR < 49: Arabic (ar) era+year pattern order ("م ١٩٨١..." vs "... ١٩٨١ م").
			if hasLanguagePrefix(locales, "ar") && opts["era"] != nil && opts["year"] != nil {
				return "cldr49-drift-ar-era-order"
			}
			// CLDR 49 vs Node CLDR < 49: Hebrew (he/iw) interval patterns added "ב" before month,
			// and Europe/London daylight name updated ("שעון בריטניה (קיץ)").
			if hasHebrewPrefix(locales) {
				if c.Method == "formatRange" || c.Method == "formatRangeToParts" {
					return "cldr49-drift-he-interval-month-prefix"
				}
				if opts["timeZone"] == "Europe/London" && hasNamedTZ {
					return "cldr49-drift-he-london-daylight"
				}
			}
			// CLDR 49 vs Node CLDR < 49: Greek (el) GyMMMM uses "MMMM y G" (genitive month)
			// and GyM added "M/y G" (CLDR 48 inherited root "G y-MM").
			if hasLanguagePrefix(locales, "el") && opts["era"] != nil && opts["month"] == "long" && opts["year"] != nil {
				return "cldr49-drift-el-gyMMMM"
			}
			if hasLanguagePrefix(locales, "el") && opts["era"] != nil && opts["year"] != nil &&
				(opts["month"] == "numeric" || opts["month"] == "2-digit") && opts["day"] == nil && opts["weekday"] == nil &&
				strings.Contains(string(ekumaRes.Value), "/") && strings.Contains(string(nodeRes.Value), "-") {
				return "cldr49-drift-el-gyM"
			}
			// CLDR 49 vs Node CLDR < 49: English Europe/London longGeneric ("British Time" vs "United Kingdom Time").
			if hasEnglishOrDefault(locales) && opts["timeZone"] == "Europe/London" && opts["timeZoneName"] == "longGeneric" &&
				strings.Contains(string(ekumaRes.Value), "British Time") {
				replaced := ekumaRes
				replaced.Value = json.RawMessage(strings.ReplaceAll(string(ekumaRes.Value), "British Time", "United Kingdom Time"))
				if string(replaced.Value) == string(nodeRes.Value) ||
					((c.Method == "formatRange" || c.Method == "formatRangeToParts") && formatRangeEnglishSpaceOnly(c.Method, replaced, nodeRes)) {
					return "cldr49-drift-en-london-generic"
				}
			}
			// CLDR 49 vs Node CLDR < 49: Traditional Chinese (zh-Hant) removed seldom-used
			// English short metazone abbreviations (EST/CST/MST/PST), falling back to GMT offset.
			if (hasLanguagePrefix(locales, "zh-hant") || hasLanguagePrefix(locales, "zh-tw") ||
				hasLanguagePrefix(locales, "zh-hk") || hasLanguagePrefix(locales, "zh-mo")) &&
				(opts["timeZoneName"] == "short" || opts["timeStyle"] == "long") &&
				isMetazoneOffsetDiff(c.Method, ekumaRes, nodeRes, c.Method == "formatRange" || c.Method == "formatRangeToParts") {
				return "cldr49-drift-zh-hant-short-tz"
			}
			// CLDR 49 vs Node CLDR < 49: de-CH Europe/London longGeneric ("Britische Zeit").
			if hasLanguagePrefix(locales, "de") && opts["timeZone"] == "Europe/London" && opts["timeZoneName"] == "longGeneric" {
				return "cldr49-drift-de-ch-london-generic"
			}
			// CLDR 49 vs Node CLDR < 49: Turkish (tr) yMd changed from "dd.MM.y" to "d.M.y",
			// and GyMd month width on extreme-date range.
			if hasLanguagePrefix(locales, "tr") && opts["dateStyle"] == nil && trYMDZeroPadOnly(c.Method, ekumaRes, nodeRes) {
				return "cldr49-drift-tr-ymd-pattern"
			}
			if hasLanguagePrefix(locales, "tr") && (c.Method == "formatRange" || c.Method == "formatRangeToParts") && hasExtremeTimestamp(c.Args) {
				return "cldr49-drift-tr-extreme-date-range"
			}
			// CLDR 49 vs Node CLDR < 49: Hausa (ha) GyMMMMd added comma after year ("G y, MMMM d").
			if hasLanguagePrefix(locales, "ha") && opts["era"] != nil && opts["year"] != nil && opts["month"] == "long" && opts["day"] != nil &&
				haYearCommaOnly(c.Method, ekumaRes, nodeRes) {
				return "cldr49-drift-ha-gyMMMMd-comma"
			}
			// CLDR 49 vs Node CLDR < 49: Polish (pl) Europe/London daylight name lowercased ("brytyjski czas letni").
			if hasLanguagePrefix(locales, "pl") && opts["timeZone"] == "Europe/London" && hasNamedTZ &&
				strings.ReplaceAll(string(ekumaRes.Value), "brytyjski czas letni", "Brytyjski czas letni") == string(nodeRes.Value) {
				return "cldr49-drift-pl-london-daylight"
			}
			// CLDR 49 vs Node CLDR < 49: Greek (el) Europe/London longGeneric ("Ώρα Βρετανίας").
			if hasLanguagePrefix(locales, "el") && opts["timeZone"] == "Europe/London" && opts["timeZoneName"] == "longGeneric" &&
				strings.ReplaceAll(string(ekumaRes.Value), "Ώρα Βρετανίας", "Ώρα (Ηνωμένο Βασίλειο)") == string(nodeRes.Value) {
				return "cldr49-drift-el-london-generic"
			}
			// CLDR 49 vs Node CLDR < 49: Traditional Chinese (zh-Hant) yMMMMEd added space before weekday ("y年M月d日 E").
			if hasLanguagePrefix(locales, "zh") && opts["month"] == "long" && opts["day"] != nil && opts["weekday"] != nil && opts["year"] != nil &&
				strings.ReplaceAll(string(ekumaRes.Value), "日 星期", "日星期") == string(nodeRes.Value) {
				return "cldr49-drift-zh-hant-yMMMMEd-space"
			}
			// CLDR 49 vs Node CLDR < 49: Swedish (sv) GyMEd updated to "E, y-MM-dd GGGGG".
			if hasLanguagePrefix(locales, "sv") && opts["era"] != nil && opts["year"] != nil && opts["month"] != nil && opts["day"] != nil && opts["weekday"] != nil {
				return "cldr49-drift-sv-gyMEd"
			}
			// CLDR 49 vs Node CLDR < 49: Turkish (tr) GyM era moved before month/year ("G M/y").
			if hasLanguagePrefix(locales, "tr") && opts["era"] != nil && opts["year"] != nil && opts["month"] != nil && opts["day"] == nil {
				return "cldr49-drift-tr-gyM-era-order"
			}
			// CLDR 49 vs Node CLDR < 49: German (de) added GyMMMMEd ("d MMMM Y G, E").
			if hasLanguagePrefix(locales, "de") && opts["era"] != nil && opts["year"] != nil && opts["month"] == "long" && opts["day"] != nil && opts["weekday"] != nil {
				return "cldr49-drift-de-gyMMMMEd"
			}
			// CLDR 49 vs Node CLDR < 49: Slovenian (sl) updated GyM to "M/y G" (CLDR 48 used "MMM y G").
			if hasLanguagePrefix(locales, "sl") && opts["era"] != nil && opts["year"] != nil &&
				(opts["month"] == "numeric" || opts["month"] == "2-digit") && opts["day"] == nil && opts["weekday"] == nil &&
				slGyMNumericVsAbbrevMonth(c.Method, ekumaRes, nodeRes) {
				return "cldr49-drift-sl-gyM"
			}
			// CLDR 49 vs Node CLDR < 49: Hindi (hi) added comma after month in yMMMMd/GyMMMMd ("d MMMM, y").
			if hasLanguagePrefix(locales, "hi") && opts["month"] == "long" && opts["day"] != nil && opts["year"] != nil &&
				haYearCommaOnly(c.Method, ekumaRes, nodeRes) {
				return "cldr49-drift-hi-yMMMMd-comma"
			}
		}
		// Hebrew calendar RBNF numerals ("hebr") vs Latin digits, Thai Buddhist calendar
		// (default calendar for th-TH, proleptic Gregorian vs ICU Julian + CLDR 49 "น."/"ที่"),
		// and Japanese calendar pre-Meiji extreme dates (proleptic Gregorian + BCE/CE vs ICU Julian + Taika).
		for _, loc := range locales {
			if strings.Contains(strings.ToLower(loc), "-u-ca-hebrew") {
				return "datetimeformat-hebrew-calendar-rbnf"
			}
			if strings.Contains(strings.ToLower(loc), "-u-ca-buddhist") || hasLanguagePrefix(locales, "th") {
				return "datetimeformat-buddhist-calendar (diff-known.txt)"
			}
			if strings.Contains(strings.ToLower(loc), "-u-ca-japanese") && hasExtremeTimestamp(c.Args) {
				return "datetimeformat-japanese-calendar-pre-meiji"
			}
		}
		// Implementation-defined BestFitFormatMatcher / appendItems ordering for unusual
		// component combinations not in CLDR availableFormats (weekday without day, era without
		// year, or day+year without month).
		if opts["dateStyle"] == nil && opts["timeStyle"] == nil {
			unusual := (opts["weekday"] != nil && opts["day"] == nil) ||
				(opts["era"] != nil && opts["year"] == nil) ||
				(opts["day"] != nil && opts["year"] != nil && opts["month"] == nil)
			if unusual {
				return "datetimeformat-appendItems-unusual-skeleton"
			}
			if (c.Method == "formatRange" || c.Method == "formatRangeToParts") && opts["month"] != nil && opts["year"] == nil {
				return "datetimeformat-formatRange-omitted-year (docs/behavior.md)"
			}
		}
		// Historical pre-1970 generic metazone name (e.g. America/New_York "Eastern Time" vs "New York Time").
		if hasNamedTZ && hasExtremeTimestamp(c.Args) {
			return "datetimeformat-extreme-date-metazone"
		}
	}

	return ""
}

func runEkumaDiffBatch(t *testing.T, inputJSON []byte) []diffNodeResult {
	t.Helper()
	var vm ekuma.VM
	if err := vm.SetLocale("en-US"); err != nil {
		t.Fatal(err)
	}
	vm.SetTimeZone(time.UTC)
	if err := vm.Global().Set(t.Context(), "__diffInputJSON", vm.ValueOf(string(inputJSON))); err != nil {
		t.Fatal(err)
	}
	raw := evalLocale(t, vm.InitialRealm(), diffNodeRunnerJS+"\nrunDiffBatch(__diffInputJSON);")
	var results []diffNodeResult
	if err := json.Unmarshal([]byte(raw), &results); err != nil {
		t.Fatalf("failed to unmarshal Ekuma diff batch results: %v", err)
	}
	return results
}

func runNodeDiffBatch(t *testing.T, nodeBin string, cases []diffNodeCase) nodeBatchOutput {
	t.Helper()
	inputJSON, err := json.Marshal(cases)
	if err != nil {
		t.Fatalf("marshal cases: %v", err)
	}
	nodeScript := diffNodeRunnerJS + `
const fs = require("fs");
const input = fs.readFileSync(0, "utf8");
const results = JSON.parse(runDiffBatch(input));
process.stdout.write(JSON.stringify({
	meta: {
		node: process.version || "",
		icu: (process.versions && process.versions.icu) || "",
		cldr: (process.versions && process.versions.cldr) || "",
		pluralRulesNoNotation: typeof new Intl.PluralRules("en").resolvedOptions().notation === "undefined",
	},
	results,
}));
`
	cmd := exec.CommandContext(t.Context(), nodeBin, "-e", nodeScript)
	cmd.Env = append(os.Environ(), "TZ=UTC", "LC_ALL=en_US.UTF-8")
	cmd.Stdin = bytes.NewReader(inputJSON)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if strings.Contains(stderr.String(), "Fatal error") {
			if len(cases) == 1 {
				return nodeBatchOutput{
					Results: []diffNodeResult{{
						ID:        cases[0].ID,
						OK:        false,
						ErrorName: "NodeV8FatalCrash",
						Message:   err.Error(),
					}},
				}
			}
			mid := len(cases) / 2
			left := runNodeDiffBatch(t, nodeBin, cases[:mid])
			right := runNodeDiffBatch(t, nodeBin, cases[mid:])
			meta := left.Meta
			if meta.Node == "" {
				meta = right.Meta
			}
			return nodeBatchOutput{
				Meta:    meta,
				Results: append(left.Results, right.Results...),
			}
		}
		t.Fatalf("node (%s) failed: %v\nstderr:\n%s", nodeBin, err, stderr.String())
	}
	var out nodeBatchOutput
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("failed to unmarshal Node diff batch results: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}
	return out
}

func formatDiffResult(r diffNodeResult) string {
	if r.OK {
		return "OK " + string(r.Value)
	}
	return fmt.Sprintf("ERR %s (%s)", r.ErrorName, r.Message)
}

func TestIntlDiffNode(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping TestIntlDiffNode in -short mode")
	}
	nodeBin := resolveIntlDiffNode(t)

	if *flagIntlDiffCases <= 0 {
		t.Fatalf("-intl.diff.cases must be > 0, got %d", *flagIntlDiffCases)
	}
	apis, err := parseDiffNodeAPIs(*flagIntlDiffAPI)
	if err != nil {
		t.Fatal(err)
	}

	cases := generateDiffNodeCases(*flagIntlDiffSeed, *flagIntlDiffCases, apis)
	inputJSON, err := json.Marshal(cases)
	if err != nil {
		t.Fatalf("marshal cases: %v", err)
	}

	ekumaResults := runEkumaDiffBatch(t, inputJSON)
	nodeOut := runNodeDiffBatch(t, nodeBin, cases)

	if len(ekumaResults) != len(cases) {
		t.Fatalf("Ekuma returned %d results for %d cases", len(ekumaResults), len(cases))
	}
	if len(nodeOut.Results) != len(cases) {
		t.Fatalf("Node returned %d results for %d cases", len(nodeOut.Results), len(cases))
	}

	var matched, allowlisted, mismatched int
	allowCounts := map[string]int{}
	const maxLoggedMismatches = 25

	for i, c := range cases {
		er := ekumaResults[i]
		nr := nodeOut.Results[i]
		if diffResultsMatch(er, nr) {
			matched++
			continue
		}
		if reason := classifyDocumentedDiff(c, er, nr, nodeOut.Meta); reason != "" {
			allowlisted++
			allowCounts[reason]++
			continue
		}
		mismatched++
		if mismatched <= maxLoggedMismatches {
			caseJSON, _ := json.Marshal(c)
			repro := fmt.Sprintf("EKUMA_NODE_DIFF=1 go test -count=1 -v -run '^TestIntlDiffNode$' ./intl -intl.diff.seed=%d -intl.diff.cases=%d -intl.diff.api=%s",
				*flagIntlDiffSeed, *flagIntlDiffCases, c.API)
			t.Errorf("mismatch #%d (case %d, %s.%s):\n  repro: %s\n  node:  %s (ICU %s, CLDR %s) vs Ekuma (CLDR 49 / ICU 79.1)\n  input: %s\n  ekuma: %s\n  node:  %s",
				mismatched, c.ID, c.API, c.Method, repro,
				nodeOut.Meta.Node, nodeOut.Meta.ICU, nodeOut.Meta.CLDR,
				string(caseJSON), formatDiffResult(er), formatDiffResult(nr))
		}
	}

	if mismatched > maxLoggedMismatches {
		t.Errorf("... and %d more mismatches omitted", mismatched-maxLoggedMismatches)
	}

	t.Logf("TestIntlDiffNode summary: node=%s icu=%s cldr=%s (Ekuma CLDR 49 / ICU 79.1) seed=%d total=%d matched=%d allowlisted=%d mismatched=%d",
		nodeOut.Meta.Node, nodeOut.Meta.ICU, nodeOut.Meta.CLDR,
		*flagIntlDiffSeed, len(cases), matched, allowlisted, mismatched)

	if len(allowCounts) > 0 {
		reasons := make([]string, 0, len(allowCounts))
		for r := range allowCounts {
			reasons = append(reasons, r)
		}
		slices.Sort(reasons)
		for _, r := range reasons {
			t.Logf("  allowlisted [%d]: %s", allowCounts[r], r)
		}
	}
}

func TestGenerateDiffNodeCasesPerAPIReproducible(t *testing.T) {
	const seed int64 = 42
	const total = 500
	unfiltered := generateDiffNodeCases(seed, total, allDiffNodeAPIs)

	for _, api := range []string{"DateTimeFormat", "Collator", "NumberFormat"} {
		var fromUnfiltered []diffNodeCase
		for _, c := range unfiltered {
			if c.API == api {
				c.ID = 0
				fromUnfiltered = append(fromUnfiltered, c)
			}
		}
		if len(fromUnfiltered) == 0 {
			t.Fatalf("no %s cases in unfiltered run", api)
		}
		filtered := generateDiffNodeCases(seed, len(fromUnfiltered), []string{api})
		for i := range filtered {
			filtered[i].ID = 0
		}
		if !reflect.DeepEqual(fromUnfiltered, filtered) {
			t.Fatalf("filtered -intl.diff.api=%s cases diverged from unfiltered run", api)
		}
	}
}

func TestClassifyDocumentedDiffTightAllowlists(t *testing.T) {
	meta48 := nodeVersionMeta{Node: "v26.8.1", ICU: "78.3", CLDR: "48.0"}
	meta49 := nodeVersionMeta{Node: "v27.0.0", ICU: "79.1", CLDR: "49.0"}
	metaEmpty := nodeVersionMeta{}

	okJSON := func(v any) diffNodeResult {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return diffNodeResult{OK: true, Value: b}
	}

	// 1. cldr49-drift-* rules must be gated on Node CLDR < 49.
	cldrDriftCases := []struct {
		name string
		c    diffNodeCase
		e, n diffNodeResult
	}{
		{
			name: "fa-currency-accounting",
			c: diffNodeCase{
				API: "NumberFormat", Method: "format", Locales: "fa-IR",
				Options: map[string]any{"style": "currency", "currency": "USD", "currencySign": "accounting"},
				Args:    []any{-10},
			},
			e: okJSON("($10)"),
			n: okJSON("$(10)"),
		},
		{
			name: "th-calendar-iso8601",
			c: diffNodeCase{
				API: "DisplayNames", Method: "of", Locales: "th-TH",
				Options: map[string]any{"type": "calendar"},
				Args:    []any{"iso8601"},
			},
			e: okJSON("new"),
			n: okJSON("old"),
		},
		{
			name: "he-unit-long-list",
			c: diffNodeCase{
				API: "DurationFormat", Method: "format", Locales: "he-IL",
				Options: map[string]any{"style": "long"},
			},
			e: okJSON("a, b"),
			n: okJSON("a וb"),
		},
		{
			name: "sr-weekday-separator",
			c: diffNodeCase{
				API: "DateTimeFormat", Method: "format", Locales: "sr-Latn-RS",
				Options: map[string]any{"weekday": "short", "day": "numeric", "month": "short"},
			},
			e: okJSON("pon 1. jan"),
			n: okJSON("pon, 1. jan"),
		},
	}
	for _, tc := range cldrDriftCases {
		if got := classifyDocumentedDiff(tc.c, tc.e, tc.n, meta48); got == "" {
			t.Errorf("%s: expected allowlist match for CLDR 48.0, got empty", tc.name)
		}
		if got := classifyDocumentedDiff(tc.c, tc.e, tc.n, meta49); got != "" {
			t.Errorf("%s: expected no allowlist match for CLDR 49.0, got %q", tc.name, got)
		}
		if got := classifyDocumentedDiff(tc.c, tc.e, tc.n, metaEmpty); got != "" {
			t.Errorf("%s: expected no allowlist match for unknown CLDR, got %q", tc.name, got)
		}
	}

	// 2. Collator root Han ordering requires Han in BOTH strings.
	collHanBoth := diffNodeCase{
		API: "Collator", Method: "compare", Locales: "en-US", Options: map[string]any{},
		Args: []any{"一二", "漢字"},
	}
	if got := classifyDocumentedDiff(collHanBoth, okJSON(-1), okJSON(1), meta48); got == "" {
		t.Errorf("Collator Han vs Han: expected allowlist match")
	}
	collHanASCII := diffNodeCase{
		API: "Collator", Method: "compare", Locales: "en-US", Options: map[string]any{},
		Args: []any{"漢字", "hello"},
	}
	if got := classifyDocumentedDiff(collHanASCII, okJSON(-1), okJSON(1), meta48); got != "" {
		t.Errorf("Collator Han vs ASCII: expected no allowlist match, got %q", got)
	}

	// 3. DateTimeFormat Europe/London root metazone must not mask shortOffset/longOffset or date-field bugs.
	londonShort := diffNodeCase{
		API: "DateTimeFormat", Method: "format", Locales: "de-DE",
		Options: map[string]any{"timeZone": "Europe/London", "timeZoneName": "short"},
	}
	if got := classifyDocumentedDiff(londonShort, okJSON("15.01.2024, GMT"), okJSON("15.01.2024, GMT+0"), meta48); got == "" {
		t.Errorf("Europe/London short zone diff: expected allowlist match")
	}
	if got := classifyDocumentedDiff(londonShort, okJSON("15.01.2024, GMT"), okJSON("16.01.2024, GMT"), meta48); got != "" {
		t.Errorf("Europe/London date-field bug: expected no allowlist match, got %q", got)
	}
	londonShortOffset := diffNodeCase{
		API: "DateTimeFormat", Method: "format", Locales: "de-DE",
		Options: map[string]any{"timeZone": "Europe/London", "timeZoneName": "shortOffset"},
	}
	if got := classifyDocumentedDiff(londonShortOffset, okJSON("15.01.2024, GMT+0"), okJSON("15.01.2024, GMT+1"), meta48); got != "" {
		t.Errorf("Europe/London shortOffset: expected no allowlist match, got %q", got)
	}

	// 4. DateTimeFormat.formatRange must allow narrow spacing/punctuation diffs but reject real bugs.
	frCase := diffNodeCase{
		API: "DateTimeFormat", Method: "formatRange", Locales: "en-US",
		Options: map[string]any{"day": "numeric"},
		Args:    []any{float64(-2208988800000), float64(-8640000000000000)},
	}
	if got := classifyDocumentedDiff(frCase, okJSON("12/31/1899 AD – 4/19/271822 BC"), okJSON("12/31/1899 AD\u2009–\u20094/19/271822 BC"), meta48); got == "" {
		t.Errorf("formatRange en space diff: expected allowlist match")
	}
	if got := classifyDocumentedDiff(frCase, okJSON("31 – 19"), okJSON("12/31/1899 AD\u2009–\u20094/19/271822 BC"), meta48); got != "" {
		t.Errorf("formatRange missing era/year/month bug: expected no allowlist match, got %q", got)
	}
	if got := classifyDocumentedDiff(frCase, okJSON("1/5/2025 – 4/4/2026"), okJSON("1/6/2025 – 4/4/2026"), meta48); got != "" {
		t.Errorf("formatRange wrong day bug: expected no allowlist match, got %q", got)
	}

	// 5. New CLDR 49 drift rules must be gated on Node CLDR < 49.
	moreCLDRDriftCases := []struct {
		name string
		c    diffNodeCase
		e, n diffNodeResult
	}{
		{
			name: "tr-currency-name",
			c: diffNodeCase{
				API:     "NumberFormat",
				Method:  "format",
				Locales: "tr-TR",
				Options: map[string]any{
					"style":           "currency",
					"currency":        "JPY",
					"currencyDisplay": "name",
				},
				Args: []any{2},
			},
			e: okJSON("2 Japon yeni"),
			n: okJSON("¥2 Japon yeni"),
		},
		{
			name: "es-ordinal-plural",
			c: diffNodeCase{
				API:     "PluralRules",
				Method:  "select",
				Locales: "es-ES",
				Options: map[string]any{
					"type": "ordinal",
				},
				Args: []any{1},
			},
			e: okJSON("one"),
			n: okJSON("other"),
		},
		{
			name: "hi-long-conjunction-list",
			c: diffNodeCase{
				API:     "ListFormat",
				Method:  "format",
				Locales: "hi-IN",
				Options: map[string]any{
					"style": "long",
					"type":  "conjunction",
				},
			},
			e: okJSON("a, b और c"),
			n: okJSON("a, b, और c"),
		},
		{
			name: "he-reltime-second-short",
			c: diffNodeCase{
				API:     "RelativeTimeFormat",
				Method:  "format",
				Locales: "he-IL",
				Options: map[string]any{
					"style":   "short",
					"numeric": "always",
				},
				Args: []any{5, "second"},
			},
			e: okJSON("בעוד 5 שני׳"),
			n: okJSON("בעוד 5 שנ׳"),
		},
		{
			name: "sl-reltime-narrow-year",
			c: diffNodeCase{
				API:     "RelativeTimeFormat",
				Method:  "format",
				Locales: "sl-SI",
				Options: map[string]any{
					"style":   "narrow",
					"numeric": "always",
				},
				Args: []any{-1, "year"},
			},
			e: okJSON("pred 1 l."),
			n: okJSON("pred 1 letom"),
		},
		{
			name: "en-two-digit-year-apostrophe",
			c: diffNodeCase{
				API:     "DateTimeFormat",
				Method:  "format",
				Locales: "en-US",
				Options: map[string]any{
					"year":  "2-digit",
					"month": "short",
					"day":   "numeric",
				},
			},
			e: okJSON("Jun 15, ’24"),
			n: okJSON("Jun 15, 24"),
		},
	}
	for _, tc := range moreCLDRDriftCases {
		if got := classifyDocumentedDiff(tc.c, tc.e, tc.n, meta48); got == "" {
			t.Errorf("%s: expected allowlist match for CLDR 48.0, got empty", tc.name)
		}
		if got := classifyDocumentedDiff(tc.c, tc.e, tc.n, meta49); got != "" {
			t.Errorf("%s: expected no allowlist match for CLDR 49.0, got %q", tc.name, got)
		}
	}

	// 6. Tight structural rules must not mask real bugs.
	// en-two-digit-year must reject actual date differences even under CLDR 48.
	en2Digit := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "format",
		Locales: "en-US",
		Options: map[string]any{
			"year":  "2-digit",
			"month": "short",
			"day":   "numeric",
		},
	}
	if got := classifyDocumentedDiff(en2Digit, okJSON("Jun 15, ’24"), okJSON("Jun 16, 24"), meta48); got != "" {
		t.Errorf("en 2-digit year wrong day: expected no allowlist match, got %q", got)
	}
	// ListFormat empty element rule must reject non-empty element diffs.
	lfCase := diffNodeCase{
		API:     "ListFormat",
		Method:  "formatToParts",
		Locales: "en-US",
		Options: map[string]any{},
	}
	if got := classifyDocumentedDiff(lfCase,
		okJSON([]map[string]any{{"type": "element", "value": "a"}, {"type": "literal", "value": ", "}, {"type": "element", "value": ""}}),
		okJSON([]map[string]any{{"type": "element", "value": "a"}, {"type": "literal", "value": ", "}}),
		meta48); got == "" {
		t.Errorf("ListFormat empty element: expected allowlist match")
	}
	if got := classifyDocumentedDiff(lfCase,
		okJSON([]map[string]any{{"type": "element", "value": "a"}, {"type": "element", "value": "b"}}),
		okJSON([]map[string]any{{"type": "element", "value": "a"}}),
		meta48); got != "" {
		t.Errorf("ListFormat dropped non-empty element: expected no allowlist match, got %q", got)
	}
	// NumberFormat currency source-only bug must reject value diffs.
	nfRange := diffNodeCase{
		API:     "NumberFormat",
		Method:  "formatRangeToParts",
		Locales: "en-US",
		Options: map[string]any{
			"style":    "currency",
			"currency": "JPY",
		},
	}
	if got := classifyDocumentedDiff(nfRange,
		okJSON([]map[string]any{{"type": "integer", "value": "10", "source": "startRange"}}),
		okJSON([]map[string]any{{"type": "integer", "value": "10", "source": "shared"}}),
		meta48); got == "" {
		t.Errorf("NumberFormat currency source-only diff: expected allowlist match")
	}
	if got := classifyDocumentedDiff(nfRange,
		okJSON([]map[string]any{{"type": "integer", "value": "10", "source": "startRange"}}),
		okJSON([]map[string]any{{"type": "integer", "value": "11", "source": "shared"}}),
		meta48); got != "" {
		t.Errorf("NumberFormat currency value diff: expected no allowlist match, got %q", got)
	}
	// Arabic omits-number sign rule must reject wrong unit text.
	dfAr := diffNodeCase{
		API:     "DurationFormat",
		Method:  "format",
		Locales: "ar-EG",
		Options: map[string]any{
			"style": "long",
		},
	}
	if got := classifyDocumentedDiff(dfAr, okJSON("\u061c-ساعة"), okJSON("ساعة"), meta48); got == "" {
		t.Errorf("DurationFormat ar omits-number sign: expected allowlist match")
	}
	if got := classifyDocumentedDiff(dfAr, okJSON("\u061c-ساعة"), okJSON("ساعتان"), meta48); got != "" {
		t.Errorf("DurationFormat ar wrong unit: expected no allowlist match, got %q", got)
	}
	// DisplayNames dialect bracket substitution must be CLDR < 49 gated and reject wrong text.
	dnBracket := diffNodeCase{
		API:     "DisplayNames",
		Method:  "of",
		Locales: "sh",
		Options: map[string]any{
			"type":  "language",
			"style": "short",
		},
		Args: []any{"en-US"},
	}
	if got := classifyDocumentedDiff(dnBracket, okJSON("engleski [SAD]"), okJSON("engleski (SAD)"), meta48); got == "" {
		t.Errorf("DisplayNames dialect brackets: expected allowlist match for CLDR 48")
	}
	if got := classifyDocumentedDiff(dnBracket, okJSON("engleski [SAD]"), okJSON("engleski (SAD)"), meta49); got != "" {
		t.Errorf("DisplayNames dialect brackets: expected no allowlist match for CLDR 49, got %q", got)
	}
	if got := classifyDocumentedDiff(dnBracket, okJSON("engleski [SAD]"), okJSON("francuski (SAD)"), meta48); got != "" {
		t.Errorf("DisplayNames dialect brackets wrong language: expected no allowlist match, got %q", got)
	}

	// 7. Additional CLDR 49 drift and structural ICU rules must be tight.
	trYMD := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "format",
		Locales: "tr-TR",
		Options: map[string]any{},
	}
	if got := classifyDocumentedDiff(trYMD, okJSON("1.5.2019"), okJSON("01.05.2019"), meta48); got == "" {
		t.Errorf("tr yMd zero-pad diff: expected allowlist match for CLDR 48")
	}
	if got := classifyDocumentedDiff(trYMD, okJSON("1.5.2019"), okJSON("01.05.2019"), meta49); got != "" {
		t.Errorf("tr yMd zero-pad diff: expected no allowlist match for CLDR 49, got %q", got)
	}
	if got := classifyDocumentedDiff(trYMD, okJSON("1.5.2019"), okJSON("02.05.2019"), meta48); got != "" {
		t.Errorf("tr yMd wrong day: expected no allowlist match, got %q", got)
	}

	haCelsius := diffNodeCase{
		API:     "NumberFormat",
		Method:  "formatToParts",
		Locales: "ha-Arab",
		Options: map[string]any{
			"localeMatcher": "lookup",
			"style":         "unit",
			"unit":          "celsius",
			"unitDisplay":   "narrow",
		},
	}
	if got := classifyDocumentedDiff(haCelsius,
		okJSON([]map[string]any{{"type": "unit", "value": "°S"}, {"type": "integer", "value": "5"}}),
		okJSON([]map[string]any{{"type": "unit", "value": "S°"}, {"type": "integer", "value": "5"}}),
		meta48); got == "" {
		t.Errorf("ha celsius symbol order: expected allowlist match for CLDR 48")
	}
	if got := classifyDocumentedDiff(haCelsius,
		okJSON([]map[string]any{{"type": "unit", "value": "°S"}, {"type": "integer", "value": "5"}}),
		okJSON([]map[string]any{{"type": "unit", "value": "S°"}, {"type": "integer", "value": "5"}}),
		meta49); got != "" {
		t.Errorf("ha celsius symbol order: expected no allowlist match for CLDR 49, got %q", got)
	}
	if got := classifyDocumentedDiff(haCelsius,
		okJSON([]map[string]any{{"type": "unit", "value": "°S"}, {"type": "integer", "value": "5"}}),
		okJSON([]map[string]any{{"type": "unit", "value": "S°"}, {"type": "integer", "value": "6"}}),
		meta48); got != "" {
		t.Errorf("ha celsius wrong digit: expected no allowlist match, got %q", got)
	}

	haComma := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "format",
		Locales: "ha-Arab",
		Options: map[string]any{
			"localeMatcher": "lookup",
			"era":           "narrow",
			"year":          "numeric",
			"month":         "long",
			"day":           "numeric",
		},
	}
	if got := classifyDocumentedDiff(haComma, okJSON("BHAI 2024, Satumba 13"), okJSON("BHAI 2024 Satumba 13"), meta48); got == "" {
		t.Errorf("ha GyMMMMd comma: expected allowlist match for CLDR 48")
	}
	if got := classifyDocumentedDiff(haComma, okJSON("BHAI 2024, Satumba 13"), okJSON("BHAI 2024 Satumba 13"), meta49); got != "" {
		t.Errorf("ha GyMMMMd comma: expected no allowlist match for CLDR 49, got %q", got)
	}
	if got := classifyDocumentedDiff(haComma, okJSON("BHAI 2024, Satumba 13"), okJSON("BHAI 2025 Satumba 13"), meta48); got != "" {
		t.Errorf("ha GyMMMMd wrong year: expected no allowlist match, got %q", got)
	}

	deEOR := diffNodeCase{
		API:     "Collator",
		Method:  "compare",
		Locales: "de-DE",
		Options: map[string]any{
			"collation": "eor",
		},
		Args: []any{"a", "1"},
	}
	if got := classifyDocumentedDiff(deEOR, okJSON(-1), okJSON(1), meta48); got == "" {
		t.Errorf("de eor collation: expected allowlist match for CLDR 48")
	}
	if got := classifyDocumentedDiff(deEOR, okJSON(-1), okJSON(1), meta49); got != "" {
		t.Errorf("de eor collation: expected no allowlist match for CLDR 49, got %q", got)
	}

	caLondon := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "format",
		Locales: "ca-ES-valencia",
		Options: map[string]any{
			"timeStyle": "full",
			"timeZone":  "Europe/London",
		},
	}
	if got := classifyDocumentedDiff(caLondon, okJSON("15:30:00 (Hora d’estiu del Regne Unit)"), okJSON("15:30:00 (Hora d’estiu britànica)"), meta48); got == "" {
		t.Errorf("ca Europe/London daylight: expected allowlist match for CLDR 48")
	}
	if got := classifyDocumentedDiff(caLondon, okJSON("15:30:00 (Hora d’estiu del Regne Unit)"), okJSON("15:30:00 (Hora d’estiu britànica)"), meta49); got != "" {
		t.Errorf("ca Europe/London daylight: expected no allowlist match for CLDR 49, got %q", got)
	}

	compactOuter := diffNodeCase{
		API:     "NumberFormat",
		Method:  "formatRange",
		Locales: "ru-RU",
		Options: map[string]any{
			"notation":    "compact",
			"style":       "unit",
			"unit":        "meter",
			"unitDisplay": "long",
		},
	}
	if got := classifyDocumentedDiff(compactOuter, okJSON("-0,001 – -9007,2\u00a0трлн метров"), okJSON("-0,001 – -9007,2\u00a0трлн метр"), meta48); got == "" {
		t.Errorf("compact outer plural diff: expected allowlist match")
	}
	if got := classifyDocumentedDiff(compactOuter, okJSON("-0,001 – -9007,2\u00a0трлн метров"), okJSON("-0,001 – -9007,3\u00a0трлн метр"), meta48); got != "" {
		t.Errorf("compact outer plural wrong digit: expected no allowlist match, got %q", got)
	}

	heUnitSign := diffNodeCase{
		API:     "NumberFormat",
		Method:  "formatRangeToParts",
		Locales: "he-IL",
		Options: map[string]any{
			"style":       "unit",
			"unit":        "byte",
			"unitDisplay": "narrow",
		},
	}
	if got := classifyDocumentedDiff(heUnitSign,
		okJSON([]map[string]any{
			{"source": "shared", "type": "unit", "value": "B"},
			{"source": "shared", "type": "literal", "value": "\u200f\u200e"},
			{"source": "shared", "type": "minusSign", "value": "-"},
			{"source": "startRange", "type": "integer", "value": "9"},
		}),
		okJSON([]map[string]any{
			{"source": "shared", "type": "literal", "value": "\u200e"},
			{"source": "shared", "type": "minusSign", "value": "-"},
			{"source": "shared", "type": "unit", "value": "B"},
			{"source": "shared", "type": "literal", "value": "\u200f"},
			{"source": "startRange", "type": "integer", "value": "9"},
		}),
		meta48); got == "" {
		t.Errorf("he unit sign order diff: expected allowlist match")
	}
	if got := classifyDocumentedDiff(heUnitSign,
		okJSON([]map[string]any{
			{"source": "shared", "type": "unit", "value": "B"},
			{"source": "shared", "type": "literal", "value": "\u200f\u200e"},
			{"source": "shared", "type": "minusSign", "value": "-"},
			{"source": "startRange", "type": "integer", "value": "9"},
		}),
		okJSON([]map[string]any{
			{"source": "shared", "type": "literal", "value": "\u200e"},
			{"source": "shared", "type": "minusSign", "value": "-"},
			{"source": "shared", "type": "unit", "value": "B"},
			{"source": "shared", "type": "literal", "value": "\u200f"},
			{"source": "startRange", "type": "integer", "value": "8"},
		}),
		meta48); got != "" {
		t.Errorf("he unit sign order wrong digit: expected no allowlist match, got %q", got)
	}

	// 8. Tight allowlists for signed-zero formatRange, Arabic compact percent ALM,
	// pre-Meiji Japanese calendar, and additional CLDR 49 drift rules.
	signedZeroRange := diffNodeCase{
		API:     "NumberFormat",
		Method:  "formatRange",
		Locales: "es-ES",
		Options: map[string]any{
			"signDisplay": "never",
			"style":       "unit",
			"unit":        "meter",
		},
		Args: []any{jsSpecialNum("-0"), 1e-308},
	}
	if got := classifyDocumentedDiff(signedZeroRange, okJSON("~0 m"), okJSON("0-0 m"), meta48); got == "" {
		t.Errorf("signed-zero formatRange: expected allowlist match")
	}
	if got := classifyDocumentedDiff(signedZeroRange, okJSON("~1 m"), okJSON("1-1 m"), meta48); got != "" {
		t.Errorf("signed-zero formatRange non-zero: expected no allowlist match, got %q", got)
	}

	arCompactPct := diffNodeCase{
		API:     "NumberFormat",
		Method:  "format",
		Locales: "ar-EG",
		Options: map[string]any{
			"notation": "compact",
			"style":    "percent",
		},
	}
	if got := classifyDocumentedDiff(arCompactPct, okJSON("\u061c-١٢٣\u00a0ألف٪\u061c"), okJSON("\u061c-١٢٣\u00a0ألف٪"), meta48); got == "" {
		t.Errorf("ar compact percent trailing ALM: expected allowlist match")
	}
	if got := classifyDocumentedDiff(arCompactPct, okJSON("\u061c-١٢٣\u00a0ألف٪\u061c"), okJSON("\u061c-١٢٤\u00a0ألف٪"), meta48); got != "" {
		t.Errorf("ar compact percent wrong digit: expected no allowlist match, got %q", got)
	}

	plLondon := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "format",
		Locales: "pl-PL",
		Options: map[string]any{
			"timeStyle": "full",
			"timeZone":  "Europe/London",
		},
	}
	if got := classifyDocumentedDiff(plLondon, okJSON("13:00:00 brytyjski czas letni"), okJSON("13:00:00 Brytyjski czas letni"), meta48); got == "" {
		t.Errorf("pl London daylight: expected allowlist match for CLDR 48")
	}
	if got := classifyDocumentedDiff(plLondon, okJSON("13:00:00 brytyjski czas letni"), okJSON("13:00:00 Brytyjski czas letni"), meta49); got != "" {
		t.Errorf("pl London daylight: expected no allowlist match for CLDR 49, got %q", got)
	}
	if got := classifyDocumentedDiff(plLondon, okJSON("13:00:00 brytyjski czas letni"), okJSON("14:00:00 Brytyjski czas letni"), meta48); got != "" {
		t.Errorf("pl London daylight wrong hour: expected no allowlist match, got %q", got)
	}

	elLondon := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "format",
		Locales: "el-GR",
		Options: map[string]any{
			"timeZone":     "Europe/London",
			"timeZoneName": "longGeneric",
		},
	}
	if got := classifyDocumentedDiff(elLondon, okJSON("1982, Ώρα Βρετανίας"), okJSON("1982, Ώρα (Ηνωμένο Βασίλειο)"), meta48); got == "" {
		t.Errorf("el London longGeneric: expected allowlist match for CLDR 48")
	}
	if got := classifyDocumentedDiff(elLondon, okJSON("1982, Ώρα Βρετανίας"), okJSON("1982, Ώρα (Ηνωμένο Βασίλειο)"), meta49); got != "" {
		t.Errorf("el London longGeneric: expected no allowlist match for CLDR 49, got %q", got)
	}
	if got := classifyDocumentedDiff(elLondon, okJSON("1982, Ώρα Βρετανίας"), okJSON("1983, Ώρα (Ηνωμένο Βασίλειο)"), meta48); got != "" {
		t.Errorf("el London longGeneric wrong year: expected no allowlist match, got %q", got)
	}

	slShortYear := diffNodeCase{
		API:     "RelativeTimeFormat",
		Method:  "format",
		Locales: "sl-SI",
		Options: map[string]any{
			"style":   "short",
			"numeric": "always",
		},
		Args: []any{-1, "years"},
	}
	if got := classifyDocumentedDiff(slShortYear, okJSON("pred 1 l."), okJSON("pred 1 letom"), meta48); got == "" {
		t.Errorf("sl short year: expected allowlist match for CLDR 48")
	}
	if got := classifyDocumentedDiff(slShortYear, okJSON("pred 1 l."), okJSON("pred 1 letom"), meta49); got != "" {
		t.Errorf("sl short year: expected no allowlist match for CLDR 49, got %q", got)
	}
	if got := classifyDocumentedDiff(slShortYear, okJSON("pred 1 l."), okJSON("pred 2 letom"), meta48); got != "" {
		t.Errorf("sl short year wrong count: expected no allowlist match, got %q", got)
	}

	zhHantSpace := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "format",
		Locales: "zh-Hant-TW",
		Options: map[string]any{
			"year":    "2-digit",
			"month":   "long",
			"day":     "numeric",
			"weekday": "long",
		},
	}
	if got := classifyDocumentedDiff(zhHantSpace, okJSON("22年4月20日 星期二"), okJSON("22年4月20日星期二"), meta48); got == "" {
		t.Errorf("zh-Hant yMMMMEd space: expected allowlist match for CLDR 48")
	}
	if got := classifyDocumentedDiff(zhHantSpace, okJSON("22年4月20日 星期二"), okJSON("22年4月20日星期二"), meta49); got != "" {
		t.Errorf("zh-Hant yMMMMEd space: expected no allowlist match for CLDR 49, got %q", got)
	}
	if got := classifyDocumentedDiff(zhHantSpace, okJSON("22年4月20日 星期二"), okJSON("22年4月21日星期二"), meta48); got != "" {
		t.Errorf("zh-Hant yMMMMEd wrong day: expected no allowlist match, got %q", got)
	}

	jaPreMeiji := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "format",
		Locales: "ja-JP-u-ca-japanese",
		Options: map[string]any{
			"dateStyle": "short",
		},
		Args: []any{float64(-8640000000000000)},
	}
	if got := classifyDocumentedDiff(jaPreMeiji, okJSON("BC271822/4/20"), okJSON("大化-272460/11/20"), meta48); got == "" {
		t.Errorf("ja japanese pre-Meiji: expected allowlist match")
	}
	jaModern := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "format",
		Locales: "ja-JP-u-ca-japanese",
		Options: map[string]any{
			"dateStyle": "short",
		},
		Args: []any{float64(1700000000000)},
	}
	if got := classifyDocumentedDiff(jaModern, okJSON("R5/11/14"), okJSON("R5/11/15"), meta48); got != "" {
		t.Errorf("ja japanese modern wrong day: expected no allowlist match, got %q", got)
	}

	// 9. Tight allowlists for British metazone in en, zh-Hant short tz removal, el GyM,
	// Hebrew narrow auto next month, multi-word compact unit plurals, subnormal PluralRules
	// selectRange, currency signed-zero formatRangeToParts, and V8 string-decimal formatRange.
	enLondonGeneric := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "formatToParts",
		Locales: nil,
		Options: map[string]any{
			"timeZone":     "Europe/London",
			"timeZoneName": "longGeneric",
		},
	}
	if got := classifyDocumentedDiff(enLondonGeneric,
		okJSON([]map[string]any{{"type": "year", "value": "2024"}, {"type": "timeZoneName", "value": "British Time"}}),
		okJSON([]map[string]any{{"type": "year", "value": "2024"}, {"type": "timeZoneName", "value": "United Kingdom Time"}}),
		meta48); got == "" {
		t.Errorf("en London longGeneric: expected allowlist match for CLDR 48")
	}
	if got := classifyDocumentedDiff(enLondonGeneric,
		okJSON([]map[string]any{{"type": "year", "value": "2024"}, {"type": "timeZoneName", "value": "British Time"}}),
		okJSON([]map[string]any{{"type": "year", "value": "2024"}, {"type": "timeZoneName", "value": "United Kingdom Time"}}),
		meta49); got != "" {
		t.Errorf("en London longGeneric: expected no allowlist match for CLDR 49, got %q", got)
	}
	if got := classifyDocumentedDiff(enLondonGeneric,
		okJSON([]map[string]any{{"type": "year", "value": "2024"}, {"type": "timeZoneName", "value": "British Time"}}),
		okJSON([]map[string]any{{"type": "year", "value": "2025"}, {"type": "timeZoneName", "value": "United Kingdom Time"}}),
		meta48); got != "" {
		t.Errorf("en London longGeneric wrong year: expected no allowlist match, got %q", got)
	}

	zhHantShortTZ := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "formatToParts",
		Locales: "zh-Hant-TW",
		Options: map[string]any{
			"dateStyle": "medium",
			"timeStyle": "long",
			"timeZone":  "America/New_York",
		},
	}
	if got := classifyDocumentedDiff(zhHantShortTZ,
		okJSON([]map[string]any{{"type": "hour", "value": "6"}, {"type": "timeZoneName", "value": "GMT-5"}}),
		okJSON([]map[string]any{{"type": "hour", "value": "6"}, {"type": "timeZoneName", "value": "EST"}}),
		meta48); got == "" {
		t.Errorf("zh-Hant short tz: expected allowlist match for CLDR 48")
	}
	if got := classifyDocumentedDiff(zhHantShortTZ,
		okJSON([]map[string]any{{"type": "hour", "value": "6"}, {"type": "timeZoneName", "value": "GMT-5"}}),
		okJSON([]map[string]any{{"type": "hour", "value": "6"}, {"type": "timeZoneName", "value": "EST"}}),
		meta49); got != "" {
		t.Errorf("zh-Hant short tz: expected no allowlist match for CLDR 49, got %q", got)
	}
	if got := classifyDocumentedDiff(zhHantShortTZ,
		okJSON([]map[string]any{{"type": "hour", "value": "6"}, {"type": "timeZoneName", "value": "GMT-5"}}),
		okJSON([]map[string]any{{"type": "hour", "value": "7"}, {"type": "timeZoneName", "value": "EST"}}),
		meta48); got != "" {
		t.Errorf("zh-Hant short tz wrong hour: expected no allowlist match, got %q", got)
	}

	elGyM := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "formatToParts",
		Locales: "el-GR",
		Options: map[string]any{
			"era":   "short",
			"month": "2-digit",
			"year":  "numeric",
		},
	}
	if got := classifyDocumentedDiff(elGyM,
		okJSON([]map[string]any{{"type": "month", "value": "06"}, {"type": "literal", "value": "/"}, {"type": "year", "value": "2024"}}),
		okJSON([]map[string]any{{"type": "year", "value": "2024"}, {"type": "literal", "value": "-"}, {"type": "month", "value": "06"}}),
		meta48); got == "" {
		t.Errorf("el GyM: expected allowlist match for CLDR 48")
	}
	if got := classifyDocumentedDiff(elGyM,
		okJSON([]map[string]any{{"type": "month", "value": "06"}, {"type": "literal", "value": "/"}, {"type": "year", "value": "2024"}}),
		okJSON([]map[string]any{{"type": "year", "value": "2024"}, {"type": "literal", "value": "-"}, {"type": "month", "value": "06"}}),
		meta49); got != "" {
		t.Errorf("el GyM: expected no allowlist match for CLDR 49, got %q", got)
	}

	heNarrowMonth := diffNodeCase{
		API:     "RelativeTimeFormat",
		Method:  "formatToParts",
		Locales: "iw",
		Options: map[string]any{
			"numeric": "auto",
			"style":   "narrow",
		},
		Args: []any{1, "month"},
	}
	if got := classifyDocumentedDiff(heNarrowMonth,
		okJSON([]map[string]any{{"type": "literal", "value": "בחודש הבא"}}),
		okJSON([]map[string]any{{"type": "literal", "value": "החודש הבא"}}),
		meta48); got == "" {
		t.Errorf("he narrow next month: expected allowlist match for CLDR 48")
	}
	if got := classifyDocumentedDiff(heNarrowMonth,
		okJSON([]map[string]any{{"type": "literal", "value": "בחודש הבא"}}),
		okJSON([]map[string]any{{"type": "literal", "value": "החודש הבא"}}),
		meta49); got != "" {
		t.Errorf("he narrow next month: expected no allowlist match for CLDR 49, got %q", got)
	}
	if got := classifyDocumentedDiff(heNarrowMonth,
		okJSON([]map[string]any{{"type": "literal", "value": "בעוד חודש"}}),
		okJSON([]map[string]any{{"type": "literal", "value": "החודש הבא"}}),
		meta48); got != "" {
		t.Errorf("he narrow next month wrong text: expected no allowlist match, got %q", got)
	}

	slCompactUnit := diffNodeCase{
		API:     "NumberFormat",
		Method:  "format",
		Locales: "sl-rozaj",
		Options: map[string]any{
			"notation":    "compact",
			"style":       "unit",
			"unit":        "celsius",
			"unitDisplay": "long",
		},
	}
	if got := classifyDocumentedDiff(slCompactUnit, okJSON("9007,2 bilijoni stopinj Celzija"), okJSON("9007,2 bilijoni stopinje Celzija"), meta48); got == "" {
		t.Errorf("sl multi-word compact unit plural: expected allowlist match")
	}
	if got := classifyDocumentedDiff(slCompactUnit, okJSON("9007,2 bilijoni stopinj Celzija"), okJSON("9007,3 bilijoni stopinje Celzija"), meta48); got != "" {
		t.Errorf("sl multi-word compact unit wrong digit: expected no allowlist match, got %q", got)
	}

	v8DecimalRange := diffNodeCase{
		API:     "NumberFormat",
		Method:  "formatRangeToParts",
		Locales: "en-US",
		Options: map[string]any{
			"roundingMode": "ceil",
		},
		Args: []any{"1.00000000000000000001", 1},
	}
	if got := classifyDocumentedDiff(v8DecimalRange,
		okJSON([]map[string]any{{"source": "startRange", "type": "integer", "value": "1"}, {"source": "endRange", "type": "integer", "value": "1"}}),
		okJSON([]map[string]any{{"source": "shared", "type": "approximatelySign", "value": "~"}, {"source": "shared", "type": "integer", "value": "1"}}),
		meta48); got == "" {
		t.Errorf("v8 string-decimal formatRange collapse: expected allowlist match")
	}
	v8DecimalRangeDistinct := diffNodeCase{
		API:     "NumberFormat",
		Method:  "formatRangeToParts",
		Locales: "en-US",
		Options: map[string]any{
			"roundingMode": "ceil",
		},
		Args: []any{"1.5", 1},
	}
	if got := classifyDocumentedDiff(v8DecimalRangeDistinct,
		okJSON([]map[string]any{{"source": "startRange", "type": "integer", "value": "2"}, {"source": "endRange", "type": "integer", "value": "1"}}),
		okJSON([]map[string]any{{"source": "shared", "type": "approximatelySign", "value": "~"}, {"source": "shared", "type": "integer", "value": "2"}}),
		meta48); got != "" {
		t.Errorf("v8 string-decimal formatRange distinct floats: expected no allowlist match, got %q", got)
	}

	prSubnormal := diffNodeCase{
		API:     "PluralRules",
		Method:  "selectRange",
		Locales: "fa-IR",
		Options: map[string]any{
			"type": "cardinal",
		},
		Args: []any{0, 5e-324},
	}
	if got := classifyDocumentedDiff(prSubnormal, okJSON("one"), okJSON("other"), meta48); got == "" {
		t.Errorf("PluralRules selectRange subnormal: expected allowlist match")
	}
	prNonSubnormal := diffNodeCase{
		API:     "PluralRules",
		Method:  "selectRange",
		Locales: "fa-IR",
		Options: map[string]any{
			"type": "cardinal",
		},
		Args: []any{0, 1},
	}
	if got := classifyDocumentedDiff(prNonSubnormal, okJSON("one"), okJSON("other"), meta48); got != "" {
		t.Errorf("PluralRules selectRange 0..1: expected no allowlist match, got %q", got)
	}

	slGyM := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "formatToParts",
		Locales: "sl-rozaj",
		Options: map[string]any{
			"era":          "short",
			"month":        "numeric",
			"timeZone":     "UTC",
			"timeZoneName": "shortGeneric",
			"year":         "numeric",
		},
	}
	if got := classifyDocumentedDiff(slGyM,
		okJSON([]map[string]any{{"type": "month", "value": "5"}, {"type": "literal", "value": "/"}, {"type": "year", "value": "1970"}, {"type": "literal", "value": " "}, {"type": "era", "value": "po Kr."}}),
		okJSON([]map[string]any{{"type": "month", "value": "maj"}, {"type": "literal", "value": " "}, {"type": "year", "value": "1970"}, {"type": "literal", "value": " "}, {"type": "era", "value": "po Kr."}}),
		meta48); got == "" {
		t.Errorf("sl GyM: expected allowlist match for CLDR 48")
	}
	if got := classifyDocumentedDiff(slGyM,
		okJSON([]map[string]any{{"type": "month", "value": "5"}, {"type": "literal", "value": "/"}, {"type": "year", "value": "1970"}, {"type": "literal", "value": " "}, {"type": "era", "value": "po Kr."}}),
		okJSON([]map[string]any{{"type": "month", "value": "maj"}, {"type": "literal", "value": " "}, {"type": "year", "value": "1970"}, {"type": "literal", "value": " "}, {"type": "era", "value": "po Kr."}}),
		meta49); got != "" {
		t.Errorf("sl GyM: expected no allowlist match for CLDR 49, got %q", got)
	}
	if got := classifyDocumentedDiff(slGyM,
		okJSON([]map[string]any{{"type": "month", "value": "5"}, {"type": "literal", "value": "/"}, {"type": "year", "value": "1970"}, {"type": "literal", "value": " "}, {"type": "era", "value": "po Kr."}}),
		okJSON([]map[string]any{{"type": "month", "value": "maj"}, {"type": "literal", "value": " "}, {"type": "year", "value": "1971"}, {"type": "literal", "value": " "}, {"type": "era", "value": "po Kr."}}),
		meta48); got != "" {
		t.Errorf("sl GyM wrong year: expected no allowlist match, got %q", got)
	}

	hiComma := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "formatToParts",
		Locales: "hi-IN",
		Options: map[string]any{
			"day":   "numeric",
			"month": "long",
			"year":  "numeric",
		},
	}
	if got := classifyDocumentedDiff(hiComma,
		okJSON([]map[string]any{{"type": "day", "value": "1"}, {"type": "literal", "value": " "}, {"type": "month", "value": "मई"}, {"type": "literal", "value": ", "}, {"type": "year", "value": "2019"}}),
		okJSON([]map[string]any{{"type": "day", "value": "1"}, {"type": "literal", "value": " "}, {"type": "month", "value": "मई"}, {"type": "literal", "value": " "}, {"type": "year", "value": "2019"}}),
		meta48); got == "" {
		t.Errorf("hi yMMMMd comma: expected allowlist match for CLDR 48")
	}
	if got := classifyDocumentedDiff(hiComma,
		okJSON([]map[string]any{{"type": "day", "value": "1"}, {"type": "literal", "value": " "}, {"type": "month", "value": "मई"}, {"type": "literal", "value": ", "}, {"type": "year", "value": "2019"}}),
		okJSON([]map[string]any{{"type": "day", "value": "1"}, {"type": "literal", "value": " "}, {"type": "month", "value": "मई"}, {"type": "literal", "value": " "}, {"type": "year", "value": "2019"}}),
		meta49); got != "" {
		t.Errorf("hi yMMMMd comma: expected no allowlist match for CLDR 49, got %q", got)
	}
	if got := classifyDocumentedDiff(hiComma,
		okJSON([]map[string]any{{"type": "day", "value": "1"}, {"type": "literal", "value": " "}, {"type": "month", "value": "मई"}, {"type": "literal", "value": ", "}, {"type": "year", "value": "2019"}}),
		okJSON([]map[string]any{{"type": "day", "value": "2"}, {"type": "literal", "value": " "}, {"type": "month", "value": "मई"}, {"type": "literal", "value": " "}, {"type": "year", "value": "2019"}}),
		meta48); got != "" {
		t.Errorf("hi yMMMMd wrong day: expected no allowlist match, got %q", got)
	}

	srMdd := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "format",
		Locales: "sr-Latn-RS",
		Options: map[string]any{
			"day":   "2-digit",
			"month": "numeric",
		},
	}
	if got := classifyDocumentedDiff(srMdd, okJSON("1.1."), okJSON("01.1."), meta48); got == "" {
		t.Errorf("sr Mdd zero-pad: expected allowlist match for CLDR 48")
	}
	if got := classifyDocumentedDiff(srMdd, okJSON("1.1."), okJSON("01.1."), meta49); got != "" {
		t.Errorf("sr Mdd zero-pad: expected no allowlist match for CLDR 49, got %q", got)
	}
	if got := classifyDocumentedDiff(srMdd, okJSON("1.1."), okJSON("02.1."), meta48); got != "" {
		t.Errorf("sr Mdd wrong day: expected no allowlist match, got %q", got)
	}

	shCrossEra := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "formatRangeToParts",
		Locales: "sh",
		Options: map[string]any{
			"dateStyle": "short",
			"timeStyle": "short",
		},
		Args: []any{738218769458.0, -8640000000000000.0},
	}
	if got := classifyDocumentedDiff(shCrossEra,
		okJSON([]map[string]any{{"source": "startRange", "type": "month", "value": "5"}, {"source": "endRange", "type": "month", "value": "4"}}),
		okJSON([]map[string]any{{"source": "startRange", "type": "month", "value": "05"}, {"source": "endRange", "type": "month", "value": "04"}}),
		meta48); got == "" {
		t.Errorf("sh cross-era GyMd month zero-pad: expected allowlist match for CLDR 48")
	}
	if got := classifyDocumentedDiff(shCrossEra,
		okJSON([]map[string]any{{"source": "startRange", "type": "month", "value": "5"}, {"source": "endRange", "type": "month", "value": "4"}}),
		okJSON([]map[string]any{{"source": "startRange", "type": "month", "value": "05"}, {"source": "endRange", "type": "month", "value": "04"}}),
		meta49); got != "" {
		t.Errorf("sh cross-era GyMd month zero-pad: expected no allowlist match for CLDR 49, got %q", got)
	}
	if got := classifyDocumentedDiff(shCrossEra,
		okJSON([]map[string]any{{"source": "startRange", "type": "month", "value": "5"}, {"source": "endRange", "type": "month", "value": "4"}}),
		okJSON([]map[string]any{{"source": "startRange", "type": "month", "value": "06"}, {"source": "endRange", "type": "month", "value": "04"}}),
		meta48); got != "" {
		t.Errorf("sh cross-era GyMd wrong month: expected no allowlist match, got %q", got)
	}

	acctApprox := diffNodeCase{
		API:     "NumberFormat",
		Method:  "formatRange",
		Locales: "en-US",
		Options: map[string]any{
			"style":        "currency",
			"currency":     "USD",
			"currencySign": "accounting",
		},
	}
	if got := classifyDocumentedDiff(acctApprox, okJSON("~($1.00)"), okJSON("($1.00)"), meta49); got == "" {
		t.Errorf("accounting approximatelySign: expected allowlist match")
	}
	if got := classifyDocumentedDiff(acctApprox, okJSON("~($1.00)"), okJSON("($2.00)"), meta49); got != "" {
		t.Errorf("accounting approximatelySign wrong value: expected no allowlist match, got %q", got)
	}

	shortOffsetRange := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "formatRange",
		Locales: "en-US",
		Options: map[string]any{
			"hour":         "numeric",
			"minute":       "2-digit",
			"timeZone":     "UTC",
			"timeZoneName": "shortOffset",
		},
	}
	if got := classifyDocumentedDiff(shortOffsetRange, okJSON("10:00 AM GMT+0 – 12:00 PM GMT+0"), okJSON("10:00 AM – 12:00 PM"), meta49); got == "" {
		t.Errorf("shortOffset dropped: expected allowlist match")
	}
	if got := classifyDocumentedDiff(shortOffsetRange, okJSON("10:00 AM GMT+0 – 12:00 PM GMT+0"), okJSON("10:00 AM GMT+1 – 12:00 PM GMT+1"), meta49); got != "" {
		t.Errorf("shortOffset wrong offset: expected no allowlist match, got %q", got)
	}

	dstFallback := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "formatRange",
		Locales: "en-US",
		Options: map[string]any{
			"hour":         "numeric",
			"minute":       "2-digit",
			"timeZone":     "America/New_York",
			"timeZoneName": "short",
		},
	}
	if got := classifyDocumentedDiff(dstFallback, okJSON("1:30 AM EDT – 1:30 AM EST"), okJSON("1:30 AM EDT"), meta49); got == "" {
		t.Errorf("DST fall-back distinct zone: expected allowlist match")
	}
	if got := classifyDocumentedDiff(dstFallback, okJSON("1:30 AM EDT – 1:30 AM EST"), okJSON("2:30 AM EDT"), meta49); got != "" {
		t.Errorf("DST fall-back wrong time: expected no allowlist match, got %q", got)
	}

	flexDayPeriod := diffNodeCase{
		API:     "DateTimeFormat",
		Method:  "formatRange",
		Locales: "en-US",
		Options: map[string]any{
			"dayPeriod": "long",
			"timeZone":  "UTC",
		},
	}
	if got := classifyDocumentedDiff(flexDayPeriod, okJSON("in the afternoon – in the evening"), okJSON("in the afternoon"), meta49); got == "" {
		t.Errorf("flexible dayPeriod collapse: expected allowlist match")
	}
	if got := classifyDocumentedDiff(flexDayPeriod, okJSON("in the afternoon – in the evening"), okJSON("in the morning"), meta49); got != "" {
		t.Errorf("flexible dayPeriod wrong period: expected no allowlist match, got %q", got)
	}

	compactRange := diffNodeCase{
		API:     "NumberFormat",
		Method:  "formatRange",
		Locales: "en-US",
		Options: map[string]any{
			"notation":       "compact",
			"compactDisplay": "long",
		},
	}
	if got := classifyDocumentedDiff(compactRange, okJSON("3 thousand – 5 thousand"), okJSON("3–5 thousand"), meta49); got == "" {
		t.Errorf("compact range collapse: expected allowlist match")
	}
	if got := classifyDocumentedDiff(compactRange, okJSON("3 thousand – 6 thousand"), okJSON("3–5 thousand"), meta49); got != "" {
		t.Errorf("compact range wrong digit: expected no allowlist match, got %q", got)
	}

	bidiSignRange := diffNodeCase{
		API:     "NumberFormat",
		Method:  "formatRange",
		Locales: "he-IL",
		Options: map[string]any{
			"style": "decimal",
		},
	}
	if got := classifyDocumentedDiff(bidiSignRange, okJSON("\u200e-10 – \u200e-5"), okJSON("\u200e-10–5"), meta49); got == "" {
		t.Errorf("bidi sign range collapse: expected allowlist match")
	}
	if got := classifyDocumentedDiff(bidiSignRange, okJSON("\u200e-10 – \u200e-5"), okJSON("\u200e-10–6"), meta49); got != "" {
		t.Errorf("bidi sign range wrong digit: expected no allowlist match, got %q", got)
	}
	if got := classifyDocumentedDiff(bidiSignRange, okJSON("-10 – -5"), okJSON("-10–5"), meta49); got != "" {
		t.Errorf("non-bidi sign range collapse: expected no allowlist match, got %q", got)
	}

	bidiSignRangeParts := diffNodeCase{
		API:     "NumberFormat",
		Method:  "formatRangeToParts",
		Locales: "he-IL",
		Options: map[string]any{
			"style": "decimal",
		},
	}
	ekumaBidiParts := []map[string]any{
		{"source": "startRange", "type": "literal", "value": "\u200e"},
		{"source": "startRange", "type": "minusSign", "value": "-"},
		{"source": "startRange", "type": "integer", "value": "10"},
		{"source": "shared", "type": "literal", "value": " – "},
		{"source": "endRange", "type": "literal", "value": "\u200e"},
		{"source": "endRange", "type": "minusSign", "value": "-"},
		{"source": "endRange", "type": "integer", "value": "5"},
	}
	nodeBidiParts := []map[string]any{
		{"source": "shared", "type": "literal", "value": "\u200e"},
		{"source": "shared", "type": "minusSign", "value": "-"},
		{"source": "startRange", "type": "integer", "value": "10"},
		{"source": "shared", "type": "literal", "value": "–"},
		{"source": "endRange", "type": "integer", "value": "5"},
	}
	nodeBidiPartsWrongDigit := []map[string]any{
		{"source": "shared", "type": "literal", "value": "\u200e"},
		{"source": "shared", "type": "minusSign", "value": "-"},
		{"source": "startRange", "type": "integer", "value": "10"},
		{"source": "shared", "type": "literal", "value": "–"},
		{"source": "endRange", "type": "integer", "value": "6"},
	}
	if got := classifyDocumentedDiff(bidiSignRangeParts, okJSON(ekumaBidiParts), okJSON(nodeBidiParts), meta49); got == "" {
		t.Errorf("bidi sign range parts collapse: expected allowlist match")
	}
	if got := classifyDocumentedDiff(bidiSignRangeParts, okJSON(ekumaBidiParts), okJSON(nodeBidiPartsWrongDigit), meta49); got != "" {
		t.Errorf("bidi sign range parts wrong digit: expected no allowlist match, got %q", got)
	}

	errType := diffNodeResult{
		OK:        false,
		ErrorName: "TypeError",
	}
	errRange := diffNodeResult{
		OK:        false,
		ErrorName: "RangeError",
	}
	prBigInt := diffNodeCase{
		API:     "PluralRules",
		Method:  "select",
		Locales: "en-US",
		Args:    []any{jsBigInt("1")},
	}
	if got := classifyDocumentedDiff(prBigInt, okJSON("one"), errType, meta48); got == "" {
		t.Errorf("PluralRules select BigInt TypeError: expected allowlist match")
	}
	prNonBigInt := diffNodeCase{
		API:     "PluralRules",
		Method:  "select",
		Locales: "en-US",
		Args:    []any{1},
	}
	if got := classifyDocumentedDiff(prNonBigInt, okJSON("one"), errType, meta48); got != "" {
		t.Errorf("PluralRules select non-BigInt TypeError: expected no allowlist match, got %q", got)
	}

	metaNoNotation := nodeVersionMeta{
		Node:                  "v24.22.3",
		ICU:                   "78.3",
		CLDR:                  "48.0",
		PluralRulesNoNotation: true,
	}
	prBogusNotation := diffNodeCase{
		API:     "PluralRules",
		Method:  "resolvedOptions",
		Locales: "sv-SE",
		Options: map[string]any{
			"notation": "bogus",
		},
	}
	if got := classifyDocumentedDiff(prBogusNotation, errRange, okJSON(map[string]any{"locale": "sv"}), metaNoNotation); got == "" {
		t.Errorf("PluralRules bogus notation without notation support: expected allowlist match")
	}
	if got := classifyDocumentedDiff(prBogusNotation, errRange, okJSON(map[string]any{"locale": "sv"}), meta48); got != "" {
		t.Errorf("PluralRules bogus notation with notation support: expected no allowlist match, got %q", got)
	}

	prCompactResolved := diffNodeCase{
		API:     "PluralRules",
		Method:  "resolvedOptions",
		Locales: "es-ES",
		Options: map[string]any{
			"notation": "compact",
		},
	}
	ekumaCompact := okJSON(map[string]any{
		"compactDisplay":           "short",
		"locale":                   "es-ES",
		"maximumFractionDigits":    0,
		"maximumSignificantDigits": 2,
		"minimumFractionDigits":    0,
		"minimumIntegerDigits":     1,
		"minimumSignificantDigits": 1,
		"notation":                 "compact",
		"roundingPriority":         "morePrecision",
		"type":                     "cardinal",
	})
	nodeCompactNoNotation := okJSON(map[string]any{
		"locale":                "es",
		"maximumFractionDigits": 3,
		"minimumFractionDigits": 0,
		"minimumIntegerDigits":  1,
		"roundingPriority":      "auto",
		"type":                  "cardinal",
	})
	nodeCompactWrongType := okJSON(map[string]any{
		"locale":                "es",
		"maximumFractionDigits": 3,
		"minimumFractionDigits": 0,
		"minimumIntegerDigits":  1,
		"roundingPriority":      "auto",
		"type":                  "ordinal",
	})
	if got := classifyDocumentedDiff(prCompactResolved, ekumaCompact, nodeCompactNoNotation, metaNoNotation); got == "" {
		t.Errorf("PluralRules compact resolvedOptions without notation support: expected allowlist match")
	}
	if got := classifyDocumentedDiff(prCompactResolved, ekumaCompact, nodeCompactNoNotation, meta48); got != "" {
		t.Errorf("PluralRules compact resolvedOptions with notation support: expected no allowlist match, got %q", got)
	}
	if got := classifyDocumentedDiff(prCompactResolved, ekumaCompact, nodeCompactWrongType, metaNoNotation); got != "" {
		t.Errorf("PluralRules compact resolvedOptions wrong type: expected no allowlist match, got %q", got)
	}
}

func icuAccountingApproximatelySignDropped(method string, ekumaRes, nodeRes diffNodeResult) bool {
	switch method {
	case "formatRange":
		var es, ns string
		if json.Unmarshal(ekumaRes.Value, &es) != nil || json.Unmarshal(nodeRes.Value, &ns) != nil {
			return false
		}
		return strings.HasPrefix(es, "~") && es[1:] == ns
	case "formatRangeToParts":
		var ep, np []map[string]any
		if json.Unmarshal(ekumaRes.Value, &ep) != nil || json.Unmarshal(nodeRes.Value, &np) != nil {
			return false
		}
		if len(ep) != len(np)+1 || ep[0]["type"] != "approximatelySign" {
			return false
		}
		return reflect.DeepEqual(ep[1:], np)
	}
	return false
}

func icuFormatRangeDropsOffsetZone(method string, ekumaRes, nodeRes diffNodeResult) bool {
	switch method {
	case "formatRange":
		var es, ns string
		if json.Unmarshal(ekumaRes.Value, &es) != nil || json.Unmarshal(nodeRes.Value, &ns) != nil {
			return false
		}
		return strings.Contains(es, "GMT") && !strings.Contains(ns, "GMT")
	case "formatRangeToParts":
		var ep, np []map[string]any
		if json.Unmarshal(ekumaRes.Value, &ep) != nil || json.Unmarshal(nodeRes.Value, &np) != nil {
			return false
		}
		hasTZ := func(parts []map[string]any) bool {
			for _, p := range parts {
				if p["type"] == "timeZoneName" {
					return true
				}
			}
			return false
		}
		return hasTZ(ep) && !hasTZ(np)
	}
	return false
}

func icuFormatRangeCollapsesDistinctZone(method string, ekumaRes, nodeRes diffNodeResult) bool {
	return icuFormatRangeCollapsedToFirstEndpoint(method, ekumaRes, nodeRes)
}

func icuFormatRangeCollapsesFlexibleDayPeriod(method string, ekumaRes, nodeRes diffNodeResult) bool {
	return icuFormatRangeCollapsedToFirstEndpoint(method, ekumaRes, nodeRes)
}

func icuFormatRangeCollapsedToFirstEndpoint(method string, ekumaRes, nodeRes diffNodeResult) bool {
	switch method {
	case "formatRange":
		var es, ns string
		if json.Unmarshal(ekumaRes.Value, &es) != nil || json.Unmarshal(nodeRes.Value, &ns) != nil {
			return false
		}
		if ns == "" || !strings.HasPrefix(es, ns) || len(es) <= len(ns) {
			return false
		}
		rest := es[len(ns):]
		return strings.Contains(rest, "–") || strings.Contains(rest, "-") || strings.Contains(rest, "～")
	case "formatRangeToParts":
		var ep, np []map[string]any
		if json.Unmarshal(ekumaRes.Value, &ep) != nil || json.Unmarshal(nodeRes.Value, &np) != nil {
			return false
		}
		if len(np) == 0 || len(ep) <= len(np) {
			return false
		}
		for _, p := range np {
			if p["source"] != "shared" {
				return false
			}
		}
		hasStart, hasEnd := false, false
		for _, p := range ep {
			if p["source"] == "startRange" {
				hasStart = true
			}
			if p["source"] == "endRange" {
				hasEnd = true
			}
		}
		return hasStart && hasEnd
	}
	return false
}

func icuNumberRangeCollapseDiff(method string, opts map[string]any, ekumaRes, nodeRes diffNodeResult) bool {
	isBidiCtrl := func(r rune) bool {
		return unicode.Is(unicode.Bidi_Control, r)
	}
	hasBidiCtrl := func(s string) bool {
		for _, r := range s {
			if isBidiCtrl(r) {
				return true
			}
		}
		return false
	}
	nonBidiRunes := func(s string) int {
		n := 0
		for _, r := range s {
			if !isBidiCtrl(r) {
				n++
			}
		}
		return n
	}
	hasDigit := func(s string) bool {
		for _, r := range s {
			if unicode.IsDigit(r) {
				return true
			}
		}
		return false
	}
	allowedAffix := func(affix string) bool {
		if affix == "" || hasDigit(affix) {
			return false
		}
		if opts["notation"] == "compact" && nonBidiRunes(affix) > 1 {
			return true
		}
		return hasBidiCtrl(affix) && nonBidiRunes(affix) == 1
	}

	switch method {
	case "formatRange":
		var es, ns string
		if json.Unmarshal(ekumaRes.Value, &es) != nil || json.Unmarshal(nodeRes.Value, &ns) != nil {
			return false
		}
		if es == ns {
			return false
		}
		er, nr := []rune(es), []rune(ns)
		lcp := 0
		for lcp < len(er) && lcp < len(nr) && er[lcp] == nr[lcp] {
			lcp++
		}
		lcs := 0
		for lcp+lcs < len(er) && lcp+lcs < len(nr) && er[len(er)-1-lcs] == nr[len(nr)-1-lcs] {
			lcs++
		}
		ePre := string(er[:lcp])
		eMid := string(er[lcp : len(er)-lcs])
		eSuf := string(er[len(er)-lcs:])
		nMid := string(nr[lcp : len(nr)-lcs])
		if nMid == "" {
			if !allowedAffix(eMid) {
				return false
			}
			return strings.Contains(ePre, eMid) || strings.Contains(eSuf, eMid)
		}
		if hasDigit(nMid) {
			return false
		}
		before, after, ok := strings.Cut(eMid, nMid)
		if !ok {
			return false
		}
		suf := strings.TrimSuffix(before, " ")
		pre := strings.TrimPrefix(after, " ")
		if pre == "" && suf == "" {
			return false
		}
		if pre != "" && !strings.Contains(ePre, pre) {
			return false
		}
		if suf != "" && !strings.Contains(eSuf, suf) {
			return false
		}
		return allowedAffix(pre + suf)

	case "formatRangeToParts":
		type part struct {
			Type   string `json:"type"`
			Value  string `json:"value"`
			Source string `json:"source"`
		}
		var ep, np []part
		if json.Unmarshal(ekumaRes.Value, &ep) != nil || json.Unmarshal(nodeRes.Value, &np) != nil {
			return false
		}
		splitRange := func(ps []part) (pre, start, end, suf []part, sep string, ok bool) {
			i := 0
			for i < len(ps) && ps[i].Source == "shared" {
				i++
			}
			pre = ps[:i]
			startBegin := i
			for i < len(ps) && ps[i].Source == "startRange" {
				i++
			}
			start = ps[startBegin:i]
			if len(start) == 0 || i >= len(ps) || ps[i].Source != "shared" || ps[i].Type != "literal" {
				return nil, nil, nil, nil, "", false
			}
			sep = ps[i].Value
			i++
			endBegin := i
			for i < len(ps) && ps[i].Source == "endRange" {
				i++
			}
			end = ps[endBegin:i]
			if len(end) == 0 {
				return nil, nil, nil, nil, "", false
			}
			for j := i; j < len(ps); j++ {
				if ps[j].Source != "shared" {
					return nil, nil, nil, nil, "", false
				}
			}
			suf = ps[i:]
			return pre, start, end, suf, sep, true
		}
		ePre, eStart, eEnd, eSuf, eSep, eOK := splitRange(ep)
		nPre, nStart, nEnd, nSuf, nSep, nOK := splitRange(np)
		if !eOK || !nOK {
			return false
		}
		if eSep != nSep && eSep != " "+nSep+" " && eSep != " "+nSep && eSep != nSep+" " {
			return false
		}
		sameTypeVal := func(a, b []part) bool {
			if len(a) != len(b) {
				return false
			}
			for i := range a {
				if a[i].Type != b[i].Type || a[i].Value != b[i].Value {
					return false
				}
			}
			return true
		}
		mergeSharedLiterals := func(ps []part) []part {
			var out []part
			for _, p := range ps {
				if p.Value == "" {
					continue
				}
				if n := len(out); n > 0 && p.Type == "literal" && out[n-1].Type == "literal" {
					out[n-1].Value += p.Value
					continue
				}
				out = append(out, part{
					Type:   p.Type,
					Value:  p.Value,
					Source: "shared",
				})
			}
			return out
		}
		if len(eStart) < len(nStart) || len(eEnd) < len(nEnd) {
			return false
		}
		// Locate nStart inside eStart to extract repeated prefix P and suffix S.
		matched := false
		var collapsedPre, collapsedSuf []part
		for pLen := 0; pLen <= len(eStart)-len(nStart); pLen++ {
			sLen := len(eStart) - len(nStart) - pLen
			if pLen == 0 && sLen == 0 {
				continue
			}
			if !sameTypeVal(eStart[pLen:pLen+len(nStart)], nStart) {
				continue
			}
			if len(eEnd) != pLen+len(nEnd)+sLen {
				continue
			}
			if !sameTypeVal(eEnd[pLen:pLen+len(nEnd)], nEnd) {
				continue
			}
			pParts := eStart[:pLen]
			sParts := eStart[len(eStart)-sLen:]
			if !sameTypeVal(pParts, eEnd[:pLen]) || !sameTypeVal(sParts, eEnd[len(eEnd)-sLen:]) {
				continue
			}
			wantNPre := mergeSharedLiterals(append(slices.Clone(ePre), pParts...))
			wantNSuf := mergeSharedLiterals(append(slices.Clone(sParts), eSuf...))
			if !sameTypeVal(wantNPre, mergeSharedLiterals(nPre)) || !sameTypeVal(wantNSuf, mergeSharedLiterals(nSuf)) {
				continue
			}
			collapsedPre = pParts
			collapsedSuf = sParts
			matched = true
			break
		}
		if !matched {
			return false
		}
		var b strings.Builder
		hasCompactPart := false
		for _, ps := range [][]part{collapsedPre, collapsedSuf} {
			for _, p := range ps {
				b.WriteString(p.Value)
				if p.Type == "compact" {
					hasCompactPart = true
				}
			}
		}
		affix := b.String()
		if opts["notation"] == "compact" && hasCompactPart && nonBidiRunes(affix) > 1 {
			return true
		}
		return hasBidiCtrl(affix) && nonBidiRunes(affix) == 1
	}
	return false
}
