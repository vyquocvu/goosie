package js

import (
	"net/url"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) resetForm(form *dom.Node) {
	r.resetFormWithCallbackTiming(form, false)
}

func (r *Runtime) resetFormWithCallbackTiming(form *dom.Node, deferCallbacks bool) {
	if form == nil || form.Data != "form" || r.formResetInProgress[form] {
		return
	}
	if r.formResetInProgress == nil {
		r.formResetInProgress = make(map[*dom.Node]bool)
	}
	r.formResetInProgress[form] = true
	defer delete(r.formResetInProgress, form)
	event := dom.NewTrustedEvent("reset", false, true)
	if !dom.DispatchEvent(form, event) {
		return
	}
	for _, control := range r.listedFormControls(form) {
		control.UserInteracted = false
		control.ValueChangedByUser = false
		control.MarkStyleDirty()
		switch control.Data {
		case "input":
			typ := strings.ToLower(control.GetAttribute("type"))
			if typ == "checkbox" || typ == "radio" {
				control.ResetInputChecked()
				if typ == "radio" && control.InputChecked() {
					r.reconcileRadioGroupsForTree(control)
				}
			} else {
				control.ResetInputControlValue()
			}
			if typ == "file" {
				r.clearInputFiles(control)
			}
		case "textarea":
			control.ResetInputControlValue()
		case "select":
			control.SelectNoSelection = false
			for _, option := range dom.SelectOptions(control) {
				option.ResetOptionSelectedness()
			}
			dom.NormalizeSelectSelectedness(control)
		case "output":
			value := control.ResetOutputControlValue()
			r.setNodeTextContent(control, value)
		}
	}
	var resetCallbacks []*dom.Node
	for _, control := range r.listedFormControls(form) {
		if r.isFormAssociatedCustomElement(control) {
			resetCallbacks = append(resetCallbacks, control)
		}
	}
	if deferCallbacks {
		r.queueMicrotask(func() error {
			for _, control := range resetCallbacks {
				r.invokeLifecycleCallback(control, "formResetCallback")
			}
			return nil
		})
	} else {
		for _, control := range resetCallbacks {
			r.invokeLifecycleCallback(control, "formResetCallback")
		}
	}
	r.notifyMutation()
}

func formHasListedControl(r *Runtime, form, candidate *dom.Node) bool {
	for _, control := range r.listedFormControls(form) {
		if control == candidate {
			return true
		}
	}
	return false
}

func (r *Runtime) requestSubmit(form, submitter *dom.Node) {
	r.requestSubmitWithBeforeNavigation(form, submitter, nil)
}

func (r *Runtime) requestSubmitWithBeforeNavigation(form, submitter *dom.Node, beforeNavigation func()) bool {
	if form == nil || form.Data != "form" || r.formSubmissionInProgress[form] || r.constructingFormEntryList[form] {
		return false
	}
	if r.formSubmissionInProgress == nil {
		r.formSubmissionInProgress = make(map[*dom.Node]bool)
	}
	r.formSubmissionInProgress[form] = true
	defer delete(r.formSubmissionInProgress, form)
	if !form.IsConnected() {
		return false
	}
	noValidate := form.HasAttribute("novalidate") || submitter != nil && submitter.HasAttribute("formnovalidate") || (submitter != nil && r.submitBehaviorBool(submitter, "formNoValidate"))
	if !noValidate {
		r.markFormControlsUserInteracted(form)
		if !r.checkFormValidityWithReport(form, true) {
			return false
		}
	}
	event := dom.NewTrustedSubmitEvent("submit", true, true, submitter)
	if !dom.DispatchEvent(form, &event.Event) {
		return false
	}
	if beforeNavigation != nil {
		beforeNavigation()
	}
	r.navigateFormTarget(form, submitter)
	return true
}

func (r *Runtime) navigateFormTarget(form, submitter *dom.Node) {
	r.navigateFormTargetWithTarget(form, submitter, "", false)
}

func (r *Runtime) NavigateFormTargetToFrame(form, submitter *dom.Node) bool {
	if form == nil || form.Doc == nil || (r.domDoc != nil && r.domDoc != form.Doc) {
		return false
	}
	target := strings.TrimSpace(form.GetAttribute("target"))
	if isSubmitButton(submitter) && submitter.HasAttribute("formtarget") {
		target = strings.TrimSpace(submitter.GetAttribute("formtarget"))
	}
	if target == "" || strings.HasPrefix(target, "_") {
		return false
	}
	found := false
	form.Doc.Node.Walk(func(node *dom.Node) bool {
		if node.Element() && node.Data == "iframe" && node.GetAttribute("name") == target {
			found = true
			return false
		}
		return true
	})
	if !found {
		return false
	}
	r.navigateFormTargetWithTarget(form, submitter, target, true)
	return true
}

