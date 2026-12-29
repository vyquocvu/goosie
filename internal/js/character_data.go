package js

import (
	"strconv"
	"unicode/utf16"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) installCharacterDataAccessors() {
	p := r.characterDataProto
	_ = p.DefineAccessorProperty("data", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		return goja.StringFromUTF16(characterDataCodeUnits(node))
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node != nil {
			value := call.Argument(0)
			data := characterDataValueUnits(value)
			if goja.IsNull(value) {
				data = nil
			}
			r.replaceCharacterDataUnits(node, 0, len(characterDataCodeUnits(node)), data)
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = p.DefineAccessorProperty("length", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue(0)
		}
		return r.vm.ToValue(len(characterDataCodeUnits(node)))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = p.Set("substringData", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.requireCharacterData(call.This, "substringData")
		requireCharacterDataArgs(r, call, "substringData", 2)
		units := characterDataCodeUnits(node)
		length := len(units)
		offset := int64(webIDLUnsignedLong(call.Argument(0)))
		count := int64(webIDLUnsignedLong(call.Argument(1)))
		if offset < 0 || offset > int64(length) {
			panic(r.domError("IndexSizeError", "The offset is greater than the node length"))
		}
		start := int(offset)
		end := length
		if count < int64(length-start) {
			end = start + int(count)
		}
		return goja.StringFromUTF16(units[start:end])
	}))
	_ = p.Set("appendData", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.requireCharacterData(call.This, "appendData")
		requireCharacterDataArgs(r, call, "appendData", 1)
		r.replaceCharacterDataUnits(node, len(characterDataCodeUnits(node)), 0, characterDataValueUnits(call.Argument(0)))
		return goja.Undefined()
	}))
	_ = p.Set("insertData", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.requireCharacterData(call.This, "insertData")
		requireCharacterDataArgs(r, call, "insertData", 2)
		offset := webIDLUnsignedLong(call.Argument(0))
		if offset > len(characterDataCodeUnits(node)) {
			panic(r.domError("IndexSizeError", "The offset is greater than the node length"))
		}
		r.replaceCharacterDataUnits(node, offset, 0, characterDataValueUnits(call.Argument(1)))
		return goja.Undefined()
	}))
	_ = p.Set("deleteData", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.requireCharacterData(call.This, "deleteData")
		requireCharacterDataArgs(r, call, "deleteData", 2)
		r.replaceCharacterDataUnits(node, webIDLUnsignedLong(call.Argument(0)), webIDLUnsignedLong(call.Argument(1)), nil)
		return goja.Undefined()
	}))
	_ = p.Set("replaceData", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.requireCharacterData(call.This, "replaceData")
		requireCharacterDataArgs(r, call, "replaceData", 3)
		r.replaceCharacterDataUnits(node, webIDLUnsignedLong(call.Argument(0)), webIDLUnsignedLong(call.Argument(1)), characterDataValueUnits(call.Argument(2)))
		return goja.Undefined()
	}))
}

func requireCharacterDataArgs(r *Runtime, call goja.FunctionCall, operation string, count int) {
	if len(call.Arguments) < count {
		panic(r.vm.NewTypeError("Failed to execute '" + operation + "' on 'CharacterData': " + strconv.Itoa(count) + " arguments required"))
	}
}

func (r *Runtime) requireCharacterData(value goja.Value, operation string) *dom.Node {
	if node := r.getNode(value); node != nil && (node.Type == dom.NodeText || node.Type == dom.NodeComment || node.Type == dom.NodeCDATASection || node.Type == dom.NodeProcessingInstruction) {
		return node
	}
	panic(r.vm.NewTypeError("Failed to execute '" + operation + "' on 'CharacterData': Illegal invocation"))
}

func characterDataLength(value string) int {
	return len(utf16.Encode([]rune(value)))
}

func characterDataCodeUnits(node *dom.Node) []uint16 {
	if node == nil {
		return nil
	}
	if len(node.DataUTF16) > 0 {
		return node.DataUTF16
	}
	return utf16.Encode([]rune(node.DataContent))
}

func characterDataValueUnits(value goja.Value) []uint16 {
	str, ok := value.(goja.String)
	if !ok {
		return utf16.Encode([]rune(value.ToString().String()))
	}
	units := make([]uint16, str.Length())
	for i := range units {
		units[i] = str.CharAt(i)
	}
	return units
}

func setCharacterDataCodeUnits(node *dom.Node, units []uint16) {
	if node == nil {
		return
	}
	decoded := string(utf16.Decode(units))
	node.DataContent = decoded
	node.Doc.MarkTreeDirty()
	if node.Parent != nil && node.Parent.Element() && node.Parent.Data == "style" && node.Doc != nil {
		node.Doc.MarkStylesheetDirty()
	}
	node.SyncTextareaValueFromTextMutation()
	if unitsEqual(utf16.Encode([]rune(decoded)), units) {
		node.DataUTF16 = nil
		return
	}
	node.DataUTF16 = append([]uint16(nil), units...)
}

func unitsEqual(a, b []uint16) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (r *Runtime) replaceCharacterData(node *dom.Node, offset, count int, inserted string) {
	r.replaceCharacterDataUnits(node, offset, count, utf16.Encode([]rune(inserted)))
}

func (r *Runtime) replaceCharacterDataUnits(node *dom.Node, offset, count int, insertedUnits []uint16) {
	r.replaceCharacterDataUnitsInternal(node, offset, count, insertedUnits, false)
}

func (r *Runtime) replaceCharacterDataUnitsInternal(node *dom.Node, offset, count int, insertedUnits []uint16, piAttributesAlreadyUpdated bool) {
	units := characterDataCodeUnits(node)
	oldValue := string(utf16.Decode(units))
	if offset < 0 || offset > len(units) {
		panic(r.domError("IndexSizeError", "The offset is greater than the node length"))
	}
	if count < 0 {
		count = 0
	}
	if count > len(units)-offset {
		count = len(units) - offset
	}
	end := offset + count
	updated := make([]uint16, 0, len(units)-count+len(insertedUnits))
	updated = append(updated, units[:offset]...)
	updated = append(updated, insertedUnits...)
	updated = append(updated, units[end:]...)
	r.adjustLiveRangesForCharacterData(node, offset, end, len(insertedUnits))
	setCharacterDataCodeUnits(node, updated)
	if node.Type == dom.NodeProcessingInstruction && !piAttributesAlreadyUpdated {
		node.UpdatePIAttributesFromData()
	}
	r.queueMutationRecord(MutationRecord{Type: "characterData", Target: node, OldValue: &oldValue})
	if node.Doc != nil {
		node.Doc.MarkQueryDirty()
	}
	r.notifyMutation()
}

func (r *Runtime) updateProcessingInstructionDataFromAttributes(node *dom.Node) {
	data := node.PIDataFromAttributes()
	units := utf16.Encode([]rune(data))
	r.replaceCharacterDataUnitsInternal(node, 0, len(characterDataCodeUnits(node)), units, true)
}
