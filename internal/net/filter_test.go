package net

import (
	"testing"
)

func TestFilterEngineBasic(t *testing.T) {
	fe := NewFilterEngine()
	if !fe.IsEnabled() {
		t.Error("FilterEngine should be enabled by default")
	}
	fe.SetEnabled(false)
	if fe.IsEnabled() {
		t.Error("FilterEngine should be disabled after SetEnabled(false)")
	}
	fe.SetEnabled(true)

	fe.AddDomain("ads.example.com")
	fe.AddWhitelistDomain("safe.ads.example.com")
	fe.AddRule("tracker.js")

	blocked, _ := fe.ShouldBlock("https://ads.example.com/banner.png")
	if !blocked {
		t.Error("expected ads.example.com to be blocked")
	}

	whitelisted, _ := fe.ShouldBlock("https://safe.ads.example.com/banner.png")
	if whitelisted {
		t.Error("expected safe.ads.example.com to be whitelisted")
	}
}
