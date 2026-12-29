package js

import (
	"net/url"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func isSubmitButton(node *dom.Node) bool {
	if node == nil || node.Namespace != dom.NSHTML {
		return false
	}
	typ := strings.ToLower(node.GetAttribute("type"))
	switch node.Data {
	case "button":
		return typ != "button" && typ != "reset"
	case "input":
		return typ == "submit" || typ == "image"
	default:
		return false
	}
}

func isResetButton(node *dom.Node) bool {
	if node == nil || node.Namespace != dom.NSHTML {
		return false
	}
	typ := strings.ToLower(node.GetAttribute("type"))
	switch node.Data {
	case "button":
		return typ == "reset"
	case "input":
		return typ == "reset"
	default:
		return false
	}
}

func (r *Runtime) clickHTMLElement(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || !node.Element() {
		return goja.Undefined()
	}
	if dom.IsDisableableFormControl(node) && dom.IsFormControlDisabled(node) {
		return goja.Undefined()
	}
	if r.submitBehaviorDisabled(node) {
		return goja.Undefined()
	}
	owner := r.formOwner(node)
	previousSubmitter, previousActivationFrames := r.activeSubmitter, r.activationFormFrames
	if owner != nil {
		r.activeSubmitter = node
		r.activationFormFrames = nil
	}
	clickEvent := dom.NewTrustedPointerEvent("click", 0, 0, 0)
	if pointer := clickEvent.AsPointer(); pointer != nil {
		pointer.Detail = 1
	}
	clickAllowed := r.dispatchClickActivation(node, clickEvent)
	activationFrames := r.activationFormFrames
	r.activeSubmitter, r.activationFormFrames = previousSubmitter, previousActivationFrames
	if !clickAllowed {
		return goja.Undefined()
	}
	if label := labelForClick(node); label != nil {
		if control := r.labelControl(label); control != nil && !dom.IsFormControlDisabled(control) {
			controlClick := dom.NewTrustedPointerEvent("click", 0, 0, 0)
			if r.dispatchClickActivation(control, controlClick) && r.opts.OnFocusChange != nil {
				r.opts.OnFocusChange(control, true)
			}
		}
	}
	popoverInvoker := node
	if popoverInvoker.Data != "button" && popoverInvoker.Data != "input" {
		for ancestor := node.Parent; ancestor != nil; ancestor = ancestor.Parent {
			if ancestor.Data == "button" || ancestor.Data == "input" {
				popoverInvoker = ancestor
				break
			}
		}
	}
	if (popoverInvoker.Data == "button" || popoverInvoker.Data == "input") && popoverInvoker.HasAttribute("popovertarget") {
		formActionTakesPrecedence := r.formOwner(popoverInvoker) != nil && (isSubmitButton(popoverInvoker) || isResetButton(popoverInvoker))
		if !formActionTakesPrecedence {
			r.activatePopoverTarget(popoverInvoker, popoverInvoker.GetAttribute("popovertarget"), popoverInvoker.GetAttribute("popovertargetaction"))
			return goja.Undefined()
		}
	}
	if popoverInvoker.Data == "button" && popoverInvoker.HasAttribute("commandfor") {
		if strings.EqualFold(strings.TrimSpace(popoverInvoker.GetAttribute("command")), "toggle") {
			if target := r.popoverTargetForInvoker(popoverInvoker, popoverInvoker.GetAttribute("commandfor")); target != nil && target.Data == "details" {
				r.SetDetailsOpen(target, !target.HasAttribute("open"), popoverInvoker)
				return goja.Undefined()
			}
		}
		if action, ok := popoverCommandAction(popoverInvoker.GetAttribute("command")); ok {
			formActionTakesPrecedence := r.formOwner(popoverInvoker) != nil && (isSubmitButton(popoverInvoker) || isResetButton(popoverInvoker))
			if !formActionTakesPrecedence {
				r.activatePopoverTarget(popoverInvoker, popoverInvoker.GetAttribute("commandfor"), action)
				return goja.Undefined()
			}
		}
	}
	if node.Data == "summary" {
		for details := node.Parent; details != nil; details = details.Parent {
			if !details.Element() || details.Data != "details" {
				continue
			}
			firstSummary := (*dom.Node)(nil)
			for child := details.FirstChild; child != nil; child = child.NextSibling {
				if child.Element() && child.Data == "summary" {
					firstSummary = child
					break
				}
			}
			if firstSummary == node {
				r.SetDetailsOpen(details, !details.HasAttribute("open"), nil)
				r.notifyMutation()
			}
			break
		}
	}
	if node.Data == "details" {
		hasSummary := false
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Element() && child.Data == "summary" {
				hasSummary = true
				break
			}
		}
		if !hasSummary {
			r.SetDetailsOpen(node, !node.HasAttribute("open"), nil)
		}
	}
	if (node.Data == "a" || node.Data == "area") && !dom.IsContentEditable(node) {
		if node.HasAttribute("download") {
			return goja.Undefined()
		}
		href := strings.TrimSpace(node.GetAttribute("href"))
		if node.Data == "a" && len(href) >= len("javascript:") && strings.EqualFold(href[:len("javascript:")], "javascript:") {
			r.runJavaScriptURL(node, href[len("javascript:"):])
			return goja.Undefined()
		}
		r.activateLink(node)
	}
	if (isSubmitButton(node) || r.isCustomSubmitButton(node)) && !dom.IsFormControlDisabled(node) {
		owner = r.formOwner(node)
		if owner != nil {
			r.requestSubmitWithBeforeNavigation(owner, node, func() {
				for _, frame := range activationFrames {
					r.cancelPlannedFormNavigation(frame)
				}
			})
		}
	} else if isResetButton(node) && !dom.IsFormControlDisabled(node) {
		if owner := r.formOwner(node); owner != nil {
			r.resetFormWithCallbackTiming(owner, true)
		}
	}
	return goja.Undefined()
}

