package main

import (
	"github.com/vyquocvu/goosie/internal/browser"
	"github.com/vyquocvu/goosie/internal/toolbar"
)

func navigationSchemeAllowed(source, target string) bool {
	return browser.NavigationSchemeAllowed(source, target)
}

func sameDocumentURL(current, target string) bool {
	return browser.SameDocumentURL(current, target)
}

func historyStateAt(seed historySeed, h *toolbar.History) []byte {
	if h == nil {
		return nil
	}
	_, states, _, index := h.Snapshot()
	return browser.HistoryStateAt(seed.Index, seed.States, index, states)
}
