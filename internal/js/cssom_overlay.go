package js

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

const cssomStateKey = "__goosieCSSOMState"

const (
	cssOMDefaultBytes        = 4 << 20
	cssOMDefaultTokens       = 1 << 20
	cssOMDefaultRules        = 32768
	cssOMDefaultSelectors    = 65536
	cssOMDefaultDeclarations = 1 << 18
)

type CSSOMSheet struct {
	Owner       *dom.Node
	Text        string
	BaseURL     string
	Media       string
	Linked      bool
	Constructed bool
	Overlay     bool
	Disabled    bool
	Apply       bool
}

type CSSOMOverlay struct {
	Revision uint64
	Sheets   []CSSOMSheet
}

type CSSOMOverlayFunc func() CSSOMOverlay

type CSSOMAdmissionFunc func(string) error

type cssomStateObject struct {
	state *cssomRuntimeState
}

func (o *cssomStateObject) Get(string) goja.Value       { return nil }
func (o *cssomStateObject) Set(string, goja.Value) bool { return false }
func (o *cssomStateObject) Has(string) bool             { return false }
func (o *cssomStateObject) Delete(string) bool          { return false }
func (o *cssomStateObject) Keys() []string              { return nil }

type cssomRuntimeState struct {
	mu           sync.Mutex
	revision     uint64
	admission    CSSOMAdmissionFunc
	constructed  map[*goja.Object]*cachedCSSRules
	documentDeps map[*dom.Document][]goja.Value
	cached       CSSOMOverlay
	cachedOK     bool
	cachedSeq    uint64
	ownerDoc     *dom.Document
	owners       []*dom.Node
	ownersOK     bool
	ownerSeq     uint64
}

