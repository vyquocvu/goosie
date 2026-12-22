// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package intl_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/hajimehoshi/ekuma"
	_ "github.com/hajimehoshi/ekuma/intl"
)

func runBenchScript(ctx context.Context, vm *ekuma.VM, name, src string) (ekuma.Value, error) {
	s, err := vm.ParseScript(ctx, name, src)
	if err != nil {
		return ekuma.Undefined(), err
	}
	return s.Evaluate(ctx)
}

func BenchmarkIntlSupportedCollations(b *testing.B) {
	var vm ekuma.VM
	s, err := vm.ParseScript(b.Context(), "bench", `Intl.supportedValuesOf("collation")`)
	if err != nil {
		b.Fatal(err)
	}
	ctx := b.Context()
	if _, err := s.Evaluate(ctx); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := s.Evaluate(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkIntlParts measures formatting one value or range as part records.
func BenchmarkIntlParts(b *testing.B) {
	for _, c := range []struct {
		name  string
		setup string
		expr  string
	}{
		{
			name:  "Number",
			setup: `const f = new Intl.NumberFormat("en-US");`,
			expr:  `f.formatToParts(1234567.89)`,
		},
		{
			name:  "NumberRange",
			setup: `const f = new Intl.NumberFormat("en-US");`,
			expr:  `f.formatRangeToParts(1234.5, 6789.5)`,
		},
		{
			name:  "RelativeTime",
			setup: `const f = new Intl.RelativeTimeFormat("en-US");`,
			expr:  `f.formatToParts(1234, "day")`,
		},
	} {
		b.Run(c.name, func(b *testing.B) {
			var vm ekuma.VM
			src := c.setup + ` let last; function run(n) { for (let i = 0; i < n; i++) last = ` + c.expr + `; }`
			if _, err := runBenchScript(b.Context(), &vm, "setup", src); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runBenchScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// BenchmarkIntlSegmentRecords measures creating segment data or resolved options.
func BenchmarkIntlSegmentRecords(b *testing.B) {
	for _, c := range []struct {
		name  string
		setup string
		expr  string
	}{
		{
			name:  "Grapheme",
			setup: `const s = new Intl.Segmenter("en", {granularity:"grapheme"}).segment("Hello world");`,
			expr:  `s.containing(1)`,
		},
		{
			name:  "Word",
			setup: `const s = new Intl.Segmenter("en", {granularity:"word"}).segment("Hello world");`,
			expr:  `s.containing(1)`,
		},
		{
			name:  "Options",
			setup: `const s = new Intl.Segmenter("en");`,
			expr:  `s.resolvedOptions()`,
		},
	} {
		b.Run(c.name, func(b *testing.B) {
			var vm ekuma.VM
			src := c.setup + ` let last; function run(n) { for (let i = 0; i < n; i++) last = ` + c.expr + `; }`
			if _, err := runBenchScript(b.Context(), &vm, "setup", src); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runBenchScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// BenchmarkIntlResolvedOptions measures creating Intl resolved-options records.
func BenchmarkIntlResolvedOptions(b *testing.B) {
	for _, c := range []struct {
		name  string
		setup string
		expr  string
	}{
		{
			name:  "List",
			setup: `const f = new Intl.ListFormat("en");`,
			expr:  `f.resolvedOptions()`,
		},
		{
			name:  "DisplayLanguage",
			setup: `const f = new Intl.DisplayNames("en", {type:"language"});`,
			expr:  `f.resolvedOptions()`,
		},
		{
			name:  "DisplayRegion",
			setup: `const f = new Intl.DisplayNames("en", {type:"region"});`,
			expr:  `f.resolvedOptions()`,
		},
		{
			name:  "Duration",
			setup: `const f = new Intl.DurationFormat("en");`,
			expr:  `f.resolvedOptions()`,
		},
	} {
		b.Run(c.name, func(b *testing.B) {
			var vm ekuma.VM
			src := c.setup + ` let last; function run(n) { for (let i = 0; i < n; i++) last = ` + c.expr + `; }`
			if _, err := runBenchScript(b.Context(), &vm, "setup", src); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runBenchScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

func BenchmarkSegmenterASCII(b *testing.B) {
	// ~4.1 KB pure-ASCII input (92 * 45 = 4140 bytes).
	const sentence = "The quick brown fox jumps over the lazy dog. "
	cases := []struct {
		name  string
		setup string
		expr  string
	}{
		{
			name: "SegmentOnly",
			setup: fmt.Sprintf(`
				const seg = new Intl.Segmenter("en", { granularity: "word" });
				const txt = %q.repeat(92);
				txt.length;
			`, sentence),
			expr: `seg.segment(txt)`,
		},
		{
			name: "SegmentAndContaining",
			setup: fmt.Sprintf(`
				const seg = new Intl.Segmenter("en", { granularity: "word" });
				const txt = %q.repeat(92);
				txt.length;
			`, sentence),
			expr: `seg.segment(txt).containing(2048)`,
		},
		{
			name: "ContainingPrebuilt",
			setup: fmt.Sprintf(`
				const seg = new Intl.Segmenter("en", { granularity: "word" });
				const txt = %q.repeat(92);
				const segs = seg.segment(txt);
			`, sentence),
			expr: `segs.containing(i % 4140)`,
		},
		{
			name: "IterateWord",
			setup: fmt.Sprintf(`
				const seg = new Intl.Segmenter("en", { granularity: "word" });
				const txt = %q.repeat(92);
				txt.length;
			`, sentence),
			expr: `(() => { let c = 0; for (const s of seg.segment(txt)) c += s.index; return c; })()`,
		},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			var vm ekuma.VM
			src := tc.setup + ` let last; function run(n) { for (let i = 0; i < n; i++) last = ` + tc.expr + `; }`
			if _, err := runBenchScript(b.Context(), &vm, "setup.js", src); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := runBenchScript(b.Context(), &vm, "run.js", fmt.Sprintf("run(%d)", b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}
