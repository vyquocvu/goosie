# Goosie Autonomous 1-1 Chrome Parity Loop State

## Baseline (2026-12-26, HEAD `a04ec5c`)

- **Host:** Linux `amd64`, `go1.27.0`, `/usr/bin/google-chrome`, Playwright + Pillow available (`numpy` not installed).
- **Tests:**
  - `go test ./internal/archtest/` → PASS (7.066s)
  - `go test ./test/gate -run TestGate -v` → PASS (32.193s)
- **Benchmarks (`go test -run='^$' -bench='BenchmarkWarmScroll|BenchmarkColdScrollBurst' -benchmem -benchtime=100x -count=1 ./test/gate`):**
  - `BenchmarkWarmScroll-4`: `9.940 ms/op`, `0 B/op`, `0 allocs/op`
  - `BenchmarkColdScrollBurst-4`: `15.30 ms/op`, `17284 B/op`, `83 allocs/op`
- **Defect Registry (`docs/qa-open-defects.json`):**
  - Total: 157 (`closed`: 110, `open`: 47)
  - Open by priority: **P0: 0**, **P1: 3** (`GOOSIE-LIVE-001`, `GOOSIE-CIPARITY-001`, `GOOSIE-LICENSE-001`), **P2: 33**, **P3: 11**
- **Tier Status (`docs/standards/status.json`):**
  - T0–T6: `closed` (`4eb1fdc5`)
  - T7: `provisional` (`4ae6d9f1`)
  - T8: `unmeasured` (requires human native CUA signoff)
- **Latest Live Parity Report (`docs/qa-live-parity/2026-12-11T0212Z-d1ea7684.md`, measured build `77cbce09`):**
  - 100 pages, 82 two-sided comparisons (floor 75)
  - `UNFLAGGED`: 47 | `MISSING_REGIONS`: 16 | `NOT_SETTLED`: 8 | `CHROMIUM_FETCH_FAILED`: 8 | `LOW_COVERAGE`: 7 | `REFUSED_BY_SOURCE`: 7 | `BLANK_OUTPUT`: 4 | `ADMISSION_CAPPED`: 3
  - Noise floor: max |Δpct_exact| = 22.6, max |Δcoverage| = 0.23
- **QA Ratchet (`docs/qa-ratchet.json`):**
  - `p0_tagged`: 20, `p0p1_tagged`: 225
- **WPT Config (`testdata/wpt-config.json`):**
  - Pinned commit: `11ae8c1179be2dd38070846b01c2e9338ef81770`
  - `min_pass_rate`: 85.0, `pass_threshold`: 95.0
  - No local WPT checkout found yet in `/tmp` or `/home/antigravity`

## Priority Queue (Top 10 Tasks)

1. **Pre-existing `test/style` failures (4 tests discovered in Iter 1)**: `TestFitContentOnMinAndMaxSizes`, `TestFlexItemDisplayIsBlockified/absolutely_positioned_child_is_no_item`, `TestFamilyDefaultsToSerif`, `TestPerSideBorderShorthand`.
2. **Perf (`PROJECT.md` / `internal/engine/style_diff.go`)**: Replace `reflect.DeepEqual` in `interactiveLayoutChanged` with `layoutStyleEqual` + pseudo object style refresh so paint-only pseudo-element changes (`:hover::before { color: ... }`) don't trigger full layout rebuilds.
3. **Perf (`PROJECT.md` / `internal/engine/refresh.go`)**: Audit `Session.Refresh`, `RefreshNode`, and scroll-only plan handling; implement incremental subtree/paint-only path where safe and measurable by `test/gate`.
4. **P1 (`GOOSIE-LIVE-001`)**: Verify whether `constructXHR` fix in `5e30779` resolved `straitstimes.com` / `zara.com` and inspect remaining `BLANK_OUTPUT` (`apnews.com`, `euronews.com`).
5. **P2 (`GOOSIE-GCSPSEUDO-001`)**: Inspect and close remaining `getComputedStyle(el, pseudoElement)` gaps against Chrome.
6. **P2 (`GOOSIE-SHORTHANDWIDE-001`)**: Fix remaining CSS-wide keywords in shorthands.
7. **P2 (`GOOSIE-CSSSTYLEDECLARATION-001` / `GOOSIE-CSSOMMUTATION-001`)**: Close CSSOM gaps measured against Chrome.
8. **P2 (`GOOSIE-STRUCTUREDCLONE-001`)**: Close remaining `structuredClone` gaps measured against Chrome.
9. **P2 (`GOOSIE-CONTROLWIDTH-001` / `GOOSIE-CONTROLINTERIOR-001`)**: Verify and close any remaining form-control parity gaps.
10. **Docs sync (`README.md`, `PROJECT.md`)**: Ensure `go.mod`, engine capabilities, and status match reality.

