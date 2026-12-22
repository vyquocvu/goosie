// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package regexp_test

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/regexp"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func mustCompile(t *testing.T, pattern, flags wtf8.String) *regexp.Regexp {
	t.Helper()
	f, err := regexp.ParseFlags(flags)
	if err != nil {
		t.Fatalf("ParseFlags(%q): %v", flags, err)
	}
	re, err := regexp.Compile(nil, pattern, f)
	if err != nil {
		t.Fatalf("Compile(%q, %q): %v", pattern, flags, err)
	}
	return re
}

func mustMatch(t testing.TB, re *regexp.Regexp, poller poll.Poller, m *regexp.Matcher, s wtf8.String, start int) []int {
	t.Helper()
	got, err := re.Match(poller, m, s, start)
	if err != nil {
		t.Fatalf("Match: unexpected error %v", err)
	}
	return got
}

func mustFind(t testing.TB, re *regexp.Regexp, poller poll.Poller, m *regexp.Matcher, s wtf8.String, start int) []int {
	t.Helper()
	got, err := re.Find(poller, m, s, start)
	if err != nil {
		t.Fatalf("Find: unexpected error %v", err)
	}
	return got
}

// units builds a WTF-8 string from UTF-16 code units, so that tests can use lone surrogates.
func units(u ...uint16) wtf8.String {
	return wtf8.FromUTF16(u)
}

func TestMatch(t *testing.T) {
	tests := []struct {
		pattern wtf8.String
		flags   wtf8.String
		input   wtf8.String
		start   int
		want    []int
	}{
		// Literals, classes and the prefix and first-character scans.
		{pattern: "abc", input: "xxabcx", want: []int{2, 5}},
		{pattern: "a[bc]+d", input: "abcbd", want: []int{0, 5}},
		{pattern: "[^a-z]", input: "abC", want: []int{2, 3}},
		{pattern: "x", input: "abc", want: nil},
		{pattern: "(a){0}b", input: "b", want: []int{0, 1, -1, -1}},
		{pattern: "^abc", input: "xabc", want: nil},
		{pattern: "^abc", input: "abcd", want: []int{0, 3}},
		// The rarest byte of a literal is in many places where the literal is not.
		{
			pattern: wtf8.String(strings.Repeat("a", 40) + "z"),
			input:   wtf8.String(strings.Repeat("z", 1000) + strings.Repeat("a", 40) + "z"),
			want:    []int{1000, 1041},
		},
		// Greedy and lazy quantifiers, and giving back characters.
		{pattern: "a.*c", input: "abcbc", want: []int{0, 5}},
		{pattern: "a.*?c", input: "abcbc", want: []int{0, 3}},
		{pattern: "a{2,3}", input: "aaaa", want: []int{0, 3}},
		{pattern: "(a|ab)(c|bcd)(d*)", input: "abcd", want: []int{0, 4, 0, 1, 1, 4, 4, 4}},
		// Captures are reset on each iteration of a quantifier.
		{pattern: "(z)((a+)?(b+)?(c))*", input: "zaacbbbcac", want: []int{0, 10, 0, 1, 8, 10, 8, 9, -1, -1, 9, 10}},
		// Loops whose iterations cannot match the empty string: a group that each iteration sets
		// again, also through a backreference to itself, and a group inside one, which each
		// iteration clears.
		{pattern: `(a\1)+`, input: "aaa", want: []int{0, 3, 2, 3}},
		{pattern: `(?<=(a\1)+)b`, input: "aab", want: []int{2, 3, 0, 1}},
		{pattern: `((a)|b)+`, input: "ab", want: []int{0, 2, 1, 2, -1, -1}},
		// An iteration that matches the empty string ends the loop.
		{pattern: "(a*)*b", input: "b", want: []int{0, 1, -1, -1}},
		{pattern: "(?:a|())*?b", input: "ab", want: []int{0, 2, -1, -1}},
		// Backreferences, also before their group and case-insensitive.
		{pattern: `(a+)b\1`, input: "aabaa", want: []int{0, 5, 0, 2}},
		{pattern: `\1(a)`, input: "a", want: []int{0, 1, 0, 1}},
		{pattern: `(a)\1`, flags: "i", input: "aA", want: []int{0, 2, 0, 1}},
		{
			pattern: `(.)\1`,
			flags:   "iu",
			input:   "\U00016ea0\U00016ebb",
			want:    []int{0, 4, 0, 2},
		},
		{pattern: `(?<x>.)\k<x>`, input: "abb", want: []int{1, 3, 1, 2}},
		{pattern: `(?:(?<x>a)|(?<x>b))\k<x>`, input: "bb", want: []int{0, 2, -1, -1, 0, 1}},
		// Lookarounds, and captures in them.
		{
			pattern: `(?!^a)a`,
			input:   "aa",
			want:    []int{1, 2},
		},
		{pattern: `a(?=(b))`, input: "ab", want: []int{0, 1, 1, 2}},
		{pattern: `a(?!b)`, input: "abac", want: []int{2, 3}},
		{pattern: `(?<=\$)\d+`, input: "a1 $23", want: []int{4, 6}},
		{pattern: `(?<!a)b`, input: "abcb", want: []int{3, 4}},
		{pattern: `(?<=(\d)(\d))x`, input: "12x", want: []int{2, 3, 0, 1, 1, 2}},
		{pattern: `(?<=\1(a))b`, input: "aab", want: []int{2, 3, 1, 2}},
		// Assertions.
		{pattern: `^b`, flags: "m", input: "a\nb", want: []int{2, 3}},
		{pattern: `a$`, input: "a\nb", want: nil},
		{pattern: `\bfoo\b`, input: "a foo.", want: []int{2, 5}},
		{pattern: `\Bo`, input: "foo", want: []int{1, 2}},
		// Sticky and the start index.
		{pattern: "a", flags: "y", input: "ba", want: nil},
		{pattern: "a", flags: "y", input: "ba", start: 1, want: []int{1, 2}},
		{pattern: "a", input: "aba", start: 1, want: []int{2, 3}},
		// Case folding: the u flag uses simple case folding, the other modes the upper case mapping.
		{pattern: "ſ", flags: "i", input: "s", want: nil},
		{pattern: "ſ", flags: "iu", input: "S", want: []int{0, 1}},
		{pattern: `\w`, flags: "iu", input: "K", want: []int{0, 1}},
		{pattern: `\w`, flags: "i", input: "K", want: nil},
		{pattern: "[a-z]+", flags: "i", input: "xABCx", want: []int{0, 5}},
		{pattern: "ᾀ", flags: "i", input: "ᾈ", want: nil},
		// Modifiers.
		{pattern: "a(?i:b)c", input: "aBc", want: []int{0, 3}},
		{pattern: "a(?i:b)c", input: "aBC", want: nil},
		{pattern: "(?-i:a)b", flags: "i", input: "aB", want: []int{0, 2}},
		{pattern: "(?s:.)", input: "\n", want: []int{0, 1}},
		// Annex B syntax.
		{pattern: `\c`, input: `\c`, want: []int{0, 2}},
		{pattern: `a{`, input: "a{", want: []int{0, 2}},
		{pattern: `\8`, input: "8", want: []int{0, 1}},
		{pattern: `\101`, input: "A", want: []int{0, 1}},
		{pattern: `[\c_]`, input: "\x1f", want: []int{0, 1}},
		{pattern: `(?=a)*`, input: "b", want: []int{0, 0}},
		// Unicode property escapes and the v flag.
		{pattern: `\p{Lu}+`, flags: "u", input: "aBÇd", want: []int{1, 3}},
		{pattern: `\p{Script=Greek}`, flags: "u", input: "aβ", want: []int{1, 2}},
		{pattern: `[\p{L}--[a-z]]`, flags: "v", input: "abC", want: []int{2, 3}},
		{pattern: `[[a-z]&&[^aeiou]]+`, flags: "v", input: "aebcd", want: []int{2, 5}},
		{pattern: `[\q{abc|d}x]`, flags: "v", input: "zabc", want: []int{1, 4}},
		{pattern: `^\p{RGI_Emoji}$`, flags: "v", input: "\U0001F468‍\U0001F469‍\U0001F467", want: []int{0, 8}},
	}
	var m regexp.Matcher
	for _, tc := range tests {
		re := mustCompile(t, tc.pattern, tc.flags)
		got := mustMatch(t, re, nil, &m, tc.input, tc.start)
		if !slices.Equal(got, tc.want) {
			t.Errorf("/%s/%s on %q from %d: got %v, want %v", tc.pattern, tc.flags, tc.input, tc.start, got, tc.want)
		}
	}
}

