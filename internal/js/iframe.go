package js

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

type iframePendingListener struct {
	typ      string
	callback goja.Value
	capture  bool
}

type iframeFormRequest struct {
	url         string
	contentType string
	body        []byte
}

func (r *Runtime) SetIFrameLoader(loader func(string) (*dom.Document, error)) {
	if loader == nil {
		r.iframeLoader = nil
		return
	}
	r.iframeLoader = func(_, src string) (*dom.Document, error) { return loader(src) }
}

func (r *Runtime) SetIFrameLoaderWithBase(loader func(base, src string) (*dom.Document, error)) {
	r.iframeLoader = loader
}

func (r *Runtime) SetIFrameFormSubmitter(submit func(base, target, contentType string, body []byte) (*dom.Document, error)) {
	r.iframeFormSubmitter = submit
}

func (r *Runtime) SetIFrameScriptFetcher(fetcher func(base, src string) ([]byte, error)) {
	r.iframeScriptFetcher = fetcher
}

func (r *Runtime) SetDynamicScriptFetcher(fetcher func(base, src string) ([]byte, error)) {
	r.dynamicScriptFetcher = fetcher
}

func (r *Runtime) SetIFrameModuleRunner(run func(runtime *Runtime, doc *dom.Document, documentURL string)) {
	r.iframeModuleRunner = run
}

func (r *Runtime) ownerDocumentHasBrowsingContext(doc *dom.Document) bool {
	seen := make(map[*dom.Document]bool)
	for r != nil && doc != nil {
		if doc == r.domDoc {
			return true
		}
		if seen[doc] {
			return false
		}
		seen[doc] = true
		frame := r.iframeForDocument(doc)
		if frame == nil || frame.Doc == nil || frame.Doc == doc {
			return false
		}
		doc = frame.Doc
	}
	return false
}

func (r *Runtime) installIFrameInterface(p *goja.Object) {
	r.installStringReflection(p, "name", "name")
	contentDocument := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		frame := r.getNode(call.This)
		if frame == nil || frame.Data != "iframe" || r.domDoc == nil {
			return goja.Null()
		}
		if !r.ownerDocumentHasBrowsingContext(frame.Doc) {
			return goja.Null()
		}
		if !r.iframeIsSameOrigin(frame) {
			return goja.Null()
		}
		return r.wrapIFrameDocument(frame)
	})
	_ = p.DefineAccessorProperty("contentDocument", contentDocument, goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)

	contentWindow := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		frame := r.getNode(call.This)
		if frame == nil || frame.Data != "iframe" || r.domDoc == nil {
			return goja.Null()
		}
		if !r.ownerDocumentHasBrowsingContext(frame.Doc) {
			return goja.Null()
		}
		if !frame.IsConnected() {
			if r.iframeConnectedContexts[frame] {
				return goja.Null()
			}
			return goja.Null()
		}
		if !r.iframeConnectedContexts[frame] && !frame.BrowsingContextCreated {
			return goja.Null()
		}
		return r.iframeWindow(frame)
	})
	_ = p.DefineAccessorProperty("contentWindow", contentWindow, goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	r.installURLReflection(p, "src", "src")
	_ = p.DefineAccessorProperty("sandbox", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		frame := r.getNode(call.This)
		if frame == nil || frame.Data != "iframe" {
			return goja.Undefined()
		}
		return r.tokenListObject(frame, "sandbox")
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		frame := r.getNode(call.This)
		if frame == nil || frame.Data != "iframe" {
			return goja.Undefined()
		}
		frame.SetAttribute("sandbox", call.Argument(0).String())
		r.notifyMutation()
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	srcdocGetter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		frame := r.getNode(call.This)
		if frame == nil || frame.Data != "iframe" || !frame.HasAttribute("srcdoc") {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(frame.GetAttribute("srcdoc"))
	})
	srcdocSetter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		frame := r.getNode(call.This)
		if frame == nil || frame.Data != "iframe" {
			return goja.Undefined()
		}
		frame.SetAttribute("srcdoc", call.Argument(0).String())
		r.notifyMutation()
		if r.nodeIsLive(frame) {
			r.queueIFrameLoad(frame)
		}
		return goja.Undefined()
	})
	_ = p.DefineAccessorProperty("srcdoc", srcdocGetter, srcdocSetter, goja.FLAG_TRUE, goja.FLAG_TRUE)
	r.installEventHandler(p, "load")
	r.installEventHandler(p, "error")
}

