// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
	"github.com/hajimehoshi/ekuma/internal/xstrings"
)

// stringPos is a [wtf8.Pos] in a string of at most [limits.MaxStringLength] bytes.
type stringPos struct {
	unit int32
	byte int32
	low  bool
}

func (p stringPos) pos() wtf8.Pos {
	return wtf8.Pos{
		Unit: int(p.unit),
		Byte: int(p.byte),
		Low:  p.low,
	}
}

func newStringPos(p wtf8.Pos) stringPos {
	return stringPos{
		unit: int32(p.Unit),
		byte: int32(p.Byte),
		low:  p.Low,
	}
}

// String returns the canonical WTF-8 contents of o.
// For packed short strings, use [Value.String].
func (o *Object) String() wtf8.String {
	return ObjectRawString(o)
}

// ObjectIsASCII reports whether the string o consists of ASCII characters only.
func ObjectIsASCII(o *Object) bool {
	if ValidateExec && (o.kind != KindString || o.isShortPlaceholder()) {
		panic("storage: IsASCII on non-string or short-string placeholder")
	}
	if o.flags&objASCIIKnown == 0 {
		o.cacheASCIILazy()
	}
	return o.flags&objASCII != 0
}

//go:noinline
func (o *Object) cacheASCIILazy() {
	if ValidateExec {
		if o.kind != KindString || o.isShortPlaceholder() {
			panic("storage: cacheASCIILazy on non-string or short-string placeholder")
		}
		if len(ObjectRawString(o)) > poll.Chunk {
			panic("storage: missing large string ASCII flag")
		}
		if o.shape != sharedStringShape {
			panic("storage: string object does not use sharedStringShape")
		}
	}
	if o.flags&objASCIIKnown != 0 {
		return
	}
	o.flags |= objASCIIKnown
	if wtf8.IsASCII(ObjectRawString(o)) {
		o.flags |= objASCII
	}
}

func (o *Object) isASCII(poller poll.Poller) bool {
	if ValidateExec && (o.kind != KindString || o.isShortPlaceholder()) {
		panic("storage: IsASCII on non-string or short-string placeholder")
	}
	if o.flags&objASCIIKnown == 0 {
		ObjectCacheASCII(o, poller)
	}
	return o.flags&objASCII != 0
}

// ObjectCacheASCII records whether o is ASCII, calling poller during long scans when it is non-nil.
//
//go:noinline
func ObjectCacheASCII(o *Object, poller poll.Poller) {
	if ValidateExec {
		if o.kind != KindString || o.isShortPlaceholder() {
			panic("storage: CacheASCII on non-string or short-string placeholder")
		}
		if o.shape != sharedStringShape {
			panic("storage: string object does not use sharedStringShape")
		}
	}
	if o.flags&objASCIIKnown != 0 {
		return
	}
	s := ObjectRawString(o)
	for poller != nil && len(s) > poll.Interval {
		if !wtf8.IsASCII(s[:poll.Interval]) {
			o.flags |= objASCIIKnown
			return
		}
		poller.Poll()
		s = s[poll.Interval:]
	}
	o.flags |= objASCIIKnown
	if wtf8.IsASCII(s) {
		o.flags |= objASCII
	}
}

// A canonical WTF-8 string has one code unit per byte exactly when it is ASCII.
func (o *Object) cacheStringLength(n int) {
	o.flags |= objASCIIKnown
	if n == len(ObjectRawString(o)) {
		o.flags |= objASCII
		return
	}
	o.ensureStringMeta().length = n
}

func (o *Object) cacheLargeString(p poll.Poller) {
	if len(ObjectRawString(o)) <= poll.Chunk || o.flags&objASCII != 0 {
		return
	}
	if m := o.stringMeta(); m == nil || m.length == 0 {
		o.cacheStringLength(wtf8.Len(p, ObjectRawString(o)))
	}
}

// ObjectStringLength returns the length of the string o in UTF-16 code units.
func ObjectStringLength(o *Object) int {
	return o.stringLength(nil)
}

