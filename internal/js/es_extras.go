package js

func (r *Runtime) setupExtras() {
	_, _ = r.vm.RunString(`
(function(){
  if (typeof Object.groupBy !== 'function') {
    Object.defineProperty(Object, 'groupBy', { configurable: true, writable: true, value: function groupBy(items, callback) {
      if (items === null || items === undefined) { throw new TypeError("Object.groupBy: items is null or undefined"); }
      if (typeof callback !== 'function') { throw new TypeError("Object.groupBy: callback is not a function"); }
      var out = {};
      var i = 0;
      for (var v of items) {
        var k = callback(v, i++);
        var key = typeof k === 'symbol' ? k : String(k);
        if (Object.prototype.hasOwnProperty.call(out, key)) { out[key].push(v); }
        else { Object.defineProperty(out, key, { configurable: true, enumerable: true, writable: true, value: [v] }); }
      }
      return out;
    } });
  }
  if (typeof Map.groupBy !== 'function') {
    Object.defineProperty(Map, 'groupBy', { configurable: true, writable: true, value: function groupBy(items, callback) {
      if (items === null || items === undefined) { throw new TypeError("Map.groupBy: items is null or undefined"); }
      if (typeof callback !== 'function') { throw new TypeError("Map.groupBy: callback is not a function"); }
      var out = new Map();
      var i = 0;
      for (var v of items) {
        var k = callback(v, i++);
        var key = k === 0 ? 0 : k;
        if (out.has(key)) { out.get(key).push(v); }
        else { out.set(key, [v]); }
      }
      return out;
    } });
  }
  if (typeof Array.fromAsync !== 'function') {
    Object.defineProperty(Array, 'fromAsync', { configurable: true, writable: true, value: function fromAsync(items, mapFn, thisArg) {
      var self = this;
      return (async function(){
        if (items === null || items === undefined) { throw new TypeError("Array.fromAsync: items is null or undefined"); }
        if (mapFn !== undefined && typeof mapFn !== 'function') { throw new TypeError("Array.fromAsync: mapFn is not a function"); }
        var out = [];
        var i = 0;
        if (items[Symbol.asyncIterator] !== undefined) {
          for await (var v of items) {
            if (mapFn !== undefined) { v = await mapFn.call(thisArg, v, i); }
            out[i] = v; i++;
          }
        } else {
          for (var v2 of items) {
            var w = v2;
            if (mapFn !== undefined) { w = await mapFn.call(thisArg, v2, i); }
            out[i] = w; i++;
          }
        }
        return out;
      }).call(self);
    } });
  }
  if (typeof String.prototype.isWellFormed !== 'function') {
    Object.defineProperty(String.prototype, 'isWellFormed', { configurable: true, writable: true, value: function isWellFormed() {
      var s = String(this);
      for (var i = 0; i < s.length; i++) {
        var c = s.charCodeAt(i);
        if (c >= 0xD800 && c <= 0xDBFF) {
          var n = s.charCodeAt(i + 1);
          if (!(n >= 0xDC00 && n <= 0xDFFF)) { return false; }
          i++;
        } else if (c >= 0xDC00 && c <= 0xDFFF) { return false; }
      }
      return true;
    } });
  }
  if (typeof String.prototype.toWellFormed !== 'function') {
    Object.defineProperty(String.prototype, 'toWellFormed', { configurable: true, writable: true, value: function toWellFormed() {
      var s = String(this);
      var out = '';
      for (var i = 0; i < s.length; i++) {
        var c = s.charCodeAt(i);
        if (c >= 0xD800 && c <= 0xDBFF) {
          var n = s.charCodeAt(i + 1);
          if (n >= 0xDC00 && n <= 0xDFFF) { out += s[i] + s[i + 1]; i++; }
          else { out += '\uFFFD'; }
        } else if (c >= 0xDC00 && c <= 0xDFFF) { out += '\uFFFD'; }
        else { out += s[i]; }
      }
      return out;
    } });
  }
})()
`)
}