func (r *Runtime) childFrameNodes(frame *dom.Node) []*dom.Node {
	doc := r.iframeDocument(frame)
	if doc == nil {
		return nil
	}
	var frames []*dom.Node
	var walk func(*dom.Node)
	walk = func(node *dom.Node) {
		if node == nil {
			return
		}
		if node.Element() && node.Namespace == dom.NSHTML && (node.Data == "iframe" || node.Data == "frame") && node.BrowsingContextCreated {
			frames = append(frames, node)
		}
		if node.Element() && node.ShadowRoot != nil {
			for child := node.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(&doc.Node)
	return frames
}

func numericWindowIndex(property string) (int, bool) {
	if property == "" {
		return 0, false
	}
	for _, ch := range property {
		if ch < '0' || ch > '9' {
			return 0, false
		}
	}
	if len(property) > 1 && property[0] == '0' {
		return 0, false
	}
	index, err := strconv.Atoi(property)
	if err != nil {
		return 0, false
	}
	return index, true
}

func (r *Runtime) installFrameContentAccessors(p *goja.Object) {
	_ = p.DefineAccessorProperty("contentWindow", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		frame := r.getNode(call.This)
		if frame == nil || frame.Data != "frame" {
			return goja.Null()
		}
		if !r.ownerDocumentHasBrowsingContext(frame.Doc) {
			return goja.Null()
		}
		if !frame.IsConnected() || !frame.BrowsingContextCreated {
			return goja.Null()
		}
		return r.iframeWindow(frame)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = p.DefineAccessorProperty("contentDocument", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		frame := r.getNode(call.This)
		if frame == nil || frame.Data != "frame" {
			return goja.Null()
		}
		if !r.ownerDocumentHasBrowsingContext(frame.Doc) {
			return goja.Null()
		}
		if !frame.IsConnected() || !frame.BrowsingContextCreated {
			return goja.Null()
		}
		if !r.iframeIsSameOrigin(frame) {
			return goja.Null()
		}
		return r.wrapIFrameDocument(frame)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) iframeIsSameOrigin(frame *dom.Node) bool {
	if frame == nil {
		return false
	}
	target := r.iframeLocations[frame]
	if target == "" || target == "about:blank" || target == "about:srcdoc" {
		return true
	}
	targetURL, err := url.Parse(target)
	if err != nil || (targetURL.Scheme != "http" && targetURL.Scheme != "https") {
		return true
	}
	if child := r.iframeChildRuntimes[frame]; child != nil {
		return sameOriginDomain(r, child)
	}
	if r.documentDomains[r.domDoc] != "" {
		return false
	}
	base := r.documentURL()
	if base == nil || (base.Scheme != "http" && base.Scheme != "https") {
		return false
	}
	return strings.EqualFold(base.Scheme, targetURL.Scheme) &&
		strings.EqualFold(base.Hostname(), targetURL.Hostname()) && originPort(base) == originPort(targetURL)
}

func sameOriginDomain(a, b *Runtime) bool {
	if a == nil || b == nil {
		return false
	}
	urlA, urlB := a.documentURL(), b.documentURL()
	if urlA == nil || urlB == nil || urlA.Hostname() == "" || urlB.Hostname() == "" {
		return false
	}
	domainA := a.documentDomains[a.domDoc]
	domainB := b.documentDomains[b.domDoc]
	if domainA != "" || domainB != "" {
		return domainA != "" && domainB != "" &&
			strings.EqualFold(urlA.Scheme, urlB.Scheme) && domainA == domainB
	}
	return strings.EqualFold(urlA.Scheme, urlB.Scheme) &&
		strings.EqualFold(urlA.Hostname(), urlB.Hostname()) && originPort(urlA) == originPort(urlB)
}

func originPort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}

func (r *Runtime) iframeDocument(frame *dom.Node) *dom.Document {
	if r.iframeDocuments == nil {
		r.iframeDocuments = make(map[*dom.Node]*dom.Document)
	}
	if doc := r.iframeDocuments[frame]; doc != nil {
		return doc
	}
	doc, err := dom.ParseBounded(`<!doctype html><html><head></head><body></body></html>`, dom.ParseLimits{
		Nodes: 64, Depth: 16, Attributes: 32, AttributeBytes: 1024,
	})
	if err != nil {
		return nil
	}
	r.iframeDocuments[frame] = doc
	return doc
}

func (r *Runtime) iframeWindow(frame *dom.Node) goja.Value {
	if r != nil && frame != nil && r.ownerDocumentHasBrowsingContext(frame.Doc) {
		if owner := r.runtimeForDocument(frame.Doc); owner != nil && owner != r {
			return owner.iframeWindow(frame)
		}
	}
	if r.iframeWindows == nil {
		r.iframeWindows = make(map[*dom.Node]*goja.Object)
	}
	if win := r.iframeWindows[frame]; win != nil {
		return win
	}
	win := r.vm.NewObject()
	_ = win.Set("close", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if r.iframeOpenedContexts[frame] {
			r.closeIFrameContext(frame)
		}
		return goja.Undefined()
	}))
	_ = win.DefineAccessorProperty("closed", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(r.iframeClosedContexts[frame])
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = win.Set("focus", r.vm.ToValue(func(goja.FunctionCall) goja.Value { return goja.Undefined() }))
	_ = win.Set("blur", r.vm.ToValue(func(goja.FunctionCall) goja.Value { return goja.Undefined() }))
	r.installWindowDialogAndFind(win, func() *dom.Document { return r.iframeDocument(frame) })
	if r.iframeRegistries == nil {
		r.iframeRegistries = make(map[*dom.Node]*CustomElementRegistry)
	}
	doc := r.iframeDocument(frame)
	registry, customElements := r.newCustomElementRegistry(r.vm.Get("CustomElementRegistry").(*goja.Object))
	registry.document = doc
	r.iframeRegistries[frame] = registry
	_ = win.Set("window", win)
	_ = win.Set("self", win)
	_ = win.Set("console", r.newConsole())
	_ = win.DefineAccessorProperty("event", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if child := r.iframeChildRuntimes[frame]; child != nil {
			value := child.legacyWindowEvent
			if value == nil {
				return goja.Undefined()
			}
			return r.importChildValue(child, value, make(map[*goja.Object]*goja.Object), 0)
		}
		if pending := r.iframeWindowWrites[frame]; pending != nil {
			if value, exists := pending["event"]; exists {
				return value
			}
		}
		return goja.Undefined()
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		value := call.Argument(0)
		if child := r.iframeChildRuntimes[frame]; child != nil {
			child.legacyWindowEvent = child.importParentValue(r, value)
		} else {
			if r.iframeWindowWrites == nil {
				r.iframeWindowWrites = make(map[*dom.Node]map[string]goja.Value)
			}
			if r.iframeWindowWrites[frame] == nil {
				r.iframeWindowWrites[frame] = make(map[string]goja.Value)
			}
			r.iframeWindowWrites[frame]["event"] = value
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = win.Set("parent", r.vm.GlobalObject())
	_ = win.Set("top", r.vm.GlobalObject())
	_ = win.Set("opener", goja.Null())
	_ = win.Set("frameElement", r.wrapNode(frame))
	_ = win.Set("document", r.wrapDetachedDocumentWithRegistry(doc, registry))
	_ = win.Set("HTMLElement", r.vm.Get("HTMLElement"))
	_ = win.Set("DOMException", r.vm.Get("DOMException"))
	_ = win.Set("TypeError", r.vm.Get("TypeError"))
	_ = win.Set("Node", r.vm.Get("Node"))
	_ = win.Set("Element", r.vm.Get("Element"))
	_ = win.Set("CustomElementRegistry", r.vm.Get("CustomElementRegistry"))
	_ = win.Set("Window", r.vm.Get("Window"))
	if eventCtor := r.vm.Get("Event"); eventCtor != nil && !goja.IsUndefined(eventCtor) {
		_ = win.Set("Event", eventCtor)
	}
	if windowConstructor := r.iframeInterfaceConstructor(frame, "Window"); windowConstructor != nil && !goja.IsUndefined(windowConstructor) {
		if constructorObject, ok := windowConstructor.(*goja.Object); ok {
			if windowPrototype, ok := constructorObject.Get("prototype").(*goja.Object); ok && windowPrototype != nil {
				_ = win.SetPrototype(windowPrototype)
			}
		}
	}
	_ = win.Set("customElements", customElements)
	location := r.vm.NewObject()
	locationHref := func() string {
		if href := r.iframeLocations[frame]; href != "" {
			return href
		}
		return "about:blank"
	}
	_ = location.DefineDataProperty("toString", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(locationHref())
	}), goja.FLAG_TRUE, goja.FLAG_FALSE, goja.FLAG_TRUE)
	locationURL := func() *url.URL {
		parsed, err := url.Parse(locationHref())
		if err != nil {
			return nil
		}
		return parsed
	}
	_ = location.DefineAccessorProperty("href", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(locationHref())
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.iframeLocationNavigate(frame, NavigationAssign, call)
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = location.Set("assign", func(call goja.FunctionCall) goja.Value {
		return r.iframeLocationNavigate(frame, NavigationAssign, call)
	})
	_ = location.Set("replace", func(call goja.FunctionCall) goja.Value {
		return r.iframeLocationNavigate(frame, NavigationReplace, call)
	})
	_ = location.Set("reload", func(call goja.FunctionCall) goja.Value {
		return r.iframeLocationNavigate(frame, NavigationReload, call)
	})
	_ = location.DefineAccessorProperty("search", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		parsed, err := url.Parse(locationHref())
		if err != nil || parsed.RawQuery == "" {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue("?" + parsed.RawQuery)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	for property, part := range map[string]func(*url.URL) string{
		"protocol": func(u *url.URL) string {
			if u == nil || u.Scheme == "" {
				return ""
			}
			return u.Scheme + ":"
		},
		"host": func(u *url.URL) string {
			if u == nil {
				return ""
			}
			return u.Host
		},
		"hostname": func(u *url.URL) string {
			if u == nil {
				return ""
			}
			return u.Hostname()
		},
		"port": func(u *url.URL) string {
			if u == nil {
				return ""
			}
			return u.Port()
		},
		"pathname": func(u *url.URL) string {
			if u == nil {
				return ""
			}
			return u.EscapedPath()
		},
		"hash": func(u *url.URL) string {
			if u == nil || u.Fragment == "" {
				return ""
			}
			return "#" + u.EscapedFragment()
		},
		"origin": func(u *url.URL) string {
			if u == nil || u.Scheme == "" || u.Host == "" {
				return "null"
			}
			return u.Scheme + "://" + u.Host
		},
	} {
		getter := r.vm.ToValue(func(goja.FunctionCall) goja.Value {
			return r.vm.ToValue(part(locationURL()))
		})
		_ = location.DefineAccessorProperty(property, getter, goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	}
	_ = win.Set("location", location)
	_ = win.Set("getComputedStyle", r.nativeNamedFunction("getComputedStyle", "getComputedStyle", 1, r.jsGetComputedStyle))
	_ = win.Set("getSelection", r.nativeNamedFunction("getSelection", "getSelection", 0, func(goja.FunctionCall) goja.Value {
		return r.wrapSelection(r.selectionForDocument(doc))
	}))
	_ = win.Set("open", func(call goja.FunctionCall) goja.Value {
		if child := r.iframeChildRuntimes[frame]; child != nil {
			opened := child.openWindowCall(call)
			return r.importChildValue(child, opened, make(map[*goja.Object]*goja.Object), 0)
		}
		return r.iframeWindowOpenCall(frame, call)
	})
	var proxyValue *goja.Object
	r.installDOMParserConstructor(win, func() (*dom.Document, string) {
		document := r.iframeDocument(frame)
		if child := r.iframeChildRuntimes[frame]; child != nil {
			if child.domDoc == document {
				if childURL := child.documentURL(); childURL != nil {
					return document, childURL.String()
				}
			}
		}
		return document, locationHref()
	})
	_ = win.Set("postMessage", func(call goja.FunctionCall) goja.Value {
		child := r.iframeChildRuntimes[frame]
		if child == nil {
			return goja.Undefined()
		}
		return r.postMessageAcross(call, child, child.iframeParentWindow)
	})
	_ = win.Set("addEventListener", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 || goja.IsNull(call.Argument(1)) || goja.IsUndefined(call.Argument(1)) {
			return goja.Undefined()
		}
		capture := len(call.Arguments) > 2 && call.Argument(2).ToBoolean()
		r.addIFrameWindowListener(frame, call.Argument(0).String(), call.Argument(1), capture)
		return goja.Undefined()
	})
	_ = win.Set("removeEventListener", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			return goja.Undefined()
		}
		r.removeIFrameWindowListener(frame, call.Argument(0).String(), call.Argument(1))
		return goja.Undefined()
	})
	_ = win.Set("dispatchEvent", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'dispatchEvent': 1 argument required"))
		}
		child := r.iframeChildRuntimes[frame]
		if child == nil {
			child = r.ensureIFrameInitialRuntime(frame, locationHref())
		}
		if child == nil {
			return r.vm.ToValue(false)
		}
		result := child.jsWindowDispatchEvent(goja.FunctionCall{
			This:      child.vm.GlobalObject(),
			Arguments: []goja.Value{child.importParentValue(r, call.Argument(0))},
		})
		return child.importParentValue(r, result)
	})
	_ = win.DefineAccessorProperty("onmessage", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if value, ok := r.iframePendingOnMsg[frame]; ok {
			return value
		}
		child := r.iframeChildRuntimes[frame]
		if child == nil {
			return goja.Null()
		}
		return r.importChildValue(child, child.vm.Get("onmessage"), make(map[*goja.Object]*goja.Object), 0)
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if r.iframePendingOnMsg == nil {
			r.iframePendingOnMsg = make(map[*dom.Node]goja.Value)
		}
		value := call.Argument(0)
		if goja.IsNull(value) || goja.IsUndefined(value) {
			delete(r.iframePendingOnMsg, frame)
		} else {
			r.iframePendingOnMsg[frame] = value
		}
		child := r.iframeChildRuntimes[frame]
		if child != nil {
			_ = child.vm.Set("onmessage", child.importParentValue(r, value))
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	functionConstructor := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		child := r.ensureIFrameInitialRuntime(frame, locationHref())
		if child == nil {
			panic(r.vm.NewTypeError("The iframe Function constructor is unavailable"))
		}
		constructor, ok := goja.AssertConstructor(child.vm.Get("Function"))
		if !ok {
			panic(r.vm.NewTypeError("The iframe Function constructor is unavailable"))
		}
		args := make([]goja.Value, len(call.Arguments))
		for i, arg := range call.Arguments {
			args[i] = child.vm.ToValue(arg.String())
		}
		function, err := constructor(nil, args...)
		if err != nil {
			panic(r.importCrossRealmException(child, err))
		}
		imported := r.importChildValue(child, function, make(map[*goja.Object]*goja.Object), 0)
		return imported.ToObject(r.vm)
	}).(*goja.Object)
	_ = win.Set("Function", functionConstructor)
	r.iframeWindowTargets[frame] = win
	proxy := r.vm.NewProxy(win, &goja.ProxyTrapConfig{
		Get: func(target *goja.Object, property string, _ goja.Value) goja.Value {
			if !r.iframeIsSameOrigin(frame) {
				if value, ok := r.crossOriginWindowValue(frame, proxyValue, target, property); ok {
					return value
				}
				panic(r.domError("SecurityError", "Blocked a cross-origin Window property access"))
			}
			r.syncIFrameGlobalsIfDirty(frame)
			if property == "length" {
				return r.vm.ToValue(len(r.childFrameNodes(frame)))
			}
			if index, isIndex := numericWindowIndex(property); isIndex {
				frames := r.childFrameNodes(frame)
				if index < len(frames) {
					target := frames[index]
					win := r.iframeWindow(target)
					if owner := r.runtimeForDocument(target.Doc); owner != nil && owner != r {
						if winObject, ok := win.(*goja.Object); ok && winObject != nil {
							return r.importChildValue(owner, winObject, make(map[*goja.Object]*goja.Object), 0)
						}
					}
					return win
				}
				return goja.Undefined()
			}
			child := r.iframeChildRuntimes[frame]
			if child == nil && property == "Node" {
				child = r.ensureIFrameInitialRuntime(frame, locationHref())
			}
			if child == nil && property != "Node" && r.hasInterface(property) {
				if existing := target.Get(property); existing != nil && !goja.IsUndefined(existing) {
					return r.iframeInterfaceConstructor(frame, property)
				}
			}
			if child == nil && property == "Proxy" {
				return r.iframeProxyConstructor(frame)
			}
			if property == "navigator" {
				if child := r.iframeChildRuntimes[frame]; child != nil {
					return r.iframeNavigator(frame, child)
				}
			}
			if writes := r.iframeWindowWrites[frame]; writes != nil {
				if value, exists := writes[property]; exists {
					if value != nil && !goja.IsUndefined(value) {
						return value
					}
					if child := r.iframeChildRuntimes[frame]; child != nil {
						childValue := child.vm.GlobalObject().Get(property)
						if childValue != nil && !goja.IsUndefined(childValue) {
							return r.importChildValue(child, childValue, make(map[*goja.Object]*goja.Object), 0)
						}
					}
					return value
				}
			}
			if child != nil {
				if property == "document" {
					if document := child.vm.Get("document"); document != nil && !goja.IsUndefined(document) {
						return r.wrapIFrameDocument(frame)
					}
				}
				if property == "customElements" || property == "CustomElementRegistry" || property == "DOMException" || property == "TypeError" || r.hasInterface(property) {
					if childValue := child.vm.GlobalObject().Get(property); childValue != nil && !goja.IsUndefined(childValue) {
						return r.importChildValue(child, childValue, make(map[*goja.Object]*goja.Object), 0)
					}
				}
			}
			value := target.Get(property)
			if value == nil || goja.IsUndefined(value) {
				child = r.iframeChildRuntimes[frame]
				if child == nil && (iframeRealmIntrinsic(property) || property == "BroadcastChannel" || property == "customElements" || r.hasInterface(property) && !r.iframeRegistryHasDefinitions(frame)) {
					child = r.ensureIFrameInitialRuntime(frame, locationHref())
				}
				if child != nil {
					childValue := child.vm.GlobalObject().Get(property)
					if (childValue == nil || goja.IsUndefined(childValue)) && r.hasInterface(property) {
						child.ensureHTMLInterfaceConstructor(property)
						childValue = child.vm.GlobalObject().Get(property)
					}
					if childValue != nil && !goja.IsUndefined(childValue) {
						return r.importChildValue(child, childValue, make(map[*goja.Object]*goja.Object), 0)
					}
				}
				r.ensureHTMLInterfaceConstructor(property)
				if constructor := r.ifaceCtors[property]; constructor != nil {
					return r.iframeInterfaceConstructor(frame, property)
				}
			}
			return value
		},
		GetSym: func(target *goja.Object, symbol *goja.Symbol, _ goja.Value) goja.Value {
			if !r.iframeIsSameOrigin(frame) {
				if r.isCrossOriginWindowSymbol(symbol) {
					return goja.Undefined()
				}
				panic(r.domError("SecurityError", "Blocked a cross-origin Window symbol access"))
			}
			return target.GetSymbol(symbol)
		},
		Set: func(target *goja.Object, property string, assigned goja.Value, _ goja.Value) bool {
			if !r.iframeIsSameOrigin(frame) {
				if property == "location" {
					r.navigateIFrameLocation(frame, assigned.String())
					return true
				}
				panic(r.domError("SecurityError", "Blocked a cross-origin Window property assignment"))
			}
			if err := target.Set(property, assigned); err != nil {
				return false
			}
			switch property {
			case "window", "self", "document", "parent", "top", "frameElement", "location":
				return true
			}
			if r.iframeWindowWrites == nil {
				r.iframeWindowWrites = make(map[*dom.Node]map[string]goja.Value)
			}
			if r.iframeWindowWrites[frame] == nil {
				r.iframeWindowWrites[frame] = make(map[string]goja.Value)
			}
			r.iframeWindowWrites[frame][property] = assigned
			if child := r.iframeChildRuntimes[frame]; child != nil {
				childValue := child.importParentValue(r, assigned)
				if err := child.vm.Set(property, childValue); err != nil {
					return false
				}
				if childWindow, ok := child.vm.Get("window").(*goja.Object); ok {
					_ = childWindow.Set(property, childValue)
				}
			}
			return true
		},
		SetSym: func(target *goja.Object, symbol *goja.Symbol, assigned goja.Value, _ goja.Value) bool {
			if !r.iframeIsSameOrigin(frame) {
				panic(r.domError("SecurityError", "Blocked a cross-origin Window symbol assignment"))
			}
			return target.SetSymbol(symbol, assigned) == nil
		},
		Has: func(target *goja.Object, property string) bool {
			if !r.iframeIsSameOrigin(frame) {
				if _, ok := r.crossOriginWindowValue(frame, proxyValue, target, property); ok {
					return true
				}
				panic(r.domError("SecurityError", "Blocked a cross-origin Window property check"))
			}
			if index, isIndex := numericWindowIndex(property); isIndex {
				return index < len(r.childFrameNodes(frame))
			}
			if value := target.Get(property); value != nil && !goja.IsUndefined(value) {
				return true
			}
			if child := r.iframeChildRuntimes[frame]; child != nil {
				value := child.vm.GlobalObject().Get(property)
				if value != nil && !goja.IsUndefined(value) {
					return true
				}
			}
			return r.hasInterface(property)
		},
		HasSym: func(target *goja.Object, symbol *goja.Symbol) bool {
			if !r.iframeIsSameOrigin(frame) {
				if r.isCrossOriginWindowSymbol(symbol) {
					return true
				}
				panic(r.domError("SecurityError", "Blocked a cross-origin Window symbol check"))
			}
			return !goja.IsUndefined(target.GetSymbol(symbol))
		},
		GetOwnPropertyDescriptor: func(target *goja.Object, property string) goja.PropertyDescriptor {
			if r.iframeIsSameOrigin(frame) {
				r.syncIFrameGlobalsIfDirty(frame)
				return r.ownPropertyDescriptor(target, property)
			}
			descriptor, ok := r.crossOriginWindowDescriptor(frame, proxyValue, target, property)
			if !ok {
				panic(r.domError("SecurityError", "Blocked a cross-origin Window property descriptor access"))
			}
			return descriptor
		},
		GetOwnPropertyDescriptorSym: func(target *goja.Object, symbol *goja.Symbol) goja.PropertyDescriptor {
			if !r.iframeIsSameOrigin(frame) {
				if r.isCrossOriginWindowSymbol(symbol) {
					return crossOriginWindowSymbolDescriptor()
				}
				panic(r.domError("SecurityError", "Blocked a cross-origin Window symbol descriptor access"))
			}
			return r.ownSymbolPropertyDescriptor(target, symbol)
		},
		OwnKeys: func(target *goja.Object) *goja.Object {
			if !r.iframeIsSameOrigin(frame) {
				return r.vm.NewArray(r.crossOriginWindowKeys(frame, target)...)
			}
			r.syncIFrameGlobalsIfDirty(frame)
			keys := make([]interface{}, 0)
			for _, key := range target.GetOwnPropertyNames() {
				keys = append(keys, r.vm.ToValue(key))
			}
			for _, symbol := range target.Symbols() {
				keys = append(keys, r.vm.ToValue(symbol))
			}
			return r.vm.NewArray(keys...)
		},
		DeleteProperty: func(target *goja.Object, property string) bool {
			if !r.iframeIsSameOrigin(frame) {
				panic(r.domError("SecurityError", "Blocked a cross-origin Window property deletion"))
			}
			return target.Delete(property) == nil
		},
		DeletePropertySym: func(target *goja.Object, symbol *goja.Symbol) bool {
			if !r.iframeIsSameOrigin(frame) {
				panic(r.domError("SecurityError", "Blocked a cross-origin Window symbol deletion"))
			}
			return target.DeleteSymbol(symbol) == nil
		},
		DefineProperty: func(target *goja.Object, property string, descriptor goja.PropertyDescriptor) bool {
			if !r.iframeIsSameOrigin(frame) {
				panic(r.domError("SecurityError", "Blocked a cross-origin Window property definition"))
			}
			return r.defineOwnProperty(target, property, descriptor)
		},
		DefinePropertySym: func(target *goja.Object, symbol *goja.Symbol, descriptor goja.PropertyDescriptor) bool {
			if !r.iframeIsSameOrigin(frame) {
				panic(r.domError("SecurityError", "Blocked a cross-origin Window symbol definition"))
			}
			return r.defineOwnSymbolProperty(target, symbol, descriptor)
		},
		GetPrototypeOf: func(target *goja.Object) *goja.Object {
			if !r.iframeIsSameOrigin(frame) {
				return nil
			}
			return target.Prototype()
		},
		SetPrototypeOf: func(target, prototype *goja.Object) bool {
			if !r.iframeIsSameOrigin(frame) {
				return prototype == nil
			}
			setPrototype, ok := goja.AssertFunction(r.vm.Get("Object").ToObject(r.vm).Get("setPrototypeOf"))
			if !ok {
				return false
			}
			_, err := setPrototype(goja.Undefined(), target, prototype)
			return err == nil
		},
		IsExtensible:      func(*goja.Object) bool { return true },
		PreventExtensions: func(*goja.Object) bool { return false },
	})
	proxyValue = r.vm.ToValue(proxy).ToObject(r.vm)
	_ = win.Set("window", proxyValue)
	_ = win.Set("self", proxyValue)
	_ = win.Set("frames", proxyValue)
	r.iframeWindows[frame] = proxyValue
	if child := r.iframeChildRuntimes[frame]; child != nil {
		r.syncIFrameGlobals(frame, child, r.iframeGlobalBaseline[frame])
	}
	return proxyValue
}

func (r *Runtime) iframeInterfaceConstructor(frame *dom.Node, name string) goja.Value {
	r.ensureHTMLInterfaceConstructor(name)
	constructor := r.ifaceCtors[name]
	if constructor == nil {
		return goja.Undefined()
	}
	if r.iframeInterfaceConstructors == nil {
		r.iframeInterfaceConstructors = make(map[*dom.Node]map[string]*goja.Object)
	}
	if byName := r.iframeInterfaceConstructors[frame]; byName != nil {
		if existing := byName[name]; existing != nil {
			return existing
		}
	}
	canonicalPrototype, ok := constructor.Get("prototype").(*goja.Object)
	if !ok {
		return constructor
	}
	framePrototype := r.vm.NewObject()
	_ = framePrototype.SetPrototype(canonicalPrototype)
	if name != "HTMLElement" {
		if parent := canonicalPrototype.Prototype(); parent != nil {
			parentName := ""
			for candidateName, candidate := range r.ifaceCtors {
				if candidate == nil || candidateName == name {
					continue
				}
				if candidatePrototype, ok := candidate.Get("prototype").(*goja.Object); ok && candidatePrototype == parent {
					parentName = candidateName
					break
				}
			}
			if parentName != "" {
				if parentConstructor := r.iframeInterfaceConstructor(frame, parentName); parentConstructor != nil && !goja.IsUndefined(parentConstructor) {
					if parentFramePrototype, ok := parentConstructor.ToObject(r.vm).Get("prototype").(*goja.Object); ok && parentFramePrototype != nil {
						_ = framePrototype.SetPrototype(parentFramePrototype)
					}
				}
			}
		}
	}
	r.copyOwnDescriptorsSameRealm(canonicalPrototype, framePrototype)
	wrapper := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		construct, ok := goja.AssertConstructor(constructor)
		if !ok {
			panic(r.vm.NewTypeError("Illegal constructor"))
		}
		instance, err := construct(call.NewTarget, call.Arguments...)
		if err != nil {
			panic(err)
		}
		return instance
	}).ToObject(r.vm)
	_ = wrapper.DefineDataProperty("name", r.vm.ToValue(name), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
	_ = wrapper.Set("prototype", framePrototype)
	_ = framePrototype.Set("constructor", wrapper)
	if r.iframeInterfaceConstructors[frame] == nil {
		r.iframeInterfaceConstructors[frame] = make(map[string]*goja.Object)
	}
	r.iframeInterfaceConstructors[frame][name] = wrapper
	return wrapper
}

