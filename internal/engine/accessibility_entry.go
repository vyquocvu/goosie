package engine

import (
	"sort"
	"strings"

	"github.com/vyquocvu/goosie/internal/ax"
	"github.com/vyquocvu/goosie/internal/dom"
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
