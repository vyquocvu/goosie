// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
)

func TestShadowRealmExportGetterTDZ(t *testing.T) {
	caller, _ := engine.NewExecutionContext(nil)
	builtin.Install(caller)
	inner := caller.CreateRealm(builtin.Install)
	// Deliver the namespace to ExportGetter while the cycle is still evaluating.
	// Ordinary importValue waits for evaluation to finish.
	getter := builtin.ShadowRealmExportGetter(caller, inner.RealmRef(), caller.NewString("x"))
	if err := inner.HostSet(inner.GlobalObject(), inner.NewString("getter"), getter); err != nil {
		t.Fatal(err)
	}
	m, err := inner.ParseModule(nil, "self", `
		import * as ns from "self";
		await Promise.resolve(ns).then(getter);
		export let x;
	`, nil)
	if err != nil {
		t.Fatal(err)
	}
	inner.SetHostLoadImportedModule(func(*engine.ExecutionContext, *engine.Module, string, *engine.ExecutionContext, engine.ModuleRequest) (*engine.Module, error) {
		return m, nil
	})
	p, err := m.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	state, reason := engine.PromiseStateOf(p)
	want := caller.Intrinsic(engine.ErrorPrototypeIntrinsic(engine.ErrorKindReference))
	if state != engine.PromiseRejected || !reason.IsObject() || caller.ProtoOf(reason.Object()) != want {
		t.Errorf("evaluation = %v, %v, want rejection with a caller-realm ReferenceError", state, reason)
	}
}
