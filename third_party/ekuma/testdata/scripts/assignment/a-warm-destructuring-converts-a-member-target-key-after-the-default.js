// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "An object destructuring assignment of a warmed-up function converts its computed source key before the read and its computed member target key after the default value"
flags: [noStrict]
---*/

const events = [];
function bind(src, dest, key) {
	({[key("source")]: dest[key("target")] = (events.push("default"), 7)} = src);
}
const dest = {}, plain = k => k;
bind({source: 1}, dest, plain); bind({source: 2}, dest, plain);
const src = {get source() { events.push(this === src ? "get" : "receiver"); }};
bind(src, dest, k => {
	events.push("expr " + k);
	return {toString() { events.push("key " + k); return k; }};
});
assert.sameValue(events.join(), "expr source,key source,expr target,get,default,key target", "events");
assert.sameValue(dest.target, 7, "stored value");
