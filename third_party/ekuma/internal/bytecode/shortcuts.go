// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package bytecode

import (
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// LeafKind identifies a frameless leaf function shortcut pattern.
type LeafKind uint8

const (
	LeafNone LeafKind = iota
	LeafReturnConst
	LeafReturnParam
	LeafStepUpval
	LeafBinaryNum
	LeafParamProp
	LeafParamInstanceof
	LeafThisPropLength
	LeafThisPropIndex
	LeafThisPropSetGlobal
	LeafThisPropBitGlobal
	LeafThisPropBitOrEqGlobal
	LeafThisPropCmpGlobalProp
	LeafThisPropSelect
	LeafThisPropSetConst
)

// ConstSpecKind identifies how a static shortcut constant is encoded.
type ConstSpecKind uint8

const (
	ConstSpecUndef ConstSpecKind = iota
	ConstSpecNull
	ConstSpecFalse
	ConstSpecTrue
	ConstSpecInt
	ConstSpecPool
)

// ConstSpec describes a constant value referenced by a static shortcut.
type ConstSpec struct {
	Kind ConstSpecKind

	// Value is an immediate int32 for [ConstSpecInt] or an index into [Func.Consts] for [ConstSpecPool].
	Value int32
}

// LeafDesc describes a static frameless leaf shortcut on a [Func].
type LeafDesc struct {
	Kind    LeafKind
	Op      Opcode
	Index   int32
	Index2  int32
	Cache   int32
	Cache2  int32
	Cache3  int32
	Cache4  int32
	Global  int32
	Global2 int32
	Const   ConstSpec
	Step    float64
}

// CtorFieldKind identifies how a field in a simple constructor is initialized.
type CtorFieldKind uint8

const (
	CtorFieldParam CtorFieldKind = iota
	CtorFieldConst
	CtorFieldParamOrDefault
	CtorFieldParamOrFalsyDefault
)

// CtorFieldSpec describes one own-property initialization in a simple constructor.
type CtorFieldSpec struct {
	Key     int32
	Kind    CtorFieldKind
	Param   int32
	Default ConstSpec
}

// ForwardCtorSpec describes a constructor that forwards to this.<method>.apply(this, arguments).
type ForwardCtorSpec struct {
	MethodKey int32
	ApplyKey  int32
}

// SimpleNewWrapperSpec describes a function whose body is `return new GlobalCtor(arg0, ...)`.
type SimpleNewWrapperSpec struct {
	Global         int32
	Site           int32
	Params         []int32
	IdentityParams bool
}

// FuncShortcuts holds static index-based shortcut descriptors precomputed on a [Func].
type FuncShortcuts struct {
	// ReturnedPropertySite is the cache site index when the function returns this.x, or -1.
	ReturnedPropertySite int32

	Leaf             *LeafDesc
	SimpleCtor       []CtorFieldSpec
	ForwardCtor      *ForwardCtorSpec
	SimpleNewWrapper *SimpleNewWrapperSpec
}

// AnalyzeShortcuts computes static shortcut descriptors for f and stores them in [Func.Shortcuts].
func (f *Func) AnalyzeShortcuts(poller poll.Poller) {
	f.Shortcuts = nil
	if len(f.Code) == 0 {
		return
	}
	heapRegs := f.IsGenerator || f.IsAsync
	inlineFrames := !heapRegs && !f.IsClassConstructor
	inlineNew := !heapRegs
	thisReg := int32(-1)
	switch i := f.Code[0]; i.Op {
	case OpLoadThis, OpLoadThisSloppy:
		thisReg = i.A
	}

	var leaf *LeafDesc
	if inlineFrames && !f.NeedsExtra {
		leaf = detectLeaf(f, thisReg)
	}

	retPropSite := int32(-1)
	if inlineFrames && thisReg >= 0 && len(f.Code) >= 3 {
		get, ret := f.Code[1], f.Code[2]
		if get.Op == OpGetProp && get.B == thisReg && ret.Op == OpReturn && ret.A == get.A {
			retPropSite = get.C
		}
	}

	var simpleCtor []CtorFieldSpec
	var forwardCtor *ForwardCtorSpec
	if inlineNew && thisReg >= 0 && f.IsConstructor && !f.IsDerived && len(f.Handlers) == 0 && retPropSite < 0 {
		simpleCtor = detectSimpleCtor(poller, f, thisReg)
		if len(simpleCtor) == 0 {
			forwardCtor = detectForwardCtor(f, thisReg)
		}
	}

	var newWrapper *SimpleNewWrapperSpec
	if inlineFrames && !f.NeedsExtra && thisReg < 0 && len(f.Handlers) == 0 && leaf == nil {
		newWrapper = detectSimpleNewWrapper(poller, f)
	}

	if retPropSite < 0 && leaf == nil && len(simpleCtor) == 0 && forwardCtor == nil && newWrapper == nil {
		return
	}
	f.Shortcuts = &FuncShortcuts{
		ReturnedPropertySite: retPropSite,
		Leaf:                 leaf,
		SimpleCtor:           simpleCtor,
		ForwardCtor:          forwardCtor,
		SimpleNewWrapper:     newWrapper,
	}
}

func loadConstSpec(in Instr) (ConstSpec, bool) {
	switch in.Op {
	case OpLoadNull:
		return ConstSpec{Kind: ConstSpecNull}, true
	case OpLoadTrue:
		return ConstSpec{Kind: ConstSpecTrue}, true
	case OpLoadFalse:
		return ConstSpec{Kind: ConstSpecFalse}, true
	case OpLoadUndef:
		return ConstSpec{Kind: ConstSpecUndef}, true
	case OpLoadInt:
		return ConstSpec{
			Kind:  ConstSpecInt,
			Value: in.B,
		}, true
	case OpLoadK:
		return ConstSpec{
			Kind:  ConstSpecPool,
			Value: in.B,
		}, true
	}
	return ConstSpec{}, false
}

// isArrayIndexKey reports whether s is a canonical ECMAScript array index (0..2^32-2).
func isArrayIndexKey(s wtf8.String) bool {
	n := len(s)
	if n == 0 || n > 10 {
		return false
	}
	if s[0] == '0' {
		return n == 1
	}
	var v uint64
	for i := range n {
		c := s[i]
		if c < '0' || c > '9' {
			return false
		}
		v = v*10 + uint64(c-'0')
	}
	return v < 0xffffffff
}

func detectSimpleCtor(poller poll.Poller, f *Func, thisReg int32) []CtorFieldSpec {
	code := f.Code
	// The shortcut takes the arguments from the call, which loading this would change.
	if int(thisReg) < f.NumParams {
		return nil
	}
	var fields []CtorFieldSpec
	var defaultKind [MaxInlineObjectValues]CtorFieldKind
	var paramDefaults [MaxInlineObjectValues]ConstSpec
	var pacer poll.Pacer
	addField := func(cf CtorFieldSpec) bool {
		keyStr := f.Keys[cf.Key]
		if isArrayIndexKey(keyStr) {
			return false
		}
		for _, prev := range fields {
			pacer.Step(poller)
			if f.Keys[prev.Key] == keyStr {
				return false
			}
		}
		fields = append(fields, cf)
		return true
	}
	pc := 1
	if f.IsClassConstructor && len(code) >= 3 &&
		code[1].Op == OpLoadCallee && int(code[1].A) >= f.NumParams &&
		code[2].Op == OpInitFields && code[2].A == code[1].A && code[2].B == thisReg {
		pc = 3
	}
	for pc < len(code) {
		pacer.Step(poller)
		in := code[pc]
		switch in.Op {
		case OpReturnUndef:
			if len(fields) == 0 {
				return nil
			}
			return fields
		case OpReturn:
			if in.A != thisReg || len(fields) == 0 {
				return nil
			}
			return fields
		case OpJumpIfNotUndef:
			if in.A != int32(pc+2) || in.B < 0 || int(in.B) >= f.NumParams || int(in.B) >= len(defaultKind) || defaultKind[in.B] != 0 || pc+1 >= len(code) {
				return nil
			}
			load := code[pc+1]
			if load.A != in.B {
				return nil
			}
			val, ok := loadConstSpec(load)
			if !ok {
				return nil
			}
			defaultKind[in.B] = CtorFieldParamOrDefault
			paramDefaults[in.B] = val
			pc += 2
		case OpJumpIf:
			// Leading `if (!param) param = const`.
			if in.A != int32(pc+2) || in.B < 0 || int(in.B) >= f.NumParams || int(in.B) >= len(defaultKind) || defaultKind[in.B] != 0 || pc+1 >= len(code) {
				return nil
			}
			load := code[pc+1]
			if load.A != in.B {
				return nil
			}
			val, ok := loadConstSpec(load)
			if !ok {
				return nil
			}
			defaultKind[in.B] = CtorFieldParamOrFalsyDefault
			paramDefaults[in.B] = val
			pc += 2
		case OpMove:
			// Inline `this.k = param || const`:
			// OpMove tmp, param; OpJumpIf pc+3, tmp; OpLoad* tmp, const; OpSetProp* this, k, tmp.
			if pc+3 >= len(code) || len(fields) >= MaxInlineObjectValues {
				return nil
			}
			tmp, param := in.A, in.B
			if int(tmp) < f.NumParams || tmp == thisReg || param < 0 || int(param) >= f.NumParams {
				return nil
			}
			if int(param) < len(defaultKind) && defaultKind[param] != 0 {
				return nil
			}
			jmp := code[pc+1]
			load := code[pc+2]
			set := code[pc+3]
			if jmp.Op != OpJumpIf || jmp.A != int32(pc+3) || jmp.B != tmp || load.A != tmp {
				return nil
			}
			val, ok := loadConstSpec(load)
			if !ok {
				return nil
			}
			if set.Op != OpSetProp || set.A != thisReg || set.C != tmp {
				return nil
			}
			if !addField(CtorFieldSpec{
				Key:     set.B,
				Kind:    CtorFieldParamOrFalsyDefault,
				Param:   param,
				Default: val,
			}) {
				return nil
			}
			pc += 4
		case OpJumpIfNot:
			// Inline `this.k = param ? param : const`:
			// OpJumpIfNot pc+3, param; OpMove tmp, param; OpJump pc+4; OpLoad* tmp, const; OpSetProp* this, k, tmp.
			if pc+4 >= len(code) || len(fields) >= MaxInlineObjectValues {
				return nil
			}
			param := in.B
			if in.A != int32(pc+3) || param < 0 || int(param) >= f.NumParams {
				return nil
			}
			if int(param) < len(defaultKind) && defaultKind[param] != 0 {
				return nil
			}
			mv := code[pc+1]
			jmp := code[pc+2]
			load := code[pc+3]
			set := code[pc+4]
			tmp := mv.A
			if mv.Op != OpMove || mv.B != param || int(tmp) < f.NumParams || tmp == thisReg {
				return nil
			}
			if jmp.Op != OpJump || jmp.A != int32(pc+4) || load.A != tmp {
				return nil
			}
			val, ok := loadConstSpec(load)
			if !ok {
				return nil
			}
			if set.Op != OpSetProp || set.A != thisReg || set.C != tmp {
				return nil
			}
			if !addField(CtorFieldSpec{
				Key:     set.B,
				Kind:    CtorFieldParamOrFalsyDefault,
				Param:   param,
				Default: val,
			}) {
				return nil
			}
			pc += 5
		case OpSetProp:
			if in.A != thisReg || in.C < 0 || int(in.C) >= f.NumParams || in.C == thisReg || len(fields) >= MaxInlineObjectValues {
				return nil
			}
			cf := CtorFieldSpec{
				Key:   in.B,
				Kind:  CtorFieldParam,
				Param: in.C,
			}
			if int(in.C) < len(defaultKind) && defaultKind[in.C] != 0 {
				cf.Kind = defaultKind[in.C]
				cf.Default = paramDefaults[in.C]
			}
			if !addField(cf) {
				return nil
			}
			pc++
		case OpLoadNull, OpLoadTrue, OpLoadFalse, OpLoadUndef, OpLoadInt, OpLoadK:
			if int(in.A) < f.NumParams || in.A == thisReg || pc+1 >= len(code) || len(fields) >= MaxInlineObjectValues {
				return nil
			}
			set := code[pc+1]
			if set.Op != OpSetProp || set.A != thisReg || set.C != in.A {
				return nil
			}
			val, _ := loadConstSpec(in)
			if !addField(CtorFieldSpec{
				Key:     set.B,
				Kind:    CtorFieldConst,
				Default: val,
			}) {
				return nil
			}
			pc += 2
		default:
			return nil
		}
	}
	return nil
}

func detectForwardCtor(f *Func, thisReg int32) *ForwardCtorSpec {
	code := f.Code
	if len(code) != 6 && !(len(code) == 7 && code[5].Op == OpReturn && code[6].Op == OpReturnUndef) {
		return nil
	}
	// The shortcut takes the arguments from the call, which loading this would change.
	if int(thisReg) < f.NumParams {
		return nil
	}
	get := code[1]
	if (get.Op != OpGetProp && get.Op != OpGetPropChain) || get.B != thisReg || get.A == thisReg {
		return nil
	}
	// OpGetMethod writes gm.A and gm.A+1, and OpApplyFwd can write every register from gm.A+2 on.
	gm := code[2]
	if gm.B != get.A || (gm.Op != OpGetMethod && (gm.Op != OpGetProp || get.A != gm.A+1)) || thisReg >= gm.A {
		return nil
	}
	ap := code[3]
	if ap.Op != OpApplyFwd || ap.B != gm.A || ap.C != thisReg {
		return nil
	}
	// ex.A holds the arguments object once materialized, so it starts undefined.
	ex := code[4]
	if ex.Op != OpExtra || int(ex.A) < f.NumParams || ex.A == thisReg || ex.A == get.A || ex.A == gm.A || ex.A == gm.A+1 {
		return nil
	}
	ret := code[5]
	if ret.Op != OpReturnUndef && (ret.Op != OpReturn || ret.A != thisReg || ap.A == thisReg) {
		return nil
	}
	return &ForwardCtorSpec{
		MethodKey: get.C,
		ApplyKey:  gm.C,
	}
}

func newLeafDesc(kind LeafKind) *LeafDesc {
	return &LeafDesc{
		Kind:    kind,
		Cache:   -1,
		Cache2:  -1,
		Cache3:  -1,
		Cache4:  -1,
		Global:  -1,
		Global2: -1,
	}
}

func detectLeaf(f *Func, thisReg int32) *LeafDesc {
	code := f.Code
	if thisReg >= 0 {
		// The shortcuts take this and the arguments from the call, so no instruction may write
		// thisReg or a parameter that a later one reads.
		if len(code) >= 4 {
			get, second, ret := code[1], code[2], code[3]
			if get.Op == OpGetProp && get.B == thisReg && ret.Op == OpReturn && ret.A == second.A {
				switch second.Op {
				case OpGetLength:
					if second.B == get.A {
						d := newLeafDesc(LeafThisPropLength)
						d.Cache = get.C
						return d
					}
				case OpGetIndex:
					if second.B == get.A && uint(second.C) < uint(f.NumParams) && second.C != thisReg && second.C != get.A {
						d := newLeafDesc(LeafThisPropIndex)
						d.Cache = get.C
						d.Index = second.C
						return d
					}
				}
			}
			if get.Op == OpGetGlobal && get.A != thisReg &&
				second.Op == OpSetProp &&
				second.A == thisReg && second.C == get.A &&
				ret.Op == OpReturnUndef {
				d := newLeafDesc(LeafThisPropSetGlobal)
				d.Global = get.C
				d.Cache = second.B
				return d
			}
			if val, ok := loadConstSpec(get); ok && get.A != thisReg &&
				second.Op == OpSetProp &&
				second.A == thisReg && second.C == get.A &&
				ret.Op == OpReturnUndef {
				d := newLeafDesc(LeafThisPropSetConst)
				d.Const = val
				d.Cache = second.B
				return d
			}
		}
		if len(code) >= 6 {
			get, g, bit, set, ret := code[1], code[2], code[3], code[4], code[5]
			if get.Op == OpGetProp && get.B == thisReg && get.A != thisReg &&
				g.Op == OpGetGlobal && g.A != get.A && g.A != thisReg &&
				(bit.Op == OpBitAnd || bit.Op == OpBitOr || bit.Op == OpBitXor) &&
				((bit.B == get.A && bit.C == g.A) || (bit.B == g.A && bit.C == get.A)) && bit.A != thisReg &&
				set.Op == OpSetProp &&
				set.A == thisReg && set.C == bit.A &&
				ret.Op == OpReturnUndef {
				d := newLeafDesc(LeafThisPropBitGlobal)
				d.Op = bit.Op
				d.Cache = get.C
				d.Global = g.C
				d.Cache2 = set.B
				return d
			}
			if get.Op == OpGetProp && get.B == thisReg &&
				g.Op == OpGetGlobal && g.A != get.A &&
				bit.Op == OpGetProp && bit.B == g.A && bit.A != get.A &&
				(set.Op == OpEq || set.Op == OpNe || set.Op == OpStrictEq || set.Op == OpStrictNe) &&
				((set.B == get.A && set.C == bit.A) || (set.B == bit.A && set.C == get.A)) &&
				ret.Op == OpReturn && ret.A == set.A {
				d := newLeafDesc(LeafThisPropCmpGlobalProp)
				d.Op = set.Op
				d.Cache = get.C
				d.Global = g.C
				d.Cache2 = bit.C
				return d
			}
		}
		if len(code) >= 9 {
			get, g, gp, jmp, p1, jend, p2, ret := code[1], code[2], code[3], code[4], code[5], code[6], code[7], code[8]
			if get.Op == OpGetProp && get.B == thisReg && get.A != thisReg &&
				g.Op == OpGetGlobal && g.A != get.A && g.A != thisReg &&
				gp.Op == OpGetProp && gp.B == g.A && gp.A != get.A && gp.A != thisReg &&
				(jmp.Op == OpJumpNotEq || jmp.Op == OpJumpNotSEq) && jmp.A == 7 &&
				((jmp.B == get.A && jmp.C == gp.A) || (jmp.B == gp.A && jmp.C == get.A)) &&
				p1.Op == OpGetProp && p1.B == thisReg &&
				jend.Op == OpJump && jend.A == 8 &&
				p2.Op == OpGetProp && p2.B == thisReg && p2.A == p1.A &&
				ret.Op == OpReturn && ret.A == p1.A {
				d := newLeafDesc(LeafThisPropSelect)
				d.Cache = get.C
				d.Global = g.C
				d.Cache2 = gp.C
				d.Cache3 = p1.C
				d.Cache4 = p2.C
				return d
			}
		}
		if len(code) >= 11 {
			get1, g1, bit, zero, ne, jif, get2, g2, eq, ret := code[1], code[2], code[3], code[4], code[5], code[6], code[7], code[8], code[9], code[10]
			if get1.Op == OpGetProp && get1.B == thisReg && get1.A != thisReg &&
				g1.Op == OpGetGlobal && g1.A != get1.A && g1.A != thisReg &&
				bit.Op == OpBitAnd &&
				((bit.B == get1.A && bit.C == g1.A) || (bit.B == g1.A && bit.C == get1.A)) && bit.A != thisReg &&
				zero.Op == OpLoadInt && zero.B == 0 && zero.A != bit.A && zero.A != thisReg &&
				(ne.Op == OpNe || ne.Op == OpStrictNe) &&
				((ne.B == bit.A && ne.C == zero.A) || (ne.B == zero.A && ne.C == bit.A)) && ne.A != thisReg &&
				jif.Op == OpJumpIf && jif.A == 10 && jif.B == ne.A &&
				get2.Op == OpGetProp && get2.B == thisReg && f.Keys[get2.C] == f.Keys[get1.C] &&
				g2.Op == OpGetGlobal && g2.A != get2.A &&
				(eq.Op == OpEq || eq.Op == OpStrictEq) && eq.A == ne.A &&
				((eq.B == get2.A && eq.C == g2.A) || (eq.B == g2.A && eq.C == get2.A)) &&
				ret.Op == OpReturn && ret.A == ne.A {
				d := newLeafDesc(LeafThisPropBitOrEqGlobal)
				d.Cache = get1.C
				d.Global = g1.C
				d.Global2 = g2.C
				return d
			}
		}
		return nil
	}
	first := code[0]
	switch first.Op {
	case OpReturnUndef:
		return newLeafDesc(LeafReturnConst)
	case OpReturn:
		if uint(first.A) < uint(f.NumParams) {
			d := newLeafDesc(LeafReturnParam)
			d.Index = first.A
			return d
		}
		return nil
	}
	if len(code) >= 4 {
		g, inst, extra, ret := code[0], code[1], code[2], code[3]
		if g.Op == OpGetGlobal &&
			inst.Op == OpInstanceof && !inst.FuseCompound() &&
			uint(inst.B) < uint(f.NumParams) && g.A != inst.B && inst.C == g.A &&
			extra.Op == OpExtra &&
			ret.Op == OpReturn && ret.A == inst.A {
			d := newLeafDesc(LeafParamInstanceof)
			d.Index = inst.B
			d.Global = g.C
			d.Cache = extra.A
			return d
		}
	}
	if len(code) < 2 {
		return nil
	}
	ret := code[1]
	if ret.Op == OpReturnUndef {
		switch first.Op {
		case OpIncUpval:
			d := newLeafDesc(LeafStepUpval)
			d.Index = first.A
			d.Step = 1
			return d
		case OpDecUpval:
			d := newLeafDesc(LeafStepUpval)
			d.Index = first.A
			d.Step = -1
			return d
		}
		return nil
	}
	if ret.Op != OpReturn || ret.A != first.A {
		return nil
	}
	if val, ok := loadConstSpec(first); ok {
		d := newLeafDesc(LeafReturnConst)
		d.Const = val
		return d
	}
	switch first.Op {
	case OpMove:
		if uint(first.B) < uint(f.NumParams) {
			d := newLeafDesc(LeafReturnParam)
			d.Index = first.B
			return d
		}
	case OpAdd, OpSub, OpMul:
		if uint(first.B) < uint(f.NumParams) && uint(first.C) < uint(f.NumParams) {
			d := newLeafDesc(LeafBinaryNum)
			d.Op = first.Op
			d.Index = first.B
			d.Index2 = first.C
			return d
		}
	case OpGetProp:
		if uint(first.B) < uint(f.NumParams) {
			d := newLeafDesc(LeafParamProp)
			d.Index = first.B
			d.Cache = first.C
			return d
		}
	}
	return nil
}

func detectSimpleNewWrapper(poller poll.Poller, f *Func) *SimpleNewWrapperSpec {
	code := f.Code
	if len(code) < 4 {
		return nil
	}
	g := code[0]
	if g.Op != OpGetGlobal {
		return nil
	}
	// The shortcut takes the arguments from the call, so the callee and the arguments of OpNew
	// go above the parameters that the moves read.
	base := g.A
	if int(base) < f.NumParams {
		return nil
	}
	pc := 1
	var params []int32
	identity := true
	var pacer poll.Pacer
	for pc+2 < len(code) && code[pc].Op == OpMove {
		pacer.Step(poller)
		if len(params) >= MaxInlineObjectValues {
			return nil
		}
		mv := code[pc]
		j := pc - 1
		if mv.A != base+2+int32(j) || uint(mv.B) >= uint(f.NumParams) {
			return nil
		}
		if mv.B != int32(j) {
			identity = false
		}
		params = append(params, mv.B)
		pc++
	}
	if pc+2 >= len(code) {
		return nil
	}
	opNew, extra, ret := code[pc], code[pc+1], code[pc+2]
	if opNew.Op != OpNew || opNew.B != base || opNew.C != int32(len(params)) {
		return nil
	}
	if extra.Op != OpExtra || ret.Op != OpReturn || ret.A != opNew.A {
		return nil
	}
	return &SimpleNewWrapperSpec{
		Global:         g.C,
		Site:           extra.A,
		Params:         params,
		IdentityParams: identity,
	}
}
