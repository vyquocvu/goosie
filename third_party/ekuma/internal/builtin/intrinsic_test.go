// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestLazyIntrinsicsInitialize(t *testing.T) {
	count := value.IntrinsicCount
	for i := range count {
		id := value.Intrinsic(i)
		if id.Family() == value.FamilyIntl {
			// Intl hooks are optional and registered outside package builtin.
			continue
		}
		cx, _ := engine.NewExecutionContext(nil)
		builtin.Install(cx)
		if value.IntrinsicTemporalInstantPrototype <= id && id <= value.IntrinsicTemporalZonedDateTimePrototype {
			if ns := cx.Intrinsic(value.IntrinsicTemporal); ns != nil {
				cx.InitLazyObject(ns)
			}
		}
		if o := cx.Intrinsic(id); o == nil {
			t.Errorf("cold realm cx.Intrinsic(%d) (family=%d) = nil, want non-nil", id, id.Family())
		}
	}

	// Verify IntrinsicReflectApply on a cold realm matches Reflect.apply once Reflect is accessed.
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	apply := cx.Intrinsic(value.IntrinsicReflectApply)
	if apply == nil {
		t.Fatal("cx.Intrinsic(IntrinsicReflectApply) = nil on cold realm")
	}
	s, err := cx.ParseScript(nil, "reflect.js", wtf8.String(`Reflect.apply`))
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := s.ScriptEvaluation()
	if err != nil {
		t.Fatal(err)
	}
	if !v.IsObject() || v.Object() != apply {
		t.Errorf("Reflect.apply does not match IntrinsicReflectApply")
	}
}
