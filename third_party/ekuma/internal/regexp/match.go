// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package regexp

import (
	"cmp"
	"errors"
	"math/bits"
	"slices"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
	"github.com/hajimehoshi/ekuma/internal/xstrings"
)

// ErrStackOverflow is returned when a [Matcher]'s backtracking stack exceeds its limit.
var ErrStackOverflow = errors.New("regexp: backtrack stack overflow")

// defaultMaxStack is the maximum number of backtracking stack frames.
const defaultMaxStack = 2 << 20

const (
	// maxIdleStack is the largest backtracking stack capacity retained between matches.
	maxIdleStack = 4096

	// maxIdleCaptures is the largest capture/output/scratch slice capacity retained between matches.
	maxIdleCaptures = 256

	// maxIdleRegs is the largest repetition register slice capacity retained between matches.
	maxIdleRegs = 256

	// maxIdleLooks is the largest lookaround stack capacity retained between matches.
	maxIdleLooks = 64
)

// Positions.
//
// The matcher works on the bytes of the WTF-8 subject. A position is a byte offset, except
// that the low surrogate of a four-byte sequence, which is a code unit of its own, is at the
// offset of the sequence plus two. Such a position is called a middle position. Only matching
// without the u and v flags reaches them.

type frameKind uint8

const (
	fChoice   frameKind = iota // resume at pc with pos
	fCap                       // restore caps[n] to pos
	fReg                       // restore regs[n] to pos
	fLook                      // the start of a lookaround: the iLookStart at pc, at pos
	fStar                      // a greedy iStar at pc that can give back characters down to n
	fLazyStar                  // a lazy iStar at pc that can take more characters, n so far
	fRepSkip                   // a fast-forwarded zero-width mandatory repeat at pc (iRepCheck), pos, next count n
)

type frame struct {
	kind frameKind
	pc   int32
	pos  int
	n    int
}

// Matcher holds the state of matching. It can be reused for any number of matches of any
// regular expressions, but not by several goroutines at once.
type Matcher struct {
	caps  []int
	regs  []int
	stack []frame
	looks []int
	out   []int

	// MaxStack is the backtracking stack frame limit. A non-positive value uses the default.
	MaxStack int
	maxStack int
	overflow bool

	// dirty is the number of the first captures in the capacity of caps that may hold anything but
	// -1. The others hold -1, but for the start of the match.
	dirty int

	s      wtf8.String
	ascii  bool
	asciiS wtf8.String // the subject ascii was computed for
	poller poll.Poller
	steps  int

	// last is a known position of s, which speeds up the conversions of indices.
	lastS wtf8.String
	last  wtf8.Pos

	// order is scratch space for sorting capture endpoints on non-ASCII subjects with multiple captures.
	order []int

	// capsLow records which capture endpoints in caps sit on the low surrogate of a 4-byte
	// sequence, so [Matcher.Span] needs no reference to the subject string after match returns.
	capsLow []bool

	// lastSubject fingerprint used by [Matcher.HasLastSubject] without pinning the subject string.
	lastLen   int
	lastFirst byte
	lastLast  byte
}

const pollInterval = 1 << 14

// scanChunk is the number of bytes that a loop over the characters of the subject reads between
// two checks for an interruption.
const scanChunk = 1 << 18

// quickScan is the number of bytes up to which a loop over the characters of the subject counts
// as one step.
const quickScan = 1 << 6

// SetASCII records whether s, the subject of the matches that follow, consists of ASCII
// characters only.
func (m *Matcher) SetASCII(s wtf8.String, ascii bool) {
	m.asciiS, m.ascii = s, ascii
}

// SetPosition records a known code-unit position in s to speed up index conversions.
func (m *Matcher) SetPosition(s wtf8.String, p wtf8.Pos) {
	m.lastS, m.last = s, p
}

// Match matches re against s at the code unit index start, or after it unless re is sticky.
// It returns the start and end code unit indices of the whole match and of each capturing
// group, -1 for the groups that did not participate, or nil when there is no match.
// It returns [ErrStackOverflow] when the backtracking stack exceeds its limit.
// The result is valid until the next use of m. poller may be nil.
func (re *Regexp) Match(poller poll.Poller, m *Matcher, s wtf8.String, start int) ([]int, error) {
	return re.match(poller, m, s, start, len(s), re.flags&FlagSticky != 0)
}

// Find is like [Regexp.Match], but it finds the first match at start or after it even when re is
// sticky.
func (re *Regexp) Find(poller poll.Poller, m *Matcher, s wtf8.String, start int) ([]int, error) {
	return re.match(poller, m, s, start, len(s), false)
}

// FindBeforeEnd is like [Regexp.Find], but when s is non-empty it only attempts matches starting
// strictly before the end of s.
func (re *Regexp) FindBeforeEnd(poller poll.Poller, m *Matcher, s wtf8.String, start int) ([]int, error) {
	maxStart := len(s)
	if maxStart > 0 {
		maxStart--
	}
	return re.match(poller, m, s, start, maxStart, false)
}

func (m *Matcher) release(matched bool) {
	m.s = ""
	m.asciiS = ""
	m.lastS = ""
	m.poller = nil
	if cap(m.stack) > maxIdleStack {
		m.stack = nil
	}
	if cap(m.regs) > maxIdleRegs {
		m.regs = nil
	}
	if cap(m.looks) > maxIdleLooks {
		m.looks = nil
	}
	if cap(m.order) > maxIdleCaptures {
		m.order = nil
	}
	if !matched {
		if cap(m.caps) > maxIdleCaptures {
			m.caps = nil
			m.dirty = 0
		}
		if cap(m.out) > maxIdleCaptures {
			m.out = nil
		}
		if cap(m.capsLow) > maxIdleCaptures {
			m.capsLow = nil
		}
	}
}

func (m *Matcher) recordLastSubject(s wtf8.String) {
	m.lastLen = len(s)
	if len(s) > 0 {
		m.lastFirst = s[0]
		m.lastLast = s[len(s)-1]
	} else {
		m.lastFirst = 0
		m.lastLast = 0
	}
}