func (r *Runtime) iframeProxyConstructor(frame *dom.Node) goja.Value {
	if r.iframeInterfaceConstructors == nil {
		r.iframeInterfaceConstructors = make(map[*dom.Node]map[string]*goja.Object)
	}
	if existing := r.iframeInterfaceConstructors[frame]["Proxy"]; existing != nil {
		return existing
	}
	native := r.vm.Get("Proxy")
	construct, ok := goja.AssertConstructor(native)
	if !ok {
		return goja.Undefined()
	}
	wrapper := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		instance, err := construct(call.NewTarget, call.Arguments...)
		if err != nil {
			panic(err)
		}
		return instance
	}).ToObject(r.vm)
	_ = wrapper.DefineDataProperty("name", r.vm.ToValue("Proxy"), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
	_ = wrapper.Set("prototype", goja.Undefined())
	if r.iframeInterfaceConstructors[frame] == nil {
		r.iframeInterfaceConstructors[frame] = make(map[string]*goja.Object)
	}
	r.iframeInterfaceConstructors[frame]["Proxy"] = wrapper
	return wrapper
}

func (r *Runtime) iframeInterfacePrototype(doc *dom.Document, name string) *goja.Object {
	for frame, frameDocument := range r.iframeDocuments {
		if frameDocument != doc {
			continue
		}
		if child := r.iframeChildRuntimes[frame]; child != nil {
			child.ensureHTMLInterfaceConstructor(name)
			if constructor := child.ifaceCtors[name]; constructor != nil {
				if prototype, ok := constructor.Get("prototype").(*goja.Object); ok {
					if imported, ok := r.importChildValue(child, prototype, make(map[*goja.Object]*goja.Object), 0).(*goja.Object); ok {
						return imported
					}
				}
			}
			continue
		}
		if constructor, ok := r.iframeInterfaceConstructor(frame, name).(*goja.Object); ok {
			if prototype, ok := constructor.Get("prototype").(*goja.Object); ok {
				return prototype
			}
		}
	}
	return nil
}

