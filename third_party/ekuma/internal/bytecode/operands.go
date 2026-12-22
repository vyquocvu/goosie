// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package bytecode

import (
	"strconv"
)

// OperandKind is what an operand of an instruction holds.
type OperandKind uint8

const (
	// operandUnused is an operand that the instruction does not use, which is 0.
	operandUnused OperandKind = iota

	// operandReg is a register.
	operandReg

	// operandOptReg is a register, or -1 for none.
	operandOptReg

	// operandConst is an index into [Func.Consts].
	operandConst

	// operandConstRun is an index into [Func.Consts] at which a run of constants starts. It is
	// the operand b of an instruction whose operand c, an [operandInt], is the length of the run.
	operandConstRun

	// OperandKey is an index into [Func.Keys].
	OperandKey

	// OperandSite is an index into [Func.Keys] that also names an inline cache.
	OperandSite

	// OperandTarget is the index of the instruction that a jump goes to.
	OperandTarget

	// operandInt is an integer.
	operandInt

	// OperandCount is the number of registers that it adds to a [Regs] with Counted set.
	OperandCount

	// operandFlag is 0 or 1.
	operandFlag

	// operandUpval is an index into the upvalues of the running function.
	operandUpval

	// operandProto is an index into [Func.Protos].
	operandProto

	// operandRegExp is an index into [Func.RegExps].
	operandRegExp

	// operandTemplate is an index into [Func.Templates].
	operandTemplate

	// operandObjectLit is an index into [Func.ObjectLits].
	operandObjectLit

	// operandEvalScope is an index into [Func.EvalScopes].
	operandEvalScope

	// operandThrow is one of the Throw kinds, such as [ThrowTypeError].
	operandThrow

	// operandDecl is one of the Decl kinds, such as [DeclVar].
	operandDecl

	// operandIter is one of the Iter kinds, such as [IterSync].
	operandIter

	// operandElem is an Elem kind, such as [ElemField], combined as [ElemStatic] and [ElemValue] allow.
	operandElem

	// operandDispose is one of the Dispose hints, such as [DisposeSync].
	operandDispose

	// operandNamePrefix is one of the NamePrefix kinds, such as [NamePrefixNone].
	operandNamePrefix

	// operandPrim is one of the Prim values, such as [PrimUndefined].
	operandPrim

	// operandGlobalVar is a set of GlobalVar flags, such as [GlobalVarFunc].
	operandGlobalVar

	// operandGlobalCache is the index of an inline cache of a global variable, below
	// [Func.NumGlobalCaches].
	operandGlobalCache
)

// Field names an operand: a, b or c of an instruction, or x.a or x.b of the [OpExtra] after it.
type Field uint8

const (
	FieldA Field = iota
	FieldB
	FieldC
	FieldXA
	FieldXB
)

// Regs is a run of consecutive registers that an instruction uses. It starts Offset registers
// after the register in the operand At.
type Regs struct {
	At     Field
	Offset int8

	// Len is the number of registers, or [RegsToEnd]. With Counted, the value of the operand
	// of the kind [OperandCount] adds to it.
	Len     int8
	Counted bool
}

// RegsToEnd as [Regs.Len] makes the run go on through the last register of the function.
const RegsToEnd = -1

// operands describes the operands of an opcode and the registers that its instructions use.
type operands struct {
	// A, B and C are what the operands a, b and c hold.
	A, B, C OperandKind

	// Extra says whether an [OpExtra] follows the instruction. XA and XB are what its operands
	// x.a and x.b hold, and its operand c is unused.
	Extra  bool
	XA, XB OperandKind

	// Reads are the registers that the instruction may read, and Writes are the registers that
	// it may write. They leave out the registers that no operand names, such as the parameters
	// behind an arguments object and the variables that closures capture. Reads also leaves out
	// the strings before a that [OpToString] and [OpToAddString] check, and Writes the register a
	// of the [OpIterNext] that [OpIterNextPair] skips. Reads names the register b+2 of an
	// [OpSuperSpread] whose c is 1, which does not read it. They must not be modified.
	Reads, Writes []Regs
}

// Operands returns the description of the operands of op, which must be an opcode.
func (op Opcode) Operands() operands {
	return opcodes[op].operands
}

