/*---
description: Collator and case-locale caches preserve observable getters, errors, and compare identity.
---*/

function expectThrows(ctor, fn) {
  var caught = null;
  try {
    fn();
  } catch (e) {
    caught = e;
  }
  assert.sameValue(caught instanceof ctor, true);
}

// Warm the string-locale and options caches.
assert.sameValue("a".localeCompare("b", "en") < 0, true);
assert.sameValue("a".localeCompare("b", "en") < 0, true);
assert.sameValue("item2".localeCompare("item10", undefined, { numeric: true }) < 0, true);
assert.sameValue("item2".localeCompare("item10", undefined, { numeric: true }) < 0, true);

// Invalid tags must still throw RangeError and never pollute the cache.
expectThrows(RangeError, function () { "a".localeCompare("b", "not_a_valid_tag!"); });
expectThrows(RangeError, function () { "a".toLocaleLowerCase("not_a_valid_tag!"); });
expectThrows(RangeError, function () { "a".toLocaleUpperCase("not_a_valid_tag!"); });

// Option getters must fire in spec order on every call even when cached.
var log = [];
var opts = {
  get usage() { log.push("usage"); return "sort"; },
  get localeMatcher() { log.push("localeMatcher"); return "best fit"; },
  get collation() { log.push("collation"); return undefined; },
  get numeric() { log.push("numeric"); return true; },
  get caseFirst() { log.push("caseFirst"); return "false"; },
  get sensitivity() { log.push("sensitivity"); return "variant"; },
  get ignorePunctuation() { log.push("ignorePunctuation"); return false; },
};
"item2".localeCompare("item10", "en", opts);
"item2".localeCompare("item10", "en", opts);
assert.sameValue(
  log.join(","),
  "usage,localeMatcher,collation,numeric,caseFirst,sensitivity,ignorePunctuation," +
  "usage,localeMatcher,collation,numeric,caseFirst,sensitivity,ignorePunctuation"
);

// Each Intl.Collator instance must have its own bound compare function.
var c1 = new Intl.Collator("en", { numeric: true });
var c2 = new Intl.Collator("en", { numeric: true });
assert.sameValue(c1.compare === c2.compare, false);
assert.sameValue(c1.compare("2", "10") < 0, true);
assert.sameValue(c2.compare("2", "10") < 0, true);

// toLocaleLowerCase / toLocaleUpperCase: Turkish vs English and object locale argument.
assert.sameValue("I".toLocaleLowerCase("en-US"), "i");
assert.sameValue("I".toLocaleLowerCase("tr"), "\u0131");
assert.sameValue("I".toLocaleLowerCase("tr"), "\u0131");
assert.sameValue("I".toLocaleLowerCase("en-US"), "i");
var objCalls = 0;
var locObj = {
  length: 1,
  get 0() { objCalls++; return "tr"; },
};
assert.sameValue("I".toLocaleLowerCase(locObj), "\u0131");
assert.sameValue("I".toLocaleLowerCase(locObj), "\u0131");
assert.sameValue(objCalls, 2);
