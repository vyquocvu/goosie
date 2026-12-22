// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "context objects"
flags: [noStrict]
---*/

var out = [], s = Symbol("s");
function dec(value, ctx) {
	out.push(Object.keys(ctx).join("/") + ":" + ctx.kind + ":" + String(ctx.name) + ":" + ctx.static + ":" + ctx.private +
		":" + Object.keys(ctx.access ?? {}).join("/"));
}
@dec class C {
	@dec static #m() {}
	@dec get g() {}
	@dec set [s](v) {}
	@dec accessor #a;
	@dec 1 = 0;
}
assert.sameValue(String(out.join(" ")), "kind/name/static/private/access/addInitializer/metadata:method:#m:true:true:has/get kind/name/static/private/access/addInitializer/metadata:getter:g:false:false:has/get kind/name/static/private/access/addInitializer/metadata:setter:Symbol(s):false:false:has/set kind/name/static/private/access/addInitializer/metadata:accessor:#a:false:true:has/get/set kind/name/static/private/access/addInitializer/metadata:field:1:false:false:has/get/set kind/name/addInitializer/metadata:class:C:undefined:undefined:");
