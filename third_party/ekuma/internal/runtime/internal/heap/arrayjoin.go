// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"encoding/binary"
	"math"
	"strconv"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/shortstrings"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// FastResult reports the outcome of a fast-path array join or serialization.
type FastResult uint8

const (
	// FastDeclined reports that the fast path does not apply and the caller must fall back.
	FastDeclined FastResult = iota
	// FastOK reports that the fast path succeeded.
	FastOK
	// FastOverflow reports that the result would exceed [limits.MaxStringLength] bytes.
	FastOverflow
)

// RealmJoinStrings is quiet.Context.JoinStrings.
func RealmJoinStrings(r *RealmPart, o *Object, length int64, sep wtf8.String) (Value, FastResult) {
	if o.kind != KindArray || o.flags&objSparse != 0 || int64(o.length) != length || int64(ObjectElemCount(o)) != length {
		return Value{}, FastDeclined
	}
	// The general join writes long separators in polled chunks.
	if len(sep) > poll.Interval {
		return Value{}, FastDeclined
	}
	if !wtf8.IsASCII(sep) {
		if o.isPacked() && ObjectElemCount(o) > 0 {
			sepMin := int64(minJoinedBytes(sep))
			count := int64(ObjectElemCount(o))
			if sepMin*(count-1)+count > limits.MaxStringLength {
				return Value{}, FastOverflow
			}
		}
		return Value{}, FastDeclined
	}
	if o.isPacked() {
		return r.joinPackedNumbers(o, sep)
	}
	elems := o.valueElems()
	if sep == "" && length <= poll.Interval {
		if v, ok := r.concatASCIIParts(Value{}, false, elems); ok {
			return v, FastOK
		}
	}
	var n int64
	var short bool
	for i, e := range elems {
		if i > 0 {
			if n += int64(len(sep)); n > limits.MaxStringLength {
				return Value{}, FastOverflow
			}
		}
		if e.o == nil || e.o.kind != KindString {
			return Value{}, FastDeclined
		}
		// The bits of a short string tell whether it is ASCII.
		m := len(ObjectRawString(e.o))
		short = short || m <= shortstrings.MaxBytes
		if m <= shortstrings.MaxBytes {
			if !shortstrings.IsASCII(math.Float64bits(e.n)) {
				return Value{}, FastDeclined
			}
		} else if !e.IsASCII() {
			return Value{}, FastDeclined
		}
		if n += int64(m); n > limits.MaxStringLength {
			return Value{}, FastOverflow
		}
		if i&(poll.Interval-1) == poll.Interval-1 {
			r.Poll()
		}
	}
	if short {
		return r.joinShort(elems, sep, n), FastOK
	}
	var b strings.Builder
	growJoin(r, &b, n)
	var lastPoll int
	for i, e := range elems {
		if i > 0 {
			b.WriteString(string(sep))
		}
		writeJoinPart(r, &b, e.o.String())
		if b.Len()-lastPoll >= poll.Interval {
			r.Poll()
			lastPoll = b.Len()
		}
	}
	return r.NewASCIIBuilderString(&b), FastOK
}

// minJoinedBytes returns a lower bound on the WTF-8 bytes added when appending s to a non-empty
// prefix, accounting for a possible surrogate pair merge at the start of s.
func minJoinedBytes(s wtf8.String) int {
	m := len(s)
	if m >= 3 && s[0] == 0xED && s[1] >= 0xB0 {
		m -= 2
	}
	return m
}

// minJoinedStringBytes returns a lower bound on the WTF-8 bytes added when appending the string
// value v to a non-empty prefix, accounting for a possible surrogate pair merge at the start of v.
func minJoinedStringBytes(v Value) int {
	text := ObjectRawString(v.o)
	m := len(text)
	if m < 3 {
		return m
	}
	var b0, b1 byte
	if m <= shortstrings.MaxBytes {
		data := math.Float64bits(v.n)
		b0, b1 = byte(data), byte(data>>8)
	} else {
		b0, b1 = text[0], text[1]
	}
	if b0 == 0xED && b1 >= 0xB0 {
		m -= 2
	}
	return m
}

// RealmJoinWouldOverflowFrom is quiet.Context.JoinWouldOverflowFrom.
func RealmJoinWouldOverflowFrom(r *RealmPart, o *Object, length, start, written int64, sep wtf8.String) bool {
	if o.kind != KindArray || o.flags&objSparse != 0 || int64(o.length) != length || int64(ObjectElemCount(o)) != length || o.isPacked() || start < 0 || start >= length {
		return false
	}
	return r.joinWouldOverflowFrom(o, int(start), written, sep)
}

