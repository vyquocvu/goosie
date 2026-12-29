package js

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) jsSerializeToString(call goja.FunctionCall) goja.Value {
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'serializeToString': 1 argument required"))
	}
	if object, ok := call.Argument(0).(*goja.Object); ok {
		if marker := object.Get("__xmlAttributeNode"); marker != nil && marker.ToBoolean() {
			return r.vm.ToValue("")
		}
	}
	node := r.getNode(call.Arguments[0])
	if node == nil {
		panic(r.vm.NewTypeError("Failed to execute 'serializeToString': the node is not valid"))
	}
	if err := validateXMLSerializationTree(node); err != nil {
		panic(r.domError("InvalidStateError", err.Error()))
	}
	var sb strings.Builder
	nextPrefix := 1
	ctx := xmlNamespaceContext{
		prefixes:     map[string]string{"xml": "http://www.w3.org/XML/1998/namespace"},
		prefixForURI: map[string]string{"http://www.w3.org/XML/1998/namespace": "xml"},
		prefixOrder:  []string{"xml"},
		nextPrefix:   &nextPrefix,
	}
	serializeXMLNodeWithContext(&sb, node, ctx)
	return r.vm.ToValue(sb.String())
}

func (r *Runtime) jsCreateAttribute(call goja.FunctionCall, ownerDocuments ...*dom.Document) goja.Value {
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'createAttribute': 1 argument required"))
	}
	doc := r.domDoc
	if len(ownerDocuments) > 0 {
		doc = ownerDocuments[0]
	}
	if owner := r.runtimeForCreationDocument(doc); owner != nil && owner != r {
		importedArgs := make([]goja.Value, len(call.Arguments))
		for i, argument := range call.Arguments {
			importedArgs[i] = owner.importParentValue(r, argument)
		}
		result := owner.jsCreateAttribute(goja.FunctionCall{Arguments: importedArgs}, doc)
		return r.importChildValue(owner, result, make(map[*goja.Object]*goja.Object), 0)
	}
	name := call.Argument(0).String()
	if doc == nil || !doc.IsXML {
		name = asciiLowerString(name)
	}
	r.requireAttributeLocalName(name, "createAttribute")
	value := r.newJSAttribute(name, "", ownerDocuments...)
	if obj, ok := value.(*goja.Object); ok {
		_ = obj.Set("localName", name)
		_ = obj.Set("prefix", goja.Null())
	}
	return value
}

func (r *Runtime) jsCreateAttributeNS(call goja.FunctionCall, ownerDocuments ...*dom.Document) goja.Value {
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'createAttributeNS': 2 arguments required"))
	}
	if len(ownerDocuments) > 0 {
		if owner := r.runtimeForCreationDocument(ownerDocuments[0]); owner != nil && owner != r {
			importedArgs := make([]goja.Value, len(call.Arguments))
			for i, argument := range call.Arguments {
				importedArgs[i] = owner.importParentValue(r, argument)
			}
			result := owner.jsCreateAttributeNS(goja.FunctionCall{Arguments: importedArgs}, ownerDocuments[0])
			return r.importChildValue(owner, result, make(map[*goja.Object]*goja.Object), 0)
		}
	}
	namespace := ""
	if value := call.Arguments[0]; value != nil && !goja.IsNull(value) && !goja.IsUndefined(value) {
		namespace = value.String()
	}
	qualifiedName := call.Arguments[1].String()
	if _, _, exception := validateDOMAttributeQName(namespace, qualifiedName); exception != "" {
		panic(r.domError(exception, "The namespace and qualified name are not valid for an attribute"))
	}
	return r.newJSAttribute(qualifiedName, namespace, ownerDocuments...)
}

type xmlNamespaceContext struct {
	defaultURI   string
	prefixes     map[string]string
	prefixForURI map[string]string
	prefixOrder  []string
	nextPrefix   *int
}

func (c xmlNamespaceContext) clone() xmlNamespaceContext {
	copy := xmlNamespaceContext{
		defaultURI:   c.defaultURI,
		prefixes:     make(map[string]string, len(c.prefixes)),
		prefixForURI: make(map[string]string, len(c.prefixForURI)),
		prefixOrder:  append([]string(nil), c.prefixOrder...),
		nextPrefix:   c.nextPrefix,
	}
	for prefix, uri := range c.prefixes {
		copy.prefixes[prefix] = uri
	}
	for uri, prefix := range c.prefixForURI {
		copy.prefixForURI[uri] = prefix
	}
	return copy
}

