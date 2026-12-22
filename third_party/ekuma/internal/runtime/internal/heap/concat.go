// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"encoding/binary"
	"math"
	"strings"
	"unsafe"

	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/shortstrings"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// ConcatCount counts the concatenations in a row that made a string, each count up to
// [BufferAfter]: in its low bits those whose left operand was the result of the one before, from
// [prependShift] on those whose right operand was, and above those the two-sided steps
// ([ConcatCount.Both]).
type ConcatCount uint8

const (
	// BufferAfter is the number of consecutive concatenations after which the next
	// concatenation may start a builder.
	BufferAfter ConcatCount = 3

	// MinBufferedLength is the minimum byte length for starting a concatenation buffer.
	MinBufferedLength = 32

	// MaxStackConcatBytes bounds scratch space for multi-part concatenation.
	MaxStackConcatBytes = 64

	prependShift = 2
	bothShift    = 4
)

// Each count must fit in its part of ConcatCount.
const _ uint = 1<<prependShift - 1 - uint(BufferAfter)

// Appends returns the number of concatenations in a row each onto the result of the one before
// as its left operand.
func (c ConcatCount) Appends() ConcatCount {
	return c & (1<<prependShift - 1)
}

// Prepends returns the number of concatenations in a row each onto the result of the one before
// as its right operand.
func (c ConcatCount) Prepends() ConcatCount {
	return (c >> prependShift) & (1<<prependShift - 1)
}

// Both returns the number of two-sided concatenation steps in a row.
func (c ConcatCount) Both() ConcatCount {
	return (c >> bothShift) & (1<<prependShift - 1)
}

// StringBuf is a byte buffer shared by a chain of concatenated strings; bytes below sharedLen are immutable.
type StringBuf struct {
	buf       []byte
	sharedLen int
}

// markShared records that the first n bytes of b are referenced by a shared string and must not be
// overwritten in place.
func (b *StringBuf) markShared(n int) {
	if n > b.sharedLen {
		b.sharedLen = n
	}
}

// CanRewriteTail reports whether the last n bytes of b are not referenced by any shared string.
func (b *StringBuf) CanRewriteTail(n int) bool {
	return len(b.buf)-n >= b.sharedLen
}

// WriteJoinedPair replaces the trailing high surrogate in b with the combined supplementary code
// point formed with the leading low surrogate of y, and appends the rest of y.
func (b *StringBuf) WriteJoinedPair(p *Poller, y wtf8.String) {
	need := len(y) - 2
	if need > cap(b.buf)-len(b.buf) {
		if cap(b.buf) < maxDoubleCap {
			if p != nil && len(b.buf)+need > PollChunk {
				p.Poll()
			}
			b.growDouble(need)
		} else {
			b.Grow(p, need)
		}
	}
	b.buf = wtf8.AppendJoinedPair(b.buf, y)
}

func (b *StringBuf) Len() int {
	return len(b.buf)
}

func (b *StringBuf) Room() int {
	return cap(b.buf)
}

func (b *StringBuf) Extend(n int) []byte {
	b.buf = b.buf[:n]
	return b.buf
}

func (b *StringBuf) Grow(p *Poller, n int) {
	if cap(b.buf)-len(b.buf) >= n {
		return
	}
	var newCap int
	if cap(b.buf) < maxDoubleCap {
		newCap = max(cap(b.buf)*2, len(b.buf)+n)
	} else {
		newCap = max(cap(b.buf)+cap(b.buf)/2, len(b.buf)+n)
	}
	if newCap > limits.MaxStringLength && len(b.buf)+n <= limits.MaxStringLength {
		newCap = limits.MaxStringLength
	}
	if p != nil && newCap > poll.Interval {
		p.Poll()
	}
	nb := make([]byte, len(b.buf), newCap)
	Copy(p, nb, b.buf)
	b.buf = nb
	b.sharedLen = 0
}

// maxDoubleCap is the capacity limit below which StringBuf doubles on growth.
const maxDoubleCap = 1 << 20

func (b *StringBuf) growDouble(need int) {
	newCap := max(cap(b.buf)*2, len(b.buf)+need)
	if newCap > limits.MaxStringLength && len(b.buf)+need <= limits.MaxStringLength {
		newCap = limits.MaxStringLength
	}
	nb := make([]byte, len(b.buf), newCap)
	copy(nb, b.buf)
	b.buf = nb
	b.sharedLen = 0
}