func (r *Runtime) ensureIFrameInitialRuntime(frame *dom.Node, childURL string) *Runtime {
	if child := r.iframeChildRuntimes[frame]; child != nil {
		return child
	}
	doc := r.iframeDocument(frame)
	if doc == nil {
		return nil
	}
	child, baseline, err := r.newIFrameChildRuntime(frame, doc, childURL)
	if err != nil {
		return nil
	}
	if r.iframeChildRuntimes == nil {
		r.iframeChildRuntimes = make(map[*dom.Node]*Runtime)
	}
	if r.iframeGlobalBaseline == nil {
		r.iframeGlobalBaseline = make(map[*dom.Node]map[string]goja.Value)
	}
	r.iframeChildRuntimes[frame] = child
	r.iframeGlobalBaseline[frame] = baseline
	r.alignIFrameWrapperPrototypes(r.iframeDocument(frame), child)
	if writes := r.iframeWindowWrites[frame]; writes != nil {
		for property, value := range writes {
			if property == "window" || property == "self" || property == "document" || property == "parent" || property == "top" || property == "frameElement" || property == "location" || property == "close" {
				continue
			}
			_ = child.vm.Set(property, child.importParentValue(r, value))
		}
	}
	r.installPendingIFrameWindowListeners(frame, child)
	r.syncIFrameGlobals(frame, child, baseline)
	return child
}

func (r *Runtime) iframeRegistryHasDefinitions(frame *dom.Node) bool {
	registry := r.iframeRegistries[frame]
	if registry == nil {
		return false
	}
	registry.mu.Lock()
	defined := len(registry.definitions) != 0
	registry.mu.Unlock()
	return defined
}

func (r *Runtime) alignIFrameWrapperPrototypes(doc *dom.Document, child *Runtime) {
	if doc == nil || child == nil {
		return
	}
	prototypeInterfaces := make(map[*goja.Object]string, len(r.ifaceCtors))
	for name, constructor := range r.ifaceCtors {
		if prototype, ok := constructor.Get("prototype").(*goja.Object); ok {
			prototypeInterfaces[prototype] = name
		}
	}
	for _, constructors := range r.iframeInterfaceConstructors {
		for name, constructor := range constructors {
			if prototype, ok := constructor.Get("prototype").(*goja.Object); ok {
				prototypeInterfaces[prototype] = name
			}
		}
	}
	for id, node := range r.nodeRegistry {
		if node == nil || (node.Doc != doc && node.CreationDoc != doc) {
			continue
		}
		if child.customElementInstances[node] != nil || child.isFailedCustomElement(node) {
			continue
		}
		wrapper := r.nodeWrappers[id]
		if wrapper == nil {
			continue
		}
		name := prototypeInterfaces[wrapper.Prototype()]
		if name == "" {
			continue
		}
		child.ensureHTMLInterfaceConstructor(name)
		constructor, _ := child.vm.Get(name).(*goja.Object)
		if constructor == nil {
			continue
		}
		prototype, _ := constructor.Get("prototype").(*goja.Object)
		if prototype == nil {
			continue
		}
		imported := r.importChildValue(child, prototype, make(map[*goja.Object]*goja.Object), 0)
		if importedPrototype, ok := imported.(*goja.Object); ok {
			_ = wrapper.SetPrototype(importedPrototype)
		}
	}
}

func iframeRealmIntrinsic(name string) bool {
	switch name {
	case "eval", "Object", "Function", "Array", "Number", "Boolean", "String", "Symbol", "BigInt", "Date", "Promise", "RegExp", "Error", "EvalError", "RangeError", "ReferenceError", "SyntaxError", "TypeError", "URIError", "AggregateError", "MutationObserver", "MutationRecord":
		return true
	default:
		return false
	}
}

func (r *Runtime) iframeWindowOpenCall(frame *dom.Node, call goja.FunctionCall) goja.Value {
	urlText := "about:blank"
	if len(call.Arguments) > 0 && !goja.IsUndefined(call.Argument(0)) {
		if raw := strings.TrimSpace(call.Argument(0).String()); raw != "" {
			urlText = r.resolveURLString(raw)
		}
	}
	target := ""
	if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) {
		target = strings.ToLower(strings.TrimSpace(call.Argument(1).String()))
	}
	switch target {
	case "_self":
		if urlText != "about:blank" {
			r.navigateIFrameLocation(frame, urlText)
		}
		return r.iframeWindow(frame)
	case "_parent", "_top":
		return r.openWindowCall(goja.FunctionCall{Arguments: []goja.Value{r.vm.ToValue(urlText), r.vm.ToValue(target)}})
	default:
		if strings.EqualFold(target, "_blank") {
			target = ""
		}
		return r.openBrowsingContext(urlText, target, r.iframeWindow(frame))
	}
}

