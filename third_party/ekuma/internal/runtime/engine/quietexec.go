// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"math"
	"slices"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/element"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/shortstrings"
)

func stringToNumberFast(poller poll.Poller, v heap.Value) float64 {
	if n := len(heap.ObjectRawString(heap.ValueRawObject(v))); n > 0 && n <= shortstrings.MaxBytes {
		if f, ok := shortstrings.ParseShortFloat(heap.ValueShortStringBits(v), n); ok {
			return f
		}
	}
	return numconv.StringToNumber(poller, v.String())
}

// fastPrepend reports whether OpPrependK can stay in execFast.
func fastPrepend(x, prefix heap.Value) bool {
	n := prefix.StringByteLength()
	o := heap.ValueRawObject(x)
	if !heap.ObjectIsExclusiveASCII(o) {
		return x.StringByteLength()+n <= shortstrings.MaxBytes &&
			(n == 0 || x.StringByteLength() == 0 || shortstrings.IsASCII(heap.ValueShortStringBits(x)|heap.ValueShortStringBits(prefix)))
	}
	if n == 0 {
		return true
	}
	if n > 16 || !KnownASCII(prefix) {
		return false
	}
	d := heap.DequeBuilder(o)
	return d != nil && n <= d.Start()
}

// execQuiet continues an eligible frame after a non-reentering operation succeeds.
// It returns the unexecuted PC and the next tier action for exec.
func (ag *agent) execQuiet(cx *ExecutionContext, fp *heap.FuncProto, pc int, regs []heap.Value) (int, tierAction) {
	if ag.execTier == execTierSlow {
		return pc, tierRunSlow
	}
	curFr := &ag.frames[len(ag.frames)-1]
	code := fp.Code()
	// execQuiet is entered right after an execQuiet-only operation ran in exec,
	// so the current iteration has already executed one.
	quietOp := true
	// Keep uncommon operations in helpers. A large loop can prevent the
	// compiler from inlining property cache and element lookups here.
	for {
		if validateExec {
			ag.checkStep(fp, pc, slices.Clip(regs))
		}
		i := &code[pc]
		pc++
		switch i.Op {
		case bytecode.OpLoadK:
			regs[i.A] = fp.Consts()[i.B]
		case bytecode.OpLoadInt:
			heap.SetNumber(&regs[i.A], float64(i.B))
		case bytecode.OpLoadUndef:
			regs[i.A] = heap.Undefined
		case bytecode.OpLoadNull:
			regs[i.A] = heap.Null
		case bytecode.OpLoadTrue:
			regs[i.A] = heap.True
		case bytecode.OpLoadFalse:
			regs[i.A] = heap.False
		case bytecode.OpMove:
			regs[i.A] = regs[i.B]
		case bytecode.OpSeal:
			heap.ValueSeal(regs[i.A])
		case bytecode.OpNewObject:
			quietOp = true
			if i.FuseNext() && !heap.PollerInterrupted(&ag.space.Poller) {
				next := &code[pc]
				if src := regs[next.B]; src.IsObject() {
					if clone, ok := heap.RealmCloneOrdinaryObject(cx.realmPart, heap.ValueRawObject(src)); ok {
						regs[i.A] = heap.RawObjectValue(clone)
						pc++
						continue
					}
				}
			}
			if i.B != 0 {
				regs[i.A] = heap.RawObjectValue(heap.RealmNewOrdinaryObjectWithTailRoom(cx.realmPart, int(i.C)))
				continue
			}
			regs[i.A] = heap.RawObjectValue(heap.RealmNewEmptyObjectWithRoom(cx.realmPart, int(i.C)))
		case bytecode.OpCopyProps:
			src := regs[i.B]
			if !src.IsObject() || !heap.ObjectTakeDataProperties(heap.ValueRawObject(regs[i.A]), heap.ValueRawObject(src)) {
				goto retry
			}
			quietOp = true
		case bytecode.OpGetGlobal, bytecode.OpGetGlobalOrUndef:
			c := &fp.Globals()[i.C]
			if c.Holder() == nil || heap.ObjectShape(c.Holder()) != c.Shape() {
				goto retry
			}
			if validateExec {
				cx.checkGlobalHit(fp, pc-1, fp.Keys()[i.B], c, false)
			}
			regs[i.A] = *c.Ref()
		case bytecode.OpSetGlobal, bytecode.OpPutGlobal:
			c := &fp.Globals()[i.C]
			if c.Holder() == nil || heap.ObjectShape(c.Holder()) != c.Shape() {
				goto retry
			}
			if validateExec {
				cx.checkGlobalHit(fp, pc-1, fp.Keys()[i.B], c, true)
			}
			*c.Ref() = regs[i.A]
		case bytecode.OpGetUpval:
			regs[i.A] = heap.ObjectFn(curFr.cl).Upvals()[i.B].Get()
		case bytecode.OpSetUpval:
			heap.ObjectFn(curFr.cl).Upvals()[i.B].Set(regs[i.A])
		case bytecode.OpGetProp, bytecode.OpGetPropChain, bytecode.OpGetPropAdd, bytecode.OpGetMethod, bytecode.OpGetLength:
			v := regs[i.B]
			o := heap.ValueRawObject(v)
			if o == nil {
				goto retry
			}
			if i.Op == bytecode.OpGetLength {
				var n float64
				switch heap.ObjectKind(o) {
				case heap.KindArray:
					n = float64(heap.ObjectLength(o))
				case heap.KindString:
					if heap.ObjectIsKnownASCII(o) {
						n = float64(len(heap.ObjectRawString(o)))
					} else if len(heap.ObjectRawString(o)) <= shortstrings.MaxBytes {
						quietOp = quietOp || !shortstrings.IsASCII(heap.ValueShortStringBits(v))
						n = float64(v.StringLength())
					} else {
						quietOp = true
						n = float64(heap.RealmStringLength(cx.realmPart, v))
					}
				default:
					goto cachedRead
				}
				if validateExec {
					cx.checkLengthHit(fp, pc-1, v, n)
				}
				heap.SetNumber(&regs[i.A], n)
				if i.FuseNext() {
					goto addLoaded
				}
				continue
			}
		cachedRead:
			if v.IsNumber() {
				o = heap.RealmIntrinsic(&cx.realm.realmPart, heap.IntrinsicNumberPrototype)
			}
			e := fp.Caches()[i.C].EntryPoly(heap.ObjectShape(o))
			if e == nil {
				goto retry
			}
			var value heap.Value
			switch {
			case e.Kind() == heap.CacheOwn:
				value = e.OwnValue(o)
			case e.Kind() == heap.CacheProto && e.Epoch() == heap.SpaceProtoEpoch(cx.space):
				value = *e.Ref()
			default:
				goto retry
			}
			if validateExec {
				key := cx.Key(heap.KeyLength)
				if i.Op != bytecode.OpGetLength {
					key = fp.Keys()[i.C]
				}
				cx.checkEntryRead(fp, pc-1, v, o, key, e)
			}
			if i.Op == bytecode.OpGetMethod {
				regs[i.A] = value
				regs[i.A+1] = v
				n := &code[pc]
				if n.Op == bytecode.OpCall && n.B == i.A {
					f := heap.ValueRawObject(value)
					argc := int(n.C)
					first := int(n.B) + 2
					if result, ok := cx.quietCall(curFr, f, v, regs[first:first+argc], pc+1, n.Discard()); ok {
						quietOp = true
						regs[n.A] = result
						pc++
						continue
					}
					// The method read is complete. The call is the next unchecked instruction.
					return pc, tierRunSlow
				}
				continue
			}
			if i.Op == bytecode.OpGetLength {
				// The fast length read checks only the first two cache entries.
				c := &fp.Caches()[i.C]
				if v.IsNumber() || e != c.First() && e != c.Second() {
					quietOp = true
				}
			}
			if i.Op == bytecode.OpGetPropAdd && !quietOp {
				// execFast needs both own slots and numeric operands for the compound update.
				read := fp.Caches()[i.C].Entry(heap.ObjectShape(o))
				write := fp.Caches()[code[pc+1].B].Entry(heap.ObjectShape(o))
				next := &code[pc]
				quietOp = v.IsNumber() || read == nil || read.Kind() != heap.CacheOwn ||
					write == nil || write.Kind() != heap.CacheOwn || !value.IsNumber() ||
					next.Op == bytecode.OpAdd && !regs[next.C].IsNumber()
			}
			regs[i.A] = value
		case bytecode.OpGetIndex, bytecode.OpGetIndexInt:
			j := int64(i.C)
			if i.Op == bytecode.OpGetIndex {
				k := regs[i.C]
				if k.IsNumber() {
					idx := uint32(k.Number())
					if float64(idx) != k.Number() || idx > heap.MaxArrayIndex {
						goto retry
					}
					j = int64(idx)
				} else if k.IsString() {
					quietOp = true
					if idx, ok := heap.ValueKnownArrayIndex(k); ok {
						j = int64(idx)
					} else if n := len(heap.ObjectRawString(heap.ValueRawObject(k))); n > 0 && n <= shortstrings.MaxBytes {
						data := heap.ValueShortStringBits(k)
						if n != 1 && byte(data) == '0' {
							goto retry
						}
						idx, ok := shortstrings.ParseDecimal(data, n)
						if !ok {
							goto retry
						}
						j = int64(idx)
					} else {
						goto retry
					}
				} else {
					goto retry
				}
			}
			v := regs[i.B]
			if v.IsString() {
				if j < 0 || j >= int64(v.StringLength()) {
					goto retry
				}
				if !heap.ObjectIsKnownASCII(heap.ValueRawObject(v)) {
					quietOp = true
				}
				regs[i.A] = cx.UnitString(v.UnitAt(cx, int(j)))
				continue
			}
			if !v.IsObject() {
				goto retry
			}
			if result, ok := heap.Element(heap.ValueRawObject(v), j); ok {
				if !quietOp {
					if t, ok := heap.ObjectTypedArrayState(heap.ValueRawObject(v)); ok {
						quietOp = t.IsLengthTracking() || t.ElementType() >= element.BigInt64 ||
							t.ElementType() == element.Float16 || t.ByteOffset()+heap.TypedArrayFixedLength(t)*t.ElementType().Size() > len(t.ArrayBuffer().Bytes())
					}
				}
				regs[i.A] = result
				if i.FuseNext() && result.IsNumber() && code[pc].Op == bytecode.OpAdd {
					goto addLoaded
				}
				continue
			}
			goto retry
		case bytecode.OpSetIndex, bytecode.OpSetIndexInt:
			j := int64(i.B)
			if i.Op == bytecode.OpSetIndex {
				k := regs[i.B]
				if !k.IsNumber() {
					goto retry
				}
				idx := uint32(k.Number())
				if float64(idx) != k.Number() || idx > heap.MaxArrayIndex {
					goto retry
				}
				j = int64(idx)
			}
			o := heap.ValueRawObject(regs[i.A])
			if o == nil || heap.ObjectKind(o) != heap.KindArray {
				goto retry
			}
			v := regs[i.C]
			quietOp = quietOp || !heap.ObjectCanStoreElementInPlace(o, v)
			// Changing the element storage can poll while copying existing elements.
			curFr.pc = pc
			if o.SetElement(j, v) {
				continue
			}
			if j == int64(heap.ObjectLength(o)) {
				quietOp = quietOp || j != int64(heap.ObjectElemCount(o)) || heap.ObjectElemCount(o) == heap.ObjectElemRoom(o) ||
					!heap.ObjectAllowsDirectElementChanges(o) || heap.SpaceProtoElemsDirty(&ag.space) || heap.ObjectShape(o) != heap.RealmArrayShape(&cx.realm.realmPart)
				if _, ok := heap.RealmAppendElement(cx.realmPart, o, v); ok {
					continue
				}
			}
			goto retry
		case bytecode.OpAdd:
			x, y := regs[i.B], regs[i.C]
			if x.IsNumber() && y.IsNumber() {
				if i.A == i.B {
					heap.ValueUpdateNumber(&regs[i.A], x.Number()+y.Number())
				} else {
					heap.SetNumber(&regs[i.A], x.Number()+y.Number())
				}
				continue
			}
			if heap.ValueIsBigInt64(x) && heap.ValueIsBigInt64(y) && heap.SpaceMaxBigIntResultBits(&ag.space) >= heap.MaxBigInt64Bits {
				if sum, ok := heap.Add64(heap.ValueBigInt64Value(x), heap.ValueBigInt64Value(y)); ok {
					heap.SetBigInt64(&regs[i.A], sum)
					continue
				}
			}
			if x.IsBigInt() && y.IsBigInt() {
				quietOp = true
				curFr.pc = pc
				regs[i.A] = cx.addSubBigInts(x, y, false, i.Accumulate())
				continue
			}
			if result, ok := cx.concatPrimitive(x, y, pc); ok {
				quietOp = true
				regs[i.A] = result
				continue
			}
			goto retry
		case bytecode.OpPrependK:
			x, y := regs[i.A], fp.Consts()[i.B]
			if x.IsString() {
				quietOp = quietOp || i.C != 0 || !fastPrepend(x, y)
				curFr.pc = pc
				if i.C != 0 {
					regs[i.A] = cx.Concat(y, x)
				} else if !heap.ObjectIsExclusive(heap.ValueRawObject(x)) || !cx.prependInPlace(x, y) {
					regs[i.A] = cx.prependString(x, y)
				}
				continue
			}
			if x.IsNumber() && y.StringByteLength() == 0 {
				quietOp = true
				regs[i.A] = heap.RealmNumberToString(cx.realmPart, x.Number())
				continue
			}
			goto retry
		case bytecode.OpConcatK:
			x, suffix := regs[i.B], fp.Consts()[i.C]
			if x.IsString() {
				quietOp = true
				if v, ok := heap.RealmExtendTailASCII(cx.realmPart, heap.ValueRawObject(x), suffix, false); ok {
					regs[i.A] = v
					continue
				}
				curFr.pc = pc
				regs[i.A] = cx.Concat(x, suffix)
				continue
			}
			if x.IsNumber() && suffix.StringByteLength() == 0 {
				if n := x.Number(); n < 0 || n >= 1000 || n != math.Trunc(n) {
					quietOp = true
				}
				regs[i.A] = heap.RealmNumberToString(cx.realmPart, x.Number())
				continue
			}
			goto retry
		case bytecode.OpMulAdd:
			x, y := regs[i.B], regs[i.C]
			if x.IsNumber() && y.IsNumber() {
				prod := float64(x.Number() * y.Number())
				n := &code[pc]
				if n.B == i.A {
					if z := regs[n.C]; z.IsNumber() {
						heap.SetNumber(&regs[n.A], prod+z.Number())
						pc++
						continue
					}
				} else if z := regs[n.B]; z.IsNumber() {
					heap.SetNumber(&regs[n.A], z.Number()+prod)
					pc++
					continue
				}
				heap.SetNumber(&regs[i.A], prod)
				continue
			}
			if heap.ValueIsBigInt64(x) && heap.ValueIsBigInt64(y) && heap.SpaceMaxBigIntResultBits(&ag.space) >= heap.MaxBigInt64Bits {
				if prod, ok := heap.ArithBigInt64(heap.BigIntMul, heap.ValueBigInt64Value(x), heap.ValueBigInt64Value(y)); ok {
					// Leave the addition to its own dispatch, including overflow handling.
					regs[i.A] = prod
					continue
				}
			}
			if x.IsBigInt() {
				if !cx.tryMulAddBigInts(regs, code, pc-1) {
					goto retry
				}
				quietOp = true
				pc++
				continue
			}
			fallthrough
		case bytecode.OpMulSub:
			if i.Op == bytecode.OpMulSub {
				x, y := regs[i.B], regs[i.C]
				if x.IsNumber() && y.IsNumber() {
					prod := float64(x.Number() * y.Number())
					n := &code[pc]
					if z := regs[n.B]; z.IsNumber() {
						heap.SetNumber(&regs[n.A], z.Number()-prod)
						pc++
						continue
					}
					heap.SetNumber(&regs[i.A], prod)
					continue
				}
				if heap.ValueIsBigInt64(x) && heap.ValueIsBigInt64(y) && heap.SpaceMaxBigIntResultBits(&ag.space) >= heap.MaxBigInt64Bits {
					if prod, ok := heap.ArithBigInt64(heap.BigIntMul, heap.ValueBigInt64Value(x), heap.ValueBigInt64Value(y)); ok {
						n := &code[pc]
						if z := regs[n.B]; heap.ValueIsBigInt64(z) {
							if diff, ok := heap.Sub64(heap.ValueBigInt64Value(z), heap.ValueBigInt64Value(prod)); ok {
								heap.SetBigInt64(&regs[n.A], diff)
								pc++
								continue
							}
						}
						regs[i.A] = prod
						continue
					}
				}
				goto retry
			}
			fallthrough
		case bytecode.OpAddK, bytecode.OpSubK, bytecode.OpMulK, bytecode.OpDivK, bytecode.OpModK,
			bytecode.OpSub, bytecode.OpMul, bytecode.OpDiv, bytecode.OpMod:
			x := regs[i.B]
			if !x.IsNumber() {
				if heap.ValueIsBigInt64(x) && ag.quietBigInt64(i, regs) {
					quietOp = quietOp || i.Op == bytecode.OpDiv || i.Op == bytecode.OpMod
					continue
				}
				if (i.Op == bytecode.OpSub || i.Op == bytecode.OpSubK) && x.IsString() {
					quietOp = true
					var y float64
					if i.Op == bytecode.OpSubK {
						y = fp.Consts()[i.C].Number()
					} else {
						v := regs[i.C]
						if v.IsNumber() {
							y = v.Number()
						} else if v.IsString() {
							curFr.pc = pc
							y = stringToNumberFast(cx, v)
						} else {
							goto retry
						}
					}
					curFr.pc = pc
					heap.SetNumber(&regs[i.A], stringToNumberFast(cx, x)-y)
					continue
				}
				goto retry
			}
			var y float64
			switch i.Op {
			case bytecode.OpAddK, bytecode.OpSubK, bytecode.OpMulK, bytecode.OpDivK, bytecode.OpModK:
				y = fp.Consts()[i.C].Number()
			default:
				v := regs[i.C]
				if !v.IsNumber() {
					if i.Op == bytecode.OpSub && v.IsString() {
						quietOp = true
						curFr.pc = pc
						heap.SetNumber(&regs[i.A], x.Number()-stringToNumberFast(cx, v))
						continue
					}
					goto retry
				}
				y = v.Number()
			}
			var result float64
			switch i.Op {
			case bytecode.OpAddK:
				result = x.Number() + y
			case bytecode.OpSub, bytecode.OpSubK:
				result = x.Number() - y
			case bytecode.OpMul, bytecode.OpMulAdd, bytecode.OpMulK:
				result = float64(x.Number() * y)
			case bytecode.OpDiv, bytecode.OpDivK:
				result = x.Number() / y
			default:
				if xi, yi := int32(x.Number()), int32(y); (xi > 0 || math.Float64bits(x.Number()) == 0) && yi > 0 && float64(xi) == x.Number() && float64(yi) == y {
					result = float64(xi % yi)
					break
				}
				result = math.Mod(x.Number(), y)
			}
			heap.SetNumber(&regs[i.A], result)
		case bytecode.OpNeg:
			x := regs[i.B]
			if x.IsNumber() {
				heap.SetNumber(&regs[i.A], -x.Number())
				continue
			}
			if heap.ValueIsBigInt64(x) && heap.SpaceMaxBigIntResultBits(&ag.space) >= heap.MaxBigInt64Bits {
				if xi := heap.ValueBigInt64Value(x); xi != math.MinInt64 {
					quietOp = true
					heap.SetBigInt64(&regs[i.A], -xi)
					continue
				}
			}
			goto retry
		case bytecode.OpBitNot:
			x := regs[i.B]
			if x.IsNumber() {
				if ai, ok := numconv.TruncInt64(x.Number()); ok {
					heap.SetNumber(&regs[i.A], float64(^int32(ai)))
					continue
				}
				goto retry
			}
			if heap.ValueIsBigInt64(x) && heap.SpaceMaxBigIntResultBits(&ag.space) >= heap.MaxBigInt64Bits {
				quietOp = true
				heap.SetBigInt64(&regs[i.A], ^heap.ValueBigInt64Value(x))
				continue
			}
			goto retry
		case bytecode.OpPlus:
			x := regs[i.B]
			if x.IsNumber() {
				regs[i.A] = x
				continue
			}
			if x.IsString() {
				quietOp = true
				curFr.pc = pc
				heap.SetNumber(&regs[i.A], stringToNumberFast(cx, x))
				continue
			}
			goto retry
		case bytecode.OpBitOrK:
			x := regs[i.B]
			if x.IsNumber() {
				if ai, ok := numconv.TruncInt64(x.Number()); ok {
					res := float64(int32(ai) | i.C)
					if i.A == i.B {
						heap.ValueUpdateNumber(&regs[i.A], res)
					} else {
						heap.SetNumber(&regs[i.A], res)
					}
					continue
				}
				goto retry
			}
			if x.IsString() {
				quietOp = true
				if n := len(heap.ObjectRawString(heap.ValueRawObject(x))); n > 0 && n <= shortstrings.MaxBytes {
					if u, ok := shortstrings.ParseDecimal(heap.ValueShortStringBits(x), n); ok {
						heap.SetNumber(&regs[i.A], float64(int32(u)|i.C))
						continue
					}
				}
				curFr.pc = pc
				a := numconv.ToInt32(stringToNumberFast(cx, x))
				heap.SetNumber(&regs[i.A], float64(a|i.C))
				continue
			}
			goto retry
		case bytecode.OpBitAnd, bytecode.OpBitOr, bytecode.OpBitXor, bytecode.OpShl, bytecode.OpShr, bytecode.OpUShr,
			bytecode.OpBitAndK, bytecode.OpShlK, bytecode.OpShrK, bytecode.OpUShrK:
			x := regs[i.B]
			var ai int64
			if !x.IsNumber() {
				if heap.ValueIsBigInt64(x) && ag.quietBigInt64(i, regs) {
					quietOp = true
					continue
				}
				if i.Op == bytecode.OpBitOr && x.IsString() {
					quietOp = true
					var b int32
					v := regs[i.C]
					if v.IsNumber() {
						b = numconv.ToInt32(v.Number())
					} else if v.IsString() {
						curFr.pc = pc
						b = numconv.ToInt32(stringToNumberFast(cx, v))
					} else {
						goto retry
					}
					curFr.pc = pc
					a := numconv.ToInt32(stringToNumberFast(cx, x))
					heap.SetNumber(&regs[i.A], float64(a|b))
					continue
				}
				goto retry
			}
			var ok bool
			if ai, ok = numconv.TruncInt64(x.Number()); !ok {
				goto retry
			}
			var b int32
			switch i.Op {
			case bytecode.OpBitAndK, bytecode.OpShlK, bytecode.OpShrK, bytecode.OpUShrK:
				b = i.C
			default:
				v := regs[i.C]
				if !v.IsNumber() {
					if i.Op == bytecode.OpBitOr && v.IsString() {
						quietOp = true
						curFr.pc = pc
						b := numconv.ToInt32(stringToNumberFast(cx, v))
						heap.SetNumber(&regs[i.A], float64(int32(ai)|b))
						continue
					}
					goto retry
				}
				bi, ok := numconv.TruncInt64(v.Number())
				if !ok {
					goto retry
				}
				b = int32(bi)
			}
			a := int32(ai)
			var result float64
			switch i.Op {
			case bytecode.OpBitAnd, bytecode.OpBitAndK:
				result = float64(a & b)
			case bytecode.OpBitOr:
				result = float64(a | b)
			case bytecode.OpBitXor:
				result = float64(a ^ b)
			case bytecode.OpShl, bytecode.OpShlK:
				result = float64(a << (uint32(b) & 31))
			case bytecode.OpShr, bytecode.OpShrK:
				result = float64(a >> (uint32(b) & 31))
			case bytecode.OpUShr, bytecode.OpUShrK:
				result = float64(uint32(a) >> (uint32(b) & 31))
			}
			heap.SetNumber(&regs[i.A], result)
		case bytecode.OpInc, bytecode.OpDec, bytecode.OpPostInc, bytecode.OpPostDec:
			x := regs[i.B]
			if !x.IsNumber() {
				if heap.ValueIsBigInt64(x) && heap.SpaceMaxBigIntResultBits(&ag.space) >= heap.MaxBigInt64Bits {
					delta := int64(1)
					if i.Op == bytecode.OpDec || i.Op == bytecode.OpPostDec {
						delta = -1
					}
					if s, ok := heap.Add64(heap.ValueBigInt64Value(x), delta); ok {
						quietOp = true
						if i.Op == bytecode.OpPostInc || i.Op == bytecode.OpPostDec {
							regs[i.A] = x
							heap.SetBigInt64(&regs[i.B], s)
						} else {
							heap.SetBigInt64(&regs[i.A], s)
						}
						if i.FuseNext() {
							n := &code[pc]
							switch n.Op {
							case bytecode.OpLoopLt, bytecode.OpLoopLe, bytecode.OpLoopGt, bytecode.OpLoopGe,
								bytecode.OpLoopLtK, bytecode.OpLoopLeK, bytecode.OpLoopGtK, bytecode.OpLoopGeK:
								if validateExec {
									ag.checkStep(fp, pc, slices.Clip(regs))
								}
								i = n
								pc++
								goto loopCompare
							}
						}
						continue
					}
				}
				goto retry
			}
			delta := 1.0
			if i.Op == bytecode.OpDec || i.Op == bytecode.OpPostDec {
				delta = -1
			}
			if i.Op == bytecode.OpPostInc || i.Op == bytecode.OpPostDec {
				if i.A != i.B {
					heap.SetNumber(&regs[i.A], x.Number())
				}
				heap.ValueUpdateNumber(&regs[i.B], x.Number()+delta)
			} else if i.A == i.B {
				heap.ValueUpdateNumber(&regs[i.A], x.Number()+delta)
			} else {
				heap.SetNumber(&regs[i.A], x.Number()+delta)
			}
			if i.FuseNext() {
				n := &code[pc]
				switch n.Op {
				case bytecode.OpLoopLt, bytecode.OpLoopLe, bytecode.OpLoopGt, bytecode.OpLoopGe,
					bytecode.OpLoopLtK, bytecode.OpLoopLeK, bytecode.OpLoopGtK, bytecode.OpLoopGeK:
					if validateExec {
						ag.checkStep(fp, pc, slices.Clip(regs))
					}
					i = n
					pc++
					goto loopCompare
				}
			}
		case bytecode.OpLt, bytecode.OpLe, bytecode.OpGt, bytecode.OpGe:
			x, y := regs[i.B], regs[i.C]
			if x.IsNumber() && y.IsNumber() {
				var r bool
				switch i.Op {
				case bytecode.OpLt:
					r = x.Number() < y.Number()
				case bytecode.OpLe:
					r = x.Number() <= y.Number()
				case bytecode.OpGt:
					r = x.Number() > y.Number()
				case bytecode.OpGe:
					r = x.Number() >= y.Number()
				}
				regs[i.A] = heap.Bool(r)
				continue
			}
			if heap.ValueIsBigInt64(x) && heap.ValueIsBigInt64(y) {
				quietOp = true
				cmp := heap.CompareInt64s(heap.ValueBigInt64Value(x), heap.ValueBigInt64Value(y))
				var r bool
				switch i.Op {
				case bytecode.OpLt:
					r = cmp == heap.CmpLess
				case bytecode.OpLe:
					r = cmp != heap.CmpGreater
				case bytecode.OpGt:
					r = cmp == heap.CmpGreater
				case bytecode.OpGe:
					r = cmp != heap.CmpLess
				}
				regs[i.A] = heap.Bool(r)
				continue
			}
			goto retry
		case bytecode.OpJump:
			if int(i.A) < pc {
				if heap.PollerInterrupted(&ag.space.Poller) {
					goto retry
				}
				pc = int(i.A)
				if !quietOp && ag.execTier == execTierDefault {
					if validateExec {
						ag.enterChecks()
					}
					return pc, tierEnterFast
				}
				quietOp = false
				continue
			}
			pc = int(i.A)
		case bytecode.OpJumpIf, bytecode.OpJumpIfNot, bytecode.OpLoopIf:
			if v := regs[i.B]; v.IsBigInt() || v.IsSymbol() || heap.ValueIsHTMLDDA(v) {
				quietOp = true
			}
			if heap.ToBoolean(regs[i.B]) == (i.Op != bytecode.OpJumpIfNot) {
				target := int(i.A)
				if i.Op == bytecode.OpLoopIf || target < pc {
					if heap.PollerInterrupted(&ag.space.Poller) {
						goto retry
					}
					pc = target
					if !quietOp && ag.execTier == execTierDefault {
						if validateExec {
							ag.enterChecks()
						}
						return pc, tierEnterFast
					}
					quietOp = false
					continue
				}
				pc = target
			}
		case bytecode.OpLoopLt, bytecode.OpLoopLe, bytecode.OpLoopGt, bytecode.OpLoopGe,
			bytecode.OpLoopLtK, bytecode.OpLoopLeK, bytecode.OpLoopGtK, bytecode.OpLoopGeK:
			goto loopCompare
		case bytecode.OpCall, bytecode.OpCallUndef:
			b := int(i.B)
			argc := int(i.C)
			f := heap.ValueRawObject(regs[b])
			this := regs[b+1]
			if i.Op == bytecode.OpCallUndef {
				this = heap.Undefined
			}
			result, ok := cx.quietCall(curFr, f, this, regs[b+2:b+2+argc], pc, i.Discard())
			if !ok {
				goto retry
			}
			quietOp = true
			if i.Op == bytecode.OpCallUndef {
				regs[b+1] = this
			}
			regs[i.A] = result
		case bytecode.OpDeleteProp:
			result, ok := cx.quietDelete(regs[i.B], regs[i.C], i.Strict())
			if !ok {
				goto retry
			}
			quietOp = true
			regs[i.A] = result
		case bytecode.OpToString, bytecode.OpToAddString:
			if x := regs[i.B]; !x.IsUndefined() && heap.ObjectKind(heap.ValueRawObject(x)) == heap.KindString {
				quietOp = true
				regs[i.A] = x
				continue
			}
			goto retry
		case bytecode.OpConcat:
			quietOp = true
			curFr.pc = pc
			regs[i.A] = cx.ConcatStrings(slices.Clip(regs)[i.B : i.B+i.C])
		case bytecode.OpCheckConcat:
			var n int
			for _, p := range regs[i.B : i.B+i.C] {
				nbytes := len(heap.ObjectRawString(heap.ValueRawObject(p)))
				if nbytes > limits.MaxStringLength-n {
					goto retry
				}
				n += nbytes
			}
			quietOp = true
		case bytecode.OpForInNext:
			it := heap.ObjectExtState(heap.ValueRawObject(regs[i.B])).(*forIn)
			if it.obj != nil && it.index < it.indices && heap.ObjectHasElementAt(it.obj, it.index) {
				quietOp = true
				idx := it.index
				it.index++
				regs[i.A] = cx.indexString(idx)
				continue
			}
			goto retry
		case bytecode.OpRequireCoercible:
			if regs[i.A].IsNullish() {
				goto retry
			}
		case bytecode.OpNewArrayK:
			quietOp = true
			regs[i.A] = heap.RawObjectValue(heap.RealmNewArrayOfConstants(cx.realmPart, fp.Consts()[i.B:i.B+i.C]))
		case bytecode.OpGetIterator:
			if i.C == bytecode.IterSync {
				if v := regs[i.B]; !v.IsUndefined() && heap.ObjectKind(heap.ValueRawObject(v)) == heap.KindArray && heap.RealmArrayIterationPlain(cx.realmPart, heap.ValueRawObject(v)) {
					if !heap.ObjectAllowsDirectElementChanges(heap.ValueRawObject(v)) || heap.RealmArrayIterValues(&cx.realm.realmPart) == nil {
						quietOp = true
					}
					regs[i.A] = heap.Number(0)
					regs[i.A+1] = v
					continue
				}
			}
			goto retry
		case bytecode.OpIterNext:
			it := regs[i.B]
			if it.IsUndefined() {
				regs[i.A] = heap.Undefined
				pc = int(i.C)
				continue
			}
			if it.IsNumber() {
				o := heap.ValueRawObject(regs[i.B+1])
				j := uint32(it.Number())
				if j >= heap.ObjectLength(o) {
					regs[i.A] = heap.Undefined
					regs[i.B] = heap.Undefined
					regs[i.B+1] = heap.Undefined
					pc = int(i.C)
					continue
				}
				if e, ok := heap.ObjectElementAt(o, j); ok {
					regs[i.A] = e
					heap.SetNumber(&regs[i.B], float64(j+1))
					if i.FuseNext() && e.IsNumber() {
						goto addLoaded
					}
					continue
				}
			}
			goto retry
		case bytecode.OpIterElision:
			it := regs[i.A]
			if it.IsUndefined() {
				continue
			}
			if it.IsNumber() {
				o := heap.ValueRawObject(regs[i.A+1])
				j := uint32(it.Number())
				if j >= heap.ObjectLength(o) {
					regs[i.A] = heap.Undefined
					regs[i.A+1] = heap.Undefined
					continue
				}
				if _, ok := heap.ObjectElementAt(o, j); ok {
					heap.SetNumber(&regs[i.A], float64(j+1))
					continue
				}
			}
			goto retry
		case bytecode.OpIterRest:
			a, ok := cx.quietIterRest(curFr, pc, regs[i.B], regs[i.B+1])
			if !ok {
				goto retry
			}
			quietOp = true
			regs[i.B] = heap.Undefined
			regs[i.B+1] = heap.Undefined
			regs[i.A] = heap.RawObjectValue(a)
		case bytecode.OpIterClose:
			if !regs[i.A].IsUndefined() {
				goto retry
			}
		case bytecode.OpRegExpArg:
			site := &fp.RegExps()[i.B]
			if site.State() == nil {
				goto retry
			}
			quietOp = true
			cx.lendRegExpLiteral(slices.Clip(regs), i.A, i.C, site)
		case bytecode.OpRegExpMethod:
			site := &fp.RegExps()[i.B]
			if site.State() == nil {
				goto retry
			}
			m, o, ok := cx.regExpLiteralMethodFast(site, fp.Keys()[i.C], &fp.Caches()[i.C])
			if !ok {
				goto retry
			}
			quietOp = true
			regs[i.A], regs[i.A+1] = m, heap.RawObjectValue(o)
		default:
			if i.Op.InExecFast() && ag.execTier == execTierDefault {
				if validateExec {
					ag.enterChecks()
				}
				return pc - 1, tierEnterFast
			}
			goto retry
		}
		continue
	addLoaded:
		// The fused addition reads the number just loaded and the accumulator.
		// Read both after the load in case the registers alias.
		{
			n := &code[pc]
			if regs[n.A].IsNumber() {
				if validateExec {
					ag.checkStep(fp, pc, slices.Clip(regs))
				}
				heap.ValueUpdateNumber(&regs[n.A], regs[n.B].Number()+regs[n.C].Number())
				pc++
			}
		}
		continue
	loopCompare:
		{
			x := regs[i.B]
			if !x.IsNumber() {
				if heap.ValueIsBigInt64(x) {
					switch i.Op {
					case bytecode.OpLoopLt, bytecode.OpLoopLe, bytecode.OpLoopGt, bytecode.OpLoopGe:
						if v := regs[i.C]; heap.ValueIsBigInt64(v) {
							quietOp = true
							cmp := heap.CompareInt64s(heap.ValueBigInt64Value(x), heap.ValueBigInt64Value(v))
							var taken bool
							switch i.Op {
							case bytecode.OpLoopLt:
								taken = cmp == heap.CmpLess
							case bytecode.OpLoopLe:
								taken = cmp != heap.CmpGreater
							case bytecode.OpLoopGt:
								taken = cmp == heap.CmpGreater
							case bytecode.OpLoopGe:
								taken = cmp != heap.CmpLess
							}
							if taken {
								if heap.PollerInterrupted(&ag.space.Poller) {
									goto retry
								}
								pc = int(i.A)
								quietOp = false
							}
							continue
						}
					}
				}
				goto retry
			}
			var y float64
			switch i.Op {
			case bytecode.OpLoopLtK, bytecode.OpLoopLeK, bytecode.OpLoopGtK, bytecode.OpLoopGeK:
				y = fp.Consts()[i.C].Number()
			default:
				v := regs[i.C]
				if !v.IsNumber() {
					goto retry
				}
				y = v.Number()
			}
			var taken bool
			switch i.Op {
			case bytecode.OpLoopLt, bytecode.OpLoopLtK:
				taken = x.Number() < y
			case bytecode.OpLoopLe, bytecode.OpLoopLeK:
				taken = x.Number() <= y
			case bytecode.OpLoopGt, bytecode.OpLoopGtK:
				taken = x.Number() > y
			case bytecode.OpLoopGe, bytecode.OpLoopGeK:
				taken = x.Number() >= y
			}
			if taken {
				if heap.PollerInterrupted(&ag.space.Poller) {
					goto retry
				}
				pc = int(i.A)
				if !quietOp && ag.execTier == execTierDefault {
					if validateExec {
						ag.enterChecks()
					}
					return pc, tierEnterFast
				}
				quietOp = false
			}
		}
		continue
	retry:
		if validateExec {
			ag.enterChecks()
		}
		return pc - 1, tierRunSlow
	}
}

