// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap_test

import (
	"bytes"
	"math"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func FuzzArrayElementTransitions(f *testing.F) {
	// Seeds exercising int32 -> float64 -> boxed -> sparse transitions and removals.
	f.Add([]byte{0, 0, 0, 1, 1, 1, 2, 2, 0, 3, 2, 2, 4, 200, 3, 5, 0, 0, 6, 0, 0})
	f.Add([]byte{16, 1, 0, 0, 1, 1, 1, 1, 2, 2, 1, 3, 3, 2, 4, 0, 5, 0, 0})

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) < 4 || len(data) > 1024 {
			return
		}
		r := heap.NewTestArrayRealm()
		b := heap.RealmNewArrayBuilder(r, int(data[0])%32)
		var model []heap.Value
		present := map[uint32]heap.Value{}

		makeVal := func(kind byte, arg byte) heap.Value {
			switch kind % 7 {
			case 0:
				return heap.Number(float64(int8(arg)))
			case 1:
				return heap.Number(float64(arg) + 0.5)
			case 2:
				return heap.Number(math.Copysign(0, -1))
			case 3:
				return heap.Number(math.NaN())
			case 4:
				return heap.Bool(arg&1 != 0)
			case 5:
				return r.NewString(wtf8.String("s"))
			default:
				return heap.Undefined
			}
		}

		// Initial builder phase.
		initCount := int(data[1]) % 40
		pos := 2
		for i := range initCount {
			if pos+2 > len(data) {
				break
			}
			v := makeVal(data[pos], data[pos+1])
			pos += 2
			b.Append(v)
			model = append(model, v)
			present[uint32(i)] = v
		}
		length := uint32(len(model))
		a := b.Array(length)

		// Mutation phase: SetElement, PushElement, RemoveLastElement, RemoveFirstElement.
		for pos+3 <= len(data) {
			op := data[pos]
			arg1 := data[pos+1]
			arg2 := data[pos+2]
			pos += 3

			switch op % 4 {
			case 0: // SetElement (including sparse indices up to 511)
				idx := uint32(arg1)
				if op&4 != 0 {
					idx += 256
				}
				v := makeVal(op>>3, arg2)
				if a.SetElement(int64(idx), v) {
					present[idx] = v
					if idx >= length {
						length = idx + 1
					}
				}
			case 1: // PushElement
				if length < 1024 {
					v := makeVal(arg1, arg2)
					if heap.ObjectPushElement(a, v) {
						present[length] = v
						length++
					}
				}
			case 2: // RemoveLastElement
				if length > 0 && heap.ObjectElemCount(a) > 0 && int(length) == heap.ObjectElemCount(a) {
					got, had := a.RemoveLastElement()
					lastIdx := length - 1
					want, wantHad := present[lastIdx]
					delete(present, lastIdx)
					length--
					if had != wantHad {
						t.Fatalf("RemoveLastElement had = %v, want %v", had, wantHad)
					}
					if had && !heap.SameValue(nil, got, want) {
						t.Fatalf("RemoveLastElement got %v, want %v", got, want)
					}
				}
			case 3: // RemoveFirstElement
				if length > 0 && heap.ObjectElemCount(a) > 0 && int(length) == heap.ObjectElemCount(a) {
					got, had := a.RemoveFirstElement()
					want, wantHad := present[0]
					next := make(map[uint32]heap.Value, len(present))
					for k, v := range present {
						if k > 0 {
							next[k-1] = v
						}
					}
					present = next
					length--
					if had != wantHad {
						t.Fatalf("RemoveFirstElement had = %v, want %v", had, wantHad)
					}
					if had && !heap.SameValue(nil, got, want) {
						t.Fatalf("RemoveFirstElement got %v, want %v", got, want)
					}
				}
			}
		}

		// Verify all elements in [0, length).
		for i := range length {
			got, ok := heap.ObjectElementAt(a, i)
			want, wantOK := present[i]
			if ok != wantOK {
				t.Fatalf("ElementAt(%d) ok = %v, want %v", i, ok, wantOK)
			}
			if ok && !heap.SameValue(nil, got, want) {
				t.Fatalf("ElementAt(%d) = %v, want %v", i, got, want)
			}
		}
	})
}

func FuzzArrayBufferResizeAndCopy(f *testing.F) {
	f.Add([]byte{16, 64, 0, 32, 1, 4, 8, 12, 0, 8, 2, 2, 0, 6})
	f.Add([]byte{0, 128, 0, 100, 1, 0, 50, 40, 0, 10, 0, 90})

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) < 4 || len(data) > 512 {
			return
		}
		initLen := int(data[0]) % 128
		maxLen := min(initLen+int(data[1])*32, 8192)

		r := heap.NewTestArrayRealm()
		abObj := heap.RealmNewArrayBufferFromBytes(r, nil, make([]byte, initLen), maxLen)
		ab := heap.ArrayBufferData(heap.ObjectValue(abObj))
		otherObj := heap.RealmNewArrayBufferFromBytes(r, nil, make([]byte, initLen), maxLen)
		other := heap.ArrayBufferData(heap.ObjectValue(otherObj))

		ref := make([]byte, initLen)
		otherRef := make([]byte, initLen)
		for i := range ref {
			ref[i] = byte(i*31 + 7)
			otherRef[i] = byte(i*17 + 3)
		}
		copy(ab.Bytes(), ref)
		copy(other.Bytes(), otherRef)

		var p heap.Poller
		pos := 2
		for pos+4 <= len(data) {
			op := data[pos]
			a := int(data[pos+1])
			b := int(data[pos+2])
			c := int(data[pos+3])
			pos += 4

			switch op % 3 {
			case 0: // ResizeBuffer
				newLen := (a*32 + b) % (maxLen + 1)
				p.ResizeBuffer(ab, newLen)
				next := make([]byte, newLen)
				copy(next, ref)
				ref = next
			case 1: // CopyBufferBytes within ab (potentially overlapping)
				if len(ref) == 0 {
					continue
				}
				dstOff := a % len(ref)
				srcOff := b % len(ref)
				maxN := min(len(ref)-dstOff, len(ref)-srcOff)
				n := c % (maxN + 1)
				p.CopyBufferBytes(ab, dstOff, ab, srcOff, n)
				copy(ref[dstOff:dstOff+n], ref[srcOff:srcOff+n])
			case 2: // CopyBufferBytes from other to ab
				if len(ref) == 0 || len(otherRef) == 0 {
					continue
				}
				dstOff := a % len(ref)
				srcOff := b % len(otherRef)
				maxN := min(len(ref)-dstOff, len(otherRef)-srcOff)
				n := c % (maxN + 1)
				p.CopyBufferBytes(ab, dstOff, other, srcOff, n)
				copy(ref[dstOff:dstOff+n], otherRef[srcOff:srcOff+n])
			}

			if !bytes.Equal(ab.Bytes(), ref) {
				t.Fatalf("buffer mismatch after op %d: len(got)=%d len(want)=%d", op%3, len(ab.Bytes()), len(ref))
			}
		}
	})
}
