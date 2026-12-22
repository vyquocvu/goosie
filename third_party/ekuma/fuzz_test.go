// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hajimehoshi/ekuma"
)

func FuzzEvalShortBudget(f *testing.F) {
	seeds := []string{
		"1 + 2",
		"for (;;) {}",
		"function f(n) { return n <= 1 ? 1 : f(n - 1) + f(n - 2); } f(10)",
		"const a = [1, 2, 3]; a.map(x => x * 2).reduce((s, x) => s + x, 0)",
		"new Proxy({}, { get(t, k) { return String(k); } }).hello",
		"Promise.resolve(1).then(x => x + 1)",
		"class C { #x = 1; get x() { return this.#x; } } new C().x",
		"try { throw new TypeError('boom'); } catch (e) { e.stack }",
		"export const x = 42; export default x + 1;",
		"let s = 'a'; for (let i = 0; i < 20; i++) s += s;",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > 8<<10 {
			t.Skip("too long")
		}
		const budget = 15 * time.Millisecond

		checkResult := func(vm *ekuma.VM, evaluated bool, v ekuma.Value, err error) {
			if err == nil {
				_ = v.String()
				return
			}
			if se, ok := errors.AsType[*ekuma.ScriptError](err); ok {
				_ = se.Error()
				_ = se.Value.String()
				return
			}
			if _, ok := errors.AsType[*ekuma.SyntaxError](err); ok {
				_ = err.Error()
				return
			}
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				_ = v.String()
				if evaluated {
					checkUnusable(t, func() { vm.Global() })
				}
				return
			}
			t.Fatalf("unexpected error type %T: %v", err, err)
		}

		// Evaluate as a script.
		{
			var vm ekuma.VM
			ctx, cancel := context.WithTimeout(t.Context(), budget)
			s, err := vm.ParseScript(ctx, "fuzz.js", src)
			if err != nil {
				checkResult(&vm, false, ekuma.Undefined(), err)
			} else {
				v, err := s.Evaluate(ctx)
				checkResult(&vm, true, v, err)
			}
			cancel()
		}

		// Evaluate as a module.
		{
			var vm ekuma.VM
			ctx, cancel := context.WithTimeout(t.Context(), budget)
			m, err := vm.ParseModule(ctx, "fuzz.mjs", src)
			if err != nil {
				checkResult(&vm, false, ekuma.Undefined(), err)
			} else {
				p, err := m.Evaluate(ctx)
				checkResult(&vm, true, p, err)
				if err == nil {
					if state, reason := p.PromiseState(); state == ekuma.PromiseRejected {
						_ = (&ekuma.ScriptError{Value: reason}).Error()
						_ = reason.String()
					}
				}
			}
			cancel()
		}
	})
}
