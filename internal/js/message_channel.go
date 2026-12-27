package js

import (
	"errors"
	"runtime"
	"strconv"
	"sync"
	"time"
	"weak"

	"github.com/dop251/goja"
)

type messagePortEndpoint struct {
	peer  *messagePortEndpoint
	owner weak.Pointer[messagePort]
}

type messagePortCleanupArg struct {
	self     weak.Pointer[messagePort]
	endpoint *messagePortEndpoint
}

type messagePortMessage struct {
	data                  goja.Value
	ports                 []*goja.Object
	includeUserActivation bool
}

type messagePortListener struct {
	callback goja.Value
	capture  bool
}

type messagePort struct {
	mu             sync.Mutex
	endpoint       *messagePortEndpoint
	obj            *goja.Object
	r              *Runtime
	id             int64
	started        bool
	closed         bool
	pendingClose   bool
	onmessage      goja.Value
	onclose        goja.Value
	queue          []messagePortMessage
	listeners      []messagePortListener
	closeListeners []messagePortListener
}

type messageChannelState struct {
	mu     sync.Mutex
	ports  map[int64]weak.Pointer[messagePort]
	nextID int64
	proto  *goja.Object
	ctor   *goja.Object
}

const messageChannelStateKey = "__messageChannelState__"

func (r *Runtime) setupMessageChannel() {
	state := &messageChannelState{proto: r.vm.NewObject(), ports: map[int64]weak.Pointer[messagePort]{}}
	_ = state.proto.DefineAccessorProperty("onmessage", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		port := messagePortFromObject(r.vm, call.This)
		if port == nil {
			return goja.Null()
		}
		port.mu.Lock()
		defer port.mu.Unlock()
		if port.onmessage == nil {
			return goja.Null()
		}
		return port.onmessage
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		port := messagePortFromObject(r.vm, call.This)
		if port == nil {
			return goja.Undefined()
		}
		value := call.Argument(0)
		port.mu.Lock()
		if goja.IsNull(value) || goja.IsUndefined(value) {
			port.onmessage = goja.Null()
		} else {
			port.onmessage = value
			if _, ok := goja.AssertFunction(value); ok {
				port.started = true
			}
		}
		port.mu.Unlock()
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = state.proto.DefineAccessorProperty("onclose", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		port := messagePortFromObject(r.vm, call.This)
		if port == nil {
			return goja.Null()
		}
		port.mu.Lock()
		defer port.mu.Unlock()
		if port.onclose == nil {
			return goja.Null()
		}
		return port.onclose
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		port := messagePortFromObject(r.vm, call.This)
		if port == nil {
			return goja.Undefined()
		}
		value := call.Argument(0)
		port.mu.Lock()
		if goja.IsNull(value) || goja.IsUndefined(value) {
			port.onclose = goja.Null()
		} else {
			port.onclose = value
		}
		port.mu.Unlock()
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = r.vm.Set(messageChannelStateKey, state)
	portCtor := r.vm.ToValue(func(goja.ConstructorCall) *goja.Object {
		panic(r.vm.NewTypeError("Illegal constructor"))
	})
	state.ctor, _ = portCtor.(*goja.Object)
	_ = state.ctor.Set("prototype", state.proto)
	_ = state.proto.Set("constructor", portCtor)
	_ = r.vm.Set("__goosieMessagePortPrototype__", state.proto)
	_, _ = r.vm.RunString(`Object.defineProperty(__goosieMessagePortPrototype__, Symbol.toStringTag, { value: "MessagePort", configurable: true });`)
	_ = r.vm.Set("__goosieMessagePortPrototype__", nil)
	ctor := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		if len(call.Arguments) != 0 {
			panic(r.vm.NewTypeError("MessageChannel does not accept arguments"))
		}
		a, b := &messagePortEndpoint{}, &messagePortEndpoint{}
		a.peer, b.peer = b, a
		obj := call.This
		_ = obj.Set("port1", r.newMessagePort(state, a))
		_ = obj.Set("port2", r.newMessagePort(state, b))
		return nil
	})
	_ = state.proto.Set("constructor", ctor)
	_ = r.vm.Set("MessagePort", portCtor)
	_ = r.vm.Set("MessageChannel", ctor)
	if win, ok := r.vm.Get("window").(*goja.Object); ok {
		_ = win.Set("MessageChannel", ctor)
		_ = win.Set("MessagePort", r.vm.Get("MessagePort"))
	}
}