func (r *Runtime) cssomState() *cssomRuntimeState {
	if r == nil || r.vm == nil || r.cssStyleSheetProto == nil {
		return nil
	}
	if r.cssomStatePtr != nil {
		return r.cssomStatePtr
	}
	if value := r.cssStyleSheetProto.Get(cssomStateKey); value != nil && !goja.IsUndefined(value) {
		if object, ok := value.(*goja.Object); ok {
			if holder, ok := object.Export().(*cssomStateObject); ok {
				r.cssomStatePtr = holder.state
				return holder.state
			}
		}
	}
	state := &cssomRuntimeState{
		constructed:  make(map[*goja.Object]*cachedCSSRules),
		documentDeps: make(map[*dom.Document][]goja.Value),
	}
	_ = r.cssStyleSheetProto.DefineDataProperty(cssomStateKey, r.vm.NewDynamicObject(&cssomStateObject{state: state}), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	r.cssomStatePtr = state
	return state
}

func (r *Runtime) CSSOMOverlayProvider() CSSOMOverlayFunc {
	return r.cssomOverlaySnapshot
}

func (r *Runtime) SetCSSOMAdmissionProvider(fn CSSOMAdmissionFunc) {
	if state := r.cssomState(); state != nil {
		state.mu.Lock()
		state.admission = fn
		state.mu.Unlock()
	}
}

func (r *Runtime) CSSOMOverlaySnapshot() CSSOMOverlay {
	return r.cssomOverlaySnapshot()
}

func (r *Runtime) CSSOMRevision() uint64 {
	state := r.cssomState()
	if state == nil {
		return 0
	}
	state.mu.Lock()
	revision := state.revision
	state.mu.Unlock()
	return revision
}

func (r *Runtime) cssomOverlaySnapshot() CSSOMOverlay {
	state := r.cssomState()
	if state == nil {
		return CSSOMOverlay{}
	}
	state.mu.Lock()
	revision := state.revision
	curSheetSeq := r.domDoc.StylesheetSeq()
	if state.cachedOK && state.cached.Revision == revision && state.cachedSeq == curSheetSeq {
		cached := state.cached
		state.mu.Unlock()
		return cached
	}
	adopted := make(map[*dom.Document][]goja.Value, len(state.documentDeps))
	for doc, sheets := range state.documentDeps {
		adopted[doc] = append([]goja.Value(nil), sheets...)
	}
	doc := r.domDoc
	sheetSeq := doc.StylesheetSeq()
	ownersOK := state.ownersOK && state.ownerDoc == doc && state.ownerSeq == sheetSeq
	owners := append([]*dom.Node(nil), state.owners...)
	state.mu.Unlock()
	if !ownersOK {
		owners = styleSheetOwners(doc)
		state.mu.Lock()
		state.ownerDoc = doc
		state.owners = append([]*dom.Node(nil), owners...)
		state.ownerSeq = sheetSeq
		state.ownersOK = true
		state.mu.Unlock()
	}
	out := CSSOMOverlay{Revision: revision}
	for _, owner := range owners {
		view := r.sheetRuleView(owner)
		sheet := CSSOMSheet{
			Owner:   owner,
			Text:    view.effective,
			BaseURL: r.opts.URL,
			Media:   owner.GetAttribute("media"),
			Apply:   true,
		}
		hasDynamicText := false
		if owner.Element() && owner.Data == "link" {
			sheet.Linked = true
			if href, ok := r.linkedSheetHref(owner); ok {
				sheet.BaseURL = href
			}
			_, hasDynamicText = r.dynamicLinkCSSText(owner)
			if hasDynamicText && !strings.HasPrefix(strings.ToLower(sheet.BaseURL), "data:") {
				hasDynamicText = false
			}
			sheet.Disabled = owner.HasAttribute("disabled")
			sheet.Apply = !sheet.Disabled && linkedStyleSheetApplies(owner) && r.allowsStyleSheetURL(sheet.BaseURL)
		} else {
			sheet.Apply = r.allowsInlineStyleSheet(owner)
		}
		sheet.Disabled = sheet.Disabled || r.sheetDisabled[owner] || view.disabled
		if sheet.Disabled {
			sheet.Apply = false
		}
		sheet.Overlay = view.effective != view.text || hasDynamicText
		out.Sheets = append(out.Sheets, sheet)
	}
	for _, object := range adopted[doc] {
		view := r.constructedSheetView(object)
		if view == nil {
			continue
		}
		out.Sheets = append(out.Sheets, CSSOMSheet{
			Text:        view.effective,
			BaseURL:     r.opts.URL,
			Constructed: true,
			Disabled:    view.disabled,
			Apply:       !view.disabled && r.allowsInlineStyleSheet(nil),
		})
	}
	state.mu.Lock()
	out.Revision = state.revision
	state.cached = out
	state.cachedSeq = curSheetSeq
	state.cachedOK = true
	state.mu.Unlock()
	return out
}

func alternateStyleSheet(owner *dom.Node) bool {
	if owner == nil {
		return false
	}
	for _, token := range strings.Fields(owner.GetAttribute("rel")) {
		if strings.EqualFold(token, "alternate") {
			return true
		}
	}
	return false
}

func linkedStyleSheetApplies(owner *dom.Node) bool {
	if owner == nil {
		return false
	}
	if owner.Doc != nil {
		return owner.Doc.StyleSheetApplies(owner)
	}
	return !alternateStyleSheet(owner)
}

func (r *Runtime) allowsStyleSheetURL(raw string) bool {
	return r == nil || r.opts.CSP == nil || r.opts.CSP.AllowsStyle(raw, r.opts.URL)
}

func (r *Runtime) allowsInlineStyleSheet(owner *dom.Node) bool {
	if r == nil || r.opts.CSP == nil {
		return true
	}
	nonce := ""
	if owner != nil {
		nonce = owner.GetAttribute("nonce")
	}
	return r.opts.CSP.AllowsInlineStyleWithNonce(nonce)
}

func (r *Runtime) AllowsStyleSheetURL(raw string) bool {
	return r.allowsStyleSheetURL(raw)
}

func (r *Runtime) markCSSOMDirty() {
	if state := r.cssomState(); state != nil {
		state.mu.Lock()
		state.revision++
		state.mu.Unlock()
	}
}

func (r *Runtime) notifyCSSOMChange(view *cachedCSSRules) {
	if view != nil && view.object != nil {
		_ = view.object.Set("__constructedCSS", view.effective)
	}
	r.syncAdoptedStyleSheetTexts()
	r.markCSSOMDirty()
	r.notifyMutation()
}

func (r *Runtime) syncAdoptedStyleSheetTexts() {
	for root, values := range r.adoptedStyleSheets {
		texts := make([]string, 0, len(values))
		for _, value := range values {
			if view := r.constructedSheetView(value); view != nil {
				texts = append(texts, view.effective)
			}
		}
		root.AdoptedStyleSheetTexts = texts
	}
}

func (r *Runtime) admitCSSOMText(text string) {
	if err := defaultCSSOMAdmission(text); err != nil {
		panic(r.vm.NewGoError(err))
	}
	state := r.cssomState()
	if state == nil {
		return
	}
	state.mu.Lock()
	admit := state.admission
	state.mu.Unlock()
	if admit != nil {
		if err := admit(text); err != nil {
			panic(r.vm.NewGoError(err))
		}
	}
}

func defaultCSSOMAdmission(text string) error {
	if len(text) > cssOMDefaultBytes {
		return fmt.Errorf("CSS byte limit exceeded (%d)", cssOMDefaultBytes)
	}
	rules, declarations := 0, 0
	for _, c := range text {
		switch c {
		case '{':
			rules++
		case ';':
			declarations++
		}
	}
	if rules > cssOMDefaultRules {
		return fmt.Errorf("CSS rule limit exceeded (%d)", cssOMDefaultRules)
	}
	if declarations > cssOMDefaultDeclarations {
		return fmt.Errorf("CSS declaration limit exceeded (%d)", cssOMDefaultDeclarations)
	}
	tokens := 0
	tokenizer := css.NewTokenizer(text)
	for {
		token := tokenizer.Next()
		if token.Type == css.TokenEOF {
			break
		}
		tokens++
		if tokens > cssOMDefaultTokens {
			return fmt.Errorf("CSS token limit exceeded (%d)", cssOMDefaultTokens)
		}
	}
	selectors := 0
	for _, rule := range css.Parse(text).Rules {
		selectors += len(rule.Selectors)
		if selectors > cssOMDefaultSelectors {
			return fmt.Errorf("CSS selector count limit exceeded (%d)", cssOMDefaultSelectors)
		}
	}
	return nil
}

func (r *Runtime) newConstructedStyleSheet(newTarget *goja.Object) *goja.Object {
	obj := r.vm.NewObject()
	prototype := r.cssStyleSheetProto
	if newTarget != nil {
		if value := newTarget.Get("prototype"); value != nil && goja.IsUndefined(value) == false && goja.IsNull(value) == false {
			if candidate, ok := value.(*goja.Object); ok {
				prototype = candidate
			}
		}
	}
	_ = obj.SetPrototype(prototype)
	view := &cachedCSSRules{object: obj, constructed: true, base: r.sheetBaseURL(nil)}
	if state := r.cssomState(); state != nil {
		state.mu.Lock()
		state.constructed[obj] = view
		state.mu.Unlock()
	}
	if r.cssSheetOwners == nil {
		r.cssSheetOwners = make(map[*goja.Object]*dom.Node)
	}
	r.cssSheetOwners[obj] = nil
	r.markCSSOMDirty()
	return obj
}

func (r *Runtime) constructedSheetView(value goja.Value) *cachedCSSRules {
	obj, ok := value.(*goja.Object)
	if !ok || obj == nil {
		return nil
	}
	if state := r.cssomState(); state != nil {
		state.mu.Lock()
		view := state.constructed[obj]
		state.mu.Unlock()
		return view
	}
	return nil
}

func (r *Runtime) requireSheetView(value goja.Value) *cachedCSSRules {
	obj, ok := value.(*goja.Object)
	if !ok {
		panic(r.vm.NewTypeError("Illegal invocation"))
	}
	if view := r.constructedSheetView(obj); view != nil {
		return view
	}
	owner, registered := r.cssSheetOwners[obj]
	if !registered || owner == nil {
		panic(r.vm.NewTypeError("Illegal invocation"))
	}
	return r.sheetRuleView(owner)
}

func (r *Runtime) cssRuleListForSheetValue(value goja.Value) goja.Value {
	if view := r.constructedSheetView(value); view != nil {
		if view.list == nil {
			view.list = r.newCSSRuleList(view)
		}
		return view.list
	}
	return r.cssRuleList(r.sheetOwner(value))
}

func (r *Runtime) shiftCSSRulePaths(view *cachedCSSRules, prefix []int, at int, delta int, strict bool) {
	for object, info := range r.cssRuleWrappers {
		if info.view != view {
			continue
		}
		path := info.rulePath()
		if len(path) <= len(prefix) {
			continue
		}
		matched := true
		for i := range prefix {
			if path[i] != prefix[i] {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		index := path[len(prefix)]
		if (strict && index > at) || (!strict && index >= at) {
			path[len(prefix)] = index + delta
			info.path = append([]int(nil), path...)
			info.index = path[0]
			r.cssRuleWrappers[object] = info
		}
	}
}

func (r *Runtime) resetSheetRuleView(view *cachedCSSRules, text string) {
	if view == nil {
		return
	}
	for object, info := range r.cssRuleWrappers {
		if info.view == view {
			delete(r.cssRuleWrappers, object)
			delete(r.cssMediaInnerRules, object)
			delete(r.cssMediaInnerLists, object)
			delete(r.cssMediaRuleLists, object)
		}
	}
	view.effective = text
	view.parsed = cssRulesForCSSOM(text)
	view.rules = r.wrapCSSRules(view, view.parsed)
	r.markCSSOMDirty()
}

func splitFontFaceSrcComponents(value string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, value[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, value[start:])
	return out
}

func validFontFaceSrc(value string) bool {
	for _, component := range splitFontFaceSrcComponents(value) {
		if validFontFaceSrcComponent(strings.TrimSpace(component)) {
			return true
		}
	}
	return false
}

func validFontFaceSrcComponent(component string) bool {
	lower := strings.ToLower(component)
	if !(strings.HasPrefix(lower, "url(") || strings.HasPrefix(lower, "local(")) {
		return false
	}
	open := strings.IndexByte(component, '(')
	if open < 0 {
		return false
	}
	depth := 0
	close := -1
	for i := open; i < len(component); i++ {
		if component[i] == '(' {
			depth++
		} else if component[i] == ')' {
			depth--
			if depth == 0 {
				close = i
				break
			}
		}
	}
	if close < 0 || strings.TrimSpace(component[open+1:close]) == "" {
		return false
	}
	if strings.HasPrefix(lower, "local(") && !validFontLocalReference(component[open+1:close]) {
		return false
	}
	if strings.HasPrefix(lower, "url(") {
		body := strings.TrimSpace(component[open+1 : close])
		if body == "" {
			return false
		}
		if body[0] != '"' && body[0] != '\'' && strings.ContainsAny(body, " \t\n\r") {
			return false
		}
	}
	rest := strings.TrimSpace(component[close+1:])
	if strings.HasPrefix(lower, "local(") && rest != "" {
		return false
	}
	seenTech := false
	for rest != "" {
		r, next, ok := consumeFontFaceFunction(rest)
		if !ok {
			return false
		}
		if r == "format" && seenTech {
			return false
		}
		if r == "tech" {
			seenTech = true
		}
		rest = next
	}
	return true
}

func consumeFontFaceFunction(text string) (string, string, bool) {
	text = strings.TrimSpace(text)
	open := strings.IndexByte(text, '(')
	if open <= 0 {
		return "", "", false
	}
	name := strings.ToLower(strings.TrimSpace(text[:open]))
	if name != "format" && name != "tech" {
		return "", "", false
	}
	depth := 0
	for i := open; i < len(text); i++ {
		if text[i] == '(' {
			depth++
		} else if text[i] == ')' {
			depth--
			if depth == 0 {
				body := strings.TrimSpace(text[open+1 : i])
				if name == "format" && !validFontFormatTokens(body) {
					return "", "", false
				}
				if name == "local" && !validFontLocalReference(body) {
					return "", "", false
				}
				if name == "tech" && !validFontTechReference(body) {
					return "", "", false
				}
				return name, strings.TrimSpace(text[i+1:]), true
			}
		}
	}
	return "", "", false
}

func validFontLocalReference(body string) bool {
	body = strings.TrimSpace(body)
	if body == "" {
		return false
	}
	if body[0] == '"' || body[0] == '\'' {
		return len(body) >= 2 && body[len(body)-1] == body[0]
	}
	switch strings.ToLower(strings.Join(strings.Fields(body), " ")) {
	case "default", "inherit", "initial", "unset", "revert", "revert-layer", "none", "normal", "auto":
		return false
	}
	return true
}

func validFontTechReference(body string) bool {
	known := map[string]bool{"color-colrv0": true, "color-colrv1": true, "color-svg": true, "color-sbix": true, "color-cbdt": true, "variations": true, "palettes": true, "incremental": true, "features-opentype": true, "features-aat": true, "features-graphite": true}
	for _, token := range strings.Split(strings.ToLower(body), ",") {
		if !known[strings.TrimSpace(token)] {
			return false
		}
	}
	return strings.TrimSpace(body) != ""
}

func canonicalFontFaceSrc(value string) string {
	lower := strings.ToLower(value)
	var b strings.Builder
	for i := 0; i < len(value); {
		idx := strings.Index(lower[i:], "tech(")
		if idx < 0 {
			b.WriteString(value[i:])
			break
		}
		idx += i
		b.WriteString(value[i:idx])
		open := idx + len("tech(")
		depth := 1
		end := open
		for end < len(value) && depth > 0 {
			if value[end] == '(' {
				depth++
			} else if value[end] == ')' {
				depth--
			}
			end++
		}
		if depth != 0 {
			b.WriteString(value[idx:])
			break
		}
		b.WriteString("tech(")
		b.WriteString(strings.ToLower(value[open : end-1]))
		b.WriteString(")")
		i = end
	}
	return b.String()
}
func validFontFormatTokens(body string) bool {
	if body == "" {
		return false
	}
	tokens := strings.Fields(strings.ToLower(body))
	if len(tokens) != 1 {
		return false
	}
	token := strings.Trim(tokens[0], "\"'")
	switch token {
	case "collection", "opentype", "truetype", "woff", "woff2", "embedded-opentype", "svg", "auto", "default", "inherit", "initial", "none", "normal", "xyzzy":
		return token == "collection" || token == "opentype" || token == "truetype" || token == "woff" || token == "woff2" || token == "embedded-opentype" || token == "svg"
	}
	return strings.HasPrefix(tokens[0], "\"") || strings.HasPrefix(tokens[0], "'")
}
func (r *Runtime) insertSheetRule(view *cachedCSSRules, source string, index uint32) {
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(source)), "@font-face") {
		r.admitCSSOMText(source)
	}
	parsed := css.Parse(source)
	if len(parsed.Rules) == 0 && len(parsed.FontFaces) == 0 && len(parsed.FontPalettes) == 1 {
		if uint64(index) > uint64(len(view.parsed)) {
			panic(r.domError("IndexSizeError", "Failed to execute 'insertRule' on 'CSSStyleSheet': index out of range"))
		}
		at := int(index)
		r.shiftCSSRulePaths(view, nil, at, 1, false)
		palette := parsed.FontPalettes[0]
		rule := css.Rule{SelectorStrs: []string{"@font-palette-values"}, FontPalette: &palette}
		view.parsed = append(view.parsed, css.Rule{})
		copy(view.parsed[at+1:], view.parsed[at:])
		view.parsed[at] = rule
		view.rules = append(view.rules, nil)
		copy(view.rules[at+1:], view.rules[at:])
		view.rules[at] = r.wrapCSSStyleRule(view, at)
		view.effective += "\n" + source
		r.notifyCSSOMChange(view)
		return
	}
	if len(parsed.Rules) == 0 && len(parsed.FontFaces) == 0 && len(parsed.FontPalettes) == 0 && len(parsed.FontFeatureValues) == 1 {
		if uint64(index) > uint64(len(view.parsed)) {
			panic(r.domError("IndexSizeError", "Failed to execute 'insertRule' on 'CSSStyleSheet': index out of range"))
		}
		at := int(index)
		r.shiftCSSRulePaths(view, nil, at, 1, false)
		feature := parsed.FontFeatureValues[0]
		rule := css.Rule{SelectorStrs: []string{"@font-feature-values"}, FeatureValues: feature.Values, FeatureValuesRule: &feature}
		view.parsed = append(view.parsed, css.Rule{})
		copy(view.parsed[at+1:], view.parsed[at:])
		view.parsed[at] = rule
		view.rules = append(view.rules, nil)
		copy(view.rules[at+1:], view.rules[at:])
		view.rules[at] = r.wrapCSSStyleRule(view, at)
		view.effective += "\n" + source
		r.notifyCSSOMChange(view)
		return
	}
	if len(parsed.Rules) == 0 && len(parsed.FontFaces) == 1 {
		if uint64(index) > uint64(len(view.parsed)) {
			panic(r.domError("IndexSizeError", "Failed to execute 'insertRule' on 'CSSStyleSheet': index out of range"))
		}
		at := int(index)
		r.shiftCSSRulePaths(view, nil, at, 1, false)
		rule := css.Rule{SelectorStrs: []string{"@font-face"}, Declarations: filterFontFaceDeclarations(parsed.FontFaces[0].Declarations)}
		view.parsed = append(view.parsed, css.Rule{})
		copy(view.parsed[at+1:], view.parsed[at:])
		view.parsed[at] = rule
		view.rules = append(view.rules, nil)
		copy(view.rules[at+1:], view.rules[at:])
		view.rules[at] = r.wrapCSSStyleRule(view, at)
		view.effective += "\n" + source
		r.notifyCSSOMChange(view)
		return
	}
	if len(parsed.Rules) != 1 {
		panic(r.domError("SyntaxError", "Failed to execute 'insertRule' on 'CSSStyleSheet': Failed to parse the rule '"+source+"'."))
	}
	for _, selector := range parsed.Rules[0].SelectorStrs {
		if strings.HasPrefix(strings.TrimSpace(selector), "@") {
			continue
		}
		if _, err := css.ParseSelectorList(selector); err != nil {
			panic(r.domError("SyntaxError", "Failed to execute 'insertRule' on 'CSSStyleSheet': Failed to parse the rule '"+source+"'."))
		}
	}
	if uint64(index) > uint64(len(view.parsed)) {
		max := len(view.parsed)
		panic(r.domError("IndexSizeError", "Failed to execute 'insertRule' on 'CSSStyleSheet': The index provided ("+strconv.FormatUint(uint64(index), 10)+") is larger than the maximum index ("+strconv.Itoa(max)+")."))
	}
	text, ok := insertCSSOMRuleText(view.effective, int(index), source)
	if !ok {
		panic(r.domError("SyntaxError", "Failed to execute 'insertRule' on 'CSSStyleSheet': Failed to parse the rule '"+source+"'."))
	}
	r.admitCSSOMText(text)
	next := cssRulesForCSSOM(text)
	if len(next) != len(view.parsed)+1 {
		panic(r.domError("SyntaxError", "Failed to execute 'insertRule' on 'CSSStyleSheet': Failed to parse the rule '"+source+"'."))
	}
	at := int(index)
	r.shiftCSSRulePaths(view, nil, at, 1, false)
	view.effective = text
	view.parsed = next
	view.rules = append(view.rules, nil)
	copy(view.rules[at+1:], view.rules[at:])
	view.rules[at] = r.wrapCSSStyleRule(view, at)
	r.notifyCSSOMChange(view)
}

func isFontFaceCSSRule(rule css.Rule) bool {
	return len(rule.SelectorStrs) == 1 && rule.SelectorStrs[0] == "@font-face"
}

func isFontFeatureValuesCSSRule(rule css.Rule) bool {
	return rule.FeatureValuesRule != nil
}

func filterFontFaceDeclarations(decls []css.Declaration) []css.Declaration {
	out := make([]css.Declaration, 0, len(decls))
	for _, d := range decls {
		name := strings.ToLower(strings.TrimSpace(d.Property))
		if !validFontFaceDescriptor(name, strings.TrimSpace(d.Value)) {
			continue
		}
		if name == "font-width" || name == "font-stretch" {
			d.Property = "font-width"
		}
		if name == "src" {
			d.Value = canonicalFontFaceSrc(d.Value)
		}
		out = append(out, d)
	}
	return out
}

func validFontFaceDescriptor(name, value string) bool {
	v := strings.ToLower(strings.Join(strings.Fields(value), " "))
	switch name {
	case "font-stretch", "font-width":
		if v == "auto" {
			return true
		}
		keywords := map[string]bool{"ultra-condensed": true, "extra-condensed": true, "condensed": true, "semi-condensed": true, "normal": true, "semi-expanded": true, "expanded": true, "extra-expanded": true, "ultra-expanded": true}
		fields := strings.Fields(v)
		if len(fields) == 0 || len(fields) > 2 {
			return false
		}
		for _, f := range fields {
			if keywords[f] {
				continue
			}
			if strings.HasSuffix(f, "%") {
				if n, err := strconv.ParseFloat(strings.TrimSuffix(f, "%"), 64); err == nil && n >= 0 {
					continue
				}
			}
			return false
		}
		return true
	case "ascent-override", "descent-override", "line-gap-override":
		if v == "normal" {
			return true
		}
		if strings.HasSuffix(v, "%") {
			if n, err := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64); err == nil && n >= 0 {
				return true
			}
		}
		return false
	case "size-adjust":
		if v == "auto" {
			return true
		}
		if strings.HasSuffix(v, "%") {
			if n, err := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64); err == nil && n >= 0 {
				return true
			}
		}
		return false
	case "font-style":
		if v == "normal" || v == "italic" {
			return true
		}
		return strings.HasPrefix(v, "oblique") && !strings.Contains(v, "normal")
	case "font-weight":
		fields := strings.Fields(v)
		if len(fields) == 0 || len(fields) > 2 {
			return false
		}
		for _, f := range fields {
			switch f {
			case "normal", "bold":
			default:
				if n, err := strconv.ParseFloat(f, 64); err != nil || n < 1 || n > 1000 {
					return false
				}
			}
		}
		return true
	case "font-family":
		return strings.TrimSpace(value) != ""
	case "src":
		return validFontFaceSrc(value)
	case "unicode-range", "font-display", "font-feature-settings", "font-variation-settings":
		return strings.TrimSpace(value) != ""
	}
	return false
}

