// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package bytecode

import (
	"math/bits"
	"slices"

	"github.com/hajimehoshi/ekuma/internal/poll"
)

// Covers reports whether h catches the exceptions of the instruction at pc.
func (h Handler) Covers(pc int) bool {
	return int(h.Start) <= pc && pc < int(h.End)
}

// NextPC returns the index of the instruction after the one at pc of code, which must be valid.
func NextPC(code []Instr, pc int) int {
	if opcodes[code[pc].Op].operands.Extra {
		return pc + 2
	}
	return pc + 1
}

// CanContinueAt reports whether the instruction at pc of code, which must be valid, can continue
// at to by itself, without throwing. The skips of [flowNext] count as continuing with the next
// instruction.
func CanContinueAt(code []Instr, pc, to int) bool {
	in, x, ops := instrAt(code, pc)
	switch opcodes[in.Op].flow {
	case flowNext:
		if to == NextPC(code, pc) {
			return true
		}
	case FlowNextOrSkip:
		next := NextPC(code, pc)
		if to == next || next < len(code) && to == NextPC(code, next) {
			return true
		}
	}
	for field := FieldA; field <= FieldXB; field++ {
		if ops.kind(field) == OperandTarget && int(operand(in, x, field)) == to {
			return true
		}
	}
	return false
}

// MayRead reports whether the instruction at pc of code, which must be valid, may read the
// register r.
func MayRead(code []Instr, pc, r int) bool {
	in, x, ops := instrAt(code, pc)
	meta := opcodes[in.Op].meta
	if meta&metaSkipSuperSpreadArg != 0 && in.C == 1 && r == int(in.B)+2 {
		return false
	}
	if ops.covers(in, x, ops.Reads, r) {
		return true
	}
	if meta&metaCheckPrefixStrings != 0 && in.C > 0 {
		return r >= int(in.A-in.C) && r < int(in.A)
	}
	return false
}

// MayWrite reports whether the instruction at pc of code, which must be valid, may write the
// register r.
func MayWrite(code []Instr, pc, r int) bool {
	in, x, ops := instrAt(code, pc)
	if ops.covers(in, x, ops.Writes, r) {
		return true
	}
	if opcodes[in.Op].meta&metaWritesNextIterA != 0 && pc+2 < len(code) && r == int(code[pc+2].A) {
		return true
	}
	return false
}

// mayReadRange reports whether any instruction in code[from:to] may read register r.
// The instructions in code[from:to] must be valid.
func mayReadRange(code []Instr, from, to, r int) bool {
	for pc := from; pc < to; pc = NextPC(code, pc) {
		if MayRead(code, pc, r) {
			return true
		}
	}
	return false
}

// MayWriteRange reports whether any instruction in code[from:to] may write register r.
// The instructions in code[from:to] must be valid.
func MayWriteRange(code []Instr, from, to, r int) bool {
	for pc := from; pc < to; pc = NextPC(code, pc) {
		if MayWrite(code, pc, r) {
			return true
		}
	}
	return false
}

// covers reports whether one of the runs of registers rs of the instruction in, followed by x,
// holds the register r.
func (ops *operands) covers(in, x Instr, rs []Regs, r int) bool {
	for _, w := range rs {
		start := operand(in, x, w.At)
		if start < 0 {
			continue
		}
		first := int64(start) + int64(w.Offset)
		if int64(r) < first {
			continue
		}
		if w.Len == RegsToEnd {
			return true
		}
		n := int64(w.Len)
		if w.Counted {
			n += int64(ops.count(in, x))
		}
		if int64(r) < first+n {
			return true
		}
	}
	return false
}

// instrAt returns the instruction at pc of code, its OpExtra if it takes one, and the
// description of its operands.
func instrAt(code []Instr, pc int) (in, x Instr, ops *operands) {
	in = code[pc]
	ops = &opcodes[in.Op].operands
	if ops.Extra {
		x = code[pc+1]
	}
	return in, x, ops
}

// count returns the count operand of the instruction in, followed by x when it takes an OpExtra,
// or 0 when it has none.
func (ops *operands) count(in, x Instr) int {
	for field := FieldA; field <= FieldXB; field++ {
		if ops.kind(field) == OperandCount {
			return int(operand(in, x, field))
		}
	}
	return 0
}

// canAccumulate reports whether in satisfies the structural preconditions for FlagAccumulate.
func canAccumulate(in Instr) bool {
	return in.Op == OpAdd && in.A == in.B
}

