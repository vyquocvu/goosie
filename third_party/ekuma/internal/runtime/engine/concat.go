// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"slices"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/shortstrings"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// AffixString adds an ASCII prefix and suffix to s, throwing if the result is too long.
func (cx *ExecutionContext) AffixString(prefix, s, suffix wtf8.String) wtf8.String {
	if len(s) > limits.MaxStringLength-len(prefix)-len(suffix) {
		cx.ThrowRangeError("invalid string length")
	}
	n := len(prefix) + len(s) + len(suffix)
	if n <= poll.Interval {
		return prefix + s + suffix
	}
	poll.BeforeAlloc(cx, n)
	b := wtf8.LimitedBuilder{
		Limit: n,
	}
	b.Grow(n)
	b.TryWriteString(cx, prefix)
	b.TryWriteString(cx, s)
	b.TryWriteString(cx, suffix)
	result, _ := b.OwnString(cx)
	return result
}

// [heap.ConcatCount] tracks repeated concatenations until a string is long enough
// to buffer. Appends use [heap.StringBuf]. Prepends start a right-aligned
// [heap.DequeBuf] with [heap.NewPrependBuf], and two-sided concatenations start
// with space at both ends. Both buffers keep the bytes in forward order.
//
// Only the latest result keeps the builder. Earlier strings may still share its
// bytes, so joining a surrogate pair in place requires an unshared boundary.

const minExclusiveCapacity = 64

// Concat returns the concatenation of the strings a and b.
func (cx *ExecutionContext) Concat(a, b heap.Value) heap.Value {
	if sb := heap.TailBuilder(heap.ValueRawObject(a)); sb != nil {
		// An ASCII suffix cannot join a surrogate pair.
		if heap.ObjectIsKnownASCII(heap.ValueRawObject(b)) {
			y := heap.ObjectRawString(heap.ValueRawObject(b))
			if y == "" {
				return a
			}
			if len(y) > limits.MaxStringLength-len(heap.ObjectRawString(heap.ValueRawObject(a))) {
				cx.ThrowRangeError("invalid string length")
			}
			sb.WriteString(&cx.Poller, string(y))
			return heap.RealmExtendTailString(cx.realmPart, heap.ValueRawObject(a), sb, true)
		}
		if data, n, ok := b.PackedShortString(); ok && shortstrings.IsASCII(data) {
			if n == 0 {
				return a
			}
			if n > limits.MaxStringLength-len(heap.ObjectRawString(heap.ValueRawObject(a))) {
				cx.ThrowRangeError("invalid string length")
				// ThrowRangeError does not return. Returning keeps b's bits out of what
				// Concat saves on entry.
				return heap.Undefined
			}
			bytes := shortstrings.Bytes(data)
			sb.Write(&cx.Poller, bytes[:n])
			return heap.RealmExtendTailString(cx.realmPart, heap.ValueRawObject(a), sb, true)
		}
	}
	if d := heap.DequeBuilder(heap.ValueRawObject(b)); d != nil {
		if heap.ObjectIsKnownASCII(heap.ValueRawObject(a)) {
			x := heap.ObjectRawString(heap.ValueRawObject(a))
			if x == "" {
				return b
			}
			if len(x) > limits.MaxStringLength-len(heap.ObjectRawString(heap.ValueRawObject(b))) {
				cx.ThrowRangeError("invalid string length")
			}
			d.Prepend(&cx.Poller, x)
			return heap.RealmExtendDequeString(cx.realmPart, heap.ValueRawObject(b), d, true, x, "")
		}
		if data, n, ok := a.PackedShortString(); ok && shortstrings.IsASCII(data) {
			if n == 0 {
				return b
			}
			if n > limits.MaxStringLength-len(heap.ObjectRawString(heap.ValueRawObject(b))) {
				cx.ThrowRangeError("invalid string length")
				return heap.Undefined
			}
			bytes := shortstrings.Bytes(data)
			d.PrependBytes(&cx.Poller, bytes[:n])
			return heap.RealmExtendDequeASCII(cx.realmPart, heap.ValueRawObject(b), d, n, 0)
		}
	}
	aN := a.StringByteLength()
	if aN <= shortstrings.MaxBytes {
		if aN == 0 {
			return b
		}
		bN := b.StringByteLength()
		if bN == 0 {
			return a
		}
		if bN <= shortstrings.MaxBytes && aN+bN <= shortstrings.MaxBytes+2 &&
			(aN+bN <= shortstrings.MaxBytes || heap.ShortStringsJoinPair(a, aN, b, bN)) {
			if v, ok := cx.concatShort(a, aN, b, bN); ok {
				return v
			}
		}
	}
	return cx.concat(a, heap.ValueRawString(a), b, heap.ValueRawString(b))
}

