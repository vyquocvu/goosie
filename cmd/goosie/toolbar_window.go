package main

import (
	"sync"
	"time"

	"github.com/vyquocvu/goosie/internal/ax"
	"github.com/vyquocvu/goosie/internal/bookmarks"
	"github.com/vyquocvu/goosie/internal/browser"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/platform"
	"github.com/vyquocvu/goosie/internal/raster"
	"github.com/vyquocvu/goosie/internal/surface"
	"github.com/vyquocvu/goosie/internal/tabs"
	"github.com/vyquocvu/goosie/internal/toolbar"
)

const (
	totalChromeHeight  = tabs.TabBarHeight + toolbar.ToolbarHeight
	bookmarksBarHeight = 28
)

type chromeWindow struct {
	surface.Window
	toolbar           *toolbar.State
	tabMgr            *tabs.TabManager
	scale             int32
	events            chan surface.Event
	onSwitch          func(uint64)
	onNewTab          func()
	onNewIncognitoTab func()
	onNewWindow       func()
	onCloseTab        func(uint64)
	onReopenTab       func()
	onResize          func(contentW, contentH int)
	onZoom            func(delta float64)
	onLinkClick       func(href string)
	onLinkClickInfo   func(linkActivation)
	onBookmark        func()
	onInspect         func()
	onViewSource      func()
	onDuplicateTab    func()
	onReaderMode      func()
	onReload          func()
	onHistory         func()
	onDownloads       func()
	onBookmarks       func()
	onSettings        func()
	onFocusClick      func(contentX, contentY int32) bool
	onContentKey      func(ev surface.Event) bool
	onDragSelect      func(action surface.PointerAction, contentX, contentY int32) bool
	onContentDrag     func(action surface.PointerAction, contentX, contentY int32) bool
	onCancelDrag      func() bool
	onIME             func(ev surface.Event) bool
	onCopy            func() bool
	hitTestLink       func(contentX, contentY int32) string
	hitTestLinkInfo   func(contentX, contentY int32) linkActivation
	onHoverCursor     func(contentX, contentY int32) surface.Cursor
	onContentHover    func(contentX, contentY int32)
	onContentScroll   func(ev surface.Event) bool
	onContentActive   func(contentX, contentY int32, pressed bool) bool
	onActiveStyle     func()
	chromeBitmap      *frame.Bitmap
	outBitmap         *frame.Bitmap
	lastChromeH       int32
	fonts             *raster.Fonts
	hover             surface.Cursor

	bookmarks        *bookmarks.Store
	showBookmarksBar bool
	hoverBookmark    int

	contextMenu             *ContextMenu
	mainMenu                *ContextMenu
	onContextMenu           func(contentX, contentY, winX, winY int32)
	onRightPress            func(contentX, contentY int32) bool
	onRightRelease          func(contentX, contentY int32) bool
	onMiddlePress           func(contentX, contentY int32) bool
	onMiddleRelease         func(contentX, contentY int32) bool
	onContextMenuAction     func(action, data string)
	onTabMenuAction         func(action, data string)
	onPrintPDF              func()
	onAccessibilitySetValue func(contentX, contentY int32, value string) bool
	onAccessibilityChanged  func()

	fullscreen          bool
	extentMu            sync.Mutex
	lastWinW            int32
	lastWinH            int32
	onFullscreenChanged func(fullscreen bool)
	onDeviceEmulation   func()

	pressTab uint64
	pressX   int32
	pressing bool

	tickMu       sync.Mutex
	tickInterval time.Duration
	onTick       func()

	onMediaControl func(contentX, contentY int32) bool

	filePicker platform.FilePicker
}

func (cw *chromeWindow) setTick(interval time.Duration, fn func()) {
	cw.tickMu.Lock()
	cw.tickInterval = interval
	cw.onTick = fn
	cw.tickMu.Unlock()
}

func (cw *chromeWindow) tickConfig() (time.Duration, func()) {
	cw.tickMu.Lock()
	defer cw.tickMu.Unlock()
	return cw.tickInterval, cw.onTick
}

func newChromeWindow(w surface.Window, tb *toolbar.State, mgr *tabs.TabManager,
	onSwitch func(uint64), onNewTab func(), onCloseTab func(uint64), onReopenTab func(),
	onResize func(contentW, contentH int), onZoom func(delta float64),
	onLinkClick func(href string), onBookmark func(),
	onFocusClick func(contentX, contentY int32) bool,
	onContentKey func(ev surface.Event) bool,
	onDragSelect func(action surface.PointerAction, contentX, contentY int32) bool,
	onIME func(ev surface.Event) bool,
	onCopy func() bool,
	hitTestLink func(contentX, contentY int32) string,
	onHoverCursor func(contentX, contentY int32) surface.Cursor,
	fonts *raster.Fonts, scale int32) *chromeWindow {
	if scale < 1 {
		scale = 1
	}
	cw := &chromeWindow{
		Window:        w,
		toolbar:       tb,
		tabMgr:        mgr,
		scale:         scale,
		events:        make(chan surface.Event, 64),
		onSwitch:      onSwitch,
		onNewTab:      onNewTab,
		onCloseTab:    onCloseTab,
		onReopenTab:   onReopenTab,
		onResize:      onResize,
		onZoom:        onZoom,
		onLinkClick:   onLinkClick,
		onBookmark:    onBookmark,
		onFocusClick:  onFocusClick,
		onContentKey:  onContentKey,
		onDragSelect:  onDragSelect,
		onIME:         onIME,
		onCopy:        onCopy,
		hitTestLink:   hitTestLink,
		onHoverCursor: onHoverCursor,
		fonts:         fonts,
		hoverBookmark: -1,
		contextMenu:   NewContextMenu(),
		mainMenu:      NewContextMenu(),
	}
	if tb != nil {
		tb.OnMenu = cw.openMainMenu
	}
	go cw.pump()
	return cw
}

