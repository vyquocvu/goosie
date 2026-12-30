package engine

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/ax"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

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

func (b *axBuilder) ensureIDIndex(scope *dom.ShadowRoot) map[string]*dom.Node {
	if b.idIndex == nil {
		b.idIndex = make(map[*dom.ShadowRoot]map[string]*dom.Node)
	}
	if idx, ok := b.idIndex[scope]; ok {
		return idx
	}
	idx := make(map[string]*dom.Node)
	visit := func(candidate *dom.Node) bool {
		if candidate.Element() && axShadowRootFor(candidate) == scope {
			if id := candidate.GetAttribute("id"); id != "" {
				if _, exists := idx[id]; !exists {
					idx[id] = candidate
				}
			}
		}
		return true
	}
	if scope != nil {
		axWalkSiblings(scope.FirstChild, visit)
	} else {
		axWalkTree(&b.session.Doc.Node, visit)
	}
	b.idIndex[scope] = idx
	return idx
}

func (b *axBuilder) elementByIDInTree(n *dom.Node, id string) *dom.Node {
	if b == nil || b.session == nil || b.session.Doc == nil || id == "" {
		return nil
	}
	scope := axShadowRootFor(n)
	return b.ensureIDIndex(scope)[id]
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

func (b *axBuilder) ensureLabelIndex(scope *dom.ShadowRoot) map[string][]*dom.Node {
	if b.labelsByFor == nil {
		b.labelsByFor = make(map[*dom.ShadowRoot]map[string][]*dom.Node)
	}
	if idx, ok := b.labelsByFor[scope]; ok {
		return idx
	}
	idx := make(map[string][]*dom.Node)
	visit := func(candidate *dom.Node) bool {
		if candidate.DataAtom == dom.AtomLabel && axShadowRootFor(candidate) == scope {
			if target := candidate.GetAttribute("for"); target != "" {
				idx[target] = append(idx[target], candidate)
			}
		}
		return true
	}
	if scope != nil {
		axWalkSiblings(scope.FirstChild, visit)
	} else {
		axWalkTree(&b.session.Doc.Node, visit)
	}
	b.labelsByFor[scope] = idx
	return idx
}

func (b *axBuilder) associatedLabel(n *dom.Node) string {
	if n == nil || b == nil || b.session == nil || b.session.Doc == nil {
		return ""
	}
	id := n.GetAttribute("id")
	scope := axShadowRootFor(n)
	var matches []*dom.Node
	for parent := n.Parent; parent != nil; parent = parent.Parent {
		if parent.DataAtom == dom.AtomLabel && axShadowRootFor(parent) == scope {
			matches = append(matches, parent)
		}
	}
	if id != "" {
		for _, candidate := range b.ensureLabelIndex(scope)[id] {
			dup := false
			for _, m := range matches {
				if m == candidate {
					dup = true
					break
				}
			}
			if !dup {
				matches = append(matches, candidate)
			}
		}
	}
	if len(matches) == 0 {
		return ""
	}
	var parts []string
	visited := make(map[*dom.Node]bool)
	for _, candidate := range matches {
		if name := b.contentName(candidate, visited, n); name != "" {
			parts = append(parts, name)
		}
	}
	return strings.Join(parts, " ")
}
