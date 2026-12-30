package browser

import (
	"strconv"

	"github.com/vyquocvu/goosie/internal/ax"
	"github.com/vyquocvu/goosie/internal/frame"
)

type AXTabSnapshot struct {
	ID        uint64
	Title     string
	URL       string
	Pinned    bool
	Rect      frame.Rect
	CloseRect frame.Rect
}

type AXToolbarSnapshot struct {
	Value           string
	AddressFocused  bool
	FindActive      bool
	Loading         bool
	CanBack         bool
	CanForward      bool
	ActiveDownloads int
	BackRect        frame.Rect
	ForwardRect     frame.Rect
	ReloadRect      frame.Rect
	AddressRect     frame.Rect
	DownloadsRect   frame.Rect
	MenuRect        frame.Rect
	ZoomValue       string
	ZoomRect        frame.Rect
	ZoomShown       bool
}

type AXChromeSnapshot struct {
	Width          int32
	TabBarHeight   int32
	ToolbarHeight  int32
	ChevronReserve int32
	ChevronsShown  bool
	ActiveTabID    uint64
	Tabs           []AXTabSnapshot
	NewTabRect     frame.Rect
	LeftChevron    frame.Rect
	RightChevron   frame.Rect
	HasChevrons    bool
	Toolbar        AXToolbarSnapshot
}

func BuildChromeAX(snap AXChromeSnapshot) []ax.Node {
	width := snap.Width
	count := int32(len(snap.Tabs))
	visibleRight := width
	if snap.ChevronsShown {
		visibleRight -= snap.ChevronReserve
	}
	clip := func(r frame.Rect, right int32) (frame.Rect, bool) {
		if r.X0 < 0 {
			r.X0 = 0
		}
		if r.X1 > right {
			r.X1 = right
		}
		return r, r.X0 < r.X1 && r.Y0 < r.Y1
	}
	toNode := func(role ax.Role, id, label, value string, r frame.Rect) ax.Node {
		return ax.Node{Role: role, ID: id, Label: label, Value: value,
			X0: float32(r.X0), Y0: float32(r.Y0), X1: float32(r.X1), Y1: float32(r.Y1)}
	}
	tabNodes := make([]ax.Node, 0, len(snap.Tabs)+3)
	for _, tab := range snap.Tabs {
		r, ok := clip(tab.Rect, visibleRight)
		if !ok {
			continue
		}
		label := tab.Title
		if label == "" || label == "New Tab" {
			label = tab.URL
		}
		if label == "" {
			label = "New Tab"
		}
		id := strconv.FormatUint(tab.ID, 10)
		node := toNode(ax.RoleTab, "goosie.tab."+id, label, "", r)
		node.Selected = tab.ID == snap.ActiveTabID
		if !tab.Pinned {
			closeRect, shown := clip(tab.CloseRect, visibleRight)
			if shown {
				closeNode := toNode(ax.RoleButton, "goosie.tab."+id+".close", "Close tab "+label, "", closeRect)
				node.Children = append(node.Children, closeNode)
			}
		}
		tabNodes = append(tabNodes, node)
	}
	_ = count
	if newTabRect, shown := clip(snap.NewTabRect, visibleRight); shown {
		tabNodes = append(tabNodes, toNode(ax.RoleButton, "goosie.new-tab", "New tab", "", newTabRect))
	}
	if snap.HasChevrons {
		if r, visible := clip(snap.LeftChevron, width); visible {
			tabNodes = append(tabNodes, toNode(ax.RoleButton, "goosie.tabs.scroll-left", "Scroll tabs left", "", r))
		}
		if r, visible := clip(snap.RightChevron, width); visible {
			tabNodes = append(tabNodes, toNode(ax.RoleButton, "goosie.tabs.scroll-right", "Scroll tabs right", "", r))
		}
	}
	tabGroup := ax.Node{Role: ax.RoleTabGroup, ID: "goosie.tabs", Label: "Tabs",
		X0: 0, Y0: 0, X1: float32(width), Y1: float32(snap.TabBarHeight), Children: tabNodes}
	roots := []ax.Node{tabGroup}

	tb := snap.Toolbar
	toolY := snap.TabBarHeight
	toolChildren := make([]ax.Node, 0, 6)
	appendTool := func(role ax.Role, id, label, value string, r frame.Rect, disabled, addressBar bool) {
		r, visible := clip(TranslateAxRect(r, toolY), width)
		if !visible {
			return
		}
		node := toNode(role, id, label, value, r)
		node.Disabled = disabled
		node.AddressBar = addressBar
		toolChildren = append(toolChildren, node)
	}
	appendTool(ax.RoleButton, "goosie.back", "Back", "", tb.BackRect, !tb.CanBack, false)
	appendTool(ax.RoleButton, "goosie.forward", "Forward", "", tb.ForwardRect, !tb.CanForward, false)
	reloadLabel := "Reload"
	if tb.Loading {
		reloadLabel = "Stop loading"
	}
	appendTool(ax.RoleButton, "goosie.reload", reloadLabel, "", tb.ReloadRect, false, false)
	if addressRect, visible := clip(TranslateAxRect(tb.AddressRect, toolY), width); visible {
		label := "Address and search"
		if tb.FindActive {
			label = "Find in page"
		}
		address := toNode(ax.RoleTextField, "goosie.address", label, tb.Value, addressRect)
		address.AddressBar = true
		address.Focused = tb.AddressFocused
		toolChildren = append(toolChildren, address)
	}
	if tb.ZoomShown {
		appendTool(ax.RoleMeter, "goosie.zoom", "Zoom level", tb.ZoomValue, tb.ZoomRect, false, false)
	}
	downloadValue := ""
	if tb.ActiveDownloads > 0 {
		downloadValue = strconv.Itoa(tb.ActiveDownloads) + " active"
	}
	appendTool(ax.RoleButton, "goosie.downloads", "Downloads", downloadValue, tb.DownloadsRect, false, false)
	appendTool(ax.RoleButton, "goosie.menu", "Menu", "", tb.MenuRect, false, false)
	roots = append(roots, ax.Node{Role: ax.RoleGroup, ID: "goosie.toolbar", Label: "Browser toolbar",
		X0: 0, Y0: float32(toolY), X1: float32(width), Y1: float32(toolY + snap.ToolbarHeight), Children: toolChildren})
	return roots
}

