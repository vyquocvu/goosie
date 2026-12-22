// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package bytecode_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func FuzzFuncValidateAndTrimClear(f *testing.F) {
	// Valid minimal function: OpLoadInt r0, 1; OpReturn r0.
	f.Add([]byte{
		4, 1, 4, 0, 1, 1, 0,
		byte(bytecode.OpLoadInt), 0, 0, 1, 0,
		byte(bytecode.OpReturn), 0, 0, 0, 0,
	})
	// Valid function with OpBitAndK + OpShlK(FlagDiscard) + OpAdd + OpReturn.
	f.Add([]byte{
		4, 1, 4, 0, 1, 1, 0,
		byte(bytecode.OpBitAndK), 0, 1, 0, 7,
		byte(bytecode.OpShlK), byte(bytecode.FlagDiscard), 1, 1, 2,
		byte(bytecode.OpAdd), 0, 2, 1, 0,
		byte(bytecode.OpReturn), 0, 2, 0, 0,
	})
	// Function with a handler and OpExtra.
	f.Add([]byte{
		4, 1, 4, 1, 1, 1, 1,
		byte(bytecode.OpLoadUndef), 0, 1, 0, 0,
		byte(bytecode.OpExtra), 0, 0, 0, 0,
		byte(bytecode.OpReturn), 0, 1, 0, 0,
		0, 2, 2,
	})
	// Malformed opcode and negative operands.
	f.Add([]byte{
		2, 0, 2, 0, 0, 0, 0,
		255, 0xff, 0xff, 0xff, 0xff,
	})

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) < 7 || len(data) > 2048 {
			return
		}
		numRegs := int(data[0]) % 32
		numParams := int(data[1]) % 16
		numClear := int(data[2]) % 32
		flags := data[3]
		numConsts := int(data[4]) % 8
		numKeys := int(data[5]) % 8
		numHandlers := int(data[6]) % 8

		rest := data[7:]
		handlerBytes := numHandlers * 3
		if handlerBytes > len(rest) {
			numHandlers = len(rest) / 3
			handlerBytes = numHandlers * 3
		}
		codeBytes := rest[:len(rest)-handlerBytes]
		hData := rest[len(rest)-handlerBytes:]

		nInstr := len(codeBytes) / 5
		code := make([]bytecode.Instr, nInstr)
		for i := range nInstr {
			off := i * 5
			code[i] = bytecode.Instr{
				Op:    bytecode.Opcode(codeBytes[off]),
				Flags: bytecode.InstrFlags(codeBytes[off+1]),
				A:     int32(int8(codeBytes[off+2])),
				B:     int32(int8(codeBytes[off+3])),
				C:     int32(int8(codeBytes[off+4])),
			}
		}

		handlers := make([]bytecode.Handler, numHandlers)
		for i := range numHandlers {
			off := i * 3
			handlers[i] = bytecode.Handler{
				Start:  int32(int8(hData[off])),
				End:    int32(int8(hData[off+1])),
				Target: int32(int8(hData[off+2])),
			}
		}

		consts := make([]bytecode.Const, numConsts)
		for i := range consts {
			consts[i] = bytecode.Const{
				Kind: bytecode.ConstNumber,
				Num:  float64(i),
			}
		}
		keys := make([]wtf8.String, numKeys)
		for i := range keys {
			keys[i] = wtf8.String("k")
		}

		fn := &bytecode.Func{
			Name:        "fuzz",
			Code:        code,
			Consts:      consts,
			Keys:        keys,
			Handlers:    handlers,
			NumRegs:     numRegs,
			NumParams:   numParams,
			NumClear:    numClear,
			Strict:      flags&1 != 0,
			IsGenerator: flags&2 != 0,
			IsAsync:     flags&4 != 0,
		}

		if err := fn.Validate(); err != nil {
			return
		}

		for pc := 0; pc < len(fn.Code); pc = bytecode.NextPC(fn.Code, pc) {
			_ = bytecode.CanFusePair(fn.Code, pc)
			_ = bytecode.CanFuseTriple(fn.Code, pc)
			_ = bytecode.IsBitAndShlAdd(fn.Code, pc)
		}

		clearFrom := bytecode.ClearFrom(nil, fn)
		trimmed := bytecode.TrimClear(nil, fn, clearFrom)
		if clearFrom <= fn.NumClear && (trimmed < clearFrom || trimmed > fn.NumClear) {
			t.Fatalf("TrimClear = %d outside [%d, %d]", trimmed, clearFrom, fn.NumClear)
		}
	})
}
