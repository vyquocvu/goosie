package dom

func (n *Node) Text() bool { return n.Type == NodeText }

func (n *Node) DocumentFragment() bool { return n.Type == NodeDocumentFragment }

func (n *Node) IsHTMLTemplate() bool {
	return n != nil && n.Type == NodeElement && n.Namespace == NSHTML && n.Data == "template"
}

func (n *Node) CloneNode(deep bool) *Node {
	if n == nil {
		return nil
	}
	clone := &Node{
		Type:                   n.Type,
		Namespace:              n.Namespace,
		NamespaceURI:           n.NamespaceURI,
		Prefix:                 n.Prefix,
		DoctypeName:            n.DoctypeName,
		PublicID:               n.PublicID,
		SystemID:               n.SystemID,
		Data:                   n.Data,
		DataAtom:               n.DataAtom,
		DataContent:            n.DataContent,
		DataUTF16:              append([]uint16(nil), n.DataUTF16...),
		SVGScriptReady:         n.SVGScriptReady,
		ScriptAlreadyStarted:   n.ScriptAlreadyStarted,
		CustomElementUndefined: n.CustomElementUndefined,
		Doc:                    n.Doc,
		CreationDoc:            n.Doc,
		SelectNoSelection:      n.SelectNoSelection,
	}
	if n.Doc != nil {
		clone.ID = n.Doc.allocID()
	}
	if len(n.Attr) > 0 {
		clone.Attr = make([]Attribute, len(n.Attr))
		copy(clone.Attr, n.Attr)
	}
	if len(n.PIAttributes) > 0 {
		clone.PIAttributes = make([]Attribute, len(n.PIAttributes))
		copy(clone.PIAttributes, n.PIAttributes)
	}
	if n.Data == "input" {
		clone.InputValue = n.InputValue
		clone.InputValueType = n.InputValueType
		clone.InputValueMultiple = n.InputValueMultiple
		clone.InputValueInitialized = n.InputValueInitialized
		clone.InputValueDirty = n.InputValueDirty
		clone.ValueChangedByUser = n.ValueChangedByUser
		clone.InputIndeterminate = n.InputIndeterminate
		clone.InputCheckedness = n.InputChecked()
		clone.InputCheckednessInitialized = true
		clone.InputCheckednessDirty = n.InputCheckednessDirty
	}
	if n.Data == "textarea" {
		clone.InputValue = n.InputValue
		clone.InputValueInitialized = n.InputValueInitialized
		clone.InputValueDirty = n.InputValueDirty
		clone.ValueChangedByUser = n.ValueChangedByUser
	}
	if n.Data == "option" {
		clone.OptionSelectedness = n.OptionSelected()
		clone.OptionSelectednessInitialized = true
		clone.OptionSelectednessDirty = n.OptionSelectednessDirty
	}
	if deep {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			childClone := c.CloneNode(true)
			clone.AppendChild(childClone)
		}
		if n.ShadowRoot != nil && n.ShadowRoot.Clonable {
			shadowClone := &ShadowRoot{
				Host:                                 clone,
				Mode:                                 n.ShadowRoot.Mode,
				Declarative:                          n.ShadowRoot.Declarative,
				DelegatesFocus:                       n.ShadowRoot.DelegatesFocus,
				SlotAssignment:                       n.ShadowRoot.SlotAssignment,
				Clonable:                             true,
				CustomElementRegistryNull:            n.ShadowRoot.CustomElementRegistryNull,
				CustomElementRegistryNullDeclarative: n.ShadowRoot.CustomElementRegistryNullDeclarative,
			}
			clone.ShadowRoot = shadowClone
			for child := n.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
				shadowClone.AppendChild(child.CloneNode(true))
			}
		}
		if n.TemplateContentNode != nil {
			contentDoc := clone.Doc
			if contentDoc != nil {
				contentDoc = contentDoc.TemplateContentsOwnerDocument()
			}
			content := &Node{Type: NodeDocumentFragment, Doc: contentDoc, CreationDoc: contentDoc, TemplateHost: clone}
			if contentDoc != nil {
				content.ID = contentDoc.allocID()
			}
			for c := n.TemplateContentNode.FirstChild; c != nil; c = c.NextSibling {
				content.AppendChild(c.CloneNode(true))
			}
			clone.TemplateContentNode = content
		}
	}
	return clone
}

func (n *Node) TemplateContent() *Node {
	if !n.IsHTMLTemplate() {
		return nil
	}
	if n.TemplateContentNode == nil {
		contentDoc := n.Doc
		if contentDoc != nil {
			contentDoc = contentDoc.TemplateContentsOwnerDocument()
		}
		frag := &Node{Type: NodeDocumentFragment, Doc: contentDoc, CreationDoc: contentDoc, TemplateHost: n}
		if contentDoc != nil {
			frag.ID = contentDoc.allocID()
		}
		n.TemplateContentNode = frag
	}
	return n.TemplateContentNode
}

func (d *Document) TemplateContentsOwnerDocument() *Document {
	if d == nil {
		return nil
	}
	d.propertiesMu.Lock()
	defer d.propertiesMu.Unlock()
	if d.templateContentsDocument == nil {
		d.templateContentsDocument = NewDocument()
		d.templateContentsDocument.templateContentsOwner = true
	}
	return d.templateContentsDocument
}

func (d *Document) IsTemplateContentsOwnerDocument() bool {
	return d != nil && d.templateContentsOwner
}

func (d *Document) ImportNode(n *Node, deep bool) *Node {
	if n == nil || d == nil {
		return nil
	}
	clone := n.CloneNode(deep)
	clone.adopt(d)
	var stampCreation func(curr *Node)
	stampCreation = func(curr *Node) {
		if curr == nil {
			return
		}
		curr.CreationDoc = d
		for k := curr.FirstChild; k != nil; k = k.NextSibling {
			stampCreation(k)
		}
		if curr.ShadowRoot != nil {
			for k := curr.ShadowRoot.FirstChild; k != nil; k = k.NextSibling {
				stampCreation(k)
			}
		}
		if curr.TemplateContentNode != nil {
			curr.TemplateContentNode.CreationDoc = d.TemplateContentsOwnerDocument()
			for k := curr.TemplateContentNode.FirstChild; k != nil; k = k.NextSibling {
				stampCreation(k)
			}
		}
	}
	stampCreation(clone)
	return clone
}

func (n *Node) adopt(targetDoc *Document) {
	if n == nil || targetDoc == nil {
		return
	}
	var walk func(curr *Node, owner *Document)
	walk = func(curr *Node, owner *Document) {
		if curr.Doc != owner || curr.ID == 0 {
			curr.Doc = owner
			curr.ID = owner.allocID()
		}
		for k := curr.FirstChild; k != nil; k = k.NextSibling {
			walk(k, owner)
		}
		if curr.ShadowRoot != nil {
			for k := curr.ShadowRoot.FirstChild; k != nil; k = k.NextSibling {
				walk(k, owner)
			}
		}
		if curr.TemplateContentNode != nil {
			walk(curr.TemplateContentNode, owner.TemplateContentsOwnerDocument())
		}
	}
	walk(n, targetDoc)
}

func (n *Node) AdoptInto(targetDoc *Document) { n.adopt(targetDoc) }
