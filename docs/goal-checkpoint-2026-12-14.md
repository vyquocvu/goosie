# Goal checkpoint 2026-12-14 (T8 track)

## Status 2026-12-15 (candidate 8c686d8c)
- T0-T7 closed on 8c686d8c; release-gate PASS; qc PASS; T8 plan --strict-commits exit 0. T8-G5/G6 remain external/human.
- Euronews RESOLVED (content renders, ink 48.77% vs 0% before) via three engine fixes: (1) URLSearchParams spec iterators + ordered parsing (checker no longer throws); (2) Promise.prototype.then/catch/finally installed on prototype (goosie custom Promise only set per-instance methods; Preact in Didomi SDK crashed on Promise.prototype.then.bind -> SDK onerror -> never ready -> Geoedge blocked -> OptiDigital degraded load of grumi-ip without window.grumi -> integrity modal); (3) post-load document.write executes written inline scripts (writeAfterParsing path never ran them).
- Remaining euronews issue: perf - screenshot takes ~114s (live-parity labels GOOSIE_TIMEOUT at 120s) due to per-frame full restyle/reflow churn from JS mutations rejecting the incremental path. Content correct; NOT_SETTLED/perf work remains for the group.
- DOM admission fuzz fix: adoption-agency clones + five comment sites gated by allowNode (51>50 nodes). Screenshot drain (15s) on partial-stop exit; PumpJS restyle throttle capped at 100ms deferral.

Baseline: HEAD 5b5a4a9d; 56 uncommitted changes preserved (no commit/push/reset).
T0-T7 closed on 72480f99 per docs/standards/status.json; T8 unmeasured (needs human CUA native signature T8-G5).

## Done this session
- P0 TestNativeEndToEndLeavesNothingBehind: root cause shared-TMPDIR glob matched foreign goosie-media-* dirs. Reproduced 3/4 FAIL under 4-way concurrent runs. Fix in test/engine/media_native_test.go: private t.TempDir() + t.Setenv TMPDIR before session. After: 6/6 concurrent PASS, full test/engine PASS.
- Regression: vet clean (engine/js/layout/style/raster/paint/cmd-goosie/test-engine); archtest PASS; internal/js,layout,style,raster,paint,engine PASS; test/style,layout,js PASS; test/gate PASS (22.7s); race PASS (engine/js/layout/raster).
- P1 parity (isolated, fresh binary): 148/148 PASS, avg 97.11%, 0 errors, known_gaps=[] validated (drop-cap fixture passes without gap entry). Report: opencode tmp parity-report.json.
- live-parity + parity selftests PASS.

## Blockers / human-only (T8)
- T8-G5 native CUA signature by a real human on the release commit.
- Full native suite must run on disposable runner (clipboard side effects), not this host.
- No commit/push without permission; verification launcher task/pr not run because no commit requested.

## Next
- Live-parity real-site results -> fix root causes in engine (no per-site hardcoding).
- Perf: measure startup/navigation/scroll before+after any change (P3 evidence required).
- Re-run standards gates T0-T7 on final candidate commit before claiming T8 readiness.

## P2 live-parity (news-vn 18 sites, old binary)
- laodong.vn blank in sweep; direct repro renders but `raster-stall`, 40s, RSS 3.03GB, exit 0.
- Stack dump (SIGQUIT at 18s): single layout goroutine runnable in demandOfRun -> Fonts.RuneLineMetrics -> FaceForRune -> HasGlyph -> sfnt GlyphAdvance, repeatedly through flex probe passes.
- Root causes: (1) demandOfRun probed RuneLineMetrics per rune occurrence; (2) Fonts.FaceForRune had no memoization - every probe rescanned slot+fallback faces via sfnt; (3) engine.Refresh/RefreshNode never set Arena.Metrics (nil -> 0.8/0.2/1.2 fallback heights) and cssom_view used raw uncached metrics.
- Fix: distinct-rune dedup in demandOfRun (VS16 rule preserved); Fonts.runeFaces cache (invalidated on AddFallback/Register/SetFallbackCandidates/lazy-retain, capped 8192); Refresh sets newCachedMetrics.
- After (first laodong run): 8.9s, RSS 327MB, no raster-stall. Later runs vary 16-85s by network/timers + background sweep contention; settle reason varies (deadline/frame-ceiling). Parity suite unchanged: 148/148, 97.11%.
- Remaining sweep (82 sites, old binary baseline) running in background; logs/artifacts under opencode tmp live-sweep.log / live-artifacts-all.

## Live-parity full sweep (82 sites, baseline binary)
Totals: UNFLAGGED 30, NOT_SETTLED 15, MISSING_REGIONS 9, REFUSED_BY_SOURCE 7, LOW_COVERAGE 5, CHROMIUM_FETCH_FAILED 10, ADMISSION_CAPPED 3, GOOSIE_TIMEOUT 2, BLANK_OUTPUT 1 (zara bot-wall).
External/not-Goosie: CHROMIUM_FETCH_FAILED 10, REFUSED_BY_SOURCE 7 (401/403/404), inkG>>inkC rows are Chromium bot-walls (react.dev, newegg, w3.org TR, validator).

## ADMISSION_CAPPED group (ebay, walmart, france24) - BLOCKER after 3 fix rounds
- ebay/walmart: `layout object N geometry … <= 2097152` with Y≈2.6-3.0M on in-flow objects; france24: tile metadata limit (same family, extent huge post-positioning).
- DIAG evidence: shiftSubtree accumulates ~10-53k dy repeatedly on same subtrees across flex/grid probe passes (probeCrossW, blockIntoMeasureHV, grid sizing at provisional origins); some final placements assign item Y directly (flex-row 1519/1564) without shifting descendants, and BorderH>0 skip paths (flex-row ~1287) reuse stale subtrees. Net: Y grows ~258× container-cross.
- Fixes landed: (1) flex-row spare alignment shifts made idempotent (dy = targetY - it.Y) in block.go; (2) validateArena split - pre-positioning validation skips absolute/fixed geometry (their Y is provisional until Positioning), final validation stays strict; (3) admission errors now include tag/geometry/ancestry/style for diagnosis.
- Still failing after these (object Y≈2.62M ebay). Next step needs a dedicated layout investigation: snapshot/restore subtree positions around probe passes, or shift-descendants at every direct Y assignment in flex-row final placement (measured branch double-shift risk - needs careful parity-gated rollout). Do not weaken limits.
- euronews NOT_SETTLED: blank after deadline; gate mode shows ~37s/frame mean (p50 40s) over 120 frames, docHeight 23346 - same probe-multiplication perf family.
- NOT_SETTLED fast group (nasa/noaa/rust/w3/caniuse ~3-9s, frame-ceiling, ink≈Chromium): 120-frame ceiling exhausted by perpetual timers/animations; render itself is fine - screenshot settle criteria issue, lower priority.

## Tests after this batch
Parity 148/148 avg 97.11% (unchanged); internal/layout + internal/engine PASS; gate suite PASS earlier.

