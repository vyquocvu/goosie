// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package localetag_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/localetag"
	"github.com/hajimehoshi/ekuma/internal/poll"
)

func TestWithoutKeyword(t *testing.T) {
	for _, tc := range []struct {
		name       string
		in         string
		remove     string
		want       string
		wantHasUni bool
	}{
		{
			name:       "no unicode extension",
			in:         "en-US",
			remove:     "ca",
			want:       "en-US",
			wantHasUni: false,
		},
		{
			name:       "absent key",
			in:         "en-US-u-ca-gregory-nu-latn",
			remove:     "hc",
			want:       "en-US-u-ca-gregory-nu-latn",
			wantHasUni: true,
		},
		{
			name:       "only keyword",
			in:         "en-US-u-ca-gregory",
			remove:     "ca",
			want:       "en-US",
			wantHasUni: false,
		},
		{
			name:       "only keyword with attribute preserved",
			in:         "en-US-u-attr-ca-gregory",
			remove:     "ca",
			want:       "en-US-u-attr",
			wantHasUni: true,
		},
		{
			name:       "first keyword",
			in:         "en-US-u-ca-gregory-hc-h23-nu-latn",
			remove:     "ca",
			want:       "en-US-u-hc-h23-nu-latn",
			wantHasUni: true,
		},
		{
			name:       "middle keyword",
			in:         "en-US-u-ca-gregory-hc-h23-nu-latn",
			remove:     "hc",
			want:       "en-US-u-ca-gregory-nu-latn",
			wantHasUni: true,
		},
		{
			name:       "last keyword",
			in:         "en-US-u-ca-gregory-hc-h23-nu-latn",
			remove:     "nu",
			want:       "en-US-u-ca-gregory-hc-h23",
			wantHasUni: true,
		},
		{
			name:       "duplicate keywords all removed",
			in:         "en-US-u-ca-gregory-hc-h23-ca-japanese-nu-latn",
			remove:     "ca",
			want:       "en-US-u-hc-h23-nu-latn",
			wantHasUni: true,
		},
		{
			name:       "all keywords duplicate and removed",
			in:         "en-US-u-ca-gregory-ca-japanese",
			remove:     "ca",
			want:       "en-US",
			wantHasUni: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			orig, ok := localetag.Parse(nil, tc.in)
			if !ok {
				t.Fatalf("Parse(%q) failed", tc.in)
			}
			origKeywords := slices.Clone(orig.Keywords)
			got := orig.WithoutKeyword(tc.remove)
			if got.String(nil) != tc.want {
				t.Errorf("WithoutKeyword(%q) = %q, want %q", tc.remove, got.String(nil), tc.want)
			}
			if got.HasUnicode != tc.wantHasUni {
				t.Errorf("WithoutKeyword(%q).HasUnicode = %t, want %t", tc.remove, got.HasUnicode, tc.wantHasUni)
			}
			if !slices.Equal(orig.Keywords, origKeywords) {
				t.Errorf("WithoutKeyword mutated original keywords: got %v, want %v", orig.Keywords, origKeywords)
			}
		})
	}
}

func BenchmarkTagWithoutKeyword(b *testing.B) {
	tag, ok := localetag.Parse(nil, "en-US-u-ca-gregory-co-phonebk-fw-mon-hc-h23-kf-upper-nu-latn")
	if !ok {
		b.Fatal("Parse failed")
	}
	for _, tc := range []struct {
		name string
		key  string
	}{
		{name: "First", key: "ca"},
		{name: "Middle", key: "hc"},
		{name: "Last", key: "nu"},
		{name: "Miss", key: "rg"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = tag.WithoutKeyword(tc.key)
			}
		})
	}
}

func TestParsePrivateUseNoSplitAllocs(t *testing.T) {
	tag := "en-x" + strings.Repeat("-a", 1000)
	allocs := testing.AllocsPerRun(10, func() {
		got, ok := localetag.Parse(nil, tag)
		if !ok || got.PrivateUse != tag[3:] {
			t.Fatalf("Parse failed: ok=%t", ok)
		}
	})
	if allocs > 1 {
		t.Errorf("Parse(private-use) allocs = %.1f, want <= 1", allocs)
	}
}

func TestIsTypePolled(t *testing.T) {
	in := strings.Repeat("aaa-", 40_000) + "aaa"
	type stop struct{}
	var stopped bool
	func() {
		defer func() {
			if _, ok := recover().(stop); ok {
				stopped = true
			}
		}()
		localetag.IsType(poll.Func(func() { panic(stop{}) }), in)
	}()
	if !stopped {
		t.Error("IsType did not stop on poll")
	}

	if !localetag.IsType(nil, "abcdefgh") {
		t.Error("IsType rejected valid 8-char subtag")
	}
	if localetag.IsType(nil, "abcdefghi") {
		t.Error("IsType accepted 9-char subtag")
	}
	if localetag.IsType(nil, strings.Repeat("a", 1<<20)) {
		t.Error("IsType accepted oversized non-hyphenated subtag")
	}
}

func TestParsePolledLargeUppercase(t *testing.T) {
	in := "en-x-A" + strings.Repeat("-a", 40_000)
	var polls int
	tag, ok := localetag.Parse(poll.Func(func() {
		polls++
	}), in)
	if !ok {
		t.Fatalf("Parse failed")
	}
	if !strings.HasPrefix(tag.PrivateUse, "x-a-") {
		t.Errorf("PrivateUse prefix = %q, want x-a-...", tag.PrivateUse[:min(10, len(tag.PrivateUse))])
	}
	if polls < 4 {
		t.Errorf("Parse polled %d times, want >= 4", polls)
	}

	type stop struct{}
	var stopped bool
	func() {
		defer func() {
			if _, ok := recover().(stop); ok {
				stopped = true
			}
		}()
		_, _ = localetag.Parse(poll.Func(func() {
			panic(stop{})
		}), in)
	}()
	if !stopped {
		t.Error("Parse did not stop on poll")
	}
}

func TestLargeExtensionOrder(t *testing.T) {
	typ := "abc" + strings.Repeat("-def", poll.Chunk/4)
	tag, ok := localetag.Parse(nil, "en-v-abc-u-ca-"+typ+"-t-de-latn-de-a0-"+typ+"-a-def")
	if !ok {
		t.Fatal("invalid test tag")
	}
	var count int
	got := tag.String(poll.Func(func() { count++ }))
	if count < 2 {
		t.Errorf("serialized two large extensions with %d polls", count)
	}
	if got != "en-a-def-t-de-latn-de-a0-"+typ+"-u-ca-"+typ+"-v-abc" {
		t.Error("extensions not serialized in singleton order")
	}
}
