/*---
description: Inline OpNew for base and derived class constructors preserves semantics.
---*/

function expectThrows(ctor, fn) {
  var caught = null;
  try {
    fn();
  } catch (e) {
    caught = e;
  }
  assert.sameValue(caught instanceof ctor, true);
}

class Base {
  constructor(x) {
    this.x = x;
    this.y = 1;
  }
}

// Calling a class constructor without new must still throw TypeError.
expectThrows(TypeError, function () { Base(1); });

var b = new Base(42);
assert.sameValue(b.x, 42);
assert.sameValue(b.y, 1);

// Base class with instance fields and private methods must initialize them.
class WithFields {
  #secret = 7;
  a = 1;
  b = 2;
  constructor(x) {
    this.x = x;
  }
  getSecret() { return this.#secret; }
}
var wf = new WithFields(9);
assert.sameValue(wf.a, 1);
assert.sameValue(wf.b, 2);
assert.sameValue(wf.x, 9);
assert.sameValue(wf.getSecret(), 7);

// Wrapper function calling new WithFields(x) (exercises SimpleNewWrapper).
function makeWithFields(x) {
  return new WithFields(x);
}
for (var k = 0; k < 5; k++) {
  var wf2 = makeWithFields(k);
  assert.sameValue(wf2.a, 1);
  assert.sameValue(wf2.b, 2);
  assert.sameValue(wf2.x, k);
  assert.sameValue(wf2.getSecret(), 7);
}

// Derived class: super(), new.target, TDZ, and return value rules.
class Derived extends Base {
  constructor(x, mode) {
    if (mode === "tdz") {
      return;
    }
    if (mode === "badret") {
      super(x);
      return 123;
    }
    if (mode === "objret") {
      return { custom: x, nt: new.target === Derived };
    }
    super(x);
    this.nt = new.target === Derived;
  }
}
var d = new Derived(10, "ok");
assert.sameValue(d.x, 10);
assert.sameValue(d.y, 1);
assert.sameValue(d.nt, true);

var d2 = new Derived(20, "objret");
assert.sameValue(d2.custom, 20);
assert.sameValue(d2.nt, true);

expectThrows(ReferenceError, function () { new Derived(1, "tdz"); });
expectThrows(TypeError, function () { new Derived(1, "badret"); });

// Derived inline frames allow deep recursion (> 500 frames) before RangeError.
var depth = 0;
class Deep extends Base {
  constructor() {
    depth++;
    new Deep();
    super(0);
  }
}
expectThrows(RangeError, function () { new Deep(); });
assert.sameValue(depth > 500, true);
