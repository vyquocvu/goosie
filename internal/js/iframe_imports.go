package js

import (
	"net/url"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) importChildNode(child *Runtime, source *goja.Object, node *dom.Node, seen map[*goja.Object]*goja.Object, depth int) goja.Value {
	if child == nil || source == nil || node == nil {
		return goja.Undefined()
	}
	if wrapper := r.existingParentNodeWrapper(child, source, node); wrapper != nil {
		return wrapper
	}
	if prior := r.iframeChildObjects[source]; prior != nil {
		if r.iframeImportedChildNodes == nil {
			r.iframeImportedChildNodes = make(map[*goja.Object]*dom.Node)
		}
		r.iframeImportedChildNodes[prior] = node
		return prior
	}
	if seen == nil {
		seen = make(map[*goja.Object]*goja.Object)
	}
	if prior := seen[source]; prior != nil {
		return prior
	}
	target := r.vm.NewObject()
	proxy := r.vm.NewProxy(target, &goja.ProxyTrapConfig{
		GetPrototypeOf: func(*goja.Object) *goja.Object {
			prototype := r.importChildValue(child, source.Prototype(), make(map[*goja.Object]*goja.Object), 0)
			if prototype == nil || goja.IsNull(prototype) || goja.IsUndefined(prototype) {
				return nil
			}
			return prototype.ToObject(r.vm)
		},
		Get: func(_ *goja.Object, property string, _ goja.Value) goja.Value {
			if property == "ownerDocument" && node.Type != dom.NodeDocument && node.Doc != nil {
				if frame := r.iframeForDocument(node.Doc); frame != nil {
					return r.wrapIFrameDocument(frame)
				}
				if owner := r.runtimeForDocument(node.Doc); owner == r {
					return r.wrapNode(&node.Doc.Node)
				}
			}
			if property == "attributes" && node.Element() {
				return r.attributesObject(node)
			}
			return r.importChildValue(child, source.Get(property), make(map[*goja.Object]*goja.Object), 0)
		},
		GetSym: func(_ *goja.Object, property *goja.Symbol, _ goja.Value) goja.Value {
			return r.importChildValue(child, source.GetSymbol(property), make(map[*goja.Object]*goja.Object), 0)
		},
		Set: func(_ *goja.Object, property string, assigned goja.Value, _ goja.Value) bool {
			if err := source.Set(property, child.importParentValue(r, assigned)); err != nil {
				if exception, ok := err.(*goja.Exception); ok {
					panic(child.importParentValue(r, exception.Value()))
				}
				panic(r.vm.NewGoError(err))
			}
			return true
		},
		Has: func(_ *goja.Object, property string) bool {
			return source.Get(property) != nil && !goja.IsUndefined(source.Get(property))
		},
	})
	proxyObject := r.vm.ToValue(proxy).ToObject(r.vm)
	seen[source] = proxyObject
	if r.iframeChildObjects == nil {
		r.iframeChildObjects = make(map[*goja.Object]*goja.Object)
	}
	r.iframeChildObjects[source] = proxyObject
	if r.iframeImportedChildNodes == nil {
		r.iframeImportedChildNodes = make(map[*goja.Object]*dom.Node)
	}
	r.iframeImportedChildNodes[proxyObject] = node
	if child.iframeImportedParentValues == nil {
		child.iframeImportedParentValues = make(map[*goja.Object]*goja.Object)
	}
	child.iframeImportedParentValues[proxyObject] = source
	if child.iframeParentObjects == nil {
		child.iframeParentObjects = make(map[*goja.Object]goja.Value)
	}
	child.iframeParentObjects[proxyObject] = source
	if r.iframeParentObjects == nil {
		r.iframeParentObjects = make(map[*goja.Object]goja.Value)
	}
	r.iframeParentObjects[proxyObject] = source
	if prototype := source.Prototype(); prototype != nil {
		importedPrototype := r.importChildValue(child, prototype, seen, depth+1)
		if importedPrototype != nil && !goja.IsUndefined(importedPrototype) && !goja.IsNull(importedPrototype) {
			_ = target.SetPrototype(importedPrototype.ToObject(r.vm))
		}
	}
	for _, key := range source.Keys() {
		if key == "__nid__" || key == "nodeType" {
			_ = target.Set(key, source.Get(key))
		}
	}
	return proxyObject
}

func (r *Runtime) existingParentNodeWrapper(child *Runtime, source *goja.Object, node *dom.Node) goja.Value {
	if child == nil || source == nil || node == nil {
		return nil
	}
	if r.iframeForDocument(node.Doc) == nil {
		return nil
	}
	nid, exists := r.wrapCache[node]
	var wrapper *goja.Object
	if exists {
		wrapper = r.nodeWrappers[nid]
	}
	if wrapper == nil {
		if child.customElementInstances[node] != nil || child.isFailedCustomElement(node) {
			return nil
		}
		if source.Prototype() != child.protoForNode(node) {
			return nil
		}
		value, ok := r.wrapNodeLocal(node).(*goja.Object)
		if !ok {
			return nil
		}
		wrapper = value
	}
	if r.iframeChildObjects == nil {
		r.iframeChildObjects = make(map[*goja.Object]*goja.Object)
	}
	r.iframeChildObjects[source] = wrapper
	if r.iframeImportedChildNodes == nil {
		r.iframeImportedChildNodes = make(map[*goja.Object]*dom.Node)
	}
	r.iframeImportedChildNodes[wrapper] = node
	if child.iframeImportedParentValues == nil {
		child.iframeImportedParentValues = make(map[*goja.Object]*goja.Object)
	}
	child.iframeImportedParentValues[wrapper] = source
	if child.iframeParentObjects == nil {
		child.iframeParentObjects = make(map[*goja.Object]goja.Value)
	}
	child.iframeParentObjects[wrapper] = source
	if r.iframeParentObjects == nil {
		r.iframeParentObjects = make(map[*goja.Object]goja.Value)
	}
	r.iframeParentObjects[wrapper] = source
	return wrapper
}

func (r *Runtime) syncImportedNodePrototype(child *Runtime, value goja.Value) {
	if child == nil || value == nil {
		return
	}
	wrapper, ok := value.(*goja.Object)
	if !ok {
		return
	}
	source := child.iframeImportedParentValues[wrapper]
	if source == nil {
		return
	}
	node := child.getNode(source)
	if node == nil || r.getNode(wrapper) != node {
		return
	}
	prototype := r.importChildValue(child, source.Prototype(), make(map[*goja.Object]*goja.Object), 0)
	if imported, ok := prototype.(*goja.Object); ok {
		_ = wrapper.SetPrototype(imported)
	}
}

func inheritedSymbolValue(object *goja.Object, property *goja.Symbol) goja.Value {
	for current := object; current != nil; current = current.Prototype() {
		if value := current.GetSymbol(property); value != nil && !goja.IsUndefined(value) {
			return value
		}
	}
	return goja.Undefined()
}

