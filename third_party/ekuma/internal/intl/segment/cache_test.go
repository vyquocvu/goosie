// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package segment_test

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"runtime"
	"slices"
	"sync"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/intl/segment"
	"github.com/hajimehoshi/ekuma/internal/xerrors"
)

func wordOffsets(s string) []int32 {
	var out []int32
	for _, b := range segment.Boundaries(nil, segment.Word, []rune(s), "") {
		out = append(out, b.Index())
	}
	return out
}

func TestDictionaryCacheConcurrent(t *testing.T) {
	samples := []string{
		"ภาษาไทยทดสอบการตัดคำ",
		"日本語の形態素解析テスト",
		"ភាសាខ្មែរសម្រាប់ការសាកល្បង",
		"မြန်မာဘာသာစကားစမ်းသပ်ခြင်း",
	}
	want := make([][]int32, len(samples))
	for i, s := range samples {
		want[i] = wordOffsets(s)
	}

	segment.ClearTrieMRU()
	runtime.GC()
	runtime.GC()

	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 16 {
				idx := (id + i) % len(samples)
				got := wordOffsets(samples[idx])
				if !slices.Equal(got, want[idx]) {
					t.Errorf("Words(%q) = %v, want %v", samples[idx], got, want[idx])
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestDictionaryCacheGCReclaim(t *testing.T) {
	const sample = "ภาษาไทยทดสอบการตัดคำ"
	want := wordOffsets(sample)

	if !segment.TrieCached("thai") {
		t.Error("thai trie not cached after segmentation")
	}

	// While pinned in the MRU ring, GC must not reclaim the trie.
	runtime.GC()
	runtime.GC()
	if !segment.TrieCached("thai") {
		t.Error("thai trie reclaimed while pinned in MRU")
	}

	segment.ClearTrieMRU()
	runtime.GC()
	runtime.GC()
	if segment.TrieCached("thai") {
		t.Error("thai trie still cached after clearing MRU and running GC")
	}

	got := wordOffsets(sample)
	if !slices.Equal(got, want) {
		t.Errorf("Words(%q) after reclaim = %v, want %v", sample, got, want)
	}
	if !segment.TrieCached("thai") {
		t.Error("thai trie not re-cached after re-inflation")
	}
}

func TestDictionaryMRUPromotion(t *testing.T) {
	const (
		thai  = "ภาษาไทยทดสอบการตัดคำ"
		cj    = "日本語の形態素解析テスト"
		khmer = "ភាសាខ្មែរសម្រាប់ការសាកល្បង"
	)
	segment.ClearTrieMRU()
	runtime.GC()
	runtime.GC()

	// Load thai (slot 0), then cj (cj -> slot 0, thai -> slot 1).
	wordOffsets(thai)
	wordOffsets(cj)
	// Re-access thai to promote it from the warm slot (slot 1) to the hot slot (slot 0).
	wordOffsets(thai)
	// Load khmer: evicts cj (slot 1), keeping khmer (slot 0) and thai (slot 1).
	wordOffsets(khmer)

	runtime.GC()
	runtime.GC()
	if !segment.TrieCached("thai") {
		t.Error("promoted thai trie was evicted instead of unpromoted cj trie")
	}
	if !segment.TrieCached("khmer") {
		t.Error("most recently used khmer trie was not pinned")
	}
}

func TestLoadTrieMalformedPanicsInternalError(t *testing.T) {
	compress := func(raw []byte) string {
		var buf bytes.Buffer
		w, err := flate.NewWriter(&buf, flate.DefaultCompression)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(raw); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}

	// Single node claiming 5 children (exceeds n=1).
	badOffsets := make([]byte, 5)
	binary.LittleEndian.PutUint16(badOffsets[3:5], 5)

	for _, tc := range []struct {
		name string
		data string
	}{
		{
			name: "truncated deflate",
			data: "\xff",
		},
		{
			name: "empty payload",
			data: compress(nil),
		},
		{
			name: "non-multiple of 5",
			data: compress([]byte{1, 2, 3}),
		},
		{
			name: "child offset out of bounds",
			data: compress(badOffsets),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				r := recover()
				ie, ok := r.(*xerrors.InternalError)
				if !ok || ie.Op != "segment" || ie.Err == nil {
					t.Errorf("LoadTrie panic = %#v, want *xerrors.InternalError with Op=segment", r)
				}
			}()
			segment.LoadTrie(tc.data)
			t.Error("LoadTrie did not panic")
		})
	}
}