func (r *Runtime) deleteSheetRule(view *cachedCSSRules, index uint32) {
	if uint64(index) < uint64(len(view.parsed)) && (isFontFaceCSSRule(view.parsed[int(index)]) || isFontFeatureValuesCSSRule(view.parsed[int(index)])) {
		at := int(index)
		view.parsed = append(view.parsed[:at], view.parsed[at+1:]...)
		view.rules = append(view.rules[:at], view.rules[at+1:]...)
		r.shiftCSSRulePaths(view, nil, at, -1, true)
		if len(view.parsed) == 0 {
			view.effective = ""
		}
		r.notifyCSSOMChange(view)
		return
	}
	if uint64(index) >= uint64(len(view.parsed)) {
		max := int64(len(view.parsed)) - 1
		panic(r.domError("IndexSizeError", "Failed to execute 'deleteRule' on 'CSSStyleSheet': The index provided ("+strconv.FormatUint(uint64(index), 10)+") is larger than the maximum index ("+strconv.FormatInt(max, 10)+")."))
	}
	at := int(index)
	text, ok := mutateCSSOMRuleText(view.effective, at, "", true)
	if !ok {
		panic(r.domError("SyntaxError", "Failed to execute 'deleteRule' on 'CSSStyleSheet': The rule could not be removed."))
	}
	r.admitCSSOMText(text)
	next := cssRulesForCSSOM(text)
	if len(next) != len(view.parsed)-1 {
		panic(r.domError("SyntaxError", "Failed to execute 'deleteRule' on 'CSSStyleSheet': The rule could not be removed."))
	}
	removed := view.rules[at]
	if info, ok := r.cssRuleWrappers[removed]; ok {
		info.index = -1
		info.path = nil
		r.cssRuleWrappers[removed] = info
	}
	delete(r.cssMediaInnerRules, removed)
	delete(r.cssMediaInnerLists, removed)
	delete(r.cssMediaRuleLists, removed)
	r.shiftCSSRulePaths(view, nil, at, -1, true)
	view.effective = text
	view.parsed = next
	view.rules = append(view.rules[:at], view.rules[at+1:]...)
	r.notifyCSSOMChange(view)
}

