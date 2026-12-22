// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package number

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hajimehoshi/ekuma/internal/intl/plural"
	"github.com/hajimehoshi/ekuma/internal/poll"
)

// rangePart is a part of a formatted range of numbers.
type rangePart struct {
	Type  string
	Value string
	// Source is "startRange", "endRange" or "shared".
	Source string
}

func withSource(poller poll.Poller, parts []Part, source string) []rangePart {
	out := poll.MakeSliceCap[rangePart](poller, 0, len(parts))
	for i, p := range parts {
		if poller != nil && i > 0 && i&(pollGroups-1) == 0 {
			poller.Poll()
		}
		out = append(out, rangePart{
			Type:   p.Type,
			Value:  p.Value,
			Source: source,
		})
	}
	return out
}

func hasNonSignAffix(parts ...[]Part) bool {
	for _, ps := range parts {
		for _, p := range ps {
			switch p.Type {
			case "minusSign", "plusSign", "literal":
				continue
			default:
				return true
			}
		}
	}
	return false
}

func codePoints(parts ...[]Part) int {
	n := 0
	for _, ps := range parts {
		for _, p := range ps {
			for _, r := range p.Value {
				if !isBidiControl(r) {
					n++
				}
			}
		}
	}
	return n
}

// FormatRangeLimited formats the range x..y bounded to at most maxBytes bytes and maxParts
// parts. It reports false when either bound is exceeded.
func (f *Formatter) FormatRangeLimited(poller poll.Poller, x, y Decimal, maxBytes, maxParts int) ([]rangePart, bool) {
	if maxBytes <= 0 || maxParts <= 0 {
		return nil, false
	}
	return f.formatRangeParts(poller, x, y, false, maxBytes, maxParts)
}

// FormatRangeToStringLimited formats a range as a string bounded to at most maxBytes bytes,
// joining integer digit groups into single parts so range formatting does not materialize
// per-group part slices.
func (f *Formatter) FormatRangeToStringLimited(poller poll.Poller, x, y Decimal, maxBytes int) (string, bool) {
	if maxBytes <= 0 {
		return "", false
	}
	parts, ok := f.formatRangeParts(poller, x, y, true, maxBytes, math.MaxInt)
	if !ok {
		return "", false
	}
	var b strings.Builder
	for i, p := range parts {
		if poller != nil && i > 0 && i&(pollGroups-1) == 0 {
			poller.Poll()
		}
		if len(p.Value) > maxBytes-b.Len() {
			return "", false
		}
		b.WriteString(p.Value)
	}
	return b.String(), true
}