func (re *Regexp) match(poller poll.Poller, m *Matcher, s wtf8.String, start, maxStart int, sticky bool) (res []int, err error) {
	defer func() {
		m.release(res != nil && err == nil)
	}()
	prog := re.prog
	m.s = s
	m.overflow = false
	if s != m.asciiS || len(s) == 0 {
		m.asciiS, m.ascii = s, len(s) == 0 || wtf8.IsASCII(s)
	}
	// The step budget carries over from the previous match, so that a loop of cheap
	// matches still polls.
	m.poller = poller
	if prog.ncaps <= maxIdleCaptures {
		if cap(m.caps) > maxIdleCaptures {
			m.caps = nil
			m.dirty = 0
		}
		if cap(m.out) > maxIdleCaptures {
			m.out = nil
		}
		if cap(m.capsLow) > maxIdleCaptures {
			m.capsLow = nil
		}
	}
	if cap(m.caps) < prog.ncaps {
		m.caps = make([]int, prog.ncaps)
		m.dirty = prog.ncaps
	}
	m.caps = m.caps[:prog.ncaps]
	if cap(m.regs) < 2*prog.nregs {
		m.regs = make([]int, 2*prog.nregs)
	}
	m.regs = m.regs[:2*prog.nregs]

	m.maxStack = m.MaxStack
	if m.maxStack <= 0 {
		m.maxStack = defaultMaxStack
	}
	if cap(m.stack) > m.maxStack {
		m.stack = m.stack[:0:m.maxStack]
	}
	pos := m.bytePos(start)
	if pos < 0 || pos > maxStart {
		return nil, nil
	}
	if prog.unicode && m.isMiddle(pos) {
		pos -= 2
	}
	if prog.anchored {
		// Every match starts at the start of the subject, with the prefix.
		if pos != 0 || !m.hasPrefix(s, prog.prefix) {
			return nil, nil
		}
		sticky = true
	}
	// need is the position of the first prog.need at or after an earlier pos+prog.needMin.
	need := -1
	for {
		// The search for the required literal goes first, since it can skip much of the subject
		// faster than the scan for the first characters.
		if prog.need != "" && need < pos+prog.needMin {
			// A character spans at least one byte.
			from := pos + prog.needMin
			if from > len(s) {
				return nil, nil
			}
			i := index(m.poller, s[from:], prog.need, prog.needKey)
			if i < 0 {
				return nil, nil
			}
			// The search can go on for long without an attempt to match, which checks the steps.
			if m.steps -= i; m.steps <= 0 {
				m.poll()
			}
			need = from + i
			// In an ASCII subject, a character spans exactly one byte.
			if !sticky && m.ascii && prog.needMax != unbounded && need-prog.needMax > pos {
				pos = need - prog.needMax
				if pos > maxStart {
					return nil, nil
				}
			}
		}
		if !sticky {
			p := m.skip(prog, pos)
			if p < 0 || p > maxStart {
				return nil, nil
			}
			if p != pos {
				pos = p
				if prog.need != "" && need < pos+prog.needMin {
					// The literal found is too early for a match from pos.
					continue
				}
			}
			if prog.whole {
				// skip found a match. It counted the bytes before it as steps, and the match counts
				// as one, so that a loop of matches polls.
				if m.steps--; m.steps <= 0 {
					m.poll()
				}
				m.dirty = max(m.dirty, 2)
				m.caps[0], m.caps[1] = pos, pos+len(prog.prefix)
				return m.results(), nil
			}
			if m.ascii && prog.foldWhole {
				if m.steps--; m.steps <= 0 {
					m.poll()
				}
				m.dirty = max(m.dirty, 2)
				m.caps[0], m.caps[1] = pos, pos+len(prog.foldPrefix)
				return m.results(), nil
			}
		}
		if m.ascii {
			if m.runASCII(prog, pos) {
				return m.results(), nil
			}
		} else if m.run(prog, pos) {
			return m.results(), nil
		}
		if m.overflow {
			return nil, ErrStackOverflow
		}
		if sticky || pos >= maxStart {
			return nil, nil
		}
		if m.ascii {
			pos++
		} else {
			pos = m.advance(pos, prog.unicode)
			if pos > maxStart {
				return nil, nil
			}
		}
	}
}

// skip returns the first position from pos where a match can start, or -1.
func (m *Matcher) skip(prog *program, pos int) int {
	s := m.s
	if m.ascii && prog.foldPrefix != "" {
		i := indexFoldASCII(m.poller, s[pos:], prog.foldPrefix, prog.foldPrefixKey)
		if i < 0 {
			return -1
		}
		m.steps -= i
		return pos + i
	}
	if prog.prefix != "" {
		i := index(m.poller, s[pos:], prog.prefix, prog.prefixKey)
		if i < 0 {
			return -1
		}
		m.steps -= i
		return pos + i
	}
	t := prog.first
	if t == nil {
		return pos
	}
	if m.ascii && prog.firstASCIICount == 0 {
		return -1
	}
	if len(s)-pos > scanChunk {
		return m.skipLong(prog, pos)
	}
	start := pos
	if m.ascii {
		switch prog.firstASCIICount {
		case 1:
			j := strings.IndexByte(string(s[pos:]), prog.firstB0)
			if j < 0 {
				return -1
			}
			pos += j
		case 2:
			j := indexByte2(string(s[pos:]), prog.firstB0, prog.firstB1)
			if j < 0 {
				return -1
			}
			pos += j
		default:
			for pos < len(s) && !t[s[pos]] {
				pos++
			}
		}
	} else {
		for pos < len(s) && !t[s[pos]] {
			pos = m.advance(pos, prog.unicode)
		}
	}
	if pos >= len(s) {
		return -1
	}
	if pos-start > quickScan {
		m.steps -= pos - start
	}
	return pos
}

func indexByte2(s string, b0, b1 byte) int {
	i0 := strings.IndexByte(s, b0)
	if i0 < 0 {
		return strings.IndexByte(s, b1)
	}
	if i0 == 0 {
		return 0
	}
	if i1 := strings.IndexByte(s[:i0], b1); i1 >= 0 {
		return i1
	}
	return i0
}

func equalFoldASCII(poller poll.Poller, s, lower wtf8.String) bool {
	for i := range len(lower) {
		if i > 0 && i&(scanChunk-1) == 0 && poller != nil {
			poller.Poll()
		}
		c := lower[i]
		b := s[i]
		if b == c {
			continue
		}
		if c >= 'a' && c <= 'z' && b == c-32 {
			continue
		}
		return false
	}
	return true
}

func indexFoldASCII(poller poll.Poller, s, lower wtf8.String, key int) int {
	n := len(lower)
	if n > len(s) {
		return -1
	}
	if n > maxSearchLiteral {
		return twoWayIndexFoldASCII(poller, s, lower)
	}
	c := lower[key]
	isLetter := c >= 'a' && c <= 'z'
	steps := 0
	fails := 0
	for i := key; i < len(s); i++ {
		if steps >= scanChunk {
			if poller != nil {
				poller.Poll()
			}
			steps = 0
		}
		end := i + min(scanChunk, len(s)-i)
		var j int
		if isLetter {
			j = indexByte2(string(s[i:end]), c, c-32)
		} else {
			j = strings.IndexByte(string(s[i:end]), c)
		}
		if j < 0 {
			if end >= len(s) {
				return -1
			}
			steps += end - i
			i = end - 1
			continue
		}
		i += j
		start := i - key
		if start+n > len(s) {
			return -1
		}
		if equalFoldASCII(poller, s[start:start+n], lower) {
			return start
		}
		// Each failed candidate counts as a comparison of all of lower, and once those exceed a
		// linear budget, two-way search takes over.
		if fails++; fails > 16 && fails > 16+4*(start/n) {
			if k := twoWayIndexFoldASCII(poller, s[start+1:], lower); k >= 0 {
				return start + 1 + k
			}
			return -1
		}
		steps += j + n
	}
	return -1
}

func twoWayIndexFoldASCII(poller poll.Poller, s, lower wtf8.String) int {
	return xstrings.TwoWayIndex(poller, len(s), len(lower), s, lower, func(s *wtf8.String, i int) uint16 {
		c := (*s)[i]
		if c >= 'A' && c <= 'Z' {
			c += 32
		}
		return uint16(c)
	})
}

// skipLong is skip for the first characters of prog in a long rest of the subject.
func (m *Matcher) skipLong(prog *program, pos int) int {
	s := m.s
	t := prog.first
	for {
		start := pos
		stop := pos + min(scanChunk, len(s)-pos)
		if m.ascii {
			switch prog.firstASCIICount {
			case 1:
				if j := strings.IndexByte(string(s[pos:stop]), prog.firstB0); j >= 0 {
					pos += j
				} else {
					pos = stop
				}
			case 2:
				if j := indexByte2(string(s[pos:stop]), prog.firstB0, prog.firstB1); j >= 0 {
					pos += j
				} else {
					pos = stop
				}
			default:
				for pos < stop && !t[s[pos]] {
					pos++
				}
			}
		} else {
			for pos < stop && !t[s[pos]] {
				pos = m.advance(pos, prog.unicode)
			}
		}
		if pos >= len(s) {
			return -1
		}
		if pos < stop || t[s[pos]] {
			m.steps -= pos - start
			return pos
		}
		m.poll()
	}
}

