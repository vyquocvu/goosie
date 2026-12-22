// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package collate implements the Unicode Collation Algorithm with the CLDR root collation
// and the tailorings of CLDR.
package collate

import (
	"bytes"
	"cmp"
	"compress/flate"
	"encoding/binary"
	"io"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/unicode/collation"
	"github.com/hajimehoshi/ekuma/internal/unorm"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
	"github.com/hajimehoshi/ekuma/internal/xerrors"
)

// A CE is a collation element: the primary weight in bits 33 to 63, the secondary weight
// in bits 13 to 32, the tertiary weight in bits 2 to 12, and the case in bits 0 and 1.
type ce uint64

func (c ce) primary() uint32   { return uint32(c >> 33) }
func (c ce) secondary() uint32 { return uint32(c>>13) & 0xFFFFF }
func (c ce) tertiary() uint32  { return uint32(c>>2) & 0x7FF }
func (c ce) caseBits() uint32  { return uint32(c) & 3 }

func makeCE(p, s, t, c uint32) ce {
	return ce(p)<<33 | ce(s)<<13 | ce(t)<<2 | ce(c)
}

// continuation reports whether c is the second CE of an implicit weight, whose primary
// weight is not a reorderable lead weight.
func (c ce) continuation() bool {
	return c.primary() != 0 && c.secondary() == 0 && c.tertiary() == 0
}

func (c ce) variable() bool {
	lead := c.primary() >> 15
	return !c.continuation() && lead >= collation.FirstVariable && lead <= collation.PunctTop
}

const (
	mergeSeparatorPrimary = collation.MergeSeparator << 15
	commonSecondary       = 0x20 << 11
	commonTertiary        = 0x02 << 6
	// numericPrimaryReserve reserves the first 256 sub-weights at DigitZero<<15
	// for numeric collation segments (lengths 1..254 and digits 0..9) so they sort
	// at the start of the digit reordering group, strictly before non-Nd zero-value characters.
	numericPrimaryReserve = 0x0100
)

func isUpper(t uint32) bool {
	switch t {
	case 0x08, 0x09, 0x0A, 0x0B, 0x0C, 0x0E, 0x11, 0x12, 0x1D:
		return true
	}
	return false
}

// rootCE converts a root CE value of tag 0 or 3.
func rootCE(v uint32) ce {
	lead := v >> 16
	p := lead << 15
	if lead == collation.DigitZero {
		p |= numericPrimaryReserve
	}
	t := (v >> 2) & 0x1F
	var c uint32
	if lead != 0 && isUpper(t) {
		c = 2
	}
	return makeCE(p, ((v>>7)&0x1FF)<<11, t<<6, c)
}

func u16(root string, off int) uint32 {
	return uint32(binary.LittleEndian.Uint16([]byte(root[off : off+2])))
}

func u32(root string, off int) uint32 {
	return binary.LittleEndian.Uint32([]byte(root[off : off+4]))
}

// rootValue returns the root value of the code point c.
func rootValue(c rune) uint32 {
	if c < 0 || c > unicode.MaxRune {
		return 0
	}
	root := collation.Root()
	mid := u16(root, int(c>>10)*2)
	leaf := u16(root, collation.RootStage2+int(mid*32+uint32(c>>5)&31)*2)
	return u32(root, collation.RootLeaves+int(leaf*32+uint32(c)&31)*4)
}

// appendValue appends the CEs of a root value of tag 0, 1 or 3.
func appendValue(ces []ce, v uint32) []ce {
	if v&3 != 1 {
		return append(ces, rootCE(v))
	}
	root := collation.Root()
	idx, n := int(v>>10), int(v>>2&0xFF)
	for i := range n {
		ces = append(ces, rootCE(u32(root, collation.RootExpansions+(idx+i)*4)))
	}
	return ces
}

// appendImplicit appends the implicit CEs of the code point c.
func appendImplicit(ces []ce, c rune) []ce {
	ims := collation.Implicits
	for i := 0; i < len(ims); i += 4 {
		if rune(ims[i]) <= c && c <= rune(ims[i+1]) {
			second := (0x8000 | (ims[i+3] + uint32(c) - ims[i])) & 0xFFFF
			return append(ces, makeCE(ims[i+2]<<15, commonSecondary, commonTertiary, 0), makeCE(second<<15, 0, 0, 0))
		}
	}
	base := uint32(0xFBC0)
	if isUnified(c) {
		if 0x4E00 <= c && c <= 0x9FFF || 0xF900 <= c && c <= 0xFAFF {
			base = 0xFB40
		} else {
			base = 0xFB80
		}
	}
	return append(ces, makeCE((base+uint32(c>>15))<<15, commonSecondary, commonTertiary, 0), makeCE((0x8000|uint32(c&0x7FFF))<<15, 0, 0, 0))
}

func isUnified(c rune) bool {
	u := collation.UnifiedIdeographs
	i, _ := slices.BinarySearch(u, c)
	// u holds pairs of first and last code points.
	if i < len(u) && u[i] == c {
		return true
	}
	return i%2 == 1
}

// tailoring is a decoded tailoring.
type tailoring struct {
	backwards bool
	// caseFirst is "upper", "lower", "off", or empty when the tailoring does not set it.
	caseFirst string
	shifted   bool
	caseLevel bool
	// reorder holds (first, last, new first) triples of root primary weights.
	reorder []uint32

	// singles are the code points tailored alone without a prefix, sorted, and singleEnds
	// the end offsets of their CEs in ces.
	singles    []rune
	singleEnds []uint32
	ces        []ce
	// complex are the strings with a prefix or of more than one code point by their first
	// code point.
	complex map[rune]*complexEntries
	// low tells for the code points below lowLimit whether they are tailored: 0 for no, 1 for
	// a single code point, and 2 for complex strings.
	low [lowLimit]uint8
}

const lowLimit = 0x250

// complexEntries are the tailored strings with a prefix or of more than one code point that
// start with one code point.
type complexEntries struct {
	prefixed []complexEntry
	plain    complexCandidates
}

type complexEntry struct {
	prefix []rune
	// rest are the code points after the first one.
	rest []rune
	ces  []ce
}

const (
	tailoringMRUSize = 8
	tailoringMRUHot  = 4
)

var (
	tailoringMRUMu sync.RWMutex
	tailoringMRU   [tailoringMRUSize]*tailoring
)

func isTailoringHot(t *tailoring) bool {
	tailoringMRUMu.RLock()
	defer tailoringMRUMu.RUnlock()
	return slices.Contains(tailoringMRU[:tailoringMRUHot], t)
}

