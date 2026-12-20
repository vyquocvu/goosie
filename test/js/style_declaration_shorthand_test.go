package js_test

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func TestInlineBorderWidthShorthandStaysSingleDeclaration(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/", DOM: domtest.Parse(`<!doctype html><html><head></head><body></body></html>`), Timeout: 5 * time.Second})
	err := r.Run(`
		var el = document.createElement('div');
		document.body.appendChild(el);
		el.style.borderWidth = '2px';
		if (el.getAttribute('style') !== 'border-width: 2px;') throw new Error('style attribute = ' + el.getAttribute('style'));
		if (el.style.borderTopWidth !== '2px') throw new Error('borderTopWidth = ' + el.style.borderTopWidth);
		if (el.style.getPropertyValue('border-left-width') !== '2px') throw new Error('border-left-width = ' + el.style.getPropertyValue('border-left-width'));
		el.style.borderTopWidth = '5px';
		if (el.getAttribute('style') !== 'border-width: 5px 2px 2px;') throw new Error('style attribute after longhand = ' + el.getAttribute('style'));
		if (el.style.borderWidth !== '5px 2px 2px') throw new Error('borderWidth = ' + el.style.borderWidth);
		el.style.borderWidth = '4px';
		if (el.getAttribute('style') !== 'border-width: 4px;') throw new Error('style attribute after reset = ' + el.getAttribute('style'));
		if (el.style.borderTopWidth !== '4px') throw new Error('borderTopWidth after reset = ' + el.style.borderTopWidth);
		el.style['border-width'] = '1px';
		if (el.getAttribute('style') !== 'border-width: 1px;') throw new Error('style attribute after dashed set = ' + el.getAttribute('style'));
	`, "style-border-shorthand.js")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestInlineBorderShorthandClearingLonghands(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/", DOM: domtest.Parse(`<!doctype html><html><head></head><body></body></html>`), Timeout: 5 * time.Second})
	err := r.Run(`
		var el = document.createElement('div');
		document.body.appendChild(el);
		el.style.borderWidth = '2px';
		el.style.borderTopWidth = '';
		if (el.style.borderTopWidth !== '') throw new Error('cleared borderTopWidth = ' + el.style.borderTopWidth);
		if (el.style.borderRightWidth !== '2px') throw new Error('borderRightWidth after clear = ' + el.style.borderRightWidth);
		if (el.getAttribute('style') !== 'border-right-width: 2px; border-bottom-width: 2px; border-left-width: 2px;') throw new Error('style attribute after clear = ' + el.getAttribute('style'));
		el.style.borderTopWidth = '5px';
		if (el.style.borderWidth !== '5px 2px 2px') throw new Error('borderWidth after re-set = ' + el.style.borderWidth);
		el.style.borderRightWidth = '';
		el.style.borderBottomWidth = '';
		el.style.borderLeftWidth = '';
		el.style.borderTopWidth = '';
		if (el.style.length !== 0) throw new Error('length after clearing all longhands = ' + el.style.length);
		var other = document.createElement('div');
		document.body.appendChild(other);
		other.style.borderBottom = 'var(--border-width, 1px)';
		other.style.borderColor = 'rgba(117,117,117,1)';
		if (other.style.borderBottom !== '') throw new Error('borderBottom = ' + other.style.borderBottom);
		if (other.style.borderColor !== 'rgba(117,117,117,1)') throw new Error('borderColor = ' + other.style.borderColor);
	`, "style-border-clearing.js")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestInlineWebkitFilterAliasesFilter(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/", DOM: domtest.Parse(`<!doctype html><html><head></head><body></body></html>`), Timeout: 5 * time.Second})
	err := r.Run(`
		var el = document.createElement('div');
		document.body.appendChild(el);
		el.style.webkitFilter = 'grayscale(20%)';
		if (el.getAttribute('style') !== 'filter: grayscale(20%);') throw new Error('style attribute = ' + el.getAttribute('style'));
		if (el.style.webkitFilter !== 'grayscale(20%)') throw new Error('webkitFilter = ' + el.style.webkitFilter);
		el.style['-webkit-filter'] = 'grayscale(30%)';
		if (el.getAttribute('style') !== 'filter: grayscale(30%);') throw new Error('style attribute after dashed set = ' + el.getAttribute('style'));
		if (el.style.filter !== 'grayscale(30%)') throw new Error('filter = ' + el.style.filter);
	`, "style-webkit-filter.js")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestGetElementsByNameIndexedAccess(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/", DOM: domtest.Parse(`<!doctype html><html><head></head><body></body></html>`), Timeout: 5 * time.Second})
	err := r.Run(`
		document.body.insertAdjacentHTML('afterbegin', '<iframe name="byname-frame"></iframe><form name="byname-form"></form>');
		var matches = document.getElementsByName('byname-frame');
		if (matches.length !== 1) throw new Error('length = ' + matches.length);
		var frame = document.querySelector('iframe');
		var form = document.querySelector('form');
		if (matches[0] !== frame) throw new Error('indexed access did not return the iframe');
		if (matches.item(0) !== frame) throw new Error('item(0) did not return the iframe');
		if (matches[0].nextSibling !== form) throw new Error('iframe nextSibling is not the form');
		frame.remove();
		if (matches.length !== 0) throw new Error('live length after removal = ' + matches.length);
		if (matches[0] !== undefined) throw new Error('indexed access after removal is not undefined');
	`, "get-elements-by-name.js")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
}