func (r *Runtime) importedObjectRealm(object *goja.Object) *Runtime {
	if object == nil {
		return r
	}
	if realm := r.iframeImportedObjectRealms[object]; realm != nil {
		return realm
	}
	if realm := r.iframeImportedFunctionRealms[object]; realm != nil {
		return realm
	}
	return r
}

func (r *Runtime) rememberImportedObjectRealm(imported, source *goja.Object, sourceRuntime *Runtime) {
	if imported == nil || source == nil || sourceRuntime == nil {
		return
	}
	if r.iframeImportedObjectRealms == nil {
		r.iframeImportedObjectRealms = make(map[*goja.Object]*Runtime)
	}
	r.iframeImportedObjectRealms[imported] = sourceRuntime.importedObjectRealm(source)
}

func (r *Runtime) withEventListenerInvocation(run func()) {
	root := r
	for root.iframeParent != nil {
		root = root.iframeParent
	}
	root.iframeEventListenerInvocationDepth++
	defer func() { root.iframeEventListenerInvocationDepth-- }()
	run()
}

func (r *Runtime) runInChild(child *Runtime, fn func()) {
	defer func() {
		if recovered := recover(); recovered != nil {
			switch exception := recovered.(type) {
			case *goja.Exception:
				panic(r.importChildValue(child, exception.Value(), make(map[*goja.Object]*goja.Object), 0))
			case goja.Value:
				panic(r.importChildValue(child, exception, make(map[*goja.Object]*goja.Object), 0))
			default:
				panic(recovered)
			}
		}
	}()
	fn()
}

func importRuntimeValue(source, destination *Runtime, value goja.Value) goja.Value {
	if source == nil || destination == nil || source == destination || value == nil {
		return value
	}
	ancestors := func(runtime *Runtime) []*Runtime {
		var result []*Runtime
		for current := runtime; current != nil; current = current.iframeParent {
			result = append(result, current)
		}
		return result
	}
	sourcePath := ancestors(source)
	destinationPath := ancestors(destination)
	commonIndex, destinationCommonIndex := -1, -1
	for i, current := range sourcePath {
		for j, candidate := range destinationPath {
			if current == candidate {
				commonIndex, destinationCommonIndex = i, j
				break
			}
		}
		if commonIndex >= 0 {
			break
		}
	}
	if commonIndex < 0 {
		return value
	}
	currentValue := value
	for i := 0; i < commonIndex; i++ {
		child, parent := sourcePath[i], sourcePath[i+1]
		currentValue = parent.importChildValue(child, currentValue, make(map[*goja.Object]*goja.Object), 0)
	}
	for i := destinationCommonIndex - 1; i >= 0; i-- {
		child, parent := destinationPath[i], destinationPath[i+1]
		currentValue = child.importParentValue(parent, currentValue)
	}
	return currentValue
}

