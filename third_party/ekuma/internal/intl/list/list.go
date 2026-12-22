// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package list formats lists as Intl.ListFormat does.
package list

import (
	"math"
	"strings"
	"unicode"

	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/unicode/cldr"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// part is a part of a formatted list.
type part struct {
	// Type is "element" or "literal".
	Type  string
	Value wtf8.String
	// Index is the input list index for "element" parts, or -1 for "literal" parts.
	Index int
}

// splitPat is a pre-split pattern with {0} followed by {1} as its only placeables.
type splitPat struct {
	pre, mid, post string
	ok             bool
}

// Formatter formats lists of a locale, type and style.
type Formatter struct {
	start, middle, end, pair          string
	startSplit, middleSplit, endSplit splitPat
	pairSplit                         splitPat
	// language is the language subtag of the locale of the patterns.
	language string
}

// NewFormatter returns a formatter for the CLDR locale l, the type ("conjunction",
// "disjunction" or "unit") and the style ("long", "short" or "narrow").
func NewFormatter(l locale.CLDR, typ, style string) *Formatter {
	var typeCode string
	switch typ {
	case "conjunction":
		typeCode = "c"
	case "disjunction":
		typeCode = "d"
	case "unit":
		typeCode = "u"
	}
	prefix := typeCode + style[:1]
	get := func(k string) string {
		v, _ := locale.LookupField(cldr.ListPatterns, l, prefix+k)
		return v
	}
	lang, _, _ := strings.Cut(string(l), "-")
	start := get("s")
	middle := get("m")
	end := get("e")
	pair := get("2")
	return &Formatter{
		start:       start,
		middle:      middle,
		end:         end,
		pair:        pair,
		startSplit:  makeSplitPattern(start),
		middleSplit: makeSplitPattern(middle),
		endSplit:    makeSplitPattern(end),
		pairSplit:   makeSplitPattern(pair),
		language:    lang,
	}
}

// listPollInterval is the number of list items between interruption checks.
const listPollInterval = 1 << 13

func initialPartsCap(n int) int {
	// Most patterns emit an element and a separator per item.
	if n > listPollInterval {
		return 2 * listPollInterval
	}
	return 2*n - 1
}

// Format implements CreatePartsFromList, calling poller periodically over long lists.
func (f *Formatter) Format(poller poll.Poller, list []wtf8.String) []part {
	parts, _ := f.FormatLimited(poller, list, math.MaxInt)
	return parts
}

// FormatLimited is [Formatter.Format] bounded to at most maxParts parts.
// It reports false when maxParts is exceeded.
func (f *Formatter) FormatLimited(poller poll.Poller, list []wtf8.String, maxParts int) ([]part, bool) {
	if maxParts < 0 {
		return nil, false
	}
	if len(list) == 0 {
		return nil, true
	}
	if maxParts == 0 {
		return nil, false
	}
	switch len(list) {
	case 1:
		return []part{
			{
				Type:  "element",
				Value: list[0],
				Index: 0,
			},
		}, true
	case 2:
		p, sp := f.contextualSplit(f.pair, f.pairSplit, list[1])
		var parts []part
		if sp.ok {
			parts = make([]part, 0, 5)
			parts = appendLiteral(parts, sp.pre)
			parts = append(parts, part{
				Type:  "element",
				Value: list[0],
				Index: 0,
			})
			parts = appendLiteral(parts, sp.mid)
			parts = append(parts, part{
				Type:  "element",
				Value: list[1],
				Index: 1,
			})
			parts = appendLiteral(parts, sp.post)
		} else {
			parts = deconstruct(p, []part{
				{
					Type:  "element",
					Value: list[0],
					Index: 0,
				},
			}, []part{
				{
					Type:  "element",
					Value: list[1],
					Index: 1,
				},
			})
		}
		if len(parts) > maxParts {
			return nil, false
		}
		return parts, true
	}
	endPat, endSp := f.contextualSplit(f.end, f.endSplit, list[len(list)-1])
	// Each pattern nests the parts of the elements after i in its {1}. When {0} comes first in
	// every pattern, the parts are written from the front, and the ends of the patterns after
	// the last element.
	if !f.startSplit.ok || !f.middleSplit.ok || !endSp.ok {
		return f.formatNested(poller, list, endPat, maxParts)
	}
	if len(list) > maxParts {
		return nil, false
	}
	capHint := min(initialPartsCap(len(list)), maxParts)
	parts := make([]part, 0, capHint)
	last := len(list) - 1
	for i := range last {
		if poller != nil && i > 0 && i&(listPollInterval-1) == 0 {
			poller.Poll()
		}
		var sp splitPat
		switch {
		case i == 0:
			sp = f.startSplit
		case i < last-1:
			sp = f.middleSplit
		default:
			sp = endSp
		}
		parts = appendLiteral(parts, sp.pre)
		parts = append(parts, part{
			Type:  "element",
			Value: list[i],
			Index: i,
		})
		parts = appendLiteral(parts, sp.mid)
		if len(parts) > maxParts {
			return nil, false
		}
	}
	parts = append(parts, part{
		Type:  "element",
		Value: list[last],
		Index: last,
	})
	parts = appendLiteral(parts, endSp.post)
	if len(parts) > maxParts {
		return nil, false
	}
	if f.middleSplit.post != "" {
		for i := range len(list) - 3 {
			if poller != nil && i > 0 && i&(listPollInterval-1) == 0 {
				poller.Poll()
			}
			parts = appendLiteral(parts, f.middleSplit.post)
			if len(parts) > maxParts {
				return nil, false
			}
		}
	}
	parts = appendLiteral(parts, f.startSplit.post)
	if len(parts) > maxParts {
		return nil, false
	}
	return parts, true
}

type nestedPiece struct {
	elem bool
	lit  string
}

type nestedPat struct {
	before   []nestedPiece
	after    []nestedPiece
	hasOne   bool
	multiOne bool
}

// nextPlaceable returns the index of the first "{0}" or "{1}" in p and its digit ('0' or '1'),
// or (-1, 0) if p contains neither.
func nextPlaceable(p string) (int, byte) {
	for off := 0; off < len(p); {
		rel := strings.IndexByte(p[off:], '{')
		if rel < 0 {
			return -1, 0
		}
		i := off + rel
		if i+2 < len(p) && p[i+2] == '}' && (p[i+1] == '0' || p[i+1] == '1') {
			return i, p[i+1]
		}
		off = i + 1
	}
	return -1, 0
}

func parseNestedPattern(p string) nestedPat {
	var np nestedPat
	for p != "" {
		i, which := nextPlaceable(p)
		if i < 0 {
			if np.hasOne {
				np.after = append(np.after, nestedPiece{lit: p})
			} else {
				np.before = append(np.before, nestedPiece{lit: p})
			}
			break
		}
		if i > 0 {
			if np.hasOne {
				np.after = append(np.after, nestedPiece{lit: p[:i]})
			} else {
				np.before = append(np.before, nestedPiece{lit: p[:i]})
			}
		}
		if which == '0' {
			if np.hasOne {
				np.after = append(np.after, nestedPiece{elem: true})
			} else {
				np.before = append(np.before, nestedPiece{elem: true})
			}
		} else {
			if np.hasOne {
				np.multiOne = true
				return np
			}
			np.hasOne = true
		}
		p = p[i+3:]
	}
	return np
}

func appendNestedPieces(out []part, pieces []nestedPiece, elem wtf8.String, index int) []part {
	for _, pc := range pieces {
		if pc.elem {
			out = append(out, part{
				Type:  "element",
				Value: elem,
				Index: index,
			})
		} else {
			out = append(out, part{
				Type:  "literal",
				Value: wtf8.String(pc.lit),
				Index: -1,
			})
		}
	}
	return out
}

// formatNested is Format for arbitrary patterns, using endPat for the final pair.
func (f *Formatter) formatNested(poller poll.Poller, list []wtf8.String, endPat string, maxParts int) ([]part, bool) {
	if maxParts < 0 {
		return nil, false
	}
	startNP := parseNestedPattern(f.start)
	middleNP := parseNestedPattern(f.middle)
	endNP := parseNestedPattern(endPat)
	if startNP.multiOne || middleNP.multiOne || endNP.multiOne {
		pattern := func(i int) string {
			switch {
			case i == 0:
				return f.start
			case i < len(list)-2:
				return f.middle
			}
			return endPat
		}
		parts := []part{
			{
				Type:  "element",
				Value: list[len(list)-1],
				Index: len(list) - 1,
			},
		}
		if len(parts) > maxParts {
			return nil, false
		}
		for i := len(list) - 2; i >= 0; i-- {
			if poller != nil && i&(listPollInterval-1) == 0 {
				poller.Poll()
			}
			parts = deconstruct(pattern(i), []part{
				{
					Type:  "element",
					Value: list[i],
					Index: i,
				},
			}, parts)
			if len(parts) > maxParts {
				return nil, false
			}
		}
		return parts, true
	}
	last := len(list) - 1
	patAt := func(i int) nestedPat {
		switch {
		case i == 0:
			return startNP
		case i < last-1:
			return middleNP
		}
		return endNP
	}
	capHint := min(initialPartsCap(len(list)), maxParts)
	parts := make([]part, 0, capHint)
	depth := last
	for i := range last {
		if poller != nil && i > 0 && i&(listPollInterval-1) == 0 {
			poller.Poll()
		}
		np := patAt(i)
		parts = appendNestedPieces(parts, np.before, list[i], i)
		if len(parts) > maxParts {
			return nil, false
		}
		if !np.hasOne {
			depth = i
			break
		}
	}
	if depth == last {
		parts = append(parts, part{
			Type:  "element",
			Value: list[last],
			Index: last,
		})
		if len(parts) > maxParts {
			return nil, false
		}
	}
	for i := depth - 1; i >= 0; i-- {
		if poller != nil && i&(listPollInterval-1) == 0 {
			poller.Poll()
		}
		parts = appendNestedPieces(parts, patAt(i).after, list[i], i)
		if len(parts) > maxParts {
			return nil, false
		}
	}
	return parts, true
}

// makeSplitPattern splits the pattern p into the text before {0}, between {0} and {1}, and after
// {1}. It sets ok on the result when p has {0} followed by {1} and no other "{".
func makeSplitPattern(p string) splitPat {
	pre, rest, ok := strings.Cut(p, "{0}")
	if !ok || strings.Contains(pre, "{") {
		return splitPat{}
	}
	mid, post, ok := strings.Cut(rest, "{1}")
	if !ok || strings.Contains(mid, "{") || strings.Contains(post, "{") {
		return splitPat{}
	}
	return splitPat{pre: pre, mid: mid, post: post, ok: true}
}

// appendLiteral appends a literal part of s to parts unless s is empty.
func appendLiteral(parts []part, s string) []part {
	if s == "" {
		return parts
	}
	return append(parts, part{
		Type:  "literal",
		Value: wtf8.String(s),
		Index: -1,
	})
}

// contextualSplit returns the pattern p and its pre-split form sp, changed for next, the element
// after the conjunction, as ICU's ListFormatter does: the Spanish "{0} y {1}" and "{0} o {1}"
// become "{0} e {1}" and "{0} u {1}" as [changesToE] and [changesToU] report, and the Hebrew
// "{0} ו{1}" becomes "{0} ו-{1}" when next starts with a character outside the Hebrew script.
func (f *Formatter) contextualSplit(p string, sp splitPat, next wtf8.String) (string, splitPat) {
	switch {
	case f.language == "es" && p == "{0} y {1}" && changesToE(next):
		return "{0} e {1}", splitPat{mid: " e ", ok: true}
	case f.language == "es" && p == "{0} o {1}" && changesToU(next):
		return "{0} u {1}", splitPat{mid: " u ", ok: true}
	case f.language == "he" && p == "{0} ו{1}" && next != "":
		if r, _ := wtf8.DecodeRune(next); !unicode.Is(unicode.Hebrew, r) {
			return "{0} ו-{1}", splitPat{mid: " ו-", ok: true}
		}
	}
	return p, sp
}

func asciiLower(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

// changesToE reports whether the Spanish "y" becomes "e" before s: s starts with ASCII "i", or
// with ASCII "hi" not followed by ASCII "a" or "e", ignoring case. Matching ICU's Spanish
// ListFormatter rules intentionally inspects only ASCII letters; accented forms such as "í" or
// "hí" do not match.
func changesToE(s wtf8.String) bool {
	if len(s) == 0 {
		return false
	}
	c0 := asciiLower(s[0])
	if c0 == 'i' {
		return true
	}
	if c0 != 'h' || len(s) < 2 || asciiLower(s[1]) != 'i' {
		return false
	}
	if len(s) >= 3 {
		c2 := asciiLower(s[2])
		if c2 == 'a' || c2 == 'e' {
			return false
		}
	}
	return true
}

// changesToU reports whether the Spanish "o" becomes "u" before s: s starts with ASCII "o",
// "ho" or "8", ignoring case, or is "11" or starts with "11 ". Matching ICU's Spanish
// ListFormatter rules intentionally inspects only ASCII letters (not "ó" or "hó") and requires
// exact "11" or an ASCII space after "11" (so inputs like "11." and "11.2" keep "o", as ICU's
// TestContextual expects).
func changesToU(s wtf8.String) bool {
	if len(s) == 0 {
		return false
	}
	c0 := asciiLower(s[0])
	if c0 == 'o' || c0 == '8' {
		return true
	}
	if c0 == 'h' && len(s) >= 2 && asciiLower(s[1]) == 'o' {
		return true
	}
	return s == "11" || len(s) >= 3 && s[:3] == "11 "
}

// deconstruct implements DeconstructPattern for a pattern with the placeables {0} and {1}.
func deconstruct(p string, first, second []part) []part {
	var out []part
	for p != "" {
		i, which := nextPlaceable(p)
		if i < 0 {
			out = append(out, part{
				Type:  "literal",
				Value: wtf8.String(p),
				Index: -1,
			})
			break
		}
		if i > 0 {
			out = append(out, part{
				Type:  "literal",
				Value: wtf8.String(p[:i]),
				Index: -1,
			})
		}
		if which == '0' {
			out = append(out, first...)
		} else {
			out = append(out, second...)
		}
		p = p[i+3:]
	}
	return out
}