func (r *Runtime) newMessagePort(state *messageChannelState, endpoint *messagePortEndpoint) *goja.Object {
	p := &messagePort{endpoint: endpoint, r: r}
	obj := r.vm.NewObject()
	obj.SetPrototype(state.proto)
	p.obj = obj
	p.onmessage = goja.Null()
	p.onclose = goja.Null()
	if endpoint != nil {
		endpoint.owner = weak.Make(p)
	}
	state.mu.Lock()
	state.nextID++
	p.id = state.nextID
	state.ports[p.id] = weak.Make(p)
	state.mu.Unlock()
	_ = obj.Set("__goosieMessagePortID", p.id)
	runtime.AddCleanup(p, func(arg messagePortCleanupArg) {
		if arg.endpoint == nil {
			return
		}
		if arg.endpoint.owner != arg.self {
			return
		}
		peer := arg.endpoint.peer
		if peer == nil {
			return
		}
		owner := peer.owner.Value()
		if owner == nil {
			return
		}
		owner.mu.Lock()
		if owner.closed || owner.endpoint != peer || peer.peer != arg.endpoint {
			owner.mu.Unlock()
			return
		}
		owner.endpoint.peer = nil
		owner.endpoint = nil
		owner.pendingClose = true
		owner.mu.Unlock()
	}, messagePortCleanupArg{self: weak.Make(p), endpoint: endpoint})
	_ = obj.Set("onmessageerror", goja.Null())
	_ = obj.Set("start", func(goja.FunctionCall) goja.Value {
		p.mu.Lock()
		p.started = true
		p.mu.Unlock()
		return goja.Undefined()
	})
	_ = obj.Set("close", func(goja.FunctionCall) goja.Value {
		p.mu.Lock()
		if p.closed {
			p.mu.Unlock()
			return goja.Undefined()
		}
		peerEndpoint := (*messagePortEndpoint)(nil)
		localEndpoint := p.endpoint
		if localEndpoint != nil {
			peerEndpoint = localEndpoint.peer
		}
		p.closed = true
		p.queue = nil
		p.endpoint = nil
		if localEndpoint != nil {
			localEndpoint.owner = weak.Pointer[messagePort]{}
		}
		p.mu.Unlock()
		if peerEndpoint != nil {
			owner := peerEndpoint.owner.Value()
			if owner != nil {
				owner.mu.Lock()
				if !owner.closed && owner.endpoint == peerEndpoint && peerEndpoint.peer == localEndpoint {
					owner.endpoint = nil
					peerEndpoint.peer = nil
					owner.pendingClose = true
				}
				owner.mu.Unlock()
			}
		}
		if localEndpoint != nil {
			localEndpoint.peer = nil
		}
		return goja.Undefined()
	})
	_ = obj.Set("postMessage", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("postMessage requires a message"))
		}
		data := call.Arguments[0]
		transfer := goja.Value(goja.Undefined())
		includeUserActivation := false
		if len(call.Arguments) > 1 {
			transfer = call.Arguments[1]
			if options, ok := transfer.(*goja.Object); ok {
				value := options.Get("includeUserActivation")
				includeUserActivation = value != nil && !goja.IsUndefined(value) && value.ToBoolean()
			}
		}
		transfers := transferList(r.vm, transfer)
		if err := validateTransferList(r, transfers, p); err != nil {
			panic(r.dataCloneError(err.Error()))
		}
		p.mu.Lock()
		preflightEndpoint := p.endpoint
		preflightClosed := p.closed
		p.mu.Unlock()
		var preflightPeer *messagePort
		if !preflightClosed && preflightEndpoint != nil && preflightEndpoint.peer != nil {
			preflightPeer = preflightEndpoint.peer.owner.Value()
		}
		var precloned goja.Value
		preclonedReady := false
		stagedTransfers := make(map[*goja.Object]goja.Value, len(transfers))
		if preflightPeer != nil {
			staged, err := stageTransferList(r, preflightPeer.r, transfers)
			if err != nil {
				panic(r.dataCloneError(err.Error()))
			}
			stagedTransfers = staged
		}
		if preflightPeer != nil {
			cloned, err := cloneMessageValueWithTransfers(r, preflightPeer.r, data, stagedTransfers)
			if err != nil {
				panic(r.dataCloneError(err.Error()))
			}
			precloned = cloned
			preclonedReady = true
		}
		moveDestination := r
		if preflightPeer != nil {
			moveDestination = preflightPeer.r
		}
		moved, err := moveTransferList(r, moveDestination, transfers, stagedTransfers, state)
		if err != nil {
			panic(r.dataCloneError(err.Error()))
		}
		p.mu.Lock()
		closed := p.closed
		endpoint := p.endpoint
		p.mu.Unlock()
		if closed || endpoint == nil || endpoint.peer == nil {
			return goja.Undefined()
		}
		peer := endpoint.peer.owner.Value()
		if peer == nil {
			return goja.Undefined()
		}
		if preclonedReady {
			data = precloned
		} else {
			cloned, err := cloneMessageValue(r, peer.r, data)
			if err != nil {
				panic(r.dataCloneError(err.Error()))
			}
			data = cloned
		}
		peer.mu.Lock()
		if !peer.closed {
			peer.queue = append(peer.queue, messagePortMessage{data: data, ports: moved, includeUserActivation: includeUserActivation})
		}
		peer.mu.Unlock()
		return goja.Undefined()
	})
	_ = obj.Set("addEventListener", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 || goja.IsNull(call.Argument(1)) || goja.IsUndefined(call.Argument(1)) {
			return goja.Undefined()
		}
		eventType := call.Arguments[0].String()
		if eventType != "message" && eventType != "close" {
			return goja.Undefined()
		}
		capture := false
		if len(call.Arguments) > 2 && !goja.IsNull(call.Argument(2)) && !goja.IsUndefined(call.Argument(2)) {
			if options, ok := call.Argument(2).Export().(bool); ok {
				capture = options
			} else if options, ok := call.Argument(2).(*goja.Object); ok {
				capture = options.Get("capture").ToBoolean()
			}
		}
		p.mu.Lock()
		list := &p.listeners
		if eventType == "close" {
			list = &p.closeListeners
		}
		for _, listener := range *list {
			if listener.capture == capture && listener.callback.StrictEquals(call.Argument(1)) {
				p.mu.Unlock()
				return goja.Undefined()
			}
		}
		*list = append(*list, messagePortListener{callback: call.Argument(1), capture: capture})
		p.mu.Unlock()
		return goja.Undefined()
	})
	_ = obj.Set("removeEventListener", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			return goja.Undefined()
		}
		eventType := call.Arguments[0].String()
		if eventType != "message" && eventType != "close" {
			return goja.Undefined()
		}
		capture := false
		if len(call.Arguments) > 2 && !goja.IsNull(call.Argument(2)) && !goja.IsUndefined(call.Argument(2)) {
			if options, ok := call.Argument(2).Export().(bool); ok {
				capture = options
			} else if options, ok := call.Argument(2).(*goja.Object); ok {
				capture = options.Get("capture").ToBoolean()
			}
		}
		p.mu.Lock()
		list := &p.listeners
		if eventType == "close" {
			list = &p.closeListeners
		}
		for i, listener := range *list {
			if listener.capture == capture && listener.callback.StrictEquals(call.Argument(1)) {
				*list = append((*list)[:i], (*list)[i+1:]...)
				break
			}
		}
		p.mu.Unlock()
		return goja.Undefined()
	})
	_ = obj.Set("toString", func(goja.FunctionCall) goja.Value { return r.vm.ToValue("[object MessagePort]") })
	_ = obj.Set("__goosieMessagePort", true)
	return obj
}

