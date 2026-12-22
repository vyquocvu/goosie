// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package regexp

import (
	"math/bits"
	"slices"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

type instOp uint8

const (
	iMatch     instOp = iota
	iChar             // the character n
	iSet              // a character of the class cls
	iStr              // the WTF-8 bytes strs[n] (forward only)
	iFoldRun          // the characters runs[n] with case folding
	iJmp              // goto x
	iSplit            // try x, then y
	iSave             // caps[n] = pos
	iLineStart        // ^; multiline when n is 1
	iLineEnd          // $; multiline when n is 1
	iWordB            // \b, or \B when neg; n is 1 when the word characters include ſ and K
	iBackref          // the groups refs[n]; fold
	iLookStart        // neg, back; x is the instruction after the matching iLookEnd
	iLookEnd
	iRepStart // reg n
	iRepCheck // reg n; min y, max z, greedy; x is the exit
	iRepBody  // reg n; clears captures from y to z
	iRepEnd   // reg n; min y; x is the iRepCheck
	iStar     // the character n, or a character of cls when cls is set, from x to y times; greedy
)

type inst struct {
	cls    *class
	n      int32
	x      int32
	y      int32
	z      int32
	op     instOp
	back   bool
	neg    bool
	greedy bool
	fold   bool
}

// class is a compiled character class.
type class struct {
	ascii    [2]uint64
	set      charSet
	nonASCII bool
	negCount uint8
	neg0     byte
	neg1     byte
}

func newClass(s charSet) *class {
	c := &class{set: s}
	for i := 0; i < len(s); i += 2 {
		for r := s[i]; r <= s[i+1] && r < 0x80; r++ {
			c.ascii[r>>6] |= 1 << (r & 63)
		}
		if s[i+1] >= 0x80 {
			c.nonASCII = true
			break
		}
	}
	missing := 128 - (bits.OnesCount64(c.ascii[0]) + bits.OnesCount64(c.ascii[1]))
	switch missing {
	case 0:
		c.negCount = 255
	case 1, 2:
		c.negCount = uint8(missing)
		found := 0
		for b := range 128 {
			if c.ascii[b>>6]&(1<<(b&63)) == 0 {
				if found == 0 {
					c.neg0 = byte(b)
				} else {
					c.neg1 = byte(b)
				}
				found++
			}
		}
	}
	return c
}

func (c *class) has(r rune) bool {
	if r < 0x80 {
		return c.ascii[r>>6]&(1<<(r&63)) != 0
	}
	return c.nonASCII && c.set.has(r)
}

type program struct {
	insts   []inst
	strs    []wtf8.String
	runs    [][]rune
	refs    [][]int
	nregs   int
	ncaps   int
	unicode bool

	// anchored is set when every match starts at the beginning of the input.
	anchored bool

	// first, when not nil, tells by the byte at a position whether a match can start there.
	first *[256]bool

	// firstASCIICount is the number of ASCII bytes that can start a match in an ASCII subject
	// when first is not nil: 0 means no ASCII byte can start a match, 1 or 2 means only firstB0
	// (and firstB1) can, and 3 means more than 2.
	firstASCIICount uint8
	firstB0         byte
	firstB1         byte

	// prefix, when not empty, is a literal that every match starts with.
	prefix wtf8.String

	// foldPrefix is an ASCII prefix for case-insensitive search on ASCII subjects.
	// Prefixes up to maxSearchLiteral are lowercase. Longer ones alias the pattern.
	foldPrefix    wtf8.String
	foldPrefixKey int
	foldWhole     bool

	// need, when not empty, is a literal that every match contains, starting at least
	// needMin and at most needMax characters after the start of the match. needMax is
	// unbounded when there is no upper bound.
	need    wtf8.String
	needMin int
	needMax int

	// prefixKey and needKey are the offsets in prefix and need of the bytes that a search for
	// them looks for first.
	prefixKey int
	needKey   int

	// whole is set when the pattern is prefix alone, without groups.
	whole bool

	// plainASCII is set when prefix is known to contain only ASCII bytes.
	plainASCII bool

	// byteSize is the approximate compiled memory size in bytes.
	byteSize int
}

type compiler struct {
	prog    *program
	unicode bool
	poller  poll.Poller
	steps   int

	// foldClasses are the classes of the characters that match their case variants, by the
	// character.
	foldClasses map[rune]*class

	// widths memoizes width results for compound AST nodes.
	widths map[*node][2]int
}

func (c *compiler) poll() {
	if c.poller != nil {
		c.poller.Poll()
	}
}

func compile(poller poll.Poller, t *tree, pattern wtf8.String, flags Flags) *program {
	c := &compiler{
		prog: &program{
			ncaps:   2 * (t.groupCount + 1),
			unicode: flags&(FlagUnicode|FlagUnicodeSets) != 0,
		},
		unicode: flags&(FlagUnicode|FlagUnicodeSets) != 0,
		poller:  poller,
	}
	c.emit(inst{op: iSave, n: 0})
	c.node(t.root, false)
	c.emit(inst{op: iSave, n: 1})
	c.emit(inst{op: iMatch})
	// A long plain ASCII pattern can use its source as the entire search
	// key without copying it into the bounded prefix buffers.
	if len(pattern) > maxSearchLiteral && c.plainASCII(pattern) {
		if flags&FlagIgnoreCase != 0 {
			c.prog.foldPrefix, c.prog.foldWhole = pattern, true
		} else {
			c.prog.prefix, c.prog.whole, c.prog.plainASCII = pattern, true, true
		}
		c.prog.byteSize = c.computeByteSize()
		return c.prog
	}
	c.analyze(t.root)
	c.prog.byteSize = c.computeByteSize()
	return c.prog
}

func (c *compiler) computeByteSize() int {
	p := c.prog
	// Base overhead for Regexp and program structs.
	size := 128 + len(p.insts)*32
	if p.first != nil {
		size += 256
	}
	size += len(p.prefix) + len(p.foldPrefix) + len(p.need)
	var seen map[*class]struct{}
	for i := range p.insts {
		c.step(1)
		if cls := p.insts[i].cls; cls != nil {
			if seen == nil {
				seen = map[*class]struct{}{}
			}
			if _, ok := seen[cls]; !ok {
				seen[cls] = struct{}{}
				size += 48 + len(cls.set)*4
			}
		}
	}
	for _, s := range p.strs {
		c.step(1)
		size += 16 + len(s)
	}
	for _, r := range p.runs {
		c.step(1)
		size += 24 + len(r)*4
	}
	for _, r := range p.refs {
		c.step(1)
		size += 24 + len(r)*8
	}
	return size
}

func (c *compiler) plainASCII(s wtf8.String) bool {
	for i := range len(s) {
		c.step(1)
		if s[i] >= 0x80 || isSyntaxChar(rune(s[i])) {
			return false
		}
	}
	return true
}

// step counts n steps of the compiler, and calls the poller every pollSteps steps.
func (c *compiler) step(n int) {
	c.steps += n
	if c.steps >= pollSteps {
		c.steps = 0
		if c.poller != nil {
			c.poller.Poll()
		}
	}
}

func (c *compiler) emit(i inst) int {
	c.prog.insts = append(c.prog.insts, i)
	return len(c.prog.insts) - 1
}

func (c *compiler) pc() int {
	return len(c.prog.insts)
}

func (c *compiler) newReg() int {
	c.prog.nregs++
	return c.prog.nregs - 1
}

// charInst returns the instruction that matches the character r of the node n.
func (c *compiler) charInst(n *node, r rune, back bool) inst {
	if n.flags&FlagIgnoreCase != 0 {
		if cls, ok := c.foldClasses[r]; ok {
			return inst{op: iSet, cls: cls, back: back}
		}
		eq := foldEquivalents(r, c.unicode)
		if len(eq) > 1 {
			cls := newClass(setOf(eq...))
			if c.foldClasses == nil {
				c.foldClasses = map[rune]*class{}
			}
			c.foldClasses[r] = cls
			return inst{op: iSet, cls: cls, back: back}
		}
	}
	return inst{op: iChar, n: int32(r), back: back}
}

// literal reports whether the character r of a node with the flags matches only r.
func (c *compiler) literal(flags Flags, r rune) bool {
	return flags&FlagIgnoreCase == 0 || len(foldEquivalents(r, c.unicode)) <= 1
}

// chars returns the characters that n matches one after another, when n is a character or a
// literal.
func chars(n *node) ([]rune, bool) {
	switch n.op {
	case opChar:
		return []rune{n.r}, true
	case opLit:
		return n.set, true
	}
	return nil, false
}

func (c *compiler) node(n *node, back bool) {
	c.step(1)
	switch n.op {
	case opEmpty:
	case opChar:
		c.emit(c.charInst(n, n.r, back))
	case opLit:
		if n.flags&FlagIgnoreCase != 0 {
			idx := len(c.prog.runs)
			c.prog.runs = append(c.prog.runs, n.set)
			c.emit(inst{
				op:   iFoldRun,
				n:    int32(idx),
				back: back,
			})
			return
		}
		if back {
			for _, r := range slices.Backward(n.set) {
				c.step(1)
				c.emit(c.charInst(n, r, true))
			}
			return
		}
		c.seq([]*node{n})
	case opClass:
		c.emit(inst{op: iSet, cls: newClass(n.set), back: back})
	case opSeq:
		if back {
			for _, v := range slices.Backward(n.subs) {
				c.node(v, true)
			}
			return
		}
		c.seq(n.subs)
	case opAlt:
		var jumps []int
		for i, s := range n.subs {
			if i == len(n.subs)-1 {
				c.node(s, back)
				break
			}
			split := c.emit(inst{op: iSplit})
			c.prog.insts[split].x = int32(c.pc())
			c.node(s, back)
			jumps = append(jumps, c.emit(inst{op: iJmp}))
			c.prog.insts[split].y = int32(c.pc())
		}
		for _, j := range jumps {
			c.step(1)
			c.prog.insts[j].x = int32(c.pc())
		}
	case opCapture:
		open, close := 2*n.cap, 2*n.cap+1
		if back {
			open, close = close, open
		}
		c.emit(inst{op: iSave, n: int32(open)})
		c.node(n.subs[0], back)
		c.emit(inst{op: iSave, n: int32(close)})
	case opGroup:
		c.node(n.subs[0], back)
	case opRepeat:
		c.repeat(n, back)
	case opLineStart:
		c.emit(inst{op: iLineStart, n: int32(boolInt(n.flags&FlagMultiline != 0))})
	case opLineEnd:
		c.emit(inst{op: iLineEnd, n: int32(boolInt(n.flags&FlagMultiline != 0))})
	case opWordB:
		c.emit(inst{op: iWordB, neg: n.neg, n: int32(boolInt(c.unicode && n.flags&FlagIgnoreCase != 0))})
	case opLook:
		start := c.emit(inst{op: iLookStart, neg: n.neg, back: n.behind})
		c.node(n.subs[0], n.behind)
		c.emit(inst{op: iLookEnd, x: int32(start)})
		c.prog.insts[start].x = int32(c.pc())
	case opBackref:
		idx := len(c.prog.refs)
		c.prog.refs = append(c.prog.refs, n.refs)
		c.emit(inst{op: iBackref, n: int32(idx), fold: n.flags&FlagIgnoreCase != 0, back: back})
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// seq compiles a sequence forward, joining runs of literal characters into strings.
func (c *compiler) seq(subs []*node) {
	var run []rune
	for _, n := range subs {
		rs, ok := chars(n)
		if !ok || n.op == opLit && n.flags&FlagIgnoreCase != 0 {
			c.literalRun(run)
			run = run[:0]
			c.node(n, false)
			continue
		}
		for _, r := range rs {
			c.step(1)
			if len(run) == sourcePage {
				c.literalRun(run)
				run = run[:0]
			}
			if c.literal(n.flags, r) {
				run = append(run, r)
				continue
			}
			c.literalRun(run)
			run = run[:0]
			c.emit(c.charInst(n, r, false))
		}
	}
	c.literalRun(run)
}

// literalRun compiles a run of literal characters (code units without the u flag).
// Lone surrogates cannot be compared as bytes, so they get instructions of their own.
func (c *compiler) literalRun(run []rune) {
	var b []byte
	nchars := 0
	var first rune
	flush := func() {
		switch nchars {
		case 0:
		case 1:
			c.emit(inst{op: iChar, n: int32(first)})
		default:
			idx := len(c.prog.strs)
			c.prog.strs = append(c.prog.strs, wtf8.String(b))
			c.emit(inst{op: iStr, n: int32(idx)})
		}
		b = b[:0]
		nchars = 0
	}
	for k := 0; k < len(run); k++ {
		r := run[k]
		if !c.unicode && isHigh(r) && k+1 < len(run) && isLow(run[k+1]) {
			// Without the u flag, a surrogate pair of the pattern is two characters that
			// match the two code units of a supplementary character of the input.
			if nchars == 0 {
				first = r
			}
			b = wtf8.AppendRune(b, combine(r, run[k+1]))
			k++
			nchars += 2
			continue
		}
		if r >= 0xD800 && r <= 0xDFFF {
			flush()
			c.emit(inst{op: iChar, n: int32(r)})
			continue
		}
		if nchars == 0 {
			first = r
		}
		nchars++
		b = wtf8.AppendRune(b, r)
	}
	flush()
}

// singleChar reports whether n matches exactly one character and has no captures,
// and returns the instruction that matches it.
func (c *compiler) singleChar(n *node) (inst, bool) {
	c.step(1)
	switch n.op {
	case opChar:
		return c.charInst(n, n.r, false), true
	case opClass:
		return inst{op: iSet, cls: newClass(n.set)}, true
	case opGroup:
		return c.singleChar(n.subs[0])
	}
	return inst{}, false
}

func (c *compiler) repeat(n *node, back bool) {
	sub := n.subs[0]
	if n.max == 0 {
		return
	}
	if n.min == 1 && n.max == 1 {
		c.node(sub, back)
		return
	}
	if !back {
		if ch, ok := c.singleChar(sub); ok {
			i := inst{op: iStar, x: int32(n.min), y: int32(n.max), greedy: n.greedy}
			if ch.op == iChar {
				i.n = ch.n
			} else {
				i.cls = ch.cls
			}
			c.emit(i)
			return
		}
	}
	if lo, _ := c.width(sub); lo > 0 {
		// An iteration cannot match the empty string, so the loop needs neither a count nor the
		// check for an empty iteration. Each iteration starts where the one before ended.
		switch {
		case n.min == 0 && n.max == 1:
			// A single iteration leaves no captures of an earlier one to clear.
			split := c.emit(inst{op: iSplit})
			c.node(sub, back)
			c.choose(split, split+1, c.pc(), n.greedy)
			return
		case n.min <= 1 && n.max == unbounded && (n.cap == n.capEnd || sub.op == opCapture && n.capEnd-n.cap == 1):
			// The captures of an earlier iteration need no clearing either: there are none, or
			// the iteration is a group without groups inside, which each iteration sets again.
			if n.min == 0 {
				split := c.emit(inst{op: iSplit})
				c.node(sub, back)
				c.emit(inst{op: iJmp, x: int32(split)})
				c.choose(split, split+1, c.pc(), n.greedy)
				return
			}
			body := c.pc()
			c.node(sub, back)
			split := c.emit(inst{op: iSplit})
			c.choose(split, body, split+1, n.greedy)
			return
		}
	}
	r := int32(c.newReg())
	c.emit(inst{op: iRepStart, n: r})
	check := c.emit(inst{op: iRepCheck, n: r, y: int32(n.min), z: int32(n.max), greedy: n.greedy})
	c.emit(inst{op: iRepBody, n: r, y: int32(2 * n.cap), z: int32(2 * n.capEnd)})
	c.node(sub, back)
	c.emit(inst{op: iRepEnd, n: r, y: int32(n.min), x: int32(check)})
	c.prog.insts[check].x = int32(c.pc())
}

// choose makes the iSplit at pc try more, the next iteration of a loop, before less when greedy,
// and the other way round otherwise.
func (c *compiler) choose(pc, more, less int, greedy bool) {
	in := &c.prog.insts[pc]
	if greedy {
		in.x, in.y = int32(more), int32(less)
	} else {
		in.x, in.y = int32(less), int32(more)
	}
}

// Analysis of where a match can start.

// firstInfo is what the start of a node can match: the characters in set, or anything when
// any is set. empty is set when the node can match the empty string.
type firstInfo struct {
	set   charSet
	any   bool
	empty bool
}

func (c *compiler) first(n *node) firstInfo {
	switch n.op {
	case opEmpty, opLineStart, opLineEnd, opWordB:
		return firstInfo{empty: true}
	case opChar, opLit:
		r := n.r
		if n.op == opLit {
			r = n.set[0]
		}
		if n.flags&FlagIgnoreCase != 0 {
			return firstInfo{set: setOf(foldEquivalents(r, c.unicode)...)}
		}
		return firstInfo{set: charSet{r, r}}
	case opClass:
		return firstInfo{set: n.set}
	case opSeq:
		// The ranges are collected first and normalized incrementally when large.
		var acc firstInfo
		acc.empty = true
		var scratch []charRange
		compactAt := charSetCompactThreshold
		for _, s := range n.subs {
			c.step(1)
			f := c.first(s)
			if f.any {
				acc.any = true
				acc.set = nil
			} else if !acc.any && len(f.set) > 0 {
				c.step(len(f.set))
				acc.set = append(acc.set, f.set...)
				if len(acc.set) >= compactAt {
					acc.set = acc.set.normalizeInto(c.poller, &scratch)
					compactAt = max(charSetCompactThreshold, len(acc.set)*2)
				}
			}
			if !f.empty {
				acc.empty = false
				break
			}
		}
		if !acc.any && len(acc.set) > 0 {
			c.step(len(acc.set))
			acc.set = acc.set.normalizeInto(c.poller, &scratch)
		}
		return acc
	case opAlt:
		var acc firstInfo
		var scratch []charRange
		compactAt := charSetCompactThreshold
		for _, s := range n.subs {
			c.step(1)
			f := c.first(s)
			if f.any {
				acc.any = true
				acc.set = nil
			} else if !acc.any && len(f.set) > 0 {
				c.step(len(f.set))
				acc.set = append(acc.set, f.set...)
				if len(acc.set) >= compactAt {
					acc.set = acc.set.normalizeInto(c.poller, &scratch)
					compactAt = max(charSetCompactThreshold, len(acc.set)*2)
				}
			}
			acc.empty = acc.empty || f.empty
			if acc.any && acc.empty {
				return acc
			}
		}
		if !acc.any && len(acc.set) > 0 {
			c.step(len(acc.set))
			acc.set = acc.set.normalizeInto(c.poller, &scratch)
		}
		return acc
	case opCapture, opGroup:
		return c.first(n.subs[0])
	case opRepeat:
		if n.max == 0 {
			return firstInfo{empty: true}
		}
		f := c.first(n.subs[0])
		if n.min == 0 {
			f.empty = true
		}
		return f
	}
	// Lookarounds and backreferences.
	return firstInfo{any: true, empty: true}
}

// anchoredAtStart reports whether every match of n must start at the beginning of the input.
func (c *compiler) anchoredAtStart(n *node) bool {
	c.step(1)
	switch n.op {
	case opLineStart:
		return n.flags&FlagMultiline == 0
	case opSeq:
		return len(n.subs) > 0 && c.anchoredAtStart(n.subs[0])
	case opAlt:
		for _, s := range n.subs {
			if !c.anchoredAtStart(s) {
				return false
			}
		}
		return true
	case opCapture, opGroup:
		return c.anchoredAtStart(n.subs[0])
	case opLook:
		return !n.neg && !n.behind && c.anchoredAtStart(n.subs[0])
	}
	return false
}

func (c *compiler) analyze(root *node) {
	c.prog.anchored = c.anchoredAtStart(root)
	if f := c.first(root); !f.any && !f.empty {
		t := new([256]bool)
		set := f.set
		for i := 0; i < len(set); i += 2 {
			c.step(1)
			lo, hi := set[i], set[i+1]
			markLeads(t, lo, hi, c.unicode)
		}
		c.prog.first = t
		var cnt int
		var b0, b1 byte
		for b := range 128 {
			if t[b] {
				if cnt == 0 {
					b0 = byte(b)
				} else if cnt == 1 {
					b1 = byte(b)
				}
				cnt++
				if cnt > 2 {
					break
				}
			}
		}
		c.prog.firstASCIICount = uint8(cnt)
		if cnt == 1 || cnt == 2 {
			c.prog.firstB0 = b0
			c.prog.firstB1 = b1
		}
		// A literal prefix.
		if i := c.prog.insts[1]; i.op == iStr {
			c.prog.prefix = c.prog.strs[i.n]
		}
	}
	c.analyzeNeed(root)
	if c.prog.need != "" && c.prog.needMax == 0 {
		// Every match starts with the literal.
		if len(c.prog.need) > len(c.prog.prefix) {
			c.prog.prefix = c.prog.need
		}
		c.prog.need = ""
	}
	c.prog.prefixKey = c.rareByte(c.prog.prefix)
	c.prog.needKey = c.rareByte(c.prog.need)
	// A group in a repeat of no iterations has no instructions, so ncaps tells whether there are
	// any groups.
	if insts := c.prog.insts; c.prog.prefix != "" && len(insts) == 4 && c.prog.ncaps == 2 {
		switch i := insts[1]; i.op {
		case iStr:
			c.prog.whole = c.prog.strs[i.n] == c.prog.prefix
		case iChar:
			c.prog.whole = wtf8.String(wtf8.AppendRune(nil, rune(i.n))) == c.prog.prefix
		}
	}
	if !c.prog.whole {
		c.analyzeFoldPrefix(root)
	}
}

// Prefix and required-literal searches are optional filters. Bound their
// scratch space independently of the size of the expression.
const maxSearchLiteral = 1 << 20

// analyzeFoldPrefix extracts a leading ASCII case-insensitive literal for ASCII subjects when
// ignoreCase prevented exact literal prefix extraction.
func (c *compiler) analyzeFoldPrefix(root *node) {
	nodes := c.appendSeq(nil, root)
	var b []byte
	allConsumed := len(nodes) > 0
	for _, n := range nodes {
		c.step(1)
		rs, ok := chars(n)
		if !ok {
			allConsumed = false
			break
		}
		ignoreCase := n.flags&FlagIgnoreCase != 0
		for _, r := range rs {
			c.step(1)
			if r >= 0x80 || len(b) >= maxSearchLiteral {
				allConsumed = false
				goto done
			}
			isLetter := r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z'
			if isLetter {
				if !ignoreCase {
					allConsumed = false
					goto done
				}
				b = append(b, byte(r|0x20))
			} else {
				b = append(b, byte(r))
			}
		}
	}
done:
	if len(b) <= len(c.prog.prefix) {
		return
	}
	c.prog.foldPrefix = wtf8.String(b)
	c.prog.foldPrefixKey = c.rareByte(c.prog.foldPrefix)
	if allConsumed && c.prog.ncaps == 2 {
		c.prog.foldWhole = true
	}
}

// rareByte returns the offset of the byte of lit that is the least frequent in text, the first
// one of them on a tie, or 0 for an empty lit.
func (c *compiler) rareByte(lit wtf8.String) int {
	k := 0
	for i := 1; i < len(lit); i++ {
		c.step(1)
		if byteRarity[lit[i]] > byteRarity[lit[k]] {
			k = i
		}
	}
	return k
}

// byteRarity ranks the bytes by how rarely they occur in text, markup and code: a byte ranks
// above the bytes that are more frequent.
var byteRarity = func() [256]uint8 {
	// The ASCII characters from the most frequent on. The others are rarer than all of them.
	const common = " etaoinsrhldcu\"m=/.,<>pfg-wy:b_\\v0k1'2;()\n\t&%#?x3456789jqzETAOINSRHLDCUMPFGWYBVKXJQZ[]{}+*!@$^`|~\r"
	var r [256]uint8
	for b := range r {
		switch {
		case b >= 0xC0:
			// Lead bytes of non-ASCII characters: a text in one script repeats a few of them.
			r[b] = uint8(len(common))
		case b >= 0x80:
			r[b] = uint8(len(common) + 1)
		default:
			r[b] = uint8(len(common) + 2)
		}
	}
	for i := range len(common) {
		r[common[i]] = uint8(i)
	}
	return r
}()

// analyzeNeed finds the longest literal that every match contains in its top-level sequence.
func (c *compiler) analyzeNeed(root *node) {
	nodes := c.appendSeq(nil, root)
	// lo and hi are the bounds of the offset of the current character from the start of a
	// match, and runLo and runHi those of the start of the literal b.
	var lo, hi, runLo, runHi int
	var b []byte
	end := func() {
		if len(b) > len(c.prog.need) {
			c.prog.need, c.prog.needMin, c.prog.needMax = wtf8.String(b), runLo, runHi
		}
		b = b[:0]
	}
	for _, n := range nodes {
		c.step(1)
		rs, ok := chars(n)
		if !ok {
			end()
			l, h := c.width(n)
			lo, hi = addMin(lo, l), addMax(hi, h)
			continue
		}
		for _, r := range rs {
			c.step(1)
			// A lone surrogate cannot be found as bytes, since it can be half of a pair.
			if len(b) >= maxSearchLiteral || !c.literal(n.flags, r) || r >= 0xD800 && r <= 0xDFFF {
				end()
			} else {
				if len(b) == 0 {
					runLo, runHi = lo, hi
				}
				b = wtf8.AppendRune(b, r)
			}
			lo, hi = addMin(lo, 1), addMax(hi, 1)
		}
	}
	end()
}

// appendSeq appends the nodes that every match of n matches one after another.
func (c *compiler) appendSeq(nodes []*node, n *node) []*node {
	c.step(1)
	switch n.op {
	case opSeq:
		for _, s := range n.subs {
			nodes = c.appendSeq(nodes, s)
		}
		return nodes
	case opCapture, opGroup:
		return c.appendSeq(nodes, n.subs[0])
	}
	return append(nodes, n)
}

// widthLimit bounds the widths that width computes. A lower bound beyond it is clamped to it,
// and an upper bound beyond it is unbounded.
const widthLimit = 1 << 16

// width returns the least and the greatest number of characters that a match of n spans.
// The greatest is unbounded when there is no upper bound.
func (c *compiler) width(n *node) (lo, hi int) {
	switch n.op {
	case opChar, opClass:
		return 1, 1
	case opLit:
		return mulMin(1, len(n.set)), mulMax(1, len(n.set))
	case opBackref:
		return 0, unbounded
	case opSeq, opAlt, opCapture, opGroup, opRepeat:
		if w, ok := c.widths[n]; ok {
			return w[0], w[1]
		}
		c.step(1)
		switch n.op {
		case opSeq:
			for _, s := range n.subs {
				c.step(1)
				l, h := c.width(s)
				lo, hi = addMin(lo, l), addMax(hi, h)
			}
		case opAlt:
			for i, s := range n.subs {
				c.step(1)
				l, h := c.width(s)
				if i == 0 {
					lo, hi = l, h
					continue
				}
				lo = min(lo, l)
				if hi != unbounded && (h == unbounded || h > hi) {
					hi = h
				}
			}
		case opCapture, opGroup:
			lo, hi = c.width(n.subs[0])
		case opRepeat:
			if n.max != 0 {
				l, h := c.width(n.subs[0])
				lo, hi = mulMin(l, n.min), mulMax(h, n.max)
			}
		}
		if c.widths == nil {
			c.widths = map[*node][2]int{}
		}
		c.widths[n] = [2]int{lo, hi}
		return lo, hi
	}
	// Empty nodes, assertions and lookarounds.
	return 0, 0
}

func addMin(a, b int) int {
	return min(a+b, widthLimit)
}

func addMax(a, b int) int {
	if a == unbounded || b == unbounded || a+b > widthLimit {
		return unbounded
	}
	return a + b
}

func mulMin(a, n int) int {
	if a != 0 && n > widthLimit/a {
		return widthLimit
	}
	return a * n
}

func mulMax(a, n int) int {
	if a == 0 {
		return 0
	}
	if a == unbounded || n == unbounded || n > widthLimit/a {
		return unbounded
	}
	return a * n
}

// markLeads marks the bytes that a position holding a character from lo to hi can start with.
func markLeads(t *[256]bool, lo, hi rune, unicodeMode bool) {
	segs := [][2]rune{{0, 0x7F}, {0x80, 0x7FF}, {0x800, 0xFFFF}, {0x10000, maxRune}}
	for _, sg := range segs {
		a, b := max(lo, sg[0]), min(hi, sg[1])
		if a > b {
			continue
		}
		for x := lead(a); x <= lead(b); x++ {
			t[x] = true
		}
	}
	if !unicodeMode {
		// A surrogate pair is two code units: the high one is at the lead byte of the
		// pair, and the low one at its third byte.
		if lo <= 0xDBFF && hi >= 0xD800 {
			for x := 0xF0; x <= 0xF4; x++ {
				t[x] = true
			}
		}
		if lo <= 0xDFFF && hi >= 0xDC00 {
			for x := 0x80; x <= 0xBF; x++ {
				t[x] = true
			}
		}
	}
}

func lead(r rune) byte {
	switch {
	case r < 0x80:
		return byte(r)
	case r < 0x800:
		return byte(0xC0 | r>>6)
	case r < 0x10000:
		return byte(0xE0 | r>>12)
	}
	return byte(0xF0 | r>>18)
}
