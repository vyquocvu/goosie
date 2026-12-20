package js_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func xpathFixtureRuntime(t *testing.T) *js.Runtime {
	t.Helper()
	doc := domtest.Parse(`<html><body><div id="a" hx-on:click="go()" class="x">hello <span data-hx-on-foo="1">S</span><p>one</p><p>two</p></div><div id="b" data-hx-trigger="load">world</div><section id="c"><p>three</p></section><input id="in1" value="v1"></body></html>`)
	return newRuntime(t, js.Options{URL: "https://example.test/", DOM: doc})
}

func TestXPathEvaluatorMeasuredBundleExpression(t *testing.T) {
	r := xpathFixtureRuntime(t)
	src := `
		var Ct = (new XPathEvaluator).createExpression('.//*[@*[ starts-with(name(), "hx-on:") or starts-with(name(), "data-hx-on:") or' +
			' starts-with(name(), "hx-on-") or starts-with(name(), "data-hx-on-") ]]');
		function collect(e) {
			var out = [];
			var n = Ct.evaluate(e);
			var node;
			while (node = n.iterateNext()) out.push(node.nodeName + ':' + (node.getAttribute('id') || node.textContent));
			return out.join(',');
		}
		var out = (Ct instanceof XPathExpression) + '/' + (new XPathEvaluator() instanceof XPathEvaluator) + '/' +
			collect(document) + '/' + collect(document.body);
		out;
	`
	got := evalString(t, r, src)
	want := "true/true/DIV:a,SPAN:S/DIV:a,SPAN:S"
	if got != want {
		t.Fatalf("measured expression = %q, want %q", got, want)
	}
}

func TestXPathPathsPredicatesAndRelativeContext(t *testing.T) {
	r := xpathFixtureRuntime(t)
	src := `
		function snapIds(expr, ctx) {
			var res = document.evaluate(expr, ctx || document, null, XPathResult.ORDERED_NODE_SNAPSHOT_TYPE, null);
			var parts = [];
			for (var i = 0; i < res.snapshotLength; i++) {
				var n = res.snapshotItem(i);
				parts.push(n.nodeType === 2 ? n.name + '=' + n.value : n.nodeName + ':' + (n.getAttribute && n.getAttribute('id') ? n.getAttribute('id') : n.textContent));
			}
			return parts.join(',');
		}
		var divA = document.getElementById('a');
		var span = document.querySelector('span');
		var out = [
			snapIds('//div'),
			snapIds('/html/body/div[2]'),
			snapIds('//p[1]'),
			snapIds('//p[last()]'),
			snapIds('//p[2]'),
			snapIds("//div[@id='a']/p[2]"),
			snapIds('//div[@id="b"]'),
			snapIds("//div[contains(@id,'b')]"),
			snapIds("//div[starts-with(@id,'a')]"),
			snapIds('//div[@id]'),
			snapIds("//div[@id='a' or @id='b']"),
			snapIds("//div[@id='a' and @class='x']"),
			snapIds("//div[@id='a' and @class='y']"),
			snapIds("//div[@id!='a']"),
			snapIds('//span | //p[1]'),
			snapIds('//@id'),
			snapIds('.//p', divA),
			snapIds('./p[1]', divA),
			snapIds('//div', span),
			document.evaluate('..', span, null, XPathResult.FIRST_ORDERED_NODE_TYPE, null).singleNodeValue.getAttribute('id'),
			document.evaluate('//div/text()', document, null, XPathResult.ORDERED_NODE_SNAPSHOT_TYPE, null).snapshotLength,
			document.evaluate('./node()', divA, null, XPathResult.ORDERED_NODE_SNAPSHOT_TYPE, null).snapshotLength
		].join(';');
		out;
	`
	got := evalString(t, r, src)
	want := "DIV:a,DIV:b;DIV:b;P:one,P:three;P:two,P:three;P:two;P:two;DIV:b;DIV:b;DIV:a;DIV:a,DIV:b;DIV:a,DIV:b;DIV:a;;DIV:b;SPAN:S,P:one,P:three;id=a,id=b,id=c,id=in1;P:one,P:two;P:one;DIV:a,DIV:b;a;2;4"
	if got != want {
		t.Fatalf("xpath paths = %q, want %q", got, want)
	}
}