func (cw *chromeWindow) sc() int32 {
	if cw.scale < 1 {
		return 1
	}
	return cw.scale
}

func (cw *chromeWindow) openMainMenu() {
	sc := cw.sc()
	w := cw.toolbar.BoundsWidth() / sc
	r := toolbar.ButtonRect(toolbar.ButtonMenu, w)
	items := browser.MainMenuItems()
	x := r.X0 * sc
	y := (int32(tabs.TabBarHeight) + r.Y1) * sc
	maxW, maxH := cw.windowExtent()
	cw.mainMenu.Show(x, y, maxW, maxH, items, sc)
}

func (cw *chromeWindow) ChooseFiles(accept string, multiple bool) ([]string, bool, error) {
	if cw.filePicker != nil {
		return cw.filePicker.ChooseFiles(accept, multiple)
	}
	if picker, ok := cw.Window.(platform.FilePicker); ok {
		return picker.ChooseFiles(accept, multiple)
	}
	return nil, false, nil
}

func (cw *chromeWindow) SetAccessibility(nodes []ax.Node) {
	aw, ok := cw.Window.(surface.AccessibilityWindow)
	if !ok {
		return
	}
	if offset := cw.chromeHeight() / cw.sc(); offset > 0 {
		nodes = browser.ShiftAccessibilityY(nodes, float32(offset))
	}
	combined := cw.accessibilityChrome()
	combined = append(combined, nodes...)
	aw.SetAccessibility(combined)
}

func (cw *chromeWindow) accessibilityChrome() []ax.Node {
	var width, count, scroll int32
	return browser.ExecuteBuildChromeAX(browser.ChromeAXExecDeps{
		Fullscreen:     cw.fullscreen,
		IsStandalone:   cw.isStandalone,
		HasToolbar:     cw.toolbar != nil,
		HasTabMgr:      cw.tabMgr != nil,
		TabBarHeight:   int32(tabs.TabBarHeight),
		ToolbarHeight:  int32(toolbar.ToolbarHeight),
		ChevronReserve: tabs.ChevronReserve,
		Width: func() int32 {
			width = cw.toolbar.BoundsWidth() / cw.sc()
			return width
		},
		Tabs: func() []browser.AXTabSnapshot {
			tabList := cw.tabMgr.Tabs()
			count = int32(len(tabList))
			scroll = cw.tabMgr.TabScroll()
			snapTabs := make([]browser.AXTabSnapshot, len(tabList))
			for i, tab := range tabList {
				snapTabs[i] = browser.AXTabSnapshot{
					ID:        tab.ID(),
					Title:     tab.Title(),
					URL:       tab.URL(),
					Pinned:    tab.Pinned(),
					Rect:      tabs.TabRect(i, scroll, count, width),
					CloseRect: tabs.CloseButtonRect(tabs.TabRect(i, scroll, count, width)),
				}
			}
			return snapTabs
		},
		ActiveTabID: func() (uint64, bool) {
			if active := cw.tabMgr.Active(); active != nil {
				return active.ID(), true
			}
			return 0, false
		},
		Toolbar: func() browser.AXToolbarSnapshot {
			value, addressFocused, findActive, loading, canBack, canForward, activeDownloads := cw.toolbar.AccessibilitySnapshot()
			zoomValue, zoomRect, zoomShown := cw.toolbar.ZoomBadge(width)
			return browser.AXToolbarSnapshot{
				Value: value, AddressFocused: addressFocused, FindActive: findActive,
				Loading: loading, CanBack: canBack, CanForward: canForward, ActiveDownloads: activeDownloads,
				BackRect: toolbar.ButtonRect(toolbar.ButtonBack, width), ForwardRect: toolbar.ButtonRect(toolbar.ButtonForward, width),
				ReloadRect: toolbar.ButtonRect(toolbar.ButtonReload, width), AddressRect: toolbar.AddressBarRect(width),
				DownloadsRect: toolbar.ButtonRect(toolbar.ButtonDownloads, width), MenuRect: toolbar.ButtonRect(toolbar.ButtonMenu, width),
				ZoomValue: zoomValue, ZoomRect: zoomRect, ZoomShown: zoomShown,
			}
		},
		Tail: func() browser.ChromeAXTail {
			leftChevron, rightChevron, hasChevrons := tabs.ChevronRects(count, width)
			return browser.ChromeAXTail{
				LeftChevron:   leftChevron,
				RightChevron:  rightChevron,
				HasChevrons:   hasChevrons,
				ChevronsShown: tabs.ChevronsShown(count, width),
				NewTabRect:    tabs.NewTabButtonRect(count, scroll, width),
			}
		},
	})
}

func (cw *chromeWindow) isStandalone() bool {
	if cw.tabMgr != nil {
		active := cw.tabMgr.Active()
		if active != nil && active.IsStandaloneApp() {
			return true
		}
	}
	return false
}

func (cw *chromeWindow) chromeHeight() int32 {
	return browser.ChromeHeight(cw.fullscreen, cw.isStandalone(), cw.showBookmarksBar, cw.sc(), int32(totalChromeHeight), bookmarksBarHeight)
}

