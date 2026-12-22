// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package regexp_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/regexp"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func checkASCIIDiff(tb testing.TB, poller poll.Poller, pattern, subject string, flags regexp.Flags, start, maxStack int) {
	tb.Helper()
	if len(subject) == 0 || !wtf8.IsASCII(wtf8.String(subject)) {
		return
	}
	re, err := regexp.Compile(nil, wtf8.String(pattern), flags)
	if err != nil {
		return
	}
	s := wtf8.String(subject)
	if start < 0 {
		start = 0
	}
	if start > len(s) {
		start = len(s)
	}

	var mASCII regexp.Matcher
	mASCII.MaxStack = maxStack
	mASCII.SetASCII(s, true)
	capsASCII, errASCII := re.Match(poller, &mASCII, s, start)

	var mGen regexp.Matcher
	mGen.MaxStack = maxStack
	mGen.SetASCII(s, false)
	capsGen, errGen := re.Match(poller, &mGen, s, start)

	// runASCII may use slightly fewer backtrack frames than run (e.g. nextLiteralByte pruning
	// in iStar), so at artificially tiny MaxStack budgets one path can overflow while the other
	// finishes. When either overflows at a small budget, re-check at a larger budget to assert
	// full match and capture parity whenever both complete.
	if errors.Is(errASCII, regexp.ErrStackOverflow) || errors.Is(errGen, regexp.ErrStackOverflow) {
		if maxStack < 4096 {
			checkASCIIDiff(tb, poller, pattern, subject, flags, start, 4096)
		}
		return
	}
	if (errASCII != nil) != (errGen != nil) {
		tb.Errorf("pattern=%q flags=%v subject=%q start=%d maxStack=%d: err mismatch: ascii=%v general=%v",
			pattern, flags, subject, start, maxStack, errASCII, errGen)
		return
	}
	if errASCII != nil {
		return
	}
	if (capsASCII == nil) != (capsGen == nil) || !slices.Equal(capsASCII, capsGen) {
		tb.Errorf("pattern=%q flags=%v subject=%q start=%d maxStack=%d: caps mismatch: ascii=%v general=%v",
			pattern, flags, subject, start, maxStack, capsASCII, capsGen)
	}
}

func FuzzRegExpASCIIDiff(f *testing.F) {
	seeds := []struct {
		pattern  string
		subject  string
		flags    uint8
		start    int
		maxStack int
	}{
		{
			pattern:  `(?<=a+)b`,
			subject:  "aaab",
			flags:    0,
			start:    0,
			maxStack: 64,
		},
		{
			pattern:  `(?<!foo)bar`,
			subject:  "foobar bazbar",
			flags:    0,
			start:    0,
			maxStack: 64,
		},
		{
			pattern:  `(?<=(a|ab))c`,
			subject:  "abc",
			flags:    0,
			start:    0,
			maxStack: 64,
		},
		{
			pattern:  `(a*)*b`,
			subject:  "aaaaaaaaaaaaaac",
			flags:    0,
			start:    0,
			maxStack: 32,
		},
		{
			pattern:  `(a?)*b`,
			subject:  "aaab",
			flags:    0,
			start:    0,
			maxStack: 64,
		},
		{
			pattern:  `(a|b|ab)+?c`,
			subject:  "abababac",
			flags:    0,
			start:    0,
			maxStack: 64,
		},
		{
			pattern:  `([a-z]+)\1`,
			subject:  "abcabc",
			flags:    uint8(regexp.FlagIgnoreCase),
			start:    0,
			maxStack: 64,
		},
		{
			pattern:  `(?<=(\w+))\1`,
			subject:  "foofoo",
			flags:    uint8(regexp.FlagIgnoreCase | regexp.FlagUnicode),
			start:    0,
			maxStack: 64,
		},
		{
			pattern:  `^foo$`,
			subject:  "bar\nfoo\nbaz",
			flags:    uint8(regexp.FlagMultiline),
			start:    0,
			maxStack: 64,
		},
		{
			pattern:  `a.b`,
			subject:  "a\nb",
			flags:    uint8(regexp.FlagDotAll),
			start:    0,
			maxStack: 64,
		},
		{
			pattern:  `\b\w+\b`,
			subject:  "hello_world 123",
			flags:    uint8(regexp.FlagUnicode),
			start:    3,
			maxStack: 64,
		},
		{
			pattern:  `[[a-z]--[aeiou]]+`,
			subject:  "strength",
			flags:    uint8(regexp.FlagUnicodeSets | regexp.FlagIgnoreCase),
			start:    0,
			maxStack: 64,
		},
		{
			pattern:  `((?:a|)+)+b`,
			subject:  "aaac",
			flags:    0,
			start:    0,
			maxStack: 16,
		},
		{
			pattern:  `(a)(b)?\2`,
			subject:  "ab",
			flags:    uint8(regexp.FlagSticky),
			start:    0,
			maxStack: 64,
		},
		{
			pattern:  `(A*(A*)*)*B`,
			subject:  "AAAAAAAAAAAAAA0",
			flags:    uint8(regexp.FlagGlobal | regexp.FlagIgnoreCase | regexp.FlagDotAll | regexp.FlagUnicode),
			start:    0,
			maxStack: 102,
		},
	}
	for _, s := range seeds {
		f.Add(s.pattern, s.subject, s.flags, s.start, s.maxStack)
	}
	flagMask := uint8(regexp.FlagGlobal | regexp.FlagIgnoreCase | regexp.FlagMultiline | regexp.FlagDotAll | regexp.FlagUnicode | regexp.FlagSticky | regexp.FlagUnicodeSets)
	f.Fuzz(func(t *testing.T, pattern, subject string, rawFlags uint8, start, maxStack int) {
		if len(pattern) > 128 || len(subject) == 0 || len(subject) > 256 {
			return
		}
		if !wtf8.IsASCII(wtf8.String(subject)) {
			return
		}
		flags := regexp.Flags(rawFlags & flagMask)
		if flags&regexp.FlagUnicode != 0 && flags&regexp.FlagUnicodeSets != 0 {
			flags &^= regexp.FlagUnicode
		}
		if maxStack < 8 {
			maxStack = 8
		}
		if maxStack > 256 {
			maxStack = 256
		}
		// A short subject can still backtrack for far longer than the fuzzer allows for one
		// input, as nested quantifiers do. poller stops the matches.
		poller := &stopAtPoller{n: 1 << 10}
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(stop); !ok {
					panic(r)
				}
				t.Skip("too slow")
			}
		}()
		checkASCIIDiff(t, poller, pattern, subject, flags, start, maxStack)
	})
}
