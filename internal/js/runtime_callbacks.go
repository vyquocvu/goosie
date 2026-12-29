package js

import (
	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) notifyMutation() {
	r.reconcileSlotChanges()
	r.reconcileDirtyRadioGroups()
	r.clampTrackedTextControlSelections()
	r.mu.Lock()
	r.mutations++
	r.mu.Unlock()
	if state := r.cssomState(); state != nil {
		state.mu.Lock()
		state.ownersOK = false
		state.cachedOK = false
		state.mu.Unlock()
	}
	if r.opts.OnMutation != nil {
		r.opts.OnMutation()
	}
}

func (r *Runtime) ChainOnMutation(fn func()) {
	if fn == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if prev := r.opts.OnMutation; prev != nil {
		r.opts.OnMutation = func() { prev(); fn() }
	} else {
		r.opts.OnMutation = fn
	}
}

func (r *Runtime) ChainOnFocusChange(fn func(*dom.Node, bool)) {
	if r == nil || fn == nil {
		return
	}
	if prev := r.opts.OnFocusChange; prev != nil {
		r.opts.OnFocusChange = func(node *dom.Node, focused bool) {
			prev(node, focused)
			fn(node, focused)
		}
	} else {
		r.opts.OnFocusChange = fn
	}
}

func (r *Runtime) ChainOnViewportScroll(fn func(x, y float64)) {
	if r == nil || fn == nil {
		return
	}
	if prev := r.opts.OnViewportScroll; prev != nil {
		r.opts.OnViewportScroll = func(x, y float64) {
			prev(x, y)
			fn(x, y)
		}
	} else {
		r.opts.OnViewportScroll = fn
	}
}

func (r *Runtime) SetSegmentTabNavigation(fn func(backwards bool) bool) {
	if r == nil || fn == nil {
		return
	}
	_ = r.vm.Set("__goosieSegmentTabNavigation", func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(fn(call.Argument(0).ToBoolean()))
	})
}

func (r *Runtime) ChainOnTestDriverKeyDefault(fn func(key string, shift, ctrl, alt, meta bool)) {
	if r == nil || fn == nil {
		return
	}
	previous := r.opts.OnTestDriverKeyDefault
	if previous != nil {
		r.opts.OnTestDriverKeyDefault = func(key string, shift, ctrl, alt, meta bool) {
			previous(key, shift, ctrl, alt, meta)
			fn(key, shift, ctrl, alt, meta)
		}
	} else {
		r.opts.OnTestDriverKeyDefault = fn
	}
}

func (r *Runtime) ChainOnTestDriverKeyDefaultAt(fn func(target *dom.Node, key string, shift, ctrl, alt, meta bool)) {
	if r == nil || fn == nil {
		return
	}
	previous := r.opts.OnTestDriverKeyDefaultAt
	if previous != nil {
		r.opts.OnTestDriverKeyDefaultAt = func(target *dom.Node, key string, shift, ctrl, alt, meta bool) {
			previous(target, key, shift, ctrl, alt, meta)
			fn(target, key, shift, ctrl, alt, meta)
		}
	} else {
		r.opts.OnTestDriverKeyDefaultAt = fn
	}
}

func (r *Runtime) ChainOnFocusRestore(fn func(*dom.Node)) {
	if r == nil || fn == nil {
		return
	}
	previous := r.opts.OnFocusRestore
	if previous != nil {
		r.opts.OnFocusRestore = func(node *dom.Node) {
			previous(node)
			fn(node)
		}
	} else {
		r.opts.OnFocusRestore = fn
	}
}

func (r *Runtime) ChainOnUserInput(fn func(*dom.Node) bool) {
	if r == nil || fn == nil {
		return
	}
	previous := r.opts.OnUserInput
	if previous != nil {
		r.opts.OnUserInput = func(node *dom.Node) bool {
			previousResult := previous(node)
			return fn(node) || previousResult
		}
	} else {
		r.opts.OnUserInput = fn
	}
}

func (r *Runtime) ChainActiveElementProvider(fn func() *dom.Node) {
	if r == nil || fn == nil {
		return
	}
	previous := r.opts.ActiveElement
	r.opts.ActiveElement = func() *dom.Node {
		if active := fn(); active != nil {
			return active
		}
		if previous != nil {
			return previous()
		}
		return nil
	}
}
