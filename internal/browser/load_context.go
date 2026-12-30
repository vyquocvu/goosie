package browser

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/net"
	"github.com/vyquocvu/goosie/internal/perms"
	"github.com/vyquocvu/goosie/internal/viewsource"
)

func WithCookiePolicyForManager(ctx context.Context, mgr *perms.Manager) context.Context {
	if mgr == nil {
		return ctx
	}
	return net.WithCookiePolicy(ctx, func(u *url.URL) bool {
		return mgr.IsAllowed(perms.NormalizeOrigin(u.String()), perms.PermissionCookies)
	})
}

func ViewSourceFetchURL(rawURL string) (string, bool) {
	targetURL, isViewSource := viewsource.IsViewSourceURL(rawURL)
	if isViewSource {
		return targetURL, true
	}
	return rawURL, false
}

type LoadHeadDeps struct {
	ValidateViewport func() error
	ContextErr       func() error
	AssignOpaqueID   func()
	WithCookiePolicy func()
	Now              func() time.Time
}

func ExecuteLoadHead(rawURL string, deps LoadHeadDeps) (string, bool, time.Time, error) {
	if err := deps.ValidateViewport(); err != nil {
		return "", false, time.Time{}, err
	}
	if err := deps.ContextErr(); err != nil {
		return "", false, time.Time{}, err
	}
	fetchURL, isViewSource := ViewSourceFetchURL(rawURL)
	deps.AssignOpaqueID()
	deps.WithCookiePolicy()
	return fetchURL, isViewSource, deps.Now(), nil
}

type LoadRouteKind uint8

const (
	LoadProceed LoadRouteKind = iota
	LoadProceedInternal
	LoadRenderInternal
)

func IsGoosieURL(u string) bool {
	return strings.HasPrefix(strings.ToLower(u), "goosie://")
}

func ResolveLoadRoute(u string, parsedTarget string, parsedOK bool) (LoadRouteKind, string) {
	if !IsGoosieURL(u) {
		return LoadProceed, u
	}
	if !parsedOK {
		return LoadRenderInternal, u
	}
	return LoadProceedInternal, parsedTarget
}

type LoadContextSnapshot struct {
	Client                net.HTTP
	FallbackClient        net.HTTP
	PrivateClient         net.HTTP
	Storage               *js.OriginStorageRegistry
	IncognitoStorage      *js.OriginStorageRegistry
	BroadcastHub          *js.BroadcastHub
	IncognitoBroadcastHub *js.BroadcastHub
	OwnerTabID            uint64
	DarkMode              bool
	HighContrast          bool
}

type LoadContextPlan struct {
	Client       net.HTTP
	Storage      *js.OriginStorageRegistry
	BroadcastHub *js.BroadcastHub
	SessionID    string
	DarkMode     bool
	HighContrast bool
}

func AssembleLoadContextPlan(snap LoadContextSnapshot) LoadContextPlan {
	client := snap.Client
	if client == nil {
		client = snap.FallbackClient
	}
	isPrivate := snap.PrivateClient != nil && client == snap.PrivateClient
	return LoadContextPlan{
		Client:       client,
		Storage:      StorageRegistryFor(isPrivate, snap.Storage, snap.IncognitoStorage),
		BroadcastHub: BroadcastHubFor(isPrivate, snap.BroadcastHub, snap.IncognitoBroadcastHub),
		SessionID:    TabSessionID(snap.OwnerTabID),
		DarkMode:     snap.DarkMode,
		HighContrast: snap.HighContrast,
	}
}

func CookieStoreFor(client net.HTTP, cookiesAllowed bool) js.CookieStore {
	if client != nil && cookiesAllowed {
		return client.Jar()
	}
	return nil
}
