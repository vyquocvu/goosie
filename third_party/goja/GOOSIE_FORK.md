# Goosie Goja fork

This directory is a tracked local fork of `github.com/dop251/goja` at
`v0.0.0-20260926152631-39ec2650adc9`, matching the original version pinned in
the root `go.mod`. The root module's `replace` directive keeps Goja's module
identity unchanged while allowing the engine changes here to be reviewed and
tested with Goosie.

The local changes add resizable `ArrayBuffer` and growable `SharedArrayBuffer`
construction and resizing, dynamic typed-array/DataView tracking and
out-of-bounds state, and a narrow host API for structured-clone metadata. This
fork does not implement cross-agent shared-memory/atomic semantics for
`SharedArrayBuffer`.

Async iteration is implemented locally: `for await...of` (parser, AST and
compiler support with awaited iterator closing on break/continue/return/
throw paths), async generator functions and methods in all forms (including
object-literal `async *` methods), `Symbol.asyncIterator` with the
`%AsyncIteratorPrototype%`, `%AsyncGeneratorPrototype%` and
`%AsyncGeneratorFunction%` intrinsic chain, an `asyncGeneratorObject` with a
FIFO request queue for concurrent `next`/`return`/`throw` calls, and `yield*`
delegation to synchronous and asynchronous iterators inside async generators.
One further local safety and conformance fix: `var` declarations that shadow
destructuring parameter bindings are accepted in pattern-parameter functions
(the `isArg` exemption in `checkVarConflict` is resolved by scope instead),
including synthesising the `arguments` binding for a bare `var arguments;` in
such functions. The compiler also memoises constant-folding results, so a
left-deep chain of logical or nullish operators is evaluated once per node
instead of exponentially many times; this keeps `eval` of minified guard chains
from stalling a page.

Run Goja's package tests from the repository root with:

```sh
go test github.com/dop251/goja -count=1
```

When updating Goja, compare this directory against the chosen upstream revision
and reapply or upstream the local changes before changing the pinned version.
