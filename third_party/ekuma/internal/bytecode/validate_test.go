// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package bytecode_test

import (
	"errors"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/srcpos"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// validFunc returns a valid function, which the cases of TestValidate break.
func validFunc() *bytecode.Func {
	return &bytecode.Func{
		Name: "f",
		File: "test.js",
		Code: []bytecode.Instr{
			{Op: bytecode.OpLoadInt, A: 0, B: 1},
			{Op: bytecode.OpJumpIfNot, A: 6, B: 0},
			{Op: bytecode.OpGetPropChain, A: 1, B: 0, C: 0},
			{Op: bytecode.OpGetProp, A: 1, B: 1, C: 1},
			{Op: bytecode.OpInstanceof, A: 1, B: 1, C: 0},
			{Op: bytecode.OpExtra, A: 2},
			{Op: bytecode.OpCall, A: 1, B: 1, C: 1},
			{Op: bytecode.OpReturn, A: 1},
		},
		Keys:      []wtf8.String{"x", "y", "prototype"},
		NumCaches: 3,
		NumRegs:   4,
		Handlers: []bytecode.Handler{
			{
				Start:  2,
				End:    4,
				Target: 7,
				Reg:    1,
			},
			{
				Start:  0,
				End:    6,
				Target: 7,
				Reg:    1,
			},
		},
		Positions: []bytecode.Pos{
			{
				PC:     0,
				Offset: 0,
			},
			{
				PC:     2,
				Offset: 4,
			},
		},
		Lines: srcpos.NewTable("f(); x.y;"),
		Protos: []*bytecode.Func{
			{
				Code: []bytecode.Instr{
					{Op: bytecode.OpReturnUndef},
				},
			},
		},
	}
}

func TestValidate(t *testing.T) {
	testCases := []struct {
		name string

		// breakFunc breaks the valid function f.
		breakFunc func(f *bytecode.Func)

		// err is the error, and pc the instruction, that Validate reports; nested says that
		// the error is in the nested function.
		err    error
		pc     int
		nested bool
	}{
		{
			name:      "valid",
			breakFunc: func(f *bytecode.Func) {},
		},
		{
			name: "accumulation with distinct destination",
			breakFunc: func(f *bytecode.Func) {
				f.Code[0] = bytecode.Instr{
					Op:    bytecode.OpAdd,
					Flags: bytecode.FlagAccumulate,
					A:     0,
					B:     1,
					C:     2,
				}
			},
			err: bytecode.ErrValue,
		},
		{
			name: "discard on non-call",
			breakFunc: func(f *bytecode.Func) {
				f.Code[0] = bytecode.Instr{
					Op:    bytecode.OpMove,
					Flags: bytecode.FlagDiscard,
					A:     0,
					B:     0,
				}
			},
			err: bytecode.ErrValue,
		},
		{
			name: "unroll on non-incgetindex",
			breakFunc: func(f *bytecode.Func) {
				f.Code[0] = bytecode.Instr{
					Op:    bytecode.OpMove,
					Flags: bytecode.FlagUnrollIncGetIndex,
					A:     0,
					B:     0,
				}
			},
			err: bytecode.ErrSequence,
		},
		{
			name: "register",
			breakFunc: func(f *bytecode.Func) {
				f.Code[3].A = 4
			},
			err: bytecode.ErrRegister,
			pc:  3,
		},
		{
			name: "indexed arguments read in a generator",
			breakFunc: func(f *bytecode.Func) {
				f.IsGenerator = true
				f.Code[0].Op = bytecode.OpGetArgsIndex
			},
			err: bytecode.ErrOpcode,
			pc:  0,
		},
		{
			name: "indexed arguments read in an async function",
			breakFunc: func(f *bytecode.Func) {
				f.IsAsync = true
				f.Code[0].Op = bytecode.OpGetArgsIndex
			},
			err: bytecode.ErrOpcode,
			pc:  0,
		},
		{
			name: "constant indexed arguments read in a generator",
			breakFunc: func(f *bytecode.Func) {
				f.IsGenerator = true
				f.Code[0].Op = bytecode.OpGetArgsIndexInt
				f.Code[0].C = 0
			},
			err: bytecode.ErrOpcode,
			pc:  0,
		},
		{
			name: "call arguments past the registers",
			breakFunc: func(f *bytecode.Func) {
				f.Code[6].C = 2
			},
			err: bytecode.ErrRegister,
			pc:  6,
		},
		{
			name: "key",
			breakFunc: func(f *bytecode.Func) {
				f.Code[3].C = 3
			},
			err: bytecode.ErrIndex,
			pc:  3,
		},
		{
			name: "flag",
			breakFunc: func(f *bytecode.Func) {
				f.Code[1] = bytecode.Instr{Op: bytecode.OpJumpIfNullish, A: 6, B: 0, C: 2}
			},
			err: bytecode.ErrValue,
			pc:  1,
		},
		{
			name: "unused operand",
			breakFunc: func(f *bytecode.Func) {
				f.Code[7].B = 1
			},
			err: bytecode.ErrValue,
			pc:  7,
		},
		{
			name: "jump to an extra",
			breakFunc: func(f *bytecode.Func) {
				f.Code[1].A = 5
			},
			err: bytecode.ErrTarget,
			pc:  1,
		},
		{
			name: "extra without an instruction",
			breakFunc: func(f *bytecode.Func) {
				f.Code[4] = bytecode.Instr{Op: bytecode.OpStrictEq, A: 1, B: 1, C: 0}
			},
			err: bytecode.ErrExtra,
			pc:  5,
		},
		{
			name: "RegExp argument outside the call",
			breakFunc: func(f *bytecode.Func) {
				f.RegExps = []bytecode.RegExp{
					{
						Pattern: "a",
					},
				}
				f.Code[0] = bytecode.Instr{Op: bytecode.OpRegExpArg, A: 3, B: 0, C: 0}
			},
			err: bytecode.ErrValue,
			pc:  0,
		},
		{
			name: "constant run past the constants",
			breakFunc: func(f *bytecode.Func) {
				f.Consts = []bytecode.Const{
					{
						Kind: bytecode.ConstNull,
					},
				}
				f.Code[0] = bytecode.Instr{Op: bytecode.OpNewArrayK, A: 0, B: 0, C: 2}
			},
			err: bytecode.ErrIndex,
			pc:  0,
		},
		{
			name: "invalid OpNewObject flag",
			breakFunc: func(f *bytecode.Func) {
				f.Code[0] = bytecode.Instr{Op: bytecode.OpNewObject, A: 0, B: 2, C: 0}
			},
			err: bytecode.ErrValue,
			pc:  0,
		},
		{
			name: "OpNewObjectLit out of range",
			breakFunc: func(f *bytecode.Func) {
				f.Code = []bytecode.Instr{
					{Op: bytecode.OpNewObjectLit, A: 0, B: 0, C: 0},
					{Op: bytecode.OpExtra, A: 1},
					{Op: bytecode.OpReturn, A: 0},
				}
			},
			err: bytecode.ErrIndex,
			pc:  0,
		},
		{
			name: "OpNewObjectLit invalid property count",
			breakFunc: func(f *bytecode.Func) {
				f.NumRegs = 6
				f.ObjectLits = [][]int32{{0}}
				f.Code = []bytecode.Instr{
					{Op: bytecode.OpNewObjectLit, A: 0, B: 0, C: 0},
					{Op: bytecode.OpExtra, A: 5},
					{Op: bytecode.OpReturn, A: 0},
				}
			},
			err: bytecode.ErrValue,
			pc:  0,
		},
		{
			name: "OpNewObjectLit mismatched key count",
			breakFunc: func(f *bytecode.Func) {
				f.NumCaches = 0
				f.Keys = []wtf8.String{"a", "b"}
				f.ObjectLits = [][]int32{{0, 1}}
				f.Code = []bytecode.Instr{
					{Op: bytecode.OpNewObjectLit, A: 0, B: 0, C: 0},
					{Op: bytecode.OpExtra, A: 1},
					{Op: bytecode.OpReturn, A: 0},
				}
			},
			err: bytecode.ErrValue,
			pc:  0,
		},
		{
			name: "OpNewObjectLit duplicate key",
			breakFunc: func(f *bytecode.Func) {
				f.NumCaches = 0
				f.Keys = []wtf8.String{"a"}
				f.ObjectLits = [][]int32{{0, 0}}
				f.Code = []bytecode.Instr{
					{Op: bytecode.OpNewObjectLit, A: 0, B: 0, C: 0},
					{Op: bytecode.OpExtra, A: 2},
					{Op: bytecode.OpReturn, A: 0},
				}
			},
			err: bytecode.ErrValue,
			pc:  0,
		},
		{
			name: "pair without its iterator step",
			breakFunc: func(f *bytecode.Func) {
				f.Code[4] = bytecode.Instr{
					Op: bytecode.OpIterNextPair,
					C:  7,
				}
			},
			err: bytecode.ErrSequence,
			pc:  4,
		},
		{
			name: "property copy without its global store",
			breakFunc: func(f *bytecode.Func) {
				f.Code[2] = bytecode.Instr{
					Op: bytecode.OpCopyPropToGlobal,
					B:  1,
					C:  7,
				}
			},
			err: bytecode.ErrSequence,
			pc:  2,
		},
		{
			name: "chain without its next read",
			breakFunc: func(f *bytecode.Func) {
				f.Code[3].B = 0
			},
			err: bytecode.ErrSequence,
			pc:  2,
		},
		{
			name: "fusion hint before a different instruction",
			breakFunc: func(f *bytecode.Func) {
				f.Code[3].Flags |= bytecode.FlagFuseNext
			},
			err: bytecode.ErrSequence,
			pc:  3,
		},
		{
			name: "increment without its index read",
			breakFunc: func(f *bytecode.Func) {
				f.Code[2] = bytecode.Instr{
					Op: bytecode.OpIncGetIndex,
					A:  1,
					B:  0,
				}
			},
			err: bytecode.ErrSequence,
			pc:  2,
		},
		{
			name: "increment before a read with another key",
			breakFunc: func(f *bytecode.Func) {
				f.Code[2] = bytecode.Instr{
					Op: bytecode.OpIncGetIndex,
					A:  1,
					B:  0,
				}
				f.Code[3] = bytecode.Instr{
					Op: bytecode.OpGetIndex,
					A:  2,
					B:  0,
					C:  0,
				}
			},
			err: bytecode.ErrSequence,
			pc:  2,
		},
		{
			name: "postfix increment whose key is the variable",
			breakFunc: func(f *bytecode.Func) {
				f.Code[2] = bytecode.Instr{
					Op: bytecode.OpPostIncGetIndex,
					A:  1,
					B:  1,
				}
				f.Code[3] = bytecode.Instr{
					Op: bytecode.OpGetIndex,
					A:  2,
					B:  0,
					C:  1,
				}
			},
			err: bytecode.ErrSequence,
			pc:  2,
		},
		{
			name: "shared site",
			breakFunc: func(f *bytecode.Func) {
				f.Code[3].C = 0
			},
			err: bytecode.ErrSite,
			pc:  3,
		},
		{
			name: "negative inline cache count",
			breakFunc: func(f *bytecode.Func) {
				f.Protos[0].NumCaches = -1
			},
			err:    bytecode.ErrIndex,
			pc:     -1,
			nested: true,
		},
		{
			name: "negative global cache count",
			breakFunc: func(f *bytecode.Func) {
				f.NumGlobalCaches = -1
			},
			err: bytecode.ErrIndex,
			pc:  -1,
		},
		{
			name: "shared global cache",
			breakFunc: func(f *bytecode.Func) {
				f.NumGlobalCaches = 1
				f.Code = append(f.Code,
					bytecode.Instr{Op: bytecode.OpGetGlobal, A: 1, B: 0, C: 0},
					bytecode.Instr{Op: bytecode.OpSetGlobal, A: 1, B: 0, C: 0},
				)
			},
			err: bytecode.ErrSite,
			pc:  9,
		},
		{
			name: "handler after the handler around it",
			breakFunc: func(f *bytecode.Func) {
				f.Handlers[0], f.Handlers[1] = f.Handlers[1], f.Handlers[0]
			},
			err: bytecode.ErrHandler,
			pc:  -1,
		},
		{
			name: "positions out of order",
			breakFunc: func(f *bytecode.Func) {
				f.Positions[1].PC = 0
			},
			err: bytecode.ErrPosition,
			pc:  -1,
		},
		{
			name: "nested function",
			breakFunc: func(f *bytecode.Func) {
				f.Protos[0].Code[0].A = 1
			},
			err:    bytecode.ErrValue,
			pc:     0,
			nested: true,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := validFunc()
			tc.breakFunc(f)
			err := f.Validate()
			if !errors.Is(err, tc.err) {
				t.Fatalf("Validate: got %v, want %v", err, tc.err)
			}
			if tc.err == nil {
				return
			}
			var e *bytecode.ValidationError
			if !errors.As(err, &e) {
				t.Fatalf("Validate: got %T, want a *bytecode.ValidationError", err)
			}
			if e.PC != tc.pc {
				t.Errorf("PC: got %d, want %d", e.PC, tc.pc)
			}
			if want := f.Protos[0]; (e.Func == want) != tc.nested {
				t.Errorf("Func: got %p, want the nested function %p: %t", e.Func, want, tc.nested)
			}
			if tc.pc >= 0 {
				if got, want := e.Op, e.Func.Code[tc.pc].Op; got != want {
					t.Errorf("Op: got %v, want %v", got, want)
				}
			}
		})
	}
}

