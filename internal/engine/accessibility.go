package engine

import (
	"sort"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/ax"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
)

func (s *Session) AccessibilityTree() []ax.Node {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.accessibilityTreeLocked()
}

func (s *Session) accessibilityTreeLocked() []ax.Node {
	if s.Arena == nil || len(s.Arena.Objects) < 2 {
		return nil
	}
	b := &axBuilder{session: s, objs: s.Arena.Objects, focused: s.focus}
	root, bubble := b.visit(1)
	if root == nil {
		if bubble.text == "" {
			return nil
		}
		root = &ax.Node{Role: ax.RoleStaticText, Label: bubble.text,
			X0: bubble.x0, Y0: bubble.y0, X1: bubble.x1, Y1: bubble.y1}
	}
	doc := ax.Node{
		Role: ax.RoleDocument, RoleName: ax.RoleDocument.String(),
		ID: "goosie.document", DOMNodeID: uint64(s.Doc.Node.ID),
		X0: root.X0, Y0: root.Y0, X1: root.X1, Y1: root.Y1,
	}
	if root.Role == ax.RoleStaticText {
		doc.Children = append(doc.Children, *root)
	} else {
		doc.Children = append(doc.Children, root.Children...)
	}
	s.appendAccessibilityNodesWithoutLayout(&doc)
	s.appendValidationBubbleAX(&doc)
	return []ax.Node{doc}
}

func (s *Session) appendValidationBubbleAX(doc *ax.Node) {
	if s.validationAnchor == nil || s.validationMessage == "" {
		return
	}
	node := ax.Node{
		Role: ax.RoleStaticText, RoleName: ax.RoleStaticText.String(),
		ID: "goosie.validation-message", DOMNodeID: uint64(s.validationAnchor.ID),
		Label: s.validationMessage,
	}
	if obj := s.objectFor(s.validationAnchor); obj != nil {
		x0, y0, x1, y1 := obj.BorderRect()
		node.X0, node.Y0, node.X1, node.Y1 = x0, y0, x1, y1
	}
	doc.Children = append(doc.Children, node)
}