func (cx *ExecutionContext) concatShort(a heap.Value, aN int, b heap.Value, bN int) (heap.Value, bool) {
	x, y := heap.ValueShortStringBits(a), heap.ValueShortStringBits(b)
	data, n, ok := shortstrings.Concat(x, aN, y, bN)
	if !ok {
		return heap.Value{}, false
	}
	return heap.RealmPackedShortString(&cx.realm.realmPart, data, n), true
}

// concat returns the concatenation of a and b. x and y are the str of a and b when those are
// strings, and their string forms otherwise.
func (cx *ExecutionContext) concat(a heap.Value, x wtf8.String, b heap.Value, y wtf8.String) heap.Value {
	if x == "" && b.IsString() {
		return b
	}
	if y == "" && a.IsString() {
		return a
	}
	if len(y) > limits.MaxStringLength-len(x) {
		if !wtf8.JoinsPair(x, y) || len(y)-2 > limits.MaxStringLength-len(x) {
			cx.ThrowRangeError("invalid string length")
		}
	}
	n := len(x) + len(y)
	var ca, cb heap.ConcatCount
	if a.IsString() {
		if sb := heap.TailBuilder(heap.ValueRawObject(a)); sb != nil {
			if len(y) >= 3 && len(x) >= 3 && wtf8.JoinsPair(x, y) {
				nsb := new(heap.StringBuf)
				nsb.Grow(&cx.Poller, n-2)
				nsb.WriteString(&cx.Poller, string(x))
				nsb.WriteJoinedPair(&cx.Poller, y)
				return heap.RealmNewTailString(cx.realmPart, nsb, false)
			}
			sb.WriteString(&cx.Poller, string(y))
			return heap.RealmExtendTailString(cx.realmPart, heap.ValueRawObject(a), sb, heap.IsASCII(b, y))
		}
		if d := heap.DequeBuilder(heap.ValueRawObject(a)); d != nil {
			if len(y) >= 3 && len(x) >= 3 && wtf8.JoinsPair(x, y) {
				nd := heap.NewDequeBuf(&cx.Poller, n-2)
				nd.Append(&cx.Poller, x)
				nd.AppendJoinedPair(&cx.Poller, y)
				return heap.RealmNewDequeString(cx.realmPart, nd, false)
			}
			d.Append(&cx.Poller, y)
			return heap.RealmExtendDequeString(cx.realmPart, heap.ValueRawObject(a), d, heap.IsASCII(b, y), "", y)
		}
		ca = heap.ObjectExtConcatCount(heap.ValueRawObject(a))
	}
	if b.IsString() {
		if d := heap.DequeBuilder(heap.ValueRawObject(b)); d != nil {
			if len(y) >= 3 && len(x) >= 3 && wtf8.JoinsPair(x, y) {
				nd := heap.NewPrependBuf(&cx.Poller, n-2)
				nd.Prepend(&cx.Poller, y)
				nd.PrependJoinedPair(&cx.Poller, x)
				return heap.RealmNewDequeString(cx.realmPart, nd, false)
			}
			d.Prepend(&cx.Poller, x)
			return heap.RealmExtendDequeString(cx.realmPart, heap.ValueRawObject(b), d, heap.IsASCII(a, x), x, "")
		}
		if heap.TailBuilder(heap.ValueRawObject(b)) != nil {
			cb = heap.BufferAfter
		} else {
			cb = heap.ObjectExtConcatCount(heap.ValueRawObject(b))
		}
	}
	if len(y) >= 3 && len(x) >= 3 && wtf8.JoinsPair(x, y) {
		if n-2 >= heap.MinBufferedLength {
			if ca.Appends() >= heap.BufferAfter {
				sb := new(heap.StringBuf)
				sb.Grow(&cx.Poller, n-2)
				sb.WriteString(&cx.Poller, string(x))
				sb.WriteJoinedPair(&cx.Poller, y)
				return heap.RealmNewTailString(cx.realmPart, sb, false)
			}
			if cb.Prepends() >= heap.BufferAfter {
				d := heap.NewPrependBuf(&cx.Poller, n-2)
				d.Prepend(&cx.Poller, y)
				d.PrependJoinedPair(&cx.Poller, x)
				return heap.RealmNewDequeString(cx.realmPart, d, false)
			}
		}
		if n > poll.Chunk {
			cx.Poll()
		}
		return cx.concatenated(wtf8.Concat(cx, x, y), heap.NextCount(ca, cb))
	}
	if n >= heap.MinBufferedLength {
		if ca.Appends() >= heap.BufferAfter {
			sb := new(heap.StringBuf)
			sb.Grow(&cx.Poller, n)
			sb.WriteString(&cx.Poller, string(x))
			sb.WriteString(&cx.Poller, string(y))
			return heap.RealmNewTailString(cx.realmPart, sb, heap.IsASCII(a, x) && heap.IsASCII(b, y))
		}
		if cb.Prepends() >= heap.BufferAfter {
			d := heap.NewPrependBuf(&cx.Poller, n)
			d.Prepend(&cx.Poller, y)
			d.Prepend(&cx.Poller, x)
			return heap.RealmNewDequeString(cx.realmPart, d, heap.IsASCII(a, x) && heap.IsASCII(b, y))
		}
		if ca.Both() >= heap.BufferAfter || cb.Both() >= heap.BufferAfter {
			d := heap.NewDequeBuf(&cx.Poller, n)
			d.Append(&cx.Poller, x)
			d.Append(&cx.Poller, y)
			return heap.RealmNewDequeString(cx.realmPart, d, heap.IsASCII(a, x) && heap.IsASCII(b, y))
		}
	}
	if n <= shortstrings.MaxBytes {
		var data [shortstrings.MaxBytes]byte
		copy(data[:], x)
		copy(data[len(x):], y)
		return heap.RealmShortString(cx.realmPart, wtf8.String(data[:n]))
	}
	if n <= heap.MaxStackConcatBytes {
		var buf [heap.MaxStackConcatBytes]byte
		copy(buf[copy(buf[:], x):], y)
		return cx.memoizedConcat(&buf, n, heap.NextCount(ca, cb))
	}
	if n > poll.Chunk {
		cx.Poll()
		var sb heap.StringBuf
		sb.Grow(&cx.Poller, n)
		sb.WriteString(&cx.Poller, string(x))
		sb.WriteString(&cx.Poller, string(y))
		return cx.concatenated(wtf8.String(sb.String()), heap.NextCount(ca, cb))
	}
	return cx.concatenated(x+y, heap.NextCount(ca, cb))
}

