//go:build darwin

package darwin

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/ax"
)

// qc:BR-139
func TestAXRoleCodeSelectRoles(t *testing.T) {
	if got := axRoleCode(ax.RoleComboBox); got != 12 {
		t.Fatalf("RoleComboBox maps to %d, want GOOSIE_AX_COMBO_BOX (12)", got)
	}
	if got := axRoleCode(ax.RoleOption); got != 13 {
		t.Fatalf("RoleOption maps to %d, want GOOSIE_AX_OPTION (13)", got)
	}
	if got := axRoleCode(ax.RoleHeading); got != 14 {
		t.Fatalf("RoleHeading maps to %d, want GOOSIE_AX_HEADING (14)", got)
	}
	if got := axRoleCode(ax.RoleListBox); got != 15 {
		t.Fatalf("RoleListBox maps to %d, want GOOSIE_AX_LIST_BOX (15)", got)
	}
	if got := ax.RoleListBox.String(); got != "listbox" {
		t.Fatalf("RoleListBox String() = %q, want the ARIA token listbox", got)
	}
	extra := []struct {
		role ax.Role
		code int
		name string
	}{
		{ax.RoleNavigation, 16, "navigation"},
		{ax.RoleMain, 17, "main"},
		{ax.RoleBanner, 18, "banner"},
		{ax.RoleContentInfo, 19, "contentinfo"},
		{ax.RoleForm, 20, "form"},
		{ax.RoleRegion, 21, "region"},
		{ax.RoleArticle, 22, "article"},
		{ax.RoleComplementary, 23, "complementary"},
		{ax.RoleList, 24, "list"},
		{ax.RoleListItem, 25, "listitem"},
		{ax.RoleTable, 26, "table"},
		{ax.RoleRow, 27, "row"},
		{ax.RoleCell, 28, "cell"},
		{ax.RoleColumnHeader, 29, "columnheader"},
		{ax.RoleRowHeader, 30, "rowheader"},
		{ax.RoleRowGroup, 31, "rowgroup"},
		{ax.RoleCaption, 32, "caption"},
		{ax.RoleTabPanel, 33, "tabpanel"},
		{ax.RoleMenu, 34, "menu"},
		{ax.RoleMenuBar, 35, "menubar"},
		{ax.RoleMenuItem, 36, "menuitem"},
		{ax.RoleDialog, 37, "dialog"},
		{ax.RoleAlertDialog, 38, "alertdialog"},
		{ax.RoleAlert, 39, "alert"},
		{ax.RoleSlider, 40, "slider"},
		{ax.RoleSpinButton, 41, "spinbutton"},
		{ax.RoleSearchBox, 42, "searchbox"},
		{ax.RoleCheckBox, 43, "checkbox"},
		{ax.RoleRadio, 44, "radio"},
		{ax.RoleRadioGroup, 45, "radiogroup"},
		{ax.RoleSwitch, 46, "switch"},
		{ax.RoleTree, 47, "tree"},
		{ax.RoleTreeItem, 48, "treeitem"},
		{ax.RoleSeparator, 49, "separator"},
		{ax.RoleGrid, 50, "grid"},
		{ax.RoleGridCell, 51, "gridcell"},
		{ax.RoleTreeGrid, 52, "treegrid"},
		{ax.RoleFigure, 53, "figure"},
		{ax.RoleDate, 54, "Date"},
		{ax.RoleTime, 55, "InputTime"},
		{ax.RoleDateTime, 56, "DateTime"},
		{ax.RoleColorWell, 57, "ColorWell"},
	}
	for _, tc := range extra {
		if got := int(axRoleCode(tc.role)); got != tc.code {
			t.Errorf("%s maps to %d, want %d", tc.name, got, tc.code)
		}
		if got := tc.role.String(); got != tc.name {
			t.Errorf("role %d String() = %q, want %q", tc.code, got, tc.name)
		}
		if int(tc.role) != tc.code {
			t.Errorf("role %s enum = %d, want %d", tc.name, int(tc.role), tc.code)
		}
	}
}

