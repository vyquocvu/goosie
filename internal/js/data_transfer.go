package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

type dataTransferItemRef struct {
	kind      string
	typeValue string
	id        uint64
	file      *goja.Object
}

type dataTransferItemListBinding struct {
	dt       *dom.DataTransfer
	transfer *goja.Object
}

type dataTransferTypesCacheEntry struct {
	signature string
	value     *goja.Object
}

const maxDataTransferWrappers = 256

func (r *Runtime) ensureDataTransferItemOrder(dt *dom.DataTransfer) []dataTransferItemRef {
	if dt == nil || dt.StoreIdentity() == nil {
		return nil
	}
	store := dt.StoreIdentity()
	if order, ok := r.dataTransferItemOrder[store]; ok {
		return order
	}
	order := make([]dataTransferItemRef, 0, len(r.dataTransferFilesByStore[store])+len(dt.Types()))
	files := r.dataTransferFilesByStore[store]
	ids := r.dataTransferFileIDsByStore[store]
	for i, file := range files {
		if i < len(ids) {
			order = append(order, dataTransferItemRef{kind: "file", id: ids[i], file: file})
		}
	}
	for _, typeValue := range dt.Types() {
		if id, ok := dt.ItemID(typeValue); ok {
			order = append(order, dataTransferItemRef{kind: "string", typeValue: typeValue, id: id})
		}
	}
	r.dataTransferItemOrder[store] = order
	return order
}

func canonicalDataTransferFormat(format string) string {
	switch strings.ToLower(strings.Trim(format, "\t\n\f\r ")) {
	case "text":
		return "text/plain"
	case "url":
		return "text/uri-list"
	default:
		return strings.ToLower(format)
	}
}

func (r *Runtime) dataTransferTypesValue(dt *dom.DataTransfer, obj *goja.Object) *goja.Object {
	order := r.ensureDataTransferItemOrder(dt)
	var signature strings.Builder
	if dt.Mode() == dom.DataTransferDisabled {
		signature.WriteString("disabled")
	} else {
		for _, item := range order {
			if item.kind == "file" {
				signature.WriteString("f:")
				signature.WriteString(strconv.FormatUint(item.id, 10))
			} else {
				signature.WriteString("s:")
				signature.WriteString(strconv.FormatUint(item.id, 10))
			}
			signature.WriteByte(';')
		}
	}
	key := signature.String()
	if cached := r.dataTransferTypesCache[obj]; cached.value != nil && cached.signature == key {
		return cached.value
	}
	array := r.vm.NewArray()
	if dt.Mode() != dom.DataTransferDisabled {
		for i, typeValue := range dt.Types() {
			_ = array.Set(strconv.Itoa(i), typeValue)
		}
		if len(r.dataTransferFiles[obj]) > 0 {
			_ = array.Set(strconv.Itoa(len(dt.Types())), "Files")
		}
	}
	r.dataTransferTypesCache[obj] = dataTransferTypesCacheEntry{signature: key, value: array}
	return array
}

func (r *Runtime) replaceDataTransferStringOrder(dt *dom.DataTransfer, typeValue string) {
	r.removeDataTransferStringOrder(dt, typeValue)
	if id, ok := dt.ItemID(typeValue); ok {
		store := dt.StoreIdentity()
		order := r.ensureDataTransferItemOrder(dt)
		r.dataTransferItemOrder[store] = append(order, dataTransferItemRef{kind: "string", typeValue: typeValue, id: id})
	}
}

func (r *Runtime) removeDataTransferStringOrder(dt *dom.DataTransfer, typeValue string, removeAll ...bool) {
	if dt == nil || dt.StoreIdentity() == nil {
		return
	}
	store := dt.StoreIdentity()
	order := r.ensureDataTransferItemOrder(dt)
	all := len(removeAll) > 0 && removeAll[0]
	kept := order[:0]
	for _, item := range order {
		if item.kind == "string" && (all || item.typeValue == typeValue) {
			continue
		}
		kept = append(kept, item)
	}
	r.dataTransferItemOrder[store] = kept
}

func (r *Runtime) syncDataTransferFileOrder(dt *dom.DataTransfer, files []*goja.Object, ids []uint64) {
	if dt == nil || dt.StoreIdentity() == nil {
		return
	}
	store := dt.StoreIdentity()
	order := r.ensureDataTransferItemOrder(dt)
	newIDs := make(map[uint64]*goja.Object, len(ids))
	for i, id := range ids {
		if i < len(files) {
			newIDs[id] = files[i]
		}
	}
	kept := order[:0]
	seen := make(map[uint64]bool, len(ids))
	for _, item := range order {
		if item.kind != "file" {
			kept = append(kept, item)
			continue
		}
		file, ok := newIDs[item.id]
		if ok {
			item.file = file
			kept = append(kept, item)
			seen[item.id] = true
		}
	}
	for i, id := range ids {
		if i < len(files) && !seen[id] {
			kept = append(kept, dataTransferItemRef{kind: "file", id: id, file: files[i]})
		}
	}
	r.dataTransferItemOrder[store] = kept
}