func (r *Runtime) iframeNavigator(frame *dom.Node, child *Runtime) goja.Value {
	if r.iframeNavigators == nil {
		r.iframeNavigators = make(map[*dom.Node]*goja.Object)
	}
	if navigator := r.iframeNavigators[frame]; navigator != nil {
		return navigator
	}
	childNavigator, ok := child.vm.Get("navigator").(*goja.Object)
	if !ok {
		return goja.Undefined()
	}
	proxy := r.vm.NewProxy(r.vm.NewObject(), &goja.ProxyTrapConfig{
		Get: func(_ *goja.Object, property string, _ goja.Value) goja.Value {
			value := childNavigator.Get(property)
			if property == "userActivation" {
				activation, ok := value.(*goja.Object)
				if !ok {
					return r.importChildValue(child, value, make(map[*goja.Object]*goja.Object), 0)
				}
				if r.iframeUserActivations == nil {
					r.iframeUserActivations = make(map[*dom.Node]*goja.Object)
				}
				if existing := r.iframeUserActivations[frame]; existing != nil {
					return existing
				}
				activationProxy := r.vm.NewProxy(r.vm.NewObject(), &goja.ProxyTrapConfig{
					Get: func(_ *goja.Object, member string, _ goja.Value) goja.Value {
						return r.importChildValue(child, activation.Get(member), make(map[*goja.Object]*goja.Object), 0)
					},
					Has: func(_ *goja.Object, member string) bool {
						memberValue := activation.Get(member)
						return memberValue != nil && !goja.IsUndefined(memberValue)
					},
				})
				activationObject := r.vm.ToValue(activationProxy).ToObject(r.vm)
				r.iframeUserActivations[frame] = activationObject
				return activationObject
			}
			return r.importChildValue(child, value, make(map[*goja.Object]*goja.Object), 0)
		},
		Set: func(_ *goja.Object, property string, assigned goja.Value, _ goja.Value) bool {
			return childNavigator.Set(property, child.importParentValue(r, assigned)) == nil
		},
		Has: func(_ *goja.Object, property string) bool {
			value := childNavigator.Get(property)
			return value != nil && !goja.IsUndefined(value)
		},
	})
	navigator := r.vm.ToValue(proxy).ToObject(r.vm)
	r.iframeNavigators[frame] = navigator
	return navigator
}

func (r *Runtime) iframeWindowTarget(frame *dom.Node) *goja.Object {
	_ = r.iframeWindow(frame)
	return r.iframeWindowTargets[frame]
}

func (r *Runtime) iframeForDocument(doc *dom.Document) *dom.Node {
	for frame, candidate := range r.iframeDocuments {
		if candidate == doc {
			return frame
		}
	}
	return r.iframeFormerDocuments[doc]
}

func (r *Runtime) RuntimeForDocument(doc *dom.Document) *Runtime {
	return r.runtimeForDocument(doc)
}

func (r *Runtime) IFrameDocument(frame *dom.Node) *dom.Document {
	if r == nil || frame == nil {
		return nil
	}
	return r.iframeDocuments[frame]
}

func (r *Runtime) FrameElementForDocument(doc *dom.Document) *dom.Node {
	if r == nil || doc == nil {
		return nil
	}
	if owner := r.runtimeForDocument(doc); owner != nil && owner.iframeParent != nil {
		return owner.iframeParent.iframeForDocument(doc)
	}
	return r.iframeForDocument(doc)
}

func (r *Runtime) EnsureIFrameRuntime(frame *dom.Node) *Runtime {
	if r == nil || frame == nil {
		return nil
	}
	if child := r.iframeChildRuntimes[frame]; child != nil {
		return child
	}
	return r.ensureIFrameInitialRuntime(frame, r.iframeLocations[frame])
}

