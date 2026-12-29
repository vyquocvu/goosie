package engine

import "github.com/vyquocvu/goosie/internal/dom"

type formInteractionState struct {
	submittedForm     *FormSubmission
	pendingFilePicker *dom.Node
	validationAnchor  *dom.Node
	validationMessage string
	selectPopup       *dom.Node
}
