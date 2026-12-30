package engine

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/ax"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/layout"
)

type axBuilder struct {
	session     *Session
	objs        []layout.Object
	focused     *dom.Node
	nameBusy    map[*dom.Node]bool
	idIndex     map[*dom.ShadowRoot]map[string]*dom.Node
	labelsByFor map[*dom.ShadowRoot]map[string][]*dom.Node
}

type axBubble struct {
	text           string
	x0, y0, x1, y1 float32
}

func (b *axBuilder) visit(id layout.ObjectID) (*ax.Node, axBubble) {
	if id == 0 || int(id) >= len(b.objs) {
		return nil, axBubble{}
	}
	obj := &b.objs[id]
	if obj.Node == nil {
		kids, _ := b.collect(obj)
		if len(kids) == 1 && kids[0].Role == ax.RoleStaticText {
			k := kids[0]
			return nil, axBubble{text: k.Label, x0: k.X0, y0: k.Y0, x1: k.X1, y1: k.Y1}
		}
		if len(kids) == 0 {
			return nil, axBubble{}
		}
		x0, y0, x1, y1 := b.bounds(obj, kids)
		return &ax.Node{Role: ax.RoleGroup, X0: x0, Y0: y0, X1: x1, Y1: y1, Children: kids}, axBubble{}
	}
	if obj.Node.Type == dom.NodeText {
		t := strings.TrimSpace(obj.TextContent())
		x0, y0, x1, y1 := obj.BorderRect()
		if t == "" || !(x0 < x1 && y0 < y1) {
			return nil, axBubble{}
		}
		return nil, axBubble{text: t, x0: x0, y0: y0, x1: x1, y1: y1}
	}

	kids, label := b.collect(obj)
	x0, y0, x1, y1 := b.bounds(obj, kids)
	visible := x0 < x1 && y0 < y1
	emit := func(role ax.Role, lab, val, href string) *ax.Node {
		if aria, ok := b.ariaName(obj.Node, nil); ok {
			lab = aria
		}
		return &ax.Node{Role: role, RoleName: role.String(), DOMNodeID: uint64(obj.Node.ID),
			ID: obj.Node.GetAttribute("id"), Label: lab, Value: val, Href: href,
			Focused: obj.Node == b.focused,
			X0:      x0, Y0: y0, X1: x1, Y1: y1, Children: kids}
	}

	n := obj.Node
	if b.session.jsRT != nil {
		roleName := n.GetAttribute("role")
		if strings.TrimSpace(roleName) == "" {
			roleName = b.session.jsRT.ElementInternalsARIA(n, "role")
		}
		if strings.TrimSpace(roleName) == "" && n.CustomSubmitBehavior {
			roleName = "button"
		}
		if role, standardName, ok := elementInternalsAXRole(roleName); ok {
			name, authorName := b.nameFor(n, role, standardName)
			if n.GetAttribute("aria-hidden") == "true" || obj.Style != nil && obj.Style.Visibility != "visible" || !visible && !authorName && !n.CustomSubmitBehavior {
				return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
			}
			accessible := emit(role, name, axExplicitValue(n, role, label), "")
			accessible.RoleName = standardName
			accessible.Props = axWidgetProps(n, role, standardName)
			accessible.Disabled = ariaSaysTrue(n, "aria-disabled")
			if axRoleSelected(n, role) {
				accessible.Selected = true
			}
			switch role {
			case ax.RoleHeading:
				accessible.Level = headingLevel(n)
			case ax.RoleListItem:
				accessible.Level = listItemLevel(n)
			case ax.RoleTreeItem:
				accessible.Level = treeItemLevel(n)
			}
			return accessible, axBubble{}
		}
	}
	if n.GetAttribute("role") == "search" {
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		authored, _ := b.authoredName(n)
		return emit(ax.RoleSearch, authored, "", ""), axBubble{}
	}
	if n.Data == "menu" && n.DataAtom == dom.AtomUnknown {
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		authored, _ := b.authoredName(n)
		return emit(ax.RoleList, authored, "", ""), axBubble{}
	}
	if n.Data == "tfoot" {
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		return emit(ax.RoleRowGroup, "", "", ""), axBubble{}
	}
	switch n.DataAtom {
	case dom.AtomSearch:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		authored, _ := b.authoredName(n)
		return emit(ax.RoleSearch, authored, "", ""), axBubble{}
	case dom.AtomNav:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		authored, _ := b.authoredName(n)
		return emit(ax.RoleNavigation, authored, "", ""), axBubble{}
	case dom.AtomMain:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		authored, _ := b.authoredName(n)
		return emit(ax.RoleMain, authored, "", ""), axBubble{}
	case dom.AtomHeader:
		if !nestedInSectioningAncestor(n) {
			if !visible {
				return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
			}
			authored, _ := b.authoredName(n)
			return emit(ax.RoleBanner, authored, "", ""), axBubble{}
		}
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		authored, _ := b.authoredName(n)
		return emit(ax.RoleSectionHeader, authored, "", ""), axBubble{}
	case dom.AtomFooter:
		if !nestedInSectioningAncestor(n) {
			if !visible {
				return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
			}
			authored, _ := b.authoredName(n)
			return emit(ax.RoleContentInfo, authored, "", ""), axBubble{}
		}
	case dom.AtomAside:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		authored, _ := b.authoredName(n)
		return emit(ax.RoleComplementary, authored, "", ""), axBubble{}
	case dom.AtomArticle:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		authored, _ := b.authoredName(n)
		return emit(ax.RoleArticle, authored, "", ""), axBubble{}
	case dom.AtomSection:
		if authored, named := b.authoredName(n); named {
			if !visible {
				return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
			}
			return emit(ax.RoleRegion, authored, "", ""), axBubble{}
		}
	case dom.AtomForm:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		authored, _ := b.authoredName(n)
		return emit(ax.RoleForm, authored, "", ""), axBubble{}
	case dom.AtomFigure:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		authored, _ := b.authoredName(n)
		return emit(ax.RoleFigure, authored, "", ""), axBubble{}
	case dom.AtomFieldset:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		return emit(ax.RoleGroup, b.fieldsetName(n), "", ""), axBubble{}
	case dom.AtomUl, dom.AtomOl, dom.AtomDl:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		authored, _ := b.authoredName(n)
		return emit(ax.RoleList, authored, "", ""), axBubble{}
	case dom.AtomLi:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		node := emit(ax.RoleListItem, "", "", "")
		node.Level = listItemLevel(n)
		return node, axBubble{}
	case dom.AtomTable:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		return emit(ax.RoleTable, b.tableName(n), "", ""), axBubble{}
	case dom.AtomThead, dom.AtomTbody:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		return emit(ax.RoleRowGroup, "", "", ""), axBubble{}
	case dom.AtomTr:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		authored, _ := b.authoredName(n)
		return emit(ax.RoleRow, authored, "", ""), axBubble{}
	case dom.AtomTd:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		return emit(ax.RoleCell, b.contentName(n, nil, nil), "", ""), axBubble{}
	case dom.AtomTh:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		return emit(headerCellRole(n), b.contentName(n, nil, nil), "", ""), axBubble{}
	case dom.AtomCaption:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		return emit(ax.RoleCaption, "", "", ""), axBubble{}
	case dom.AtomHr:
		node := emit(ax.RoleSeparator, "", "", "")
		node.Props = []ax.Prop{ax.StringProp("orientation", "horizontal")}
		node.Children = nil
		return node, axBubble{}
	case dom.AtomDialog:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		authored, _ := b.authoredName(n)
		node := emit(ax.RoleDialog, authored, "", "")
		node.Props = []ax.Prop{ax.BoolProp("modal", false)}
		return node, axBubble{}
	case dom.AtomProgress:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		val := n.GetAttribute("value")
		max := n.GetAttribute("max")
		if max == "" {
			max = "1"
		}
		node := emit(ax.RoleProgressBar, b.controlName(n), val+"/"+max, "")
		node.Props = axRangeProps("0", max, val, ariaValueText(n, val))
		return node, axBubble{}
	case dom.AtomMeter:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		val := n.GetAttribute("value")
		node := emit(ax.RoleMeter, b.controlName(n), val, "")
		min := n.GetAttribute("min")
		if min == "" {
			min = "0"
		}
		max := n.GetAttribute("max")
		if max == "" {
			max = "1"
		}
		node.Props = axRangeProps(min, max, val, ariaValueText(n, val))
		return node, axBubble{}
	case dom.AtomH1, dom.AtomH2, dom.AtomH3, dom.AtomH4, dom.AtomH5, dom.AtomH6:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		node := emit(ax.RoleHeading, b.contentName(n, nil, nil), "", "")
		node.Level = headingLevel(n)
		return node, axBubble{}
	case dom.AtomA:
		if href := n.GetAttribute("href"); href != "" && visible {
			return emit(ax.RoleLink, b.contentName(n, nil, nil), "", href), axBubble{}
		}
		return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
	case dom.AtomImg:
		if !visible {
			return nil, axBubble{}
		}
		return emit(ax.RoleImage, b.imageName(n), "", ""), axBubble{}
	case dom.AtomButton:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		return emit(ax.RoleButton, b.contentName(n, nil, nil), "", ""), axBubble{}
	case dom.AtomInput:
		typ := strings.ToLower(n.GetAttribute("type"))
		if !visible || typ == "hidden" {
			return nil, axBubble{}
		}
		controlDisabled := dom.IsFormControlDisabled(n)
		switch typ {
		case "button", "submit", "reset":
			return emit(ax.RoleButton, b.buttonInputName(n), "", ""), axBubble{}
		case "image":
			return emit(ax.RoleButton, b.imageInputName(n), "", ""), axBubble{}
		case "checkbox":
			node := emit(ax.RoleCheckBox, b.controlName(n), "", "")
			node.Children = nil
			node.Disabled = controlDisabled
			node.Selected = axCheckedValue(n) == "true"
			node.Props = axCheckedProps(n, controlDisabled)
			return node, axBubble{}
		case "radio":
			node := emit(ax.RoleRadio, b.controlName(n), "", "")
			node.Children = nil
			node.Disabled = controlDisabled
			node.Selected = axCheckedValue(n) == "true"
			node.Props = axCheckedProps(n, controlDisabled)
			return node, axBubble{}
		case "range":
			min, max, now := axNativeRangeValues(n)
			node := emit(ax.RoleSlider, b.controlName(n), now, "")
			node.Children = nil
			node.Disabled = controlDisabled
			node.Props = axRangeProps(min, max, now, ariaValueText(n, now))
			if controlDisabled {
				node.Props = append(node.Props, ax.BoolProp("disabled", true))
			}
			return node, axBubble{}
		case "number":
			val := n.InputControlValue()
			node := emit(ax.RoleSpinButton, b.controlName(n), val, "")
			node.Children = nil
			node.Disabled = controlDisabled
			min := strings.TrimSpace(n.GetAttribute("min"))
			if min == "" {
				min = "0"
			}
			max := strings.TrimSpace(n.GetAttribute("max"))
			if max == "" {
				max = "0"
			}
			node.Props = axRangeProps(min, max, val, ariaValueText(n, val))
			if controlDisabled {
				node.Props = append(node.Props, ax.BoolProp("disabled", true))
			}
			return node, axBubble{}
		case "search":
			node := emit(ax.RoleSearchBox, b.controlName(n), n.InputControlValue(), "")
			node.Children = nil
			node.Disabled = controlDisabled
			return node, axBubble{}
		case "file":
			name := b.controlName(n)
			if name == "" {
				name = "Choose File"
			}
			node := emit(ax.RoleButton, name, "No file chosen", "")
			node.Children = nil
			node.Disabled = controlDisabled
			return node, axBubble{}
		case "date":
			node := emit(ax.RoleDate, b.controlName(n), n.InputControlValue(), "")
			node.Children = nil
			node.Disabled = controlDisabled
			return node, axBubble{}
		case "time":
			node := emit(ax.RoleTime, b.controlName(n), n.InputControlValue(), "")
			node.Children = nil
			node.Disabled = controlDisabled
			return node, axBubble{}
		case "datetime-local", "month", "week":
			node := emit(ax.RoleDateTime, b.controlName(n), n.InputControlValue(), "")
			node.Children = nil
			node.Disabled = controlDisabled
			return node, axBubble{}
		case "color":
			node := emit(ax.RoleColorWell, b.controlName(n), axColorValue(n), "")
			node.Children = nil
			node.Disabled = controlDisabled
			return node, axBubble{}
		default:
			return emit(ax.RoleTextField, b.controlName(n), n.InputControlValue(), ""), axBubble{}
		}
	case dom.AtomTextarea:
		if !visible {
			return nil, axBubble{}
		}
		node := emit(ax.RoleTextField, b.controlName(n), b.session.controlValue(n), "")
		node.Children = nil
		return node, axBubble{}
	case dom.AtomSelect:
		if !visible {
			return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
		}
		selected := SelectedOption(n)
		controlDisabled := dom.IsFormControlDisabled(n)
		options := make([]ax.Node, 0)
		groupIdx := make(map[*dom.Node]int)
		for _, option := range dom.SelectOptions(n) {
			node := ax.Node{
				Role: ax.RoleOption, RoleName: ax.RoleOption.String(), DOMNodeID: uint64(option.ID),
				Label:    option.OptionAccessibleName(),
				Selected: option.OptionSelected(), Disabled: option.OptionDisabled(),
				Props: optionAXProps(option, controlDisabled),
				X0:    x0, Y0: y0, X1: x1, Y1: y1,
			}
			group := option.Parent
			if group == nil || group.DataAtom != dom.AtomOptgroup {
				options = append(options, node)
				continue
			}
			idx, ok := groupIdx[group]
			if !ok {
				options = append(options, ax.Node{
					Role: ax.RoleGroup, RoleName: ax.RoleGroup.String(), DOMNodeID: uint64(group.ID),
					ID: group.GetAttribute("id"), Label: dom.NormalizeOptionText(group.GetAttribute("label")),
					X0: x0, Y0: y0, X1: x1, Y1: y1,
				})
				idx = len(options) - 1
				groupIdx[group] = idx
			}
			options[idx].Children = append(options[idx].Children, node)
		}
		selectLabel := b.controlName(n)
		listbox := dom.SelectAnnouncesListbox(n)
		display := ""
		if !listbox {
			if selected != nil {
				display = selected.OptionDisplayStyle()
			} else if opts := dom.SelectOptions(n); len(opts) > 0 {
				display = opts[0].OptionDisplayStyle()
			}
		}
		role := ax.RoleComboBox
		if listbox {
			role = ax.RoleListBox
		}
		combo := emit(role, selectLabel, display, "")
		combo.Disabled = controlDisabled
		combo.Children = options
		activeDescendant := selected
		if !listbox && !combo.Focused {
			activeDescendant = nil
		}
		combo.Props = selectAXProps(n, listbox, controlDisabled, combo.Focused, activeDescendant)
		return combo, axBubble{}
	}

	hasKids := false
	for _, k := range kids {
		if k.Role != ax.RoleStaticText {
			hasKids = true
			break
		}
	}
	if !hasKids && b.inlineBox(obj) {
		return nil, axBubble{text: label, x0: x0, y0: y0, x1: x1, y1: y1}
	}
	if len(kids) == 0 {
		return nil, axBubble{}
	}
	return emit(ax.RoleGroup, "", "", ""), axBubble{}
}