func (b *StringBuf) WriteString(p *Poller, s string) {
	if len(s) <= PollChunk && cap(b.buf)-len(b.buf) >= len(s) {
		b.buf = append(b.buf, s...)
		return
	}
	if len(s) > cap(b.buf)-len(b.buf) {
		if cap(b.buf) < maxDoubleCap {
			if p != nil && len(b.buf)+len(s) > PollChunk {
				p.Poll()
			}
			b.growDouble(len(s))
		} else {
			b.Grow(p, len(s))
		}
	}
	oldLen := len(b.buf)
	b.buf = b.buf[:oldLen+len(s)]
	copyString(p, b.buf[oldLen:], s)
}

func (b *StringBuf) Write(poller *Poller, p []byte) {
	if len(p) <= PollChunk && cap(b.buf)-len(b.buf) >= len(p) {
		b.buf = append(b.buf, p...)
		return
	}
	if len(p) > cap(b.buf)-len(b.buf) {
		if cap(b.buf) < maxDoubleCap {
			if poller != nil && len(b.buf)+len(p) > PollChunk {
				poller.Poll()
			}
			b.growDouble(len(p))
		} else {
			b.Grow(poller, len(p))
		}
	}
	oldLen := len(b.buf)
	b.buf = b.buf[:oldLen+len(p)]
	Copy(poller, b.buf[oldLen:], p)
}

func (b *StringBuf) writeByte(p *Poller, c byte) error {
	if cap(b.buf) == len(b.buf) {
		b.Grow(p, 1)
	}
	b.buf = append(b.buf, c)
	return nil
}

func (b *StringBuf) String() string {
	return unsafe.String(unsafe.SliceData(b.buf), len(b.buf))
}

// ShortStringsJoinPair reports whether the strings form a surrogate pair at their join.
func ShortStringsJoinPair(a Value, aN int, b Value, bN int) bool {
	if aN < 3 || bN < 3 {
		return false
	}
	tail := math.Float64bits(a.n) >> (8 * (aN - 3))
	return tail&0xf0ff == 0xa0ed && math.Float64bits(b.n)&0xf0ff == 0xb0ed
}

// NextCount returns the [ConcatCount] of the result of a concatenation without a builder whose
// left and right operands have the counts ca and cb.
func NextCount(ca, cb ConcatCount) ConcatCount {
	both := max(ca.Both(), cb.Both())
	if ca.Both() > 0 || cb.Both() > 0 || ca.Prepends() > ca.Appends() || cb.Appends() > cb.Prepends() {
		both = min(both+1, BufferAfter)
	}
	return min(ca.Appends()+1, BufferAfter) | min(cb.Prepends()+1, BufferAfter)<<prependShift | both<<bothShift
}

// NextWrapCount returns the [ConcatCount] of a three-part wrap (pre + mid + suf).
func NextWrapCount(ca, cm, cb ConcatCount) ConcatCount {
	both := min(max(ca.Both(), cm.Both(), cb.Both())+1, BufferAfter)
	return min(ca.Appends()+1, BufferAfter) | min(cb.Prepends()+1, BufferAfter)<<prependShift | both<<bothShift
}

// TailBuilder returns the builder whose tail the string o is, or nil.
func TailBuilder(o *Object) *StringBuf {
	if ValidateExec && o.kind != KindString {
		panic("storage: TailBuilder on non-string")
	}
	if p := o.stringBuilder(); p != nil && o.flags&objDeque == 0 {
		if sb := (*StringBuf)(p); len(sb.buf) == len(ObjectRawString(o)) {
			return sb
		}
	}
	return nil
}

// ObjectMarkExclusive marks o as a new builder string owned by one variable's register.
func ObjectMarkExclusive(o *Object) {
	if ValidateExec && (o.kind != KindString && o.kind != KindBigInt || o.isShortPlaceholder()) {
		panic("storage: MarkExclusive on non-string/BigInt or short-string placeholder")
	}
	o.flags |= objExclusive
}

// ObjectShare clears [objExclusive] of o, which must be a string or BigInt.
func ObjectShare(o *Object) {
	if ValidateExec && (o.kind != KindString && o.kind != KindBigInt || o.isShortPlaceholder()) {
		panic("storage: Share on non-string/BigInt or short-string placeholder")
	}
	o.flags &^= objExclusive
}

// ValueSeal makes an exclusive string or BigInt safe to share.
func ValueSeal(v Value) {
	if o := v.o; o != nil && (o.kind == KindString || o.kind == KindBigInt) && o.flags&objExclusive != 0 {
		ObjectShare(o)
	}
}