func (cw *chromeWindow) Present(buf *frame.Bitmap, damage []frame.Rect) error {
	chromeH := cw.chromeHeight()
	contentFull := browser.DamageCovers(buf.Bounds(), damage)
	if cw.fullscreen || cw.isStandalone() {
		return browser.ExecuteFullscreenPresent(browser.FullscreenPresentDeps{
			EnsureSize: func() {
				cw.extentMu.Lock()
				cw.outBitmap = browser.EnsureBitmapSize(cw.outBitmap, buf.W, buf.H)
				cw.extentMu.Unlock()
			},
			SetPresentedSize: func() { cw.setPresentedSize(int32(buf.W), int32(buf.H)) },
			CopyPixels:       func() { browser.CopyBitmapPixels(cw.outBitmap, buf) },
			DrawContextMenu: func() frame.Rect {
				if cw.contextMenu != nil && cw.contextMenu.IsVisible() {
					cw.contextMenu.Draw(cw.outBitmap, menuTextDrawer{cw.fonts}, cw.sc())
					return cw.contextMenu.Rect()
				}
				return frame.Rect{}
			},
			DrawMainMenu: func() frame.Rect {
				if cw.mainMenu != nil && cw.mainMenu.IsVisible() {
					cw.mainMenu.Draw(cw.outBitmap, menuTextDrawer{cw.fonts}, cw.sc())
					return cw.mainMenu.Rect()
				}
				return frame.Rect{}
			},
			Bounds:      func() frame.Rect { return cw.outBitmap.Bounds() },
			Damage:      damage,
			ContentFull: contentFull,
			Present:     func(merged []frame.Rect) error { return cw.Window.Present(cw.outBitmap, merged) },
		})
	}

	outH := int32(buf.H) + chromeH
	outResized := !browser.BitmapSizeIs(cw.outBitmap, buf.W, int(outH))
	return browser.ExecutePresentMainPath(browser.PresentMainPathDeps{
		OutResized:  outResized,
		ContentFull: contentFull,
		SetupChrome: func() {
			browser.ExecutePresentChromeSetup(browser.PresentChromeSetupDeps{
				EnsureChromeBitmap: func() {
					cw.extentMu.Lock()
					cw.chromeBitmap = browser.EnsureBitmapSize(cw.chromeBitmap, buf.W, int(chromeH))
					cw.extentMu.Unlock()
				},
				ComposeChrome: func() {
					n := int32(cw.tabMgr.Count())
					stripW := int32(cw.chromeBitmap.W) / cw.sc()
					browser.ExecuteChromeComposition(browser.ChromeCompositionDeps{
						FillWhiteBitmap: func() *frame.Bitmap { return cw.chromeBitmap },
						ChromeH:         chromeH,
						DrawTabBar: func(stripOff int32) {
							tabs.DrawTabBar(cw.chromeBitmap, cw.tabMgr, stripOff, cw.fonts, cw.sc())
						},
						StripOff:         browser.ClampStripOffset(cw.tabMgr.TabScroll(), tabs.StripMaxOffset(n, stripW)),
						DrawToolbar:      func() { cw.toolbar.Draw(cw.chromeBitmap, int32(tabs.TabBarHeight)*cw.sc()) },
						ShowBookmarksBar: cw.showBookmarksBar && cw.bookmarks != nil,
						DrawBookmarks:    func() { cw.drawBookmarksBar(cw.chromeBitmap) },
					})
				},
				EnsureOutBitmap: func() {
					if outResized {
						cw.extentMu.Lock()
						cw.outBitmap = browser.EnsureBitmapSize(cw.outBitmap, buf.W, int(outH))
						cw.extentMu.Unlock()
					}
				},
				SetPresentedSize: func() { cw.setPresentedSize(int32(buf.W), outH) },
			})
		},
		ChromeHeightChanged: func() bool { return cw.lastChromeH != chromeH },
		ChromeEqual: func() bool {
			return browser.BitmapRegionEqual(cw.chromeBitmap, cw.outBitmap, chromeH)
		},
		CopyChromeRows: func() {
			browser.CopyChromeRows(cw.outBitmap, cw.chromeBitmap, chromeH)
		},
		CopyFullContent: func() {
			browser.CopyBitmapRegion(cw.outBitmap, buf, buf.Bounds(), chromeH)
		},
		CopyDamage: func() {
			browser.CopyDamageRegions(cw.outBitmap, buf, damage, chromeH)
		},
		MergeAndPresent: func(chromeChanged, fullCopy bool) error {
			out := cw.outBitmap
			merged := browser.MergePresentDamage(out.Bounds(), damage, chromeH, outResized, cw.lastChromeH != chromeH, contentFull, chromeChanged, fullCopy)
			return browser.ExecutePresentTail(merged, browser.PresentTailDeps{
				DrawSuggestions: func() frame.Rect {
					if cw.toolbar != nil && cw.toolbar.HasSuggestions() {
						cw.toolbar.DrawSuggestions(out, chromeH)
						return cw.toolbar.SuggestionsRect(chromeH)
					}
					return frame.Rect{}
				},
				DrawContextMenu: func() frame.Rect {
					if cw.contextMenu != nil && cw.contextMenu.IsVisible() {
						cw.contextMenu.Draw(out, menuTextDrawer{cw.fonts}, cw.sc())
						return cw.contextMenu.Rect()
					}
					return frame.Rect{}
				},
				DrawMainMenu: func() frame.Rect {
					if cw.mainMenu != nil && cw.mainMenu.IsVisible() {
						cw.mainMenu.Draw(out, menuTextDrawer{cw.fonts}, cw.sc())
						return cw.mainMenu.Rect()
					}
					return frame.Rect{}
				},
				SetLastChromeH: func() { cw.lastChromeH = chromeH },
				Present:        func(merged []frame.Rect) error { return cw.Window.Present(out, merged) },
			})
		},
	})
}

func (cw *chromeWindow) Events() <-chan surface.Event {
	return cw.events
}

func (cw *chromeWindow) Name() string {
	if n, ok := cw.Window.(interface{ Name() string }); ok {
		return n.Name()
	}
	return ""
}

func (cw *chromeWindow) Run() {
	if r, ok := cw.Window.(platform.Runner); ok {
		r.Run()
	}
}

func (cw *chromeWindow) pump() {
	browser.PumpChromeEvents(cw.Window.Events(), cw.tickConfig, cw.intercept, cw.events)
}

