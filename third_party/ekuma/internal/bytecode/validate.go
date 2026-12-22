// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package bytecode

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
)

// The errors that [Func.Validate] reports in a [validationError].
var (
	// errOpcode is an opcode that is unknown or invalid for the function.
	errOpcode = errors.New("bytecode: invalid opcode")

	// errRegister is a register outside the registers of the function.
	errRegister = errors.New("bytecode: register out of range")

	// errIndex is an index outside the elements of the function that it indexes.
	errIndex = errors.New("bytecode: index out of range")

	// errValue is an operand with a value that its kind does not allow.
	errValue = errors.New("bytecode: invalid operand")

	// errTarget is a jump target outside the code or at an [OpExtra].
	errTarget = errors.New("bytecode: invalid jump target")

	// errExtra is an [OpExtra] that no instruction takes, or an instruction without its OpExtra.
	errExtra = errors.New("bytecode: misplaced OpExtra")

	// errSequence is an instruction without the instruction that has to follow it.
	errSequence = errors.New("bytecode: invalid instruction sequence")

	// errSite is a site or a global cache that two instructions share.
	errSite = errors.New("bytecode: shared site")

	// errHandler is an element of [Func.Handlers] outside the code or out of order.
	errHandler = errors.New("bytecode: invalid handler")

	// errPosition is an element of [Func.Positions] outside the code or out of order.
	errPosition = errors.New("bytecode: invalid position")
)

// validationError is an error that [Func.Validate] reports.
type validationError struct {
	// Func is the function with the error, which is the validated one or one nested in it.
	Func *Func

	// PC is the index of the instruction in [Func.Code], or -1 for an error outside the code.
	PC int

	// Op is the opcode at PC, when PC is not -1.
	Op Opcode

	// Err is one of the errors that Validate reports, such as [errRegister].
	Err error

	detail string
}

func (e *validationError) Error() string {
	name := e.Func.Name
	if name == "" {
		name = "<anonymous>"
	}
	where := fmt.Sprintf("function %s of %s", name, e.Func.File)
	if e.PC >= 0 {
		where += fmt.Sprintf(" at %d (%s)", e.PC, e.Op)
	}
	return fmt.Sprintf("%v: %s: %s", e.Err, where, e.detail)
}

func (e *validationError) Unwrap() error {
	return e.Err
}

// Validate checks that f and the functions nested in it are well formed: their code uses its
// operands as [Opcode.Operands] describes them and meets the other requirements of its opcodes
// and flags, and their other fields, such as [Func.Handlers], are consistent. It returns nil or
// a [*validationError].
func (f *Func) Validate() error {
	return validate(f, nil)
}

func validate(f, parent *Func) error {
	if err := validateFunc(f, parent); err != nil {
		return err
	}
	for _, p := range f.Protos {
		if err := validate(p, f); err != nil {
			return err
		}
	}
	return nil
}

// validator validates the code of one function.
type validator struct {
	f *Func

	// extra marks the indices in f.Code of the OpExtra words that follow their instructions.
	extra []bool

	// siteUsers maps a site to the index of the instruction that uses it.
	siteUsers map[int32]int

	// globalCacheUsers maps a global cache to the index of the instruction that uses it.
	globalCacheUsers map[int32]int
}

func validateFunc(f, parent *Func) error {
	v := &validator{
		f:     f,
		extra: make([]bool, len(f.Code)),
	}
	if err := v.funcFields(parent); err != nil {
		return err
	}
	for pc := 0; pc < len(f.Code); pc++ {
		op := f.Code[pc].Op
		if int(op) >= len(opcodes) || opcodes[op].name == "" {
			return v.errorf(pc, errOpcode, "opcode %d", op)
		}
		if op == OpExtra {
			return v.errorf(pc, errExtra, "no instruction takes it")
		}
		if !opcodes[op].operands.Extra {
			continue
		}
		if pc+1 >= len(f.Code) || f.Code[pc+1].Op != OpExtra {
			return v.errorf(pc, errExtra, "the instruction is not followed by its OpExtra")
		}
		pc++
		v.extra[pc] = true
	}
	for pc, in := range f.Code {
		if v.extra[pc] {
			continue
		}
		if err := v.instr(pc, in); err != nil {
			return err
		}
	}
	if err := v.handlers(); err != nil {
		return err
	}
	if err := v.positions(); err != nil {
		return err
	}
	return v.shortcuts()
}