func pinTailoring(t *tailoring) {
	if isTailoringHot(t) {
		return
	}
	tailoringMRUMu.Lock()
	defer tailoringMRUMu.Unlock()
	if tailoringMRU[0] == t {
		return
	}
	for i := 1; i < len(tailoringMRU); i++ {
		if tailoringMRU[i] == t {
			copy(tailoringMRU[1:i+1], tailoringMRU[0:i])
			tailoringMRU[0] = t
			return
		}
	}
	copy(tailoringMRU[1:], tailoringMRU[:len(tailoringMRU)-1])
	tailoringMRU[0] = t
}

type tailoringEntry struct {
	mu sync.RWMutex
	wp weak.Pointer[tailoring]
}

var tailorings = make([]tailoringEntry, len(collation.TailoringKeys))

func (e *tailoringEntry) peek() *tailoring {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.wp.Value()
}

func (e *tailoringEntry) get(compressed string) *tailoring {
	if t := e.peek(); t != nil {
		pinTailoring(t)
		return t
	}
	return e.load(compressed)
}

func (e *tailoringEntry) load(compressed string) *tailoring {
	e.mu.Lock()
	defer e.mu.Unlock()
	if t := e.wp.Value(); t != nil {
		pinTailoring(t)
		return t
	}
	t, err := loadTailoring(compressed)
	if err != nil {
		panic(err)
	}
	e.wp = weak.Make(t)
	pinTailoring(t)
	return t
}

// lookupTailoring returns the tailoring of key, or nil.
func lookupTailoring(key string) *tailoring {
	i, ok := slices.BinarySearch(collation.TailoringKeys, key)
	if !ok {
		return nil
	}
	var start uint32
	if i > 0 {
		start = collation.TailoringEnds[i-1]
	}
	return tailorings[i].get(collation.Tailorings[start:collation.TailoringEnds[i]])
}

func loadTailoring(compressed string) (*tailoring, error) {
	r := flate.NewReader(strings.NewReader(compressed))
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, &xerrors.InternalError{
			Op:  "inflate collation tailoring",
			Err: err,
		}
	}
	return decodeTailoring(data)
}

func decodeTailoring(data []byte) (t *tailoring, err error) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(*xerrors.InternalError); ok {
				t, err = nil, e
			} else {
				panic(r)
			}
		}
	}()
	r := bytes.NewReader(data)
	u := func() uint64 {
		v, err := binary.ReadUvarint(r)
		if err != nil {
			panic(&xerrors.InternalError{
				Op:  "decode collation tailoring",
				Err: err,
			})
		}
		return v
	}
	t = &tailoring{
		complex: map[rune]*complexEntries{},
	}
	flags := u()
	t.backwards = flags&1 != 0
	switch {
	case flags&2 != 0:
		t.caseFirst = "upper"
	case flags&4 != 0:
		t.caseFirst = "lower"
	case flags&8 != 0:
		t.caseFirst = "off"
	}
	t.shifted = flags&16 != 0
	t.caseLevel = flags&32 != 0
	n := int(u())
	for range n * 3 {
		t.reorder = append(t.reorder, uint32(u()))
	}
	count := int(u())
	t.singles = make([]rune, 0, count)
	t.singleEnds = make([]uint32, 0, count)
	t.ces = make([]ce, 0, count)
	runes := func() []rune {
		n := int(u())
		if n == 0 {
			return nil
		}
		rs := make([]rune, n)
		for i := range rs {
			rs[i] = rune(u())
		}
		return rs
	}
	var prev uint32
	for range count {
		prefix := runes()
		str := runes()
		nc := int(u())
		start := len(t.ces)
		for range nc {
			z := u()
			d := int64(z>>1) ^ -int64(z&1)
			p := uint32(int64(prev) + d)
			prev = p
			if p>>15 == collation.DigitZero {
				p += numericPrimaryReserve
			}
			s := uint32(u())
			tc := u()
			t.ces = append(t.ces, makeCE(p, s, uint32(tc>>2), uint32(tc&3)))
		}
		if len(prefix) == 0 && len(str) == 1 {
			t.singles = append(t.singles, str[0])
			t.singleEnds = append(t.singleEnds, uint32(len(t.ces)))
			continue
		}
		ces := slices.Clone(t.ces[start:])
		t.ces = t.ces[:start]
		es := t.complex[str[0]]
		if es == nil {
			es = &complexEntries{}
			t.complex[str[0]] = es
		}
		e := complexEntry{
			prefix: prefix,
			rest:   str[1:],
			ces:    ces,
		}
		if len(prefix) > 0 {
			es.prefixed = append(es.prefixed, e)
		} else {
			es.plain = append(es.plain, e)
		}
	}
	// The singles are sorted because the entries are sorted by their strings.
	for _, c := range t.singles {
		if c < lowLimit {
			t.low[c] = 1
		}
	}
	for c := range t.complex {
		if c < lowLimit {
			t.low[c] = 2
		}
	}
	return t, nil
}

// single returns the CEs of the code point c tailored alone.
func (t *tailoring) single(c rune) ([]ce, bool) {
	i, ok := slices.BinarySearch(t.singles, c)
	if !ok {
		return nil, false
	}
	start := uint32(0)
	if i > 0 {
		start = t.singleEnds[i-1]
	}
	return t.ces[start:t.singleEnds[i]], true
}

const (
	StrengthQuaternary = 4
	StrengthIdentical  = 5
	commonQuaternary   = 0xffffffff
)

// Options are the options of a collator.
type Options struct {
	// Strength is 1 for primary, 2 for secondary, 3 for tertiary, 4 for quaternary or 5 for identical.
	Strength int
	// Backwards compares secondary weights in reverse order.
	Backwards bool
	// CaseLevel compares the case after the secondary weights.
	CaseLevel bool
	// CaseFirst is "upper", "lower", or "false" (or empty) for no case-first ordering.
	// Use [Defaults] to query the tailoring's default.
	CaseFirst string
	Numeric   bool
	// IgnorePunctuation ignores spaces and punctuation.
	IgnorePunctuation bool
}

// Collator compares strings.
type Collator struct {
	t         *tailoring
	strength  int
	caseLevel bool
	// caseFirst is 0 for none, 1 for upper first and 2 for lower first.
	caseFirst int
	numeric   bool
	shifted   bool
	backwards bool
}

// find returns the tailoring of the type typ for the CLDR locale l or its parents.
func find(l locale.CLDR, typ string) *tailoring {
	for {
		if t := lookupTailoring(string(l) + "/" + typ); t != nil {
			return t
		}
		p, ok := locale.CollationParent(l)
		if !ok {
			return nil
		}
		l = p
	}
}

