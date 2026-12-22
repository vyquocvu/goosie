// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler

import (
	"math/bits"
	"slices"

	"github.com/hajimehoshi/ekuma/internal/ast"
	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/poll"
)

// Appending or prepending to a variable can leave a string in its register that the next
// instruction growing it may extend in place. settleAppends tracks escaping reads over the
// finished bytecode CFG and inserts OpSeal before reads that can retain a reference to the
// string (reading its length needs no seal), disabling in-place growth only when a register
// has a hidden reader, self-append, or an unsealable adjacent read. sealLoop hoists a single
// OpSeal before a read-only loop so CFG analysis sees the register already sealed inside it.

// sealLoop emits, before the loop s, an OpSeal of each variable with OpAppends that s mentions but
// does not append to, so that its reads in s need no seals. It returns the mark to pass to
// endLoop after s.
func (f *fn) sealLoop(s ast.Stmt) int {
	mark := len(f.loopSeals)
	var candidates []*binding
	for _, b := range f.appendBindings {
		f.c.step()
		if b.loopSealed || f.uncheckedLocal(b.name) != b {
			continue
		}
		candidates = append(candidates, b)
	}
	if len(candidates) == 0 {
		return mark
	}
	if len(candidates) == 1 {
		b := candidates[0]
		if mentioned, appended, ok := f.loopUse(s, b.name); ok && mentioned && !appended {
			f.emit(bytecode.OpSeal, b.reg, 0, 0)
			b.loopSealed = true
			f.loopSeals = append(f.loopSeals, b)
		}
		return mark
	}
	ls := &f.loopScan
	if ls.nodes >= maxLoopScanNodes {
		return mark
	}
	byName := make(map[string]int, len(candidates))
	for i, b := range candidates {
		f.c.step()
		byName[b.name] = i
	}
	mentioned := make([]bool, len(candidates))
	appended := make([]bool, len(candidates))
	f.c.walk(s, func(n ast.Node) bool {
		ls.nodes++
		if ls.nodes >= maxLoopScanNodes {
			return false
		}
		switch n := n.(type) {
		case *ast.Identifier:
			if idx, ok := byName[n.Name]; ok {
				mentioned[idx] = true
			}
		case *ast.AssignExpr:
			id, ok := n.Target.(*ast.Identifier)
			if !ok {
				break
			}
			idx, ok := byName[id.Name]
			if !ok {
				break
			}
			switch n.Op {
			case ast.OpAdd:
				appended[idx] = true
			case ast.OpNone:
				if v, ok := n.Value.(*ast.BinaryExpr); ok && v.Op == ast.OpAdd {
					l, lok := v.Left.(*ast.Identifier)
					r, rok := v.Right.(*ast.Identifier)
					if lok && l.Name == id.Name || rok && r.Name == id.Name {
						appended[idx] = true
					}
				}
			}
		}
		return true
	})
	if ls.nodes >= maxLoopScanNodes {
		return mark
	}
	for i, b := range candidates {
		f.c.step()
		if mentioned[i] && !appended[i] {
			f.emit(bytecode.OpSeal, b.reg, 0, 0)
			b.loopSealed = true
			f.loopSeals = append(f.loopSeals, b)
		}
	}
	return mark
}

// endLoop ends what sealLoop started for the loop that returned mark.
func (f *fn) endLoop(mark int) {
	for _, b := range f.loopSeals[mark:] {
		f.c.step()
		b.loopSealed = false
	}
	poll.Clear(f.c.poll, f.loopSeals[mark:])
	f.loopSeals = f.loopSeals[:mark]
}

// maxLoopScanNodes is the number of nodes that the walks of loopUse visit at most in a function,
// so that the walks of nested loops stay linear in the size of the function.
const maxLoopScanNodes = 1 << 16

// loopScan is the state of the walks of loopUse in a function.
type loopScan struct {
	name      string
	mentioned bool
	appended  bool

	// nodes is the number of nodes visited so far in the function.
	nodes int

	// visit is the function that walks the nodes, made once.
	visit func(ast.Node) bool
}