func validateTransferList(r *Runtime, transfers []goja.Value, self *messagePort) error {
	validated := make(map[*goja.Object]bool, len(transfers))
	for _, value := range transfers {
		obj, isObject := value.(*goja.Object)
		if !isObject || validated[obj] {
			return errors.New("invalid or duplicate MessagePort transfer")
		}
		validated[obj] = true
		port := messagePortFromObject(r.vm, value)
		if port == nil {
			if isArrayBufferObject(r.vm, obj) {
				buffer, ok := obj.Export().(goja.ArrayBuffer)
				if ok && !buffer.Detached() {
					continue
				}
				return errors.New("ArrayBuffer is detached or invalid")
			}
			if canvas := r.offscreenCanvases[obj]; canvas != nil && !canvas.detached {
				continue
			}
			if bitmap := r.imageBitmapObjects[obj]; bitmap != nil && !bitmap.closed {
				continue
			}
			return errors.New("object is not transferable")
		}
		if port == self || port.r != r {
			return errors.New("invalid MessagePort transfer")
		}
		port.mu.Lock()
		closed := port.closed
		port.mu.Unlock()
		if closed {
			return errors.New("MessagePort is already closed")
		}
	}
	return nil
}

func stageTransferList(source, destination *Runtime, transfers []goja.Value) (map[*goja.Object]goja.Value, error) {
	staged := make(map[*goja.Object]goja.Value, len(transfers))
	for _, transferValue := range transfers {
		transferObject, ok := transferValue.(*goja.Object)
		if !ok {
			continue
		}
		if isArrayBufferObject(source.vm, transferObject) {
			buffer, ok := transferObject.Export().(goja.ArrayBuffer)
			if !ok || buffer.Detached() {
				return nil, errors.New("ArrayBuffer is detached or invalid")
			}
			clonedBuffer, err := cloneArrayBufferToRuntime(source, destination, buffer)
			if err != nil {
				return nil, err
			}
			staged[transferObject] = clonedBuffer
			continue
		}
		if messagePortFromObject(source.vm, transferObject) != nil {
			stateValue := destination.vm.Get(messageChannelStateKey)
			if stateValue == nil || goja.IsUndefined(stateValue) || goja.IsNull(stateValue) {
				return nil, errors.New("target does not support MessagePort")
			}
			state, ok := stateValue.Export().(*messageChannelState)
			if !ok || state == nil {
				return nil, errors.New("target does not support MessagePort")
			}
			staged[transferObject] = destination.newMessagePort(state, &messagePortEndpoint{})
		}
	}
	return staged, nil
}