func (cw *chromeWindow) intercept(ev surface.Event) bool {
	switch ev.Kind {
	case surface.EvAXSetValue:
		return browser.ExecuteAXSetValue(browser.AXSetValueDeps{
			IsAddressTarget:   ev.AXTarget == surface.AXTargetAddressBar,
			ChromeHidden:      cw.fullscreen || cw.isStandalone(),
			HasToolbar:        cw.toolbar != nil,
			Text:              ev.Text,
			ContentY:          ev.Pos.Y - cw.chromeHeight(),
			HasContentHandler: cw.onAccessibilitySetValue != nil,
			SetAddress: func(text string) {
				cw.toolbar.SetAccessibilityValue(text)
				cw.SetIME(false)
				if cw.onAccessibilityChanged != nil {
					cw.onAccessibilityChanged()
				}
			},
			SetContent: func(contentY int32, text string) {
				cw.onAccessibilitySetValue(ev.Pos.X, contentY, text)
			},
		})
	case surface.EvPointer:
		browser.ExecuteReleaseActivation(ev.Action == surface.PointerRelease && ev.Button != surface.ButtonNone, func() bool {
			return cw.onContentActive != nil && cw.onContentActive(0, 0, false)
		}, func() {
			if cw.onActiveStyle != nil {
				cw.onActiveStyle()
			}
		})
		if browser.ExecuteMenuPointer(cw.contextMenu, browser.MenuPointerDeps{
			IsMotion: ev.Action == surface.PointerMotion, IsPress: ev.Action == surface.PointerPress, ButtonLeft: ev.Button == surface.ButtonLeft, Pos: ev.Pos, Scale: cw.sc(),
			Choose: func(it ContextMenuItem) {
				browser.RouteContextMenuChosen(it, func(action, data string) {
					if cw.onTabMenuAction != nil {
						cw.onTabMenuAction(action, data)
					}
				}, func(action, data string) {
					if cw.onContextMenuAction != nil {
						cw.onContextMenuAction(action, data)
					}
				})
			},
		}) {
			return true
		}
		if browser.ExecuteMenuPointer(cw.mainMenu, browser.MenuPointerDeps{
			IsMotion: ev.Action == surface.PointerMotion, IsPress: ev.Action == surface.PointerPress, ButtonLeft: ev.Button == surface.ButtonLeft, Pos: ev.Pos, Scale: cw.sc(),
			Choose: func(it ContextMenuItem) {
				if cw.onContextMenuAction != nil {
					cw.onContextMenuAction(it.Action, it.Data)
				}
			},
		}) {
			return true
		}

		if ev.Pos.Y >= cw.chromeHeight() {
			contentX := ev.Pos.X
			contentY := ev.Pos.Y - cw.chromeHeight()
			kind := browser.ClassifyContentButton(ev.Action == surface.PointerPress, ev.Action == surface.PointerRelease, ev.Button == surface.ButtonRight, ev.Button == surface.ButtonMiddle)
			if browser.ExecuteContentButton(kind, browser.ContentButtonDeps{
				Activate: func() bool {
					if cw.onContentActive != nil {
						return cw.onContentActive(contentX, contentY, true)
					}
					return false
				},
				RightPress: func() bool {
					if cw.onRightPress != nil {
						return cw.onRightPress(contentX, contentY)
					}
					return false
				},
				MiddlePress: func() {
					if cw.onMiddlePress != nil {
						cw.onMiddlePress(contentX, contentY)
					}
				},
				RightRelease: func() {
					if cw.onRightRelease != nil {
						cw.onRightRelease(contentX, contentY)
					}
				},
				MiddleRelease: func() {
					if cw.onMiddleRelease != nil {
						cw.onMiddleRelease(contentX, contentY)
					}
				},
				ShowMenu: func() {
					if cw.onContextMenu != nil {
						cw.onContextMenu(contentX, contentY, ev.Pos.X, ev.Pos.Y)
					}
				},
				StyleIfActive: func() {
					if cw.onActiveStyle != nil {
						cw.onActiveStyle()
					}
				},
			}) {
				return true
			}
		}

		tabH := int32(tabs.TabBarHeight) * cw.sc()
		toolH := int32(toolbar.ToolbarHeight) * cw.sc()
		browser.ExecuteHoverMotion(ev.Action == surface.PointerMotion && ev.Button == surface.ButtonNone, func() {
			cw.updateHoverCursor(ev.Pos, cw.chromeHeight())
		}, func() {
			if cw.onContentHover != nil {
				cw.onContentHover(ev.Pos.X, ev.Pos.Y-cw.chromeHeight())
			}
		})
		if !cw.fullscreen && !cw.isStandalone() {
			isRelease := ev.Action == surface.PointerRelease
			dragging := browser.ResolveTabDragging(isRelease, func() bool {
				_, _, dragging := cw.tabMgr.Dragging()
				return dragging
			})
			if browser.ExecuteTabDragRelease(isRelease, dragging, ev.Button == surface.ButtonRight, func() {
				cw.tabMgr.EndDrag()
			}, func() {
				cw.handleTabBarRelease(ev.Pos)
			}) {
				return true
			}
			if browser.ExecuteTabBarZone(ev.Pos.Y < tabH, ev.Action == surface.PointerPress && ev.Button == surface.ButtonLeft, ev.Action == surface.PointerPress && ev.Button == surface.ButtonRight, ev.Action == surface.PointerMotion && ev.Button == surface.ButtonLeft, func() {
				cw.handleTabBarPress(ev.Pos)
			}, func() {
				if tab := cw.tabAt(ev.Pos); tab != nil {
					cw.showTabMenuAt(tab.ID(), ev.Pos)
				}
			}, func() {
				cw.handleTabBarDrag(ev.Pos)
			}) {
				return true
			}
			toolbarY := ev.Pos.Y - tabH
			if browser.ExecuteToolbarZone(toolbarY >= 0 && toolbarY < toolH, ev.Action == surface.PointerPress, func() {
				adjusted := ev.Pos
				adjusted.Y = toolbarY
				cw.toolbar.HandlePointer(adjusted, ev.Button, ev.Action)
			}, func() bool {
				return cw.toolbar.GetFocus() == toolbar.FocusAddress
			}, func() {
				cw.SetIME(false)
			}, cw.notifyAccessibilityChanged) {
				return true
			}
			if browser.ExecuteSuggestionZone(func() bool {
				if cw.toolbar == nil || !cw.toolbar.HasSuggestions() {
					return false
				}
				sugRect := cw.toolbar.SuggestionsRect(cw.chromeHeight())
				return !sugRect.Empty() && browser.PointInRect(sugRect, ev.Pos.X, ev.Pos.Y)
			}, ev.Action == surface.PointerPress && ev.Button == surface.ButtonLeft, ev.Action == surface.PointerMotion, func() (string, bool) {
				sug, ok := cw.toolbar.HitSuggestion(ev.Pos, cw.chromeHeight())
				return sug.URL, ok
			}, func(url string) {
				if cw.onLinkClick != nil {
					cw.onLinkClick(url)
				}
			}, func() {
				cw.toolbar.HoverSuggestion(ev.Pos, cw.chromeHeight())
			}) {
				return true
			}
			if browser.ExecuteBookmarkZone(cw.showBookmarksBar && cw.bookmarks != nil, func() bool {
				barY := int32(totalChromeHeight) * cw.sc()
				barH := int32(bookmarksBarHeight) * cw.sc()
				return ev.Pos.Y >= barY && ev.Pos.Y < barY+barH
			}, ev.Action == surface.PointerPress && ev.Button == surface.ButtonLeft, ev.Action == surface.PointerMotion, func() (string, bool) {
				entry, ok := cw.hitBookmark(ev.Pos)
				return entry.URL, ok
			}, func(url string) {
				if cw.onLinkClick != nil {
					cw.onLinkClick(url)
				}
			}, func() {
				cw.updateBookmarkHover(ev.Pos)
			}) {
				return true
			}
			browser.ExecuteAddressFocusForward(cw.toolbar.GetFocus() == toolbar.FocusAddress, ev.Action == surface.PointerPress || ev.Action == surface.PointerRelease || ev.Action == surface.PointerMotion, func() {
				adjusted := ev.Pos
				adjusted.Y = toolbarY
				cw.toolbar.HandlePointer(adjusted, ev.Button, ev.Action)
			})
		}
		contentX := ev.Pos.X
		contentY := ev.Pos.Y - cw.chromeHeight()
		if browser.ExecuteContentDrag(cw.onContentDrag != nil, ev.Button == surface.ButtonLeft, func() bool {
			return cw.onContentDrag(ev.Action, contentX, contentY)
		}) {
			return true
		}
		press := ev.Action == surface.PointerPress && ev.Button == surface.ButtonLeft
		activeChanged := browser.ComputeContentActive(press, ev.Action == surface.PointerMotion && ev.Button == surface.ButtonLeft, cw.onContentActive != nil, func() bool {
			return cw.onContentActive(contentX, contentY, true)
		}, func() {
			if cw.onActiveStyle != nil {
				cw.onActiveStyle()
			}
		})
		if press && browser.ExecuteContentPress(browser.ContentPressDeps{
			MediaControl: func() bool {
				return cw.onMediaControl != nil && cw.onMediaControl(contentX, contentY)
			},
			StyleIfActive: func() {
				if activeChanged && cw.onActiveStyle != nil {
					cw.onActiveStyle()
				}
			},
			LinkActivation: func() bool {
				return browser.ExecutePressLinkActivation(browser.PressLinkActivationDeps{
					HasInfoPath:   cw.hitTestLinkInfo != nil && cw.onLinkClickInfo != nil,
					HasPlainPath:  cw.hitTestLink != nil,
					ActiveChanged: activeChanged,
					InfoHref: func() (any, string) {
						info := cw.hitTestLinkInfo(contentX, contentY)
						return info, info.href
					},
					PlainHref: func() string { return cw.hitTestLink(contentX, contentY) },
					StyleIfActive: func() {
						if cw.onActiveStyle != nil {
							cw.onActiveStyle()
						}
					},
					ClickInfo: func(infoAny any) { cw.onLinkClickInfo(infoAny.(linkActivation)) },
					ClickPlain: func(href string) {
						if cw.onLinkClick != nil {
							cw.onLinkClick(href)
						}
					},
				})
			},
			FocusClick: func() bool {
				return cw.onFocusClick != nil && cw.onFocusClick(contentX, contentY)
			},
		}) {
			return true
		}
		if cw.onDragSelect != nil && cw.onDragSelect(ev.Action, contentX, contentY) {
			return true
		}
		return false
	case surface.EvKey:
		if classified, keyResult := browser.ExecuteWindowKeyIntercept(browser.WindowKeyInterceptDeps{
			IMEHandledNonRelease: ev.IMEHandled && ev.KeyAction != surface.KeyRelease,
			IsRelease:            ev.KeyAction == surface.KeyRelease,
			Key:                  ev.Key,
			CmdMod:               ev.Mods&surface.ModCommand != 0,
			CtrlMod:              ev.Mods&surface.ModControl != 0,
			CancelDrag: func() bool {
				return cw.onCancelDrag != nil && cw.onCancelDrag()
			},
			ContextMenuVisible: func() bool { return cw.contextMenu != nil && cw.contextMenu.IsVisible() },
			MainMenuVisible:    func() bool { return cw.mainMenu != nil && cw.mainMenu.IsVisible() },
			Fullscreen:         cw.fullscreen,
			FocusAddress:       func() bool { return cw.toolbar.GetFocus() == toolbar.FocusAddress },
			ContentDirect:      func() bool { return cw.onContentKey != nil && cw.onContentKey(ev) },
			HideContextMenu:    func() { cw.contextMenu.Hide() },
			HideMainMenu:       func() { cw.mainMenu.Hide() },
			ToggleFullscreen:   func() { cw.toggleFullscreen() },
			AddressEdit: func() {
				cw.toolbar.HandleKeyEvent(ev.Key, ev.Mods)
				cw.notifyAccessibilityChanged()
			},
		}); classified {
			return keyResult
		}
		if cw.handleTabShortcut(ev.Key, ev.Mods) {
			return true
		}
		if cw.toolbar.GetFocus() == toolbar.FocusAddress {
			cw.toolbar.HandleKeyEvent(ev.Key, ev.Mods)
			cw.notifyAccessibilityChanged()
			return true
		}
		if cw.onContentKey != nil && cw.onContentKey(ev) {
			return true
		}
		return false

	case surface.EvIME:
		if cw.onIME != nil {
			return cw.onIME(ev)
		}
		return false
	case surface.EvScroll:
		return browser.ExecuteInterceptScroll(browser.InterceptScrollDeps{
			PosY: ev.Pos.Y, TabH: int32(tabs.TabBarHeight) * cw.sc(), ChromeH: cw.chromeHeight(),
			ChromeHidden: cw.fullscreen || cw.isStandalone(), HasToolbar: cw.toolbar != nil, HasContentScroll: cw.onContentScroll != nil,
			CurrentTabScroll: cw.tabMgr.TabScroll(), DeltaX: ev.Delta.X, DeltaY: ev.Delta.Y, Scale: cw.sc(),
			StripMetrics: func() (int32, int32, bool) {
				stripW := cw.toolbar.BoundsWidth() / cw.sc()
				n := int32(cw.tabMgr.Count())
				return stripW, n, tabs.StripMaxOffset(n, stripW) > 0
			},
			SetTabScroll:  func(target, n, stripW int32) { cw.tabMgr.SetTabScroll(target, n, stripW) },
			NotifyChanged: cw.notifyAccessibilityChanged,
			ContentScroll: func(adjustedY int32) bool {
				adjusted := ev
				adjusted.Pos.Y = adjustedY
				return cw.onContentScroll(adjusted)
			},
		})
	case surface.EvResize:
		contentDevH := browser.ContentDeviceHeight(ev.Size.H, cw.chromeHeight())
		browser.ExecuteResizeHandling(browser.ResizeHandlingDeps{
			SetPresentedSize: func() { cw.setPresentedSize(ev.Size.W, ev.Size.H) },
			SetToolbarBounds: func() { cw.toolbar.SetBounds(ev.Size.W) },
			Notify:           cw.notifyAccessibilityChanged,
			Resize: func() {
				if cw.onResize != nil {
					contentW, contentH := browser.ResizeContentSize(ev.Size.W, contentDevH, cw.sc())
					cw.onResize(contentW, contentH)
				}
			},
			Enqueue: func() {
				cw.events <- surface.Event{Kind: surface.EvResize, Size: frame.Size{W: ev.Size.W, H: contentDevH}, Scale: ev.Scale}
			},
		})
		return true
	default:
		return false
	}
}