// TestUTF16 checks the code unit semantics over WTF-8 subjects.
func TestUTF16(t *testing.T) {
	const pair = "\U0001F600" // the code units D83D DE00
	tests := []struct {
		pattern wtf8.String
		flags   wtf8.String
		input   wtf8.String
		start   int
		want    []int
	}{
		// Without the u flag, a supplementary character is two characters.
		{pattern: "^.$", input: pair, want: nil},
		{pattern: "^..$", input: pair, want: []int{0, 2}},
		{pattern: "^.$", flags: "u", input: pair, want: []int{0, 2}},
		// A match can start and end in the middle of a surrogate pair.
		{pattern: `\uDE00`, input: "a" + pair, want: []int{2, 3}},
		{pattern: `\uD83D`, input: pair + "b", want: []int{0, 1}},
		{pattern: `.`, input: pair, start: 1, want: []int{1, 2}},
		{pattern: `\uDE00`, flags: "u", input: pair, want: nil},
		// With the u flag, a start in the middle of a pair moves to its start.
		{pattern: `.`, flags: "u", input: pair, start: 1, want: []int{0, 2}},
		// Lone surrogates are characters of their own in both modes.
		{pattern: `\uD83D`, flags: "u", input: units(0x61, 0xD83D), want: []int{1, 2}},
		{pattern: `^[😀]$`, input: pair, want: nil},
		{pattern: `^[😀]+$`, input: pair, want: []int{0, 2}},
		{pattern: `^[😀]$`, flags: "u", input: pair, want: []int{0, 2}},
		// A class repetition over a long subject of characters of every length.
		{pattern: `[^x]+`, flags: "u", input: "x" + wtf8.String(strings.Repeat("aé日"+pair, 4)) + "x", want: []int{1, 21}},
		// Literal runs of the pattern that hold surrogates.
		{pattern: pair, input: "x" + pair, want: []int{1, 3}},
		{pattern: pair + "+", input: units(0xD83D, 0xDE00, 0xDE00), want: []int{0, 3}},
		// Backreferences to a capture that ends in the middle of a pair.
		{pattern: `(.)\1`, input: units(0xD83D, 0xD83D, 0xDE00), want: []int{0, 2, 0, 1}},
		// Lookbehind steps over a pair by code units or by code point.
		{pattern: `(?<=\uDE00)x`, input: pair + "x", want: []int{2, 3}},
		{pattern: `(?<=^.)x`, flags: "u", input: pair + "x", want: []int{2, 3}},
		{pattern: `(?<=^.)x`, input: pair + "x", want: nil},
		// Captures before the end of the match, counted back from it, also from and to the middle of
		// a pair.
		{pattern: `(?<=(é))a`, input: "éa", want: []int{1, 2, 0, 1}},
		{pattern: `(?<=(\uD83D))\uDE00`, input: "a" + pair, want: []int{2, 3, 1, 2}},
		{pattern: `(\uDE00)b`, input: pair + "b", want: []int{1, 3, 1, 2}},
		// Indices after non-ASCII characters.
		{pattern: `b`, input: "éあ" + pair + "b", want: []int{4, 5}},
		{pattern: `é+`, flags: "i", input: "xÉé", want: []int{1, 3}},
	}
	var m regexp.Matcher
	for _, tc := range tests {
		re := mustCompile(t, tc.pattern, tc.flags)
		got := mustMatch(t, re, nil, &m, tc.input, tc.start)
		if !slices.Equal(got, tc.want) {
			t.Errorf("/%q/%s on %q from %d: got %v, want %v", tc.pattern, tc.flags, tc.input, tc.start, got, tc.want)
		}
	}
}

