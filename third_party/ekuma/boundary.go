// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func (v Value) owner() *VM {
	if v.realm != nil {
		return v.realm.vm
	}
	return nil
}

const maxForeignPanicStringBytes = 256

func foreignValueSummary(v Value) string {
	if v.value.IsString() {
		s := v.value.String()
		if len(s) > maxForeignPanicStringBytes {
			end := wtf8.ChunkEnd(s, maxForeignPanicStringBytes-3)
			return wtf8.DisplayUTF8(s[:end]) + "..."
		}
		return wtf8.DisplayUTF8(s)
	}
	return "<" + valueType(v.value).String() + ">"
}

// acceptValue checks ownership before passing v to the engine.
func (vm *VM) acceptValue(v Value) value.Value {
	if owner := v.owner(); owner != nil {
		owner.e.CheckUsable()
		if owner != vm {
			panic("ekuma: value belongs to another VM: " + foreignValueSummary(v))
		}
	}
	return v.value
}

// acceptResult checks a host result inside an interrupt-protected call.
func (vm *VM) acceptResult(v Value) value.Value {
	return vm.acceptValue(v)
}

func entryRealm(vm *VM, r *Realm, useRealm bool) *Realm {
	if useRealm {
		r.checkInit()
		r.vm.initIfNeeded()
		return r
	}
	vm.initIfNeeded()
	return vm.initialRealm
}

func enterValueOf(vm *VM, r *Realm, useRealm bool, x any) Value {
	realm := entryRealm(vm, r, useRealm)
	return realm.vm.fromEngine(realm.cx, realm.vm.valueOfUnpolled(realm.cx, x))
}

func enterSyncValue(vm *VM, r *Realm, useRealm bool, v Value) *Realm {
	realm := entryRealm(vm, r, useRealm)
	realm.vm.acceptValue(v)
	return realm
}

func enterSyncValueMap(vm *VM, r *Realm, useRealm bool, exports map[string]Value) (*Realm, []string, []Value) {
	realm := entryRealm(vm, r, useRealm)
	names := make([]string, 0, len(exports))
	for exportName := range exports {
		names = append(names, exportName)
	}
	slices.Sort(names)
	vals := make([]Value, len(names))
	for i, exportName := range names {
		vals[i] = exports[exportName]
		realm.vm.acceptValue(vals[i])
	}

	return realm, names, vals
}

func enterPromiseSettle(ctx context.Context, r *PromiseResolver, x any, reject bool) error {
	r.checkInit()
	vm := r.realm.vm
	vm.initIfNeeded()
	if err := vm.resume(); err != nil {
		return err
	}
	if v, ok := x.(Value); ok {
		vm.acceptValue(v)
	}
	if reject {
		checkRejection(x)
		if se, ok := x.(*ScriptError); ok && se != nil {
			vm.acceptValue(se.Value)
		}
	}
	_, err := vm.run(ctx, r.realm.cx, func() (value.Value, error) {
		return value.Undefined, r.settle(x, reject)
	})
	return err
}

// The first bound operand supplies the VM for entry and ownership checks.
func (v Value) checkOperand(host *VM) (*VM, error) {
	if host != nil {
		host.acceptValue(v)
		return host, nil
	}
	host = v.owner()
	host.checkReentry()
	if host != nil && host.e.Unusable() {
		host.e.CheckUsable()
		if err := host.resume(); err != nil {
			return nil, err
		}
	}
	return host, nil
}

func (v Value) runOp(ctx context.Context, method string, kind valueReceiverKind, direct Value, args []any, f func(vm *VM, cx *engine.ExecutionContext) (value.Value, error)) (Value, error) {
	host, err := v.checkOperand(nil)
	if err != nil {
		return Value{}, err
	}
	host, err = direct.checkOperand(host)
	if err != nil {
		return Value{}, err
	}
	for _, arg := range args {
		if val, ok := arg.(Value); ok {
			host, err = val.checkOperand(host)
			if err != nil {
				return Value{}, err
			}
		}
	}
	if v.owner() == nil || v.value.IsSymbol() || (kind == valueReceiverFunction && v.Type() != TypeFunction) {
		return Value{}, &ValueError{
			Method: method,
			Type:   v.Type(),
		}
	}
	cx := v.resultContext(host.hostContext())
	return host.runIn(ctx, cx, func() (value.Value, error) {
		return f(host, cx)
	})
}

