package js_test

import (
	"testing"

	"github.com/vyquocvu/goosie/test/domtest"
)

func TestFormControlsCollectionIndexedAndNamedAccess(t *testing.T) {
	doc := domtest.Parse(`<form id="f"><input name="2"><input name="03"></form>`)
	r := newDOMRuntime(t, doc)
	got, err := r.Evaluate(`(function(){
		var f = document.getElementById('f');
		var i = f.elements[0];
		var j = f.elements[1];
		return [
			f.elements.length,
			f.elements.item(0) === i,
			f.elements.item(1) === j,
			f.elements.item(2) === null,
			f.elements.item(-1) === null,
			f.elements[0] === i,
			f.elements['2'] === undefined,
			f.elements['03'] === j,
			f.elements.namedItem('2') === i,
			f.elements.namedItem('03') === j,
			Array.from(f.elements).map(function(e){return e.name}).join(',')
		].join('|');
	})()`)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if got != "2|true|true|true|true|true|true|true|true|true|2,03" {
		t.Fatalf("form.elements access = %q", got)
	}
}

func TestRadioNodeListItemAndIndexedAccess(t *testing.T) {
	doc := domtest.Parse(`<form id="f">
		<input type="radio" name="radio" value="x">
		<input type="radio" name="radio" value="y">
		<input type="radio" name="radio" value="z">
	</form>`)
	r := newDOMRuntime(t, doc)
	got, err := r.Evaluate(`(function(){
		var f = document.getElementById('f');
		var list = f.radio;
		return [
			list.length,
			list.item(0).value,
			list.item(2).value,
			list.item(3) === null,
			list.item(-1) === null,
			list[1].value,
			f.elements.namedItem('radio').item(1).value
		].join('|');
	})()`)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if got != "3|x|z|true|true|y|y" {
		t.Fatalf("RadioNodeList access = %q", got)
	}
}
