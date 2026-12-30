package browser

import (
	"time"

	"github.com/vyquocvu/goosie/internal/js"
)

type DocumentJSOptionsDeps struct {
	URL                      string
	Referrer                 string
	HistoryURLs              []string
	HistoryStates            [][]byte
	HistoryIndex             int
	BroadcastHub             *js.BroadcastHub
	HTTPClient               js.HTTPFetcher
	WorkerScriptFetcher      func(scriptURL string) ([]byte, error)
	WebSocketDialer          js.WebSocketDialer
	Cookies                  js.CookieStore
	Storage                  *js.OriginStorageRegistry
	ClipboardProvider        js.ClipboardProvider
	ClipboardPermissionState func(documentURL, name string) string
	SessionID                string
	WindowHandle             js.WindowHandle
	WindowName               string
	WindowOrigin             string
	WindowOpaqueID           string
	OpenerHandle             js.WindowHandle
	OpenerName               string
	DarkMode                 bool
	HighContrast             bool
	Timeout                  time.Duration
	CSP                      *js.CSPPolicy
	NavigationStart          time.Time
	StreamFetcher            js.StreamFetcher
	FontFaceLoader           func(family, source string, data []byte, descriptors map[string]string) error
}

func BuildDocumentJSOptions(deps DocumentJSOptionsDeps) js.Options {
	return js.Options{
		URL:                      deps.URL,
		Referrer:                 deps.Referrer,
		HistoryURLs:              deps.HistoryURLs,
		HistoryStates:            deps.HistoryStates,
		HistoryIndex:             deps.HistoryIndex,
		BroadcastHub:             deps.BroadcastHub,
		HTTPClient:               deps.HTTPClient,
		WorkerScriptFetcher:      deps.WorkerScriptFetcher,
		WebSocketDialer:          deps.WebSocketDialer,
		Cookies:                  deps.Cookies,
		Storage:                  deps.Storage,
		ClipboardProvider:        deps.ClipboardProvider,
		ClipboardPermissionState: deps.ClipboardPermissionState,
		SessionID:                deps.SessionID,
		WindowHandle:             deps.WindowHandle,
		WindowName:               deps.WindowName,
		WindowOrigin:             deps.WindowOrigin,
		WindowOpaqueID:           deps.WindowOpaqueID,
		OpenerHandle:             deps.OpenerHandle,
		OpenerName:               deps.OpenerName,
		DarkMode:                 deps.DarkMode,
		HighContrast:             deps.HighContrast,
		Timeout:                  deps.Timeout,
		CSP:                      deps.CSP,
		NavigationStart:          deps.NavigationStart,
		StreamFetcher:            deps.StreamFetcher,
		FontFaceLoader:           deps.FontFaceLoader,
	}
}
