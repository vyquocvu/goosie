// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// The native functions of the engine itself.
var (
	nativeFunctionPrototype      = RegisterNative(functionPrototype)
	nativeGoFunction             = RegisterNative(goFunction)
	nativePromiseRejectFunction  = RegisterNative(promiseRejectFunction)
	nativeCapabilityExecutor     = RegisterNative(capabilityExecutor)
	nativeAddInitializerFunction = RegisterNative(addInitializerFunction)
)

// The native functions whose code leads to the code that makes their function objects. A
// declaration cannot register them.
var (
	nativePromiseResolveFunction      heap.Native
	nativeAutoAccessorGetter          heap.Native
	nativeAutoAccessorSetter          heap.Native
	nativeDecoratorAccessGetter       heap.Native
	nativeDecoratorAccessSetter       heap.Native
	nativeDecoratorAccessHas          heap.Native
	nativeAsyncDisposeFunction        heap.Native
	nativeAsyncFromSyncIteratorNext   heap.Native
	nativeAsyncFromSyncIteratorReturn heap.Native
	nativeAsyncFromSyncIteratorThrow  heap.Native
)

func init() {
	nativePromiseResolveFunction = RegisterNative(promiseResolveFunction)
	nativeAutoAccessorGetter = RegisterNative(autoAccessorGetter)
	nativeAutoAccessorSetter = RegisterNative(autoAccessorSetter)
	nativeDecoratorAccessGetter = RegisterNative(decoratorAccessGetter)
	nativeDecoratorAccessSetter = RegisterNative(decoratorAccessSetter)
	nativeDecoratorAccessHas = RegisterNative(decoratorAccessHas)
	nativeAsyncDisposeFunction = RegisterNative(asyncDisposeFunction)
	nativeAsyncFromSyncIteratorNext = RegisterNative(asyncFromSyncIteratorNext)
	nativeAsyncFromSyncIteratorReturn = RegisterNative(asyncFromSyncIteratorReturn)
	nativeAsyncFromSyncIteratorThrow = RegisterNative(asyncFromSyncIteratorThrow)
	heap.SetProxyNative(RegisterNative(proxyFunction))
}

// functionPrototype is the code of %Function.prototype%.
func functionPrototype(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
	return heap.Undefined
}
