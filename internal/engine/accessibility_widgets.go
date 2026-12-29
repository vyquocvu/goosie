package engine

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/ax"
	"github.com/vyquocvu/goosie/internal/dom"
)

func optionAXProps(option *dom.Node, controlDisabled bool) []ax.Prop {
	optionDisabled := option.OptionDisabled()
	var props []ax.Prop
	if optionDisabled || controlDisabled {
		props = append(props, ax.BoolProp("disabled", true))
	}
	if !optionDisabled {
		props = append(props, ax.BoolProp("focusable", true))
	}
	if !optionDisabled && !controlDisabled {
		props = append(props, ax.BoolProp("selected", option.OptionSelected()))
	}
	return props
}

func selectAXProps(n *dom.Node, listbox, disabled, focused bool, activeDescendant *dom.Node) []ax.Prop {
	var props []ax.Prop
	if disabled {
		props = append(props, ax.BoolProp("disabled", true))
	} else {
		props = append(props, ax.BoolProp("focusable", true))
	}
	if focused {
		props = append(props, ax.BoolProp("focused", true))
	}
	if invalid, ok := selectInvalidProp(n); ok {
		props = append(props, ax.StringProp("invalid", invalid))
	}
	if listbox {
		props = append(props, ax.BoolProp("multiselectable", n.HasAttribute("multiple")))
		props = append(props, ax.StringProp("orientation", ariaOrientationToken(n, "vertical")))
		props = append(props, ax.BoolProp("required",
			n.HasAttribute("required") || ariaSaysTrue(n, "aria-required")))
	} else {
		props = append(props, ax.BoolProp("expanded", false))
		props = append(props, ax.StringProp("hasPopup", ariaHasPopupToken(n)))
		if orientation := ariaOrientationToken(n, ""); orientation != "" {
			props = append(props, ax.StringProp("orientation", orientation))
		}
	}
	if activeDescendant != nil {
		props = append(props, ax.RefProp("activedescendant", uint64(activeDescendant.ID)))
	}
	return props
}

func selectInvalidProp(n *dom.Node) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(n.GetAttribute("aria-invalid"))) {
	case "":
		if selectConstraintFails(n) {
			return "true", true
		}
		return "false", true
	case "false":
		return "false", true
	case "grammar", "spelling":
		return "", false
	default:
		return "true", true
	}
}

func selectConstraintFails(n *dom.Node) bool {
	return n.CustomValidityMessage != "" || dom.SelectValueMissing(n)
}

func ariaHasPopupToken(n *dom.Node) string {
	token := strings.ToLower(strings.TrimSpace(n.GetAttribute("aria-haspopup")))
	switch token {
	case "menu", "listbox", "tree", "grid", "dialog":
		return token
	}
	return "menu"
}

func ariaOrientationToken(n *dom.Node, fallback string) string {
	token := strings.ToLower(strings.TrimSpace(n.GetAttribute("aria-orientation")))
	switch token {
	case "horizontal", "vertical":
		return token
	}
	return fallback
}

func ariaSaysTrue(n *dom.Node, name string) bool {
	return strings.EqualFold(strings.TrimSpace(n.GetAttribute(name)), "true")
}

func (b *axBuilder) authoredName(n *dom.Node) (string, bool) {
	if b == nil || b.session == nil || n == nil {
		return "", false
	}
	name, _ := b.nameFor(n, 0, "")
	return name, name != ""
}

func axExplicitValue(n *dom.Node, role ax.Role, label string) string {
	if n == nil {
		return ""
	}
	switch role {
	case ax.RoleSlider:
		if n.DataAtom == dom.AtomInput && strings.EqualFold(strings.TrimSpace(n.GetAttribute("type")), "range") {
			_, _, now := axNativeRangeValues(n)
			return now
		}
		return strings.TrimSpace(n.GetAttribute("aria-valuenow"))
	case ax.RoleSpinButton:
		if n.DataAtom == dom.AtomInput {
			return n.InputControlValue()
		}
		return strings.TrimSpace(n.GetAttribute("aria-valuenow"))
	case ax.RoleProgressBar:
		if n.DataAtom == dom.AtomProgress {
			val := n.GetAttribute("value")
			max := n.GetAttribute("max")
			if max == "" {
				max = "1"
			}
			return val + "/" + max
		}
		return strings.TrimSpace(n.GetAttribute("aria-valuenow"))
	case ax.RoleMeter:
		if n.DataAtom == dom.AtomMeter {
			return n.GetAttribute("value")
		}
		return strings.TrimSpace(n.GetAttribute("aria-valuenow"))
	case ax.RoleSearchBox, ax.RoleTextField:
		switch n.DataAtom {
		case dom.AtomInput, dom.AtomTextarea:
			return n.InputControlValue()
		case dom.AtomSelect:
			return ""
		}
		return label
	}
	return ""
}