// canDiscard reports whether code[pc] satisfies the structural preconditions for FlagDiscard.
func canDiscard(code []Instr, pc int) bool {
	in := code[pc]
	switch in.Op {
	case OpCall, OpCallUndef, OpCallCall:
		return in.A == in.B
	case OpPostIncGetIndex:
		return in.A != in.B && pc+1 < len(code) && code[pc+1].Op == OpGetIndex && code[pc+1].C == in.A
	case OpPostInc:
		return in.FuseCompound()
	case OpGetIndex:
		if pc+1 >= len(code) {
			return false
		}
		next := code[pc+1]
		return next.Op == OpAdd && (next.B == in.A) != (next.C == in.A) ||
			(next.Op == OpBitAndK || next.Op == OpShrK) && next.B == in.A
	case OpShrK, OpShlK:
		if pc+1 >= len(code) {
			return false
		}
		next := code[pc+1]
		return next.Op == OpAdd && (next.B == in.A) != (next.C == in.A)
	default:
		return false
	}
}

// MarkFusions records which consecutive instructions can run together.
// poller, when not nil, is called periodically during long scans.
func (f *Func) MarkFusions(poller poll.Poller) {
	var pacer poll.Pacer
	for pc := range f.Code {
		pacer.Step(poller)
		first := &f.Code[pc]
		first.Flags &^= FlagUnrollIncGetIndex | FlagFuseNext | FlagFuseCompound
		if pc+1 < len(f.Code) && fusionPair(*first, f.Code[pc+1], pc) {
			first.Flags |= FlagFuseNext
		}
		if pc+2 < len(f.Code) && fusionTriple(f.Code[pc:pc+3]) {
			first.Flags |= FlagFuseCompound
		}
		if first.Flags&FlagAccumulate != 0 && !canAccumulate(*first) {
			first.Flags &^= FlagAccumulate
		}
		if first.Flags&FlagDiscard != 0 && !canDiscard(f.Code, pc) {
			first.Flags &^= FlagDiscard
		}
	}
	for pc := 0; pc+8 < len(f.Code); pc++ {
		pacer.Step(poller)
		if f.Code[pc].FuseCompound() && canUnrollIncGetIndex(f.Code[pc:pc+9]) {
			f.Code[pc].Flags |= FlagUnrollIncGetIndex
		}
	}
}

// canUnrollIncGetIndex reports whether the nine instructions of seq form three consecutive
// OpIncGetIndex + OpGetIndex + OpAdd triples reading from the same array register with no
// register aliasing that would invalidate reusing the first array lookup across all three.
func canUnrollIncGetIndex(seq []Instr) bool {
	i, n, n2 := seq[0], seq[1], seq[2]
	m1, mn1, ma1 := seq[3], seq[4], seq[5]
	m2, mn2, ma2 := seq[6], seq[7], seq[8]
	if i.Op != OpIncGetIndex || !fusionTriple(seq[0:3]) ||
		m1.Op != OpIncGetIndex || m1.A != m1.B || !fusionTriple(seq[3:6]) ||
		m2.Op != OpIncGetIndex || m2.A != m2.B || !fusionTriple(seq[6:9]) {
		return false
	}
	accReg := n2.A
	if mn1.B != n.B || mn2.B != n.B ||
		ma1.A != accReg || ma1.B != accReg || ma1.C != mn1.A ||
		ma2.B != accReg || ma2.C != mn2.A {
		return false
	}
	// Check MayWrite hazards across the 9-instruction window:
	// - n.B (array receiver) is reused by mn1 (seq[4]) and mn2 (seq[7]), so seq[1:7] must not write it.
	// - accReg is held in a local across seq[3:5] and seq[6:8], so neither range may write it.
	// - m1.B is written at seq[3] and must not be clobbered by seq[4:9].
	// - m2.B is read and written eagerly alongside seq[3], so seq[2:6] and seq[7:9] must not write it.
	return !MayWriteRange(seq, 1, 7, int(n.B)) &&
		!MayWriteRange(seq, 3, 5, int(accReg)) &&
		!MayWriteRange(seq, 6, 8, int(accReg)) &&
		!MayWriteRange(seq, 4, 9, int(m1.B)) &&
		!MayWriteRange(seq, 2, 6, int(m2.B)) &&
		!MayWriteRange(seq, 7, 9, int(m2.B))
}

