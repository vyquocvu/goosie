package js

import (
	"net/url"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

type cssImportRuleState struct {
	mediaList   goja.Value
	childView   *cachedCSSRules
	childObject *goja.Object
}

func cssomStylesheetRuleCount(sheet *css.Stylesheet) int {
	if sheet == nil {
		return 0
	}
	count := len(sheet.Rules) + len(sheet.Imports)
	if len(sheet.Rules) == 0 {
		count += len(sheet.FontFaces) + len(sheet.FontFeatureValues) + len(sheet.FontPalettes)
	}
	return count
}

func (r *Runtime) sheetBaseURL(owner *dom.Node) string {
	if owner != nil && owner.Element() && owner.Data == "link" {
		if href, ok := r.linkedSheetHref(owner); ok {
			return href
		}
	}
	if owner != nil {
		if base := r.documentBaseURLForNode(owner); base != nil {
			return base.String()
		}
	}
	if base := r.documentBaseURL(); base != nil {
		return base.String()
	}
	return r.opts.URL
}

func (r *Runtime) ensureImportMediaList(info cssRuleInfo) goja.Value {
	if info.importState == nil {
		return r.newMediaList(nil)
	}
	if info.importState.mediaList == nil {
		list := r.newMediaList(nil)
		if obj, ok := list.(*goja.Object); ok {
			if state := r.mediaStateOf(obj); state != nil {
				if rule, rok := info.rule(); rok && rule.Import != nil {
					state.setMediaText(rule.Import.Media)
				}
			}
		}
		info.importState.mediaList = list
	}
	return info.importState.mediaList
}

func (r *Runtime) cssImportMediaState(info cssRuleInfo) *mediaListState {
	list := r.ensureImportMediaList(info)
	if obj, ok := list.(*goja.Object); ok {
		return r.mediaStateOf(obj)
	}
	return nil
}

func (r *Runtime) cssImportMediaList(info cssRuleInfo) goja.Value {
	return r.ensureImportMediaList(info)
}

func (r *Runtime) cssImportChildMediaList(view *cachedCSSRules) goja.Value {
	if view.mediaList == nil {
		view.mediaList = r.newMediaList(nil)
	}
	return view.mediaList
}

func (r *Runtime) cssImportRuleText(info cssRuleInfo, rule css.Rule) string {
	if rule.Import == nil {
		return ""
	}
	mediaText := strings.Join(mediaSegments(rule.Import.Media), ", ")
	if info.importState != nil && info.importState.mediaList != nil {
		if obj, ok := info.importState.mediaList.(*goja.Object); ok {
			if state := r.mediaStateOf(obj); state != nil {
				mediaText = state.text()
			}
		}
	}
	var b strings.Builder
	b.WriteString(`@import url("`)
	for i := 0; i < len(rule.Import.Href); i++ {
		if rule.Import.Href[i] == '"' || rule.Import.Href[i] == '\\' {
			b.WriteByte('\\')
		}
		b.WriteByte(rule.Import.Href[i])
	}
	b.WriteString(`")`)
	if rule.Import.HasLayer {
		if rule.Import.Layer == "" {
			b.WriteString(" layer")
		} else {
			b.WriteString(" layer(" + rule.Import.Layer + ")")
		}
	}
	if rule.Import.HasSupports {
		b.WriteString(" supports(" + rule.Import.Supports + ")")
	}
	if mediaText != "" {
		b.WriteString(" " + mediaText)
	}
	b.WriteString(";")
	return b.String()
}

func (r *Runtime) cssImportStyleSheet(info cssRuleInfo) goja.Value {
	rule, ok := info.rule()
	if !ok || rule.Import == nil {
		return goja.Null()
	}
	if info.importState == nil {
		return goja.Null()
	}
	state := info.importState
	if state.childObject != nil {
		return state.childObject
	}
	base := ""
	if info.view != nil && info.view.base != "" {
		base = info.view.base
	} else {
		base = r.sheetBaseURL(info.owner)
	}
	abs, text := r.importSheetText(base, rule.Import.Href)
	obj := r.cssStyleSheetObject(nil)
	view := &cachedCSSRules{object: obj, text: text, effective: text, href: abs, base: abs, parentObject: info.sheetObject(), constructed: true}
	view.parsed = cssRulesForCSSOM(text)
	view.rules = r.wrapCSSRules(view, view.parsed)
	if cssomState := r.cssomState(); cssomState != nil {
		cssomState.mu.Lock()
		if cssomState.constructed == nil {
			cssomState.constructed = make(map[*goja.Object]*cachedCSSRules)
		}
		cssomState.constructed[obj] = view
		cssomState.mu.Unlock()
	}
	state.childView = view
	state.childObject = obj
	return obj
}

func (r *Runtime) importSheetText(base, href string) (string, string) {
	abs := href
	var baseURL *url.URL
	if base != "" {
		if parsed, err := url.Parse(base); err == nil {
			baseURL = parsed
		}
	}
	if baseURL != nil {
		if resolved, _, ok := r.resolveURLAgainst(href, baseURL, "UTF-8"); ok {
			abs = resolved
		}
	}
	candidates := []string{abs}
	if baseURL != nil {
		if ref, err := url.Parse(href); err == nil {
			if engineAbs := baseURL.ResolveReference(ref).String(); engineAbs != abs {
				candidates = append(candidates, engineAbs)
			}
		}
	}
	if fn := r.linkedCSSProvider(); fn != nil {
		for _, key := range candidates {
			if text, ok := fn(key); ok {
				return abs, text
			}
		}
	}
	return abs, ""
}