// loopUse reports whether n mentions the variable name, and whether it has an assignment to the
// variable that can be an append. ok is false when the function walked too many nodes to tell.
func (f *fn) loopUse(n ast.Node, name string) (mentioned, appended, ok bool) {
	ls := &f.loopScan
	if ls.nodes >= maxLoopScanNodes {
		return false, false, false
	}
	if ls.visit == nil {
		ls.visit = ls.node
	}
	ls.name = name
	ls.mentioned = false
	ls.appended = false
	f.c.walk(n, ls.visit)
	return ls.mentioned, ls.appended, ls.nodes < maxLoopScanNodes
}

func (ls *loopScan) node(n ast.Node) bool {
	ls.nodes++
	if ls.appended || ls.nodes >= maxLoopScanNodes {
		return false
	}
	switch n := n.(type) {
	case *ast.Identifier:
		ls.mentioned = ls.mentioned || n.Name == ls.name
	case *ast.AssignExpr:
		id, ok := n.Target.(*ast.Identifier)
		if !ok || id.Name != ls.name {
			break
		}
		switch n.Op {
		case ast.OpAdd:
			ls.appended = true
		case ast.OpNone:
			if v, ok := n.Value.(*ast.BinaryExpr); ok && v.Op == ast.OpAdd {
				l, lok := v.Left.(*ast.Identifier)
				r, rok := v.Right.(*ast.Identifier)
				ls.appended = lok && l.Name == ls.name || rok && r.Name == ls.name
			}
		}
	}
	return !ls.appended
}

// appends prepares b for in-place string growth. The caller must preserve operand evaluation order.
func (f *fn) appends(b *binding, value ast.Expr) bool {
	if f.c.disableOpts {
		return false
	}
	sv := f.c.stringValued(value)
	if sv {
		b.stringAppended = true
	}
	if b.appended {
		return true
	}
	name := b.name
	if f.node == nil || f.eval != nil || f.anyMutated || f.withsAround() > 0 || name == "arguments" {
		return false
	}
	// A variable that is neither exclusively string-initialized nor appended with a string-valued
	// expression is left alone, so that seals do not slow down reads of numeric accumulators.
	if (!b.stringInit || b.nonStringWrite) && !sv {
		return false
	}
	// Only the appends in the loops of the function, which repeat, extend their result in place,
	// since extending in place requires seals before the other reads of the variable.
	if !f.inLoop() {
		return false
	}
	// An arguments object can read and write a parameter.
	if f.isParam(name) && (f.node.UsesArguments || f.mutated[name]) {
		return false
	}
	// A nested function can read the variable through an upvalue.
	if f.node.Nested != 0 && (b.id == NoBinding || f.c.resolved.isCaptured(b.id)) {
		return false
	}
	if !slices.Contains(f.appendRegs, b.reg) {
		if len(f.appendRegs) >= 64 {
			return false
		}
		f.appendRegs = append(f.appendRegs, b.reg)
	}
	b.appended = true
	f.appendBindings = append(f.appendBindings, b)
	return true
}

// inLoop reports whether the code being compiled is in a loop of f.
func (f *fn) inLoop() bool {
	for _, c := range f.control {
		if c.isLoop {
			return true
		}
	}
	return false
}

// emitStringGrowth compiles an append or prepend to local and leaves its value in dst if needed.
func (f *fn) emitStringGrowth(local int32, value ast.Expr, dst int32, op bytecode.Opcode) {
	if s, ok := value.(*ast.StringLit); ok {
		if op == bytecode.OpAppend {
			op = bytecode.OpAppendK
		} else {
			op = bytecode.OpPrependK
		}
		f.emit(op, local, f.constStr(s.Value), 0)
	} else {
		mark := f.top
		r := f.immediateOperand(value)
		f.emit(op, local, r, 0)
		f.free(mark)
	}
	if dst >= 0 && dst != local {
		f.emit(bytecode.OpMove, dst, local, 0)
	}
}

// emitConcatK compiles the assignment local = local + s of a local variable that has no
// OpAppends, and leaves its value in dst unless dst is -1.
func (f *fn) emitConcatK(local int32, s *ast.StringLit, dst int32) {
	f.emit(bytecode.OpConcatK, local, local, f.constStr(s.Value))
	if dst >= 0 && dst != local {
		f.emit(bytecode.OpMove, dst, local, 0)
	}
}