// index returns the index of the first lit in s, or -1, in time linear in the lengths of s and lit.
// key is the offset in lit of the byte that the search looks for first. poller is as for
// [xstrings.Index].
func index(poller poll.Poller, s, lit wtf8.String, key int) int {
	n := len(lit)
	if key == 0 && len(s) <= scanChunk {
		return strings.Index(string(s), string(lit))
	}
	if key == 0 || len(s) > scanChunk {
		return xstrings.Index(poller, s, lit)
	}
	if n > len(s) {
		return -1
	}
	c := lit[key]
	fails := 0
	for i := key; ; i++ {
		j := strings.IndexByte(string(s[i:]), c)
		if j < 0 {
			return -1
		}
		i += j
		start := i - key
		if start+n > len(s) {
			return -1
		}
		if s[start:start+n] == lit {
			return start
		}
		// Each failed candidate counts as a comparison of all of lit, and once those exceed a
		// linear budget, xstrings.Index takes over.
		if fails++; fails > 16+4*(start/n) {
			if k := xstrings.Index(poller, s[start+1:], lit); k >= 0 {
				return start + 1 + k
			}
			return -1
		}
	}
}

// advance returns the position of the next code unit, or of the next code point in unicode mode.
func (m *Matcher) advance(pos int, unicodeMode bool) int {
	s := m.s
	b := s[pos]
	switch {
	case b < 0x80:
		return pos + 1
	case b < 0xC0:
		return pos + 2
	case b < 0xE0:
		return pos + 2
	case b < 0xF0:
		return pos + 3
	}
	if unicodeMode {
		return pos + 4
	}
	return pos + 2
}

func (m *Matcher) isMiddle(pos int) bool {
	return pos < len(m.s) && m.s[pos]&0xC0 == 0x80
}

// bytePos converts the code unit index u to a position, or returns -1 when u is out of range.
func (m *Matcher) bytePos(u int) int {
	if u < 0 {
		return -1
	}
	if m.ascii {
		if u > len(m.s) {
			return -1
		}
		return u
	}
	from := wtf8.Pos{}
	if m.lastS == m.s {
		from = m.last
	}
	p := wtf8.Seek(m.s, from, u)
	m.lastS, m.last = m.s, p
	if p.Unit < u {
		return -1
	}
	if p.Low {
		return p.Byte + 2
	}
	return p.Byte
}

// unitIndex converts the position pos to a code unit index.
func (m *Matcher) unitIndex(pos int) int {
	if m.ascii {
		return pos
	}
	s := m.s
	p := wtf8.Pos{}
	if m.lastS == s {
		p = m.last
		if p.Low {
			p.Low = false
			p.Unit--
		}
	}
	// A middle position is one code unit after the start of its sequence.
	q, middle := pos, m.isMiddle(pos)
	if middle {
		q -= 2
	}
	var u int
	switch {
	case q >= p.Byte:
		u = p.Unit + m.countUnits(s[p.Byte:q])
	case q < p.Byte/2:
		u = m.countUnits(s[:q])
	default:
		u = p.Unit - m.countUnits(s[q:p.Byte])
	}
	m.lastS, m.last = s, wtf8.Pos{Unit: u, Byte: q}
	if middle {
		return u + 1
	}
	return u
}

// countUnits returns the number of UTF-16 code units of s, polling periodically on long slices.
func (m *Matcher) countUnits(s wtf8.String) int {
	if len(s) <= scanChunk {
		if len(s) > quickScan {
			m.steps -= len(s)
			if m.steps <= 0 {
				m.poll()
			}
		}
		return countUnits(s)
	}
	u := 0
	for len(s) > 0 {
		n := wtf8.ChunkEnd(s, scanChunk)
		u += countUnits(s[:n])
		s = s[n:]
		m.poll()
	}
	return u
}

// countUnits returns the number of code units of s, which holds whole characters.
func countUnits(s wtf8.String) int {
	const high = 0x8080808080808080
	// Each byte is one code unit, except that a continuation byte is none and the first byte
	// of a four-byte sequence is two.
	n := len(s)
	for len(s) >= 8 {
		x := uint64(s[0]) | uint64(s[1])<<8 | uint64(s[2])<<16 | uint64(s[3])<<24 |
			uint64(s[4])<<32 | uint64(s[5])<<40 | uint64(s[6])<<48 | uint64(s[7])<<56
		s = s[8:]
		if x&high == 0 {
			continue
		}
		n -= bits.OnesCount64(x & ^(x << 1) & high)
		n += bits.OnesCount64(x & (x << 1) & (x << 2) & (x << 3) & high)
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c&0xC0 == 0x80:
			n--
		case c >= 0xF0:
			n++
		}
	}
	return n
}

func (m *Matcher) results() []int {
	m.recordLastSubject(m.s)
	n := len(m.caps)
	if !m.ascii || cap(m.out) < n || n > pollInterval {
		return m.resultsSlow()
	}
	out := m.out[:n]
	m.out = out
	for i := 0; i < n; i += 2 {
		a, b := m.caps[i], m.caps[i+1]
		if a < 0 || b < 0 {
			a, b = -1, -1
		}
		out[i], out[i+1] = a, b
	}
	return out
}

//go:noinline
func (m *Matcher) resultsSlow() []int {
	n := len(m.caps)
	if cap(m.out) < n {
		m.out = make([]int, n)
	}
	m.out = m.out[:n]
	if m.ascii {
		for i := 0; i < n; i += 2 {
			if i > 0 && i&(pollInterval-1) == 0 {
				m.poll()
			}
			a, b := m.caps[i], m.caps[i+1]
			if a < 0 || b < 0 {
				a, b = -1, -1
			}
			m.out[i], m.out[i+1] = a, b
		}
		return m.out
	}
	if cap(m.capsLow) < n {
		m.capsLow = make([]bool, n)
	}
	m.capsLow = m.capsLow[:n]
	if n == 2 {
		if m.caps[0] < 0 || m.caps[1] < 0 {
			m.out[0], m.out[1] = -1, -1
			m.capsLow[0], m.capsLow[1] = false, false
			return m.out
		}
		m.capsLow[0] = m.isMiddle(m.caps[0])
		m.capsLow[1] = m.isMiddle(m.caps[1])
		m.out[0] = m.unitIndex(m.caps[0])
		m.out[1] = m.unitIndex(m.caps[1])
		return m.out
	}
	return m.resultsNonASCIIMany()
}

//go:noinline
func (m *Matcher) resultsNonASCIIMany() []int {
	n := len(m.caps)
	// Sort participating capture endpoints by byte offset and sweep once so converting many
	// nested or out-of-order captures scans the subject at most once.
	m.order = m.order[:0]
	for i := 0; i < n; i += 2 {
		if i > 0 && i&(pollInterval-1) == 0 {
			m.poll()
		}
		if m.caps[i] < 0 || m.caps[i+1] < 0 {
			m.out[i], m.out[i+1] = -1, -1
			m.capsLow[i], m.capsLow[i+1] = false, false
			continue
		}
		m.order = append(m.order, i, i+1)
	}
	if len(m.order) == 0 {
		return m.out
	}
	poll.SortFunc(m.poller, m.order, pollInterval, func(a, b int) int {
		return cmp.Compare(m.caps[a], m.caps[b])
	})
	idx0 := m.order[0]
	p0 := m.caps[idx0]
	m.capsLow[idx0] = m.isMiddle(p0)
	u0 := m.unitIndex(p0)
	m.out[idx0] = u0
	prevP, prevOut, prevLow := p0, u0, m.capsLow[idx0]
	curByte, curUnit := m.last.Byte, m.last.Unit
	s := m.s
	for k := 1; k < len(m.order); k++ {
		if k&(pollInterval-1) == 0 {
			m.poll()
		}
		idx := m.order[k]
		p := m.caps[idx]
		if p == prevP {
			m.out[idx] = prevOut
			m.capsLow[idx] = prevLow
			continue
		}
		q, middle := p, m.isMiddle(p)
		if middle {
			q -= 2
		}
		if q > curByte {
			curUnit += m.countUnits(s[curByte:q])
			curByte = q
		}
		out := curUnit
		if middle {
			out++
		}
		m.out[idx] = out
		m.capsLow[idx] = middle
		prevP, prevOut, prevLow = p, out, middle
	}
	m.lastS, m.last = s, wtf8.Pos{Unit: curUnit, Byte: curByte}
	return m.out
}