// TargetMask returns a bitmask of fields (1<<FieldA .. 1<<FieldXB) that hold [OperandTarget].
func (ops operands) TargetMask() uint8 {
	var m uint8
	if ops.A == OperandTarget {
		m |= 1 << FieldA
	}
	if ops.B == OperandTarget {
		m |= 1 << FieldB
	}
	if ops.C == OperandTarget {
		m |= 1 << FieldC
	}
	if ops.XA == OperandTarget {
		m |= 1 << FieldXA
	}
	if ops.XB == OperandTarget {
		m |= 1 << FieldXB
	}
	return m
}

// CountMask returns a bitmask of fields (1<<FieldA .. 1<<FieldXB) that hold [OperandCount].
func (ops operands) CountMask() uint8 {
	var m uint8
	if ops.A == OperandCount {
		m |= 1 << FieldA
	}
	if ops.B == OperandCount {
		m |= 1 << FieldB
	}
	if ops.C == OperandCount {
		m |= 1 << FieldC
	}
	if ops.XA == OperandCount {
		m |= 1 << FieldXA
	}
	if ops.XB == OperandCount {
		m |= 1 << FieldXB
	}
	return m
}

// KeyMask returns a bitmask of fields (1<<FieldA .. 1<<FieldXB) that hold [OperandKey].
func (ops operands) KeyMask() uint8 {
	var m uint8
	if ops.A == OperandKey {
		m |= 1 << FieldA
	}
	if ops.B == OperandKey {
		m |= 1 << FieldB
	}
	if ops.C == OperandKey {
		m |= 1 << FieldC
	}
	if ops.XA == OperandKey {
		m |= 1 << FieldXA
	}
	if ops.XB == OperandKey {
		m |= 1 << FieldXB
	}
	return m
}

// Flow says where an instruction can continue within its function, besides its jump targets
// and the handlers of the exceptions that it throws. The next instruction is the one after the
// instruction and its [OpExtra].
type Flow uint8

const (
	// flowNext continues with the next instruction. As a fusion or a fast path, it may also do
	// the work of one or more of the instructions that follow and continue after them.
	flowNext Flow = iota + 1

	// FlowEnd never continues with the next instruction, as a jump, a return or a throw.
	FlowEnd

	// FlowNextOrSkip continues with the next instruction, or does the work of the next
	// instruction itself and continues with the one after it. Unlike the skips of [flowNext],
	// this skip is one that the flow passes model, and only the opcodes whose skip they model
	// have this flow.
	FlowNextOrSkip
)

// Flow returns where an instruction of op can continue, or 0 when op is not an opcode.
func (op Opcode) Flow() Flow {
	if int(op) < len(opcodes) {
		return opcodes[op].flow
	}
	return 0
}

// String returns the name of op.
func (op Opcode) String() string {
	if int(op) < len(opcodes) {
		if n := opcodes[op].name; n != "" {
			return n
		}
	}
	return "Opcode(" + strconv.Itoa(int(op)) + ")"
}

// The runs of single registers that most instructions use.
var (
	regA   = []Regs{{At: FieldA, Len: 1}}
	regB   = []Regs{{At: FieldB, Len: 1}}
	regC   = []Regs{{At: FieldC, Len: 1}}
	regAB  = []Regs{{At: FieldA, Len: 1}, {At: FieldB, Len: 1}}
	regAC  = []Regs{{At: FieldA, Len: 1}, {At: FieldC, Len: 1}}
	regBC  = []Regs{{At: FieldB, Len: 1}, {At: FieldC, Len: 1}}
	regABC = []Regs{{At: FieldA, Len: 1}, {At: FieldB, Len: 1}, {At: FieldC, Len: 1}}

	// regPairA is a and a+1.
	regPairA = []Regs{{At: FieldA, Len: 2}}

	// superStoreReads holds the this value, the key and the value of a super property store, and
	// its super base in x.a.
	superStoreReads = []Regs{{At: FieldA, Len: 1}, {At: FieldB, Len: 1}, {At: FieldC, Len: 1}, {At: FieldXA, Len: 1}}
)