// ObjectExtendExclusive makes the string o, which is marked [objExclusive] and was the tail of sb, hold
// the contents of sb after strings were appended to them. ascii reports whether the appended
// strings are ASCII.
func ObjectExtendExclusive(o *Object, poller poll.Poller, sb *StringBuf, ascii bool) {
	if ValidateExec && (o.flags&(objExclusive|objInterned|objDeque|objASCIIKnown) != objExclusive|objASCIIKnown || o.length != 0 || o.stringBuilder() != unsafe.Pointer(sb)) {
		panic("storage: ExtendExclusive of a string that is not an exclusive tail")
	}
	if sb.Room() >= limits.MinDetachBackingBytes {
		o.flags &^= objOwnedText
	}
	o.extendExclusive(poller, wtf8.String(sb.String()), ascii)
}

// ObjectExtendExclusiveJoined updates the exclusive tail o after a surrogate pair was joined in place in sb.
func ObjectExtendExclusiveJoined(o *Object, poller poll.Poller, sb *StringBuf, oldLen int, appended wtf8.String) {
	if ValidateExec && (o.flags&(objExclusive|objInterned|objDeque|objASCIIKnown) != objExclusive|objASCIIKnown || o.length != 0 || o.stringBuilder() != unsafe.Pointer(sb)) {
		panic("storage: ExtendExclusiveJoined of a string that is not an exclusive tail")
	}
	if sb.Room() >= limits.MinDetachBackingBytes {
		o.flags &^= objOwnedText
	}
	o.setRawString(wtf8.String(sb.String()))
	o.flags &^= objASCII
	if m := o.stringMeta(); m != nil {
		if m.length != 0 {
			m.length += wtf8.Len(poller, appended)
		}
		if int(m.cursor.byte) >= oldLen-3 {
			m.cursor = stringPos{}
		}
	}
	o.cacheLargeString(poller)
}

func (o *Object) extendExclusive(poller poll.Poller, s wtf8.String, ascii bool) {
	n := len(ObjectRawString(o))
	o.setRawString(s)
	if o.flags&objASCII != 0 {
		if !ascii {
			o.flags &^= objASCII
			o.cacheLargeString(poller)
		}
		return
	}
	if m := o.stringMeta(); m != nil && m.length != 0 {
		m.length += wtf8.Len(poller, s[n:])
	}
	o.cacheLargeString(poller)
}

// ObjectExtendDequeExclusiveASCII updates the exclusive deque string o after prepending or appending
// deltaLen ASCII bytes to d.
func ObjectExtendDequeExclusiveASCII(o *Object, poller poll.Poller, d *DequeBuf, deltaLen int, isPrepend bool) {
	if ValidateExec && (o.flags&(objExclusive|objInterned|objDeque|objASCIIKnown) != objExclusive|objDeque|objASCIIKnown || o.length != 0 || o.stringBuilder() != unsafe.Pointer(d)) {
		panic("storage: ExtendDequeExclusiveASCII of a string that is not an exclusive deque")
	}
	if cap(d.buf) >= limits.MinDetachBackingBytes {
		o.flags &^= objOwnedText
	}
	o.setRawString(d.stringValue())
	if o.flags&objASCII != 0 {
		return
	}
	if m := o.stringMeta(); m != nil {
		if m.length != 0 {
			m.length += deltaLen
		}
		if isPrepend {
			m.cursor = stringPos{}
			m.checkpoints = nil
		}
	}
	o.cacheLargeString(poller)
}

// ObjectExtendDequeExclusive updates the exclusive deque string o to d's current contents.
func ObjectExtendDequeExclusive(o *Object, poller poll.Poller, d *DequeBuf, ascii bool, delta wtf8.String, isPrepend bool) {
	if ValidateExec && (o.flags&(objExclusive|objInterned|objDeque|objASCIIKnown) != objExclusive|objDeque|objASCIIKnown || o.length != 0 || o.stringBuilder() != unsafe.Pointer(d)) {
		panic("storage: ExtendDequeExclusive of a string that is not an exclusive deque")
	}
	if cap(d.buf) >= limits.MinDetachBackingBytes {
		o.flags &^= objOwnedText
	}
	o.setRawString(d.stringValue())
	if o.flags&objASCII != 0 {
		if !ascii {
			o.flags &^= objASCII
			o.cacheLargeString(poller)
		}
		return
	}
	if m := o.stringMeta(); m != nil {
		if m.length != 0 {
			m.length += wtf8.Len(poller, delta)
		}
		if isPrepend {
			m.cursor = stringPos{}
			m.checkpoints = nil
		}
	}
	o.cacheLargeString(poller)
}

