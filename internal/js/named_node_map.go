package js

import (
	"strconv"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) attributesObject(node *dom.Node) *goja.Object {
	if obj := r.attributesObjects[node]; obj != nil {
		return obj
	}
	target := r.vm.NewDynamicObject(&namedNodeMap{r: r, node: node})
	_ = target.SetPrototype(r.ensureNamedNodeMapProto())
	proxy := r.vm.NewProxy(target, &goja.ProxyTrapConfig{
		OwnKeys: func(target *goja.Object) *goja.Object {
			keys := target.GetOwnPropertyNames()
			values := make([]interface{}, 0, len(keys))
			for _, key := range keys {
				values = append(values, key)
			}
			return r.vm.NewArray(values...)
		},
		GetOwnPropertyDescriptor: func(target *goja.Object, property string) goja.PropertyDescriptor {
			if _, err := strconv.Atoi(property); err == nil {
				return r.ownPropertyDescriptor(target, property)
			}
			if isNamedNodeMapBuiltin(property) {
				return r.ownPropertyDescriptor(target, property)
			}
			if value := target.Get(property); value != nil && !goja.IsUndefined(value) {
				return goja.PropertyDescriptor{Value: value, Writable: goja.FLAG_FALSE, Enumerable: goja.FLAG_FALSE, Configurable: goja.FLAG_TRUE}
			}
			return r.ownPropertyDescriptor(target, property)
		},
	})
	obj := r.vm.ToValue(proxy).(*goja.Object)
	r.attributesObjects[node] = obj
	r.attributesNodes[obj] = node
	return obj
}

func isNamedNodeMapBuiltin(property string) bool {
	switch property {
	case "length", "item", "getNamedItem", "getNamedItemNS", "setNamedItem", "setNamedItemNS", "removeNamedItem", "removeNamedItemNS":
		return true
	default:
		return false
	}
}

type namedNodeMap struct {
	r    *Runtime
	node *dom.Node
}

func (m *namedNodeMap) attrAt(i int) goja.Value {
	if i < 0 || i >= len(m.node.Attr) {
		return nil
	}
	return m.r.jsAttributeForNode(m.node, m.node.Attr[i])
}

func (m *namedNodeMap) Get(key string) goja.Value {
	if key == "length" {
		return m.r.vm.ToValue(len(m.node.Attr))
	}
	if proto := m.r.namedNodeMapProto; proto != nil {
		if value := proto.Get(key); value != nil && !goja.IsUndefined(value) {
			if isNamedNodeMapBuiltin(key) {
				return value
			}
			return nil
		}
	}
	if i, err := strconv.Atoi(key); err == nil {
		return m.attrAt(i)
	}
	lookup := attributeNameForLookup(m.node, key)
	for i, attr := range m.node.Attr {
		if namedNodeMapPropertyVisible(m.node, attr.Name) && attributeNameForLookup(m.node, attr.Name) == lookup {
			return m.attrAt(i)
		}
	}
	return nil
}

func namedNodeMapPropertyVisible(node *dom.Node, name string) bool {
	if attributeNamesLowercased(node) {
		return asciiLowerString(name) == name
	}
	return true
}

func (r *Runtime) namedNodeMapForValue(value goja.Value) *dom.Node {
	obj, ok := value.(*goja.Object)
	if !ok {
		return nil
	}
	return r.attributesNodes[obj]
}

func (r *Runtime) namedNodeMapItem(call goja.FunctionCall) goja.Value {
	node := r.namedNodeMapForValue(call.This)
	if node == nil {
		return goja.Null()
	}
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'item': 1 argument required"))
	}
	index := int(call.Argument(0).ToInteger())
	if index < 0 || index >= len(node.Attr) {
		return goja.Null()
	}
	return r.jsAttributeForNode(node, node.Attr[index])
}

func (r *Runtime) namedNodeMapGetNamedItem(call goja.FunctionCall) goja.Value {
	node := r.namedNodeMapForValue(call.This)
	if node == nil {
		return goja.Null()
	}
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'getNamedItem': 1 argument required"))
	}
	lookup := attributeNameForLookup(node, call.Argument(0).String())
	for i, attr := range node.Attr {
		if attr.Name == lookup {
			return r.jsAttributeForNode(node, node.Attr[i])
		}
	}
	return goja.Null()
}

func (r *Runtime) namedNodeMapGetNamedItemNS(call goja.FunctionCall) goja.Value {
	node := r.namedNodeMapForValue(call.This)
	if node == nil {
		return goja.Null()
	}
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'getNamedItemNS': 2 arguments required"))
	}
	namespace := ""
	if value := call.Argument(0); value != nil && !goja.IsNull(value) && !goja.IsUndefined(value) {
		namespace = value.String()
	}
	localName := call.Argument(1).String()
	for i, attr := range node.Attr {
		if attr.NamespaceURI != namespace {
			continue
		}
		if namespace == "" {
			if attr.Name == localName {
				return r.jsAttributeForNode(node, node.Attr[i])
			}
			continue
		}
		if domAttributeLocalName(attr.Name) == localName {
			return r.jsAttributeForNode(node, node.Attr[i])
		}
	}
	return goja.Null()
}