## ADMISSION_CAPPED resolved (snapshot/restore around probes)
- Root cause: pure measurement probes (probeCrossW, blockMaxContentW) laid out subtrees at probe origins and left accumulated positions behind; nested flex/grid final placements then shifted on top of probe leftovers.
- Fix: saveSubtreePositions/restoreSubtreePositions in internal/layout/block.go - snapshot subtree X/Y/StaticX/StaticY at probe entry, restore at exit (sizes kept). Callers of these probes only consume measured widths or relayout.
- After: https://www.walmart.com/ rc=1 -> rc=0 ink 62.18% (7s); https://www.ebay.com/ rc=1 -> rc=0 ink 98.73% (83s, deadline settle); https://www.france24.com/en/ rc=1 tile-limit -> rc=0 ink 21.96% (15s). Parity unchanged 148/148 97.11%; layout/engine/test-layout/test-engine/gate PASS.
- euronews still blank+deadline (82s, ink 0.0%) with fixed binary - separate per-frame-cost issue (~37s/frame in gate mode), not the accumulation bug.
- euronews deep-dive: tiles rasterize+MarkValid fine (501 in 40s, no drops after first foreign batch); pseudo resolve ~150ms × ~2/s (full restyle per PumpJS because JS mutations reject the incremental path). Fixed real bug: scriptFetcher used one 6s ctx from navigation start, so late module scripts (consentGate.js) failed fetch after deadline - now per-fetch 6s timeout in cmd/goosie/document_loader.go (module error gone). Screenshot still white: headless no-JS render paints content, so JS-driven consent-gate state + per-frame full restyle/reflow churn (~2s/frame) keeps viewport blank/unsettled. Systemic fix needed: incremental restyle when tree inputs change in subtrees (ResolveInteractiveStates rejects when inputs differ), or throttle full restyles. Parity unchanged 148/148.
- Module graph parallel prefetch (internal/engine/module_script.go): singleflight fetch cache + bounded (8) concurrent prefetch of each record's imports in loadGraph, admission-capped (never fetches beyond maxModuleScripts slots; sequential admission checks unchanged). Euronews module graph now loads with zero script errors (was fetch-budget-exhausted). Engine module tests + race PASS (test fetch stubs made mutex-safe).
- PumpJS restyle throttle (internal/engine/engine.go): if last RestyleAndReflow took >50ms, defer next restyle (via focusStylePending) when <250ms since it started, returning stale repaint instead. Engine tests PASS, parity unchanged. Euronews screenshot STILL white+deadline: headless renders content with/without 10s JS pump, so remaining blocker is JS consent/adblock-wall state in full browser mode (Didomi/adBlockRecovery features in page config), not paint/raster/module loading. Needs dedicated investigation (computed visibility of body/main after JS settle) - not a throttle-fixable issue.
- Euronews root cause FOUND (diag-eval, since removed): body computed visibility visible/1, but a fixed inset-0 IFRAME (z=2147483647) from report.error-report.com/modal covers viewport and paints white. Its error param decodes to "Integrity check failed: JSON.parse. Phase: json-parse" from GeoEdge RUM (rumcdn.geoedge.be/grumi-ip.js): it does JSON.parse(JSON.stringify(window.grumi)) and window.grumi is undefined in goosie (verified: typeof undefined; manual assignment+roundtrip works). Euronews' giant bot-UA regex matches empty string at index 0 in BOTH V8/Node and goosie, so Geoedge/OptiDigital features self-disable and never set window.grumi; grumi-ip.js still loads in goosie via a generic feature loader and fails integrity -> modal. In Chromium reference no modal (script not loaded or passes). Open question: which loader path loads grumi-ip.js in goosie despite bot-disable, and why Chromium differs - needs feature-loader tracing. Not a paint/raster bug.
- Sweep #2 complete (100 sites): UNFLAGGED 32, NOT_SETTLED 30, MISSING_REGIONS 11, LOW_COVERAGE 7, GOOSIE_TIMEOUT 4, CHROMIUM_FETCH_FAILED 5, REFUSED_BY_SOURCE 7, BLANK_OUTPUT 2, STRUCTURE_MISSING 2. Admission-capped group fixed (france24 UNFLAGGED; ebay/walmart render). Deadline-cap experiment REVERTED: capping extension at deadline+2*stallBudget blanked slow-boot pages (dantri ink 634848->768, viwiki ->0) by exiting before first paint; restored 3*deadline extension - dantri re-verified rendering (ink 26.67%). Euronews screenshot ~114s stands (deadline semantics + JS churn), under live-parity 120s limit for screenshot but structure-mode gate (120 frames) times out.
- Tile-stable settle experiment (2026-12-16): exit screenshot drive after 30 frames with no tile-count change and no JS progress. Measured euronews 122s (no improvement vs 114s baseline - JS mutations reset stability too often), dantri/viwiki content preserved. Reverted: no measured benefit, added exit-path risk. NOTE: working tree also contains unrelated uncommitted changes by another hand (WithMediaTempDir engine option superseding the TMPDIR test fix, letter-spacing width adjustments in estimateTextWidth/measureWord) - left untouched.
- Perf measurements (euronews, 6.4k elements): ResolveViewport ~95ms, ResolvePseudoElements ~70ms, Reflow ~65ms, restyle+reflow ~230ms/PumpJS. Pseudo bucketing by pseudo-name measured ~10% and was reverted (not worth a candidate cycle). Screenshot wall time dominated by drive deadline semantics (25s extended to 75s by progressRecent while JS keeps progressing, +15s drain), not raw frame cost. NASA spot-check: NOT_SETTLED -> UNFLAGGED (inkG 1082284 vs inkC 1038248, 8.28s).
- Next perf step if pursued: subtree/incremental restyle keyed on JS mutation roots (Invalidation currently records DOMMutation with objectID 0, discarding locality).
- Subtree incremental restyle TRIED AND REVERTED (2026-12-15): implemented ResolveSubtreeStyles (snapshot-diff roots + following-sibling sensitivity + :has ancestors, 50% bail) wired into RestyleAndReflow, with unit test matching full resolve. Euronews screenshot regressed from 114s to >600s (killed): per-frame capture+diff overhead plus frequent bail-to-full (ad mutations are broad, roots cover >50%) made it strictly slower. Reverted to candidate 8c686d8c code; parity re-verified 148/148 @97.11%. Future attempt needs mutation-locality data first (JS mutation roots are broad on euronews) and must avoid paying capture cost when bail is likely.

## Gamma glyph LUT + Skia spike outcome (2026-12-17)
- Kept: coverage LUT in renderGlyph (1-(1-c)^1.4, contrast 1.1) + re-recorded render goldens. Minimal fixture text-region match 87.19 -> 88.16; full parity 148/148 avg 97.11 -> 97.16. Code candidate 92ae9005.
- Reverted spike: HintingFull in internal/raster/fonts.go minimal fixture 88.16 -> 77.82 (mae 12.34 -> 33.9); dilation/gamma sweeps also worse. Remaining gap likely fractional glyph positioning vs integer-origin rasterizer, not pointwise AA. Full Skia-style rasterizer parked pending that architecture.
- Euronews with gamma: renders, ink 47.32%, ~120s deadline-bound screenshot (drive deadline semantics, not raster cost).
- Standards: T0-T7 re-closed at 92ae9005 (docs commit 5da91402); T1 first run failed only on a GitHub-429-corrupted WPT tarball, clean re-download passed. Release-gate PASS, test/qc PASS, journeys PASS, plan T8 --strict-commits exit 0.
- T8-G5 (human native CUA sign-off on exact candidate) and T8-G6 (nightly quiet-host) remain outstanding; T8 not claimed. No push.

## Worst-fixture diagnosis: typography/04-text-align (90.48%)
- Rendered goosie vs Chromium (800x600): match reproduces 90.48%. Border boxes align x=20..443 both; box tops drift +2,+3,+4,+5px cumulatively (Chromium lower). Line pitch identical 18px; glyph rows 1px taller in Chromium, shifted down 1-2px.
- Global dy shift test: dy=+3 -> 92.94% (from 90.48), dy=-1 -> 89.89: cumulative fractional-offset drift is the dominant term, not per-fixture CSS bugs. Same architectural root as fractional glyph positioning (integer layout/glyph origins in Goosie vs Blink LayoutUnit fractions).
- Fonts: Chromium 'Times'/'Times New Roman' canvas widths identical (19.555px for "Ag" @16px) - not a font substitution bug; Goosie loads system Times New Roman.ttf.
- Decision: no code change. Fractional layout is a cross-cutting arena change (prior fractional/ceiling line-metrics experiment reverted); expected average gain ~+0.02 does not justify regression risk. Revisit only as dedicated architecture project with full-parity gating.
- Live spot checks on gamma binary (goosie-parity8): nasa.gov UNFLAGGED, caniuse.com/css-grid UNFLAGGED (rerender stable). Old sweep2 reports were lost in tmp wipe; full re-sweep deferred.