// HasLastSubject reports whether s matches the subject of the last match held by m.
func (m *Matcher) HasLastSubject(s wtf8.String) bool {
	if len(s) != m.lastLen {
		return false
	}
	return len(s) == 0 || s[0] == m.lastFirst && s[len(s)-1] == m.lastLast
}

// Span returns the positions in the subject of the start and the end of the capture i of the last
// match, which must have matched. They are valid until the next match.
func (m *Matcher) Span(i int) (start, end wtf8.Pos) {
	return m.position(2 * i), m.position(2*i + 1)
}

// position returns the position of the element k of the captures of the last match. A position in
// the middle of a four-byte sequence is its low surrogate.
func (m *Matcher) position(k int) wtf8.Pos {
	pos, unit := m.caps[k], m.out[k]
	if !m.ascii && k < len(m.capsLow) && m.capsLow[k] {
		return wtf8.Pos{Unit: unit, Byte: pos - 2, Low: true}
	}
	return wtf8.Pos{Unit: unit, Byte: pos}
}

// next reads the character at pos. It returns the character and the position after it,
// or -1 at the end of the input.
func (m *Matcher) next(pos int, unicodeMode bool) (rune, int) {
	s := m.s
	if pos >= len(s) {
		return 0, -1
	}
	b := s[pos]
	switch {
	case b < 0x80:
		return rune(b), pos + 1
	case b < 0xC0:
		r := decode4(s[pos-2:])
		return 0xDC00 + (r-0x10000)&0x3FF, pos + 2
	case b < 0xE0:
		return rune(b&0x1F)<<6 | rune(s[pos+1]&0x3F), pos + 2
	case b < 0xF0:
		return rune(b&0x0F)<<12 | rune(s[pos+1]&0x3F)<<6 | rune(s[pos+2]&0x3F), pos + 3
	}
	r := decode4(s[pos:])
	if unicodeMode {
		return r, pos + 4
	}
	return 0xD800 + (r-0x10000)>>10, pos + 2
}

// prev reads the character before pos. It returns the character and its position,
// or -1 at the start of the input.
func (m *Matcher) prev(pos int, unicodeMode bool) (rune, int) {
	s := m.s
	if pos <= 0 {
		return 0, -1
	}
	if m.isMiddle(pos) {
		r := decode4(s[pos-2:])
		return 0xD800 + (r-0x10000)>>10, pos - 2
	}
	b := s[pos-1]
	if b < 0x80 {
		return rune(b), pos - 1
	}
	q := pos - 1
	for s[q]&0xC0 == 0x80 {
		q--
	}
	if s[q] >= 0xF0 {
		r := decode4(s[q:])
		if unicodeMode {
			return r, q
		}
		return 0xDC00 + (r-0x10000)&0x3FF, q + 2
	}
	r, _ := wtf8.DecodeRune(s[q:])
	return r, q
}

func decode4(s wtf8.String) rune {
	return rune(s[0]&0x07)<<18 | rune(s[1]&0x3F)<<12 | rune(s[2]&0x3F)<<6 | rune(s[3]&0x3F)
}

func isLineTerminator(r rune) bool {
	return r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029
}

func (m *Matcher) isWordAt(r rune, extended bool) bool {
	if r < 0x80 {
		return wordASCII[r>>6]&(1<<(r&63)) != 0
	}
	return extended && (r == 0x17F || r == 0x212A)
}

var wordASCII = newClass(wordSet).ascii

//go:noinline
func (m *Matcher) growStack(need int) bool {
	if need > m.maxStack {
		m.stack = nil
		m.overflow = true
		return false
	}
	c := max(min(max(cap(m.stack)*2, 64), m.maxStack), need)
	ns := make([]frame, len(m.stack), c)
	copy(ns, m.stack)
	m.stack = ns
	return true
}

//go:noinline
func (m *Matcher) growStackOne() bool {
	return m.growStack(len(m.stack) + 1)
}

func (m *Matcher) push(f frame) bool {
	if len(m.stack) == cap(m.stack) {
		if !m.growStackOne() {
			return false
		}
	}
	m.stack = append(m.stack, f)
	return true
}

func (m *Matcher) setCap(i, pos int) bool {
	if len(m.stack) == cap(m.stack) {
		if !m.growStackOne() {
			return false
		}
	}
	m.stack = append(m.stack, frame{kind: fCap, n: i, pos: m.caps[i]})
	m.caps[i] = pos
	return true
}

func (m *Matcher) setReg(i, v int) bool {
	if len(m.stack) == cap(m.stack) {
		if !m.growStackOne() {
			return false
		}
	}
	m.stack = append(m.stack, frame{kind: fReg, n: i, pos: m.regs[i]})
	m.regs[i] = v
	return true
}

func (m *Matcher) poll() {
	m.steps = pollInterval
	if m.poller != nil {
		m.poller.Poll()
	}
}

