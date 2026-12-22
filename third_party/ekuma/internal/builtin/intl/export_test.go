// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package intl

import "github.com/hajimehoshi/ekuma/internal/intl/locale"

// SetMaxStringLengthForTest overrides the string length limit for testing and returns a
// function that restores the previous limit.
func SetMaxStringLengthForTest(n int) func() {
	prev := maxStringLength
	maxStringLength = n
	return func() {
		maxStringLength = prev
	}
}

// RelTimePatterns exposes relative time pattern lookup for tests.
type RelTimePatterns struct {
	p relTimePatterns
}

func RelTimePatternsOf(l locale.CLDR, unit, style string) RelTimePatterns {
	return RelTimePatterns{
		p: relTimePatternsOf(l, unit, style),
	}
}

func (r RelTimePatterns) Named(offset string) (string, bool) {
	return r.p.named(offset)
}

func (r RelTimePatterns) Pattern(past bool, category string) string {
	return r.p.pattern(past, category)
}
