// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"sync/atomic"
	"unsafe"

	"github.com/hajimehoshi/ekuma/internal/poll"
)

// ArrayBuffer is the data block of an ArrayBuffer or SharedArrayBuffer object.
type ArrayBuffer struct {
	// data is the data block of a buffer that is not shared, and nil for a shared buffer.
	data []byte

	// block is the data block of a shared buffer, and nil otherwise.
	block *SharedDataBlock

	// max is [[ArrayBufferMaxByteLength]], or -1 for a buffer whose length is fixed.
	max int

	// backingCap is the capacity of the underlying Go backing array of data, or 0 when detached
	// or shared.
	backingCap int

	// state is bufferDetached or bufferShared for a buffer whose bytes are not in data,
	// so that one check sends both to the slow paths.
	state bufferState

	immutable bool

	// hasDetachKey reports whether [[ArrayBufferDetachKey]] is set, which only the host's buffers
	// have, so that JavaScript cannot detach them.
	hasDetachKey bool

	// slowLength is the length of a buffer whose state is not bufferPlain: that of its shared
	// data block, or -1 when it is detached.
	slowLength *atomic.Int64
}

// detachedLength is the slowLength of the detached buffers.
var detachedLength = func() *atomic.Int64 {
	var n atomic.Int64
	n.Store(-1)
	return &n
}()

// bufferState is the state of an [ArrayBuffer] that its fast paths do not handle.
type bufferState uint8

const (
	bufferPlain bufferState = iota
	bufferDetached
	bufferShared
)

// Bytes returns the contents of b, or nil when b is shared or detached. The slice stays valid
// until b is resized or detached, and must not be modified when b is immutable. The bytes
// of a shared buffer are reached with [ArrayBuffer.Lock].
func (b *ArrayBuffer) Bytes() []byte {
	return b.data
}

// BackingCap returns the capacity of the underlying backing array of b, or 0 when b is
// detached or shared.
func (b *ArrayBuffer) BackingCap() int {
	return b.backingCap
}

// Lock returns the contents of b. For a shared b, it also keeps the other agents from accessing
// the data block until [ArrayBuffer.Unlock] is called. No JavaScript may run and no other shared
// data block may be locked in between. The slice is valid until then.
func (b *ArrayBuffer) Lock() []byte {
	if b.block != nil {
		b.block.mu.Lock()
		return b.block.data
	}
	return b.data
}

// Unlock ends the access of [ArrayBuffer.Lock].
func (b *ArrayBuffer) Unlock() {
	if b.block != nil {
		b.block.mu.Unlock()
	}
}

// ByteLength returns the length of b in bytes, which is 0 when b is detached.
func (b *ArrayBuffer) ByteLength() int {
	if b.block != nil {
		return b.block.byteLength()
	}
	return len(b.data)
}

// MaxByteLength returns [[ArrayBufferMaxByteLength]] of a resizable or growable b,
// and its length otherwise.
func (b *ArrayBuffer) MaxByteLength() int {
	if b.max < 0 {
		return b.ByteLength()
	}
	return b.max
}

// IsResizable reports whether b is a resizable ArrayBuffer or a growable SharedArrayBuffer.
func (b *ArrayBuffer) IsResizable() bool {
	return b.max >= 0
}

// IsDetached implements IsDetachedBuffer.
func (b *ArrayBuffer) IsDetached() bool {
	return b.state == bufferDetached
}

// IsShared implements IsSharedArrayBuffer.
func (b *ArrayBuffer) IsShared() bool {
	return b.block != nil
}

// IsImmutable implements IsImmutableBuffer.
func (b *ArrayBuffer) IsImmutable() bool {
	return b.immutable
}

// ArrayBufferSetImmutable marks b as immutable or mutable.
func ArrayBufferSetImmutable(b *ArrayBuffer, immutable bool) {
	b.immutable = immutable
}

// HasDetachKey reports whether [[ArrayBufferDetachKey]] of b is not empty.
func (b *ArrayBuffer) HasDetachKey() bool {
	return b.hasDetachKey
}

// SameDataBlock reports whether b and c have the same data block.
func (b *ArrayBuffer) SameDataBlock(c *ArrayBuffer) bool {
	return b == c || b.block != nil && b.block == c.block
}

// SharedDataBlock returns the data block of the shared buffer b, or nil when b is not shared.
// Another agent, which may run on another goroutine, creates a SharedArrayBuffer over the block with
// [RealmPart.NewSharedArrayBufferObject].
func (b *ArrayBuffer) SharedDataBlock() *SharedDataBlock {
	return b.block
}

// minShrinkBufferCap is the smallest backing capacity that [Poller.ResizeBuffer]
// reallocates to reclaim unused space when shrinking.
const minShrinkBufferCap = 4096