func (v *validator) errorf(pc int, err error, format string, args ...any) error {
	e := &validationError{
		Func:   v.f,
		PC:     pc,
		Err:    err,
		detail: fmt.Sprintf(format, args...),
	}
	if pc >= 0 {
		e.Op = v.f.Code[pc].Op
	}
	return e
}

// funcFields validates the fields of the function other than its code.
func (v *validator) funcFields(parent *Func) error {
	f := v.f
	if f.NumParams < 0 || f.NumParams > f.NumRegs {
		return v.errorf(-1, errRegister, "%d parameters with %d registers", f.NumParams, f.NumRegs)
	}
	if f.NumClear < 0 || f.NumClear > f.NumRegs {
		return v.errorf(-1, errRegister, "%d registers to clear with %d registers", f.NumClear, f.NumRegs)
	}
	if f.ClearFrom < f.NumParams || f.ClearFrom > f.NumRegs {
		return v.errorf(-1, errRegister, "clear start %d outside [%d, %d]", f.ClearFrom, f.NumParams, f.NumRegs)
	}
	if len(f.ShadowedParams) != 0 && len(f.ShadowedParams) != f.NumParams {
		return v.errorf(-1, errRegister, "%d shadowed parameter flags with %d parameters", len(f.ShadowedParams), f.NumParams)
	}
	if n := f.ClearFrom - f.NumParams; n > 0 {
		if n > len(f.Code) {
			return v.errorf(-1, errRegister, "clear start %d exceeds code length %d", f.ClearFrom, len(f.Code))
		}
		for k := range n {
			in := f.Code[k]
			switch in.Op {
			case OpLoadThis, OpLoadThisSloppy, OpLoadNewTarget, OpLoadHome, OpLoadCallee, OpLoadTDZ:
			default:
				return v.errorf(k, errSequence, "clear prefix instruction %s does not unconditionally initialize register %d", in.Op, f.NumParams+k)
			}
			if int(in.A) != f.NumParams+k {
				return v.errorf(k, errRegister, "clear prefix instruction writes register %d, want %d", in.A, f.NumParams+k)
			}
			if in.FuseNext() || in.FuseCompound() {
				return v.errorf(k, errSequence, "clear prefix instruction has a fusion hint")
			}
		}
	}
	if f.NumCaches < 0 || f.NumCaches > len(f.Keys) {
		return v.errorf(-1, errIndex, "%d inline caches with %d keys", f.NumCaches, len(f.Keys))
	}
	if f.NumGlobalCaches < 0 {
		return v.errorf(-1, errIndex, "negative global cache count %d", f.NumGlobalCaches)
	}
	if parent == nil {
		return nil
	}
	for i, u := range f.Upvals {
		switch {
		case u.Local && (u.Index < 0 || int(u.Index) >= parent.NumRegs):
			return v.errorf(-1, errRegister, "upvalue %d is register %d of a function with %d registers", i, u.Index, parent.NumRegs)
		case !u.Local && (u.Index < 0 || int(u.Index) >= len(parent.Upvals)):
			return v.errorf(-1, errIndex, "upvalue %d is upvalue %d of a function with %d upvalues", i, u.Index, len(parent.Upvals))
		case u.ByValue && !u.Local:
			return v.errorf(-1, errValue, "upvalue %d is by value but not local", i)
		}
	}
	return nil
}

// operand returns the operand field of the instruction in, followed by x when it takes an
// OpExtra.
func operand(in, x Instr, field Field) int32 {
	switch field {
	case FieldA:
		return in.A
	case FieldB:
		return in.B
	case FieldC:
		return in.C
	case FieldXA:
		return x.A
	default:
		return x.B
	}
}

// kind returns the kind of the operand field in ops.
func (ops *operands) kind(field Field) OperandKind {
	switch field {
	case FieldA:
		return ops.A
	case FieldB:
		return ops.B
	case FieldC:
		return ops.C
	case FieldXA:
		return ops.XA
	default:
		return ops.XB
	}
}

