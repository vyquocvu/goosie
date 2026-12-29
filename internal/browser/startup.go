package browser

import (
	"github.com/vyquocvu/goosie/internal/session"
)

func ShouldRestoreSession(private bool, startupMode, newTabMode string) bool {
	return !private && startupMode != newTabMode
}

func SessionWindowStates(st session.State) []session.WindowState {
	if len(st.Windows) > 0 {
		return st.Windows
	}
	if len(st.Tabs) == 0 {
		return nil
	}
	return []session.WindowState{{Tabs: st.Tabs, Active: st.Active}}
}
