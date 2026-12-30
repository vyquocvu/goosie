package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/vyquocvu/goosie/internal/browser"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/history"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/manifest"
	"github.com/vyquocvu/goosie/internal/net"
	"github.com/vyquocvu/goosie/internal/paint"
	"github.com/vyquocvu/goosie/internal/platform"
	"github.com/vyquocvu/goosie/internal/session"
	"github.com/vyquocvu/goosie/internal/tabs"
	"github.com/vyquocvu/goosie/internal/toolbar"
)

type navigationTrust = browser.NavigationTrust

const (
	trustedNavigation   = browser.TrustedNavigation
	untrustedNavigation = browser.UntrustedNavigation
)

var errInternalNavigationFromContent = browser.ErrInternalNavigationFromContent

var errNavigationSchemeFromContent = browser.ErrNavigationSchemeFromContent

func withNavigationTrust(ctx context.Context, trust navigationTrust) context.Context {
	return browser.WithNavigationTrust(ctx, trust)
}

func navigationTrustFromContext(ctx context.Context) navigationTrust {
	return browser.NavigationTrustFromContext(ctx)
}

func withNavigationSource(ctx context.Context, source string) context.Context {
	return browser.WithNavigationSource(ctx, source)
}

func navigationSourceFromContext(ctx context.Context) string {
	return browser.NavigationSourceFromContext(ctx)
}

func withNavigationTarget(ctx context.Context, target string) context.Context {
	return browser.WithNavigationTarget(ctx, target)
}

func navigationTargetFromContext(ctx context.Context) string {
	return browser.NavigationTargetFromContext(ctx)
}

func withScriptNavigation(ctx context.Context) context.Context {
	return browser.WithScriptNavigation(ctx)
}

func scriptNavigationFromContext(ctx context.Context) bool {
	return browser.ScriptNavigationFromContext(ctx)
}

func trustedNavigationPromptKey(tabID uint64) uint64 {
	return browser.TrustedNavigationPromptKey(tabID)
}

func (f *framePath) markTrustedNavigationPrompt(tabID uint64) {
	f.resubmitMu.Lock()
	defer f.resubmitMu.Unlock()
	if f.resubmits == nil {
		f.resubmits = make(map[uint64]*pendingResubmit)
	}
	f.resubmits[trustedNavigationPromptKey(tabID)] = nil
}

func (f *framePath) clearTrustedNavigationPrompt(tabID uint64) {
	f.resubmitMu.Lock()
	defer f.resubmitMu.Unlock()
	delete(f.resubmits, trustedNavigationPromptKey(tabID))
}

func (f *framePath) hasTrustedNavigationPrompt(tabID uint64) bool {
	f.resubmitMu.Lock()
	defer f.resubmitMu.Unlock()
	_, ok := f.resubmits[trustedNavigationPromptKey(tabID)]
	return ok
}

func (f *framePath) hasPendingResubmit(tabID uint64) bool {
	f.resubmitMu.Lock()
	defer f.resubmitMu.Unlock()
	_, ok := f.resubmits[tabID]
	return ok
}

func (f *framePath) navigationTrustForTab(tab *tabs.Tab) navigationTrust {
	if tab == nil {
		return untrustedNavigation
	}
	return browser.TrustForTabURL(tab.URL(), f.hasPendingResubmit(tab.ID()), f.hasTrustedNavigationPrompt(tab.ID()))
}

func (f *framePath) navigationTrustForTarget(tab *tabs.Tab, rawURL string) navigationTrust {
	if f.navigationTrustForTab(tab) == trustedNavigation {
		return trustedNavigation
	}
	if tab == nil {
		return untrustedNavigation
	}
	return browser.TrustForTargetURL(f.navigationTrustForTab(tab), tab.URL(), rawURL)
}

type navResult struct {
	tabID          uint64
	serial         uint64
	layer          *frame.Layer
	bgColor        frame.Color
	session        *engine.Session
	err            error
	url            string
	downloadPath   string
	downloadPaused bool
	noHistory      bool
	replaceHistory bool
	traverse       int
	traverseBase   int
	traverseScroll int32
	transition     history.Transition
	request        navRequest
	requestedURL   string
	historySeed    historySeed
	historyDelta   int
}

type navRequest = toolbar.Request

type downloadDone struct {
	path               string
	url                string
	contentType        string
	contentDisposition string
}

func (e downloadDone) Error() string { return "downloaded to " + e.path }

func (e downloadDone) trigger() string {
	if e.contentDisposition != "" {
		return "Content-Disposition: " + e.contentDisposition
	}
	if e.contentType != "" {
		return "Content-Type: " + e.contentType
	}
	return "the response was classified as a download"
}

type downloadPaused struct{ id string }

func (downloadPaused) Error() string { return "download paused" }

type imgResult struct {
	tabID   uint64
	serial  uint64
	session *engine.Session
}

func (f *framePath) syncTabToToolbar() {
	if f.toolbar == nil || f.tabMgr == nil {
		return
	}
	tab := f.tabMgr.Active()
	if tab == nil {
		return
	}
	tab.Nav.Mu.Lock()
	loading := tab.Nav.Loading
	tab.Nav.Mu.Unlock()
	f.toolbar.SyncFromTab(tab.URL(), loading, tab.Error(), tab.History())
	f.toolbar.SetIncognito(tab.Incognito())
	f.publishAccessibility()
}

func (f *framePath) clientForTab(tab *tabs.Tab) net.HTTP {
	if tab != nil && tab.Incognito() && f.privateClient != nil {
		return f.privateClient
	}
	return f.client
}

func (f *framePath) newIncognitoTab() *tabs.Tab {
	tab := f.tabMgr.NewIncognitoTab()
	dev := frame.Size{W: int32(f.contentWidth()), H: int32(f.contentHeight())}
	_, layer := blankLayer(dev)
	tab.SetLayer(layer)
	tab.SetBGColor(frame.RGB(40, 44, 52))
	f.switchTab(tab.ID())
	return tab
}

func (f *framePath) navContext() context.Context {
	if f.runCtx != nil {
		return f.runCtx
	}
	return context.Background()
}

func (f *framePath) navigateTab(rawURL string) {
	p := browser.TypedNavParams()
	f.navigateTabRequestWithTrustAndHistoryMode(rawURL, p.Transition, navRequest{}, p.Trust, p.ReplaceHistory, p.ScriptNavigation)
}

func (f *framePath) navigateTabTransition(rawURL string, transition history.Transition) {
	p := browser.TransitionNavParams(transition)
	f.navigateTabRequestWithTrustAndHistoryMode(rawURL, p.Transition, navRequest{}, p.Trust, p.ReplaceHistory, p.ScriptNavigation)
}

func (f *framePath) navigateTabTransitionWithTrust(rawURL string, transition history.Transition, trust navigationTrust) {
	p := browser.TransitionTrustNavParams(transition, trust)
	f.navigateTabRequestWithTrustAndHistoryMode(rawURL, p.Transition, navRequest{}, p.Trust, p.ReplaceHistory, p.ScriptNavigation)
}

