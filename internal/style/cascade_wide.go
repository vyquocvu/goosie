package style

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

func resolveCustom(parent *ComputedStyle, normal, important []cascadeEntry, registered map[string]dom.PropertyDefinition) map[string]string {
	custom := 0
	for _, es := range [][]cascadeEntry{normal, important} {
		for _, e := range es {
			if strings.HasPrefix(e.decl.Property, "--") {
				custom++
			}
		}
	}
	if custom == 0 && len(registered) == 0 {
		if parent != nil {
			return parent.Custom
		}
		return nil
	}
	n := custom + len(registered)
	if parent != nil {
		n += len(parent.Custom)
	}
	m := make(map[string]string, n)
	if parent != nil {
		for k, v := range parent.Custom {
			if reg, ok := registered[k]; ok && !reg.Inherits {
				continue
			}
			m[k] = v
		}
	}
	for _, es := range [][]cascadeEntry{normal, important} {
		for _, e := range es {
			if strings.HasPrefix(e.decl.Property, "--") {
				val := e.decl.Value
				if reg, ok := registered[e.decl.Property]; ok && reg.Syntax != "*" {
					if !css.MatchesPropertySyntax(reg.Syntax, val) {
						if reg.InitialValue != "" {
							m[e.decl.Property] = reg.InitialValue
						} else {
							delete(m, e.decl.Property)
						}
						continue
					}
				}
				m[e.decl.Property] = val
			}
		}
	}
	for k, reg := range registered {
		if _, ok := m[k]; !ok && reg.InitialValue != "" {
			if !reg.Inherits || parent == nil {
				m[k] = reg.InitialValue
			}
		}
	}
	return m
}

func resolveColorScheme(parent *ComputedStyle, normal, important []cascadeEntry) string {
	scheme := ""
	if parent != nil {
		scheme = parent.ColorScheme
	}
	for _, es := range [][]cascadeEntry{normal, important} {
		for _, e := range es {
			if e.decl.Property == "color-scheme" {
				val := strings.ToLower(strings.TrimSpace(e.decl.Value))
				if val != "" {
					scheme = val
				}
			}
		}
	}
	return scheme
}

func applyCascadeEntry(cs *ComputedStyle, parent *ComputedStyle, e cascadeEntry, parentFontSize float32, vars *varExpander, fonts *CustomFonts) {
	if strings.HasPrefix(e.decl.Property, "--") {
		return
	}
	value, parsed := e.decl.Value, e.decl.Parsed
	if vars != nil && hasSubstitution(value) {
		vars.failed = false
		value = vars.expand(value)
		if vars.failed || strings.TrimSpace(value) == "" {
			return
		}
		parsed = css.ParseValue(value)
	}
	if e.decl.Property == "color" && isCurrentColor(value) {
		applyWideKeyword(cs, parent, "color", "inherit")
		return
	}
	if keyword, ok := cssWideKeywordValue(parsed); ok && !specialWideHandling(e.decl.Property) {
		applyWideKeyword(cs, parent, e.decl.Property, keyword)
		return
	}
	applyPropertySpecified(cs, e.decl.Property, value, parsed, parentFontSize, fonts, e.origin > 0)
}

func specialWideHandling(prop string) bool {
	prop = strings.ToLower(strings.TrimSpace(prop))
	if prop == "font" || prop == "margin" || prop == "padding" || prop == "inset" {
		return true
	}
	switch prop {
	case "border-width", "border-style", "border-color", "border-radius",
		"border-top-left-radius", "border-top-right-radius", "border-bottom-right-radius", "border-bottom-left-radius",
		"border-image", "border-image-source", "border-image-slice", "border-image-width", "border-image-outset", "border-image-repeat",
		"border-top-width", "border-right-width", "border-bottom-width", "border-left-width",
		"border-top-style", "border-right-style", "border-bottom-style", "border-left-style",
		"border-top-color", "border-right-color", "border-bottom-color", "border-left-color":
		return false
	}
	switch prop {
	case "border", "border-top", "border-right", "border-bottom", "border-left":
		return false
	}
	return false
}

func applyWideKeyword(cs, parent *ComputedStyle, prop, keyword string) {
	prop = strings.ToLower(strings.TrimSpace(prop))
	if prop == "background-color" {
	}
	if keyword == "initial" {
		switch prop {
		case "border-top-width":
			cs.BorderTopWidth = 3
			return
		case "border-right-width":
			cs.BorderRightWidth = 3
			return
		case "border-bottom-width":
			cs.BorderBottomWidth = 3
			return
		case "border-left-width":
			cs.BorderLeftWidth = 3
			return
		case "border-width":
			cs.BorderTopWidth, cs.BorderRightWidth = 3, 3
			cs.BorderBottomWidth, cs.BorderLeftWidth = 3, 3
			return
		}
	}
	switch keyword {
	case "inherit":
		if parent != nil {
			copyProperty(cs, parent, prop)
		}
	case "initial":
		initial := DefaultStyle()
		copyProperty(cs, &initial, prop)
	case "unset":
		if propertyInherits(prop) {
			if parent != nil {
				copyProperty(cs, parent, prop)
			}
		} else {
			initial := DefaultStyle()
			copyProperty(cs, &initial, prop)
		}
	case "revert", "revert-layer":
		initial := DefaultStyle()
		copyProperty(cs, &initial, prop)
	}
}
