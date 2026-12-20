package css

import (
	"strings"
	"sync"
	"sync/atomic"

	"github.com/vyquocvu/goosie/internal/dom"
)

var (
	hoverState sync.Map

	focusState sync.Map

	focusVisibleState sync.Map
	keyboardModality  atomic.Bool
	keyboardByDoc     sync.Map

	activeState sync.Map
)

func init() {
	keyboardModality.Store(true)
}

func SetKeyboardModality(modality bool) {
	keyboardModality.Store(modality)
}

func SetKeyboardModalityFor(doc *dom.Document, modality bool) {
	if doc == nil {
		return
	}
	keyboardByDoc.Store(doc, modality)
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
}

func IsHovered(n *dom.Node) bool {
	if n == nil {
		return false
	}
	v, ok := hoverState.Load(n)
	return ok && v.(bool)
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
}

func IsFocusVisible(n *dom.Node) bool {
	if !IsFocused(n) {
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
}