func (f *framePath) navigateTabReplaceWithTrust(rawURL string, transition history.Transition, trust navigationTrust) {
	p := browser.ReplaceTrustNavParams(transition, trust)
	f.navigateTabRequestWithTrustAndHistoryMode(rawURL, p.Transition, navRequest{}, p.Trust, p.ReplaceHistory, p.ScriptNavigation)
}

func (f *framePath) navigateTabRequest(rawURL string, transition history.Transition, req navRequest) {
	p := browser.TransitionNavParams(transition)
	f.navigateTabRequestWithTrustAndHistoryMode(rawURL, p.Transition, req, p.Trust, p.ReplaceHistory, p.ScriptNavigation)
}

func (f *framePath) navigateTabRequestWithTrust(rawURL string, transition history.Transition, req navRequest, trust navigationTrust) {
	p := browser.TransitionTrustNavParams(transition, trust)
	f.navigateTabRequestWithTrustAndHistoryMode(rawURL, p.Transition, req, p.Trust, p.ReplaceHistory, p.ScriptNavigation)
}

func (f *framePath) navigateTabRequestWithTrustAndHistory(rawURL string, transition history.Transition, req navRequest, trust navigationTrust, replaceHistory bool) {
	p := browser.HistoryNavParams(transition, trust, replaceHistory)
	f.navigateTabRequestWithTrustAndHistoryMode(rawURL, p.Transition, req, p.Trust, p.ReplaceHistory, p.ScriptNavigation)
}

func (f *framePath) navigateScriptTabRequest(rawURL string, replaceHistory bool) {
	p := browser.ScriptNavParams(replaceHistory)
	f.navigateTabRequestWithTrustAndHistoryMode(rawURL, p.Transition, navRequest{}, p.Trust, p.ReplaceHistory, p.ScriptNavigation)
}

func (f *framePath) navigateTabRequestWithTrustAndHistoryMode(rawURL string, transition history.Transition, req navRequest, trust navigationTrust, replaceHistory, scriptNavigation bool, seeds ...windowSeed) {
	f.navigateSpecificTabRequestWithTrustAndHistoryMode(f.tabMgr.Active(), rawURL, transition, req, trust, replaceHistory, scriptNavigation, seeds...)
}

func classifyNavLoadError(err error) (string, bool, error) {
	var dd downloadDone
	var dp downloadPaused
	if errors.As(err, &dd) {
		return dd.path, false, nil
	}
	if errors.As(err, &dp) {
		return "", true, nil
	}
	return "", false, err
}

func (f *framePath) navigateSpecificTabRequestWithTrustAndHistoryMode(tab *tabs.Tab, rawURL string, transition history.Transition, req navRequest, trust navigationTrust, replaceHistory, scriptNavigation bool, seeds ...windowSeed) {
	if tab == nil {
		return
	}
	var winSeed windowSeed
	if len(seeds) > 0 {
		winSeed = seeds[0]
	}
	var navU string
	browser.ExecuteNavigateLaunch(rawURL, string(winSeed.Handle), winSeed.Blank, browser.NavLaunchDeps{
		HasWindowContexts: f.windowContexts != nil,
		HandleForTab: func() string {
			return string(f.windowContexts.handleForTab(tab.ID()))
		},
		AllocateRoot: func() string {
			return string(f.windowContexts.allocateRoot())
		},
		Register: func(handle string) {
			winSeed.Handle = js.WindowHandle(handle)
			f.windowContexts.register(winSeed.Handle, tab.ID(), winSeed.Name)
		},
		TryResubmit: func() bool {
			if action, ok := resubmitAction(rawURL); ok && trust == trustedNavigation {
				f.resolveResubmitAction(tab, action)
				return true
			}
			return false
		},
		ClearPrompt:       func() { f.clearTrustedNavigationPrompt(tab.ID()) },
		SaveCurrentScroll: func() { tab.History().SetCurrentScroll(f.currentHistoryScroll(tab)) },
		DropResubmit:      func() { f.dropResubmit(tab.ID()) },
		CloseFindIfActive: func() {
			browser.ExecuteCloseFindIfActive(f.tabMgr.Active() == tab, func() { f.closeFind() })
		},
		CloseSuggestions: func() {
			browser.ExecuteCloseSuggestions(f.toolbar != nil, f.tabMgr.Active() == tab, func() { f.toolbar.CloseSuggestions() })
		},
		Normalize: func(raw string) string {
			return normalizeAddress(raw, f.currentPreferences().SearchURLTemplate)
		},
		SetupNav: func() (context.Context, uint64) {
			tab.Nav.Mu.Lock()
			defer tab.Nav.Mu.Unlock()
			return browser.ExecuteNavSetup(browser.NavSetupDeps{
				CancelExisting: func() {
					if tab.Nav.Cancel != nil {
						tab.Nav.Cancel()
					}
				},
				NewContext: func() (context.Context, context.CancelFunc) {
					return context.WithCancel(f.navContext())
				},
				WithTrust: func(ctx context.Context) context.Context {
					return withNavigationTrust(ctx, trust)
				},
				WithSource: func(ctx context.Context) context.Context {
					return withNavigationSource(ctx, tab.URL())
				},
				WithTarget: func(ctx context.Context) context.Context {
					return withNavigationTarget(ctx, rawURL)
				},
				ScriptNavigation:     scriptNavigation,
				WithScriptNavigation: withScriptNavigation,
				ShieldsDisabled:      !tab.ShieldsEnabled(),
				WithShieldsDisabled: func(ctx context.Context) context.Context {
					return net.WithShieldsDisabled(ctx, true)
				},
				Finish: func(cancel context.CancelFunc) uint64 {
					tab.Nav.Cancel = cancel
					tab.Nav.Serial++
					tab.Nav.Loading = true
					return tab.Nav.Serial
				},
			})
		},
		MarkLoading: func() {
			browser.ExecuteNavMarkLoading(browser.NavMarkLoadingDeps{
				HasToolbar:        f.toolbar != nil,
				IsActive:          f.tabMgr.Active() == tab,
				SetTabLoading:     func() { tab.SetLoading(true) },
				ClearTabError:     func() { tab.SetError("") },
				SetToolbarLoading: func() { f.toolbar.SetLoading(true) },
				ClearToolbarError: func() { f.toolbar.SetError("") },
				Publish:           func() { f.publishAccessibility() },
			})
		},
		ClientForTab: func(blank bool) net.HTTP {
			if blank {
				return blankDocumentClient{}
			}
			return f.clientForTab(tab)
		},
		Track: func() func() {
			f.navWg.Add(1)
			return f.navWg.Done
		},
		Load: func(ctx context.Context, client net.HTTP, url string) browser.NavLoadResult {
			navU = url
			docSeed := historySeed{Window: winSeed}
			layer, _, bgColor, sess, finalURL, err := f.loadDocumentCtxWithHistory(ctx, client, url, f.contentWidth(), f.contentHeight(), float32(f.config.dpr), f.downloadDirectory(), true, true, tab.ID(), docSeed, req)
			return browser.NavLoadResult{Layer: layer, BGColor: bgColor, Session: sess, FinalURL: finalURL, Err: err}
		},
		ClassifyError: classifyNavLoadError,
		SendResult: func(fields browser.NavResultFields) {
			res := navResult{tabID: tab.ID(), serial: fields.Serial, url: fields.URL, transition: transition, request: req, requestedURL: navU, replaceHistory: replaceHistory}
			res.downloadPath = fields.DownloadPath
			res.downloadPaused = fields.DownloadPaused
			res.err = fields.Err
			res.layer, res.bgColor = fields.Layer, fields.BGColor
			if sess, ok := fields.Session.(*engine.Session); ok {
				res.session = sess
			}
			f.navResults <- res
		},
	})
}

