package js

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

func autocompleteContactHint(value string) bool {
	switch value {
	case "home", "work", "mobile", "fax", "pager":
		return true
	default:
		return false
	}
}

func autocompleteField(value string) bool {
	switch value {
	case "name", "honorific-prefix", "given-name", "additional-name", "family-name", "honorific-suffix", "nickname", "username", "new-password", "current-password", "one-time-code", "organization-title", "organization", "street-address", "address-line1", "address-line2", "address-line3", "address-level4", "address-level3", "address-level2", "address-level1", "country", "country-name", "postal-code", "cc-name", "cc-given-name", "cc-additional-name", "cc-family-name", "cc-number", "cc-exp", "cc-exp-month", "cc-exp-year", "cc-csc", "cc-type", "transaction-currency", "transaction-amount", "language", "bday", "bday-day", "bday-month", "bday-year", "sex", "url", "photo", "tel", "tel-country-code", "tel-national", "tel-area-code", "tel-local", "tel-local-prefix", "tel-local-suffix", "tel-extension", "email", "impp", "webauthn":
		return true
	default:
		return false
	}
}

func (r *Runtime) listedFormControls(form *dom.Node) []*dom.Node {
	if form == nil || form.Doc == nil {
		return nil
	}
	var result []*dom.Node
	walkFormTreeScope(form.Doc, r.shadowRootForNode(form), func(node *dom.Node) bool {
		if node == form || (!isListedFormElement(node) && !r.isFormAssociatedCustomElement(node)) {
			return true
		}
		if r.formOwner(node) == form {
			result = append(result, node)
		}
		return true
	})
	return result
}

func isListedFormElement(node *dom.Node) bool {
	if node == nil || !node.Element() || node.Namespace != dom.NSHTML {
		return false
	}
	switch node.Data {
	case "button", "fieldset", "input", "object", "output", "select", "textarea":
		if dom.IsImageInput(node) {
			return false
		}
		return true
	default:
		return false
	}
}

func isFormAssociatedElement(node *dom.Node) bool {
	if node == nil || !node.Element() || node.Namespace != dom.NSHTML {
		return false
	}
	if dom.IsImageInput(node) {
		return true
	}
	return isListedFormElement(node)
}

func (r *Runtime) formOwner(control *dom.Node) *dom.Node {
	if !isFormAssociatedElement(control) {
		if r.isFormAssociatedCustomElement(control) {
			return r.customFormOwner(control)
		}
		return nil
	}
	if id, hasFormAttribute := nullNamespaceAttribute(control, "form"); hasFormAttribute {
		if id == "" {
			return nil
		}
		var owner *dom.Node
		r.walkRadioGroupTreeScope(control, func(node *dom.Node) bool {
			formID, hasID := nullNamespaceAttribute(node, "id")
			if node.Element() && node.Namespace == dom.NSHTML && node.Data == "form" && hasID && formID == id {
				owner = node
				return false
			}
			return true
		})
		return owner
	}
	shadowRoot := r.shadowRootForNode(control)
	if control.FormOwner != nil && (shadowRoot == nil || nodeSubtreeContains(shadowRoot.FirstChild, control.FormOwner)) {
		return control.FormOwner
	}
	for parent := control.Parent; parent != nil; parent = parent.Parent {
		if shadowRoot != nil && parent == shadowRoot.Host {
			break
		}
		if parent.Element() && parent.Namespace == dom.NSHTML && parent.Data == "form" {
			return parent
		}
	}
	return nil
}

func (r *Runtime) walkRadioGroupTreeScope(control *dom.Node, visit func(*dom.Node) bool) {
	if control == nil || visit == nil {
		return
	}
	if shadowRoot := r.shadowRootForNode(control); shadowRoot != nil {
		walkFormTreeScope(control.Doc, shadowRoot, visit)
		return
	}
	if control.IsConnected() && control.Doc != nil {
		walkFormTreeScope(control.Doc, nil, visit)
		return
	}
	root := control
	for root.Parent != nil {
		root = root.Parent
	}
	root.Walk(visit)
}