// ResizeBuffer changes the length of the resizable b, which is not shared, to n, which must not
// exceed [ArrayBuffer.MaxByteLength]. New bytes are zero.
func (p *Poller) ResizeBuffer(b *ArrayBuffer, n int) {
	data := b.data
	old := len(data)
	curCap := cap(data)
	if n > curCap {
		newCap := grownCap(n, curCap, b.max)
		d := poll.MakeSliceCap[byte](p, n, newCap)
		Copy(p, d, data)
		b.data = d
		b.backingCap = cap(d)
		return
	}
	if curCap > minShrinkBufferCap && n <= curCap/4 {
		if n == 0 {
			b.data = []byte{}
			b.backingCap = 0
			return
		}
		newCap := 2 * n
		d := poll.MakeSliceCap[byte](p, n, newCap)
		Copy(p, d, data)
		b.data = d
		b.backingCap = cap(d)
		return
	}
	if n > old {
		extended := data[:n]
		if n-old > PollChunk {
			p.Poll()
		}
		Clear(p, extended[old:n])
		b.data = extended
		return
	}
	b.data = data[:n]
}

// GrowBuffer grows the growable SharedArrayBuffer b to n bytes, which must not exceed
// [ArrayBuffer.MaxByteLength]. It reports false, without changing b, when n is smaller than the
// length, which another agent may have grown.
func (p *Poller) GrowBuffer(b *ArrayBuffer, n int) bool {
	blk := b.block
	blk.growMu.Lock()
	defer blk.growMu.Unlock()
	ok, newCap := blk.tryGrowInPlace(n, b.max)
	if newCap == 0 {
		return ok
	}
	d := poll.MakeSliceCap[byte](p, n, newCap)
	if newCap > PollChunk {
		p.Poll()
	}
	return blk.commitGrow(p, d, n)
}

func (blk *SharedDataBlock) tryGrowInPlace(n, maxLen int) (ok bool, newCap int) {
	blk.mu.Lock()
	defer blk.mu.Unlock()
	if n < len(blk.data) {
		return false, 0
	}
	if n <= cap(blk.data) {
		// SharedDataBlock only grows and every backing slice starts zeroed,
		// so bytes in [len(blk.data):cap(blk.data)] are already zero.
		blk.data = blk.data[:n]
		blk.length.Store(int64(n))
		return true, 0
	}
	return false, grownCap(n, cap(blk.data), maxLen)
}

func (blk *SharedDataBlock) commitGrow(p *Poller, d []byte, n int) bool {
	blk.mu.Lock()
	defer blk.mu.Unlock()
	if n < len(blk.data) {
		return false
	}
	if n <= cap(blk.data) {
		blk.data = blk.data[:n]
		blk.length.Store(int64(n))
		return true
	}
	Copy(p, d, blk.data)
	blk.data = d
	blk.length.Store(int64(n))
	return true
}

// grownCap returns the geometric growth capacity for a buffer growing to n bytes
// from curCap, clamped to maxLen without overflowing int.
func grownCap(n, curCap, maxLen int) int {
	if curCap >= maxLen-curCap {
		return maxLen
	}
	return max(n, 2*curCap)
}

// CopyBufferBytes copies n bytes from src at srcOffset to dst at dstOffset, as copy does when the
// two have the same data block. Both ranges must be within the buffers, which are not detached.
func (p *Poller) CopyBufferBytes(dst *ArrayBuffer, dstOffset int, src *ArrayBuffer, srcOffset, n int) {
	if dst.block == nil && src.block == nil && n <= PollChunk {
		copy(dst.data[dstOffset:dstOffset+n], src.data[srcOffset:srcOffset+n])
		return
	}
	if n > PollChunk {
		p.Poll()
	}
	same := dst.SameDataBlock(src)
	backwards := same && srcOffset < dstOffset && dstOffset < srcOffset+n
	if !same && dst.hasDetachKey && src.hasDetachKey && n > 1 {
		// Distinct host buffers may overlap at an unknown offset. Copy backwards
		// when the destination starts strictly inside the source range.
		target := uintptr(unsafe.Pointer(&dst.data[dstOffset]))
		srcStart := uintptr(unsafe.Pointer(&src.data[srcOffset+1]))
		srcEnd := uintptr(unsafe.Pointer(&src.data[srcOffset+n-1]))
		backwards = target >= srcStart && target <= srcEnd
	}
	var scratch []byte
	if !same && dst.block != nil && src.block != nil {
		// Only one shared block may be locked at a time.
		scratch = make([]byte, min(n, PollChunk))
	}
	for left := n; left > 0; {
		size := min(left, PollChunk)
		off := n - left
		if backwards {
			off = left - size
		}
		d, s := dstOffset+off, srcOffset+off
		switch {
		case dst.block == nil && src.block == nil:
			copy(dst.data[d:d+size], src.data[s:s+size])
		case same:
			copyWithin(dst, d, s, size)
		case scratch != nil:
			readBytes(scratch[:size], src, s)
			writeBytes(dst, d, scratch[:size])
		default:
			copyWithOneShared(dst, d, src, s, size)
		}
		left -= size
		if left > 0 {
			p.Poll()
		}
	}
}