// ObjectExtendDequeExclusiveJoined updates the exclusive deque string o after a surrogate pair was joined in place in d.
func ObjectExtendDequeExclusiveJoined(o *Object, poller poll.Poller, d *DequeBuf, oldLen, deltaUnits int, isPrepend bool) {
	if ValidateExec && (o.flags&(objExclusive|objInterned|objDeque|objASCIIKnown) != objExclusive|objDeque|objASCIIKnown || o.length != 0 || o.stringBuilder() != unsafe.Pointer(d)) {
		panic("storage: ExtendDequeExclusiveJoined of a string that is not an exclusive deque")
	}
	if cap(d.buf) >= limits.MinDetachBackingBytes {
		o.flags &^= objOwnedText
	}
	o.setRawString(d.stringValue())
	o.flags &^= objASCII
	if m := o.stringMeta(); m != nil {
		if m.length != 0 {
			m.length += deltaUnits
		}
		if isPrepend {
			m.cursor = stringPos{}
			m.checkpoints = nil
		} else if int(m.cursor.byte) >= oldLen-3 {
			m.cursor = stringPos{}
		}
	}
	o.cacheLargeString(poller)
}

// sameStrings reports whether the strings a and b have the same contents.
func sameStrings(p poll.Poller, a, b *Object) bool {
	x, y := ObjectRawString(a), ObjectRawString(b)
	if len(x) <= PollChunk || p == nil {
		return x == y
	}
	return wtf8.Equal(p, x, y)
}

// sameStringsUnpolled reports whether the strings a and b have the same contents.
func sameStringsUnpolled(a, b *Object) bool {
	return ObjectRawString(a) == ObjectRawString(b)
}

func copyString[S ~string](p *Poller, dst []byte, src S) {
	for len(src) > PollChunk && len(dst) > PollChunk {
		copy(dst, src[:PollChunk])
		dst, src = dst[PollChunk:], src[PollChunk:]
		if p != nil {
			p.Poll()
		}
	}
	copy(dst, src)
}

func flatASCIIString(v Value) bool {
	if !v.IsString() {
		return false
	}
	if v.StringByteLength() <= shortstrings.MaxBytes {
		return shortstrings.IsASCII(math.Float64bits(v.n))
	}
	return v.o.flags&(objASCIIKnown|objASCII) == objASCIIKnown|objASCII
}

// RealmNewConcatenatedString returns the string s, which is longer than a short string, with the
// concatenation count count.
func RealmNewConcatenatedString(r *RealmPart, s wtf8.String, count ConcatCount) Value {
	return r.newConcatenatedString(s, count, len(s) < limits.MinDetachBackingBytes)
}

// RealmNewConcatenatedBuilderString returns the contents of sb, which must be longer than a short
// string, with the concatenation count count.
func RealmNewConcatenatedBuilderString(r *RealmPart, sb *strings.Builder, count ConcatCount) Value {
	s := wtf8.String(sb.String())
	n := len(s)
	c := sb.Cap()
	if c > maxBuilderSlack && n <= c/4 {
		var poller poll.Poller
		if r.Space != nil {
			poller = &r.Poller
		}
		s = wtf8.Clone(poller, s)
		c = n
	}
	if c >= limits.MinDetachBackingBytes && n < c {
		v := r.newSlicedString(s, c)
		v.o.pinned |= uint8(count)
		return v
	}
	return r.newConcatenatedString(s, count, c < limits.MinDetachBackingBytes)
}

func (r *RealmPart) newConcatenatedString(s wtf8.String, count ConcatCount, owned bool) Value {
	v := r.NewString(s)
	v.o.pinned |= uint8(count)
	if owned {
		v.o.flags |= objOwnedText
	}
	return v
}

func asciiFlags(ascii bool) uint8 {
	if ascii {
		return objASCIIKnown | objASCII
	}
	return objASCIIKnown
}

// RealmNewTailString returns the contents of sb as its current tail.
func RealmNewTailString(r *RealmPart, sb *StringBuf, ascii bool) Value {
	return r.newTailString(wtf8.String(sb.String()), asciiFlags(ascii), sb)
}

func (r *RealmPart) newTailString(s wtf8.String, flags uint8, sb *StringBuf) Value {
	if flags&objASCII == 0 && len(s) > poll.Chunk {
		return r.newBufferedString(s, flags, unsafe.Pointer(sb), nil)
	}
	return plainTailString(s, flags, sb)
}

func plainTailString(s wtf8.String, flags uint8, sb *StringBuf) Value {
	if sb.Room() < limits.MinDetachBackingBytes {
		flags |= objOwnedText
	}
	return plainBufferedString(s, flags, unsafe.Pointer(sb))
}