// concatStringASCIIBytes returns the concatenation of the non-empty string a and the non-empty
// ASCII bytes y.
func (cx *ExecutionContext) concatStringASCIIBytes(a heap.Value, y []byte) heap.Value {
	aN := a.StringByteLength()
	if len(y) > limits.MaxStringLength-aN {
		cx.ThrowRangeError("invalid string length")
	}
	n := aN + len(y)
	if sb := heap.TailBuilder(heap.ValueRawObject(a)); sb != nil {
		sb.Write(&cx.Poller, y)
		return heap.RealmExtendTailString(cx.realmPart, heap.ValueRawObject(a), sb, true)
	}
	if d := heap.DequeBuilder(heap.ValueRawObject(a)); d != nil {
		d.AppendBytes(&cx.Poller, y)
		return heap.RealmExtendDequeASCII(cx.realmPart, heap.ValueRawObject(a), d, 0, len(y))
	}
	ca := heap.ObjectExtConcatCount(heap.ValueRawObject(a))
	if n >= heap.MinBufferedLength && ca.Appends() >= heap.BufferAfter {
		sb := new(heap.StringBuf)
		sb.Grow(&cx.Poller, n)
		var ascii bool
		if aN <= shortstrings.MaxBytes {
			data := heap.ValueShortStringBits(a)
			ascii = shortstrings.IsASCII(data)
			ab := shortstrings.Bytes(data)
			sb.Write(&cx.Poller, ab[:aN])
		} else {
			ascii = heap.ObjectIsASCII(heap.ValueRawObject(a))
			sb.WriteString(&cx.Poller, string(heap.ObjectRawString(heap.ValueRawObject(a))))
		}
		sb.Write(&cx.Poller, y)
		return heap.RealmNewTailString(cx.realmPart, sb, ascii)
	}
	if n <= shortstrings.MaxBytes {
		var data [shortstrings.MaxBytes]byte
		ab := shortstrings.Bytes(heap.ValueShortStringBits(a))
		copy(data[:], ab[:aN])
		copy(data[aN:], y)
		return heap.RealmShortString(cx.realmPart, wtf8.String(data[:n]))
	}
	if n <= heap.MaxStackConcatBytes {
		var buf [heap.MaxStackConcatBytes]byte
		if aN <= shortstrings.MaxBytes {
			ab := shortstrings.Bytes(heap.ValueShortStringBits(a))
			copy(buf[:], ab[:aN])
		} else {
			copy(buf[:], heap.ObjectRawString(heap.ValueRawObject(a)))
		}
		copy(buf[aN:], y)
		return cx.memoizedConcat(&buf, n, heap.NextCount(ca, 0))
	}
	if n > poll.Chunk {
		cx.Poll()
		var sb heap.StringBuf
		sb.Grow(&cx.Poller, n)
		if aN <= shortstrings.MaxBytes {
			ab := shortstrings.Bytes(heap.ValueShortStringBits(a))
			sb.Write(&cx.Poller, ab[:aN])
		} else {
			sb.WriteString(&cx.Poller, string(heap.ObjectRawString(heap.ValueRawObject(a))))
		}
		sb.Write(&cx.Poller, y)
		return cx.concatenated(wtf8.String(sb.String()), heap.NextCount(ca, 0))
	}
	var sb strings.Builder
	sb.Grow(n)
	if aN <= shortstrings.MaxBytes {
		ab := shortstrings.Bytes(heap.ValueShortStringBits(a))
		sb.Write(ab[:aN])
	} else {
		sb.WriteString(string(heap.ObjectRawString(heap.ValueRawObject(a))))
	}
	sb.Write(y)
	return heap.RealmNewConcatenatedBuilderString(cx.realmPart, &sb, heap.NextCount(ca, 0))
}

