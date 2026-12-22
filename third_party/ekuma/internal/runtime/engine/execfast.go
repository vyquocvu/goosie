// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"math"
	"math/bits"
	"slices"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/element"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/shortstrings"
)

// execFast returns the function, PC and registers of the next unexecuted instruction.
//
//go:noinline
func (ag *agent) execFast(stop int, fp *heap.FuncProto, pc int, regs []heap.Value) (*heap.FuncProto, int, []heap.Value) {
outer:
	for {
		code := fp.Code()
		for {
			if validateExec {
				ag.checkStep(fp, pc, slices.Clip(regs))
			}
			i := &code[pc]
			pc++
			switch i.Op {
			case bytecode.OpLoadK:
				regs[i.A] = fp.Consts()[i.B]
				continue
			case bytecode.OpLoadInt:
				heap.SetNumber(&regs[i.A], float64(i.B))
				continue
			case bytecode.OpLoadUndef:
				regs[i.A] = heap.Value{}
				continue
			case bytecode.OpLoadNull:
				regs[i.A] = heap.Null
				continue
			case bytecode.OpLoadTrue:
				regs[i.A] = heap.True
				continue
			case bytecode.OpLoadFalse:
				regs[i.A] = heap.False
				continue
			case bytecode.OpLoadTDZ:
				regs[i.A] = tdz
				continue
			case bytecode.OpMove:
				regs[i.A] = regs[i.B]
				continue
			case bytecode.OpSeal:
				if o := heap.ValueRawObject(regs[i.A]); o != nil && (heap.ObjectKind(o) == heap.KindString || heap.ObjectKind(o) == heap.KindBigInt) && heap.ObjectIsExclusive(o) {
					heap.ObjectShare(o)
				}
				continue
			case bytecode.OpRequireCoercible:
				if !regs[i.A].IsNullish() {
					continue
				}
			case bytecode.OpToPropertyKey:
				v := regs[i.B]
				if !v.IsUndefined() && (heap.ObjectKind(heap.ValueRawObject(v)) == heap.KindString || heap.ObjectKind(heap.ValueRawObject(v)) == heap.KindSymbol) || v.IsNumber() && i.C >= 0 && float64(uint32(v.Number())) == v.Number() {
					regs[i.A] = v
					continue
				}
			case bytecode.OpGetGlobal, bytecode.OpGetGlobalOrUndef:
				c := &fp.Globals()[i.C]
				if h := c.Holder(); h != nil && heap.ObjectShape(h) == c.Shape() {
					if validateExec {
						ag.active.checkGlobalHit(fp, pc-1, fp.Keys()[i.B], c, false)
					}
					regs[i.A] = *c.Ref()
					if i.FuseNext() {
						goto addLoaded
					}
					continue
				}
			case bytecode.OpSetGlobal, bytecode.OpPutGlobal:
				// Only setGlobal fills the cache of an assignment. A cached binding also resolves
				// the reference of OpPutGlobal.
				c := &fp.Globals()[i.C]
				if h := c.Holder(); h != nil && heap.ObjectShape(h) == c.Shape() {
					if validateExec {
						ag.active.checkGlobalHit(fp, pc-1, fp.Keys()[i.B], c, true)
					}
					*c.Ref() = regs[i.A]
					continue
				}
			case bytecode.OpGetUpval:
				regs[i.A] = heap.ObjectFn(ag.frames[len(ag.frames)-1].cl).Upvals()[i.B].Get()
				continue
			case bytecode.OpSetUpval:
				heap.ObjectFn(ag.frames[len(ag.frames)-1].cl).Upvals()[i.B].Set(regs[i.A])
				continue
			case bytecode.OpIncUpval:
				if p := heap.ObjectFn(ag.frames[len(ag.frames)-1].cl).Upvals()[i.A].Ref(); p.IsNumber() {
					heap.ValueUpdateNumber(p, p.Number()+1)
					if i.FuseNext() {
						goto loopStep
					}
					continue
				}
			case bytecode.OpDecUpval:
				if p := heap.ObjectFn(ag.frames[len(ag.frames)-1].cl).Upvals()[i.A].Ref(); p.IsNumber() {
					heap.ValueUpdateNumber(p, p.Number()-1)
					if i.FuseNext() {
						goto loopStep
					}
					continue
				}
			case bytecode.OpCopyPropToGlobal:
				g := &fp.Globals()[code[i.C-1].C]
				if h := g.Holder(); h == nil || heap.ObjectShape(h) != g.Shape() {
					break
				}
				if validateExec {
					ag.active.checkGlobalHit(fp, int(i.C-1), fp.Keys()[code[i.C-1].B], g, true)
				}
				regs[i.A] = heap.Value{}
				c := &fp.Caches()[code[pc].C]
				o := heap.ValueRawObject(regs[i.B])
				if o == nil || c.Shape() != heap.ObjectShape(o) {
					continue
				}
				if c.Kind() == heap.CacheOwnGetter || c.Kind() == heap.CacheGetter {
					// The binding is resolved. Dispatch the read with its own call site.
					pc++
					break
				}
				var v heap.Value
				switch c.Kind() {
				case heap.CacheOwn:
					v = heap.ObjectRaw(o).Slot(int(c.Slot()))
				case heap.CacheProto:
					if c.Epoch() != heap.SpaceProtoEpoch(&ag.space) {
						continue
					}
					v = *c.Ref()
				default:
					continue
				}
				if validateExec {
					ag.active.checkEntryRead(fp, pc, regs[i.B], o, fp.Keys()[code[pc].C], c.First())
				}
				regs[i.A+1] = v
				*g.Ref() = v
				pc = int(i.C)
				continue
			case bytecode.OpResolveGlobal:
				c := &fp.Globals()[i.C]
				if h := c.Holder(); h == nil || heap.ObjectShape(h) != c.Shape() {
					break
				}
				if validateExec {
					ag.active.checkGlobalExists(fp, pc-1, fp.Keys()[i.B], c)
				}
				regs[i.A] = heap.Value{}
				// A named read may supply the value of the assignment.
				if n := &code[pc]; n.Op == bytecode.OpGetProp {
					c := &fp.Caches()[n.C]
					if o := heap.ValueRawObject(regs[n.B]); o != nil && c.Kind() == heap.CacheOwn && c.Shape() == heap.ObjectShape(o) {
						if validateExec {
							ag.active.checkEntryRead(fp, pc, regs[n.B], o, fp.Keys()[n.C], c.First())
						}
						regs[n.A] = heap.ObjectRaw(o).Slot(int(c.Slot()))
						pc++
					}
				}
				continue
			case bytecode.OpGetProp:
				// The destination, cache, and fusion flag are read first, so that the instruction
				// need not stay in registers across the tests of the cache.
				if a, c, fuse, o := i.A, &fp.Caches()[i.C], i.FuseNext(), heap.ValueRawObject(regs[i.B]); o != nil {
				getProp:
					{
						e := c.First()
						if heap.ObjectShape(o) != e.Shape() {
							e = c.Second()
							if heap.ObjectShape(o) != e.Shape() {
								goto getPropPoly
							}
						}
					getPropHit:
						if e.Kind() != heap.CacheOwn {
							if e.Kind() != heap.CacheProto || e.Epoch() != heap.SpaceProtoEpoch(&ag.space) {
								goto getPropMiss
							}
							if validateExec {
								cur := &code[pc-1]
								ag.active.checkEntryRead(fp, pc-1, regs[cur.B], o, fp.Keys()[cur.C], e)
							}
							regs[a] = *e.Ref()
							if fuse {
								goto addLoaded
							}
							continue
						}
						if validateExec {
							cur := &code[pc-1]
							ag.active.checkEntryRead(fp, pc-1, regs[cur.B], o, fp.Keys()[cur.C], e)
						}
						regs[a] = heap.ObjectRaw(o).Slot(int(e.Slot()))
						if fuse {
							goto addLoaded
						}
						continue
					getPropPoly:
						if p := c.Overflow(); p != nil {
							if e = p.Entry(heap.ObjectShape(o)); e != nil {
								goto getPropHit
							}
						}
						goto getPropMiss
					}
				getPropMiss:
					// A number reads through the caches as Number.prototype, whose shape they hold.
					if heap.ObjectIsNumber(o) {
						o = heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicNumberPrototype)
						goto getProp
					}
				}
			case bytecode.OpGetPropChain:
				if a, c, o := i.A, &fp.Caches()[i.C], heap.ValueRawObject(regs[i.B]); o != nil {
				getPropChain:
					{
						var w heap.Value
						e := c.First()
						if heap.ObjectShape(o) != e.Shape() {
							e = c.Second()
							if heap.ObjectShape(o) != e.Shape() {
								goto getPropChainPoly
							}
						}
					getPropChainHit:
						if e.Kind() != heap.CacheOwn {
							if e.Kind() != heap.CacheProto || e.Epoch() != heap.SpaceProtoEpoch(&ag.space) {
								goto getPropChainMiss
							}
							w = *e.Ref()
						} else {
							w = heap.ObjectRaw(o).Slot(int(e.Slot()))
						}
						if validateExec {
							cur := &code[pc-1]
							ag.active.checkEntryRead(fp, pc-1, regs[cur.B], o, fp.Keys()[cur.C], e)
						}
						regs[a] = w
						// Consume the next named read of w if its cache supplies a data property.
						// The next instruction reads a number on its own.
						if o := heap.ValueRawObject(w); o != nil {
							n := &code[pc]
							c := &fp.Caches()[n.C]
							e := c.First()
							if heap.ObjectShape(o) != e.Shape() {
								e = c.Second()
								if heap.ObjectShape(o) != e.Shape() {
									continue
								}
							}
							if e.Kind() != heap.CacheOwn {
								if e.Kind() != heap.CacheProto || e.Epoch() != heap.SpaceProtoEpoch(&ag.space) {
									continue
								}
								if validateExec {
									ag.active.checkEntryRead(fp, pc, w, o, fp.Keys()[n.C], e)
								}
								regs[n.A] = *e.Ref()
							} else {
								if validateExec {
									ag.active.checkEntryRead(fp, pc, w, o, fp.Keys()[n.C], e)
								}
								regs[n.A] = heap.ObjectRaw(o).Slot(int(e.Slot()))
							}
							pc++
						}
						continue
					getPropChainPoly:
						if p := c.Overflow(); p != nil {
							if e = p.Entry(heap.ObjectShape(o)); e != nil {
								goto getPropChainHit
							}
						}
					}
				getPropChainMiss:
					if heap.ObjectIsNumber(o) {
						o = heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicNumberPrototype)
						goto getPropChain
					}
				}
			case bytecode.OpSetProp:
				if keyIdx, rhsReg, o := i.B, i.C, heap.ValueRawObject(regs[i.A]); o != nil {
					c := &fp.Caches()[keyIdx]
					e := c.First()
					if heap.ObjectShape(o) != e.Shape() {
						e = c.Second()
						if heap.ObjectShape(o) != e.Shape() {
							p := c.Overflow()
							if p != nil {
								e = p.Entry(heap.ObjectShape(o))
							}
							if p == nil || e == nil {
								if heap.ObjectKind(o) == heap.KindArray && heap.ObjectAllowsDirectElementChanges(o) && fp.Keys()[keyIdx] == ag.Key(heap.KeyLength) {
									if v := regs[rhsReg]; v.IsNumber() {
										if n := uint32(v.Number()); float64(n) == v.Number() && n <= heap.ObjectLength(o) {
											if heap.ObjectRaw(o).IsPacked() {
												count := heap.ObjectRaw(o).NumCount()
												if uint(n) >= uint(count) {
													heap.ObjectRaw(o).SetLength(n)
													continue
												}
												if heap.ObjectRaw(o).Ext() == nil && !heap.ObjectRaw(o).ElemsShared() && count-int(n) < poll.Interval &&
													!heap.ElemsStorageOversized(int(n), heap.ObjectRaw(o).NumRoom()) {
													if heap.ObjectRaw(o).IsPackedInts() {
														heap.ObjectRaw(o).ExtendInts(int(n))
													} else {
														heap.ObjectRaw(o).ExtendNums(int(n))
													}
													heap.ObjectRaw(o).SetLength(n)
													continue
												}
											} else if room := heap.ObjectRaw(o).BoxedElemRoom(); room != 0 {
												count := heap.ObjectRaw(o).BoxedElemCount()
												if uint(n) >= uint(count) {
													heap.ObjectRaw(o).SetLength(n)
													continue
												}
												if count-int(n) < poll.Interval && heap.ObjectRaw(o).Ext() == nil && !heap.ObjectRaw(o).ElemsShared() &&
													!heap.ElemsStorageOversized(int(n), room) {
													for j := int(n); j < count; j++ {
														if e := heap.ObjectRaw(o).Elem(j); !e.IsNumber() && !e.IsHole() {
															heap.ObjectRaw(o).SetElem(j, heap.Value{})
														}
													}
													heap.ObjectRaw(o).ExtendElems(int(n))
													heap.ObjectRaw(o).SetLength(n)
													continue
												}
											}
										}
									}
								}
								break
							}
						}
					}
					if e.Kind() == heap.CacheOwn {
						if validateExec {
							ag.active.checkStoreHit(fp, pc-1, regs[code[pc-1].A], fp.Keys()[keyIdx], o, e.Slot())
						}
						heap.ObjectRaw(o).SetSlot(int(e.Slot()), regs[rhsReg])
						continue
					}
					if e.Kind() == heap.CacheAdd && heap.ObjectHasProperties(o) && heap.ObjectKind(o) != heap.KindArray && e.Epoch() == heap.SpaceProtoEpoch(&ag.space) && !heap.ObjectIsProto(o) {
						if n := heap.ObjectRaw(o).SlotCount(); n < heap.ObjectRaw(o).SlotRoom() {
							if validateExec {
								ag.active.checkAddHit(fp, pc-1, o, fp.Keys()[keyIdx], e.Next())
							}
							heap.ObjectRaw(o).SetShape(e.Next())
							heap.ObjectRaw(o).ExtendSlots(n + 1)
							heap.ObjectRaw(o).SetSlot(n, regs[rhsReg])
							continue
						}
					}
				}
			case bytecode.OpGetArgsLength:
				// The argument count, while the arguments object is not materialized. Once it is,
				// the length of the object, as in OpGetLength.
				if a, fuse := &regs[i.A], i.FuseNext(); regs[i.B].IsUndefined() {
					heap.SetNumber(a, float64(ag.frames[len(ag.frames)-1].argc))
					if fuse {
						goto addLoaded
					}
					continue
				}
				fallthrough
			case bytecode.OpGetLength:
				// Delay loading &fp.Caches()[i.C] until the receiver is neither a dense array nor an
				// ASCII string, avoiding cache bounds checks and cache-line loads on the common cases.
				a, b, cIdx, fuse := i.A, i.B, i.C, i.FuseNext()
				if o := heap.ValueRawObject(regs[b]); o != nil {
					if heap.ObjectKind(o) == heap.KindArray {
						if validateExec {
							ag.active.checkLengthHit(fp, pc-1, regs[b], float64(heap.ObjectLength(o)))
						}
						heap.SetNumber(&regs[a], float64(heap.ObjectLength(o)))
						if fuse {
							goto addLoaded
						}
						continue
					}
					if heap.ObjectKind(o) == heap.KindString {
						// The packed payload of a short string can establish ASCII without consulting
						// the sentinel's flags, which do not describe any particular string.
						length := len(heap.ObjectRawString(o))
						if heap.ObjectIsKnownASCII(o) ||
							length <= shortstrings.MaxBytes && shortstrings.IsASCII(heap.ValueShortStringBits(regs[b])) {
							if validateExec {
								ag.active.checkLengthHit(fp, pc-1, regs[b], float64(length))
							}
							heap.SetNumber(&regs[a], float64(length))
							if fuse {
								goto addLoaded
							}
							continue
						}
					}
					c := &fp.Caches()[cIdx]
					// The length of a fixed-length typed array in the bounds of its buffer, when the
					// cache says that the length is the original getter, as in getNamed. The data of a
					// shared or detached buffer is empty, so only an empty view of one passes the
					// bounds check.
					if t, ok := heap.ObjectRaw(o).Ext().(*heap.TypedArray); ok && !t.IsLengthTracking() && t.ByteOffset()+heap.TypedArrayFixedLength(t)*t.ElementType().Size() <= len(t.ArrayBuffer().Bytes()) {
						if heap.ObjectShape(o) == c.Shape() && c.Kind() == heap.CacheGetter && c.Epoch() == heap.SpaceProtoEpoch(&ag.space) && c.Holder() == heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicTypedArrayPrototypeLengthGetter) {
							if validateExec {
								ag.active.checkTypedArrayLengthHit(fp, pc-1, regs[b], float64(heap.TypedArrayFixedLength(t)))
							}
							heap.SetNumber(&regs[a], float64(heap.TypedArrayFixedLength(t)))
							if fuse {
								goto addLoaded
							}
							continue
						}
					}
					// A length data property that the cache locates, as in OpGetProp.
					e := c.First()
					if heap.ObjectShape(o) != e.Shape() {
						e = c.Second()
					}
					if heap.ObjectShape(o) == e.Shape() {
						if e.Kind() == heap.CacheOwn {
							if validateExec {
								ag.active.checkEntryRead(fp, pc-1, regs[b], o, ag.Key(heap.KeyLength), e)
							}
							regs[a] = heap.ObjectRaw(o).Slot(int(e.Slot()))
							if fuse {
								goto addLoaded
							}
							continue
						}
						if e.Kind() == heap.CacheProto && e.Epoch() == heap.SpaceProtoEpoch(&ag.space) {
							if validateExec {
								ag.active.checkEntryRead(fp, pc-1, regs[b], o, ag.Key(heap.KeyLength), e)
							}
							regs[a] = *e.Ref()
							if fuse {
								goto addLoaded
							}
							continue
						}
					}
				}
			case bytecode.OpGetIndex:
				a, fuse, fuse3, v, k := i.A, i.FuseNext(), i.FuseCompound(), regs[i.B], regs[i.C]
				if o := heap.ValueRawObject(v); o != nil && k.IsNumber() {
					j := int(k.Number())
					if float64(j) != k.Number() {
						break
					}
					if heap.ObjectRaw(o).IsPacked() {
						if heap.ObjectRaw(o).IsPackedNums() {
							if uint(j) < uint(heap.ObjectRaw(o).NumCount()) {
								if !fuse3 || heap.ObjectRaw(o).ElemsShared() {
									val := heap.ObjectRaw(o).Num(j)
									if fuse && !fuse3 {
										n := &code[pc]
										if n.Op == bytecode.OpAdd {
											other := n.B
											if other == a {
												other = n.C
											}
											if other != a {
												if y := regs[other]; y.IsNumber() {
													heap.SetNumber(&regs[a], val)
													if validateExec {
														ag.checkStep(fp, pc, slices.Clip(regs))
													}
													heap.ValueUpdateNumber(&regs[n.A], y.Number()+val)
													pc++
													continue
												}
											}
										} else if numconv.InInt64Range(val) {
											if n.A != a {
												heap.SetNumber(&regs[a], val)
											}
											iv := int32(int64(val))
											if n.Op == bytecode.OpBitAndK {
												heap.SetNumber(&regs[n.A], float64(iv&n.C))
											} else {
												heap.SetNumber(&regs[n.A], float64(iv>>(uint32(n.C)&31)))
											}
											pc++
											continue
										}
									}
									heap.SetNumber(&regs[a], val)
									continue
								}
								n := &code[pc]
								x := heap.ObjectRaw(o).Num(j)
								var dy float64
								if n.Op == bytecode.OpAdd {
									y := regs[n.C]
									if !y.IsNumber() {
										heap.SetNumber(&regs[a], x)
										continue
									}
									dy = y.Number()
								} else if n.Op == bytecode.OpSub {
									y := regs[n.C]
									if !y.IsNumber() {
										heap.SetNumber(&regs[a], x)
										continue
									}
									dy = -y.Number()
								} else if n.Op == bytecode.OpAddK {
									dy = fp.Consts()[n.C].Number()
								} else if n.Op == bytecode.OpSubK {
									dy = -fp.Consts()[n.C].Number()
								} else if n.Op == bytecode.OpInc {
									dy = 1
								} else {
									dy = -1
								}
								res := x + dy
								if n.A != a {
									heap.SetNumber(&regs[a], x)
								}
								heap.SetNumber(&regs[n.A], res)
								heap.ObjectRaw(o).SetNum(j, res)
								pc += 2
								continue
							}
						} else if uint(j) < uint(heap.ObjectRaw(o).NumCount()) {
							iv := heap.ObjectRaw(o).Int(j)
							if !fuse3 && fuse {
								n := &code[pc]
								switch n.Op {
								case bytecode.OpBitAndK:
									if n.A != a {
										heap.SetNumber(&regs[a], float64(iv))
									}
									heap.SetNumber(&regs[n.A], float64(iv&n.C))
									pc++
									continue
								case bytecode.OpShrK:
									if n.A != a {
										heap.SetNumber(&regs[a], float64(iv))
									}
									heap.SetNumber(&regs[n.A], float64(iv>>(uint32(n.C)&31)))
									pc++
									continue
								}
								heap.SetNumber(&regs[a], float64(iv))
								goto addLoaded
							}
							heap.SetNumber(&regs[a], float64(iv))
							continue
						}
						break
					}
					if uint(j) < uint(heap.ObjectRaw(o).BoxedElemCount()) {
						if e := heap.ObjectRaw(o).Elem(j); !e.IsHole() {
							if !fuse {
								regs[a] = e
								continue
							}
							if n := &code[pc]; n.Op != bytecode.OpAdd && e.IsNumber() && numconv.InInt64Range(e.Number()) {
								if n.A != a {
									heap.SetNumber(&regs[a], e.Number())
								}
								iv := int32(int64(e.Number()))
								if n.Op == bytecode.OpBitAndK {
									heap.SetNumber(&regs[n.A], float64(iv&n.C))
								} else {
									heap.SetNumber(&regs[n.A], float64(iv>>(uint32(n.C)&31)))
								}
								pc++
								continue
							}
							regs[a] = e
							goto addLoadedIfAdd
						}
					}
					// A unit of a string known to be ASCII, as in asciiUnitAt. An index in its range is an
					// own property that nothing shadows.
					if heap.ObjectKind(o) == heap.KindString && heap.ObjectIsKnownASCII(o) {
						if uint(j) < uint(len(heap.ObjectRawString(o))) {
							regs[a] = heap.Character(heap.ObjectRawString(o)[j])
							continue
						}
					}
					// The elements of a typed array of numbers other than Float16 whose bytes are all in
					// the data of its buffer, as in TypedArrayGet. The checks and the destination come
					// before the data is loaded: a path to the switch below, or a use of i, that needs
					// a register the load took makes the compiler store loop values at the head of the
					// loop on amd64. The functions of encoding/binary do not inline into exec, so the
					// bytes are combined here.
					if t, ok := heap.ObjectRaw(o).Ext().(*heap.TypedArray); ok && t.ElementType() < element.BigInt64 && t.ElementType() != element.Float16 {
						if !t.IsLengthTracking() && uint(j) < uint(heap.TypedArrayFixedLength(t)) {
							if r, s := &regs[a], t.ElementType().Size(); t.ByteOffset()+heap.TypedArrayFixedLength(t)*s <= len(t.ArrayBuffer().Bytes()) {
								b := t.ArrayBuffer().Bytes()[t.ByteOffset()+j*s:]
								var x float64
								if t.ElementType() == element.Int32 {
									_ = b[3]
									x = float64(int32(uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24))
								} else {
									switch t.ElementType() {
									case element.Float64:
										_ = b[7]
										x = math.Float64frombits(uint64(b[0]) | uint64(b[1])<<8 | uint64(b[2])<<16 | uint64(b[3])<<24 |
											uint64(b[4])<<32 | uint64(b[5])<<40 | uint64(b[6])<<48 | uint64(b[7])<<56)
									case element.Uint32:
										_ = b[3]
										x = float64(uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24)
									case element.Int8:
										x = float64(int8(b[0]))
									case element.Uint8, element.Uint8Clamped:
										x = float64(b[0])
									case element.Int16:
										_ = b[1]
										x = float64(int16(uint16(b[0]) | uint16(b[1])<<8))
									case element.Uint16:
										_ = b[1]
										x = float64(uint16(b[0]) | uint16(b[1])<<8)
									default:
										_ = b[3]
										x = float64(math.Float32frombits(uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24))
									}
								}
								heap.SetNumber(r, x)
								if fuse {
									goto addLoadedIfAdd
								}
								continue
							}
						}
					}
				}
			case bytecode.OpGetIndexInt:
				a, j, fuse, fuse3 := i.A, int(i.C), i.FuseNext(), i.FuseCompound()
				if o := heap.ValueRawObject(regs[i.B]); o != nil {
					if heap.ObjectRaw(o).IsPacked() {
						if heap.ObjectRaw(o).IsPackedNums() {
							if uint(j) < uint(heap.ObjectRaw(o).NumCount()) {
								if !fuse3 || heap.ObjectRaw(o).ElemsShared() {
									heap.SetNumber(&regs[a], heap.ObjectRaw(o).Num(j))
									if fuse && !fuse3 {
										goto addLoaded
									}
									continue
								}
								n := &code[pc]
								x := heap.ObjectRaw(o).Num(j)
								var dy float64
								if n.Op == bytecode.OpAdd {
									y := regs[n.C]
									if !y.IsNumber() {
										heap.SetNumber(&regs[a], x)
										continue
									}
									dy = y.Number()
								} else if n.Op == bytecode.OpSub {
									y := regs[n.C]
									if !y.IsNumber() {
										heap.SetNumber(&regs[a], x)
										continue
									}
									dy = -y.Number()
								} else if n.Op == bytecode.OpAddK {
									dy = fp.Consts()[n.C].Number()
								} else if n.Op == bytecode.OpSubK {
									dy = -fp.Consts()[n.C].Number()
								} else if n.Op == bytecode.OpInc {
									dy = 1
								} else {
									dy = -1
								}
								res := x + dy
								if n.A != a {
									heap.SetNumber(&regs[a], x)
								}
								heap.SetNumber(&regs[n.A], res)
								heap.ObjectRaw(o).SetNum(j, res)
								pc += 2
								continue
							}
						} else if uint(j) < uint(heap.ObjectRaw(o).NumCount()) {
							heap.SetNumber(&regs[a], float64(heap.ObjectRaw(o).Int(j)))
							if !fuse3 && fuse {
								goto addLoaded
							}
							continue
						}
						break
					}
					if uint(j) < uint(heap.ObjectRaw(o).BoxedElemCount()) {
						if e := heap.ObjectRaw(o).Elem(j); !e.IsHole() {
							if !fuse3 {
								regs[a] = e
								if fuse && e.IsNumber() {
									// The add writes its other operand. Read it after the load in case the registers alias.
									if acc := &regs[code[pc].A]; acc.IsNumber() {
										if validateExec {
											ag.checkStep(fp, pc, slices.Clip(regs))
										}
										heap.ValueUpdateNumber(acc, acc.Number()+e.Number())
										pc++
									}
								}
								continue
							}
							if e.IsNumber() && !heap.ObjectRaw(o).ElemsShared() {
								n := &code[pc]
								if n.Op == bytecode.OpAdd || n.Op == bytecode.OpSub {
									if y := regs[n.C]; y.IsNumber() {
										res := e.Number() + y.Number()
										if n.Op == bytecode.OpSub {
											res = e.Number() - y.Number()
										}
										if n.A != a {
											heap.SetNumber(&regs[a], e.Number())
										}
										heap.SetNumber(&regs[n.A], res)
										heap.ValueUpdateNumber(heap.ObjectRaw(o).ElemRef(j), res)
										pc += 2
										continue
									}
								} else {
									var dy float64
									if n.Op == bytecode.OpAddK {
										dy = fp.Consts()[n.C].Number()
									} else if n.Op == bytecode.OpSubK {
										dy = -fp.Consts()[n.C].Number()
									} else if n.Op == bytecode.OpInc {
										dy = 1
									} else {
										dy = -1
									}
									res := e.Number() + dy
									if n.A != a {
										heap.SetNumber(&regs[a], e.Number())
									}
									heap.SetNumber(&regs[n.A], res)
									heap.ValueUpdateNumber(heap.ObjectRaw(o).ElemRef(j), res)
									pc += 2
									continue
								}
							}
							regs[a] = e
							continue
						}
					}
					// The same as OpGetIndex for typed arrays of numbers other than Float16.
					if t, ok := heap.ObjectRaw(o).Ext().(*heap.TypedArray); ok && t.ElementType() < element.BigInt64 && t.ElementType() != element.Float16 && !t.IsLengthTracking() && uint(j) < uint(heap.TypedArrayFixedLength(t)) {
						if r, s := &regs[a], t.ElementType().Size(); t.ByteOffset()+heap.TypedArrayFixedLength(t)*s <= len(t.ArrayBuffer().Bytes()) {
							b := t.ArrayBuffer().Bytes()[t.ByteOffset()+j*s:]
							var x float64
							if t.ElementType() == element.Int32 {
								_ = b[3]
								x = float64(int32(uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24))
							} else if t.ElementType() == element.Float64 {
								_ = b[7]
								x = math.Float64frombits(uint64(b[0]) | uint64(b[1])<<8 | uint64(b[2])<<16 | uint64(b[3])<<24 |
									uint64(b[4])<<32 | uint64(b[5])<<40 | uint64(b[6])<<48 | uint64(b[7])<<56)
							} else if t.ElementType() == element.Uint32 {
								_ = b[3]
								x = float64(uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24)
							} else {
								switch t.ElementType() {
								case element.Int8:
									x = float64(int8(b[0]))
								case element.Uint8, element.Uint8Clamped:
									x = float64(b[0])
								case element.Int16:
									_ = b[1]
									x = float64(int16(uint16(b[0]) | uint16(b[1])<<8))
								case element.Uint16:
									_ = b[1]
									x = float64(uint16(b[0]) | uint16(b[1])<<8)
								default:
									_ = b[3]
									x = float64(math.Float32frombits(uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24))
								}
							}
							heap.SetNumber(r, x)
							if fuse {
								goto addLoaded
							}
							continue
						}
					}
					// The same as OpGetIndex for a string.
					if heap.ObjectKind(o) == heap.KindString && heap.ObjectIsKnownASCII(o) && uint(j) < uint(len(heap.ObjectRawString(o))) {
						regs[a] = heap.Character(heap.ObjectRawString(o)[j])
						continue
					}
				}
			case bytecode.OpSetIndex:
				// OpSetIndexInt's case below has these fast paths for the key in the instruction, and
				// its Int32Array, Uint32Array and Float64Array stores also do a fused store of the next
				// instruction; a change to a shared one belongs in both.
				v, k, rhsReg := regs[i.A], regs[i.B], i.C
				if o := heap.ValueRawObject(v); o != nil && k.IsNumber() {
					j := int(k.Number())
					if float64(j) != k.Number() {
						break
					}
					if heap.ObjectRaw(o).IsPacked() {
						if heap.ObjectRaw(o).HasWritableNums() {
							n := heap.ObjectRaw(o).NumCount()
							if uint(j) < uint(n) {
								if x := regs[rhsReg]; x.IsNumber() {
									heap.ObjectRaw(o).SetNum(j, x.Number())
									continue
								}
								break
							} else if j == n && j < heap.ObjectRaw(o).NumRoom() && heap.ObjectAllowsDirectElementChanges(o) && !heap.SpaceProtoElemsDirty(&ag.space) && uint(j) <= heap.MaxArrayIndex {
								if x := regs[rhsReg]; x.IsNumber() {
									switch {
									case heap.ObjectKind(o) == heap.KindArray && uint32(j) == heap.ObjectLength(o) && heap.ObjectShape(o) == heap.RealmArrayShape(&ag.active.realm.realmPart):
										if validateExec {
											ag.active.checkAppend(o)
										}
										heap.ObjectRaw(o).ExtendNums(j + 1)
										heap.ObjectRaw(o).SetNum(j, x.Number())
										heap.ObjectRaw(o).SetLength(uint32(j + 1))
										continue
									case heap.ObjectKind(o) == heap.KindObject && heap.ObjectClass(o) == heap.ClassObject &&
										heap.ObjectShape(o).Proto() == heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicObjectPrototype):
										if validateExec {
											ag.active.checkObjectAppend(o)
										}
										heap.ObjectRaw(o).ExtendNums(j + 1)
										heap.ObjectRaw(o).SetNum(j, x.Number())
										continue
									}
								}
							}
						} else if heap.ObjectRaw(o).IsPackedInts() {
							n := heap.ObjectRaw(o).NumCount()
							if uint(j) < uint(n) {
								if x := regs[rhsReg]; x.IsNumber() {
									if iv := int32(x.Number()); float64(iv) == x.Number() && (iv != 0 || math.Float64bits(x.Number()) == 0) {
										heap.ObjectRaw(o).SetInt(j, iv)
										continue
									}
								}
							} else if j == n && j < heap.ObjectRaw(o).NumRoom() && heap.ObjectAllowsDirectElementChanges(o) && !heap.SpaceProtoElemsDirty(&ag.space) &&
								uint(j) <= heap.MaxArrayIndex && uint32(j) == heap.ObjectLength(o) && heap.ObjectShape(o) == heap.RealmArrayShape(&ag.active.realm.realmPart) {
								if x := regs[rhsReg]; x.IsNumber() {
									if iv := int32(x.Number()); float64(iv) == x.Number() && (iv != 0 || math.Float64bits(x.Number()) == 0) {
										if validateExec {
											ag.active.checkAppend(o)
										}
										heap.ObjectRaw(o).ExtendInts(j + 1)
										heap.ObjectRaw(o).SetInt(j, iv)
										heap.ObjectRaw(o).SetLength(uint32(j + 1))
										continue
									}
								}
							}
						}
						break
					}
					if n := heap.ObjectRaw(o).BoxedElemCount(); uint(j) < uint(n) {
						if !heap.ObjectRaw(o).ElemsShared() && (!heap.ObjectRaw(o).Elem(j).IsHole() ||
							heap.ObjectAllowsDirectElementChanges(o) && !heap.SpaceProtoElemsDirty(&ag.space) && heap.ObjectKind(o) == heap.KindArray && heap.ObjectShape(o) == heap.RealmArrayShape(&ag.active.realm.realmPart)) {
							if x := regs[rhsReg]; x.IsNumber() {
								heap.SetNumber(heap.ObjectRaw(o).ElemRef(j), x.Number())
							} else {
								heap.ObjectRaw(o).SetElem(j, x)
							}
							continue
						}
						// A store into a hole of a non-plain object or into shared elements takes the switch below.
						break
					} else if j == n && j < heap.ObjectRaw(o).BoxedElemRoom() && !heap.ObjectRaw(o).ElemsShared() && heap.ObjectAllowsDirectElementChanges(o) && !heap.SpaceProtoElemsDirty(&ag.space) &&
						heap.ObjectKind(o) == heap.KindArray && heap.ObjectShape(o) == heap.RealmArrayShape(&ag.active.realm.realmPart) && uint32(j) < heap.ObjectLength(o) {
						if validateExec {
							ag.active.checkObjectAppend(o)
						}
						heap.ObjectRaw(o).ExtendElems(j + 1)
						if x := regs[rhsReg]; x.IsNumber() {
							heap.SetNumber(heap.ObjectRaw(o).ElemRef(j), x.Number())
						} else {
							heap.ObjectRaw(o).SetElem(j, x)
						}
						continue
					}
					// The stores of a number into a typed array of numbers other than Float16, as in
					// typedArraySet, with every check before the data is loaded as in OpGetIndex.
					// Float64 and Float32 handle all numbers directly; integer types require int64
					// range so they can take the low bytes of int64(f).
					if t, ok := heap.ObjectRaw(o).Ext().(*heap.TypedArray); ok && heap.TypedArrayIsNumberStore(t) && t.ElementType() != element.Float16 {
						if x := regs[rhsReg]; x.IsNumber() && !t.IsLengthTracking() && uint(j) < uint(heap.TypedArrayFixedLength(t)) {
							typ := t.ElementType()
							if s := typ.Size(); t.ByteOffset()+heap.TypedArrayFixedLength(t)*s <= len(t.ArrayBuffer().Bytes()) {
								b, f := t.ArrayBuffer().Bytes()[t.ByteOffset()+j*s:], x.Number()
								if typ == element.Float64 {
									bits := math.Float64bits(f)
									_ = b[7]
									b[0] = byte(bits)
									b[1] = byte(bits >> 8)
									b[2] = byte(bits >> 16)
									b[3] = byte(bits >> 24)
									b[4] = byte(bits >> 32)
									b[5] = byte(bits >> 40)
									b[6] = byte(bits >> 48)
									b[7] = byte(bits >> 56)
									continue
								} else if typ == element.Float32 {
									bits := math.Float32bits(float32(f))
									_ = b[3]
									b[0] = byte(bits)
									b[1] = byte(bits >> 8)
									b[2] = byte(bits >> 16)
									b[3] = byte(bits >> 24)
									continue
								} else if numconv.InInt64Range(f) {
									u := uint64(int64(f))
									if typ == element.Int32 || typ == element.Uint32 {
										_ = b[3]
										b[0] = byte(u)
										b[1] = byte(u >> 8)
										b[2] = byte(u >> 16)
										b[3] = byte(u >> 24)
									} else if typ == element.Int8 || typ == element.Uint8 {
										b[0] = byte(u)
									} else if typ == element.Uint8Clamped {
										// ToUint8Clamp, which rounds half to even.
										c := byte(0)
										if f >= 255 {
											c = 255
										} else if f > 0 {
											c = byte(f)
											if r := f - float64(c); r > 0.5 || r == 0.5 && c&1 != 0 {
												c++
											}
										}
										b[0] = c
									} else {
										_ = b[1]
										b[0] = byte(u)
										b[1] = byte(u >> 8)
									}
									continue
								}
							}
						}
						// The append below does not apply to a typed array.
						break
					}
					// A dense append in place requires an extensible receiver with no indexed
					// properties stored in its shape or inherited from its prototypes.
					if j == heap.ObjectRaw(o).BoxedElemCount() && j < heap.ObjectRaw(o).BoxedElemRoom() && heap.ObjectAllowsDirectElementChanges(o) && !heap.SpaceProtoElemsDirty(&ag.space) {
						switch {
						case heap.ObjectKind(o) == heap.KindArray && uint32(j) == heap.ObjectLength(o) && heap.ObjectShape(o) == heap.RealmArrayShape(&ag.active.realm.realmPart):
							if validateExec {
								ag.active.checkAppend(o)
							}
							heap.ObjectRaw(o).ExtendElems(j + 1)
							heap.ObjectRaw(o).SetElem(j, regs[rhsReg])
							heap.ObjectRaw(o).SetLength(uint32(j + 1))
							continue
						case heap.ObjectKind(o) == heap.KindObject && heap.ObjectClass(o) == heap.ClassObject && uint(j) < math.MaxUint32:
							// %Object.prototype% is an ordinary object with an immutable nil prototype.
							if heap.ObjectShape(o).Proto() == heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicObjectPrototype) {
								if validateExec {
									ag.active.checkObjectAppend(o)
								}
								heap.ObjectRaw(o).ExtendElems(j + 1)
								heap.ObjectRaw(o).SetElem(j, regs[rhsReg])
								continue
							}
						}
					}
				}
			case bytecode.OpAdd:
				a, b := i.A, i.B
				if x, y := &regs[b], regs[i.C]; x.IsNumber() && y.IsNumber() {
					res := x.Number() + y.Number()
					if i.FuseNext() {
						n := &code[pc]
						if j := int(res); float64(j) == res {
							if o := heap.ValueRawObject(regs[n.B]); o != nil && heap.ObjectRaw(o).IsPackedNums() {
								if nums := heap.ObjectRaw(o).Nums(); uint(j) < uint(len(nums)) {
									if n.A != a {
										heap.SetNumber(&regs[a], res)
									}
									heap.SetNumber(&regs[n.A], nums[j])
									pc++
									continue
								}
							}
						}
					}
					if a == b {
						heap.ValueUpdateNumber(x, res)
					} else {
						heap.SetNumber(&regs[a], res)
					}
					continue
				} else if heap.ValueIsBigInt64(*x) && heap.ValueIsBigInt64(y) && heap.SpaceMaxBigIntResultBits(&ag.space) >= heap.MaxBigInt64Bits {
					if result, ok := heap.Add64(heap.ValueBigInt64Value(*x), heap.ValueBigInt64Value(y)); ok {
						heap.SetBigInt64(&regs[a], result)
						continue
					}
				}
			case bytecode.OpConcatK:
				x := regs[i.B]
				if x.IsNumber() && heap.ValueRawObject(fp.Consts()[i.C]) == heap.ValueRawObject(heap.EmptyString()) {
					if n := uint64(x.Number()); n < 1000 && float64(n) == x.Number() {
						r := ag.active.realm
						if n < 10 {
							regs[i.A] = heap.Character('0' + byte(n))
							continue
						}
						tens := n / 10
						data := (n%10+'0')<<8 | (tens%10 + '0')
						length := 2
						if tens >= 10 {
							data = data<<8 | (tens/10 + '0')
							length = 3
						}
						regs[i.A] = heap.RealmPackedShortString(&r.realmPart, data, length)
						continue
					}
				}
			case bytecode.OpAppend, bytecode.OpAppendK, bytecode.OpPrepend, bytecode.OpPrependK:
				if i.Op == bytecode.OpPrependK && i.C != 0 {
					break
				}
				x := regs[i.A]
				ao := heap.ValueRawObject(x)
				if ao == nil || heap.ObjectKind(ao) != heap.KindString {
					break
				}
				var y heap.Value
				if i.Op == bytecode.OpAppendK || i.Op == bytecode.OpPrependK {
					y = fp.Consts()[i.B]
				} else {
					y = regs[i.B]
				}
				bo := heap.ValueRawObject(y)
				if bo == nil || heap.ObjectKind(bo) != heap.KindString {
					break
				}
				if heap.ObjectIsExclusiveASCII(ao) {
					n := len(heap.ObjectRawString(bo))
					if n == 0 {
						continue
					}
					isPrepend := i.Op == bytecode.OpPrepend || i.Op == bytecode.OpPrependK
					if !heap.ObjectIsDeque(ao) {
						if !isPrepend {
							if sb := heap.ObjectRaw(ao).TailBuf(); sb != nil {
								old := sb.Len()
								if old == len(heap.ObjectRawString(ao)) && old+n <= sb.Room() && old+n <= limits.MaxStringLength {
									if n <= shortstrings.MaxBytes {
										if data := heap.ValueShortStringBits(y); shortstrings.IsASCII(data) {
											dst := sb.Extend(old + n)
											if old+8 <= sb.Room() {
												p := dst[old : old+8]
												_ = p[7]
												p[0] = byte(data)
												p[1] = byte(data >> 8)
												p[2] = byte(data >> 16)
												p[3] = byte(data >> 24)
												p[4] = byte(data >> 32)
												p[5] = byte(data >> 40)
												p[6] = byte(data >> 48)
												p[7] = byte(data >> 56)
											} else {
												p := dst[old : old+n]
												for k := range p {
													p[k] = byte(data)
													data >>= 8
												}
											}
											heap.ObjectRaw(ao).SetBufText(sb)
											continue
										}
									} else if heap.ObjectIsKnownASCII(bo) && n <= 16 {
										ys := heap.ObjectRawString(bo)
										p := sb.Extend(old + n)[old : old+n]
										for k := range p {
											p[k] = ys[k]
										}
										heap.ObjectRaw(ao).SetBufText(sb)
										continue
									}
								}
							}
						}
					} else if d := heap.ObjectRaw(ao).DequeBuf(); d != nil {
						old := d.Len()
						if old == len(heap.ObjectRawString(ao)) && old+n <= limits.MaxStringLength {
							var off int
							if isPrepend {
								if n > d.Start() {
									break
								}
								off = d.Start() - n
							} else {
								if d.End()+n > d.Cap() {
									break
								}
								off = d.End()
							}
							if n <= shortstrings.MaxBytes {
								if data := heap.ValueShortStringBits(y); shortstrings.IsASCII(data) {
									// Align a packed prepend with the start of the existing text.
									// Both directions can then use the same word store.
									var p []byte
									if isPrepend && d.Start() >= 8 {
										data <<= uint(8 * (8 - n))
										p = d.Buf()[d.Start()-8 : d.Start()]
									} else if !isPrepend && off+8 <= d.Cap() {
										p = d.Buf()[off : off+8]
									} else {
										p = d.Buf()[off : off+n]
									}
									if len(p) == 8 {
										p[0] = byte(data)
										p[1] = byte(data >> 8)
										p[2] = byte(data >> 16)
										p[3] = byte(data >> 24)
										p[4] = byte(data >> 32)
										p[5] = byte(data >> 40)
										p[6] = byte(data >> 48)
										p[7] = byte(data >> 56)
									} else {
										for k := range p {
											p[k] = byte(data)
											data >>= 8
										}
									}
									if isPrepend {
										d.SetStart(off)
									} else {
										d.SetEnd(off + n)
									}
									heap.ObjectRaw(ao).SetDequeText(d)
									continue
								}
							} else if heap.ObjectIsKnownASCII(bo) && n <= 16 {
								ys := heap.ObjectRawString(bo)
								p := d.Buf()[off : off+n]
								for k := range p {
									p[k] = ys[k]
								}
								if isPrepend {
									d.SetStart(off)
								} else {
									d.SetEnd(off + n)
								}
								heap.ObjectRaw(ao).SetDequeText(d)
								continue
							}
						}
					}
					break
				}
				xLen := len(heap.ObjectRawString(ao))
				if xLen > shortstrings.MaxBytes {
					break
				}
				yLen := len(heap.ObjectRawString(bo))
				length := xLen + yLen
				if length > shortstrings.MaxBytes {
					break
				}
				if yLen == 0 {
					continue
				}
				if xLen == 0 {
					regs[i.A] = y
					continue
				}
				a, b := heap.ValueShortStringBits(x), heap.ValueShortStringBits(y)
				if !shortstrings.IsASCII(a | b) {
					break
				}
				// Joining ASCII strings preserves their packed bytes.
				data := a | b<<(8*uint(xLen))
				if i.Op == bytecode.OpPrepend || i.Op == bytecode.OpPrependK {
					data = b | a<<(8*uint(yLen))
				}
				regs[i.A] = heap.RealmPackedShortString(&ag.active.realm.realmPart, data, length)
				continue
			case bytecode.OpSub:
				a, b := i.A, i.B
				if x, y := &regs[b], regs[i.C]; x.IsNumber() && y.IsNumber() {
					res := x.Number() - y.Number()
					if a == b {
						heap.ValueUpdateNumber(x, res)
					} else {
						heap.SetNumber(&regs[a], res)
					}
					continue
				} else if heap.ValueIsBigInt64(*x) && heap.ValueIsBigInt64(y) && heap.SpaceMaxBigIntResultBits(&ag.space) >= heap.MaxBigInt64Bits {
					if result, ok := heap.Sub64(heap.ValueBigInt64Value(*x), heap.ValueBigInt64Value(y)); ok {
						heap.SetBigInt64(&regs[a], result)
						continue
					}
				}
			case bytecode.OpMul:
				a, b, fuse := i.A, i.B, i.FuseNext()
				if x, y := &regs[b], regs[i.C]; x.IsNumber() && y.IsNumber() {
					prod := float64(x.Number() * y.Number())
					if a == b {
						heap.ValueUpdateNumber(x, prod)
					} else {
						heap.SetNumber(&regs[a], prod)
					}
					if fuse {
						n := &code[pc]
						if n.Op == bytecode.OpSetIndex {
							if ao, ak := heap.ValueRawObject(regs[n.A]), regs[n.B]; ao != nil && ak.IsNumber() {
								if j := int(ak.Number()); float64(j) == ak.Number() && heap.ObjectRaw(ao).HasWritableNums() {
									if nums := heap.ObjectRaw(ao).Nums(); uint(j) < uint(len(nums)) {
										if validateExec {
											ag.checkStep(fp, pc, slices.Clip(regs))
										}
										heap.ObjectRaw(ao).SetNum(j, prod)
										pc++
										continue
									}
								}
							}
							continue
						}
						goto addLoaded
					}
					continue
				} else if heap.ValueIsBigInt64(*x) && heap.ValueIsBigInt64(y) && heap.SpaceMaxBigIntResultBits(&ag.space) >= heap.MaxBigInt64Bits {
					xa, xb := heap.ValueBigInt64Value(*x), heap.ValueBigInt64Value(y)
					hi, lo := bits.Mul64(uint64(xa), uint64(xb))
					hi -= uint64(xa>>63)&uint64(xb) + uint64(xb>>63)&uint64(xa)
					if product := int64(lo); hi == uint64(product>>63) {
						heap.SetBigInt64(&regs[a], product)
						continue
					}
				}
			case bytecode.OpMulAdd:
				a, b, fuse, fuse3 := i.A, i.B, i.FuseNext(), i.FuseCompound()
				if x, y := &regs[b], regs[i.C]; x.IsNumber() && y.IsNumber() {
					prod := float64(x.Number() * y.Number())
					next := &code[pc]
					other := next.C
					if other == a {
						other = next.B
					}
					if z := &regs[other]; z.IsNumber() {
						combined := prod + z.Number()
						if fuse3 {
							n2 := &code[pc+1]
							if n2.Op == bytecode.OpMul {
								mulOther := n2.C
								if mulOther == next.A {
									mulOther = n2.B
								}
								if w := regs[mulOther]; w.IsNumber() {
									prod2 := float64(combined * w.Number())
									if next.A != n2.A {
										if next.A == other {
											heap.ValueUpdateNumber(z, combined)
										} else {
											heap.SetNumber(&regs[next.A], combined)
										}
									}
									heap.SetNumber(&regs[n2.A], prod2)
									if n2.FuseNext() {
										n3 := &code[pc+2]
										if n3.Op == bytecode.OpSetIndex {
											if ao, ak := heap.ValueRawObject(regs[n3.A]), regs[n3.B]; ao != nil && ak.IsNumber() {
												if j := int(ak.Number()); float64(j) == ak.Number() && heap.ObjectRaw(ao).HasWritableNums() {
													if nums := heap.ObjectRaw(ao).Nums(); uint(j) < uint(len(nums)) {
														if validateExec {
															ag.checkStep(fp, pc+2, slices.Clip(regs))
														}
														heap.ObjectRaw(ao).SetNum(j, prod2)
														pc += 3
														continue
													}
												}
											}
										}
									}
									pc += 2
									continue
								}
							} else {
								if next.A == other {
									heap.ValueUpdateNumber(z, combined)
								} else {
									heap.SetNumber(&regs[next.A], combined)
								}
								if ao, ak := heap.ValueRawObject(regs[n2.A]), regs[n2.B]; ao != nil && ak.IsNumber() {
									if j := int(ak.Number()); float64(j) == ak.Number() && heap.ObjectRaw(ao).HasWritableNums() {
										if nums := heap.ObjectRaw(ao).Nums(); uint(j) < uint(len(nums)) {
											if validateExec {
												ag.checkStep(fp, pc+1, slices.Clip(regs))
											}
											heap.ObjectRaw(ao).SetNum(j, combined)
											pc += 2
											continue
										}
									}
								}
								pc++
								continue
							}
						}
						if next.A == other {
							heap.ValueUpdateNumber(z, combined)
						} else {
							heap.SetNumber(&regs[next.A], combined)
						}
						pc++
						continue
					}
					if a == b {
						heap.ValueUpdateNumber(x, prod)
					} else {
						heap.SetNumber(&regs[a], prod)
					}
					if fuse {
						goto addLoaded
					}
					continue
				} else if heap.ValueIsBigInt64(*x) && heap.ValueIsBigInt64(y) && heap.SpaceMaxBigIntResultBits(&ag.space) >= heap.MaxBigInt64Bits {
					xa, xb := heap.ValueBigInt64Value(*x), heap.ValueBigInt64Value(y)
					hi, lo := bits.Mul64(uint64(xa), uint64(xb))
					hi -= uint64(xa>>63)&uint64(xb) + uint64(xb>>63)&uint64(xa)
					if product := int64(lo); hi == uint64(product>>63) {
						next := &code[pc]
						addend := next.C
						if addend == a {
							addend = next.B
						}
						if z := regs[addend]; heap.ValueIsBigInt64(z) {
							if sum, ok := heap.Add64(product, heap.ValueBigInt64Value(z)); ok {
								heap.SetBigInt64(&regs[next.A], sum)
								pc++
								continue
							}
						}
						heap.SetBigInt64(&regs[a], product)
						continue
					}
				}
			case bytecode.OpMulSub:
				a, b, fuse3 := i.A, i.B, i.FuseCompound()
				if x, y := &regs[b], regs[i.C]; x.IsNumber() && y.IsNumber() {
					prod := float64(x.Number() * y.Number())
					next := &code[pc]
					if validateExec {
						if next.C != a || next.B == a {
							panic("engine: OpMulSub operand mismatch")
						}
					}
					if z := &regs[next.B]; z.IsNumber() {
						combined := z.Number() - prod
						if next.A == next.B {
							heap.ValueUpdateNumber(z, combined)
						} else {
							heap.SetNumber(&regs[next.A], combined)
						}
						if fuse3 {
							n2 := &code[pc+1]
							if ao, ak := heap.ValueRawObject(regs[n2.A]), regs[n2.B]; ao != nil && ak.IsNumber() {
								if j := int(ak.Number()); float64(j) == ak.Number() && heap.ObjectRaw(ao).HasWritableNums() {
									if nums := heap.ObjectRaw(ao).Nums(); uint(j) < uint(len(nums)) {
										if validateExec {
											ag.checkStep(fp, pc+1, slices.Clip(regs))
										}
										heap.ObjectRaw(ao).SetNum(j, combined)
										pc += 2
										continue
									}
								}
							}
						}
						pc++
						continue
					}
					if a == b {
						heap.ValueUpdateNumber(x, prod)
					} else {
						heap.SetNumber(&regs[a], prod)
					}
					continue
				} else if heap.ValueIsBigInt64(*x) && heap.ValueIsBigInt64(y) && heap.SpaceMaxBigIntResultBits(&ag.space) >= heap.MaxBigInt64Bits {
					xa, xb := heap.ValueBigInt64Value(*x), heap.ValueBigInt64Value(y)
					hi, lo := bits.Mul64(uint64(xa), uint64(xb))
					hi -= uint64(xa>>63)&uint64(xb) + uint64(xb>>63)&uint64(xa)
					if product := int64(lo); hi == uint64(product>>63) {
						next := &code[pc]
						if z := regs[next.B]; heap.ValueIsBigInt64(z) {
							if diff, ok := heap.Sub64(heap.ValueBigInt64Value(z), product); ok {
								heap.SetBigInt64(&regs[next.A], diff)
								pc++
								continue
							}
						}
						heap.SetBigInt64(&regs[a], product)
						continue
					}
				}
			case bytecode.OpDiv:
				a, b := i.A, i.B
				if x, y := &regs[b], regs[i.C]; x.IsNumber() && y.IsNumber() {
					res := x.Number() / y.Number()
					if a == b {
						heap.ValueUpdateNumber(x, res)
					} else {
						heap.SetNumber(&regs[a], res)
					}
					continue
				}
			case bytecode.OpMod:
				a, b := i.A, i.B
				if x, y := &regs[b], regs[i.C]; x.IsNumber() && y.IsNumber() {
					if xi, yi := int32(x.Number()), int32(y.Number()); (xi > 0 || math.Float64bits(x.Number()) == 0) && yi > 0 && float64(xi) == x.Number() && float64(yi) == y.Number() {
						res := float64(xi % yi)
						if a == b {
							heap.ValueUpdateNumber(x, res)
						} else {
							heap.SetNumber(&regs[a], res)
						}
						continue
					}
				}
			case bytecode.OpBitAnd:
				a, b := i.A, i.B
				if x, y := &regs[b], regs[i.C]; x.IsNumber() && y.IsNumber() && numconv.InInt64Range(x.Number()) && numconv.InInt64Range(y.Number()) {
					res := float64(int32(int64(x.Number())) & int32(int64(y.Number())))
					if a == b {
						heap.ValueUpdateNumber(x, res)
					} else {
						heap.SetNumber(&regs[a], res)
					}
					continue
				}
			case bytecode.OpBitOr:
				a, b := i.A, i.B
				if x, y := &regs[b], regs[i.C]; x.IsNumber() && y.IsNumber() && numconv.InInt64Range(x.Number()) && numconv.InInt64Range(y.Number()) {
					res := float64(int32(int64(x.Number())) | int32(int64(y.Number())))
					if a == b {
						heap.ValueUpdateNumber(x, res)
					} else {
						heap.SetNumber(&regs[a], res)
					}
					continue
				}
			case bytecode.OpBitXor:
				a, b := i.A, i.B
				if x, y := &regs[b], regs[i.C]; x.IsNumber() && y.IsNumber() && numconv.InInt64Range(x.Number()) && numconv.InInt64Range(y.Number()) {
					res := float64(int32(int64(x.Number())) ^ int32(int64(y.Number())))
					if a == b {
						heap.ValueUpdateNumber(x, res)
					} else {
						heap.SetNumber(&regs[a], res)
					}
					continue
				}
			case bytecode.OpShl:
				a, b := i.A, i.B
				if x, y := &regs[b], regs[i.C]; x.IsNumber() && y.IsNumber() && numconv.InInt64Range(x.Number()) && numconv.InInt64Range(y.Number()) {
					res := float64(int32(int64(x.Number())) << (uint32(int64(y.Number())) & 31))
					if a == b {
						heap.ValueUpdateNumber(x, res)
					} else {
						heap.SetNumber(&regs[a], res)
					}
					continue
				}
			case bytecode.OpShr:
				a, b := i.A, i.B
				if x, y := &regs[b], regs[i.C]; x.IsNumber() && y.IsNumber() && numconv.InInt64Range(x.Number()) && numconv.InInt64Range(y.Number()) {
					res := float64(int32(int64(x.Number())) >> (uint32(int64(y.Number())) & 31))
					if a == b {
						heap.ValueUpdateNumber(x, res)
					} else {
						heap.SetNumber(&regs[a], res)
					}
					continue
				}
			case bytecode.OpUShr:
				a, b := i.A, i.B
				if x, y := &regs[b], regs[i.C]; x.IsNumber() && y.IsNumber() && numconv.InInt64Range(x.Number()) && numconv.InInt64Range(y.Number()) {
					res := float64(uint32(int64(x.Number())) >> (uint32(int64(y.Number())) & 31))
					if a == b {
						heap.ValueUpdateNumber(x, res)
					} else {
						heap.SetNumber(&regs[a], res)
					}
					continue
				}
			case bytecode.OpAddK:
				a, b := i.A, i.B
				if x := &regs[b]; x.IsNumber() {
					res := x.Number() + fp.Consts()[i.C].Number()
					if a == b {
						heap.ValueUpdateNumber(x, res)
					} else {
						heap.SetNumber(&regs[a], res)
					}
					if i.FuseNext() {
						goto loopStep
					}
					continue
				}
			case bytecode.OpSubK:
				a, b := i.A, i.B
				if x := &regs[b]; x.IsNumber() {
					res := x.Number() - fp.Consts()[i.C].Number()
					if a == b {
						heap.ValueUpdateNumber(x, res)
					} else {
						heap.SetNumber(&regs[a], res)
					}
					if i.FuseNext() {
						goto loopStep
					}
					continue
				}
			case bytecode.OpMulK:
				a, b := i.A, i.B
				if x := &regs[b]; x.IsNumber() {
					res := float64(x.Number() * fp.Consts()[i.C].Number())
					if a == b {
						heap.ValueUpdateNumber(x, res)
					} else {
						heap.SetNumber(&regs[a], res)
					}
					if i.FuseNext() {
						goto addLoaded
					}
					continue
				}
			case bytecode.OpDivK:
				a, b := i.A, i.B
				if x := &regs[b]; x.IsNumber() {
					res := x.Number() / fp.Consts()[i.C].Number()
					if a == b {
						heap.ValueUpdateNumber(x, res)
					} else {
						heap.SetNumber(&regs[a], res)
					}
					continue
				}
			case bytecode.OpModK:
				a, b := i.A, i.B
				if x, y := &regs[b], fp.Consts()[i.C]; x.IsNumber() {
					if xi, yi := int32(x.Number()), int32(y.Number()); (xi > 0 || math.Float64bits(x.Number()) == 0) && yi > 0 && float64(xi) == x.Number() && float64(yi) == y.Number() {
						res := float64(xi % yi)
						if a == b {
							heap.ValueUpdateNumber(x, res)
						} else {
							heap.SetNumber(&regs[a], res)
						}
						continue
					}
				}
			case bytecode.OpBitAndK:
				a, b, mask, fuse := i.A, i.B, i.C, i.FuseNext()
				if x := &regs[b]; x.IsNumber() && numconv.InInt64Range(x.Number()) {
					v := int32(int64(x.Number())) & mask
					if fuse {
						n := &code[pc]
						if n.Op == bytecode.OpShlK {
							nA := n.A
							if nA != a {
								heap.SetNumber(&regs[a], float64(v))
							}
							shl := float64(v << (uint32(n.C) & 31))
							if n.FuseNext() {
								n2 := &code[pc+1]
								other := n2.B
								if other == nA {
									other = n2.C
								}
								if y := &regs[other]; y.IsNumber() {
									if n.Flags&bytecode.FlagDiscard == 0 {
										heap.SetNumber(&regs[nA], shl)
									}
									heap.ValueUpdateNumber(y, y.Number()+shl)
									pc += 2
									continue
								}
							}
							heap.SetNumber(&regs[nA], shl)
							pc++
							continue
						}
						if a == b {
							heap.ValueUpdateNumber(x, float64(v))
						} else {
							heap.SetNumber(&regs[a], float64(v))
						}
						if n.Op == bytecode.OpSetIndex {
							if ao, ak := heap.ValueRawObject(regs[n.A]), regs[n.B]; ao != nil && ak.IsNumber() {
								if j := int(ak.Number()); float64(j) == ak.Number() {
									if heap.ObjectRaw(ao).IsPacked() {
										if heap.ObjectRaw(ao).HasWritableNums() {
											if nums := heap.ObjectRaw(ao).Nums(); uint(j) < uint(len(nums)) {
												heap.ObjectRaw(ao).SetNum(j, float64(v))
												pc++
												continue
											}
										} else if ints := heap.ObjectRaw(ao).Ints(); uint(j) < uint(len(ints)) {
											heap.ObjectRaw(ao).SetInt(j, v)
											pc++
											continue
										}
									} else if uint(j) < uint(heap.ObjectRaw(ao).BoxedElemCount()) && !heap.ObjectRaw(ao).Elem(j).IsHole() && !heap.ObjectRaw(ao).ElemsShared() {
										heap.SetNumber(heap.ObjectRaw(ao).ElemRef(j), float64(v))
										pc++
										continue
									}
								}
							}
							continue
						}
						goto addLoaded
					}
					if a == b {
						heap.ValueUpdateNumber(x, float64(v))
					} else {
						heap.SetNumber(&regs[a], float64(v))
					}
					continue
				}
			case bytecode.OpBitOrK:
				a, b := i.A, i.B
				if x := &regs[b]; x.IsNumber() && numconv.InInt64Range(x.Number()) {
					res := float64(int32(int64(x.Number())) | i.C)
					if a == b {
						heap.ValueUpdateNumber(x, res)
					} else {
						heap.SetNumber(&regs[a], res)
					}
					continue
				}
			case bytecode.OpShlK:
				a, b := i.A, i.B
				if x := &regs[b]; x.IsNumber() && numconv.InInt64Range(x.Number()) {
					res := float64(int32(int64(x.Number())) << (uint32(i.C) & 31))
					if a == b {
						heap.ValueUpdateNumber(x, res)
					} else {
						heap.SetNumber(&regs[a], res)
					}
					if i.FuseNext() {
						goto addLoaded
					}
					continue
				}
			case bytecode.OpShrK:
				a, b, fuse, fuse3 := i.A, i.B, i.FuseNext(), i.FuseCompound()
				if x := &regs[b]; x.IsNumber() && numconv.InInt64Range(x.Number()) {
					res := float64(int32(int64(x.Number())) >> (uint32(i.C) & 31))
					if fuse3 {
						n := &code[pc]
						if y := regs[n.B]; y.IsNumber() && numconv.InInt64Range(y.Number()) {
							res2 := float64(int32(int64(y.Number())) >> (uint32(n.C) & 31))
							n2 := &code[pc+1]
							if n2.A != a {
								heap.SetNumber(&regs[a], res)
							}
							if n2.A != n.A && n.Flags&bytecode.FlagDiscard == 0 {
								heap.SetNumber(&regs[n.A], res2)
							}
							heap.SetNumber(&regs[n2.A], res+res2)
							pc += 2
							continue
						}
					}
					if a == b {
						heap.ValueUpdateNumber(x, res)
					} else {
						heap.SetNumber(&regs[a], res)
					}
					if fuse {
						n := &code[pc]
						other := n.B
						if other == a {
							other = n.C
						}
						if y := &regs[other]; y.IsNumber() {
							if validateExec {
								ag.checkStep(fp, pc, slices.Clip(regs))
							}
							heap.ValueUpdateNumber(y, y.Number()+res)
							pc++
						}
					}
					continue
				}
			case bytecode.OpUShrK:
				a, b := i.A, i.B
				if x := &regs[b]; x.IsNumber() && numconv.InInt64Range(x.Number()) {
					res := float64(uint32(int64(x.Number())) >> (uint32(i.C) & 31))
					if a == b {
						heap.ValueUpdateNumber(x, res)
					} else {
						heap.SetNumber(&regs[a], res)
					}
					continue
				}
			case bytecode.OpNeg:
				a, b := i.A, i.B
				if x := &regs[b]; x.IsNumber() {
					if a == b {
						heap.ValueUpdateNumber(x, -x.Number())
					} else {
						heap.SetNumber(&regs[a], -x.Number())
					}
					continue
				}
			case bytecode.OpPlus:
				if x := regs[i.B]; x.IsNumber() {
					heap.SetNumber(&regs[i.A], x.Number())
					continue
				}
			case bytecode.OpInc:
				a, b, fuse, fuse3 := i.A, i.B, i.FuseNext(), i.FuseCompound()
				if x := &regs[b]; x.IsNumber() {
					k := x.Number() + 1
					if a == b {
						heap.ValueUpdateNumber(x, k)
					} else {
						heap.SetNumber(&regs[a], k)
					}
					if fuse {
						// The comparison can use the value just written to its left operand.
						n := &code[pc]
						if n.Op == bytecode.OpLoopLt && n.B == a {
							if y := regs[n.C]; y.IsNumber() {
								if validateExec {
									ag.checkStep(fp, pc, slices.Clip(regs))
								}
								pc++
								if k < y.Number() {
									if heap.PollerInterrupted(&ag.space.Poller) {
										goto slow
									}
									pc = int(n.A)
								}
								continue
							}
						} else if n.B == a {
							switch n.Op {
							case bytecode.OpLoopLe:
								if y := regs[n.C]; y.IsNumber() {
									if validateExec {
										ag.checkStep(fp, pc, slices.Clip(regs))
									}
									pc++
									if k <= y.Number() {
										if heap.PollerInterrupted(&ag.space.Poller) {
											goto slow
										}
										pc = int(n.A)
									}
									continue
								}
							case bytecode.OpLoopLtK:
								if validateExec {
									ag.checkStep(fp, pc, slices.Clip(regs))
								}
								pc++
								if k < fp.Consts()[n.C].Number() {
									if heap.PollerInterrupted(&ag.space.Poller) {
										goto slow
									}
									pc = int(n.A)
								}
								continue
							case bytecode.OpLoopLeK:
								if validateExec {
									ag.checkStep(fp, pc, slices.Clip(regs))
								}
								pc++
								if k <= fp.Consts()[n.C].Number() {
									if heap.PollerInterrupted(&ag.space.Poller) {
										goto slow
									}
									pc = int(n.A)
								}
								continue
							}
						}
						goto loopStep
					}
					if fuse3 && !heap.PollerInterrupted(&ag.space.Poller) {
						n := &code[pc]
						n2 := &code[pc+1]
						if y := heap.ObjectFn(ag.frames[len(ag.frames)-1].cl).Upvals()[n.B].Get(); y.IsNumber() {
							if validateExec {
								ag.checkStep(fp, pc, slices.Clip(regs))
							}
							if n.Flags&bytecode.FlagDiscard == 0 {
								heap.SetNumber(&regs[n.A], y.Number())
							}
							if validateExec {
								ag.checkStep(fp, pc+1, slices.Clip(regs))
							}
							var taken bool
							if n2.Op == bytecode.OpLoopLt {
								taken = k < y.Number()
							} else {
								taken = k <= y.Number()
							}
							if taken {
								pc = int(n2.A)
							} else {
								pc += 2
							}
							continue
						}
					}
					continue
				}
			case bytecode.OpDec:
				a, b, fuse := i.A, i.B, i.FuseNext()
				if x := &regs[b]; x.IsNumber() {
					k := x.Number() - 1
					if a == b {
						heap.ValueUpdateNumber(x, k)
					} else {
						heap.SetNumber(&regs[a], k)
					}
					if !fuse {
						continue
					}
					n := &code[pc]
					if n.B == a {
						switch n.Op {
						case bytecode.OpLoopGeK:
							if validateExec {
								ag.checkStep(fp, pc, slices.Clip(regs))
							}
							pc++
							if k >= fp.Consts()[n.C].Number() {
								if heap.PollerInterrupted(&ag.space.Poller) {
									goto slow
								}
								pc = int(n.A)
							}
							continue
						case bytecode.OpLoopGtK:
							if validateExec {
								ag.checkStep(fp, pc, slices.Clip(regs))
							}
							pc++
							if k > fp.Consts()[n.C].Number() {
								if heap.PollerInterrupted(&ag.space.Poller) {
									goto slow
								}
								pc = int(n.A)
							}
							continue
						case bytecode.OpLoopIf:
							if validateExec {
								ag.checkStep(fp, pc, slices.Clip(regs))
							}
							pc++
							if k != 0 && k == k {
								if heap.PollerInterrupted(&ag.space.Poller) {
									goto slow
								}
								pc = int(n.A)
							}
							continue
						}
					}
					goto loopStep
				}
			case bytecode.OpPostInc:
				a, b := i.A, i.B
				if x := &regs[b]; x.IsNumber() {
					k := x.Number()
					heap.ValueUpdateNumber(x, k+1)
					if !i.FuseCompound() {
						if a != b {
							heap.SetNumber(&regs[a], k)
						}
						if i.FuseNext() {
							goto loopStep
						}
						continue
					}
					if i.Flags&bytecode.FlagDiscard == 0 && a != b {
						heap.SetNumber(&regs[a], k)
					}
					j := int(k)
					if float64(j) != k {
						if i.Flags&bytecode.FlagDiscard != 0 && a != b {
							heap.SetNumber(&regs[a], k)
						}
						continue
					}
					n := &code[pc]
					if bv := regs[n.B]; bv.IsNumber() && numconv.InInt64Range(bv.Number()) {
						v := int32(int64(bv.Number())) & n.C
						n2 := &code[pc+1]
						if ao := heap.ValueRawObject(regs[n2.A]); ao != nil {
							if heap.ObjectRaw(ao).IsPacked() {
								if heap.ObjectRaw(ao).HasWritableNums() {
									if nums := heap.ObjectRaw(ao).Nums(); uint(j) < uint(len(nums)) {
										heap.SetNumber(&regs[n.A], float64(v))
										heap.ObjectRaw(ao).SetNum(j, float64(v))
										pc += 2
										continue
									}
								} else if ints := heap.ObjectRaw(ao).Ints(); uint(j) < uint(len(ints)) {
									heap.SetNumber(&regs[n.A], float64(v))
									heap.ObjectRaw(ao).SetInt(j, v)
									pc += 2
									continue
								}
							} else if uint(j) < uint(heap.ObjectRaw(ao).BoxedElemCount()) && !heap.ObjectRaw(ao).Elem(j).IsHole() && !heap.ObjectRaw(ao).ElemsShared() {
								heap.SetNumber(&regs[n.A], float64(v))
								heap.SetNumber(heap.ObjectRaw(ao).ElemRef(j), float64(v))
								pc += 2
								continue
							}
						}
						if prev := &code[pc-1]; prev.Flags&bytecode.FlagDiscard != 0 && prev.A != prev.B {
							heap.SetNumber(&regs[prev.A], float64(j))
						}
						if validateExec {
							ag.checkStep(fp, pc, slices.Clip(regs))
						}
						heap.SetNumber(&regs[n.A], float64(v))
						pc++
						continue
					}
					if prev := &code[pc-1]; prev.Flags&bytecode.FlagDiscard != 0 && prev.A != prev.B {
						heap.SetNumber(&regs[prev.A], float64(j))
					}
					continue
				}
			case bytecode.OpPostDec:
				a, b := i.A, i.B
				if x := &regs[b]; x.IsNumber() {
					k := x.Number()
					if a != b {
						heap.SetNumber(&regs[a], k)
					}
					heap.ValueUpdateNumber(x, k-1)
					if !i.FuseNext() {
						continue
					}
					// The comparison uses the old value when the result has its own register.
					n := &code[pc]
					if n.Op == bytecode.OpLoopGtK && n.B == a && a != b {
						if validateExec {
							ag.checkStep(fp, pc, slices.Clip(regs))
						}
						pc++
						if k > fp.Consts()[n.C].Number() {
							if heap.PollerInterrupted(&ag.space.Poller) {
								goto slow
							}
							pc = int(n.A)
						}
						continue
					}
					goto loopStep
				}
			case bytecode.OpIncGetIndex:
				fuse3, unroll := i.FuseCompound(), i.Flags&bytecode.FlagUnrollIncGetIndex != 0
				if x := &regs[i.B]; x.IsNumber() {
					k := x.Number() + 1
					if i.A == i.B {
						heap.ValueUpdateNumber(x, k)
					} else {
						heap.SetNumber(&regs[i.A], k)
					}
					// The next instruction is an OpGetIndex with the key k. It runs here only when it
					// reads an element, as in its own fast path, and runs on its own otherwise.
					n := &code[pc]
					if o := heap.ValueRawObject(regs[n.B]); o != nil {
						if j := int(k); float64(j) == k {
							if heap.ObjectRaw(o).IsPackedNums() {
								if nums := heap.ObjectRaw(o).Nums(); uint(j) < uint(len(nums)) {
									val := nums[j]
									if fuse3 {
										n2 := &code[pc+1]
										other := n2.B
										if other == n.A {
											other = n2.C
										}
										if y := &regs[other]; y.IsNumber() {
											if n2.A != n.A && n.Flags&bytecode.FlagDiscard == 0 {
												heap.SetNumber(&regs[n.A], val)
											}
											acc := y.Number() + val
											accReg := n2.A
											if unroll {
												// fp.Code() is sliced so that the capacity of code need not stay live across the dispatch loop.
												c := fp.Code()[pc+2 : pc+8]
												x1, x2 := &regs[c[0].B], &regs[c[3].B]
												if x1.IsNumber() && x2.IsNumber() {
													k1, k2 := x1.Number()+1, x2.Number()+1
													j1, j2 := int(k1), int(k2)
													if float64(j1) == k1 && float64(j2) == k2 && uint(j1) < uint(len(nums)) && uint(j2) < uint(len(nums)) {
														heap.ValueUpdateNumber(x1, k1)
														heap.ValueUpdateNumber(x2, k2)
														v1, v2 := nums[j1], nums[j2]
														acc1 := acc + v1
														if c[1].Flags&bytecode.FlagDiscard == 0 {
															heap.SetNumber(&regs[c[1].A], v1)
														}
														if c[4].Flags&bytecode.FlagDiscard == 0 {
															heap.SetNumber(&regs[c[4].A], v2)
														}
														if ma2A := c[5].A; ma2A != accReg {
															if accReg == other {
																heap.ValueUpdateNumber(y, acc1)
															} else {
																heap.SetNumber(&regs[accReg], acc1)
															}
															heap.SetNumber(&regs[ma2A], acc1+v2)
														} else if accReg == other {
															heap.ValueUpdateNumber(y, acc1+v2)
														} else {
															heap.SetNumber(&regs[ma2A], acc1+v2)
														}
														pc += 8
														continue
													}
												}
											}
											if accReg == other {
												heap.ValueUpdateNumber(y, acc)
											} else {
												heap.SetNumber(&regs[accReg], acc)
											}
											pc += 2
											continue
										}
									}
									heap.SetNumber(&regs[n.A], val)
									pc++
								}
							} else if heap.ObjectRaw(o).IsPackedInts() {
								// As for PackedNums.
								if ints := heap.ObjectRaw(o).Ints(); uint(j) < uint(len(ints)) {
									val := float64(ints[j])
									if fuse3 {
										n2 := &code[pc+1]
										other := n2.B
										if other == n.A {
											other = n2.C
										}
										if y := &regs[other]; y.IsNumber() {
											if n2.A != n.A && n.Flags&bytecode.FlagDiscard == 0 {
												heap.SetNumber(&regs[n.A], val)
											}
											acc := y.Number() + val
											accReg := n2.A
											if unroll {
												c := fp.Code()[pc+2 : pc+8]
												x1, x2 := &regs[c[0].B], &regs[c[3].B]
												if x1.IsNumber() && x2.IsNumber() {
													k1, k2 := x1.Number()+1, x2.Number()+1
													j1, j2 := int(k1), int(k2)
													if float64(j1) == k1 && float64(j2) == k2 && uint(j1) < uint(len(ints)) && uint(j2) < uint(len(ints)) {
														heap.ValueUpdateNumber(x1, k1)
														heap.ValueUpdateNumber(x2, k2)
														v1, v2 := float64(ints[j1]), float64(ints[j2])
														acc1 := acc + v1
														if c[1].Flags&bytecode.FlagDiscard == 0 {
															heap.SetNumber(&regs[c[1].A], v1)
														}
														if c[4].Flags&bytecode.FlagDiscard == 0 {
															heap.SetNumber(&regs[c[4].A], v2)
														}
														if ma2A := c[5].A; ma2A != accReg {
															if accReg == other {
																heap.ValueUpdateNumber(y, acc1)
															} else {
																heap.SetNumber(&regs[accReg], acc1)
															}
															heap.SetNumber(&regs[ma2A], acc1+v2)
														} else if accReg == other {
															heap.ValueUpdateNumber(y, acc1+v2)
														} else {
															heap.SetNumber(&regs[ma2A], acc1+v2)
														}
														pc += 8
														continue
													}
												}
											}
											if accReg == other {
												heap.ValueUpdateNumber(y, acc)
											} else {
												heap.SetNumber(&regs[accReg], acc)
											}
											pc += 2
											continue
										}
									}
									heap.SetNumber(&regs[n.A], val)
									pc++
								}
							} else if uint(j) < uint(heap.ObjectRaw(o).BoxedElemCount()) {
								if e := heap.ObjectRaw(o).Elem(j); !e.IsHole() {
									regs[n.A] = e
									pc++
								}
							}
						}
					}
					continue
				}
			case bytecode.OpPostIncGetIndex:
				// Only an integer key can read an element, and a counter that is not one takes the
				// switch below. The test comes before the stores: a write barrier does not keep
				// floating-point registers, so no float may be needed after the second store.
				if x := &regs[i.B]; x.IsNumber() {
					if k, j := x.Number(), int(x.Number()); float64(j) == k {
						fuse3 := i.FuseCompound()
						if i.Flags&bytecode.FlagDiscard == 0 {
							heap.SetNumber(&regs[i.A], k)
						}
						heap.ValueUpdateNumber(x, k+1)
						// As in OpIncGetIndex.
						n := &code[pc]
						if o := heap.ValueRawObject(regs[n.B]); o != nil {
							if heap.ObjectRaw(o).IsPackedNums() {
								if nums := heap.ObjectRaw(o).Nums(); uint(j) < uint(len(nums)) {
									val := nums[j]
									if fuse3 && numconv.InInt64Range(val) {
										n2 := &code[pc+1]
										if n2.A != n.A && n.Flags&bytecode.FlagDiscard == 0 {
											heap.SetNumber(&regs[n.A], val)
										}
										iv := int32(int64(val))
										if n2.Op == bytecode.OpShrK {
											heap.SetNumber(&regs[n2.A], float64(iv>>(uint32(n2.C)&31)))
										} else {
											heap.SetNumber(&regs[n2.A], float64(iv&n2.C))
										}
										pc += 2
										continue
									}
									heap.SetNumber(&regs[n.A], val)
									pc++
									continue
								}
							} else if heap.ObjectRaw(o).IsPackedInts() {
								if ints := heap.ObjectRaw(o).Ints(); uint(j) < uint(len(ints)) {
									iv := ints[j]
									if fuse3 {
										n2 := &code[pc+1]
										if n2.A != n.A && n.Flags&bytecode.FlagDiscard == 0 {
											heap.SetNumber(&regs[n.A], float64(iv))
										}
										if n2.Op == bytecode.OpShrK {
											heap.SetNumber(&regs[n2.A], float64(iv>>(uint32(n2.C)&31)))
										} else {
											heap.SetNumber(&regs[n2.A], float64(iv&n2.C))
										}
										pc += 2
										continue
									}
									heap.SetNumber(&regs[n.A], float64(iv))
									pc++
									continue
								}
							} else if uint(j) < uint(heap.ObjectRaw(o).BoxedElemCount()) {
								if e := heap.ObjectRaw(o).Elem(j); !e.IsHole() {
									if fuse3 && e.IsNumber() && numconv.InInt64Range(e.Number()) {
										n2 := &code[pc+1]
										if n2.A != n.A && n.Flags&bytecode.FlagDiscard == 0 {
											heap.SetNumber(&regs[n.A], e.Number())
										}
										iv := int32(int64(e.Number()))
										if n2.Op == bytecode.OpShrK {
											heap.SetNumber(&regs[n2.A], float64(iv>>(uint32(n2.C)&31)))
										} else {
											heap.SetNumber(&regs[n2.A], float64(iv&n2.C))
										}
										pc += 2
										continue
									}
									regs[n.A] = e
									pc++
									continue
								}
							}
						}
						if prev := &code[pc-1]; prev.Flags&bytecode.FlagDiscard != 0 {
							heap.SetNumber(&regs[prev.A], float64(j))
						}
						continue
					}
				}
			case bytecode.OpLt:
				if x, y := regs[i.B], regs[i.C]; x.IsNumber() && y.IsNumber() {
					regs[i.A] = heap.Bool(x.Number() < y.Number())
					continue
				}
			case bytecode.OpLe:
				if x, y := regs[i.B], regs[i.C]; x.IsNumber() && y.IsNumber() {
					regs[i.A] = heap.Bool(x.Number() <= y.Number())
					continue
				}
			case bytecode.OpGt:
				if x, y := regs[i.B], regs[i.C]; x.IsNumber() && y.IsNumber() {
					regs[i.A] = heap.Bool(x.Number() > y.Number())
					continue
				}
			case bytecode.OpGe:
				if x, y := regs[i.B], regs[i.C]; x.IsNumber() && y.IsNumber() {
					regs[i.A] = heap.Bool(x.Number() >= y.Number())
					continue
				}
			case bytecode.OpEq, bytecode.OpNe:
				// IsLooselyEqual, for the operands it can tell without a call, as in looseEquals:
				// two numbers, one value twice, an undefined or null operand, two objects, and two
				// interned strings, which differ in content when they are different objects.
				x, y := regs[i.B], regs[i.C]
				eq, known := false, true
				if x.IsNumber() && y.IsNumber() {
					eq = x.Number() == y.Number()
				} else if heap.ValueRawObject(x) == heap.ValueRawObject(y) && heap.SamePayload(x, y) {
					eq = true
				} else if xn, yn := x.IsNullish(), y.IsNullish(); xn || yn {
					eq = xn && yn || heap.ValueIsHTMLDDA(x) || heap.ValueIsHTMLDDA(y)
				} else if heap.ObjectHasProperties(heap.ValueRawObject(x)) && heap.ObjectHasProperties(heap.ValueRawObject(y)) {
					// Neither x nor y is nullish, so both have an object.
					eq = heap.ValueRawObject(x) == heap.ValueRawObject(y)
				} else if heap.ValueRawObject(x) == heap.ValueRawObject(y) || !heap.ObjectIsInterned(heap.ValueRawObject(x)) || !heap.ObjectIsInterned(heap.ValueRawObject(y)) {
					known = false
				}
				if known {
					regs[i.A] = heap.Bool(eq == (i.Op == bytecode.OpEq))
					continue
				}
			case bytecode.OpNot:
				// ToBoolean, for the kinds it can tell without a call, as in OpJumpIf.
				if v := regs[i.B]; v.IsNumber() {
					regs[i.A] = heap.Bool(v.Number() == 0 || v.Number() != v.Number())
					continue
				} else if o := heap.ValueRawObject(v); o == nil || heap.ObjectKind(o) <= heap.KindFalse {
					regs[i.A] = heap.Bool(true)
					continue
				} else if heap.ObjectKind(o) == heap.KindTrue || heap.ObjectKind(o) >= heap.KindObject {
					// heap.KindHTMLDDA is below heap.KindObject and takes the slow path.
					regs[i.A] = heap.Bool(false)
					continue
				} else if heap.ObjectKind(o) == heap.KindString {
					regs[i.A] = heap.Bool(len(heap.ObjectRawString(o)) == 0)
					continue
				}
			case bytecode.OpBitNot:
				if x := regs[i.B]; x.IsNumber() && numconv.InInt64Range(x.Number()) {
					heap.SetNumber(&regs[i.A], float64(^int32(int64(x.Number()))))
					continue
				}
			case bytecode.OpJump:
				if int(i.A) >= pc || !heap.PollerInterrupted(&ag.space.Poller) {
					pc = int(i.A)
					continue
				}
			case bytecode.OpJumpIf, bytecode.OpJumpIfNot:
				// ToBoolean, for the kinds it can tell without a call.
				v := regs[i.B]
				t, known := false, true
				if o := heap.ValueRawObject(v); v.IsNumber() {
					t = v.Number() != 0 && v.Number() == v.Number()
				} else if o == nil {
					t = false
				} else if k := heap.ObjectKind(o); k == heap.KindTrue {
					t = true
				} else if k <= heap.KindFalse {
					t = false
				} else if k >= heap.KindObject {
					// heap.KindHTMLDDA is below heap.KindObject and takes the slow path.
					t = true
				} else if k == heap.KindString {
					t = len(heap.ObjectRawString(o)) != 0
				} else {
					known = false
				}
				if known {
					if t == (i.Op == bytecode.OpJumpIf) {
						pc = int(i.A)
					}
					continue
				}
			case bytecode.OpJumpIfNullish:
				if x := regs[i.B]; x.IsNullish() || i.C != 0 && heap.ValueIsHTMLDDA(x) {
					pc = int(i.A)
				}
				continue
			case bytecode.OpJumpIfNotNullish:
				if x := regs[i.B]; !x.IsNullish() && (i.C == 0 || !heap.ValueIsHTMLDDA(x)) {
					pc = int(i.A)
				}
				continue
			case bytecode.OpJumpIfUndef:
				if regs[i.B].IsUndefined() {
					pc = int(i.A)
				}
				continue
			case bytecode.OpJumpIfNotUndef:
				if !regs[i.B].IsUndefined() {
					pc = int(i.A)
				}
				continue
			case bytecode.OpJumpNotLt:
				if x, y := regs[i.B], regs[i.C]; x.IsNumber() && y.IsNumber() {
					if !(x.Number() < y.Number()) {
						pc = int(i.A)
					}
					continue
				}
			case bytecode.OpJumpNotLe:
				if x, y := regs[i.B], regs[i.C]; x.IsNumber() && y.IsNumber() {
					if !(x.Number() <= y.Number()) {
						pc = int(i.A)
					}
					continue
				}
			case bytecode.OpJumpNotGt:
				if x, y := regs[i.B], regs[i.C]; x.IsNumber() && y.IsNumber() {
					if !(x.Number() > y.Number()) {
						pc = int(i.A)
					}
					continue
				}
			case bytecode.OpJumpNotGe:
				if x, y := regs[i.B], regs[i.C]; x.IsNumber() && y.IsNumber() {
					if !(x.Number() >= y.Number()) {
						pc = int(i.A)
					}
					continue
				}
			case bytecode.OpJumpNotEq, bytecode.OpJumpNotNe:
				// The same cases as OpEq.
				x, y := regs[i.B], regs[i.C]
				eq, known := false, true
				if x.IsNumber() && y.IsNumber() {
					eq = x.Number() == y.Number()
				} else if heap.ValueRawObject(x) == heap.ValueRawObject(y) && heap.SamePayload(x, y) {
					eq = true
				} else if xn, yn := x.IsNullish(), y.IsNullish(); xn || yn {
					eq = xn && yn || heap.ValueIsHTMLDDA(x) || heap.ValueIsHTMLDDA(y)
				} else if heap.ObjectHasProperties(heap.ValueRawObject(x)) && heap.ObjectHasProperties(heap.ValueRawObject(y)) {
					// Neither x nor y is nullish, so both have an object.
					eq = heap.ValueRawObject(x) == heap.ValueRawObject(y)
				} else if heap.ValueRawObject(x) == heap.ValueRawObject(y) || !heap.ObjectIsInterned(heap.ValueRawObject(x)) || !heap.ObjectIsInterned(heap.ValueRawObject(y)) {
					known = false
				}
				if known {
					if eq != (i.Op == bytecode.OpJumpNotEq) {
						pc = int(i.A)
					}
					continue
				}
			case bytecode.OpJumpNotSEq:
				// All cases of IsStrictlyEqual except two distinct string or BigInt heap values.
				if x, y := regs[i.B], regs[i.C]; x.IsNumber() && y.IsNumber() {
					if x.Number() != y.Number() {
						pc = int(i.A)
					}
					continue
				} else if heap.ValueRawObject(x) == heap.ValueRawObject(y) {
					if !heap.SamePayload(x, y) {
						pc = int(i.A)
					}
					continue
				} else if x.IsUndefined() || y.IsUndefined() || heap.ObjectKind(heap.ValueRawObject(x)) != heap.ObjectKind(heap.ValueRawObject(y)) ||
					(heap.ObjectKind(heap.ValueRawObject(x)) != heap.KindString && heap.ObjectKind(heap.ValueRawObject(x)) != heap.KindBigInt) ||
					heap.ObjectIsInterned(heap.ValueRawObject(x)) && heap.ObjectIsInterned(heap.ValueRawObject(y)) {
					pc = int(i.A)
					continue
				}
			case bytecode.OpJumpNotSNe:
				// The same cases as OpJumpNotSEq.
				if x, y := regs[i.B], regs[i.C]; x.IsNumber() && y.IsNumber() {
					if x.Number() == y.Number() {
						pc = int(i.A)
					}
					continue
				} else if heap.ValueRawObject(x) == heap.ValueRawObject(y) {
					if heap.SamePayload(x, y) {
						pc = int(i.A)
					}
					continue
				} else if x.IsUndefined() || y.IsUndefined() || heap.ObjectKind(heap.ValueRawObject(x)) != heap.ObjectKind(heap.ValueRawObject(y)) ||
					(heap.ObjectKind(heap.ValueRawObject(x)) != heap.KindString && heap.ObjectKind(heap.ValueRawObject(x)) != heap.KindBigInt) ||
					heap.ObjectIsInterned(heap.ValueRawObject(x)) && heap.ObjectIsInterned(heap.ValueRawObject(y)) {
					continue
				}
			case bytecode.OpStrictEq, bytecode.OpStrictNe:
				// The same cases as OpJumpNotSEq.
				if x, y := regs[i.B], regs[i.C]; x.IsNumber() && y.IsNumber() {
					regs[i.A] = heap.Bool((x.Number() == y.Number()) == (i.Op == bytecode.OpStrictEq))
					continue
				} else if heap.ValueRawObject(x) == heap.ValueRawObject(y) {
					regs[i.A] = heap.Bool(heap.SamePayload(x, y) == (i.Op == bytecode.OpStrictEq))
					continue
				} else if x.IsUndefined() || y.IsUndefined() || heap.ObjectKind(heap.ValueRawObject(x)) != heap.ObjectKind(heap.ValueRawObject(y)) ||
					(heap.ObjectKind(heap.ValueRawObject(x)) != heap.KindString && heap.ObjectKind(heap.ValueRawObject(x)) != heap.KindBigInt) ||
					heap.ObjectIsInterned(heap.ValueRawObject(x)) && heap.ObjectIsInterned(heap.ValueRawObject(y)) {
					regs[i.A] = heap.Bool(i.Op != bytecode.OpStrictEq)
					continue
				}
			case bytecode.OpJumpNotLtK:
				if x := regs[i.B]; x.IsNumber() {
					if !(x.Number() < fp.Consts()[i.C].Number()) {
						pc = int(i.A)
					}
					continue
				}
			case bytecode.OpJumpNotLeK:
				if x := regs[i.B]; x.IsNumber() {
					if !(x.Number() <= fp.Consts()[i.C].Number()) {
						pc = int(i.A)
					}
					continue
				}
			case bytecode.OpJumpNotGtK:
				if x := regs[i.B]; x.IsNumber() {
					if !(x.Number() > fp.Consts()[i.C].Number()) {
						pc = int(i.A)
					}
					continue
				}
			case bytecode.OpJumpNotGeK:
				if x := regs[i.B]; x.IsNumber() {
					if !(x.Number() >= fp.Consts()[i.C].Number()) {
						pc = int(i.A)
					}
					continue
				}
			case bytecode.OpJumpNotSEqK:
				if x := regs[i.B]; !x.IsNumber() || x.Number() != fp.Consts()[i.C].Number() {
					pc = int(i.A)
				}
				continue
			case bytecode.OpJumpNotSNeK:
				if x := regs[i.B]; x.IsNumber() && x.Number() == fp.Consts()[i.C].Number() {
					pc = int(i.A)
				}
				continue
			case bytecode.OpJumpNotSEqP:
				if heap.ValueRawObject(regs[i.B]) != primObjects[i.C] {
					pc = int(i.A)
				}
				continue
			case bytecode.OpJumpNotSNeP:
				if heap.ValueRawObject(regs[i.B]) == primObjects[i.C] {
					pc = int(i.A)
				}
				continue
			case bytecode.OpJumpIfInt:
				if x := regs[i.B]; x.IsNumber() && x.Number() == float64(i.C) {
					pc = int(i.A)
				}
				continue
			case bytecode.OpInstanceof:
				// An ordinary function whose prototype property the cache holds, with the
				// @@hasInstance of %Function.prototype%: OrdinaryHasInstance walks the prototype
				// chain of b, unless a proxy is on it.
				if co := heap.ValueRawObject(regs[i.C]); co != nil && !heap.PollerInterrupted(&ag.space.Poller) {
					c := &fp.Caches()[code[pc].A]
					if heap.ObjectShape(co) == c.Shape() && c.Kind() == heap.CacheOwn && c.Epoch() == heap.SpaceProtoEpoch(&ag.space) && heap.ObjectClass(co) == heap.ClassFunction && heap.ObjectFn(co) != nil && heap.ObjectFn(co).Bound() == nil {
						if p := heap.ObjectRaw(co).Slot(int(c.Slot())); p.IsObject() {
							r, known := false, true
							if o := regs[i.B]; o.IsObject() {
								for steps, h := 0, heap.ValueRawObject(o); ; steps++ {
									if steps >= poll.Interval {
										known = false
										break
									}
									if heap.ObjectClass(h) == heap.ClassProxy {
										known = false
										break
									}
									if h = heap.ObjectShape(h).Proto(); h == nil {
										break
									}
									if h == heap.ValueRawObject(p) {
										r = true
										break
									}
								}
							}
							if known {
								if validateExec {
									ag.active.checkInstanceofHit(fp, pc-1, regs[i.B], co, c.Slot(), r)
								}
								regs[i.A] = heap.Bool(r)
								pc++
								if i.FuseCompound() {
									n := &code[pc]
									if r == (n.Op == bytecode.OpJumpIf) {
										pc = int(n.A)
									} else {
										pc++
									}
								}
								continue
							}
						}
					}
				}
			case bytecode.OpArrayPush:
				if o := heap.ValueRawObject(regs[i.A]); heap.ObjectRaw(o).IsPacked() {
					// A new length of 0 has wrapped around past the largest array length, which the slow
					// path handles.
					if heap.ObjectRaw(o).HasWritableNums() {
						if v := regs[i.B]; v.IsNumber() {
							if n := heap.ObjectRaw(o).NumCount(); n < heap.ObjectRaw(o).NumRoom() && uint32(n+1) != 0 {
								heap.ObjectRaw(o).ExtendNums(n + 1)
								heap.ObjectRaw(o).SetNum(n, v.Number())
								heap.ObjectRaw(o).SetLength(uint32(n + 1))
								continue
							}
						}
					} else if heap.ObjectRaw(o).IsPackedInts() {
						if v := regs[i.B]; v.IsNumber() {
							if iv := int32(v.Number()); float64(iv) == v.Number() && (iv != 0 || math.Float64bits(v.Number()) == 0) {
								if n := heap.ObjectRaw(o).NumCount(); n < heap.ObjectRaw(o).NumRoom() && uint32(n+1) != 0 {
									heap.ObjectRaw(o).ExtendInts(n + 1)
									heap.ObjectRaw(o).SetInt(n, iv)
									heap.ObjectRaw(o).SetLength(uint32(n + 1))
									continue
								}
							}
						}
					}
				} else if n := heap.ObjectRaw(o).BoxedElemCount(); n < heap.ObjectRaw(o).BoxedElemRoom() && uint32(n+1) != 0 {
					heap.ObjectRaw(o).ExtendElems(n + 1)
					heap.ObjectRaw(o).SetElem(n, regs[i.B])
					heap.ObjectRaw(o).SetLength(uint32(n + 1))
					continue
				}
			case bytecode.OpDefineFieldK:
				o := heap.ValueRawObject(regs[i.A])
				if c := &fp.Caches()[i.B]; heap.ObjectShape(o) == c.Shape() && c.Kind() == heap.CacheAdd && heap.ObjectKind(o) != heap.KindArray && heap.ObjectIsPlainFieldTarget(o) {
					if n := heap.ObjectRaw(o).SlotCount(); n < heap.ObjectRaw(o).SlotRoom() {
						if validateExec {
							ag.active.checkDefineHit(fp, pc-1, o, fp.Keys()[i.B], c.Next())
						}
						heap.ObjectRaw(o).SetShape(c.Next())
						heap.ObjectRaw(o).ExtendSlots(n + 1)
						heap.ObjectRaw(o).SetSlot(n, regs[i.C])
						continue
					}
				}
			case bytecode.OpGetMethod, bytecode.OpCall, bytecode.OpCallUndef, bytecode.OpCallCall:
				op, a, b, cArg, fuse := i.Op, i.A, i.B, i.C, i.FuseNext()
				if op == bytecode.OpGetMethod {
					// A data property read through the cache, as in OpGetProp's case. An immediately
					// following OpCall on the same register runs here too.
					// The this value goes in place first, as the case in exec does too, so that it
					// does not stay in registers across the tests of the cache.
					v := regs[b]
					regs[a+1] = v
					o := heap.ValueRawObject(v)
					if o == nil {
						break
					}
					c := &fp.Caches()[cArg]
				getMethod:
					e := c.First()
					if heap.ObjectShape(o) != e.Shape() {
						e = c.Second()
						if heap.ObjectShape(o) != e.Shape() {
							p := c.Overflow()
							if p != nil {
								e = p.Entry(heap.ObjectShape(o))
							}
							if p == nil || e == nil {
								// A number reads through the cache as Number.prototype, as in OpGetProp.
								if !heap.ObjectIsNumber(o) {
									break
								}
								o = heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicNumberPrototype)
								goto getMethod
							}
						}
					}
					var m heap.Value
					if e.Kind() != heap.CacheOwn {
						if e.Kind() != heap.CacheProto || e.Epoch() != heap.SpaceProtoEpoch(&ag.space) {
							if !heap.ObjectIsNumber(o) {
								break
							}
							o = heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicNumberPrototype)
							goto getMethod
						}
						m = *e.Ref()
					} else {
						m = heap.ObjectRaw(o).Slot(int(e.Slot()))
					}
					if validateExec {
						ag.active.checkEntryRead(fp, pc-1, v, o, fp.Keys()[cArg], e)
					}
					n := &code[pc]
					regs[a] = m
					if n.Op != bytecode.OpCall || n.B != a {
						continue
					}
					op, a, b, cArg, fuse = bytecode.OpCall, n.A, n.B, n.C, n.FuseNext()
					pc++
				}
				if heap.PollerInterrupted(&ag.space.Poller) {
					break
				}
				// f is the callee and first the register of its first argument. The this value is in
				// the register before first, and is read only once the frame is certain, so that it
				// takes no registers while the frame is checked.
				f, first, argc := heap.ValueRawObject(regs[b]), int(b)+2, int(cArg)
				if op == bytecode.OpCallCall {
					if f == nil || f != heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicFunctionPrototypeCall) {
						f = nil
					} else {
						f, first, argc = heap.ValueRawObject(regs[b+1]), int(b)+3, max(argc-1, 0)
					}
				}
				if !fp.HeapRegs() && f != nil && heap.ObjectFn(f) != nil {
					if c := heap.ObjectFn(f).Code(); c != nil && c.InlineFrames() && c.Realm() == fp.Realm() {
						n := len(ag.frames)
						if n < cap(ag.frames) {
							if leaf := c.Leaf(); leaf != nil {
								lk := leaf.Kind()
								if lk <= heap.LeafReturnParam {
									if validateExec {
										ag.active.checkLeafBasic(c, f)
									}
									v := leaf.Value()
									if lk == heap.LeafReturnParam && int(leaf.Index()) < argc {
										v = regs[first+int(leaf.Index())]
									}
									regs[a] = v
									if fuse && v.IsNumber() {
										goto addLoaded
									}
									continue
								}
								if lk < heap.LeafThisPropLength {
									switch lk {
									case heap.LeafStepUpval:
										if p := heap.ObjectFn(f).Upvals()[leaf.Index()].Ref(); p.IsNumber() {
											if validateExec {
												ag.active.checkLeafBasic(c, f)
											}
											heap.ValueUpdateNumber(p, p.Number()+leaf.Step())
											regs[a] = heap.Undefined
											continue
										}
									case heap.LeafBinaryNum:
										if int(leaf.Index()) < argc && int(leaf.Index2()) < argc {
											if x, y := regs[first+int(leaf.Index())], regs[first+int(leaf.Index2())]; x.IsNumber() && y.IsNumber() {
												if validateExec {
													ag.active.checkLeafBasic(c, f)
												}
												var res float64
												switch leaf.Op() {
												case bytecode.OpAdd:
													res = x.Number() + y.Number()
												case bytecode.OpSub:
													res = x.Number() - y.Number()
												default:
													res = x.Number() * y.Number()
												}
												heap.SetNumber(&regs[a], res)
												if fuse {
													goto addLoaded
												}
												continue
											}
										}
									case heap.LeafParamProp:
										if int(leaf.Index()) < argc {
											if pv := regs[first+int(leaf.Index())]; pv.IsObject() {
												po := heap.ValueRawObject(pv)
												if e := leaf.Cache().Entry(heap.ObjectShape(po)); e != nil {
													if e.Kind() == heap.CacheOwn {
														if validateExec {
															ag.active.checkLeafParamProp(c, f, pv, po, e)
														}
														v := heap.ObjectRaw(po).Slot(int(e.Slot()))
														regs[a] = v
														if fuse && v.IsNumber() {
															goto addLoaded
														}
														continue
													} else if e.Kind() == heap.CacheProto && e.Epoch() == heap.SpaceProtoEpoch(&ag.space) {
														if validateExec {
															ag.active.checkLeafParamProp(c, f, pv, po, e)
														}
														v := *e.Ref()
														regs[a] = v
														if fuse && v.IsNumber() {
															goto addLoaded
														}
														continue
													}
												}
											}
										}
									case heap.LeafParamInstanceof:
										if gc := leaf.Global(); gc.Holder() != nil && heap.ObjectShape(gc.Holder()) == gc.Shape() && !heap.PollerInterrupted(&ag.space.Poller) {
											gv := *gc.Ref()
											if co := heap.ValueRawObject(gv); co != nil {
												lc := leaf.Cache()
												if heap.ObjectShape(co) == lc.Shape() && lc.Kind() == heap.CacheOwn && lc.Epoch() == heap.SpaceProtoEpoch(&ag.space) && heap.ObjectClass(co) == heap.ClassFunction && heap.ObjectFn(co) != nil && heap.ObjectFn(co).Bound() == nil {
													if p := heap.ObjectRaw(co).Slot(int(lc.Slot())); p.IsObject() {
														r, known := false, true
														if int(leaf.Index()) < argc {
															if o := regs[first+int(leaf.Index())]; o.IsObject() {
																for steps, h := 0, heap.ValueRawObject(o); ; steps++ {
																	if steps >= poll.Interval {
																		known = false
																		break
																	}
																	if heap.ObjectClass(h) == heap.ClassProxy {
																		known = false
																		break
																	}
																	if h = heap.ObjectShape(h).Proto(); h == nil {
																		break
																	}
																	if h == heap.ValueRawObject(p) {
																		r = true
																		break
																	}
																}
															}
														}
														if known {
															if validateExec {
																var arg heap.Value
																if int(leaf.Index()) < argc {
																	arg = regs[first+int(leaf.Index())]
																}
																ag.active.checkLeafParamInstanceof(c, f, arg, co, r)
															}
															regs[a] = heap.Bool(r)
															continue
														}
													}
												}
											}
										}
									}
								} else {
									if op != bytecode.OpCallUndef && (op != bytecode.OpCallCall || cArg > 0) {
										if tv := regs[first-1]; tv.IsObject() {
											to := heap.ValueRawObject(tv)
											switch lk {
											case heap.LeafThisPropLength:
												if e := leaf.Cache().Entry(heap.ObjectShape(to)); e != nil && e.Kind() == heap.CacheOwn {
													if ao := heap.ValueRawObject(heap.ObjectRaw(to).Slot(int(e.Slot()))); ao != nil && heap.ObjectKind(ao) == heap.KindArray {
														if validateExec {
															ag.active.checkLeafThisPropLength(c, f, tv, to, e, ao)
														}
														heap.SetNumber(&regs[a], float64(heap.ObjectLength(ao)))
														if fuse {
															goto addLoaded
														}
														continue
													}
												}
											case heap.LeafThisPropIndex:
												if int(leaf.Index()) < argc {
													if e := leaf.Cache().Entry(heap.ObjectShape(to)); e != nil && e.Kind() == heap.CacheOwn {
														if ao := heap.ValueRawObject(heap.ObjectRaw(to).Slot(int(e.Slot()))); ao != nil && heap.ObjectKind(ao) == heap.KindArray {
															if kv := regs[first+int(leaf.Index())]; kv.IsNumber() {
																if j := int(kv.Number()); float64(j) == kv.Number() {
																	if heap.ObjectRaw(ao).IsPacked() {
																		var num float64
																		ok := false
																		if heap.ObjectRaw(ao).IsPackedNums() {
																			if nums := heap.ObjectRaw(ao).Nums(); uint(j) < uint(len(nums)) {
																				num, ok = nums[j], true
																			}
																		} else if ints := heap.ObjectRaw(ao).Ints(); uint(j) < uint(len(ints)) {
																			num, ok = float64(ints[j]), true
																		}
																		if ok {
																			if validateExec {
																				ag.active.checkLeafThisPropIndex(c, f, tv, to, e)
																			}
																			heap.SetNumber(&regs[a], num)
																			if fuse {
																				goto addLoaded
																			}
																			continue
																		}
																	} else if uint(j) < uint(heap.ObjectRaw(ao).BoxedElemCount()) {
																		if ev := heap.ObjectRaw(ao).Elem(j); !ev.IsHole() {
																			if validateExec {
																				ag.active.checkLeafThisPropIndex(c, f, tv, to, e)
																			}
																			regs[a] = ev
																			if fuse && ev.IsNumber() {
																				goto addLoaded
																			}
																			continue
																		}
																	}
																}
															}
														}
													}
												}
											case heap.LeafThisPropSetGlobal:
												gc := leaf.Global()
												if h := gc.Holder(); h != nil && heap.ObjectShape(h) == gc.Shape() {
													if e := leaf.Cache().Entry(heap.ObjectShape(to)); e != nil && e.Kind() == heap.CacheOwn {
														if validateExec {
															ag.active.checkLeafThisPropSetGlobal(c, f, tv, to, e)
														}
														heap.ObjectRaw(to).SetSlot(int(e.Slot()), *gc.Ref())
														regs[a] = heap.Undefined
														continue
													}
												}
											case heap.LeafThisPropBitGlobal:
												s := heap.ObjectShape(to)
												if e := leaf.Cache().Entry(s); e != nil && e.Kind() == heap.CacheOwn {
													if x := heap.ObjectRaw(to).Slot(int(e.Slot())); x.IsNumber() && numconv.InInt64Range(x.Number()) {
														if gc := leaf.Global(); gc.Holder() != nil && heap.ObjectShape(gc.Holder()) == gc.Shape() {
															if y := *gc.Ref(); y.IsNumber() && numconv.InInt64Range(y.Number()) {
																if e2 := leaf.Cache2().Entry(s); e2 != nil && e2.Kind() == heap.CacheOwn {
																	if validateExec {
																		ag.active.checkLeafThisPropBitGlobal(c, f, tv, to, e, e2)
																	}
																	xi, yi := int32(int64(x.Number())), int32(int64(y.Number()))
																	var res int32
																	switch leaf.Op() {
																	case bytecode.OpBitAnd:
																		res = xi & yi
																	case bytecode.OpBitOr:
																		res = xi | yi
																	default:
																		res = xi ^ yi
																	}
																	ref := heap.ObjectRaw(to).SlotRef(int(e2.Slot()))
																	if e2.Slot() == e.Slot() {
																		heap.ValueUpdateNumber(ref, float64(res))
																	} else {
																		heap.SetNumber(ref, float64(res))
																	}
																	regs[a] = heap.Undefined
																	continue
																}
															}
														}
													}
												}
											case heap.LeafThisPropSetConst:
												if e := leaf.Cache().Entry(heap.ObjectShape(to)); e != nil && e.Kind() == heap.CacheOwn {
													if validateExec {
														ag.active.checkLeafThisPropSetConst(c, f, tv, to, e)
													}
													heap.ObjectRaw(to).SetSlot(int(e.Slot()), leaf.Value())
													regs[a] = heap.Undefined
													continue
												}
											case heap.LeafThisPropBitOrEqGlobal:
												if e := leaf.Cache().Entry(heap.ObjectShape(to)); e != nil && e.Kind() == heap.CacheOwn {
													if x := heap.ObjectRaw(to).Slot(int(e.Slot())); x.IsNumber() && numconv.InInt64Range(x.Number()) {
														if gc1 := leaf.Global(); gc1.Holder() != nil && heap.ObjectShape(gc1.Holder()) == gc1.Shape() {
															if y1 := *gc1.Ref(); y1.IsNumber() && numconv.InInt64Range(y1.Number()) {
																if gc2 := leaf.Global2(); gc2.Holder() != nil && heap.ObjectShape(gc2.Holder()) == gc2.Shape() {
																	if y2 := *gc2.Ref(); y2.IsNumber() {
																		if validateExec {
																			ag.active.checkLeafThisPropBitOrEqGlobal(c, f, tv, to, e)
																		}
																		regs[a] = heap.Bool((int32(int64(x.Number()))&int32(int64(y1.Number()))) != 0 || x.Number() == y2.Number())
																		continue
																	}
																}
															}
														}
													}
												}
											case heap.LeafThisPropCmpGlobalProp:
												if e1 := leaf.Cache().Entry(heap.ObjectShape(to)); e1 != nil && e1.Kind() == heap.CacheOwn {
													if v1 := heap.ObjectRaw(to).Slot(int(e1.Slot())); v1.IsNumber() {
														if gc := leaf.Global(); gc.Holder() != nil && heap.ObjectShape(gc.Holder()) == gc.Shape() {
															if gv := *gc.Ref(); gv.IsObject() {
																goObj := heap.ValueRawObject(gv)
																if e2 := leaf.Cache2().Entry(heap.ObjectShape(goObj)); e2 != nil && e2.Kind() == heap.CacheOwn {
																	if v2 := heap.ObjectRaw(goObj).Slot(int(e2.Slot())); v2.IsNumber() {
																		if validateExec {
																			ag.active.checkLeafThisPropCmpGlobalProp(c, f, tv, to, e1, gv, goObj, e2)
																		}
																		cond := v1.Number() == v2.Number()
																		if leaf.Op() == bytecode.OpNe || leaf.Op() == bytecode.OpStrictNe {
																			cond = !cond
																		}
																		regs[a] = heap.Bool(cond)
																		continue
																	}
																}
															}
														}
													}
												}
											case heap.LeafThisPropSelect:
												if e1 := leaf.Cache().Entry(heap.ObjectShape(to)); e1 != nil && e1.Kind() == heap.CacheOwn {
													if v1 := heap.ObjectRaw(to).Slot(int(e1.Slot())); v1.IsNumber() {
														if gc := leaf.Global(); gc.Holder() != nil && heap.ObjectShape(gc.Holder()) == gc.Shape() {
															if gv := *gc.Ref(); gv.IsObject() {
																goObj := heap.ValueRawObject(gv)
																if e2 := leaf.Cache2().Entry(heap.ObjectShape(goObj)); e2 != nil && e2.Kind() == heap.CacheOwn {
																	if v2 := heap.ObjectRaw(goObj).Slot(int(e2.Slot())); v2.IsNumber() {
																		ec := leaf.Cache4()
																		if v1.Number() == v2.Number() {
																			ec = leaf.Cache3()
																		}
																		if e3 := ec.Entry(heap.ObjectShape(to)); e3 != nil && e3.Kind() == heap.CacheOwn {
																			if validateExec {
																				ag.active.checkLeafThisPropSelect(c, f, tv, to, e1, gv, goObj, e2, v1.Number() == v2.Number(), e3)
																			}
																			regs[a] = heap.ObjectRaw(to).Slot(int(e3.Slot()))
																			continue
																		}
																	}
																}
															}
														}
													}
												}
											}
										}
									}
								}
							}
						}
						if c.SimpleNewWrapper() != nil {
							break
						}
						base := ag.frames[n-1].base + first
						if argc > c.Nparams() && c.NeedsExtra() {
							// The callee's registers start above the arguments it needs to keep.
							base += argc
						}
						end := base + c.Nregs() + 1
						// The frames have room for at most maxFrames.
						if end+stackHeadroom <= len(ag.stack) && n < cap(ag.frames) {
							var this heap.Value
							if op != bytecode.OpCallUndef && (op != bytecode.OpCallCall || cArg > 0) {
								this = regs[first-1]
							}
							if site := c.ReturnedProperty(); site != nil && this.IsObject() {
								s := heap.ObjectShape(heap.ValueRawObject(this))
								e := site.Entry(s)
								if e == nil {
									if p := site.Overflow(); p != nil {
										e = p.Entry(s)
									}
								}
								if e != nil {
									if e.Kind() == heap.CacheOwn {
										if validateExec {
											ag.active.checkReturnedProperty(c, this, e)
										}
										regs[a] = heap.ObjectRaw(heap.ValueRawObject(this)).Slot(int(e.Slot()))
										continue
									} else if e.Kind() == heap.CacheProto && e.Epoch() == heap.SpaceProtoEpoch(&ag.space) {
										if validateExec {
											ag.active.checkReturnedProperty(c, this, e)
										}
										regs[a] = *e.Ref()
										continue
									}
								}
							}
							// Reuse the available stack and frame storage for a prepared call. This builds
							// the same frame as pushFrame and the OpApplyFwd case in exec.
							ag.frames[n-1].pc = pc
							ag.stackHigh = max(ag.stackHigh, end)
							extraBase := -1
							if argc > c.Nparams() && c.NeedsExtra() {
								argBase := base - argc
								extraBase = argBase + c.Nparams()
								for j := range c.Nparams() {
									ag.stack[base+j] = ag.stack[argBase+j]
								}
							}
							if from, to := c.FirstCleared(argc), c.Nclear(); from < to {
								for j := from; j < to; j++ {
									if !ag.stack[base+j].IsUndefined() {
										ag.stack[base+j] = heap.Value{}
									}
								}
							}
							if validateExec {
								poisonFrameRegs(ag.stack[base:], c)
							}
							ag.frames = ag.frames[:n+1]
							ag.framesHigh = max(ag.framesHigh, n+1)
							fr := &ag.frames[n]
							fr.fp, fr.cl, fr.this = c, f, this
							// The callee belongs to the current realm, which is that of the running frame.
							fr.pc, fr.base, fr.ret, fr.plainReturn, fr.argc, fr.extraBase = 0, base, a, c.PlainReturn(), argc, extraBase
							fp, pc = c, 0
							regs = ag.stack[base:end]
							if r := c.ThisReg(); r >= 0 && (!c.ThisSloppy() || this.IsObject()) {
								// Do what the first instruction does, and start after it.
								regs[r] = this
								pc = 1
							}
							continue outer
						}
					} else if c == nil {
						switch argc {
						case 2:
							// Go's min and max of floats handle NaN and signed zero as Math.min and Math.max do.
							if info := heap.ObjectFn(f).Info(); info != nil && info.Extremum() != extremumNone {
								if x, y := regs[first], regs[first+1]; x.IsNumber() && y.IsNumber() {
									if info.Extremum() == ExtremumMin {
										heap.SetNumber(&regs[a], min(x.Number(), y.Number()))
									} else {
										heap.SetNumber(&regs[a], max(x.Number(), y.Number()))
									}
									continue
								}
							}
						case 0, 1:
							if op == bytecode.OpCallUndef || (op == bytecode.OpCallCall && cArg == 0) {
								break
							}
							r := ag.active.realm
							o := heap.ValueRawObject(regs[first-1])
							if o == nil || heap.ObjectKind(o) != heap.KindArray || !heap.ObjectAllowsDirectElementChanges(o) || heap.ObjectShape(o) != heap.RealmArrayShape(&r.realmPart) {
								break
							}
							length := heap.ObjectLength(o)
							if argc == 1 && f == heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicArrayPrototypePush) {
								if uint64(length) > heap.MaxArrayIndex || int64(length) >= math.MaxInt || heap.ObjectRaw(o).ElemsShared() {
									break
								}
								n := int(length)
								if heap.SpaceProtoElemsDirty(&ag.space) {
									// The summary may describe an indexed prototype in a different chain.
									a := heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicArrayPrototype)
									p := heap.ObjectShape(a).Proto()
									if p != heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicObjectPrototype) || heap.ObjectShape(p).Proto() != nil ||
										heap.ObjectRaw(a).BoxedElemCount() != 0 || heap.ObjectRaw(p).BoxedElemCount() != 0 || heap.ObjectRaw(a).NumCount() != 0 || heap.ObjectRaw(p).NumCount() != 0 ||
										heap.ObjectIsSparse(a) || heap.ObjectIsSparse(p) {
										break
									}
								}
								v := regs[first]
								if heap.ObjectRaw(o).HasWritableNums() {
									room := heap.ObjectRaw(o).NumRoom()
									if !v.IsNumber() || n != heap.ObjectRaw(o).NumCount() || n >= room {
										break
									}
									if n+1 > heap.MinElems && n+1 <= maxPushSampleElems && pushSample(uint32(n+1), room) {
										break
									}
									if validateExec {
										ag.active.checkAppend(o)
									}
									heap.ObjectRaw(o).ExtendNums(n + 1)
									heap.ObjectRaw(o).SetNum(n, v.Number())
								} else if heap.ObjectRaw(o).IsPackedInts() {
									room := heap.ObjectRaw(o).NumRoom()
									if !v.IsNumber() || n != heap.ObjectRaw(o).NumCount() || n >= room {
										break
									}
									iv := int32(v.Number())
									if float64(iv) != v.Number() || (iv == 0 && math.Float64bits(v.Number()) != 0) {
										break
									}
									if n+1 > heap.MinElems && n+1 <= maxPushSampleElems && pushSample(uint32(n+1), room) {
										break
									}
									if validateExec {
										ag.active.checkAppend(o)
									}
									heap.ObjectRaw(o).ExtendInts(n + 1)
									heap.ObjectRaw(o).SetInt(n, iv)
								} else {
									room := heap.ObjectRaw(o).BoxedElemRoom()
									if n != heap.ObjectRaw(o).BoxedElemCount() || n >= room {
										break
									}
									if n+1 > heap.MinElems && n+1 <= maxPushSampleElems && pushSample(uint32(n+1), room) {
										break
									}
									if validateExec {
										ag.active.checkAppend(o)
									}
									heap.ObjectRaw(o).ExtendElems(n + 1)
									heap.ObjectRaw(o).SetElem(n, v)
								}
								heap.ObjectRaw(o).SetLength(uint32(n + 1))
								heap.SetNumber(&regs[a], float64(n+1))
								continue
							}
							if argc == 0 && f == heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicArrayPrototypePop) {
								if length == 0 {
									regs[a] = heap.Undefined
									continue
								}
								if int64(length) > math.MaxInt || heap.ObjectRaw(o).Ext() != nil {
									break
								}
								n := int(length)
								if heap.ObjectRaw(o).HasWritableNums() {
									nums := heap.ObjectRaw(o).Nums()
									if n != len(nums) || heap.ElemsStorageOversized(n-1, heap.ObjectRaw(o).NumRoom()) {
										break
									}
									heap.SetNumber(&regs[a], nums[n-1])
									heap.ObjectRaw(o).ExtendNums(n - 1)
								} else if heap.ObjectRaw(o).IsPackedInts() {
									ints := heap.ObjectRaw(o).Ints()
									if n != len(ints) || heap.ElemsStorageOversized(n-1, heap.ObjectRaw(o).NumRoom()) {
										break
									}
									heap.SetNumber(&regs[a], float64(ints[n-1]))
									heap.ObjectRaw(o).ExtendInts(n - 1)
								} else {
									if n != heap.ObjectRaw(o).BoxedElemCount() || heap.ObjectRaw(o).ElemsShared() || heap.ElemsStorageOversized(n-1, heap.ObjectRaw(o).BoxedElemRoom()) {
										break
									}
									v := heap.ObjectRaw(o).Elem(n - 1)
									if v.IsHole() {
										break
									}
									if !v.IsNumber() {
										heap.ObjectRaw(o).SetElem(n-1, heap.Value{})
									}
									heap.ObjectRaw(o).ExtendElems(n - 1)
									regs[a] = v
								}
								heap.ObjectRaw(o).SetLength(uint32(n - 1))
								continue
							}
						}
					}
				}
			case bytecode.OpReturn, bytecode.OpReturnUndef:
				// The frame is popped as in the OpReturn case in exec, which handles the check for an
				// interruption, generators, upvalues to close, the return out of the loop and a
				// change of realm; a change to the popping belongs in both. The open upvalues are sorted by stack index, so
				// none refers to the registers of the frame when the last one lies below them.
				// The value is read before the tests, so that the instruction need not stay in
				// registers across them.
				r := heap.Value{}
				if i.Op == bytecode.OpReturn {
					r = regs[i.A]
				}
				n := len(ag.frames) - 1
				if done := &ag.frames[n]; done.plainReturn && n != stop && (len(ag.openUpvals) == 0 || ag.openUpvals[len(ag.openUpvals)-1].Index() < done.base) {
					if validateExec {
						if len(done.scopes) != 0 || done.gen != nil || len(done.fp.Code()) >= heap.PollReturnCodeLen {
							panic("engine: plainReturn frame has active scopes, generator, or long code")
						}
					}
					if done.isNew {
						if !r.IsObject() {
							r = done.this
						}
						// Unused frames keep no construction state.
						done.isNew, done.newTarget = false, nil
					}
					ret := done.ret
					ag.frames = ag.frames[:n]
					fr := &ag.frames[n-1]
					fp, pc = fr.fp, fr.pc
					if fp.HeapRegs() {
						regs = fr.gen.regs
					} else {
						regs = ag.stack[fr.base : fr.base+fp.Nregs()+1]
					}
					regs[ret] = r
					if r.IsNumber() && pc > 0 {
						cCode := fp.Code()
						if caller := &cCode[pc-1]; caller.Op == bytecode.OpCallUndef && caller.FuseNext() {
							n := &cCode[pc]
							other := n.B
							if other == caller.A {
								other = n.C
							}
							if y := &regs[other]; y.IsNumber() {
								if validateExec {
									ag.checkStep(fp, pc, slices.Clip(regs))
								}
								heap.ValueUpdateNumber(y, y.Number()+r.Number())
								pc++
							}
						}
					}
					continue outer
				}
			case bytecode.OpGetIterator:
				v := regs[i.B]
				r := ag.active.realm
				if o := heap.ValueRawObject(v); i.C == bytecode.IterSync && o != nil && heap.ObjectKind(o) == heap.KindArray && heap.ObjectShape(o) == heap.RealmArrayShape(&r.realmPart) && heap.ObjectAllowsDirectElementChanges(o) {
					if heap.RealmArrayIterEpoch(&r.realmPart) == heap.SpaceProtoEpoch(&ag.space) {
						if iter := heap.RealmArrayIterValues(&r.realmPart); iter != nil && iter == heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicArrayPrototypeValues) &&
							heap.RealmArrayIterNext(&r.realmPart) == heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicArrayIteratorPrototypeNext) {
							if validateExec {
								heap.RealmCheckPlainArrayIteration(&r.realmPart, o)
							}
							heap.SetNumber(&regs[i.A], 0)
							regs[i.A+1] = v
							continue
						}
					}
				}
			case bytecode.OpIterNext:
				a, b, c, fuse := i.A, i.B, i.C, i.FuseNext()
				if idx := regs[b]; idx.IsUndefined() {
					regs[a] = heap.Undefined
					pc = int(c)
					continue
				} else if idx.IsNumber() {
					o := heap.ValueRawObject(regs[b+1])
					j := uint32(idx.Number())
					if j >= heap.ObjectLength(o) {
						// Closing an exhausted iterator does nothing.
						regs[b] = heap.Undefined
						regs[b+1] = heap.Undefined
						regs[a] = heap.Undefined
						pc = int(c)
						continue
					}
					if heap.ObjectRaw(o).IsPackedNums() {
						if nums := heap.ObjectRaw(o).Nums(); uint(j) < uint(len(nums)) {
							heap.ValueUpdateNumber(&regs[b], idx.Number()+1)
							heap.SetNumber(&regs[a], nums[j])
							if fuse {
								goto addLoaded
							}
							continue
						}
					} else if heap.ObjectRaw(o).IsPackedInts() {
						if ints := heap.ObjectRaw(o).Ints(); uint(j) < uint(len(ints)) {
							heap.ValueUpdateNumber(&regs[b], idx.Number()+1)
							heap.SetNumber(&regs[a], float64(ints[j]))
							if fuse {
								goto addLoaded
							}
							continue
						}
					} else if uint(j) < uint(heap.ObjectRaw(o).BoxedElemCount()) {
						if e := heap.ObjectRaw(o).Elem(int(j)); !e.IsHole() {
							heap.ValueUpdateNumber(&regs[b], idx.Number()+1)
							regs[a] = e
							if fuse {
								goto addLoaded
							}
							continue
						}
					}
				}
			case bytecode.OpIterElision:
				if idx := regs[i.A]; idx.IsUndefined() {
					continue
				} else if idx.IsNumber() {
					o := heap.ValueRawObject(regs[i.A+1])
					j := uint32(idx.Number())
					if j >= heap.ObjectLength(o) {
						regs[i.A] = heap.Undefined
						regs[i.A+1] = heap.Undefined
						continue
					}
					var has bool
					if heap.ObjectRaw(o).IsPacked() {
						has = uint(j) < uint(heap.ObjectRaw(o).NumCount())
					} else {
						has = uint(j) < uint(heap.ObjectRaw(o).BoxedElemCount()) && !heap.ObjectRaw(o).Elem(int(j)).IsHole()
					}
					if has {
						heap.ValueUpdateNumber(&regs[i.A], idx.Number()+1)
						continue
					}
				}
			case bytecode.OpIterClose:
				if it := heap.ValueRawObject(regs[i.A]); it == nil {
					continue
				} else if regs[i.A].IsNumber() {
					if heap.RealmArrayIterFastNoReturn(&ag.active.realm.realmPart, heap.SpaceProtoEpoch(&ag.space)) {
						if validateExec {
							heap.RealmCheckNoIteratorReturn(ag.active.realmPart)
						}
						regs[i.A] = heap.Undefined
						regs[i.A+1] = heap.Undefined
						continue
					}
				}
			case bytecode.OpGetArgsIndex:
				// An argument, while the arguments object is not materialized, where the call left
				// it: in a parameter register, or among the surplus arguments below the registers.
				// Once it is, an element that the object stores, as in OpGetIndex. The destination
				// is read before the tests and the argument after them, as in OpGetIndex.
				if a, fuse, k := &regs[i.A], i.FuseNext(), regs[i.C]; k.IsNumber() {
					if o := heap.ValueRawObject(regs[i.B]); o == nil {
						fr := &ag.frames[len(ag.frames)-1]
						if j := int(k.Number()); float64(j) == k.Number() && uint(j) < uint(fr.argc) {
							if n := fp.Nparams(); j < n {
								*a = regs[j]
							} else {
								*a = ag.stack[fr.extraBase+j-n]
							}
							if fuse {
								goto addLoaded
							}
							continue
						}
					} else if j := int(k.Number()); float64(j) == k.Number() && uint(j) < uint(heap.ObjectRaw(o).BoxedElemCount()) {
						if e := heap.ObjectRaw(o).Elem(j); !e.IsHole() {
							*a = e
							if fuse {
								goto addLoaded
							}
							continue
						}
					}
				}
			case bytecode.OpGetArgsIndexInt:
				// The fast paths of OpGetArgsIndex's case for the index c.
				a, j, fuse := i.A, int(i.C), i.FuseNext()
				if o := heap.ValueRawObject(regs[i.B]); o == nil {
					fr := &ag.frames[len(ag.frames)-1]
					if uint(j) < uint(fr.argc) {
						if n := fp.Nparams(); j < n {
							regs[a] = regs[j]
						} else {
							regs[a] = ag.stack[fr.extraBase+j-n]
						}
						if fuse {
							goto addLoaded
						}
						continue
					}
				} else if uint(j) < uint(heap.ObjectRaw(o).BoxedElemCount()) {
					if e := heap.ObjectRaw(o).Elem(j); !e.IsHole() {
						regs[a] = e
						if fuse {
							goto addLoaded
						}
						continue
					}
				}
			case bytecode.OpSetIndexInt:
				// The fast paths of OpSetIndex's case, in the same order, for the key b. The stores to
				// typed arrays of Int32, Uint32 and Float64 elements also do a fused store of the next
				// instruction.
				j, rhsReg, fuse := int(i.B), i.C, i.FuseNext()
				if o := heap.ValueRawObject(regs[i.A]); o != nil {
					if heap.ObjectRaw(o).IsPacked() {
						if heap.ObjectRaw(o).HasWritableNums() {
							n := heap.ObjectRaw(o).NumCount()
							if uint(j) < uint(n) {
								if v := regs[rhsReg]; v.IsNumber() {
									heap.ObjectRaw(o).SetNum(j, v.Number())
									continue
								}
								break
							} else if j == n && j < heap.ObjectRaw(o).NumRoom() && heap.ObjectAllowsDirectElementChanges(o) && !heap.SpaceProtoElemsDirty(&ag.space) && uint(j) <= heap.MaxArrayIndex {
								if v := regs[rhsReg]; v.IsNumber() {
									switch {
									case heap.ObjectKind(o) == heap.KindArray && uint32(j) == heap.ObjectLength(o) && heap.ObjectShape(o) == heap.RealmArrayShape(&ag.active.realm.realmPart):
										if validateExec {
											ag.active.checkAppend(o)
										}
										heap.ObjectRaw(o).ExtendNums(j + 1)
										heap.ObjectRaw(o).SetNum(j, v.Number())
										heap.ObjectRaw(o).SetLength(uint32(j + 1))
										continue
									case heap.ObjectKind(o) == heap.KindObject && heap.ObjectClass(o) == heap.ClassObject &&
										heap.ObjectShape(o).Proto() == heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicObjectPrototype):
										if validateExec {
											ag.active.checkObjectAppend(o)
										}
										heap.ObjectRaw(o).ExtendNums(j + 1)
										heap.ObjectRaw(o).SetNum(j, v.Number())
										continue
									}
								}
							}
						} else if heap.ObjectRaw(o).IsPackedInts() {
							n := heap.ObjectRaw(o).NumCount()
							if uint(j) < uint(n) {
								if v := regs[rhsReg]; v.IsNumber() {
									if iv := int32(v.Number()); float64(iv) == v.Number() && (iv != 0 || math.Float64bits(v.Number()) == 0) {
										heap.ObjectRaw(o).SetInt(j, iv)
										continue
									}
								}
							} else if j == n && j < heap.ObjectRaw(o).NumRoom() && heap.ObjectAllowsDirectElementChanges(o) && !heap.SpaceProtoElemsDirty(&ag.space) &&
								uint(j) <= heap.MaxArrayIndex && uint32(j) == heap.ObjectLength(o) && heap.ObjectShape(o) == heap.RealmArrayShape(&ag.active.realm.realmPart) {
								if v := regs[rhsReg]; v.IsNumber() {
									if iv := int32(v.Number()); float64(iv) == v.Number() && (iv != 0 || math.Float64bits(v.Number()) == 0) {
										if validateExec {
											ag.active.checkAppend(o)
										}
										heap.ObjectRaw(o).ExtendInts(j + 1)
										heap.ObjectRaw(o).SetInt(j, iv)
										heap.ObjectRaw(o).SetLength(uint32(j + 1))
										continue
									}
								}
							}
						}
						break
					}
					if n := heap.ObjectRaw(o).BoxedElemCount(); uint(j) < uint(n) {
						if !heap.ObjectRaw(o).ElemsShared() && (!heap.ObjectRaw(o).Elem(j).IsHole() ||
							heap.ObjectAllowsDirectElementChanges(o) && !heap.SpaceProtoElemsDirty(&ag.space) && heap.ObjectKind(o) == heap.KindArray && heap.ObjectShape(o) == heap.RealmArrayShape(&ag.active.realm.realmPart)) {
							if v := regs[rhsReg]; v.IsNumber() {
								heap.SetNumber(heap.ObjectRaw(o).ElemRef(j), v.Number())
							} else {
								heap.ObjectRaw(o).SetElem(j, v)
							}
							continue
						}
						break
					} else if j == n && j < heap.ObjectRaw(o).BoxedElemRoom() && !heap.ObjectRaw(o).ElemsShared() && heap.ObjectAllowsDirectElementChanges(o) && !heap.SpaceProtoElemsDirty(&ag.space) &&
						heap.ObjectKind(o) == heap.KindArray && heap.ObjectShape(o) == heap.RealmArrayShape(&ag.active.realm.realmPart) && uint32(j) < heap.ObjectLength(o) {
						if validateExec {
							ag.active.checkObjectAppend(o)
						}
						heap.ObjectRaw(o).ExtendElems(j + 1)
						if v := regs[rhsReg]; v.IsNumber() {
							heap.SetNumber(heap.ObjectRaw(o).ElemRef(j), v.Number())
						} else {
							heap.ObjectRaw(o).SetElem(j, v)
						}
						continue
					}
					if t, ok := heap.ObjectRaw(o).Ext().(*heap.TypedArray); ok && heap.TypedArrayIsNumberStore(t) {
						if typ := t.ElementType(); typ != element.Float16 {
							if x := regs[rhsReg]; x.IsNumber() && !t.IsLengthTracking() && uint(j) < uint(heap.TypedArrayFixedLength(t)) {
								if s := typ.Size(); t.ByteOffset()+heap.TypedArrayFixedLength(t)*s <= len(t.ArrayBuffer().Bytes()) {
									data := t.ArrayBuffer().Bytes()[t.ByteOffset() : t.ByteOffset()+heap.TypedArrayFixedLength(t)*s]
									b, f := data[j*s:], x.Number()
									if typ == element.Float64 {
										bits := math.Float64bits(f)
										_ = b[7]
										b[0] = byte(bits)
										b[1] = byte(bits >> 8)
										b[2] = byte(bits >> 16)
										b[3] = byte(bits >> 24)
										b[4] = byte(bits >> 32)
										b[5] = byte(bits >> 40)
										b[6] = byte(bits >> 48)
										b[7] = byte(bits >> 56)
										if fuse {
											n := &code[pc]
											if heap.HasElem8(len(data), n.B) {
												if y := regs[n.C]; y.IsNumber() {
													bits2 := math.Float64bits(y.Number())
													b2 := data[uint(n.B)*8:]
													_ = b2[7]
													b2[0] = byte(bits2)
													b2[1] = byte(bits2 >> 8)
													b2[2] = byte(bits2 >> 16)
													b2[3] = byte(bits2 >> 24)
													b2[4] = byte(bits2 >> 32)
													b2[5] = byte(bits2 >> 40)
													b2[6] = byte(bits2 >> 48)
													b2[7] = byte(bits2 >> 56)
													pc++
												}
											}
										}
										continue
									} else if typ == element.Float32 {
										bits := math.Float32bits(float32(f))
										_ = b[3]
										b[0] = byte(bits)
										b[1] = byte(bits >> 8)
										b[2] = byte(bits >> 16)
										b[3] = byte(bits >> 24)
										continue
									} else if numconv.InInt64Range(f) {
										if typ == element.Int32 || typ == element.Uint32 {
											u := uint64(int64(f))
											_ = b[3]
											b[0] = byte(u)
											b[1] = byte(u >> 8)
											b[2] = byte(u >> 16)
											b[3] = byte(u >> 24)
											if fuse {
												n := &code[pc]
												if heap.HasElem4(len(data), n.B) {
													if y := regs[n.C]; y.IsNumber() && numconv.InInt64Range(y.Number()) {
														u2 := uint64(int64(y.Number()))
														b2 := data[uint(n.B)*4:]
														_ = b2[3]
														b2[0] = byte(u2)
														b2[1] = byte(u2 >> 8)
														b2[2] = byte(u2 >> 16)
														b2[3] = byte(u2 >> 24)
														pc++
													}
												}
											}
										} else if typ == element.Int8 || typ == element.Uint8 {
											b[0] = byte(int64(f))
										} else if typ == element.Uint8Clamped {
											c := byte(0)
											if f >= 255 {
												c = 255
											} else if f > 0 {
												c = byte(f)
												if r := f - float64(c); r > 0.5 || r == 0.5 && c&1 != 0 {
													c++
												}
											}
											b[0] = c
										} else {
											u := uint64(int64(f))
											_ = b[1]
											b[0] = byte(u)
											b[1] = byte(u >> 8)
										}
										continue
									}
								}
							}
						}
						break
					}
					if j == heap.ObjectRaw(o).BoxedElemCount() && j < heap.ObjectRaw(o).BoxedElemRoom() && heap.ObjectAllowsDirectElementChanges(o) && !heap.SpaceProtoElemsDirty(&ag.space) {
						switch {
						case heap.ObjectKind(o) == heap.KindArray && uint32(j) == heap.ObjectLength(o) && heap.ObjectShape(o) == heap.RealmArrayShape(&ag.active.realm.realmPart):
							if validateExec {
								ag.active.checkAppend(o)
							}
							heap.ObjectRaw(o).ExtendElems(j + 1)
							heap.ObjectRaw(o).SetElem(j, regs[rhsReg])
							heap.ObjectRaw(o).SetLength(uint32(j + 1))
							continue
						case heap.ObjectKind(o) == heap.KindObject && heap.ObjectClass(o) == heap.ClassObject:
							if heap.ObjectShape(o).Proto() == heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicObjectPrototype) {
								if validateExec {
									ag.active.checkObjectAppend(o)
								}
								heap.ObjectRaw(o).ExtendElems(j + 1)
								heap.ObjectRaw(o).SetElem(j, regs[rhsReg])
								continue
							}
						}
					}
				}
			case bytecode.OpLoopIf:
				// The ToBoolean of OpJumpIf. A pending interruption is handled by exec.
				v := regs[i.B]
				t, known := false, true
				if o := heap.ValueRawObject(v); v.IsNumber() {
					t = v.Number() != 0 && v.Number() == v.Number()
				} else if o == nil {
					t = false
				} else if k := heap.ObjectKind(o); k == heap.KindTrue {
					t = true
				} else if k <= heap.KindFalse {
					t = false
				} else if k >= heap.KindObject {
					t = true
				} else if k == heap.KindString {
					t = len(heap.ObjectRawString(o)) != 0
				} else {
					known = false
				}
				if known {
					if !t {
						continue
					}
					if !heap.PollerInterrupted(&ag.space.Poller) {
						pc = int(i.A)
						continue
					}
				}
			case bytecode.OpLoopLt:
				if x, y := regs[i.B], regs[i.C]; x.IsNumber() && y.IsNumber() {
					if !(x.Number() < y.Number()) {
						continue
					}
					if !heap.PollerInterrupted(&ag.space.Poller) {
						pc = int(i.A)
						continue
					}
				}
			case bytecode.OpLoopLe:
				if x, y := regs[i.B], regs[i.C]; x.IsNumber() && y.IsNumber() {
					if !(x.Number() <= y.Number()) {
						continue
					}
					if !heap.PollerInterrupted(&ag.space.Poller) {
						pc = int(i.A)
						continue
					}
				}
			case bytecode.OpLoopGt:
				if x, y := regs[i.B], regs[i.C]; x.IsNumber() && y.IsNumber() {
					if !(x.Number() > y.Number()) {
						continue
					}
					if !heap.PollerInterrupted(&ag.space.Poller) {
						pc = int(i.A)
						continue
					}
				}
			case bytecode.OpLoopGe:
				if x, y := regs[i.B], regs[i.C]; x.IsNumber() && y.IsNumber() {
					if !(x.Number() >= y.Number()) {
						continue
					}
					if !heap.PollerInterrupted(&ag.space.Poller) {
						pc = int(i.A)
						continue
					}
				}
			case bytecode.OpLoopLtK:
				if x := regs[i.B]; x.IsNumber() {
					if !(x.Number() < fp.Consts()[i.C].Number()) {
						continue
					}
					if !heap.PollerInterrupted(&ag.space.Poller) {
						pc = int(i.A)
						continue
					}
				}
			case bytecode.OpLoopLeK:
				if x := regs[i.B]; x.IsNumber() {
					if !(x.Number() <= fp.Consts()[i.C].Number()) {
						continue
					}
					if !heap.PollerInterrupted(&ag.space.Poller) {
						pc = int(i.A)
						continue
					}
				}
			case bytecode.OpLoopGtK:
				if x := regs[i.B]; x.IsNumber() {
					if !(x.Number() > fp.Consts()[i.C].Number()) {
						continue
					}
					if !heap.PollerInterrupted(&ag.space.Poller) {
						pc = int(i.A)
						continue
					}
				}
			case bytecode.OpLoopGeK:
				if x := regs[i.B]; x.IsNumber() {
					if !(x.Number() >= fp.Consts()[i.C].Number()) {
						continue
					}
					if !heap.PollerInterrupted(&ag.space.Poller) {
						pc = int(i.A)
						continue
					}
				}
			case bytecode.OpLoopSEqP:
				if heap.ValueRawObject(regs[i.B]) != primObjects[i.C] {
					continue
				}
				if !heap.PollerInterrupted(&ag.space.Poller) {
					pc = int(i.A)
					continue
				}
			case bytecode.OpLoopSNeP:
				if heap.ValueRawObject(regs[i.B]) == primObjects[i.C] {
					continue
				}
				if !heap.PollerInterrupted(&ag.space.Poller) {
					pc = int(i.A)
					continue
				}
			case bytecode.OpLoopNullish:
				// The kind of an object is read only when it can be an IsHTMLDDA object.
				if x := regs[i.B]; !x.IsNullish() && (i.C == 0 || !ag.madeHTMLDDA || !heap.ValueIsHTMLDDA(x)) {
					continue
				}
				if !heap.PollerInterrupted(&ag.space.Poller) {
					pc = int(i.A)
					continue
				}
			case bytecode.OpLoopNotNullish:
				if x := regs[i.B]; x.IsNullish() || i.C != 0 && ag.madeHTMLDDA && heap.ValueIsHTMLDDA(x) {
					continue
				}
				if !heap.PollerInterrupted(&ag.space.Poller) {
					pc = int(i.A)
					continue
				}
			case bytecode.OpGetPropAdd:
				// OpGetPropAdd + OpAdd/OpAddK/OpInc/OpDec + OpSetProp compound update fast path.
				// Reading all instruction operands up front while code is still in registers keeps
				// amd64 from spilling the code slice pointer at the dispatch loop head.
				a, b, keyIdx := i.A, i.B, i.C
				n := &code[pc]
				nA, nOp, nC := n.A, n.Op, n.C
				n2 := &code[pc+1]
				n2B := n2.B
				if o := heap.ValueRawObject(regs[b]); o != nil {
					s := heap.ObjectShape(o)
					c := &fp.Caches()[keyIdx]
					c2 := &fp.Caches()[n2B]
					if s == c.Shape() && c.Kind() == heap.CacheOwn && s == c2.Shape() && c2.Kind() == heap.CacheOwn && nOp == bytecode.OpAdd {
						if v := heap.ObjectRaw(o).Slot(int(c.Slot())); v.IsNumber() {
							if y := regs[nC]; y.IsNumber() {
								if validateExec {
									ag.active.checkEntryRead(fp, pc-1, regs[b], o, fp.Keys()[keyIdx], c.Entry(s))
									ag.active.checkStoreHit(fp, pc+1, regs[b], fp.Keys()[n2B], o, c2.Slot())
								}
								res := v.Number() + y.Number()
								if nA != a {
									heap.SetNumber(&regs[a], v.Number())
								}
								heap.SetNumber(&regs[nA], res)
								ref := heap.ObjectRaw(o).SlotRef(int(c2.Slot()))
								if c2.Slot() == c.Slot() {
									heap.ValueUpdateNumber(ref, res)
								} else {
									heap.SetNumber(ref, res)
								}
								pc += 2
								continue
							}
						}
					} else if e := c.Entry(s); e != nil && e.Kind() == heap.CacheOwn {
						if v := heap.ObjectRaw(o).Slot(int(e.Slot())); v.IsNumber() {
							if e2 := c2.Entry(s); e2 != nil && e2.Kind() == heap.CacheOwn {
								var dy float64
								ok := true
								if nOp == bytecode.OpAdd {
									if y := regs[nC]; y.IsNumber() {
										dy = y.Number()
									} else {
										ok = false
									}
								} else if nOp == bytecode.OpAddK {
									dy = fp.Consts()[nC].Number()
								} else if nOp == bytecode.OpInc {
									dy = 1
								} else {
									dy = -1
								}
								if ok {
									if validateExec {
										ag.active.checkEntryRead(fp, pc-1, regs[b], o, fp.Keys()[keyIdx], e)
										ag.active.checkStoreHit(fp, pc+1, regs[b], fp.Keys()[n2B], o, e2.Slot())
									}
									res := v.Number() + dy
									if nA != a {
										heap.SetNumber(&regs[a], v.Number())
									}
									heap.SetNumber(&regs[nA], res)
									ref := heap.ObjectRaw(o).SlotRef(int(e2.Slot()))
									if e2.Slot() == e.Slot() {
										heap.ValueUpdateNumber(ref, res)
									} else {
										heap.SetNumber(ref, res)
									}
									pc += 2
									continue
								}
							}
						}
					}
				}
			}
		slow:
			// The fast loop may have pushed or popped stack frames since the last slow dispatch.
			ag.sp = ag.frames[len(ag.frames)-1].top()
			return fp, pc - 1, regs[:len(regs):len(regs)]

		addLoadedIfAdd:
			if code[pc].Op != bytecode.OpAdd {
				continue
			}
		addLoaded:
			// Each instruction that can fuse with an addition checks the hint in its own case,
			// so that its ordinary path branches directly back to dispatch.
			// Read both operands after the first write. The destination can also be the
			// accumulator, or alias a source, an iterator slot or an open upvalue.
			{
				n := &code[pc]
				if x, y := regs[n.B], regs[n.C]; x.IsNumber() && y.IsNumber() {
					if validateExec {
						ag.checkStep(fp, pc, slices.Clip(regs))
					}
					// The accumulator is one of the addends, so it already has the number tag.
					heap.ValueUpdateNumber(&regs[n.A], x.Number()+y.Number())
					pc++
				}
			}
			continue

		loopStep:
			// A backward branch reads the registers after the step, including any aliased inputs.
			// Leave branches that need conversion or interruption handling at their original PC.
			n := &code[pc]
			var taken bool
			switch n.Op {
			case bytecode.OpJump:
				taken = true
			case bytecode.OpLoopIf:
				x := regs[n.B]
				if !x.IsNumber() {
					continue
				}
				taken = x.Number() != 0 && x.Number() == x.Number()
			case bytecode.OpLoopLt, bytecode.OpLoopLe, bytecode.OpLoopGt, bytecode.OpLoopGe,
				bytecode.OpLoopLtK, bytecode.OpLoopLeK, bytecode.OpLoopGtK, bytecode.OpLoopGeK:
				x := regs[n.B]
				if !x.IsNumber() {
					continue
				}
				var y float64
				switch n.Op {
				case bytecode.OpLoopLtK, bytecode.OpLoopLeK, bytecode.OpLoopGtK, bytecode.OpLoopGeK:
					y = fp.Consts()[n.C].Number()
				default:
					v := regs[n.C]
					if !v.IsNumber() {
						continue
					}
					y = v.Number()
				}
				switch n.Op {
				case bytecode.OpLoopLt, bytecode.OpLoopLtK:
					taken = x.Number() < y
				case bytecode.OpLoopLe, bytecode.OpLoopLeK:
					taken = x.Number() <= y
				case bytecode.OpLoopGt, bytecode.OpLoopGtK:
					taken = x.Number() > y
				case bytecode.OpLoopGe, bytecode.OpLoopGeK:
					taken = x.Number() >= y
				}
			default:
				continue
			}
			if validateExec {
				ag.checkStep(fp, pc, slices.Clip(regs))
			}
			pc++
			if taken {
				if heap.PollerInterrupted(&ag.space.Poller) {
					goto slow
				}
				pc = int(n.A)
			}
		}
	}
}