func popoverCommandAction(command string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(command)) {
	case "show-popover":
		return "show", true
	case "hide-popover":
		return "hide", true
	case "toggle-popover":
		return "toggle", true
	default:
		return "", false
	}
}

func (r *Runtime) activatePopoverTarget(invoker *dom.Node, targetID, action string) {
	if r.domDoc == nil || targetID == "" {
		return
	}
	target := r.popoverTargetForInvoker(invoker, targetID)
	if target == nil || !target.HasAttribute("popover") {
		return
	}
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "show":
		if !target.IsPopoverOpen {
			if invoker != nil {
				if r.popoverInvokers == nil {
					r.popoverInvokers = make(map[*dom.Node]*dom.Node)
				}
				r.popoverInvokers[target] = invoker
			}
			if !r.setPopoverOpenFrom(target, true, invoker) && r.popoverInvokers != nil {
				delete(r.popoverInvokers, target)
			}
		}
	case "hide":
		if target.IsPopoverOpen {
			r.setPopoverOpenFrom(target, false, invoker)
		}
	default:
		opening := !target.IsPopoverOpen
		if opening && invoker != nil {
			if r.popoverInvokers == nil {
				r.popoverInvokers = make(map[*dom.Node]*dom.Node)
			}
			r.popoverInvokers[target] = invoker
		}
		if !r.setPopoverOpenFrom(target, opening, invoker) && opening && r.popoverInvokers != nil {
			delete(r.popoverInvokers, target)
		}
	}
}

func (r *Runtime) popoverTargetForInvoker(invoker *dom.Node, id string) *dom.Node {
	if invoker == nil || id == "" {
		return r.domDoc.ElementByID(id)
	}
	for ancestor := invoker; ancestor != nil; ancestor = ancestor.Parent {
		if ancestor.ShadowRoot == nil || !containsTreeNode(ancestor.ShadowRoot.FirstChild, invoker) {
			continue
		}
		return findElementByIDInTree(ancestor.ShadowRoot.FirstChild, id)
	}
	return r.domDoc.ElementByID(id)
}

func containsTreeNode(root, target *dom.Node) bool {
	for node := root; node != nil; node = node.NextSibling {
		if node == target || containsTreeNode(node.FirstChild, target) {
			return true
		}
	}
	return false
}

func findElementByIDInTree(root *dom.Node, id string) *dom.Node {
	for node := root; node != nil; node = node.NextSibling {
		if node.Element() && node.GetAttribute("id") == id {
			return node
		}
		if found := findElementByIDInTree(node.FirstChild, id); found != nil {
			return found
		}
	}
	return nil
}