func (r *Runtime) dataTransferItemObject(dt *dom.DataTransfer, item dataTransferItemRef) *goja.Object {
	if item.kind == "file" {
		return r.dataTransferFileItem(dt, item.file, item.id)
	}
	return r.dataTransferStringItem(dt, item.typeValue)
}

func (r *Runtime) refreshDataTransferItemIndices(dt *dom.DataTransfer, items *goja.Object) {
	if dt == nil || items == nil {
		return
	}
	order := r.ensureDataTransferItemOrder(dt)
	oldCount := r.dataTransferItemIndexCount[items]
	for index, item := range order {
		_ = items.DefineDataProperty(strconv.Itoa(index), r.dataTransferItemObject(dt, item), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	for index := len(order); index < oldCount; index++ {
		items.Delete(strconv.Itoa(index))
	}
	r.dataTransferItemIndexCount[items] = len(order)
}

func (r *Runtime) refreshDataTransferItemIndicesForStore(store *dom.DataTransferStore) {
	if store == nil {
		return
	}
	for dt, obj := range r.dtWrappers {
		if dt.StoreIdentity() != store {
			continue
		}
		items, _ := obj.Get("items").(*goja.Object)
		r.refreshDataTransferItemIndices(dt, items)
	}
}

func (r *Runtime) wrapDataTransfer(dt *dom.DataTransfer) *goja.Object {
	if dt == nil {
		dt = dom.NewDataTransfer()
	}
	if r.dtWrappers == nil {
		r.dtWrappers = make(map[*dom.DataTransfer]*goja.Object)
	}
	if obj, ok := r.dtWrappers[dt]; ok {
		return obj
	}
	if len(r.dtWrappers) >= maxDataTransferWrappers {
		r.dtWrappers = make(map[*dom.DataTransfer]*goja.Object)
	}
	obj := r.vm.NewObject()
	if r.dtProto != nil {
		_ = obj.SetPrototype(r.dtProto)
	}
	r.dtWrappers[dt] = obj
	r.dataTransferFiles[obj] = append([]*goja.Object(nil), r.dataTransferFilesByStore[dt.StoreIdentity()]...)
	r.dataTransferFileIDs[obj] = append([]uint64(nil), r.dataTransferFileIDsByStore[dt.StoreIdentity()]...)
	r.ensureDataTransferItemOrder(dt)
	r.dataTransferItems[obj] = make(map[string]*goja.Object)
	r.dataTransferFileModes[obj] = dt.Mode()
	r.installDataTransferFiles(obj, dt)
	items, _ := obj.Get("items").(*goja.Object)

	_ = obj.Set("setData", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) >= 2 && dt.Mode() == dom.DataTransferReadWrite {
			format := call.Arguments[0].String()
			dt.SetData(format, call.Arguments[1].String())
			if normalized := canonicalDataTransferFormat(format); normalized != "" {
				r.replaceDataTransferStringOrder(dt, normalized)
			}
			r.refreshDataTransferItemIndices(dt, items)
		}
		return goja.Undefined()
	})
	_ = obj.Set("getData", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) >= 1 {
			return r.vm.ToValue(dt.GetData(call.Arguments[0].String()))
		}
		return r.vm.ToValue("")
	})
	_ = obj.Set("clearData", func(call goja.FunctionCall) goja.Value {
		if dt.Mode() != dom.DataTransferReadWrite {
			return goja.Undefined()
		}
		if len(call.Arguments) >= 1 {
			format := call.Arguments[0].String()
			dt.ClearData(format)
			r.removeDataTransferStringOrder(dt, canonicalDataTransferFormat(format))
		} else {
			dt.ClearData()
			r.removeDataTransferStringOrder(dt, "", true)
		}
		r.refreshDataTransferItemIndices(dt, items)
		return goja.Undefined()
	})
	_ = obj.Set("setDragImage", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})

	_ = obj.Set("__getTypes__", func() goja.Value { return r.dataTransferTypesValue(dt, obj) })
	_ = obj.Set("__getDropEffect__", func() string { return dt.DropEffect() })
	_ = obj.Set("__setDropEffect__", func(v string) { dt.SetDropEffect(v) })
	_ = obj.Set("__getEffectAllowed__", func() string { return dt.EffectAllowed() })
	_ = obj.Set("__setEffectAllowed__", func(v string) { dt.SetEffectAllowed(v) })
	_ = obj.Set("__getItemCount__", func() int {
		if dt.Mode() == dom.DataTransferDisabled {
			return 0
		}
		return len(r.ensureDataTransferItemOrder(dt))
	})

	_ = r.vm.Set("__dtTarget__", obj)
	_ = r.vm.Set("__dtItems__", items)
	_, _ = r.vm.RunString(`
		(function() {
			var o = __dtTarget__;
			var it = __dtItems__;
			Object.defineProperty(o, 'dropEffect', {
				get: function() { return o.__getDropEffect__(); },
				set: function(v) { o.__setDropEffect__(String(v)); },
				configurable: true,
				enumerable: true
			});
			Object.defineProperty(o, 'effectAllowed', {
				get: function() { return o.__getEffectAllowed__(); },
				set: function(v) { o.__setEffectAllowed__(String(v)); },
				configurable: true,
				enumerable: true
			});
			Object.defineProperty(o, 'types', {
				get: function() { return Object.freeze(o.__getTypes__()); },
				configurable: true,
				enumerable: true
			});
		})();
	`)
	_ = r.vm.Set("__dtTarget__", nil)
	_ = r.vm.Set("__dtItems__", nil)
	r.refreshDataTransferItemIndices(dt, items)
	return obj
}

