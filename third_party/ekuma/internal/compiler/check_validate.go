// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build ekumavalidate

package compiler

import "fmt"

// validateCode says whether every compilation validates the code that it returns.
const validateCode = true

// assertTop panics if f.top does not equal want.
func (f *fn) assertTop(want int32, context string) {
	if f.top != want {
		panic(fmt.Sprintf("compiler: register watermark mismatch %s: got %d, want %d", context, f.top, want))
	}
}

// assertRootTop panics if any block scope or control entry remains open, or if f.top does not
// equal the exact register watermark of the root scope's permanent bindings.
func (f *fn) assertRootTop() {
	if f.scope != f.varScope {
		panic(fmt.Sprintf("compiler: unclosed scope in %q", f.f.Name))
	}
	if len(f.control) != 0 {
		panic(fmt.Sprintf("compiler: unclosed control stack (%d entries) in %q", len(f.control), f.f.Name))
	}
	want := int32(f.f.NumParams)
	for sc := f.scope; sc != nil; sc = sc.parent {
		for _, b := range sc.binds {
			want = max(want, b.reg+1)
		}
	}
	if f.completion >= 0 {
		want = max(want, f.completion+1)
	}
	for _, r := range f.annexBRegs {
		want = max(want, r+1)
	}
	if f.top != want {
		panic(fmt.Sprintf("compiler: root register watermark mismatch in %q: got %d, want %d", f.f.Name, f.top, want))
	}
}