func serializeXMLNode(sb *strings.Builder, n *dom.Node) {
	nextPrefix := 1
	serializeXMLNodeWithContext(sb, n, xmlNamespaceContext{
		prefixes:     map[string]string{"xml": "http://www.w3.org/XML/1998/namespace"},
		prefixForURI: map[string]string{"http://www.w3.org/XML/1998/namespace": "xml"},
		prefixOrder:  []string{"xml"},
		nextPrefix:   &nextPrefix,
	})
}

func serializeXMLChildren(node *dom.Node) (string, error) {
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if err := validateXMLSerializationTree(child); err != nil {
			return "", err
		}
	}
	var output strings.Builder
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		serializeXMLNode(&output, child)
	}
	return output.String(), nil
}

func validateXMLSerializationTree(root *dom.Node) error {
	var check func(*dom.Node) error
	check = func(current *dom.Node) error {
		if current == nil {
			return nil
		}
		if current.Type == dom.NodeElement {
			if !validXMLQName(current.Data) || current.Prefix == "" && strings.Contains(current.Data, ":") ||
				current.Prefix != "" && (!strings.HasPrefix(current.Data, current.Prefix+":") || current.NamespaceURI == "") {
				return fmt.Errorf("element local name %q is not serializable as XML", current.Data)
			}
			for _, attr := range current.Attr {
				if !validXMLQName(attr.Name) {
					return fmt.Errorf("attribute name %q is not serializable as XML", attr.Name)
				}
				for _, r := range attr.Value {
					if !isXMLCharacter(r) {
						return fmt.Errorf("attribute value contains a character outside the XML Char production")
					}
				}
			}
		}
		if current.Type == dom.NodeText || current.Type == dom.NodeCDATASection || current.Type == dom.NodeComment {
			for _, r := range current.DataContent {
				if !isXMLCharacter(r) {
					return fmt.Errorf("character data contains a character outside the XML Char production")
				}
			}
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			if err := check(child); err != nil {
				return err
			}
		}
		return nil
	}
	return check(root)
}

