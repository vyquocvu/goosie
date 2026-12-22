// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "read sites shared by numbers and objects read Number.prototype for the numbers"
flags: [noRepeat]
noRepeatReason: "it changes Number.prototype for good"
---*/

var first = {tag: "first"};
var second = {other: 0, tag: "second"};

function readTag(v) { return v.tag; }
function readTagLength(v) { return v.tag.length; }
function readBoxedTag(o) { return o.box.tag; }
function callDescribe(v) { return v.describe(); }

function readAll(expected) {
	for (var i = 0; i < 3; i++) {
		assert.sameValue(readTag(first), "first");
		assert.sameValue(readTag(second), "second");
		assert.sameValue(readTag(1), expected);
		assert.sameValue(readTagLength(first), 5);
		assert.sameValue(readTagLength(2), expected.length);
		assert.sameValue(readBoxedTag({box: first}), "first");
		assert.sameValue(readBoxedTag({box: 3}), expected);
		assert.sameValue(callDescribe(first), "object");
		assert.sameValue(callDescribe(4), "number");
	}
}

first.describe = second.describe = function () { return "object"; };
Number.prototype.describe = function () { "use strict"; return typeof this; };

Number.prototype.tag = "number";
readAll("number");

Object.defineProperty(Number.prototype, "tag", {
	get: function () { "use strict"; return typeof this + "!"; },
	configurable: true,
});
readAll("number!");
