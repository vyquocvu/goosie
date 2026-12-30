package browser

import (
	"context"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/userscript"
)

type SessionOptionSpecDeps struct {
	Base                 SessionBaseValues
	URL                  string
	Linker               func(base, href string) (string, error)
	ScriptFetcher        func(base, url string) ([]byte, error)
	ScriptFetchContext   func(dynamic bool, base, url string) ([]byte, error)
	IFrameLoader         func(base, source string) (*dom.Document, error)
	IFrameFormSubmitter  func(base, target, contentType string, body []byte) (*dom.Document, error)
	JSRuntime            any
	GeneratedImagePolicy func(source string) bool
	ImageFetcher         func(base, url string) ([]byte, error)
	FontFetcher          func(base, url string) (FontData, error)
	MatchedScripts       []*userscript.Script
	MediaBackend         any
	GuardedMedia         func(ctx context.Context, source string) (MediaData, error)
	DocumentEncoding     string
	XMLDocument          *dom.Document
	Snapshot             SessionAssemblySnapshot
}

type SessionOptionSpec struct {
	Base                 SessionBaseValues
	URL                  string
	Linker               func(base, href string) (string, error)
	ScriptFetcher        func(base, url string) ([]byte, error)
	ScriptFetchContext   func(dynamic bool, base, url string) ([]byte, error)
	IFrameLoader         func(base, source string) (*dom.Document, error)
	IFrameFormSubmitter  func(base, target, contentType string, body []byte) (*dom.Document, error)
	JSRuntime            any
	GeneratedImagePolicy func(source string) bool
	ImageFetcher         func(base, url string) ([]byte, error)
	FontFetcher          func(base, url string) (FontData, error)
	MatchedScripts       []*userscript.Script
	MediaBackend         any
	GuardedMedia         func(ctx context.Context, source string) (MediaData, error)
	DocumentEncoding     string
	XMLDocument          *dom.Document
	Plan                 SessionAssemblyPlan
}

func BuildSessionOptionSpec(deps SessionOptionSpecDeps) SessionOptionSpec {
	return SessionOptionSpec{
		Base:                 deps.Base,
		URL:                  deps.URL,
		Linker:               deps.Linker,
		ScriptFetcher:        deps.ScriptFetcher,
		ScriptFetchContext:   deps.ScriptFetchContext,
		IFrameLoader:         deps.IFrameLoader,
		IFrameFormSubmitter:  deps.IFrameFormSubmitter,
		JSRuntime:            deps.JSRuntime,
		GeneratedImagePolicy: deps.GeneratedImagePolicy,
		ImageFetcher:         deps.ImageFetcher,
		FontFetcher:          deps.FontFetcher,
		MatchedScripts:       deps.MatchedScripts,
		MediaBackend:         deps.MediaBackend,
		GuardedMedia:         deps.GuardedMedia,
		DocumentEncoding:     deps.DocumentEncoding,
		XMLDocument:          deps.XMLDocument,
		Plan:                 PlanSessionAssembly(deps.Snapshot),
	}
}

type SessionOptionKind uint8

const (
	SessionOptionMetrics SessionOptionKind = iota
	SessionOptionViewportH
	SessionOptionDevicePixelRatio
	SessionOptionLinkedCSS
	SessionOptionScripts
	SessionOptionScriptFetchContext
	SessionOptionIFrameDocumentLoader
	SessionOptionIFrameFormSubmitter
	SessionOptionJSRuntime
	SessionOptionDarkMode
	SessionOptionHighContrast
	SessionOptionInvalidation
	SessionOptionImages
	SessionOptionGeneratedContentImagePolicy
	SessionOptionFonts
	SessionOptionUserScripts
	SessionOptionMedia
	SessionOptionDocumentEncoding
	SessionOptionDocumentTree
)

func AssembleSessionOptionKinds(spec SessionOptionSpec, apply func(kind SessionOptionKind)) {
	apply(SessionOptionMetrics)
	apply(SessionOptionViewportH)
	apply(SessionOptionDevicePixelRatio)
	apply(SessionOptionLinkedCSS)
	apply(SessionOptionScripts)
	apply(SessionOptionScriptFetchContext)
	apply(SessionOptionIFrameDocumentLoader)
	apply(SessionOptionIFrameFormSubmitter)
	apply(SessionOptionJSRuntime)
	apply(SessionOptionDarkMode)
	apply(SessionOptionHighContrast)
	apply(SessionOptionInvalidation)
	apply(SessionOptionImages)
	apply(SessionOptionGeneratedContentImagePolicy)
	apply(SessionOptionFonts)
	if spec.Plan.AttachUserScripts {
		apply(SessionOptionUserScripts)
	}
	if spec.Plan.AttachMedia {
		apply(SessionOptionMedia)
	}
	apply(SessionOptionDocumentEncoding)
	if spec.Plan.AppendXMLTree {
		apply(SessionOptionDocumentTree)
	}
}
