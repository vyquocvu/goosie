// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "The initializers that field and auto-accessor decorators return run from the outer decorator to the inner one, and the added initializers from the inner one to the outer one"
---*/

const extraLog = [];
class Order {
	@((_, ctx) => { ctx.addInitializer(() => extraLog.push("f-outer")); return x => x + 1; })
	@((_, ctx) => { ctx.addInitializer(() => extraLog.push("f-inner")); return x => x * 3; })
	f = 2;

	@((_, ctx) => { ctx.addInitializer(() => extraLog.push("a-outer")); return { init: x => x + 100 }; })
	@((_, ctx) => { ctx.addInitializer(() => extraLog.push("a-inner")); return { init: x => x * 2 }; })
	accessor a = 1;
}
const inst = new Order();
assert.sameValue(inst.f, 9, "the field");
assert.sameValue(inst.a, 202, "the auto-accessor");
assert.sameValue(extraLog.join(), "f-inner,f-outer,a-inner,a-outer", "the added initializers");