// stringValued reports whether the value of e is always a string.
func (c *compiler) stringValued(e ast.Expr) bool {
	var work []ast.Expr
	for {
		c.step()
		switch x := e.(type) {
		case *ast.StringLit, *ast.TemplateLit:
			return true
		case *ast.UnaryExpr:
			if x.Op == ast.OpTypeof {
				return true
			}
		case *ast.BinaryExpr:
			if x.Op == ast.OpAdd {
				work = append(work, x.Right)
				e = x.Left
				continue
			}
		case *ast.CondExpr:
			if c.stringValued(x.Consequent) && c.stringValued(x.Alternate) {
				return true
			}
		case *ast.AssignExpr:
			if x.Op == ast.OpNone {
				e = x.Value
				continue
			}
		case *ast.SequenceExpr:
			if len(x.Exprs) > 0 {
				e = x.Exprs[len(x.Exprs)-1]
				continue
			}
		}
		if len(work) == 0 {
			return false
		}
		e = work[len(work)-1]
		work = work[:len(work)-1]
	}
}

// nonStringValued reports whether the value of e is never a string.
func (c *compiler) nonStringValued(e ast.Expr) bool {
	var work []ast.Expr
	for {
		c.step()
		ok := false
		switch x := e.(type) {
		case *ast.NumberLit, *ast.BoolLit, *ast.NullLit, *ast.BigIntLit,
			*ast.ArrayLit, *ast.ObjectLit, *ast.Function, *ast.Class,
			*ast.RegExpLit, *ast.NewExpr, *ast.UpdateExpr, *ast.PrivateInExpr:
			ok = true
		case *ast.Identifier:
			ok = x.Name == "undefined"
		case *ast.UnaryExpr:
			ok = x.Op != ast.OpTypeof
		case *ast.BinaryExpr:
			ok = x.Op != ast.OpAdd
		case *ast.LogicalExpr:
			work = append(work, x.Right)
			e = x.Left
			continue
		case *ast.CondExpr:
			work = append(work, x.Alternate)
			e = x.Consequent
			continue
		case *ast.AssignExpr:
			switch x.Op {
			case ast.OpNone:
				e = x.Value
				continue
			case ast.OpAdd, ast.OpAnd, ast.OpOr, ast.OpCoalesce:
				ok = false
			default:
				ok = true
			}
		case *ast.SequenceExpr:
			if len(x.Exprs) > 0 {
				e = x.Exprs[len(x.Exprs)-1]
				continue
			}
		}
		if !ok {
			return false
		}
		if len(work) == 0 {
			return true
		}
		e = work[len(work)-1]
		work = work[:len(work)-1]
	}
}

// sealPlan records the CFG-computed OpSeal insertions for one exclusive-ownership pass.
type sealPlan struct {
	regs    []int32
	seals   []uint64
	refused uint64
}