var fieldNames = [...]string{
	FieldA:  "a",
	FieldB:  "b",
	FieldC:  "c",
	FieldXA: "x.a",
	FieldXB: "x.b",
}

// instr validates the instruction in at pc.
func (v *validator) instr(pc int, in Instr) error {
	if in.FuseNext() && (pc+1 >= len(v.f.Code) || !fusionPair(in, v.f.Code[pc+1], pc)) {
		return v.errorf(pc, errSequence, "invalid instruction for fusion")
	}
	if in.FuseCompound() && (pc+2 >= len(v.f.Code) || !fusionTriple(v.f.Code[pc:pc+3])) {
		return v.errorf(pc, errSequence, "invalid instruction for compound fusion")
	}
	ops := &opcodes[in.Op].operands
	var x Instr
	if ops.Extra {
		x = v.f.Code[pc+1]
		if x.FuseNext() || x.FuseCompound() {
			return v.errorf(pc, errSequence, "extra word has a fusion hint")
		}
		if x.Flags != 0 {
			return v.errorf(pc, errValue, "extra word has flags %#x, not 0", uint16(x.Flags))
		}
		if x.C != 0 {
			return v.errorf(pc, errValue, "x.c is %d, not 0", x.C)
		}
	}
	for field := FieldA; field <= FieldXB; field++ {
		if !ops.Extra && field >= FieldXA {
			break
		}
		if err := v.operand(pc, ops.kind(field), field, operand(in, x, field)); err != nil {
			return err
		}
	}
	for _, r := range ops.Reads {
		if err := v.regs(pc, in, x, ops, r); err != nil {
			return err
		}
	}
	for _, r := range ops.Writes {
		if err := v.regs(pc, in, x, ops, r); err != nil {
			return err
		}
	}
	return v.special(pc, in)
}

// operand validates the value of the operand field of the kind k of the instruction at pc.
func (v *validator) operand(pc int, k OperandKind, field Field, val int32) error {
	f := v.f
	name := fieldNames[field]
	inRange := func(n int, what string) error {
		if val < 0 || int(val) >= n {
			return v.errorf(pc, errIndex, "%s is %d with %d %s", name, val, n, what)
		}
		return nil
	}
	inEnum := func(max int32) error {
		if val < 0 || val > max {
			return v.errorf(pc, errValue, "%s is %d, not from 0 to %d", name, val, max)
		}
		return nil
	}
	switch k {
	case operandUnused:
		if val != 0 {
			return v.errorf(pc, errValue, "%s is unused but %d", name, val)
		}
	case operandReg:
		if val < 0 || int(val) >= f.NumRegs {
			return v.errorf(pc, errRegister, "%s is %d with %d registers", name, val, f.NumRegs)
		}
	case operandOptReg:
		if val < -1 || int(val) >= f.NumRegs {
			return v.errorf(pc, errRegister, "%s is %d with %d registers", name, val, f.NumRegs)
		}
	case operandConst:
		return inRange(len(f.Consts), "constants")
	case operandConstRun:
		n := f.Code[pc].C
		if val < 0 || n < 0 || int64(val)+int64(n) > int64(len(f.Consts)) {
			return v.errorf(pc, errIndex, "%s is %d, the start of a run of %d with %d constants", name, val, n, len(f.Consts))
		}
	case OperandKey:
		return inRange(len(f.Keys), "keys")
	case OperandSite:
		if err := inRange(min(len(f.Keys), f.NumCaches), "sites"); err != nil {
			return err
		}
		if v.siteUsers == nil {
			v.siteUsers = map[int32]int{}
		}
		if other, ok := v.siteUsers[val]; ok {
			return v.errorf(pc, errSite, "%s is the site %d of the instruction at %d too", name, val, other)
		}
		v.siteUsers[val] = pc
	case operandGlobalCache:
		if err := inRange(f.NumGlobalCaches, "global caches"); err != nil {
			return err
		}
		if v.globalCacheUsers == nil {
			v.globalCacheUsers = map[int32]int{}
		}
		if other, ok := v.globalCacheUsers[val]; ok {
			return v.errorf(pc, errSite, "%s is the global cache %d of the instruction at %d too", name, val, other)
		}
		v.globalCacheUsers[val] = pc
	case OperandTarget:
		if val < 0 || int(val) >= len(f.Code) {
			return v.errorf(pc, errTarget, "%s is %d with %d instructions", name, val, len(f.Code))
		}
		if v.extra[val] {
			return v.errorf(pc, errTarget, "%s is %d, an OpExtra", name, val)
		}
	case operandInt:
	case OperandCount:
		if val < 0 {
			return v.errorf(pc, errValue, "%s is the count %d", name, val)
		}
	case operandFlag:
		return inEnum(1)
	case operandUpval:
		return inRange(len(f.Upvals), "upvalues")
	case operandProto:
		return inRange(len(f.Protos), "prototypes")
	case operandRegExp:
		return inRange(len(f.RegExps), "regular expressions")
	case operandTemplate:
		return inRange(len(f.Templates), "templates")
	case operandObjectLit:
		return inRange(len(f.ObjectLits), "object literals")
	case operandEvalScope:
		return inRange(len(f.EvalScopes), "eval scopes")
	case operandThrow:
		return inEnum(ThrowReferenceError)
	case operandDecl:
		return inEnum(DeclFunction)
	case operandIter:
		return inEnum(IterSyncNext)
	case operandElem:
		base := val &^ (ElemStatic | ElemValue)
		if val < 0 || base > ElemStaticBlock || val&ElemValue != 0 && base != ElemField {
			return v.errorf(pc, errValue, "%s is the Elem kind %d", name, val)
		}
	case operandDispose:
		return inEnum(DisposeAsync)
	case operandNamePrefix:
		return inEnum(NamePrefixSet)
	case operandPrim:
		return inEnum(PrimTrue)
	case operandGlobalVar:
		return inEnum(GlobalVarFunc | GlobalVarDeletable)
	default:
		panic("bytecode: unknown OperandKind")
	}
	return nil
}

