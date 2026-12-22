/*---
description: Cached CreateDynamicFunction preserves observable order, kinds, and identity.
---*/

var log = [];
function P(name, val) {
  return {
    toString: function () {
      log.push(name);
      return val;
    },
  };
}
var NewTarget = function () {}.bind();
Object.defineProperty(NewTarget, "prototype", {
  get: function () {
    log.push("proto");
    return Function.prototype;
  },
});

// First call (cache miss) and second call (cache hit) have identical observable order.
var f1 = Reflect.construct(Function, [P("p1", "a"), P("p2", "b"), P("body", "return a + b")], NewTarget);
var f2 = Reflect.construct(Function, [P("p1", "a"), P("p2", "b"), P("body", "return a + b")], NewTarget);
assert.sameValue(log.join(","), "p1,p2,body,proto,p1,p2,body,proto");
assert.sameValue(f1 !== f2, true);
assert.sameValue(f1.prototype !== f2.prototype, true);
assert.sameValue(f1(2, 3), 5);
assert.sameValue(f2(4, 5), 9);

// Syntax error throws before reading newTarget.prototype and is not cached as a success.
log = [];
var threw = false;
try {
  Reflect.construct(Function, [P("p", "a"), P("body", "return +++")], NewTarget);
} catch (e) {
  threw = e instanceof SyntaxError;
}
assert.sameValue(threw, true);
assert.sameValue(log.join(","), "p,body");

// Same params and body across function kinds do not collide in the cache.
var AsyncFunction = Object.getPrototypeOf(async function () {}).constructor;
var GeneratorFunction = Object.getPrototypeOf(function* () {}).constructor;
var AsyncGeneratorFunction = Object.getPrototypeOf(async function* () {}).constructor;

var fn = new Function("x", "return x");
var afn = new AsyncFunction("x", "return x");
var gfn = new GeneratorFunction("x", "return x");
var agfn = new AsyncGeneratorFunction("x", "return x");

assert.sameValue(fn(1), 1);
assert.sameValue(afn(1) instanceof Promise, true);
assert.sameValue(gfn(1).next().value, 1);
assert.sameValue(typeof agfn(1).next, "function");