func TestSyntaxErrors(t *testing.T) {
	tests := []struct {
		pattern wtf8.String
		flags   wtf8.String
	}{
		{pattern: "a**"},
		{pattern: "(?<n>a)(?<n>b)"},
		{pattern: "(?<n>a)|(?<n>b)", flags: "x"},
		{pattern: "[b-a]"},
		{pattern: "a{2,1}"},
		{pattern: "a{2147483648,2147483647}"},
		{pattern: `\k<n>(?<m>a)`},
		{pattern: `{1}`},
		{pattern: `\c`, flags: "u"},
		{pattern: `a{`, flags: "u"},
		{pattern: `\p{Foo}`, flags: "u"},
		{pattern: `(?<=a)*`},
		{pattern: `[^\p{RGI_Emoji}]`, flags: "v"},
		{pattern: `[a&&&b]`, flags: "v"},
		{pattern: `(?ii:a)`},
		{pattern: `(?-:a)`},
		{pattern: `(`},
		{pattern: `\`},
		{pattern: wtf8.String(strings.Repeat("(?:", 100000) + "a" + strings.Repeat(")", 100000))},
		{pattern: wtf8.String(strings.Repeat("[", 100000) + "a" + strings.Repeat("]", 100000)), flags: "v"},
	}
	for _, tc := range tests {
		f, err := regexp.ParseFlags(tc.flags)
		if err == nil {
			_, err = regexp.Compile(nil, tc.pattern, f)
		}
		if !errors.Is(err, regexp.ErrSyntax) {
			t.Errorf("/%.40s/%s: got %v, want a syntax error", tc.pattern, tc.flags, err)
		}
	}
}

// TestManyDuplicateNames checks patterns with many groups of one name.
func TestManyDuplicateNames(t *testing.T) {
	var b strings.Builder
	for i := range 1 << 16 {
		if i > 0 {
			b.WriteByte('|')
		}
		fmt.Fprintf(&b, "(?<g>a%d)", i)
	}
	alts := wtf8.String(b.String())
	vErr := regexp.Validate(nil, alts, "")
	_, cErr := regexp.Compile(nil, alts, 0)
	if vErr != nil {
		t.Errorf("Validate(groups in different alternatives): got %v, want nil", vErr)
	}
	if !sameError(vErr, cErr) {
		t.Errorf("groups in different alternatives: Validate=%v, Compile=%v", vErr, cErr)
	}
	dup := "(?:" + alts + ")(?<g>b)"
	vErr = regexp.Validate(nil, dup, "")
	_, cErr = regexp.Compile(nil, dup, 0)
	if !errors.Is(vErr, regexp.ErrSyntax) {
		t.Errorf("Validate(group after alternatives): got %v, want a syntax error", vErr)
	}
	if !sameError(vErr, cErr) {
		t.Errorf("group after alternatives: Validate=%v, Compile=%v", vErr, cErr)
	}
}

// TestManyAlternatives checks a pattern of many alternatives that start with different
// characters.
func TestManyAlternatives(t *testing.T) {
	var b strings.Builder
	for i := range 1 << 17 {
		if i > 0 {
			b.WriteByte('|')
		}
		fmt.Fprintf(&b, "%c%d", 0x4E00+2*(i%10000), i)
	}
	re := mustCompile(t, wtf8.String(b.String()), "")
	var m regexp.Matcher
	if got := mustFind(t, re, nil, &m, "x\u4E022y", 0); got != nil {
		t.Errorf("got %v, want no match", got)
	}
	if got := mustFind(t, re, nil, &m, "x\u4E021", 0); !slices.Equal(got, []int{1, 3}) {
		t.Errorf("got %v, want [1 3]", got)
	}
}

// TestManyClassStrings checks a class of the v flag with many strings.
func TestManyClassStrings(t *testing.T) {
	var b strings.Builder
	b.WriteByte('[')
	for i := range 100000 {
		fmt.Fprintf(&b, "\\q{x%d}", i)
	}
	b.WriteString("a]")
	re := mustCompile(t, wtf8.String(b.String()), "v")
	var m regexp.Matcher
	if got := mustFind(t, re, nil, &m, "-x99999-", 0); !slices.Equal(got, []int{1, 7}) {
		t.Errorf("got %v, want [1 7]", got)
	}
}

// FuzzValidate checks that Validate reports the error that Compile reports.
func FuzzValidate(f *testing.F) {
	for _, p := range []string{
		// Valid in some modes.
		"", "abc", "a|b|", `^a$\b\B`, ".", "a*?b+c?d{2}e{2,}f{2,3}?", "a{", "{", "}", "]",
		"(a)(?:b)(?=c)(?!d)(?<=e)(?<!f)", "(?=a)*", "(?i:a)(?-i:b)(?im-s:c)",
		`(?<n>a)\k<n>`, `(?<n>a)|(?<n>b)\k<n>`, `(a)\1`, `\2(a)`, `\k`, `\k<a>`, `(?<a>a)`,
		`[a-z\d\W-]`, `[^\s]`, `[\b\-]`, `[\w-a]`, `\c`, `[\c1]`, `[\c]`, `\0\01\8`, `\x41A`,
		`\u{1F600}`, `😀`, "😀[😀-😁]", string(units(0xD83D, '[', 0xDE00, ']')),
		`\p{L}`, `\P{Script=Greek}`, `\p{Script_Extensions=Latin}`, `\p{RGI_Emoji}`, `\w\W\d\D\s\S`,
		`[\p{RGI_Emoji}--\q{x}]`, `[[a-z]&&[aeiou]]`, `[\q{abc|d|}]`, `[^[a-z]--b]`, `[\P{L}a]`,
		// Invalid in every mode.
		"a**", "*", "(", ")", `\`, "[", "a{2,1}", "a{2147483648,2147483647}", "[b-a]",
		"(?<n>a)(?<n>b)", `\k<m>(?<n>a)`, "(?<1>a)", "(?<a", "(?<=a)*", "(?ii:a)", "(?-:a)", "(?x)",
		strings.Repeat("(?:", 100000) + "a" + strings.Repeat(")", 100000),
		strings.Repeat("[", 100000) + "a" + strings.Repeat("]", 100000),
		// Invalid with the u or v flag.
		`\u{110000}`, `\x`, `\p{Foo}`, `\p{Script=Foo}`, `\P{RGI_Emoji}`,
		`[^\q{ab}]`, `[^\p{RGI_Emoji}]`, `[a&&&b]`, `[a-z&&b]`, `[a--b&&c]`, `[\q{a]`, `[(]`,
		`[a!!b]`, `[\q{a|b]`,
	} {
		f.Add(p)
	}
	flagSets := []wtf8.String{"", "i", "m", "s", "u", "iu", "v", "iv", "uv"}
	f.Fuzz(func(t *testing.T, pattern string) {
		p := wtf8.FromValidUTF8(nil, pattern)
		for _, flags := range flagSets {
			got := regexp.Validate(nil, p, flags)
			fl, want := regexp.ParseFlags(flags)
			if want == nil {
				_, want = regexp.Compile(nil, p, fl)
			}
			if !sameError(got, want) {
				t.Errorf("Validate(%.40q, %q): got %v, want %v", pattern, flags, got, want)
			}
		}
	})
}

// sameError reports whether a and b are both nil or both equal values of *regexp.Error.
func sameError(a, b error) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	var ea, eb *regexp.Error
	return errors.As(a, &ea) && errors.As(b, &eb) && *ea == *eb
}

type countPoller struct {
	n int
}

type stop struct{}

func (p *countPoller) Poll() {
	p.n++
	panic(stop{})
}

// TestCompilePoll checks that the compilation and the validation of a long pattern can be
// stopped.
func TestCompilePoll(t *testing.T) {
	for _, tc := range []struct {
		pattern wtf8.String
		flags   regexp.Flags
	}{
		{wtf8.String(strings.Repeat("a", 1<<20)), 0},
		{wtf8.String(strings.Repeat("(?:a|b)", 1<<17)), 0},
		{wtf8.String(strings.Repeat("|", 1<<20)), 0},
		{wtf8.String("[" + strings.Repeat("a", 1<<20) + "]"), 0},
		{wtf8.String("[" + strings.Repeat(`\p{RGI_Emoji}`, 200) + "]"), regexp.FlagUnicodeSets},
		{wtf8.String(`[\p{RGI_Emoji}` + strings.Repeat(`--\q{x}`, 50) + "]"), regexp.FlagUnicodeSets},
		{wtf8.String(`[\p{RGI_Emoji}` + strings.Repeat(`&&\p{RGI_Emoji}`, 50) + "]"), regexp.FlagUnicodeSets},
		{wtf8.String(`[\q{` + strings.Repeat("a|", 1<<18) + `a}]`), regexp.FlagUnicodeSets},
	} {
		p := &countPoller{}
		func() {
			defer func() {
				if r := recover(); r != nil {
					if _, ok := r.(stop); !ok {
						panic(r)
					}
				}
			}()
			regexp.Compile(p, tc.pattern, tc.flags)
		}()
		if p.n != 1 {
			t.Errorf("/%.24s.../: Poll was called %d times, want 1", tc.pattern, p.n)
		}
	}
	p := &countPoller{}
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(stop); !ok {
					panic(r)
				}
			}
		}()
		regexp.Validate(p, wtf8.String(strings.Repeat("a", 1<<20)), "")
	}()
	if p.n != 1 {
		t.Errorf("Validate: Poll was called %d times, want 1", p.n)
	}
}

// TestStringsNodeSortPoll checks that sorting equal-length v-mode class strings polls
// during long shared-prefix comparisons and across many shorter comparisons, rather than
// waiting for later node generation.
func TestStringsNodeSortPoll(t *testing.T) {
	makeShared := func(prefixLen int, suffixes []rune) [][]rune {
		strs := make([][]rune, len(suffixes))
		for i, suf := range suffixes {
			s := make([]rune, prefixLen+1)
			for j := range prefixLen {
				s[j] = 'a'
			}
			s[prefixLen] = suf
			strs[i] = s
		}
		return strs
	}
	isSorted := func(strs [][]rune) bool {
		for i := 1; i < len(strs); i++ {
			a, b := strs[i-1], strs[i]
			if len(a) < len(b) {
				return false
			}
			if len(a) == len(b) && a[len(a)-1] > b[len(b)-1] {
				return false
			}
		}
		return true
	}

	t.Run("SingleLongComparison", func(t *testing.T) {
		// Two unsorted equal-length strings whose shared prefix exceeds PollSteps.
		strs := makeShared(regexp.PollSteps+1, []rune{'b', 'a'})
		p := &countPoller{}
		func() {
			defer func() {
				if r := recover(); r != nil {
					if _, ok := r.(stop); !ok {
						panic(r)
					}
				}
			}()
			regexp.SortStringsNodeForTest(p, strs)
		}()
		if p.n != 1 {
			t.Errorf("Poll was called %d times, want 1", p.n)
		}
		if isSorted(strs) {
			t.Error("strings were fully sorted before Poll fired; expected poll during comparison")
		}
	})

	t.Run("ManyShorterComparisons", func(t *testing.T) {
		// 64 reverse-ordered strings of length 2048: few comparisons, but total runes
		// compared during sorting far exceed PollSteps.
		const count = 64
		suffixes := make([]rune, count)
		for i := range count {
			suffixes[i] = rune('a' + count - 1 - i)
		}
		strs := makeShared(2047, suffixes)
		p := &countPoller{}
		func() {
			defer func() {
				if r := recover(); r != nil {
					if _, ok := r.(stop); !ok {
						panic(r)
					}
				}
			}()
			regexp.SortStringsNodeForTest(p, strs)
		}()
		if p.n != 1 {
			t.Errorf("Poll was called %d times, want 1", p.n)
		}
		if isSorted(strs) {
			t.Error("strings were fully sorted before Poll fired; expected poll during sorting")
		}
	})

	t.Run("OrderingAndAlternatives", func(t *testing.T) {
		re := mustCompile(t, `^[\q{|a|b|ab|aa|abc|aba}]`, "v")
		for _, tc := range []struct {
			input string
			want  string
		}{
			{input: "abcd", want: "abc"},
			{input: "abad", want: "aba"},
			{input: "abd", want: "ab"},
			{input: "aad", want: "aa"},
			{input: "ad", want: "a"},
			{input: "bd", want: "b"},
			{input: "z", want: ""},
		} {
			var m regexp.Matcher
			caps, err := re.Match(nil, &m, wtf8.String(tc.input), 0)
			if err != nil {
				t.Fatalf("Match(%q): %v", tc.input, err)
			}
			if caps == nil {
				t.Errorf("Match(%q) = nil, want match", tc.input)
				continue
			}
			if got := tc.input[caps[0]:caps[1]]; got != tc.want {
				t.Errorf("Match(%q) captured %q, want %q", tc.input, got, tc.want)
			}
		}
	})
}

// TestPoll checks that a catastrophic pattern can be stopped.
func TestPoll(t *testing.T) {
	re := mustCompile(t, "^(a+)+$", "")
	var input wtf8.String = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaab"
	p := &countPoller{}
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(stop); !ok {
					panic(r)
				}
			}
		}()
		var m regexp.Matcher
		_, _ = re.Match(p, &m, input, 0)
	}()
	if p.n != 1 {
		t.Errorf("Poll was called %d times, want 1", p.n)
	}
}

// stopAtPoller stops a match at the poll after n polls.
type stopAtPoller struct {
	n int
}

func (p *stopAtPoller) Poll() {
	if p.n--; p.n < 0 {
		panic(stop{})
	}
}

// TestMatchAfterStop checks the captures of a match after a match with captures that the poller
// stopped.
func TestMatchAfterStop(t *testing.T) {
	var m regexp.Matcher
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(stop); !ok {
					panic(r)
				}
			}
		}()
		// The first attempt of a Matcher polls before it sets any capture.
		_, _ = mustCompile(t, "^(a)(?:b+)+$", "").Match(&stopAtPoller{n: 1}, &m, "abbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbc", 0)
		t.Fatal("the match was not stopped")
	}()
	if got, want := mustMatch(t, mustCompile(t, "(x)?a", ""), nil, &m, "a", 0), []int{0, 1, -1, -1}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

type tickPoller struct {
	n int
}

func (p *tickPoller) Poll() {
	p.n++
}

// TestPollLongScans checks that matches that take few steps but read many characters poll.
func TestPollLongScans(t *testing.T) {
	x := strings.Repeat("x", 1000)
	for _, tc := range []struct {
		name    string
		pattern string
		flags   string
		input   string
	}{
		{
			name:    "literal prefix",
			pattern: "abc",
			input:   strings.Repeat(x+"abc", 300),
		},
		{
			name:    "adjacent literals",
			pattern: "a",
			input:   strings.Repeat("a", 60000),
		},
		{
			name:    "required literal without an attempt",
			pattern: "[xy]" + x + "a",
			input:   strings.Repeat("y"+x+"z"+x+"a", 300),
		},
		{
			name:    "first characters",
			pattern: "[abc]",
			input:   strings.Repeat(x+"b", 250),
		},
		{
			name:    "first characters of a long rest",
			pattern: "[abc]",
			input:   strings.Repeat(x, 1200),
		},
		{
			name:    "greedy loop",
			pattern: "[w-y]+",
			input:   strings.Repeat(x+"!", 250),
		},
		{
			name:    "one greedy loop",
			pattern: "[w-y]+",
			input:   strings.Repeat(x, 1200),
		},
		{
			name:    "failing count",
			pattern: "[xy]{1000}[zy]",
			input:   x + x,
		},
		{
			name:    "large count",
			pattern: "[xy]{300000}",
			input:   strings.Repeat(x, 300),
		},
		{
			name:    "backreference",
			pattern: `(?=([xy]{50}))\1\1[zy]`,
			input:   x + x,
		},
		{
			name:    "case-insensitive backreference",
			pattern: `(?=([xy]{50}))\1\1[zy]`,
			flags:   "i",
			input:   x + x,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			re := mustCompile(t, wtf8.String(tc.pattern), wtf8.String(tc.flags))
			s := wtf8.String(tc.input)
			var m regexp.Matcher
			var p tickPoller
			// The first attempt of a Matcher polls.
			mustMatch(t, mustCompile(t, ".", ""), &p, &m, "x", 0)
			p.n = 0
			for pos := 0; ; {
				match := mustMatch(t, re, &p, &m, s, pos)
				if match == nil {
					break
				}
				pos = match[1]
			}
			if p.n < 3 {
				t.Errorf("got %d polls, want at least 3", p.n)
			}
		})
	}
}

// TestPollASCIIBacktrackAccounting checks that ASCII and non-ASCII backtracking matches share the
// same step budget and preserve backtrack steps across repeated Match calls.
func TestPollASCIIBacktrackAccounting(t *testing.T) {
	re := mustCompile(t, `^(?:a|a)+$`, "")
	// The trailing non-ASCII character forces the non-ASCII path without changing the instructions
	// executed before failing at 'x'.
	asciiInput := wtf8.String(strings.Repeat("a", 10) + "x")
	nonASCIIInput := wtf8.String(strings.Repeat("a", 10) + "x\u00e9")

	runRepeated := func(input wtf8.String) int {
		var m regexp.Matcher
		var p tickPoller
		for range 20 {
			if got := mustMatch(t, re, &p, &m, input, 0); got != nil {
				t.Fatalf("Match(%q) = %v, want nil", input, got)
			}
		}
		return p.n
	}

	asciiPolls := runRepeated(asciiInput)
	nonASCIIPolls := runRepeated(nonASCIIInput)
	if asciiPolls == 0 {
		t.Errorf("ASCII repeated backtracking polled 0 times, want > 0")
	}
	if asciiPolls != nonASCIIPolls {
		t.Errorf("repeated backtracking polls: ASCII = %d, non-ASCII = %d", asciiPolls, nonASCIIPolls)
	}
}

func TestPollASCIIFoldRun(t *testing.T) {
	// Each attempt fails at the last letter of the folded literal, before
	// a single run can exhaust the polling budget.
	const length = 4096
	re := mustCompile(t, wtf8.String("^(?:"+strings.Repeat("a", length)+"z|b[cC]z)"), "i")
	input := wtf8.String(strings.Repeat("A", length+1))
	var m regexp.Matcher
	var p tickPoller
	for range 64 {
		if got := mustMatch(t, re, &p, &m, input, 0); got != nil {
			t.Errorf("Match = %v, want nil", got)
		}
	}
	if p.n < 16 {
		t.Errorf("got %d polls for 64 folded runs of 4096 characters, want at least 16", p.n)
	}
}

// TestPollStarLongAccounting checks that starLong does not double-subtract already-polled steps
// or leave the step budget negative for subsequent instructions and matches.
func TestPollStarLongAccounting(t *testing.T) {
	const scanChunk = 1 << 18
	warmup := mustCompile(t, `^a`, "")

	// Lookaheads keep the match end at 0 so non-ASCII result index conversion does not add
	// unrelated unit-counting polls.
	tests := []struct {
		name      string
		pattern   wtf8.String
		inputLen  int
		wantPolls int
	}{
		{
			name:      "unbounded greedy",
			pattern:   `^(?=a*)`,
			inputLen:  scanChunk + 100,
			wantPolls: 1,
		},
		{
			name:      "starCounted large bound",
			pattern:   `^(?=a{270000})`,
			inputLen:  270000,
			wantPolls: 16,
		},
		{
			name:      "bounded star inside starLong",
			pattern:   `^(?=a{0,50000})`,
			inputLen:  scanChunk + 100,
			wantPolls: 1,
		},
	}

	for _, tc := range tests {
		re := mustCompile(t, tc.pattern, "")
		for _, mode := range []struct {
			name   string
			suffix string
		}{
			{
				name:   "ASCII",
				suffix: "",
			},
			{
				name:   "non-ASCII",
				suffix: "\u00e9",
			},
		} {
			t.Run(tc.name+"/"+mode.name, func(t *testing.T) {
				input := wtf8.String(strings.Repeat("a", tc.inputLen) + mode.suffix)
				var m regexp.Matcher
				var p tickPoller
				mustMatch(t, warmup, &p, &m, "a", 0)
				p.n = 0

				got := mustMatch(t, re, &p, &m, input, 0)
				if got == nil {
					t.Fatalf("Match failed, want match")
				}
				if p.n != tc.wantPolls {
					t.Errorf("starLong match polled %d times, want %d", p.n, tc.wantPolls)
				}

				before := p.n
				for range 100 {
					if mustMatch(t, warmup, &p, &m, "a", 0) == nil {
						t.Fatalf("follow-up Match failed")
					}
				}
				if p.n != before {
					t.Errorf("follow-up cheap matches triggered %d spurious polls", p.n-before)
				}
			})
		}
	}
}

// TestLongScans checks the matches of loops over many characters.
func TestLongScans(t *testing.T) {
	const n = 600000
	for _, c := range []string{"x", "\u00e9", "\U0001f600"} {
		for _, tc := range []struct {
			pattern string
			input   string
			want    string
		}{
			{
				pattern: "C+",
				input:   "!" + strings.Repeat(c, n) + "!",
				want:    strings.Repeat(c, n),
			},
			{
				// The loop gives back most of its characters.
				pattern: "^[C!]+!",
				input:   c + "!" + strings.Repeat(c, n),
				want:    c + "!",
			},
			{
				pattern: "^[C!]{2,500000}!",
				input:   strings.Repeat(c, 2) + "!" + strings.Repeat(c, n),
				want:    strings.Repeat(c, 2) + "!",
			},
			{
				pattern: "[C]{500000}",
				input:   strings.Repeat(c, n),
				want:    strings.Repeat(c, 500000),
			},
			{
				pattern: "^[C]{500000,}?!",
				input:   strings.Repeat(c, n) + "!",
				want:    strings.Repeat(c, n) + "!",
			},
			{
				pattern: "[!]",
				input:   strings.Repeat(c, n) + "!",
				want:    "!",
			},
		} {
			re := mustCompile(t, wtf8.String(strings.ReplaceAll(tc.pattern, "C", c)), "u")
			var m regexp.Matcher
			if mustMatch(t, re, nil, &m, wtf8.String(tc.input), 0) == nil {
				t.Errorf("/%s/ with %s: no match", tc.pattern, c)
				continue
			}
			start, end := m.Span(0)
			if got := tc.input[start.Byte:end.Byte]; got != tc.want {
				t.Errorf("/%s/ with %s: matched %d bytes at %d, want %d bytes", tc.pattern, c, len(got), start.Byte, len(tc.want))
			}
		}
	}
}

// FuzzRequiredLiteral compares matching with the same pattern in an alternation, where no
// literal is required.
func FuzzRequiredLiteral(f *testing.F) {
	atoms := []string{"a", "b", "ab", "abc", "x", "xyz", "1", ".", `\d`, `\w`, `\s`, "[ab]", "[^a]", "(a)", "(ab|b)", "(?:a|bc)", "a*", "b+", "a?", ".*", ".*?", ".{2}", `\d{1,3}`, "b{2,}", "(a|)", "^", "$", `\b`, "(?=b)", "(?!a)", "(?<=a)", "(?<!b)", `\1`, "é", "😀", `\uD83D`, `\uDE00`, "(?:ab){1,2}", "a{0,2}", "(x)?", "(?:)", "[a-c]{2,}", "日本", "(?<n>b)", `\k<n>`, "(?i:b)", `[\q{ab|c}]`}
	inputs := []string{"", "a", "abc", "aabbcc", "xabcabcx", "ababab", "aaa bbb ccc abc", "x1 xyz 12 xyz9", "é日本ab😀abc", "\x01ab\x02c\x01\x02", "ccab\nabcc", "xxabab日本abc", "ABCabcAbC xYz"}
	seed := uint32(1)
	rnd := func(n int) int {
		seed = seed*1103515245 + 12345
		return int(seed>>8) % n
	}
	for range 300 {
		var p strings.Builder
		for range 1 + rnd(5) {
			p.WriteString(atoms[rnd(len(atoms))])
			if rnd(8) == 0 {
				p.WriteString("|")
			}
		}
		f.Add(p.String(), inputs[rnd(len(inputs))])
	}
	// Literals at the greatest distance from the start of a match.
	f.Add(".{2}xyz", "a\nbxyz")
	f.Add(`\d{1,3}(?:a|bc)x`, "1234bcx")
	f.Add(`(?<=b)(?:a|日本)x`, "b日本x")
	flagSets := []wtf8.String{"", "g", "i", "m", "s", "u", "y", "iu", "uy", "v", "iv"}
	f.Fuzz(func(t *testing.T, pattern, input string) {
		p := wtf8.FromValidUTF8(nil, pattern)
		// \x01 and \x02 stand for lone surrogates.
		var us []uint16
		for _, r := range input {
			switch r {
			case 1:
				us = append(us, 0xD83D)
			case 2:
				us = append(us, 0xDE00)
			default:
				if r >= 0x10000 {
					r -= 0x10000
					us = append(us, uint16(0xD800+r>>10), uint16(0xDC00+r&0x3FF))
				} else {
					us = append(us, uint16(r))
				}
			}
		}
		s := wtf8.FromUTF16(us)
		// The matches from every start can take far longer than the fuzzer allows for one input, as
		// with a long subject that a pattern backtracks over from each start. poller stops them.
		poller := &stopAtPoller{n: 1 << 10}
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(stop); !ok {
					panic(r)
				}
				t.Skip("too slow")
			}
		}()
		var m regexp.Matcher
		for _, flags := range flagSets {
			fl, err := regexp.ParseFlags(flags)
			if err != nil {
				t.Fatal(err)
			}
			re, err := regexp.Compile(nil, p, fl)
			if err != nil {
				continue
			}
			ref, err := regexp.Compile(nil, "(?:"+p+`)|[^\s\S]`, fl)
			if err != nil {
				continue
			}
			for start := 0; start <= len(us); start++ {
				got := slices.Clone(mustMatch(t, re, poller, &m, s, start))
				want := mustMatch(t, ref, poller, &m, s, start)
				if !slices.Equal(got, want) {
					t.Errorf("Match /%s/%s on %q from %d: got %v, want %v", pattern, flags, input, start, got, want)
				}
				got = slices.Clone(mustFind(t, re, poller, &m, s, start))
				want = mustFind(t, ref, poller, &m, s, start)
				if !slices.Equal(got, want) {
					t.Errorf("Find /%s/%s on %q from %d: got %v, want %v", pattern, flags, input, start, got, want)
				}
			}
		}
	})
}

func TestEmptyRepeatLargeMin(t *testing.T) {
	var m regexp.Matcher
	for _, tc := range []struct {
		pattern wtf8.String
		flags   wtf8.String
		input   wtf8.String
		want    []int
	}{
		{`(?:){2147483647}`, "", "", []int{0, 0}},
		{`(?:){2147483647}`, "", "abc", []int{0, 0}},
		{`(?:){2147483647}?`, "", "", []int{0, 0}},
		{`(?:){2147483647,}?`, "", "abc", []int{0, 0}},
		{`(a?){2147483647}`, "", "", []int{0, 0, 0, 0}},
		{`(?:|a){2147483647}`, "", "", []int{0, 0}},
		{`(a??){2147483647}`, "", "", []int{0, 0, 0, 0}},
		{`(a??){2147483647}b`, "", "", nil},
		{`(?:(?:){2147483647}){2147483647}`, "", "", []int{0, 0}},
		{`(?<=(?:){2147483647})a`, "", "a", []int{0, 1}},
		{`(?:){2147483647}`, "u", "α", []int{0, 0}},
		// Subtle ECMA-262 RepeatMatcher edge cases with backtracking choices.
		{`(|a){2}b`, "", "ab", []int{0, 2, 0, 1}},
		{`(|a){2}b`, "", "aab", []int{0, 3, 1, 2}},
		{`^(a?){2}\1$`, "", "aa", []int{0, 2, 0, 1}},
		{`(?:(?=(a))|){2}\1a`, "", "a", []int{0, 1, -1, -1}},
		{`(|a){2147483647}b`, "", "ab", []int{0, 2, 0, 1}},
		{`(|a){2147483647}b`, "", "aab", []int{0, 3, 1, 2}},
	} {
		re := mustCompile(t, tc.pattern, tc.flags)
		got := mustMatch(t, re, nil, &m, tc.input, 0)
		if !slices.Equal(got, tc.want) {
			t.Errorf("/%s/%s on %q: got %v, want %v", tc.pattern, tc.flags, tc.input, got, tc.want)
		}
	}

	// Failing huge-min pattern with backtracking choices must stay O(1) stack and poll.
	re := mustCompile(t, `^(?:|a){2147483647}b$`, "")
	p := &countPoller{}
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(stop); !ok {
					panic(r)
				}
			}
		}()
		_, _ = re.Match(p, &m, "xb", 0)
	}()
	if p.n != 1 {
		t.Errorf("failing huge-min repeat: Poll called %d times, want 1", p.n)
	}
}

func TestResultsNonASCIIOrderAndPoll(t *testing.T) {
	var m regexp.Matcher
	// Nested, out-of-order (lookbehind), duplicate, and middle-of-surrogate-pair captures.
	re := mustCompile(t, `((?:(?<=(α))(.)))`, "")
	got := mustMatch(t, re, nil, &m, "α😀", 0)
	// "α" is 1 unit (0..1), "😀" without /u is 2 units; '.' matches high surrogate (1..2).
	want := []int{1, 2, 1, 2, 0, 1, 1, 2}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	// Many nested captures on a long non-ASCII subject must run in linear scan time.
	// The depth stays within the nesting limit on GOARCH=wasm.
	const depth = 300
	nested := mustCompile(t, wtf8.String(strings.Repeat("(", depth)+".+"+strings.Repeat(")", depth)), "")
	subj := wtf8.String("α" + strings.Repeat("a", 50000))
	got = mustMatch(t, nested, nil, &m, subj, 0)
	if len(got) != 2*(depth+1) || got[0] != 0 || got[1] != 50001 || got[2*depth] != 0 || got[2*depth+1] != 50001 {
		t.Fatalf("nested non-ASCII match unexpected: len=%d first=%v last=%v", len(got), got[:2], got[len(got)-2:])
	}
}

func TestIndexFoldASCIIFallback(t *testing.T) {
	tests := []struct {
		name    string
		pattern wtf8.String
		input   wtf8.String
		want    []int
	}{
		{
			name:    "adversarial_nomatch",
			pattern: wtf8.String(strings.Repeat("q", 50000) + "a"),
			input:   wtf8.String(strings.Repeat("q", 100000)),
			want:    nil,
		},
		{
			name:    "key0_match_mixed_case",
			pattern: wtf8.String(strings.Repeat("q", 1000) + "a"),
			input:   wtf8.String(strings.Repeat("q", 500) + strings.Repeat("Q", 1000) + "A"),
			want:    []int{500, 1501},
		},
		{
			name:    "nonzero_key_match",
			pattern: wtf8.String(strings.Repeat("a", 1000) + "q"),
			input:   wtf8.String(strings.Repeat("a", 999) + strings.Repeat("q", 100) + strings.Repeat("A", 1000) + "Q"),
			want:    []int{1099, 2100},
		},
		{
			name:    "nonletter_key_match",
			pattern: wtf8.String(strings.Repeat("a", 200) + "!"),
			input:   wtf8.String(strings.Repeat("!", 200) + strings.Repeat("A", 200) + "!"),
			want:    []int{200, 401},
		},
		{
			name:    "periodic_overlap",
			pattern: wtf8.String(strings.Repeat("abac", 20) + "d"),
			input:   wtf8.String(strings.Repeat("ABAC", 19) + "ab" + strings.Repeat("AbAc", 20) + "D"),
			want:    []int{78, 159},
		},
		{
			name:    "prefix_with_suffix_regex",
			pattern: wtf8.String(strings.Repeat("q", 500) + `a\d+`),
			input:   wtf8.String(strings.Repeat("q", 1000) + strings.Repeat("Q", 500) + "A42"),
			want:    []int{1000, 1503},
		},
	}
	var m regexp.Matcher
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			re := mustCompile(t, tc.pattern, "i")
			got := mustMatch(t, re, nil, &m, tc.input, 0)
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}

	// Verify polling during KMP fallback on a long subject.
	re := mustCompile(t, wtf8.String(strings.Repeat("q", 1000)+"a"), "i")
	longInput := wtf8.String(strings.Repeat("q", 1<<19))
	p := &countPoller{}
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(stop); !ok {
					panic(r)
				}
			}
		}()
		_, _ = re.Match(p, &m, longInput, 0)
	}()
	if p.n != 1 {
		t.Errorf("KMP fallback: Poll called %d times, want 1", p.n)
	}
}

func TestNamedGroupMetadata(t *testing.T) {
	reNone := mustCompile(t, `(a)(b)`, "")
	if reNone.HasDuplicateNames() {
		t.Errorf("reNone.HasDuplicateNames() = true, want false")
	}
	if len(reNone.Names()) != 0 {
		t.Errorf("reNone.Names() = %v, want empty", reNone.Names())
	}
	if got := reNone.GroupIndices("a"); got != nil {
		t.Errorf("reNone.GroupIndices(a) = %v, want nil", got)
	}

	reUnique := mustCompile(t, `(?<a>x)(b)(?<c>y)`, "")
	if reUnique.HasDuplicateNames() {
		t.Errorf("reUnique.HasDuplicateNames() = true, want false")
	}
	if got := reUnique.GroupIndices("a"); !slices.Equal(got, []int{1}) {
		t.Errorf("reUnique.GroupIndices(a) = %v, want [1]", got)
	}
	if got := reUnique.GroupIndices("c"); !slices.Equal(got, []int{3}) {
		t.Errorf("reUnique.GroupIndices(c) = %v, want [3]", got)
	}
	if got := reUnique.GroupIndices("b"); got != nil {
		t.Errorf("reUnique.GroupIndices(b) = %v, want nil", got)
	}

	reDup := mustCompile(t, `(?:(?<x>a)|(?<x>b))(?<y>c)`, "")
	if !reDup.HasDuplicateNames() {
		t.Errorf("reDup.HasDuplicateNames() = false, want true")
	}
	if got := reDup.GroupIndices("x"); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("reDup.GroupIndices(x) = %v, want [1 2]", got)
	}
	if got := reDup.GroupIndices("y"); !slices.Equal(got, []int{3}) {
		t.Errorf("reDup.GroupIndices(y) = %v, want [3]", got)
	}
}

func TestStringPropertyCache(t *testing.T) {
	const family = "\U0001F468\u200d\U0001F469\u200d\U0001F467"
	const keycap = "1\ufe0f\u20e3"
	patterns := []struct {
		pattern wtf8.String
		flags   wtf8.String
		input   wtf8.String
		want    []int
	}{
		{`^\p{RGI_Emoji}$`, "v", family, []int{0, 8}},
		{`^[\p{RGI_Emoji}]$`, "v", family, []int{0, 8}},
		{`^\p{RGI_Emoji}$`, "iv", family, []int{0, 8}},
		{`^\p{Emoji_Keycap_Sequence}$`, "v", keycap, []int{0, 3}},
		{`^\p{RGI_Emoji}$`, "v", "a", nil},
	}

	// Run repeatedly and concurrently to verify cache determinism, immutability, and race safety.
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			var m regexp.Matcher
			for range 3 {
				for _, tc := range patterns {
					re := mustCompile(t, tc.pattern, tc.flags)
					got := mustMatch(t, re, nil, &m, tc.input, 0)
					if !slices.Equal(got, tc.want) {
						t.Errorf("/%s/%s on %q: got %v, want %v", tc.pattern, tc.flags, tc.input, got, tc.want)
					}
				}
			}
		})
	}
	wg.Wait()
}

func TestMatchOutOfRangeStart(t *testing.T) {
	re := mustCompile(t, "$", "")
	var m regexp.Matcher
	for _, input := range []wtf8.String{"abc", "α😀"} {
		n := wtf8.Len(nil, input)
		for _, start := range []int{-10, -1, n + 1, n + 100} {
			if got := mustMatch(t, re, nil, &m, input, start); got != nil {
				t.Errorf("Match(%q, %d) = %v, want nil", input, start, got)
			}
			if got := mustFind(t, re, nil, &m, input, start); got != nil {
				t.Errorf("Find(%q, %d) = %v, want nil", input, start, got)
			}
		}
	}
}

func TestNestedQuantifiersWidthMemoizedAndPolled(t *testing.T) {
	// Deeply nested quantifiers wrapping a wide alternation must compile in linear time
	// without quadratic re-traversal of width(n).
	// The depth stays within the nesting limit on GOARCH=wasm.
	const depth = 300
	var b strings.Builder
	for range depth {
		b.WriteString("(?:")
	}
	b.WriteString("a")
	for range 500 {
		b.WriteString("|b")
	}
	for range depth {
		b.WriteString(")+")
	}
	re, err := regexp.Compile(nil, wtf8.String(b.String()), 0)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	var m regexp.Matcher
	if got := mustMatch(t, re, nil, &m, "a", 0); !slices.Equal(got, []int{0, 1}) {
		t.Errorf("Match(\"a\") = %v, want [0 1]", got)
	}
}

func TestFirstSetSkipsAfterAnyAndPolls(t *testing.T) {
	// Many large Unicode classes after an "any" branch (lookahead) or in an optional sequence
	// should compile cleanly and invoke poll proportionally.
	pat := wtf8.String(`(?:(?=a)|` + strings.Repeat(`\p{L}|`, 40) + `z)`)
	re, err := regexp.Compile(nil, pat, regexp.FlagUnicode)
	if err != nil {
		t.Fatalf("Compile(alt) failed: %v", err)
	}
	var m regexp.Matcher
	if got := mustMatch(t, re, nil, &m, "a", 0); !slices.Equal(got, []int{0, 0}) {
		t.Errorf("Match(\"a\") = %v, want [0 0]", got)
	}

	seqPat := wtf8.String(strings.Repeat(`\p{L}?`, 200))
	var p tickPoller
	if _, err := regexp.Compile(&p, seqPat, regexp.FlagUnicode); err != nil {
		t.Fatalf("Compile(seq) failed: %v", err)
	}
	if p.n < 4 {
		t.Errorf("Compile(seq) polls = %d, want at least 4", p.n)
	}
}

func TestClassEscapeCaseFold(t *testing.T) {
	tests := []struct {
		pattern wtf8.String
		flags   wtf8.String
		input   wtf8.String
		want    []int
	}{
		// \D with /i.
		{pattern: `^\D$`, flags: "i", input: "a", want: []int{0, 1}},
		{pattern: `^\D$`, flags: "i", input: "ſ", want: []int{0, 1}},
		{pattern: `^\D$`, flags: "i", input: "0", want: nil},
		{pattern: `^\D$`, flags: "iu", input: "9", want: nil},
		{pattern: `^\D$`, flags: "iu", input: "K", want: []int{0, 1}},
		// \W with /iu vs /i.
		{pattern: `^\W$`, flags: "iu", input: "a", want: nil},
		{pattern: `^\W$`, flags: "iu", input: "A", want: nil},
		{pattern: `^\W$`, flags: "iu", input: "_", want: nil},
		{pattern: `^\W$`, flags: "iu", input: "ſ", want: nil},
		{pattern: `^\W$`, flags: "iu", input: "K", want: nil},
		{pattern: `^\W$`, flags: "iu", input: "-", want: []int{0, 1}},
		{pattern: `^\W$`, flags: "i", input: "ſ", want: []int{0, 1}},
		{pattern: `^\W$`, flags: "i", input: "K", want: []int{0, 1}},
		{pattern: `^\W$`, flags: "i", input: "a", want: nil},
		// \P{Ll} under /ui vs /vi vs [^\P{Ll}]/ui.
		// U+0138 ('ĸ') is in Ll and has no simple case-folding partner outside Ll.
		{pattern: `^\P{Ll}$`, flags: "ui", input: "a", want: []int{0, 1}},
		{pattern: `^\P{Ll}$`, flags: "ui", input: "A", want: []int{0, 1}},
		{pattern: `^\P{Ll}$`, flags: "ui", input: "0", want: []int{0, 1}},
		{pattern: `^\P{Ll}$`, flags: "ui", input: "\u0138", want: nil},
		{pattern: `^\P{Ll}$`, flags: "vi", input: "a", want: nil},
		{pattern: `^\P{Ll}$`, flags: "vi", input: "A", want: nil},
		{pattern: `^\P{Ll}$`, flags: "vi", input: "\u0138", want: nil},
		{pattern: `^\P{Ll}$`, flags: "vi", input: "0", want: []int{0, 1}},
		{pattern: `^[^\P{Ll}]$`, flags: "ui", input: "a", want: nil},
		{pattern: `^[^\P{Ll}]$`, flags: "ui", input: "A", want: nil},
		{pattern: `^[^\P{Ll}]$`, flags: "ui", input: "0", want: nil},
		{pattern: `^[^\P{Ll}]$`, flags: "ui", input: "\u0138", want: []int{0, 1}},
		{pattern: `^[\P{Ll}]$`, flags: "ui", input: "a", want: []int{0, 1}},
		{pattern: `^[\P{Ll}]$`, flags: "vi", input: "a", want: nil},
		{pattern: `^[\P{Ll}]$`, flags: "vi", input: "0", want: []int{0, 1}},
		{pattern: `^[^\P{Ll}]$`, flags: "vi", input: "a", want: []int{0, 1}},
		{pattern: `^[^\P{Ll}]$`, flags: "vi", input: "A", want: []int{0, 1}},
		{pattern: `^[^\P{Ll}]$`, flags: "vi", input: "0", want: nil},
		// [\D]/vi and combined complemented classes.
		{pattern: `^[\D]$`, flags: "vi", input: "a", want: []int{0, 1}},
		{pattern: `^[\D]$`, flags: "vi", input: "ſ", want: []int{0, 1}},
		{pattern: `^[\D]$`, flags: "vi", input: "0", want: nil},
		{pattern: `^[\D\S\W]$`, flags: "vi", input: "0", want: []int{0, 1}},
		{pattern: `^[\D\S\W]$`, flags: "iu", input: " ", want: []int{0, 1}},
		{pattern: `^[^\W]$`, flags: "iu", input: "K", want: []int{0, 1}},
		{pattern: `^[^\W]$`, flags: "iu", input: "-", want: nil},
		// Modifiers toggling IgnoreCase locally.
		{pattern: `^(?-i:\W)$`, flags: "iu", input: "K", want: []int{0, 1}},
		{pattern: `^(?i:\W)$`, flags: "u", input: "K", want: nil},
		{pattern: `^(?-i:\P{Ll})$`, flags: "vi", input: "A", want: []int{0, 1}},
		{pattern: `^(?-i:\P{Ll})$`, flags: "vi", input: "a", want: nil},
		{pattern: `^(?i:\P{Ll})$`, flags: "v", input: "A", want: nil},
	}
	var m regexp.Matcher
	for _, tc := range tests {
		re := mustCompile(t, tc.pattern, tc.flags)
		got := mustMatch(t, re, nil, &m, tc.input, 0)
		if !slices.Equal(got, tc.want) {
			t.Errorf("/%s/%s on %q: got %v, want %v", tc.pattern, tc.flags, tc.input, got, tc.want)
		}
	}
}

func TestDefaultMaxStackLargeMatch(t *testing.T) {
	re := mustCompile(t, `^(.|\n)*x`, "")
	// 400,000 characters exceeds the former 1<<20 cap (~259k) and fits in 2<<20 (~518k).
	input := wtf8.String(strings.Repeat("ab", 200000) + "x")
	var m regexp.Matcher
	got := mustMatch(t, re, nil, &m, input, 0)
	if !slices.Equal(got, []int{0, 400001, 399999, 400000}) {
		t.Errorf("got %v, want [0 400001 399999 400000]", got)
	}

	// Lowering MaxStack on a reused Matcher must still enforce the smaller limit.
	m.MaxStack = 100
	_, err := re.Match(nil, &m, wtf8.String(strings.Repeat("a", 500)+"x"), 0)
	if !errors.Is(err, regexp.ErrStackOverflow) {
		t.Errorf("reused Matcher with lowered MaxStack: err = %v, want ErrStackOverflow", err)
	}
}

func matchRecoverOverflow(poller poll.Poller, re *regexp.Regexp, m *regexp.Matcher, s wtf8.String, start int) (got []int, overflow, stopped bool) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(stop); ok {
				stopped = true
				return
			}
			panic(r)
		}
	}()
	caps, err := re.Match(poller, m, s, start)
	if errors.Is(err, regexp.ErrStackOverflow) {
		return nil, true, false
	}
	if err != nil {
		panic(err)
	}
	return slices.Clone(caps), false, false
}

func TestMaxStackGrowthAndOverflow(t *testing.T) {
	t.Run("clamp doubled capacity", func(t *testing.T) {
		re := mustCompile(t, `^(.|\n)*x`, "")
		// 19 chars need ~76 frames: initial 64 doubles to 128, clamped to MaxStack=100.
		var m regexp.Matcher
		m.MaxStack = 100
		got, overflow, _ := matchRecoverOverflow(nil, re, &m, wtf8.String(strings.Repeat("a", 19)+"x"), 0)
		if overflow {
			t.Errorf("unexpected ErrStackOverflow")
		}
		if !slices.Equal(got, []int{0, 20, 18, 19}) {
			t.Errorf("got %v, want [0 20 18 19]", got)
		}
	})

	t.Run("repEnd two-frame growth and overflow", func(t *testing.T) {
		// 60 outer captures plus repStart's 2 regs and the alternation's choice frame put
		// len(stack) at 63 when repEnd splices 2 frames (63+2 > 64).
		pat := wtf8.String(strings.Repeat("(", 60) + `(?:|a){2,}x` + strings.Repeat(")", 60))
		re := mustCompile(t, pat, "")

		var m regexp.Matcher
		m.MaxStack = 150
		got, overflow, _ := matchRecoverOverflow(nil, re, &m, "x", 0)
		if overflow {
			t.Errorf("repEnd growth with MaxStack=150: unexpected ErrStackOverflow")
		}
		if len(got) < 2 || got[0] != 0 || got[1] != 1 {
			t.Errorf("repEnd growth with MaxStack=150: got %v, want match [0 1 ...]", got)
		}

		// With MaxStack=64, len(stack) reaches 63 before repEnd needs 2 frames (65 > 64).
		var mOver regexp.Matcher
		mOver.MaxStack = 64
		_, overflow, _ = matchRecoverOverflow(nil, re, &mOver, "x", 0)
		if !overflow {
			t.Errorf("repEnd with MaxStack=64: did not panic with ErrStackOverflow")
		}
	})

	t.Run("overflow from setCap", func(t *testing.T) {
		pat := wtf8.String(strings.Repeat("(", 65) + "a" + strings.Repeat(")", 65))
		re := mustCompile(t, pat, "")
		var m regexp.Matcher
		m.MaxStack = 64
		_, overflow, _ := matchRecoverOverflow(nil, re, &m, "a", 0)
		if !overflow {
			t.Errorf("setCap overflow: did not panic with ErrStackOverflow")
		}
	})

	t.Run("overflow from setReg", func(t *testing.T) {
		pat := wtf8.String(strings.Repeat("(?:", 33) + "a" + strings.Repeat("){1,2}", 33))
		re := mustCompile(t, pat, "")
		var m regexp.Matcher
		m.MaxStack = 64
		_, overflow, _ := matchRecoverOverflow(nil, re, &m, "a", 0)
		if !overflow {
			t.Errorf("setReg overflow: did not panic with ErrStackOverflow")
		}
	})

	t.Run("clamp reused stack in non-ASCII run", func(t *testing.T) {
		re := mustCompile(t, `^(.|\n)*x`, "")
		input := wtf8.String("é" + strings.Repeat("a", 200) + "x")
		var m regexp.Matcher
		got, overflow, _ := matchRecoverOverflow(nil, re, &m, input, 0)
		if overflow {
			t.Fatalf("initial non-ASCII match: unexpected ErrStackOverflow")
		}
		if !slices.Equal(got, []int{0, 202, 200, 201}) {
			t.Errorf("initial non-ASCII match: got %v, want [0 202 200 201]", got)
		}

		m.MaxStack = 100
		_, overflow, _ = matchRecoverOverflow(nil, re, &m, input, 0)
		if !overflow {
			t.Errorf("reused Matcher non-ASCII match with MaxStack=100: did not panic with ErrStackOverflow")
		}
	})
}

// FuzzMaxStack compares matching with the default MaxStack against a smaller MaxStack on a
// reused Matcher, and checks that a subsequent default-limit match reproduces the first result.
func FuzzMaxStack(f *testing.F) {
	atoms := []string{"a", "b", "ab", "abc", "x", "xyz", "1", ".", `\d`, `\w`, `\s`, "[ab]", "[^a]", "(a)", "(ab|b)", "(?:a|bc)", "a*", "b+", "a?", ".*", ".*?", ".{2}", `\d{1,3}`, "b{2,}", "(a|)", "^", "$", `\b`, "(?=b)", "(?!a)", "(?<=a)", "(?<!b)", `\1`, "é", "😀", `\uD83D`, `\uDE00`, "(?:ab){1,2}", "a{0,2}", "(x)?", "(?:)", "[a-c]{2,}", "日本", "(?<n>b)", `\k<n>`, "(?i:b)", `[\q{ab|c}]`}
	inputs := []string{"", "a", "abc", "aabbcc", "xabcabcx", "ababab", "aaa bbb ccc abc", "x1 xyz 12 xyz9", "é日本ab😀abc", "\x01ab\x02c\x01\x02", "ccab\nabcc", "xxabab日本abc", "ABCabcAbC xYz"}
	seed := uint32(1)
	rnd := func(n int) int {
		seed = seed*1103515245 + 12345
		return int(seed>>8) % n
	}
	for range 300 {
		var p strings.Builder
		for range 1 + rnd(5) {
			p.WriteString(atoms[rnd(len(atoms))])
			if rnd(8) == 0 {
				p.WriteString("|")
			}
		}
		f.Add(p.String(), inputs[rnd(len(inputs))], uint16(8+rnd(4089)))
	}
	f.Add(`^(.|\n)*x`, "é"+strings.Repeat("a", 80)+"x", uint16(64))
	f.Add(`(?:|a){3,}x`, "aaax", uint16(8))
	f.Add(strings.Repeat("(", 20)+"a"+strings.Repeat(")", 20), "a", uint16(16))
	flagSets := []wtf8.String{"", "i", "m", "s", "u", "v"}
	f.Fuzz(func(t *testing.T, pattern, input string, smallLimit uint16) {
		p := wtf8.FromValidUTF8(nil, pattern)
		var us []uint16
		for _, r := range input {
			switch r {
			case 1:
				us = append(us, 0xD83D)
			case 2:
				us = append(us, 0xDE00)
			default:
				if r >= 0x10000 {
					r -= 0x10000
					us = append(us, uint16(0xD800+r>>10), uint16(0xDC00+r&0x3FF))
				} else {
					us = append(us, uint16(r))
				}
			}
		}
		s := wtf8.FromUTF16(us)
		limit := 8 + int(smallLimit)%4089
		poller := &stopAtPoller{n: 1 << 10}
		var m regexp.Matcher
		for _, flags := range flagSets {
			fl, err := regexp.ParseFlags(flags)
			if err != nil {
				t.Fatal(err)
			}
			re, err := regexp.Compile(nil, p, fl)
			if err != nil {
				continue
			}
			for start := 0; start <= len(us); start++ {
				m.MaxStack = 0
				first, overflow1, stopped1 := matchRecoverOverflow(poller, re, &m, s, start)
				if stopped1 {
					t.Skip("too slow")
				}
				if overflow1 {
					continue
				}

				m.MaxStack = limit
				second, overflow2, stopped2 := matchRecoverOverflow(poller, re, &m, s, start)
				if stopped2 {
					t.Skip("too slow")
				}
				if !overflow2 && !slices.Equal(second, first) {
					t.Errorf("MaxStack=%d /%s/%s on %q from %d: got %v, want %v", limit, pattern, flags, input, start, second, first)
				}

				m.MaxStack = 0
				third, overflow3, stopped3 := matchRecoverOverflow(poller, re, &m, s, start)
				if stopped3 {
					t.Skip("too slow")
				}
				if overflow3 || !slices.Equal(third, first) {
					t.Errorf("reused default MaxStack after %d /%s/%s on %q from %d: overflow=%v got %v, want %v", limit, pattern, flags, input, start, overflow3, third, first)
				}
			}
		}
	})
}

func TestStarMaxInt32Limit(t *testing.T) {
	var m regexp.Matcher
	for _, tc := range []struct {
		pattern wtf8.String
		input   wtf8.String
		want    []int
	}{
		{
			pattern: `b[^x]{0,2147483647}`,
			input:   "ba",
			want:    []int{0, 2},
		},
		{
			pattern: `b[\s\S]{0,2147483647}a`,
			input:   "ba",
			want:    []int{0, 2},
		},
		{
			pattern: `ba{0,2147483647}`,
			input:   "ba",
			want:    []int{0, 2},
		},
	} {
		re := mustCompile(t, tc.pattern, "")
		got := mustMatch(t, re, nil, &m, tc.input, 0)
		if !slices.Equal(got, tc.want) {
			t.Errorf("/%s/ on %q: got %v, want %v", tc.pattern, tc.input, got, tc.want)
		}
	}
}

func TestFoldedLiteralRuns(t *testing.T) {
	const n = 1 << 16
	// A supplementary character crosses the parser page boundary in non-Unicode mode.
	prefix := strings.Repeat("a", n-1)
	re := mustCompile(t, wtf8.String("(?<="+prefix+"😀)bC"), "i")
	var m regexp.Matcher
	if got := mustMatch(t, re, nil, &m, wtf8.String(prefix+"😀Bc"), 0); !slices.Equal(got, []int{n + 1, n + 3}) {
		t.Errorf("lookbehind: %v", got)
	}
	re = mustCompile(t, "^(?:ks)+$", "iu")
	if got := mustMatch(t, re, nil, &m, "KſKS", 0); !slices.Equal(got, []int{0, 4}) {
		t.Errorf("Unicode fold: %v", got)
	}
}

func TestUnicodeSetsStringPropertyLimit(t *testing.T) {
	// A single \p{RGI_Emoji} compiles and matches multi-rune emoji sequences.
	re := mustCompile(t, `\p{RGI_Emoji}`, "v")
	var m regexp.Matcher
	if got := mustMatch(t, re, nil, &m, "a\U0001F469\u200D\U0001F4BBb", 0); !slices.Equal(got, []int{1, 6}) {
		t.Errorf("Match(RGI_Emoji) = %v, want [1 6]", got)
	}
	// Repeating \p{RGI_Emoji} past the node/instruction limit fails cleanly with a syntax error
	// in both Validate and Compile.
	pat := wtf8.String(strings.Repeat(`\p{RGI_Emoji}`, 200))
	vErr := regexp.Validate(nil, pat, "v")
	_, cErr := regexp.Compile(nil, pat, regexp.FlagUnicodeSets)
	if !errors.Is(cErr, regexp.ErrSyntax) {
		t.Errorf("Compile(repeated RGI_Emoji) error = %v, want ErrSyntax", cErr)
	}
	if !sameError(vErr, cErr) {
		t.Errorf("repeated RGI_Emoji parity: Validate=%v, Compile=%v", vErr, cErr)
	}
}

func TestValidateCompileSizeParity(t *testing.T) {
	tests := []struct {
		name    string
		pattern wtf8.String
		flags   wtf8.String
		wantErr bool
	}{
		{
			name:    "repeated RGI_Emoji",
			pattern: wtf8.String(strings.Repeat(`\p{RGI_Emoji}`, 200)),
			flags:   "v",
			wantErr: true,
		},
		{
			name:    "repeated RGI_Emoji in lookbehind",
			pattern: wtf8.String(`(?<=` + strings.Repeat(`\p{RGI_Emoji}`, 80) + `)`),
			flags:   "v",
			wantErr: true,
		},
		{
			name:    "repeated class string union",
			pattern: wtf8.String(strings.Repeat(`[\p{RGI_Emoji}\q{ab}]`, 200)),
			flags:   "v",
			wantErr: true,
		},
		{
			name:    "repeated class string subtraction empties strings",
			pattern: wtf8.String(strings.Repeat(`[\p{RGI_Emoji}--\p{RGI_Emoji}]`, 200)),
			flags:   "v",
			wantErr: false,
		},
		{
			name:    "oversized alternation",
			pattern: wtf8.String(strings.Repeat("a|", 200000) + "a"),
			flags:   "",
			wantErr: true,
		},
		{
			name:    "oversized quantifiers",
			pattern: wtf8.String(strings.Repeat("a*", 150000)),
			flags:   "",
			wantErr: true,
		},
		{
			name:    "oversized lookbehind literal",
			pattern: wtf8.String("(?<=" + strings.Repeat("a", 600000) + ")"),
			flags:   "",
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, err := regexp.ParseFlags(tc.flags)
			if err != nil {
				t.Fatalf("ParseFlags(%q): %v", tc.flags, err)
			}
			vErr := regexp.Validate(nil, tc.pattern, tc.flags)
			_, cErr := regexp.Compile(nil, tc.pattern, f)
			if tc.wantErr {
				if !errors.Is(cErr, regexp.ErrSyntax) {
					t.Errorf("Compile error = %v, want ErrSyntax", cErr)
				}
			} else if cErr != nil {
				t.Errorf("Compile error = %v, want nil", cErr)
			}
			if !sameError(vErr, cErr) {
				t.Errorf("parity mismatch: Validate=%v, Compile=%v", vErr, cErr)
			}
		})
	}
}

func TestClassCompactionAllocations(t *testing.T) {
	allocs := func(n int) float64 {
		pattern := wtf8.String("[" + strings.Repeat("a", n))
		return testing.AllocsPerRun(1, func() {
			if _, err := regexp.Compile(nil, pattern, 0); err == nil {
				t.Error("unterminated class compiled successfully")
			}
		})
	}
	if small, large := allocs(16<<10), allocs(8<<20); large > small+1 {
		t.Errorf("growing a repeated class increased allocations from %v to %v", small, large)
	}
}

func TestRepeatedClassPropertyCompactionAndPoll(t *testing.T) {
	for _, flags := range []regexp.Flags{regexp.FlagUnicode, regexp.FlagUnicodeSets} {
		pat := wtf8.String("[" + strings.Repeat(`\p{CWCM}`, 2000) + "]")
		var p tickPoller
		re, err := regexp.Compile(&p, pat, flags)
		if err != nil {
			t.Fatalf("Compile(flags=%s) failed: %v", flags, err)
		}
		if p.n == 0 {
			t.Errorf("Compile(flags=%s) polls = 0, want > 0", flags)
		}
		var m regexp.Matcher
		if got := mustMatch(t, re, nil, &m, "a", 0); !slices.Equal(got, []int{0, 1}) {
			t.Errorf("Match(flags=%s, \"a\") = %v, want [0 1]", flags, got)
		}
		if got := mustMatch(t, re, nil, &m, "0", 0); got != nil {
			t.Errorf("Match(flags=%s, \"0\") = %v, want nil", flags, got)
		}

		// Verify cancellation stops compilation promptly.
		stop := errors.New("stop-class-compile")
		var cp cancelPoller
		cp.limit = 2
		cp.err = stop
		var got any
		func() {
			defer func() { got = recover() }()
			_, _ = regexp.Compile(&cp, pat, flags)
		}()
		if got != stop {
			t.Errorf("Compile(flags=%s) cancel recover = %v, want %v", flags, got, stop)
		}
	}
}

type cancelPoller struct {
	n     int
	limit int
	err   error
}

func (p *cancelPoller) Poll() {
	p.n++
	if p.n >= p.limit {
		panic(p.err)
	}
}

func TestRegexpByteSize(t *testing.T) {
	pat := wtf8.String(strings.Repeat(`(\p{L}|\p{N})`, 30))
	re := mustCompile(t, pat, "u")
	if got := re.ByteSize(); got <= len(pat)*10 {
		t.Errorf("ByteSize(len=%d) = %d, want > %d", len(pat), got, len(pat)*10)
	}
}

func TestMatcherReleaseClearsPollerAndCaps(t *testing.T) {
	var m regexp.Matcher

	// 1. Verify poller is cleared after match so a dropped poller (e.g. ExecutionContext) is collected.
	// Pad past Go's tiny-allocator threshold so weak.Make does not share a slot with
	// small pointer-free slices retained by Matcher (e.g. caps/out on 32-bit platforms).
	type paddedPoller struct {
		tickPoller
		_ [32]byte
	}
	var wp weak.Pointer[paddedPoller]
	func() {
		p := new(paddedPoller)
		wp = weak.Make(p)
		re := mustCompile(t, "abc", "")
		if got := mustMatch(t, re, p, &m, "xyzabc", 0); got == nil {
			t.Fatal("expected match")
		}
	}()
	var collected bool
	for range 30 {
		runtime.GC()
		if wp.Value() == nil {
			collected = true
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !collected {
		t.Error("Matcher retained poller after Match returned")
	}

	// 2. Verify oversized capture/reg/lookaround slices are dropped after a non-match
	// and after a subsequent small match.
	bigPat := wtf8.String(strings.Repeat("(a)", 300) + "z")
	bigRe := mustCompile(t, bigPat, "")
	// Non-match: release(false) drops caps/out/capsLow immediately.
	if got := mustMatch(t, bigRe, nil, &m, wtf8.String(strings.Repeat("a", 300)), 0); got != nil {
		t.Fatal("expected non-match")
	}
	_, capsCap, outCap, orderCap, capsLowCap, regsCap, looksCap := regexp.MatcherCapacitiesForTest(&m)
	if capsCap > regexp.MaxIdleCapturesForTest || outCap > regexp.MaxIdleCapturesForTest ||
		orderCap > regexp.MaxIdleCapturesForTest || capsLowCap > regexp.MaxIdleCapturesForTest ||
		regsCap > regexp.MaxIdleRegsForTest || looksCap > regexp.MaxIdleLooksForTest {
		t.Errorf("oversized capacities after non-match: caps=%d out=%d order=%d capsLow=%d regs=%d looks=%d",
			capsCap, outCap, orderCap, capsLowCap, regsCap, looksCap)
	}

	// Match with >300 captures, verify Span works, then run a small match and verify caps shrink.
	if got := mustMatch(t, bigRe, nil, &m, wtf8.String(strings.Repeat("a", 300)+"z"), 0); got == nil {
		t.Fatal("expected match")
	}
	if start, end := m.Span(300); start.Byte != 299 || end.Byte != 300 {
		t.Errorf("Span(300) = (%v, %v), want (299, 300)", start, end)
	}
	smallRe := mustCompile(t, "a", "")
	if got := mustMatch(t, smallRe, nil, &m, "a", 0); got == nil {
		t.Fatal("expected small match")
	}
	_, capsCap, outCap, orderCap, capsLowCap, regsCap, looksCap = regexp.MatcherCapacitiesForTest(&m)
	if capsCap > regexp.MaxIdleCapturesForTest || outCap > regexp.MaxIdleCapturesForTest ||
		orderCap > regexp.MaxIdleCapturesForTest || capsLowCap > regexp.MaxIdleCapturesForTest ||
		regsCap > regexp.MaxIdleRegsForTest || looksCap > regexp.MaxIdleLooksForTest {
		t.Errorf("oversized capacities after small match: caps=%d out=%d order=%d capsLow=%d regs=%d looks=%d",
			capsCap, outCap, orderCap, capsLowCap, regsCap, looksCap)
	}
	runtime.KeepAlive(&m)
}

func TestUnicodeSetsRepeatedSubtractAndWholeLiteral(t *testing.T) {
	pat := wtf8.String(`[\p{RGI_Emoji}` + strings.Repeat("--a", 200) + `]`)
	if err := regexp.Validate(nil, pat, "v"); err != nil {
		t.Fatalf("Validate(%q) failed: %v", pat[:32], err)
	}
	re := mustCompile(t, pat, "v")
	var m regexp.Matcher
	if got := mustMatch(t, re, nil, &m, "😀", 0); !slices.Equal(got, []int{0, 2}) {
		t.Errorf("Match emoji = %v, want [0 2]", got)
	}

	// Huge plain ASCII literal pattern (> 1 MiB) should report WholeLiteral without rescanning UTF-8.
	bigLit := wtf8.String(strings.Repeat("a", (1<<20)+16))
	bigRe := mustCompile(t, bigLit, "")
	if got, ok := bigRe.WholeLiteral(); !ok || len(got) != len(bigLit) {
		t.Errorf("WholeLiteral(bigLit) = (len=%d, %v), want (len=%d, true)", len(got), ok, len(bigLit))
	}
}
