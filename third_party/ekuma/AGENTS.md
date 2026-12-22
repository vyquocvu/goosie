# Working on Ekuma

## Documentation map

- [architecture.md](docs/architecture.md) covers package boundaries, value, object and string
  representations, the three-tier interpreter, polling, host calls and `internal/archtest`.
- [testing.md](docs/testing.md) covers local scripts, Test262, V8, ICU and `EKUMA_NODE_DIFF`.
- [behavior.md](docs/behavior.md) records host-visible behavior, limits and specification notes.
  See also the [host API](README.md#host-api) for VM contracts.
- [distribution.md](docs/distribution.md) lists licenses and third-party notices.
  [license_test.go](license_test.go) checks SPDX headers and notice coverage.
- [_bench/README.md](_bench/README.md) describes the benchmark suites and how to run them.
  [_bench/TUNING.md](_bench/TUNING.md) covers interpreter profiling and dispatch checks.

When changing package boundaries, opcodes, host-visible behavior or limits, update the
corresponding document in the same change. Keep each explanation in one place.

## Fix recurring bugs at the source (three-strike rule)

Before fixing a bug, inspect recent `git log -p` history for the affected files and related
code. **Stop adding point fixes when the same failure recurs.** Before a third patch to
the same file, boundary or mechanism, identify the invariant and enforce it across all paths.

- Put host error and ownership checks in a shared helper. Give promise or module fan-in
  a single transition that releases retained inputs on early settlement.
- Centralize string detachment and `Intl` input validation. Derive fusion predicates used by
  `internal/bytecode` and `internal/runtime/engine` from shared metadata or `//go:generate`.
- Enforce boundaries with Go types or package visibility. Where needed, add a structural
  check in `internal/archtest` or an execution check under `-tags=ekumavalidate`.
- If a recent optimization or refactor caused the recurring failures, propose reverting
  and redesigning it. Keep unrelated optimizations out of bug fixes.

## Core invariants

- Start no goroutines in production code (`TestNoGoroutine`).
- Long loops and bulk operations take a `poll.Poller` or use the active realm's poller.
  Use `poll.Pacer`, `poll.Copy`, `poll.Clear`, `poll.Ranges`, `poll.SortFunc` and `wtf8.Chunks`.
  The plain name always denotes the polled operation. Reserve `Unpolled` for statically
  poll-free paths from context-free exported Go APIs (`TestContextFreeAPINoPoll`).
- A running VM is permanently poisoned if context cancellation stops an operation, an
  operation fails with `*InternalError`, or a host callback panics or calls `runtime.Goexit`.
  If validation rejects a foreign `Value` or `*ScriptError` by panicking before JavaScript
  execution begins, the idle receiving VM must remain usable.
- When `internal/archtest` fails, first use the standard polling, bounding or detachment
  helpers. Add an exception to `internal/archtest/testdata/*.tsv` only if you can prove
  and document a static bound that the helpers cannot express. Keep each file strictly
  sorted and duplicate-free.
- Use `wasm` for architecture-specific code shared by `js/wasm` and `wasip1/wasm`.
  Use `js && wasm` for JavaScript host interop. Respect `limits.SmallAddressSpace` on
  32-bit targets, including `386` and `wasm`.
- Start every `.go` file with `// SPDX-License-Identifier: 0BSD` and
  `// SPDX-FileCopyrightText: <year> Hajime Hoshi` on separate lines. Use the current
  year when creating a file and leave it unchanged on later edits. Preserve the special
  headers for generated and third-party tables identified in `license_test.go`.
- Leave [_bench/RESULTS.md](_bench/RESULTS.md) and the benchmark summary and charts in
  [README.md](README.md) unchanged unless explicitly asked to update them.

## Regression tests

Put fully JavaScript-observable regressions in [`testdata/scripts/`](testdata/scripts/README.md),
even for internal package changes. Keep host API, cancellation, GC retention (`weak.Pointer`),
concurrency and internal unit tests in feature-specific `*_test.go` files. Use
`package <pkg>_test` by default. Never create grab-bag files named after an audit or a wave.

Before changing an existing expectation, verify the exact ECMA-262, ECMA-402 or TC39
proposal step **and** cross-check it against Test262, V8, ICU or Node.js (`EKUMA_NODE_DIFF=1`).

## Verification

Limit builds and tests to four cores total. Use `GOMAXPROCS=4` with `-p 1` or
`GOMAXPROCS=1` with `-p 4`. Run the following from the repository root on hosts that
can execute the target binaries. For `js/wasm`, put `go_js_wasm_exec` on `PATH` and keep
the guest's `GOMAXPROCS` unset or at 1.

```sh
export GOMAXPROCS=1
go vet ./...
go test -p 4 ./...
GOOS=linux GOARCH=386 go vet ./...
GOOS=linux GOARCH=386 go test -p 4 -short ./...
GOOS=js GOARCH=wasm go vet ./...
GOOS=js GOARCH=wasm go test -p 4 ./...
```

Validate bytecode and execution only in touched packages. Substitute the affected package
in this example. Never run `-tags=ekumavalidate` across `./...`. It can take tens of minutes.

```sh
go test -p 4 -short -tags=ekumavalidate ./internal/runtime/engine
```

For `execFast`, `execQuiet` or fusion changes, run `go test -p 4 ./internal/runtime/engine`
without `-short` on amd64 or arm64. Confirm that `TestExecFastPathsCallNothing` passes for
both cross-built binaries (`linux/amd64` and `linux/arm64`) and that `TestTierDispatchSSOT`
matches the dispatch switches to the generated metadata.

## Fast benchmark regression check

Never run unfiltered `go test -bench=. .` at the root. The hundreds of sub-benchmarks in
[bench_test.go](bench_test.go) can take over an hour. Select only the affected hot path,
for example `go test -run '^$' -bench='^BenchmarkParseAdditionChain$' -benchtime=200ms -count=3 .`.

From `_bench`, run the first command before the change and the second after it. Each run
covers V8 benchmark suite v7 and QuickJS microbench in about three minutes. Ekuma alone
always scores `1.00` against itself, so compare both pairs of raw Go benchmark files.

```sh
GOMAXPROCS=2 go run ./cmd/jsbench -engine '^ekuma$' -rounds 1 -results /tmp/ekuma-before
GOMAXPROCS=2 go run ./cmd/jsbench -engine '^ekuma$' -rounds 1 -results /tmp/ekuma-after
benchstat /tmp/ekuma-before/v8.txt /tmp/ekuma-after/v8.txt
benchstat /tmp/ekuma-before/micro.txt /tmp/ekuma-after/micro.txt
```

Without `benchstat`, compare per-benchmark after/before `ns/op` ratios and their geometric
mean for each suite. Recheck noisy outliers on both revisions in fresh results directories.
Use `-suite V8` or `-suite Micro` with `-bench '^Name$' -rounds 3` for the affected benchmark.