func (o *Object) stringLength(poller poll.Poller) int {
	if ValidateExec {
		if o.kind != KindString || o.isShortPlaceholder() {
			panic("storage: StringLength on non-string or short-string placeholder")
		}
		if o.shape != sharedStringShape {
			panic("storage: string object does not use sharedStringShape")
		}
	}
	if len(ObjectRawString(o)) > poll.Chunk {
		if o.flags&objASCII != 0 {
			return len(ObjectRawString(o))
		}
		m := o.stringMeta()
		if ValidateExec && (o.flags&objASCIIKnown == 0 || m == nil || m.length == 0) {
			panic("storage: missing large string metadata")
		}
		return m.length
	}
	if o.isASCII(poller) {
		return len(ObjectRawString(o))
	}
	if !o.cachesUTF16() {
		return wtf8.Len(poller, ObjectRawString(o))
	}
	m := o.ensureStringMeta()
	// A string that is not ASCII is never empty, so 0 means that the length is not known yet.
	if m.length == 0 {
		m.length = wtf8.Len(poller, ObjectRawString(o))
	}
	return int(m.length)
}

// cachesUTF16 reports whether the non-ASCII string o keeps its UTF-16 view in its side data.
func (o *Object) cachesUTF16() bool {
	if len(ObjectRawString(o)) > limits.MaxStringLength {
		// Only a host can make such a string.
		return false
	}
	return o.stringMeta() != nil || len(ObjectRawString(o)) > maxUncachedLength
}

// maxUncachedLength is the length in bytes up to which a non-ASCII string without side data
// computes its UTF-16 view at each use.
const maxUncachedLength = 32

// ObjectArrayIndex returns the array index whose canonical string form is the string o.
func ObjectArrayIndex(o *Object) (uint32, bool) {
	if ValidateExec && (o.kind != KindString || o.isShortPlaceholder()) {
		panic("storage: ArrayIndex on non-string or short-string placeholder")
	}
	if i, ok := ObjectKnownArrayIndex(o); ok {
		return i, true
	}
	i, ok := StringIndex(o.String())
	if ok {
		o.length = i + 1
	}
	return i, ok
}

// ObjectKnownArrayIndex returns the array index that the string o stands for, if it is known
// already. It reports false otherwise, even when o is an array index.
func ObjectKnownArrayIndex(o *Object) (uint32, bool) {
	if ValidateExec && (o.kind != KindString || o.isShortPlaceholder()) {
		panic("storage: KnownArrayIndex on non-string or short-string placeholder")
	}
	return o.length - 1, o.length != 0
}

// ObjectSeek returns the position of the code unit i of the non-ASCII string o.
func ObjectSeek(o *Object, poller poll.Poller, i int) wtf8.Pos {
	if ValidateExec && (o.kind != KindString || o.isShortPlaceholder()) {
		panic("storage: Seek on non-string or short-string placeholder")
	}
	return o.seek(poller, i)
}

// seek returns the position of the code unit i of the non-ASCII string o.
func (o *Object) seek(poller poll.Poller, i int) wtf8.Pos {
	s := o.String()
	if i <= 0 {
		return wtf8.Pos{}
	}
	if !o.cachesUTF16() {
		return wtf8.Seek(s, wtf8.Pos{}, i)
	}
	m := o.ensureStringMeta()
	if m.length > 0 {
		if i >= int(m.length) {
			p := wtf8.Pos{
				Unit: int(m.length),
				Byte: len(s),
			}
			m.cursor = newStringPos(p)
			return p
		}
		if int(m.length)-i <= checkpointInterval {
			p := wtf8.Seek(s, wtf8.Pos{
				Unit: int(m.length),
				Byte: len(s),
			}, i)
			m.cursor = newStringPos(p)
			return p
		}
	}
	from := m.cursor.pos()
	if d := i - from.Unit; (d > checkpointInterval || d < -checkpointInterval) && i >= checkpointInterval {
		if m.checkpoints == nil && len(s) >= minCheckpointedLength {
			cs := checkpointsOf(s, poller)
			m.checkpoints = &cs
		}
		if m.checkpoints != nil {
			if k := i / checkpointInterval; k < len(*m.checkpoints) {
				c := (*m.checkpoints)[k]
				from = wtf8.Pos{
					Unit: k * checkpointInterval,
					Byte: int(c >> 1),
					Low:  c&1 != 0,
				}
			}
		}
	}
	p := wtf8.Seek(s, from, i)
	m.cursor = newStringPos(p)
	return p
}