func shadowTreeHost(node *dom.Node) *dom.Node {
	for ancestor := node; ancestor != nil; ancestor = ancestor.Parent {
		if ancestor.ShadowRoot != nil && containsTreeNode(ancestor.ShadowRoot.FirstChild, node) {
			return ancestor
		}
	}
	return nil
}

func labelForClick(target *dom.Node) *dom.Node {
	if target == nil {
		return nil
	}
	for label := target; label != nil; label = label.Parent {
		if !label.Element() || label.Data != "label" {
			continue
		}
		for node := target; node != nil && node != label; node = node.Parent {
			if node.Element() {
				switch node.Data {
				case "button", "input", "select", "summary", "textarea":
					return nil
				case "a", "area", "audio", "video":
					if node.HasAttribute("href") || node.HasAttribute("controls") {
						return nil
					}
				}
			}
		}
		return label
	}
	return nil
}

func (r *Runtime) activateLinkFragment(href string) {
	if href == "" {
		return
	}
	oldURL, base := r.locationState()
	if base == nil || !base.IsAbs() {
		return
	}
	reference, err := url.Parse(href)
	if err != nil {
		return
	}
	resolved := base.ResolveReference(reference)
	if reference.Fragment == "" && reference.RawFragment == "" && strings.Contains(href, "#") {
		resolved.Fragment, resolved.RawFragment = "", ""
	}
	if !strings.EqualFold(base.Scheme, resolved.Scheme) || !strings.EqualFold(base.Host, resolved.Host) || base.EscapedPath() != resolved.EscapedPath() || base.RawQuery != resolved.RawQuery {
		return
	}
	oldFragment := base.EscapedFragment()
	newFragment := resolved.EscapedFragment()
	if oldFragment == newFragment {
		return
	}
	newURL := resolved.String()
	r.setLocation(newURL)
	r.revealFragmentTarget(newFragment, true)
	event := dom.NewHashChangeEvent("hashchange", false, false, oldURL, newURL)
	r.fireWindowListeners(&event.Event, true)
	if !event.Event.PropagationStopped() {
		r.fireWindowListeners(&event.Event, false)
	}
}