func BenchmarkValidateManyHandlers(b *testing.B) {
	const n = 500
	code := make([]bytecode.Instr, 2*n+1)
	for i := range 2 * n {
		code[i] = bytecode.Instr{Op: bytecode.OpLoadUndef, A: 0}
	}
	code[2*n] = bytecode.Instr{Op: bytecode.OpReturnUndef}
	handlers := make([]bytecode.Handler, n)
	for i := range n {
		handlers[i] = bytecode.Handler{
			Start:  int32(n - 1 - i),
			End:    int32(n + i),
			Target: int32(2 * n),
			Reg:    0,
		}
	}
	f := &bytecode.Func{
		Name:     "manyHandlers",
		File:     "bench.js",
		NumRegs:  1,
		Code:     code,
		Handlers: handlers,
	}
	b.ReportAllocs()
	for b.Loop() {
		if err := f.Validate(); err != nil {
			b.Fatal(err)
		}
	}
}

func TestValidateHandlerNestingEquivalence(t *testing.T) {
	refInvalid := func(hs []bytecode.Handler) bool {
		for i, h := range hs {
			for _, g := range hs[:i] {
				if g.Start < h.End && h.Start < g.End && (g.Start < h.Start || g.End > h.End) {
					return true
				}
			}
		}
		return false
	}
	const codeLen = 12
	code := make([]bytecode.Instr, codeLen+1)
	for i := range codeLen {
		code[i] = bytecode.Instr{Op: bytecode.OpLoadUndef, A: 0}
	}
	code[codeLen] = bytecode.Instr{Op: bytecode.OpReturnUndef}

	// Deterministic tricky cases including empty handlers and identical spans.
	tricky := [][]bytecode.Handler{
		{{Start: 5, End: 5}, {Start: 0, End: 10}},
		{{Start: 0, End: 10}, {Start: 5, End: 5}},
		{{Start: 0, End: 10}, {Start: 0, End: 0}},
		{{Start: 0, End: 10}, {Start: 10, End: 10}},
		{{Start: 5, End: 10}, {Start: 0, End: 12}, {Start: 5, End: 5}},
		{{Start: 5, End: 5}, {Start: 5, End: 10}, {Start: 0, End: 12}},
		{{Start: 2, End: 8}, {Start: 2, End: 8}},
		{{Start: 2, End: 8}, {Start: 4, End: 10}},
		{{Start: 4, End: 10}, {Start: 2, End: 8}},
	}
	check := func(hs []bytecode.Handler) {
		for i := range hs {
			hs[i].Target = codeLen
		}
		f := &bytecode.Func{Name: "f", File: "t.js", NumRegs: 1, Code: code, Handlers: hs}
		err := f.Validate()
		wantErr := refInvalid(hs)
		if (err != nil) != wantErr {
			t.Fatalf("handlers=%v: Validate err=%v, wantErr=%t", hs, err, wantErr)
		}
		if err != nil && !errors.Is(err, bytecode.ErrHandler) {
			t.Fatalf("handlers=%v: got %v, want ErrHandler", hs, err)
		}
	}
	for _, hs := range tricky {
		check(hs)
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		n := rng.IntN(8)
		hs := make([]bytecode.Handler, n)
		for i := range n {
			a := int32(rng.IntN(codeLen + 1))
			b := int32(rng.IntN(codeLen + 1))
			if a > b {
				a, b = b, a
			}
			hs[i] = bytecode.Handler{Start: a, End: b}
		}
		check(hs)
	}
}

