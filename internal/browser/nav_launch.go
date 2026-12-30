package browser

import (
	"context"
	"strings"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/history"
	"github.com/vyquocvu/goosie/internal/net"
)

type NavLoadResult struct {
	Layer    *frame.Layer
	BGColor  frame.Color
	Session  any
	FinalURL string
	Err      error
}

type NavResultFields struct {
	URL            string
	DownloadPath   string
	DownloadPaused bool
	Err            error
	Layer          *frame.Layer
	BGColor        frame.Color
	Session        any
	Serial         uint64
}

type NavLaunchDeps struct {
	HasWindowContexts bool
	HandleForTab      func() string
	AllocateRoot      func() string
	Register          func(handle string)
	TryResubmit       func() bool
	ClearPrompt       func()
	SaveCurrentScroll func()
	DropResubmit      func()
	CloseFindIfActive func()
	CloseSuggestions  func()
	Normalize         func(rawURL string) string
	SetupNav          func() (context.Context, uint64)
	MarkLoading       func()
	ClientForTab      func(blank bool) net.HTTP
	Track             func() func()
	Load              func(ctx context.Context, client net.HTTP, url string) NavLoadResult
	ClassifyError     func(err error) (downloadPath string, paused bool, remaining error)
	SendResult        func(fields NavResultFields)
}

func NormalizeNavURL(rawURL string, blank bool, normalize func(string) string) string {
	if blank {
		return strings.TrimSpace(rawURL)
	}
	return normalize(rawURL)
}

func AssembleNavResultFields(baseURL string, out NavLoadResult, serial uint64, classify func(err error) (string, bool, error)) NavResultFields {
	url := baseURL
	if out.FinalURL != "" {
		url = out.FinalURL
	}
	path, paused, remaining := classify(out.Err)
	return NavResultFields{
		URL:            url,
		DownloadPath:   path,
		DownloadPaused: paused,
		Err:            remaining,
		Layer:          out.Layer,
		BGColor:        out.BGColor,
		Session:        out.Session,
		Serial:         serial,
	}
}

func ResolveSeedHandle(handle string, hasContexts bool, handleForTab func() string, allocateRoot func() string, register func(string)) string {
	if !hasContexts {
		return handle
	}
	if handle == "" {
		handle = handleForTab()
	}
	if handle == "" {
		handle = allocateRoot()
	}
	register(handle)
	return handle
}

func LaunchNavLoad(track func() func(), serial uint64, baseURL string, load func() NavLoadResult, classify func(err error) (string, bool, error), send func(NavResultFields)) {
	done := track()
	go func() {
		defer done()
		out := load()
		send(AssembleNavResultFields(baseURL, out, serial, classify))
	}()
}

func ExecuteNavigateLaunch(rawURL string, seedHandle string, seedBlank bool, deps NavLaunchDeps) {
	ResolveSeedHandle(seedHandle, deps.HasWindowContexts, deps.HandleForTab, deps.AllocateRoot, deps.Register)
	if deps.TryResubmit() {
		return
	}
	deps.ClearPrompt()
	deps.SaveCurrentScroll()
	deps.DropResubmit()
	deps.CloseFindIfActive()
	deps.CloseSuggestions()
	u := NormalizeNavURL(rawURL, seedBlank, deps.Normalize)
	ctx, serial := deps.SetupNav()
	deps.MarkLoading()
	client := deps.ClientForTab(seedBlank)
	LaunchNavLoad(deps.Track, serial, u, func() NavLoadResult {
		return deps.Load(ctx, client, u)
	}, deps.ClassifyError, deps.SendResult)
}

type TraverseLaunchDeps struct {
	ResolveHandle    func()
	ClearPrompt      func()
	DropResubmit     func()
	CloseFind        func()
	CloseSuggestions func()
	Normalize        func() string
	SetupNav         func() (context.Context, uint64)
	MarkLoading      func()
	ClientForTab     func() net.HTTP
	Track            func() func()
	Load             func(ctx context.Context, client net.HTTP, url string) NavLoadResult
	ClassifyError    func(err error) (downloadPath string, paused bool, remaining error)
	SendResult       func(fields NavResultFields)
}

func ExecuteTraverseLaunch(deps TraverseLaunchDeps) {
	deps.ResolveHandle()
	deps.ClearPrompt()
	deps.DropResubmit()
	deps.CloseFind()
	deps.CloseSuggestions()
	u := deps.Normalize()
	ctx, serial := deps.SetupNav()
	deps.MarkLoading()
	client := deps.ClientForTab()
	LaunchNavLoad(deps.Track, serial, u, func() NavLoadResult {
		return deps.Load(ctx, client, u)
	}, deps.ClassifyError, deps.SendResult)
}

type NavLaunchParams struct {
	Transition       history.Transition
	Trust            NavigationTrust
	ReplaceHistory   bool
	ScriptNavigation bool
}

func TypedNavParams() NavLaunchParams {
	return NavLaunchParams{Transition: history.TransitionTyped, Trust: TrustedNavigation}
}

func TransitionNavParams(transition history.Transition) NavLaunchParams {
	return NavLaunchParams{Transition: transition, Trust: TrustedNavigation}
}

func TransitionTrustNavParams(transition history.Transition, trust NavigationTrust) NavLaunchParams {
	return NavLaunchParams{Transition: transition, Trust: trust}
}

func ReplaceTrustNavParams(transition history.Transition, trust NavigationTrust) NavLaunchParams {
	return NavLaunchParams{Transition: transition, Trust: trust, ReplaceHistory: true}
}

func HistoryNavParams(transition history.Transition, trust NavigationTrust, replaceHistory bool) NavLaunchParams {
	return NavLaunchParams{Transition: transition, Trust: trust, ReplaceHistory: replaceHistory}
}

func ScriptNavParams(replaceHistory bool) NavLaunchParams {
	return NavLaunchParams{Transition: history.TransitionLink, Trust: UntrustedNavigation, ReplaceHistory: replaceHistory, ScriptNavigation: true}
}

type ReloadTabDeps struct {
	HasActiveTab   func() bool
	ActiveURL      func() string
	CurrentRequest func() (current string, isPost bool, ok bool)
	PromptResubmit func(url string) bool
	Navigate       func(url string)
}

func ExecuteReloadTab(deps ReloadTabDeps) {
	if !deps.HasActiveTab() {
		return
	}
	url := deps.ActiveURL()
	current, isPost, ok := deps.CurrentRequest()
	if ok && current != "" {
		url = current
	}
	if url == "" {
		return
	}
	if isPost && deps.PromptResubmit(url) {
		return
	}
	deps.Navigate(url)
}

type StopTabDeps struct {
	HasTabMgr    bool
	HasActiveTab func() bool
	LockNav      func() func()
	NavLoading   func() bool
	TakeCancel   func() func()
	Cancel       func(cancel func())
	SetLoading   func()
	SetError     func(msg string)
	SyncIfActive func()
}

func ExecuteStopTab(deps StopTabDeps) {
	if !deps.HasTabMgr {
		return
	}
	if !deps.HasActiveTab() {
		return
	}
	unlock := deps.LockNav()
	if !deps.NavLoading() {
		unlock()
		return
	}
	cancel := deps.TakeCancel()
	unlock()
	deps.Cancel(cancel)
	deps.SetLoading()
	deps.SetError("")
	deps.SyncIfActive()
}
