// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package collate_test

import (
	"runtime"
	"sync"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/intl/collate"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func compareOnce(tag, a, b string) int {
	c := collate.New(locale.CLDR(tag), "standard", collate.Options{
		Strength: 3,
	})
	return c.Compare(nil, wtf8.String(a), wtf8.String(b))
}

func TestTailoringCacheConcurrent(t *testing.T) {
	cases := []struct {
		tag string
		a   string
		b   string
	}{
		{
			tag: "sv",
			a:   "z",
			b:   "ä",
		},
		{
			tag: "de",
			a:   "a",
			b:   "ä",
		},
		{
			tag: "ja",
			a:   "あ",
			b:   "い",
		},
		{
			tag: "es",
			a:   "n",
			b:   "ñ",
		},
		{
			tag: "pl",
			a:   "a",
			b:   "ą",
		},
		{
			tag: "tr",
			a:   "c",
			b:   "ç",
		},
		{
			tag: "da",
			a:   "z",
			b:   "æ",
		},
		{
			tag: "fr",
			a:   "cote",
			b:   "côte",
		},
		{
			tag: "ko",
			a:   "가",
			b:   "나",
		},
		{
			tag: "cs",
			a:   "h",
			b:   "ch",
		},
	}

	want := make([]int, len(cases))
	for i, tc := range cases {
		want[i] = compareOnce(tc.tag, tc.a, tc.b)
	}

	collate.ClearTailoringMRU()
	runtime.GC()
	runtime.GC()

	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 20 {
				idx := (id + i) % len(cases)
				tc := cases[idx]
				got := compareOnce(tc.tag, tc.a, tc.b)
				if got != want[idx] {
					t.Errorf("Compare(%q, %q, %q) = %d, want %d", tc.tag, tc.a, tc.b, got, want[idx])
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestTailoringCacheGCReclaim(t *testing.T) {
	const key = "sv/standard"
	want := compareOnce("sv", "z", "ä")

	if !collate.TailoringCached(key) {
		t.Errorf("tailoring %q not cached after Collator construction", key)
	}

	// While pinned in the MRU ring, GC must not reclaim the tailoring.
	runtime.GC()
	runtime.GC()
	if !collate.TailoringCached(key) {
		t.Errorf("tailoring %q reclaimed while pinned in MRU", key)
	}

	collate.ClearTailoringMRU()
	runtime.GC()
	runtime.GC()
	if collate.TailoringCached(key) {
		t.Errorf("tailoring %q still cached after clearing MRU and running GC", key)
	}

	got := compareOnce("sv", "z", "ä")
	if got != want {
		t.Errorf("Compare(sv, z, ä) after reclaim = %d, want %d", got, want)
	}
	if !collate.TailoringCached(key) {
		t.Errorf("tailoring %q not re-cached after re-inflation", key)
	}
}
