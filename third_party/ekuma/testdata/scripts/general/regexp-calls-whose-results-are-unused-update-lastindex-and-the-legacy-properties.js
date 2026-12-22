// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Calls of exec, replace, match, and split whose results are unused leave lastIndex and the legacy RegExp properties as the calls whose results are stored do"
---*/

function assertArray(actual, expected) {
	assert.sameValue(actual.length, expected.length);
	for (let i = 0; i < expected.length; i++) {
		assert.sameValue(actual[i], expected[i]);
	}
}

function runExec(discard) {
	var re = /(a+)(b+)/g;
	var s = "xxaabbb yyab zz";
	var indices = [];
	var statics = [];
	for (var i = 0; i < 3; i++) {
		if (discard) {
			re.exec(s);
		} else {
			var _ = re.exec(s);
		}
		indices.push(re.lastIndex);
		statics.push([RegExp.$1, RegExp.$2, RegExp.lastMatch, RegExp.leftContext, RegExp.rightContext].join(":"));
	}
	return indices.concat(statics);
}

function runReplace(discard) {
	var re1 = /(foo)/g;
	var re2 = /BAR/gi;
	re1.lastIndex = 5;
	if (discard) {
		"xx foo yy foo".replace(re1, "[$1-$$-$&-$\x60-$']");
		"abc bar def BAR".replace(re2, "X");
		"hello world".replace("world", "js");
	} else {
		var a = "xx foo yy foo".replace(re1, "[$1-$$-$&-$\x60-$']");
		var b = "abc bar def BAR".replace(re2, "X");
		var c = "hello world".replace("world", "js");
	}
	return [re1.lastIndex, re2.lastIndex, RegExp.lastMatch, RegExp.leftContext, RegExp.rightContext];
}

function runMatchSplit(discard) {
	var reG = /([0-9]+)/g;
	reG.lastIndex = 3;
	var reS = /(,)/;
	if (discard) {
		"a12b34c".match(reG);
		"a,b,c".split(reS);
	} else {
		var m = "a12b34c".match(reG);
		var sp = "a,b,c".split(reS);
	}
	return [reG.lastIndex, RegExp.$1, RegExp.lastMatch, RegExp.input];
}

assertArray(runExec(true), runExec(false));
assertArray(runReplace(true), runReplace(false));
assertArray(runMatchSplit(true), runMatchSplit(false));