func fusionPair(first, second Instr, pc int) bool {
	switch first.Op {
	case OpGetGlobal, OpGetGlobalOrUndef,
		OpGetProp, OpGetLength, OpGetArgsLength, OpGetIndexInt, OpGetArgsIndex, OpGetArgsIndexInt,
		OpMulAdd, OpMulK, OpShlK, OpShrK, OpIterNext, OpCallUndef:
		return second.Op == OpAdd &&
			(second.A == second.B && second.C == first.A || second.A == second.C && second.B == first.A)
	case OpAdd:
		return second.Op == OpGetIndex && second.C == first.A && second.B != first.A
	case OpMul:
		return (second.Op == OpAdd && (second.A == second.B && second.C == first.A || second.A == second.C && second.B == first.A)) ||
			(second.Op == OpSetIndex && second.C == first.A)
	case OpGetIndex:
		return (second.Op == OpAdd && (second.A == second.B && second.C == first.A || second.A == second.C && second.B == first.A)) ||
			((second.Op == OpBitAndK || second.Op == OpShrK) && second.B == first.A)
	case OpBitAndK:
		return (second.Op == OpShlK && second.B == first.A) ||
			(second.Op == OpSetIndex && second.C == first.A && second.A != first.A && second.B != first.A) ||
			(second.Op == OpAdd && (second.A == second.B && second.C == first.A || second.A == second.C && second.B == first.A))
	case OpInc, OpDec, OpPostInc, OpPostDec, OpIncUpval, OpDecUpval, OpAddK, OpSubK:
		return (second.Op == OpJump || second.Op.IsLoopBack()) && int(second.A) <= pc
	case OpSetIndexInt:
		return second.Op == OpSetIndexInt && second.A == first.A
	case OpNewObject:
		return second.Op == OpCopyProps && second.A == first.A && second.B != first.A
	}
	return false
}

// isCompoundAddStep reports whether second adds to the value produced in first.A.
func isCompoundAddStep(first, second Instr) bool {
	return second.Op == OpAdd && second.B == first.A && second.C != first.A ||
		(second.Op == OpAddK || second.Op == OpInc || second.Op == OpDec) && second.B == first.A
}

// isCompoundIndexStep reports whether second adds to or subtracts from the value produced in first.A.
func isCompoundIndexStep(first, second Instr) bool {
	return isCompoundAddStep(first, second) ||
		second.Op == OpSub && second.B == first.A && second.C != first.A ||
		second.Op == OpSubK && second.B == first.A
}

func fusionTriple(seq []Instr) bool {
	first, second, third := seq[0], seq[1], seq[2]
	switch first.Op {
	case OpGetIndex:
		return isCompoundIndexStep(first, second) &&
			!MayWriteRange(seq, 0, 2, int(first.B)) && !MayWriteRange(seq, 0, 2, int(first.C)) &&
			third.Op == OpSetIndex && third.A == first.B && third.B == first.C && third.C == second.A
	case OpGetIndexInt:
		return isCompoundIndexStep(first, second) &&
			!MayWriteRange(seq, 0, 2, int(first.B)) &&
			third.Op == OpSetIndexInt && third.A == first.B && third.B == first.C && third.C == second.A
	case OpInc:
		return second.Op == OpGetUpval && (third.Op == OpLoopLt || third.Op == OpLoopLe) &&
			third.B == first.A && third.C == second.A && !MayWriteRange(seq, 1, 2, int(first.A))
	case OpIncGetIndex:
		return second.Op == OpGetIndex && second.C == first.A &&
			third.Op == OpAdd && (third.B == second.A) != (third.C == second.A)
	case OpPostInc:
		return first.A != first.B &&
			second.Op == OpBitAndK && !MayWriteRange(seq, 1, 2, int(first.A)) && !mayReadRange(seq, 1, 2, int(first.A)) &&
			third.Op == OpSetIndex &&
			third.B == first.A && third.C == second.A &&
			third.A != first.A && third.A != second.A
	case OpPostIncGetIndex:
		return second.Op == OpGetIndex && second.C == first.A &&
			(third.Op == OpShrK || third.Op == OpBitAndK) && third.B == second.A
	case OpInstanceof:
		return second.Op == OpExtra && (third.Op == OpJumpIf || third.Op == OpJumpIfNot) && third.B == first.A
	case OpMulAdd:
		return second.Op == OpAdd &&
			(third.Op == OpSetIndex && third.C == second.A ||
				third.Op == OpMul && (third.B == second.A) != (third.C == second.A))
	case OpMulSub:
		return second.Op == OpSub && second.C == first.A && second.B != first.A &&
			third.Op == OpSetIndex && third.C == second.A
	case OpShrK:
		return second.Op == OpShrK && second.B != first.A && second.A != first.A &&
			third.Op == OpAdd &&
			(third.B == first.A && third.C == second.A || third.B == second.A && third.C == first.A)
	}
	return false
}