// run tries to match prog at pos.
func (m *Matcher) run(prog *program, pos int) bool {
	// A failed attempt restores every capture but the start of the match. A match, or one that
	// the poller stops, leaves them set.
	c := m.caps[:m.dirty]
	for i := range c {
		if i > 0 && i&(pollInterval-1) == 0 {
			m.poll()
		}
		c[i] = -1
	}
	m.dirty = len(m.caps)
	m.stack = m.stack[:0]
	m.looks = m.looks[:0]
	m.maxStack = m.MaxStack
	if m.maxStack <= 0 {
		m.maxStack = defaultMaxStack
	}
	if cap(m.stack) > m.maxStack {
		m.stack = m.stack[:0:m.maxStack]
	}
	insts := prog.insts
	uni := prog.unicode
	s := m.s
	// insts[0] saves the start of the match, which no alternative needs to restore.
	m.caps[0] = pos
	pc := 1
	for {
		if m.steps--; m.steps <= 0 {
			m.poll()
		}
		in := &insts[pc]
		switch in.op {
		case iMatch:
			return true
		case iChar:
			var r rune
			var p int
			if in.back {
				r, p = m.prev(pos, uni)
			} else if pos < len(s) && s[pos] < 0x80 {
				r, p = rune(s[pos]), pos+1
			} else {
				r, p = m.next(pos, uni)
			}
			if p < 0 || r != rune(in.n) {
				goto fail
			}
			pos = p
			pc++
		case iSet:
			var r rune
			var p int
			if in.back {
				r, p = m.prev(pos, uni)
			} else if pos < len(s) && s[pos] < 0x80 {
				r, p = rune(s[pos]), pos+1
			} else {
				r, p = m.next(pos, uni)
			}
			if p < 0 || !in.cls.has(r) {
				goto fail
			}
			pos = p
			pc++
		case iFoldRun:
			end, ok := m.foldRun(prog.runs[in.n], pos, in.back, prog.unicode)
			if !ok {
				goto fail
			}
			pos = end
			pc++
		case iStr:
			lit := prog.strs[in.n]
			if len(lit) > quickScan && len(lit) <= scanChunk {
				m.steps -= len(lit)
			}
			if !m.hasPrefix(s[pos:], lit) {
				goto fail
			}
			pos += len(lit)
			pc++
		case iJmp:
			pc = int(in.x)
		case iSplit:
			if !m.push(frame{kind: fChoice, pc: in.y, pos: pos}) {
				return false
			}
			pc = int(in.x)
		case iSave:
			if old := m.caps[in.n]; old != pos {
				if !m.push(frame{kind: fCap, n: int(in.n), pos: old}) {
					return false
				}
				m.caps[in.n] = pos
			}
			pc++
		case iLineStart:
			if pos != 0 {
				if in.n == 0 {
					goto fail
				}
				if r, _ := m.prev(pos, uni); !isLineTerminator(r) {
					goto fail
				}
			}
			pc++
		case iLineEnd:
			if pos != len(s) {
				if in.n == 0 {
					goto fail
				}
				if r, _ := m.next(pos, uni); !isLineTerminator(r) {
					goto fail
				}
			}
			pc++
		case iWordB:
			a, b := false, false
			if r, p := m.prev(pos, uni); p >= 0 {
				a = m.isWordAt(r, in.n == 1)
			}
			if r, p := m.next(pos, uni); p >= 0 {
				b = m.isWordAt(r, in.n == 1)
			}
			if (a != b) == in.neg {
				goto fail
			}
			pc++
		case iBackref:
			p, ok := m.backref(prog, in, pos, uni)
			if !ok {
				goto fail
			}
			pos = p
			pc++
		case iLookStart:
			m.looks = append(m.looks, len(m.stack))
			if !m.push(frame{kind: fLook, pc: int32(pc), pos: pos}) {
				return false
			}
			pc++
		case iLookEnd:
			mark := m.looks[len(m.looks)-1]
			m.looks = m.looks[:len(m.looks)-1]
			start := &insts[in.x]
			pos = m.stack[mark].pos
			if start.neg {
				// The lookaround matched, so it fails: undo what it did.
				m.unwind(mark)
				goto fail
			}
			// Keep the effects but drop the alternatives inside the lookaround.
			out := mark
			for i, f := range m.stack[mark+1:] {
				if i > 0 && i&(pollInterval-1) == 0 {
					m.poll()
				}
				if f.kind == fCap || f.kind == fReg {
					m.stack[out] = f
					out++
				}
			}
			m.stack = m.stack[:out]
			pc = int(start.x)
		case iRepStart:
			if !m.setReg(int(in.n), 0) {
				return false
			}
			pc++
		case iRepCheck:
			c := m.regs[in.n]
			switch {
			case in.z != unbounded && c >= int(in.z):
				pc = int(in.x)
			case c < int(in.y):
				pc++
			case in.greedy:
				if !m.push(frame{kind: fChoice, pc: in.x, pos: pos}) {
					return false
				}
				pc++
			default:
				if !m.push(frame{kind: fChoice, pc: int32(pc + 1), pos: pos}) {
					return false
				}
				pc = int(in.x)
			}
		case iRepBody:
			if !m.markIteration(in, pos) {
				return false
			}
			pc++
		case iRepEnd:
			if !m.repEnd(in, pos) {
				goto fail
			}
			pc = int(in.x)
		case iStar:
			var pos2 int
			var ok bool
			if len(s)-pos > scanChunk {
				pos2, ok = m.starLong(in, pc, pos, uni)
			} else {
				pos2, ok = m.star(in, pc, s, pos, uni)
				if pos2-pos > quickScan {
					m.steps -= pos2 - pos
				}
			}
			if !ok {
				goto fail
			}
			pos = pos2
			pc++
		}
		continue

	fail:
		for {
			if len(m.stack) == 0 {
				if !m.overflow {
					m.dirty = 0
				}
				return false
			}
			if m.steps--; m.steps <= 0 {
				m.poll()
			}
			f := m.stack[len(m.stack)-1]
			m.stack = m.stack[:len(m.stack)-1]
			switch f.kind {
			case fChoice:
				pc, pos = int(f.pc), f.pos
			case fCap:
				m.caps[f.n] = f.pos
				continue
			case fReg:
				m.regs[f.n] = f.pos
				continue
			case fLook:
				m.looks = m.looks[:len(m.looks)-1]
				start := &insts[f.pc]
				if !start.neg {
					continue
				}
				// The negative lookaround did not match, so it succeeds.
				pc, pos = int(start.x), f.pos
			case fStar:
				// Give back one character.
				_, p := m.prev(f.pos, uni)
				if p > f.n {
					if !m.push(frame{kind: fStar, pc: f.pc, pos: p, n: f.n}) {
						continue
					}
				}
				pc, pos = int(f.pc)+1, p
			case fLazyStar:
				// Take one more character.
				in := &insts[f.pc]
				p, ok := m.oneChar(in, f.pos, uni)
				if !ok {
					continue
				}
				if in.y == unbounded || f.n+1 < int(in.y) {
					if !m.push(frame{kind: fLazyStar, pc: f.pc, pos: p, n: f.n + 1}) {
						continue
					}
				}
				pc, pos = int(f.pc)+1, p
			case fRepSkip:
				nextPC, nextPos, ok := m.repSkipBacktrack(f)
				if !ok {
					continue
				}
				pc, pos = nextPC, nextPos
			}
			break
		}
	}
}

func nextLiteralByte(prog *program, next *inst) (byte, bool) {
	if next.back || next.fold {
		return 0, false
	}
	if next.op == iChar && next.n < 0x80 {
		return byte(next.n), true
	}
	if next.op == iStr {
		if lit := prog.strs[next.n]; len(lit) > 0 && lit[0] < 0x80 {
			return lit[0], true
		}
	}
	return 0, false
}

// starASCIIScan advances pos up to limit while bytes match the iStar in on an ASCII subject.
func starASCIIScan(in *inst, s wtf8.String, pos, limit int) int {
	if in.cls != nil {
		cls := in.cls
		switch cls.negCount {
		case 255:
			return limit
		case 1:
			if idx := strings.IndexByte(string(s[pos:limit]), cls.neg0); idx >= 0 {
				return pos + idx
			}
			return limit
		case 2:
			b0, b1 := cls.neg0, cls.neg1
			m0 := uint64(b0) * 0x0101010101010101
			m1 := uint64(b1) * 0x0101010101010101
			for pos+8 <= limit {
				w := uint64(s[pos]) | uint64(s[pos+1])<<8 | uint64(s[pos+2])<<16 | uint64(s[pos+3])<<24 |
					uint64(s[pos+4])<<32 | uint64(s[pos+5])<<40 | uint64(s[pos+6])<<48 | uint64(s[pos+7])<<56
				x0 := w ^ m0
				z0 := (x0 - 0x0101010101010101) &^ x0 & 0x8080808080808080
				x1 := w ^ m1
				z1 := (x1 - 0x0101010101010101) &^ x1 & 0x8080808080808080
				if z := z0 | z1; z != 0 {
					return pos + bits.TrailingZeros64(z)>>3
				}
				pos += 8
			}
			for pos < limit && s[pos] != b0 && s[pos] != b1 {
				pos++
			}
			return pos
		default:
			for pos < limit {
				b := s[pos]
				if cls.ascii[b>>6]&(1<<(b&63)) == 0 {
					break
				}
				pos++
			}
			return pos
		}
	}
	if in.n >= 0x80 {
		return pos
	}
	ch := byte(in.n)
	for pos < limit && s[pos] == ch {
		pos++
	}
	return pos
}