func TestAXRoleNameMapsToAppKitStrings(t *testing.T) {
	cases := []struct {
		role ax.Role
		want string
	}{
		{ax.RoleDocument, "AXWebArea"},
		{ax.RoleCheckBox, "AXCheckBox"},
		{ax.RoleRadio, "AXRadioButton"},
		{ax.RoleSwitch, "AXCheckBox"},
		{ax.RoleTab, "AXRadioButton"},
		{ax.RoleSlider, "AXSlider"},
		{ax.RoleSpinButton, "AXStepper"},
		{ax.RoleProgressBar, "AXProgressIndicator"},
		{ax.RoleMeter, "AXLevelIndicator"},
		{ax.RoleSeparator, "AXSeparator"},
		{ax.RoleDialog, "AXDialog"},
		{ax.RoleComboBox, "AXPopUpButton"},
		{ax.RoleOption, "AXMenuItem"},
		{ax.RoleTreeItem, "AXRow"},
		{ax.RoleListBox, "AXList"},
		{ax.RoleHeading, "AXHeading"},
	}
	for _, tc := range cases {
		if got := axAppKitRoleName(tc.role); got != tc.want {
			t.Errorf("%s AppKit role = %q, want %q", tc.role.String(), got, tc.want)
		}
	}
}

func TestAXCheckedStateMarshaling(t *testing.T) {
	cases := []struct {
		role  ax.Role
		value string
		want  int
	}{
		{ax.RoleCheckBox, "true", 1},
		{ax.RoleCheckBox, "false", 0},
		{ax.RoleCheckBox, "mixed", 2},
		{ax.RoleRadio, "true", 1},
		{ax.RoleRadio, "false", 0},
		{ax.RoleSwitch, "true", 1},
		{ax.RoleSwitch, "false", 0},
		{ax.RoleSwitch, "mixed", 2},
		{ax.RoleMenuItem, "true", -1},
		{ax.RoleTextField, "true", -1},
		{ax.RoleCheckBox, "yes", -1},
		{ax.RoleCheckBox, "", -1},
	}
	for _, tc := range cases {
		node := ax.Node{Role: tc.role, Props: []ax.Prop{ax.StringProp("checked", tc.value)}}
		if got := marshalAXState(node).checkedState; got != tc.want {
			t.Errorf("%s checked=%q marshals to %d, want %d", tc.role.String(), tc.value, got, tc.want)
		}
	}
	node := ax.Node{Role: ax.RoleCheckBox}
	if got := marshalAXState(node).checkedState; got != -1 {
		t.Errorf("checkbox without a checked prop marshals to %d, want -1", got)
	}
}