// quietDelete handles deletion on ordinary objects without calling user code.
func (cx *ExecutionContext) quietDelete(v, key heap.Value, strict bool) (heap.Value, bool) {
	if !v.IsObject() || heap.ObjectIsExotic(heap.ValueRawObject(v)) {
		return heap.Value{}, false
	}
	o := heap.ValueRawObject(v)
	if key.IsNumber() {
		idx := uint32(key.Number())
		if float64(idx) != key.Number() || idx > heap.MaxArrayIndex || !heap.ObjectIsPlainIndexedDeleteTarget(o) {
			return heap.Value{}, false
		}
		if heap.ObjectHasElementAt(o, idx) && !heap.RealmDeleteElement(cx.realmPart, o, idx) {
			return heap.Value{}, false
		}
		return heap.True, true
	}
	if !key.IsString() || !heap.ObjectIsInterned(heap.ValueRawObject(key)) {
		return heap.Value{}, false
	}
	if _, isIdx := heap.ObjectArrayIndex(heap.ValueRawObject(key)); isIdx {
		return heap.Value{}, false
	}
	deleted, handled := heap.SpaceDeletePlainNamed(cx.space, o, heap.ValueRawObject(key))
	if !handled || !deleted && strict {
		return heap.Value{}, false
	}
	return heap.Bool(deleted), true
}