func (r *Runtime) importChildValue(child *Runtime, value goja.Value, seen map[*goja.Object]*goja.Object, depth int) goja.Value {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return value
	}
	if object, ok := value.(*goja.Object); ok {
		if depth == 0 && len(seen) == 0 {
			if r.importingChildValues[object] {
				return value
			}
			if r.importingChildValues == nil {
				r.importingChildValues = map[*goja.Object]bool{}
			}
			r.importingChildValues[object] = true
			defer delete(r.importingChildValues, object)
		}
		if parentValue, exists := child.iframeParentObjects[object]; exists {
			return parentValue
		}
		if _, isCustomElementRegistry := child.customElementRegistryObjects[object]; isCustomElementRegistry {
			if proxy := r.iframeChildObjects[object]; proxy != nil {
				return proxy
			}
			proxy := r.vm.NewProxy(r.vm.NewObject(), &goja.ProxyTrapConfig{
				Get: func(_ *goja.Object, property string, _ goja.Value) goja.Value {
					return r.importChildValue(child, object.Get(property), make(map[*goja.Object]*goja.Object), 0)
				},
				Set: func(_ *goja.Object, property string, assigned goja.Value, _ goja.Value) bool {
					return object.Set(property, child.importParentValue(r, assigned)) == nil
				},
				Has: func(_ *goja.Object, property string) bool {
					return object.Get(property) != nil && !goja.IsUndefined(object.Get(property))
				},
			})
			proxyValue := r.vm.ToValue(proxy).ToObject(r.vm)
			if r.iframeChildObjects == nil {
				r.iframeChildObjects = make(map[*goja.Object]*goja.Object)
			}
			r.iframeChildObjects[object] = proxyValue
			if child.iframeParentObjects == nil {
				child.iframeParentObjects = make(map[*goja.Object]goja.Value)
			}
			child.iframeParentObjects[proxyValue] = object
			return proxyValue
		}
		if node := child.getNode(value); node != nil {
			if wrapper := r.existingParentNodeWrapper(child, object, node); wrapper != nil {
				return wrapper
			}
		}
		if existing := r.iframeChildObjects[object]; existing != nil {
			return existing
		}
		if broadcastChannelForTarget(child, object) != nil {
			return r.importChildBroadcastChannel(child, object, seen, depth)
		}
	}
	if value.StrictEquals(child.vm.GlobalObject()) && child.iframeParent == r {
		return r.iframeWindow(child.iframeParentFrame)
	}
	if object, ok := value.(*goja.Object); ok {
		if node := child.getNode(value); node != nil {
			if node.Type == dom.NodeDocument && node.Doc != nil {
				if documentURL := child.detachedDocumentURLs[node.Doc]; documentURL != nil {
					if r.detachedDocumentURLs == nil {
						r.detachedDocumentURLs = make(map[*dom.Document]*url.URL)
					}
					copyURL := *documentURL
					r.detachedDocumentURLs[node.Doc] = &copyURL
				}
			}
			return r.importChildNode(child, object, node, seen, depth)
		}
		if code := object.Get("code"); code != nil && !goja.IsUndefined(code) && code.ToInteger() != 0 {
			target := r.vm.NewObject()
			if prototype := r.importChildValue(child, object.Prototype(), seen, depth+1); prototype != nil && !goja.IsUndefined(prototype) && !goja.IsNull(prototype) {
				_ = target.SetPrototype(prototype.ToObject(r.vm))
			}
			proxy := r.vm.NewProxy(target, &goja.ProxyTrapConfig{
				Get: func(_ *goja.Object, property string, _ goja.Value) goja.Value {
					return r.importChildValue(child, object.Get(property), make(map[*goja.Object]*goja.Object), 0)
				},
				Has: func(_ *goja.Object, property string) bool {
					return object.Get(property) != nil && !goja.IsUndefined(object.Get(property))
				},
			})
			proxyValue := r.vm.ToValue(proxy).ToObject(r.vm)
			if r.iframeChildObjects == nil {
				r.iframeChildObjects = make(map[*goja.Object]*goja.Object)
			}
			r.iframeChildObjects[object] = proxyValue
			return proxyValue
		}
		if _, callable := goja.AssertFunction(value); !callable && object.ClassName() == "Error" {
			if errorValue := object.Get("name"); errorValue != nil && !goja.IsUndefined(errorValue) {
				switch errorValue.String() {
				case "Error", "EvalError", "RangeError", "ReferenceError", "SyntaxError", "TypeError", "URIError", "AggregateError":
					if message := object.Get("message"); message != nil && !goja.IsUndefined(message) {
						target := r.vm.NewObject()
						if prototype := r.importChildValue(child, object.Prototype(), seen, depth+1); prototype != nil && !goja.IsUndefined(prototype) && !goja.IsNull(prototype) {
							_ = target.SetPrototype(prototype.ToObject(r.vm))
						}
						proxy := r.vm.NewProxy(target, &goja.ProxyTrapConfig{
							Get: func(_ *goja.Object, property string, _ goja.Value) goja.Value {
								return r.importChildValue(child, object.Get(property), make(map[*goja.Object]*goja.Object), 0)
							},
							Has: func(_ *goja.Object, property string) bool {
								return object.Get(property) != nil && !goja.IsUndefined(object.Get(property))
							},
						})
						proxyValue := r.vm.ToValue(proxy).ToObject(r.vm)
						if r.iframeChildObjects == nil {
							r.iframeChildObjects = make(map[*goja.Object]*goja.Object)
						}
						r.iframeChildObjects[object] = proxyValue
						return proxyValue
					}
				}
			}
		}
		if object.ClassName() == "Array" {
			if prior := seen[object]; prior != nil {
				return prior
			}
			array := r.vm.NewArray()
			seen[object] = array
			r.importChildOwnProperties(child, object, array, seen, depth+1)
			if length := object.Get("length"); length != nil && !goja.IsUndefined(length) {
				_ = array.Set("length", length.ToInteger())
			}
			return array
		}
		if getRange(object) != nil {
			if proxy := r.iframeChildObjects[object]; proxy != nil {
				return proxy
			}
			target := r.vm.NewObject()
			if constructor, ok := r.vm.Get("Range").(*goja.Object); ok {
				if prototype, ok := constructor.Get("prototype").(*goja.Object); ok {
					_ = target.SetPrototype(prototype)
				}
			}
			proxy := r.vm.NewProxy(target, &goja.ProxyTrapConfig{
				Get: func(_ *goja.Object, property string, _ goja.Value) goja.Value {
					return r.importChildValue(child, object.Get(property), make(map[*goja.Object]*goja.Object), 0)
				},
				Set: func(_ *goja.Object, property string, assigned goja.Value, _ goja.Value) bool {
					return object.Set(property, child.importParentValue(r, assigned)) == nil
				},
				Has: func(_ *goja.Object, property string) bool {
					return object.Get(property) != nil && !goja.IsUndefined(object.Get(property))
				},
			})
			proxyValue := r.vm.ToValue(proxy).ToObject(r.vm)
			if r.iframeChildObjects == nil {
				r.iframeChildObjects = make(map[*goja.Object]*goja.Object)
			}
			r.iframeChildObjects[object] = proxyValue
			return proxyValue
		}
		if fn, ok := goja.AssertFunction(value); ok {
			if prior := seen[object]; prior != nil {
				return prior
			}
			var bridgedFunction *goja.Object
			invoke := func(this goja.Value, arguments []goja.Value) goja.Value {
				previousCaller := child.callerRealm
				child.callerRealm = r
				defer func() { child.callerRealm = previousCaller }()
				previousEvent := child.legacyWindowEvent
				inheritedEvent := r.legacyWindowEvent
				if r.iframeEventContext != nil && !goja.IsUndefined(r.iframeEventContext) {
					inheritedEvent = r.iframeEventContext
				}
				if inheritedEvent == nil {
					child.legacyWindowEvent = goja.Undefined()
				} else {
					child.legacyWindowEvent = child.importParentValue(r, inheritedEvent)
				}
				defer func() { child.legacyWindowEvent = previousEvent }()
				if child.iframeParent == r && child.iframeParentFrame != nil {
					for key, assigned := range r.iframeWindowWrites[child.iframeParentFrame] {
						childValue := child.importParentValue(r, assigned)
						if err := child.vm.Set(key, childValue); err != nil {
							panic(r.vm.NewGoError(err))
						}
						if childWindow, ok := child.vm.Get("window").(*goja.Object); ok {
							_ = childWindow.Set(key, childValue)
						}
					}
				}
				args := make([]goja.Value, len(arguments))
				for i, arg := range arguments {
					args[i] = child.importParentValue(r, arg)
				}
				childThis := child.importParentValue(r, this)
				result, err := fn(childThis, args...)
				if err != nil {
					if sourceRealm := r.iframeAccessorFunctions[bridgedFunction]; sourceRealm != nil {
						panic(r.importCrossRealmException(sourceRealm, err))
					}
					errorRealm := child
					if bridgedFunction != nil {
						if sourceRealm := r.iframeImportedFunctionRealms[bridgedFunction]; sourceRealm != nil {
							errorRealm = sourceRealm
						}
					}
					if exception, ok := err.(*goja.Exception); ok {
						panic(importRuntimeValue(errorRealm, r, exception.Value()))
					}
					panic(r.vm.NewGoError(err))
				}
				for _, argument := range arguments {
					r.syncImportedNodePrototype(child, argument)
				}
				r.syncImportedNodePrototype(child, this)
				if child.iframeParent == r && child.iframeParentFrame != nil {
					r.markIFrameGlobalsDirty(child.iframeParentFrame)
				}
				return r.importChildValue(child, result, make(map[*goja.Object]*goja.Object), 0)
			}
			functionConstructor, ok := goja.AssertConstructor(r.vm.Get("Function"))
			if !ok {
				return goja.Undefined()
			}
			target, err := functionConstructor(nil, r.vm.ToValue("return function(){}"))
			if err != nil {
				return goja.Undefined()
			}
			proxy := r.vm.NewProxy(target, &goja.ProxyTrapConfig{
				GetPrototypeOf: func(*goja.Object) *goja.Object {
					sourcePrototype := object.Prototype()
					if sourcePrototype == nil {
						return nil
					}
					imported := r.importChildValue(child, sourcePrototype, make(map[*goja.Object]*goja.Object), 0)
					prototype, _ := imported.(*goja.Object)
					return prototype
				},
				Get: func(_ *goja.Object, property string, _ goja.Value) goja.Value {
					if property == "prototype" {
						return target.Get(property)
					}
					if property == "arguments" || property == "caller" {
						return target.Get(property)
					}
					return r.importChildValue(child, object.Get(property), make(map[*goja.Object]*goja.Object), 0)
				},
				GetSym: func(_ *goja.Object, property *goja.Symbol, _ goja.Value) goja.Value {
					if property != goja.SymHasInstance {
						return r.importChildValue(child, inheritedSymbolValue(object, property), make(map[*goja.Object]*goja.Object), 0)
					}
					childFunctionPrototype := child.vm.Get("Function").ToObject(child.vm).Get("prototype").ToObject(child.vm)
					hasInstance := inheritedSymbolValue(object, property)
					if !hasInstance.StrictEquals(childFunctionPrototype.GetSymbol(property)) {
						return r.importChildValue(child, hasInstance, make(map[*goja.Object]*goja.Object), 0)
					}
					return r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
						constructor, ok := call.This.(*goja.Object)
						if !ok {
							return r.vm.ToValue(false)
						}
						prototype, ok := constructor.Get("prototype").(*goja.Object)
						if !ok {
							panic(r.vm.NewTypeError("Function has non-object prototype in instanceof check"))
						}
						instance, ok := call.Argument(0).(*goja.Object)
						if !ok {
							return r.vm.ToValue(false)
						}
						for current := instance.Prototype(); current != nil; current = current.Prototype() {
							if current == prototype {
								return r.vm.ToValue(true)
							}
						}
						return r.vm.ToValue(false)
					})
				},
				Apply: func(_ *goja.Object, this goja.Value, arguments []goja.Value) goja.Value {
					return invoke(this, arguments)
				},
				Set: func(_ *goja.Object, property string, assigned goja.Value, _ goja.Value) bool {
					if property == "prototype" {
						childValue := child.importParentValue(r, assigned)
						if err := object.Set(property, childValue); err != nil {
							return false
						}
					}
					return target.Set(property, assigned) == nil
				},
				Construct: func(_ *goja.Object, arguments []goja.Value, newTarget *goja.Object) *goja.Object {
					constructor, ok := goja.AssertConstructor(value)
					if !ok {
						panic(r.vm.NewTypeError("Cross-realm value is not a constructor"))
					}
					args := make([]goja.Value, len(arguments))
					for i, arg := range arguments {
						args[i] = child.importParentValue(r, arg)
					}
					importedNewTarget := child.importParentNewTarget(r, newTarget)
					instance, err := constructor(importedNewTarget, args...)
					if err != nil {
						if len(r.customConstructionCrossRealmException) != 0 {
							index := len(r.customConstructionCrossRealmException) - 1
							r.customConstructionCrossRealmException[index] = true
							if index < len(r.customConstructionCrossRealmErrors) {
								r.customConstructionCrossRealmErrors[index] = err
							}
							if index < len(r.customConstructionCrossRealmErrorRuntimes) {
								r.customConstructionCrossRealmErrorRuntimes[index] = child
							}
						} else {
							child.reportWindowException(err)
						}
						return child.vm.NewObject()
					}
					imported := r.importChildValue(child, instance, make(map[*goja.Object]*goja.Object), 0)
					return imported.ToObject(r.vm)
				},
			})
			proxyValue := r.vm.ToValue(proxy)
			if proxyObject, ok := proxyValue.(*goja.Object); ok {
				bridgedFunction = proxyObject
				seen[object] = proxyObject
				if r.iframeChildObjects == nil {
					r.iframeChildObjects = make(map[*goja.Object]*goja.Object)
				}
				r.iframeChildObjects[object] = proxyObject
				if child.iframeImportedParentValues == nil {
					child.iframeImportedParentValues = make(map[*goja.Object]*goja.Object)
				}
				child.iframeImportedParentValues[proxyObject] = object
				prototype := r.importChildValue(child, object.Get("prototype"), seen, depth+1)
				if err := target.Set("prototype", prototype); err != nil {
					return goja.Undefined()
				}
				if r.iframeImportedFunctionRealms == nil {
					r.iframeImportedFunctionRealms = make(map[*goja.Object]*Runtime)
				}
				realm := child.iframeImportedFunctionRealms[object]
				if realm == nil {
					realm = child
				}
				r.iframeImportedFunctionRealms[proxyObject] = realm
			}
			return proxyValue
		}
		if depth >= 8 {
			return goja.Undefined()
		}
		if prior := seen[object]; prior != nil {
			return prior
		}
		copy := r.vm.NewObject()
		seen[object] = copy
		r.rememberImportedObjectRealm(copy, object, child)
		if r.iframeChildObjects == nil {
			r.iframeChildObjects = make(map[*goja.Object]*goja.Object)
		}
		r.iframeChildObjects[object] = copy
		if child.iframeImportedParentValues == nil {
			child.iframeImportedParentValues = make(map[*goja.Object]*goja.Object)
		}
		child.iframeImportedParentValues[copy] = object
		if r.iframeParentObjects == nil {
			r.iframeParentObjects = make(map[*goja.Object]goja.Value)
		}
		r.iframeParentObjects[copy] = object
		if sourcePrototype := object.Prototype(); sourcePrototype != nil {
			importedPrototype := r.importChildValue(child, sourcePrototype, seen, depth+1)
			if prototype, ok := importedPrototype.(*goja.Object); ok {
				_ = copy.SetPrototype(prototype)
			}
		}
		r.importChildOwnProperties(child, object, copy, seen, depth+1)
		if object.ClassName() == "Error" {
			name := object.Get("name")
			if name != nil && !goja.IsUndefined(name) {
				switch name.String() {
				case "Error", "EvalError", "RangeError", "ReferenceError", "SyntaxError", "TypeError", "URIError", "AggregateError":
					_ = copy.Set("name", name.String())
					if message := object.Get("message"); message != nil && !goja.IsUndefined(message) {
						_ = copy.Set("message", message.String())
					}
				}
			}
		}
		return copy
	}
	return r.vm.ToValue(value.Export())
}

