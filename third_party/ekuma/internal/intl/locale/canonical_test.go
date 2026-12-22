// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package locale_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/poll"
)

// TestCanonicalizeManySubtags checks a tag with many attributes and keywords, which the poll
// function can stop.
func TestCanonicalizeManySubtags(t *testing.T) {
	var b strings.Builder
	b.WriteString("en-u")
	// The attributes come in a scrambled order, each twice.
	const n = 1 << 16
	for i := range 2 * n {
		fmt.Fprintf(&b, "-a%05d", i*7919%n)
	}
	for i := range n {
		fmt.Fprintf(&b, "-k%c-abc", 'a'+i%26)
	}
	tag := b.String()

	var want strings.Builder
	want.WriteString("en-u")
	for i := range n {
		fmt.Fprintf(&want, "-a%05d", i)
	}
	for c := 'a'; c <= 'z'; c++ {
		fmt.Fprintf(&want, "-k%c-abc", c)
	}
	polls := 0
	if got, ok := locale.Canonicalize(poll.Func(func() { polls++ }), tag); !ok || got != want.String() {
		t.Errorf("Canonicalize: got %.40q..., %t", got, ok)
	}
	if polls == 0 {
		t.Error("Canonicalize did not poll")
	}

	type stop struct{}
	defer func() {
		if _, ok := recover().(stop); !ok {
			t.Error("Canonicalize did not stop")
		}
	}()
	locale.Canonicalize(poll.Func(func() { panic(stop{}) }), tag)
}

func TestCanonicalizePollCoverage(t *testing.T) {
	const count = 40_000

	var variantsB strings.Builder
	variantsB.WriteString("en")
	for i := range count {
		fmt.Fprintf(&variantsB, "-v%05d", count-i)
	}

	cases := []struct {
		name string
		tag  string
	}{
		{
			name: "private_use",
			tag:  "en-x" + strings.Repeat("-a", count),
		},
		{
			name: "variants",
			tag:  variantsB.String(),
		},
		{
			name: "unicode_keywords",
			tag:  "en-u" + strings.Repeat("-aa-bbb", count),
		},
		{
			name: "transformed_fields",
			tag:  "en-t" + strings.Repeat("-a0-bbb", count),
		},
	}

	type stop struct{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stopped bool
			func() {
				defer func() {
					if r := recover(); r != nil {
						if _, ok := r.(stop); ok {
							stopped = true
							return
						}
						panic(r)
					}
				}()
				locale.Canonicalize(poll.Func(func() { panic(stop{}) }), tc.tag)
			}()
			if !stopped {
				t.Errorf("Canonicalize(%s) did not stop on poll", tc.name)
			}
		})
	}
}
