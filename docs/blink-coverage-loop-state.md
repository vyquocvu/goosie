# Goosie Autonomous Blink Web Tests Coverage Loop State

- **Upstream:** `chromium/chromium` `third_party/blink/web_tests` @ commit `44e6b740b1417c1dd55330c9b9aa45f1bb0cdff7`
- **Local checkout:** `/tmp/chromium-blink/third_party/blink/web_tests`
- **Runner:** `cmd/blink-runner/main.go`
- **Curated regression suite:** `testdata/chromium-blink-tests/manifest.json` (17 tests) + `test/chromecompat/blink_test.go`

## Baseline (2026-12-28)

- **Directories completed:** 74 / 79
- **Directories timed out (>60s):** `animations`, `content_extraction`, `crypto`, `css-parser`, `fast`
- **Total HTML files scanned:** 11,232 (excl. `external/wpt`, `platform`, `virtual`, `http`, `inspector-protocol`, `wpt_internal`, `FlagExpectations`, `flag-specific`, `resources`, `TestLists`)
- **Runnable (JS harness):** 3,509
  - **PASS:** 398
  - **FAIL:** 2,172
  - **ERROR:** 7 (`paint`: 1, `css3`: 3 T7 security blocks, `svg`: 2, `accessibility`: 1)
  - **PANIC:** 0
  - **TIMEOUT (>2s):** 1 (`css1`)
  - **NO ASSERTIONS:** 931
- **Skipped:** 1,261 (Blink internal API) + 6,462 (non-JS / reftest)
- **Assertions PASS:** 3,680 / 32,090 (**11.47%**)
- **File PASS rate (with assertions):** 398 / 2,578 (**15.44%**)
- **Regression gates (Chrome `/usr/bin/google-chrome`):**
  - `TestParityRef_`: 7/7 PASS
  - `TestLayoutParityWithChromium`: 9/9 PASS
  - Render Parity (148 fixtures `testdata/render/`, 800×600, DPR 1, ±30/channel, ≥90%): 129/148 PASS, mean 94.99%
  - Curated Blink suite (`go test -v ./test/chromecompat/`): 6/17 files PASS, 332/468 assertions PASS (70.9%)

## Current Phase & Active Cluster

- **Phase:** P0 — Phủ đủ 79/79 thư mục & làm sạch harness trung thực
- **Active Cluster:** P0.1–P0.3 (`cmd/blink-runner`: `expected_security_block`, `SkipReason`, verified Blink-only filter, isolate 5 timed-out dirs & inspect 4 non-T7 ERRORs + 1 css1 TIMEOUT)

## Iteration Log

