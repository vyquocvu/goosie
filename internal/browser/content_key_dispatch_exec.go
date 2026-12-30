package browser

type ContentKeySequenceDeps struct {
	HasTabSession func() bool
	Activate      func() bool
	PreEdit       func() bool
	CmdShortcuts  func() (handled, consumed bool)
	Edit          func() bool
}

func ExecuteContentKeySequence(deps ContentKeySequenceDeps) bool {
	if deps.HasTabSession == nil || !deps.HasTabSession() {
		return false
	}
	if deps.Activate != nil && deps.Activate() {
		return true
	}
	if deps.PreEdit != nil && deps.PreEdit() {
		return true
	}
	if deps.CmdShortcuts != nil {
		if handled, consumed := deps.CmdShortcuts(); consumed {
			return handled
		}
	}
	if deps.Edit == nil {
		return false
	}
	return deps.Edit()
}