// CanFusePair reports whether the interpreter may execute code[pc] and the instruction
// after it in one step.
func CanFusePair(code []Instr, pc int) bool {
	second := NextPC(code, pc)
	if second >= len(code) {
		return false
	}
	first, next := code[pc], code[second]
	if first.FuseNext() && second == pc+1 && fusionPair(first, next, pc) {
		return true
	}
	switch first.Op {
	case OpCopyPropToGlobal, OpResolveGlobal:
		return next.Op == OpGetProp
	case OpGetPropChain:
		return (next.Op == OpGetProp || next.Op == OpGetPropChain) && next.B == first.A
	case OpIncGetIndex, OpPostIncGetIndex:
		return next.Op == OpGetIndex && next.C == first.A
	case OpMulAdd:
		return next.Op == OpAdd && (next.B == first.A) != (next.C == first.A)
	case OpMulSub:
		return next.Op == OpSub && next.C == first.A && next.B != first.A
	case OpGetMethod:
		return next.Op == OpCall && next.B == first.A
	case OpIterNextPair:
		return next.Op == OpIterNext && next.B == first.B
	case OpInstanceof:
		return first.FuseCompound() && fusionTriple(code[pc:second+1])
	}
	return false
}

// CanFuseTriple reports whether the interpreter may execute code[pc] and the two
// instructions after it in one step.
func CanFuseTriple(code []Instr, pc int) bool {
	second := NextPC(code, pc)
	if second >= len(code) {
		return false
	}
	third := NextPC(code, second)
	if third >= len(code) {
		return false
	}
	if second != pc+1 || third != pc+2 {
		return false
	}
	if code[pc].Op == OpBitAndK {
		return code[pc].FuseNext() && code[second].FuseNext() && canFuseBitAndShlAdd(code, pc)
	}
	if code[pc].FuseCompound() && fusionTriple(code[pc:pc+3]) {
		return true
	}
	return code[pc].Op == OpGetPropAdd && CanPromoteGetPropAdd(code, pc)
}

// CanPromoteGetPropAdd reports whether code[pc] is an [OpGetProp] (or [OpGetPropAdd]) followed by
// an [OpAdd], [OpAddK], [OpInc], or [OpDec] and an [OpSetProp] forming a compound property update.
func CanPromoteGetPropAdd(code []Instr, pc int) bool {
	if pc < 0 || pc+2 >= len(code) {
		return false
	}
	first, second, third := code[pc], code[pc+1], code[pc+2]
	if first.Op != OpGetProp && first.Op != OpGetPropAdd {
		return false
	}
	if first.Op == OpGetProp && pc > 0 && (code[pc-1].Op == OpGetPropChain || code[pc-1].Op == OpCopyPropToGlobal) {
		return false
	}
	return isCompoundAddStep(first, second) &&
		second.A != first.B && first.A != first.B &&
		third.Op == OpSetProp && third.A == first.B && third.C == second.A
}

// WritesAUnconditionally reports whether code[pc] always writes register A on normal completion.
func WritesAUnconditionally(code []Instr, pc int) bool {
	in := code[pc]
	return in.Op.UnconditionalDefA() && !in.Discard() && !SkipsDestWriteWhenFused(code, pc)
}

// SkipsDestWriteWhenFused reports whether fusion may elide the destination write at pc.
func SkipsDestWriteWhenFused(code []Instr, pc int) bool {
	return fusedConsumer(code, pc) >= 0
}

// fusedConsumer returns the PC that consumes the elided result, or -1.
func fusedConsumer(code []Instr, pc int) int {
	if pc < 0 || pc >= len(code) {
		return -1
	}
	switch code[pc].Op {
	case OpMulAdd, OpMulSub:
		return pc + 1
	case OpBitAndK:
		if IsBitAndShlAdd(code, pc) {
			return pc + 2
		}
	}
	return -1
}