func readBytes(dst []byte, b *ArrayBuffer, offset int) {
	data := b.Lock()
	defer b.Unlock()
	copy(dst, data[offset:])
}

// copyWithOneShared copies n bytes from src at srcOffset to dst at dstOffset, one of which is not shared.
func copyWithOneShared(dst *ArrayBuffer, dstOffset int, src *ArrayBuffer, srcOffset, n int) {
	s := src.Lock()
	defer src.Unlock()
	d := dst.Lock()
	defer dst.Unlock()
	copy(d[dstOffset:dstOffset+n], s[srcOffset:srcOffset+n])
}

// writeBytes copies src to b at offset.
func writeBytes(b *ArrayBuffer, offset int, src []byte) {
	d := b.Lock()
	defer b.Unlock()
	copy(d[offset:offset+len(src)], src)
}

// copyWithin copies n bytes of b from srcOffset to dstOffset.
func copyWithin(b *ArrayBuffer, dstOffset, srcOffset, n int) {
	d := b.Lock()
	defer b.Unlock()
	copy(d[dstOffset:dstOffset+n], d[srcOffset:srcOffset+n])
}

// NewSharedArrayBufferObject returns a SharedArrayBuffer with the prototype proto over the data
// block blk, which may come from another agent.
func (r *RealmPart) NewSharedArrayBufferObject(proto *Object, blk *SharedDataBlock) *Object {
	return NewObjectWithState(RealmShapeFor(r, proto), classArrayBuffer, &ArrayBuffer{
		block:      blk,
		max:        blk.max,
		state:      bufferShared,
		slowLength: &blk.length,
	})
}

// RealmNewArrayBufferFromBytes returns an ArrayBuffer with the prototype proto whose data is b,
// which it keeps. maxByteLength is -1 for a buffer whose length is fixed and must not be
// smaller than len(b) otherwise.
func RealmNewArrayBufferFromBytes(r *RealmPart, proto *Object, b []byte, maxByteLength int) *Object {
	if b == nil {
		b = []byte{}
	}
	w := &arrayBufferObject{
		state: ArrayBuffer{
			data:       b,
			max:        maxByteLength,
			backingCap: cap(b),
		},
	}
	return w.InitWithState(RealmShapeFor(r, proto), classArrayBuffer, &w.state)
}

// arrayBufferObject is an ArrayBuffer object together with its state, so that creating one is
// a single allocation.
type arrayBufferObject struct {
	PropertyObject
	state ArrayBuffer
}

// ArrayBufferData returns the [[ArrayBufferData]] of v, or nil when v is neither an ArrayBuffer
// nor a SharedArrayBuffer object.
func ArrayBufferData(v Value) *ArrayBuffer {
	if v.IsObject() && v.o.class == classArrayBuffer {
		return ObjectExtState(v.o).(*ArrayBuffer)
	}
	return nil
}

// NewImmutableArrayBufferFromBytes returns an immutable ArrayBuffer with the prototype proto
// whose data is b, which it keeps. b must not be modified afterwards.
func (r *RealmPart) NewImmutableArrayBufferFromBytes(proto *Object, b []byte) *Object {
	o := RealmNewArrayBufferFromBytes(r, proto, b, -1)
	ObjectExtState(o).(*ArrayBuffer).immutable = true
	return o
}

// NewImmutableArrayBufferSlice returns an immutable ArrayBuffer with the prototype proto
// sharing src's bytes in [first:final] and preserving src's backing capacity. src must be
// immutable and [first:final] must be within src.Bytes().
func (r *RealmPart) NewImmutableArrayBufferSlice(proto *Object, src *ArrayBuffer, first, final int) *Object {
	o := r.NewImmutableArrayBufferFromBytes(proto, src.data[first:final:final])
	ObjectExtState(o).(*ArrayBuffer).backingCap = src.backingCap
	return o
}

// NewHostArrayBufferObject returns an ArrayBuffer of fixed length with the prototype proto whose
// data block is b, which it keeps. Its [[ArrayBufferDetachKey]] is set, so that only the host
// detaches it. len(b) must not exceed the largest length of a buffer.
func (r *RealmPart) NewHostArrayBufferObject(proto *Object, b []byte) *Object {
	// The capacity is cut, so that no operation reaches the bytes of the host beyond len(b).
	o := RealmNewArrayBufferFromBytes(r, proto, b[:len(b):len(b)], -1)
	ObjectExtState(o).(*ArrayBuffer).hasDetachKey = true
	return o
}

// Detach implements the steps of DetachArrayBuffer that follow its checks: b has no data block
// afterwards. b must be neither shared nor immutable. Detaching a detached b does nothing.
func (b *ArrayBuffer) Detach() {
	b.data = nil
	b.backingCap = 0
	b.state = bufferDetached
	b.slowLength = detachedLength
}