func (f *framePath) loadDocumentCtx(ctx context.Context, client net.HTTP, u string, viewportW, viewportH int, scale float32, downloadDir string, deferImages, deferFonts bool, reqs ...navRequest) (*frame.Layer, paint.SceneSpec, frame.Color, *engine.Session, string, error) {
	ownerTabID := uint64(0)
	if f.tabMgr != nil {
		if active := f.tabMgr.Active(); active != nil {
			ownerTabID = active.ID()
		}
	}
	return f.loadDocumentCtxWithHistory(ctx, client, u, viewportW, viewportH, scale, downloadDir, deferImages, deferFonts, ownerTabID, historySeed{}, reqs...)
}

func (f *framePath) loadDocumentCtxWithHistory(ctx context.Context, client net.HTTP, u string, viewportW, viewportH int, scale float32, downloadDir string, deferImages, deferFonts bool, ownerTabID uint64, seed historySeed, reqs ...navRequest) (*frame.Layer, paint.SceneSpec, frame.Color, *engine.Session, string, error) {
	if err := browser.GateContentNavigation(ctx, u, seed.Window.Blank); err != nil {
		return nil, paint.SceneSpec{}, frame.Color(0), nil, "", err
	}
	policy := scriptPolicy{timeout: f.scriptTimeout}
	var parsedTarget string
	var promptPolicy scriptPolicy
	parsedOK := false
	if browser.IsGoosieURL(u) {
		parsedTarget, promptPolicy, parsedOK = unresponsiveScriptPolicy(u)
	}
	route, routeTarget := browser.ResolveLoadRoute(u, parsedTarget, parsedOK)
	if route == browser.LoadRenderInternal {
		return f.renderInternalPage(ctx, u, viewportW, viewportH, scale)
	}
	if route == browser.LoadProceedInternal {
		u, policy = routeTarget, promptPolicy
	}
	loadPlan := browser.AssembleLoadContextPlan(browser.LoadContextSnapshot{
		Client: client, FallbackClient: f.client, PrivateClient: f.privateClient,
		Storage: f.storage, IncognitoStorage: f.incognitoStorage,
		BroadcastHub: f.broadcastHub, IncognitoBroadcastHub: f.incognitoBroadcastHub,
		OwnerTabID: ownerTabID, DarkMode: f.isDarkMode(), HighContrast: f.isHighContrast(),
	})
	client = loadPlan.Client
	storage := loadPlan.Storage
	broadcastHub := loadPlan.BroadcastHub
	tabID := loadPlan.SessionID
	appMode := appearanceMode{dark: loadPlan.DarkMode, highContrast: loadPlan.HighContrast}
	opts := loadOptions{
		mgr:           f.downloads,
		storageReg:    storage,
		sessionID:     tabID,
		appMode:       appMode,
		userscriptMgr: f.userscripts,
		permsMgr:      f.perms,
		broadcastHub:  broadcastHub,
		policy:        policy,
		contexts:      f.windowContexts,
	}
	browser.ExecuteLoadDocumentOptions(browser.LoadDocumentOptionsDeps{
		SetMediaBackend: func() {
			opts.setInterfaceValue(f.mediaBackend)
		},
		NewClipboard: func() any {
			return platform.NewClipboard()
		},
		SetClipboard: func(v any) {
			opts.setInterfaceValue(v)
		},
		AskDownloadLocation: func() bool {
			return f.currentPreferences().AskDownloadLocation
		},
		SetWindow: func() {
			opts.setInterfaceValue(f.window)
		},
		RequestCount: len(reqs),
		SetRequest: func() {
			opts.request = reqs[0]
		},
		SeedURLCount:     len(seed.URLs),
		SeedWindowHandle: string(seed.Window.Handle),
		SetSeed: func() {
			opts.seed = seed
			opts.window = seed.Window
		},
	})
	return loadDocument(ctx, client, f.fonts, u, viewportW, viewportH, scale, downloadDir, deferImages, deferFonts, opts)
}

func (f *framePath) drainNavResults() {
	for result := range f.navResults {
		f.applyNavResult(result)
	}
}

func (f *framePath) stopDrainGoroutines() {
	if f.navDrainDone == nil {
		return
	}
	close(f.navResults)
	<-f.navDrainDone
	f.deferredAssetWG.Wait()
	close(f.imgResults)
	f.drainWG.Wait()
}