func moveTransferList(source, destination *Runtime, transfers []goja.Value, staged map[*goja.Object]goja.Value, fallbackState *messageChannelState) ([]*goja.Object, error) {
	moved := make([]*goja.Object, 0, len(transfers))
	seen := map[*goja.Object]bool{}
	for _, value := range transfers {
		port := messagePortFromObject(source.vm, value)
		obj, isObject := value.(*goja.Object)
		if !isObject || seen[obj] {
			return nil, errors.New("invalid or duplicate MessagePort transfer")
		}
		seen[obj] = true
		if port == nil {
			if isArrayBufferObject(source.vm, obj) {
				buffer, ok := obj.Export().(goja.ArrayBuffer)
				if !ok || buffer.Detached() {
					return nil, errors.New("ArrayBuffer is detached or invalid")
				}
				if !buffer.Detach() {
					return nil, errors.New("ArrayBuffer is detached or invalid")
				}
				continue
			}
			if canvas := source.offscreenCanvases[obj]; canvas != nil && !canvas.detached {
				canvas.detached = true
				canvas.context = nil
				canvas.contextObject = nil
				continue
			}
			if bitmap := source.imageBitmapObjects[obj]; bitmap != nil && !bitmap.closed {
				bitmap.closed = true
				bitmap.pixels = nil
				bitmap.width, bitmap.height = 0, 0
				continue
			}
			return nil, errors.New("object is not transferable")
		}
		if port.r != source {
			return nil, errors.New("MessagePort belongs to another runtime")
		}
		port.mu.Lock()
		if port.closed {
			port.mu.Unlock()
			return nil, errors.New("MessagePort is already closed")
		}
		endpoint := port.endpoint
		queue := append([]messagePortMessage(nil), port.queue...)
		started := port.started
		port.closed = true
		port.queue = nil
		port.mu.Unlock()
		var movedPort *goja.Object
		if stagedPort, ok := staged[obj].(*goja.Object); ok {
			movedPort = stagedPort
			newPort := messagePortFromObject(destination.vm, movedPort)
			if newPort != nil {
				newPort.endpoint = endpoint
				newPort.queue = queue
				newPort.started = started
				if endpoint != nil {
					endpoint.owner = weak.Make(newPort)
					runtime.AddCleanup(newPort, func(arg messagePortCleanupArg) {
						if arg.endpoint == nil || arg.endpoint.owner != arg.self {
							return
						}
						peer := arg.endpoint.peer
						if peer == nil {
							return
						}
						owner := peer.owner.Value()
						if owner == nil {
							return
						}
						owner.mu.Lock()
						if owner.closed || owner.endpoint != peer || peer.peer != arg.endpoint {
							owner.mu.Unlock()
							return
						}
						owner.endpoint.peer = nil
						owner.endpoint = nil
						owner.pendingClose = true
						owner.mu.Unlock()
					}, messagePortCleanupArg{self: weak.Make(newPort), endpoint: endpoint})
				}
			}
		} else {
			movedPort = source.newMessagePort(fallbackState, endpoint)
		}
		moved = append(moved, movedPort)
	}
	return moved, nil
}

