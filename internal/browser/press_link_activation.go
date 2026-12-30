package browser

type PressLinkActivationDeps struct {
	HasInfoPath   bool
	HasPlainPath  bool
	InfoHref      func() (info any, href string)
	PlainHref     func() string
	ActiveChanged bool
	StyleIfActive func()
	ClickInfo     func(info any)
	ClickPlain    func(href string)
}

func ExecutePressLinkActivation(deps PressLinkActivationDeps) bool {
	if deps.HasInfoPath {
		info, href := deps.InfoHref()
		if href != "" {
			if deps.ActiveChanged {
				deps.StyleIfActive()
			}
			deps.ClickInfo(info)
			return true
		}
		return false
	}
	if deps.HasPlainPath {
		if href := deps.PlainHref(); href != "" {
			if deps.ActiveChanged {
				deps.StyleIfActive()
			}
			deps.ClickPlain(href)
			return true
		}
	}
	return false
}
