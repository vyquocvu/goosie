// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package ekuma is a JavaScript engine written in pure Go.
//
// The API follows [syscall/js] where possible. JavaScript exceptions return to Go
// as [*ScriptError]. Operations that parse source, execute JavaScript or run pending
// jobs take a [context.Context].
//
// Passing a [Value] or [Module] owned by one [VM] into another VM panics.
// The owning VM remains usable. If the panic unwinds through a host callback,
// the VM running the callback becomes unusable.
//
// A VM becomes permanently unusable if a context stops an operation (including
// [VM.AwaitJobs]), an internal operation fails with an [*InternalError], or a
// host callback panics or calls [runtime.Goexit]. Further calls
// on the VM, its realms, scripts, modules and promise resolvers panic with
// "ekuma: VM is unusable", as do methods on its values that take a context.
// [Module.Name], context-free [Value] methods, [CopyBytesToGo], [CopyBytesToJS]
// and error inspection remain available.
//
// A context can stop a call before it starts or while it runs, including calls
// that host callbacks make with other contexts. Nested and enclosing calls return
// [context.Cause] for the context that stopped execution, or an [*InternalError]
// for an internal failure. Ignoring a nested error cannot resume execution. A host panic
// propagates unchanged. Recovering it cannot resume JavaScript.
//
// Host callbacks that take a context receive that of the innermost active call.
// Pending jobs run before the outermost call returns, even if JavaScript throws.
// Jobs and unhandled rejection reports use the context of the call that runs them.
// Use [VM.WithContinuationData] to carry host state across asynchronous calls.
// Parsing scripts and modules runs no jobs. [VM.AwaitJobs] waits for asynchronous
// notifications and runs their jobs. Both [VM.AwaitJobs] and [Module.Evaluate]
// return [ErrRunning] if the VM is already running JavaScript.
// Calling back into the VM from the clock or random source set by [VM.SetClock]
// or [VM.SetRandomSource] panics and makes the VM unusable.
//
// The ekumavalidate build tag enables internal checks on the bytecode the compiler emits
// and on its execution by the VM.
package ekuma

import (
	"context"
	"errors"
	"runtime"
	"strconv"
	"sync/atomic"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/xerrors"
)

// ValueError reports an operation that is unsupported for a [Value]'s type.
// Operations that do not return an error panic with a [*ValueError] instead.
// An operation that returns an error checks the type first: when the type is unsupported,
// the error is a [*ValueError] even if the operation's context is already done.
type ValueError struct {
	// Method is the name of the operation that rejected the value.
	Method string

	// Type is the actual [Type] of the value.
	Type Type
}

// Error returns a message describing the unsupported operation and value type.
func (e *ValueError) Error() string {
	if e == nil {
		return "<nil>"
	}
	return "ekuma: call of " + e.Method + " on " + e.Type.String()
}

// SyntaxError reports a failure to parse or compile a script or module.
type SyntaxError struct {
	// File is the name of the script or module.
	File string

	// Line is the 1-based line number of the error.
	Line int

	// Column is the 1-based column number of the error, counted in code points, or 0 if unknown.
	Column int

	// Message describes the syntax error.
	Message string
}

// Error returns a formatted SyntaxError message with its source location.
func (e *SyntaxError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Column > 0 {
		return "SyntaxError: " + e.Message + " (" + e.File + ":" + strconv.Itoa(e.Line) + ":" + strconv.Itoa(e.Column) + ")"
	}
	return "SyntaxError: " + e.Message + " (" + e.File + ":" + strconv.Itoa(e.Line) + ")"
}

// InternalError is a failure of an internal engine operation.
type InternalError struct {
	// Err is the underlying failure.
	Err error
}

// Error returns the message of the underlying failure.
func (e *InternalError) Error() string {
	if e == nil || e.Err == nil {
		return "<nil>"
	}
	return e.Err.Error()
}