func axWidgetProps(n *dom.Node, role ax.Role, standardName string) []ax.Prop {
	if n == nil {
		return nil
	}
	var props []ax.Prop
	switch role {
	case ax.RoleCheckBox, ax.RoleRadio, ax.RoleSwitch:
		props = append(props, ax.StringProp("checked", axCheckedValue(n)))
	case ax.RoleMenuItem:
		if standardName == "menuitemcheckbox" || standardName == "menuitemradio" {
			props = append(props, ax.StringProp("checked", axCheckedValue(n)))
		}
	case ax.RoleSlider, ax.RoleSpinButton, ax.RoleProgressBar, ax.RoleMeter:
		min, max, now := axWidgetRangeValues(n, role)
		props = append(props, axRangeProps(min, max, now, ariaValueText(n, now))...)
	case ax.RoleTab, ax.RoleTreeItem:
		props = append(props, ax.BoolProp("selected", ariaSaysTrue(n, "aria-selected")))
		if role == ax.RoleTreeItem && n.HasAttribute("aria-expanded") {
			props = append(props, ax.BoolProp("expanded", ariaSaysTrue(n, "aria-expanded")))
		}
	case ax.RoleGridCell, ax.RoleRow:
		if n.HasAttribute("aria-selected") {
			props = append(props, ax.BoolProp("selected", ariaSaysTrue(n, "aria-selected")))
		}
	case ax.RoleDialog, ax.RoleAlertDialog:
		props = append(props, ax.BoolProp("modal", false))
	case ax.RoleSeparator:
		props = append(props, ax.StringProp("orientation", ariaOrientationToken(n, "horizontal")))
	}
	if len(props) > 0 && ariaSaysTrue(n, "aria-disabled") {
		switch role {
		case ax.RoleCheckBox, ax.RoleRadio, ax.RoleSwitch, ax.RoleMenuItem, ax.RoleSlider,
			ax.RoleSpinButton, ax.RoleProgressBar, ax.RoleMeter, ax.RoleTab, ax.RoleTreeItem:
			props = append(props, ax.BoolProp("disabled", true))
		}
	}
	return props
}

func axWidgetRangeValues(n *dom.Node, role ax.Role) (string, string, string) {
	if n.DataAtom == dom.AtomInput && strings.EqualFold(strings.TrimSpace(n.GetAttribute("type")), "range") {
		return axNativeRangeValues(n)
	}
	if n.DataAtom == dom.AtomInput && strings.EqualFold(strings.TrimSpace(n.GetAttribute("type")), "number") {
		min := strings.TrimSpace(n.GetAttribute("min"))
		if min == "" {
			min = "0"
		}
		max := strings.TrimSpace(n.GetAttribute("max"))
		if max == "" {
			max = "0"
		}
		return min, max, n.InputControlValue()
	}
	if n.DataAtom == dom.AtomProgress {
		max := n.GetAttribute("max")
		if max == "" {
			max = "1"
		}
		return "0", max, n.GetAttribute("value")
	}
	if n.DataAtom == dom.AtomMeter {
		min := n.GetAttribute("min")
		if min == "" {
			min = "0"
		}
		max := n.GetAttribute("max")
		if max == "" {
			max = "1"
		}
		return min, max, n.GetAttribute("value")
	}
	min := strings.TrimSpace(n.GetAttribute("aria-valuemin"))
	if min == "" {
		min = "0"
	}
	max := strings.TrimSpace(n.GetAttribute("aria-valuemax"))
	if max == "" {
		max = "100"
	}
	return min, max, strings.TrimSpace(n.GetAttribute("aria-valuenow"))
}

func axRangeProps(min, max, now, text string) []ax.Prop {
	return []ax.Prop{
		ax.StringProp("valuemin", min),
		ax.StringProp("valuemax", max),
		ax.StringProp("valuenow", now),
		ax.StringProp("valuetext", text),
	}
}

func ariaValueText(n *dom.Node, fallback string) string {
	if v := strings.TrimSpace(n.GetAttribute("aria-valuetext")); v != "" {
		return v
	}
	return fallback
}

func axCheckedValue(n *dom.Node) string {
	if n == nil {
		return "false"
	}
	if n.DataAtom == dom.AtomInput {
		typ := strings.ToLower(strings.TrimSpace(n.GetAttribute("type")))
		if typ == "checkbox" || typ == "radio" {
			if n.InputIndeterminate {
				return "mixed"
			}
			if n.InputChecked() {
				return "true"
			}
			return "false"
		}
	}
	switch v := strings.ToLower(strings.TrimSpace(n.GetAttribute("aria-checked"))); v {
	case "true", "false", "mixed":
		return v
	}
	return "false"
}

func axCheckedProps(n *dom.Node, disabled bool) []ax.Prop {
	props := []ax.Prop{ax.StringProp("checked", axCheckedValue(n))}
	if disabled {
		props = append(props, ax.BoolProp("disabled", true))
	}
	return props
}

func axRoleSelected(n *dom.Node, role ax.Role) bool {
	if n == nil {
		return false
	}
	switch role {
	case ax.RoleTab, ax.RoleTreeItem, ax.RoleGridCell, ax.RoleRow:
		return ariaSaysTrue(n, "aria-selected")
	case ax.RoleCheckBox, ax.RoleRadio, ax.RoleSwitch, ax.RoleMenuItem:
		return axCheckedValue(n) == "true"
	}
	return false
}

func axNativeRangeValues(n *dom.Node) (string, string, string) {
	minimum := 0.0
	if v, ok := parseRangeNumber(n.GetAttribute("min")); ok {
		minimum = v
	}
	maximum := 100.0
	if v, ok := parseRangeNumber(n.GetAttribute("max")); ok {
		maximum = v
	}
	if maximum < minimum {
		maximum = minimum
	}
	value, valid := parseRangeNumber(n.InputControlValue())
	if !valid {
		value = minimum + (maximum-minimum)/2
	}
	if value < minimum {
		value = minimum
	}
	if value > maximum {
		value = maximum
	}
	format := func(v float64) string {
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return format(minimum), format(maximum), format(value)
}

func axColorValue(n *dom.Node) string {
	v := n.InputControlValue()
	if len(v) == 7 && v[0] == '#' {
		valid := true
		for _, c := range v[1:] {
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				valid = false
				break
			}
		}
		if valid {
			return strings.ToLower(v)
		}
	}
	return "#000000"
}

func axRoleHasToken(n *dom.Node, token string) bool {
	for _, t := range strings.Fields(strings.ToLower(n.GetAttribute("role"))) {
		if t == token {
			return true
		}
	}
	return false
}