func (r *Runtime) installWindowFrameProperties() {
	if r.domDoc == nil || r.vm == nil {
		return
	}
	frames := r.windowFrameNodes()
	win := r.vm.GlobalObject()
	_ = win.Set("frames", win)
	_ = win.DefineAccessorProperty("length", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(len(r.windowFrameNodes()))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	for index := range frames {
		i := index
		_ = win.DefineAccessorProperty(strconv.Itoa(i), r.vm.ToValue(func(goja.FunctionCall) goja.Value {
			current := r.windowFrameNodes()
			if i >= len(current) {
				return goja.Undefined()
			}
			return r.iframeWindow(current[i])
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
}

func (r *Runtime) windowFrameNodes() []*dom.Node {
	if r.domDoc == nil {
		return nil
	}
	if r.frameNodesCacheDoc == r.domDoc && r.frameNodesCacheSeq == r.domDoc.IframeSeq() {
		return r.frameNodesCache
	}
	var frames []*dom.Node
	var walk func(*dom.Node)
	walk = func(node *dom.Node) {
		if node == nil {
			return
		}
		if node.Element() && node.Data == "iframe" {
			frames = append(frames, node)
		}
		if node.Element() && node.Data == "frame" && node.BrowsingContextCreated {
			frames = append(frames, node)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(&r.domDoc.Node)
	r.frameNodesCache = frames
	r.frameNodesCacheDoc = r.domDoc
	r.frameNodesCacheSeq = r.domDoc.IframeSeq()
	return frames
}

func (r *Runtime) wrapIFrameDocument(frame *dom.Node) goja.Value {
	_ = r.iframeWindow(frame)
	doc := r.iframeDocument(frame)
	if child := r.iframeChildRuntimes[frame]; child != nil {
		if childDocument := child.vm.Get("document"); childDocument != nil && !goja.IsUndefined(childDocument) {
			if registry := r.iframeRegistries[frame]; registry != nil {
				registry.document = doc
			}
			return r.wrapDetachedDocumentWithRegistry(doc, r.iframeRegistries[frame])
		}
	}
	if registry := r.iframeRegistries[frame]; registry != nil {
		registry.document = doc
		return r.wrapDetachedDocumentWithRegistry(doc, registry)
	}
	return r.wrapDetachedDocument(doc)
}

func (r *Runtime) setIFrameDocument(frame *dom.Node, doc *dom.Document) {
	if frame == nil || doc == nil {
		return
	}
	if r.iframeDocuments[frame] == doc {
		return
	}
	if r.iframeRegistries[frame] == nil {
		_ = r.iframeWindow(frame)
	}
	if previous := r.iframeDocuments[frame]; previous != nil {
		if r.iframeFormerDocuments == nil {
			r.iframeFormerDocuments = make(map[*dom.Document]*dom.Node)
		}
		r.iframeFormerDocuments[previous] = frame
		if r.customElementDocumentRegistries == nil {
			r.customElementDocumentRegistries = make(map[*dom.Document]*CustomElementRegistry)
		}
		r.customElementDocumentRegistries[previous] = r.iframeRegistries[frame]
	}
	constructor, _ := r.vm.Get("CustomElementRegistry").(*goja.Object)
	registry, customElements := r.newCustomElementRegistry(constructor)
	registry.document = doc
	delete(r.iframeFormerDocuments, doc)
	r.iframeDocuments[frame] = doc
	r.iframeRegistries[frame] = registry
	if target := r.iframeWindowTargets[frame]; target != nil {
		_ = target.Set("customElements", customElements)
	}
	if child := r.iframeChildRuntimes[frame]; child != nil && child.domDoc == doc {
		r.syncIFrameGlobals(frame, child, r.iframeGlobalBaseline[frame])
	}
}

func (r *Runtime) parseSrcdoc(frame *dom.Node, markup string) (*dom.Document, error) {
	var child *Runtime
	var childErr error
	var baseline map[string]goja.Value
	limits := dom.ParseLimits{Nodes: 100000, Depth: 128, Attributes: 100000, AttributeBytes: 1 << 20}
	scriptingEnabled := !r.opts.ScriptingDisabled && iframeAllowsScripts(frame)
	if !scriptingEnabled {
		return dom.ParseBoundedWithHandlersAndScripting(markup, limits, false, nil, nil, nil)
	}
	doc, err := dom.ParseBoundedWithParserCallbacksAndScripting(markup, limits, true,
		func(node *dom.Node, attrs []dom.Attribute) *dom.Node {
			if child != nil {
				return child.UpgradeParserElementWithAttributes(node, attrs)
			}
			return node
		},
		func(node *dom.Node, attr dom.Attribute) {
			if child != nil {
				child.ParserElementAttributeChanged(node, attr)
			}
		},
		func(node *dom.Node) {
			if child != nil {
				child.ParserNodeInserted(node)
			}
		},
		func(doc *dom.Document, script *dom.Node) {
			if child == nil {
				child, baseline, childErr = r.newIFrameChildRuntime(frame, doc, r.opts.URL)
				if childErr != nil {
					return
				}
				if win := r.iframeWindows[frame]; win != nil {
					_ = win.Set("document", r.wrapIFrameDocument(frame))
				}
			}
			child.RefreshDocumentTreeReferences()
			if !classicScript(script) {
				r.syncIFrameGlobals(frame, child, baseline)
				return
			}
			src := strings.TrimSpace(script.GetAttribute("src"))
			if src != "" && (script.HasAttribute("async") || script.HasAttribute("defer")) {
				r.syncIFrameGlobals(frame, child, baseline)
				return
			}
			source, name := script.TextContent(), "about:srcdoc"
			if src != "" {
				if child.iframeScriptFetcher == nil || (child.opts.CSP != nil && !child.opts.CSP.AllowsScript(src, child.opts.URL)) {
					r.syncIFrameGlobals(frame, child, baseline)
					return
				}
				name = child.resolveURLString(src)
				data, fetchErr := child.iframeScriptFetcher(child.opts.URL, name)
				if fetchErr != nil {
					r.syncIFrameGlobals(frame, child, baseline)
					return
				}
				source = string(data)
			}
			if source != "" {
				_ = child.RunParserScript(source, name)
			}
			r.syncIFrameGlobals(frame, child, baseline)
		},
	)
	if err != nil {
		if child != nil {
			_ = child.Close()
		}
		return nil, err
	}
	if childErr != nil {
		return nil, childErr
	}
	if child != nil {
		child.associateNullRegistryAttributesInDocument(doc)
	} else {
		r.associateNullRegistryAttributesInDocument(doc)
	}
	if child != nil {
		child.RefreshDocumentTreeReferences()
		if child.iframeModuleRunner != nil {
			child.iframeModuleRunner(child, doc, child.opts.URL)
		}
		child.FireDocumentLifecycle()
		migrateFramelessDocumentRealms(r.iframeChildRuntimes[frame], child)
		r.iframeChildRuntimes[frame] = child
		r.iframeGlobalBaseline[frame] = baseline
		r.installPendingIFrameWindowListeners(frame, child)
	}
	return doc, nil
}

func (r *Runtime) newIFrameChildRuntime(frame *dom.Node, doc *dom.Document, childURL string) (*Runtime, map[string]goja.Value, error) {
	opts := r.opts
	opts.DOM = doc
	opts.Referrer = r.opts.URL
	if childURL != "" {
		opts.URL = childURL
	}
	opts.ScriptingDisabled = false
	opts.OnMutation = nil
	opts.OnFocusChange = nil
	opts.OnFocusRestore = nil
	opts.ActiveElement = nil
	opts.ImageLoader = nil
	opts.FindProvider = nil
	opts.PrintProvider = nil
	child, err := New(opts)
	if err != nil {
		return nil, nil, err
	}
	if r.testUserActivationHook {
		child.EnableTestUserActivationHook()
	}
	child.iframeLoader = r.iframeLoader
	child.iframeFormSubmitter = r.iframeFormSubmitter
	child.SetIFrameScriptFetcher(r.iframeScriptFetcher)
	child.SetDynamicScriptFetcher(r.dynamicScriptFetcher)
	child.SetDynamicScriptLimit(r.dynamicScriptLimit)
	child.SetIFrameModuleRunner(r.iframeModuleRunner)
	baseline := make(map[string]goja.Value)
	for _, key := range child.vm.GlobalObject().Keys() {
		if child.lazyHTMLInterfaces[key] {
			continue
		}
		baseline[key] = child.vm.GlobalObject().Get(key)
	}
	parent := r.vm.GlobalObject()
	proxyTarget := child.vm.NewObject()
	child.iframeParent = r
	child.iframeParentFrame = frame
	child.iframeParentObjects = make(map[*goja.Object]goja.Value)
	for _, key := range parent.Keys() {
		k := key
		get := child.vm.ToValue(func(goja.FunctionCall) goja.Value {
			return child.importParentValue(r, parent.Get(k))
		})
		set := child.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) != 0 {
				_ = parent.Set(k, r.importChildValue(child, call.Argument(0), make(map[*goja.Object]*goja.Object), 0))
			}
			return goja.Undefined()
		})
		_ = proxyTarget.DefineAccessorProperty(k, get, set, goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	_ = proxyTarget.DefineDataProperty("postMessage", child.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return child.postMessageAcross(call, r, r.iframeWindow(frame))
	}), goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	parentProxy := child.vm.NewProxy(proxyTarget, &goja.ProxyTrapConfig{
		Get: func(target *goja.Object, property string, _ goja.Value) goja.Value {
			if value := target.Get(property); value != nil && !goja.IsUndefined(value) {
				return value
			}
			return child.importParentValue(r, parent.Get(property))
		},
		Set: func(target *goja.Object, property string, assigned goja.Value, _ goja.Value) bool {
			if value := target.Get(property); value != nil && !goja.IsUndefined(value) {
				return target.Set(property, assigned) == nil
			}
			return parent.Set(property, r.importChildValue(child, assigned, make(map[*goja.Object]*goja.Object), 0)) == nil
		},
		Has: func(target *goja.Object, property string) bool {
			if value := target.Get(property); value != nil && !goja.IsUndefined(value) {
				return true
			}
			value := parent.Get(property)
			return value != nil && !goja.IsUndefined(value)
		},
	})
	child.iframeParentWindow = child.vm.ToValue(parentProxy).ToObject(child.vm)
	childGlobal := child.vm.GlobalObject()
	_ = childGlobal.Set("parent", child.iframeParentWindow)
	top := child.iframeParentWindow.ToObject(child.vm).Get("top")
	if top == nil || goja.IsUndefined(top) {
		top = child.iframeParentWindow
	}
	_ = childGlobal.Set("top", top)
	var frameElementValue goja.Value
	_ = childGlobal.DefineAccessorProperty("frameElement", child.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if frameElementValue == nil {
			frameElementValue = child.wrapNode(frame)
		}
		return frameElementValue
	}), child.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		frameElementValue = call.Argument(0)
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	return child, baseline, nil
}

func (r *Runtime) installExternalIFrameRuntime(frame *dom.Node, doc *dom.Document, childURL string) {
	if r.opts.ScriptingDisabled || !iframeAllowsScripts(frame) {
		return
	}
	delete(r.iframeNavigators, frame)
	delete(r.iframeUserActivations, frame)
	previous := r.iframeChildRuntimes[frame]
	if previous != nil {
		_ = previous.Close()
		delete(r.iframeChildRuntimes, frame)
	}
	child, baseline, err := r.newIFrameChildRuntime(frame, doc, childURL)
	if err != nil {
		return
	}
	migrateFramelessDocumentRealms(previous, child)
	r.iframeChildRuntimes[frame] = child
	r.iframeGlobalBaseline[frame] = baseline
	contextName := frame.GetAttribute("name")
	if openedName, exists := r.iframeContextNames[frame]; exists {
		contextName = openedName
	}
	_ = child.vm.GlobalObject().Set("name", child.vm.ToValue(contextName))
	_ = child.vm.Set("close", child.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if r.iframeOpenedContexts[frame] {
			r.closeIFrameContext(frame)
		}
		return goja.Undefined()
	}))
	if r.iframeOpenedContexts[frame] {
		childWindow := child.vm.GlobalObject()
		_ = childWindow.Set("parent", childWindow)
		_ = childWindow.Set("top", childWindow)
		_ = childWindow.Set("frameElement", goja.Null())
		if opener := r.iframeContextOpeners[frame]; opener != nil && !goja.IsNull(opener) && !goja.IsUndefined(opener) {
			_ = childWindow.Set("opener", child.importParentValue(r, opener))
		} else {
			_ = childWindow.Set("opener", goja.Null())
		}
	}
	if writes := r.iframeWindowWrites[frame]; writes != nil {
		for property, value := range writes {
			if property == "window" || property == "self" || property == "document" || property == "parent" || property == "top" || property == "frameElement" || property == "location" || property == "close" {
				continue
			}
			_ = child.vm.Set(property, child.importParentValue(r, value))
		}
	}
	r.installPendingIFrameWindowListeners(frame, child)
	if doc.IsXML && doc.ParserInput != "" {
		for doc.Node.FirstChild != nil {
			doc.Node.RemoveChild(doc.Node.FirstChild)
		}
		doc.HTML, doc.Head, doc.Body, doc.DocType = nil, nil, nil, nil
		limits := dom.ParseLimits{Nodes: 100000, Depth: 128, Attributes: 100000, AttributeBytes: 1 << 20}
		parseErr := ParseXMLDocumentIntoBoundedWithParserCallbacks(doc, doc.ParserInput, doc.ContentType, limits,
			func(node *dom.Node, attrs []dom.Attribute) {
				child.UpgradeParserElementWithAttributesInDocument(node, attrs, doc)
			},
			func(node *dom.Node) {
				child.ParserNodeInsertedInDocument(node, doc)
			},
			func(_ *dom.Document, script *dom.Node) {
				child.RefreshDocumentTreeReferences()
				if !classicScript(script) || script.HasAttribute("async") || script.HasAttribute("defer") {
					return
				}
				source, name := script.TextContent(), childURL
				if src := strings.TrimSpace(script.GetAttribute("src")); src != "" {
					if child.iframeScriptFetcher == nil || (child.opts.CSP != nil && !child.opts.CSP.AllowsScript(src, child.opts.URL)) {
						return
					}
					name = child.resolveURLString(src)
					data, fetchErr := child.iframeScriptFetcher(child.opts.URL, name)
					if fetchErr != nil {
						return
					}
					source = string(data)
				}
				if source != "" {
					_ = child.RunParserScript(source, name)
					r.syncIFrameGlobals(frame, child, baseline)
				}
			},
		)
		if parseErr == nil {
			child.RefreshDocumentTreeReferences()
		} else {
			return
		}
	}
	var runScripts func(*dom.Node)
	runScripts = func(node *dom.Node) {
		if node == nil {
			return
		}
		if node.Element() && node.Data == "script" && classicScript(node) {
			src := strings.TrimSpace(node.GetAttribute("src"))
			if src == "" || (!node.HasAttribute("async") && !node.HasAttribute("defer")) {
				source, name := node.TextContent(), childURL
				if src != "" {
					name = child.resolveURLString(src)
					if child.iframeScriptFetcher == nil || (child.opts.CSP != nil && !child.opts.CSP.AllowsScript(src, child.opts.URL)) {
						source = ""
					} else if data, fetchErr := child.iframeScriptFetcher(child.opts.URL, name); fetchErr == nil {
						source = string(data)
					} else {
						source = ""
					}
				}
				if source != "" {
					_ = child.RunParserScript(source, name)
					r.syncIFrameGlobals(frame, child, baseline)
				}
			}
		}
		for childNode := node.FirstChild; childNode != nil; childNode = childNode.NextSibling {
			runScripts(childNode)
		}
	}
	runScripts(&doc.Node)
	if child.iframeModuleRunner != nil {
		child.iframeModuleRunner(child, doc, childURL)
	}
	child.RefreshDocumentTreeReferences()
	child.QueueExistingIFrames()
	child.FlushIFrameLoads()
	child.FireDocumentLifecycle()
	r.syncIFrameGlobals(frame, child, baseline)
}

func (r *Runtime) addIFrameWindowListener(frame *dom.Node, typ string, callback goja.Value, capture bool) {
	if child := r.iframeChildRuntimes[frame]; child != nil {
		r.installIFrameWindowListener(child, typ, callback, capture)
		return
	}
	if r.iframePendingEvents == nil {
		r.iframePendingEvents = make(map[*dom.Node][]iframePendingListener)
	}
	for _, listener := range r.iframePendingEvents[frame] {
		if listener.typ == typ && listener.capture == capture && listener.callback.StrictEquals(callback) {
			return
		}
	}
	r.iframePendingEvents[frame] = append(r.iframePendingEvents[frame], iframePendingListener{typ: typ, callback: callback, capture: capture})
}

func (r *Runtime) removeIFrameWindowListener(frame *dom.Node, typ string, callback goja.Value) {
	listeners := r.iframePendingEvents[frame]
	for i, listener := range listeners {
		if listener.typ == typ && listener.callback.StrictEquals(callback) {
			r.iframePendingEvents[frame] = append(listeners[:i], listeners[i+1:]...)
			break
		}
	}
	if child := r.iframeChildRuntimes[frame]; child != nil {
		childCallback := child.importParentValue(r, callback)
		fn, ok := goja.AssertFunction(child.vm.Get("removeEventListener"))
		if ok {
			_, _ = fn(child.vm.GlobalObject(), child.vm.ToValue(typ), childCallback)
		}
	}
}

func (r *Runtime) installIFrameWindowListener(child *Runtime, typ string, callback goja.Value, capture bool) {
	childCallback := child.importParentValue(r, callback)
	fn, ok := goja.AssertFunction(child.vm.Get("addEventListener"))
	if !ok {
		return
	}
	_, _ = fn(child.vm.GlobalObject(), child.vm.ToValue(typ), childCallback, child.vm.ToValue(capture))
}

func (r *Runtime) installPendingIFrameWindowListeners(frame *dom.Node, child *Runtime) {
	for _, listener := range r.iframePendingEvents[frame] {
		r.installIFrameWindowListener(child, listener.typ, listener.callback, listener.capture)
	}
	if onmessage, ok := r.iframePendingOnMsg[frame]; ok {
		_ = child.vm.Set("onmessage", child.importParentValue(r, onmessage))
	}
}

func iframeAllowsScripts(frame *dom.Node) bool {
	if frame == nil || !frame.HasAttribute("sandbox") {
		return true
	}
	for _, token := range strings.FieldsFunc(frame.GetAttribute("sandbox"), func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f'
	}) {
		if strings.EqualFold(token, "allow-scripts") {
			return true
		}
	}
	return false
}

func classicScript(node *dom.Node) bool {
	if node == nil {
		return false
	}
	t := strings.ToLower(strings.TrimSpace(node.GetAttribute("type")))
	switch t {
	case "", "text/javascript", "application/javascript", "application/ecmascript", "application/x-ecmascript", "application/x-javascript", "text/ecmascript", "text/jscript", "text/livescript":
		return true
	default:
		return false
	}
}

func (r *Runtime) markIFrameGlobalsDirty(frame *dom.Node) {
	if frame == nil {
		return
	}
	if r.iframeGlobalDirty == nil {
		r.iframeGlobalDirty = make(map[*dom.Node]bool)
	}
	r.iframeGlobalDirty[frame] = true
}

func (r *Runtime) syncIFrameGlobalsIfDirty(frame *dom.Node) {
	if frame == nil || r.iframeGlobalDirty == nil || !r.iframeGlobalDirty[frame] {
		return
	}
	child := r.iframeChildRuntimes[frame]
	if child == nil {
		delete(r.iframeGlobalDirty, frame)
		return
	}
	r.syncIFrameGlobals(frame, child, r.iframeGlobalBaseline[frame])
}

func (r *Runtime) syncIFrameGlobals(frame *dom.Node, child *Runtime, baseline map[string]goja.Value) {
	if frame == nil || child == nil {
		return
	}
	delete(r.iframeGlobalDirty, frame)
	twin := r.iframeWindowTarget(frame)
	if twin == nil {
		return
	}
	_ = twin.Set("open", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		opened := child.openWindowCall(call)
		return r.importChildValue(child, opened, make(map[*goja.Object]*goja.Object), 0)
	}))
	global := child.vm.GlobalObject()
	for _, key := range global.Keys() {
		if _, isIndex := numericWindowIndex(key); isIndex {
			continue
		}
		if key == "document" || key == "window" || key == "self" || key == "parent" || key == "top" || key == "frameElement" || key == "opener" || key == "close" || key == "onmessage" || key == "event" {
			continue
		}
		if child.lazyHTMLInterfaces[key] {
			continue
		}
		value := global.Get(key)
		if constructor := child.ifaceCtors[key]; constructor != nil && value.StrictEquals(constructor) {
			continue
		}
		if original, existed := baseline[key]; existed && value.StrictEquals(original) {
			continue
		}
		_ = twin.Set(key, r.importChildValue(child, value, make(map[*goja.Object]*goja.Object), 0))
	}
	_ = twin.Set("document", r.wrapIFrameDocument(frame))
}

