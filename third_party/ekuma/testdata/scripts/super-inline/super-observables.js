/*---
description: In-loop super() and default derived constructor forwarding preserve stack frames, new.target.prototype getters, TDZ, return override, and Array iterator.
---*/

// 1. Base constructor returning object vs primitive, explicit and default derived ctors.
class BasePrim {
  constructor(x) {
    this.x = x;
    return 42;
  }
}
class SubExplicit extends BasePrim {
  constructor(x) {
    super(x);
  }
}
class SubDefault extends BasePrim {}
class Sub3 extends SubDefault {
  constructor(x) {
    super(x);
  }
}
var a = new SubExplicit(1);
assert.sameValue(a instanceof SubExplicit, true);
assert.sameValue(a.x, 1);
var b = new SubDefault(2);
assert.sameValue(b instanceof SubDefault, true);
assert.sameValue(b.x, 2);
var c = new Sub3(3);
assert.sameValue(c instanceof Sub3, true);
assert.sameValue(c.x, 3);

var customObj = { tag: "custom" };
class BaseObj {
  constructor() {
    return customObj;
  }
}
class SubObjDefault extends BaseObj {}
assert.sameValue(new SubObjDefault(), customObj);

// 2. new.target.prototype getter and Proxy get trap.
var log = [];
var protoObj = { fromGetter: true };
var NewTarget = function () {}.bind();
Object.defineProperty(NewTarget, "prototype", {
  get: function () {
    log.push("proto-get");
    return protoObj;
  },
});
var inst = Reflect.construct(SubDefault, [9], NewTarget);
assert.sameValue(log.join(","), "proto-get");
assert.sameValue(Object.getPrototypeOf(inst), protoObj);
assert.sameValue(inst.x, 9);

// 3. Throwing new.target.prototype getter propagates cleanly.
var BadTarget = function () {}.bind();
Object.defineProperty(BadTarget, "prototype", {
  get: function () {
    throw new RangeError("bad proto");
  },
});
var threw = false;
try {
  Reflect.construct(SubExplicit, [1], BadTarget);
} catch (e) {
  threw = e instanceof RangeError;
}
assert.sameValue(threw, true);

// 4. TDZ of this before super() and double super().
class BadTDZ extends BasePrim {
  constructor() {
    this.x = 1;
    super(1);
  }
}
threw = false;
try {
  new BadTDZ();
} catch (e) {
  threw = e instanceof ReferenceError;
}
assert.sameValue(threw, true);

class DoubleSuper extends BasePrim {
  constructor() {
    super(1);
    super(2);
  }
}
threw = false;
try {
  new DoubleSuper();
} catch (e) {
  threw = e instanceof ReferenceError;
}
assert.sameValue(threw, true);

// 5. Stack trace includes base and derived frames when base throws.
class ThrowingBase {
  constructor() {
    throw new Error("boom");
  }
}
class ThrowingDerived extends ThrowingBase {
  constructor() {
    super();
  }
}
var stack = "";
try {
  new ThrowingDerived();
} catch (e) {
  stack = String(e.stack);
}
assert.sameValue(stack.indexOf("ThrowingBase") >= 0, true);
assert.sameValue(stack.indexOf("ThrowingDerived") >= 0, true);

// 6. Modified Array.prototype[Symbol.iterator] is NOT invoked by default derived constructor.
var iterCalled = 0;
var origIter = Array.prototype[Symbol.iterator];
try {
  Array.prototype[Symbol.iterator] = function () {
    iterCalled++;
    return origIter.call(this);
  };
  var d = new SubDefault(7);
  assert.sameValue(iterCalled, 0);
  assert.sameValue(d.x, 7);
} finally {
  Array.prototype[Symbol.iterator] = origIter;
}

// 7. Non-constructor super throws TypeError.
class NullProto extends BasePrim {}
Object.setPrototypeOf(NullProto, null);
threw = false;
try {
  new NullProto();
} catch (e) {
  threw = e instanceof TypeError;
}
assert.sameValue(threw, true);
