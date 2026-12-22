# Notes on behavior

- `Date`, `Temporal`, and `Intl.DateTimeFormat` use the rules of `time.Local` or the location
  passed to `VM.SetTimeZone` when it has an IANA identifier. For these locations, `Date` strings
  preserve the offset sign even for offsets shorter than a minute (for example, `GMT-0000`
  for 52 seconds west of UTC). Otherwise, `Date` truncates offsets
  to whole minutes and `Temporal` and `Intl` use the current offset as the default time zone.
  `Date.parse` recognizes custom zone names as rendered by `Date.prototype.toString`, including
  replacement characters for invalid UTF-8.
- Ekuma's generated Unicode tables (including JavaScript identifier tables and `internal/unorm`)
  pin Unicode 17.0.0, while some `RegExp` character property and case helpers and `Intl` character
  classification checks use Go's standard library `unicode` package (which also targets Unicode
  17.0.0 in Go 1.27).
- Built-in IANA time zone and link tables track a pinned tzdata release, while transition rules
  come from the host OS or Go's `time.LoadLocation` (`zoneinfo`) source. With `GOOS=js`, the host's
  `Intl.DateTimeFormat` must also recognize the zone, and local `Date` operations use the
  JavaScript host's `Date` by default, rounding the host offset to the nearest millisecond.
- Without [Intl](../README.md#intl), `Temporal` supports only the `iso8601` calendar, the `toLocale*String`
  methods of `Date` use a fixed English format and those of numbers ignore the locale,
  `localeCompare` compares normalized code units, and case conversion ignores the locale.
- Locale-sensitive case conversion applies the string length limit to the final mapped string.
- `Intl.Collator` follows CLDR root collation and locale tailorings. In the root, Ekuma sorts
  Han by code point and ICU sorts by radical and stroke.
- `Intl.Segmenter` uses dictionary word boundaries for Chinese, Japanese, Thai, Khmer and
  Burmese text in every locale. Greek locales also tailor sentence breaks at question marks.
- `Intl.DisplayNames` uses a regular CLDR variant's canonical subtag when the display
  locale has no translation. If another subtag has no display name, the result is the
  canonical language code, or `undefined` with `fallback: "none"`. For dialect display names,
  Ekuma preserves parentheses inside the base language or dialect name (`{0}`) per UTS #35 Part 2,
  where ICU's `localeDisplayName.txt` fixture replaces them (62 expected differences).
- `Intl.DurationFormat` separates the fields of the `digital` style as CLDR's duration patterns
  do, such as `1.02.03` in Serbian, where ICU uses the time separator.
- `Intl.DateTimeFormat` uses the names that CLDR's root locale gives a metazone through
  another one, such as `Greenwich Mean Time` for London in winter, where ICU uses the offset.
- `Intl.DateTimeFormat.prototype.formatRange` selects interval patterns from the resolved
  single-date pattern (as ECMA-402 requires and browsers do), whereas ICU's `DateIntervalFormat`
  fixtures test raw input skeletons directly. It also preserves `shortOffset`/`longOffset` time
  zone names and distinguishes flexible `dayPeriod` values within the same AM/PM half.
  Across DST fall-back transitions, `formatRangeToParts` keeps distinct time zone names or
  offsets when the formatted local date and time would otherwise collapse to a single
  `"shared"` value.
- `Intl.NumberFormat.prototype.formatRange` emits `approximatelySign` for collapsed negative
  `accounting` currency ranges (such as `~($1.00)`), where ICU omits it, and keeps compact affixes
  and bidi-wrapped signs or single-character symbols on both endpoints where ICU collapses them.
- Best-fit locale matching keeps the lookup match of a request whose script is too far from
  every available locale, such as `ha` for `ha-Arab`, where ICU selects the default locale.
- Property inline caches on live functions may retain a small bounded number of the most recently
  observed object shapes and prototypes in the same realm.
- A BigInt has at most 2^30 bits, as in V8: an operation or a conversion whose result would be
  larger throws a RangeError, and a larger literal is a SyntaxError. `VM.ValueOf` panics for a
  larger `*big.Int`, and a `Func` that returns one throws a RangeError.
- During JavaScript execution, Ekuma runs multi-word BigInt division, remainder, and base
  conversion under Go's `crypto/subtle.WithDataIndependentTiming`.
- A `RegExp` match whose backtracking state grows past a fixed limit throws a RangeError; a
  pattern that repeats a group or an alternation over a subject of several hundred thousand
  characters can reach it.
- Source phase imports and `%AbstractModuleSource%` exist, but importing the source of any
  module throws a SyntaxError, since no host API gives a module a module source.
- `Function.prototype[Symbol.metadata]` is `null`, as the spec text of the decorator metadata
  proposal defines it, so a class without decorators inherits `null` unless its superclass has
  metadata.
- `Error.prototype.stack` is an accessor, as the Error Stack Accessor proposal defines it. Its
  setter accepts and stores any value, matching V8, SpiderMonkey, and JavaScriptCore rather than
  throwing a TypeError for non-strings as in the Stage 3 proposal.
- The `caller` and `arguments` properties of sloppy functions, a legacy extension that the
  specification leaves to implementations, are accessors of each function. Browsers instead
  change the accessors of `Function.prototype`, which the specification defines to throw. As in
  SpiderMonkey, `caller` is `null` for a call from a strict function, a generator, an async
  function or a built-in function; a strict direct `eval` inside a sloppy function reports that
  enclosing sloppy function instead. A proper tail call from strict code leaves no frame of the
  strict function, so the function that it calls sees the caller of the strict function instead.
- A `WeakMap` or `WeakSet` entry is stored with its key, since Go's garbage collector has no
  ephemerons. A value that refers back to its `WeakMap` therefore keeps the map alive for as long
  as the key is alive.
- When a `Map` or `Set` is compacted, an unfinished iterator keeps the positions of deleted
  entries until its next step so it can resume in insertion order.
