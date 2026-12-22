// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import "testing"

func TestIntrinsicFamilyComplete(t *testing.T) {
	if got := IntrinsicReflectApply.Family(); got != FamilyReflect {
		t.Errorf("IntrinsicReflectApply.Family() = %d, want FamilyReflect (%d)", got, FamilyReflect)
	}

	eagerCore := map[Intrinsic]bool{
		IntrinsicObjectPrototype:   true,
		IntrinsicFunctionPrototype: true,
		IntrinsicArrayPrototype:    true,
		IntrinsicStringPrototype:   true,
	}

	for id := range intrinsicCount {
		f := id.Family()
		if eagerCore[id] {
			continue
		}
		if f == FamilyNone || f >= FamilyCount {
			t.Errorf("Intrinsic(%d).Family() = %d, want valid non-FamilyNone BuiltinFamily", id, f)
		}
	}
}