func (r *Runtime) dataTransferStringItem(dt *dom.DataTransfer, format string) *goja.Object {
	id, ok := dt.ItemID(format)
	if !ok {
		return r.vm.NewObject()
	}
	cache := r.dataTransferItems[r.dtWrappers[dt]]
	if cache == nil {
		cache = make(map[string]*goja.Object)
		r.dataTransferItems[r.dtWrappers[dt]] = cache
	}
	key := "string:" + strconv.FormatUint(id, 10)
	if item := cache[key]; item != nil {
		return item
	}
	entry := r.vm.NewObject()
	if r.dataTransferItemProto != nil {
		_ = entry.SetPrototype(r.dataTransferItemProto)
	}
	_ = entry.DefineAccessorProperty("kind", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if dt.Mode() == dom.DataTransferDisabled || !dt.HasItemID(format, id) {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue("string")
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = entry.DefineAccessorProperty("type", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if dt.Mode() == dom.DataTransferDisabled || !dt.HasItemID(format, id) {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(format)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = entry.Set("getAsFile", func(goja.FunctionCall) goja.Value { return goja.Null() })
	_ = entry.Set("getAsString", func(call goja.FunctionCall) goja.Value {
		callback, ok := r.dataTransferItemGetAsStringCallback(call)
		if !ok {
			return goja.Undefined()
		}
		if (dt.Mode() != dom.DataTransferReadWrite && dt.Mode() != dom.DataTransferReadOnly) || !dt.HasItemID(format, id) {
			return goja.Undefined()
		}
		data := dt.GetData(format)
		r.QueueTask(func() { _, _ = callback(goja.Undefined(), r.vm.ToValue(data)) })
		return goja.Undefined()
	})
	cache[key] = entry
	return entry
}

func (r *Runtime) dataTransferFileItem(dt *dom.DataTransfer, file *goja.Object, id uint64) *goja.Object {
	cache := r.dataTransferItems[r.dtWrappers[dt]]
	if cache == nil {
		cache = make(map[string]*goja.Object)
		r.dataTransferItems[r.dtWrappers[dt]] = cache
	}
	key := "file:" + strconv.FormatUint(id, 10)
	if item := cache[key]; item != nil {
		return item
	}
	entry := r.vm.NewObject()
	if r.dataTransferItemProto != nil {
		_ = entry.SetPrototype(r.dataTransferItemProto)
	}
	containsFile := func() bool {
		files := r.dataTransferFilesByStore[dt.StoreIdentity()]
		ids := r.dataTransferFileIDsByStore[dt.StoreIdentity()]
		for i, candidate := range files {
			if candidate == file && i < len(ids) && ids[i] == id {
				return true
			}
		}
		return false
	}
	_ = entry.DefineAccessorProperty("kind", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if dt.Mode() == dom.DataTransferDisabled || !containsFile() {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue("file")
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = entry.DefineAccessorProperty("type", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if dt.Mode() == dom.DataTransferDisabled || !containsFile() {
			return r.vm.ToValue("")
		}
		if value := r.fileValues[file]; value != nil {
			return r.vm.ToValue(value.typeValue)
		}
		return r.vm.ToValue("")
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = entry.Set("getAsString", func(call goja.FunctionCall) goja.Value {
		_, _ = r.dataTransferItemGetAsStringCallback(call)
		return goja.Undefined()
	})
	_ = entry.Set("getAsFile", func(goja.FunctionCall) goja.Value {
		if (dt.Mode() != dom.DataTransferReadWrite && dt.Mode() != dom.DataTransferReadOnly) || !containsFile() {
			return goja.Null()
		}
		value := r.fileValues[file]
		if value == nil || !value.isFile {
			return goja.Null()
		}
		return r.makeBlob(r.vm.NewObject(), value.data, value.typeValue, true, value.name, value.lastModified)
	})
	cache[key] = entry
	return entry
}

func (r *Runtime) dataTransferItemGetAsStringCallback(call goja.FunctionCall) (goja.Callable, bool) {
	if len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'getAsString' on 'DataTransferItem': 1 argument required, but only 0 present."))
	}
	argument := call.Arguments[0]
	if goja.IsNull(argument) || goja.IsUndefined(argument) {
		return nil, false
	}
	callback, ok := goja.AssertFunction(argument)
	if !ok {
		panic(r.vm.NewTypeError("Failed to execute 'getAsString' on 'DataTransferItem': parameter 1 is not of type 'Function'."))
	}
	return callback, true
}

func (r *Runtime) setupDragDrop() {
	itemProto := r.vm.NewObject()
	r.dataTransferItemProto = itemProto
	itemCtor := func(call goja.ConstructorCall) *goja.Object {
		panic(r.vm.NewTypeError("Illegal constructor"))
	}
	itemCtorVal := r.vm.ToValue(itemCtor)
	_ = itemCtorVal.(*goja.Object).DefineDataProperty("prototype", itemProto, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	_ = itemProto.DefineDataProperty("constructor", itemCtorVal, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	r.defineInterfaceToStringTag("DataTransferItem", itemProto)
	_ = r.vm.Set("DataTransferItem", itemCtorVal)
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("DataTransferItem", itemCtorVal)
		}
	}

	itemsProto := r.vm.NewObject()
	r.dataTransferItemListProto = itemsProto
	itemListCtor := func(call goja.ConstructorCall) *goja.Object {
		panic(r.vm.NewTypeError("Illegal constructor"))
	}
	itemListCtorVal := r.vm.ToValue(itemListCtor)
	itemListCtorObj := itemListCtorVal.(*goja.Object)
	_ = itemListCtorObj.DefineDataProperty("prototype", itemsProto, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	_ = itemsProto.DefineDataProperty("constructor", itemListCtorVal, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = itemsProto.DefineDataProperty("add", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.dataTransferItemListAdd(call)
	}), goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = itemsProto.DefineDataProperty("remove", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.dataTransferItemListRemove(call)
	}), goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = itemsProto.DefineDataProperty("clear", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.dataTransferItemListClear(call)
	}), goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = itemsProto.DefineAccessorProperty("length", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		binding, ok := r.dataTransferItemLists[r.asObject(call.This)]
		if !ok || binding.dt == nil || binding.dt.Mode() == dom.DataTransferDisabled {
			return r.vm.ToValue(0)
		}
		return r.vm.ToValue(len(r.ensureDataTransferItemOrder(binding.dt)))
	}), goja.Undefined(), goja.FLAG_FALSE, goja.FLAG_FALSE)
	r.defineInterfaceToStringTag("DataTransferItemList", itemsProto)
	if iterator, err := r.vm.RunString("Array.prototype[Symbol.iterator]"); err == nil {
		_ = itemsProto.DefineDataPropertySymbol(goja.SymIterator, iterator, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	}
	_ = r.vm.Set("DataTransferItemList", itemListCtorVal)

	dtProto := r.vm.NewObject()
	r.dtProto = dtProto
	dtCtor := func(call goja.ConstructorCall) *goja.Object {
		dt := dom.NewDataTransfer()
		return r.wrapDataTransfer(dt)
	}
	dtVal := r.vm.ToValue(dtCtor)
	dtCtorObj := dtVal.(*goja.Object)
	_ = dtCtorObj.DefineDataProperty("prototype", dtProto, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	_ = dtProto.DefineDataProperty("constructor", dtVal, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	r.defineInterfaceToStringTag("DataTransfer", dtProto)
	_ = r.vm.Set("DataTransfer", dtVal)

	dragEventCtor := func(call goja.ConstructorCall) *goja.Object {
		eventType := ""
		if len(call.Arguments) > 0 {
			eventType = call.Arguments[0].String()
		}
		dt := dom.NewDataTransfer()
		de := dom.NewDragEvent(eventType, dom.MouseEvent{}, dt)
		return r.wrapEvent(de).(*goja.Object)
	}
	deVal := r.vm.ToValue(dragEventCtor)
	_ = r.vm.Set("DragEvent", deVal)

	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("DataTransferItemList", itemListCtorVal)
			_ = winObj.Set("DataTransfer", dtVal)
			_ = winObj.Set("DragEvent", deVal)
		}
	}
}

func (r *Runtime) dataTransferItemListAdd(call goja.FunctionCall) goja.Value {
	items := r.asObject(call.This)
	binding, ok := r.dataTransferItemLists[items]
	if !ok || binding.dt == nil {
		panic(r.vm.NewTypeError("Illegal invocation"))
	}
	if len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'add': 1 argument required."))
	}
	dt, obj := binding.dt, binding.transfer
	if dt.Mode() != dom.DataTransferReadWrite {
		return goja.Null()
	}
	file, isObject := call.Argument(0).(*goja.Object)
	if isObject && r.fileValues[file] != nil && r.fileValues[file].isFile {
		files := append(append([]*goja.Object(nil), r.dataTransferFiles[obj]...), file)
		r.updateDataTransferFiles(obj, dt, files)
		if list := r.dataTransferFileLists[obj]; list != nil {
			r.setFileListFiles(list, r.dataTransferFiles[obj])
		}
		return r.dataTransferItemObject(dt, r.ensureDataTransferItemOrder(dt)[len(r.ensureDataTransferItemOrder(dt))-1])
	}
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'add': 2 arguments required for string data."))
	}
	typeValue := strings.ToLower(call.Argument(1).String())
	if dt.HasTypeString(typeValue) {
		panic(r.domError("NotSupportedError", "An item with this type is already present in the drag data store."))
	}
	if !dt.AddStringItem(typeValue, call.Argument(0).String()) {
		return goja.Null()
	}
	r.replaceDataTransferStringOrder(dt, typeValue)
	r.refreshDataTransferItemIndices(dt, items)
	return r.dataTransferStringItem(dt, typeValue)
}

func (r *Runtime) dataTransferItemListRemove(call goja.FunctionCall) goja.Value {
	items := r.asObject(call.This)
	binding, ok := r.dataTransferItemLists[items]
	if !ok || binding.dt == nil {
		panic(r.vm.NewTypeError("Illegal invocation"))
	}
	if len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'remove': 1 argument required."))
	}
	dt, obj := binding.dt, binding.transfer
	if dt.Mode() != dom.DataTransferReadWrite {
		panic(r.domError("InvalidStateError", "The DataTransferItemList is not in read/write mode."))
	}
	i := int(call.Argument(0).ToInteger())
	order := r.ensureDataTransferItemOrder(dt)
	if i < 0 || i >= len(order) {
		return goja.Undefined()
	}
	item := order[i]
	if item.kind == "file" {
		files := make([]*goja.Object, 0, len(r.dataTransferFiles[obj])-1)
		for j, id := range r.dataTransferFileIDs[obj] {
			if id != item.id && j < len(r.dataTransferFiles[obj]) {
				files = append(files, r.dataTransferFiles[obj][j])
			}
		}
		r.updateDataTransferFiles(obj, dt, files)
		if list := r.dataTransferFileLists[obj]; list != nil {
			r.setFileListFiles(list, r.dataTransferFiles[obj])
		}
	} else {
		dt.RemoveStringItem(item.typeValue)
		r.removeDataTransferStringOrder(dt, item.typeValue)
	}
	items = binding.transfer.Get("items").(*goja.Object)
	r.refreshDataTransferItemIndices(dt, items)
	return goja.Undefined()
}

func (r *Runtime) dataTransferItemListClear(call goja.FunctionCall) goja.Value {
	items := r.asObject(call.This)
	binding, ok := r.dataTransferItemLists[items]
	if !ok || binding.dt == nil {
		panic(r.vm.NewTypeError("Illegal invocation"))
	}
	dt, obj := binding.dt, binding.transfer
	if dt.Mode() != dom.DataTransferReadWrite {
		return goja.Undefined()
	}
	r.updateDataTransferFiles(obj, dt, nil)
	if list := r.dataTransferFileLists[obj]; list != nil {
		r.setFileListFiles(list, nil)
	}
	dt.ClearData()
	r.removeDataTransferStringOrder(dt, "", true)
	items = binding.transfer.Get("items").(*goja.Object)
	r.refreshDataTransferItemIndices(dt, items)
	return goja.Undefined()
}
