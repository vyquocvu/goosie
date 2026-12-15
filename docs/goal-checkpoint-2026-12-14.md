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
- Euronews RESOLVED (2026-12-15, candidate 8c686d8c): live-parity inkG=639346 (was 0), screenshot rc=0 in 115s. Root causes fixed: URLSearchParams spec iterators + ordered parsing (checker threw "object is not iterable"); Promise.prototype.then/catch/finally on prototype (custom Promise only set per-instance methods; Preact in Didomi SDK crashed on Promise.prototype.then.bind -> SDK onerror -> Didomi never ready -> Geoedge blocked -> OptiDigital degraded load of grumi-ip without window.grumi -> integrity modal); post-load document.write executes written inline scripts (writeAfterParsing path never ran them). Chromium comparison: with goosie UA, Chromium loads Didomi fully (grumi=object, no modal); bot regex empty-match was a flawed raw-extraction artifact (template-literal semantics: isBot=false for desktop UA in V8).
- Perf measurements (euronews, 6.4k elements): ResolveViewport ~95ms, ResolvePseudoElements ~70ms, Reflow ~65ms, restyle+reflow ~230ms/PumpJS. Pseudo bucketing by pseudo-name measured ~10% and was reverted (not worth a candidate cycle). Screenshot wall time dominated by drive deadline semantics (25s extended to 75s by progressRecent while JS keeps progressing, +15s drain), not raw frame cost. NASA spot-check: NOT_SETTLED -> UNFLAGGED (inkG 1082284 vs inkC 1038248, 8.28s).
- Next perf step if pursued: subtree/incremental restyle keyed on JS mutation roots (Invalidation currently records DOMMutation with objectID 0, discarding locality).
- Subtree incremental restyle TRIED AND REVERTED (2026-12-15): implemented ResolveSubtreeStyles (snapshot-diff roots + following-sibling sensitivity + :has ancestors, 50% bail) wired into RestyleAndReflow, with unit test matching full resolve. Euronews screenshot regressed from 114s to >600s (killed): per-frame capture+diff overhead plus frequent bail-to-full (ad mutations are broad, roots cover >50%) made it strictly slower. Reverted to candidate 8c686d8c code; parity re-verified 148/148 @97.11%. Future attempt needs mutation-locality data first (JS mutation roots are broad on euronews) and must avoid paying capture cost when bail is likely.