## Fractional X-phase glyph spike (2026-12-17) - REVERTED (neutral)
- Probe: x/image Face.Glyph at fractional dot (dx=16/32/48 = .25/.5/.75px) shapes mask within same integer bounds; dr widens only at .75 fringe. Existing renderGlyph copy logic handles it.
- Spike: paint.GlyphRun.Phase (pen>>4)&3 with X=pen>>6 floor; Fonts.GlyphPhase per-faceEntry cache (renderGlyphDot); GlyphAtlas.GetPhase keyed by phase; tile.drawText phased fetch. Vertical/rot paths untouched.
- Minimal fixture: 88.16 -> 88.57 match, MAE 12.34 -> 11.44 (real glyph-shape gain).
- Full parity: 148/148, 97.16 -> 97.17 (+0.01, noise); per-fixture deltas within +/-0.21; text-align fixture +0.03 (its diff is Y-drift, unaffected). Goldens fail as expected for any glyph change.
- Decision: REVERTED all 5 files (107 insertions). +0.01 average does not justify golden re-record churn + unbounded per-face phase cache. Y-phase cannot be recovered at paint time because layout rects are already integer-rounded upstream; both axes need fractional layout. Race + raster/paint tests passed before revert.
- Candidate remains 92ae9005; tree clean after revert.

## Full live sweep on candidate 92ae9005 (2026-12-17)
- Ran 100-site corpus with binary built from HEAD 57da9e86 (docs commit on candidate 92ae9005, clean tree at start). Report: opencode tmp live-sweep-92ae/2026-12-17T1022Z-57da9e86.json.
- Counts: UNFLAGGED 30, NOT_SETTLED 28, MISSING_REGIONS 12, LOW_COVERAGE 8, CHROMIUM_FETCH_FAILED 8, REFUSED_BY_SOURCE 7, GOOSIE_TIMEOUT 4, STRUCTURE_MISSING 2, BLANK_OUTPUT 1. 79/100 scored, floor met.
- NOT_SETTLED split: 23 have coverage >=0.5 (render fine; reasons frame-ceiling 13, deadline 8, raster-stall 3, 4 over-deadline) -> settle-criteria group. 5 have real low coverage: walmart 0.083, thanhnien 0.231, nld 0.25, plo 0.264, tuoitre 0.423.
- tuoitre investigation: Chromium colorful ink 546k vs goosie 95k - missing media sections, no vertical shift (best corr at shift 0). Page is JS-built (only 18 static <img>); isolated CDN images DO render in full browser (6400 ink px fixture). goosie-headless binary never wires image fetching - minimal-fixture test through it is invalid for images.
- Asset-wait experiment (count in-flight deferred image/font loads in steadyDriver, extend ceiling +64 after they finish): tuoitre 29.6s -> 33.8s, coverage 0.405 -> 0.408, same NOT_SETTLED. REVERTED (latency regression, no content gain).
- Remaining root-cause leads: JS-built sections not materializing on tuoitre-family; per-site JS error classes (nytimes "object is not iterable", admicro Arf.min.js, apple, reddit, straitstimes). Each needs runtime tracing; no shared fix confirmed yet.
- Follow-ups: nytimes HTML is bot-walled (771B) -> needs in-browser tracing, not curl. w3.org/TR/selectors-4 (LOW_COVERAGE 0.22, docHeight 82k): Goosie ink spans full 1280 width while Chromium confines content to x192..1087 (centered max-width container); Goosie total ink is ~10x Chromium's darkness mass and pct_exact is 91.3 -> layout-width divergence, not paint loss. tuoitre Arf.min.js TypeError is not reproduced as an uncaught page error in Chromium's first 5s, but Chromium also logs 7 console errors there, so error presence alone does not explain the missing sections.
- w3.org/TR/selectors-4 follow-up: basic `body{max-width:50em;margin:0 auto}` WORKS in Goosie (dump-layout: max-width 30em at 800 viewport -> body X=123 W=480, symmetric margins). The divergence is page-specific: Goosie paints dense ink in nearly every first-viewport row (x0..892) while Chromium's first viewport is sparse (53/200 ink rows at y200-400, 0 at y400-700, x192..1087) - different vertical content ordering, not a max-width failure. W3C boilerplate arrives via @import chain (W3C-WD -> base.css, 42KB); Goosie's expandCSSImports covers linked sheets, so import loss is not assumed. Remaining unknown needs visual inspection of the two captures.

## Backlog status at 2026-12-17 (end of achievable batch)
- Closed this session: T0-T7 re-verified on candidate 92ae9005 (docs 5da91402); full live sweep run and reported (b43c5a4c, a4b521f6); gamma glyph LUT (+0.05 parity, goldens re-recorded); Skia/fractional-phase/X-phase spikes measured and reverted (neutral); asset-wait driver experiment reverted (29.6->33.8s); w3.org width divergence localized to page-specific ordering, not max-width (85f02fc6).
- Parity: 148/148, 97.16% (target >=99% unmet; remaining gap is layout/glyph subpixel architecture, not pointwise AA).
- Live sweep: UNFLAGGED 30, NOT_SETTLED 28, MISSING_REGIONS 12, LOW_COVERAGE 8, CHROMIUM_FETCH_FAILED 8, REFUSED 7, GOOSIE_TIMEOUT 4, STRUCTURE_MISSING 2, BLANK_OUTPUT 1.
- Blocked, not engine-fixable in this session: T8-G5 needs a human native CUA sign-off on the exact candidate; T8-G6 needs nightly quiet-host evidence; per-site live failures need visual capture diffing or in-browser runtime tracing (nytimes is bot-walled); >=99% parity needs fractional layout as a dedicated architecture project.
- Do not claim T8 complete. Candidate 92ae9005, docs tip 85f02fc6, nothing pushed.

## P3 win: layout-style comparison without key boxing (2026-12-17)
- Profile (mem, test/engine BenchmarkMutationRestyle/gate_scroll 4x): sameLayoutStyles 352MB alloc_space, inheritStyle 336MB, computeStyle 212MB. Cause: layoutStyleKey (~3.6KB) boxed into reflect.DeepEqual per node twice.
- Fix: split reference fields (ContentParts, counter maps, Quotes, Animations, six DeferredLength) out of the key into layoutStyleRefs; scalar key now compares with == (zero alloc, exact), refs compared by DeepEqual only when scalars match (skipped when both empty). Code commit 5a75d9eb.
- BenchmarkMutationRestyle before -> after (4x, M1 Pro):
  gate_scroll 105.16ms/op 136.5MB 152758 allocs -> 74.68ms/op 105.8MB 152757 allocs (-29.0% time, -22.5% bytes)
  plain_rows  22.09ms/op  28.5MB  31296 allocs -> 15.21ms/op  20.8MB  31296 allocs (-31.1% time, -27.0% bytes)
- Parity 148/148 avg 97.163 unchanged (report parity-report-layouteq.json). internal/engine (incl -race), test/engine, internal/style, gate suite PASS. gofmt-clean.
- T0-T7 re-run at 5a75d9eb required (new code commit); results in tiers-5a75d9eb.log.

## P0 fix: CSS pseudo-class precompile hang (2026-12-17)
- Found by T7 fuzzing at 5a75d9eb: FuzzParseStylesheet seed hangs >600s (unbalanced `:not(` args re-parse into themselves via precompile -> ParseSelector -> parseCondition -> precompile, growing pseudo text each level).
- Fix (commit 69c8113c): selBudget threaded through parseSelector/parseCondition/precompile and validation helpers; charges parsed bytes (cap 1MB) and nesting depth (cap 32), no globals. Regression seed committed at test/css/testdata/fuzz/FuzzParseStylesheet/a0299e123bc156bd.
- Before: >600s hang (killed). After: 0.468s. 60s fuzz run PASS; internal/css + test/css PASS; parity 148/148 avg 97.16 unchanged.

## Browser-feature batch: WebIDL collection iterability (2026-12-17)
- Probed goosie vs Chromium for standard collection interfaces. Fixed to match Chromium exactly: NamedNodeMap (attrs) got Symbol.iterator only (commit 989093b9); DOMRectList (getClientRects) got Symbol.iterator only; DataTransferItemList.items got Symbol.iterator only; FontFaceSet (document.fonts) got full setlike surface - Symbol.iterator === values, keys, entries, forEach, size accessor (commit 39c6b5e4).
- Tests: test/js/iterable_collections_test.go (29 sub-cases). internal/js, test/js, archtest PASS; parity 148/148 avg 97.163 unchanged.
- Already conformant, no change: NodeList, HTMLCollection, DOMTokenList, FormData, Headers, URLSearchParams, StyleSheetList, CSSRuleList, HTMLFormControlsCollection, HTMLOptionsCollection, FileList.
- Backlog next features: FontFace constructor absent (needs woff2 decoder for real loading - repo has none; most sites serve woff2, so CSS @font-face is also woff2-limited); getComputedStyle indexed enumeration verified only in engine-wired runtime (unit runtime has no computed-style provider, so the earlier 0-vs-384 probe was a test artifact, not a gap).

