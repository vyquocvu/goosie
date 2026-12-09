package engine

import (
	"testing"
)

func TestSubBudgetAccountsOnce(t *testing.T) {
	b := &subBudget{}
	if !b.take(maxSubresourceBytes - 1) {
		t.Fatal("near-cap charge refused")
	}
	if b.take(2) {
		t.Error("over-cap charge accepted")
	}
	if b.used != maxSubresourceBytes-1 {
		t.Errorf("used = %d after refused charge, want %d (no spend on failure)", b.used, maxSubresourceBytes-1)
	}
	var nilBudget *subBudget
	if !nilBudget.take(1 << 30) {
		t.Error("nil budget must admit (paths without a session)")
	}
}

func TestInitiatorIsLocal(t *testing.T) {
	if !InitiatorIsLocal("http://localhost:8080") {
		t.Error("expected localhost to be local")
	}
	if !InitiatorIsLocal("http://127.0.0.1/") {
		t.Error("expected 127.0.0.1 to be local")
	}
	if InitiatorIsLocal("https://example.com") {
		t.Error("expected example.com not to be local")
	}
}
