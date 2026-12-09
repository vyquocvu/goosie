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