## Browser feature: FontFace constructor (2026-12-17, commit 9066bb7d)
- `window.FontFace` implemented in internal/js/fonts.go: constructor(family, source string|BufferSource, descriptors), family/descriptor attributes with spec defaults (style normal, weight normal, stretch normal, unicodeRange U+0-10FFFF, display auto, ...), readonly status (unloaded/loading/loaded/error), loaded promise, load().
- document.fonts.add now throws TypeError unless given a FontFace (spec), and has()/setlike iteration cover added faces.
- js.Options.FontFaceLoader hook; cmd/goosie wires it late-bound to new engine.Session.LoadJSFontSource -> fetches url() via the session font fetcher (CSP/font budget respected), decodes data: font URLs, registers through FontRegistry, merges family into style.CustomFonts, re-registers JS faces after @font-face refresh, then RefreshAfterFonts.
- Honest limits recorded: woff2 sources fail at opentype.Parse (no woff2 decoder in repo); local() sources are rejected.
- Tests: test/js/font_face_test.go (~20 cases incl. binary source, descriptor mutation, add TypeErrors, loader failure -> status error), test/engine/js_font_face_test.go (URL fetch, raw data, rejection of empty family/local()). internal/js, test/js, internal/engine, cmd/goosie, archtest PASS; parity 148/148 avg 97.163 unchanged.

## Feature batch: ES/Web API fills (2026-12-18)
- 379f3c25: requestIdleCallback/cancelIdleCallback (IdleDeadline with didTimeout + timeRemaining, 50ms frame budget, drained on the RAF tick; pending idle callbacks count as pending RAF), URL.canParse/URL.parse (absolute-URL rules, base must be absolute, null on failure), Object.groupBy/Map.groupBy, String.prototype.isWellFormed/toWellFormed.
- ce4640cb: Element.checkVisibility(options) honoring opacityProperty/checkOpacity, visibilityProperty/checkVisibilityCSS, display none, content-visibility hidden.
- Tests: test/js/es_extras_test.go, test/js/check_visibility_test.go. internal/js, test/js, archtest PASS; parity 148/148 avg 97.163 unchanged.
- Standards note: T0-T6 closed at 4eb1fdc5 before these commits; T7 (fuzz) not re-run per user request to skip fuzzing. Current code head is ce4640cb.

## Feature loop batch 2 (2026-12-18)
- e6fa7da7: navigator.sendBeacon over the fetch client (resolved URL, http(s) only, CSP connect-src, fetchBodyBytes for string/URLSearchParams/Blob/FormData/ArrayBuffer views, fire-and-forget POST).
- 56425c4b: Array.fromAsync (sync + async iterables, mapFn/thisArg, rejected promise on null items).
- 3e5f09de: real Performance entries - mark/measure with mark names or numeric options, getEntries/ByType/ByName, clearMarks/clearMeasures, entry toJSON, PerformanceObserver with type/entryTypes filters, buffered, takeEntries, disconnect; delivery via microtask; 4096-entry cap.
- Cross-checked against Chromium: measure({start:10,end:40}) -> 10/30, mark toJSON shape identical.
- Tests: test/js/beacon_test.go, es_extras_test.go, performance_entries_test.go. internal/js, test/js, archtest PASS; parity 148/148 avg 97.163 unchanged.
- Standards: T0-T6 last closed at 4eb1fdc5; code head is now 3e5f09de; T7 (fuzz) not run per user request.

## Feature loop batch 3 (2026-12-18)
- e3c77962: CompressionStream/DecompressionStream for gzip, deflate, deflate-raw. Go helpers (compress/gzip, compress/zlib, compress/flate) exposed as __goosie* functions; JS shims build on the existing TransformStream. Compression is incremental (flush per chunk); decompression buffers until close (documented limit). Unknown format throws TypeError; no `format` own property (matches Chromium).
- Verified: Go decompresses goosie's gzip/deflate/deflate-raw output back to the input; goosie decompresses a Go-gzipped payload; parity 148/148 avg 97.163 and internal/js, test/js, archtest PASS.
- Finding (not fixed, third_party/goja): Uint8Array.from(binaryString, mapFn) throws instead of iterating the string's code units; tests use an explicit charCodeAt loop.

## Feature loop batch 4 (2026-12-18)
- d9a0f457: Iterator helpers. The shim finds the shared %IteratorPrototype% by intersecting the prototype chains of array/map/set/string/generator iterators, then installs map/filter/take/drop/flatMap/toArray/forEach/some/every/find/reduce, Symbol.iterator returning this, and the Iterator global with from/concat. Helper-returned iterators inherit the same prototype so chaining works.
- Cross-checked against Chromium 131: take(-1) RangeError, map(1) TypeError, empty reduce TypeError, Iterator.from, new Iterator() TypeError, self-iterable, flatMap all match. Iterator.concat is forward-compat (Chromium 131 lacks it; it is in the current spec).
- Tests: test/js/iterator_helpers_test.go (31 cases). internal/js, test/js, archtest PASS; parity 148/148 avg 97.163 unchanged.

## Feature loop batch 5 (2026-12-18)
- Audio constructor (commit above): window.Audio(src) creates an <audio> element through document.__createAudio__, prototype is HTMLAudioElement.prototype (Chromium-verified), calling without new throws TypeError. 11 test cases.
- Divergence found, NOT changed: HTMLMediaElement.src returns the raw attribute in Goosie (media.go JS accessor overrides the URL reflection, and existing tests assert that deliberately) while Chromium returns the resolved absolute URL. Fixing it would change three existing behavior tests, so it stays a recorded gap for a separate approved change.
- EventSource deferred: it needs real streaming HTTP; the current HTTPFetcher returns whole bodies only, so an SSE connection would block until the server closes.
- internal/js, test/js, archtest PASS; parity 148/148 avg 97.163 unchanged.

## Feature loop batch 6 (2026-12-18)
- 7c35ef42: CORS bug fix found while testing cross-origin resource timing. Origin (and other UA-owned headers) were counted as preflight-triggering request headers, so EVERY cross-origin fetch ran a preflight and then rejected when the server did not list Origin in Access-Control-Allow-Headers. isUserAgentHeader now skips them in NeedsPreflight and CheckPreflightResponse.
- 7e475b0b: resource timing entries for JS-initiated requests (fetch -> "fetch", XHR -> "xmlhttprequest", sendBeacon -> "beacon"). Entries carry name/startTime/duration/initiatorType/responseEnd and sizes; transferSize/encodedBodySize/decodedBodySize are content-only approximations and are zero for cross-origin resources (same-origin check against the document URL). Background fetches queue entries under perfMu and are drained on the JS thread in Tick, so no cross-goroutine access to the runtime. Failed fetches record nothing (spec). Engine-initiated subresources (img/css/font) do not feed resource timing yet.
- Tests: test/js/resource_timing_test.go (fetch, cross-origin sizes, XHR, beacon, PerformanceObserver) and test/js/cors_origin_test.go. internal/js, test/js, archtest PASS; parity 148/148 avg 97.163 unchanged.

## Feature loop batch 7 (2026-12-18)
- f80a046e: engine subresource timing. js exports PerformanceNow() and RecordResourceTiming(); cmd/goosie wraps the script, stylesheet, image and font fetchers, recording initiatorType script/css/img/css (font is css, like Chromium) with the resolved URL and success length. rt is now declared before the fetchers so the closures can reach it; entries queue under perfMu and drain on the JS thread.
- E2E evidence: cmd/goosie/resource_timing_e2e_test.go serves a page with a stylesheet, script and PNG, then reads performance.getEntriesByType('resource') via Session.EvaluateJS from the real driver loop - initiator types measured as "css,img,script". Passing under -race (2.1s), as is the test/js resource timing group (2.2s).
- internal/js, test/js, internal/engine, archtest PASS; parity 148/148 avg 97.163 unchanged.
- Remaining backlog: EventSource (needs a streaming HTTP path), woff2 (needs a brotli dependency decision plus glyf reconstruction).