func serializeXMLNodeWithContext(sb *strings.Builder, n *dom.Node, ctx xmlNamespaceContext) {
	if n == nil {
		return
	}
	switch n.Type {
	case dom.NodeDocument:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			serializeXMLNodeWithContext(sb, c, ctx)
		}
	case dom.NodeElement:
		local := n.Data
		childCtx := ctx.clone()
		uri := xmlElementNamespace(n, ctx)
		for _, a := range n.Attr {
			if a.Name == "xmlns" {
				if a.Value == uri {
					childCtx.defaultURI = a.Value
				}
			} else if strings.HasPrefix(a.Name, "xmlns:") {
				prefix := strings.TrimPrefix(a.Name, "xmlns:")
				childCtx.prefixes[prefix] = a.Value
				childCtx.prefixForURI[a.Value] = prefix
				childCtx.prefixOrder = append(childCtx.prefixOrder, prefix)
			}
		}
		prefix := n.Prefix
		generated := make([][2]string, 0, 2)
		ensurePrefix := func(prefix, namespace string) string {
			if childCtx.prefixes[prefix] == namespace {
				return prefix
			}
			if xmlHasPrefixDeclaration(n, prefix, namespace) {
				childCtx.prefixes[prefix] = namespace
				return prefix
			}
			if xmlHasPrefixDeclaration(n, prefix, "") && !strings.HasPrefix(prefix, "ns") {
				for {
					candidate := nextXMLPrefix(childCtx)
					if _, exists := childCtx.prefixes[candidate]; !exists {
						prefix = candidate
						break
					}
				}
			}
			childCtx.prefixes[prefix] = namespace
			childCtx.prefixForURI[namespace] = prefix
			childCtx.prefixOrder = append(childCtx.prefixOrder, prefix)
			generated = append(generated, [2]string{prefix, namespace})
			return prefix
		}

		localName := local
		if prefix != "" && strings.HasPrefix(localName, prefix+":") {
			localName = strings.TrimPrefix(localName, prefix+":")
		}
		if uri == "http://www.w3.org/XML/1998/namespace" {
			prefix = "xml"
		} else if uri == ctx.defaultURI {
			prefix = ""
		} else if prefix != "" && childCtx.prefixes[prefix] == uri {
		} else if prefix != "" && xmlHasPrefixDeclaration(n, prefix, "") {
			prefix = ensurePrefix(prefix, uri)
		} else if closest := nearestXMLPrefix(childCtx, uri); closest != "" {
			prefix = closest
		} else if prefix != "" {
			prefix = ensurePrefix(prefix, uri)
		} else {
			if ctx.defaultURI != uri {
				generated = append(generated, [2]string{"", uri})
			}
			childCtx.defaultURI = uri
		}
		if prefix == "" {
			local = localName
		} else {
			local = prefix + ":" + localName
		}

		type serializedAttr struct {
			name, value  string
			declarations [][2]string
		}
		attrs := make([]serializedAttr, 0, len(n.Attr))
		hasEmptyPrefixBinding := false
		for _, a := range n.Attr {
			if strings.HasPrefix(a.Name, "xmlns:") && a.Value == "" {
				hasEmptyPrefixBinding = true
				break
			}
		}
		for _, a := range n.Attr {
			generatedStart := len(generated)
			name := a.Name
			switch a.NamespaceURI {
			case "http://www.w3.org/2000/xmlns/":
			case "http://www.w3.org/XML/1998/namespace":
				if !strings.Contains(name, ":") {
					name = "xml:" + name
				}
			case "":
				if a.Namespace == dom.NSXML {
					name = "xml:" + strings.TrimPrefix(name, "xml:")
				}
			default:
				attrPrefix := ""
				attrLocal := name
				if colon := strings.IndexByte(name, ':'); colon >= 0 {
					attrPrefix, attrLocal = name[:colon], name[colon+1:]
				}
				if a.NamespaceURI == "http://www.w3.org/XML/1998/namespace" {
					name = "xml:" + attrLocal
				} else {
					inputPrefix := attrPrefix
					attrPrefix = nearestXMLPrefix(childCtx, a.NamespaceURI)
					if attrPrefix == "" && inputPrefix != "" && childCtx.prefixes[inputPrefix] == a.NamespaceURI {
						attrPrefix = inputPrefix
					}
					if attrPrefix == "" && inputPrefix != "" && a.NamespaceURI == "http://www.w3.org/1999/xlink" {
						attrPrefix = ensurePrefix(inputPrefix, a.NamespaceURI)
					}
					if attrPrefix == "" {
						candidate := nextXMLPrefix(childCtx)
						attrPrefix = ensurePrefix(candidate, a.NamespaceURI)
					}
					name = attrPrefix + ":" + attrLocal
				}
			}
			if a.Name == "xmlns" {
				defaultGenerated := false
				for _, declaration := range generated {
					if declaration[0] == "" && declaration[1] == uri {
						defaultGenerated = true
						break
					}
				}
				if a.Value == uri && ctx.defaultURI != uri && !defaultGenerated {
					attrs = append(attrs, serializedAttr{name: "xmlns", value: a.Value})
				} else if a.Value == "" && uri == "" && hasEmptyPrefixBinding && ctx.defaultURI == "" {
					attrs = append(attrs, serializedAttr{name: "xmlns", value: ""})
				}
				continue
			}
			if a.NamespaceURI == "http://www.w3.org/2000/xmlns/" {
				declaredPrefix := strings.TrimPrefix(a.Name, "xmlns:")
				if boundURI, bound := ctx.prefixes[declaredPrefix]; bound && boundURI == a.Value {
					continue
				}
			}
			declarations := append([][2]string(nil), generated[generatedStart:]...)
			generated = generated[:generatedStart]
			attrs = append(attrs, serializedAttr{name: name, value: a.Value, declarations: declarations})
		}

		sb.WriteString("<")
		sb.WriteString(local)
		for _, declaration := range generated {
			if declaration[0] == "" {
				sb.WriteString(` xmlns="`)
			} else {
				sb.WriteString(" xmlns:")
				sb.WriteString(declaration[0])
				sb.WriteString(`="`)
			}
			sb.WriteString(escapeXMLAttr(declaration[1]))
			sb.WriteString(`"`)
		}
		for _, a := range attrs {
			writeXMLNamespaceDeclarations(sb, a.declarations)
			sb.WriteString(" ")
			sb.WriteString(a.name)
			sb.WriteString(`="`)
			sb.WriteString(escapeXMLAttr(a.value))
			sb.WriteString(`"`)
		}
		if n.FirstChild == nil {
			if uri == "http://www.w3.org/1999/xhtml" && isXMLSerializerHTMLVoid(localName) {
				sb.WriteString(" />")
			} else if uri != "http://www.w3.org/1999/xhtml" {
				sb.WriteString("/>")
			} else {
				sb.WriteString("></")
				sb.WriteString(local)
				sb.WriteString(">")
			}
			return
		}
		sb.WriteString(">")
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			serializeXMLNodeWithContext(sb, c, childCtx)
		}
		sb.WriteString("</")
		sb.WriteString(local)
		sb.WriteString(">")
	case dom.NodeText:
		sb.WriteString(escapeXMLText(n.DataContent))
	case dom.NodeCDATASection:
		sb.WriteString("<![CDATA[")
		sb.WriteString(n.DataContent)
		sb.WriteString("]]>")
	case dom.NodeProcessingInstruction:
		sb.WriteString("<?")
		sb.WriteString(n.Data)
		if n.DataContent == "" {
			sb.WriteByte(' ')
		} else {
			sb.WriteByte(' ')
			sb.WriteString(n.DataContent)
		}
		sb.WriteString("?>")
	case dom.NodeComment:
		sb.WriteString("<!--")
		sb.WriteString(n.DataContent)
		sb.WriteString("-->")
	case dom.NodeDoctype:
		sb.WriteString("<!DOCTYPE ")
		name := n.DoctypeName
		if name == "" {
			name = n.DataContent
		}
		sb.WriteString(name)
		if n.PublicID != "" {
			sb.WriteString(` PUBLIC "`)
			sb.WriteString(n.PublicID)
			sb.WriteString(`"`)
			if n.SystemID != "" {
				sb.WriteString(` "`)
				sb.WriteString(n.SystemID)
				sb.WriteString(`"`)
			}
		} else if n.SystemID != "" {
			sb.WriteString(` SYSTEM "`)
			sb.WriteString(n.SystemID)
			sb.WriteString(`"`)
		}
		sb.WriteString(">")
	case dom.NodeDocumentFragment:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			serializeXMLNodeWithContext(sb, c, ctx)
		}
	}
}

