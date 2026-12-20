package js_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func TestIteratorHelpers(t *testing.T) {
	doc := domtest.Parse(`<!DOCTYPE html><html><head><title>t</title></head><body></body></html>`)
	rt := newRuntime(t, js.Options{URL: "https://example.test/", DOM: doc})
	runJSCases(t, rt, []jsCase{
		{"Iterator global", `typeof Iterator`, "function"},
		{"array values inherit map", `typeof [].values().map`, "function"},
		{"map", `[1,2,3].values().map(function(v){return v*2}).toArray().join()`, "2,4,6"},
		{"map index", `['a','b'].values().map(function(v,i){return v+i}).toArray().join()`, "a0,b1"},
		{"filter", `[1,2,3,4].values().filter(function(v){return v%2===0}).toArray().join()`, "2,4"},
		{"take", `[1,2,3,4].values().take(2).toArray().join()`, "1,2"},
		{"take zero", `[1,2].values().take(0).toArray().length`, "0"},
		{"take negative throws", `(function(){try{[].values().take(-1)}catch(e){return e.name}})()`, "RangeError"},
		{"drop", `[1,2,3,4].values().drop(2).toArray().join()`, "3,4"},
		{"drop past end", `[1].values().drop(5).toArray().length`, "0"},
		{"flatMap", `[[1,2],[3]].values().flatMap(function(a){return a.values()}).toArray().join()`, "1,2,3"},
		{"chaining", `[1,2,3,4,5].values().map(function(v){return v+1}).filter(function(v){return v%2===1}).take(2).toArray().join()`, "3,5"},
		{"reduce with initial", `[1,2,3].values().reduce(function(a,v){return a+v}, 10)`, "16"},
		{"reduce without initial", `[1,2,3].values().reduce(function(a,v){return a+v})`, "6"},
		{"reduce empty without initial throws", `(function(){try{[].values().reduce(function(){})}catch(e){return e.name}})()`, "TypeError"},
		{"forEach", `(function(){var out=[];[1,2].values().forEach(function(v){out.push(v)});return out.join()})()`, "1,2"},
		{"some", `[1,2,3].values().some(function(v){return v>2})`, "true"},
		{"every", `[1,2,3].values().every(function(v){return v>0})`, "true"},
		{"find", `[1,2,3].values().find(function(v){return v>1})`, "2"},
		{"map non-callable throws", `(function(){try{[].values().map(1)}catch(e){return e.name}})()`, "TypeError"},
		{"iterator is self iterable", `(function(){var it=[1].values();return it[Symbol.iterator]() === it})()`, "true"},
		{"helper is iterable", `(function(){var it=[1].values().map(function(v){return v});return it[Symbol.iterator]() === it})()`, "true"},
		{"set values", `new Set([1,2]).values().map(function(v){return v*10}).toArray().join()`, "10,20"},
		{"map keys", `new Map([['a',1]]).keys().toArray().join()`, "a"},
		{"string iterator", `'ab'[Symbol.iterator]().map(function(c){return c.toUpperCase()}).toArray().join('')`, "AB"},
		{"generator", `(function(){function* g(){yield 1;yield 2;}return g().map(function(v){return v+1}).toArray().join()})()`, "2,3"},
		{"Iterator.from array", `Iterator.from([1,2]).toArray().join()`, "1,2"},
		{"Iterator.from iterator", `Iterator.from([1,2].values()).toArray().join()`, "1,2"},
		{"Iterator.from non-iterable throws", `(function(){try{Iterator.from(1)}catch(e){return e.name}})()`, "TypeError"},
		{"Iterator.concat", `Iterator.concat([1,2],[3]).toArray().join()`, "1,2,3"},
		{"Iterator is not a constructor", `(function(){try{new Iterator()}catch(e){return e.name}})()`, "TypeError"},
		{"entries helper", `new Map([['k','v']]).entries().map(function(e){return e[0]+e[1]}).toArray().join()`, "kv"},
	})
}
