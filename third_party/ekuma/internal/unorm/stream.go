// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package unorm

import (
	"unicode/utf8"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// Stream reads NFC or NFD without materializing the normalized string.
type Stream struct {
	form  Form
	input wtf8.String
	size  int
	long  *longRun
	pace  poll.Pacer
}

// NewStream preserves lone surrogates and targets size bytes per input chunk.
func NewStream(form Form, input wtf8.String, size int) Stream {
	return Stream{
		form:  form,
		input: input,
		size:  max(size, utf8.UTFMax),
	}
}

// Span contains a normalized chunk or a run of marks of one combining class.
type Span struct {
	text  wtf8.String
	marks *markReader
}

// Next returns the next span, or an empty span at end of input.
func (s *Stream) Next(p poll.Poller) Span {
	for {
		s.pace.Step(p)
		if s.long != nil {
			if span, ok := s.long.next(p, s.form, &s.pace); ok {
				return span
			}
			s.long = nil
		}
		if len(s.input) == 0 {
			return Span{}
		}
		n := len(s.input)
		if n > s.size {
			n = wtf8.ChunkEnd(s.input, s.size)
			if n < len(s.input) {
				n = boundary(p, s.form, s.input[:n])
			}
		}
		if n > 0 {
			part := s.input[:n]
			s.input = s.input[n:]
			s.pace.Steps(p, n)
			if !wtf8.IsASCII(part) {
				part = wtf8.MapWellFormed(p, part, func(p poll.Poller, text string) string {
					return String(p, s.form, text)
				})
			}
			return Span{
				text: part,
			}
		}
		// An arbitrarily long combining sequence may have no interior boundary.
		n = 0
		for n < len(s.input) {
			s.pace.Steps(p, poll.Interval/4096)
			r, width := wtf8.DecodeRune(s.input[n:])
			if n > 0 && BoundaryBefore(s.form, r) {
				break
			}
			n += width
		}
		s.long = &longRun{
			source: decomposition{
				input: s.input[:n],
			},
		}
		s.input = s.input[n:]
	}
}

func boundary(p poll.Poller, form Form, s wtf8.String) int {
	if wtf8.IsWellFormed(p, s) {
		if i := LastBoundary(form, string(s)); i > 0 {
			return i
		}
	}
	var pace poll.Pacer
	for len(s) > 0 {
		pace.Step(p)
		r, n := wtf8.DecodeLastRune(s)
		s = s[:len(s)-n]
		if BoundaryBefore(form, r) {
			return len(s)
		}
	}
	return 0
}

// Text returns the regular chunk, or an empty string for a mark run or end of input.
func (s Span) Text() wtf8.String { return s.text }

// NextRune returns the next code point and reports whether the span had one.
func (s *Span) NextRune(p poll.Poller) (rune, bool) {
	if s.HasMarks() {
		return s.Mark(p), true
	}
	if s.text == "" {
		return 0, false
	}
	r, n := wtf8.DecodeRune(s.text)
	s.text = s.text[n:]
	return r, true
}

// HasMarks reports whether the span has more marks.
func (s Span) HasMarks() bool { return s.marks != nil && s.marks.remaining > 0 }

// Mark returns the next mark of a nonempty mark run.
func (s Span) Mark(p poll.Poller) rune {
	return s.marks.read(p).r()
}

const maxDecompLen = 18

type decomposition struct {
	input wtf8.String
	chars [maxDecompLen]normChar
	i, n  int
}

func (d *decomposition) peek() (normChar, bool) {
	if d.i == d.n {
		if len(d.input) == 0 {
			return 0, false
		}
		r, n := wtf8.DecodeRune(d.input)
		d.input = d.input[n:]
		d.i = 0
		d.n = len(appendDecomposed(d.chars[:0], r, NFD))
	}
	return d.chars[d.i], true
}

// Stable canonical ordering needs only one replay position per combining class.
// Readers skip other classes without retaining the intervening characters.
type markReader struct {
	source    decomposition
	class     uint8
	remaining int
	pace      poll.Pacer
}

func (m *markReader) read(p poll.Poller) normChar {
	for {
		m.pace.Step(p)
		c, _ := m.source.peek()
		m.source.i++
		if c.ccc() == m.class {
			m.remaining--
			return c
		}
	}
}

type longRun struct {
	source    decomposition
	groups    [256]*markReader
	nextClass int
}

func (l *longRun) next(p poll.Poller, form Form, pace *poll.Pacer) (Span, bool) {
	for {
		pace.Step(p)
		for l.nextClass < len(l.groups) {
			pace.Step(p)
			g := l.groups[l.nextClass]
			l.nextClass++
			if g != nil && g.remaining > 0 {
				return Span{
					marks: g,
				}, true
			}
		}
		first, ok := l.source.peek()
		if !ok {
			return Span{}, false
		}
		starter := rune(-1)
		if first.ccc() == 0 {
			starter = first.r()
			l.source.i++
		}
		for {
			pace.Step(p)
			l.groups = [256]*markReader{}
			for {
				pace.Steps(p, poll.Interval/4096)
				c, ok := l.source.peek()
				if !ok || c.ccc() == 0 {
					break
				}
				k := c.ccc()
				if l.groups[k] == nil {
					l.groups[k] = &markReader{
						source: l.source,
						class:  k,
					}
				}
				l.groups[k].remaining++
				l.source.i++
			}
			l.nextClass = 1
			if starter < 0 || form == NFD {
				break
			}
			blocked := false
			for _, g := range l.groups {
				pace.Step(p)
				if g == nil {
					continue
				}
				for g.remaining > 0 {
					pace.Step(p)
					before := *g
					composite, ok := primaryComposite(starter, g.read(p).r())
					if !ok {
						*g = before
						blocked = true
						break
					}
					starter = composite
				}
			}
			c, ok := l.source.peek()
			if blocked || !ok {
				break
			}
			next, ok := primaryComposite(starter, c.r())
			if !ok {
				break
			}
			l.source.i++
			starter = next
		}
		if starter >= 0 {
			var b wtf8.Buffer
			b.WriteRune(starter)
			return Span{
				text: b.String(),
			}, true
		}
	}
}
