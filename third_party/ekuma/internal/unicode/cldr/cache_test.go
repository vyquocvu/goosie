// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package cldr_test

import (
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/unicode/cldr"
)

func lookupCloned(m cldr.Map, key string) (string, bool) {
	v, ok := m.Lookup(key)
	return strings.Clone(v), ok
}

func TestBlockCacheConcurrent(t *testing.T) {
	keys := []string{"fr", "ja", "de", "es", "zh", "ko", "ar", "ru", "hi", "pt", "it", "sv"}
	want := make([]string, len(keys))
	for i, k := range keys {
		v, ok := lookupCloned(cldr.GregorianData, k)
		if !ok {
			t.Fatalf("GregorianData missing key %q", k)
		}
		want[i] = v
	}

	cldr.ClearBlockMRU()
	runtime.GC()
	runtime.GC()

	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 32 {
				idx := (id + i) % len(keys)
				got, ok := cldr.GregorianData.Lookup(keys[idx])
				if !ok || got != want[idx] {
					t.Errorf("GregorianData.Lookup(%q) = (%q, %v), want (%q, true)", keys[idx], got, ok, want[idx])
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestBlockCacheGCReclaim(t *testing.T) {
	const key = "ja"
	want, ok := lookupCloned(cldr.GregorianData, key)
	if !ok {
		t.Fatalf("GregorianData missing key %q", key)
	}
	if !cldr.BlockCached(cldr.GregorianData, key) {
		t.Errorf("block for %q not cached after lookup", key)
	}

	// While pinned in the MRU ring, GC must not reclaim the block.
	runtime.GC()
	runtime.GC()
	if !cldr.BlockCached(cldr.GregorianData, key) {
		t.Errorf("block for %q reclaimed while pinned in MRU", key)
	}

	cldr.ClearBlockMRU()
	runtime.GC()
	runtime.GC()
	if cldr.BlockCached(cldr.GregorianData, key) {
		t.Errorf("block for %q still cached after clearing MRU and running GC", key)
	}

	got, ok := lookupCloned(cldr.GregorianData, key)
	if !ok || got != want {
		t.Errorf("GregorianData.Lookup(%q) after reclaim = (%q, %v), want (%q, true)", key, got, ok, want)
	}
	if !cldr.BlockCached(cldr.GregorianData, key) {
		t.Errorf("block for %q not re-cached after re-inflation", key)
	}
}

func TestFieldDoesNotPinInflatedBlocks(t *testing.T) {
	tables := []cldr.Map{
		cldr.TimeZoneNames,
		cldr.LocaleDisplayNames,
		cldr.TerritoryNames,
		cldr.GregorianData,
	}

	var retained []string
	var retainedBytes int
	runPass := func() uint64 {
		for _, m := range tables {
			for i := range m.Len() {
				rec := m.Value(i)
				var firstKey string
				for k, fv := range cldr.RecordFields(rec) {
					if !fv.Blocked && fv.Value != "" {
						firstKey = k
						retained = append(retained, k, fv.Value)
						retainedBytes += len(k) + len(fv.Value)
						break
					}
				}
				if firstKey != "" {
					if v, st := cldr.Field(rec, firstKey); st == cldr.FieldPresent && v != "" {
						retained = append(retained, v)
						retainedBytes += len(v)
					}
				}
			}
		}
		cldr.ClearBlockMRU()
		runtime.GC()
		runtime.GC()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return ms.Alloc
	}

	// Warm up on pass 0, then verify subsequent passes do not pin re-inflated blocks.
	baseAlloc := runPass()
	baseBytes := retainedBytes

	var finalAlloc uint64
	for range 4 {
		finalAlloc = runPass()
	}

	// Keep retained live until after the final MemStats read.
	runtime.KeepAlive(retained)

	// Without cloning, each pass pins ~10+ MiB of re-inflated CLDR blocks across >64 blocks.
	// With cloning, heap growth is bounded by the cloned short strings plus small slice overhead.
	const maxOverhead = 4 << 20
	addedBytes := uint64(retainedBytes - baseBytes)
	if finalAlloc > baseAlloc && finalAlloc-baseAlloc > addedBytes+maxOverhead {
		t.Errorf("heap Alloc grew from %d to %d (+%d bytes) while retaining only +%d bytes of short fields",
			baseAlloc, finalAlloc, finalAlloc-baseAlloc, addedBytes)
	}
}
