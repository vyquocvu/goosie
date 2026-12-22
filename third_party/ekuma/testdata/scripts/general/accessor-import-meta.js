// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Native accessor names cannot contain import.meta"
flags: [module]
---*/

import.meta[Symbol.toPrimitive] = () => "[import.meta]";
class C { accessor [import.meta] = 1; }
const getter = Object.getOwnPropertyDescriptor(C.prototype, "[import.meta]").get;
assert.sameValue(getter.toString(), "function () { [native code] }");
