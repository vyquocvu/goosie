package engine

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/ax"
	"github.com/vyquocvu/goosie/internal/dom"
)

func listItemLevel(n *dom.Node) int {
	level := 0
	for p := n.Parent; p != nil; p = p.Parent {
		if p.DataAtom == dom.AtomUl || p.DataAtom == dom.AtomOl || p.DataAtom == dom.AtomDl || p.Data == "menu" || axRoleHasToken(p, "list") {
			level++
		}
	}
	if level == 0 {
		return 1
	}
	return level
}

func treeItemLevel(n *dom.Node) int {
	level := 1
	for p := n.Parent; p != nil; p = p.Parent {
		if axRoleHasToken(p, "treeitem") {
			level++
		}
	}
	return level
}

func nestedInSectioningAncestor(n *dom.Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		switch p.DataAtom {
		case dom.AtomArticle, dom.AtomAside, dom.AtomMain, dom.AtomNav, dom.AtomSection:
			return true
		}
	}
	return false
}

func headerCellRole(n *dom.Node) ax.Role {
	switch strings.ToLower(strings.TrimSpace(n.GetAttribute("scope"))) {
	case "col", "column", "colgroup":
		return ax.RoleColumnHeader
	case "row", "rowgroup":
		return ax.RoleRowHeader
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.DataAtom == dom.AtomThead {
			return ax.RoleColumnHeader
		}
	}
	return ax.RoleRowHeader
}

func elementInternalsAXRole(role string) (ax.Role, string, bool) {
	for _, token := range strings.Fields(strings.ToLower(role)) {
		switch token {
		case "group":
			return ax.RoleGroup, token, true
		case "region":
			return ax.RoleRegion, token, true
		case "link":
			return ax.RoleLink, token, true
		case "button":
			return ax.RoleButton, token, true
		case "img":
			return ax.RoleImage, "image", true
		case "image":
			return ax.RoleImage, token, true
		case "textbox":
			return ax.RoleTextField, token, true
		case "search":
			return ax.RoleSearch, token, true
		case "progressbar":
			return ax.RoleProgressBar, token, true
		case "meter":
			return ax.RoleMeter, token, true
		case "combobox":
			return ax.RoleComboBox, token, true
		case "option":
			return ax.RoleOption, token, true
		case "listbox":
			return ax.RoleListBox, token, true
		case "heading":
			return ax.RoleHeading, token, true
		case "directory", "list":
			return ax.RoleList, "list", true
		case "navigation":
			return ax.RoleNavigation, token, true
		case "main":
			return ax.RoleMain, token, true
		case "banner":
			return ax.RoleBanner, token, true
		case "contentinfo":
			return ax.RoleContentInfo, token, true
		case "form":
			return ax.RoleForm, token, true
		case "article":
			return ax.RoleArticle, token, true
		case "complementary":
			return ax.RoleComplementary, token, true
		case "listitem":
			return ax.RoleListItem, token, true
		case "table":
			return ax.RoleTable, token, true
		case "grid":
			return ax.RoleGrid, token, true
		case "treegrid":
			return ax.RoleTreeGrid, token, true
		case "row":
			return ax.RoleRow, token, true
		case "rowgroup":
			return ax.RoleRowGroup, token, true
		case "cell":
			return ax.RoleCell, token, true
		case "gridcell":
			return ax.RoleGridCell, token, true
		case "columnheader":
			return ax.RoleColumnHeader, token, true
		case "rowheader":
			return ax.RoleRowHeader, token, true
		case "caption":
			return ax.RoleCaption, token, true
		case "tablist":
			return ax.RoleTabGroup, token, true
		case "tab":
			return ax.RoleTab, token, true
		case "tabpanel":
			return ax.RoleTabPanel, token, true
		case "menu":
			return ax.RoleMenu, token, true
		case "menubar":
			return ax.RoleMenuBar, token, true
		case "menuitem":
			return ax.RoleMenuItem, token, true
		case "menuitemcheckbox", "menuitemradio":
			return ax.RoleMenuItem, token, true
		case "dialog":
			return ax.RoleDialog, token, true
		case "alertdialog":
			return ax.RoleAlertDialog, token, true
		case "alert":
			return ax.RoleAlert, token, true
		case "slider", "scrollbar":
			return ax.RoleSlider, token, true
		case "spinbutton":
			return ax.RoleSpinButton, token, true
		case "searchbox":
			return ax.RoleSearchBox, token, true
		case "checkbox":
			return ax.RoleCheckBox, token, true
		case "radio":
			return ax.RoleRadio, token, true
		case "radiogroup":
			return ax.RoleRadioGroup, token, true
		case "switch":
			return ax.RoleSwitch, token, true
		case "tree":
			return ax.RoleTree, token, true
		case "treeitem":
			return ax.RoleTreeItem, token, true
		case "separator":
			return ax.RoleSeparator, token, true
		case "figure":
			return ax.RoleFigure, token, true
		case "application", "blockquote", "code", "definition", "deletion", "document", "emphasis", "feed", "generic", "insertion", "log", "marquee", "math", "none", "note", "presentation", "paragraph", "range", "status", "strong", "subscript", "superscript", "term", "time", "timer", "toolbar", "tooltip", "window":
			return ax.RoleGroup, token, true
		}
	}
	return 0, "", false
}

func headingLevel(n *dom.Node) int {
	implicit := 2
	switch n.DataAtom {
	case dom.AtomH1:
		implicit = 1
	case dom.AtomH2:
		implicit = 2
	case dom.AtomH3:
		implicit = 3
	case dom.AtomH4:
		implicit = 4
	case dom.AtomH5:
		implicit = 5
	case dom.AtomH6:
		implicit = 6
	}
	if raw := strings.TrimSpace(n.GetAttribute("aria-level")); raw != "" {
		if level, err := strconv.Atoi(raw); err == nil && level >= 1 && level <= 6 {
			return level
		}
	}
	return implicit
}

func axNameText(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func appendNameText(out *string, part string) {
	part = axNameText(part)
	if part == "" {
		return
	}
	if *out != "" {
		*out += " "
	}
	*out += part
}
