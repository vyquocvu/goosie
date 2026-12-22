// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "RegExp legacy static properties keep their order and function identities through first access and replacement"
---*/

const other = $262.createRealm().global;
const ctor = other.RegExp;
const keys = ["length", "name", "prototype", "escape", "input", "$_", "lastMatch", "$&",
    "lastParen", "$+", "leftContext", "$`", "rightContext", "$'", "$1", "$2", "$3",
    "$4", "$5", "$6", "$7", "$8", "$9", Symbol.species];
const ownKeys = Reflect.ownKeys(ctor);
assert.sameValue(ownKeys.length, keys.length);
for (let i = 0; i < keys.length; i++) {
    assert.sameValue(ownKeys[i], keys[i]);
}

new ctor("(b)").exec("abc");
const readCapture = (re) => re.$1;
assert.sameValue(readCapture(ctor), "b");
const capture = Object.getOwnPropertyDescriptor(ctor, "$1");
assert.sameValue(capture.get, Object.getOwnPropertyDescriptor(ctor, "$1").get);
assert.sameValue(Object.getPrototypeOf(capture.get), other.Function.prototype);
assert.sameValue(capture.set, undefined);
assert.sameValue(capture.enumerable, false);
assert.sameValue(capture.configurable, true);
let receiverError;
try {
    capture.get.call(RegExp);
} catch (e) {
    receiverError = e;
}
assert.sameValue(receiverError instanceof other.TypeError, true);

const input = Object.getOwnPropertyDescriptor(ctor, "input");
assert.sameValue(input.get === Object.getOwnPropertyDescriptor(ctor, "$_").get, false);
ctor.input = "manual";
assert.sameValue(input.get.call(ctor), "manual");
assert.sameValue(input.set, Object.getOwnPropertyDescriptor(ctor, "input").set);

Object.defineProperty(ctor, "$1", { get() { return "replacement"; } });
assert.sameValue(readCapture(ctor), "replacement");
assert.sameValue(capture.get.call(ctor), "b");

assert.sameValue(Reflect.deleteProperty(ctor, "$9"), true);
assert.sameValue(Object.hasOwn(ctor, "$9"), false);
Object.defineProperty(ctor, "$&", { value: "overwritten" });
assert.sameValue(ctor["$&"], "overwritten");