// concatASCIIBytesString returns the concatenation of the non-empty ASCII bytes x and the
// non-empty string b.
func (cx *ExecutionContext) concatASCIIBytesString(x []byte, b heap.Value) heap.Value {
	bN := b.StringByteLength()
	if len(x) > limits.MaxStringLength-bN {
		cx.ThrowRangeError("invalid string length")
	}
	n := len(x) + bN
	if d := heap.DequeBuilder(heap.ValueRawObject(b)); d != nil {
		d.PrependBytes(&cx.Poller, x)
		return heap.RealmExtendDequeASCII(cx.realmPart, heap.ValueRawObject(b), d, len(x), 0)
	}
	cb := heap.ObjectExtConcatCount(heap.ValueRawObject(b))
	if n >= heap.MinBufferedLength && cb.Prepends() >= heap.BufferAfter {
		d := heap.NewPrependBuf(&cx.Poller, n)
		var ascii bool
		if bN <= shortstrings.MaxBytes {
			data := heap.ValueShortStringBits(b)
			ascii = shortstrings.IsASCII(data)
			bb := shortstrings.Bytes(data)
			d.PrependBytes(&cx.Poller, bb[:bN])
		} else {
			ascii = heap.ObjectIsASCII(heap.ValueRawObject(b))
			d.Prepend(&cx.Poller, heap.ObjectRawString(heap.ValueRawObject(b)))
		}
		d.PrependBytes(&cx.Poller, x)
		return heap.RealmNewDequeString(cx.realmPart, d, ascii)
	}
	if n <= shortstrings.MaxBytes {
		var data [shortstrings.MaxBytes]byte
		copy(data[:], x)
		bb := shortstrings.Bytes(heap.ValueShortStringBits(b))
		copy(data[len(x):], bb[:bN])
		return heap.RealmShortString(cx.realmPart, wtf8.String(data[:n]))
	}
	if n <= heap.MaxStackConcatBytes {
		var buf [heap.MaxStackConcatBytes]byte
		copy(buf[:], x)
		if bN <= shortstrings.MaxBytes {
			bb := shortstrings.Bytes(heap.ValueShortStringBits(b))
			copy(buf[len(x):], bb[:bN])
		} else {
			copy(buf[len(x):], heap.ObjectRawString(heap.ValueRawObject(b)))
		}
		return cx.memoizedConcat(&buf, n, heap.NextCount(0, cb))
	}
	if n > poll.Chunk {
		cx.Poll()
		var sb heap.StringBuf
		sb.Grow(&cx.Poller, n)
		sb.Write(&cx.Poller, x)
		if bN <= shortstrings.MaxBytes {
			bb := shortstrings.Bytes(heap.ValueShortStringBits(b))
			sb.Write(&cx.Poller, bb[:bN])
		} else {
			sb.WriteString(&cx.Poller, string(heap.ObjectRawString(heap.ValueRawObject(b))))
		}
		return cx.concatenated(wtf8.String(sb.String()), heap.NextCount(0, cb))
	}
	var sb strings.Builder
	sb.Grow(n)
	sb.Write(x)
	if bN <= shortstrings.MaxBytes {
		bb := shortstrings.Bytes(heap.ValueShortStringBits(b))
		sb.Write(bb[:bN])
	} else {
		sb.WriteString(string(heap.ObjectRawString(heap.ValueRawObject(b))))
	}
	return heap.RealmNewConcatenatedBuilderString(cx.realmPart, &sb, heap.NextCount(0, cb))
}