// settleAppends disables in-place string growth for registers with unsafe reads in the
// completed code of f and returns the OpSeal insertions needed before escaping reads.
func (f *fn) settleAppends() sealPlan {
	if len(f.appendRegs) == 0 {
		return sealPlan{}
	}
	regs := f.appendRegs
	f.appendRegs = f.appendRegs[:0]
	code := f.f.Code
	var refused uint64
	var seals []uint64
	allRefused := len(regs) > 64 || f.readsByName()
	if allRefused {
		refused = ^uint64(0)
	} else {
		for _, b := range f.appendBindings {
			f.c.step()
			if b.nonStringWrite && !b.stringAppended {
				if k := slices.Index(regs, b.reg); k >= 0 {
					refused |= uint64(1) << k
				}
			}
		}
		exRefused, exSeals := f.exclusiveReads(regs, false)
		refused |= exRefused | f.hiddenReads(regs)
		seals = exSeals
	}
	poll.Clear(f.c.poll, f.appendBindings)
	f.appendBindings = f.appendBindings[:0]
	if allRefused || refused != 0 {
		isRefused := func(reg int32) bool {
			if allRefused {
				return true
			}
			k := slices.Index(regs, reg)
			return k >= 0 && (k >= 64 || refused&(1<<k) != 0)
		}
		for pc := range code {
			f.c.step()
			in := &code[pc]
			switch in.Op {
			case bytecode.OpAppend, bytecode.OpAppendK, bytecode.OpPrepend, bytecode.OpPrependK:
				if !isRefused(in.A) {
					continue
				}
			default:
				continue
			}
			switch in.Op {
			case bytecode.OpAppend:
				rewriteInstr(in, bytecode.OpAdd, in.A, in.A, in.B, 0)
			case bytecode.OpAppendK:
				rewriteInstr(in, bytecode.OpConcatK, in.A, in.A, in.B, 0)
			case bytecode.OpPrepend:
				rewriteInstr(in, bytecode.OpAdd, in.A, in.B, in.A, 0)
			case bytecode.OpPrependK:
				rewriteInstr(in, bytecode.OpPrependK, in.A, in.B, 1, 0)
			}
		}
	}
	if allRefused || len(seals) == 0 {
		return sealPlan{}
	}
	return sealPlan{
		regs:    regs,
		seals:   seals,
		refused: refused,
	}
}

func (f *fn) canAccumulate(reg int32) bool {
	if f.c.disableOpts {
		return false
	}
	// Legacy function.arguments can read parameters even when the function never uses arguments.
	if int(reg) < f.f.NumParams || f.node == nil || f.eval != nil ||
		f.anyMutated || f.withsAround() > 0 || !f.inLoop() {
		return false
	}
	if slices.Contains(f.accumRegs, reg) {
		return true
	}
	if len(f.accumRegs) >= 64 {
		return false
	}
	f.accumRegs = append(f.accumRegs, reg)
	return true
}

// settleAccums disallows ownership of registers with hidden readers and returns the OpSeal
// insertions needed before explicit escapes. Registers may be reused by bindings with disjoint scopes.
func (f *fn) settleAccums() sealPlan {
	regs := f.accumRegs
	if len(regs) == 0 {
		return sealPlan{}
	}
	var refused uint64
	var seals []uint64
	allRefused := len(regs) > 64 || f.readsByName()
	if !allRefused {
		refused, seals = f.exclusiveReads(regs, true)
		refused |= f.hiddenReads(regs)
	}
	if allRefused || refused != 0 {
		for pc := range f.f.Code {
			f.c.step()
			in := &f.f.Code[pc]
			if in.Accumulate() && (allRefused || refused&(1<<slices.Index(regs, in.A)) != 0) {
				in.Flags &^= bytecode.FlagAccumulate
			}
		}
	}
	if allRefused || len(seals) == 0 {
		return sealPlan{}
	}
	return sealPlan{
		regs:    regs,
		seals:   seals,
		refused: refused,
	}
}

// insertSeals inserts the OpSeal instructions recorded in a and b in a single PC-remapping pass
// and updates jump targets, exception handlers, and source positions.
func (f *fn) insertSeals(a, b sealPlan) {
	var count int
	for _, mask := range a.seals {
		f.c.step()
		count += bits.OnesCount64(mask &^ a.refused)
	}
	for _, mask := range b.seals {
		f.c.step()
		count += bits.OnesCount64(mask &^ b.refused)
	}
	if count == 0 {
		return
	}
	fn := f.f
	code := make([]bytecode.Instr, 0, len(fn.Code)+count)
	// A jump to an instruction must run any seals immediately before it.
	newPCs := make([]int32, len(fn.Code)+1)
	for pc, in := range fn.Code {
		f.c.step()
		newPCs[pc] = int32(len(code))
		firstSeal := len(code)
		if len(a.seals) > 0 {
			for mask := a.seals[pc] &^ a.refused; mask != 0; mask &= mask - 1 {
				f.c.step()
				code = append(code, bytecode.Instr{
					Op: bytecode.OpSeal,
					A:  a.regs[bits.TrailingZeros64(mask)],
				})
			}
		}
		if len(b.seals) > 0 {
			for mask := b.seals[pc] &^ b.refused; mask != 0; mask &= mask - 1 {
				f.c.step()
				reg := b.regs[bits.TrailingZeros64(mask)]
				dup := false
				for _, prev := range code[firstSeal:] {
					f.c.step()
					if prev.A == reg {
						dup = true
						break
					}
				}
				if !dup {
					code = append(code, bytecode.Instr{
						Op: bytecode.OpSeal,
						A:  reg,
					})
				}
			}
		}
		code = append(code, in)
	}
	newPCs[len(fn.Code)] = int32(len(code))
	remapBytecode(f.c, fn, code, newPCs)
}