| Iter | Phase | Commit | Cluster / Scope | Delta (Files / Assertions / Err / Tout / Panic) | Notes |
| --- | --- | --- | --- | --- | --- |
| 0 | Base | `03bffe3` | Baseline captured | 74/79 dirs \| 398/2,578 pass \| 3,680/32,090 (11.47%) \| Err 7 \| Tout 1 \| Panic 0 | 5 dirs timed out >60s |
| 1 | P0 | `a5af1ad` | `tableSpan` HTML spec clamp + T7 classifier | 79/79 dirs \| 1,304/4,779 pass (27.29%) \| 23,576/61,298 (38.46%) \| Err 3 (all T7) \| Tout 2 \| Panic 0 | `fast/table/large-col-span-crash.html` hang fixed |
| 2 | P1.1 | `2a58484` | `ChildNode` hierarchy & `NamedNodeMap` arity | `dom`: 28→31 PASS, 9→6 FAIL, 318→327/370 (88.38%) | `Comment.after/before/replaceWith` HierarchyRequestError + `item/getNamedItem` arity |
| 3 | P1.2/P1.6 | `eb83071` | `HTMLStyleElement.disabled`, `Storage.key()`, `Node.contains()` arity | `dom`: 327→332/370 (89.73%) \| `html`: 402→405/491 (82.48%) \| `storage`: 13→12 FAIL (80.06%) | `archtest`, `internal/js`, `ParityRef`, `LayoutParity` PASS |
| 4 | P1.1 | `ed4412a` | HTML boolean & URL reflections (`lowsrc`, `compact`, `poster`, `formNoValidate`, `formAction`, `data`, `declare`, `noWrap`, `noHref`, `noShade`, `allowFullscreen`, `noResize`) | `chromecompat`: 6→8/17 files PASS, 332→381/468 (81.4%) | `boolean-attribute-reflection.html` 108/108 PASS; `NamedNodeMap-missing-arguments.html` PASS |
| 5 | P1.3 | `bad750a` | `CSS.escape()` arity, `isolation` property, `will-change` validation | `css3`: 6→7 PASS, 31→30 FAIL, 887→888/1527 (58.15%) \| T7 blocks 3 | `css`, `style`, `js`, `archtest`, `ParityRef`, `LayoutParity` PASS |
| 6 | P4 | `890d9d4` | Final 79/79 sweep & report | 79/79 dirs \| 1,313/4,775 pass (27.50%) \| 23,659/61,295 (38.60%) \| Err 0 \| T7 37 \| Tout 2 \| Panic 0 | Report saved to `docs/blink-test-report-latest.md` |
| 7 | P1.1 | `0c3bd41` | `Node` WebIDL arity (`isEqualNode`, `lookupNamespaceURI`, `lookupPrefix`, `isDefaultNamespace`) | `dom`: 31→32 PASS, 6→5 FAIL, 332→352/370 (95.14%) | `dom/node/missing-arguments.html` PASS; `archtest`, `internal/js`, `ParityRef`, `LayoutParity` PASS |
| 8 | P1.6 | `5c37b75` | `Storage` WebIDL arity (`getItem`, `setItem`, `removeItem`) + `js-test` `shouldThrow` eval | `storage`: 269→273/336 (81.25%) | `archtest`, `internal/js` PASS |
| 9 | P1.2/P1.4 | `05000c4` | `HTMLStyleElement.disabled` spec accessor + `cssom_overlay` `Disabled` → `Apply=false` | `html`: 405→409/491 (83.30%) \| `cssom`: 0→1 PASS, 6→5 FAIL, 40→41/148 (27.70%) | `cssom/stylesheetlist-01.html` PASS; `archtest`, `internal/js`, `ParityRef`, `LayoutParity` PASS |
| 10 | P1.4 | `f272a63` | Drop nested `@import` inside `@media` in `cssomMediaSegment` | `cssom`: 1→2 PASS, 5→4 FAIL, 41→42/148 (28.38%) | `cssom/cssimportrule-nested.html` PASS; `archtest`, `internal/js`, `ParityRef`, `LayoutParity` PASS |
| 11 | P1.2 | `6d8df8f` | Filter non-CSS `<style type="...">` elements in `styleSheetOwners` | `html`: 23→24 PASS, 18→17 FAIL, 409→410/491 (83.50%) | `html/document_metadata/style-disabled.html` PASS; `archtest`, `internal/js`, `test/engine` PASS |
| 12 | P1.2/P3 | `d11d884` | Implement `document.execCommand('formatBlock', ...)` per W3C Editing spec | `html`: 24→31 PASS, 17→10 FAIL, 410→417/491 (84.93%) | 7 files flipped PASS (`main`, `article`, `aside`, `footer`, `header`, `hgroup`, `section`); `archtest`, `internal/js`, `ParityRef`, `LayoutParity` PASS |
| 13 | P1.2 | `3b29f22` | Clamp `col.span`/`td.colSpan` `[1,1000]` & `td.rowSpan` `[0,65534]`; add `tr.rowIndex`/`sectionRowIndex`; enforce `tr.deleteCell()` arity | `html`: 31→36 PASS, 10→5 FAIL, 417→432/491 (87.98%) | 5 files flipped PASS (`col_span`, `early-acid3-65-excerpt`, `td_colspan`, `td_rowspan`, `tr_exceptions`); `archtest`, `internal/js`, `test/engine` PASS |
| 14 | P1.2 | `402653e` | Parse `table[cellpadding]` presentational hint per HTML non-negative integer rules | `html`: 36→37 PASS, 5→4 FAIL, 432→439/491 (89.41%) | `html/tabular_data/table_cellpadding.html` PASS (15/15); `html` crossed **90.24%** file pass rate; `archtest`, `internal/style`, `test/engine` PASS |
| 15 | P1.3 | `c783f9c` | Flush layout & check `EstablishesFixedContainingBlock` in `offsetParentNode`; include `translate`/`scale`/`rotate` in `will-change` CB check | `transforms`: 52→58/561 (10.34%) \| `containing-block.html`: 0→6/14 | `archtest`, `internal/style`, `test/engine` PASS |
| 16 | P1.3 | `2cda287` | Emit computed `transform` (2D/3D matrix) and `transform-origin` in `styleValuesFrom` | `transforms`: 58→73/561 (13.01%) \| `transform-parsing.html`: 34→48 | `transform-inherit-initial-unprefixed.html`: 0→1; `archtest`, `test/engine` PASS |
| 17 | P1.3 | `12fbf9c` | Support `backface-visibility` and `transform-style` in parser/cascade/CSSOM/`CSS.supports`/computed style | `transforms`: **0→2 PASS**, 17→15 FAIL, 73→92/561 (16.40%) | `backface-visibility-parsing.html` & `transform-style-parsing.html` PASS (9/9 each); `archtest`, `js`, `style`, `test/engine` PASS |
| 18 | P1.3 | `ba8b301` | Canonicalize unitless `flex-basis: 0` to `0px` | `css3/flexbox/flex-longhand-parsing.html` **PASS (30/30)** | `css3`: 888→890/1527 |
| 19 | P1.3 | `3028808` | Accept `-webkit-flex` and `-webkit-inline-flex` `display` aliases | `css3`: **7→8 PASS**, 30→29 FAIL, 890→891/1527 (58.35%) | `css3/flexbox/display-flexbox-set-get.html` **PASS (2/2)** |
| 20 | P1.5 | `ebaac98` | Define `ShadowRoot.isConnected` accessor | `shadow-dom`: **12→13 PASS**, 21→20 FAIL, 55→56/108 (51.85%) | `shadow-dom/node-isConnected.html` **PASS (4/4)** |
| 21 | P1.5 | `e5a288f` | Traverse nested shadow roots in `activeElement` retargeting | `shadow-dom`: **13→14 PASS**, 20→19 FAIL, 56→57/108 (52.78%) | `shadow-dom/active-element.html` **PASS (4/4)** |
| 22 | P1.5 | `e2b4961` | Leave `window.event` `undefined` on `ShadowRoot` targets | `shadow-dom`: **14→15 PASS**, 19→18 FAIL, 57→58/108 (53.70%) | `shadow-dom/window-event.html` **PASS (2/2)** |
| 23 | P1.5 | `457a1df` | Implement `ShadowRoot.getRootNode` | `shadow-dom`: **15→16 PASS**, 18→17 FAIL, 58→60/108 (55.56%) | `shadow-dom/node-getRootNode.html` **PASS (3/3)** |
| 24 | P1.5 | `6c7da3e` | Only assign `Element` and `Text` slotables in `AssignedNodes` | `shadow-dom`: **16→17 PASS**, 17→16 FAIL, 60→61/108 (56.48%) | `shadow-dom/slots-text-nodes.html` **PASS (2/2)** |
| 25 | P1.3 | `f65539a` | Support `perspective` property and containing block | `transforms`: **2→3 PASS**, 15→14 FAIL, 92→111/561 (19.79%) | `perspective-parsing.html` **PASS (18/18)**; `containing-block.html` 6→7/14 |
| 26 | P1.3 | `adb6a9e` | Support `scale` property (`internal/css/transforms_l2.go`) and containing block | `transforms`: **3→4 PASS**, 14→13 FAIL, 111→145/561 (25.85%) | `scale-parsing.html` **PASS (33/33)**; `containing-block.html` 7→8/14 |
| 27 | P1.3 | `51ac6d3` | Support `rotate` property (`ParseRotateProperty`) and containing block | `transforms`: **4→5 PASS**, 13→12 FAIL, 145→189/561 (33.69%) | `rotate-parsing.html` **PASS (43/43)**; `containing-block.html` 8→9/14; `archtest`, `css`, `dom`, `style`, `js`, `test/engine` PASS |
| 28 | P1.3 | `9b2f849` | Support `translate` property (`ParseTranslateProperty`) and containing block | `transforms`: **5→6 PASS**, 12→11 FAIL, 189→219/561 (39.04%) | `translate-parsing.html` **PASS (29/29)**; `containing-block.html` 9→10/14 |
| 29 | P1.3 | `f4f4038` | Support `perspective-origin` + `-webkit-*` transform/perspective aliases + ensure layout for computed style read | `transforms`: **6→8 PASS**, 11→9 FAIL, 219→307/561 (54.72%) | `perspective-origin-parsing.html` **PASS (66/66)**; `webkit-perspective-origin-csstext.html` **PASS (1/1)** |
| 30 | P1.3 | `ab55e2f` | Expose `webkitLegacyNameAliases` on `computedStyleObject`, accept `-webkit-*` transform/perspective in style cascade, use border-box for `transform-origin`/`perspective-origin` | `transforms`: **8→9 PASS**, 9→8 FAIL, 307→364/561 (64.88%) | `2d/computed-style-origin.html` **PASS (11/11)**; `2d/transform-2d.html` 0→38/83; `webkit-perspective-parsing.html` 0→15/22 |
| 31 | P1.3 | `8618621` | Support `transform-origin` 1/2/3-value parsing, canonical serialization, and Z offset | `transforms`: **9→10 PASS**, 8→7 FAIL, 364→391/561 (69.70%) | `transform-origin-parsing.html` **PASS (55/55)** |
| 32 | P1.3 | `6f4b6a5` | Support `offset-position`/`offset-path` and their `will-change` entries in `EstablishesFixedContainingBlock` | `transforms`: **10→11 PASS**, 7→6 FAIL, 391→395/561 (70.41%) | `containing-block.html` **PASS (14/14)** |
| 33 | P1.3 | `6687731` | Add transform/perspective/individual transform cases to `copyProperty` for CSS wide keywords (`inherit`/`initial`/`unset`/`revert`) | `transforms`: **11→12 PASS**, 6→5 FAIL, 395→402/561 (71.66%) | `transform-inherit-initial-unprefixed.html` **PASS (12/12)**; target **≥12/17** reached! |
| 34 | P1.5 | `aa711f0` | UA `slot { display: contents; }`, `ShadowRoot.fullscreenElement` + `webkitFullscreenElement` aliases, `document.currentScript` shadow guard | `shadow-dom`: **16→17 PASS**, 15→14 FAIL, 60→61/106 (57.55%) | `slots.html` **PASS (1/1)**; fullscreen defaults now pass (test needs `trusted_request` Blink helper) |
| 35 | P1.5 | `c90fb9c` | Implement `Event.composed` property + propagation to `dom.Event`, truncate non-composed path at `sr.Host`, fire `ShadowRoot` bubble listener before `host` with target retargeting, include `ShadowRoot` in `composedPath()` | `shadow-dom`: 17/31 PASS, **61→72/106 (67.92%)** | `event-composed.html` 0→4/8; `event-composed-false-path.html` 2→8/14; `event-composed-path.html` 2→3/12 |
| 36 | P1.5 | `4495624` | Add `Event.prototype.composedPath`, propagate `composed` in `CustomEvent`/`MouseEvent`/`PointerEvent`/`FocusEvent`/`WheelEvent`, remove empty `composedPath` stubs, add `dispatchWithShadowPath` (`slot` + nested open/closed `ShadowRoot` + closed filtering + phase-aware `ShadowRoot` listeners) | `shadow-dom`: **17→21 PASS** (21/31, 67.74%), **72→92/106 (86.79%)**, 10 FAIL | `event-composed.html`, `event-composed-path.html`, `event-composed-false-path.html` all **PASS** |
| 37 | P1.5 | `ef85590` | Omit redundant universal `*` before `:`/`.`/`#`/`[` in CSSOM `selectorText`, reject pseudo-element before combinator and chained `::slotted`, scope `labelControl` & `labels` NodeList to `ShadowRoot`/Document tree root | `shadow-dom`: **21→23 PASS** (23/31, 74.19%), **92→94/106 (88.68%)**, 8 FAIL | `nodetree-labels-node-list.html` & `slotted-pseudo-element-css-text.html` **PASS** |
| 38 | P1.5 | `b95d93f` | Decode `<link rel="stylesheet" href="data:text/css,...">` in `collectShadowStyleSheets` (ignoring `alternate` and `title` per Shadow DOM spec) | `shadow-dom`: **23→25 PASS** (25/31, 80.65%), **94→98/106 (92.45%)**, 6 FAIL | `host-link-style.html` & `crashes/link-style-change-href-assert.html` **PASS**; target **≥25/33** reached! |
| 39 | P1.3 | `2280780` | Atomic validation and initial-value reset in `parseFlexFlow` (`FlexRow`/`FlexNowrap`), reject invalid `align-items: auto` in style and CSSOM admission | `css3`: **893→921/1527 (60.31%)** \| `chromecompat`: **382→410/468 (87.6%)** | **+28 assertions** from a 3-file W3C fix! |
| 40 | P1.4 | `b4cc5b9` | Add `CSSRule.NAMESPACE_RULE` (10), `CSSNamespaceRule` wrapper (`prefix`, `namespaceURI`, `Symbol.toStringTag`), rule `type === 10`, and `@namespace` `cssText` serialization | `chromecompat`: **9→10/17 files PASS**, **410→411/468 (87.8%)** | `fast/css/access-namespace-rule-after-delete-rule.html` **100% PASS** |
| 41 | P1.4 | `17aa939` | Decode non-ASCII CSS hex escapes per CSS Syntax §4.3.7 in `canonicalizeCSSEscapes`/`url()` and `decodeSelectorHexEscapes` (`selectorText`), normalize single-quoted URLs to double quotes, lowercase HTML type selectors | `chromecompat`: **10→11/17 files PASS**, **411→412/468 (88.0%)** | `fast/css/css-escaped-identifier.html` **100% PASS** |
| 42 | P1.3 | `c8dc5e8` | Allow optional `source` in `ParseBorderImageShorthand`, resolve `em`/length units via `ParseBorderImageWidthWithFont`, allow `repeat` after `slice`/`fill` while rejecting `fill` after `repeat`, emit computed `border-image` shorthand (incl. `stretch`) | `chromecompat`: **11→12/17 files PASS**, **412→437/468 (93.38%)** \| Full sweep: **1,369/4,773 (28.68%)**, **24,226/61,295 (39.52%)** | `computed-style-border-image.html` **100% PASS (+25 assertions)**; **≥92% assertions target reached!** |
| 43 | P1.2 | `3cbec68` | Implement `document.body` setter per HTML Living Standard §3.1.4 (replace/append HTML `body`/`frameset`, throw `HierarchyRequestError` otherwise) | `editing`: eliminated all **40+** `cannot assign to read only property 'body'` errors (now hitting `iframe.contentWindow.getSelection`) | Unblocks `editing/assert_selection.js` suite |
| 44 | P1.2 | `cd932cb` | Expose `getSelection()` on `iframe.contentWindow` backed by `r.selectionForDocument(doc)` | `editing`: **54→57 PASS** (305→308 assertions); eliminated **150+** `getSelection is not a function` errors | Now hits missing `console.assert` in `editing/assert_selection.js` |
| 45 | P1.2 | `e23b4c5` | Implement `console.assert(condition, ...data)` per WHATWG Console Standard §1.2 | `editing`: 57/1,212 PASS (**308→309 assertions**); eliminated all **150+** `assert is not a function` errors | Unblocked tests now hit `Selection.modify` and `undefined.split` |
| 46 | P1.1 | `b5e7f67` | Enforce 3 required args on `DOMImplementation.createDocumentType` per DOM §4.5 and compute `-webkit-user-modify` from inherited `contenteditable` | `fast/dom`: **202→203 PASS (49.75%)**, **207→205 FAIL**, **4,515→4,518/5,924 (76.27%)** | `archtest`, `entrypoints`, `js`, parity gates |
| 47 | P1.3 | `6022662` | Add `String()` on `TimingFunc`/`AnimationDirection`/`AnimationFillMode` and emit `animation-*`, `animation`, `transition-*`, `transition` in `styleValuesFrom` | `animations`: **18→20 PASS (16.67%)**, **102→100 FAIL**, **26→28/294 (9.52%)** | `archtest`, `entrypoints`, `css`, parity gates |
| 48 | P1.4 | `207f4e7` | Add W3C `CSS.supports` validations for `src`, `content`, `font-size-adjust`, `scroll-padding*`, `counter-*`, `-webkit-line-break`, and bare number `transform` | `css-parser`: **7→8/24 PASS (33.33%)**, **261→292/494 (59.11%, +31!)** \| `transforms`: **402→403/561 (71.84%)** | `archtest`, `entrypoints`, `js`, parity gates |
| 49 | P1.4 | `0f074e6` | Validate `line-break`, `counter-*` leading number, unitless `padding-*`, `offset-path: ray()` angle in `CSS.supports`; reject multi-token `normal`/`none` `content` & negative `scroll-padding*` in CSSOM admission | `css-parser`: **8→9/24 PASS (37.50%)**, **292→316/494 (63.97%, +24!)** | `archtest`, `entrypoints`, `js`, parity gates |
| 50 | P1.4 | `c7e1aea8` | Validate `content` bare keywords & reject standalone `+`/`-` in `counter-*` in `CSS.supports`; reject unitless `offset-path: ray()` angle in CSSOM admission | `css-parser`: **9→11/24 PASS (45.83%)**, **316→324/494 (65.59%, +8!)** | **+4 files PASS, +63 assertions** across Iters 48–50! |
| 51 | P1.3/P1.4 | `d9a6fc11` | Unify CSS declaration validation/canonicalization in `internal/css/validate.go` across parser, CSSOM admission, `CSS.supports`, inline styles, and rule declarations; complete transform/perspective canonicalization and composite trig snapping; wire runner font metrics/loading | `css-parser`: **11→23/24 PASS (95.83%)**, **328→493/494 (99.80%)** \| `transforms`: **11→17/17 PASS (100%)**, **520→561/561 (100%)** | Remaining css-parser failure requires console warning output for deprecated `appearance` keywords; `archtest`, `entrypoints`, `perf`, curated `chromecompat`, parity guards checked |

