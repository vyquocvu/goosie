// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package segment_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/intl/segment"
)

func TestSegmentBoundariesInvariants(t *testing.T) {
	locales := []string{"en", "ja", "zh", "th", "el", "ar"}
	granularities := []struct {
		name string
		g    segment.Granularity
	}{
		{"grapheme", segment.Grapheme},
		{"word", segment.Word},
		{"sentence", segment.Sentence},
	}

	inputs := []struct {
		name string
		rs   []rune
	}{
		{name: "empty", rs: nil},
		{name: "pure-ascii", rs: []rune("Hello, world! 123 foo.bar baz's.")},
		{name: "ascii-whitespace", rs: []rune("   \t\r\n  ")},
		{name: "ascii-prefix-nonascii", rs: []rune("hello world 日本語テスト")},
		{name: "lone-high", rs: []rune{0xD800}},
		{name: "lone-low", rs: []rune{0xDC00}},
		{name: "lone-surrogates-mixed", rs: []rune{'a', 0xD800, 'b', 0xDC00, 0xD800, '\n'}},
		{name: "combining", rs: []rune("e\u0301\u0302 a\u0300\u0323b")},
		{name: "emoji-zwj", rs: []rune("👨‍👩‍👧‍👦👩🏽‍🔬👍🏻")},
		{name: "thai", rs: []rune("ภาษาไทยทดสอบการตัดคำ")},
		{name: "japanese", rs: []rune("東京都渋谷区でテストします。カタカナと漢字。")},
		{name: "chinese", rs: []rune("中文分词测试，你好世界！")},
		{name: "greek-punct", rs: []rune("Γειά σου; Κόσμε! 123·456")},
		{name: "arabic", rs: []rune("مرحبا بالعالم! ١٢٣")},
	}

	for _, loc := range locales {
		for _, gc := range granularities {
			for _, in := range inputs {
				bs := segment.Boundaries(nil, gc.g, in.rs, loc)
				if len(in.rs) == 0 {
					if len(bs) != 0 && !(len(bs) == 1 && bs[0].Index() == 0) {
						t.Errorf("%s/%s (%s): unexpected boundaries for empty input: %+v", loc, gc.name, in.name, bs)
					}
					continue
				}
				if len(bs) < 2 {
					t.Fatalf("%s/%s (%s): expected >= 2 boundaries for len=%d, got %+v", loc, gc.name, in.name, len(in.rs), bs)
				}
				if got := bs[0].Index(); got != 0 {
					t.Errorf("%s/%s (%s): first boundary = %d, want 0", loc, gc.name, in.name, got)
				}
				if got, want := int(bs[len(bs)-1].Index()), len(in.rs); got != want {
					t.Errorf("%s/%s (%s): last boundary = %d, want %d", loc, gc.name, in.name, got, want)
				}
				for i := 1; i < len(bs); i++ {
					prev := bs[i-1].Index()
					curr := bs[i].Index()
					if curr <= prev {
						t.Errorf("%s/%s (%s): non-increasing boundary at %d: %d <= %d", loc, gc.name, in.name, i, curr, prev)
					}
					if int(curr) > len(in.rs) {
						t.Errorf("%s/%s (%s): boundary %d out of range [0, %d]", loc, gc.name, in.name, curr, len(in.rs))
					}
				}
			}
		}
	}
}
