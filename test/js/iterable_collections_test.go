package js_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func TestCollectionInterfacesAreIterable(t *testing.T) {
	doc := domtest.Parse(`<!DOCTYPE html><html><head><title>t</title><style>p{color:red}</style></head><body>
		<div id="d" class="c0 c1" data-x="1">x</div>
		<form id="f"><input name="q" value="v"><input id="in" type="file"></form>
	</body></html>`)
	rt := newRuntime(t, js.Options{URL: "https://example.test/", DOM: doc})
	runJSCases(t, rt, []jsCase{
		{"querySelectorAll spread", `[...document.querySelectorAll('div')].length`, "1"},
		{"getElementsByTagName spread", `[...document.getElementsByTagName('div')].length`, "1"},
		{"children spread", `[...document.body.children].length`, "2"},
		{"images spread", `[...document.images].length`, "0"},
		{"forms spread", `[...document.forms].length`, "1"},
		{"styleSheets spread", `[...document.styleSheets].length`, "1"},
		{"cssRules spread", `[...document.styleSheets[0].cssRules].length`, "1"},
		{"classList spread", `[...document.getElementById('d').classList].join(',')`, "c0,c1"},
		{"attributes spread", `[...document.getElementById('d').attributes].map(function(a){return a.name}).join(',')`, "id,class,data-x"},
		{"attributes Array.from", `Array.from(document.getElementById('d').attributes).length`, "3"},
		{"attributes indexed access", `document.getElementById('d').attributes[0].value`, "d"},
		{"attributes named access", `document.getElementById('d').attributes['data-x'].value`, "1"},
		{"attributes iterator identity", `document.getElementById('d').attributes[Symbol.iterator] === Array.prototype[Symbol.iterator]`, "true"},
		{"form elements spread", `[...document.getElementById('f').elements].length`, "2"},
		{"file list spread", `[...document.getElementById('in').files].length`, "0"},
		{"formData spread", `[...new FormData()].length`, "0"},
		{"headers spread", `[...new Headers()].length`, "0"},
		{"urlSearchParams spread", `[...new URLSearchParams('a=1')].length`, "1"},
		{"getClientRects spread", `[...document.createElement('div').getClientRects()].length`, "0"},
		{"getClientRects iterator identity", `document.createElement('div').getClientRects()[Symbol.iterator] === Array.prototype[Symbol.iterator]`, "true"},
		{"select options spread", `(function(){var s=document.createElement('select');s.innerHTML='<option>1</option><option>2</option>';document.body.appendChild(s);return [...s.options].length})()`, "2"},
		{"dataTransfer items spread", `[...new DataTransfer().items].length`, "0"},
		{"fonts spread", `[...document.fonts].length`, "0"},
		{"fonts size", `document.fonts.size`, "0"},
		{"fonts values is iterator", `document.fonts.values().next().done`, "true"},
		{"fonts keys is iterator", `document.fonts.keys().next().done`, "true"},
		{"fonts entries is iterator", `document.fonts.entries().next().done`, "true"},
		{"fonts forEach", `document.fonts.forEach(function(){}), 'ran'`, "ran"},
		{"fonts iterator identity", `document.fonts[Symbol.iterator] === document.fonts.values`, "true"},
	})
}