func (r *Runtime) navigateFormTargetWithTarget(form, submitter *dom.Node, targetOverride string, hasTargetOverride bool) {
	if form == nil || r.constructingFormEntryList[form] {
		return
	}
	target := form.GetAttribute("target")
	if submitter != nil && submitter.HasAttribute("formtarget") {
		target = submitter.GetAttribute("formtarget")
	}
	if submitter != nil {
		if v := r.submitBehaviorString(submitter, "formTarget"); v != "" {
			target = v
		}
	}
	if hasTargetOverride {
		target = targetOverride
	}
	if form.Doc == nil {
		return
	}
	methodEarly := strings.ToLower(form.GetAttribute("method"))
	if methodEarly == "" {
		methodEarly = "get"
	}
	if submitter != nil && submitter.HasAttribute("formmethod") {
		methodEarly = strings.ToLower(submitter.GetAttribute("formmethod"))
	}
	if submitter != nil {
		if v := r.submitBehaviorString(submitter, "formMethod"); v != "" {
			methodEarly = strings.ToLower(v)
		}
	}
	if methodEarly == "dialog" {
		dialogNode := form.Parent
		for dialogNode != nil && !(dialogNode.Element() && dialogNode.Data == "dialog") {
			dialogNode = dialogNode.Parent
		}
		if dialogNode != nil && dialogNode.HasAttribute("open") {
			wasOpenWithFocus := r.hasDialogFocusReturn(dialogNode)
			if submitter != nil && r.isCustomSubmitButton(submitter) {
				dialogNode.ReturnValue = r.submitBehaviorString(submitter, "value")
			} else if submitter != nil && submitter.HasAttribute("value") {
				dialogNode.ReturnValue = submitter.GetAttribute("value")
			}
			dialogNode.RemoveAttribute("open")
			dialogNode.IsModal = false
			dialogNode.MarkStyleDirty()
			if wasOpenWithFocus {
				r.RestoreDialogFocus(dialogNode)
			}
			r.QueueTask(func() {
				dom.DispatchEvent(dialogNode, dom.NewTrustedEvent("close", false, false))
			})
			r.notifyMutation()
		}
		return
	}
	destination := r
	var frame *dom.Node
	if target == "" || strings.EqualFold(target, "_self") {
		var ownerFrame *dom.Node
		if form.Doc != nil {
			ownerFrame = r.iframeFrameForDocument(&form.Doc.Node)
		}
		if ownerFrame != nil {
			destination = r
			frame = ownerFrame
		} else if r.iframeParent != nil && r.iframeParentFrame != nil {
			destination = r.iframeParent
			frame = r.iframeParentFrame
		} else {
			return
		}
	} else if strings.HasPrefix(target, "_") {
		return
	} else {
		form.Doc.Node.Walk(func(node *dom.Node) bool {
			if node.Element() && node.Data == "iframe" && node.GetAttribute("name") == target {
				frame = node
				return false
			}
			return true
		})
	}
	if frame == nil {
		return
	}
	if r.activeSubmitter != nil && r.formOwner(r.activeSubmitter) == form {
		r.activationFormFrames = append(r.activationFormFrames, frame)
	}
	action := form.GetAttribute("action")
	if submitter != nil && submitter.HasAttribute("formaction") {
		action = submitter.GetAttribute("formaction")
	}
	if submitter != nil {
		if v := r.submitBehaviorString(submitter, "formAction"); v != "" {
			action = v
		}
	}
	encoding := formSubmissionEncoding(form)
	if action == "" {
		if pageURL := r.documentURL(); pageURL != nil {
			action = pageURL.String()
		}
	} else {
		action = encodeFormActionQuery(action, encoding)
		action = r.resolveURLString(action)
	}
	parsed, err := url.Parse(action)
	if err != nil {
		return
	}
	method := strings.ToLower(form.GetAttribute("method"))
	if method == "" {
		method = "get"
	}
	enctype := strings.ToLower(form.GetAttribute("enctype"))
	if enctype == "" {
		enctype = "application/x-www-form-urlencoded"
	}
	if submitter != nil {
		if submitter.HasAttribute("formmethod") {
			method = strings.ToLower(submitter.GetAttribute("formmethod"))
		}
		if submitter.HasAttribute("formenctype") {
			enctype = strings.ToLower(submitter.GetAttribute("formenctype"))
		}
		if v := r.submitBehaviorString(submitter, "formMethod"); v != "" {
			method = strings.ToLower(v)
		}
		if v := r.submitBehaviorString(submitter, "formEnctype"); v != "" {
			enctype = strings.ToLower(v)
		}
	}
	formData := r.formDataForSubmission(form, submitter, encoding)
	if !form.IsConnected() {
		return
	}
	if method == "dialog" {
		dialogNode := form.Parent
		for dialogNode != nil && !(dialogNode.Element() && dialogNode.Data == "dialog") {
			dialogNode = dialogNode.Parent
		}
		if dialogNode != nil && dialogNode.HasAttribute("open") {
			wasOpenWithFocus := r.hasDialogFocusReturn(dialogNode)
			if submitter != nil && r.isCustomSubmitButton(submitter) {
				dialogNode.ReturnValue = r.submitBehaviorString(submitter, "value")
			} else if submitter != nil && submitter.HasAttribute("value") {
				dialogNode.ReturnValue = submitter.GetAttribute("value")
			}
			dialogNode.RemoveAttribute("open")
			dialogNode.IsModal = false
			dialogNode.MarkStyleDirty()
			if wasOpenWithFocus {
				r.RestoreDialogFocus(dialogNode)
			}
			r.QueueTask(func() {
				dom.DispatchEvent(dialogNode, dom.NewTrustedEvent("close", false, false))
			})
			r.notifyMutation()
		}
		return
	}
	if method != "get" && method != "post" {
		return
	}
	navigationID := destination.nextIFrameNavigationID(frame)
	if destination.formNavigationFrames == nil {
		destination.formNavigationFrames = make(map[*dom.Node]*dom.Node)
	}
	destination.formNavigationFrames[form] = frame
	if method == "get" {
		encodedData := make([]string, 0, len(formData.entries))
		for _, entry := range formData.entries {
			encodedData = append(encodedData, url.QueryEscape(normalizeFormDataLineBreaks(entry.name))+"="+url.QueryEscape(r.formDataSubmissionValue(entry)))
		}
		parsed.RawQuery = strings.Join(encodedData, "&")
		parsed.ForceQuery = true
		if destination.plannedIFrameGETURLs == nil {
			destination.plannedIFrameGETURLs = make(map[*dom.Node]string)
		}
		if destination.iframeFormRequests != nil {
			delete(destination.iframeFormRequests, frame)
		}
		pending := destination.pendingIFrames[:0]
		for _, queued := range destination.pendingIFrames {
			if queued != frame {
				pending = append(pending, queued)
			}
		}
		destination.pendingIFrames = pending
		destination.plannedIFrameGETURLs[frame] = parsed.String()
		destination.QueueTask(func() {
			if destination.iframeNavigationIDs[frame] != navigationID {
				return
			}
			targetURL := destination.plannedIFrameGETURLs[frame]
			delete(destination.plannedIFrameGETURLs, frame)
			if targetURL == "" || !frame.IsConnected() {
				return
			}
			if wrapper, ok := destination.wrapNode(frame).(*goja.Object); ok {
				_ = wrapper.Set("src", targetURL)
				destination.flushIFrameLoads()
				if destination.iframeNavigationIDs[frame] == navigationID {
					delete(destination.formNavigationFrames, form)
				}
			}
		})
		return
	} else if method == "post" {
		contentType := enctype
		var body []byte
		switch enctype {
		case "multipart/form-data":
			boundary, encoded, err := r.encodeMultipartFormData(formData, encoding)
			if err != nil {
				return
			}
			contentType += "; boundary=" + boundary
			body = encoded
		case "text/plain":
			var text strings.Builder
			for _, entry := range formData.entries {
				text.WriteString(normalizeFormDataLineBreaks(entry.name))
				text.WriteByte('=')
				text.WriteString(normalizeFormDataLineBreaks(r.formDataSubmissionValue(entry)))
				text.WriteString("\r\n")
			}
			body = []byte(text.String())
		default:
			pairs := make([]string, 0, len(formData.entries))
			for _, entry := range formData.entries {
				pairs = append(pairs, url.QueryEscape(normalizeFormDataLineBreaks(entry.name))+"="+url.QueryEscape(r.formDataSubmissionValue(entry)))
			}
			contentType = "application/x-www-form-urlencoded"
			body = []byte(strings.Join(pairs, "&"))
		}
		if destination.iframeFormRequests == nil {
			destination.iframeFormRequests = make(map[*dom.Node]iframeFormRequest)
		}
		delete(destination.plannedIFrameGETURLs, frame)
		if destination.iframeLocations == nil {
			destination.iframeLocations = make(map[*dom.Node]string)
		}
		destination.iframeFormRequests[frame] = iframeFormRequest{url: parsed.String(), contentType: contentType, body: body}
		destination.iframeLocations[frame] = parsed.String()
		pending := destination.pendingIFrames[:0]
		for _, queued := range destination.pendingIFrames {
			if queued != frame {
				pending = append(pending, queued)
			}
		}
		destination.pendingIFrames = pending
		destination.pendingIFrames = append(destination.pendingIFrames, frame)
		destination.QueueTask(func() {
			if destination.iframeNavigationIDs[frame] == navigationID {
				destination.flushIFrameLoads()
				if destination.iframeNavigationIDs[frame] == navigationID {
					delete(destination.formNavigationFrames, form)
				}
			}
		})
		return
	} else {
		return
	}
}

func (r *Runtime) nextIFrameNavigationID(frame *dom.Node) uint64 {
	if r.iframeNavigationIDs == nil {
		r.iframeNavigationIDs = make(map[*dom.Node]uint64)
	}
	r.iframeNavigationIDs[frame]++
	return r.iframeNavigationIDs[frame]
}

func (r *Runtime) formDataSubmissionValue(entry formDataEntry) string {
	if entry.file != nil {
		if file := r.fileValues[entry.file]; file != nil {
			return normalizeFormDataLineBreaks(file.name)
		}
	}
	return normalizeFormDataLineBreaks(entry.value)
}