// tailoringOf returns the tailoring of the type typ for the CLDR locale l: "standard",
// "search", or another type of collation.
func tailoringOf(l locale.CLDR, typ string) *tailoring {
	switch typ {
	case "standard":
		if d := defaultType(l); d != "" {
			return find(l, d)
		}
		return find(l, "standard")
	case "search":
		if t := find(l, "search"); t != nil {
			return t
		}
		return tailoringOf(l, "standard")
	}
	if t := find(l, typ); t != nil {
		return t
	}
	return tailoringOf(l, "standard")
}

// defaultType returns the default collation type of the CLDR locale l, or an empty string for
// "standard".
func defaultType(l locale.CLDR) string {
	for {
		if d, ok := collation.DefaultTypes[string(l)]; ok {
			return d
		}
		if lookupTailoring(string(l)+"/standard") != nil {
			return ""
		}
		p, ok := locale.CollationParent(l)
		if !ok {
			return ""
		}
		l = p
	}
}

// Defaults returns the case first setting ("upper", "lower" or "false") and whether
// punctuation is ignored by default for the type typ of the CLDR locale l.
func Defaults(l locale.CLDR, typ string) (caseFirst string, ignorePunctuation bool) {
	t := tailoringOf(l, typ)
	if t == nil {
		return "false", false
	}
	switch t.caseFirst {
	case "upper", "lower":
		caseFirst = t.caseFirst
	default:
		caseFirst = "false"
	}
	return caseFirst, t.shifted
}

// New returns a collator for the type typ of the CLDR locale l.
func New(l locale.CLDR, typ string, o Options) *Collator {
	c := &Collator{
		t:         tailoringOf(l, typ),
		strength:  o.Strength,
		backwards: o.Backwards,
		caseLevel: o.CaseLevel,
		numeric:   o.Numeric,
		shifted:   o.IgnorePunctuation,
	}
	switch o.CaseFirst {
	case "upper":
		c.caseFirst = 1
	case "lower":
		c.caseFirst = 2
	}
	if c.t != nil {
		c.backwards = c.backwards || c.t.backwards
		if c.t.caseLevel && o.Strength >= 3 {
			c.caseLevel = true
		}
	}
	return c
}

// buffer holds the scratch data of one string.
type buffer struct {
	runes               []rune
	ces                 []ce
	matched             []rune
	groups              []ccGroup
	pos, end            int
	more, afterVariable bool
	quats               []uint32
}

var buffers = sync.Pool{
	New: func() any {
		return &buffer{}
	},
}

// maxPooledBufferCap is the largest slice capacity retained in the collate buffer pool.
const maxPooledBufferCap = 4096

// Compare returns -1, 0 or 1 as a sorts before, the same as, or after b, calling poller
// periodically during a long comparison. A lone surrogate sorts as an unassigned code point.
func (c *Collator) Compare(poller poll.Poller, a, b wtf8.String) int {
	return c.compare(poller, a, b, compareChunk)
}

func (c *Collator) compare(poller poll.Poller, a, b wtf8.String, size int) int {
	if wtf8.Equal(poller, a, b) {
		return 0
	}
	var p poll.Pacer
	// When secondary weights are not backwards and no tailoring contractions, numeric runs, or
	// shifted variable states can span across ASCII characters, an identical ASCII prefix produces
	// identical weights and can be skipped. Keeping the last matching byte preserves context for a
	// following combining mark or root contraction.
	if !c.backwards && !c.numeric && !c.shifted && (c.t == nil || len(c.t.complex) == 0) {
		n := min(len(a), len(b))
		i := 0
		for i < n && a[i] == b[i] && a[i] < utf8.RuneSelf {
			i++
			p.Steps(poller, pollWeight)
		}
		if i > 1 {
			skip := i - 1
			a = a[skip:]
			b = b[skip:]
		}
	}
	ba := buffers.Get().(*buffer)
	bb := buffers.Get().(*buffer)
	defer func() {
		if cap(ba.runes) <= maxPooledBufferCap && cap(ba.ces) <= maxPooledBufferCap {
			ba.reset()
			buffers.Put(ba)
		}
		if cap(bb.runes) <= maxPooledBufferCap && cap(bb.ces) <= maxPooledBufferCap {
			bb.reset()
			buffers.Put(bb)
		}
	}()
	if max(len(a), len(b)) > size || c.strength >= StrengthQuaternary {
		if poller != nil {
			poller.Poll()
		}
		return c.compareStream(poller, a, b, ba, bb, size)
	}
	ca := c.appendCEs(poller, ba, a, &p)
	cb := c.appendCEs(poller, bb, b, &p)
	return c.compareCEs(poller, ca, cb, &p)
}

// The longest root suffix and tailored prefix each have two runes.
// The longest tailored contraction has seven runes after the first.
// Discontiguous matching can additionally inspect every higher class.
const contextRunes = 8
const compareChunk = 1024

type markGap struct {
	start, end int
	span       unorm.Span
}

type ceCursor struct {
	c       *Collator
	buf     *buffer
	stream  unorm.Stream
	gaps    []markGap
	scratch []rune
	next    int
	pace    poll.Pacer
}

func (c *Collator) cursor(buf *buffer, s wtf8.String, size int) ceCursor {
	buf.reset()
	buf.more = true
	return ceCursor{
		c:      c,
		buf:    buf,
		stream: unorm.NewStream(unorm.NFD, s, size),
	}
}

func (b *buffer) reset() {
	*b = buffer{
		runes:   b.runes[:0],
		ces:     b.ces[:0],
		matched: b.matched[:0],
		groups:  b.groups[:0],
		quats:   b.quats[:0],
	}
}

// compact retains the prefix needed by tailored entries, leaving out the
// tombstones of discontiguous matches. Each gap keeps enough equal-class
// marks to block a contiguous match from crossing the unexpanded tail.
func (it *ceCursor) compact(p poll.Poller) {
	b := it.buf
	start := b.pos
	for n := 0; start > 0 && n < contextRunes; {
		it.pace.Step(p)
		start--
		if b.runes[start] >= 0 {
			n++
		}
	}
	dst := b.runes[:0]
	if len(it.gaps) > 0 {
		dst = it.scratch[:0]
	}
	move := func(end int) {
		for ; start < end; start++ {
			it.pace.Step(p)
			if r := b.runes[start]; r >= 0 {
				dst = append(dst, r)
			}
		}
	}
	move(b.pos)
	b.pos = len(dst)
	gaps := it.gaps[:0]
	for _, g := range it.gaps {
		it.pace.Step(p)
		move(g.start)
		g.start = len(dst)
		move(g.end)
		for len(dst)-g.start < contextRunes+1 && g.span.HasMarks() {
			it.pace.Step(p)
			dst = append(dst, g.span.Mark(p))
		}
		g.end = len(dst)
		if g.span.HasMarks() {
			gaps = append(gaps, g)
		}
	}
	if len(it.gaps) > 0 {
		it.scratch = b.runes
	}
	it.gaps = gaps
	move(len(b.runes))
	b.runes = dst
}