func (r *Runtime) importChildBroadcastChannel(child *Runtime, source *goja.Object, seen map[*goja.Object]*goja.Object, depth int) goja.Value {
	if child == nil || source == nil || depth > 8 {
		return goja.Undefined()
	}
	if prior := r.iframeChildObjects[source]; prior != nil {
		return prior
	}
	if seen == nil {
		seen = make(map[*goja.Object]*goja.Object)
	}
	if prior := seen[source]; prior != nil {
		return prior
	}
	target := r.vm.NewObject()
	proxy := r.vm.NewProxy(target, &goja.ProxyTrapConfig{
		GetPrototypeOf: func(*goja.Object) *goja.Object {
			prototype := r.importChildValue(child, source.Prototype(), make(map[*goja.Object]*goja.Object), 0)
			if prototype == nil || goja.IsNull(prototype) || goja.IsUndefined(prototype) {
				return nil
			}
			return prototype.ToObject(r.vm)
		},
		Get: func(_ *goja.Object, property string, _ goja.Value) goja.Value {
			return r.importChildValue(child, source.Get(property), make(map[*goja.Object]*goja.Object), 0)
		},
		GetSym: func(_ *goja.Object, property *goja.Symbol, _ goja.Value) goja.Value {
			return r.importChildValue(child, source.GetSymbol(property), make(map[*goja.Object]*goja.Object), 0)
		},
		Set: func(_ *goja.Object, property string, assigned goja.Value, _ goja.Value) bool {
			return source.Set(property, child.importParentValue(r, assigned)) == nil
		},
		SetSym: func(_ *goja.Object, property *goja.Symbol, assigned goja.Value, _ goja.Value) bool {
			return source.SetSymbol(property, child.importParentValue(r, assigned)) == nil
		},
		Has: func(_ *goja.Object, property string) bool {
			value := source.Get(property)
			return value != nil && !goja.IsUndefined(value)
		},
		HasSym: func(_ *goja.Object, property *goja.Symbol) bool {
			value := source.GetSymbol(property)
			return value != nil && !goja.IsUndefined(value)
		},
	})
	proxyObject := r.vm.ToValue(proxy).ToObject(r.vm)
	seen[source] = proxyObject
	if r.iframeChildObjects == nil {
		r.iframeChildObjects = make(map[*goja.Object]*goja.Object)
	}
	r.iframeChildObjects[source] = proxyObject
	if child.iframeImportedParentValues == nil {
		child.iframeImportedParentValues = make(map[*goja.Object]*goja.Object)
	}
	child.iframeImportedParentValues[proxyObject] = source
	return proxyObject
}

