// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package date

import (
	"strconv"
	"sync"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/intl/locale"
)

func TestGeneratorCacheKeyNormalization(t *testing.T) {
	base := generatorFor(parseLocale("en-US"), "gregory")

	// Irrelevant Unicode keywords, private-use extensions, invalid hc, and rg/sd mapping to the
	// same effective region must share the cached generator.
	for _, tag := range []string{
		"en-US-u-fw-mon-kf-upper-x-private",
		"en-US-u-rg-usca",
		"en-US-u-hc-invalid",
	} {
		if got := generatorFor(parseLocale(tag), "gregory"); got != base {
			t.Errorf("generatorFor(%q, gregory) did not share cache entry with en-US", tag)
		}
	}

	// Effective region, valid hc, nu, and calendar differences must use distinct cache entries.
	for _, tc := range []struct {
		tag string
		cal string
	}{
		{tag: "en-US-u-rg-gbzzzz", cal: "gregory"},
		{tag: "en-US-u-hc-h23", cal: "gregory"},
		{tag: "en-US-u-nu-arab", cal: "gregory"},
		{tag: "en-US", cal: "japanese"},
	} {
		if got := generatorFor(parseLocale(tc.tag), tc.cal); got == base {
			t.Errorf("generatorFor(%q, %q) unexpectedly shared cache entry with en-US/gregory", tc.tag, tc.cal)
		}
	}
}

func TestGeneratorForConcurrency(t *testing.T) {
	generators.Clear()

	tag := parseLocale("fr-FR")
	const workers = 4
	results := make([]*generator, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			results[i] = generatorFor(tag, "gregory")
		})
	}
	wg.Wait()
	for i := 1; i < workers; i++ {
		if results[i] != results[0] {
			t.Fatalf("concurrent generatorFor returned distinct pointers")
		}
	}
}

func TestAllowedHoursUndLanguage(t *testing.T) {
	// "und-IN" maximizes to "hi-IN", so allowedHours should resolve the same
	// language-region entry as "hi-IN".
	wantAllowed, wantPref := allowedHours(parseLocale("hi-IN"))
	gotAllowed, gotPref := allowedHours(parseLocale("und-IN"))
	if gotPref != wantPref || len(gotAllowed) != len(wantAllowed) {
		t.Fatalf("allowedHours(und-IN) = (%v, %q), want (%v, %q)", gotAllowed, gotPref, wantAllowed, wantPref)
	}
	for i := range wantAllowed {
		if gotAllowed[i] != wantAllowed[i] {
			t.Errorf("allowedHours(und-IN)[%d] = %q, want %q", i, gotAllowed[i], wantAllowed[i])
		}
	}
}

func BenchmarkNewGenerator(b *testing.B) {
	t := parseLocale("en-US")
	b.ReportAllocs()
	for b.Loop() {
		_ = newGenerator(t, "gregory")
	}
}

func BenchmarkGeneratorForIrrelevantExtensions(b *testing.B) {
	base := parseLocale("en-US")
	tags := make([]locale.Tag, 16)
	for i := range tags {
		tags[i] = parseLocale("en-US-u-fw-mon-x-v" + strconv.Itoa(i))
	}
	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		generators.Clear()
		_ = generatorFor(base, "gregory")
		b.StartTimer()
		for _, t := range tags {
			_ = generatorFor(t, "gregory")
		}
	}
}