func (r *Runtime) reportWindowException(err error) {
	r.reportWindowExceptionFrom(nil, err)
}

func valueBelongsToRuntime(value goja.Value, runtime *Runtime) bool {
	obj, ok := value.(*goja.Object)
	if !ok || obj == nil || runtime == nil {
		return false
	}
	ctor := obj.Get("constructor")
	ctorObj, ok := ctor.(*goja.Object)
	if !ok || ctorObj == nil {
		return false
	}
	nameValue := ctorObj.Get("name")
	if nameValue == nil || goja.IsUndefined(nameValue) || goja.IsNull(nameValue) {
		return false
	}
	name := nameValue.String()
	if name == "" {
		return false
	}
	targetCtor := runtime.vm.Get(name)
	targetObj, ok := targetCtor.(*goja.Object)
	return ok && targetObj != nil && targetObj.SameAs(ctorObj)
}

func (r *Runtime) reportWindowExceptionFrom(source *Runtime, err error) {
	if err == nil || r.reportingWindowError {
		return
	}
	r.reportingWindowError = true
	defer func() { r.reportingWindowError = false }()
	previousContext := r.iframeEventContext
	defer func() { r.iframeEventContext = previousContext }()

	var errorValue goja.Value
	message := err.Error()
	if exception, ok := err.(*goja.Exception); ok {
		errorValue = exception.Value()
		if source != nil && source != r && !valueBelongsToRuntime(errorValue, r) {
			errorValue = importRuntimeValue(source, r, errorValue)
		}
		if object, ok := errorValue.(*goja.Object); ok {
			if value := object.Get("message"); value != nil && !goja.IsUndefined(value) {
				message = value.String()
			}
		}
	} else {
		errorValue = r.vm.NewGoError(err)
	}
	event := dom.NewErrorEvent("error", false, false, message, "", 0, 0, errorValue)
	event.ErrorSource = r
	wrapped := r.wrapWindowEvent(&event.Event, false)
	r.iframeEventContext = wrapped
	r.fireWindowListeners(&event.Event, true)
	if !event.Event.PropagationStopped() {
		r.fireWindowListeners(&event.Event, false)
	}
}

func (r *Runtime) queueIFrameLoad(frame *dom.Node) {
	if frame == nil || frame.Data != "iframe" {
		return
	}
	if !r.ownerDocumentHasBrowsingContext(frame.Doc) {
		return
	}
	r.installWindowFrameProperties()
	if owner := r.runtimeForDocument(frame.Doc); owner != nil && owner != r {
		owner.installWindowFrameProperties()
	}
	if frame.IsConnected() {
		if r.iframeConnectedContexts == nil {
			r.iframeConnectedContexts = make(map[*dom.Node]bool)
		}
		r.iframeConnectedContexts[frame] = true
		frame.BrowsingContextCreated = true
	}
	source := iframeSourceKey(frame)
	if r.iframeLoadedSources[frame] == source {
		return
	}
	for _, pending := range r.pendingIFrames {
		if pending == frame {
			return
		}
	}
	r.pendingIFrames = append(r.pendingIFrames, frame)
}

func iframeSourceKey(frame *dom.Node) string {
	if frame.HasAttribute("srcdoc") {
		return "srcdoc:" + frame.GetAttribute("srcdoc")
	}
	return "src:" + strings.TrimSpace(frame.GetAttribute("src"))
}

