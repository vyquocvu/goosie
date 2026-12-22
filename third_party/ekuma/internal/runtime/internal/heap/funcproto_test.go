// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap_test

import (
	"slices"
	"strconv"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

type shortcutCode struct {
	nparams int
	ctor    bool
	code    []bytecode.Instr
}

// prepareShortcutCode returns a prepared FuncProto of c, linked as the engine links it.
func prepareShortcutCode(c shortcutCode, keys []*heap.Object) *heap.FuncProto {
	keyNames := make([]wtf8.String, len(keys))
	for i, k := range keys {
		keyNames[i] = heap.ObjectRawString(k)
	}
	fn := &bytecode.Func{
		Code:            c.code,
		Keys:            keyNames,
		NumParams:       c.nparams,
		IsConstructor:   c.ctor,
		NumCaches:       len(keys),
		NumGlobalCaches: 4,
	}
	fn.AnalyzeShortcuts(nil)
	p := heap.NewFuncProto(nil, fn, nil)
	copy(p.Keys(), keys)
	p.Prepare()
	return p
}

func hasShortcut(p *heap.FuncProto) bool {
	return p.LeafKind() != heap.LeafNone || p.ReturnedProperty() != nil || p.SimpleCtor() != nil || p.ForwardCtor() != nil || p.SimpleNewWrapper() != nil
}

// TestShortcutRegisterAliasing checks that code whose registers alias in a way the frameless
// shortcuts do not model gets no shortcut.
func TestShortcutRegisterAliasing(t *testing.T) {
	sp := &heap.Space{}
	r := &heap.RealmPart{Space: sp}
	heap.RealmInitCorePrototypes(r, heap.Native{})
	var keys []*heap.Object
	for i := range 4 {
		keys = append(keys, r.Intern(wtf8.String("k"+strconv.Itoa(i))))
	}

	// The parameter is r0 and this is in r1.
	thisPropIndex := shortcutCode{
		nparams: 1,
		code: []bytecode.Instr{
			{Op: bytecode.OpLoadThis, A: 1},
			{Op: bytecode.OpGetProp, A: 2, B: 1, C: 0},
			{Op: bytecode.OpGetIndex, A: 3, B: 2, C: 0},
			{Op: bytecode.OpReturn, A: 3},
		},
	}
	thisPropSetGlobal := shortcutCode{
		nparams: 1,
		code: []bytecode.Instr{
			{Op: bytecode.OpLoadThis, A: 1},
			{Op: bytecode.OpGetGlobal, A: 2, C: 0},
			{Op: bytecode.OpSetProp, A: 1, B: 0, C: 2},
			{Op: bytecode.OpReturnUndef},
		},
	}
	thisPropSetConst := shortcutCode{
		nparams: 1,
		code: []bytecode.Instr{
			{Op: bytecode.OpLoadThis, A: 1},
			{Op: bytecode.OpLoadInt, A: 2, B: 7},
			{Op: bytecode.OpSetProp, A: 1, B: 0, C: 2},
			{Op: bytecode.OpReturnUndef},
		},
	}
	thisPropBitGlobal := shortcutCode{
		nparams: 1,
		code: []bytecode.Instr{
			{Op: bytecode.OpLoadThis, A: 1},
			{Op: bytecode.OpGetProp, A: 2, B: 1, C: 0},
			{Op: bytecode.OpGetGlobal, A: 3, C: 0},
			{Op: bytecode.OpBitOr, A: 4, B: 2, C: 3},
			{Op: bytecode.OpSetProp, A: 1, B: 1, C: 4},
			{Op: bytecode.OpReturnUndef},
		},
	}
	thisPropSelect := shortcutCode{
		nparams: 1,
		code: []bytecode.Instr{
			{Op: bytecode.OpLoadThis, A: 1},
			{Op: bytecode.OpGetProp, A: 2, B: 1, C: 0},
			{Op: bytecode.OpGetGlobal, A: 3, C: 0},
			{Op: bytecode.OpGetProp, A: 4, B: 3, C: 1},
			{Op: bytecode.OpJumpNotEq, A: 7, B: 2, C: 4},
			{Op: bytecode.OpGetProp, A: 5, B: 1, C: 2},
			{Op: bytecode.OpJump, A: 8},
			{Op: bytecode.OpGetProp, A: 5, B: 1, C: 3},
			{Op: bytecode.OpReturn, A: 5},
		},
	}
	thisPropBitOrEqGlobal := shortcutCode{
		nparams: 1,
		code: []bytecode.Instr{
			{Op: bytecode.OpLoadThis, A: 1},
			{Op: bytecode.OpGetProp, A: 2, B: 1, C: 0},
			{Op: bytecode.OpGetGlobal, A: 3, C: 0},
			{Op: bytecode.OpBitAnd, A: 4, B: 2, C: 3},
			{Op: bytecode.OpLoadInt, A: 5, B: 0},
			{Op: bytecode.OpNe, A: 6, B: 4, C: 5},
			{Op: bytecode.OpJumpIf, A: 10, B: 6},
			{Op: bytecode.OpGetProp, A: 2, B: 1, C: 0},
			{Op: bytecode.OpGetGlobal, A: 3, C: 1},
			{Op: bytecode.OpEq, A: 6, B: 2, C: 3},
			{Op: bytecode.OpReturn, A: 6},
		},
	}
	// The parameters are r0 and r1.
	simpleNewWrapper := shortcutCode{
		nparams: 2,
		code: []bytecode.Instr{
			{Op: bytecode.OpGetGlobal, A: 2, C: 0},
			{Op: bytecode.OpMove, A: 4, B: 0},
			{Op: bytecode.OpMove, A: 5, B: 1},
			{Op: bytecode.OpNew, A: 2, B: 2, C: 2},
			{Op: bytecode.OpExtra, A: 0},
			{Op: bytecode.OpReturn, A: 2},
		},
	}
	// this.k0 = param || 7
	simpleCtor := shortcutCode{
		nparams: 1,
		ctor:    true,
		code: []bytecode.Instr{
			{Op: bytecode.OpLoadThis, A: 1},
			{Op: bytecode.OpMove, A: 2, B: 0},
			{Op: bytecode.OpJumpIf, A: 4, B: 2},
			{Op: bytecode.OpLoadInt, A: 2, B: 7},
			{Op: bytecode.OpSetProp, A: 1, B: 0, C: 2},
			{Op: bytecode.OpReturnUndef},
		},
	}
	// this.k0.apply(this, arguments) with the arguments object in r2.
	forwardCtor := shortcutCode{
		nparams: 1,
		ctor:    true,
		code: []bytecode.Instr{
			{Op: bytecode.OpLoadThis, A: 1},
			{Op: bytecode.OpGetProp, A: 3, B: 1, C: 0},
			{Op: bytecode.OpGetMethod, A: 4, B: 3, C: 1},
			{Op: bytecode.OpApplyFwd, A: 4, B: 4, C: 1},
			{Op: bytecode.OpExtra, A: 2},
			{Op: bytecode.OpReturn, A: 1},
		},
	}

	tests := []struct {
		name  string
		base  shortcutCode
		alias func(code []bytecode.Instr)
	}{
		{
			name: "this.k[param] with this loaded into the parameter",
			base: thisPropIndex,
			alias: func(c []bytecode.Instr) {
				c[0].A, c[1].B = 0, 0
			},
		},
		{
			name: "this.k[param] with the property loaded into the parameter",
			base: thisPropIndex,
			alias: func(c []bytecode.Instr) {
				c[1].A, c[2].B = 0, 0
			},
		},
		{
			name: "this.k = global with the global loaded into this",
			base: thisPropSetGlobal,
			alias: func(c []bytecode.Instr) {
				c[1].A, c[2].C = 1, 1
			},
		},
		{
			name: "this.k = const with the constant loaded into this",
			base: thisPropSetConst,
			alias: func(c []bytecode.Instr) {
				c[1].A, c[2].C = 1, 1
			},
		},
		{
			name: "this.k = this.k | global with the property loaded into this",
			base: thisPropBitGlobal,
			alias: func(c []bytecode.Instr) {
				c[1].A, c[3].B = 1, 1
			},
		},
		{
			name: "this.k = this.k | global with the global loaded into this",
			base: thisPropBitGlobal,
			alias: func(c []bytecode.Instr) {
				c[2].A, c[3].C = 1, 1
			},
		},
		{
			name: "this.k = this.k | global with the result in this",
			base: thisPropBitGlobal,
			alias: func(c []bytecode.Instr) {
				c[3].A, c[4].C = 1, 1
			},
		},
		{
			name: "this.k == g.k ? this.a : this.b with the property loaded into this",
			base: thisPropSelect,
			alias: func(c []bytecode.Instr) {
				c[1].A, c[4].B = 1, 1
			},
		},
		{
			name: "this.k == g.k ? this.a : this.b with the global loaded into this",
			base: thisPropSelect,
			alias: func(c []bytecode.Instr) {
				c[2].A, c[3].B = 1, 1
			},
		},
		{
			name: "this.k == g.k ? this.a : this.b with g.k loaded into this",
			base: thisPropSelect,
			alias: func(c []bytecode.Instr) {
				c[3].A, c[4].C = 1, 1
			},
		},
		{
			name: "(this.k & g) != 0 || this.k == h with the property loaded into this",
			base: thisPropBitOrEqGlobal,
			alias: func(c []bytecode.Instr) {
				c[1].A, c[3].B = 1, 1
			},
		},
		{
			name: "(this.k & g) != 0 || this.k == h with g loaded into this",
			base: thisPropBitOrEqGlobal,
			alias: func(c []bytecode.Instr) {
				c[2].A, c[3].C = 1, 1
			},
		},
		{
			name: "(this.k & g) != 0 || this.k == h with the bits in this",
			base: thisPropBitOrEqGlobal,
			alias: func(c []bytecode.Instr) {
				c[3].A, c[5].B = 1, 1
			},
		},
		{
			name: "(this.k & g) != 0 || this.k == h with the zero loaded into this",
			base: thisPropBitOrEqGlobal,
			alias: func(c []bytecode.Instr) {
				c[4].A, c[5].C = 1, 1
			},
		},
		{
			name: "(this.k & g) != 0 || this.k == h with the comparison in this",
			base: thisPropBitOrEqGlobal,
			alias: func(c []bytecode.Instr) {
				c[5].A, c[6].B, c[9].A, c[10].A = 1, 1, 1, 1
			},
		},
		{
			name: "return new G(a, b) with G loaded into a",
			base: simpleNewWrapper,
			alias: func(c []bytecode.Instr) {
				c[0].A, c[1].A, c[2].A, c[3].B = 0, 2, 3, 0
			},
		},
		{
			name: "simple constructor with this loaded into the parameter",
			base: simpleCtor,
			alias: func(c []bytecode.Instr) {
				c[0].A, c[4].A = 0, 0
			},
		},
		{
			name: "forwarding constructor with this loaded into the parameter",
			base: forwardCtor,
			alias: func(c []bytecode.Instr) {
				c[0].A, c[1].B, c[3].C, c[5].A = 0, 0, 0, 0
			},
		},
		{
			name: "forwarding constructor with the method loaded into this",
			base: forwardCtor,
			alias: func(c []bytecode.Instr) {
				c[1].A, c[2].B = 1, 1
			},
		},
		{
			name: "forwarding constructor with this where the call writes",
			base: forwardCtor,
			alias: func(c []bytecode.Instr) {
				c[0].A, c[1].B, c[3].C, c[5].A = 7, 7, 7, 7
			},
		},
		{
			name: "forwarding constructor with the arguments object in the parameter",
			base: forwardCtor,
			alias: func(c []bytecode.Instr) {
				c[4].A = 0
			},
		},
		{
			name: "forwarding constructor with the result of apply in this",
			base: forwardCtor,
			alias: func(c []bytecode.Instr) {
				c[3].A = 1
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !hasShortcut(prepareShortcutCode(tt.base, keys)) {
				t.Fatal("the code without aliasing gets no shortcut")
			}
			aliased := tt.base
			aliased.code = slices.Clone(tt.base.code)
			tt.alias(aliased.code)
			if hasShortcut(prepareShortcutCode(aliased, keys)) {
				t.Error("the code with aliasing gets a shortcut")
			}
		})
	}
}