func (r *Runtime) namedNodeMapSetNamedItem(call goja.FunctionCall) goja.Value {
	node := r.namedNodeMapForValue(call.This)
	if node == nil {
		return goja.Null()
	}
	return r.jsSetAttributeNode(goja.FunctionCall{This: r.wrapNode(node), Arguments: call.Arguments})
}

func (r *Runtime) namedNodeMapSetNamedItemNS(call goja.FunctionCall) goja.Value {
	return r.namedNodeMapSetNamedItem(call)
}

func (r *Runtime) namedNodeMapRemoveNamedItem(call goja.FunctionCall) goja.Value {
	node := r.namedNodeMapForValue(call.This)
	if node == nil {
		return goja.Null()
	}
	if len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'removeNamedItem': 1 argument required"))
	}
	lookup := attributeNameForLookup(node, call.Argument(0).String())
	for i, attr := range node.Attr {
		if attr.Name != lookup {
			continue
		}
		return r.jsRemoveAttributeNode(goja.FunctionCall{This: r.wrapNode(node), Arguments: []goja.Value{r.jsAttributeForNode(node, node.Attr[i])}})
	}
	panic(r.domError("NotFoundError", "The attribute was not found"))
}

func (r *Runtime) namedNodeMapRemoveNamedItemNS(call goja.FunctionCall) goja.Value {
	node := r.namedNodeMapForValue(call.This)
	if node == nil {
		return goja.Null()
	}
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'removeNamedItemNS': 2 arguments required"))
	}
	namespace := ""
	if value := call.Argument(0); value != nil && !goja.IsNull(value) && !goja.IsUndefined(value) {
		namespace = value.String()
	}
	localName := call.Argument(1).String()
	for i, attr := range node.Attr {
		if attr.NamespaceURI != namespace {
			continue
		}
		if namespace == "" {
			if attr.Name != localName {
				continue
			}
		} else if domAttributeLocalName(attr.Name) != localName {
			continue
		}
		return r.jsRemoveAttributeNode(goja.FunctionCall{This: r.wrapNode(node), Arguments: []goja.Value{r.jsAttributeForNode(node, node.Attr[i])}})
	}
	panic(r.domError("NotFoundError", "The attribute was not found"))
}

func (r *Runtime) ensureNamedNodeMapProto() *goja.Object {
	if r.namedNodeMapProto != nil {
		return r.namedNodeMapProto
	}
	proto := r.vm.NewObject()
	if constructor, ok := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		panic(r.vm.NewTypeError("Illegal constructor"))
	}).(*goja.Object); ok {
		_ = constructor.Set("prototype", proto)
		_ = proto.DefineDataProperty("constructor", constructor, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
		_ = r.vm.Set("NamedNodeMap", constructor)
	}
	define := func(name string, value goja.Value) {
		_ = proto.DefineDataProperty(name, value, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	}
	define("item", r.vm.ToValue(r.namedNodeMapItem))
	define("getNamedItem", r.vm.ToValue(r.namedNodeMapGetNamedItem))
	define("getNamedItemNS", r.vm.ToValue(r.namedNodeMapGetNamedItemNS))
	define("setNamedItem", r.vm.ToValue(r.namedNodeMapSetNamedItem))
	define("setNamedItemNS", r.vm.ToValue(r.namedNodeMapSetNamedItemNS))
	define("removeNamedItem", r.vm.ToValue(r.namedNodeMapRemoveNamedItem))
	define("removeNamedItemNS", r.vm.ToValue(r.namedNodeMapRemoveNamedItemNS))
	if iterator, err := r.vm.RunString("Array.prototype[Symbol.iterator]"); err == nil {
		_ = proto.DefineDataPropertySymbol(goja.SymIterator, iterator, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	}
	r.namedNodeMapProto = proto
	return proto
}

func (m *namedNodeMap) Set(string, goja.Value) bool { return false }

func (m *namedNodeMap) Has(key string) bool {
	if key == "length" || isNamedNodeMapBuiltin(key) {
		return true
	}
	if i, err := strconv.Atoi(key); err == nil {
		return i >= 0 && i < len(m.node.Attr)
	}
	if m.r.namedNodeMapProto != nil && m.r.namedNodeMapProto.Get(key) != nil && !goja.IsUndefined(m.r.namedNodeMapProto.Get(key)) {
		return false
	}
	lookup := attributeNameForLookup(m.node, key)
	for _, attr := range m.node.Attr {
		if namedNodeMapPropertyVisible(m.node, attr.Name) && attributeNameForLookup(m.node, attr.Name) == lookup {
			return true
		}
	}
	return false
}

func (m *namedNodeMap) Delete(string) bool { return true }

func (m *namedNodeMap) Keys() []string {
	keys := make([]string, 0, len(m.node.Attr)*2)
	seen := make(map[string]bool, len(m.node.Attr)*2)
	for i := range m.node.Attr {
		key := strconv.Itoa(i)
		keys = append(keys, key)
		seen[key] = true
	}
	for _, attr := range m.node.Attr {
		if attr.Name == "" || !namedNodeMapPropertyVisible(m.node, attr.Name) || seen[attr.Name] {
			continue
		}
		keys = append(keys, attr.Name)
		seen[attr.Name] = true
	}
	return keys
}
