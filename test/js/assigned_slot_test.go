package js_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func assignedSlotRuntime(t *testing.T) *js.Runtime {
	t.Helper()
	doc := domtest.Parse("<!DOCTYPE html><html><body></body></html>")
	return newRuntime(t, js.Options{URL: "https://example.test/slots", DOM: doc})
}

func TestAssignedSlotReportsNamedAndDefaultSlots(t *testing.T) {
	rt := assignedSlotRuntime(t)
	got := evalString(t, rt, `
		var host = document.createElement('div');
		var root = host.attachShadow({mode: 'open'});
		root.innerHTML = '<slot name="x"></slot><slot></slot>';
		var named = document.createElement('span');
		named.setAttribute('slot', 'x');
		var def = document.createElement('span');
		var text = document.createTextNode('t');
		host.appendChild(named);
		host.appendChild(def);
		host.appendChild(text);
		document.body.appendChild(host);
		JSON.stringify({
			named: named.assignedSlot.name,
			def: def.assignedSlot.name,
			text: text.assignedSlot.name,
			namedIsSlot: named.assignedSlot.tagName,
			none: document.createElement('span').assignedSlot,
			unassignedText: document.createTextNode('u').assignedSlot
		})
	`)
	want := `{"named":"x","def":"","text":"","namedIsSlot":"SLOT","none":null,"unassignedText":null}`
	if got != want {
		t.Fatalf("assignedSlot = %s, want %s", got, want)
	}
}

func TestAssignedSlotHonorsManualAssignment(t *testing.T) {
	rt := assignedSlotRuntime(t)
	got := evalString(t, rt, `
		var host = document.createElement('div');
		var root = host.attachShadow({mode: 'open', slotAssignment: 'manual'});
		var slot = document.createElement('slot');
		root.appendChild(slot);
		var child = document.createElement('b');
		host.appendChild(child);
		var before = child.assignedSlot;
		slot.assign(child);
		var after = child.assignedSlot === slot;
		host.removeChild(child);
		JSON.stringify({before: before, after: after, detached: child.assignedSlot})
	`)
	want := `{"before":null,"after":true,"detached":null}`
	if got != want {
		t.Fatalf("manual assignedSlot = %s, want %s", got, want)
	}
}

func TestAssignedSlotIsInheritedAccessor(t *testing.T) {
	rt := assignedSlotRuntime(t)
	got := evalString(t, rt, `
		var own = document.createElement('div').hasOwnProperty('assignedSlot');
		var desc = Object.getOwnPropertyDescriptor(Element.prototype, 'assignedSlot');
		var textDesc = Object.getOwnPropertyDescriptor(Text.prototype, 'assignedSlot');
		JSON.stringify({own: own, elementGetter: typeof desc.get, elementSetter: desc.set === undefined,
			textGetter: typeof textDesc.get, enumerable: desc.enumerable, configurable: desc.configurable})
	`)
	want := `{"own":false,"elementGetter":"function","elementSetter":true,"textGetter":"function","enumerable":true,"configurable":true}`
	if got != want {
		t.Fatalf("assignedSlot descriptor = %s, want %s", got, want)
	}
}
