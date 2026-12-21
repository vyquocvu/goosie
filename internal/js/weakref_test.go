package js

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
)

func TestWeakRefAndFinalizationRegistry(t *testing.T) {
	doc, err := dom.ParseBounded(`<html><body></body></html>`, dom.ParseLimits{Nodes: 16, Depth: 8, Attributes: 8, AttributeBytes: 128})
	if err != nil {
		t.Fatalf("ParseBounded: %v", err)
	}
	rt, err := New(Options{DOM: doc, URL: "https://example.test/"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	v, err := rt.vm.RunString(`
		(function() {
			var target = { ok: 42 };
			var wr = new WeakRef(target);
			if (wr.deref() !== target) return "deref_mismatch";
			if (Object.prototype.toString.call(wr) !== "[object WeakRef]") return "wr_tag";
			var bad = false;
			try { new WeakRef(123); } catch (e) { bad = e instanceof TypeError; }
			if (!bad) return "wr_typeerror";
			var fr = new FinalizationRegistry(function() {});
			if (Object.prototype.toString.call(fr) !== "[object FinalizationRegistry]") return "fr_tag";
			fr.register(target, "held");
			if (fr.unregister({}) !== false) return "fr_unreg";
			var badFR = false;
			try { new FinalizationRegistry(123); } catch (e) { badFR = e instanceof TypeError; }
			if (!badFR) return "fr_typeerror";
			return "ok";
		})()
	`)
	if err != nil {
		t.Fatalf("Eval: %v", err)
	}
	if v.String() != "ok" {
		t.Fatalf("result = %q, want ok", v.String())
	}
}