func TestXPathResultTypesSnapshotAndIterator(t *testing.T) {
	r := xpathFixtureRuntime(t)
	src := `
		function iter(expr) {
			var res = document.evaluate(expr, document, null, XPathResult.ORDERED_NODE_ITERATOR_TYPE, null);
			var parts = [], n;
			while (n = res.iterateNext()) parts.push(n.getAttribute ? n.getAttribute('id') : n.nodeName);
			return parts.join(',') + '/' + res.iterateNext();
		}
		var anyRes = document.evaluate('//div', document, null, XPathResult.ANY_TYPE, null);
		var first = document.evaluate("//div[@id='b']", document, null, XPathResult.FIRST_ORDERED_NODE_TYPE, null);
		var countAny = document.evaluate('count(//div)', document, null, XPathResult.ANY_TYPE, null);
		var countStr = document.evaluate('count(//div)', document, null, XPathResult.STRING_TYPE, null);
		var strRes = document.evaluate('string(//div[1]/@id)', document, null, XPathResult.ANY_TYPE, null);
		var boolRes = document.evaluate('boolean(//nope)', document, null, XPathResult.ANY_TYPE, null);
		var numRes = document.evaluate('//div', document, null, XPathResult.NUMBER_TYPE, null);
		var snapRes = document.evaluate('//div', document, null, XPathResult.ORDERED_NODE_SNAPSHOT_TYPE, null);
		var iterDiv = iter('//div');
		document.getElementById('b').remove();
		var accessorError = '';
		try { snapRes.numberValue; } catch (e) { accessorError = e.name; }
		var out = [
			[XPathResult.ANY_TYPE, XPathResult.NUMBER_TYPE, XPathResult.STRING_TYPE, XPathResult.BOOLEAN_TYPE,
			 XPathResult.UNORDERED_NODE_ITERATOR_TYPE, XPathResult.ORDERED_NODE_ITERATOR_TYPE,
			 XPathResult.UNORDERED_NODE_SNAPSHOT_TYPE, XPathResult.ORDERED_NODE_SNAPSHOT_TYPE,
			 XPathResult.ANY_UNORDERED_NODE_TYPE, XPathResult.FIRST_ORDERED_NODE_TYPE].join(','),
			anyRes.resultType,
			anyRes instanceof XPathResult,
			iterDiv,
			first.resultType + ':' + first.singleNodeValue.getAttribute('id'),
			countAny.resultType + ':' + countAny.numberValue,
			countStr.resultType + ':' + countStr.stringValue,
			strRes.resultType + ':' + strRes.stringValue,
			boolRes.resultType + ':' + boolRes.booleanValue,
			numRes.resultType + ':' + (numRes.numberValue !== numRes.numberValue),
			snapRes.snapshotLength + ':' + snapRes.snapshotItem(9),
			accessorError,
			snapRes.snapshotItem(0).getAttribute('id')
		].join(';');
		out;
	`
	got := evalString(t, r, src)
	want := "0,1,2,3,4,5,6,7,8,9;4;true;a,b/null;9:b;1:2;2:2;2:a;3:false;1:true;2:null;TypeError;a"
	if got != want {
		t.Fatalf("xpath result types = %q, want %q", got, want)
	}
}

func TestXPathSyntaxNamespaceAndResolverErrors(t *testing.T) {
	r := xpathFixtureRuntime(t)
	src := `
		function errName(fn) {
			try { fn(); return 'none'; } catch (e) { return e.name + ':' + (e instanceof DOMException); }
		}
		var resolver = { lookupNamespaceURI: function(prefix) { return prefix === 'x' ? 'http://www.w3.org/1999/xhtml' : null; } };
		var nsExpr = new XPathEvaluator().createExpression('//x:div', resolver);
		var viaExpr = nsExpr.evaluate(document, XPathResult.ORDERED_NODE_SNAPSHOT_TYPE, null);
		var viaDoc = document.evaluate('//x:div', document, resolver, XPathResult.ORDERED_NODE_SNAPSHOT_TYPE, null);
		var out = [
			errName(function() { document.evaluate('//div[', document, null, 0, null); }),
			errName(function() { document.evaluate('', document, null, 0, null); }),
			errName(function() { document.evaluate('$x', document, null, 0, null); }),
			errName(function() { document.evaluate('//div/ancestor::span', document, null, 0, null); }),
			errName(function() { document.evaluate('//x:div', document, null, 0, null); }),
			errName(function() { new XPathEvaluator().createExpression('//div['); }),
			errName(function() { document.evaluate('//div', null, null, 0, null); }),
			viaExpr.snapshotLength,
			viaDoc.snapshotLength,
			document.createNSResolver(document.documentElement).lookupNamespaceURI('xml')
		].join(';');
		out;
	`
	got := evalString(t, r, src)
	want := "SyntaxError:true;SyntaxError:true;SyntaxError:true;SyntaxError:true;NamespaceError:true;SyntaxError:true;TypeError:false;2;2;http://www.w3.org/XML/1998/namespace"
	if got != want {
		t.Fatalf("xpath errors = %q, want %q", got, want)
	}
}