// The runs of the calls. The callee is in b and the this value in b+1, and the arguments follow
// them. The frame of a callee can take the place of the registers from the arguments on.
var (
	callReads  = []Regs{{At: FieldB, Len: 2, Counted: true}}
	callWrites = []Regs{{At: FieldA, Len: 1}, {At: FieldB, Offset: 2, Len: RegsToEnd}}

	// callUndefReads skips the this value, which the instruction sets.
	callUndefReads  = []Regs{{At: FieldB, Len: 1}, {At: FieldB, Offset: 2, Counted: true}}
	callUndefWrites = []Regs{{At: FieldA, Len: 1}, {At: FieldB, Offset: 1, Len: RegsToEnd}}

	// spreadReads holds the callee, the this value and the array of the arguments.
	spreadReads = []Regs{{At: FieldB, Len: 3}}

	// newSpreadReads holds the constructor and the array of the arguments, skipping b+1.
	newSpreadReads = []Regs{{At: FieldB, Len: 1}, {At: FieldB, Offset: 2, Len: 1}}

	// fwdReads holds the callee, the this value and the arguments object in c.
	fwdReads = []Regs{{At: FieldB, Len: 2}, {At: FieldC, Len: 1}}

	// applyFwdReads holds the callee, the function, the this value and the arguments object.
	applyFwdReads  = []Regs{{At: FieldB, Len: 2}, {At: FieldC, Len: 1}, {At: FieldXA, Len: 1}}
	applyFwdWrites = []Regs{{At: FieldA, Len: 1}, {At: FieldB, Offset: 2, Len: RegsToEnd}, {At: FieldXA, Len: 1}}
)

// The operands of the families of opcodes.
var (
	loadOperands = operands{
		A:      operandReg,
		Writes: regA,
	}
	unaryOperands = operands{
		A:      operandReg,
		B:      operandReg,
		Reads:  regB,
		Writes: regA,
	}
	binaryOperands = operands{
		A:      operandReg,
		B:      operandReg,
		C:      operandReg,
		Reads:  regBC,
		Writes: regA,
	}
	binaryKOperands = operands{
		A:      operandReg,
		B:      operandReg,
		C:      operandConst,
		Reads:  regB,
		Writes: regA,
	}
	binaryIntOperands = operands{
		A:      operandReg,
		B:      operandReg,
		C:      operandInt,
		Reads:  regB,
		Writes: regA,
	}
	getGlobalOperands = operands{
		A:      operandReg,
		B:      OperandKey,
		C:      operandGlobalCache,
		Writes: regA,
	}
	setGlobalOperands = operands{
		A:     operandReg,
		B:     OperandKey,
		C:     operandGlobalCache,
		Reads: regA,
	}
	getPropOperands = operands{
		A:      operandReg,
		B:      operandReg,
		C:      OperandSite,
		Reads:  regB,
		Writes: regA,
	}
	setPropOperands = operands{
		A:     operandReg,
		B:     OperandSite,
		C:     operandReg,
		Reads: regAC,
	}
	storeOperands = operands{
		A:     operandReg,
		B:     operandReg,
		C:     operandReg,
		Reads: regABC,
	}
	storeIntOperands = operands{
		A:     operandReg,
		B:     operandInt,
		C:     operandReg,
		Reads: regAC,
	}
	superStoreOperands = operands{
		A:     operandReg,
		B:     operandReg,
		C:     operandReg,
		Extra: true,
		XA:    operandReg,
		Reads: superStoreReads,
	}
	accessorOperands = operands{
		A:     operandReg,
		B:     operandReg,
		C:     operandReg,
		Extra: true,
		XA:    operandFlag,
		XB:    operandFlag,
		Reads: regABC,
	}
	jumpIfOperands = operands{
		A:     OperandTarget,
		B:     operandReg,
		Reads: regB,
	}
	jumpNullishOperands = operands{
		A:     OperandTarget,
		B:     operandReg,
		C:     operandFlag,
		Reads: regB,
	}
	jumpCmpOperands = operands{
		A:     OperandTarget,
		B:     operandReg,
		C:     operandReg,
		Reads: regBC,
	}
	jumpCmpKOperands = operands{
		A:     OperandTarget,
		B:     operandReg,
		C:     operandConst,
		Reads: regB,
	}
	jumpCmpPOperands = operands{
		A:     OperandTarget,
		B:     operandReg,
		C:     operandPrim,
		Reads: regB,
	}
	// valueOrJumpOperands is for the instructions that produce a value or jump.
	valueOrJumpOperands = operands{
		A:      operandReg,
		B:      operandReg,
		C:      OperandTarget,
		Reads:  regB,
		Writes: regA,
	}
	callOperands = operands{
		A:      operandReg,
		B:      operandReg,
		C:      OperandCount,
		Reads:  callReads,
		Writes: callWrites,
	}
	callUndefOperands = operands{
		A:      operandReg,
		B:      operandReg,
		C:      OperandCount,
		Reads:  callUndefReads,
		Writes: callUndefWrites,
	}
	applyFwdOperands = operands{
		A:      operandReg,
		B:      operandReg,
		C:      operandReg,
		Extra:  true,
		XA:     operandReg,
		Reads:  applyFwdReads,
		Writes: applyFwdWrites,
	}
	callFwdOperands = operands{
		A:      operandReg,
		B:      operandReg,
		C:      operandReg,
		Reads:  fwdReads,
		Writes: regAC,
	}
	callSpreadOperands = operands{
		A:      operandReg,
		B:      operandReg,
		Reads:  spreadReads,
		Writes: regA,
	}
	newSpreadOperands = operands{
		A:      operandReg,
		B:      operandReg,
		Reads:  newSpreadReads,
		Writes: regA,
	}
	callEvalOperands = operands{
		A:      operandReg,
		B:      operandReg,
		C:      OperandCount,
		Extra:  true,
		XA:     operandEvalScope,
		Reads:  callReads,
		Writes: callWrites,
	}
	callEvalSpreadOperands = operands{
		A:      operandReg,
		B:      operandReg,
		Extra:  true,
		XA:     operandEvalScope,
		Reads:  spreadReads,
		Writes: regA,
	}
	getScopedOperands = operands{
		A:      operandReg,
		B:      operandReg,
		C:      OperandKey,
		Reads:  regB,
		Writes: regA,
	}
	setScopedOperands = operands{
		A:     operandReg,
		B:     operandReg,
		C:     OperandKey,
		Reads: regAB,
	}
	useOperands = operands{
		A:     operandReg,
		Reads: regA,
	}
	usePairOperands = operands{
		A:     operandReg,
		B:     operandReg,
		Reads: regAB,
	}
)