func isArrayBufferObject(vm *goja.Runtime, obj *goja.Object) bool {
	if obj == nil {
		return false
	}
	ctor := vm.Get("ArrayBuffer")
	if ctor == nil || goja.IsUndefined(ctor) {
		return false
	}
	proto, ok := ctor.ToObject(vm).Get("prototype").(*goja.Object)
	if !ok {
		return false
	}
	for p := obj.Prototype(); p != nil; p = p.Prototype() {
		if p == proto {
			buffer, ok := obj.Export().(goja.ArrayBuffer)
			return ok && !buffer.Shared()
		}
	}
	return false
}

func transferList(vm *goja.Runtime, value goja.Value) []goja.Value {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return nil
	}
	if obj, ok := value.(*goja.Object); ok {
		if transfer := obj.Get("transfer"); transfer != nil && !goja.IsUndefined(transfer) {
			value = transfer
		}
	}
	obj := value.ToObject(vm)
	length := obj.Get("length")
	if length == nil || goja.IsUndefined(length) {
		return nil
	}
	n := int(length.ToInteger())
	if n < 0 || n > 10000 {
		panic(vm.NewTypeError("invalid transfer list"))
	}
	items := make([]goja.Value, n)
	for i := range items {
		items[i] = obj.Get(strconv.Itoa(i))
	}
	return items
}

func messagePortFromObject(vm *goja.Runtime, value goja.Value) *messagePort {
	obj, ok := value.(*goja.Object)
	if !ok || obj.Get("__goosieMessagePort") == nil {
		return nil
	}
	idValue := obj.Get("__goosieMessagePortID")
	if idValue == nil || goja.IsUndefined(idValue) || goja.IsNull(idValue) {
		return nil
	}
	id := idValue.ToInteger()
	state, _ := vm.Get(messageChannelStateKey).Export().(*messageChannelState)
	if state == nil {
		return nil
	}
	state.mu.Lock()
	entry := state.ports[id]
	state.mu.Unlock()
	if entry == (weak.Pointer[messagePort]{}) {
		return nil
	}
	return entry.Value()
}