func (cx *ExecutionContext) quietIterRest(fr *frame, pc int, it, array heap.Value) (*heap.Object, bool) {
	if heap.PollerInterrupted(&cx.space.Poller) {
		return nil, false
	}
	if it.IsUndefined() {
		return cx.NewArray(nil), true
	}
	if !it.IsNumber() {
		return nil, false
	}
	o := heap.ValueRawObject(array)
	j := uint32(it.Number())
	if uint64(heap.ObjectLength(o)) > uint64(j)+poll.Interval {
		fr.pc = pc
	}
	return heap.RealmNewArraySlice(cx.realmPart, o, j)
}

// quietBigInt64 handles a binary instruction whose left operand is an inline BigInt.
func (ag *agent) quietBigInt64(i *bytecode.Instr, regs []heap.Value) bool {
	// Only register forms have a BigInt operation. Other forms use C as an immediate.
	op, ok := bigIntOp(i.Op)
	if !ok || heap.SpaceMaxBigIntResultBits(&ag.space) < heap.MaxBigInt64Bits || !heap.ValueIsBigInt64(regs[i.C]) {
		return false
	}
	result, ok := heap.ArithBigInt64(op, heap.ValueBigInt64Value(regs[i.B]), heap.ValueBigInt64Value(regs[i.C]))
	if ok {
		regs[i.A] = result
	}
	return ok
}

