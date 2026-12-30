package browser

import "github.com/vyquocvu/goosie/internal/session"

type SessionTabSnapshot struct {
	ID                  uint64
	Incognito           bool
	URL                 string
	Title               string
	History             []string
	HistoryStates       [][]byte
	HistorySameDocument []bool
	HistoryIndex        int
	ScrollX             int
	ScrollY             int
}

func BuildSessionState(tabs []SessionTabSnapshot, activeID uint64, hasActive bool) session.State {
	var st session.State
	savedActiveIdx := 0
	for _, tab := range tabs {
		if tab.Incognito {
			continue
		}
		if hasActive && tab.ID == activeID {
			savedActiveIdx = len(st.Tabs)
		}
		st.Tabs = append(st.Tabs, session.TabState{
			URL:                 tab.URL,
			Title:               tab.Title,
			History:             tab.History,
			HistoryStates:       tab.HistoryStates,
			HistorySameDocument: tab.HistorySameDocument,
			HistoryIndex:        tab.HistoryIndex,
			ScrollX:             tab.ScrollX,
			ScrollY:             tab.ScrollY,
		})
	}
	st.Active = savedActiveIdx
	return st
}

func ApplyActiveScrollOverride(st session.State, tabs []SessionTabSnapshot, activeID uint64, offsetX, offsetY int32) session.State {
	savedIndex := 0
	for _, tab := range tabs {
		if tab.Incognito {
			continue
		}
		if tab.ID == activeID {
			if savedIndex < len(st.Tabs) {
				st.Tabs[savedIndex].ScrollX = int(offsetX)
				st.Tabs[savedIndex].ScrollY = int(offsetY)
				st.Active = savedIndex
			}
			break
		}
		savedIndex++
	}
	return st
}