// opcodeMeta holds order-independent boolean metadata for an opcode.
type opcodeMeta uint16

const (
	// metaStrict says the opcode accepts [FlagStrict] for strict-mode semantics.
	metaStrict opcodeMeta = 1 << iota

	// metaLoopBack says the opcode is a loop-back branch that can fuse with a preceding counter update.
	metaLoopBack

	// metaNoBigIntEscape says the opcode may read a BigInt operand without letting it escape.
	metaNoBigIntEscape

	// metaUnconditionalDefA says the opcode always overwrites register a on normal completion.
	metaUnconditionalDefA

	// metaCoupledHead says the opcode is structurally coupled with the instruction that follows it.
	metaCoupledHead

	// metaInExecQuiet says the opcode is handled directly by the quiet interpreter loop.
	metaInExecQuiet

	// metaTailCall says the opcode can replace the running frame with the frame of a callee.
	metaTailCall

	// metaCheckPrefixStrings says the opcode checks the c strings before a when c > 0.
	metaCheckPrefixStrings

	// metaWritesNextIterA says the opcode may write the destination register a of the following OpIterNext.
	metaWritesNextIterA

	// metaSkipSuperSpreadArg says the opcode does not read b+2 when c == 1.
	metaSkipSuperSpreadArg
)

// SupportsStrict reports whether op accepts [FlagStrict].
func (op Opcode) SupportsStrict() bool {
	return int(op) < len(opcodes) && opcodes[op].meta&metaStrict != 0
}

// IsLoopBack reports whether op is a loop-back branch that can fuse with a preceding counter update.
func (op Opcode) IsLoopBack() bool {
	return int(op) < len(opcodes) && opcodes[op].meta&metaLoopBack != 0
}

// ReadsBigIntWithoutEscape reports whether op reads BigInt operands without allowing them to escape.
func (op Opcode) ReadsBigIntWithoutEscape() bool {
	return int(op) < len(opcodes) && opcodes[op].meta&metaNoBigIntEscape != 0
}

// UnconditionalDefA reports whether op always overwrites register a on normal completion.
func (op Opcode) UnconditionalDefA() bool {
	return int(op) < len(opcodes) && opcodes[op].meta&metaUnconditionalDefA != 0
}

// IsCoupledHead reports whether op is structurally coupled with the instruction immediately following it.
func (op Opcode) IsCoupledHead() bool {
	return int(op) < len(opcodes) && opcodes[op].meta&metaCoupledHead != 0
}

// InExecQuiet reports whether op is handled directly by the quiet interpreter loop.
func (op Opcode) InExecQuiet() bool {
	return int(op) < len(opcodes) && opcodes[op].meta&metaInExecQuiet != 0
}

// IsTailCall reports whether an instruction of op can replace the running frame with the frame
// of a callee.
func (op Opcode) IsTailCall() bool {
	return int(op) < len(opcodes) && opcodes[op].meta&metaTailCall != 0
}