func (r *Runtime) setInputCheckedness(control *dom.Node, checked bool) bool {
	if control == nil || control.Data != "input" {
		return false
	}
	changed := control.InputChecked() != checked
	if checked && strings.EqualFold(control.GetAttribute("type"), "radio") {
		name := control.GetAttribute("name")
		if name != "" {
			owner := r.formOwner(control)
			r.walkRadioGroupTreeScope(control, func(candidate *dom.Node) bool {
				if candidate != control && candidate.Data == "input" && strings.EqualFold(candidate.GetAttribute("type"), "radio") && candidate.GetAttribute("name") == name && r.formOwner(candidate) == owner && candidate.InputChecked() {
					candidate.SetInputChecked(false, true)
					changed = true
				}
				return true
			})
		}
	}
	control.SetInputChecked(checked, true)
	return changed
}

func (r *Runtime) radioButtonGroupMembers(control *dom.Node) []*dom.Node {
	if control == nil || control.Data != "input" || !strings.EqualFold(control.GetAttribute("type"), "radio") {
		return nil
	}
	name := control.GetAttribute("name")
	if name == "" {
		return []*dom.Node{control}
	}
	owner := r.formOwner(control)
	var members []*dom.Node
	r.walkRadioGroupTreeScope(control, func(candidate *dom.Node) bool {
		if candidate.Element() && candidate.Namespace == dom.NSHTML && candidate.Data == "input" &&
			strings.EqualFold(candidate.GetAttribute("type"), "radio") && candidate.GetAttribute("name") == name && r.formOwner(candidate) == owner {
			members = append(members, candidate)
		}
		return true
	})
	return members
}

func (r *Runtime) radioGroupHasChecked(control *dom.Node) bool {
	for _, member := range r.radioButtonGroupMembers(control) {
		if member.InputChecked() {
			return true
		}
	}
	return false
}

func (r *Runtime) markRadioGroupAttributeMutation(node *dom.Node, name, namespace string) {
	if r == nil || namespace != "" || node == nil {
		return
	}
	name = strings.ToLower(name)
	if node.Data == "input" && (name == "type" || strings.EqualFold(node.GetAttribute("type"), "radio") && (name == "checked" || name == "name" || name == "form")) {
		r.markRadioGroupTreeDirty(node)
	} else if node.Data == "form" && name == "id" {
		r.markRadioGroupTreeDirty(node)
	}
}

func (r *Runtime) markRadioGroupTreeDirty(node *dom.Node) {
	if r == nil || node == nil {
		return
	}
	if node.IsConnected() {
		r.radioGroupsDirty = true
		return
	}
	r.reconcileRadioGroupsForTree(node)
}

func (r *Runtime) markRadioGroupsDirtyForNodes(nodes []*dom.Node) {
	if r == nil {
		return
	}
	clearParserFormOwners(nodes)
	for _, node := range nodes {
		hasRadioRelevantNode := false
		walkParserFormOwnerTree([]*dom.Node{node}, func(current *dom.Node) {
			if current.Element() && current.Namespace == dom.NSHTML &&
				(current.Data == "form" && current.HasAttribute("id") || current.Data == "input" && strings.EqualFold(current.GetAttribute("type"), "radio")) {
				hasRadioRelevantNode = true
			}
		})
		if hasRadioRelevantNode {
			r.markRadioGroupTreeDirty(node)
		}
	}
}

func clearParserFormOwners(nodes []*dom.Node) {
	walkParserFormOwnerTree(nodes, func(node *dom.Node) {
		node.FormOwner = nil
	})
}

func walkParserFormOwnerTree(nodes []*dom.Node, visit func(*dom.Node)) {
	pending := append([]*dom.Node(nil), nodes...)
	seen := make(map[*dom.Node]struct{})
	for len(pending) > 0 {
		last := len(pending) - 1
		current := pending[last]
		pending = pending[:last]
		if current == nil {
			continue
		}
		if _, ok := seen[current]; ok {
			continue
		}
		seen[current] = struct{}{}
		visit(current)
		pending = append(pending, current.NextSibling, current.FirstChild)
		if current.ShadowRoot != nil {
			pending = append(pending, current.ShadowRoot.FirstChild)
		}
	}
}

