// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
)

// TestIncGetIndex tests that an increment right before an index read with its result as the key
// becomes an OpIncGetIndex or an OpPostIncGetIndex.
func TestIncGetIndex(t *testing.T) {
	testCases := []struct {
		name string

		// src is a function f.
		src string

		op    bytecode.Opcode
		count int
	}{
		{
			name:  "prefix",
			src:   `function f(a, i) { return a[++i]; }`,
			op:    bytecode.OpIncGetIndex,
			count: 1,
		},
		{
			name:  "postfix",
			src:   `function f(a, i) { return a[i++]; }`,
			op:    bytecode.OpPostIncGetIndex,
			count: 1,
		},
		{
			name:  "method callee",
			src:   `function f(a, i) { return a[i++](); }`,
			op:    bytecode.OpPostIncGetIndex,
			count: 1,
		},
		{
			name:  "increment of another variable",
			src:   `function f(a, i, j) { ++i; return a[j] + i; }`,
			op:    bytecode.OpIncGetIndex,
			count: 0,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := compileF(t, tc.src)
			count := 0
			for pc, i := range f.Code {
				if i.Op != bytecode.OpIncGetIndex && i.Op != bytecode.OpPostIncGetIndex {
					continue
				}
				if i.Op == tc.op {
					count++
				} else {
					t.Errorf("instruction at %d: got %s, want %s", pc, i.Op, tc.op)
				}
				if next := f.Code[pc+1]; next.Op != bytecode.OpGetIndex || next.C != i.A {
					t.Errorf("instruction after the %s at %d: got %s with the key %d, want an OpGetIndex with the key %d", i.Op, pc, next.Op, next.C, i.A)
				}
			}
			if count != tc.count {
				t.Errorf("%s instructions: got %d, want %d", tc.op, count, tc.count)
			}
		})
	}
}

func TestPostIncFlagDiscard(t *testing.T) {
	testCases := []struct {
		name        string
		src         string
		wantOp      bytecode.Opcode
		wantDiscard bool
	}{
		{
			name:        "read index temp",
			src:         `function f(a, i) { return a[i++]; }`,
			wantOp:      bytecode.OpPostIncGetIndex,
			wantDiscard: true,
		},
		{
			name:        "read index shift temp",
			src:         `function f(a, i) { return a[i++] >> 14; }`,
			wantOp:      bytecode.OpPostIncGetIndex,
			wantDiscard: true,
		},
		{
			name:        "method callee temp",
			src:         `function f(a, i) { return a[i++](); }`,
			wantOp:      bytecode.OpPostIncGetIndex,
			wantDiscard: true,
		},
		{
			name:        "read index assigned to local",
			src:         `function f(a, i) { let x; const v = a[x = i++]; return v + x; }`,
			wantOp:      bytecode.OpPostInc,
			wantDiscard: false,
		},
		{
			name:        "compound set index temp",
			src:         `function f(w, j, l) { w[j++] = l & 0xfffffff; return j; }`,
			wantOp:      bytecode.OpPostInc,
			wantDiscard: true,
		},
		{
			name:        "compound set index assigned to local",
			src:         `function f(w, j, l) { let x; w[x = j++] = l & 0xfffffff; return x + j; }`,
			wantOp:      bytecode.OpPostInc,
			wantDiscard: false,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := compileF(t, tc.src)
			found := false
			for _, in := range f.Code {
				if in.Op == tc.wantOp {
					found = true
					if in.Discard() != tc.wantDiscard {
						t.Errorf("%s Discard() = %t, want %t", in.Op, in.Discard(), tc.wantDiscard)
					}
				}
			}
			if !found {
				t.Fatalf("did not emit %s", tc.wantOp)
			}
		})
	}
}