func (f *framePath) applyNavResult(result navResult) {
	tab := f.tabMgr.TabByID(result.tabID)
	serialMismatch := false
	if tab != nil {
		serialMismatch = browser.ExecuteNavSerialGate(result.serial, browser.NavSerialGateDeps{
			Lock:         func() { tab.Nav.Mu.Lock() },
			Unlock:       func() { tab.Nav.Mu.Unlock() },
			Serial:       func() uint64 { return tab.Nav.Serial },
			ClearLoading: func() { tab.Nav.Loading = false },
		})
	}
	if browser.ExecuteNavStaleGate(tab != nil, serialMismatch, func() {
		if result.session != nil {
			result.session.Close()
		}
	}) {
		return
	}

	outcome := browser.NavDownloadOutcomeFor(result.downloadPath, result.downloadPaused)
	if browser.ExecuteNavDownloadOutcome(outcome, browser.NavDownloadDeps{
		ClearTabLoading: func() { tab.SetLoading(false) },
		ClearToolbarLoading: func() {
			if f.toolbar != nil && f.tabMgr.Active() == tab {
				f.toolbar.SetLoading(false)
			}
		},
		PrintSaved: func() { fmt.Fprintf(os.Stderr, "goosie: saved %s\n", result.downloadPath) },
		UpdateDownloadStats: func() {
			if f.toolbar != nil && f.downloads != nil {
				f.toolbar.SetDownloadStats(f.downloads.ActiveCount(), f.downloads.TotalCount(), f.downloads.OverallProgress())
			}
		},
	}) {
		return
	}
	if result.err != nil {
		browser.ExecuteNavError(result.err, browser.NavErrorDeps{
			ClearTabLoading: func() { tab.SetLoading(false) },
			ClearTabError:   func() { tab.SetError("") },
			SetTabError:     func(msg string) { tab.SetError(msg) },
			ClearToolbar: func() {
				if f.toolbar != nil && f.tabMgr.Active() == tab {
					f.toolbar.SetLoading(false)
					f.toolbar.SetError("")
				}
			},
			SetToolbarError: func(msg string) {
				if f.toolbar != nil && f.tabMgr.Active() == tab {
					f.toolbar.SetLoading(false)
					f.toolbar.SetError(msg)
				}
			},
			PrintError: func() { fmt.Fprintln(os.Stderr, result.err) },
			BuildErrorPage: func(suppressURLUpdate bool) {
				errLayer, errSess, errBG := f.buildErrorPage(result.url, result.err)
				var oldSession *engine.Session
				browser.ExecuteErrorPageInstall(browser.ErrorPageInstallDeps{
					HasLayer:          errLayer != nil,
					SuppressURLUpdate: suppressURLUpdate,
					SetLayer: func() {
						oldSession = tab.Session()
						tab.SetLayer(errLayer)
					},
					SetSession: func() { tab.SetSession(errSess) },
					SetBGColor: func() { tab.SetBGColor(errBG) },
					SetURL:     func() { tab.SetURL(result.url) },
					SetTitle:   func() { tab.SetTitle("Problem loading page") },
					CloseOldSession: func() {
						if oldSession != nil && oldSession != errSess {
							oldSession.Close()
						}
					},
					IsActive: func() bool { return f.tabMgr.Active() == tab },
					SyncAndPublish: func() {
						f.syncTabToToolbar()
						f.sched.SetPlan(frame.FramePlan{
							Serial:     result.serial,
							Layers:     []*frame.Layer{errLayer},
							Background: tab.BGColor(),
						})
						f.sched.SetViewport(frame.Viewport{
							Offset: frame.Point{},
							Size:   f.devSize(),
						})
						f.publishAccessibility()
					},
				})
			},
		})
		return
	}

	if browser.ExecuteUnresponsiveGate(result.session != nil && result.session.HasScriptTimeout(), func() bool {
		return f.installUnresponsivePrompt(tab, result.url, result.session.ScriptTimeoutCount(), result.serial, result.session)
	}, func() { tab.SetLoading(false) }, func() { f.markTrustedNavigationPrompt(tab.ID()) }) {
		return
	}

	docTitle := documentTitle(result.session)
	faviconURL, manifestURL := browser.NavDocumentLinks(result.session != nil && result.session.Doc != nil, f.client != nil, func() string {
		return faviconURLFor(&result.session.Doc.Node, result.url)
	}, func() string {
		return findManifestLink(&result.session.Doc.Node, result.url)
	})

	oldSession := tab.Session()
	tabTitle := browser.TitleOrURL(docTitle, result.url)
	browser.ExecuteNavSessionApply(browser.NavSessionApplyDeps{
		SetLayer: func() { tab.SetLayer(result.layer) },
		BindWindowContext: func() {
			if f.windowContexts != nil && result.session != nil {
				if handle := result.session.WindowHandle(); handle != "" {
					origin := browser.WindowBindOrigin(result.session.WindowOrigin(), result.url)
					f.windowContexts.bindSession(handle, result.session, origin)
					if sess, messages := f.windowContexts.takePending(result.tabID); sess != nil {
						for _, message := range messages {
							sess.DeliverWindowMessage(message)
						}
					}
				}
			}
		},
		SetSession:   func() { tab.SetSession(result.session) },
		SetBGColor:   func() { tab.SetBGColor(result.bgColor) },
		ClearFavicon: func() { tab.SetFavicon(nil) },
		SetURL:       func() { tab.SetURL(result.url) },
		SetTitle:     func() { tab.SetTitle(tabTitle) },
		CloseOldSession: func() {
			if oldSession != nil && oldSession != result.session {
				oldSession.Close()
			}
		},
	})

	req := toolbar.Request{}
	if browser.ShouldCarryNavRequest(result.request.IsPost(), result.url == result.requestedURL) {
		req = result.request
	}
	traversed := browser.ExecuteNavHistory(browser.NavHistoryActionFor(result.replaceHistory, result.noHistory), result.traverse, result.request.IsPost(), result.url, result.requestedURL, browser.NavHistoryDeps{
		ReplaceState:   func() { tab.History().ReplaceCurrentState(result.url, req, nil, false) },
		PushState:      func() { tab.History().PushState(result.url, req, nil, 0, false) },
		StepTraverse:   func() bool { return tab.History().Step(result.traverse, result.traverseBase) },
		ReplaceCurrent: func() { tab.History().ReplaceCurrent(result.url) },
		ClearRequest:   func() { tab.History().ClearCurrentRequest() },
	})
	browser.ExecuteNavHistoryApply(traversed, result.session != nil, tab.Incognito(), f.history != nil, result.url, func() {
		state := historyStateAt(result.historySeed, tab.History())
		urls, _, _, index := tab.History().Snapshot()
		result.session.ApplyHistoryEntry(result.url, state, index, len(urls), result.traverse)
	}, func() {
		f.history.RecordVisit(result.url, tabTitle, browser.VisitTransitionOrOther(result.transition))
	})

	browser.ExecuteNavPlacement(f.tabMgr.Active() == tab, result.noHistory, traversed, result.url, browser.NavPlacementDeps{
		SyncFocusAndPlan: func() {
			f.syncContentFocus(tab)
			f.sched.SetPlan(frame.FramePlan{
				Serial:     result.serial,
				Layers:     []*frame.Layer{result.layer},
				Background: tab.BGColor(),
			})
		},
		ResetScroll: func() {
			tab.SetScrollY(0)
			f.sched.SetViewport(frame.Viewport{
				Offset: frame.Point{},
				Size:   f.devSize(),
			})
			f.restoreMarkedScroll(tab)
		},
		ScrollToAnchor:   func() { f.scrollToAnchor(tab, result.url) },
		RestoreTraversal: func() { f.restoreTraversalScroll(tab, result) },
		ClearLoading:     func() { tab.SetLoading(false) },
		SyncToolbar:      func() { f.syncTabToToolbar() },
		Publish:          func() { f.publishAccessibility() },
	})

	sess := result.session
	browser.ExecuteNavPostApply(sess != nil, func() {
		browser.RegisterNavSessionCallbacks(sess, func() bool {
			return f.tabMgr.Active() == tab && tab.Session() == sess
		}, func(x, y float64) {
			f.scrollMu.Lock()
			defer f.scrollMu.Unlock()
			vp := f.sched.Viewport()
			vp.Offset = f.cssScrollToDev(x, y)
			f.sched.SetViewport(vp)
			clamped := f.sched.Viewport().Offset
			tab.SetScrollX(clamped.X)
			tab.SetScrollY(clamped.Y)
			f.lastSyncedScrollX = clamped.X
			f.lastSyncedScrollY = clamped.Y
		}, func() {
			f.printActiveTabToPDF()
		})
	}, func() {
		tabID, serial := result.tabID, result.serial
		browser.LaunchDeferredAssets(sess, browser.DeferredAssetDeps{
			Track: func() func() {
				f.deferredAssetWG.Add(1)
				return f.deferredAssetWG.Done
			},
			SendImageResult: func() {
				f.imgResults <- imgResult{tabID: tabID, serial: serial, session: sess}
			},
		})
	}, func() {
		browser.LaunchNavAssets(manifestURL, faviconURL, func() {
			go func(mURL string, t *tabs.Tab) {
				body, ok := browser.FetchManifestBody(f.client, mURL)
				if !ok {
					return
				}
				m, err := manifest.Parse(body)
				if err != nil || m == nil {
					return
				}
				t.SetManifest(m)
				if t.IsStandaloneApp() && m.EffectiveName() != "" {
					t.SetTitle(m.EffectiveName())
				}
			}(manifestURL, tab)
		}, func() {
			go f.loadFavicon(tab, result.serial, faviconURL)
		})
	})
	tab.SetLoading(false)
	f.saveActiveSession()
}

