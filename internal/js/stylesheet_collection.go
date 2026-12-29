package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) installDetachedStyleSheets(obj *goja.Object, doc *dom.Document) {
	_ = obj.DefineAccessorProperty("styleSheets", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.newStyleSheetList(doc)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
}

func (r *Runtime) newStyleSheetList(doc *dom.Document) goja.Value {
	if doc == nil {
		doc = r.domDoc
	}
	if doc == nil {
		return r.newStyleSheetCollection(nil)
	}
	if r.styleSheetLists == nil {
		r.styleSheetLists = make(map[*dom.Document]goja.Value)
	}
	if obj, ok := r.styleSheetLists[doc]; ok {
		return obj
	}
	obj := r.newStyleSheetCollection(doc)
	r.styleSheetLists[doc] = obj
	return obj
}

func (r *Runtime) cachedStyleSheetOwners(doc *dom.Document) []*dom.Node {
	if doc == nil {
		return nil
	}
	if doc == r.domDoc {
		if state := r.cssomState(); state != nil {
			state.mu.Lock()
			if state.ownersOK && state.ownerDoc == doc {
				owners := state.owners
				state.mu.Unlock()
				return owners
			}
			state.mu.Unlock()
			owners := styleSheetOwners(doc)
			state.mu.Lock()
			state.ownerDoc = doc
			state.owners = owners
			state.ownersOK = true
			state.mu.Unlock()
			return owners
		}
	}
	return styleSheetOwners(doc)
}

func (r *Runtime) newStyleSheetCollection(doc *dom.Document) goja.Value {
	owners := func() []*dom.Node { return r.cachedStyleSheetOwners(doc) }
	target := r.vm.NewObject()
	_ = target.SetPrototype(r.cssomCollectionProto("StyleSheetList"))
	return r.cssomCollection(r.vm.ToValue(r.vm.NewProxy(target, &goja.ProxyTrapConfig{
		Get: func(proxied *goja.Object, property string, _ goja.Value) goja.Value {
			if property == "length" {
				return r.vm.ToValue(len(owners()))
			}
			if isCanonicalIndex(property) {
				index, _ := strconv.Atoi(property)
				nodes := owners()
				if index >= 0 && index < len(nodes) {
					return r.wrapCSSStyleSheet(nodes[index])
				}
				return goja.Undefined()
			}
			return proxied.Get(property)
		},
		GetIdx: func(_ *goja.Object, index int, _ goja.Value) goja.Value {
			nodes := owners()
			if index >= 0 && index < len(nodes) {
				return r.wrapCSSStyleSheet(nodes[index])
			}
			return goja.Undefined()
		},
		HasIdx: func(_ *goja.Object, index int) bool { return index >= 0 && index < len(owners()) },
		GetOwnPropertyDescriptorIdx: func(_ *goja.Object, index int) goja.PropertyDescriptor {
			nodes := owners()
			if index < 0 || index >= len(nodes) {
				return goja.PropertyDescriptor{}
			}
			return goja.PropertyDescriptor{Value: r.wrapCSSStyleSheet(nodes[index]), Writable: goja.FLAG_FALSE, Enumerable: goja.FLAG_TRUE, Configurable: goja.FLAG_TRUE}
		},
		OwnKeys: func(proxied *goja.Object) *goja.Object {
			nodes := owners()
			keys := make([]interface{}, 0, len(nodes)+len(proxied.Keys()))
			for index := range nodes {
				keys = append(keys, strconv.Itoa(index))
			}
			for _, key := range proxied.Keys() {
				keys = append(keys, key)
			}
			return r.vm.NewArray(keys...)
		},
	})), "StyleSheetList")
}

func styleSheetOwners(doc *dom.Document) []*dom.Node {
	if doc == nil {
		return nil
	}
	candidates := doc.StyleSheetElements()
	if len(candidates) == 0 {
		return nil
	}
	nodes := make([]*dom.Node, 0, len(candidates))
	for _, node := range candidates {
		if node.Data == "style" {
			if typ := strings.TrimSpace(node.GetAttribute("type")); typ != "" && !strings.EqualFold(typ, "text/css") {
				continue
			}
			nodes = append(nodes, node)
		} else if _, ok := linkedSheetReference(node); ok {
			nodes = append(nodes, node)
		}
	}
	return nodes
}

func linkedSheetReference(node *dom.Node) (string, bool) {
	if node == nil || node.HasAttribute("disabled") {
		return "", false
	}
	isCSS := hasASCIITokenFold(node.GetAttribute("rel"), "stylesheet")
	if !isCSS {
		return "", false
	}
	href := strings.TrimSpace(node.GetAttribute("href"))
	if href == "" {
		return "", false
	}
	return href, true
}

func (r *Runtime) linkedSheetHref(node *dom.Node) (string, bool) {
	href, ok := linkedSheetReference(node)
	if !ok {
		return "", false
	}
	if abs, _, ok := r.resolveURLForNode(href, node); ok {
		return abs, true
	}
	return href, true
}

func (r *Runtime) installSheetAccessor(p *goja.Object) {
	_ = p.DefineAccessorProperty("sheet", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.ownerStyleSheet(r.getNode(call.This))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
}

func (r *Runtime) installStyleDisabledAccessor(p *goja.Object) {
	_ = p.DefineAccessorProperty("disabled", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		sheet := r.ownerStyleSheet(node)
		if sheet == nil || goja.IsNull(sheet) {
			return r.vm.ToValue(false)
		}
		return r.vm.ToValue(r.sheetDisabled[node] || r.sheetRuleView(node).disabled)
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		sheet := r.ownerStyleSheet(node)
		if sheet == nil || goja.IsNull(sheet) {
			return goja.Undefined()
		}
		disabled := call.Argument(0).ToBoolean()
		if r.sheetDisabled == nil {
			r.sheetDisabled = make(map[*dom.Node]bool)
		}
		if r.sheetDisabled[node] != disabled {
			r.sheetDisabled[node] = disabled
			r.markCSSOMDirty()
			r.notifyMutation()
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) ownerStyleSheet(node *dom.Node) goja.Value {
	if node == nil || node.Doc == nil {
		return goja.Null()
	}
	var owners []*dom.Node
	if node.Doc == r.domDoc {
		if state := r.cssomState(); state != nil {
			state.mu.Lock()
			if state.ownersOK && state.ownerDoc == r.domDoc {
				owners = append([]*dom.Node(nil), state.owners...)
			}
			state.mu.Unlock()
			if owners == nil {
				owners = styleSheetOwners(node.Doc)
				state.mu.Lock()
				state.ownerDoc = r.domDoc
				state.owners = append([]*dom.Node(nil), owners...)
				state.ownersOK = true
				state.mu.Unlock()
			}
		}
	}
	if owners == nil {
		owners = styleSheetOwners(node.Doc)
	}
	for _, owner := range owners {
		if owner == node {
			return r.wrapCSSStyleSheet(node)
		}
	}
	return goja.Null()
}

func (r *Runtime) sheetCSSText(owner *dom.Node) string {
	if owner == nil {
		return ""
	}
	if owner.Element() && owner.Data == "link" {
		if text, ok := r.dynamicLinkCSSText(owner); ok {
			return text
		}
		url, ok := r.linkedSheetHref(owner)
		if !ok {
			return ""
		}
		if strings.HasPrefix(strings.ToLower(url), "data:") {
			if text, ok := decodeDataStylesheet(url); ok && len(text) <= MaxScriptBytes {
				return text
			}
		}
		if fn := r.linkedCSSProvider(); fn != nil {
			if text, ok := fn(url); ok {
				return text
			}
		}
		return ""
	}
	if owner.Element() && owner.Data == "style" {
		if fc := owner.FirstChild; fc != nil && fc.NextSibling == nil && (fc.Type == dom.NodeText || fc.Type == dom.NodeCDATASection) {
			return fc.DataContent
		}
		var text strings.Builder
		for child := owner.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == dom.NodeText || child.Type == dom.NodeCDATASection {
				text.WriteString(child.DataContent)
			}
		}
		return text.String()
	}
	return owner.TextContent()
}

type cachedCSSRules struct {
	text         string
	sourceNode   *dom.Node
	effective    string
	parsed       []css.Rule
	rules        []*goja.Object
	owner        *dom.Node
	object       *goja.Object
	constructed  bool
	disabled     bool
	list         goja.Value
	href         string
	base         string
	parentObject *goja.Object
	mediaList    goja.Value
}

func (r *Runtime) installFontFeatureValueMaps(ruleObj *goja.Object, rule css.Rule) {
	if r.fontFeatureValueMaps == nil {
		r.fontFeatureValueMaps = make(map[*goja.Object]map[string]*goja.Object)
	}
	maps := make(map[string]*goja.Object, len(rule.FeatureValues))
	for name, values := range rule.FeatureValues {
		maps[name] = r.newFontFeatureValuesMap(values)
		_ = ruleObj.Set(name, maps[name])
	}
	for _, name := range []string{"annotation", "ornaments", "stylistic", "swash", "characterVariant", "styleset", "historicalForms"} {
		if _, ok := maps[name]; !ok {
			values := map[string][]int{}
			if rule.FeatureValues != nil {
				rule.FeatureValues[name] = values
			}
			maps[name] = r.newFontFeatureValuesMap(values)
			_ = ruleObj.Set(name, maps[name])
		}
	}
	r.fontFeatureValueMaps[ruleObj] = maps
}

func (r *Runtime) newFontFeatureValuesMap(values map[string][]int) *goja.Object {
	if values == nil {
		values = map[string][]int{}
	}
	obj := r.vm.NewObject()
	if r.cssFontFeatureValuesMapProto != nil {
		_ = obj.SetPrototype(r.cssFontFeatureValuesMapProto)
	}
	if r.fontFeatureValueMapStates == nil {
		r.fontFeatureValueMapStates = make(map[*goja.Object]map[string][]int)
	}
	r.fontFeatureValueMapStates[obj] = values
	return obj
}

func fontFeatureValueSequence(value goja.Value) []int {
	exported := value.Export()
	switch v := exported.(type) {
	case []interface{}:
		out := make([]int, 0, len(v))
		for _, item := range v {
			if n, ok := fontFeatureValueInt(item); ok {
				out = append(out, n)
			}
		}
		return out
	case []int:
		return append([]int(nil), v...)
	default:
		if n, ok := fontFeatureValueInt(exported); ok {
			return []int{n}
		}
	}
	return nil
}

func fontFeatureValueInt(value interface{}) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int32:
		return int(v), true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	case float32:
		return int(v), true
	}
	return 0, false
}

func cssRulesForCSSOM(text string) []css.Rule {
	segments := cssomRawSegments(text)
	hasMedia := false
	for _, segment := range segments {
		if cssomMediaSegment(text[segment.start:segment.end]) != nil {
			hasMedia = true
			break
		}
	}
	if !hasMedia {
		return cssRulesForCSSOMFlat(text)
	}
	var rules []css.Rule
	for _, segment := range segments {
		piece := text[segment.start:segment.end]
		if media := cssomMediaSegment(piece); media != nil {
			rules = append(rules, *media)
			continue
		}
		rules = append(rules, cssRulesForCSSOMFlat(piece)...)
	}
	return rules
}

func cssomMediaSegment(piece string) *css.Rule {
	trimmed := strings.TrimSpace(piece)
	for strings.HasPrefix(trimmed, "/*") {
		end := strings.Index(trimmed[2:], "*/")
		if end < 0 {
			return nil
		}
		trimmed = strings.TrimSpace(trimmed[end+4:])
	}
	if len(trimmed) <= len("@media") || !strings.EqualFold(trimmed[:len("@media")], "@media") {
		return nil
	}
	next := trimmed[len("@media")]
	if isIdentByte(next) || next == '-' {
		return nil
	}
	open, close := cssomBlockBodyRange(trimmed)
	if open < 0 || close < 0 || open == 0 || trimmed[open-1] != '{' {
		return nil
	}
	condition := strings.TrimSpace(trimmed[len("@media") : open-1])
	inner := cssRulesForCSSOM(trimmed[open:close])
	if len(inner) > 0 {
		filtered := inner[:0]
		for _, r := range inner {
			if r.Import != nil {
				continue
			}
			filtered = append(filtered, r)
		}
		inner = filtered
	}
	return &css.Rule{SelectorStrs: []string{"@media"}, Media: &css.MediaRule{Condition: condition, Rules: inner}}
}

func cssRulesForCSSOMFlat(text string) []css.Rule {
	parsed := css.Parse(text)
	imports := make([]css.Rule, 0, len(parsed.Imports))
	for i := range parsed.Imports {
		imp := parsed.Imports[i]
		imports = append(imports, css.Rule{SelectorStrs: []string{"@import"}, Import: &imp})
	}
	if len(parsed.Rules) > 0 {
		valid := parsed.Rules[:0]
		for _, rule := range parsed.Rules {
			ok := true
			for _, sel := range rule.SelectorStrs {
				trimmed := strings.TrimSpace(sel)
				if strings.HasPrefix(trimmed, "@") {
					continue
				}
				if strings.Contains(strings.ToLower(trimmed), ":nth-") || strings.Contains(strings.ToLower(trimmed), "::-webkit") {
					if _, err := css.ParseSelectorList(sel); err != nil {
						ok = false
						break
					}
				}
			}
			if ok {
				valid = append(valid, rule)
			}
		}
		parsed.Rules = valid
	}
	if len(parsed.Rules) == 0 {
		rules := make([]css.Rule, 0, len(imports)+len(parsed.FontFaces)+len(parsed.FontFeatureValues)+len(parsed.FontPalettes))
		rules = append(rules, imports...)
		for _, face := range parsed.FontFaces {
			raw := "@font-face {" + face.Raw + "}"
			rules = append(rules, css.Rule{Raw: raw, SelectorStrs: []string{"@font-face"}, Declarations: filterFontFaceDeclarations(face.Declarations)})
		}
		for i := range parsed.FontFeatureValues {
			feature := parsed.FontFeatureValues[i]
			rules = append(rules, css.Rule{SelectorStrs: []string{"@font-feature-values"}, FeatureValues: feature.Values, FeatureValuesRule: &feature})
		}
		for i := range parsed.FontPalettes {
			palette := parsed.FontPalettes[i]
			rules = append(rules, css.Rule{SelectorStrs: []string{"@font-palette-values"}, FontPalette: &palette})
		}
		return rules
	}
	return append(imports, parsed.Rules...)
}

func (r *Runtime) sheetRuleView(owner *dom.Node) *cachedCSSRules {
	text := r.sheetCSSText(owner)
	if owner == nil {
		parsed := cssRulesForCSSOM(text)
		return &cachedCSSRules{text: text, effective: text, parsed: parsed, rules: r.wrapCSSRules(nil, parsed)}
	}
	view, ok := r.cssRuleLists[owner]
	sourceNode := (*dom.Node)(nil)
	if owner.Element() && owner.Data == "style" {
		sourceNode = owner.FirstChild
	}
	if ok && view.text == text && view.sourceNode == sourceNode {
		return view
	}
	view = &cachedCSSRules{owner: owner, object: r.wrapCSSStyleSheet(owner), text: text, sourceNode: sourceNode, base: r.sheetBaseURL(owner)}
	if r.cssRuleLists == nil {
		r.cssRuleLists = make(map[*dom.Node]*cachedCSSRules)
	}
	r.cssRuleLists[owner] = view
	r.resetSheetRuleView(view, text)
	return view
}

func (r *Runtime) sheetRuleObjects(owner *dom.Node) []*goja.Object {
	return r.sheetRuleView(owner).rules
}

func (r *Runtime) wrapCSSRules(view *cachedCSSRules, parsed []css.Rule) []*goja.Object {
	rules := make([]*goja.Object, len(parsed))
	for i := range parsed {
		rules[i] = r.wrapCSSStyleRule(view, i)
	}
	return rules
}

func (r *Runtime) wrapCSSStyleSheet(owner *dom.Node) *goja.Object {
	if owner == nil {
		return r.cssStyleSheetObject(owner)
	}
	if r.cssStyleSheetObjects == nil {
		r.cssStyleSheetObjects = make(map[*dom.Node]*goja.Object)
	}
	if obj := r.cssStyleSheetObjects[owner]; obj != nil {
		return obj
	}
	obj := r.cssStyleSheetObject(owner)
	r.cssStyleSheetObjects[owner] = obj
	return obj
}

func (r *Runtime) cssStyleSheetObject(owner *dom.Node) *goja.Object {
	obj := r.vm.NewObject()
	_ = obj.SetPrototype(r.cssStyleSheetProto)
	if r.cssSheetOwners == nil {
		r.cssSheetOwners = make(map[*goja.Object]*dom.Node)
	}
	r.cssSheetOwners[obj] = owner
	return obj
}

func (r *Runtime) sheetOwner(sheet goja.Value) *dom.Node {
	obj, ok := sheet.(*goja.Object)
	if !ok {
		return nil
	}
	return r.cssSheetOwners[obj]
}

func (r *Runtime) mediaListOf(owner *dom.Node) goja.Value {
	if owner == nil {
		return r.newMediaList(owner)
	}
	if list, ok := r.cssMediaLists[owner]; ok {
		return list
	}
	if r.cssMediaLists == nil {
		r.cssMediaLists = make(map[*dom.Node]goja.Value)
	}
	list := r.newMediaList(owner)
	r.cssMediaLists[owner] = list
	return list
}

type mediaListState struct {
	owner    *dom.Node
	override []string
	base     string
}

func (st *mediaListState) attributeText() string {
	if st == nil || st.owner == nil {
		return ""
	}
	return st.owner.GetAttribute("media")
}

func (st *mediaListState) text() string {
	attr := st.attributeText()
	if st.override != nil && attr == st.base {
		return strings.Join(st.override, ", ")
	}
	st.override = nil
	segs := mediaSegments(attr)
	if len(segs) == 0 {
		return ""
	}
	return strings.Join(segs, ", ")
}

func (st *mediaListState) segments() []string {
	attr := st.attributeText()
	if st.override != nil && attr == st.base {
		return st.override
	}
	st.override = nil
	return mediaSegments(attr)
}

func (r *Runtime) newMediaList(owner *dom.Node) goja.Value {
	state := &mediaListState{owner: owner}
	mediaText := func() string { return state.text() }
	segments := func() []string { return state.segments() }
	proto := r.cssomCollectionProto("MediaList")
	target := r.vm.NewObject()
	_ = target.SetPrototype(proto)
	proxy := r.vm.NewProxy(target, &goja.ProxyTrapConfig{
		Get: func(proxied *goja.Object, property string, _ goja.Value) goja.Value {
			switch property {
			case "mediaText":
				return r.vm.ToValue(mediaText())
			case "length":
				return r.vm.ToValue(len(segments()))
			}
			if isCanonicalIndex(property) {
				parts := segments()
				index, _ := strconv.Atoi(property)
				if index >= 0 && index < len(parts) {
					return r.vm.ToValue(parts[index])
				}
				return goja.Undefined()
			}
			return proxied.Get(property)
		},
		GetIdx: func(_ *goja.Object, index int, _ goja.Value) goja.Value {
			parts := segments()
			if index >= 0 && index < len(parts) {
				return r.vm.ToValue(parts[index])
			}
			return goja.Undefined()
		},
		HasIdx: func(_ *goja.Object, index int) bool { return index >= 0 && index < len(segments()) },
		GetOwnPropertyDescriptorIdx: func(_ *goja.Object, index int) goja.PropertyDescriptor {
			parts := segments()
			if index < 0 || index >= len(parts) {
				return goja.PropertyDescriptor{}
			}
			return goja.PropertyDescriptor{Value: r.vm.ToValue(parts[index]), Writable: goja.FLAG_FALSE, Enumerable: goja.FLAG_TRUE, Configurable: goja.FLAG_TRUE}
		},
		OwnKeys: func(proxied *goja.Object) *goja.Object {
			parts := segments()
			keys := make([]interface{}, 0, len(parts)+len(proxied.Keys()))
			for index := range parts {
				keys = append(keys, strconv.Itoa(index))
			}
			for _, key := range proxied.Keys() {
				keys = append(keys, key)
			}
			return r.vm.NewArray(keys...)
		},
	})
	value := r.vm.ToValue(proxy)
	if r.cssMediaListStates == nil {
		r.cssMediaListStates = map[*goja.Object]*mediaListState{}
	}
	if obj, ok := value.(*goja.Object); ok {
		r.cssMediaListStates[obj] = state
	}
	return r.cssomCollection(value, "MediaList")
}

func (r *Runtime) mediaStateOf(obj *goja.Object) *mediaListState {
	if obj == nil {
		return nil
	}
	return r.cssMediaListStates[obj]
}

func mediaSegments(text string) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	parts := strings.Split(text, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			out = append(out, "not all")
			continue
		}
		out = append(out, strings.ToLower(part))
	}
	return out
}

func (st *mediaListState) setMediaText(text string) {
	segs := mediaSegments(text)
	if segs == nil {
		segs = []string{}
	}
	st.override = segs
	st.base = st.attributeText()
}

func (st *mediaListState) appendMedium(medium string) {
	if medium == "" {
		return
	}
	segs := st.segments()
	for _, existing := range segs {
		if strings.EqualFold(existing, medium) {
			return
		}
	}
	st.override = append(append([]string{}, segs...), medium)
	st.base = st.attributeText()
}

func (st *mediaListState) deleteMedium(medium string) bool {
	if medium == "" {
		return true
	}
	segs := st.segments()
	for i, existing := range segs {
		if strings.EqualFold(existing, medium) {
			next := append(append([]string{}, segs[:i]...), segs[i+1:]...)
			st.override = next
			st.base = st.attributeText()
			return true
		}
	}
	return false
}