// RealmExtendTailASCII appends the ASCII string b to the ASCII builder tail a and returns
// the result: a itself when b is empty or when exclusive is set and a is marked [objExclusive],
// and a new tail otherwise. It reports false when it cannot append that way.
func RealmExtendTailASCII(r *RealmPart, a *Object, b Value, exclusive bool) (Value, bool) {
	if a.flags&(objASCIIKnown|objASCII|objDeque) != objASCIIKnown|objASCII {
		return Value{}, false
	}
	sb := TailBuilder(a)
	if sb == nil {
		return Value{}, false
	}
	bo := b.o
	if bo == nil || bo.kind != KindString {
		return Value{}, false
	}
	bLen := len(ObjectRawString(bo))
	if bLen == 0 {
		return Value{o: a}, true
	}
	old := len(sb.buf)
	if bLen > limits.MaxStringLength-old {
		return Value{}, false
	}
	switch {
	case bLen == 1:
		data := math.Float64bits(b.n)
		if data >= 0x80 {
			return Value{}, false
		}
		sb.writeByte(&r.Poller, byte(data))
	case bLen <= shortstrings.MaxBytes:
		data := math.Float64bits(b.n)
		if !shortstrings.IsASCII(data) {
			return Value{}, false
		}
		if old+8 <= cap(sb.buf) {
			dst := sb.buf[:old+bLen]
			binary.LittleEndian.PutUint64(dst[old:old+8], data)
			sb.buf = dst
		} else {
			bytes := shortstrings.Bytes(data)
			sb.Write(&r.Space.Poller, bytes[:bLen])
		}
	default:
		if bo.flags&(objASCIIKnown|objASCII) != objASCIIKnown|objASCII {
			return Value{}, false
		}
		sb.WriteString(&r.Space.Poller, string(ObjectRawString(bo)))
	}
	if exclusive && a.flags&objExclusive != 0 {
		if sb.Room() >= limits.MinDetachBackingBytes {
			a.flags &^= objOwnedText
		}
		a.setRawString(wtf8.String(sb.String()))
		return Value{o: a}, true
	}
	ObjectClearBuilder(a)
	sb.markShared(old)
	return plainTailString(wtf8.String(sb.String()), objASCIIKnown|objASCII, sb), true
}

// RealmConcatASCIIStringsFromArray joins first and the elements of the plain dense array arr when all
// parts are ASCII strings, and reports whether it did.
func RealmConcatASCIIStringsFromArray(r *RealmPart, first Value, arr *Object) (Value, bool) {
	if arr.kind != KindArray || arr.flags&(objSparse|objExotic) != 0 || arr.isPacked() || int64(arr.length) != int64(arr.elemsLen) {
		return Value{}, false
	}
	return r.concatASCIIParts(first, true, arr.valueElems())
}

func (r *RealmPart) concatASCIIParts(first Value, hasFirst bool, elems []Value) (Value, bool) {
	var buf [256]byte
	written := 0
	appendPart := func(v Value) (int, bool) {
		o := v.o
		if o == nil || o.kind != KindString {
			return -1, false
		}
		m := len(ObjectRawString(o))
		if m == 0 {
			return 0, true
		}
		if m <= shortstrings.MaxBytes {
			data := math.Float64bits(v.n)
			if !shortstrings.IsASCII(data) {
				return -1, false
			}
			if written+m > len(buf) {
				return m, false
			}
			if m == 1 {
				buf[written] = byte(data)
			} else if written+8 <= len(buf) {
				binary.LittleEndian.PutUint64(buf[written:], data)
			} else {
				b := shortstrings.Bytes(data)
				copy(buf[written:], b[:m])
			}
			written += m
			return m, true
		}
		if o.flags&(objASCIIKnown|objASCII) != objASCIIKnown|objASCII {
			return -1, false
		}
		if written+m > len(buf) {
			return m, false
		}
		copy(buf[written:], ObjectRawString(o))
		written += m
		return m, true
	}

	overflowIdx := -1
	if hasFirst {
		m, ok := appendPart(first)
		if !ok {
			if m < 0 {
				return Value{}, false
			}
			overflowIdx = -2
		}
	}
	if overflowIdx == -1 {
		for i, e := range elems {
			PollerPollAtIndex(&r.Space.Poller, int64(i))
			m, ok := appendPart(e)
			if !ok {
				if m < 0 {
					return Value{}, false
				}
				overflowIdx = i
				break
			}
		}
	}
	if overflowIdx == -1 {
		return r.NewASCIIStringBytes(buf[:written]), true
	}
	// Overflowed 256-byte stack buffer: validate remaining parts and build into exact-sized slice.
	total := int64(written)
	startIdx := overflowIdx
	if overflowIdx == -2 {
		total += int64(len(ObjectRawString(first.o)))
		startIdx = 0
	}
	for i, e := range elems[startIdx:] {
		PollerPollAtIndex(&r.Space.Poller, int64(i))
		if !flatASCIIString(e) {
			return Value{}, false
		}
		total += int64(len(ObjectRawString(e.o)))
		if total > limits.MaxStringLength {
			return Value{}, false
		}
	}
	out := poll.MakeSlice[byte](r, total)
	pos := copy(out, buf[:written])
	var pace poll.Pacer
	copyPart := func(s wtf8.String) {
		for len(s) > poll.Interval {
			pos += copy(out[pos:], s[:poll.Interval])
			pace.Steps(r, poll.Interval)
			s = s[poll.Interval:]
		}
		pos += poll.CopyString(r, out[pos:], s)
		pace.Steps(r, len(s))
	}
	if overflowIdx == -2 {
		copyPart(ObjectRawString(first.o))
	}
	for _, e := range elems[startIdx:] {
		s := ObjectRawString(e.o)
		if len(s) <= shortstrings.MaxBytes {
			b := shortstrings.Bytes(math.Float64bits(e.n))
			pos += copy(out[pos:], b[:len(s)])
			pace.Steps(r, max(1, len(s)))
		} else {
			copyPart(s)
		}
	}
	return r.newLongASCIIString(wtf8.String(unsafe.String(&out[0], len(out)))), true
}

