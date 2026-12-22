# Local JavaScript tests

These regression tests use Test262 front matter and the [local 0BSD harness](../../internal/jstest/testdata/harness/).
Run them with `go test -short ./...` without a Test262 checkout.
`TestFusionDifferentialScripts` in `internal/runtime/engine` also compares results from
selected scripts across four compilation and execution modes.

Group `.js` files by feature into existing feature directories (or a new directory when adding a
cohesive group of tests for a feature). Avoid adding new catch-all files to `general/` and avoid
creating one-file micro-directories when a broader feature directory fits. Use `assert.sameValue`
for assertions and `negative` metadata for expected uncaught errors. Cross-realm tests can include
`realm-assertions.js`.

Scripts run in both sloppy and strict mode by default. Set `noStrict`, `onlyStrict`, or
`module` in `flags` to select a mode. Async tests add `async` and finish with `$DONE`.

Without `-short`, the runner also compiles scripts with assignment shortcuts disabled and evaluates
each normally compiled script three times in one VM. It compares completion values, assertions,
printed lines, and uncaught stack frames across runs. Objects, functions, and symbols are compared
by type. For repeated evaluation, the runner wraps top-level lexical declarations and their
surrounding statements in a block after any directives. A script that requires a fresh realm sets
`noRepeat` in `flags` and gives a `noRepeatReason`. Module tests run once.

For example, run the local proxy tests with:

```sh
go test . -run '^TestScripts$/^proxy$/'
```

Prefer a test here to a Go test in any package when JavaScript can observe
everything the test checks. Keep tests of Go APIs, host configuration, Go
constants, script completion values, exact source positions, internal state,
garbage collection, and cancellation in Go. Module loader integration tests also
remain in Go.