func (vm *VM) runIn(ctx context.Context, cx *engine.ExecutionContext, f func() (value.Value, error)) (Value, error) {
	vm.initIfNeeded()
	return vm.run(ctx, cx, f)
}

func isNilError(err error) bool {
	v := reflect.ValueOf(err)
	switch v.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Func, reflect.Chan, reflect.UnsafePointer:
		return v.IsNil()
	}
	return false
}

// pendingErrors holds only the remaining siblings at each branch, even for wide joins.
type pendingErrors [][]error

func (p *pendingErrors) next() error {
	i := len(*p) - 1
	siblings := (*p)[i]
	if len(siblings) == 1 {
		*p = (*p)[:i]
	} else {
		(*p)[i] = siblings[1:]
	}
	return siblings[0]
}

// errors.Join calls Error on each child, including typed nils. Other wrappers
// own their formatting, even when they also implement Unwrap() []error.
var joinedErrorType = reflect.TypeOf(errors.Join(ErrRunning))

func (vm *VM) hostErrorMessage(p poll.Poller, err error) string {
	var pacer poll.Pacer
	var pending pendingErrors
	var b strings.Builder
	for {
		pacer.Step(p)
		if reflect.TypeOf(err) == joinedErrorType {
			pending = append(pending, err.(interface{ Unwrap() []error }).Unwrap())
		} else {
			message := "<nil>"
			if !isNilError(err) {
				message = err.Error()
				vm.checkInterrupt()
			}
			if len(pending) == 0 {
				return b.String() + message
			}
			b.WriteString(message)
			b.WriteByte('\n')
		}
		err = pending.next()
	}
}

// findHostError follows errors.AsType's search order, ignoring nil matches.
func findHostError[T *ScriptError | *SyntaxError](vm *VM, p poll.Poller, err error) T {
	var pacer poll.Pacer
	var pending pendingErrors
	for err != nil || len(pending) > 0 {
		pacer.Step(p)
		if err == nil {
			err = pending.next()
		}
		if match, ok := err.(T); ok && match != nil {
			return match
		}
		if isNilError(err) {
			err = nil
			continue
		}
		if a, ok := err.(interface{ As(any) bool }); ok {
			var match T
			matched := a.As(&match)
			vm.checkInterrupt()
			if matched && match != nil {
				return match
			}
		}
		switch e := err.(type) {
		case interface{ Unwrap() error }:
			err = e.Unwrap()
			vm.checkInterrupt()
		case interface{ Unwrap() []error }:
			children := e.Unwrap()
			vm.checkInterrupt()
			if len(children) > 0 {
				pending = append(pending, children)
			}
			err = nil
		default:
			err = nil
		}
	}
	return nil
}

func (vm *VM) acceptHostResult(cx *engine.ExecutionContext, res any, err error) value.Value {
	if err != nil {
		se := findHostError[*ScriptError](vm, cx, err)
		cx.Throw(vm.thrownValue(cx, se, err))
	}
	return vm.valueOfWith(cx, res, true)
}

func (vm *VM) acceptLoadedModule(cx *engine.ExecutionContext, m *Module, err error) (*engine.Module, error) {
	if err != nil {
		se := findHostError[*ScriptError](vm, cx, err)
		if se == nil {
			if sy := findHostError[*SyntaxError](vm, cx, err); sy != nil {
				return nil, &engine.SyntaxError{
					File:    sy.File,
					Line:    sy.Line,
					Column:  sy.Column,
					Message: sy.Message,
				}
			}
		}
		return nil, &value.Error{
			Value: vm.thrownValue(cx, se, err),
		}
	}
	if m == nil {
		return nil, nil
	}
	if m.vm == nil || m.m == nil {
		panic("ekuma: module loader returned an uninitialized Module")
	}
	if m.vm != vm {
		m.vm.e.CheckUsable()
		panic("ekuma: module loader returned a Module of another VM")
	}
	return m.m, nil
}

func (vm *VM) acceptImportMeta(cx *engine.ExecutionContext, props map[string]any) ([]value.PropKey, []value.Value) {
	var state valueOfState
	return vm.mapProperties(cx, props, &state)
}