func (f *framePath) restoreTraversalScroll(tab *tabs.Tab, result navResult) {
	y := browser.TraversalScrollY(result.traverseScroll, result.layer != nil, layerBottomY1(result.layer), f.devSize().H)
	tab.SetScrollY(y)
	if f.sched == nil || f.tabMgr.Active() != tab {
		return
	}
	f.sched.SetViewport(frame.Viewport{
		Offset: frame.Point{Y: y},
		Size:   f.devSize(),
	})
	if sess := result.session; sess != nil {
		f.syncSessionScroll(sess, frame.Point{Y: y})
	}
}

func (f *framePath) drainImageResults() {
	for res := range f.imgResults {
		f.applyImageResult(res)
	}
}

func (f *framePath) applyImageResult(res imgResult) {
	tab := f.tabMgr.TabByID(res.tabID)
	if tab == nil || tab.Session() != res.session {
		return
	}
	tab.Nav.Mu.Lock()
	cur := tab.Nav.Serial
	tab.Nav.Mu.Unlock()
	if cur != res.serial {
		return
	}
	if err := tab.Session().Reflow(float32(f.contentWidth())); err != nil {
		fmt.Fprintln(os.Stderr, "goosie: reflow after images:", err)
		return
	}
	f.repaintTab(tab, frame.Rect{})
}

func (f *framePath) toggleBookmark() {
	tab := f.tabMgr.Active()
	if tab == nil || tab.URL() == "" || f.bookmarks == nil {
		return
	}
	f.bookmarks.Toggle(tab.URL(), tab.Title())
	if err := f.bookmarks.Save(); err != nil {
		fmt.Fprintf(os.Stderr, "goosie: save bookmarks: %v\n", err)
	}
}

func (f *framePath) traverseTab(delta int) {
	tab := f.tabMgr.Active()
	if tab == nil || delta == 0 {
		return
	}
	tab.History().SetCurrentScroll(f.currentHistoryScroll(tab))
	url, req, scroll, state, _, base, ok := tab.History().PeekEntry(delta)
	planURLs, _, _, _ := tab.History().Snapshot()
	sameDoc := tab.History().SameDocumentTraversal(delta)
	outcome, targetIndex := browser.PlanTraverse(delta, ok, url, req.IsPost(), sameDoc, base, len(planURLs))
	browser.ExecuteTraverseNavigation(outcome, sameDoc, browser.TraverseExecDeps{
		PromptResubmit: func() bool {
			return f.promptResubmit(tab, url, req, delta, base, history.TransitionOther, scroll)
		},
		ApplyLocal: func() {
			f.applyLocalHistoryTraversal(tab, delta, base, url, state, scroll)
		},
		Navigate: func() {
			urls, states, same, _ := tab.History().Snapshot()
			if targetIndex < 0 || targetIndex >= len(urls) {
				return
			}
			seed := historySeed{URLs: urls, States: states, SameDocument: same, Index: targetIndex}
			f.navigateTabNoHistoryTraverseRequestWithTrustMode(url, delta, base, history.TransitionOther, scroll, navRequest{}, trustedNavigation, false, seed)
		},
	})

}

func (f *framePath) currentHistoryScroll(tab *tabs.Tab) int32 {
	if tab == nil {
		return 0
	}
	f.scrollMu.Lock()
	defer f.scrollMu.Unlock()
	if f.sched != nil && f.tabMgr != nil && f.tabMgr.Active() == tab {
		return f.sched.ScrollOffset().Y
	}
	return tab.ScrollY()
}

func (f *framePath) applyLocalHistoryTraversal(tab *tabs.Tab, delta, base int, targetURL string, state []byte, scroll int32) {
	tab.History().SetCurrentScroll(f.currentHistoryScroll(tab))
	if !tab.History().Go(delta, base) {
		return
	}
	tab.History().SetCurrentScroll(scroll)
	tab.SetURL(targetURL)
	urls, _, _, index := tab.History().Snapshot()
	f.restoreHistoryScroll(tab, scroll)
	if sess := tab.Session(); sess != nil {
		sess.ApplyHistoryEntry(targetURL, state, index, len(urls), delta)
	}
	if f.tabMgr.Active() == tab {
		f.syncTabToToolbar()
		f.publishAccessibility()
	}
	f.saveActiveSession()
}

func (f *framePath) restoreHistoryScroll(tab *tabs.Tab, y int32) {
	if f.sched == nil || tab == nil {
		return
	}
	f.scrollMu.Lock()
	defer f.scrollMu.Unlock()
	if f.tabMgr != nil && f.tabMgr.Active() != tab {
		return
	}
	if y < 0 {
		y = 0
	}
	tab.SetScrollX(0)
	tab.SetScrollY(y)
	f.sched.SetViewport(frame.Viewport{
		Offset: frame.Point{Y: y},
		Size:   f.devSize(),
	})
	f.lastSyncedScrollX = 0
	f.lastSyncedScrollY = y
	if sess := tab.Session(); sess != nil {
		f.syncSessionScroll(sess, frame.Point{Y: y})
	}
}

func (f *framePath) navigateTabNoHistory(rawURL string) {
	f.navigateTabNoHistoryTraverse(rawURL, 0, 0, history.TransitionOther, 0)
}

func (f *framePath) navigateTabNoHistoryTraverse(rawURL string, delta, base int, transition history.Transition, restoreScroll int32) {
	f.navigateTabNoHistoryTraverseRequest(rawURL, delta, base, transition, restoreScroll, navRequest{})
}

func (f *framePath) navigateTabNoHistoryTraverseRequest(rawURL string, delta, base int, transition history.Transition, restoreScroll int32, req navRequest) {
	f.navigateTabNoHistoryTraverseRequestWithTrust(rawURL, delta, base, transition, restoreScroll, req, trustedNavigation)
}