// RealmExtendTailString replaces prev as the tail of sb. ascii describes the appended text.
func RealmExtendTailString(r *RealmPart, prev *Object, sb *StringBuf, ascii bool) Value {
	ObjectClearBuilder(prev)
	return r.extendTailString(prev, wtf8.String(sb.String()), asciiFlags(ascii && ObjectIsASCII(prev)), sb)
}

func (r *RealmPart) extendTailString(prev *Object, s wtf8.String, flags uint8, sb *StringBuf) Value {
	sb.markShared(len(ObjectRawString(prev)))
	if flags&objASCII == 0 {
		if m := prev.stringMeta(); m != nil {
			meta := stringMeta{
				cursor: m.cursor,
			}
			if m.length != 0 {
				meta.length = m.length + wtf8.Len(&r.Poller, s[len(ObjectRawString(prev)):])
			}
			return r.newBufferedString(s, flags, unsafe.Pointer(sb), &meta)
		}
	}
	return r.newTailString(s, flags, sb)
}

func plainBufferedString(s wtf8.String, flags uint8, b unsafe.Pointer) Value {
	return Value{
		o: newText(&textObject{
			kind:       KindString,
			flags:      flags,
			shape:      sharedStringShape,
			text:       s,
			builder:    b,
			objectTail: &zeroTail,
		}),
	}
}

func (r *RealmPart) newBufferedString(s wtf8.String, flags uint8, b unsafe.Pointer, meta *stringMeta) Value {
	if len(s) > poll.Chunk && flags&objASCII == 0 && (meta == nil || meta.length == 0) {
		if meta == nil {
			meta = &stringMeta{}
		}
		meta.length = wtf8.Len(&r.Poller, s)
	}
	if meta == nil {
		return plainBufferedString(s, flags, b)
	}
	// The metadata belongs only to this string, so both have the same lifetime.
	p := &struct {
		object textTailObject
		meta   stringMeta
	}{
		object: textTailObject{
			kind:    KindString,
			flags:   flags,
			shape:   sharedStringShape,
			text:    s,
			builder: b,
		},
		meta: *meta,
	}
	p.object.tail.ext = &p.meta
	return Value{o: p.object.init()}
}

// DequeBuf is a forward-only double-ended byte buffer shared by a chain of prepended or two-sided
// concatenated strings; bytes in [sharedStart, sharedEnd) are immutable.
type DequeBuf struct {
	buf         []byte
	start       int
	end         int
	sharedStart int
	sharedEnd   int
}

// NewDequeBuf returns a double-ended buffer sized for initialLen bytes centered with slack,
// polling p before allocating large buffers.
func NewDequeBuf(p *Poller, initialLen int) *DequeBuf {
	slack := max(initialLen/4, 64)
	c := min(max(64, initialLen+slack), limits.MaxStringLength)
	if p != nil && c > PollChunk {
		p.Poll()
	}
	start := (c - initialLen) / 2
	return &DequeBuf{
		buf:         make([]byte, c),
		start:       start,
		end:         start,
		sharedStart: c,
		sharedEnd:   0,
	}
}

// NewPrependBuf returns a right-aligned double-ended buffer sized for initialLen bytes with
// front slack for prepend chains, polling p before allocating large buffers.
func NewPrependBuf(p *Poller, initialLen int) *DequeBuf {
	slack := max(initialLen/4, 64)
	c := min(max(64, initialLen+slack), limits.MaxStringLength)
	if p != nil && c > PollChunk {
		p.Poll()
	}
	return &DequeBuf{
		buf:         make([]byte, c),
		start:       c,
		end:         c,
		sharedStart: c,
		sharedEnd:   0,
	}
}