// regs validates the run of registers r of the instruction in at pc, followed by x.
func (v *validator) regs(pc int, in, x Instr, ops *operands, r Regs) error {
	start := operand(in, x, r.At)
	if start == -1 && ops.kind(r.At) == operandOptReg {
		return nil
	}
	first := int64(start) + int64(r.Offset)
	n := int64(r.Len)
	switch {
	case r.Len == RegsToEnd:
		n = int64(v.f.NumRegs) - first
	case r.Counted:
		n += int64(ops.count(in, x))
	}
	if n < 0 || first < 0 || first+n > int64(v.f.NumRegs) {
		return v.errorf(pc, errRegister, "%d registers from %d with %d registers", n, first, v.f.NumRegs)
	}
	return nil
}

// special validates what is particular to the instruction in at pc.
func (v *validator) special(pc int, in Instr) error {
	const knownFlags = FlagAccumulate | FlagDiscard | FlagUnrollIncGetIndex | FlagStrict | FlagFuseNext | FlagFuseCompound
	if in.Flags&^knownFlags != 0 {
		return v.errorf(pc, errValue, "unknown instruction flags %#x", uint16(in.Flags&^knownFlags))
	}
	if in.Strict() && !in.Op.SupportsStrict() {
		return v.errorf(pc, errValue, "strict flag is not allowed on %s", in.Op)
	}
	code := v.f.Code
	if in.Accumulate() && !canAccumulate(in) {
		return v.errorf(pc, errValue, "accumulation requires an OpAdd with a == b")
	}
	if in.Discard() && !canDiscard(code, pc) {
		return v.errorf(pc, errValue, "invalid discard flag on %s", in.Op)
	}
	if in.Flags&FlagUnrollIncGetIndex != 0 && (!in.FuseCompound() || pc+8 >= len(code) || !canUnrollIncGetIndex(code[pc:pc+9])) {
		return v.errorf(pc, errSequence, "unroll requires three non-aliasing OpIncGetIndex triples on the same array")
	}
	switch in.Op {
	case OpNewObjectLit:
		n := code[pc+1].A
		if n < 1 || n > 4 {
			return v.errorf(pc, errValue, "object literal has %d properties, not from 1 to 4", n)
		}
		keys := v.f.ObjectLits[in.B]
		if len(keys) != int(n) {
			return v.errorf(pc, errValue, "object literal has %d keys, count is %d", len(keys), n)
		}
		for i, k := range keys {
			if k < 0 || int(k) >= len(v.f.Keys) {
				return v.errorf(pc, errIndex, "object literal key %d is %d with %d keys", i, k, len(v.f.Keys))
			}
			for j := range i {
				if keys[j] == k {
					return v.errorf(pc, errValue, "object literal has duplicate key %d", k)
				}
			}
		}
	case OpGetArgsIndex, OpGetArgsIndexInt:
		if v.f.IsGenerator || v.f.IsAsync {
			return v.errorf(pc, errOpcode, "indexed arguments read requires a stack frame with the surplus arguments")
		}
	case OpGetPropChain:
		// The instruction may run the next one.
		if pc+1 >= len(code) || code[pc+1].Op != OpGetProp && code[pc+1].Op != OpGetPropChain || code[pc+1].B != in.A {
			return v.errorf(pc, errSequence, "not followed by an OpGetProp of a")
		}
	case OpIncGetIndex, OpPostIncGetIndex:
		// The instruction may run the next one with the value that it writes to a as the key.
		if pc+1 >= len(code) || code[pc+1].Op != OpGetIndex || code[pc+1].C != in.A {
			return v.errorf(pc, errSequence, "not followed by an OpGetIndex with the key a")
		}
		if in.Op == OpPostIncGetIndex && in.A == in.B {
			return v.errorf(pc, errSequence, "a postfix increment whose key is the variable")
		}
	case OpMulAdd:
		if pc+1 >= len(code) || code[pc+1].Op != OpAdd || (code[pc+1].B == in.A) == (code[pc+1].C == in.A) {
			return v.errorf(pc, errSequence, "not followed by an OpAdd with exactly one operand a")
		}
	case OpMulSub:
		if pc+1 >= len(code) || code[pc+1].Op != OpSub || code[pc+1].C != in.A || code[pc+1].B == in.A {
			return v.errorf(pc, errSequence, "not followed by an OpSub with right operand a")
		}
	case OpGetPropAdd:
		if !CanPromoteGetPropAdd(code, pc) {
			return v.errorf(pc, errSequence, "not followed by an OpAdd and OpSetProp on b")
		}
	case OpCopyPropToGlobal:
		if int(in.C) < pc+3 {
			return v.errorf(pc, errSequence, "missing global property assignment")
		}
		get, set := code[pc+1], code[in.C-1]
		if in.A == in.B || get.Op != OpGetProp || get.A != in.A+1 || get.B != in.B ||
			set.Op != OpSetGlobal || set.A != get.A {
			return v.errorf(pc, errSequence, "fallback must read the source property and store it to the global")
		}
	case OpIterRest:
		if in.A == in.B || in.A == in.B+1 {
			return v.errorf(pc, errValue, "the rest array overlaps the iterator")
		}
	case OpIterNextPair:
		if pc+2 >= len(code) || code[pc+2].Op != OpIterNext || code[pc+2].B != in.B {
			return v.errorf(pc, errSequence, "not followed by an OpIterNext of b")
		}
	case OpRegExpArg:
		// The RegExp object is the this value or the first argument of the call.
		if in.A != in.C+1 && in.A != in.C+2 {
			return v.errorf(pc, errValue, "a is %d for the call of %d", in.A, in.C)
		}
	case OpToString, OpToAddString:
		if in.C < 0 || in.C > in.A {
			return v.errorf(pc, errRegister, "c is %d with a = %d", in.C, in.A)
		}
	}
	return nil
}