## Iteration Log

| Iter | Commit | Scope / ID | Root Cause | Delta Metrics |
| --- | --- | --- | --- | --- |
| 0 | `a04ec5c` | Boot | Baseline captured | archtest PASS, gate PASS, WarmScroll 9.94ms/0 alloc, ColdScrollBurst 15.30ms/83 alloc, open: 47 (P0:0 P1:3 P2:33 P3:11) |
| 1 | `4432537` | `GOOSIE-DECOLONGHAND-001` | `copyProperty` in `internal/style/style.go` omitted `text-decoration-line` and `text-underline-offset` for CSS-wide keywords; longhand & paint halves already existed & pass | Open defects 47→46 (P2: 33→32); `TestTextDecoration*` PASS (-race), `archtest` PASS (-race) |
| 2 | `7de961d` | `GOOSIE-IMAGEINPUT-001` | Registry drift: `input[type=image]` fetch, sizing, and paint already implemented and verified by engine/layout/paint test suites | Open defects 46→45 (P2: 32→31); `TestImageInput*` PASS across `test/engine`, `test/layout`, `test/paint` |
| 3 | `7100b8b` | `GOOSIE-COLLAPSE-001` | Table row/rowgroup/column `visibility: collapse` already implemented in `internal/layout/table.go` without dedicated layout test; added Chrome-verified regression tests | Open defects 45→44 (P3: 11→10); `TestTableVisibilityCollapse*` PASS, `archtest` PASS |
| 4 | `1c3801e` | `GOOSIE-CSSSTYLEDECLARATION-001` (4) | `inlineStyleDeclaration.Get` returned `""` for unknown properties while Chrome and `ruleStyleDeclaration.Get` return `undefined` (and `""` only for supported properties) | `TestCSSStyleDeclarationAbsentNamedReadsMatchChrome` + `Style|CSSOM` + `archtest` PASS |
| 5 | `f7faf6e` | `GOOSIE-SHORTHANDWIDE-001` (border*) | `specialWideHandling` returned `true` for `border`/`border-top`/`border-right`/`border-bottom`/`border-left`, bypassing `applyWideKeyword`, and `copyProperty` omitted those 5 cases | `TestBorderShorthandsWideKeywords` + all `TestBorder*` + `internal/style` + `archtest` PASS |
| 6 | `1ea8474` | `GOOSIE-SHORTHANDWIDE-001` (outline/logical border) | `copyProperty` in `internal/style/style.go` omitted `outline`, `outline-width`, `outline-style`, `outline-color`, `outline-offset`, `border-block`, and `border-inline` | `TestOutlineAndLogicalBorderWideKeywords` + `internal/style` + `archtest` PASS |
| 7 | `c016fcd` | Docs sync (`README.md`) | `README.md` listed Go 1.25 (vs `go.mod` Go 1.27), called engine static-only, and omitted `toolbar` from import chain | Synced `README.md` with `go.mod` and `PROJECT.md` |
| 8 | `a37067e` | `test/style` (4 stale assertions) | Updated 4 pre-existing assertions that drifted behind `67fc999`/`5e30779` and CSS Display 3 (`position: absolute` blockifies in Chrome) | Entire `test/style` suite: 4 FAIL → **0 FAIL** (PASS in 2.95s), `archtest` PASS |
| 9 | `29845c2` | `internal/engine/limits.go` (T7 geometry admission) | All 3 CSS geometry refusal branches (`float64-overflow`, `non-finite`, `magnitude > MaxGeometry`) silently `continue`d instead of returning an error | Flipped `TestDigitLeadingCustomPropertyRefusalMatrix` (24/24), `TestGeometryRefusalNamesEverything` (2/2), `TestHugeGeometryStillRefused`, `bounds/geometry`, `bounds/numeric_overflow` FAIL→PASS; `internal/engine` + `archtest` PASS |
| 10 | `5054fde` | `internal/engine/{paint,engine}.go` (CSSOM lazy flush) | `f820d63` deferred `cssomMutationChanged()` lazily for Wikipedia perf, so `EvaluateJS` and `PaintChecked` left pending CSSOM mutations unflushed | Flipped 3 tests FAIL→PASS: `TestAdoptedStyleSheetsAssignedAfterLoad`, `TestAdoptedStyleSheetsAssignedAfterLoadAppendToDocumentSheets`, `TestCSSOMMutationRepaintsWithoutAComputedStyleRead`; `internal/engine` + `archtest` PASS |
| 11 | `5845f7a` | `internal/engine/computed_style.go` (CSSOM relayout early-out) | `flushCSSOMStyles(true)` returned early when `cssomRevision` matched a prior `flushCSSOMStyles(false)` call even with `layoutDirty=true` | Flipped `TestCSSOMGeneratedImportUsesCSSFetchAndCSPGuards` (allowed+blocked) FAIL→PASS; `internal/engine` + `archtest` PASS |
| 12 | `0d385ca` | `internal/dom/node.go` (stylesheet attr seq) | `SetAttribute`, `SetAttributeNSNull`, and `RemoveAttribute` never called `MarkStylesheetDirty()` for `<link>`/`<style>` attribute changes (`disabled`/`rel`/`href`/`media`/`type`), leaving `cssom_overlay` cache stale | `internal/dom` + `internal/engine` + `archtest` PASS; `TestLinkDisabledToggleAfterLoadUnapplies` still fails downstream (logged) |
| 13 | `9ef5836` | `test/layout/height_percent_test.go` | `TestPercentageHeightWithAutoParentIsAuto` omitted `<!doctype html>`, running in quirks mode where Chrome resolves `height:100%` to `800px` instead of content height (`18px` in standards mode) | All 3 `TestPercentage*` tests PASS |
| 14 | `ff4839c` | `test/engine/{glyphmetrics,external_script}_test.go` | Reconciled 2 stale expectations: `FontSlot` defaults (`67fc999`) and `defer,DOMContentLoaded,timeout` startup order (`docs/wpt-known-tradeoffs.md`) | Both tests FAIL → **PASS** |
| 15 | `88d8426` | `test/paint/scroll_layer_alignment_test.go` | `findCardRectAndGlyph` captured the first `CmdText` in the whole display list (`NormalBox`) instead of waiting for `hasFill` (`FixedBar`) | `TestPositionFixedStaysPinnedToViewportScroll` + all 5 scroll paint tests **PASS** |
| 16 | `f7aed87` | `internal/layout/inline.go` (form control baseline) | Text `<input>` hit `objectBaseline`, setting `below=0` and adding an extra 4px strut (`30px` vs Chrome's `26px`) | `TestLoneControlDoesNotGainTheStrutAgain` + all `TestAtomicOnlyLine*` + `internal/layout` + `archtest` **PASS** |
| 17 | `d897859` | `internal/layout/block.go` (flex auto min-width) | `layoutFlexRow` never capped automatic minimum width (`MinWidthAuto`) by `max-width` per CSS Flexbox §4.5 (`48px` vs Chrome's `40px`) | `TestFlexMeasuredItemHonorsMaxWidth` + `TestFlexMeasuredItemHonorsMinWidth` + `internal/layout` + `archtest` **PASS** |
| 18 | `8353443` | `test/layout/flex_measured_minwidth_test.go` | `TestFlexColumnDeclaredBasisWinsOverMeasure` omitted `min-height: 0`; Chrome returns `18px` (content min) without it and `10px` with it | `TestFlexColumnDeclaredBasisWinsOverMeasure` FAIL → **PASS** |
| 19 | `e6f994c` | `internal/layout/block.go` (`layoutFlexColumn`) | `minAutoMain` clamp loop ran only in `else if free > 0` and `else`, skipping `if free < 0` (`main.H=0` vs Chrome's `72px`) | **Entire `test/layout` suite: 0 FAIL** (0.92s), `internal/layout` + `archtest` **PASS** |
| 20 | `50ebd85` | `internal/paint/builder_box.go` (`isCleanFadedGroup`) | `isCleanFadedGroup` rejected `z-index: auto` positioned descendants (`ok == true` from `zIndexOf`), breaking isolated opacity groups (`Groups() = 0`) | `TestTwoChildrenOneContainerGroup` + all 13 group/opacity/z-index paint tests + `internal/paint` + `archtest` **PASS** |
| 21 | `e0da0e9` | `internal/style/style.go` (`input[type=color]`) | UA rule set `border: 1px solid #767676` instead of `border: 1px solid` (`currentcolor` = `rgb(0,0,0)` in Chrome) | `TestUAControlBorderStylesReachTheDisplayList` (`test/paint`) + `TestUAControlBevelPixelsAndSolidColorInput` (`test/raster`) + `archtest` **PASS** |
| 22 | `40ae09c` | `internal/paint/listbox.go` (popup z-order) | `paintSelectListBox` emitted commands with empty `ZPath`, so `SortStable` sorted open `<select>` popups behind `position: absolute` / `z-index` elements | `TestOpenListboxPaintsOneRowPerOptionInOrder` + all 12 listbox paint tests + `internal/paint` + `archtest` **PASS** |
| 23 | `c7a8849` | `test/paint/inline_background_repaint_test.go` | `19cc050` intentionally skips blank whitespace `CmdText` runs, so `one two three four` emits 4 `CmdText` commands instead of 7 | **Entire `test/paint` suite: 0 FAIL** (31.12s), `archtest` **PASS** |
| 24 | `11e5e45` | `internal/engine/computed_style.go` (`styleValuesFrom`) | `styleValuesFrom` omitted `width`/`height` when `!hasBox` and auto, so `computedStyleObject` defined no live accessors for `getComputedStyle(el).width/height` | `TestGetComputedStyleReportsTheSessionsOwnResolve` + `TestCSSOMMutationsReachComputedStyleLayoutAndPaintInOneTask` (12/12) + `internal/engine` + `archtest` **PASS** |
| 25 | `43d2d19` | `test/{js,engine}` (iframe browsing context) | `eventDOM()` used `&dom.Document{}` (`Type=0`, `IsConnected()=false`) and 5 tests read `frame.contentWindow` before appending/queuing the `<iframe>` (contrary to Chrome/WHATWG HTML) | Flipped **12 iframe tests FAIL → PASS** across `test/js` (11) & `test/engine` (1); `archtest` **PASS** |
| 26 | `23cd378` | `internal/js/{iframe,shadow_dom}.go` | `iframe.go` bound parent `vm.Get("eval")` onto `win` instead of delegating to `child` runtime, and `jsAttachShadow` still read obsolete `registry` option | **Entire `test/js` suite: 0 FAIL** (56.82s), `internal/js` + `archtest` **PASS** |
| 27 | `9c20664` | `internal/engine/engine.go` (`stylesheetDOMSignature`) | `cur.HasAttribute("disabled")` was hashed in `case "meta":` instead of `case "link":` / `case "style":`, so toggling `disabled` on `<link>` did not trigger stylesheet recollection | `TestLinkDisabledToggleAfterLoadUnapplies` + `TestLinkMediaChangeAfterLoadUnapplies` + `archtest` **PASS** |
| 28 | `d2a6bf2` | `internal/engine/animation_style.go` (`refreshPaintOnlyAnimationStyles`) | Compared animated style against base `cs` (`FixedCB: false`) instead of current arena style (`FixedCB: true`) and rejected still-active `layoutAnimated` entries, forcing a full `Reflow` on every transform animation tick | `TestTransformAnimationTickSkipsLayout` (`LayoutBuilds = 1`) + `archtest` **PASS** |
| 29 | `870d596` | `internal/engine/{engine,cssom_view}.go` (`attachArenaImagesLocked`) | `refreshLayoutForCSSOMRead` committed a new layout arena and cleared `layoutDirty` without attaching decoded `s.bgImages`/`s.images`/`s.masks`/`s.borderImages`, so CSSOM-fetched images disappeared before paint | `TestCSSOMGeneratedURLFetchPaintsInTheSameTask` + all `TestCSSOM*` + `archtest` **PASS** |
| 30 | `f523cb4` | `test/engine/computed_style_render_test.go` | `visiblePaintText` collects `CmdText.Glyphs` directly, and `19cc050` intentionally skips blank-only whitespace runs, so `SERVER TEXT` emits `SERVERTEXT` etc. | `TestLifecycleRevealRepaintsTheDocument` + `TestLifecycleHideRemovesFromTheRender` + all `TestLifecycle*` + `archtest` **PASS** |
| 31 | `38b92be` | `test/engine/shadow_dom_test.go` | `paintedText` collects `CmdText.Glyphs` directly, and `19cc050` skips blank-only whitespace runs (`ShadowLabelLightChildOutsideText`) | `TestShadowDOMAndCustomElementLifecycleStayScoped` + `archtest` **PASS** |
| 32 | `fcb8057` | `test/engine/interaction_e2e_test.go` | `textRunesIn` collects `CmdText.Glyphs` directly, and `19cc050` skips blank-only whitespace runs (`live text` → `livetext`) | `TestTextareaLiveValuePaintsWithoutChangingDefaultText` + `archtest` **PASS** |
| 33 | `9bd1ed5` | `internal/layout/baseline.go` (`objectBaseline`) | `DisplayInlineBlock` skipped `flagAnonymous` block wrappers around direct text next to a float, falling back to `BorderH()` (`62px`) and adding `5.2px` strut descent below `#ib` | `TestLayoutParityWithChromium` (9/9 incl. `float-containment-001.html`) + `test/layout` + `internal/layout` + `archtest` **PASS** |
| 34 | `bf98fdd` | `internal/engine/limits.go`, `test/engine/{bounds,css_geometry_admission}_test.go` | `limits.go` didn't enforce `MaxFontSize` px at CSS admission, `bounds_test.go` still used old `513px` / `1200000px` (clamped by `1<<19`), and `TestOversizedAppliedLengthIsRefused` included unitless `width:8e8` (ignored per CSS spec & exempt in same file) | **Entire `test/engine` suite: 0 FAIL** (61.10s), `archtest` **PASS** |
| 35 | `12ddef1` | `internal/engine/limits.go` (`geometryRefusalError`) | `geometryRefusalError` formatted `limit %d` without `CSS pixels`, failing `TestGoosieGeometryRefusalLineIsWellFormed` | **Entire `test/entrypoints` suite: 0 FAIL** (44.72s) + `TestGeometryRefusalNamesEverything` + `archtest` **PASS** |
| 36 | `0dc118a` | `internal/engine/{engine,events,media}.go` | `ClickAt`, `SetUserActivation`, and keyboard dispatch methods touched `s.jsRT` / `dom.DispatchEvent` without `lifecycleMu.RLock()` + `jsMu.Lock()`, racing with `EvaluateJS` (`panic: ekuma: VM is unusable`) | `TestDevLoopInteractionOracle` `-race -count=5` + `internal/engine` `-race` + `archtest` **PASS** |
| 37 | `d52903e` | `cmd/goosie/interaction.go`, `internal/engine/{cssom_view,paint}.go`, `internal/js/{js,cssom_view}.go` | `focusClick` passed empty damage (`19/36` tiles); `revealNodeNearest` + `effectiveScrollBehavior` forced style/layout flushes during typing; `PaintChecked` ran `flushCSSOMStyles(true)` even when `CanDeferControlEditReflow()` deferred reflow to `PumpJS` | `TestInputInteractionTileWork` (1/9, 2/36 tiles) + `TestInputInteractionTileReflow` + `internal/engine` + `internal/js` + `archtest` **PASS** |
| 38 | `dc98b01` | `test/css/url_paren_test.go` | `ParseBorderImageSource` added CSS `<image>` gradient support in `5e30779`, leaving `TestParseBorderImageSourceURLParen/gradient` expecting `""` instead of `"linear-gradient(red, blue)"` | `TestParseBorderImageSourceURLParen` (20/20) + `archtest` **PASS** |
| 39 | `2c1b4e7` | `internal/css/selector.go` (`validPseudoElement`) | `validPseudoElement` listed `view-transition` but omitted the parameterized View Transitions L1 pseudo-elements (`view-transition-group`, `view-transition-image-pair`, `view-transition-old`, `view-transition-new`) | `TestParameterizedPseudoElement` + `TestPseudoElementNameCanonicalisesTheResolvedFamily` + `internal/css` + `archtest` **PASS** |
| 40 | `5f86823` | `internal/css/font_values.go` (`quotedFontFamily`) | `quotedFontFamily` rejected unterminated quoted strings at EOF (without unescaped newlines), causing `FontFamilyList` to drop `font-family:"x;` at EOF contrary to CSS Syntax L3 §4.3.5 | All 8 `bad_string_test.go` tests + `internal/css` + `archtest` **PASS** |
| 41 | `1d19861` | `internal/css/selector.go` (`splitSelectorListExact`, `parseCondition`, `parseAttrValueAndModifier`, `validAttrCondition`, `quotedAttrEnd`) | Unclosed quoted attribute selector values at EOF (`[data-x="\"]`, `[data-x="a]`) were rejected by `splitSelectorListExact`, `attrConditionEnd`, and `parseAttrValueAndModifier` instead of auto-closing at EOF per CSS Syntax L3 §4.3.5/§5.4.6 | **Entire `test/css` suite: 0 FAIL** (0.02s) + `internal/css` + `archtest` **PASS** |
| 42 | `a370da9` | `cmd/goosie/journey_p2_forms_test.go` (`TestJourneyUserInvalidOnTabAway`) | Test focused an untouched required `<input type="email">` and pressed Tab without editing it; per WHATWG HTML §4.16.17 & Chrome, `:user-invalid` requires user edit (`ValueChangedByUser`) or form submission before blur | **Entire `cmd/goosie` suite: 0 FAIL** (46.25s) + `test/surface` (0.26s) **PASS** |
| 43 | pending | `internal/engine/style_diff.go`, `internal/layout/arena.go`, `test/engine/hover_test.go` | `interactiveLayoutChanged` used `reflect.DeepEqual` for pseudo-element styles instead of `layoutStyleEqual`, and `RefreshPlaceholderStyles` didn't refresh `FirstLineStyles` or `BoxKindPseudoFirstLetter` objects | `TestHoverPaintOnlyPseudoSkipsLayout` (`LayoutBuilds = 0`) + `-race` (`internal/engine`, `internal/layout`, `archtest`) **PASS** |

## Blocked / Deferred

- **T8-G5 native macOS CUA signoff**: Requires a human on macOS with display (outside Linux headless VM).
- **WPT live checkout**: Not pre-cloned in VM; will inspect/run `test/wpt` unit tests and check if network/clone is available when working WPT tasks.