// pruneDeadOps removes no-op instructions (self-OpMove, and OpSeal on registers for which no
// instruction in the function produces an exclusive value) and remaps all jump targets, handlers,
// and positions.
func (f *fn) pruneDeadOps() {
	b := f.f
	code := b.Code
	var exclusiveMask uint64
	var exclusiveHigh map[int32]bool
	hasSelfMove := false
	hasSeal := false
	for pc, in := range code {
		f.c.step()
		if in.Accumulate() || in.Op == bytecode.OpAppend || in.Op == bytecode.OpAppendK ||
			in.Op == bytecode.OpPrepend || (in.Op == bytecode.OpPrependK && in.C == 0) {
			if uint32(in.A) < 64 {
				exclusiveMask |= 1 << uint(in.A)
			} else {
				if exclusiveHigh == nil {
					exclusiveHigh = make(map[int32]bool)
				}
				exclusiveHigh[in.A] = true
			}
		}
		if in.Op == bytecode.OpMove && in.A == in.B {
			if !hasCoupledPredecessor(code, pc) {
				hasSelfMove = true
			}
		} else if in.Op == bytecode.OpSeal {
			if !hasCoupledPredecessor(code, pc) {
				hasSeal = true
			}
		}
	}
	isExclusive := func(reg int32) bool {
		if uint32(reg) < 64 {
			return exclusiveMask&(1<<uint(reg)) != 0
		}
		return exclusiveHigh[reg]
	}
	if !hasSelfMove {
		if !hasSeal {
			return
		}
		anyDeadSeal := false
		for pc, in := range code {
			f.c.step()
			if in.Op == bytecode.OpSeal && !isExclusive(in.A) && !hasCoupledPredecessor(code, pc) {
				anyDeadSeal = true
				break
			}
		}
		if !anyDeadSeal {
			return
		}
	}
	newPCs := make([]int32, len(code)+1)
	out := make([]bytecode.Instr, 0, len(code))
	removed := 0
	for pc, in := range code {
		f.c.step()
		newPCs[pc] = int32(len(out))
		canDrop := !hasCoupledPredecessor(code, pc)
		if canDrop && ((in.Op == bytecode.OpMove && in.A == in.B) || (in.Op == bytecode.OpSeal && !isExclusive(in.A))) {
			removed++
			continue
		}
		out = append(out, in)
	}
	if removed == 0 {
		return
	}
	newPCs[len(code)] = int32(len(out))
	remapBytecode(f.c, b, out, newPCs)
}

// readsByName reports whether the code of f can reach its variables by name, through a direct
// eval or a with statement.
func (f *fn) readsByName() bool {
	for _, in := range f.f.Code {
		f.c.step()
		switch in.Op {
		case bytecode.OpCallEval, bytecode.OpCallEvalSpread, bytecode.OpTailCallEval, bytecode.OpTailCallEvalSpread,
			bytecode.OpEvalScope, bytecode.OpWith, bytecode.OpResolveName:
			return true
		}
	}
	return false
}

