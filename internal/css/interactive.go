package css

import (
	"strings"
	"sync"
	"sync/atomic"

	"github.com/vyquocvu/goosie/internal/dom"
)

const (
	InteractiveHover uint8 = 1 << iota
	InteractiveFocus
	InteractiveFocusVisible
	InteractiveActive
)

var (
	hoverState sync.Map

	focusState sync.Map

	focusVisibleState sync.Map

	focusHostState sync.Map

	keyboardModality atomic.Bool
	keyboardByDoc    sync.Map

	activeState sync.Map

	interactiveStateSeq atomic.Uint64
)

func init() {
	keyboardModality.Store(true)
}

func InteractiveStateSeq() uint64 {
	return interactiveStateSeq.Load()
}

func SnapshotInteractiveStates(doc *dom.Document) map[*dom.Node]uint8 {
	var out map[*dom.Node]uint8
	record := func(n *dom.Node, bit uint8) {
		if n == nil || (doc != nil && n.Doc != doc) {
			return
		}
		if out == nil {
			out = make(map[*dom.Node]uint8, 4)
		}
		out[n] |= bit
	}
	hoverState.Range(func(key, value interface{}) bool {
		if b, ok := value.(bool); ok && b {
			if n, ok := key.(*dom.Node); ok {
				record(n, InteractiveHover)
			}
		}
		return true
	})
	focusState.Range(func(key, value interface{}) bool {
		if b, ok := value.(bool); ok && b {
			if n, ok := key.(*dom.Node); ok && n.IsConnected() {
				bit := InteractiveFocus
				if IsFocusVisible(n) {
					bit |= InteractiveFocusVisible
				}
				record(n, bit)
			}
		}
		return true
	})
	activeState.Range(func(key, value interface{}) bool {
		if b, ok := value.(bool); ok && b {
			if n, ok := key.(*dom.Node); ok {
				record(n, InteractiveActive)
			}
		}
		return true
	})
	return out
}

func SetKeyboardModality(modality bool) {
	keyboardModality.Store(modality)
	interactiveStateSeq.Add(1)
}

func SetKeyboardModalityFor(doc *dom.Document, modality bool) {
	if doc == nil {
		return
	}
	keyboardByDoc.Store(doc, modality)
	interactiveStateSeq.Add(1)
}

func IsKeyboardModality() bool {
	return keyboardModality.Load()
}

func SetHover(n *dom.Node, hovered bool) {
	if n != nil && n.Doc != nil {
		n.Doc.FullStyleDirty = true
	}
	if n == nil {
		return
	}
	if hovered {
		hoverState.Store(n, true)
	} else {
		hoverState.Delete(n)
	}
	interactiveStateSeq.Add(1)
}

func IsHovered(n *dom.Node) bool {
	if n == nil {
		return false
	}
	v, ok := hoverState.Load(n)
	return ok && v.(bool)
}

func ClearHoverSubtree(n *dom.Node) {
	if n == nil {
		return
	}
	SetHover(n, false)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		ClearHoverSubtree(c)
	}
	if n.ShadowRoot != nil {
		for c := n.ShadowRoot.FirstChild; c != nil; c = c.NextSibling {
			ClearHoverSubtree(c)
		}
	}
}

func SetFocus(n *dom.Node, focused bool) {
	if n != nil && n.Doc != nil {
		n.Doc.FullStyleDirty = true
	}
	if n == nil {
		return
	}
	if focused {
		focusState.Store(n, true)
	} else {
		focusState.Delete(n)
		focusVisibleState.Delete(n)
	}
	interactiveStateSeq.Add(1)
}

func IsFocused(n *dom.Node) bool {
	if n == nil || !n.IsConnected() {
		return false
	}
	v, ok := focusState.Load(n)
	return ok && v.(bool)
}

func SetFocusVisible(n *dom.Node, visible bool) {
	if n != nil && n.Doc != nil {
		n.Doc.FullStyleDirty = true
	}
	if n == nil {
		return
	}
	if visible {
		focusVisibleState.Store(n, true)
	} else {
		focusVisibleState.Delete(n)
	}
	interactiveStateSeq.Add(1)
}

func SetFocusHost(n *dom.Node, host bool) {
	if n != nil && n.Doc != nil {
		n.Doc.FullStyleDirty = true
	}
	if n == nil {
		return
	}
	if host {
		focusState.Store(n, true)
		focusHostState.Store(n, true)
	} else {
		focusState.Delete(n)
		focusHostState.Delete(n)
		focusVisibleState.Delete(n)
	}
	interactiveStateSeq.Add(1)
}

func IsFocusVisible(n *dom.Node) bool {
	if !IsFocused(n) {
		return false
	}
	if _, ok := focusHostState.Load(n); ok {
		return false
	}
	v, ok := focusVisibleState.Load(n)
	if ok && v.(bool) {
		return true
	}
	modality := keyboardModality.Load()
	if n.Doc != nil {
		if value, ok := keyboardByDoc.Load(n.Doc); ok {
			modality = value.(bool)
		}
	}
	if modality {
		return true
	}
	if n.Element() && n.Data == "input" {
		inputType := strings.ToLower(strings.TrimSpace(n.GetAttribute("type")))
		if inputType == "" {
			inputType = "text"
		}
		switch inputType {
		case "hidden", "checkbox", "radio", "button", "submit", "reset", "image", "file", "range", "color":
			return false
		}
		return true
	}
	if n.Element() && (n.Data == "textarea" || n.Data == "select") {
		return true
	}
	return false
}

func SetActive(n *dom.Node, active bool) {
	if n != nil && n.Doc != nil {
		n.Doc.FullStyleDirty = true
	}
	if n == nil {
		return
	}
	if active {
		activeState.Store(n, true)
	} else {
		activeState.Delete(n)
	}
	interactiveStateSeq.Add(1)
}

func IsActive(n *dom.Node) bool {
	if n == nil {
		return false
	}
	v, ok := activeState.Load(n)
	return ok && v.(bool)
}

func ClearInteractiveState() {
	hoverState.Range(func(key, value interface{}) bool {
		hoverState.Delete(key)
		return true
	})
	focusState.Range(func(key, value interface{}) bool {
		focusState.Delete(key)
		return true
	})
	focusVisibleState.Range(func(key, value interface{}) bool {
		focusVisibleState.Delete(key)
		return true
	})
	activeState.Range(func(key, value interface{}) bool {
		activeState.Delete(key)
		return true
	})
	interactiveStateSeq.Add(1)
}