type ChromeAXTail struct {
	LeftChevron   frame.Rect
	RightChevron  frame.Rect
	HasChevrons   bool
	ChevronsShown bool
	NewTabRect    frame.Rect
}

type ChromeAXExecDeps struct {
	Fullscreen     bool
	IsStandalone   func() bool
	HasToolbar     bool
	HasTabMgr      bool
	Width          func() int32
	Tabs           func() []AXTabSnapshot
	ActiveTabID    func() (uint64, bool)
	Toolbar        func() AXToolbarSnapshot
	Tail           func() ChromeAXTail
	TabBarHeight   int32
	ToolbarHeight  int32
	ChevronReserve int32
}

func ExecuteBuildChromeAX(deps ChromeAXExecDeps) []ax.Node {
	if deps.Fullscreen || deps.IsStandalone() || !deps.HasToolbar || !deps.HasTabMgr {
		return nil
	}
	width := deps.Width()
	if width <= 0 {
		return nil
	}
	snapTabs := deps.Tabs()
	var activeID uint64
	if id, ok := deps.ActiveTabID(); ok {
		activeID = id
	}
	toolbarSnap := deps.Toolbar()
	tail := deps.Tail()
	return BuildChromeAX(AXChromeSnapshot{
		Width:          width,
		TabBarHeight:   deps.TabBarHeight,
		ToolbarHeight:  deps.ToolbarHeight,
		ChevronReserve: deps.ChevronReserve,
		ChevronsShown:  tail.ChevronsShown,
		ActiveTabID:    activeID,
		Tabs:           snapTabs,
		NewTabRect:     tail.NewTabRect,
		LeftChevron:    tail.LeftChevron,
		RightChevron:   tail.RightChevron,
		HasChevrons:    tail.HasChevrons,
		Toolbar:        toolbarSnap,
	})
}
