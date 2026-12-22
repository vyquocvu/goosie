// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Best-fit matching skips a requested locale whose language has no data for a later one whose language has, and keeps the extension of the one it picks"
---*/

assert.sameValue(new Intl.NumberFormat(["co-u-nu-arab", "de-Latn-AT-u-nu-thai"]).resolvedOptions().locale, "de-AT-u-nu-thai");
