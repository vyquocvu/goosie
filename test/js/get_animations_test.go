package js_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func getAnimationsRuntime(t *testing.T) *js.Runtime {
	t.Helper()
	doc := domtest.Parse("<!DOCTYPE html><html><body></body></html>")
	return newRuntime(t, js.Options{URL: "https://example.test/animations", DOM: doc})
}

func TestElementGetAnimationsFiltersByTargetAndState(t *testing.T) {
	rt := getAnimationsRuntime(t)
	got := evalString(t, rt, `
		var el = document.createElement('div');
		document.body.appendChild(el);
		var a1 = el.animate([{opacity: 0}, {opacity: 1}], {duration: 1000});
		var a2 = el.animate([{opacity: 1}, {opacity: 0}], {duration: 1000});
		var child = document.createElement('span');
		el.appendChild(child);
		var a3 = child.animate([{opacity: 0}, {opacity: 1}], {duration: 1000});
		a2.cancel();
		var direct = el.getAnimations();
		var subtree = el.getAnimations({subtree: true});
		var paused = (a1.pause(), el.getAnimations().includes(a1));
		a1.play();
		a1.finish();
		var afterFinish = el.getAnimations().length;
		JSON.stringify({
			direct: direct.length, directIsA1: direct[0] === a1,
			subtree: subtree.length, subtreeHasA3: subtree.includes(a3),
			paused: paused, afterFinish: afterFinish
		})
	`)
	want := `{"direct":1,"directIsA1":true,"subtree":2,"subtreeHasA3":true,"paused":true,"afterFinish":0}`
	if got != want {
		t.Fatalf("Element.getAnimations = %s, want %s", got, want)
	}
}

func TestElementGetAnimationsKeepsFillForwards(t *testing.T) {
	rt := getAnimationsRuntime(t)
	got := evalString(t, rt, `
		var el = document.createElement('div');
		document.body.appendChild(el);
		var kept = el.animate([{opacity: 0}, {opacity: 1}], {duration: 1000, fill: 'forwards'});
		kept.finish();
		var dropped = el.animate([{opacity: 0}, {opacity: 1}], {duration: 1000, fill: 'backwards'});
		dropped.finish();
		JSON.stringify({kept: el.getAnimations().includes(kept), dropped: el.getAnimations().includes(dropped)})
	`)
	want := `{"kept":true,"dropped":false}`
	if got != want {
		t.Fatalf("Element.getAnimations fill = %s, want %s", got, want)
	}
}

func TestDocumentGetAnimationsUsesDocumentTree(t *testing.T) {
	rt := getAnimationsRuntime(t)
	got := evalString(t, rt, `
		var inDoc = document.createElement('div');
		document.body.appendChild(inDoc);
		var a1 = inDoc.animate([{opacity: 0}, {opacity: 1}], {duration: 1000});
		var detached = document.createElement('div');
		detached.animate([{opacity: 0}, {opacity: 1}], {duration: 1000});
		var host = document.createElement('div');
		document.body.appendChild(host);
		var shadow = host.attachShadow({mode: 'open'});
		var inner = document.createElement('span');
		shadow.appendChild(inner);
		var shadowAnim = inner.animate([{opacity: 0}, {opacity: 1}], {duration: 1000});
		var all = document.getAnimations();
		JSON.stringify({
			count: all.length, hasDoc: all.includes(a1),
			hasShadow: all.includes(shadowAnim),
			elementOwnShadow: inner.getAnimations().includes(shadowAnim),
			hostSubtreeShadow: host.getAnimations({subtree: true}).includes(shadowAnim)
		})
	`)
	want := `{"count":1,"hasDoc":true,"hasShadow":false,"elementOwnShadow":true,"hostSubtreeShadow":false}`
	if got != want {
		t.Fatalf("Document.getAnimations = %s, want %s", got, want)
	}
}

func TestGetAnimationsOptionsConversion(t *testing.T) {
	rt := getAnimationsRuntime(t)
	got := evalString(t, rt, `
		var el = document.createElement('div');
		var results = [];
		try { el.getAnimations(1); results.push('number'); } catch (e) { results.push(e.name); }
		try { el.getAnimations('x'); results.push('string'); } catch (e) { results.push(e.name); }
		try { el.getAnimations(null); results.push('null'); } catch (e) { results.push(e.name); }
		try { el.getAnimations(); results.push('none'); } catch (e) { results.push(e.name); }
		var child = document.createElement('span');
		el.appendChild(child);
		child.animate([{opacity: 0}, {opacity: 1}], {duration: 1000});
		results.push(el.getAnimations({subtree: 1}).length);
		results.join(',')
	`)
	want := "TypeError,TypeError,null,none,1"
	if got != want {
		t.Fatalf("getAnimations options = %s, want %s", got, want)
	}
}
