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
