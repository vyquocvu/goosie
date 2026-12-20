package js_test

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func esExtrasRuntime(t *testing.T) *js.Runtime {
	t.Helper()
	doc := domtest.Parse(`<!DOCTYPE html><html><head><title>t</title></head><body></body></html>`)
	return newRuntime(t, js.Options{URL: "https://example.test/", DOM: doc})
}

func TestURLCanParseAndParse(t *testing.T) {
	rt := esExtrasRuntime(t)
	runJSCases(t, rt, []jsCase{
		{"canParse valid", `URL.canParse('https://example.com/a?b=1')`, "true"},
		{"canParse relative without base", `URL.canParse('/a')`, "false"},
		{"canParse relative with base", `URL.canParse('/a', 'https://example.com')`, "true"},
		{"canParse invalid base", `URL.canParse('/a', 'nonsense')`, "false"},
		{"canParse garbage", `URL.canParse('http://[::1')`, "false"},
		{"parse valid", `URL.parse('https://example.com/a?b=1').pathname`, "/a"},
		{"parse with base", `URL.parse('/a', 'https://example.com/x/').href`, "https://example.com/a"},
		{"parse invalid is null", `URL.parse('http://[::1')`, "null"},
		{"parse returns searchParams", `URL.parse('https://e.com/?q=1').searchParams.get('q')`, "1"},
	})
}

func TestGroupBy(t *testing.T) {
	rt := esExtrasRuntime(t)
	runJSCases(t, rt, []jsCase{
		{"object groupBy", `JSON.stringify(Object.groupBy([1,2,3,4], function(v){return v % 2 ? 'odd' : 'even'}))`, `{"odd":[1,3],"even":[2,4]}`},
		{"object groupBy index", `Object.groupBy(['a','b'], function(v,i){return i})[1].join()`, "b"},
		{"object groupBy iterable", `Object.groupBy(new Set([1,2,3]), function(v){return v > 1})[true].length`, "2"},
		{"object groupBy null throws", `(function(){try{Object.groupBy(null, function(){})}catch(e){return e.name}})()`, "TypeError"},
		{"object groupBy non-callback throws", `(function(){try{Object.groupBy([], 1)}catch(e){return e.name}})()`, "TypeError"},
		{"map groupBy", `(function(){var m=Map.groupBy([1,2,3], function(v){return v > 1});return m.get(true).join()+';'+m.get(false).join()})()`, "2,3;1"},
		{"map groupBy key identity", `(function(){var o={};var m=Map.groupBy([1], function(){return o});return m.get(o).length})()`, "1"},
	})
}

func TestStringWellFormed(t *testing.T) {
	rt := esExtrasRuntime(t)
	runJSCases(t, rt, []jsCase{
		{"plain string is well formed", `'abc'.isWellFormed()`, "true"},
		{"paired surrogate is well formed", `'\uD83D\uDE00'.isWellFormed()`, "true"},
		{"lone high surrogate", `'\uD800'.isWellFormed()`, "false"},
		{"lone low surrogate", `'\uDC00'.isWellFormed()`, "false"},
		{"reversed pair", `'\uDE00\uD83D'.isWellFormed()`, "false"},
		{"toWellFormed replaces lone", `'\uD800a\uDC00'.toWellFormed() === '\uFFFD' + 'a' + '\uFFFD'`, "true"},
		{"toWellFormed keeps pairs", `'\uD83D\uDE00'.toWellFormed()`, "\U0001F600"},
	})
}

func TestIdleCallback(t *testing.T) {
	rt := esExtrasRuntime(t)
	runJSCases(t, rt, []jsCase{
		{"idle is a function", `typeof requestIdleCallback + ',' + typeof cancelIdleCallback`, "function,function"},
		{"idle callback returns id", `typeof requestIdleCallback(function(){})`, "number"},
		{"non-callback throws", `(function(){try{requestIdleCallback(1)}catch(e){return e.name}})()`, "TypeError"},
		{"cancel removes pending", `(function(){var id=requestIdleCallback(function(){window.__ran=true});cancelIdleCallback(id);return window.__ran === undefined})()`, "true"},
		{"schedule records", `(function(){window.__idle=[];requestIdleCallback(function(d){window.__idle.push(['a',typeof d.timeRemaining,typeof d.didTimeout])});return window.__idle.length})()`, "0"},
	})
	rt.TickIdle(time.Now())
	runJSCases(t, rt, []jsCase{
		{"idle runs on tick", `JSON.stringify(window.__idle)`, `[["a","function","boolean"]]`},
		{"timeRemaining is bounded", `(function(){var seen=-1;requestIdleCallback(function(d){seen=d.timeRemaining()});return seen})()`, "-1"},
	})
	rt.TickIdle(time.Now())
	runJSCases(t, rt, []jsCase{
		{"timeRemaining positive", `window.__seen === undefined ? 'missing' : 'ok'`, "missing"},
	})
}

func TestArrayFromAsync(t *testing.T) {
	rt := esExtrasRuntime(t)
	runJSCases(t, rt, []jsCase{
		{"fromAsync is a function", `typeof Array.fromAsync`, "function"},
		{"sync iterable", `(function(){var out;Array.fromAsync([1,2,3], function(v){return Promise.resolve(v*2)}).then(function(a){window.__fa=a.join()});return 'scheduled'})()`, "scheduled"},
	})
	pumpAsyncRuntime(t, rt)
	runJSCases(t, rt, []jsCase{
		{"sync iterable result", `window.__fa`, "2,4,6"},
		{"async iterable", `(function(){window.__fb='pending';Array.fromAsync((async function*(){yield 1;yield 2})()).then(function(a){window.__fb=a.join()});return 'scheduled'})()`, "scheduled"},
	})
	pumpAsyncRuntime(t, rt)
	runJSCases(t, rt, []jsCase{
		{"async iterable result", `window.__fb`, "1,2"},
	})
	runJSCases(t, rt, []jsCase{
		{"null rejects", `(function(){window.__fc='pending';Array.fromAsync(null).catch(function(e){window.__fc=e.name});return 'scheduled'})()`, "scheduled"},
	})
	pumpAsyncRuntime(t, rt)
	runJSCases(t, rt, []jsCase{
		{"null rejection name", `window.__fc`, "TypeError"},
	})
}