func TestMarkFusionsUnrollIncGetIndex(t *testing.T) {
	// Registers: 0=arr, 1=i0, 2=i1, 3=i2, 4=acc, 5=t0, 6=t1, 7=t2.
	makeFunc := func() *bytecode.Func {
		return &bytecode.Func{
			Name:    "unroll",
			File:    "test.js",
			NumRegs: 8,
			Code: []bytecode.Instr{
				{Op: bytecode.OpIncGetIndex, A: 1, B: 1},
				{Op: bytecode.OpGetIndex, A: 5, B: 0, C: 1},
				{Op: bytecode.OpAdd, A: 4, B: 4, C: 5},
				{Op: bytecode.OpIncGetIndex, A: 2, B: 2},
				{Op: bytecode.OpGetIndex, A: 6, B: 0, C: 2},
				{Op: bytecode.OpAdd, A: 4, B: 4, C: 6},
				{Op: bytecode.OpIncGetIndex, A: 3, B: 3},
				{Op: bytecode.OpGetIndex, A: 7, B: 0, C: 3},
				{Op: bytecode.OpAdd, A: 4, B: 4, C: 7},
				{Op: bytecode.OpReturn, A: 4},
			},
		}
	}

	valid := makeFunc()
	valid.MarkFusions(nil)
	if valid.Code[0].Flags&bytecode.FlagUnrollIncGetIndex == 0 {
		t.Fatal("valid 3x sequence: FlagUnrollIncGetIndex not set")
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid 3x sequence: Validate: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(f *bytecode.Func)
	}{
		// Position 1 (n = seq[1]): writes arr (n.B).
		{
			name: "seq[1] writes arr (n.A == n.B)",
			mutate: func(f *bytecode.Func) {
				f.Code[1].A = 0
				f.Code[2].C = 0
			},
		},
		// Position 2 (n2 = seq[2]): writes arr (accReg == n.B).
		{
			name: "seq[2] writes arr (accReg == n.B)",
			mutate: func(f *bytecode.Func) {
				f.Code[2].A = 0
				f.Code[2].B = 0
				f.Code[5].A = 0
				f.Code[5].B = 0
				f.Code[8].B = 0
			},
		},
		// Position 3 (m1 = seq[3]): writes arr, accReg, or m2.B.
		{
			name: "seq[3] writes arr (m1.B == n.B)",
			mutate: func(f *bytecode.Func) {
				f.Code[3] = bytecode.Instr{Op: bytecode.OpIncGetIndex, A: 0, B: 0}
				f.Code[4].C = 0
			},
		},
		{
			name: "seq[3] writes acc (m1.B == accReg)",
			mutate: func(f *bytecode.Func) {
				f.Code[3] = bytecode.Instr{Op: bytecode.OpIncGetIndex, A: 4, B: 4}
				f.Code[4].C = 4
			},
		},
		{
			name: "seq[3] writes m2.B (m1.B == m2.B)",
			mutate: func(f *bytecode.Func) {
				f.Code[3] = bytecode.Instr{Op: bytecode.OpIncGetIndex, A: 3, B: 3}
				f.Code[4].C = 3
			},
		},
		// Position 4 (mn1 = seq[4]): writes arr, accReg, m1.B, or m2.B.
		{
			name: "seq[4] writes arr (mn1.A == n.B)",
			mutate: func(f *bytecode.Func) {
				f.Code[4].A = 0
				f.Code[5].C = 0
			},
		},
		{
			name: "seq[4] writes acc (mn1.A == accReg)",
			mutate: func(f *bytecode.Func) {
				f.Code[4].A = 4
				f.Code[5].C = 4
			},
		},
		{
			name: "seq[4] writes m1.B (mn1.A == m1.B)",
			mutate: func(f *bytecode.Func) {
				f.Code[4].A = 2
				f.Code[5].C = 2
			},
		},
		{
			name: "seq[4] writes m2.B (mn1.A == m2.B)",
			mutate: func(f *bytecode.Func) {
				f.Code[4].A = 3
				f.Code[5].C = 3
			},
		},
		// Position 5 (ma1 = seq[5]): writes m1.B or m2.B (via accReg).
		{
			name: "seq[5] writes m1.B (accReg == m1.B)",
			mutate: func(f *bytecode.Func) {
				f.Code[2].A = 2
				f.Code[2].B = 2
				f.Code[5].A = 2
				f.Code[5].B = 2
				f.Code[8].B = 2
			},
		},
		{
			name: "seq[5] writes m2.B (accReg == m2.B)",
			mutate: func(f *bytecode.Func) {
				f.Code[2].A = 3
				f.Code[2].B = 3
				f.Code[5].A = 3
				f.Code[5].B = 3
				f.Code[8].B = 3
			},
		},
		// Position 6 (m2 = seq[6]): writes arr or accReg.
		{
			name: "seq[6] writes arr (m2.B == n.B)",
			mutate: func(f *bytecode.Func) {
				f.Code[6] = bytecode.Instr{Op: bytecode.OpIncGetIndex, A: 0, B: 0}
				f.Code[7].C = 0
			},
		},
		{
			name: "seq[6] writes acc (m2.B == accReg)",
			mutate: func(f *bytecode.Func) {
				f.Code[6] = bytecode.Instr{Op: bytecode.OpIncGetIndex, A: 4, B: 4}
				f.Code[7].C = 4
			},
		},
		// Position 7 (mn2 = seq[7]): writes accReg, m1.B, or m2.B.
		{
			name: "seq[7] writes acc (mn2.A == accReg)",
			mutate: func(f *bytecode.Func) {
				f.Code[7].A = 4
				f.Code[8].C = 4
			},
		},
		{
			name: "seq[7] writes m1.B (mn2.A == m1.B)",
			mutate: func(f *bytecode.Func) {
				f.Code[7].A = 2
				f.Code[8].C = 2
			},
		},
		{
			name: "seq[7] writes m2.B (mn2.A == m2.B)",
			mutate: func(f *bytecode.Func) {
				f.Code[7].A = 3
				f.Code[8].C = 3
			},
		},
		// Position 8 (ma2 = seq[8]): writes m1.B or m2.B.
		{
			name: "seq[8] writes m1.B (ma2.A == m1.B)",
			mutate: func(f *bytecode.Func) {
				f.Code[8].A = 2
			},
		},
		{
			name: "seq[8] writes m2.B (ma2.A == m2.B)",
			mutate: func(f *bytecode.Func) {
				f.Code[8].A = 3
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := makeFunc()
			tc.mutate(f)
			f.MarkFusions(nil)
			if f.Code[0].Flags&bytecode.FlagUnrollIncGetIndex != 0 {
				t.Fatalf("MarkFusions set FlagUnrollIncGetIndex despite %s", tc.name)
			}
			if err := f.Validate(); err != nil {
				t.Fatalf("Validate after MarkFusions: %v", err)
			}
			f.Code[0].Flags |= bytecode.FlagUnrollIncGetIndex
			if err := f.Validate(); !errors.Is(err, bytecode.ErrSequence) {
				t.Fatalf("forced FlagUnrollIncGetIndex: got %v, want ErrSequence", err)
			}
		})
	}

	// Non-hazards after the last read of arr are still permitted.
	for _, tc := range []struct {
		name   string
		mutate func(f *bytecode.Func)
	}{
		{
			name: "seq[7] writes arr after last OpGetIndex read (mn2.A == n.B)",
			mutate: func(f *bytecode.Func) {
				f.Code[7].A = 0
				f.Code[8].C = 0
			},
		},
		{
			name: "seq[8] writes arr (ma2.A == n.B)",
			mutate: func(f *bytecode.Func) {
				f.Code[8].A = 0
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := makeFunc()
			tc.mutate(f)
			f.MarkFusions(nil)
			if f.Code[0].Flags&bytecode.FlagUnrollIncGetIndex == 0 {
				t.Fatalf("MarkFusions cleared FlagUnrollIncGetIndex on %s", tc.name)
			}
			if err := f.Validate(); err != nil {
				t.Fatalf("Validate: %v", err)
			}
		})
	}
}

