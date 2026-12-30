package browser

type AXSetValueDeps struct {
	IsAddressTarget   bool
	ChromeHidden      bool
	HasToolbar        bool
	Text              string
	ContentY          int32
	HasContentHandler bool
	SetAddress        func(text string)
	SetContent        func(contentY int32, text string)
}

func ExecuteAXSetValue(deps AXSetValueDeps) bool {
	if deps.IsAddressTarget {
		if !deps.ChromeHidden && deps.HasToolbar {
			deps.SetAddress(deps.Text)
		}
		return true
	}
	if deps.ContentY >= 0 && deps.HasContentHandler {
		deps.SetContent(deps.ContentY, deps.Text)
	}
	return true
}