func (cw *chromeWindow) updateHoverCursor(pos frame.Point, chromeH int32) {
	zone := browser.ClassifyHoverZone(pos.Y, chromeH, int32(tabs.TabBarHeight)*cw.sc(), int32(totalChromeHeight)*cw.sc(), cw.showBookmarksBar, cw.onHoverCursor != nil)
	browser.ExecuteHoverCursor(zone, browser.HoverCursorDeps{
		DefaultCursor: uint8(surface.CursorDefault),
		PointerCursor: uint8(surface.CursorPointer),
		ContentCursor: func() uint8 {
			return uint8(cw.onHoverCursor(pos.X, pos.Y-cw.chromeHeight()))
		},
		BookmarkHoverSet: cw.hoverBookmark >= 0,
		TabBarCursor: func() uint8 {
			adjusted := pos
			adjusted.Y -= int32(tabs.TabBarHeight) * cw.sc()
			return uint8(cw.toolbar.CursorAt(adjusted))
		},
		CurrentHover: uint8(cw.hover),
		SetHover:     func(c uint8) { cw.hover = surface.Cursor(c) },
		ApplyCursor: func(c uint8) {
			if cw.Window != nil {
				cw.Window.SetCursor(surface.Cursor(c))
			}
		},
	})
}

func (cw *chromeWindow) stripGeom() (tabList []*tabs.Tab, n, stripW, stripOff int32) {
	if cw.toolbar != nil {
		stripW = cw.toolbar.BoundsWidth() / cw.sc()
	}
	if stripW <= 0 {
		return nil, 0, 0, 0
	}
	tabList = cw.tabMgr.Tabs()
	n = int32(len(tabList))
	stripOff = browser.ClampStripOffset(cw.tabMgr.TabScroll(), tabs.StripMaxOffset(n, stripW))
	return tabList, n, stripW, stripOff
}