func TestMarkFusionsNewObjectCopyProps(t *testing.T) {
	makeFunc := func(copyA, copyB int32) *bytecode.Func {
		return &bytecode.Func{
			Name:    "clone",
			File:    "test.js",
			NumRegs: 3,
			Code: []bytecode.Instr{
				{Op: bytecode.OpNewObject, A: 1, B: 0, C: 0},
				{Op: bytecode.OpCopyProps, A: copyA, B: copyB},
				{Op: bytecode.OpReturn, A: 1},
			},
		}
	}

	valid := makeFunc(1, 0)
	valid.MarkFusions(nil)
	if !valid.Code[0].FuseNext() {
		t.Fatal("valid OpNewObject+OpCopyProps: FuseNext not set")
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid OpNewObject+OpCopyProps: Validate: %v", err)
	}

	for _, tc := range []struct {
		name         string
		copyA, copyB int32
	}{
		{name: "aliased src (second.B == first.A)", copyA: 1, copyB: 1},
		{name: "distinct dst (second.A != first.A)", copyA: 2, copyB: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := makeFunc(tc.copyA, tc.copyB)
			f.MarkFusions(nil)
			if f.Code[0].FuseNext() {
				t.Fatalf("MarkFusions set FuseNext despite %s", tc.name)
			}
			if err := f.Validate(); err != nil {
				t.Fatalf("Validate after MarkFusions: %v", err)
			}
			f.Code[0].Flags |= bytecode.FlagFuseNext
			if err := f.Validate(); !errors.Is(err, bytecode.ErrSequence) {
				t.Fatalf("forced FuseNext: got %v, want ErrSequence", err)
			}
		})
	}
}

