// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package xstrings

import (
	"strings"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// shortSub is the length up to which strings.Index and strings.LastIndex spend at most a
// constant amount of work per byte of the string searched.
const shortSub = 32

// searchChunk is the number of bytes of a string that a search looks at between two calls of its
// poll function.
const searchChunk = 1 << 20

// Index returns the index of the first instance of sub in s, or -1, in time linear in the lengths
// of s and sub. poller, which may be nil, is called now and then during a long search, and may stop
// the search by panicking.
func Index(poller poll.Poller, s, sub wtf8.String) int {
	n := len(sub)
	if n > len(s) {
		return -1
	}
	if n == 0 {
		return 0
	}
	if n <= shortSub {
		// Include the suffix of a match starting at the last candidate in each range.
		for i, end := range poll.Ranges(poller, len(s)-n+1, searchChunk) {
			if j := strings.Index(string(s[i:end+(n-1)]), string(sub)); j >= 0 {
				return i + j
			}
		}
		return -1
	}

	// Candidates come from the first byte, as in strings.Index. Each failed candidate counts as
	// a comparison of all of sub, and once those exceed a linear budget, the two-way search takes over.
	c0, c1 := sub[0], sub[1]
	t := len(s) - n + 1
	pollFails := max(1, searchChunk/n)
	fails := 0
	for i := 0; i < t; {
		if s[i] != c0 {
			o := indexByte(poller, s[i+1:t], c0)
			if o < 0 {
				return -1
			}
			i += o + 1
		}
		if s[i+1] == c1 && equalStrings(poller, s[i:i+n], sub) {
			return i
		}
		i++
		fails++
		if fails%pollFails == 0 && poller != nil {
			poller.Poll()
		}
		if fails > 16+4*(i/n) && i < t {
			if j := twoWayIndex(poller, s[i:], sub, false); j >= 0 {
				return i + j
			}
			return -1
		}
	}
	return -1
}

// LastIndex returns the index of the last instance of sub in s, or -1, in time linear in the
// lengths of s and sub. poller is as for [Index].
func LastIndex(poller poll.Poller, s, sub wtf8.String) int {
	n := len(sub)
	if n > len(s) {
		return -1
	}
	if n <= shortSub {
		// The matches that end in a chunk start after the chunk's start minus n.
		for end := len(s); ; end -= searchChunk {
			if end < len(s) && poller != nil {
				poller.Poll()
			}
			start := max(0, end-searchChunk-n+1)
			if j := strings.LastIndex(string(s[start:end]), string(sub)); j >= 0 {
				return start + j
			}
			if start == 0 {
				return -1
			}
		}
	}

	// As in Index, from the last byte backwards.
	cl, c2 := sub[n-1], sub[n-2]
	pollFails := max(1, searchChunk/n)
	fails := 0
	// end is the end of the candidate.
	for end := len(s); end >= n; {
		if s[end-1] != cl {
			o := lastIndexByte(poller, s[n-1:end-1], cl)
			if o < 0 {
				return -1
			}
			end = n + o
		}
		if s[end-2] == c2 && equalStrings(poller, s[end-n:end], sub) {
			return end - n
		}
		end--
		fails++
		if fails%pollFails == 0 && poller != nil {
			poller.Poll()
		}
		if fails > 16+4*((len(s)-end)/n) && end >= n {
			// The instance at r from the end covers the bytes from end-r-n to end-r.
			if r := twoWayIndex(poller, s[:end], sub, true); r >= 0 {
				return end - r - n
			}
			return -1
		}
	}
	return -1
}

// equalStrings reports whether a == b, polling between chunks for long strings.
func equalStrings(poller poll.Poller, a, b wtf8.String) bool {
	if poller == nil || len(a) <= poll.Interval {
		return a == b
	}
	for i, end := range poll.Ranges(poller, len(a), poll.Interval) {
		if a[i:end] != b[i:end] {
			return false
		}
	}
	return true
}

// indexByte is strings.IndexByte, calling poller between the chunks of a long s.
func indexByte(poller poll.Poller, s wtf8.String, c byte) int {
	for i, end := range poll.Ranges(poller, len(s), searchChunk) {
		if j := strings.IndexByte(string(s[i:end]), c); j >= 0 {
			return i + j
		}
	}
	return -1
}

// lastIndexByte is strings.LastIndexByte, calling poller between the chunks of a long s.
func lastIndexByte(poller poll.Poller, s wtf8.String, c byte) int {
	for end := len(s); end > 0; end -= searchChunk {
		if end < len(s) && poller != nil {
			poller.Poll()
		}
		start := max(0, end-searchChunk)
		if j := strings.LastIndexByte(string(s[start:end]), c); j >= 0 {
			return start + j
		}
	}
	return -1
}

// at returns the byte i of s, counted from the end with rev.
func at(s wtf8.String, i int, rev bool) byte {
	if rev {
		return s[len(s)-1-i]
	}
	return s[i]
}

func twoWayIndex(poller poll.Poller, s, sub wtf8.String, rev bool) int {
	return TwoWayIndex(poller, len(s), len(sub), s, sub, func(s *wtf8.String, i int) uint16 {
		return uint16(at(*s, i, rev))
	})
}

// TwoWayIndex finds the first occurrence of pattern in text in linear time
// with constant extra space. Read may keep a cursor in each copy of its input.
func TwoWayIndex[T any](poller poll.Poller, n, m int, text, pattern T, read func(*T, int) uint16) int {
	if m > n {
		return -1
	}
	if m == 0 {
		return 0
	}
	var pacer poll.Pacer
	// The later of the maximal suffixes under opposite orders gives a
	// critical factorization. Use independent cursors for the two suffixes.
	other := pattern
	maxSuffix := func(reverse bool) (int, int) {
		left, right, offset, period := 0, 1, 0, 1
		for right+offset < m {
			pacer.Step(poller)
			a, b := read(&pattern, left+offset), read(&other, right+offset)
			switch {
			case a == b:
				offset++
				if offset == period {
					right += period
					offset = 0
				}
			case (a < b) == reverse:
				right += offset + 1
				offset = 0
				period = right - left
			default:
				left = right
				right++
				offset, period = 0, 1
			}
		}
		return left, period
	}
	cut, period := maxSuffix(false)
	if c, p := maxSuffix(true); c > cut {
		cut, period = c, p
	}
	// For a periodic pattern, remember the overlap after shifting a full
	// period. Otherwise a mismatch on the left permits a larger shift.
	overlap := m - period
	for i := range cut {
		pacer.Step(poller)
		if read(&pattern, i) != read(&other, i+period) {
			period = max(cut, m-cut) + 1
			overlap = 0
			break
		}
	}
	for start, known := 0, 0; start <= n-m; {
		pacer.Step(poller)
		i := max(cut, known)
		for i < m {
			pacer.Step(poller)
			if read(&pattern, i) != read(&text, start+i) {
				break
			}
			i++
		}
		if i < m {
			start += i - cut + 1
			known = 0
			continue
		}
		i = cut
		for i > known {
			pacer.Step(poller)
			if read(&pattern, i-1) != read(&text, start+i-1) {
				break
			}
			i--
		}
		if i <= known {
			return start
		}
		start += period
		known = overlap
	}
	return -1
}