// boundary reports whether pc is the index of an instruction or the end of the code.
func (v *validator) boundary(pc int32) bool {
	return pc >= 0 && int(pc) <= len(v.f.Code) && (int(pc) == len(v.f.Code) || !v.extra[pc])
}

func (v *validator) handlers() error {
	f := v.f
	for i, h := range f.Handlers {
		switch {
		case !v.boundary(h.Start) || !v.boundary(h.End) || h.Start > h.End:
			return v.errorf(-1, errHandler, "handler %d covers %d to %d of %d instructions", i, h.Start, h.End, len(f.Code))
		case !v.boundary(h.Target) || int(h.Target) == len(f.Code):
			return v.errorf(-1, errHandler, "handler %d jumps to %d", i, h.Target)
		case h.Reg < 0 || int(h.Reg) >= f.NumRegs:
			return v.errorf(-1, errRegister, "handler %d receives the exception in register %d with %d registers", i, h.Reg, f.NumRegs)
		case h.Scopes < 0:
			return v.errorf(-1, errHandler, "handler %d keeps %d scopes", i, h.Scopes)
		}
	}
	n := len(f.Handlers)
	if n <= 1 {
		return nil
	}
	// The first handler that covers an instruction catches its exceptions, so an inner
	// handler comes before the handlers around it. Sort outermost-first (Start ascending,
	// End descending, index descending) and check nesting with an active stack.
	type stackEntry struct {
		idx          int32
		strictParent int32 // stack index of nearest ancestor with Start < h.Start, or -1
	}
	var orderBuf [16]int32
	var order []int32
	if n <= len(orderBuf) {
		order = orderBuf[:n]
	} else {
		order = make([]int32, n)
	}
	for i := range order {
		order[i] = int32(i)
	}
	slices.SortFunc(order, func(a, b int32) int {
		ha, hb := f.Handlers[a], f.Handlers[b]
		if c := cmp.Compare(ha.Start, hb.Start); c != 0 {
			return c
		}
		if c := cmp.Compare(hb.End, ha.End); c != 0 {
			return c
		}
		return cmp.Compare(b, a)
	})
	overlapErr := func(a, b int32) error {
		if a > b {
			a, b = b, a
		}
		ga, hb := f.Handlers[a], f.Handlers[b]
		return v.errorf(-1, errHandler, "handler %d covers %d to %d, which overlaps handler %d from %d to %d without being in it", a, ga.Start, ga.End, b, hb.Start, hb.End)
	}
	var stackBuf [16]stackEntry
	var stack []stackEntry
	if n <= len(stackBuf) {
		stack = stackBuf[:0]
	} else {
		stack = make([]stackEntry, 0, n)
	}
	for _, idx := range order {
		h := f.Handlers[idx]
		for len(stack) > 0 && f.Handlers[stack[len(stack)-1].idx].End <= h.Start {
			stack = stack[:len(stack)-1]
		}
		if h.Start == h.End {
			// An empty handler [x, x) overlaps [s, e) iff s < x < e.
			if len(stack) > 0 {
				top := stack[len(stack)-1]
				p := top.idx
				if f.Handlers[p].Start == h.Start {
					if top.strictParent < 0 {
						p = -1
					} else {
						p = stack[top.strictParent].idx
					}
				}
				if p >= 0 && p < idx {
					return overlapErr(p, idx)
				}
			}
			continue
		}
		strictParent := int32(-1)
		if len(stack) > 0 {
			top := stack[len(stack)-1]
			topH := f.Handlers[top.idx]
			if h.End > topH.End {
				return overlapErr(top.idx, idx)
			}
			if (topH.Start < h.Start || topH.End > h.End) && top.idx < idx {
				return overlapErr(top.idx, idx)
			}
			if topH.Start < h.Start {
				strictParent = int32(len(stack) - 1)
			} else {
				strictParent = top.strictParent
			}
		}
		stack = append(stack, stackEntry{
			idx:          idx,
			strictParent: strictParent,
		})
	}
	return nil
}