type cssomTextSegment struct {
	start     int
	end       int
	ruleStart int
	ruleCount int
}

func cssomTextSegments(text string, ruleCount int) ([]cssomTextSegment, bool) {
	segments := cssomRawSegments(text)
	ruleStart := 0
	for i := range segments {
		count := len(cssRulesForCSSOM(text[segments[i].start:segments[i].end]))
		segments[i].ruleStart = ruleStart
		segments[i].ruleCount = count
		ruleStart += count
	}
	return segments, ruleStart == ruleCount
}

func cssomRawSegments(text string) []cssomTextSegment {
	var segments []cssomTextSegment
	for i := 0; i < len(text); {
		start := i
		for i < len(text) {
			if isCSSOMSpace(text[i]) {
				i++
				continue
			}
			if i+1 < len(text) && text[i] == '/' && text[i+1] == '*' {
				if end := strings.Index(text[i+2:], "*/"); end >= 0 {
					i += end + 4
					continue
				}
				i = len(text)
				break
			}
			break
		}
		if i >= len(text) {
			segments = append(segments, cssomTextSegment{start: start, end: i})
			break
		}
		quote := byte(0)
		escaped := false
		parens, braces := 0, 0
		for i < len(text) {
			c := text[i]
			if quote != 0 {
				if escaped {
					escaped = false
				} else if c == '\\' {
					escaped = true
				} else if c == quote {
					quote = 0
				}
				i++
				continue
			}
			if c == '\'' || c == '"' {
				quote = c
				i++
				continue
			}
			if c == '/' && i+1 < len(text) && text[i+1] == '*' {
				if end := strings.Index(text[i+2:], "*/"); end >= 0 {
					i += end + 4
					continue
				}
				i = len(text)
				break
			}
			switch c {
			case '(':
				parens++
			case ')':
				if parens > 0 {
					parens--
				}
			case '{':
				braces++
			case '}':
				if braces > 0 {
					braces--
					if braces == 0 && parens == 0 {
						i++
						goto segmentDone
					}
				}
			case ';':
				if braces == 0 && parens == 0 {
					i++
					goto segmentDone
				}
			}
			i++
		}
	segmentDone:
		segments = append(segments, cssomTextSegment{start: start, end: i})
	}
	return segments
}

func isCSSOMSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

func cssomSegmentForRule(segments []cssomTextSegment, index int) (cssomTextSegment, bool) {
	for _, segment := range segments {
		if index >= segment.ruleStart && index < segment.ruleStart+segment.ruleCount {
			return segment, true
		}
	}
	return cssomTextSegment{}, false
}

func insertCSSOMRuleTextAtPath(text string, path []int, index int, rule string) (string, bool) {
	if len(path) == 0 {
		return insertCSSOMRuleText(text, index, rule)
	}
	count := len(cssRulesForCSSOM(text))
	segments, ok := cssomTextSegments(text, count)
	if !ok {
		return "", false
	}
	segment, ok := cssomSegmentForRule(segments, path[0])
	if !ok {
		return "", false
	}
	piece := text[segment.start:segment.end]
	open, close := cssomBlockBodyRange(piece)
	if open < 0 || close < 0 {
		return "", false
	}
	next, ok := insertCSSOMRuleTextAtPath(piece[open:close], path[1:], index, rule)
	if !ok {
		return "", false
	}
	return text[:segment.start] + piece[:open] + next + piece[close:] + text[segment.end:], true
}

func insertCSSOMRuleText(text string, index int, rule string) (string, bool) {
	count := len(cssRulesForCSSOM(text))
	if index < 0 || index > count {
		return "", false
	}
	if index == count {
		if text != "" && !isCSSOMSpace(text[len(text)-1]) {
			text += "\n"
		}
		return text + rule, true
	}
	segments, ok := cssomTextSegments(text, count)
	if !ok {
		return "", false
	}
	segment, ok := cssomSegmentForRule(segments, index)
	if !ok {
		return "", false
	}
	return text[:segment.start] + rule + "\n" + text[segment.start:], true
}

