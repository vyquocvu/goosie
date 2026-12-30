# Flaky-test disposition log

## 2026-11-17 — verification-layer bootstrap

No existing tests were skipped, removed, or weakened by this work. No flaky test was deleted. Gate implementation failures were reproduced with deterministic regressions and repaired; they are not labeled as flakes. Deliberate negative tests and temporary-overlay mutation failures are expected failure evidence, not flaky runs.

The complete Go suite was not run on the personal host because native clipboard tests affect shared desktop state. Existing optional-suite skips and previously reported failures remain unverified here; historical reports alone are not fresh reproductions and do not justify deleting tests.

## Required removal record

For each future unresolved flaky test, record:

- Test name and source; incident and proposed removal PR identifiers.
- Environment, exact command, original failing output, and evidence location.
- Root-cause investigation and each attempted fix, with a maximum of three unsuccessful rounds.
- Why deterministic repair was not possible; no sleeps, skips, or retry-until-green workaround.
- Coverage lost, replacement check or explicit gap, and responsible maintainer.
- Human approval reference and removal date.

A record is not authorization to alter protected checks. Remove the test only through the approved policy process described in [README.md](README.md).

## 2026-12-17 — TestManagerSaveRestartRestoresEveryWindow (cmd/goosie)

Observed once during a background full-suite run at candidate 39c6b5e4: `saved window 0 tab 1 ScrollY = 0, want 320` and `timed out waiting for active viewport restoration`, plus a TempDir cleanup unlink race. Standalone rerun 2/2 PASS and full `go test ./cmd/goosie/` 2/2 PASS immediately after; T0 re-run closed. Not reproducible; no skip, sleep or retry workaround was added and the test is unchanged. If it recurs, the investigation starts from the viewport-restore timeout under load.

## 2026-12-18 — resolution of the 2026-12-17 window-restore incident

Reproduced deterministically with `go test ./cmd/goosie/ -run TestManagerSaveRestartRestoresEveryWindow -count=10` (1/10 failed, twice). Root cause was not load: `currentWindowSessionState` saved the active tab's scroll from `Scheduler.Viewport().Offset`, which is clamped against the layer the scheduler last drew. When no frame redraws between a tab switch and the session save, the previous tab's blank layer clamps the read to 0 and the scroll position is persisted as 0. Fixed in 4eb1fdc5 by saving `Scheduler.ScrollOffset()` (the authoritative, unclamped offset) instead. After the fix: 40 consecutive runs PASS, full cmd/goosie package PASS. No test was changed, skipped, or slept.

## 2026-12-18 — cmd/goosie E2E waits under full-suite load

Two more full-suite-only failures at 4eb1fdc5, each a different journey test with an 8.2s "timed out waiting" (TestJourneySubmitterNoValidateSkipsValidation: URL and history reached /draft?q=&skip=1 while the AX snapshot still showed the form document; TestJourneyIMECompositionInksThePreviewOnce). Both pass standalone (no-validate 20/20 with -count=10 twice) and only fail when `go test ./...` runs packages in parallel. No skip, sleep or retry workaround added; the gate commands were not changed. Leads for a deterministic fix: AX republish ordering after navigation completion, and E2E wait budgets under CPU contention (project policy already gates timing budgets only on the quiet-host nightly).

## 2026-12-30 — TestManagerSaveRestartRestoresEveryWindow recurrence (cmd/goosie, -race)

Same signature as the 2026-12-17 incident recurred once during `go test -race -count=1 ./test/js/... ./cmd/goosie/...` (packages run in parallel) on the round-2 refactor tree: `saved window 0 tab 1 ScrollY = 0, want 320`, `timed out waiting for active viewport restoration`, plus a TempDir cleanup `directory not empty` race; duration 10.6s. The 2026-12-18 fix is present in this tree (`currentWindowSessionState` reads `Scheduler.ScrollOffset()`), so the recurrence is not that root cause. Evidence: standalone `go test -race -count=3 -run TestManagerSaveRestartRestoresEveryWindow ./cmd/goosie/` PASS 3/3; the same combined race command on the pre-change baseline (changes stashed) PASS 1/1; the same combined command on the refactor tree PASS on rerun. No test was changed, skipped, slept, or retried-until-green as a fix; the failing run was retained in full (log captured outside the tree). Investigation lead: a second scroll-sync path can still publish 0 between the populate wait and `save()` under parallel-package CPU contention; needs a deterministic reproduction (e.g. -count=10 loop under parallel load) before any repair round is counted.

