// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/runtime/quiet"
)

// nativeTableSize is the number of entries of the table of the native functions. It is a power of
// two, so that masking an index keeps it in range.
const nativeTableSize = 1 << 11

// maxNativeFasts is the number of entries of the table of the fast forms. Every uint8 is in range.
const maxNativeFasts = 1 << 8

// nativeTable holds the registered native functions. It does not change after the initialization
// of the packages.
var nativeTable struct {
	// codes holds the code of the functions by the index of their [heap.Native].
	codes [nativeTableSize]NativeFunc

	// fasts holds what callers use instead of calling the functions by the FastIndex of their
	// [heap.Native]. The entry at index 0 is nil.
	fasts [maxNativeFasts]*nativeFast
}

// nativeTableCount is the number of registered functions. The entry at index 0 is that of the
// zero Native, whose calls panic.
// nativeFastCount is the number of registered functions with fast forms.
var (
	nativeTableCount int
	nativeFastCount  int
)

func init() {
	nativeTable.codes[0] = func(*ExecutionContext, heap.Value, []heap.Value) heap.Value {
		panic("engine: call of no native function")
	}
}

// NativeTableUsage returns the number of registered native functions and the table capacity.
func NativeTableUsage() (count, size int) {
	return nativeTableCount, nativeTableSize
}

// NativeFastTableUsage returns the number of registered fast-path native tables and the table capacity.
func NativeFastTableUsage() (count, size int) {
	return nativeFastCount, maxNativeFasts
}

// RegisterNative registers the native function with the code f. It must be called only in the
// initialization of a package.
func RegisterNative(f NativeFunc) heap.Native {
	return registerNative(f, nil)
}

func registerNative(f NativeFunc, fast *nativeFast) heap.Native {
	if f == nil {
		panic("engine: registration of a nil native function")
	}
	i := nativeTableCount + 1
	if i >= nativeTableSize {
		panic("engine: too many native functions")
	}
	nativeTable.codes[i] = f
	nativeTableCount = i
	return heap.NewNative(uint16(i), addNativeFast(fast))
}

// addNativeFast adds fast, which may be nil, to the table and returns its index.
func addNativeFast(fast *nativeFast) uint8 {
	if fast == nil {
		return 0
	}
	i := nativeFastCount + 1
	if i >= maxNativeFasts {
		panic("engine: too many native functions with fast forms")
	}
	nativeTable.fasts[i] = fast
	nativeFastCount = i
	return uint8(i)
}

// nativeCodeOf returns the code of n.
func nativeCodeOf(n heap.Native) NativeFunc {
	if validateExec {
		if i := int(n.Index()); i <= 0 || i > nativeTableCount {
			panic("engine: invalid native function index")
		}
	}
	return nativeTable.codes[n.Index()%nativeTableSize]
}

// nativeFastOf returns what the callers of n use instead of calling it, or nil.
func nativeFastOf(n heap.Native) *nativeFast {
	return nativeTable.fasts[uint(n.FastIndex())]
}

// Kernels are the kernels of a native function. Any of them may be nil.
type Kernels struct {
	// Number1 and Number2 stand for the calls with exactly one and two arguments that are numbers.
	// They must return what the function returns for those arguments.
	Number1 numberKernel1
	Number2 numberKernel2

	// Method0, Method1 and Method2 are tried for the calls with exactly no, one and two arguments.
	// When they report true, the result must be what the function returns for the call.
	Method0 methodKernel0
	Method1 methodKernel1
	Method2 methodKernel2

	// Contract is the contract of the kernels.
	Contract ShortcutContract
}

// RegisterNativeWithKernels is [RegisterNative] for a function with the kernels k.
func RegisterNativeWithKernels(f NativeFunc, k Kernels) heap.Native {
	return registerNative(f, &nativeFast{
		number1:  k.Number1,
		number2:  k.Number2,
		method0:  k.Method0,
		method1:  k.Method1,
		method2:  k.Method2,
		contract: k.Contract,
	})
}

// RegisterIteratorNext registers the next method of built-in iterators with state T, which returns
// the iterator result for what step returns. It must be called only in the initialization of a package.
func RegisterIteratorNext[T releasableIteratorState](yieldRealm iteratorYieldRealm, receiverError string, step func(*ExecutionContext, heap.Value, T) (heap.Value, bool)) heap.Native {
	framedStep := func(cx *ExecutionContext, this heap.Value) (heap.Value, iteratorStepStatus) {
		state, ok := heap.IteratorState(this).(T)
		if !ok {
			cx.ThrowTypeError(receiverError)
		}
		v, ok := step(cx, this, state)
		if !ok {
			state.Release()
			return heap.Undefined, iteratorStepDone
		}
		return v, iteratorStepYielded
	}
	code := func(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
		v, st := framedStep(cx, this)
		if st != iteratorStepYielded {
			return cx.CreateIterResultObject(heap.Undefined, true)
		}
		return newIteratorResult(cx, yieldRealm, this, v)
	}
	return registerNative(code, &nativeFast{
		framedStep: framedStep,
		contract: ShortcutContract{
			Frame: frameRecorded,
			Pace:  PacePolled,
		},
	})
}

// RegisterPlainIteratorNext registers the next method of the built-in iterators with state T.
// For a compatible receiver, step must neither throw nor run JavaScript. pairStep is the pair step
// of the method, for which the same contract holds, or nil. RegisterPlainIteratorNext must be
// called only in the initialization of a package.
func RegisterPlainIteratorNext[T releasableIteratorState](yieldRealm iteratorYieldRealm, receiverError string, step func(quiet.Context, *heap.Object, T) (heap.Value, bool), pairStep iteratorPairStepFunc) heap.Native {
	code := func(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
		state, ok := heap.IteratorState(this).(T)
		if !ok {
			cx.ThrowTypeError(receiverError)
		}
		v, ok := step(cx.Quiet(), heap.ValueRawObject(this), state)
		if !ok {
			state.Release()
			return cx.CreateIterResultObject(heap.Undefined, true)
		}
		return newIteratorResult(cx, yieldRealm, this, v)
	}
	var wrappedPairStep iteratorPairStepFunc
	if pairStep != nil {
		wrappedPairStep = func(raw any) (heap.Value, heap.Value, quiet.PairStep) {
			a, b, st := pairStep(raw)
			if st == quiet.PairDone {
				if state, ok := raw.(T); ok {
					state.Release()
				}
			}
			return a, b, st
		}
	}
	return registerNative(code, &nativeFast{
		step: func(cx *ExecutionContext, this heap.Value) (heap.Value, iteratorStepStatus) {
			if state, ok := heap.IteratorState(this).(T); ok {
				v, ok := step(cx.Quiet(), heap.ValueRawObject(this), state)
				if !ok {
					state.Release()
					return heap.Undefined, iteratorStepDone
				}
				return v, iteratorStepYielded
			}
			// The receiver error belongs to the native next call.
			return heap.Undefined, iteratorStepDeclined
		},
		pairStep: wrappedPairStep,
		contract: ShortcutContract{
			Frame: FrameUnobservable,
			Pace:  PaceShort,
		},
	})
}

// newIteratorResult returns the result of the next method of the built-in iterator this that yields v.
func newIteratorResult(cx *ExecutionContext, yieldRealm iteratorYieldRealm, this, v heap.Value) heap.Value {
	if yieldRealm == IteratorClosureRealm {
		return CreationContext(heap.ValueRawObject(this)).CreateIterResultObject(v, false)
	}
	return cx.CreateIterResultObject(v, false)
}
