package engine

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/js"
)

func (s *Session) admitCSSOMText(text string) error {
	budget := &cssBudget{}
	if err := budget.check(text, false); err != nil {
		return err
	}
	sheet := css.ParseWithOptions(text, s.mediaOptions())
	selectors, declarations := 0, 0
	for _, rule := range sheet.Rules {
		selectors += len(rule.Selectors)
		declarations += len(rule.Declarations)
	}
	if selectors > MaxCSSSelectors {
		return fmt.Errorf("CSS selector count limit exceeded (%d)", MaxCSSSelectors)
	}
	if declarations > MaxCSSDeclarations {
		return fmt.Errorf("CSS declaration limit exceeded (%d)", MaxCSSDeclarations)
	}
	stats, err := walkDocument(s.Doc, nil)
	if err != nil {
		return err
	}
	work := int64(0)
	for _, rule := range sheet.Rules {
		for _, declaration := range rule.Declarations {
			work += int64(1 + len(declaration.Property) + len(declaration.Value))
		}
		for _, selector := range rule.Selectors {
			cost, err := selectorCost(selector, stats.depth, stats.siblings)
			if err != nil {
				return err
			}
			work += cost * selectorFanOut(selector, stats)
		}
	}
	if work > MaxStyleWork {
		return fmt.Errorf("CSS style work limit exceeded (%d)", MaxStyleWork)
	}
	return nil
}