func (it *ceCursor) read(p poll.Poller) {
	b := it.buf
	span := it.stream.Next(p)
	if span.HasMarks() {
		start := len(b.runes)
		for span.HasMarks() && len(b.runes)-start < contextRunes+1 {
			it.pace.Step(p)
			b.runes = append(b.runes, span.Mark(p))
		}
		if span.HasMarks() {
			it.gaps = append(it.gaps, markGap{
				start: start,
				end:   len(b.runes),
				span:  span,
			})
		}
		return
	}
	s := span.Text()
	if len(s) == 0 {
		b.more = false
	}
	for len(s) > 0 {
		it.pace.Steps(p, pollWeight)
		r, n := wtf8.DecodeRune(s)
		b.runes = append(b.runes, r)
		s = s[n:]
	}
}

// stop leaves enough complete starter sequences for contiguous lookahead
// and for unblocked marks following the last contiguous match.
func (it *ceCursor) stop(p poll.Poller) int {
	b := it.buf
	if !b.more {
		return len(b.runes)
	}
	var starters int
	for i := len(b.runes) - 1; i > b.pos; i-- {
		it.pace.Step(p)
		if unorm.CombiningClass(b.runes[i]) == 0 {
			starters++
			if starters > contextRunes {
				return i
			}
		}
	}
	return b.pos
}

func (it *ceCursor) pull(p poll.Poller) (ce, bool) {
	b := it.buf
	for it.next == len(b.ces) {
		it.pace.Step(p)
		if b.pos == len(b.runes) && !b.more {
			return 0, false
		}
		it.compact(p)
		if b.more && (len(it.gaps) == 0 || b.pos == len(b.runes)) {
			it.read(p)
		}
		for b.end = it.stop(p); b.end <= b.pos && b.more; b.end = it.stop(p) {
			it.pace.Step(p)
			it.read(p)
		}
		if len(it.gaps) > 0 {
			// Refill every class affected by a discontiguous match.
			b.end = min(b.end, b.pos+1)
		}
		it.next = 0
		b.ces = b.ces[:0]
		b.quats = b.quats[:0]
		it.c.emit(p, b, &it.pace)
	}
	e := b.ces[it.next]
	it.next++
	return e, true
}

const (
	secondaryLevel = iota
	caseLevel
	tertiaryLevel
	quaternaryLevel
	numLevels
)

func (c *Collator) weight(e ce, level int) uint32 {
	switch level {
	case secondaryLevel:
		return e.secondary()
	case caseLevel:
		if e.primary() == 0 || e.continuation() {
			return 0
		}
		v := e.caseBits()
		if c.caseFirst == 1 {
			v = 2 - v
		}
		return v + 1
	case tertiaryLevel:
		t := e.tertiary()
		if t == 0 {
			return 0
		}
		switch c.caseFirst {
		case 1:
			return (2-e.caseBits())<<11 | t
		case 2:
			return e.caseBits()<<11 | t
		}
		return t
	}
	return 0
}

// Ignorable weights can put one side arbitrarily far ahead at a lower
// level. Keep a short queue and replay just that level on a higher tie.
type levelDiff struct {
	pending       [32]uint32
	head, n, side int
	order, last   int
	reverse       bool
	replay        bool
}

func (d *levelDiff) add(w uint32, side int) {
	if w == 0 || d.order != 0 || d.replay {
		return
	}
	if d.n > 0 && d.side != side {
		if order := side * cmp.Compare(w, d.pending[d.head]); order != 0 {
			if d.reverse {
				d.last = order
			} else {
				d.order = order
			}
		}
		d.head = (d.head + 1) % len(d.pending)
		d.n--
		return
	}
	if d.n == len(d.pending) {
		d.replay = true
		return
	}
	d.side = side
	d.pending[(d.head+d.n)%len(d.pending)] = w
	d.n++
}

func (it *ceCursor) weight(e ce, level int) uint32 {
	if level == quaternaryLevel {
		return it.buf.quats[it.next-1]
	}
	return it.c.weight(e, level)
}

func (it *ceCursor) primary(p poll.Poller, diffs *[numLevels]levelDiff, side int) uint32 {
	c := it.c
	for {
		it.pace.Step(p)
		e, ok := it.pull(p)
		if !ok {
			return 0
		}
		if c.strength >= 2 && (!c.backwards || e.primary() != mergeSeparatorPrimary) {
			diffs[secondaryLevel].add(e.secondary(), side)
		}
		if c.caseLevel {
			diffs[caseLevel].add(c.weight(e, caseLevel), side)
		}
		if c.strength >= 3 {
			diffs[tertiaryLevel].add(c.weight(e, tertiaryLevel), side)
		}
		if c.strength >= StrengthQuaternary && c.shifted {
			diffs[quaternaryLevel].add(it.weight(e, quaternaryLevel), side)
		}
		if e.primary() != 0 {
			return e.primary()
		}
	}
}

func (it *ceCursor) nextWeight(p poll.Poller, level int) uint32 {
	for {
		it.pace.Step(p)
		e, ok := it.pull(p)
		if !ok {
			return 0
		}
		if w := it.weight(e, level); w != 0 {
			return w
		}
	}
}

func (c *Collator) compareStream(p poll.Poller, a, b wtf8.String, ba, bb *buffer, size int) int {
	x, y := c.cursor(ba, a, size), c.cursor(bb, b, size)
	var diffs [numLevels]levelDiff
	secondary := &diffs[secondaryLevel]
	secondary.reverse = c.backwards && c.strength >= 2
	var pace poll.Pacer
	for {
		pace.Step(p)
		left, right := x.primary(p, &diffs, 1), y.primary(p, &diffs, -1)
		if left != right {
			return cmp.Compare(left, right)
		}
		if secondary.reverse && (left == mergeSeparatorPrimary || left == 0) && secondary.order == 0 {
			// Equal weight counts align both ends without a second pass.
			if secondary.n != 0 {
				secondary.replay = true
			}
			if !secondary.replay {
				secondary.order = secondary.last
			}
		}
		if left == 0 {
			break
		}
	}
	for level, d := range diffs {
		pace.Step(p)
		if d.replay {
			x, y = c.cursor(ba, a, size), c.cursor(bb, b, size)
			if d.reverse {
				if order := c.reverseSecondary(p, a, b, &x, &y, size); order != 0 {
					return order
				}
				continue
			}
			for {
				pace.Step(p)
				l, r := x.nextWeight(p, level), y.nextWeight(p, level)
				if l != r {
					return cmp.Compare(l, r)
				}
				if l == 0 {
					break
				}
			}
		}
		if d.order != 0 {
			return d.order
		}
		if d.n != 0 && !d.replay {
			return d.side
		}
	}
	if c.strength == StrengthIdentical {
		return identical(p, a, b, size)
	}
	return 0
}

