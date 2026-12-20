package js_test

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func TestHTMLSubmitButtonBehaviorLifecycle(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/", DOM: domtest.Parse(`<!doctype html><html><head></head><body></body></html>`), Timeout: 5 * time.Second})
	err := r.Run(`
		function mustThrowTypeError(fn, label) {
			try { fn(); } catch (e) {
				if (e instanceof TypeError) return;
				throw new Error(label + ' threw non-TypeError: ' + e);
			}
			throw new Error(label + ' did not throw');
		}
		if (typeof HTMLSubmitButtonBehavior !== 'function') throw new Error('HTMLSubmitButtonBehavior is not a constructor');
		var standalone = new HTMLSubmitButtonBehavior();
		if (!(standalone instanceof HTMLSubmitButtonBehavior)) throw new Error('behavior is not an instance');
		if (standalone.disabled !== false) throw new Error('disabled default is not false');
		if (standalone.formAction !== '' || standalone.formEnctype !== '' || standalone.formMethod !== '' || standalone.formTarget !== '' || standalone.name !== '' || standalone.value !== '') throw new Error('string defaults are not empty');
		if (standalone.formNoValidate !== false) throw new Error('formNoValidate default is not false');
		if (standalone.form !== null) throw new Error('standalone behavior form is not null');
		if (!standalone.labels || standalone.labels.length !== 0) throw new Error('standalone behavior labels is not empty');
		var formDesc = Object.getOwnPropertyDescriptor(HTMLSubmitButtonBehavior.prototype, 'form');
		if (!formDesc || typeof formDesc.get !== 'function' || formDesc.set !== undefined) throw new Error('form is not a read-only accessor');
		var labelsDesc = Object.getOwnPropertyDescriptor(HTMLSubmitButtonBehavior.prototype, 'labels');
		if (!labelsDesc || typeof labelsDesc.get !== 'function' || labelsDesc.set !== undefined) throw new Error('labels is not a read-only accessor');
		mustThrowTypeError(function() {
			class SubBehavior extends HTMLSubmitButtonBehavior {}
			new SubBehavior();
		}, 'subclass construction');
		customElements.define('x-behavior-plain', class extends HTMLElement {});
		var emptyHost = document.createElement('x-behavior-plain');
		var emptyInternals = emptyHost.attachInternals();
		if (!emptyInternals.behaviors || emptyInternals.behaviors.length !== 0) throw new Error('behaviors does not default to an empty array');
		if (!Object.isFrozen(emptyInternals.behaviors)) throw new Error('empty behaviors array is not frozen');
		var invalidValues = ['text', null, undefined, {value: 'x'}, 42, document.createElement('div')];
		for (var i = 0; i < invalidValues.length; i++) {
			var host = document.createElement('x-behavior-plain');
			var invalid = invalidValues[i];
			mustThrowTypeError(function() { host.attachInternals({behaviors: [invalid]}); }, 'invalid behavior entry ' + i);
		}
		var duplicateHost = document.createElement('x-behavior-plain');
		var duplicate = new HTMLSubmitButtonBehavior();
		mustThrowTypeError(function() { duplicateHost.attachInternals({behaviors: [duplicate, duplicate]}); }, 'duplicate behavior instance');
		var twoHost = document.createElement('x-behavior-plain');
		mustThrowTypeError(function() { twoHost.attachInternals({behaviors: [new HTMLSubmitButtonBehavior(), new HTMLSubmitButtonBehavior()]}); }, 'two behaviors of the same type');
		var shared = new HTMLSubmitButtonBehavior();
		var firstHost = document.createElement('x-behavior-plain');
		firstHost.attachInternals({behaviors: [shared]});
		var secondHost = document.createElement('x-behavior-plain');
		mustThrowTypeError(function() { secondHost.attachInternals({behaviors: [shared]}); }, 'behavior already attached elsewhere');
	`, "behavior-lifecycle.js")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestHTMLSubmitButtonBehaviorHostIntegration(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/", DOM: domtest.Parse(`<!doctype html><html><head></head><body></body></html>`), Timeout: 5 * time.Second})
	err := r.Run(`
		class SubmitHost extends HTMLElement {
			static get formAssociated() { return true; }
			constructor() {
				super();
				this.behavior_ = new HTMLSubmitButtonBehavior();
				this.internals_ = this.attachInternals({behaviors: [this.behavior_]});
			}
		}
		customElements.define('x-submit-host', SubmitHost);
		var form = document.createElement('form');
		var label = document.createElement('label');
		label.htmlFor = 'submit-host-1';
		document.body.appendChild(label);
		document.body.appendChild(form);
		var host = document.createElement('x-submit-host');
		host.id = 'submit-host-1';
		form.appendChild(host);
		if (host.internals_.behaviors.length !== 1) throw new Error('behaviors length is not 1');
		if (host.internals_.behaviors[0] !== host.behavior_) throw new Error('behaviors[0] is not the attached behavior');
		if (!Object.isFrozen(host.internals_.behaviors)) throw new Error('behaviors array is not frozen');
		host.internals_.behaviors[0] = new HTMLSubmitButtonBehavior();
		if (host.internals_.behaviors[0] !== host.behavior_) throw new Error('frozen behaviors array was modified');
		if (host.behavior_.form !== form) throw new Error('behavior form does not resolve to the owning form');
		if (host.behavior_.labels.length !== 1 || host.behavior_.labels[0] !== label) throw new Error('behavior labels does not contain the associated label');
		host.behavior_.name = 'preserved-btn';
		host.behavior_.value = 'Preserved';
		host.behavior_.disabled = true;
		host.remove();
		form.appendChild(host);
		if (host.behavior_.name !== 'preserved-btn' || host.behavior_.value !== 'Preserved' || host.behavior_.disabled !== true) throw new Error('behavior state was not preserved across reconnect');
	`, "behavior-host.js")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
}