// runASCII is run specialized for pure-ASCII subjects.
func (m *Matcher) runASCII(prog *program, pos int) bool {
	c := m.caps[:m.dirty]
	for i := range c {
		if i > 0 && i&(pollInterval-1) == 0 {
			m.poll()
		}
		c[i] = -1
	}
	m.dirty = len(m.caps)
	m.stack = m.stack[:0]
	m.looks = m.looks[:0]
	insts := prog.insts
	uni := prog.unicode
	s := m.s
	steps := m.steps
	m.caps[0] = pos
	pc := 1
	for {
		if steps--; steps <= 0 {
			m.poll()
			steps = m.steps
		}
		in := &insts[pc]
		switch in.op {
		case iMatch:
			m.steps = steps
			return true
		case iChar:
			if in.back {
				if pos <= 0 || int32(s[pos-1]) != in.n {
					goto fail
				}
				pos--
			} else {
				if pos >= len(s) || int32(s[pos]) != in.n {
					goto fail
				}
				pos++
			}
			pc++
		case iSet:
			if in.back {
				if pos <= 0 {
					goto fail
				}
				b := s[pos-1]
				if in.cls.ascii[b>>6]&(1<<(b&63)) == 0 {
					goto fail
				}
				pos--
			} else {
				if pos >= len(s) {
					goto fail
				}
				b := s[pos]
				if in.cls.ascii[b>>6]&(1<<(b&63)) == 0 {
					goto fail
				}
				pos++
			}
			pc++
		case iFoldRun:
			m.steps = steps
			end, ok := m.foldRun(prog.runs[in.n], pos, in.back, prog.unicode)
			steps = m.steps
			if !ok {
				goto fail
			}
			pos = end
			pc++
		case iStr:
			lit := prog.strs[in.n]
			if len(lit) > scanChunk {
				m.steps = steps
				ok := m.hasPrefix(s[pos:], lit)
				steps = m.steps
				if !ok {
					goto fail
				}
			} else {
				if len(lit) > quickScan {
					steps -= len(lit)
				}
				if len(s)-pos < len(lit) || s[pos:pos+len(lit)] != lit {
					goto fail
				}
			}
			pos += len(lit)
			pc++
		case iJmp:
			pc = int(in.x)
		case iSplit:
			if !m.push(frame{kind: fChoice, pc: in.y, pos: pos}) {
				m.steps = steps
				return false
			}
			pc = int(in.x)
		case iSave:
			if old := m.caps[in.n]; old != pos {
				if !m.push(frame{kind: fCap, n: int(in.n), pos: old}) {
					m.steps = steps
					return false
				}
				m.caps[in.n] = pos
			}
			pc++
		case iLineStart:
			if pos != 0 {
				if in.n == 0 {
					goto fail
				}
				b := s[pos-1]
				if b != '\n' && b != '\r' {
					goto fail
				}
			}
			pc++
		case iLineEnd:
			if pos != len(s) {
				if in.n == 0 {
					goto fail
				}
				b := s[pos]
				if b != '\n' && b != '\r' {
					goto fail
				}
			}
			pc++
		case iWordB:
			a := pos > 0 && wordASCII[s[pos-1]>>6]&(1<<(s[pos-1]&63)) != 0
			b := pos < len(s) && wordASCII[s[pos]>>6]&(1<<(s[pos]&63)) != 0
			if (a != b) == in.neg {
				goto fail
			}
			pc++
		case iBackref:
			m.steps = steps
			p, ok := m.backref(prog, in, pos, uni)
			steps = m.steps
			if !ok {
				goto fail
			}
			pos = p
			pc++
		case iLookStart:
			m.looks = append(m.looks, len(m.stack))
			if !m.push(frame{kind: fLook, pc: int32(pc), pos: pos}) {
				m.steps = steps
				return false
			}
			pc++
		case iLookEnd:
			mark := m.looks[len(m.looks)-1]
			m.looks = m.looks[:len(m.looks)-1]
			start := &insts[in.x]
			pos = m.stack[mark].pos
			if start.neg {
				m.steps = steps
				m.unwind(mark)
				steps = m.steps
				goto fail
			}
			out := mark
			for i, f := range m.stack[mark+1:] {
				if i > 0 && i&(pollInterval-1) == 0 {
					m.poll()
					steps = m.steps
				}
				if f.kind == fCap || f.kind == fReg {
					m.stack[out] = f
					out++
				}
			}
			m.stack = m.stack[:out]
			pc = int(start.x)
		case iRepStart:
			if !m.setReg(int(in.n), 0) {
				m.steps = steps
				return false
			}
			pc++
		case iRepCheck:
			c := m.regs[in.n]
			switch {
			case in.z != unbounded && c >= int(in.z):
				pc = int(in.x)
			case c < int(in.y):
				pc++
			case in.greedy:
				if !m.push(frame{kind: fChoice, pc: in.x, pos: pos}) {
					m.steps = steps
					return false
				}
				pc++
			default:
				if !m.push(frame{kind: fChoice, pc: int32(pc + 1), pos: pos}) {
					m.steps = steps
					return false
				}
				pc = int(in.x)
			}
		case iRepBody:
			m.steps = steps
			ok := m.markIteration(in, pos)
			steps = m.steps
			if !ok {
				return false
			}
			pc++
		case iRepEnd:
			m.steps = steps
			ok := m.repEnd(in, pos)
			steps = m.steps
			if !ok {
				goto fail
			}
			pc = int(in.x)
		case iStar:
			if len(s)-pos > scanChunk || !in.greedy {
				var pos2 int
				var ok bool
				if len(s)-pos > scanChunk {
					m.steps = steps
					pos2, ok = m.starLong(in, pc, pos, uni)
					steps = m.steps
				} else {
					pos2, ok = m.star(in, pc, s, pos, uni)
					if pos2-pos > quickScan {
						steps -= pos2 - pos
					}
				}
				if !ok {
					goto fail
				}
				pos = pos2
				pc++
				continue
			}
			minCount, maxCount := int(in.x), int(in.y)
			limit := len(s)
			if maxCount != unbounded && maxCount < limit-pos {
				limit = pos + maxCount
			}
			hi := starASCIIScan(in, s, pos, limit)
			if hi-pos > quickScan {
				steps -= hi - pos
			}
			if hi-pos < minCount {
				goto fail
			}
			minPos := pos + minCount
			if maxCount != unbounded && maxCount == minCount {
				pos = minPos
				pc++
				continue
			}
			if target, ok := nextLiteralByte(prog, &insts[pc+1]); ok {
				searchEnd := min(hi+1, len(s))
				if minPos >= searchEnd {
					goto fail
				}
				idx := strings.LastIndexByte(string(s[minPos:searchEnd]), target)
				if idx < 0 {
					goto fail
				}
				p := minPos + idx
				if p > minPos {
					if !m.push(frame{kind: fStar, pc: int32(pc), pos: p, n: minPos}) {
						m.steps = steps
						return false
					}
				}
				pos = p
				pc++
				continue
			}
			if hi > minPos {
				if !m.push(frame{kind: fStar, pc: int32(pc), pos: hi, n: minPos}) {
					m.steps = steps
					return false
				}
			}
			pos = hi
			pc++
		}
		continue

	fail:
		for {
			if len(m.stack) == 0 {
				m.steps = steps
				if !m.overflow {
					m.dirty = 0
				}
				return false
			}
			if steps--; steps <= 0 {
				m.poll()
				steps = m.steps
			}
			f := m.stack[len(m.stack)-1]
			m.stack = m.stack[:len(m.stack)-1]
			switch f.kind {
			case fChoice:
				pc, pos = int(f.pc), f.pos
			case fCap:
				m.caps[f.n] = f.pos
				continue
			case fReg:
				m.regs[f.n] = f.pos
				continue
			case fLook:
				m.looks = m.looks[:len(m.looks)-1]
				start := &insts[f.pc]
				if !start.neg {
					continue
				}
				pc, pos = int(start.x), f.pos
			case fStar:
				if target, ok := nextLiteralByte(prog, &insts[f.pc+1]); ok {
					if f.pos <= f.n {
						continue
					}
					idx := -1
					for hi := f.pos; hi > f.n; {
						lo := max(f.n, hi-scanChunk)
						scanned := hi - lo
						if scanned > quickScan {
							steps -= scanned
						}
						if j := strings.LastIndexByte(string(s[lo:hi]), target); j >= 0 {
							idx = (lo - f.n) + j
							break
						}
						hi = lo
						if hi > f.n && steps <= 0 {
							m.poll()
							steps = m.steps
						}
					}
					if idx < 0 {
						continue
					}
					p := f.n + idx
					if p > f.n {
						if !m.push(frame{kind: fStar, pc: f.pc, pos: p, n: f.n}) {
							continue
						}
					}
					pc, pos = int(f.pc)+1, p
				} else {
					p := f.pos - 1
					if p > f.n {
						if !m.push(frame{kind: fStar, pc: f.pc, pos: p, n: f.n}) {
							continue
						}
					}
					pc, pos = int(f.pc)+1, p
				}
			case fLazyStar:
				in := &insts[f.pc]
				if f.pos >= len(s) {
					continue
				}
				b := s[f.pos]
				if in.cls != nil {
					if in.cls.ascii[b>>6]&(1<<(b&63)) == 0 {
						continue
					}
				} else if int32(b) != in.n {
					continue
				}
				p := f.pos + 1
				if in.y == unbounded || f.n+1 < int(in.y) {
					if !m.push(frame{kind: fLazyStar, pc: f.pc, pos: p, n: f.n + 1}) {
						continue
					}
				}
				pc, pos = int(f.pc)+1, p
			case fRepSkip:
				m.steps = steps
				nextPC, nextPos, ok := m.repSkipBacktrack(f)
				steps = m.steps
				if !ok {
					continue
				}
				pc, pos = nextPC, nextPos
			}
			break
		}
	}
}