func (f *framePath) navigateTabNoHistoryTraverseRequestWithTrust(rawURL string, delta, base int, transition history.Transition, restoreScroll int32, req navRequest, trust navigationTrust) {
	f.navigateTabNoHistoryTraverseRequestWithTrustMode(rawURL, delta, base, transition, restoreScroll, req, trust, false)
}

func (f *framePath) navigateTabNoHistoryTraverseRequestWithTrustMode(rawURL string, delta, base int, transition history.Transition, restoreScroll int32, req navRequest, trust navigationTrust, scriptNavigation bool, seeds ...historySeed) {
	tab := f.tabMgr.Active()
	if tab == nil {
		return
	}
	seed := historySeed{}
	var snapshotURLs []string
	var snapshotStates [][]byte
	var snapshotSame []bool
	var snapshotIndex int
	switch browser.SelectTraverseSeedSource(len(seeds) > 0, func() int {
		snapshotURLs, snapshotStates, snapshotSame, snapshotIndex = tab.History().Snapshot()
		return len(snapshotURLs)
	}) {
	case browser.TraverseSeedFirst:
		seed = seeds[0]
	case browser.TraverseSeedSnapshot:
		seed = historySeed{URLs: snapshotURLs, States: snapshotStates, SameDocument: snapshotSame, Index: snapshotIndex}
	}
	var navU string
	browser.ExecuteTraverseLaunch(browser.TraverseLaunchDeps{
		ResolveHandle: func() {
			seed.Window.Handle = js.WindowHandle(browser.ResolveSeedHandle(string(seed.Window.Handle), f.windowContexts != nil, func() string {
				return string(f.windowContexts.handleForTab(tab.ID()))
			}, func() string {
				return string(f.windowContexts.allocateRoot())
			}, func(handle string) {
				f.windowContexts.register(js.WindowHandle(handle), tab.ID(), seed.Window.Name)
			}))
		},
		ClearPrompt:  func() { f.clearTrustedNavigationPrompt(tab.ID()) },
		DropResubmit: func() { f.dropResubmit(tab.ID()) },
		CloseFind:    f.closeFind,
		CloseSuggestions: func() {
			browser.ExecuteTraverseCloseSuggestions(f.toolbar != nil, func() { f.toolbar.CloseSuggestions() })
		},
		Normalize: func() string {
			return normalizeAddress(rawURL, f.currentPreferences().SearchURLTemplate)
		},
		SetupNav: func() (context.Context, uint64) {
			tab.Nav.Mu.Lock()
			defer tab.Nav.Mu.Unlock()
			return browser.ExecuteNavSetup(browser.NavSetupDeps{
				CancelExisting: func() {
					if tab.Nav.Cancel != nil {
						tab.Nav.Cancel()
					}
				},
				NewContext: func() (context.Context, context.CancelFunc) {
					return context.WithCancel(f.navContext())
				},
				WithTrust: func(ctx context.Context) context.Context {
					return withNavigationTrust(ctx, trust)
				},
				WithSource: func(ctx context.Context) context.Context {
					return withNavigationSource(ctx, tab.URL())
				},
				WithTarget: func(ctx context.Context) context.Context {
					return withNavigationTarget(ctx, rawURL)
				},
				ScriptNavigation:     scriptNavigation,
				WithScriptNavigation: withScriptNavigation,
				ShieldsDisabled:      false,
				Finish: func(cancel context.CancelFunc) uint64 {
					tab.Nav.Cancel = cancel
					tab.Nav.Serial++
					tab.Nav.Loading = true
					return tab.Nav.Serial
				},
			})
		},
		MarkLoading: func() {
			browser.ExecuteTraverseNavMarkLoading(browser.TraverseNavMarkLoadingDeps{
				HasToolbar:        f.toolbar != nil,
				SetTabLoading:     func() { tab.SetLoading(true) },
				ClearTabError:     func() { tab.SetError("") },
				SetToolbarLoading: func() { f.toolbar.SetLoading(true) },
				Publish:           func() { f.publishAccessibility() },
			})
		},
		ClientForTab: func() net.HTTP { return f.clientForTab(tab) },
		Track: func() func() {
			f.navWg.Add(1)
			return f.navWg.Done
		},
		Load: func(ctx context.Context, client net.HTTP, url string) browser.NavLoadResult {
			navU = url
			layer, _, bgColor, sess, finalURL, err := f.loadDocumentCtxWithHistory(ctx, client, url, f.contentWidth(), f.contentHeight(), float32(f.config.dpr), f.downloadDirectory(), true, true, tab.ID(), seed, req)
			return browser.NavLoadResult{Layer: layer, BGColor: bgColor, Session: sess, FinalURL: finalURL, Err: err}
		},
		ClassifyError: classifyNavLoadError,
		SendResult: func(fields browser.NavResultFields) {
			res := navResult{tabID: tab.ID(), serial: fields.Serial, url: fields.URL, noHistory: true, traverse: delta, traverseBase: base, traverseScroll: restoreScroll, transition: transition, request: req, requestedURL: navU, historySeed: seed}
			res.downloadPath = fields.DownloadPath
			res.downloadPaused = fields.DownloadPaused
			res.err = fields.Err
			res.layer, res.bgColor = fields.Layer, fields.BGColor
			if sess, ok := fields.Session.(*engine.Session); ok {
				res.session = sess
			}
			f.navResults <- res
		},
	})
}

func (f *framePath) handleScriptNavigation(tab *tabs.Tab, request js.NavigationRequest) {
	if tab == nil {
		return
	}
	browser.ExecuteScriptNavigation(browser.ClassifyScriptNavigation(request, tab.URL()), browser.ScriptNavigationExecDeps{
		SameDocument:   func() { f.applySameDocumentScriptNavigation(tab, request) },
		Assign:         func() { f.navigateScriptTabRequest(request.URL, false) },
		Replace:        func() { f.navigateScriptTabRequest(request.URL, true) },
		HistoryPush:    func() { f.applyHistoryStateNavigation(tab, request) },
		HistoryReplace: func() { f.applyHistoryStateNavigation(tab, request) },
		Traverse:       func() { f.traverseTab(request.Delta) },
		Reload:         func() { f.reloadTabForScript() },
		OpenWindow:     func() { f.openWindowForScript(tab, request) },
		CloseWindow: func() {
			if f.windowContexts != nil {
				f.closeTab(f.windowContexts.tabIDForHandle(request.TargetHandle))
			}
		},
		FocusWindow: func() {
			if f.windowContexts != nil {
				if id := f.windowContexts.tabIDForHandle(request.TargetHandle); id != 0 {
					f.switchTab(id)
				}
			}
		},
	})
}