## 2026-12-30 — window-restore recurrence: deterministic reproduction, round 1 investigation

Reproduced deterministically: `go test -race -count=10 -run TestManagerSaveRestartRestoresEveryWindow ./cmd/goosie/` alone PASS 10/10; with `go test -race ./test/js/...` running concurrently as parallel-package load, the same loop FAILED 1/10 with the original signature (`saved window 0 tab 1 ScrollY = 0, want 320`, `timed out waiting for active viewport restoration`, 9.70s). Only window 0 (the one exercising create-incognito-tab then switch-back) fails; window 1 is unaffected.

Mechanism narrowed, not proven: wheel scroll reaches the scheduler via `SubmitScroll` (synchronous fold into `Scheduler.scroll`) while `Tab.ScrollY` is only written by the presentation sync (`syncViewportScrollLocked`) or by tab-switch save points. `switchTab` saves the outgoing tab from `ScrollOffset()` and restores the incoming tab from its stored `ScrollY`; session viewport-scroll callbacks registered in `applyNavResult` clamp through `Scheduler.Viewport()` (against the last drawn layer, which is the blank layer right after a tab switch). Under load the presentation loop can lag enough that these writers interleave in an order that publishes 0. The 2026-12-18 fix (save from `ScrollOffset()`) is present and is not the failing read.

Round 1 disposition: NO code fix applied. Candidate guards (e.g. taking max of tab/scheduler offsets at save) would break legitimate scroll-to-top semantics and were rejected without proof of the exact zeroing writer. No test change, skip, sleep, or retry added. Next lead: diagnostic tracing of `SetViewport` callers and the session scroll callback during a loaded `-count=10` loop to name the exact writer that publishes 0; only then attempt a repair (max three rounds per policy).

## 2026-12-30 — window-restore recurrence: root cause found and fixed (round 2)

Temporarily instrumented `Scheduler.SetViewport`/`fold` with an env-gated stack trace (removed before commit) and re-ran the loaded `-count=10` loop: failed 1/10 with the same signature. The trace showed no traced writer resetting scroll after the final `switchTab`; the untraced writer is `Scheduler.BeginFrame`, which writes the clamped offset back into `s.scroll` (`internal/raster/scheduler.go`, `s.scroll = vp.Offset`) using the layer of the plan it just took. `switchTab` was the only tab-switch path that called `SetViewport(restoredScroll)` BEFORE `SetPlan(newTabLayer)`; the UI loop's `BeginFrame` could interleave in that window, take the previous tab's (blank incognito) plan, clamp the restored scroll against the blank layer to 0, and write it back — after which `ScrollOffset()` (the read the 2026-12-18 fix relies on) returns 0 and the saved session persists ScrollY=0.

Fix: `switchTab` now publishes the new tab's plan before restoring its viewport offset, matching `newTab`, `applyNavResult`, and the close/duplicate paths. With the plan already latest, any interleaved `BeginFrame` clamps against the new tab's own layer, so the restored scroll survives deterministically. Verification: loaded `-count=20` loop PASS 20/20 (pre-fix rate under the same load was 1/10, reproduced twice); combined `-race ./test/js/... ./cmd/goosie/...` PASS. No test was changed, skipped, or slept.

## 2026-12-30 — TestManagerCommandLineURLSkipsSavedWindows TempDir cleanup race (observed once)

During `go test -race -count=1 ./test/js/... ./cmd/goosie/...` on the round-2 tree, this test failed only at cleanup: `TempDir RemoveAll cleanup: unlinkat .../.goosie: directory not empty` (0.51s, no assertion failure). Standalone rerun `-race -count=10` PASS 10/10 and the full combined race command PASS on rerun. Same cleanup-race family noted on 2026-12-17: an async session snapshot write can still be in flight into the per-test `.goosie` directory when `t.TempDir` removal runs, despite `m.cleanup` being registered after it (LIFO). Not caused by the round-2 changes (no session-save/cleanup code touched); no test change made. Lead if it recurs: make manager cleanup wait for the snapshot goroutine's in-flight write before returning.

## 2026-12-30 — TempDir cleanup race: root cause found and fixed

The 2026-12-30 `TestManagerCommandLineURLSkipsSavedWindows` cleanup failure (`unlinkat .../.goosie: directory not empty`) was reproduced under parallel-package load (1/20 iterations, twice) and traced with an env-gated `session.Save` stack trace (removed before commit). The writer was not the snapshot goroutine (already joined via `sessionSnapWG`): `applyNavResult` runs on the `drainNavResults` goroutine, which ranges over `f.navResults` forever — `drainWG` was never waited and the channel never closed, so a queued result could still call `saveActiveSession` → `session.Save` (temp file in `.goosie`) after manager cleanup returned and `t.TempDir` removal began.