func (r *Runtime) importChildAccessorFunction(child *Runtime, value goja.Value, seen map[*goja.Object]*goja.Object, depth int) goja.Value {
	imported := r.importChildValue(child, value, seen, depth)
	if object, ok := imported.(*goja.Object); ok {
		if _, callable := goja.AssertFunction(object); !callable {
			return imported
		}
		if r.iframeAccessorFunctions == nil {
			r.iframeAccessorFunctions = make(map[*goja.Object]*Runtime)
		}
		r.iframeAccessorFunctions[object] = child
	}
	return imported
}

func (r *Runtime) importChildOwnProperties(child *Runtime, source, target *goja.Object, seen map[*goja.Object]*goja.Object, depth int) {
	if child == nil || source == nil || target == nil {
		return
	}
	objectConstructor := child.vm.Get("Object").ToObject(child.vm)
	getDescriptor, ok := goja.AssertFunction(objectConstructor.Get("getOwnPropertyDescriptor"))
	if !ok {
		return
	}
	buildDescriptor := func(sourceDescriptor *goja.Object) goja.PropertyDescriptor {
		descriptor := goja.PropertyDescriptor{}
		if value := sourceDescriptor.Get("get"); value != nil && !goja.IsUndefined(value) {
			descriptor.Getter = r.importChildAccessorFunction(child, value, seen, depth+1)
		}
		if value := sourceDescriptor.Get("set"); value != nil && !goja.IsUndefined(value) {
			descriptor.Setter = r.importChildAccessorFunction(child, value, seen, depth+1)
		}
		if descriptor.Getter == nil && descriptor.Setter == nil {
			value := sourceDescriptor.Get("value")
			if value == nil {
				value = goja.Undefined()
			}
			descriptor.Value = r.importChildValue(child, value, seen, depth+1)
		}
		if value := sourceDescriptor.Get("writable"); value != nil && !goja.IsUndefined(value) {
			descriptor.Writable = goja.ToFlag(value.ToBoolean())
		}
		if value := sourceDescriptor.Get("enumerable"); value != nil && !goja.IsUndefined(value) {
			descriptor.Enumerable = goja.ToFlag(value.ToBoolean())
		}
		if value := sourceDescriptor.Get("configurable"); value != nil && !goja.IsUndefined(value) {
			descriptor.Configurable = goja.ToFlag(value.ToBoolean())
		}
		return descriptor
	}
	defineCopied := func(descriptor goja.PropertyDescriptor, targetKey goja.Value, targetSymbol *goja.Symbol) {
		if targetSymbol != nil {
			r.defineOwnSymbolProperty(target, targetSymbol, descriptor)
		} else if targetKey != nil {
			r.defineOwnProperty(target, targetKey.String(), descriptor)
		}
	}
	copyProperty := func(sourceKey goja.Value, targetKey goja.Value, targetSymbol *goja.Symbol) {
		descriptorValue, err := getDescriptor(goja.Undefined(), source, sourceKey)
		if err != nil || goja.IsUndefined(descriptorValue) || goja.IsNull(descriptorValue) {
			return
		}
		defineCopied(buildDescriptor(descriptorValue.ToObject(child.vm)), targetKey, targetSymbol)
	}
	var descriptorsObj *goja.Object
	if getAll, hasAll := goja.AssertFunction(objectConstructor.Get("getOwnPropertyDescriptors")); hasAll {
		if allValue, err := getAll(goja.Undefined(), source); err == nil && allValue != nil && !goja.IsUndefined(allValue) && !goja.IsNull(allValue) {
			descriptorsObj = allValue.ToObject(child.vm)
		}
	}
	for _, key := range source.GetOwnPropertyNames() {
		if descriptorsObj != nil {
			descriptorValue := descriptorsObj.Get(key)
			if descriptorValue == nil || goja.IsUndefined(descriptorValue) || goja.IsNull(descriptorValue) {
				continue
			}
			descriptor := buildDescriptor(descriptorValue.ToObject(child.vm))
			if descriptor.Getter != nil || descriptor.Setter != nil {
				getter := descriptor.Getter
				if getter == nil {
					getter = goja.Undefined()
				}
				setter := descriptor.Setter
				if setter == nil {
					setter = goja.Undefined()
				}
				_ = target.DefineAccessorProperty(key, getter, setter, descriptor.Configurable, descriptor.Enumerable)
			} else if descriptor.Writable != goja.FLAG_NOT_SET {
				value := descriptor.Value
				if value == nil {
					value = goja.Undefined()
				}
				_ = target.DefineDataProperty(key, value, descriptor.Writable, descriptor.Configurable, descriptor.Enumerable)
			} else {
				defineCopied(descriptor, r.vm.ToValue(key), nil)
			}
			continue
		}
		name := child.vm.ToValue(key)
		copyProperty(name, r.vm.ToValue(key), nil)
	}
	copyProperty(child.vm.ToValue("length"), r.vm.ToValue("length"), nil)
	childSymbols := child.vm.Get("Symbol").ToObject(child.vm)
	parentSymbols := r.vm.Get("Symbol").ToObject(r.vm)
	for _, symbol := range source.Symbols() {
		var targetSymbol *goja.Symbol
		for _, name := range []string{"iterator", "asyncIterator", "toStringTag", "hasInstance", "isConcatSpreadable", "match", "matchAll", "replace", "search", "species", "split", "toPrimitive", "unscopables"} {
			childSymbol := childSymbols.Get(name)
			if childSymbol != nil && childSymbol.StrictEquals(symbol) {
				targetSymbol, _ = parentSymbols.Get(name).(*goja.Symbol)
				break
			}
		}
		if targetSymbol != nil {
			copyProperty(child.vm.ToValue(symbol), nil, targetSymbol)
		}
	}
}