func TestAXRangeMarshaling(t *testing.T) {
	rangeNode := func(role ax.Role, min, max, now, text string) axMarshaledState {
		return marshalAXState(ax.Node{Role: role, Props: axRangePropsForTest(min, max, now, text)})
	}
	st := rangeNode(ax.RoleSlider, "10", "100", "42", "42")
	if !st.hasMinValue || st.minValue != 10 || !st.hasMaxValue || st.maxValue != 100 ||
		!st.hasValueNow || st.valueNow != 42 || st.hasValueText {
		t.Errorf("slider 10/100/42 marshals to %+v, want min 10 max 100 now 42 and no value text", st)
	}
	st = rangeNode(ax.RoleSlider, "0", "100", "30", "thirty")
	if !st.hasValueText || st.valueText != "thirty" || !st.hasValueNow || st.valueNow != 30 {
		t.Errorf("slider valuetext thirty marshals to %+v, want value text thirty now 30", st)
	}
	st = rangeNode(ax.RoleSpinButton, "1", "5", "2", "2")
	if !st.hasMinValue || st.minValue != 1 || !st.hasMaxValue || st.maxValue != 5 ||
		!st.hasValueNow || st.valueNow != 2 || st.hasValueText {
		t.Errorf("spinbutton 1/5/2 marshals to %+v, want min 1 max 5 now 2 and no value text", st)
	}
	st = rangeNode(ax.RoleMeter, "0", "10", "4", "4")
	if !st.hasMinValue || st.minValue != 0 || !st.hasMaxValue || st.maxValue != 10 ||
		!st.hasValueNow || st.valueNow != 4 {
		t.Errorf("meter 0/10/4 marshals to %+v, want raw min 0 max 10 now 4", st)
	}
	st = rangeNode(ax.RoleProgressBar, "0", "50", "25", "25")
	if !st.hasValueNow || st.valueNow != 0.5 || !st.hasMinValue || st.minValue != 0 ||
		!st.hasMaxValue || st.maxValue != 1 || st.hasValueText {
		t.Errorf("progress 0/50/25 marshals to %+v, want fraction 0.5 over 0..1", st)
	}
	st = rangeNode(ax.RoleProgressBar, "10", "110", "60", "halfway")
	if !st.hasValueNow || st.valueNow != 0.5 || !st.hasValueText || st.valueText != "halfway" {
		t.Errorf("progress 10/110/60 halfway marshals to %+v, want fraction 0.5 and value text halfway", st)
	}
	st = rangeNode(ax.RoleProgressBar, "0", "1", "", "")
	if st.hasValueNow || st.hasMinValue || st.hasMaxValue {
		t.Errorf("indeterminate progress marshals to %+v, want no numeric value or bounds", st)
	}
	st = rangeNode(ax.RoleSlider, "0", "100", "abc", "abc")
	if st.hasValueNow || !st.hasMinValue || !st.hasMaxValue || st.hasValueText {
		t.Errorf("slider with unparsable now marshals to %+v, want bounds only", st)
	}
	st = rangeNode(ax.RoleSlider, "NaN", "100", "42", "42")
	if st.hasMinValue || !st.hasValueNow || st.valueNow != 42 {
		t.Errorf("slider with NaN min marshals to %+v, want no min and now 42", st)
	}
	st = marshalAXState(ax.Node{Role: ax.RoleTextField, Props: axRangePropsForTest("0", "9", "3", "3")})
	if st.hasMinValue || st.hasMaxValue || st.hasValueNow || st.hasValueText {
		t.Errorf("range props on a text field marshal to %+v, want none", st)
	}
}

func axRangePropsForTest(min, max, now, text string) []ax.Prop {
	return []ax.Prop{
		ax.StringProp("valuemin", min),
		ax.StringProp("valuemax", max),
		ax.StringProp("valuenow", now),
		ax.StringProp("valuetext", text),
	}
}

