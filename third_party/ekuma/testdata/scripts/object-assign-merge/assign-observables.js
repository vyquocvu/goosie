/*---
description: Object.assign and object spread fast merge preserve prototype setters, read-only properties, getters, and proxies.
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

// Basic merge and overwrite order.
var a = { x: 1, y: 2, z: 3 };
var b = { w: 4, y: 5 };
var r1 = Object.assign({}, a, b);
assert.sameValue(Object.keys(r1).join(","), "x,y,z,w");
assert.sameValue(r1.x, 1);
assert.sameValue(r1.y, 5);
assert.sameValue(r1.z, 3);
assert.sameValue(r1.w, 4);

var r2 = { k: 0, ...a, ...b };
assert.sameValue(Object.keys(r2).join(","), "k,x,y,z,w");
assert.sameValue(r2.k, 0);
assert.sameValue(r2.y, 5);
assert.sameValue(r2.w, 4);

// Null-prototype target (e.g. Object.create(null) / import.meta) must not dereference nil proto.
var nullProtoTarget = Object.create(null);
nullProtoTarget.k = 0;
Object.assign(nullProtoTarget, a, b);
assert.sameValue(nullProtoTarget.k, 0);
assert.sameValue(nullProtoTarget.y, 5);
assert.sameValue(nullProtoTarget.w, 4);

// Self-assign is a no-op.
var self = { a: 1, b: 2 };
assert.sameValue(Object.assign(self, self), self);
assert.sameValue(self.a, 1);
assert.sameValue(self.b, 2);

// Inherited setter on target prototype must run in Object.assign, NOT in spread.
var setterLog = [];
var proto = {};
Object.defineProperty(proto, "w", {
  set: function (v) { setterLog.push(v); },
  configurable: true,
});
var targetWithProto = Object.create(proto);
targetWithProto.k = 0;
Object.assign(targetWithProto, a, b);
assert.sameValue(setterLog.join(","), "4");
assert.sameValue(Object.prototype.hasOwnProperty.call(targetWithProto, "w"), false);

// Inherited read-only property on target prototype must throw TypeError in Object.assign.
var roProto = {};
Object.defineProperty(roProto, "w", { value: 99, writable: false });
var targetWithRO = Object.create(roProto);
targetWithRO.k = 0;
expectThrows(TypeError, function () { Object.assign(targetWithRO, a, b); });
assert.sameValue(targetWithRO.x, 1);

// Own non-writable property on target must throw TypeError in Object.assign.
var ownRO = { k: 0 };
Object.defineProperty(ownRO, "y", { value: 10, writable: false });
expectThrows(TypeError, function () { Object.assign(ownRO, b); });
assert.sameValue(ownRO.w, 4);
assert.sameValue(ownRO.y, 10);

// Own setter on target that mutates source must be observed.
var mutSrc = { p: 1, q: 2 };
var mutTarget = {
  k: 0,
  set p(v) {
    mutSrc.q = 99;
    this._p = v;
  },
};
Object.assign(mutTarget, mutSrc);
assert.sameValue(mutTarget._p, 1);
assert.sameValue(mutTarget.q, 99);

// Object spread must redefine an own accessor on the literal instead of invoking it.
var spreadSetterCalled = false;
var sp = {
  set y(v) { spreadSetterCalled = true; },
  ...b,
};
assert.sameValue(spreadSetterCalled, false);
assert.sameValue(sp.y, 5);
assert.sameValue(Object.getOwnPropertyDescriptor(sp, "y").value, 5);

// Proxy target must observe set traps.
var proxySets = [];
var pt = new Proxy({ k: 0 }, {
  set: function (t, k, v) {
    proxySets.push(k + "=" + v);
    t[k] = v;
    return true;
  },
});
Object.assign(pt, b);
assert.sameValue(proxySets.join(","), "w=4,y=5");