func (cw *chromeWindow) tabAt(pos frame.Point) *tabs.Tab {
	lp := frame.Point{X: pos.X / cw.sc(), Y: pos.Y / cw.sc()}
	tabList, n, stripW, stripOff := cw.stripGeom()
	if stripW <= 0 {
		return nil
	}
	for i := range tabList {
		r := tabs.TabRect(i, stripOff, n, stripW)
		if lp.X >= r.X0 && lp.X < r.X1 && lp.Y >= r.Y0 && lp.Y < r.Y1 {
			return tabList[i]
		}
	}
	return nil
}

func (cw *chromeWindow) showTabMenuAt(tabID uint64, pos frame.Point) {
	if cw.contextMenu == nil {
		return
	}
	tabList, n, _, _ := cw.stripGeom()
	index := -1
	var tab *tabs.Tab
	for i, t := range tabList {
		if t.ID() == tabID {
			index, tab = i, t
			break
		}
	}
	if tab == nil {
		return
	}
	winW, winH := cw.windowExtent()
	cw.contextMenu.Show(pos.X, pos.Y, winW, winH,
		BuildTabContextMenuItems(tab, index, int(n), cw.tabMgr.CanReopenTab()), cw.sc())
}

func (cw *chromeWindow) setPresentedSize(w, h int32) {
	cw.extentMu.Lock()
	cw.lastWinW, cw.lastWinH = w, h
	cw.extentMu.Unlock()
}