// joinWouldOverflowFrom continues checking whether joining o's elements from index start with running
// lower-bound byte total n (covering elements and separators before start) is guaranteed to exceed
// limits.MaxStringLength without observable side effects.
func (r *RealmPart) joinWouldOverflowFrom(o *Object, start int, n int64, sep wtf8.String) bool {
	elems := o.valueElems()
	sepMin := int64(minJoinedBytes(sep))
	noInherited := ObjectInheritsNoIndex(o)
	for i := start; i < len(elems); i++ {
		if i > 0 {
			n += sepMin
			if n > limits.MaxStringLength {
				return true
			}
		}
		e := elems[i]
		switch {
		case e.IsHole():
			if !noInherited {
				return false
			}
		case e.IsNullish():
		case e.IsNumber():
			n++
		case e.o.kind == KindString:
			n += int64(minJoinedStringBytes(e))
		case e.IsBool():
			if e.o == trueObject {
				n += 4
			} else {
				n += 5
			}
		case e.o.kind == KindBigInt:
			n++
		default:
			// Objects may run user code via ToString and Symbols throw TypeError.
			return false
		}
		if n > limits.MaxStringLength {
			return true
		}
		if i&(poll.Interval-1) == poll.Interval-1 {
			r.Poll()
		}
	}
	return false
}

// joinPackedNumbers joins a packed numeric array with the ASCII separator sep when the result
// fits in limits.MaxStringLength bytes.
func (r *RealmPart) joinPackedNumbers(o *Object, sep wtf8.String) (Value, FastResult) {
	n := ObjectElemCount(o)
	if n == 0 {
		return r.NewString(""), FastOK
	}
	sepLen := len(sep)
	sepBytes := int64(sepLen) * int64(n-1)
	if sepBytes+int64(n) > limits.MaxStringLength {
		return Value{}, FastOverflow
	}
	var b strings.Builder
	poll.BeforeAlloc(r, sepBytes)
	est := int64(n)*4 + sepBytes
	b.Grow(int(min(est, poll.Interval)))
	var pace poll.Pacer
	var buf [32]byte
	if o.isPackedInts() {
		ints := o.int32Elems()
		for i, v := range ints {
			if i > 0 {
				if int64(b.Len())+int64(sepLen) > limits.MaxStringLength {
					return Value{}, FastOverflow
				}
				b.WriteString(string(sep))
			}
			s := strconv.AppendInt(buf[:0], int64(v), 10)
			if int64(b.Len())+int64(len(s)) > limits.MaxStringLength {
				return Value{}, FastOverflow
			}
			b.Write(s)
			pace.Steps(r, len(s)+sepLen)
		}
		return r.NewASCIIBuilderString(&b), FastOK
	}
	nums := o.float64Elems()
	for i, v := range nums {
		if i > 0 {
			if int64(b.Len())+int64(sepLen) > limits.MaxStringLength {
				return Value{}, FastOverflow
			}
			b.WriteString(string(sep))
		}
		s := numconv.AppendNumber(buf[:0], v)
		if int64(b.Len())+int64(len(s)) > limits.MaxStringLength {
			return Value{}, FastOverflow
		}
		b.Write(s)
		pace.Steps(r, len(s)+sepLen)
	}
	return r.NewASCIIBuilderString(&b), FastOK
}

// RealmAppendPackedJSONNumbers is quiet.Context.AppendPackedJSONNumbers.
func RealmAppendPackedJSONNumbers(r *RealmPart, dst []byte, o *Object, n int64) ([]byte, FastResult) {
	return r.appendPackedJSONNumbers(dst, o, n, limits.MaxStringLength)
}