// hiddenReads returns the set of the indices in regs of the registers that code can read without
// an instruction of f that names them: through a closure that captures the register, or for a
// parameter, through the arguments of the frame.
func (f *fn) hiddenReads(regs []int32) uint64 {
	var refused uint64
	for _, p := range f.f.Protos {
		f.c.step()
		for _, d := range p.Upvals {
			f.c.step()
			if !d.Local {
				continue
			}
			for k, r := range regs {
				f.c.step()
				if d.Index == r {
					refused |= 1 << k
				}
			}
		}
	}
	// An arguments object, which can stay mapped to the parameters, or the forwarded arguments
	// read the parameters whenever they are read.
	argsRead := false
	for _, in := range f.f.Code {
		f.c.step()
		switch in.Op {
		case bytecode.OpArguments, bytecode.OpGetArgsLength, bytecode.OpGetArgsIndex, bytecode.OpGetArgsIndexInt,
			bytecode.OpApplyFwd, bytecode.OpCallFwd, bytecode.OpTailApplyFwd, bytecode.OpTailCallFwd:
			argsRead = true
		}
	}
	if argsRead {
		for k, r := range regs {
			f.c.step()
			if int(r) < f.f.NumParams {
				refused |= 1 << k
			}
		}
	}
	return refused
}