func (r *Runtime) queueExistingIFrames() {
	if r.domDoc == nil {
		return
	}
	var walk func(*dom.Node)
	walk = func(node *dom.Node) {
		if node == nil {
			return
		}
		if node.Element() && node.Data == "iframe" {
			r.queueIFrameLoad(node)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(&r.domDoc.Node)
}

func (r *Runtime) QueueExistingIFrames() {
	r.queueExistingIFrames()
}

func (r *Runtime) RefreshDocumentTreeReferences() {
	if r.domDoc == nil {
		return
	}
	doc, _ := r.vm.Get("document").(*goja.Object)
	if doc == nil {
		return
	}
	for name, node := range map[string]*dom.Node{
		"body":            r.domDoc.Body,
		"head":            r.domDoc.Head,
		"documentElement": r.domDoc.HTML,
		"doctype":         r.domDoc.DocType,
	} {
		if node == nil {
			_ = doc.Set(name, goja.Null())
		} else {
			_ = doc.Set(name, r.wrapNode(node))
		}
	}
}

func (r *Runtime) flushIFrameLoads() {
	pending := r.pendingIFrames
	r.pendingIFrames = nil
	for _, frame := range pending {
		if frame == nil {
			continue
		}
		if r.iframeLoadedSources[frame] != iframeSourceKey(frame) &&
			r.plannedIFrameGETURLs[frame] != "" {
			continue
		}
		if request, ok := r.iframeFormRequests[frame]; ok {
			delete(r.iframeFormRequests, frame)
			if r.iframeFormSubmitter != nil && (r.opts.CSP == nil || r.opts.CSP.AllowsFrame(request.url, r.opts.URL)) {
				if doc, err := r.iframeFormSubmitter(r.opts.URL, request.url, request.contentType, request.body); err == nil && doc != nil {
					r.iframeLocations[frame] = request.url
					r.setIFrameDocument(frame, doc)
					r.markIFrameSourceLoaded(frame)
					if win := r.iframeWindows[frame]; win != nil {
						_ = win.Set("document", r.wrapIFrameDocument(frame))
					}
					r.installExternalIFrameRuntime(frame, doc, request.url)
				}
			}
		} else if frame.HasAttribute("srcdoc") {
			markup := frame.GetAttribute("srcdoc")
			if len(markup) <= 1<<20 {
				if doc, err := r.parseSrcdoc(frame, markup); err == nil && doc != nil {
					r.setIFrameDocument(frame, doc)
					r.markIFrameSourceLoaded(frame)
					if win := r.iframeWindows[frame]; win != nil {
						_ = win.Set("document", r.wrapIFrameDocument(frame))
					}
				}
			}
		} else if src := strings.TrimSpace(frame.GetAttribute("src")); src != "" && (r.opts.CSP == nil || r.opts.CSP.AllowsFrame(src, r.opts.URL)) {
			if r.iframeLocations == nil {
				r.iframeLocations = make(map[*dom.Node]string)
			}
			r.iframeLocations[frame] = r.resolveURLString(src)
			var doc *dom.Document
			if strings.HasPrefix(strings.ToLower(src), "javascript:") {
				scriptSource := src[len("javascript:"):]
				if decoded, err := url.PathUnescape(scriptSource); err == nil {
					scriptSource = decoded
				}
				doc, _ = dom.ParseBounded("<!DOCTYPE html><html><head></head><body></body></html>", dom.ParseLimits{Nodes: 100000, Depth: 128, Attributes: 100000, AttributeBytes: 1 << 20})
				if doc != nil {
					doc.ContentType = "text/html"
					doc.CharacterSet = "UTF-8"
					location := "javascript:" + src[len("javascript:"):]
					r.setIFrameDocument(frame, doc)
					r.markIFrameSourceLoaded(frame)
					if win := r.iframeWindows[frame]; win != nil {
						_ = win.Set("document", r.wrapIFrameDocument(frame))
					}
					r.installExternalIFrameRuntime(frame, doc, location)
					if child := r.iframeChildRuntimes[frame]; child != nil {
						result, err := child.vm.RunString(scriptSource)
						if err == nil && result != nil && !goja.IsUndefined(result) {
							text := result.String()
							res, _ := dom.ParseBounded("<!DOCTYPE html><html><head></head><body></body></html>", dom.ParseLimits{Nodes: 100000, Depth: 128, Attributes: 100000, AttributeBytes: 1 << 20})
							if res != nil {
								res.ContentType = "text/html"
								res.CharacterSet = "UTF-8"
								if body := documentBodyOf(res); body != nil {
									body.AppendChild(res.NewText(text))
								}
								r.setIFrameDocument(frame, res)
								r.markIFrameSourceLoaded(frame)
								if win := r.iframeWindows[frame]; win != nil {
									_ = win.Set("document", r.wrapIFrameDocument(frame))
								}
								r.installExternalIFrameRuntime(frame, res, location)
							}
						}
					}
					doc = nil
				}
			} else if data, ok := r.objectURLSource(src); ok && len(data) <= maxObjectURLBytes {
				text := string(data)
				limits := dom.ParseLimits{Nodes: 100000, Depth: 128, Attributes: 100000, AttributeBytes: 1 << 20}
				if strings.HasPrefix(strings.TrimSpace(text), "<?xml") {
					doc, _ = ParseXMLDocumentBounded(text, "application/xhtml+xml", limits)
					if doc != nil {
						doc.ParserInput = text
					}
				} else {
					doc, _ = dom.ParseBounded(text, limits)
				}
			} else if r.iframeLoader != nil {
				doc, _ = r.iframeLoader(r.opts.URL, src)
			}
			if doc != nil {
				location := r.resolveURLString(src)
				if doc.FinalURL != "" {
					location = doc.FinalURL
					if parsed, err := url.Parse(r.resolveURLString(src)); err == nil && parsed.Fragment != "" {
						if finalParsed, err := url.Parse(location); err == nil && finalParsed.Fragment == "" {
							finalParsed.Fragment = parsed.Fragment
							finalParsed.RawFragment = parsed.RawFragment
							location = finalParsed.String()
						}
					}
					r.iframeLocations[frame] = location
				}
				r.setIFrameDocument(frame, doc)
				r.markIFrameSourceLoaded(frame)
				if win := r.iframeWindows[frame]; win != nil {
					_ = win.Set("document", r.wrapIFrameDocument(frame))
				}
				r.installExternalIFrameRuntime(frame, doc, location)
			}
		}
		if r.iframeLoadedSources[frame] == "" {
			r.markIFrameSourceLoaded(frame)
		}
		_ = r.iframeWindow(frame)
		r.dispatchWithWindowStep(frame, dom.NewTrustedEvent("load", false, false))
	}
}

func (r *Runtime) markIFrameSourceLoaded(frame *dom.Node) {
	if r.iframeLoadedSources == nil {
		r.iframeLoadedSources = make(map[*dom.Node]string)
	}
	r.iframeLoadedSources[frame] = iframeSourceKey(frame)
}

func (r *Runtime) navigateIFrameLocation(frame *dom.Node, reference string) {
	r.navigateIFrameLocationKind(frame, NavigationAssign, reference)
}

func (r *Runtime) navigateIFrameLocationKind(frame *dom.Node, kind NavigationKind, reference string) {
	if frame == nil || !frame.IsConnected() {
		return
	}
	base := r.documentURL()
	if current := r.iframeLocations[frame]; current != "" && current != "about:blank" && current != "about:srcdoc" {
		if parsed, err := url.Parse(current); err == nil {
			base = parsed
		}
	}
	ref, err := url.Parse(reference)
	if err != nil {
		return
	}
	if !ref.IsAbs() && base != nil {
		ref = base.ResolveReference(ref)
	}
	target := ref.String()
	if target == "" {
		return
	}
	r.cacheIFrameHistoryDocument(frame)
	if child := r.iframeChildRuntimes[frame]; child != nil {
		child.setLocation(target)
	}
	r.recordIFrameHistoryMode(frame, target, kind == NavigationReplace)
	reload := kind == NavigationReload
	if reload {
		if index := r.iframeHistoryIndex[frame]; index >= 0 {
			delete(r.iframeHistoryDocs[frame], index)
		}
	}
	r.scheduleIFrameNavigationMode(frame, target, reload)
}

func (r *Runtime) scheduleIFrameNavigation(frame *dom.Node, target string) {
	r.scheduleIFrameNavigationMode(frame, target, false)
}

func (r *Runtime) scheduleIFrameNavigationMode(frame *dom.Node, target string, reload bool) {
	if frame == nil || target == "" {
		return
	}
	if r.iframeLocations == nil {
		r.iframeLocations = make(map[*dom.Node]string)
	}
	if r.iframeLoadedSources[frame] == "" && !frame.HasAttribute("src") && !frame.HasAttribute("srcdoc") {
		if _, hasForm := r.iframeFormRequests[frame]; !hasForm {
			pending := r.pendingIFrames[:0]
			wasPending := false
			for _, queued := range r.pendingIFrames {
				if queued == frame {
					wasPending = true
					continue
				}
				pending = append(pending, queued)
			}
			r.pendingIFrames = pending
			if wasPending {
				r.markIFrameSourceLoaded(frame)
				_ = r.iframeWindow(frame)
				r.dispatchWithWindowStep(frame, dom.NewTrustedEvent("load", false, false))
			}
		}
	}
	r.iframeLocations[frame] = target
	delete(r.plannedIFrameGETURLs, frame)
	delete(r.iframeFormRequests, frame)
	pending := r.pendingIFrames[:0]
	for _, queued := range r.pendingIFrames {
		if queued != frame {
			pending = append(pending, queued)
		}
	}
	r.pendingIFrames = pending
	for form, formFrame := range r.formNavigationFrames {
		if formFrame == frame {
			delete(r.formNavigationFrames, form)
		}
	}
	navigationID := r.nextIFrameNavigationID(frame)
	r.QueueTask(func() {
		if r.iframeNavigationIDs[frame] != navigationID {
			return
		}
		if child := r.iframeChildRuntimes[frame]; child != nil {
			beforeUnload := dom.NewTrustedEvent("beforeunload", false, true)
			child.fireWindowListeners(beforeUnload, true)
			child.fireWindowListeners(beforeUnload, false)
		}
		if index := r.iframeHistoryIndex[frame]; index >= 0 && !reload {
			if doc := r.iframeHistoryDocs[frame][index]; doc != nil {
				frame.SetAttribute("src", target)
				r.setIFrameDocument(frame, doc)
				r.iframeLocations[frame] = target
				r.markIFrameSourceLoaded(frame)
				if win := r.iframeWindows[frame]; win != nil {
					_ = win.Set("document", r.wrapIFrameDocument(frame))
				}
				r.installExternalIFrameRuntime(frame, doc, target)
				r.dispatchWithWindowStep(frame, dom.NewTrustedEvent("load", false, false))
				return
			}
		}
		if wrapper, ok := r.wrapNode(frame).(*goja.Object); ok {
			frame.RemoveAttribute("srcdoc")
			_ = wrapper.Set("src", target)
			if reload {
				delete(r.iframeLoadedSources, frame)
			}
			r.queueIFrameLoad(frame)
			r.flushIFrameLoads()
		}
	})
}

func (r *Runtime) FlushIFrameLoads() {
	r.flushIFrameLoads()
}