func (r *Runtime) activateLink(node *dom.Node) {
	if node == nil || !node.HasAttribute("href") {
		return
	}
	href := strings.TrimSpace(node.GetAttribute("href"))
	contextRuntime, frame := r.browsingContextForNode(node)
	if contextRuntime == nil {
		contextRuntime = r
	}
	targetName := strings.TrimSpace(node.GetAttribute("target"))
	if targetName == "" && node.Doc != nil {
		node.Doc.Node.Walk(func(candidate *dom.Node) bool {
			if candidate.Element() && candidate.Namespace == dom.NSHTML && candidate.Data == "base" && candidate.HasAttribute("target") {
				targetName = strings.TrimSpace(candidate.GetAttribute("target"))
				return false
			}
			return true
		})
	}
	if strings.EqualFold(targetName, "_blank") {
		_, destination, ok := r.resolveURLForNode(href, node)
		if !ok || destination == nil {
			return
		}
		rel := node.GetAttribute("rel")
		noOpener := relContainsToken(rel, "noopener") || relContainsToken(rel, "noreferrer") || !relContainsToken(rel, "opener")
		var opener goja.Value
		if !noOpener {
			if node.Doc == r.domDoc {
				opener = r.vm.GlobalObject()
			} else if frame != nil {
				opener = contextRuntime.iframeWindow(frame)
			} else {
				opener = r.vm.GlobalObject()
			}
		}
		name := targetName
		r.openBrowsingContext(destination.String(), name, opener)
		activationRuntime := r
		if owner, sourceFrame := r.browsingContextForNode(node); owner != nil && sourceFrame != nil {
			activationRuntime = owner
			if child := owner.iframeChildRuntimes[sourceFrame]; child != nil {
				activationRuntime = child
			}
		}
		activationRuntime.SetTransientUserActivation(false)
		return
	}
	if targetName != "" && !strings.HasPrefix(targetName, "_") {
		if targetRuntime, targetFrame := r.findNamedBrowsingContext(targetName); targetFrame != nil {
			_, destination, ok := r.resolveURLForNode(href, node)
			if ok && destination != nil {
				targetRuntime.scheduleIFrameNavigation(targetFrame, destination.String())
			}
			return
		}
		_, destination, ok := r.resolveURLForNode(href, node)
		if !ok || destination == nil {
			return
		}
		var opener goja.Value
		if !relContainsToken(node.GetAttribute("rel"), "noopener") && !relContainsToken(node.GetAttribute("rel"), "noreferrer") {
			if node.Doc == r.domDoc {
				opener = r.vm.GlobalObject()
			} else if frame != nil {
				opener = contextRuntime.iframeWindow(frame)
			} else {
				opener = r.vm.GlobalObject()
			}
		}
		r.openBrowsingContext(destination.String(), targetName, opener)
		return
	}
	if frame != nil {
		destinationRuntime, destinationFrame := contextRuntime, frame
		switch {
		case targetName == "" || strings.EqualFold(targetName, "_self"):
		case (strings.EqualFold(targetName, "_parent") || strings.EqualFold(targetName, "_top")) && contextRuntime.iframeOpenedContexts[frame]:
		case (strings.EqualFold(targetName, "_parent") || strings.EqualFold(targetName, "_top")) && contextRuntime.iframeParent != nil:
			destinationRuntime = contextRuntime.iframeParent
			destinationFrame = contextRuntime.iframeParentFrame
		default:
			return
		}
		_, target, ok := r.resolveURLForNode(href, node)
		current := r.documentURLForNode(node)
		if ok && target != nil && current != nil {
			withoutFragment := *target
			withoutFragment.Fragment, withoutFragment.RawFragment = "", ""
			currentWithoutFragment := *current
			currentWithoutFragment.Fragment, currentWithoutFragment.RawFragment = "", ""
			if withoutFragment.String() != currentWithoutFragment.String() {
				destinationRuntime.scheduleIFrameNavigation(destinationFrame, target.String())
			}
		}
		return
	}
	r.activateLinkFragment(href)
}

func (r *Runtime) findNamedBrowsingContext(name string) (*Runtime, *dom.Node) {
	if r == nil {
		return nil, nil
	}
	root := r
	for root.iframeParent != nil {
		root = root.iframeParent
	}
	seen := make(map[*Runtime]bool)
	var search func(*Runtime) (*Runtime, *dom.Node)
	search = func(runtime *Runtime) (*Runtime, *dom.Node) {
		if runtime == nil || seen[runtime] {
			return nil, nil
		}
		seen[runtime] = true
		if runtime.domDoc != nil {
			var found *dom.Node
			runtime.domDoc.Node.Walk(func(node *dom.Node) bool {
				if node.Element() && node.Namespace == dom.NSHTML && node.Data == "iframe" && node.GetAttribute("name") == name {
					found = node
					return false
				}
				return true
			})
			if found != nil {
				return runtime, found
			}
		}
		for _, child := range runtime.iframeChildRuntimes {
			if owner, frame := search(child); frame != nil {
				return owner, frame
			}
		}
		return nil, nil
	}
	return search(root)
}

func (r *Runtime) browsingContextForNode(node *dom.Node) (*Runtime, *dom.Node) {
	if node == nil || node.Doc == nil {
		return nil, nil
	}
	return r.browsingContextForDocument(node.Doc)
}

func (r *Runtime) browsingContextForDocument(doc *dom.Document) (*Runtime, *dom.Node) {
	if r == nil || doc == nil {
		return nil, nil
	}
	if doc == r.domDoc {
		if r.iframeParent != nil && r.iframeParentFrame != nil {
			return r.iframeParent, r.iframeParentFrame
		}
		return r, nil
	}
	for frame, candidate := range r.iframeDocuments {
		if candidate == doc {
			return r, frame
		}
		if child := r.iframeChildRuntimes[frame]; child != nil {
			if owner, childFrame := child.browsingContextForDocument(doc); owner != nil {
				return owner, childFrame
			}
		}
	}
	return nil, nil
}

func relContainsToken(rel, token string) bool {
	for _, value := range strings.FieldsFunc(rel, func(r rune) bool {
		return r == '\t' || r == '\n' || r == '\f' || r == '\r' || r == ' '
	}) {
		if strings.EqualFold(value, token) {
			return true
		}
	}
	return false
}

