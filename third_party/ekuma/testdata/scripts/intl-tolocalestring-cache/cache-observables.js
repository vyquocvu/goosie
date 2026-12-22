/*---
description: Cached toLocale*String preserves object observables and locale separation.
---*/

// Warm the per-realm caches with string locales.
var enNum = (1234.5).toLocaleString("en-US");
assert.sameValue((1234.5).toLocaleString("en-US"), enNum);
var deNum = (1234.5).toLocaleString("de-DE");
assert.sameValue(deNum !== enNum, true);
assert.sameValue((1234.5).toLocaleString("en-US"), enNum);

var d = new Date(1700000000000);
var enDate = d.toLocaleDateString("en-US");
var deDate = d.toLocaleDateString("de-DE");
assert.sameValue(d.toLocaleDateString("en-US"), enDate);
assert.sameValue(deDate !== enDate, true);
assert.sameValue(d.toLocaleTimeString("en-US"), d.toLocaleTimeString("en-US"));
assert.sameValue(d.toLocaleString("en-US"), d.toLocaleString("en-US"));

// Object locales and object options still invoke getters every time.
var hits = 0;
var locObj = {
  length: 1,
  get 0() {
    hits++;
    return "en-US";
  },
};
var optObj = {
  get useGrouping() {
    hits++;
    return false;
  },
};

assert.sameValue((1234.5).toLocaleString(locObj), enNum);
assert.sameValue((1234.5).toLocaleString(locObj), enNum);
assert.sameValue(hits, 2);

hits = 0;
(1234.5).toLocaleString("en-US", optObj);
(1234.5).toLocaleString("en-US", optObj);
assert.sameValue(hits, 2);

hits = 0;
d.toLocaleDateString(locObj);
d.toLocaleDateString(locObj);
assert.sameValue(hits, 2);

hits = 0;
var dateOpt = {
  get year() {
    hits++;
    return "numeric";
  },
};
d.toLocaleDateString("en-US", dateOpt);
d.toLocaleDateString("en-US", dateOpt);
assert.sameValue(hits, 2);

// Invalid locale throws RangeError and does not corrupt the cache.
var threw = false;
try {
  (1234.5).toLocaleString("not_a_valid_locale_tag");
} catch (e) {
  threw = e instanceof RangeError;
}
assert.sameValue(threw, true);
assert.sameValue((1234.5).toLocaleString("en-US"), enNum);
