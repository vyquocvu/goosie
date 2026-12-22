// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "on-demand built-in globals and lazy core prototypes preserve spec ordering and mutation semantics"
---*/

function check(actual, expected, msg) {
    if (!Object.is(actual, expected)) {
        throw new Test262Error(msg + ": actual=" + String(actual) + ", expected=" + String(expected));
    }
}

// 1. Canonical OwnKeys order with user properties, out-of-order access, delete, and re-add.
{
    const g = $262.createRealm().global;
    g.userFirst = 1;
    // Materialize Date and Math out of canonical order.
    check(typeof g.Date, "function", "typeof Date");
    check(typeof g.Math, "object", "typeof Math");
    // Delete an unmaterialized built-in and re-add it as a user property.
    check(delete g.Map, true, "delete Map");
    check(Object.hasOwn(g, "Map"), false, "hasOwn Map after delete");
    g.Map = "custom";
    g.userLast = 2;

    const names = Object.getOwnPropertyNames(g);
    const iObject = names.indexOf("Object");
    const iMath = names.indexOf("Math");
    const iDate = names.indexOf("Date");
    const iUserFirst = names.indexOf("userFirst");
    const iMap = names.indexOf("Map");
    const iUserLast = names.indexOf("userLast");
    check(iObject >= 0, true, "Object present");
    check(iObject < iMath, true, "Object before Math");
    check(iMath < iDate, true, "Math before Date");
    check(iDate < iUserFirst, true, "Date before userFirst");
    check(iUserFirst < iMap, true, "userFirst before re-added Map");
    check(iMap < iUserLast, true, "re-added Map before userLast");
    check(g.Map, "custom", "custom Map value");
}

// 2. Non-configurable constant globals (undefined, NaN, Infinity) and strict assignment.
{
    const g = $262.createRealm().global;
    check(Reflect.deleteProperty(g, "undefined"), false, "delete undefined");
    check(Reflect.deleteProperty(g, "NaN"), false, "delete NaN");
    check(Reflect.deleteProperty(g, "Infinity"), false, "delete Infinity");
    check(g.eval("delete undefined"), false, "unqualified delete undefined");
    check(g.eval("delete NaN"), false, "unqualified delete NaN");
    check(g.eval("delete Infinity"), false, "unqualified delete Infinity");
    check(Object.hasOwn(g, "undefined"), true, "hasOwn undefined");
    check(Object.hasOwn(g, "NaN"), true, "hasOwn NaN");
    check(Object.hasOwn(g, "Infinity"), true, "hasOwn Infinity");
    // Uninterned pending built-in global name via Object.hasOwn / hasOwnProperty / in.
    const uninterned = "Finalization" + "Registry";
    check(Object.hasOwn(g, uninterned), true, "hasOwn uninterned pending global");
    check(Object.prototype.hasOwnProperty.call(g, uninterned), true, "hasOwnProperty uninterned pending global");
    check(uninterned in g, true, "in uninterned pending global");
    check(g.eval('"use strict"; try { NaN = 1; false; } catch (e) { e instanceof TypeError; }'), true, "strict NaN assignment");
    check(g.eval('NaN = 1; Number.isNaN(NaN)'), true, "sloppy NaN assignment");
}

// 3. preventExtensions on a fresh global keeps all pending built-ins readable and blocks new ones.
{
    const g = $262.createRealm().global;
    Object.preventExtensions(g);
    check(Object.isExtensible(g), false, "isExtensible false");
    check(typeof g.Date, "function", "Date readable");
    check(typeof g.RegExp, "function", "RegExp readable");
    check(typeof g.Promise, "function", "Promise readable");
    check(Reflect.defineProperty(g, "freshProp", { value: 1 }), false, "freshProp blocked");
}

// 4. Core prototype mutations before materialization (SetPrototypeOf, DefineProperty).
{
    const g = $262.createRealm().global;
    const customProto = { inherited: 77 };
    const arrProto = g.eval("Object.getPrototypeOf([])");
    check(g.eval("Array.isArray(Object.getPrototypeOf([]))"), true, "Array.prototype isArray");
    Object.setPrototypeOf(arrProto, customProto);
    check(g.eval("[].inherited"), 77, "inherited from customProto");
    check(g.eval("[1, 2].map(x => x * 2).join(',')"), "2,4", "Array.prototype methods work");
    check(Object.getPrototypeOf(arrProto), customProto, "customProto preserved");
}

// 5. Cross-family shared intrinsics regardless of access order.
{
    const g1 = $262.createRealm().global;
    check(g1.Number.parseInt === g1.parseInt, true, "Number.parseInt first");
    check(g1.Number.parseFloat === g1.parseFloat, true, "Number.parseFloat first");

    const g2 = $262.createRealm().global;
    check(g2.parseInt === g2.Number.parseInt, true, "parseInt first");
    check(g2.parseFloat === g2.Number.parseFloat, true, "parseFloat first");

    const g3 = $262.createRealm().global;
    check(typeof g3.Array.fromAsync, "function", "Array.fromAsync");
    check(typeof g3.Object.groupBy, "function", "Object.groupBy");
    check(typeof g3.Date.prototype.toTemporalInstant, "function", "Date.prototype.toTemporalInstant");
}

// 6. Sloppy function materialization before %Function% is otherwise touched.
{
    const g = $262.createRealm().global;
    const d = g.eval("function f() {} Object.getOwnPropertyDescriptor(f, 'caller')");
    check(typeof d.get, "function", "caller get");
    check(d.set, undefined, "caller set");
    check(d.configurable, false, "caller configurable");
}

// 7. Undefined callees never match uninitialized nil intrinsics in fast/quiet paths.
{
    const g = $262.createRealm().global;
    check(g.eval(`
        function callMissing(o) { return o.missing(); }
        function callUndefCall(o, fn) { return o.call(fn); }
        let ok1 = false, ok2 = false, ok3 = false;
        try { callMissing({ missing: undefined }); } catch (e) { ok1 = e instanceof TypeError; }
        try { callUndefCall({ call: undefined }, () => 1); } catch (e) { ok2 = e instanceof TypeError; }
        try { Function.prototype.apply.call(undefined, "a", ["b"]); } catch (e) { ok3 = e instanceof TypeError; }
        ok1 && ok2 && ok3;
    `), true, "undefined callees throw TypeError before lazy intrinsics init");
}

// 8. GlobalCache invalidates when lazy built-in materialization reallocates global slots.
{
    const g = $262.createRealm().global;
    check(g.eval(`
        for (var i = 0; i < 62; i++) globalThis["u" + i] = i;
        var target = 1;
        function readTarget() { return target; }
        if (readTarget() !== 1) throw new Error("initial");
        // Trigger lazy built-ins that push global slots past initial capacity (64).
        void ArrayBuffer;
        target = 2;
        readTarget();
    `), 2, "GlobalCache sees updated value after lazy built-in grows global slots");
}
