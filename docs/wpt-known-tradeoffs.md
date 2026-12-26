# WPT known tradeoffs

## DOMContentLoaded versus a timer queued from a defer script

### The contradiction

Two WPT files assert opposite orders for the same pair of tasks: the
`DOMContentLoaded` event and one 0 ms timer queued while a defer script runs.

`html/syntax/parsing/DOMContentLoaded-defer.html`, through
`support/DOMContentLoaded-defer.js`, asserts that the defer-queued timer runs
before `DOMContentLoaded`:

```js
assert_false(dcl, "DOMContentLoaded should not have fired before executing " +
                  "a task queued from a defer script");
```

It then queues a second timer from inside the first and asserts `dcl` is true
there. The first-timer assertion is the load-bearing one.

`html/syntax/parsing/DOMContentLoaded-defer-task-order.tentative.html` asserts
the opposite for its defer-queued timer:

```js
assert_array_equals(order, ["defer", "DOMContentLoaded", "timeout"]);
```

Upstream records the conflict itself: the tentative file links
https://github.com/web-platform-tests/wpt/issues/4267 and states that the order
between `DOMContentLoaded` (queued on the DOM manipulation task source) and a
timer task is not specified, and that `DOMContentLoaded-defer.html` asserts the
opposite order.

### Why no deterministic schedule passes both

The two scenarios are indistinguishable on every feature the engine can
principally observe:

| Feature | Older test | Tentative test |
| --- | --- | --- |
| Task queued from | defer script | defer script |
| Delay | 0 ms via `t.step_timeout` | 0 ms via `t.step_timeout` |
| Timer nesting level | 1 | 1 |
| `DOMContentLoaded` listener registration | before the defer script runs | before the defer script runs |
| Timer call path | `Test.prototype.step_timeout` → `setTimeout` | `Test.prototype.step_timeout` → `setTimeout` |

The remaining differences are not semantic: the defer script's URL
(`support/DOMContentLoaded-defer.js` versus a `data:` URL), whether the
scheduling call sits inside a synchronous `t.step(...)` callback or at the top
level of the defer script, and the shape of the timer callback. Distinguishing
on any of those — script URL, caller frame, or callback identity — would be
keying behaviour to test identity, not to a task-source rule, and would silently
break for any real page with the same structure. There is also no third
ordering to exploit: `DOMContentLoaded` fires once and the defer-queued timer
fires once, so at startup the two tasks are totally ordered one way or the
other.

### Chosen order and code path

Goosie follows the HTML "the end" steps and the tentative test: deferred
scripts execute, `DOMContentLoaded` is dispatched, then one defer-queued timer
runs, then `load`. This is the order commit `41a18adf` established; Blink and
WebKit behave the same way, and upstream issue 4267 describes the older test's
expectation as likely wrong.

The path runs through three declarations:

- `RunParserDeferScriptForNode` in `internal/js/document_write.go` sets
  `inDeferScript` while a defer script executes.
- The `setTimeout`/`setInterval` closures installed by `setupTimers` in
  `internal/js/js.go` stamp timers created in that window with `fromDefer`.
- `NewSession` in `internal/engine/engine.go` calls
  `FireDocumentDOMContentLoaded` (declared in
  `internal/js/window_events.go`) before `TickDeferredTimer` (declared in
  `internal/js/js.go`), which runs at most one due `fromDefer` timer.

### Evidence

Fresh build in this worktree (`go build -trimpath -ldflags "-s -w" -o ./goosie
./cmd/goosie`), each file run twice as a single
(`WPT_RUN_SUITE=1 WPT_DIRS=html/syntax/parsing WPT_INCLUDE=<file>`):

- `DOMContentLoaded-defer.html`: fail both runs (0 passed / 1 failed), with
  `assert_false: DOMContentLoaded should not have fired before executing a
  task queued from a defer script expected false got true`.
- `DOMContentLoaded-defer-task-order.tentative.html`: pass both runs
  (1 passed / 0 failed).

As a control, temporarily swapping the two calls in `NewSession` (timer before
`DOMContentLoaded`) flipped both outcomes exactly: the older test passed and
the tentative test failed on `assert_array_equals` expecting
`["defer", "DOMContentLoaded", "timeout"]`. The swap was reverted; no source
change remains. This confirms the failure is the ordering choice itself, not a
second bug.

Aggregate baseline `/tmp/wpt-final-C3/results.json` (commit `11ae8c11…`, the
same tree shape as aggregate27) shows the same split in the full corpus:
tentative file pass, older file the single failure (1060 passed / 1 failed /
90 skipped / 0 errored of 1151).

### Revisit trigger

Revisit — and flip the startup order in `NewSession` if needed — when upstream
resolves issue 4267 by changing one of the two tests. Until then, the older
file's single failure is an accepted, documented tradeoff, not a regression to
chase with test-specific branching.