func (m *Matcher) hasPrefix(s, prefix wtf8.String) bool {
	if len(s) < len(prefix) {
		return false
	}
	if len(prefix) <= scanChunk {
		return s[:len(prefix)] == prefix
	}
	for off := 0; off < len(prefix); {
		if off > 0 {
			m.poll()
		}
		end := off + min(scanChunk, len(prefix)-off)
		if s[off:end] != prefix[off:end] {
			return false
		}
		off = end
	}
	return true
}

// The registers of a loop: regs[n] is the count. The start of the current iteration is kept
// in regs[nregs+n] encoded as:
//   - pos << 1 (>= 0): first outcome O_1 of the current iteration has not reached iRepEnd yet;
//   - ^(pos << 1) (< 0, bit 0 of ^raw == 0): O_1 has already reached iRepEnd;
//   - ^((pos << 1) | 1) (< 0, bit 0 of ^raw == 1): skip O_1 once during fRepSkip replay.

func (m *Matcher) markIteration(in *inst, pos int) bool {
	for i := int(in.y); i < int(in.z); i++ {
		if k := i - int(in.y); k > 0 && k&(pollInterval-1) == 0 {
			m.poll()
		}
		if m.caps[i] >= 0 {
			if !m.setCap(i, -1) {
				return false
			}
		}
	}
	return m.setReg(len(m.regs)/2+int(in.n), pos<<1)
}

func (m *Matcher) repEnd(in *inst, pos int) bool {
	r := int(in.n)
	startReg := len(m.regs)/2 + r
	raw := m.regs[startReg]
	var startPos int
	first := raw >= 0
	if first {
		startPos = raw >> 1
	} else {
		inv := ^raw
		if inv&1 != 0 {
			// Replaying a skipped mandatory iteration: discard the duplicate first outcome O_1.
			m.regs[startReg] = ^(inv &^ 1)
			return false
		}
		startPos = inv >> 1
	}
	c := m.regs[r]
	if c >= int(in.y) && pos == startPos {
		return false
	}
	if first {
		m.regs[startReg] = ^(startPos << 1)
		if c < int(in.y)-1 && pos == startPos {
			// Scan back to markIteration's fReg(startReg) to see whether sub left any choices.
			bodyMark := len(m.stack)
			hasChoice := false
			steps := 0
			for i, f := range slices.Backward(m.stack) {
				if steps++; steps&(pollInterval-1) == 0 {
					m.poll()
				}
				if f.kind == fReg && f.n == startReg {
					bodyMark = i + 1
					break
				}
				if f.kind != fCap && f.kind != fReg {
					hasChoice = true
				}
			}
			if !hasChoice {
				// sub has only this single zero-width outcome; remaining mandatory iterations repeat it identically.
				return m.setReg(r, int(in.y))
			}
			// sub has backtracking choices: fast-forward the mandatory count to min and splice a
			// compact fRepSkip frame below sub's own frames so backtracking replays iterations
			// min-1..c+1 (skipping O_1) before unwinding iteration c.
			tailLen := len(m.stack) - bodyMark
			if len(m.stack)+2 > cap(m.stack) {
				if !m.growStack(len(m.stack) + 2) {
					return false
				}
			}
			m.stack = m.stack[:len(m.stack)+2]
			copy(m.stack[bodyMark+2:], m.stack[bodyMark:bodyMark+tailLen])
			m.stack[bodyMark] = frame{kind: fReg, n: r, pos: c}
			m.stack[bodyMark+1] = frame{kind: fRepSkip, pc: in.x, pos: startPos, n: int(in.y) - 1}
			m.regs[r] = int(in.y) - 1
			return m.setReg(r, int(in.y))
		}
	}
	return m.setReg(r, c+1)
}

func (m *Matcher) repSkipBacktrack(f frame) (pc, pos int, ok bool) {
	base := m.stack[len(m.stack)-1]
	r, lo := base.n, base.pos
	if f.n <= lo {
		return 0, 0, false
	}
	nextN := f.n - 1
	if !m.push(frame{kind: fRepSkip, pc: f.pc, pos: f.pos, n: nextN}) {
		return 0, 0, false
	}
	m.regs[r] = nextN
	m.regs[len(m.regs)/2+r] = ^((f.pos << 1) | 1)
	return int(f.pc) + 2, f.pos, true
}

// unwind pops the frames down to and including the frame at mark, undoing their effects.
func (m *Matcher) unwind(mark int) {
	steps := 0
	for len(m.stack) > mark {
		if steps++; steps&(pollInterval-1) == 0 {
			m.poll()
		}
		f := m.stack[len(m.stack)-1]
		m.stack = m.stack[:len(m.stack)-1]
		switch f.kind {
		case fCap:
			m.caps[f.n] = f.pos
		case fReg:
			m.regs[f.n] = f.pos
		case fLook:
			if len(m.stack) > mark {
				m.looks = m.looks[:len(m.looks)-1]
			}
		}
	}
}

// oneChar matches the single character of the iStar in at pos.
func (m *Matcher) oneChar(in *inst, pos int, uni bool) (int, bool) {
	s := m.s
	var r rune
	var p int
	if pos < len(s) && s[pos] < 0x80 {
		r, p = rune(s[pos]), pos+1
	} else {
		r, p = m.next(pos, uni)
		if p < 0 {
			return 0, false
		}
	}
	if in.cls != nil {
		if !in.cls.has(r) {
			return 0, false
		}
	} else if r != rune(in.n) {
		return 0, false
	}
	return p, true
}