// ConcatStrings returns the concatenation of the strings parts.
func (cx *ExecutionContext) ConcatStrings(parts []heap.Value) heap.Value {
	if len(parts) >= 2 && heap.TailBuilder(heap.ValueRawObject(parts[0])) == nil && heap.DequeBuilder(heap.ValueRawObject(parts[len(parts)-1])) == nil {
		var buf [heap.MaxStackConcatBytes]byte
		var written, nonEmpty int
		last := -1
		fast := true
		for idx, p := range parts {
			o := heap.ValueRawObject(p)
			nbytes := len(heap.ObjectRawString(o))
			if nbytes == 0 {
				continue
			}
			if written+nbytes > len(buf) {
				fast = false
				break
			}
			if nbytes == 1 {
				buf[written] = byte(heap.ValueShortStringBits(p))
				written++
			} else if nbytes <= shortstrings.MaxBytes {
				data := heap.ValueShortStringBits(p)
				if nbytes >= 3 && !shortstrings.IsASCII(data) {
					fast = false
					break
				}
				b := shortstrings.Bytes(data)
				copy(buf[written:], b[:nbytes])
				written += nbytes
			} else {
				if !heap.ObjectIsASCII(o) {
					fast = false
					break
				}
				copy(buf[written:], heap.ObjectRawString(o))
				written += nbytes
			}
			nonEmpty++
			last = idx
		}
		if fast {
			switch nonEmpty {
			case 0:
				return heap.EmptyString()
			case 1:
				return parts[last]
			}
			if written <= shortstrings.MaxBytes {
				return heap.RealmShortString(cx.realmPart, wtf8.String(buf[:written]))
			}
			ca := heap.ObjectExtConcatCount(heap.ValueRawObject(parts[0]))
			cb := heap.ObjectExtConcatCount(heap.ValueRawObject(parts[len(parts)-1]))
			if written < heap.MinBufferedLength || ca.Appends() < heap.BufferAfter && cb.Prepends() < heap.BufferAfter {
				var count heap.ConcatCount
				if len(parts) == 3 && nonEmpty == 3 {
					count = heap.NextWrapCount(ca, heap.ObjectExtConcatCount(heap.ValueRawObject(parts[1])), cb)
				} else {
					count = heap.NextCount(ca, cb)
				}
				return cx.memoizedConcat(&buf, written, count)
			}
		}
	}
	var n, nonEmpty, previousBytes int
	var needsUnpacking bool
	last := -1
	for i, p := range parts {
		nbytes := len(heap.ObjectRawString(heap.ValueRawObject(p)))
		needsUnpacking = needsUnpacking || nbytes <= shortstrings.MaxBytes && !heap.ObjectIsInterned(heap.ValueRawObject(p))
		if nbytes == 0 {
			continue
		}
		// A lone surrogate occupies three bytes in WTF-8.
		if previousBytes >= 3 && nbytes >= 3 && wtf8.JoinsPair(heap.ValueRawString(parts[last]), heap.ValueRawString(p)) {
			acc := parts[0]
			for _, p := range parts[1:] {
				acc = cx.Concat(acc, p)
			}
			return acc
		}
		if nbytes > limits.MaxStringLength-n {
			cx.ThrowRangeError("invalid string length")
		}
		n += nbytes
		last = i
		previousBytes = nbytes
		nonEmpty++
	}
	switch nonEmpty {
	case 0:
		return heap.EmptyString()
	case 1:
		return parts[last]
	}

	first := heap.ValueRawObject(parts[0])
	if sb := heap.TailBuilder(first); sb != nil {
		ascii := true
		for _, p := range parts[1:] {
			s := heap.ValueRawString(p)
			sb.WriteString(&cx.Poller, string(s))
			ascii = ascii && heap.IsASCII(p, s)
		}
		return heap.RealmExtendTailString(cx.realmPart, first, sb, ascii)
	}
	if len(parts) == 3 {
		mid := heap.ValueRawObject(parts[1])
		if d := heap.DequeBuilder(mid); d != nil {
			pre := heap.ValueRawString(parts[0])
			suf := heap.ValueRawString(parts[2])
			d.Wrap(&cx.Poller, pre, suf)
			return heap.RealmExtendDequeString(cx.realmPart, mid, d, heap.IsASCII(parts[0], pre) && heap.IsASCII(parts[2], suf), pre, suf)
		}
	}
	if end := heap.ValueRawObject(parts[len(parts)-1]); end != nil {
		if d := heap.DequeBuilder(end); d != nil {
			oldLen := d.Len()
			ascii := true
			for _, p := range slices.Backward(parts[:len(parts)-1]) {
				s := heap.ValueRawString(p)
				d.Prepend(&cx.Poller, s)
				ascii = ascii && heap.IsASCII(p, s)
			}
			prepended := wtf8.String(d.Buf()[d.Start() : d.End()-oldLen])
			return heap.RealmExtendDequeString(cx.realmPart, end, d, ascii, prepended, "")
		}
	}
	ca := heap.ObjectExtConcatCount(first)
	cb := heap.ObjectExtConcatCount(heap.ValueRawObject(parts[len(parts)-1]))
	var count heap.ConcatCount
	if len(parts) == 3 && nonEmpty == 3 {
		mid := heap.ValueRawObject(parts[1])
		cm := heap.ObjectExtConcatCount(mid)
		if n >= heap.MinBufferedLength && cm.Both() >= heap.BufferAfter {
			d := heap.NewDequeBuf(&cx.Poller, n)
			pre := heap.ValueRawString(parts[0])
			m := heap.ValueRawString(parts[1])
			suf := heap.ValueRawString(parts[2])
			d.Append(&cx.Poller, pre)
			d.Append(&cx.Poller, m)
			d.Append(&cx.Poller, suf)
			return heap.RealmNewDequeString(cx.realmPart, d, heap.IsASCII(parts[0], pre) && heap.IsASCII(parts[1], m) && heap.IsASCII(parts[2], suf))
		}
		count = heap.NextWrapCount(ca, cm, cb)
	} else {
		count = heap.NextCount(ca, cb)
	}
	if n < heap.MinBufferedLength || ca.Appends() < heap.BufferAfter && cb.Prepends() < heap.BufferAfter {
		if n <= heap.MaxStackConcatBytes {
			return cx.concatSmall(parts, n, count, needsUnpacking)
		}
		if n > poll.Chunk {
			cx.Poll()
			var sb heap.StringBuf
			sb.Grow(&cx.Poller, n)
			for _, p := range parts {
				sb.WriteString(&cx.Poller, string(heap.ValueRawString(p)))
			}
			return cx.concatenated(wtf8.String(sb.String()), count)
		}
		var sb strings.Builder
		sb.Grow(n)
		if needsUnpacking {
			for _, p := range parts {
				if heap.ValueIsShortString(p) {
					heap.ValueWriteShortString(p, &sb)
				} else {
					sb.WriteString(string(heap.ObjectRawString(heap.ValueRawObject(p))))
				}
			}
		} else {
			for _, p := range parts {
				sb.WriteString(string(heap.ObjectRawString(heap.ValueRawObject(p))))
			}
		}
		return heap.RealmNewConcatenatedBuilderString(cx.realmPart, &sb, count)
	}
	return cx.newBuffered(parts, n, ca.Appends() >= heap.BufferAfter)
}

