package browser

import "github.com/vyquocvu/goosie/internal/js"

func ExecuteScriptPopupOpener(hasSession, noOpener bool, fields func() (handle js.WindowHandle, name, origin string)) (apply bool, handle js.WindowHandle, name, origin string) {
	if !hasSession || noOpener {
		return false, "", "", ""
	}
	h, n, o := fields()
	return true, h, n, o
}

func ExecuteRegisterAlias(existingHandle func() js.WindowHandle, register func(), alias func(oldHandle js.WindowHandle)) {
	old := existingHandle()
	register()
	alias(old)
}
