// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package unorm implements the Unicode normalization forms of UAX #15 for any length of the runs
// of non-starters.
package unorm

import (
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/hajimehoshi/ekuma/internal/poll"
)

// chunk is the number of bytes of a string that String normalizes in one step when the string
// has a boundary near there.
const chunk = 1 << 16

// pollRunes is the number of characters between two calls of the poll function.
const pollRunes = 1 << 14

// String returns the well-formed string s in the normalization form. poller, which may be nil, is
// called now and then over a long s and may stop the normalization by panicking.
func String(poller poll.Poller, form Form, s string) string {
	out, _ := StringLimited(poller, form, s, math.MaxInt)
	return out
}

// StringLimited returns the well-formed string s in the normalization form, or false when the
// result would exceed maxBytes bytes.
func StringLimited(poller poll.Poller, form Form, s string, maxBytes int) (string, bool) {
	if maxBytes < 0 {
		return "", false
	}
	if s == "" {
		return "", true
	}
	if maxBytes == 0 {
		return "", false
	}
	var b strings.Builder
	for {
		n := len(s)
		if n > chunk {
			n = cut(poller, form, s)
		}
		if n == len(s) && b.Cap() == 0 {
			return normalizePartLimited(poller, form, s, maxBytes)
		}
		if b.Cap() == 0 {
			b.Grow(min(len(s), maxBytes, chunk))
		}
		rem := maxBytes - b.Len()
		if rem <= 0 {
			return "", false
		}
		part, ok := normalizePartLimited(poller, form, s[:n], rem)
		if !ok {
			return "", false
		}
		if len(part) > maxBytes-b.Len() {
			return "", false
		}
		b.WriteString(part)
		s = s[n:]
		if s == "" {
			return b.String(), true
		}
		if b.Len() >= maxBytes {
			return "", false
		}
		if poller != nil {
			poller.Poll()
		}
	}
}

// cut returns the offset of a boundary of the normalization form in s, which is longer than
// chunk, other than its start: the last one in the boundaryWindow bytes before chunk, or else
// the first one from chunk on, or len(s) when there is none.
func cut(poller poll.Poller, form Form, s string) int {
	if i := LastBoundary(form, s[:chunk]); i > 0 {
		return i
	}
	for i := chunk; i < len(s); i++ {
		if poller != nil && i%chunk == 0 {
			poller.Poll()
		}
		if utf8.RuneStart(s[i]) {
			r, _ := utf8.DecodeRuneInString(s[i:])
			if BoundaryBefore(form, r) {
				return i
			}
		}
	}
	return len(s)
}

// normalizePartLimited returns the well-formed string s, which begins and ends at boundaries,
// in the normalization form, or false when the result would exceed maxBytes bytes.
func normalizePartLimited(poller poll.Poller, form Form, s string, maxBytes int) (string, bool) {
	if maxBytes < 0 {
		return "", false
	}
	if s == "" {
		return "", true
	}
	if maxBytes == 0 {
		return "", false
	}
	if QuickCheck(poller, form, s) {
		if len(s) > maxBytes {
			return "", false
		}
		return s, true
	}
	return normalizeRunsLimited(poller, form, s, maxBytes)
}

// QuickCheck reports whether the Unicode quick check confirms that s is in form.
func QuickCheck(poller poll.Poller, form Form, s string) bool {
	var last uint8
	var n int
	for _, r := range s {
		if n++; poller != nil && n%pollRunes == 0 {
			poller.Poll()
		}
		p := lookup(r)
		ccc := uint8(p)
		if !p.quickYes(form) || ccc != 0 && ccc < last {
			return false
		}
		last = ccc
	}
	return true
}

// QuickCheckRunes reports whether the Unicode quick check confirms that rs is in form.
func QuickCheckRunes(poller poll.Poller, form Form, rs []rune) bool {
	var last uint8
	for i, r := range rs {
		if poller != nil && i > 0 && i%pollRunes == 0 {
			poller.Poll()
		}
		p := lookup(r)
		ccc := uint8(p)
		if !p.quickYes(form) || ccc != 0 && ccc < last {
			return false
		}
		last = ccc
	}
	return true
}

// normChar is a character of a decomposed string in its low 21 bits and its canonical combining
// class in the bits above.
type normChar uint32

const cccShift = 21

func newNormChar(r rune, ccc uint8) normChar {
	return normChar(ccc)<<cccShift | normChar(r)
}

func (c normChar) r() rune {
	return rune(c & (1<<cccShift - 1))
}

func (c normChar) ccc() uint8 {
	return uint8(c >> cccShift)
}

