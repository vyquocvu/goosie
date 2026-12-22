// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Static private methods and auto-accessor accessors install on original F before class decorators; static fields and backing storage install on newF"
---*/

let origF, newF, hasDuringDec, hasAccDuringDec, accessGet, accessHas, accHas;
function classDec(v) {
	origF = v;
	hasDuringDec = accessHas(v);
	hasAccDuringDec = accHas(v);
	newF = class Sub extends v {};
	return newF;
}
function pmDec(v, ctx) {
	accessHas = ctx.access.has;
}
function accDec(v, ctx) {
	accessGet = ctx.access.get;
	accHas = ctx.access.has;
}
let rOrig, rNew, rBlockNew, rBlockOrig, rPub, rField;
@classDec
class C {
	@pmDec static #pm() { return "OK"; }
	@accDec static accessor #a = 42;
	static #f = 99;
	static accessor pub = 7;
	static {
		// #a's private getter is on origF while its backing storage is on newF.
		try { rOrig = origF.#a; } catch (e) { rOrig = e.name; }
		try { rNew = newF.#a; } catch (e) { rNew = e.name; }
		try { rBlockNew = this.#pm(); } catch (e) { rBlockNew = e.name; }
		rBlockOrig = origF.#pm();
		rField = this.#f;
		rPub = this.pub;
	}
}
assert.sameValue(hasDuringDec, true);
assert.sameValue(hasAccDuringDec, true);
assert.sameValue(accessHas(origF), true);
assert.sameValue(accessHas(C), false);
assert.sameValue(accHas(origF), true);
assert.sameValue(accHas(C), false);
assert.sameValue(rOrig, "TypeError");
assert.sameValue(rNew, "TypeError");
assert.sameValue(rBlockNew, "TypeError");
assert.sameValue(rBlockOrig, "OK");
assert.sameValue(rField, 99);
assert.sameValue(rPub, 7);
let rAccessGet = "";
try { accessGet(C); } catch (e) { rAccessGet = e.name; }
assert.sameValue(rAccessGet, "TypeError");
