// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package wtf8

import (
	"strings"

	"github.com/hajimehoshi/ekuma/internal/poll"
)

const (
	pollChunk = 1 << 16
	pollHits  = 1 << 14
)

// MapWellFormed applies f to each maximal run without lone surrogates, preserving the lone surrogates,
// and calls p periodically over long strings. f must return valid UTF-8.
func MapWellFormed(p poll.Poller, s String, f func(p poll.Poller, s string) string) String {
	if len(s) == 0 {
		return ""
	}
	i := loneSurrogateIndex(p, s)
	if i == len(s) {
		return String(f(p, string(s)))
	}
	var b Buffer
	b.Grow(min(len(s), pollChunk))
	if i > 0 {
		b.WriteString(String(f(p, string(s[:i]))))
	}
	s = s[i:]
	var runs int
	for len(s) > 0 {
		runs++
		if p != nil && runs&(pollHits-1) == 0 {
			p.Poll()
		}
		r, size := DecodeRune(s)
		b.WriteRune(r)
		s = s[size:]
		if len(s) == 0 {
			break
		}
		i = loneSurrogateIndex(p, s)
		if i > 0 {
			b.WriteString(String(f(p, string(s[:i]))))
		}
		s = s[i:]
	}
	return b.String()
}

// MapWellFormedLimited is [MapWellFormed] bounded to at most limit output bytes.
// It reports false when the result would exceed limit.
func MapWellFormedLimited(p poll.Poller, s String, limit int, f func(p poll.Poller, s string, remaining int) (string, bool)) (String, bool) {
	if limit < 0 {
		return "", false
	}
	if len(s) == 0 {
		return "", true
	}
	i := loneSurrogateIndex(p, s)
	if i == len(s) {
		out, ok := f(p, string(s), limit)
		if !ok || len(out) > limit {
			return "", false
		}
		return String(out), true
	}
	if limit < 3 {
		return "", false
	}
	b := LimitedBuilder{Limit: limit}
	if i > 0 {
		out, ok := f(p, string(s[:i]), limit-b.Len())
		if !ok || !b.TryWriteString(p, String(out)) {
			return "", false
		}
	}
	s = s[i:]
	var runs int
	for len(s) > 0 {
		runs++
		if p != nil && runs&(pollHits-1) == 0 {
			p.Poll()
		}
		r, size := DecodeRune(s)
		if !b.tryWriteRune(r) {
			return "", false
		}
		s = s[size:]
		if len(s) == 0 {
			break
		}
		i = loneSurrogateIndex(p, s)
		if i > 0 {
			rem := limit - b.Len()
			if rem <= 0 {
				return "", false
			}
			out, ok := f(p, string(s[:i]), rem)
			if !ok || !b.TryWriteString(p, String(out)) {
				return "", false
			}
		}
		s = s[i:]
	}
	res, _ := b.OwnString(p)
	return res, true
}

// loneSurrogateIndex returns the offset of the first lone surrogate in s, or len(s).
func loneSurrogateIndex(p poll.Poller, s String) int {
	// A surrogate is ED A0..BF xx, and a well-formed character never starts with ED followed by
	// A0 or more.
	var hits int
	for i := 0; i < len(s); {
		end := i + min(pollChunk, len(s)-i)
		j := strings.IndexByte(string(s[i:end]), 0xED)
		if j < 0 {
			i = end
			if p != nil && i < len(s) {
				p.Poll()
			}
			continue
		}
		i += j
		if i+2 < len(s) && s[i+1] >= 0xA0 {
			return i
		}
		i++
		hits++
		if p != nil && hits&(pollHits-1) == 0 {
			p.Poll()
		}
	}
	return len(s)
}