func (it *ceCursor) segmentLength(p poll.Poller) (int64, bool) {
	var n int64
	for {
		it.pace.Step(p)
		e, ok := it.pull(p)
		if !ok || e.primary() == mergeSeparatorPrimary {
			return n, ok
		}
		if e.secondary() != 0 {
			n++
		}
	}
}

// Align the ends of each pair of segments. Once aligned, the last
// difference in forward order is the first difference in reverse.
func (c *Collator) reverseSecondary(p poll.Poller, a, b wtf8.String, x, y *ceCursor, size int) int {
	var left, right buffer
	xc, yc := c.cursor(&left, a, size), c.cursor(&right, b, size)
	var pace poll.Pacer
	for {
		pace.Step(p)
		n, more := xc.segmentLength(p)
		m, _ := yc.segmentLength(p)
		order := cmp.Compare(n, m)
		for range n - m {
			pace.Step(p)
			x.nextWeight(p, secondaryLevel)
		}
		for range m - n {
			pace.Step(p)
			y.nextWeight(p, secondaryLevel)
		}
		for range min(n, m) {
			pace.Step(p)
			l, r := x.nextWeight(p, secondaryLevel), y.nextWeight(p, secondaryLevel)
			if l != r {
				order = cmp.Compare(l, r)
			}
		}
		if order != 0 || !more {
			return order
		}
		x.segmentLength(p)
		y.segmentLength(p)
	}
}

func identical(p poll.Poller, a, b wtf8.String, size int) int {
	x, y := unorm.NewStream(unorm.NFD, a, size), unorm.NewStream(unorm.NFD, b, size)
	var left, right unorm.Span
	var pace poll.Pacer
	next := func(s *unorm.Stream, span *unorm.Span) rune {
		if span.Text() == "" && !span.HasMarks() {
			*span = s.Next(p)
		}
		r, ok := span.NextRune(p)
		if !ok {
			return -2
		}
		if r == '\uFFFE' {
			return -1
		}
		return r
	}
	for {
		pace.Step(p)
		l, r := next(&x, &left), next(&y, &right)
		if l != r {
			return cmp.Compare(l, r)
		}
		if l == -2 {
			return 0
		}
	}
}

// pollSteps is the number of steps, such as converting a code point or comparing a weight, between
// two calls of the poll function of a comparison.
const pollSteps = 1 << 14

// pollWeight advances a [poll.Pacer] so loops poll every [pollSteps] steps.
const pollWeight = poll.Interval / pollSteps

// appendCEs returns the CEs of s with the settings of c applied.
func (c *Collator) appendCEs(poller poll.Poller, buf *buffer, s wtf8.String, p *poll.Pacer) []ce {
	if wtf8.IsWellFormed(poller, s) {
		appendNFD(poller, buf, string(s), p)
	} else {
		// A lone surrogate is a starter without a decomposition, so the runs between lone
		// surrogates normalize independently.
		s = wtf8.MapWellFormed(poller, s, func(poller poll.Poller, s string) string {
			return unorm.String(poller, unorm.NFD, s)
		})
		for len(s) > 0 {
			r, n := wtf8.DecodeRune(s)
			s = s[n:]
			p.Steps(poller, pollWeight)
			buf.runes = append(buf.runes, r)
		}
	}
	buf.end = len(buf.runes)
	return c.emit(poller, buf, p)
}

func (c *Collator) emit(poller poll.Poller, buf *buffer, p *poll.Pacer) []ce {
	ces := c.generate(poller, buf, p)
	if c.t != nil && len(c.t.reorder) > 0 {
		for i, e := range ces {
			p.Steps(poller, pollWeight)
			if e.primary() != 0 && !e.continuation() {
				ces[i] = c.t.reorderCE(e)
			}
		}
	}
	buf.ces = ces
	return ces
}

