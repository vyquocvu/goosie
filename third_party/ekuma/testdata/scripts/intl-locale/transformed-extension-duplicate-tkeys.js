// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Canonicalization preserves duplicate tkeys in -t- extensions and sorts them deterministically, while deduplicating -u- keys"
---*/

const tag = "en-t-b0-zzz-a0-foo-b0-aaa";
const canonical = "en-t-a0-foo-b0-aaa-b0-zzz";

assert.sameValue(Intl.getCanonicalLocales(tag)[0], canonical);
assert.sameValue(Intl.getCanonicalLocales(canonical)[0], canonical);
assert.sameValue(new Intl.Locale(tag).toString(), canonical);
assert.sameValue(new Intl.Locale(canonical).toString(), canonical);

// Duplicate -u- keys are still deduplicated (first wins).
assert.sameValue(Intl.getCanonicalLocales("en-u-ca-gregory-ca-hebrew")[0], "en-u-ca-gregory");
assert.sameValue(new Intl.Locale("en-u-ca-gregory-ca-hebrew").toString(), "en-u-ca-gregory");