func canFuseBitAndShlAdd(code []Instr, pc int) bool {
	first, second := code[pc], code[pc+1]
	return first.Op == OpBitAndK && second.Op == OpShlK &&
		fusionPair(first, second, pc) && fusionPair(second, code[pc+2], pc+1)
}

// IsBitAndShlAdd reports whether a fused shift and addition can skip writing
// the destination of the [OpBitAndK] at pc.
func IsBitAndShlAdd(code []Instr, pc int) bool {
	return pc >= 0 && pc+2 < len(code) && code[pc+1].A == code[pc].A &&
		code[pc+1].Discard() && canFuseBitAndShlAdd(code, pc)
}

// ClearFrom returns the first register from [Func.NumParams] on that a new frame must clear.
// poller, when not nil, is called periodically during long scans.
func ClearFrom(poller poll.Poller, f *Func) int {
	clearFrom := f.NumParams
	var pacer poll.Pacer
	for _, instr := range f.Code {
		pacer.Step(poller)
		switch instr.Op {
		case OpLoadThis, OpLoadThisSloppy, OpLoadNewTarget, OpLoadHome, OpLoadCallee, OpLoadTDZ:
			if int(instr.A) == clearFrom {
				clearFrom++
				continue
			}
		}
		break
	}
	return clearFrom
}

// TrimClear returns the smallest prefix end in [clearFrom, f.NumClear] such that every register
// in [result, f.NumClear) is uncaptured and never read before being unconditionally overwritten
// on any path from function entry. It returns f.NumClear for generators, async functions,
// functions whose NumClear exceeds 64, and functions that use eval or with or that materialize
// the arguments object.
// poller, when not nil, is called periodically during long runs.
func TrimClear(poller poll.Poller, f *Func, clearFrom int) int {
	nclear := f.NumClear
	code := f.Code
	if clearFrom >= nclear || nclear > 64 || f.IsGenerator || f.IsAsync || len(code) == 0 {
		return nclear
	}
	var pacer poll.Pacer
	var captured uint64
	for _, p := range f.Protos {
		pacer.Step(poller)
		for _, u := range p.Upvals {
			pacer.Step(poller)
			if u.Local && int(u.Index) < nclear {
				captured |= 1 << uint(u.Index)
			}
		}
	}
	pcs := make([]int, 0, len(code))
	for pc := 0; pc < len(code); pc = NextPC(code, pc) {
		if poller != nil && len(pcs)&1023 == 1023 {
			poller.Poll()
		}
		switch code[pc].Op {
		case OpEvalScope, OpWith, OpArguments, OpCallEval, OpCallEvalSpread,
			OpTailCallEval, OpTailCallEvalSpread, OpYield, OpAwait:
			return nclear
		}
		pcs = append(pcs, pc)
	}
	cand := ((uint64(1) << uint(nclear)) - 1) &^ ((uint64(1) << uint(clearFrom)) - 1)
	if captured&cand == cand {
		return nclear
	}
	// Bucket handler start/end boundaries so each backward pass maintains the union of
	// live[h.Target] over active handlers in O(len(code) + len(f.Handlers)) time.
	var enterHead, leaveHead []int32
	var enterNext, leaveNext []int32
	var hMask []uint64
	hasHandlers := false
	if len(f.Handlers) > 0 {
		enterHead = make([]int32, len(code))
		leaveHead = make([]int32, len(code))
		for i := range enterHead {
			pacer.Step(poller)
			enterHead[i] = -1
			leaveHead[i] = -1
		}
		enterNext = make([]int32, len(f.Handlers))
		leaveNext = make([]int32, len(f.Handlers))
		hMask = make([]uint64, len(f.Handlers))
		for i, h := range f.Handlers {
			if poller != nil && i&1023 == 1023 {
				poller.Poll()
			}
			start := max(int(h.Start), 0)
			end := min(int(h.End), len(code))
			if start >= end || h.Target < 0 || int(h.Target) >= len(code) {
				continue
			}
			hasHandlers = true
			enterNext[i] = enterHead[end-1]
			enterHead[end-1] = int32(i)
			if start > 0 {
				leaveNext[i] = leaveHead[start-1]
				leaveHead[start-1] = int32(i)
			}
		}
	}
	const maxTrimClearIters = 16
	live := make([]uint64, len(code))
	var steps int
	converged := false
	for range maxTrimClearIters {
		changed := false
		var activeMask uint64
		var bitCount [64]int32
		evPC := len(code) - 1
		for _, pc := range slices.Backward(pcs) {

			if poller != nil {
				steps++
				if steps&1023 == 0 {
					poller.Poll()
				}
			}
			if hasHandlers {
				for ; evPC >= pc; evPC-- {
					for hi := enterHead[evPC]; hi >= 0; hi = enterNext[hi] {
						pacer.Step(poller)
						m := live[f.Handlers[hi].Target] & cand
						hMask[hi] = m
						for x := m; x != 0; x &= x - 1 {
							b := bits.TrailingZeros64(x)
							if bitCount[b] == 0 {
								activeMask |= 1 << uint(b)
							}
							bitCount[b]++
						}
					}
					for hi := leaveHead[evPC]; hi >= 0; hi = leaveNext[hi] {
						pacer.Step(poller)
						m := hMask[hi]
						for x := m; x != 0; x &= x - 1 {
							b := bits.TrailingZeros64(x)
							bitCount[b]--
							if bitCount[b] == 0 {
								activeMask &^= 1 << uint(b)
							}
						}
					}
				}
			}
			in, x, ops := instrAt(code, pc)
			var out uint64
			def := clearedDef(code, pc, nclear)
			if consumer := fusedConsumer(code, pc); consumer >= 0 {
				// The fallback writes A. The fused consumer reads the result directly
				// and leaves the old A live unless the consumer overwrites it.
				if consumer < len(code) {
					defA := uint64(1) << uint(in.A)
					out = live[NextPC(code, pc)] &^ defA
					c, cx, cops := instrAt(code, consumer)
					out |= cops.readMask(c, cx, nclear) &^ defA
					if skip := NextPC(code, consumer); skip < len(code) {
						out |= live[skip] &^ clearedDef(code, consumer, nclear)
					}
				}
			} else if flow := opcodes[in.Op].flow; flow == flowNext || flow == FlowNextOrSkip {
				if next := NextPC(code, pc); next < len(code) {
					out |= live[next]
					if flow == FlowNextOrSkip {
						// A skip does the work of the skipped instruction, its write included.
						if skip := NextPC(code, next); skip < len(code) {
							out |= live[skip] &^ clearedDef(code, next, nclear)
						}
					}
				}
			}
			for field := FieldA; field <= FieldXB; field++ {
				if ops.kind(field) == OperandTarget {
					if t := int(operand(in, x, field)); t >= 0 && t < len(code) {
						out |= live[t]
					}
				}
			}
			use := ops.readMask(in, x, nclear)
			inLive := ((out &^ def) | activeMask | use) & cand
			if inLive != live[pc] {
				live[pc] = inLive
				changed = true
			}
		}
		if !changed {
			converged = true
			break
		}
	}
	if !converged {
		return nclear
	}
	needed := live[0] | captured
	for nclear > clearFrom && needed&(uint64(1)<<uint(nclear-1)) == 0 {
		nclear--
	}
	return nclear
}