const (
	// checkpointInterval is the distance in code units between two checkpoints of a string.
	checkpointInterval = 64

	// minCheckpointedLength is the length in bytes from which a string gets checkpoints.
	minCheckpointedLength = 4 * checkpointInterval
)

// checkpointsOf returns the positions of the code units of the non-ASCII string s whose
// indices are multiples of checkpointInterval, in order. A position is the byte of the code
// unit shifted left by one, with the low bit set when the code unit is the low surrogate of
// the four-byte sequence at that byte.
func checkpointsOf(s wtf8.String, p poll.Poller) []uint32 {
	cs := make([]uint32, 0, min(poll.Interval, len(s)/(3*checkpointInterval)+1))
	var pace poll.Pacer
	var unit int
	for i := 0; i < len(s); {
		start := i
		if unit%checkpointInterval == 0 {
			cs = append(cs, uint32(i)<<1)
		}
		switch b := s[i]; {
		case b < 0x80:
			i++
			unit++
		case b < 0xE0:
			i += 2
			unit++
		case b < 0xF0:
			i += 3
			unit++
		default:
			if (unit+1)%checkpointInterval == 0 {
				cs = append(cs, uint32(i)<<1|1)
			}
			i += 4
			unit += 2
		}
		pace.Steps(p, i-start)
	}
	return cs
}

// ObjectUnitAt returns the code unit i of the string o. i must be in range.
func ObjectUnitAt(o *Object, poller poll.Poller, i int) uint16 {
	if ValidateExec && (o.kind != KindString || o.isShortPlaceholder()) {
		panic("storage: UnitAt on non-string or short-string placeholder")
	}
	if o.isASCII(poller) {
		return o.asciiUnitAt(i)
	}
	return wtf8.At(o.String(), o.seek(poller, i))
}

func (o *Object) asciiUnitAt(i int) uint16 {
	return uint16(ObjectRawString(o)[i])
}

// codePointAt returns the code point starting at UTF-16 index i. i must be in range.
func (o *Object) codePointAt(poller poll.Poller, i int) rune {
	if ValidateExec && (o.kind != KindString || o.isShortPlaceholder()) {
		panic("storage: CodePointAt on non-string or short-string placeholder")
	}
	if o.isASCII(poller) {
		return rune(o.asciiUnitAt(i))
	}
	s := o.String()
	p := o.seek(poller, i)
	if b := s[p.Byte]; b < 0x80 {
		return rune(b)
	}
	r, _ := wtf8.DecodeRune(s[p.Byte:])
	if p.Low {
		return 0xdc00 + (r-0x10000)&0x3ff
	}
	return r
}

// substring returns the code units from start up to end of the string o, and whether a fresh
// backing buffer was allocated. The indices must be in range and in order.
func (o *Object) substring(poller poll.Poller, start, end int) (wtf8.String, bool) {
	if ValidateExec && (o.kind != KindString || o.isShortPlaceholder()) {
		panic("storage: Substring on non-string or short-string placeholder")
	}
	s := o.String()
	if o.isASCII(poller) {
		return s[start:end], false
	}
	a := o.seek(poller, start)
	var b wtf8.Pos
	if end-start <= checkpointInterval {
		b = wtf8.Seek(s, a, end)
		if m := o.stringMeta(); m != nil && len(s) <= limits.MaxStringLength {
			m.cursor = newStringPos(b)
		}
	} else {
		b = o.seek(poller, end)
	}
	return wtf8.Slice(s, a, b)
}

