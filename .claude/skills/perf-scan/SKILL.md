---
name: perf-scan
description: Use when measuring Goosie performance on real pages, scanning for slow-path or bad code, or building the perf/code-quality backlog. Setup phase only — measure, scan, backlog; do not fix code.
---

# Perf & code-quality scan (setup phase)

Canonical rules live in `docs/perf-scan/` (README plan, flow, scan-rules, backlog) plus the pointer in `AGENTS.md`, so every agent can follow them. This skill is the Claude adapter, like `/verify`. Read the approved-base `docs/perf-scan/README.md` first.

## Hard boundaries of this phase

- Measure + scan + backlog only. Do not edit production code, tests, gates, thresholds, goldens, or the standards tiers to make evidence look better.
- Never measure with a stale `./goosie` or `bin/` binary. Build fresh from the working tree into a temp dir, and record commit + dirty state with every number.
- No duration assertions in the gate suite; the baseline harness is report-only measurement.
- A finding without a runnable reproduction command and numbers is "unverified", not a backlog item.

## Workflow

1. Run the harness (fresh build, fixed URL set, evidence dir with meta/results/time logs):

```sh
scripts/perf-baseline.sh
PERF_ONLY_FIRST=1 scripts/perf-baseline.sh   # quick harness smoke
```

2. For any page over the thresholds in `docs/perf-scan/README.md`, profile while it runs (`sample <pid> 5` on macOS, or a SIGQUIT dump), then verify the hot chain by reading the named functions — do not trust codegraph output alone in this repo; it has returned symbols from a foreign tree.
3. Scan your assigned slice with the rule catalog in `docs/perf-scan/scan-rules.md`. Reuse existing defect IDs from `docs/qa-open-defects.json` instead of opening duplicates.
4. Hand findings to a reviewer role (a different pass/agent) that re-runs your reproduction command and classifies Important / Nit / Pre-existing per `REVIEW.md`.
5. Only `verified` findings enter `docs/perf-scan/backlog.md`, with the closing condition stated as a before/after measurement using this same harness.

Stop a slice when every applicable rule has run (including "no finding"), and stop the phase when the baseline is reproducible by another agent and the backlog is ranked. Never retry-until-green, add sleeps, or relax a threshold in this phase.