func (r *RealmPart) appendPackedJSONNumbers(dst []byte, o *Object, n int64, maxLen int) ([]byte, FastResult) {
	if !o.isPacked() || int64(ObjectElemCount(o)) != n {
		return dst, FastDeclined
	}
	if n == 0 {
		return dst, FastOK
	}
	if int64(len(dst))+2*n-1 > int64(maxLen) {
		return dst, FastOverflow
	}
	est := min(n*4, poll.Interval, int64(maxLen)-int64(len(dst))+1)
	if int64(cap(dst)-len(dst)) < est {
		dst = growJSONNumbers(r, dst, int(est))
	}
	if o.isPackedInts() {
		ints := o.int32Elems()
		for i, v := range ints {
			if cap(dst)-len(dst) < 12 && cap(dst) >= poll.Interval {
				dst = growJSONNumbers(r, dst, 12)
			}
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = strconv.AppendInt(dst, int64(v), 10)
			if len(dst) > maxLen {
				return dst, FastOverflow
			}
			if i&(poll.Interval-1) == poll.Interval-1 {
				r.Poll()
			}
		}
		return dst, FastOK
	}
	nums := o.float64Elems()
	for i, v := range nums {
		if cap(dst)-len(dst) < 32 && cap(dst) >= poll.Interval {
			dst = growJSONNumbers(r, dst, 32)
		}
		if i > 0 {
			dst = append(dst, ',')
		}
		if v-v != 0 { // NaN or ±Inf
			dst = append(dst, "null"...)
		} else {
			dst = numconv.AppendNumber(dst, v)
		}
		if len(dst) > maxLen {
			return dst, FastOverflow
		}
		if i&(poll.Interval-1) == poll.Interval-1 {
			r.Poll()
		}
	}
	return dst, FastOK
}

func growJSONNumbers(r *RealmPart, dst []byte, extra int) []byte {
	room := max(len(dst)+extra, min(limits.MaxStringLength, cap(dst)+cap(dst)/2))
	grown := poll.MakeSliceCap[byte](r, len(dst), room)
	poll.Copy(r, grown, dst)
	return grown
}

// joinShort handles short strings for [RealmJoinStrings]. n is the byte length of the result.
func (r *RealmPart) joinShort(elems []Value, sep wtf8.String, n int64) Value {
	var lastPoll int
	var w joinWriter
	growJoin(r, &w.sb, n)
	var sepData uint64
	if len(sep) <= shortstrings.MaxBytes {
		sepData = shortstrings.Pack(sep)
	}
	for i, e := range elems {
		if i > 0 && len(sep) > 0 {
			if len(sep) <= shortstrings.MaxBytes {
				w.writePacked(sepData, len(sep))
			} else {
				if w.k > 0 {
					w.flush()
				}
				w.sb.WriteString(string(sep))
			}
		}
		if m := len(ObjectRawString(e.o)); m <= shortstrings.MaxBytes {
			w.writePacked(math.Float64bits(e.n), m)
		} else {
			if w.k > 0 {
				w.flush()
			}
			writeJoinPart(r, &w.sb, e.o.String())
		}
		if w.sb.Len()+w.k-lastPoll >= poll.Interval || i&(poll.Interval-1) == poll.Interval-1 {
			r.Poll()
			lastPoll = w.sb.Len() + w.k
		}
	}
	w.flush()
	return r.NewASCIIBuilderString(&w.sb)
}

// RealmJoinStrings has checked the total against MaxStringLength.
func growJoin(r *RealmPart, b *strings.Builder, n int64) {
	poll.BeforeAlloc(r, n)
	b.Grow(int(n))
}

func writeJoinPart(r *RealmPart, b *strings.Builder, s wtf8.String) {
	if len(s) <= poll.Interval {
		b.WriteString(string(s))
		return
	}
	for part := range wtf8.Chunks(r, s, poll.Interval) {
		b.WriteString(string(part))
	}
}

// joinChunk is the number of bytes of packed strings that a joinWriter collects before it
// writes them to its builder.
const joinChunk = 128

// joinWriter writes the parts of a join to sb, collecting packed strings in chunk. A longer part
// goes to sb after a flush of chunk.
type joinWriter struct {
	sb strings.Builder

	// k is the number of bytes in chunk. It stays below joinChunk between writes, so that a
	// packed string's eight bytes always fit.
	k     int
	chunk [joinChunk + shortstrings.MaxBytes]byte
}

// writePacked writes the packed string data whose byte length is n.
func (w *joinWriter) writePacked(data uint64, n int) {
	binary.LittleEndian.PutUint64(w.chunk[w.k:], data)
	w.k += n
	if w.k >= joinChunk {
		w.flush()
	}
}

// flush writes the collected bytes to sb.
func (w *joinWriter) flush() {
	w.sb.Write(w.chunk[:w.k])
	w.k = 0
}