func (f *framePath) openWindowForScript(source *tabs.Tab, request js.NavigationRequest) {
	name := browser.ScriptPopupName(request.Target)
	seed := windowSeed{Handle: request.TargetHandle, Name: name}
	trust := f.navigationTrustForTarget(source, request.URL)
	browser.ExecuteOpenWindowForScript(browser.OpenWindowDeps{
		NoTabMgr:          f.tabMgr == nil,
		EmptyURL:          request.URL == "",
		ValidPopupURL:     browser.ValidScriptPopupURL(request.URL),
		RequestURL:        request.URL,
		Target:            request.Target,
		SeedHandle:        string(seed.Handle),
		HasWindowContexts: f.windowContexts != nil,
		AllocateRoot: func() string {
			return string(f.windowContexts.allocateRoot())
		},
		SetSeedHandle: func(handle string) {
			seed.Handle = js.WindowHandle(handle)
		},
		OpenerOrigin: func() string {
			sess := source.Session()
			apply, handle, name, origin := browser.ExecuteScriptPopupOpener(sess != nil, request.NoOpener, func() (js.WindowHandle, string, string) {
				return sess.WindowHandle(), sess.WindowName(), sess.WindowOrigin()
			})
			if apply {
				seed.OpenerHandle = handle
				seed.OpenerName = name
			}
			return origin
		},
		SourceURL: func() string { return source.URL() },
		ApplyOrigin: func(origin string) {
			seed.Origin = origin
			seed.Blank = browser.IsAboutBlankURL(request.URL)
		},
		FindNamed: func(n string) any {
			if t := f.findNamedTab(n); t != nil {
				return t
			}
			return nil
		},
		SwitchTo: func(tabAny any) { f.switchTab(tabAny.(*tabs.Tab).ID()) },
		RegisterAlias: func(existingAny any) {
			existing := existingAny.(*tabs.Tab)
			browser.ExecuteRegisterAlias(func() js.WindowHandle {
				return f.windowContexts.handleForTab(existing.ID())
			}, func() {
				f.windowContexts.register(seed.Handle, existing.ID(), name)
			}, func(oldHandle js.WindowHandle) {
				f.windowContexts.aliasHandle(oldHandle, seed.Handle)
			})
		},
		Navigate: func() {
			f.navigateTabRequestWithTrustAndHistoryMode(request.URL, history.TransitionLink, navRequest{}, trust, false, false, seed)
		},
		NewTab: func() { f.newTab() },
		ActiveTab: func() any {
			if active := f.tabMgr.Active(); active != nil {
				return active
			}
			return nil
		},
		CurrentSource: func() any { return source },
		SameTab:       func(a, b any) bool { return a == b },
		SetName:       func(tabAny any, n string) { tabAny.(*tabs.Tab).SetName(n) },
		RegisterNew: func(tabAny any) {
			f.windowContexts.register(seed.Handle, tabAny.(*tabs.Tab).ID(), name)
		},
		NoOpener: request.NoOpener,
	})
}

func (f *framePath) applyHistoryStateNavigation(tab *tabs.Tab, request js.NavigationRequest) {
	scroll := f.currentHistoryScroll(tab)
	tab.History().SetCurrentScroll(scroll)
	if request.Kind == js.NavigationHistoryPush {
		tab.History().PushState(request.URL, navRequest{}, request.State, scroll, true)
	} else {
		tab.History().ReplaceCurrentState(request.URL, navRequest{}, request.State, true)
	}
	tab.SetURL(request.URL)
	urls, _, _, index := tab.History().Snapshot()
	if sess := tab.Session(); sess != nil {
		sess.ApplyHistoryEntry(request.URL, request.State, index, len(urls), 0)
	}
	if f.tabMgr.Active() == tab {
		f.syncTabToToolbar()
		f.publishAccessibility()
	}
	f.saveActiveSession()
}

func (f *framePath) applySameDocumentScriptNavigation(tab *tabs.Tab, request js.NavigationRequest) {
	tab.SetURL(request.URL)
	if request.Kind == js.NavigationReplace {
		tab.History().ReplaceCurrentRequest(request.URL, toolbar.Request{})
	} else {
		tab.History().Push(request.URL)
	}
	if f.tabMgr.Active() == tab {
		f.syncTabToToolbar()
		f.scrollToAnchor(tab, request.URL)
		f.repaintTab(tab, frame.Rect{})
		f.publishAccessibility()
	}
	f.saveActiveSession()
}

func (f *framePath) reloadTab() {
	f.reloadTabWithTrust(trustedNavigation)
}

func (f *framePath) reloadTabWithTrust(trust navigationTrust) {
	f.reloadTabWithTrustMode(trust, false)
}

func (f *framePath) reloadTabForScript() {
	f.reloadTabWithTrustMode(untrustedNavigation, true)
}

func (f *framePath) reloadTabWithTrustMode(trust navigationTrust, scriptNavigation bool) {
	tab := f.tabMgr.Active()
	var req toolbar.Request
	browser.ExecuteReloadTab(browser.ReloadTabDeps{
		HasActiveTab: func() bool { return tab != nil },
		ActiveURL:    func() string { return tab.URL() },
		CurrentRequest: func() (string, bool, bool) {
			current, r, ok := tab.History().CurrentRequest()
			if ok {
				req = r
			}
			return current, r.IsPost(), ok
		},
		PromptResubmit: func(url string) bool {
			return f.promptResubmit(tab, url, req, 0, 0, history.TransitionReload, 0)
		},
		Navigate: func(url string) {
			f.navigateTabNoHistoryTraverseRequestWithTrustMode(url, 0, 0, history.TransitionReload, 0, navRequest{}, trust, scriptNavigation)
		},
	})
}

func (f *framePath) stopTab() {
	var tab *tabs.Tab
	if f.tabMgr != nil {
		tab = f.tabMgr.Active()
	}
	browser.ExecuteStopTab(browser.StopTabDeps{
		HasTabMgr:    f.tabMgr != nil,
		HasActiveTab: func() bool { return tab != nil },
		LockNav: func() func() {
			tab.Nav.Mu.Lock()
			return tab.Nav.Mu.Unlock
		},
		NavLoading: func() bool { return tab.Nav.Loading },
		TakeCancel: func() func() {
			cancel := tab.Nav.Cancel
			tab.Nav.Cancel = nil
			tab.Nav.Serial++
			tab.Nav.Loading = false
			return cancel
		},
		Cancel: func(cancel func()) {
			if cancel != nil {
				cancel()
			}
		},
		SetLoading: func() { tab.SetLoading(false) },
		SetError:   func(msg string) { tab.SetError(msg) },
		SyncIfActive: func() {
			if f.tabMgr.Active() == tab {
				f.syncTabToToolbar()
			}
		},
	})
}

func (f *framePath) scrollToAnchor(tab *tabs.Tab, href string) {
	sess := tab.Session()
	if sess == nil {
		return
	}

	fragment := browser.AnchorFragment(href)
	if fragment == "" {
		return
	}

	targetY := sess.ScrollToID(fragment)
	if targetY > 0 {
		tab.SetScrollY(int32(targetY))
		f.sched.SetViewport(frame.Viewport{
			Offset: frame.Point{X: 0, Y: int32(targetY)},
			Size:   f.devSize(),
		})
	}
}

