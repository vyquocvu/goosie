// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "RegExp backtracking stack overflow throws RangeError in the callee's realm and preserves native stack frames across quiet shortcuts"
includes: [realm-assertions.js]
---*/

const other = $262.createRealm();
const check = realmAssertions({ caller: $262, other });

// 200 nested capturing groups push ~400 backtrack frames per character, so a 6,000-byte
// subject overflows the 2M-frame limit while staying well within the 64 KiB quiet-kernel bound.
const pat = "^(?:" + "(".repeat(200) + "(?:a|b)" + ")".repeat(200) + ")*$";
const quietSubj = "a".repeat(6000) + "c";
const slowSubj = "a".repeat(70000) + "c";

const localRe = new RegExp(pat);
const otherRe = other.evalScript(`new RegExp(${JSON.stringify(pat)})`);
const otherExec = other.global.RegExp.prototype.exec;
const otherTest = other.global.RegExp.prototype.test;
const otherReplace = other.global.String.prototype.replace;
const otherSplit = other.global.RegExp.prototype[Symbol.split];

// 1. Cross-realm RangeError prototype checks.
check.throws(() => otherExec.call(localRe, quietSubj), "other", "RangeError", "other.RegExp.prototype.exec on quiet subject");
check.throws(() => otherExec.call(otherRe, quietSubj), "other", "RangeError", "otherRe.exec on quiet subject");
// RegExp.prototype.test delegates to Get(this, "exec"), so localRe.exec runs in caller's realm.
check.throws(() => otherTest.call(localRe, quietSubj), "caller", "RangeError", "other.RegExp.prototype.test on localRe delegates to caller exec");
check.throws(() => otherTest.call(otherRe, quietSubj), "other", "RangeError", "otherRe.test on quiet subject");
check.throws(() => quietSubj.replace(otherRe, "y"), "other", "RangeError", "String.prototype.replace with otherRe on quiet subject");
check.throws(() => otherReplace.call(quietSubj, otherRe, "y"), "other", "RangeError", "other.String.prototype.replace with otherRe");
check.throws(() => otherSplit.call(otherRe, quietSubj), "other", "RangeError", "other.RegExp.prototype[Symbol.split]");
check.throws(() => quietSubj.split(otherRe), "other", "RangeError", "String.prototype.split with otherRe on quiet subject");

// 2. Native stack frame parity between quiet shortcut path and slow path.
function topFrame(fn) {
	try {
		fn();
	} catch (e) {
		assert.sameValue(e instanceof RangeError, true);
		return e.stack.split("\n")[1];
	}
	throw new Test262Error("expected RangeError");
}

const execQuietFrame = topFrame(() => localRe.exec(quietSubj));
const execSlowFrame = topFrame(() => localRe.exec(slowSubj));
assert.sameValue(execQuietFrame, execSlowFrame);
assert.sameValue(execQuietFrame.includes("exec"), true);

const testQuietFrame = topFrame(() => localRe.test(quietSubj));
const testSlowFrame = topFrame(() => localRe.test(slowSubj));
assert.sameValue(testQuietFrame, testSlowFrame);

const replaceQuietFrame = topFrame(() => quietSubj.replace(localRe, "y"));
const replaceSlowFrame = topFrame(() => slowSubj.replace(localRe, "y"));
assert.sameValue(replaceQuietFrame, replaceSlowFrame);

const splitQuietFrame = topFrame(() => quietSubj.split(localRe));
const splitSlowFrame = topFrame(() => slowSubj.split(localRe));
assert.sameValue(splitQuietFrame, splitSlowFrame);
