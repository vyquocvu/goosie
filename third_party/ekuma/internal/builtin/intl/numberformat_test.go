// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package intl

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestResolveNumberingSystemLocaleValidation(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	for _, valid := range []string{"latn", "LATN", "arab", "hanidec"} {
		opts := cx.NewOrdinaryObject()
		cx.CreateDataPropertyOrThrow(opts, value.NamedKey(cx.Intern("numberingSystem")), cx.NewString(wtf8.String(valid)))
		fn := cx.NewFunction("resolve", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
			res := resolveNumberingSystemLocale(cx, []string{"en"}, opts)
			return cx.NewString(wtf8.String(res.Values[0]))
		})
		if _, err := cx.HostCall(fn, value.Undefined, nil); err != nil {
			t.Errorf("resolveNumberingSystemLocale(%q) unexpected error: %v", valid, err)
		}
	}
	for _, invalid := range []string{"", "ab", "123456789", "\u212aatn", "la\u00e9n", "latn_"} {
		opts := cx.NewOrdinaryObject()
		cx.CreateDataPropertyOrThrow(opts, value.NamedKey(cx.Intern("numberingSystem")), cx.NewString(wtf8.String(invalid)))
		fn := cx.NewFunction("resolve", func(cx *engine.ExecutionContext, _ value.Value, _ []value.Value) value.Value {
			_ = resolveNumberingSystemLocale(cx, []string{"en"}, opts)
			return value.Undefined
		})
		if _, err := cx.HostCall(fn, value.Undefined, nil); err == nil {
			t.Errorf("resolveNumberingSystemLocale(%q) succeeded, want RangeError", invalid)
		}
	}
}

func BenchmarkResolveNumberingSystemLocale(b *testing.B) {
	cx, _ := engine.NewExecutionContext(nil)
	for _, nu := range []string{"latn", "LATN"} {
		opts := cx.NewOrdinaryObject()
		cx.CreateDataPropertyOrThrow(opts, value.NamedKey(cx.Intern("numberingSystem")), cx.NewString(wtf8.String(nu)))
		b.Run(nu, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = resolveNumberingSystemLocale(cx, []string{"en"}, opts)
			}
		})
	}
}