func (d *DequeBuf) Len() int       { return d.end - d.start }
func (d *DequeBuf) Start() int     { return d.start }
func (d *DequeBuf) End() int       { return d.end }
func (d *DequeBuf) Cap() int       { return len(d.buf) }
func (d *DequeBuf) Buf() []byte    { return d.buf }
func (d *DequeBuf) SetStart(s int) { d.start = s }
func (d *DequeBuf) SetEnd(e int)   { d.end = e }

func (d *DequeBuf) markShared(start, end int) {
	if start < d.sharedStart {
		d.sharedStart = start
	}
	if end > d.sharedEnd {
		d.sharedEnd = end
	}
}

// CanRewriteFront reports whether the first n bytes of d's live slice are not referenced by any shared string.
func (d *DequeBuf) CanRewriteFront(n int) bool {
	return d.start+n <= d.sharedStart
}

// CanRewriteBack reports whether the last n bytes of d's live slice are not referenced by any shared string.
func (d *DequeBuf) CanRewriteBack(n int) bool {
	return d.end-n >= d.sharedEnd
}

func (d *DequeBuf) stringValue() wtf8.String {
	if d.end == d.start {
		return ""
	}
	return wtf8.String(unsafe.String(&d.buf[d.start], d.end-d.start))
}

func (d *DequeBuf) grow(p *Poller, pre, suf int) {
	live := d.end - d.start
	total := pre + live + suf
	var newCap int
	if len(d.buf) < maxDoubleCap {
		newCap = max(len(d.buf)*2, total+total/2, 64)
	} else {
		newCap = max(len(d.buf)+len(d.buf)/2, total+total/2, 64)
	}
	if newCap > limits.MaxStringLength {
		newCap = max(total, limits.MaxStringLength)
	}
	if p != nil && newCap > PollChunk {
		p.Poll()
	}
	nb := make([]byte, newCap)
	var newStart int
	switch {
	case suf == 0 && d.end == len(d.buf):
		// Preserve right-alignment for pure prepend chains.
		newStart = newCap - live
	case pre == 0 && d.start == 0:
		// Preserve left-alignment for pure append chains.
		newStart = 0
	default:
		newStart = (newCap-total)/2 + pre
	}
	Copy(p, nb[newStart:], d.buf[d.start:d.end])
	d.buf = nb
	d.start = newStart
	d.end = newStart + live
	d.sharedStart = newCap
	d.sharedEnd = 0
}

func (d *DequeBuf) Prepend(p *Poller, s wtf8.String) {
	if len(s) == 0 {
		return
	}
	if len(s) > d.start {
		d.grow(p, len(s), 0)
	}
	d.start -= len(s)
	copyString(p, d.buf[d.start:], s)
}

func (d *DequeBuf) PrependBytes(p *Poller, b []byte) {
	if len(b) == 0 {
		return
	}
	if len(b) > d.start {
		d.grow(p, len(b), 0)
	}
	d.start -= len(b)
	Copy(p, d.buf[d.start:], b)
}

// PrependJoinedPair replaces the leading low surrogate in d with the combined supplementary code
// point formed with the trailing high surrogate of left, and prepends the rest of left.
// Caller must verify d.CanRewriteFront(3).
func (d *DequeBuf) PrependJoinedPair(p *Poller, left wtf8.String) {
	need := len(left) - 2
	if need > d.start {
		d.grow(p, need, 0)
	}
	hi := [3]byte{left[len(left)-3], left[len(left)-2], left[len(left)-1]}
	lo := [3]byte{d.buf[d.start], d.buf[d.start+1], d.buf[d.start+2]}
	var enc [4]byte
	wtf8.JoinPairBytes(&enc, hi, lo)
	d.buf[d.start-1] = enc[0]
	d.buf[d.start] = enc[1]
	d.buf[d.start+1] = enc[2]
	d.buf[d.start+2] = enc[3]
	d.start -= need
	if len(left) > 3 {
		copyString(p, d.buf[d.start:], left[:len(left)-3])
	}
}

func (d *DequeBuf) Append(p *Poller, s wtf8.String) {
	if len(s) == 0 {
		return
	}
	if d.end+len(s) > len(d.buf) {
		d.grow(p, 0, len(s))
	}
	copyString(p, d.buf[d.end:], s)
	d.end += len(s)
}

func (d *DequeBuf) AppendBytes(p *Poller, b []byte) {
	if len(b) == 0 {
		return
	}
	if d.end+len(b) > len(d.buf) {
		d.grow(p, 0, len(b))
	}
	Copy(p, d.buf[d.end:], b)
	d.end += len(b)
}