func (cw *chromeWindow) windowExtent() (winW, winH int32) {
	cw.extentMu.Lock()
	w, h := cw.lastWinW, cw.lastWinH
	out, chrome := cw.outBitmap, cw.chromeBitmap
	cw.extentMu.Unlock()
	return browser.WindowExtentDecision(w, h, bitmapWidth(out), bitmapHeight(out), out != nil, bitmapWidth(chrome), chrome != nil, cw.sc())
}

func (cw *chromeWindow) handleTabBarPress(pos frame.Point) {
	lp := frame.Point{X: pos.X / cw.sc(), Y: pos.Y / cw.sc()}
	tabList, n, stripW, stripOff := cw.stripGeom()
	if stripW <= 0 {
		return
	}
	leftRect, rightRect, hasChevrons := tabs.ChevronRects(n, stripW)
	tabRects := make([]frame.Rect, len(tabList))
	closeRects := make([]frame.Rect, len(tabList))
	for i := range tabList {
		r := tabs.TabRect(i, stripOff, n, stripW)
		tabRects[i] = r
		if !tabList[i].Pinned() {
			closeRects[i] = tabs.CloseButtonRect(r)
		}
	}
	action, idx := browser.ClassifyTabBarPress(lp, leftRect, rightRect, hasChevrons, tabRects, closeRects, tabs.NewTabButtonRect(n, stripOff, stripW))
	browser.ExecuteTabBarPress(action, idx, browser.TabBarPressExecDeps{
		ScrollLeft: func() {
			cw.tabMgr.SetTabScroll(stripOff-tabs.TabScrollPage(n, stripW), n, stripW)
			cw.notifyAccessibilityChanged()
		},
		ScrollRight: func() {
			cw.tabMgr.SetTabScroll(stripOff+tabs.TabScrollPage(n, stripW), n, stripW)
			cw.notifyAccessibilityChanged()
		},
		CloseTab: func(idx int) {
			if cw.onCloseTab != nil {
				cw.onCloseTab(tabList[idx].ID())
			}
		},
		SwitchAndTrack: func(idx int) {
			if cw.onSwitch != nil {
				cw.onSwitch(tabList[idx].ID())
			}
			cw.pressing = true
			cw.pressTab = tabList[idx].ID()
			cw.pressX = lp.X
		},
		NewTab: func() {
			if cw.onNewTab != nil {
				cw.onNewTab()
			}
		},
	})
}

func (cw *chromeWindow) handleTabBarDrag(pos frame.Point) {
	if !cw.pressing {
		return
	}
	lp := frame.Point{X: pos.X / cw.sc(), Y: pos.Y / cw.sc()}
	_, n, stripW, _ := cw.stripGeom()
	hasStrip := stripW > 0 && n > 0
	dx := lp.X - cw.pressX
	if dx < 0 {
		dx = -dx
	}
	dragging := false
	if hasStrip {
		_, _, dragging = cw.tabMgr.Dragging()
	}
	browser.ExecuteTabBarDrag(hasStrip, dx, tabs.DragThreshold, dragging, func() {
		cw.tabMgr.StartDrag(cw.pressTab, lp.X)
	}, func() {
		cw.tabMgr.MoveDrag(lp.X)
	})
}

func (cw *chromeWindow) handleTabBarRelease(pos frame.Point) {
	cw.pressing = false
	id, x, dragging := cw.tabMgr.Dragging()
	_, n, stripW, stripOff := cw.stripGeom()
	browser.ExecuteTabBarRelease(dragging, stripW > 0 && n > 0, func() {
		cw.tabMgr.EndDrag()
	}, func() bool {
		return cw.tabMgr.MoveTab(id, int(tabs.DropIndexAt(x, n, stripW, stripOff)))
	}, func() {
		cw.tabMgr.SetTabScroll(tabs.EnsureTabVisible(cw.tabMgr.ActiveIndex(), n, stripW, cw.tabMgr.TabScroll()), n, stripW)
	})
}

