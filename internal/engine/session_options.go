package engine

import (
	"fmt"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/userscript"
)

type CSSLinker func(base, href string) (string, error)

type IFrameDocumentLoader func(base, src string) (*dom.Document, error)

type IFrameFormSubmitter func(base, target, contentType string, body []byte) (*dom.Document, error)

type ImageFetcher func(base, url string) ([]byte, error)

type FontResult struct {
	Data    []byte
	Headers map[string]string
}

type FontFetcher func(base, url string) (FontResult, error)

type FontRegistry interface {
	Register(data []byte) (uint16, error)
}

type Option func(*Session)

func WithMetrics(m layout.Metrics) Option {
	return func(s *Session) {
		if isNilMetrics(m) {
			s.metrics = nil
			return
		}
		s.metrics = m
	}
}

func WithViewportH(h float32) Option {
	return func(s *Session) {
		if finite(float64(h)) && h > 0 {
			s.viewportH = h
		}
	}
}

func WithDevicePixelRatio(dpr float32) Option {
	return func(s *Session) {
		if validateScale(float64(dpr)) == nil {
			s.dpr = dpr
		}
	}
}

func validateDocumentTreeLimits(doc *dom.Document, limits dom.ParseLimits) error {
	if doc == nil {
		return fmt.Errorf("pre-parsed document is nil")
	}
	nodes, attributes, attributeBytes := 0, 0, 0
	var visit func(*dom.Node, int) error
	visit = func(node *dom.Node, depth int) error {
		if node == nil {
			return nil
		}
		nodes++
		if nodes > limits.Nodes {
			return fmt.Errorf("document node limit exceeded (%d)", limits.Nodes)
		}
		if depth > limits.Depth {
			return fmt.Errorf("document tree depth limit exceeded (%d)", limits.Depth)
		}
		attributes += len(node.Attr)
		for _, attr := range node.Attr {
			attributeBytes += len(attr.Name) + len(attr.Value)
		}
		if attributes > limits.Attributes {
			return fmt.Errorf("document attribute limit exceeded (%d)", limits.Attributes)
		}
		if attributeBytes > limits.AttributeBytes {
			return fmt.Errorf("document attribute byte limit exceeded (%d)", limits.AttributeBytes)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if err := visit(child, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return visit(&doc.Node, 0)
}

func WithLinkedCSS(base string, fetch CSSLinker) Option {
	return func(s *Session) {
		s.linkBase = base
		s.linker = fetch
		if base != "" {
			s.documentURL = base
		}
	}
}

func WithImages(base string, fetch ImageFetcher) Option {
	return func(s *Session) {
		s.imgBase = base
		s.imgFetch = fetch
		if base != "" {
			s.documentURL = base
		}
	}
}

func WithDeferredImages(base string, fetch ImageFetcher) Option {
	return func(s *Session) {
		s.imgBase = base
		s.imgFetch = fetch
		s.deferImages = true
		if base != "" {
			s.documentURL = base
		}
	}
}

func WithCustomFontLoading(base string, fetch FontFetcher, reg FontRegistry) Option {
	return func(s *Session) {
		s.fontBase = base
		s.fontFetch = fetch
		s.fontReg = reg
		if base != "" {
			s.documentURL = base
		}
	}
}

func WithDeferredCustomFontLoading(base string, fetch FontFetcher, reg FontRegistry) Option {
	return func(s *Session) {
		s.fontBase = base
		s.fontFetch = fetch
		s.fontReg = reg
		s.deferFonts = true
		if base != "" {
			s.documentURL = base
		}
	}
}

func WithScripts(base string, fetch ScriptFetcher) Option {
	return func(s *Session) {
		s.scriptBase = base
		s.scriptFetch = fetch
		if base != "" {
			s.documentURL = base
		}
	}
}

func WithScriptFetchContext(fetch ContextScriptFetcher) Option {
	return func(s *Session) { s.scriptFetchContext = fetch }
}

func WithModuleFetcher(fetch ModuleFetcher) Option {
	return func(s *Session) { s.moduleFetch = fetch }
}

func WithIFrameDocumentLoader(loader IFrameDocumentLoader) Option {
	return func(s *Session) {
		if loader == nil {
			s.iframeLoader = nil
			return
		}
		s.iframeLoader = func(base, src string) (*dom.Document, error) {
			if abs, mixed := mixedContentURL(base, src); mixed {
				s.reportMixed(MixedContentIFrame, abs)
				return nil, errMixedContentBlocked
			}
			return loader(base, src)
		}
	}
}

func WithIFrameFormSubmitter(submit IFrameFormSubmitter) Option {
	return func(s *Session) { s.iframeFormSubmit = submit }
}

func WithContentLanguage(value string) Option {
	return func(s *Session) { s.contentLanguage = value }
}

func WithDocumentEncoding(label string) Option {
	return func(s *Session) { s.documentEncoding = documentEncodingLabel(label) }
}

func documentEncodingLabel(label string) string {
	if normalized := NormalizeDocumentEncoding(label); normalized != "" {
		return normalized
	}
	if strings.EqualFold(label, "utf-8") {
		return "UTF-8"
	}
	if strings.HasPrefix(strings.ToLower(label), "iso-8859-") {
		return strings.ToUpper(label)
	}
	return label
}

func WithJS(rt *js.Runtime) Option {
	return func(s *Session) { s.jsRT = rt }
}

func WithDocumentTree(doc *dom.Document) Option {
	return func(s *Session) { s.providedDoc = doc }
}

func WithInvalidation(inv *Invalidation) Option {
	return func(s *Session) { s.inv = inv }
}

func WithDarkMode(enabled bool) Option {
	return func(s *Session) {
		s.darkMode = enabled
	}
}

func WithHighContrast(enabled bool) Option {
	return func(s *Session) {
		s.highContrast = enabled
	}
}

func WithUserScripts(scripts []*userscript.Script) Option {
	return func(s *Session) {
		s.userScripts = scripts
	}
}