func (child *Runtime) importParentValue(parent *Runtime, value goja.Value) goja.Value {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return value
	}
	if object, ok := value.(*goja.Object); ok {
		if imported := child.iframeImportedParentValues[object]; imported != nil {
			return imported
		}
	}
	var parentDocument *dom.Document
	if node := parent.getNode(value); node != nil {
		if node.Type != dom.NodeDocument || node.Doc == nil {
			return child.wrapNode(node)
		}
		parentDocument = node.Doc
	}
	if child.iframeParent == parent && child.iframeParentFrame != nil {
		if window := parent.iframeWindows[child.iframeParentFrame]; window != nil && value.StrictEquals(window) {
			return child.vm.GlobalObject()
		}
	}
	if value.StrictEquals(parent.vm.GlobalObject()) && child.iframeParent == parent && child.iframeParentWindow != nil {
		return child.iframeParentWindow
	}
	if source, ok := value.(*goja.Object); ok {
		if _, callable := goja.AssertFunction(source); callable {
			if sourceRealm, original := findImportedFunctionSource(parent, source); sourceRealm != nil {
				if _, originalCallable := goja.AssertFunction(original); originalCallable {
					if sourceRealm == child {
						return original
					}
					return child.importSiblingFunction(sourceRealm, original)
				}
			}
		}
		if _, constructible := goja.AssertConstructor(source); constructible {
			return child.importParentConstructor(parent, source)
		}
	}
	if fn, ok := goja.AssertFunction(value); ok {
		invoke := func(this goja.Value, arguments []goja.Value) goja.Value {
			previousCaller := child.callerRealm
			child.callerRealm = parent
			defer func() { child.callerRealm = previousCaller }()
			previousContext := parent.iframeEventContext
			previousLegacyEvent := parent.legacyWindowEvent
			preserveErrorEvent := false
			eventContext := child.legacyWindowEvent
			if child.iframeEventContext != nil && !goja.IsUndefined(child.iframeEventContext) {
				eventContext = child.iframeEventContext
			}
			if eventContext != nil && !goja.IsUndefined(eventContext) {
				importedEvent := parent.importChildValue(child, eventContext, make(map[*goja.Object]*goja.Object), 0)
				parent.iframeEventContext = importedEvent
				propagateLegacyEvent := !parent.reportingWindowError
				if propagateLegacyEvent {
					parent.legacyWindowEvent = importedEvent
					if importedObject, ok := importedEvent.(*goja.Object); ok {
						preserveErrorEvent = importedObject.Get("type") != nil && importedObject.Get("type").String() == "error"
					}
				}
				defer func() {
					parent.iframeEventContext = previousContext
					if propagateLegacyEvent && !preserveErrorEvent {
						parent.legacyWindowEvent = previousLegacyEvent
					}
				}()
			}
			args := make([]goja.Value, len(arguments))
			seen := make(map[*goja.Object]*goja.Object)
			for i, arg := range arguments {
				args[i] = parent.importChildValue(child, arg, seen, 0)
			}
			if preserveErrorEvent && len(args) > 0 {
				if event, ok := args[0].(*goja.Object); ok && event.Get("type") != nil && event.Get("type").String() == "error" {
					parent.legacyWindowEvent = args[0]
				}
			}
			importedThis := parent.importChildValue(child, this, make(map[*goja.Object]*goja.Object), 0)
			result, err := fn(importedThis, args...)
			if err != nil {
				if exception, ok := err.(*goja.Exception); ok {
					panic(importRuntimeValue(parent, child, exception.Value()))
				}
				panic(child.vm.NewGoError(err))
			}
			return child.importParentValue(parent, result)
		}
		importedFunction := child.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return invoke(call.This, call.Arguments)
		})
		if importedObject, ok := importedFunction.(*goja.Object); ok {
			if sourceObject, ok := value.(*goja.Object); ok {
				if child.iframeImportedParentValues == nil {
					child.iframeImportedParentValues = make(map[*goja.Object]*goja.Object)
				}
				child.iframeImportedParentValues[sourceObject] = importedObject
				if child.iframeParentObjects == nil {
					child.iframeParentObjects = make(map[*goja.Object]goja.Value)
				}
				child.iframeParentObjects[importedObject] = value
			}
			if child.iframeImportedFunctionRealms == nil {
				child.iframeImportedFunctionRealms = make(map[*goja.Object]*Runtime)
			}
			realm := parent
			if sourceObject, ok := value.(*goja.Object); ok {
				if sourceRealm := parent.iframeImportedFunctionRealms[sourceObject]; sourceRealm != nil {
					realm = sourceRealm
				}
			}
			child.iframeImportedFunctionRealms[importedObject] = realm
		}
		return importedFunction
	}

	if object, ok := value.(*goja.Object); ok {
		if imported := child.iframeImportedParentValues[object]; imported != nil {
			return imported
		}
		target := child.vm.NewObject()
		if parentDocument != nil {
			if wrapped := child.wrapDetachedDocument(parentDocument); wrapped != nil && !goja.IsNull(wrapped) && !goja.IsUndefined(wrapped) {
				target = wrapped.ToObject(child.vm)
			}
		} else if prototype := object.Prototype(); prototype != nil {
			if importedPrototype, ok := child.importParentValue(parent, prototype).(*goja.Object); ok {
				_ = target.SetPrototype(importedPrototype)
			}
		}
		proxy := child.vm.NewProxy(target, &goja.ProxyTrapConfig{
			Get: func(_ *goja.Object, property string, _ goja.Value) goja.Value {
				return child.importParentValue(parent, object.Get(property))
			},
			Set: func(_ *goja.Object, property string, assigned goja.Value, _ goja.Value) bool {
				return object.Set(property, parent.importChildValue(child, assigned, make(map[*goja.Object]*goja.Object), 0)) == nil
			},
			Has: func(_ *goja.Object, property string) bool {
				return object.Get(property) != nil && !goja.IsUndefined(object.Get(property))
			},
		})
		proxyValue := child.vm.ToValue(proxy)
		if proxyObject, ok := proxyValue.(*goja.Object); ok {
			if child.iframeImportedParentValues == nil {
				child.iframeImportedParentValues = make(map[*goja.Object]*goja.Object)
			}
			child.iframeImportedParentValues[object] = proxyObject
			if child.iframeParentObjects == nil {
				child.iframeParentObjects = make(map[*goja.Object]goja.Value)
			}
			child.iframeParentObjects[proxyObject] = value
			child.rememberImportedObjectRealm(proxyObject, object, parent)
		}
		return proxyValue
	}
	return child.vm.ToValue(value.Export())
}

