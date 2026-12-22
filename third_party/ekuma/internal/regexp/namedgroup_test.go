// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package regexp_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/regexp"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestDeepNestedNamedCaptureGroups(t *testing.T) {
	const (
		depth  = limits.MaxRegExpDepth / 2
		groups = 4000
	)
	buildDeep := func(inner string) wtf8.String {
		var b strings.Builder
		for range depth {
			b.WriteString("(?:")
		}
		b.WriteString(inner)
		for range depth {
			b.WriteByte(')')
		}
		return wtf8.String(b.String())
	}

	// Thousands of duplicate named groups across sibling alternatives at deep nesting.
	var dupAlts strings.Builder
	for i := range groups {
		if i > 0 {
			dupAlts.WriteByte('|')
		}
		dupAlts.WriteString("(?<x>a)")
	}
	validDup := buildDeep(dupAlts.String())
	if err := regexp.Validate(nil, validDup, ""); err != nil {
		t.Fatalf("Validate(deep duplicate alts): %v", err)
	}

	// Thousands of distinct named groups in the same alternative at deep nesting.
	var distinct strings.Builder
	for i := range groups {
		fmt.Fprintf(&distinct, "(?<g%d>a)", i)
	}
	if err := regexp.Validate(nil, buildDeep(distinct.String()), ""); err != nil {
		t.Fatalf("Validate(deep distinct groups): %v", err)
	}

	// Duplicate name in the same alternative at deep nesting must fail.
	invalidDup := buildDeep(dupAlts.String() + "(?<x>b)")
	if err := regexp.Validate(nil, invalidDup, ""); err == nil {
		t.Error("Validate(deep duplicate in same alt) succeeded, want error")
	}

	// Verify prompt cancellation via poller during validation.
	type stopSignal struct{}
	var polls int
	stopped := false
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(stopSignal); ok {
					stopped = true
					return
				}
				panic(r)
			}
		}()
		poller := poll.Func(func() {
			polls++
			panic(stopSignal{})
		})
		_ = regexp.Validate(poller, validDup, "")
	}()
	if !stopped {
		t.Errorf("Validate did not stop on poller signal (polls=%d)", polls)
	}
}

func TestDuplicateNamedCaptureGroupSemantics(t *testing.T) {
	testCases := []struct {
		pattern string
		valid   bool
	}{
		{
			pattern: `(?<a>x)|(?<a>y)`,
			valid:   true,
		},
		{
			pattern: `((?<a>x))|((?<a>y))`,
			valid:   true,
		},
		{
			pattern: `(?<a>x)(?<a>y)`,
			valid:   false,
		},
		{
			pattern: `(?<a>(?<a>x))`,
			valid:   false,
		},
		{
			pattern: `((?<a>x)|(?<a>y))(?<a>z)`,
			valid:   false,
		},
		{
			pattern: `(?<a>z)((?<a>x)|(?<a>y))`,
			valid:   false,
		},
		{
			pattern: `((?<a>)|(?<a>))((?<a>)|(?<a>))`,
			valid:   false,
		},
		{
			pattern: `(?<=(?<a>x))(?<a>y)`,
			valid:   false,
		},
	}

	for _, tc := range testCases {
		err := regexp.Validate(nil, wtf8.String(tc.pattern), "")
		if tc.valid && err != nil {
			t.Errorf("Validate(%q) = %v, want nil", tc.pattern, err)
		}
		if !tc.valid && err == nil {
			t.Errorf("Validate(%q) = nil, want error", tc.pattern)
		}
	}
}