// clearedDef returns the mask of the register below limit that the instruction at pc always
// overwrites, or 0.
func clearedDef(code []Instr, pc, limit int) uint64 {
	in := code[pc]
	if WritesAUnconditionally(code, pc) && in.A >= 0 && int(in.A) < limit {
		return 1 << uint(in.A)
	}
	return 0
}

func (ops *operands) readMask(in, x Instr, limit int) uint64 {
	var mask uint64
	for _, r := range ops.Reads {
		start := operand(in, x, r.At)
		if start < 0 {
			continue
		}
		first := int64(start) + int64(r.Offset)
		if first >= int64(limit) {
			continue
		}
		var end int
		if r.Len == RegsToEnd {
			end = limit
		} else {
			n := int64(r.Len)
			if r.Counted {
				n += int64(ops.count(in, x))
			}
			end = int(min(max(first+n, 0), int64(limit)))
		}
		for reg := int(max(first, 0)); reg < end; reg++ {
			mask |= 1 << uint(reg)
		}
	}
	meta := opcodes[in.Op].meta
	if meta&metaSkipSuperSpreadArg != 0 && in.C == 1 {
		if reg := int(in.B) + 2; reg >= 0 && reg < limit {
			mask &^= 1 << uint(reg)
		}
	}
	if meta&metaCheckPrefixStrings != 0 && in.C > 0 {
		for reg := max(int(in.A-in.C), 0); reg < min(int(in.A), limit); reg++ {
			mask |= 1 << uint(reg)
		}
	}
	return mask
}