func (r *Runtime) collectOrphanMessagePortsForTestGC() {
	state, _ := r.vm.Get(messageChannelStateKey).Export().(*messageChannelState)
	if state == nil {
		return
	}
	state.mu.Lock()
	ports := make([]*messagePort, 0, len(state.ports))
	for _, entry := range state.ports {
		if p := entry.Value(); p != nil {
			ports = append(ports, p)
		}
	}
	state.mu.Unlock()
	for _, p := range ports {
		p.mu.Lock()
		localEndpoint := p.endpoint
		entangled := !p.closed && localEndpoint != nil && localEndpoint.peer != nil
		orphan := entangled && !p.started && (p.onmessage == nil || goja.IsNull(p.onmessage) || goja.IsUndefined(p.onmessage)) && len(p.listeners) == 0 && len(p.closeListeners) == 0 && len(p.queue) == 0 && (p.onclose == nil || goja.IsNull(p.onclose) || goja.IsUndefined(p.onclose))
		p.mu.Unlock()
		if !orphan {
			continue
		}
		peerEndpoint := localEndpoint.peer
		if peerEndpoint == nil {
			continue
		}
		owner := peerEndpoint.owner.Value()
		if owner == nil {
			continue
		}
		owner.mu.Lock()
		waiting := owner.onclose != nil && !goja.IsNull(owner.onclose) && !goja.IsUndefined(owner.onclose)
		if !waiting {
			for range owner.closeListeners {
				waiting = true
				break
			}
		}
		if !waiting || owner.closed || owner.endpoint != peerEndpoint || peerEndpoint.peer != localEndpoint {
			owner.mu.Unlock()
			continue
		}
		owner.endpoint = nil
		peerEndpoint.peer = nil
		owner.pendingClose = true
		owner.mu.Unlock()
		p.mu.Lock()
		if p.endpoint == localEndpoint {
			p.endpoint = nil
			localEndpoint.peer = nil
			localEndpoint.owner = weak.Pointer[messagePort]{}
		}
		obj := p.obj
		p.mu.Unlock()
		if obj != nil {
			_ = obj.Set("__goosiePortOrphanCollected", true)
		}
	}
}

