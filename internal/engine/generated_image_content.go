package engine

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
)

func WithGeneratedContentImagePolicy(allowed func(string) bool) Option {
	return func(s *Session) {
		s.generatedImageAllowed = allowed
	}
}

func (s *Session) appendGeneratedImageRefs(refs []imgRef, ps *style.ComputedStyle, seen map[string]bool) []imgRef {
	if !strings.Contains(strings.ToLower(ps.ContentRaw), "url(") {
		return refs
	}
	parts, ok := style.ParseGeneratedImageContent(ps.ContentRaw)
	if !ok {
		return refs
	}
	for _, part := range parts {
		raw := part.URL
		if raw == "" || seen[raw] || len(refs) >= maxLoadedImages {
			continue
		}
		seen[raw] = true
		abs := raw
		if !strings.HasPrefix(abs, "data:") {
			var resolved bool
			if abs, resolved = s.resolveImageURL(s.imgBase, raw); !resolved {
				continue
			}
		}
		if s.generatedImageAllowed != nil && !s.generatedImageAllowed(abs) {
			continue
		}
		refs = append(refs, imgRef{abs: abs, generated: raw})
	}
	return refs
}

func (s *Session) buildLayoutWithGeneratedImages(styles map[dom.NodeID]*style.ComputedStyle) *layout.Arena {
	s.imgMu.Lock()
	defer s.imgMu.Unlock()
	hint := 0
	if s.Arena != nil {
		hint = len(s.Arena.Objects)
	}
	return layout.BuildIntoArena(s.takeSpareArena(), s.Doc, styles, s.PseudoStyles, s.generatedImages, hint)
}