// appendNFD appends the code points of the NFD of s to buf.runes.
func appendNFD(poller poll.Poller, buf *buffer, s string, p *poll.Pacer) {
	ascii := true
	for i := 0; i < len(s); i++ {
		if i&(pollSteps-1) == 0 && i > 0 {
			p.Steps(poller, poll.Interval)
		}
		if s[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	const maxGrow = 1 << 16
	if !ascii {
		s = unorm.String(poller, unorm.NFD, s)
	} else {
		buf.runes = slices.Grow(buf.runes, min(len(s), maxGrow))
	}
	for _, r := range s {
		p.Steps(poller, pollWeight)
		buf.runes = append(buf.runes, r)
	}
}

func (t *tailoring) reorderCE(e ce) ce {
	p := e.primary()
	lead := p >> 15
	r := t.reorder
	for i := 0; i < len(r); i += 3 {
		if r[i] <= lead && lead <= r[i+1] {
			lead = r[i+2] + lead - r[i]
			np := lead<<15 | p&0x7FFF
			return e&(1<<33-1) | ce(np)<<33
		}
	}
	return e
}

// generate appends the CEs of the NFD code points buf.runes to buf.ces, applying shifted variable
// weighting when enabled, before script reordering.
func (c *Collator) generate(poller poll.Poller, buf *buffer, p *poll.Pacer) []ce {
	const maxGrow = 1 << 16
	rs := buf.runes
	ces := slices.Grow(buf.ces, min(len(rs), maxGrow))
	t := c.t
	afterVariable := buf.afterVariable
	run := ccRun{
		groups: buf.groups[:0],
	}
	i := buf.pos
	for i < buf.end {
		p.Steps(poller, pollWeight)
		start := len(ces)
		r := rs[i]
		if r < 0 {
			i++
			continue
		}
		if c.numeric {
			var n int
			if ces, n = appendNumericSegment(poller, ces, rs[i:], p); n > 0 {
				if buf.more && i+n == len(rs) {
					// The segment can continue. Retain the significant digits
					// or one zero to represent a wholly zero run.
					ces = ces[:start]
					for n > 1 {
						p.Steps(poller, pollWeight)
						d, _ := digitValue(rs[i])
						if d != 0 {
							break
						}
						i++
						n--
					}
					break
				}
				if c.strength >= StrengthQuaternary && c.shifted {
					for range ces[start:] {
						p.Steps(poller, pollWeight)
						buf.quats = append(buf.quats, commonQuaternary)
					}
				}
				i += n
				afterVariable = false
				continue
			}
		}
		consumed := 1
		handled := false
		if t != nil && (r >= lowLimit || t.low[r] != 0) {
			if es, ok := t.complex[r]; ok {
				var cs []ce
				cs, consumed, rs = matchComplex(poller, es, rs, i, &buf.matched, &run, p)
				if cs != nil {
					ces = append(ces, cs...)
					handled = true
				}
			}
			if !handled {
				if cs, ok := t.single(r); ok {
					ces = append(ces, cs...)
					handled = true
					consumed = 1
				} else if _, ok := t.complex[r]; ok {
					// The tailoring changes the contractions of r: the root value of r
					// alone applies.
					v := rootValue(r)
					if v&3 == 2 {
						v = u32(collation.Root(), collation.RootContractions+int(v>>2)*4)
					}
					ces = appendRootValue(ces, v, r)
					handled = true
					consumed = 1
				}
			}
		}
		if !handled {
			v := rootValue(r)
			if v&3 == 2 {
				var nv uint32
				nv, consumed, rs = matchRootContraction(poller, v, rs, i, &buf.matched, &run, p)
				v = nv
			}
			ces = appendRootValue(ces, v, r)
		}
		i += consumed
		if c.shifted {
			for j := start; j < len(ces); j++ {
				e := ces[j]
				if c.strength >= StrengthQuaternary {
					var q uint32
					if e.variable() {
						q = e.primary()
					} else if e.tertiary() != 0 && (e.primary() != 0 || !afterVariable) {
						q = commonQuaternary
					}
					buf.quats = append(buf.quats, q)
				}
				p := e.primary()
				switch {
				case p == 0:
					if afterVariable {
						ces[j] = 0
					}
				case e.variable():
					ces[j] = 0
					afterVariable = true
				default:
					afterVariable = false
				}
			}
		}
	}
	buf.runes = rs
	buf.pos = i
	buf.groups = run.groups[:0]
	buf.afterVariable = afterVariable
	return ces
}

func appendRootValue(ces []ce, v uint32, r rune) []ce {
	if v == 0 {
		return appendImplicit(ces, r)
	}
	return appendValue(ces, v)
}

// CompareRootShiftedQuaternary breaks a tertiary tie at the quaternary level
// of the shifted root collation.
func CompareRootShiftedQuaternary(a, b wtf8.String) int {
	return slices.Compare(rootShiftedQuaternaries(a), rootShiftedQuaternaries(b))
}

func rootShiftedQuaternaries(s wtf8.String) []uint32 {
	var root Collator
	var buf buffer
	var p poll.Pacer
	var weights []uint32
	var afterVariable bool
	for _, e := range root.appendCEs(nil, &buf, s, &p) {
		p.Steps(nil, pollWeight)
		if e.primary() != 0 {
			afterVariable = e.variable()
		}
		switch {
		case afterVariable && e.primary() != 0:
			weights = append(weights, e.primary())
		case !afterVariable && e.tertiary() != 0:
			// The common quaternary weight sorts after every variable primary.
			weights = append(weights, 0xffffffff)
		}
	}
	return weights
}

// appendNumericSegment appends one numeric segment and returns the number of runes consumed.
func appendNumericSegment(poller poll.Poller, ces []ce, rs []rune, p *poll.Pacer) ([]ce, int) {
	// ICU skips leading zeros before each segment of up to 254 digits.
	var digits [254]byte
	var n, length int
	for n < len(rs) && length < len(digits) {
		p.Steps(poller, pollWeight)
		d, ok := digitValue(rs[n])
		if !ok {
			break
		}
		if length > 0 || d != 0 {
			digits[length] = d
			length++
		}
		n++
	}
	if n == 0 {
		return ces, 0
	}
	length = max(length, 1)
	const base = collation.DigitZero << 15
	ces = append(ces, makeCE(base|uint32(length), commonSecondary, commonTertiary, 0))
	for _, d := range digits[:length] {
		ces = append(ces, makeCE(base|uint32(d), commonSecondary, commonTertiary, 0))
	}
	return ces, n
}

// digitValue returns the value of a decimal digit.
func digitValue(r rune) (byte, bool) {
	if r < '0' || r > '9' && !unicode.Is(unicode.Nd, r) {
		return 0, false
	}
	v := rootValue(r)
	if v&3 != 0 || v == 0 {
		return 0, false
	}
	d := v>>16 - collation.DigitZero
	if d > 9 {
		return 0, false
	}
	return byte(d), true
}

// candidates are the strings of contractions that start with one code point, matched by the
// code points after the first one.
type candidates interface {
	longestPrefix(poller poll.Poller, after []rune, live []rune, livePos []int, p *poll.Pacer) (id int, length int, maxLen int, outLive []rune, outLivePos []int)
	find(want []rune) int
	maxNextCC(poller poll.Poller, prefix []rune, p *poll.Pacer) uint8
}

// ccGroup records a maximal contiguous range of runes sharing one non-zero combining class
// inside an NFD combining sequence. pos advances monotonically past tombstones (-1).
type ccGroup struct {
	cc  uint8
	pos int
	end int
}

// ccRun indexes the combining-class transitions of one NFD combining sequence rs[start:end]
// so discontiguous contraction scans can jump past blocked combining classes in amortized O(1).
type ccRun struct {
	start  int
	end    int
	groups []ccGroup
}

func (r *ccRun) ensure(poller poll.Poller, rs []rune, from int, p *poll.Pacer) {
	if from >= r.start && from < r.end {
		return
	}
	r.start = from
	r.groups = r.groups[:0]
	var lastCC uint8
	k := from
	for k < len(rs) {
		p.Steps(poller, pollWeight)
		if rs[k] < 0 {
			k++
			continue
		}
		cc := unorm.CombiningClass(rs[k])
		if cc == 0 {
			break
		}
		if cc > lastCC {
			if len(r.groups) > 0 {
				r.groups[len(r.groups)-1].end = k
			}
			r.groups = append(r.groups, ccGroup{
				cc:  cc,
				pos: k,
				end: k + 1,
			})
			lastCC = cc
		} else if cc < lastCC {
			// Guard against non-NFD order by disabling the index for this sequence.
			r.end = r.start
			r.groups = r.groups[:0]
			return
		}
		k++
	}
	if len(r.groups) > 0 {
		r.groups[len(r.groups)-1].end = k
	}
	r.end = k
}

func (r *ccRun) nextHigher(poller poll.Poller, rs []rune, skippedMax uint8, p *poll.Pacer) int {
	lo, hi := 0, len(r.groups)
	for lo < hi {
		p.Steps(poller, pollWeight)
		mid := int(uint(lo+hi) >> 1)
		if r.groups[mid].cc <= skippedMax {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	for gi := lo; gi < len(r.groups); gi++ {
		p.Steps(poller, pollWeight)
		g := &r.groups[gi]
		for g.pos < g.end && rs[g.pos] < 0 {
			p.Steps(poller, pollWeight)
			g.pos++
		}
		if g.pos < g.end {
			return g.pos
		}
	}
	return r.end
}

// extendLive appends non-tombstone runes from after[*scanPos:] to live (and their offsets in
// after to livePos) until len(live) >= need or after is exhausted.
func extendLive(poller poll.Poller, after []rune, need int, live []rune, livePos []int, scanPos *int, p *poll.Pacer) ([]rune, []int) {
	for *scanPos < len(after) && len(live) < need {
		p.Steps(poller, pollWeight)
		if after[*scanPos] >= 0 {
			live = append(live, after[*scanPos])
			livePos = append(livePos, *scanPos)
		}
		*scanPos++
	}
	return live, livePos
}

// matchContraction finds the longest contraction at rs[i], first contiguous and then
// discontiguous as UTS #10 does. It returns the candidate identifier (or -1 for the starter
// alone), the number of code points from rs[i] that the match consumes, and rs with the code
// points of a discontiguous match marked as -1 in place.
func matchContraction[C candidates](poller poll.Poller, cs C, rs []rune, i int, matchedBuf *[]rune, run *ccRun, p *poll.Pacer) (int, int, []rune) {
	var liveBuf [16]rune
	var livePosBuf [16]int
	best, bestLen, maxLen, live, livePos := cs.longestPrefix(poller, rs[i+1:], liveBuf[:0], livePosBuf[:0], p)
	consumed := 1
	if bestLen > 0 {
		consumed = livePos[bestLen-1] + 2
	}
	if bestLen >= maxLen {
		return best, consumed, rs
	}
	// Discontiguous matches: unblocked non-starters after the match.
	j := i + consumed
	for j < len(rs) && rs[j] < 0 {
		p.Steps(poller, pollWeight)
		j++
	}
	if j >= len(rs) || unorm.CombiningClass(rs[j]) == 0 {
		return best, consumed, rs
	}
	matched := append((*matchedBuf)[:0], live[:bestLen]...)
	maxCandCC := cs.maxNextCC(poller, matched, p)
	if maxCandCC == 0 {
		*matchedBuf = matched[:0]
		return best, consumed, rs
	}
	run.ensure(poller, rs, j, p)
	var skippedMax uint8
	var skipped bool
	for j < len(rs) {
		p.Steps(poller, pollWeight)
		if rs[j] < 0 {
			j++
			continue
		}
		cc := unorm.CombiningClass(rs[j])
		if cc == 0 {
			break
		}
		if !skipped || cc > skippedMax {
			matched = append(matched, rs[j])
			if found := cs.find(matched); found >= 0 {
				best = found
				if skipped {
					rs[j] = -1
				} else {
					consumed = j - i + 1
				}
				j++
				if len(matched) >= maxLen {
					break
				}
				maxCandCC = cs.maxNextCC(poller, matched, p)
				if maxCandCC == 0 || (skipped && skippedMax >= maxCandCC) {
					break
				}
				continue
			}
			matched = matched[:len(matched)-1]
		}
		skipped = true
		skippedMax = max(skippedMax, cc)
		if skippedMax >= maxCandCC {
			break
		}
		if j >= run.start && j < run.end {
			j = run.nextHigher(poller, rs, skippedMax, p)
		} else {
			j++
		}
	}
	*matchedBuf = matched[:0]
	return best, consumed, rs
}

type rootCandidates struct {
	root string
	off  int
	n    int
}

func (r rootCandidates) longestPrefix(poller poll.Poller, after []rune, live []rune, livePos []int, p *poll.Pacer) (int, int, int, []rune, []int) {
	best, bestLen, maxLen := -1, 0, 0
	scanPos := 0
	pos := r.off
	for range r.n {
		l := int(u32(r.root, pos))
		pos += 4
		if l > maxLen {
			maxLen = l
		}
		if l > bestLen {
			live, livePos = extendLive(poller, after, l, live, livePos, &scanPos, p)
			if l <= len(live) {
				match := true
				for x := range l {
					if live[x] != rune(u32(r.root, pos+x*4)) {
						match = false
						break
					}
				}
				if match {
					best, bestLen = pos+l*4, l
				}
			}
		}
		pos += (l + 1) * 4
	}
	return best, bestLen, maxLen, live, livePos
}

func (r rootCandidates) find(want []rune) int {
	pos := r.off
	for range r.n {
		l := int(u32(r.root, pos))
		pos += 4
		if l == len(want) {
			match := true
			for x := range l {
				if want[x] != rune(u32(r.root, pos+x*4)) {
					match = false
					break
				}
			}
			if match {
				return pos + l*4
			}
		}
		pos += (l + 1) * 4
	}
	return -1
}

func (r rootCandidates) maxNextCC(poller poll.Poller, prefix []rune, p *poll.Pacer) uint8 {
	var maxCC uint8
	wantLen := len(prefix) + 1
	pos := r.off
	for range r.n {
		p.Steps(poller, pollWeight)
		l := int(u32(r.root, pos))
		pos += 4
		if l == wantLen {
			match := true
			for x := range prefix {
				p.Steps(poller, pollWeight)
				if prefix[x] != rune(u32(r.root, pos+x*4)) {
					match = false
					break
				}
			}
			if match {
				cc := unorm.CombiningClass(rune(u32(r.root, pos+len(prefix)*4)))
				if cc > maxCC {
					maxCC = cc
				}
			}
		}
		pos += (l + 1) * 4
	}
	return maxCC
}

// matchRootContraction matches a root contraction of the value v at rs[i].
func matchRootContraction(poller poll.Poller, v uint32, rs []rune, i int, matchedBuf *[]rune, run *ccRun, p *poll.Pacer) (uint32, int, []rune) {
	root := collation.Root()
	off := collation.RootContractions + int(v>>2)*4
	def := u32(root, off)
	cands := rootCandidates{
		root: root,
		off:  off + 8,
		n:    int(u32(root, off+4)),
	}
	valOff, consumed, rs := matchContraction(poller, cands, rs, i, matchedBuf, run, p)
	if valOff < 0 {
		return def, 1, rs
	}
	return u32(root, valOff), consumed, rs
}

type complexCandidates []complexEntry

func (c complexCandidates) longestPrefix(poller poll.Poller, after []rune, live []rune, livePos []int, p *poll.Pacer) (int, int, int, []rune, []int) {
	best, bestLen, maxLen := -1, 0, 0
	scanPos := 0
	for k := range c {
		rest := c[k].rest
		if len(rest) > maxLen {
			maxLen = len(rest)
		}
		if len(rest) > bestLen {
			live, livePos = extendLive(poller, after, len(rest), live, livePos, &scanPos, p)
			if len(rest) <= len(live) && slices.Equal(live[:len(rest)], rest) {
				best, bestLen = k, len(rest)
			}
		}
	}
	return best, bestLen, maxLen, live, livePos
}

func (c complexCandidates) find(want []rune) int {
	for k := range c {
		if slices.Equal(c[k].rest, want) {
			return k
		}
	}
	return -1
}

func (c complexCandidates) maxNextCC(poller poll.Poller, prefix []rune, p *poll.Pacer) uint8 {
	var maxCC uint8
	wantLen := len(prefix) + 1
	for k := range c {
		p.Steps(poller, pollWeight)
		rest := c[k].rest
		if len(rest) == wantLen {
			match := true
			for x := range prefix {
				p.Steps(poller, pollWeight)
				if rest[x] != prefix[x] {
					match = false
					break
				}
			}
			if match {
				cc := unorm.CombiningClass(rest[len(prefix)])
				if cc > maxCC {
					maxCC = cc
				}
			}
		}
	}
	return maxCC
}

// matchPrefixBefore reports whether the non-consumed runes immediately before rs[i] end with prefix.
func matchPrefixBefore(poller poll.Poller, rs []rune, i int, prefix []rune, p *poll.Pacer) bool {
	if len(prefix) > i {
		return false
	}
	j := i - 1
	for _, p0 := range slices.Backward(prefix) {
		p.Steps(poller, pollWeight)
		for j >= 0 && rs[j] < 0 {
			p.Steps(poller, pollWeight)
			j--
		}
		if j < 0 || rs[j] != p0 {
			return false
		}
		j--
	}
	return true
}

// matchComplex matches the tailored strings es at rs[i]. Prefixed strings come first, the
// one with the longest prefix (and then the longest rest) winning.
func matchComplex(poller poll.Poller, es *complexEntries, rs []rune, i int, matchedBuf *[]rune, run *ccRun, p *poll.Pacer) ([]ce, int, []rune) {
	if len(es.prefixed) > 0 {
		var liveBuf [16]rune
		var livePosBuf [16]int
		live := liveBuf[:0]
		livePos := livePosBuf[:0]
		scanPos := 0
		after := rs[i+1:]
		bestPrefix := -1
		bestRest := -1
		var best *complexEntry
		for k := range es.prefixed {
			e := &es.prefixed[k]
			if len(e.prefix) < bestPrefix || (len(e.prefix) == bestPrefix && len(e.rest) <= bestRest) || len(e.prefix) > i {
				continue
			}
			if !matchPrefixBefore(poller, rs, i, e.prefix, p) {
				continue
			}
			live, livePos = extendLive(poller, after, len(e.rest), live, livePos, &scanPos, p)
			if len(e.rest) > len(live) || !slices.Equal(live[:len(e.rest)], e.rest) {
				continue
			}
			bestPrefix = len(e.prefix)
			bestRest = len(e.rest)
			best = e
		}
		if best != nil {
			consumed := 1
			if len(best.rest) > 0 {
				consumed = livePos[len(best.rest)-1] + 2
			}
			return best.ces, consumed, rs
		}
	}
	if len(es.plain) == 0 {
		return nil, 1, rs
	}
	k, consumed, rs := matchContraction(poller, es.plain, rs, i, matchedBuf, run, p)
	if k < 0 {
		return nil, 1, rs
	}
	return es.plain[k].ces, consumed, rs
}

// compareCEs compares the CEs of two strings level by level.
func (c *Collator) compareCEs(poller poll.Poller, a, b []ce, p *poll.Pacer) int {
	if r := compareLevel(poller, a, b, func(e ce) uint32 { return e.primary() }, p); r != 0 {
		return r
	}
	if c.strength >= 2 {
		var r int
		if c.backwards {
			r = compareBackwardsSecondary(poller, a, b, p)
		} else {
			r = compareLevel(poller, a, b, func(e ce) uint32 { return e.secondary() }, p)
		}
		if r != 0 {
			return r
		}
	}
	if c.caseLevel {
		if r := compareLevel(poller, a, b, func(e ce) uint32 { return c.weight(e, caseLevel) }, p); r != 0 {
			return r
		}
	}
	if c.strength >= 3 {
		return compareLevel(poller, a, b, func(e ce) uint32 { return c.weight(e, tertiaryLevel) }, p)
	}
	return 0
}

func compareBackwardsSecondary(poller poll.Poller, a, b []ce, p *poll.Pacer) int {
	// The primary level has already matched the U+FFFE separators. Compare
	// segments in forward order and the weights within each segment backwards.
	segment := func(ces []ce) ([]ce, []ce) {
		for i, e := range ces {
			p.Steps(poller, pollWeight)
			if e.primary() == mergeSeparatorPrimary {
				return ces[:i], ces[i+1:]
			}
		}
		return ces, nil
	}
	lastWeight := func(ces []ce) (uint32, []ce) {
		for i, e := range slices.Backward(ces) {
			p.Steps(poller, pollWeight)
			if weight := e.secondary(); weight != 0 {
				return weight, ces[:i]
			}
		}
		return 0, nil
	}
	for len(a) > 0 || len(b) > 0 {
		var x, y []ce
		x, a = segment(a)
		y, b = segment(b)
		for len(x) > 0 || len(y) > 0 {
			var wx, wy uint32
			wx, x = lastWeight(x)
			wy, y = lastWeight(y)
			if wx != wy {
				return cmp.Compare(wx, wy)
			}
		}
	}
	return 0
}

// compareLevel compares the non-zero weights that key returns.
func compareLevel(poller poll.Poller, a, b []ce, key func(ce) uint32, p *poll.Pacer) int {
	i, j := 0, 0
	for {
		p.Steps(poller, pollWeight)
		var wa, wb uint32
		for i < len(a) {
			if wa = key(a[i]); wa != 0 {
				break
			}
			p.Steps(poller, pollWeight)
			i++
		}
		for j < len(b) {
			if wb = key(b[j]); wb != 0 {
				break
			}
			p.Steps(poller, pollWeight)
			j++
		}
		if i >= len(a) || j >= len(b) {
			switch {
			case i < len(a):
				return 1
			case j < len(b):
				return -1
			}
			return 0
		}
		if wa != wb {
			if wa < wb {
				return -1
			}
			return 1
		}
		i++
		j++
	}
}
