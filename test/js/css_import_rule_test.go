package js_test

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

const cssImportRulePage = `<!doctype html><html><head>
<style id="S1">@import url("imp.css") screen and (min-width: 100px);
@import "plain.css";
@import url("missing.css");
p.a { color: rgb(1,1,1); }</style>
<style id="S2">@import url("layer.css") layer(foo) supports(display: grid) screen;
@import url("bare.css") layer;
p.b { color: rgb(2,2,2); }</style>
</head><body><p class="a">alpha</p></body></html>`

func cssImportRuleRuntime(t *testing.T) *js.Runtime {
	t.Helper()
	r, err := js.New(js.Options{
		DOM:     domtest.Parse(cssImportRulePage),
		URL:     "https://example.test/dir/index.html",
		Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("js.New: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	r.SetLinkedCSSProvider(func(url string) (string, bool) {
		texts := map[string]string{
			"https://example.test/dir/imp.css":   `@import url("deep.css"); p.imp { color: rgb(9,0,0); }`,
			"https://example.test/dir/deep.css":  `p.deep { color: rgb(5,0,0); }`,
			"https://example.test/dir/plain.css": `p.plain { color: rgb(3,0,0); }`,
			"https://example.test/dir/layer.css": `p.layer { color: rgb(4,0,0); }`,
			"https://example.test/dir/bare.css":  `p.bare { color: rgb(6,0,0); }`,
		}
		text, ok := texts[url]
		return text, ok
	})
	return r
}

func TestCSSImportRulePrecedesTheStyleRulesOfItsSheet(t *testing.T) {
	r := cssImportRuleRuntime(t)
	got := mustCSSOM(t, r, `
		var sheet = document.styleSheets[0];
		var imp = sheet.cssRules[0];
		var child = imp.styleSheet;
		var deep = child.cssRules[0];
		[
			sheet.cssRules.length,
			imp.type, imp.href, CSSRule.IMPORT_RULE,
			imp instanceof CSSImportRule, imp instanceof CSSStyleRule,
			Object.prototype.toString.call(imp),
			Object.getPrototypeOf(imp) === CSSImportRule.prototype,
			Object.getPrototypeOf(CSSImportRule.prototype) === CSSRule.prototype,
			Object.getPrototypeOf(CSSRule.prototype) === Object.prototype,
			String(imp.parentRule), imp.parentStyleSheet === sheet,
			Object.getOwnPropertyNames(CSSImportRule.prototype).join('+'),
			imp.hasOwnProperty('href'),
			sheet.cssRules[1].cssText,
			sheet.cssRules[3].type, sheet.cssRules[3].selectorText,
			child.href, String(child.ownerNode), child.parentStyleSheet === sheet,
			child.type, child.disabled, child.media.mediaText,
			child.cssRules.length, child.cssRules[1].selectorText,
			String(child.cssRules[1].parentRule), child.cssRules[1].parentStyleSheet === child,
			deep.type, deep.href, deep.styleSheet.href, deep.styleSheet.cssRules[0].selectorText,
			imp.styleSheet === child, child.cssRules === child.cssRules,
			String(sheet.cssRules[2].styleSheet), sheet.cssRules[2].styleSheet.href, sheet.cssRules[2].styleSheet.cssRules.length
		].join('|')
	`)
	want := "4|3|imp.css|3|true|false|[object CSSImportRule]|true|true|true|null|true|href+media+styleSheet+layerName+supportsText+constructor|false|@import url(\"plain.css\");|1|p.a|https://example.test/dir/imp.css|null|true|text/css|false||2|p.imp|null|true|3|deep.css|https://example.test/dir/deep.css|p.deep|true|true|[object CSSStyleSheet]|https://example.test/dir/missing.css|0"
	if got != want {
		t.Errorf("CSSImportRule shape\ngot:  %s\nwant: %s", got, want)
	}
}

func TestCSSImportRuleMediaLayerAndSupports(t *testing.T) {
	r := cssImportRuleRuntime(t)
	got := mustCSSOM(t, r, `
		var imp = document.styleSheets[0].cssRules[0];
		var plain = document.styleSheets[0].cssRules[1];
		var layered = document.styleSheets[1].cssRules[0];
		var bare = document.styleSheets[1].cssRules[1];
		function desc(prop) { var d = Object.getOwnPropertyDescriptor(CSSImportRule.prototype, prop); return [typeof d.get, typeof d.set, String(d.enumerable), String(d.configurable)].join(',') }
		[
			imp.media.mediaText, imp.media.length, String(imp.media.item(0)), String(imp.media[0]), String(imp.media), imp.media === imp.media,
			Object.prototype.toString.call(imp.media),
			imp.cssText, plain.cssText, String(plain.layerName), String(plain.supportsText),
			layered.layerName, layered.supportsText, layered.media.mediaText, layered.cssText,
			String(bare.layerName), String(bare.supportsText), bare.cssText,
			desc('href'), desc('media'), desc('styleSheet'), desc('layerName'), desc('supportsText')
		].join('|')
	`)
	want := "screen and (min-width: 100px)|1|screen and (min-width: 100px)|screen and (min-width: 100px)|screen and (min-width: 100px)|true|[object MediaList]|" +
		"@import url(\"imp.css\") screen and (min-width: 100px);|@import url(\"plain.css\");|null|null|" +
		"foo|display: grid|screen|@import url(\"layer.css\") layer(foo) supports(display: grid) screen;|" +
		"|null|@import url(\"bare.css\") layer;|" +
		"function,undefined,true,true|function,function,true,true|function,undefined,true,true|function,undefined,true,true|function,undefined,true,true"
	if got != want {
		t.Errorf("CSSImportRule media/layer/supports\ngot:  %s\nwant: %s", got, want)
	}
}

func TestCSSImportRuleMediaIsWritableAndConstructorIsIllegal(t *testing.T) {
	r := cssImportRuleRuntime(t)
	got := mustCSSOM(t, r, `
		var plain = document.styleSheets[0].cssRules[1];
		plain.media.mediaText = 'print';
		var afterText = plain.cssText + '|' + plain.media.mediaText;
		plain.media = 'screen';
		var afterAssign = plain.cssText + '|' + plain.media.mediaText;
		var ctor = 'none';
		try { new CSSImportRule(); } catch (e) { ctor = e.constructor.name + ': ' + e.message }
		var call = 'none';
		try { CSSImportRule(); } catch (e) { call = e.constructor.name + ': ' + e.message }
		[afterText, afterAssign, ctor, call].join('|')
	`)
	want := "@import url(\"plain.css\") print;|print|@import url(\"plain.css\") screen;|screen|TypeError: Failed to construct 'CSSImportRule': Illegal constructor|TypeError: Illegal constructor"
	if got != want {
		t.Errorf("CSSImportRule media write / constructor\ngot:  %s\nwant: %s", got, want)
	}
}
