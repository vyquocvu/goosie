package style_test

import (
	"fmt"
	"testing"

	"github.com/vyquocvu/goosie/internal/style"
)

func paddingSides(cs *style.ComputedStyle) [4]float32 {
	return [4]float32{cs.PaddingTop, cs.PaddingRight, cs.PaddingBottom, cs.PaddingLeft}
}

func TestSafeAreaEnvEachSideIsZero(t *testing.T) {
	const html = `<html><body><div>box</div></body></html>`
	sides := []string{"top", "right", "bottom", "left"}
	for i, side := range sides {
		sheet := fmt.Sprintf(`div { padding-%s: env(safe-area-inset-%s); }`, side, side)
		cs := styleFor(t, html, sheet, "div")
		got := paddingSides(cs)
		if got[i] != 0 {
			t.Errorf("padding-%s = %v, want 0", side, got[i])
		}
		for j, v := range got {
			if j != i && v != 0 {
				t.Errorf("padding-%s side %d = %v, want 0", side, j, v)
			}
		}
	}
}

func TestEnvFallbackUsedForUnknownName(t *testing.T) {
	const html = `<html><body><div>box</div></body></html>`
	cs := styleFor(t, html, `div { padding-left: env(not-an-env, 12px); }`, "div")
	if cs.PaddingLeft != 12 {
		t.Errorf("padding-left = %v, want 12", cs.PaddingLeft)
	}
}

func TestEnvFallbackChain(t *testing.T) {
	const html = `<html><body><div>box</div></body></html>`
	cs := styleFor(t, html, `div { padding-left: env(unknown-a, env(unknown-b, 12px)); }`, "div")
	if cs.PaddingLeft != 12 {
		t.Errorf("padding-left = %v, want 12", cs.PaddingLeft)
	}
}

func TestEnvKnownNameIgnoresFallback(t *testing.T) {
	const html = `<html><body><div>box</div></body></html>`
	cs := styleFor(t, html, `div { padding-left: env(safe-area-inset-left, 99px); }`, "div")
	if cs.PaddingLeft != 0 {
		t.Errorf("padding-left = %v, want 0", cs.PaddingLeft)
	}
}

func TestEnvWithoutFallbackIsInvalid(t *testing.T) {
	const html = `<html><body><p>text</p></body></html>`
	p := styleFor(t, html, `body { color: #112233 } p { color: env(no-such-env) }`, "p")
	if want := col(0x11, 0x22, 0x33, 0xff); p.Color != want {
		t.Errorf("color = %+v, want %+v (the inherited color)", p.Color, want)
	}
	cs := styleFor(t, html, `p { padding-left: env(no-such-env) }`, "p")
	if cs.PaddingLeft != 0 {
		t.Errorf("padding-left = %v, want 0 (the initial value)", cs.PaddingLeft)
	}
}

func TestEnvInsideShorthand(t *testing.T) {
	const html = `<html><body><div>box</div></body></html>`
	cs := styleFor(t, html, `div { margin: env(safe-area-inset-top) 10px; }`, "div")
	if cs.MarginTop != 0 || cs.MarginRight != 10 || cs.MarginBottom != 0 || cs.MarginLeft != 10 {
		t.Errorf("margins got (%v, %v, %v, %v), want (0, 10, 0, 10)",
			cs.MarginTop, cs.MarginRight, cs.MarginBottom, cs.MarginLeft)
	}
}

func TestEnvInsideCalc(t *testing.T) {
	const html = `<html><body><div>box</div></body></html>`
	cs := styleFor(t, html, `div { padding-left: calc(env(safe-area-inset-left) + 10px); }`, "div")
	if cs.PaddingLeft != 10 {
		t.Errorf("padding-left = %v, want 10", cs.PaddingLeft)
	}
}

func TestEnvInsideCustomProperty(t *testing.T) {
	const html = `<html><body><p>text</p></body></html>`
	sheet := `:root { --pad: env(safe-area-inset-top, 9px); } p { padding-left: var(--pad); }`
	cs := styleFor(t, html, sheet, "p")
	if cs.PaddingLeft != 0 {
		t.Errorf("padding-left = %v, want 0", cs.PaddingLeft)
	}
}

func TestAppleSectionPromoPadding(t *testing.T) {
	const html = `<html><body><div class="section-promo">promo</div></body></html>`
	const sheet = `.section-promo { padding: env(safe-area-inset-top) 12px 12px; }`
	cs := styleFor(t, html, sheet, "div")
	got := paddingSides(cs)
	want := [4]float32{0, 12, 12, 12}
	if got != want {
		t.Errorf("padding got %v, want %v", got, want)
	}
}
