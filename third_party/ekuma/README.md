# Ekuma

[![Go Reference](https://pkg.go.dev/badge/github.com/hajimehoshi/ekuma.svg)](https://pkg.go.dev/github.com/hajimehoshi/ekuma)

Ekuma is a JavaScript engine written in pure Go. Its bytecode interpreter runs without a JIT. It
implements nearly all of ES2026. The Go API is unstable. See [Status](#status).

<!--
Maintainers: When Ekuma v1 is released, remove the sentence
"The Go API is unstable." and this comment.
-->

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/hajimehoshi/ekuma"
)

func main() {
	ctx := context.Background()
	var vm ekuma.VM
	script, err := vm.ParseScript(ctx, "hello.js", `"Hello, " + ["wor", "ld"].join("")`)
	if err != nil {
		log.Fatalf("parse: %v", err)
	}
	result, err := script.Evaluate(ctx)
	if err != nil {
		log.Fatalf("evaluate: %v", err)
	}
	fmt.Println(result.String()) // Hello, world
}
```

The zero value of `ekuma.VM` is ready to use. A `VM` must not be copied after first use.

## Performance

<!-- BEGIN jsbench charts -->

![Benchmark time relative to Ekuma in the V8 benchmark suite v7](_bench/results/darwin_arm64/v8-benchmark-suite-time.svg?v=DY6T5XDV3T)

![Benchmark time relative to Ekuma in the QuickJS microbench](_bench/results/darwin_arm64/quickjs-microbench-time.svg?v=JGFJXXCLCA)

<!-- END jsbench charts -->

Each value is the geometric mean of the median time ratios to Ekuma for each benchmark
across three rounds of the suite. Lower is faster.

<!-- BEGIN jsbench summary -->

```
                          V8 benchmark    QuickJS
                          suite v7        microbench      Version
Ekuma                      1.00            1.00           v0.6.0-alpha.0.20261220050859-b0275bc747ad
goja                       8.78           10.8            v0.0.0-20261218234239-9cb56fad7b37
Sobek                     11.0            11.4            v0.0.0-20261214135830-32fe722227d3
moejs                      1.44            2.33           v0.1.1
Paserati                   7.20            9.17  (72/74)  v0.10.1
otto                      52.4    (9/10)    n/a           v0.5.1
go-quickjs (interpreter)   1.03            0.929          v0.48.0
go-quickjs (JIT)           0.312           0.496          v0.48.0
modernc.org/quickjs        4.67            5.28           v0.28.0
BeastJS                    1.36            1.42           v0.36.0
QJS                       11.0    (6/10)  12.3   (69/74)  v0.0.6
QuickJS (C)                2.44            2.08           v0.0.0-20260604125329-3d5e064e9dd6
go-spidermonkey            6.26            7.77           v0.5.0
v8go (interpreter)         1.35            1.39           v0.46.0
v8go (JIT)                 0.0731          0.262          v0.46.0
```

Measured on 2026-12-20: Apple M3 Pro, macOS 27.2, go1.27.4.

<!-- END jsbench summary -->

`(k/n)` means that the engine and Ekuma both completed k of n benchmarks. The mean covers
those paired results. See the [benchmark method](_bench/README.md#method),
[individual results](_bench/RESULTS.md), and [Ekuma CPU profile](_bench/TUNING.md#cpu-profiling).

## Differences from other engines for Go

<!--
Maintainers: When updating engine versions in _bench/go.mod, check the Latest
release column below and update release versions and dates as needed. The
Performance section records the engine versions used for its measurements.
-->

| Engine | Latest release | Implementation | Execution strategy | Pure Go | Host platforms | ECMAScript | Modules | `Intl` | `Temporal` |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Ekuma | v0.6.0 (2026-12-20) | Written in Go | Bytecode interpreter | ✅ | Go targets | ES2026 | ✅ | ✅ | ✅ |
| [goja](https://github.com/dop251/goja) | None | Written in Go | Bytecode interpreter | ✅ | Go targets | ES5.1, and much of ES2015 and later | ❌ | ❌ | ❌ |
| [Sobek](https://github.com/grafana/sobek) | None | Written in Go | Bytecode interpreter | ✅ | Go targets | ES5.1, and much of ES2015 and later | ⚠️ Experimental | ❌ | ❌ |
| [moejs](https://github.com/MoeForge/moejs) | v0.1.1 (2026-11-15) | Written in Go | Bytecode interpreter | ✅ | Go targets | Much of modern ECMAScript | ✅ | ⚠️ Partial | ❌ |
| [Paserati](https://github.com/nooga/paserati) | v0.10.1 (2026-10-23) | TypeScript runtime written in Go | Bytecode interpreter | ✅ | Go targets | Much of modern ECMAScript | ✅ | ⚠️ Partial | ⚠️ ISO calendar only |
| [otto](https://github.com/robertkrimen/otto) | v0.5.1 (2024-11-05) | Written in Go | AST interpreter | ✅ | Go targets | ES5 | ❌ | ❌ | ❌ |
| [go-quickjs](https://github.com/go-quickjs/go-quickjs) | v0.48.0 (2026-12-14) | Written in Go with generated assembly | Bytecode interpreter with an optional JIT | ✅ | Go targets without JIT<br>JIT on `linux/amd64`, `linux/arm64`, `darwin/arm64`, `windows/amd64` | Most of ES2026 | ✅ | ✅ | ✅ |
| [modernc.org/jit/js](https://pkg.go.dev/modernc.org/jit/js) | v0.6.0 (2026-12-07) | QuickJS, translated from C to Go | Bytecode interpreter with a JIT | ✅ | `linux/amd64` | ES2023 | ✅ | ⚠️ `DateTimeFormat` and `NumberFormat` in en-US | ❌ |
| [modernc.org/quickjs](https://pkg.go.dev/modernc.org/quickjs) | v0.28.0 (2026-12-07) | QuickJS, translated from C to Go | Bytecode interpreter | ✅ | macOS, FreeBSD, Windows (`amd64`, `arm64`)<br>Linux (`386`, `amd64`, `arm`, `arm64`, `loong64`, `ppc64le`, `riscv64`, `s390x`) | ES2023 | ✅ | ⚠️ `DateTimeFormat` and `NumberFormat` in en-US | ❌ |
| [BeastJS](https://github.com/liustack/beastjs) | v0.36.0 (2026-12-05) | QuickJS, compiled to Go assembly | Bytecode interpreter | ✅ | Linux, macOS, Windows (`amd64`, `arm64`) | ES2023 | ✅ | ✅ | ✅ |
| [QJS](https://github.com/fastschema/qjs) | v0.0.6 (2025-10-28) | QuickJS-ng, compiled to WebAssembly and run by wazero | Bytecode interpreter, with wazero AOT where available | ✅ | [wazero targets](https://github.com/wazero/wazero/blob/v1.9.0/README.md#platform) | ES2023 | ✅ | ❌ | ❌ |
| [go-spidermonkey](https://github.com/goccy/go-spidermonkey) | v0.5.0 (2026-07-27) | SpiderMonkey, compiled to WebAssembly and translated to Go | Bytecode interpreter (SpiderMonkey’s Portable Baseline Interpreter) | ✅ | Go targets | Much of modern ECMAScript | ✅ | ⚠️ Partial locale coverage | ✅ |
| [v8go](https://github.com/tommie/v8go) | v0.46.0 (2026-12-19) | Bindings to V8 | JIT compiler, or bytecode interpreter with `--jitless` | ❌ | Android, Linux, macOS (`amd64`, `arm64`)<br>Windows (`amd64`) | ES2025 | ❌ | ✅ | ❌ |

“Go targets” indicates that the core engine has no explicit OS or architecture allowlist.

Ekuma uses a register-based interpreter, hidden classes, inline property caches, dense arrays,
and compact values. JavaScript calls reuse interpreter stack space, including proper tail calls.
See [architecture.md](docs/architecture.md) for implementation details.

## Host API

The Go API follows [`syscall/js`](https://pkg.go.dev/syscall/js) for working with values and
functions. JavaScript exceptions return to Go as errors. Operations that parse source or
can run JavaScript or pending jobs accept a `context.Context`. If a context stops a call,
an internal operation fails with `*ekuma.InternalError`, or a host callback panics or calls
`runtime.Goexit`, discard the VM.

- Parsed scripts can be evaluated repeatedly. Redeclaring a top-level `let`, `const`, or `class`
  throws a SyntaxError. To reuse parsing across VMs, use `ParseUnboundScript` or
  `ParseUnboundModule` and bind the result in each VM.
- `VM.SetModuleLoader` supplies a synchronous loader for static and dynamic imports.
  `Module.Evaluate` returns a promise. Synthetic modules expose host-provided values.
- `VM.NewRealm` creates a global object with its own built-ins. Realms in a VM share values,
  jobs, and settings. Use separate VMs for independent environments. Passing strings, symbols,
  objects, functions, or modules owned by one VM into another VM panics.
- `VM.NewPromise` creates a promise and resolver. Pending jobs run before the outermost Go call
  that runs JavaScript returns. `VM.SetUnhandledRejection` reports unhandled rejections. Use
  `VM.AwaitJobs` for asynchronous notifications and `VM.WithContinuationData` to carry host state
  across promise continuations.
- `VM.SetTimeZone`, `VM.SetClock`, and `VM.SetRandomSource` allow the host to control time and
  `Math.random`. The clock and random source must not call back into the VM.
- Ekuma starts no goroutines of its own. VMs on different goroutines can share the memory of a
  `SharedArrayBuffer`. `VM.SetCanBlock` enables blocking with `Atomics.wait`.

See the [package documentation](https://pkg.go.dev/github.com/hajimehoshi/ekuma) for API details.

### Intl

Import the optional `intl` package to enable `Intl`, locale-aware string and formatting
methods, and additional `Temporal` calendars in every VM.

```go
import _ "github.com/hajimehoshi/ekuma/intl"
```

With Go 1.27.4 and default build flags, the import increases the hello-world binary
from 12.3 to 21.1 MiB on macOS arm64 and from 15.9 to 25.1 MiB on `js/wasm`.
`VM.SetLocale` overrides the host default locale.
See the [intl package documentation](https://pkg.go.dev/github.com/hajimehoshi/ekuma/intl).

## Execution limits

Use a context with a deadline to cancel script execution and the promise jobs it runs.
Property operations such as `Value.Get` and `Value.Set` can run JavaScript through getters,
setters, or proxies, and module operations such as `Module.LoadRequestedModules`, `Module.Link`,
and `Module.Namespace` can also run pending jobs. Parsing operations (`VM.ParseScript`,
`VM.ParseModule`, `VM.ParseJSONModule`, `ParseUnboundScript`, and `ParseUnboundModule`) run no
pending jobs, but still accept a context so large inputs can be bounded with a deadline. Give these
operations a deadline when working with values or inputs from unreliable scripts. Host callbacks
(`Func`, `VM.SetUnhandledRejection`, `VM.SetModuleLoader`, and `VM.SetImportMeta`) receive the
active context, and reentrant calls made inside them also inherit the outer call's context.

Each VM runs in the host process. For untrusted scripts, run Ekuma in a separate process
with operating-system resource limits. See [Missing](#missing) for the current gaps in
per-VM resource controls.

## Status

53,782 of the 53,795 tests of [test262](https://github.com/tc39/test262) pass (99.98%). The other
13 fail for known reasons, which [`test262-failures.txt`](internal/jstest/testdata/test262-failures.txt) lists.

Ekuma also checks `Intl`, Unicode normalization, and `Temporal` against ICU 78.3 and 79.1
fixtures. The ICU run had no unexpected failures. See the [conformance results](docs/testing.md#icu-conformance-results)
and [coverage inventory](internal/icutest/upstream-inventory.md).

### Implemented

- Nearly all of the syntax and standard library up to ES2026 and Annex B, with `RegExp` on its own
  backtracking engine
- Features that reached Stage 4 after ES2026: `Temporal`, explicit resource management,
  `Atomics.pause`, `Iterator.zip` and `Iterator.zipKeyed`, and the `chunks`, `windows`,
  `includes` and `join` methods of `Iterator.prototype`
- These proposals, which have not reached Stage 4 and are not yet standard, are always enabled:
  - `import defer`
  - `import source`, `import.source()` and `%AbstractModuleSource%` (Source Phase Imports)
  - `Promise.allKeyed` and `Promise.allSettledKeyed` (Await Dictionary)
  - The `immutable` getter and the `sliceToImmutable` and `transferToImmutable` methods of
    `ArrayBuffer.prototype` (Immutable ArrayBuffer)
  - The `Error.prototype.stack` accessor (Error Stack Accessor)
  - `RegExp.$1` to `RegExp.$9`, and the `input`, `lastMatch`, `lastParen`, `leftContext` and
    `rightContext` properties of `RegExp` with their `$` aliases (Legacy RegExp features)
  - `ShadowRealm`
  - Decorators, auto-accessors (`accessor`) and decorator metadata (`Symbol.metadata`)
  - Private fields, methods and accessors cannot be added to an object that is not extensible
    (Non-extensible Applies to Private)

### Notes on behavior

- `Date`, `Temporal`, and `Intl.DateTimeFormat` use the local time zone by default. IANA time zone
  and link tables track a pinned tzdata release, while transition rules come from the host OS or
  Go's `zoneinfo` source.
- Generated Unicode tables use Unicode 17.0.0. Some character classification and case helpers
  use Go's `unicode` package.
- Without [Intl](#intl), `Temporal` supports only the `iso8601` calendar, and locale-sensitive
  string and formatting methods use locale-independent fallbacks.
- A BigInt has at most 2^30 bits. A `RegExp` match whose backtracking state exceeds a fixed limit
  throws a RangeError.
- Source phase imports throw a SyntaxError because the host API cannot supply a module source.
- A `WeakMap` or `WeakSet` entry is stored with its key. A value referring back to its `WeakMap`
  can keep the map alive as long as the key is alive.

See [behavior.md](docs/behavior.md) for detailed behavior and compatibility differences.

### Missing

Host API for these, some of which the engine has and only the tests use:

- Providing a module source object for `import source` and `import.source()`
- Property descriptors, and listing the keys of an object
- Limits on stack depth or memory, and statistics of the memory that a VM uses

## Running the tests

```sh
go test ./...
```

Use `go test -short ./...` to skip the external suites. See [testing.md](docs/testing.md) for
conformance suite setup and regression testing guidelines.

## License

Ekuma's code is licensed under [0BSD](LICENSE). All distributions must include the
[Unicode copyright and permission notice](internal/unicode/LICENSE). See the
[distribution notices](docs/distribution.md) for additional data and dependency notices.
