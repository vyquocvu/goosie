// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package engine implements the JavaScript virtual machine: the three-tier bytecode interpreter,
// realms, call frames, promise jobs, module loading/linking/evaluation, and ECMAScript abstract
// operations. Values and objects live in internal/runtime/internal/heap, non-reentrant kernels
// in internal/runtime/quiet, and standard library objects in internal/builtin.
//
// Key invariants:
//   - execFast and execQuiet return the PC of the next unexecuted instruction. execQuiet
//     also tells exec whether to resume in execFast or handle the instruction itself.
//   - Context cancellation, internal errors, or panics/runtime.Goexit from host callbacks unwind
//     to the outermost host boundary and permanently poison the agent so execution cannot resume
//     on inconsistent state.
//   - Go restricts direct heap access to internal/runtime and its subpackages.
//     Tests in internal/archtest check polling, context use and non-reentrancy.
package engine