func TestMarkFusionsCompoundHazards(t *testing.T) {
	t.Run("OpGetIndex compound", func(t *testing.T) {
		// Registers: 0=arr, 1=idx, 2=rhs, 3=tmp, 4=sum.
		makeFunc := func() *bytecode.Func {
			return &bytecode.Func{
				Name:    "getIndexCompound",
				File:    "test.js",
				NumRegs: 5,
				Code: []bytecode.Instr{
					{Op: bytecode.OpGetIndex, A: 3, B: 0, C: 1},
					{Op: bytecode.OpAdd, A: 4, B: 3, C: 2},
					{Op: bytecode.OpSetIndex, A: 0, B: 1, C: 4},
					{Op: bytecode.OpReturn, A: 4},
				},
			}
		}
		valid := makeFunc()
		valid.MarkFusions(nil)
		if !valid.Code[0].FuseCompound() {
			t.Fatal("valid OpGetIndex compound: FuseCompound not set")
		}
		if err := valid.Validate(); err != nil {
			t.Fatalf("Validate: %v", err)
		}
		for _, tc := range []struct {
			name   string
			mutate func(f *bytecode.Func)
		}{
			{
				name: "seq[0] writes receiver (first.A == first.B)",
				mutate: func(f *bytecode.Func) {
					f.Code[0].A = 0
					f.Code[1].B = 0
				},
			},
			{
				name: "seq[0] writes index (first.A == first.C)",
				mutate: func(f *bytecode.Func) {
					f.Code[0].A = 1
					f.Code[1].B = 1
				},
			},
			{
				name: "seq[1] writes receiver (second.A == first.B)",
				mutate: func(f *bytecode.Func) {
					f.Code[1].A = 0
					f.Code[2].C = 0
				},
			},
			{
				name: "seq[1] writes index (second.A == first.C)",
				mutate: func(f *bytecode.Func) {
					f.Code[1].A = 1
					f.Code[2].C = 1
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				f := makeFunc()
				tc.mutate(f)
				f.MarkFusions(nil)
				if f.Code[0].FuseCompound() {
					t.Fatalf("MarkFusions set FuseCompound despite %s", tc.name)
				}
				f.Code[0].Flags |= bytecode.FlagFuseCompound
				if err := f.Validate(); !errors.Is(err, bytecode.ErrSequence) {
					t.Fatalf("forced FuseCompound: got %v, want ErrSequence", err)
				}
			})
		}
	})

	t.Run("OpGetIndexInt compound", func(t *testing.T) {
		makeFunc := func() *bytecode.Func {
			return &bytecode.Func{
				Name:    "getIndexIntCompound",
				File:    "test.js",
				NumRegs: 4,
				Code: []bytecode.Instr{
					{Op: bytecode.OpGetIndexInt, A: 2, B: 0, C: 1},
					{Op: bytecode.OpInc, A: 3, B: 2},
					{Op: bytecode.OpSetIndexInt, A: 0, B: 1, C: 3},
					{Op: bytecode.OpReturn, A: 3},
				},
			}
		}
		valid := makeFunc()
		valid.MarkFusions(nil)
		if !valid.Code[0].FuseCompound() {
			t.Fatal("valid OpGetIndexInt compound: FuseCompound not set")
		}
		for _, tc := range []struct {
			name   string
			mutate func(f *bytecode.Func)
		}{
			{
				name: "seq[0] writes receiver (first.A == first.B)",
				mutate: func(f *bytecode.Func) {
					f.Code[0].A = 0
					f.Code[1].B = 0
				},
			},
			{
				name: "seq[1] writes receiver (second.A == first.B)",
				mutate: func(f *bytecode.Func) {
					f.Code[1].A = 0
					f.Code[2].C = 0
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				f := makeFunc()
				tc.mutate(f)
				f.MarkFusions(nil)
				if f.Code[0].FuseCompound() {
					t.Fatalf("MarkFusions set FuseCompound despite %s", tc.name)
				}
				f.Code[0].Flags |= bytecode.FlagFuseCompound
				if err := f.Validate(); !errors.Is(err, bytecode.ErrSequence) {
					t.Fatalf("forced FuseCompound: got %v, want ErrSequence", err)
				}
			})
		}
	})

	t.Run("OpGetPropAdd", func(t *testing.T) {
		makeFunc := func(getA, addA int32) *bytecode.Func {
			return &bytecode.Func{
				Name:      "getPropAdd",
				File:      "test.js",
				NumRegs:   4,
				Keys:      []wtf8.String{"x", "x"},
				NumCaches: 2,
				Code: []bytecode.Instr{
					{Op: bytecode.OpGetPropAdd, A: getA, B: 0, C: 0},
					{Op: bytecode.OpInc, A: addA, B: getA},
					{Op: bytecode.OpSetProp, A: 0, B: 1, C: addA},
					{Op: bytecode.OpReturn, A: addA},
				},
			}
		}
		if err := makeFunc(1, 2).Validate(); err != nil {
			t.Fatalf("valid OpGetPropAdd: %v", err)
		}
		if err := makeFunc(0, 2).Validate(); !errors.Is(err, bytecode.ErrSequence) {
			t.Fatalf("seq[0] writes receiver: got %v, want ErrSequence", err)
		}
		if err := makeFunc(1, 0).Validate(); !errors.Is(err, bytecode.ErrSequence) {
			t.Fatalf("seq[1] writes receiver: got %v, want ErrSequence", err)
		}
	})

	t.Run("FlagDiscardPostInc", func(t *testing.T) {
		validPostIncGet := &bytecode.Func{
			Name:    "postIncGet",
			File:    "test.js",
			NumRegs: 4,
			Code: []bytecode.Instr{
				{Op: bytecode.OpPostIncGetIndex, Flags: bytecode.FlagDiscard, A: 2, B: 1},
				{Op: bytecode.OpGetIndex, A: 3, B: 0, C: 2},
				{Op: bytecode.OpReturn, A: 3},
			},
		}
		if err := validPostIncGet.Validate(); err != nil {
			t.Fatalf("valid OpPostIncGetIndex with FlagDiscard: %v", err)
		}

		validCompound := &bytecode.Func{
			Name:    "postIncCompound",
			File:    "test.js",
			NumRegs: 5,
			Code: []bytecode.Instr{
				{Op: bytecode.OpPostInc, Flags: bytecode.FlagDiscard, A: 2, B: 1},
				{Op: bytecode.OpBitAndK, A: 3, B: 4, C: 0xff},
				{Op: bytecode.OpSetIndex, A: 0, B: 2, C: 3},
				{Op: bytecode.OpReturn, A: 3},
			},
		}
		validCompound.MarkFusions(nil)
		if !validCompound.Code[0].FuseCompound() {
			t.Fatal("MarkFusions did not set FuseCompound on OpPostInc")
		}
		if err := validCompound.Validate(); err != nil {
			t.Fatalf("valid compound OpPostInc with FlagDiscard: %v", err)
		}

		invalidNonCompound := &bytecode.Func{
			Name:    "postIncNonCompound",
			File:    "test.js",
			NumRegs: 3,
			Code: []bytecode.Instr{
				{Op: bytecode.OpPostInc, Flags: bytecode.FlagDiscard, A: 2, B: 1},
				{Op: bytecode.OpReturn, A: 2},
			},
		}
		if err := invalidNonCompound.Validate(); !errors.Is(err, bytecode.ErrValue) {
			t.Fatalf("non-compound OpPostInc with FlagDiscard: got %v, want ErrValue", err)
		}
	})

	t.Run("FlagDiscardGetIndexAndShifts", func(t *testing.T) {
		validGetIndex := &bytecode.Func{
			Name:    "getIndexDiscard",
			File:    "test.js",
			NumRegs: 4,
			Code: []bytecode.Instr{
				{Op: bytecode.OpGetIndex, Flags: bytecode.FlagDiscard, A: 3, B: 0, C: 1},
				{Op: bytecode.OpAdd, A: 2, B: 2, C: 3},
				{Op: bytecode.OpReturn, A: 2},
			},
		}
		if err := validGetIndex.Validate(); err != nil {
			t.Fatalf("valid OpGetIndex with FlagDiscard: %v", err)
		}

		validShrAdd := &bytecode.Func{
			Name:    "shrAdd",
			File:    "test.js",
			NumRegs: 4,
			Code: []bytecode.Instr{
				{Op: bytecode.OpShrK, A: 2, B: 0, C: 28},
				{Op: bytecode.OpShrK, Flags: bytecode.FlagDiscard, A: 3, B: 1, C: 14},
				{Op: bytecode.OpAdd, A: 2, B: 2, C: 3},
				{Op: bytecode.OpReturn, A: 2},
			},
		}
		validShrAdd.MarkFusions(nil)
		if !validShrAdd.Code[0].FuseCompound() {
			t.Fatal("MarkFusions did not set FuseCompound on OpShrK+OpShrK+OpAdd")
		}
		if err := validShrAdd.Validate(); err != nil {
			t.Fatalf("valid OpShrK+OpShrK+OpAdd: %v", err)
		}

		invalidShr := &bytecode.Func{
			Name:    "shrDiscardBad",
			File:    "test.js",
			NumRegs: 3,
			Code: []bytecode.Instr{
				{Op: bytecode.OpShrK, Flags: bytecode.FlagDiscard, A: 2, B: 0, C: 14},
				{Op: bytecode.OpReturn, A: 2},
			},
		}
		if err := invalidShr.Validate(); !errors.Is(err, bytecode.ErrValue) {
			t.Fatalf("invalid OpShrK with FlagDiscard: got %v, want ErrValue", err)
		}
	})

	t.Run("UnknownInstrFlags", func(t *testing.T) {
		f := &bytecode.Func{
			Name:    "unknownFlags",
			File:    "test.js",
			NumRegs: 1,
			Code: []bytecode.Instr{
				{
					Op:    bytecode.OpLoadUndef,
					Flags: bytecode.InstrFlags(1 << 3),
					A:     0,
				},
				{
					Op: bytecode.OpReturn,
					A:  0,
				},
			},
		}
		if err := f.Validate(); !errors.Is(err, bytecode.ErrValue) {
			t.Errorf("unknown instruction flag bits: got %v, want ErrValue", err)
		}
	})

	t.Run("ExtraWordFlags", func(t *testing.T) {
		f := &bytecode.Func{
			Name:    "extraFlags",
			File:    "test.js",
			NumRegs: 3,
			Keys:    []wtf8.String{"k"},
			ObjectLits: [][]int32{
				{0},
			},
			Code: []bytecode.Instr{
				{
					Op: bytecode.OpNewObjectLit,
					A:  0,
					B:  0,
					C:  1,
				},
				{
					Op:    bytecode.OpExtra,
					Flags: bytecode.FlagAccumulate,
					A:     1,
				},
				{
					Op: bytecode.OpReturn,
					A:  0,
				},
			},
		}
		if err := f.Validate(); !errors.Is(err, bytecode.ErrValue) {
			t.Errorf("non-zero OpExtra flags: got %v, want ErrValue", err)
		}
	})
}