## Feature loop batch 8 (2026-12-18)
- 3f39e693: EventSource. The net layer already had StreamingHTTP.GetStream, so no new streaming path was needed. js.Options.StreamFetcher (js.StreamResponse{Body io.ReadCloser, Status, Headers, URL}); cmd/goosie adapts net.StreamingHTTP with CSP connect-src and the subresource address guard.
- Implemented per SSE spec: line endings CR/LF/CRLF, BOM strip, comments, data/event/id/retry fields, multi-line data joined with newlines, lastEventId persistence, default event type message, reconnect with retry delay (default 3s, retry: field updates), fatal close on non-200 or non-text/event-stream, close() cancels and closes the body. Events are delivered as MessageEvent through the generic event target plus onopen/onmessage/onerror handlers. Reader goroutine only appends to a mutex queue drained on the JS thread in Tick.
- Tests: test/js/event_source_test.go (shape/constants/url/withCredentials/TypeError/SyntaxError, live pipe delivery, MessageEvent/origin, custom events with id, close, reconnect across EOF, fatal responses), -race clean, 5x repeat clean. cmd/goosie/event_source_e2e_test.go streams two SSE messages through the real browser loop (one,two). Parity 148/148 avg 97.163 unchanged; internal/js, test/js, internal/engine, archtest PASS.
- Observation: the SSE E2E takes ~30s wall (open connection keeps the settle path busy until close), which plausibly contributes to the NOT_SETTLED group on real sites; not investigated further this batch.

## SSE settle investigation (2026-12-18) - not an engine settle cost
- Instrumented cmd/goosie/event_source_e2e_test.go with phase timings: navigate + wait for two SSE messages takes 41.9ms; browser.close takes 2.4ms. The earlier ~30s was the test's own teardown ordering: the deferred httptest server.Close ran (LIFO) before the SSE handler was released, so it waited on the open connection. Closing the stream signal before browser.close makes the whole test 0.07s.
- Conclusion: an open EventSource does NOT keep the screenshot settle path busy. The NOT_SETTLED group on real sites needs its own explanation, and the 2026-12-17 observation attributing it to SSE is retracted.

## Live-site root-cause diagnostics (subagent batch, 2026-12-18)
- 7 sites measured with artifacts: walmart NOT_SETTLED cov .082; thanhnien LOW_COVERAGE .338; nld .265; plo .269; tuoitre .397; apple MISSING_REGIONS .027; old.reddit MISSING_REGIONS .004. Corpus caveat: nld/plo redirect to tuoitre pages, so 3 rows are one page family.
- Lead 1 (6/7, verified in source): page JS dies at runtime. Verified engine gap: data: module scripts are rejected because module resolution goes through resolveSubresourceURL (http/https only) while classic scripts decode data: inline (engine.go decodeDataScriptURL). old.reddit loads 4 data: modules and renders only its skeleton.
- Lead 2 (4/7): render loop never settles (frame-ceiling), goosie 10.8-42.4s vs Chromium 3.7-9.7s; Chromium captures with animations disabled, goosie has the 25s paced deadline.
- Lead 3 (4/7): woff2 webfonts silently dropped (fonts.go:596 opentype.Parse accepts sfnt only; engine skips failures). Counts 46/40/40/20 woff2 per site.

## Orchestrated subagent batch (2026-12-18)
- 969a1b90 engine: data: module scripts and imports resolve and decode like classic data: scripts (verified lead from live diagnostics: old.reddit loads 4 data: modules and rendered only a skeleton). 3 regression tests.
- 3fb908c6 raster: WOFF1 + WOFF2 decoding (glyf/loca/hmtx transforms, checksums, 10MB caps) with github.com/andybalholm/brotli v1.2.7 as a direct dependency; fontTools-generated transformed fixtures; malformed-input and fuzz tests. go mod verify clean.
- 9ff8e5ff engine: paint-only animation ticks refresh arena styles and repaint instead of a full Reflow; a first version regressed parity fixture js-dom/04-raf-style-and-classlist 100->92.5 (completed transition left the arena at the last interpolated color), caught by orchestrator parity, fixed by tracking every arena-applied animated style and restoring base styles on exit, with a new completion test. Final: parity 148/148 avg 97.16, fixture 100.0.
- Measured perf: nld 14->87 presents/s and 15.6->10.3s; plo 22.1->11.9s; tuoitre 30.3->18.8s (single runs, frame-ceiling still applies on nld).
- All batches: go test cmd/goosie, internal/engine, test/engine, internal/raster, internal/archtest PASS; -race on raster/engine groups PASS; gofmt/vet clean.

## Post-batch live re-measure (subagent, 2026-12-18, build 114d2183)
- walmart .082->.083 NOT_SETTLED; thanhnien .338->.344 NOT_SETTLED; nld .265->.267 NOT_SETTLED; plo .269->.261 MISSING_REGIONS; tuoitre .397->.176 LOW_COVERAGE; apple .027 unchanged; old.reddit .004 unchanged.
- Wall time fell 20-60% on 6/7 (paint-only fix), but no coverage gain: WOFF2 and data: modules did not move ink on these sites.
- Two regressions/leads raised to new agents: (1) tuoitre coverage halved with an earlier "settled" exit - possible premature settle from the paint-only path; (2) old.reddit still reports a data: module runtime error after 969a1b90.

## Fractional metrics phase P1 (subagent, 2026-12-18) - REJECTED
- Implemented fixed 26.6 metrics at the layout.Metrics boundary (LineMetricsFixed/RuneLineMetricsFixed, consumption in fontHeights/demandOfRun), measured same-session against baseline 97.163% (148/148): full fixed-point 96.522% (145/148), narrower fractional-line-height variant 96.460%. Worst drops forms/09 -6.74, tables/03 -6.16, vertical-align -5.14; text-align +1.80. 111 fixtures moved, only 76 within +/-0.21 noise.
- Decision: rejected and fully reverted (10 files, tree clean); the hypothesis that metric rounding is the drift source is disproven for this pipeline. Tests after revert all pass.
- Consequence for the >=99% target: remaining drift must come from the paint/raster boundaries (integer Rect/ToDeviceExact floor/ceil, integer glyph origin), not from layout metrics. Those were previously measured neutral too, so >=99% remains an open architecture problem, not a queue of small fixes.

## Orchestrated subagent batch 2 (2026-12-18)
- f38d92d1 js: window.reportError dispatching a cancelable ErrorEvent through the existing window event machinery; 6 tests.
- b6ac8720 engine: data: module scripts honor the element CSP nonce (reddit uses strict-dynamic + nonce); live old.reddit stderr now empty, page still a login wall.
- a5536235 docs: fractional metrics P1 rejected (97.163 -> 96.522, reverted).
- 665d85a4 + cda12d29 goja/runtime: Proxy apply/construct trap arguments were aliased to vm stack memory; copied before exposure. prebid.js on thanhnien crashed on this. Goja package tests + js-level regression test.
- e5187d4e settle: wall-clock 500ms settle hold plus unwinding stranded layout animations; tuoitre re-measured live at cov 0.384 (was 0.176) ink 337,640 in 28.1s frame-ceiling, nld bench 7.0 -> 18.5 presents/s.
- Verified by the orchestrator: cmd/goosie, internal/engine, test/engine, internal/raster, internal/archtest PASS; parity 148/148 avg 97.16 after the full batch.
- Standards status: code head e5187d4e; T0-T6 last closed at 4eb1fdc5, T7 at 69c8113c (fuzz not re-run per user request).

## Orchestrated subagent batch 3 (2026-12-18)
- c46a25a6 js: DOMMatrix(ReadOnly), DOMPoint(ReadOnly), DOMQuad (108 Chromium-verified subtests); apple gallery DOMMatrix TypeError gone.
- 395053ea js: document.referrer readonly accessor, default "", fed by the navigation source for top-level and iframe documents (typed navigations, window.open and per-history-entry referrers remain unplumbed; no Referer header yet). Arf.min.js `replace` crash pattern covered by test.
- 1589fd04 goja: memoized constant folding - left-deep `&&`/`||`/`??` chains were exponential in the compiler (106 terms hung >300s). tuoitre now captures in ~33-36s, thanhnien 15-16s. Correction: the .708 coverage figure earlier attributed to tuoitre is 24h.com.vn's row (docs/qa-live-parity/2026-12-11T0210Z-d1ea7684.md); tuoitre's own history is 0.198-0.236 (Dec) and 0.44-0.49 (Oct).
- adc9d549 gatecheck: brotli v1.2.7 audited (MIT) in dependency-licenses.txt and the per-target module lists; test/gatecheck green.
- Verified: goja package tests, internal/js, internal/engine, test/engine, cmd/goosie, archtest PASS; parity 148/148 avg 97.16.