// checkConcatLength throws a RangeError if concatenating parts exceeds [limits.MaxStringLength].
func (cx *ExecutionContext) checkConcatLength(parts []heap.Value) {
	var n int
	for _, p := range parts {
		nbytes := len(heap.ObjectRawString(heap.ValueRawObject(p)))
		if nbytes > limits.MaxStringLength-n {
			cx.checkConcatLengthSlow(parts)
			return
		}
		n += nbytes
	}
}

func (cx *ExecutionContext) checkConcatLengthSlow(parts []heap.Value) {
	var n, previousBytes int
	last := -1
	for i, p := range parts {
		nbytes := len(heap.ObjectRawString(heap.ValueRawObject(p)))
		if nbytes == 0 {
			continue
		}
		// Joining a trailing high surrogate with a leading low surrogate shrinks the
		// WTF-8 byte length by 2 bytes (3 + 3 -> 4).
		if previousBytes >= 3 && nbytes >= 3 && wtf8.JoinsPair(heap.ValueRawString(parts[last]), heap.ValueRawString(p)) {
			n -= 2
		}
		if nbytes > limits.MaxStringLength-n {
			cx.ThrowRangeError("invalid string length")
		}
		n += nbytes
		last = i
		previousBytes = nbytes
	}
}

// concatSmall joins parts with total byte length n, at most heap.MaxStackConcatBytes.
// No part is reversed and no boundary forms a surrogate pair.
func (cx *ExecutionContext) concatSmall(parts []heap.Value, n int, count heap.ConcatCount, needsUnpacking bool) heap.Value {
	if n <= shortstrings.MaxBytes {
		// Every part is a short string, whose value holds its bytes packed.
		var data uint64
		var shift int
		for _, p := range parts {
			data |= heap.ValueShortStringBits(p) << shift
			shift += 8 * len(heap.ObjectRawString(heap.ValueRawObject(p)))
		}
		return heap.RealmPackedShortString(&cx.realm.realmPart, data, n)
	}
	var buf [heap.MaxStackConcatBytes]byte
	var written int
	if needsUnpacking {
		for _, p := range parts {
			if nbytes := len(heap.ObjectRawString(heap.ValueRawObject(p))); nbytes <= shortstrings.MaxBytes {
				b := shortstrings.Bytes(heap.ValueShortStringBits(p))
				written += copy(buf[written:], b[:nbytes])
			} else {
				written += copy(buf[written:], heap.ObjectRawString(heap.ValueRawObject(p)))
			}
		}
	} else {
		for _, p := range parts {
			written += copy(buf[written:], heap.ObjectRawString(heap.ValueRawObject(p)))
		}
	}
	return cx.memoizedConcat(&buf, n, count)
}

// newBuffered returns the concatenation of the strings parts as the tail of a new StringBuf if
// tail is set, and as a right-aligned DequeBuf otherwise. n is the length in bytes.
func (cx *ExecutionContext) newBuffered(parts []heap.Value, n int, tail bool) heap.Value {
	ascii := true
	if tail {
		sb := new(heap.StringBuf)
		sb.Grow(&cx.Poller, n)
		for _, p := range parts {
			s := heap.ValueRawString(p)
			sb.WriteString(&cx.Poller, string(s))
			ascii = ascii && heap.IsASCII(p, s)
		}
		return heap.RealmNewTailString(cx.realmPart, sb, ascii)
	}
	d := heap.NewPrependBuf(&cx.Poller, n)
	for _, p := range slices.Backward(parts) {
		s := heap.ValueRawString(p)
		d.Prepend(&cx.Poller, s)
		ascii = ascii && heap.IsASCII(p, s)
	}
	return heap.RealmNewDequeString(cx.realmPart, d, ascii)
}