func findImportedFunctionSource(start *Runtime, imported *goja.Object) (*Runtime, *goja.Object) {
	if start == nil || imported == nil {
		return nil, nil
	}
	root := start
	for root.iframeParent != nil {
		root = root.iframeParent
	}
	seen := make(map[*Runtime]bool)
	var find func(*Runtime) (*Runtime, *goja.Object)
	find = func(runtime *Runtime) (*Runtime, *goja.Object) {
		if runtime == nil || seen[runtime] {
			return nil, nil
		}
		seen[runtime] = true
		for _, child := range runtime.iframeChildRuntimes {
			if original := child.iframeImportedParentValues[imported]; original != nil {
				return child, original
			}
			if sourceRuntime, original := find(child); sourceRuntime != nil {
				return sourceRuntime, original
			}
		}
		return nil, nil
	}
	return find(root)
}

func (child *Runtime) importSiblingFunction(sourceRuntime *Runtime, source *goja.Object) goja.Value {
	if sourceRuntime == nil || source == nil {
		return goja.Undefined()
	}
	if imported := child.iframeSiblingFunctions[source]; imported != nil {
		return imported
	}
	call, ok := goja.AssertFunction(source)
	if !ok {
		return goja.Undefined()
	}
	invoke := func(this goja.Value, arguments []goja.Value) goja.Value {
		importedArguments := make([]goja.Value, len(arguments))
		for i, argument := range arguments {
			importedArguments[i] = importRuntimeValue(child, sourceRuntime, argument)
		}
		importedThis := importRuntimeValue(child, sourceRuntime, this)
		result, err := call(importedThis, importedArguments...)
		if err != nil {
			if exception, ok := err.(*goja.Exception); ok {
				panic(importRuntimeValue(sourceRuntime, child, exception.Value()))
			}
			panic(child.vm.NewGoError(err))
		}
		return importRuntimeValue(sourceRuntime, child, result)
	}
	var importedValue goja.Value
	if constructor, constructible := goja.AssertConstructor(source); constructible {
		functionConstructor, ok := goja.AssertConstructor(child.vm.Get("Function"))
		if !ok {
			return goja.Undefined()
		}
		target, err := functionConstructor(nil, child.vm.ToValue("return function(){}"))
		if err != nil {
			return goja.Undefined()
		}
		if prototype := importRuntimeValue(sourceRuntime, child, source.Get("prototype")); prototype != nil && !goja.IsUndefined(prototype) && !goja.IsNull(prototype) {
			_ = target.Set("prototype", prototype)
		}
		var proxy *goja.Object
		proxyValue := child.vm.NewProxy(target, &goja.ProxyTrapConfig{
			GetPrototypeOf: func(*goja.Object) *goja.Object {
				prototype := importRuntimeValue(sourceRuntime, child, source.Prototype())
				if prototype == nil || goja.IsNull(prototype) || goja.IsUndefined(prototype) {
					return nil
				}
				return prototype.ToObject(child.vm)
			},
			Get: func(_ *goja.Object, property string, _ goja.Value) goja.Value {
				if property == "prototype" || property == "arguments" || property == "caller" {
					return target.Get(property)
				}
				return importRuntimeValue(sourceRuntime, child, source.Get(property))
			},
			GetSym: func(_ *goja.Object, property *goja.Symbol, _ goja.Value) goja.Value {
				return importRuntimeValue(sourceRuntime, child, inheritedSymbolValue(source, property))
			},
			Apply: func(_ *goja.Object, this goja.Value, arguments []goja.Value) goja.Value {
				return invoke(this, arguments)
			},
			Construct: func(_ *goja.Object, arguments []goja.Value, newTarget *goja.Object) *goja.Object {
				importedArguments := make([]goja.Value, len(arguments))
				for i, argument := range arguments {
					importedArguments[i] = importRuntimeValue(child, sourceRuntime, argument)
				}
				var sourceNewTarget *goja.Object
				if newTarget == proxy {
					sourceNewTarget = source
				} else if value := importRuntimeValue(child, sourceRuntime, newTarget); value != nil {
					sourceNewTarget, _ = value.(*goja.Object)
				}
				instance, constructErr := constructor(sourceNewTarget, importedArguments...)
				if constructErr != nil {
					if exception, ok := constructErr.(*goja.Exception); ok {
						panic(importRuntimeValue(sourceRuntime, child, exception.Value()))
					}
					panic(child.vm.NewGoError(constructErr))
				}
				return importRuntimeValue(sourceRuntime, child, instance).ToObject(child.vm)
			},
		})
		proxy = child.vm.ToValue(proxyValue).ToObject(child.vm)
		importedValue = proxy
	} else {
		importedValue = child.vm.ToValue(func(invocation goja.FunctionCall) goja.Value {
			return invoke(invocation.This, invocation.Arguments)
		})
	}
	if imported, ok := importedValue.(*goja.Object); ok {
		if child.iframeSiblingFunctions == nil {
			child.iframeSiblingFunctions = make(map[*goja.Object]goja.Value)
		}
		child.iframeSiblingFunctions[source] = imported
		if child.iframeImportedFunctionRealms == nil {
			child.iframeImportedFunctionRealms = make(map[*goja.Object]*Runtime)
		}
		child.iframeImportedFunctionRealms[imported] = sourceRuntime
	}
	return importedValue
}