// Unwrap returns the underlying failure.
func (e *InternalError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// ScriptError is a JavaScript exception: one that reached Go, or one for a [Func] to throw.
type ScriptError struct {
	// Value is the thrown value.
	Value Value

	err  *value.Error
	orig value.Value
}

// Error returns the stack trace or the message of a thrown object that has one,
// and a description of any other thrown value. It runs no JavaScript.
func (e *ScriptError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.err != nil && value.SameValueSnapshot(e.Value.value, e.orig) {
		return e.err.Error()
	}
	return engine.ThrownMessage(e.Value.value)
}

// Unwrap returns the Go error that e.Value was made from, or nil when it was not.
func (e *ScriptError) Unwrap() error {
	if e == nil {
		return nil
	}
	var goErr error
	if e.err != nil && value.SameValueSnapshot(e.Value.value, e.orig) {
		goErr = e.err.GoError()
	} else {
		goErr = value.GoError(e.Value.value)
	}
	if ie, ok := goErr.(*xerrors.InternalError); ok {
		return &InternalError{
			Err: ie,
		}
	}
	return goErr
}

// publicErrorIn converts engine errors and binds thrown values to vm and cx.
func publicErrorIn(vm *VM, cx *engine.ExecutionContext, err error) error {
	if err == nil {
		return nil
	}
	if interrupted, ok := errors.AsType[*engine.InterruptedError](err); ok {
		if interrupted.Cause != nil {
			return interrupted.Cause
		}
		return context.Canceled
	}
	if se, ok := errors.AsType[*engine.SyntaxError](err); ok {
		return &SyntaxError{
			File:    se.File,
			Line:    se.Line,
			Column:  se.Column,
			Message: se.Message,
		}
	}
	if ex, ok := errors.AsType[*value.Error](err); ok {
		v := ex.Value
		var val Value
		if vm != nil {
			val = vm.fromEngine(cx, v)
		} else {
			val = Value{
				value: v,
			}
		}
		return &ScriptError{
			Value: val,
			err:   ex,
			orig:  v,
		}
	}
	return publicInternalError(err)
}

func publicInternalError(err error) error {
	if e, ok := errors.AsType[*xerrors.InternalError](err); ok {
		return &InternalError{
			Err: e,
		}
	}
	return err
}

// parsePollHook is an optional test-only hook invoked on each pollContext poll.
var parsePollHook atomic.Pointer[func()]

// contextDone is what the poll function of [pollContext] panics with.
type contextDone struct{}

// pollContext parses source text for vm, or for no VM if vm is nil.
func pollContext[T any](ctx context.Context, vm *VM, f func(poller poll.Poller) (T, error)) (result T, err error) {
	if vm != nil {
		vm.initIfNeeded()
		if err = vm.resume(); err != nil {
			return result, err
		}
	}
	if ctx.Err() != nil {
		err = context.Cause(ctx)
		if vm != nil {
			err = vm.cancel(err)
		}
		return result, err
	}
	var finished bool
	if vm != nil {
		vm.ctxs = append(vm.ctxs, ctx)
		defer func() {
			n := len(vm.ctxs) - 1
			vm.ctxs[n] = nil
			vm.ctxs = vm.ctxs[:n]
			if finished {
				if stop := vm.resume(); stop != nil {
					var zero T
					result, err = zero, stop
				}
			}
		}()
	}
	done := ctx.Done()
	defer func() {
		r := recover()
		if r == nil {
			if !finished && vm != nil {
				vm.e.Discard()
			}
			return
		}
		var zero T
		if _, ok := r.(contextDone); ok {
			result, err = zero, context.Cause(ctx)
			return
		}
		if vm == nil {
			panic(r)
		}
		result, err = zero, publicErrorIn(vm, nil, vm.e.RecoverInterrupt(r))
	}()
	result, err = f(poll.Func(func() {
		if h := parsePollHook.Load(); h != nil {
			(*h)()
		}
		if runtime.GOARCH == "wasm" {
			// The goroutine that makes ctx done runs only when this one yields.
			runtime.Gosched()
		}
		if vm != nil {
			vm.checkInterrupt()
			return
		}
		select {
		case <-done:
			panic(contextDone{})
		default:
		}
	}))
	finished = true
	if vm == nil {
		return result, publicErrorIn(nil, nil, err)
	}
	return result, vm.operationError(nil, err)
}

// thrownValue returns the JavaScript exception for a host error.
func (vm *VM) thrownValue(cx *engine.ExecutionContext, se *ScriptError, err error) value.Value {
	if se != nil {
		return vm.acceptResult(se.Value)
	}
	return cx.NewGoError(err, vm.hostErrorMessage(cx, err))
}