// concatenated returns s, the result of a concatenation without a builder, whose
// [heap.ConcatCount] is count.
func (cx *ExecutionContext) concatenated(s wtf8.String, count heap.ConcatCount) heap.Value {
	if len(s) <= shortstrings.MaxBytes {
		return cx.NewString(s)
	}
	return heap.RealmNewConcatenatedString(cx.realmPart, s, count)
}

// appendString returns the concatenation of the strings a and b for an append to a variable that
// holds a and receives the result. A result that is a new builder string is exclusively owned.
func (cx *ExecutionContext) appendString(a, b heap.Value) heap.Value {
	if heap.ObjectExtConcatCount(heap.ValueRawObject(a)).Appends() >= heap.BufferAfter {
		aLen, bLen := a.StringByteLength(), b.StringByteLength()
		if bLen > 0 && bLen <= limits.MaxStringLength-aLen && a.IsASCII() && b.IsASCII() {
			sb := new(heap.StringBuf)
			sb.Grow(&cx.Poller, max(minExclusiveCapacity, aLen+bLen))
			sb.WriteString(&cx.Poller, string(heap.ObjectRawString(heap.ValueRawObject(a))))
			sb.WriteString(&cx.Poller, string(heap.ValueRawString(b)))
			v := heap.RealmNewTailString(cx.realmPart, sb, true)
			heap.ObjectMarkExclusive(heap.ValueRawObject(v))
			return v
		}
	}
	v := cx.Concat(a, b)
	if heap.ValueRawObject(v) != heap.ValueRawObject(a) && heap.ValueRawObject(v) != heap.ValueRawObject(b) &&
		(heap.TailBuilder(heap.ValueRawObject(v)) != nil || heap.DequeBuilder(heap.ValueRawObject(v)) != nil) {
		heap.ObjectMarkExclusive(heap.ValueRawObject(v))
	}
	return v
}

// appendInPlace appends the string b to the string a, which is exclusively owned,
// and reports whether it did.
func (cx *ExecutionContext) appendInPlace(a, b heap.Value) bool {
	if sb := heap.TailBuilder(heap.ValueRawObject(a)); sb != nil {
		x := heap.ObjectRawString(heap.ValueRawObject(a))
		if heap.ObjectIsKnownASCII(heap.ValueRawObject(b)) {
			y := heap.ObjectRawString(heap.ValueRawObject(b))
			if len(y) > limits.MaxStringLength-len(x) {
				cx.ThrowRangeError("invalid string length")
				return false
			}
			sb.WriteString(&cx.Poller, string(y))
			heap.ObjectExtendExclusive(heap.ValueRawObject(a), cx, sb, true)
			return true
		}
		if data, n, ok := b.PackedShortString(); ok && shortstrings.IsASCII(data) {
			if n > limits.MaxStringLength-len(x) {
				cx.ThrowRangeError("invalid string length")
				return false
			}
			bytes := shortstrings.Bytes(data)
			sb.Write(&cx.Poller, bytes[:n])
			heap.ObjectExtendExclusive(heap.ValueRawObject(a), cx, sb, true)
			return true
		}
		y := heap.ValueRawString(b)
		if len(y) >= 3 && len(x) >= 3 && wtf8.JoinsPair(x, y) {
			if heap.ValueRawObject(a) == heap.ValueRawObject(b) || !sb.CanRewriteTail(3) {
				return false
			}
			if len(y)-2 > limits.MaxStringLength-len(x) {
				cx.ThrowRangeError("invalid string length")
				return false
			}
			sb.WriteJoinedPair(&cx.Poller, y)
			heap.ObjectExtendExclusiveJoined(heap.ValueRawObject(a), cx, sb, len(x), y)
			return true
		}
		if len(y) > limits.MaxStringLength-len(x) {
			cx.ThrowRangeError("invalid string length")
			return false
		}
		sb.WriteString(&cx.Poller, string(y))
		heap.ObjectExtendExclusive(heap.ValueRawObject(a), cx, sb, heap.IsASCII(b, y))
		return true
	}
	d := heap.DequeBuilder(heap.ValueRawObject(a))
	if d == nil {
		return false
	}
	x := heap.ObjectRawString(heap.ValueRawObject(a))
	if heap.ObjectIsKnownASCII(heap.ValueRawObject(b)) {
		y := heap.ObjectRawString(heap.ValueRawObject(b))
		if len(y) > limits.MaxStringLength-len(x) {
			cx.ThrowRangeError("invalid string length")
			return false
		}
		d.Append(&cx.Poller, y)
		heap.ObjectExtendDequeExclusive(heap.ValueRawObject(a), cx, d, true, y, false)
		return true
	}
	if data, n, ok := b.PackedShortString(); ok && shortstrings.IsASCII(data) {
		if n > limits.MaxStringLength-len(x) {
			cx.ThrowRangeError("invalid string length")
			return false
		}
		bytes := shortstrings.Bytes(data)
		d.AppendBytes(&cx.Poller, bytes[:n])
		heap.ObjectExtendDequeExclusiveASCII(heap.ValueRawObject(a), cx, d, n, false)
		return true
	}
	y := heap.ValueRawString(b)
	if len(y) >= 3 && len(x) >= 3 && wtf8.JoinsPair(x, y) {
		if heap.ValueRawObject(a) == heap.ValueRawObject(b) || !d.CanRewriteBack(3) {
			return false
		}
		if len(y)-2 > limits.MaxStringLength-len(x) {
			cx.ThrowRangeError("invalid string length")
			return false
		}
		d.AppendJoinedPair(&cx.Poller, y)
		heap.ObjectExtendDequeExclusiveJoined(heap.ValueRawObject(a), cx, d, len(x), b.StringLength(), false)
		return true
	}
	if len(y) > limits.MaxStringLength-len(x) {
		cx.ThrowRangeError("invalid string length")
		return false
	}
	d.Append(&cx.Poller, y)
	heap.ObjectExtendDequeExclusive(heap.ValueRawObject(a), cx, d, heap.IsASCII(b, y), y, false)
	return true
}