func (child *Runtime) importParentConstructor(parent *Runtime, source *goja.Object) goja.Value {
	if imported := child.iframeImportedParentValues[source]; imported != nil {
		return imported
	}
	constructor, ok := goja.AssertConstructor(source)
	if !ok {
		return goja.Undefined()
	}
	functionConstructor, ok := goja.AssertConstructor(child.vm.Get("Function"))
	if !ok {
		return goja.Undefined()
	}
	target, err := functionConstructor(nil, child.vm.ToValue("return function(){}"))
	if err != nil {
		return goja.Undefined()
	}
	if prototype := child.importParentValue(parent, source.Get("prototype")); prototype != nil && !goja.IsUndefined(prototype) && !goja.IsNull(prototype) {
		_ = target.Set("prototype", prototype)
	}
	proxy := child.vm.NewProxy(target, &goja.ProxyTrapConfig{
		Get: func(_ *goja.Object, property string, _ goja.Value) goja.Value {
			if property == "arguments" || property == "caller" {
				return target.Get(property)
			}
			if property == "prototype" {
				return target.Get(property)
			}
			return child.importParentValue(parent, source.Get(property))
		},
		GetSym: func(_ *goja.Object, property *goja.Symbol, _ goja.Value) goja.Value {
			if property == goja.SymHasInstance {
				parentFunction := parent.vm.Get("Function").ToObject(parent.vm)
				parentFunctionPrototype := parentFunction.Get("prototype").ToObject(parent.vm)
				hasInstance := inheritedSymbolValue(source, property)
				if hasInstance.StrictEquals(parentFunctionPrototype.GetSymbol(property)) {
					return child.vm.ToValue(func(call goja.FunctionCall) goja.Value {
						constructorObject, ok := call.This.(*goja.Object)
						if !ok {
							return child.vm.ToValue(false)
						}
						prototype, ok := constructorObject.Get("prototype").(*goja.Object)
						if !ok {
							panic(child.vm.NewTypeError("Function has non-object prototype in instanceof check"))
						}
						instance, ok := call.Argument(0).(*goja.Object)
						if !ok {
							return child.vm.ToValue(false)
						}
						for current := instance.Prototype(); current != nil; current = current.Prototype() {
							if current == prototype {
								return child.vm.ToValue(true)
							}
						}
						return child.vm.ToValue(false)
					})
				}
			}
			return child.importParentValue(parent, inheritedSymbolValue(source, property))
		},
		Set: func(_ *goja.Object, property string, assigned goja.Value, _ goja.Value) bool {
			if err := source.Set(property, parent.importChildValue(child, assigned, make(map[*goja.Object]*goja.Object), 0)); err != nil {
				return false
			}
			return target.Set(property, assigned) == nil
		},
		Has: func(_ *goja.Object, property string) bool {
			return source.Get(property) != nil && !goja.IsUndefined(source.Get(property))
		},
		Apply: func(_ *goja.Object, this goja.Value, arguments []goja.Value) goja.Value {
			call, ok := goja.AssertFunction(source)
			if !ok {
				panic(child.vm.NewTypeError("Cross-realm value is not callable"))
			}
			args := make([]goja.Value, len(arguments))
			for i, argument := range arguments {
				args[i] = parent.importChildValue(child, argument, make(map[*goja.Object]*goja.Object), 0)
			}
			importedThis := parent.importChildValue(child, this, make(map[*goja.Object]*goja.Object), 0)
			result, callErr := call(importedThis, args...)
			if callErr != nil {
				if exception, ok := callErr.(*goja.Exception); ok {
					panic(child.importParentValue(parent, exception.Value()))
				}
				panic(child.vm.NewGoError(callErr))
			}
			return child.importParentValue(parent, result)
		},
		Construct: func(_ *goja.Object, arguments []goja.Value, newTarget *goja.Object) *goja.Object {
			args := make([]goja.Value, len(arguments))
			for i, argument := range arguments {
				args[i] = parent.importChildValue(child, argument, make(map[*goja.Object]*goja.Object), 0)
			}
			importedNewTarget := parent.importChildValue(child, newTarget, make(map[*goja.Object]*goja.Object), 0)
			parentNewTarget, ok := importedNewTarget.(*goja.Object)
			if !ok {
				panic(child.vm.NewTypeError("Cross-realm newTarget is not an object"))
			}
			instance, constructErr := constructor(parentNewTarget, args...)
			if constructErr != nil {
				if exception, ok := constructErr.(*goja.Exception); ok {
					panic(child.importParentValue(parent, exception.Value()))
				}
				panic(child.vm.NewGoError(constructErr))
			}
			importedInstance := child.importParentValue(parent, instance)
			if object, ok := importedInstance.(*goja.Object); ok {
				return object
			}
			panic(child.vm.NewTypeError("Cross-realm constructor did not return an object"))
		},
	})
	proxyObject := child.vm.ToValue(proxy).ToObject(child.vm)
	if child.iframeImportedParentValues == nil {
		child.iframeImportedParentValues = make(map[*goja.Object]*goja.Object)
	}
	child.iframeImportedParentValues[source] = proxyObject
	if child.iframeParentObjects == nil {
		child.iframeParentObjects = make(map[*goja.Object]goja.Value)
	}
	child.iframeParentObjects[proxyObject] = source
	if child.iframeImportedFunctionRealms == nil {
		child.iframeImportedFunctionRealms = make(map[*goja.Object]*Runtime)
	}
	realm := parent.iframeImportedFunctionRealms[source]
	if realm == nil {
		realm = parent
	}
	child.iframeImportedFunctionRealms[proxyObject] = realm
	return proxyObject
}

func (child *Runtime) importParentNewTarget(parent *Runtime, source *goja.Object) *goja.Object {
	if source == nil {
		return nil
	}
	targetValue := child.importParentValue(parent, source)
	target, ok := targetValue.(*goja.Object)
	if !ok {
		return nil
	}
	proxy := child.vm.NewProxy(target, &goja.ProxyTrapConfig{
		Get: func(_ *goja.Object, property string, _ goja.Value) goja.Value {
			if property == "arguments" || property == "caller" {
				return target.Get(property)
			}
			if property == "prototype" {
				return target.Get(property)
			}
			return child.importParentValue(parent, source.Get(property))
		},
		GetSym: func(_ *goja.Object, property *goja.Symbol, _ goja.Value) goja.Value {
			return child.importParentValue(parent, inheritedSymbolValue(source, property))
		},
		Set: func(_ *goja.Object, property string, assigned goja.Value, _ goja.Value) bool {
			if err := source.Set(property, parent.importChildValue(child, assigned, make(map[*goja.Object]*goja.Object), 0)); err != nil {
				return false
			}
			return target.Set(property, assigned) == nil
		},
		Has: func(_ *goja.Object, property string) bool {
			return source.Get(property) != nil && !goja.IsUndefined(source.Get(property))
		},
	})
	proxyObject := child.vm.ToValue(proxy).ToObject(child.vm)
	if child.iframeImportedFunctionAliases == nil {
		child.iframeImportedFunctionAliases = make(map[*goja.Object]*goja.Object)
	}
	child.iframeImportedFunctionAliases[proxyObject] = target
	if child.iframeImportedFunctionRealms == nil {
		child.iframeImportedFunctionRealms = make(map[*goja.Object]*Runtime)
	}
	realm := child.iframeImportedFunctionRealms[target]
	if realm == nil {
		realm = parent
	}
	child.iframeImportedFunctionRealms[proxyObject] = realm
	if child.iframeParentObjects == nil {
		child.iframeParentObjects = make(map[*goja.Object]goja.Value)
	}
	child.iframeParentObjects[proxyObject] = source
	return proxyObject
}

func (r *Runtime) importCrossRealmException(source *Runtime, err error) *goja.Object {
	if exception, ok := err.(*goja.Exception); ok && source != nil {
		if object, ok := exception.Value().(*goja.Object); ok {
			nameValue := object.Get("name")
			messageValue := object.Get("message")
			name := "Error"
			message := exception.Error()
			if nameValue != nil && !goja.IsUndefined(nameValue) {
				name = nameValue.String()
			}
			if messageValue != nil && !goja.IsUndefined(messageValue) {
				message = messageValue.String()
			}
			if code := object.Get("code"); code != nil && !goja.IsUndefined(code) {
				if constructor, ok := goja.AssertConstructor(r.vm.Get("DOMException")); ok {
					if transferred, callErr := constructor(nil, r.vm.ToValue(message), r.vm.ToValue(name)); callErr == nil {
						return transferred
					}
				}
			}
			if constructor, ok := goja.AssertConstructor(r.vm.Get(name)); ok {
				if transferred, callErr := constructor(nil, r.vm.ToValue(message)); callErr == nil {
					return transferred
				}
			}
		}
	}
	return r.vm.NewGoError(err)
}