| 52 | P1.1/P1.3 | `3f51a768` | Quirks unitless multi-value `margin`/`padding`, `-webkit-border-*-radius` computed/cascade aliases, `-webkit-user-modify` computed style, throw-safe named CSSStyleDeclaration setter DOMString conversion, `QuotaExceededError` legacy code 22, `webkit-` validator normalization | `fast/dom`: **206→224 PASS (55.04%)**, **202→183 FAIL**, **3842→3873/5090 assertions (76.09%)** | `access-longest-css-property.html` & `css-style-declaration-named-setter.html` PASS; 0 non-T7 ERROR/PANIC/TIMEOUT |
| 53 | P1.7 | `8f689810` | SVG 2 animated types: per-tag SVG prototypes with interface hierarchy (graphics/geometry/text/gradient/animation), `baseVal`/`animVal` wrappers (length/angle/number/integer/string/boolean/enum/PAR/rect/lists/transforms/points) synced to attributes with tear-off snapshot semantics, SVG value objects (SVGLength/SVGAngle/SVGNumber/SVGPoint/SVGMatrix/SVGRect/SVGTransform/SVGPreserveAspectRatio) with constants, `createSVG*` factories, SVGSVGElement animation timeline methods, strict WebIDL float/enum conversion on setters | `svg`: **184→377 PASS (77.10%)**, **299→112 FAIL**, **1035/12908→12867/13894 assertions (92.61%)**, 0 ERROR/PANIC/TIMEOUT | `svg/parser` whitespace suite 10118/10346 assertions; targets svg ≥70% files / ≥90% assertions both met; `vet`, `archtest`, `entrypoints`, `perf`, parity, curated `chromecompat` (only known T7 flex failure), race on `internal/js` checked |
| 54 | P1.2 | `ca8d624d` (+`0f8875e9`) | Implement `Selection.modify(alter, direction, granularity)` over a flattened text stream (character with collapsed-whitespace grapheme steps, word, line/paragraph/lineboundary boundaries, sentence, documentboundary; `<br>`/`<img>`/`<select>` as single units; contenteditable-root separators), RTL block-direction mapping for `left`/`right`, move-collapse semantics; wrap global `Error` constructor to provide own `stack` property so `error.stack.split` in `assert_selection.js` works | `editing/selection`: **19→277 PASS (39.63%)**, **164→8920 assertions (75.03%)**; `modify_move` **3→102 PASS**, 7→2084 assertions | pure-RTL block character movement passes; remaining failures are bidi-visual run ordering, visual line layout, and caret canonicalization node choices; `vet`, `archtest`, `entrypoints`, `perf`, parity, curated `chromecompat` (only known T7 flex failure), race on `internal/js` checked |
| 55 | P0 | pending | Full 78/78-dir sweep + final report (`docs/blink-test-report-latest.md`) with Out of Scope / Needs RFC classification | **1,945/4,777 files PASS (40.71%)**, **44,740/60,989 assertions (73.36%)**, 0 ERROR (non-T7), 0 PANIC, 2 TIMEOUT (isolated), 37 T7 blocks | File ≥40%, assertions ≥55% and stretch ≥70% met; stretch files ≥70% not met (layout/render dump fidelity + unbuilt subsystems dominate remaining failures) |

