package js

func (r *Runtime) setupIteratorHelpers() {
	_, _ = r.vm.RunString(iteratorHelpersScript)
}

const iteratorHelpersScript = `
(function(){
  var samples = [[].values(), new Map().keys(), new Set().values(), ''[Symbol.iterator](), (function*(){})()];
  function chainOf(x){ var out=[]; for (var p=Object.getPrototypeOf(x); p && p!==Object.prototype; p=Object.getPrototypeOf(p)) out.push(p); return out; }
  var common = chainOf(samples[0]);
  for (var si=1; si<samples.length; si++){
    var ch = chainOf(samples[si]);
    common = common.filter(function(x){ return ch.indexOf(x) >= 0; });
  }
  var base = common.length ? common[common.length-1] : {};
  if (typeof base.map === 'function') return;
  function callable(fn, name){ if (typeof fn !== 'function') throw new TypeError(name + ': argument is not a function'); return fn; }
  function iterOf(x){ if (x === null || x === undefined) throw new TypeError('value is not iterable'); var m = x[Symbol.iterator]; if (typeof m !== 'function') throw new TypeError('value is not iterable'); return m.call(x); }
  function makeIterator(next){
    var it = { next: next };
    Object.setPrototypeOf(it, base);
    return it;
  }
  function toIntegerOrInfinity(v){ var n = Number(v); if (n !== n) return 0; if (n === Infinity || n === -Infinity) return n; return Math.trunc(n); }
  function closeIterator(it){ if (it && typeof it.return === 'function') { try { it.return(); } catch (e) {} } }
  var helpers = {
    map: function(fn){
      var f = callable(fn, 'Iterator.prototype.map');
      var it = iterOf(this), counter = 0;
      return makeIterator(function(){
        var res = it.next();
        if (res.done) return res;
        return { value: f(res.value, counter++), done: false };
      });
    },
    filter: function(fn){
      var f = callable(fn, 'Iterator.prototype.filter');
      var it = iterOf(this), counter = 0;
      return makeIterator(function(){
        for(;;){
          var res = it.next();
          if (res.done) return res;
          if (f(res.value, counter++)) return res;
        }
      });
    },
    take: function(limit){
      var n = toIntegerOrInfinity(limit);
      if (n < 0) throw new RangeError('Iterator.prototype.take: limit must be positive');
      var it = iterOf(this), remaining = n;
      return makeIterator(function(){
        if (remaining <= 0) { closeIterator(it); return { value: undefined, done: true }; }
        var res = it.next();
        if (res.done) return res;
        remaining--;
        return res;
      });
    },
    drop: function(limit){
      var n = toIntegerOrInfinity(limit);
      if (n < 0) throw new RangeError('Iterator.prototype.drop: limit must be positive');
      var it = iterOf(this), dropped = false;
      return makeIterator(function(){
        if (!dropped) {
          dropped = true;
          for (var i = 0; i < n; i++) { if (it.next().done) return { value: undefined, done: true }; }
        }
        return it.next();
      });
    },
    flatMap: function(fn){
      var f = callable(fn, 'Iterator.prototype.flatMap');
      var outer = iterOf(this), inner = null, counter = 0;
      return makeIterator(function(){
        for(;;){
          if (inner) {
            var ir = inner.next();
            if (!ir.done) return ir;
            inner = null;
          }
          var res = outer.next();
          if (res.done) return res;
          inner = iterOf(f(res.value, counter++));
        }
      });
    },
    toArray: function(){
      var out = [], it = iterOf(this);
      for(;;){ var res = it.next(); if (res.done) return out; out.push(res.value); }
    },
    forEach: function(fn){
      var f = callable(fn, 'Iterator.prototype.forEach');
      var it = iterOf(this), counter = 0;
      for(;;){ var res = it.next(); if (res.done) return undefined; f(res.value, counter++); }
    },
    some: function(fn){
      var f = callable(fn, 'Iterator.prototype.some');
      var it = iterOf(this), counter = 0;
      for(;;){ var res = it.next(); if (res.done) return false; if (f(res.value, counter++)) { closeIterator(it); return true; } }
    },
    every: function(fn){
      var f = callable(fn, 'Iterator.prototype.every');
      var it = iterOf(this), counter = 0;
      for(;;){ var res = it.next(); if (res.done) return true; if (!f(res.value, counter++)) { closeIterator(it); return false; } }
    },
    find: function(fn){
      var f = callable(fn, 'Iterator.prototype.find');
      var it = iterOf(this), counter = 0;
      for(;;){ var res = it.next(); if (res.done) return undefined; if (f(res.value, counter++)) { closeIterator(it); return res.value; } }
    },
    reduce: function(fn){
      var f = callable(fn, 'Iterator.prototype.reduce');
      var it = iterOf(this), acc, counter = 0;
      if (arguments.length >= 2) { acc = arguments[1]; } else {
        var first = it.next();
        if (first.done) throw new TypeError('Iterator.prototype.reduce: empty iterator with no initial value');
        acc = first.value; counter = 1;
      }
      for(;;){ var res = it.next(); if (res.done) return acc; acc = f(acc, res.value, counter++); }
    }
  };
  for (var name in helpers) {
    Object.defineProperty(base, name, { configurable: true, writable: true, value: helpers[name] });
  }
  Object.defineProperty(base, Symbol.iterator, { configurable: true, writable: true, value: function(){ return this; } });
  var Iterator = function Iterator(){ throw new TypeError('Iterator is not a constructor'); };
  Iterator.from = function(x){
    if (x === null || x === undefined) throw new TypeError('Iterator.from: value is not iterable');
    var it = iterOf(x);
    if (Object.getPrototypeOf(it) && typeof it.map === 'function') return it;
    var wrapped = makeIterator(function(){ return it.next(); });
    return wrapped;
  };
  Iterator.concat = function(){
    var sources = [], args = arguments;
    for (var i = 0; i < args.length; i++) sources.push(args[i]);
    var index = 0, inner = null;
    return makeIterator(function(){
      for(;;){
        if (inner) {
          var ir = inner.next();
          if (!ir.done) return ir;
          inner = null; index++;
        }
        if (index >= sources.length) return { value: undefined, done: true };
        inner = iterOf(sources[index]);
      }
    });
  };
  if (Object.getPrototypeOf(base) === Object.prototype) {
    Object.defineProperty(base, 'constructor', { configurable: true, writable: true, value: Iterator });
    Iterator.prototype = base;
  }
  globalThis.Iterator = Iterator;
})()
`
