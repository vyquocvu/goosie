package main

import (
	"net/url"
	"path/filepath"
	"testing"
)

func TestDevLoopInteractionOracle(t *testing.T) {
	b := newBrowserE2E(t)
	filename, err := filepath.Abs("../../testdata/dev-loop/html-interaction.html")
	if err != nil {
		t.Fatal(err)
	}
	fixture := (&url.URL{Scheme: "file", Path: filename}).String()
	b.navigateViaAddressBar(t, fixture)
	b.waitFor(t, "shared interaction fixture", func() bool {
		_, found := findAXNode(b.window.AccessibilityTree(), "open")
		tab := b.f.tabMgr.Active()
		return found && tab != nil && tab.URL() == fixture && tab.Session() != nil && !tab.Loading()
	})
	cw := b.f.window.(*chromeWindow)
	b.click(t, 32, cw.chromeHeight()+16)
	b.pressKey(t, '\t')
	b.pressKey(t, ' ')
	c := b.f.tabMgr.Active().Session()
	b.waitFor(t, "interaction input processed", func() bool {
		value, err := c.EvaluateJS(`typeof qaState==="function" && document.activeElement.id==="flag" && document.getElementById("flag").checked`)
		return err == nil && value == "true"
	})
	state, err := c.EvaluateJS("qaState()")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("DEV_LOOP_INTERACTION_STATE=%s", state)
}