func (f *framePath) applySessionState(st session.State) {
	tabsList := f.tabMgr.Tabs()
	if len(tabsList) == 0 || len(st.Tabs) == 0 {
		return
	}
	applyTabState(tabsList[0], st.Tabs[0])
	for _, ts := range st.Tabs[1:] {
		applyTabState(f.tabMgr.NewTab(), ts)
	}
	if st.Active > 0 {
		restored := f.tabMgr.Tabs()
		if st.Active < len(restored) {
			f.tabMgr.SwitchTo(restored[st.Active].ID())
		}
	}
	if active := f.tabMgr.Active(); active != nil && active.URL() != "" {
		f.restoredActiveURL = active.URL()
		f.markRestoredScroll(active)
	}
}

func applyTabState(t *tabs.Tab, ts session.TabState) {
	t.SetURL(ts.URL)
	t.SetTitle(ts.Title)
	t.SetHistory(toolbar.RestoreHistoryWithStates(ts.History, ts.HistoryStates, ts.HistorySameDocument, ts.HistoryIndex))
	t.SetScrollY(int32(ts.ScrollY))
	if t.Title() == "" {
		t.SetTitle("New Tab")
	}
}

func (f *framePath) markRestoredScroll(tab *tabs.Tab) {
	if tab == nil {
		return
	}
	f.restoredScrollTabID = tab.ID()
	f.restoredScrollY = tab.ScrollY()
}

func (f *framePath) restoreMarkedScroll(tab *tabs.Tab) {
	if f.restoredScrollTabID == 0 || f.restoredScrollTabID != tab.ID() {
		return
	}
	f.restoredScrollTabID = 0
	if f.restoredScrollY == 0 {
		return
	}
	tab.SetScrollY(f.restoredScrollY)
	f.sched.SetViewport(frame.Viewport{
		Offset: frame.Point{Y: f.restoredScrollY},
		Size:   f.devSize(),
	})
	f.restoredScrollY = 0
}

func snapshotSessionTabs(f *framePath) []browser.SessionTabSnapshot {
	tabs := f.tabMgr.Tabs()
	snaps := make([]browser.SessionTabSnapshot, 0, len(tabs))
	for _, tab := range tabs {
		entries, states, sameDocument, idx := tab.History().Snapshot()
		snaps = append(snaps, browser.SessionTabSnapshot{
			ID:                  tab.ID(),
			Incognito:           tab.Incognito(),
			URL:                 tab.URL(),
			Title:               tab.Title(),
			History:             entries,
			HistoryStates:       states,
			HistorySameDocument: sameDocument,
			HistoryIndex:        idx,
			ScrollX:             int(f.sched.Viewport().Offset.X),
			ScrollY:             int(tab.ScrollY()),
		})
	}
	return snaps
}

func sessionState(f *framePath) session.State {
	activeTab := f.tabMgr.Active()
	var activeID uint64
	if activeTab != nil {
		activeID = activeTab.ID()
	}
	return browser.BuildSessionState(snapshotSessionTabs(f), activeID, activeTab != nil)
}

const defaultSessionSnapshotEvery = 30 * time.Second

func (f *framePath) crashedSessionState() *session.State {
	if f == nil {
		return nil
	}
	f.crashedMu.RLock()
	defer f.crashedMu.RUnlock()
	return f.crashedSession
}

func (f *framePath) setCrashedSession(st *session.State) {
	f.crashedMu.Lock()
	defer f.crashedMu.Unlock()
	f.crashedSession = st
}

func (f *framePath) runSessionSnapshots(ctx context.Context) {
	if f == nil || ctx == nil || f.config.private || f.config.paced() || f.config.sessionActiveFile == "" || f.sessionDisabled.Load() {
		return
	}
	every := f.sessionSnapshotEvery
	if every <= 0 {
		every = defaultSessionSnapshotEvery
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			f.saveActiveSession()
		}
	}
}

func (f *framePath) saveActiveSession() {
	if f == nil || !browser.ShouldSaveActiveSession(f.config.private, f.config.paced(), f.config.sessionActiveFile != "", f.sessionDisabled.Load()) {
		return
	}
	f.sessionMu.Lock()
	defer f.sessionMu.Unlock()
	if f.sessionDisabled.Load() {
		return
	}
	if f.crashedSessionState() != nil {
		return
	}
	if f.tabMgr == nil {
		return
	}
	st := sessionState(f)
	firstURL := ""
	if len(st.Tabs) > 0 {
		firstURL = st.Tabs[0].URL
	}
	if browser.ShouldSkipSessionSave(false, len(st.Tabs), firstURL) {
		return
	}
	_ = session.Save(f.config.sessionActiveFile, st)
}

func (f *framePath) restoreCrashedSession(st session.State) {
	browser.ExecuteRestoreCrashedSession(browser.RestoreCrashedSessionDeps{
		HasSavedTabs: len(st.Tabs) != 0,
		HasTabMgr:    f.tabMgr != nil,
		SingleRestoreTab: func() bool {
			tabsList := f.tabMgr.Tabs()
			return len(tabsList) == 1 && browser.IsRestoreURL(tabsList[0].URL())
		},
		ApplySessionState: func() { f.applySessionState(st) },
		RestoreTabs: func() {
			for _, ts := range st.Tabs {
				t := f.tabMgr.NewTab()
				applyTabState(t, ts)
			}
			all := f.tabMgr.Tabs()
			if idx, ok := browser.RestoredActiveIndex(len(all), len(st.Tabs), st.Active); ok {
				f.tabMgr.SwitchTo(all[idx].ID())
			}
		},
		ActiveURL: func() string {
			if active := f.tabMgr.Active(); active != nil {
				return active.URL()
			}
			return ""
		},
		MarkRestoredScroll: func() { f.markRestoredScroll(f.tabMgr.Active()) },
		NavigateActive: func() {
			if active := f.tabMgr.Active(); active != nil {
				f.navigateTab(active.URL())
			}
		},
		Save: func() { f.saveActiveSession() },
	})
}

const maxTabTitleRunes = 160

func documentTitle(sess *engine.Session) string {
	if sess == nil {
		return ""
	}
	return browser.DocumentTitle(sess.Doc)
}

func findManifestLink(root *dom.Node, baseURL string) string {
	return browser.FindManifestLink(root, baseURL)
}

func layerBottomY1(layer *frame.Layer) int32 {
	if layer == nil {
		return 0
	}
	return layer.Bounds.Y1
}

func (f *framePath) broadcastHubFor(client net.HTTP) *js.BroadcastHub {
	return browser.BroadcastHubFor(client == f.privateClient, f.broadcastHub, f.incognitoBroadcastHub)
}
