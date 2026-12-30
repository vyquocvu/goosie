package browser

type ContentButtonKind uint8

const (
	ContentButtonOther ContentButtonKind = iota
	ContentButtonRightPress
	ContentButtonRightRelease
	ContentButtonMiddlePress
	ContentButtonMiddleRelease
)

type ContentButtonDeps struct {
	Activate      func() bool
	RightPress    func() bool
	MiddlePress   func()
	RightRelease  func()
	MiddleRelease func()
	ShowMenu      func()
	StyleIfActive func()
}

func ExecuteContentButton(kind ContentButtonKind, deps ContentButtonDeps) bool {
	switch kind {
	case ContentButtonRightPress:
		changed := deps.Activate != nil && deps.Activate()
		prevented := deps.RightPress != nil && deps.RightPress()
		if !prevented && deps.ShowMenu != nil {
			deps.ShowMenu()
		}
		if changed {
			deps.StyleIfActive()
		}
		return true
	case ContentButtonRightRelease:
		if deps.RightRelease != nil {
			deps.RightRelease()
		}
		return true
	case ContentButtonMiddlePress:
		changed := deps.Activate != nil && deps.Activate()
		if deps.MiddlePress != nil {
			deps.MiddlePress()
		}
		if changed {
			deps.StyleIfActive()
		}
		return true
	case ContentButtonMiddleRelease:
		if deps.MiddleRelease != nil {
			deps.MiddleRelease()
		}
		return true
	}
	return false
}

type ContentPressDeps struct {
	MediaControl   func() bool
	LinkActivation func() bool
	FocusClick     func() bool
	StyleIfActive  func()
}

func ExecuteContentPress(deps ContentPressDeps) bool {
	if deps.MediaControl != nil && deps.MediaControl() {
		deps.StyleIfActive()
		return true
	}
	if deps.LinkActivation != nil && deps.LinkActivation() {
		return true
	}
	if deps.FocusClick != nil && deps.FocusClick() {
		return true
	}
	deps.StyleIfActive()
	return false
}

func ExecuteContentDrag(canDrag, isLeftButton bool, drag func() bool) bool {
	if !canDrag || !isLeftButton {
		return false
	}
	return drag()
}

func ComputeContentActive(isPress, isMotionLeft, hasCallback bool, activate func() bool, style func()) bool {
	if !hasCallback {
		return false
	}
	switch {
	case isPress:
		return activate()
	case isMotionLeft:
		changed := activate()
		if changed {
			style()
		}
		return changed
	}
	return false
}

func ClassifyContentButton(isPress, isRelease, isRight, isMiddle bool) ContentButtonKind {
	switch {
	case isPress && isRight:
		return ContentButtonRightPress
	case isRelease && isRight:
		return ContentButtonRightRelease
	case isPress && isMiddle:
		return ContentButtonMiddlePress
	case isRelease && isMiddle:
		return ContentButtonMiddleRelease
	}
	return ContentButtonOther
}