## Orchestrated subagent batch 4 - four parallel agents (2026-12-18)
- 580b0de4 style: display:inherit resolved to block (copyProperty lacked display) and list-style:none lost to the UA ul{disc}. Reduced apple globalnav fixture; tests in test/style and test/layout.
- 18437268 engine: real srcset/sizes selection for img and picture source (previous code took the first whitespace field, breaking "a.jpg, b 2x" and ignoring srcset-only), BMP decode via x/image/bmp, per-session decoded-image cache so repeated style passes do not refetch or double-reserve the 32MP budget. Local 13-class fixture 11/13 -> 13/13; apple hero decoded 0 -> 2 (still not painted: layout gives the absolutely-positioned picture img zero width).
- ce016350 settle: frame ceiling is evidence-gated (applies only after n quiet frames since the last rasterized tile and no settle hold in flight). wiki and apple now settle with byte-identical PNGs; tuoitre still ceiling due to continuous pump churn.
- d02f37a5 paint: non-gate subpixel boundary diagnostic. Remainder analysis: 58.6% of box tops non-integral in Y, mean paint inflation +0.588px/box, text runs 0.37px high; text-align drift traced to h3 line box 21px vs Chromium 22px (layout line-height, not paint). Nearest-edge snapping variants reached 97.449% but dropped unicode/02 to FAIL and moved 63 fixtures beyond noise: REJECTED and reverted.
- Consolidated verification: all affected package tests PASS; full parity 148/148 avg 97.16 with no fixture drop (6 fixtures +<=0.03).

