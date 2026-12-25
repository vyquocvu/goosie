package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

type submitBehaviorState struct {
	host *dom.Node
}

type elementInternalsState struct {
	node              *dom.Node
	formAssociated    bool
	object            *goja.Object
	validity          *goja.Object
	validationMessage string
	validationAnchor  goja.Value
	formValue         goja.Value
	formState         goja.Value
	valid             bool
	flags             map[string]bool
	ariaValues        map[string]goja.Value
	states            *goja.Object
	shadowRoot        goja.Value
	behaviors         goja.Value
}

func (s *elementInternalsState) setARIAValue(name string, value goja.Value) {
	if s.ariaValues == nil {
		s.ariaValues = make(map[string]goja.Value)
	}
	s.ariaValues[name] = value
}

func (r *Runtime) setupElementInternals() {
	if r.elementInternals == nil {
		r.elementInternals = make(map[*dom.Node]*elementInternalsState)
	}
	constructor, ok := r.vm.Get("ElementInternals").(*goja.Object)
	if !ok {
		ctor := func(goja.ConstructorCall) *goja.Object { panic(r.vm.NewTypeError("Illegal constructor")) }
		constructor = r.vm.ToValue(ctor).(*goja.Object)
		prototype := constructor.Get("prototype").(*goja.Object)
		_ = prototype.Set("constructor", constructor)
		_ = constructor.Set("name", "ElementInternals")
		_ = r.vm.Set("ElementInternals", constructor)
		if win, ok := r.vm.Get("window").(*goja.Object); ok {
			_ = win.Set("ElementInternals", constructor)
		}
	}
	prototype := constructor.Get("prototype").(*goja.Object)
	r.setupSubmitBehavior()
	r.setupCustomStateSet()
	if r.htmlElementProto == nil {
		return
	}
	_ = r.htmlElementProto.Set("attachInternals", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		def := r.customElementInstances[node]
		constructing := false
		for _, current := range r.customConstructionNodes {
			if current == node {
				constructing = true
				break
			}
		}
		if def == nil && constructing {
			def = r.customElementDefinitionForNode(node)
		}
		if def == nil || (!constructing && !r.isCustomElementInstance(node, def)) || def.extends != "" || def.disableInternals {
			panic(r.domError("NotSupportedError", "ElementInternals cannot be attached to this custom element."))
		}
		if _, exists := r.elementInternals[node]; exists {
			panic(r.domError("NotSupportedError", "ElementInternals has already been attached to this element."))
		}
		behaviorValues, behaviorStates := r.parseAttachBehaviors(call, node)
		state := r.newElementInternals(node, prototype)
		r.elementInternals[node] = state
		if r.elementInternalsByObject == nil {
			r.elementInternalsByObject = make(map[*goja.Object]*elementInternalsState)
		}
		r.elementInternalsByObject[state.object] = state
		for _, behaviorState := range behaviorStates {
			behaviorState.host = node
			node.CustomSubmitBehavior = true
			if node.Doc != nil {
				node.Doc.FullStyleDirty = true
			}
			node.StyleDirty = true
		}
		if len(behaviorValues) > 0 {
			state.behaviors = r.frozenBehaviorArray(behaviorValues)
		}
		return state.object
	})
	_ = prototype.Set("checkValidity", func(call goja.FunctionCall) goja.Value {
		state := r.elementInternalsFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if !state.formAssociated {
			panic(r.domError("NotSupportedError", "The element is not form-associated."))
		}
		if !state.valid {
			dom.DispatchEvent(state.node, dom.NewTrustedEvent("invalid", false, true))
		}
		return r.vm.ToValue(state.valid)
	})
	_ = prototype.Set("reportValidity", func(call goja.FunctionCall) goja.Value {
		state := r.elementInternalsFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if !state.formAssociated {
			panic(r.domError("NotSupportedError", "The element is not form-associated."))
		}
		if !state.valid {
			if dom.DispatchEvent(state.node, dom.NewTrustedEvent("invalid", false, true)) {
				r.focusInvalidControl(state.node)
			}
		}
		return r.vm.ToValue(state.valid)
	})
	_ = prototype.Set("setFormValue", func(call goja.FunctionCall) goja.Value {
		state := r.elementInternalsFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if !state.formAssociated {
			panic(r.domError("NotSupportedError", "The element is not form-associated."))
		}
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("1 argument required"))
		}
		state.formValue = call.Arguments[0]
		state.formState = call.Arguments[0]
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) {
			state.formState = call.Arguments[1]
		}
		_ = state.object.Set("__formValue", state.formValue)
		_ = state.object.Set("__formState", state.formState)
		return goja.Undefined()
	})
	_ = prototype.Set("setValidity", func(call goja.FunctionCall) goja.Value {
		state := r.elementInternalsFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if !state.formAssociated {
			panic(r.domError("NotSupportedError", "The element is not form-associated."))
		}
		flags := make(map[string]bool)
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) {
			flagObj, ok := call.Arguments[0].(*goja.Object)
			if !ok {
				panic(r.vm.NewTypeError("The first argument is not an object"))
			}
			for _, name := range []string{"badInput", "customError", "patternMismatch", "rangeOverflow", "rangeUnderflow", "stepMismatch", "tooLong", "tooShort", "typeMismatch", "valid", "valueMissing"} {
				if value := flagObj.Get(name); value != nil && value.ToBoolean() {
					flags[name] = true
				}
			}
		}
		invalid := false
		for name, value := range flags {
			if name != "valid" && value {
				invalid = true
				break
			}
		}
		message := ""
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) {
			message = call.Arguments[1].String()
		}
		message = strings.ReplaceAll(strings.ReplaceAll(message, "\r\n", "\n"), "\r", "\n")
		if invalid && message == "" {
			panic(r.vm.NewTypeError("The validation message must not be empty."))
		}
		if !invalid {
			message = ""
		}
		if len(call.Arguments) > 2 && !goja.IsUndefined(call.Arguments[2]) && !goja.IsNull(call.Arguments[2]) {
			anchor := r.getNode(call.Arguments[2])
			if anchor == nil || anchor.Type != dom.NodeElement || anchor.Namespace != dom.NSHTML {
				panic(r.vm.NewTypeError("The validation anchor must be an HTMLElement."))
			}
			if !r.isCustomValidationAnchor(state.node, anchor) {
				panic(r.domError("NotFoundError", "The validation anchor is not a descendant of this element."))
			}
			state.validationAnchor = call.Arguments[2]
		} else {
			state.validationAnchor = goja.Null()
		}
		state.flags = flags
		state.valid = !invalid
		state.node.CustomElementValid = state.valid
		state.validationMessage = message
		for _, name := range []string{"badInput", "customError", "patternMismatch", "rangeOverflow", "rangeUnderflow", "stepMismatch", "tooLong", "tooShort", "typeMismatch", "valid", "valueMissing"} {
			_ = state.validity.Set(name, name == "valid" && state.valid || flags[name])
		}
		return goja.Undefined()
	})
	r.installElementInternalsARIA(prototype)
	_ = prototype.DefineAccessorProperty("states", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		state := r.elementInternalsFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if state.states == nil {
			state.states = r.newCustomStateSet(state.node)
		}
		return state.states
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = prototype.DefineAccessorProperty("behaviors", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		state := r.elementInternalsFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if state.behaviors == nil {
			state.behaviors = r.frozenBehaviorArray(nil)
		}
		return state.behaviors
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = prototype.DefineAccessorProperty("validity", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		state := r.elementInternalsFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if !state.formAssociated {
			panic(r.domError("NotSupportedError", "The element is not form-associated."))
		}
		return state.validity
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = prototype.DefineAccessorProperty("validationMessage", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		state := r.elementInternalsFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if !state.formAssociated {
			panic(r.domError("NotSupportedError", "The element is not form-associated."))
		}
		return r.vm.ToValue(state.validationMessage)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = prototype.DefineAccessorProperty("validationAnchor", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		state := r.elementInternalsFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if !state.formAssociated {
			panic(r.domError("NotSupportedError", "The element is not form-associated."))
		}
		if state.validationAnchor == nil {
			return goja.Null()
		}
		return state.validationAnchor
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = prototype.DefineAccessorProperty("form", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		state := r.elementInternalsFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if !state.formAssociated {
			panic(r.domError("NotSupportedError", "The element is not form-associated."))
		}
		return r.wrapNode(r.customFormOwner(state.node))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = prototype.DefineAccessorProperty("labels", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		state := r.elementInternalsFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if !state.formAssociated {
			panic(r.domError("NotSupportedError", "The element is not form-associated."))
		}
		node := state.node
		return r.newLiveNodeListMatching(func() []*dom.Node {
			var labelNodes []*dom.Node
			if node.Doc != nil {
				node.Doc.Node.Walk(func(candidate *dom.Node) bool {
					if candidate.Element() && candidate.Data == "label" && r.labelControl(candidate) == node {
						labelNodes = append(labelNodes, candidate)
					}
					return true
				})
			}
			return labelNodes
		})
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = prototype.DefineAccessorProperty("willValidate", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		state := r.elementInternalsFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if !state.formAssociated {
			panic(r.domError("NotSupportedError", "The element is not form-associated."))
		}
		return r.vm.ToValue(r.formControlWillValidate(state.node))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = prototype.DefineAccessorProperty("shadowRoot", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		state := r.elementInternalsFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if state.shadowRoot != nil {
			return state.shadowRoot
		}
		return goja.Null()
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
}

func (r *Runtime) setupSubmitBehavior() {
	constructor, ok := r.vm.Get("HTMLSubmitButtonBehavior").(*goja.Object)
	if !ok || constructor == nil {
		var ctorObject *goja.Object
		ctor := func(call goja.ConstructorCall) *goja.Object {
			if call.NewTarget != nil && call.NewTarget != ctorObject {
				panic(r.vm.NewTypeError("HTMLSubmitButtonBehavior cannot be subclassed"))
			}
			obj := r.vm.NewObject()
			_ = obj.SetPrototype(ctorObject.Get("prototype").(*goja.Object))
			_ = obj.Set("disabled", false)
			_ = obj.Set("formAction", "")
			_ = obj.Set("formEnctype", "")
			_ = obj.Set("formMethod", "")
			_ = obj.Set("formNoValidate", false)
			_ = obj.Set("formTarget", "")
			_ = obj.Set("name", "")
			_ = obj.Set("value", "")
			if r.submitBehaviors == nil {
				r.submitBehaviors = make(map[*goja.Object]*submitBehaviorState)
			}
			r.submitBehaviors[obj] = &submitBehaviorState{}
			return obj
		}
		ctorObject = r.vm.ToValue(ctor).(*goja.Object)
		_ = ctorObject.Get("prototype").(*goja.Object).Set("constructor", ctorObject)
		_ = ctorObject.Set("name", "HTMLSubmitButtonBehavior")
		_ = r.vm.Set("HTMLSubmitButtonBehavior", ctorObject)
		if win, ok := r.vm.Get("window").(*goja.Object); ok && win != nil {
			_ = win.Set("HTMLSubmitButtonBehavior", ctorObject)
		}
		constructor = ctorObject
	}
	prototype := constructor.Get("prototype").(*goja.Object)
	_ = prototype.DefineAccessorProperty("form", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		state := r.submitBehaviorFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if state.host == nil {
			return goja.Null()
		}
		return r.wrapNode(r.customFormOwner(state.host))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = prototype.DefineAccessorProperty("labels", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		state := r.submitBehaviorFor(call.This)
		if state == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		host := state.host
		return r.newLiveNodeListMatching(func() []*dom.Node {
			var labelNodes []*dom.Node
			if host == nil || host.Doc == nil {
				return labelNodes
			}
			host.Doc.Node.Walk(func(candidate *dom.Node) bool {
				if candidate.Element() && candidate.Data == "label" && r.labelControl(candidate) == host {
					labelNodes = append(labelNodes, candidate)
				}
				return true
			})
			return labelNodes
		})
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) submitBehaviorFor(value goja.Value) *submitBehaviorState {
	obj, ok := value.(*goja.Object)
	if !ok || obj == nil {
		return nil
	}
	return r.submitBehaviors[obj]
}

func (r *Runtime) submitBehaviorForNode(node *dom.Node) (*goja.Object, *submitBehaviorState) {
	if node == nil || r.submitBehaviors == nil {
		return nil, nil
	}
	for obj, state := range r.submitBehaviors {
		if state != nil && state.host == node {
			return obj, state
		}
	}
	return nil, nil
}

func (r *Runtime) hasSubmitBehavior(node *dom.Node) bool {
	_, state := r.submitBehaviorForNode(node)
	return state != nil
}

func (r *Runtime) SubmitBehaviorDisabled(node *dom.Node) bool {
	return r != nil && r.submitBehaviorDisabled(node)
}

func (r *Runtime) ActivateSubmitBehavior(node *dom.Node) bool {
	if r == nil || node == nil {
		return false
	}
	r.clickHTMLElement(goja.FunctionCall{This: r.wrapNode(node)})
	return true
}

func (r *Runtime) submitBehaviorDisabled(node *dom.Node) bool {
	obj, _ := r.submitBehaviorForNode(node)
	if obj == nil {
		return false
	}
	v := obj.Get("disabled")
	return v != nil && v.ToBoolean()
}

func (r *Runtime) submitBehaviorString(node *dom.Node, name string) string {
	obj, _ := r.submitBehaviorForNode(node)
	if obj == nil {
		return ""
	}
	v := obj.Get(name)
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return ""
	}
	return v.String()
}

func (r *Runtime) submitBehaviorBool(node *dom.Node, name string) bool {
	obj, _ := r.submitBehaviorForNode(node)
	if obj == nil {
		return false
	}
	v := obj.Get(name)
	return v != nil && v.ToBoolean()
}

func (r *Runtime) isCustomSubmitButton(node *dom.Node) bool {
	if node == nil || node.Namespace != dom.NSHTML {
		return false
	}
	return r.hasSubmitBehavior(node)
}

func (r *Runtime) isCustomSubmitButtonEnabled(node *dom.Node) bool {
	if !r.isCustomSubmitButton(node) {
		return false
	}
	if r.submitBehaviorDisabled(node) {
		return false
	}
	if dom.IsFormControlDisabled(node) {
		return false
	}
	return true
}

func (r *Runtime) frozenBehaviorArray(values []goja.Value) goja.Value {
	items := make([]interface{}, len(values))
	for i, value := range values {
		items[i] = value
	}
	result := r.vm.NewArray(items...)
	if freeze, ok := goja.AssertFunction(r.vm.Get("Object").(*goja.Object).Get("freeze")); ok {
		_, _ = freeze(r.vm.Get("Object"), result)
	}
	return result
}

func (r *Runtime) parseAttachBehaviors(call goja.FunctionCall, node *dom.Node) ([]goja.Value, []*submitBehaviorState) {
	if len(call.Arguments) == 0 {
		return nil, nil
	}
	options := call.Argument(0)
	if goja.IsUndefined(options) || goja.IsNull(options) {
		return nil, nil
	}
	optionsObject, ok := options.(*goja.Object)
	if !ok {
		panic(r.vm.NewTypeError("The behaviors option is not an object"))
	}
	behaviors := optionsObject.Get("behaviors")
	if goja.IsUndefined(behaviors) {
		return nil, nil
	}
	array, ok := behaviors.(*goja.Object)
	if !ok {
		panic(r.vm.NewTypeError("The behaviors option is not an array"))
	}
	length := array.Get("length").ToInteger()
	var values []goja.Value
	var states []*submitBehaviorState
	seen := make(map[*goja.Object]bool)
	for i := int64(0); i < length; i++ {
		item := array.Get(strconv.FormatInt(i, 10))
		itemObject, ok := item.(*goja.Object)
		state := r.submitBehaviorFor(item)
		if !ok || state == nil {
			panic(r.vm.NewTypeError("The behaviors option contains a value that is not a behavior"))
		}
		if seen[itemObject] {
			panic(r.vm.NewTypeError("The behaviors option contains a duplicate behavior"))
		}
		seen[itemObject] = true
		if len(states) > 0 {
			panic(r.vm.NewTypeError("The behaviors option contains multiple behaviors of the same type"))
		}
		if state.host != nil && state.host != node {
			panic(r.vm.NewTypeError("The behavior is already attached to another element"))
		}
		values = append(values, item)
		states = append(states, state)
	}
	return values, states
}

func (r *Runtime) setupCustomStateSet() {
	constructor, ok := r.vm.Get("CustomStateSet").(*goja.Object)
	if !ok {
		ctor := func(goja.ConstructorCall) *goja.Object { panic(r.vm.NewTypeError("Illegal constructor")) }
		constructor = r.vm.ToValue(ctor).(*goja.Object)
		_ = constructor.Set("name", "CustomStateSet")
		_ = r.vm.Set("CustomStateSet", constructor)
		if win, ok := r.vm.Get("window").(*goja.Object); ok {
			_ = win.Set("CustomStateSet", constructor)
		}
		if result, err := r.vm.RunString(`Object.setPrototypeOf(CustomStateSet.prototype, Set.prototype); Object.defineProperty(CustomStateSet.prototype, "constructor", {value: CustomStateSet, writable: true, configurable: true}); Object.defineProperty(CustomStateSet.prototype, Symbol.toStringTag, {value: "CustomStateSet", configurable: true});`); err == nil {
			_ = result
		}
	}
	prototype := constructor.Get("prototype").(*goja.Object)
	setProto := r.vm.Get("Set").(*goja.Object).Get("prototype").(*goja.Object)
	add, _ := goja.AssertFunction(setProto.Get("add"))
	has, _ := goja.AssertFunction(setProto.Get("has"))
	del, _ := goja.AssertFunction(setProto.Get("delete"))
	clearSet, _ := goja.AssertFunction(setProto.Get("clear"))
	_ = prototype.Set("add", func(call goja.FunctionCall) goja.Value {
		token := call.Argument(0).String()
		_, err := add(call.This, r.vm.ToValue(token))
		if err != nil {
			panic(err)
		}
		if state := r.elementInternalsForStateSet(call.This); state != nil {
			if state.node.CustomStates == nil {
				state.node.CustomStates = make(map[string]bool)
			}
			state.node.CustomStates[token] = true
			if state.node.Doc != nil {
				state.node.Doc.FullStyleDirty = true
			}
			state.node.StyleDirty = true
			r.notifyMutation()
		}
		return call.This
	})
	_ = prototype.Set("has", func(call goja.FunctionCall) goja.Value {
		result, err := has(call.This, r.vm.ToValue(call.Argument(0).String()))
		if err != nil {
			panic(err)
		}
		return result
	})
	_ = prototype.Set("delete", func(call goja.FunctionCall) goja.Value {
		token := call.Argument(0).String()
		result, err := del(call.This, r.vm.ToValue(token))
		if err != nil {
			panic(err)
		}
		if result.ToBoolean() {
			if state := r.elementInternalsForStateSet(call.This); state != nil {
				delete(state.node.CustomStates, token)
				if state.node.Doc != nil {
					state.node.Doc.FullStyleDirty = true
				}
				state.node.StyleDirty = true
				r.notifyMutation()
			}
		}
		return result
	})
	_ = prototype.Set("clear", func(call goja.FunctionCall) goja.Value {
		oldSize := call.This.(*goja.Object).Get("size").ToInteger()
		_, err := clearSet(call.This)
		if err != nil {
			panic(err)
		}
		if oldSize > 0 {
			if state := r.elementInternalsForStateSet(call.This); state != nil {
				clear(state.node.CustomStates)
				if state.node.Doc != nil {
					state.node.Doc.FullStyleDirty = true
				}
				state.node.StyleDirty = true
				r.notifyMutation()
			}
		}
		return goja.Undefined()
	})
	_ = prototype.Set("supports", func(call goja.FunctionCall) goja.Value {
		token := call.Argument(0).String()
		if !strings.HasPrefix(token, "--") || len(token) < 3 || strings.ContainsAny(token, " \t\n\r\f") {
			panic(r.vm.NewTypeError("The custom state name is not a valid custom identifier."))
		}
		return r.vm.ToValue(true)
	})
}

func (r *Runtime) newCustomStateSet(node *dom.Node) *goja.Object {
	constructor, ok := goja.AssertConstructor(r.vm.Get("Set"))
	if !ok {
		return r.vm.NewObject()
	}
	set, err := constructor(nil)
	if err != nil {
		return r.vm.NewObject()
	}
	if stateSetConstructor, ok := r.vm.Get("CustomStateSet").(*goja.Object); ok {
		if proto, ok := stateSetConstructor.Get("prototype").(*goja.Object); ok {
			_ = set.SetPrototype(proto)
		}
	}
	return set
}

func (r *Runtime) elementInternalsForStateSet(value goja.Value) *elementInternalsState {
	for _, state := range r.elementInternals {
		if state.states == value {
			return state
		}
	}
	return nil
}

func (r *Runtime) installElementInternalsARIA(prototype *goja.Object) {
	stringProperties := []string{
		"role", "ariaAtomic", "ariaAutoComplete", "ariaBrailleLabel", "ariaBrailleRoleDescription", "ariaBusy", "ariaChecked", "ariaColCount", "ariaColIndex", "ariaColIndexText", "ariaColSpan", "ariaCurrent", "ariaDescription", "ariaDisabled", "ariaExpanded", "ariaHasPopup", "ariaHidden", "ariaInvalid", "ariaKeyShortcuts", "ariaLabel", "ariaLevel", "ariaLive", "ariaModal", "ariaMultiLine", "ariaMultiSelectable", "ariaOrientation", "ariaPlaceholder", "ariaPosInSet", "ariaPressed", "ariaReadOnly", "ariaRelevant", "ariaRequired", "ariaRoleDescription", "ariaRowCount", "ariaRowIndex", "ariaRowIndexText", "ariaRowSpan", "ariaSelected", "ariaSetSize", "ariaSort", "ariaValueMax", "ariaValueMin", "ariaValueNow", "ariaValueText",
	}
	elementProperties := []string{"ariaActiveDescendantElement"}
	elementListProperties := []string{"ariaControlsElements", "ariaDescribedByElements", "ariaDetailsElements", "ariaErrorMessageElements", "ariaFlowToElements", "ariaLabelledByElements", "ariaOwnsElements"}
	for _, property := range stringProperties {
		name := property
		_ = prototype.DefineAccessorProperty(name, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			state := r.elementInternalsFor(call.This)
			if state == nil {
				panic(r.vm.NewTypeError("Illegal invocation"))
			}
			if value, ok := state.ariaValues[name]; ok {
				return value
			}
			return goja.Null()
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			state := r.elementInternalsFor(call.This)
			if state == nil {
				panic(r.vm.NewTypeError("Illegal invocation"))
			}
			value := call.Argument(0)
			if goja.IsNull(value) {
				state.setARIAValue(name, goja.Null())
			} else {
				state.setARIAValue(name, r.vm.ToValue(value.String()))
			}
			r.notifyMutation()
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	for _, property := range elementProperties {
		name := property
		_ = prototype.DefineAccessorProperty(name, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			state := r.elementInternalsFor(call.This)
			if state == nil {
				panic(r.vm.NewTypeError("Illegal invocation"))
			}
			if value, ok := state.ariaValues[name]; ok {
				return value
			}
			return goja.Null()
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			state := r.elementInternalsFor(call.This)
			if state == nil {
				panic(r.vm.NewTypeError("Illegal invocation"))
			}
			value := call.Argument(0)
			if goja.IsNull(value) {
				state.setARIAValue(name, goja.Null())
				r.notifyMutation()
				return goja.Undefined()
			}
			if r.getNode(value) == nil || !r.getNode(value).Element() {
				panic(r.vm.NewTypeError("The value is not an Element."))
			}
			state.setARIAValue(name, value)
			r.notifyMutation()
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	for _, property := range elementListProperties {
		name := property
		_ = prototype.DefineAccessorProperty(name, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			state := r.elementInternalsFor(call.This)
			if state == nil {
				panic(r.vm.NewTypeError("Illegal invocation"))
			}
			if value, ok := state.ariaValues[name]; ok {
				return value
			}
			return goja.Null()
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			state := r.elementInternalsFor(call.This)
			if state == nil {
				panic(r.vm.NewTypeError("Illegal invocation"))
			}
			value := call.Argument(0)
			if goja.IsNull(value) {
				state.setARIAValue(name, goja.Null())
				r.notifyMutation()
				return goja.Undefined()
			}
			arrayFrom := r.vm.Get("Array").(*goja.Object).Get("from")
			from, ok := goja.AssertFunction(arrayFrom)
			if !ok {
				panic(r.vm.NewTypeError("Array.from is unavailable"))
			}
			arrayValue, err := from(r.vm.Get("Array"), value)
			if err != nil {
				panic(err)
			}
			array, ok := arrayValue.(*goja.Object)
			if !ok {
				panic(r.vm.NewTypeError("The value is not a sequence."))
			}
			length := array.Get("length").ToInteger()
			values := make([]goja.Value, 0, length)
			for i := int64(0); i < length; i++ {
				item := array.Get(strconv.FormatInt(i, 10))
				node := r.getNode(item)
				if node == nil || !node.Element() {
					panic(r.vm.NewTypeError("The sequence contains a value that is not an Element."))
				}
				values = append(values, item)
			}
			arrayValues := make([]interface{}, len(values))
			for i, item := range values {
				arrayValues[i] = item
			}
			result := r.vm.NewArray(arrayValues...)
			freeze, ok := goja.AssertFunction(r.vm.Get("Object").(*goja.Object).Get("freeze"))
			if ok {
				_, _ = freeze(r.vm.Get("Object"), result)
			}
			state.setARIAValue(name, result)
			r.notifyMutation()
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
}

func (r *Runtime) newElementInternals(node *dom.Node, prototype *goja.Object) *elementInternalsState {
	obj := r.vm.NewObject()
	_ = obj.SetPrototype(prototype)
	def := r.customElementInstances[node]
	if def == nil {
		def = r.customElementDefinitionForNode(node)
	}
	formAssociated := def != nil && def.formAssociated
	var validity *goja.Object
	if formAssociated {
		validity = r.vm.NewObject()
		for _, name := range []string{"badInput", "customError", "patternMismatch", "rangeOverflow", "rangeUnderflow", "stepMismatch", "tooLong", "tooShort", "typeMismatch", "valueMissing"} {
			_ = validity.Set(name, false)
		}
		_ = validity.Set("valid", true)
	}
	state := &elementInternalsState{node: node, formAssociated: formAssociated, object: obj, validity: validity, valid: true, validationAnchor: goja.Null(), formValue: goja.Null(), formState: goja.Null()}
	state.shadowRoot = r.customElementShadowRootsDuringConstruction[node]
	if state.shadowRoot == nil && node.ShadowRoot != nil && (node.ShadowRoot.Mode == "open" || node.ShadowRoot.Declarative) {
		r.mu.Lock()
		nodeID, wrapped := r.wrapCache[node]
		r.mu.Unlock()
		if wrapped {
			state.shadowRoot = r.jsGetShadowRoot(goja.FunctionCall{Arguments: []goja.Value{r.vm.ToValue(nodeID), r.vm.ToValue(node.ShadowRoot.Declarative)}})
		}
	}
	if state.formAssociated {
		node.FormAssociatedCustomElement = true
		node.CustomElementValid = true
	}
	return state
}

func (r *Runtime) isCustomValidationAnchor(host, anchor *dom.Node) bool {
	return containsNodeIncludingShadow(host, anchor)
}

func containsNodeIncludingShadow(root, target *dom.Node) bool {
	if root == nil {
		return false
	}
	if root == target {
		return true
	}
	for child := root.FirstChild; child != nil; child = child.NextSibling {
		if containsNodeIncludingShadow(child, target) {
			return true
		}
	}
	if root.ShadowRoot != nil {
		for child := root.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
			if containsNodeIncludingShadow(child, target) {
				return true
			}
		}
	}
	return false
}

func (r *Runtime) elementInternalsFor(value goja.Value) *elementInternalsState {
	obj, ok := value.(*goja.Object)
	if !ok || obj == nil {
		return nil
	}
	return r.elementInternalsByObject[obj]
}

func (r *Runtime) ElementInternalsARIA(node *dom.Node, property string) string {
	if r == nil || node == nil {
		return ""
	}
	state := r.elementInternals[node]
	if state == nil {
		return ""
	}
	value, ok := state.ariaValues[property]
	if !ok || goja.IsNull(value) || goja.IsUndefined(value) {
		return ""
	}
	return value.String()
}

func (r *Runtime) HasElementInternals(node *dom.Node) bool {
	return r != nil && node != nil && r.elementInternals[node] != nil
}

func (r *Runtime) ElementInternalsAccessibleName(node *dom.Node) (string, bool) {
	if r == nil || node == nil {
		return "", false
	}
	state := r.elementInternals[node]
	if node.HasAttribute("aria-labelledby") && node.GetAttribute("aria-labelledby") != "" {
		ids := strings.Fields(node.GetAttribute("aria-labelledby"))
		refs := make([]interface{}, 0, len(ids))
		if node.Doc != nil {
			for _, id := range ids {
				var found *dom.Node
				node.Doc.Node.Walk(func(candidate *dom.Node) bool {
					if candidate.Element() && candidate.GetAttribute("id") == id {
						found = candidate
						return false
					}
					return true
				})
				if found == nil {
					return "", true
				}
				refs = append(refs, r.wrapNode(found))
			}
		}
		return r.accessibleNameFromElementReferences(node, r.vm.NewArray(refs...)), true
	}
	if refs, ok := r.ariaElementListReferences[node]["ariaLabelledByElements"]; ok {
		return r.accessibleNameFromElementReferences(node, refs), true
	}
	if node.HasAttribute("aria-labelledby") {
		return "", true
	}
	if node.HasAttribute("aria-label") {
		return strings.TrimSpace(node.GetAttribute("aria-label")), true
	}
	if state == nil {
		return "", false
	}
	if value, ok := state.ariaValues["ariaLabelledByElements"]; ok && !goja.IsNull(value) && !goja.IsUndefined(value) {
		return r.accessibleNameFromElementReferences(node, value), true
	}
	if value, ok := state.ariaValues["ariaLabel"]; ok && !goja.IsNull(value) && !goja.IsUndefined(value) {
		return value.String(), true
	}
	return "", false
}

func (r *Runtime) accessibleNameFromElementReferences(owner *dom.Node, value goja.Value) string {
	list, ok := value.(*goja.Object)
	if !ok {
		return ""
	}
	ownerRoot := r.shadowRootForNode(owner)
	parts := make([]string, 0, list.Get("length").ToInteger())
	for i, length := int64(0), list.Get("length").ToInteger(); i < length; i++ {
		if ref := r.getNode(list.Get(strconv.FormatInt(i, 10))); ref != nil {
			if ref.Doc != owner.Doc || r.shadowRootForNode(ref) != ownerRoot {
				return ""
			}
			if text := strings.TrimSpace(ref.TextContent()); text != "" {
				parts = append(parts, text)
			}
		}
	}
	return strings.Join(parts, " ")
}

func (r *Runtime) customFormOwner(node *dom.Node) *dom.Node {
	if node == nil {
		return nil
	}
	if id, ok := nullNamespaceAttribute(node, "form"); ok && node.Doc != nil && id != "" {
		var found *dom.Node
		r.walkRadioGroupTreeScope(node, func(candidate *dom.Node) bool {
			if candidate.Element() && candidate.Namespace == dom.NSHTML && candidate.Data == "form" {
				if candidateID, hasID := nullNamespaceAttribute(candidate, "id"); hasID && candidateID == id {
					found = candidate
					return false
				}
			}
			return true
		})
		return found
	}
	for parent := node.Parent; parent != nil; parent = parent.Parent {
		if parent.Element() && parent.Namespace == dom.NSHTML && parent.Data == "form" {
			return parent
		}
	}
	return nil
}

func (r *Runtime) isFormAssociatedCustomElement(node *dom.Node) bool {
	if node == nil || !node.Element() || node.Namespace != dom.NSHTML {
		return false
	}
	for _, constructing := range r.customConstructionNodes {
		if constructing == node {
			return false
		}
	}
	def := r.customElementInstances[node]
	if def == nil {
		def = r.customElementDefinitionForNode(node)
	}
	return def != nil && def.formAssociated
}