// normalizeRunsLimited returns the well-formed string s in the normalization form by the algorithm
// of UAX #15, or false when the result would exceed maxBytes bytes.
func normalizeRunsLimited(poller poll.Poller, form Form, s string, maxBytes int) (string, bool) {
	if maxBytes < 0 {
		return "", false
	}
	if s == "" {
		return "", true
	}
	if maxBytes == 0 {
		return "", false
	}
	var stackChars [64]normChar
	var chars []normChar
	if len(s)+maxDecompLen <= len(stackChars) {
		chars = stackChars[:0]
	} else {
		chars = make([]normChar, 0, min(len(s)+maxDecompLen, chunk))
	}
	var n int
	var minFinalBytes int64
	var nonStarters int
	composes := form == NFC || form == NFKC
	for _, r := range s {
		if n++; poller != nil && n%pollRunes == 0 {
			poller.Poll()
		}
		if cap(chars)-len(chars) < maxDecompLen {
			chars = growNormChars(poller, chars, len(chars)+maxDecompLen)
		}
		prevLen := len(chars)
		chars = appendDecomposed(chars, r, form)
		for _, c := range chars[prevLen:] {
			if !composes {
				minFinalBytes += int64(utf8.RuneLen(c.r()))
			} else if c.ccc() == 0 {
				nonStarters = 0
				minFinalBytes++
			} else {
				nonStarters++
				// At most four non-starters can canonically compose with a preceding starter.
				if nonStarters > 4 {
					minFinalBytes += int64(utf8.RuneLen(c.r()))
				}
			}
		}
		if minFinalBytes > int64(maxBytes) {
			return "", false
		}
	}
	orderCanonically(poller, chars)
	if composes {
		chars = composeCanonically(poller, chars)
	}
	var totalBytes int
	for k, c := range chars {
		if poller != nil && k%pollRunes == 0 {
			poller.Poll()
		}
		rl := utf8.RuneLen(c.r())
		if rl > maxBytes-totalBytes {
			return "", false
		}
		totalBytes += rl
	}
	var b strings.Builder
	b.Grow(totalBytes)
	for k, c := range chars {
		if poller != nil && k%pollRunes == 0 {
			poller.Poll()
		}
		b.WriteRune(c.r())
	}
	return b.String(), true
}

func growNormChars(poller poll.Poller, chars []normChar, need int) []normChar {
	newCap := max(cap(chars)+cap(chars)/2, need, 64)
	grown := make([]normChar, len(chars), newCap)
	for i, end := range poll.Ranges(poller, len(chars), pollRunes) {
		copy(grown[i:end], chars[i:end])
	}
	return grown
}

// orderSortBlock is the maximum scratch size, in normChar elements, used for counting sort in
// orderCanonically. Longer runs are sorted block by block and merged in place.
const orderSortBlock = 4096

// orderCanonically sorts each run of non-starters of chars stably by combining class.
func orderCanonically(poller poll.Poller, chars []normChar) {
	var scratch []normChar
	var pace poll.Pacer
	for i := 0; i < len(chars); {
		pace.Steps(poller, poll.Interval/pollRunes)
		if chars[i].ccc() == 0 {
			i++
			continue
		}
		j := i + 1
		for j < len(chars) && chars[j].ccc() != 0 {
			pace.Steps(poller, poll.Interval/pollRunes)
			j++
		}
		run := chars[i:j]
		i = j
		if len(run) <= 1 {
			continue
		}
		if len(run) <= 32 {
			slices.SortStableFunc(run, func(a, b normChar) int {
				return int(a.ccc()) - int(b.ccc())
			})
			continue
		}
		if isCanonicallyOrdered(poller, run) {
			continue
		}
		block := min(len(run), orderSortBlock)
		scratch = slices.Grow(scratch[:0], block)[:block]
		for off := 0; off < len(run); off += block {
			if poller != nil && off > 0 {
				poller.Poll()
			}
			end := min(off+block, len(run))
			countingSortBlock(run[off:end], scratch[:end-off])
		}
		for width := block; width < len(run); width *= 2 {
			if poller != nil {
				poller.Poll()
			}
			for a := 0; a+width < len(run); a += 2 * width {
				if poller != nil {
					poller.Poll()
				}
				m := a + width
				b := min(a+2*width, len(run))
				symMerge(poller, run, a, m, b)
			}
		}
	}
}

func isCanonicallyOrdered(poller poll.Poller, run []normChar) bool {
	var prev uint8
	for k, c := range run {
		if poller != nil && k%pollRunes == 0 {
			poller.Poll()
		}
		ccc := c.ccc()
		if ccc < prev {
			return false
		}
		prev = ccc
	}
	return true
}

func countingSortBlock(run, scratch []normChar) {
	var counts [256]int
	for _, c := range run {
		counts[c.ccc()]++
	}
	pos := 0
	for k, n := range counts {
		counts[k] = pos
		pos += n
	}
	for _, c := range run {
		scratch[counts[c.ccc()]] = c
		counts[c.ccc()]++
	}
	copy(run, scratch)
}

func reverse(poller poll.Poller, s []normChar) {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		if poller != nil && i%pollRunes == 0 {
			poller.Poll()
		}
		s[i], s[j] = s[j], s[i]
	}
}