func (cw *chromeWindow) handleTabShortcut(key rune, mods surface.KeyMod) bool {
	var tabList []*tabs.Tab
	findActive, tabCount, activeIndex := browser.TabShortcutSnapshot(cw.toolbar != nil, func() bool {
		active, _, _ := cw.toolbar.FindCounts()
		return active
	}, cw.tabMgr != nil, func() (int, int) {
		tabList = cw.tabMgr.Tabs()
		return len(tabList), cw.tabMgr.ActiveIndex()
	})
	action, arg := browser.TabShortcutAction(key, mods&surface.ModCommand != 0, mods&surface.ModShift != 0, mods&surface.ModOption != 0, cw.toolbar != nil, findActive, tabCount, activeIndex)
	return browser.ExecuteTabShortcut(action, arg, browser.TabShortcutExecDeps{
		FocusURL:            func() { cw.toolbar.FocusURL() },
		SetIMEOff:           func() { cw.SetIME(false) },
		NotifyAccessibility: cw.notifyAccessibilityChanged,
		OnNewTab:            cw.onNewTab,
		OnReopenTab:         cw.onReopenTab,
		OnNewWindow:         cw.onNewWindow,
		OnNewIncognitoTab:   cw.onNewIncognitoTab,
		OnPrintPDF:          cw.onPrintPDF,
		ToggleBookmarksBar:  cw.toggleBookmarksBar,
		ToggleFullscreen:    cw.toggleFullscreen,
		OpenFind:            func() { cw.toolbar.OpenFind() },
		StepFind:            func(forward bool) { cw.toolbar.StepFind(forward) },
		OnDeviceEmulation:   cw.onDeviceEmulation,
		OnDuplicateTab:      cw.onDuplicateTab,
		OnBookmark:          cw.onBookmark,
		OnReaderMode:        cw.onReaderMode,
		OnReload:            cw.onReload,
		OnInspect:           cw.onInspect,
		OnViewSource:        cw.onViewSource,
		OnBookmarks:         cw.onBookmarks,
		OnHistory:           cw.onHistory,
		OnDownloads:         cw.onDownloads,
		OnSettings:          cw.onSettings,
		OnCopy: func() bool {
			return cw.onCopy != nil && cw.onCopy()
		},
		CloseActiveTab: func() bool {
			return browser.ExecuteCloseActiveTab(cw.tabMgr != nil, func() (uint64, bool) {
				if active := cw.tabMgr.Active(); active != nil {
					return active.ID(), true
				}
				return 0, false
			}, cw.onCloseTab != nil, cw.onCloseTab)
		},
		SwitchTab: func() bool {
			return browser.ExecuteShortcutSwitchTab(cw.onSwitch != nil, func() uint64 {
				return tabList[arg].ID()
			}, cw.onSwitch)
		},
		OnZoom: cw.onZoom,
	})
}
func (cw *chromeWindow) drawBookmarksBar(buf *frame.Bitmap) {
	scale := cw.sc()
	browser.DrawBookmarksBar(buf, cw.bookmarkPills(), cw.hoverBookmark, scale, int32(totalChromeHeight)*scale, int32(bookmarksBarHeight)*scale, menuTextDrawer{cw.fonts})
}

func pillCorners(r float32) frame.Corners {
	return browser.PillCorners(r)
}

type bookmarkPill = browser.BookmarkPill

func (cw *chromeWindow) bookmarkPills() []bookmarkPill {
	if cw.bookmarks == nil {
		return nil
	}
	scale := cw.sc()
	barY := int32(totalChromeHeight) * scale
	barH := int32(bookmarksBarHeight) * scale
	pillH := int32(20) * scale
	fontSize := int32(11 * scale)

	entries := cw.bookmarks.List()

	maxW := int32(1440) * scale
	if cw.toolbar != nil && cw.toolbar.BoundsWidth() > 0 {
		maxW = cw.toolbar.BoundsWidth()
	}
	cw.extentMu.Lock()
	chrome := cw.chromeBitmap
	cw.extentMu.Unlock()
	if chrome != nil {
		maxW = int32(chrome.W)
	}

	return browser.LayoutBookmarkPills(entries, barY, barH, pillH, int32(8)*scale, fontSize, maxW, scale, cw.measureTextWidth)
}

func (cw *chromeWindow) hitBookmark(pos frame.Point) (bookmarks.Entry, bool) {
	pills := cw.bookmarkPills()
	if idx := browser.HitRectIndex(len(pills), func(i int) frame.Rect { return pills[i].Rect }, pos.X, pos.Y); idx >= 0 {
		return pills[idx].Entry, true
	}
	return bookmarks.Entry{}, false
}

func (cw *chromeWindow) updateBookmarkHover(pos frame.Point) bool {
	pills := cw.bookmarkPills()
	oldHover := cw.hoverBookmark
	cw.hoverBookmark = int(browser.HitRectIndex(len(pills), func(i int) frame.Rect { return pills[i].Rect }, pos.X, pos.Y))
	return cw.hoverBookmark != oldHover
}

func (cw *chromeWindow) measureTextWidth(text string, size int32) int32 {
	if cw.fonts == nil {
		return int32(len(text)) * size / 2
	}
	var penFixed int32
	for _, rn := range text {
		penFixed += cw.fonts.GlyphAdvanceFixed(size, rn, frame.FontSlot{})
	}
	return (penFixed + 32) >> 6
}

func (cw *chromeWindow) notifyContentResize() {
	if cw.Window == nil {
		return
	}
	winW, winH := cw.windowExtent()

	contentDevH := browser.ContentDeviceHeight(winH, cw.chromeHeight())
	if cw.onResize != nil {
		contentW, contentH := browser.ResizeContentSize(winW, contentDevH, cw.sc())
		cw.onResize(contentW, contentH)
	}
	if cw.events != nil {
		cw.events <- surface.Event{
			Kind:  surface.EvResize,
			Size:  frame.Size{W: winW, H: contentDevH},
			Scale: float32(cw.sc()),
		}
	}
}

func (cw *chromeWindow) toggleBookmarksBar() {
	cw.showBookmarksBar = !cw.showBookmarksBar
	cw.notifyContentResize()
	cw.notifyAccessibilityChanged()
}

func (cw *chromeWindow) toggleFullscreen() {
	cw.fullscreen = !cw.fullscreen
	cw.notifyContentResize()
	cw.notifyAccessibilityChanged()
	if cw.onFullscreenChanged != nil {
		cw.onFullscreenChanged(cw.fullscreen)
	}
}

func (cw *chromeWindow) notifyAccessibilityChanged() {
	if cw.onAccessibilityChanged != nil {
		cw.onAccessibilityChanged()
	}
}

func (cw *chromeWindow) IsFullscreen() bool {
	return cw.fullscreen
}

func (cw *chromeWindow) SetFullscreen(fs bool) {
	if cw.fullscreen != fs {
		cw.toggleFullscreen()
	}
}

var _ surface.Window = (*chromeWindow)(nil)
var _ surface.AccessibilityWindow = (*chromeWindow)(nil)