## Orchestrated subagent batch 5 - three parallel agents (2026-12-18)
- module fix (commit above): quadratic top-level scan (moduleTopLevelAt rescanned token prefixes; apple's 157KB bundle parsed in 3.6s, exhausting the 6s fetch deadline at 11 modules/268KB). Running brace depth; apple diag empty, 8.7s, pct_exact 91.54. Parity verified in an isolated HEAD+fix tree: 148/148 avg 97.16.
- settle fix: infinite paint-only animation ticks made PumpJS return true every vsync; repaintPaced now derives damage against the layer snapshot and returns false when the display list and background are unchanged. tuoitre frame-ceiling 34.6s -> settled 25.5s with a byte-identical PNG; wiki 11.6->12.0s identical; apple 11.3->8.1s identical. Merged-tree parity 148/148 avg 97.16.
- line box experiment REJECTED and reverted: h3 21 vs 22 comes from truncating font size 18.72->18 before integer metrics, but both candidate fixes scored 97.102 (serif fixtures up to +3.26, sans fixtures down to -2.99) - no monotonic rounding rule separates fonts whose Chromium metric sources differ.

## Orchestrated subagent batch 6 - two parallel agents (2026-12-18)
- 246a2e31 layout: placeOutOfFlow treated width:auto on an abs replaced box as shrink-to-fit and overwrote the intrinsic width blockInto had computed, so picture img was W=0. It now uses replacedSize per CSS 10.3.8. dump-layout: img 0x400 -> 1200x400 (Chromium 1200x400); cross-checked left/right/both insets, height:auto and static position.
- f574a5c8 raster: the Helvetica slot loaded HelveticaNeue.ttc index 2 = Helvetica Neue Italic (x/image rejects most other faces with unsupported cmap), so apple.com rendered entirely italic. Switched to Helvetica.ttc indices 0-5 for regular/bold/oblique/light variants, cached parsed collections per path. Stem-slant tests plus the exact Apple stack in test/style.
- Consolidated parity: 148/148 avg 97.16 with zero per-fixture change; raster/style/layout/goldens/archtest all PASS.

## Orchestrated subagent batch 7 - three parallel agents (2026-12-18)
- 6cb1e5ba canvas: strokeText is now a morphological band (dilate-erode) instead of an alpha splat; maxWidth box-filter-resamples the glyph coverage horizontally; baselines normalized to the em square. canvas/02-canvas-text 91.491 -> 92.311%.
- a0c7bc15 paint: text-shadow layers painted in reverse (first shadow on top per CSS) and decorations now shadowed in the shadow color. Neutral on its fixture (blocked by a raster baseline regression) but correct.
- LineMetrics descent experiment REJECTED and reverted: independent rounding gave 97.21% but 147/148 with unicode/02 FAIL and 13 fixtures beyond 0.21 (worst layout-features/07 -3.94); Chromium's generic serif is Times, not Times New Roman, explaining the fixture's preference.
- Consolidated parity: 148/148 avg 97.17 (only canvas fixture changed, +0.82). frame/paint/raster/style/goldens/archtest PASS.
- Live re-measure with earlier batch fixes: thanhnien .313->.871, apple .027->.068, walmart/nld settle; no attributable regression (tuoitre drop within its .809 noise).

## Orchestrated subagent batch 8 - three parallel agents (2026-12-18)
- 46dd3f9a js: dynamically inserted module scripts go through the linker path and fire load/error (4 tests). Found by the old.reddit investigation; reddit's live ink did not change because the concat fetch is still blocked (CSP3 strict-dynamic unsupported in cmd fetcher) and adoptedStyleSheets-at-parse plus ::slotted remain open. Also established: Chromium's 49k ink on old.reddit is its 403 block page (UA negotiation), not the real page.
- a1227584 layout: floats no longer participate in margin collapsing; collapsed margins tracked as {positive,negative} pairs (max positive + min negative) instead of one float; closed <details> content stays out of flow and content-visibility:hidden is skipped in inlineInto; nowrap table cells report max-content as min-content. Reduced from w3.org/TR/selectors-4; each regression test fails pre-fix. Parity 148/148 avg 97.17 (max +0.14, no drops).
- Glyph AA investigation REJECTED and reverted: mass deficit is not subpixel/hinting/area/BlitMask; Chromium's rasterizer is simply fatter than the true geometry (+17% at H@32). Best emulation +0.03 = noise; the gamma LUT stays.
- Gap analysis (read-only): ranked classes - glyph shape/AA (120 fixtures, ~345 pts), text metrics/line-box drift (9 fixtures, 55 pts, architecture project), paint/geometry content (19 fixtures, 18.5 pts).

## Orchestrated subagent batch 9 - three parallel agents (2026-12-18)
- fbb2777d engine: adoptedStyleSheets assigned during parse were consumed and dropped (collectSheets only walked DOM style/link nodes). collectSheets now merges constructed adopted sheets from the CSSOM overlay in adoption order, and the revision consumption re-collects when the overlay advanced. 6 new subtests (parse-time, deferred, later script, reassignment, removal, post-load).
- df3dfd92 style: ::slotted() implemented - argument matched against assigned nodes, compound before the pseudo matched against the slot, specificity = pseudo-element + argument, complex arguments invalidate the rule, no cross-shadow leakage; incremental re-resolution preserves slotted rules. The agent also touched internal/css (selector + parser) beyond its assigned area; no other agent owned css, so no conflict.
- 92c35f03 js: CSP3 strict-dynamic - host/'self'/'unsafe-inline' suppressed when the directive contains strict-dynamic; nonce trust latches only on the dynamic-insertion path (Runtime.AllowsScriptURL used by SetDynamicScriptFetcher) and the nonce-aware module linker; the shared cmd fetcher stays strict so parser-inserted/document.write scripts remain blocked (tightened after orchestrator review). Limitations: the dynamic fetcher's admission is not sufficient end-to-end until element context reaches cmd's scriptFetch; trust is a policy latch, not per insertion; hashes unimplemented.
- Consolidated parity: 148/148 avg 97.17, zero per-fixture change. css/style/js/engine/archtest/cmd suites PASS; gofmt clean.

## Orchestrated subagent batch 10 - three parallel agents (2026-12-18)
- 4ea90243 js: DataTransferItem.getAsString implemented as a queued task with Chromium-verified semantics (string data captured at call time; file items validate but never invoke; null/undefined no-op; non-callable TypeError). kind/type/remove/clear already matched.
- 8943908c layout: four walmart-derived bugs - flex line cross size seeded from a stale probe-width height, raw float32 percentage wrap sums without tolerance, space-between correction using content width instead of the border box, column flex-grow using indefinite stale height, and absolute shrink-to-fit boxes measured at 10000px without re-layout at the final width. Walmart probe page height 4680 -> 3625; Chromium layout-parity 9/9.
- Live re-measure at 5a636855: tuoitre .181 -> .454 (attributed to margin-collapsing fixes), plo NOT_SETTLED -> LOW_COVERAGE (dynamic module load events), others flat within live noise; no clear regression.
- Consolidated parity after both: 148/148 avg 97.18 (flex/02-justify-content +0.88, only fixture changed). layout/goldens/js/archtest PASS.

## Orchestrated subagent batch 11 - three parallel agents (2026-12-18)
- 25951022 engine: ScriptFetchContext{Dynamic} threaded from the dynamic-insertion path (and dynamic module entries) to cmd's fetcher, which uses strict AllowsScript for parser paths and AllowsDynamicScript only when the engine set the flag; cache key includes the flag. Reddit-shaped test: inserted script now loads end-to-end, parser script still refused.
- 50ea09a4 layout: text objects inside an absolutely positioned box inherit the parent's position:absolute and were skipped as out-of-flow, so shrink-to-fit width was 0; inlineExtent/absposContentW now exempt text objects. positioning fixture +1.83.
- 8e0aecbc css: media conditions are depth-aware tokenized (and/or adjacent to ')' are operators) and evaluated three-valued with Kleene logic; malformed parts, unbalanced parens, dangling/mixed operators and unknown features resolve to `not all`. Apple's `)and` compound no longer matches at 1280x1024 (Chromium agrees); previously it did.
- Apple blank bands handoff (paint agent, no fix): display list is complete; the offsets come from the missing locale banner, the media bug above, tile padding, a flex column justify-content:flex-end that lays from the top (layout, still open), and Chromium's hero being a <video>.
- Consolidated parity: 148/148 avg 97.19 (positioning +1.83). All affected package suites PASS.

## Batch 12 close-out: variance vs regression (2026-12-18)
- 75fe829e layout: flex columns given a definite height by the parent (flex stretch, abs top+bottom, grid stretch) re-lay out with DefiniteH so justify-content distributes; percentage padding resolves against content width. Consolidated parity 148/148 avg 97.19 with zero fixture change.
- 3-run triage at 9e968e20: thanhnien coverage .876/.348/.358 while goosie ink stays ~178-179k (Chromium reference swung 201k-504k) -> VARIANCE, not regression. tuoitre .418/.159/.167 with goosie ink 339k/155k/161k and stable Chromium -> the flagged .192 is inside the spread -> VARIANCE from capture/settle timing, not a deterministic regression; tuoitre capture instability is a real open issue (2 of 3 runs paint less than half).

## Orchestrated subagent batch 13 - two parallel agents (2026-12-18)
- b8921bfd images: the 6s image fetch context was created at document-fetch start and its cancel was discarded, so any image phase starting after 6s failed every fetch for the session lifetime (razor-thin bimodality: deadlineIn 4.96s vs -106ms). The budget now starts at the first image fetch and is canceled at load end. tuoitre 5 runs before: ink 155k-341k, coverage .159-.418; after: ink 341k-433k, coverage .373-.700, no low outlier. wiki/apple byte-identical.
- d0a78f09 layout: grid containers measured their intrinsic width by the generic block walk (widest child box); new gridMaxContentW sums track contributions plus gaps, handling spanning items and fixed/fit-content limits. Apple ink 81,917 -> 84,572.
- Remaining apple gaps reported: locale banner (script-injected), hero <video> undecodable, env() unsupported (12px padding), :has() partly unsupported in internal/css.
- Consolidated parity: 148/148 avg 97.19, zero fixture change. cmd/goosie (one E2E timing flake under parallel load, passes standalone), engine, test/engine, archtest PASS.

## Orchestrated subagent batch 14 - three parallel agents (2026-12-18)
- 23a96037 style: env() substituted in the same deferred expander as var() (hasSubstitution gates every former var( site): safe-area-inset-* = 0px, recursive fallback env(a, env(b, 12px)), unknown without fallback = invalid at computed value time, works in shorthands, calc, custom properties. Apple .section-promo padding 0 -> 0/12/12/12.
- 39623b10 css: :has() audit against Chromium over 67 forms. Nested :has() is now rejected (except dropped inside forgiving :is()/:where()), validSelectorList strips exactly one leading combinator, pseudo-class names lowercase at parse. Matrix now agrees with Chromium on validity and matches, specificity = max argument.
- Walmart paint investigation (no code change): the two blank bands are the carousel subtitle and product-photo row. The display list there holds only the loading skeleton, so paint drops nothing; handoff causes are layout (15 full-width stacked slides, aspect-ratio skeleton W=1206 H=0 with padding-bottom 1208, 0x0 thumbnails) and engine image admission (most img objects have nil Image at paint).
- Consolidated parity: 148/148 avg 97.19, zero fixture change. css/style/paint/goldens/archtest PASS.

## Orchestrated subagent batch 16 - two parallel agents (2026-12-18)
- 5600502d grid/style/css: unitless 0 accepted (only zero) in media features; GridAutoFlow/GridAutoColumns/GridAutoRows plumbed through ComputedStyle into implicit track sizing and column placement; fit-content on max-* as max-content and min-* as min-content. Walmart carousel section 0 -> 600px (Chromium 600) with 7x1320px columns in one row; skeleton column 800 -> 200px and padding-bottom 800 -> 200px (Chromium 200).
- d2fdb06f js: dynamically inserted <link rel=stylesheet> never fired load/error, so apple's locale switcher (which injects the banner only from its link load handler) never rendered it. dynamic_link.go queues connected stylesheet links on insertion and href changes, fetches on Tick, dispatches trusted load/error with a generation guard and detachment check, and feeds link.sheet. Apple: locale banner now renders, blank bands 1 -> 0, coverage .076 -> .164, pct_exact 95.91.
- Consolidated parity: 148/148 avg 97.19, zero fixture change. All affected suites PASS.

## Orchestrated subagent batch 17 - three parallel agents (2026-12-18)
- ea41ce00 js: navigator.userAgentData (NavigatorUAData) with brands derived from the existing UA string, mobile false, platform from GOOS, getHighEntropyValues (UA full version, architecture, bitness, model, platformVersion, wow64) and toJSON; unknown hints ignored, non-iterable hints TypeError. navigator.userAgent untouched.
- 53f4decd engine: the script-image fetch deadline was session-lifetime, so after 6s every later JS/IntersectionObserver image failed permanently; it is now per-wave with the same 6s bound and attempt cap. Regression tests in script_image_budget_test.go.
- Image re-measure (read-only, clean build): walmart .084 -> .793 UNFLAGGED (ink 62-74k -> 724,697 vs Chromium 896,470; 31 URLs fetched/decoded, 32 applied; the Accept fix removed all 16 AVIF refusals - 29 avif under the old Accept vs 0 under the new one). Apple .068 -> .164 with 43/43 images applied; the remaining ink delta vs Chromium's 978k is capture timing (Chromium's hero is the pink start frame at load; its steady-state ink is 167,848, matching Goosie's 160,966).
- Consolidated parity: 148/148 avg 97.19, zero fixture change. js/engine/image/test-engine/archtest PASS.

## Orchestrated subagent batch 18 - three parallel agents (2026-12-18)
- f39a073a style: @container audit against Chromium - 9 of 25 forms mismatched (not() parsed as a name, case-insensitive names, border-box dimensions without box-model resolution, height % against the viewport, fixed 16px rem, no style queries/aspect-ratio). Now a strict recursive-descent parser, axis-aware container selection, exact names, content-box sizes with box-sizing/margins/min-max, definite-height resolution, container-relative lengths, aspect-ratio and style() queries. New 63-case Chromium-parity test.
- 3cfbbcde images: background layers only kept their first URL (comma-separated layers, image-set, -webkit-image-set); cssURLRefs now fetches every url() and applyImages claims the first successfully loaded layer. Also fixed a BR-254 regression from the per-wave script-image deadline: network script images are queued and started from PumpJS on the page-lifetime context (data URLs stay synchronous; per-wave 6s bound and attempt cap unchanged). Protected test passes 3 consecutive runs.
- 780c13a8 layout: flex intrinsic widths used stale laid-out widths for auto-width replaced children (search form measured 10000px), measured basis ignored min-width:0, and column stretch double-subtracted padding. Walmart header: search 10000 -> 395 (Chromium 406.5), nav 86 -> 435, pickup pill 92 -> 314, cart 50 -> 64; walmart coverage .854 -> .898, ink 702,936 -> 738,274.
- Consolidated parity: 148/148 avg 97.19, one fixture improved (+0.19 forms/02), no drops.

## Orchestrated subagent batch 19 - four parallel agents (2026-12-18)
- fcb99eb1 js/css: boolean-context `(prefers-*)` features are `value != no-preference` from the configured option; forced-colors defaults to none. Goosie wrongly matched `(prefers-reduced-motion)` by default, so apple took its `no-enhanced` branch and painted `.static`; same-binary apple renders now differ by 451,834 px confined to the hero (`no-enhanced/.static` -> `enhanced/.start-frame`).
- ed27f882 engine: the classic-script preload deadline was already spent when module scripts started (shared 6s), so the first module request was rejected with "module graph fetch budget exhausted" on thanhnien - not a regression, the defect exists at 39c6b5e4 too. The linker now starts its budget at the first module request and dynamic imports restart it. New lead: marfeel-sdk.js CORS response refused.
- 94629252 paint: rounded box-shadow blur is a corner-aware alpha field from the rounded-rect signed distance through the Gaussian CDF instead of four hard rings; positioning/03-fixed 91.41 -> 91.89.
- Apple hero video diagnosis (no code): the video has no poster/src/frame (preload=none), so Chromium paints nothing from it; the real difference was the prefers-reduced-motion bug above.
- Consolidated parity: 148/148 avg 97.19 (pos/03 +0.48, complex/01 +0.04, no drops). QC traceability golden refreshed for the renamed/added shadow tests.

## Orchestrated subagent batch 20 - two parallel agents (2026-12-18)
- a8c2758d engine: module fetches go through the body-only ScriptFetcher (no response headers), so validateModuleResponse treated every cross-origin module as a CORS failure; CORS is now enforced only when the fetch carried CORS metadata (ModuleFetcher), while CORS/MIME checks are unchanged when headers exist. Thanhnien's marfeel-sdk.js diag is gone (page still frame-ceiling).
- ec64a1cf paint: the ::placeholder pseudo box derives its background and border extents from the content rect expanded into the field's vertical padding, matching Chromium's measured geometry. forms/12-placeholder-pseudo-box 91.55 -> 93.29.
- Consolidated parity: 148/148 avg 97.21 (only the placeholder fixture changed, +1.74).

## Orchestrated subagent batch 21 (2026-12-18)
- 1223bce7 js: assignedSlot on Element and Text, Element/Document.getAnimations({subtree}) with Chromium-verified filtering, and inputMode/enterKeyHint/autocapitalize reflections (raw attribute preserved for invalid values). Left out and reported: document.hidden/visibilityState (needs engine visibility plumbing), geolocation/connection, MediaQueryList.onchange, attributeStyleMap, part, nonce, getHTML, pointer lock.
- 6aefab75 layout: press header nav was compressed into exactly the container width with text spilling into neighbours. inlineMinWidth measured text as the widest word (ignoring white-space:nowrap), ignored child margins/borders/padding, and maxContentW trusted stale whitespace-only text widths. New intrinsicTextExtent plus nowrap-run tracking and intrinsic max-content for text. Tuoitre coverage .44 -> .45; nav no longer overlaps.
- Per-font metric investigation: metric table extracted for Times New Roman/Helvetica/Georgia/Arial; Chromium on macOS uses hhea (CTFont metrics) plus a Blink ascent hack for the resolved families Times/Helvetica/Courier. A Helvetica-slot-only hack measured exactly neutral (97.205 -> 97.205, no fixture uses Helvetica) and is being reverted per experiment discipline; the full rule needs the CSS family name plumbed into the metrics API (handoff).
- Consolidated parity with the two committed groups: 148/148 avg 97.21, zero fixture change.

## Orchestrated subagent batch 22 - four parallel agents (2026-12-20)
- cdd1e5ec layout: flex line cross size recomputed after the final-width reflow; table captions laid out at the table's final border-box width; fieldset legend sits on the border-box top and shrink-wraps, content starts below it, top border no longer double-counted. layout-features/01 92.32 -> 96.72, 03 94.03 -> 97.03, forms/05 94.48 -> 97.86, html-features/01 95.80 -> 96.79.
- 6514a048 js: canvas 2D text resolves the engine's system faces (Go-font fallback), shares em-normalised ascent/descent with the frame replay, strokes real outlines instead of dilating, compresses shapes for maxWidth and normalises whitespace controls. canvas/02 92.31 -> 93.99.
- e37dd974 paint: text-shadow blur reaches paint as Gaussian-weighted glyph-run taps on a 5x5 grid with a per-run budget; ::first-line backgrounds paint per fragment bounded to the first line. 07-shadows 98.52 -> 98.89, 03-gradients 97.93 -> 98.00, 05-pseudo-elements 94.42 -> 94.45.
- cea62b96 raster: subpixel horizontal glyph positioning end to end - paint emits floor(pen/64) + SubX, the mask cache and atlas are keyed by phase, masks rasterise at the phase, the tile blitter uses the phase-adjusted mask; paint font size rounds to the nearest device px. 64 phases beat 8 (97.27) and 4 (97.24). Family-remap, fractional-26.6-size and layout-size-rounding experiments were measured and reverted.
- Consolidated parity with the exact objective command: 148/148, average 97.205 -> 97.375, 0 known gaps. Render goldens re-recorded at integration for the deliberate subpixel AA change (the agent's own recording predated its last code change).

## Orchestrated subagent batch 23 - experiments that did not land (2026-12-20)
- Glyph AA (internal/raster): gamma/contrast transfer, hinting modes, subpixel dilate/erode and linear-light compositing each measured neutral (97.37 unchanged); all reverted, worktree clean.
- Table percent fixed-assign (internal/layout): no fixture moved, and the claimed nested width:100% case could not be reproduced - a concrete probe matched Chromium (400/240/160) both before and after the change; reverted.
- Paint bevel colour mutation: doubled the already-existing raster bevel and broke the display-list contract pinned by test/paint; dropped. The real bevel geometry (two bands per inset/outset side) is the follow-up.
- Pseudo font-style inheritance (internal/style): no-op because inheritFromParent already copies FontStyle/FontStyleRaw; dropped.
- Follow-up round launched: two-band inset/outset bevel in internal/raster, emoji line-box height in internal/layout.

## Vertical-phase measurement (2026-12-20)
- Best per-fixture vertical shift (dy in -2..2) over the 148-fixture corpus removes only 0.192pp of mean pixel mismatch (2.625% -> 2.433%); 99/148 fixtures prefer dy=0, 36 prefer -1 and 12 prefer -2. The ceiling of any joint layout->paint->raster vertical-phase change is therefore ~0.2pp, so the remaining gap to 99% is glyph outline/AA fidelity, not line-box drift.
- Fractional line metrics alone (fixed-point LineMetricsFixed through layout) measured a net loss - corpus 97.3749 -> 96.8871 with regressions up to -7.03pp - and were reverted completely; the subtree is clean at f5b080bb.
- Ink-mass measurement (2026-12-20): across all 148 fixtures Goosie's total glyph ink is 0.997x Chromium's (per-fixture outliers are content gaps, e.g. emoji 0.82, form interiors 0.83, over-inked controls/SVG up to 1.29). A global stem-weight or gamma transfer is therefore not the remaining lever - consistent with the neutral gamma/dilate/hinting experiments - and the text loss is outline shape and placement.