// AppendJoinedPair replaces the trailing high surrogate in d with the combined supplementary code
// point formed with the leading low surrogate of right, and appends the rest of right.
// Caller must verify d.CanRewriteBack(3).
func (d *DequeBuf) AppendJoinedPair(p *Poller, right wtf8.String) {
	need := len(right) - 2
	if d.end+need > len(d.buf) {
		d.grow(p, 0, need)
	}
	hi := [3]byte{d.buf[d.end-3], d.buf[d.end-2], d.buf[d.end-1]}
	lo := [3]byte{right[0], right[1], right[2]}
	var enc [4]byte
	wtf8.JoinPairBytes(&enc, hi, lo)
	d.buf[d.end-3] = enc[0]
	d.buf[d.end-2] = enc[1]
	d.buf[d.end-1] = enc[2]
	d.buf[d.end] = enc[3]
	if len(right) > 3 {
		copyString(p, d.buf[d.end+1:], right[3:])
	}
	d.end += need
}

func (d *DequeBuf) Wrap(p *Poller, pre, suf wtf8.String) {
	if len(pre) > d.start || d.end+len(suf) > len(d.buf) {
		d.grow(p, len(pre), len(suf))
	}
	if len(pre) > 0 {
		d.start -= len(pre)
		copyString(p, d.buf[d.start:], pre)
	}
	if len(suf) > 0 {
		copyString(p, d.buf[d.end:], suf)
		d.end += len(suf)
	}
}

// DequeBuilder returns the double-ended builder whose current contents are the string o, or nil.
func DequeBuilder(o *Object) *DequeBuf {
	if ValidateExec && o.kind != KindString {
		panic("storage: DequeBuilder on non-string")
	}
	if p := o.stringBuilder(); p != nil && o.flags&objDeque != 0 {
		if d := (*DequeBuf)(p); d.end-d.start == len(ObjectRawString(o)) {
			return d
		}
	}
	return nil
}

// RealmNewDequeString returns a string backed by d.
func RealmNewDequeString(r *RealmPart, d *DequeBuf, ascii bool) Value {
	flags := asciiFlags(ascii) | objDeque
	if cap(d.buf) < limits.MinDetachBackingBytes {
		flags |= objOwnedText
	}
	return r.newBufferedString(d.stringValue(), flags, unsafe.Pointer(d), nil)
}

// RealmExtendDequeASCII replaces prev as the active string of d after prepending/appending ASCII bytes.
func RealmExtendDequeASCII(r *RealmPart, prev *Object, d *DequeBuf, prependedLen, appendedLen int) Value {
	ObjectClearBuilder(prev)
	if d.start+prependedLen <= d.end-appendedLen {
		d.markShared(d.start+prependedLen, d.end-appendedLen)
	}
	flags := asciiFlags(ObjectIsASCII(prev)) | objDeque
	if cap(d.buf) < limits.MinDetachBackingBytes {
		flags |= objOwnedText
	}
	s := d.stringValue()
	if flags&objASCII == 0 {
		if m := prev.stringMeta(); m != nil {
			var meta stringMeta
			if prependedLen == 0 {
				meta.cursor = m.cursor
			}
			if m.length != 0 {
				meta.length = m.length + prependedLen + appendedLen
			}
			return r.newBufferedString(s, flags, unsafe.Pointer(d), &meta)
		}
	}
	return r.newBufferedString(s, flags, unsafe.Pointer(d), nil)
}

// RealmExtendDequeString replaces prev as the active string of d after prepending/appending.
func RealmExtendDequeString(r *RealmPart, prev *Object, d *DequeBuf, ascii bool, prepended, appended wtf8.String) Value {
	ObjectClearBuilder(prev)
	if d.start+len(prepended) <= d.end-len(appended) {
		d.markShared(d.start+len(prepended), d.end-len(appended))
	}
	flags := asciiFlags(ascii && ObjectIsASCII(prev)) | objDeque
	if cap(d.buf) < limits.MinDetachBackingBytes {
		flags |= objOwnedText
	}
	s := d.stringValue()
	if flags&objASCII == 0 {
		if m := prev.stringMeta(); m != nil {
			var meta stringMeta
			if len(prepended) == 0 {
				meta.cursor = m.cursor
			}
			if m.length != 0 {
				meta.length = m.length + wtf8.Len(&r.Poller, prepended) + wtf8.Len(&r.Poller, appended)
			}
			return r.newBufferedString(s, flags, unsafe.Pointer(d), &meta)
		}
	}
	return r.newBufferedString(s, flags, unsafe.Pointer(d), nil)
}
