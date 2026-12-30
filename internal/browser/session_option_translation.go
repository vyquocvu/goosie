package browser

import (
	"context"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/userscript"
)

type SessionOptionTranslationDeps struct {
	Append                      func(option any)
	Metrics                     func() any
	ViewportH                   func(h float32) any
	DevicePixelRatio            func(dpr float32) any
	LinkedCSS                   func(url string, linker func(base, href string) (string, error)) any
	Scripts                     func(url string, fetcher func(base, url string) ([]byte, error)) any
	ScriptFetchContext          func(f func(dynamic bool, base, url string) ([]byte, error)) any
	IFrameDocumentLoader        func(loader func(base, source string) (*dom.Document, error)) any
	IFrameFormSubmitter         func(submitter func(base, target, contentType string, body []byte) (*dom.Document, error)) any
	JSRuntime                   func(rt any) any
	DarkMode                    func(dark bool) any
	HighContrast                func(highContrast bool) any
	Invalidation                func() any
	Images                      func(deferred bool, url string, fetcher func(base, url string) ([]byte, error)) any
	GeneratedContentImagePolicy func(policy func(source string) bool) any
	Fonts                       func(deferred bool, url string, fetcher func(base, url string) (FontData, error)) any
	UserScripts                 func(scripts []*userscript.Script) any
	Media                       func(backend any, guarded func(ctx context.Context, source string) (MediaData, error), url string) any
	DocumentEncoding            func(encoding string) any
	DocumentTree                func(doc *dom.Document) any
}

func TranslateSessionOptions(spec SessionOptionSpec, deps SessionOptionTranslationDeps) {
	AssembleSessionOptionKinds(spec, func(kind SessionOptionKind) {
		switch kind {
		case SessionOptionMetrics:
			deps.Append(deps.Metrics())
		case SessionOptionViewportH:
			deps.Append(deps.ViewportH(spec.Base.ViewportH))
		case SessionOptionDevicePixelRatio:
			deps.Append(deps.DevicePixelRatio(spec.Base.DevicePixelRatio))
		case SessionOptionLinkedCSS:
			deps.Append(deps.LinkedCSS(spec.URL, spec.Linker))
		case SessionOptionScripts:
			deps.Append(deps.Scripts(spec.URL, spec.ScriptFetcher))
		case SessionOptionScriptFetchContext:
			deps.Append(deps.ScriptFetchContext(spec.ScriptFetchContext))
		case SessionOptionIFrameDocumentLoader:
			deps.Append(deps.IFrameDocumentLoader(spec.IFrameLoader))
		case SessionOptionIFrameFormSubmitter:
			deps.Append(deps.IFrameFormSubmitter(spec.IFrameFormSubmitter))
		case SessionOptionJSRuntime:
			deps.Append(deps.JSRuntime(spec.JSRuntime))
		case SessionOptionDarkMode:
			deps.Append(deps.DarkMode(spec.Base.DarkMode))
		case SessionOptionHighContrast:
			deps.Append(deps.HighContrast(spec.Base.HighContrast))
		case SessionOptionInvalidation:
			deps.Append(deps.Invalidation())
		case SessionOptionImages:
			deps.Append(deps.Images(spec.Plan.ImageOptionKind == DeferredOptionDeferred, spec.URL, spec.ImageFetcher))
		case SessionOptionGeneratedContentImagePolicy:
			deps.Append(deps.GeneratedContentImagePolicy(spec.GeneratedImagePolicy))
		case SessionOptionFonts:
			deps.Append(deps.Fonts(spec.Plan.FontOptionKind == DeferredOptionDeferred, spec.URL, spec.FontFetcher))
		case SessionOptionUserScripts:
			deps.Append(deps.UserScripts(spec.MatchedScripts))
		case SessionOptionMedia:
			deps.Append(deps.Media(spec.MediaBackend, spec.GuardedMedia, spec.URL))
		case SessionOptionDocumentEncoding:
			deps.Append(deps.DocumentEncoding(spec.DocumentEncoding))
		case SessionOptionDocumentTree:
			deps.Append(deps.DocumentTree(spec.XMLDocument))
		}
	})
}