func TestValidateRegisterRangeOverflow(t *testing.T) {
	f := &bytecode.Func{
		Name:    "concatOverflow",
		File:    "test.js",
		NumRegs: 8,
		Code: []bytecode.Instr{
			{
				Op: bytecode.OpConcat,
				A:  0,
				B:  3,
				C:  math.MaxInt32 - 1,
			},
			{
				Op: bytecode.OpReturn,
				A:  0,
			},
		},
	}
	if err := f.Validate(); !errors.Is(err, bytecode.ErrRegister) {
		t.Errorf("Validate() = %v, want ErrRegister", err)
	}
}

func TestValidateClearFromShadowedAndShortcuts(t *testing.T) {
	t.Run("ClearFromBelowNumParams", func(t *testing.T) {
		f := validFunc()
		f.NumParams = 1
		f.NumClear = 2
		f.ClearFrom = 0
		if err := f.Validate(); !errors.Is(err, bytecode.ErrRegister) {
			t.Errorf("Validate() = %v, want ErrRegister", err)
		}
	})
	t.Run("ClearFromAboveNumRegs", func(t *testing.T) {
		f := validFunc()
		f.NumParams = 0
		f.ClearFrom = f.NumRegs + 1
		if err := f.Validate(); !errors.Is(err, bytecode.ErrRegister) {
			t.Errorf("Validate() = %v, want ErrRegister", err)
		}
	})
	t.Run("ClearFromPrefixNotEntryLoad", func(t *testing.T) {
		f := validFunc()
		f.NumParams = 0
		f.NumClear = 2
		f.ClearFrom = 1
		if err := f.Validate(); !errors.Is(err, bytecode.ErrSequence) {
			t.Errorf("Validate() = %v, want ErrSequence", err)
		}
	})
	t.Run("ShadowedParamsMismatch", func(t *testing.T) {
		f := validFunc()
		f.NumParams = 2
		f.ClearFrom = 2
		f.NumClear = 2
		f.ShadowedParams = []bool{true}
		if err := f.Validate(); !errors.Is(err, bytecode.ErrRegister) {
			t.Errorf("Validate() = %v, want ErrRegister", err)
		}
	})
	t.Run("ShortcutsOutOfBounds", func(t *testing.T) {
		cases := []struct {
			name string
			sc   *bytecode.FuncShortcuts
			want error
		}{
			{
				name: "ReturnedPropertySite",
				sc: &bytecode.FuncShortcuts{
					ReturnedPropertySite: 99,
				},
				want: bytecode.ErrIndex,
			},
			{
				name: "LeafReturnParam",
				sc: &bytecode.FuncShortcuts{
					ReturnedPropertySite: -1,
					Leaf: &bytecode.LeafDesc{
						Kind:  bytecode.LeafReturnParam,
						Index: 5,
					},
				},
				want: bytecode.ErrRegister,
			},
			{
				name: "SimpleCtorKey",
				sc: &bytecode.FuncShortcuts{
					ReturnedPropertySite: -1,
					SimpleCtor: []bytecode.CtorFieldSpec{
						{
							Key:  99,
							Kind: bytecode.CtorFieldConst,
						},
					},
				},
				want: bytecode.ErrIndex,
			},
			{
				name: "ForwardCtorSite",
				sc: &bytecode.FuncShortcuts{
					ReturnedPropertySite: -1,
					ForwardCtor: &bytecode.ForwardCtorSpec{
						MethodKey: 99,
						ApplyKey:  0,
					},
				},
				want: bytecode.ErrIndex,
			},
			{
				name: "SimpleNewWrapperGlobal",
				sc: &bytecode.FuncShortcuts{
					ReturnedPropertySite: -1,
					SimpleNewWrapper: &bytecode.SimpleNewWrapperSpec{
						Global: 0,
						Site:   0,
					},
				},
				want: bytecode.ErrIndex,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				f := validFunc()
				f.Shortcuts = tc.sc
				if err := f.Validate(); !errors.Is(err, tc.want) {
					t.Errorf("Validate() = %v, want %v", err, tc.want)
				}
			})
		}
	})
}
