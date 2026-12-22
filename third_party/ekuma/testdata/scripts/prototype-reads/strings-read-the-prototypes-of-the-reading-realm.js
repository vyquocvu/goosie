// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Strings read String.prototype and Object.prototype of the realm whose code reads them, whichever realm made them"
---*/

const other = $262.createRealm();
String.prototype.realmName = "main";
String.prototype.toRealmName = function () { return "main"; };
Object.prototype[40] = "main";
other.evalScript('String.prototype.realmName = "other";');
other.evalScript('String.prototype.toRealmName = function () { return "other"; };');
other.evalScript('Object.prototype[40] = "other";');

const readHere = (s) => s.realmName;
const callHere = (s) => s.toRealmName();
const chainHere = (o) => o.s.realmName;
const missHere = (s) => s.realmOnly;
const pastEndHere = (s) => s[40];
const firstHere = (s) => s[0];
const readThere = other.evalScript("(s) => s.realmName");
const callThere = other.evalScript("(s) => s.toRealmName()");
const chainThere = other.evalScript("(o) => o.s.realmName");
const missThere = other.evalScript("(s) => s.realmOnly");
const pastEndThere = other.evalScript("(s) => s[40]");
const firstThere = other.evalScript("(s) => s[0]");

// The empty string, one-character strings, common keys and typeof results are shared by all VMs.
// The others belong to the realm that made them, short or long, so the same sites see strings of
// both realms and of none.
const strings = [
	"", "a", "0", "length", "constructor", typeof 1,
	"ab", "a longer string",
	other.evalScript('"o" + "k"'), other.evalScript('"a longer " + "other string"'),
];
for (let i = 0; i < 3; i++) {
	for (const s of strings) {
		const first = s === "" ? undefined : s.substring(0, 1);
		assert.sameValue(readHere(s), "main", "[" + s + "]");
		assert.sameValue(callHere(s), "main", "[" + s + "]");
		assert.sameValue(chainHere({ s }), "main", "[" + s + "]");
		assert.sameValue(missHere(s), undefined, "[" + s + "]");
		assert.sameValue(pastEndHere(s), "main", "[" + s + "]");
		assert.sameValue(firstHere(s), first, "[" + s + "]");
		assert.sameValue(readThere(s), "other", "[" + s + "]");
		assert.sameValue(callThere(s), "other", "[" + s + "]");
		assert.sameValue(chainThere({ s }), "other", "[" + s + "]");
		assert.sameValue(missThere(s), undefined, "[" + s + "]");
		assert.sameValue(pastEndThere(s), "other", "[" + s + "]");
		assert.sameValue(firstThere(s), first, "[" + s + "]");
	}
}

// A miss is remembered for each realm on its own.
other.global.Object.prototype.realmOnly = "other";
for (const s of strings) {
	assert.sameValue(missHere(s), undefined, "[" + s + "]");
	assert.sameValue(missThere(s), "other", "[" + s + "]");
}

delete String.prototype.realmName;
delete String.prototype.toRealmName;
delete Object.prototype[40];