func TestAXBoolOrientationAndCoalescedFlagsMarshaling(t *testing.T) {
	st := marshalAXState(ax.Node{Role: ax.RoleTreeItem, Props: []ax.Prop{ax.BoolProp("expanded", true)}})
	if !st.hasExpanded || !st.expanded {
		t.Errorf("treeitem expanded=true marshals to %+v, want has expanded true", st)
	}
	st = marshalAXState(ax.Node{Role: ax.RoleComboBox, Props: []ax.Prop{ax.BoolProp("expanded", false)}})
	if !st.hasExpanded || st.expanded {
		t.Errorf("combobox expanded=false marshals to %+v, want has expanded false", st)
	}
	st = marshalAXState(ax.Node{Role: ax.RoleButton})
	if st.hasExpanded || st.hasModal || st.hasRequired || st.orientation != 0 {
		t.Errorf("bare button marshals to %+v, want no expanded modal required or orientation", st)
	}
	st = marshalAXState(ax.Node{Role: ax.RoleDialog, Props: []ax.Prop{ax.BoolProp("modal", false)}})
	if !st.hasModal || st.modal {
		t.Errorf("dialog modal=false marshals to %+v, want has modal false", st)
	}
	st = marshalAXState(ax.Node{Role: ax.RoleListBox, Props: []ax.Prop{
		ax.BoolProp("required", true), ax.StringProp("orientation", "vertical"),
	}})
	if !st.hasRequired || !st.required || st.orientation != 1 {
		t.Errorf("listbox required vertical marshals to %+v, want required true orientation 1", st)
	}
	st = marshalAXState(ax.Node{Role: ax.RoleSeparator, Props: []ax.Prop{ax.StringProp("orientation", "horizontal")}})
	if st.orientation != 2 {
		t.Errorf("separator horizontal marshals to %+v, want orientation 2", st)
	}
	st = marshalAXState(ax.Node{Role: ax.RoleSeparator, Props: []ax.Prop{ax.StringProp("orientation", "bogus")}})
	if st.orientation != 0 {
		t.Errorf("separator bogus orientation marshals to %+v, want orientation 0", st)
	}
	st = marshalAXState(ax.Node{Role: ax.RoleTab, Selected: false, Props: []ax.Prop{ax.BoolProp("selected", true)}})
	if !st.selected {
		t.Errorf("tab selected prop true over field false marshals to %+v, want selected", st)
	}
	st = marshalAXState(ax.Node{Role: ax.RoleTab, Selected: true, Props: []ax.Prop{ax.BoolProp("selected", false)}})
	if st.selected {
		t.Errorf("tab selected prop false over field true marshals to %+v, want not selected", st)
	}
	st = marshalAXState(ax.Node{Role: ax.RoleOption, Selected: true})
	if !st.selected {
		t.Errorf("option selected field true without prop marshals to %+v, want selected", st)
	}
	st = marshalAXState(ax.Node{Role: ax.RoleCheckBox, Props: []ax.Prop{ax.BoolProp("disabled", true)}})
	if !st.disabled {
		t.Errorf("checkbox disabled prop true over field false marshals to %+v, want disabled", st)
	}
	st = marshalAXState(ax.Node{Role: ax.RoleComboBox, Props: []ax.Prop{ax.BoolProp("focused", true)}})
	if !st.focused {
		t.Errorf("combobox focused prop true over field false marshals to %+v, want focused", st)
	}
}

func TestAXEmitCarriesMarshaledProps(t *testing.T) {
	f := &cgoAx{}
	f.emit([]ax.Node{
		{Role: ax.RoleCheckBox, ID: "cb", Label: "Mixed", Selected: false,
			Props: []ax.Prop{ax.StringProp("checked", "mixed"), ax.BoolProp("disabled", true)}},
		{Role: ax.RoleSlider, ID: "sl", Label: "Range",
			Props: axRangePropsForTest("10", "100", "42", "forty-two")},
	})
	if len(f.nodes) != 2 {
		t.Fatalf("emit produced %d nodes, want 2", len(f.nodes))
	}
	cb := f.nodes[0]
	if int(cb.checked_state) != 2 {
		t.Errorf("emitted checkbox checked_state = %d, want 2", int(cb.checked_state))
	}
	if int(cb.flags)&2 == 0 {
		t.Errorf("emitted checkbox flags = %d, want the disabled bit set from the prop", int(cb.flags))
	}
	sl := f.nodes[1]
	if int(sl.checked_state) != -1 || int(sl.has_value_now) != 1 || float64(sl.value_now) != 42 ||
		int(sl.has_min_value) != 1 || float64(sl.min_value) != 10 ||
		int(sl.has_max_value) != 1 || float64(sl.max_value) != 100 {
		t.Errorf("emitted slider node = checked %d hasNow %d now %v hasMin %d min %v hasMax %d max %v, want -1 1 42 1 10 1 100",
			int(sl.checked_state), int(sl.has_value_now), float64(sl.value_now),
			int(sl.has_min_value), float64(sl.min_value), int(sl.has_max_value), float64(sl.max_value))
	}
}