func (s *Session) collectCSSOMSheets(overlay js.CSSOMOverlay) ([]*css.Stylesheet, error) {
	domSeq := atomic.LoadUint64(&s.styleDOMSeq)
	var budget *cssBudget
	var stats documentStats
	if s.cssomStatsOK && s.cssomStatsDoc == s.Doc && s.cssomStatsSeq == domSeq {
		copied := s.cssomInlineBudgetCache
		budget = &copied
		stats = s.cssomStatsCache
	} else {
		budget = &cssBudget{}
		var err error
		stats, err = walkDocumentWithScratch(s.Doc, &s.cssomWalkScratch, func(n *dom.Node) error {
			for _, attribute := range n.Attr {
				if strings.EqualFold(attribute.Name, "style") {
					if err := budget.check(attribute.Value, true); err != nil {
						return err
					}
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		s.cssomStatsCache = stats
		s.cssomInlineBudgetCache = *budget
		s.cssomStatsSeq = domSeq
		s.cssomStatsDoc = s.Doc
		s.cssomStatsOK = true
	}
	all := make([]cssSource, 0, len(s.authorCSS)+len(overlay.Sheets)+8)
	for _, source := range s.authorCSS {
		all = append(all, cssSource{text: source})
	}
	seen := make(map[string]bool)
	deadline := time.Now().Add(CSSFetchBudget)
	linker := s.cssomCSSLinker(deadline)
	for _, sheet := range overlay.Sheets {
		if !sheet.Apply || sheet.Disabled || !css.MatchMediaWithOptions(sheet.Media, s.mediaOptions()) {
			continue
		}
		base := strings.TrimSpace(sheet.BaseURL)
		if base == "" {
			base = s.linkBase
		}
		if sheet.Linked {
			abs, resolved := resolveSubresourceURL(s.linkBase, base)
			if !resolved && strings.HasPrefix(strings.ToLower(base), "data:") && strings.TrimSpace(sheet.Text) != "" {
				abs, resolved = base, true
				sheet.Overlay = true
			}
			if !resolved {
				if bad, mixed := mixedContentURL(s.linkBase, base); mixed {
					s.reportMixed(MixedContentStylesheet, bad)
				}
				continue
			}
			if !seen[abs] {
				seen[abs] = true
			}
			text := sheet.Text
			if !sheet.Overlay {
				var ok bool
				text, ok = cssSheetText(linker, s.linkBase, abs, s.sub, s.cssText)
				if !ok {
					continue
				}
			}
			rawText := text
			if cached, ok := s.cssText.lookupExpanded(rawText, abs); ok {
				text = cached
			} else {
				text = absolutizeCSSURLs(rawText, abs)
				text = expandCSSImports(linker, abs, text, seen, s.sub, s.cssText, 1, s.reportMixed)
				s.cssText.storeExpanded(rawText, abs, text)
			}
			all = append(all, cssSource{text: text, remote: true})
			continue
		}
		text := sheet.Text
		if cached, ok := s.cssText.lookupExpanded(sheet.Text, base); ok {
			text = cached
		} else {
			text = absolutizeCSSURLs(sheet.Text, base)
			text = expandCSSImports(linker, base, text, seen, s.sub, s.cssText, 1, s.reportMixed)
			s.cssText.storeExpanded(sheet.Text, base, text)
		}
		all = append(all, cssSource{text: text})
	}
	return parseCSSOMSources(all, stats, budget, s.mediaOptions(), s.cssText)
}

func parseCSSOMSources(all []cssSource, stats documentStats, budget *cssBudget, mediaOpts css.MediaOptions, cache *cssTextCache) ([]*css.Stylesheet, error) {
	sheets := make([]*css.Stylesheet, 0, len(all))
	work := int64(0)
	declarations := 0
	for _, source := range all {
		if err := budget.checkCached(source.text, false, cache); err != nil {
			if source.remote {
				continue
			}
			return nil, err
		}
		var sheet *css.Stylesheet
		if cached, ok := cache.lookupParsed(source.text, mediaOpts); ok {
			cp := *cached
			sheet = &cp
		} else {
			parsed := css.ParseWithOptions(source.text, mediaOpts)
			cache.storeParsed(source.text, mediaOpts, parsed)
			cp := *parsed
			sheet = &cp
		}
		kept := make([]css.Rule, 0, len(sheet.Rules))
		reject := false
		for _, rule := range sheet.Rules {
			if reject {
				break
			}
			budget.selectors += len(rule.Selectors)
			declarations += len(rule.Declarations)
			if budget.selectors > MaxCSSSelectors || declarations > MaxCSSDeclarations {
				if source.remote {
					reject = true
					continue
				}
				if budget.selectors > MaxCSSSelectors {
					return nil, fmt.Errorf("CSS selector count limit exceeded (%d)", MaxCSSSelectors)
				}
				return nil, fmt.Errorf("CSS declaration limit exceeded (%d)", MaxCSSDeclarations)
			}
			declarationCost := int64(0)
			for _, declaration := range rule.Declarations {
				declarationCost += int64(1 + len(declaration.Property) + len(declaration.Value))
			}
			work += declarationCost
			bad := false
			for _, selector := range rule.Selectors {
				cost, err := selectorCost(selector, stats.depth, stats.siblings)
				if err != nil {
					if source.remote {
						bad = true
						break
					}
					return nil, err
				}
				work += cost * selectorFanOut(selector, stats)
			}
			if bad {
				continue
			}
			if work > MaxStyleWork {
				break
			}
			kept = append(kept, rule)
		}
		if reject {
			continue
		}
		sheet.Rules = kept
		sheets = append(sheets, sheet)
	}
	return sheets, nil
}

func (s *Session) appendAdoptedSheets(sheets []*css.Stylesheet, overlay js.CSSOMOverlay) ([]*css.Stylesheet, error) {
	adopted := make([]cssSource, 0, len(overlay.Sheets))
	for _, sheet := range overlay.Sheets {
		if !sheet.Constructed || !sheet.Apply || sheet.Disabled || !css.MatchMediaWithOptions(sheet.Media, s.mediaOptions()) {
			continue
		}
		base := strings.TrimSpace(sheet.BaseURL)
		if base == "" {
			base = s.linkBase
		}
		adopted = append(adopted, cssSource{text: absolutizeCSSURLs(sheet.Text, base)})
	}
	if len(adopted) == 0 {
		return sheets, nil
	}
	stats, err := walkDocument(s.Doc, nil)
	if err != nil {
		return nil, err
	}
	extra, err := parseCSSOMSources(adopted, stats, &cssBudget{}, s.mediaOptions(), s.cssText)
	if err != nil {
		return nil, err
	}
	return append(sheets, extra...), nil
}

func (s *Session) cssomCSSLinker(deadline time.Time) CSSLinker {
	return func(base, href string) (string, error) {
		if s.linker == nil || time.Now().After(deadline) {
			return "", fmt.Errorf("CSS stylesheet fetch unavailable")
		}
		if s.jsRT != nil && !s.jsRT.AllowsStyleSheetURL(href) {
			return "", fmt.Errorf("CSS stylesheet blocked by CSP")
		}
		return s.linker(base, href)
	}
}