func (r *Runtime) revealFragmentTarget(fragment string, allowSmooth bool) {
	if r == nil || r.domDoc == nil || fragment == "" {
		return
	}
	identifier, err := url.PathUnescape(fragment)
	if err != nil {
		identifier = fragment
	}
	target := r.domDoc.ElementByID(identifier)
	if target == nil {
		var walk func(*dom.Node)
		walk = func(parent *dom.Node) {
			for node := parent; node != nil && target == nil; node = node.NextSibling {
				if node.Element() && node.Data == "a" && node.GetAttribute("name") == identifier {
					target = node
					return
				}
				walk(node.FirstChild)
			}
		}
		walk(&r.domDoc.Node)
	}
	if target == nil {
		return
	}
	for ancestor := target.Parent; ancestor != nil; ancestor = ancestor.Parent {
		if ancestor.Element() && ancestor.Data == "details" && !ancestor.HasAttribute("open") {
			r.SetDetailsOpen(ancestor, true, nil)
		}
	}
	if geometry := r.layoutGeometryProvider(); geometry != nil {
		info, ok := geometry(target)
		if !ok {
			for ancestor := target.Parent; ancestor != nil && !ok; ancestor = ancestor.Parent {
				if ancestor.Element() && ancestor.Data == "details" {
					info, ok = geometry(ancestor)
				}
			}
		}
		if ok {
			if allowSmooth && r.effectiveScrollBehavior(r.documentScrollingElementNode(), "") {
				r.scrollMu.Lock()
				curX := r.windowScrollX
				r.scrollMu.Unlock()
				r.startWindowSmoothScroll(curX, info.Y)
			} else {
				r.scrollMu.Lock()
				curX := r.windowScrollX
				r.scrollMu.Unlock()
				r.setWindowScroll(curX, info.Y, false)
			}
		}
	}
}

func (r *Runtime) testDriverClick(target goja.Value) {
	node := r.getNode(target)
	if node == nil || !node.Element() {
		return
	}
	if dom.IsFormControlDisabled(node) {
		r.dispatchWithWindowStep(node, dom.NewTrustedPointerEvent("pointerdown", 0, 0, 0))
		r.dispatchWithWindowStep(node, dom.NewTrustedPointerEvent("pointerup", 0, 0, 0))
		return
	}
	for _, typ := range []string{"pointerdown", "mousedown", "pointerup", "mouseup"} {
		if typ == "pointerdown" && r.opts.OnActiveState != nil {
			r.opts.OnActiveState(node, true)
		}
		if typ == "pointerup" && r.opts.OnActiveState != nil {
			r.opts.OnActiveState(node, false)
		}
		switch typ {
		case "pointerdown", "pointerup":
			r.dispatchWithWindowStep(node, dom.NewTrustedPointerEvent(typ, 0, 0, 0))
		default:
			buttons := 0
			if typ == "mousedown" {
				buttons = 1
			}
			r.dispatchWithWindowStep(node, dom.NewTrustedMouseEvent(typ, 0, 0, 0, buttons, 1))
		}
		if typ == "pointerdown" {
			if r.testDriverPointerDown == nil {
				r.testDriverPointerDown = make(map[string]*dom.Node)
			}
			r.testDriverPointerDown["mouse"] = node
		} else if typ == "pointerup" {
			r.handleTestDriverPointerUp(node, "mouse", 0)
		}
		if typ == "mousedown" && r.opts.OnFocusChange != nil && dialogFocusCandidate(node, true) {
			r.opts.OnFocusChange(node, true)
		}
	}
	r.clickHTMLElement(goja.FunctionCall{This: target})
}

func (r *Runtime) dispatchClickActivation(node *dom.Node, event *dom.Event) bool {
	if node == nil || event == nil {
		return true
	}
	activation := node
	return r.dispatchClickWithActivation(node, event, activation, false)
}

func (r *Runtime) dispatchSyntheticClick(node *dom.Node, event *dom.Event) bool {
	if node == nil || event == nil {
		return true
	}
	if event.AsMouse() == nil {
		return r.dispatchWithWindowStep(node, event)
	}
	activation := nearestClickActivationTarget(node, event.Bubbles())
	return r.dispatchClickWithActivation(node, event, activation, true)
}