func (r *Runtime) reconcileRadioGroupsForTree(control *dom.Node) {
	if r == nil || control == nil {
		return
	}
	type key struct {
		form *dom.Node
		name string
	}
	groups := make(map[key]*dom.Node)
	r.walkRadioGroupTreeScope(control, func(node *dom.Node) bool {
		if !node.Element() || node.Namespace != dom.NSHTML || node.Data != "input" || !strings.EqualFold(node.GetAttribute("type"), "radio") || !node.InputChecked() {
			return true
		}
		name := node.GetAttribute("name")
		if name == "" {
			return true
		}
		form := r.formOwner(node)
		if form == nil {
			return true
		}
		group := key{form: form, name: name}
		if earlier := groups[group]; earlier != nil {
			earlier.SetInputChecked(false, true)
		}
		groups[group] = node
		return true
	})
}

func (r *Runtime) reconcileDirtyRadioGroups() {
	if r == nil || !r.radioGroupsDirty {
		return
	}
	r.radioGroupsDirty = false
	r.reconcileConnectedRadioGroups()
}

func (r *Runtime) reconcileConnectedRadioGroups() {
	if r == nil || r.domDoc == nil {
		return
	}
	type key struct {
		treeScope *dom.ShadowRoot
		form      *dom.Node
		name      string
	}
	var reconcileScope func(*dom.ShadowRoot)
	reconcileScope = func(shadowRoot *dom.ShadowRoot) {
		groups := make(map[key]*dom.Node)
		var nestedRoots []*dom.ShadowRoot
		walkFormTreeScope(r.domDoc, shadowRoot, func(node *dom.Node) bool {
			if node.ShadowRoot != nil {
				nestedRoots = append(nestedRoots, node.ShadowRoot)
			}
			if !node.Element() || node.Namespace != dom.NSHTML || node.Data != "input" || !strings.EqualFold(node.GetAttribute("type"), "radio") || !node.IsConnected() || !node.InputChecked() {
				return true
			}
			name := node.GetAttribute("name")
			if name == "" {
				return true
			}
			group := key{treeScope: shadowRoot, form: r.formOwner(node), name: name}
			if earlier := groups[group]; earlier != nil {
				earlier.SetInputChecked(false, true)
			}
			groups[group] = node
			return true
		})
		for _, nested := range nestedRoots {
			reconcileScope(nested)
		}
	}
	reconcileScope(nil)
}

func nullNamespaceAttribute(node *dom.Node, name string) (string, bool) {
	if node == nil {
		return "", false
	}
	for _, attr := range node.Attr {
		if attr.NamespaceURI == "" && attr.Namespace == dom.NSHTML && attr.Name == name {
			return attr.Value, true
		}
	}
	return "", false
}

func (r *Runtime) shadowRootForNode(target *dom.Node) *dom.ShadowRoot {
	if target == nil {
		return nil
	}
	for parent := target.Parent; parent != nil; parent = parent.Parent {
		root := parent.ShadowRoot
		if root != nil && nodeSubtreeContains(root.FirstChild, target) {
			return root
		}
	}
	return nil
}

func nodeSubtreeContains(root, target *dom.Node) bool {
	for node := root; node != nil; node = node.NextSibling {
		if node == target || nodeSubtreeContains(node.FirstChild, target) {
			return true
		}
	}
	return false
}

func walkFormTreeScope(doc *dom.Document, shadowRoot *dom.ShadowRoot, visit func(*dom.Node) bool) {
	if shadowRoot != nil {
		var walk func(*dom.Node) bool
		walk = func(parent *dom.Node) bool {
			for node := parent; node != nil; node = node.NextSibling {
				if !visit(node) || !walk(node.FirstChild) {
					return false
				}
			}
			return true
		}
		walk(shadowRoot.FirstChild)
		return
	}
	if doc != nil {
		doc.Node.Walk(visit)
	}
}
