/*---
description: Object.freeze on an object with private fields keeps private fields writable.
---*/

class C {
  #x = 1;
  constructor() {
    this.pub = 10;
  }
  setX(v) {
    this.#x = v;
  }
  getX() {
    return this.#x;
  }
}

var c = new C();
Object.freeze(c);
assert.sameValue(Object.isFrozen(c), true);
c.setX(42);
assert.sameValue(c.getX(), 42);

// Also test freezing an already-sealed object with a private field.
var c2 = new C();
Object.seal(c2);
Object.freeze(c2);
assert.sameValue(Object.isFrozen(c2), true);
c2.setX(99);
assert.sameValue(c2.getX(), 99);
