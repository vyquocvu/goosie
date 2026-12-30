package engine

import (
	"sort"
	"strings"
	"sync/atomic"

	"github.com/vyquocvu/goosie/internal/ax"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
)

type axTreeCache struct {
	nodes             []ax.Node
	valid             bool
	arena             *layout.Arena
	treeSeq           uint64
	styleDOMSeq       uint64
	styleResolves     uint64
	layoutBuilds      uint64
	displayListBuilds uint64
	focus             *dom.Node
	caret             int
	marked            string
	valAnchor         *dom.Node
	valMsg            string
}

func (s *Session) AccessibilityTree() []ax.Node {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.accessibilityTreeLocked()
}

func (s *Session) AccessibilityGeneration() uint64 {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.axGen
}

func (s *Session) accessibilityTreeLocked() []ax.Node {
	if s.Arena == nil || len(s.Arena.Objects) < 2 {
		return nil
	}
	var treeSeq uint64
	if s.Doc != nil {
		treeSeq = s.Doc.TreeSeq()
	}
	styleDOMSeq := atomic.LoadUint64(&s.styleDOMSeq)
	styleResolves := s.workCounts.styleResolves.Load()
	layoutBuilds := s.workCounts.layoutBuilds.Load()
	displayListBuilds := s.workCounts.displayListBuilds.Load()
	c := &s.axCache
	if c.valid &&
		c.arena == s.Arena &&
		c.treeSeq == treeSeq &&
		c.styleDOMSeq == styleDOMSeq &&
		c.styleResolves == styleResolves &&
		c.layoutBuilds == layoutBuilds &&
		c.displayListBuilds == displayListBuilds &&
		c.focus == s.focus &&
		c.caret == s.caret &&
		c.marked == s.marked &&
		c.valAnchor == s.validationAnchor &&
		c.valMsg == s.validationMessage {
		return c.nodes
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
	nodes := []ax.Node{doc}
	s.axGen++
	*c = axTreeCache{
		nodes:             nodes,
		valid:             true,
		arena:             s.Arena,
		treeSeq:           treeSeq,
		styleDOMSeq:       styleDOMSeq,
		styleResolves:     styleResolves,
		layoutBuilds:      layoutBuilds,
		displayListBuilds: displayListBuilds,
		focus:             s.focus,
		caret:             s.caret,
		marked:            s.marked,
		valAnchor:         s.validationAnchor,
		valMsg:            s.validationMessage,
	}
	return nodes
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
	byDOMID := make(map[uint64]*ax.Node)
	known := make(map[uint64]bool)
	var index func([]ax.Node)
	index = func(nodes []ax.Node) {
		for i := range nodes {
			node := &nodes[i]
			if node.DOMNodeID != 0 {
				known[node.DOMNodeID] = true
				if _, exists := byDOMID[node.DOMNodeID]; !exists {
					byDOMID[node.DOMNodeID] = node
				}
			}
			index(node.Children)
		}
	}
	byDOMID[root.DOMNodeID] = root
	index(root.Children)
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

	type pendingAX struct {
		parentDOMID uint64
		item        ax.Node
	}
	var pending []pendingAX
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
					var parentDOMID uint64
					for parent := node.Parent; parent != nil; parent = parent.Parent {
						if known[uint64(parent.ID)] {
							parentDOMID = uint64(parent.ID)
							break
						}
					}
					pending = append(pending, pendingAX{parentDOMID: parentDOMID, item: item})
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
	for _, p := range pending {
		parentAX := root
		if p.parentDOMID != 0 {
			if found := byDOMID[p.parentDOMID]; found != nil {
				parentAX = found
			} else if found := findAccessibilityNode(root, p.parentDOMID); found != nil {
				parentAX = found
			}
		}
		oldCap := cap(parentAX.Children)
		parentAX.Children = append(parentAX.Children, p.item)
		if cap(parentAX.Children) != oldCap {
			for i := range parentAX.Children {
				child := &parentAX.Children[i]
				if child.DOMNodeID != 0 {
					byDOMID[child.DOMNodeID] = child
				}
			}
		} else {
			child := &parentAX.Children[len(parentAX.Children)-1]
			if child.DOMNodeID != 0 {
				byDOMID[child.DOMNodeID] = child
			}
		}
	}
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
