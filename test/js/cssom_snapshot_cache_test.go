package js_test

import (
	"testing"
)

func TestCSSOMOverlaySnapshotIsCachedUntilMutation(t *testing.T) {
	r := cssomRuntime(t)
	_ = r.CSSOMOverlaySnapshot()
	if allocs := testing.AllocsPerRun(25, func() { _ = r.CSSOMOverlaySnapshot() }); allocs > 0 {
		t.Fatalf("CSSOMOverlaySnapshot allocated %.1f objects per call with no mutation; want 0: the snapshot must be reused until a CSSOM/DOM mutation bumps its revision", allocs)
	}
}

func TestCSSOMOverlaySnapshotSeesStyleInsertion(t *testing.T) {
	r := cssomRuntime(t)
	before := len(r.CSSOMOverlaySnapshot().Sheets)
	if _, err := r.Evaluate(`document.head.appendChild(document.createElement('style')).textContent = 'p.new { color: rgb(1,2,3); }'`); err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	after := len(r.CSSOMOverlaySnapshot().Sheets)
	if after != before+1 {
		t.Fatalf("sheets after style insertion = %d, want %d: the owner cache must invalidate on DOM mutation", after, before+1)
	}
}