func writeXMLNamespaceDeclarations(sb *strings.Builder, declarations [][2]string) {
	for _, declaration := range declarations {
		if declaration[0] == "" {
			sb.WriteString(` xmlns="`)
		} else {
			sb.WriteString(" xmlns:")
			sb.WriteString(declaration[0])
			sb.WriteString(`="`)
		}
		sb.WriteString(escapeXMLAttr(declaration[1]))
		sb.WriteString(`"`)
	}
}

func xmlElementNamespace(n *dom.Node, ctx xmlNamespaceContext) string {
	if n.NamespaceURI != "" {
		return n.NamespaceURI
	}
	if n.Doc != nil && n.Doc.IsXML {
		if n.Namespace == dom.NSHTML && strings.EqualFold(n.Doc.ContentType, "application/xhtml+xml") {
			return "http://www.w3.org/1999/xhtml"
		}
		return ""
	}
	if n.Doc != nil && !n.Doc.IsXML {
		switch n.Namespace {
		case dom.NSHTML:
			return "http://www.w3.org/1999/xhtml"
		case dom.NSSVG:
			return "http://www.w3.org/2000/svg"
		case dom.NSMathML:
			return "http://www.w3.org/1998/Math/MathML"
		}
	}
	if colon := strings.IndexByte(n.Data, ':'); colon >= 0 {
		return ctx.prefixes[n.Data[:colon]]
	}
	return ctx.defaultURI
}

func nextXMLPrefix(ctx xmlNamespaceContext) string {
	if ctx.nextPrefix == nil {
		return "ns1"
	}
	value := *ctx.nextPrefix
	*ctx.nextPrefix = value + 1
	return "ns" + strconv.Itoa(value)
}

func nearestXMLPrefix(ctx xmlNamespaceContext, uri string) string {
	if prefix := ctx.prefixForURI[uri]; prefix != "" && prefix != "xml" {
		return prefix
	}
	for i := len(ctx.prefixOrder) - 1; i >= 0; i-- {
		prefix := ctx.prefixOrder[i]
		if prefix != "" && prefix != "xml" && ctx.prefixes[prefix] == uri {
			return prefix
		}
	}
	return ""
}

func xmlHasPrefixDeclaration(n *dom.Node, prefix, uri string) bool {
	name := "xmlns"
	if prefix != "" {
		name += ":" + prefix
	}
	for _, a := range n.Attr {
		if a.Name == name && (uri == "" || a.Value == uri) {
			return true
		}
	}
	return false
}

func isXMLSerializerHTMLVoid(name string) bool {
	switch strings.ToLower(name) {
	case "area", "base", "basefont", "bgsound", "br", "col", "embed", "frame", "hr", "img", "input", "keygen", "link", "menuitem", "meta", "param", "source", "track", "wbr":
		return true
	default:
		return false
	}
}

func escapeXMLText(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

func escapeXMLAttr(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, `<`, "&lt;")
	s = strings.ReplaceAll(s, `>`, "&gt;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	s = strings.ReplaceAll(s, "\t", "&#9;")
	s = strings.ReplaceAll(s, "\n", "&#10;")
	s = strings.ReplaceAll(s, "\r", "&#13;")
	return s
}
