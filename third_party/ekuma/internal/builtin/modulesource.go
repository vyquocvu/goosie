// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
)

var (
	nativeAbstractModuleSourceConstructor = engine.RegisterNative(abstractModuleSourceConstructor)
	nativeAbstractModuleSourceToStringTag = engine.RegisterNative(abstractModuleSourceToStringTag)
)

// initAbstractModuleSource creates %AbstractModuleSource%, which is not a global.
func initAbstractModuleSource(cx *engine.ExecutionContext) {
	proto := cx.NewObject(cx.Intrinsic(value.IntrinsicObjectPrototype))
	c := cx.NewNativeConstructor("AbstractModuleSource", 0, nativeAbstractModuleSourceConstructor)
	cx.Define(c, cx.Key(value.KeyPrototype), value.ObjectValue(proto), 0)
	cx.Define(proto, cx.Key(value.KeyConstructor), value.ObjectValue(c), value.FlagsHidden)
	getter(cx, proto, cx.WellKnownSymbol(value.SymbolToStringTag), "[Symbol.toStringTag]", nativeAbstractModuleSourceToStringTag)
	cx.SetIntrinsic(value.IntrinsicAbstractModuleSource, c)
	cx.SetIntrinsic(value.IntrinsicAbstractModuleSourcePrototype, proto)
}

func abstractModuleSourceConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	cx.ThrowTypeError("AbstractModuleSource cannot be constructed")
	return value.Undefined
}

func abstractModuleSourceToStringTag(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	name, ok := cx.ModuleSourceClassName(this)
	if !ok {
		return value.Undefined
	}
	return cx.StringFromGo(name)
}
