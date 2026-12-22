// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"math"
	"slices"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/runtime/quiet"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

const (
	execTierDefault uint8 = iota
	execTierQuiet
	execTierSlow
)

type tierAction uint8

const (
	tierRunSlow tierAction = iota
	tierEnterFast
)

// exec is the interpreter loop. See run.
func (ag *agent) exec(stop int) (result heap.Value, status execStatus) {
	defer func() {
		if r := recover(); r != nil {
			if r != any(errThrow) {
				panic(r)
			}
			if len(ag.frames) > stop {
				ag.sp = ag.frames[len(ag.frames)-1].top()
			}
			status = execPanic
		}
	}()

	fr := &ag.frames[len(ag.frames)-1]
	fp := fr.fp
	pc := fr.pc
	// The active context is that of the running frame wherever exec reads it. runFrame installs it.
	if validateExec {
		ag.enterChecks()
	}
	regs := fr.registers(ag.stack)
	enterQuiet := false

	for {
		if enterQuiet {
			enterQuiet = false
			if ag.execTier != execTierSlow {
				var action tierAction
				pc, action = ag.execQuiet(ag.active, fp, pc, regs)
				if action == tierEnterFast {
					fp, pc, regs = ag.execFast(stop, fp, pc, regs)
				} else if validateExec {
					ag.checkStep(fp, pc, slices.Clip(regs))
				}
			} else if validateExec {
				ag.checkStep(fp, pc, slices.Clip(regs))
			}
		} else {
			switch ag.execTier {
			case execTierDefault:
				fp, pc, regs = ag.execFast(stop, fp, pc, regs)
			case execTierQuiet:
				pc, _ = ag.execQuiet(ag.active, fp, pc, regs)
				if validateExec {
					ag.checkStep(fp, pc, slices.Clip(regs))
				}
			default:
				if validateExec {
					ag.checkStep(fp, pc, slices.Clip(regs))
				}
			}
		}
		i := &fp.Code()[pc]
		pc++

		// The state of a call in preparation, shared by every instruction that ends in a call.
		var (
			f              *heap.Object
			callThis       heap.Value
			firstArgReg    int
			argBase        int
			argc           int
			ret            int32
			isNew          bool
			newTarget      *heap.Object
			methodDeclined bool
		)

		// Slow property operations take their operands by value across reentry.
		var receiver, key, rhs heap.Value
		var setter, name *heap.Object
		var site *heap.PropCache

		// Every instruction that the fast paths above leave, in full.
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
		case bytecode.OpLoadTDZ:
			regs[i.A] = tdz
		case bytecode.OpMove:
			regs[i.A] = regs[i.B]
		case bytecode.OpSeal:
			if o := heap.ValueRawObject(regs[i.A]); o != nil && (heap.ObjectKind(o) == heap.KindString || heap.ObjectKind(o) == heap.KindBigInt) && heap.ObjectIsExclusive(o) {
				heap.ObjectShare(o)
			}
		case bytecode.OpGetUpval:
			regs[i.A] = heap.ObjectFn(ag.frames[len(ag.frames)-1].cl).Upvals()[i.B].Get()
		case bytecode.OpSetUpval:
			heap.ObjectFn(ag.frames[len(ag.frames)-1].cl).Upvals()[i.B].Set(regs[i.A])
		case bytecode.OpGetUpvalChecked:
			v := heap.ObjectFn(ag.frames[len(ag.frames)-1].cl).Upvals()[i.B].Get()
			if heap.ValueRawObject(v) == tdzObject {
				ag.frames[len(ag.frames)-1].pc = pc
				ag.active.throwTDZ(fp.Keys()[i.C])
			}
			regs[i.A] = v
		case bytecode.OpIncUpval, bytecode.OpDecUpval:
			fr := &ag.frames[len(ag.frames)-1]
			u := heap.ObjectFn(fr.cl).Upvals()[i.A]
			x := u.Get()
			fr.pc = pc
			if heap.ValueRawObject(x) == tdzObject {
				ag.active.throwTDZ(fp.Keys()[i.B])
			}
			d := int64(1)
			if i.Op == bytecode.OpDecUpval {
				d = -1
			}
			v := ag.active.step(x, d)
			regs = ag.reload(regs, ag.frameBase(), fp)
			// Coercion can move the stack and repoint the upvalue.
			u.Set(v)
		case bytecode.OpCheckTDZ:
			if heap.ValueRawObject(regs[i.A]) == tdzObject {
				ag.frames[len(ag.frames)-1].pc = pc
				ag.active.throwTDZ(fp.Keys()[i.B])
			}
		case bytecode.OpThrowConstAssign:
			ag.frames[len(ag.frames)-1].pc = pc
			ag.active.ThrowTypeError("assignment to constant variable '" + wtf8.DisplayUTF8(heap.ObjectRawString(fp.Keys()[i.A])) + "'")
		case bytecode.OpThrowError:
			ag.frames[len(ag.frames)-1].pc = pc
			// Error text is an interned constant.
			ag.active.throwError(thrownErrorKinds[i.A], wtf8.DisplayUTF8(heap.ObjectRawString(heap.ValueRawObject(fp.Consts()[i.B]))))

		case bytecode.OpGetGlobal, bytecode.OpGetGlobalOrUndef:
			goto readProperty
		case bytecode.OpSetGlobal, bytecode.OpPutGlobal:
			rhs = regs[i.A]
			goto writeProperty
		case bytecode.OpCopyPropToGlobal, bytecode.OpResolveGlobal:
			goto readProperty
		case bytecode.OpDeclareGlobalVar:
			ag.frames[len(ag.frames)-1].pc = pc
			var fn heap.Value
			if i.C >= 0 {
				fn = regs[i.C]
			}
			ag.active.declareGlobalVar(fp.Keys()[i.A], int(i.B), fn)
		case bytecode.OpDeclareGlobalLex:
			ag.frames[len(ag.frames)-1].pc = pc
			ag.active.declareGlobalLex(fp.Keys()[i.A], i.B != 0)
		case bytecode.OpInitGlobalLex:
			ag.active.initGlobalLex(fp.Keys()[i.B], regs[i.A])
		case bytecode.OpCheckGlobalDecl:
			ag.frames[len(ag.frames)-1].pc = pc
			ag.active.checkGlobalDecl(fp.Keys()[i.A], int(i.B))
		case bytecode.OpDeclareAnnexB:
			ag.frames[len(ag.frames)-1].pc = pc
			regs[i.A] = heap.Bool(ag.active.declareGlobalAnnexB(fp.Keys()[i.B], int(i.C)))

		case bytecode.OpCloseUpvals:
			ag.closeFrameUpvals(&ag.frames[len(ag.frames)-1], int(i.A))
		case bytecode.OpClosure:
			p := fp.Protos()[i.B]
			o, copies := heap.NewClosure(p)
			fn := heap.ObjectFn(o)
			heap.ObjectRaw(o).SetShape(heap.RealmFunctionShape(&ag.active.realm.realmPart))
			if p.IsGenerator() || p.IsAsync() {
				heap.ObjectRaw(o).SetShape(heap.RealmFunctionShapeFor(ag.active.realmPart, ag.active.contextOf(p.Realm()).Intrinsic(p.ClosurePrototypeIntrinsic())))
			}
			cur := &ag.frames[len(ag.frames)-1]
			fnUpvals := fn.Upvals()
			for j, d := range p.Upvals {
				switch {
				case !d.Local:
					fnUpvals[j] = heap.ObjectFn(cur.cl).Upvals()[d.Index]
				case d.ByValue:
					u := &copies[0]
					copies = copies[1:]
					u.InitClosed(regs[d.Index])
					fnUpvals[j] = u
				default:
					fnUpvals[j] = ag.captureRegister(cur, int(d.Index))
				}
			}
			regs[i.A] = heap.RawObjectValue(o)

		case bytecode.OpLoadThis:
			regs[i.A] = ag.frames[len(ag.frames)-1].this
		case bytecode.OpLoadThisSloppy:
			t := ag.frames[len(ag.frames)-1].this
			if !t.IsObject() {
				if t.IsNullish() {
					t = heap.RawObjectValue(heap.RealmGlobalThis(&ag.active.realm.realmPart))
				} else {
					t = heap.RawObjectValue(ag.active.ToObject(t))
				}
			}
			regs[i.A] = t
		case bytecode.OpLoadCallee:
			regs[i.A] = heap.RawObjectValue(ag.frames[len(ag.frames)-1].cl)
		case bytecode.OpLoadNewTarget:
			if nt := ag.frames[len(ag.frames)-1].newTarget; nt != nil {
				regs[i.A] = heap.RawObjectValue(nt)
			} else {
				regs[i.A] = heap.Undefined
			}
		case bytecode.OpLoadHome:
			if h := heap.ObjectFn(ag.frames[len(ag.frames)-1].cl).Home(); h != nil {
				regs[i.A] = heap.RawObjectValue(h)
			} else {
				regs[i.A] = heap.Undefined
			}
		case bytecode.OpArguments:
			cur := &ag.frames[len(ag.frames)-1]
			regs[i.A] = heap.RawObjectValue(ag.active.newArguments(cur, i.B != 0))
		case bytecode.OpRestArgs:
			cur := &ag.frames[len(ag.frames)-1]
			var rest *heap.Object
			if int(i.B) < cur.argc {
				rest = ag.active.restArray(cur, int(i.B))
			} else {
				rest = ag.active.NewArray(nil)
			}
			regs[i.A] = heap.RawObjectValue(rest)
		case bytecode.OpGetArgsLength, bytecode.OpGetArgsIndex, bytecode.OpGetArgsIndexInt:
			receiver = regs[i.B]
			if receiver.IsUndefined() {
				// A prototype getter must see the arguments object shared by later reads.
				ag.frames[len(ag.frames)-1].pc = pc
				receiver = ag.active.forwardedArguments(i.B)
			}
			switch i.Op {
			case bytecode.OpGetArgsLength:
				name, site = ag.Key(heap.KeyLength), &fp.Caches()[i.C]
			case bytecode.OpGetArgsIndex:
				key = regs[i.C]
			}
			goto readProperty

		case bytecode.OpGetMethod:
			// The this value is in place before a getter runs.
			regs[i.A+1] = regs[i.B]
			fallthrough
		case bytecode.OpGetProp, bytecode.OpGetPropChain, bytecode.OpGetPropAdd:
			// Data properties in the cache take the fast path above. After an OpGetPropChain
			// that ends up here, the next instruction runs on its own.
			v := regs[i.B]
			c := &fp.Caches()[i.C]
			o := heap.ValueRawObject(v)
			if v.IsNumber() {
				// getNamed starts at Number.prototype for a number. Its own slot
				// stays valid for its shape, and the method receives v as this.
				o = heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicNumberPrototype)
				if c.Kind() == heap.CacheOwn && c.Shape() == heap.ObjectShape(o) {
					if validateExec {
						ag.active.checkEntryRead(fp, pc-1, v, o, fp.Keys()[i.C], c.First())
					}
					regs[i.A] = heap.ObjectRaw(o).Slot(int(c.Slot()))
					continue
				}
			}
			if o != nil {
				if e := c.Entry(heap.ObjectShape(o)); e != nil {
					if e.Kind() == heap.CacheGetter && e.Epoch() == heap.SpaceProtoEpoch(&ag.space) {
						if validateExec {
							ag.active.checkGetterHit(fp, pc-1, v, fp.Keys()[i.C], e.Holder())
						}
						f, callThis, argc, ret = e.Holder(), v, 0, i.A
						goto callAbove
					}
					if e.Kind() == heap.CacheOwnGetter {
						if validateExec {
							ag.active.checkOwnGetterHit(fp, pc-1, v, fp.Keys()[i.C], o, e.Slot())
						}
						g := heap.ObjectAccessorAt(o, e.Slot()).Getter()
						if g == nil {
							regs[i.A] = heap.Undefined
							continue
						}
						f, callThis, argc, ret = g, v, 0, i.A
						goto callAbove
					}
				}
			}
			receiver, name, site = v, fp.Keys()[i.C], c
			goto readProperty
		case bytecode.OpSetProp:
			v := regs[i.A]
			c := &fp.Caches()[i.B]
			if o := heap.ValueRawObject(v); o != nil {
				if e := c.Entry(heap.ObjectShape(o)); e != nil {
					switch e.Kind() {
					case heap.CacheAdd:
						if heap.ObjectHasProperties(o) && e.Epoch() == heap.SpaceProtoEpoch(&ag.space) && !heap.ObjectIsProto(o) {
							if validateExec {
								ag.active.checkAddHit(fp, pc-1, o, fp.Keys()[i.B], e.Next())
							}
							e.AddTo(o, regs[i.C])
							continue
						}
					case heap.CacheSetter:
						if e.Epoch() == heap.SpaceProtoEpoch(&ag.space) {
							if validateExec {
								ag.active.checkSetterHit(fp, pc-1, v, fp.Keys()[i.B], e.Holder())
							}
							setter, receiver, rhs = e.Holder(), v, regs[i.C]
							goto writeProperty
						}
					}
				}
				// A store to the length of a plain array of a number that is a length no
				// greater than the current one runs no code, but a long truncation polls.
				// The kind turns most other receivers away with one load.
				if heap.ObjectKind(o) == heap.KindArray && heap.ObjectShape(o) == heap.RealmArrayShape(&ag.active.realm.realmPart) && fp.Keys()[i.B] == ag.Key(heap.KeyLength) {
					// NaN fails the comparison.
					if k := regs[i.C]; k.IsNumber() && k.Number() >= 0 && k.Number() <= float64(heap.ObjectLength(o)) && float64(uint32(k.Number())) == k.Number() {
						ag.frames[len(ag.frames)-1].pc = pc
						if ag.active.truncateArray(o, uint32(k.Number())) {
							continue
						}
					}
				}
			}
			receiver, name, rhs, site = v, fp.Keys()[i.B], regs[i.C], c
			goto writeProperty
		case bytecode.OpGetLength:
			v := regs[i.B]
			if v.IsString() {
				n := float64(heap.RealmStringLength(ag.active.realmPart, v))
				if validateExec {
					ag.active.checkLengthHit(fp, pc-1, v, n)
				}
				heap.SetNumber(&regs[i.A], n)
				enterQuiet = true
				continue
			}
			receiver, name, site = v, ag.Key(heap.KeyLength), &fp.Caches()[i.C]
			goto readProperty
		case bytecode.OpGetIndex:
			receiver, key = regs[i.B], regs[i.C]
			goto readProperty
		case bytecode.OpGetIndexInt:
			receiver = regs[i.B]
			goto readProperty
		case bytecode.OpSetIndex, bytecode.OpSetIndexInt:
			v, k := regs[i.A], heap.Value{}
			if i.Op == bytecode.OpSetIndex {
				k = regs[i.B]
			} else {
				k = heap.Number(float64(i.B))
			}
			if o := heap.ValueRawObject(v); o != nil && k.IsNumber() {
				if j := int(k.Number()); j == heap.ObjectElemCount(o) && float64(j) == k.Number() && heap.ObjectAllowsDirectElementChanges(o) {
					if heap.ObjectKind(o) == heap.KindArray && uint32(j) == heap.ObjectLength(o) && heap.ObjectShape(o) == heap.RealmArrayShape(&ag.active.realm.realmPart) && heap.RealmArrayProtoPlain(ag.active.realmPart) {
						// Appending to a plain array, as in the first switch.
						if validateExec {
							ag.active.checkAppend(o)
						}
						ag.frames[len(ag.frames)-1].pc = pc
						// The elements may not fit in boxed heap.
						if heap.ObjectAppendElem(o, regs[i.C]) {
							heap.ObjectRaw(o).SetLength(heap.ObjectLength(o) + 1)
							continue
						}
					}
					if heap.ObjectKind(o) == heap.KindObject && heap.ObjectClass(o) == heap.ClassObject && uint(j) <= heap.MaxArrayIndex && heap.RealmNewObjectElementsPlain(ag.active.realmPart, o) {
						if validateExec {
							ag.active.checkObjectAppend(o)
						}
						ag.frames[len(ag.frames)-1].pc = pc
						if heap.ObjectAppendElem(o, regs[i.C]) {
							continue
						}
					}
				}
			}
			receiver, key, rhs = v, k, regs[i.C]
			goto writeProperty
		case bytecode.OpSuperBase:
			ag.frames[len(ag.frames)-1].pc = pc
			regs[i.A] = ag.active.superBase(regs[i.B])
		case bytecode.OpGetSuper:
			ag.frames[len(ag.frames)-1].pc = pc + 1
			ext := fp.Code()[pc]
			pc++
			if ext.B == 0 {
				v, _ := ag.active.getSuper(ag.active.superBase(regs[ext.A]), regs[i.C], regs[i.B])
				regs = ag.reload(regs, ag.frameBase(), fp)
				regs[i.A] = v
				continue
			}
			v, key := ag.active.getSuper(regs[ext.A], regs[i.C], regs[i.B])
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.C] = ag.active.KeyValue(key)
			regs[i.A] = v
		case bytecode.OpSetSuper:
			ag.frames[len(ag.frames)-1].pc = pc + 1
			superBase := regs[fp.Code()[pc].A]
			pc++
			ag.active.setSuper(superBase, regs[i.B], regs[i.C], regs[i.A], i.Strict())
			regs = ag.reload(regs, ag.frameBase(), fp)
		case bytecode.OpDeleteProp:
			ag.frames[len(ag.frames)-1].pc = pc
			v := ag.active.deleteValue(regs[i.B], regs[i.C], i.Strict())
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = v
			enterQuiet = true
		case bytecode.OpIn:
			ag.frames[len(ag.frames)-1].pc = pc
			o := regs[i.B]
			if !o.IsObject() {
				ag.active.ThrowTypeError("cannot use 'in' operator to search for a key in a non-object")
			}
			var r bool
			if k := ag.active.QueryKey(regs[i.C]); k.Missing() {
				r = ag.active.queryMissing(heap.ValueRawObject(o), k)
			} else {
				r = ag.active.HasProperty(heap.ValueRawObject(o), heap.PropKey(k))
			}
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = heap.Bool(r)
		case bytecode.OpInstanceof:
			site := &fp.Caches()[fp.Code()[pc].A]
			pc++
			ag.frames[len(ag.frames)-1].pc = pc
			r := ag.active.instanceOf(regs[i.B], regs[i.C], site)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = heap.Bool(r)
		case bytecode.OpHasPrivate:
			ag.frames[len(ag.frames)-1].pc = pc
			o := regs[i.B]
			if !o.IsObject() {
				ag.active.ThrowTypeError("cannot use 'in' operator to search for a private field in a non-object")
			}
			regs[i.A] = heap.Bool(ag.active.hasPrivate(heap.ValueRawObject(o), heap.ValueRawObject(regs[i.C])))
		case bytecode.OpGetPrivate:
			v := regs[i.B]
			ag.frames[len(ag.frames)-1].pc = pc
			val, getter := ag.active.getPrivate(v, heap.ValueRawObject(regs[i.C]))
			if getter != nil {
				f, callThis, argc, ret = getter, v, 0, i.A
				goto callAbove
			}
			regs[i.A] = val
		case bytecode.OpSetPrivate:
			v := regs[i.A]
			ag.frames[len(ag.frames)-1].pc = pc
			if setter := ag.active.setPrivate(v, heap.ValueRawObject(regs[i.B]), regs[i.C]); setter != nil {
				val := regs[i.C]
				argBase = ag.frames[len(ag.frames)-1].top()
				if !ag.hasStack(argBase + 1) {
					ag.growStack(argBase + 1)
				}
				ag.stack[argBase] = val
				regs = ag.reload(regs, ag.frameBase(), fp)
				f, callThis, argc, ret, isNew, newTarget = setter, v, 1, int32(fp.Nregs()), false, nil
				goto call
			}
		case bytecode.OpToPropertyKey:
			v := regs[i.B]
			// The read and the write of a compound assignment convert an index alike.
			if !v.IsUndefined() && (heap.ObjectKind(heap.ValueRawObject(v)) == heap.KindString || heap.ObjectKind(heap.ValueRawObject(v)) == heap.KindSymbol) || v.IsNumber() && i.C >= 0 && float64(uint32(v.Number())) == v.Number() {
				regs[i.A] = v
				continue
			}
			ag.frames[len(ag.frames)-1].pc = pc
			if i.C >= 0 {
				if b := regs[i.C]; b.IsNullish() {
					ag.active.ThrowTypeError("cannot read properties of " + ag.DisplayString(b) + " (reading '" + ag.DisplayString(v) + "')")
				}
			}
			k := ag.active.KeyValue(ag.active.ToPropertyKey(v))
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = k

		case bytecode.OpAdd:
			x, y := regs[i.B], regs[i.C]
			if v, ok := ag.active.concatPrimitive(x, y, pc); ok {
				regs[i.A] = v
				enterQuiet = true
				continue
			}
			ag.frames[len(ag.frames)-1].pc = pc
			if x.IsBigInt() && y.IsBigInt() {
				regs[i.A] = ag.active.addSubBigInts(x, y, false, i.Accumulate())
				if i.Accumulate() {
					enterQuiet = true
				}
				continue
			}
			v := ag.active.addValues(x, y)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = v
		case bytecode.OpAppend:
			x, y := regs[i.A], regs[i.B]
			ag.frames[len(ag.frames)-1].pc = pc
			if !x.IsUndefined() && !y.IsUndefined() && heap.ObjectKind(heap.ValueRawObject(x)) == heap.KindString && heap.ObjectKind(heap.ValueRawObject(y)) == heap.KindString {
				if heap.ObjectIsExclusive(heap.ValueRawObject(x)) {
					// A string that grows in place stays in the register.
					if ag.active.appendInPlace(x, y) {
						continue
					}
				}
				regs[i.A] = ag.active.appendString(x, y)
				continue
			}
			v := ag.active.addValues(x, y)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = v
		case bytecode.OpAppendK:
			x, y := regs[i.A], fp.Consts()[i.B]
			ag.frames[len(ag.frames)-1].pc = pc
			if !x.IsUndefined() && heap.ObjectKind(heap.ValueRawObject(x)) == heap.KindString {
				if heap.ObjectIsExclusive(heap.ValueRawObject(x)) {
					// A string that grows in place stays in the register.
					if ag.active.appendInPlace(x, y) {
						continue
					}
				}
				regs[i.A] = ag.active.appendString(x, y)
				continue
			}
			v := ag.active.addValues(x, y)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = v
		case bytecode.OpPrepend:
			x, y := regs[i.A], regs[i.B]
			ag.frames[len(ag.frames)-1].pc = pc
			if x.IsString() && y.IsString() {
				if heap.ObjectIsExclusive(heap.ValueRawObject(x)) && ag.active.prependInPlace(x, y) {
					continue
				}
				regs[i.A] = ag.active.prependString(x, y)
				continue
			}
			v := ag.active.addValues(y, x)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = v
		case bytecode.OpPrependK:
			x, y := regs[i.A], fp.Consts()[i.B]
			ag.frames[len(ag.frames)-1].pc = pc
			switch {
			case x.IsString():
				if i.C != 0 {
					regs[i.A] = ag.active.Concat(y, x)
					enterQuiet = true
					continue
				}
				if heap.ObjectIsExclusive(heap.ValueRawObject(x)) && ag.active.prependInPlace(x, y) {
					continue
				}
				regs[i.A] = ag.active.prependString(x, y)
				continue
			case x.IsNumber() && y.StringByteLength() == 0:
				regs[i.A] = heap.RealmNumberToString(ag.active.realmPart, x.Number())
				enterQuiet = true
				continue
			default:
				v := ag.active.addValues(y, x)
				regs = ag.reload(regs, ag.frameBase(), fp)
				regs[i.A] = v
			}
		case bytecode.OpConcatK:
			x, suffix := regs[i.B], fp.Consts()[i.C]
			ag.frames[len(ag.frames)-1].pc = pc
			switch {
			case x.IsString():
				regs[i.A] = ag.active.Concat(x, suffix)
			case x.IsNumber() && suffix.StringByteLength() == 0:
				regs[i.A] = heap.RealmNumberToString(ag.active.realmPart, x.Number())
			default:
				v := ag.active.addValues(x, suffix)
				regs = ag.reload(regs, ag.frameBase(), fp)
				regs[i.A] = v
				continue
			}
			enterQuiet = true
		case bytecode.OpMod:
			if x, y := regs[i.B], regs[i.C]; x.IsNumber() && y.IsNumber() {
				regs[i.A] = heap.Number(math.Mod(x.Number(), y.Number()))
				continue
			} else if heap.ValueIsBigInt64(x) && heap.ValueIsBigInt64(y) && heap.SpaceMaxBigIntResultBits(&ag.space) >= heap.MaxBigInt64Bits {
				if r, ok := heap.ArithBigInt64(heap.BigIntMod, heap.ValueBigInt64Value(x), heap.ValueBigInt64Value(y)); ok {
					regs[i.A] = r
					enterQuiet = true
					continue
				}
			}
			goto arith
		case bytecode.OpSub:
			x, y := regs[i.B], regs[i.C]
			if x.IsBigInt() && y.IsBigInt() {
				ag.frames[len(ag.frames)-1].pc = pc
				regs[i.A] = ag.active.subBigInts(x, y)
				continue
			}
			if (x.IsNumber() || x.IsString()) && (y.IsNumber() || y.IsString()) {
				ag.frames[len(ag.frames)-1].pc = pc
				a := x.Number()
				if !x.IsNumber() {
					a = stringToNumberFast(ag.active, x)
				}
				b := y.Number()
				if !y.IsNumber() {
					b = stringToNumberFast(ag.active, y)
				}
				heap.SetNumber(&regs[i.A], a-b)
				enterQuiet = true
				continue
			}
			goto arith
		case bytecode.OpMul, bytecode.OpMulAdd, bytecode.OpMulSub:
			x, y := regs[i.B], regs[i.C]
			if x.IsBigInt() && y.IsBigInt() {
				if i.Op == bytecode.OpMulAdd && ag.active.tryMulAddBigInts(regs, fp.Code(), pc-1) {
					accumulate := fp.Code()[pc].Accumulate()
					pc++
					if accumulate {
						enterQuiet = true
					}
					continue
				}
				ag.frames[len(ag.frames)-1].pc = pc
				regs[i.A] = ag.active.mulBigInts(x, y)
				continue
			}
			goto arith
		case bytecode.OpBitOr:
			x, y := regs[i.B], regs[i.C]
			if (x.IsNumber() || x.IsString()) && (y.IsNumber() || y.IsString()) {
				ag.frames[len(ag.frames)-1].pc = pc
				a := x.Number()
				if !x.IsNumber() {
					a = stringToNumberFast(ag.active, x)
				}
				b := y.Number()
				if !y.IsNumber() {
					b = stringToNumberFast(ag.active, y)
				}
				heap.SetNumber(&regs[i.A], float64(numconv.ToInt32(a)|numconv.ToInt32(b)))
				enterQuiet = true
				continue
			}
			if heap.ValueIsBigInt64(x) && heap.ValueIsBigInt64(y) && heap.SpaceMaxBigIntResultBits(&ag.space) >= heap.MaxBigInt64Bits {
				heap.SetBigInt64(&regs[i.A], heap.ValueBigInt64Value(x)|heap.ValueBigInt64Value(y))
				enterQuiet = true
				continue
			}
			goto arith
		case bytecode.OpDiv, bytecode.OpBitAnd, bytecode.OpBitXor, bytecode.OpShl, bytecode.OpShr:
			if x, y := regs[i.B], regs[i.C]; heap.ValueIsBigInt64(x) && heap.ValueIsBigInt64(y) && heap.SpaceMaxBigIntResultBits(&ag.space) >= heap.MaxBigInt64Bits {
				if bop, ok := bigIntOp(i.Op); ok {
					if r, ok := heap.ArithBigInt64(bop, heap.ValueBigInt64Value(x), heap.ValueBigInt64Value(y)); ok {
						regs[i.A] = r
						enterQuiet = true
						continue
					}
				}
			}
			goto arith
		case bytecode.OpUShr:
			goto arith
		case bytecode.OpExp:
			x, y := regs[i.B], regs[i.C]
			if x.IsNumber() && y.IsNumber() {
				regs[i.A] = heap.Number(numconv.NumberPow(x.Number(), y.Number()))
				continue
			}
			goto arith
		case bytecode.OpAddK:
			x := regs[i.B]
			ag.frames[len(ag.frames)-1].pc = pc
			v := ag.active.addValues(x, fp.Consts()[i.C])
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = v
		case bytecode.OpModK:
			if x := regs[i.B]; x.IsNumber() {
				regs[i.A] = heap.Number(math.Mod(x.Number(), fp.Consts()[i.C].Number()))
				continue
			}
			goto arithK
		case bytecode.OpSubK:
			if x := regs[i.B]; x.IsString() {
				ag.frames[len(ag.frames)-1].pc = pc
				heap.SetNumber(&regs[i.A], stringToNumberFast(ag.active, x)-fp.Consts()[i.C].Number())
				enterQuiet = true
				continue
			}
			goto arithK
		case bytecode.OpBitOrK:
			if x := regs[i.B]; x.IsString() {
				ag.frames[len(ag.frames)-1].pc = pc
				a := stringToNumberFast(ag.active, x)
				heap.SetNumber(&regs[i.A], float64(numconv.ToInt32(a)|i.C))
				enterQuiet = true
				continue
			}
			goto arithK
		case bytecode.OpMulK, bytecode.OpDivK, bytecode.OpBitAndK, bytecode.OpShlK, bytecode.OpShrK, bytecode.OpUShrK:
			goto arithK
		case bytecode.OpNeg:
			x := regs[i.B]
			if heap.ValueIsBigInt64(x) && heap.SpaceMaxBigIntResultBits(&ag.space) >= heap.MaxBigInt64Bits {
				if xi := heap.ValueBigInt64Value(x); xi != math.MinInt64 {
					heap.SetBigInt64(&regs[i.A], -xi)
					enterQuiet = true
					continue
				}
			}
			ag.frames[len(ag.frames)-1].pc = pc
			v := ag.active.negate(x)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = v
		case bytecode.OpPlus:
			x := regs[i.B]
			if x.IsNumber() {
				regs[i.A] = x
				continue
			}
			if x.IsString() {
				ag.frames[len(ag.frames)-1].pc = pc
				heap.SetNumber(&regs[i.A], stringToNumberFast(ag.active, x))
				enterQuiet = true
				continue
			}
			ag.frames[len(ag.frames)-1].pc = pc
			n := ag.active.ToNumber(x)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = heap.Number(n)
		case bytecode.OpNot:
			regs[i.A] = heap.Bool(!heap.ToBoolean(regs[i.B]))
		case bytecode.OpBitNot:
			x := regs[i.B]
			if x.IsNumber() && numconv.InInt64Range(x.Number()) {
				regs[i.A] = heap.Number(float64(^int32(int64(x.Number()))))
				continue
			}
			if heap.ValueIsBigInt64(x) && heap.SpaceMaxBigIntResultBits(&ag.space) >= heap.MaxBigInt64Bits {
				heap.SetBigInt64(&regs[i.A], ^heap.ValueBigInt64Value(x))
				enterQuiet = true
				continue
			}
			ag.frames[len(ag.frames)-1].pc = pc
			v := ag.active.bitNot(x)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = v
		case bytecode.OpToNumeric:
			x := regs[i.B]
			if x.IsNumber() {
				regs[i.A] = x
				continue
			}
			ag.frames[len(ag.frames)-1].pc = pc
			v := ag.active.ToNumeric(x)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = v
		case bytecode.OpPostInc, bytecode.OpPostDec, bytecode.OpPostIncGetIndex:
			// After an OpPostIncGetIndex, the next instruction runs on its own.
			x := regs[i.B]
			d := int64(1)
			if i.Op == bytecode.OpPostDec {
				d = -1
			}
			if heap.ValueIsBigInt64(x) && heap.SpaceMaxBigIntResultBits(&ag.space) >= heap.MaxBigInt64Bits {
				if s, ok := heap.Add64(heap.ValueBigInt64Value(x), d); ok {
					regs[i.A] = x
					heap.SetBigInt64(&regs[i.B], s)
					enterQuiet = true
					continue
				}
			}
			ag.frames[len(ag.frames)-1].pc = pc
			v := ag.active.ToNumeric(x)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = v
			// Stepping a number or a BigInt runs no JavaScript.
			regs[i.B] = ag.active.step(v, d)
		case bytecode.OpToString:
			x := regs[i.B]
			if !x.IsUndefined() && heap.ObjectKind(heap.ValueRawObject(x)) == heap.KindString {
				regs[i.A] = x
				enterQuiet = true
				continue
			}
			ag.frames[len(ag.frames)-1].pc = pc
			if i.C > 0 {
				ag.active.checkConcatLength(slices.Clip(regs)[i.A-i.C : i.A])
			}
			v := ag.active.ToStringValue(x)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = v
		case bytecode.OpToAddString:
			x := regs[i.B]
			if !x.IsUndefined() && heap.ObjectKind(heap.ValueRawObject(x)) == heap.KindString {
				regs[i.A] = x
				enterQuiet = true
				continue
			}
			ag.frames[len(ag.frames)-1].pc = pc
			if i.C > 0 {
				ag.active.checkConcatLength(slices.Clip(regs)[i.A-i.C : i.A])
			}
			v := ag.active.addValues(heap.EmptyString(), x)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = v
		case bytecode.OpConcat:
			ag.frames[len(ag.frames)-1].pc = pc
			regs[i.A] = ag.active.ConcatStrings(slices.Clip(regs)[i.B : i.B+i.C])
			enterQuiet = true
		case bytecode.OpCheckConcat:
			ag.frames[len(ag.frames)-1].pc = pc
			ag.active.checkConcatLength(slices.Clip(regs)[i.B : i.B+i.C])
			enterQuiet = true
		case bytecode.OpTypeof:
			regs[i.A] = heap.SpaceTypeofValue(&ag.space, regs[i.B])
		case bytecode.OpInc, bytecode.OpDec, bytecode.OpIncGetIndex:
			// After an OpIncGetIndex, the next instruction runs on its own.
			x := regs[i.B]
			d := int64(1)
			if i.Op == bytecode.OpDec {
				d = -1
			}
			if heap.ValueIsBigInt64(x) && heap.SpaceMaxBigIntResultBits(&ag.space) >= heap.MaxBigInt64Bits {
				if s, ok := heap.Add64(heap.ValueBigInt64Value(x), d); ok {
					heap.SetBigInt64(&regs[i.A], s)
					enterQuiet = true
					continue
				}
			}
			ag.frames[len(ag.frames)-1].pc = pc
			v := ag.active.step(x, d)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = v

		case bytecode.OpLt:
			x, y := regs[i.B], regs[i.C]
			if heap.ValueIsBigInt64(x) && heap.ValueIsBigInt64(y) {
				regs[i.A] = heap.Bool(heap.CompareInt64s(heap.ValueBigInt64Value(x), heap.ValueBigInt64Value(y)) == heap.CmpLess)
				enterQuiet = true
				continue
			}
			ag.frames[len(ag.frames)-1].pc = pc
			r := ag.active.compare(x, y, true) == heap.CmpLess
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = heap.Bool(r)
		case bytecode.OpLe:
			x, y := regs[i.B], regs[i.C]
			if heap.ValueIsBigInt64(x) && heap.ValueIsBigInt64(y) {
				regs[i.A] = heap.Bool(heap.CompareInt64s(heap.ValueBigInt64Value(x), heap.ValueBigInt64Value(y)) != heap.CmpGreater)
				enterQuiet = true
				continue
			}
			ag.frames[len(ag.frames)-1].pc = pc
			c := ag.active.compare(y, x, false)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = heap.Bool(c == heap.CmpGreater || c == heap.CmpEqual)
		case bytecode.OpGt:
			x, y := regs[i.B], regs[i.C]
			if heap.ValueIsBigInt64(x) && heap.ValueIsBigInt64(y) {
				regs[i.A] = heap.Bool(heap.CompareInt64s(heap.ValueBigInt64Value(x), heap.ValueBigInt64Value(y)) == heap.CmpGreater)
				enterQuiet = true
				continue
			}
			ag.frames[len(ag.frames)-1].pc = pc
			r := ag.active.compare(y, x, false) == heap.CmpLess
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = heap.Bool(r)
		case bytecode.OpGe:
			x, y := regs[i.B], regs[i.C]
			if heap.ValueIsBigInt64(x) && heap.ValueIsBigInt64(y) {
				regs[i.A] = heap.Bool(heap.CompareInt64s(heap.ValueBigInt64Value(x), heap.ValueBigInt64Value(y)) != heap.CmpLess)
				enterQuiet = true
				continue
			}
			ag.frames[len(ag.frames)-1].pc = pc
			c := ag.active.compare(x, y, true)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = heap.Bool(c == heap.CmpGreater || c == heap.CmpEqual)
		case bytecode.OpEq, bytecode.OpNe:
			ag.frames[len(ag.frames)-1].pc = pc
			r := ag.active.looseEquals(regs[i.B], regs[i.C])
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = heap.Bool(r == (i.Op == bytecode.OpEq))
		case bytecode.OpStrictEq:
			regs[i.A] = heap.Bool(heap.IsStrictlyEqual(ag, regs[i.B], regs[i.C]))
		case bytecode.OpStrictNe:
			regs[i.A] = heap.Bool(!heap.IsStrictlyEqual(ag, regs[i.B], regs[i.C]))

		case bytecode.OpJump:
			if int(i.A) < pc && heap.PollerInterrupted(&ag.space.Poller) {
				// A loop whose condition is not tested at its end jumps backwards with this
				// instruction.
				ag.frames[len(ag.frames)-1].pc = pc
				ag.Poll()
			}
			pc = int(i.A)
		case bytecode.OpJumpIf, bytecode.OpJumpIfNot:
			if heap.ToBoolean(regs[i.B]) == (i.Op == bytecode.OpJumpIf) {
				if int(i.A) < pc && heap.PollerInterrupted(&ag.space.Poller) {
					ag.frames[len(ag.frames)-1].pc = pc
					ag.Poll()
				}
				pc = int(i.A)
			}
		case bytecode.OpJumpIfNullish:
			if x := regs[i.B]; x.IsNullish() || i.C != 0 && heap.ValueIsHTMLDDA(x) {
				if int(i.A) < pc && heap.PollerInterrupted(&ag.space.Poller) {
					ag.frames[len(ag.frames)-1].pc = pc
					ag.Poll()
				}
				pc = int(i.A)
			}
		case bytecode.OpJumpIfNotNullish:
			if x := regs[i.B]; !x.IsNullish() && (i.C == 0 || !heap.ValueIsHTMLDDA(x)) {
				if int(i.A) < pc && heap.PollerInterrupted(&ag.space.Poller) {
					ag.frames[len(ag.frames)-1].pc = pc
					ag.Poll()
				}
				pc = int(i.A)
			}
		case bytecode.OpJumpIfUndef:
			if regs[i.B].IsUndefined() {
				if int(i.A) < pc && heap.PollerInterrupted(&ag.space.Poller) {
					ag.frames[len(ag.frames)-1].pc = pc
					ag.Poll()
				}
				pc = int(i.A)
			}
		case bytecode.OpJumpIfNotUndef:
			if !regs[i.B].IsUndefined() {
				if int(i.A) < pc && heap.PollerInterrupted(&ag.space.Poller) {
					ag.frames[len(ag.frames)-1].pc = pc
					ag.Poll()
				}
				pc = int(i.A)
			}
		case bytecode.OpJumpNotLt:
			x, y := regs[i.B], regs[i.C]
			ag.frames[len(ag.frames)-1].pc = pc
			r := ag.active.compare(x, y, true) == heap.CmpLess
			regs = ag.reload(regs, ag.frameBase(), fp)
			if !r {
				pc = int(i.A)
			}
		case bytecode.OpJumpNotLe:
			x, y := regs[i.B], regs[i.C]
			ag.frames[len(ag.frames)-1].pc = pc
			c := ag.active.compare(y, x, false)
			regs = ag.reload(regs, ag.frameBase(), fp)
			if !(c == heap.CmpGreater || c == heap.CmpEqual) {
				pc = int(i.A)
			}
		case bytecode.OpJumpNotGt:
			x, y := regs[i.B], regs[i.C]
			ag.frames[len(ag.frames)-1].pc = pc
			r := ag.active.compare(y, x, false) == heap.CmpLess
			regs = ag.reload(regs, ag.frameBase(), fp)
			if !r {
				pc = int(i.A)
			}
		case bytecode.OpJumpNotGe:
			x, y := regs[i.B], regs[i.C]
			ag.frames[len(ag.frames)-1].pc = pc
			c := ag.active.compare(x, y, true)
			regs = ag.reload(regs, ag.frameBase(), fp)
			if !(c == heap.CmpGreater || c == heap.CmpEqual) {
				pc = int(i.A)
			}
		case bytecode.OpJumpNotEq, bytecode.OpJumpNotNe:
			ag.frames[len(ag.frames)-1].pc = pc
			r := ag.active.looseEquals(regs[i.B], regs[i.C])
			regs = ag.reload(regs, ag.frameBase(), fp)
			if r != (i.Op == bytecode.OpJumpNotEq) {
				pc = int(i.A)
			}
		case bytecode.OpJumpNotSEq:
			if !heap.IsStrictlyEqual(ag, regs[i.B], regs[i.C]) {
				pc = int(i.A)
			}
		case bytecode.OpJumpNotSNe:
			if heap.IsStrictlyEqual(ag, regs[i.B], regs[i.C]) {
				pc = int(i.A)
			}
		case bytecode.OpJumpNotLtK:
			x := regs[i.B]
			if !x.IsNumber() {
				ag.frames[len(ag.frames)-1].pc = pc
				x = ag.active.ToNumeric(ag.active.ToPrimitive(x, HintNumber))
				regs = ag.reload(regs, ag.frameBase(), fp)
				if !x.IsNumber() {
					if ag.active.compareBigIntMixed(x, fp.Consts()[i.C]) != heap.CmpLess {
						pc = int(i.A)
					}
					continue
				}
			}
			if !(x.Number() < fp.Consts()[i.C].Number()) {
				pc = int(i.A)
			}
		case bytecode.OpJumpNotLeK:
			x := regs[i.B]
			if !x.IsNumber() {
				ag.frames[len(ag.frames)-1].pc = pc
				x = ag.active.ToNumeric(ag.active.ToPrimitive(x, HintNumber))
				regs = ag.reload(regs, ag.frameBase(), fp)
				if !x.IsNumber() {
					if c := ag.active.compareBigIntMixed(x, fp.Consts()[i.C]); c != heap.CmpLess && c != heap.CmpEqual {
						pc = int(i.A)
					}
					continue
				}
			}
			if !(x.Number() <= fp.Consts()[i.C].Number()) {
				pc = int(i.A)
			}
		case bytecode.OpJumpNotGtK:
			x := regs[i.B]
			if !x.IsNumber() {
				ag.frames[len(ag.frames)-1].pc = pc
				x = ag.active.ToNumeric(ag.active.ToPrimitive(x, HintNumber))
				regs = ag.reload(regs, ag.frameBase(), fp)
				if !x.IsNumber() {
					if ag.active.compareBigIntMixed(x, fp.Consts()[i.C]) != heap.CmpGreater {
						pc = int(i.A)
					}
					continue
				}
			}
			if !(x.Number() > fp.Consts()[i.C].Number()) {
				pc = int(i.A)
			}
		case bytecode.OpJumpNotGeK:
			x := regs[i.B]
			if !x.IsNumber() {
				ag.frames[len(ag.frames)-1].pc = pc
				x = ag.active.ToNumeric(ag.active.ToPrimitive(x, HintNumber))
				regs = ag.reload(regs, ag.frameBase(), fp)
				if !x.IsNumber() {
					if c := ag.active.compareBigIntMixed(x, fp.Consts()[i.C]); c != heap.CmpGreater && c != heap.CmpEqual {
						pc = int(i.A)
					}
					continue
				}
			}
			if !(x.Number() >= fp.Consts()[i.C].Number()) {
				pc = int(i.A)
			}
		case bytecode.OpJumpNotSEqK:
			if x := regs[i.B]; !x.IsNumber() || x.Number() != fp.Consts()[i.C].Number() {
				if int(i.A) < pc && heap.PollerInterrupted(&ag.space.Poller) {
					ag.frames[len(ag.frames)-1].pc = pc
					ag.Poll()
				}
				pc = int(i.A)
			}
		case bytecode.OpJumpNotSNeK:
			if x := regs[i.B]; x.IsNumber() && x.Number() == fp.Consts()[i.C].Number() {
				if int(i.A) < pc && heap.PollerInterrupted(&ag.space.Poller) {
					ag.frames[len(ag.frames)-1].pc = pc
					ag.Poll()
				}
				pc = int(i.A)
			}
		case bytecode.OpJumpNotSEqP:
			if heap.ValueRawObject(regs[i.B]) != primObjects[i.C] {
				if int(i.A) < pc && heap.PollerInterrupted(&ag.space.Poller) {
					ag.frames[len(ag.frames)-1].pc = pc
					ag.Poll()
				}
				pc = int(i.A)
			}
		case bytecode.OpJumpNotSNeP:
			if heap.ValueRawObject(regs[i.B]) == primObjects[i.C] {
				if int(i.A) < pc && heap.PollerInterrupted(&ag.space.Poller) {
					ag.frames[len(ag.frames)-1].pc = pc
					ag.Poll()
				}
				pc = int(i.A)
			}
		case bytecode.OpJumpIfInt:
			if x := regs[i.B]; x.IsNumber() && x.Number() == float64(i.C) {
				if int(i.A) < pc && heap.PollerInterrupted(&ag.space.Poller) {
					ag.frames[len(ag.frames)-1].pc = pc
					ag.Poll()
				}
				pc = int(i.A)
			}
		case bytecode.OpLoopIf:
			if heap.ToBoolean(regs[i.B]) {
				if heap.PollerInterrupted(&ag.space.Poller) {
					ag.frames[len(ag.frames)-1].pc = pc
					ag.Poll()
				}
				pc = int(i.A)
			}
		case bytecode.OpLoopLt, bytecode.OpLoopLe, bytecode.OpLoopGt, bytecode.OpLoopGe:
			x, y := regs[i.B], regs[i.C]
			if heap.ValueIsBigInt64(x) && heap.ValueIsBigInt64(y) {
				cmp := heap.CompareInt64s(heap.ValueBigInt64Value(x), heap.ValueBigInt64Value(y))
				var r bool
				switch i.Op {
				case bytecode.OpLoopLt:
					r = cmp == heap.CmpLess
				case bytecode.OpLoopLe:
					r = cmp != heap.CmpGreater
				case bytecode.OpLoopGt:
					r = cmp == heap.CmpGreater
				case bytecode.OpLoopGe:
					r = cmp != heap.CmpLess
				}
				if r {
					if heap.PollerInterrupted(&ag.space.Poller) {
						ag.frames[len(ag.frames)-1].pc = pc
						ag.Poll()
					}
					pc = int(i.A)
				}
				enterQuiet = true
				continue
			}
			ag.frames[len(ag.frames)-1].pc = pc
			r := ag.active.loopHolds(i.Op, x, y)
			regs = ag.reload(regs, ag.frameBase(), fp)
			if r {
				if heap.PollerInterrupted(&ag.space.Poller) {
					ag.Poll()
				}
				pc = int(i.A)
			}
		case bytecode.OpLoopLtK, bytecode.OpLoopLeK, bytecode.OpLoopGtK, bytecode.OpLoopGeK:
			ag.frames[len(ag.frames)-1].pc = pc
			r := ag.active.loopHoldsK(i.Op, regs[i.B], fp.Consts()[i.C])
			regs = ag.reload(regs, ag.frameBase(), fp)
			if r {
				if heap.PollerInterrupted(&ag.space.Poller) {
					ag.Poll()
				}
				pc = int(i.A)
			}
		case bytecode.OpLoopSEqP, bytecode.OpLoopSNeP, bytecode.OpLoopNullish, bytecode.OpLoopNotNullish:
			if ag.loopHoldsP(i.Op, regs[i.B], i.C) {
				if heap.PollerInterrupted(&ag.space.Poller) {
					ag.frames[len(ag.frames)-1].pc = pc
					ag.Poll()
				}
				pc = int(i.A)
			}

		case bytecode.OpCallUndef:
			regs[i.B+1] = heap.Undefined
			fallthrough
		case bytecode.OpCall:
			// Calls of ordinary functions that fit take the inline frame of the fast path above.
			b := int(i.B)
			f, callThis, firstArgReg, argc, ret, isNew, newTarget = heap.ValueRawObject(regs[b]), regs[b+1], b+2, int(i.C), i.A, false, nil
			// These kernels only need the caller's PC and can read the arguments in place.
			if f != nil && argc <= 1 && !ag.disableQuietKernels && !heap.PollerInterrupted(&ag.space.Poller) {
				switch {
				case argc == 1 && f == heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicArrayPrototypePush):
					ag.frames[len(ag.frames)-1].pc = pc
					if v, ok := ArrayPushKernel(ag.active.Quiet(), callThis, regs[firstArgReg]); ok {
						regs[ret] = v
						continue
					}
					methodDeclined = true
				case argc == 0 && f == heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicArrayPrototypePop):
					ag.frames[len(ag.frames)-1].pc = pc
					if v, ok := quiet.ArrayPopKernel(ag.active.Quiet(), callThis); ok {
						regs[ret] = v
						continue
					}
					methodDeclined = true
				}
			}
			goto callRegs
		case bytecode.OpCallCall:
			b := int(i.B)
			if !regs[b].IsUndefined() && heap.ValueRawObject(regs[b]) == heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicFunctionPrototypeCall) {
				f, callThis, firstArgReg, argc, ret, isNew, newTarget = heap.ValueRawObject(regs[b+1]), regs[b+2], b+3, int(i.C)-1, i.A, false, nil
				if argc < 0 {
					callThis, argc = heap.Undefined, 0
				}
			} else {
				f, callThis, firstArgReg, argc, ret, isNew, newTarget = heap.ValueRawObject(regs[b]), regs[b+1], b+2, int(i.C), i.A, false, nil
			}
			goto callRegs
		case bytecode.OpApplyFwd, bytecode.OpTailApplyFwd:
			argsReg := fp.Code()[pc].A
			pc++
			b := int(i.B)
			if !regs[argsReg].IsUndefined() || regs[b].IsUndefined() || heap.ValueRawObject(regs[b]) != heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicFunctionPrototypeApply) {
				// Once exposed, the arguments object's length and indexed properties can change.
				regs[b+2] = regs[i.C]
				regs[b+3] = ag.active.forwardedArguments(argsReg)
				f, callThis, firstArgReg, argc, ret, isNew, newTarget = heap.ValueRawObject(regs[b]), regs[b+1], b+2, 2, i.A, false, nil
				if i.Op == bytecode.OpTailApplyFwd {
					argBase = ag.frameBase() + firstArgReg
					goto tailCall
				}
				goto callRegs
			}
			if i.Op == bytecode.OpApplyFwd {
				// f.apply(this, arguments) for an ordinary function f written in JavaScript: the
				// arguments of the running function go above its registers, and it resumes after
				// the OpExtra that follows the instruction. It stays out of the fast paths above, so
				// that its tests do not add to the registers that the dispatch loop keeps live.
				if f := heap.ValueRawObject(regs[b+1]); !fp.HeapRegs() && f != nil && heap.ObjectFn(f) != nil && !heap.PollerInterrupted(&ag.space.Poller) {
					if c := heap.ObjectFn(f).Code(); c != nil && c.InlineFrames() && c.Realm() == fp.Realm() {
						n := len(ag.frames)
						cur := &ag.frames[n-1]
						argc := cur.argc
						argBase := cur.base + fp.Nregs() + 1
						end := argBase + max(argc, c.Nregs()+1)
						// The frames have room for at most maxFrames.
						if (argc <= fp.Nparams() || cur.extraBase >= 0) && (argc <= c.Nparams() || !c.NeedsExtra()) && end+stackHeadroom <= len(ag.stack) && n < cap(ag.frames) {
							k := min(argc, fp.Nparams())
							for j := range k {
								ag.stack[argBase+j] = regs[j]
							}
							for j := k; j < argc; j++ {
								ag.stack[argBase+j] = ag.stack[cur.extraBase+j-k]
							}
							// The frame is pushed as in OpCall's case in the fast switch.
							this := regs[i.C]
							cur.pc = pc
							ag.stackHigh = max(ag.stackHigh, end)
							if from, to := c.FirstCleared(argc), c.Nclear(); from < to {
								clearFrameRegs(ag.stack[argBase:], from, to)
							}
							if validateExec {
								poisonFrameRegs(ag.stack[argBase:], c)
							}
							ag.frames = ag.frames[:n+1]
							ag.framesHigh = max(ag.framesHigh, n+1)
							fr := &ag.frames[n]
							fr.fp, fr.cl, fr.this = c, f, this
							// The callee belongs to the current realm, which is that of the running frame.
							fr.pc, fr.base, fr.ret, fr.plainReturn, fr.argc, fr.extraBase = 0, argBase, i.A, c.PlainReturn(), argc, -1
							ag.sp = argBase + c.Nregs() + 1
							fp, pc = c, 0
							regs = ag.stack[argBase:ag.sp]
							if r := c.ThisReg(); r >= 0 && (!c.ThisSloppy() || this.IsObject()) {
								regs[r] = this
								pc = 1
							}
							continue
						}
					}
				}
			}
			f, callThis = heap.ValueRawObject(regs[b+1]), regs[i.C]
			goto forward
		case bytecode.OpCallFwd, bytecode.OpTailCallFwd:
			b := int(i.B)
			f, callThis = heap.ValueRawObject(regs[b]), regs[b+1]
			goto forward
		case bytecode.OpCallEvalSpread:
			// A direct eval, or the spread call of the case below for any other function.
			pc++
			ag.frames[len(ag.frames)-1].pc = pc
			if v, ok := ag.active.callEval(slices.Clip(regs), i, int(fp.Code()[pc-1].A), -1); ok {
				regs = ag.reload(regs, ag.frameBase(), fp)
				regs[i.A] = v
				continue
			}
			fallthrough
		case bytecode.OpCallSpread, bytecode.OpNewSpread, bytecode.OpSuperSpread:
			b := int(i.B)
			if i.Op == bytecode.OpSuperSpread && i.C != 0 {
				f, newTarget, ret = heap.ValueRawObject(regs[b]), heap.ValueRawObject(regs[b+1]), i.A
				cur := &ag.frames[len(ag.frames)-1]
				argc = cur.argc
				argBase = cur.top()
				if !ag.hasStack(argBase + argc) {
					ag.growStack(argBase + argc)
				}
				regs = ag.reload(regs, cur.base, fp)
				n := min(argc, fp.Nparams())
				heap.Copy(&ag.Poller, ag.stack[argBase:], slices.Clip(regs)[:n])
				heap.Copy(&ag.Poller, ag.stack[argBase+n:], ag.extraArgs(cur))
				goto superCall
			}
			f, callThis, ret, isNew, newTarget = heap.ValueRawObject(regs[b]), regs[b+1], i.A, false, nil
			argBase = ag.frames[len(ag.frames)-1].top()
			argc = ag.placeSpreadArgs(ag.active, heap.ValueRawObject(regs[b+2]), argBase, pc)
			regs = ag.reload(regs, ag.frameBase(), fp)
			switch i.Op {
			case bytecode.OpNewSpread:
				goto construct
			case bytecode.OpSuperSpread:
				newTarget = heap.ValueRawObject(regs[b+1])
				goto superCall
			}
			goto call
		case bytecode.OpCallEval, bytecode.OpTailCallEval:
			b := int(i.B)
			pc++
			ag.frames[len(ag.frames)-1].pc = pc
			if v, ok := ag.active.callEval(slices.Clip(regs), i, int(fp.Code()[pc-1].A), int(i.C)); ok {
				regs = ag.reload(regs, ag.frameBase(), fp)
				regs[i.A] = v
				continue
			}
			f, callThis, firstArgReg, argc, ret, isNew, newTarget = heap.ValueRawObject(regs[b]), regs[b+1], b+2, int(i.C), i.A, false, nil
			if i.Op == bytecode.OpTailCallEval {
				argBase = ag.frameBase() + firstArgReg
				goto tailCall
			}
			goto callRegs
		case bytecode.OpTailCallUndef:
			regs[i.B+1] = heap.Undefined
			fallthrough
		case bytecode.OpTailCall:
			b := int(i.B)
			f, callThis, argBase, argc, ret, isNew, newTarget = heap.ValueRawObject(regs[b]), regs[b+1], ag.frameBase()+b+2, int(i.C), i.A, false, nil
			goto tailCall
		case bytecode.OpTailCallEvalSpread:
			// A direct eval, or the spread call of the case below for any other function.
			pc++
			ag.frames[len(ag.frames)-1].pc = pc
			if v, ok := ag.active.callEval(slices.Clip(regs), i, int(fp.Code()[pc-1].A), -1); ok {
				regs = ag.reload(regs, ag.frameBase(), fp)
				regs[i.A] = v
				continue
			}
			fallthrough
		case bytecode.OpTailCallSpread:
			b := int(i.B)
			f, callThis, ret, isNew, newTarget = heap.ValueRawObject(regs[b]), regs[b+1], i.A, false, nil
			argBase = ag.sp
			argc = ag.placeSpreadArgs(ag.active, heap.ValueRawObject(regs[b+2]), argBase, pc)
			goto tailCall
		case bytecode.OpNew:
		opNew:
			b := int(i.B)
			site := fp.Code()[pc].A
			pc++
			f, argc, ret = heap.ValueRawObject(regs[b]), int(i.C), i.A
			if f != nil && heap.ObjectFn(f) != nil && heap.ObjectFn(f).Code() != nil && heap.ObjectFn(f).IsConstructor() && !heap.ObjectFn(f).IsDerived() {
				// The common case: a plain constructor function, whose prototype property is cached.
				fnCode := heap.ObjectFn(f).Code()
				c := &fp.Caches()[site]
				var proto heap.Value
				if heap.ObjectShape(f) == c.Shape() && c.Kind() == heap.CacheOwn {
					if validateExec {
						ag.active.checkEntryRead(fp, pc-2, heap.RawObjectValue(f), f, ag.Key(heap.KeyPrototype), c.First())
					}
					proto = heap.ObjectRaw(f).Slot(int(c.Slot()))
				} else {
					ag.frames[len(ag.frames)-1].pc = pc
					proto, _ = ag.active.getNamed(heap.RawObjectValue(f), ag.Key(heap.KeyPrototype), c)
					regs = ag.reload(regs, ag.frameBase(), fp)
				}
				if !proto.IsObject() {
					proto = heap.RawObjectValue(heap.RealmIntrinsic(fnCode.Realm(), heap.IntrinsicObjectPrototype))
				}
				var shape *heap.Shape
				if heap.ValueRawObject(proto) == c.Holder() && c.Next() != nil && c.Next().Realm() == fnCode.Realm() {
					if validateExec {
						ag.active.checkInstanceShape(fp, pc-2, heap.ValueRawObject(proto), fnCode.Realm(), c.Next())
					}
					shape = c.Next()
				} else {
					shape = heap.SpaceShapeForRealm(ag.active.space, heap.ValueRawObject(proto), fnCode.Realm())
					if c.Kind() == heap.CacheOwn && heap.RealmCanCacheObject(fp.Realm(), heap.ValueRawObject(proto)) && heap.RealmCanCacheShape(fp.Realm(), shape) {
						c.SetInstanceShape(heap.ValueRawObject(proto), shape)
					}
				}
				if fnCode.Caches() == nil {
					fnCode.Prepare()
				}
				if sc := fnCode.SimpleCtor(); sc != nil && !heap.ObjectFn(f).HasFields() && fnCode.Realm() == fp.Realm() && !heap.PollerInterrupted(&ag.space.Poller) && len(ag.frames) < maxFrames {
					finalShape := sc.CachedOut()
					if sc.CachedRoot() != shape || sc.CachedEpoch() != heap.SpaceProtoEpoch(&ag.space) {
						finalShape = heap.ResolveSimpleCtor(sc, shape, heap.ValueRawObject(proto), heap.SpaceProtoEpoch(&ag.space))
					}
					if finalShape != nil {
						inst := heap.NewSimpleInstance(finalShape, sc, regs[b+2:b+2+argc])
						if validateExec {
							ag.active.checkSimpleCtorInstance(fp, pc-2, fnCode, f, shape, heap.ValueRawObject(proto), finalShape, inst)
						}
						regs[ret] = heap.RawObjectValue(inst)
						goto afterSimpleNew
					}
				}
				if fc := fnCode.ForwardCtor(); fc != nil && fnCode.Realm() == fp.Realm() && heap.RealmIntrinsic(fp.Realm(), heap.IntrinsicFunctionPrototypeApply) != nil && !heap.PollerInterrupted(&ag.space.Poller) && len(ag.frames)+1 < maxFrames {
					applyFn := heap.RealmIntrinsic(fp.Realm(), heap.IntrinsicFunctionPrototypeApply)
					if target, finalShape := fc.Resolve(shape, heap.ValueRawObject(proto), applyFn, heap.SpaceProtoEpoch(&ag.space)); target != nil {
						tCode := heap.ObjectFn(target).Code()
						if finalShape != nil {
							inst := heap.NewSimpleInstance(finalShape, tCode.SimpleCtor(), regs[b+2:b+2+argc])
							if validateExec {
								ag.active.checkForwardCtor(fp, pc-2, fnCode, shape, heap.ValueRawObject(proto), applyFn, target, finalShape, inst)
							}
							regs[ret] = heap.RawObjectValue(inst)
							goto afterSimpleNew
						}
						if !fp.HeapRegs() && tCode.InlineFrames() {
							if nfp, npc, nregs, ok := ag.pushForwardCtorFrames(ag.active, fp, fnCode, tCode, f, target, shape, heap.ValueRawObject(proto), applyFn, pc, b, argc, ret); ok {
								fp, pc, regs = nfp, npc, nregs
								continue
							}
						}
					}
				}
				callThis = heap.RawObjectValue(heap.NewInstance(shape))
				if !fp.HeapRegs() && fnCode.InlineNew() && fnCode.Realm() == fp.Realm() && !heap.PollerInterrupted(&ag.space.Poller) {
					if nfp, npc, nregs, ok := ag.pushInlineNewFrame(fnCode, f, callThis, pc, b, argc, ret, true); ok {
						fp, pc, regs = nfp, npc, nregs
						continue
					}
				}
				argBase = ag.placeCallArgs(b+2, argc)
				isNew, newTarget = true, f
				goto call
			} else if f != nil && heap.ObjectFn(f) != nil && heap.ObjectFn(f).Code() != nil && heap.ObjectFn(f).IsConstructor() && heap.ObjectFn(f).IsDerived() {
				fnCode := heap.ObjectFn(f).Code()
				if fnCode.Caches() == nil {
					fnCode.Prepare()
				}
				if !fp.HeapRegs() && fnCode.InlineNew() && fnCode.Realm() == fp.Realm() && !heap.PollerInterrupted(&ag.space.Poller) {
					if nfp, npc, nregs, ok := ag.pushInlineNewFrame(fnCode, f, heap.Undefined, pc, b, argc, ret, false); ok {
						fp, pc, regs = nfp, npc, nregs
						continue
					}
				}
			}
			argBase = ag.placeCallArgs(b+2, argc)
			goto construct
		afterSimpleNew:
			for pc < len(fp.Code()) {
				next := &fp.Code()[pc]
				if next.Op == bytecode.OpReturn {
					n := len(ag.frames) - 1
					done := &ag.frames[n]
					if !done.plainReturn || n == stop || (len(ag.openUpvals) != 0 && ag.openUpvals[len(ag.openUpvals)-1].Index() >= done.base) {
						break
					}
					if validateExec {
						ag.checkStep(fp, pc, slices.Clip(regs))
						if len(done.scopes) != 0 || done.gen != nil || len(done.fp.Code()) >= heap.PollReturnCodeLen {
							panic("engine: plainReturn frame has active scopes, generator, or long code")
						}
					}
					r := regs[next.A]
					if done.isNew {
						if !r.IsObject() {
							r = done.this
						}
						done.isNew, done.newTarget = false, nil
					}
					callerRet := done.ret
					ag.frames = ag.frames[:n]
					fr := &ag.frames[n-1]
					fp, pc = fr.fp, fr.pc
					if fp.HeapRegs() {
						regs = fr.gen.regs
					} else {
						regs = ag.stack[fr.base : fr.base+fp.Nregs()+1]
					}
					ag.sp = fr.top()
					regs[callerRet] = r
					continue
				}
				if next.Op == bytecode.OpNew {
					if validateExec {
						ag.checkStep(fp, pc, slices.Clip(regs))
					}
					i = next
					pc++
					goto opNew
				}
				break
			}
			continue
		case bytecode.OpSuperCall:
			b := int(i.B)
			f, newTarget, argc, ret = heap.ValueRawObject(regs[b]), heap.ValueRawObject(regs[b+1]), int(i.C), i.A
			argBase = ag.placeCallArgs(b+2, argc)
			goto superCall

		case bytecode.OpReturn, bytecode.OpReturnUndef, bytecode.OpReturnDerived:
			// The fast switch above pops the frame the same way for the returns that need none
			// of the calls here.
			n := len(ag.frames) - 1
			if n != stop && heap.PollerInterrupted(&ag.space.Poller) {
				ag.frames[n].pc = pc
				ag.Poll()
			}
			r := heap.Undefined
			if i.Op != bytecode.OpReturnUndef {
				r = regs[i.A]
			}
			done := &ag.frames[n]
			if i.Op == bytecode.OpReturnDerived {
				if !r.IsObject() {
					if !r.IsUndefined() {
						ag.active.throwReturnError(stop, n, pc, ErrorKindType, "derived constructors may only return object or undefined")
					}
					r = regs[i.B]
					if heap.ValueRawObject(r) == tdzObject {
						ag.active.throwReturnError(stop, n, pc, ErrorKindReference, "must call super constructor in derived class before accessing 'this' or returning from derived constructor")
					}
				}
			} else if done.isNew && !r.IsObject() {
				r = done.this
			}
			if g := done.gen; g != nil {
				g.completeAt(pc)
			} else if len(ag.openUpvals) > 0 {
				ag.closeUpvals(done.base)
			}
			ret = done.ret
			*done = frame{}
			ag.frames = ag.frames[:n]
			if n == stop {
				return r, execReturn
			}
			fp, pc, regs = ag.popFrameToCaller(n, ret, r)
			if fp.Realm() != ag.active.realmPart {
				goto enter
			}
		case bytecode.OpThrow:
			if ag.captureThrowSites {
				ag.thrownAt = throwSite{
					code: fp.Func,
					pc:   pc - 1,
				}
			}
			ag.thrown = regs[i.A]
			goto throw
		case bytecode.OpRethrow:
			v := regs[i.A]
			if i.B >= 0 && heap.ValueRawObject(v) == closeSignal {
				v = regs[i.B]
			}
			ag.restoreException(v)
			goto throw

		case bytecode.OpInitialYield:
			n := len(ag.frames) - 1
			cur := &ag.frames[n]
			g := cur.gen
			g.pc = pc
			g.scopes = cur.scopes
			g.state = genSuspendedStart
			cur.pc = pc
			o := ag.active.newGeneratorObject(g)
			cur = &ag.frames[n]
			ret = cur.ret
			*cur = frame{}
			ag.frames = ag.frames[:n]
			if n == stop {
				return heap.RawObjectValue(o), execReturn
			}
			fp, pc, regs = ag.popFrameToCaller(n, ret, heap.RawObjectValue(o))
			if fp.Realm() != ag.active.realmPart {
				goto enter
			}
		case bytecode.OpYield, bytecode.OpAwait:
			n := len(ag.frames) - 1
			cur := &ag.frames[n]
			g := cur.gen
			v := regs[i.B]
			g.resumeReg = i.A
			g.pc = pc
			g.scopes = cur.scopes
			g.state = genSuspendedYield
			g.awaiting = i.Op == bytecode.OpAwait
			g.delegating = i.C != 0
			*cur = frame{}
			ag.frames = ag.frames[:n]
			// A generator only ever runs as the frame its loop was started for.
			return v, execYield
		case bytecode.OpGenFinally:
			if heap.ValueRawObject(regs[i.A+1]) == closeSignal {
				g := ag.frames[len(ag.frames)-1].gen
				regs[i.A+1] = g.closeValue
				g.closeValue = heap.Undefined
				regs[i.A] = heap.Number(float64(i.B))
			} else {
				regs[i.A] = heap.Number(1)
			}
		case bytecode.OpGenResumeMode:
			g := ag.frames[len(ag.frames)-1].gen
			regs[i.A] = heap.Number(float64(g.mode))
			g.mode = ResumeNext
		case bytecode.OpYieldDelegateResult:
			ag.frames[len(ag.frames)-1].pc = pc
			r := regs[i.B]
			if !r.IsObject() {
				ag.active.ThrowTypeError("iterator result " + ag.DisplayString(r) + " is not an object")
			}
			done := heap.ToBoolean(ag.active.GetV(r, ag.Key(heap.KeyDone)))
			regs = ag.reload(regs, ag.frameBase(), fp)
			if !done {
				pc = int(i.C)
				continue
			}
			v := ag.active.GetV(r, ag.Key(heap.KeyValue))
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = v

		case bytecode.OpNewObject:
			if i.FuseNext() && !heap.PollerInterrupted(&ag.space.Poller) {
				next := &fp.Code()[pc]
				if src := regs[next.B]; src.IsObject() {
					if clone, ok := heap.RealmCloneOrdinaryObject(ag.active.realmPart, heap.ValueRawObject(src)); ok {
						regs[i.A] = heap.RawObjectValue(clone)
						pc++
						enterQuiet = true
						continue
					}
				}
			}
			if i.B != 0 {
				regs[i.A] = heap.RawObjectValue(heap.RealmNewOrdinaryObjectWithTailRoom(ag.active.realmPart, int(i.C)))
				continue
			}
			regs[i.A] = heap.RawObjectValue(heap.RealmNewEmptyObjectWithRoom(ag.active.realmPart, int(i.C)))
		case bytecode.OpNewObjectLit:
			n := int(fp.Code()[pc].A)
			base := int(i.C)
			pc++
			regs[i.A] = heap.RawObjectValue(heap.NewObjectLit(fp.ObjectLitShapes()[i.B], regs[base:base+n]))
		case bytecode.OpNewArray:
			regs[i.A] = heap.RawObjectValue(ag.active.NewEmptyArrayWithRoom(int(i.C)))
		case bytecode.OpNewArrayK:
			regs[i.A] = heap.RawObjectValue(heap.RealmNewArrayOfConstants(ag.active.realmPart, fp.Consts()[i.B:i.B+i.C]))
		case bytecode.OpArrayPush:
			ag.frames[len(ag.frames)-1].pc = pc
			ag.active.arrayAppend(heap.ValueRawObject(regs[i.A]), regs[i.B], heap.Undefined)
		case bytecode.OpArrayHole:
			ag.frames[len(ag.frames)-1].pc = pc
			ag.active.arrayHole(heap.ValueRawObject(regs[i.A]))
		case bytecode.OpArraySpread:
			ag.frames[len(ag.frames)-1].pc = pc
			o := heap.ValueRawObject(regs[i.A])
			limit := -1
			if i.C != 0 {
				limit = MaxCallArgs
			}
			ag.active.appendIterable(o, regs[i.B], limit)
			regs = ag.reload(regs, ag.frameBase(), fp)
		case bytecode.OpSpreadArgs:
			ag.frames[len(ag.frames)-1].pc = pc
			o := ag.active.spreadArgs(regs[i.B])
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = heap.RawObjectValue(o)
		case bytecode.OpRegExp:
			ag.frames[len(ag.frames)-1].pc = pc
			regs[i.A] = heap.RawObjectValue(ag.active.newRegExpLiteral(&fp.RegExps()[i.B]))
		case bytecode.OpRegExpArg:
			ag.frames[len(ag.frames)-1].pc = pc
			ag.active.lendRegExpLiteral(slices.Clip(regs), i.A, i.C, &fp.RegExps()[i.B])
		case bytecode.OpRegExpMethod:
			ag.frames[len(ag.frames)-1].pc = pc
			site := &fp.RegExps()[i.B]
			key := fp.Keys()[i.C]
			compiled := site.State() != nil
			m, this, ok := ag.active.regExpLiteralMethodFast(site, key, &fp.Caches()[i.C])
			if !ok {
				this = ag.active.newRegExpLiteral(site)
				m = ag.active.GetV(heap.RawObjectValue(this), key)
			}
			if !compiled || !ok {
				regs = ag.reload(regs, ag.frameBase(), fp)
			}
			regs[i.A], regs[i.A+1] = m, heap.RawObjectValue(this)
		case bytecode.OpTemplate:
			regs[i.A] = heap.RawObjectValue(ag.active.templateObject(&fp.Templates()[i.B]))
		case bytecode.OpDefineField:
			ag.frames[len(ag.frames)-1].pc = pc
			ag.active.defineField(heap.ValueRawObject(regs[i.A]), regs[i.B], regs[i.C])
			regs = ag.reload(regs, ag.frameBase(), fp)
		case bytecode.OpDefineFieldK:
			o := heap.ValueRawObject(regs[i.A])
			c := &fp.Caches()[i.B]
			if heap.ObjectIsPlainFieldTarget(o) && heap.ObjectShape(o) == c.Shape() && c.Kind() == heap.CacheAdd {
				if validateExec {
					ag.active.checkDefineHit(fp, pc-1, o, fp.Keys()[i.B], c.Next())
				}
				c.AddTo(o, regs[i.C])
				continue
			}
			ag.frames[len(ag.frames)-1].pc = pc
			ag.active.defineFieldK(o, fp.Keys()[i.B], regs[i.C], c)
		case bytecode.OpDefineMethod:
			ag.frames[len(ag.frames)-1].pc = pc
			ag.active.defineMethod(heap.ValueRawObject(regs[i.A]), regs[i.B], regs[i.C])
			regs = ag.reload(regs, ag.frameBase(), fp)
		case bytecode.OpDefineAccessor:
			ag.frames[len(ag.frames)-1].pc = pc + 1
			x := fp.Code()[pc]
			pc++
			ag.active.defineAccessor(heap.ValueRawObject(regs[i.A]), regs[i.B], heap.ValueRawObject(regs[i.C]), x.B != 0, x.A != 0)
			regs = ag.reload(regs, ag.frameBase(), fp)
		case bytecode.OpSetFuncName:
			ag.frames[len(ag.frames)-1].pc = pc
			ag.active.setFuncName(regs[i.A], regs[i.B], int(i.C))
		case bytecode.OpSetHome:
			heap.ObjectOwnFunction(heap.ValueRawObject(regs[i.A])).SetHome(heap.ValueRawObject(regs[i.B]))
		case bytecode.OpCopyProps:
			ag.frames[len(ag.frames)-1].pc = pc
			ag.active.copyDataProperties(heap.ValueRawObject(regs[i.A]), regs[i.B], nil)
			regs = ag.reload(regs, ag.frameBase(), fp)
		case bytecode.OpCopyPropsExcept:
			ag.frames[len(ag.frames)-1].pc = pc + 1
			n := int(fp.Code()[pc].A)
			pc++
			o := ag.active.NewOrdinaryObject()
			excluded := cloneValues(ag.active, slices.Clip(regs)[i.C:int(i.C)+n])
			ag.active.copyDataProperties(o, regs[i.B], excluded)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = heap.RawObjectValue(o)
		case bytecode.OpSetProto:
			if p := regs[i.B]; p.IsObject() {
				heap.SpaceSetProto(ag.active.space, heap.ValueRawObject(regs[i.A]), heap.ValueRawObject(p))
			} else if p.IsNull() {
				heap.SpaceSetProto(ag.active.space, heap.ValueRawObject(regs[i.A]), nil)
			}
		case bytecode.OpClass, bytecode.OpPrivateName, bytecode.OpInitFields, bytecode.OpAddField,
			bytecode.OpAutoAccessor, bytecode.OpImport, bytecode.OpImportMeta,
			bytecode.OpDecorateBegin, bytecode.OpDecorateAdd, bytecode.OpDecorateClass,
			bytecode.OpDecorateElement, bytecode.OpDecorateApply, bytecode.OpDecorateFinish:
			pc, regs = ag.execClassDecorateImportOp(ag.active, fp, i, pc, regs)
		case bytecode.OpCheckThisUninit:
			if heap.ValueRawObject(regs[i.A]) != tdzObject {
				ag.frames[len(ag.frames)-1].pc = pc
				ag.active.ThrowReferenceError("super constructor may only be called once")
			}
		case bytecode.OpRequireCoercible:
			if regs[i.A].IsNullish() {
				ag.frames[len(ag.frames)-1].pc = pc
				if regs[i.A].IsUndefined() {
					ag.active.ThrowTypeError("cannot destructure 'undefined' as it is undefined")
				}
				ag.active.ThrowTypeError("cannot destructure 'null' as it is null")
			}

		case bytecode.OpForIn:
			ag.frames[len(ag.frames)-1].pc = pc
			it := ag.active.newForIn(regs[i.B])
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = it
			enterQuiet = true
		case bytecode.OpForInNext:
			ag.frames[len(ag.frames)-1].pc = pc
			k, ok := ag.active.forInNext(heap.ValueRawObject(regs[i.B]))
			regs = ag.reload(regs, ag.frameBase(), fp)
			if !ok {
				pc = int(i.C)
				continue
			}
			regs[i.A] = k
			enterQuiet = true
		case bytecode.OpGetIterator:
			v := regs[i.B]
			if i.C == bytecode.IterSync && !v.IsUndefined() && heap.ObjectKind(heap.ValueRawObject(v)) == heap.KindArray && heap.RealmArrayIterationPlain(ag.active.realmPart, heap.ValueRawObject(v)) {
				// A numeric iterator slot identifies an indexed array with the original next method.
				regs[i.A] = heap.Number(0)
				regs[i.A+1] = v
				continue
			}
			ag.frames[len(ag.frames)-1].pc = pc
			it, next := ag.active.getIterator(v, i.C == bytecode.IterAsync)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = it
			regs[i.A+1] = next
		case bytecode.OpIterNext:
			if idx := regs[i.B]; idx.IsUndefined() {
				regs[i.A] = heap.Undefined
				pc = int(i.C)
				continue
			} else if idx.IsNumber() {
				o := heap.ValueRawObject(regs[i.B+1])
				j := uint32(idx.Number())
				if j >= heap.ObjectLength(o) {
					regs[i.B] = heap.Undefined
					regs[i.B+1] = heap.Undefined
					regs[i.A] = heap.Undefined
					pc = int(i.C)
					continue
				}
				if v, ok := heap.Element(o, int64(j)); ok {
					heap.ValueUpdateNumber(&regs[i.B], idx.Number()+1)
					regs[i.A] = v
					continue
				}
				ag.frames[len(ag.frames)-1].pc = pc
				// A getter that throws finishes the iterator.
				regs[i.B] = heap.Undefined
				regs[i.B+1] = heap.Undefined
				v := ag.active.plainArrayIteratorIndex(o, j)
				regs = ag.reload(regs, ag.frameBase(), fp)
				regs[i.B] = heap.Number(idx.Number() + 1)
				regs[i.B+1] = heap.RawObjectValue(o)
				regs[i.A] = v
				continue
			}
			ag.frames[len(ag.frames)-1].pc = pc
			{
				// An iterator whose step throws counts as finished, so that it is not closed.
				it := regs[i.B]
				regs[i.B] = heap.Undefined
				v, st := ag.active.iterNext(it, regs[i.B+1])
				regs = ag.reload(regs, ag.frameBase(), fp)
				switch st {
				case iterValue:
					regs[i.B] = it
					regs[i.A] = v
				case iterDone:
					regs[i.A] = heap.Undefined
					pc = int(i.C)
				default:
					goto throw
				}
			}
		case bytecode.OpIterElision:
			it, next := regs[i.A], regs[i.A+1]
			if it.IsUndefined() {
				continue
			}
			ag.frames[len(ag.frames)-1].pc = pc
			// A throw from next, done or an index getter finishes the iterator.
			regs[i.A] = heap.Undefined
			regs[i.A+1] = heap.Undefined
			if it.IsNumber() {
				o, j := heap.ValueRawObject(next), uint32(it.Number())
				if j >= heap.ObjectLength(o) {
					continue
				}
				if _, ok := heap.Element(o, int64(j)); ok {
					regs[i.A] = heap.Number(it.Number() + 1)
					regs[i.A+1] = next
					continue
				}
				ag.active.plainArrayIteratorIndex(o, j)
				it = heap.Number(it.Number() + 1)
			} else if !ag.active.IteratorStep(it, next) {
				it, next = heap.Undefined, heap.Undefined
			}
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = it
			regs[i.A+1] = next
		case bytecode.OpIterRest:
			ag.frames[len(ag.frames)-1].pc = pc
			if heap.PollerInterrupted(&ag.space.Poller) {
				ag.Poll()
			}
			it, next := regs[i.B], regs[i.B+1]
			regs[i.B] = heap.Undefined
			regs[i.B+1] = heap.Undefined
			if it.IsNumber() {
				if a, ok := heap.RealmNewArraySlice(ag.active.realmPart, heap.ValueRawObject(next), uint32(it.Number())); ok {
					regs[i.A] = heap.RawObjectValue(a)
					continue
				}
			}
			a := ag.active.iteratorRest(it, next)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = heap.RawObjectValue(a)
		case bytecode.OpIterNextPair:
			// The elements of the next value go to their registers without the value when nothing
			// can tell. When the step has run and something can tell, the pair becomes the value of
			// the following OpIterNext, which is skipped. Otherwise the instructions after this one
			// step the iterator, which is already cleared when the step found it finished.
			b := fp.Code()[pc].A
			pc++
			it, next := regs[i.B], regs[i.B+1]
			if it.IsUndefined() {
				continue
			}
			if it.IsNumber() {
				// A plain array iterated by index, whose element is itself a plain array of at
				// least two elements.
				o, j := heap.ValueRawObject(next), uint32(it.Number())
				if j >= heap.ObjectLength(o) || uint(j) >= uint(heap.ObjectRaw(o).BoxedElemCount()) {
					continue
				}
				e := heap.ValueRawObject(heap.ObjectRaw(o).Elem(int(j)))
				if e == nil || heap.ObjectShape(e) != heap.RealmArrayShape(&ag.active.realm.realmPart) || heap.ObjectLength(e) < 2 || !heap.SpacePairDestructuringPlain(&ag.space, ag.active.realmPart) {
					continue
				}
				raw := heap.ObjectRaw(e)
				var v0, v1 heap.Value
				if raw.BoxedElemCount() >= 2 {
					v0, v1 = raw.Elem(0), raw.Elem(1)
					if v0.IsHole() || v1.IsHole() {
						continue
					}
				} else if nums := raw.Nums(); len(nums) >= 2 {
					v0, v1 = heap.Number(nums[0]), heap.Number(nums[1])
				} else if ints := raw.Ints(); len(ints) >= 2 {
					v0, v1 = heap.Number(float64(ints[0])), heap.Number(float64(ints[1]))
				} else {
					continue
				}
				heap.ValueUpdateNumber(&regs[i.B], it.Number()+1)
				regs[i.A] = v0
				regs[b] = v1
				pc = int(i.C)
				continue
			}
			if next.IsUndefined() || heap.ObjectFn(heap.ValueRawObject(next)) == nil || heap.PollerInterrupted(&ag.space.Poller) {
				continue
			}
			var x, y heap.Value
			var st quiet.PairStep
			pairRealm := ag.active.realmPart
			if !ag.disableQuietKernels {
				if step := iteratorPairStepOf(heap.ObjectFn(heap.ValueRawObject(next)), ag.active.realmPart); step != nil {
					x, y, st = step(heap.IteratorState(it))
					if st == quiet.PairYielded {
						pairRealm = heap.ObjectShape(heap.ValueRawObject(it)).Realm()
					}
					goto pairStepDone
				}
			}
			if heap.ValueRawObject(next) == heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicArrayIteratorPrototypeNext) {
				// Reading an array entry can run JavaScript. A throwing step finishes the iterator.
				ag.frames[len(ag.frames)-1].pc = pc
				regs[i.B] = heap.Undefined
				x, y, st = ag.active.arrayIteratorPairStep(it, next)
				regs = ag.reload(regs, ag.frameBase(), fp)
				regs[i.B] = it
			} else {
				continue
			}
		pairStepDone:
			switch st {
			case quiet.PairYielded:
				if !heap.SpacePairDestructuringPlain(&ag.space, pairRealm) {
					// The outer iterator has stepped. Supply its pair to the ordinary binding.
					regs[fp.Code()[pc].A] = heap.RawObjectValue(pairRealm.NewArrayPair(x, y))
					pc++
					continue
				}
				regs[i.A] = x
				regs[b] = y
				pc = int(i.C)
			case quiet.PairDone:
				regs[i.B] = heap.Undefined
			}
			// A finished iterator is left for the step after this instruction.
		case bytecode.OpIterClose:
			it := regs[i.A]
			if heap.ValueRawObject(it) == nil {
				continue
			}
			regs[i.A] = heap.Undefined
			ag.frames[len(ag.frames)-1].pc = pc
			pending := i.B >= 0 && heap.ValueRawObject(regs[i.B]) != closeSignal
			if it.IsNumber() {
				o := heap.ValueRawObject(regs[i.A+1])
				regs[i.A+1] = heap.Undefined
				ag.active.closePlainArrayIterator(o, uint32(it.Number()), pending)
			} else {
				ag.active.iteratorClose(it, pending)
			}
			regs = ag.reload(regs, ag.frameBase(), fp)
		case bytecode.OpIterCall:
			ag.frames[len(ag.frames)-1].pc = pc
			{
				it := regs[i.B]
				m := ag.active.GetMethod(it, fp.Keys()[i.C])
				regs = ag.reload(regs, ag.frameBase(), fp)
				if m == nil {
					regs[i.A] = heap.Undefined
					regs[i.A+1] = heap.False
					continue
				}
				r := ag.active.Call(m, it, regs[i.A])
				regs = ag.reload(regs, ag.frameBase(), fp)
				regs[i.A] = r
				regs[i.A+1] = heap.True
			}
		case bytecode.OpIterReturn:
			ag.frames[len(ag.frames)-1].pc = pc
			{
				it := regs[i.B]
				regs[i.B] = heap.Undefined
				r, ok := ag.active.iterReturn(it)
				regs = ag.reload(regs, ag.frameBase(), fp)
				regs[i.A] = r
				regs[i.A+1] = heap.Bool(ok)
			}
		case bytecode.OpIterCheckResult:
			if !regs[i.A].IsObject() {
				ag.frames[len(ag.frames)-1].pc = pc
				ag.active.throwNotIterResult(regs[i.A])
			}
		case bytecode.OpIterResultValue:
			ag.frames[len(ag.frames)-1].pc = pc
			{
				v, done := ag.active.iterResultValue(regs[i.B])
				regs = ag.reload(regs, ag.frameBase(), fp)
				if done {
					pc = int(i.C)
					continue
				}
				regs[i.A] = v
			}

		case bytecode.OpUsing, bytecode.OpDisposeBegin, bytecode.OpDisposeStep, bytecode.OpDisposeError, bytecode.OpDisposeEnd:
			var threw bool
			pc, regs, threw = ag.execDisposeOp(ag.active, fp, i, pc, regs)
			if threw {
				goto throw
			}

		case bytecode.OpWith, bytecode.OpPopScope, bytecode.OpResolveName, bytecode.OpGetScoped,
			bytecode.OpSetScoped, bytecode.OpDeleteScoped, bytecode.OpDeleteName,
			bytecode.OpCaptureScopes, bytecode.OpEvalScope, bytecode.OpScopeThis, bytecode.OpDeclareEvalVar:
			regs = ag.execDynamicScopeOp(ag.active, fp, i, pc, regs)

		default:
			panic("engine: unknown opcode")
		}
		continue

	arith:
		{
			ag.frames[len(ag.frames)-1].pc = pc
			op := i.Op
			if op == bytecode.OpMulAdd || op == bytecode.OpMulSub {
				op = bytecode.OpMul
			}
			v := ag.active.arith(op, regs[i.B], regs[i.C])
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = v
			continue
		}

	arithK:
		{
			ag.frames[len(ag.frames)-1].pc = pc
			var rhs heap.Value
			switch i.Op {
			case bytecode.OpBitOrK, bytecode.OpBitAndK, bytecode.OpShlK, bytecode.OpShrK, bytecode.OpUShrK:
				rhs = heap.Number(float64(i.C))
			default:
				rhs = fp.Consts()[i.C]
			}
			v := ag.active.arith(i.Op.RegOperand(), regs[i.B], rhs)
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[i.A] = v
			continue
		}

	readProperty:
		{
			fr := &ag.frames[len(ag.frames)-1]
			base, dst := fr.base, i.A
			fr.pc = pc
			var val heap.Value
			var getter *heap.Object
			switch i.Op {
			case bytecode.OpGetProp, bytecode.OpGetPropChain, bytecode.OpGetPropAdd, bytecode.OpGetMethod, bytecode.OpGetLength, bytecode.OpGetArgsLength:
				val, getter = ag.active.getNamedAtSite(receiver, name, site)
			case bytecode.OpGetIndex, bytecode.OpGetArgsIndex:
				val, getter = ag.active.getValue(receiver, key)
			case bytecode.OpGetIndexInt, bytecode.OpGetArgsIndexInt:
				val, getter = ag.active.getIndex(receiver, uint32(i.C))
			case bytecode.OpCopyPropToGlobal:
				// The following global store owns the cache and fills it only for writable bindings.
				val = ag.active.resolveGlobal(fp.Keys()[fp.Code()[i.C-1].B], nil)
			case bytecode.OpResolveGlobal:
				val = ag.active.resolveGlobal(fp.Keys()[i.B], &fp.Globals()[i.C])
			case bytecode.OpGetGlobal, bytecode.OpGetGlobalOrUndef:
				val = ag.active.getGlobal(fp.Keys()[i.B], &fp.Globals()[i.C], i.Op == bytecode.OpGetGlobalOrUndef, i.Strict())
			default:
				panic("engine: unexpected property read opcode: " + i.Op.String())
			}
			regs = ag.reload(regs, base, fp)
			if getter != nil {
				f, callThis, argc, ret = getter, receiver, 0, dst
				goto callAbove
			}
			regs[dst] = val
			continue
		}

	writeProperty:
		{
			fr := &ag.frames[len(ag.frames)-1]
			base := fr.base
			switch i.Op {
			case bytecode.OpSetProp:
				if setter == nil {
					fr.pc = pc
					var ok bool
					setter, ok = ag.active.setNamed(receiver, name, rhs, site)
					if !ok && i.Strict() {
						ag.active.throwReadOnly(receiver, heap.NamedKey(name))
					}
				}
			case bytecode.OpSetGlobal:
				fr.pc = pc
				ag.active.setGlobal(fp.Keys()[i.B], rhs, &fp.Globals()[i.C], i.Strict())
			case bytecode.OpPutGlobal:
				fr.pc = pc
				ag.active.putGlobal(fp.Keys()[i.B], rhs, &fp.Globals()[i.C], i.Strict())
			case bytecode.OpSetIndex, bytecode.OpSetIndexInt:
				fr.pc = pc
				setter = ag.active.setValue(receiver, key, rhs, i.Strict())
			default:
				panic("engine: unexpected property write opcode: " + i.Op.String())
			}
			if setter != nil {
				argBase = ag.frames[len(ag.frames)-1].top()
				if !ag.hasStack(argBase + 1) {
					ag.growStack(argBase + 1)
				}
				ag.stack[argBase] = rhs
			}
			// Both the lookup and making room for a setter argument can move the stack.
			regs = ag.reload(regs, base, fp)
			if setter != nil {
				f, callThis, argc, ret, isNew, newTarget = setter, receiver, 1, int32(fp.Nregs()), false, nil
				goto call
			}
			continue
		}

	callAbove:
		// A call without arguments, such as a getter.
		argBase = ag.frames[len(ag.frames)-1].top()
		isNew, newTarget = false, nil
		goto call

	forward:
		// A call with the arguments of the running function.
		if (i.Op == bytecode.OpCallFwd || i.Op == bytecode.OpTailCallFwd) && (!regs[i.C].IsUndefined() || !heap.SpaceArrayIterationUnmodified(&ag.space, ag.active.realmPart)) {
			ag.frames[len(ag.frames)-1].pc = pc
			args := ag.active.spreadArgs(ag.active.forwardedArguments(i.C))
			ret, isNew, newTarget = i.A, false, nil
			argBase = ag.frames[len(ag.frames)-1].top()
			argc = ag.placeSpreadArgs(ag.active, args, argBase, pc)
			regs = ag.reload(regs, ag.frameBase(), fp)
		} else {
			cur := &ag.frames[len(ag.frames)-1]
			argc, ret, isNew, newTarget = cur.argc, i.A, false, nil
			argBase = cur.top()
			if !ag.hasStack(argBase + argc) {
				ag.growStack(argBase + argc)
			}
			regs = ag.reload(regs, cur.base, fp)
			n := min(argc, fp.Nparams())
			heap.Copy(&ag.Poller, ag.stack[argBase:], slices.Clip(regs)[:n])
			heap.Copy(&ag.Poller, ag.stack[argBase+n:], ag.extraArgs(cur))
		}
		if i.Op == bytecode.OpTailApplyFwd || i.Op == bytecode.OpTailCallFwd {
			goto tailCall
		}
		goto call

	callRegs:
		argBase = ag.placeCallArgs(firstArgReg, argc)

	call:
		// regs is current and the arguments are on the stack from argBase on.
		{
			if heap.PollerInterrupted(&ag.space.Poller) {
				ag.frames[len(ag.frames)-1].pc = pc
				ag.Poll()
				regs = ag.reload(regs, ag.frameBase(), fp)
			}
			if f == nil || heap.ObjectFn(f) == nil {
				ag.frames[len(ag.frames)-1].pc = pc
				ag.active.throwNotCallable(fp, pc, slices.Clip(regs))
			}
			fn := heap.ObjectFn(f)
			if c := fn.Code(); c != nil && !c.IsGenerator() && !c.IsAsync() && (!fn.IsClassConstructor() || isNew || newTarget != nil) {
				if len(ag.frames) >= maxFrames {
					ag.frames[len(ag.frames)-1].pc = pc
					ag.active.ThrowRangeError("maximum call stack size exceeded")
				}
				if site := c.ReturnedProperty(); site != nil && !isNew && newTarget == nil && c.Realm() == fp.Realm() && callThis.IsObject() {
					s := heap.ObjectShape(heap.ValueRawObject(callThis))
					e := site.Entry(s)
					if e == nil {
						if p := site.Overflow(); p != nil {
							e = p.Entry(s)
						}
					}
					if e != nil {
						if e.Kind() == heap.CacheOwn {
							if validateExec {
								ag.active.checkReturnedProperty(c, callThis, e)
							}
							regs[ret] = heap.ObjectRaw(heap.ValueRawObject(callThis)).Slot(int(e.Slot()))
							continue
						} else if e.Kind() == heap.CacheProto && e.Epoch() == heap.SpaceProtoEpoch(&ag.space) {
							if validateExec {
								ag.active.checkReturnedProperty(c, callThis, e)
							}
							regs[ret] = *e.Ref()
							continue
						}
					}
				}
				if c.SimpleNewWrapper() != nil && !isNew && newTarget == nil && c.Realm() == fp.Realm() && !heap.PollerInterrupted(&ag.space.Poller) && len(ag.frames)+1 < maxFrames {
					if v, ok := ag.trySimpleNewWrapper(ag.active, fp, c, ag.stack[argBase:argBase+argc]); ok {
						regs[ret] = v
						continue
					}
				}
				ag.frames[len(ag.frames)-1].pc = pc
				base := ag.pushFrame(f, callThis, argBase, argc, ret, isNew, newTarget)
				fp = c
				regs = ag.stack[base : base+c.Nregs()+1]
				pc = 0
				if r := c.ThisReg(); r >= 0 {
					// Do what the first instruction does, and start after it.
					if t := ag.frames[len(ag.frames)-1].this; !c.ThisSloppy() || t.IsObject() {
						regs[r] = t
						pc = 1
					}
				}
				if fp.Realm() != ag.active.realmPart {
					goto enter
				}
				continue
			}
			if info := fn.Info(); info != nil {
				// The instructions that construct with a native function call Construct.
				if validateExec && (isNew || newTarget != nil) {
					panic("engine: construction in a call of a native function")
				}
				if argc == 2 && f == heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicFunctionPrototypeApply) && !callThis.IsUndefined() && heap.ValueRawObject(callThis) == heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicStringPrototypeConcat) {
					arg0, arg1 := ag.stack[argBase], ag.stack[argBase+1]
					if arg0.IsString() && arg1.IsObject() && heap.ObjectElemCount(heap.ValueRawObject(arg1)) <= MaxCallArgs {
						if v, ok := heap.RealmConcatASCIIStringsFromArray(ag.active.realmPart, arg0, heap.ValueRawObject(arg1)); ok {
							regs[ret] = v
							if i.Op == bytecode.OpCall || i.Op == bytecode.OpCallUndef {
								enterQuiet = true
							}
							continue
						}
					}
				}
				if !ag.disableQuietKernels && info.Native().HasFast() {
					k := nativeFastOf(info.Native())
					canQuiet := (i.Op == bytecode.OpCall || i.Op == bytecode.OpCallUndef) &&
						info.Realm() == ag.active.realmPart && info.Extremum() == extremumNone &&
						f != heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicArrayPrototypePush) &&
						f != heap.RealmIntrinsic(&ag.active.realm.realmPart, heap.IntrinsicArrayPrototypePop) &&
						k.contract.Frame == FrameUnobservable && (k.contract.Pace == PaceShort || k.contract.Pace == PacePolled)
					if argc == 1 && k.number1 != nil {
						if a := ag.stack[argBase]; a.IsNumber() {
							heap.SetNumber(&regs[ret], k.number1(a.Number()))
							if canQuiet {
								enterQuiet = true
							}
							continue
						}
					} else if argc == 2 && k.number2 != nil {
						if a, b := ag.stack[argBase], ag.stack[argBase+1]; a.IsNumber() && b.IsNumber() {
							heap.SetNumber(&regs[ret], k.number2(a.Number(), b.Number()))
							if canQuiet {
								enterQuiet = true
							}
							continue
						}
					}
					// Numeric kernels cannot observe the frame. Record the call for the other paths.
					ag.frames[len(ag.frames)-1].pc = pc
					if !methodDeclined && info.Realm() == ag.active.realmPart {
						discard := (i.Op == bytecode.OpCall || i.Op == bytecode.OpCallUndef || i.Op == bytecode.OpCallCall) && i.Discard()
						if v, ok := k.callMethod(info.Realm(), callThis, ag.stack[argBase:argBase+argc:argBase+argc], discard); ok {
							regs[ret] = v
							if canQuiet {
								enterQuiet = true
							}
							continue
						}
					}
				} else {
					ag.frames[len(ag.frames)-1].pc = pc
				}
				// A native function of the current realm and a proxy are called directly.
				if info.Realm() == ag.active.realmPart || info.Realm() == nil {
					if !ag.hasStack(argBase + argc) {
						ag.growStack(argBase + argc)
					}
					saved := ag.sp
					ag.sp = argBase + argc
					r := ag.active.invokeNative(f, callThis, ag.stack[argBase:argBase+argc:argBase+argc], nil)
					ag.sp = saved
					regs = ag.reload(regs, ag.frameBase(), fp)
					regs[ret] = r
					continue
				}
			} else {
				ag.frames[len(ag.frames)-1].pc = pc
			}
			if fn.Bound() != nil && !isNew && newTarget == nil && len(fn.Bound().Args()) == 0 {
				f, callThis = ag.unbindPlain(f)
				goto call
			}
			if c := fn.Code(); c != nil && c.IsGenerator() && !c.IsAsync() && fn.Bound() == nil {
				// Run the generator up to its initial suspension as an ordinary frame.
				ag.active.pushGenerator(f, callThis, ag.stack[argBase:argBase+argc], ret)
				fr := &ag.frames[len(ag.frames)-1]
				fp = fr.fp
				regs = fr.gen.regs
				pc = 0
				if fp.Realm() != ag.active.realmPart {
					goto enter
				}
				continue
			}
			if !ag.hasStack(argBase + argc) {
				ag.growStack(argBase + argc)
			}
			saved := ag.sp
			ag.sp = argBase + argc
			r := ag.active.callSlow(f, callThis, ag.stack[argBase:argBase+argc:argBase+argc], isNew, newTarget)
			ag.sp = saved
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[ret] = r
			continue
		}

	tailCall:
		// A call in tail position, whose arguments are on the stack from argBase on.
		{
			n := len(ag.frames) - 1
			cur := &ag.frames[n]
			cur.pc = pc
			if f == nil || heap.ObjectFn(f) == nil || cur.isNew || cur.newTarget != nil {
				regs = ag.reload(regs, ag.frameBase(), fp)
				goto call
			}
			// PrepareForTailCall (ECMA-262 15.10.3): retire the tail-calling frame before
			// entering the callee or running proxy trap lookups and CreateListFromArrayLike
			// during unbinding, while keeping the tail-calling frame's realm active until
			// unbinding switches to a built-in's realm or the callee pushes its own context.
			start := cur.base
			if cur.extraBase >= 0 {
				start = cur.extraBase - cur.fp.Nparams()
			}
			callerRet := cur.ret
			if len(ag.openUpvals) > 0 {
				ag.closeUpvals(start)
			}
			end := max(ag.sp, argBase+argc)
			if argBase != start {
				dst, src := ag.stack[start:start+argc], ag.stack[argBase:argBase+argc]
				if !tryCopyArgs(dst, src) {
					copyWithinSlow(ag.active, dst, src, start > argBase)
				}
			}
			*cur = frame{}
			ag.frames = ag.frames[:n]
			if validateExec {
				ag.checks.forget(n)
			}
			argBase = start
			ag.sp = start + argc
			if ag.sp < end {
				if slots := ag.stack[ag.sp:end]; !tryClearArgs(slots) {
					poll.Clear(&ag.Poller, slots)
				}
			}
			var ucx *ExecutionContext
			ucx, f, callThis, argBase, argc = ag.active.unbind(f, callThis, argBase, argc)
			if ucx != ag.active {
				ag.install(ucx)
			}
			if ag.active.replaceFrame(f, callThis, start, argBase, argc, callerRet) {
				fr := &ag.frames[len(ag.frames)-1]
				fp = fr.fp
				regs = ag.stack[fr.base : fr.base+fp.Nregs()+1]
				pc = 0
				if fp.Realm() != ag.active.realmPart {
					goto enter
				}
				continue
			}
			if !ag.hasStack(argBase + argc) {
				ag.growStack(argBase + argc)
			}
			ag.sp = argBase + argc
			r := ag.active.callSlow(f, callThis, ag.stack[argBase:argBase+argc:argBase+argc], false, nil)
			if end := ag.sp; start < end {
				if slots := ag.stack[start:end]; !tryClearArgs(slots) {
					poll.Clear(&ag.Poller, slots)
				}
			}
			if n == stop {
				ag.sp = start
				return r, execReturn
			}
			fr := &ag.frames[n-1]
			fp = fr.fp
			pc = fr.pc
			regs = fr.registers(ag.stack)
			ag.sp = fr.top()
			regs[callerRet] = r
			if fp.Realm() != ag.active.realmPart {
				goto enter
			}
			continue
		}

	construct:
		// new f(...) for anything but a plain constructor function.
		{
			ag.frames[len(ag.frames)-1].pc = pc
			if f == nil || heap.ObjectFn(f) == nil || !ag.active.IsConstructor(f) {
				ag.active.throwNotConstructor(fp, pc, slices.Clip(regs))
			}
			if !ag.hasStack(argBase + argc) {
				ag.growStack(argBase + argc)
			}
			saved := ag.sp
			ag.sp = argBase + argc
			r := ag.active.Construct(f, ag.stack[argBase:argBase+argc:argBase+argc], f)
			ag.sp = saved
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[ret] = heap.RawObjectValue(r)
			continue
		}

	superCall:
		// super(...): f is the super constructor and newTarget the new.target of the running one.
		{
			ag.frames[len(ag.frames)-1].pc = pc
			parent := f
			if parent == nil || heap.ObjectFn(parent) == nil || !ag.active.IsConstructor(parent) {
				ag.active.ThrowTypeError("super constructor is not a constructor")
			}
			if pfn := heap.ObjectFn(parent); pfn.Code() != nil && pfn.Bound() == nil && pfn.Info() == nil &&
				!pfn.Code().IsGenerator() && !pfn.Code().IsAsync() && pfn.Code().Realm() == fp.Realm() &&
				!heap.PollerInterrupted(&ag.space.Poller) && len(ag.frames) < maxFrames {
				pCode := pfn.Code()
				if pCode.Caches() == nil {
					pCode.Prepare()
				}
				var superThis heap.Value
				superIsNew := !pfn.IsDerived()
				if superIsNew {
					if !ag.hasStack(argBase + argc) {
						ag.growStack(argBase + argc)
					}
					saved := ag.sp
					ag.sp = argBase + argc
					proto := ag.active.GetPrototypeFromConstructor(newTarget, heap.IntrinsicObjectPrototype)
					ag.sp = saved
					shape := heap.SpaceShapeForRealm(ag.active.space, proto, pCode.Realm())
					superThis = heap.RawObjectValue(heap.NewInstance(shape))
				}
				base := ag.pushFrame(parent, superThis, argBase, argc, ret, superIsNew, newTarget)
				fp = pCode
				pc = 0
				regs = ag.stack[base : base+fp.Nregs()+1]
				if superIsNew {
					if r := fp.ThisReg(); r >= 0 {
						regs[r] = superThis
						pc = 1
					}
				}
				continue
			}
			if !ag.hasStack(argBase + argc) {
				ag.growStack(argBase + argc)
			}
			saved := ag.sp
			ag.sp = argBase + argc
			r := ag.active.Construct(parent, ag.stack[argBase:argBase+argc:argBase+argc], newTarget)
			ag.sp = saved
			regs = ag.reload(regs, ag.frameBase(), fp)
			regs[ret] = heap.RawObjectValue(r)
			continue
		}

	throw:
		ag.frames[len(ag.frames)-1].pc = pc
		if v, st := ag.unwind(stop); st != execCatch {
			return v, st
		}
		if heap.PollerInterrupted(&ag.space.Poller) {
			ag.Poll()
		}
		{
			fr := &ag.frames[len(ag.frames)-1]
			fp = fr.fp
			pc = fr.pc
			regs = fr.registers(ag.stack)
			if fp.Realm() == ag.active.realmPart {
				continue
			}
		}

	enter:
		// The frame that runs from here on belongs to another realm than the active context.
		// The branch on ok is well predicted, so the loads through the context need not wait for it.
		if cx, ok := heap.RealmOwner(fp.Realm()).(*ExecutionContext); ok {
			ag.install(cx)
		}
	}
}