// quietCall runs a fixed-arity native kernel on arguments already in place.
func (cx *ExecutionContext) quietCall(fr *frame, f *heap.Object, this heap.Value, args []heap.Value, pc int, discard bool) (heap.Value, bool) {
	if len(args) > 2 || f == nil || heap.ObjectFn(f) == nil || heap.PollerInterrupted(&cx.space.Poller) {
		return heap.Value{}, false
	}
	if len(args) == 0 && this.IsNumber() && f == heap.RealmIntrinsic(&cx.realm.realmPart, heap.IntrinsicNumberPrototypeToString) {
		return heap.RealmNumberToString(cx.realmPart, this.Number()), true
	}
	info := heap.ObjectFn(f).Info()
	if info == nil {
		return heap.Value{}, false
	}
	if cx.disableQuietKernels || !info.Native().HasFast() {
		if len(args) == 2 && f == heap.RealmIntrinsic(&cx.realm.realmPart, heap.IntrinsicFunctionPrototypeApply) && !this.IsUndefined() && heap.ValueRawObject(this) == heap.RealmIntrinsic(&cx.realm.realmPart, heap.IntrinsicStringPrototypeConcat) {
			arg0, arg1 := args[0], args[1]
			if arg0.IsString() && arg1.IsObject() && heap.ObjectElemCount(heap.ValueRawObject(arg1)) <= MaxCallArgs {
				fr.pc = pc
				if v, ok := heap.RealmConcatASCIIStringsFromArray(cx.realmPart, arg0, heap.ValueRawObject(arg1)); ok {
					return v, true
				}
			}
		}
		return heap.Value{}, false
	}
	if info.Realm() != cx.realmPart || info.Extremum() != extremumNone ||
		f == heap.RealmIntrinsic(&cx.realm.realmPart, heap.IntrinsicArrayPrototypePush) || f == heap.RealmIntrinsic(&cx.realm.realmPart, heap.IntrinsicArrayPrototypePop) {
		return heap.Value{}, false
	}
	k := nativeFastOf(info.Native())
	if k.contract.Frame != FrameUnobservable || (k.contract.Pace != PaceShort && k.contract.Pace != PacePolled) {
		return heap.Value{}, false
	}
	// A polled kernel needs the continuation PC of the call itself.
	fr.pc = pc
	switch len(args) {
	case 0:
		if k.method0 != nil {
			return k.method0(cx.quietDiscard(discard), this)
		}
	case 1:
		x := args[0]
		if k.number1 != nil && x.IsNumber() {
			return heap.Number(k.number1(x.Number())), true
		}
		if k.method1 != nil {
			return k.method1(cx.quietDiscard(discard), this, x)
		}
	case 2:
		x, y := args[0], args[1]
		if k.number2 != nil && x.IsNumber() && y.IsNumber() {
			return heap.Number(k.number2(x.Number(), y.Number())), true
		}
		if k.method2 != nil {
			return k.method2(cx.quietDiscard(discard), this, x, y)
		}
	}
	return heap.Value{}, false
}

// concatPrimitive concatenates two strings or formats a number next to an empty string.
func (cx *ExecutionContext) concatPrimitive(x, y heap.Value, pc int) (heap.Value, bool) {
	if x.IsString() {
		if y.IsString() {
			if v, ok := heap.RealmExtendTailASCII(cx.realmPart, heap.ValueRawObject(x), y, false); ok {
				return v, true
			}
			// A concatenation that exceeds the string length limit throws at this instruction.
			cx.frames[len(cx.frames)-1].pc = pc
			return cx.Concat(x, y), true
		}
		if y.IsNumber() && x.StringByteLength() == 0 {
			return heap.RealmNumberToString(cx.realmPart, y.Number()), true
		}
	}
	if x.IsNumber() && y.IsString() && y.StringByteLength() == 0 {
		return heap.RealmNumberToString(cx.realmPart, x.Number()), true
	}
	return heap.Value{}, false
}