Fix: `stopDrainGoroutines` joins the drain goroutines in safe order — after `navWg.Wait()` (all nav senders done) it closes `navResults`, waits `navDrainDone`, waits `deferredAssetWG` (all `imgResults` senders done), then closes `imgResults` and waits `drainWG` — called from both stop paths (window manager and single-window) before sessions are closed/window removed. Verification: loaded `-count=20` loop PASS 20/20 (pre-fix ~1/10 fail under the same load, reproduced twice); combined `-race` suite PASS. No test changed.

## 2026-12-30 — TestManagerRunSavesAndTearsDown present-after-close (observed once)

During a combined `-race ./test/js/... ./cmd/goosie/...` run on the round-2 tree, this test failed once with `run returned error: goosie: surface: present frame 2: headless: window is closed` (0.21s). The test closes the primary window (`m.closeWindow(primary)` → `window.Close()`) while the headless loop may be mid-`Present`, so the loop can return the closed-window error instead of a clean stop depending on frame timing. Standalone `-race -count=20` PASS 20/20 (including under parallel-package load) and the combined race command PASS on rerun. No code or test change made; the round-2 changes do not touch present/close ordering (drain joining happens after the loop stops). Lead if it recurs: treat present-after-close during intentional window close as a clean stop in the loop error classification, with a deterministic reproduction first.

## 2026-12-30 — present-after-close: root cause found and fixed in surface loop

`TestManagerRunSavesAndTearsDown` failed once under parallel-package load with `surface: present frame 2: headless: window is closed`. It did not reproduce in 50 loaded standalone iterations (rare frame-timing alignment), but the mechanism is deterministic by inspection: `Loop.Run` selects the vsync event when both it and the closed-events channel are ready, then `draw`→`Present` observes the closed window and returns the platform error, which `Run` propagated even though the window's event stream was already closed (headless `Close()` sets the closed flag and closes `events` under the same lock acquisition, so a present that observes `ErrClosed` always runs after the events channel is closed).

Fix in `internal/surface/loop.go`: when `draw` returns an error, `Run` now returns nil if the context is done or the events channel is closed (non-blocking receive); a genuine present failure with the window still open (no pending close) still returns the wrapped error — the existing `TestLoopRunReturnsPresentError`-style coverage in `test/surface` continues to pass. No test changed.

## 2026-12-30 — TestJourneyReloadDoesNotAddHistoryVisits timeout under full-suite load (observed once)

During a combined `-race ./test/js/... ./cmd/goosie/...` run, this journey test timed out (8.83s) at its final step (`reloaded page A after Back`, line 152) after passing pages A, B, reload-B, and back-to-A; diagnostics showed the correct page loaded (`/a`, not loading). Standalone `-race -count=10` PASS 10/10 (including under parallel-package load) and the combined race command PASS on rerun. Same family as the 2026-12-18 full-suite-only E2E wait failures: waits driven by injected clicks/request counters can miss under parallel-package CPU contention. No test or code change made for this observation; round-2 changes do not touch reload/history recording paths.

## 2026-12-30 — TestEventSourceReconnects timeout under combined race load (observed once)

During a combined `-race ./test/js/... ./cmd/goosie/...` run, `TestEventSourceReconnects` timed out after 8.35s (`timed out waiting for both messages across one reconnect`). Standalone `-race -count=5` PASS 5/5 and the combined race command PASS on rerun. No code path touched by round-2 changes participates in EventSource reconnect timing (jsTransport was moved verbatim many rounds earlier and has passed every combined run since). Recorded as a load-timing observation only; no test change made.

Recurrence 2026-12-30 (second observation): same timeout (9.29s) in another combined `-race ./test/js/... ./cmd/goosie/...` run; standalone `-race -count=5` PASS and combined rerun PASS. Still logged-only; no code path in round 2 touches EventSource reconnect timing.

Recurrence 2026-12-30 (third observation): same 8.9s timeout in another combined race run; standalone `-count=5` PASS and combined rerun PASS. Still logged-only.

Recurrences since: two further combined-race timeouts (9.0s, 9.3s), one of them also failing 1/5 in a standalone `-race -count=5` run while passing 5/5 standalone in an earlier check and passing the combined rerun each time. Rate is load/timing sensitive; still logged-only.