func nearestClickActivationTarget(node *dom.Node, bubbles bool) *dom.Node {
	for cur := node; cur != nil; cur = cur.Parent {
		if hasClickActivationBehavior(cur) {
			return cur
		}
		if !bubbles {
			break
		}
	}
	return nil
}

func hasClickActivationBehavior(node *dom.Node) bool {
	if node == nil || !node.Element() {
		return false
	}
	switch node.Data {
	case "input":
		switch strings.ToLower(node.GetAttribute("type")) {
		case "checkbox", "radio", "submit", "reset", "image", "file", "button", "color", "date", "datetime-local", "month", "time", "week":
			return true
		}
		return false
	case "button":
		return true
	case "a", "area":
		return node.HasAttribute("href")
	case "summary":
		return true
	case "details":
		return true
	case "label":
		return true
	case "option":
		return true
	}
	return false
}

func (r *Runtime) dispatchClickWithActivation(node *dom.Node, event *dom.Event, activation *dom.Node, fullActivation bool) bool {
	if node == nil || event == nil {
		return true
	}
	if activation == nil {
		return r.dispatchWithWindowStep(node, event)
	}
	var radioMembers []*dom.Node
	var radioChecked []bool
	var changed bool
	var checkboxChecked bool
	checkbox := activation.Data == "input" && strings.EqualFold(activation.GetAttribute("type"), "checkbox")
	radio := activation.Data == "input" && strings.EqualFold(activation.GetAttribute("type"), "radio")
	preClickActivated := checkbox || radio
	switch {
	case checkbox:
		checkboxChecked = activation.InputChecked()
		changed = true
		activation.SetInputChecked(!checkboxChecked, true)
		activation.InputIndeterminate = false
	case radio:
		radioMembers = r.radioButtonGroupMembers(activation)
		radioChecked = make([]bool, len(radioMembers))
		for i, member := range radioMembers {
			radioChecked[i] = member.InputChecked()
		}
		changed = !activation.InputChecked()
		if changed {
			r.setInputCheckedness(activation, true)
		}
	}

	allowed := r.dispatchWithWindowStep(node, event)
	if !preClickActivated && fullActivation {
		// activation behavior for non-checkbox/radio happens after dispatch when not canceled
		if allowed {
			r.runSyntheticClickActivation(activation)
		}
		return allowed
	}
	if !preClickActivated {
		if allowed && activation.Data == "select" {
			activation.PickerOpen = true
			r.notifyMutation()
		}
		if allowed && activation.Data == "input" && r.HasTransientUserActivation() {
			typ := strings.ToLower(strings.TrimSpace(activation.GetAttribute("type")))
			switch typ {
			case "color", "date", "datetime-local", "file", "month", "time", "week":
				r.SetTransientUserActivation(false)
			}
			if typ == "file" {
				r.requestFilePicker(activation)
			}
		}
		return allowed
	}
	if !allowed {
		switch {
		case checkbox:
			activation.SetInputChecked(checkboxChecked, true)
			activation.InputIndeterminate = false
		case radio:
			for i, member := range radioMembers {
				member.SetInputChecked(radioChecked[i], true)
			}
		}
	}
	if changed && allowed && activation.IsConnected() {
		if checkbox || radio {
			activation.UserInteracted = true
			activation.MarkStyleDirty()
		}
		r.dispatchWithWindowStep(activation, dom.NewTrustedEvent("input", true, false))
		r.dispatchWithWindowStep(activation, dom.NewTrustedEvent("change", true, false))
	}
	return allowed
}