// star runs the iStar in at pc from pos. It returns the position that it reached, also when it
// fails. s is the subject, or a part from its start that the characters that in can give back
// must start in.
func (m *Matcher) star(in *inst, pc int, s wtf8.String, pos int, uni bool) (int, bool) {
	minCount, maxCount := int(in.x), int(in.y)
	for range minCount {
		p, ok := m.oneChar(in, pos, uni)
		if !ok {
			return pos, false
		}
		pos = p
	}
	if maxCount != unbounded && maxCount == minCount {
		return pos, true
	}
	if !in.greedy {
		if pos < len(s) {
			if !m.push(frame{kind: fLazyStar, pc: int32(pc), pos: pos, n: minCount}) {
				return pos, false
			}
		}
		return pos, true
	}
	minPos := pos
	n := minCount
	if m.ascii {
		limit := len(s)
		if maxCount != unbounded && maxCount-n < limit-pos {
			limit = pos + (maxCount - n)
		}
		pos = starASCIIScan(in, s, pos, limit)
	} else if in.cls != nil {
		cls := in.cls
		set := cls.set
		// lo and hi bound the range of the set that held the last character. Consecutive
		// characters are usually in the same range.
		lo, hi := rune(1), rune(0)
		for pos < len(s) && (maxCount == unbounded || n < maxCount) {
			b := s[pos]
			if b < 0x80 {
				if cls.ascii[b>>6]&(1<<(b&63)) == 0 {
					break
				}
				pos++
				n++
				continue
			}
			var r rune
			var p int
			switch {
			case b >= 0xC0 && b < 0xE0 && pos+1 < len(s):
				r, p = rune(b&0x1F)<<6|rune(s[pos+1]&0x3F), pos+2
			case b >= 0xE0 && b < 0xF0 && pos+2 < len(s):
				r, p = rune(b&0x0F)<<12|rune(s[pos+1]&0x3F)<<6|rune(s[pos+2]&0x3F), pos+3
			case b >= 0xF0 && uni && pos+3 < len(s):
				r, p = decode4(s[pos:]), pos+4
			default:
				r, p = m.next(pos, uni)
			}
			if r < lo || r > hi {
				i := set.find(r)
				if i < 0 {
					break
				}
				lo, hi = set[i], set[i+1]
			}
			pos = p
			n++
		}
	} else {
		for pos < len(s) && (maxCount == unbounded || n < maxCount) {
			p, ok := m.oneChar(in, pos, uni)
			if !ok {
				break
			}
			pos = p
			n++
		}
	}
	if pos > minPos {
		if !m.push(frame{kind: fStar, pc: int32(pc), pos: pos, n: minPos}) {
			return pos, false
		}
	}
	return pos, true
}

// starLong is star for a long rest of the subject. It checks for an interruption now and then.
func (m *Matcher) starLong(in *inst, pc, pos int, uni bool) (int, bool) {
	s := m.s
	if int(in.x) > scanChunk || in.y != unbounded && int(in.y) > scanChunk {
		return m.starCounted(in, pc, pos, uni)
	}
	if in.y != unbounded || !in.greedy {
		pos2, ok := m.star(in, pc, s, pos, uni)
		if pos2-pos > quickScan {
			m.steps -= pos2 - pos
		}
		return pos2, ok
	}
	lastStart := pos
	stop := pos + min(scanChunk, len(s)-pos)
	pos, ok := m.star(in, pc, s[:stop], pos, uni)
	// Each part has a frame of its own, which gives back the characters of the part.
	rest := *in
	rest.x = 0
	for ok && pos >= stop && pos < len(s) {
		m.poll()
		lastStart = pos
		stop = pos + min(scanChunk, len(s)-pos)
		pos, ok = m.star(&rest, pc, s[:stop], pos, uni)
	}
	if pos-lastStart > quickScan {
		m.steps -= pos - lastStart
	}
	return pos, ok
}

// starCounted is star for large bounds. It counts each character as a step.
func (m *Matcher) starCounted(in *inst, pc, pos int, uni bool) (int, bool) {
	minCount, maxCount := int(in.x), int(in.y)
	minPos := pos
	for n := 0; maxCount == unbounded || n < maxCount; n++ {
		if n == minCount {
			minPos = pos
			if !in.greedy {
				if pos < len(m.s) {
					if !m.push(frame{kind: fLazyStar, pc: int32(pc), pos: pos, n: n}) {
						return pos, false
					}
				}
				return pos, true
			}
		}
		if m.steps--; m.steps <= 0 {
			m.poll()
		}
		p, ok := m.oneChar(in, pos, uni)
		if !ok {
			if n < minCount {
				return pos, false
			}
			break
		}
		pos = p
	}
	if maxCount != minCount && pos > minPos {
		if !m.push(frame{kind: fStar, pc: int32(pc), pos: pos, n: minPos}) {
			return pos, false
		}
	}
	return pos, true
}

func (m *Matcher) foldRun(run []rune, pos int, back, uni bool) (int, bool) {
	canon := canonUCS2
	if uni {
		canon = canonUnicode
	}
	for i := range run {
		if m.steps--; m.steps <= 0 {
			m.poll()
		}
		var r, want rune
		if back {
			want = run[len(run)-1-i]
			r, pos = m.prev(pos, uni)
		} else {
			want = run[i]
			r, pos = m.next(pos, uni)
		}
		if pos < 0 || r != want && canon(r) != canon(want) {
			return 0, false
		}
	}
	return pos, true
}

func (m *Matcher) backref(prog *program, in *inst, pos int, uni bool) (int, bool) {
	start, end := -1, -1
	for i, g := range prog.refs[in.n] {
		if i > 0 && i&(pollInterval-1) == 0 {
			m.poll()
		}
		if a, b := m.caps[2*g], m.caps[2*g+1]; a >= 0 && b >= 0 {
			start, end = a, b
			break
		}
	}
	if start < 0 {
		return pos, true
	}
	s := m.s
	if !in.fold && !in.back && !m.isMiddle(start) && !m.isMiddle(end) && !m.isMiddle(pos) &&
		!endsWithHighSurrogate(s[start:end]) && !startsWithLowSurrogate(s[start:end]) {
		// Whole characters compare equal exactly when their bytes do.
		n := end - start
		if pos+n > len(s) {
			return 0, false
		}
		if n <= scanChunk {
			if m.steps -= n; m.steps <= 0 {
				m.poll()
			}
			if s[pos:pos+n] == s[start:end] {
				return pos + n, true
			}
			return 0, false
		}
		for off := 0; off < n; {
			chunk := min(n-off, scanChunk)
			if m.steps -= chunk; m.steps <= 0 {
				m.poll()
			}
			if s[pos+off:pos+off+chunk] != s[start+off:start+off+chunk] {
				return 0, false
			}
			off += chunk
		}
		return pos + n, true
	}
	canon := canonUCS2
	if uni {
		canon = canonUnicode
	}
	if in.back {
		q := end
		for q > start {
			if m.steps--; m.steps <= 0 {
				m.poll()
			}
			a, qa := m.prev(q, uni)
			b, pb := m.prev(pos, uni)
			if pb < 0 || a != b && (!in.fold || canon(a) != canon(b)) {
				return 0, false
			}
			q, pos = qa, pb
		}
		return pos, true
	}
	q := start
	for q < end {
		if m.steps--; m.steps <= 0 {
			m.poll()
		}
		a, qa := m.next(q, uni)
		b, pb := m.next(pos, uni)
		if pb < 0 || a != b && (!in.fold || canon(a) != canon(b)) {
			return 0, false
		}
		q, pos = qa, pb
	}
	return pos, true
}

func endsWithHighSurrogate(s wtf8.String) bool {
	n := len(s)
	return n >= 3 && s[n-3] == 0xED && s[n-2] >= 0xA0 && s[n-2] < 0xB0
}

func startsWithLowSurrogate(s wtf8.String) bool {
	return len(s) >= 3 && s[0] == 0xED && s[1] >= 0xB0
}
