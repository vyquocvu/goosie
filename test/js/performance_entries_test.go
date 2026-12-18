package js_test

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func perfRuntime(t *testing.T) *js.Runtime {
	t.Helper()
	doc := domtest.Parse(`<!DOCTYPE html><html><head><title>t</title></head><body></body></html>`)
	return newRuntime(t, js.Options{URL: "https://example.test/", DOM: doc, NavigationStart: time.Now()})
}

func TestPerformanceEntries(t *testing.T) {
	rt := perfRuntime(t)
	runJSCases(t, rt, []jsCase{
		{"mark returns undefined", `String(performance.mark('a'))`, "undefined"},
		{"mark recorded", `performance.getEntriesByType('mark').map(function(e){return e.name+':'+e.entryType}).join()`, "a:mark"},
		{"getEntries includes marks", `performance.getEntries().length >= 1`, "true"},
		{"mark with startTime", `(function(){performance.mark('b',{startTime:5});return performance.getEntriesByName('b')[0].startTime})()`, "5"},
		{"mark entry has duration", `performance.getEntriesByName('a')[0].duration`, "0"},
		{"measure between marks", `(function(){performance.mark('m1',{startTime:10});performance.mark('m2',{startTime:30});performance.measure('x','m1','m2');var e=performance.getEntriesByName('x')[0];return e.entryType+'/'+e.startTime+'/'+e.duration})()`, "measure/10/20"},
		{"measure by name filter", `performance.getEntriesByName('x','mark').length`, "0"},
		{"measure with options", `(function(){performance.measure('y',{start:10,end:40});var e=performance.getEntriesByName('y')[0];return e.startTime+'/'+e.duration})()`, "10/30"},
		{"measure missing mark throws", `(function(){try{performance.measure('z','nope')}catch(e){return e.name}})()`, "SyntaxError"},
		{"entry toJSON", `(function(){performance.mark('j',{startTime:7});var e=performance.getEntriesByName('j')[0];return JSON.stringify(e.toJSON())})()`, `{"name":"j","entryType":"mark","startTime":7,"duration":0}`},
		{"clearMarks", `(function(){performance.clearMarks('a');return performance.getEntriesByType('mark').filter(function(e){return e.name==='a'}).length})()`, "0"},
		{"clearMeasures all", `(function(){performance.clearMeasures();return performance.getEntriesByType('measure').length})()`, "0"},
		{"marks survive measure clear", `performance.getEntriesByType('mark').length > 0`, "true"},
	})
}

func TestPerformanceObserver(t *testing.T) {
	rt := perfRuntime(t)
	runJSCases(t, rt, []jsCase{
		{"observer constructor", `typeof PerformanceObserver`, "function"},
		{"non-function throws", `(function(){try{new PerformanceObserver(1)}catch(e){return e.name}})()`, "TypeError"},
		{"observe records entries", `(function(){window.__seen=[];var ob=new PerformanceObserver(function(list){window.__seen.push(list.getEntries().map(function(e){return e.name}).join())});ob.observe({type:'mark'});performance.mark('o1');performance.mark('o2');return 'scheduled'})()`, "scheduled"},
	})
	pumpAsyncRuntime(t, rt)
	runJSCases(t, rt, []jsCase{
		{"observer delivered", `window.__seen.join('|')`, "o1,o2"},
		{"type filter", `(function(){window.__measures=0;var ob=new PerformanceObserver(function(list){window.__measures+=list.getEntries().length});ob.observe({entryTypes:['measure']});performance.mark('not-measure');performance.measure('yes');return 'scheduled'})()`, "scheduled"},
	})
	pumpAsyncRuntime(t, rt)
	runJSCases(t, rt, []jsCase{
		{"entryTypes filter delivered only measures", `window.__measures`, "1"},
		{"takeRecords drains", `(function(){var ob=new PerformanceObserver(function(){});ob.observe({type:'mark'});performance.mark('t1');var got=ob.takeRecords();var again=ob.takeRecords();return got.length+'/'+again.length})()`, "1/0"},
		{"disconnect stops delivery", `(function(){window.__afterDisconnect=0;var ob=new PerformanceObserver(function(list){window.__afterDisconnect+=list.getEntries().length});ob.observe({type:'mark'});ob.disconnect();performance.mark('d1');return 'scheduled'})()`, "scheduled"},
	})
	pumpAsyncRuntime(t, rt)
	runJSCases(t, rt, []jsCase{
		{"no delivery after disconnect", `window.__afterDisconnect`, "0"},
		{"buffered delivers existing", `(function(){window.__buffered=-1;var ob=new PerformanceObserver(function(list){window.__buffered=list.getEntries().length});ob.observe({type:'mark', buffered:true});return 'scheduled'})()`, "scheduled"},
	})
	pumpAsyncRuntime(t, rt)
	runJSCases(t, rt, []jsCase{
		{"buffered count", `window.__buffered > 0`, "true"},
	})
}