func rotate(poller poll.Poller, data []normChar, a, m, b int) {
	reverse(poller, data[a:m])
	reverse(poller, data[m:b])
	reverse(poller, data[a:b])
}

// symMerge merges the two sorted slices data[a:m] and data[m:b] stably in place.
func symMerge(poller poll.Poller, data []normChar, a, m, b int) {
	type mergeTask struct {
		a, m, b int
	}
	// Each split halves the span, so 64 entries cover slices up to 2^64 elements.
	var stack [64]mergeTask
	sp := 0
	for {
		if m-a == 0 || b-m == 0 || data[m-1].ccc() <= data[m].ccc() {
			if sp == 0 {
				return
			}
			sp--
			a, m, b = stack[sp].a, stack[sp].m, stack[sp].b
			continue
		}
		if m-a == 1 {
			i := m
			j := b
			for i < j {
				h := int(uint(i+j) >> 1)
				if data[h].ccc() < data[a].ccc() {
					i = h + 1
				} else {
					j = h
				}
			}
			x := data[a]
			for lo, hi := range poll.Ranges(poller, i-1-a, pollRunes) {
				k, end := a+lo, a+hi
				copy(data[k:end], data[k+1:end+1])
			}
			data[i-1] = x
			if sp == 0 {
				return
			}
			sp--
			a, m, b = stack[sp].a, stack[sp].m, stack[sp].b
			continue
		}
		if b-m == 1 {
			i := a
			j := m
			for i < j {
				h := int(uint(i+j) >> 1)
				if data[m].ccc() < data[h].ccc() {
					j = h
				} else {
					i = h + 1
				}
			}
			x := data[m]
			for end := m; end > i; end -= pollRunes {
				if poller != nil && end < m {
					poller.Poll()
				}
				start := max(end-pollRunes, i)
				copy(data[start+1:end+1], data[start:end])
			}
			data[i] = x
			if sp == 0 {
				return
			}
			sp--
			a, m, b = stack[sp].a, stack[sp].m, stack[sp].b
			continue
		}

		mid := int(uint(a+b) >> 1)
		n := mid + m
		var start, r int
		if m > mid {
			start = n - b
			r = mid
		} else {
			start = a
			r = m
		}
		p := n - 1
		for start < r {
			c := int(uint(start+r) >> 1)
			if data[p-c].ccc() >= data[c].ccc() {
				start = c + 1
			} else {
				r = c
			}
		}
		end := n - start
		if start < m && m < end {
			rotate(poller, data, start, m, end)
		}
		left := a < start && start < mid
		right := mid < end && end < b
		if left && right {
			// Push the larger half first so the smaller half is processed next, bounding stack depth to log2(n).
			if mid-a >= b-mid {
				stack[sp] = mergeTask{a: a, m: start, b: mid}
				sp++
				a, m = mid, end
			} else {
				stack[sp] = mergeTask{a: mid, m: end, b: b}
				sp++
				m, b = start, mid
			}
			continue
		}
		if left {
			m, b = start, mid
			continue
		}
		if right {
			a, m = mid, end
			continue
		}
		if sp == 0 {
			return
		}
		sp--
		a, m, b = stack[sp].a, stack[sp].m, stack[sp].b
	}
}

// composeCanonically applies the canonical composition algorithm of UAX #15 to the
// canonically ordered decomposed characters chars, in place.
func composeCanonically(poller poll.Poller, chars []normChar) []normChar {
	if len(chars) == 0 {
		return chars
	}
	starter := 0
	// A non-starter at the start has no starter to compose with.
	lastCCC := 256
	if chars[0].ccc() == 0 {
		lastCCC = 0
	}
	n := 1
	for k, c := range chars[1:] {
		if poller != nil && k%pollRunes == 0 {
			poller.Poll()
		}
		if lastCCC == 0 || lastCCC < int(c.ccc()) {
			if r, ok := primaryComposite(chars[starter].r(), c.r()); ok {
				chars[starter] = newNormChar(r, chars[starter].ccc())
				continue
			}
		}
		if c.ccc() == 0 {
			starter = n
			lastCCC = 0
		} else if lastCCC != 256 {
			lastCCC = int(c.ccc())
		}
		chars[n] = c
		n++
	}
	return chars[:n]
}

// boundaryWindow is the number of bytes at the end of a string in which LastBoundary looks for a
// boundary.
const boundaryWindow = 256

// LastBoundary returns the offset of the last boundary of the normalization form in the last
// bytes of s other than its start, or -1 when there is none. The parts of a string between its
// boundaries normalize independently.
func LastBoundary(form Form, s string) int {
	end := max(1, len(s)-boundaryWindow)
	for i := len(s) - 1; i >= end; i-- {
		// A boundary is before a whole character that cannot combine with what precedes it.
		if utf8.RuneStart(s[i]) && utf8.FullRuneInString(s[i:]) {
			r, _ := utf8.DecodeRuneInString(s[i:])
			if BoundaryBefore(form, r) {
				return i
			}
		}
	}
	return -1
}
