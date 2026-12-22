// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package bytecode_test

import (
	"math"
	"slices"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/poll"
)

func TestMayWrite(t *testing.T) {
	const numRegs = 6
	for _, tc := range []struct {
		name string
		in   bytecode.Instr
		want []int
	}{
		{
			name: "one register",
			in: bytecode.Instr{
				Op: bytecode.OpMove,
				A:  1,
				B:  2,
			},
			want: []int{1},
		},
		{
			name: "through the last register",
			in: bytecode.Instr{
				Op: bytecode.OpCall,
				A:  0,
				B:  2,
			},
			want: []int{0, 4, 5},
		},
		{
			name: "no register",
			in: bytecode.Instr{
				Op: bytecode.OpReturn,
				A:  1,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []int
			for r := range numRegs {
				if bytecode.MayWrite([]bytecode.Instr{tc.in}, 0, r) {
					got = append(got, r)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestHandlerCovers(t *testing.T) {
	h := bytecode.Handler{
		Start: 1,
		End:   3,
	}
	for pc, want := range []bool{false, true, true, false} {
		if got := h.Covers(pc); got != want {
			t.Errorf("pc %d: got %t, want %t", pc, got, want)
		}
	}
}

func TestCanContinueAt(t *testing.T) {
	code := []bytecode.Instr{
		{Op: bytecode.OpGetPropChain, A: 1, B: 0, C: 0},
		{Op: bytecode.OpGetProp, A: 2, B: 1, C: 1},
		{Op: bytecode.OpReturn, A: 2},
		{Op: bytecode.OpIncGetIndex, A: 1, B: 1},
	}
	for _, tc := range []struct {
		name string
		pc   int
		to   int
		want bool
	}{
		{
			name: "next",
			pc:   0,
			to:   1,
			want: true,
		},
		{
			name: "skip",
			pc:   0,
			to:   2,
			want: true,
		},
		{
			name: "beyond the skip",
			pc:   0,
			to:   3,
			want: false,
		},
		{
			name: "no skip after FlowNext",
			pc:   1,
			to:   3,
			want: false,
		},
		{
			name: "skip past the end",
			pc:   3,
			to:   5,
			want: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := bytecode.CanContinueAt(code, tc.pc, tc.to); got != tc.want {
				t.Errorf("CanContinueAt(code, %d, %d) = %t, want %t", tc.pc, tc.to, got, tc.want)
			}
		})
	}
}

func TestMayReadWriteRange(t *testing.T) {
	code := []bytecode.Instr{
		{Op: bytecode.OpMove, A: 1, B: 0},
		{Op: bytecode.OpInstanceof, A: 2, B: 1, C: 0},
		{Op: bytecode.OpExtra, A: 0},
		{Op: bytecode.OpAdd, A: 3, B: 1, C: 2},
	}
	if !bytecode.MayWriteRange(code, 0, len(code), 1) || !bytecode.MayWriteRange(code, 0, len(code), 2) || !bytecode.MayWriteRange(code, 0, len(code), 3) {
		t.Error("MayWriteRange missed a written register across OpExtra")
	}
	if bytecode.MayWriteRange(code, 0, len(code), 0) {
		t.Error("MayWriteRange reported read-only register 0 as written")
	}
	if bytecode.MayWriteRange(code, 1, 3, 1) {
		t.Error("MayWriteRange reported register 1 as written in [1:3)")
	}
	if !bytecode.MayReadRange(code, 1, len(code), 2) {
		t.Error("MayReadRange missed register 2 read after OpExtra")
	}
	if bytecode.MayReadRange(code, 0, 3, 3) {
		t.Error("MayReadRange reported register 3 as read in [0:3)")
	}
}

func TestTrimClear(t *testing.T) {
	t.Run("AssignedBeforeRead", func(t *testing.T) {
		f := &bytecode.Func{
			NumParams: 1,
			NumClear:  3,
			NumRegs:   4,
			Code: []bytecode.Instr{
				{Op: bytecode.OpLoadInt, A: 1, B: 10},
				{Op: bytecode.OpAdd, A: 2, B: 0, C: 1},
				{Op: bytecode.OpReturn, A: 2},
			},
		}
		if got := bytecode.TrimClear(nil, f, 1); got != 1 {
			t.Fatalf("TrimClear = %d, want 1", got)
		}
	})

	t.Run("ReadBeforeWriteKept", func(t *testing.T) {
		f := &bytecode.Func{
			NumParams: 1,
			NumClear:  3,
			NumRegs:   4,
			Code: []bytecode.Instr{
				{Op: bytecode.OpAdd, A: 1, B: 0, C: 2},
				{Op: bytecode.OpReturn, A: 1},
			},
		}
		if got := bytecode.TrimClear(nil, f, 1); got != 3 {
			t.Fatalf("TrimClear = %d, want 3", got)
		}
	})

	t.Run("ReadAtSkipTargetKept", func(t *testing.T) {
		f := &bytecode.Func{
			NumParams: 1,
			NumClear:  3,
			NumRegs:   4,
			Code: []bytecode.Instr{
				{Op: bytecode.OpGetPropChain, A: 1, B: 0, C: 0},
				{Op: bytecode.OpReturn, A: 1},
				{Op: bytecode.OpReturn, A: 2},
			},
		}
		if got := bytecode.TrimClear(nil, f, 1); got != 3 {
			t.Errorf("TrimClear = %d, want 3", got)
		}
	})

	t.Run("WrittenBySkippedInstructionTrimmed", func(t *testing.T) {
		f := &bytecode.Func{
			NumParams: 1,
			NumClear:  3,
			NumRegs:   4,
			Code: []bytecode.Instr{
				{Op: bytecode.OpGetPropChain, A: 1, B: 0, C: 0},
				{Op: bytecode.OpGetProp, A: 2, B: 1, C: 1},
				{Op: bytecode.OpReturn, A: 2},
			},
		}
		if got := bytecode.TrimClear(nil, f, 1); got != 1 {
			t.Errorf("TrimClear = %d, want 1", got)
		}
	})

	t.Run("StringCheckedByToStringKept", func(t *testing.T) {
		f := &bytecode.Func{
			NumParams: 1,
			NumClear:  3,
			NumRegs:   4,
			Code: []bytecode.Instr{
				{Op: bytecode.OpToString, A: 2, B: 0, C: 1},
				{Op: bytecode.OpReturn, A: 2},
			},
		}
		if got := bytecode.TrimClear(nil, f, 1); got != 2 {
			t.Errorf("TrimClear = %d, want 2", got)
		}
	})

	t.Run("CapturedByClosureKept", func(t *testing.T) {
		f := &bytecode.Func{
			NumParams: 1,
			NumClear:  2,
			NumRegs:   3,
			Protos: []*bytecode.Func{
				{Upvals: []bytecode.UpvalDesc{{Local: true, Index: 1}}},
			},
			Code: []bytecode.Instr{
				{Op: bytecode.OpLoadInt, A: 1, B: 1},
				{Op: bytecode.OpReturn, A: 1},
			},
		}
		if got := bytecode.TrimClear(nil, f, 1); got != 2 {
			t.Fatalf("TrimClear = %d, want 2", got)
		}
	})

	t.Run("ReadInHandlerKept", func(t *testing.T) {
		f := &bytecode.Func{
			NumParams: 1,
			NumClear:  2,
			NumRegs:   3,
			Handlers: []bytecode.Handler{
				{Start: 0, End: 2, Target: 2, Reg: 2},
			},
			Code: []bytecode.Instr{
				{Op: bytecode.OpCallUndef, A: 1, B: 0, C: 0},
				{Op: bytecode.OpReturn, A: 1},
				{Op: bytecode.OpReturn, A: 1},
			},
		}
		if got := bytecode.TrimClear(nil, f, 1); got != 2 {
			t.Fatalf("TrimClear = %d, want 2", got)
		}
	})

	t.Run("EvalScopeConservative", func(t *testing.T) {
		f := &bytecode.Func{
			NumParams: 1,
			NumClear:  2,
			NumRegs:   3,
			Code: []bytecode.Instr{
				{Op: bytecode.OpEvalScope, A: 0},
				{Op: bytecode.OpLoadInt, A: 1, B: 1},
				{Op: bytecode.OpReturn, A: 1},
			},
		}
		if got := bytecode.TrimClear(nil, f, 1); got != 2 {
			t.Fatalf("TrimClear = %d, want 2", got)
		}
	})

	t.Run("NestedHandlers", func(t *testing.T) {
		// Inner handler covers [1, 3) and reads reg 2; outer covers [0, 4) and reads reg 1.
		// pc 0 assigns reg 2, so reg 2 is overwritten before entering the inner handler,
		// while reg 1 is live at pc 0 via the outer handler.
		f := &bytecode.Func{
			NumParams: 1,
			NumClear:  3,
			NumRegs:   4,
			Handlers: []bytecode.Handler{
				{Start: 1, End: 3, Target: 4, Reg: 3},
				{Start: 0, End: 4, Target: 5, Reg: 3},
			},
			Code: []bytecode.Instr{
				{Op: bytecode.OpLoadInt, A: 2, B: 1},
				{Op: bytecode.OpCallUndef, A: 1, B: 0, C: 0},
				{Op: bytecode.OpReturn, A: 1},
				{Op: bytecode.OpReturn, A: 1},
				{Op: bytecode.OpReturn, A: 2},
				{Op: bytecode.OpReturn, A: 1},
			},
		}
		if got := bytecode.TrimClear(nil, f, 1); got != 2 {
			t.Errorf("TrimClear = %d, want 2", got)
		}
	})

	t.Run("PollStops", func(t *testing.T) {
		const n = 3000
		code := make([]bytecode.Instr, n+1)
		handlers := make([]bytecode.Handler, n)
		for i := range n {
			code[i] = bytecode.Instr{Op: bytecode.OpLoadInt, A: 1, B: int32(i)}
			handlers[i] = bytecode.Handler{Start: int32(i), End: int32(i + 1), Target: n, Reg: 2}
		}
		code[n] = bytecode.Instr{Op: bytecode.OpReturn, A: 1}
		f := &bytecode.Func{
			NumParams: 1,
			NumClear:  2,
			NumRegs:   3,
			Code:      code,
			Handlers:  handlers,
		}
		type stop struct{}
		var polls int
		var stopped bool
		func() {
			defer func() {
				if r := recover(); r == (stop{}) {
					stopped = true
				} else if r != nil {
					panic(r)
				}
			}()
			bytecode.TrimClear(poll.Func(func() {
				polls++
				panic(stop{})
			}), f, 1)
		}()
		if !stopped || polls == 0 {
			t.Errorf("stopped=%v polls=%d, want stopped=true and polls>0", stopped, polls)
		}
	})
}

func TestMarkFusionsClearsStalePostIncDiscard(t *testing.T) {
	f := &bytecode.Func{
		NumRegs: 5,
		Code: []bytecode.Instr{
			{
				Op:    bytecode.OpPostInc,
				A:     2,
				B:     1,
				Flags: bytecode.FlagDiscard,
			},
			{
				Op: bytecode.OpBitAndK,
				A:  3,
				B:  4,
				C:  0,
			},
			{
				Op: bytecode.OpSeal,
				A:  3,
			},
			{
				Op: bytecode.OpSetIndex,
				A:  0,
				B:  2,
				C:  3,
			},
			{
				Op: bytecode.OpReturn,
				A:  0,
			},
		},
	}
	f.MarkFusions(nil)
	if f.Code[0].FuseCompound() {
		t.Errorf("Code[0].FuseCompound = true, want false")
	}
	if f.Code[0].Flags&bytecode.FlagDiscard != 0 {
		t.Errorf("Code[0].Flags still has FlagDiscard after MarkFusions")
	}
	if err := f.Validate(); err != nil {
		t.Errorf("Validate() = %v, want nil", err)
	}
}

func TestFlowRegisterRangeOverflow(t *testing.T) {
	code := []bytecode.Instr{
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
	}
	for _, r := range []int{3, 4, 7} {
		if !bytecode.MayRead(code, 0, r) {
			t.Errorf("MayRead(OpConcat{B:3, C:MaxInt32-1}, %d) = false, want true", r)
		}
	}
	if bytecode.MayRead(code, 0, 2) {
		t.Error("MayRead(OpConcat{B:3, C:MaxInt32-1}, 2) = true, want false")
	}

	f := &bytecode.Func{
		NumParams: 1,
		NumClear:  5,
		NumRegs:   6,
		Code:      code,
	}
	if got := bytecode.TrimClear(nil, f, 1); got < 5 {
		t.Errorf("TrimClear = %d, want >= 5", got)
	}
}

func TestMarkFusionsStripsInvalidFlagsAndValidates(t *testing.T) {
	tests := []struct {
		name      string
		numRegs   int
		code      []bytecode.Instr
		wantFlags bytecode.InstrFlags
	}{
		{
			name:    "OpCall_discard_mismatch",
			numRegs: 4,
			code: []bytecode.Instr{
				{Op: bytecode.OpCall, A: 0, B: 1, C: 0, Flags: bytecode.FlagDiscard},
				{Op: bytecode.OpReturn, A: 0},
			},
		},
		{
			name:    "OpCallUndef_discard_mismatch",
			numRegs: 4,
			code: []bytecode.Instr{
				{Op: bytecode.OpCallUndef, A: 0, B: 1, C: 0, Flags: bytecode.FlagDiscard},
				{Op: bytecode.OpReturn, A: 0},
			},
		},
		{
			name:    "OpCallCall_discard_mismatch",
			numRegs: 4,
			code: []bytecode.Instr{
				{Op: bytecode.OpCallCall, A: 0, B: 1, C: 0, Flags: bytecode.FlagDiscard},
				{Op: bytecode.OpReturn, A: 0},
			},
		},
		{
			name:    "OpGetIndex_discard_no_consumer",
			numRegs: 4,
			code: []bytecode.Instr{
				{Op: bytecode.OpGetIndex, A: 2, B: 0, C: 1, Flags: bytecode.FlagDiscard},
				{Op: bytecode.OpReturn, A: 2},
			},
		},
		{
			name:    "OpShrK_discard_no_add",
			numRegs: 4,
			code: []bytecode.Instr{
				{Op: bytecode.OpShrK, A: 2, B: 0, C: 1, Flags: bytecode.FlagDiscard},
				{Op: bytecode.OpReturn, A: 2},
			},
		},
		{
			name:    "OpShlK_discard_both_same_operand",
			numRegs: 4,
			code: []bytecode.Instr{
				{Op: bytecode.OpShlK, A: 2, B: 0, C: 1, Flags: bytecode.FlagDiscard},
				{Op: bytecode.OpAdd, A: 3, B: 2, C: 2},
				{Op: bytecode.OpReturn, A: 3},
			},
		},
		{
			name:    "OpMove_discard_unsupported",
			numRegs: 3,
			code: []bytecode.Instr{
				{Op: bytecode.OpMove, A: 1, B: 0, Flags: bytecode.FlagDiscard},
				{Op: bytecode.OpReturn, A: 1},
			},
		},
		{
			name:    "OpAdd_accumulate_mismatch",
			numRegs: 4,
			code: []bytecode.Instr{
				{Op: bytecode.OpAdd, A: 2, B: 0, C: 1, Flags: bytecode.FlagAccumulate},
				{Op: bytecode.OpReturn, A: 2},
			},
		},
		{
			name:    "OpSub_accumulate_unsupported",
			numRegs: 4,
			code: []bytecode.Instr{
				{Op: bytecode.OpSub, A: 0, B: 0, C: 1, Flags: bytecode.FlagAccumulate},
				{Op: bytecode.OpReturn, A: 0},
			},
		},
		{
			name:    "OpPostIncGetIndex_discard_kept_when_valid",
			numRegs: 4,
			code: []bytecode.Instr{
				{Op: bytecode.OpPostIncGetIndex, A: 2, B: 1, Flags: bytecode.FlagDiscard},
				{Op: bytecode.OpGetIndex, A: 3, B: 0, C: 2},
				{Op: bytecode.OpReturn, A: 3},
			},
			wantFlags: bytecode.FlagDiscard,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &bytecode.Func{
				NumRegs: tc.numRegs,
				Code:    tc.code,
			}
			f.MarkFusions(nil)
			if got := f.Code[0].Flags; got != tc.wantFlags {
				t.Errorf("Code[0].Flags = %#x, want %#x", uint8(got), uint8(tc.wantFlags))
			}
			if err := f.Validate(); err != nil {
				t.Errorf("Validate() = %v, want nil", err)
			}
		})
	}
}

func TestTrimClearMulAddMulSub(t *testing.T) {
	tests := []struct {
		name      string
		code      []bytecode.Instr
		wantClear int
	}{
		{
			name: "OpMulAdd dead temp is trimmed",
			code: []bytecode.Instr{
				{Op: bytecode.OpMulAdd, A: 3, B: 0, C: 1},
				{Op: bytecode.OpAdd, A: 2, B: 3, C: 0},
				{Op: bytecode.OpReturn, A: 2},
			},
			wantClear: 2,
		},
		{
			name: "OpMulAdd live temp after OpAdd is preserved",
			code: []bytecode.Instr{
				{Op: bytecode.OpMulAdd, A: 3, B: 0, C: 1},
				{Op: bytecode.OpAdd, A: 2, B: 3, C: 0},
				{Op: bytecode.OpReturn, A: 3},
			},
			wantClear: 4,
		},
		{
			name: "OpMulSub dead temp is trimmed",
			code: []bytecode.Instr{
				{Op: bytecode.OpMulSub, A: 3, B: 0, C: 1},
				{Op: bytecode.OpSub, A: 2, B: 0, C: 3},
				{Op: bytecode.OpReturn, A: 2},
			},
			wantClear: 2,
		},
		{
			name: "OpMulSub live temp after OpSub is preserved",
			code: []bytecode.Instr{
				{Op: bytecode.OpMulSub, A: 3, B: 0, C: 1},
				{Op: bytecode.OpSub, A: 2, B: 0, C: 3},
				{Op: bytecode.OpReturn, A: 3},
			},
			wantClear: 4,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &bytecode.Func{
				NumParams: 2,
				NumClear:  4,
				NumRegs:   4,
				Code:      tc.code,
			}
			if got := bytecode.TrimClear(nil, f, 2); got != tc.wantClear {
				t.Errorf("TrimClear = %d, want %d", got, tc.wantClear)
			}
		})
	}
}

func TestTrimClearBitAndKShlDiscardAdd(t *testing.T) {
	tests := []struct {
		name      string
		code      []bytecode.Instr
		wantClear int
	}{
		{
			name: "fused dead temp is trimmed",
			code: []bytecode.Instr{
				{Op: bytecode.OpBitAndK, A: 3, B: 0, C: 0xff},
				{Op: bytecode.OpShlK, A: 3, B: 3, C: 8, Flags: bytecode.FlagDiscard},
				{Op: bytecode.OpAdd, A: 0, B: 3, C: 0},
				{Op: bytecode.OpReturn, A: 0},
			},
			wantClear: 2,
		},
		{
			name: "fused live temp after OpAdd is preserved",
			code: []bytecode.Instr{
				{Op: bytecode.OpBitAndK, A: 3, B: 0, C: 0xff},
				{Op: bytecode.OpShlK, A: 3, B: 3, C: 8, Flags: bytecode.FlagDiscard},
				{Op: bytecode.OpAdd, A: 0, B: 3, C: 0},
				{Op: bytecode.OpReturn, A: 3},
			},
			wantClear: 4,
		},
		{
			name: "shift without FlagDiscard writes the shared destination",
			code: []bytecode.Instr{
				{Op: bytecode.OpBitAndK, A: 3, B: 0, C: 0xff},
				{Op: bytecode.OpShlK, A: 3, B: 3, C: 8},
				{Op: bytecode.OpAdd, A: 0, B: 3, C: 0},
				{Op: bytecode.OpReturn, A: 3},
			},
			wantClear: 2,
		},
		{
			name: "non-accumulating OpAdd cannot skip the mask write",
			code: []bytecode.Instr{
				{Op: bytecode.OpBitAndK, A: 3, B: 0, C: 0xff},
				{Op: bytecode.OpShlK, A: 3, B: 3, C: 8, Flags: bytecode.FlagDiscard},
				{Op: bytecode.OpAdd, A: 2, B: 3, C: 0},
				{Op: bytecode.OpReturn, A: 3},
			},
			wantClear: 2,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &bytecode.Func{
				NumParams: 2,
				NumClear:  4,
				NumRegs:   4,
				Code:      tc.code,
			}
			if got := bytecode.TrimClear(nil, f, 2); got != tc.wantClear {
				t.Errorf("TrimClear = %d, want %d", got, tc.wantClear)
			}
		})
	}
}

func TestFusionStepFlags(t *testing.T) {
	f := bytecode.Func{
		Code: []bytecode.Instr{
			{
				Op: bytecode.OpShrK,
				A:  1,
			},
			{
				Op: bytecode.OpShrK,
				A:  2,
			},
			{
				Op: bytecode.OpAdd,
				A:  1,
				B:  1,
				C:  2,
			},
			{
				Op: bytecode.OpInstanceof,
			},
			{
				Op: bytecode.OpExtra,
			},
			{
				Op: bytecode.OpJumpIf,
			},
			{
				Op: bytecode.OpMulSub,
				A:  1,
			},
			{
				Op: bytecode.OpSub,
				C:  1,
			},
		},
	}
	if bytecode.CanFuseTriple(f.Code, 0) || bytecode.CanFusePair(f.Code, 1) || bytecode.CanFusePair(f.Code, 3) {
		t.Error("unmarked instructions permit a fused step")
	}
	f.MarkFusions(nil)
	if !bytecode.CanFuseTriple(f.Code, 0) || !bytecode.CanFusePair(f.Code, 1) || !bytecode.CanFusePair(f.Code, 3) {
		t.Error("marked instructions reject a fused step")
	}
	if f.Code[6].FuseNext() || !bytecode.CanFusePair(f.Code, 6) {
		t.Error("OpMulSub must be coupled without FlagFuseNext")
	}
}