func (r *Runtime) runSyntheticClickActivation(node *dom.Node) {
	if node == nil || !node.Element() {
		return
	}
	// labels activate their associated control
	if node.Data == "label" {
		if control := r.labelControl(node); control != nil && !dom.IsFormControlDisabled(control) {
			controlClick := dom.NewTrustedPointerEvent("click", 0, 0, 0)
			if controlClick.AsPointer() != nil {
				controlClick.AsPointer().Detail = 1
			}
			r.dispatchClickWithActivation(control, controlClick, control, false)
			if r.opts.OnFocusChange != nil {
				r.opts.OnFocusChange(control, true)
			}
		}
		return
	}

	if node.Data == "summary" {
		for details := node.Parent; details != nil; details = details.Parent {
			if !details.Element() || details.Data != "details" {
				continue
			}
			firstSummary := (*dom.Node)(nil)
			for child := details.FirstChild; child != nil; child = child.NextSibling {
				if child.Element() && child.Data == "summary" {
					firstSummary = child
					break
				}
			}
			if firstSummary == node {
				r.SetDetailsOpen(details, !details.HasAttribute("open"), nil)
				r.notifyMutation()
			}
			return
		}
	}
	if node.Data == "details" {
		hasSummary := false
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Element() && child.Data == "summary" {
				hasSummary = true
				break
			}
		}
		if !hasSummary {
			r.SetDetailsOpen(node, !node.HasAttribute("open"), nil)
		}
		return
	}

	if node.Data == "input" {
		typ := strings.ToLower(node.GetAttribute("type"))
		switch typ {
		case "file":
			if !dom.IsFormControlDisabled(node) && r.HasTransientUserActivation() {
				r.SetTransientUserActivation(false)
				r.requestFilePicker(node)
			}
			return
		case "submit", "image":
			if !dom.IsFormControlDisabled(node) {
				if form := r.formOwner(node); form != nil {
					r.requestSubmitWithBeforeNavigation(form, node, nil)
				}
			}
			return
		case "reset":
			if !dom.IsFormControlDisabled(node) {
				if form := r.formOwner(node); form != nil {
					r.resetFormWithCallbackTiming(form, true)
				}
			}
			return
		}
	}

	if node.Data == "button" {
		if dom.IsFormControlDisabled(node) {
			return
		}
		if node.HasAttribute("popovertarget") {
			formActionTakesPrecedence := r.formOwner(node) != nil && (isSubmitButton(node) || isResetButton(node))
			if !formActionTakesPrecedence {
				r.activatePopoverTarget(node, node.GetAttribute("popovertarget"), node.GetAttribute("popovertargetaction"))
				return
			}
		}
		if node.HasAttribute("commandfor") {
			if strings.EqualFold(strings.TrimSpace(node.GetAttribute("command")), "toggle") {
				if target := r.popoverTargetForInvoker(node, node.GetAttribute("commandfor")); target != nil && target.Data == "details" {
					r.SetDetailsOpen(target, !target.HasAttribute("open"), node)
					return
				}
			}
			if action, ok := popoverCommandAction(node.GetAttribute("command")); ok {
				formActionTakesPrecedence := r.formOwner(node) != nil && (isSubmitButton(node) || isResetButton(node))
				if !formActionTakesPrecedence {
					r.activatePopoverTarget(node, node.GetAttribute("commandfor"), action)
					return
				}
			}
		}
		btnType := strings.ToLower(node.GetAttribute("type"))
		switch btnType {
		case "submit", "":
			if form := r.formOwner(node); form != nil {
				r.requestSubmitWithBeforeNavigation(form, node, nil)
			}
		case "reset":
			if form := r.formOwner(node); form != nil {
				r.resetFormWithCallbackTiming(form, true)
			}
		}
		return
	}

	if (node.Data == "a" || node.Data == "area") && !dom.IsContentEditable(node) {
		if node.HasAttribute("download") {
			return
		}
		href := strings.TrimSpace(node.GetAttribute("href"))
		if node.Data == "a" && len(href) >= len("javascript:") && strings.EqualFold(href[:len("javascript:")], "javascript:") {
			r.runJavaScriptURL(node, href[len("javascript:"):])
			return
		}
		if href != "" {
			r.activateLink(node)
		}
		return
	}
}

func (r *Runtime) runJavaScriptURL(anchor *dom.Node, source string) {
	if anchor == nil || source == "" {
		return
	}
	runtime := r
	if anchor.Doc != nil {
		if frame := r.iframeFrameForDocument(&anchor.Doc.Node); frame != nil {
			if child := r.iframeChildRuntimes[frame]; child != nil {
				runtime = child
			}
		}
	}
	if !runtime.opts.ScriptingDisabled {
		_ = runtime.Run(source, "javascript-url")
	}
}
