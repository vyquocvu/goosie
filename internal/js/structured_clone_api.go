package js

import (
	"github.com/dop251/goja"
)

func (r *Runtime) setupStructuredClone() {
	_ = r.installGlobal("structuredClone", r.vm.ToValue(r.structuredClone))
}

func (r *Runtime) structuredClone(call goja.FunctionCall) goja.Value {
	if len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'structuredClone' on 'Window': 1 argument required, but only 0 present."))
	}
	var options goja.Value
	if len(call.Arguments) > 1 {
		options = call.Arguments[1]
	}
	transfers := transferList(r.vm, options)
	if err := validateTransferList(r, transfers, nil); err != nil {
		panic(r.dataCloneError(err.Error()))
	}
	staged, err := stageTransferList(r, r, transfers)
	if err != nil {
		panic(r.dataCloneError(err.Error()))
	}
	cloned, err := cloneMessageValueWithTransfers(r, r, call.Arguments[0], staged)
	if err != nil {
		panic(r.dataCloneError(err.Error()))
	}
	var state *messageChannelState
	if stateValue := r.vm.Get(messageChannelStateKey); stateValue != nil && !goja.IsUndefined(stateValue) && !goja.IsNull(stateValue) {
		state, _ = stateValue.Export().(*messageChannelState)
	}
	if _, err := moveTransferList(r, r, transfers, staged, state); err != nil {
		panic(r.dataCloneError(err.Error()))
	}
	return cloned
}