func (s *Session) appendAccessibilityNodesWithoutLayout(root *ax.Node) {
	if s == nil || root == nil || s.Doc == nil || s.jsRT == nil {
		return
	}
	known := make(map[uint64]bool)
	var index func([]ax.Node)
	index = func(nodes []ax.Node) {
		for i := range nodes {
			node := &nodes[i]
			if node.DOMNodeID != 0 {
				known[node.DOMNodeID] = true
			}
			index(node.Children)
		}
	}
	index([]ax.Node{*root})
	order := make(map[dom.NodeID]int)
	ordinal := 0
	var walk func(*dom.Node)
	walk = func(node *dom.Node) {
		if node == nil {
			return
		}
		order[node.ID] = ordinal
		ordinal++
		if node.ShadowRoot != nil {
			for child := node.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(&s.Doc.Node)

	walk = func(node *dom.Node) {
		if node == nil {
			return
		}
		if node.Element() && !known[uint64(node.ID)] && node.GetAttribute("aria-hidden") != "true" {
			roleValue := node.GetAttribute("role")
			if strings.TrimSpace(roleValue) == "" {
				roleValue = s.jsRT.ElementInternalsARIA(node, "role")
			}
			if strings.TrimSpace(roleValue) == "" && node.CustomSubmitBehavior {
				roleValue = "button"
			}
			role, standardName, hasRole := elementInternalsAXRole(roleValue)
			name, hasName := s.jsRT.ElementInternalsAccessibleName(node)
			if hasRole || hasName {
				computed := s.Styles[node.ID]
				if computed == nil || computed.Display != style.DisplayNone && computed.Visibility == "visible" {
					if !hasRole {
						role, standardName = ax.RoleGroup, "generic"
					}
					item := ax.Node{
						Role: role, RoleName: standardName, DOMNodeID: uint64(node.ID),
						ID: node.GetAttribute("id"), Label: name,
						Value:    axExplicitValue(node, role, ""),
						Disabled: ariaSaysTrue(node, "aria-disabled"),
						Props:    axWidgetProps(node, role, standardName),
					}
					switch role {
					case ax.RoleHeading:
						item.Level = headingLevel(node)
					case ax.RoleListItem:
						item.Level = listItemLevel(node)
					case ax.RoleTreeItem:
						item.Level = treeItemLevel(node)
					}
					parentAX := root
					for parent := node.Parent; parent != nil; parent = parent.Parent {
						if found := findAccessibilityNode(root, uint64(parent.ID)); found != nil {
							parentAX = found
							break
						}
					}
					parentAX.Children = append(parentAX.Children, item)
					known[uint64(node.ID)] = true
				}
			}
		}
		if node.ShadowRoot != nil {
			for child := node.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(&s.Doc.Node)
	var sortChildren func([]ax.Node)
	sortChildren = func(nodes []ax.Node) {
		sort.SliceStable(nodes, func(i, j int) bool {
			left, leftOK := order[dom.NodeID(nodes[i].DOMNodeID)]
			right, rightOK := order[dom.NodeID(nodes[j].DOMNodeID)]
			if leftOK && rightOK {
				return left < right
			}
			return leftOK
		})
		for i := range nodes {
			sortChildren(nodes[i].Children)
		}
	}
	sortChildren(root.Children)
}

func findAccessibilityNode(root *ax.Node, id uint64) *ax.Node {
	if root == nil {
		return nil
	}
	if root.DOMNodeID == id {
		return root
	}
	for i := range root.Children {
		if found := findAccessibilityNode(&root.Children[i], id); found != nil {
			return found
		}
	}
	return nil
}

func (s *Session) AccessibilityInfoForNode(node *dom.Node) (role, label string, ok bool) {
	if s == nil || node == nil {
		return "", "", false
	}
	var find func([]ax.Node) bool
	find = func(nodes []ax.Node) bool {
		for _, current := range nodes {
			if current.DOMNodeID == uint64(node.ID) {
				role, label = current.RoleName, current.Label
				if role == "" {
					role = current.Role.String()
				}
				ok = true
				return true
			}
			if find(current.Children) {
				return true
			}
		}
		return false
	}
	find(s.AccessibilityTree())
	return role, label, ok
}

type axBuilder struct {
	session  *Session
	objs     []layout.Object
	focused  *dom.Node
	nameBusy map[*dom.Node]bool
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
		t := strings.TrimSpace(obj.Node.DataContent)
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

func (b *axBuilder) nameHidden(n *dom.Node) bool {
	if n == nil {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(n.GetAttribute("aria-hidden")), "true") {
		return true
	}
	if n.HasAttribute("hidden") {
		return true
	}
	if b == nil || b.session == nil {
		return false
	}
	if computed := b.session.Styles[n.ID]; computed != nil {
		return computed.Display == style.DisplayNone || computed.Visibility == "hidden" || computed.Visibility == "collapse"
	}
	return false
}

func axSubtreeContains(root, target *dom.Node) bool {
	for node := root; node != nil; node = node.NextSibling {
		if node == target || axSubtreeContains(node.FirstChild, target) {
			return true
		}
	}
	return false
}

func axShadowRootFor(n *dom.Node) *dom.ShadowRoot {
	if n == nil {
		return nil
	}
	for parent := n.Parent; parent != nil; parent = parent.Parent {
		if root := parent.ShadowRoot; root != nil && axSubtreeContains(root.FirstChild, n) {
			return root
		}
	}
	return nil
}

func axWalkSiblings(n *dom.Node, visit func(*dom.Node) bool) bool {
	for node := n; node != nil; node = node.NextSibling {
		if !visit(node) || !axWalkSiblings(node.FirstChild, visit) {
			return false
		}
	}
	return true
}

func axWalkTree(n *dom.Node, visit func(*dom.Node) bool) bool {
	for node := n; node != nil; node = node.NextSibling {
		if !visit(node) || !axWalkSiblings(node.FirstChild, visit) {
			return false
		}
		if node.ShadowRoot != nil && !axWalkSiblings(node.ShadowRoot.FirstChild, visit) {
			return false
		}
	}
	return true
}

func (b *axBuilder) elementByIDInTree(n *dom.Node, id string) *dom.Node {
	if b == nil || b.session == nil || b.session.Doc == nil || id == "" {
		return nil
	}
	scope := axShadowRootFor(n)
	var found *dom.Node
	visit := func(candidate *dom.Node) bool {
		if candidate.Element() && candidate.GetAttribute("id") == id && axShadowRootFor(candidate) == scope {
			found = candidate
			return false
		}
		return true
	}
	if scope != nil {
		axWalkSiblings(scope.FirstChild, visit)
	} else {
		axWalkTree(&b.session.Doc.Node, visit)
	}
	return found
}

func (b *axBuilder) ariaName(n *dom.Node, visited map[*dom.Node]bool) (string, bool) {
	if n == nil {
		return "", false
	}
	if visited == nil {
		visited = make(map[*dom.Node]bool)
	}
	if ids := strings.Fields(n.GetAttribute("aria-labelledby")); len(ids) > 0 {
		var parts []string
		resolved := false
		for _, id := range ids {
			ref := b.elementByIDInTree(n, id)
			if ref == nil {
				continue
			}
			resolved = true
			if visited[ref] {
				continue
			}
			if name := b.referencedName(ref, visited); name != "" {
				parts = append(parts, name)
			}
		}
		if resolved {
			if name := strings.Join(parts, " "); name != "" {
				return name, true
			}
			return "", false
		}
	}
	if n.HasAttribute("aria-label") {
		if name := axNameText(n.GetAttribute("aria-label")); name != "" {
			return name, true
		}
	}
	return "", false
}

func (b *axBuilder) referencedName(n *dom.Node, visited map[*dom.Node]bool) string {
	if n == nil || visited[n] {
		return ""
	}
	visited[n] = true
	if n.HasAttribute("aria-label") {
		if name := axNameText(n.GetAttribute("aria-label")); name != "" {
			return name
		}
	}
	if n.DataAtom == dom.AtomImg {
		return b.imageName(n)
	}
	if name := b.nativeName(n); name != "" {
		return name
	}
	return b.contentName(n, visited, nil)
}

func (b *axBuilder) contentName(n *dom.Node, visited map[*dom.Node]bool, exclude *dom.Node) string {
	if n == nil {
		return ""
	}
	var out string
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		b.appendTextAlternative(child, exclude, visited, &out)
	}
	return out
}

func (b *axBuilder) appendTextAlternative(n *dom.Node, exclude *dom.Node, visited map[*dom.Node]bool, out *string) {
	if n == nil || n == exclude {
		return
	}
	if n.Type == dom.NodeText || n.Type == dom.NodeCDATASection {
		appendNameText(out, n.DataContent)
		return
	}
	if !n.Element() {
		return
	}
	if b.nameHidden(n) {
		return
	}
	switch n.DataAtom {
	case dom.AtomScript, dom.AtomStyle, dom.AtomTemplate, dom.AtomHead, dom.AtomNoscript:
		return
	}
	if name, ok := b.ariaName(n, visited); ok {
		appendNameText(out, name)
		return
	}
	if n.DataAtom == dom.AtomImg {
		appendNameText(out, b.imageName(n))
		return
	}
	switch n.DataAtom {
	case dom.AtomInput, dom.AtomTextarea, dom.AtomSelect, dom.AtomMeter, dom.AtomProgress:
		appendNameText(out, b.controlName(n))
		return
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		b.appendTextAlternative(child, exclude, visited, out)
	}
}

func axNameFromContent(role ax.Role, standardName string) bool {
	switch role {
	case ax.RoleLink, ax.RoleButton, ax.RoleHeading, ax.RoleOption, ax.RoleCheckBox, ax.RoleRadio,
		ax.RoleSwitch, ax.RoleTab, ax.RoleMenuItem, ax.RoleTreeItem, ax.RoleCell, ax.RoleGridCell,
		ax.RoleColumnHeader, ax.RoleRowHeader:
		return true
	case ax.RoleGroup:
		return standardName == "tooltip"
	}
	return false
}

func (b *axBuilder) nameFor(n *dom.Node, role ax.Role, standardName string) (string, bool) {
	if n == nil {
		return "", false
	}
	if b.nameHidden(n) {
		return "", false
	}
	visited := make(map[*dom.Node]bool)
	visited[n] = true
	if name, ok := b.ariaName(n, visited); ok {
		return name, true
	}
	if b.session != nil && b.session.jsRT != nil {
		if internals, set := b.session.jsRT.ElementInternalsAccessibleName(n); set {
			labelledby := strings.TrimSpace(n.GetAttribute("aria-labelledby"))
			if internals != "" {
				if labelledby == "" {
					return internals, true
				}
			} else if labelledby != "" && b.session.jsRT.HasElementInternals(n) {
				return "", true
			}
		}
	}
	if name := b.nativeName(n); name != "" {
		return name, false
	}
	if axNameFromContent(role, standardName) {
		if name := b.contentName(n, visited, nil); name != "" {
			return name, false
		}
	}
	if title := axNameText(n.GetAttribute("title")); title != "" {
		return title, false
	}
	return "", false
}

func (b *axBuilder) nativeName(n *dom.Node) string {
	if n == nil {
		return ""
	}
	switch n.DataAtom {
	case dom.AtomInput, dom.AtomTextarea, dom.AtomSelect, dom.AtomMeter, dom.AtomProgress:
		return b.controlName(n)
	case dom.AtomImg:
		return b.imageName(n)
	case dom.AtomFieldset:
		return b.fieldsetName(n)
	case dom.AtomTable:
		return b.tableName(n)
	}
	return ""
}

func axPlaceholderControl(n *dom.Node) bool {
	if n == nil {
		return false
	}
	if n.DataAtom == dom.AtomTextarea {
		return true
	}
	if n.DataAtom != dom.AtomInput {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(n.GetAttribute("type"))) {
	case "text", "search", "number", "email", "url", "tel", "password":
		return true
	}
	return false
}

func (b *axBuilder) controlName(n *dom.Node) string {
	if n == nil {
		return ""
	}
	if b.nameBusy[n] {
		return ""
	}
	if b.nameBusy == nil {
		b.nameBusy = make(map[*dom.Node]bool)
	}
	b.nameBusy[n] = true
	defer delete(b.nameBusy, n)
	if name, ok := b.ariaName(n, nil); ok {
		return name
	}
	if label := b.associatedLabel(n); label != "" {
		return label
	}
	if n.DataAtom == dom.AtomInput {
		typ := strings.ToLower(strings.TrimSpace(n.GetAttribute("type")))
		switch typ {
		case "submit", "reset", "button":
			if n.HasAttribute("value") {
				return axNameText(n.InputControlValue())
			}
			switch typ {
			case "submit":
				return "Submit"
			case "reset":
				return "Reset"
			}
			return ""
		}
	}
	if title := axNameText(n.GetAttribute("title")); title != "" {
		return title
	}
	if axPlaceholderControl(n) {
		return axNameText(n.GetAttribute("placeholder"))
	}
	return ""
}

func (b *axBuilder) buttonInputName(n *dom.Node) string {
	if n == nil {
		return ""
	}
	if name, ok := b.ariaName(n, nil); ok {
		return name
	}
	if label := b.associatedLabel(n); label != "" {
		return label
	}
	if n.HasAttribute("value") {
		return axNameText(n.InputControlValue())
	}
	typ := strings.ToLower(strings.TrimSpace(n.GetAttribute("type")))
	switch typ {
	case "submit":
		return "Submit"
	case "reset":
		return "Reset"
	}
	if title := axNameText(n.GetAttribute("title")); title != "" {
		return title
	}
	return ""
}

func (b *axBuilder) imageInputName(n *dom.Node) string {
	if n == nil {
		return ""
	}
	if name, ok := b.ariaName(n, nil); ok {
		return name
	}
	if label := b.associatedLabel(n); label != "" {
		return label
	}
	if n.HasAttribute("alt") {
		return axNameText(n.GetAttribute("alt"))
	}
	return "Submit"
}

func (b *axBuilder) imageName(n *dom.Node) string {
	if n == nil {
		return ""
	}
	if name, ok := b.ariaName(n, nil); ok {
		return name
	}
	if n.HasAttribute("alt") {
		return axNameText(n.GetAttribute("alt"))
	}
	return axNameText(n.GetAttribute("title"))
}

func (b *axBuilder) fieldsetName(n *dom.Node) string {
	if n == nil {
		return ""
	}
	if name, ok := b.ariaName(n, nil); ok {
		return name
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.DataAtom == dom.AtomLegend {
			return b.contentName(child, nil, nil)
		}
	}
	return ""
}

func (b *axBuilder) tableName(n *dom.Node) string {
	if n == nil {
		return ""
	}
	if name, ok := b.ariaName(n, nil); ok {
		return name
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.DataAtom == dom.AtomCaption {
			if name := b.contentName(child, nil, nil); name != "" {
				return name
			}
		}
	}
	return axNameText(n.GetAttribute("summary"))
}

func (b *axBuilder) associatedLabel(n *dom.Node) string {
	if n == nil || b == nil || b.session == nil || b.session.Doc == nil {
		return ""
	}
	id := n.GetAttribute("id")
	scope := axShadowRootFor(n)
	var parts []string
	visited := make(map[*dom.Node]bool)
	consider := func(candidate *dom.Node) bool {
		if candidate.DataAtom != dom.AtomLabel || axShadowRootFor(candidate) != scope {
			return true
		}
		associated := id != "" && candidate.GetAttribute("for") == id
		if !associated {
			for parent := n.Parent; parent != nil; parent = parent.Parent {
				if parent == candidate {
					associated = true
					break
				}
			}
		}
		if associated {
			if name := b.contentName(candidate, visited, n); name != "" {
				parts = append(parts, name)
			}
		}
		return true
	}
	if scope != nil {
		axWalkSiblings(scope.FirstChild, consider)
	} else {
		axWalkTree(&b.session.Doc.Node, consider)
	}
	return strings.Join(parts, " ")
}

func (b *axBuilder) collect(obj *layout.Object) ([]ax.Node, string) {
	var kids []ax.Node
	var words []string
	lastWasText := false
	appendText := func(t string, bx0, by0, bx1, by1 float32) {
		if n := len(kids); lastWasText && n > 0 && kids[n-1].Role == ax.RoleStaticText {
			k := &kids[n-1]
			k.Label += " " + t
			if bx0 < k.X0 {
				k.X0 = bx0
			}
			if by0 < k.Y0 {
				k.Y0 = by0
			}
			if bx1 > k.X1 {
				k.X1 = bx1
			}
			if by1 > k.Y1 {
				k.Y1 = by1
			}
			return
		}
		kids = append(kids, ax.Node{Role: ax.RoleStaticText, Label: t,
			X0: bx0, Y0: by0, X1: bx1, Y1: by1})
		lastWasText = true
	}
	for k := obj.FirstKid; k != 0 && int(k) < len(b.objs); k = b.objs[k].NextSibling {
		ck := &b.objs[k]
		if ck.Node != nil && ck.Node.Type == dom.NodeText {
			if t := strings.TrimSpace(ck.Node.DataContent); t != "" {
				if rx0, ry0, rx1, ry1 := ck.BorderRect(); rx0 < rx1 && ry0 < ry1 {
					words = append(words, t)
					appendText(t, rx0, ry0, rx1, ry1)
				}
			}
			continue
		}
		node, bubble := b.visit(k)
		if node != nil {
			kids = append(kids, *node)
			lastWasText = false
			continue
		}
		if bubble.text != "" {
			words = append(words, bubble.text)
			appendText(bubble.text, bubble.x0, bubble.y0, bubble.x1, bubble.y1)
		}
	}
	return kids, strings.Join(words, " ")
}

func (b *axBuilder) bounds(obj *layout.Object, kids []ax.Node) (x0, y0, x1, y1 float32) {
	x0, y0, x1, y1 = obj.BorderRect()
	if x0 < x1 && y0 < y1 {
		return
	}
	for _, k := range kids {
		if k.X1 <= k.X0 && k.Y1 <= k.Y0 {
			continue
		}
		if x1 <= x0 && y1 <= y0 {
			x0, y0, x1, y1 = k.X0, k.Y0, k.X1, k.Y1
			continue
		}
		if k.X0 < x0 {
			x0 = k.X0
		}
		if k.Y0 < y0 {
			y0 = k.Y0
		}
		if k.X1 > x1 {
			x1 = k.X1
		}
		if k.Y1 > y1 {
			y1 = k.Y1
		}
	}
	return
}

func (b *axBuilder) inlineBox(obj *layout.Object) bool {
	return obj.Style != nil && obj.Style.Display == style.DisplayInline
}