// exclusiveReads tracks registers that may own an exclusive value and records where to insert
// an OpSeal before each escaping read, or refuses ownership when an instruction must stay
// adjacent to its predecessor, performs an unsealed self-append/prepend, or (for strings) can
// never reach a growth instruction with an exclusive value.
func (f *fn) exclusiveReads(regs []int32, bigint bool) (refused uint64, seals []uint64) {
	code := f.f.Code
	handlers := f.f.Handlers
	var maxReg int32
	var paramMask uint64
	for k, r := range regs {
		if r > maxReg {
			maxReg = r
		}
		if int(r) < f.f.NumParams {
			paramMask |= uint64(1) << k
		}
	}
	regIdx := make([]int8, maxReg+1)
	for k, r := range regs {
		regIdx[r] = int8(k + 1)
	}
	bitOf := func(r int32) uint64 {
		if uint32(r) <= uint32(maxReg) {
			if idx := regIdx[r]; idx != 0 {
				return uint64(1) << (idx - 1)
			}
		}
		return 0
	}
	runMask := func(pc int, extra bool, countMask uint8, w bytecode.Regs) uint64 {
		first, end := writtenRegs(code, pc, extra, countMask, w, maxReg)
		if first >= end {
			return 0
		}
		if first < 0 {
			first = 0
		}
		if end == first+1 {
			if idx := regIdx[first]; idx != 0 {
				return uint64(1) << (idx - 1)
			}
			return 0
		}
		var m uint64
		if end-first <= int32(len(regs)) {
			for r := first; r < end; r++ {
				if idx := regIdx[r]; idx != 0 {
					m |= uint64(1) << (idx - 1)
				}
			}
		} else {
			for k, r := range regs {
				if r >= first && r < end {
					m |= uint64(1) << k
				}
			}
		}
		return m
	}
	escapeMask := func(pc int, extra bool, countMask uint8, reads []bytecode.Regs) uint64 {
		op := code[pc].Op
		switch {
		case op == bytecode.OpCloseUpvals:
			return 0
		case op == bytecode.OpRestArgs:
			return paramMask
		case !bigint && op == bytecode.OpGetLength:
			return 0
		case bigint && readsBigIntWithoutEscape(op):
			return 0
		}
		var m uint64
		for _, w := range reads {
			m |= runMask(pc, extra, countMask, w)
		}
		return m
	}
	writeMask := func(pc int, extra bool, countMask, targetMask uint8, writes []bytecode.Regs) uint64 {
		if targetMask != 0 {
			return 0
		}
		if len(writes) == 1 && writes[0] == (bytecode.Regs{At: bytecode.FieldA, Len: 1}) {
			if !bytecode.WritesAUnconditionally(code, pc) {
				return 0
			}
			return bitOf(code[pc].A)
		}
		var m uint64
		for _, w := range writes {
			if w.Len == bytecode.RegsToEnd {
				continue
			}
			if w.At == bytecode.FieldA && w.Offset == 0 && w.Len == 1 && !w.Counted &&
				!bytecode.WritesAUnconditionally(code, pc) {
				continue
			}
			m |= runMask(pc, extra, countMask, w)
		}
		return m
	}

	// in holds, by instruction, the set of the registers that may own a value before it.
	in := make([]uint64, len(code))
	seen := make([]bool, len(code))
	var reused uint64
	stack := []int32{0}
	seen[0] = true
	flow := func(pc int, state uint64) {
		if pc >= len(code) {
			return
		}
		if seen[pc] && in[pc]|state == in[pc] {
			return
		}
		in[pc] |= state
		seen[pc] = true
		stack = append(stack, int32(pc))
	}
	s := &f.c.scratch.copies
	s.innerHandlers, s.innerFinals, s.handlerNext = buildHandlerCovers(f.c, s.innerHandlers, s.innerFinals, s.handlerNext, handlers, len(code))
	poller := f.c.poll
	var steps int
	for len(stack) > 0 {
		steps++
		if steps&1023 == 0 && poller != nil {
			poller.Poll()
		}
		pc := int(stack[len(stack)-1])
		stack = stack[:len(stack)-1]
		inst := code[pc]
		if inst.Op == bytecode.OpExtra {
			continue
		}
		ops := inst.Op.Operands()
		countMask := ops.CountMask()
		targetMask := ops.TargetMask()
		grows := inst.Op == bytecode.OpAppend || inst.Op == bytecode.OpAppendK ||
			inst.Op == bytecode.OpPrepend || inst.Op == bytecode.OpPrependK && inst.C == 0
		if bigint {
			grows = inst.Accumulate()
		}
		before := in[pc]
		after := before
		var grewBit uint64
		if grows {
			if bit := bitOf(inst.A); bit != 0 {
				grewBit = bit
				if !bigint && before&bit != 0 {
					if (inst.Op == bytecode.OpAppend || inst.Op == bytecode.OpPrepend) && inst.B == inst.A {
						refused |= bit
					} else {
						reused |= bit
					}
				}
				after |= bit
			}
		}
		if mask := before &^ grewBit; mask != 0 {
			if inst.Op == bytecode.OpSeal {
				if bit := bitOf(inst.A); bit != 0 {
					after &^= bit
					mask &^= bit
				}
			}
			if mask != 0 {
				if esc := mask & escapeMask(pc, ops.Extra, countMask, ops.Reads); esc != 0 {
					if canInsertSeal(code, pc) {
						if seals == nil {
							seals = make([]uint64, len(code))
						}
						seals[pc] |= esc
						after &^= esc
					} else {
						refused |= esc
					}
				}
				if wr := mask & writeMask(pc, ops.Extra, countMask, targetMask, ops.Writes); wr != 0 {
					after &^= wr
				}
			}
		}
		if fl := inst.Op.Flow(); fl != bytecode.FlowEnd {
			next := bytecode.NextPC(code, pc)
			flow(next, after)
			if fl == bytecode.FlowNextOrSkip && next < len(code) {
				flow(bytecode.NextPC(code, next), after)
			}
		}
		if targetMask != 0 {
			for _, t := range targetsOf(code, pc, ops.Extra, targetMask) {
				if t < 0 {
					break
				}
				flow(int(t), after)
			}
		}
		if len(s.innerHandlers) > 0 {
			if hi := s.innerHandlers[pc]; hi >= 0 {
				// An instruction that throws may have written its registers or not.
				flow(int(handlers[hi].Target), before|after)
				if len(s.innerFinals) > 0 {
					if fi := s.innerFinals[pc]; fi >= 0 && fi != hi {
						flow(int(handlers[fi].Target), before|after)
					}
				}
			}
		}
	}
	if !bigint {
		all := ^uint64(0)
		if len(regs) < 64 {
			all = uint64(1)<<len(regs) - 1
		}
		refused |= all &^ reused
	}
	return refused, seals
}

func readsBigIntWithoutEscape(op bytecode.Opcode) bool {
	return op.ReadsBigIntWithoutEscape()
}

func hasCoupledPredecessor(code []bytecode.Instr, pc int) bool {
	if pc == 0 {
		return false
	}
	prev := code[pc-1].Op
	if prev.IsCoupledHead() {
		return true
	}
	return pc >= 2 && prev == bytecode.OpExtra && code[pc-2].Op.IsCoupledHead()
}

func canInsertSeal(code []bytecode.Instr, pc int) bool {
	return !hasCoupledPredecessor(code, pc)
}