func mutateCSSOMRuleText(text string, index int, replacement string, remove bool) (string, bool) {
	return mutateCSSOMRuleTextAtPath(text, []int{index}, replacement, remove)
}

func mutateCSSOMRuleTextAtPath(text string, path []int, replacement string, remove bool) (string, bool) {
	if len(path) == 0 {
		return "", false
	}
	count := len(cssRulesForCSSOM(text))
	if path[0] < 0 || path[0] >= count {
		return "", false
	}
	segments, ok := cssomTextSegments(text, count)
	if !ok {
		return "", false
	}
	segment, ok := cssomSegmentForRule(segments, path[0])
	if !ok {
		return "", false
	}
	if len(path) == 1 {
		if segment.ruleCount != 1 {
			return "", false
		}
		if remove {
			return text[:segment.start] + text[segment.end:], true
		}
		return text[:segment.start] + replacement + text[segment.end:], true
	}
	piece := text[segment.start:segment.end]
	open, close := cssomBlockBodyRange(piece)
	if open < 0 || close < 0 || !strings.HasPrefix(strings.TrimSpace(piece), "@") {
		return "", false
	}
	body := piece[open:close]
	next, ok := mutateCSSOMRuleTextAtPath(body, path[1:], replacement, remove)
	if !ok {
		return "", false
	}
	return text[:segment.start] + piece[:open] + next + piece[close:] + text[segment.end:], true
}

func cssomBlockBodyRange(text string) (int, int) {
	quote := byte(0)
	escaped := false
	open := -1
	depth := 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		if quote != 0 {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			continue
		}
		if c == '/' && i+1 < len(text) && text[i+1] == '*' {
			if end := strings.Index(text[i+2:], "*/"); end >= 0 {
				i += end + 3
				continue
			}
		}
		switch c {
		case '{':
			if open < 0 {
				open = i + 1
			}
			depth++
		case '}':
			depth--
			if depth == 0 && open >= 0 {
				return open, i
			}
		}
	}
	return -1, -1
}