// unitIndexOf returns the index in code units of the first occurrence of sub in the string o
// at or after from, or -1. poller, which may be nil, is called now and then during a long search.
func (o *Object) unitIndexOf(poller poll.Poller, sub wtf8.String, from int) int {
	if ValidateExec && (o.kind != KindString || o.isShortPlaceholder()) {
		panic("storage: UnitIndexOf on non-string or short-string placeholder")
	}
	s := o.String()
	n := o.stringLength(poller)
	if from > n {
		return -1
	}
	if sub == "" {
		return from
	}
	if o.isASCII(poller) {
		i := xstrings.Index(poller, s[from:], sub)
		if i < 0 {
			return -1
		}
		return from + i
	}
	if mayMatchInsidePair(sub) {
		return o.findUnits(poller, sub, searchLength(poller, sub), from, false)
	}
	p := o.seek(poller, from)
	if p.Low {
		// This pattern can only start at a code point boundary.
		p = wtf8.Seek(s, p, from+1)
	}
	i := xstrings.Index(poller, s[p.Byte:], sub)
	if i < 0 {
		return -1
	}
	return p.Unit + wtf8.Len(poller, s[p.Byte:p.Byte+i])
}

// unitLastIndexOf returns the index in code units of the last occurrence of sub in the string o
// that starts at or before from, or -1. poller is as for [Object.unitIndexOf].
func (o *Object) unitLastIndexOf(poller poll.Poller, sub wtf8.String, from int) int {
	if ValidateExec && (o.kind != KindString || o.isShortPlaceholder()) {
		panic("storage: UnitLastIndexOf on non-string or short-string placeholder")
	}
	n := o.stringLength(poller)
	subLen := searchLength(poller, sub)
	from = min(from, n-subLen)
	if from < 0 {
		return -1
	}
	if sub == "" {
		return from
	}
	if !o.isASCII(poller) && mayMatchInsidePair(sub) {
		return o.findUnits(poller, sub, subLen, from, true)
	}
	s := o.String()
	if o.isASCII(poller) {
		return xstrings.LastIndex(poller, s[:from+subLen], sub)
	}
	end := o.seek(poller, from+subLen)
	i := xstrings.LastIndex(poller, s[:end.Byte], sub)
	if i < 0 {
		return -1
	}
	// The match cannot end inside a pair, so the low surrogate of a pair at end stands for
	// the start of the pair.
	unit := end.Unit
	if end.Low {
		unit--
	}
	return unit - wtf8.Len(poller, s[i:end.Byte])
}

func mayMatchInsidePair(sub wtf8.String) bool {
	// A canonical pattern can split a pair only at its outer boundaries.
	first, _ := wtf8.DecodeRune(sub)
	last, _ := wtf8.DecodeLastRune(sub)
	return wtf8.IsLowSurrogate(first) || wtf8.IsHighSurrogate(last)
}

func searchLength(poller poll.Poller, s wtf8.String) int {
	var n int
	for chunk := range wtf8.Chunks(poller, s, poll.Interval/2) {
		n += wtf8.Len(poller, chunk)
	}
	return n
}

// findUnits searches in UTF-16 units when a match can split a surrogate pair.
func (o *Object) findUnits(poller poll.Poller, sub wtf8.String, m, from int, backward bool) int {
	type cursor struct {
		s    wtf8.String
		pos  wtf8.Pos
		base int
	}
	n := o.stringLength(poller)
	if m > n-from {
		return -1
	}
	text := cursor{
		s:    o.String(),
		base: from,
	}
	pattern := cursor{
		s: sub,
	}
	length := n - from
	if backward {
		length = from + m
		text.base = length - 1
		pattern.base = m - 1
	}
	index := xstrings.TwoWayIndex(poller, length, m, text, pattern, func(c *cursor, i int) uint16 {
		if backward {
			i = -i
		}
		target := c.base + i
		for poller != nil && target-c.pos.Unit > poll.Interval {
			c.pos = wtf8.Seek(c.s, c.pos, c.pos.Unit+poll.Interval)
			poller.Poll()
		}
		for poller != nil && c.pos.Unit-target > poll.Interval {
			c.pos = wtf8.Seek(c.s, c.pos, c.pos.Unit-poll.Interval)
			poller.Poll()
		}
		c.pos = wtf8.Seek(c.s, c.pos, target)
		return wtf8.At(c.s, c.pos)
	})
	if index < 0 {
		return -1
	}
	if backward {
		return from - index
	}
	return from + index
}