func (r *Runtime) DrainMessagePortEvents() {
	state, _ := r.vm.Get(messageChannelStateKey).Export().(*messageChannelState)
	if state == nil {
		return
	}
	state.mu.Lock()
	ports := make([]*messagePort, 0, len(state.ports))
	for id, entry := range state.ports {
		p := entry.Value()
		if p == nil {
			delete(state.ports, id)
			continue
		}
		ports = append(ports, p)
	}
	state.mu.Unlock()
	for _, p := range ports {
		p.mu.Lock()
		if !p.started && p.onmessage != nil && !goja.IsNull(p.onmessage) && !goja.IsUndefined(p.onmessage) {
			p.started = true
		}
		messages := []messagePortMessage(nil)
		if p.started && !p.closed {
			messages = append([]messagePortMessage(nil), p.queue...)
			p.queue = nil
		}
		handlers := append([]messagePortListener(nil), p.listeners...)
		closeHandlers := append([]messagePortListener(nil), p.closeListeners...)
		pendingClose := p.pendingClose
		p.pendingClose = false
		onclose := p.onclose
		p.mu.Unlock()
		for _, msg := range messages {
			portsArray := r.vm.NewArray()
			for i, port := range msg.ports {
				_ = portsArray.Set(strconv.Itoa(i), port)
			}
			init := r.vm.NewObject()
			_ = init.Set("data", msg.data)
			_ = init.Set("origin", "")
			_ = init.Set("lastEventId", "")
			_ = init.Set("ports", portsArray)
			event, err := r.vm.New(r.vm.Get("MessageEvent"), r.vm.ToValue("message"), init)
			if err != nil || event == nil {
				event = r.vm.NewObject()
				_ = event.Set("type", "message")
				_ = event.Set("data", msg.data)
				_ = event.Set("origin", "")
				_ = event.Set("lastEventId", "")
				_ = event.Set("source", goja.Null())
				_ = event.Set("ports", portsArray)
			}
			_ = event.Set("data", msg.data)
			_ = event.Set("isTrusted", true)
			_ = event.Set("target", p.obj)
			_ = event.Set("currentTarget", p.obj)
			_ = event.Set("eventPhase", 2)
			_ = event.Set("__timeStamp", float64(time.Now().UnixMilli()))
			_ = event.Set("__dispatching", true)
			_ = event.Set("__immediateStopped", false)
			_ = event.Set("__composedPath", r.vm.NewArray(p.obj))
			if msg.includeUserActivation {
				activation := r.vm.NewObject()
				_ = activation.Set("isActive", false)
				_ = activation.Set("hasBeenActive", false)
				_ = event.Set("userActivation", activation)
			} else {
				_ = event.Set("userActivation", goja.Null())
			}
			for _, listener := range handlers {
				if event.Get("__immediateStopped").ToBoolean() {
					break
				}
				if fn, ok := goja.AssertFunction(listener.callback); ok {
					_, _ = r.callBounded(func() (goja.Value, error) { return fn(p.obj, event) })
				} else if object, ok := listener.callback.(*goja.Object); ok {
					if fn, ok := goja.AssertFunction(object.Get("handleEvent")); ok {
						_, _ = r.callBounded(func() (goja.Value, error) { return fn(object, event) })
					}
				}
			}
			if !event.Get("__immediateStopped").ToBoolean() {
				p.mu.Lock()
				onmessage := p.onmessage
				p.mu.Unlock()
				if fn, ok := goja.AssertFunction(onmessage); ok {
					_, _ = r.callBounded(func() (goja.Value, error) { return fn(p.obj, event) })
				}
			}
			_ = event.Set("currentTarget", goja.Null())
			_ = event.Set("eventPhase", 0)
			_ = event.Set("__dispatching", false)
			_ = event.Set("__composedPath", r.vm.NewArray())
		}
		if pendingClose {
			event, err := r.vm.New(r.vm.Get("Event"), r.vm.ToValue("close"))
			if err != nil || event == nil {
				event = r.vm.NewObject()
				_ = event.Set("type", "close")
				_ = event.Set("bubbles", false)
				_ = event.Set("cancelable", false)
			}
			_ = event.Set("isTrusted", true)
			_ = event.Set("target", p.obj)
			_ = event.Set("currentTarget", p.obj)
			_ = event.Set("eventPhase", 2)
			_ = event.Set("__dispatching", true)
			_ = event.Set("__immediateStopped", false)
			_ = event.Set("__composedPath", r.vm.NewArray(p.obj))
			for _, listener := range closeHandlers {
				if event.Get("__immediateStopped").ToBoolean() {
					break
				}
				if fn, ok := goja.AssertFunction(listener.callback); ok {
					_, _ = r.callBounded(func() (goja.Value, error) { return fn(p.obj, event) })
				} else if object, ok := listener.callback.(*goja.Object); ok {
					if fn, ok := goja.AssertFunction(object.Get("handleEvent")); ok {
						_, _ = r.callBounded(func() (goja.Value, error) { return fn(object, event) })
					}
				}
			}
			if !event.Get("__immediateStopped").ToBoolean() {
				if fn, ok := goja.AssertFunction(onclose); ok {
					_, _ = r.callBounded(func() (goja.Value, error) { return fn(p.obj, event) })
				}
			}
			_ = event.Set("currentTarget", goja.Null())
			_ = event.Set("eventPhase", 0)
			_ = event.Set("__dispatching", false)
			_ = event.Set("__composedPath", r.vm.NewArray())
		}
	}
}