func (f *Formatter) formatRangeParts(poller poll.Poller, x, y Decimal, joined bool, maxBytes, maxParts int) ([]rangePart, bool) {
	if maxBytes <= 0 || maxParts <= 0 {
		return nil, false
	}
	xf := f.format(poller, x, false, joined, maxBytes, maxParts)
	if xf.tooLarge {
		return nil, false
	}
	yf := f.format(poller, y, false, joined, maxBytes, maxParts)
	if yf.tooLarge {
		return nil, false
	}
	if partsEqual(poller, f.parts(poller, xf), f.parts(poller, yf)) {
		af := f.format(poller, x, true, joined, maxBytes, maxParts)
		if af.tooLarge {
			return nil, false
		}
		out := withSource(poller, f.parts(poller, af), "shared")
		if len(out) > maxParts {
			return nil, false
		}
		if !rangeBytesWithin(poller, out, maxBytes) {
			return nil, false
		}
		return out, true
	}

	// The unit or currency name is the same on both sides, so it is shown once.
	collapseOuter := true
	// Compact affixes and sign-only affixes are never collapsed: collapsing a
	// compact suffix collides ranges such as [3, 5000] and [3000, 5000], and
	// collapsing a sign-only affix collides negative ranges such as [-10, -5]
	// with [-10, 5] (ECMA-402 §16.5.20, UTS #35 Part 3). A compact literal that
	// supplies the entire number also belongs to its endpoint.
	collapseMiddle := len(xf.number) > 0 && len(yf.number) > 0 &&
		xf.compactMag < 0 && yf.compactMag < 0 &&
		hasNonSignAffix(xf.middlePrefix, xf.middleSuffix) &&
		xf.middleKey == yf.middleKey &&
		codePoints(xf.middlePrefix, xf.middleSuffix) > 1 &&
		partsEqual(poller, xf.middlePrefix, yf.middlePrefix) &&
		partsEqual(poller, xf.middleSuffix, yf.middleSuffix)

	rangePattern := f.d.number("R")
	if !strings.Contains(rangePattern, "{0}") {
		rangePattern = "{0}–{1}"
	}
	_, rest, _ := strings.Cut(rangePattern, "{0}")
	sep, _, _ := strings.Cut(rest, "{1}")
	repeat := len(xf.exponent) > 0 ||
		!collapseMiddle && codePoints(xf.middlePrefix, xf.middleSuffix) > 0 ||
		!collapseOuter && codePoints(xf.outerPrefix, xf.outerSuffix) > 0
	if repeat && sep != "" {
		if r, _ := utf8.DecodeRuneInString(sep); !unicode.IsSpace(r) {
			sep = " " + sep
		}
		if r, _ := utf8.DecodeLastRuneInString(sep); !unicode.IsSpace(r) {
			sep += " "
		}
	}

	side := func(r *formatted) []Part {
		body := surroundParts(poller, nil, r.number, r.exponent)
		if !collapseMiddle {
			body = f.wrapMiddle(poller, r.middlePrefix, body, r.middleSuffix)
		}
		if !collapseOuter {
			body = surroundParts(poller, r.outerPrefix, body, r.outerSuffix)
		}
		return body
	}
	start := side(xf)
	end := side(yf)

	var prefix, suffix []Part
	if collapseMiddle {
		// The affixes surround the whole range, so the currency spacing depends on the
		// outermost digits.
		var bounds [2]Part
		var body []Part
		switch {
		case len(start) > 0 && len(end) > 0:
			bounds[0], bounds[1] = start[0], end[len(end)-1]
			body = bounds[:]
		case len(start) > 0:
			bounds[0], bounds[1] = start[0], start[len(start)-1]
			body = bounds[:]
		case len(end) > 0:
			bounds[0], bounds[1] = end[0], end[len(end)-1]
			body = bounds[:]
		}
		before, after := f.currencySpacing(xf.middlePrefix, body, xf.middleSuffix)
		prefix = append(xf.middlePrefix[:len(xf.middlePrefix):len(xf.middlePrefix)], before...)
		suffix = append(after, xf.middleSuffix...)
	}
	if collapseOuter && xf.hasOuter {
		o := &formatted{}
		c := plural.SelectRange(f.pluralLocale, f.pluralOf(poller, xf.pluralString, xf.pluralExponent), f.pluralOf(poller, yf.pluralString, yf.pluralExponent))
		f.setOuter(poller, o, c)
		if o.omitsNumber {
			// A shared unit pattern needs a placeholder for the two endpoints.
			f.setOuter(poller, o, "other")
		}
		prefix = append(o.outerPrefix[:len(o.outerPrefix):len(o.outerPrefix)], prefix...)
		suffix = append(suffix, o.outerSuffix...)
	}

	if int64(len(prefix))+int64(len(start))+1+int64(len(end))+int64(len(suffix)) > int64(maxParts) {
		return nil, false
	}

	var out []rangePart
	out = append(out, withSource(poller, prefix, "shared")...)
	out = append(out, withSource(poller, start, "startRange")...)
	out = append(out, rangePart{
		Type:   "literal",
		Value:  sep,
		Source: "shared",
	})
	out = append(out, withSource(poller, end, "endRange")...)
	out = append(out, withSource(poller, suffix, "shared")...)
	out = mergeRangeLiterals(poller, out)
	if !rangeBytesWithin(poller, out, maxBytes) {
		return nil, false
	}
	return out, true
}

func partsEqual(poller poll.Poller, a, b []Part) bool {
	var ia, ib, oa, ob int
	var pacer poll.Pacer
	for {
		for ia < len(a) && oa == len(a[ia].Value) {
			pacer.Step(poller)
			ia++
			oa = 0
		}
		for ib < len(b) && ob == len(b[ib].Value) {
			pacer.Step(poller)
			ib++
			ob = 0
		}
		if ia == len(a) || ib == len(b) {
			return ia == len(a) && ib == len(b)
		}
		sa, sb := a[ia].Value[oa:], b[ib].Value[ob:]
		n := min(min(len(sa), len(sb)), scanStep)
		if sa[:n] != sb[:n] {
			return false
		}
		pacer.Steps(poller, n)
		oa += n
		ob += n
	}
}

func rangeBytesWithin(poller poll.Poller, parts []rangePart, maxBytes int) bool {
	if maxBytes < 0 {
		return false
	}
	var total int64
	for i, p := range parts {
		if poller != nil && i > 0 && i&(pollGroups-1) == 0 {
			poller.Poll()
		}
		total += int64(len(p.Value))
		if total > int64(maxBytes) {
			return false
		}
	}
	return true
}

// mergeRangeLiterals merges adjacent literal parts of the same source.
func mergeRangeLiterals(poller poll.Poller, parts []rangePart) []rangePart {
	var out []rangePart
	for i, p := range parts {
		if poller != nil && i > 0 && i&(pollGroups-1) == 0 {
			poller.Poll()
		}
		if p.Value == "" {
			continue
		}
		if n := len(out); n > 0 && p.Type == "literal" && out[n-1].Type == "literal" && out[n-1].Source == p.Source {
			out[n-1].Value += p.Value
			continue
		}
		out = append(out, p)
	}
	return out
}
