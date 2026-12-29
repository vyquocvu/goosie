package js

import (
	"errors"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) encodingError(msg string) goja.Value {
	e := r.vm.NewGoError(errors.New(msg))
	_ = e.Set("name", "EncodingError")
	return e
}

func eventHandlerListenerType(typ string) string {
	switch typ {
	case "webkitanimationend":
		return "webkitAnimationEnd"
	case "webkitanimationiteration":
		return "webkitAnimationIteration"
	case "webkitanimationstart":
		return "webkitAnimationStart"
	case "webkittransitionend":
		return "webkitTransitionEnd"
	}
	return typ
}

func (r *Runtime) installEventHandler(p *goja.Object, typ string) {
	_ = p.DefineAccessorProperty("on"+typ, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Null()
		}
		if (node.Data == "body" || node.Data == "frameset") && windowReflectingBodyEventHandler(typ) {
			if !r.nodeHasBrowsingContext(node) {
				return goja.Null()
			}
			return r.vm.Get("window").ToObject(r.vm).Get("on" + typ)
		}
		if hs := r.onHandlers[node]; hs != nil {
			if h := hs[typ]; h != nil && h.hasContent && !h.compiled {
				r.compileContentEventHandler(node, typ, h)
				if h.fn != nil {
					return h.fn
				}
			}
			if h := hs[typ]; h != nil && h.fn != nil {
				return h.fn
			}
		}
		return goja.Null()
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		if (node.Data == "body" || node.Data == "frameset") && windowReflectingBodyEventHandler(typ) {
			if r.nodeHasBrowsingContext(node) {
				_ = r.vm.Get("window").ToObject(r.vm).Set("on"+typ, call.Argument(0))
			}
			return goja.Undefined()
		}
		hs := r.onHandlers[node]
		if hs == nil {
			hs = make(map[string]*jsEventHandler)
			r.onHandlers[node] = hs
		}
		h := hs[typ]
		if h == nil {
			h = &jsEventHandler{key: node}
			hs[typ] = h
		}
		v := call.Argument(0)
		_, callable := goja.AssertFunction(v)
		if goja.IsNull(v) || goja.IsUndefined(v) || !callable {
			h.fn = nil
			h.realm = nil
			h.hasContent = false
			h.compiled = true
			if h.registered {
				dom.RemoveEventListenerByKey(node, eventHandlerListenerType(typ), h.key, false)
				h.registered = false
			}
			return goja.Undefined()
		}
		h.fn = v
		if object, ok := v.(*goja.Object); ok {
			if realm := r.iframeImportedFunctionRealms[object]; realm != nil {
				h.realm = realm
			} else {
				h.realm = r.runtimeForFunctionObject(object)
			}
		} else {
			h.realm = r
		}
		h.hasContent = false
		h.compiled = true
		r.activateEventHandler(node, typ, h)
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func windowReflectingBodyEventHandler(typ string) bool {
	switch typ {
	case "blur", "error", "focus", "load", "resize", "scroll":
		return true
	}
	for _, candidate := range windowEventHandlerTypes {
		if typ == candidate {
			return true
		}
	}
	return false
}

func (r *Runtime) activateEventHandler(node *dom.Node, typ string, h *jsEventHandler) {
	if node == nil || h == nil || h.registered {
		return
	}
	h.registered = true
	key := h.key
	dom.AddEventListenerWithKey(node, eventHandlerListenerType(typ), func(e *dom.Event) {
		state := r.onHandlers[key]
		if state == nil {
			return
		}
		handler := state[typ]
		if handler == nil {
			return
		}
		if handler.realm != nil && !handler.realm.isFullyActiveBrowsingContext() {
			return
		}
		if handler.hasContent && !handler.compiled {
			r.compileContentEventHandler(key, typ, handler)
		}
		if handler.fn == nil {
			return
		}
		fn, ok := goja.AssertFunction(handler.fn)
		if !ok {
			return
		}
		eventObj := r.wrapEvent(e)
		var result goja.Value
		var err error
		r.withCurrentEventOnNode(eventObj, node, func() { result, err = fn(r.wrapNode(key), eventObj) })
		if err == nil && result != nil {
			if value, ok := result.Export().(bool); ok && !value {
				e.PreventDefault()
			}
		}
	}, false, key)
}

func (r *Runtime) syncEventHandlerContentAttribute(node *dom.Node, name string, value string, present bool) {
	if node == nil || node.Type != dom.NodeElement || node.Namespace != dom.NSHTML || !r.nodeHasBrowsingContext(node) || r.opts.ScriptingDisabled {
		return
	}
	lower := strings.ToLower(name)
	if !strings.HasPrefix(lower, "on") || len(lower) <= 2 {
		return
	}
	typ := lower[2:]
	known := false
	for _, candidate := range globalEventHandlerTypes {
		if typ == candidate {
			known = true
			break
		}
	}
	if !known {
		return
	}
	if typ == "webkitanimationend" {
		typ = "webkitAnimationEnd"
	} else if typ == "webkitanimationiteration" {
		typ = "webkitAnimationIteration"
	} else if typ == "webkitanimationstart" {
		typ = "webkitAnimationStart"
	} else if typ == "webkittransitionend" {
		typ = "webkitTransitionEnd"
	}
	if node.Data == "body" || node.Data == "frameset" {
		reflected := typ == "blur" || typ == "error" || typ == "focus" || typ == "load" || typ == "resize" || typ == "scroll"
		if !reflected {
			for _, candidate := range windowEventHandlerTypes {
				if typ == candidate {
					reflected = true
					break
				}
			}
		}
		if reflected {
			r.syncWindowContentEventHandler(node, typ, value, present)
			return
		}
	}
	hs := r.onHandlers[node]
	if hs == nil {
		hs = make(map[string]*jsEventHandler)
		r.onHandlers[node] = hs
	}
	h := hs[typ]
	if h == nil {
		h = &jsEventHandler{key: node}
		hs[typ] = h
	}
	if !present {
		h.fn, h.realm, h.content, h.hasContent, h.compiled = nil, nil, "", false, true
		if h.registered {
			dom.RemoveEventListenerByKey(node, typ, h.key, false)
			h.registered = false
		}
		return
	}
	h.fn, h.realm, h.content, h.hasContent, h.compiled = nil, r, value, true, false
	r.activateEventHandler(node, typ, h)
}

func (r *Runtime) nodeHasBrowsingContext(node *dom.Node) bool {
	if node == nil || r.domDoc == nil {
		return false
	}
	if node.Doc != nil {
		if node.Doc == r.domDoc {
			return true
		}
		frame := r.iframeForDocument(node.Doc)
		return frame != nil && r.iframeDocuments[frame] == node.Doc && frame.IsConnected()
	}
	for current := node; current != nil; current = current.Parent {
		if current.Type == dom.NodeDocument {
			return current == &r.domDoc.Node
		}
	}
	return false
}

func (r *Runtime) compileContentEventHandler(node *dom.Node, typ string, h *jsEventHandler) {
	if h == nil || h.compiled || !h.hasContent {
		return
	}
	h.compiled = true
	if r.opts.ScriptingDisabled || (r.opts.CSP != nil && !r.opts.CSP.AllowsInlineScript()) {
		return
	}
	params := "event"
	if node != nil && (node.Data == "body" || node.Data == "frameset") && typ == "error" {
		params = "event, source, lineno, colno, error"
	}
	source := "(function on" + typ + "(" + params + ") {\n" + h.content + "\n})"
	program, err := goja.Compile(r.opts.URL+"#event-handler", source, false)
	if err != nil {
		return
	}
	value, err := r.vm.RunProgram(program)
	if err != nil {
		return
	}
	if _, ok := goja.AssertFunction(value); ok {
		h.fn = value
		h.realm = r
	}
}

type jsEventHandler struct {
	fn         goja.Value
	realm      *Runtime
	registered bool
	key        *dom.Node
	content    string
	hasContent bool
	compiled   bool
}

var globalEventHandlerTypes = []string{
	"abort", "auxclick", "beforeinput", "beforematch", "beforetoggle", "blur",
	"cancel", "canplay", "canplaythrough", "change", "click", "close", "command",
	"contextlost", "contextmenu", "contextrestored", "copy", "cuechange", "cut",
	"dblclick", "drag", "dragend", "dragenter", "dragleave", "dragover", "dragstart",
	"drop", "durationchange", "emptied", "ended", "error", "focus", "formdata",
	"gotpointercapture", "input", "invalid", "keydown", "keypress", "keyup", "load", "loadeddata",
	"loadedmetadata", "loadstart", "lostpointercapture", "mousedown", "mouseenter", "mouseleave", "mousemove",
	"mouseout", "mouseover", "mouseup", "paste", "pause", "play", "playing",
	"pointercancel", "pointerdown", "pointerenter", "pointerleave", "pointermove", "pointerout",
	"pointerover", "pointerup", "progress",
	"ratechange", "reset", "resize", "scroll", "scrollend", "scrollsnapchange", "scrollsnapchanging", "securitypolicyviolation",
	"seeked", "seeking", "select", "slotchange", "stalled", "submit", "suspend",
	"timeupdate", "toggle", "touchcancel", "touchend", "touchmove", "touchstart",
	"volumechange", "waiting", "webkitanimationend",
	"webkitanimationiteration", "webkitanimationstart", "webkittransitionend", "wheel",
	"animationcancel", "animationend", "animationiteration", "animationstart",
	"transitioncancel", "transitionend", "transitionrun", "transitionstart",
}

var windowEventHandlerTypes = []string{
	"afterprint", "beforeprint", "beforeunload", "hashchange", "languagechange", "message",
	"messageerror", "offline", "online", "pagehide", "pagereveal", "pageshow", "pageswap",
	"popstate", "rejectionhandled", "storage", "unhandledrejection", "unload",
}

func (r *Runtime) installGlobalEventHandlerAttributes() {
	for _, typ := range globalEventHandlerTypes {
		r.installEventHandler(r.htmlElementProto, typ)
		r.installEventHandler(r.svgElementProto, typ)
		r.installEventHandler(r.documentProto, typ)
	}
	r.installEventHandler(r.documentProto, "readystatechange")
	r.installEventHandler(r.documentProto, "visibilitychange")
}