## Next Clusters (by ROI)

1. **P0.1/P0.2/P0.3:** `cmd/blink-runner` honest classification (`expected_security_block`, `SkipReason`, verified Blink-only globals) + isolate 5 timed-out dirs (`animations`, `content_extraction`, `crypto`, `css-parser`, `fast`) + check 4 non-T7 ERRORs & 1 `css1` TIMEOUT.
2. **P0.4:** Audit `NO ASSERTIONS` (931 files: `storage` 213, `custom-elements` 23, `css3` 57, `media` 181, `svg` 113, `accessibility` 82, `editing` 65, `webaudio` 57) for shim lifecycle bugs.
3. **P1.1 (DOM):** `ChildNode` hierarchy checks (`Comment.after/before/replaceWith` with `Document` → `HierarchyRequestError`), `NamedNodeMap.getNamedItem/item` arity, boolean/URL reflection.
4. **P1.2 (HTML):** `HTMLStyleElement.disabled`, `iframe.contentWindow.document.firstChild.firstChild` (`head-check.html`), `<main>` element parsing (`main-element.html`).
5. **P1.3 (CSS3 / Flexbox / Transforms):** `isolation: auto`, `will-change` invalid rejection, `transform` containing block, `webkitTransformOrigin`, `backface-visibility: initial`, `flex-flow` invalid preservation, `align-items: normal`.
6. **P1.4 (CSSOM):** `cssimportrule-nested.html`, `DOMMatrix` / `CSSTranslate.toMatrix`.
7. **P1.5 (Shadow DOM):** `activeElement` in nested shadow tree, focus navigation through shadow host, `<link>` href change in shadow tree.
8. **P1.6 (Storage):** `localStorage.key()` arity check; assess `indexedDB.deleteDatabase`.

## Blocked / Out of Scope / Needs RFC

- *(none yet)*