func (v *validator) positions() error {
	f := v.f
	if len(f.Positions) > 0 && f.Lines == nil {
		return v.errorf(-1, errPosition, "%d positions without lines", len(f.Positions))
	}
	for i, p := range f.Positions {
		switch {
		case !v.boundary(p.PC) || int(p.PC) == len(f.Code):
			return v.errorf(-1, errPosition, "position %d is at %d of %d instructions", i, p.PC, len(f.Code))
		case i > 0 && p.PC <= f.Positions[i-1].PC:
			return v.errorf(-1, errPosition, "position %d is at %d, after position %d at %d", i, p.PC, i-1, f.Positions[i-1].PC)
		case p.Offset < 0:
			return v.errorf(-1, errPosition, "position %d has the offset %d", i, p.Offset)
		}
	}
	return nil
}

func (v *validator) shortcuts() error {
	f := v.f
	sc := f.Shortcuts
	if sc == nil {
		return nil
	}
	checkSite := func(site int32, label string) error {
		if site < 0 || int(site) >= f.NumCaches {
			return v.errorf(-1, errIndex, "shortcut %s site %d out of range [0, %d)", label, site, f.NumCaches)
		}
		return nil
	}
	checkGlobal := func(g int32, label string) error {
		if g < 0 || int(g) >= f.NumGlobalCaches {
			return v.errorf(-1, errIndex, "shortcut %s global cache %d out of range [0, %d)", label, g, f.NumGlobalCaches)
		}
		return nil
	}
	checkParam := func(p int32, label string) error {
		if p < 0 || int(p) >= f.NumParams {
			return v.errorf(-1, errRegister, "shortcut %s param %d out of range [0, %d)", label, p, f.NumParams)
		}
		return nil
	}
	checkConst := func(c ConstSpec, label string) error {
		switch c.Kind {
		case ConstSpecUndef, ConstSpecNull, ConstSpecFalse, ConstSpecTrue, ConstSpecInt:
			return nil
		case ConstSpecPool:
			if c.Value < 0 || int(c.Value) >= len(f.Consts) {
				return v.errorf(-1, errIndex, "shortcut %s const %d out of range [0, %d)", label, c.Value, len(f.Consts))
			}
			return nil
		default:
			return v.errorf(-1, errValue, "shortcut %s has unknown const kind %d", label, c.Kind)
		}
	}
	if sc.ReturnedPropertySite != -1 {
		if err := checkSite(sc.ReturnedPropertySite, "ReturnedProperty"); err != nil {
			return err
		}
	}
	if d := sc.Leaf; d != nil {
		switch d.Kind {
		case LeafReturnConst:
			if err := checkConst(d.Const, "LeafReturnConst"); err != nil {
				return err
			}
		case LeafReturnParam:
			if err := checkParam(d.Index, "LeafReturnParam"); err != nil {
				return err
			}
		case LeafStepUpval:
			if d.Index < 0 || int(d.Index) >= len(f.Upvals) {
				return v.errorf(-1, errIndex, "shortcut LeafStepUpval upvalue %d out of range [0, %d)", d.Index, len(f.Upvals))
			}
		case LeafBinaryNum:
			if err := checkParam(d.Index, "LeafBinaryNum.Index"); err != nil {
				return err
			}
			if err := checkParam(d.Index2, "LeafBinaryNum.Index2"); err != nil {
				return err
			}
		case LeafParamProp:
			if err := checkParam(d.Index, "LeafParamProp"); err != nil {
				return err
			}
			if err := checkSite(d.Cache, "LeafParamProp"); err != nil {
				return err
			}
		case LeafParamInstanceof:
			if err := checkParam(d.Index, "LeafParamInstanceof"); err != nil {
				return err
			}
			if err := checkGlobal(d.Global, "LeafParamInstanceof"); err != nil {
				return err
			}
			if err := checkSite(d.Cache, "LeafParamInstanceof"); err != nil {
				return err
			}
		case LeafThisPropLength:
			if err := checkSite(d.Cache, "LeafThisPropLength"); err != nil {
				return err
			}
		case LeafThisPropIndex:
			if err := checkSite(d.Cache, "LeafThisPropIndex"); err != nil {
				return err
			}
			if err := checkParam(d.Index, "LeafThisPropIndex"); err != nil {
				return err
			}
		case LeafThisPropSetGlobal:
			if err := checkGlobal(d.Global, "LeafThisPropSetGlobal"); err != nil {
				return err
			}
			if err := checkSite(d.Cache, "LeafThisPropSetGlobal"); err != nil {
				return err
			}
		case LeafThisPropSetConst:
			if err := checkConst(d.Const, "LeafThisPropSetConst"); err != nil {
				return err
			}
			if err := checkSite(d.Cache, "LeafThisPropSetConst"); err != nil {
				return err
			}
		case LeafThisPropBitGlobal:
			if err := checkSite(d.Cache, "LeafThisPropBitGlobal.Cache"); err != nil {
				return err
			}
			if err := checkGlobal(d.Global, "LeafThisPropBitGlobal.Global"); err != nil {
				return err
			}
			if err := checkSite(d.Cache2, "LeafThisPropBitGlobal.Cache2"); err != nil {
				return err
			}
		case LeafThisPropCmpGlobalProp:
			if err := checkSite(d.Cache, "LeafThisPropCmpGlobalProp.Cache"); err != nil {
				return err
			}
			if err := checkGlobal(d.Global, "LeafThisPropCmpGlobalProp.Global"); err != nil {
				return err
			}
			if err := checkSite(d.Cache2, "LeafThisPropCmpGlobalProp.Cache2"); err != nil {
				return err
			}
		case LeafThisPropSelect:
			for _, pair := range []struct {
				site  int32
				label string
			}{
				{
					site:  d.Cache,
					label: "LeafThisPropSelect.Cache",
				},
				{
					site:  d.Cache2,
					label: "LeafThisPropSelect.Cache2",
				},
				{
					site:  d.Cache3,
					label: "LeafThisPropSelect.Cache3",
				},
				{
					site:  d.Cache4,
					label: "LeafThisPropSelect.Cache4",
				},
			} {
				if err := checkSite(pair.site, pair.label); err != nil {
					return err
				}
			}
			if err := checkGlobal(d.Global, "LeafThisPropSelect.Global"); err != nil {
				return err
			}
		case LeafThisPropBitOrEqGlobal:
			if err := checkSite(d.Cache, "LeafThisPropBitOrEqGlobal.Cache"); err != nil {
				return err
			}
			if err := checkGlobal(d.Global, "LeafThisPropBitOrEqGlobal.Global"); err != nil {
				return err
			}
			if err := checkGlobal(d.Global2, "LeafThisPropBitOrEqGlobal.Global2"); err != nil {
				return err
			}
		default:
			return v.errorf(-1, errValue, "shortcut Leaf has unknown kind %d", d.Kind)
		}
	}
	for i, field := range sc.SimpleCtor {
		if field.Key < 0 || int(field.Key) >= len(f.Keys) {
			return v.errorf(-1, errIndex, "shortcut SimpleCtor[%d] key %d out of range [0, %d)", i, field.Key, len(f.Keys))
		}
		switch field.Kind {
		case CtorFieldParam:
			if err := checkParam(field.Param, "SimpleCtor"); err != nil {
				return err
			}
		case CtorFieldConst:
			if err := checkConst(field.Default, "SimpleCtor"); err != nil {
				return err
			}
		case CtorFieldParamOrDefault, CtorFieldParamOrFalsyDefault:
			if err := checkParam(field.Param, "SimpleCtor"); err != nil {
				return err
			}
			if err := checkConst(field.Default, "SimpleCtor"); err != nil {
				return err
			}
		default:
			return v.errorf(-1, errValue, "shortcut SimpleCtor[%d] has unknown kind %d", i, field.Kind)
		}
	}
	if fc := sc.ForwardCtor; fc != nil {
		if len(f.Code) <= 5 {
			return v.errorf(-1, errTarget, "shortcut ForwardCtor resume PC 5 out of range for code length %d", len(f.Code))
		}
		if err := checkSite(fc.MethodKey, "ForwardCtor.MethodKey"); err != nil {
			return err
		}
		if err := checkSite(fc.ApplyKey, "ForwardCtor.ApplyKey"); err != nil {
			return err
		}
	}
	if nw := sc.SimpleNewWrapper; nw != nil {
		if err := checkGlobal(nw.Global, "SimpleNewWrapper.Global"); err != nil {
			return err
		}
		if err := checkSite(nw.Site, "SimpleNewWrapper.Site"); err != nil {
			return err
		}
		for _, p := range nw.Params {
			if err := checkParam(p, "SimpleNewWrapper.Params"); err != nil {
				return err
			}
		}
	}
	return nil
}
