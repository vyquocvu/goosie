package paint_test

import (
	"testing"
)

func TestInlineBoxShadowEmitsOneRingPerLineFragment(t *testing.T) {
	css := `.page{width:300px;margin:20px}` +
		`.narrow{width:90px;margin:20px}` +
		`.s{box-shadow:0 0 0 6px rgba(200,0,0,0.5)}`

	single := srShadowFills(t, css, `<div class="page"><span class="s">one two three four</span></div>`)
	if len(single) != 4 {
		t.Fatalf("single-line inline span emitted %d shadow fills %v, want 4 (one ring for the line fragment, not per text run)", len(single), single)
	}

	wrapped := srShadowFills(t, css, `<div class="narrow"><span class="s">alpha beta gamma delta</span></div>`)
	if len(wrapped) < 8 || len(wrapped)%4 != 0 {
		t.Fatalf("wrapped inline span emitted %d shadow fills %v, want 4 strips per wrapped line fragment (>= 8)", len(wrapped), wrapped)
	}
	if len(wrapped) >= 24 {
		t.Fatalf("wrapped inline span emitted %d shadow fills %v, looks like per-word rings instead of per-line fragments", len(wrapped), wrapped)
	}
}