// prependString returns b + a for a variable that held a, with a new deque marked exclusive.
func (cx *ExecutionContext) prependString(a, b heap.Value) heap.Value {
	if heap.ObjectExtConcatCount(heap.ValueRawObject(a)).Prepends() >= heap.BufferAfter {
		aLen, bLen := a.StringByteLength(), b.StringByteLength()
		if bLen > 0 && bLen <= limits.MaxStringLength-aLen && a.IsASCII() && b.IsASCII() {
			d := heap.NewPrependBuf(&cx.Poller, max(minExclusiveCapacity, aLen+bLen))
			d.Prepend(&cx.Poller, heap.ObjectRawString(heap.ValueRawObject(a)))
			d.Prepend(&cx.Poller, heap.ValueRawString(b))
			v := heap.RealmNewDequeString(cx.realmPart, d, true)
			heap.ObjectMarkExclusive(heap.ValueRawObject(v))
			return v
		}
	}
	v := cx.Concat(b, a)
	if heap.ValueRawObject(v) != heap.ValueRawObject(a) && heap.ValueRawObject(v) != heap.ValueRawObject(b) && heap.DequeBuilder(heap.ValueRawObject(v)) != nil {
		heap.ObjectMarkExclusive(heap.ValueRawObject(v))
	}
	return v
}

// prependInPlace prepends b to the exclusive string a when its deque can hold the result.
func (cx *ExecutionContext) prependInPlace(a, b heap.Value) bool {
	d := heap.DequeBuilder(heap.ValueRawObject(a))
	if d == nil {
		return false
	}
	x := heap.ObjectRawString(heap.ValueRawObject(a))
	if heap.ObjectIsKnownASCII(heap.ValueRawObject(b)) {
		y := heap.ObjectRawString(heap.ValueRawObject(b))
		if len(y) == 0 {
			return true
		}
		if len(y) > limits.MaxStringLength-len(x) {
			cx.ThrowRangeError("invalid string length")
			return false
		}
		d.Prepend(&cx.Poller, y)
		heap.ObjectExtendDequeExclusive(heap.ValueRawObject(a), cx, d, true, y, true)
		return true
	}
	if data, n, ok := b.PackedShortString(); ok && shortstrings.IsASCII(data) {
		if n == 0 {
			return true
		}
		if n > limits.MaxStringLength-len(x) {
			cx.ThrowRangeError("invalid string length")
			return false
		}
		bytes := shortstrings.Bytes(data)
		d.PrependBytes(&cx.Poller, bytes[:n])
		heap.ObjectExtendDequeExclusiveASCII(heap.ValueRawObject(a), cx, d, n, true)
		return true
	}
	y := heap.ValueRawString(b)
	if len(y) >= 3 && len(x) >= 3 && wtf8.JoinsPair(y, x) {
		if heap.ValueRawObject(a) == heap.ValueRawObject(b) || !d.CanRewriteFront(3) {
			return false
		}
		if len(y)-2 > limits.MaxStringLength-len(x) {
			cx.ThrowRangeError("invalid string length")
			return false
		}
		d.PrependJoinedPair(&cx.Poller, y)
		heap.ObjectExtendDequeExclusiveJoined(heap.ValueRawObject(a), cx, d, len(x), b.StringLength(), true)
		return true
	}
	if len(y) > limits.MaxStringLength-len(x) {
		cx.ThrowRangeError("invalid string length")
		return false
	}
	d.Prepend(&cx.Poller, y)
	heap.ObjectExtendDequeExclusive(heap.ValueRawObject(a), cx, d, heap.IsASCII(b, y), y, true)
	return true
}
