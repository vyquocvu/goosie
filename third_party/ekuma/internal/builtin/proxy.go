// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
)

var (
	nativeProxyConstructor = engine.RegisterNative(proxyConstructor)
	nativeProxyRevocable   = engine.RegisterNative(proxyRevocable)
)

func initProxy(cx *engine.ExecutionContext) {
	ctor := cx.NewNativeConstructor("Proxy", 2, nativeProxyConstructor)
	cx.FillBuiltinGlobal("Proxy", value.ObjectValue(ctor))

	method(cx, ctor, "revocable", 2, nativeProxyRevocable)
}

func proxyConstructor(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	if cx.GetNewTarget() == nil {
		cx.ThrowTypeError("constructor Proxy requires 'new'")
	}
	return value.ObjectValue(cx.ProxyCreate(arg(args, 0), arg(args, 1)))
}

var nativeProxyRevoke = engine.RegisterNative(proxyRevoke)

func proxyRevocable(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	p := cx.ProxyCreate(arg(args, 0), arg(args, 1))
	revoke := cx.NewNativeWithState("", 0, nativeProxyRevoke, &proxyRevocation{
		revocableProxy: p,
	})
	r := cx.NewObjectFromProperties(
		[]value.PropKey{value.NamedKey(cx.Intern("proxy")), value.NamedKey(cx.Intern("revoke"))},
		[]value.Value{value.ObjectValue(p), value.ObjectValue(revoke)},
	)
	return value.ObjectValue(r)
}

// proxyRevocation is the state of a proxy revocation function.
type proxyRevocation struct {
	// revocableProxy is nil when the proxy is revoked.
	revocableProxy *value.Object
}

// proxyRevoke is the code of the proxy revocation functions. Their state is a *proxyRevocation.
func proxyRevoke(cx *engine.ExecutionContext, this value.Value, args []value.Value) value.Value {
	r := cx.ActiveNativeState().(*proxyRevocation)
	if p := r.revocableProxy; p != nil {
		engine.RevokeProxy(p)
		r.revocableProxy = nil
	}
	return value.Undefined
}
